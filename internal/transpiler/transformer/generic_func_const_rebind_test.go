package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGenericFuncConstRebind covers GALA-E0091 for an untyped constant passed
// to a generic function whose type parameter a later argument binds to a type
// that cannot hold it (#1784): a lambda's result or its written parameter
// type rebinds it from the constant's default type. Go rejected the generated
// code; the generic-method form was already reported. A constant the final
// type holds, and constants of mixed kinds Go unifies, pass. A constant passed
// by name is rebound as the bare one is (#1834): its thunk returns the type
// the lambda gives B, where it kept the constant's default type and failed go
// build.
func TestGenericFuncConstRebind(t *testing.T) {
	const header = `package main

func each[B any](x B, g func(B) B) B = g(x)

func both[T any](a T, b T) T = b

func small(n int) int8 = int8(n)

func lazy[B any](x func() B, g func(B) B) B = g(x())

func id8(x int8) int8 = x

func run[B any](x Sendable[func() B], g func(B) B) B = g(x())

func vals[B any](g func(B) B, xs ...B) B = g(xs[0])

`
	rejected := []struct {
		name, src, msg string
	}{
		{"a lambda's result rebinds it", `func f() { Println(each(300, (x) => small(1))) }`,
			"the constant 300 cannot be an int8, the type expected here: it is out of the range of int8"},
		{"a lambda's written parameter type rebinds it", `func f() {
    val r = each(300, (x int8) => x)
    Println(r)
}`,
			"the constant 300 cannot be an int8"},
		{"a fraction into a written int", `func f() { Println(each(2.5, (x int) => x)) }`,
			"the constant 2.5 cannot be an int"},
		{"a number into a written string", `func f() { Println(each(5, (x string) => x)) }`,
			"the constant 5 cannot be a string"},
		{"a by-name constant", `func f() { Println(lazy(300, id8)) }`,
			"the constant 300 cannot be an int8"},
		{"a Sendable by-name constant", `func f() { Println(run(300, id8)) }`,
			"the constant 300 cannot be an int8"},
		{"a written type argument", `func f() { Println(each[int8](300, (x) => x)) }`,
			"the constant 300 cannot be an int8"},
		{"a variadic constant", `func f() { Println(vals((x int8) => x, 1, 300)) }`,
			"the constant 300 cannot be an int8"},
		{"a by-name constant beside a lambda's written parameter type", `func f() { Println(lazy(300, (x int8) => x)) }`,
			"the constant 300 cannot be an int8"},
		{"a by-name constant beside a lambda's result", `func f() { Println(lazy(300, (x) => small(1))) }`,
			"the constant 300 cannot be an int8"},
		{"a Sendable by-name constant beside a lambda", `func f() { Println(run(300, (x int8) => x)) }`,
			"the constant 300 cannot be an int8"},
		{"passed by name before the lambda", `func f() { Println(each(x = 300, g = (x) => small(1))) }`,
			"the constant 300 cannot be an int8"},
		{"passed by name", `func f() { Println(each(g = (x int8) => x, x = 300)) }`,
			"the constant 300 cannot be an int8"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newAliasExpectedTranspiler().Transpile(header+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0091")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []string{
		`func f() { Println(each(100, (x) => small(1))) }`,
		`func f() { Println(each(100, (x int8) => x)) }`,
		`func f() int8 = each(100, (x) => small(1))`,
		`func f() float32 = each(3, (x float32) => x)`,
		`func f() int = each(300, (x) => x)`,
		`func f() float64 = both(1, 2.5)`,
		`func f() { Println(both(1, 2.5)) }`,
		`func f() { Println(each(1, (x) => x * 2.5)) }`,
		`func f(v float64) float64 = both(1, v)`,
		`func f() { Println(lazy(100, id8)) }`,
		`func f() { Println(run(100, id8)) }`,
		`func f() { Println(lazy(100, (x int8) => x)) }`,
		`func f() { Println(lazy(100, (x) => small(1))) }`,
		`func f() int8 = lazy(100, (x int8) => x + 1)`,
		`func f() { Println(run(100, (x int8) => x)) }`,
		`func f() { Println(lazy(100, (x) => x + 1)) }`,
		`func f() { Println(lazy(2.5, (x) => x * 2)) }`,
		`func f() { Println(lazy(3, (x float32) => x / 2)) }`,
		`func f() { Println(vals((x int8) => x, 1, 100)) }`,
		`func f() { Println(vals((x) => x * 2.5, 1, 2)) }`,
		`func f() int8 = each(g = (x int8) => x, x = 100)`,
		`func f() { Println(each(x = 100, g = (x) => small(1))) }`,
	}
	for _, src := range accepted {
		_, err := newAliasExpectedTranspiler().Transpile(header+src+"\n", "")
		require.NoError(t, err, src)
	}
}
