package analyzer

import (
	"slices"

	"martianoff/gala/internal/transpiler"
)

// A receiver may name its type's parameters differently from the type's
// declaration (`func (b Box[U]) Twice(f func(U) U) U` on `type Box[T any]`).
// The method's signature is resolved in the receiver's names, the ones in
// scope there (methodTypeParamScope), then renamed to the type's
// (renameReceiverTypeParams): method metadata is read against the type's own
// names (substituteConcreteTypes over TypeMetadata.TypeParams), so a `U` left
// in it is unbound at every call, and a lambda argument is typed `func(x U) U`.

// methodTypeParamScope gives the type parameters a method's signature is
// resolved against: those its receiver names (recvNames), or the type's
// (typeTypeParams) when the receiver names none, then the method's own.
func methodTypeParamScope(recvNames, typeTypeParams, methodTypeParams []string) []string {
	if recvNames == nil {
		recvNames = typeTypeParams
	}
	return slices.Concat(recvNames, methodTypeParams)
}

// renameReceiverTypeParams rewrites meta, a method's metadata resolved in its
// receiver's names recvNames, to the names typeTypeParams its type declares.
// A type parameter of the method the type's names would capture (the `T` of
// `func (b Box[U]) M[T any]` on a `Box[T]`) gets a name no other parameter
// has. One of the package's types they would capture (the `T` of `func (b
// Box[U]) Raw() T` beside a `struct T`, which package main records by its
// bare name) is spelled with pkg, the package's name; a receiver that leaves
// a parameter unnamed (`Box[_]`) leaves its name to the package too. meta is
// left as is when the receiver names the type's parameters as the type does,
// or does not name as many as the type declares.
func renameReceiverTypeParams(meta *transpiler.MethodMetadata, recvNames, typeTypeParams []string, pkg string) {
	if len(recvNames) != len(typeTypeParams) {
		return
	}
	renames := map[string]transpiler.Type{}
	for i, name := range recvNames {
		if declared := typeTypeParams[i]; name != declared && name != "_" {
			renames[name] = transpiler.BasicType{Name: declared}
		}
	}
	for _, name := range typeTypeParams {
		// Neither the receiver nor the method declares it here, so a bare
		// name in the signature is a type's.
		if !slices.Contains(recvNames, name) && !slices.Contains(meta.TypeParams, name) {
			renames[name] = transpiler.NamedType{Package: pkg, Name: name}
			meta.OuterNames = append(meta.OuterNames, name)
		}
	}
	if len(renames) == 0 {
		return
	}
	methodParams := slices.Clone(meta.TypeParams)
	taken := slices.Concat(recvNames, typeTypeParams, meta.TypeParams)
	for i, name := range methodParams {
		// One spelled like a parameter the receiver names is that parameter
		// (`U` of `func (b Box[U]) Fold[U any]`, `Y` of `func (p Pair[A, Y])
		// Pick[Y any]`): the function the method lowers to declares it once,
		// so it takes the type's name.
		if k := slices.Index(recvNames, name); k >= 0 {
			methodParams[i] = typeTypeParams[k]
			continue
		}
		if !slices.Contains(typeTypeParams, name) {
			continue
		}
		fresh := name
		for slices.Contains(taken, fresh) {
			fresh += "_"
		}
		taken = append(taken, fresh)
		renames[name] = transpiler.BasicType{Name: fresh}
		methodParams[i] = fresh
	}
	// A constraint is renamed with its parameter, and the parameters its type
	// arguments name (`C Iterable[T, C]`) with theirs.
	if meta.TypeParamConstraints != nil {
		constraints := make(map[string]transpiler.Type, len(meta.TypeParamConstraints))
		for name, c := range meta.TypeParamConstraints {
			if i := slices.Index(meta.TypeParams, name); i >= 0 {
				name = methodParams[i]
			}
			constraints[name] = transpiler.SubstituteTypeParams(c, renames)
		}
		meta.TypeParamConstraints = constraints
	}
	meta.TypeParams = methodParams
	for i, pt := range meta.ParamTypes {
		meta.ParamTypes[i] = transpiler.SubstituteTypeParams(pt, renames)
	}
	meta.ReturnType = transpiler.SubstituteTypeParams(meta.ReturnType, renames)
	for i, rt := range meta.GoResults {
		meta.GoResults[i] = transpiler.SubstituteTypeParams(rt, renames)
	}
}
