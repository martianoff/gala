package analyzer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
)

// TestUndefinedSymbol_TransitiveImportDoesNotLeak covers names that reach the
// compilation only because an import imports their package. The GALA
// `strings` package imports the collection packages for its own use; a file
// importing only `strings` used to be able to call `ArrayOf(...)` unqualified,
// and the transformer bound it to whichever collection package it found
// first. A bare name must come from this file's package, its dot imports, or
// std.
func TestUndefinedSymbol_TransitiveImportDoesNotLeak(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		symbol   string
		hint     string
		siblings map[string]string
	}{
		{
			name: "function from a transitively loaded package",
			src: `package main

import "martianoff/gala/strings"

func main() {
    Println(ArrayOf(1, 2, 3))
    Println(strings.ToUpper("x"))
}
`,
			symbol: "ArrayOf",
			hint:   "none of which this file imports",
		},
		{
			name: "Go function of a transitively loaded package, dot import",
			src: `package main

import . "martianoff/gala/collection_immutable"

func main() {
    val a = ArrayOf(1)
    val bs = SliceOf(1, 2)
    Println(bs, a)
}
`,
			symbol: "SliceOf",
			hint:   "SliceOf is declared in the GALA package \"martianoff/gala/go_interop\", which this file does not import",
		},
		{
			name: "Go function of a transitively loaded package, named import",
			src: `package main

import "martianoff/gala/collection_immutable"

func main() {
    Println(ToBytes("x"), collection_immutable.ArrayOf(1))
}
`,
			symbol: "ToBytes",
			hint:   "which this file does not import",
		},
		{
			name: "Go function of a package imported by name",
			src: `package main

import "martianoff/gala/go_interop"

func main() {
    Println(SliceOf(1), go_interop.SliceOf(2))
}
`,
			symbol: "SliceOf",
			hint:   "call it as `go_interop.SliceOf`",
		},
		{
			name: "Panic as an argument",
			src: `package main

func run(f func(any)) = f("x")

func main() {
    run(Panic)
}
`,
			symbol: "Panic",
			hint:   "Add `import . \"martianoff/gala/go_builtins\"` to use it unqualified",
		},
		{
			name: "Panic bound to a val, beside a call",
			src: `package main

func main() {
    val f = Panic
    f("x")
    Panic("y")
}
`,
			symbol: "Panic",
			hint:   "which this file does not import",
		},
		{
			name: "function from a package imported by name",
			src: `package main

import "martianoff/gala/collection_immutable"

func main() {
    Println(ArrayOf(1, 2, 3))
}
`,
			symbol: "ArrayOf",
			hint:   "call it as `collection_immutable.ArrayOf`",
		},
		{
			name: "function from a package imported under an alias",
			src: `package main

import ci "martianoff/gala/collection_immutable"

func main() {
    Println(EmptyArray[int]())
    Println(ci.ArrayOf(1))
}
`,
			symbol: "EmptyArray",
			hint:   "call it as `ci.EmptyArray`",
		},
		{
			name: "type in a signature from a transitively loaded package",
			src: `package main

import "martianoff/gala/strings"

func total(xs Array[int]) int = xs.Size()

func main() {
    Println(strings.ToUpper("x"))
}
`,
			symbol: "Array",
			hint:   "none of which this file imports",
		},
		{
			name: "type in a val annotation from a transitively loaded package",
			src: `package main

import "martianoff/gala/strings"

func main() {
    val parts HashMap[string, int] = strings.Split("a", ",").GroupBy((s) => s).MapValues((v) => v.Size())
    Println(parts)
}
`,
			symbol: "HashMap",
			hint:   "none of which this file imports",
		},
		{
			name: "a sibling file's dot import does not reach this file",
			src: `package main

func main() {
    Println(ArrayOf(1))
}
`,
			siblings: map[string]string{
				"other.gala": `package main

import . "martianoff/gala/collection_immutable"

func seed() Array[int] = ArrayOf(1)
`,
			},
			symbol: "ArrayOf",
			hint:   "none of which this file imports",
		},
		{
			// The receiver file's named import is reached through its
			// qualifier there; it does not make the bare name visible here.
			name: "type reached only through the receiver file's named import",
			src: `package main

func (b Box) Items() Array[int] = b.seed()

func main() {
    Println(Box(1).Items())
}
`,
			siblings: map[string]string{
				"other.gala": `package main

import "martianoff/gala/collection_immutable"

struct Box(N int)

func (b Box) seed() collection_immutable.Array[int] = collection_immutable.ArrayOf(b.N)
`,
			},
			symbol: "Array",
			hint:   "none of which this file imports",
		},
		{
			// The receiver-file allowance covers the signature only.
			name: "type in a method body is not covered by the receiver file's dot import",
			src: `package main

func (b Box) Count() int {
    val xs Array[int] = b.seed()
    return xs.Size()
}

func main() {
    Println(Box(1).Count())
}
`,
			siblings: map[string]string{
				"other.gala": `package main

import . "martianoff/gala/collection_immutable"

struct Box(N int)

func (b Box) seed() Array[int] = ArrayOf(b.N)
`,
			},
			symbol: "Array",
			hint:   "none of which this file imports",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := analyzeSources(t, tt.src, tt.siblings)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0023")
			assert.Contains(t, err.Error(), "undefined: "+tt.symbol)
			assert.Contains(t, err.Error(), tt.hint)
		})
	}
}

