// Package pinnedgo finds the Go SDK MODULE.bazel pins on disk, for tests that
// run its go command. The go on the host's PATH may be another release.
package pinnedgo

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bazelbuild/rules_go/go/runfiles"
)

// Root returns the Go SDK on disk whose root marker file is marker, a
// runfiles path. The runfiles hold only part of the SDK, as links or, on
// Windows, copies; the whole SDK is where the runfiles manifest, or the
// marker's link, leads.
func Root(tb testing.TB, marker string) string {
	tb.Helper()
	candidates := []string{}
	for _, m := range []string{os.Getenv("RUNFILES_MANIFEST_FILE"), filepath.Join(os.Getenv("RUNFILES_DIR"), "MANIFEST")} {
		if m == "" {
			continue
		}
		if r, err := runfiles.New(runfiles.ManifestFile(m)); err == nil {
			if p, err := r.Rlocation(marker); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	if p, err := runfiles.Rlocation(marker); err == nil {
		if p, err := filepath.EvalSymlinks(p); err == nil {
			candidates = append(candidates, p)
		}
	}
	for _, c := range candidates {
		// The go command's own sources, which the runfiles never hold.
		root := filepath.Dir(c)
		if info, err := os.Stat(filepath.Join(root, "src", "cmd", "go")); err == nil && info.IsDir() {
			return root
		}
	}
	tb.Fatalf("no Go SDK with sources at %v", candidates)
	return ""
}
