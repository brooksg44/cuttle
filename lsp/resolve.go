package lsp

import (
	"fmt"
	"strings"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/edit"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/project"
)

// context is where in a source an offset falls, found by scanning rather
// than parsing so that it works in a half-written file.
type context struct {
	decl    string // enclosing FUNCTION_BLOCK or APPLICATION
	section string // EVENT_INPUT, FBS, ALGORITHM ... or ""
	stmt    string // text since the last ';' or the section's start
	quoted  bool   // inside a string
	comment bool
}

var sections = map[string]string{
	"EVENT_INPUT": "END_EVENT", "EVENT_OUTPUT": "END_EVENT", "VAR_INPUT": "END_VAR", "VAR_OUTPUT": "END_VAR", "VAR": "END_VAR",
	"EC_STATES": "END_STATES", "EC_TRANSITIONS": "END_TRANSITIONS", "ALGORITHM": "END_ALGORITHM", "FBS": "END_FBS",
	"EVENT_CONNECTIONS": "END_CONNECTIONS", "DATA_CONNECTIONS": "END_CONNECTIONS", "SERVICE": "END_SERVICE",
}

func scan(s string) context {
	var c context
	start, naming := 0, false
	for i := 0; i < len(s); {
		rest := s[i:]
		switch {
		case strings.HasPrefix(rest, "(*"):
			j := strings.Index(rest[2:], "*)")
			if j < 0 {
				c.comment = true
				return c
			}
			i += j + 4
		case strings.HasPrefix(rest, "//"):
			j := strings.IndexByte(rest, '\n')
			if j < 0 {
				c.comment = true
				return c
			}
			i += j
		case s[i] == '\'' || s[i] == '"':
			j := i + 1
			for j < len(s) && s[j] != s[i] && s[j] != '\n' {
				j++
			}
			if j >= len(s) {
				c.quoted, c.stmt = true, s[start:]
				return c
			}
			i = j + 1
		case isWord(s[i]):
			j := i
			for j < len(s) && isWord(s[j]) {
				j++
			}
			w := strings.ToUpper(s[i:j])
			// The word being typed at the cursor is not yet a keyword.
			if j < len(s) {
				switch {
				case naming:
					c.decl, naming = s[i:j], false
				case c.section != "" && w == sections[c.section]:
					c.section, start = "", j
				case c.section == "" && sections[w] != "" && c.decl != "":
					c.section, start = w, j
				case c.section == "" && (w == "FUNCTION_BLOCK" || w == "APPLICATION"):
					naming, start = true, j
				case c.section == "" && (w == "END_FUNCTION_BLOCK" || w == "END_APPLICATION"):
					c.decl, start = "", j
				}
			}
			i = j
		default:
			if s[i] == ';' {
				start = i + 1
			}
			i++
		}
	}
	c.stmt = s[start:]
	return c
}

type target struct {
	pos   lang.Pos
	hover string
}

func code(f string, a ...any) string { return "```cuttle\n" + fmt.Sprintf(f, a...) + "\n```" }

func findInst(d *lang.Type, name string) *lang.Instance {
	if d != nil {
		for i := range d.Instances {
			if strings.EqualFold(d.Instances[i].Name, name) {
				return &d.Instances[i]
			}
		}
	}
	return nil
}

func pin(d *lang.Type, name string, internal bool) *target {
	if d == nil {
		return nil
	}
	for i, es := range [][]lang.Event{d.EventIn, d.EventOut} {
		for _, e := range es {
			if strings.EqualFold(e.Name, name) {
				with := ""
				if len(e.With) > 0 {
					with = " WITH " + strings.Join(e.With, ", ")
				}
				return &target{e.Pos, code("%s %s%s", [...]string{"EVENT_INPUT", "EVENT_OUTPUT"}[i], e.Name, with) + "\nof `" + d.Name + "`"}
			}
		}
	}
	for i, vs := range [][]lang.Var{d.In, d.Out, d.Internal} {
		if i == 2 && !internal {
			break
		}
		for _, v := range vs {
			if strings.EqualFold(v.Name, name) {
				init := ""
				if v.Init != "" {
					init = " := " + v.Init
				}
				return &target{v.Pos, code("%s %s : %s%s", [...]string{"VAR_INPUT", "VAR_OUTPUT", "VAR"}[i], v.Name, v.Type, init) + "\nof `" + d.Name + "`"}
			}
		}
	}
	return nil
}

