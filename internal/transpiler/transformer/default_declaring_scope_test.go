package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefaultMeansItsDeclaringScope pins that a default argument's names mean
// what they mean where it is declared, whatever the code that leaves the
// argument out declares under them: a package-level name (#1914), a local, or
// a type a block declares (#1932).
func TestDefaultMeansItsDeclaringScope(t *testing.T) {
	const lib = `package lib

import "strings"

struct Point(X int)

type Unit Point

val base = 3

val Base = 4

func limit() int = 5

func Limit() int = 6

func Up(s string = strings.ToUpper("a")) string = s

func Exported(n int = Limit() + Base) int = n

func Typed(p Point = Point(1), u Unit = Unit(2)) int = p.X + u.X

func Nested(n int = Exported()) int = n

func For[T any](v T, p Point = Point(3)) int = p.X

func Out(n int = For(Point(2))) int = n

func Step(k int = Base) int = k + 1

func Chain(n int = Step()) int = n

func Pick[T any](a T, b T = a, f func(T) T = (x) => x) T = f(b)

func Or[T any](v T, o Option[T] = None[T]()) Option[T] = o.OrElse(Some(v))

struct Box[T any](V T, O Option[T] = None[T]())

func (b Box[T]) Or(o Option[T] = None[T]()) Option[T] = o.OrElse(Some(b.V))

func Newtype() string {
    type Point int
    val p Point = 3
    s"${Pick(p)} ${Or(p)} ${Box(p).Or()} ${For(p)}"
}

func Own(f func(int) string = (n) => {
    type Point struct {
        N int
    }
    val p = Or(Point(N = n)).Get()
    s"${p.N}"
}) string = f(3)
`
	const native = `package main

type Native struct{ N int }

type Num int

type Gen[T any] struct{ V T }
`
	tests := []struct {
		name, main   string
		want, reject []string
	}{
		{"another package's names, the caller's under them", `import "example.com/def/lib"

var Limit = 10
val Base = "b"

struct Point(S string)

func main() {
    Println(lib.Exported(), lib.Typed(), lib.Nested(), lib.Up(), Limit, Base, Point("s"))
}`, []string{"lib.Exported(lib.Limit()+lib.Base.Get())", "lib.Typed(lib.Point{"}, nil},
		{"another package's names, the caller's locals and local types", `import "example.com/def/lib"

func main() {
    type Point struct {
        S string
    }
    val Limit = 1
    Println(lib.Exported(), lib.Typed(), Point(S = "s"), Limit)
}`, []string{"lib.Exported(lib.Limit()", "lib.Typed(lib.Point{"}, nil},
		{"a type of the package's .go file", `func f(n Native = Native(N = 1), m Num = Num(2)) int = n.N + int(m)

func main() {
    type Native struct {
        S string
    }
    type Num string
    val x Num = "x"
    Println(f(), Native(S = "s"), x)
}`, []string{"_gala_default_Native_", "_gala_default_Num_"}, nil},
		{"a dot-imported type", `import . "example.com/def/lib"

func f(p Point = Point(3)) int = p.X

func main() {
    type Point struct {
        S string
    }
    Println(f(), Point(S = "s"))
}`, []string{"_gala_default_Point_", "= Point\n"}, nil},
		{"a generic type and a sealed case", `struct Pair[A any, B comparable](L A, R B)

sealed type Mode {
    case Fast()
    case Slow(By int)
}

func f(p Pair[int, string] = Pair(1, "r"), m Mode = Slow(2)) string = s"${p.L} $m"

func main() {
    type Pair struct {
        S string
    }
    type Slow int
    val s Slow = 1
    Println(f(), Pair(S = "s"), s)
}`, []string{"_gala_default_Slow_"}, nil},
		{"a local val named like the type", `struct Point(X int)

func f(p Point = Point(3)) int = p.X

func main() {
    val Point = 1
    Println(f(), Point)
}`, []string{"_gala_default_Point_"}, nil},
		{"a local type named like the function", `func Limit() int = 3

func f(n int = Limit()) int = n

func main() {
    type Limit string
    val s Limit = "s"
    Println(f(), s)
}`, []string{"_gala_default_Limit_"}, nil},
		{"a local type as the type argument", `struct Point(X int)

func f[T any](v T, o Option[T] = None[T]()) Option[T] = o.OrElse(Some(v))

func main() {
    type Point struct {
        S string
    }
    val p = f(Point(S = "s"))
    Println(p.Map((x) => x.S))
}`, []string{"std.None[Point]{}"}, []string{"_gala_default_"}},
		{"an outer block's local type", `struct Point(X int)

func f(p Point = Point(3)) int = p.X

func main() {
    type Point struct {
        S string
    }
    val g func() string = () => {
        type Point struct {
            B bool
        }
        s"${f()} ${Point(B = true)}"
    }
    Println(g(), f(), Point(S = "s"))
}`, []string{"_gala_default_Point_"}, nil},
		{"a local type as the type argument beside the package's in the default", `struct Point(X int)

func origin() Point = Point(7)

func f[T any](v T, p Point = Point(3), n int = origin().X, o Option[T] = None[T]()) string = s"$v ${p.X} $n $o"

func main() {
    type Point struct {
        S string
    }
    Println(f(Point(S = "s")))
}`, []string{"_gala_default_Point_", "origin().X.Get()", "std.None[Point]{}"}, []string{"_gala_local_"}},
		{"a var named like another package's type argument", `import "example.com/def/lib"

var Point = 3

func f[T any](v T, n int = Point) int = n

func main() {
    var Point = 100
    Println(f(lib.Point(1)), Point)
}`, []string{"_gala_default_Point_"}, nil},
		{"a local type named like the type parameter", `struct Holder[T any](V T, O Option[T] = None[T]())

func (h Holder[T]) Or(o Option[T] = None[T]()) Option[T] = o.OrElse(Some(h.V))

func pair[A any, B any](a A, b B, o Option[B] = None[B]()) Option[B] = o

func main() {
    type T struct {
        S string
    }
    type B struct {
        S string
    }
    Println(Holder(T(S = "a")).Or(), pair(B(S = "b"), 1))
}`, []string{"std.None[T]{}", "std.None[int]{}"}, []string{"_gala_"}},
		{"a parameter and a lambda parameter named like the local type", `func pick[T any](node T, other T = node) T = other

func app[T any](v T, g func(T) T = (item) => item) T = g(v)

func main() {
    type node struct {
        S string
    }
    type item struct {
        S string
    }
    Println(pick(node(S = "a")).S, app(item(S = "b")).S)
}`, nil, []string{"_gala_"}},
		{"another package's default for a local type of its type's name", `import "example.com/def/lib"

func main() {
    type Point struct {
        S string
    }
    Println(lib.For(Point(S = "s")), lib.For(lib.Point(1)), lib.Out())
}`, []string{"lib.For(Point{", "lib.Point{"}, []string{"_gala_"}},
		{"a default that calls a generic function with a default", `struct Plain(N int)

func mk[T any](v T, q int = Plain(1).N) int = q

func out(p int = mk(Plain(2))) int = p

func main() {
    type Plain struct {
        N int
    }
    Println(out(), Plain(N = 9).N)
}`, []string{"_gala_default_Plain_"}, nil},
		{"a dot-imported default's package val", `import . "example.com/def/lib"

func main() = Println(Chain())`, []string{"Chain("}, []string{"_gala_"}},
		{"a local type of an int, dot-imported", `import . "example.com/def/lib"

func main() {
    type Point int
    val p Point = 3
    Println(Pick(p), Or(p), Box(p).Or(), For(p))
}`, []string{"std.None[Point]{}"}, []string{"_gala_local_"}},
		{"a local type named like a type of the package's .go file", `func or[T any](v T, o Option[T] = None[T]()) Option[T] = o.OrElse(Some(v))

func nat(n Native = Native(N = 4)) int = n.N

func main() {
    type Native struct {
        S string
    }
    Println(or(Native(S = "s")).Map((x) => x.S), nat())
}`, []string{"std.None[Native]{}", "_gala_default_Native_"}, []string{"_gala_local_"}},
		{"a type a lambda default declares", `func g(f func(int) string = (n) => {
    type Row struct {
        N int
    }
    val r = Row(N = n)
    s"${r.N}"
}) string = f(3)

func main() {
    type Row struct {
        S string
    }
    Println(g(), Row(S = "s").S)
}`, nil, []string{"_gala_"}},
		{"a type a lambda default declares over the package's", `struct Row(X int)

func g(f func(int) string = (n) => {
    type Row struct {
        N int
    }
    val r = Row(N = n)
    s"${r.N}"
}) string = f(3)

func main() {
    type Row struct {
        S string
    }
    Println(g(), Row(S = "s").S)
}`, nil, []string{"_gala_"}},
		{"a type another package's lambda default declares", `import "example.com/def/lib"

func main() {
    type Point struct {
        S string
    }
    Println(lib.Own(), Point(S = "s").S)
}`, []string{"None[Point]{}"}, []string{"_gala_"}},
		{"a lambda default's own type as the type argument", `func or[T any](v T, o Option[T] = None[T]()) Option[T] = o.OrElse(Some(v))

func pick[T any](v T, f func(T) T = (x) => x) T = f(v)

func g(f func() string = () => {
    type Q struct {
        S string
    }
    s"${or(Q(S = "a")).Get().S}${pick(Q(S = "b")).S}"
}) string = f()

func main() = Println(g())`, []string{"std.None[Q]{}"}, []string{"_gala_"}},
		{"a lambda default's own type and the caller's, each as the type argument", `struct Q(X int)

func or[T any](v T, o Option[T] = None[T]()) Option[T] = o.OrElse(Some(v))

func pick[T any](v T, f func(T) T = (x) => x) T = f(v)

func g(f func() string = () => {
    type Q struct {
        S string
    }
    s"${or(Q(S = "a")).Get().S}${pick(Q(S = "b")).S}"
}) string = f()

func main() {
    type Q struct {
        B bool
    }
    Println(g(), or(Q(B = true)).Map((q) => q.B))
}`, []string{"std.None[Q]{}"}, []string{"_gala_"}},
		{"no local of the name", `struct Point(X int)

func f(p Point = Point(3)) int = p.X

func main() = Println(f())`, []string{"f(Point{"}, []string{"_gala_default_"}},
	}
	module := func(main string) map[string]string {
		return map[string]string{
			"go.mod":       "module example.com/def\n\ngo 1.25\n",
			"gala.mod":     "module example.com/def\n",
			"lib/lib.gala": lib,
			"native.go":    native,
			"main.gala":    "package main\n\n" + main + "\n",
		}
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := transpileInModule(t, module(tt.main), "main.gala")
			require.NoError(t, err)
			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}
			for _, not := range tt.reject {
				assert.NotContains(t, got, not)
			}
		})
	}

	// Inside the package that declares the type.
	got, err := transpileInModule(t, module("func main() = Println(1)"), "lib/lib.gala")
	require.NoError(t, err)
	assert.Contains(t, got, "std.None[Point]{}")
	assert.NotContains(t, got, "_gala_local_")

	// A generic Go type's constraints are not known, so no alias is made.
	_, err = transpileInModule(t, module(`func f(p Gen[int] = Gen[int](V = 3)) int = p.V

func main() {
    val Gen = 1
    Println(f(), Gen)
}`), "main.gala")
	require.ErrorContains(t, err, "rename the local")
}
