package analyzer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
)

// A package's exported `embed val` names reach its importers through every
// form its metadata takes: the projection kept in memory, and the analysis
// cache, through the codec and back (#1499).
func TestEmbedValNamesSurviveCaching(t *testing.T) {
	r := &transpiler.RichAST{PackageName: "lib", EmbedValNames: []string{"Banner", "Reader"}}

	assert.Equal(t, r.EmbedValNames, projectOwnRichAST(r).EmbedValNames, "in-memory projection")

	blob, err := encodeCachedRichAST(toCachedRichAST(r, "deps", nil))
	require.NoError(t, err)
	cached, err := decodeCachedRichAST(blob)
	require.NoError(t, err)
	assert.Equal(t, r.EmbedValNames, fromCachedRichAST(cached).EmbedValNames, "analysis cache")
}
