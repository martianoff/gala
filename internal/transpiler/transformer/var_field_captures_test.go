package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// varFieldSource is a program whose Runner holds functions with a
// `Sendable[F]` and an `AsyncCallback[F]` parameter, in `var` fields or, with
// mutable unset, in `val` ones, and whose main runs body with a Runner r, a
// reassigned var n and a mutable array buf.
func varFieldSource(mutable bool, body string) string {
	src := `package main

import cm "martianoff/gala/collection_mutable"

struct Runner(
    var Start func(Sendable[func() int], int) int,
    var After func(AsyncCallback[func(int) int]) int,
    var Plain func(func() int) int,
)

struct Pool(var Runner Runner)

func plus(a int, b int) int = a + b

func one() int = 1

func constant(n int) func() int = () => n

func forward(r Runner, work Sendable[func() int]) int = r.Start(work, 0)

func (r *Runner) Go(k int) int = r.Start(() => k, 0)

func main() {
    var r = Runner((b, k) => b() + k, (cb) => cb(1), (b) => b())
    val pool = Pool(r)
    val p = &r
    var n = 1
    n = n + 1
    val k = n
    val buf = cm.ArrayOf(1, 2)
    BODY
    Println(n, k, buf.Size(), pool.Runner.Plain(() => 1), p.Go(2))
}
`
	if !mutable {
		for _, f := range []string{"Start", "After", "Plain"} {
			src = strings.Replace(src, "var "+f, f, 1)
		}
	}
	return strings.Replace(src, "BODY", body, 1)
}

// TestVarFieldCaptures checks that a closure passed to a function held in a
// `var` struct field is checked for unsafe captures as one passed to a
// function in a `val` field is (#1913): every capture for a `Sendable[F]`
// parameter, a reassignable var for an `AsyncCallback[F]` one.
func TestVarFieldCaptures(t *testing.T) {
	trans := newConcurrencyTranspiler()
	cases := []struct {
		name, body string
		capture    string // "" when the program is accepted
	}{
		{"a reassigned var", "Println(r.Start(() => n, 0))", `"n"`},
		{"a var the closure assigns", "Println(r.Start(() int => { n = n + 1; return n }, 0))", `"n"`},
		{"by name", "Println(r.Start(n + 1, 0))", `"n"`},
		{"a mutable value", "Println(r.Start(() => buf.Size(), 0))", `"buf"`},
		{"through a pointer", "Println(p.Start(() => n, 0))", `"n"`},
		{"of a nested struct", "Println(pool.Runner.Start(() => n, 0))", `"n"`},
		{"a callback's reassigned var", "Println(r.After((x) => x + n))", `"n"`},
		{"a callback's placeholder lambda", "Println(r.After(_ + n))", `"n"`},

		{"a function value", "val work = () => 1\n    Println(r.Start(work, 0))", `"work"`},
		{"a function a call makes of a var", "Println(r.Start(constant(n), 0))", `"n"`},

		{"a function marked Sendable", "Println(forward(r, () => 1))", ""},
		{"a declared function", "Println(r.Start(one, 0))", ""},
		{"a snapshot", "Println(r.Start(() => k, 0))", ""},
		{"no capture", "Println(r.Start(() => 1, 0), r.Start(2, 0))", ""},
		{"a parameter that is no boundary", "Println(r.Plain(() => n), r.Start(() => 1, n))", ""},
		{"a callback's mutable value", "Println(r.After((x) => x + buf.Size()))", ""},
		{"a callback's snapshot", "Println(r.After((x) => x + k))", ""},
	}
	for _, tc := range cases {
		for _, field := range []string{"var", "val"} {
			t.Run(field+" field/"+tc.name, func(t *testing.T) {
				_, err := trans.Transpile(varFieldSource(field == "var", tc.body), "")
				if tc.capture == "" {
					require.NoError(t, err)
					return
				}
				var semErr *galaerr.SemanticError
				require.ErrorAs(t, err, &semErr)
				assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
				assert.Contains(t, semErr.Msg, tc.capture)
			})
		}
	}
}

// TestVarFieldCaptureMigration: a program that captures a reassigned var for a
// `var` field's Sendable parameter, which compiled before the check, is
// rejected, and compiles with the value snapshotted into a val.
func TestVarFieldCaptureMigration(t *testing.T) {
	const program = `package main

struct Worker(var Run func(Sendable[func() int]) int)

func main() {
    val w = Worker((body) => body())
    var limit = 10
    limit = limit * 2
    CALL
}
`
	trans := newConcurrencyTranspiler()
	_, err := trans.Transpile(strings.Replace(program, "CALL", "Println(w.Run(() => limit + 1))", 1), "")
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
	_, err = trans.Transpile(strings.Replace(program, "CALL", "val snapshot = limit\n    Println(w.Run(() => snapshot + 1))", 1), "")
	require.NoError(t, err)
}

