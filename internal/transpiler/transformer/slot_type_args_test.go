package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A construction or generic call takes the type arguments its arguments leave
// open only from the slot it fills. The enclosing function's result type is
// that slot only for the value that is the result: a zero-argument sealed
// variant (`None()`), a tuple element or a call of a generic function whose
// type parameter only its result mentions (`parse()`) bound to an unannotated
// `val` in such a function gets nothing from it. A branch of an if or match
// with no slot type takes it from its sibling branches instead.
//
// Every output also goes through the package's Go type-check oracle.

const slotTypeArgDecls = `package main

struct Phantom[T any]()
struct Tagged[T any](Name string)

type MkTag[T any] struct {}
func (m MkTag[T]) Apply(name string) Tagged[T] = Tagged[T](name)

func parse[T any]() Option[T] = None[T]()
func parseS[T any](s string) Option[T] = None[T]()
func pair[A any, B any](a A) Tuple[A, Option[B]] = (a, None[B]())
func runThunk[T any](f func() T) T = f()
func keep(o Option[int]) Option[int] = o

struct Cell[T any](V T)

func (c Cell[T]) Convert[U any]() Option[U] = None[U]()
func (c Cell[T]) Cast[U any](tag string) Option[U] = None[U]()
func (c Cell[T]) Fold[U any](z U, f func(U, T) U) U = f(z, c.V)
func (c Cell[T]) Pick[U any, V any](v V) Tuple[Option[U], V] = (None[U](), v)
func (c Cell[T]) Wrap[U any](u U) Option[U] = Some(u)

struct Plain(N int)

func (p Plain) none[T any]() Option[T] = None[T]()
`

// TestSlotTypeArgsMatrix crosses each position a slot type reaches a value
// from with the zero-argument variant and the generic calls that take their
// type arguments from it.
func TestSlotTypeArgsMatrix(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	values := []struct {
		typ, expr, want string
	}{
		{"Option[string]", `None()`, "std.None[string]{}.Apply()"},
		{"Option[string]", `parse()`, "parse[string]()"},
		{"Option[string]", `parseS("x")`, `parseS[string]("x")`},
		{"Tuple[int, Option[string]]", `pair(1)`, "pair[int, string](1)"},
		{"Option[string]", `Cell(1).Convert()`, "Cell_Convert[string, int]("},
		{"Option[string]", `Cell(1).Cast("x")`, "Cell_Cast[string, int]("},
	}
	for _, pos := range expectedTypePositions {
		for _, v := range values {
			t.Run(pos.name+"/"+v.typ+"/"+v.expr, func(t *testing.T) {
				got, err := trans.Transpile(slotTypeArgDecls+pos.src(v.typ, v.expr)+"\n", "")
				require.NoError(t, err)
				assert.Contains(t, got, v.want)
			})
		}
	}
}

