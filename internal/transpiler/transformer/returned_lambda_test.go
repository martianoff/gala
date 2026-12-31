package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestReturnedLambdaErrors checks that a lambda a lambda argument returns keeps
// a GALA error where its slot does not type it: one with no value where a
// result is taken, and one whose parameter nothing gives a type.
func TestReturnedLambdaErrors(t *testing.T) {
	const program = `package main

func pipe3[A any, B any, C any](f func(A) B, h func(A) func(B) C, a A) C = h(a)(f(a))

func open[A any, B any, C any](h func(A) func(B) C, a A) int = 1

func main() {
    CALL
}
`
	trans := newTranspiler()
	_, err := trans.Transpile(strings.Replace(program, "CALL", "pipe3((x int) => x + 1, (x int) => (b) => Println(b), 3)", 1), "")
	require.ErrorContains(t, err, "this lambda has no value")
	_, err = trans.Transpile(strings.Replace(program, "CALL", "Println(open((x int) => (b) => b, 3))", 1), "")
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeUntypedLambdaParam, semErr.Code, "%v", err)
}
