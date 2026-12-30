package lsp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/edit"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/project"
)

type textEdit struct {
	URI     string `json:"uri"`
	Range   span   `json:"range"`
	NewText string `json:"newText"`
}

type editResult struct {
	Edits []textEdit `json:"edits"`
	Error string     `json:"error,omitempty"`
}

func posAt(text string, off int) position {
	ls := strings.LastIndexByte(text[:off], '\n') + 1
	return position{strings.Count(text[:off], "\n"), units(text[ls:off])}
}

// diff is the one replacement that turns old into new.
func diff(uri, old, new string) textEdit {
	a := 0
	for a < len(old) && a < len(new) && old[a] == new[a] {
		a++
	}
	for a > 0 && a < len(old) && old[a]&0xC0 == 0x80 { // not inside a rune
		a--
	}
	b := 0
	for b < len(old)-a && b < len(new)-a && old[len(old)-1-b] == new[len(new)-1-b] {
		b++
	}
	for b > 0 && old[len(old)-b]&0xC0 == 0x80 {
		b--
	}
	return textEdit{uri, span{posAt(old, a), posAt(old, len(old)-b)}, new[a : len(new)-b]}
}

// edit works out the text changes for a diagram's operations. Nothing is
// written: the editor applies them, so they undo like typing.
func (s *server) edit(st *state, file string, params json.RawMessage) editResult {
	var p struct {
		Name string    `json:"name"`
		Ops  []edit.Op `json:"ops"`
	}
	fail := func(err error) editResult { return editResult{Edits: []textEdit{}, Error: err.Error()} }
	if err := json.Unmarshal(params, &p); err != nil {
		return fail(err)
	}
	path := filepath.Join(st.root, filepath.FromSlash(file))
	mpath := filepath.Join(st.root, project.ManifestName)
	old, oldM := s.text(path), ""
	d := st.types[compile.Key(p.Name)]
	app := d != nil && d.Kind == lang.Application && st.proj != nil && strings.EqualFold(d.Name, st.proj.Manifest.Application)
	if app {
		oldM = s.text(mpath)
	}
	yaml := oldM
	var ops []edit.Op
	verify := false
	for _, op := range p.Ops {
		do := ""
		switch op.Do {
		case "place":
			do = "place"
		case "delBlock":
			do = "delete"
		case "renameBlock":
			do = "rename"
		case "addBlock":
			if ps := places(st); len(ps) > 1 {
				if do = "place"; op.To == "" {
					op.To = ps[0]
				}
			}
		case "connect":
			verify = true
		}
		if app && do != "" {
			var err error
			if yaml, _, err = edit.Manifest(yaml, do, op.Name, op.To); err != nil {
				return fail(err)
			}
		}
		if op.Do != "place" {
			ops = append(ops, op)
		}
	}
	text, err := edit.Apply(file, old, p.Name, st.types, ops)
	if err != nil {
		return fail(err)
	}
	if verify {
		if msg := s.newError(st, path, text); msg != "" {
			return editResult{Edits: []textEdit{}, Error: msg}
		}
	}
	r := editResult{Edits: []textEdit{}}
	if text != old {
		r.Edits = append(r.Edits, diff(toURI(path), old, text))
	}
	if yaml != oldM {
		r.Edits = append(r.Edits, diff(toURI(mpath), oldM, yaml))
	}
	return r
}

// newError is the first error the project would gain if path held text.
func (s *server) newError(st *state, path, text string) string {
	if st.proj == nil {
		return ""
	}
	docs := map[string]string{}
	for k, v := range s.docs {
		docs[k] = v
	}
	docs[path] = text
	q, err := project.Load(overlay{os.DirFS(st.root), st.root, docs})
	if err != nil {
		return ""
	}
	had := map[string]int{}
	for _, d := range st.proj.Diags {
		had[d.Msg]++
	}
	for _, d := range q.Diags {
		if had[d.Msg]--; had[d.Msg] < 0 && !d.Warn {
			return d.Msg
		}
	}
	return ""
}

// places are where an application's blocks can run.
func places(st *state) []string {
	out := []string{}
	if st.proj == nil {
		return out
	}
	for _, d := range st.proj.Manifest.Devices {
		if len(d.Resources) < 2 {
			out = append(out, d.Name)
			continue
		}
		for _, r := range d.Resources {
			out = append(out, d.Name+"."+r)
		}
	}
	return out
}
