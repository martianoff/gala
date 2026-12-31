package transformer

import (
	"fmt"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// A type of this package can share its name with a type parameter of a
// generic declaration (`struct T(...)`, `func call[T any](b Box, x T)`).
// Inside that declaration the bare name is the type parameter; a type a
// package-scope declaration spells with the name, a struct field's for one
// (`struct Box(R *T)`) or a function's signature (`func mk() *T`), still
// names the package's type. Such a type, read inside the declaration, is
// spelled with this package's name (`NamedType{Package: <package>, Name:
// "T"}`): resolveTypeName finds the package's type by it, while the bare name
// stays the type parameter.

// qualifyHiddenOwnNames is typ, a type the package-scope declaration of
// this package's type declKey spells (a struct's field, an alias's target),
// with each bare name of one of the package's own types that a type
// parameter in scope hides spelled with the package's name. The declared
// type's own type parameters are its names, not the package's. Every other
// name is kept as it is.
func (t *galaASTTransformer) qualifyHiddenOwnNames(typ transpiler.Type, declKey string) transpiler.Type {
	if typ == nil || len(t.activeTypeParams) == 0 {
		return typ
	}
	// declKey is the key the type is registered by, not a name to resolve:
	// the type may be one a type parameter in scope hides.
	var own []string
	// An alias's key is bare, its metadata's qualified outside package main.
	meta := t.typeMetas[declKey]
	if meta == nil {
		meta = t.typeMetas[t.packageName+"."+declKey]
	}
	if meta != nil {
		own = meta.TypeParams
	}
	return t.spellHidden(typ, t.hiddenOwnSubst(own))
}

// hiddenSignatureFunc is fMeta, one of this package's functions named by a
// bare name, as code here reads it. Its signature is spelled at package
// scope, where a type parameter here does not reach (`func mk() *T` read
// inside `call[T any]`): it is a copy whose parameter and result types are
// spelled as qualifyHiddenOwnNames spells a field's type, so a value of the
// package's type passed to it or returned by it is the type its slots name.
// The function's own type parameters keep their names. fMeta itself where a
// type parameter in scope hides none of the package's types, and for
// another package's function.
func (t *galaASTTransformer) hiddenSignatureFunc(fMeta *transpiler.FunctionMetadata) *transpiler.FunctionMetadata {
	if fMeta == nil || len(t.activeTypeParams) == 0 || fMeta.Package != t.packageName {
		return fMeta
	}
	subst := t.hiddenOwnSubst(fMeta.TypeParams)
	if len(subst) == 0 {
		return fMeta
	}
	spelled := *fMeta
	spelled.ParamTypes, spelled.ReturnType, spelled.GoResults = t.spellHiddenSignature(fMeta.ParamTypes, fMeta.ReturnType, fMeta.GoResults, subst)
	return &spelled
}

// hiddenSignatureMethod is hiddenSignatureFunc for m, a method of typeMeta,
// whose receiver's type parameters keep their names too.
func (t *galaASTTransformer) hiddenSignatureMethod(typeMeta *transpiler.TypeMetadata, m *transpiler.MethodMetadata) *transpiler.MethodMetadata {
	if m == nil || typeMeta == nil || len(t.activeTypeParams) == 0 || typeMeta.Package != t.packageName {
		return m
	}
	subst := t.hiddenOwnSubst(typeMeta.TypeParams, m.TypeParams)
	if len(subst) == 0 {
		return m
	}
	spelled := *m
	spelled.ParamTypes, spelled.ReturnType, spelled.GoResults = t.spellHiddenSignature(m.ParamTypes, m.ReturnType, m.GoResults, subst)
	return &spelled
}

// spellHiddenSignature is params, result and goResults (the Go result list,
// nil for none) spelled by spellHidden.
func (t *galaASTTransformer) spellHiddenSignature(params []transpiler.Type, result transpiler.Type, goResults []transpiler.Type, subst typeSubstMap) ([]transpiler.Type, transpiler.Type, []transpiler.Type) {
	spellAll := func(types []transpiler.Type) []transpiler.Type {
		if types == nil {
			return nil
		}
		out := make([]transpiler.Type, len(types))
		for i, typ := range types {
			out[i] = t.spellHidden(typ, subst)
		}
		return out
	}
	return spellAll(params), t.spellHidden(result, subst), spellAll(goResults)
}

// hiddenOwnSubst maps each type parameter in scope that hides one of this
// package's types to the package's spelling of that type. A type parameter
// of the declaration being read (one of own's) is its own name, not the
// package's.
func (t *galaASTTransformer) hiddenOwnSubst(own ...[]string) typeSubstMap {
	var subst typeSubstMap
	for name := range t.activeTypeParams {
		if slices.ContainsFunc(own, func(names []string) bool { return slices.Contains(names, name) }) || !t.declaresOwnType(name) {
			continue
		}
		if subst == nil {
			subst = typeSubstMap{}
		}
		subst[name] = transpiler.NamedType{Package: t.packageName, Name: name}
	}
	return subst
}

// spellHidden is typ with each bare name subst maps spelled as it maps it. A
// qualified name is kept: another package's (`other.T`) is that package's
// type, and this package's is the spelling already.
func (t *galaASTTransformer) spellHidden(typ transpiler.Type, subst typeSubstMap) transpiler.Type {
	if typ == nil || len(subst) == 0 {
		return typ
	}
	return t.substituteGoTypeParams(typ, subst)
}

// shownOwnNames is typ with each of this package's types spelled with the
// package's name spelled by its bare name again, where the package keys its
// types so (package main) and no type parameter in scope hides it: a type a
// signature had to tell from a type parameter (hiddenSignatureMethod,
// renameReceiverTypeParams), read where nothing is left to confuse it with. A
// type of the package's .go files is spelled with the package's name anywhere
// (resolveTypeMetaName), and is kept.
func (t *galaASTTransformer) shownOwnNames(typ transpiler.Type) transpiler.Type {
	if ownFunctionKey(t.packageName, "_") != "_" {
		return typ
	}
	shown := func(x transpiler.Type) bool {
		v, ok := x.(transpiler.NamedType)
		return ok && v.Package != "" && v.Package == t.packageName && t.isOwnPath(v.ImportPath) &&
			!t.activeTypeParams[v.Name] && !t.isOwnGoType(v.Name) && t.declaresOwnType(v.Name)
	}
	if transpiler.IsUnusable(typ) || transpiler.FirstType(typ, shown) == nil {
		return typ
	}
	return transpiler.MapTypes(typ, func(x transpiler.Type) transpiler.Type {
		if shown(x) {
			return transpiler.NamedType{Name: x.(transpiler.NamedType).Name}
		}
		return x
	})
}

// declaresOwnType reports whether this package declares a type of the bare
// name name: one packageDeclaresType reports, or an alias, which this
// package keys by its bare name.
func (t *galaASTTransformer) declaresOwnType(name string) bool {
	if t.packageDeclaresType(name) {
		return true
	}
	_, isAlias := t.typeAliases[name]
	return isAlias
}

// hiddenOwnType reports whether v is one of this package's types spelled
// with the package's name where a type parameter of the same name is in
// scope (qualifyHiddenOwnNames). Go reads the bare name there as the type
// parameter, and has no other spelling for the package's type.
func (t *galaASTTransformer) hiddenOwnType(v transpiler.NamedType) bool {
	return v.Package != "" && v.Package == t.packageName && t.activeTypeParams[v.Name] &&
		t.isOwnPath(v.ImportPath) && t.declaresOwnType(v.Name)
}

// hiddenOwnSpelling reports whether typ, or the base of a generic typ, is
// hiddenOwnType: the package's type, not the type parameter its bare name
// is here.
func (t *galaASTTransformer) hiddenOwnSpelling(typ transpiler.Type) bool {
	return t.hiddenOwnType(namedBase(typ))
}

// rejectHiddenOwnTypes reports GALA-E0148, as spellType does, for the first
// of types that names one of the package's types a type parameter in scope
// hides (hiddenOwnType): types the generated Go is about to write.
func (t *galaASTTransformer) rejectHiddenOwnTypes(types ...transpiler.Type) {
	if len(t.activeTypeParams) == 0 {
		return
	}
	for _, typ := range types {
		hidden := transpiler.FirstType(typ, func(x transpiler.Type) bool {
			n, ok := x.(transpiler.NamedType)
			return ok && t.hiddenOwnType(n)
		})
		if hidden != nil {
			msg, hint := hiddenOwnTypeMessage(hidden.(transpiler.NamedType).Name)
			panic(galaerr.NewCodedSemanticError(galaerr.CodeHiddenPackageType, t.lastLine, t.lastCol, msg, hint))
		}
	}
}

// hiddenOwnTypeMessage is the GALA-E0148 message and hint for the package's
// type name (hiddenOwnType), which the generated Go would have to write.
func hiddenOwnTypeMessage(name string) (msg, hint string) {
	return fmt.Sprintf("the generated Go would have to write the package's type `%s` here, where the type parameter `%s` hides it", name, name),
		fmt.Sprintf("rename the type parameter `%s`", name)
}
