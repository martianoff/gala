package parser

import (
	"errors"
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLambdaAssignmentIsCoded pins GALA-E0155: an assignment or increment as
// an expression lambda's body is one diagnostic, spanning the assignment,
// whose hint is the lambda with a block body.
func TestLambdaAssignmentIsCoded(t *testing.T) {
	cases := []struct {
		name string
		stmt string // the statement in main's body
		at   string // the text the diagnostic spans
		msg  string
		hint string
	}{
		{"argument", "ListOf(1, 2).ForEach((x) => total += x)", "total += x", "an assignment", "`(x) => { total += x }`"},
		{"increment", "run((x) => n++)", "n++", "an increment", "`(x) => { n++ }`"},
		{"decrement", "run(() => n--)", "n--", "a decrement", "`() => { n-- }`"},
		{"plain assignment", "run(() => done = true)", "done = true", "an assignment", "`() => { done = true }`"},
		{"after a call on the line", "Some(1).OnSome((x) => hits += x)", "hits += x", "an assignment", "`(x) => { hits += x }`"},
		{"typed parameter and result", "run((x int) int => n -= x)", "n -= x", "an assignment", "`(x int) => { n -= x }`"},
		{"generic result type", "run((x int) Option[int] => n = x)", "n = x", "an assignment", "`(x int) => { n = x }`"},
		{"function result type", "run((x int) func() int => f = g)", "f = g", "an assignment", "`(x int) => { f = g }`"},
		{"field", "run((x) => p.x *= x)", "p.x *= x", "an assignment", "`(x) => { p.x *= x }`"},
		{"element", "run((x) => m[x + 1] /= x)", "m[x + 1] /= x", "an assignment", "`(x) => { m[x + 1] /= x }`"},
		{"pointer target", "run((x) => *p = x)", "*p = x", "an assignment", "`(x) => { *p = x }`"},
		{"value with a call", "run((x) => n += f(x, 1) + g(x), 2)", "n += f(x, 1) + g(x)", "an assignment", "`(x) => { n += f(x, 1) + g(x) }`"},
		{"named argument", "run(cb = (x) => n += x, k = 2)", "n += x", "an assignment", "`(x) => { n += x }`"},
		{"nested lambda", "run((x) => (y) => n += y)", "n += y", "an assignment", "`(y) => { n += y }`"},
		{"val initializer", "val f = (x int) => n += x", "n += x", "an assignment", "`(x int) => { n += x }`"},
		{"val initializer over lines", "val f = (x int) => n += x +\n        1\n    f(1)", "n += x +\n        1", "an assignment", "`(x int) => { n += x + 1 }`"},
		{"lambda in a match arm", "val f = n match {\n        case 1 => (x int) => n += x\n        case _ => g\n    }", "n += x", "an assignment", "`(x int) => { n += x }`"},
		{"if-expression value over lines", "val f = (x int) => n = if (x > 0)\n        1\n    else 2\n    f(1)", "n = if (x > 0)\n        1\n    else 2", "an assignment", "`(x int) => { n = if (x > 0) 1 else 2 }`"},
		{"before a pointer statement", "val f = (x int) => n += x\n    *p = 5", "n += x", "an assignment", "`(x int) => { n += x }`"},
		// These parse, as an assignment to a lambda.
		{"statement", "(x int) => n += x", "n += x", "an assignment", "`(x int) => { n += x }`"},
		{"increment statement", "() => n++", "n++", "an increment", "`() => { n++ }`"},
		{"pointer statement", "(x int) => *p = x", "*p = x", "an assignment", "`(x int) => { *p = x }`"},
		{"statement with a value over lines", "() => s = `a\nb`", "s = `a\nb`", "an assignment", "`() => { s = `a b` }`"},
		{"match value on the next line", "val f = (x int) => n = x\n        match { case 1 => 2 case _ => 3 }", "n = x\n        match { case 1 => 2 case _ => 3 }", "an assignment", "`(x int) => { n = x match { case 1 => 2 case _ => 3 } }`"},
		{"curried statement", "(x int) => (y int) => n += y", "n += y", "an assignment", "`(y int) => { n += y }`"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "package main\n\nfunc main() {\n    " + tc.stmt + "\n}\n"
			errs := NewAntlrGalaParser().ParseFile(src).Errors
			require.Len(t, errs, 1, "%v", errs)
			var se *galaerr.SemanticError
			require.True(t, errors.As(errs[0], &se), "%v", errs[0])
			assert.Equal(t, galaerr.CodeLambdaAssignment, se.Code)
			assert.Equal(t, tc.msg+" is a statement, not a lambda's result", se.Msg)
			assert.Contains(t, se.Hint, tc.hint)

			off := strings.Index(src, tc.at)
			before := src[:off]
			assert.Equal(t, strings.Count(before, "\n")+1, se.Line)
			assert.Equal(t, off-strings.LastIndex(before, "\n")-1, se.Column)
			if strings.Contains(tc.at, "\n") {
				assert.False(t, se.HasSpan())
			} else {
				assert.Equal(t, se.Column+len(tc.at), se.EndColumn)
			}
		})
	}
}

