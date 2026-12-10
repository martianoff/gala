package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVarImmutableType pins that a var written `Immutable[T]` holds the box
// itself: its initializer and an assignment to it are taken as they are, not
// unwrapped with `.Get()` into a var Go types `std.Immutable[T]` (#1660). A
// var whose type is inferred from a boxed val takes the value inside.
func TestVarImmutableType(t *testing.T) {
	const header = `package main

val boxed = 4.5

func mk() Immutable[float64] = NewImmutable(0.5)

func main() {
    `
	tests := []struct{ name, body, want, notWant string }{
		{"an initializer", "var v Immutable[float64] = mk()\n    Println(v.Get())", "var v std.Immutable[float64] = mk()", "mk().Get()"},
		{"an assignment", "var v Immutable[float64]\n    v = NewImmutable(2.0)\n    Println(v.Get())", "v = std.NewImmutable(2.0)", "NewImmutable(2.0).Get()"},
		{"an inferred var of a boxed val", "var x = boxed\n    x = x + 1\n    Println(x)", "var x = boxed.Get()", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			if tt.notWant != "" {
				assert.NotContains(t, out, tt.notWant)
			}
		})
	}
}
