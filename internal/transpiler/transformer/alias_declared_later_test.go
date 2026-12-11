package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAliasDeclaredLater pins that a function sees an alias the file declares
// further down as it sees one declared above it: a field read through it is
// unwrapped (`x.Value.Get()`, a lambda returning it typed `int`), and a match
// on a sealed type's alias covers its cases with no default (#1661).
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
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, tt.src)
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
