package transformer

import (
	"fmt"
	"slices"

	"martianoff/gala/internal/transpiler"
)

// A type of this package can share its name with a type parameter of a
// generic declaration (`struct T(...)`, `func call[T any](b Box, x T)`).
// Inside that declaration the bare name is the type parameter; a type a
// package-scope declaration spells with the name, a struct field's for one
// (`struct Box(R *T)`) or a function's result (`func mk() *T`), still names
// the package's type. Such a type, read
// inside the declaration, is spelled with this package's name
// (`NamedType{Package: <package>, Name: "T"}`): resolveTypeName finds the
// package's type by it, while the bare name stays the type parameter.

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
	if meta := t.typeMetas[declKey]; meta != nil {
		own = meta.TypeParams
	}
	return t.qualifyHiddenOwnNamesExcept(typ, own...)
}

// qualifyHiddenSignatureType is typ, a type in the signature of one of this
// package's functions or methods, declared in package pkg, spelled as
// qualifyHiddenOwnNames spells a field's type: the signature is spelled at
// package scope too (`func mk() *T` read inside `call[T any]`). own are the
// type parameters of the function and of a method's receiver type, which
// are their names, not the package's. Another package's signature is kept.
func (t *galaASTTransformer) qualifyHiddenSignatureType(typ transpiler.Type, pkg string, own ...[]string) transpiler.Type {
	if typ == nil || len(t.activeTypeParams) == 0 || pkg != t.packageName {
		return typ
	}
	return t.qualifyHiddenOwnNamesExcept(typ, slices.Concat(own...)...)
}

// qualifyHiddenOwnNamesExcept is qualifyHiddenOwnNames for typ, whose
// declaration's own type parameters are own.
func (t *galaASTTransformer) qualifyHiddenOwnNamesExcept(typ transpiler.Type, own ...string) transpiler.Type {
	subst := typeSubstMap{}
	for name := range t.activeTypeParams {
		if !slices.Contains(own, name) && t.declaresOwnType(name) {
			subst[name] = transpiler.NamedType{Package: t.packageName, Name: name}
		}
	}
	if len(subst) == 0 {
		return typ
	}
	return t.substituteTranspilerTypeParams(typ, subst)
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

// hiddenOwnTypeMessage is the GALA-E0148 message for the package's type name
// (hiddenOwnType), which the generated Go would have to write.
func hiddenOwnTypeMessage(name string) string {
	return fmt.Sprintf("the generated Go would have to write the package's type `%s` here, where the type parameter `%s` hides it", name, name)
}

// hiddenOwnTypeHint is the GALA-E0148 hint for the package's type name.
func hiddenOwnTypeHint(name string) string {
	return fmt.Sprintf("rename the type parameter `%s`", name)
}
