package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderWrittenTypeArgResult pins that a placeholder lambda takes
// the result a written type argument gives its slot, as for a generic
// function's argument: a generic method's argument and default, a generic
// function's default, and a generic struct's or sealed variant's field
// (#1538). An inferred type argument keeps the body's type, from which Go
// infers it.
func TestPlaceholderWrittenTypeArgResult(t *testing.T) {
	const header = `package main

struct Acc(N int)

func (a Acc) Fold[U any](zero U, f func(int) U) U = f(a.N)

func (a Acc) FoldD[U any](zero U, f func(int) U = if (_ > 0) 1 else 0) U = f(a.N)

func wd[U any](zero U, f func(int) U = if (_ > 0) 1 else 0) U = f(2)

struct Mapper[T any](Z T, G func(int) T)

sealed type GM[T any] {
    case GMap(Z T, G func(int) T)
    case GNone()
}

struct Mk[T any](G func(int) T)

func (m Mk[T]) Apply(g func(int) T) Mk[T] = Mk[T](G = g)

struct Wr[T any](Z T, G func(int) T)

func (m Wr[T]) Apply(z T) Wr[T] = Wr[T](Z = z, G = (x) => z)

func main() {
    `
	tests := []struct{ name, body, want string }{
		{"a generic method's argument", "Println(Acc(6).Fold[float64](0, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic method's argument by name", "Println(Acc(6).Fold[float64](zero = 0, f = if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"a generic method's default", "Println(Acc(6).FoldD[float64](0))", "func(__p0 int) float64"},
		{"a generic function's default", "Println(wd[float64](0))", "func(__p0 int) float64"},
		{"a generic function's default, a named argument passed", "Println(wd[float64](zero = 0))", "func(__p0 int) float64"},
		{"a generic struct's field", "Println(Mapper[float64](0, if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic struct's field by name", "Println(Mapper[float64](Z = 0, G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic struct's only field, named, with an Apply of its own", "Println(Mk[float64](G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic struct's field by name, with an Apply of its own", "Println(Wr[float64](Z = 1, G = if (_ > 0) 1 else 0).G(3))", "func(__p0 int) float64"},
		{"a generic sealed variant's field", "Println(GMap[float64](0, if (_ > 0) 1 else 0))", "func(__p0 int) float64"},
		{"an inferred method type argument", "Println(Acc(6).Fold(0, if (_ > 0) 1 else 0))", "func(__p0 int) int"},
		{"an inferred default's type argument", "Println(wd(0))", "func(__p0 int) int"},
		{"an inferred struct type argument", "Println(Mapper(0, if (_ > 0) 1 else 0).G(3))", "func(__p0 int) int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}
