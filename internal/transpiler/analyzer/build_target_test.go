package analyzer

import (
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseBuildTarget(t *testing.T) {
	assert.Equal(t, &BuildTarget{"windows", "amd64", false}, parseBuildTarget("windows\namd64\n0\n"))
	assert.Equal(t, &BuildTarget{"linux", "arm64", true}, parseBuildTarget("linux\r\narm64\r\n1\r\n"))
	for _, out := range []string{"", "linux\namd64\n", "linux\n\n1\n", "warning: x\nlinux\namd64\n1\n", "linux\namd64\nyes\n", "beos\namd64\n0\n"} {
		assert.Nil(t, parseBuildTarget(out), "%q", out)
	}
}

// TestUseBuildTarget: the target is the go command's own, set by the
// environment, whatever the host.
func TestUseBuildTarget(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go command")
	}
	withBuildTarget(t, nil)
	t.Setenv("CGO_ENABLED", "0")
	t.Setenv("GOARCH", "arm64")
	for _, goos := range []string{"windows", "linux", "darwin"} {
		t.Setenv("GOOS", goos)
		UseBuildTarget()
		assert.Equal(t, &BuildTarget{goos, "arm64", false}, buildTarget.Load())
	}
	t.Setenv("PATH", "")
	UseBuildTarget()
	assert.Nil(t, buildTarget.Load(), "no go command to ask")
}

func TestFileInBuild(t *testing.T) {
	windows, linux := BuildTarget{"windows", "amd64", false}, BuildTarget{"linux", "arm64", true}
	cases := []struct {
		name, file, header string
		target             BuildTarget
		want               truth
	}{
		{"no constraint", "a.go", "", windows, yes},
		{"a name of the target", "a_windows.go", "", windows, yes},
		{"a name of another", "a_windows.go", "", linux, no},
		{"an architecture", "a_linux_amd64.go", "", linux, no},
		{"a constraint", "a.go", "//go:build unix && arm64\n\n", linux, yes},
		{"a constraint and a name", "a_windows.go", "//go:build amd64\n\n", windows, yes},
		{"cgo off", "a.go", "//go:build cgo\n\n", windows, no},
		{"cgo on", "a.go", "//go:build cgo\n\n", linux, yes},
		{"ignored by name", "_a.go", "", windows, no},
		{"ignored by name, dot", ".a.go", "", windows, no},
		{"a legacy line", "a.go", "// +build linux\n\n", windows, unknown},
		{"a legacy line in a file of another platform", "a_linux.go", "// +build amd64\n\n", windows, no},
		// What the go command sets by rules of its own, or the user sets.
		{"a release", "a.go", "//go:build go1.26\n\n", windows, unknown},
		{"a release to come", "a.go", "//go:build !go1.99\n\n", windows, unknown},
		{"a custom tag", "a.go", "//go:build !mytag\n\n", windows, unknown},
		{"an architecture level", "a.go", "//go:build amd64 && !amd64.v1\n\n", windows, unknown},
		{"an experiment", "a.go", "//go:build goexperiment.jsonv2\n\n", windows, unknown},
		{"a compiler", "a.go", "//go:build gc\n\n", windows, unknown},
		{"assembly", "a.go", "//go:build amd64 && !race && !purego\n\n", windows, unknown},
		{"its fallback", "a.go", "//go:build !amd64 || race || purego\n\n", windows, unknown},
		// The target decides whatever the other tags are.
		{"assembly for another architecture", "a.go", "//go:build amd64 && !race && !purego\n\n", linux, no},
		{"its fallback there", "a.go", "//go:build !amd64 || race || purego\n\n", linux, yes},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := parser.ParseFile(token.NewFileSet(), tc.file, tc.header+"package p\n", parser.ParseComments)
			require.NoError(t, err)
			assert.Equal(t, tc.want, newFileBuild(f, tc.file).inBuild(tc.target))
		})
	}
}

// withBuildTarget sets the target for the test, nil for one not known.
func withBuildTarget(t *testing.T, target *BuildTarget) {
	t.Helper()
	old := buildTarget.Swap(target)
	t.Cleanup(func() { buildTarget.Store(old) })
}

// TestAnalyzeGoFilesForTarget: of two platforms' declarations of a name, the
// target's stands for it, in the same process for one target after another,
// and what only another platform declares stays known (#1963).
func TestAnalyzeGoFilesForTarget(t *testing.T) {
	if !GoImporterAvailable() {
		t.Skip("no Go SDK")
	}
	dir := t.TempDir()
	for name, src := range map[string]string{
		"h_linux.go":   "type Handle struct{ Fd string }\n\nfunc (h (Handle)) Next() string { return h.Fd }\n\nfunc Open() string { return \"\" }\n\nfunc OnlyLinux() int { return 1 }\n\nconst (\n\tA = \"a\"\n\tB = iota\n)\n",
		"h_windows.go": "type Handle struct{ Fd int }\n\nfunc (h Handle) Next() int { return h.Fd }\n\nfunc Open() int { return 0 }\n\nconst A = 1\n",
		"_old.go":      "type Handle struct{ Fd bool }\n\nfunc Stub() int { return 1 }\n",
	} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("package p\n\n"+src), 0o644))
	}
	fd := func() string { return AnalyzeGoFiles(dir, "example.com/p").Types["p.Handle"].Fields["Fd"].String() }
	open := func() string { return AnalyzeGoFiles(dir, "example.com/p").Functions["p.Open"].Returns[0].String() }
	for range 2 {
		withBuildTarget(t, &BuildTarget{"windows", "amd64", false})
		assert.Equal(t, "int", fd())
		assert.Equal(t, "int", open())
		info := AnalyzeGoFiles(dir, "example.com/p")
		assert.Contains(t, info.Functions, "p.OnlyLinux")
		assert.Contains(t, info.Functions, "p.Stub")
		withBuildTarget(t, &BuildTarget{"linux", "amd64", false})
		assert.Equal(t, "string", fd())
		assert.Equal(t, "string", open())
	}
	// Neither is built for darwin: as without a target, the first is taken.
	withBuildTarget(t, nil)
	unknown := fd()
	withBuildTarget(t, &BuildTarget{"darwin", "arm64", false})
	assert.Equal(t, unknown, fd())
}

func TestGoSDKIdentityNamesTheTarget(t *testing.T) {
	withBuildTarget(t, nil)
	unknown, tag := GoSDKIdentity(), goSDKTag()
	seen := map[string]bool{unknown: true}
	tags := map[string]bool{tag: true}
	for _, target := range []BuildTarget{{"windows", "amd64", false}, {"linux", "amd64", false}, {"linux", "arm64", false}, {"linux", "amd64", true}} {
		withBuildTarget(t, &target)
		assert.False(t, seen[GoSDKIdentity()], "%v shares a key", target)
		assert.False(t, tags[goSDKTag()], "%v shares a cache", target)
		seen[GoSDKIdentity()], tags[goSDKTag()] = true, true
	}
}
