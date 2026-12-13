package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// literalWithApplyDecls declares a generic struct with a companion Apply.
const literalWithApplyDecls = `package main

struct TwinF[T any](A T, F func(T) T)

func (w TwinF[T]) Apply(a T) TwinF[T] = TwinF(a, (x) => x)
`

// TestLiteralWithApplyLambdaRebind pins that a lambda in a literal of a
// struct with a companion Apply rebinds a type parameter only an untyped
// constant bound, as in a struct with none. Each used to fail with
// GALA-E0091 or go build.
//
// Every output also goes through the package's Go type-check oracle.
func TestLiteralWithApplyLambdaRebind(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"lambda rebinds the constant's type", "func f() float64 {\n    val w = TwinF(1, (x) => x * 2.5)\n    return w.F(w.A)\n}", "TwinF[float64]{A: std.NewImmutable[float64](1)"},
		{"converting lambda", "func f() float64 {\n    val w = TwinF(1, (x) => float64(x) * 2.5)\n    return w.F(w.A)\n}", "TwinF[float64]{"},
		{"whole-number constant keeps int", "func f() int {\n    val w = TwinF(3, (x) => x * 2)\n    return w.F(w.A)\n}", "TwinF[int]{"},
		{"named arguments", "func f() float64 {\n    val w = TwinF(A = 1, F = (x) => float64(x) / 4)\n    return w.F(w.A)\n}", "TwinF[float64]{"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(literalWithApplyDecls+"\n"+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}
