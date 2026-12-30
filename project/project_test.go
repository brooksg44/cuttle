package project_test

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/brooksg44/cuttle/acceptance"
	"github.com/brooksg44/cuttle/examples"
	"github.com/brooksg44/cuttle/fbt"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/link"
	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/runtime"
	"github.com/brooksg44/cuttle/server"
	nio "github.com/joyautomation/nautilus/io"
)

const oneDevice = `
name: t
devices:
  - name: D
    points:
      - { name: X, role: setpoint, type: REAL }
      - { name: N, role: output, type: INT, init: -1 }
      - { name: In, role: input, type: BOOL }
      - { name: Out, role: output, type: BOOL }
`

func load(t *testing.T, files map[string]string) *project.Project {
	t.Helper()
	m := fstest.MapFS{}
	for k, v := range files {
		m[k] = &fstest.MapFile{Data: []byte(v)}
	}
	if m["cuttle.yaml"] == nil {
		m["cuttle.yaml"] = &fstest.MapFile{Data: []byte(oneDevice)}
	}
	p, err := project.Load(m)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func engine(t *testing.T, src string) *runtime.Engine {
	t.Helper()
	p := load(t, map[string]string{"a.fb": src})
	for _, d := range p.Diags {
		t.Log(d)
	}
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.Advance(0)
	return e
}

func want(t *testing.T, e *runtime.Engine, name string, w any) {
	t.Helper()
	v, _, err := e.Get(name)
	if err != nil {
		t.Fatal(err)
	}
	var got any = v.I
	switch w.(type) {
	case bool:
		got = v.B
	case float64:
		got = v.F
	case int:
		w = int64(w.(int))
	}
	if got != w {
		t.Errorf("%s = %v, want %v", name, got, w)
	}
}

func send(t *testing.T, e *runtime.Engine, evs ...string) {
	t.Helper()
	for _, ev := range evs {
		if err := e.SendEvent(ev); err != nil {
			t.Fatal(err)
		}
	}
}

func TestExamples(t *testing.T) {
	for _, n := range []string{"tank", "minimal", "modbus"} {
		sub, _ := fs.Sub(examples.FS, n)
		p, err := project.Load(sub)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range p.Diags {
			t.Errorf("%s: %v", n, d)
		}
		tests, files, err := acceptance.Tests(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			for _, x := range tests[f] {
				for _, m := range acceptance.Run(p, x) {
					t.Errorf("%s: %s: %s", n, x.Name, m)
				}
			}
		}
	}
}

// Data moves only through WITH: an unsampled change is invisible inside, and
// an unpublished one is invisible outside.
func TestWithGovernsData(t *testing.T) {
	e := engine(t, `
FUNCTION_BLOCK F
EVENT_INPUT A WITH V; B; END_EVENT
EVENT_OUTPUT PUB WITH O; QUIET; END_EVENT
VAR_INPUT V : REAL; END_VAR
VAR_OUTPUT O : REAL; END_VAR
EC_STATES S; TA : Copy -> PUB; TB : Bump -> QUIET; END_STATES
EC_TRANSITIONS S TO TA := A; S TO TB := B; TA TO S := 1; TB TO S := 1; END_TRANSITIONS
ALGORITHM Copy IN ST: O := V; END_ALGORITHM
ALGORITHM Bump IN ST: O := V + 100.0; END_ALGORITHM
END_FUNCTION_BLOCK
APPLICATION M
FBS r : READ_REAL(POINT := 'X'); f : F; END_FBS
EVENT_CONNECTIONS r.CNF TO f.B; END_CONNECTIONS
DATA_CONNECTIONS r.OUT TO f.V; END_CONNECTIONS
END_APPLICATION`)
	e.SetPoint("X", 5.0) // IND publishes OUT, but reaches no event of f
	want(t, e, "f.V", 0.0)
	send(t, e, "f.B")
	want(t, e, "f.O", 0.0) // changed inside, never published
	send(t, e, "f.A")
	want(t, e, "f.V", 5.0)
	want(t, e, "f.O", 5.0)
}

// An event is good for one transition; eventless ones may follow it.
func TestEventConsumedOnce(t *testing.T) {
	e := engine(t, `
FUNCTION_BLOCK F
EVENT_INPUT E; END_EVENT
EC_STATES A; B; C; D; END_STATES
EC_TRANSITIONS A TO B := E; B TO C := E; C TO D := 1; END_TRANSITIONS
END_FUNCTION_BLOCK
APPLICATION M FBS f : F; END_FBS END_APPLICATION`)
	for _, w := range []string{"B", "D", "D"} {
		send(t, e, "f.E")
		if s, _ := e.State("f"); s != w {
			t.Errorf("state %s, want %s", s, w)
		}
	}
}

const spin = `
FUNCTION_BLOCK Loop
EVENT_INPUT GO; END_EVENT
EVENT_OUTPUT AGAIN; END_EVENT
EC_STATES S; T : -> AGAIN; END_STATES
EC_TRANSITIONS S TO T := GO; T TO S := 1; END_TRANSITIONS
END_FUNCTION_BLOCK
FUNCTION_BLOCK Bad
EVENT_INPUT GO; END_EVENT
VAR A : ARRAY[0..2] OF INT; I : INT := 7; END_VAR
EC_STATES S; T : Do; END_STATES
EC_TRANSITIONS S TO T := GO; END_TRANSITIONS
ALGORITHM Do IN ST: A[I] := 1; END_ALGORITHM
END_FUNCTION_BLOCK
FUNCTION_BLOCK Flip
EVENT_INPUT GO; END_EVENT
VAR K : BOOL := TRUE; END_VAR
EC_STATES S; T; END_STATES
EC_TRANSITIONS S TO T := [K]; T TO S := [K]; END_TRANSITIONS
END_FUNCTION_BLOCK
APPLICATION M
FBS l : Loop; b : Bad; f : Flip; w : WRITE_INT(POINT := 'N', IN := 9); c : E_CYCLE; END_FBS
EVENT_CONNECTIONS l.AGAIN TO l.GO; END_CONNECTIONS
END_APPLICATION`

// Every fault halts the device, returns outputs to init, and stays halted.
func TestFaults(t *testing.T) {
	for ev, msg := range map[string]string{"l.GO": "event storm", "b.GO": "b: ", "f.GO": "never settles", "c.START": "DT > 0"} {
		e := engine(t, spin)
		send(t, e, "w.REQ")
		want(t, e, "N", 9)
		send(t, e, ev)
		f := strings.Join(e.Faults(), "")
		if !strings.Contains(f, msg) {
			t.Errorf("%s: fault %q, want %q", ev, f, msg)
		}
		want(t, e, "N", -1)
		send(t, e, "w.REQ")
		e.Advance(time.Second)
		want(t, e, "N", -1)
	}
}

func TestEventBlocks(t *testing.T) {
	e := engine(t, `
APPLICATION M
FBS rend : E_REND; ctu : E_CTU(PV := 2); rt : E_R_TRIG; ft : E_F_TRIG; d : E_DELAY(DT := T#1s); dm : E_DEMUX(K := 2);
  r : READ_BOOL(POINT := 'In'); END_FBS
EVENT_CONNECTIONS r.IND TO rt.EI; r.IND TO ft.EI; END_CONNECTIONS
DATA_CONNECTIONS r.OUT TO rt.QI; r.OUT TO ft.QI; END_CONNECTIONS
END_APPLICATION`)
	count := func(ev string, w uint64) {
		t.Helper()
		if n, err := e.Count(ev); err != nil || n != w {
			t.Errorf("%s = %d (%v), want %d", ev, n, err, w)
		}
	}
	send(t, e, "rend.EI1", "rend.EI1")
	count("rend.EO", 0)
	send(t, e, "rend.EI2")
	count("rend.EO", 1)
	send(t, e, "rend.EI1", "rend.R", "rend.EI2")
	count("rend.EO", 1)
	send(t, e, "ctu.CU")
	want(t, e, "ctu.Q", false)
	send(t, e, "ctu.CU")
	want(t, e, "ctu.Q", true)
	count("ft.EO", 0) // an input that starts FALSE has not fallen
	e.SetPoint("In", true)
	e.SetPoint("In", true) // no change, no event
	count("rt.EO", 1)
	e.SetPoint("In", false)
	count("rt.EO", 1)
	count("ft.EO", 1)
	send(t, e, "dm.EI")
	count("dm.EO2", 1)
	send(t, e, "d.START")
	e.Advance(600 * time.Millisecond)
	send(t, e, "d.START") // already running: does not restart
	e.Advance(400 * time.Millisecond)
	count("d.EO", 1)
	send(t, e, "d.START", "d.STOP")
	e.Advance(5 * time.Second)
	count("d.EO", 1)
}

func TestDiagnostics(t *testing.T) {
	body := func(alg, trans string) string {
		return "FUNCTION_BLOCK F\nEVENT_INPUT E WITH V; END_EVENT\nVAR_INPUT V : REAL; END_VAR\nVAR N : INT; END_VAR\nEC_STATES S; T : Do; END_STATES\nEC_TRANSITIONS " + trans + " END_TRANSITIONS\nALGORITHM Do IN ST:\n  " + alg + "\nEND_ALGORITHM\nEND_FUNCTION_BLOCK\n"
	}
	app := func(fbs, ev, data string) string {
		return "APPLICATION M\nFBS " + fbs + " END_FBS\nEVENT_CONNECTIONS\n" + ev + "\nEND_CONNECTIONS\nDATA_CONNECTIONS\n" + data + "\nEND_CONNECTIONS\nEND_APPLICATION\n"
	}
	ok := app("f : F;", "", "")
	for _, c := range []struct{ name, src, want string }{
		{"algorithm error lands on its line", body("N := bogus;", "S TO T := E;") + ok, "a.fb:8:"},
		{"algorithm syntax", body("N := ;", "S TO T := E;") + ok, "a.fb:8:"},
		{"guard error", body("N := 1;", "S TO T := E [V > nope];") + ok, "a.fb:6:"},
		{"unknown event", body("N := 1;", "S TO T := V;") + ok, "unknown input event V"},
		{"endless loop", body("N := 1;", "S TO T := 1; T TO S := 1;") + ok, "never ends"},
		{"unknown type", app("f : Nope;", "", ""), "unknown type Nope"},
		{"unknown pin", app("s : E_SPLIT;", "s.EO3 TO s.EI;", ""), "s.EO3 is not an event source"},
		{"two sources", app("a : READ_REAL(POINT := 'X'); w : WRITE_REAL(POINT := 'X');", "", "a.OUT TO w.IN;\na.OUT TO w.IN;"), "already has a source"},
		{"type mismatch", app("a : READ_REAL(POINT := 'X'); w : WRITE_INT(POINT := 'N');", "", "a.OUT TO w.IN;"), "cannot connect a.OUT (REAL)"},
		{"missing point", app("a : READ_REAL(POINT := 'Nope');", "", ""), `no point "Nope"`},
		{"wrong point type", app("a : READ_REAL(POINT := 'N');", "", ""), "use READ_INT"},
		{"recursion", "FUNCTION_BLOCK R EVENT_INPUT E; END_EVENT FBS r : R; END_FBS END_FUNCTION_BLOCK\n" + app("r : R;", "", ""), "contains itself"},
		{"unterminated", "FUNCTION_BLOCK R (* oops", "unterminated comment"},
		{"adapters", "FUNCTION_BLOCK R PLUGS END_PLUGS", "not supported yet"},
	} {
		p := load(t, map[string]string{"a.fb": c.src})
		if err := p.Err(); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.name, err, c.want)
		}
	}
}

