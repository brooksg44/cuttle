package project_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/brooksg44/cuttle/acceptance"
	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/server"
	"net/http/httptest"
)

const structApp = `
APPLICATION A
FBS
  r : READ_Pair(PREFIX := 'P_');
  s : Swap;
  w : WRITE_Both(PREFIX := 'Q_');
END_FBS
EVENT_CONNECTIONS r.IND TO s.REQ; s.CNF TO w.REQ; END_CONNECTIONS
DATA_CONNECTIONS r.OUT TO s.I; s.O TO w.IN; END_CONNECTIONS
(* @layout
    r 10,20
    s 200,-5
  *)
END_APPLICATION
FUNCTION_BLOCK Swap
EVENT_INPUT REQ WITH I; END_EVENT
EVENT_OUTPUT CNF WITH O; END_EVENT
VAR_INPUT I : Pair; END_VAR
VAR_OUTPUT O : Both; END_VAR
VAR CONSTANT GAIN : REAL := 2.0; END_VAR
EC_STATES W; RUN : Do -> CNF; END_STATES
EC_TRANSITIONS W TO RUN := REQ; RUN TO W := 1; END_TRANSITIONS
ALGORITHM Do IN ST: O.X := I.A * GAIN; O.Y := NOT I.B; END_ALGORITHM
END_FUNCTION_BLOCK
`

var structFiles = map[string]string{
	"a.fb": structApp,
	"types.st": `TYPE Pair : STRUCT A : REAL; B : BOOL; END_STRUCT; Both : STRUCT X : REAL; Y : BOOL; END_STRUCT;
  Mixed : STRUCT N : REAL; P : Pair; END_STRUCT; END_TYPE`,
	"cuttle.yaml": "name: t\ndevices:\n  - name: D\n    point-files: [io/in.yaml]\n    points:\n      - { name: Q_X, role: output, type: REAL }\n      - { name: Q_Y, role: output, type: BOOL }\n",
	"io/in.yaml":  "# generated\n- { name: P_A, role: input, type: REAL, init: 1.5 }\n- { name: P_B, role: setpoint, type: BOOL }\n",
	"a_test.yaml": `tests:
  - name: fields that change together are one event
    steps:
      - expect: { Q_X: 3.0, Q_Y: true }
      - given: { P_A: 4.0, P_B: true }
        expect: { Q_X: 8.0, Q_Y: false }
        events: { r.IND: 1, s.CNF: 1 }
  - name: until and always
    steps:
      - given: { P_A: 0.5 }
        advance: 1s
        always: { Q_X: 1.0 }
      - until: 5s
        expect: { Q_X: 1.0 }
`,
}

func with(change map[string]string) map[string]string {
	m := map[string]string{}
	for k, v := range structFiles {
		m[k] = v
	}
	for k, v := range change {
		m[k] = v
	}
	return m
}

func suite(t *testing.T, p *project.Project) (fails []string) {
	t.Helper()
	for _, d := range p.Diags {
		t.Errorf("%v", d)
	}
	m, _, err := acceptance.Tests(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, ts := range m {
		for _, x := range ts {
			for _, f := range acceptance.Run(p, x) {
				fails = append(fails, x.Name+": "+f)
			}
		}
	}
	return
}

func TestStructBlocks(t *testing.T) {
	p := load(t, structFiles)
	if f := suite(t, p); len(f) > 0 {
		t.Error(f)
	}
	if at := p.App.Decl.Layout["s"]; at != [2]int{200, -5} {
		t.Errorf("layout %v", p.App.Decl.Layout)
	}
	// The dashboard gets the layout too.
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	server.New(server.Options{Project: p, Engine: e}).ServeHTTP(w, httptest.NewRequest("GET", "/api/network", nil))
	if !strings.Contains(w.Body.String(), `"at":[10,20]`) {
		t.Error("no layout in", w.Body.String())
	}
}

func TestAcceptanceKeysFail(t *testing.T) {
	p := load(t, with(map[string]string{"a_test.yaml": `tests:
  - name: n
    steps:
      - { advance: 1s, always: { Q_X: 9.0 } }
  - name: u
    steps:
      - { until: 1s, expect: { Q_X: 9.0 } }
`}))
	if f := suite(t, p); len(f) < 2 {
		t.Errorf("only %v failed", f)
	}
}

func TestStructDiagnostics(t *testing.T) {
	for _, c := range []struct{ file, old, new, want string }{
		{"a.fb", "'P_'", "'Z_'", "Z_A"},
		{"io/in.yaml", "type: REAL, init: 1.5", "type: INT", "P_A"},
		{"io/in.yaml", "role: input", "role: state", "state"},
		{"cuttle.yaml", "io/in.yaml", "io/none.yaml", "io/none.yaml"},
		{"cuttle.yaml", "io/in.yaml", "../in.yaml", "not in the project"},
		{"io/in.yaml", "name: P_B", "name: Q_X", "Q_X"},
		{"a.fb", "READ_Pair", "READ_Mixed", "READ_Mixed"},
	} {
		p := load(t, with(map[string]string{c.file: strings.Replace(structFiles[c.file], c.old, c.new, 1)}))
		var all []string
		for _, d := range p.Diags {
			all = append(all, d.Error())
		}
		if s := strings.Join(all, "\n"); !strings.Contains(s, c.want) {
			t.Errorf("%s -> %s: %q not in\n%s", c.old, c.new, c.want, s)
		}
	}
}

// TestProjects runs the migrated projects' own suites.
func TestProjects(t *testing.T) {
	for _, dir := range []string{"Compressor-Station", "PaperMachine", "Sawmill"} {
		t.Run(dir, func(t *testing.T) {
			t.Parallel()
			p, err := project.Load(os.DirFS("../Projects/" + dir + "/cuttle"))
			if err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			if f := suite(t, p); len(f) > 0 {
				t.Error(f)
			}
			t.Log(time.Since(start))
		})
	}
}
