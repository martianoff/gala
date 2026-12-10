package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStructPatternAssertsInterfaceSubject covers a struct extractor pattern
// on a subject whose static type is an interface other than `any`: `error`, a
// GALA interface, or a Go interface. The struct's fields are only reachable
// after the subject is asserted to the struct, and the arm must be gated on
// that assertion, at the top level and nested inside another pattern.
func TestStructPatternAssertsInterfaceSubject(t *testing.T) {
	trans := newDefaultsTranspiler()

	const decls = `
import "fmt"

type Shape interface {
    Area() float64
}

struct Circle(R float64)

func (c Circle) Area() float64 = c.R * c.R

func (c Circle) String() string = "circle"

struct NotFound(Key string)

func (e NotFound) Error() string = e.Key

struct Box[T any](V T)

func (b Box[T]) Error() string = "box"

func show(v any) string = fmt.Sprint(v)
`

	cases := []struct {
		name     string
		body     string
		contains []string
		absent   []string
	}{
		{
			name: "error subject",
			body: `func describe(err error) string = err match {
    case NotFound(k) => k
    case _ => "other"
}`,
			contains: []string{"std.As[NotFound](_subj)", ".Key.Get()"},
			absent:   []string{"_subj.Key"},
		},
		{
			name: "error subject with a guard",
			body: `func describe(err error) string = err match {
    case NotFound(k) if k == "x" => "x"
    case _ => "other"
}`,
			contains: []string{"std.As[NotFound](_subj)"},
			absent:   []string{"_subj.Key"},
		},
		{
			name: "generic struct names its type arguments",
			body: `func describe(err error) string = err match {
    case Box[int](v) => fmt.Sprint(v)
    case _ => "other"
}`,
			contains: []string{"std.As[Box[int]](_subj)"},
			absent:   []string{"_subj.V"},
		},
		{
			name: "GALA interface subject",
			body: `func describe(sh Shape) string = sh match {
    case Circle(r) => fmt.Sprint(r)
    case _ => "other"
}`,
			contains: []string{"std.As[Circle](_subj)"},
			absent:   []string{"_subj.R"},
		},
		{
			name: "Go interface subject",
			body: `func describe(st fmt.Stringer) string = st match {
    case Circle(r) => fmt.Sprint(r)
    case _ => "other"
}`,
			contains: []string{"std.As[Circle](_subj)"},
			absent:   []string{"_subj.R"},
		},
		{
			name: "nested in Some",
			body: `func describe(o Option[error]) string = o match {
    case Some(NotFound(k)) => k
    case _ => "other"
}`,
			contains: []string{"std.As[NotFound]("},
			absent:   []string{".Get().Key"},
		},
		{
			name: "type parameter subject is asserted through any",
			body: `func describe[T any](x T) string = x match {
    case Circle(r) => fmt.Sprint(r)
    case _ => "other"
}`,
			contains: []string{"std.As[Circle](any(_subj))"},
			absent:   []string{"_subj.R"},
		},
		{
			// A concrete subject keeps reading fields directly.
			name: "concrete subject reads fields directly",
			body: `func describe(c Circle) string = c match {
    case Circle(r) if r > 0 => fmt.Sprint(r)
    case _ => "other"
}`,
			contains: []string{"_subj.R.Get()"},
			absent:   []string{"std.As[Circle]"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "package main\n" + decls + "\n" + tc.body + "\n\nfunc main() {}\n"
			out, err := trans.Transpile(src, "struct_pattern_interface_subject_test.gala")
			require.NoError(t, err)
			for _, want := range tc.contains {
				assert.Contains(t, out, want)
			}
			for _, bad := range tc.absent {
				assert.NotContains(t, out, bad)
			}
		})
	}
}

// TestStructPatternRejectsStructOutsideInterface covers a struct pattern whose
// struct an interface subject can never hold: one missing a method of the
// interface, or declaring it with a pointer receiver, which a value of the
// struct lacks. The arm could never match, so it is an error.
func TestStructPatternRejectsStructOutsideInterface(t *testing.T) {
	trans := newDefaultsTranspiler()

	cases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "missing method",
			src: `type Shape interface {
    Area() float64
}

struct Label(Text string)

func describe(sh Shape) string = sh match {
    case Label(t) => t
    case _ => "other"
}`,
			wantErr: "Label does not implement Shape (missing Area)",
		},
		{
			name: "pointer receiver",
			src: `struct NotFound(Key string)

func (e *NotFound) Error() string = e.Key

func describe(err error) string = err match {
    case NotFound(k) => k
    case _ => "other"
}`,
			wantErr: "NotFound does not implement error (Error has a pointer receiver)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			src := "package main\n\n" + tc.src + "\n\nfunc main() {}\n"
			_, err := trans.Transpile(src, "struct_pattern_interface_subject_test.gala")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}
}

