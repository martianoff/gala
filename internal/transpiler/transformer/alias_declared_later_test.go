package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAliasDeclaredLater pins that a declaration sees an alias the file
// declares further down as it sees one declared above it (#1661): a field
// read through it is unwrapped, a match on a sealed type's alias covers its
// cases with no default, `==` on a sealed value whose case field is such an
// alias of a function type is GALA-E0084 as with the alias above, and a type
// parameter of a declaration is not cut short by a forward alias that names
// another forward alias of the type parameter's name.
func TestAliasDeclaredLater(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"a field read through the alias", `package main

func get(w Wrapper) int = w.Value

func main() {
    Println(get(Wrapper(1)))
}

type Wrapper Box

type Box struct {
    Value int
}
`, "return w.Value.Get()"},
		{"a match on a sealed type's alias", `package main

func describe(f Figure) string = f match {
    case Circle(r) => s"c $r"
    case Square(x) => s"s $x"
}

func main() {
    Println(describe(Figure(Square(2.0))))
}

type Figure Shape

sealed type Shape {
    case Circle(R float64)
    case Square(S float64)
}
`, "func describe(f Figure) string"},
		{"a forward chain through a type parameter's name", `package main

func eqW[T2 any](a W, b W, t T2) bool = a == b

func main() {
    Println(eqW(W(1), W(1), "x"))
}

type W T2

type T2 int
`, "func eqW[T2 any](a W, b W, t T2) bool"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, tt.src)
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
	t.Run("== on a sealed value with a forward function alias field", func(t *testing.T) {
		_, err := transpileForVoidPlaceholder(t, `package main

type Handler func(int) int

sealed type Ev {
    case Got(h Fn)
    case Nothing()
}

func main() {
    val f Fn = (x int) => x + 1
    val e Ev = Got(f)
    Println(e == Nothing())
}

type Fn Handler
`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GALA-E0084")
	})
}
