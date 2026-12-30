// Package compile turns parsed declarations into checked, runnable types.
// Algorithms and guards become one ST program per basic block type, run with
// a selector over a single variable frame, so they share the block's state
// the way the standard says they do.
package compile

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/brooksg44/cuttle/lang"
	"github.com/joyautomation/nautilus/lang/ir"
	"github.com/joyautomation/nautilus/lang/st"
)

// Key folds an identifier: IEC names are case-insensitive.
func Key(s string) string { return strings.ToLower(s) }

const (
	selName   = "ZZ_SEL"
	guardName = "ZZ_GUARD"
	guardBase = 100000
)

type Pin struct {
	Name string
	Type *ir.Type
	Slot int
}

type Event struct {
	Name string
	With []int // frame slots sampled (inputs) or published (outputs)
}

type Action struct {
	Alg    int // selector, 0 for none
	Output int // event output index, -1 for none
}

type State struct {
	Name    string
	Actions []Action
	Trans   []Trans
}

type Trans struct {
	Event int // event input index, -1 for none
	Guard int // selector, 0 for none
	To    int
}

// Ref addresses an event or data pin in a network. Inst is -1 for the
// enclosing type's own boundary.
type Ref struct{ Inst, Pin int }

type EventConn struct{ Src, Dst Ref }

// DataConn's pins are frame slots. A literal source is folded into a param.
type DataConn struct{ Src, Dst Ref }

type Param struct {
	Slot  int
	Value ir.Value
}

type Instance struct {
	Name   string
	Type   *Type
	Params []Param
}

// Type is a checked function block type or application.
type Type struct {
	Decl *lang.Type
	Name string
	Kind lang.Kind

	EI, EO  []Event
	In, Out []Pin
	Prog    *ir.Program // frame layout, and the algorithms of a basic block
	Sel     int
	Guard   int

	States []State

	Insts  []Instance
	EConns []EventConn
	DConns []DataConn
}

func (t *Type) EventIn(name string) int  { return findEvent(t.EI, name) }
func (t *Type) EventOut(name string) int { return findEvent(t.EO, name) }
func (t *Type) Inst(name string) int {
	for i := range t.Insts {
		if strings.EqualFold(t.Insts[i].Name, name) {
			return i
		}
	}
	return -1
}

func findEvent(es []Event, name string) int {
	for i := range es {
		if strings.EqualFold(es[i].Name, name) {
			return i
		}
	}
	return -1
}

func findPin(ps []Pin, name string) *Pin {
	for i := range ps {
		if strings.EqualFold(ps[i].Name, name) {
			return &ps[i]
		}
	}
	return nil
}

func (t *Type) InPin(name string) *Pin  { return findPin(t.In, name) }
func (t *Type) OutPin(name string) *Pin { return findPin(t.Out, name) }

// Source is one file of the project.
type Source struct{ File, Text string }

// Result is every type in scope and the diagnostics met compiling them.
type Result struct {
	Types map[string]*Type // by Key(name)
	Diags []*lang.Error
	// Broken is set when a file didn't parse. What it declares is missing, so
	// complaints that a name is unknown are held back until it does.
	Broken bool
}

// Err is the first error among the diagnostics, or nil. Warnings don't count.
func (r *Result) Err() error {
	for _, d := range r.Diags {
		if !d.Warn {
			return d
		}
	}
	return nil
}

type compiler struct {
	res   *Result
	decls map[string]*lang.Type
	busy  map[string]bool
	opts  st.LowerOpts
}

func (c *compiler) errorf(p lang.Pos, f string, a ...any) {
	c.res.Diags = append(c.res.Diags, &lang.Error{Pos: p, Msg: fmt.Sprintf(f, a...)})
}
func (c *compiler) warnf(p lang.Pos, f string, a ...any) {
	c.res.Diags = append(c.res.Diags, &lang.Error{Pos: p, Msg: fmt.Sprintf(f, a...), Warn: true})
}

