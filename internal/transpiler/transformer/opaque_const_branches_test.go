package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOpaqueConstBranches pins that an if-expression whose branches are
// untyped constants takes the opaque slot's type, as Go converts each
// constant, so its closure is typed by the opaque type, never `func() int`
// returned where the opaque type is expected (#1659).
func TestOpaqueConstBranches(t *testing.T) {
	const header = `package main

opaque type Millis int64

func apply(f func(int) Millis) Millis = f(2)

`
	tests := []struct{ name, decls, body string }{
		{"a function result", "func pick(c bool) Millis = if (c) 1 else 0\n", "Println(pick(true))"},
		{"a val", "", "val c = true\n    val m Millis = if (c) 1 else 0\n    Println(m)"},
		{"a lambda's result", "", "Println(apply((x) => if (x > 0) 1 else 0))"},
		{"a placeholder lambda's result", "", "Println(apply(if (_ > 0) 1 else 0))"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.decls+"\nfunc main() {\n    "+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.NotContains(t, out, "func() int {")
		})
	}
}
