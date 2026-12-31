package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTailCallArgumentTakesParameterType pins that an argument of a self tail
// call takes its type arguments from the parameter it fills, as in any other
// call, and that the call is still a loop. The oracle type-checks each output
// as Go.
func TestTailCallArgumentTakesParameterType(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const head = `package main

import . "martianoff/gala/collection_immutable"

struct Box[T any](V T)

func (b Box[T]) As[U any](v U) Box[U] = Box(v)

func same[T any](a T, b T) T = a
func mk[T any](v T) Box[T] = Box(v)
func adder[T any](x T) func(T) T = (y) => x

val ints = ArrayOf(1)

`
	tests := []struct {
		name, src, want string
	}{
		{"a generic call over constants in an if branch", "func f(n int, acc float64) float64 = if (n == 0) acc else f(n - 1, same(1, 2))", "same[float64](1, 2)"},
		{"in a match arm", "func f(n int, acc float64) float64 = n match {\n    case 0 => acc\n    case _ => f(n - 1, same(1, 2))\n}", "same[float64](1, 2)"},
		{"at the end of a block body", "func f(n int, acc float64) float64 {\n    val m = n - 1\n    if (m < 0) acc else f(m, same(1, 2))\n}", "same[float64](1, 2)"},
		{"a constant", "func f(n int, acc float64) float64 = if (n == 0) acc else f(n - 1, 3)", "float64 = 3"},
		{"None in an if branch", "func f(n int, acc Option[int]) Option[int] = if (n == 0) acc else f(n - 1, None())", "std.None[int]{}"},
		{"None in a match arm", "func f(n int, acc Option[int]) Option[int] = n match {\n    case 0 => acc\n    case _ => f(n - 1, None())\n}", "std.None[int]{}"},
		{"an empty collection", "func f(n int, acc Array[int]) Array[int] = if (n == 0) acc else f(n - 1, EmptyArray())", "EmptyArray[int]()"},
		{"Some of a constant", "func f(n int, acc Option[float64]) Option[float64] = if (n == 0) acc else f(n - 1, Some(1))", "std.Some[float64]{}"},
		{"Left", "func f(n int, acc Either[string, int]) Either[string, int] = if (n == 0) acc else f(n - 1, Left(\"x\"))", "std.Left[string, int]{}"},
		{"a tuple", "func f(n int, acc Tuple[float64, Option[int]]) float64 = if (n == 0) acc.V1 else f(n - 1, (1, None()))", "std.None[int]{}"},
		{"a struct", "func f(n int, acc Box[int64]) int64 = if (n == 0) acc.V else f(n - 1, Box(7))", "Box[int64]{"},
		{"a generic function's struct", "func f(n int, acc Box[int64]) int64 = if (n == 0) acc.V else f(n - 1, mk(7))", "mk[int64](7)"},
		{"a generic method", "func f(n int, acc Box[int64]) int64 = if (n == 0) acc.V else f(n - 1, acc.As(7))", "Box_As[int64, int64]("},
		{"a function a generic call returns", "func f(n int, g func(float64) float64) float64 = if (n == 0) g(1) else f(n - 1, adder(1))", "adder[float64](1)"},
		{"an alias of the parameter's type", "type Maybe Option[int]\n\nfunc f(n int, acc Maybe) Maybe = if (n == 0) acc else f(n - 1, None())", "std.None[int]{}"},
		{"a type parameter inside the parameter's type", "func f[T any](n int, d T, acc Option[T]) Option[T] = if (n == 0) acc else f(n - 1, d, None())", "std.None[T]{}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(head+tt.src+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
			assert.Contains(t, got, "continue")
		})
	}
}

// TestTailCallLambdaArgument pins that a tail call passed a lambda keeps the
// real call, and that the lambda takes its types from the parameter.
func TestTailCallLambdaArgument(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	for _, src := range []string{
		"func f(n int, g func(int) int) int = if (n == 0) g(1) else f(n - 1, (x) => x + n)",
		"func f(n int, g func(int) int) int = if (n == 0) g(1) else f(n - 1, ((x) => x + n))",
		"func f(n int, g func(int) int) int = n match {\n    case 0 => g(1)\n    case _ => f(n - 1, (x) => x + n)\n}",
		"func f(n int, acc int64) int64 = if (n == 0) acc else f(n - 1, if (n > 2) 1 else 2)",
		"func f(n int, acc Option[int]) Option[int] = if (n == 0) acc else f(n - 1, if (n > 2) Some(1) else None())",
	} {
		_, err := trans.Transpile("package main\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