// Compile checks every declaration in fbs. stLibs are Structured Text files
// (TYPEs, FUNCTIONs, FUNCTION_BLOCKs) that algorithms may use.
func Compile(fbs, stLibs []Source) *Result {
	c := &compiler{res: &Result{Types: map[string]*Type{}}, decls: map[string]*lang.Type{}, busy: map[string]bool{}}
	c.library(stLibs)
	var order []*lang.Type
	for _, s := range fbs {
		ts, err := lang.Parse(s.File, s.Text)
		if err != nil {
			c.res.Diags = append(c.res.Diags, err.(*lang.Error))
			c.res.Broken = true
			continue
		}
		for _, t := range ts {
			if prev := c.decls[Key(t.Name)]; prev != nil {
				c.errorf(t.Pos, "%s is already declared at %s", t.Name, prev.Pos)
				continue
			}
			c.decls[Key(t.Name)] = t
			order = append(order, t)
		}
	}
	for _, t := range order {
		c.typ(t)
	}
	sort.SliceStable(c.res.Diags, func(i, j int) bool {
		a, b := c.res.Diags[i].Pos, c.res.Diags[j].Pos
		if a.File != b.File {
			return a.File < b.File
		}
		return a.Line < b.Line
	})
	return c.res
}

func (c *compiler) library(libs []Source) {
	var sb strings.Builder
	var lines []lang.Pos
	for _, l := range libs {
		text := strings.TrimSuffix(l.Text, "\n") + "\n"
		sb.WriteString(text)
		for i := 0; i < strings.Count(text, "\n"); i++ {
			lines = append(lines, lang.Pos{File: l.File, Line: i + 1, Col: 1})
		}
	}
	sb.WriteString("PROGRAM ZZ_LIB\nEND_PROGRAM\n")
	prog, d := lower(sb.String(), lines, st.LowerOpts{})
	if d != nil {
		c.res.Diags = append(c.res.Diags, d)
		return
	}
	c.opts = st.LowerOpts{Types: prog.Types, UserFBs: map[string]*ir.FBDef{}, UserFuncs: map[string]*ir.FuncDef{}}
	for _, f := range prog.UserFBs {
		c.opts.UserFBs[f.Name] = f
	}
	for _, f := range prog.UserFuncs {
		c.opts.UserFuncs[f.Name] = f
	}
}

// Structs are the STRUCT types that Structured Text files declare.
func Structs(libs []Source) (out []*ir.Type) {
	c := &compiler{res: &Result{}}
	c.library(libs)
	for _, t := range c.opts.Types {
		if t.Kind == ir.TypeStruct {
			out = append(out, t)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Struct.Name < out[j].Struct.Name })
	return out
}

// lower compiles generated ST, mapping an error's line back to its source.
func lower(src string, lines []lang.Pos, o st.LowerOpts) (*ir.Program, *lang.Error) {
	at := func(p st.Pos, msg string) *lang.Error {
		// The messages carry "line N:" of the generated text; drop it.
		if i := strings.Index(msg, ": "); i > 0 && strings.HasPrefix(msg, "line ") {
			msg = msg[i+2:]
		}
		out := lang.Pos{Line: 1, Col: 1}
		for i := min(p.Line, len(lines)); i > 0; i-- {
			if lines[i-1].Line > 0 {
				out = lines[i-1]
				if i == p.Line && p.Col > 1 && out.Col == 1 {
					out.Col = p.Col
				}
				break
			}
		}
		return &lang.Error{Pos: out, Msg: msg}
	}
	ast, err := st.Parse(src)
	if err != nil {
		pos, _ := st.ParseErrorPos(err)
		return nil, at(pos, err.Error())
	}
	prog, err := st.LowerWithOpts(ast, o)
	if err != nil {
		if le, ok := st.AsLowerError(err); ok {
			return nil, at(le.Pos, le.Error())
		}
		return nil, at(st.Pos{}, err.Error())
	}
	return prog, nil
}

type gen struct {
	sb    strings.Builder
	lines []lang.Pos
}

func (g *gen) add(p lang.Pos, text string) {
	for i, l := range strings.Split(text, "\n") {
		g.sb.WriteString(l + "\n")
		q := p
		if p.Line > 0 {
			q.Line += i
			if i > 0 {
				q.Col = 1
			}
		}
		g.lines = append(g.lines, q)
	}
}

