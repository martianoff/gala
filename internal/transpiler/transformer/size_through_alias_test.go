package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSizeOfGoTypeNamedLikeAlias: a Go type is not the alias of its name that
// a GALA package named like its Go package declares.
func TestSizeOfGoTypeNamedLikeAlias(t *testing.T) {
	cases := []struct{ name, program, want string }{
		{"own Size method", `package fs

import gofs "io/fs"

type FileInfo string

func SizeOf(info gofs.FileInfo) int64 = info.Size()
`, "info.Size()"},
		{"alias of the Go type", `package fs

import gofs "io/fs"

type Info gofs.FileInfo

type FileInfo string

func SizeOf(info Info) int64 = info.Size()
`, "info.Size()"},
		{"alias of a Go map type", `package main

import "net/http"

type Headers http.Header

func sizeOf(h Headers) int = h.Size()

func main() = Println(sizeOf(http.Header{}))
`, "len(h)"},
		{"Go map", `package http

import nh "net/http"

type Header string

func SizeOf(h nh.Header) int = h.Size()
`, "len(h)"},
		{"package type hidden by a local one", `package lib

struct Bag(N int)

func (b Bag) Size() int = b.N

func SizeOf(b Bag) int {
    type Bag []int
    return b.Size()
}
`, "b.Size()"},
		{"alias of a package type hidden by a local one", `package lib

struct Bag(N int)

func (b Bag) Size() int = b.N

type Crate Bag

func SizeOf(c Crate) int {
    type Bag []int
    return c.Size()
}
`, "c.Size()"},
		{"alias of an alias hidden by a local one", `package lib

type Names []string

type Words Names

func SizeOf(w Words) int {
    type Names string
    return w.Size()
}
`, "len(w)"},
		{"default used where a local type hides its", `package lib

struct Bag(N int)

func (b Bag) Size() int = b.N

func mk() Bag = Bag(42)

func show(n int = mk().Size()) int = n

func Run() int {
    type Bag []int
    return show()
}
`, "show(mk().Size())"},
		{"the alias", `package http

type Header string

func SizeOf(h Header) int = h.ByteSize()
`, "len(h)"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := newTranspiler().Transpile(tc.program, "")
			require.NoError(t, err)
			assert.Contains(t, out, tc.want)
		})
	}
}