func signature(d *lang.Type) string {
	var b strings.Builder
	if d.Kind == lang.Application {
		fmt.Fprintf(&b, "APPLICATION %s", d.Name)
	} else {
		fmt.Fprintf(&b, "FUNCTION_BLOCK %s", d.Name)
	}
	line := func(kw string, names []string) {
		if len(names) > 0 {
			fmt.Fprintf(&b, "\n  %s %s", kw, strings.Join(names, "; "))
		}
	}
	evs := func(es []lang.Event) (out []string) {
		for _, e := range es {
			out = append(out, e.Name)
		}
		return
	}
	vars := func(vs []lang.Var) (out []string) {
		for _, v := range vs {
			out = append(out, v.Name+" : "+v.Type)
		}
		return
	}
	line("EVENT_INPUT ", evs(d.EventIn))
	line("EVENT_OUTPUT", evs(d.EventOut))
	line("VAR_INPUT   ", vars(d.In))
	line("VAR_OUTPUT  ", vars(d.Out))
	return code("%s", b.String()) + "\n" + d.Comment
}

// target resolves the name at off to its declaration.
func (s *server) target(st *state, text string, off int) *target {
	a, b := off, off
	for a > 0 && isWord(text[a-1]) {
		a--
	}
	for b < len(text) && isWord(text[b]) {
		b++
	}
	if a == b {
		return nil
	}
	name, c := text[a:b], scan(text[:a])
	if c.comment {
		return nil
	}
	d := st.types[compile.Key(c.decl)]
	if c.quoted {
		return point(st, name)
	}
	if a > 0 && text[a-1] == '.' && c.section != "ALGORITHM" {
		i := a - 1
		for i > 0 && isWord(text[i-1]) {
			i--
		}
		if in := findInst(d, text[i:a-1]); in != nil {
			return pin(st.types[compile.Key(in.Type)], name, false)
		}
		return nil
	}
	if c.section == "FBS" {
		if ty, ok := argumentOf(c.stmt); ok {
			return pin(st.types[compile.Key(ty)], name, false)
		}
	}
	if in := findInst(d, name); in != nil && !(c.section == "FBS" && strings.Contains(c.stmt, ":")) {
		h := code("%s : %s", in.Name, in.Type)
		if t := st.types[compile.Key(in.Type)]; t != nil {
			h += "\n" + t.Comment
		}
		return &target{in.Pos, h}
	}
	if d != nil {
		if c.section == "EC_STATES" || c.section == "EC_TRANSITIONS" && !strings.Contains(c.stmt, ":=") {
			for _, x := range d.States {
				if strings.EqualFold(x.Name, name) {
					return &target{x.Pos, code("%s", x.Name) + "\nstate of `" + d.Name + "`"}
				}
			}
		}
		if c.section == "EC_STATES" || c.section == "ALGORITHM" {
			for _, x := range d.Algorithms {
				if strings.EqualFold(x.Name, name) {
					return &target{x.Pos, code("ALGORITHM %s IN ST:\n%s", x.Name, strings.Trim(x.Body, "\r\n"))}
				}
			}
		}
		if t := pin(d, name, true); t != nil {
			return t
		}
	}
	if t := st.types[compile.Key(name)]; t != nil && c.section != "ALGORITHM" {
		return &target{t.Pos, signature(t)}
	}
	return nil
}

// argumentOf reports the block type whose parameter list stmt is inside.
func argumentOf(stmt string) (string, bool) {
	_, rest, ok := strings.Cut(stmt, ":")
	if !ok {
		return "", false
	}
	ty, args, ok := strings.Cut(rest, "(")
	if !ok || strings.Count(args, ")") > strings.Count(args, "(") {
		return "", false
	}
	// A name after := is a value, not a parameter.
	last := args[strings.LastIndex(args, ",")+1:]
	return strings.TrimSpace(ty), !strings.Contains(last, ":=")
}

func point(st *state, name string) *target {
	if st.proj == nil {
		return nil
	}
	for _, p := range st.proj.Points {
		if strings.EqualFold(p.Name, name) {
			h := code("%s : %s", p.Name, p.Type)
			h += fmt.Sprintf("\n%s point on %s. %s", p.Role, p.Device, p.Desc)
			return &target{st.proj.PointPos[compile.Key(p.Name)], h}
		}
	}
	return nil
}

type item struct {
	Label  string `json:"label"`
	Kind   int    `json:"kind"`
	Detail string `json:"detail,omitempty"`
	Doc    string `json:"documentation,omitempty"`
}

