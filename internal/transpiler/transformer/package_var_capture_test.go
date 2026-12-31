package transformer_test

import (
	"path"
	"strings"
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
		{"a function val that captures a var", "var total = 1\n\nval Step = (x int) => x + total\n\n" + run, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := transpileInModule(t, map[string]string{
				"gala.mod": "module example.com/app\n\ngala dev\n",
				"lib/lib.gala": "package lib\n\nimport . \"martianoff/gala/concurrent\"\n\nfunc Step(x int) int = x + 1\n\n" +
					"func Twice(g func(int) int) int = g(g(0))\n\n" +
					"func Run(f Future[int] = Future(() => Twice(Step)), g Future[int] = FutureOf(1).Map(Step)) int = f.Get() + g.Get()\n",
				"run.gala":   "package app\n\nimport \"example.com/app/lib\"\n\n" + tc.run,
				"state.gala": "package app\n\n" + tc.state,
			}, "run.gala")
			require.NoError(t, err)
		})
	}
}

// TestCaptureLiteralKeys: a struct literal's field name is no capture of a var
// of that name, whatever declares the struct, while a map literal's key is a
// value.
func TestCaptureLiteralKeys(t *testing.T) {
	cases := []struct {
		name, body, want string // want is what the GALA-E0037 names, "" for none
	}{
		{"a Future body", `Println(Future(() => Node{Value: 7}).Get().Value)`, ""},
		{"a callback", `Println(FutureOf(1).Map((x) => Node{Value: x}).Get().Value)`, ""},
		{"a named argument", `Println(FutureOf(1).Map((x) => Node(Value = x)).Get().Value)`, ""},
		{"a type over a struct", `Println(FutureOf(1).Map((x) => Leaf{Value: x}).Get().Value)`, ""},
		{"a Go struct", `Println(FutureOf("a").Map((x) => http.Cookie{Name: x}).Get().Name)`, ""},
		{"the package's own Go struct", `Println(FutureOf(1).Map((x) => GoPoint{Value: x}).Get().Value)`, ""},
		{"a local struct", "type Spot struct { Value int }\n    Println(FutureOf(1).Map((x) => Spot{Value: x}).Get().Value)", ""},
		{"a field read beside a key of the same name", `Println(Future(() => View{model: model.team}).Get().model)`, ""},
		{"a field name that is also read", `Println(FutureOf(1).Map((x) => Node{Value: Value}).Get().Value)`, `var "Value"`},
		{"a map key", `Println(FutureOf(1).Map((x) => map[int]int{Value: x}).Get())`, `var "Value"`},
		{"a named map's key", `Println(FutureOf(1).Map((x) => Counts{Value: x}).Get())`, `var "Value"`},
		{"a Go struct under an import alias", `Println(FutureOf("a").Map((x) => h.Cookie{Name: x}).Get().Name)`, ""},
		{"a generic struct", `Println(FutureOf(1).Map((x) => Box[int]{Value: x}).Get().Value)`, ""},
		{"a generic map's key", `Println(FutureOf(1).Map((x) => Table[int, int]{Value: x}).Get())`, `var "Value"`},
		{"a generic Go map's key", `Println(FutureOf(1).Map((x) => GoTable[int, int]{Value: x}).Get())`, `var "Value"`},
		{"another package's map's key", `Println(FutureOf(1).Map((x) => l.Counts{Value: x}).Get())`, `var "Value"`},
		{"another package's generic map's key", `Println(FutureOf(1).Map((x) => l.Table[int, int]{Value: x}).Get())`, `var "Value"`},
		{"a struct the closure declares", "Println(Future(() => {\n        type Counts struct { Value int }\n        val c = Counts{Value: 1}\n        return c.Value\n    }).Get())", ""},
		{"the key of a map type the closure declares", "Println(Future(() => {\n        type Tally map[int]int\n        val m = Tally{Value: 1}\n        return m[3]\n    }).Get())", `var "Value"`},
		{"a local type over a struct", "type Twig Node\n    Println(FutureOf(1).Map((x) => Twig{Value: x}).Get().Value)", ""},
		{"the key of a local type over a map type", "type Tally Counts\n    Println(FutureOf(1).Map((x) => Tally{Value: x}).Get())", `var "Value"`},
		{"an interpolated literal of a struct the closure declares", "Println(FutureOf(1).Map((x) => {\n        type Counts struct { Value int }\n        return s\"${Counts{Value: x}.Value}\"\n    }).Get())", ""},
		{"the key of an interpolated map type the closure declares", "Println(Future(() => {\n        type Tally map[int]int\n        return s\"${Tally{Value: 1}}\"\n    }).Get())", `var "Value"`},
		{"an arm's name bound beside a field of the same name", "Println(FutureOf(1).Map(if (model.team == \"\") {\n        val n = Node{Value: 1}\n        val (Value, b) = pair()\n        (x int) => x + Value + b + n.Value\n    } else (x int) => x).Get())", ""},
		{"a Go map's key", `Println(FutureOf("a").Map((x) => url.Values{Name: go_interop.SliceOf(x)}).Get())`, `var "Name"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			imports := "import (\n    . \"martianoff/gala/concurrent\"\n"
			for _, pkg := range []string{"martianoff/gala/go_interop", "net/http", "net/url"} {
				if strings.Contains(tc.body, path.Base(pkg)+".") {
					imports += "    \"" + pkg + "\"\n"
				}
			}
			for alias, pkg := range map[string]string{"h": "net/http", "l": "example.com/app/lib"} {
				if strings.Contains(tc.body, " "+alias+".") {
					imports += "    " + alias + " \"" + pkg + "\"\n"
				}
			}
			_, err := transpileInModule(t, map[string]string{
				"lib/lib.gala": "package lib\n\ntype Counts map[int]int\n\ntype Table[K comparable, V any] map[K]V\n",
				"go.mod":       "module example.com/app\n\ngo 1.25\n",
				"gala.mod":     "module example.com/app\n\ngala dev\n",
				"run.gala":     "package app\n\n" + imports + ")\n\nfunc Run(model AppModel) {\n    " + tc.body + "\n}\n",
				"state.gala": "package app\n\nvar Value = 3\n\nvar Name = \"n\"\n\nstruct Node(Value int)\n\n" +
					"type Leaf Node\n\ntype Counts map[int]int\n\ntype Table[K comparable, V any] map[K]V\n\n" +
					"struct Box[T any](Value T)\n\nstruct View(model string)\n\nfunc pair() Tuple[int, int] = (1, 2)\n\n" +
					"struct AppModel(team string, var attempts int)\n",
				"point.go": "package app\n\ntype GoPoint struct{ Value int }\n\ntype GoTable[K comparable, V any] map[K]V\n",
			}, "run.gala")
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

// TestPackageFuncValueCapture: a package-level function value that captures a
// package var is GALA-E0037 as a Future's callback, whichever file of the
// package declares it, and wherever.
func TestPackageFuncValueCapture(t *testing.T) {
	cases := []struct{ name, decls, callback, want string }{
		{"a lambda", "val bump = (x int) => x + total", "bump", `var "total"`},
		{"called in the callback", "val bump = (x int) => x + total", "(x) => bump(x)", `var "total"`},
		{"a second name", "val g = (x int) => x + total\n\nval bump = g", "bump", `var "total"`},
		{"a lambda calling another", "val g = (x int) => x + total\n\nval bump = (x int) => g(x)", "bump", `var "total"`},
		{"chosen by an if", "val bump = if (on) (x int) => x + total else (x int) => x", "bump", `var "total"`},
		{"in parentheses", "val bump = ((x int) => x + total)", "bump", `var "total"`},
		{"held in a var", "var bump = (x int) => x + total", "bump", `var "total"`},
		{"chosen by an if with blocks", "val bump = if (on) { (x int) => x + total } else { (x int) => x }", "bump", `var "total"`},
		{"chosen by a match", "val bump = limit match {\n    case 1 => (x int) => x + total\n    case _ => (x int) => x\n}", "bump", `var "total"`},
		{"chosen by a match with blocks", "val bump = limit match {\n    case 1 => {\n        val k = 1\n        (x int) => x + k + total\n    }\n    case _ => (x int) => x\n}", "bump", `var "total"`},
		{"one of a tuple", "val (bump, idle) = ((x int) => x + total, (x int) => x)", "bump", `var "total"`},
		{"the other of a tuple", "val (idle, bump) = ((x int) => x + total, (x int) => x)", "bump", ""},
		{"a pattern named like the var", "val bump = limit match {\n    case total => (x int) => x + total\n}", "bump", ""},
		{"a local named like the var", "val bump = if (on) {\n    val total = 1\n    (x int) => x + total\n} else { (x int) => x }", "bump", ""},
		{"chosen by a nested if", "val bump = if (on) {\n    if (limit > 1) { (x int) => x + total } else { (x int) => x }\n} else { (x int) => x }", "bump", `var "total"`},
		{"a block that also reads the var", "val bump = if (on) {\n    val k = total\n    (x int) => x + total + k\n} else { (x int) => x }", "bump", `var "total"`},
		{"a block's val", "val bump = if (on) {\n    val g = (x int) => x + total\n    g\n} else { (x int) => x }", "bump", `var "total"`},
		{"a block that reads the var once", "val bump = if (on) {\n    val k = total\n    (x int) => x + k\n} else { (x int) => x }", "bump", ""},
		{"a block's val hiding another", "val g = (x int) => x + total\n\nval bump = if (on) {\n    val g = (x int) => x\n    g\n} else { (x int) => x }", "bump", ""},
		{"a typed pattern named like the var", "val bump = limit match {\n    case total: int => (x int) => x + total\n}", "bump", ""},
		{"no var", "val bump = (x int) => x + 1", "bump", ""},
		{"a val", "val bump = (x int) => x + limit", "bump", ""},
		{"a parameter named like the var", "val bump = (total int) => total + 1", "bump", ""},
		{"a var read once", "val bump = adder(total)", "bump", ""},
		{"the value a function var has", "var g = (x int) => x\n\nval bump = g", "bump", ""},
	}
	const head = "package app\n\nimport . \"martianoff/gala/concurrent\"\n\n"
	for _, tc := range cases {
		run := "func Run() {\n    Println(FutureOf(1).Map(" + tc.callback + ").Get())\n}\n"
		decls := "\nvar total = 0\n\nval on = true\n\nval limit = 3\n\nfunc adder(k int) func(int) int = (x) => x + k\n\n" + tc.decls + "\n"
		for layout, files := range map[string]map[string]string{
			"declared above":           {"run.gala": head + decls + "\n" + run},
			"declared below":           {"run.gala": head + run + decls},
			"declared in another file": {"run.gala": head + run, "state.gala": "package app\n" + decls},
		} {
			t.Run(tc.name+", "+layout, func(t *testing.T) {
				files["gala.mod"] = "module example.com/app\n\ngala dev\n"
				_, err := transpileInModule(t, files, "run.gala")
				if tc.want == "" {
					require.NoError(t, err)
					return
				}
				require.Error(t, err)
				assert.Contains(t, err.Error(), "GALA-E0037")
				assert.Contains(t, err.Error(), tc.want)
			})
		}
	}
}

// TestCallbackArmAssigned: a callback chosen by an if whose block yields a
// function variable is GALA-E0037 when a function literal or a for header in
// the block gives that variable a function capturing a var.
func TestCallbackArmAssigned(t *testing.T) {
	trans := newConcurrencyTranspiler()
	cases := []struct {
		name, arm string
		captures  bool
	}{
		{"a closure assigns it", "val taint = () => { h = (x int) => x + n }\n        taint()", true},
		{"a closure that returns assigns it", "val taint = () => {\n            h = (x int) => x + n\n            return 1\n        }\n        Println(taint())", true},
		{"a for's post statement assigns it", "for i := 0; i < 1; h = (x int) => x + n {\n            Println(i)\n            break\n        }", true},
		{"a closure assigns a harmless one", "val taint = () => { h = (x int) => x + 1 }\n        taint()", false},
		{"a closure assigns its own", "val taint = () => {\n            var h = (x int) => x\n            h = (x int) => x + n\n            Println(h(1))\n        }\n        taint()", false},
		{"a closure's parameter hides the var", "val taint = (n int) => { h = (x int) => x + n }\n        taint(1)", false},
		{"it is replaced after the closure ran", "val taint = () => { h = (x int) => x + n }\n        taint()\n        h = (x int) => x", false},
		{"a placeholder in an earlier statement", "val k = twice(_ * 2)\n        Println(k)\n        _ = one(1)", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(`package main

import . "martianoff/gala/concurrent"

func one(x int) int = x

func twice(f func(int) int) int = f(f(1))

func main() {
    var n = 1
    n = n + 1
    val f = FutureOf(1).Map(if (n > 1) {
        var h = (x int) => x
        `+tc.arm+`
        h
    } else (x int) => x)
    Println(f.Get())
}
`, "")
			if !tc.captures {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
			assert.Contains(t, err.Error(), `var "n"`)
		})
	}
}
