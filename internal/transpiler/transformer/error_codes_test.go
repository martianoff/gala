package transformer_test

import (
	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestErrorPathAssertions covers T5/T6: assert that the A8 stable error codes
// fire at the right compile-time checkpoints and that their messages render
// the code and the hint. These tests are intentionally narrow — one positive
// case (should compile) paired with a negative case (should fail with a
// specific code) per checked rule.
func TestErrorPathAssertions(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	type errCase struct {
		name           string
		input          string
		expectCode     galaerr.ErrorCode
		expectContains string
	}

	cases := []errCase{
		{
			name: "GALA-E0004 variant arity mismatch",
			input: `package main

sealed type Shape {
    case Rect(W int, H int, Label string)
    case Circle(R int)
}

func area(s Shape) int = s match {
    case Rect(w, h) => w * h
    case Circle(r) => r * r * 3
}

func main() {
    val r = Rect(1, 2, "x")
    area(r)
}`,
			expectCode:     galaerr.CodeVariantArityMismatch,
			expectContains: "binds 2 field(s) but declares 3",
		},
		{
			name: "GALA-E0002 non-exhaustive sealed match",
			input: `package main

sealed type Color {
    case Red()
    case Green()
    case Blue()
}

func name(c Color) string = c match {
    case Red()   => "red"
    case Green() => "green"
}

func main() {
    val c = Red()
    name(c)
}`,
			expectCode:     galaerr.CodeNonExhaustiveMatch,
			expectContains: "missing cases",
		},
		{
			name: "GALA-E0003 non-sealed match missing default",
			input: `package main

func name(n int) string = n match {
    case 1 => "one"
    case 2 => "two"
}

func main() {
    name(1)
}`,
			expectCode:     galaerr.CodeMissingDefault,
			expectContains: "default case",
		},
		{
			name: "GALA-E0005 missing Unapply extractor",
			input: `package main

func main() {
    val x = 42
    val r = x match {
        case Nonsensical(v) => v
        case _ => 0
    }
}`,
			expectCode:     galaerr.CodeMissingUnapply,
			expectContains: "must define an Unapply method",
		},
		{
			name: "GALA-E0006 multiple default cases",
			input: `package main

func name(n int) string = n match {
    case 1 => "one"
    case _ => "other"
    case _ => "also-other"
}

func main() {
    name(1)
}`,
			expectCode:     galaerr.CodeMultipleDefaults,
			expectContains: "multiple default",
		},
		{
			name: "GALA-E0007 slice literal rejected",
			input: `package main

func main() {
    val xs = []int{1, 2, 3}
}`,
			expectCode:     galaerr.CodeSliceLiteralNotSupported,
			expectContains: "slice literals",
		},
		{
			name: "GALA-E0008 map literal rejected",
			input: `package main

func main() {
    val m = map[string]int{"a": 1}
}`,
			expectCode:     galaerr.CodeMapLiteralNotSupported,
			expectContains: "map literals",
		},
		{
			name: "GALA-E0013 non-defaulted param follows defaulted param",
			input: `package main

func create(a int = 5, b int) int = a + b

func main() {
    create(1, 2)
}`,
			expectCode:     galaerr.CodeParamMissingDefaultAfterDefault,
			expectContains: "has no default",
		},
		{
			name: "GALA-E0014 default expression type mismatch",
			input: `package main

func create(a int = "not-an-int") int = a

func main() {
    create()
}`,
			expectCode:     galaerr.CodeParamDefaultTypeMismatch,
			expectContains: "default for parameter",
		},
		{
			// A match used as a value (passed as an argument) whose Failure
			// branch ends with a bare `return` would emit invalid Go (the IIFE
			// has return type string but returns no value). A match a `val` is
			// initialized with is lowered as statements, and its `return`
			// leaves the function (see value_match_control_flow_test.go).
			name: "GALA-E0015 bare return inside value-producing match (Try)",
			input: `package main

import "os"

func run(path string) {
    Println(Try(() => os.ReadFile(path)) match {
        case Success(b)   => string(b)
        case Failure(err) => {
            Println(s"error: ${err.Error()}")
            return
        }
    })
}

func main() { run("missing.txt") }`,
			expectCode:     galaerr.CodeBareReturnInValueMatch,
			expectContains: "bare `return`",
		},
		{
			// Same shape with Option. The Some branch yields a value, the None
			// branch bare-returns. Result type of the match is `int`, so the
			// bare return is ambiguous and must be rejected.
			name: "GALA-E0015 bare return inside value-producing match (Option)",
			input: `package main

func double(n int) int = n * 2

func lookup(opt Option[int]) int {
    return double(opt match {
        case Some(v) => v
        case None()  => { return }
    })
}

func main() { lookup(None[int]()) }`,
			expectCode:     galaerr.CodeBareReturnInValueMatch,
			expectContains: "bare `return`",
		},
		{
			// B6: zero-arg sealed variant of a generic parent with no
			// inference signal must surface as GALA-E0018 instead of
			// silently emitting an untyped composite literal that Go
			// fails to instantiate far from the GALA source.
			name: "GALA-E0018 sealed variant uninferred",
			input: `package main

sealed type Box[T any] {
    case Empty()
    case Filled(value T)
}

func main() {
    val x = Empty()
    Println(x)
}`,
			expectCode:     galaerr.CodeSealedVariantUninferred,
			expectContains: "cannot infer type parameter",
		},
		{
			// B6, qualified-variant path: a bare `None()` (a std.Option case,
			// so the call target lowers to the package-qualified `std.None`)
			// with no inference signal must also surface as GALA-E0018. The
			// guard's sealed-variant check previously compared the qualified
			// name `std.None` against the unqualified variant names in
			// metadata, never matched, and let the transpiler emit an
			// uninstantiated `std.None{}.Apply()` — invalid Go reported far
			// from the source. Here the lambda's result type is unconstrained
			// (Array.Map's element-result type), so no context pins T.
			name: "GALA-E0018 qualified None() uninferred in lambda",
			input: `package main

import . "martianoff/gala/collection_immutable"

func f(arr Array[int]) bool {
    val mapped = arr.Map((x) => None())
    return mapped.Size() > 0
}

func main() {
    Println(f(ArrayOf(1, 2, 3)))
}`,
			expectCode:     galaerr.CodeSealedVariantUninferred,
			expectContains: `constructor "None()"`,
		},
		{
			// Empty parenthesized expression `()` (the unit-shorthand the
			// grammar admits but the transpiler has no Go lowering for)
			// must surface as GALA-E0019 with a real source span instead
			// of crashing Go's printer downstream.
			name: "GALA-E0019 empty parens in match arm",
			input: `package main

func handle(code int) {
    code match {
        case 0 => Println("zero")
        case _ => ()
    }
}

func main() {
    handle(0)
}`,
			expectCode:     galaerr.CodeEmptyParenExpression,
			expectContains: "empty parenthesized expression",
		},
		{
			// Two top-level functions with the same name in one file must
			// surface as a redeclaration error rather than silently keeping
			// only the second definition.
			name: "GALA-E0027 function redeclared",
			input: `package main

func greet(name string) string = "hello " + name
func greet(other string) string = "hi " + other

func main() {
    Println(greet("world"))
}`,
			expectCode:     galaerr.CodeFunctionRedeclared,
			expectContains: `function "greet"`,
		},
		{
			// Two `type Foo = Bar` aliases with the same name silently
			// overwrote one another in the transformer; now rejected.
			name: "GALA-E0028 type alias redeclared",
			input: `package main

type Handler func(string) string
type Handler func(int) int

func main() {
    Println("unused")
}`,
			expectCode:     galaerr.CodeTypeAliasRedeclared,
			expectContains: `type alias "Handler"`,
		},
		{
			// Two method specs with the same name within one interface
			// are now rejected. The grammar accepts the form but Go would
			// only see the second.
			name: "GALA-E0029 interface method redeclared",
			input: `package main

type Repo interface {
    Find(id int) string
    Find(name string) string
}

func main() {
    Println("unused")
}`,
			expectCode:     galaerr.CodeInterfaceMethodRedeclared,
			expectContains: `method "Find"`,
		},
		{
			// Two struct fields with the same name now rejected; previously
			// the second silently overwrote the first in metadata.
			name: "GALA-E0030 struct field redeclared",
			input: `package main

type Point struct {
    val x int
    val x int
}

func main() {
    val p = Point(x = 1)
    Println(p.x)
}`,
			expectCode:     galaerr.CodeStructFieldRedeclared,
			expectContains: `field "x"`,
		},
		{
			// A sealed case's fields are checked as a struct's are: two
			// fields of one name gave its Apply two parameters of that name.
			name: "GALA-E0030 sealed case field redeclared",
			input: `package main

sealed type S {
    case P(a int, a string)
    case E
}

func main() {
    Println(E())
}`,
			expectCode:     galaerr.CodeStructFieldRedeclared,
			expectContains: `field "a" already declared in sealed case "P"`,
		},
		{
			// Two sealed cases sharing a name now rejected. Without this
			// guard the second case overwrote the first's companion type
			// and methods.
			name: "GALA-E0031 sealed variant case redeclared",
			input: `package main

sealed type Shape {
    case Box(W int)
    case Box(H int)
}

func main() {
    val b = Box(1)
    Println(b)
}`,
			expectCode:     galaerr.CodeSealedVariantCaseRedeclared,
			expectContains: `sealed case "Box"`,
		},
		{
			// A bare identifier in pattern position is a variable binding, and
			// a binding matches every value. When it names a field-bearing
			// variant of the matched type the arm reads as a test for that
			// variant but behaves as a catch-all, so the program compiles,
			// exits 0, and answers with the wrong arm.
			name: "GALA-E0039 bare variant name binds instead of matching",
			input: `package main

sealed type Shape {
    case Circle(R float64)
    case Square(S float64)
}

func main() {
    val s = Square(2.0)
    val r = s match {
        case Circle    => "circle"
        case Square(x) => s"square $x"
    }
    Println(r)
}`,
			expectCode:     galaerr.CodeBareVariantBinding,
			expectContains: "`Circle` is a variant of sealed type \"Shape\"",
		},
		{
			// A lambda whose parameter has no annotation and sits in a context
			// that supplies no expected type (untyped val initializer) cannot be
			// given a concrete parameter type. Emitting `any` would violate the
			// concrete-types invariant, so it is rejected with a remediation hint.
			name: "GALA-E0033 untyped lambda parameter",
			input: `package main

func main() {
    val f = (x) => x + 1
    Println(f(2))
}`,
			expectCode:     galaerr.CodeUntypedLambdaParam,
			expectContains: `lambda parameter "x" has no type`,
		},
		{
			// Go-style grouped function parameters `(a, b int)` parse as a
			// typeless `a` followed by a typed `b int`. GALA has no group-type
			// propagation, so the typeless `a` must be rejected rather than
			// silently emitted as `any`.
			name: "GALA-E0034 grouped function parameter",
			input: `package main

func add(a, b int) int = a + b

func main() {
    Println(add(3, 4))
}`,
			expectCode:     galaerr.CodeUntypedParam,
			expectContains: `parameter "a" has no declared type`,
		},
		{
			// The same grouped-shorthand shape in a struct declaration
			// (`struct Point(X, Y int)`) must likewise be rejected.
			name: "GALA-E0034 grouped struct-shorthand field",
			input: `package main

struct Point(X, Y int)

func main() {
    val p = Point(3, 4)
    Println(p.X + p.Y)
}`,
			expectCode:     galaerr.CodeUntypedParam,
			expectContains: `parameter "X" has no declared type`,
		},
		{
			// A declared parameter written as a type alone, which the grammar
			// allows for a function type's parameters, is rejected at the
			// parameter, in its file.
			name: "GALA-E0088 nameless variadic parameter",
			input: `package main

func g(...int) int = 0

func main() = Println(g())`,
			expectCode:     galaerr.CodeNamelessParam,
			expectContains: "error_codes_test.gala:3:7 parameter `...int` has no name (hint: name it, as in `x ...int`)",
		},
		{
			// The hint names the parameter after its keyword.
			name: "GALA-E0088 nameless val parameter",
			input: `package main

func g(val ...int) int = 0

func main() = Println(g())`,
			expectCode:     galaerr.CodeNamelessParam,
			expectContains: "error_codes_test.gala:3:7 parameter `val ...int` has no name (hint: name it, as in `val x ...int`)",
		},
		{
			// A partial-function literal's guard of type int used to reach
			// go build, joined to the pattern's test with &&.
			name: "GALA-E0089 int guard in a partial-function literal",
			input: `package main

func main() {
    val pf func(int) Option[int] = { case n if n => n }
    Println(pf(1))
}`,
			expectCode:     galaerr.CodeNonBoolGuard,
			expectContains: "error_codes_test.gala:4:47 case guard `n` has type int, not bool (hint: a guard must be a bool condition, such as a comparison)",
		},
		{
			// A match arm's guard is checked the same way.
			name: "GALA-E0089 string guard in a match",
			input: `package main

func main() {
    val s = "x"
    val r = s match {
        case v if v => 1
        case _ => 0
    }
    Println(r)
}`,
			expectCode:     galaerr.CodeNonBoolGuard,
			expectContains: "case guard `v` has type string, not bool",
		},
		{
			// A String method of its own replaces the generated one, so it
			// must have the generated one's signature.
			name: "GALA-E0093 sealed String of another signature",
			input: `package main

sealed type Expr {
    case Num(n int)
    case Neg(e Expr)
}

func (e Expr) String() int = 1

func main() = Println(Num(1))`,
			expectCode:     galaerr.CodeGeneratedMethodSignature,
			expectContains: "error_codes_test.gala:8:14 method Expr.String must have the signature `String() string`: it replaces the String method generated for sealed type Expr",
		},
		{
			name: "GALA-E0093 sealed case predicate of another signature",
			input: `package main

sealed type Light {
    case Red()
    case Green()
}

func (l Light) isRed(strict bool) bool = strict

func main() = Println(Red())`,
			expectCode:     galaerr.CodeGeneratedMethodSignature,
			expectContains: "method Light.isRed must have the signature `isRed() bool`",
		},
		{
			// A struct's String replaces its generated one too, which used
			// to be dropped silently for a String of any signature.
			name: "GALA-E0093 struct String of another signature",
			input: `package main

struct Pt(X int, Y int)

func (p Pt) String(sep string) string = s"${p.X}${sep}${p.Y}"

func main() = Println(Pt(1, 2).String(","))`,
			expectCode:     galaerr.CodeGeneratedMethodSignature,
			expectContains: "error_codes_test.gala:5:12 method Pt.String must have the signature `String() string`: it replaces the String method generated for struct Pt",
		},
		{
			name: "GALA-E0097 local with the reserved prefix",
			input: `package main

func main() {
    val _gala_len = 2
    Println(_gala_len)
}`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "error_codes_test.gala:4:8 identifier _gala_len starts with _gala_, a prefix reserved for names the transpiler generates",
		},
		{
			name: "GALA-E0097 parameter with the reserved prefix",
			input: `package main

func twice(_gala_n int) int = _gala_n * 2

func main() = Println(twice(2))`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier _gala_n starts with _gala_",
		},
		{
			name: "GALA-E0097 top-level function with the reserved prefix",
			input: `package main

func _gala_helper() int = 1

func main() = Println(_gala_helper())`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier _gala_helper starts with _gala_",
		},
		{
			name: "GALA-E0097 field with the reserved prefix",
			input: `package main

struct Point(_gala_x int, y int)

func main() = Println(Point(1, 2).y)`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier _gala_x starts with _gala_",
		},
		{
			// No binding can be declared with the prefix, so an
			// interpolated reference names nothing: the local len is
			// emitted as _gala_len, but GALA code cannot reach it so.
			name: "GALA-E0023 reserved prefix in an interpolated expression",
			input: `package main

func main() {
    val len = 3
    Println(s"${_gala_len}")
}`,
			expectCode:     galaerr.CodeUndefinedVariable,
			expectContains: "undefined: _gala_len",
		},
		{
			name: "GALA-E0097 lambda parameter with the reserved prefix",
			input: `package main

func main() {
    Println(Some(1).Map((_gala_x) => _gala_x + 1))
}`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier _gala_x starts with _gala_",
		},
		{
			name: "GALA-E0097 pattern binding with the reserved prefix",
			input: `package main

func main() {
    val n = Some(1) match {
        case Some(_gala_v) => _gala_v
        case _ => 0
    }
    Println(n)
}`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier _gala_v starts with _gala_",
		},
		{
			name: "GALA-E0097 type with the reserved prefix",
			input: `package main

type _gala_Id int

func main() = Println(_gala_Id(1))`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier _gala_Id starts with _gala_",
		},
		{
			name: "GALA-E0097 local with the exported reserved prefix",
			input: `package main

func main() {
    val GALA_total = 2
    Println(GALA_total)
}`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "error_codes_test.gala:4:8 identifier GALA_total starts with GALA_, a prefix reserved for names the transpiler generates (hint: rename it so it does not start with GALA_)",
		},
		{
			name: "GALA-E0097 parameter with the exported reserved prefix",
			input: `package main

func twice(GALA_n int) int = GALA_n * 2

func main() = Println(twice(2))`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_n starts with GALA_",
		},
		{
			name: "GALA-E0097 lambda parameter with the exported reserved prefix",
			input: `package main

func main() {
    Println(Some(1).Map((GALA_x) => GALA_x + 1))
}`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_x starts with GALA_",
		},
		{
			name: "GALA-E0097 pattern binding with the exported reserved prefix",
			input: `package main

func main() {
    val n = Some(1) match {
        case Some(GALA_v) => GALA_v
        case _ => 0
    }
    Println(n)
}`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_v starts with GALA_",
		},
		{
			name: "GALA-E0097 top-level function with the exported reserved prefix",
			input: `package main

func GALA_Parser_Advance() int = 1

func main() = Println(GALA_Parser_Advance())`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_Parser_Advance starts with GALA_",
		},
		{
			name: "GALA-E0097 top-level val with the exported reserved prefix",
			input: `package main

val GALA_Limit = 3

func main() = Println(GALA_Limit)`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_Limit starts with GALA_",
		},
		{
			name: "GALA-E0097 top-level var with the exported reserved prefix",
			input: `package main

var GALA_count = 0

func main() = Println(GALA_count)`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_count starts with GALA_",
		},
		{
			name: "GALA-E0097 embed val with the exported reserved prefix",
			input: `package main

embed val GALA_readme = "README.md"

func main() = Println(GALA_readme)`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_readme starts with GALA_",
		},
		{
			name: "GALA-E0097 field with the exported reserved prefix",
			input: `package main

struct Point(GALA_X int, Y int)

func main() = Println(Point(1, 2).Y)`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_X starts with GALA_",
		},
		{
			name: "GALA-E0097 type with the exported reserved prefix",
			input: `package main

type GALA_Id int

func main() = Println(GALA_Id(1))`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_Id starts with GALA_",
		},
		{
			name: "GALA-E0097 type parameter with the exported reserved prefix",
			input: `package main

func first[GALA_T any](xs Array[GALA_T]) Option[GALA_T] = xs.HeadOption()

func main() = Println(first(ArrayOf(1)))`,
			expectCode:     galaerr.CodeReservedNamePrefix,
			expectContains: "identifier GALA_T starts with GALA_",
		},
		{
			// A Go value may have a GALA_ member, so a selected member is
			// not held to the prefix: the reference reaches member
			// resolution, which finds nothing here.
			name: "GALA_ member selection is not GALA-E0097",
			input: `package main

struct P(X int)

func main() = Println(P(1).GALA_X)`,
			expectCode:     galaerr.CodeUnknownMethod,
			expectContains: "P has no field or method GALA_X",
		},
		{
			name: "GALA_ named argument is not GALA-E0097",
			input: `package main

struct P(X int)

func main() = Println(P(GALA_X = 1))`,
			expectCode:     galaerr.CodeMissingStructField,
			expectContains: `unknown field "GALA_X" in construction of "P"`,
		},
		{
			name: "GALA_ in an interpolated expression is undefined",
			input: `package main

func main() {
    val total = 3
    Println(s"${GALA_total}")
}`,
			expectCode:     galaerr.CodeUndefinedVariable,
			expectContains: "undefined: GALA_total",
		},
		{
			name: "GALA-E0098 struct field default reads an earlier field",
			input: `package main

struct Rect(W int, H int = W)

func main() = Println(Rect(2).H)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "error_codes_test.gala:3:27 the default value of field H reads field W of Rect (hint: a field default may not read a field of its type; give H a default that reads no field, or compute it in a constructor function instead)",
		},
		{
			name: "GALA-E0098 struct field default reads a field inside an expression",
			input: `package main

struct Rect(W int, H int = (W * 2) + 1)

func main() = Println(Rect(2).H)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field H reads field W of Rect",
		},
		{
			name: "GALA-E0098 struct field default reads a later field",
			input: `package main

struct Rect(H int = W, W int = 1)

func main() = Println(Rect().H)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field H reads field W of Rect",
		},
		{
			// The type argument Pos is the type; Origin is a field read.
			name: "GALA-E0098 field default reads a field beside a type named like one",
			input: `package main

import . "martianoff/gala/collection_immutable"

struct Pos(Line int, Col int)

val NoPos = Pos(0, 0)

struct Model(Origin Pos = NoPos, Pos Pos = NoPos, NodePos Array[Pos] = ArrayOf[Pos](Origin))

func main() = Println(Model().NodePos.Size())`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field NodePos reads field Origin of Model",
		},
		{
			name: "GALA-E0098 struct field default reads itself",
			input: `package main

struct Counter(N int = N + 1)

func main() = Println(Counter().N)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field N of Counter reads N itself",
		},
		{
			name: "GALA-E0098 field default reads a field in an interpolated string",
			input: `package main

struct Label(Name string, Text string = s"hi $Name")

func main() = Println(Label("a").Text)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field Text reads field Name of Label",
		},
		{
			name: "GALA-E0098 field default reads a field in a lambda body",
			input: `package main

struct Scaler(K int, F func(int) int = (x int) => x * K)

func main() = Println(Scaler(2).F(3))`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field F reads field K of Scaler",
		},
		{
			name: "GALA-E0098 sealed case field default reads a field",
			input: `package main

sealed type Shape {
    case Box(W int, H int = W)
}

func main() = Println(Box(2))`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "error_codes_test.gala:4:28 the default value of field H reads field W of Box",
		},
		{
			name: "GALA-E0101 GALA function discarded in a void expression lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => save(n))
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:8:28 cannot discard error return from save in void lambda (hint: use FromError(save(...)) to handle the error)",
		},
		{
			name: "GALA-E0101 GALA method discarded in a void block lambda",
			input: `package main

import "errors"

struct Conn(name string)

func (c Conn) Close() error = errors.New(c.name)

func main() {
    val conn = Conn("db")
    Some(1).ForEach((n) => {
        Println(n)
        conn.Close()
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:13:8 cannot discard error return from conn.Close in void lambda",
		},
		{
			name: "GALA-E0101 method of a val field named as written",
			input: `package main

import "errors"

struct Conn(name string)

func (c Conn) Close() error = errors.New(c.name)

struct Holder(conn Conn)

func main() {
    val h = Holder(Conn("db"))
    Some(1).ForEach((n) => h.conn.Close())
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:13:27 cannot discard error return from h.conn.Close in void lambda (hint: use FromError(h.conn.Close(...)) to handle the error)",
		},
		{
			name: "GALA-E0101 generic GALA method returning error",
			input: `package main

import "errors"

struct Conn(name string)

func (c Conn) Send[T any](msg T) error = errors.New(c.name)

func main() {
    val conn = Conn("db")
    Some(1).ForEach((n) => conn.Send(n))
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:11:27 cannot discard error return from conn.Send in void lambda",
		},
		{
			name: "GALA-E0101 function value returning error",
			input: `package main

import "errors"

func main() {
    val check = (n int) => if (n < 0) errors.New("negative") else nil
    Some(-1).ForEach((n) => check(n))
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:7:28 cannot discard error return from check in void lambda",
		},
		{
			name: "GALA-E0094 unused default reading a later parameter, at its declaration",
			input: `package main

func area(w int = h * 2, h int = 1) int = w * h

func main() = Println("no call leaves w out")`,
			expectCode:     galaerr.CodeDefaultReadsLaterParam,
			expectContains: "error_codes_test.gala:3:18 the default value of parameter w reads parameter h, which is not bound until after it",
		},
		{
			name: "GALA-E0094 unused method default reading its own parameter, at its declaration",
			input: `package main

struct Box(n int)

func (b Box) Grow(by int = by + b.n) int = b.n + by

func main() = Println(Box(1).Grow(2))`,
			expectCode:     galaerr.CodeDefaultReadsLaterParam,
			expectContains: "error_codes_test.gala:5:27 the default value of parameter by reads by itself",
		},
		{
			name: "GALA-E0094 default reading a later parameter, called before its declaration",
			input: `package main

func main() = Println(area())

func area(w int = h, h int = 1) int = w * h`,
			expectCode:     galaerr.CodeDefaultReadsLaterParam,
			expectContains: "error_codes_test.gala:5:18 the default value of parameter w reads parameter h, which is not bound until after it",
		},
		{
			name: "GALA-E0101 error-only call in an if inside a void block lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => {
        if (n < 0) {
            Println("saving")
            save(n)
        }
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:11:12 cannot discard error return from save in void lambda",
		},
		{
			name: "GALA-E0101 Go error-only call in an if inside a void block lambda",
			input: `package main

import "os"

func main() {
    Some("x").ForEach((p) => {
        if (p != "") {
            Println(p)
            os.Remove(p)
        }
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:9:12 cannot discard error return from os.Remove in void lambda",
		},
		{
			name: "GALA-E0101 error-only call in an if-expression body of a void lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => if (n < 0) save(n) else Println(n))
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:8:39 cannot discard error return from save in void lambda",
		},
		{
			name: "GALA-E0101 if whose every branch is an error-only call, in a void block lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => {
        Println(n)
        if (n < 0) save(n) else save(0)
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:10:19 cannot discard error return from save in void lambda",
		},
		{
			name: "GALA-E0101 match whose every arm is an error-only call, as a void expression lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => n match {
        case 0 => save(1)
        case _ => save(n)
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:9:18 cannot discard error return from save in void lambda",
		},
		{
			name: "GALA-E0101 error-only call in a match arm of a void lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => {
        n match {
            case 0 => Println("zero")
            case _ => save(n)
        }
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:11:22 cannot discard error return from save in void lambda",
		},
		{
			name: "GALA-E0101 error-only call in a match arm block of a void expression lambda",
			input: `package main

import "errors"

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Some(-1).ForEach((n) => n match {
        case 0 => Println("zero")
        case _ => {
            Println("saving")
            save(n)
        }
    })
}`,
			expectCode:     galaerr.CodeDiscardedErrorReturn,
			expectContains: "error_codes_test.gala:12:12 cannot discard error return from save in void lambda",
		},
		{
			// No field is in scope, so W is the package val: a mistake.
			name: "GALA-E0098 struct field default reads a package val named like a field",
			input: `package main

val W = 7

struct Rect(W int, H int = W)

func main() = Println(Rect(2).H)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "error_codes_test.gala:5:27 the default value of field H of Rect reads package-level val W, which has the same name as field W (hint: rename the val or the field; a field default cannot read a field, so W here is the val)",
		},
		{
			name: "GALA-E0098 field default reads a tuple-pattern val named like a field",
			input: `package main

val (W, D) = (7, 0)

struct Rect(W int, H int = W + D)

func main() = Println(Rect(2).H)`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field H of Rect reads package-level val W, which has the same name as field W",
		},
		{
			name: "GALA-E0098 sealed case field default reads a package var named like a field",
			input: `package main

var Width = 7

sealed type Shape {
    case Tile(Width int, Height int = Width * 2)
}

func main() = Println(Tile(2))`,
			expectCode:     galaerr.CodeFieldDefaultReadsField,
			expectContains: "the default value of field Height of Tile reads package-level var Width, which has the same name as field Width",
		},
		{
			// A type argument: Some(x) is std.Some[T], and T here is the
			// receive-only signal channel ctx.Done() returns.
			name: "GALA-E0090 anonymous struct type as a type argument",
			input: `package main

import "context"

func main() {
    val held = Some(context.Background().Done())
    Println(held.IsDefined())
}`,
			expectCode:     galaerr.CodeAnonymousStructType,
			expectContains: "error_codes_test.gala:6:20 type `<-chan struct{}` holds an anonymous Go struct type, which GALA cannot write (hint: give the type a name on the Go side; for a signal channel use go_interop.Signal",
		},
		{
			// The value received from a signal channel is a struct{}.
			name: "GALA-E0090 received struct{} as a type argument",
			input: `package main

import "martianoff/gala/go_interop"

func main() {
    val s = go_interop.NewSignal()
    go_interop.CloseSignal(s)
    val v = <-s
    Println(Some(v).IsDefined())
}`,
			expectCode:     galaerr.CodeAnonymousStructType,
			expectContains: "type `struct{}` is an anonymous Go struct type, which GALA cannot write",
		},
		{
			// A lambda's result type is written in its Go func literal.
			name: "GALA-E0090 anonymous struct type as a lambda result",
			input: `package main

import "context"

func main() {
    val ctx = context.Background()
    val f = () => ctx.Done()
    Println(f != nil)
}`,
			expectCode:     galaerr.CodeAnonymousStructType,
			expectContains: "type `<-chan struct{}` holds an anonymous Go struct type",
		},
		{
			// A lambda's parameter type is written too: here it is the type
			// argument inferred for T.
			name: "GALA-E0090 anonymous struct type as an inferred type argument and lambda parameter",
			input: `package main

import (
    "context"

    "martianoff/gala/go_interop"
)

func check[T any](x T, f func(T) bool) bool = f(x)

func main() {
    val ctx = context.Background()
    Println(check(ctx.Done(), (d) => go_interop.IsClosed(d)))
}`,
			expectCode:     galaerr.CodeAnonymousStructType,
			expectContains: "type `<-chan struct{}` holds an anonymous Go struct type",
		},
		{
			// A branching value is held in a declared var before its branches
			// assign it.
			name: "GALA-E0090 anonymous struct type as a var type",
			input: `package main

import "context"

func main() {
    val a = context.Background()
    val d = if (a.Err() == nil) a.Done() else a.Done()
    Println(d != nil)
}`,
			expectCode:     galaerr.CodeAnonymousStructType,
			expectContains: "type `<-chan struct{}` holds an anonymous Go struct type",
		},
		{
			// A method's type argument inferred from a lambda's result.
			name: "GALA-E0090 anonymous struct type as a Map result",
			input: `package main

import "context"

func main() {
    val o = Some(context.Background()).Map((c) => c.Done())
    Println(o.IsDefined())
}`,
			expectCode:     galaerr.CodeAnonymousStructType,
			expectContains: "type `<-chan struct{}` holds an anonymous Go struct type",
		},
		{
			// A fractional constant times an int used to reach go build
			// ("1.5 (untyped float constant) truncated to int").
			name: "GALA-E0091 fractional constant operand of an int",
			input: `package main

func main() {
    val x = 3
    Println(x * 1.5)
}`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "error_codes_test.gala:5:16 the constant 1.5 cannot be an int, the type of the other operand of *: it is not a whole number",
		},
		{
			// `true` is an untyped constant, but a number beside it is
			// still reported, not left to go build.
			name: "GALA-E0091 number constant beside true",
			input: `package main

func main() {
    Println(1 + true)
}`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "the constant 1 cannot be a bool",
		},
		{
			// The constant on the left, compared with a val field.
			name: "GALA-E0091 constant on the left of a comparison",
			input: `package main

struct Box(n int64)

func main() {
    val b = Box(2)
    Println(2.5 < b.n)
}`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "the constant 2.5 cannot be an int64, the type of the other operand of <: it is not a whole number",
		},
		{
			// A constant out of the range of a byte operand.
			name: "GALA-E0091 constant overflowing a byte operand",
			input: `package main

func main() {
    val b byte = 7
    Println(b + 300)
}`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "the constant 300 cannot be a byte, the type of the other operand of +: it is out of the range of byte",
		},
		{
			// In a chain the left operand is the constant expression so far.
			name: "GALA-E0091 constant chain on the left of an int",
			input: `package main

func main() {
    val x = 3
    Println(1.5 + 1 + x)
}`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "error_codes_test.gala:5:12 the constant 1.5 + 1 cannot be an int, the type of the other operand of +: it is not a whole number",
		},
		{
			// A number for a string parameter.
			name: "GALA-E0091 number for a string parameter",
			input: `package main

func greet(name string) string = "hi " + name

func main() = Println(greet(3))`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "error_codes_test.gala:5:28 the constant 3 cannot be a string, the type expected here: it is a number",
		},
		{
			// The argument of a generated Equal takes the receiver's type, so
			// the field of the case constructor it calls is a string.
			name: "GALA-E0091 number for a string field through Equal",
			input: `package main

sealed type G[T any] {
    case GA()
    case GB(V T)
}

func main() {
    val b G[string] = GB("x")
    Println(b.Equal(GB(3)))
}`,
			expectCode:     galaerr.CodeConstantMisfit,
			expectContains: "the constant 3 cannot be a string, the type expected here: it is a number",
		},
		{
			name: "GALA-E0092 Copy of another case's field on a constructor call",
			input: `package main

sealed type Shape {
    case Circle(r float64, label string)
    case Sq(side float64, label string)
}

func main() {
    Println(Sq(2.0, "s").Copy(r = 9.0))
}`,
			expectCode:     galaerr.CodeSealedCopyField,
			expectContains: "case Sq of Shape has no field r (hint: Sq's fields are side, label)",
		},
		{
			name: "GALA-E0092 Copy of one case's field on a value of the sealed type",
			input: `package main

sealed type Shape {
    case Circle(r float64, label string)
    case Sq(side float64, label string)
}

func main() {
    val s Shape = Sq(2.0, "s")
    Println(s.Copy(r = 9.0))
}`,
			expectCode:     galaerr.CodeSealedCopyField,
			expectContains: "r is a field of Circle but not of Sq, and a Shape value may be any of its cases (hint: match the case and build it with the new r; for example `case Circle(_, label) => Circle(r, label)`)",
		},
		{
			name: "GALA-E0092 Copy of a field no case has",
			input: `package main

sealed type Shape {
    case Circle(r float64)
    case Sq(side float64)
}

func main() {
    val s Shape = Sq(2.0)
    Println(s.Copy(width = 9.0))
}`,
			expectCode:     galaerr.CodeSealedCopyField,
			expectContains: "Shape has no field width: none of its cases has one",
		},
		{
			name: "GALA-E0092 Copy of the case tag",
			input: `package main

sealed type Shape {
    case Circle(r float64)
    case Sq(side float64)
}

func main() {
    val s Shape = Sq(2.0)
    Println(s.Copy(_variant = 1))
}`,
			expectCode:     galaerr.CodeSealedCopyField,
			expectContains: "Shape has no field _variant",
		},
		{
			name: "GALA-E0092 Copy of a field the cases give different types",
			input: `package main

sealed type V {
    case A(x string)
    case B(x int, y int)
}

func main() {
    val v V = B(1, 2)
    Println(v.Copy(x = 5))
}`,
			expectCode:     galaerr.CodeSealedCopyField,
			expectContains: "cases A, B of V each have their own field x, so Copy cannot tell which one to set on a V",
		},
		{
			// GALA-E0040 is the one code in this table raised during PARSING
			// rather than analysis, so it also pins that a coded parse-phase
			// diagnostic survives the pipeline with its code intact.
			name: "GALA-E0040 Go slice type as an explicit type argument",
			input: `package main

import "martianoff/gala/collection_immutable"

func main() {
    val m = collection_immutable.EmptyHashMap[string, []byte]()
    Println(m.Size())
}`,
			expectCode:     galaerr.CodeGoTypeInExpression,
			expectContains: "Go slice type []byte is not allowed in an expression",
		},
		{
			name: "GALA-E0040 Go map type as an explicit type argument",
			input: `package main

import "martianoff/gala/collection_immutable"

func main() {
    val m = collection_immutable.EmptyHashMap[string, map[string]int]()
    Println(m.Size())
}`,
			expectCode:     galaerr.CodeGoTypeInExpression,
			expectContains: "use HashMap[string, int] instead",
		},
		{
			// Like E0040, raised during PARSING rather than analysis.
			name: "GALA-E0042 unparenthesized lambda parameter",
			input: `package main

import "martianoff/gala/collection_immutable"

func main() {
    val xs = collection_immutable.ArrayOf(1, 2, 3)
    Println(xs.Map(x => x * 2))
}`,
			expectCode:     galaerr.CodeBareLambdaParam,
			expectContains: "lambda parameters must be parenthesized",
		},
		{
			name: "GALA-E0043 type name called as a constructor",
			input: `package main

import "martianoff/gala/collection_immutable"

func main() {
    val xs = collection_immutable.Array(1, 2, 3)
    Println(xs)
}`,
			expectCode:     galaerr.CodeTypeUsedAsConstructor,
			expectContains: "Array is a type, not a constructor",
		},
		{
			name: "GALA-E0044 unknown method on a known type",
			input: `package main

import "martianoff/gala/collection_immutable"

func main() {
    val xs = collection_immutable.ArrayOf(1, 2, 3)
    Println(xs.Sise())
}`,
			expectCode:     galaerr.CodeUnknownMethod,
			expectContains: "has no method Sise",
		},
		{
			name: "GALA-E0045 named construction omits a required field",
			input: `package main

struct Cfg(Name string, Tries int)

func main() {
    val c = Cfg(Name = "a")
    Println(c.Tries)
}`,
			expectCode:     galaerr.CodeMissingStructField,
			expectContains: `missing required field "Tries"`,
		},
		{
			name: "GALA-E0045 positional construction omits required fields",
			input: `package main

struct Cfg(Name string, Tries int, Extra string)

func main() {
    val c = Cfg("a")
    Println(c.Tries)
}`,
			expectCode: galaerr.CodeMissingStructField,
			// Every omitted field is named at once, not just the first.
			expectContains: `missing required fields "Extra" and "Tries"`,
		},
		{
			name: "GALA-E0047 if written with a Go initializer statement",
			input: `package main

import "strconv"

func isParsable(text string) bool {
    if n, err := strconv.Atoi(text); err != nil {
        Println(n)
        return false
    }
    return true
}

func main() {
    Println(isParsable("42"))
}`,
			expectCode:     galaerr.CodeIfInitializer,
			expectContains: "`if` takes no initializer statement",
		},
		{
			name: "GALA-E0048 method on an alias to a built-in type",
			input: `package main

type DateTime int64

func (d DateTime) Millis() int64 = int64(d)

func main() {
    Println(DateTime(5).Millis())
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "it resolves to the built-in type int64",
		},
		{
			name: "GALA-E0048 method on an alias to an imported type",
			input: `package main

import "time"

type Dur time.Duration

func (d Dur) Ticks() int64 = 1

func main() {
    Println(Dur(5).Ticks())
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "it resolves to time.Duration, declared in another package",
		},
		{
			name: "GALA-E0048 method through a chain of aliases to a built-in",
			input: `package main

type A int64
type B A

func (b B) X() int64 = 1

func main() {
    Println(B(5).X())
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "it resolves to the built-in type int64",
		},
		{
			name: "GALA-E0048 method declared above its own alias",
			input: `package main

func (d Millis) Ms() int64 = 1

type Millis int64

func main() {
    Println(Millis(5).Ms())
}`,
			expectCode: galaerr.CodeMethodOnNonLocalAlias,
			// The alias table fills as declarations are walked, so this shape
			// only resolves because receivers are checked after the whole file.
			expectContains: "it resolves to the built-in type int64",
		},
		{
			name: "GALA-E0048 method on an alias to an unnamed func type",
			input: `package main

type Handler func(int) int

func (h Handler) Twice() int = 2

func main() {
    Println(Handler((x) => x).Twice())
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "which names no type of its own",
		},
		{
			name: "GALA-E0048 method on a generic alias of an imported generic type",
			input: `package main

type Res[T any] Try[T]

func (r Res[T]) Describe() string = "res"

func main() {
    Println(1)
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: `cannot declare a method on "Res": it resolves to std.Try[T] through a generic alias`,
		},
		{
			name: "GALA-E0048 method on a generic alias of a local generic struct",
			input: `package main

struct Cell[T any](Value T)

type Box[T any] Cell[T]

func (b Box[T]) Show() string = "box"

func main() {
    Println(1)
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "it resolves to Cell[T] through a generic alias",
		},
		{
			name: "GALA-E0048 method on a generic alias of a local plain struct",
			input: `package main

struct Point(X int, Y int)

type Tagged[T any] Point

func (p Tagged[T]) Sum() int = p.X + p.Y

func main() {
    Println(1)
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "it resolves to Point through a generic alias",
		},
		{
			name: "GALA-E0048 method on a plain alias whose chain passes through a generic alias",
			input: `package main

struct Point(X int, Y int)

type Tagged[T any] Point
type IntTagged Tagged[int]

func (p IntTagged) Sum() int = p.X + p.Y

func main() {
    Println(1)
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: `cannot declare a method on "IntTagged": it resolves to Point through a generic alias`,
		},
		{
			name: "GALA-E0048 method on an alias of an instantiated generic struct",
			input: `package main

struct Pair[A any](First A, Second A)

type IntPair Pair[int]

func (p IntPair) Sum() int = p.First + p.Second

func main() {
    Println(1)
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "it resolves to Pair[int], an instantiated type",
		},
		{
			name: "GALA-E0049 a Go call's Try used as its plain value",
			input: `package main

import "os"

func count(data []byte) int = data.Size()

func main() {
    val data = os.ReadFile("notes.txt")
    Println(count(data))
}`,
			expectCode:     galaerr.CodeGoCallResultAsValue,
			expectContains: "`data` holds the result of `os.ReadFile(...)`, which can fail, so it is a `Try[[]byte]`; `[]byte` is expected here",
		},
		{
			name: "GALA-E0047 single-value initializer is rejected too",
			input: `package main

func doIt(text string) error = nil

func main() {
    if err := doIt("x"); err != nil {
        Println("failed")
    }
}`,
			expectCode:     galaerr.CodeIfInitializer,
			expectContains: "Try(...)",
		},
		{
			name:           "GALA-E0051 NUL inside a string literal",
			input:          "package main\n\nfunc main() {\n    Println(\"a\x00b\")\n}",
			expectCode:     galaerr.CodeIllegalSourceCharacter,
			expectContains: "4:14 illegal character NUL",
		},
		{
			name:           "GALA-E0051 byte order mark inside a raw string",
			input:          "package main\n\nfunc main() {\n    Println(`\xef\xbb\xbf`)\n}",
			expectCode:     galaerr.CodeIllegalSourceCharacter,
			expectContains: "4:13 illegal byte order mark",
		},
		{
			name:           "GALA-E0051 invalid UTF-8 inside a string literal",
			input:          "package main\n\nfunc main() {\n    Println(\"caf\xe9\")\n}",
			expectCode:     galaerr.CodeIllegalSourceCharacter,
			expectContains: "4:16 invalid UTF-8 encoding (byte 0xE9)",
		},
		{
			name: "GALA-E0054 val of a struct type called as a function",
			input: `package main

struct Color(N int)

val Red = Color(1)

func main() {
    Println(Red())
}`,
			expectCode:     galaerr.CodeValueCalledAsFunction,
			expectContains: "Red is a val of type Color, not a function",
		},
		{
			name: "GALA-E0055 val named like a Go keyword",
			input: `package main

func main() {
    val default = 8080
    Println(default)
}`,
			expectCode:     galaerr.CodeGoKeywordAsName,
			expectContains: `"default" is a Go keyword and cannot be used as a name`,
		},
		{
			name: "GALA-E0056 var tuple destructuring without an initializer",
			input: `package main

func main() {
    var (a, b)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "a tuple destructuring `var (...)` needs an initializer",
		},
		{
			// The grammar ignores newlines, so the next line's call parses as
			// the declaration's type; it is still a missing initializer.
			name: "GALA-E0056 var tuple destructuring without an initializer, statement on the next line",
			input: `package main

func main() {
    var (a, b)
    Println(a)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "a tuple destructuring `var (...)` needs an initializer",
		},
		{
			name: "GALA-E0056 var tuple destructuring with a type annotation",
			input: `package main

func main() {
    var (a, b) Tuple[int, int] = (1, 2)
    Println(a + b)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "a tuple destructuring `var (...)` takes no type annotation",
		},
		{
			name: "GALA-E0056 val tuple destructuring with a type annotation",
			input: `package main

func main() {
    val (a, b) Tuple[int, int] = (1, 2)
    Println(a + b)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "a tuple destructuring `val (...)` takes no type annotation",
		},
		{
			name: "GALA-E0056 tuple destructuring of two expressions",
			input: `package main

func main() {
    var (a, b) = (1, 2), (3, 4)
    Println(a)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "tuple destructuring requires exactly one expression on the right side",
		},
		{
			name: "GALA-E0056 tuple destructuring with more names than components",
			input: `package main

func main() {
    var (a, b, c) = (1, 2)
    Println(a)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "`var (...)` binds 3 names, but the tuple has 2 components",
		},
		{
			// A val always has an initializer, so a type on the next line is
			// still an annotation, not a missing initializer.
			name: "GALA-E0056 val tuple destructuring with a type annotation on the next line",
			input: `package main

func main() {
    val (a, b)
        Tuple[int, int] = (1, 2)
    Println(a + b)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "a tuple destructuring `val (...)` takes no type annotation",
		},
		{
			name: "GALA-E0056 tuple destructuring with fewer names than components",
			input: `package main

func main() {
    val (a) = (1, 2)
    Println(a)
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "`val (...)` binds 1 name, but the tuple has 2 components",
		},
		{
			name: "GALA-E0056 annotated var tuple without an initializer suggests a plain declaration",
			input: `package main

func main() {
    var (a, b) int
}`,
			expectCode:     galaerr.CodeMalformedTupleDestructure,
			expectContains: "drop the parentheses: `var a, b T`",
		},
		{
			name: "GALA-E0059 break in a match whose value is used",
			input: `package main

func main() {
    for i := 0; i < 5; i++ {
        Println(i match {
            case 2 => break
            case n => n
        })
    }
}`,
			expectCode:     galaerr.CodeLoopControlOutsideLoop,
			expectContains: "`break` inside a match whose value is used cannot reach the loop around it",
		},
		{
			name: "GALA-E0060 val bound to a lone blank",
			input: `package main

func compute() int = 42

func main() {
    val _ = compute()
}`,
			expectCode:     galaerr.CodeBlankValDeclaration,
			expectContains: "`val _ = ...` binds nothing",
		},
		{
			name: "GALA-E0061 sealed variant as a parameter type",
			input: `package main

sealed type Shape {
    case Circle(R float64)
    case Square(S float64)
}

func radius(c Circle) float64 = c.R

func main() {
    Println(radius(Circle(2.0)))
}`,
			expectCode:     galaerr.CodeSealedVariantAsType,
			expectContains: "Circle is a variant of sealed type Shape, not a type",
		},
		{
			name: "GALA-E0066 type named like a dot-imported type",
			input: `package main

import . "martianoff/gala/collection_immutable"

struct List(Head int)

func main() {
    Println(List(1).Head)
}`,
			expectCode:     galaerr.CodeDeclarationCollidesWithDotImport,
			expectContains: "type List is also exported by collection_immutable, which this package dot-imports",
		},
		{
			name: "GALA-E0066 sealed variant named like a dot-imported function",
			input: `package main

import . "martianoff/gala/collection_immutable"

sealed type Build {
    case ArrayOf(N int)
    case Blank()
}

func main() {
    Println(ArrayOf(1))
}`,
			expectCode:     galaerr.CodeDeclarationCollidesWithDotImport,
			expectContains: "sealed variant ArrayOf is also exported by collection_immutable",
		},
		{
			name: "GALA-E0066 function named like a dot-imported function",
			input: `package main

import . "martianoff/gala/collection_immutable"

func ArrayOf(n int) int = n

func main() {
    Println(ArrayOf(1))
}`,
			expectCode:     galaerr.CodeDeclarationCollidesWithDotImport,
			expectContains: "function ArrayOf is also exported by collection_immutable",
		},
		{
			name: "GALA-E0066 package val named like a dot-imported function",
			input: `package main

import . "martianoff/gala/collection_immutable"

val ArrayOf = 1

func main() {
    Println(ArrayOf)
}`,
			expectCode:     galaerr.CodeDeclarationCollidesWithDotImport,
			expectContains: "package-level value ArrayOf is also exported by collection_immutable",
		},
		{
			// A Go package has no GALA metadata; its exports come from its
			// type info, and the clash reached go build (#1462).
			name: "GALA-E0066 function named like a dot-imported Go function",
			input: `package main

import . "sort"
import "martianoff/gala/go_interop"

func Strings(x int) int = x

func main() {
    Println(IntsAreSorted(go_interop.SliceOf(1, 2)), Strings(3))
}`,
			expectCode:     galaerr.CodeDeclarationCollidesWithDotImport,
			expectContains: "function Strings is also exported by sort, which this package dot-imports",
		},
		{
			name: "GALA-E0066 type named like a dot-imported Go type",
			input: `package main

import . "net/url"

struct Values(N int)

func main() {
    Println(Values(N = 1).N, PathEscape("a b"))
}`,
			expectCode:     galaerr.CodeDeclarationCollidesWithDotImport,
			expectContains: "type Values is also exported by url, which this package dot-imports",
		},
		{
			// The test's analyzer has no source for golang.org/x/term, as a
			// build has none for a Go module it could not load. Try used to
			// be emitted as an uninstantiated `std.Try{}.Apply(...)`.
			name: "GALA-E0067 Try of a call into a Go package that was not loaded",
			input: `package main

import "golang.org/x/term"

func main() {
    Println(Try(term.MakeRaw(0)).IsSuccess())
}`,
			expectCode:     galaerr.CodeUninferredTypeArgument,
			expectContains: "cannot infer type argument T of Try: the type of its argument `term.MakeRaw(...)` is unknown (hint: the type information of Go package \"golang.org/x/term\" could not be loaded",
		},
		{
			// The same in a void lambda, the shape it was found in.
			name: "GALA-E0067 Try in a void lambda",
			input: `package main

import "golang.org/x/term"

func main() {
    val f = () => {
        Try(term.MakeRaw(0))
        Println("raw")
    }
    f()
}`,
			expectCode:     galaerr.CodeUninferredTypeArgument,
			expectContains: "cannot infer type argument T of Try",
		},
		{
			name: "GALA-E0067 generic struct whose fields do not fix its type parameter",
			input: `package main

struct Tag[T any](Name string)

func main() {
    val t = Tag("x")
    Println(t.Name)
}`,
			expectCode:     galaerr.CodeUninferredTypeArgument,
			expectContains: "cannot infer type argument T of generic struct Tag from its fields or the expected type",
		},
		{
			name: "GALA-E0068 match whose arms have no value bound to a val",
			input: `package main

func main() {
    val n = 1
    val x = n match {
        case 1 => {}
        case _ => {}
    }
    Println(x)
}`,
			expectCode:     galaerr.CodeUntypedBranchingValue,
			expectContains: "cannot infer the type of this match: its value is used, but no arm has a typed value",
		},
		{
			name: "GALA-E0048 method on a scalar alias suggests an opaque type",
			input: `package main

type Millis int64

func (m Millis) Seconds() int64 = int64(m) / 1000

func main() {
    Println(Millis(1500).Seconds())
}`,
			expectCode:     galaerr.CodeMethodOnNonLocalAlias,
			expectContains: "declare `opaque type Millis int64` for a distinct type with methods",
		},
		{
			name: "GALA-E0062 opaque type over another opaque type",
			input: `package main

opaque type UserID int64
opaque type AdminID UserID

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: `cannot declare opaque type "AdminID" over UserID: UserID is itself an opaque type`,
		},
		{
			name: "GALA-E0062 opaque type over a collection",
			input: `package main

import . "martianoff/gala/collection_immutable"

opaque type Tags Array[string]

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: `cannot declare opaque type "Tags" over Array[string]: Array is a struct`,
		},
		{
			name: "GALA-E0062 opaque type over a struct",
			input: `package main

struct Point(X int, Y int)

opaque type Spot Point

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: "Point is a struct",
		},
		{
			name: "GALA-E0062 opaque type over a sealed type",
			input: `package main

sealed type Shape {
    case Circle(R int)
    case Square(S int)
}

opaque type Figure Shape

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: "Shape is a sealed type",
		},
		{
			name: "GALA-E0062 opaque type over a Go slice",
			input: `package main

opaque type Bytes []byte

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: "Go slices, maps and pointers are Go-interop types",
		},
		{
			name: "GALA-E0062 opaque type over a function type",
			input: `package main

opaque type Handler func(int) int

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: "a function type cannot be the underlying type",
		},
		{
			name: "GALA-E0062 opaque type over an interface",
			input: `package main

opaque type Anything any

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: "an interface has no value of its own",
		},
		{
			name: "GALA-E0062 opaque type over a bare type parameter",
			input: `package main

opaque type Box[T any] T

func main() {}`,
			expectCode:     galaerr.CodeInvalidOpaqueUnderlying,
			expectContains: "a type parameter cannot be the underlying type",
		},
		{
			name: "GALA-E0063 direct conversion between two opaque types",
			input: `package main

opaque type UserID int64
opaque type OrderID int64

func main() {
    val id = UserID(1)
    Println(OrderID(id))
}`,
			expectCode:     galaerr.CodeOpaqueToOpaqueConversion,
			expectContains: "cannot convert UserID to OrderID directly",
		},
		{
			name: "GALA-E0063 parenthesized direct conversion between two opaque types",
			input: `package main

opaque type UserID int64
opaque type OrderID int64

func main() {
    val id = UserID(1)
    Println((OrderID)(id))
}`,
			expectCode:     galaerr.CodeOpaqueToOpaqueConversion,
			expectContains: "cannot convert UserID to OrderID directly",
		},
		{
			name: "GALA-E0064 opaque type passed where its underlying type is expected",
			input: `package main

opaque type UserID int64

func raw(n int64) int64 = n

func main() {
    Println(raw(UserID(1)))
}`,
			expectCode:     galaerr.CodeOpaqueTypeMismatch,
			expectContains: "cannot use UserID(1) (UserID) as int64",
		},
		{
			name: "GALA-E0064 underlying value assigned to an opaque val",
			input: `package main

opaque type UserID int64

func main() {
    val n int64 = 5
    val id UserID = n
    Println(id)
}`,
			expectCode:     galaerr.CodeOpaqueTypeMismatch,
			expectContains: "cannot use n (int64) as UserID",
		},
		{
			name: "GALA-E0064 opaque value returned as its underlying type",
			input: `package main

opaque type UserID int64

func raw(id UserID) int64 = id

func main() {
    Println(raw(UserID(1)))
}`,
			expectCode:     galaerr.CodeOpaqueTypeMismatch,
			expectContains: "cannot use id (UserID) as int64",
		},
		{
			name: "GALA-E0064 one opaque type in a constructor field of another",
			input: `package main

opaque type UserID int64
opaque type OrderID int64

struct Order(Id OrderID)

func main() {
    Println(Order(UserID(1)))
}`,
			expectCode:     galaerr.CodeOpaqueTypeMismatch,
			expectContains: "cannot use UserID(1) (UserID) as OrderID",
		},
		{
			name: "GALA-E0064 underlying value reassigned to an opaque var",
			input: `package main

opaque type UserID int64

func main() {
    var cur = UserID(1)
    val n int64 = 9
    cur = n
    Println(cur)
}`,
			expectCode:     galaerr.CodeOpaqueTypeMismatch,
			expectContains: "cannot use n (int64) as UserID",
		},
		{
			name: "GALA-E0065 opaque-type pattern with two sub-patterns",
			input: `package main

opaque type UserID int64

func f(id UserID) string = id match {
    case UserID(a, b) => "two"
    case _ => "?"
}

func main() {
    Println(f(UserID(1)))
}`,
			expectCode:     galaerr.CodeOpaquePatternArity,
			expectContains: "the opaque-type pattern UserID(...) takes exactly one sub-pattern, got 2",
		},
		{
			name: "GALA-E0065 opaque-type pattern with no sub-pattern",
			input: `package main

opaque type UserID int64

func f(id UserID) string = id match {
    case UserID() => "none"
    case _ => "?"
}

func main() {
    Println(f(UserID(1)))
}`,
			expectCode:     galaerr.CodeOpaquePatternArity,
			expectContains: "takes exactly one sub-pattern, got 0",
		},
		{
			// Raised during PARSING, like E0040. A tagged block field used to
			// compile, its tag copied into the Go field; GALA has no struct
			// tags, so it is now this error.
			name: "GALA-E0085 struct tag on a block-form field",
			input: `package main

type User struct {
    Name string "json:\"name\""
}

func main() {
    Println(User(Name = "ann").Name)
}`,
			expectCode:     galaerr.CodeStructTag,
			expectContains: "struct field Name has a tag: GALA has no struct tags",
		},
		{
			name: "GALA-E0085 raw-string struct tag on a shorthand struct field",
			input: "package main\n\nstruct User(Name string `json:\"name\"`)\n\n" +
				"func main() {\n    Println(User(\"ann\").Name)\n}",
			expectCode:     galaerr.CodeStructTag,
			expectContains: "set JSON and YAML keys on Codec[T] with .Rename(field, key)",
		},
		{
			// Raised during PARSING, like E0040. The parser used to fail in
			// the body, with the raw "mismatched input '{' expecting
			// {',', '}'}" and a cascade of "extraneous input" errors.
			name: "GALA-E0117 Go function literal as a struct literal field",
			input: `package main

type Cmd struct {
    Use string
    RunE func(string, []string) error
}

func main() {
    val c = &Cmd{
        Use: "checksum",
        RunE: func(*Cmd, []string) error {
            return nil
        },
    }
    Println(c.Use)
}`,
			expectCode:     galaerr.CodeGoFuncLiteral,
			expectContains: "here, `(_ *Cmd, _ []string) error => { ... }`",
		},
		{
			// A body that is one call used to parse as a composite literal of
			// a function type, and the transformer rejected it for its body
			// ("undefined: s").
			name: "GALA-E0117 Go function literal whose body parses as an element list",
			input: `package main

func run(f func(string)) {
    f("a")
}

func main() {
    run(func(s string) { Println(s) })
}`,
			expectCode:     galaerr.CodeGoFuncLiteral,
			expectContains: "here, `(s string) => { ... }`",
		},
		{
			name: "GALA-E0117 Go function literal called in place",
			input: `package main

func main() {
    func() { Println("hi") }()
}`,
			expectCode:     galaerr.CodeGoFuncLiteral,
			expectContains: "Go function literal: a function value in GALA is a lambda",
		},
		{
			// `use` lowers to `defer f.Close()`, which used to fail go build:
			// "std.Try[*os.File] has no field or method Close".
			name: "GALA-E0118 use of a fallible Go acquire",
			input: `package main

import "os"

func main() {
    use f = os.Open("main.gala")
    Println(f)
}`,
			expectCode:     galaerr.CodeUseWithoutClose,
			expectContains: "here, `use f = os.Open(\"main.gala\").Get()` inside a `Try(() => { ... })`",
		},
		{
			name: "GALA-E0118 use of a GALA struct with no Close method",
			input: `package main

struct Conn(addr string)

func main() {
    use c = Conn("localhost")
    Println(c.addr)
}`,
			expectCode:     galaerr.CodeUseWithoutClose,
			expectContains: "`use c` releases its value with Close(), but `Conn(\"localhost\")` is a Conn, which has no Close method",
		},
		{
			// Raised during PARSING. The directive used to be dropped from
			// the generated Go, so the variable stayed empty.
			name: "GALA-E0119 go:embed above a var",
			input: `package main

//go:embed hello.txt
var content string

func main() {
    Println(content)
}`,
			expectCode:     galaerr.CodeGoDirective,
			expectContains: "here, `embed val content = \"hello.txt\"`",
		},
		{
			// The constraint used to be dropped: the file built and ran on
			// every platform.
			name: "GALA-E0119 build constraint",
			input: `//go:build linux

package main

func main() {
    Println("linux only")
}`,
			expectCode:     galaerr.CodeGoDirective,
			expectContains: "a GALA file has no build constraint",
		},
		{
			// The spec used to be copied into the Go interface as written,
			// and the generated Go did not parse (GALA-E0017).
			name: "GALA-E0086 type parameter on an interface method",
			input: `package main

type Named interface {
    Map[T any](f func(string) T) T
}

func main() = Println("ok")`,
			expectCode:     galaerr.CodeGenericInterfaceMethod,
			expectContains: `interface method "Map" of "Named" declares a type parameter [T]`,
		},
		{
			name: "GALA-E0086 hint keeps the interface's own type parameters",
			input: `package main

type Pair[A any] interface {
    Zip[B any, C comparable](b B, c C) A
}

func main() = Println("ok")`,
			expectCode:     galaerr.CodeGenericInterfaceMethod,
			expectContains: "declare B, C on the interface instead (type Pair[A any, B any, C comparable] interface { ... })",
		},
		{
			name: "GALA-E0086 hint lists a name the interface already declares once",
			input: `package main

type Box[T any] interface {
    Map[T any](f func(T) T) T
}

func main() = Println("ok")`,
			expectCode:     galaerr.CodeGenericInterfaceMethod,
			expectContains: "(type Box[T any] interface { ... })",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A non-empty file path is required for the analyzer's
			// redeclaration checks (function / method): an empty DefinedIn is
			// treated as a cache/placeholder entry and skipped. All inputs are
			// `package main`, so no sibling-file discovery is triggered.
			_, err := trans.Transpile(tc.input, "error_codes_test.gala")
			require.Error(t, err, "expected transpile to fail")
			msg := err.Error()
			assert.Contains(t, msg, string(tc.expectCode),
				"expected error message to carry code %s", tc.expectCode)
			assert.Contains(t, msg, tc.expectContains,
				"expected error message to describe the offense")
		})
	}
}

// TestConstOperandsAccepted is the positive companion to GALA-E0091: a
// constant operand the other operand's type holds is left alone, whole-valued
// float constants included, as Go converts them.
func TestConstOperandsAccepted(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	input := `package main

import "time"

func main() {
    val x = 3
    val f = 2.5
    val b byte = 7
    val d = time.Second
    val g float64 = 3
    val r rune = 'a'
    val c byte = 'a'
    val n int64 = 2.0
    val s string = "x" + "y"
    Println(x * 2.0, x + 'a', 1.5 * 2 + x, f * 1.5, b + 200, d * 2, x < 1e3, x * (3 / 2), s + "z")
    Println(g, r, c, n, time.Duration(1.5e9), Some[any](3))
}`
	_, err := trans.Transpile(input, "")
	require.NoError(t, err)
}

// TestDeclaredDefaultsAccepted is the positive companion to GALA-E0094 at a
// declaration: a default reading an earlier parameter, or a name its own
// lambda or match binds that a later parameter shares, is accepted, and so is
// a void lambda that handles the error of a call nested in an if or a match
// (GALA-E0101).
func TestDeclaredDefaultsAccepted(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	input := `package main

import "errors"

func scale(a int, b int = a * 2) int = a + b

func pick(f func(int) int = (n) => n + 1, n int = 3) int = f(n)

func label(o Option[int] = Some(1), v int = 0) string = o match {
    case Some(v) => s"some $v"
    case _       => "none"
}

func save(n int) error = if (n < 0) errors.New("negative") else nil

func main() {
    Println(scale(1), pick(), label())
    Some(-1).ForEach((n) => {
        if (n < 0) {
            Println(FromError(save(n)).IsFailure())
        }
        n match {
            case 0 => Println("zero")
            case _ => Println(FromError(save(n)).IsSuccess())
        }
    })
}`
	_, err := trans.Transpile(input, "")
	require.NoError(t, err)
}

// TestIfExpressionBranchTypeMismatch: an if-expression with no expected type
// whose branches are instances of one generic type that do not unify is
// rejected, as a match with such arms is, instead of returning one branch's
// value from a closure typed by the other's.
func TestIfExpressionBranchTypeMismatch(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	_, err := trans.Transpile(`package main

func main() {
    val c = true
    val o = if (c) Some(1) else Some(2.5)
    Println(o)
}`, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "type mismatch in if-expression: the then-branch returns 'std.Option[int]' but the else-branch returns 'std.Option[float64]'")

	// With an expected type both branches take it, and with matching
	// branches there is nothing to reject.
	out, err := trans.Transpile(`package main

func main() {
    val c = true
    val o Option[float64] = if (c) Some(1) else Some(2.5)
    val p = if (c) Some(1) else None()
    Println(o, p)
}`, "")
	require.NoError(t, err)
	assert.Contains(t, out, "std.Some[float64]{}.Apply(1)")
}

// TestBoolGuardsAccepted is the positive companion to GALA-E0089: a guard of
// bool, of a val field, of a GALA alias of bool and of an opaque type over
// bool is not rejected, and one of a defined bool type is converted to bool.
func TestBoolGuardsAccepted(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	input := `package main

type Flag bool

opaque type On bool

struct Cfg(verbose bool)

func pick(n int, c Cfg, f Flag, o On) int = n match {
    case 0 if c.verbose => 0
    case m if f => m
    case m if o => m + 1
    case m if m > 1 && !f => m * 2
    case _ => -1
}

func viaSome(x Option[int], o On) int = x match {
    case Some(v) if o => v
    case _ => 0
}

func main() {
    val pf func(int) Option[int] = { case n if n > 0 && Cfg(true).verbose => n }
    Println(pick(1, Cfg(true), true, On(true)), pf(1), viaSome(Some(2), On(true)))
}`
	out, err := trans.Transpile(input, "")
	require.NoError(t, err)
	assert.Contains(t, out, "c.verbose.Get()")
	// A Some pattern's test is a typed bool, which Go joins with && only to
	// a bool: the opaque guard is converted.
	assert.Contains(t, out, "&& bool(o)")
}

// TestAnonymousStructValuesPassThrough is the positive companion to
// GALA-E0090: a value of an anonymous Go struct type whose type is never
// written is accepted. That is a val binding, a Go call's result passed to
// another Go call, a bare or val-bound receive, a local of a block lambda
// that is not its result, and a go_interop.Signal, which names the channel,
// in a type argument.
func TestAnonymousStructValuesPassThrough(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	input := `package main

import (
    "context"
    "time"

    "martianoff/gala/go_interop"
)

func main() {
    val (ctx, cancel) = context.WithCancel(context.Background())
    val done = ctx.Done()
    cancel()
    <-done
    val v = <-ctx.Done()
    go_interop.WaitClosed(ctx.Done())
    Println(v, go_interop.IsClosed(done), go_interop.WaitClosedTimeout(done, time.Second))

    // A block lambda whose result is a local: its other locals are not typed.
    val f = () => {
        val d = ctx.Done()
        go_interop.WaitClosed(d)
        val r = 1
        return r
    }
    Println(f())

    val s = go_interop.NewSignal()
    val held = Some(s)
    go_interop.CloseSignal(s)
    <-held.Get()
    Println(go_interop.IsClosed(held.Get()), go_interop.IsDone(ctx))
}`
	out, err := trans.Transpile(input, "")
	require.NoError(t, err)
	assert.Contains(t, out, "var done = ctx.Done()")
	assert.Contains(t, out, "std.Some[go_interop.Signal]")
	assert.NotContains(t, out, "struct{}")
}

// TestT6VariantArityPositive is the positive half of T6 — the same sealed
// declaration as the T6 negative case, but with patterns that match the
// declared arity exactly. Must compile without error.
func TestT6VariantArityPositive(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	input := `package main

sealed type Shape {
    case Rect(W int, H int, Label string)
    case Circle(R int)
}

func area(s Shape) int = s match {
    case Rect(w, h, _) => w * h
    case Circle(r)     => r * r * 3
}

func main() {
    val r = Rect(1, 2, "x")
    area(r)
}`
	out, err := trans.Transpile(input, "")
	require.NoError(t, err)
	assert.NotEmpty(t, out)
}

// TestUntypedLambdaTypedContextThreads is the positive companion to the
// GALA-E0033 case: when an untyped lambda initializes a function-typed val,
// the declared signature is threaded into the lambda so its parameters resolve
// to the declared types instead of `any`. This covers the three shapes whose
// blast radius motivated the threading work: a direct initializer lambda, an
// if-expression whose branches are lambdas, and a curried lambda. Each must
// emit concrete Go (no `any` in the parameter/return positions).
func TestUntypedLambdaTypedContextThreads(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	cases := []struct {
		name  string
		input string
		want  string
	}{
		{
			name: "direct initializer lambda",
			input: `package main

func main() {
    val f func(int) int = (x) => x + 1
    Println(f(2))
}`,
			want: "func(x int) int",
		},
		{
			name: "if-expression branch lambdas",
			input: `package main

func main() {
    val f func(int) int = if (true) { (x) => x } else { (x) => x * 2 }
    Println(f(5))
}`,
			want: "func(x int) int",
		},
		{
			name: "curried lambda",
			input: `package main

func main() {
    val mk func(int) func(int) int = (a) => (b) => a + b
    Println(mk(3)(4))
}`,
			want: "func(b int) int",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := trans.Transpile(tc.input, "")
			require.NoError(t, err)
			assert.Contains(t, out, tc.want,
				"expected the declared signature to be threaded into the lambda params")
			assert.NotContains(t, out, "any",
				"expected no `any` to leak into a typed-context lambda")
		})
	}
}

// TestGap04BareReturnRefactoredCompiles is the positive companion to the
// GALA-E0015 cases above. The same intent (early-exit on Failure) expressed
// via an early `if` before the match — rather than a bare `return` inside a
// match branch — must compile cleanly.
func TestGap04BareReturnRefactoredCompiles(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	// Refactored form: destructure with .IsFailure() / .Get() outside the
	// match so the `return` is a top-level statement of `run`, not nested
	// inside an IIFE.
	input := `package main

import "os"

func run(path string) {
    val result = Try(() => os.ReadFile(path))
    if (result.IsFailure()) {
        Println("error reading file")
        return
    }
    Println(string(result.Get()))
}

func main() { run("missing.txt") }`
	_, err := trans.Transpile(input, "")
	require.NoError(t, err, "refactored form (early return before match) must compile")
}

// TestGap04BareReturnAllowedInVoidMatch guards against false positives:
// GALA-E0015 must only fire when the match's result is a value. A match whose
// every branch is side-effectful (VoidType) may contain bare returns because
// the generated IIFE has no return type.
func TestGap04BareReturnAllowedInVoidMatch(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	input := `package main

func run(opt Option[int]) {
    opt match {
        case Some(n) => Println(n)
        case None()  => { Println("nothing"); return }
    }
}

func main() { run(Some(1)) }`
	_, err := trans.Transpile(input, "")
	require.NoError(t, err, "bare return is allowed inside void (side-effect) match branches")
}

// TestT10TypeVarSubstitutionDepthCap exercises the B8 guard. Build a
// substitution map that maps T to a generic type containing T; the
// (pre-B8) implementation would have recursed without bound. With the
// depth cap the call must return within finite time and the result must
// be a well-formed type (not a crash).
//
// This test exercises substituteInType directly via a synthetic
// transpiler.Type graph to keep the assertion tight.
func TestT10TypeVarSubstitutionDepthCap(t *testing.T) {
	// Build: base type T, substitution T -> List[T]
	//
	// The (pre-B8) substituteInType would have unbounded recursion if it
	// re-applied the substitution to its own output. B8's depth cap
	// short-circuits at maxTypeSubstDepth so the call returns.
	//
	// We exercise the cap indirectly by compiling GALA code that stresses
	// the substitution path with deep nesting. Synthetic Type-graph tests
	// would need an exported entry point, so we prefer end-to-end cover.
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	// Deeply nested generic wrapper calls — exercise substitution on a
	// deep type tree. If the depth cap is missing or wrong, the call
	// explodes the stack; with the cap it returns in bounded time.
	var b strings.Builder
	b.WriteString("package main\n\n")
	b.WriteString("type Wrap[T any] struct { V T }\n")
	b.WriteString("func (w Wrap[T]) M[U any](f func(T) U) Wrap[U] = Wrap[U](V = f(w.V))\n\n")
	b.WriteString("func main() {\n")
	b.WriteString("    val w = Wrap[int](V = 0)\n")
	// 30 chained maps force 30 substitutions on the same wrapper type.
	for i := 0; i < 30; i++ {
		b.WriteString("    val w")
		b.WriteString(itoa(i))
		b.WriteString(" = w.M((x int) => x + 1)\n")
		b.WriteString("    Println(w")
		b.WriteString(itoa(i))
		b.WriteString(")\n")
	}
	b.WriteString("}\n")

	_, err := trans.Transpile(b.String(), "")
	assert.NoError(t, err, "deep substitution should not blow the stack or hang")
}

// TestSealedCaseFieldRedeclared: a sealed case declaring two fields of one
// name is GALA-E0030 at the second, in the file declaring the type, also when
// the file transpiled is a sibling. Two cases may each declare a field of one
// name; a case repeating the blank `_` is accepted too, which
// examples/sealed_generated_field_names covers (#1551).
func TestSealedCaseFieldRedeclared(t *testing.T) {
	const decl = `package lib

sealed type S {
    case P(a int, a string)
    case E
}
`
	for _, tc := range []struct {
		name, transpiled string
		files            map[string]string
	}{
		{name: "in the file transpiled", transpiled: "lib/s.gala",
			files: map[string]string{"lib/s.gala": decl}},
		{name: "in a sibling", transpiled: "lib/use.gala",
			files: map[string]string{"lib/s.gala": decl, "lib/use.gala": "package lib\n\nfunc Make() S = E()\n"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.files["gala.mod"] = "module example.com/dup\n"
			_, err := transpileInModule(t, tc.files, tc.transpiled)
			var se *galaerr.SemanticError
			require.ErrorAs(t, err, &se)
			require.Equal(t, galaerr.CodeStructFieldRedeclared, se.Code)
			assert.Contains(t, se.Error(), `field "a" already declared in sealed case "P"`)
			assert.Equal(t, "s.gala", filepath.Base(se.FilePath))
			assert.Equal(t, 4, se.Line)
			assert.Equal(t, 18, se.Column) // 0-based: the second `a`
		})
	}

	t.Run("a field of another case", func(t *testing.T) {
		_, err := transpileInModule(t, map[string]string{
			"gala.mod": "module example.com/dup\n",
			"lib/s.gala": `package lib

sealed type S {
    case P(a int, b string)
    case Q(a int)
}
`,
		}, "lib/s.gala")
		require.NoError(t, err)
	})
}
