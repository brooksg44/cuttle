// Package fbt converts between cuttle's textual types and the IEC 61499-2 XML
// form (.fbt) that 4diac and other tools exchange. Layout and version
// metadata don't survive a trip through text.
package fbt

import (
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"github.com/brooksg44/cuttle/lang"
)

type xWith struct {
	Var string `xml:"Var,attr"`
}
type xEvent struct {
	Name    string  `xml:"Name,attr"`
	Type    string  `xml:"Type,attr"`
	Comment string  `xml:"Comment,attr"`
	With    []xWith `xml:"With"`
}
type xVar struct {
	Name    string `xml:"Name,attr"`
	Type    string `xml:"Type,attr"`
	Array   string `xml:"ArraySize,attr,omitempty"`
	Init    string `xml:"InitialValue,attr,omitempty"`
	Comment string `xml:"Comment,attr"`
}
type xAction struct {
	Algorithm string `xml:"Algorithm,attr,omitempty"`
	Output    string `xml:"Output,attr,omitempty"`
}
type xState struct {
	Name    string    `xml:"Name,attr"`
	Comment string    `xml:"Comment,attr"`
	X       string    `xml:"x,attr"`
	Y       string    `xml:"y,attr"`
	Actions []xAction `xml:"ECAction"`
}
type xTrans struct {
	Source      string `xml:"Source,attr"`
	Destination string `xml:"Destination,attr"`
	Condition   string `xml:"Condition,attr"`
	Comment     string `xml:"Comment,attr"`
	X           string `xml:"x,attr"`
	Y           string `xml:"y,attr"`
}
type xST struct {
	Text string `xml:"Text,attr,omitempty"`
	Body string `xml:",chardata"`
}
type xAlg struct {
	Name    string    `xml:"Name,attr"`
	Comment string    `xml:"Comment,attr"`
	ST      *xST      `xml:"ST"`
	Other   *struct{} `xml:"Other"`
}
type xECC struct {
	States []xState `xml:"ECState"`
	Trans  []xTrans `xml:"ECTransition"`
}
type xVars struct {
	Vars []xVar `xml:"VarDeclaration"`
}
type xBasic struct {
	Internal *xVars `xml:"InternalVars"`
	ECC      xECC   `xml:"ECC"`
	Algs     []xAlg `xml:"Algorithm"`
}
type xParam struct {
	Name  string `xml:"Name,attr"`
	Value string `xml:"Value,attr"`
}
type xFB struct {
	Name    string   `xml:"Name,attr"`
	Type    string   `xml:"Type,attr"`
	Comment string   `xml:"Comment,attr"`
	X       string   `xml:"x,attr"`
	Y       string   `xml:"y,attr"`
	Params  []xParam `xml:"Parameter"`
}
type xConn struct {
	Source      string `xml:"Source,attr"`
	Destination string `xml:"Destination,attr"`
	Comment     string `xml:"Comment,attr"`
}
type xConns struct {
	C []xConn `xml:"Connection"`
}
type xNet struct {
	FBs   []xFB   `xml:"FB"`
	Event *xConns `xml:"EventConnections"`
	Data  *xConns `xml:"DataConnections"`
	Adapt *xConns `xml:"AdapterConnections"`
}
type xIface struct {
	EI *struct {
		E []xEvent `xml:"Event"`
	} `xml:"EventInputs"`
	EO *struct {
		E []xEvent `xml:"Event"`
	} `xml:"EventOutputs"`
	In      *xVars    `xml:"InputVars"`
	Out     *xVars    `xml:"OutputVars"`
	InOut   *xVars    `xml:"InOutVars"`
	Sockets *struct{} `xml:"Sockets"`
	Plugs   *struct{} `xml:"Plugs"`
}
type xType struct {
	XMLName xml.Name `xml:"FBType"`
	Name    string   `xml:"Name,attr"`
	Comment string   `xml:"Comment,attr"`
	Ident   struct {
		Standard string `xml:"Standard,attr"`
	} `xml:"Identification"`
	Version struct {
		Organization string `xml:"Organization,attr"`
		Version      string `xml:"Version,attr"`
		Author       string `xml:"Author,attr"`
		Date         string `xml:"Date,attr"`
	} `xml:"VersionInfo"`
	Iface   xIface    `xml:"InterfaceList"`
	Basic   *xBasic   `xml:"BasicFB"`
	Net     *xNet     `xml:"FBNetwork"`
	Simple  *struct{} `xml:"SimpleFB"`
	Service *struct{} `xml:"Service"`
}

