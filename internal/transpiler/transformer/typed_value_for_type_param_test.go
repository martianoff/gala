package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTypedValueForTypeParam covers GALA-E0149 for a value of a type of its
// own that fills a slot of the enclosing declaration's type parameter, or of
// a type built from one (#1722). Go rejected the generated code. A value of
// the type parameter itself, a constant (GALA-E0091's), an interface built
// from the parameter that the value implements, and a default lowered where
// the type argument is known pass.
func TestTypedValueForTypeParam(t *testing.T) {
	trans := newDefaultsTranspiler()

	rejected := []struct {
		name, src, msg string
	}{
		{"an expression body", `func f[T any](z T) T = someInt()`,
			"someInt() is an int, which cannot be T, the type expected here"},
		{"a constraint holding only the value's type", `func f[T int](z T) T = someInt()`,
			"someInt() is an int, which cannot be T"},
		{"an annotated val", `func f[T comparable](z T) T {
    val x T = someInt()
    x
}`, "someInt() is an int, which cannot be T"},
		{"a lambda result", `func f[T any](z T) func(int) T = (n) => someInt()`,
			"someInt() is an int, which cannot be T"},
		{"a call argument", `func id[A any](x A) A = x

func f[T any](z T) T = id[T](someInt())`, "someInt() is an int, which cannot be T"},
		{"a constructor argument", `func f[T any](z T) Option[T] = Some(someInt())`,
			"someInt() is an int, which cannot be T"},
		{"a struct value", `struct Box(V int)

func f[T any](z T) T = Box(1)`, "cannot be T"},
		{"a tail call's argument", `func f[T any](n int, z T) T = if (n == 0) z else f[T](n - 1, someInt())`,
			"someInt() is an int, which cannot be T"},
		{"a multiple assignment", `func f[T any](z T) T {
    var a = z
    var b = 0
    a, b = someInt(), 1
    a
}`, "someInt() is an int, which cannot be T"},
		{"a type built from the parameter", `func f[T any](z T) Option[T] {
    val o = Some(someInt())
    o
}`, "o is an Option[int], which cannot be Option[T]"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\nfunc someInt() int = 7\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0149")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []string{
		`func f[T any](z T) T = z`,
		`func f[T any](z T) Option[T] = Some(z)`,
		`func f[T any](z T) Option[T] = None()`,
		`func f[T any](z T) int = someInt()`,
		`func f[T bool](z T) T = 1 < 2`,
		`type Shower[T any] interface {
    Show() string
}

struct S(V int)

func (s S) Show() string = "s"

func f[T any](z T) Shower[T] = S(1)`,
		`struct Box[A any](V A)

type IntBox[T any] Box[int]

type IntFn[T any] func(int) int

func f[T any](z T) IntBox[T] {
    val b = Box(1)
    b
}

func g[T any](z T) IntFn[T] = (n) => n + someInt()`,
		`struct P[T any](Z T, Y T = someInt())

func g[T any](x T, y T = someInt()) T = y

func h() int = P[int](1).Y + g(1)`,
	}
	for _, src := range accepted {
		_, err := trans.Transpile("package main\n\nfunc someInt() int = 7\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
