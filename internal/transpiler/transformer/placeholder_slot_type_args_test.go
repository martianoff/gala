package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderSlotTypeArgResult pins that a placeholder lambda for a
// generic struct's or sealed case's field, passed or its default, takes the
// field's declared result when the slot the construction fills gives the
// type argument (#1538): the Go code spells it, so Go takes it as the
// transformer does.
// With neither a slot nor a written type argument, the body's type stays.
func TestPlaceholderSlotTypeArgResult(t *testing.T) {
	const header = `package main

struct Mapper[T any](Z T, G func(int) T = if (_ > 0) 1 else 0)

struct OnlyG[T any](G func(int) T = if (_ > 0) 1 else 0)

struct Mk[T any](G func(int) T)

type OG[T any] OnlyG[T]

sealed type GM[T any] {
    case GOnly(G func(int) T = if (_ > 0) 1 else 0)
    case Other(V T)
}

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a default, positional", "val m Mapper[float64] = Mapper(0.5)\n    Println(m)", "func(__p0 int) float64"},
		{"a default, by name", "val m Mapper[float64] = Mapper(Z = 0.5)\n    Println(m)", "func(__p0 int) float64"},
		{"a default, no arguments", "val m OnlyG[float64] = OnlyG()\n    Println(m)", "func(__p0 int) float64"},
		{"an argument", "val m Mapper[float64] = Mapper(0.5, if (_ > 0) 1 else 0)\n    Println(m)", "func(__p0 int) float64"},
		{"an only argument", "val m Mk[float64] = Mk(if (_ > 0) 1 else 0)\n    Println(m)", "func(__p0 int) float64"},
		{"a default, no arguments, an alias", "val m OG[float64] = OG()\n    Println(m)", "func(__p0 int) float64"},
		{"a case's default, no arguments", "val m GM[float64] = GOnly()\n    Println(m)", "func(__p0 int) float64"},
		{"no slot", "Println(Mapper(0))", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
