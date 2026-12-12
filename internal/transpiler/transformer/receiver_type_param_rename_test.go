package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const renamedReceiverDecls = `package main

struct Box[T any](V T)

func (b Box[U]) Twice(f func(U) U) U = f(f(b.V))
func (b *Box[Elem]) Peek(f func(Elem) string) string = f(b.V)
func (b Box[U]) Map[V any](f func(U) V) Box[V] = Box(f(b.V))
func (b Box[U]) Clash[T any](f func(U) T) T = f(b.V)

struct Pair[A any, B any](L A, R B)

func (p Pair[X, Y]) Swap() Pair[Y, X] = Pair(p.R, p.L)
func (p Pair[X, Y]) Both(f func(X, Y) string) string = f(p.L, p.R)
`

// TestRenamedReceiverTypeParamCalls pins that a call of a method whose
// receiver names its type's parameters differently from the type's
// declaration types its lambda arguments and its result against the
// receiver's type arguments, not the receiver's parameter names.
//
// Every output also goes through the package's Go type-check oracle.
func TestRenamedReceiverTypeParamCalls(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"lambda argument", "func g() int = Box(4).Twice((x) => x + 1)", "func(x int) int {"},
		{"pointer receiver", "func g(b *Box[int]) string = b.Peek((x) => s\"$x\")", "func(x int) string {"},
		{"generic method", "func g() Box[string] = Box(4).Map((x) => s\"$x\")", "func(x int) string {"},
		{"method type parameter named like the type's", "func g() string = Box(4).Clash((x) => s\"$x\")", "func(x int) string {"},
		{"swapped result", "func g() string = Pair(1, \"a\").Swap().L", `Pair_Swap[int, string](Pair[int, string]{`},
		{"two parameters", "func g() string = Pair(2, \"b\").Both((n, s) => s)", "func(n int, s string) string {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(renamedReceiverDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

const sharedTypeParamDecls = `package main

struct Box[T any](V T)

func (b Box[T]) Fold[T any](zero T, f func(int) T) T = f(1)
func (b Box[T]) Both[T any, U any](x T, u U) string = s"${b.V} $x $u"
func (b Box[A]) Renamed[A any](zero A, f func(int) A) A = f(1)
func (b Box[A]) Mix[T any, A any](f func(A) T) T = f(b.V)

struct Two[X any, Y any](L X, R Y)

func (p Two[A, Y]) Pick[Y any](f func(A) Y) Y = f(p.L)
`

// TestMethodTypeParamNamedLikeReceiver pins that a method's type parameter
// named like its receiver's is the receiver's (#1594): the free function the
// method lowers to declares it once, so a call gives its type argument once,
// and one other than the receiver's is GALA-E0146, not a go build failure.
func TestMethodTypeParamNamedLikeReceiver(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"written type argument", "func g() int = Box(3).Fold[int](0, (n) => n)", "Box_Fold[int](Box[int]{"},
		{"written with another of its own", "func g() string = Box(3).Both[int, string](4, \"u\")", "Box_Both[int, string](Box[int]{"},
		{"a prefix of them", "func g() string = Box(3).Both[int](4, \"u\")", "Box_Both[int](Box[int]{"},
		{"none written", "func g() int = Box(3).Fold(0, (n) => n)", "Box_Fold(Box[int]{"},
		{"method value", "func g() int {\n    val f = Box(3).Fold[int]\n    f(0, (n) => n)\n}", "Box_Fold[int](__recv_"},
		// The receiver may spell the type's parameter otherwise (#1650).
		{"receiver renaming the type's parameter", "func g() int = Box(3).Renamed[int](0, (n) => n)", "Box_Renamed[int](Box[int]{"},
		{"receiver renaming it, none written", "func g() int = Box(3).Renamed(0, (n) => n)", "Box_Renamed(Box[int]{"},
		{"receiver renaming another of the type's parameters", "func g() string = Two(1, \"a\").Pick[string]((n) => s\"$n\")", "Two_Pick[string, int](Two[int, string]{"},
		{"one of the receiver's and one of the method's own", "func g() string = Box(3).Mix[string, int]((n) => s\"$n\")", "Box_Mix[string, int](Box[int]{"},
		// A method value with none written takes the receiver's.
		{"method value, none written", "func g() int {\n    val f = Box(3).Fold\n    f(0, (n) => n)\n}", "Box_Fold[int](__recv_"},
		{"method value of a receiver renaming it", "func g() int {\n    val f = Box(3).Renamed\n    f(0, (n) => n)\n}", "Box_Renamed[int](__recv_"},
		{"method value sharing the receiver's second parameter", "func g() string {\n    val f = Two(1, \"a\").Pick\n    f((n) => s\"$n\")\n}", "Two_Pick[string, int](__recv_"},
		{"method value in a generic function","func g[U any](b Box[U]) func(U, func(int) U) U = b.Fold", "Box_Fold[U](__recv_"},
		// The method's constraint is the parameter's in the body.
		{"the method's constraint", "func (b Box[T]) Same[T comparable](o T) bool = b.V == o\n\nfunc g() bool = Box(1).Same(1)", "func Box_Same[T comparable]("},
		{"the method's constraint, receiver renaming it", "func (b Box[A]) Same[A comparable](o A) bool = b.V == o\n\nfunc g() bool = Box(1).Same(1)", "func Box_Same[A comparable]("},
		// An alias of the receiver's type argument is the same type.
		{"an alias of the receiver's", "type Id int\n\nfunc g() int = Box(3).Fold[Id](0, (n) => n)", "Box_Fold[Id](Box[int]{"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(sharedTypeParamDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}

	for _, input := range []string{
		"func g() float64 = Box(3).Fold[float64](0, (n) => 1.5)",
		"func g() string = Box(3).Both[string, int](\"x\", 1)",
		"func g() float64 = Box(3).Renamed[float64](0, (n) => 1.5)",
		"func g() float64 {\n    val f = Box(3).Fold[float64]\n    f(0, (n) => 1.5)\n}",
	} {
		_, err := trans.Transpile(sharedTypeParamDecls+input+"\n", "")
		require.Error(t, err, input)
		assert.Contains(t, err.Error(), "GALA-E0146", input)
	}

	// A type argument the function type a method value is used as gives is
	// not written: the message says where it comes from.
	_, err := trans.Transpile(sharedTypeParamDecls+"func g() float64 {\n    val f func(float64, func(int) float64) float64 = Box(3).Fold\n    f(0, (n) => 1.5)\n}\n", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0146")
	assert.Contains(t, err.Error(), "the function type the method value is used as gives float64")
}
