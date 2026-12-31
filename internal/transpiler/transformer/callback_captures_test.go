package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// callbackSource is a program whose main runs body with a Future `f`, a
// reassigned var `n`, and the declarations the bodies use.
func callbackSource(body string) string {
	return `package main

import (
    "strings"
    "time"
    . "martianoff/gala/collection_immutable"
    . "martianoff/gala/concurrent"
)

func upper(d time.Duration) string = strings.ToUpper(d.String())

struct Counter(var N int)

func (c *Counter) Inc(x int) int = c.N + x

func (c *Counter) Bump(x int) int {
    c.N = c.N + x
    c.N
}

func (c Counter) Plus(x int) int = c.N + x

struct Holder(var C Counter)

struct ValHolder(C Counter)

func plus(a int, b int) int = a + b

func twice(a int) Tuple[int, int] = (a, a)

struct Hook(Run AsyncCallback[func(int) int])

func later(cb AsyncCallback[func() int]) int = cb()

func adder(k int) func(int) int = (x) => x + k

func adder0(k int) func() int = () => k

func bare(f Future[int], cb func(int) int) Future[int] = f.Map((x) => cb(x))

func bareDirect(f Future[int], cb func(int) int) Future[int] = f.Map(cb)

func marked(f Future[int], cb AsyncCallback[func(int) int]) Future[int] = f.Map(cb)

func strict(f Future[int], cb Sendable[func(int) int]) Future[int] = f.Map(cb)

func keep[T any](f Future[int], v T) Future[T] = f.Map((x) => v)

func main() {
    val f = FutureOf(1)
    val futures = ArrayOf(f, FutureOf(2))
    var n = 1
    n = n + 1
    ` + body + `
    Println(n, futures.Size())
}
`
}