func (c *compiler) typ(d *lang.Type) *Type {
	k := Key(d.Name)
	if t := c.res.Types[k]; t != nil {
		return t
	}
	c.busy[k] = true
	defer delete(c.busy, k)
	t := &Type{Decl: d, Name: d.Name, Kind: d.Kind}
	// Registered even when broken: one bad block shouldn't also report every
	// instance of it as an unknown type.
	c.res.Types[k] = t

	seen := map[string]bool{}
	dup := func(p lang.Pos, name string) {
		if seen[Key(name)] {
			c.errorf(p, "%s is declared twice in %s", name, d.Name)
		}
		seen[Key(name)] = true
	}
	for _, es := range [][]lang.Event{d.EventIn, d.EventOut} {
		for _, e := range es {
			dup(e.Pos, e.Name)
		}
	}
	g := &gen{}
	g.add(lang.Pos{}, "PROGRAM ZZ_FB\nVAR")
	constant := false
	for _, vs := range [][]lang.Var{d.In, d.Out, d.Internal} {
		for _, v := range vs {
			dup(v.Pos, v.Name)
			if v.Const != constant {
				constant = v.Const
				g.add(lang.Pos{}, "END_VAR\nVAR"+map[bool]string{true: " CONSTANT"}[constant])
			}
			decl := v.Name + " : " + v.Type
			if v.Init != "" {
				decl += " := " + v.Init
			}
			g.add(v.Pos, decl+";")
		}
	}
	if constant {
		g.add(lang.Pos{}, "END_VAR\nVAR")
	}
	g.add(lang.Pos{}, selName+" : DINT;\n"+guardName+" : BOOL;\nEND_VAR\nCASE "+selName+" OF")
	for i, a := range d.Algorithms {
		g.add(lang.Pos{}, fmt.Sprintf("%d:\n%s := FALSE;", i+1, guardName))
		g.add(a.Body0, strings.Repeat(" ", a.Body0.Col-1)+a.Body)
	}
	for i, tr := range d.Transitions {
		if tr.Guard != "" {
			g.add(lang.Pos{}, fmt.Sprintf("%d:\n%s := (", guardBase+i, guardName))
			g.add(tr.GuardPos, tr.Guard)
			g.add(lang.Pos{}, ");")
		}
	}
	g.add(lang.Pos{}, fmt.Sprintf("0: %s := FALSE;\nEND_CASE;\nEND_PROGRAM", guardName))
	prog, diag := lower(g.sb.String(), g.lines, c.opts)
	if diag != nil {
		if diag.Pos.File == "" {
			diag.Pos = d.Pos
		}
		c.res.Diags = append(c.res.Diags, diag)
		return t
	}
	t.Prog = prog
	slot := func(name string) int {
		for i := range prog.Slots {
			if strings.EqualFold(prog.Slots[i].Name, name) {
				return i
			}
		}
		return -1
	}
	t.Sel, t.Guard = slot(selName), slot(guardName)
	pins := func(vs []lang.Var) (out []Pin) {
		for _, v := range vs {
			s := slot(v.Name)
			ty := prog.Slots[s].Type
			if ty.Kind == ir.TypeFB {
				c.errorf(v.Pos, "%s: a 61131-3 function block instance belongs in VAR, not in the interface", v.Name)
			}
			out = append(out, Pin{Name: v.Name, Type: ty, Slot: s})
		}
		return
	}
	t.In, t.Out = pins(d.In), pins(d.Out)
	used := map[int]bool{}
	events := func(es []lang.Event, ps []Pin, dir string) (out []Event) {
		for _, e := range es {
			ev := Event{Name: e.Name}
			for _, w := range e.With {
				if p := findPin(ps, w); p != nil {
					ev.With = append(ev.With, p.Slot)
					used[p.Slot] = true
				} else {
					c.errorf(e.Pos, "event %s: WITH %s names no %s variable of %s", e.Name, w, dir, d.Name)
				}
			}
			out = append(out, ev)
		}
		return
	}
	t.EI, t.EO = events(d.EventIn, t.In, "input"), events(d.EventOut, t.Out, "output")
	if d.Kind != lang.Service {
		for i, ps := range [][]Pin{t.In, t.Out} {
			for j, p := range ps {
				if !used[p.Slot] {
					v, why := append(d.In, d.Out...)[i*len(d.In)+j], "input event samples it, so a connection to it is never read"
					if i == 1 {
						why = "output event publishes it, so a connection from it never changes"
					}
					c.warnf(v.Pos, "%s is in no event's WITH list: no %s", v.Name, why)
				}
			}
		}
	}
	switch d.Kind {
	case lang.Basic:
		c.ecc(t)
	case lang.Composite, lang.Application:
		c.network(t)
	}
	return t
}

