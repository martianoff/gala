package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCallOnPackageNamedGalaLocal: a call on a local of a GALA type, named like
// an imported Go package that has a function of the method's name, lays its
// arguments out by the method's own parameters (#2048).
func TestCallOnPackageNamedGalaLocal(t *testing.T) {
	cases := []struct{ name, program, want string }{
		{"an argument passed by name", `package main

import "os"

struct Env(prefix string)

func (e Env) Getenv(name string) string = e.prefix + name

func show(os Env) = Println(os.Getenv(name = "HOME"))

func main() {
    show(Env("env:"))
    Println(os.Getpid() > 0)
}
`, `os.Getenv("HOME")`},
		{"an untyped lambda for a generic function", `package main

import "slices"

struct Finder(base int)

func (s Finder) IndexFunc(xs []int, f func(int) bool) int = s.base + slices.IndexFunc(xs, f)

func find(slices Finder, xs []int) int = slices.IndexFunc(xs, (x) => x > 1)

func main() = Println(find(Finder(10), nil))
`, "slices.IndexFunc(xs, func(x int) bool {"},
		{"a generic call as the argument", `package main

import "math/rand"

struct Dice(base int64)

func (d Dice) Int63n(n int64) int64 = d.base + n

func same[T any](x T) T = x

func roll(rand Dice) = Println(rand.Int63n(same(5)))

func main() {
    roll(Dice(10))
    Println(rand.Intn(1))
}
`, "rand.Int63n(same[int64](5))"},
		{"a method with other parameters is left alone", `package main

import "os"

struct Env(prefix string)

func (e Env) Getenv(n int) string = s"${e.prefix}$n"

func same[T any](x T) T = x

func show(os Env) = Println(os.Getenv(same(5)))

func main() {
    show(Env("env:"))
    Println(os.Getpid() > 0)
}
`, "os.Getenv(same(5))"},
		{"a lambda for a parameter that is no function of the package's", `package main

import (
    "errors"
    "os"
)

func fail() error = errors.New("x")

struct Jobs(n int)

func (j Jobs) Getenv(f func()) {
    f()
}

func show(os Jobs) = os.Getenv(() => {
    fail()
})

func main() {
    show(Jobs(1))
    Println(os.Getpid() > 0)
}
`, "os.Getenv(func() {"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := newTranspiler().Transpile(tc.program, "")
			require.NoError(t, err)
			assert.Contains(t, out, tc.want)
		})
	}
}

// TestEarlyReturnReadsNoLaterBinding: a return whose type is settled at the end
// of the lambda is lowered again in the scope it was written in, where a name
// the block binds further down is not bound yet.
func TestEarlyReturnReadsNoLaterBinding(t *testing.T) {
	out, err := newTranspiler().Transpile(`package main

import "strings"

val rate = "abc"

func main() {
    val words = (b bool) => {
        if (b) {
            return Left(strings.Fields("a b").Size())
        }
        val strings = 5
        Right[int, int](strings)
    }
    val size = (b bool) => {
        if (b) {
            return Left(rate.Size())
        }
        val rate = 5
        Right[int, int](rate)
    }
    Println(words(true), words(false), size(true), size(false))
}
`, "")
	require.NoError(t, err)
	assert.Contains(t, out, `len(strings.Fields("a b"))`)
	assert.Contains(t, out, "utf8.RuneCountInString(rate")
}
