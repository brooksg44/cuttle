// Package edit changes .fb source the way a diagram editor needs: one small
// operation at a time, touching only the text the operation is about, so
// comments, alignment and everything else a person wrote stay as they were.
package edit

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/brooksg44/cuttle/compile"
	"github.com/brooksg44/cuttle/lang"
)

// Op is one change to one type. Which fields matter depends on Do.
type Op struct {
	Do   string `json:"do"`
	Name string `json:"name"` // the block, state, pin, algorithm or new type
	To   string `json:"to"`   // a new name, or a transition's target
	Type string `json:"type"` // a block's type, a pin's data type, or the kind of a new type

	Pin   string `json:"pin"`
	Value string `json:"value"` // ST text; "" removes

	Src   string `json:"src"` // inst.PIN; inputs.PIN and outputs.PIN are the boundary
	Dst   string `json:"dst"`
	Event bool   `json:"event"` // the connection carries an event

	From  string `json:"from"`  // a transition's source
	Index int    `json:"index"` // a transition's place among all of them
	On    string `json:"on"`    // a transition's event
	Guard string `json:"guard"`

	Actions []Action `json:"actions"`
	Section string   `json:"section"` // EVENT_INPUT, EVENT_OUTPUT, VAR_INPUT, VAR_OUTPUT or VAR
	With    []string `json:"with"`

	Layout map[string][2]int `json:"layout"` // merged into what is there
}

type Action struct {
	Algorithm string `json:"algorithm"`
	Output    string `json:"output"`
}

// Boundary names a composite's own pins in a diagram.
const (
	Inputs  = "inputs"
	Outputs = "outputs"
)

type doc struct {
	text  string
	t     *lang.Type
	types map[string]*lang.Type
}

// Apply runs ops in order on the type called name in text. types is what the
// project declares, for looking up pins. The result always parses.
func Apply(file, text, name string, types map[string]*lang.Type, ops []Op) (string, error) {
	for _, op := range ops {
		ts, err := lang.Parse(file, text)
		if err != nil {
			return "", fmt.Errorf("fix this first: %w", err)
		}
		d := &doc{text: text, types: types}
		for _, t := range ts {
			if strings.EqualFold(t.Name, name) {
				d.t = t
			}
		}
		if d.t == nil {
			return "", fmt.Errorf("%s no longer declares %s", file, name)
		}
		if err := d.apply(op, ts); err != nil {
			return "", err
		}
		after, err := lang.Parse(file, d.text)
		if err != nil {
			return "", fmt.Errorf("that isn't valid here: %s", err.(*lang.Error).Msg)
		}
		want := len(ts)
		if op.Do == "newType" {
			want++
		}
		if len(after) != want { // text that closed the declaration and opened another
			return "", fmt.Errorf("that isn't valid here")
		}
		text = d.text
	}
	return text, nil
}

var identRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ident(s string) error {
	if !identRE.MatchString(s) {
		return fmt.Errorf("%q is not a name: use letters, digits and _, not starting with a digit", s)
	}
	if reserved[strings.ToUpper(s)] || strings.HasPrefix(strings.ToUpper(s), "END_") {
		return fmt.Errorf("%s is a reserved word", s)
	}
	return nil
}

var reserved = map[string]bool{}

func init() {
	for _, k := range strings.Fields(`FUNCTION_BLOCK APPLICATION EVENT_INPUT EVENT_OUTPUT VAR VAR_INPUT VAR_OUTPUT CONSTANT
		EC_STATES EC_TRANSITIONS ALGORITHM FBS EVENT_CONNECTIONS DATA_CONNECTIONS SERVICE WITH TO IN ST TRUE FALSE IF THEN
		ELSE ELSIF CASE OF FOR WHILE REPEAT UNTIL DO EXIT RETURN AND OR XOR NOT MOD STRUCT TYPE ARRAY INPUTS OUTPUTS`) {
		reserved[k] = true
	}
}

func (d *doc) splice(s lang.Span, with string) { d.text = d.text[:s.Start] + with + d.text[s.End:] }