// TestCallbackVarCapture: a function that runs on a Future's ExecutionContext,
// or fills any other `AsyncCallback[F]`, may not capture a reassignable var,
// directly or through a local function value.
func TestCallbackVarCapture(t *testing.T) {
	trans := newConcurrencyTranspiler()
	cases := []struct{ name, body, message string }{
		{"OnComplete", `f.OnComplete((r) => { n = n + 1 })`, ""},
		{"OnSuccess", `f.OnSuccess((x) => { n = n + 1 })`, ""},
		{"OnFailure", `f.OnFailure((e) => { n = n + 1 })`, ""},
		{"Map", `f.Map((x) => x + n)`, ""},
		{"Map with a written type argument", `f.Map[int]((x) => x + n)`, ""},
		{"Map with a named argument", `f.Map(fn = (x) => x + n)`, ""},
		{"Map with a placeholder lambda", `f.Map(_ + n)`, ""},
		{"Map with a partial function", "f.Map({\n        case 1 => n\n        case _ => 0\n    })", ""},
		{"FlatMap", `f.FlatMap((x) => FutureOf(n))`, ""},
		{"Filter", `f.Filter((x) => x > n)`, ""},
		{"Recover", `f.Recover((e) => n)`, ""},
		{"RecoverWith", `f.RecoverWith((e) => FutureOf(n))`, ""},
		{"Transform on success", `f.Transform((x) => Success(n), (e) => Failure[int](e))`, ""},
		{"Transform on failure", `f.Transform((x) => Success(1), (e) => Success(n))`, ""},
		{"TransformWith on success", `f.TransformWith((x) => FutureOf(n), (e) => FutureOf(1))`, ""},
		{"TransformWith on failure", `f.TransformWith((x) => FutureOf(1), (e) => FutureOf(n))`, ""},
		{"ZipWith", `f.ZipWith(FutureOf(1), (a, b) => a + b + n)`, ""},
		{"AndThen", `f.AndThen((r) => { n = n + 1 })`, ""},
		{"Fold", `Fold(futures, 0, (acc, x) => acc + x + n)`, ""},
		{"ReduceLeft", `ReduceLeft(futures, (a, b) => a + b + n)`, ""},
		{"a nested lambda", `f.Map((x) => { val h = () => n; h() + x })`, ""},
		{"an interpolated string", `f.Map((x) => s"$x $n")`, ""},
		{"a by-name argument", `later(n + 1)`, ""},
		{"a by-name argument calling a local function value", "val g = (x int) => x + n\n    later(g(1))", `function value "g"`},
		{"a struct field", `Hook((x) => x + n)`, ""},
		{"a forwarded lambda", `marked(f, (x) => x + n)`, ""},
		{"a local function value", "val g = (x int) => x + n\n    f.Map(g)", `function value "g"`},
		{"a local function value called in the callback", "val g = (x int) => x + n\n    f.Map((x) => g(x))", `function value "g"`},
		{"a second name of a local function value", "val g = (x int) => x + n\n    val h = g\n    f.Map((x) => h(x))", `function value "h"`},
		{"a local function value calling another", "val g = (x int) => x + n\n    val h = (x int) => g(x)\n    f.Map(h)", `function value "h"`},
		{"a var holding a function value", "var g = (x int) => x + n\n    f.Map(g)", `function value "g"`},
		{"a local function value chosen by an if", "val g = if (f.IsCompleted()) (x int) => x + n else (x int) => x\n    f.Map(g)", `function value "g"`},
		{"a lambda chosen by a match", "f.Map(Some(1) match {\n        case Some(k) => (x int) => x + n + k\n        case None() => (x int) => x\n    })", ""},
		{"a local function value the callback's if chooses", "val g = (x int) => x + n\n    f.Map(if (f.IsCompleted()) g else (x int) => x)", `function value "g"`},
		{"a local function value the callback's match chooses", "val g = (x int) => x + n\n    f.Map(Some(1) match {\n        case Some(_) => g\n        case None() => (x int) => x\n    })", `function value "g"`},
		{"a function value bound inside a match arm", "f.Map(Some(1) match {\n        case Some(_) => {\n            val h = (x int) => x + n\n            h\n        }\n        case None() => (x int) => x\n    })", ""},
		{"a function value bound inside an if branch, chosen again", "f.Map(if (n > 1) {\n        val h = (x int) => x + n\n        val k = h\n        if (n > 2) (k) else (x int) => x\n    } else (x int) => x)", `var "n"`},
		{"a := function value inside an if branch", "f.Map(if (n > 1) {\n        h := (x int) => x + n\n        h\n    } else (x int) => x)", `var "n"`},
		{"a function value assigned inside an if branch", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        h = (x int) => x + n\n        h\n    } else (x int) => x)", `var "n"`},
		{"a tuple's function value inside an if branch", "f.Map(if (n > 1) {\n        val (h, k) = ((x int) => x + n, 1)\n        Println(k)\n        h\n    } else (x int) => x)", `var "n"`},
		{"a block ending in an if statement", "f.Map(Some(1) match {\n        case Some(k) => {\n            val z = k\n            if (z > 5) {\n                (x int) => x\n            } else {\n                (x int) => x + n + z\n            }\n        }\n        case None() => (x int) => x\n    })", `var "n"`},
		{"swapped function values", "var g = (x int) => x + n\n    var h = (x int) => x\n    g, h = h, g\n    f.Map(h)\n    Println(g(1))", `function value "h"`},
		{"a parenthesized receiver of a method value", "var c = Counter(0)\n    c = Counter(1)\n    f.Map((c).Inc)", `var "c"`},
		{"a function value assigned in a nested block of an if branch", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            h = (x int) => x + n\n        }\n        h\n    } else (x int) => x)", `var "n"`},
		{"a variable an if branch assigns and its lambda reads", "var g = (x int) => x\n    f.Map(if (n > 1) {\n        g = (x int) => x + 1\n        (x int) => g(x)\n    } else (x int) => x)", `var "g"`},
		{"a function value replaced in an inner block, after it", "var g = (x int) => x\n    if n > 1 {\n        g = (x int) => x\n        if n > 2 {\n            g = (x int) => x + n\n        }\n        f.Map(g)\n    }", `function value "g"`},
		{"a parenthesized field of a method value's receiver", "var h = Holder(Counter(0))\n    h = Holder(Counter(1))\n    f.Map((h.C).Inc)", `var "h"`},
		{"a method value of a var of a Go type", "var b = strings.Builder()\n    b = strings.Builder()\n    FutureOf(\"x\").Map(b.WriteString)", `var "b"`},
		{"a function value a nested block binds first", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            val k = (x int) => x + n\n            h = k\n        }\n        h\n    } else (x int) => x)", `var "n"`},
		{"a function value assigned in a match statement", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        n match {\n            case 2 => { h = (x int) => x + n }\n            case _ => {}\n        }\n        h\n    } else (x int) => x)", `var "n"`},
		{"a function value a closure assigns", "var g = (x int) => x\n    val taint = () => { g = (x int) => x + n }\n    if n > 1 {\n        g = (x int) => x\n        taint()\n        f.Map(g)\n    }", `function value "g"`},
		{"a function value rebound by a tuple", "val g = (x int) => x + n\n    if n > 1 {\n        val (g, k) = (g, 1)\n        f.Map(g)\n        Println(k)\n    }", `function value "g"`},
		{"function values a tuple swaps", "val g = (x int) => x + n\n    val h = (x int) => x\n    if n > 1 {\n        val (g, h) = (h, g)\n        f.Map(h)\n        Println(g(1))\n    }", `function value "h"`},
		{"a function value a loop assigns after the callback", "var g = (x int) => x + n\n    if n > 1 {\n        g = (x int) => x\n        for i := 0; i < 3; i++ {\n            f.Map(g)\n            g = (x int) => x + n\n        }\n    }", `function value "g"`},
		{"a function value a loop's header assigns", "var g = (x int) => x + n\n    for i := 0; i < 1; g = (x int) => x {\n        f.Map(g)\n        i = i + 1\n    }", `function value "g"`},
		{"a function value read by a closure written before", "var g = (x int) => x + n\n    if n > 1 {\n        g = (x int) => x\n        val submit = () => f.Map(g)\n        g = (x int) => x + n\n        submit()\n    }", `function value "g"`},
		{"a function value a closure may assign again", "var g = (x int) => x\n    val taint = () => { g = (x int) => x + n }\n    g = (x int) => x\n    if n > 1 {\n        g = (x int) => x + n\n        g = (x int) => x\n        taint()\n        f.Map(g)\n    }", `function value "g"`},
		{"a function value a closure later in the loop assigns", "var g = (x int) => x + n\n    var taint = () => { Println(1) }\n    for i := 0; i < 3; i++ {\n        g = (x int) => x\n        taint()\n        f.Map(g)\n        taint = () => { g = (x int) => x + n }\n    }", `function value "g"`},
		{"a function value a closure resets before another assigns it", "var g = (x int) => x + n\n    var taint = () => { Println(1) }\n    val submit = () => {\n        g = (x int) => x\n        taint()\n        return f.Map(g)\n    }\n    taint = () => { g = (x int) => x + n }\n    submit()", `function value "g"`},
		{"a function value assigned in a branch", "var g = (x int) => x\n    if n > 1 {\n        g = (x int) => x + n\n    }\n    f.Map(g)", `function value "g"`},
		{"a placeholder in a call", `f.Map(plus(_, n))`, ""},
		{"a function value bound with :=", "g := (x int) => x + n\n    f.Map(g)", `function value "g"`},
		{"a function value from a tuple", "val (g, h) = ((x int) => x + n, 1)\n    f.Map(g)\n    Println(h)", `function value "g"`},
		{"a function value assigned later", "var g = (x int) => x\n    g = (x int) => x + n\n    f.Map(g)", `function value "g"`},
		{"a pointer-receiver method value of a var's field", "var h = Holder(Counter(0))\n    h = Holder(Counter(1))\n    f.Map(h.C.Inc)", `var "h"`},
		{"a pointer-receiver method value of a var", "var c = Counter(0)\n    c = Counter(1)\n    f.Map(c.Inc)", `var "c"`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(callbackSource(tc.body), "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
			want := tc.message
			if want == "" {
				want = `var "n"`
			}
			assert.Contains(t, err.Error(), want)
		})
	}
}

