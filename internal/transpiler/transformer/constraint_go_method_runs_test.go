package transformer_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"
)

// countedTranspile transpiles main, importing the package of constraintGoTypes,
// and returns how often its lowering started.
func countedTranspile(t *testing.T, main string) (string, int, error) {
	t.Helper()
	root, search := importedModule(t, main)
	p := transpiler.NewAntlrGalaParser()
	tr := transformer.NewGalaASTTransformer()
	runs := transformer.CountRuns(tr)
	out, err := newCheckedTranspiler(p, analyzer.NewGalaAnalyzer(p, search), tr, generator.NewGoCodeGenerator()).Transpile(main, filepath.Join(root, "main.gala"))
	return strings.ReplaceAll(out, filepath.ToSlash(root), "ROOT"), *runs, err
}

// importedModule writes main beside the package of constraintGoTypes and
// returns the module's directory, now the current one, and the search path.
func importedModule(t testing.TB, main string) (root string, search []string) {
	t.Helper()
	root = t.TempDir()
	files, _ := samePackageModule("lib", constraintGoTypes, "package lib\n\nfunc One() int = 1\n")
	files["main.gala"] = main
	for name, src := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(src), 0o644))
	}
	search = []string{root}
	for _, dir := range getStdSearchPath() {
		abs, err := filepath.Abs(dir)
		require.NoError(t, err)
		search = append(search, abs)
	}
	t.Chdir(root)
	return root, search
}

// lspTransform is what the language server collects from main, with the time
// lowering it took, the best of tries.
func lspTransform(t testing.TB, main string, tries int) (*transpiler.TransformResult, time.Duration, error) {
	t.Helper()
	root, search := importedModule(t, main)
	var result *transpiler.TransformResult
	var err error
	best := time.Hour
	for range tries {
		p := transpiler.NewAntlrGalaParser()
		parsed := p.ParseFile(main)
		require.NoError(t, parsed.Err())
		rich, analyzeErr := analyzer.NewGalaAnalyzer(p, search).AnalyzeParsed(parsed, filepath.Join(root, "main.gala"))
		require.NoError(t, analyzeErr)
		withNative(rich, parsed)
		start := time.Now()
		result, err = transformer.NewGalaASTTransformer().TransformForLSP(rich)
		best = min(best, time.Since(start))
	}
	return result, best, err
}

func importingLib(body string) string {
	return "package main\n\nimport \"example.com/sibs/lib\"\n" + constraintUses + body
}

// TestGoMethodCallsTakeOneMoreRun: however many calls their Go methods settle,
// the file is lowered twice, and comes out as with their type arguments written.
func TestGoMethodCallsTakeOneMoreRun(t *testing.T) {
	program := func(advance, get string) string {
		var b strings.Builder
		b.WriteString("\nfunc main() {\n")
		for i := range 50 {
			fmt.Fprintf(&b, "    Println(%s(lib.MakePlain(), (n) => n + %d).N, %s(lib.MakePlain()))\n", advance, i, get)
		}
		b.WriteString("}\n")
		return importingLib(b.String())
	}
	out, runs, err := countedTranspile(t, program("advance", "get"))
	require.NoError(t, err)
	assert.Equal(t, 2, runs)
	written, runs, err := countedTranspile(t, program("advance[int, lib.Plain]", "get[int, lib.Plain]"))
	require.NoError(t, err)
	assert.Equal(t, 1, runs)
	assert.Equal(t, written, out)
}

// TestGoMethodRunStartsClean: nothing of the first run is in the second's
// result. What lowering keeps as it goes (local types, generated names and
// helpers, imports it needs, aliases, a codec's declarations) is the same as in
// a file whose only run has the type arguments written. The call is the last
// thing lowered, so the first run has done all the rest.
func TestGoMethodRunStartsClean(t *testing.T) {
	program := func(get string) string {
		return importingLib(`
struct Item(Id int, Tag string = "t")

sealed type Shape {
    case Circle(R int)
    case Square(S int)
}

type Handler func(int) int

val seen = Item(1)

func area(s Shape) int = s match {
    case Circle(r) => r * 3
    case Square(x) => x * x
}

func walk(n int, acc int) int = if (n == 0) acc else walk(n - 1, acc + n)

func main() {
    type Local struct { A int }
    val l = Local(A = 2)
    val (p, q) = (l.A, s"${seen.Id}-${walk(3, 0)}")
    val h = Handler((x) => x + p)
    val r = Some(Circle(2)).Map((c) => area(c)) match {
        case Some(v) if v > 1 => v
        case _                => 0
    }
    val o = if (r > 1) Some(r) else None()
    Println(l, q, h(1), r, o, seen.Copy(Id = 4), ` + get + `(lib.MakePlain()))
}
`)
	}
	out, runs, err := countedTranspile(t, program("get"))
	require.NoError(t, err)
	assert.Equal(t, 2, runs)
	written, _, err := countedTranspile(t, program("get[int, lib.Plain]"))
	require.NoError(t, err)
	assert.Equal(t, written, out)
}

// TestGoMethodRunKeepsErrors: a file that still fails reports what its first run
// did, once, and one that fails for another reason first is lowered once.
func TestGoMethodRunKeepsErrors(t *testing.T) {
	const call, wrong = "    Println(advance(lib.MakePlain(), (n) => n + 1).N)\n", "    val s string = 5\n"
	main := func(body string) string { return importingLib("\nfunc main() {\n" + body + "}\n") }

	_, runs, err := countedTranspile(t, main(call+wrong))
	require.Error(t, err)
	assert.Equal(t, 2, runs)
	assert.Equal(t, 1, strings.Count(err.Error(), "GALA-E"), err.Error())
	assert.Contains(t, err.Error(), "GALA-E0104")

	_, runs, err = countedTranspile(t, main(wrong+call))
	require.Error(t, err)
	assert.Equal(t, 1, runs)
	assert.NotContains(t, err.Error(), "GALA-E0104")

	_, runs, err = countedTranspile(t, main("    Println(ptr(lib.MakePlain(), (x) => s\"$x\"))\n"))
	require.ErrorContains(t, err, "GALA-E0104")
	assert.Equal(t, 1, runs, "its Go methods do not settle it")
}

// TestGoMethodRunForLSP: the language server sees what the compiler does: no
// error, and the types and hints of the file with the type arguments written.
func TestGoMethodRunForLSP(t *testing.T) {
	program := func(advance, get string) string {
		return importingLib("\nfunc main() {\n    val n = " + get + "(lib.MakePlain())\n    val p = " + advance + "(lib.MakePlain(), (x) => x + n)\n    Println(n, p.N)\n}\n")
	}
	inferred, _, err := lspTransform(t, program("advance", "get"), 1)
	require.NoError(t, err)
	written, _, err := lspTransform(t, program("advance[int, lib.Plain]", "get[int, lib.Plain]"), 1)
	require.NoError(t, err)
	assert.Equal(t, written.VarTypes, inferred.VarTypes)
	require.Len(t, inferred.LambdaParamHints, len(written.LambdaParamHints))

	// A failed second run leaves what the first collected.
	failed, _, err := lspTransform(t, strings.Replace(program("advance", "get"), "Println(n, p.N)", "val s string = 5", 1), 1)
	require.ErrorContains(t, err, "GALA-E0067")
	assert.NotContains(t, failed.VarTypes, "main.p")
}
