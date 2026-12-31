package transformer

import (
	"go/ast"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// The function type of a called value, as it is written
//
// Lowering a type drops the boundary markers (`Sendable[F]`,
// `AsyncCallback[F]`), so the types recorded from lowered ones, a block-form
// struct's fields and this file's aliases, do not say which parameters of a
// function are boundaries. The capture check (GALA-E0037) reads the written
// type here instead. Nothing else does: a marker is F everywhere else.

// lowerWithMarkers is the type of what lower lowers, with the boundary markers
// lowering drops from the Go type.
func (t *galaASTTransformer) lowerWithMarkers(lower func() (ast.Expr, error)) transpiler.Type {
	prev := t.droppedMarkers
	t.droppedMarkers = make(map[ast.Expr]string)
	defer func() { t.droppedMarkers = prev }()
	expr, err := lower()
	if err != nil || expr == nil {
		return transpiler.NilType{}
	}
	return t.astTypeToTranspilerType(expr)
}

// withDroppedMarker is typ, the type of the lowered expr, in the marker
// lowering dropped around it, if any (lowerWithMarkers).
func (t *galaASTTransformer) withDroppedMarker(expr ast.Expr, typ transpiler.Type) transpiler.Type {
	marker, ok := t.droppedMarkers[expr]
	if !ok {
		return typ
	}
	return transpiler.GenericType{
		Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: marker},
		Params: []transpiler.Type{typ},
	}
}

// noteWrittenField records the written type of a block-form struct's field.
func (t *galaASTTransformer) noteWrittenField(structName, field string, typ typeSrc) {
	if !typ.ok() {
		return
	}
	if t.writtenFields[structName] == nil {
		t.writtenFields[structName] = make(map[string]transpiler.Type)
	}
	t.writtenFields[structName][field] = t.lowerWithMarkers(func() (ast.Expr, error) { return t.lowerType(typ) })
}

// noteMarkedField is noteWrittenField for a field whose type is a boundary
// marker, of a struct declared in another form.
func (t *galaASTTransformer) noteMarkedField(structName, field string, typ typeSrc) {
	if typ.boundaryMarker() != "" {
		t.noteWrittenField(structName, field, typ)
	}
}

// writtenCalleeType is the function type of the value a call's callee fun
// reads, as it is written, or nil when it is no such value. It is
// calleeFuncType where nothing recorded the written type apart.
func (t *galaASTTransformer) writtenCalleeType(fun ast.Expr) *transpiler.FuncType {
	typ := t.writtenTypeOf(fun)
	if typ == nil {
		// The result of a declared function or a method, by its alias.
		if call, isCall := ast.Unparen(fun).(*ast.CallExpr); isCall {
			typ = t.probeExprType(call)
		}
	}
	if ft := t.asWrittenFunc(typ); ft != nil {
		return ft
	}
	return t.calleeFuncType(fun)
}

// writtenTypeOf is the type of fun, a callee, as it is written where that is
// recorded: a binding's type, a struct field's, that of an element of either,
// or the result of calling a value of one. Nil otherwise.
func (t *galaASTTransformer) writtenTypeOf(fun ast.Expr) transpiler.Type {
	fun = ast.Unparen(fun)
	if b, bound := t.bindingRef(fun); bound {
		return b.typ
	}
	switch f := fun.(type) {
	case *ast.CallExpr:
		sel, isSel := f.Fun.(*ast.SelectorExpr)
		if isSel && sel.Sel.Name == transpiler.MethodGet && len(f.Args) == 0 {
			// A val field's read.
			if typ := t.writtenTypeOf(sel.X); typ != nil {
				return typ
			}
		}
		if ft := t.asWrittenFunc(t.writtenTypeOf(f.Fun)); ft != nil && len(ft.Results) == 1 {
			return ft.Results[0]
		}
	case *ast.IndexExpr:
		if t.marked(f, operandElement) {
			return t.writtenElement(t.writtenTypeOf(f.X))
		}
	case *ast.SelectorExpr:
		if t.isImportIdent(f.X) {
			return nil
		}
		recv, base := t.resolveReceiverTypeAndLookupKey(f.X, f.Sel.Name)
		meta := t.getTypeMeta(base)
		if meta == nil || meta.Methods[f.Sel.Name] != nil || meta.Fields[f.Sel.Name] == nil {
			return nil
		}
		typ := t.writtenField(base, f.Sel.Name)
		if typ == nil {
			typ = meta.Fields[f.Sel.Name]
		}
		if len(meta.TypeParams) == 0 {
			return typ
		}
		// A generic struct's, with the receiver's type arguments.
		args := t.getReceiverTypeArgTypes(recv)
		if len(args) != len(meta.TypeParams) {
			return nil
		}
		return t.substituteConcreteTypes(typ, meta.TypeParams, args)
	}
	return nil
}

