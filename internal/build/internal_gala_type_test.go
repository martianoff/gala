package build

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/galaerr"
)

// TestBuild_InternalGalaPackageType pins GALA-E0143 for a type a GALA package
// declares in its own internal tree. Such a type carries only its package's
// name, so the check reads its import path from the GALA packages the build
// loaded, confirmed by the layout (#1511). Code outside lib's tree that would
// write it is reported, where it emitted Go that `go build` rejects ("use of
// internal package ... not allowed"); code that only passes the value
// between calls builds as before.
func TestBuild_InternalGalaPackageType(t *testing.T) {
	// A package named like the internal one, outside its tree: the build
	// keys the two apart, and the report names the type as written.
	sameName := map[string]string{
		"cmd/opts/opts.gala": "package opts\n\nimport \"example.com/galainternal/lib\"\n\n" +
			"func Has() bool = Some(lib.New(5)).IsDefined()\n",
	}
	tests := []struct {
		name, main, wantOut string
		extra               map[string]string
		wantErr             bool
	}{
		{name: "a type argument outside the internal package's tree", main: "Println(Some(lib.New(5)).IsDefined())", wantErr: true},
		{name: "a lambda's parameter outside the internal package's tree", main: "Println(Some(5).Map((n) => lib.New(n)).IsDefined())", wantErr: true},
		{name: "a type argument in a package named like the internal one", main: "Println(opts.Has(), lib.Size(lib.New(1)))", extra: sameName, wantErr: true},
		{name: "a value passed between calls", main: "Println(lib.Size(lib.New(2)))", wantOut: "2"},
		{name: "a field read from a value passed along", main: "Println(lib.New(3).N)", wantOut: "3"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			imports := "import \"example.com/galainternal/lib\"\n"
			if tt.extra != nil {
				imports = "import (\n    \"example.com/galainternal/cmd/opts\"\n    \"example.com/galainternal/lib\"\n)\n"
			}
			files := map[string]string{
				"lib/internal/opts/opts.gala": "package opts\n\nstruct Options(N int)\n",
				"lib/lib.gala": "package lib\n\nimport \"example.com/galainternal/lib/internal/opts\"\n\n" +
					"func New(n int) opts.Options = opts.Options(n)\n\nfunc Size(o opts.Options) int = o.N\n",
				"main.gala": "package main\n\n" + imports + "\nfunc main() {\n    " + tt.main + "\n}\n",
			}
			for name, content := range tt.extra {
				files[name] = content
			}
			projectDir := newForeignGenGoProject(t, "example.com/galainternal", files)
			if !tt.wantErr {
				assert.Equal(t, tt.wantOut, buildAndRun(t, projectDir))
				return
			}
			chdirForTest(t, projectDir)
			b, err := NewBuilder(projectDir, "test", false)
			require.NoError(t, err)
			_, err = b.Build("")
			require.Error(t, err)
			diags := galaerr.Diagnostics(err)
			require.NotEmpty(t, diags, "err: %v", err)
			require.Equal(t, string(galaerr.CodeInternalPackageType), diags[0].Code, "diagnostic %q; err: %v", diags[0].Message, err)
			assert.Contains(t, diags[0].Message, "type `opts.Options` is in internal package \"example.com/galainternal/lib/internal/opts\"")
		})
	}
}
