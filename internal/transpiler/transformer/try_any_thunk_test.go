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
