package transformer_test

import (
	"os"
	"path/filepath"
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderResultOfGoFileConstant pins that a type parameter the call
// infers settles no placeholder result: an untyped constant of the package's
// own Go files or a comparison binds it only as a constant does (in
// `fold(Limit, toFloat(_))` Go infers U from the literal's float64), and a
// value or receiver such a call returned may be typed otherwise than Go types
// it, so the literal keeps the body's type, as on master (#1525).
func TestPlaceholderResultOfGoFileConstant(t *testing.T) {
	// Flag is a Go named type, distinct from bool: a literal returning one is
	// no `func(int) bool`.
	const goSrc = "package main\n\nconst Limit = 3\n\ntype Flag bool\n\nfunc IsOn(n int) Flag { return n > 0 }\n"
	tests := []struct{ name, body, want string }{
		{"the constant alone binds U", "Println(fold(Limit, toFloat(_)))", "func(__p0 int) float64"},
		{"a comparison of typed values is an untyped bool", "val a = 1\n    val b = 2\n    Println(fold(a < b, IsOn(_)))", "func(__p0 int) Flag"},
		{"a negated comparison too", "val a = 1\n    val b = 2\n    Println(fold(!(a < b), IsOn(_)))", "func(__p0 int) Flag"},
		{"a value a comparison-bound call returned leaves it to Go", "val a = 1\n    val b = 2\n    val c = fold(a < b, IsOn(_))\n    Println(fold(c, IsOn(_)))", "func(__p0 int) Flag"},
		{"a value a constant-bound call returned leaves it to Go", "val r = fold(Limit, toFloat(_))\n    Println(fold(r, toFloat(_)))", "func(__p0 int) float64"},
		{"a receiver a constant-bound call built leaves it to Go", "val bx = mkBox(Limit, toFloat(_))\n    Println(bx.Apply(toFloat(_)))", "func(__p0 int) float64"},
		{"a constant mixed with a typed value leaves it to Go", "val z = 1.5\n    Println(fold(Limit + z, toFloat(_)))", "func(__p0 int) float64"},
		{"a call over the constant leaves it to Go", "val z = 1.5\n    Println(fold(pick(Limit, z), toFloat(_)))", "func(__p0 int) float64"},
		{"a constant first leaves the typed argument's type to Go", "val z = 1.5\n    Println(both(Limit, z, toFloat(_)))", "func(__p0 int) float64"},
		{"a comparison first leaves the typed argument's type to Go", "val a = 1\n    val b = 2\n    val fl = IsOn(1)\n    Println(both(a < b, fl, IsOn(_)))", "func(__p0 int) Flag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			galaSrc := "package main\n\nfunc fold[U any](zero U, f func(int) U) U = f(2)\n\n" +
				"func both[U any](a U, b U, f func(int) U) U = f(4)\n\n" +
				"func pick[U any](a U, b U) U = b\n\n" +
				"struct Box[T any](V T)\n\nfunc (b Box[T]) Apply(f func(int) T) T = f(1)\n\n" +
				"func mkBox[U any](zero U, f func(int) U) Box[U] = Box(f(1))\n\n" +
				"func toFloat(n int) float64 = float64(n) * 1.5\n\nfunc main() {\n    " + tt.body + "\n}\n"
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "consts.go"), []byte(goSrc), 0o644))
			galaPath := filepath.Join(dir, "main.gala")
			require.NoError(t, os.WriteFile(galaPath, []byte(galaSrc), 0o644))

			p := transpiler.NewAntlrGalaParser()
			parsed := p.ParseFile(galaSrc)
			require.NoError(t, parsed.Err())
			richAST, err := analyzer.NewGalaAnalyzer(p, getStdSearchPath()).AnalyzeParsed(parsed, galaPath)
			require.NoError(t, err)
			// The Go files were read: otherwise Limit is no constant at all
			// and the case pins nothing.
			require.NotNil(t, richAST.GoTypeInfo)
			require.NotEmpty(t, richAST.GoTypeInfo.UntypedConstants)
			withNative(richAST, parsed)
			fset, file, err := transformer.NewGalaASTTransformer().Transform(richAST)
			require.NoError(t, err)
			out, err := generator.NewGoCodeGenerator().Generate(fset, file)
			require.NoError(t, err)
			checkGeneratedGo(t, out)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderExpectedResult pins that a placeholder lambda passed where a
// function with a known result is expected returns that result, as the
// explicit lambda does, and not the body's own type: Go accepts a function
// literal only of the exact type, so a `func(int) string` is no
// `func(int) any` (#1513). A result that is a type parameter not inferred yet
// still takes the body's type.
func TestPlaceholderExpectedResult(t *testing.T) {
	const header = `package main

type Shape interface {
    Area() int
}

struct Square(Side int)

func (s Square) Area() int = s.Side * s.Side

func apply(f func(int) any) any = f(1)

func applyPair(f func(int, int) any) any = f(3, 4)

func applyTo[T any](x T, f func(T) any) any = f(x)

func applyShape(f func(int) Shape) Shape = f(3)

func applyOpt(f func(int) Option[Shape]) Option[Shape] = f(2)

struct Rect(W int, H int)

func (r Rect) Area() int = r.W * r.H

func combine(f func(Shape, int) Shape) Shape = f(Square(2), 5)

func fold[U any](zero U, f func(int) U) U = f(2)

func foldO[U any](zero U, f func(int) Option[U]) Option[U] = f(2)

func toFloat(n int) float64 = float64(n) * 1.5

func applyF(f func(int) float64) float64 = f(2)

func pairUp(f func(int) Tuple[string, Shape]) Tuple[string, Shape] = f(3)

struct Acc(N int)

func (a Acc) ApplyF(f func(int) float64) float64 = f(a.N)

func applyD(f func(int) float64 = if (_ > 0) 1 else 0) float64 = f(5)

struct Scale(F func(int) float64)

func withDefault[U any](zero U, f func(int) U = toFloat(_)) U = f(2)

func pick[U any](a U, b U) U = b

func both[U any](a U, b U, f func(int) U) U = f(4)

func mapTo[T any, U any](x T, f func(T) U) U = f(x)

func describe(n int) string = s"n=$n"

struct Handler(Run func(int) any)

func main() {
    `
	tests := []struct {
		name, body, want string
	}{
		{"a call body", "Println(apply(describe(_)))", "func(__p0 int) any"},
		{"an operator body", "Println(apply(_ * 10))", "func(__p0 int) any"},
		{"two placeholders", "Println(applyPair(_ + _))", "func(__p0 int, __p1 int) any"},
		{"a generic callee's declared any", `Println(applyTo("go", _ + "!"))`, "func(__p0 string) any"},
		{"a struct field", "Println(Handler(_ + 1).Run(41))", "func(__p0 int) any"},
		{"an interface result", "Println(applyShape(Square(_)).Area())", "func(__p0 int) Shape"},
		{"a generic body lowered against the result", "Println(applyOpt(Some(Square(_))).IsDefined())", "func(__p0 int) std.Option[Shape]"},
		{"an if body whose branches differ", "Println(applyShape(if (_ > 2) Square(4) else Rect(1, 1)).Area())", "func(__p0 int) Shape"},
		{"placeholders of different types", "Println(combine(Rect(_.Area(), _)).Area())", "func(__p0 Shape, __p1 int) Shape"},
		{"an explicit lambda, for reference", "Println(apply((x) => describe(x)))", "func(x int) any"},
		{"a type parameter's result is the body's type", "Println(mapTo(3, _ * 2))", "func(__p0 int) int"},
		{"a result only a constant bound is the body's type", "Println(fold(0, toFloat(_)))", "func(__p0 int) float64"},
		{"a basic result the callee declares", "Println(applyF(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a result holding a basic type the callee declares", `Println(pairUp(("k", Square(_))).V2.Area())`, "func(__p0 int) std.Tuple[string, Shape]"},
		{"a basic result a method declares", "Println(Acc(6).ApplyF(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a basic result a default is lowered against", "Println(applyD())", "func(__p0 int) float64"},
		{"a basic result a struct field declares", "Println(Scale(if (_ > 0) 1 else 0).F(7))", "func(__p0 int) float64"},
		{"a basic result a written type argument binds", "Println(fold[float64](0, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic default only a constant binds is the body's type", "Println(withDefault(0))", "func(__p0 int) float64"},
		{"a slot only a constant binds is the body's type", "Println(pick(0, fold(0, toFloat(_))))", "func(__p0 int) float64"},
		{"a generic result only a constant bound is the body's type", "Println(foldO(0, Some(toFloat(_))))", "func(__p0 int) std.Option[float64]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderValuelessBodyForKnownResult pins that a placeholder whose
// body gives no value, passed where a function with a known result is
// expected, is a GALA error at the call, not Go that fails to build because a
// result-less literal is no `func(int) any`.
func TestPlaceholderValuelessBodyForKnownResult(t *testing.T) {
	const header = `package main

type Shape interface {
    Area() int
}

func apply(f func(int) any) any = f(1)

func applyShape(f func(int) Shape) Shape = f(1)

func shout(n int) {
    Println(n)
}

func main() {
    `
	for _, body := range []string{"Println(apply(shout(_)))", "Println(applyShape(shout(_)))", "Println(apply(Println(_)))"} {
		t.Run(body, func(t *testing.T) {
			_, err := transpileForVoidPlaceholder(t, header+body+"\n}\n")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "produces no value, but its value is used")
		})
	}
}

// TestPlaceholderCtorFieldResult pins that a placeholder lambda filling a
// constructor field takes the field's declared basic result where it names
// none of the type's type parameters — a sealed variant's field (through its
// companion Apply), a generic struct's or generic variant's concrete field,
// a literal's field of a struct with an Apply of its own (a named function
// type's too, #1553) — and keeps the body's type for a field whose result is
// a type parameter (#1537).
func TestPlaceholderCtorFieldResult(t *testing.T) {
	const header = `package main

sealed type Op {
    case Scale(F func(int) float64)
    case Name(Label string)
}

sealed type GOp[T any] {
    case GScale(V T, F func(int) float64)
}

struct Holder[T any](V T, F func(int) float64)

struct Mapper[T any](V T, G func(int) T)

struct Rate(F func(int) float64)

func (r Rate) Apply(g func(int) int) int = g(1)

struct Pair(A int, B int)

func (p Pair) Apply(f func(int) float64) float64 = f(3)

struct Same(F func(int) int)

func (s Same) Apply(f func(int) int) int = f(2)

type Handler func(int) float64

struct Rate2(F Handler)

func (r Rate2) Apply(g func(int) int) int = g(1)

struct SameF(F func(int) float64)

func (s SameF) Apply(f func(int) float64) float64 = f(1)

struct NoFunc(F func(int) float64, N int)

func (n NoFunc) Apply(x int) int = x

struct SS(F Sendable[func(int) float64])

func (s SS) Apply(g func(int) int) int = g(1)

struct Look(F func(int) Option[int])

func (l Look) Apply(g func(int) int) int = g(1)

struct W2[T any](V T, F func(int) float64)

func (w W2[T]) Apply(v T, f func(int) T) T = f(1)

struct Ms[T any](G Sendable[func(int) T])

func toFloat(n int) float64 = float64(n) * 1.5

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a literal's field of a named function type", "Println(Rate2(if (_ > 0) 1 else 0).F(2))", "func(__p0 int) float64"},
		{"an explicit lambda for a field of a named function type", "Println(Rate2((x) => 1.5).F(2))", "func(x int) float64"},
		{"a literal's field of Apply's very parameter type", "Println(SameF(if (_ > 0) 1 else 0).F(2))", "func(__p0 int) float64"},
		{"a literal's field where Apply has no function parameter", "Println(NoFunc(if (_ > 0) 1 else 0, 2).F(3))", "func(__p0 int) float64"},
		{"a literal's Sendable field", "Println(SS(if (_ > 0) 1 else 0).F(2))", "func(__p0 int) float64"},
		{"an explicit lambda for a literal's Sendable field", "Println(SS((x) => 1.5).F(2))", "func(x int) float64"},
		{"a literal's field of a signature not only of basic types", "Println(Look((x) => Some(x)).F(2))", "func(x int) std.Option[int]"},
		{"a literal's concrete field where Apply's parameter names a type parameter", "Println(W2(1, (x) => 2).F(3))", "func(x int) float64"},
		{"a generic struct's Sendable field by name", "Println(Ms[float64](G = if (_ > 0) 1 else 0).G(2))", "func(__p0 int) float64"},
		{"a literal's field of a type with an Apply of its own", "Println(Rate(if (_ > 0) 1.5 else 0.5).F(2))", "func(__p0 int) float64"},
		{"a literal's field, not Apply's parameter", "Println(Rate(if (_ > 0) 1 else 0).F(2))", "func(__p0 int) float64"},
		{"a literal's field by name", "Println(Rate(F = if (_ > 0) 1 else 0).F(2))", "func(__p0 int) float64"},
		{"an explicit lambda for a literal's field", "Println(Rate((x) => 1.5).F(2))", "func(x int) float64"},
		{"a call through the type's own Apply", "Println(Pair(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a field Apply types the same", "Println(Same(_ * 2).F(3))", "func(__p0 int) int"},
		{"a sealed variant's field", "Println(Scale(if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a sealed variant's field by name", "Println(Scale(F = if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic struct's concrete field", "Println(Holder(1, if (_ > 0) 1 else 0).F(2))", "func(__p0 int) float64"},
		{"a generic struct's concrete field by name", `Println(Holder(V = "x", F = if (_ > 0) 1 else 0).F(2))`, "func(__p0 int) float64"},
		{"a generic variant's concrete field", "Println(GScale(1, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a field whose result is a type parameter", "Println(Mapper(0, toFloat(_)).G(2))", "func(__p0 int) float64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestLiteralFieldIsNoTryThunk pins that a literal's function field is no
// Try thunk of the type's own Apply returning a Try, whether the field is
// retyped from Apply's parameter (#1549) or has its very type (#1553): the
// call builds the struct, so a fallible Go call there is GALA-E0049, as in a
// struct with no Apply, never a thunk that panics on the error.
func TestLiteralFieldIsNoTryThunk(t *testing.T) {
	tests := []struct{ name, decls, call string }{
		{"a field retyped from Apply's parameter",
			"struct Job(F func() int64)\n\nfunc (j Job) Apply(f func() int) Try[int] = Try(f)",
			`Job(() => strconv.ParseInt("x", 10, 64))`},
		{"a field of Apply's very parameter type",
			"struct Job(F func() int)\n\nfunc (j Job) Apply(f func() int) Try[int] = Try(f)",
			`Job(() => strconv.Atoi("oops"))`},
		{"a field Go-identical to Apply's parameter",
			"struct Job(F func() uint8)\n\nfunc (j Job) Apply(f func() byte) Try[byte] = Try(f)",
			`Job(() => strconv.Atoi("oops"))`},
		{"Apply's parameter of a named function type",
			"type TH func() int\n\nstruct Job(F func() int)\n\nfunc (j Job) Apply(f TH) Try[int] = Try(f)",
			`Job(() => strconv.Atoi("13"))`},
		{"Apply's parameter naming the type's type parameter",
			"struct Job[T any](F func() int)\n\nfunc (j Job[T]) Apply(f func() T) Try[T] = Try(f)",
			`Job[int](() => strconv.Atoi("7"))`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\n\nimport \"strconv\"\n\n" + tt.decls + "\n\n" +
				"func main() {\n    Println(" + tt.call + ".F())\n}\n"
			_, err := transpileForVoidPlaceholder(t, src)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0049")
		})
	}
}

// TestLiteralFieldSendableCapture pins that a literal of a struct with an
// Apply of its own checks a lambda's captures against the field it fills,
// never Apply's parameter there (#1553): a `Sendable[F]` field rejects a
// captured var (GALA-E0037), as for a struct with no Apply, and a plain
// function field accepts one where Apply's parameter is Sendable.
func TestLiteralFieldSendableCapture(t *testing.T) {
	tests := []struct {
		name, decls, call string
		rejected          bool
	}{
		{"a Sendable field, Apply's parameter plain",
			"struct S(F Sendable[func(int) int])\n\nfunc (s S) Apply(g func(int) int) int = g(1)",
			"S((x) => k * x).F(2)", true},
		{"a Sendable field of another signature than Apply's parameter",
			"struct S(F Sendable[func(int) float64])\n\nfunc (s S) Apply(g func(int) int) int = g(1)",
			"S((x) => float64(k * x)).F(2)", true},
		{"a plain field, Apply's parameter Sendable",
			"struct S(F func(int) int)\n\nfunc (s S) Apply(g Sendable[func(int) int]) int = g(1)",
			"S((x) => k * x).F(2)", false},
		{"a Sendable field by name, Apply's parameter plain",
			"struct S(F Sendable[func(int) int])\n\nfunc (s S) Apply(g func(int) int) int = g(1)",
			"S(F = (x) => k * x).F(2)", true},
		{"a Sendable field of a struct with no Apply",
			"struct S(F Sendable[func(int) int])",
			"S((x) => k * x).F(2)", true},
		{"a Sendable field of a struct with no Apply, by name",
			"struct S(F Sendable[func(int) int])",
			"S(F = (x) => k * x).F(2)", true},
		{"a plain field by name, Apply's parameter of its name Sendable",
			"struct S(F func(int) int)\n\nfunc (s S) Apply(F Sendable[func(int) int]) int = F(1)",
			"S(F = (x) => k * x).F(2)", false},
		{"a call through the Sendable parameter of the type's Apply",
			"struct S(N int)\n\nfunc (s S) Apply(g Sendable[func(int) int]) int = g(s.N)",
			"S(1)((x) => k * x)", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\n\n" + tt.decls + "\n\n" +
				"func main() {\n    var k = 2\n    k = 3\n    Println(" + tt.call + ")\n}\n"
			_, err := transpileForVoidPlaceholder(t, src)
			if !tt.rejected {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0037")
		})
	}
}

// TestApplyOnAliasReportsE0048 pins that a call through an Apply declared on
// a type GALA rejects a method on (an alias of a function or basic type)
// settles nothing (#1549): the Apply is GALA-E0048, reported first, not a
// constant error from a result settled by it.
func TestApplyOnAliasReportsE0048(t *testing.T) {
	tests := []struct{ name, decl, call string }{
		{"a function-type alias", "type Handler func(int) float64", "Handler"},
		{"a basic-type alias", "type Millis int64", "Millis"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\n\n" + tt.decl + "\n\n" +
				"func (h " + tt.call + ") Apply(f func(int) int) int = f(1)\n\n" +
				"func main() {\n    val h = " + tt.call + "(if (_ > 0) 1.5 else 0.5)\n    Println(h)\n}\n"
			_, err := transpileForVoidPlaceholder(t, src)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0048")
			assert.NotContains(t, err.Error(), "GALA-E0091")
		})
	}
}
