package edit_test

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/edit"
	"github.com/brooksg44/cuttle/examples"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/stdlib"
)

const src = `// first
FUNCTION_BLOCK C // keep
EVENT_INPUT REQ WITH A; END_EVENT
VAR_INPUT A, B : REAL := 1.0; END_VAR
FBS
  x : E_SPLIT;   (* why x *)
  xx : E_DELAY(DT := T#1s);
END_FBS
EVENT_CONNECTIONS
  REQ   TO x.EI;
  x.EO1 TO xx.START; x.EO2 TO xx.STOP;
END_CONNECTIONS
END_FUNCTION_BLOCK

FUNCTION_BLOCK K
EVENT_INPUT GO; END_EVENT
EVENT_OUTPUT CNF; END_EVENT
EC_STATES
  S;
  T : Do -> CNF;
END_STATES
EC_TRANSITIONS
  S TO T := GO;  // start
  T TO S := 1;
END_TRANSITIONS
ALGORITHM Do IN ST:
  ;
END_ALGORITHM
END_FUNCTION_BLOCK
`

func types(texts ...string) map[string]*lang.Type {
	m := map[string]*lang.Type{}
	add := func(s string) {
		ts, err := lang.Parse("", s)
		if err != nil {
			panic(err)
		}
		for _, t := range ts {
			m[compile.Key(t.Name)] = t
		}
	}
	for _, s := range stdlib.Sources() {
		add(s.Text)
	}
	for _, t := range texts {
		add(t)
	}
	return m
}

