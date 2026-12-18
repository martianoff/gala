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

// TestUnexportedGoType pins GALA-E0151: a type another Go package does not
// export can pass through Go calls, but where the generated Go would have to
// write it (a lambda's parameter or result for a Go function parameter, also
// through an alias of the function type, or a type argument) GALA reports it
// instead of emitting Go that `go build` rejects ("name state not exported by
// package lib") (#1822). The package's own .go files' unexported types are
// its own to write, and an exported alias of one is written by its name.
func TestUnexportedGoType(t *testing.T) {
	dir := writeGalaModule(t, map[string]string{
		"go.mod": "module example.com/unexported\n\ngo 1.23\n",
		"lib/lib.go": `package lib

type state struct{ n int }

func RunS0(h func(*state) error) error { return h(&state{}) }

type Handler = func(*state) error

func RunS1(h Handler) error { return h(&state{}) }

func RunS2(h func(int) *state) bool { return h(1) == nil }

func RunS3(h func(int) error) error { return h(1) }

func NewS() *state { return &state{n: 2} }

func Size(s *state) int { return s.n }

type State = state

func RunState(h func(*State) error) error { return h(&state{}) }

func EachState(f func(*State) int) int { return f(&state{n: 9}) }
`,
		"own/bridge.go": `package main

type state struct{ n int }

func RunOwn(h func(*state) int) int { return h(&state{n: 4}) }
`,
	})
	t.Chdir(dir)

	transform := func(t *testing.T, mainPath, src string) error {
		t.Helper()
		require.NoError(t, os.WriteFile(mainPath, []byte(src), 0o600))
		p := transpiler.NewAntlrGalaParser()
		parsed := p.ParseFile(src)
		require.NoError(t, parsed.Err())
		a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
		richAST, err := a.AnalyzeParsed(parsed, mainPath)
		require.NoError(t, err)
		withNative(richAST, parsed)
		_, _, err = transformer.NewGalaASTTransformer().Transform(richAST)
		return err
	}
	tests := []struct {
		name, body string
		wantErr    bool
	}{
		{"a value passed between Go calls", "val s = lib.NewS()\n    Println(lib.Size(s))", false},
		{"a lambda over exported types", "Println(lib.RunS3((n) => nil) == nil)", false},
		{"a function value of the package's own", "val run = lib.RunS3\n    Println(run((n) => nil) == nil)", false},
		// Go code outside lib writes the exported alias, lib.State, and so
		// does GALA.
		{"a lambda's parameter through an exported alias of the type", "Println(lib.RunState((s) => nil) == nil)", false},
		{"the alias's and the unexported name's values mixed", "val s = lib.NewS()\n    Println(lib.EachState((x) => lib.Size(x) + lib.Size(s)))", false},
		{"a lambda's parameter", "Println(lib.RunS0((s) => nil) == nil)", true},
		{"a lambda's parameter through an alias of the function type", "Println(lib.RunS1((s) => nil) == nil)", true},
		{"a lambda's result", "Println(lib.RunS2((n) => nil))", true},
		{"a type argument", "Println(Some(lib.NewS()).IsDefined())", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\n\nimport \"example.com/unexported/lib\"\n\nfunc main() {\n    " + tt.body + "\n}\n"
			err := transform(t, filepath.Join(dir, "main.gala"), src)
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			require.Contains(t, err.Error(), string(galaerr.CodeUnexportedGoType))
			require.Contains(t, err.Error(), "`lib.state`")
		})
	}
	t.Run("a lambda's parameter of the package's own unexported type", func(t *testing.T) {
		src := "package main\n\nfunc main() {\n    Println(RunOwn((s) => 1))\n}\n"
		require.NoError(t, transform(t, filepath.Join(dir, "own", "main.gala"), src))
	})
}
