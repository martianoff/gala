package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderSlotTypeParam pins that a placeholder or lambda over a type
// parameter only the call's slot gives takes the slot's type, and that a `_`
// in an argument filling a function-typed parameter is that call's own, not
// a placeholder of the slot the call fills (#1561), as is a member chain on
// `_` where the slot's `_` cannot make it the function itself (#1731). With
// no slot, a lambda there is GALA-E0033.
func TestPlaceholderSlotTypeParam(t *testing.T) {
	const header = `package main

func lift[A any](f func(A) A) func(A) A = f

func id[A any](a A) A = a

func both[A any, B any](f func(A) A, g func(B) B) func(A) A = f

func adder(n int) func(int) int = (x) => x + n

func applyF(h func(int) func(int) int, n int) int = h(n)(1)

struct Op(f func(int) int)

func twice(n int) int = n * 2

func pickOp(h func(Op) func(int) int, o Op) int = h(o)(5)

struct Counter(n int)

func (c Counter) Inc() Counter = Counter(c.n + 1)

func applyC(h func(Counter) Counter, c Counter) Counter = h(c)

func step() Option[int] = Some(1)

func fold1(init int, s string, f func(int, string) int) int = f(init, s)

func compose[A any, B any](f func(A) B, k func(B) B) func(A) B = (a) => k(f(a))

func same(c Counter) Counter = c

func opAt(o Op) int = o.f(1)

struct SOp(f Sendable[func(int) int])

func pickSOp(h func(SOp) func(int) int, o SOp) int = h(o)(5)

func afterBind() Option[int] {
    bind _ = step()
    val g func(Counter) Counter = lift(_.Inc())
    Some(g(Counter(1)).n)
}

func apply(h func(int) int, n int) int = h(n)

func main() {
    `
	tests := []struct {
		name, body string
		contains   string
		wantErr    string
	}{
		{name: "a placeholder", body: `Println(apply(lift(_ * 3), 3))`, contains: "apply(lift(func(__p0 int) int {\n\t\treturn __p0 * 3\n\t}), 3)"},
		{name: "a lambda", body: `Println(apply(lift((x) => x * 3), 3))`, contains: "apply(lift(func(x int) int {\n\t\treturn x * 3\n\t}), 3)"},
		{name: "a typed val", body: "val g func(int) int = lift(_ - 1)\n    Println(g(3))", contains: "lift(func(__p0 int) int {\n\t\treturn __p0 - 1\n\t})"},
		{name: "a value-typed parameter's placeholder is the slot's", body: `Println(apply(id(_) * 5, 3))`, contains: "apply(func(__p0 int) int {\n\t\treturn id(__p0) * 5\n\t}, 3)"},
		{name: "a `_` a value-typed call takes is the slot's", body: `Println(applyF(lift(adder(_)), 3))`, contains: "applyF(func(__p0 int) func(int) int {\n\t\treturn lift(adder(__p0))\n\t}, 3)"},
		{name: "a member of `_` is the slot's", body: `Println(pickOp(lift(_.f), Op(twice)))`, contains: "pickOp(func(__p0 Op) func(int) int {\n\t\treturn lift(__p0.f.Get())\n\t}, Op{f: std.NewImmutable(twice)})"},
		{name: "a member of `_` no slot's `_` binds is the call's", body: "val inc func(Counter) Counter = lift(_.Inc())\n    Println(inc(Counter(1)).n)", contains: "lift(func(__p0 Counter) Counter {\n\t\treturn __p0.Inc()\n\t})"},
		{name: "a member of `_` that is no function is the call's", body: `Println(applyC(lift(_.Inc()), Counter(1)).n)`, contains: "applyC(lift(func(__p0 Counter) Counter {\n\t\treturn __p0.Inc()\n\t}), Counter{n: std.NewImmutable(1)})"},
		{name: "a `bind _` is no placeholder's `_`", body: `Println(afterBind())`, contains: "var g func(Counter) Counter = lift(func(__p0 Counter) Counter {\n\t\t\treturn __p0.Inc()"},
		{name: "a member of `_` in another placeholder's body", body: `Println(Some(Op(twice)).Map(_.f(1) + applyC(lift(_.Inc()), Counter(10)).n))`, contains: "return __p0.f.Get()(1) + applyC(lift(func(__p0 Counter) Counter {"},
		{name: "a member of `_` in a body reading `_` as an argument", body: `Println(Some(Op(twice)).Map(opAt(_) + applyC(lift(_.Inc()), Counter(10)).n))`, contains: "return opAt(__p0) + applyC(lift(func(__p0 Counter) Counter {"},
		{name: "a member of `_` in a mixed placeholder's body", body: `Println(fold1(0, "a", _ + _.Size() + applyC(lift(_.Inc()), Counter(10)).n))`, contains: "utf8.RuneCountInString(__p1) + applyC(lift(func(__p0 Counter) Counter {"},
		{name: "a member of `_` a nested call takes", body: `Println(applyC(compose(lift(_.Inc()), same), Counter(1)).n)`, contains: "applyC(compose(lift(func(__p0 Counter) Counter {"},
		{name: "a Sendable function member of `_` is the slot's", body: `Println(pickSOp(lift(_.f), SOp(twice)))`, contains: "pickSOp(func(__p0 SOp) func(int) int {\n\t\treturn lift(__p0.f.Get())"},
		{name: "a member of `_` with no slot", body: "val f = lift(_.Inc())\n    Println(f(Counter(1)).n)", wantErr: "GALA-E0139"},
		{name: "a lambda over a type parameter the slot does not give", body: `Println(apply(both(_ * 3, (y) => y), 3))`, wantErr: "GALA-E0033"},
		{name: "a lambda with no slot", body: "val f = lift((x) => x * 3)\n    Println(f(1))", wantErr: "GALA-E0033"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newAliasExpectedTranspiler().Transpile(header+tt.body+"\n}\n", "")
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Contains(t, got, tt.contains)
		})
	}
}
