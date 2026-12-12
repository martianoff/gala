package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPositionalCtorAnyFieldKeepsApplyParam pins that a full positional
// literal's field that may hold a function (`any`) keeps the companion
// Apply's function parameter as the argument's slot: a lambda or placeholder
// there is typed by it. Only a field known to hold no function takes its own
// type where Apply takes a function (#1733).
func TestPositionalCtorAnyFieldKeepsApplyParam(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const decls = "package main\n\nstruct Holder(V any)\n\nfunc (h Holder) Apply(f func(int) int) Holder = Holder(f)\n\n"
	tests := []struct {
		name, expr, want string
	}{
		{"lambda", "Holder((x) => x + 1)", "func(x int) int {"},
		{"placeholder", "Holder(_ * 2)", "func(__p0 int) int {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(decls+"func main() {\n    Println(\"\", "+tt.expr+")\n}\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, "Holder{V: std.NewImmutable[any]("+tt.want)
		})
	}
}
