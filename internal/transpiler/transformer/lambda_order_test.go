package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLambdaOrderErrors checks the error a call reports when one of its
// lambdas finds no type argument and waits for another argument to give it:
// another argument's own mistake is reported as itself, and what a lambda
// lacks a type for is reported at the lambda that could not give it.
func TestLambdaOrderErrors(t *testing.T) {
	const decls = `package main

struct P(X Option[int])

func pick[T any](a Option[T], b func() Option[T]) Option[T] = a.OrElse(b())

func tri[A any, B any](h func(A, B) string, g func() Tuple[A, Option[B]], k func() B) string = h(g().V1, k())

func main() {
    Println(CALL)
}
`
	tests := []struct {
		name, call string
		code       galaerr.ErrorCode
	}{
		{"an unknown method", "pick(Some(1).Nope(), () => None())", galaerr.CodeUnknownMethod},
		{"a Go builtin", `pick(Some(len("a")), () => None())`, galaerr.CodeForbiddenGoBuiltin},
		{"nothing types the result", `tri((a, b) => s"$a $b", () => (1, None()), () => "x")`, galaerr.CodeSealedVariantUninferred},
		{"nothing types the parameter", "pick(None(), () => None())", galaerr.CodeSealedVariantUninferred},
	}
	trans := newTranspiler()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trans.Transpile(strings.Replace(decls, "CALL", tt.call, 1), "")
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, tt.code, semErr.Code, "%v", err)
		})
	}
}
