package transformer_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConstraintCoreTypeBeforeConstants pins #1362 item 4: as for a Go callee,
// the core type of the constraint on a GALA function's, method's, generic
// struct's or sealed type's type parameter binds the type parameters it names
// before an untyped constant does. `fold(floats, 0, f)` with `S SliceOf[E]`
// takes E from floats (float64), not from 0 (int), so the lambda is lowered
// against float64 and Go accepts the call.
func TestConstraintCoreTypeBeforeConstants(t *testing.T) {
	const bridge = `package main

type SliceOf[E any] interface {
	~[]E
}

type Floats []float64

func MakeS[S ~[]E, E any](e E) S { return S{e} }
`
	cases := []struct {
		name, call, want string
	}{
		{"a GALA function", "fold(floats, 0, (a, b) => a + b)", "fold(floats, 0, func(a float64, b float64) float64"},
		{"a GALA method", "Ops().Fold(floats, 0, (a, b) => a + b)", "func(a float64, b float64) float64"},
		{"a constant before the typed argument", "flip(0, floats, (a, b) => a + b)", "func(a float64, b float64) float64"},
		{"a generic struct", "Acc(floats, 0, (a, b) => a + b).z", "func(a float64, b float64) float64"},
		{"a generic sealed variant", "Reduce(floats, 0, (a, b) => a + b)", "func(a float64, b float64) float64"},
		{"a written type argument", "mk[Floats](0, (a, b) => a + b), floats", "func(a float64, b float64) float64"},
		{"a constant passed by name", "foldBy(floats, 0, (a, b) => a + b)", "func(a float64, b float64) float64"},
		{"a generic struct without a lambda", "Pair(floats, 0).z", "Pair[[]float64, float64]"},
		{"a generic sealed variant without a lambda", "Pick(floats, 0)", "[[]float64, float64]"},
		{"S given by the slot", "takeFloats(build(0, (x) => x / 2)), floats", "func(x float64) float64"},
		{"a GALA alias of the constraint", "foldA(floats, 0, (a, b) => a + b)", "func(a float64, b float64) float64"},
		// No untyped constant: the constraints still bind E (#1577).
		{"a named-argument sealed variant without a constant", "Hold(s = floats, n = None())", "None[float64]"},
		{"a positional sealed variant without a constant", "Hold(floats, None())", "None[float64]"},
		{"a sealed variant with a lambda and no constant", "Each(floats, (x) => x / 2)", "func(x float64) float64"},
		{"a positional generic struct without a constant", "Opt(floats, None()).n", "None[float64]"},
		{"a named-argument generic struct without a constant", "Opt(s = floats, n = None()).n", "None[float64]"},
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

func mk[S SliceOf[E], E any](z E, f func(E, E) E) E = f(z, z)

func foldBy[S SliceOf[E], E any](s S, dflt func() E, f func(E, E) E) E = f(dflt(), dflt())

func build[S SliceOf[E], E any](z E, f func(E) E) S = MakeS[S, E](f(z))

func takeFloats(xs Floats) Floats = xs

type SOf[X any] SliceOf[X]

sealed type Box[S SliceOf[E], E any] {
    case Hold(s S, n Option[E])
}

sealed type Work[S SliceOf[E], E any] {
    case Each(s S, f func(E) E)
}

struct Opt[S SliceOf[E], E any](s S, n Option[E])

func foldA[S SOf[E], E any](s S, z E, f func(E, E) E) E = f(z, z)

struct Pair[S SliceOf[E], E any](s S, z E)

sealed type Choice[S SliceOf[E], E any] {
    case Pick(s S, z E)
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
			assert.NotContains(t, out, "float64, int]")
		})
	}
}
