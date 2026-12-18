package transformer_test

import (
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWeakConstLambdaResult: where an untyped constant argument alone binds a
// type parameter a lambda argument's result names, the lambda returns its
// body's own type, from which Go infers the type argument (the constant binds
// last). It used to take the constant's default type as its result, and go
// build rejected `func(n int) int { return toFloat(n) }`. A body an untyped
// constant types, or one of the bound type, keeps the constant's binding.
func TestWeakConstLambdaResult(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	trans := newCheckedTranspiler(p, a, transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator())

	const decls = `
func fold[U any](zero U, f func(int) U) U = f(2)

func fold2[U any](zero U, f func(U, float64) U) U = f(zero, 2.5)

func foldO[U any](zero U, f func(int) Option[U]) Option[U] = f(2)

func foldAcc[U any](zero U, f func(U, int) U) U = f(zero, 3)

struct Box[T any](V T)

func (b Box[T]) Fold[U any](z U, f func(U, T) U) Box[U] = Box(f(z, b.V))

func foldB[U any](zero U, f func(int) Box[U]) Box[U] = f(2)

struct Acc(N int)

func (a Acc) Fold[U any](zero U, f func(int) U) U = f(a.N)

func (a Acc) G1[U any](zero U, h func(U) U) U = h(zero)

func (a Acc) G[U any](zero U, h func(U) U, f func(int) U) U = h(f(a.N))

func g[U any](zero U, h func(U) U, f func(int) U) U = h(f(2))

func g2[U any, V any](u U, v V, k func(U, V) U, f func(int) U, h func(int) V) U = k(f(2), h(2))

func g3[U any, V any](u U, v V, h func(U) V, f func(int) U) V = h(f(2))

func g4[U any, V any](u U, v V, h func(V) U, k func(int) V) U = h(k(2))

func g1[U any](zero U, h func(U) U) U = h(zero)

func gs1[U any](zero U, h Sendable[func(U) U]) U = zero

struct Pair1[U any](zero U, h func(U) U)

func g5[U any, V any](u U, v V, h func(V) U, k func(int) V) U = h(k(2))

struct Pipe[U any](zero U, f func(int) U, show func(U) string)

struct Holder[U any](zero U, f func(int) U)

struct Back[U any](f func(int) U, zero U)

sealed type Step[U any] {
    case Map(zero U, f func(int) U)
    case Stop()
}

func toFloat(n int) float64 = float64(n) * 1.5
`
	tests := []struct {
		name     string
		call     string
		contains string
	}{
		{"function, body of its own type", "fold(0, (n) => toFloat(n))", "func(n int) float64"},
		{"function, block body", "fold(0, (n) => { val x = toFloat(n)\n x * 2 })", "func(n int) float64"},
		{"function, named arguments", "fold(zero = 0, f = (n) => toFloat(n))", "func(n int) float64"},
		{"method, body of its own type", "Acc(6).Fold(0, (n) => toFloat(n))", "func(n int) float64"},
		{"function, operand of another type", "fold2(0, (acc, x) => acc + x)", "func(acc float64, x float64) float64"},
		{"function, own type nested in the result", "foldO(0, (n) => Some(toFloat(n)))", "func(n int) std.Option[float64]"},
		{"function, own type in a positional struct construction", "foldB(0, (n) => Box(toFloat(n)))", "func(n int) Box[float64]"},
		{"function, own type in a struct construction by name", "foldB(0, (n) => Box(V = toFloat(n)))", "func(n int) Box[float64]"},
		{"generic struct", "Holder(0, (n) => toFloat(n)).f(2)", "Holder[float64]{zero: std.NewImmutable[float64](0), f: std.NewImmutable(func(n int) float64"},
		{"generic struct, named arguments", "Holder(zero = 0, f = (n) => toFloat(n)).f(2)", "Holder[float64]{zero: std.NewImmutable[float64](0), f: std.NewImmutable(func(n int) float64"},
		{"sealed case", "Map(0, (n) => toFloat(n))", "Map[float64]{}.Apply(0, func(n int) float64"},
		{"function, a lambda before the rebinding one", "g(0, (u) => u, (n) => toFloat(n))", "func(u float64) float64"},
		{"method, a lambda before the rebinding one", "Acc(2).G(0, (u) => u, (n) => toFloat(n))", "func(u float64) float64"},
		{"generic struct, a lambda after the rebinding one", "Pipe(0, (n) => toFloat(n), (u) => s\"$u\").zero", "func(u float64) string"},
		{"function, two type parameters rebound", "g2(0, 0, (a, b) => a + b, (n) => toFloat(n), (n) => toFloat(n))", "func(a float64, b float64) float64"},
		{"function, a lambda rebinding one and reading another", "g3(0, 0, (x) => x * 2, (n) => toFloat(n))", "func(x float64) float64"},
		{"function, two lambdas each rebinding one", "g4(0, 0, (x) => toFloat(4), (n) => toFloat(n))", "func(x float64) float64"},
		{"function, a placeholder before the rebinding lambda", "g(0, _ * 2, (n) => toFloat(n))", "func(__p0 float64) float64"},
		{"function, a placeholder passed by name", "g(zero = 0, h = _ * 2, f = (n) => toFloat(n))", "func(__p0 float64) float64"},
		{"function, a mix the other type parameter resolves", "g5(0, 0, (x) => toFloat(2) + x, (n) => toFloat(n))", "func(x float64) float64"},
		{"function, a constant the binding cannot hold", "g1(2, (x) => x * 2.5)", "func(x float64) float64"},
		{"function, a placeholder's constant the binding cannot hold", "g1(2, _ * 2.5)", "func(__p0 float64) float64"},
		{"method, a placeholder's constant the binding cannot hold", "Acc(2).G1(2, _ * 2.5)", "func(__p0 float64) float64"},
		{"function, a placeholder keeping the binding", "g1(2, _ * 2)", "func(__p0 int) int"},
		{"function, a placeholder in a Sendable slot", "gs1(2, _ * 2.5)", "func(__p0 float64) float64"},
		{"generic struct, a placeholder's constant the binding cannot hold", "Pair1(2, _ * 2.5).zero", "func(__p0 float64) float64"},
		{"function, lambdas keeping the binding", "g(0, (u) => u, (n) => n + 1)", "func(u int) int"},
		{"generic struct, lambda first", "Back((n) => toFloat(n), 0).zero", "Back[float64]{f: std.NewImmutable(func(n int) float64"},
		{"generic struct, body of the bound type keeps it", "Holder(0, (n) => n * 2).f(2)", "Holder[int]{zero: std.NewImmutable(0), f: std.NewImmutable(func(n int) int"},
		{"function, operand the body brings", "foldAcc(0, (acc, n) => acc + toFloat(n))", "func(acc float64, n int) float64"},
		{"nested constant keeps the binding", "foldO(0.5, (n) => Some(1))", "func(n int) std.Option[float64]"},
		{"constant body keeps the binding", "fold(0.5, (n) => 1)", "func(n int) float64"},
		{"body of the bound type keeps it", "fold(0, (n) => n * 3)", "func(n int) int"},
		{"function, a parameter of its own type returned", "fold2(0, (acc, x) => x)", "func(acc float64, x float64) float64"},
		{"method, a parameter of its own type returned", "Box(2.5).Fold(0, (acc, v) => v).V", "func(acc float64, v float64) float64"},
		{"method, a local of its own type returned", "Box(2.5).Fold(0, (acc, v) => { val w = v * 2\n w }).V", "func(acc float64, v float64) float64"},
		{"method, a parameter of the bound type keeps it", "Box(3).Fold(0, (acc, v) => v).V", "func(acc int, v int) int"},
		{"method, the parameter of the binding returned keeps it", "Box(2.5).Fold(0, (acc, v) => acc).V", "func(acc int, v float64) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile("package main\n"+decls+"\nfunc main() {\n    Println("+tt.call+")\n}\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.contains)
		})
	}

	// A constant out of the integer's range is not a fraction float64
	// would hold: it stays GALA-E0091.
	_, err := trans.Transpile("package main\n"+decls+"\nfunc main() {\n    Println(g1(2, (x) => x * 10000000000000000000))\n}\n", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0091")
}
