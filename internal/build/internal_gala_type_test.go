package build

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/galaerr"
)

// internalGalaTypeFiles is a module whose GALA package lib returns a type its
// own internal package declares.
func internalGalaTypeFiles(main string) map[string]string {
	return map[string]string{
		"lib/internal/opts/opts.gala": "package opts\n\nstruct Options(N int)\n",
		"lib/lib.gala": "package lib\n\nimport \"example.com/galainternal/lib/internal/opts\"\n\n" +
			"func New(n int) opts.Options = opts.Options(n)\n\nfunc Size(o opts.Options) int = o.N\n",
		"main.gala": "package main\n\nimport \"example.com/galainternal/lib\"\n\nfunc main() {\n    " + main + "\n}\n",
	}
}

// TestBuild_InternalGalaPackageType pins GALA-E0143 for a type a GALA package
// declares in its own internal tree. Such a type carries only its package's
// name, so the check reads its import path from the GALA packages the build
// loaded (#1511). Code outside lib's tree that would write it is reported,
// where it emitted Go that `go build` rejects ("use of internal package ...
// not allowed"); code that only passes the value between calls builds as
// before.
func TestBuild_InternalGalaPackageType(t *testing.T) {
	t.Run("a type argument outside the internal package's tree", func(t *testing.T) {
		projectDir := newForeignGenGoProject(t, "example.com/galainternal", internalGalaTypeFiles("Println(Some(lib.New(5)).IsDefined())"))
		chdirForTest(t, projectDir)
		b, err := NewBuilder(projectDir, "test", false)
		require.NoError(t, err)
		_, err = b.Build("")
		require.Error(t, err)
		diags := galaerr.Diagnostics(err)
		require.NotEmpty(t, diags, "err: %v", err)
		require.Equal(t, string(galaerr.CodeInternalPackageType), diags[0].Code, "diagnostic %q; err: %v", diags[0].Message, err)
		assert.Contains(t, diags[0].Message, `"example.com/galainternal/lib/internal/opts"`)
	})
	t.Run("a value passed between calls", func(t *testing.T) {
		projectDir := newForeignGenGoProject(t, "example.com/galainternal", internalGalaTypeFiles("Println(lib.Size(lib.New(2)))"))
		assert.Equal(t, "2", buildAndRun(t, projectDir))
	})
}
