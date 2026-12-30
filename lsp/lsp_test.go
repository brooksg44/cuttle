package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brooksg44/cuttle/examples"
)

type client struct {
	t    *testing.T
	w    io.Writer
	r    *bufio.Reader
	id   int
	dir  string
	diag map[string][]diagnostic // by base name
	text map[string]string
}

func start(t *testing.T) *client {
	t.Helper()
	dir := t.TempDir()
	c := &client{t: t, dir: dir, diag: map[string][]diagnostic{}, text: map[string]string{}}
	es, _ := fs.ReadDir(examples.FS, "tank")
	for _, e := range es {
		b, _ := fs.ReadFile(examples.FS, "tank/"+e.Name())
		c.text[e.Name()] = string(b)
		if err := os.WriteFile(filepath.Join(dir, e.Name()), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ir, iw := io.Pipe()
	or, ow := io.Pipe()
	done := make(chan error, 1)
	go func() { done <- Serve(ir, ow); ow.Close() }()
	c.w, c.r = iw, bufio.NewReader(or)
	t.Cleanup(func() {
		iw.Close()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	c.call("initialize", map[string]any{}, nil)
	return c
}

func (c *client) send(v map[string]any) {
	v["jsonrpc"] = "2.0"
	b, _ := json.Marshal(v)
	fmt.Fprintf(c.w, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

func (c *client) call(method string, params map[string]any, out any) {
	c.t.Helper()
	c.id++
	c.send(map[string]any{"id": c.id, "method": method, "params": params})
	for {
		h, err := readRaw(c.r)
		if err != nil {
			c.t.Fatal(err)
		}
		var m struct {
			ID     *int
			Method string
			Params struct {
				URI         string
				Diagnostics []diagnostic
			}
			Result json.RawMessage
			Error  *struct{ Message string }
		}
		if err := json.Unmarshal(h, &m); err != nil {
			c.t.Fatal(err)
		}
		if m.ID == nil {
			c.diag[filepath.Base(m.Params.URI)] = m.Params.Diagnostics
			continue
		}
		if m.Error != nil {
			c.t.Fatalf("%s: %s", method, m.Error.Message)
		}
		if out != nil {
			if err := json.Unmarshal(m.Result, out); err != nil {
				c.t.Fatal(err)
			}
		}
		return
	}
}

func readRaw(r *bufio.Reader) ([]byte, error) {
	n := 0
	for {
		l, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(l) == "" {
			break
		}
		fmt.Sscanf(l, "Content-Length: %d", &n)
	}
	b := make([]byte, n)
	_, err := io.ReadFull(r, b)
	return b, err
}

func (c *client) doc(name string) map[string]any {
	return map[string]any{"uri": toURI(filepath.Join(c.dir, name))}
}

func (c *client) set(name, text string) {
	d := c.doc(name)
	d["text"] = text
	c.text[name] = text
	c.send(map[string]any{"method": "textDocument/didOpen", "params": map[string]any{"textDocument": d}})
}

// at is the position just after the n-th character of marker's first use.
func (c *client) at(name, marker string, n int) map[string]any {
	c.t.Helper()
	i := strings.Index(c.text[name], marker)
	if i < 0 {
		c.t.Fatalf("no %q in %s", marker, name)
	}
	before := c.text[name][:i+n]
	line := strings.Count(before, "\n")
	return map[string]any{"textDocument": c.doc(name), "position": position{line, units(before[strings.LastIndexByte(before, '\n')+1:])}}
}

func (c *client) labels(name, marker string, n int) string {
	var items []item
	c.call("textDocument/completion", c.at(name, marker, n), &items)
	var ls []string
	for _, i := range items {
		ls = append(ls, i.Label)
	}
	return " " + strings.Join(ls, " ") + " "
}

func TestDiagnosticsFollowEdits(t *testing.T) {
	c := start(t)
	good := c.text["blocks.fb"]
	sync := func() { c.call("textDocument/documentSymbol", map[string]any{"textDocument": c.doc("app.fb")}, nil) }
	c.set("blocks.fb", good)
	sync()
	if n := len(c.diag["blocks.fb"]); n != 0 {
		t.Fatalf("clean project has %d diagnostics", n)
	}
	// The é is two bytes and one UTF-16 unit; the range must count units.
	c.set("blocks.fb", strings.Replace(good, "  RUN := TRUE;", "  (* é *) RUN := nope;", 1))
	sync()
	ds := c.diag["blocks.fb"]
	if len(ds) != 1 || !strings.Contains(ds[0].Message, "nope") {
		t.Fatalf("got %+v", ds)
	}
	if want := strings.Count(good[:strings.Index(good, "RUN := TRUE")], "\n"); ds[0].Range.Start.Line != want {
		t.Errorf("error on line %d, want %d", ds[0].Range.Start.Line, want)
	}
	// A file that doesn't parse reports itself, and nothing in app.fb.
	c.set("blocks.fb", good+"\nFUNCTION_BLOCK Half\nEVENT_INPUT")
	sync()
	if len(c.diag["blocks.fb"]) != 1 || len(c.diag["app.fb"]) != 0 {
		t.Errorf("blocks %v app %v", c.diag["blocks.fb"], c.diag["app.fb"])
	}
	c.set("blocks.fb", good)
	sync()
	if len(c.diag["blocks.fb"]) != 0 {
		t.Error("fixed error was not cleared")
	}
	// Manifest errors land on the entry at fault.
	y := c.text["cuttle.yaml"]
	c.set("cuttle.yaml", strings.Replace(y, "  tank: PLANT", "  tank: MOON", 1))
	sync()
	ds = c.diag["cuttle.yaml"]
	if len(ds) != 1 || ds[0].Range.Start.Line != strings.Count(y[:strings.Index(y, "  tank: PLANT")], "\n") {
		t.Errorf("manifest: %+v", ds)
	}
	c.set("cuttle.yaml", "name: [oops")
	sync()
	if len(c.diag["cuttle.yaml"]) != 1 {
		t.Errorf("yaml syntax: %+v", c.diag["cuttle.yaml"])
	}
}

func TestNavigation(t *testing.T) {
	c := start(t)
	for _, x := range []struct {
		file, marker string
		n            int
		wantFile     string
		wantLine     string // text on the target line
	}{
		{"app.fb", "tank.CHG    TO ctl.REQ", 1, "app.fb", "tank     : TankSim"},
		{"app.fb", "tank.CHG    TO ctl.REQ", 6, "blocks.fb", "CHG WITH LEVEL;"},
		{"app.fb", "TankSim(PERIOD", 2, "blocks.fb", "FUNCTION_BLOCK TankSim"},
		{"app.fb", "PERIOD := T#100ms", 2, "blocks.fb", "PERIOD : TIME := T#100ms;"},
		{"app.fb", "'PumpRun'", 3, "cuttle.yaml", "- { name: PumpRun,"},
		{"app.fb", "E_CYCLE", 2, "events.fb", "FUNCTION_BLOCK E_CYCLE"},
		{"blocks.fb", "PUMPING TO READY", 1, "blocks.fb", "PUMPING : Go -> CNF;"},
		{"blocks.fb", "PUMPING : Go", 11, "blocks.fb", "ALGORITHM Go IN ST:"},
		{"blocks.fb", "[LEVEL >= HI AND", 3, "blocks.fb", "LEVEL : REAL;"},
		{"blocks.fb", "Reported := LEVEL", 3, "blocks.fb", "Reported : REAL := 0.0;"},
	} {
		var l location
		c.call("textDocument/definition", c.at(x.file, x.marker, x.n), &l)
		text := c.text[x.wantFile]
		if x.wantFile == "events.fb" {
			c.call("cuttle/stdlib", map[string]any{"textDocument": map[string]string{"uri": l.URI}}, &text)
		}
		if got := strings.TrimSpace(lineOf(text, l.Range.Start.Line)); filepath.Base(l.URI) != x.wantFile || !strings.HasPrefix(got, x.wantLine) {
			t.Errorf("%s: %s %q, want %s %q", x.marker, l.URI, got, x.wantFile, x.wantLine)
		}
		var h struct{ Contents struct{ Value string } }
		if c.call("textDocument/hover", c.at(x.file, x.marker, x.n), &h); h.Contents.Value == "" {
			t.Errorf("%s: no hover", x.marker)
		}
	}
}

func TestCompletion(t *testing.T) {
	c := start(t)
	app, blocks := c.text["app.fb"], c.text["blocks.fb"]
	c.set("app.fb", app) // parsed once, so a broken edit still has types
	c.labels("app.fb", "FBS", 3)
	type want struct{ in, yes, no string }
	check := func(file, base, after string, w want) {
		t.Helper()
		c.set(file, strings.Replace(base, after, after+w.in+"\n", 1))
		got := c.labels(file, after+w.in, len(after+w.in))
		for _, y := range strings.Fields(w.yes) {
			if !strings.Contains(got, " "+y+" ") {
				t.Errorf("%q: no %s in%s", w.in, y, got)
			}
		}
		for _, n := range strings.Fields(w.no) {
			if strings.Contains(got, " "+n+" ") {
				t.Errorf("%q: unwanted %s", w.in, n)
			}
		}
	}
	for _, w := range []want{
		{"\n  tank.", "CHG", "TICK LEVEL"},
		{"\n  tank.CHG TO ctl.", "START STOP REQ", "CNF LEVEL"},
		{"\n  tank.CHG TO ", "ctl alarm", "TO"},
	} {
		check("app.fb", app, "EVENT_CONNECTIONS", w)
	}
	for _, w := range []want{
		{"\n  tank.", "LEVEL", "INFLOW CHG"},
		{"\n  tank.LEVEL TO ctl.", "LEVEL HI LO", "RUN"},
	} {
		check("app.fb", app, "DATA_CONNECTIONS", w)
	}
	for _, w := range []want{
		{"\n  x : ", "TankSim E_CYCLE READ_REAL", "TankApp"},
		{"\n  x : TankSim(", "PERIOD BAND", "LEVEL"},
		{"\n  x : READ_REAL(POINT := '", "HighSP Level", "tank"},
	} {
		check("app.fb", app, "FBS", w)
	}
	for _, w := range []want{
		{"\n  X : ", "Go Halt", "CNF"},
		{"\n  X : Go -> ", "CNF", "Go"},
	} {
		check("blocks.fb", blocks, "EC_STATES", w)
	}
	for _, w := range []want{
		{"\n  ", "PUMPING READY", "START"},
		{"\n  READY TO PUMPING := ", "START REQ", "LEVEL"},
		{"\n  READY TO PUMPING := REQ [", "LEVEL HI", "START"},
	} {
		check("blocks.fb", blocks, "EC_TRANSITIONS", w)
	}
	check("blocks.fb", blocks, "ALGORITHM Go IN ST:", want{"\n  ", "RUN LEVEL IF", "START"})
}

func TestDiagramAndLive(t *testing.T) {
	c := start(t)
	var m dModel
	ask := func(name string) {
		m = dModel{}
		c.call("cuttle/diagram", map[string]any{"textDocument": c.doc("app.fb"), "name": name}, &m)
	}
	ask("")
	if m.Kind != "network" || len(m.Blocks) != 12 || len(m.Events) != 11 || len(m.Data) != 10 || m.Blocks[0].Device != "CTRL" {
		t.Errorf("app: %d blocks %d events %d data", len(m.Blocks), len(m.Events), len(m.Data))
	}
	ask("PumpCtl")
	if m.Kind != "ecc" || len(m.States) != 4 || len(m.Transitions) != 6 || len(m.Instances) != 1 || m.Instances[0] != "ctl" {
		t.Errorf("ecc: %+v", m)
	}
	ask("HighAlarm")
	if len(m.Blocks) != 5 || len(m.Events) != 6 || len(m.Data) != 4 {
		t.Errorf("composite: %d blocks %d events %d data", len(m.Blocks), len(m.Events), len(m.Data))
	}
	var l struct {
		Name    string
		Servers []string
		Anchors []anchor
	}
	c.call("cuttle/live", map[string]any{"textDocument": c.doc("app.fb")}, &l)
	if l.Name != "tank" || len(l.Servers) != 3 || len(l.Anchors) != 2+11+10 {
		t.Errorf("live: %s %v %d anchors", l.Name, l.Servers, len(l.Anchors))
	}
}

// Every request at every position of a file being typed must answer.
func TestSurvivesTyping(t *testing.T) {
	c := start(t)
	full := c.text["blocks.fb"]
	for i := 0; i < len(full); i += 97 {
		c.set("blocks.fb", full[:i])
		p := c.at("blocks.fb", full[:i], i)
		for _, m := range []string{"completion", "hover", "definition", "documentSymbol"} {
			c.call("textDocument/"+m, p, nil)
		}
		c.call("cuttle/diagram", p, nil)
	}
}
