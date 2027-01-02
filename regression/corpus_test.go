package regression

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/bazelbuild/rules_go/go/runfiles"

	"martianoff/gala/internal/pinnedgo"
	"martianoff/gala/internal/regress"
)

// TestCorpus builds and runs every program in testdata with the gala binary of
// this tree (README.md).
func TestCorpus(t *testing.T) {
	gala, err := runfiles.Rlocation(os.Getenv("GALA_BIN"))
	if err != nil {
		t.Fatal(err)
	}
	programs, err := regress.Load("testdata")
	if err != nil {
		t.Fatal(err)
	}
	r, err := regress.NewRunner(regress.Config{
		Gala:   gala,
		GoRoot: pinnedgo.Root(t, os.Getenv("GO_SDK_MARKER")),
		// The build cache of internal/transpiler/fuzz/progrun: the two share
		// it where the sandbox does not give each test a /tmp of its own.
		GoCache: filepath.Join(os.TempDir(), "gala-fuzz-gocache"),
		Work:    t.TempDir(),
	})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	outcomes, err := r.Run(programs)
	if err != nil {
		t.Fatal(err)
	}
	problems := 0
	for _, p := range programs {
		if problem := p.Check(outcomes[p.Name]); problem != "" {
			problems++
			t.Errorf("%s: %s", p.Name, problem)
		}
	}
	fmt.Println(regress.Summary(programs, len(programs), problems, time.Since(start)))
}
