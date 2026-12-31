package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// markedFieldSource is a program whose main runs body with a reassigned var
// `n`, a Hook `h` and a reassignable `v`.
func markedFieldSource(body string) string {
	return `package main

struct Hook(var Run Sendable[func(int) int], var Then AsyncCallback[func(int) int], K int)

struct Box[T any](var Make Sendable[func() T], K int)

struct Outer(var In Hook)

struct Any[F any](Run Sendable[F], K int)

type AnyBlock[F any] struct {
    var Run Sendable[F]
    K int
}

sealed type Job {
    case Work(Run Sendable[func(int) int], K int)
}

struct Cell1(var V Sendable[int], K int)

struct Lazy(var Make Sendable[func() int], K int)

struct Slot[Task any](V Task)

func (s Slot[Task]) with(x Task) Slot[Task] = s.Copy(V = x)

struct Holder[T any](var V T)

func hold[Task any](x Task) Holder[Task] = Holder[Task](x)

func holdBraces[Task any](x Task) Holder[Task] = Holder[Task]{V: x}

func rehold[Task any](h Holder[Task], x Task) Holder[Task] = h.Copy(V = x)

func reset[Task any](x Task) Task {
    var h = Holder(x)
    h.V = x
    return h.V
}

func (s Slot[Task]) take(b Task) int = 1

func runTask(b Task) int = b()

func runMark[F any](f Mark[F]) int = 1

type Mark[F any] Sendable[F]

type SafePoint Sendable[Point]

struct Safe(At SafePoint, K int)

type Cell[F any] struct {
    Run Sendable[F]
    K int
}

type Task Sendable[func() int]

func same[Task any](b Task) Task = b

type BlockHook struct {
    Run Sendable[func(int) int]
    At Sendable[Point]
}

struct Point(X int)

struct Pin(var At Sendable[Point], K int)

func one(x int) int = 1

func main() {
    var n = 1
    n = n + 1
    val h = Hook(one, one, 1)
    var v = Hook(one, one, 2)
    ` + body + `
    Println(h.K, v.K, n)
}
`
}

// TestMarkedFieldSet: a function given to a `Sendable[F]` or `AsyncCallback[F]`
// field after the struct is built is checked as in the struct's literal.
func TestMarkedFieldSet(t *testing.T) {
	trans := newConcurrencyTranspiler()
	rejected := []struct{ name, body, want string }{
		{"Copy", `Println(h.Copy(Run = (x int) => x + n).K)`, `var "n"`},
		{"Copy of a callback", `Println(h.Copy(Then = (x int) => x + n).K)`, `var "n"`},
		{"an assignment", `v.Run = (x int) => x + n`, `var "n"`},
		{"an assignment to a callback", `v.Then = (x int) => x + n`, `var "n"`},
		{"an assignment with others", `v.Run, v.Then = one, (x int) => x + n`, `var "n"`},
		{"an assignment to a nested field", "var o = Outer(v)\n    o.In.Run = (x int) => x + n\n    Println(o.In.K)", `var "n"`},
		{"an assignment through a pointer", "val p = &v\n    p.Run = (x int) => x + n", `var "n"`},
		{"a generic struct's field", "var b = Box(() => 1, 1)\n    b.Make = () => n\n    Println(b.K)", `var "n"`},
		{"a by-name value", "var b = Box(() => 1, 1)\n    b.Make = n + 1\n    Println(b.K)", `var "n"`},
		{"a bare function value", "val g = (x int) => x + 1\n    v.Run = g", `function value "g"`},
		{"an assignment in parentheses", `(v.Run) = (x int) => x + n`, `var "n"`},
		{"an inferred type parameter's field", "Println(Cell(() => n, 1).K)", `var "n"`},
		{"a value field read by name", "var c = Cell1(1, 1)\n    c = Cell1(2, 2)\n    val l = Lazy(c.V, 1)\n    c.V = 5\n    Println(l.K)", `var "c"`},
		{"a value field read by name in a Copy", "var c = Cell1(1, 1)\n    c = Cell1(2, 2)\n    Println(Lazy(() => 1, 1).Copy(Make = c.V).K)", `var "c"`},
		{"an alias a local type hides", "type Task struct {\n        X int\n    }\n    Println(runTask(() => n))", `var "n"`},
		{"a function value for an inferred field", "val g = () => n\n    Println(Cell(g, 1).K)", `"g"`},
		{"a function value for an inferred parameter", "val g = () => n\n    Println(runMark(g))", `"g"`},
		{"a sealed case's Copy", "val j Job = Work(one, 1)\n    Println(j.Copy(Run = (x int) => x + n))", `var "n"`},
		{"a type parameter's field", "val g = Any[func() int]{Run: () => n, K: 1}\n    Println(g.K)", `var "n"`},
		{"a type parameter's field in block form", "var g = AnyBlock[func() int](() => 1, 1)\n    g.Run = () => n\n    Println(g.K)", `var "n"`},
		{"a struct literal", `Println(Hook{Run: (x int) => x + n, Then: one, K: 1}.K)`, `var "n"`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(markedFieldSource(tc.body), "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
			assert.Contains(t, err.Error(), tc.want)
		})
	}
	accepted := []struct{ name, body string }{
		{"a declared function", "v.Run = one\n    Println(h.Copy(Run = one).K)"},
		{"a snapshot", "val m = n\n    v.Run = (x int) => x + m\n    Println(h.Copy(Run = (x int) => x + m).K)"},
		{"another struct's marked field", "v.Run = h.Run\n    Println(h.Copy(Run = v.Run).K)"},
		{"a callback field given a Sendable one", "v.Then = h.Run"},
		{"a function value in a callback field", "val g = (x int) => x + 1\n    v.Then = g"},
		{"a value that is no function", "var p = Pin(Point(1), 1)\n    p.At = Point(n)\n    Println(p.Copy(At = Point(n)).K)"},
		{"a block-form struct's marked fields", "val b = BlockHook(one, Point(n))\n    val c = BlockHook(b.Run, b.At)\n    Println(c.At)"},
		{"a shorthand struct's marked field", "Println(Hook(v.Run, v.Then, 3).K)"},
		{"an alias of a marked value", "Println(Safe(Point(n), 1).K)"},
		{"a type parameter named like an alias", "Println(same(() => n)())"},
		{"a receiver's type parameter named like an alias", "val s = Slot(() => 1)\n    Println(s.take(() => n), s.take(b = () => n))"},
		{"a type argument named like an alias", "type Task func() int\n    var s = Holder[Task](() => n)\n    s.V = () => n + 1\n    Println(s.Copy(V = () => n).V())"},
		{"an unmarked field", "Println(h.Copy(K = n).K)"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(markedFieldSource(tc.body), "")
			require.NoError(t, err)
		})
	}
}

