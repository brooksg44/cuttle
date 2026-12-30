// Package runtime executes a compiled application: event queues, execution
// control charts, timers and the point table. There is no scan. A block runs
// when an event reaches it and at no other time.
package runtime

import (
	"container/heap"
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/lang"
	"github.com/joyautomation/nautilus/lang/ir"
)

const (
	// maxTransitions bounds one block's reaction to one event.
	maxTransitions = 1000
	// maxInstant bounds the events a device may process without time passing.
	// A feedback loop of events would otherwise spin forever.
	maxInstant = 100_000
	traceLen   = 200
)

type Place struct{ Device, Resource string }

// Role says who writes a point.
type Role string

const (
	Input    Role = "input"    // the field driver (or a simulation block)
	Output   Role = "output"   // the application; driven to the field
	Setpoint Role = "setpoint" // an operator, through the API
)

type PointDef struct {
	Name, Device string
	Role         Role
	Type         *ir.Type
	Init         ir.Value
	Unit, Desc   string
}

type point struct {
	PointDef
	val  ir.Value
	subs []func()
}

// Message carries one emission across a resource or device boundary: the
// data published WITH the event, then the events. They travel together, so a
// receiver never sees an event ahead of its data.
type Message struct {
	Values map[string]any `json:"v,omitempty"` // "inst.PIN" -> value
	Events []string       `json:"e,omitempty"` // "inst.EVENT"
}

type Options struct {
	App    *compile.Type
	Place  func(instance string) Place
	Device string // run only this device; "" runs them all in one process
	Points []PointDef
	// Send delivers a message to a device outside this process. It is called
	// with the engine locked and must not block.
	Send func(device string, m Message)
}

type resource struct {
	name    Place
	queue   []item
	instant int
	fault   string
}

type item struct {
	to   *inst
	ei   int
	sets []setPin
}

type setPin struct {
	to   *inst
	slot int
	val  ir.Value
}

// source is where a data input reads from: a sibling's published output, or
// (inner) the enclosing composite's own sampled input.
type source struct {
	from  *inst
	slot  int
	inner bool
}

func (s source) read() ir.Value {
	if s.inner {
		return s.from.frame.Slots[s.slot]
	}
	return s.from.pub[s.slot]
}

type dest struct {
	to *inst
	ei int
	// up: ei is an output event of to, the enclosing composite
	up bool
}

type remotePin struct {
	fromSlot int
	to       *inst // nil when the target lives in another process
	slot     int
	device   string
	name     string
}

type remoteEvent struct {
	to     *inst
	ei     int
	device string
	name   string
}

type inst struct {
	path  string
	t     *compile.Type
	res   *resource
	frame *ir.Frame
	pub   []ir.Value // outputs as last published
	src   map[int]source
	up    map[int]source   // composite: output slot -> inner source
	mir   map[int]ir.Value // inputs fed across a resource boundary
	dests [][]dest
	inEv  [][]dest // composite: boundary input event -> inner blocks
	rpins []remotePin
	revs  [][]remoteEvent
	kids  []*inst
	state int
	svc   Service
	ctx   *Ctx
	nIn   []uint64
	nOut  []uint64
}

type timer struct {
	at, seq int64
	res     *resource
	f       func()
	dead    bool
}

type timers []*timer

func (h timers) Len() int { return len(h) }
func (h timers) Less(i, j int) bool {
	return h[i].at < h[j].at || h[i].at == h[j].at && h[i].seq < h[j].seq
}
func (h timers) Swap(i, j int) { h[i], h[j] = h[j], h[i] }
func (h *timers) Push(x any)   { *h = append(*h, x.(*timer)) }
func (h *timers) Pop() any {
	o := *h
	x := o[len(o)-1]
	*h = o[:len(o)-1]
	return x
}

// Trace is one event delivered to or emitted by a top-level instance.
type Trace struct {
	Ms    int64  `json:"ms"`
	Event string `json:"event"`
}

// Engine runs every resource of the devices in this process on one thread,
// which is what makes a run repeatable under the virtual clock.
type Engine struct {
	mu       sync.Mutex
	opt      Options
	now      int64
	seq      int64
	res      []*resource
	top      []*inst
	byPath   map[string]*inst
	points   map[string]*point
	order    []*point
	timers   timers
	wake     chan struct{}
	started  bool
	stopped  bool
	real     bool
	overruns uint64
	divZero  uint64
	version  uint64
	trace    []Trace
	halted   map[string]bool
	late     []func()     // run once the current reaction's point writes are all in
	busy     atomic.Int64 // UnixMilli when the current turn began, 0 when idle
}

