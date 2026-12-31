package build

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"martianoff/gala/galaerr"
)

// writeGoProxy writes a module proxy directory that serves example.com/dep
// v1.0.0 and returns a GOPROXY that reads it first. The public proxy comes
// after it for the toolchain, which a `go` older than the build needs.
func writeGoProxy(t *testing.T) string {
	t.Helper()
	const goMod = "module example.com/dep\n\ngo 1.22\n"
	dir := t.TempDir()
	versions := filepath.Join(dir, "example.com", "dep", "@v")
	writeFixtureFile(t, filepath.Join(versions, "list"), "v1.0.0\n")
	writeFixtureFile(t, filepath.Join(versions, "v1.0.0.info"), `{"Version":"v1.0.0"}`)
	writeFixtureFile(t, filepath.Join(versions, "v1.0.0.mod"), goMod)

	f, err := os.Create(filepath.Join(versions, "v1.0.0.zip"))
	require.NoError(t, err)
	defer f.Close()
	zw := zip.NewWriter(f)
	for name, content := range map[string]string{
		"go.mod": goMod,
		"dep.go": "package dep\n\nfunc Answer() int { return 42 }\n",
	} {
		w, err := zw.Create("example.com/dep@v1.0.0/" + name)
		require.NoError(t, err)
		_, err = w.Write([]byte(content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())

	return "file:///" + strings.TrimPrefix(filepath.ToSlash(dir), "/") + ",https://proxy.golang.org"
}

// A failed `go mod tidy` leaves the generated go.mod in the workspace. The
// next build must run tidy again, not take that go.mod for a tidied one: `go
// build` then fails with "missing go.sum entry", on every later build too.
func TestBuild_RetriesFailedGoModTidy(t *testing.T) {
	projectDir := newForeignGenGoProject(t, "example.com/tidy", map[string]string{
		"main.gala": "package main\n\nimport \"example.com/dep\"\n\nfunc main() {\n    Println(dep.Answer())\n}\n",
	})
	writeFixtureFile(t, filepath.Join(projectDir, "gala.mod"),
		"module example.com/tidy\n\ngala 0.0.0\n\nrequire example.com/dep v1.0.0 // go\n")
	require.NoError(t, os.Remove(filepath.Join(projectDir, "go.mod")))
	chdirForTest(t, projectDir)
	setEnvForTest(t, "GONOSUMDB", "example.com/dep")
	// The go command writes its module cache read-only.
	setEnvForTest(t, "GOFLAGS", "-modcacherw")

	build := func(goproxy string) error {
		setEnvForTest(t, "GOPROXY", goproxy)
		b, err := NewBuilder(projectDir, "test", false)
		require.NoError(t, err)
		_, err = b.Build("")
		return err
	}

	require.ErrorContains(t, build("off"), "go mod tidy")

	err := build(writeGoProxy(t))
	for _, d := range galaerr.Diagnostics(err) {
		if strings.Contains(d.Message, "toolchain") { // it could not be downloaded
			t.Skipf("Go toolchain unavailable in this environment: %v", d.Message)
		}
	}
	require.NoError(t, err, "the next build runs tidy again")
}
