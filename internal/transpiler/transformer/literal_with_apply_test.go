package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// literalWithApplyDecls declares generic structs with a companion Apply.
const literalWithApplyDecls = `package main

struct TwinF[T any](A T, F func(T) T)

func (w TwinF[T]) Apply(a T) TwinF[T] = TwinF(a, (x) => x)

struct Two[T any](A T, F func(T) T, G func(T) T)

func (w Two[T]) Apply(a T) Two[T] = Two(a, (x) => x, (x) => x)

struct Tagged[A any, T any](S A, N T, F func(T) T, G func(T) T)

func (p Tagged[A, T]) Apply(s A, n T) Tagged[A, T] = Tagged(s, n, (x) => x, (x) => x)

struct P[T any](A T, F func(T) T)

func (p P[T]) Apply(a T, g func(int) float64) P[T] = P(a, (x) => x)

struct Q[T any](A T, F func(T) string)

func (q Q[T]) Apply(a T, g func(int) int) Q[T] = Q(a, (x) => s"$x")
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
		{"a later lambda rebinds", "func f() float64 {\n    val w = Two(1, (u) => u, (n) => n * 2.5)\n    return w.G(w.F(w.A))\n}", "Two[float64]{A: std.NewImmutable[float64](1), F: std.NewImmutable(func(u float64) float64"},
		{"partial type arguments, a later lambda", "func f() float64 {\n    val w = Tagged[string](\"s\", 1, (x) => x * 2.5, (y) => y)\n    return w.G(w.F(w.N))\n}", "Tagged[string, float64]{"},
		{"Apply's parameter of another function type", "func f() float64 {\n    val p = P(1, (x) => x * 2.5)\n    return p.F(p.A)\n}", "P[float64]{A: std.NewImmutable[float64](1), F: std.NewImmutable(func(x float64) float64"},
		{"Apply's parameter of another function type, whole number", "func f() int {\n    val p = P(3, (x) => x * 2)\n    return p.F(p.A)\n}", "P[int]{A: std.NewImmutable(3), F: std.NewImmutable(func(x int) int"},
		{"Apply's parameter of another function type, a typed binding", "func f() float64 {\n    val p = P(2.5, (x) => x * 2)\n    return p.F(p.A)\n}", "F: std.NewImmutable(func(x float64) float64"},
		{"Apply's parameter of another result type", "func f() string {\n    val q = Q(2.5, (x) => s\"<$x>\")\n    return q.F(q.A)\n}", "func(x float64) string"},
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