// Export writes t as .fbt XML. date is YYYY-MM-DD.
func Export(w io.Writer, t *lang.Type, date string) error {
	if t.Kind == lang.Service || t.Kind == lang.Application {
		return fmt.Errorf("%s is a %s type; only basic and composite types export", t.Name, t.Kind)
	}
	x := xType{Name: t.Name, Comment: t.Comment}
	x.Ident.Standard = "61499-2"
	x.Version.Organization, x.Version.Version, x.Version.Author, x.Version.Date = "cuttle", "1.0", "cuttle", date
	events := func(es []lang.Event) *struct {
		E []xEvent `xml:"Event"`
	} {
		if len(es) == 0 {
			return nil
		}
		out := &struct {
			E []xEvent `xml:"Event"`
		}{}
		for _, e := range es {
			y := xEvent{Name: e.Name, Type: "Event"}
			for _, v := range e.With {
				y.With = append(y.With, xWith{v})
			}
			out.E = append(out.E, y)
		}
		return out
	}
	var err error
	vars := func(vs []lang.Var) *xVars {
		if len(vs) == 0 {
			return nil
		}
		out := &xVars{}
		for _, v := range vs {
			y := xVar{Name: v.Name, Type: v.Type, Init: v.Init}
			if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(v.Type)), "ARRAY") {
				i, j := strings.Index(v.Type, "["), strings.LastIndex(v.Type, "]")
				rest := ""
				if j > i && i > 0 {
					rest = strings.TrimSpace(v.Type[j+1:])
				}
				if len(rest) < 3 || !strings.EqualFold(rest[:2], "OF") {
					err = fmt.Errorf("%s: cannot export array type %s", v.Name, v.Type)
					continue
				}
				y.Array, y.Type = strings.TrimSpace(v.Type[i+1:j]), strings.TrimSpace(rest[2:])
			}
			out.Vars = append(out.Vars, y)
		}
		return out
	}
	x.Iface.EI, x.Iface.EO = events(t.EventIn), events(t.EventOut)
	x.Iface.In, x.Iface.Out = vars(t.In), vars(t.Out)
	if t.Kind == lang.Basic {
		b := &xBasic{Internal: vars(t.Internal)}
		for i, s := range t.States {
			y := xState{Name: s.Name, X: fmt.Sprint(400 + i%3*900), Y: fmt.Sprint(300 + i/3*700)}
			for _, a := range s.Actions {
				y.Actions = append(y.Actions, xAction{a.Algorithm, a.Output})
			}
			b.ECC.States = append(b.ECC.States, y)
		}
		for i, tr := range t.Transitions {
			c := tr.Event
			if tr.Guard != "" {
				c += "[" + tr.Guard + "]"
			}
			if c == "" {
				c = "1"
			}
			b.ECC.Trans = append(b.ECC.Trans, xTrans{Source: tr.From, Destination: tr.To, Condition: c, X: fmt.Sprint(800 + i%3*900), Y: fmt.Sprint(600 + i/3*500)})
		}
		for _, a := range t.Algorithms {
			b.Algs = append(b.Algs, xAlg{Name: a.Name, ST: &xST{Text: strings.TrimSpace(a.Body)}})
		}
		x.Basic = b
	} else {
		n := &xNet{}
		for i, in := range t.Instances {
			y := xFB{Name: in.Name, Type: in.Type, X: fmt.Sprint(600 + i%4*1400), Y: fmt.Sprint(300 + i/4*1000)}
			for _, p := range in.Params {
				y.Params = append(y.Params, xParam{p.Name, p.Value})
			}
			n.FBs = append(n.FBs, y)
		}
		conns := func(cs []lang.Connection) *xConns {
			if len(cs) == 0 {
				return nil
			}
			out := &xConns{}
			for _, c := range cs {
				out.C = append(out.C, xConn{Source: c.Src, Destination: c.Dst})
			}
			return out
		}
		n.Event, n.Data = conns(t.EventConns), conns(t.DataConns)
		x.Net = n
	}
	if err != nil {
		return err
	}
	io.WriteString(w, "<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE FBType SYSTEM \"http://www.holobloc.com/xml/LibraryElement.dtd\">\n")
	e := xml.NewEncoder(w)
	e.Indent("", "  ")
	if err := e.Encode(x); err != nil {
		return err
	}
	_, err = io.WriteString(w, "\n")
	return err
}

