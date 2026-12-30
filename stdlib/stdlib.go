// Package stdlib holds the function block types every project has in scope.
package stdlib

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/brooksg44/cuttle/compile"
	"github.com/joyautomation/nautilus/lang/ir"
)

//go:embed events.fb
var events string

// PointTypes are the types READ_x and WRITE_x come in.
var PointTypes = []string{"BOOL", "INT", "DINT", "UINT", "UDINT", "REAL", "LREAL", "TIME", "STRING"}

// StructFile is where StructBlocks' output claims to be.
const StructFile = "stdlib/structs.fb"

// StructBlocks declares READ_x and WRITE_x for a project's own STRUCTs. One
// block then carries a whole group of points: field F is point PREFIX+F.
func StructBlocks(ts []*ir.Type) compile.Source {
	var sb strings.Builder
	for _, t := range ts {
		ok := len(t.Struct.Fields) > 0
		for _, f := range t.Struct.Fields {
			found := false
			for _, p := range PointTypes {
				found = found || f.Type.String() == p
			}
			ok = ok && found
		}
		if !ok {
			continue
		}
		fmt.Fprintf(&sb, `
// Reads the points PREFIX+field of %[1]s: CNF answers REQ; IND reports changes, one event for all that change together
FUNCTION_BLOCK READ_%[1]s
EVENT_INPUT REQ; END_EVENT
EVENT_OUTPUT CNF WITH OUT; IND WITH OUT; END_EVENT
VAR_INPUT PREFIX : STRING; END_VAR
VAR_OUTPUT OUT : %[1]s; END_VAR
SERVICE END_SERVICE
END_FUNCTION_BLOCK

// Writes the points PREFIX+field of %[1]s on REQ
FUNCTION_BLOCK WRITE_%[1]s
EVENT_INPUT REQ WITH IN; END_EVENT
EVENT_OUTPUT CNF; END_EVENT
VAR_INPUT PREFIX : STRING; IN : %[1]s; END_VAR
SERVICE END_SERVICE
END_FUNCTION_BLOCK
`, t.Struct.Name)
	}
	return compile.Source{File: StructFile, Text: sb.String()}
}

// Sources returns the library as source files, compiled like a user's own.
func Sources() []compile.Source {
	var sb strings.Builder
	for _, t := range PointTypes {
		fmt.Fprintf(&sb, `
// Reads the %[1]s point POINT: CNF answers REQ, IND reports every change and the value at start
FUNCTION_BLOCK READ_%[1]s
EVENT_INPUT REQ; END_EVENT
EVENT_OUTPUT CNF WITH OUT; IND WITH OUT; END_EVENT
VAR_INPUT POINT : STRING; END_VAR
VAR_OUTPUT OUT : %[1]s; END_VAR
SERVICE END_SERVICE
END_FUNCTION_BLOCK

// Writes the %[1]s point POINT on REQ
FUNCTION_BLOCK WRITE_%[1]s
EVENT_INPUT REQ WITH IN; END_EVENT
EVENT_OUTPUT CNF; END_EVENT
VAR_INPUT POINT : STRING; IN : %[1]s; END_VAR
SERVICE END_SERVICE
END_FUNCTION_BLOCK
`, t)
	}
	return []compile.Source{{File: "stdlib/events.fb", Text: events}, {File: "stdlib/points.fb", Text: sb.String()}}
}
