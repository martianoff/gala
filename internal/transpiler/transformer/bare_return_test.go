package transformer_test

import (
	"errors"
	"regexp"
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
			msg := requireReturnError(t, trans, tc.input, galaerr.CodeBareReturn, "return")
			assert.Contains(t, msg, "that returns "+tc.result)
		})
	}
}

// requireReturnError transpiles input after a package clause, requires the
// error code at the first place input has at, and gives its message.
func requireReturnError(t *testing.T, trans *checkedTranspiler, input string, code galaerr.ErrorCode, at string) string {
	t.Helper()
	src := "package main\n\n" + input + "\n"
	_, err := trans.Transpile(src, "")
	require.Error(t, err)
	var se *galaerr.SemanticError
	require.True(t, errors.As(err, &se), "want a SemanticError, got %v", err)
	assert.Equal(t, code, se.Code)
	before := src[:strings.Index(src, at)]
	assert.Equal(t, strings.Count(before, "\n")+1, se.Line, "line")
	assert.Equal(t, len(before)-strings.LastIndex(before, "\n")-1, se.Column, "column")
	return se.Msg
}

// TestReturnValueWithoutResult pins GALA-E0158: a `return` with a value that
// leaves a function or lambda with no result, reported at the `return`. Such
// code used to pass GALA and fail in Go with "too many return values".
func TestReturnValueWithoutResult(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const run = "func run(g func(int)) { g(1) }\n\n"
	const closer = "struct R()\n\nfunc (r R) Close() error = nil\n\n"
	for _, tc := range []struct{ name, input string }{
		{"if statement", "func f(n int) {\n    if n > 0 { return 5 }\n    Println(n)\n}"},
		{"whole body", "func f() {\n    return 5\n}"},
		{"nil", "func f(n int) {\n    if n > 0 { return nil }\n    Println(n)\n}"},
		{"call with a result", "func h() int = 1\n\nfunc f(n int) {\n    if n > 0 { return h() }\n    Println(n)\n}"},
		{"loop", "func f(n int) {\n    for i := 0; i < n; i++ {\n        if i == 2 { return i }\n    }\n}"},
		{"method", "struct S(N int)\n\nfunc (s S) F() {\n    if s.N > 0 { return s.N }\n    Println(s.N)\n}"},
		{"unbraced arm", "func f(n int) {\n    n match {\n        case 1 => return 10\n        case _ => Println(n)\n    }\n    Println(n)\n}"},
		{"braced arm at the end", "func f(n int) {\n    n match {\n        case 1 => { return 10 }\n        case _ => Println(n)\n    }\n}"},
		{"every arm", "func f(n int) {\n    n match {\n        case 1 => return 10\n        case _ => return 11\n    }\n}"},
		{"expression body", "func f(n int) = n match {\n    case 1 => return 10\n    case _ => Println(n)\n}"},
		{"match initializer", "func f(o Option[int]) {\n    val x = o match {\n        case Some(v) => v\n        case None() => return 1\n    }\n    Println(x)\n}"},
		{"if-expression branch", "func f(n int) {\n    val x = if (n > 0) { return 3 } else { 1 }\n    Println(x)\n}"},
		{"match returned", "func f(n int) {\n    return n match {\n        case 1 => 10\n        case _ => 11\n    }\n}"},
		{"lambda argument", run + "func f() {\n    run((x) => {\n        if x > 0 { return x }\n        Println(x)\n    })\n}"},
		{"lambda argument in a function with a result", run + "func f() int {\n    run((x) => {\n        if x > 0 { return x }\n        Println(x)\n    })\n    1\n}"},
		{"Go callback", "import \"sync\"\n\nfunc f() {\n    var once sync.Once\n    once.Do(() => {\n        if true { return 5 }\n        Println(1)\n    })\n}"},
		{"after a use", closer + "func f(n int) {\n    use r = R()\n    if n > 0 { return 5 }\n    Println(n)\n}"},
		{"arm of a lambda's last match", "func f() {\n    val g = (n int) => {\n        n match {\n            case 1 => {\n                if n > 0 { return 5 }\n                Println(n)\n            }\n            case _ => Println(n)\n        }\n    }\n    g(1)\n}"},
		{"untyped constructor", "func f(n int) {\n    if n > 0 { return None() }\n    Println(n)\n}"},
		{"untyped constructor in an expression-bodied lambda", run + "func f() {\n    run((x) => x match {\n        case 0 => { return None() }\n        case _ => Println(x)\n    })\n}"},
		{"nil beside a use", closer + "func f(n int) {\n    n match {\n        case 0 => {\n            use r = R()\n            return nil\n        }\n        case _ => Println(n)\n    }\n}"},
		{"beside a use and a bare return", closer + "func f(n int) {\n    n match {\n        case 0 => {\n            use r = R()\n            return\n        }\n        case 1 => { return 5 }\n        case _ => Println(n)\n    }\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// The `return` with a value: one with another token after it.
			at := returnWithValue.FindString(tc.input)
			require.NotEmpty(t, at)
			msg := requireReturnError(t, trans, tc.input, galaerr.CodeReturnValueNoResult, at)
			assert.Contains(t, msg, "that has no result")
		})
	}
}

