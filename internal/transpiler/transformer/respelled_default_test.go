package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRespelledDefaultErrors: an error in a left-out default names the type
// parameters of the call, not the spelling they have while it is lowered.
func TestRespelledDefaultErrors(t *testing.T) {
	_, err := newTranspiler().Transpile(`package main

func f[A any, B any](a A, b B, o A = Some(1)) A = o

func g[A any, B any](a A, b B) B = f(b, a)

func main() {}
`, "")
	require.ErrorContains(t, err, "cannot be B")
	assert.NotContains(t, err.Error(), "_gala_")
}

// TestLeftOutDefaultsByCallerNames lowers each kind of left-out default for
// callers that name their type parameters as the callee does, the other way
// round, nested or apart: the generated Go type-checks for every one
// (checkedTranspiler), and holds no respelled name.
func TestLeftOutDefaultsByCallerNames(t *testing.T) {
	const program = `package main

import . "martianoff/gala/collection_immutable"

struct Spot(X int, Y int)

struct Duo[A any, B any](Key A, Val B)

struct Held[A any, B any](K A, V B, Both Tuple[A, B])

func force[T any](x func() T) string = s"${x()}"

func same[T any](x T) T = x

func make[A any, B any](a A, b B, d TYPE = DEFAULT) TYPE = d

func (p Duo[A, B]) Make(n int, a A = p.Key, d TYPE = METHOD) TYPE = d

func sameNames[A any, B any](a A, b B) string = s"${make(a, b)} ${Duo(a, b).Make(1)}"

func swapped[A any, B any](a A, b B) string = s"${make(b, a)} ${Duo(b, a).Make(1)}"

func shared[A any, X any](a A, x X) string = s"${make(x, a)} ${Duo(x, a).Make(1)}"

func repeated[B any](b B, c B) string = s"${make(b, c)} ${Duo(b, c).Make(1)}"

func nested[A any, B any](a A, b B) string = s"${make(Some(b), a)} ${Duo(Some(b), Some(a)).Make(1)}"

func apart[X any, Y any](x X, y Y) string = s"${make(x, y)} ${Duo(x, y).Make(1)}"

func inLambda[A any, B any](a A, b B) func() string = () => s"${make(b, a)}"

func main() {
    Println(sameNames(1, "x"), swapped(1, "x"), shared(1, "x"), repeated(1, 2), nested(1, "x"), apart(1, "x"))
    Println(inLambda(1, "x")(), swapped(Spot(1, 2), ArrayOf(1)), force(() => same(1)))
}
`
	defaults := []struct{ typ, expr string }{
		{"Tuple[A, B]", "(a, b)"},
		{"Tuple[B, A]", "(b, a)"},
		{"Option[A]", "None[A]()"},
		{"Option[B]", "Some(b)"},
		{"Option[Option[A]]", "Some(Some(a))"},
		{"A", "a"},
		{"B", "same(b)"},
		{"string", `s"$a and $b"`},
		{"string", "force(() => a)"},
		{"bool", "Try(() => b).IsSuccess()"},
		{"string", "a match {\n    case Spot(x, _) => s\"spot $x\"\n    case Some[int](n) => s\"some $n\"\n    case _ => \"other\"\n}"},
		{"func(A) B", "(x) => b"},
		{"func(A, B) Tuple[B, A]", "(x, y) => (y, x)"},
		{"Array[A]", "ArrayOf(a, a)"},
		{"Array[Tuple[B, A]]", "ArrayOf((b, a))"},
		{"Option[A]", "if (1 < 2) Some(a) else None()"},
		{"int", "ArrayOf(a).Map((x) => (x, b)).Size()"},
		{"Duo[B, A]", "Duo(b, a)"},
		{"Held[A, B]", "Held(a, b, (a, b))"},
	}
	trans := newTranspiler()
	for _, d := range defaults {
		t.Run(d.typ+" = "+d.expr, func(t *testing.T) {
			method := d.expr
			if d.expr != "a" {
				method = strings.NewReplacer("$b", "${p.Val}", "(b", "(p.Val", "b)", "p.Val)", " b", " p.Val").Replace(d.expr)
			}
			src := program
			if strings.Contains(d.expr, " match ") {
				// Lowered for the Option a nested caller gives, which no
				// pattern of another type fits.
				src = strings.ReplaceAll(src, "Some(b), ", "b, ")
				src = strings.ReplaceAll(src, "(b, Some(a))", "(b, a)")
			}
			src = strings.NewReplacer("TYPE", d.typ, "DEFAULT", d.expr, "METHOD", method).Replace(src)
			out, err := trans.Transpile(src, "")
			require.NoError(t, err)
			assert.NotContains(t, out, "_gala_use")
		})
	}
}