// TestCallbackBindVarCapture: the statements after a `bind` over a Future are
// the callback of its FlatMap, so they may not use a var declared before it.
func TestCallbackBindVarCapture(t *testing.T) {
	trans := newConcurrencyTranspiler()
	source := func(body string) string {
		return "package main\n\nimport . \"martianoff/gala/concurrent\"\n\nfunc total() Future[int] {\n    " + body +
			"\n}\n\nfunc main() {\n    Println(total().Get())\n}\n"
	}
	rejected := []struct{ name, body string }{
		{"a statement after the bind", "var n = 1\n    bind a = Future(2)\n    n = n + a\n    Future(a)"},
		{"the block's value", "var n = 1\n    n = 2\n    bind a = Future(2)\n    FutureOf(a + n)"},
		{"after an also group", "var n = 1\n    n = 2\n    bind a = Future(2)\n    also b = Future(3)\n    FutureOf(a + b + n)"},
		{"a later bind's clause", "var n = 1\n    n = 2\n    bind a = Future(2)\n    bind b = FutureOf(a + n)\n    FutureOf(b)"},
		{"a var declared between two binds", "bind a = Future(2)\n    var n = a\n    bind b = Future(3)\n    n = n + b\n    FutureOf(b)"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(source(tc.body), "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
			assert.Contains(t, err.Error(), `var "n"`)
		})
	}
	accepted := []struct{ name, body string }{
		{"a var read only by the first clause", "var n = 1\n    n = 2\n    bind a = FutureOf(n)\n    FutureOf(a)"},
		{"a var of the statements after the last bind", "bind a = Future(2)\n    var n = a\n    n = n + 1\n    FutureOf(n)"},
		{"a captured Future", "val later = Future(3)\n    bind a = Future(2)\n    bind b = later\n    FutureOf(a + b)"},
		{"a var the bound name shadows", "var a = 1\n    a = 2\n    bind a = FutureOf(a)\n    bind b = FutureOf(3)\n    FutureOf(a + b)"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(source(tc.body), "")
			require.NoError(t, err)
		})
	}
}