func complete(st *state, before string) []item {
	out := []item{}
	c := scan(before)
	d := st.types[compile.Key(c.decl)]
	add := func(kind int, label, detail, doc string) { out = append(out, item{label, kind, detail, doc}) }
	events := func(es []lang.Event) {
		for _, e := range es {
			add(23, e.Name, strings.TrimPrefix(" WITH "+strings.Join(e.With, ", "), " WITH "), "")
		}
	}
	vars := func(vs []lang.Var) {
		for _, v := range vs {
			add(6, v.Name, v.Type, "")
		}
	}
	kws := func(ks ...string) {
		for _, k := range ks {
			add(14, k, "", "")
		}
	}
	if c.comment {
		return out
	}
	if c.quoted {
		if c.section == "FBS" && st.proj != nil && strings.HasSuffix(strings.TrimSpace(c.stmt[:strings.LastIndexAny(c.stmt, `'"`)]), ":=") {
			for _, p := range st.proj.Points {
				add(12, p.Name, fmt.Sprintf("%s %s on %s", p.Role, p.Type, p.Device), p.Desc)
			}
		}
		return out
	}
	stem := strings.TrimRightFunc(c.stmt, func(r rune) bool { return r < 128 && isWord(byte(r)) })
	trimmed := strings.TrimSpace(stem)
	switch c.section {
	case "":
		if c.decl == "" {
			kws("FUNCTION_BLOCK", "APPLICATION")
			break
		}
		if d == nil || d.Kind != lang.Application {
			kws("EVENT_INPUT", "EVENT_OUTPUT", "VAR_INPUT", "VAR_OUTPUT", "VAR", "EC_STATES", "EC_TRANSITIONS", "ALGORITHM", "END_FUNCTION_BLOCK")
		} else {
			kws("END_APPLICATION")
		}
		kws("FBS", "EVENT_CONNECTIONS", "DATA_CONNECTIONS")
	case "EVENT_INPUT", "EVENT_OUTPUT":
		if d != nil && strings.Contains(strings.ToUpper(c.stmt), "WITH ") {
			if c.section == "EVENT_INPUT" {
				vars(d.In)
			} else {
				vars(d.Out)
			}
		} else {
			kws("WITH", "END_EVENT")
		}
	case "VAR_INPUT", "VAR_OUTPUT", "VAR":
		if strings.Contains(c.stmt, ":") {
			kws("BOOL", "INT", "DINT", "UINT", "UDINT", "REAL", "LREAL", "TIME", "STRING", "BYTE", "WORD", "DWORD", "ARRAY")
		} else {
			kws("END_VAR")
		}
	case "EC_STATES":
		switch {
		case d == nil:
		case strings.HasSuffix(trimmed, "->"):
			events(d.EventOut)
		case strings.HasSuffix(trimmed, ":") || strings.HasSuffix(trimmed, ","):
			for _, a := range d.Algorithms {
				add(3, a.Name, "algorithm", "")
			}
		case trimmed == "":
			kws("END_STATES")
		}
	case "EC_TRANSITIONS":
		switch _, cond, right := strings.Cut(stem, ":="); {
		case d == nil:
		case right && strings.Contains(cond, "["):
			vars(d.In)
			vars(d.Out)
			vars(d.Internal)
		case right:
			events(d.EventIn)
		case trimmed != "" && !strings.HasSuffix(strings.ToUpper(trimmed), "TO"):
			kws("TO")
		default:
			for _, x := range d.States {
				add(13, x.Name, "state", "")
			}
			if trimmed == "" {
				kws("END_TRANSITIONS")
			}
		}
	case "ALGORITHM":
		if d != nil && !strings.HasSuffix(stem, ".") {
			vars(d.In)
			vars(d.Out)
			vars(d.Internal)
		}
		if !strings.HasSuffix(stem, ".") {
			kws("IF", "THEN", "ELSIF", "ELSE", "END_IF", "CASE", "OF", "END_CASE", "FOR", "TO", "BY", "DO", "END_FOR", "WHILE", "END_WHILE", "AND", "OR", "NOT", "TRUE", "FALSE", "END_ALGORITHM")
		}
	case "FBS":
		if ty, ok := argumentOf(stem); ok {
			if t := st.types[compile.Key(ty)]; t != nil {
				vars(t.In)
			}
		} else if strings.HasSuffix(trimmed, ":") {
			for _, t := range sortedTypes(st) {
				if t.Kind != lang.Application {
					add(7, t.Name, t.Kind.String(), t.Comment)
				}
			}
		} else if trimmed == "" {
			kws("END_FBS")
		}
	case "EVENT_CONNECTIONS", "DATA_CONNECTIONS":
		if d == nil {
			break
		}
		up := " " + strings.ToUpper(strings.Join(strings.Fields(stem), " ")) + " "
		dst := strings.Contains(up, " TO ")
		ev := c.section == "EVENT_CONNECTIONS"
		if strings.HasSuffix(stem, ".") {
			f := strings.Fields(stem)
			if in := findInst(d, strings.TrimSuffix(f[len(f)-1], ".")); in != nil {
				if t := st.types[compile.Key(in.Type)]; t != nil {
					switch {
					case ev && dst:
						events(t.EventIn)
					case ev:
						events(t.EventOut)
					case dst:
						vars(t.In)
					default:
						vars(t.Out)
					}
				}
			}
			break
		}
		if !dst && trimmed != "" {
			kws("TO")
			break
		}
		for _, in := range d.Instances {
			add(6, in.Name, in.Type, "")
		}
		switch { // the composite's own boundary
		case ev && dst:
			events(d.EventOut)
		case ev:
			events(d.EventIn)
		case dst:
			vars(d.Out)
		default:
			vars(d.In)
		}
		if trimmed == "" {
			kws("END_CONNECTIONS")
		}
	}
	return out
}

