package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCopyForPointer covers GALA-E0153: Copy on a pointer to a struct is a
// copy of the struct, and used where the pointer's type is expected it
// failed go build (#1812). A copy used as the struct, or bound to a var
// whose address is taken, passes.
func TestCopyForPointer(t *testing.T) {
	const header = `package main

struct Cfg(Level int)

struct Box[T any](V T)

func take(p *Cfg) int = p.Level

`
	rejected := []struct {
		name, src, msg string
	}{
		{"an expression body with overrides", `func f(r *Cfg) *Cfg = r.Copy(Level = 2)`,
			"r.Copy(Level = 2) is a Cfg, a copy of the struct the pointer points to, not a *Cfg"},
		{"a return statement without overrides", `func f(r *Cfg) *Cfg {
    return r.Copy()
}`, "r.Copy() is a Cfg"},
		{"an argument", `func f(r *Cfg) int = take(r.Copy(Level = 3))`, "r.Copy(Level = 3) is a Cfg"},
		{"a typed val", `func f(r *Cfg) *Cfg {
    val p *Cfg = r.Copy()
    p
}`, "r.Copy() is a Cfg"},
		{"a multiple assignment", `func f(r *Cfg) int {
    var a = r
    var n = 0
    a, n = r.Copy(Level = 2), 1
    a.Level + n
}`, "r.Copy(Level = 2) is a Cfg"},
		{"a tail call", `func f(r *Cfg, n int) *Cfg = if (n == 0) r else f(r.Copy(Level = n), n - 1)`, "r.Copy(Level = n) is a Cfg"},
		{"a generic struct", `func f(b *Box[int]) *Box[int] = b.Copy(V = 1)`, "b.Copy(V = 1) is a Box[int]"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := newAliasExpectedTranspiler().Transpile(header+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0153")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []string{
		`func f(r *Cfg) Cfg = r.Copy(Level = 2)`,
		`func f(r Cfg) Cfg = r.Copy(Level = 2)`,
		`func f(r *Cfg) *Cfg {
    var c = r.Copy(Level = 3)
    &c
}`,
		`func f(r *Cfg) int = r.Copy(Level = 3).Level`,
		`func f(r *Cfg) int = take(r)`,
		`func f(b *Box[int]) Box[int] = b.Copy()`,
	}
	for _, src := range accepted {
		_, err := newAliasExpectedTranspiler().Transpile(header+src+"\n", "")
		require.NoError(t, err, src)
	}
}
