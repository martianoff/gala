package transformer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestElementFunctionCallCaptures checks that a closure passed to a function
// held in a slice or map field is checked for unsafe captures as one passed to
// a function a field holds itself is (TestVarFieldCaptures).
func TestElementFunctionCallCaptures(t *testing.T) {
	const program = `package main

import . "martianoff/gala/go_interop"

type Start func(Sendable[func() int]) int

struct Pool(
    var Fs []func(Sendable[func() int]) int,
    val Gs []func(Sendable[func() int]) int,
    var Named map[string]func(Sendable[func() int]) int,
    var Deep [][]func(Sendable[func() int]) int,
    var Starts []Start,
    var Plain []func(func() int) int,
)

type Block struct {
    var Fs []func(Sendable[func() int]) int
}

func run(r Pool, b Block) {
    var n = 1
    n = n + 1
    val k = n
    Println(CALL, n, k)
}

func main() = Println(SliceOf(1))
`
	trans := newConcurrencyTranspiler()
	cases := []struct {
		call     string
		rejected bool
	}{
		{"r.Fs[0](() => n)", true},
		{"r.Fs[0](n + 1)", true},
		{"r.Gs[0](() => n)", true},
		{`r.Named["a"](() => n)`, true},
		{"r.Deep[0][0](() => n)", true},
		{"r.Starts[0](() => n)", true},
		{"b.Fs[0](() => n)", true},

		{"r.Fs[0](() => k)", false},
		{"r.Fs[0](k + 1)", false},
		{"b.Fs[0](() => k)", false},
		{"r.Plain[0](() => n)", false},
	}
	for _, tc := range cases {
		t.Run(tc.call, func(t *testing.T) {
			_, err := trans.Transpile(strings.Replace(program, "CALL", tc.call, 1), "")
			if !tc.rejected {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
			assert.Contains(t, semErr.Msg, `"n"`)
		})
	}
}

// TestInoutFunctionValueCalls checks the places lent to an `inout` function a
// field holds, or a slice or map, wherever that is.
func TestInoutFunctionValueCalls(t *testing.T) {
	const program = `package main

type Two func(inout int, inout int)

struct Table(
    var Var Two,
    val Val func(inout int, inout int),
    var Vars []func(inout int, inout int),
    val Vals []func(inout int, inout int),
    val Named map[string]Two,
    val Deep [][]func(inout int, inout int),
)

struct Holder(val T Table)

type Block struct {
    F func(inout int, inout int)
}

func run(t Table, h Holder, b Block, p *Table, fs []func(inout int, inout int), m map[string]Two) {
    var x = 1
    var y = 2
    val local = fs
    CALL
    Println(x, y, local.Size())
}

func main() {}
`
	for _, callee := range []string{
		"t.Var", "t.Val", "t.Vars[0]", "t.Vals[0]", `t.Named["a"]`, "t.Deep[0][1]", "h.T.Val", "h.T.Vals[0]",
		"b.F", "p.Val", "p.Vals[0]", "fs[0]", "local[0]", `m["a"]`, "(t.Val)", "(fs[0])",
	} {
		cases := []struct {
			args string
			code galaerr.ErrorCode // "" when the program is accepted
		}{
			{"(&x, &y)", ""},
			{"(&x, &x)", galaerr.CodeInoutOverlap},
			{"(x, &y)", galaerr.CodeInoutArgument},
		}
		for _, tc := range cases {
			t.Run(callee+tc.args, func(t *testing.T) {
				_, err := newTranspiler().Transpile(strings.Replace(program, "CALL", callee+tc.args, 1), "")
				if tc.code == "" {
					require.NoError(t, err)
					return
				}
				var semErr *galaerr.SemanticError
				require.ErrorAs(t, err, &semErr)
				assert.Equal(t, tc.code, semErr.Code, "%v", err)
			})
		}
	}
}

// TestInoutLambdaArgumentReads: a lambda argument reads a place its call lends
// where it names the variable, not where a field has the variable's name.
func TestInoutLambdaArgumentReads(t *testing.T) {
	const program = `package main

import (
    "net/http"
    "net/url"
    . "martianoff/gala/go_interop"
)

struct Point(X int, Y int)

struct Line(var From Point, To Point)

struct Ops(Fill func(inout int, func() Point) int)

func fill(inout n int, f func() Point) int = n + f().X

func fillValues(inout k string, f func() url.Values) int = f().Size()

func fillClient(inout k string, f func() http.Client) int = k.Size()

func values() []string = SliceOf("v")

type Counts map[string]int

type Values url.Values

type Spot Point

type Web http.Client

func fillCounts(inout k string, f func() Counts) int = MapLen(f())

func fillSpot(inout n int, f func() Spot) int = n + f().X

func fillWeb(inout k string, f func() Web) int = k.Size()

func noCounts() Counts = MapEmpty[string, int]()

func run(o Ops, line Line) {
    var X = 5
    var From = 6
    var key = "k"
    var Jar = "j"
    Println(CALL, X, From, key, Jar)
}

func main() {}
`
	for call, rejected := range map[string]bool{
		"o.Fill(&X, () => Point(1, 2))":                         false,
		"o.Fill(&X, () => Point(Y = 1, X = 2))":                 false,
		"o.Fill(&X, () => Point(line.From.X, 2))":               false,
		"fill(&From, () => Point(line.From.X, 2))":              false,
		"fill(&X, () => Point(1, 2))":                           false,
		"o.Fill(&X, () => Point(X, 2))":                         true,
		"fill(&X, () => Point(Y = X, X = 2))":                   true,
		`fillValues(&key, () => url.Values{key: SliceOf("z")})`: true,
		`fillValues(&key, () => url.Values{"q": SliceOf(key)})`: true,
		`fillValues(&key, () => url.Values{"q": SliceOf("z")})`: false,
		`fillCounts(&key, () => Counts{key: 1})`:                true,
		`fillCounts(&key, () => Counts{"q": 1})`:                false,
		`fillValues(&key, () => Values{key: SliceOf("z")})`:     true,
		"fill(&X, () => {\n        type P struct { X int }\n        val p = P(1)\n        return Point(p.X, 2)\n    })":    false,
		"fill(&X, () => {\n        type P struct { X int }\n        val p = P{X: 1}\n        return Point(p.X, 2)\n    })": false,
		"fillCounts(&key, () => {\n        type Point map[string]int\n        return Point{key: 1}\n    })":                true,
		`fillSpot(&X, () => Spot{X: 1, Y: 2})`:          false,
		`fillSpot(&X, () => Spot{Y: X, X: 2})`:          true,
		`fillWeb(&Jar, () => Web{Jar: nil})`:            false,
		`fillClient(&Jar, () => http.Client{Jar: nil})`: false,
	} {
		t.Run(call, func(t *testing.T) {
			_, err := newTranspiler().Transpile(strings.Replace(program, "CALL", call, 1), "")
			if !rejected {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, galaerr.CodeInoutOverlap, semErr.Code, "%v", err)
		})
	}
}

// TestElementFunctionCallOverImportedMethod: another package's type of the
// receiver type's name declares a generic method of the field's name. The
// field is still the receiver's own.
func TestElementFunctionCallOverImportedMethod(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0644))
	}
	write("gala.mod", "module example.com/element\n\ngala dev\n")
	write("lib/lib.gala", `package lib

struct Box(N int)

func (b Box) Conv[U any](f func(int) U) U = f(b.N)
`)
	out, err := transpileCrossPkg(t, root, `package main

import "example.com/element/lib"

struct Box(var Conv []func(int) int)

func both(b Box, l lib.Box) string {
    val n = b.Conv[0](3)
    return l.Conv[string]((k) => s"$k $n")
}

func main() {}
`)
	require.NoError(t, err)
	assert.Contains(t, out, "b.Conv[0](3)")
	assert.Contains(t, out, "Box_Conv[string](l, ")
}