type dBlock struct {
	Name     string            `json:"name"`
	Type     string            `json:"type"`
	Kind     string            `json:"kind"`
	Comment  string            `json:"comment,omitempty"`
	Device   string            `json:"device"`
	Resource string            `json:"resource"`
	EI       []string          `json:"ei"`
	EO       []string          `json:"eo"`
	In       []string          `json:"in"`
	Out      []string          `json:"out"`
	Line     int               `json:"line"`
	At       *[2]int           `json:"at,omitempty"`     // where the editor put it
	Types    map[string]string `json:"types,omitempty"`  // pin -> data type
	Params   map[string]string `json:"params,omitempty"` // pin -> ST constant
}

// dPin is one line of a type's interface.
type dPin struct {
	Name string   `json:"name"`
	Type string   `json:"type,omitempty"`
	Init string   `json:"init,omitempty"`
	With []string `json:"with,omitempty"`
	Line int      `json:"line"`
}
type dAlg struct {
	Name string `json:"name"`
	Line int    `json:"line"`
}
type dType struct {
	Name    string `json:"name"`
	Kind    string `json:"kind"`
	Comment string `json:"comment,omitempty"`
	Lib     bool   `json:"lib"`
}
type dPoint struct {
	Name string `json:"name"`
	Type string `json:"type"`
}
type dState struct {
	Name    string    `json:"name"`
	Line    int       `json:"line"`
	Actions []dAction `json:"actions"`
	At      *[2]int   `json:"at,omitempty"`
}
type dAction struct {
	Algorithm string `json:"algorithm"`
	Output    string `json:"output"`
}
type dTrans struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Event string `json:"event"`
	Guard string `json:"guard"`
	Line  int    `json:"line"`
}
type dModel struct {
	Kind        string      `json:"kind"` // network, ecc or service
	Name        string      `json:"name"`
	URI         string      `json:"uri"`
	App         bool        `json:"app"`
	Blocks      []dBlock    `json:"blocks,omitempty"`
	Events      [][2]string `json:"events"`
	Data        [][2]string `json:"data"`
	States      []dState    `json:"states,omitempty"`
	Transitions []dTrans    `json:"transitions,omitempty"`
	Instances   []string    `json:"instances"` // where the application uses it

	// What the editor needs. Editable is false for library types.
	Editable   bool              `json:"editable"`
	Broken     bool              `json:"broken"` // the text doesn't parse; this is how it last did
	Pins       map[string][]dPin `json:"pins"`   // by section
	Algorithms []dAlg            `json:"algorithms"`
	Library    []dType           `json:"library"`
	Points     []dPoint          `json:"points"`
	Places     []string          `json:"places"`
}

func typesOf(t *lang.Type) map[string]string {
	m := map[string]string{}
	for _, vs := range [][]lang.Var{t.In, t.Out} {
		for _, v := range vs {
			m[v.Name] = v.Type
		}
	}
	return m
}

