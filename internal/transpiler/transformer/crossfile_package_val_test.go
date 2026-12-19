package transformer_test

import (
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestCrossFilePackageValUnwrap verifies that a package-level `val` declared in
// one file and referenced from another file of the same package is unwrapped
// from its std.Immutable[T] wrapper at the use site, exactly as a same-file
// reference is.
//
// Regression: the analyzer never recorded package-level val/var declarations,
// so when transforming the using file the transformer could not tell that a
// bare identifier resolved to an Immutable global. It emitted the raw wrapper
// where a plain T was expected, and `go build` rejected the generated code with
// "cannot use code (variable of struct type std.Immutable[int]) as int value".
func TestCrossFilePackageValUnwrap(t *testing.T) {
	tmpDir := t.TempDir()

	constsCode := `package main

val code = -32700
val name = "hi"

func errResp(n int) string = s"e$n"
func mkName(x string) string = s"[$x]"
`
	constsPath := filepath.Join(tmpDir, "consts.gala")
	assert.NoError(t, os.WriteFile(constsPath, []byte(constsCode), 0644))

	mainCode := `package main

func main() {
    Println(errResp(code))
    Println(mkName(name))
}
`
	mainPath := filepath.Join(tmpDir, "main.gala")
	assert.NoError(t, os.WriteFile(mainPath, []byte(mainCode), 0644))

	p := transpiler.NewAntlrGalaParser()

	parsed := p.ParseFile(mainCode)
	err := parsed.Err()
	assert.NoError(t, err)

	// Analyze main.gala with consts.gala as a sibling (multi-file mode).
	a := analyzer.NewGalaAnalyzerWithPackageFiles(p, getStdSearchPath(), []string{constsPath})
	richAST, err := a.AnalyzeParsed(parsed, mainPath)
	withNative(richAST, parsed)
	assert.NoError(t, err)

	// The analyzer must surface the sibling file's package-level vals with
	// their inferred element types and val classification.
	assert.Contains(t, richAST.PackageVals, "code", "sibling val 'code' must be recorded")
	assert.Contains(t, richAST.PackageVals, "name", "sibling val 'name' must be recorded")
	if codeMeta := richAST.PackageVals["code"]; assert.NotNil(t, codeMeta) {
		assert.True(t, codeMeta.IsVal)
		assert.Equal(t, "int", codeMeta.Type.String())
	}
	if nameMeta := richAST.PackageVals["name"]; assert.NotNil(t, nameMeta) {
		assert.True(t, nameMeta.IsVal)
		assert.Equal(t, "string", nameMeta.Type.String())
	}

	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	fset, file, err := tr.Transform(richAST)
	assert.NoError(t, err)
	result, err := g.Generate(fset, file)
	assert.NoError(t, err)
	checkGeneratedGo(t, result)

	// The cross-file reads must unwrap via .Get(), not pass the raw wrapper.
	assert.Contains(t, result, "errResp(code.Get())", "cross-file val must unwrap with .Get()")
	assert.Contains(t, result, "mkName(name.Get())", "cross-file val must unwrap with .Get()")
}

// TestCrossFilePackageValCertain checks that a package-level binding whose
// type Go gives it as the transformer does is certain in every file of the
// package: a placeholder default on a method of its type takes the type's
// declared result from another file, as it does in the declaring one (#1791).
// A binding whose type is not certain keeps the body's type.
func TestCrossFilePackageValCertain(t *testing.T) {
	tmpDir := t.TempDir()

	valsCode := `package main

struct Box[T any](V T)

func (b Box[T]) Ap(f func(int) T = if (_ > 0) 1 else 0) T = f(1)

func pick[T any](a T, b T) Box[T] = Box(b)

func mk() Box[float64] = Box(0.5)

val Written Box[float64] = Box(1.5)
val Made = mk()
val Copy = Constant
val Constant = Box(2.5)
val Widened = pick(1, 2.5)
var Settable = pick(1.5, 2)
val IntBox = Box(3)
val Mixed = pick(int64(1), 2)
val Opened = pick(1, Box(2.5).V)
`
	valsPath := filepath.Join(tmpDir, "vals.gala")
	assert.NoError(t, os.WriteFile(valsPath, []byte(valsCode), 0644))

	mainCode := `package main

func main() {
    Println(Written.Ap(), Made.Ap(), Copy.Ap(), Constant.Ap(), Widened.Ap(), Settable.Ap(), IntBox.Ap(), Mixed.Ap(), Opened.V)
}
`
	mainPath := filepath.Join(tmpDir, "main.gala")
	assert.NoError(t, os.WriteFile(mainPath, []byte(mainCode), 0644))

	p := transpiler.NewAntlrGalaParser()
	parsed := p.ParseFile(mainCode)
	assert.NoError(t, parsed.Err())
	a := analyzer.NewGalaAnalyzerWithPackageFiles(p, getStdSearchPath(), []string{valsPath})
	richAST, err := a.AnalyzeParsed(parsed, mainPath)
	withNative(richAST, parsed)
	assert.NoError(t, err)

	for _, tt := range []struct {
		name    string
		typ     string
		certain bool
	}{
		{"Written", "Box[float64]", true},  // a written type
		{"Made", "Box[float64]", true},     // a non-generic function's result
		{"Copy", "Box[float64]", true},     // a certain binding, declared later
		{"Constant", "Box[float64]", true}, // a type argument a constant binds
		{"Widened", "Box[float64]", true},  // the wider of two constants
		{"Settable", "Box[float64]", true}, // a var
		{"IntBox", "Box[int]", true},
		{"Mixed", "Box[int64]", true},     // a conversion binds as Go binds it
		{"Opened", "Box[float64]", false}, // a field read of a call is not certain
	} {
		t.Run(tt.name, func(t *testing.T) {
			pv := richAST.PackageVals[tt.name]
			if assert.NotNil(t, pv) {
				assert.Equal(t, tt.typ, pv.Type.String())
				assert.Equal(t, tt.certain, pv.Certain)
			}
		})
	}

	tr := transformer.NewGalaASTTransformer()
	fset, file, err := tr.Transform(richAST)
	assert.NoError(t, err)
	result, err := generator.NewGoCodeGenerator().Generate(fset, file)
	assert.NoError(t, err)
	checkGeneratedGo(t, result)
	for _, recv := range []string{"Written.Get()", "Made.Get()", "Copy.Get()", "Constant.Get()", "Widened.Get()", "Settable"} {
		assert.Contains(t, result, recv+".Ap(func(__p0 int) float64", recv)
	}
	assert.Contains(t, result, "IntBox.Get().Ap(func(__p0 int) int")
	assert.Contains(t, result, "Mixed.Get().Ap(func(__p0 int) int64")
}
