package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestByNameBranchErrors checks that an if passed by name whose branches the
// thunk's result cannot type keeps its GALA error: a result the call leaves to
// Go, and one that is a function itself.
func TestByNameBranchErrors(t *testing.T) {
	const program = `package main

func tagged[A any, T any](a A, x func() Option[T]) T = x().Get()

func run(x func() func() Option[int]) Option[int] = x()()

func main() {
    val b = 1 > 2
    Println(CALL)
}
`
	tests := []struct {
		name, call string
		code       galaerr.ErrorCode
	}{
		{"a type argument left to Go", `tagged("k", if (b) None() else Some(1)) + 1`, galaerr.CodeSealedVariantUninferred},
		{"a function result", "run(if (b) () => None() else () => Some(1))", galaerr.CodeSealedVariantUninferred},
	}
	trans := newTranspiler()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trans.Transpile(strings.Replace(program, "CALL", tt.call, 1), "")
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, tt.code, semErr.Code, "%v", err)
		})
	}
}