func canonPin(pins []string, n string) string {
	for _, p := range pins {
		if strings.EqualFold(p, n) {
			return p
		}
	}
	return n
}

// diagram models the named type, or the one at line of file.
func diagram(st *state, file, name string, line int) any {
	d := st.types[compile.Key(name)]
	if name == "" {
		for _, t := range st.files[file] {
			if t.Pos.Line <= line || d == nil {
				d = t
			}
		}
	}
	if d == nil {
		return nil
	}
	m := dModel{Name: d.Name, URI: st.uri(d.Pos.File), App: d.Kind == lang.Application, Events: [][2]string{}, Data: [][2]string{}, Instances: []string{}}
	if st.proj != nil && st.proj.App != nil {
		var walk func(t *compile.Type, prefix string)
		walk = func(t *compile.Type, prefix string) {
			for _, in := range t.Insts {
				if in.Type == nil {
					continue
				}
				if strings.EqualFold(in.Type.Name, d.Name) {
					m.Instances = append(m.Instances, prefix+in.Name)
				}
				walk(in.Type, prefix+in.Name+".")
			}
		}
		walk(st.proj.App, "")
	}
	m.Editable, m.Broken = !strings.HasPrefix(d.Pos.File, "stdlib/"), st.broken[d.Pos.File]
	m.Pins, m.Algorithms, m.Library, m.Points, m.Places = map[string][]dPin{}, []dAlg{}, []dType{}, []dPoint{}, places(st)
	for k, es := range map[string][]lang.Event{"EVENT_INPUT": d.EventIn, "EVENT_OUTPUT": d.EventOut} {
		m.Pins[k] = []dPin{}
		for _, e := range es {
			m.Pins[k] = append(m.Pins[k], dPin{Name: e.Name, With: e.With, Line: e.Pos.Line})
		}
	}
	for k, vs := range map[string][]lang.Var{"VAR_INPUT": d.In, "VAR_OUTPUT": d.Out, "VAR": d.Internal} {
		m.Pins[k] = []dPin{}
		for _, v := range vs {
			if !v.Const {
				m.Pins[k] = append(m.Pins[k], dPin{Name: v.Name, Type: v.Type, Init: v.Init, Line: v.Pos.Line})
			}
		}
	}
	for _, a := range d.Algorithms {
		m.Algorithms = append(m.Algorithms, dAlg{a.Name, a.Pos.Line})
	}
	if d.Kind == lang.Application || d.Kind == lang.Composite {
		for _, t := range sortedTypes(st) {
			if t.Kind != lang.Application && t != d {
				m.Library = append(m.Library, dType{t.Name, t.Kind.String(), t.Comment, strings.HasPrefix(t.Pos.File, "stdlib/")})
			}
		}
		if st.proj != nil {
			for _, p := range st.proj.Points {
				m.Points = append(m.Points, dPoint{p.Name, p.Type.String()})
			}
		}
	}
	at := func(name string) *[2]int {
		if p, ok := d.Layout[compile.Key(name)]; ok {
			return &p
		}
		return nil
	}
	names := func(es []lang.Event) []string {
		out := []string{}
		for _, e := range es {
			out = append(out, e.Name)
		}
		return out
	}
	vars := func(vs []lang.Var) []string {
		out := []string{}
		for _, v := range vs {
			out = append(out, v.Name)
		}
		return out
	}
	switch d.Kind {
	case lang.Service:
		m.Kind = "service"
	case lang.Basic:
		m.Kind = "ecc"
		for _, x := range d.States {
			s := dState{Name: x.Name, Line: x.Pos.Line, At: at(x.Name), Actions: []dAction{}}
			for _, a := range x.Actions {
				s.Actions = append(s.Actions, dAction{a.Algorithm, a.Output})
			}
			m.States = append(m.States, s)
		}
		canon := func(n string) string { // the chart matches names exactly
			for _, x := range d.States {
				if strings.EqualFold(x.Name, n) {
					return x.Name
				}
			}
			return n
		}
		for _, x := range d.Transitions {
			m.Transitions = append(m.Transitions, dTrans{canon(x.From), canon(x.To), x.Event, strings.Join(strings.Fields(x.Guard), " "), x.Pos.Line})
		}
	default:
		m.Kind = "network"
		const in, out = edit.Inputs, edit.Outputs
		if !m.App {
			m.Blocks = append(m.Blocks,
				dBlock{Name: in, Type: d.Name, Kind: "boundary", EI: []string{}, In: []string{}, EO: names(d.EventIn), Out: vars(d.In), Line: d.Pos.Line, At: at(in), Types: typesOf(d)},
				dBlock{Name: out, Type: d.Name, Kind: "boundary", EI: names(d.EventOut), In: vars(d.Out), EO: []string{}, Out: []string{}, Line: d.Pos.Line, At: at(out), Types: typesOf(d)})
		}
		for _, x := range d.Instances {
			b := dBlock{Name: x.Name, Type: x.Type, Line: x.Pos.Line, At: at(x.Name), Params: map[string]string{}, EI: []string{}, EO: []string{}, In: []string{}, Out: []string{}}
			if t := st.types[compile.Key(x.Type)]; t != nil {
				b.Kind, b.Comment, b.EI, b.EO, b.In, b.Out = t.Kind.String(), t.Comment, names(t.EventIn), names(t.EventOut), vars(t.In), vars(t.Out)
				b.Types = typesOf(t)
			}
			for _, p := range x.Params {
				b.Params[canonPin(b.In, p.Name)] = p.Value
			}
			for _, c := range d.DataConns { // a literal wired to a pin is a parameter too
				if a, p, _ := strings.Cut(c.Dst, "."); strings.EqualFold(a, x.Name) {
					if s, _, dotted := strings.Cut(c.Src, "."); !dotted && pin(d, s, true) == nil || dotted && findInst(d, s) == nil {
						b.Params[canonPin(b.In, p)] = c.Src
					}
				}
			}
			if m.App && st.proj != nil {
				pl := st.proj.Place(x.Name)
				b.Device, b.Resource = pl.Device, pl.Resource
			}
			m.Blocks = append(m.Blocks, b)
		}
		// Endpoints in the declared spelling; literals and broken ones go.
		end := func(ep, side string, src, ev bool) string {
			a, p, dotted := strings.Cut(ep, ".")
			if !dotted {
				a, p = side, ep
			}
			for _, b := range m.Blocks {
				if !strings.EqualFold(b.Name, a) {
					continue
				}
				list := b.In
				switch {
				case src && ev:
					list = b.EO
				case src:
					list = b.Out
				case ev:
					list = b.EI
				}
				for _, x := range list {
					if strings.EqualFold(x, p) {
						return b.Name + "." + x
					}
				}
			}
			return ""
		}
		conns := func(cs []lang.Connection, ev bool) [][2]string {
			o := [][2]string{}
			for _, c := range cs {
				s, t := end(c.Src, in, true, ev), end(c.Dst, out, false, ev)
				if s != "" && t != "" {
					o = append(o, [2]string{s, t})
				}
			}
			return o
		}
		m.Events, m.Data = conns(d.EventConns, true), conns(d.DataConns, false)
	}
	return m
}