// TestMarkerAlias: a parameter or field whose type is an alias of the marker is
// the boundary the marker is, whichever file or package declares the alias.
func TestMarkerAlias(t *testing.T) {
	const aliases = "type Thunk Sendable[func() int]\n\ntype Later AsyncCallback[func(int) int]\n\ntype Make[T any] Sendable[func() T]\n\ntype Thunk2 Thunk\n\ntype Make2[T any] Make[T]\n\ntype Mark[F any] Sendable[F]\n"
	const uses = `
struct Hook(Run %Thunk, K int)

func run(body %Thunk) int = body()

func run2(body %Thunk2) int = body()

func later(cb %Later) Future[int] = FutureOf(1).Map(cb)

func make[T any](body %Make[T]) T = body()

func make2[T any](body %Make2[T]) T = body()

struct MarkHook(var Run %Mark[func() int], K int)

func forward(body %Thunk) Future[int] = Future(body)

func forwardIn(body %Thunk) Future[int] = Future(() => body())
`
	calls := []struct{ name, call string }{
		{"a function's parameter", "run(() => n)"},
		{"by name", "run(n + 1)"},
		{"an alias of the alias", "run2(() => n)"},
		{"a callback", "later((x int) => x + n).Get()"},
		{"a generic alias", "make(() => n)"},
		{"an alias of a generic alias", "make2(() => n)"},
		{"a struct's field", "Hook(() => n, 1).K"},
		{"a generic marker's field", "MarkHook(() => 1, 1).Copy(Run = () => n).K"},
		{"a field's Copy", "Hook(() => 1, 1).Copy(Run = () => n).K"},
	}
	layouts := []struct {
		name  string
		pkg   string
		qual  string
		files map[string]string
	}{
		{"above in the file", "app", "", nil},
		{"below in the file", "app", "", nil},
		{"above in the file", "main", "", nil},
		{"below in the file", "main", "", nil},
		{"another file", "app", "", map[string]string{"alias.gala": "package app\n\n" + aliases}},
		{"another package", "app", "lib.", map[string]string{"lib/lib.gala": "package lib\n\n" + aliases}},
	}
	for _, l := range layouts {
		source := func(call, n string) (map[string]string, string) {
			files := map[string]string{"gala.mod": "module example.com/app\n\ngala dev\n"}
			for name, text := range l.files {
				files[name] = text
			}
			imports := "import . \"martianoff/gala/concurrent\"\n"
			if l.qual != "" {
				imports += "import \"example.com/app/lib\"\n"
			}
			above, below := "", ""
			switch l.name {
			case "above in the file":
				above = "\n" + aliases
			case "below in the file":
				below = "\n" + aliases
			}
			files["run.gala"] = "package " + l.pkg + "\n\n" + imports + above + strings.ReplaceAll(uses, "%", l.qual) +
				"\nfunc " + map[string]string{"app": "Run", "main": "main"}[l.pkg] + "() {\n    " + n + "\n    Println(" + call + ")\n}\n" + below
			return files, "run.gala"
		}
		for _, tc := range calls {
			t.Run(l.pkg+", "+l.name+", "+tc.name, func(t *testing.T) {
				files, main := source(tc.call, "var n = 1\n    n = n + 1")
				_, err := transpileInModule(t, files, main)
				require.Error(t, err)
				assert.Contains(t, err.Error(), "GALA-E0037")
				assert.Contains(t, err.Error(), `var "n"`)
				files, main = source(tc.call, "val n = 1")
				_, err = transpileInModule(t, files, main)
				require.NoError(t, err, "a val may be captured")
			})
		}
	}
}

