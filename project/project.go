// Package project loads a cuttle.yaml manifest and the sources beside it.
package project

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/lang"
	"github.com/brooksg44/cuttle/runtime"
	"github.com/brooksg44/cuttle/stdlib"
	"github.com/joyautomation/nautilus/lang/ir"
	"github.com/joyautomation/nautilus/lang/st"
	"gopkg.in/yaml.v3"
)

const (
	ManifestName = "cuttle.yaml"
	DefaultAddr  = "localhost:8499"
)

type Point struct {
	Name string   `yaml:"name"`
	Role string   `yaml:"role"`
	Type string   `yaml:"type"`
	Init any      `yaml:"init"`
	Unit string   `yaml:"unit"`
	Desc string   `yaml:"desc"`
	pos  lang.Pos // set when a driver's manifest declares it
}

type Device struct {
	Name       string   `yaml:"name"`
	Listen     string   `yaml:"listen"` // where peers reach it when devices run apart
	Server     string   `yaml:"server"` // its own HTTP address when run apart
	Resources  []string `yaml:"resources"`
	Points     []Point  `yaml:"points"`
	PointFiles []string `yaml:"point-files"` // more points, each file a list like points:
	Driver     *Driver  `yaml:"driver"`
}

// Driver connects a device's points to the field. The keys are nautilus's.
type Driver struct {
	Type        string                   `yaml:"type"`     // modbus
	Manifest    string                   `yaml:"manifest"` // the driver's own file, beside cuttle.yaml
	ScanRate    time.Duration            `yaml:"scan-rate"`
	ScanClasses map[string]time.Duration `yaml:"scan-classes"`
}

type Manifest struct {
	Name        string `yaml:"name"`
	Application string `yaml:"application"`
	Server      struct {
		Addr   string   `yaml:"addr"`
		Events []string `yaml:"events"` // input events an operator may send
		HMI    string   `yaml:"hmi"`    // a folder of web pages for the operator, served at /hmi/
	} `yaml:"server"`
	Devices []Device          `yaml:"devices"`
	Mapping map[string]string `yaml:"mapping"` // instance -> Device or Device.Resource
}

// Project is a loaded, compiled project.
type Project struct {
	Manifest Manifest
	FS       fs.FS
	Result   *compile.Result
	App      *compile.Type
	Points   []runtime.PointDef
	Diags    []*lang.Error
	// Hash identifies the sources and manifest. Devices compare it before
	// they exchange events.
	Hash  string
	place map[string]runtime.Place
	// Sources are the project's own .fb files.
	Sources []compile.Source
	// Lib is the block library this project sees, READ_/WRITE_ for its own
	// STRUCTs included.
	Lib []compile.Source
	raw []string // manifest lines
	// PointPos is where each point is declared, by lower-case name.
	PointPos map[string]lang.Pos
	Fields   []*Field
	files    map[string][]string // driver manifests, as lines
}

// Err is the first error among the diagnostics, or nil.
func (p *Project) Err() error {
	for _, d := range p.Diags {
		if !d.Warn {
			return d
		}
	}
	return nil
}

var unknown = regexp.MustCompile(`field (\S+) not found in type .*`)

// Load reads and checks the project at the root of fsys. The error is for a
// project that can't be read at all; what is wrong inside it is in Diags.
func Load(fsys fs.FS) (*Project, error) {
	raw, err := fs.ReadFile(fsys, ManifestName)
	if err != nil {
		return nil, fmt.Errorf("no %s here: %w", ManifestName, err)
	}
	p := &Project{FS: fsys, place: map[string]runtime.Place{}, PointPos: map[string]lang.Pos{}, files: map[string][]string{}}
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&p.Manifest); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %s", ManifestName, unknown.ReplaceAllString(err.Error(), "unknown setting $1; a newer cuttle may be needed"))
	}
	p.raw = strings.Split(string(raw), "\n")
	sum := sha256.New()
	sum.Write(raw)
	var fbs, libs []compile.Source
	err = fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name != "." && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		ext := path.Ext(name)
		if ext != ".fb" && ext != ".st" {
			return nil
		}
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		fmt.Fprintf(sum, "\x00%s\x00%d\x00", name, len(b))
		sum.Write(b)
		s := compile.Source{File: name, Text: string(b)}
		if ext == ".fb" {
			fbs = append(fbs, s)
			p.Sources = append(p.Sources, s)
		} else {
			libs = append(libs, s)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	used := func(name string, b []byte) {
		fmt.Fprintf(sum, "\x00%s\x00%d\x00", name, len(b))
		sum.Write(b)
	}
	p.pointFiles(used)
	p.loadDrivers(used)
	p.Hash = hex.EncodeToString(sum.Sum(nil))
	p.Lib = append(stdlib.Sources(), stdlib.StructBlocks(compile.Structs(libs)))
	p.Result = compile.Compile(append(p.Lib[:len(p.Lib):len(p.Lib)], fbs...), libs)
	p.Diags = append(p.Diags, p.Result.Diags...)
	p.check()
	return p, nil
}