func (c *compiler) ecc(t *Type) {
	d := t.Decl
	algs, states := map[string]int{}, map[string]int{}
	for i, a := range d.Algorithms {
		if algs[Key(a.Name)] != 0 {
			c.errorf(a.Pos, "algorithm %s is declared twice", a.Name)
		}
		algs[Key(a.Name)] = i + 1
	}
	usedAlg := map[int]bool{}
	for i, s := range d.States {
		if _, ok := states[Key(s.Name)]; ok {
			c.errorf(s.Pos, "state %s is declared twice", s.Name)
		}
		states[Key(s.Name)] = i
		out := State{Name: s.Name}
		for _, a := range s.Actions {
			act := Action{Output: -1}
			if a.Algorithm != "" {
				if act.Alg = algs[Key(a.Algorithm)]; act.Alg == 0 {
					c.errorf(a.Pos, "state %s runs unknown algorithm %s", s.Name, a.Algorithm)
				}
				usedAlg[act.Alg] = true
			}
			if a.Output != "" {
				if act.Output = t.EventOut(a.Output); act.Output < 0 {
					c.errorf(a.Pos, "state %s emits unknown output event %s", s.Name, a.Output)
				}
			}
			out.Actions = append(out.Actions, act)
		}
		t.States = append(t.States, out)
	}
	for i, a := range d.Algorithms {
		if !usedAlg[i+1] {
			c.warnf(a.Pos, "no state runs algorithm %s", a.Name)
		}
	}
	always := map[int]bool{}
	for i, tr := range d.Transitions {
		from, ok1 := states[Key(tr.From)]
		to, ok2 := states[Key(tr.To)]
		if !ok1 || !ok2 {
			n := tr.From
			if ok1 {
				n = tr.To
			}
			c.errorf(tr.Pos, "transition names unknown state %s", n)
			continue
		}
		x := Trans{Event: -1, To: to}
		if tr.Event != "" {
			if x.Event = t.EventIn(tr.Event); x.Event < 0 {
				c.errorf(tr.Pos, "unknown input event %s (a condition on data goes in brackets: [%s])", tr.Event, tr.Event)
				continue
			}
		}
		if tr.Guard != "" {
			x.Guard = guardBase + i
		}
		if always[from] {
			c.warnf(tr.Pos, "never taken: an earlier transition from %s is unconditional", tr.From)
		}
		if tr.Event == "" && tr.Guard == "" {
			always[from] = true
		}
		t.States[from].Trans = append(t.States[from].Trans, x)
	}
	// Reachability, and loops nothing can stop.
	reach, todo := map[int]bool{0: true}, []int{0}
	for len(todo) > 0 {
		s := t.States[todo[0]]
		todo = todo[1:]
		for _, x := range s.Trans {
			if !reach[x.To] {
				reach[x.To] = true
				todo = append(todo, x.To)
			}
		}
	}
	for i, s := range t.States {
		if !reach[i] {
			c.warnf(d.States[i].Pos, "state %s is unreachable from %s", s.Name, t.States[0].Name)
		}
		at := i
		for n := 0; n <= len(t.States); n++ {
			tr := t.States[at].Trans
			if len(tr) == 0 || tr[0].Event >= 0 || tr[0].Guard != 0 {
				break
			}
			if at = tr[0].To; at == i {
				c.errorf(d.States[i].Pos, "state %s is in a loop of unconditional transitions that never ends", s.Name)
				break
			}
		}
	}
}

func isLiteral(s string) bool {
	if s == "" {
		return false
	}
	return s[0] == '\'' || s[0] == '"' || s[0] == '-' || s[0] == '+' || s[0] >= '0' && s[0] <= '9' ||
		strings.Contains(s, "#") || strings.EqualFold(s, "TRUE") || strings.EqualFold(s, "FALSE")
}

// constant evaluates an ST constant expression as a value of pin p.
func (c *compiler) constant(pos lang.Pos, p *Pin, declType, text string) (ir.Value, bool) {
	g := &gen{}
	g.add(pos, "PROGRAM ZZ_CONST VAR V : "+declType+" := "+strings.ReplaceAll(text, "\n", " ")+"; END_VAR END_PROGRAM")
	prog, d := lower(g.sb.String(), g.lines, c.opts)
	if d != nil {
		d.Pos = pos
		c.res.Diags = append(c.res.Diags, d)
		return ir.Value{}, false
	}
	return ir.NewFrame(prog).Slots[0], true
}

func declType(d *lang.Type, name string) string {
	for _, v := range d.In {
		if strings.EqualFold(v.Name, name) {
			return v.Type
		}
	}
	return ""
}

