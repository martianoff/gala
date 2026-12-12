package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTypeParamConstantMisfit covers GALA-E0091 for an untyped constant that
// fills a slot of the enclosing declaration's type parameter whose constraint
// allows a type that cannot hold it (#1703). Go rejected the generated code.
// A constraint whose types all hold the constant, a slot of no type
// parameter, and a field's default (lowered where the type is known) pass.
func TestTypeParamConstantMisfit(t *testing.T) {
	trans := newDefaultsTranspiler()

	rejected := []struct {
		name, src, msg string
	}{
		{"an expression body", `func f[T any](z T) T = 1`,
			"the constant 1 cannot be T, the type expected here: T is constrained by any"},
		{"an annotated val", `func f[T comparable](z T) T {
    val x T = 2
    x
}`, "the constant 2 cannot be T, the type expected here: T is constrained by comparable"},
		{"a lambda result", `func f[T any](z T) func(int) T = (n) => 3`,
			"the constant 3 cannot be T"},
		{"a return statement", `func f[T comparable](z T) T {
    if (z == z) { return "s" }
    z
}`, `the constant "s" cannot be T`},
		{"a bool constant", `func f[T any](z T) T = true`, "the constant true cannot be T"},
		{"a Go package constant", `import "math"

func f[T any](z T) T = math.Pi`, "the constant math.Pi cannot be T"},
		{"a GALA interface constraint", `type Shower interface {
    Show() string
}

func f[T Shower](z T) T = 4`, "T is constrained by the interface Shower"},
		{"a Go constraint holding strings and numbers", `import "cmp"

func f[T cmp.Ordered](z T) T = "s"`, "T is constrained by cmp.Ordered, which allows a type that cannot hold a string constant"},
		{"a by-name constant of a method whose receiver spells its type parameter", `struct Box[T any](v T)

func (b Box[T]) OrElse[U any](d func() U, f func() U) U = f()

func f[U any, V any](x Box[U], v V) V = x.OrElse(4, () => v)`, "the constant 4 cannot be V, the type expected here: V is constrained by any"},
		{"a by-name constant of a method over a concrete receiver", `struct Box[T any](v T)

func (b Box[T]) OrElse[U any](d func() U, f func() U) U = f()

func f[V any](x Box[int], v V) V = x.OrElse(4, () => v)`, "the constant 4 cannot be V, the type expected here: V is constrained by any"},
		{"a by-name constant of a method", `struct Box[T any](v T)

func (b Box[T]) OrElse[U any](d func() U, f func() U) U = f()

func f[W any, V any](x Box[W], v V) V = x.OrElse(4, () => v)`, "the constant 4 cannot be V, the type expected here: V is constrained by any"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0091")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []string{
		`func f[T int64](z T) T = 4`,
		`func f[T any](z T) int = 1`,
		`struct P[T any](Z T, Y T = 1, G func(int) T = (x) => 2)

func g() float64 = P[float64](0).Y`,
		`struct Box[T any](v T)

func (b Box[T]) OrElse[U any](d func() U, f func() U) U = f()

func (b Box[T]) Pick[U any](d func() U, k func(T) U) U = k(b.v)

func wide[U any](x Box[U]) int64 = x.OrElse(4, () => int64(5))

func typed[U any](x Box[U], v int64) int64 = x.OrElse(4, v)

func picked[U any](x Box[U], c bool) int = x.OrElse(if (c) 1 else 2, () => 3)

func none[U any](x Box[U]) Option[int] = x.OrElse(None(), () => Some(1))

func mapped[U any](x Box[U], f func(U) float64) float64 = x.Pick(4, f)`,
		// The result slot binds the method's U from where it names it, not
		// from the caller's U the receiver respells it as.
		`struct Box[T any](v T)

struct Pair[A any, B any](a A, b B)

func (b Box[T]) Lazy[U any](d func() U) Pair[T, U] = Pair(b.v, d())

func slotted[U any](x Box[U]) Pair[U, int] = x.Lazy(4)

func widened[U any](x Box[U]) Pair[U, float64] = x.Lazy(4)`,
		// A lambda's parameter type, `func(U) T` of a `Box[U]`, names the
		// caller's U for T: its body binds the method's U to nothing.
		`struct Box[T any](v T)

func (b Box[T]) Feed[U any](d func() U, k func(U) T) T = k(d())

func applied[U any](x Box[U], v U) U = x.Feed(4, (n) => if (n > 3) v else x.v)`,
	}
	for _, src := range accepted {
		_, err := trans.Transpile("package main\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
