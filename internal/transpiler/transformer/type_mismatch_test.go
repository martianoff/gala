package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const typeMismatchDecls = `package main

import (
    . "martianoff/gala/collection_immutable"
    "strconv"
    "time"
)

struct P(X int)

struct Q(Name string, P P)

struct Box[T any](V T)

type Id int

type Shape interface {
    Area() int
}

struct Sq(Side int)

func (s Sq) Area() int = s.Side * s.Side

sealed type Token {
    case Num(N int)
    case Word(W string)
}

func (b Box[T]) Put(x T) Box[T] = Box(x)
func (b Box[T]) At(i int) T = b.V
func takesInt(n int) int = n
func takesOpt(o Option[int]) bool = o.IsDefined()
func apply(f func(int) int) int = f(1)
func same[T any](a T, b T) T = a
func force(f func() int) int = f()

func first(xs Array[int]) int = xs.Get(0)

val dur = time.Second
val name = strconv.Itoa(3)
`

// TestTypeMismatch covers GALA-E0156 for a value whose type is certain in a
// place whose type a declaration writes. Go rejected each in the generated
// code.
func TestTypeMismatch(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	rejected := []struct {
		name, src, msg string
	}{
		{"an annotated val", "func f() {\n    val b int = ListOf(1)\n    Println(b)\n}", "expected an int here, found a List[int]"},
		{"a method's result", "func f(o Option[int]) string = o.Map((x) => x + 1)", "expected a string here, found an Option[int]"},
		{"a method's result on a call", "func f() string = ListOf(1).Map((x) => x + 1)", "expected a string here, found a List[int]"},
		{"a struct for a string", "func f() {\n    val c string = P(1)\n    Println(c)\n}", "expected a string here, found a P"},
		{"a sealed value", "func f() {\n    val e int = Left[string, int](\"x\")\n    Println(e)\n}", "expected an int here, found an Either[string, int]"},
		{"a package val", "val b int = P(1)", "expected an int here, found a P"},
		{"an annotated var", "func f() {\n    var c string = P(1)\n    c = \"x\"\n    Println(c)\n}", "expected a string here, found a P"},
		{"an assignment", "func f() {\n    var y int = 0\n    y = P(3)\n    Println(y)\n}", "expected an int here, found a P"},
		{"an expression body", "func f() int = Some(1)", "expected an int here, found an Option[int]"},
		{"a branch of a body", "func f(b bool) string = if (b) \"x\" else P(1)", "expected a string here, found a P"},
		{"an arm of a body", "func f(b bool) string = b match {\n    case true => \"x\"\n    case _ => P(1)\n}", "expected a string here, found a P"},
		{"a block arm", "func f(b bool, p P) string = b match {\n    case true => \"x\"\n    case _ => { p }\n}", "expected a string here, found a P"},
		{"a lambda's block", "val g func(int) string = (x) => {\n    val p = P(x)\n    p\n}", "expected a string here, found a P"},
		{"a trailing value", "func f(p P) int {\n    Println(p)\n    p\n}", "expected an int here, found a P"},
		{"a return", "func f() int {\n    return P(1)\n}", "expected an int here, found a P"},
		{"an argument", "func f() int = takesInt(P(2))", "expected an int here, found a P"},
		{"a named argument", "func f() int = takesInt(n = P(2))", "expected an int here, found a P"},
		{"a parameter's constructor", "func f(p P) = Println(takesOpt(p))", "expected an Option["},
		{"a method argument", "func f(b Box[string]) = Println(b.At(P(1)))", "expected an int here, found a P"},
		{"a field by name", "func f() = Println(P(X = Some(1)))", "expected an int here, found an Option[int]"},
		{"a field by position", "func f() = Println(Q(\"a\", Sq(1)))", "expected a P here, found a Sq"},
		{"a case's field", "func f() Token = Word(P(1))", "expected a string here, found a P"},
		{"a lambda's result", "func f() int = apply((o) => Some(o + 1))", "expected an int here, found an Option[int]"},
		{"a lambda's written result", "val g func(int) string = (x) => P(x)", "expected a string here, found a P"},
		{"two predeclared types", "func f(s string) int = takesInt(s)", "expected an int here, found a string"},
		{"two integer types", "func f(n int64) int = n", "expected an int here, found an int64"},
		{"a generic lambda's plain result", "func f(xs Array[int]) = Println(xs.FlatMap((x int) => x))", "this lambda returns an int, but FlatMap takes a function returning an Array[U]"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(typeMismatchDecls+"\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0156")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	// The oracle type-checks each of these as Go.
	accepted := []struct {
		name, src string
	}{
		{"an interface", "func f() Shape = Sq(2)"},
		{"any", "func f() any = P(1)\n\nfunc g(p P) = Println(p, f())"},
		{"an alias of a predeclared type", "func f(n Id) int = n\n\nfunc g(n int) Id = n"},
		{"a rune for an int32", "func f(c rune) int32 = c\n\nfunc g(b byte) uint8 = b"},
		{"a constant", "func f() float64 = 1\n\nfunc g() {\n    val x int64 = 3\n    val y byte = 'a'\n    Println(x, y)\n}"},
		{"a by-name value", "func f(n int) int = force(n) + force(takesInt(n))"},
		{"a case for its sealed type", "func f(b bool) Token = if (b) Num(1) else Word(\"x\")"},
		{"a nested constructor", "func f() Q = Q(\"a\", P(1))\n\nfunc g() Option[Token] = Some(Num(1))"},
		{"a type parameter", "func f[T any](x T) T = same(x, x)\n\nfunc g(p P) Box[P] = Box(P(1)).Put(p)"},
		{"a type parameter named like a struct", "func f[P any](x P) P = x\n\nfunc g() string = f(\"a\")"},
		{"a type named like a callee's type parameter", "struct T(X int)\n\nstruct U(X int)\n\nfunc f() = Println(ArrayTabulate(3, (i) => i * 2), ListOf(1).Map((x) => s\"$x\"), T(1), U(2), same(\"a\", \"b\"))"},
		{"a method giving a type parameter", "struct T(X int)\n\nfunc f(b Box[int], t T) int = b.At(1)\n\nfunc g(o Option[string]) string = o.GetOrElse(\"x\")"},
		{"a generic alias declared further down", "func mk(x int) Res[int] = ListOf(x)\n\nfunc f() List[int] = mk(1)\n\ntype Res[T any] List[T]"},
		{"conversions through aliases declared further down", "func f(x float64) = Println(Chained(Sq2(1.5)), W(P(1)), W(2), F(C(x)))\n\ntype W P\n\ntype Chained Fig\n\ntype Fig Shp\n\nsealed type Shp {\n    case Cir2(R float64)\n    case Sq2(S float64)\n}\n\ntype F C\n\ntype C float64"},
		{"a tail call's constant branches", "func loop(n int, acc int64) int64 = if (n == 0) acc else loop(n - 1, if (n > 2) 1 else 2)\n\nfunc lf(n int, acc float64) float64 = if (n == 0) acc else lf(n - 1, same(1, 2))"},
		{"a block arm's generic call", "func f(b bool) int64 = b match {\n    case true => { same(1, 2) }\n    case _ => { 3 }\n}"},
		{"a Try's block thunk", "func attempt(f func() int) Try[int] = Try(f)\n\nfunc f(c bool) = Println(attempt(() => {\n    val t = \"12\"\n    strconv.Atoi(t)\n}), Try(() => {\n    val t = \"12\"\n    if (c) { strconv.Atoi(t) } else { strconv.Atoi(\"3\") }\n}))"},
		{"a struct with an Apply of other types", "struct Mk[T any](Name string, V T)\n\nfunc (m Mk[T]) Apply(n int, v T) T = v\n\nfunc f(s string) = Println(Mk[int](s, 1))"},
		{"a fold whose zero rebinds", "func f(xs Array[float64]) float64 = xs.FoldLeft(0, (acc, x) => acc + x)"},
		{"a Try's thunk", "func f(s string) Try[int] = Try(() => strconv.Atoi(s))"},
		{"a Go call's Try", "func f(s string) Try[int] = strconv.Atoi(s)"},
		{"Go results", "func f(s string) (int, error) = Try(() => takesInt(1))\n\nfunc g() (int, error) = ResultsOf(1, nil)"},
		{"a Go named type", "func f() time.Duration = dur\n\nfunc g(d time.Duration) int64 = d.Milliseconds()"},
		{"an Immutable", "func f(x Immutable[int]) int = x.Get()\n\nfunc g(n int) = Println(f(n), name)"},
		{"an Array for an Iterable's method", "func f(xs Array[int]) int = xs.Map((x) => x + 1).FoldLeft(0, (a, b) => a + b)"},
		{"a Copy", "func f(p P) P = p.Copy(X = 2)"},
		{"a match binding", "func f(t Token) int = t match {\n    case Num(n) => n\n    case Word(w) => w.Size()\n}"},
		{"a var a lambda captures", "func f(n int) int {\n    var acc = 0\n    acc = n\n    acc += takesInt(n)\n    acc\n}"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(typeMismatchDecls+"\n"+tc.src+"\n", "")
			require.NoError(t, err)
		})
	}
}