// HMIFile reports whether name belongs to the operator's pages.
func (p *Project) HMIFile(name string) bool {
	h := p.Manifest.Server.HMI
	return h != "" && strings.HasPrefix(name, path.Clean(h)+"/") && !strings.Contains(name, "/.")
}

// pointFiles adds the points declared outside the manifest.
func (p *Project) pointFiles(used func(string, []byte)) {
	for i := range p.Manifest.Devices {
		d := &p.Manifest.Devices[i]
		for _, f := range d.PointFiles {
			name := path.Clean(f)
			if !fs.ValidPath(name) {
				p.errorf("point-files", f, "device %s: point file %q is not in the project", d.Name, f)
				continue
			}
			b, err := fs.ReadFile(p.FS, name)
			if err != nil {
				p.errorf("point-files", f, "device %s: %v", d.Name, err)
				continue
			}
			used(name, b)
			p.files[name] = strings.Split(string(b), "\n")
			var ps []Point
			dec := yaml.NewDecoder(bytes.NewReader(b))
			dec.KnownFields(true)
			if err := dec.Decode(&ps); err != nil && !errors.Is(err, io.EOF) {
				at := lang.Pos{File: name, Line: 1, Col: 1}
				if i := strings.Index(err.Error(), "line "); i >= 0 {
					fmt.Sscanf(err.Error()[i:], "line %d", &at.Line)
				}
				p.Diags = append(p.Diags, &lang.Error{Pos: at, Msg: err.Error()})
				continue
			}
			for _, x := range ps {
				x.pos = find(name, p.files[name], x.Name, 1)
				d.Points = append(d.Points, x)
			}
		}
	}
}

// pointErr reports a problem with a point where it is declared.
func (p *Project) pointErr(x *Point, f string, a ...any) *lang.Error {
	if x.pos.File == "" {
		x.pos = p.Find(x.Name, p.Find("points", 1).Line)
	}
	e := &lang.Error{Pos: x.pos, Msg: fmt.Sprintf(f, a...)}
	p.Diags = append(p.Diags, e)
	return e
}

// Find is the manifest position of the first whole-word use of word at or
// after line from, outside comments; the top of the file if there is none.
func (p *Project) Find(word string, from int) lang.Pos {
	return find(ManifestName, p.raw, word, from)
}

func find(file string, lines []string, word string, from int) lang.Pos {
	at := lang.Pos{File: file, Line: 1, Col: 1}
	if word == "" {
		return at
	}
	re := regexp.MustCompile(`(?i)(^|[^\w.])` + regexp.QuoteMeta(word) + `($|[^\w])`)
	for i := max(0, from-1); i < len(lines); i++ {
		line, _, _ := strings.Cut(lines[i], "#")
		if m := re.FindStringSubmatchIndex(line); m != nil {
			at.Line, at.Col = i+1, m[3]+1
			return at
		}
	}
	return at
}

// errorf reports a manifest problem at the first use of word under section.
func (p *Project) errorf(section, word, f string, a ...any) {
	from := 1
	if section != "" {
		from = p.Find(section, 1).Line
	}
	p.Diags = append(p.Diags, &lang.Error{Pos: p.Find(word, from), Msg: fmt.Sprintf(f, a...)})
}