func lineStart(s string, off int) int { return strings.LastIndexByte(s[:off], '\n') + 1 }
func lineEnd(s string, off int) int {
	if i := strings.IndexByte(s[off:], '\n'); i >= 0 {
		return off + i + 1
	}
	return len(s)
}

// remove deletes a statement, and its line with it when it was alone there.
func (d *doc) remove(s lang.Span) {
	a, b := lineStart(d.text, s.Start), lineEnd(d.text, s.End)
	before, after := strings.TrimSpace(d.text[a:s.Start]), strings.TrimSpace(d.text[s.End:b])
	if before == "" && (after == "" || strings.HasPrefix(after, "//") || strings.HasPrefix(after, "(*") && strings.Index(after, "*)") == len(after)-2) {
		d.splice(lang.Span{Start: a, End: b}, "")
		return
	}
	e := s.End
	for e < len(d.text) && (d.text[e] == ' ' || d.text[e] == '\t') {
		e++
	}
	d.splice(lang.Span{Start: s.Start, End: e}, "")
}

var order = []string{"EVENT_INPUT", "EVENT_OUTPUT", "VAR_INPUT", "VAR_OUTPUT", "VAR", "VAR CONSTANT", "FBS", "EC_STATES",
	"EVENT_CONNECTIONS", "EC_TRANSITIONS", "DATA_CONNECTIONS", "ALGORITHM"}

func rank(k string) int {
	for i, o := range order {
		if o == k {
			return i
		}
	}
	return len(order)
}

var closers = map[string]string{"EVENT_INPUT": "END_EVENT", "EVENT_OUTPUT": "END_EVENT", "VAR_INPUT": "END_VAR", "VAR_OUTPUT": "END_VAR",
	"VAR": "END_VAR", "FBS": "END_FBS", "EC_STATES": "END_STATES", "EC_TRANSITIONS": "END_TRANSITIONS",
	"EVENT_CONNECTIONS": "END_CONNECTIONS", "DATA_CONNECTIONS": "END_CONNECTIONS"}

// add puts a statement at the end of a section, creating the section in its
// usual place if the type has none.
func (d *doc) add(section, stmt string) {
	for i := len(d.t.Sections) - 1; i >= 0; i-- {
		s := d.t.Sections[i]
		if s.Kind != section {
			continue
		}
		a := lineStart(d.text, s.Close)
		if indent := d.text[a:s.Close]; strings.TrimSpace(indent) == "" {
			d.text = d.text[:a] + indent + "  " + stmt + "\n" + d.text[a:]
		} else {
			d.text = d.text[:s.Close] + stmt + " " + d.text[s.Close:]
		}
		return
	}
	d.block(section, section+"\n  "+stmt+"\n"+closers[section])
}

// block puts whole sections after the last one that belongs before them.
func (d *doc) block(section, text string) {
	at := d.t.NameEnd
	for _, s := range d.t.Sections {
		if rank(s.Kind) <= rank(section) {
			at = s.End
		}
	}
	d.text = d.text[:at] + "\n" + text + d.text[at:]
}

func (d *doc) network() error {
	if d.t.Kind != lang.Composite && d.t.Kind != lang.Application {
		return fmt.Errorf("%s has no network", d.t.Name)
	}
	return nil
}

func (d *doc) chart() error {
	if d.t.Kind != lang.Basic {
		return fmt.Errorf("%s has no execution control chart", d.t.Name)
	}
	return nil
}

func (d *doc) inst(name string) (*lang.Instance, error) {
	for i := range d.t.Instances {
		if strings.EqualFold(d.t.Instances[i].Name, name) {
			return &d.t.Instances[i], nil
		}
	}
	return nil, fmt.Errorf("no block %s in %s", name, d.t.Name)
}

func (d *doc) state(name string) (*lang.State, error) {
	for i := range d.t.States {
		if strings.EqualFold(d.t.States[i].Name, name) {
			return &d.t.States[i], nil
		}
	}
	return nil, fmt.Errorf("no state %s in %s", name, d.t.Name)
}

func (d *doc) trans(op Op) (*lang.Transition, error) {
	if op.Index >= 0 && op.Index < len(d.t.Transitions) {
		// The names guard against a diagram drawn before the text changed.
		if tr := &d.t.Transitions[op.Index]; op.From == "" || strings.EqualFold(tr.From, op.From) {
			return tr, nil
		}
	}
	return nil, fmt.Errorf("that transition is no longer there")
}