var returnWithValue = regexp.MustCompile(`return [^ }\n]+`)

// TestReturnVoidCall: `return f()` where f has no result has no value to
// return, which the void-call check says.
func TestReturnVoidCall(t *testing.T) {
	_, err := newAliasExpectedTranspiler().Transpile("package main\n\nfunc h() { Println(1) }\n\nfunc f(n int) {\n    if n > 0 { return h() }\n    Println(n)\n}\n", "")
	require.ErrorContains(t, err, "`h()` produces no value")
}

// TestReturnValueAccepted: a `return` with a value in a lambda whose result
// it gives, or that a parameter declares, and a last `return nil` in a lambda
// with no result, which is dropped.
func TestReturnValueAccepted(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	for _, tc := range []struct{ name, input string }{
		{"result inferred from the returns", "func f(n int) {\n    val g = (x int) => {\n        if x > 0 { return 5 }\n        return 6\n    }\n    Println(g(n))\n}"},
		{"result inferred for a type parameter", "func f(o Option[int]) {\n    Println(o.Map((x) => {\n        if x > 1 { return \"big\" }\n        \"small\"\n    }))\n}"},
		{"result inferred from a return in a loop", "import . \"martianoff/gala/go_builtins\"\n\nfunc f() {\n    val find = (n int) => {\n        for i := 0; i < n; i++ {\n            if i * i > 10 { return i }\n        }\n        Panic(\"none\")\n    }\n    Println(find(9))\n}"},
		{"nil in an arm of a void lambda's last match", "func f() {\n    val g = (n int) => {\n        n match {\n            case 1 => {\n                if n > 0 { return nil }\n                Println(n)\n            }\n            case _ => Println(n)\n        }\n    }\n    g(1)\n}"},
		{"Try thunk", "func f(b bool) {\n    val t = Try(() => {\n        if b { return 1 }\n        2\n    })\n    Println(t)\n}"},
		{"Go callback with a result", "import (\n    \"sort\"\n    \"martianoff/gala/go_interop\"\n)\n\nfunc f() {\n    val xs = go_interop.SliceOf(3, 1, 2)\n    sort.Slice(xs, (i, j) => {\n        if i == j { return false }\n        return xs[i] < xs[j]\n    })\n    Println(xs)\n}"},
		{"Void result", "func f(b bool) Void {\n    if b { return Void() }\n    Void()\n}"},
		{"last return nil in a void lambda", "func run(g func(int)) { g(1) }\n\nfunc f() {\n    run((x) => {\n        Println(x)\n        return nil\n    })\n}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.input+"\n", "")
			require.NoError(t, err)
		})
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