// TestUndefinedSymbol_InScopeNamesStillResolve is the other half: names this
// file can legitimately use unqualified keep compiling.
func TestUndefinedSymbol_InScopeNamesStillResolve(t *testing.T) {
	tests := []struct {
		name     string
		src      string
		siblings map[string]string
	}{
		{
			name: "dot import",
			src: `package main

import . "martianoff/gala/collection_immutable"

func total(xs Array[int]) int = xs.Size()

func main() {
    Println(total(ArrayOf(1, 2)))
}
`,
		},
		{
			name: "Go declaration of a dot-imported package that another loaded package declares too",
			src: `package main

import . "martianoff/gala/concurrent"

func main() {
    Spawn(() => Println("x"))
}
`,
		},
		{
			// The GALA strings package is loaded too, through regex.
			name: "dot import of a Go package named like a loaded GALA package",
			src: `package main

import (
    . "strings"
    "martianoff/gala/regex"
)

func main() {
    Println(ToUpper("x"), Fields("a b"), regex.MustCompile("a").Matches("a"))
}
`,
		},
		{
			name: "Panic, which is lowered to Go's builtin, without an import",
			src: `package main

func run(f func(any)) = f("x")

func pick(n int) int = n match {
    case 1 => 2
    case _ => Panic("no")
}

func main() {
    if (pick(1) == 1) { Panic("y") }
    run((v) => Panic(v))
    Panic("x")
}
`,
		},
		{
			name: "Panic as a value, dot-imported",
			src: `package main

import . "martianoff/gala/go_builtins"

func run(f func(any)) = f("x")

func main() {
    run(Panic)
}
`,
		},
		{
			name: "a Panic the package declares, as a value",
			src: `package main

func Panic(v any) = Println(v)

func main() {
    val f = Panic
    f("x")
}
`,
		},
		{
			name: "std prelude without any import",
			src: `package main

func main() {
    val o Option[int] = Some(1)
    Println(o.GetOrElse(0))
}
`,
		},
		{
			name: "declaration in a sibling file of the same package",
			src: `package main

func main() {
    Println(helper())
}
`,
			siblings: map[string]string{
				"other.gala": `package main

func helper() int = 1
`,
			},
		},
		{
			name: "type parameter sharing a name with a transitively loaded type",
			src: `package main

import "martianoff/gala/strings"

func first[Array any](xs Array) Array = xs

func main() {
    Println(first(strings.ToUpper("x")))
}
`,
		},
		{
			name: "local type sharing a name with a transitively loaded type",
			src: `package main

import "martianoff/gala/strings"

struct Array(Items string)

func wrap(s string) Array = Array(s)

func main() {
    Println(wrap(strings.ToUpper("x")).Items)
}
`,
		},
		{
			name: "package val sharing a name with a transitively loaded declaration",
			src: `package main

import "martianoff/gala/strings"

val EmptyStr = ""

func main() {
    Println(EmptyStr + strings.ToUpper("x"))
}
`,
		},
		{
			name: "receiver type argument sharing a name with a transitively loaded type",
			src: `package main

import "martianoff/gala/strings"

func (b Box[Str]) Get() Str = b.V

func main() {
    Println(Box(strings.ToUpper("x")).Get())
}
`,
			siblings: map[string]string{
				"other.gala": `package main

struct Box[T any](V T)
`,
			},
		},
		{
			name: "receiver file's dot import in the method signature",
			src: `package main

func (b Box) Items() Array[int] = b.seed()

func main() {
    Println(Box(1).Items())
}
`,
			siblings: map[string]string{
				"other.gala": `package main

import . "martianoff/gala/collection_immutable"

struct Box(N int)

func (b Box) seed() Array[int] = ArrayOf(b.N)
`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.NoError(t, analyzeSources(t, tt.src, tt.siblings))
		})
	}
}

