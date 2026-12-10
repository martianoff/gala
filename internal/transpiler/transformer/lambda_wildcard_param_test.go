package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLambdaWildcardParam pins that a lambda parameter typed with the
// wildcard `_` takes the type of the slot the lambda fills, as an unannotated
// parameter does, never `any` where the slot is concrete (#1658). With no
// typed slot it is `any`, as before.
func TestLambdaWildcardParam(t *testing.T) {
	const header = `package main

func apply(g func(float64) float64, x float64) float64 = g(x)

func two(f func(int, string) string) string = f(1, "a")

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a function's parameter", "Println(apply((z _) => z * 2, 2.0))", "func(z float64) float64"},
		{"two wildcards", `Println(two((a _, b _) => s"$a$b"))`, "func(a int, b string) string"},
		{"a typed val", "val typed func(int) int = (z _) => z + 1\n    Println(typed(1))", "func(z int) int"},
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