func (d *doc) conns(event bool) (string, []lang.Connection) {
	if event {
		return "EVENT_CONNECTIONS", d.t.EventConns
	}
	return "DATA_CONNECTIONS", d.t.DataConns
}

// end turns a diagram's endpoint into the text's: boundary pins stand alone.
func end(s string) string {
	a, b, ok := strings.Cut(s, ".")
	if ok && (a == Inputs || a == Outputs) {
		return b
	}
	return s
}

func (d *doc) apply(op Op, all []*lang.Type) error {
	switch op.Do {
	case "newType":
		return d.newType(op, all)
	case "layout":
		return d.layout(op.Layout, "", "")
	case "clearLayout":
		if d.t.LayoutAt.End > 0 {
			d.remove(d.t.LayoutAt)
		}
		return nil
	case "addPin", "setPin", "delPin":
		return d.pin(op)
	}
	switch op.Do {
	case "addBlock", "delBlock", "renameBlock", "setParam", "connect", "disconnect":
		if err := d.network(); err != nil {
			return err
		}
	default:
		if err := d.chart(); err != nil {
			return err
		}
	}
	switch op.Do {
	case "addBlock":
		if err := ident(op.Name); err != nil {
			return err
		}
		if in, _ := d.inst(op.Name); in != nil {
			return fmt.Errorf("there is already a block called %s", in.Name)
		}
		if err := ident(op.Type); err != nil {
			return err
		}
		d.add("FBS", op.Name+" : "+op.Type+";")
		return nil
	case "delBlock":
		in, err := d.inst(op.Name)
		if err != nil {
			return err
		}
		spans := []lang.Span{in.Span}
		for _, cs := range [][]lang.Connection{d.t.EventConns, d.t.DataConns} {
			for _, c := range cs {
				for _, e := range []string{c.Src, c.Dst} {
					if a, _, ok := strings.Cut(e, "."); ok && strings.EqualFold(a, op.Name) {
						spans = append(spans, c.Span)
						break
					}
				}
			}
		}
		d.removeAll(spans)
		return d.reparse(func() error { return d.layout(nil, op.Name, "") })
	case "renameBlock":
		in, err := d.inst(op.Name)
		if err != nil {
			return err
		}
		if err := ident(op.To); err != nil {
			return err
		}
		if x, _ := d.inst(op.To); x != nil && x != in {
			return fmt.Errorf("there is already a block called %s", x.Name)
		}
		at := []int{in.Start}
		for _, cs := range [][]lang.Connection{d.t.EventConns, d.t.DataConns} {
			for _, c := range cs {
				if a, _, ok := strings.Cut(c.Src, "."); ok && strings.EqualFold(a, op.Name) {
					at = append(at, c.Start)
				}
				if a, _, ok := strings.Cut(c.Dst, "."); ok && strings.EqualFold(a, op.Name) {
					at = append(at, c.DstOff)
				}
			}
		}
		d.renameAt(at, len(op.Name), op.To)
		return d.reparse(func() error { return d.layout(nil, op.Name, op.To) })
	case "setParam":
		return d.param(op)
	case "connect":
		return d.connect(op)
	case "disconnect":
		_, cs := d.conns(op.Event)
		for i := len(cs) - 1; i >= 0; i-- {
			if strings.EqualFold(cs[i].Src, end(op.Src)) && strings.EqualFold(cs[i].Dst, end(op.Dst)) {
				d.remove(cs[i].Span)
				return nil
			}
		}
		return fmt.Errorf("that connection is no longer there")

	case "addState":
		if err := ident(op.Name); err != nil {
			return err
		}
		if s, _ := d.state(op.Name); s != nil {
			return fmt.Errorf("there is already a state called %s", s.Name)
		}
		d.add("EC_STATES", op.Name+";")
		return nil
	case "delState":
		s, err := d.state(op.Name)
		if err != nil {
			return err
		}
		if len(d.t.States) == 1 {
			return fmt.Errorf("a chart needs at least one state")
		}
		spans := []lang.Span{s.Span}
		for _, t := range d.t.Transitions {
			if strings.EqualFold(t.From, op.Name) || strings.EqualFold(t.To, op.Name) {
				spans = append(spans, t.Span)
			}
		}
		d.removeAll(spans)
		return d.reparse(func() error { return d.layout(nil, op.Name, "") })
	case "renameState":
		s, err := d.state(op.Name)
		if err != nil {
			return err
		}
		if err := ident(op.To); err != nil {
			return err
		}
		if x, _ := d.state(op.To); x != nil && x != s {
			return fmt.Errorf("there is already a state called %s", x.Name)
		}
		at := []int{s.Start}
		for _, t := range d.t.Transitions {
			if strings.EqualFold(t.From, op.Name) {
				at = append(at, t.Start)
			}
			if strings.EqualFold(t.To, op.Name) {
				at = append(at, t.ToOff)
			}
		}
		d.renameAt(at, len(op.Name), op.To)
		return d.reparse(func() error { return d.layout(nil, op.Name, op.To) })
	case "initialState":
		s, err := d.state(op.Name)
		if err != nil {
			return err
		}
		first := d.t.States[0]
		if s.Start == first.Start {
			return nil
		}
		a, b := d.text[first.Start:first.End], d.text[s.Start:s.End]
		d.splice(s.Span, a)
		d.splice(first.Span, b)
		return nil
	case "setActions":
		s, err := d.state(op.Name)
		if err != nil {
			return err
		}
		var as, missing []string
		for _, a := range op.Actions {
			x := a.Algorithm
			if x != "" {
				if err := ident(x); err != nil {
					return err
				}
				if !hasAlg(d.t, x) && !contains(missing, x) {
					missing = append(missing, x)
				}
			}
			if a.Output != "" {
				if err := ident(a.Output); err != nil {
					return err
				}
				x = strings.TrimSpace(x + " -> " + a.Output)
			}
			if x != "" {
				as = append(as, x)
			}
		}
		text := s.Name
		if len(as) > 0 {
			text += " : " + strings.Join(as, ", ")
		}
		d.splice(s.Span, text+";")
		for _, x := range missing {
			if err := d.reparse(func() error {
				d.block("ALGORITHM", "ALGORITHM "+x+" IN ST:\n  ;\nEND_ALGORITHM")
				return nil
			}); err != nil {
				return err
			}
		}
		return nil
	case "delAlgorithm":
		for _, a := range d.t.Algorithms {
			if strings.EqualFold(a.Name, op.Name) {
				d.remove(a.Span)
				return nil
			}
		}
		return fmt.Errorf("no algorithm %s", op.Name)

	case "addTransition":
		for _, n := range []string{op.From, op.To} {
			if _, err := d.state(n); err != nil {
				return err
			}
		}
		c, err := condition(op)
		if err != nil {
			return err
		}
		d.add("EC_TRANSITIONS", op.From+" TO "+op.To+" := "+c+";")
		return nil
	case "setTransition":
		tr, err := d.trans(op)
		if err != nil {
			return err
		}
		c, err := condition(op)
		if err != nil {
			return err
		}
		to := tr.To
		if op.To != "" {
			if _, err := d.state(op.To); err != nil {
				return err
			}
			to = op.To
		}
		d.splice(lang.Span{Start: tr.ToOff, End: tr.End}, to+" := "+c+";")
		return nil
	case "delTransition":
		tr, err := d.trans(op)
		if err != nil {
			return err
		}
		d.remove(tr.Span)
		return nil
	case "raiseTransition": // try it before the one now ahead of it
		tr, err := d.trans(op)
		if err != nil {
			return err
		}
		for i := op.Index - 1; i >= 0; i-- {
			if p := d.t.Transitions[i]; strings.EqualFold(p.From, tr.From) {
				a, b := d.text[p.Start:p.End], d.text[tr.Start:tr.End]
				d.splice(tr.Span, a)
				d.splice(p.Span, b)
				return nil
			}
		}
		return nil
	}
	return fmt.Errorf("unknown edit %q", op.Do)
}

