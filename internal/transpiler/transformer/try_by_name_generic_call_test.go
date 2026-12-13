package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tryByNameDecls declares a named thunk type and a generic call that runs it.
const tryByNameDecls = `package main

type GThunk[T any] func() T

func run[T any](f GThunk[T]) T = f()

func runTap[T any](f GThunk[T], tap func(T) int) T = f()

func runOr[T any](f GThunk[T], fallback Option[T] = None()) T = f()
`

// TestTryByNameGenericCall pins that a generic call filling Try's by-name
// slot is typed by the Try the slot names. Where that Try holds the thunk
// type itself, the call's argument is a by-name value of it, in a plain
// function as in a generic one, and its other arguments and defaults see
// that type; where the call already gives the thunk the
// slot takes, it is passed as itself. The plain-function and pass-as-itself
// cases used to fail go build.
//
// Every output also goes through the package's Go type-check oracle.
func TestTryByNameGenericCall(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{
			"plain function, slot holds the thunk",
			"func f(g GThunk[int]) Try[GThunk[int]] = Try(run(g))",
			"return run(func() GThunk[int] {",
		},
		{
			"another argument sees the thunk type",
			"func f(g GThunk[int]) Try[GThunk[int]] = Try(runTap(g, (h) => h()))",
			"func(h GThunk[int]) int",
		},
		{
			"a default sees the thunk type",
			"func f(g GThunk[int]) Try[GThunk[int]] = Try(runOr(g))",
			"std.None[GThunk[int]]",
		},
		{
			"generic function, slot holds the thunk",
			"func f[U any](g GThunk[U]) Try[GThunk[U]] = Try(run(g))",
			"return run(func() GThunk[U] {",
		},
		{
			"call gives the slot's thunk",
			"func f[U any](g GThunk[GThunk[U]]) Try[U] = Try(run(g))",
			"std.Try[U]{}.Apply(run(g))",
		},
		{
			"value of the slot's thunk",
			"func f[U any](g GThunk[U]) Try[U] = Try(g)",
			"std.Try[U]{}.Apply(g)",
		},
		{
			"plain function, slot holds the result",
			"func f(g GThunk[int]) Try[int] = Try(run(g))",
			"return run(g)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(tryByNameDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}
