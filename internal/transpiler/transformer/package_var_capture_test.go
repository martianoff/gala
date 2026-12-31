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

// TestPackageVarCaptureForeignDefault: a name in another package's default
// argument is that package's, not the calling package's of the same name.
func TestPackageVarCaptureForeignDefault(t *testing.T) {
	const run = "func Run() int = lib.Run()\n"
	cases := []struct{ name, run, state string }{
		{"a var above the call", "var Step = 10\n\n" + run, ""},
		{"a var in another file", run, "var Step = 10\n"},
		{"a function val in another file", run, "val Step = (x int) => x\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := transpileInModule(t, map[string]string{
				"gala.mod": "module example.com/app\n\ngala dev\n",
				"lib/lib.gala": "package lib\n\nimport . \"martianoff/gala/concurrent\"\n\nfunc Step(x int) int = x + 1\n\n" +
					"func Twice(g func(int) int) int = g(g(0))\n\n" +
					"func Run(f Future[int] = Future(() => Twice(Step))) int = f.Get()\n",
				"run.gala":   "package app\n\nimport \"example.com/app/lib\"\n\n" + tc.run,
				"state.gala": "package app\n\n" + tc.state,
			}, "run.gala")
			require.NoError(t, err)
		})
	}
}

// TestCaptureLiteralKeys: a struct literal's field name is no capture of a var
// of that name, while a map literal's key is a value.
func TestCaptureLiteralKeys(t *testing.T) {
	cases := []struct {
		name, body string
		rejected   bool
	}{
		{"a Future body", `Println(Future(() => Node{Value: 7}).Get().Value)`, false},
		{"a callback", `Println(FutureOf(1).Map((x) => Node{Value: x}).Get().Value)`, false},
		{"a named argument", `Println(FutureOf(1).Map((x) => Node(Value = x)).Get().Value)`, false},
		{"a field name that is also read", `Println(FutureOf(1).Map((x) => Node{Value: Value}).Get().Value)`, true},
		{"a map key", `Println(FutureOf(1).Map((x) => map[int]int{Value: x}).Get())`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := transpileInModule(t, map[string]string{
				"gala.mod":   "module example.com/app\n\ngala dev\n",
				"run.gala":   packageVarRun(tc.body, ""),
				"state.gala": "package app\n\nvar Value = 3\n\nstruct Node(Value int)\n",
			}, "run.gala")
			if !tc.rejected {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
			assert.Contains(t, err.Error(), `var "Value"`)
		})
	}
}