// Import converts .fbt XML to source text. What cuttle can't represent is an
// error rather than being dropped.
func Import(r io.Reader) (name, src string, err error) {
	var x xType
	if err := xml.NewDecoder(r).Decode(&x); err != nil {
		return "", "", err
	}
	switch {
	case x.Iface.Sockets != nil || x.Iface.Plugs != nil || x.Net != nil && x.Net.Adapt != nil:
		return "", "", fmt.Errorf("%s uses adapters, which are not supported yet", x.Name)
	case x.Iface.InOut != nil:
		return "", "", fmt.Errorf("%s uses in-out variables, which are not supported", x.Name)
	case x.Simple != nil:
		return "", "", fmt.Errorf("%s is a simple function block, which is not supported yet", x.Name)
	case x.Basic == nil && x.Net == nil:
		return "", "", fmt.Errorf("%s is a service interface type: its behaviour is not in the file", x.Name)
	}
	var b strings.Builder
	p := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	if x.Comment != "" {
		p("(* %s *)", strings.ReplaceAll(x.Comment, "*)", "* )"))
	}
	p("FUNCTION_BLOCK %s", x.Name)
	events := func(kw string, g *struct {
		E []xEvent `xml:"Event"`
	}) {
		if g == nil || len(g.E) == 0 {
			return
		}
		p("%s", kw)
		for _, e := range g.E {
			var w []string
			for _, v := range e.With {
				w = append(w, v.Var)
			}
			if w != nil {
				p("  %s WITH %s;", e.Name, strings.Join(w, ", "))
			} else {
				p("  %s;", e.Name)
			}
		}
		p("END_EVENT")
	}
	vars := func(kw string, g *xVars) {
		if g == nil || len(g.Vars) == 0 {
			return
		}
		p("%s", kw)
		for _, v := range g.Vars {
			ty := v.Type
			if v.Array != "" {
				dim := v.Array
				if n := 0; !strings.Contains(dim, "..") {
					if _, e := fmt.Sscan(dim, &n); e != nil || n < 1 {
						err = fmt.Errorf("%s: array size %q", v.Name, dim)
						return
					}
					dim = fmt.Sprintf("0..%d", n-1)
				}
				ty = "ARRAY[" + dim + "] OF " + ty
			}
			if v.Init != "" {
				ty += " := " + v.Init
			}
			p("  %s : %s;", v.Name, ty)
		}
		p("END_VAR")
	}
	events("EVENT_INPUT", x.Iface.EI)
	events("EVENT_OUTPUT", x.Iface.EO)
	vars("VAR_INPUT", x.Iface.In)
	vars("VAR_OUTPUT", x.Iface.Out)
	if x.Basic != nil {
		vars("VAR", x.Basic.Internal)
		p("EC_STATES")
		for _, s := range x.Basic.ECC.States {
			var as []string
			for _, a := range s.Actions {
				t := a.Algorithm
				if a.Output != "" {
					t = strings.TrimSpace(t + " -> " + a.Output)
				}
				if t != "" {
					as = append(as, t)
				}
			}
			if as != nil {
				p("  %s : %s;", s.Name, strings.Join(as, ", "))
			} else {
				p("  %s;", s.Name)
			}
		}
		p("END_STATES\nEC_TRANSITIONS")
		evs := map[string]bool{}
		if x.Iface.EI != nil {
			for _, e := range x.Iface.EI.E {
				evs[strings.ToLower(e.Name)] = true
			}
		}
		for _, t := range x.Basic.ECC.Trans {
			p("  %s TO %s := %s;", t.Source, t.Destination, condition(t.Condition, evs))
		}
		p("END_TRANSITIONS")
		for _, a := range x.Basic.Algs {
			if a.ST == nil {
				return "", "", fmt.Errorf("algorithm %s is not Structured Text", a.Name)
			}
			body := strings.TrimSpace(a.ST.Text + a.ST.Body)
			if strings.HasPrefix(strings.ToUpper(body), "ALGORITHM") { // 4diac's newer form keeps the frame
				if i := strings.IndexByte(body, '\n'); i > 0 {
					body = body[i+1:]
				}
				if i := strings.LastIndex(strings.ToUpper(body), "END_ALGORITHM"); i >= 0 {
					body = body[:i]
				}
				body = strings.TrimRight(body, " \t\r\n")
			}
			p("ALGORITHM %s IN ST:\n%s\nEND_ALGORITHM", a.Name, body)
		}
	} else {
		p("FBS")
		for _, f := range x.Net.FBs {
			var ps []string
			for _, q := range f.Params {
				if q.Value != "" {
					ps = append(ps, q.Name+" := "+q.Value)
				}
			}
			ty := f.Type[strings.LastIndex(f.Type, ":")+1:] // 4diac may qualify it
			if ps != nil {
				p("  %s : %s(%s);", f.Name, ty, strings.Join(ps, ", "))
			} else {
				p("  %s : %s;", f.Name, ty)
			}
		}
		p("END_FBS")
		for _, g := range []struct {
			kw string
			c  *xConns
		}{{"EVENT_CONNECTIONS", x.Net.Event}, {"DATA_CONNECTIONS", x.Net.Data}} {
			if g.c == nil || len(g.c.C) == 0 {
				continue
			}
			p("%s", g.kw)
			for _, c := range g.c.C {
				p("  %s TO %s;", c.Source, c.Destination)
			}
			p("END_CONNECTIONS")
		}
	}
	p("END_FUNCTION_BLOCK")
	if err != nil {
		return "", "", err
	}
	if _, err := lang.Parse(x.Name+".fbt", b.String()); err != nil {
		return "", "", fmt.Errorf("the converted text does not parse: %w", err)
	}
	return x.Name, b.String(), nil
}

// condition normalises a transition condition: "EV[guard]", "[guard]", "1",
// and the first edition's "EV & guard" and bare "guard".
func condition(c string, evs map[string]bool) string {
	c = strings.TrimSpace(c)
	if c == "" || c == "1" || strings.EqualFold(c, "TRUE") {
		return "1"
	}
	if strings.HasPrefix(c, "[") || evs[strings.ToLower(c)] {
		return c
	}
	i := 0
	for i < len(c) && (c[i] == '_' || c[i] >= '0' && c[i] <= '9' || c[i] >= 'A' && c[i] <= 'Z' || c[i] >= 'a' && c[i] <= 'z') {
		i++
	}
	if evs[strings.ToLower(c[:i])] {
		rest := strings.TrimSpace(c[i:])
		if strings.HasPrefix(rest, "[") {
			return c
		}
		if strings.HasPrefix(rest, "&") {
			return c[:i] + " [" + strings.TrimSpace(rest[1:]) + "]"
		}
		if len(rest) > 4 && strings.EqualFold(rest[:4], "AND ") {
			return c[:i] + " [" + strings.TrimSpace(rest[4:]) + "]"
		}
	}
	return "[" + c + "]"
}
