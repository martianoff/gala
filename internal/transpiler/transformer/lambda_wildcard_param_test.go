package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLambdaWildcardParam pins that a lambda parameter typed with the
// wildcard `_`, in a lambda passed to a GALA function or a non-generic Go
// function, takes the parameter type the callee declares for the function it
// fills, never `any` there (#1658). Where that type is a type parameter the
// call infers, or with no typed slot, it is `any`, from which Go infers the
// type parameter, as before.
func TestLambdaWildcardParam(t *testing.T) {
	const header = `package main

func apply(g func(float64) float64, x float64) float64 = g(x)

func two(f func(int, string) string) string = f(1, "a")

func gen[T any](f func(T, T) bool, a T, b T) bool = f(a, b)

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a function's parameter", "Println(apply((z _) => z * 2, 2.0))", "func(z float64) float64"},
		{"two wildcards", `Println(two((a _, b _) => s"$a$b"))`, "func(a int, b string) string"},
		{"a type parameter the call infers", "Println(gen((x _, y _) => x == y, 1, 1.0))", "func(x any, y any) bool"},
		{"no typed slot", "val loose = (z _) => z\n    Println(loose(5))", "func(z any) any"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