// TestElementFunctionCallUnknownMethod: brackets after a name the receiver's
// type does not have are the type arguments of a mistyped method.
func TestElementFunctionCallUnknownMethod(t *testing.T) {
	for _, call := range []string{`Some(1).Mapp[string]((n int) => s"$n")`, `Some(1).Mapp[string]((n) => s"$n")`} {
		_, err := newTranspiler().Transpile("package main\n\nfunc main() {\n    Println("+call+")\n}\n", "")
		var semErr *galaerr.SemanticError
		require.ErrorAs(t, err, &semErr, call)
		assert.Equal(t, galaerr.CodeUnknownMethod, semErr.Code, "%v", err)
		assert.Contains(t, semErr.Msg, "Mapp")
	}
}

// TestElementFunctionCallNamedLikeImportedType: a call of an element is typed
// and checked the same when the struct has the name of an imported type with a
// generic method of the field's name (List.Map).
func TestElementFunctionCallNamedLikeImportedType(t *testing.T) {
	const program = `package main

import "martianoff/gala/collection_immutable"

struct List(FIELD Map []func(Sendable[func() int]) int, FIELD FlatMap []func(func(int) int) int)

func run(l List, other collection_immutable.List[int]) {
    var n = 1
    n = n + 1
    Println(CALL, n, other.Map((x) => x + 1))
}

func main() {}
`
	trans := newConcurrencyTranspiler()
	for _, field := range []string{"var", "val"} {
		src := strings.ReplaceAll(program, "FIELD", field)
		_, err := trans.Transpile(strings.Replace(src, "CALL", "l.FlatMap[0]((x) => x + 1)", 1), "")
		require.NoError(t, err, field)

		_, err = trans.Transpile(strings.Replace(src, "CALL", "l.Map[0](() => n)", 1), "")
		var semErr *galaerr.SemanticError
		require.ErrorAs(t, err, &semErr, field)
		assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
	}
}

