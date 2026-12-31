package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// packageVarBodies captures the package-level `total` at each kind of
// goroutine boundary.
var packageVarBodies = []struct{ name, body string }{
	{"a Future body", `Println(Future(() => total + 1).Get())`},
	{"a by-name Future body", `Println(Future(total + 1).Get())`},
	{"a Future callback", `Println(FutureOf(1).Map((x) => x + total).Get())`},
}

func packageVarRun(body, after string) string {
	return "package app\n\nimport . \"martianoff/gala/concurrent\"\n\nfunc Run() {\n    " + body + "\n}\n" + after
}

// TestPackageVarCapture: a package-level var is GALA-E0037 at a goroutine
// boundary whichever file of the package declares it, and wherever.
func TestPackageVarCapture(t *testing.T) {
	const decl = "\nvar total = 0\n"
	for _, tc := range packageVarBodies {
		layouts := []struct {
			name  string
			files map[string]string
		}{
			{"declared below", map[string]string{"run.gala": packageVarRun(tc.body, decl)}},
			{"declared in another file", map[string]string{"run.gala": packageVarRun(tc.body, ""), "state.gala": "package app\n" + decl}},
		}
		for _, l := range layouts {
			t.Run(tc.name+", "+l.name, func(t *testing.T) {
				l.files["gala.mod"] = "module example.com/app\n\ngala dev\n"
				_, err := transpileInModule(t, l.files, "run.gala")
				require.Error(t, err)
				assert.Contains(t, err.Error(), "GALA-E0037")
				assert.Contains(t, err.Error(), `var "total"`)
			})
		}
	}
}

// TestPackageVarCaptureAccepted: a package-level val of another file, and a
// local val that shadows a package-level var, are still accepted.
func TestPackageVarCaptureAccepted(t *testing.T) {
	for _, tc := range packageVarBodies {
		cases := []struct{ name, run, state string }{
			{"a val", packageVarRun(tc.body, ""), "package app\n\nval total = 3\n"},
			{"a shadowing val", packageVarRun("val total = 2\n    "+tc.body, ""), "package app\n\nvar total = 0\n"},
		}
		for _, c := range cases {
			t.Run(tc.name+", "+c.name, func(t *testing.T) {
				_, err := transpileInModule(t, map[string]string{
					"gala.mod":   "module example.com/app\n\ngala dev\n",
					"run.gala":   c.run,
					"state.gala": c.state,
				}, "run.gala")
				require.NoError(t, err)
			})
		}
	}
}
