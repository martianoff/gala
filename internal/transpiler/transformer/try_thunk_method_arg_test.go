package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTryThunkMethodArg pins that a fallible Go call passed by name to a
// method shaped like Try is its thunk, as it is for a function of the same
// shape: the thunk returns the call's value and panics on its error, which
// the Try turns into the Failure (#1570). A method of another shape still
// reports the call as GALA-E0049, and so does a val bound to the call, which
// is a Try in a thunk's slot as anywhere, and a call whose value is not the
// thunk's result.
func TestTryThunkMethodArg(t *testing.T) {
	const header = `package main

import (
    "bufio"
    "os"
    "strconv"
    "strings"
)

struct Runner(n int)

func (r Runner) Attempt(f func() int) Try[int] = Try(f)

func (r Runner) Gen[T any](f func() T) Try[T] = Try(f)

func (r Runner) Run(f func() int) int = f()

func (r Runner) Two(n int, f func() int) Try[int] = Try(f)

struct Cell[T any](v T)

func (c Cell[T]) Attempt(f func() T) Try[T] = Try(f)

func attempt(f func() int) Try[int] = Try(f)

func (r Runner) Byte(f func() uint8) Try[uint8] = Try(f)

func (r Runner) Bytes(f func() []byte) Try[[]byte] = Try(f)

type R Try[int]

func (r Runner) AttemptR(f func() R) Try[R] = Try(f)

val top = strconv.Atoi("12")

func home() string = os.Getenv("HOME")

func reader() *bufio.Reader = bufio.NewReader(strings.NewReader("a"))

func main() {
    `
	const thunk = "func() int {\n\t\t_v0, _err := strconv.Atoi(\"12\")\n\t\tif _err != nil {\n\t\t\tpanic(_err)\n\t\t}\n\t\treturn _v0\n\t}"
	tests := []struct {
		name, body string
		wantErr    bool
	}{
		{"a method", `Println(Runner(1).Attempt(strconv.Atoi("12")))`, false},
		{"a method, passed by name", `Println(Runner(1).Attempt(f = strconv.Atoi("12")))`, false},
		{"a generic method", `Println(Runner(1).Gen(strconv.Atoi("12")))`, false},
		{"a generic receiver's method", `Println(Cell(1).Attempt(strconv.Atoi("12")))`, false},
		{"Try's Apply", `Println(Success(1).Apply(strconv.Atoi("12")))`, false},
		{"a method not returning Try", `Println(Runner(1).Run(strconv.Atoi("12")))`, true},
		{"a method of two parameters", `Println(Runner(1).Two(1, strconv.Atoi("12")))`, true},
		{"a val bound to the call, to a method", "val n = strconv.Atoi(\"12\")\n    Println(Runner(1).Attempt(n))", true},
		{"a val bound to the call, to a function", "val n = strconv.Atoi(\"12\")\n    Println(attempt(n))", true},
		{"a top-level val bound to the call", "Println(attempt(top))", true},
		{"a call whose value is not the thunk's, to a method", `Println(Runner(1).Attempt(os.ReadFile("p")))`, true},
		{"a call whose value is not the thunk's, to a function", `Println(attempt(os.ReadFile("p")))`, true},
		{"a method, the call in parentheses", `Println(Runner(1).Attempt((strconv.Atoi("12"))))`, false},
		{"a call whose value is not the thunk's slice", `Println(Runner(1).Bytes(strconv.Atoi("12")))`, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newAliasExpectedTranspiler().Transpile(header+tt.body+"\n}\n", "")
			if tt.wantErr {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "GALA-E0049")
				return
			}
			require.NoError(t, err)
			assert.Contains(t, got, thunk)
			assert.NotContains(t, got, "return std.GoTry(strconv.Atoi")
		})
	}
	// A call's `byte` is the thunk's `uint8`: Go spells one type two ways.
	t.Run("a call whose value is the thunk's under another name", func(t *testing.T) {
		got, err := newAliasExpectedTranspiler().Transpile(header+"Println(Runner(1).Byte(reader().ReadByte()))\n}\n", "")
		require.NoError(t, err)
		assert.Contains(t, got, "func() uint8 {\n\t\t_v0, _err := reader().ReadByte()")
	})
	// A thunk returning an alias of the call's very Try takes the Try.
	t.Run("a thunk returning an alias of the call's Try", func(t *testing.T) {
		got, err := newAliasExpectedTranspiler().Transpile(header+"Println(Runner(1).AttemptR(strconv.Atoi(\"12\")))\n}\n", "")
		require.NoError(t, err)
		assert.Contains(t, got, "return std.GoTry(strconv.Atoi(\"12\"))")
	})
}
