package architecture

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"testing"
)

// units are the time package's units of a duration.
var units = []string{"Nanosecond", "Microsecond", "Millisecond", "Second", "Minute", "Hour"}

// No amount of time is written into code: a wait, a bound, a pace is
// configuration (config/tuning.json, config/timing.json). A unit stands in
// code only as a unit — what a duration is rounded or divided to, or a
// count read from elsewhere is multiplied by.
func TestNoAmountOfTimeIsWrittenInCode(t *testing.T) {
	t.Parallel()
	for _, file := range sources(t) {
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if sel, ok := n.(*ast.SelectorExpr); ok && isTimeUnit(sel) && !asUnit(sel, stack) {
				t.Errorf("%s writes an amount of time (time.%s): it is configuration", file, sel.Sel.Name)
			}
			stack = append(stack, n)
			return true
		})
	}
}

// isTimeUnit says whether sel is one of the time package's units.
func isTimeUnit(sel *ast.SelectorExpr) bool {
	x, ok := sel.X.(*ast.Ident)
	return ok && x.Name == "time" && slices.Contains(units, sel.Sel.Name)
}

// asUnit says whether a unit, under the nodes of stack, stands as a unit:
// the argument of Round or Truncate, or what a duration is divided by.
func asUnit(sel *ast.SelectorExpr, stack []ast.Node) bool {
	if len(stack) == 0 {
		return false
	}
	switch p := stack[len(stack)-1].(type) {
	case *ast.CallExpr:
		if f, ok := p.Fun.(*ast.SelectorExpr); ok && (f.Sel.Name == "Round" || f.Sel.Name == "Truncate") {
			return true
		}
	case *ast.BinaryExpr:
		// Divided by, or multiplying a count read from elsewhere — no
		// number written beside it — it converts; never an amount.
		other := p.X
		if p.X == ast.Expr(sel) {
			other = p.Y
		}
		return p.Op == token.QUO && p.Y == ast.Expr(sel) || p.Op == token.MUL && !holdsNumber(other)
	}
	return false
}

// holdsNumber says whether a number is written anywhere in e.
func holdsNumber(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if l, ok := n.(*ast.BasicLit); ok && (l.Kind == token.INT || l.Kind == token.FLOAT) {
			found = true
		}
		return !found
	})
	return found
}