// Truncating a valid file anywhere must give an error, never a panic or hang.
func TestParserSurvivesTruncation(t *testing.T) {
	for _, f := range []string{"tank/blocks.fb", "tank/app.fb"} {
		b, _ := fs.ReadFile(examples.FS, f)
		for i := range b {
			lang.Parse(f, string(b[:i]))
		}
	}
}

func TestSTLibrary(t *testing.T) {
	p := load(t, map[string]string{
		"lib/u.st": "FUNCTION Twice : REAL\nVAR_INPUT x : REAL; END_VAR\nTwice := x * 2.0;\nEND_FUNCTION\n",
		"a.fb": `
FUNCTION_BLOCK F
EVENT_INPUT E WITH V; END_EVENT
EVENT_OUTPUT C WITH O; END_EVENT
VAR_INPUT V : REAL; END_VAR
VAR_OUTPUT O : REAL; END_VAR
EC_STATES S; T : Do -> C; END_STATES
EC_TRANSITIONS S TO T := E; T TO S := 1; END_TRANSITIONS
ALGORITHM Do IN ST: O := Twice(V); END_ALGORITHM
END_FUNCTION_BLOCK
APPLICATION M FBS f : F(V := 4.0); END_FBS END_APPLICATION`})
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	send(t, e, "f.E")
	want(t, e, "f.O", 8.0)
}