func (c *compiler) network(t *Type) {
	d := t.Decl
	names := map[string]bool{}
	for _, in := range d.Instances {
		if names[Key(in.Name)] {
			c.errorf(in.Pos, "instance %s is declared twice", in.Name)
		}
		names[Key(in.Name)] = true
		decl := c.decls[Key(in.Type)]
		var ty *Type
		switch {
		case decl == nil && c.res.Broken:
		case decl == nil:
			c.errorf(in.Pos, "%s has unknown type %s", in.Name, in.Type)
		case decl.Kind == lang.Application:
			c.errorf(in.Pos, "%s: %s is an APPLICATION, not a block type", in.Name, in.Type)
		case c.busy[Key(in.Type)]:
			c.errorf(in.Pos, "%s: %s contains itself", in.Name, in.Type)
		default:
			ty = c.typ(decl)
		}
		x := Instance{Name: in.Name, Type: ty}
		if ty != nil && ty.Prog != nil {
			for _, par := range in.Params {
				p := ty.InPin(par.Name)
				if p == nil {
					c.errorf(par.Pos, "%s has no input %s", ty.Name, par.Name)
					continue
				}
				if v, ok := c.constant(par.Pos, p, declType(decl, par.Name), par.Value); ok {
					x.Params = append(x.Params, Param{p.Slot, v})
				}
			}
		}
		t.Insts = append(t.Insts, x)
	}
	// resolve splits "inst.PIN" and finds the type that declares PIN; owner
	// is nil when an error was reported (or already has been).
	resolve := func(pos lang.Pos, ep string) (inst int, pin string, owner *Type) {
		a, b, dotted := strings.Cut(ep, ".")
		if !dotted {
			if d.Kind == lang.Application {
				c.errorf(pos, "%s: an application has no boundary; write instance.PIN", ep)
				return -1, a, nil
			}
			return -1, a, t
		}
		i := t.Inst(a)
		if i < 0 {
			c.errorf(pos, "unknown instance %s", a)
			return -1, b, nil
		}
		if o := t.Insts[i].Type; o != nil && o.Prog != nil {
			return i, b, o
		}
		return i, b, nil
	}
	type edge struct{ s, d Ref }
	seenE := map[edge]bool{}
	for _, cn := range d.EventConns {
		si, sp, so := resolve(cn.Pos, cn.Src)
		di, dp, do := resolve(cn.Pos, cn.Dst)
		if so == nil || do == nil {
			continue
		}
		s, dst := so.EventOut(sp), do.EventIn(dp)
		if si < 0 { // the boundary's inputs are sources inside
			s = t.EventIn(sp)
		}
		if di < 0 {
			dst = t.EventOut(dp)
		}
		if s < 0 {
			c.errorf(cn.Pos, "%s is not an event source", cn.Src)
			continue
		}
		if dst < 0 {
			c.errorf(cn.Pos, "%s is not an event destination", cn.Dst)
			continue
		}
		e := edge{Ref{si, s}, Ref{di, dst}}
		if seenE[e] {
			c.warnf(cn.Pos, "%s TO %s is connected twice: the event is delivered twice", cn.Src, cn.Dst)
		}
		seenE[e] = true
		t.EConns = append(t.EConns, EventConn{e.s, e.d})
	}
	driven := map[Ref]bool{}
	for _, cn := range d.DataConns {
		di, dp, do := resolve(cn.Pos, cn.Dst)
		if do == nil {
			continue
		}
		p := do.InPin(dp)
		if di < 0 {
			p = t.OutPin(dp)
		}
		if p == nil {
			c.errorf(cn.Pos, "%s is not a data destination", cn.Dst)
			continue
		}
		dst := Ref{di, p.Slot}
		if driven[dst] {
			c.errorf(cn.Pos, "%s already has a source: a data input takes one connection", cn.Dst)
			continue
		}
		driven[dst] = true
		if isLiteral(cn.Src) {
			if di < 0 {
				c.errorf(cn.Pos, "give output %s an initial value instead of connecting a literal", cn.Dst)
			} else if v, ok := c.constant(cn.Pos, p, declType(do.Decl, dp), cn.Src); ok {
				t.Insts[di].Params = append(t.Insts[di].Params, Param{p.Slot, v})
			}
			continue
		}
		si, sp, so := resolve(cn.Pos, cn.Src)
		if so == nil {
			continue
		}
		s := so.OutPin(sp)
		if si < 0 {
			s = t.InPin(sp)
		}
		if s == nil {
			c.errorf(cn.Pos, "%s is not a data source", cn.Src)
			continue
		}
		if !assignable(s.Type, p.Type) {
			c.errorf(cn.Pos, "cannot connect %s (%s) to %s (%s)", cn.Src, s.Type, cn.Dst, p.Type)
			continue
		}
		t.DConns = append(t.DConns, DataConn{Ref{si, s.Slot}, dst})
	}
	for i, in := range t.Insts {
		if in.Type == nil || in.Type.Kind == lang.Service && len(in.Type.EI) == 0 {
			continue
		}
		hit := in.Type.Prog == nil
		for _, e := range t.EConns {
			hit = hit || e.Dst.Inst == i
		}
		if !hit && !c.res.Broken && !selfStarting[Key(in.Type.Name)] && !(in.Type.Kind == lang.Service && in.Type.EventOut("IND") >= 0) {
			c.warnf(d.Instances[i].Pos, "%s receives no events, so it never runs", in.Name)
		}
	}
}

