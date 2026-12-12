package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConstantInSameNamedTypeParamSlot covers GALA-E0091 for a constant
// passed to a generic callee whose type parameter is bound to the enclosing
// declaration's type parameter of the same name (#1721): `ArrayOf(1)` filling
// an `Array[T]` in a `func b[T any]`. Substituting `T` → `T` left the
// parameter spelled as declared, which read as unbound, so the argument got
// no slot type and Go rejected the generated code. Values of T in that slot,
// and constants a constraint's types all hold, pass.
func TestConstantInSameNamedTypeParamSlot(t *testing.T) {
	trans := newDefaultsTranspiler()

	const msg = "the constant 1 cannot be T, the type expected here: T is constrained by any"
	rejected := []struct{ name, src string }{
		{"an imported variadic function, dot-imported", `import . "martianoff/gala/collection_immutable"

func b[T any](z T) Array[T] = ArrayOf(1)`},
		{"an imported variadic function, qualified", `import "martianoff/gala/collection_immutable"

func b[T any](z T) collection_immutable.Array[T] = collection_immutable.ArrayOf(1)`},
		{"a constant after a value of T", `import . "martianoff/gala/collection_immutable"

func b[T any](z T) Array[T] = ArrayOf(z, 1)`},
		{"a local variadic function", `func wraps[T any](us ...T) Option[T] = None[T]()

func b[T any](z T) Option[T] = wraps(1)`},
		{"a local function", `func one[T any](u T) Option[T] = Some(u)

func b[T any](z T) Option[T] = one(1)`},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0091")
			assert.Contains(t, err.Error(), msg)
		})
	}

	accepted := []string{
		`import . "martianoff/gala/collection_immutable"

func b[T any](z T) Array[T] = ArrayOf(z, z)`,
		`import . "martianoff/gala/collection_immutable"

func b[T int64](z T) Array[T] = ArrayOf(1, z)`,
		`func one[T any](u T) Option[T] = Some(u)

func b[T any](z T) Option[T] = one(z)`,
	}
	for _, src := range accepted {
		_, err := trans.Transpile("package main\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