// Alive is false while one turn has run for over two seconds: an algorithm is
// stuck. Drivers stop refreshing outputs then, so a device's own watchdog can
// trip instead of being fed by a dead program.
func (e *Engine) Alive() bool {
	b := e.busy.Load()
	return b == 0 || time.Now().UnixMilli()-b < 2000
}

// turn takes the engine for one burst of execution; call the result to end it.
func (e *Engine) turn() (done func()) {
	e.mu.Lock()
	e.busy.Store(time.Now().UnixMilli())
	return func() {
		e.busy.Store(0)
		e.mu.Unlock()
	}
}

// host answers an algorithm's calls out. 61499 has no global variables, so
// time is all there is.
type host struct{ e *Engine }

func (h host) NowMs() int64 { return h.e.now }
func (h host) DivZero()     { h.e.divZero++ }
func (h host) Now() time.Time {
	if h.e.real {
		return time.Now()
	}
	return time.UnixMilli(h.e.now).UTC() // a test reads the same calendar everywhere
}
func (host) ReadGlobal(n string) (ir.Value, error) {
	return ir.Value{}, fmt.Errorf("no global variable %s", n)
}
func (host) WriteGlobal(n string, _ ir.Value) error { return fmt.Errorf("no global variable %s", n) }

func New(o Options) (*Engine, error) {
	e := &Engine{opt: o, byPath: map[string]*inst{}, points: map[string]*point{}, wake: make(chan struct{}, 1), halted: map[string]bool{}}
	for _, d := range o.Points {
		if o.Device != "" && !strings.EqualFold(d.Device, o.Device) {
			continue
		}
		p := &point{PointDef: d, val: ir.CopyValue(d.Init)}
		e.points[compile.Key(d.Name)] = p
		e.order = append(e.order, p)
	}
	local := func(p Place) bool { return o.Device == "" || strings.EqualFold(p.Device, o.Device) }
	resOf := func(p Place) *resource {
		for _, r := range e.res {
			if r.name == p {
				return r
			}
		}
		r := &resource{name: p}
		e.res = append(e.res, r)
		return r
	}
	app := o.App
	insts := make([]*inst, len(app.Insts))
	for i, d := range app.Insts {
		p := o.Place(d.Name)
		if !local(p) {
			continue
		}
		in, err := e.build(d.Name, d, resOf(p))
		if err != nil {
			return nil, err
		}
		insts[i] = in
		e.top = append(e.top, in)
	}
	for _, c := range app.DConns {
		s, d := insts[c.Src.Inst], insts[c.Dst.Inst]
		ps, pd := o.Place(app.Insts[c.Src.Inst].Name), o.Place(app.Insts[c.Dst.Inst].Name)
		if ps == pd {
			if s != nil {
				d.src[c.Dst.Pin] = source{from: s, slot: c.Src.Pin}
			}
			continue
		}
		if d != nil {
			d.mir[c.Dst.Pin] = d.frame.Slots[c.Dst.Pin]
		}
		if s != nil {
			dt := app.Insts[c.Dst.Inst].Type
			s.rpins = append(s.rpins, remotePin{fromSlot: c.Src.Pin, to: d, slot: c.Dst.Pin, device: pd.Device,
				name: app.Insts[c.Dst.Inst].Name + "." + dt.Prog.Slots[c.Dst.Pin].Name})
		}
	}
	for _, c := range app.EConns {
		s, d := insts[c.Src.Inst], insts[c.Dst.Inst]
		if s == nil {
			continue
		}
		pd := o.Place(app.Insts[c.Dst.Inst].Name)
		if s.res.name == pd {
			s.dests[c.Src.Pin] = append(s.dests[c.Src.Pin], dest{to: d, ei: c.Dst.Pin})
			continue
		}
		s.revs[c.Src.Pin] = append(s.revs[c.Src.Pin], remoteEvent{to: d, ei: c.Dst.Pin, device: pd.Device,
			name: app.Insts[c.Dst.Inst].Name + "." + app.Insts[c.Dst.Inst].Type.EI[c.Dst.Pin].Name})
	}
	return e, nil
}