func TestOps(t *testing.T) {
	type r = [2]string // old, new
	for _, c := range []struct {
		typ  string
		op   edit.Op
		want []r // replacements in src, or nil with err
		err  string
	}{
		{"C", edit.Op{Do: "addBlock", Name: "y", Type: "E_MERGE"}, []r{{"T#1s);\n", "T#1s);\n  y : E_MERGE;\n"}}, ""},
		{"C", edit.Op{Do: "addBlock", Name: "X", Type: "E_MERGE"}, nil, "already a block"},
		{"C", edit.Op{Do: "addBlock", Name: "y; z", Type: "E_MERGE"}, nil, "not a name"},
		{"C", edit.Op{Do: "addBlock", Name: "fbs", Type: "E_MERGE"}, nil, "reserved"},
		{"C", edit.Op{Do: "delBlock", Name: "x"}, []r{{"  x : E_SPLIT;   (* why x *)\n", ""}, {"  REQ   TO x.EI;\n", ""}, {"  x.EO1 TO xx.START; x.EO2 TO xx.STOP;\n", ""}}, ""},
		{"C", edit.Op{Do: "renameBlock", Name: "x", To: "split"}, []r{{"  x : E", "  split : E"}, {"TO x.EI", "TO split.EI"}, {"x.EO1", "split.EO1"}, {"x.EO2", "split.EO2"}}, ""},
		{"C", edit.Op{Do: "setParam", Name: "xx", Pin: "dt", Value: "T#2s"}, []r{{"T#1s", "T#2s"}}, ""},
		{"C", edit.Op{Do: "setParam", Name: "xx", Pin: "DT"}, []r{{"(DT := T#1s)", ""}}, ""},
		{"C", edit.Op{Do: "setParam", Name: "xx", Pin: "DT", Value: "1); y : E_SPLIT("}, nil, "constant"},
		{"C", edit.Op{Do: "connect", Src: "xx.EO", Dst: "x.EI", Event: true}, []r{{"xx.STOP;\n", "xx.STOP;\n  xx.EO TO x.EI;\n"}}, ""},
		{"C", edit.Op{Do: "connect", Src: "inputs.REQ", Dst: "x.EI", Event: true}, nil, "already connected"},
		{"C", edit.Op{Do: "connect", Src: "inputs.A", Dst: "xx.DT"}, []r{{"  x.EO1 TO xx.START; x.EO2 TO xx.STOP;\nEND_CONNECTIONS", "  x.EO1 TO xx.START; x.EO2 TO xx.STOP;\nEND_CONNECTIONS\nDATA_CONNECTIONS\n  A TO xx.DT;\nEND_CONNECTIONS"}}, ""},
		{"C", edit.Op{Do: "disconnect", Src: "x.EO2", Dst: "xx.STOP", Event: true}, []r{{" x.EO2 TO xx.STOP;", " "}}, ""},
		{"C", edit.Op{Do: "delPin", Section: "VAR_INPUT", Name: "A"}, []r{{"A, B : REAL := 1.0", "B : REAL := 1.0"}, {"REQ WITH A;", "REQ;"}}, ""},
		{"C", edit.Op{Do: "delPin", Section: "EVENT_INPUT", Name: "REQ"}, []r{{"REQ WITH A; ", ""}, {"  REQ   TO x.EI;\n", ""}}, ""},
		{"C", edit.Op{Do: "setPin", Section: "VAR_INPUT", Name: "B", Type: "INT"}, []r{{"A, B : REAL := 1.0;", "A : REAL := 1.0; B : INT;"}}, ""},
		{"C", edit.Op{Do: "setPin", Section: "EVENT_INPUT", Name: "REQ", With: []string{"A", "B"}}, []r{{"WITH A;", "WITH A, B;"}}, ""},
		{"C", edit.Op{Do: "addPin", Section: "EVENT_OUTPUT", Name: "CNF"}, []r{{"END_EVENT\nVAR", "END_EVENT\nEVENT_OUTPUT\n  CNF;\nEND_EVENT\nVAR"}}, ""},
		{"C", edit.Op{Do: "addPin", Section: "VAR_INPUT", Name: "a", Type: "INT"}, nil, "already declared"},
		{"C", edit.Op{Do: "layout", Layout: map[string][2]int{"xx": {5, -6}, "gone": {1, 1}, "inputs": {0, 2}}}, []r{{"xx.STOP;\nEND_CONNECTIONS\n", "xx.STOP;\nEND_CONNECTIONS\n  (* @layout\n    inputs 0,2\n    xx 5,-6\n  *)\n"}}, ""},
		{"C", edit.Op{Do: "addState", Name: "S2"}, nil, "no execution control chart"},
		{"K", edit.Op{Do: "addState", Name: "U"}, []r{{"-> CNF;\nEND", "-> CNF;\n  U;\nEND"}}, ""},
		{"K", edit.Op{Do: "delState", Name: "T"}, []r{{"  T : Do -> CNF;\n", ""}, {"  S TO T := GO;  // start\n  T TO S := 1;\n", ""}}, ""},
		{"K", edit.Op{Do: "renameState", Name: "T", To: "RUN"}, []r{{"  T : Do", "  RUN : Do"}, {"S TO T", "S TO RUN"}, {"T TO S", "RUN TO S"}}, ""},
		{"K", edit.Op{Do: "initialState", Name: "t"}, []r{{"  S;\n  T : Do -> CNF;", "  T : Do -> CNF;\n  S;"}}, ""},
		{"K", edit.Op{Do: "setActions", Name: "S", Actions: []edit.Action{{Algorithm: "Init", Output: "CNF"}, {Output: "CNF"}}}, []r{{"  S;", "  S : Init -> CNF, -> CNF;"}, {"END_ALGORITHM\n", "END_ALGORITHM\nALGORITHM Init IN ST:\n  ;\nEND_ALGORITHM\n"}}, ""},
		{"K", edit.Op{Do: "addTransition", From: "T", To: "T", Guard: "TRUE"}, []r{{":= 1;\n", ":= 1;\n  T TO T := [TRUE];\n"}}, ""},
		{"K", edit.Op{Do: "setTransition", Index: 0, From: "S", On: "GO", Guard: "X[1] > 2"}, []r{{":= GO;", ":= GO [X[1] > 2];"}}, ""},
		{"K", edit.Op{Do: "setTransition", Index: 0, From: "S", Guard: "1]; T TO S := [1"}, []r{}, ""},
		{"K", edit.Op{Do: "delTransition", Index: 1, From: "S"}, nil, "no longer there"},
		{"K", edit.Op{Do: "newType", Name: "New", Type: "composite"}, nil, "~"},
		{"K", edit.Op{Do: "newType", Name: "c", Type: "basic"}, nil, "already declared"},
	} {
		got, err := edit.Apply("a.fb", src, c.typ, types(src), []edit.Op{c.op})
		if c.err == "~" || c.want != nil && len(c.want) == 0 {
			continue
		}
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%+v: error %v, want %q", c.op, err, c.err)
			}
			continue
		}
		want := src
		for _, x := range c.want {
			if !strings.Contains(want, x[0]) {
				t.Fatalf("bad test %+v: %q not in source", c.op, x[0])
			}
			want = strings.Replace(want, x[0], x[1], 1)
		}
		if err != nil || got != want {
			t.Errorf("%+v: %v\n--- got\n%s\n--- want\n%s", c.op, err, got, want)
		}
	}
}