// TestCallbackValCapture: an `AsyncCallback[F]` may capture a val of any type,
// and an argument evaluated by the caller may read a var.
func TestCallbackValCapture(t *testing.T) {
	trans := newConcurrencyTranspiler()
	cases := []struct{ name, body string }{
		{"a Future", `f.FlatMap((x) => futures.Get(1).Map((y) => x + y))`},
		{"a mutable object", "val c = &Counter(0)\n    f.Map((x) => c.Inc(x))"},
		{"a local function value", "val g = (x int) => x + 1\n    f.Map((x) => g(x))"},
		{"a bare func parameter", `bare(f, (x) => x + 1)`},
		{"a bare func parameter passed on", `bareDirect(f, (x) => x + 1)`},
		{"an AsyncCallback parameter passed on", `marked(f, (x) => x + 1)`},
		{"a Sendable where an AsyncCallback is expected", `strict(f, (x) => x + 1)`},
		{"a type parameter's value", `keep(f, "v")`},
		{"a call whose own argument is a placeholder lambda", `f.Map(adder(futures.Map(_.IsCompleted() && n > 0).Size()))`},
		{"a pointer-receiver method value of a var pointer", "var c = &Counter(0)\n    c = &Counter(1)\n    f.Map(c.Inc)"},
		{"a snapshot of the var", "val m = n\n    f.Map((x) => x + m)"},
		{"a function the caller builds from the var", `f.Map(adder(n))`},
		{"a thunk the caller builds from the var", `later(adder0(n))`},
		{"a value-receiver method value of a var", "var c = Counter(0)\n    c = Counter(1)\n    f.Map(c.Plus)"},
		{"the result of a lambda that reads the var", "val m = ((x int) => x + n)(3)\n    f.Map((x) => x + m)"},
		{"a var of the callback itself", "f.Map((x) => {\n        var k = x\n        val bump = () => { k = k + 1 }\n        bump()\n        k\n    })"},
		{"a pattern name that shadows the var", "f.Map(Some(1) match {\n        case Some(n) => (x int) => x + n\n        case None() => (x int) => x\n    })"},
		{"a pattern name that shadows the var the match reads", "f.Map(n match {\n        case n if n > 5 => (x int) => x + n\n        case _ => (x int) => x\n    })"},
		{"a lambda an arm calls itself", "f.Map(Some(1) match {\n        case Some(_) => {\n            val log = () => n\n            val k = log()\n            val h = (x int) => x + k\n            h\n        }\n        case None() => (x int) => x\n    })"},
		{"a method value that reads a copy of a var's val field", "var h = ValHolder(Counter(0))\n    h = ValHolder(Counter(1))\n    f.Map(h.C.Inc)"},
		{"a nested block's name that shadows the var", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            val n = 5\n            h = (x int) => x + n\n        }\n        h\n    } else (x int) => x)"},
		{"a function value a nested block replaces again", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            h = (x int) => x + n\n            Println(h(1))\n            h = (x int) => x\n        }\n        h\n    } else (x int) => x)"},
		{"a loop variable that shadows the var", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        for _, n := range futures.Map((_) => 1).ToGoSlice() {\n            h = (x int) => x + n\n        }\n        h\n    } else (x int) => x)"},
		{"a function value a returning block assigns", "val g = if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            h = (x int) => x + n\n            Println(h(1))\n            return\n        }\n        h\n    } else (x int) => x\n    f.Map(g)"},
		{"a function value replaced after a closure assigned it", "var g = (x int) => x\n    futures.ForEach((_) => { g = (x int) => x + n })\n    Println(g(1))\n    g = (x int) => x\n    f.Map(g)"},
		{"a nested block's own function variable", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            Println(h(1))\n            var h = (x int) => x\n            h = (x int) => x + n\n            Println(h(1))\n        }\n        h\n    } else (x int) => x)"},
		{"a loop variable that shadows the var its range reads", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        for _, n := range ArrayOf(n, 2).ToGoSlice() {\n            h = (x int) => x + n\n        }\n        h\n    } else (x int) => x)"},
		{"an arm's name rebound from a call that reads the var", "f.Map(if (n > 1) {\n        val (n, k) = twice(n)\n        (x int) => x + n + k\n    } else (x int) => x)"},
		{"a nested block's name rebound from a call that reads the var", "f.Map(if (n > 1) {\n        var h = (x int) => x\n        if n > 2 {\n            val (n, k) = twice(n)\n            h = (x int) => x + n + k\n        }\n        h\n    } else (x int) => x)"},
		{"a function value replaced and used in an inner block", "var g = (x int) => x + n\n    Println(g(1))\n    if n > 100 {\n        g = (x int) => x\n        f.Map(g)\n    }"},
		{"a value-receiver method value of a var of a Go type", "var d = time.Second\n    d = time.Minute\n    f.Map((x) => x)\n    FutureOf(time.Second).Map(d.Round)"},
		{"a function value replaced by one without the var", "var g = (x int) => x + n\n    Println(g(1))\n    g = (x int) => x\n    f.Map(g)"},
		{"Traverse, which runs on the caller", "Traverse(ArrayOf(1, 2), (x) => { n = n + x; FutureOf(x) })"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(callbackSource(tc.body), "")
			require.NoError(t, err)
		})
	}
}

