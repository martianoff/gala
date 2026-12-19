package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTypeParamArgsDisagree covers GALA-E0152: two arguments of a generic
// function, each of a certain predeclared type, fill parameters typed by the
// same bare type parameter with different types (#1800). Go infers the type
// parameter from the first and rejected the other in the generated code.
// Constants, values of one type, a written type argument and values whose
// types GALA does not know as Go does pass.
func TestTypeParamArgsDisagree(t *testing.T) {
	const header = `package main

val Limit = 2

func both[T any](a T, b T) T = b

func pair[A any, B any](a A, b B, c A) A = c

func someInt() int = 2

`
	rejected := []struct {
		name, src, msg, hint string
	}{
		{"a package val and a local val", `func f() {
    val z = 1.5
    Println(both(Limit, z))
}`, "z is a float64, but T of both is already an int from Limit", "e.g. `float64(Limit)`"},
		{"two locals", `func f() {
    val y = 2
    val z = 1.5
    Println(both(y, z))
}`, "z is a float64, but T of both is already an int from y", "e.g. `float64(y)`"},
		{"a call and a parameter", `func f(s string) string = both(someInt(), s)`,
			"s is a string, but T of both is already an int from someInt()", "hint: pass values of one type"},
		{"one of two type parameters", `func f(n int64, s string, m int) int64 = pair(n, s, m)`,
			"m is an int, but A of pair is already an int64 from n", "e.g. `int(n)`"},
		{"a conversion", `func f(n int) float64 = pair(float64(n), "s", n)`,
			"n is an int, but A of pair is already a float64 from float64(n)", "e.g. `int(float64(n))`"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newAliasExpectedTranspiler().Transpile(header+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0152")
			assert.Contains(t, err.Error(), tc.msg)
			assert.Contains(t, err.Error(), tc.hint)
		})
	}

	accepted := []string{
		`func f() int = both(Limit, 3)`,
		`func f() float64 {
    val z = 1.5
    both(z, 2)
}`,
		`func f() int = both(Limit, someInt())`,
		`func f(n int) float64 = both(float64(n), 1.5)`,
		`func f(n int) float64 = both[float64](float64(n), 1.5)`,
		`func f(e error) error = both(e, e)`,
		`func f(b byte) uint8 = both(b, uint8(1))`,
		`func f(n int, s string) int = pair(n, s, 3)`,
	}
	for _, src := range accepted {
		_, err := newAliasExpectedTranspiler().Transpile(header+src+"\n", "")
		require.NoError(t, err, src)
	}
}