func (e *Engine) build(path string, d compile.Instance, res *resource) (*inst, error) {
	t := d.Type
	in := &inst{path: path, t: t, res: res, frame: ir.NewFrame(t.Prog),
		src: map[int]source{}, up: map[int]source{}, mir: map[int]ir.Value{},
		dests: make([][]dest, len(t.EO)), revs: make([][]remoteEvent, len(t.EO)), inEv: make([][]dest, len(t.EI)),
		nIn: make([]uint64, len(t.EI)), nOut: make([]uint64, len(t.EO))}
	for _, p := range d.Params {
		in.frame.Slots[p.Slot] = ir.CopyValue(p.Value)
	}
	in.pub = make([]ir.Value, len(in.frame.Slots))
	for _, p := range t.Out {
		in.pub[p.Slot] = ir.CopyValue(in.frame.Slots[p.Slot])
	}
	e.byPath[compile.Key(path)] = in
	switch t.Kind {
	case lang.Service:
		f := serviceFor(t)
		if f == nil {
			return nil, fmt.Errorf("%s: SERVICE type %s has no Go implementation (runtime.Register)", path, t.Name)
		}
		in.svc, in.ctx = f(), &Ctx{e, in}
	case lang.Composite:
		for _, k := range t.Insts {
			kid, err := e.build(path+"."+k.Name, k, res)
			if err != nil {
				return nil, err
			}
			in.kids = append(in.kids, kid)
		}
		for _, c := range t.DConns {
			s := source{from: in, slot: c.Src.Pin, inner: true}
			if c.Src.Inst >= 0 {
				s = source{from: in.kids[c.Src.Inst], slot: c.Src.Pin}
			}
			if c.Dst.Inst >= 0 {
				in.kids[c.Dst.Inst].src[c.Dst.Pin] = s
			} else {
				in.up[c.Dst.Pin] = s
			}
		}
		for _, c := range t.EConns {
			d := dest{to: in, ei: c.Dst.Pin, up: true}
			if c.Dst.Inst >= 0 {
				d = dest{to: in.kids[c.Dst.Inst], ei: c.Dst.Pin}
			}
			if c.Src.Inst >= 0 {
				k := in.kids[c.Src.Inst]
				k.dests[c.Src.Pin] = append(k.dests[c.Src.Pin], d)
			} else {
				in.inEv[c.Src.Pin] = append(in.inEv[c.Src.Pin], d)
			}
		}
	}
	return in, nil
}

func (e *Engine) fault(r *resource, msg string) {
	if r.fault != "" {
		return
	}
	// The device halts as a whole, and its outputs go to their init values:
	// half a device still driving the field is the worse failure.
	for _, x := range e.res {
		if x.name.Device == r.name.Device && x.fault == "" {
			x.fault, x.queue = msg, nil
		}
	}
	e.halted[compile.Key(r.name.Device)] = true
	e.safeOutputs(r.name.Device)
	e.version++
}

func (e *Engine) safeOutputs(device string) {
	for _, p := range e.order {
		if p.Role == Output && strings.EqualFold(p.Device, device) {
			p.val = ir.CopyValue(p.Init)
		}
	}
}

func (e *Engine) push(it item) {
	if r := it.to.res; r.fault == "" {
		r.queue = append(r.queue, it)
	}
}

func (e *Engine) log(in *inst, ev string) {
	if strings.Contains(in.path, ".") {
		return
	}
	e.trace = append(e.trace, Trace{e.now, in.path + "." + ev})
	if len(e.trace) > 2*traceLen {
		e.trace = append(e.trace[:0], e.trace[len(e.trace)-traceLen:]...)
	}
}

func (e *Engine) deliver(it item) error {
	in := it.to
	for _, s := range it.sets {
		s.to.mir[s.slot] = s.val
	}
	if it.ei < 0 {
		return nil
	}
	in.nIn[it.ei]++
	e.version++
	e.log(in, in.t.EI[it.ei].Name)
	for _, w := range in.t.EI[it.ei].With {
		v, ok := in.mir[w]
		if s, has := in.src[w]; has {
			v, ok = s.read(), true
		}
		if ok {
			in.frame.Slots[w] = ir.CopyValue(ir.CoerceValue(v, in.t.Prog.Slots[w].Type))
		}
	}
	switch in.t.Kind {
	case lang.Basic:
		return e.ecc(in, it.ei)
	case lang.Composite:
		for _, d := range in.inEv[it.ei] {
			if d.up {
				e.emitUp(d.to, d.ei)
			} else {
				e.push(item{to: d.to, ei: d.ei})
			}
		}
	case lang.Service:
		return in.svc.Event(in.ctx, strings.ToUpper(in.t.EI[it.ei].Name))
	}
	return nil
}

