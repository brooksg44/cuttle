package project

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"strings"
	"time"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/runtime"
	"github.com/joyautomation/nautilus/modbus"
)

// Field is one device's field connection, checked but not yet dialled.
type Field struct {
	Device  string
	Sources []string // "id at host:port"
	conf    modbus.Manifest
	opts    []modbus.Option
}

const enableDesc = "TRUE connects the source; FALSE parks it"

// loadDrivers reads each device's driver manifest and declares, as points,
// the tags in it that cuttle.yaml doesn't. It never dials.
func (p *Project) loadDrivers(used func(name string, b []byte)) {
	for i := range p.Manifest.Devices {
		d := &p.Manifest.Devices[i]
		if d.Driver == nil {
			continue
		}
		c := d.Driver
		if c.Type != "modbus" {
			p.errorf("driver", c.Type, "device %s: driver type %q is not supported (modbus)", d.Name, c.Type)
			continue
		}
		name := path.Clean(c.Manifest)
		if c.Manifest == "" || !fs.ValidPath(name) {
			p.errorf("driver", "manifest", "device %s: manifest: must name a file in the project", d.Name)
			continue
		}
		b, err := fs.ReadFile(p.FS, name)
		if err != nil {
			p.errorf("driver", "manifest", "device %s: %v", d.Name, err)
			continue
		}
		used(name, b)
		p.files[name] = strings.Split(string(b), "\n")
		fail := func(word, f string, a ...any) {
			p.Diags = append(p.Diags, &lang.Error{Pos: find(name, p.files[name], word, 1), Msg: fmt.Sprintf(f, a...)})
		}
		m, err := modbus.ParseManifest(b)
		if err != nil {
			at := lang.Pos{File: name, Line: 1, Col: 1}
			if i := strings.Index(err.Error(), "line "); i >= 0 {
				fmt.Sscanf(err.Error()[i:], "line %d", &at.Line)
			}
			p.Diags = append(p.Diags, &lang.Error{Pos: at, Msg: err.Error()})
			continue
		}
		f := &Field{Device: d.Name, conf: m}
		if c.ScanRate > 0 {
			f.opts = append(f.opts, modbus.WithScanRate(c.ScanRate))
		}
		for n, r := range c.ScanClasses {
			f.opts = append(f.opts, modbus.WithScanClass(n, r))
		}
		if _, err := modbus.New(m, f.opts...); err != nil {
			word := "" // point at the first tag or source the message names
			for _, t := range m.Tags {
				if word == "" && t.Name != "" && strings.Contains(err.Error(), t.Name) {
					word = t.Name
				}
			}
			for _, s := range m.Sources {
				if word == "" && s.ID != "" && strings.Contains(err.Error(), s.ID) {
					word = s.ID
				}
			}
			fail(word, "%v", err)
			continue
		}
		for _, s := range m.Sources {
			f.Sources = append(f.Sources, s.ID+" at "+s.Addr())
		}
		p.Fields = append(p.Fields, f)
		p.bind(d, name, m, fail)
	}
}

// bind matches the driver's tags to the device's points, adding those that
// cuttle.yaml leaves out.
func (p *Project) bind(d *Device, file string, m modbus.Manifest, fail func(word, f string, a ...any)) {
	declared := map[string]*Point{}
	for i := range d.Points {
		declared[compile.Key(d.Points[i].Name)] = &d.Points[i]
	}
	fed := map[string]bool{}
	var added []Point
	// want is the point as the driver has it. The declared one, if any, must
	// agree on name and role; bad says what is wrong with its type.
	add := func(want Point, bad func(typ string) (msg string, warn bool)) {
		k := compile.Key(want.Name)
		fed[k] = true
		x := declared[k]
		if x == nil {
			want.pos = find(file, p.files[file], want.Name, 1)
			added = append(added, want)
			return
		}
		if x.Name != want.Name { // the driver matches names exactly
			p.errorf("points", x.Name, "point %s is spelled %s in %s", x.Name, want.Name, file)
		}
		if x.Role != want.Role {
			p.errorf("points", x.Name, "point %s is an %s, but %s makes it an %s", x.Name, x.Role, file, want.Role)
		}
		if msg, warn := bad(strings.ToUpper(x.Type)); msg != "" {
			p.errorf("points", x.Name, "point %s: %s", x.Name, msg)
			p.Diags[len(p.Diags)-1].Warn = warn
		}
	}
	exactly := func(t string) func(string) (string, bool) {
		return func(got string) (string, bool) {
			if got == t {
				return "", false
			}
			return "must be " + t, false
		}
	}
	for _, t := range m.Tags {
		role := string(runtime.Input)
		if t.Writable {
			role = string(runtime.Output)
		}
		add(Point{Name: t.Name, Role: role, Type: pointType(t), Desc: fmt.Sprintf("%s %s %d", t.Source, t.Table, t.Address)},
			func(got string) (string, bool) { return mismatch(t, got) })
	}
	for _, s := range m.Sources {
		add(Point{Name: s.OnlineTagName(), Role: string(runtime.Input), Type: "BOOL", Desc: s.ID + " is answering"}, exactly("BOOL"))
		add(Point{Name: s.OutagesTagName(), Role: string(runtime.Input), Type: "DINT", Desc: s.ID + " outages since start"}, exactly("DINT"))
		if s.Enable != "" && !fed[compile.Key(s.Enable)] {
			add(Point{Name: s.Enable, Role: string(runtime.Output), Type: "BOOL", Init: true, Desc: enableDesc}, exactly("BOOL"))
		}
	}
	for _, x := range d.Points {
		if !fed[compile.Key(x.Name)] && x.Role != string(runtime.Setpoint) {
			p.errorf("points", x.Name, "point %s is not in %s: no field device %s it", x.Name, file,
				map[string]string{"input": "feeds", "output": "receives"}[x.Role])
			p.Diags[len(p.Diags)-1].Warn = true
		}
	}
	d.Points = append(d.Points, added...)
}

