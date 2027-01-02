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
	want := []string{"lib.Run(lib.Limit())", "lib.Reads(lib.Base.Get())", "lib.Nested(lib.Run(lib.Limit()))", "x + lib.Limit()", "lib.Limit() + _tmp_1.N.Get()"}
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

// TestForeignDefaultKeepsCallerScope pins what a default of another package
// still reads of the file it is lowered into: a dot-imported embed val, and
// the names the generated calls to fmt and utf8 must not take.
func TestForeignDefaultKeepsCallerScope(t *testing.T) {
	const lib = `package lib

import . "example.com/def/third"

embed val Text = "t.txt"

func Size(n int = Text.Size() + Far.Size()) int = n

func Same(s string = Text) string = s

func Mapped(n int = Some(Text).Map((x) => x.Size()).GetOrElse(0)) int = n

func Shown(s string = s"${1 + 1}") string = s
`
	tests := []struct {
		name, main string
		want       []string
	}{
		{"a dot-imported embed val", `import . "example.com/def/lib"
import . "example.com/def/third"

func main() = Println(Size(), Same(), Mapped(), Far)`, []string{"Size(utf8.RuneCountInString(Text)+utf8.RuneCountInString(Far))", "Same(Text)"}},
		{"a dot-imported embed val a local shadows", `import . "example.com/def/lib"

func main() {
    val Text = 7
    Println(Same(), Text)
}`, []string{"_gala_default_Text_"}},
		{"a val named fmt", `import "example.com/def/lib"

val fmt = 5

func main() = Println(lib.Shown(), fmt)`, []string{"lib.Shown(_gala_fmt.Sprintf("}},
		{"a var named utf8", `import . "example.com/def/lib"
import . "example.com/def/third"

var utf8 = 5

func main() = Println(Size(), utf8, Far)`, []string{"_gala_utf8.RuneCountInString(Text)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := transpileInModule(t, map[string]string{
				"go.mod":           "module example.com/def\n\ngo 1.25\n",
				"gala.mod":         "module example.com/def\n",
				"third/third.gala": "package third\n\nembed val Far = \"f.txt\"\n",
				"third/f.txt":      "far",
				"lib/lib.gala":     lib,
				"lib/t.txt":        "hey",
				"main.gala":        "package main\n\n" + tt.main + "\n",
			}, "main.gala")
			require.NoError(t, err)
			for _, w := range tt.want {
				assert.Contains(t, got, w)
			}
		})
	}
}