func (e *Engine) ecc(in *inst, ei int) error {
	for n := 0; ; n++ {
		if n > maxTransitions {
			return fmt.Errorf("execution control chart never settles (at state %s)", in.t.States[in.state].Name)
		}
		next := -1
		for _, tr := range in.t.States[in.state].Trans {
			if tr.Event >= 0 && tr.Event != ei {
				continue
			}
			if tr.Guard != 0 {
				if err := e.run(in, tr.Guard); err != nil {
					return err
				}
				if !in.frame.Slots[in.t.Guard].B {
					continue
				}
			}
			next = tr.To
			break
		}
		if next < 0 {
			return nil
		}
		ei = -1 // an event is good for one transition
		in.state = next
		for _, a := range in.t.States[next].Actions {
			if a.Alg != 0 {
				if err := e.run(in, a.Alg); err != nil {
					return err
				}
			}
			if a.Output >= 0 {
				e.emit(in, a.Output)
			}
		}
	}
}

func (e *Engine) run(in *inst, sel int) error {
	in.frame.Slots[in.t.Sel] = ir.IntVal(int64(sel))
	return ir.Run(in.t.Prog, in.frame, host{e})
}

// emitUp raises composite in's output event eo from an inner event.
func (e *Engine) emitUp(in *inst, eo int) {
	for _, w := range in.t.EO[eo].With {
		if s, ok := in.up[w]; ok {
			in.frame.Slots[w] = ir.CopyValue(ir.CoerceValue(s.read(), in.t.Prog.Slots[w].Type))
		}
	}
	e.emit(in, eo)
}

func (e *Engine) emit(in *inst, eo int) {
	if in.res.fault != "" {
		return
	}
	in.nOut[eo]++
	e.version++
	e.log(in, in.t.EO[eo].Name)
	with := map[int]bool{}
	for _, w := range in.t.EO[eo].With {
		in.pub[w] = ir.CopyValue(in.frame.Slots[w])
		with[w] = true
	}
	for _, d := range in.dests[eo] {
		if d.up {
			e.emitUp(d.to, d.ei)
		} else {
			e.push(item{to: d.to, ei: d.ei})
		}
	}
	if len(in.rpins) == 0 && len(in.revs[eo]) == 0 {
		return
	}
	var devs []string
	msgs := map[string]*Message{}
	msg := func(dev string) *Message {
		if msgs[dev] == nil {
			msgs[dev] = &Message{Values: map[string]any{}}
			devs = append(devs, dev)
		}
		return msgs[dev]
	}
	for _, r := range in.rpins {
		if !with[r.fromSlot] {
			continue
		}
		if r.to != nil {
			e.push(item{to: r.to, ei: -1, sets: []setPin{{r.to, r.slot, ir.CopyValue(in.pub[r.fromSlot])}}})
		} else {
			msg(r.device).Values[r.name] = compile.ToAny(in.pub[r.fromSlot])
		}
	}
	for _, r := range in.revs[eo] {
		if r.to != nil {
			e.push(item{to: r.to, ei: r.ei})
		} else {
			m := msg(r.device)
			m.Events = append(m.Events, r.name)
		}
	}
	for _, d := range devs {
		if e.opt.Send != nil {
			e.opt.Send(d, *msgs[d])
		}
	}
}

func (e *Engine) after(r *resource, ms int64, f func()) func() {
	e.seq++
	t := &timer{at: e.now + ms, seq: e.seq, res: r, f: f}
	heap.Push(&e.timers, t)
	return func() { t.dead = true }
}

// same compares two values of a point's (scalar) type. A NaN equals itself
// here: a dead transmitter is one change, not one per poll.
func same(a, b ir.Value) bool {
	return a.B == b.B && a.I == b.I && a.S == b.S && math.Float64bits(a.F) == math.Float64bits(b.F)
}

func (e *Engine) setPoint(p *point, v ir.Value) {
	v = ir.CopyValue(ir.CoerceValue(v, p.Type))
	if e.halted[compile.Key(p.Device)] && p.Role == Output || same(p.val, v) {
		return
	}
	p.val = v
	e.version++
	for _, f := range p.subs {
		f()
	}
}

