package transformer_test

import (
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAddressOfImmutable checks that `&` of anything immutable is GALA-E0076 —
// a val, a parameter, a receiver, an immutable field, a field reached through
// a val, a var written Immutable[T] — and that the address of anything
// writable is a plain Go pointer.
func TestAddressOfImmutable(t *testing.T) {
	trans := newTranspiler()

	rejected := []struct {
		name  string
		input string
		msg   string
		hint  string
	}{
		{
			name: "val",
			input: `package main

func main() {
    val x = 1
    val p = &x
    Println(*p)
}`,
			msg:  "cannot take the address of x: x is a val",
			hint: "declare it `var x`",
		},
		{
			name: "var written Immutable[T]",
			input: `package main

func deref(p *int) int = *p

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(deref(&w))
}`,
			msg:  "cannot take the address of w: w holds its value immutably, in an Immutable[int], which has no addressable int",
			hint: "declare it `var w int`",
		},
		{
			name: "field of a var written Immutable[T]",
			input: `package main

struct P(var n int)

func deref(p *int) int = *p

func main() {
    var w Immutable[P] = NewImmutable(P(1))
    Println(deref(&w.n))
}`,
			msg:  "cannot take the address of w.n: w holds its value immutably, in an Immutable[P], which has no addressable P",
			hint: "declare it `var w P`",
		},
		{
			name: "var copied from a var written Immutable[T]",
			input: `package main

func deref(p *int) int = *p

func main() {
    var w Immutable[int] = NewImmutable(1)
    var x = w
    Println(deref(&x))
}`,
			msg:  "cannot take the address of x: x holds its value immutably, in an Immutable[int]",
			hint: "declare it `var x int`",
		},
		{
			name: "var written Immutable[T] given to a generic function's bare type parameter",
			input: `package main

func id[U any](u U) U = u

func main() {
    var w Immutable[int] = NewImmutable(1)
    val p = id(&w)
    Println(p != nil)
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "address of a var written Immutable[T] compared with a *int",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    var i = 1
    Println(&w == &i)
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "address of a var written Immutable[T] given to a function value of a *int",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    val read = (p *int) => *p
    Println(read(&w))
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "var written Immutable[T] given to an any parameter",
			input: `package main

import "fmt"

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(fmt.Sprint(&w))
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "var written Immutable[T] given to a *Immutable of another type",
			input: `package main

func peek(p *Immutable[string]) string = (*p).Get()

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(peek(&w))
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "var written Immutable[T] bound to a val",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    val p = &w
    Println(*p)
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "val holding a var written Immutable[T] given to a *Immutable[T] parameter",
			input: `package main

func peek(p *Immutable[int]) int = (*p).Get()

func main() {
    var w Immutable[int] = NewImmutable(1)
    val y = w
    Println(peek(&y))
}`,
			msg:  "cannot take the address of y: y is a val",
			hint: "declare it `var y`",
		},
		{
			name: "var written Immutable[T] given to a generic method's type parameter",
			input: `package main

struct Counter(k int)

func (c Counter) keep[U any](u U) U = u

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(Counter(1).keep(&w))
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "var written Immutable[T] given to a tail call's *int parameter",
			input: `package main

func loop(p *int, n int) int {
    var w Immutable[int] = NewImmutable(1)
    if n == 0 { 0 } else { loop(&w, n - 1) }
}

func main() {
    var x = 0
    Println(loop(&x, 2))
}`,
			msg:  "cannot take the address of w: w holds its value immutably",
			hint: "declare it `var w int`",
		},
		{
			name: "parenthesized var written Immutable[T]",
			input: `package main

func deref(p *int) int = *p

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(deref(&(w)))
}`,
			msg:  "w holds its value immutably, in an Immutable[int], which has no addressable int",
			hint: "declare it `var w int`",
		},
		{
			name: "package-level var written Immutable[T] declared later",
			input: `package main

func deref(p *string) string = *p

func main() {
    Println(deref(&name))
}

var name Immutable[string] = NewImmutable("a")`,
			msg:  "cannot take the address of name: name holds its value immutably, in an Immutable[string], which has no addressable string",
			hint: "declare it `var name string`",
		},
		{
			name: "package-level val",
			input: `package main

val Limit = 10

func main() {
    val p = &Limit
    Println(*p)
}`,
			msg: "cannot take the address of Limit: Limit is a val",
		},
		{
			name: "val passed to a Go function taking a pointer",
			input: `package main

import "math/big"

func main() {
    val x = big.NewInt(2)
    val y = *x
    val c = big.NewInt(0)
    c.Add(&y, &y)
    Println(c.String())
}`,
			msg: "cannot take the address of y: y is a val",
		},
		{
			name: "val passed where an interface is expected",
			input: `package main

struct Counter(var N int)

func (c *Counter) Notify(s string) {
    c.N = c.N + 1
}

type Notifier interface {
    Notify(s string)
}

func send(n Notifier) {
    n.Notify("x")
}

func main() {
    val c = Counter(0)
    send(&c)
}`,
			msg: "cannot take the address of c: c is a val",
		},
		{
			name: "field reached through a val",
			input: `package main

struct Obj(var n int)

func main() {
    val o = Obj(1)
    val p = &o.n
    Println(*p)
}`,
			msg:  "cannot take the address of o.n: it is reached through val o",
			hint: "declare it `var o`",
		},
		{
			name: "nested field reached through a val",
			input: `package main

struct Inner(var n int)
struct Outer(var in Inner)

func main() {
    val o = Outer(Inner(1))
    val p = &o.in.n
    Println(*p)
}`,
			msg: "cannot take the address of o.in.n: it is reached through val o",
		},
		{
			name: "immutable field",
			input: `package main

struct Obj(n int)

func main() {
    var o = Obj(1)
    val p = &o.n
    Println(*p)
}`,
			msg:  "cannot take the address of o.n: field n is immutable",
			hint: "declare the field `var n`",
		},
		{
			name: "parameter",
			input: `package main

func f(n int) int {
    val p = &n
    *p
}`,
			msg: "cannot take the address of n: parameter n is not declared `var`",
		},
		{
			name: "receiver",
			input: `package main

struct Obj(var n int)

func (o Obj) Addr() int {
    val p = &o
    p.n
}`,
			msg: "cannot take the address of o: receiver o is immutable",
		},
	}
	for _, tt := range rejected {
		t.Run("rejected/"+tt.name, func(t *testing.T) {
			_, err := trans.Transpile(tt.input, "")
			require.Error(t, err)
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, galaerr.CodeAddressOfImmutable, semErr.Code)
			assert.Contains(t, semErr.Msg, tt.msg)
			assert.Contains(t, semErr.Hint, tt.hint)
		})
	}

	accepted := []struct {
		name  string
		input string
		want  string
	}{
		{
			name: "box method called on the address of a var written Immutable[T]",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println((&w).Get())
}`,
			want: "(&w).Get()",
		},
		{
			name: "address of a var written Immutable[T] compared with a *Immutable[T]",
			input: `package main

func same(q *Immutable[int]) bool {
    var w Immutable[int] = NewImmutable(1)
    &w == q
}

func main() {
    Println(same(nil))
}`,
			want: "&w == q",
		},
		{
			name: "address of a var written Immutable[T] given to a function value",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    val read = (p *Immutable[int]) => (*p).Get()
    Println(read(&w))
}`,
			want: "read(&w)",
		},
		{
			name: "address of a var written Immutable[T] given to a function value of a named pointer type",
			input: `package main

type BoxRef *Immutable[int]

func main() {
    var w Immutable[int] = NewImmutable(1)
    val read = (p BoxRef) => 7
    Println(read(&w))
}`,
			want: "read(&w)",
		},
		{
			name: "addresses of vars written Immutable[T] given to a variadic function value",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    val count = (ps ...*Immutable[int]) => ps.Size()
    Println(count(&w, &w))
}`,
			want: "count(&w, &w)",
		},
		{
			name: "address of a var written Immutable[T] given to a partial function",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    val pick = { case p: *Immutable[int] => (*p).Get() }
    Println(pick(&w))
}`,
			want: "std.Some[int]{}.Apply((*p).Get())",
		},
		{
			name: "var written Immutable[T] given to a *Immutable[T] parameter",
			input: `package main

func peek(p *Immutable[int]) int = (*p).Get()

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(peek(&w))
}`,
			want: "peek(&w)",
		},
		{
			name: "var written Immutable[T] given to a Ptr[Immutable[T]] parameter",
			input: `package main

func peek(p Ptr[Immutable[int]]) int = (*p).Get()

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(peek(&w))
}`,
			want: "peek(&w)",
		},
		{
			name: "var written Immutable[T] given to a generic *Immutable[T] parameter",
			input: `package main

func peek[T any](p *Immutable[T]) T = (*p).Get()

func main() {
    var w Immutable[int] = NewImmutable(1)
    val n = peek(&w)
    Println(n + 1)
}`,
			want: "peek(&w)",
		},
		{
			name: "var written Immutable[T] typing a generic result through *Immutable[T]",
			input: `package main

func wrap[T any](p *Immutable[T]) Option[T] = Some((*p).Get())

func main() {
    var w Immutable[int] = NewImmutable(1)
    val o = wrap(&w)
    Println(o.GetOrElse(0) + 1)
}`,
			want: "wrap(&w)",
		},
		{
			name: "var copied from a var written Immutable[T] given to a *Immutable[T] parameter",
			input: `package main

func peek(p *Immutable[int]) int = (*p).Get()

func main() {
    var w Immutable[int] = NewImmutable(1)
    var x = w
    Println(peek(&x))
}`,
			want: "peek(&x)",
		},
		{
			name: "var written Immutable[T] given to a generic *Immutable[T] inside a function generic over T",
			input: `package main

func peek[T any](p *Immutable[T]) T = (*p).Get()

func run[T any](x T) {
    var w Immutable[int] = NewImmutable(1)
    Println(peek(&w))
}

func main() {
    run("a")
}`,
			want: "peek(&w)",
		},
		{
			name: "var written Immutable[T] given to a generic method of a receiver spelled like its type parameter",
			input: `package main

struct Cell[T any](v T)

func (c Cell[T]) peek[U any](p *Immutable[U]) U = (*p).Get()

func f[U any](c Cell[U]) int {
    var w Immutable[int] = NewImmutable(1)
    c.peek(&w)
}

func main() {
    Println(f(Cell("a")))
}`,
			want: "Cell_peek(c, &w)",
		},
		{
			name: "var written Immutable[T] given to several *Immutable[T] vars at once",
			input: `package main

func main() {
    var w Immutable[int] = NewImmutable(1)
    var x Immutable[int] = NewImmutable(2)
    var a, b *Immutable[int] = &w, &x
    a, b = &x, &w
    Println((*a).Get(), (*b).Get())
}`,
			want: "a, b = &x, &w",
		},
		{
			name: "var written Immutable[T] returned as *Immutable[T]",
			input: `package main

func box() *Immutable[int] {
    var w Immutable[int] = NewImmutable(3)
    return &w
}

func main() {
    Println((*box()).Get())
}`,
			want: "return &w",
		},
		{
			name: "var written Immutable[T] given to a *Immutable[T] field and var",
			input: `package main

struct Holder(var p *Immutable[int])

func main() {
    var w Immutable[int] = NewImmutable(1)
    var h = Holder(&w)
    var q *Immutable[int] = &w
    h.p = q
    Println((*h.p).Get(), (*q).Get())
}`,
			want: "var q *std.Immutable[int] = &w",
		},
		{
			name: "var written Immutable[T] given to a tail call's *Immutable[T] parameter",
			input: `package main

func loop(p *Immutable[int], n int) int {
    var w Immutable[int] = NewImmutable(n)
    if n == 0 { (*p).Get() } else { loop(&w, n - 1) }
}

func main() {
    var x Immutable[int] = NewImmutable(7)
    Println(loop(&x, 2))
}`,
			want: "return loop(&w, n-1)",
		},
		{
			name: "var written Immutable[T] lent to an inout Immutable[T] parameter",
			input: `package main

func show(inout c Immutable[int]) string = s"${c.Get()}"

func main() {
    var w Immutable[int] = NewImmutable(1)
    Println(show(&w))
}`,
			want: "show(&w)",
		},
		{
			name: "package-level var written Immutable[T] declared later given to a *Immutable[T] parameter",
			input: `package main

func peek(p *Immutable[int]) int = (*p).Get()

func main() {
    Println(peek(&late))
}

var late Immutable[int] = NewImmutable(7)`,
			want: "peek(&late)",
		},
		{
			name: "field of the pointee in a var written Immutable[*T]",
			input: `package main

struct P(var n int)

func deref(p *int) int = *p

func main() {
    var w Immutable[*P] = NewImmutable(&P(1))
    Println(deref(&w.n))
}`,
			want: "deref(&w.Get().n)",
		},
		{
			name: "var",
			input: `package main

func main() {
    var x = 1
    val p = &x
    *p = 2
    Println(x)
}`,
			want: "var p = &x",
		},
		{
			name: "composite literal",
			input: `package main

struct Obj(var n int)

func main() {
    val p = &Obj(1)
    Println(p.n)
}`,
			want: "var p = &Obj{n: 1}",
		},
		{
			name: "var field of a var",
			input: `package main

struct Obj(var n int)

func main() {
    var o = Obj(1)
    val p = &o.n
    *p = 2
    Println(o.n)
}`,
			want: "var p = &o.n",
		},
		{
			name: "field of the pointee of a val",
			input: `package main

struct Obj(var n int)

func main() {
    var o = Obj(1)
    val ptr = &o
    val p = &ptr.n
    *p = 2
    Println(o.n)
}`,
			want: "var p = &ptr.n",
		},
		{
			name: "field of a pointer receiver",
			input: `package main

struct Obj(var n int)

func (o *Obj) Field() int {
    val p = &o.n
    *p = 3
    o.n
}`,
			want: "&o.n",
		},
	}
	for _, tt := range accepted {
		t.Run("accepted/"+tt.name, func(t *testing.T) {
			got, err := trans.Transpile(tt.input, "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

// TestFieldWriteThroughVal checks that writing a field reached through a val
// is a GALA error, while a field of a var, of a pointee or of a parameter
// stays writable.
func TestFieldWriteThroughVal(t *testing.T) {
	trans := newTranspiler()
	const decls = `package main

struct Inner(var n int)
struct Outer(var in Inner)
struct Obj(var n int)

`
	rejected := []struct {
		name string
		body string
		msg  string
	}{
		{"assignment", "func main() {\n    val o = Obj(1)\n    o.n = 5\n}", "cannot assign to o.n: it is reached through val o"},
		{"compound assignment", "func main() {\n    val o = Obj(1)\n    o.n += 5\n}", "cannot assign to o.n: it is reached through val o"},
		{"increment", "func main() {\n    val o = Obj(1)\n    o.n++\n}", "cannot increment/decrement o.n: it is reached through val o"},
		{"nested field", "func main() {\n    val o = Outer(Inner(1))\n    o.in.n = 2\n}", "cannot assign to o.in.n: it is reached through val o"},
	}
	for _, tt := range rejected {
		t.Run("rejected/"+tt.name, func(t *testing.T) {
			_, err := trans.Transpile(decls+tt.body, "")
			requireSemanticError(t, err, tt.msg, "declare it `var o`")
		})
	}

	accepted := []struct {
		name string
		body string
	}{
		{"var", "func main() {\n    var o = Obj(1)\n    o.n = 5\n    o.n++\n    Println(o.n)\n}"},
		{"nested var", "func main() {\n    var o = Outer(Inner(1))\n    o.in.n = 2\n    Println(o.in.n)\n}"},
		{"pointee of a val", "func main() {\n    var o = Obj(1)\n    val p = &o\n    p.n = 5\n    Println(o.n)\n}"},
		{"value parameter", "func f(o Obj) int {\n    o.n = 5\n    o.n\n}"},
		{"pointer receiver", "func (o *Obj) Set(v int) {\n    o.n = v\n}"},
	}
	for _, tt := range accepted {
		t.Run("accepted/"+tt.name, func(t *testing.T) {
			_, err := trans.Transpile(decls+tt.body, "")
			require.NoError(t, err)
		})
	}
}

// TestReceiverAddressHint checks that the hint for `&recv` names the
// receiver's type, and says a pointer receiver already is the pointer.
func TestReceiverAddressHint(t *testing.T) {
	trans := newTranspiler()
	const decl = "package main\n\nstruct Obj(var n int)\n\n"

	_, err := trans.Transpile(decl+"func (o Obj) F() int {\n    val p = &o\n    p.n\n}\n", "")
	requireSemanticError(t, err, "cannot take the address of o: receiver o is immutable", "declare a pointer receiver (o *Obj)")

	_, err = trans.Transpile(decl+"func (o *Obj) F() int {\n    val pp = &o\n    (*pp).n\n}\n", "")
	requireSemanticError(t, err, "cannot take the address of o: receiver o is immutable", "o is already a pointer; pass o itself")
}