// TestVarFieldCaptureRace is the racing program of #1913.
func TestVarFieldCaptureRace(t *testing.T) {
	_, err := newConcurrencyTranspiler().Transpile(`package main

import . "martianoff/gala/concurrent"

struct Runner(var Start func(Sendable[func() int], ExecutionContext) Future[int])

func main() {
    val r = Runner(FutureOn[int])
    var total = 0
    val bump = 10000000
    val a = r.Start(() int => {
        for i := 0; i < bump; i++ {
            total = total + 1
        }
        total
    }, GlobalEC())
    for i := 0; i < bump; i++ {
        total = total + 1
    }
    a.Get()
    Println(total)
}
`, "")
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
	assert.Contains(t, semErr.Msg, `reassignable var "total"`)
}

// TestFieldCaptureForms checks the capture check on a function held in a
// struct field, `var` or `val`, however the field and its type are declared,
// and on any argument of a variadic parameter (#1934).
func TestFieldCaptureForms(t *testing.T) {
	const start = "func(Sendable[func() int]) int"
	const viaStart = "val r = R(Start = (b) => b())\n    Println(r.Start(CLOSURE))"
	const viaAll = "val r = R(All = (bs) => 0)\n    Println(r.All(CLOSURE))"
	forms := []struct{ name, above, below, body string }{
		{"block form", "type R struct {\n    KW Start " + start + "\n}", "", viaStart},
		{"block form below", "", "type R struct {\n    KW Start " + start + "\n}", viaStart},
		{"block form, callback", "type R struct {\n    KW Start func(AsyncCallback[func() int]) int\n}", "", viaStart},
		{"local struct", "", "", "type R struct {\n        KW Start " + start + "\n    }\n    " + viaStart},
		{"alias", "type Starter " + start + "\n\nstruct R(KW Start Starter)", "", viaStart},
		{"alias below", "struct R(KW Start Starter)", "type Starter " + start, viaStart},
		{"alias of an alias", "type Base " + start + "\n\ntype Starter Base\n\nstruct R(KW Start Starter)", "", viaStart},
		{"alias in block form", "type Starter " + start + "\n\ntype R struct {\n    KW Start Starter\n}", "", viaStart},
		{"a function the field's function returns", "type R struct {\n    KW Make func() func(Sendable[func() int]) int\n}", "",
			"val r = R(Make = () => (b) => b())\n    Println(r.Make()(CLOSURE))"},
		{"generic struct", "type R[T any] struct {\n    KW Start func(Sendable[func() T]) T\n}", "",
			"val r = R[int](Start = (b) => b())\n    Println(r.Start(CLOSURE))"},
		{"generic struct, marked type argument", "struct R[F any](KW Start func(AsyncCallback[F]) int)", "",
			"val r = R[func() int](Start = (b) => b())\n    Println(r.Start(CLOSURE))"},
		{"alias a function returns", "type Starter " + start + "\n\nfunc mk() Starter = (b) => b()\n\nstruct R(KW N int)", "", "Println(mk()(CLOSURE), R(1).N)"},
		{"later variadic argument", "struct R(KW All func(...Sendable[func() int]) int)", "", strings.Replace(viaAll, "CLOSURE", "() => 1, CLOSURE", 1)},
	}
	trans := newConcurrencyTranspiler()
	for _, form := range forms {
		for _, kw := range []string{"var", "val"} {
			t.Run(kw+" field/"+form.name, func(t *testing.T) {
				source := func(closure string) string {
					src := "package main\n\n" + form.above + "\n\nfunc main() {\n    var n = 1\n    n = n + 1\n    val k = n\n    " +
						form.body + "\n    Println(n, k)\n}\n\n" + form.below + "\n"
					return strings.NewReplacer("KW ", kw+" ", "CLOSURE", closure).Replace(src)
				}
				_, err := trans.Transpile(source("() => n"), "")
				var semErr *galaerr.SemanticError
				require.ErrorAs(t, err, &semErr)
				assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
				assert.Contains(t, semErr.Msg, `"n"`)
				_, err = trans.Transpile(source("() => k"), "")
				require.NoError(t, err)
			})
		}
	}
}