func tank(t *testing.T) *project.Project {
	sub, _ := fs.Sub(examples.FS, "tank")
	p, err := project.Load(sub)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func eventually(t *testing.T, what string, f func() bool) {
	t.Helper()
	for end := time.Now().Add(8 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		if f() {
			return
		}
	}
	t.Fatal("timed out: " + what)
}

// Two engines joined by real sockets behave as the one-process run does.
func TestDistributed(t *testing.T) {
	p := tank(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listen := func() net.Listener {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	lc, lp := listen(), listen()
	toPlant, toCtrl := link.NewPeer("PLANT", lp.Addr().String()), link.NewPeer("CTRL", lc.Addr().String())
	ctrl, err := p.Engine("CTRL", func(_ string, m runtime.Message) { toPlant.Send(m) })
	if err != nil {
		t.Fatal(err)
	}
	plant, err := p.Engine("PLANT", func(_ string, m runtime.Message) { toCtrl.Send(m) })
	if err != nil {
		t.Fatal(err)
	}
	go link.Serve(ctx, lc, "CTRL", p.Hash, ctrl.Receive, t.Logf)
	go link.Serve(ctx, lp, "PLANT", p.Hash, plant.Receive, t.Logf)
	go toPlant.Run(ctx, "CTRL", p.Hash, func() runtime.Message { return ctrl.Outbound("PLANT") }, t.Logf)
	go toCtrl.Run(ctx, "PLANT", p.Hash, func() runtime.Message { return plant.Outbound("CTRL") }, t.Logf)
	eventually(t, "links up", func() bool { return toPlant.Up() && toCtrl.Up() })
	ctrl.Advance(0)
	send(t, ctrl, "ctl.START")
	plant.Advance(16 * time.Second) // 50% -> 82%
	eventually(t, "pump command reaches the plant", func() bool { v, _, _ := plant.Get("tank.RUN"); return v.B })
	plant.Advance(11 * time.Second)
	eventually(t, "pump stops at the low level", func() bool { v, _, _ := ctrl.Get("PumpRun"); return !v.B })
	if _, _, err := ctrl.Get("Level"); err == nil {
		t.Error("CTRL holds PLANT's point")
	}
	if err := ctrl.Receive(runtime.Message{Values: map[string]any{"ctl.HI": 1.0}}); err == nil {
		t.Error("a peer overwrote an input it does not feed")
	}

	// A device running other sources is refused.
	stale := link.NewPeer("PLANT", lp.Addr().String())
	refused := make(chan struct{}, 9)
	go stale.Run(ctx, "CTRL", "other", func() runtime.Message { return runtime.Message{} }, func(f string, a ...any) {
		if strings.Contains(f, "retrying") {
			refused <- struct{}{}
		}
	})
	select {
	case <-refused:
	case <-time.After(5 * time.Second):
		t.Error("a different application version was accepted")
	}
}

func TestServerPermissions(t *testing.T) {
	p := tank(t)
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	e.Advance(0)
	h := server.New(server.Options{Project: p, Engine: e, Token: "s3cret"})
	post := func(path, body, tok, ct string) int {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("Content-Type", ct)
		r.Header.Set("Authorization", "Bearer "+tok)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	const js = "application/json"
	for _, c := range []struct {
		path, body, tok, ct string
		code                int
	}{
		{"/api/point", `{"name":"HighSP","value":70}`, "s3cret", js, 200},
		{"/api/point", `{"name":"HighSP","value":70}`, "wrong", js, 401},
		{"/api/point", `{"name":"HighSP","value":70}`, "s3cret", "text/plain", 415},
		{"/api/point", `{"name":"HighSP","value":"abc"}`, "s3cret", js, 400},
		{"/api/point", `{"name":"PumpRun","value":true}`, "s3cret", js, 403},
		{"/api/point", `{"name":"Nope","value":1}`, "s3cret", js, 404},
		{"/api/event", `{"name":"ctl.START"}`, "s3cret", js, 200},
		{"/api/event", `{"name":"tank.PUMP"}`, "s3cret", js, 403},
	} {
		if got := post(c.path, c.body, c.tok, c.ct); got != c.code {
			t.Errorf("%s %s (%s): %d, want %d", c.path, c.body, c.ct, got, c.code)
		}
	}
	want(t, e, "HighSP", 70.0)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/state", nil))
	var s runtime.Snapshot
	if b, _ := io.ReadAll(w.Body); json.Unmarshal(b, &s) != nil || len(s.Points) != 7 {
		t.Errorf("snapshot has %d points", len(s.Points))
	}
}

// Export, import and export again: the text parses and nothing changes.
func TestFBTRoundTrip(t *testing.T) {
	p := tank(t)
	for _, n := range []string{"pumpctl", "highalarm", "tanksim", "e_r_trig", "e_ctu"} {
		var a, b strings.Builder
		if err := fbt.Export(&a, p.Result.Types[n].Decl, "2026-01-01"); err != nil {
			t.Fatal(err)
		}
		_, src, err := fbt.Import(strings.NewReader(a.String()))
		if err != nil {
			t.Fatalf("%s: %v", n, err)
		}
		ts, err := lang.Parse("x", src)
		if err != nil {
			t.Fatal(err)
		}
		if err := fbt.Export(&b, ts[0], "2026-01-01"); err != nil {
			t.Fatal(err)
		}
		if a.String() != b.String() {
			t.Errorf("%s changed:\n%s\n---\n%s", n, a.String(), b.String())
		}
	}
}

// Real time: a nautilus driver sees outputs, feeds inputs, and gets the init
// values on shutdown.
func TestRunWithNautilusDriver(t *testing.T) {
	p := load(t, map[string]string{"a.fb": `
APPLICATION M
FBS r : READ_BOOL(POINT := 'In'); w : WRITE_BOOL(POINT := 'Out'); END_FBS
EVENT_CONNECTIONS r.IND TO w.REQ; END_CONNECTIONS
DATA_CONNECTIONS r.OUT TO w.IN; END_CONNECTIONS
END_APPLICATION`})
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	d := &fake{in: make(chan bool, 1), out: make(chan bool, 100)}
	d.in <- true
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{}, 2)
	go func() { e.Run(ctx); done <- struct{}{} }()
	go func() { e.Drive(ctx, d, "D", time.Millisecond, nil); done <- struct{}{} }()
	last := false
	eventually(t, "output follows input", func() bool {
		for len(d.out) > 0 {
			last = <-d.out
		}
		return last
	})
	cancel()
	<-done
	<-done
	for len(d.out) > 0 {
		last = <-d.out
	}
	if last {
		t.Error("shutdown left the output on")
	}
}

type fake struct {
	in  chan bool
	cur bool
	out chan bool
}

func (f *fake) ReadInputs() (nio.Values, error) {
	select {
	case f.cur = <-f.in:
	default:
	}
	return nio.Values{"In": f.cur}, nil
}
func (f *fake) WriteOutputs(v nio.Values) error { f.out <- v["Out"].(bool); return nil }
