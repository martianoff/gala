package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestForeignTypeNamedLikeTypeParam pins that another package's type spelled
// like a type parameter is that type (#1922): units.T in a method of Box[T] is
// not replaced by Box's type argument, nor does it bind it. Where the result
// is compared, == calls the type's own Equal only when it is known to be one.
func TestForeignTypeNamedLikeTypeParam(t *testing.T) {
	const units = `package units

struct T(N int, Note string)

func (t T) Equal(o T) bool = t.N == o.N

type A int

type F float64

opaque type O int

type I interface {
    Label() string
}
`
	const boxes = `package boxes

import "example.com/named/units"

struct Box[T any](V T)

func (b Box[T]) Tag(note string) units.T = units.T(1, note)

struct Two[A any, O any](V A, W O)

func (w Two[A, O]) Alias() units.A = 1
func (w Two[A, O]) Opaque() units.O = units.O(2)

func Second[I any](i units.I, v I) I = v

func PtrOf[T any](p *units.T, v T) T = v
func Fn[T any](f func(int) units.T, v T) T = v
func Many[T any](xs []units.T, m map[string]units.T, v T) T = v
func Const[F any](v F, x units.F) F = v

struct Ph[T any](U units.T)

struct Lab[T any](U *units.T, V T)

val Shared = Box(3).Tag("shared")
`
	// A type parameter of an alias, too, is its own name beside the package's
	// T, in the package and for its importers.
	const lib = `package lib

struct T(N int)

struct Box[T any](V T)

type Alias[T any] Box[T]

type Opt[T any] Option[T]

type Fn[T any] func(T) T

func AliasOf[X any](v X) Alias[X] = Box(v)

func MkA[T any](v T) Alias[T] = Box(v)

func SomeOf[T any](v T) Opt[T] = Some(v)

func callLater(f Later[int]) string {
    val g = () => f(3)
    g()
}

type Later[T any] func(T) string

func (b Box[E]) Raw() Native = MkNative(4)

struct Cell[Native any](V Native)

func (c Cell[E]) Own() Native = MkNative(5)

func ownRaw() int {
    val f = () => Cell("abc").Own()
    f().N
}
`
	tests := []struct {
		name, main string
		want       []string
	}{
		{"a consumer that does not import the type's package", `import "example.com/named/boxes"

func main() {
    val b = boxes.Box(3)
    Println(b.Tag("a") == b.Tag("b"))
}`, []string{`.Tag("a").Equal(`}},
		{"a package-level val inferred from such a method", `import "example.com/named/boxes"

val tag = boxes.Box(3).Tag("own")

func main() = Println(tag == boxes.Shared)`, []string{`tag.Get().Equal(`}},
		{"the type's package under another name", `import (
    "example.com/named/boxes"
    un "example.com/named/units"
)

struct Local[T any](V T)

func (l Local[T]) Tag() un.T = un.T(1, "l")

func main() = Println(Local("x").Tag() == un.T(1, "m"), boxes.Box(3).Tag("a") == un.T(1, "n"))`,
			[]string{`.Tag().Equal(`, `.Tag("a").Equal(`}},
		{"the type's package dot-imported", `import . "example.com/named/units"

struct Local[X any](V X)

func (l Local[X]) Tag() T = T(1, "l")

func main() = Println(Local("x").Tag() == T(1, "m"))`, []string{`.Tag().Equal(`}},
		{"an alias and an opaque type", `import "example.com/named/boxes"

func alias(s string) string = s

func main() {
    val w = boxes.Two("a", "b")
    val f = () => w.Alias()
    val g = () => w.Opaque()
    Println(f(), g())
}`, []string{"func() units.A", "func() units.O"}},
		{"an interface beside an argument that binds the parameter", `import "example.com/named/boxes"

struct Named(S string)

func (n Named) Label() string = n.S

func main() {
    val f = () => boxes.Second(Named("n"), 4)
    Println(f() + 1)
}`, []string{"func() int"}},
		{"types built from the type", `import (
    "example.com/named/boxes"
    "example.com/named/units"
)

func mk(n int) units.T = units.T(n, "mk")

func main() {
    var u = units.T(1, "a")
    val r = boxes.PtrOf(&u, units.T(1, "b"))
    val f = () => boxes.Fn(mk, 41)
    val g = () => boxes.PtrOf(&u, "abc")
    val l = boxes.Lab(&u, "abc")
    val m = () => boxes.Many(nil, nil, 2.5)
    Println(r == units.T(1, "c"), f(), g(), l.V.Size(), m())
}`, []string{"r.Equal(", "func() int", "func() string", "func() float64"}},
		{"a constant for the type beside one for the parameter", `import "example.com/named/boxes"

func main() {
    val f = () => boxes.Const(1, 2.5)
    Println(f())
}`, []string{"func() int"}},
		{"a generic alias beside a type named like its parameter", `import "example.com/named/lib"

func main() {
    val x = lib.AliasOf("s")
    val f = () => x.V
    val a lib.Alias[int] = lib.Box(3)
    val o = () => lib.SomeOf(2.5)
    val call lib.Fn[int] = (n) => n + 1
    val g = () => call(2)
    Println(f().Size(), a.V + 1, o(), g())
}`, []string{"func() string", "func() lib.Opt[float64]", "func() int"}},
		{"a Go type", `import "testing"

struct Box[T any](V T)

func (b Box[T]) Check(f func(*testing.T)) int = 1

func main() = Println(Box(3).Check((t) => t.Log("x")))`, []string{"func(t *testing.T)"}},
		{"this package's own type", `struct T(N int, Note string)

func (t T) Equal(o T) bool = t.N == o.N

struct Box[A any](V A)

func (b Box[A]) Tag(note string) T = T(1, note)

func wrap[T any](v T) string {
    val b = Box(v)
    s"${b.Tag("a") == b.Tag("b")}"
}

func main() = Println(Box(3).Tag("a") == Box(3).Tag("b"), wrap(1))`, []string{`.Tag("a").Equal(`}},
	}
	module := func(main string) map[string]string {
		return map[string]string{
			"go.mod":           "module example.com/named\n\ngo 1.25\n",
			"gala.mod":         "module example.com/named\n",
			"units/units.gala": units,
			"boxes/boxes.gala": boxes,
			"lib/lib.gala":     lib,
			"lib/native.go":    "package lib\n\ntype Native struct{ N int }\n\nfunc MkNative(n int) Native { return Native{n} }\n",
			"main.gala":        "package main\n\n" + main + "\n",
		}
	}
	for _, file := range []string{"units/units.gala", "boxes/boxes.gala", "lib/lib.gala"} {
		got, err := transpileInModule(t, module("func main() {}"), file)
		require.NoError(t, err, file)
		if file == "lib/lib.gala" {
			// A function alias declared further down, and a type of the
			// package's own .go file.
			assert.Contains(t, got, "g = func() string")
			assert.Contains(t, got, "f = func() Native")
		}
	}
	// A type parameter no argument determines stays undetermined: units.T for
	// the field does not bind Ph's T, as it would not bind an X.
	_, err := transpileInModule(t, module(`import (
    "example.com/named/boxes"
    "example.com/named/units"
)

func main() = Println(boxes.Ph(units.T(3, "")).U.N)`), "main.gala")
	require.ErrorContains(t, err, "GALA-E0067")
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := transpileInModule(t, module(tt.main), "main.gala")
			require.NoError(t, err)
			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}
		})
	}
}