// TestElementApplySpread: a misplaced spread in a call of an element through
// its Apply names the element's type.
func TestElementApplySpread(t *testing.T) {
	_, err := newTranspiler().Transpile(`package main

struct Joiner(Sep string)

func (j Joiner) Apply(a string, xs ...string) int = xs.Size()

func f(js []Joiner, parts []string) int = js[0](parts...)

func main() {}
`, "")
	require.ErrorContains(t, err, "Joiner.Apply")
}

// TestInoutFunctionValueNullablePointer: a pointer that may be nil, given to a
// function value's inout parameter, is told of RequirePtr, as for a declared
// function.
func TestInoutFunctionValueNullablePointer(t *testing.T) {
	for _, callee := range []string{"m.Run", "fs[0]", "bump"} {
		_, err := newTranspiler().Transpile(`package main

struct Move(Run func(inout int))

func bump(inout n int) {
    n = n + 1
}

func run(m Move, fs []func(inout int), np *int) {
    `+callee+`(np)
}

func main() {}
`, "")
		require.ErrorContains(t, err, "RequirePtr(np)", callee)
	}
}

// TestInoutLambdaArgumentDotImportedStruct: a Go struct written by its bare
// name has field names for keys too.
func TestInoutLambdaArgumentDotImportedStruct(t *testing.T) {
	_, err := newTranspiler().Transpile(`package main

import . "net/http"

func fill(inout k string, f func() Client) int = k.Size()

func run() {
    var Jar = "j"
    Println(fill(&Jar, () => Client{Jar: nil}), Jar)
}

func main() {}
`, "")
	require.NoError(t, err)
}

// TestInoutInTypeArgument: an `inout` function type written as a type argument,
// of a call or a type, keeps its parameters `inout` for the value it types.
func TestInoutInTypeArgument(t *testing.T) {
	const program = `package main

import (
    "martianoff/gala/collection_immutable"
    . "martianoff/gala/go_interop"
)

type Two func(inout int, inout int)

struct Held[T any](val F T, var Fs []T)

func two(inout a int, inout b int) {
    a = a + 1
    b = b + 1
}

func empty[T any]() []T = SliceEmpty[T]()

func main() {
    DECL
    var n = 1
    var m = 2
    CALL
    Println(n, m, collection_immutable.EmptyArray[int]().Size(), SliceOf(1).Size())
}
`
	decls := []struct{ decl, callee string }{
		{`val fs = MapPut(MapEmpty[string, func(inout int, inout int)](), "a", two)`, `fs["a"]`},
		{`val fs = SliceAppend(SliceEmpty[func(inout int, inout int)](), two)`, "fs[0]"},
		{`val fs = SliceAppend(SliceEmpty[Two](), two)`, "fs[0]"},
		{`val fs = SliceAppend(empty[func(inout int, inout int)](), two)`, "fs[0]"},
		{`val fs = SliceOf[func(inout int, inout int)](two)`, "fs[0]"},
		{`val h = Held[Two](two, SliceOf(two))`, "h.F"},
		{`val h = Held[func(inout int, inout int)](two, SliceOf(two))`, "h.F"},
		{`val h = Held[func(inout int, inout int)](two, SliceOf(two))`, "h.Fs[0]"},
		{`val fs = collection_immutable.ArrayOf[func(inout int, inout int)](two).ToGoSlice()`, "fs[0]"},
		{`val fs = SliceOf(two)`, "fs[0]"},
	}
	for _, d := range decls {
		for args, code := range map[string]galaerr.ErrorCode{"(&n, &m)": "", "(&n, &n)": galaerr.CodeInoutOverlap, "(n, &m)": galaerr.CodeInoutArgument} {
			t.Run(d.decl+"; "+d.callee+args, func(t *testing.T) {
				_, err := newTranspiler().Transpile(strings.NewReplacer("DECL", d.decl, "CALL", d.callee+args).Replace(program), "")
				if code == "" {
					require.NoError(t, err)
					return
				}
				var semErr *galaerr.SemanticError
				require.ErrorAs(t, err, &semErr)
				assert.Equal(t, code, semErr.Code, "%v", err)
			})
		}
	}
}

