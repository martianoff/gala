package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestForeignDefaultReadsItsOwnPackage pins that a name in another package's
// default argument means that package's declaration, whatever the calling
// package declares under it (#1914).
func TestForeignDefaultReadsItsOwnPackage(t *testing.T) {
	const lib = `package lib

val Base = 3

func Limit() int = 5

func Run(n int = Limit()) int = n

func Reads(n int = Base) int = n

func Nested(n int = Run()) int = n

func Lambda(f func(int) int = (x) => x + Limit()) int = f(1)

struct Conf(N int = Limit())

func (c Conf) Plus(n int = Limit() + c.N) int = n
`
	const calls = `

func main() = Println(lib.Run(), lib.Reads(), lib.Nested(), lib.Lambda(), lib.Conf().Plus())
`
	want := []string{"lib.Run(lib.Limit())", "lib.Reads(lib.Base.Get())", "lib.Nested(lib.Run(lib.Limit()))", "x + lib.Limit()", ".Plus(lib.Limit() + "}
	for name, decls := range map[string]string{
		"none":          "",
		"a var":         "var Limit = 10",
		"a val":         `val Limit = "l"`,
		"a func value":  "val Limit = (s string) => s",
		"a function":    "func Limit(s string) string = s\n\nfunc Base() int = 1",
		"a type":        "struct Limit(S string)\n\nstruct Base(S string)",
		"every callee":  "var Limit = 1\n\nval Run = 2\n\nvar Base = \"b\"",
		"an alias type": "type Limit int\n\ntype Base string",
	} {
		t.Run(name, func(t *testing.T) {
			got, err := transpileInModule(t, map[string]string{
				"go.mod":       "module example.com/def\n\ngo 1.25\n",
				"gala.mod":     "module example.com/def\n",
				"lib/lib.gala": lib,
				"main.gala":    "package main\n\nimport \"example.com/def/lib\"\n\n" + decls + calls,
			}, "main.gala")
			require.NoError(t, err)
			for _, w := range want {
				assert.Contains(t, got, w)
			}
		})
	}
}