// TestCallbackPassedAsSendable: a Sendable needs more than an AsyncCallback
// promises, so an AsyncCallback function value is no Sendable's capture.
func TestCallbackPassedAsSendable(t *testing.T) {
	trans := newConcurrencyTranspiler()
	for _, body := range []string{"Future(cb)", "Future(() => cb())"} {
		_, err := trans.Transpile(`package main

import . "martianoff/gala/concurrent"

func start(cb AsyncCallback[func() int]) Future[int] = `+body+`

func main() {
    Println(start(() => 1).Get())
}
`, "")
		require.Error(t, err, body)
		assert.Contains(t, err.Error(), "GALA-E0037", body)
		assert.Contains(t, err.Error(), "`cb Sendable[func() int]`", body)
	}
}

// TestCallbackMarkerErased: the marker never reaches the generated Go, whose
// callers pass a plain function.
func TestCallbackMarkerErased(t *testing.T) {
	out, err := newConcurrencyTranspiler().Transpile(`package lib

struct Hook(Run AsyncCallback[func(int) int])

func Later(cb AsyncCallback[func(int) string]) string = cb(1)
`, "")
	require.NoError(t, err)
	assert.Contains(t, out, "func Later(cb func(int) string) string")
	assert.NotContains(t, out, "AsyncCallback")
}

