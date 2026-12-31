package transformer

import (
	"errors"
	"go/ast"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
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
	outer := t.typeEntries(name)
	delete(t.structFields, name)
	delete(t.structFieldTypes, name)
	delete(t.writtenFields, name)
	delete(t.markedAliases, name)
	delete(t.structImmutFields, name)
	delete(t.typeMetas, name)
	delete(t.typeAliases, name)
	t.currentScope.onPop = append(t.currentScope.onPop, outer)
	if t.currentScope.outerTypes == nil {
		t.currentScope.outerTypes = map[string]func(){}
	}
	if _, again := t.currentScope.outerTypes[name]; !again {
		t.currentScope.outerTypes[name] = outer
	}
	// A top-level alias declared further down whose target names it
	// (`type W T2` beside a local `type T2 string`) means the top-level type,
	// which the local one hides here: it is left unknown, as before it is
	// declared (#1661).
	t.currentScope.onPop = append(t.currentScope.onPop, t.unbindForwardAliasesNaming(name)...)
	if t.currentScope.localTypes == nil {
		t.currentScope.localTypes = map[string]bool{}
	}
	t.currentScope.localTypes[name] = true
}

// isLocalStruct reports whether name is a struct declared in a block in scope,
// not an alias, which has the fields and methods of the type it names.
func (t *galaASTTransformer) isLocalStruct(name string) bool {
	return t.isLocalTypeName(name) && t.typeMetas[name] != nil
}

// typeEntries returns what puts the transformer's bare-name entries for the
// type name back to what they are now.
func (t *galaASTTransformer) typeEntries(name string) func() {
	restores := []func(){
		keepEntry(t.structFields, name),
		keepEntry(t.structFieldTypes, name),
		keepEntry(t.writtenFields, name),
		keepEntry(t.markedAliases, name),
		keepEntry(t.structImmutFields, name),
		keepEntry(t.typeMetas, name),
		keepEntry(t.typeAliases, name),
	}
	return func() {
		for _, restore := range restores {
			restore()
		}
	}
}

// hideUseSiteTypes makes each type name a block around the scope use declares
// mean what it means outside every such block, and returns what undoes it: a
// default is lowered at its use site, whose local types were not in scope
// where it was written.
func (t *galaASTTransformer) hideUseSiteTypes(use *scope) (undo func()) {
	outermost := map[string]func(){}
	for s := use; s != nil; s = s.parent {
		for name, outer := range s.outerTypes {
			outermost[name] = outer
		}
	}
	undos := make([]func(), 0, len(outermost))
	for name, outer := range outermost {
		undos = append(undos, t.typeEntries(name))
		outer()
	}
	return func() {
		for _, u := range undos {
			u()
		}
	}
}

// localTypePrefix starts the name a type declared in a block goes by while a
// default a call gives it to is lowered (localTypeNames).
const localTypePrefix = "_gala_local_"

// localTypeNames returns a name of its own for each type a block around the
// call being lowered declares, by the type's, when the call gives a default
// one of them, in its type arguments subst or those of its receiver's type:
// while the default is lowered, the type's name means the package's type. Nil
// when it gives none. A call in another default is given only the types that
// default's own blocks declare: the use site's have their names already. The
// names tell the two apart by how deep the call is nested in defaults.
func (t *galaASTTransformer) localTypeNames(subst map[string]transpiler.Type, recvType transpiler.Type) map[string]string {
	prefix := localTypePrefix
	for l := t.loweringDefault; l != nil; l = l.outer {
		prefix += localTypePrefix
	}
	var names map[string]string
	for s := t.skipUseSite(t.currentScope); s != nil; s = t.skipUseSite(s.parent) {
		for name := range s.localTypes {
			if names == nil {
				names = map[string]string{}
			}
			names[name] = prefix + name
		}
	}
	if names == nil {
		return nil
	}
	isLocal := func(name string) bool { return names[name] != "" }
	if gen, ok := recvType.(transpiler.GenericType); ok && slices.ContainsFunc(gen.Params, func(p transpiler.Type) bool { return typeNameMatches(p, isLocal) }) {
		return names
	}
	for _, arg := range subst {
		if typeNameMatches(arg, isLocal) {
			return names
		}
	}
	return nil
}

