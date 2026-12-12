package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pointerAliasDecls declares a struct with a val and a var field, and
// aliases of pointers to it and to a generic struct.
const pointerAliasDecls = `package main

struct T(V int, var W int)

struct Box[A any](V A)

type Ref *T

type Ref2 Ref

type BoxRef[A any] *Box[A]

struct Holder(R Ref)

func with[A any](a A, f func(A) int) int = f(a)
`

// TestValFieldThroughPointerAlias pins that a val field read through a value
// whose type is an alias of a pointer to the struct is unwrapped, as one read
// through the pointer is, and that a var field is read as it is. The val
// reads used to be written bare and failed go build.
//
// Every output also goes through the package's Go type-check oracle.
func TestValFieldThroughPointerAlias(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{"function parameter", "func f(r Ref) int = r.V + 1", "r.V.Get() + 1"},
		{"lambda parameter", "func f(r Ref) int = with(r, (p) => p.V + 1)", "p.V.Get() + 1"},
		{"alias of the alias", "func f(r Ref2) int = r.V + 1", "r.V.Get() + 1"},
		{"generic alias", "func f(r BoxRef[int]) int = r.V + 1", "r.V.Get() + 1"},
		{"field of the alias type", "func f(h Holder) int = h.R.V + 1", "h.R.Get().V.Get() + 1"},
		{"var field", "func f(r Ref) int = r.W + 1", "r.W + 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(pointerAliasDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}
