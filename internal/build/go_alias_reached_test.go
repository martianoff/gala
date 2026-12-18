package build

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBuild_GoAliasOfReachedNamedIntGalaModOnly builds a project with a
// gala.mod and no go.mod whose Go package lib returns lib.Level, an alias of
// lvl.Level, a named integer type of another Go package of the module that
// the GALA code never imports. `for i := range lib.Top()` binds i to
// lvl.Level, so `Some(i)` is a std.Some[lvl.Level] (#1818).
//
// lvl reaches the GALA code only through lib's API, and its own type check
// needs base, another package of the module. Without a go.mod the Go
// toolchain lists neither package, so lvl's types were read from nowhere:
// lvl.Level had no record, i was typed int, and `go build` failed with
// "cannot use i (variable of int type lib.Level) as int value".
func TestBuild_GoAliasOfReachedNamedIntGalaModOnly(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}

	const moduleName = "example.com/aliasrange"
	projectDir := t.TempDir()
	for name, content := range map[string]string{
		"gala.mod":     "module " + moduleName + "\n\ngala 0.0.0\n",
		"base/base.go": "package base\n\ntype Int int\n",
		"lvl/lvl.go":   "package lvl\n\nimport \"" + moduleName + "/base\"\n\ntype Level base.Int\n",
		"lib/lib.go":   "package lib\n\nimport \"" + moduleName + "/lvl\"\n\ntype Level = lvl.Level\n\nfunc Top() Level { return 3 }\n",
		"main.gala": `package main

import "example.com/aliasrange/lib"

func main() {
    for i := range lib.Top() {
        Println(Some(i).Get())
    }
}
`,
	} {
		writeFixtureFile(t, filepath.Join(projectDir, filepath.FromSlash(name)), content)
	}
	isolateUserState(t)
	setEnvForTest(t, "GOCACHE", filepath.Join(t.TempDir(), "gocache"))
	alignGorootWithPathGo(t)
	chdirForTest(t, projectDir)

	// --- Layer 1: the generated Go names lvl.Level (hermetic). ---
	b, err := NewBuilder(projectDir, "test", false)
	require.NoError(t, err)
	require.NoError(t, b.workspace.Ensure())
	require.NoError(t, b.ensureStdlib())
	require.NoError(t, b.transpileDeps())
	require.NoError(t, b.transpile())
	mainGen := readFileString(t, filepath.Join(b.workspace.GenDir, "main.gen.go"))
	assert.Contains(t, mainGen, "std.Some[lvl.Level]", "i must be typed lvl.Level:\n%s", mainGen)

	// --- Layer 2: the whole `gala build` pipeline. ---
	assert.Equal(t, "0|1|2", buildAndRun(t, projectDir))
}
