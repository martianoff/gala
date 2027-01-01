package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOwnTypeNamedLikeTypeParam pins that a package's type named like a type
// parameter of its own generic types is told from it: in a method whose
// receiver names the parameter differently, and in a default an importer
// leaves out (#1930).
func TestOwnTypeNamedLikeTypeParam(t *testing.T) {
	const decls = `package main

struct T(N int)

struct Box[T any](V T)

func mk(n int) T = T(n)

func (b Box[E]) Raw() T = T(4)

func (b Box[E]) Opt() Option[T] = Some(T(5))

func (b Box[E]) With[U any](f func(T, E) U) U = f(T(6), b.V)
`
	const lib = `package lib

struct T(N int)

struct Slot[T any](V T, O Option[T] = None[T]())

func (s Slot[T]) Or(o Option[T] = None[T]()) Option[T] = o.OrElse(Some(s.V))

func Keep[T any](v T, o Option[T] = None[T]()) Option[T] = o.OrElse(Some(v))

struct Cell[Fn any](V Fn)

func Fn(n int) int = n * 2

func (c Cell[A]) Two(n int = Fn(3)) int = n

val Lim = 10

struct Page[Lim any](V Lim)

func (p Page[A]) Size(n int = Lim) int = n

func (s Slot[_]) Blank(o Option[T] = None[T]()) string = s"$o"

func (p Page[_]) Rest(n int = Lim) int = n

struct Two[A any, B any](L A, R B)

struct B(N int)

func (t Two[A, _]) Right(o Option[B] = None[B](), l Option[A] = None[A]()) string = s"$o $l"
`
	tests := []struct {
		name, main string
		want       []string
	}{
		{"a renamed receiver's result in a lambda", decls + `
func main() {
    val f = () => Box("abc").Raw()
    Println(f().N)
}`, []string{"func() T {"}},
		{"a renamed receiver's callback parameters", decls + `
func main() = Println(Box("a").With((x, e) => s"$e${x.N}"))`, []string{"func(x T, e string) string"}},
		{"branches of the type from a method and from a function", decls + `
func main() {
    val t = if (Box(1).V > 0) Box("a").Raw() else mk(3)
    val o = if (t.N > 0) Box("a").Opt() else Some(mk(1))
    Println(t == T(4), o)
}`, []string{"std.Option[T]"}},
		{"a renamed receiver's default means the package's names", `package main

import "example.com/own/lib"

func main() = Println(lib.Cell(1).Two(), lib.Page("a").Size())`, []string{".Two(lib.Fn(3))", ".Size(lib.Lim.Get())"}},
		{"a blank receiver's default means the package's names", `package main

import "example.com/own/lib"

func main() = Println(lib.Slot("a").Blank(), lib.Page("a").Rest(), lib.Two(1, "r").Right())`,
			[]string{".Blank(std.None[lib.T]{}", ".Rest(lib.Lim.Get())", ".Right(std.None[lib.B]{}.Apply(), std.None[int]{}"}},
		{"a blank receiver's result", decls + `
func (b Box[_]) Blank() T = T(7)

func main() {
    val f = () => Box("abc").Blank()
    Println(f().N)
}`, []string{"func() T {"}},
		{"typed patterns beside a type named like a type parameter", `package main

struct B(N int)

struct Fault(S string)

func (f Fault) Error() string = f.S

func open(v any) any = v match {
    case x: Tuple[int, int] => x.V1
    case x: Tuple[string, int] => x.V1
    case _ => nil
}

func fault(v any) error = v match {
    case x: Tuple[Fault, int] => x.V1
    case _ => nil
}

func main() = Println(open((1, 2)), open(("a", 2)), open(3), fault((Fault("x"), 1)), B(1))`, []string{"return nil"}},
		{"typed patterns under any and an interface", `package main

struct Bag[E any](V E)

struct Fault(S string)

func (f Fault) Error() string = f.S

func open(v any) any = v match {
    case b: Bag[int] => b.V
    case b: Option[string] => b.Get()
    case _ => nil
}

func fault(v any) error = v match {
    case b: Bag[Fault] => b.V
    case _ => nil
}

func main() = Println(open(Bag(1)), open(Some("a")), open(2), fault(Bag(Fault("x"))))`, []string{"return nil"}},
		{"a type of the package's .go file named like it", `package main

struct Pair[G any](V G)

func (p Pair[H]) Raw() G = G(N = 4)

func main() {
    val f = () => Pair("a").Raw()
    val g = if (f().N > 0) Pair(1).Raw() else G(N = 1)
    Println(f().N, g.N)
}`, []string{"func() G {"}},
		{"a default an importer leaves out", `package main

import "example.com/own/lib"

func main() = Println(lib.Slot("abc").O, lib.Slot(1).Or(), lib.Keep(true), lib.Keep(lib.T(1)))`,
			[]string{"std.None[string]{}", "std.None[int]{}", "std.None[bool]{}", "std.None[lib.T]{}"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := transpileInModule(t, map[string]string{
				"go.mod":       "module example.com/own\n\ngo 1.25\n",
				"gala.mod":     "module example.com/own\n",
				"lib/lib.gala": lib,
				"g.go":         "package main\n\ntype G struct{ N int }\n",
				"main.gala":    tt.main + "\n",
			}, "main.gala")
			require.NoError(t, err)
			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}
		})
	}
}