// drain delivers queued events, one per resource in turn, until none remain.
func (e *Engine) drain() {
	for busy := true; busy; {
		busy = false
		for len(e.late) > 0 {
			f := e.late
			e.late = nil
			for _, g := range f {
				g()
			}
		}
		for _, r := range e.res {
			if len(r.queue) == 0 {
				continue
			}
			busy = true
			it := r.queue[0]
			r.queue = r.queue[1:]
			if r.instant++; r.instant > maxInstant {
				e.fault(r, fmt.Sprintf("event storm: %d events at one instant, last to %s", maxInstant, it.to.path))
				continue
			}
			if err := e.deliver(it); err != nil {
				e.fault(r, it.to.path+": "+err.Error())
			}
		}
		busy = busy || len(e.late) > 0
	}
}

func (e *Engine) start() {
	if e.started {
		return
	}
	e.started = true
	// COLD goes out ahead of the first point values, so initialisation runs
	// before the first reaction wherever E_RESTART is declared.
	restarts := true
	var walk func(in *inst)
	walk = func(in *inst) {
		if _, r := in.svc.(restart); in.svc != nil && r == restarts && in.res.fault == "" {
			if err := in.svc.Start(in.ctx); err != nil {
				e.fault(in.res, in.path+": "+err.Error())
			}
		}
		for _, k := range in.kids {
			walk(k)
		}
	}
	for _, restarts = range []bool{true, false} {
		for _, in := range e.top {
			walk(in)
		}
	}
	e.drain()
}

func (e *Engine) tickTo(t int64) {
	if t > e.now {
		e.now = t
		for _, r := range e.res {
			r.instant = 0
		}
	}
}

func (e *Engine) advance(to int64) {
	for len(e.timers) > 0 && e.timers[0].at <= to {
		t := heap.Pop(&e.timers).(*timer)
		if t.dead || t.res.fault != "" {
			continue
		}
		e.tickTo(t.at)
		t.f()
		e.drain()
	}
	e.tickTo(to)
}

// Advance moves the virtual clock, running everything due on the way. It is
// for tests; Run drives the same engine from the wall clock.
func (e *Engine) Advance(d time.Duration) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.start()
	e.advance(e.now + d.Milliseconds())
}

// Run executes in real time until ctx ends, then drives outputs to their
// init values.
func (e *Engine) Run(ctx context.Context) {
	e.mu.Lock()
	e.real = true
	e.start()
	base := time.Now().Add(-time.Duration(e.now) * time.Millisecond)
	e.mu.Unlock()
	for {
		done := e.turn()
		if e.stopped {
			done()
			return
		}
		now := time.Since(base).Milliseconds()
		if now-e.now > 1000 { // the process was suspended: don't replay the gap
			e.tickTo(now)
		}
		e.advance(now)
		wait := time.Hour
		if len(e.timers) > 0 {
			wait = time.Until(base.Add(time.Duration(e.timers[0].at) * time.Millisecond))
		}
		done()
		tm := time.NewTimer(max(0, wait))
		select {
		case <-ctx.Done():
			tm.Stop()
			e.halt()
			return
		case <-tm.C:
		case <-e.wake:
			tm.Stop()
		}
	}
}

// halt stops execution for good and puts every output at its init value.
func (e *Engine) halt() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.stopped {
		e.stopped = true
		for _, r := range e.res {
			e.safeOutputs(r.name.Device)
		}
		e.version++
	}
}

// Post runs f on the engine and delivers whatever events it raises.
func (e *Engine) Post(f func()) {
	defer e.turn()()
	if e.stopped {
		return
	}
	e.start()
	// A posted call is outside stimulus, not part of a feedback loop.
	for _, r := range e.res {
		r.instant = 0
	}
	f()
	e.drain()
	select {
	case e.wake <- struct{}{}: // a timer may now be due sooner
	default:
	}
}

