package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestByNameGenericCall pins a call passed by name (to a `func() R`
// parameter): it is lowered against R, so a type argument only the slot fixes
// is R's and the call is the thunk's value (#1465, #1471). A call whose value
// is a function is still passed as it is. examples/by_name_generic_call.gala
// runs them.
func TestByNameGenericCall(t *testing.T) {
	const decls = `package main

struct Cell[T any](V T)

func (c Cell[T]) Or[U any](a U, b func() U) U = b()

func zero[V any]() V {
    var z V
    z
}

func run(d func() int) int = d()

func three() int = 3

func mk() func() int = three

`
	tests := []struct {
		name     string
		main     string
		contains string
	}{
		{
			name:     "slot-typed generic call is the thunk's value",
			main:     `Println(Cell(0).Or(0, zero()))`,
			contains: "func() int {\n\t\treturn zero[int]()\n\t}",
		},
		{
			name: "generic call takes the slot's result type",
			main: `val x64 int64 = 3
    Println(Cell(0).Or(x64, Cell(0).Or(1, 2)))`,
			contains: "Cell_Or[int64, int](Cell[int]{V: std.NewImmutable(0)}, 1, func() int64 {",
		},
		{
			name:     "parenthesized call",
			main:     `Println(Cell(0).Or(0, (zero())))`,
			contains: "return (zero[int]())",
		},
		{
			name:     "call returning a function is passed as it is",
			main:     `Println(run(mk()))`,
			contains: "run(mk())",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := newThunkSugarTranspiler().Transpile(decls+"func main() {\n    "+tt.main+"\n}", "")
			require.NoError(t, err)
			assert.Contains(t, mainBodyOf(t, out), tt.contains)
		})
	}
}

// TestByNameGenericCallInGenericCode pins a call passed by name in generic
// code (#1477): a result naming the enclosing type parameter is the slot's,
// so `zero()` is `zero[T]()` and not a nil `zero[func() T]()` passed as the
// thunk. A receiver whose type arguments respell the receiver type's own
// parameters keeps the old lowering. examples/by_name_generic_call_in_generic_code.gala
// runs it.
func TestByNameGenericCallInGenericCode(t *testing.T) {
	const decls = `package main

struct Cell[T any](V T)

func (c Cell[T]) Or[U any](a U, b func() U) U = b()

func (c Cell[T]) Dflt[U any](u U, d func() T) T = d()

func (c Cell[T]) Lazy[U any](f func() U) U = f()

struct Box[T any](cell Cell[T])

func zero[V any]() V {
    var z V
    z
}

func none[V any]() Option[V] = None()

`
	tests := []struct {
		name        string
		decl        string
		main        string
		contains    string
		notContains string
	}{
		{
			name:        "enclosing type parameter",
			decl:        "func (c Cell[T]) OrZero() T = c.Or(c.V, zero())",
			main:        "Println(Cell(7).OrZero())",
			contains:    "return zero[T]()",
			notContains: "zero[func() T]()",
		},
		{
			name:        "respelled receiver type arguments keep the slot",
			decl:        "func f[T any](c Cell[Option[T]]) Option[T] = c.Dflt(1, none())",
			main:        "Println(f(Cell(Some(3))))",
			contains:    "return none[T]()",
			notContains: "none[Option[T]]()",
		},
		{
			name:        "member receiver",
			decl:        "func (b Box[T]) Z() T = b.cell.Or(b.cell.V, zero())",
			main:        "Println(Box(Cell(7)).Z())",
			contains:    "return zero[T]()",
			notContains: "zero[func() T]()",
		},
		{
			name:        "method result receiver",
			decl:        "func (b Box[T]) cellOf() Cell[T] = b.cell\n\nfunc (b Box[T]) Y(x T) T = b.cellOf().Or(x, zero())",
			main:        "Println(Box(Cell(7)).Y(1))",
			contains:    "return zero[T]()",
			notContains: "zero[func() T]()",
		},
		{
			name:        "enclosing type parameter spelled like the method's",
			decl:        "func keep[U any](c Cell[U]) U = c.Or(c.V, zero())",
			main:        "Println(keep(Cell(4)))",
			contains:    "return zero[U]()",
			notContains: "zero[func() U]()",
		},
		{
			name:        "package-level val receiver",
			decl:        "val origin = Cell(0)\n\nfunc g[T any](x T) T = origin.Or(x, zero())",
			main:        "Println(g(2.5))",
			contains:    "return zero[T]()",
			notContains: "zero[func() T]()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := newThunkSugarTranspiler().Transpile(decls+tt.decl+"\n\nfunc main() {\n    "+tt.main+"\n}", "")
			require.NoError(t, err)
			if tt.contains != "" {
				assert.Contains(t, out, tt.contains)
			}
			assert.NotContains(t, out, tt.notContains)
		})
	}
}