// TestWrittenTypeOnlyChecked checks that a boundary parameter in a same-file
// alias or a block-form field is its function type to everything but the
// capture check: a lambda forwards it, reads its fields and yields it, and a
// match or if picks between it and a function of the plain type.
func TestWrittenTypeOnlyChecked(t *testing.T) {
	out, err := newConcurrencyTranspiler().Transpile(`package main

struct Point(X int, Y int)

type Starter func(Sendable[func() int]) int

type Reader func(Sendable[Point]) int

type Getter func() func(Sendable[func() int]) int

type Q struct {
    Start func(Sendable[func() int]) int
    Make func() Sendable[Point]
}

func run(f func() int) int = f()

func plain(b func() int) int = b()

func pick(q Q, n int) func(func() int) int = n match {
    case 0 => q.Start
    case _ => plain
}

func choose(q Q, c bool) func(func() int) int = if (c) q.Start else plain

func call(g Getter) int = g()(() => 1)

func twice(g Getter) int = call(g) + call(g)

func main() {
    val s Starter = (b) => run(b)
    val f Reader = (p) => p.X
    val q = Q(Start = (b) => run(b), Make = () => Point(5, 6))
    Println(s(() => 1), f(Point(3, 4)), pick(q, 0)(() => 2), choose(q, true)(() => 3), q.Make().X)
    Println(twice(() => (b) => b()))
}
`, "")
	require.NoError(t, err)
	assert.Contains(t, out, "return run(b)")
	assert.Contains(t, out, "return p.X.Get()")
	assert.Contains(t, out, "q.Make.Get()().X.Get()")
	assert.Contains(t, out, "return call(g) + call(g)")
	assert.NotContains(t, out, "Sendable")
}

// TestPackageValLocalStruct checks that a val whose initializer declares a
// block-form struct keeps its inferred type.
func TestPackageValLocalStruct(t *testing.T) {
	_, err := newConcurrencyTranspiler().Transpile(`package main

import . "martianoff/gala/collection_immutable"

val Sizes = ArrayOf(1, 2).Map((x int) int => {
    type P struct {
        V int
    }
    val p = P(x)
    return p.V + 1
})

func main() {
    Println(Sizes.Map((n) => n * 2).Size())
}
`, "")
	require.NoError(t, err)
}

// TestLocalStructFieldCapture checks that a struct declared in a function does
// not stand for the package's one of its name outside it.
func TestLocalStructFieldCapture(t *testing.T) {
	const program = `package main

type R struct {
    Start func(PACKAGE) int
}

func local() int {
    type R struct {
        Start func(LOCAL) int
    }
    val r = R(Start = (b) => b())
    return r.Start(() => 1)
}

func main() {
    var n = local()
    n = n + 1
    val r = R(Start = (b) => b())
    Println(r.Start(() => n))
}
`
	transpile := func(pkg, local string) error {
		_, err := newConcurrencyTranspiler().Transpile(strings.NewReplacer("PACKAGE", pkg, "LOCAL", local).Replace(program), "")
		return err
	}
	require.NoError(t, transpile("func() int", "Sendable[func() int]"))
	require.ErrorContains(t, transpile("Sendable[func() int]", "func() int"), string(galaerr.CodeUnshareableCapture))
}

// TestMarkerIsWrappedType checks that a type that is itself a marker, an alias
// declared in the same file or the type of a block-form field, still is the
// type it wraps: a function type types a lambda and its value is called with a
// known result, and a struct has its fields and default.
func TestMarkerIsWrappedType(t *testing.T) {
	out, err := newConcurrencyTranspiler().Transpile(`package main

func apply(body Step, n int) int = body(n)

struct Job(Run Step)

type Step Sendable[func(int) int]

type Thunk Sendable[func() int]

func force(body Thunk) int = body()

func name(body Thunk) string = body() match {
    case 0 => "zero"
    case _ => "other"
}

struct Point(X int = 3, Y int = 4)

type Spot Sendable[Point]

func x(s Spot) int = s.X

type Hook struct {
    Run Sendable[func(int) int]
    At Sendable[Point]
}

func main() {
    val twice Step = (x) => x * 2
    Println(apply((x) => x + 1, 2), apply(_ * 3, 2), twice(4), force(() => 5), force(6))
    Println(Job((x) => x - 1).Run(8), name(() => 0), x(Point(1, 2)))
    val h = Hook(Run = (x) => x + 1)
    Println(h.Copy(Run = (x) => x + 2).Run(1), h.At.X)
}
`, "")
	require.NoError(t, err)
	assert.NotContains(t, out, "Sendable")
	assert.Contains(t, out, "func(x int) int")
}
