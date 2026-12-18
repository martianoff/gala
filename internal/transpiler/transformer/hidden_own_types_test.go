package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// hiddenOwnTypeDecls declares a type `T` that the type parameter `T` of the
// functions under test hides, read through struct fields and an alias.
const hiddenOwnTypeDecls = `package main

struct T(V int)

func (n *T) Apply(x int) int = n.V + x
func (n *T) Twice() int = n.V * 2

type Ref *T

struct PtrBox(R *T)
struct ValBox(R T)
struct RefBox(R Ref)
struct GenBox[U any](R *T, u U)

func with[A any](a A, f func(A) int) int = f(a)

func pass(n *T) *T = n
func (b PtrBox) Inner() *T = b.R
func each(n *T, g func(*T) int) int = g(n)
func (b PtrBox) Each(g func(*T) int) int = g(b.R)
`

// TestHiddenOwnTypeLookups pins that a value of the package's type `T`, read
// through a package-scope declaration inside a function whose type
// parameter `T` hides the name (a field, an alias, a function's or method's
// result), is looked up as the package's type: its
// Apply, its methods and its fields. These used to read the type parameter,
// and either failed go build or gave GALA-E0044.
//
// Every output also goes through the package's Go type-check oracle.
func TestHiddenOwnTypeLookups(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"Apply through a pointer field", "func call[T any](b PtrBox, x T) int = b.R(3)", "b.R.Get().Apply(3)"},
		{"Apply through a value field", "func call[T any](b ValBox, x T) int = b.R(3)", "Apply(3)"},
		{"Apply through an alias field", "func call[T any](b RefBox, x T) int = b.R(3)", "b.R.Get().Apply(3)"},
		{"Apply through a generic struct's concrete field", "func call[T any](b GenBox[T], x T) int = b.R(3)", "b.R.Get().Apply(3)"},
		{"Apply through an alias parameter", "func call[T any](r Ref, x T) int = r(3)", "r.Apply(3)"},
		{"method through a field", "func call[T any](b PtrBox, x T) int = b.R.Twice()", "b.R.Get().Twice()"},
		{"field through a field", "func call[T any](b ValBox, x T) int = b.R.V", "b.R.Get().V.Get()"},
		{"Apply through a struct pattern's binding", "func call[T any](b PtrBox, x T) int = b match {\n    case PtrBox(r) => r(3)\n    case _ => 0\n}", ".Apply(3)"},
		{"val bound to it", "func call[T any](b ValBox, x T) int {\n    val r = b.R\n    r.V + 1\n}", "var r = b.R.Get()"},
		{"Apply through a function's result", "func call[T any](b PtrBox, x T) int = pass(b.R)(3)", "pass(b.R.Get()).Apply(3)"},
		{"method through a function's result", "func call[T any](b PtrBox, x T) int = pass(b.R).Twice()", "pass(b.R.Get()).Twice()"},
		{"Apply through a method's result", "func call[T any](b PtrBox, x T) int = b.Inner()(3)", "b.Inner().Apply(3)"},
		{"method through a method's result", "func call[T any](b PtrBox, x T) int = b.Inner().Twice()", "b.Inner().Twice()"},
		{"a function's result passed to its parameter", "func call[T any](b PtrBox, x T) int = pass(pass(b.R))(3)", "pass(pass(b.R.Get())).Apply(3)"},
		// A function value for a by-name parameter is passed as itself:
		// nothing writes the type (#1785).
		{"nil passed for a thunk of several results", "func lazy2(g func() (*T, error)) int = 0\nfunc call[T any](x T) int = lazy2(nil)", "lazy2(nil)"},
		{"a function value passed for a thunk", "func lazy(g func() *T) int = g().V\nfunc mkp() *T = nil\nfunc call[T any](x T) int = lazy(mkp)", "lazy(mkp)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(hiddenOwnTypeDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}

// TestHiddenOwnTypeWritten pins GALA-E0148 where the generated Go would have
// to write the package's type `T` inside a function whose type parameter `T`
// hides it: Go would read the bare name as the type parameter. These used to
// fail go build.
func TestHiddenOwnTypeWritten(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	for name, input := range map[string]string{
		"lambda parameter":       "func call[T any](b ValBox, x T) int = with(b.R, (v) => v.V + 1)",
		"inferred type argument": "func call[T any](b ValBox, x T) int = Some(b.R).Map((v) => v.V).GetOrElse(0)",
		// The slot's type is spelled in a package function's or method's
		// signature (#1782).
		"lambda typed by a function's parameter": "func call[T any](b PtrBox, x T) int = each(b.R, (p) => p.Twice())",
		"lambda typed by a method's parameter":   "func call[T any](b PtrBox, x T) int = b.Each((p) => p.Twice())",
		// A value for a by-name parameter is wrapped in a thunk whose result
		// is the slot's (#1785).
		"thunk of a function's parameter": "func lazy(g func() *T) int = g().V\nfunc call[T any](b PtrBox, x T) int = lazy(pass(b.R))",
		"thunk of a method's parameter":   "func (b PtrBox) Lazy(g func() T) int = g().V\nfunc call[T any](b ValBox, p PtrBox, x T) int = p.Lazy(b.R)",
		"thunk of a generic result":       "func lazy(g func() Option[*T]) int = g().Get().V\nfunc call[T any](b PtrBox, x T) int = lazy(Some(pass(b.R)))",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := trans.Transpile(hiddenOwnTypeDecls+input+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0148")
		})
	}
}

// TestNoTypeParamClashUnchanged pins that a type parameter named like none of
// the package's types, and a struct's own type parameter named like one, keep
// reading the type parameter.
func TestNoTypeParamClashUnchanged(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = `package main

struct T(V int)

struct Own[T any](R T)

func pick[T any](o Own[T]) T = o.R
func lambda[T any](o Own[T], f func(T) int) int = f(o.R)
func useLambda(o Own[int]) int = lambda(o, (v) => v + 1)
`
	got, err := trans.Transpile(decls, "")
	require.NoError(t, err)
	assert.Contains(t, got, "func pick[T any](o Own[T]) T")
	assert.Contains(t, got, "func(v int) int {")
}