// Receive applies a message from another device. Unknown names are an error:
// the two ends are running different applications.
func (e *Engine) Receive(m Message) (err error) {
	e.Post(func() {
		for name, a := range m.Values {
			path, pin, _ := strings.Cut(name, ".")
			in := e.byPath[compile.Key(path)]
			if in == nil || in.t.InPin(pin) == nil {
				err = errors.Join(err, fmt.Errorf("no input %s here", name))
				continue
			}
			p := in.t.InPin(pin)
			if _, crosses := in.mir[p.Slot]; !crosses {
				err = errors.Join(err, fmt.Errorf("%s is not fed by another device", name))
				continue
			}
			v, ferr := compile.FromAny(p.Type, a)
			if ferr != nil {
				err = errors.Join(err, fmt.Errorf("%s: %w", name, ferr))
				continue
			}
			e.push(item{to: in, ei: -1, sets: []setPin{{in, p.Slot, v}}})
		}
		if err != nil {
			return
		}
		for _, name := range m.Events {
			if x := e.sendEvent(name); x != nil {
				err = errors.Join(err, x)
			}
		}
	})
	return err
}

// Outbound is the current value of every pin fed to device, for bringing a
// peer that has just connected up to date.
func (e *Engine) Outbound(device string) Message {
	e.mu.Lock()
	defer e.mu.Unlock()
	m := Message{Values: map[string]any{}}
	for _, in := range e.top {
		for _, r := range in.rpins {
			if r.to == nil && strings.EqualFold(r.device, device) {
				m.Values[r.name] = compile.ToAny(in.pub[r.fromSlot])
			}
		}
	}
	return m
}

func (e *Engine) sendEvent(name string) error {
	path, ev, ok := cutLast(name)
	in := e.byPath[compile.Key(path)]
	if !ok || in == nil {
		return fmt.Errorf("no instance for event %q", name)
	}
	ei := in.t.EventIn(ev)
	if ei < 0 {
		return fmt.Errorf("%s has no input event %s", in.t.Name, ev)
	}
	e.push(item{to: in, ei: ei})
	return nil
}

func cutLast(s string) (a, b string, ok bool) {
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		return s[:i], s[i+1:], true
	}
	return "", s, false
}

// SendEvent injects an input event, "inst.EVENT".
func (e *Engine) SendEvent(name string) (err error) {
	e.Post(func() { err = e.sendEvent(name) })
	return err
}

// setInputs applies one delivery from device's driver. Every value is in place
// before any block reacts, so logic never sees half a poll.
func (e *Engine) setInputs(device string, in map[string]any) (err error) {
	type change struct {
		p *point
		v ir.Value
	}
	var cs []change
	e.mu.Lock()
	for _, p := range e.order {
		a, ok := in[p.Name]
		if !ok || p.Role != Input || !strings.EqualFold(p.Device, device) {
			continue
		}
		v, x := compile.FromAny(p.Type, a)
		if x != nil {
			err = errors.Join(err, fmt.Errorf("%s: %w", p.Name, x))
		} else if v = ir.CoerceValue(v, p.Type); !same(p.val, v) {
			cs = append(cs, change{p, v})
		}
	}
	started := e.started
	if !started { // before the start there is nothing to react
		for _, c := range cs {
			c.p.val = c.v
		}
	}
	e.mu.Unlock()
	if started && len(cs) > 0 {
		e.Post(func() {
			for _, c := range cs {
				e.setPoint(c.p, c.v)
			}
		})
	}
	return err
}

// SetPoint writes a point from outside the application.
func (e *Engine) SetPoint(name string, a any) error {
	return e.SetPoints(map[string]any{name: a})
}

// SetPoints writes several points as one change: every value is in place
// before any block reacts. If one is wrong, none is written.
func (e *Engine) SetPoints(m map[string]any) (err error) {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	e.Post(func() {
		vals := make([]ir.Value, len(names))
		for i, n := range names {
			p := e.points[compile.Key(n)]
			if p == nil {
				err = errors.Join(err, fmt.Errorf("no point %s", n))
				continue
			}
			v, x := compile.FromAny(p.Type, m[n])
			if x != nil {
				err = errors.Join(err, fmt.Errorf("%s: %w", n, x))
			}
			vals[i] = v
		}
		for i := 0; err == nil && i < len(names); i++ {
			e.setPoint(e.points[compile.Key(names[i])], vals[i])
		}
	})
	return err
}

// Get reads "Point", "inst.PIN" (or an internal variable) and its type.
// Inputs read as last sampled, outputs as last published.
func (e *Engine) Get(name string) (ir.Value, *ir.Type, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if p := e.points[compile.Key(name)]; p != nil {
		return p.val, p.Type, nil
	}
	path, pin, ok := cutLast(name)
	if in := e.byPath[compile.Key(path)]; ok && in != nil {
		if p := in.t.OutPin(pin); p != nil {
			return in.pub[p.Slot], p.Type, nil
		}
		for i, s := range in.t.Prog.Slots {
			if strings.EqualFold(s.Name, pin) && !strings.HasPrefix(s.Name, "ZZ_") {
				return in.frame.Slots[i], s.Type, nil
			}
		}
	}
	return ir.Value{}, nil, fmt.Errorf("no point or variable %s", name)
}