type anchor struct {
	Line int    `json:"line"` // zero-based
	Kind string `json:"kind"` // state, count or value
	Inst string `json:"inst"`
	Pin  string `json:"pin,omitempty"`
}

// live says which running values belong beside which lines of file, and
// where a running controller would be found.
func live(st *state, file string) any {
	out := map[string]any{"anchors": []anchor{}, "servers": []string{}, "root": st.root}
	if st.proj == nil {
		return out
	}
	m := st.proj.Manifest
	addrs := []string{m.Server.Addr}
	if m.Server.Addr == "" {
		addrs[0] = project.DefaultAddr
	}
	for _, d := range m.Devices {
		if d.Server != "" {
			addrs = append(addrs, d.Server)
		}
	}
	out["name"], out["servers"] = m.Name, addrs
	as := []anchor{}
	for _, t := range st.files[file] {
		if t.Kind != lang.Application || !strings.EqualFold(t.Name, m.Application) {
			continue
		}
		for _, x := range t.Instances {
			if d := st.types[compile.Key(x.Type)]; d != nil && d.Kind == lang.Basic {
				as = append(as, anchor{x.Pos.Line - 1, "state", x.Name, ""})
			}
		}
		for i, cs := range [][]lang.Connection{t.EventConns, t.DataConns} {
			for _, c := range cs {
				a, p, ok := strings.Cut(c.Src, ".")
				if in := findInst(t, a); ok && in != nil {
					if x := pin(st.types[compile.Key(in.Type)], p, false); x != nil {
						as = append(as, anchor{c.Pos.Line - 1, [...]string{"count", "value"}[i], in.Name, p})
					}
				}
			}
		}
	}
	out["anchors"] = as
	return out
}
