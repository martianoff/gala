package build

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler/analyzer"
)

// TestBuild_StackTracesMapToGalaSource_UserAndImportedPackage is the end-to-end
// acceptance test for source-mapped stack traces through the `gala build`
// pipeline (Builder.Build is exactly what the `gala build` CLI command drives).
//
// It builds a two-module project where a panic (divide by zero) ORIGINATES in an
// imported GALA library function and propagates OUT through the user's own code:
//
//	boomlib/boom.gala   BoomInLib(n) => 100 / n      (panics on line 4)
//	boomapp/main.gala   callLib()    => BoomInLib(0)  (user frame, line 6)
//	                    main()       => callLib()      (user frame, line 10)
//
// The single panic's stack trace therefore contains BOTH an imported-library
// frame and user-code frames. The test asserts every frame reports a `.gala`
// source position — the library's boom.gala for the panic origin AND the user's
// main.gala for the callers — and that no generated-Go (`.gen.go`) position
// leaks through. Each file is named by its module path (example.com/boomapp/
// main.gala), the way -trimpath names a Go file, and neither the generated Go
// nor the binary holds the host directory of the sources.
//
// Two layers of proof:
//  1. Pipeline-level (always runs, CI-safe): after transpilation, the generated
//     .gen.go for BOTH the consumer and the imported library carry `//line
//     <file>.gala:<n>` directives and no leftover `__gala_line_` markers.
//  2. Binary-level (the real proof, when a usable Go toolchain is present): the
//     built executable's panic trace shows the GALA positions. If the Go build
//     cannot run in this environment (no toolchain / hermetic-SDK mismatch /
//     offline toolchain switch), that half is skipped rather than reported as a
//     feature failure.
func TestBuild_StackTracesMapToGalaSource_UserAndImportedPackage(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go toolchain not on PATH")
	}

	tmp, consumerDir := setUpBoomProject(t)
	chdirForTest(t, consumerDir)
	setEnvForTest(t, "GOFLAGS", "-p=4") // -trimpath stays on
	hostDirs := []string{tmp, filepath.ToSlash(tmp)}
	if real, err := filepath.EvalSymlinks(tmp); err == nil {
		hostDirs = append(hostDirs, real, filepath.ToSlash(real))
	}

	b, err := NewBuilder(consumerDir, "test", false)
	require.NoError(t, err)
	require.NoError(t, b.workspace.Ensure())

	// --- Layer 1: pipeline-level proof on the generated .gen.go files. ---
	require.NoError(t, b.ensureStdlib())
	require.NoError(t, b.transpileDeps())
	require.NoError(t, b.transpile())

	consumerGen := readFileString(t, filepath.Join(b.workspace.GenDir, "main.gen.go"))
	assert.Contains(t, consumerGen, "//line ",
		"consumer main.gen.go should carry //line directives:\n%s", consumerGen)
	assert.Contains(t, consumerGen, "//line example.com/boomapp/main.gala:6\n",
		"consumer directives should map to the user's main.gala:\n%s", consumerGen)
	assert.NotContains(t, consumerGen, "__gala_line_",
		"no raw markers should remain in consumer main.gen.go:\n%s", consumerGen)

	libGen := findGenFile(t, b.workspace.Dir, "boom.gen.go")
	assert.Contains(t, libGen, "//line ",
		"imported library boom.gen.go should carry //line directives:\n%s", libGen)
	assert.Contains(t, libGen, "//line example.com/boomlib/boom.gala:4\n",
		"imported library directives should map to the library's boom.gala:\n%s", libGen)
	assert.NotContains(t, libGen, "__gala_line_",
		"no raw markers should remain in imported library boom.gen.go:\n%s", libGen)
	for _, dir := range hostDirs {
		assert.NotContains(t, consumerGen, dir, "generated Go must not name the host source directory")
		assert.NotContains(t, libGen, dir, "generated Go must not name the host source directory")
	}

	// --- Layer 2: binary-level proof — build and run through Builder.Build. ---
	binPath, buildErr := b.Build("")
	if buildErr != nil {
		// A Go toolchain/version/offline problem is an environment limitation,
		// not a feature failure — the pipeline-level assertions above already
		// proved the directives are emitted. Skip rather than red.
		if isToolchainEnvError(buildErr.Error()) {
			t.Skipf("skipping binary-level check: Go toolchain unavailable/mismatched in this environment: %v", buildErr)
		}
		t.Fatalf("gala build failed: %v", buildErr)
	}
	require.NotEmpty(t, binPath)
	bin, err := os.ReadFile(binPath)
	require.NoError(t, err)
	for _, dir := range hostDirs {
		assert.NotContains(t, string(bin), dir, "the binary must not contain the host source directory")
	}

	out, runErr := runBuiltBinary(binPath)
	require.Error(t, runErr, "the program must panic; output:\n%s", out)

	assert.Contains(t, out, "integer divide by zero",
		"expected a divide-by-zero panic; output:\n%s", out)
	assert.Contains(t, out, "example.com/boomlib/boom.gala:4",
		"imported-library frame must map to the library's boom.gala source; output:\n%s", out)
	assert.Contains(t, out, "example.com/boomapp/main.gala:6",
		"user-code frame must map to the user's main.gala source; output:\n%s", out)
	assert.Contains(t, out, "example.com/boomapp/main.gala:10",
		"user-code frame must map to the user's main.gala source; output:\n%s", out)
	assert.NotContains(t, out, ".gen.go",
		"stack trace must not report generated-Go positions; output:\n%s", out)
}