// TestInoutTypeArgumentRules: a value typed by an `inout` function type written
// as a type argument is held to every rule of such a type.
func TestInoutTypeArgumentRules(t *testing.T) {
	const program = `package main

import (
    . "martianoff/gala/go_interop"
    "slices"
)

struct Counter(var N int)

func (c Counter) putIn[T any](inout x T, v T) {
    x = v
}

struct Held[T any](F T)

func one(inout a int) {
    a = a + 1
}

func viaPtr(p Ptr[int]) {
    *p = *p + 10
}

func applyPtr(f func(Ptr[int])) = Println(1)

func reads(inout a int, f func() int) {
    a = a + f()
}

func run(np *int) {
    var n = 1
    var xs = SliceOf(1, 2)
    val fs = SliceAppend(SliceEmpty[func(inout int)](), one)
    val rs = SliceAppend(SliceEmpty[func(inout int, func() int)](), reads)
    val ps = SliceAppend(SliceEmpty[func(Ptr[int])](), viaPtr)
    BODY
    Println(n, xs.Size(), fs.Size(), rs.Size(), ps.Size(), np == nil, slices.Contains(xs, 1))
}

func main() = applyPtr(viaPtr)
`
	cases := []struct {
		body string
		code galaerr.ErrorCode // "" when the program is accepted
	}{
		{"fs[0](&n)", ""},
		{"fs[0](RequirePtr(np))", ""},
		{"ps[0](&n)", ""},
		{"rs[0](&n, () => 1)", ""},
		{"Println(SliceAppend(fs, one).Size(), SliceAppend(ps, viaPtr).Size())", ""},
		{"Println(SliceAppend(s = fs, value = one).Size(), SliceAppend(value = one, s = fs).Size())", ""},
		{"Println(SliceAppend(SliceEmpty[func(inout int, int)](), Counter(1).putIn[int]).Size())", ""},
		{"Println(SliceOf(nil, one, one).Size(), SliceOf(nil, viaPtr).Size(), slices.Insert(fs, 0, nil, one).Size())", ""},
		{"Println(SliceOf[any](one, viaPtr).Size(), SliceOf[any](nil, one, viaPtr).Size())", ""},
		{"Println(SliceOf(one, one).Size(), SliceOf(viaPtr, viaPtr).Size())", ""},
		{"Println(slices.Insert(fs, 0, one).Size(), slices.Insert(ps, 0, viaPtr, viaPtr).Size())", ""},
		{"Println(SliceOf(one).Size(), SliceOf(viaPtr).Size(), SliceOf[func(inout int)](one).Size())", ""},
		{"fs[0](np)", galaerr.CodeInoutArgument},
		{"fs[0](&xs[0])", galaerr.CodeInoutArgument},
		{"rs[0](&n, () => n)", galaerr.CodeInoutOverlap},
		{"applyPtr(fs[0])", galaerr.CodeInoutEscape},
		{"Println(Held[func(inout int)](viaPtr))", galaerr.CodeInoutEscape},
		{"Println(SliceAppend(fs, viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceAppend(SliceEmpty[func(inout int)](), viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceAppend(fs, (p) => { *p = 1 }).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceAppend(ps, one).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceAppend(s = fs, value = viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceAppend(value = viaPtr, s = fs).Size())", galaerr.CodeInoutEscape},
		{"Println(slices.Insert(fs, 0, viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(slices.Insert(fs, 0, one, viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(slices.Insert(ps, 0, one).Size())", galaerr.CodeInoutEscape},
		{"Println(slices.Insert(fs, 0, viaPtr, viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(slices.Insert(ps, 0, one, one).Size())", galaerr.CodeInoutEscape},
		{"Println(slices.Replace(fs, 0, 1, viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceOf[func(inout int)](viaPtr).Size())", galaerr.CodeInoutEscape},
		{"Println(SliceOf(one, viaPtr).Size())", galaerr.CodeInoutEscape},
	}
	for _, tc := range cases {
		t.Run(tc.body, func(t *testing.T) {
			_, err := newTranspiler().Transpile(strings.Replace(program, "BODY", tc.body, 1), "")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, tc.code, semErr.Code, "%v", err)
		})
	}
}

// TestInoutTypeArgumentBlamesTheMismatch: the error is at the function that
// does not fit the slice, or the functions before it, not at one that does.
func TestInoutTypeArgumentBlamesTheMismatch(t *testing.T) {
	const program = `package main

import (
    . "martianoff/gala/go_interop"
    "slices"
)

func one(inout a int) {
    a = a + 1
}

func viaPtr(p Ptr[int]) {
    *p = *p + 10
}

func main() {
    Println(CALL.Size(), slices.Contains(SliceOf(1), 1))
}
`
	for _, call := range []string{"slices.Insert(SliceOf(one), 0, one, viaPtr)", "SliceOf(one, viaPtr)", "SliceOf(one, one, viaPtr)", "SliceOf(nil, one, viaPtr)", "SliceOf(nil, nil, one, nil, viaPtr)"} {
		t.Run(call, func(t *testing.T) {
			_, err := newTranspiler().Transpile(strings.Replace(program, "CALL", call, 1), "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "a func(Ptr[int]) cannot fill a func(inout int)")
		})
	}
}