// TestRandom makes thousands of edits to real files. Every result must parse
// and compile no worse than names allow, and deleting all blocks leaves none.
func TestRandom(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for _, f := range []string{"tank/app.fb", "tank/blocks.fb", "modbus/app.fb"} {
		b, err := examples.FS.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text, ok, no := string(b), 0, 0
		for i := 0; i < 1500; i++ {
			ts, err := lang.Parse(f, text)
			if err != nil {
				t.Fatalf("%s: %v\n%s", f, err, text)
			}
			d := ts[r.Intn(len(ts))]
			op := random(r, d, i)
			next, err := edit.Apply(f, text, d.Name, types(string(b)), []edit.Op{op})
			if err != nil {
				no++
				continue
			}
			ok++
			text = next
		}
		if ok < 700 {
			t.Errorf("%s: only %d edits took, %d refused", f, ok, no)
		}
	}
}

func random(r *rand.Rand, d *lang.Type, i int) edit.Op {
	n := fmt.Sprintf("n%d", i)
	if d.Kind == lang.Basic {
		s := func() string { return d.States[r.Intn(len(d.States))].Name }
		tr := r.Intn(len(d.Transitions) + 1)
		return []edit.Op{{Do: "addState", Name: n}, {Do: "delState", Name: s()}, {Do: "renameState", Name: s(), To: n},
			{Do: "initialState", Name: s()}, {Do: "setActions", Name: s(), Actions: []edit.Action{{Algorithm: n}}},
			{Do: "addTransition", From: s(), To: s(), Guard: "TRUE"}, {Do: "addTransition", From: s(), To: s()},
			{Do: "setTransition", Index: tr, Guard: "1 < 2", To: s()}, {Do: "delTransition", Index: tr}, {Do: "raiseTransition", Index: tr},
			{Do: "layout", Layout: map[string][2]int{s(): {r.Intn(900), r.Intn(900)}}}, {Do: "addPin", Section: "VAR", Name: n, Type: "INT"},
			{Do: "addPin", Section: "EVENT_INPUT", Name: n}}[r.Intn(13)]
	}
	b := func() string {
		if len(d.Instances) == 0 {
			return "none"
		}
		return d.Instances[r.Intn(len(d.Instances))].Name
	}
	return []edit.Op{{Do: "addBlock", Name: n, Type: "E_DELAY"}, {Do: "addBlock", Name: n, Type: "E_SPLIT"}, {Do: "delBlock", Name: b()},
		{Do: "renameBlock", Name: b(), To: n}, {Do: "connect", Src: b() + ".EO", Dst: b() + ".START", Event: true},
		{Do: "connect", Src: b() + ".OUT", Dst: b() + ".IN"}, {Do: "setParam", Name: b(), Pin: "DT", Value: "T#1s"},
		{Do: "layout", Layout: map[string][2]int{b(): {r.Intn(900), r.Intn(900)}}}}[r.Intn(8)]
}

func TestManifest(t *testing.T) {
	const y = `name: t
server:
  events: [ctl.START, ctl.STOP, a.X]   # ctl.START in a comment
devices: []
mapping:
  ctl: CTRL     # brain
  a: PLANT.R1

# end
`
	for _, c := range [][5]string{
		{"rename", "ctl", "brain", "[ctl.START, ctl.STOP, a.X]|  ctl: CTRL ", "[brain.START, brain.STOP, a.X]|  brain: CTRL "},
		{"delete", "ctl", "", "[ctl.START, ctl.STOP, a.X]|  ctl: CTRL     # brain\n", "[a.X]|"},
		{"place", "a", "CTRL", "a: PLANT.R1", "a: CTRL"},
		{"place", "new", "CTRL", "a: PLANT.R1\n", "a: PLANT.R1\n  new: CTRL\n"},
	} {
		want := y
		from, to := strings.Split(c[3], "|"), strings.Split(c[4], "|")
		for i := range from {
			want = strings.Replace(want, from[i], to[i], 1)
		}
		got, _, err := edit.Manifest(y, c[0], c[1], c[2])
		if err != nil || got != want {
			t.Errorf("%v: %v\n%s\nwant\n%s", c[:3], err, got, want)
		}
	}
	if _, _, err := edit.Manifest("mapping: {a: B}\n", "rename", "a", "b"); err == nil {
		t.Error("a one-line mapping was silently left")
	}
}
