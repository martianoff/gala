package transformer

import (
	"go/ast"

	"martianoff/gala/internal/transpiler"
)

// lowerLocalTypeDecl lowers d, a type declared inside a function body.
//
// A local struct is constructed like a top-level one — `Inner(1)`,
// `Inner(N = 1)` — so it gets the metadata a top-level struct has from the
// analyzer: its field layout and a TypeMetadata, keyed by its bare name. The
// bare key is an exact match, so inside its block the local type answers for
// its name ahead of a package-level type of the same name, as Go's scoping
// says it must. (A package-level type is keyed `pkg.Name`, except in package
// main, where its key is the bare name too: scopeLocalTypeName saves and
// restores it, so the shadowing holds there as well.)
//
// Everything registered here is scoped to the enclosing block: popping the
// block's scope puts back what the declaration replaced, so the type is not
// seen after its block, and a same-named type in another function is a
// declaration of its own.
//
// Go has no methods on a local type, so only the type itself is emitted,
// without the Copy/Equal/Unapply methods a top-level struct gets (copy and
// pattern matching lower inline instead).
func (t *galaASTTransformer) lowerLocalTypeDecl(d typeDecl) (ast.Decl, error) {
	decls, err := t.lowerTypeDecl(d, true)
	if err != nil || len(decls) == 0 {
		return nil, err
	}
	return decls[0], nil
}

// declareLocalType scopes d's name to the current block and, for a struct,
// registers its TypeMetadata. It runs before the fields are lowered, so a
// field naming the type itself (`next Option[Node]`) resolves to it; the
// field layout is filled in once they are (see lowerTypeDecl).
func (t *galaASTTransformer) declareLocalType(d typeDecl) *transpiler.TypeMetadata {
	t.scopeLocalTypeName(d.name)
	if d.kind != structTypeDecl {
		return nil
	}
	meta := &transpiler.TypeMetadata{
		Name:    d.name,
		Package: t.packageName,
		Methods: map[string]*transpiler.MethodMetadata{},
	}
	for _, p := range d.typeParams {
		meta.TypeParams = append(meta.TypeParams, p.name)
	}
	t.typeMetas[d.name] = meta
	return meta
}

// constrainLocalType records in meta, a local struct's metadata, the
// constraints of its type parameters, once they are bound (bindTypeParams).
func (t *galaASTTransformer) constrainLocalType(meta *transpiler.TypeMetadata) {
	for _, p := range meta.TypeParams {
		if c, ok := t.typeParamConstraints[p]; ok {
			if meta.TypeParamConstraints == nil {
				meta.TypeParamConstraints = map[string]transpiler.Type{}
			}
			meta.TypeParamConstraints[p] = c
		}
	}
}

// scopeLocalTypeName clears the transformer's bare-name entries for name, and
// has the current scope put them back when it is popped. The declaration then
// registers its own entries over a clean slate: a local struct does not keep
// an outer alias of its name, nor a local alias an outer struct's fields.
// The scope records name, so a top-level alias of the name declared further
// down is not bound over it (bindForwardAliases).
func (t *galaASTTransformer) scopeLocalTypeName(name string) {
	if t.currentScope == nil {
		return
	}
	hides := localType{alias: t.typeAliases[name], declared: t.packageDeclaresType(name)}
	t.currentScope.onPop = append(t.currentScope.onPop,
		saveEntry(t.structFields, name),
		saveEntry(t.structFieldTypes, name),
		saveEntry(t.writtenFields, name),
		saveEntry(t.markedAliases, name),
		saveEntry(t.structImmutFields, name),
		saveEntry(t.typeMetas, name),
		saveEntry(t.typeAliases, name),
	)
	// A top-level alias declared further down whose target names it
	// (`type W T2` beside a local `type T2 string`) means the top-level type,
	// which the local one hides here: it is left unknown, as before it is
	// declared (#1661).
	t.currentScope.onPop = append(t.currentScope.onPop, t.unbindForwardAliasesNaming(name)...)
	if t.currentScope.localTypes == nil {
		t.currentScope.localTypes = map[string]localType{}
	}
	t.currentScope.localTypes[name] = hides
}

// localType is what a type declared in a block hides under its name: whether
// the package declares a type of the name, and what the name means as an alias,
// nil when it is none.
type localType struct {
	alias    transpiler.Type
	declared bool
}

// hiddenByLocalType is what the outermost type a block in scope declares as
// name hides, the package's own type of the name if it has one. The blocks a
// default value is used in count too: their types answer for a name in the
// transformer's tables while the default is lowered. ok is false when no block
// declares name.
func (t *galaASTTransformer) hiddenByLocalType(name string) (hides localType, ok bool) {
	for s := t.currentScope; s != nil; s = s.parent {
		if l, declares := s.localTypes[name]; declares {
			hides, ok = l, true
		}
	}
	return hides, ok
}

// isLocalStruct reports whether name is a struct declared in a block in scope,
// not an alias, which has the fields and methods of the type it names.
func (t *galaASTTransformer) isLocalStruct(name string) bool {
	return t.isLocalTypeName(name) && t.typeMetas[name] != nil
}

// isLocalTypeName reports whether a type declaration in a block in scope
// declares name.
func (t *galaASTTransformer) isLocalTypeName(name string) bool {
	for s := t.skipUseSite(t.currentScope); s != nil; s = t.skipUseSite(s.parent) {
		if _, declares := s.localTypes[name]; declares {
			return true
		}
	}
	return false
}

// saveEntry deletes m[key] and returns a func that puts m[key] back to what it
// was: its old value, or absent.
func saveEntry[V any](m map[string]V, key string) func() {
	old, had := m[key]
	delete(m, key)
	return func() {
		if had {
			m[key] = old
		} else {
			delete(m, key)
		}
	}
}
