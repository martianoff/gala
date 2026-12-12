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
		{"a field default a generic construction leaves out", `struct P[T any](Z T, Y T = 1)

func mk[T any](z T) P[T] = P[T](z)`, "the constant 1 cannot be T, the type expected here: T is constrained by any"},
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
	}
	for _, src := range accepted {
		_, err := trans.Transpile("package main\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
