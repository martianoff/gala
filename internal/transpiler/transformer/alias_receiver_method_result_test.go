package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAliasReceiverMethodResult pins that a method called on a value typed
// by an alias of an instantiated generic struct substitutes the alias
// target's type arguments into its result (#1790): `mk().Self()` for a
// `type FBox Box[float64]` is a `Box[float64]`, so the next call's lambda
// and placeholder default are typed float64, not the struct's `T`. A generic
// alias that reorders its target's type arguments maps them through the
// target too.
func TestAliasReceiverMethodResult(t *testing.T) {
	const box = `package main

struct Box[T any](V T)

func (b Box[T]) Ap(f func(int) T = if (_ > 0) 1 else 0) T = f(1)

func (b Box[T]) Self() Box[T] = b

type FBox Box[float64]

type GBox FBox

func mk() FBox = Box(2.5)

func g() GBox = Box(3.0)
`
	tests := []struct{ name, src, want string }{
		{"a lambda argument", box + `
func main() {
    Println(mk().Self().Ap((k) => 1.5))
}
`, "Ap(func(k int) float64 {"},
		{"a placeholder default", box + `
func main() {
    Println(mk().Self().Ap() / 4)
}
`, "Ap(func(__p0 int) float64 {"},
		{"an alias of the alias", box + `
func main() {
    val s = g().Self()
    Println(s.Ap() / 4)
}
`, "Ap(func(__p0 int) float64 {"},
		{"a generic alias reordering its target's type arguments", `package main

struct Pair[A any, B any](L A, R B)

func (p Pair[A, B]) Self() Pair[A, B] = p

func (p Pair[A, B]) Left(f func(int) A) A = f(1)

type Flip[X any, Y any] Pair[Y, X]

func mk() Flip[string, float64] = Pair(2.5, "s")

func main() {
    Println(mk().Self().Left((k) => 1.5) / 4)
}
`, "Left(func(k int) float64 {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, tt.src)
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			assert.NotContains(t, out, "int) T {")
		})
	}
}
