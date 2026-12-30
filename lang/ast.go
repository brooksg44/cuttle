// Package lang parses the IEC 61499-1 textual syntax: basic, composite and
// service function block types, and applications. Algorithm and guard bodies
// are captured verbatim; package compile hands them to the ST compiler.
package lang

import "fmt"

// Pos is a 1-based source position.
type Pos struct {
	File      string
	Line, Col int
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

// Error is a diagnostic anchored in a source file.
type Error struct {
	Pos  Pos
	Msg  string
	Warn bool
}

func (e *Error) Error() string {
	if e.Warn {
		return e.Pos.String() + ": warning: " + e.Msg
	}
	return e.Pos.String() + ": " + e.Msg
}

// Kind distinguishes the function block type flavours.
type Kind int

const (
	Basic Kind = iota
	Composite
	Service
	Application
)

func (k Kind) String() string {
	return [...]string{"basic", "composite", "service", "application"}[k]
}

type Event struct {
	Pos  Pos
	Name string
	With []string
}

type Var struct {
	Pos  Pos
	Name string
	Type string // source text of the type
	Init string // source text of the initial value, or ""
}

type Action struct {
	Pos       Pos
	Algorithm string // "" when the action only emits
	Output    string // "" when the action only runs an algorithm
}

type State struct {
	Pos     Pos
	Name    string
	Actions []Action
}

type Transition struct {
	Pos      Pos
	From, To string
	Event    string // "" for a transition with no event
	Guard    string // ST expression, "" for none
	GuardPos Pos
}

type Algorithm struct {
	Pos   Pos
	Name  string
	Body  string // ST statements, verbatim
	Body0 Pos    // position of the body's first byte
}

type Param struct {
	Pos   Pos
	Name  string
	Value string
}

type Instance struct {
	Pos    Pos
	Name   string
	Type   string
	Params []Param
}

// Connection joins two endpoints: "inst.PIN", or "PIN" for the boundary of
// the enclosing composite. Src may be a literal in a data connection.
type Connection struct {
	Pos      Pos
	Src, Dst string
}

// Type is one FUNCTION_BLOCK or APPLICATION declaration.
type Type struct {
	Pos     Pos
	Name    string
	Kind    Kind
	Comment string

	EventIn, EventOut []Event
	In, Out, Internal []Var
	States            []State
	Transitions       []Transition
	Algorithms        []Algorithm
	Instances         []Instance
	EventConns        []Connection
	DataConns         []Connection
}