// writtenField is the type noteWrittenField recorded for a field of the struct
// whose metadata key is structKey, or nil. The record holds this package's
// structs by their bare names, and a local struct's in place of the package's
// it hides.
func (t *galaASTTransformer) writtenField(structKey, field string) transpiler.Type {
	qualifier, bare := splitPackageQualifier(structKey)
	if qualifier != "" && (qualifier != t.packageName || t.isLocalTypeName(bare)) {
		return nil
	}
	return t.writtenFields[bare][field]
}

// asWrittenFunc is typ when it is a function type, or the one its aliases
// name, each read as it is written; nil for any other type. A type that is
// itself a marker is the type it wraps.
func (t *galaASTTransformer) asWrittenFunc(typ transpiler.Type) *transpiler.FuncType {
	typ = t.writtenUnderAliases(typ)
	if ft, ok := typ.(transpiler.FuncType); ok {
		return &ft
	}
	return t.resolveTranspilerTypeAsFuncType(typ)
}

// writtenElement is the type of the elements of a slice, array or map of type
// typ, or of an array typ points to, as it is written; nil for any other type.
func (t *galaASTTransformer) writtenElement(typ transpiler.Type) transpiler.Type {
	if typ = t.writtenUnderAliases(typ); typ == nil {
		return nil
	}
	typ = t.followAliasChain(typ)
	if ptr, isPtr := typ.(transpiler.PointerType); isPtr {
		typ = ptr.Elem
	}
	switch c := typ.(type) {
	case transpiler.ArrayType:
		return c.Elem
	case transpiler.MapType:
		return c.Elem
	}
	return nil
}

// writtenUnderAliases is the type typ names through this file's aliases, each
// read as it is written, and without a marker around it.
func (t *galaASTTransformer) writtenUnderAliases(typ transpiler.Type) transpiler.Type {
	for seen := map[string]bool{}; typ != nil && !typ.IsNil(); {
		typ, _ = transpiler.UnwrapSendable(typ)
		qualifier, bare := splitPackageQualifier(typ.String())
		d, declared := t.fileAliasDecls[bare]
		if !declared || seen[bare] || qualifier != "" && qualifier != t.packageName || t.activeTypeParams[bare] || t.isLocalTypeName(bare) {
			return typ
		}
		seen[bare] = true
		typ = t.writtenAliasTarget(bare, d)
	}
	return nil
}

// writtenAliasTarget is the target of d, the alias this file declares as name,
// as it is written. A generic alias's names d's type parameters.
func (t *galaASTTransformer) writtenAliasTarget(name string, d typeDecl) transpiler.Type {
	if target, known := t.writtenAliases[name]; known {
		return target
	}
	target := t.lowerWithMarkers(func() (ast.Expr, error) {
		if len(d.typeParams) > 0 {
			t.pushScope()
			defer t.popScope()
			params, err := t.lowerTypeParams(d.typeParams)
			if err != nil {
				return nil, err
			}
			defer t.bindTypeParams(params.List...)()
		}
		return t.aliasTargetExpr(d)
	})
	t.writtenAliases[name] = target
	return target
}
