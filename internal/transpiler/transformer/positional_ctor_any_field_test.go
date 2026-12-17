package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPositionalCtorAnyFieldKeepsApplyParam pins that a full positional
// literal's field that may hold a function (`any`) keeps the companion
// Apply's function parameter as the argument's slot: a lambda or placeholder
// there is typed by it. Only a field known to hold no function takes its own
// type where Apply takes a function (#1733).
func TestPositionalCtorAnyFieldKeepsApplyParam(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = "package main\n\nstruct Holder(V any)\n\nfunc (h Holder) Apply(f func(int) int) Holder = Holder(f)\n\n"
	tests := []struct {
		name, expr, want string
	}{
		{"lambda", "Holder((x) => x + 1)", "func(x int) int {"},
		{"placeholder", "Holder(_ * 2)", "func(__p0 int) int {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(decls+"func main() {\n    Println(\"\", "+tt.expr+")\n}\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, "Holder{V: std.NewImmutable[any]("+tt.want)
		})
	}
}

// TestPositionalCtorAnyFieldThunkApplyTakesValue pins that a full positional
// literal's `any` field, where the companion Apply takes a thunk, takes a
// plain argument as its value: wrapped as the thunk it would store a
// function (#1775). A value of its own type keeps it (`Some(1)` is a
// Some[int], #1776); Apply's thunk types one that has none: a lambda, and
// a generic call only a slot types (`None()` is a None[int]).
func TestPositionalCtorAnyFieldThunkApplyTakesValue(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = "package main\n\nstruct Box(V any, N int)\n\nfunc (b Box) Apply(f func() int) Box = Box(f(), f())\n\n" +
		"struct Tw[T any](A T, B T)\n\nfunc (w Tw[T]) Apply(f func() T) Tw[T] = Tw(f(), f())\n\nfunc two() int = 2\n\n" +
		"struct OptBox(V any, N int)\n\nfunc (b OptBox) Apply(f func() Option[int]) OptBox = OptBox(f(), 1)\n\n" +
		"struct FBox(V any, N int)\n\nfunc (b FBox) Apply(f func() Option[float64]) FBox = b\n\n" +
		"struct TBox(V any, N int)\n\nfunc (b TBox) Apply(f func() Tuple[float64, any]) TBox = b\n\nval y any = \"s\"\n\n"
	tests := []struct {
		name, expr, want string
	}{
		{"struct", "Box(two(), 1)", "Box{V: std.NewImmutable[any](two()), N: std.NewImmutable(1)}"},
		{"written type argument", "Tw[any](two(), two())", "Tw[any]{A: std.NewImmutable[any](two()), B: std.NewImmutable[any](two())}"},
		{"lambda typed by the thunk", "OptBox(() => None(), 1)", "OptBox{V: std.NewImmutable[any](func() std.Option[int] {"},
		{"generic call typed by the thunk", "OptBox(None(), 1)", "OptBox{V: std.NewImmutable[any](std.None[int]{}.Apply()), N: std.NewImmutable(1)}"},
		{"value of its own type", "OptBox(Some(1), 1)", "OptBox{V: std.NewImmutable[any](std.Some[int]{}.Apply(1)), N: std.NewImmutable(1)}"},
		{"written any type argument", "OptBox(Some[any](two()), 1)", "OptBox{V: std.NewImmutable[any](std.Some[any]{}.Apply(two())), N: std.NewImmutable(1)}"},
		{"parenthesized lambda typed by the thunk", "FBox((() => Some(1)), 1)", "FBox{V: std.NewImmutable[any]((func() std.Option[float64] {"},
		{"any inside a value's own type", "TBox(Tuple(1, y), 1)", "TBox{V: std.NewImmutable[any](std.Tuple[int, any]{"},
		{"nested literal", "Box(Box(two(), 1), 1)", "Box{V: std.NewImmutable[any](Box{V: std.NewImmutable[any](two()), N: std.NewImmutable(1)}), N: std.NewImmutable(1)}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(decls+"func main() {\n    Println(\"\", "+tt.expr+")\n}\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

// TestPositionalCtorAnyFieldNestedTrial pins that a literal nested in a
// literal's `any` field under a thunk Apply runs no trial of its own inside
// an enclosing one: a trial inside every enclosing trial cost 2^depth
// lowerings, so this depth did not finish.
func TestPositionalCtorAnyFieldNestedTrial(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const depth = 30
	expr := "1"
	for range depth {
		expr = "Box(" + expr + ", 1)"
	}
	src := "package main\n\nstruct Box(V any, N int)\n\nfunc (b Box) Apply(f func() int) Box = b\n\nfunc main() {\n    Println(\"\", " + expr + ")\n}\n"
	got, err := trans.Transpile(src, "")
	require.NoError(t, err)
	assert.Contains(t, got, strings.Repeat("Box{V: std.NewImmutable[any](", depth)+"1)")
}