// TestTuplePatternOnInterfaceSubject covers a tuple pattern `(p1, p2)` on a
// value of an interface or type-parameter type. Such a value has no V1..Vn
// to read, and the pattern does not say which tuple type to assert it to, so
// it is a GALA error naming the explicit form. It used to read `_subj.V1`
// off the interface and fail `go build`.
func TestTuplePatternOnInterfaceSubject(t *testing.T) {
	trans := newDefaultsTranspiler()

	rejected := []struct {
		name, body, msg string
	}{
		{"any", `func b(v any) string = v match {
    case (1, s) => s"tuple $s"
    case _ => "other"
}`, "cannot match a tuple pattern against a value of type any"},
		{"error", `func b(v error) string = v match {
    case (a, _) => s"t $a"
    case _ => "other"
}`, "a tuple pattern never matches a value of type error: a tuple has no method Error"},
		{"type parameter", `func b[T any](v T) string = v match {
    case (1, s) => s"tuple $s"
    case _ => "other"
}`, "cannot match a tuple pattern against a value of type T"},
		{"three elements", `func b(v any) string = v match {
    case (_, _, s) => s"t $s"
    case _ => "other"
}`, "cannot match a tuple pattern against a value of type any"},
		{"wildcards only on error", `func b(v error) string = v match {
    case (_, _) => "pair"
    case _ => "other"
}`, "a tuple pattern never matches a value of type error"},
		{"an interface a tuple implements", `type Named interface {
    String() string
}

func b(v Named) string = v match {
    case (1, s) => s"t $s"
    case _ => "other"
}`, "cannot match a tuple pattern against a value of type Named"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.body+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	// The explicit form asserts to the tuple type, and a tuple-typed subject
	// reads its elements directly.
	accepted := []struct {
		name, body, contains string
	}{
		{"explicit element types on any", `func b(v any) string = v match {
    case Tuple[int, string](1, s) => s"tuple $s"
    case _ => "other"
}`, "std.As[std.Tuple[int, string]](_subj)"},
		{"explicit element types on an interface a tuple implements", `type Named interface {
    String() string
}

func b(v Named) string = v match {
    case Tuple[int, string](1, s) => s"tuple $s"
    case _ => "other"
}`, "std.As[std.Tuple[int, string]](_subj)"},
		{"wildcards only on any test for a tuple of the arity", `func b(v any) string = v match {
    case (_, _) => "pair"
    case (_, _, (_)) => "triple"
    case _ => "other"
}`, "std.TupleArity(_subj) == 2"},
		{"wildcards only nested on an element of type any", `func b(v Tuple[any, int]) string = v match {
    case ((_, _), _) => "pair first"
    case _ => "other"
}`, "std.TupleArity(_subj.V1.Get()) == 2"},
		{"wildcards only on a type parameter", `func b[T any](v T) string = v match {
    case (_, _, _) => "triple"
    case _ => "other"
}`, "std.TupleArity(_subj) == 3"},
		{"tuple subject", `func b(v Tuple[int, string]) string = v match {
    case (1, s) => s"tuple $s"
    case _ => "other"
}`, "_subj.V2.Get()"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			got, err := trans.Transpile("package main\n\n"+tc.body+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tc.contains)
		})
	}
}

// TestWildcardStructPatternOnInterfaceSubject covers a struct pattern that
// binds no field (`case NotFound(_)`) on a value of an interface type: the
// asserted value is discarded, since Go rejects an unused one. It used to be
// bound to a temporary nothing read.
func TestWildcardStructPatternOnInterfaceSubject(t *testing.T) {
	trans := newDefaultsTranspiler()

	const decls = `package main

struct NotFound(Key string)
func (e NotFound) Error() string = s"not found: ${e.Key}"

struct Pt(X int, Y int)
struct Lbl(S string)
struct Inner(A int)
struct Outer(I Inner)
opaque type UserId int64
`
	cases := []struct {
		name, body string
		contains   []string
	}{
		{"error subject", `func f(e error) string = e match {
    case NotFound(_) => "nf"
    case _ => e.Error()
}`, []string{"_tmp_1, _tmp_2 := std.As[NotFound](_subj)", "_ = _tmp_1"}},
		{"any subject, two wildcards", `func f(v any) string = v match {
    case Pt(_, _) => "pt"
    case _ => "other"
}`, []string{"_tmp_1, _tmp_2 := std.As[Pt](_subj)", "_ = _tmp_1"}},
		{"alternatives", `func f(v any) string = v match {
    case Lbl(_) | Pt(_, _) => "either"
    case _ => "other"
}`, []string{"std.As[Lbl](_subj)", "std.As[Pt](_subj)"}},
		{"a bound field keeps the cast", `func f(v any) int = v match {
    case Pt(x, _) => x
    case _ => 0
}`, []string{"_tmp_1, _tmp_2 := std.As[Pt](_subj)", "_tmp_1.X"}},
		{"a nested pattern that reads nothing", `func f(v any) string = v match {
    case Outer(Inner(_)) => "o"
    case _ => "x"
}`, []string{"_tmp_1, _tmp_2 := std.As[Outer](_subj)", "_ = _tmp_1"}},
		{"a parenthesized wildcard", `func f(e error) string = e match {
    case NotFound((_)) => "nf"
    case _ => "x"
}`, []string{"_ = _tmp_1"}},
		{"an opaque pattern whose sub-pattern reads nothing", `func f(v any) string = v match {
    case UserId((_)) => "id"
    case _ => "x"
}`, []string{"std.As[UserId](_subj)", "_ = _tmp_1"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := trans.Transpile(decls+"\n"+tc.body+"\n", "")
			require.NoError(t, err)
			for _, want := range tc.contains {
				assert.Contains(t, got, want)
			}
		})
	}
}
