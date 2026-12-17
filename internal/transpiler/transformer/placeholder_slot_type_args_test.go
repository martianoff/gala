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

// TestPlaceholderMethodDefaultReceiverSettled pins that a placeholder lambda
// that is the default of a generic method's parameter takes the parameter's
// declared result when the call's receiver is a literal whose type writes its
// type arguments (#1538): a struct's own Apply, whose receiver the slot, a
// written or an inferred type argument instantiates, or a construction's
// method. Go types the literal as written.
func TestPlaceholderMethodDefaultReceiverSettled(t *testing.T) {
	const header = `package main

struct Mk[T any](Z T, G func(int) T)

func (m Mk[T]) Apply(z T, g func(int) T = if (_ > 0) 3 else 0) Mk[T] = Mk(Z = z, G = g)

type MkA[T any] Mk[T]

struct Box[T any](V T)

func (b Box[T]) Ap(f func(int) T = if (_ > 0) 1 else 0) T = f(1)

sealed type Gen[T any] {
    case Lit(Z T, G func(int) T = if (_ > 0) 1 else 0)
    case Other(V T)
}

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"Apply, the slot's type argument", "val m Mk[float64] = Mk(0.5)\n    Println(m)", "func(__p0 int) float64"},
		{"Apply, written", "Println(Mk[float64](0.5))", "func(__p0 int) float64"},
		{"Apply, inferred", "val x = 1.5\n    Println(Mk(x))", "func(__p0 int) float64"},
		{"Apply, an alias's slot", "val m MkA[float64] = MkA(0.5)\n    Println(m)", "func(__p0 int) float64"},
		{"a construction's method", "Println(Box(2.5).Ap())", "func(__p0 int) float64"},
		{"a construction's method, passed", "Println(Box(2.5).Ap(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a case's default, inferred", "val x = 1.5\n    Println(Lit(x))", "func(__p0 int) float64"},
		{"Apply, int", "Println(Mk(1))", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderMethodDefaultReceiverExpr pins that a placeholder lambda that
// is the default of a generic type's method takes the method's declared
// result when the receiver is an expression Go types as the transformer does
// (certainExpr, #1538): a val or var inferred from a construction, a
// non-generic function's result, a generic call that settles every type
// argument, or a method call on such a receiver.
func TestPlaceholderMethodDefaultReceiverExpr(t *testing.T) {
	const header = `package main

struct Box[T any](V T)

func (b Box[T]) Ap(f func(int) T = if (_ > 0) 1 else 0) T = f(1)

func (b Box[T]) Self() Box[T] = b

func made() Box[float64] = Box(2.5)

func boxed[T any](v T) Box[T] = Box(v)

func main() {
    `
	const want = "func(__p0 int) float64"
	tests := []struct{ name, body string }{
		{"an inferred val", "val b = Box(2.5)\n    Println(b.Ap())"},
		{"an inferred var", "var c = Box(2.5)\n    c = Box(0.5)\n    Println(c.Ap())"},
		{"a val of a val", "val b = Box(2.5)\n    val a = b\n    Println(a.Ap())"},
		{"a non-generic call", "Println(made().Ap())"},
		{"a method call on one", "Println(made().Self().Ap())"},
		{"a settled generic call", "val x = 2.5\n    Println(boxed(x).Ap())"},
		{"a written generic call", "Println(boxed[float64](2).Ap())"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, want)
		})
	}
}

// An initializer that reads a binding its own declaration shadows is
// judged by the binding Go reads, the outer one: here a Box[int].
func TestPlaceholderMethodDefaultShadowedInit(t *testing.T) {
	const src = `package main

struct Box[T any](V T)

func (b Box[T]) Ap(f func(int) T = if (_ > 0) 1 else 0) T = f(1)

func made() Box[float64] = Box(2.5)

func main() {
    val i = Box(2)
    if i.V > 0 {
        val i, j = made(), i
        Println(i.Ap(), j.Ap())
    }
}
`
	out, err := transpileForVoidPlaceholder(t, src)
	require.NoError(t, err)
	assert.Contains(t, out, "j.Ap(func(__p0 int) int")
	assert.NotContains(t, out, "j.Ap(func(__p0 int) float64")
}
