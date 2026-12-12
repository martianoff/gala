package analyzer

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"

	"martianoff/gala/internal/transpiler"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// interfaceCoreType is the one underlying type of a constraint's type set,
// which a type parameter it constrains ranges as (#1378), or nil when there
// is none.
func TestInterfaceCoreType(t *testing.T) {
	const src = `package p

type MyInt int64

type Tilde interface{ ~int64 }
type Union interface{ int64 | MyInt }
type Embeds interface{ Tilde }
type Mixed interface{ ~int | ~int64 }
type Methods interface{ String() string }
type Slice interface{ ~[]string }
type UnionOfIface interface{ Tilde | MyInt }
type Narrowed interface {
	~int | ~int64
	Tilde
}
type NarrowedSlice interface {
	~[]int
	interface{ ~[]int | ~[]string }
}
type WithAny interface{ ~int64 | any }
type WithStringer interface {
	~int64
	String() string
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	require.NoError(t, err)
	pkg, err := (&types.Config{}).Check("example.com/p", fset, []*ast.File{file}, nil)
	require.NoError(t, err)

	cases := []struct {
		name, want string // want "" is no core type
	}{
		{"Tilde", "int64"},
		{"Union", "int64"},
		{"Embeds", "int64"},
		{"Mixed", ""},
		{"Methods", ""},
		{"Slice", "[]string"},
		{"UnionOfIface", "int64"},
		// Embedded elements intersect: {int, int64} ∩ {int64}.
		{"Narrowed", "int64"},
		{"NarrowedSlice", "[]int"},
		// `any` in a union admits every type: no core type.
		{"WithAny", ""},
		{"WithStringer", "int64"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			iface := pkg.Scope().Lookup(c.name).Type().Underlying().(*types.Interface)
			got := ""
			if core := interfaceCoreType(iface); core != nil {
				got = core.String()
			}
			assert.Equal(t, c.want, got)
		})
	}
}

// interfaceHasNoCoreType is true only where a type set provably has no core
// type, which GALA-E0142 rejects: never for a set with an unresolved type or
// a channel, which Go may still range over.
func TestInterfaceHasNoCoreType(t *testing.T) {
	const src = `package p

import "example.test/missing"

type Any interface{}
type Methods interface{ String() string }
type Mixed interface{ ~int | ~int64 }
type Tilde interface{ ~int64 }
type Chans interface{ chan int | <-chan int }
type Unresolved interface{ ~int | missing.ID }
type NestedUnresolved interface{ ~[]missing.ID | ~[]int }
type Elems[E any] interface{ ~[]E | ~[]int }
type Getters[E any] interface {
	~[]interface{ Get() E } | ~[]interface{ Get() int }
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	require.NoError(t, err)
	conf := types.Config{Error: func(error) {}}
	pkg, _ := conf.Check("example.com/p", fset, []*ast.File{file}, nil)
	require.NotNil(t, pkg)
	for name, want := range map[string]bool{
		"Any": true, "Methods": true, "Mixed": true,
		"Tilde": false, "Chans": false, "Unresolved": false,
		"NestedUnresolved": false,
		// Elems[int] is {[]int}: a type parameter can make the types one.
		"Elems": false,
		"Getters": false, // the type parameter is inside an interface
	} {
		iface := pkg.Scope().Lookup(name).Type().Underlying().(*types.Interface)
		assert.Equal(t, want, interfaceHasNoCoreType(iface), name)
	}
}

// An embedding cycle is a type error, but the analyzer type-checks past
// errors: interfaceCoreType must end on it, with no core type. (go/types
// currently breaks the cycle itself, giving an invalid underlying type for
// the outer interface; each interface that is still one is checked.)
func TestInterfaceCoreTypeCycle(t *testing.T) {
	const src = `package p

type A interface{ B }
type B interface{ A }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	require.NoError(t, err)
	conf := types.Config{Error: func(error) {}}
	pkg, _ := conf.Check("example.com/p", fset, []*ast.File{file}, nil)
	require.NotNil(t, pkg)
	for _, name := range []string{"A", "B"} {
		if iface, ok := pkg.Scope().Lookup(name).Type().Underlying().(*types.Interface); ok {
			assert.Nil(t, interfaceCoreType(iface), name)
		}
	}
}

// constKindsRejected names the kinds of untyped constant some type of a type
// set cannot hold: a constant of such a kind fills no type parameter the
// constraint constrains. An unresolved type, or one mentioning a type
// parameter, rejects nothing by itself.
func TestConstKindsRejected(t *testing.T) {
	const src = `package p

import "example.test/missing"

type MyInt int64

type Any interface{}
type Methods interface{ String() string }
type Ordered interface {
	~int | ~int64 | ~float64 | ~string
}
type Number interface{ ~int | ~float64 | MyInt }
type Text interface{ ~string }
type Flag interface{ ~bool }
type Slice interface{ ~[]int }
type Unresolved interface{ ~int | missing.ID }
type Elems[E any] interface{ ~int | ~[]E }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	require.NoError(t, err)
	conf := types.Config{Error: func(error) {}}
	pkg, _ := conf.Check("example.com/p", fset, []*ast.File{file}, nil)
	require.NotNil(t, pkg)
	const (
		b   = transpiler.ConstBool
		s   = transpiler.ConstString
		n   = transpiler.ConstNumeric
		all = transpiler.AllConstKinds
	)
	for name, want := range map[string]transpiler.ConstKinds{
		"Any":        all,
		"Methods":    all,
		"Ordered":    all,
		"Number":     b | s,
		"Text":       b | n,
		"Flag":       s | n,
		"Slice":      all,
		"Unresolved": b | s,
		"Elems":      b | s,
	} {
		iface := pkg.Scope().Lookup(name).Type().Underlying().(*types.Interface)
		assert.Equal(t, want, constKindsRejected(iface), name)
	}
}

func TestDefaultsSatisfying(t *testing.T) {
	const src = `package p

import "example.test/missing"

type Any interface{}
type Methods interface{ String() string }
type Number interface{ ~int | ~float64 }
type Wide interface{ ~int64 }
type Text interface{ ~string }
type Mixed interface{ ~int32 | ~complex128 | ~bool }
type Unresolved interface{ ~int | missing.ID }
type Elems[E any] interface{ ~int | ~[]E }
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, 0)
	require.NoError(t, err)
	conf := types.Config{Error: func(error) {}}
	pkg, _ := conf.Check("example.com/p", fset, []*ast.File{file}, nil)
	require.NotNil(t, pkg)
	const (
		b   = transpiler.DefaultBool
		s   = transpiler.DefaultString
		i   = transpiler.DefaultInt
		r   = transpiler.DefaultRune
		f   = transpiler.DefaultFloat64
		c   = transpiler.DefaultComplex128
		all = b | s | i | r | f | c
	)
	for name, want := range map[string]transpiler.ConstDefaults{
		"Any":        all,
		"Methods":    0,
		"Number":     i | f,
		"Wide":       0,
		"Text":       s,
		"Mixed":      r | c | b,
		"Unresolved": 0,
		"Elems":      0,
	} {
		iface := pkg.Scope().Lookup(name).Type().Underlying().(*types.Interface)
		assert.Equal(t, want, defaultsSatisfying(iface), name)
	}
}