func (p *Project) check() {
	m := &p.Manifest
	if m.Application == "" {
		for _, t := range p.Result.Types {
			if t.Kind == lang.Application {
				if m.Application != "" {
					p.errorf("", "name", "several APPLICATIONs in the project: say which with application:")
					break
				}
				m.Application = t.Name
			}
		}
	}
	if t := p.Result.Types[compile.Key(m.Application)]; t == nil || t.Kind != lang.Application {
		if !p.Result.Broken { // else it may be in the file that didn't parse
			p.errorf("", "application", "no APPLICATION %q in the project", m.Application)
		}
	} else {
		p.App = t
	}
	if len(m.Devices) == 0 {
		p.errorf("", "devices", "declare at least one device under devices:")
	}
	types := map[string]*ir.Type{}
	seen, devs := map[string]bool{}, map[string]bool{}
	for i := range m.Devices {
		d := &m.Devices[i]
		if d.Name == "" || devs[compile.Key(d.Name)] {
			p.errorf("devices", d.Name, "device %d: name %q is empty or already used", i+1, d.Name)
		}
		devs[compile.Key(d.Name)] = true
		if len(d.Resources) == 0 {
			d.Resources = []string{"RES"}
		}
		for _, x := range d.Points {
			role := runtime.Role(x.Role)
			if role != runtime.Input && role != runtime.Output && role != runtime.Setpoint {
				p.pointErr(&x, "point %s: role %q is not input, output or setpoint", x.Name, x.Role)
				continue
			}
			if seen[compile.Key(x.Name)] {
				p.pointErr(&x, "point %s is declared twice (names are project-wide)", x.Name)
				continue
			}
			seen[compile.Key(x.Name)] = true
			ok := false
			for _, t := range stdlib.PointTypes {
				ok = ok || strings.EqualFold(t, x.Type)
			}
			if !ok {
				p.pointErr(&x, "point %s: type %q is not one of %s", x.Name, x.Type, strings.Join(stdlib.PointTypes, ", "))
				continue
			}
			t, err := st.ResolveTypeName(strings.ToUpper(x.Type), types)
			if err != nil {
				p.pointErr(&x, "point %s: %v", x.Name, err)
				continue
			}
			v := ir.Zero(t)
			if x.Init != nil {
				if v, err = compile.FromAny(t, x.Init); err != nil {
					p.pointErr(&x, "point %s: %v", x.Name, err)
					continue
				}
			}
			if x.pos.File == "" {
				x.pos = p.Find(x.Name, p.Find("points", 1).Line)
			}
			p.PointPos[compile.Key(x.Name)] = x.pos
			p.Points = append(p.Points, runtime.PointDef{Name: x.Name, Device: d.Name, Role: role, Type: t, Init: v, Unit: x.Unit, Desc: x.Desc})
		}
	}
	if p.App == nil || len(m.Devices) == 0 {
		return
	}
	names := make([]string, 0, len(m.Mapping))
	for n := range m.Mapping {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if p.App.Inst(n) < 0 {
			p.errorf("mapping", n, "mapping: %s is not an instance of %s", n, p.App.Name)
		}
		dev, res, _ := strings.Cut(m.Mapping[n], ".")
		found := false
		for _, d := range m.Devices {
			if !strings.EqualFold(d.Name, dev) {
				continue
			}
			if res == "" {
				res = d.Resources[0]
			}
			for _, r := range d.Resources {
				if strings.EqualFold(r, res) {
					p.place[compile.Key(n)], found = runtime.Place{Device: d.Name, Resource: r}, true
				}
			}
		}
		if !found {
			p.errorf("mapping", n, "mapping: %s goes to unknown device or resource %s", n, m.Mapping[n])
		}
	}
	for i, in := range p.App.Insts {
		if _, ok := p.place[compile.Key(in.Name)]; !ok {
			if len(m.Devices) > 1 {
				p.Diags = append(p.Diags, &lang.Error{Pos: p.App.Decl.Instances[i].Pos,
					Msg: in.Name + " is not mapped to a device (mapping: in " + ManifestName + ")"})
			}
			p.place[compile.Key(in.Name)] = runtime.Place{Device: m.Devices[0].Name, Resource: m.Devices[0].Resources[0]}
		}
		p.checkServices(in, in.Name, p.App.Decl.Instances[i].Pos, p.Place(in.Name).Device)
	}
	if h := m.Server.HMI; h != "" {
		if name := path.Clean(h); !fs.ValidPath(name) || name == "." {
			p.errorf("hmi", h, "server.hmi: %q is not a folder inside the project", h)
		} else if _, err := fs.Stat(p.FS, path.Join(name, "index.html")); err != nil {
			p.errorf("hmi", h, "server.hmi: %s has no index.html", h)
		}
	}
	for _, ev := range m.Server.Events {
		inst, name, _ := strings.Cut(ev, ".")
		if i := p.App.Inst(inst); i < 0 || p.App.Insts[i].Type == nil || p.App.Insts[i].Type.EventIn(name) < 0 {
			p.errorf("events", ev, "server.events: %s is not an input event of the application", ev)
		}
	}
}

