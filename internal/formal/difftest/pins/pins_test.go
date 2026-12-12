// Package pins_test is the drift check of the Go texts the formal semantics'
// instances pin (docs/FORMAL_SEMANTICS.MD, M6): `factQ_eq` says the reference
// lowering writes the transformer's Go for examples/tco_factorial.gala, and
// `sw_lowerFun` that it writes the transformer's loop for `sw`. Each program
// is transpiled with this commit's transformer, its Go exported to GoCore
// JSON, and `validate pin` (formal/Validate.lean) compares it with the pinned
// GoCore term. A transformer change to the emitted text fails here, so the
// pins cannot go stale.
//
// It needs the validate binary, so its target is manual and the formal CI
// job runs it with --config=formal, which builds //formal:validate:
//
//	bazel test --config=formal //internal/formal/difftest/pins:pins_test
//
// GALA_VALIDATE_BIN, when set, names another one instead (e.g. a Lake build,
// `lake build validate` in formal/), with --test_env=GALA_VALIDATE_BIN.
package pins_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/bazelbuild/rules_go/go/runfiles"
	"github.com/bazelbuild/rules_go/go/tools/bazel"

	"martianoff/gala/internal/formal/gocoreexport"
	"martianoff/gala/internal/transpiler/fuzz/progrun"
)

const (
	validateEnv          = "GALA_VALIDATE_BIN"
	validateRlocationEnv = "GALA_VALIDATE_RLOCATION"
	swSource             = "package main\n\nfunc sw(a int, b int, n int) int = if (n == 0) a - b else sw(b, a, n - 1)\n\nfunc main() {\n    Println(sw(1, 2, 2))\n}\n"
	tcoFactorialRunfile  = "examples/tco_factorial.gala"
)

// validateBin is the validate binary: GALA_VALIDATE_BIN when set, otherwise
// the //formal:validate that --config=formal puts in the runfiles.
func validateBin(t *testing.T) string {
	if bin := os.Getenv(validateEnv); bin != "" {
		return bin
	}
	if loc := os.Getenv(validateRlocationEnv); loc != "" {
		bin, err := runfiles.Rlocation(loc)
		if err != nil {
			t.Fatalf("finding //formal:validate (%s) in the runfiles: %v", loc, err)
		}
		return bin
	}
	t.Fatalf("no validate binary: run with --config=formal, or point %s at one (`lake build validate` in formal/)\n"+
		"and pass --test_env=%s", validateEnv, validateEnv)
	return ""
}

func TestPinnedTextsAreTheTransformers(t *testing.T) {
	bin := validateBin(t)
	example, err := bazel.Runfile(tcoFactorialRunfile)
	if err != nil {
		t.Fatalf("%s is not staged: %v", tcoFactorialRunfile, err)
	}
	factorial, err := os.ReadFile(example)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ pin, file, src string }{
		{"tco_factorial", "tco_factorial.gala", string(factorial)},
		{"sw", "sw.gala", swSource},
	} {
		t.Run(c.pin, func(t *testing.T) {
			res := progrun.Transpile(t, c.src, c.file)
			if res.Panic != nil || res.Err != nil {
				t.Fatalf("transpiling %s: %v %v", c.file, res.Err, res.Panic)
			}
			doc, err := gocoreexport.Export([]gocoreexport.PackageSource{
				{Path: "main", Files: []gocoreexport.Source{{Name: "main.go", Text: res.Go}}}})
			if err != nil {
				t.Fatalf("exporting the Go of %s: %v", c.file, err)
			}
			data, err := gocoreexport.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), c.pin+".gocore.json")
			if err := os.WriteFile(path, data, 0o644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(bin, "pin", c.pin, path).CombinedOutput()
			if err != nil {
				t.Fatalf("%s\nThe transformer's Go for %s:\n%s\nUpdate the pinned text in formal/ (and the proofs on it) "+
					"to the transformer's, or fix the transformer.", out, c.file, res.Go)
			}
		})
	}
}
