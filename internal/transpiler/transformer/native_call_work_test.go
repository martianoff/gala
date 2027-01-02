package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"
)

// maxLoweredExprs stops a transpile loweredExprs counts that lowers far more
// expressions than any case here has, which would not end.
const maxLoweredExprs = 200_000

// loweredExprs is the Go of src, or its error, and how many expressions were
// lowered for it, one lowered again counted again.
func loweredExprs(searchPaths []string, src string) (out string, n int, err error) {
	tr := transformer.NewGalaASTTransformer()
	count := func() {
		if n++; n > maxLoweredExprs {
			panic("too many expressions lowered")
		}
	}
	none := func(int, int) {}
	transformer.OnNativeNodes(tr, transformer.NativeNodeHooks{
		Stmt: none, Lambda: none, Case: none,
		Expr:   func(int, int) { count() },
		Parsed: func(string, transformer.ParsedOrigin, int) { count() },
	})
	p := transpiler.NewAntlrGalaParser()
	out, err = transpiler.NewGalaToGoTranspiler(p, analyzer.NewGalaAnalyzer(p, searchPaths), tr, generator.NewGoCodeGenerator()).Transpile(src, "")
	return out, n, err
}

// TestNestedGenericCallWork checks that the expressions lowered for calls of a
// generic function nested in each other's arguments grow with the nesting, not
// by a factor for each level (#2038).
func TestNestedGenericCallWork(t *testing.T) {
	_, searchPaths := walkCorpus(t)
	const same = "func same[T any](x T) T = x\n"
	cases := []struct {
		name              string
		decls             string
		open, core, close string
		err               string // the diagnostic code, "" when it builds
	}{
		{name: "function", decls: same, open: "same(", core: "1", close: ")"},
		{name: "named argument", decls: same, open: "same(x = ", core: "1", close: ")"},
		{name: "operand of an argument", decls: same, open: "same(n + ", core: "n", close: ")"},
		{name: "failing argument", decls: same, open: "same(", core: "_", close: ")", err: "GALA-E0139"},
		{name: "argument by name", decls: "func lazy[T any](or T, x func() T) T = x()\n", open: "lazy(0, ", core: "n", close: ")"},
		{name: "method argument by name", decls: "struct Lazy(V int)\nfunc (l Lazy) Or[T any](or T, x func() T) T = x()\n", open: "Lazy(1).Or(0, ", core: "n", close: ")"},
		{name: "generic struct", decls: "struct Box[T any](V T)\n", open: "Box(", core: "1", close: ")"},
		{name: "sealed case", open: "Some(", core: "1", close: ")"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			work := func(depth int) int {
				src := "package main\n\n" + c.decls + "\nfunc main() {\n    val n = 1\n    Println(n, " +
					strings.Repeat(c.open, depth) + c.core + strings.Repeat(c.close, depth) + ")\n}\n"
				out, n, err := loweredExprs(searchPaths, src)
				if c.err != "" {
					require.ErrorContains(t, err, c.err)
					return n
				}
				require.NoError(t, err)
				require.GreaterOrEqual(t, strings.Count(out, c.close), depth)
				return n
			}
			// Each level probes its argument once for each state it is
			// lowered in, and lowers it again below the level: quadratic at
			// most, so four times the work for twice the depth.
			at20, at40 := work(20), work(40)
			require.LessOrEqual(t, at40, 5*at20, "20 levels: %d expressions lowered, 40 levels: %d", at20, at40)
		})
	}
}
