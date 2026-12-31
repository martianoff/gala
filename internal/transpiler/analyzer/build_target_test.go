package analyzer

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGoBuildTarget(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		hostCgo bool
		want    BuildTarget
	}{
		{"the host", nil, true, BuildTarget{"linux", "amd64", true}},
		{"the host without a C compiler", nil, false, BuildTarget{"linux", "amd64", false}},
		{"another target has no cgo", map[string]string{"GOOS": "windows"}, true, BuildTarget{"windows", "amd64", false}},
		{"another architecture has none either", map[string]string{"GOARCH": "arm64"}, true, BuildTarget{"linux", "arm64", false}},
		{"unless CGO_ENABLED turns it on", map[string]string{"GOOS": "windows", "CGO_ENABLED": "1"}, false, BuildTarget{"windows", "amd64", true}},
		{"CGO_ENABLED turns it off", map[string]string{"CGO_ENABLED": "0"}, true, BuildTarget{"linux", "amd64", false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := goBuildTarget(func(k string) string { return tc.env[k] }, "linux", "amd64", func() bool { return tc.hostCgo })
			assert.Equal(t, tc.want, got)
		})
	}
	t.Run("a fully named target does not depend on the host", func(t *testing.T) {
		env := map[string]string{"GOOS": "darwin", "GOARCH": "arm64", "CGO_ENABLED": "0"}
		goenv := func(k string) string { return env[k] }
		assert.Equal(t, goBuildTarget(goenv, "linux", "amd64", func() bool { return true }),
			goBuildTarget(goenv, "windows", "arm64", func() bool { return false }))
	})
}

func TestFileInBuild(t *testing.T) {
	windows, linux := BuildTarget{"windows", "amd64", false}, BuildTarget{"linux", "arm64", true}
	cases := []struct {
		name, file, header string
		target             BuildTarget
		userTags           bool
		built, sure        bool
	}{
		{name: "no constraint", file: "a.go", target: windows, built: true, sure: true},
		{name: "a name of the target", file: "a_windows.go", target: windows, built: true, sure: true},
		{name: "a name of another", file: "a_windows.go", target: linux, sure: true},
		{name: "an architecture", file: "a_linux_amd64.go", target: linux, sure: true},
		{name: "a constraint", file: "a.go", header: "//go:build unix && arm64\n\n", target: linux, built: true, sure: true},
		{name: "a constraint and a name", file: "a_windows.go", header: "//go:build amd64\n\n", target: windows, built: true, sure: true},
		{name: "cgo", file: "a.go", header: "//go:build cgo\n\n", target: windows, sure: true},
		{name: "a release to come", file: "a.go", header: "//go:build go1.99\n\n", target: windows, sure: true},
		{name: "a release past", file: "a.go", header: "//go:build !go1.20\n\n", target: windows, sure: true},
		{name: "a tag nothing sets", file: "a.go", header: "//go:build !mytag\n\n", target: windows, built: true, sure: true},
		{name: "a tag GOFLAGS may set", file: "a.go", header: "//go:build !mytag\n\n", target: windows, userTags: true, built: true},
		{name: "a legacy line", file: "a.go", header: "// +build linux\n\n", target: windows},
		{name: "ignored by name", file: "_a.go", target: windows, sure: true},
		{name: "ignored by name, dot", file: ".a.go", target: windows, sure: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, err := parser.ParseFile(token.NewFileSet(), tc.file, tc.header+"package p\n", parser.ParseComments)
			require.NoError(t, err)
			built, sure := newFileBuild(f, tc.file).inBuild(tc.target, 25, tc.userTags)
			assert.Equal(t, tc.sure, sure, "sure")
			if tc.sure {
				assert.Equal(t, tc.built, built, "built")
			}
		})
	}
	t.Run("a release tag without a known SDK", func(t *testing.T) {
		f, err := parser.ParseFile(token.NewFileSet(), "a.go", "//go:build go1.20\n\npackage p\n", parser.ParseComments)
		require.NoError(t, err)
		_, sure := newFileBuild(f, "a.go").inBuild(windows, 0, false)
		assert.False(t, sure)
	})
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
