package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRespelledDefaultErrors: an error in a left-out default names the type
// parameters of the call, not the spelling they have while it is lowered.
func TestRespelledDefaultErrors(t *testing.T) {
	_, err := newTranspiler().Transpile(`package main

func f[A any, B any](a A, b B, o A = Some(1)) A = o

func g[A any, B any](a A, b B) B = f(b, a)

func main() {}
`, "")
	require.ErrorContains(t, err, "cannot be B")
	assert.NotContains(t, err.Error(), "_gala_")
}
