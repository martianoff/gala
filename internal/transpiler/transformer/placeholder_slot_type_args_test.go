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

// A generic call is a receiver of a certain type when its arguments bind its
// type arguments as Go binds them: untyped constants, widened alike, or a
// lambda, whose types its lowering writes. So is a call of a function value
// of a certain type, and a pointer to, or through, such a receiver.
func TestPlaceholderMethodDefaultArgsBindAsGo(t *testing.T) {
	const header = `package main

struct Box[T any](V T)

func (b Box[T]) Ap(f func(int) T = if (_ > 0) 1 else 0) T = f(1)

func (b Box[T]) Map[U any](f func(T) U) Box[U] = Box(f(b.V))

func (b Box[T]) Self() Box[T] = b

func boxed[T any](v T) Box[T] = Box(v)

func pick[T any](a T, b T) Box[T] = Box(b)

func fold[T any](z T, f func(int) T) Box[T] = Box(f(2))

func toFloat(n int) float64 = 0.5

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a constant", "Println(boxed(2.5).Ap())", "func(__p0 int) float64"},
		{"the wider of two constants", "Println(pick(1, 2.5).Ap())", "func(__p0 int) float64"},
		{"a val of a constant-bound call", "val c = boxed(1.5)\n    Println(c.Ap())", "func(__p0 int) float64"},
		{"a lambda rebinding a constant", "Println(fold(0, (n) => toFloat(n)).Ap())", "func(__p0 int) float64"},
		{"a generic method's result", "val b = Box(2.5)\n    Println(b.Map((v) => v * 2).Ap())", "func(__p0 int) float64"},
		{"a method value's result", "val f = Box(2.5).Self\n    Println(f().Ap())", "func(__p0 int) float64"},
		{"a pointer receiver", "var b = Box(1.5)\n    val p = &b\n    Println(p.Ap())", "func(__p0 int) float64"},
		{"a method call through a pointer", "var b = Box(1.5)\n    val p = &b\n    Println(p.Self().Ap())", "func(__p0 int) float64"},
		{"an int constant", "Println(boxed(3).Ap())", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderMethodDefaultCertainReceivers checks that a receiver Go
// types as the transformer does settles a placeholder default's result even
// where its constants are of a wider kind (a rune default on an `int`
// receiver), so only the receiver's type can settle it (#1791): a generic
// call a conversion binds, one only a lambda binds, and a call of a
// function-typed field, read in place or through a val.
func TestPlaceholderMethodDefaultCertainReceivers(t *testing.T) {
	const header = `package main

struct Box[T any](V T)

func (b Box[T]) Ch(f func(int) T = if (_ > 0) 'a' else 'b') T = f(1)

func pick[T any](a T, b T) Box[T] = Box(b)

func apply[T any, U any](f func(T) U) Box[U] = Box(f(zeroOf[T]()))

func zeroOf[T any]() T {
    var z T
    z
}

struct H(G func() Box[int])

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a conversion after a constant", "Println(pick(1, int(2)).Ch())", "Ch(func(__p0 int) int {"},
		{"a conversion before a constant", "Println(pick(int(1), 2).Ch())", "Ch(func(__p0 int) int {"},
		{"a conversion to int64", "Println(pick(int64(1), 2).Ch())", "Ch(func(__p0 int) int64 {"},
		{"a binding only a lambda makes", "Println(apply((x int) => 2).Ch())", "Ch(func(__p0 int) int {"},
		{"a function-typed field's call", "val h = H(() => Box(2))\n    Println(h.G().Ch())", "Ch(func(__p0 int) int {"},
		{"a function-typed field through a val", "val h = H(() => Box(2))\n    val g = h.G\n    Println(g().Ch())", "Ch(func(__p0 int) int {"},
		{"constants alone", "Println(pick(1, 2).Ch())", "Ch(func(__p0 int) int {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			assert.NotContains(t, out, "Ch(func(__p0 int) rune")
		})
	}
}

// TestPlaceholderMethodDefaultConversionReceivers checks that a receiver
// converted to a named type, a GALA alias, an opaque type or a Go type, is
// certain as one converted to a predeclared type is (#1837): a default whose
// declared result holds a basic type takes it, not its body's
// `Tuple[T, int]`. A local value that hides the package qualifier makes the
// call a method call, typed by the method's result.
func TestPlaceholderMethodDefaultConversionReceivers(t *testing.T) {
	const header = `package main

import "time"

type Count int

opaque type Millis int64

struct Box[T any](V T)

func (b Box[T]) Pair(f func(T) Tuple[T, int64] = (_, 1)) Tuple[T, int64] = f(b.V)

func one[T any](v T) Box[T] = Box(v)

func pick[T any](a T, b T) Box[T] = Box(b)

struct Clock(N int)

func (c Clock) Duration(n int) int = n + c.N

func ms(n int64) time.Duration = time.Duration(n) * time.Millisecond

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a GALA alias", "Println(one(Count(2)).Pair())", "func(__p0 Count) std.Tuple[Count, int64]"},
		{"a GALA alias next to a constant", "Println(pick(1, Count(3)).Pair())", "func(__p0 Count) std.Tuple[Count, int64]"},
		{"an opaque type", "Println(one(Millis(4)).Pair())", "func(__p0 Millis) std.Tuple[Millis, int64]"},
		{"a Go type", "Println(one(time.Duration(5)).Pair())", "func(__p0 time.Duration) std.Tuple[time.Duration, int64]"},
		{"a Go type next to a constant", "Println(pick(time.Month(1), 6).Pair())", "func(__p0 time.Month) std.Tuple[time.Month, int64]"},
		{"a predeclared type", "Println(one(int64(5)).Pair())", "func(__p0 int64) std.Tuple[int64, int64]"},
		{"a qualifier a local value hides", "val time = Clock(1)\n    Println(one(time.Duration(5)).Pair())", "func(__p0 int) std.Tuple[int, int64]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			assert.NotContains(t, out, ", int] {")
		})
	}
}

// TestPlaceholderConstantBodyTakesConstantBinding checks that a placeholder
// lambda whose body yields only untyped constants takes the type a constant
// argument binds its result's type parameter to, as a constant argument
// would, rather than binding it to its body's `int` (#1791). Go then infers
// the call from both alike. A body with a type of its own, and a typed
// argument, keep theirs.
func TestPlaceholderConstantBodyTakesConstantBinding(t *testing.T) {
	const header = `package main

struct Wr[T any](Z T, G func(int) T)

func fold[T any](z T, f func(int) T) T = f(2)

func foldFirst[T any](f func(int) T, z T) T = f(2)

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a function's parameter", "Println(fold(1.5, if (_ > 0) 1 else 0))", "fold(1.5, func(__p0 int) float64"},
		{"before the constant", "Println(foldFirst(if (_ > 0) 1 else 0, 1.5))", "foldFirst(func(__p0 int) float64"},
		{"a match", "Println(fold(1.5, _ match { case 0 => 0 case _ => 1 }))", "fold(1.5, func(__p0 int) float64"},
		{"a struct's named field", "Println(Wr(Z = 1.5, G = if (_ > 0) 1 else 0).Z)", "func(__p0 int) float64"},
		{"a struct's positional field", "Println(Wr(1.5, if (_ > 0) 1 else 0).Z)", "func(__p0 int) float64"},
		{"an int constant", "Println(fold(1, if (_ > 0) 1 else 0))", "fold(1, func(__p0 int) int"},
		{"a typed argument", "Println(fold(int64(1), if (_ > 0) 1 else 0))", "func(__p0 int) int64"},
		{"a body with a type of its own", "Println(fold(1, _ * 2))", "fold(1, func(__p0 int) int"},
		{"wider body constants", "Println(fold(1, if (_ > 0) 2.0 else 1.0))", "fold(1, func(__p0 int) float64"},
		{"rune body constants", "Println(fold(0, if (_ > 0) 'a' else 'b'))", "fold(0, func(__p0 int) rune"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
