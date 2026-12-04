package transformer_test

import (
	"os"
	"path/filepath"
	"testing"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/require"
)

// TestInternalPackageType pins GALA-E0143: a Go type of another tree's
// internal package, reached through an exported signature, can pass through
// Go calls, but where the generated Go would have to write it (a type
// argument, a lambda's parameter) GALA reports it instead of emitting Go that
// `go build` rejects ("use of internal package ... not allowed") (#1497).
func TestInternalPackageType(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	write("go.mod", "module example.com/internaltype\n\ngo 1.23\n")
	write("lib/internal/opts/opts.go", "package opts\n\ntype Options struct{ N int }\n")
	write("lib/lib.go", `package lib

import "example.com/internaltype/lib/internal/opts"

func New(n int) *opts.Options { return &opts.Options{N: n} }

func Each(f func(*opts.Options) int) int { return f(&opts.Options{N: 3}) }

func Size(o *opts.Options) int { return o.N }

func Run(f func(int)) { f(1) }

func Apply(f func(int) any) any { return f(1) }

type Options = opts.Options

func NewAliased(n int) *Options { return &opts.Options{N: n} }
`)
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Chdir(originalWd) })
	require.NoError(t, os.Chdir(dir))

	tests := []struct {
		name, body string
		wantErr    bool
	}{
		{"a value passed between Go calls", "val o = lib.New(2)\n    Println(lib.Size(o))", false},
		{"a block lambda's local passed between Go calls", "val f = (n int) int => {\n        val o = lib.New(n)\n        lib.Size(o)\n    }\n    Println(f(4))", false},
		{"a void block lambda's local passed between Go calls", "val g = (n int) => {\n        val o = lib.New(n)\n        Println(lib.Size(o))\n    }\n    g(4)", false},
		{"a placeholder lambda passed to a void callback", "lib.Run(lib.New(_))", false},
		{"a placeholder lambda passed to a callback declaring an any result", "Println(lib.Apply(lib.New(_)) != nil)", false},
		{"a type argument", "Println(Some(lib.New(5)).IsDefined())", true},
		{"a lambda's parameter", "Println(lib.Each((x) => lib.Size(x)))", true},
		// Go could write the alias, lib.Options; GALA writes an alias as its
		// target, so this reports until that is fixed (#1509).
		{"a type argument through an exported alias, written as its target", "Println(Some(lib.NewAliased(5)).IsDefined())", true},
	}
	// GALA code inside lib's tree (example.com/internaltype/lib/cmd) may
	// import the internal package, so it may write the type.
	t.Run("a type argument inside the internal package's tree", func(t *testing.T) {
		src := "package main\n\nimport \"example.com/internaltype/lib\"\n\nfunc main() {\n    Println(Some(lib.New(5)).IsDefined())\n}\n"
		mainPath := filepath.Join(dir, "lib", "cmd", "main.gala")
		require.NoError(t, os.MkdirAll(filepath.Dir(mainPath), 0o755))
		require.NoError(t, os.WriteFile(mainPath, []byte(src), 0o600))
		p := transpiler.NewAntlrGalaParser()
		parsed := p.ParseFile(src)
		require.NoError(t, parsed.Err())
		a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
		richAST, err := a.AnalyzeParsed(parsed, mainPath)
		require.NoError(t, err)
		withNative(richAST, parsed)
		_, _, err = transformer.NewGalaASTTransformer().Transform(richAST)
		require.NoError(t, err)
	})
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\n\nimport \"example.com/internaltype/lib\"\n\nfunc main() {\n    " + tt.body + "\n}\n"
			mainPath := filepath.Join(dir, "main.gala")
			require.NoError(t, os.WriteFile(mainPath, []byte(src), 0o600))
			p := transpiler.NewAntlrGalaParser()
			parsed := p.ParseFile(src)
			require.NoError(t, parsed.Err())
			a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
			richAST, err := a.AnalyzeParsed(parsed, mainPath)
			require.NoError(t, err)
			withNative(richAST, parsed)
			_, _, err = transformer.NewGalaASTTransformer().Transform(richAST)
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), string(galaerr.CodeInternalPackageType))
			require.Contains(t, err.Error(), `"example.com/internaltype/lib/internal/opts"`)
		})
	}
}

// TestInternalPackageTypeGalaModDiffers pins that GALA-E0143 reads the
// internal-package rule against the package's go.mod path too: with gala.mod
// declaring `module app` and go.mod `module example.com/realmod`, GALA code
// in lib/cmd is inside lib's tree by go.mod, the path Go checks, and may
// write a type of lib/internal/opts.
func TestInternalPackageTypeGalaModDiffers(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	write("gala.mod", "module app\n\ngala 0.83.1\n")
	write("go.mod", "module example.com/realmod\n\ngo 1.23\n")
	write("lib/internal/opts/opts.go", "package opts\n\ntype Options struct{ N int }\n")
	write("lib/lib.go", `package lib

import "example.com/realmod/lib/internal/opts"

func New(n int) *opts.Options { return &opts.Options{N: n} }
`)
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Chdir(originalWd) })
	require.NoError(t, os.Chdir(dir))

	src := "package main\n\nimport \"example.com/realmod/lib\"\n\nfunc main() {\n    Println(Some(lib.New(5)).IsDefined())\n}\n"
	mainPath := filepath.Join(dir, "lib", "cmd", "main.gala")
	write("lib/cmd/main.gala", src)
	p := transpiler.NewAntlrGalaParser()
	parsed := p.ParseFile(src)
	require.NoError(t, parsed.Err())
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	richAST, err := a.AnalyzeParsed(parsed, mainPath)
	require.NoError(t, err)
	require.Equal(t, "example.com/realmod/lib/cmd", richAST.OwnGoModImportPath)
	withNative(richAST, parsed)
	_, _, err = transformer.NewGalaASTTransformer().Transform(richAST)
	require.NoError(t, err)
}