// checkServices follows composites down to the service blocks, checking that
// each has an implementation and that point blocks name a fitting point.
func (p *Project) checkServices(in compile.Instance, path string, pos lang.Pos, device string) {
	t := in.Type
	if t == nil || t.Prog == nil {
		return
	}
	for i, k := range t.Insts {
		p.checkServices(k, path+"."+k.Name, t.Decl.Instances[i].Pos, device)
	}
	if t.Kind != lang.Service {
		return
	}
	bad := func(f string, a ...any) {
		p.Diags = append(p.Diags, &lang.Error{Pos: pos, Msg: path + ": " + fmt.Sprintf(f, a...)})
	}
	if !runtime.Implemented(t) {
		bad("SERVICE type %s has no implementation in this binary", t.Name)
	}
	verb, typ, _ := strings.Cut(strings.ToUpper(t.Name), "_")
	if t.Decl.Pos.File == stdlib.StructFile {
		p.checkStruct(in, verb, device, bad)
		return
	}
	pin := t.InPin("POINT")
	if verb != "READ" && verb != "WRITE" || pin == nil || t.Decl.Pos.File != "stdlib/points.fb" {
		return
	}
	name := ""
	for _, x := range in.Params {
		if x.Slot == pin.Slot {
			name = x.Value.S
		}
	}
	for _, d := range p.Points {
		if !strings.EqualFold(d.Name, name) {
			continue
		}
		if d.Device != device {
			bad("point %s is on device %s, but this block runs on %s", name, d.Device, device)
		}
		if d.Type.String() != typ {
			bad("point %s is %s; use %s_%s", name, d.Type, verb, d.Type)
		}
		return
	}
	bad("no point %q in %s (set POINT := 'name')", name, ManifestName)
}

// checkStruct checks each field of a struct block against its point.
func (p *Project) checkStruct(in compile.Instance, verb, device string, bad func(string, ...any)) {
	t := in.Type
	st, prefix := t.In[len(t.In)-1].Type, ""
	if verb == "READ" {
		st = t.Out[0].Type
	}
	for _, x := range in.Params {
		if x.Slot == t.InPin("PREFIX").Slot {
			prefix = x.Value.S
		}
	}
	by := map[string]*runtime.PointDef{}
	for i := range p.Points {
		by[compile.Key(p.Points[i].Name)] = &p.Points[i]
	}
	for _, f := range st.Struct.Fields {
		d := by[compile.Key(prefix+f.Name)]
		switch {
		case d == nil:
			bad("no point %q for field %s of %s", prefix+f.Name, f.Name, st.Struct.Name)
		case d.Device != device:
			bad("point %s is on device %s, but this block runs on %s", d.Name, d.Device, device)
		case d.Type.String() != f.Type.String():
			bad("point %s is %s, but field %s of %s is %s", d.Name, d.Type, f.Name, st.Struct.Name, f.Type)
		}
	}
}

// Place says where an application instance runs.
func (p *Project) Place(inst string) runtime.Place { return p.place[compile.Key(inst)] }

// Device finds a device by name.
func (p *Project) Device(name string) *Device {
	for i := range p.Manifest.Devices {
		if strings.EqualFold(p.Manifest.Devices[i].Name, name) {
			return &p.Manifest.Devices[i]
		}
	}
	return nil
}

// Engine builds the runtime for one device, or for all of them when device
// is empty. send carries messages to devices outside this process.
func (p *Project) Engine(device string, send func(string, runtime.Message)) (*runtime.Engine, error) {
	if err := p.Err(); err != nil {
		return nil, err
	}
	return runtime.New(runtime.Options{App: p.App, Place: p.Place, Device: device, Points: p.Points, Send: send})
}