// TestSlotTypeArgsNotFromEnclosingResult pins that a value which is not the
// result value takes nothing from the enclosing function's result type: with
// no slot of its own, a type argument nothing else determines is an error
// with the pasteable hint.
func TestSlotTypeArgsNotFromEnclosingResult(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input string
		want        []string
	}{
		{
			name:  "zero-arg variant bound to an unannotated val",
			input: "func find(ok bool) Option[string] {\n    val empty = None()\n    if (ok) Some(\"x\") else empty\n}",
			want: []string{
				"GALA-E0018", `cannot infer type parameter for sealed variant constructor "None()"`,
				"annotate the binding (e.g. `val x Option[int] = None()`) or pass type args explicitly (`None[int]()`)",
			},
		},
		{
			name:  "zero-arg variant bound to a val inside a match arm",
			input: "func nested(x int) Option[int] {\n    val r = x match {\n        case 1 => {\n            val d = None()\n            d.GetOrElse(0)\n        }\n        case _ => 5\n    }\n    Some(r)\n}",
			want:  []string{"GALA-E0018"},
		},
		{
			name:  "zero-arg variant in a tuple bound to a val",
			input: "func f() Tuple[Option[string], int] {\n    val p = (None(), 1)\n    p\n}",
			want:  []string{"GALA-E0018"},
		},
		{
			name:  "zero-arg variant a method is called on",
			input: "func f() Option[string] = None().OrElse(Some(\"x\"))",
			want:  []string{"GALA-E0018"},
		},
		{
			name:  "nullary generic call bound to an unannotated val",
			input: "func g() Option[string] {\n    val raw = parse()\n    raw\n}",
			want: []string{
				"GALA-E0067", "cannot infer type argument T of parse from its arguments or the expected type",
				"annotate the binding (e.g. `val x Option[int] = parse(...)`) or pass type args explicitly (`parse[int](...)`)",
			},
		},
		{
			name:  "generic call with arguments bound to an unannotated val",
			input: "func g() Option[string] {\n    val raw = parseS(\"x\")\n    raw\n}",
			want:  []string{"GALA-E0067", "cannot infer type argument T of parseS"},
		},
		{
			name:  "the hint keeps the type argument the arguments fix",
			input: "func g() Tuple[int, Option[string]] {\n    val p = pair(1)\n    p\n}",
			want:  []string{"GALA-E0067", "cannot infer type argument B of pair", "(`pair[int, int](...)`)"},
		},
		{
			name:  "generic call a method is called on",
			input: "func g() string = parse().GetOrElse(\"x\")",
			want:  []string{"GALA-E0067", "cannot infer type argument T of parse"},
		},
		{
			name:  "generic call in statement position",
			input: "func g() Option[string] {\n    parse()\n    Some(\"x\")\n}",
			want:  []string{"GALA-E0067", "cannot infer type argument T of parse"},
		},
		{
			name:  "generic call that is the receiver of an argument",
			input: "func g() Option[int] = keep(parse().OrElse(Some(1)))",
			want:  []string{"GALA-E0067", "cannot infer type argument T of parse"},
		},
		{
			name:  "generic call that is the receiver of an annotated val",
			input: "func g() int {\n    val o Option[int] = parse().OrElse(Some(1))\n    o.GetOrElse(0)\n}",
			want:  []string{"GALA-E0067", "cannot infer type argument T of parse"},
		},
		{
			name:  "generic call that is the receiver of a result-generic method",
			input: "func g() Option[string] = parse().Map((v) => \"x\")",
			want:  []string{"GALA-E0067", "cannot infer type argument T of parse"},
		},
		{
			name:  "method with a result-only type parameter bound to an unannotated val",
			input: "func g() Option[string] {\n    val c = Cell(1).Convert()\n    c\n}",
			want: []string{
				"GALA-E0067", "cannot infer type argument U of Cell(1).Convert from its arguments or the expected type",
				"annotate the binding (e.g. `val x Option[int] = Cell(1).Convert(...)`) or pass type args explicitly (`Cell(1).Convert[int](...)`)",
			},
		},
		{
			name:  "method with arguments and a result-only type parameter bound to an unannotated val",
			input: "func g() Option[string] {\n    val c = Cell(1).Cast(\"x\")\n    c\n}",
			want:  []string{"GALA-E0067", "cannot infer type argument U of Cell(1).Cast"},
		},
		{
			name:  "zero-arg variant in a match over an Option",
			input: "func g(o Option[int]) int {\n    val r = o match {\n        case _ => None()\n    }\n    Println(r)\n    1\n}",
			want:  []string{"GALA-E0018"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trans.Transpile(slotTypeArgDecls+tt.input+"\n", "")
			require.Error(t, err)
			for _, want := range tt.want {
				assert.Contains(t, err.Error(), want)
			}
		})
	}
}

