// Package acceptance runs *_test.yaml files against a project on a virtual
// clock: a ten-second delay is asserted exactly and takes microseconds.
package acceptance

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/project"
	"github.com/brooksg44/cuttle/runtime"
	"github.com/joyautomation/nautilus/lang/ir"
	"gopkg.in/yaml.v3"
)

type Step struct {
	Given   map[string]any    `yaml:"given"`   // points to write
	Send    []string          `yaml:"send"`    // input events, in order
	Advance string            `yaml:"advance"` // Go duration: 500ms, 10s, 1m30s
	Until   string            `yaml:"until"`   // instead of advance: at most this long, until expect holds
	Always  map[string]any    `yaml:"always"`  // like expect, checked every 100 ms of advance
	Expect  map[string]any    `yaml:"expect"`  // points and inst.VAR
	States  map[string]string `yaml:"states"`  // basic block -> EC state
	Events  map[string]uint64 `yaml:"events"`  // inst.EVENT -> occurrences during this step
	Fault   string            `yaml:"fault"`   // text the halted resource's fault must contain
}

type Test struct {
	Name  string `yaml:"name"`
	Steps []Step `yaml:"steps"`
}

type file struct {
	Tests []Test `yaml:"tests"`
}

type Result struct {
	File, Name string
	Failures   []string
}

// Tests loads every *_test.yaml at the project root.
func Tests(p *project.Project) (map[string][]Test, []string, error) {
	files, err := fs.Glob(p.FS, "*_test.yaml")
	if err != nil {
		return nil, nil, err
	}
	sort.Strings(files)
	out := map[string][]Test{}
	for _, f := range files {
		b, err := fs.ReadFile(p.FS, f)
		if err != nil {
			return nil, nil, err
		}
		var x file
		d := yaml.NewDecoder(bytes.NewReader(b))
		d.KnownFields(true)
		if err := d.Decode(&x); err != nil {
			return nil, nil, fmt.Errorf("%s: %w", f, err)
		}
		out[f] = x.Tests
	}
	return out, files, nil
}

// Run executes one test on a fresh engine with every device in process.
func Run(p *project.Project, t Test) (fails []string) {
	e, err := p.Engine("", nil)
	if err != nil {
		return []string{err.Error()}
	}
	e.Advance(0)
	for i, s := range t.Steps {
		bad := func(f string, a ...any) { fails = append(fails, fmt.Sprintf("step %d: ", i+1)+fmt.Sprintf(f, a...)) }
		before := map[string]uint64{}
		for ev := range s.Events {
			n, err := e.Count(ev)
			if err != nil {
				bad("events: %v", err)
			}
			before[ev] = n
		}
		if err := e.SetPoints(s.Given); err != nil {
			bad("given: %v", err)
		}
		for _, ev := range s.Send {
			if err := e.SendEvent(ev); err != nil {
				bad("send: %v", err)
			}
		}
		if s.Advance != "" {
			d, err := time.ParseDuration(s.Advance)
			if err != nil || d < 0 {
				bad("advance: %q is not a duration like 500ms or 10s", s.Advance)
				return fails
			}
			if len(s.Always) > 0 {
				for at := time.Duration(0); at < d; {
					n := min(d-at, tick)
					e.Advance(n)
					at += n
					if err := all(e, s.Always); err != nil {
						bad("%v into the step: %v", at, err)
						break
					}
				}
			} else {
				e.Advance(d)
			}
		}
		if s.Until != "" {
			d, err := time.ParseDuration(s.Until)
			if err != nil || d < 0 {
				bad("until: %q is not a duration like 500ms or 10s", s.Until)
				return fails
			}
			for at := time.Duration(0); at < d && all(e, s.Expect) != nil; at += tick {
				e.Advance(tick)
			}
		}
		for _, n := range keys(s.Expect) {
			if err := match(e, n, s.Expect[n]); err != nil {
				bad("%v", err)
			}
		}
		for _, n := range keys(s.States) {
			got, err := e.State(n)
			if err != nil {
				bad("states: %v", err)
			} else if !strings.EqualFold(got, s.States[n]) {
				bad("%s is in state %s, want %s", n, got, s.States[n])
			}
		}
		for _, n := range keys(s.Events) {
			if after, err := e.Count(n); err == nil && after-before[n] != s.Events[n] {
				bad("%s occurred %d times, want %d", n, after-before[n], s.Events[n])
			}
		}
		faults := strings.Join(e.Faults(), "; ")
		if s.Fault == "" && faults != "" {
			bad("device halted: %s", faults)
			return fails
		}
		if s.Fault != "" && !strings.Contains(faults, s.Fault) {
			bad("fault is %q, want one containing %q", faults, s.Fault)
		}
	}
	return fails
}

const tick = 100 * time.Millisecond

// all is the first expectation in m that doesn't hold.
func all(e *runtime.Engine, m map[string]any) error {
	for _, n := range keys(m) {
		if err := match(e, n, m[n]); err != nil {
			return err
		}
	}
	return nil
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// match checks one expectation: a plain value, or a map of gt, ge, lt, le,
// and near with tol.
func match(e *runtime.Engine, name string, want any) error {
	got, t, err := e.Get(name)
	if err != nil {
		return err
	}
	m, isMap := want.(map[string]any)
	if !isMap || t.Kind == ir.TypeStruct {
		w, err := compile.FromAny(t, want)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if !reflect.DeepEqual(compile.ToAny(got), compile.ToAny(w)) {
			return fmt.Errorf("%s is %v, want %v", name, compile.ToAny(got), compile.ToAny(w))
		}
		return nil
	}
	val := func(a any) (float64, error) {
		v, err := compile.FromAny(t, a)
		return num(v), err
	}
	g := num(got)
	if math.IsNaN(g) {
		return fmt.Errorf("%s is %v: comparisons need a finite number or TIME", name, compile.ToAny(got))
	}
	tol := 0.0
	if x, ok := m["tol"]; ok {
		if tol, err = val(x); err != nil {
			return fmt.Errorf("%s: tol: %w", name, err)
		}
	}
	var errs []error
	for _, op := range keys(m) {
		if op == "tol" {
			continue
		}
		w, err := val(m[op])
		if err != nil {
			return fmt.Errorf("%s: %s: %w", name, op, err)
		}
		ok := false
		switch op {
		case "gt":
			ok = g > w
		case "ge":
			ok = g >= w
		case "lt":
			ok = g < w
		case "le":
			ok = g <= w
		case "near":
			ok = math.Abs(g-w) <= tol
		default:
			return fmt.Errorf("%s: unknown matcher %s (gt, ge, lt, le, near with tol)", name, op)
		}
		if !ok {
			errs = append(errs, fmt.Errorf("%s is %v, want %s %v", name, compile.ToAny(got), op, m[op]))
		}
	}
	return errors.Join(errs...)
}

func num(v ir.Value) float64 {
	switch v.Kind {
	case ir.TypeInt, ir.TypeTime:
		return float64(v.I)
	case ir.TypeReal:
		return v.F
	}
	return math.NaN()
}
