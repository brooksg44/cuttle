package lsp

import (
	"strings"
	"testing"
)

// apply asks for ops and makes the edits, as the extension does.
func (c *client) edit(name string, ops ...map[string]any) string {
	c.t.Helper()
	var r editResult
	c.call("cuttle/edit", map[string]any{"textDocument": c.doc("app.fb"), "name": name, "ops": ops}, &r)
	for _, e := range r.Edits {
		f := e.URI[strings.LastIndex(e.URI, "/")+1:]
		s := c.text[f]
		s = s[:toByte(s, e.Range.Start)] + e.NewText + s[toByte(s, e.Range.End):]
		c.set(f, s)
	}
	return r.Error
}

func toByte(s string, p position) int {
	o := 0
	for i := 0; i < p.Line; i++ {
		o += strings.IndexByte(s[o:], '\n') + 1
	}
	for u := 0; u < p.Character; {
		r := []rune(s[o:min(len(s), o+4)])[0]
		u += units(string(r))
		o += len(string(r))
	}
	return o
}

func TestEdit(t *testing.T) {
	c := start(t)
	c.set("cuttle.yaml", c.text["cuttle.yaml"])
	// A character outside the BMP before the edit: columns are UTF-16.
	c.set("app.fb", strings.Replace(c.text["app.fb"], "  boot     :", "  (* 😀 *) boot     :", 1))
	if e := c.edit("TankApp", map[string]any{"do": "renameBlock", "name": "boot", "to": "startup"}); e != "" {
		t.Fatal(e)
	}
	if !strings.Contains(c.text["app.fb"], "(* 😀 *) startup     :") || !strings.Contains(c.text["cuttle.yaml"], "\n  startup: PLANT") {
		t.Error(c.text["app.fb"], c.text["cuttle.yaml"])
	}
	before := c.text["app.fb"]
	if e := c.edit("TankApp", map[string]any{"do": "connect", "src": "ctl.RUN", "dst": "alarm.LIMIT"}); !strings.Contains(e, "cannot connect") {
		t.Errorf("wrong types: %q", e)
	}
	if e := c.edit("TankApp", map[string]any{"do": "addBlock", "name": "x", "type": "E_SPLIT"}, map[string]any{"do": "delBlock", "name": "nope"}); e == "" {
		t.Error("half of a bad request was accepted")
	}
	if c.text["app.fb"] != before {
		t.Error("a refused edit changed the text")
	}
	if e := c.edit("E_SPLIT", map[string]any{"do": "addState", "name": "X"}); e == "" {
		t.Error("edited a built-in type")
	}

	c.edit("TankApp", map[string]any{"do": "addBlock", "name": "x", "type": "E_SPLIT", "to": "PLANT"}, map[string]any{"do": "layout", "layout": map[string]any{"x": []int{3, 4}}})
	var m dModel
	ask := func(name string) {
		m = dModel{}
		c.call("cuttle/diagram", map[string]any{"textDocument": c.doc("app.fb"), "name": name, "position": map[string]any{"line": 2, "character": 0}}, &m)
	}
	ask("TankApp")
	for _, b := range m.Blocks {
		if b.Name == "x" && (b.At == nil || *b.At != [2]int{3, 4} || b.Device != "PLANT") {
			t.Errorf("%+v", b)
		}
		if b.Name == "clock" && b.Params["DT"] != "T#100ms" {
			t.Errorf("params %v", b.Params)
		}
	}
	if !m.Editable || m.Broken || len(m.Library) < 20 || len(m.Points) != 7 || strings.Join(m.Places, ",") != "CTRL,PLANT" {
		t.Errorf("%+v", m)
	}
	ask("E_SPLIT")
	if m.Editable {
		t.Error("a built-in type is editable")
	}
	c.set("app.fb", strings.Replace(c.text["app.fb"], "END_FBS", "oops", 1))
	if ask("TankApp"); !m.Broken || len(m.Blocks) == 0 {
		t.Errorf("a syntax error: broken %v, %d blocks", m.Broken, len(m.Blocks))
	}
}
