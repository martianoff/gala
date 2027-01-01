package transformer_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"
)

// transpileAll transpiles names, files of one module, in that order with one
// transformer, as a build does, and returns the Go of each.
func transpileAll(t *testing.T, files map[string]string, names ...string) map[string]string {
	t.Helper()
	root := t.TempDir()
	for name, src := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(src), 0o644))
	}
	search := []string{root}
	for _, dir := range getStdSearchPath() {
		abs, err := filepath.Abs(dir)
		require.NoError(t, err)
		search = append(search, abs)
	}
	t.Chdir(root)
	p := transpiler.NewAntlrGalaParser()
	tr := newCheckedTranspiler(p, analyzer.NewGalaAnalyzer(p, search), transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator())
	out := make(map[string]string, len(names))
	for _, name := range names {
		src, err := tr.Transpile(files[name], filepath.Join(root, filepath.FromSlash(name)))
		require.NoError(t, err, name)
		out[name] = src
	}
	return out
}

var lineDirective = regexp.MustCompile(`(?m)^\s*//line .*\n`)

// withoutLines is generated Go without its line directives, which name the
// directory and columns of the source.
func withoutLines(src string) string { return lineDirective.ReplaceAllString(src, "") }

const goMethodFilesLib = constraintGoTypes + `
type Octet struct{}

func MakeOctet() Octet { return Octet{} }

func (Octet) Val() byte { return 97 }
`

// TestGoMethodRunLeavesLaterFiles: a file that needs the second run changes
// nothing for those lowered after it. The branches of pick only agree while
// `get` takes its type argument from the other branch: read off the Go method it
// is a byte, which is not the branch's uint8.
func TestGoMethodRunLeavesLaterFiles(t *testing.T) {
	files, _ := samePackageModule("lib", goMethodFilesLib, "package lib\n\nfunc One() int = 1\n")
	files["app/uses.gala"] = "package app\n" + constraintUses + "\nfunc small() uint8 = 98\n"
	files["app/pick.gala"] = "package app\n\nimport \"example.com/sibs/lib\"\n\nfunc pick(c bool) {\n    val r = if (c) get(lib.MakeOctet()) else small()\n    Println(r)\n}\n"
	files["app/main.gala"] = "package app\n\nimport \"example.com/sibs/lib\"\n\nfunc Run() {\n    pick(true)\n    Println(advance(lib.MakePlain(), (n) => n + 1).N)\n}\n"

	before := transpileAll(t, files, "app/uses.gala", "app/pick.gala", "app/main.gala")
	after := transpileAll(t, files, "app/main.gala", "app/pick.gala", "app/uses.gala")
	assert.Contains(t, before["app/main.gala"], "advance[int, lib.Plain]")
	assert.Contains(t, before["app/pick.gala"], "get[uint8, lib.Octet]")
	for name := range before {
		assert.Equal(t, withoutLines(before[name]), withoutLines(after[name]), name)
	}
}

// TestPackageValSettledByGoMethod: a package-level val whose initializer a Go
// method settles has its type in the package's other files and in a package
// importing it, as one with the type arguments written has.
func TestPackageValSettledByGoMethod(t *testing.T) {
	program := func(get string) map[string]string {
		files, _ := samePackageModule("lib", constraintGoTypes, "package lib\n\nfunc One() int = 1\n")
		files["vals/uses.gala"] = "package vals\n" + constraintUses
		files["vals/vals.gala"] = "package vals\n\nimport \"example.com/sibs/lib\"\n\nval N = " + get + "(lib.MakePlain())\n\nval Opt = Some(" + get + "(lib.MakePlain()))\n\nval Next = N + 1\n"
		files["vals/reads.gala"] = "package vals\n\nfunc Word() string = N match {\n    case 1 => \"one\"\n    case _ => \"other\"\n}\n\nfunc More() Option[int] = Opt.Map((x) => x + Next)\n"
		files["main.gala"] = "package main\n\nimport \"example.com/sibs/vals\"\n\nfunc main() {\n    Println(vals.Opt.Map((x) => x + 1), Some(vals.N), vals.Word(), vals.More())\n}\n"
		return files
	}
	names := []string{"vals/uses.gala", "vals/vals.gala", "vals/reads.gala", "main.gala"}
	inferred := transpileAll(t, program("get"), names...)
	written := transpileAll(t, program("get[int, lib.Plain]"), names...)
	for _, name := range names {
		assert.Equal(t, withoutLines(written[name]), withoutLines(inferred[name]), name)
	}
}

// TestGoMethodTypeNotImportable: a type argument the generated Go could not
// import is not inferred: the call is reported, as without the Go method.
func TestGoMethodTypeNotImportable(t *testing.T) {
	const rnd = "package lib\n\nimport \"math/rand/v2\"\n\ntype R struct{}\n\nfunc Rnd() R { return R{} }\n\nfunc (R) Val() *rand.Rand { return nil }\n"
	for imported, want := range map[bool]string{false: "", true: "both[*rand.Rand, lib.R]"} {
		files, _ := samePackageModule("lib", rnd, "package lib\n\nfunc One() int = 1\n")
		imports, use := "", ""
		if imported {
			imports, use = "import \"math/rand/v2\"\n", "    Println(rand.IntN(1))\n"
		}
		files["main.gala"] = "package main\n\nimport \"example.com/sibs/lib\"\n" + imports + constraintUses +
			"\nfunc main() {\n" + use + "    Println(both(lib.Rnd(), (r) => s\"${r.IntN(1)}\"))\n}\n"
		out, err := transpileInModule(t, files, "main.gala")
		if want == "" {
			require.ErrorContains(t, err, "GALA-E0104")
			continue
		}
		require.NoError(t, err)
		assert.Contains(t, out, want)
	}
}
