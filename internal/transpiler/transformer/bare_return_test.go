package transformer_test

import (
	"errors"
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBareReturnNeedsValue pins GALA-E0157: a `return` with no value that
// leaves a function or lambda with a result, reported at the `return`. Such
// code used to pass GALA and fail in Go with "not enough return values", or,
// beside a `use`, return the zero value.
func TestBareReturnNeedsValue(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const apply = "func apply(g func(int) int) int = g(1)\n\n"
	const closer = "struct R()\n\nfunc (r R) Close() error = nil\n\n"
	for _, tc := range []struct {
		name, input, result string
	}{
		{"if statement", "func f(n int) int {\n    if n > 0 { return }\n    0\n}", "int"},
		{"whole body", "func f() int {\n    return\n}", "int"},
		{"loop", "func f(n int) int {\n    for i := 0; i < n; i++ {\n        if i == 2 { return }\n    }\n    0\n}", "int"},
		{"method", "struct S(N int)\n\nfunc (s S) F() string {\n    if s.N > 0 { return }\n    \"a\"\n}", "string"},
		{"generic function", "func f[T any](x T, b bool) Option[T] {\n    if b { return }\n    Some(x)\n}", "Option[T]"},
		{"braced arm", "func f(n int) int {\n    n match {\n        case 1 => { return }\n        case _ => Println(n)\n    }\n    0\n}", "int"},
		{"unbraced arm", "func f(n int) int {\n    n match {\n        case 1 => return\n        case _ => Println(n)\n    }\n    0\n}", "int"},
		{"default arm", "func f(n int) int {\n    n match {\n        case 1 => Println(n)\n        case _ => return\n    }\n    0\n}", "int"},
		{"if-expression branch", "func f(n int) int {\n    val x = if (n > 0) { return } else { 1 }\n    x\n}", "int"},
		{"annotated lambda", "func f(n int) {\n    val g = (x int) int => {\n        if x > 0 { return }\n        1\n    }\n    Println(g(n))\n}", "int"},
		{"lambda argument", apply + "func f() int = apply((x) => {\n    if x > 0 { return }\n    1\n})", "int"},
		{"arm in a lambda", apply + "func f() int = apply((x) => {\n    x match {\n        case 1 => return\n        case _ => Println(x)\n    }\n    1\n})", "int"},
		{"after a use", closer + "func f(n int) int {\n    use r = R()\n    if n > 0 { return }\n    1\n}", "int"},
		{"beside a use and a return with a value", closer + "func f(n int) int {\n    n match {\n        case 0 => {\n            use r = R()\n            return\n        }\n        case 1 => { return 5 }\n        case _ => Println(n)\n    }\n    0\n}", "int"},
		{"use arm with bare returns alone", closer + "func f(n int) int {\n    n match {\n        case 0 => {\n            use r = R()\n            return\n        }\n        case _ => Println(n)\n    }\n    0\n}", "int"},
		{"branch at a lambda's end", "func f(n int) {\n    val g = (x int) int => {\n        if x > 0 { return } else { 1 }\n    }\n    Println(g(n))\n}", "int"},
		{"else at a lambda's end", "func h(x int) int = x\n\nfunc f(n int) {\n    val g = (x int) int => {\n        if x > 0 { h(x) } else { return }\n    }\n    Println(g(n))\n}", "int"},
		{"branch at an arm's end", "func f(o Option[int]) int {\n    val x = o match {\n        case Some(v) => { if v > 5 { return } else { 1 } }\n        case None() => { return 2 }\n    }\n    x\n}", "int"},
		{"value and error results", "func f(b bool) (int, error) {\n    if b { return }\n    Success(1)\n}", "Try[int]"},
		{"two results", "func f(b bool) (int, string) {\n    if b { return }\n    (1, \"a\")\n}", "Tuple[int, string]"},
		{"after a bind", "func f(o Option[int], b bool) Option[int] {\n    bind x = o\n    if b { return }\n    Some(x)\n}", "Option[int]"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := "package main\n\n" + tc.input + "\n"
			_, err := trans.Transpile(src, "")
			require.Error(t, err)
			var se *galaerr.SemanticError
			require.True(t, errors.As(err, &se), "want a SemanticError, got %v", err)
			assert.Equal(t, galaerr.CodeBareReturn, se.Code)
			assert.Contains(t, se.Msg, "that returns "+tc.result)
			before := src[:strings.Index(src, "return")]
			assert.Equal(t, strings.Count(before, "\n")+1, se.Line, "line")
			assert.Equal(t, len(before)-strings.LastIndex(before, "\n")-1, se.Column, "column")
		})
	}
}

// TestValuedReturnBesideUse: in a function with no result, a bare `return`
// beside a `use` is right and the `return` with a value is what is wrong, so
// GALA-E0157 does not blame the bare one. Go still rejects the program, so it
// is transpiled without the oracle.
func TestValuedReturnBesideUse(t *testing.T) {
	trans := newAliasExpectedTranspiler().GalaToGoTranspiler
	_, err := trans.Transpile("package main\n\nstruct R()\n\nfunc (r R) Close() error = nil\n\nfunc f(n int) {\n    n match {\n        case 0 => {\n            use r = R()\n            return\n        }\n        case 1 => { return 5 }\n        case _ => Println(n)\n    }\n}\n", "")
	if err != nil {
		assert.NotContains(t, err.Error(), string(galaerr.CodeBareReturn))
	}
}

// TestBareReturnWithoutResult: a bare `return` leaves a function or lambda
// with no result, inside a function that has one or not.
func TestBareReturnWithoutResult(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	for _, tc := range []struct{ name, input string }{
		{"function", "func f(n int) {\n    if n > 0 { return }\n    Println(n)\n}"},
		{"expression body", "func f(n int) = n match {\n    case 1 => return\n    case _ => Println(n)\n}"},
		{"match initializer", "func f(o Option[int]) {\n    val x = o match {\n        case Some(v) => v\n        case None() => return\n    }\n    Println(x)\n}"},
		{"lambda in a function with a result", "func f(n int) int {\n    val g = (x int) => {\n        if x > 0 { return }\n        Println(x)\n    }\n    g(n)\n    1\n}"},
		{"lambda argument with no result", "func run(g func(int)) { g(1) }\n\nfunc f() int {\n    run((x) => {\n        x match {\n            case 1 => return\n            case _ => Println(x)\n        }\n    })\n    1\n}"},
		{"after a use", "struct R()\n\nfunc (r R) Close() error = nil\n\nfunc f(n int) {\n    use r = R()\n    if n > 0 { return }\n    Println(n)\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.input+"\n", "")
			require.NoError(t, err)
		})
	}
}
