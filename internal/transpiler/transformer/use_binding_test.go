package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/require"
)

// useProgram wraps a `use` body in a minimal Closeable-providing program so the
// desugaring can be exercised end to end through the transpiler.
func useProgram(body string) string {
	return "package main\n\n" +
		"type Handle struct {\n    name string\n}\n\n" +
		"func (h Handle) Close() error {\n    return nil\n}\n\n" +
		"func open(name string) Handle = Handle(name = name)\n\n" +
		"func work() {\n" + body + "\n}\n"
}

// TestUseBindingLowersToAssignPlusDefer verifies `use x = acquire` desugars to
// `x := acquire` followed by `defer x.Close()` — the sanctioned internal Go
// `defer` lowering that replaces the (forbidden) bare `defer` on the surface.
func TestUseBindingLowersToAssignPlusDefer(t *testing.T) {
	trans := newForbiddenBuiltinTranspiler()

	out, err := trans.Transpile(useProgram("    use a = open(\"a\")\n    a.Close()"), "")
	require.NoError(t, err)
	require.Contains(t, out, "a := open(\"a\")", "use binding should emit a plain := assignment:\n%s", out)
	require.Contains(t, out, "defer a.Close()", "use binding should emit a deferred Close:\n%s", out)
}

// TestUseBindingReadsArePlain verifies a `use` binding is stored plainly, so
// reads of it are NOT rewritten to `x.Get()` the way an Immutable `val` is.
func TestUseBindingReadsArePlain(t *testing.T) {
	trans := newForbiddenBuiltinTranspiler()

	out, err := trans.Transpile(useProgram("    use a = open(\"a\")\n    Println(a.name)"), "")
	require.NoError(t, err)
	require.NotContains(t, out, "a.Get()",
		"a `use` binding is not Immutable-wrapped; reads must stay plain:\n%s", out)
}

// TestMultipleUseBindingsCloseLIFO verifies that two `use` bindings emit their
// defers in source order, so Go runs them last-in-first-out (b closes before a).
func TestMultipleUseBindingsCloseLIFO(t *testing.T) {
	trans := newForbiddenBuiltinTranspiler()

	out, err := trans.Transpile(useProgram("    use a = open(\"a\")\n    use b = open(\"b\")\n    Println(a.name)"), "")
	require.NoError(t, err)
	ia := strings.Index(out, "defer a.Close()")
	ib := strings.Index(out, "defer b.Close()")
	require.Greater(t, ia, -1, "expected defer a.Close():\n%s", out)
	require.Greater(t, ib, -1, "expected defer b.Close():\n%s", out)
	require.Less(t, ia, ib,
		"defer a.Close() must be emitted before defer b.Close() so Go closes b first (LIFO):\n%s", out)
}