// selfStarting blocks emit without being asked.
var selfStarting = map[string]bool{}

// SelfStarting marks a service type as emitting events unprompted, which
// silences the "receives no events" warning for its instances.
func SelfStarting(name string) { selfStarting[Key(name)] = true }

// assignable follows IEC 61131-3 implicit widening: never a silent loss.
func assignable(src, dst *ir.Type) bool {
	if src.Kind == ir.TypeInt && dst.Kind == ir.TypeReal {
		return src.Enum == nil && src.BitWidth() <= 32
	}
	if src.Kind != dst.Kind {
		return false
	}
	switch src.Kind {
	case ir.TypeInt:
		if src.Enum != nil || dst.Enum != nil {
			return src.Equal(dst)
		}
		w := ir.CommonInt(src, dst)
		return src.Name == dst.Name || w.Name == dst.Name && w.BitWidth() == dst.BitWidth()
	case ir.TypeArray:
		return src.ArrLen == dst.ArrLen && assignable(src.Elem, dst.Elem)
	case ir.TypeStruct:
		return src.Equal(dst)
	}
	return true
}

// ToAny renders a value for JSON and tests; TIME becomes "T#..." text.
func ToAny(v ir.Value) any {
	switch v.Kind {
	case ir.TypeBool:
		return v.B
	case ir.TypeInt:
		if v.S != "" {
			return v.S
		}
		return v.I
	case ir.TypeReal:
		if math.IsNaN(v.F) || math.IsInf(v.F, 0) { // JSON has no such number
			return strconv.FormatFloat(v.F, 'g', -1, 64)
		}
		return v.F
	case ir.TypeTime:
		return ir.FormatDuration(v.I)
	case ir.TypeString:
		return v.S
	case ir.TypeArray:
		out := make([]any, len(v.Arr))
		for i := range v.Arr {
			out[i] = ToAny(v.Arr[i])
		}
		return out
	case ir.TypeStruct:
		out := map[string]any{}
		for i := range v.Fld {
			out[v.Struct.Fields[i].Name] = ToAny(v.Fld[i])
		}
		return out
	}
	return nil
}

// FromAny is ToAny's inverse for type t; it also takes what YAML and JSON
// decode to.
func FromAny(t *ir.Type, a any) (ir.Value, error) {
	switch x := a.(type) {
	case nil:
		return ir.Value{}, fmt.Errorf("no value given")
	case []any:
		if t.Kind != ir.TypeArray || len(x) != t.ArrLen {
			return ir.Value{}, fmt.Errorf("%d elements do not fit %s", len(x), t)
		}
		v := ir.Zero(t)
		for i := range x {
			e, err := FromAny(t.Elem, x[i])
			if err != nil {
				return v, err
			}
			v.Arr[i] = e
		}
		return v, nil
	case interface{ String() string }: // json.Number
		if i, err := strconv.ParseInt(x.String(), 10, 64); err == nil {
			a = i
		} else if f, err := strconv.ParseFloat(x.String(), 64); err == nil {
			a = f
		}
	case string:
		if f, err := strconv.ParseFloat(x, 64); t.Kind == ir.TypeReal && err == nil && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return ir.RealVal(f), nil
		}
	case float64:
		if t.Kind == ir.TypeInt && x == float64(int64(x)) {
			a = int64(x)
		}
	}
	if t.Kind == ir.TypeArray {
		return ir.Value{}, fmt.Errorf("%s needs a list", t)
	}
	return ir.SeedFromInit(t, a)
}