// TestCallbackValFieldMethodValue: a `val` field has no address for a
// method that changes its receiver, and that is the error reported.
func TestCallbackValFieldMethodValue(t *testing.T) {
	_, err := newConcurrencyTranspiler().Transpile(callbackSource("var h = ValHolder(Counter(0))\n    h = ValHolder(Counter(1))\n    f.Map(h.C.Bump)"), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0110")
}

// TestCallbackGoStructFieldMethodValue: a method value reached through a field
// of a Go struct keeps an address inside the var holding the struct.
func TestCallbackGoStructFieldMethodValue(t *testing.T) {
	_, err := transpileInModule(t, map[string]string{
		"go.mod":   "module example.com/app\n\ngo 1.25\n",
		"gala.mod": "module example.com/app\n\ngala dev\n",
		"stats.go": "package app\n\nimport \"strings\"\n\ntype Stats struct{ Log strings.Builder }\n",
		"run.gala": "package app\n\nimport . \"martianoff/gala/concurrent\"\n\nfunc Run() {\n    var s Stats\n    FutureOf(\"x\").Map(s.Log.WriteString)\n}\n",
	}, "run.gala")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0037")
	assert.Contains(t, err.Error(), `var "s"`)
}

// TestCallbackPackageFuncVar: any function may assign a package-level function
// variable, so an assignment in the function at hand does not settle it.
func TestCallbackPackageFuncVar(t *testing.T) {
	_, err := newConcurrencyTranspiler().Transpile(`package main

import . "martianoff/gala/concurrent"

var n = 0

var g = (x int) => x

func taint() {
    g = (x int) => x + n
}

func main() {
    g = (x int) => x
    taint()
    Println(FutureOf(1).Map(g).Get())
}
`, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0037")
}

// TestCallbackUseRebindsVar: a `use` that rebinds the var's name from an
// expression reading it hides the var from the code after it.
func TestCallbackUseRebindsVar(t *testing.T) {
	source := func(arm string) string {
		return `package main

import . "martianoff/gala/concurrent"

struct Res(V int)

func (r Res) Close() {
}

func reopen(r Res) Res = Res(r.V + 1)

func main() {
    var n = Res(1)
    n = Res(2)
    val big = n.V > 1
    Println(FutureOf(1).Map(if (big) {
` + arm + `
    } else (x int) => x).Get())
}
`
	}
	nested := func(use string) string {
		return "        var h = (x int) => x\n        if big {\n" + use + "            h = (x int) => x + n.V\n        }\n        h"
	}
	trans := newConcurrencyTranspiler()
	for name, arm := range map[string]string{
		"in a nested block": nested("            use n = reopen(n)\n"),
		"in the arm":        "        use n = reopen(n)\n        (x int) => x + n.V",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := trans.Transpile(source(arm), "")
			require.NoError(t, err)
		})
	}
	// Without the `use`, the lambda captures the var.
	_, err := trans.Transpile(source(nested("")), "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), `var "n"`)
}
