package transformer

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"martianoff/gala/internal/transpiler"
)

// TestHiddenOwnTypeIdentity pins that the package's type `T`, spelled with
// the package's name where the type parameter `T` hides it, is not the type
// parameter: a value of one is never taken for the other. Where no type
// parameter hides the name, the two spellings are the one type.
func TestHiddenOwnTypeIdentity(t *testing.T) {
	own := transpiler.NamedType{Package: "main", Name: "T"}
	param := transpiler.NamedType{Name: "T"}
	cases := []struct {
		name       string
		active     bool
		a, b       transpiler.Type
		same, know bool
	}{
		{"package type vs type parameter", true, own, param, false, true},
		{"type parameter vs package type", true, param, own, false, true},
		{"pointers to them", true, transpiler.PointerType{Elem: own}, transpiler.PointerType{Elem: param}, false, true},
		{"package type vs itself", true, own, own, true, true},
		{"no type parameter hides it", false, own, param, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tr := NewGalaASTTransformer().(*galaASTTransformer)
			tr.packageName = "main"
			tr.typeMetas["T"] = &transpiler.TypeMetadata{Name: "T", Package: "main"}
			if tc.active {
				tr.activeTypeParams["T"] = true
			}
			same, known := tr.identicalTypes(tc.a, tc.b)
			assert.Equal(t, tc.same, same)
			assert.Equal(t, tc.know, known)
		})
	}
}

// TestQualifyHiddenOwnNames pins which names of a package-scope type are
// spelled with the package's name inside a declaration: only a type of the
// package's that a type parameter in scope hides, never the declaring
// type's own parameter or a name the package declares no type of.
func TestQualifyHiddenOwnNames(t *testing.T) {
	named := func(n string) transpiler.Type { return transpiler.NamedType{Name: n} }
	tr := NewGalaASTTransformer().(*galaASTTransformer)
	tr.packageName = "main"
	tr.typeMetas["T"] = &transpiler.TypeMetadata{Name: "T", Package: "main"}
	tr.typeMetas["Box"] = &transpiler.TypeMetadata{Name: "Box", Package: "main"}
	tr.typeMetas["Own"] = &transpiler.TypeMetadata{Name: "Own", Package: "main", TypeParams: []string{"T"}}
	tr.activeTypeParams["T"] = true
	tr.activeTypeParams["U"] = true

	assert.Equal(t, transpiler.PointerType{Elem: transpiler.NamedType{Package: "main", Name: "T"}},
		tr.qualifyHiddenOwnNames(transpiler.PointerType{Elem: named("T")}, "Box"), "a hidden package type")
	assert.Equal(t, named("T"), tr.qualifyHiddenOwnNames(named("T"), "Own"), "the declaring type's own parameter")
	assert.Equal(t, named("U"), tr.qualifyHiddenOwnNames(named("U"), "Box"), "no package type of the name")

	delete(tr.activeTypeParams, "T")
	assert.Equal(t, named("T"), tr.qualifyHiddenOwnNames(named("T"), "Box"), "no type parameter hides it")
}
