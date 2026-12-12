package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGenericMethodConstSlot covers GALA-E0091 for an untyped constant passed
// to a generic method whose type parameter only the call's slot or a lambda's
// result binds, to the enclosing declaration's type parameter (#1726). Go
// rejected the generated code. A constraint whose types all hold the
// constant, and a type parameter bound to a concrete type, pass.
func TestGenericMethodConstSlot(t *testing.T) {
	const header = `package main

import . "martianoff/gala/collection_immutable"

struct Box[T any](v T)

func (b Box[T]) Pick[U any](z U, f func(U) U) U = f(z)

func (b Box[T]) OrElse[U any](d func() U, f func() U) U = f()

func (b Box[T]) Foo[U any](z T, g func() U) U = g()

`
	rejected := []struct {
		name, src, msg string
	}{
		{"the slot binds it", `func b[V any](xs Array[int], u V) V = xs.FoldLeft(1, (acc, x) => u)`,
			"the constant 1 cannot be V, the type expected here: V is constrained by any"},
		{"a lambda's result binds it", `func b[V any](xs Array[int], u V) {
    val r = xs.FoldLeft(2, (acc, x) => u)
    Println(r)
}`, "the constant 2 cannot be V"},
		{"a GALA generic method", `func b[V any](x Box[int], xs Array[int], u V) V = x.Pick(3, (z) => u)`,
			"the constant 3 cannot be V"},
		{"a by-name constant", `func b[V any](x Box[int], xs Array[int], u V) V = x.OrElse(1, () => u)`,
			"the constant 1 cannot be V"},
		{"a concrete type the lambda's result binds", `func b(xs Array[int]) string = xs.FoldLeft(1, (acc, x) => "s")`,
			"the constant 1 cannot be a string"},
		{"a receiver type argument named like the method's own", `func b[U any, V any](x Box[U], xs Array[int], v V) V = x.Pick(3, (z) => v)`,
			"the constant 3 cannot be V"},
		{"a type parameter of another name", `func b[W comparable](xs Array[int], u W) W = xs.FoldLeft("s", (acc, x) => u)`,
			`the constant "s" cannot be W, the type expected here: W is constrained by comparable`},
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
		`func b[V int64](xs Array[int], u V) V = xs.FoldLeft(1, (acc, x) => u)`,
		`func b(xs Array[int]) int = xs.FoldLeft(0, (acc, x) => acc + x)`,
		`func b[U any](xs Array[U]) int = xs.FoldLeft(0, (acc, x) => acc + 1)`,
		`func b[U int64, V any](x Box[U], xs Array[int], v V) V = x.Foo(1, () => v)`,
		`func b(xs Array[int]) int64 = xs.FoldLeft(0, (acc, x) => acc)`,
		`func b(x Box[int], xs Array[int]) float64 = x.Pick(2, (z) => z + float64(xs.Size()))`,
	}
	for _, src := range accepted {
		_, err := newAliasExpectedTranspiler().Transpile(header+src+"\n", "")
		require.NoError(t, err, src)
	}
}
