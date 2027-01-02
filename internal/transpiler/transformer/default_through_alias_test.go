package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefaultThroughOwnAlias pins that another package's default builds a
// value through that package's alias by field name, as it does in the package
// itself, whatever the caller declares under the alias's name (#1945).
func TestDefaultThroughOwnAlias(t *testing.T) {
	const lib = `package lib

struct Point(X int, Y int = 7)

type Unit Point

type Step Unit

struct Pair[A any, B any](L A, R B)

type Ints Pair[int, int]

func F(u Unit = Unit(X = 2)) int = u.X + u.Y

func G(u Unit = Unit(3)) int = u.X

func Chain(u Step = Step(X = 4, Y = 5)) int = u.X + u.Y

func Both(p Ints = Ints(L = 1, R = 2)) int = p.L + p.R

func Nested(n int = F()) int = n

struct Holder(U Unit = Unit(X = 6))

func (h Holder) With(u Unit = Unit(X = h.U.X + 1)) int = u.X
`
	const calls = `F(), lib.G(), lib.Chain(), lib.Both(), lib.Nested(), lib.Holder().U.X, lib.Holder().With()`
	for name, main := range map[string]string{
		"no such alias in the caller": "import \"example.com/def/lib\"\n\nfunc main() = Println(lib." + calls + ")",
		"the caller's alias of the name": `import "example.com/def/lib"

struct Other(Q int)

type Unit Other

type Step int

func main() = Println(lib.` + calls + `, Unit(Q = 1).Q)`,
		"a dot import": "import . \"example.com/def/lib\"\n\nfunc main() = Println(F(), G(), Chain(), Both(), Nested(), Holder().U.X, Holder().With())",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := transpileInModule(t, map[string]string{
				"go.mod":       "module example.com/def\n\ngo 1.25\n",
				"gala.mod":     "module example.com/def\n",
				"lib/lib.gala": lib,
				"main.gala":    "package main\n\n" + main + "\n",
			}, "main.gala")
			require.NoError(t, err)
			assert.Contains(t, got, "X: std.NewImmutable(2)")
		})
	}
}
