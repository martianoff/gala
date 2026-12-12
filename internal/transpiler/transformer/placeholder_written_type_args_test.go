package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderWrittenTypeArgResult pins that a placeholder lambda takes
// the result a written type argument gives its slot, as for a generic
// function's argument: a generic method's argument and default, a generic
// function's default, and a generic struct's or sealed variant's field,
// positional with an Apply of its own and through a generic alias included
// (#1538). An inferred type argument keeps the body's type, from which Go
// infers it.
func TestPlaceholderWrittenTypeArgResult(t *testing.T) {
	const header = `package main

struct Acc(N int)

func (a Acc) Fold[U any](zero U, f func(int) U) U = f(a.N)

func (a Acc) FoldD[U any](zero U, f func(int) U = if (_ > 0) 1 else 0) U = f(a.N)

func wd[U any](zero U, f func(int) U = if (_ > 0) 1 else 0) U = f(2)

struct Mapper[T any](Z T, G func(int) T)

sealed type GM[T any] {
    case GMap(Z T, G func(int) T)
    case GNone()
}

struct Mk[T any](G func(int) T)

func (m Mk[T]) Apply(g func(int) T) Mk[T] = Mk[T](G = g)

struct Wr[T any](Z T, G func(int) T)

func (m Wr[T]) Apply(z T) Wr[T] = Wr[T](Z = z, G = (x) => z)

struct Plain[T any](G func(int) T)

type PlainA[T any] Plain[T]

type MkA[T any] Mk[T]

struct P2[A any, B any](G func(int) A, H func(int) B)

type P2A[B any] P2[float64, B]

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a generic method's argument", "Println(Acc(6).Fold[float64](0, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic method's argument by name", "Println(Acc(6).Fold[float64](zero = 0, f = if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic method's default", "Println(Acc(6).FoldD[float64](0))", "func(__p0 int) float64"},
		{"a generic function's default", "Println(wd[float64](0))", "func(__p0 int) float64"},
		{"a generic function's default, a named argument passed", "Println(wd[float64](zero = 0))", "func(__p0 int) float64"},
		{"a generic struct's field", "Println(Mapper[float64](0, if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic struct's field by name", "Println(Mapper[float64](Z = 0, G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic struct's only field, named, with an Apply of its own", "Println(Mk[float64](G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic struct's field by name, with an Apply of its own", "Println(Wr[float64](Z = 1, G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic sealed variant's field", "Println(GMap[float64](0, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic struct's only field, positional, with an Apply of its own", "Println(Mk[float64](if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a field through a generic alias, by name", "Println(PlainA[float64](G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a field through a generic alias, positional", "Println(PlainA[float64](if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a field through a generic alias of a struct with an Apply", "Println(MkA[float64](if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a field the alias itself fixes", "Println(P2A[int](G = if (_ > 0) 1 else 0, H = _ * 2).G(3))", "func(__p0 int) float64"},
		{"an inferred type argument through an alias", "Println(PlainA(G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) int"},
		{"an inferred method type argument", "Println(Acc(6).Fold(0, if (_ > 0) 1 else 0))", "func(__p0 int) int"},
		{"an inferred default's type argument", "Println(wd(0))", "func(__p0 int) int"},
		{"an inferred struct type argument", "Println(Mapper(0, if (_ > 0) 1 else 0).G(3))", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderCertainTypedArgResult pins that a placeholder lambda takes
// the result a typed argument gives its slot when the argument's type is
// certain: a parameter or val with a written type, or a val or var
// initialized by a literal or a non-generic call (#1525). A val a generic
// call initialized may rest on an untyped constant's binding, and keeps the
// body's type, from which Go infers.
func TestPlaceholderCertainTypedArgResult(t *testing.T) {
	const header = `package main

func fold[U any](zero U, f func(int) U) U = f(2)

func half(n int) float64 = float64(n) / 2

func toFloat(n int) float64 = float64(n) * 1.5
`
	tests := []struct{ name, decls, body, want string }{
		{"a val of a literal", "", "val z = 1.5\n    Println(fold(z, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a val with a written type", "", "val w float64 = 1\n    Println(fold(w, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a var of a literal", "", "var v = 2.5\n    v = 3.5\n    Println(fold(v, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a val of a non-generic call", "", "val h = half(3)\n    Println(fold(h, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a val passed by name", "", "val z = 1.5\n    Println(fold(zero = z, f = if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a parameter with a written type", "func viaParam(z float64) float64 = fold(z, if (_ > 0) 1 else 0)\n", "Println(viaParam(0.5))", "func(__p0 int) float64"},
		{"a val of a generic call", "", "val r = fold(3, toFloat(_))\n    Println(fold(r, toFloat(_)))", "func(__p0 int) float64"},
		{"an int val", "", "val n = 4\n    Println(fold(n, _ * 2))", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+"\n"+tt.decls+"\nfunc main() {\n    "+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderCertainMethodAndCalleeResult pins that a certain type
// settles a placeholder lambda's basic result beyond a generic function's
// argument (#1538): a generic method's argument and default, a receiver's
// type arguments, and the parameters of a function value called by a
// certain name.
func TestPlaceholderCertainMethodAndCalleeResult(t *testing.T) {
	const header = `package main

struct Acc(N int)
func (a Acc) Fold[U any](zero U, f func(int) U) U = f(a.N)
func (a Acc) FoldD[U any](zero U, f func(int) U = if (_ > 0) 1 else 0) U = f(a.N)

struct Box[T any](V T)
func (b Box[T]) Ap(f func(int) T) T = f(1)
func (b Box[T]) ApD(f func(int) T = if (_ > 0) 1 else 0) T = f(1)
func (b Box[T]) Fold[U any](zero U, f func(T) U) U = f(b.V)

struct H(G func(func(int) float64) float64)

func app(f func(int) float64) float64 = f(2)
`
	tests := []struct{ name, decls, body, want string }{
		{"a generic method's typed argument", "", "val z = 1.5\n    Println(Acc(6).Fold(z, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic method's default", "", "val z = 1.5\n    Println(Acc(6).FoldD(z))", "func(__p0 int) float64"},
		{"a certain receiver's argument", "", "val b Box[float64] = Box(2.5)\n    Println(b.Ap(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a certain receiver's default", "", "val b Box[float64] = Box(2.5)\n    Println(b.ApD())", "func(__p0 int) float64"},
		{"a certain receiver's generic method", "", "val b Box[int] = Box(2)\n    val z = 1.5\n    Println(b.Fold(z, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a receiver parameter", "func viaParam(b Box[float64]) float64 = b.Ap(if (_ > 0) 1 else 0)\n", "Println(viaParam(Box(2.5)))", "func(__p0 int) float64"},
		{"a function-typed parameter", "func hof(g func(func(int) float64) float64) float64 = g(if (_ > 0) 1 else 0)\n", "Println(hof(app))", "func(__p0 int) float64"},
		{"a function-typed field of a parameter", "func viaField(h H) float64 = h.G(if (_ > 0) 1 else 0)\n", "Println(viaField(H(app)))", "func(__p0 int) float64"},
		{"a val with a written function type", "", "val g func(func(int) float64) float64 = app\n    Println(g(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+"\n"+tt.decls+"\nfunc main() {\n    "+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