// TestLeftOutDefaultsOfConstrainedParams does so for string defaults that call a
// method of a type parameter's constraint, which names the type parameters. The
// example go_generic_type_methods has one whose type names them too.
func TestLeftOutDefaultsOfConstrainedParams(t *testing.T) {
	const program = `package main

type Self[T any] interface {
    Me() T
}

type Seq[T any] interface {
    Head() T
}

struct Kg(N int)

func (k Kg) Me() Kg = k

struct Lb(N int)

func (l Lb) Me() Lb = l

struct Row(Name string)

func (r Row) Head() string = r.Name

func force[T any](x func() T) string = s"${x()}"

func self[A Self[A], B Self[B]](a A, b B, d string = DEFAULT) string = d

func seq[A Seq[B], B any](a A, b B, d string = SEQ) string = d

func selfSame[A Self[A], B Self[B]](a A, b B) string = self(a, b)

func selfSwapped[A Self[A], B Self[B]](a A, b B) string = self(b, a)

func selfApart[X Self[X], Y Self[Y]](x X, y Y) string = self(y, x)

func seqSwapped[A any, B Seq[A]](a A, b B) string = seq(b, a)

func seqApart[X any, Y Seq[X]](x X, y Y) string = seq(y, x)

func inMatch[A any, B Seq[A]](a A, b B) string = Some(1) match {
    case Some(_) => seq(b, a)
    case None() => ""
}

func main() {
    Println(selfSame(Kg(1), Lb(2)), selfSwapped(Kg(1), Lb(2)), selfApart(Kg(1), Lb(2)))
    Println(seqSwapped("x", Row("r")), seqApart("x", Row("r")), inMatch("x", Row("r")), force(() => 1))
}
`
	trans := newTranspiler()
	for _, form := range []string{"force(() => a.M())", `s"${a.M()}"`, `s"${Try(() => a.M())}"`, `s"${Try(() => a.M()).IsSuccess()}"`} {
		t.Run(form, func(t *testing.T) {
			src := strings.NewReplacer("DEFAULT", strings.ReplaceAll(form, "M()", "Me()"), "SEQ", strings.ReplaceAll(form, "M()", "Head()")).Replace(program)
			out, err := trans.Transpile(src, "")
			require.NoError(t, err)
			assert.NotContains(t, out, "_gala_use")
		})
	}
}

// TestDefaultsReadTheConstraintsOfTheirCaller: what a method of an earlier
// parameter gives is known where the caller's own type parameter types it,
// whatever the names of the two.
func TestDefaultsReadTheConstraintsOfTheirCaller(t *testing.T) {
	const program = `package main

type Self[T any] interface {
    Me() T
}

type Seq[T any] interface {
    Head() T
}

func two[A Self[A], B Seq[A]](a A, b B, d string = s"${Some(a.Me()).IsDefined()} ${Some(b.Head()).IsDefined()}") string = d

func same[A Self[A], B Seq[A]](a A, b B) string = two(a, b)

func apart[U Self[U], V Seq[U]](u U, v V) string = two(u, v)

func swapped[B Self[B], A Seq[B]](b B, a A) string = two(b, a)

struct P(N int)

// The constraint names a type parameter with the name of a type here
func heads[B comparable, A Seq[B]](a A, b B, d bool = a.Head() == a.Head()) bool = d

func named[P comparable, Q Seq[P]](q Q, p P) bool = heads(q, p)

func force[T any](x func() T) string = s"${x()}"

func tag[A Seq[B], B any](a A, d Tuple[A, string] = (a, force(() => a.Head()))) Tuple[A, string] = d

func carried[R any, Q Seq[R]](q Q) Tuple[Q, string] = tag[Q, R](q)

func crossed[A any, B Seq[A]](b B) Tuple[B, string] = tag[B, A](b)

func main() {}
`
	out, err := newTranspiler().Transpile(program, "")
	require.NoError(t, err)
	assert.NotContains(t, out, "_gala_use")
}
