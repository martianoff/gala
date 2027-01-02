package build

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuild_InferredGalaTypeOfAnotherPackage builds programs whose GALA code
// reaches a GALA struct of another package only through the package's own
// hand-written Go — a function, a method, a struct field, a package variable —
// and consumes it with unannotated lambdas. Each lambda parameter is that
// struct, qualified, with its package imported; its fields have their types;
// no type parameter of the method or function it is passed to reaches the
// generated Go.
func TestBuild_InferredGalaTypeOfAnotherPackage(t *testing.T) {
	const helper = `package main

import "example.com/inferredforeign/sub"

type Reg struct{ Cmds map[string]sub.Command }

func (r Reg) Get() map[string]sub.Command { return r.Cmds }

func newReg() Reg { return Reg{Cmds: newMap()} }

func newMap() map[string]sub.Command {
	return map[string]sub.Command{"x": {Name: "run"}}
}

var typedMap map[string]sub.Command = newMap()

var literalMap = map[string]sub.Command{"x": {Name: "run"}}

func newSlice() []sub.Command { return []sub.Command{{Name: "r"}, {Name: "un"}} }
`
	cases := []struct {
		name string
		main string
	}{
		{"unexported function", `val m = newMap()
    go_interop.OptionFromMap(m, "x").ForEach((c) => Println(c.Name))`},
		{"method", `go_interop.OptionFromMap(newReg().Get(), "x").ForEach((c) => Println(c.Name))`},
		{"struct field", `go_interop.OptionFromMap(newReg().Cmds, "x").ForEach((c) => Println(c.Name))`},
		{"typed package variable", `go_interop.OptionFromMap(typedMap, "x").ForEach((c) => Println(c.Name))`},
		{"package variable from a literal", `go_interop.OptionFromMap(literalMap, "x").ForEach((c) => Println(c.Name))`},
		{"named argument", `go_interop.OptionFromMap(newMap(), "x").ForEach(f = (c) => Println(c.Name))`},
		{"generic function", `Println(apply(go_interop.OptionFromMap(newMap(), "x"), (c) => c.Name))`},
		{"field type through Map", `Println(go_interop.OptionFromMap(newMap(), "x").Map((c) => c.Name).GetOrElse("none") + "")`},
		{"array chain", `Println(ArrayFromSlice(newSlice()).Map((c) => c.Name).FoldLeft("", (acc, s) => acc + s))`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			projectDir := newForeignGenGoProject(t, "example.com/inferredforeign", map[string]string{
				"sub/sub.gala": "package sub\n\nstruct Command(var Name string)\n",
				"helper.go":    helper,
				"main.gala": `package main

import (
    . "martianoff/gala/collection_immutable"
    "martianoff/gala/go_interop"
)

func apply[T any](o Option[T], f func(T) string) string = o.Map(f).GetOrElse("none")

// size and seed use both imports, which not every case does.
func size(xs Array[int]) int = xs.Size()

func seed() []int = go_interop.SliceOf(1)

func main() {
    ` + tc.main + `
}
`,
			})
			chdirForTest(t, projectDir)
			b, err := NewBuilder(projectDir, "test", false)
			require.NoError(t, err)
			require.NoError(t, b.workspace.Ensure())
			require.NoError(t, b.ensureStdlib())
			require.NoError(t, b.transpileDeps())
			require.NoError(t, b.transpile())
			mainGen := readFileString(t, filepath.Join(b.workspace.GenDir, "main.gen.go"))
			assert.Contains(t, mainGen, "(c sub.Command)", "the lambda parameter must be the inferred struct:\n%s", mainGen)
			assert.NotContains(t, mainGen, "(c T)", "a type parameter must not reach the generated Go:\n%s", mainGen)
			assert.NotContains(t, mainGen, "sub.Command) any", "the field must keep its type:\n%s", mainGen)

			binPath, buildErr := b.Build("")
			if buildErr != nil {
				if isToolchainEnvError(buildErr.Error()) {
					t.Skipf("skipping end-to-end check: Go toolchain unavailable/mismatched in this environment: %v", buildErr)
				}
				t.Fatalf("gala build failed: %v", buildErr)
			}
			out, runErr := runBuiltBinary(binPath)
			require.NoError(t, runErr, "built binary failed to run; output:\n%s", out)
			assert.Equal(t, "run", strings.TrimSpace(out))
		})
	}
}

// TestBuild_OwnMethodOfAnotherPackagesGoType: a type of a GALA package's .go
// file, which main reaches through its own .go file only, keeps the methods
// GALA gives it on a val: its Size, not the length.
func TestBuild_OwnMethodOfAnotherPackagesGoType(t *testing.T) {
	projectDir := newForeignGenGoProject(t, "example.com/ownmethod", map[string]string{
		"sub/sub.go":   "package sub\n\ntype Tags []string\n",
		"sub/sub.gala": "package sub\n\nfunc (t Tags) Size() int = 42\n",
		"helper.go":    "package main\n\nimport \"example.com/ownmethod/sub\"\n\nfunc load() sub.Tags { return sub.Tags{\"a\"} }\n",
		"main.gala":    "package main\n\nfunc main() {\n    val t = load()\n    Println(t.Size())\n}\n",
	})
	chdirForTest(t, projectDir)
	b, err := NewBuilder(projectDir, "test", false)
	require.NoError(t, err)
	binPath, err := b.Build("")
	if err != nil {
		if isToolchainEnvError(err.Error()) {
			t.Skipf("skipping end-to-end check: Go toolchain unavailable/mismatched in this environment: %v", err)
		}
		t.Fatalf("gala build failed: %v", err)
	}
	out, err := runBuiltBinary(binPath)
	require.NoError(t, err, "built binary failed to run; output:\n%s", out)
	assert.Equal(t, "42", strings.TrimSpace(out))
}