// TestLambdaAssignmentEach reports every such lambda of a file, and an
// unrelated syntax error beside them.
func TestLambdaAssignmentEach(t *testing.T) {
	src := "package main\n\nfunc main() {\n    run((x) => n += x)\n    run((x) => n++, () => m = 1)\n    val y = )\n}\n"
	var codes []galaerr.ErrorCode
	raw := 0
	for _, err := range NewAntlrGalaParser().ParseFile(src).Errors {
		var se *galaerr.SemanticError
		if errors.As(err, &se) {
			codes = append(codes, se.Code)
			continue
		}
		raw++
		assert.Contains(t, err.Error(), "6:")
	}
	assert.Equal(t, []galaerr.ErrorCode{galaerr.CodeLambdaAssignment, galaerr.CodeLambdaAssignment, galaerr.CodeLambdaAssignment}, codes)
	assert.NotZero(t, raw, "the error of line 6 is kept")
}

// TestLambdaAssignmentNeighbours: what is written around such a lambda, or
// inside its assignment, keeps its own diagnostics.
func TestLambdaAssignmentNeighbours(t *testing.T) {
	const e0155 = galaerr.CodeLambdaAssignment
	for _, tc := range []struct {
		name, body string
		codes      []galaerr.ErrorCode
		raw        bool // whether raw syntax errors remain
	}{
		{"both branches of an if", "val f = if (up) (x int) => n += x else (x int) => n -= x", []galaerr.ErrorCode{e0155, e0155}, false},
		{"Go construct in the target", "run((x) => seen[x.(string)] = true)", []galaerr.ErrorCode{e0155, galaerr.CodeGoTypeAssertion}, false},
		{"Go construct in the value", "run((x) => n = x.(int))", []galaerr.ErrorCode{e0155, galaerr.CodeGoTypeAssertion}, false},
		{"unclosed call", "run((x) => n += x\n    val y = 1.(int)\n    foo()", []galaerr.ErrorCode{e0155}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var codes []galaerr.ErrorCode
			raw := false
			for _, err := range NewAntlrGalaParser().ParseFile("package main\n\nfunc main() {\n    " + tc.body + "\n}\n").Errors {
				var se *galaerr.SemanticError
				if !errors.As(err, &se) {
					raw = true
					continue
				}
				codes = append(codes, se.Code)
				if se.Code == e0155 {
					assert.NotContains(t, se.Hint, "else")
					assert.NotContains(t, se.Hint, "foo")
				}
			}
			assert.Equal(t, tc.codes, codes)
			assert.Equal(t, tc.raw, raw)
		})
	}
}

// TestLambdaAssignmentInDeclaration: a function declared with `=>` in place
// of its result type is no lambda, and neither is a Scala function type.
func TestLambdaAssignmentInDeclaration(t *testing.T) {
	for _, src := range []string{
		"package main\n\nfunc f(x int) => int = x\n",
		"package main\n\nfunc f[T any](x T) => n = x\n",
		"package main\n\nval f: (int) => int = g\n",
		"package main\n\nval f (int) => int = g\n",
		"package main\n\nval f: (int) => (int) => int = g\n",
		"package main\n\nval f (int) => (int) => int = g\n",
		"package main\n\nfunc f(n int) (int) => int = g\n",
	} {
		errs := NewAntlrGalaParser().ParseFile(src).Errors
		require.NotEmpty(t, errs, src)
		for _, err := range errs {
			assert.NotContains(t, err.Error(), string(galaerr.CodeLambdaAssignment), src)
		}
	}
}

// TestLambdaAssignmentLeavesOthers: code near the shape that is valid, or
// that fails for another reason, is not reported as GALA-E0155. Each source
// ends in an unrelated error, so the token scan runs over it.
func TestLambdaAssignmentLeavesOthers(t *testing.T) {
	for _, stmt := range []string{
		"n match { case (a, b) => n += a }",
		"n match { case Some(x) => n = x }",
		"n match { case x if (x > 1) => n++ }",
		"n match {\n        case Some(x) if x > 1 => n -= x\n        case _ => n--\n    }",
		"n match {\n        case Some(x) => n = x\n        case None() {}\n    }",
		"n match {\n        case Some(x) => n = x \"tag\"\n        case _ => n = 1\n    }",
		"run((x) => { n += x })",
		"run((x) => x, y = 2)",
		"val f = (x int) => x\n    n = 5",
		"val f = (x int) => x; n = 5",
		"val f = (x int) => g(x) n++",
		"run((x) => x == n)",
		"run(x => n += x)", // GALA-E0042
		"val f = if (up) x => n += x else g",
		"(x int) => a + b = x",
	} {
		src := "package main\n\nfunc main() {\n    " + stmt + "\n    val z = )\n}\n"
		errs := NewAntlrGalaParser().ParseFile(src).Errors
		require.NotEmpty(t, errs, stmt)
		for _, err := range errs {
			assert.NotContains(t, err.Error(), string(galaerr.CodeLambdaAssignment), stmt)
		}
	}
}