// TestSlotTypeArgsOnlyTheValue pins that a slot types the call that fills it
// and nothing inside it: a receiver gets no type from the slot of the call
// made on it.
func TestSlotTypeArgsOnlyTheValue(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"receiver with its own type arguments", "func g() Option[int] = keep(parse[int]().OrElse(Some(1)))", "parse[int]().OrElse("},
		{"result-generic method on a generic call", "func g() Option[string] = parse[int]().Map((v) => \"x\")", "std.Option_Map(parse[int](), func(v int) string {"},
		{"method on a construction in a val", "func g() Option[bool] {\n    val c Option[bool] = Cell(2).Cast(\"y\")\n    c\n}", "Cell_Cast[bool, int]("},
		{"explicit method type argument", "func g() Option[bool] {\n    val c = Cell(1).Convert[bool]()\n    c\n}", "Cell_Convert[bool, int]("},
		{"explicit method type argument with arguments", "func g() Option[bool] {\n    val c = Cell(1).Cast[bool](\"y\")\n    c\n}", "Cell_Cast[bool, int]("},
		{"an indexed function field called with no arguments", "struct Handlers(Fns []func() int)\nfunc g(h Handlers) int = h.Fns[0]()", "return h.Fns.Get()[0]()"},
		{"a Tuple construction of three in a val", "func g() int64 {\n    val t Tuple3[int64, string, bool] = Tuple(1, \"a\", true)\n    t.V1\n}", "std.Tuple3[int64, string, bool]{"},
		{"a Tuple construction of three as an argument", "func h(t Tuple3[int64, string, bool]) int64 = t.V1\nfunc g() int64 = h(Tuple(1, \"a\", true))", "h(std.Tuple3[int64, string, bool]{"},
		{"an untyped constant argument takes the slot's type", "func g() int64 = Cell(1).Fold(0, (acc, v) => acc)", "func(acc int64, v int) int64"},
		{"an untyped constant alone spells the slot's type", "func g() Option[int64] = Cell(1).Wrap(0)", "Cell_Wrap[int64, int](Cell[int]"},
		{"a typed argument binds its type parameter", "func g(z int32) int32 = Cell(1).Fold(z, (acc, v) => acc)", "func(acc int32, v int) int32"},
		{"method of a non-generic receiver", "func g(p Plain) Option[int] = p.none()", "Plain_none[int](p)"},
		{"only the type arguments up to the last result-only one are spelled", "func g() Tuple[Option[string], int] = Cell(true).Pick(1)", "Cell_Pick[string](Cell[bool]"},
		// A `return` in an arm of a match or a branch of an if-expression that
		// initializes a val leaves the function (see hoisted_value.go), so its
		// value is typed by the function's result, whatever the val's type.
		{
			"match arm return in an annotated val",
			"func g(n int) Option[string] {\n    val r Option[int] = n match {\n        case 1 => {\n            return None()\n        }\n        case _ => Some(n)\n    }\n    Some(s\"$r\")\n}",
			"return std.None[string]{}.Apply()",
		},
		{
			"match arm return next to a typed sibling",
			"func g(n int) Option[string] {\n    val r = n match {\n        case 1 => {\n            return None()\n        }\n        case _ => Some(n)\n    }\n    Some(s\"$r\")\n}",
			"return std.None[string]{}.Apply()",
		},
		{
			"returns in every arm of a match",
			"func g(n int) Option[string] {\n    val r = n match {\n        case 1 => {\n            return None()\n        }\n" +
				"        case _ => {\n            return None()\n        }\n    }\n    Some(s\"$r\")\n}",
			"return std.None[string]{}.Apply()",
		},
		{
			"returns in both branches of an if-expression",
			"func g(ok bool) Option[string] {\n    val r = if (ok) {\n        return None()\n    } else {\n        return None()\n    }\n" +
				"    Some(s\"$r\")\n}",
			"return std.None[string]{}.Apply()",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(slotTypeArgDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

// TestSlotTypeArgsFromSiblingBranches pins that a branch whose construction or
// generic call has no type argument of its own takes it from the type its
// sibling branches unify to, as a bare `None()` branch does, whichever branch
// comes first.
func TestSlotTypeArgsFromSiblingBranches(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	ifVal := func(a, b string) string {
		return "func f(ok bool) int {\n    val r = if (ok) " + a + " else " + b + "\n    Println(r)\n    1\n}"
	}
	matchVal := func(a, b string) string {
		return "func f(n int) int {\n    val r = n match {\n        case 0 => " + a + "\n        case _ => " + b + "\n    }\n    Println(r)\n    1\n}"
	}
	tests := []struct {
		name, input, want string
	}{
		{"struct construction", ifVal("Phantom[int]()", "Phantom()"), "Phantom[int]{}"},
		{"struct construction first", ifVal("Phantom()", "Phantom[int]()"), "Phantom[int]{}"},
		{"companion Apply", ifVal(`Tagged[int]("a")`, `MkTag("b")`), `MkTag[int]{}.Apply("b")`},
		{"companion Apply first", ifVal(`MkTag("b")`, `Tagged[int]("a")`), `MkTag[int]{}.Apply("b")`},
		{"nullary generic call", ifVal("Some(1)", "parse()"), "parse[int]()"},
		{"nullary generic call first", ifVal("parse()", "Some(1)"), "parse[int]()"},
		{"generic call with arguments", ifVal(`parseS("x")`, "Some(1)"), `parseS[int]("x")`},
		{"match arm", matchVal("parse()", "Some(1)"), "parse[int]()"},
		{"match arm block", matchVal("{\n            Println(0)\n            Phantom()\n        }", "Phantom[string]()"), "Phantom[string]{}"},
		{"zero-arg variant next to a generic call", ifVal("None()", `parseS[int]("x")`), "std.None[int]{}.Apply()"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(slotTypeArgDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}

	// Branches that all leave the type argument open have no type to share.
	_, err := trans.Transpile(slotTypeArgDecls+ifVal("parse()", "Phantom()")+"\n", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0067")
}

// TestSlotTypeArgsAssignmentTarget pins that an assignment target's type is
// the slot of the value assigned to it — a field or element as well as a
// variable — and that the enclosing result type plays no part.
func TestSlotTypeArgsAssignmentTarget(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = "struct State(var Cur Option[string])\n\n"
	tests := []struct {
		name, input, want string
	}{
		{"field", "func (s *State) Reset() int {\n    s.Cur = None()\n    1\n}", "std.None[string]{}.Apply()"},
		{"field from a generic call", "func (s *State) Reset() int {\n    s.Cur = parse()\n    1\n}", "parse[string]()"},
		{"variable", "func f() int {\n    var o Option[string] = Some(\"x\")\n    o = parse()\n    Println(o)\n    1\n}", "parse[string]()"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(slotTypeArgDecls+decls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

// TestSlotTypeArgsCallForms pins that a call with named arguments, or one that
// leaves every argument to its default, takes its result-only type parameter
// from the slot like a positional call.
func TestSlotTypeArgsCallForms(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = "func parseD[T any](s string = \"d\") Option[T] = None[T]()\n\n"
	tests := []struct {
		name, input, want string
	}{
		{"named argument", "func f() Option[int] = parseS(s = \"1\")", `parseS[int]("1")`},
		{"all defaults", "func f() Option[int] = parseD()", `parseD[int]("d")`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(slotTypeArgDecls+decls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
	_, err := trans.Transpile(slotTypeArgDecls+decls+"func f() int {\n    val o = parseS(s = \"1\")\n    1\n}\n", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0067")
}

// TestSlotTypeArgsFunctionWithoutResult pins the hint for a generic function
// with no result: no annotation can bind its type parameter, so only the
// explicit type arguments are offered.
func TestSlotTypeArgsFunctionWithoutResult(t *testing.T) {
	src := slotTypeArgDecls + "func register[T any](name string) {\n    Println(name)\n}\n\nfunc f() int {\n    register(\"x\")\n    1\n}\n"
	_, err := newAliasExpectedTranspiler().Transpile(src, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot infer type argument T of register from its arguments or the expected type; pass type args explicitly (`register[int](...)`)")
	assert.NotContains(t, err.Error(), "generic struct")
}

// TestSlotTypeArgsLambdaTrailingValue pins that a lambda's trailing value fills
// the slot an earlier `return` settled, so a zero-argument variant or generic
// call there takes its type from it rather than from the enclosing match
// subject or the enclosing function's result type.
func TestSlotTypeArgsLambdaTrailingValue(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, value, want string
	}{
		{"zero-arg variant", "None()", "std.None[string]{}.Apply()"},
		{"generic call", "parse()", "parse[string]()"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "func f(o Option[int]) Option[int] = o match {\n    case Some(v) => {\n" +
				"        val r = runThunk(() => {\n            if (v > 1) {\n                return Some(\"x\")\n            }\n            " + tt.value + "\n        })\n" +
				"        Println(r)\n        o\n    }\n    case _ => o\n}"
			got, err := trans.Transpile(slotTypeArgDecls+src+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

// TestSlotTypeArgsOverGoUntypedConstant pins that an untyped constant of a Go
// package, like a literal, leaves a method's type parameter to the slot the
// call fills.
func TestSlotTypeArgsOverGoUntypedConstant(t *testing.T) {
	got, err := newAliasExpectedTranspiler().Transpile(`package main

import "math"

struct Cell[T any](V T)

func (c Cell[T]) Fold[U any](z U, f func(U, T) U) U = f(z, c.V)

func g() int64 = Cell(1).Fold(math.MaxInt8, (acc, v) => acc)
`, "")
	require.NoError(t, err)
	assert.Contains(t, got, "func(acc int64, v int) int64")
}

// TestSlotTypeArgsLambdaParameter pins that a lambda or placeholder lambda
// whose parameter is typed by a type parameter no argument binds takes the
// type the slot gives it, not `any` (#1561): `apply(compose(_ + 1, twice), 3)`
// lowers the placeholder as `func(__p0 int) int`.
func TestSlotTypeArgsLambdaParameter(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = "func compose[A any, B any](f func(A) B, k func(B) B) func(A) B = (a) => k(f(a))\n\n" +
		"func twice(n int) int = n * 2\n\nfunc apply(h func(int) int, n int) int = h(n)\n\n" +
		"func mapK[A any, B any](b B, f func(A) B) func(A) B = f\n\n" +
		"func zipK[A any, B any, C any](c C, f func(A, B) C) func(A, B) C = f\n\n" +
		"func pipe[T any, A any, B any](x T, f func(T) A, g func(A) B) B = g(f(x))\n\n" +
		"func run[A any, R any](r R, f func(A) string) R = r\n\nfunc apply1(f func(int) int) func(int) string = (n) => s\"${f(n)}\"\n\n" +
		"struct Ops(N int)\n\nfunc (o Ops) Compose[A any, B any](f func(A) B, k func(B) B) func(A) B = (a) => k(f(a))\n\n" +
		"struct Box[T any](V T)\n\nfunc (b Box[T]) Each[U any](f func(T) string) Option[U] = None[U]()\n\n" +
		"type Mk[B any, A any] struct {}\n\nfunc (m Mk[B, A]) Apply(f func(A) B, k func(B) B) func(A) B = (a) => k(f(a))\n\n" +
		"func id2[A any](f func(A) int) func(A) int = f\n\n" +
		"func double(n int) int = n * 2\n\nfunc show(x any) string = s\"<$x>\"\n\n"
	tests := []struct {
		name, input, want string
	}{
		{"placeholder lambda", "func f() int = apply(compose(_ + 1, twice), 3)", "func(__p0 int) int"},
		{"lambda", "func f() int = apply(compose((x) => x + 1, twice), 3)", "func(x int) int"},
		{"result slot", "func f() func(int) int = compose((x) => x + 1, twice)", "func(x int) int"},
		{"generic method", "func f() int = apply(Ops(1).Compose(_ + 1, twice), 3)", "func(__p0 int) int"},
		{"generic method, slot writing any", "func f() func(any) int = Ops(1).Compose((x) => 1, twice)", "func(x any) int"},
		// A receiver type argument spelled like the method's own type
		// parameter is the enclosing one.
		{"generic method, receiver argument spelled like its own", "func g[U any](b Box[U]) Option[int] = b.Each((x) => s\"$x\")", "func(x U) string"},
		{"companion Apply with a type argument written", "func f() int = apply(Mk[int](_ + 1, twice), 3)", "Mk[int, int]{}.Apply(func(__p0 int) int"},
		// An interface slot gives it nothing: the written type does.
		{"companion Apply in an interface slot", "func f() any = Mk[int]((x int64) => int(x), twice)", "func(x int64) int"},
		// An open slot's `any` is Go's to infer, not a binding.
		{"companion Apply in an open slot", "func f() func(int64) int = id2(Mk[int]((x int64) => int(x), twice))", "Mk[int, int64]{}.Apply(func(x int64) int"},
		// A written parameter type leaves the type parameter to Go.
		{"written parameter type", "func f() func(int64) int = compose((x int64) => int(x), twice)", "func(x int64) int"},
		// The slot types the parameters the lambda writes no type for.
		{"partly written parameter types", "func f() func(int, int) int = zipK(0, (a int, b) => a + b)", "func(a int, b int) int"},
		// Another argument's result, or a nested call taking the `_`, types it.
		{"a lambda's result", "func f() int = pipe(3, (x) => x + 1, (a int) => a * 2)", "func(x int) int"},
		{"a nested call's placeholder", "func f() string = run(\"\", apply1(_ + 1))", "func(__p0 int) int"},
		// A `_` that is a whole argument of a non-generic function takes its
		// parameter's type (#1566).
		{"a placeholder passed to a function", "func f() int {\n    val g = compose(double(_), twice)\n    g(1)\n}", "func(__p0 int) int"},
		{"a placeholder passed to a function, in a method", "func f() int {\n    val g = Ops(1).Compose(double(_), twice)\n    g(1)\n}", "func(__p0 int) int"},
		// One taking `any` gives it nothing: it lowers as before.
		{"a placeholder passed to a function taking any", "func f() string = run(\"\", show(_))", "func(__p0 any) string"},
		// A slot that writes `any` for it types it `any`.
		{"slot writing any", "func f() func(any) string = mapK(\"\", (x) => s\"$x\")", "func(x any) string"},
		// Inside a placeholder lambda's body, a slot still types it.
		{"inside a placeholder body", "func f() int = apply(_ + apply(compose((x) => x + 1, twice), 1), 3)", "func(x int) int"},
		// A placeholder a call takes itself there, the enclosing lambda
		// taking a `_` outside every call, is typed from use (#1626).
		{"a placeholder passed to a function, inside a placeholder body", "func f() int = apply(_ + compose(double(_), twice)(1), 3)", "compose(func(__p0 int) int {"},
		{"the same in a method, inside a placeholder body", "func f() int = apply(_ + Ops(1).Compose(double(_), twice)(1), 3)", "}, func(__p0 int) int {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(slotTypeArgDecls+decls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}

	// Nothing else types it (no slot, or an interface one): the parameter
	// has no type, GALA-E0033, rather than an `any` go build rejects.
	for _, input := range []string{
		"func f() int {\n    val g = compose(_ + 1, twice)\n    g(1)\n}",
		"func f() int {\n    val g = compose((x) => x + 1, twice)\n    g(1)\n}",
		"func f() any = compose((x) => 1, twice)",
		"func f() int {\n    val g = Ops(1).Compose(_ + 1, twice)\n    g(1)\n}",
		"func f() int {\n    val g = Ops(1).Compose((x) => 1, twice)\n    g(1)\n}",
		"func f() int {\n    val g = zipK(0, (a int, b) => a)\n    g(1, 2)\n}",
		// Inside a placeholder lambda's body, a call none of whose arguments
		// holds a `_` takes no enclosing one.
		"func f() int = apply(_ + compose((x) => x + 1, twice)(1), 3)",
		"func f() int = apply(_ + compose((x) => 5, twice)(1), 3)",
		"func f() int = apply(_ + Ops(1).Compose((x) => x + 1, twice)(1), 3)",
		"func f() int = apply(compose((x) => x + 1, twice)(_), 3)",
		// A placeholder lambda the call takes itself there, the enclosing
		// lambda taking a `_` outside every call (#1626).
		"func f() int = apply(_ + compose(_ + 1, twice)(1), 3)",
		"func f() int = apply(_ + Ops(1).Compose(_ + 1, twice)(1), 3)",
	} {
		_, err := trans.Transpile(slotTypeArgDecls+decls+input+"\n", "")
		require.Error(t, err, input)
		assert.Contains(t, err.Error(), "GALA-E0033", input)
	}
}
