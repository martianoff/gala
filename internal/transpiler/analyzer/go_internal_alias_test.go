package analyzer

import (
	"go/token"
	"go/types"
	"testing"

	"martianoff/gala/internal/transpiler"

	"github.com/stretchr/testify/assert"
)

// TestInternalAliasSpelledByName covers a Go library's exported alias of a
// type of its internal package (`type Options = opts.Options`): it is typed
// by its own name, which GALA code can import, and its record keeps the
// target (#1509), as does an alias of it. An alias whose target any package can import, an
// unexported one, and one in an internal package itself stay their target.
func TestInternalAliasSpelledByName(t *testing.T) {
	opts := types.NewPackage("example.com/lib/internal/opts", "opts")
	target := types.NewNamed(types.NewTypeName(token.NoPos, opts, "Options", nil),
		types.NewStruct([]*types.Var{types.NewField(token.NoPos, opts, "N", types.Typ[types.Int], false)}, nil), nil)
	public := types.NewPackage("example.com/pub", "pub")
	plain := types.NewNamed(types.NewTypeName(token.NoPos, public, "Plain", nil), types.Typ[types.Int], nil)
	lib := types.NewPackage("example.com/lib", "lib")
	inner := types.NewPackage("example.com/lib/internal/more", "more")
	alias := func(pkg *types.Package, name string, of types.Type) *types.Alias {
		a := types.NewAlias(types.NewTypeName(token.NoPos, pkg, name, nil), of)
		pkg.Scope().Insert(a.Obj())
		return a
	}

	options := alias(lib, "Options", target)
	assert.True(t, spelledAsAlias(options))
	want := transpiler.NamedType{Package: "lib", Name: "Options", ImportPath: "example.com/lib"}
	assert.Equal(t, want, goTypeToTranspilerType(options))
	assert.Equal(t, transpiler.PointerType{Elem: want}, spelledGoType(types.NewPointer(options)))
	assert.True(t, spellsExactly(types.NewPointer(options)))
	assert.True(t, importableFrom(options, nil))

	// An alias of that alias, even an unexported one in another package,
	// reaches it and is written by its name.
	cfg := alias(public, "cfg", options)
	assert.Equal(t, want, goTypeToTranspilerType(cfg))
	assert.True(t, importableFrom(cfg, nil))

	for _, other := range []*types.Alias{
		alias(lib, "Plain", plain),
		alias(lib, "options", target),
		alias(inner, "Options", target),
	} {
		assert.False(t, spelledAsAlias(other), other.Obj().Name())
		assert.NotEqual(t, other.Obj().Pkg().Name(), goTypeToTranspilerType(other).GetPackage(), other.Obj().Name())
	}

	info := transpiler.NewGoTypeInfo()
	extractPackageInfo(lib, info, false)
	assert.Equal(t, transpiler.NamedType{Package: "opts", Name: "Options", ImportPath: "example.com/lib/internal/opts"},
		info.TypeAliases["lib.Options"], "the record keeps the target")
}
