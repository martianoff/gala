package analyzer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
)

// A package's exported `embed val`s, with their types, reach its importers
// through every form its metadata takes: the projection kept in memory, and
// the analysis cache, through the codec and back (#1499, #1502).
func TestEmbedExportsSurviveCaching(t *testing.T) {
	r := &transpiler.RichAST{PackageName: "lib", EmbedExports: map[string]string{"Banner": "string", "Assets": "EmbeddedFS"}}

	assert.Equal(t, r.EmbedExports, projectOwnRichAST(r).EmbedExports, "in-memory projection")

	blob, err := encodeCachedRichAST(toCachedRichAST(r, "deps", nil))
	require.NoError(t, err)
	cached, err := decodeCachedRichAST(blob)
	require.NoError(t, err)
	assert.Equal(t, r.EmbedExports, fromCachedRichAST(cached).EmbedExports, "analysis cache")
}
