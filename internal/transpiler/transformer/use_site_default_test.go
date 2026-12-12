package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUseSiteDefaultMisfit pins that a default which Go cannot write for
// every type argument of the generic code that leaves it out (#1717) is
// reported at that construction or call, naming what it leaves out: the
// default itself is valid where the type arguments are known.
func TestUseSiteDefaultMisfit(t *testing.T) {
	trans := newDefaultsTranspiler()

	tests := []struct {
		name, src, code, at, msg string
	}{
		{"a constant field default", `struct P[T any](Z T, Y T = 1)

func mk[T any](z T) P[T] = P[T](z)`, "GALA-E0091", "line 5:",
			"this construction leaves out field Y of P, whose default `1` cannot be lowered for every type argument here: the constant 1 cannot be T"},
		{"a placeholder field default, in a method", `struct Mapper[T any](Z T, G func(int) T = if (_ > 0) 1 else 0)

func (m Mapper[T]) Apply(z T) Mapper[T] = Mapper[T](Z = z)`, "GALA-E0091", "line 5:",
			"this construction leaves out field G of Mapper, whose default `if (_ > 0) 1 else 0` cannot"},
		{"a typed field default", `func one() int = 1

struct P[T any](Z T, Y T = one())

func mk[T any](z T) P[T] = P[T](z)`, "GALA-E0149", "line 7:",
			"this construction leaves out field Y of P, whose default `one()` cannot be lowered for every type argument here"},
		{"a default its type parameter's constraint rejects", `struct P[T any](Z T, Eq func(T, T) bool = (a, b) => a == b)

func mk[T any](z T) P[T] = P[T](z)`, "GALA-E0084", "line 5:",
			"this construction leaves out field Eq of P, whose default `(a, b) => a == b` cannot be lowered for every type argument here: == cannot compare T values"},
		{"a method parameter default", `struct Box[T any](V T)

func (b Box[T]) With(g func(int) T = if (_ > 0) 1 else 0) T = g(1)

func useIt[T any](b Box[T]) T = b.With()`, "GALA-E0091", "line 7:",
			"this call leaves out parameter g of Box.With, whose default `if (_ > 0) 1 else 0` cannot be lowered for every type argument here"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tt.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.code)
			assert.Contains(t, err.Error(), tt.at)
			assert.Contains(t, err.Error(), tt.msg)
			assert.Contains(t, err.Error(), "explicitly here")
		})
	}
}

// TestUseSiteDefaultInvalidEverywhere pins that a default that fails the
// same way whatever the use site's type parameters require is reported as
// it is, not at the use site.
func TestUseSiteDefaultInvalidEverywhere(t *testing.T) {
	trans := newDefaultsTranspiler()
	_, err := trans.Transpile(`package main

struct P[T any](Z T, Y func(int) T = (n) => undefinedName)

func mk[T any](z T) P[T] = P[T](z)
`, "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "undefinedName")
	assert.NotContains(t, err.Error(), "leaves out")
}

// TestTypeParamSlotConstantNamesType pins that an untyped constant filling
// an Immutable slot of a type parameter in scope, which its constraint lets
// it be, names the type parameter (#1717): Go would infer the constant's
// default type, an Immutable[int] for an Immutable[T].
func TestTypeParamSlotConstantNamesType(t *testing.T) {
	trans := newDefaultsTranspiler()

	tests := []struct{ name, src, want string }{
		{"a number", `struct Q[T int64](Z T, Y T = 1)

func mk[T int64](z T) Q[T] = Q[T](z)`, "std.NewImmutable[T](1)"},
		{"a string", `struct W[S string](Z S, Y S = "w")

func mk[S string](z S) W[S] = W[S](z)`, `std.NewImmutable[S]("w")`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := trans.Transpile("package main\n\n"+tt.src+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