// isolateUserState points HOME/USERPROFILE at a throwaway dir so the test never
// touches the developer's real ~/.gala cache.
func isolateUserState(t *testing.T) {
	t.Helper()
	isolated := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE"} {
		orig, had := os.LookupEnv(key)
		require.NoError(t, os.Setenv(key, isolated))
		key := key
		t.Cleanup(func() {
			if had {
				os.Setenv(key, orig)
			} else {
				os.Unsetenv(key)
			}
		})
	}
}

// sharedGoCache makes the Go build cache the tests of this process share, once.
var sharedGoCache = sync.OnceValues(func() (string, error) {
	return os.MkdirTemp(os.Getenv("TEST_TMPDIR"), "gocache")
})

// useSharedGoCache points GOCACHE at sharedGoCache. isolateUserState takes the
// default location away with HOME, and a go build needs a writable one; an
// empty one for each test would compile the Go standard library each time. The
// cache is keyed by what is compiled, so tests sharing it stay independent. A
// test about the cache itself uses one of its own.
func useSharedGoCache(t *testing.T) {
	t.Helper()
	dir, err := sharedGoCache()
	require.NoError(t, err)
	setEnvForTest(t, "GOCACHE", dir)
}

func TestMain(m *testing.M) {
	// The first transpile of a process points GOROOT at the SDK the type
	// importer uses. Done here, it does not undo alignGorootWithPathGo in
	// whichever test a process, or a Bazel shard, happens to run first.
	analyzer.GoSDKRoot()
	code := m.Run()
	if dir, err := sharedGoCache(); err == nil {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(os.Stderr, "removing the shared Go build cache: %v\n", err)
		}
	}
	os.Exit(code)
}

// alignGorootWithPathGo sets GOROOT to the PATH `go`'s intrinsic root so the
// tool and its standard library always agree. It queries `go env GOROOT` with
// GOROOT stripped from the query environment, so the answer is the binary's own
// root rather than any externally forced (e.g. bazel hermetic-SDK) GOROOT.
// A no-op if `go` is absent or the query fails; t.Setenv auto-restores.
func alignGorootWithPathGo(t *testing.T) {
	t.Helper()
	goBin, err := exec.LookPath("go")
	if err != nil {
		return
	}
	q := exec.Command(goBin, "env", "GOROOT")
	// Strip GOROOT so `go` reports its own root; force the local toolchain so
	// the query can't try to switch/download a version-pinned toolchain.
	q.Env = append(stripEnvVar(os.Environ(), "GOROOT"), "GOTOOLCHAIN=local")
	out, err := q.Output()
	if err != nil {
		return
	}
	if root := strings.TrimSpace(string(out)); root != "" {
		t.Setenv("GOROOT", root)
	}
}

// stripEnvVar returns env with every `KEY=...` entry removed, copying into a
// fresh slice so the caller's os.Environ() backing array is left untouched.
func stripEnvVar(env []string, key string) []string {
	prefix := key + "="
	out := make([]string, 0, len(env))
	for _, e := range env {
		if strings.HasPrefix(e, prefix) {
			continue
		}
		out = append(out, e)
	}
	return out
}

