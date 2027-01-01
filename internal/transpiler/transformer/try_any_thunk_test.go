package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTryAnyThunkFailsWithItsGoCall: in a Try[any] thunk a Go call's error is
// the Failure, also beside a return of a Try, which is a value like any other.
func TestTryAnyThunkFailsWithItsGoCall(t *testing.T) {
	const program = `package main

import "strconv"

func parse(s string) Try[any] = Try[any](() => {
    if (s == "") {
        return Success(0)
    }
    CALL
})

func main() = Println(parse("x").IsFailure())
`
	for _, call := range []string{"return strconv.Atoi(s)", "return (strconv.Atoi(s))", "(strconv.Atoi(s))"} {
		t.Run(call, func(t *testing.T) {
			out, err := newTranspiler().Transpile(strings.Replace(program, "CALL", call, 1), "")
			require.NoError(t, err)
			assert.Contains(t, out, "panic(")
			assert.NotContains(t, out, "GoTry(")
		})
	}
}

// TestTryThunkKeepsTheTryItsResultTakes: a Go call in parentheses stays a Try
// in a thunk whose result is a Try of the call's value, a type parameter's too.
func TestTryThunkKeepsTheTryItsResultTakes(t *testing.T) {
	const program = `package main

import (
    "errors"
    "strconv"
)

func attempt[T any](f func() (T, error)) Try[Try[T]] = Try[Try[T]](() => (f()))

func orElse[T any](c bool, x T, f func() (T, error)) Try[Try[T]] = Try(() => {
    if (c) {
        return Success(x)
    }
    (f())
})

func parse(s string) string {
    val r = Try(() => {
        if (s == "") {
            return Failure(errors.New("empty"))
        }
        (strconv.Atoi(s))
    })
    return s"$r"
}

func main() {
    Println(parse("3"))
    Println(attempt(() => strconv.Atoi("3")).IsSuccess(), orElse(false, 1, () => strconv.Atoi("3")).IsSuccess())
}
`
	out, err := newTranspiler().Transpile(program, "")
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(out, "GoTry(f())"), out)
	assert.Contains(t, out, "GoTry(strconv.Atoi(s))")
}
