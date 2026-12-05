package transformer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConstraintCoreTypeBeforeConstants pins #1362 item 4: as for a Go callee,
// the core type of a GALA function's, method's, generic struct's or sealed
// type's constraint binds the type
// parameters it names before an untyped constant does. `fold(floats, 0, f)`
// with `S SliceOf[E]` takes E from floats (float64), not from 0 (int), so the
// lambda is lowered against float64 and Go accepts the call.
func TestConstraintCoreTypeBeforeConstants(t *testing.T) {
	const bridge = `package main

type SliceOf[E any] interface {
	~[]E
}
`
	cases := []struct {
		name, call, want string
	}{
		{"a GALA function", "fold(floats, 0, (a, b) => a + b)", "fold(floats, 0, func(a float64, b float64) float64"},
		{"a GALA method", "Ops().Fold(floats, 0, (a, b) => a + b)", "func(a float64, b float64) float64"},
		{"a constant before the typed argument", "flip(0, floats, (a, b) => a + b)", "func(a float64, b float64) float64"},
		{"a generic struct", "Acc(floats, 0, (a, b) => a + b).z", "func(a float64, b float64) float64"},
		{"a generic sealed variant", "Reduce(floats, 0, (a, b) => a + b)", "func(a float64, b float64) float64"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "bridge.go"), []byte(bridge), 0o600))
			src := `package main

import "martianoff/gala/go_interop"

func fold[S SliceOf[E], E any](s S, z E, f func(E, E) E) E = f(z, z)

func flip[S SliceOf[E], E any](z E, s S, f func(E, E) E) E = f(z, z)

struct Ops()

func (o Ops) Fold[S SliceOf[E], E any](s S, z E, f func(E, E) E) E = f(z, z)

struct Acc[S SliceOf[E], E any](s S, z E, f func(E, E) E)

sealed type Job[S SliceOf[E], E any] {
    case Reduce(s S, z E, f func(E, E) E)
}

func main() {
    val floats = go_interop.SliceOf(1.5, 2.5)
    Println(` + c.call + `)
}
`
			mainPath := filepath.Join(dir, "main.gala")
			require.NoError(t, os.WriteFile(mainPath, []byte(src), 0o600))
			out, err := newForbiddenBuiltinTranspiler().Transpile(src, mainPath)
			require.NoError(t, err)
			assert.Contains(t, out, c.want)
			assert.NotContains(t, out, "func(a int, b int) int")
		})
	}
}
