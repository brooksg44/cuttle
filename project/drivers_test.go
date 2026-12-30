package project_test

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/brooksg44/cuttle/examples"
	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/runtime"
	"github.com/brooksg44/cuttle/server"
	"github.com/joyautomation/nautilus/modbus/slave"
)

const mbYAML = `
devices:
  - name: D
    driver: { type: modbus, manifest: m.yaml, scan-rate: 10ms }
`

func startSlave(t *testing.T, addr string) *slave.Server {
	t.Helper()
	s := slave.NewServer(addr, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	return s
}

func portOf(s *slave.Server) string { return s.Addr()[strings.LastIndex(s.Addr(), ":")+1:] }

type rig struct {
	t    *testing.T
	e    *runtime.Engine
	f    []*project.Connected
	p    *project.Project
	stop func()
}

// run is what `cuttle run` does with a driver.
func run(t *testing.T, p *project.Project) *rig {
	t.Helper()
	for _, d := range p.Diags {
		t.Log(d)
	}
	e, err := p.Engine("", nil)
	if err != nil {
		t.Fatal(err)
	}
	f, err := p.Connect("", slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := e.Prime(ctx, f[0], f[0].Device, 5*time.Second); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 2)
	go func() {
		e.Drive(ctx, f[0], f[0].Device, project.Period, func(err error) { t.Log("driver:", err) })
		f[0].Stop()
		done <- struct{}{}
	}()
	go func() { e.Run(ctx); done <- struct{}{} }()
	stopped := false
	r := &rig{t, e, f, p, func() {
		if !stopped {
			stopped = true
			cancel()
			<-done
			<-done
		}
	}}
	t.Cleanup(r.stop)
	return r
}

func example(t *testing.T, port string) *project.Project {
	files := map[string]string{}
	es, _ := fs.ReadDir(examples.FS, "modbus")
	for _, e := range es {
		b, _ := fs.ReadFile(examples.FS, "modbus/"+e.Name())
		files[e.Name()] = string(b)
	}
	m := "modbus_manifest.yaml"
	files[m] = strings.Replace(files[m], "port: 5020", "retrymin: 50ms, port: "+port, 1)
	files["cuttle.yaml"] = strings.Replace(files["cuttle.yaml"], "100ms", "10ms", 1)
	return load(t, files)
}

func TestModbusPump(t *testing.T) {
	s := startSlave(t, "")
	defer func() { s.Stop() }()
	u := s.Unit(1)
	u.SetInput(0, 555)
	r := run(t, example(t, portOf(s)))
	eventually(t, "the application starts", func() bool { n, _ := r.e.Count("level.IND"); return n > 0 })
	n, _ := r.e.Count("level.IND")
	if v, _, _ := r.e.Get("level.OUT"); n != 1 || math.Abs(v.F-55.5) > 1e-9 {
		t.Errorf("after %d events Level is %v; the first should bring the device's 55.5", n, v.F)
	}
	send(t, r.e, "ctl.START")
	u.SetInput(0, 820)
	eventually(t, "high level starts the pump", func() bool { return u.Coil(0) })
	u.SetInput(0, 290)
	eventually(t, "low level stops it", func() bool { return !u.Coil(0) })
	u.SetInput(0, 900)
	eventually(t, "pump on again", func() bool { return u.Coil(0) })

	// The device goes away: logic is told, and the last value is marked.
	addr := s.Addr()
	s.Stop()
	eventually(t, "logic sees the outage", func() bool { st, _ := r.e.State("ctl"); return st == "STOPPED" })
	h := server.New(server.Options{Project: r.p, Engine: r.e, Fields: r.f})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/state", nil))
	var st struct {
		Quality map[string]string
		Sources []struct{ State string }
	}
	if err := json.Unmarshal(w.Body.Bytes(), &st); err != nil || st.Quality["Level"] == "" || len(st.Sources) != 1 || st.Sources[0].State == "connected" {
		t.Errorf("outage not reported: %+v %v", st, err)
	}

	// It returns with the pump coil still on: cuttle's FALSE must reach it.
	s = startSlave(t, addr)
	u = s.Unit(1)
	u.SetInput(0, 900)
	u.SetCoil(0, true)
	eventually(t, "pump forced off after the outage", func() bool { return !u.Coil(0) })
	if on, _, _ := r.e.Get("PumpRun"); on.B {
		t.Error("pump restarted without START")
	}
	eventually(t, "online", func() bool { v, _, _ := r.e.Get("rtu__Online"); return v.B })
	send(t, r.e, "ctl.START")
	eventually(t, "pump runs", func() bool { return u.Coil(0) })
	r.stop() // returns only once the device has the safe value
	if u.Coil(0) {
		t.Error("shutdown left the pump running")
	}
}

const mbApp = `
FUNCTION_BLOCK Bad
EVENT_INPUT GO; END_EVENT
VAR A : ARRAY[0..2] OF INT; I : INT := 7; END_VAR
EC_STATES S; T : Do; END_STATES
EC_TRANSITIONS S TO T := GO; END_TRANSITIONS
ALGORITHM Do IN ST: A[I] := 1; END_ALGORITHM
END_FUNCTION_BLOCK
APPLICATION M
FBS r : READ_REAL(POINT := 'F'); w : WRITE_REAL(POINT := 'G'); i : READ_DINT(POINT := 'L'); j : WRITE_DINT(POINT := 'K');
  b : READ_BOOL(POINT := 'B9'); c : WRITE_BOOL(POINT := 'C'); bad : Bad; END_FBS
EVENT_CONNECTIONS r.IND TO w.REQ; i.IND TO j.REQ; b.IND TO c.REQ; END_CONNECTIONS
DATA_CONNECTIONS r.OUT TO w.IN; i.OUT TO j.IN; b.OUT TO c.IN; END_CONNECTIONS
END_APPLICATION`

// Every width goes round: device to point to block to point to device. No
// point is declared in cuttle.yaml.
func TestModbusFormatsAndFault(t *testing.T) {
	s := startSlave(t, "")
	defer s.Stop()
	u := s.Unit(3)
	f := math.Float32bits(-12.75)
	u.SetHolding(10, uint16(f)) // little word order
	u.SetHolding(11, uint16(f>>16))
	n := int32(-70000)
	u.SetHolding(12, uint16(uint32(n)))
	u.SetHolding(13, uint16(uint32(n)>>16))
	u.SetHolding(14, 1<<9)
	r := run(t, load(t, map[string]string{"cuttle.yaml": mbYAML, "a.fb": mbApp, "m.yaml": `
sources:
  - { id: d, host: 127.0.0.1, port: ` + portOf(s) + `, unitid: 3, wordorder: little }
tags:
  - { name: F, source: d, table: holding, address: 10, format: float32 }
  - { name: L, source: d, table: holding, address: 12, format: int32 }
  - { name: B9, source: d, table: holding, address: 14, format: "bit:9" }
  - { name: G, source: d, table: holding, address: 20, format: float32, writable: true }
  - { name: K, source: d, table: holding, address: 22, format: int32, writable: true }
  - { name: C, source: d, table: coil, address: 5, format: bool, writable: true }
`}))
	eventually(t, "values cross", func() bool {
		return u.Holding(20) == uint16(f) && u.Holding(21) == uint16(f>>16) && u.Holding(22) == uint16(uint32(n)) && u.Holding(23) == uint16(uint32(n)>>16) && u.Coil(5)
	})

	// A transmitter reporting NaN must not break the API.
	nan := math.Float32bits(float32(math.NaN()))
	u.SetHolding(10, uint16(nan))
	u.SetHolding(11, uint16(nan>>16))
	h := server.New(server.Options{Project: r.p, Engine: r.e, Fields: r.f})
	eventually(t, "NaN is shown", func() bool {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/api/state", nil))
		return json.Valid(w.Body.Bytes()) && strings.Contains(w.Body.String(), `"value":"NaN"`)
	})

	// An algorithm error drives the device's outputs to init.
	send(t, r.e, "bad.GO")
	eventually(t, "fault clears the outputs", func() bool { return !u.Coil(5) && u.Holding(22) == 0 && u.Holding(21) == 0 })
}

func TestModbusChecks(t *testing.T) {
	const src = "sources:\n  - { id: d, host: h }\ntags:\n"
	app := "APPLICATION M FBS s : E_SPLIT; END_FBS EVENT_CONNECTIONS s.EO1 TO s.EI; END_CONNECTIONS END_APPLICATION"
	for _, c := range []struct{ points, manifest, want string }{
		{"", src + "  - { name: A, source: nope, table: holding, address: 1, format: int16 }", "m.yaml:4:"},
		{"", src + "  - { name: A, source: d, table: holding, adress: 1 }", "m.yaml:4:"},
		{"", src + "  - { name: A, source: d, table: input, address: 1, format: int16, writable: true }", "m.yaml:4:"},
		{"{ name: A, role: output, type: INT }", src + "  - { name: A, source: d, table: input, address: 1, format: int16 }", "makes it an input"},
		{"{ name: a, role: input, type: INT }", src + "  - { name: A, source: d, table: input, address: 1, format: int16 }", "spelled A"},
		{"{ name: A, role: input, type: INT }", src + "  - { name: A, source: d, table: input, address: 1, format: uint16 }", "use UINT"},
		{"{ name: A, role: input, type: INT }", src + "  - { name: A, source: d, table: input, address: 1, format: int16, scale: 0.1 }", "use REAL"},
		{"{ name: A, role: input, type: BOOL }", src + "  - { name: A, source: d, table: input, address: 1, format: int16 }", "use INT"},
		{"{ name: A, role: output, type: DINT }", src + "  - { name: A, source: d, table: holding, address: 1, format: int16, writable: true }", "warning: point A: DINT holds values"},
		{"{ name: Z, role: input, type: INT }", src, "warning: point Z is not in m.yaml"},
	} {
		y := mbYAML
		if c.points != "" {
			y += "    points: [ " + c.points + " ]\n"
		}
		p := load(t, map[string]string{"cuttle.yaml": y, "m.yaml": c.manifest, "a.fb": app})
		var all []string
		for _, d := range p.Diags {
			all = append(all, d.Error())
		}
		if !strings.Contains(strings.Join(all, "\n"), c.want) {
			t.Errorf("%s\n%s: got %q, want %q", c.points, c.manifest, all, c.want)
		}
	}
	p := load(t, map[string]string{"cuttle.yaml": strings.Replace(mbYAML, "m.yaml", "../m.yaml", 1), "a.fb": app})
	if p.Err() == nil {
		t.Error("a manifest outside the project was accepted")
	}
}
