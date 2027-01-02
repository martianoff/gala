package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOwnGoTypeConversionInLibrary covers a call of a type from the
// package's own .go file on one argument once GALA gives the type a method:
// a Go conversion in a library as in main (#1447). The method gives the type
// GALA metadata without fields, which the library read as a struct of zero
// fields (GALA-E0082).
func TestOwnGoTypeConversionInLibrary(t *testing.T) {
	const goSrc = "type Tagged []string\n\ntype Span struct{ From, To int }\n\ntype Bounds struct{ From, To int }\n"
	const galaSrc = "import \"martianoff/gala/go_interop\"\n\n" +
		"func (g Tagged) Count() int = g.Size()\n\n" +
		"func (s Span) Width() int = s.To - s.From\n\n" +
		"func n() int = Tagged(go_interop.SliceOf(\"t\")).Count()\n\n" +
		"func w(b Bounds) int = Span(b).Width()\n"
	for _, layout := range []struct{ dir, pkg, main string }{
		{".", "main", "\nfunc main() {\n    Println(n() + w(Bounds(From = 1, To = 2)))\n}\n"},
		{"lib", "lib", ""},
	} {
		t.Run(layout.pkg, func(t *testing.T) {
			files, galaFile := samePackageModule(layout.dir,
				"package "+layout.pkg+"\n\n"+goSrc,
				"package "+layout.pkg+"\n\n"+galaSrc+layout.main)
			out, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
			assert.Contains(t, out, `Tagged(go_interop.SliceOf("t")).Count()`)
			assert.Contains(t, out, "Span(b).Width()")
		})
	}
}

// TestUnnamedReceiverParamOfOwnGoType: each `_` of a receiver is a parameter
// of its own where the type is declared in the package's .go file, main's too
// (#1991).
func TestUnnamedReceiverParamOfOwnGoType(t *testing.T) {
	const goSrc = "type Pair[K, W any] struct {\n\tKey K\n\tVal W\n}\n"
	const galaSrc = "func (p Pair[_, _]) Two() int = 2\n\n" +
		"func (p Pair[_, W]) Only[U any](f func(W) U) U = f(p.Val)\n\n" +
		"func n(p Pair[string, int]) int = p.Two() + p.Only((v) => v + 1)\n"
	for _, layout := range []struct{ dir, pkg, main string }{
		{".", "main", "\nfunc main() = Println(n(Pair[string, int](Key = \"k\", Val = 1)))\n"},
		{"lib", "lib", ""},
	} {
		t.Run(layout.pkg, func(t *testing.T) {
			files, galaFile := samePackageModule(layout.dir,
				"package "+layout.pkg+"\n\n"+goSrc,
				"package "+layout.pkg+"\n\n"+galaSrc+layout.main)
			out, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
			assert.Contains(t, out, "func (p Pair[_gala_wild_1, _gala_wild_2]) Two() int")
			assert.Contains(t, out, "p Pair[_gala_wild_1, W]")
			assert.NotContains(t, out, "any any")
		})
	}
}