// TestByNameGenericCallUninferred pins GALA-E0067 for a call only a by-name
// slot's result could type when nothing binds that result's type parameter
// (#1477): it would be passed as a nil function.
func TestByNameGenericCallUninferred(t *testing.T) {
	const decls = `package main

struct Cell[T any](V T)

func (c Cell[T]) Lazy[U any](f func() U) U = f()

func (c Cell[T]) LazyS[U any](f Sendable[func() U]) U = f()

func (c Cell[T]) All[U any](fs ...func() U) U = fs[0]()

func (c Cell[T]) Fold[U any](z func() U, f func(U, int) U) U = f(z(), 1)

func (c Cell[T]) M3[U any, V any](g func(U) V, a U, b func() V) V = b()

func (c Cell[T]) zeroM[V any]() V {
    var z V
    z
}

func zero[V any]() V {
    var z V
    z
}

`
	tests := []struct {
		name string
		src  string
	}{
		{name: "beside an untyped lambda lowered while U was open", src: "func main() {\n    val x any = 5\n    Println(s\"${Cell(1).M3((y) => y, x, zero())}\")\n}"},
		{name: "beside a parenthesized untyped lambda", src: "func main() {\n    Println(s\"${Cell(1).Fold(zero(), ((a, x) => a))}\")\n}"},
		{name: "beside an untyped lambda", src: "func main() {\n    Println(s\"${Cell(1).Fold(zero(), (a, x) => a)}\")\n}"},
		{name: "a generic method call on a parameter", src: "func show(c Cell[int]) string = s\"${Cell(1).Lazy(c.zeroM())}\"\n\nfunc main() {\n    Println(show(Cell(2)))\n}"},
		{name: "a generic method call", src: "func main() {\n    Println(s\"${Cell(1).Lazy(Cell(2).zeroM())}\")\n}"},
		{name: "a receiver spelling the method's type parameter", src: "func show[U any](c Cell[U]) string = s\"${c.Lazy(zero())}\"\n\nfunc main() {\n    Println(show(Cell(1)))\n}"},
		{name: "variadic", src: "func main() {\n    Println(s\"${Cell(1).All(zero())}\")\n}"},
		{name: "through Sendable", src: "func main() {\n    Println(s\"${Cell(1).LazyS(zero())}\")\n}"},
		{name: "in generic code", src: "func (c Cell[T]) Show() string = s\"${c.Lazy(zero())}\"\n\nfunc main() {\n    Println(Cell(1).Show())\n}"},
		{name: "on a concrete receiver", src: "func main() {\n    Println(s\"${Cell(1).Lazy(zero())}\")\n}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newThunkSugarTranspiler().Transpile(decls+tt.src, "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0067")
		})
	}
}

// TestByNameGenericCallBuildingAFunction pins that a generic call whose value
// is a function it builds (`func() V`), not one of its type parameters, is
// passed as before where nothing binds the slot's type parameter: it is no
// nil function, so no GALA-E0067.
func TestByNameGenericCallBuildingAFunction(t *testing.T) {
	const src = `package main

struct Cell[T any](V T)

func (c Cell[T]) Lazy[U any](f func() U) U = f()

func mk[V any]() func() V = () => {
    var z V
    z
}

func main() {
    Println(Cell(1).Lazy(mk()))
}`
	out, err := newThunkSugarTranspiler().Transpile(src, "")
	require.NoError(t, err)
	assert.Contains(t, mainBodyOf(t, out), "mk[any]()")
}

