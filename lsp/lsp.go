// Package lsp is cuttle's language server: diagnostics, navigation, hover,
// completion and outlines for .fb files, plus the models the VS Code
// extension draws diagrams and live values from.
package lsp

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/stdlib"
)

const stdScheme = "cuttle-stdlib:/"

type server struct {
	out      io.Writer
	docs     map[string]string // open buffers, by absolute path
	projects map[string]*state // by root directory
	dirty    map[string]bool
	structs  string // text of stdlib.StructFile, for the project last checked
}

// state is what is known of one project. files keeps the last good parse of
// each source, so completion works in a file that is mid-edit.
type state struct {
	root      string
	files     map[string][]*lang.Type
	types     map[string]*lang.Type
	proj      *project.Project // last that loaded; may have errors
	lib       []compile.Source
	broken    map[string]bool // files whose last text didn't parse
	published map[string]bool
}

type position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}
type span struct {
	Start position `json:"start"`
	End   position `json:"end"`
}
type location struct {
	URI   string `json:"uri"`
	Range span   `json:"range"`
}
type diagnostic struct {
	Range    span   `json:"range"`
	Severity int    `json:"severity"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}
type docParams struct {
	TextDocument struct {
		URI  string `json:"uri"`
		Text string `json:"text"`
	} `json:"textDocument"`
	Position       position `json:"position"`
	ContentChanges []struct {
		Text string `json:"text"`
	} `json:"contentChanges"`
	Changes []struct {
		URI string `json:"uri"`
	} `json:"changes"`
	Name string `json:"name"`
}

func toPath(uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p := u.Path
	if runtime.GOOS == "windows" {
		p = strings.TrimPrefix(p, "/")
	}
	return filepath.Clean(filepath.FromSlash(p))
}

func toURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// rootOf is the nearest directory at or above path holding a manifest.
func rootOf(path string) string {
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, project.ManifestName)); err == nil {
			return d
		}
		if d == filepath.Dir(d) {
			return ""
		}
	}
}

// key names the state that owns path: a project root, or a lone .fb file.
func key(path string) string {
	if r := rootOf(path); r != "" {
		return r
	}
	if filepath.Ext(path) == ".fb" {
		return path
	}
	return ""
}

// overlay is a project directory with the editor's unsaved text on top.
type overlay struct {
	fs.FS
	root string
	docs map[string]string
}

func (o overlay) ReadFile(name string) ([]byte, error) {
	if t, ok := o.docs[filepath.Join(o.root, filepath.FromSlash(name))]; ok {
		return []byte(t), nil
	}
	return fs.ReadFile(o.FS, name)
}

func (s *server) notify(m *message) {
	var p docParams
	json.Unmarshal(m.Params, &p)
	path := toPath(p.TextDocument.URI)
	switch m.Method {
	case "textDocument/didOpen":
		s.docs[path] = p.TextDocument.Text
	case "textDocument/didChange":
		if n := len(p.ContentChanges); n > 0 {
			s.docs[path] = p.ContentChanges[n-1].Text
		}
	case "textDocument/didClose":
		delete(s.docs, path)
	case "workspace/didChangeWatchedFiles":
		for _, c := range p.Changes {
			if k := key(toPath(c.URI)); k != "" {
				s.dirty[k] = true
			}
		}
		return
	default:
		return
	}
	if k := key(path); path != "" && k != "" {
		s.dirty[k] = true
	}
}

// flush checks every project touched since the last one.
func (s *server) flush() error {
	for k := range s.dirty {
		delete(s.dirty, k)
		if err := s.check(k); err != nil {
			return err
		}
	}
	return nil
}

var yamlLine = regexp.MustCompile(`line (\d+)`)

func (s *server) check(k string) error {
	st := s.projects[k]
	if st == nil {
		st = &state{root: k, files: map[string][]*lang.Type{}, published: map[string]bool{}}
		s.projects[k] = st
	}
	var diags []*lang.Error
	var srcs []compile.Source
	if strings.HasSuffix(k, ".fb") { // no manifest: check the file by itself
		st.root = filepath.Dir(k)
		text := s.text(k)
		srcs = []compile.Source{{File: filepath.Base(k), Text: text}}
		if text != "" {
			diags = compile.Compile(append(stdlib.Sources(), srcs...), nil).Diags
		}
	} else {
		p, err := project.Load(overlay{os.DirFS(k), k, s.docs})
		if err != nil {
			e := &lang.Error{Pos: lang.Pos{File: project.ManifestName, Line: 1, Col: 1}, Msg: err.Error()}
			if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
				e.Pos.Line, _ = strconv.Atoi(m[1])
			}
			diags = append(diags, e)
			if st.proj != nil {
				srcs = st.proj.Sources
			}
		} else {
			st.proj, diags, srcs = p, p.Diags, p.Sources
		}
	}
	st.lib = stdlib.Sources()
	if st.proj != nil {
		st.lib = st.proj.Lib
		s.structs = st.lib[len(st.lib)-1].Text
	}
	live := map[string]bool{}
	st.broken = map[string]bool{}
	for _, src := range append(st.lib[:len(st.lib):len(st.lib)], srcs...) {
		live[src.File] = true
		if ts, err := lang.Parse(src.File, src.Text); err == nil {
			st.files[src.File] = ts
		} else {
			st.broken[src.File] = true
		}
	}
	st.types = map[string]*lang.Type{}
	for f, ts := range st.files {
		if !live[f] {
			delete(st.files, f)
			continue
		}
		for _, t := range ts {
			st.types[compile.Key(t.Name)] = t
		}
	}

	by := map[string][]diagnostic{}
	for f := range st.published { // clear what is fixed
		by[f] = []diagnostic{}
	}
	for _, d := range diags {
		if strings.HasPrefix(d.Pos.File, "stdlib/") {
			continue
		}
		sev := 1
		if d.Warn {
			sev = 2
		}
		by[d.Pos.File] = append(by[d.Pos.File], diagnostic{s.word(st, d.Pos), sev, "cuttle", d.Msg})
	}
	st.published = map[string]bool{}
	for f, ds := range by {
		if len(ds) > 0 {
			st.published[f] = true
		}
		if err := s.write(notification{"2.0", "textDocument/publishDiagnostics",
			map[string]any{"uri": st.uri(f), "diagnostics": ds}}); err != nil {
			return err
		}
	}
	return nil
}

func (st *state) uri(file string) string {
	if strings.HasPrefix(file, "stdlib/") {
		return stdScheme + file
	}
	return toURI(filepath.Join(st.root, filepath.FromSlash(file)))
}

func (s *server) text(path string) string {
	if t, ok := s.docs[path]; ok {
		return t
	}
	b, _ := os.ReadFile(path)
	return string(b)
}

func (s *server) stdText(file string) string {
	if file == stdlib.StructFile {
		return s.structs
	}
	for _, x := range stdlib.Sources() {
		if x.File == file {
			return x.Text
		}
	}
	return ""
}

func (s *server) fileText(st *state, file string) string {
	if strings.HasPrefix(file, "stdlib/") {
		return s.stdText(file)
	}
	return s.text(filepath.Join(st.root, filepath.FromSlash(file)))
}

func isWord(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// LSP counts UTF-16 units; the compiler counts bytes.
func units(s string) int { return len(utf16.Encode([]rune(s))) }

func byteAt(line string, char int) int {
	n := 0
	for i, r := range line {
		if n >= char {
			return i
		}
		n += len(utf16.Encode([]rune{r}))
	}
	return len(line)
}

func lineOf(text string, n int) string {
	for ; n > 0; n-- {
		_, rest, ok := strings.Cut(text, "\n")
		if !ok {
			return ""
		}
		text = rest
	}
	l, _, _ := strings.Cut(text, "\n")
	return strings.TrimSuffix(l, "\r")
}

// word is the range of the identifier at p, or of one character.
func (s *server) word(st *state, p lang.Pos) span {
	l := lineOf(s.fileText(st, p.File), p.Line-1)
	a := min(max(0, p.Col-1), len(l))
	b := a
	for b < len(l) && isWord(l[b]) {
		b++
	}
	if b == a && b < len(l) {
		b++
		for b < len(l) && l[b]&0xC0 == 0x80 { // finish a multi-byte rune
			b++
		}
	}
	line := max(0, p.Line-1)
	return span{position{line, units(l[:a])}, position{line, units(l[:b])}}
}

func offset(text string, p position) int {
	off := 0
	for i := 0; i < p.Line; i++ {
		j := strings.IndexByte(text[off:], '\n')
		if j < 0 {
			return len(text)
		}
		off += j + 1
	}
	return off + byteAt(lineOf(text[off:], 0), p.Character)
}

func (s *server) request(m *message) (any, error) {
	var p docParams
	json.Unmarshal(m.Params, &p)
	switch m.Method {
	case "initialize":
		return map[string]any{
			"serverInfo": map[string]string{"name": "cuttle"},
			"capabilities": map[string]any{
				"textDocumentSync":       map[string]any{"openClose": true, "change": 1},
				"definitionProvider":     true,
				"hoverProvider":          true,
				"documentSymbolProvider": true,
				"completionProvider":     map[string]any{"triggerCharacters": []string{".", ":", ">", "'", "("}},
			},
		}, nil
	case "shutdown":
		return nil, nil
	case "cuttle/stdlib":
		return s.stdText(strings.TrimPrefix(p.TextDocument.URI, stdScheme)), nil
	}
	path := toPath(p.TextDocument.URI)
	k := key(path)
	st := s.projects[k]
	if st == nil && k != "" {
		if err := s.check(k); err != nil {
			return nil, err
		}
		st = s.projects[k]
	}
	if st == nil {
		return nil, nil
	}
	file := ""
	if r, err := filepath.Rel(st.root, path); err == nil {
		file = filepath.ToSlash(r)
	}
	text := s.text(path)
	fb := filepath.Ext(path) == ".fb"
	switch m.Method {
	case "textDocument/definition":
		if fb {
			if t := s.target(st, text, offset(text, p.Position)); t != nil {
				return location{st.uri(t.pos.File), s.word(st, t.pos)}, nil
			}
		}
		return nil, nil
	case "textDocument/hover":
		if fb {
			if t := s.target(st, text, offset(text, p.Position)); t != nil {
				return map[string]any{"contents": map[string]string{"kind": "markdown", "value": t.hover}}, nil
			}
		}
		return nil, nil
	case "textDocument/completion":
		if fb {
			return complete(st, text[:offset(text, p.Position)]), nil
		}
		return nil, nil
	case "textDocument/documentSymbol":
		return s.symbols(st, file, text), nil
	case "cuttle/diagram":
		return diagram(st, file, p.Name, p.Position.Line+1), nil
	case "cuttle/edit":
		return s.edit(st, file, m.Params), nil
	case "cuttle/live":
		return live(st, file), nil
	}
	return nil, fmt.Errorf("unsupported method %s", m.Method)
}

type symbol struct {
	Name     string   `json:"name"`
	Detail   string   `json:"detail,omitempty"`
	Kind     int      `json:"kind"`
	Range    span     `json:"range"`
	Sel      span     `json:"selectionRange"`
	Children []symbol `json:"children,omitempty"`
}

func (s *server) symbols(st *state, file, text string) []symbol {
	out := []symbol{}
	ts := st.files[file]
	lines := strings.Count(text, "\n")
	for i, t := range ts {
		end := position{lines, units(lineOf(text, lines))}
		if i+1 < len(ts) {
			end = s.word(st, ts[i+1].Pos).Start
		}
		w := s.word(st, t.Pos)
		x := symbol{Name: t.Name, Detail: t.Kind.String(), Kind: 5, Range: span{w.Start, end}, Sel: w}
		add := func(name, detail string, kind int, p lang.Pos) {
			r := s.word(st, p)
			x.Children = append(x.Children, symbol{Name: name, Detail: detail, Kind: kind, Range: r, Sel: r})
		}
		for _, e := range t.EventIn {
			add(e.Name, "event input", 24, e.Pos)
		}
		for _, e := range t.EventOut {
			add(e.Name, "event output", 24, e.Pos)
		}
		for _, vs := range [][]lang.Var{t.In, t.Out, t.Internal} {
			for _, v := range vs {
				add(v.Name, v.Type, 13, v.Pos)
			}
		}
		for _, v := range t.States {
			add(v.Name, "state", 22, v.Pos)
		}
		for _, a := range t.Algorithms {
			add(a.Name, "algorithm", 6, a.Pos)
		}
		for _, n := range t.Instances {
			add(n.Name, n.Type, 19, n.Pos)
		}
		out = append(out, x)
	}
	return out
}

func sortedTypes(st *state) []*lang.Type {
	var out []*lang.Type
	for _, t := range st.types {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}