// TestUndefinedSymbol_GoNamesOfGalaPackages covers names go_interop declares in
// hand-written Go in a package with others: a dot-imported package's val of
// such a name is in scope, and go_interop's own is not when only this
// package's Go file imports it.
func TestUndefinedSymbol_GoNamesOfGalaPackages(t *testing.T) {
	analyze := func(files map[string]string) error {
		tmp := t.TempDir()
		files["gala.mod"] = "module example.com/undef\n\ngala dev\n"
		for name, src := range files {
			p := filepath.Join(tmp, filepath.FromSlash(name))
			require.NoError(t, os.MkdirAll(filepath.Dir(p), 0755))
			require.NoError(t, os.WriteFile(p, []byte(src), 0644))
		}
		p := transpiler.NewAntlrGalaParser()
		batch := analyzer.NewBatchAnalyzer(p, append([]string{tmp}, getStdSearchPath()...), tmp)
		parsed := p.ParseFile(files["main.gala"])
		require.NoError(t, parsed.Err())
		_, err := batch.AnalyzeParsed(parsed, filepath.Join(tmp, "main.gala"))
		return err
	}

	require.NoError(t, analyze(map[string]string{
		"lib/lib.gala": "package lib\n\nval Signal = 1\n",
		"main.gala": `package main

import . "example.com/undef/lib"
import . "martianoff/gala/concurrent"

func main() {
    Spawn(() => Println(Signal))
}
`}))

	require.NoError(t, analyze(map[string]string{
		"s.txt":      "s",
		"other.gala": "package main\n\nembed val Signal = \"s.txt\"\n",
		"main.gala": `package main

import . "martianoff/gala/concurrent"

func main() {
    Spawn(() => Println(Signal))
}
`}), "a sibling file's embed val")

	err := analyze(map[string]string{
		"helper.go": "package main\n\nimport \"martianoff/gala/go_interop\"\n\nfunc one() []int { return go_interop.SliceOf(1) }\n",
		"main.gala": "package main\n\nfunc main() {\n    Println(SliceOf(1, 2), one())\n}\n",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "undefined: SliceOf")
	assert.Contains(t, err.Error(), "martianoff/gala/go_interop")

	err = analyze(map[string]string{
		"go-util/util.gala": "package util\n\nfunc One() int = 1\n",
		"go-util/util.go":   "package util\n\nfunc Helper() int { return 1 }\n",
		"helper.go":         "package main\n\nimport \"example.com/undef/go-util\"\n\nfunc one() int { return util.Helper() }\n",
		"main.gala":         "package main\n\nfunc main() {\n    Println(Helper(), one())\n}\n",
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "undefined: Helper")
}