// TestUseBindingNeedsClose pins GALA-E0118: a `use` whose resource is a GALA
// type with no Close method, or any type whose Close is a field that is not a
// function or takes parameters, is rejected in GALA, rather than lowered to a
// `defer x.Close()` that fails go build against the generated Go. Every
// resource whose Close can be called with no arguments, by value or pointer
// receiver, generic or not, is accepted.
func TestUseBindingNeedsClose(t *testing.T) {
	accepted := []struct{ name, src string }{
		{"a Go resource taken out of its Try", "package main\n\nimport \"os\"\n\nfunc name(p string) Try[string] = Try(() => {\n    use f = os.Open(p).Get()\n    f.Name()\n})\n"},
		{"a pointer-receiver Close", "package main\n\ntype H struct {\n    var n int\n}\n\nfunc (h *H) Close() error {\n    return nil\n}\n\nfunc work() {\n    use h = &H(n = 1)\n    Println(h.n)\n}\n"},
		{"a generic resource", "package main\n\nstruct Box[T any](v T)\n\nfunc (b Box[T]) Close() error = nil\n\nfunc work() {\n    use b = Box(1)\n    Println(b.v)\n}\n"},
		{"an interface resource", "package main\n\nimport \"io\"\n\nfunc work(c io.Closer) {\n    use r = c\n    Println(r)\n}\n"},
		{"a variadic Close", "package main\n\nstruct R(X int)\n\nfunc (r R) Close(codes ...int) error = nil\n\nfunc work() {\n    use r = R(1)\n    Println(r.X)\n}\n"},
		{"a var field holding a function", "package main\n\nstruct R(var Close func() error)\n\nfunc work(f func() error) {\n    use r = R(f)\n    Println(r)\n}\n"},
		{"a field of a type parameter named like an alias", "package main\n\ntype F func(int)\n\nstruct R[F any](var Close F)\n\nfunc work(f func() error) {\n    use r = R[func() error](f)\n    Println(1)\n}\n"},
		{"a Close declared on an alias", "package main\n\nstruct Point(X int, Y int)\n\ntype Coord Point\n\nfunc (c Coord) Close() error = nil\n\nfunc work() {\n    use c = Coord(1, 2)\n    Println(c.X)\n}\n"},
		{"a field that has a Close method", "package main\n\nimport \"net/http\"\n\nfunc status(r *http.Response) int {\n    use body = r.Body\n    Println(body != nil)\n    return r.StatusCode\n}\n"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			out, err := newForbiddenBuiltinTranspiler().Transpile(tc.src, "")
			require.NoError(t, err)
			require.Contains(t, out, ".Close()")
		})
	}

	rejected := []struct{ name, src, want string }{
		{"a Try", "package main\n\nimport \"os\"\n\nfunc work() {\n    use f = os.Open(\"x\")\n    Println(f)\n}\n", "`os.Open(\"x\")` is a Try[*os.File], which has no Close method"},
		{"an Option", "package main\n\nfunc work(o Option[int]) {\n    use v = o\n    Println(v)\n}\n", "take the resource out of the Option; here, `use v = o.Get()`"},
		{"a struct with no Close", "package main\n\nstruct Conn(addr string)\n\nfunc work() {\n    use c = Conn(\"a\")\n    Println(c.addr)\n}\n", "give Conn a `Close() error` method"},
		{"a Go type whose Close is a field", "package main\n\nimport \"net/http\"\n\nfunc work(r *http.Response) {\n    use resp = r\n    Println(resp.StatusCode)\n}\n", "`r` is a *http.Response, whose Close is a field, not a method"},
		{"a Go struct whose field closes", "package main\n\nimport \"net/http\"\n\nfunc work(url string) Try[int] = Try(() => {\n    use resp = http.Get(url).Get()\n    resp.StatusCode\n})\n", "as in `use body = resp.Body`"},
		{"a GALA struct whose Close is a field", "package main\n\nstruct NotRes(Close bool)\n\nfunc work() {\n    use a = NotRes(true)\n    Println(a.Close)\n}\n", "is a NotRes, whose Close is a field, not a method"},
		{"a val field holding a function", "package main\n\nstruct R(Close func() error)\n\nfunc work(f func() error) {\n    use r = R(f)\n    Println(r)\n}\n", "whose Close is a field, not a method"},
		{"a Close method with parameters", "package main\n\nstruct R(X int)\n\nfunc (r R) Close(force bool) error = nil\n\nfunc work() {\n    use a = R(1)\n    Println(a.X)\n}\n", "is a R, whose Close method takes parameters"},
		{"an interface whose Close takes parameters", "package main\n\ntype C interface {\n    Close(force bool) error\n}\n\nfunc work(c C) {\n    use a = c\n    Println(a)\n}\n", "is a C, whose Close method takes parameters"},
		{"a var function field with parameters", "package main\n\nstruct R(var Close func(bool) error)\n\nfunc work(f func(bool) error) {\n    use r = R(f)\n    Println(r)\n}\n", "is a R, whose Close method takes parameters"},
		{"a var field of a pointer type", "package main\n\nstruct R(var Close *int)\n\nfunc work(p *int) {\n    use r = R(p)\n    Println(r)\n}\n", "is a R, whose Close is a field, not a method"},
		{"a generic Close", "package main\n\nstruct R(X int)\n\nfunc (r R) Close[T any](v ...T) error = nil\n\nfunc work() {\n    use r = R(1)\n    Println(r.X)\n}\n", "declare Close without type parameters and with no result but an `error`"},
		{"a sealed type whose case holds a resource", "package main\n\nimport \"os\"\n\nsealed type Got {\n    case Opened(File *os.File)\n    case Failed(Msg string)\n}\n\nfunc work(g Got) {\n    use a = g\n    Println(a)\n}\n", "give Got a `Close() error` method, or bind the value with `val` if it holds nothing to release"},
		{"a closable field of the binding's name", "package main\n\nimport \"os\"\n\nstruct Doc(File *os.File)\n\nfunc work(d Doc) {\n    use file = d\n    Println(file)\n}\n", "`use` its field File, which has a Close method"},
		{"a GALA struct holding a resource", "package main\n\nimport \"os\"\n\nstruct Doc(name string, File *os.File)\n\nfunc work(d Doc) {\n    use a = d\n    Println(a.name)\n}\n", "as in `use file = a.File`"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newForbiddenBuiltinTranspiler().Transpile(tc.src, "")
			require.Error(t, err)
			require.Contains(t, err.Error(), string(galaerr.CodeUseWithoutClose))
			require.Contains(t, err.Error(), tc.want)
		})
	}
}
