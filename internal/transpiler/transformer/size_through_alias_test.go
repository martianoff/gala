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
		{"alias of a type with its own Size that a local type hides", `package lib

struct Bag(N int)

func (b Bag) Size() int = b.N

type Crate Bag

func SizeOf(c Crate) int {
    type Bag []int
    return c.Size()
}
`, "c.Size()"},
		{"default on such a type used where a local type hides it", `package lib

struct Bag(N int)

func (b Bag) Size() int = b.N

func mk() Bag = Bag(42)

func show(n int = mk().Size()) int = n

func Run() int {
    type Bag []int
    return show()
}
`, "show(mk().Size())"},
		{"default on an alias of a slice used where a local type has its name", `package lib

type Names []string

func mk(xs Names) Names = xs

func show(xs Names, n int = mk(xs).Size()) int = n

func Run(xs Names) int {
    type Names []string
    return show(xs)
}
`, "len(mk(xs))"},
		{"default on a type parameter that is a local type", `package lib

struct Bag(N int)

func (b Bag) Size() int = b.N

func count[T any](xs T, n int = xs.Size()) int = n

func Run() int {
    type Bag []int
    val b Bag = nil
    return count[Bag](b)
}
`, "len(b)"},
		{"generic alias that a local type hides", `package lib

type Names[T any] []T

type Words Names[string]

func SizeOf(w Words) int {
    type Names []string
    return w.Size()
}
`, "len(w)"},
		{"alias of a string named like a Go type with a Size", `package fs

import gofs "io/fs"

type FileInfo string

func NameOf(info gofs.FileInfo) FileInfo = info.Name()

func NameLen(f FileInfo) int = f.ByteSize() + f.Size()
`, "utf8.RuneCountInString(f)"},
		{"alias of a Go map named like a type of the package with a Size", `package http

import nh "net/http"

struct Header(N int)

func (h Header) Size() int = h.N

type Hdr nh.Header

func SizeOf(h Hdr) int = h.Size()
`, "len(h)"},
		{"default on a field of a local type argument", `package main

struct Bag(N int)

func (b Bag) Size() int = b.N

func count[T any](h T, n int = h.Items.Size()) int = n

func run() int {
    type Bag []int
    type Holder struct {
        var Items Bag
    }
    val b Bag = nil
    val h = Holder(Items = b)
    return count[Holder](h)
}

func main() = Println(run())
`, "len(h.Items)"},
		{"the result type of the declared method", `package main

struct Bag(N int)

func (b Bag) Size() int64 = 42

type Crate Bag

func show(c Crate) int64 {
    type Bag []int
    return c.Size() match {
        case 42 => c.Size()
        case _ => 0
    }
}

func main() = Println(show(Bag(1)))
`, "_subj := c.Size()"},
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