// TestBlockFormMarkedField: a marked field of a struct declared in block form
// is the boundary the same field of a shorthand struct is, wherever the struct
// is declared.
func TestBlockFormMarkedField(t *testing.T) {
	const block = "type Hook struct {\n    var Run Sendable[func() int]\n    var Then AsyncCallback[func() int]\n    K int\n}\n"
	const one = "func one() int = 1\n"
	layouts := []struct{ name, qual, above, local, below, file string }{
		{name: "above", above: block},
		{name: "below", below: block},
		{name: "in the function", local: "    type Hook struct {\n        var Run Sendable[func() int]\n        var Then AsyncCallback[func() int]\n        K int\n    }\n"},
		{name: "another file", file: "hook.gala"},
		{name: "another package", file: "lib/lib.gala", qual: "lib."},
	}
	uses := []struct{ name, code string }{
		{"positional", "Println(%Hook(() => n, one, 1).K)"},
		{"by name", "Println(%Hook(Run = one, Then = () => n, K = 1).K)"},
		{"braces", "Println(%Hook{Run: () => n, Then: one, K: 1}.K)"},
		{"Copy", "Println(%Hook(one, one, 1).Copy(Run = () => n).K)"},
		{"assignment", "var h = %Hook(one, one, 1)\n    h.Then = () => n\n    Println(h.K)"},
	}
	for _, pkg := range []string{"main", "app"} {
		for _, l := range layouts {
			if pkg == "main" && l.name == "another file" {
				continue // package main's files are named to the compiler, not found
			}
			for _, u := range uses {
				t.Run(pkg+", "+l.name+", "+u.name, func(t *testing.T) {
					build := func(n string) error {
						files := map[string]string{"gala.mod": "module example.com/app\n\ngala dev\n"}
						imports := ""
						if l.qual != "" {
							imports = "import \"example.com/app/lib\"\n\n"
							files[l.file] = "package lib\n\n" + block
						} else if l.file != "" {
							files[l.file] = "package " + pkg + "\n\n" + block
						}
						fn := "Run"
						if pkg == "main" {
							fn = "main"
						}
						files["run.gala"] = "package " + pkg + "\n\n" + imports + l.above + "\n" + one +
							"\nfunc " + fn + "() {\n" + l.local + "    " + n + "\n    " + strings.ReplaceAll(u.code, "%", l.qual) + "\n}\n\n" + l.below
						_, err := transpileInModule(t, files, "run.gala")
						return err
					}
					err := build("var n = 1\n    n = n + 1")
					require.Error(t, err)
					assert.Contains(t, err.Error(), "GALA-E0037")
					assert.Contains(t, err.Error(), `var "n"`)
					require.NoError(t, build("val n = 1"), "a val may be captured")
				})
			}
		}
	}
}

// TestLocalMarkerAlias: an alias of the marker declared in a function is the
// marker in that function, and hides a top-level alias of its name.
func TestLocalMarkerAlias(t *testing.T) {
	trans := newConcurrencyTranspiler()
	source := func(top, local string) string {
		return "package main\n\n" + top + "\n\nfunc main() {\n    var n = 1\n    n = n + 1\n    " + local +
			"\n    type Hook struct {\n        Run Thunk\n        K int\n    }\n    Println(Hook(() => n, 1).K)\n}\n"
	}
	_, err := trans.Transpile(source("", "type Thunk Sendable[func() int]"), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0037")
	_, err = trans.Transpile(source("type Thunk Sendable[func() int]", "type Thunk func() int"), "")
	require.NoError(t, err)
}

// TestBlockFormFieldMoved: a block-form struct's constructor takes a value
// moved from another marked field, wherever the struct is declared.
func TestBlockFormFieldMoved(t *testing.T) {
	const block = "type Hook struct {\n    Run Sendable[func() int]\n    K int\n}\n"
	const use = "func again(h Hook) Hook = Hook(h.Run, 2)\n"
	for name, body := range map[string]string{"above": block + "\n" + use, "below": use + "\n" + block} {
		t.Run(name, func(t *testing.T) {
			_, err := newConcurrencyTranspiler().Transpile("package main\n\n"+body, "")
			require.NoError(t, err)
		})
	}
}