// renameTypes is typ with each bare type name renames maps replaced.
func renameTypes(typ transpiler.Type, renames map[string]string) transpiler.Type {
	subst := make(map[string]transpiler.Type, len(renames))
	for from, to := range renames {
		subst[from] = transpiler.NamedType{Name: to}
	}
	return transpiler.SubstituteTypeParams(typ, subst)
}

// renameEach is fields, field types by name, each through renameTypes.
func renameEach(fields map[string]transpiler.Type, renames map[string]string) map[string]transpiler.Type {
	renamed := make(map[string]transpiler.Type, len(fields))
	for field, typ := range fields {
		renamed[field] = renameTypes(typ, renames)
	}
	return renamed
}

// bindLocalTypeNames registers the types names maps (localTypeNames) under
// their other names too, and returns what undoes it.
func (t *galaASTTransformer) bindLocalTypeNames(names map[string]string) (undo func()) {
	var undos []func()
	for name, other := range names {
		undos = append(undos, t.typeEntries(other))
		if v, ok := t.structFields[name]; ok {
			t.structFields[other] = v
		}
		if v, ok := t.structImmutFields[name]; ok {
			t.structImmutFields[other] = v
		}
		if v, ok := t.structFieldTypes[name]; ok {
			t.structFieldTypes[other] = renameEach(v, names)
		}
		if v, ok := t.writtenFields[name]; ok {
			t.writtenFields[other] = renameEach(v, names)
		}
		if v, ok := t.typeAliases[name]; ok {
			t.typeAliases[other] = renameTypes(v, names)
		}
		if v, ok := t.markedAliases[name]; ok {
			t.markedAliases[other] = renameTypes(v, names)
		}
		if v, ok := t.typeMetas[name]; ok && v != nil {
			meta := *v
			meta.Name = other
			meta.Fields = renameEach(v.Fields, names)
			t.typeMetas[other] = &meta
		}
	}
	return func() {
		for _, u := range undos {
			u()
		}
	}
}

// unnameLocalTypes gives the types names maps (localTypeNames) their own names
// back in expr, a lowered default, and in what is recorded of its types.
func (t *galaASTTransformer) unnameLocalTypes(expr ast.Expr, names map[string]string) {
	own := make(map[string]string, len(names))
	for name, other := range names {
		own[other] = name
	}
	ast.Inspect(expr, func(n ast.Node) bool {
		if e, ok := n.(ast.Expr); ok {
			if typ, cached := t.exprTypeCache[e]; cached && !transpiler.IsUnusable(typ) {
				t.exprTypeCache[e] = renameTypes(typ, own)
			}
		}
		if id, ok := n.(*ast.Ident); ok && own[id.Name] != "" {
			id.Name = own[id.Name]
		}
		return true
	})
}

// spellLocalTypes is err with the names localTypeNames gives in its text as
// the source spells them.
func spellLocalTypes(err error) error {
	var se *galaerr.SemanticError
	if errors.As(err, &se) {
		se.Msg = strings.ReplaceAll(se.Msg, localTypePrefix, "")
		se.Hint = strings.ReplaceAll(se.Hint, localTypePrefix, "")
	}
	return err
}

// localTypeAt reports whether a block of the scopes from s up declares a type
// of the bare name name.
func localTypeAt(s *scope, name string) bool {
	for ; s != nil; s = s.parent {
		if s.localTypes[name] {
			return true
		}
	}
	return false
}

// isLocalTypeName reports whether a type declaration in a block in scope
// declares name.
func (t *galaASTTransformer) isLocalTypeName(name string) bool {
	for s := t.skipUseSite(t.currentScope); s != nil; s = t.skipUseSite(s.parent) {
		if s.localTypes[name] {
			return true
		}
	}
	return false
}

// saveEntry deletes m[key] and returns a func that puts m[key] back to what it
// was: its old value, or absent.
func saveEntry[V any](m map[string]V, key string) func() {
	restore := keepEntry(m, key)
	delete(m, key)
	return restore
}

// keepEntry returns a func that puts m[key] back to what it is now: its value,
// or absent.
func keepEntry[V any](m map[string]V, key string) func() {
	old, had := m[key]
	return func() {
		if had {
			m[key] = old
		} else {
			delete(m, key)
		}
	}
}
