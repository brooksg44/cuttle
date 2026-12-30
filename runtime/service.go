package runtime

import (
	"fmt"
	"strings"
	"time"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/stdlib"
	"github.com/joyautomation/nautilus/lang/ir"
)

// Service is the Go side of a SERVICE function block: the seam for anything
// a basic block can't do. Methods run on the engine's thread, so they must
// not block; hand slow work to a goroutine and come back through Ctx.Post.
type Service interface {
	// Start runs once, before any event is delivered.
	Start(c *Ctx) error
	// Event handles input event name; its WITH data is already sampled.
	Event(c *Ctx, name string) error
}

var services = map[string]func() Service{}

// Register binds a SERVICE type name to its implementation. Call it from an
// init function; selfStarting says the block emits without being asked.
func Register(typeName string, selfStarting bool, f func() Service) {
	services[compile.Key(typeName)] = f
	if selfStarting {
		compile.SelfStarting(typeName)
	}
}

// Implemented reports whether a SERVICE type has an implementation.
func Implemented(t *compile.Type) bool { return serviceFor(t) != nil }

func serviceFor(t *compile.Type) func() Service {
	if t.Decl.Pos.File != stdlib.StructFile {
		return services[compile.Key(t.Name)]
	}
	if t.OutPin("OUT") != nil {
		return func() Service { return &readStruct{} }
	}
	return func() Service { return &writeStruct{} }
}

// Ctx is a service instance's view of the engine.
type Ctx struct {
	e *Engine
	i *inst
}

func (c *Ctx) Path() string { return c.i.path }

// In reads a data input or output by name.
func (c *Ctx) In(name string) ir.Value {
	for _, ps := range [][]compile.Pin{c.i.t.In, c.i.t.Out} {
		for _, p := range ps {
			if strings.EqualFold(p.Name, name) {
				return c.i.frame.Slots[p.Slot]
			}
		}
	}
	return ir.Value{}
}

// Set assigns a data output; the next Emit of an event WITH it publishes it.
func (c *Ctx) Set(name string, v ir.Value) {
	if p := c.i.t.OutPin(name); p != nil {
		c.i.frame.Slots[p.Slot] = ir.CoerceValue(v, p.Type)
	}
}

func (c *Ctx) Emit(event string) {
	if eo := c.i.t.EventOut(event); eo >= 0 {
		c.e.emit(c.i, eo)
	}
}

// After runs f on the engine once d has passed; the returned func cancels.
func (c *Ctx) After(d time.Duration, f func()) (cancel func()) {
	return c.e.after(c.i.res, d.Milliseconds(), f)
}

// Post runs f on the engine from any goroutine.
func (c *Ctx) Post(f func()) { c.e.Post(f) }

func init() {
	Register("E_RESTART", true, func() Service { return restart{} })
	Register("E_CYCLE", false, func() Service { return &cycle{} })
	Register("E_DELAY", false, func() Service { return &delay{} })
	for _, t := range stdlib.PointTypes {
		Register("READ_"+t, true, func() Service { return &read{} })
		Register("WRITE_"+t, false, func() Service { return &write{} })
	}
}

type restart struct{}

func (restart) Start(c *Ctx) error       { c.Emit("COLD"); return nil }
func (restart) Event(*Ctx, string) error { return nil }

type cycle struct{ cancel func() }

func (*cycle) Start(*Ctx) error { return nil }
func (b *cycle) Event(c *Ctx, ev string) error {
	switch {
	case ev == "STOP" && b.cancel != nil:
		b.cancel()
		b.cancel = nil
	case ev == "START" && b.cancel == nil:
		dt := c.In("DT").I
		if dt <= 0 {
			return fmt.Errorf("E_CYCLE needs DT > 0")
		}
		due := c.e.now + dt
		var tick func()
		arm := func() { b.cancel = c.e.after(c.i.res, due-c.e.now, tick) }
		tick = func() {
			// The next tick is due from this one's due time, so cycles don't
			// drift; ticks missed altogether are skipped, not replayed.
			if due += dt; due <= c.e.now {
				c.e.overruns++
				due = c.e.now + dt
			}
			arm()
			c.Emit("EO")
		}
		arm()
	}
	return nil
}

type delay struct{ cancel func() }

func (*delay) Start(*Ctx) error { return nil }
func (b *delay) Event(c *Ctx, ev string) error {
	switch {
	case ev == "STOP" && b.cancel != nil:
		b.cancel()
		b.cancel = nil
	case ev == "START" && b.cancel == nil:
		b.cancel = c.e.after(c.i.res, max(0, c.In("DT").I), func() { b.cancel = nil; c.Emit("EO") })
	}
	return nil
}

func boundPoint(c *Ctx) (*point, error) {
	name := c.In("POINT").S
	p := c.e.points[compile.Key(name)]
	if p == nil {
		return nil, fmt.Errorf("no point %q", name)
	}
	return p, nil
}

type read struct{ p *point }

func (b *read) Start(c *Ctx) (err error) {
	if b.p, err = boundPoint(c); err != nil {
		return err
	}
	ind := func() { c.Set("OUT", b.p.val); c.Emit("IND") }
	b.p.subs = append(b.p.subs, ind)
	ind()
	return nil
}
func (b *read) Event(c *Ctx, _ string) error { c.Set("OUT", b.p.val); c.Emit("CNF"); return nil }

type write struct{ p *point }

func (b *write) Start(c *Ctx) (err error) { b.p, err = boundPoint(c); return err }
func (b *write) Event(c *Ctx, _ string) error {
	c.e.setPoint(b.p, c.In("IN"))
	c.Emit("CNF")
	return nil
}

// fields finds the points a struct block's PREFIX+field names stand for.
func fields(c *Ctx, t *ir.Type) (out []*point, err error) {
	for _, f := range t.Struct.Fields {
		p := c.e.points[compile.Key(c.In("PREFIX").S+f.Name)]
		if p == nil {
			return nil, fmt.Errorf("no point %q", c.In("PREFIX").S+f.Name)
		}
		out = append(out, p)
	}
	return out, nil
}

type readStruct struct {
	ps    []*point
	dirty bool
}

func (b *readStruct) load(c *Ctx) {
	v := ir.Zero(c.i.t.OutPin("OUT").Type)
	for i, p := range b.ps {
		v.Fld[i] = p.val
	}
	c.Set("OUT", v)
}

func (b *readStruct) Start(c *Ctx) (err error) {
	if b.ps, err = fields(c, c.i.t.OutPin("OUT").Type); err != nil {
		return err
	}
	for _, p := range b.ps {
		p.subs = append(p.subs, func() {
			if !b.dirty {
				b.dirty = true
				c.e.late = append(c.e.late, func() { b.dirty = false; b.load(c); c.Emit("IND") })
			}
		})
	}
	b.load(c)
	c.Emit("IND")
	return nil
}
func (b *readStruct) Event(c *Ctx, _ string) error { b.load(c); c.Emit("CNF"); return nil }

type writeStruct struct{ ps []*point }

func (b *writeStruct) Start(c *Ctx) (err error) {
	b.ps, err = fields(c, c.i.t.InPin("IN").Type)
	return err
}
func (b *writeStruct) Event(c *Ctx, _ string) error {
	v := c.In("IN")
	for i, p := range b.ps {
		c.e.setPoint(p, v.Fld[i])
	}
	c.Emit("CNF")
	return nil
}