// State is a basic block's current execution control state.
func (e *Engine) State(path string) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	in := e.byPath[compile.Key(path)]
	if in == nil || in.t.Kind != lang.Basic {
		return "", fmt.Errorf("no basic function block %s", path)
	}
	return in.t.States[in.state].Name, nil
}

// Count is how many times "inst.EVENT" (input or output) has occurred.
func (e *Engine) Count(name string) (uint64, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	path, ev, _ := cutLast(name)
	if in := e.byPath[compile.Key(path)]; in != nil {
		if i := in.t.EventIn(ev); i >= 0 {
			return in.nIn[i], nil
		}
		if i := in.t.EventOut(ev); i >= 0 {
			return in.nOut[i], nil
		}
	}
	return 0, fmt.Errorf("no event %s", name)
}

// Faults lists the resources that have halted, "device.resource: why".
func (e *Engine) Faults() (out []string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.faults()
}

func (e *Engine) faults() (out []string) {
	for _, r := range e.res {
		if r.fault != "" {
			out = append(out, r.name.Device+"."+r.name.Resource+": "+r.fault)
		}
	}
	return
}

type PointState struct {
	Name   string `json:"name"`
	Device string `json:"device"`
	Role   Role   `json:"role"`
	Type   string `json:"type"`
	Value  any    `json:"value"`
	Unit   string `json:"unit,omitempty"`
	Desc   string `json:"desc,omitempty"`
}

type InstState struct {
	Path   string            `json:"path"`
	State  string            `json:"state,omitempty"`
	Vars   map[string]any    `json:"vars"`
	Events map[string]uint64 `json:"events"`
}

type Snapshot struct {
	Version   uint64       `json:"version"`
	Ms        int64        `json:"ms"`
	Points    []PointState `json:"points"`
	Instances []InstState  `json:"instances"`
	Faults    []string     `json:"faults"`
	Overruns  uint64       `json:"overruns"`
	DivZero   uint64       `json:"divZero"`
	Trace     []Trace      `json:"trace"`
}

// Snapshot is a consistent picture: no event is part-way through a block.
func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	s := Snapshot{Version: e.version, Ms: e.now, Faults: e.faults(), Overruns: e.overruns, DivZero: e.divZero,
		Points: []PointState{}, Instances: []InstState{}}
	for _, p := range e.order {
		s.Points = append(s.Points, PointState{p.Name, p.Device, p.Role, p.Type.String(), compile.ToAny(p.val), p.Unit, p.Desc})
	}
	paths := make([]string, 0, len(e.byPath))
	for k := range e.byPath {
		paths = append(paths, k)
	}
	sort.Strings(paths)
	for _, k := range paths {
		in := e.byPath[k]
		x := InstState{Path: in.path, Vars: map[string]any{}, Events: map[string]uint64{}}
		if in.t.Kind == lang.Basic {
			x.State = in.t.States[in.state].Name
		}
		for _, p := range in.t.In {
			x.Vars[p.Name] = compile.ToAny(in.frame.Slots[p.Slot])
		}
		for _, p := range in.t.Out {
			x.Vars[p.Name] = compile.ToAny(in.pub[p.Slot])
		}
		for i, ev := range in.t.EI {
			x.Events[ev.Name] = in.nIn[i]
		}
		for i, ev := range in.t.EO {
			x.Events[ev.Name] = in.nOut[i]
		}
		s.Instances = append(s.Instances, x)
	}
	s.Trace = append(s.Trace, e.trace[max(0, len(e.trace)-traceLen):]...)
	return s
}

// Outputs is the current value of every output point of device.
func (e *Engine) Outputs(device string) map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := map[string]any{}
	for _, p := range e.order {
		if p.Role == Output && strings.EqualFold(p.Device, device) {
			if p.val.Kind == ir.TypeReal {
				out[p.Name] = p.val.F // NaN and all: the driver judges it
			} else {
				out[p.Name] = compile.ToAny(p.val)
			}
		}
	}
	return out
}