// setEnvForTest sets an environment variable for the duration of the test and
// restores the prior value on cleanup.
func setEnvForTest(t *testing.T, key, value string) {
	t.Helper()
	orig, had := os.LookupEnv(key)
	require.NoError(t, os.Setenv(key, value))
	t.Cleanup(func() {
		if had {
			os.Setenv(key, orig)
		} else {
			os.Unsetenv(key)
		}
	})
}

// chdirForTest changes the working directory for the duration of the test so the
// resolver's module discovery walks up from the project dir.
func chdirForTest(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(orig) })
}

func readFileString(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err, "reading %s", path)
	return string(data)
}

// findGenFile locates a generated .gen.go file by base name anywhere under root
// (the transpiled dependency lands in the workspace deps tree).
func findGenFile(t *testing.T, root, base string) string {
	t.Helper()
	var found string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if filepath.Base(path) == base {
			found = path
		}
		return nil
	})
	require.NotEmpty(t, found, "generated file %q not found under %s", base, root)
	return readFileString(t, found)
}

func runBuiltBinary(binPath string) (string, error) {
	cmd := exec.Command(binPath)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// isToolchainEnvError reports whether a build error is an environment/toolchain
// problem (rather than a defect in the generated code): tool/std version
// mismatch, missing toolchain, or an offline toolchain switch.
func isToolchainEnvError(msg string) bool {
	m := strings.ToLower(msg)
	for _, needle := range []string{
		"does not match go tool version",
		"go tool version",
		"downloading",
		"toolchain",
		"cannot find go",
		"executable file not found",
		"no such file or directory",
	} {
		if strings.Contains(m, needle) {
			return true
		}
	}
	return false
}

// setUpBoomProject writes the two-module project the source-map tests build,
// an imported library whose function panics and a consumer that calls it, and
// points the build at a throwaway user state and Go cache. It returns the
// directory holding both modules and the consumer's directory.
//
//	boomlib/boom.gala   BoomInLib(n) => 100 / n      (panics on line 4)
//	boomapp/main.gala   callLib()    => BoomInLib(0)  (line 6)
//	                    main()       => callLib()      (line 10)
func setUpBoomProject(t *testing.T) (tmp, consumerDir string) {
	t.Helper()
	tmp = t.TempDir()

	// Imported GALA library. `return 100 / n` is line 4 and panics when n == 0.
	libDir := filepath.Join(tmp, "boomlib")
	require.NoError(t, os.MkdirAll(libDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "gala.mod"),
		[]byte("module example.com/boomlib\n\ngala 0.0.0\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(libDir, "boom.gala"),
		[]byte("package boomlib\n\nfunc BoomInLib(n int) int {\n    return 100 / n\n}\n"), 0o644))

	// Consumer main module using the lib via a local replace.
	consumerDir = filepath.Join(tmp, "boomapp")
	require.NoError(t, os.MkdirAll(consumerDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(consumerDir, "gala.mod"),
		[]byte("module example.com/boomapp\n\ngala 0.0.0\n\nrequire example.com/boomlib v0.0.0\n\nreplace example.com/boomlib => ../boomlib\n"),
		0o644))
	// main.gala: line 6 is `return BoomInLib(0)`, line 10 is `Println(callLib())`.
	require.NoError(t, os.WriteFile(filepath.Join(consumerDir, "main.gala"),
		[]byte("package main\n\nimport . \"example.com/boomlib\"\n\nfunc callLib() int {\n    return BoomInLib(0)\n}\n\nfunc main() {\n    Println(callLib())\n}\n"),
		0o644))

	isolateUserState(t)
	useSharedGoCache(t)
	// Align GOROOT with the PATH `go`'s own root BEFORE building. Builder.Build
	// runs its OWN internal `go build`, inheriting os.Environ(); in the bazel
	// test sandbox GOROOT is forced to the hermetic rules_go SDK (go1.25.5, for
	// the transpiler's type inference) while the `go` on PATH is a different host
	// version — pairing one toolchain's tool with another's std fails ("compile:
	// version ... does not match go tool version ..."). Production `gala build`
	// inherits a consistent host GOROOT+go, so this only corrects the sandbox;
	// the Builder itself is left unchanged.
	alignGorootWithPathGo(t)
	return tmp, consumerDir
}