func condition(op Op) (string, error) {
	g := strings.TrimSpace(op.Guard)
	if op.On != "" {
		if err := ident(op.On); err != nil {
			return "", err
		}
	}
	switch {
	case g == "" && op.On == "":
		return "1", nil
	case g == "":
		return op.On, nil
	case op.On == "":
		return "[" + g + "]", nil
	}
	return op.On + " [" + g + "]", nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

func hasAlg(t *lang.Type, n string) bool {
	for _, a := range t.Algorithms {
		if strings.EqualFold(a.Name, n) {
			return true
		}
	}
	return false
}

// removeAll deletes statements, last first so that offsets stay good.
func (d *doc) removeAll(ss []lang.Span) {
	for len(ss) > 0 {
		m := 0
		for i := range ss {
			if ss[i].Start > ss[m].Start {
				m = i
			}
		}
		d.remove(ss[m])
		ss = append(ss[:m], ss[m+1:]...)
	}
}

func (d *doc) renameAt(at []int, n int, to string) {
	for len(at) > 0 {
		m := 0
		for i := range at {
			if at[i] > at[m] {
				m = i
			}
		}
		d.splice(lang.Span{Start: at[m], End: at[m] + n}, to)
		at = append(at[:m], at[m+1:]...)
	}
}

// reparse brings the offsets up to date before a second change.
func (d *doc) reparse(f func() error) error {
	ts, err := lang.Parse("", d.text)
	if err != nil {
		return fmt.Errorf("that isn't valid here: %s", err.(*lang.Error).Msg)
	}
	for _, t := range ts {
		if strings.EqualFold(t.Name, d.t.Name) {
			d.t = t
		}
	}
	return f()
}

func (d *doc) varOf(typ, pin string) *lang.Var {
	if t := d.types[compile.Key(typ)]; t != nil {
		for i := range t.In {
			if strings.EqualFold(t.In[i].Name, pin) {
				return &t.In[i]
			}
		}
	}
	return nil
}

func (d *doc) param(op Op) error {
	in, err := d.inst(op.Name)
	if err != nil {
		return err
	}
	v := strings.TrimSpace(op.Value)
	pin := op.Pin
	if x := d.varOf(in.Type, op.Pin); x != nil {
		pin = x.Name
		if v != "" && strings.EqualFold(x.Type, "STRING") && v[0] != '\'' {
			v = "'" + strings.NewReplacer("$", "$$", "'", "$'").Replace(v) + "'"
		}
	}
	if err := ident(pin); err != nil {
		return err
	}
	if strings.ContainsAny(v, ";\n") {
		return fmt.Errorf("a parameter is one constant value")
	}
	var ps []string
	found := false
	for _, p := range in.Params {
		if !strings.EqualFold(p.Name, pin) {
			ps = append(ps, p.Name+" := "+p.Value)
		} else if found = true; v != "" {
			ps = append(ps, p.Name+" := "+v)
		}
	}
	if !found && v != "" {
		ps = append(ps, pin+" := "+v)
	}
	s := ""
	if len(ps) > 0 {
		s = "(" + strings.Join(ps, ", ") + ")"
	}
	d.splice(lang.Span{Start: in.TypeEnd, End: in.End}, s+";")
	// A literal wired to the pin is the same thing written another way.
	return d.reparse(func() error {
		for _, c := range d.t.DataConns {
			a, _, dotted := strings.Cut(c.Src, ".")
			if x, _ := d.inst(a); strings.EqualFold(c.Dst, in.Name+"."+pin) && (!dotted || x == nil) && !d.boundary(c.Src) {
				d.remove(c.Span)
				break
			}
		}
		return nil
	})
}

func (d *doc) boundary(s string) bool {
	for _, v := range d.t.In {
		if strings.EqualFold(v.Name, s) {
			return true
		}
	}
	return false
}

func (d *doc) connect(op Op) error {
	section, cs := d.conns(op.Event)
	src, dst := end(op.Src), end(op.Dst)
	for _, e := range []string{src, dst} {
		for _, n := range strings.SplitN(e, ".", 2) {
			if !identRE.MatchString(n) {
				return fmt.Errorf("%q is not a pin", e)
			}
		}
	}
	for _, c := range cs {
		if !strings.EqualFold(c.Dst, dst) {
			continue
		}
		if strings.EqualFold(c.Src, src) {
			return fmt.Errorf("%s is already connected to %s", src, dst)
		}
		if !op.Event { // a data input takes one source: this replaces it
			d.splice(c.Span, src+" TO "+dst+";")
			return nil
		}
	}
	d.add(section, src+" TO "+dst+";")
	return nil
}

func (d *doc) pin(op Op) error {
	var evs []lang.Event
	var vs []lang.Var
	event := strings.HasPrefix(op.Section, "EVENT_")
	switch op.Section {
	case "EVENT_INPUT":
		evs = d.t.EventIn
	case "EVENT_OUTPUT":
		evs = d.t.EventOut
	case "VAR_INPUT":
		vs = d.t.In
	case "VAR_OUTPUT":
		vs = d.t.Out
	case "VAR":
		if err := d.chart(); err != nil {
			return err
		}
		for _, v := range d.t.Internal {
			if !v.Const {
				vs = append(vs, v)
			}
		}
	default:
		return fmt.Errorf("no section %q", op.Section)
	}
	if d.t.Kind == lang.Application {
		return fmt.Errorf("an application has no pins")
	}
	if err := ident(op.Name); err != nil {
		return err
	}
	stmt := op.Name
	if event {
		for _, w := range op.With {
			if err := ident(w); err != nil {
				return err
			}
		}
		if len(op.With) > 0 {
			stmt += " WITH " + strings.Join(op.With, ", ")
		}
	} else {
		if op.Do != "delPin" && strings.TrimSpace(op.Type) == "" {
			return fmt.Errorf("%s needs a type", op.Name)
		}
		stmt += " : " + strings.TrimSpace(op.Type)
		if v := strings.TrimSpace(op.Value); v != "" {
			stmt += " := " + v
		}
	}
	stmt += ";"
	if op.Do == "addPin" {
		for _, l := range [][]lang.Event{d.t.EventIn, d.t.EventOut} {
			for _, e := range l {
				if strings.EqualFold(e.Name, op.Name) {
					return fmt.Errorf("%s is already declared", e.Name)
				}
			}
		}
		for _, l := range [][]lang.Var{d.t.In, d.t.Out, d.t.Internal} {
			for _, v := range l {
				if strings.EqualFold(v.Name, op.Name) {
					return fmt.Errorf("%s is already declared", v.Name)
				}
			}
		}
		d.add(op.Section, stmt)
		return nil
	}
	for _, e := range evs {
		if strings.EqualFold(e.Name, op.Name) {
			if op.Do == "setPin" {
				d.splice(e.Span, stmt)
				return nil
			}
			d.remove(e.Span)
			return d.reparse(func() error { return d.unpin(op, true) })
		}
	}
	for _, v := range vs {
		if !strings.EqualFold(v.Name, op.Name) {
			continue
		}
		var rest []string // declared with others: a, b : REAL
		for _, o := range vs {
			if o.Span == v.Span && o.Name != v.Name {
				rest = append(rest, o.Name)
			}
		}
		old := ""
		if len(rest) > 0 {
			old = strings.Join(rest, ", ") + " : " + v.Type
			if v.Init != "" {
				old += " := " + v.Init
			}
			old += ";"
		}
		switch {
		case op.Do == "setPin":
			d.splice(v.Span, strings.TrimSpace(old+" "+stmt))
			return nil
		case old != "":
			d.splice(v.Span, old)
		default:
			d.remove(v.Span)
		}
		return d.reparse(func() error { return d.unpin(op, false) })
	}
	return fmt.Errorf("%s has no %s", d.t.Name, op.Name)
}

// unpin drops what referred to a deleted pin: WITH lists and connections to
// the boundary. Algorithms that use it are left for the compiler to point at.
func (d *doc) unpin(op Op, event bool) error {
	type change struct {
		s    lang.Span
		text string
	}
	var cs []change
	if !event && op.Section != "VAR" {
		es := d.t.EventIn
		if op.Section == "VAR_OUTPUT" {
			es = d.t.EventOut
		}
		for _, e := range es {
			if !contains(e.With, op.Name) {
				continue
			}
			var keep []string
			for _, w := range e.With {
				if !strings.EqualFold(w, op.Name) {
					keep = append(keep, w)
				}
			}
			s := e.Name
			if len(keep) > 0 {
				s += " WITH " + strings.Join(keep, ", ")
			}
			cs = append(cs, change{e.Span, s + ";"})
		}
	}
	list := d.t.DataConns
	if event {
		list = d.t.EventConns
	}
	for _, c := range list {
		if strings.EqualFold(c.Src, op.Name) || strings.EqualFold(c.Dst, op.Name) {
			cs = append(cs, change{c.Span, ""})
		}
	}
	for len(cs) > 0 {
		m := 0
		for i := range cs {
			if cs[i].s.Start > cs[m].s.Start {
				m = i
			}
		}
		if cs[m].text == "" {
			d.remove(cs[m].s)
		} else {
			d.splice(cs[m].s, cs[m].text)
		}
		cs = append(cs[:m], cs[m+1:]...)
	}
	return nil
}

func (d *doc) newType(op Op, all []*lang.Type) error {
	if err := ident(op.Name); err != nil {
		return err
	}
	if d.types[compile.Key(op.Name)] != nil {
		return fmt.Errorf("%s is already declared", op.Name)
	}
	for _, t := range all {
		if strings.EqualFold(t.Name, op.Name) {
			return fmt.Errorf("%s is already declared", t.Name)
		}
	}
	head := "\nFUNCTION_BLOCK " + op.Name + "\nEVENT_INPUT\n  REQ;\nEND_EVENT\nEVENT_OUTPUT\n  CNF;\nEND_EVENT\n"
	var body string
	switch op.Type {
	case "basic":
		body = "EC_STATES\n  IDLE;\n  RUN : Do -> CNF;\nEND_STATES\nEC_TRANSITIONS\n  IDLE TO RUN := REQ;\n  RUN TO IDLE := 1;\nEND_TRANSITIONS\nALGORITHM Do IN ST:\n  ;\nEND_ALGORITHM\n"
	case "composite":
		body = "FBS\nEND_FBS\nEVENT_CONNECTIONS\nEND_CONNECTIONS\nDATA_CONNECTIONS\nEND_CONNECTIONS\n"
	default:
		return fmt.Errorf("a new type is basic or composite")
	}
	d.text = strings.TrimRight(d.text, "\n") + "\n" + head + body + "END_FUNCTION_BLOCK\n"
	return nil
}

// layout merges positions into the @layout comment, dropping old or moving
// it to to, and forgetting blocks that no longer exist.
func (d *doc) layout(m map[string][2]int, old, to string) error {
	at := map[string][2]int{}
	for k, v := range d.t.Layout {
		at[k] = v
	}
	if p, ok := at[compile.Key(old)]; ok && old != "" {
		delete(at, compile.Key(old))
		if to != "" {
			at[compile.Key(to)] = p
		}
	}
	for k, v := range m {
		at[compile.Key(k)] = v
	}
	var names []string
	if d.t.Kind == lang.Composite {
		names = append(names, Inputs, Outputs)
	}
	for _, x := range d.t.Instances {
		names = append(names, x.Name)
	}
	for _, x := range d.t.States {
		names = append(names, x.Name)
	}
	var sb strings.Builder
	for _, n := range names {
		if p, ok := at[compile.Key(n)]; ok {
			fmt.Fprintf(&sb, "    %s %d,%d\n", n, p[0], p[1])
		}
	}
	text := "(* @layout\n" + sb.String() + "  *)"
	switch {
	case sb.Len() == 0 && d.t.LayoutAt.End == 0:
	case sb.Len() == 0:
		d.remove(d.t.LayoutAt)
	case d.t.LayoutAt.End > 0:
		d.splice(d.t.LayoutAt, text)
	default:
		a := lineStart(d.text, d.t.EndKw)
		if strings.TrimSpace(d.text[a:d.t.EndKw]) == "" {
			d.text = d.text[:a] + "  " + text + "\n" + d.text[a:]
		} else {
			d.text = d.text[:d.t.EndKw] + text + "\n" + d.text[d.t.EndKw:]
		}
	}
	return nil
}
