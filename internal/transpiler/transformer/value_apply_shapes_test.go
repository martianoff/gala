package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestValueCalledThroughApply pins the call of a value whose type has an
// Apply, in every shape the value can take: it is lowered as `v.Apply(...)`
// written out is. A val's non-generic Apply used to leave a lambda argument
// untyped (GALA-E0033, #1279); a struct field or a call's result was called
// as a function Go does not have (#1280); type arguments for a value's
// generic Apply indexed the value (#1286); and a type whose no-parameter
// Apply is generic was called as a Go method it does not have (#1306).
func TestValueCalledThroughApply(t *testing.T) {
	const decls = `package main

struct Plain(n int)

func (p Plain) Apply(f func(int) int) int = f(p.n)

struct Add(n int)

func (a Add) Apply(x int) int = a.n + x

struct Show()

func (s Show) Apply[A any](a A) string = s"<$a>"

struct Missing()

func (m Missing) Apply[A any]() Option[A] = None[A]()

struct Holder(p Plain, var a Add, s Show)

struct Empty(tag int)

func (e Empty) Apply[A any]() Option[A] = None[A]()

struct Keeper(m Empty)

func makeAdd(n int) Add = Add(n)

struct Tick(n int)

func (k Tick) Apply() int = k.n

func makeTick() Tick = Tick(5)

struct Count(sep string)

func (c Count) Apply(parts ...string) int = parts.Size()

struct Inc(n int)

func (i Inc) Apply(x int = 1) int = i.n + x

func makeShow() Show = Show()

func main() {
`
	for _, tc := range []struct {
		name, body string
		want       []string
	}{
		{"a lambda argument to a val's Apply", `val p = Plain(1)
    Println(p((x) => x + 1))`, []string{`p.Apply(func(x int) int`}},
		{"a lambda passed by name to a val's Apply", `val p = Plain(1)
    Println(p(f = (x) => x + 1))`, []string{`p.Apply(func(x int) int`}},
		{"a lambda argument to a construction's Apply", `Println(Plain(2)((x) => x * 2))`, []string{`.Apply(func(x int) int`}},
		{"a val field", `val h = Holder(Plain(1), Add(2), Show())
    Println(h.p((x) => x))`, []string{`h.p.Get().Apply(func(x int) int`}},
		{"a var field", `val h = Holder(Plain(1), Add(2), Show())
    Println(h.a(3))`, []string{`h.a.Apply(3)`}},
		{"a field whose Apply is generic", `val h = Holder(Plain(1), Add(2), Show())
    Println(h.s(3))`, []string{`Show_Apply(h.s.Get(), 3)`}},
		{"a call's result", `Println(makeAdd(1)(2))`, []string{`makeAdd(1).Apply(2)`}},
		{"a call's result whose Apply is generic", `Println(makeShow()("x"))`, []string{`Show_Apply(makeShow(), "x")`}},
		{"type arguments for a val's generic Apply", `val s = Show()
    Println(s[int64](3))`, []string{`Show_Apply[int64](s, 3)`}},
		{"type arguments for a field's generic Apply", `val h = Holder(Plain(1), Add(2), Show())
    Println(h.s[int64](3))`, []string{`Show_Apply[int64](h.s.Get(), 3)`}},
		{"type arguments for a field's no-parameter generic Apply", `val k = Keeper(Empty(1))
    Println(k.m[int]())`, []string{`Empty_Apply[int](k.m.Get())`}},
		{"a call's result with no arguments", `Println(makeTick()())`, []string{`makeTick().Apply()`}},
		{"a val with no arguments for an Apply whose parameters all have defaults", `val i = Inc(1)
    Println(i())`, []string{`i.Apply(1)`}},
		{"a val with no arguments for an Apply whose only parameter is variadic", `val n = Count(",")
    Println(n())`, []string{`n.Apply()`}},
		{"a no-parameter generic Apply of a companion called with no arguments", `val n Option[int] = Missing()
    Println(n)`, []string{`Missing_Apply[int](Missing{})`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := transpileBareVariant(t, decls+"    "+tc.body+"\n}\n")
			require.NoError(t, err)
			for _, w := range tc.want {
				require.Contains(t, out, w)
			}
		})
	}

	// A method is called as one, not through the Apply of what it returns.
	out, err := transpileBareVariant(t, `package main

struct Add(n int)

func (a Add) Apply(x int) int = a.n + x

struct Box(n int)

func (b Box) Next(x int) Add = Add(b.n + x)

func main() {
    val b = Box(1)
    Println(b.Next(2)(3))
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "b.Next(2).Apply(3)")

	// The slot binds both a generic companion's type parameter and its
	// generic no-parameter Apply's own.
	out, err = transpileBareVariant(t, `package main

struct Pick[T any]()

func (p Pick[T]) Apply[A any]() Tuple[Option[T], Option[A]] = (None[T](), None[A]())

func main() {
    val x Tuple[Option[int], Option[string]] = Pick()
    Println(x)
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "Pick_Apply[string, int](Pick[int]{})")

	// Type arguments go to a generic Apply of a block-form struct with no
	// fields, and of a companion whose type takes none.
	out, err = transpileBareVariant(t, `package main

type Tag struct {}

func (g Tag) Apply[A any](a A) string = s"#$a"

struct Missing()

func (m Missing) Apply[A any]() Option[A] = None[A]()

func main() {
    val g = Tag{}
    Println(g[int64](3), Missing[int]())
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "Tag_Apply[int64](g, 3)")
	require.Contains(t, out, "Missing_Apply[int](Missing{})")

	// A misplaced spread names the value's type, through a call's result too.
	_, err = transpileBareVariant(t, `package main

import "martianoff/gala/go_interop"

struct Join()

func (j Join) Apply(parts ...string) int = parts.Size()

func mk() Join = Join()

func main() {
    Println(mk()("a", go_interop.SliceOf("b")...))
}
`)
	require.ErrorContains(t, err, `a spread argument must be the only argument of variadic parameter "parts" of Join.Apply`)

	// A function value held in a field, or returned by a call, is called as
	// the function it is.
	out, err = transpileBareVariant(t, `package main

struct Has(f func(int) int)

func mk() func(int) int = (x) => x + 1

func main() {
    val h = Has(mk())
    Println(mk()(3), h.f(4))
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "mk()(3)")
	require.Contains(t, out, "h.f.Get()(4)")

	// A field typed by its struct's type parameter is called through the
	// Apply of the type the receiver gives it.
	out, err = transpileBareVariant(t, `package main

struct Plain(n int)

func (p Plain) Apply(f func(int) int) int = f(p.n)

struct Box[T any](var v T)

func main() {
    val b = Box[Plain](Plain(1))
    Println(b.v((x) => x + 1))
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "b.v.Apply(func(x int) int")

	// A pointer-receiver Apply of a field of a call's result, or of a call's
	// result, is called on an addressed copy, as `recv.Apply(...)` written
	// out is (#1389); one that can change its receiver is GALA-E0110.
	const counter = `package main

struct Counter(var n int)

func (c *Counter) Apply(x int) int = c.n + x

struct Box(var h Counter)

func mkBox() Box = Box(Counter(1))

func mkCounter() Counter = Counter(1)

func main() {
`
	out, err = transpileBareVariant(t, counter+"    Println(mkBox().h(3), mkCounter()(3), mkBox().h.Apply(3))\n}\n")
	require.NoError(t, err)
	require.Equal(t, 2, strings.Count(out, "std.AddrOfCopy(mkBox().h).Apply(3)"))
	require.Contains(t, out, "std.AddrOfCopy(mkCounter()).Apply(3)")
	// So is one called with no arguments, its defaults filled.
	out, err = transpileBareVariant(t, `package main

struct Counter(var n int)

func (c *Counter) Apply(x int = 5) int = c.n + x

func mkCounter() Counter = Counter(1)

struct Box(var h Counter)

func mkBox() Box = Box(Counter(1))

struct Wrap[T any](var v T)

func mkWrap() Wrap[Counter] = Wrap(Counter(1))

func main() {
    Println(mkCounter()(), mkBox().h(), mkWrap().v(3))
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "std.AddrOfCopy(mkCounter()).Apply(5)")
	require.Contains(t, out, "std.AddrOfCopy(mkBox().h).Apply(5)")
	require.Contains(t, out, "std.AddrOfCopy(mkWrap().v).Apply(3)")

	// A lambda argument still takes Apply's parameter type through the copy.
	out, err = transpileBareVariant(t, `package main

struct Gen[T any](var v T)

func (g *Gen[T]) Apply(f func(T) T) T = f(g.v)

func mk() Gen[int] = Gen(1)

struct Shelf(var g Gen[int])

func main() {
    Println(mk()((x) => x + 1), Shelf(mk()).g((x) => x * 2))
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "std.AddrOfCopy(mk()).Apply(func(x int) int")
	require.Contains(t, out, ".g).Apply(func(x int) int")
	mutating := strings.Replace(counter, "= c.n + x", "{\n    c.n = c.n + x\n    c.n\n}", 1)
	_, err = transpileBareVariant(t, mutating+"    Println(mkCounter()(3))\n}\n")
	require.ErrorContains(t, err, "GALA-E0110")
	// A field reached through a val is the val's, which no Apply may change,
	// as `b.h.Apply(3)` written out may not.
	_, err = transpileBareVariant(t, mutating+"    val b = mkBox()\n    Println(b.h(3))\n}\n")
	require.ErrorContains(t, err, "GALA-E0110")

	// A val, a package-level val and a construction called through a
	// pointer-receiver Apply follow the written-out `v.Apply(...)` rules too
	// (#1398): an addressed copy for one that only reads its receiver,
	// GALA-E0110 for one that changes it; a var is called in place.
	out, err = transpileBareVariant(t, `package main

struct Counter(var n int)

func (c *Counter) Apply(x int) int = c.n + x

val pc = Counter(2)

func main() {
    val c = Counter(1)
    var v = Counter(3)
    Println(c(3), pc(1), Counter(5)(3), v(4))
}
`)
	require.NoError(t, err)
	for _, w := range []string{"std.AddrOfCopy(c).Apply(3)", "std.AddrOfCopy(pc.Get()).Apply(1)", "std.AddrOfCopy(Counter{n: 5}).Apply(3)", "v.Apply(4)"} {
		require.Contains(t, out, w)
	}
	_, err = transpileBareVariant(t, mutating+"    val b = Counter(1)\n    Println(b(3))\n}\n")
	require.ErrorContains(t, err, "GALA-E0110")

	// An inout place is not lent to an Apply that may keep its address, as
	// with `k.Apply(1)` written out (GALA-E0113).
	for _, use := range []string{
		"func lend(inout k Keeper) = Println(k(1).n)\n\nfunc main() {\n    var k = Keeper(1)\n    lend(&k)\n}\n",
		"func lend(inout h Hold) = Println(h.k(1).n)\n\nfunc main() {\n    var h = Hold(Keeper(1))\n    lend(&h)\n}\n",
	} {
		_, err = transpileBareVariant(t, `package main

struct Keeper(var n int)

func (k Ptr[Keeper]) Apply(x int) Ptr[Keeper] = k

struct Hold(var k Keeper)

`+use)
		require.ErrorContains(t, err, "GALA-E0113", use)
	}
	// A val that must not be copied is GALA-E0053, as `g.Apply(1)` is.
	_, err = transpileBareVariant(t, `package main

import "sync"

struct Guarded(var mu sync.Mutex, var n int)

func (g *Guarded) Apply(x int) int = g.n + x

func main() {
    val g = Guarded(sync.Mutex{}, 1)
    Println(g(1))
}
`)
	require.ErrorContains(t, err, "GALA-E0053")

	// A pointer is called through the Apply of the type it points to, as
	// `p.Apply(...)` written out is; one that may be nil fills no Ptr
	// receiver (GALA-E0080, #1445).
	out, err = transpileBareVariant(t, `package main

struct Node(var v int)

func (n *Node) Apply(x int) int = n.v + x

struct Plain(var v int)

func (n Plain) Apply(x int) int = n.v + x

struct Hold(var p *Node, var q *Plain)

func ptrOf(n Node) *Node {
    var c = n
    &c
}

func main() {
    var n = Node(1)
    var m = Plain(2)
    val h = Hold(&n, &m)
    val r = &n
    Println(h.p(1), h.q(3), r(5), ptrOf(Node(7))(1))
}
`)
	require.NoError(t, err)
	for _, w := range []string{"h.p.Apply(1)", "h.q.Apply(3)", "r.Apply(5)", "ptrOf(Node{v: 7}).Apply(1)"} {
		require.Contains(t, out, w)
	}
	// Through a generic struct's field typed by a pointer to its type
	// parameter.
	out, err = transpileBareVariant(t, `package main

struct Node(var v int)

func (n *Node) Apply(x int) int = n.v + x

struct Box[T any](var p *T)

func main() {
    var n = Node(1)
    val b = Box[Node](&n)
    Println(b.p(3))
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "b.p.Apply(3)")

	// Through a pointer alias too (#1461), as `w.Apply(...)` written out.
	out, err = transpileBareVariant(t, `package main

struct Node(var v int)

func (n *Node) Apply(x int = 4) int = n.v + x

struct Gen(var v int)

func (g *Gen) Apply[U any](u U) U = u

type NodeRef *Node

type GenRef *Gen

type PtrOf[T any] *T

struct Hold(var r NodeRef)

struct Box[T any](var v T)

func main() {
    var n = Node(1)
    val w NodeRef = &n
    val h = Hold(&n)
    var g = Gen(1)
    val gr GenRef = &g
    val b = Box[NodeRef](&n)
    val pw PtrOf[Node] = &n
    Println(w(2), w(), h.r(3), gr("x"), b.v(5), pw(6))
}
`)
	require.NoError(t, err)
	for _, want := range []string{"w.Apply(2)", "w.Apply(4)", "h.r.Apply(3)", `Gen_Apply(gr, "x")`, "b.v.Apply(5)", "pw.Apply(6)"} {
		require.Contains(t, out, want)
	}

	for _, call := range []string{"Hold(mk()).p(1)", "r(1)", "mk()(1)", "z()", "Box[Node](mk()).p(1)", "Gen(mkG()).g[int]()", "wr(1)"} {
		_, err = transpileBareVariant(t, `package main

struct Node(var v int)

func (n Ptr[Node]) Apply(x int) int = n.v + x

struct Zero(var v int)

func (z Ptr[Zero]) Apply() int = z.v

struct Hold(var p *Node)

struct Box[T any](var p *T)

struct G(var v int)

func (g Ptr[G]) Apply[A any]() Option[A] = None[A]()

struct Gen(var g *G)

func mkG() *G = nil

type NodeRef *Node

func mk() *Node = nil

func mkZero() *Zero = nil

func main() {
    val r = mk()
    val z = mkZero()
    val wr NodeRef = mk()
    Println(`+call+`)
}
`)
		require.ErrorContains(t, err, "GALA-E0080", call)
	}

	// So do they with no arguments.
	out, err = transpileBareVariant(t, `package main

struct Tick(var n int)

func (t *Tick) Apply() int = t.n

func lend(inout t Tick) int = t()

func main() {
    val a = Tick(1)
    var b = Tick(2)
    Println(a(), Tick(3)(), lend(&b))
}
`)
	require.NoError(t, err)
	for _, w := range []string{"std.AddrOfCopy(a).Apply()", "std.AddrOfCopy(Tick{n: 3}).Apply()", "(*t).Apply()"} {
		require.Contains(t, out, w)
	}
	_, err = transpileBareVariant(t, `package main

struct Keeper(var n int)

func (k Ptr[Keeper]) Apply() Ptr[Keeper] = k

func lend(inout k Keeper) = Println(k().n)

func main() {
    var k = Keeper(1)
    lend(&k)
}
`)
	require.ErrorContains(t, err, "GALA-E0113")

	// One that only reads its receiver is called on the place.
	out, err = transpileBareVariant(t, `package main

struct Plain(var n int)

func (p Plain) Apply(x int) int = p.n + x

func lend(inout p Plain) = Println(p(1))

func main() {
    var p = Plain(1)
    lend(&p)
}
`)
	require.NoError(t, err)
	require.Contains(t, out, "(*p).Apply(1)")

	// A misplaced spread names the field's type too.
	_, err = transpileBareVariant(t, `package main

import "martianoff/gala/go_interop"

struct Join()

func (j Join) Apply(parts ...string) int = parts.Size()

struct Box(var j Join)

func main() {
    val b = Box(Join())
    Println(b.j("a", go_interop.SliceOf("b")...))
}
`)
	require.ErrorContains(t, err, `a spread argument must be the only argument of variadic parameter "parts" of Join.Apply`)

	// Another package's struct field is called through its own type's
	// Apply, not a same-named type's of this package.
	files := map[string]string{
		"go.mod":   "module example.com/fields\n\ngo 1.25\n",
		"gala.mod": "module example.com/fields\n",
		"lib/lib.gala": `package lib

struct Plain(n int)

func (p Plain) Apply(f func(int) int) int = f(p.n)

struct Holder(var P Plain, Q Plain, var R *Plain)
`,
		"main.gala": `package main

import "example.com/fields/lib"

struct Plain(s string)

func (p Plain) Apply(x string) string = p.s + x

func main() {
    var p = lib.Plain(3)
    val h = lib.Holder(lib.Plain(1), lib.Plain(2), &p)
    Println(h.P((x) => x + 1), h.Q((x) => x * 2), h.R((x) => x - 1), Plain("a")("b"))
}
`,
	}
	out, err = transpileInModule(t, files, "main.gala")
	require.NoError(t, err)
	require.Contains(t, out, "h.P.Apply(func(x int) int")
	require.Contains(t, out, "h.Q.Get().Apply(func(x int) int")
	require.Contains(t, out, "h.R.Apply(func(x int) int")

	// A pointer alias of a library package, and an alias of it, called in
	// that package.
	libFiles := map[string]string{
		"go.mod":   "module example.com/aliases\n\ngo 1.25\n",
		"gala.mod": "module example.com/aliases\n",
		"lib/lib.gala": `package lib

struct Node(var v int)

func (n *Node) Apply(x int) int = n.v + x

type NodeRef *Node

type Again NodeRef

func Use(w NodeRef, a Again) int = w(2) + a(3)
`,
		"main.gala": `package main

import "example.com/aliases/lib"

func main() {
    var n = lib.Node(1)
    Println(lib.Use(&n, &n))
}
`,
	}
	out, err = transpileInModule(t, libFiles, "lib/lib.gala")
	require.NoError(t, err)
	require.Contains(t, out, "w.Apply(2)")
	require.Contains(t, out, "a.Apply(3)")

	// Another package's pointer alias, as a field of its struct and as a
	// val's type, is read in that package: its target's `Node` is lib's, not
	// this package's same-named one (#1469).
	foreignFiles := map[string]string{
		"go.mod":   "module example.com/foreign\n\ngo 1.25\n",
		"gala.mod": "module example.com/foreign\n",
		"lib/lib.gala": `package lib

struct Node(var V int)

func (n *Node) Apply(f func(int) int) int = f(n.V)

type NodeRef *Node

struct Hold(var R NodeRef)
`,
		"main.gala": `package main

import "example.com/foreign/lib"

struct Node(var s string)

func (n *Node) Apply(x string) string = n.s + x

func main() {
    var n = lib.Node(1)
    val h = lib.Hold(&n)
    val w lib.NodeRef = &n
    Println(h.R((x) => x + 1), w((x) => x * 2))
}
`,
	}
	out, err = transpileInModule(t, foreignFiles, "main.gala")
	require.NoError(t, err)
	require.Contains(t, out, "h.R.Apply(func(x int) int")
	require.Contains(t, out, "w.Apply(func(x int) int")
}

// Another package's pointer alias whose target is generic, or names a type of
// a package it imports, is called through the Apply of the type it points to:
// its target is spelled from here, qualified with the packages it names, and
// the alias's type arguments substituted (#1469).
func TestForeignPointerAliasApply(t *testing.T) {
	// inModule adds the module files every case shares.
	inModule := func(files map[string]string) map[string]string {
		files["go.mod"] = "module example.com/foreignalias\n\ngo 1.25\n"
		files["gala.mod"] = "module example.com/foreignalias\n"
		return files
	}
	const box = "struct Box[T any](var V T)\n\nfunc (b *Box[T]) Apply(x int) int = x + 1\n"
	tests := []struct {
		name, lib, decl, use string
		also                 []string // further calls through Apply
	}{
		{
			name: "a generic alias",
			lib:  box + "\ntype BoxRef[T any] *Box[T]\n\nstruct Hold(var R BoxRef[int])\n",
			decl: "var b = lib.Box[int](V = 1)\n    val h = lib.Hold(R = &b)",
			use:  "h.R(3)",
		},
		{
			name: "an alias of a generic type's instance",
			lib:  box + "\ntype BoxRef *Box[int]\n\nstruct Hold(var R BoxRef)\n",
			decl: "var b = lib.Box[int](V = 1)\n    val h = lib.Hold(R = &b)",
			use:  "h.R(3)",
		},
		{
			name: "a generic alias over the struct's type parameter",
			lib:  box + "\ntype BoxRef[T any] *Box[T]\n\nstruct Hold[T any](var R BoxRef[T])\n",
			decl: "var b = lib.Box[int](V = 1)\n    val h = lib.Hold[int](R = &b)",
			use:  "h.R(3)",
		},
		{
			name: "a val of a generic alias",
			lib:  box + "\ntype BoxRef[T any] *Box[T]\n",
			decl: "var b = lib.Box[int](V = 1)\n    val h lib.BoxRef[int] = &b",
			use:  "h(3)",
		},
		{
			// The alias's element is the struct's type parameter, which the
			// receiver's type argument names.
			name: "a generic alias of a pointer to the struct's type parameter",
			lib:  "type Ref[T any] *T\n\nstruct Hold[T any](var R Ref[T])\n",
			decl: "var b = o.Node(V = 1)\n    val h = lib.Hold[o.Node](R = &b)",
			use:  "h.R(3)",
		},
		{
			name: "a chain of generic aliases to the struct's type parameter",
			lib:  "type B[T any] *T\n\ntype A[T any] B[T]\n\nstruct Hold[T any](var R A[T])\n",
			decl: "var b = o.Node(V = 1)\n    val h = lib.Hold[o.Node](R = &b)",
			use:  "h.R(3)",
		},
		{
			// A name the alias declares is lib's type, though a type
			// parameter of the struct shares it.
			name: "an alias of a type named like the struct's type parameter",
			lib:  "struct T(var V int)\n\nfunc (t *T) Apply(x int) int = t.V + x\n\ntype TRef *T\n\nstruct Hold[T any](var R TRef)\n",
			decl: "var b = lib.T(V = 1)\n    val h = lib.Hold[string](R = &b)",
			use:  "h.R(3)",
		},
		{
			// lib's T, which the chain names, is no type parameter of Hold.
			name: "a chain naming a type like the struct's type parameter",
			lib: "struct T(var V int)\n\nfunc (t *T) Apply(x int) int = t.V + x\n\ntype B[U any] *U\n\ntype A[X any] B[T]\n\n" +
				"struct Hold[T any](var R A[T])\n",
			decl: "var b = lib.T(V = 1)\n    val h = lib.Hold[string](R = &b)",
			use:  "h.R(3)",
		},
		{
			// o.Node is no type parameter of the alias, though one shares its
			// name.
			name: "a generic alias naming another package's type like its parameter",
			lib:  "import other \"example.com/foreignalias/o\"\n\ntype Ref[Node any] *other.Node\n\nstruct Hold(var R Ref[string])\n",
			decl: "var b = o.Node(V = 1)\n    val h = lib.Hold(R = &b)",
			use:  "h.R(3)",
		},
		{
			name: "a generic alias over a slice, a map and a func",
			lib: box + "\ntype BoxRef[T any] *Box[T]\n\n" +
				"struct Hold(var R BoxRef[[]int], var M BoxRef[map[string]Node], var F BoxRef[func(Node) int])\n\nstruct Node(var V int)\n",
			decl: "val h = lib.Hold(R = nil, M = nil, F = nil)\n    Println(h.M(1), h.F(2))",
			use:  "h.R(3)",
			also: []string{"h.M.Apply(1)", "h.F.Apply(2)"},
		},
		{
			name: "an alias naming a type of a package it imports",
			lib:  "import other \"example.com/foreignalias/o\"\n\ntype P *other.Node\n\nstruct Hold(var R P)\n",
			decl: "var b = o.Node(V = 1)\n    val h = lib.Hold(R = &b)",
			use:  "h.R(3)",
		},
		{
			// The identity alias is the receiver's type argument, a pointer.
			name: "an identity alias over the struct's type parameter",
			lib:  "type Id[U any] U\n\nstruct Hold[T any](var R Id[T])\n",
			decl: "var b = o.Node(V = 1)\n    val h = lib.Hold[*o.Node](R = &b)",
			use:  "h.R(3)",
		},
		{
			name: "a val of a chain of generic aliases",
			lib:  box + "\ntype B[T any] *Box[T]\n\ntype A[T any] B[T]\n",
			decl: "var b = lib.Box[int](V = 1)\n    val h lib.A[int] = &b",
			use:  "h(3)",
		},
		{
			// The identity alias gives the argument as lib spells it.
			name: "a chain whose later link is an identity alias",
			lib: "import other \"example.com/foreignalias/o\"\n\ntype Id[U any] U\n\ntype A[T any] Id[T]\n\n" +
				"type NodeRef *other.Node\n\nstruct Hold(var R A[NodeRef])\n",
			decl: "var b = o.Node(V = 1)\n    val h = lib.Hold(R = &b)",
			use:  "h.R(3)",
		},
		{
			// The identity alias ends at a type whose Apply takes the value
			// (#1533).
			name: "an identity alias of a type with a value Apply",
			lib: "struct Box(var V int)\n\nfunc (b Box) Apply(x int) int = b.V + x\n\ntype Id[U any] U\n\n" +
				"struct Hold(var R Id[Box])\n",
			decl: "val h = lib.Hold(R = lib.Box(V = 1))",
			use:  "h.R(3)",
		},
		{
			// The type argument this file writes is read where lib's alias
			// gives it on.
			name: "a val of a chain whose later link is an identity alias",
			lib:  "type Id[U any] U\n\ntype A[T any] Id[T]\n",
			decl: "var b = o.Node(V = 1)\n    val h lib.A[*o.Node] = &b",
			use:  "h(3)",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			files := map[string]string{
				"o/o.gala":     "package o\n\nstruct Node(var V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n",
				"lib/lib.gala": "package lib\n\n" + tc.lib,
				"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\nimport \"example.com/foreignalias/o\"\n\n" +
					"func main() {\n    " + tc.decl + "\n    Println(" + tc.use + ", o.Node(V = 0).V)\n}\n",
			}
			out, err := transpileInModule(t, inModule(files), "main.gala")
			require.NoError(t, err)
			call := strings.TrimSuffix(tc.use, "(3)") + ".Apply(3)"
			require.Contains(t, out, call)
			for _, c := range tc.also {
				require.Contains(t, out, c)
			}
		})
	}

	// This package's alias of another package's pointer alias, imported under
	// an alias of this file's, is followed through that import.
	t.Run("this package's alias of one", func(t *testing.T) {
		files := map[string]string{
			"lib/lib.gala": "package lib\n\nstruct Node(var V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n\ntype NodeRef *Node\n",
			"main.gala": "package main\n\nimport other \"example.com/foreignalias/lib\"\n\ntype MyRef other.NodeRef\n\n" +
				"func main() {\n    var n = other.Node(V = 1)\n    val r MyRef = &n\n    Println(r(3))\n}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "r.Apply(3)")
	})

	// The alias's element is lib's type, not this package's of the same name,
	// and a package this file does not import is still followed.
	t.Run("shadowed and not imported", func(t *testing.T) {
		files := map[string]string{
			"o/o.gala": "package o\n\nstruct Node(var V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n",
			"lib/lib.gala": "package lib\n\nimport other \"example.com/foreignalias/o\"\n\n" + box +
				"\ntype BoxRef[T any] *Box[T]\n\ntype NodeRef *other.Node\n\n" +
				"struct Hold(var R BoxRef[int], var N NodeRef)\n",
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n\n" +
				"struct Box(var S string)\n\nstruct Node(var S string)\n\n" +
				"func show(h lib.Hold) = Println(h.R(3), h.N(4), Box(S = \"a\").S, Node(S = \"c\").S)\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "h.R.Apply(3)")
		require.Contains(t, out, "h.N.Apply(4)")
	})

	// A chain of lib's generic aliases is followed, and a type argument naming
	// this package's type is no element of an alias that does not point to it.
	t.Run("chained and phantom", func(t *testing.T) {
		files := map[string]string{
			"lib/lib.gala": "package lib\n\n" + box + "\ntype B[T any] *Box[T]\n\ntype A[T any] B[T]\n\n" +
				"struct Node(var V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n\ntype Tagged[T any] *Node\n\n" +
				"struct Hold(var R A[int])\n",
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n\nstruct Node(var S string)\n\n" +
				"func show(h lib.Hold, r lib.Tagged[Node]) = Println(h.R(3), r(4), Node(S = \"a\").S)\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "h.R.Apply(3)")
		require.Contains(t, out, "r.Apply(4)")
	})

	// An alias declared as its type parameter is the type argument as the
	// file using it spells it: this package's Node, not lib's.
	t.Run("an alias that is its type parameter", func(t *testing.T) {
		files := map[string]string{
			"lib/lib.gala": "package lib\n\nstruct Node(var V int)\n\ntype Id[U any] U\n\n" +
				"type T *Node\n\ntype MyRef *Node\n\ntype Chain[T any] Id[T]\n\nstruct Hold[T any](var R Id[T])\n",
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n\n" +
				"struct Node(var S string)\n\nfunc (n *Node) Apply(s string) string = n.S + s\n\n" +
				"type MyRef *Node\n\ntype Again lib.Id[*Node]\n\n" +
				"func show(r lib.Id[*Node], m lib.Id[MyRef], a Again, c lib.Chain[MyRef], p lib.Chain[*Node]) = " +
				"Println(r(\"a\"), m(\"b\"), a(\"c\"), c(\"d\"), p(\"e\"))\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, `r.Apply("a")`)
		require.Contains(t, out, `m.Apply("b")`)
		require.Contains(t, out, `a.Apply("c")`)
		// Through a link of lib's first, the names this file wrote are still
		// this package's (#1516).
		require.Contains(t, out, `c.Apply("d")`)
		require.Contains(t, out, `p.Apply("e")`)
	})

	// The type argument this package's alias hands to lib's is spelled at
	// package scope too: main's T, not the function's (#1516).
	t.Run("a type argument of this package's alias named like a type parameter", func(t *testing.T) {
		files := map[string]string{
			"lib/lib.gala": "package lib\n\ntype Id[U any] U\n",
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n\n" +
				"struct Node(V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n\n" +
				"type T *Node\n\ntype Ref lib.Id[T]\n\nfunc call[T any](r Ref, x T) int = r(3)\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "r.Apply(3)")
	})

	// Through lib's alias and then this package's, a type argument keeps
	// naming the package it did, though an import alias here is spelled like
	// another package's name; two imports of packages named alike keep the
	// qualifier this file wrote (#1516).
	t.Run("import aliases through a chain", func(t *testing.T) {
		// Only the Node each call means has an Apply: one read through the
		// other package would leave its call as written.
		const node = "struct Node(var V int)\n\n"
		const apply = "func (n *Node) Apply(x int) int = n.V + x\n"
		files := map[string]string{
			"lib/lib.gala": "package lib\n\ntype Id[U any] U\n",
			"other/o.gala": "package other\n\n" + node + "struct Thing(var S string)\n\n" +
				"func (t *Thing) Apply(s string) string = t.S + s\n\ntype NodeRef *Thing\n",
			"o/o.gala":      "package o\n\n" + node + apply,
			"a/util/u.gala": "package util\n\n" + node,
			"b/util/u.gala": "package util\n\n" + node + apply,
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n" +
				"import o \"example.com/foreignalias/other\"\nimport oo \"example.com/foreignalias/o\"\n" +
				"import u1 \"example.com/foreignalias/a/util\"\nimport u2 \"example.com/foreignalias/b/util\"\n\n" +
				"type Ref[T any] lib.Id[T]\n\n" +
				"func show(r lib.Id[Ref[*oo.Node]], b lib.Id[*u2.Node], n lib.Id[o.NodeRef], s o.Node, u u1.Node) = " +
				"Println(r(1), b(2), n(\"z\"), s.V, u.V)\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "r.Apply(1)")
		require.Contains(t, out, "b.Apply(2)")
		// o is this file's import of other, though a package is named o.
		require.Contains(t, out, `n.Apply("z")`)
	})

	// This package's struct over its type parameter, under this package's
	// identity alias or lib's, and a val of lib's identity alias of a type
	// whose Apply takes the value, are called through Apply (#1533). The
	// package's own T is no type parameter of Own.
	t.Run("this package's struct and a value Apply through an identity alias", func(t *testing.T) {
		files := map[string]string{
			"lib/lib.gala": "package lib\n\ntype Id[U any] U\n\nstruct Cell(var V int)\n\n" +
				"func (c Cell) Apply(x int) int = c.V + x\n",
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n\n" +
				"struct Node(var V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n\n" +
				"struct Other(var S string)\n\ntype T *Other\n\ntype Mine[U any] U\n\n" +
				"struct Own[T any](var R Mine[T])\n\nstruct OwnLib[T any](var R lib.Id[T])\n\n" +
				"func show(o Own[*Node], l OwnLib[*Node], c lib.Id[lib.Cell]) = Println(o.R(1), l.R(2), c(3))\n\n" +
				"func main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "o.R.Apply(1)")
		require.Contains(t, out, "l.R.Apply(2)")
		require.Contains(t, out, "c.Apply(3)")
	})

	// An alias chain ends at this package's type, named like a type
	// parameter of the function the call is in: the alias is spelled at
	// package scope, where the parameter does not reach (#1533).
	t.Run("a chain ending at a type named like a type parameter", func(t *testing.T) {
		files := map[string]string{
			"lib/lib.gala": "package lib\n\ntype Id[U any] U\n",
			"main.gala": "package main\n\nimport \"example.com/foreignalias/lib\"\n\n" +
				"struct T(V int)\n\nfunc (n *T) Apply(x int) int = n.V + x\n\n" +
				"type Ref lib.Id[*T]\n\ntype Own *T\n\n" +
				"func call[T any](r Ref, o Own, x T) int = r(3) + o(4)\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "r.Apply(3)")
		require.Contains(t, out, "o.Apply(4)")
	})

	// This package's alias target is spelled at package scope, where a
	// generic function's type parameter of the same name does not reach.
	t.Run("an alias chain through a name a type parameter shares", func(t *testing.T) {
		files := map[string]string{
			"main.gala": "package main\n\nstruct Node(V int)\n\nfunc (n *Node) Apply(x int) int = n.V + x\n\n" +
				"type B *Node\n\ntype A B\n\nfunc call[B any](a A, x B) int = a(3)\n\nfunc main() {}\n",
		}
		out, err := transpileInModule(t, inModule(files), "main.gala")
		require.NoError(t, err)
		require.Contains(t, out, "a.Apply(3)")
	})
}
