package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestVarImmutableType pins that a var written `Immutable[T]` holds the box
// itself: its initializer and an assignment to it are taken as they are, not
// unwrapped with `.Get()` into a var Go types `std.Immutable[T]` (#1660). A
// var whose type is inferred from a boxed val takes the value inside. The box
// is kept in a tuple assignment, into a var inferred from a box var, from a
// package-level val, into an `Immutable[T]` parameter or field, into a `var`
// field of that type, and into a package-level box var assigned before its
// declaration. A local val or `:=` name, a shadowing one too, and a
// package-level var inferred from a box var are that box too (#1686).
// A read of the var where its value is needed is that value,
// `w.Get()` (#1695): a value of another type it fills (`any`) holds the
// value, not the box.
func TestVarImmutableType(t *testing.T) {
	const header = `package main

val boxed = 4.5

func mk() Immutable[float64] = NewImmutable(0.5)

func main() {
    `
	const boxDecls = `
func show(b Immutable[float64]) string = s"${b.Get()}"

struct Held(b Immutable[float64])

struct Slot(var u Immutable[float64])

struct Ev(payload any)

func showAny[U any](b Immutable[U]) string = s"${b.Get()}"
`
	tests := []struct{ name, body, want, notWant string }{
		{"an initializer", "var v Immutable[float64] = mk()\n    Println(v.Get())", "var v std.Immutable[float64] = mk()", "mk().Get()"},
		{"an assignment", "var v Immutable[float64]\n    v = NewImmutable(2.0)\n    Println(v.Get())", "v = std.NewImmutable(2.0)", "NewImmutable(2.0).Get()"},
		{"an inferred var of a boxed val", "var x = boxed\n    x = x + 1\n    Println(x)", "var x = boxed.Get()", ""},
		{"a tuple assignment", "var a Immutable[float64]\n    var n = 0\n    a, n = mk(), 4\n    Println(a, n)", "a, n = mk(), 4", "mk().Get()"},
		{"a var inferred from a box var", "var w Immutable[float64] = mk()\n    var x = w\n    x = mk()\n    Println(x)", "x = mk()\n", "mk().Get()"},
		{"an initializer of a boxed val", "var u Immutable[float64] = boxed\n    Println(u)", "var u std.Immutable[float64] = boxed\n", "boxed.Get()"},
		{"an Immutable parameter", "var w Immutable[float64] = mk()\n    Println(show(w))", "show(w)", "NewImmutable[float64](w)"},
		{"a constructor field", "var w Immutable[float64] = mk()\n    Println(Held(w))", "Held{b: w}", "NewImmutable(w)"},
		{"a tuple element", "var w Immutable[float64] = mk()\n    val p = (w, 2)\n    Println(p)", "V1: w,", "NewImmutable(w)"},
		{"a generic Immutable parameter", "var w Immutable[float64] = mk()\n    Println(showAny(w))", "(w))", "NewImmutable["},
		{"a field of another type", "var w Immutable[float64] = mk()\n    Println(Ev(w))", "NewImmutable[any](w.Get())", ""},
		{"an arithmetic read", "var w Immutable[float64] = mk()\n    Println(w + 1)", "w.Get() + 1", ""},
		{"a read into a typed val", "var w Immutable[float64] = mk()\n    val y float64 = w\n    Println(y)", "var y float64 = w.Get()", ""},
		{"a binding inferred from a read", "var w Immutable[float64] = mk()\n    val c = w\n    Println(c * 2)", "c.Get() * 2", "var c = w.Get()"},
		{"a compound assignment", "var w Immutable[float64] = mk()\n    w += 2\n    Println(w)", "w = std.NewImmutable(w.Get() + 2)", "w += 2"},
		{"an increment", "var n Immutable[int] = NewImmutable(1)\n    n++\n    Println(n)", "n = std.NewImmutable(n.Get() + 1)", "n++"},
		{"a value of the element type", "val plain = 2.5\n    var u Immutable[float64] = plain\n    u = plain\n    Println(u)", "u = std.NewImmutable(plain)", "var u std.Immutable[float64] = plain\n"},
		{"a method of the box", "var w Immutable[float64] = mk()\n    Println(w.Get())", "fmt.Println(w.Get())", "w.Get().Get()"},
		{"a var field", "var s = Slot(mk())\n    s.u = mk()\n    Println(s.u)", "s.u = mk()", "mk().Get()"},
		{"a package var assigned before its declaration", "set()\n    Println(pv)\n}\n\nfunc set() {\n    pv = mk()\n}\n\nvar pv Immutable[float64] = mk()\n\nfunc unused() {", "pv = mk()", "mk().Get()"},
		{"a method of a generic box var", "Println(firstOf(1))\n}\n\nfunc firstOf[T any](x T) T {\n    var u Immutable[T] = NewImmutable(x)\n    u.Get()\n}\n\nfunc unused() {", "return u.Get()", ""},
		{"a val of a box var", "var w Immutable[float64] = mk()\n    val y = w\n    Println(show(y))", "show(y)", "NewImmutable[float64](y)"},
		{"a short declaration of a box var", "var w Immutable[float64] = mk()\n    y := w\n    Println(Held(y))", "Held{b: y}", "NewImmutable(y)"},
		{"a val shadowing the box var it reads", "var w Immutable[float64] = mk()\n    if true {\n        val w = w\n        Println(show(w))\n    }", "show(w)", "NewImmutable[float64](w)"},
		{"a short declaration shadowing the box var it reads", "var w Immutable[float64] = mk()\n    if true {\n        w := w\n        Println(show(w))\n    }", "show(w)", "NewImmutable[float64](w)"},
		{"a val of a later package box var is that box", "val k = late\n    Println(Held(k), k + 1)\n}\n\nvar late Immutable[float64] = mk()\n\nfunc unused() {", "Held{b: k}, k.Get()+1", "var k = late.Get()"},
		{"a package val of a later box var holds its value", "Println(pk + 1)\n}\n\nval pk = late\n\nvar late Immutable[float64] = mk()\n\nfunc unused() {", "pk.Get() + 1", "NewImmutable(late)"},
		{"an increment of a later package box var", "late++\n}\n\nvar late Immutable[float64] = mk()\n\nfunc unused() {", "late = std.NewImmutable(late.Get() + 1)", ""},
		{"a package var inferred from a later box var", "set()\n    Println(cp)\n}\n\nfunc set() {\n    cp = mk()\n}\n\nvar cp = late\n\nvar late Immutable[float64] = mk()\n\nfunc unused() {", "cp = mk()", "mk().Get()"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n"+boxDecls)
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			if tt.notWant != "" {
				assert.NotContains(t, out, tt.notWant)
			}
		})
	}
}
