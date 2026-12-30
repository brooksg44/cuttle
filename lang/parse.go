package lang

import (
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type parser struct {
	file string
	src  string
	off  int
	line int
	col  int
}

type bail struct{ err *Error }

// Parse reads every declaration in one source file.
func Parse(file, src string) (types []*Type, err error) {
	defer func() {
		if r := recover(); r != nil {
			b, ok := r.(bail)
			if !ok {
				panic(r)
			}
			types, err = nil, b.err
		}
	}()
	p := &parser{file: file, src: src, line: 1, col: 1}
	for {
		comment := p.space()
		if p.eof() {
			return types, nil
		}
		pos, start := p.pos(), p.off
		switch kw := strings.ToUpper(p.ident("FUNCTION_BLOCK or APPLICATION")); kw {
		case "FUNCTION_BLOCK":
			types = append(types, p.block(pos, comment, false))
			types[len(types)-1].Span = Span{start, p.off}
		case "APPLICATION":
			types = append(types, p.block(pos, comment, true))
			types[len(types)-1].Span = Span{start, p.off}
		default:
			p.fail(pos, "expected FUNCTION_BLOCK or APPLICATION, found "+kw)
		}
	}
}

var (
	layoutRE = regexp.MustCompile(`\(\*\s*@layout\b[^*]*\*\)`)
	placeRE  = regexp.MustCompile(`(\w+)\s+(-?\d+),(-?\d+)`)
)

// layout reads an @layout comment out of the space the parser just crossed.
func (p *parser) layout(t *Type, from int) {
	m := layoutRE.FindStringIndex(p.src[from:p.off])
	if m == nil {
		return
	}
	t.LayoutAt, t.Layout = Span{from + m[0], from + m[1]}, map[string][2]int{}
	for _, g := range placeRE.FindAllStringSubmatch(p.src[t.LayoutAt.Start:t.LayoutAt.End], -1) {
		x, _ := strconv.Atoi(g[2])
		y, _ := strconv.Atoi(g[3])
		t.Layout[strings.ToLower(g[1])] = [2]int{x, y}
	}
}

func (p *parser) fail(pos Pos, msg string) { panic(bail{&Error{Pos: pos, Msg: msg}}) }
func (p *parser) pos() Pos                 { return Pos{p.file, p.line, p.col} }
func (p *parser) eof() bool                { return p.off >= len(p.src) }

func (p *parser) advance(n int) {
	for i := 0; i < n && p.off < len(p.src); i++ {
		if p.src[p.off] == '\n' {
			p.line++
			p.col = 1
		} else {
			p.col++
		}
		p.off++
	}
}

// trivia is the length of the comment or string literal at the cursor (0 for
// neither). what names it, for an unterminated-literal message.
func (p *parser) trivia() (n int, comment bool) {
	s := p.src[p.off:]
	switch {
	case strings.HasPrefix(s, "(*"):
		if i := strings.Index(s[2:], "*)"); i >= 0 {
			return i + 4, true
		}
		p.fail(p.pos(), "unterminated comment")
	case strings.HasPrefix(s, "//"):
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			return i, true
		}
		return len(s), true
	case s != "" && (s[0] == '\'' || s[0] == '"'):
		for i := 1; i < len(s) && s[i] != '\n'; i++ {
			if s[i] == '$' {
				i++
			} else if s[i] == s[0] {
				return i + 1, false
			}
		}
		p.fail(p.pos(), "unterminated string")
	}
	return 0, false
}

// space skips blanks and comments, returning the text of the last comment.
func (p *parser) space() string {
	last := ""
	for !p.eof() {
		if unicode.IsSpace(rune(p.src[p.off])) {
			p.advance(1)
			continue
		}
		n, comment := p.trivia()
		if !comment {
			break
		}
		c := p.src[p.off : p.off+n]
		c = strings.TrimPrefix(strings.TrimSuffix(strings.TrimPrefix(c, "(*"), "*)"), "//")
		last = strings.Join(strings.Fields(c), " ")
		p.advance(n)
	}
	return last
}

