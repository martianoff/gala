package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goAliasLib declares Go aliases of struct instances and a function taking
// a lambda over an instance whose type argument is an anonymous struct.
const goAliasLib = `package lib

type Box[T any] struct{ V T }

type IntBox = Box[int]

type GBox[T any] = Box[T]

type Plain struct{ N int }

type PlainAlias = Plain

func TakeS(f func(*Box[struct{}]) int) int { return f(&Box[struct{}]{}) }
`

// A Go alias of a struct, generic instance or not, is constructed
// positionally as the struct it names: `IntBox(4)` is the literal
// `IntBox{V: 4}`, not a conversion of 4, which Go rejects (#1456).
func TestGoAliasStructPositionalCtor(t *testing.T) {
	goCode, err := transpileInModule(t, map[string]string{
		"go.mod":     "module example.com/goalias\n\ngo 1.25\n",
		"gala.mod":   "module example.com/goalias\n",
		"lib/lib.go": goAliasLib,
		"main.gala": "package main\n\nimport \"example.com/goalias/lib\"\n\n" +
			"func main() {\n    val a = lib.IntBox(4)\n    val g = lib.GBox[string](\"g\")\n    val p = lib.PlainAlias(6)\n" +
			"    Println(a.V, g.V, p.N)\n}\n",
	}, "main.gala")
	require.NoError(t, err)
	checkGeneratedGo(t, goCode)
	assert.Contains(t, goCode, "lib.IntBox{V: 4}")
	assert.Contains(t, goCode, `lib.GBox[string]{V: "g"}`)
	assert.Contains(t, goCode, "lib.PlainAlias{N: 6}")
}

// A value of the struct, or a pointer through an alias of a pointer, is
// converted as Go reads the call, never built field by field.
func TestGoAliasStructConversionKept(t *testing.T) {
	goCode, err := transpileInModule(t, map[string]string{
		"go.mod":     "module example.com/goalias\n\ngo 1.25\n",
		"gala.mod":   "module example.com/goalias\n",
		"lib/lib.go": goAliasLib + "\ntype PP = *Plain\n",
		"main.gala": "package main\n\nimport \"example.com/goalias/lib\"\n\n" +
			"func main() {\n    val p = lib.Plain{N: 1}\n    val q = lib.PlainAlias(p)\n    var v = lib.Plain{N: 2}\n" +
			"    val r = lib.PP(&v)\n    Println(q.N, r.N)\n}\n",
	}, "main.gala")
	require.NoError(t, err)
	checkGeneratedGo(t, goCode)
	assert.Contains(t, goCode, "lib.PlainAlias(p)")
	assert.Contains(t, goCode, "lib.PP(&v)")
}

// A lambda whose Go parameter type holds an anonymous struct
// (`*Box[struct{}]`) is GALA-E0090, which GALA cannot write, rather than Go
// written with the instance's type arguments dropped (`*lib.Box`, #1456).
func TestGoAnonymousStructTypeArgLambda(t *testing.T) {
	goCode, err := transpileInModule(t, map[string]string{
		"go.mod":     "module example.com/goalias\n\ngo 1.25\n",
		"gala.mod":   "module example.com/goalias\n",
		"lib/lib.go": goAliasLib,
		"main.gala": "package main\n\nimport \"example.com/goalias/lib\"\n\n" +
			"func main() {\n    Println(lib.TakeS((b) => 1))\n}\n",
	}, "main.gala")
	require.Error(t, err, "generated Go:\n%s", goCode)
	assert.Contains(t, err.Error(), "GALA-E0090")
	assert.Contains(t, err.Error(), "holds an anonymous Go struct type")
}
