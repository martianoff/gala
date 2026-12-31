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

val Shared = Box(3).Tag("shared")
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
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := transpileInModule(t, map[string]string{
				"go.mod":           "module example.com/named\n\ngo 1.25\n",
				"gala.mod":         "module example.com/named\n",
				"units/units.gala": units,
				"boxes/boxes.gala": boxes,
				"main.gala":        "package main\n\n" + tt.main + "\n",
			}, "main.gala")
			require.NoError(t, err)
			for _, want := range tt.want {
				assert.Contains(t, got, want)
			}
		})
	}
}