func identByte(c byte, first bool) bool {
	return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || !first && c >= '0' && c <= '9'
}

func (p *parser) peekIdent() string {
	p.space()
	i := p.off
	for i < len(p.src) && identByte(p.src[i], i == p.off) {
		i++
	}
	return p.src[p.off:i]
}

func (p *parser) ident(want string) string {
	id := p.peekIdent()
	if id == "" {
		p.fail(p.pos(), "expected "+want+", found "+p.found())
	}
	p.advance(len(id))
	return id
}

func (p *parser) found() string {
	if p.eof() {
		return "end of file"
	}
	return "'" + string(p.src[p.off]) + "'"
}

func (p *parser) accept(tok string) bool {
	p.space()
	if !strings.HasPrefix(p.src[p.off:], tok) {
		return false
	}
	p.advance(len(tok))
	return true
}

func (p *parser) expect(tok string) {
	if !p.accept(tok) {
		p.fail(p.pos(), "expected '"+tok+"', found "+p.found())
	}
}

func (p *parser) keyword(kw string) bool {
	if !strings.EqualFold(p.peekIdent(), kw) {
		return false
	}
	p.advance(len(kw))
	return true
}

func (p *parser) expectKeyword(kw string) {
	if !p.keyword(kw) {
		f := p.peekIdent()
		if f == "" {
			f = p.found()
		}
		p.fail(p.pos(), "expected "+kw+", found "+f)
	}
}

// raw captures text up to (not including) the first of stops at bracket
// depth zero.
func (p *parser) raw(stops ...string) string {
	p.space()
	start, from, depth := p.pos(), p.off, 0
	for !p.eof() {
		if n, _ := p.trivia(); n > 0 {
			p.advance(n)
			continue
		}
		if depth == 0 {
			for _, s := range stops {
				if strings.HasPrefix(p.src[p.off:], s) {
					return strings.TrimSpace(p.src[from:p.off])
				}
			}
		}
		switch p.src[p.off] {
		case '(', '[':
			depth++
		case ')', ']':
			depth--
		}
		p.advance(1)
	}
	p.fail(start, "expected '"+stops[0]+"' before end of file")
	return ""
}

func (p *parser) block(pos Pos, comment string, app bool) *Type {
	t := &Type{Pos: pos, Comment: comment, Name: p.ident("a type name")}
	t.NameEnd = p.off
	end := "END_FUNCTION_BLOCK"
	if app {
		t.Kind, end = Application, "END_APPLICATION"
	}
	hasBasic, hasNet, hasService := false, false, false
	for {
		from := p.off
		p.space()
		p.layout(t, from)
		at, start := p.pos(), p.off
		kw := strings.ToUpper(p.ident(end))
		if kw == end {
			t.EndKw = start
			break
		}
		if app && kw != "FBS" && kw != "EVENT_CONNECTIONS" && kw != "DATA_CONNECTIONS" {
			p.fail(at, kw+" is not allowed in an APPLICATION")
		}
		switch kw {
		case "EVENT_INPUT":
			t.EventIn = append(t.EventIn, p.events()...)
		case "EVENT_OUTPUT":
			t.EventOut = append(t.EventOut, p.events()...)
		case "VAR_INPUT":
			t.In = append(t.In, p.vars()...)
		case "VAR_OUTPUT":
			t.Out = append(t.Out, p.vars()...)
		case "VAR":
			hasBasic = true
			con := p.keyword("CONSTANT")
			vs := p.vars()
			for i := range vs {
				vs[i].Const = con
			}
			t.Internal = append(t.Internal, vs...)
			if con {
				kw = "VAR CONSTANT"
			}
		case "EC_STATES":
			hasBasic = true
			p.states(t)
		case "EC_TRANSITIONS":
			hasBasic = true
			p.transitions(t)
		case "ALGORITHM":
			hasBasic = true
			t.Algorithms = append(t.Algorithms, p.algorithm(at))
		case "FBS":
			hasNet = true
			p.instances(t)
		case "EVENT_CONNECTIONS":
			hasNet = true
			t.EventConns = append(t.EventConns, p.connections()...)
		case "DATA_CONNECTIONS":
			hasNet = true
			t.DataConns = append(t.DataConns, p.connections()...)
		case "SERVICE":
			hasService = true
			for !p.keyword("END_SERVICE") {
				p.space()
				if p.eof() {
					p.fail(at, "SERVICE without END_SERVICE")
				}
				p.advance(max(1, len(p.peekIdent())))
			}
		case "PLUGS", "SOCKETS", "ADAPTER_CONNECTIONS", "SUBAPPS":
			p.fail(at, kw+" is not supported yet")
		default:
			p.fail(at, "unexpected "+kw+" in "+t.Name)
		}
		close := p.off
		for close > 0 && identByte(p.src[close-1], false) {
			close--
		}
		t.Sections = append(t.Sections, Section{kw, start, close, p.off})
	}
	n := 0
	for _, b := range []bool{hasBasic, hasNet, hasService} {
		if b {
			n++
		}
	}
	if n > 1 {
		p.fail(pos, t.Name+" mixes basic (VAR, EC_*, ALGORITHM), composite (FBS, *_CONNECTIONS) and SERVICE sections; a type is one of them")
	}
	switch {
	case app:
	case hasNet:
		t.Kind = Composite
	case hasService:
		t.Kind = Service
	case len(t.States) == 0:
		p.fail(pos, t.Name+" has no body: add EC_STATES, FBS or SERVICE")
	}
	return t
}

