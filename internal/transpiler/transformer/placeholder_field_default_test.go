package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderFieldDefaultWrittenTypeArg pins that a placeholder default
// of a generic struct's or sealed case's field takes the field's declared
// result when the construction writes the type argument, as an argument for
// that field does (#1538): positionally, by name, with no arguments, and for
// a struct with two type parameters. An inferred type argument keeps the
// body's type.
func TestPlaceholderFieldDefaultWrittenTypeArg(t *testing.T) {
	const header = `package main

struct Mapper[T any](Z T, G func(int) T = if (_ > 0) 1 else 0)

struct OnlyG[T any](G func(int) T = if (_ > 0) 1 else 0)

struct Two[A any, B any](X A, G func(int) B = if (_ > 0) 1 else 0)

sealed type GM[T any] {
    case GMap(Z T, G func(int) T = if (_ > 0) 1 else 0)
    case GOnly(G func(int) T = if (_ > 0) 1 else 0)
    case GNone()
}

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a struct, positional", "Println(Mapper[float64](0).G(3))", "func(__p0 int) float64"},
		{"a struct, by name", "Println(Mapper[float64](Z = 0).G(3))", "func(__p0 int) float64"},
		{"a struct, no arguments", "Println(OnlyG[float64]().G(3))", "func(__p0 int) float64"},
		{"a struct's second type parameter", `Println(Two[string, float64]("x").G(3))`, "func(__p0 int) float64"},
		{"a case, positional", "Println(GMap[float64](0))", "func(__p0 int) float64"},
		{"a case, by name", "Println(GMap[float64](Z = 0))", "func(__p0 int) float64"},
		{"a case, no arguments", "Println(GOnly[float64]())", "func(__p0 int) float64"},
		{"an inferred struct type argument", "Println(Mapper(0).G(3))", "func(__p0 int) int"},
		{"an inferred case type argument", "Println(GMap(0))", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
