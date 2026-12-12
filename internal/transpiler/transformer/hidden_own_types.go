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
// (`struct Box(R *T)`), still names the package's type. Such a type, read
// inside the declaration, is spelled with this package's name
// (`NamedType{Package: <package>, Name: "T"}`): resolveTypeName finds the
// package's type by it, while the bare name stays the type parameter.

// qualifyHiddenOwnNames is typ, a type a package-scope declaration of this
// package spells, with each bare name of one of the package's own types that
// a type parameter in scope hides spelled with the package's name. own are
// the type parameters of the declaration typ belongs to (a struct's), which
// are its own names, not the package's. Every other name is kept as it is.
func (t *galaASTTransformer) qualifyHiddenOwnNames(typ transpiler.Type, own []string) transpiler.Type {
	if typ == nil || len(t.activeTypeParams) == 0 {
		return typ
	}
	var subst typeSubstMap
	for name := range t.activeTypeParams {
		if slices.Contains(own, name) || !t.declaresOwnType(name) {
			continue
		}
		if subst == nil {
			subst = typeSubstMap{}
		}
		subst[name] = transpiler.NamedType{Package: t.packageName, Name: name}
	}
	if subst == nil {
		return typ
	}
	return t.substituteTranspilerTypeParams(typ, subst)
}

// declaresOwnType reports whether this package declares a type of the bare
// name name (a struct, sealed or opaque type, or an alias), under the key it
// registers it by: bare in package main, `pkg.Name` in any other.
func (t *galaASTTransformer) declaresOwnType(name string) bool {
	for _, key := range []string{name, t.packageName + "." + name} {
		if meta, ok := t.typeMetas[key]; ok && meta != nil && (meta.Package == "" || meta.Package == t.packageName) {
			return true
		}
		if _, ok := t.typeAliases[key]; ok {
			return true
		}
	}
	return false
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
	if g, isGeneric := typ.(transpiler.GenericType); isGeneric {
		typ = g.Base
	}
	v, isNamed := typ.(transpiler.NamedType)
	return isNamed && t.hiddenOwnType(v)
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
