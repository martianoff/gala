package build

import (
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBuildTakesTheTargetsGoFiles builds, for one target after another in the
// same workspace, a project whose .go files declare a type and a function once
// per platform. Each build uses the target's declarations, whatever the host,
// and a warm cache does not serve another target's (#1963).
func TestBuildTakesTheTargetsGoFiles(t *testing.T) {
	const portable = "package main\n\nfunc main() {\n    val fd = Open().Fd\n    Println(Some(fd).Map((x) => Use(x)).GetOrElse(0))\n}\n"
	projectDir := newForeignGenGoProject(t, "example.com/split", map[string]string{"main.gala": portable})
	chdirForTest(t, projectDir)
	write := func(name, src string) {
		require.NoError(t, os.WriteFile(filepath.Join(projectDir, name), []byte(src), 0o644))
	}
	// A program valid for one platform only is written for each: Fd is an int
	// on windows and a string on linux and darwin.
	write("handle_unix.go", "//go:build unix\n\npackage main\n\ntype Handle struct{ Fd string }\n\nfunc Open() Handle { return Handle{Fd: \"a\"} }\n\nfunc Use(s string) int { return len(s) }\n")
	write("handle_windows.go", "package main\n\ntype Handle struct{ Fd int }\n\nfunc Open() Handle { return Handle{Fd: 1} }\n\nfunc Use(n int) int { return n }\n")
	write("_handle.go", "package main\n\ntype Handle struct{ Fd bool }\n")
	const windowsOnly = "package main\n\nfunc main() {\n    val h = Handle(Fd = 3)\n    Println(h.Fd + 1, Some(h.Fd).Map((x) => x + 1))\n}\n"
	const unixOnly = "package main\n\nfunc main() {\n    val h = Handle(Fd = \"a\")\n    Println(h.Fd.Size(), Some(h.Fd).Map((x) => s\"$x!\"))\n}\n"

	t.Setenv("GOARCH", "amd64")
	t.Setenv("CGO_ENABLED", "0")
	build := func(goos string) (string, error) {
		t.Setenv("GOOS", goos)
		b, err := NewBuilder(projectDir, "test", false)
		require.NoError(t, err)
		return b.Build(filepath.Join(projectDir, "out-"+goos))
	}
	isFor := map[string]func(string) error{
		"linux":   func(p string) error { f, err := elf.Open(p); closeIf(f, err); return err },
		"windows": func(p string) error { f, err := pe.Open(p); closeIf(f, err); return err },
		"darwin":  func(p string) error { f, err := macho.Open(p); closeIf(f, err); return err },
	}
	// The source stays the same while the target changes, back and forth.
	for _, goos := range []string{"windows", "linux", "darwin", "windows"} {
		bin, err := build(goos)
		require.NoError(t, err, goos)
		require.NoError(t, isFor[goos](bin), "%s is not a %s binary", bin, goos)
	}
	write("main.gala", windowsOnly)
	_, err := build("windows")
	require.NoError(t, err)
	_, err = build("linux")
	require.Error(t, err, "Fd is a string on linux")
	_, err = build("windows")
	require.NoError(t, err)
	write("main.gala", unixOnly)
	for _, goos := range []string{"linux", "darwin"} {
		_, err = build(goos)
		require.NoError(t, err, goos)
	}
}

// TestBuildLeavesOtherTagsToGo: whether a file with a tag that is not the
// target's is compiled is the go command's to say. Of two files split on one,
// the first declaration is taken, as without a target, with a cache warm from a
// build with other GOFLAGS too.
func TestBuildLeavesOtherTagsToGo(t *testing.T) {
	const program = "package main\n\nfunc main() {\n    val fd = Open().Fd\n    Println(Some(fd).Map((x) => Use(x)).GetOrElse(0))\n}\n"
	split := func(t *testing.T, first, second string) string {
		return newForeignGenGoProject(t, "example.com/tags", map[string]string{
			"main.gala": program,
			"a.go":      "//go:build " + first + "\n\npackage main\n\ntype Handle struct{ Fd string }\n\nfunc Open() Handle { return Handle{Fd: \"abc\"} }\n\nfunc Use(s string) int { return len(s) }\n",
			"b.go":      "//go:build " + second + "\n\npackage main\n\ntype Handle struct{ Fd int }\n\nfunc Open() Handle { return Handle{Fd: 100} }\n\nfunc Use(n int) int { return n }\n",
		})
	}
	build := func(t *testing.T, projectDir string) error {
		t.Helper()
		b, err := NewBuilder(projectDir, "test", false)
		require.NoError(t, err)
		_, err = b.Build(filepath.Join(projectDir, "out"))
		return err
	}
	t.Setenv("GOOS", "linux")
	t.Setenv("GOARCH", "amd64")
	t.Setenv("GOAMD64", "v1")
	t.Setenv("CGO_ENABLED", "0")
	t.Run("an architecture level", func(t *testing.T) {
		projectDir := split(t, "!amd64 || amd64.v1", "amd64 && !amd64.v1")
		chdirForTest(t, projectDir)
		require.NoError(t, build(t, projectDir))
	})
	for _, flags := range []string{"-tags=purego", "'-tags=purego'"} {
		t.Run("GOFLAGS "+flags, func(t *testing.T) {
			projectDir := split(t, "!amd64 || race || purego", "amd64 && !race && !purego")
			chdirForTest(t, projectDir)
			_ = build(t, projectDir) // the other file's: only to warm the cache
			t.Setenv("GOFLAGS", flags)
			require.NoError(t, build(t, projectDir))
		})
	}
}

func closeIf(f interface{ Close() error }, err error) {
	if err == nil {
		f.Close()
	}
}