func (p *parser) events() (out []Event) {
	for !p.keyword("END_EVENT") {
		p.space()
		start := p.off
		e := Event{Span: Span{Start: start}, Pos: p.pos(), Name: p.ident("an event name or END_EVENT")}
		if p.accept(":") { // optional ": EVENT"
			p.expectKeyword("EVENT")
		}
		if p.keyword("WITH") {
			for {
				e.With = append(e.With, p.ident("a variable name"))
				if !p.accept(",") {
					break
				}
			}
		}
		p.expect(";")
		e.End = p.off
		out = append(out, e)
	}
	return out
}

func (p *parser) vars() (out []Var) {
	for !p.keyword("END_VAR") {
		var group []Var
		p.space()
		start := p.off
		for {
			p.space()
			group = append(group, Var{Pos: p.pos(), Name: p.ident("a variable name or END_VAR")})
			if !p.accept(",") {
				break
			}
		}
		p.expect(":")
		typ, init := p.raw(":=", ";"), ""
		if p.accept(":=") {
			init = p.raw(";")
		}
		p.expect(";")
		if typ == "" {
			p.fail(group[0].Pos, "variable "+group[0].Name+" has no type")
		}
		for i := range group {
			group[i].Type, group[i].Init, group[i].Span = typ, init, Span{start, p.off}
		}
		out = append(out, group...)
	}
	return out
}

func (p *parser) states(t *Type) {
	for !p.keyword("END_STATES") {
		p.space()
		start := p.off
		s := State{Span: Span{Start: start}, Pos: p.pos(), Name: p.ident("a state name or END_STATES")}
		if p.accept(":") {
			for {
				p.space()
				a := Action{Pos: p.pos()}
				if !strings.HasPrefix(p.src[p.off:], "->") {
					a.Algorithm = p.ident("an algorithm name or '->'")
				}
				if p.accept("->") {
					a.Output = p.ident("an output event")
				}
				s.Actions = append(s.Actions, a)
				if !p.accept(",") {
					break
				}
			}
		}
		p.expect(";")
		s.End = p.off
		t.States = append(t.States, s)
	}
}