// TestByNameGenericCallOtherBinder pins that no GALA-E0067 is reported for a
// by-name slot's type parameter another argument binds, and that the call is
// lowered against that binding (#1510): a typed lambda, an `any` value, an
// untyped lambda whose parameters its slot types, a call holding a
// placeholder of its own, also ahead of a parameter left to its default and
// beside a receiver spelling the method's type parameter.
func TestByNameGenericCallOtherBinder(t *testing.T) {
	const decls = `package main

struct Cell[T any](V T)

func (c Cell[T]) Or[U any](a U, b func() U) U = b()

func (c Cell[T]) Fold[U any](z func() U, f func(U, int) U) U = f(z(), 1)

func (c Cell[T]) OrD[U any](a U, b func() U, n int = 0) U = b()

func (c Cell[T]) FoldD[U any](z func() U, f func(U, int) U, n int = 0) U = f(z(), 1)

func (c Cell[T]) Map1[U any](z func() U, f func(int) U) U = f(1)

func (c Cell[T]) Ap[U any](z func() U, f func(U) U) U = f(z())

func adder(f func(int) int) func(int) int = f

func zero[V any]() V {
    var z V
    z
}

`
	tests := []struct {
		name        string
		decl        string
		main        string
		contains    string
		notContains string
	}{
		{name: "an any-typed argument", main: "val x any = 5\n    Println(Cell(1).Or(x, zero()))", contains: "return zero[any]()"},
		{name: "a typed lambda", main: "Println(Cell(1).Fold(zero(), (a int, x int) => a + x))", contains: "return zero[int]()"},
		{name: "an any-typed argument before a default", main: "val x any = 5\n    Println(Cell(1).OrD(x, zero()))", contains: "return zero[any]()"},
		{name: "a typed lambda before a default", main: "Println(Cell(1).FoldD(zero(), (a int, x int) => a + x))", contains: "return zero[int]()"},
		{name: "an untyped lambda its slot types", main: "Println(Cell(1).Map1(zero(), (x) => x + 1))", contains: "return zero[int]()"},
		{name: "a call holding its own placeholder", main: "Println(Cell(1).Ap(zero(), adder(_ + 1)))", contains: "return zero[int]()"},
		{name: "a parenthesized call holding its own placeholder", main: "Println(Cell(1).Ap(zero(), (adder(_ + 1))))", contains: "return zero[int]()"},
		{name: "a parenthesized untyped lambda its slot types", main: "Println(Cell(1).Map1(zero(), ((x) => x + 1)))", contains: "return zero[int]()"},
		{
			name:        "a respelled receiver and an any-typed argument",
			decl:        "func respelled[U any](c Cell[U], x any) any = c.Or(x, zero())\n\n",
			main:        "Println(respelled(Cell(3), 5))",
			contains:    "return zero[any]()",
			notContains: "zero[func() any]()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := newThunkSugarTranspiler().Transpile(decls+tt.decl+"func main() {\n    "+tt.main+"\n}", "")
			require.NoError(t, err)
			if tt.decl != "" {
				assert.Contains(t, out, tt.contains)
			} else {
				assert.Contains(t, mainBodyOf(t, out), tt.contains)
			}
			if tt.notContains != "" {
				assert.NotContains(t, out, tt.notContains)
			}
		})
	}
}

// TestByNameGenericCallUninferredHintKeepsReceiverArgs pins that GALA-E0067's
// suggested annotation names the type arguments the receiver passes, also
// when one is spelled like the method's own type parameter: under a `Box[U]`
// receiver, `Make[U]`'s `Pair[T, U]` is `Pair[U, int]`, not `Pair[int, int]`.
func TestByNameGenericCallUninferredHintKeepsReceiverArgs(t *testing.T) {
	const decls = `package main

struct Pair[A any, B any](a A, b B)

struct Box[T any](v T)

func (b Box[T]) Make[U any](d func() U) Pair[T, U] = Pair(b.v, d())

func zero[A any]() A {
    var z A
    z
}

`
	tests := []struct {
		name string
		src  string
		want string
	}{
		{name: "receiver argument spelled like the method's", src: "func f[U any](x Box[U]) = Println(x.Make(zero()).a)", want: "`val x Pair[U, int] = x.Make(...)`"},
		{name: "receiver argument spelled apart", src: "func f[W any](x Box[W]) = Println(x.Make(zero()).a)", want: "`val x Pair[W, int] = x.Make(...)`"},
		{name: "concrete receiver", src: "func f(x Box[string]) = Println(x.Make(zero()).a)", want: "`val x Pair[string, int] = x.Make(...)`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newThunkSugarTranspiler().Transpile(decls+tt.src+"\n\nfunc main() {\n    f(Box(\"a\"))\n}\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0067")
			assert.Contains(t, err.Error(), tt.want)
		})
	}
}
