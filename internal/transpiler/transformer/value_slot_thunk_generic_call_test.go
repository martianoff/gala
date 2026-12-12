package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestValueSlotThunkGenericCall pins that a generic call filling a plain
// value slot of its parameter's thunk type (a result, a val, a branch of
// one) takes the argument as a by-name value of the slot's type: only an
// argument's slot takes a value by name, so there the call's own result is
// passed by name, as before. The value-slot cases used to fail go build
// (#1760).
//
// Every output also goes through the package's Go type-check oracle.
func TestValueSlotThunkGenericCall(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want string
	}{
		{
			"result",
			"func f(g GThunk[int]) GThunk[int] = run(g)",
			"return run(func() GThunk[int] {",
		},
		{
			"branch of a result",
			"func f(g GThunk[int], c bool) GThunk[int] = if (c) run(g) else g",
			"return run(func() GThunk[int] {",
		},
		{
			"annotated val",
			"func f(g GThunk[int]) GThunk[int] {\n    val h GThunk[int] = run(g)\n    return h\n}",
			"var h GThunk[int] = run(func() GThunk[int] {",
		},
		{
			"call gives the slot's thunk",
			"func f(g GThunk[GThunk[int]]) GThunk[int] = run(g)",
			"return run(g)",
		},
		{
			"argument's slot",
			"func outer(g GThunk[int]) int = g()\nfunc f(g GThunk[int]) int = outer(run(g))",
			"return outer(func() int {",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(tryByNameDecls+tt.input+"\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}