func (p *parser) transitions(t *Type) {
	for !p.keyword("END_TRANSITIONS") {
		p.space()
		start := p.off
		tr := Transition{Span: Span{Start: start}, Pos: p.pos(), From: p.ident("a state name or END_TRANSITIONS")}
		p.expectKeyword("TO")
		tr.To = p.ident("a state name")
		tr.ToOff = p.off - len(tr.To)
		p.expect(":=")
		if !p.accept("1") {
			tr.Event = p.peekIdent()
			p.advance(len(tr.Event))
			if p.accept("[") {
				p.space()
				tr.GuardPos = p.pos()
				tr.Guard = p.raw("]")
				p.expect("]")
				if tr.Guard == "" {
					p.fail(tr.GuardPos, "empty guard")
				}
			} else if tr.Event == "" {
				p.fail(p.pos(), "expected an event, [guard] or 1")
			}
		}
		p.expect(";")
		tr.End = p.off
		t.Transitions = append(t.Transitions, tr)
	}
}

func (p *parser) algorithm(at Pos) Algorithm {
	start := p.off - len("ALGORITHM")
	a := Algorithm{Span: Span{Start: start}, Pos: at, Name: p.ident("an algorithm name")}
	if p.keyword("IN") {
		p.space()
		lp := p.pos()
		if l := p.ident("ST"); !strings.EqualFold(l, "ST") {
			p.fail(lp, "algorithm language "+l+" is not supported; use ST")
		}
	}
	p.expect(":")
	a.Body0 = p.pos()
	from := p.off
	for !p.eof() {
		if n, _ := p.trivia(); n > 0 {
			p.advance(n)
			continue
		}
		if identByte(p.src[p.off], true) {
			id := p.peekIdent()
			if strings.EqualFold(id, "END_ALGORITHM") {
				a.Body = p.src[from:p.off]
				p.advance(len(id))
				a.End = p.off
				return a
			}
			p.advance(len(id))
			continue
		}
		p.advance(1)
	}
	p.fail(at, "ALGORITHM "+a.Name+" without END_ALGORITHM")
	return a
}

func (p *parser) instances(t *Type) {
	for !p.keyword("END_FBS") {
		p.space()
		start := p.off
		in := Instance{Span: Span{Start: start}, Pos: p.pos(), Name: p.ident("an instance name or END_FBS")}
		p.expect(":")
		in.Type = p.ident("a function block type")
		in.TypeEnd = p.off
		if p.accept("(") {
			for !p.accept(")") {
				p.space()
				start := p.off
				par := Param{Span: Span{Start: start}, Pos: p.pos(), Name: p.ident("a parameter name")}
				p.expect(":=")
				par.Value = p.raw(",", ")")
				par.End = p.off
				in.Params = append(in.Params, par)
				if !p.accept(",") {
					p.expect(")")
					break
				}
			}
		}
		p.expect(";")
		in.End = p.off
		t.Instances = append(t.Instances, in)
	}
}

func (p *parser) connections() (out []Connection) {
	for !p.keyword("END_CONNECTIONS") {
		p.space()
		start := p.off
		c := Connection{Span: Span{Start: start}, Pos: p.pos()}
		if identByte(p.src[min(p.off, len(p.src)-1)], true) {
			c.Src = p.endpoint()
			if p.accept("#") { // T#5s, Mode#Run
				i := p.off
				for !p.eof() && !unicode.IsSpace(rune(p.src[p.off])) {
					p.advance(1)
				}
				c.Src += "#" + p.src[i:p.off]
			}
		} else if n, com := p.trivia(); n > 0 && !com {
			c.Src = p.src[p.off : p.off+n]
			p.advance(n)
		} else {
			i := p.off
			for !p.eof() && !unicode.IsSpace(rune(p.src[p.off])) && p.src[p.off] != ';' {
				p.advance(1)
			}
			c.Src = p.src[i:p.off]
		}
		p.expectKeyword("TO")
		p.space()
		c.DstOff = p.off
		c.Dst = p.endpoint()
		p.expect(";")
		c.End = p.off
		out = append(out, c)
	}
	return out
}

func (p *parser) endpoint() string {
	s := p.ident("an endpoint")
	if p.accept(".") {
		s += "." + p.ident("a pin name")
	}
	return s
}