// format is the binding's register format; coils and discretes are bool.
func format(t modbus.TagBinding) string {
	if t.Table == modbus.TableCoil || t.Table == modbus.TableDiscrete || t.Format == "bool" || strings.HasPrefix(t.Format, "bit:") {
		return "bool"
	}
	return t.Format
}

func scaled(t modbus.TagBinding) bool { return t.Scale != 0 && t.Scale != 1 || t.Offset != 0 }

// pointType is the type that holds every value of the binding.
func pointType(t modbus.TagBinding) string {
	switch f := format(t); {
	case f == "bool":
		return "BOOL"
	case f == "float64":
		return "LREAL"
	case f == "float32" || scaled(t):
		return "REAL"
	default:
		return map[string]string{"int16": "INT", "uint16": "UINT", "int32": "DINT", "uint32": "UDINT"}[f]
	}
}

var ranges = map[string][2]int64{
	"INT": {-1 << 15, 1<<15 - 1}, "UINT": {0, 1<<16 - 1}, "DINT": {-1 << 31, 1<<31 - 1}, "UDINT": {0, 1<<32 - 1},
}

// mismatch says why a point of type got can't carry the binding, or, as a
// warning, when it might not.
func mismatch(t modbus.TagBinding, got string) (msg string, warn bool) {
	want := pointType(t)
	real := got == "REAL" || got == "LREAL"
	r, integer := ranges[got]
	switch {
	case got == want:
		return "", false
	case want == "BOOL" || !real && !integer:
		return fmt.Sprintf("%s cannot carry a %s %s; use %s", got, t.Table, t.Format, want), false
	case real:
		return "", false
	case want == "REAL" || want == "LREAL":
		if t.Writable {
			return "", false
		}
		return fmt.Sprintf("%s would lose the fraction of %s; use %s", got, t.Name, want), false
	}
	w := ranges[want]
	if t.Writable {
		if r[0] < w[0] || r[1] > w[1] {
			return fmt.Sprintf("%s holds values a %s register can't; the driver refuses to write those", got, t.Format), true
		}
	} else if w[0] < r[0] || w[1] > r[1] {
		return fmt.Sprintf("%s can't hold every %s; use %s", got, t.Format, want), false
	}
	return "", false
}

// DriverFile reports whether name is a manifest some device's driver reads.
func (p *Project) DriverFile(name string) bool { return p.files[name] != nil }

// Connected is a running field connection.
type Connected struct {
	*Field
	*modbus.Driver
}

// Connect starts the drivers of device, or of every device when it is "".
// Stop each when done with it.
func (p *Project) Connect(device string, log *slog.Logger) ([]*Connected, error) {
	var out []*Connected
	for _, f := range p.Fields {
		if device != "" && !strings.EqualFold(f.Device, device) {
			continue
		}
		d, err := modbus.New(f.conf, append([]modbus.Option{modbus.WithLogger(log)}, f.opts...)...)
		if err != nil {
			return nil, err
		}
		out = append(out, &Connected{f, d})
	}
	for _, c := range out {
		c.Driver.Start(context.Background()) // outlives the run, to deliver the safe outputs
	}
	return out, nil
}

// Period is how often points are exchanged with a driver. The driver polls
// the network on its own schedule; this only bounds the delay it adds.
const Period = 10 * time.Millisecond

// WritableNames are the points with a register behind them.
func (c *Connected) WritableNames() (out []string) {
	for _, t := range c.conf.Tags {
		if t.Writable {
			out = append(out, t.Name)
		}
	}
	return out
}
