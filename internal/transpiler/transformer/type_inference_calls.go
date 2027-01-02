package transformer

import (
	"go/ast"
	"go/token"
	"strings"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// inferSelectorExprType infers the type of a selector expression (e.g., x.Field, pkg.Name).
// Extracted from getExprTypeNameManualUncached for readability.
func (t *galaASTTransformer) inferSelectorExprType(e *ast.SelectorExpr) transpiler.Type {
	xType := t.getExprTypeNameManual(e.X)
	// A field read through an alias of a pointer (`type Ref *T`) is a field
	// of T, and one read through an alias of a generic instance a field of
	// that instance: `FPair[string]` for `type FPair[B any]
	// Triple[float64, B]` is `Triple[float64, string]`, whose arguments bind
	// Triple's own type parameters.
	switch named := t.followAliasChain(xType).(type) {
	case transpiler.PointerType, transpiler.GenericType:
		xType = named
	}
	xTypeName := xType.String()
	// Extract base type name (strip generic parameters + pointer prefix)
	baseTypeName := stripTypeNameDecorations(xTypeName)
	// Resolve to fully qualified name for map lookup
	resolvedTypeName := t.resolveStructTypeName(baseTypeName)
	if !xType.IsNil() && t.structFieldTypes[resolvedTypeName] != nil {
		if fType, ok := t.structFieldTypes[resolvedTypeName][e.Sel.Name]; ok && !fType.IsNil() {
			// The field's type is spelled at package scope, where a type
			// parameter of the code here does not reach.
			fType = t.qualifyHiddenOwnNames(fType, resolvedTypeName)
			// If xType is a generic type, substitute type parameters in the field type
			// e.g., for acc.V1 where acc is Tuple[HashMap[K,V], HashMap[K,V]],
			// the field V1 has declared type Immutable[A], substitute A -> HashMap[K,V]
			// Unwrap pointer type if needed (e.g., for *Container[T].value)
			underlyingType := xType
			if ptr, ok := xType.(transpiler.PointerType); ok {
				underlyingType = ptr.Elem
			}
			if genType, ok := underlyingType.(transpiler.GenericType); ok {
				if typeMeta := t.getTypeMeta(resolvedTypeName); typeMeta != nil && len(typeMeta.TypeParams) > 0 {
					fType = t.substituteConcreteTypes(fType, typeMeta.TypeParams, genType.Params)
				}
			}
			return fieldValueType(fType)
		}
	}
	// A field of an anonymous Go struct, directly or through a pointer.
	structType, isStruct := xType.(transpiler.StructType)
	if ptr, isPtr := xType.(transpiler.PointerType); isPtr {
		structType, isStruct = ptr.Elem.(transpiler.StructType)
	}
	if isStruct {
		for _, f := range structType.Fields {
			if f.Name == e.Sel.Name {
				return f.Type
			}
		}
	}
	if ft, ok := t.methodValueType(xType, e.Sel.Name); ok {
		return ft
	}
	// Try Go type info for struct field access and method calls on Go types
	if !xType.IsNil() {
		if fType := t.getGoFieldType(xType, e.Sel.Name); !fType.IsNil() {
			return fType
		}
		// A Go method value (`file.Close`): its Go signature, as for a Go
		// function reference below — when the signature spells the method's
		// type exactly. An inexact or generic signature would not match what
		// Go infers for the value.
		if sig := t.lookupGoCallSignature(&ast.CallExpr{Fun: e}); sig != nil && !sig.Inexact && len(sig.TypeParams) == 0 {
			return goSignatureFuncType(sig)
		}
	}
	// It might be a package-qualified name
	if x, ok := e.X.(*ast.Ident); ok {
		if t.importManager.IsPackage(x.Name) {
			pkgName := x.Name
			if actual, ok := t.importManager.ResolveAlias(pkgName); ok {
				pkgName = actual
			}
			// Check if this is a Go constant or variable (not a type)
			// e.g., runtime.GOOS is a string constant, not a type
			qualName := pkgName + "." + e.Sel.Name
			// An imported package-level binding: a var is T, a val the
			// std.Immutable[T] it lowers to — even with T unknown, so the
			// unwrap still happens.
			if pv := t.importedPackageVal(x.Name, e.Sel.Name); pv != nil {
				if !pv.IsVal {
					return pv.Type
				}
				return transpiler.GenericType{
					Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeImmutable},
					Params: []transpiler.Type{pv.Type},
				}
			}
			// A bare reference to a function in another GALA package
			// (e.g. `helper.Shout` passed to Array.Map). The same-package
			// form is resolved from FunctionMetadata in the *ast.Ident case
			// of getExprTypeNameManualUncached; do the same here from the
			// imported package's metadata so the reference carries a
			// FuncType. Without it the reference resolves to a NamedType and
			// unification cannot bind the consuming method's type parameter,
			// leaving the method type-param sentinel in the emitted Go.
			// Generic functions are excluded for the same reason as the
			// Ident case: they need instantiation, not a raw signature whose
			// type variables would leak.
			// Only a qualifier this file binds to a GALA import reads the
			// package-name-keyed metadata (see functionForQualifier).
			if fm, ok := t.functionForQualifier(x.Name, e.Sel.Name); ok && len(fm.TypeParams) == 0 {
				return t.funcMetaToRawType(fm)
			}
			if t.goTypeInfo != nil {
				if constType, ok := t.goTypeInfo.Constants[qualName]; ok && constType != nil {
					return constType
				}
				if varType, ok := t.goTypeInfo.Variables[qualName]; ok && varType != nil {
					return varType
				}
				// Check if this is a Go function reference (e.g., os.TempDir without parens).
				// Return a FuncType so it can unify with expected func() T parameters.
				if sig := t.goTypeInfo.GetFuncSignature(qualName); sig != nil {
					return goSignatureFuncType(sig)
				}
			}
			return transpiler.NamedType{Package: pkgName, Name: e.Sel.Name}
		}
	}
	return transpiler.NilType{}
}

// goSignatureFuncType is the function type of a Go function or method value
// with signature sig.
func goSignatureFuncType(sig *transpiler.GoFuncSignature) transpiler.FuncType {
	var params []transpiler.Type
	for _, p := range sig.Params {
		params = append(params, p.Type)
	}
	return transpiler.FuncType{Params: params, Results: sig.Returns, Variadic: sig.IsVariadic && len(params) > 0}
}

// methodValueType is the type of a method value — a GALA method named without
// being called, as in `in.FlatMap(p.Parse)` — which is the method's signature
// with the receiver's type arguments substituted. Without it the value had no
// type, so a generic method taking it could not bind its own type parameter
// and the next call in the chain leaked that parameter's internal name into
// the generated Go. A method with type parameters of its own has no single
// signature and is not resolved here.
//
// The receiver is resolved the way a call's is (methodReceiverType), so a
// receiver typed by an alias finds methods declared on the alias as well as on
// the type it names, with the alias's arguments substituted at each hop.
//
// Only methods declared in GALA source qualify: the metadata synthesized for a
// Go type's methods records several results as their GALA value (Try/Tuple)
// and no variadic marker, so it does not describe the Go method value, whose
// type Go infers on its own.
func (t *galaASTTransformer) methodValueType(recvType transpiler.Type, method string) (transpiler.Type, bool) {
	if recvType.IsNil() {
		return nil, false
	}
	recvType = t.methodReceiverType(recvType, method)
	if ptr, isPtr := recvType.(transpiler.PointerType); isPtr {
		recvType = ptr.Elem
	}
	meta := t.getTypeMeta(recvType.BaseName())
	if meta == nil {
		return nil, false
	}
	mm, ok := meta.Methods[method]
	if !ok {
		// The Equal the transformer generates has the signature of a
		// declared one.
		if mm = t.synthesizedEqualMeta(meta, method); mm == nil {
			return nil, false
		}
	} else if meta.DefinedIn == "" && mm.DefinedIn == "" {
		return nil, false
	}
	if mm.IsGeneric || len(mm.TypeParams) > 0 {
		return nil, false
	}
	ft := signatureType(mm.ParamTypes, mm.InoutParams, mm.Variadic, mm.ReturnType, mm.GoResults)
	gen, isGeneric := recvType.(transpiler.GenericType)
	if len(meta.TypeParams) == 0 && !isGeneric {
		return ft, true
	}
	// A generic receiver whose metadata names no type parameters, such as a
	// Go type a GALA file declares methods on, fails here too: its type
	// arguments have nothing to substitute.
	if !isGeneric || len(gen.Params) != len(meta.TypeParams) {
		return nil, false
	}
	return t.substituteConcreteTypes(ft, meta.TypeParams, gen.Params), true
}

// namesGoType reports whether fun, a callee spelled `pkg.T`, `pkg.T[...]`,
// or a bare `T` (parenthesized or not), names a Go type: one of a package
// the file imports (a Go package, or the .go files of a GALA one, where no
// GALA type of the name hides it), dot-imported when bare, or one of the
// package's own .go files. A call of it is a conversion to that type. A
// qualifier a local binding shadows is no package here (`x.T(...)` is a
// method call).
func (t *galaASTTransformer) namesGoType(fun ast.Expr) bool {
	base, _ := splitCallFunTypeArgs(ast.Unparen(fun))
	if t.goTypeInfo == nil || t.importManager == nil {
		return false
	}
	// A bare name: a type of a dot-imported Go package (`StringSlice` under
	// `import . "sort"`) that no binding, type parameter or GALA type hides,
	// or one the package's own .go files declare (`type Names []string`).
	if id, isIdent := base.(*ast.Ident); isIdent {
		// The cheap rejections first: this runs for every index of a local.
		name := id.Name
		return t.shadowingScope(name) == nil && !t.isActiveTypeParam(name) &&
			(t.isOwnGoType(name) || t.dotImportedGoTypeKey(name) != "")
	}
	sel, ok := base.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || t.bindingScope(pkg.Name) != nil {
		return false
	}
	_, isGala, imported := t.importForQualifier(pkg.Name)
	if !imported || isGala && t.resolveTypeMetaName(pkg.Name+"."+sel.Sel.Name) != "" {
		return false
	}
	return t.goTypeInfo.GetTypeData(t.goQualifiedName(pkg.Name, sel.Sel.Name)) != nil
}

// inferCallExprType infers the return type of a call expression.
// Extracted from getExprTypeNameManualUncached for readability.
func (t *galaASTTransformer) inferCallExprType(e *ast.CallExpr) transpiler.Type {
	// A Go call converted to one GALA value (see go_results.go).
	if res := t.goResults[e]; res != nil && !res.Type.IsNil() {
		return res.Type
	}
	// Handle IIFE (used by if/match expressions, and a lambda called on the
	// spot); one with no result is void.
	if fl, ok := ast.Unparen(e.Fun).(*ast.FuncLit); ok && fl.Type != nil {
		if fl.Type.Results != nil && len(fl.Type.Results.List) > 0 {
			return t.astTypeToTranspilerType(fl.Type.Results.List[0].Type)
		}
		return transpiler.VoidType{}
	}

	// A conversion to an opaque type, `UserID(n)` or `billing.UserID(n)`, has
	// that type.
	// A conversion is read through parentheses: `(UserID)(n)` as `UserID(n)`.
	convFun := ast.Unparen(e.Fun)
	if t.opaqueConversionCallee(convFun) != nil {
		return t.astTypeToTranspilerType(convFun)
	}
	// So has a conversion to a Go type, `sort.StringSlice(xs)` or
	// `pkg.Bag[string](xs)`.
	if len(e.Args) == 1 && t.namesGoType(convFun) {
		return t.astTypeToTranspilerType(convFun)
	}
	// So has a conversion to a type parameter of the enclosing declaration,
	// `T(v)`.
	if id, ok := convFun.(*ast.Ident); ok && len(e.Args) == 1 && t.typeParamValue(id.Name) {
		return t.resolveType(id.Name)
	}
	// And a conversion to a generic Go function type written with its type
	// arguments, `Pred[int](f)` or `iter.Seq[string](f)`.
	switch convFun.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		name := t.extractFuncName(convFun)
		if _, alias := t.typeAliases[name]; !alias && t.getFunction(name) == nil && len(e.Args) == 1 &&
			!t.marked(convFun, operandElement) && t.conversionFuncType(convFun) != nil {
			return t.astTypeToTranspilerType(convFun)
		}
	}

	// A function read out of a slice, array or map, `fs[0](x)` (markIndex):
	// the element's result. Its index is no type argument.
	if t.marked(convFun, operandElement) {
		if result, ok := t.funcValueCallResult(t.getExprTypeNameManual(convFun)); ok {
			return result
		}
	}

	// Handle b.Get() or std.Some()
	// Capture type arguments from generic calls like Tuple[int, string](...)
	fun := e.Fun
	var typeArgs []transpiler.Type
	if idx, ok := fun.(*ast.IndexExpr); ok {
		fun = idx.X
		typeArgs = []transpiler.Type{t.astTypeToTranspilerType(idx.Index)}
	} else if idxList, ok := fun.(*ast.IndexListExpr); ok {
		fun = idxList.X
		for _, idx := range idxList.Indices {
			typeArgs = append(typeArgs, t.astTypeToTranspilerType(idx))
		}
	}

	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if result := t.inferCallSelectorType(e, sel, typeArgs); result != nil && !result.IsNil() {
			return result
		}
		// A call of a func-typed field of a GALA struct, `b.fn(x)`: the
		// field's result. Only on a receiver already typed (the cache holds
		// only successes): typing an untyped receiver again would query, and
		// report, sub-expressions the method path never asked about.
		if xType, typed := t.exprTypeCache[sel.X]; typed && len(typeArgs) == 0 {
			if t.isStructField(xType, sel.Sel.Name) {
				if result, ok := t.funcValueCallResult(t.inferSelectorExprType(sel)); ok {
					return result
				}
			} else if t.hidesGoFunction(sel) {
				if result, ok := t.funcValueCallResult(t.getGoFieldType(t.unboxedExprType(sel.X), sel.Sel.Name)); ok {
					return result // of a Go struct
				}
			}
		}
	}
	if id, ok := fun.(*ast.Ident); ok {
		if result := t.inferCallIdentType(e, id, typeArgs); result != nil && !result.IsNil() {
			return result
		}
	}
	// Handle chained function calls: when fun is itself a call expression
	// e.g., handler.Get()() where handler.Get() returns a function type
	// Resolve the type of the fun expression; if it's a FuncType, return its result type.
	if _, alreadySel := fun.(*ast.SelectorExpr); !alreadySel {
		if _, alreadyIdent := fun.(*ast.Ident); !alreadyIdent {
			// This handles chained calls like Logger()(req, handler) where
			// Logger() returns Filter, an alias of func(Request, Handler)
			// Future[Response].
			if result, ok := t.funcValueCallResult(t.getExprTypeNameManual(e.Fun)); ok {
				return result
			}
		}
	}
	return transpiler.NilType{}
}

// isStructField reports whether name is a field of the GALA struct xType is,
// or points to.
func (t *galaASTTransformer) isStructField(xType transpiler.Type, name string) bool {
	_, ok := t.structFieldTypes[t.resolveStructTypeName(stripTypeNameDecorations(xType.String()))][name]
	return ok
}

// inferCallSelectorType handles type inference for call expressions with selector function (e.g., x.Method()).
func (t *galaASTTransformer) inferCallSelectorType(e *ast.CallExpr, sel *ast.SelectorExpr, typeArgs []transpiler.Type) transpiler.Type {
	// GALA's Println/Print are rewritten to fmt.Println/fmt.Print.
	// Treat them as void — the Go (int, error) return is an implementation detail.
	if pkgId, ok := sel.X.(*ast.Ident); ok && (pkgId.Name == "fmt" || pkgId.Name == fmtAlias) {
		switch sel.Sel.Name {
		case "Println", "Print":
			return transpiler.VoidType{}
		}
	}

	// The string form of the `.Size()` sugar lowers to
	// `utf8.RuneCountInString(...)` (returns int). Like the `len(...)` rule in
	// inferCallIdentType, downstream inference over the emitted node — e.g. the
	// common-result-type of an if-expression whose branches are `s.Size()` —
	// must type it as int rather than NilType (the auto-injected `unicode/utf8`
	// import is not analyzed by goTypeInfo, so it does not resolve otherwise).
	if pkgId, ok := sel.X.(*ast.Ident); ok && sel.Sel.Name == "RuneCountInString" && t.namesUtf8Package(pkgId.Name) {
		return transpiler.BasicType{Name: "int"}
	}

	// Size()/ByteSize() sugar on Go primitives (string/slice/map) lowers to
	// len()/utf8.RuneCountInString(), both of which return int. Only claim the
	// result type when the receiver is actually a Go string/slice/map; GALA
	// collections have their own Size() method and must fall through to their
	// declared return type.
	if len(e.Args) == 0 && (sel.Sel.Name == "Size" || sel.Sel.Name == "ByteSize") {
		recvType := t.sizeSugarReceiverType(sel.X)
		if basic, ok := recvType.(transpiler.BasicType); ok && basic.Name == "string" {
			return transpiler.BasicType{Name: "int"}
		}
		if sel.Sel.Name == "Size" {
			switch recvType.(type) {
			case transpiler.ArrayType, transpiler.MapType:
				return transpiler.BasicType{Name: "int"}
			}
		}
	}

	// Handle Apply method on composite literal: Some[int]{}.Apply(value) -> Option[int]
	if sel.Sel.Name == "Apply" {
		if compLit, ok := sel.X.(*ast.CompositeLit); ok {
			typeName := t.getBaseTypeName(compLit.Type)
			if typeName != "" {
				// Use unified resolution to find type metadata
				typeMeta := t.getTypeMeta(typeName)
				if typeMeta != nil {
					if methodMeta, hasApply := typeMeta.Methods["Apply"]; hasApply {
						// Get type args from the composite literal type
						var litTypeArgs []transpiler.Type
						if idx, ok := compLit.Type.(*ast.IndexExpr); ok {
							litTypeArgs = []transpiler.Type{t.astTypeToTranspilerType(idx.Index)}
						} else if idxList, ok := compLit.Type.(*ast.IndexListExpr); ok {
							for _, idxExpr := range idxList.Indices {
								litTypeArgs = append(litTypeArgs, t.astTypeToTranspilerType(idxExpr))
							}
						}
						// Substitute type parameters in return type
						if len(litTypeArgs) > 0 && len(typeMeta.TypeParams) > 0 {
							return t.substituteConcreteTypes(methodMeta.ReturnType, typeMeta.TypeParams, litTypeArgs)
						}
						return methodMeta.ReturnType
					}
				}
			}
		}
	}
	// `.Get()` that unwraps an Immutable (a val, an immutable field, an
	// Immutable[T] value) is typed here; every other Get is an ordinary method
	// call, typed below.
	if sel.Sel.Name == transpiler.MethodGet {
		if typ := t.inferGetMethodType(e, sel); !typ.IsNil() {
			return typ
		}
	}
	if sel.Sel.Name == transpiler.FuncNewImmutable || sel.Sel.Name == transpiler.TypeImmutable {
		if len(e.Args) > 0 {
			innerType := t.getExprTypeNameManual(e.Args[0])
			if t.isImmutableType(innerType) {
				t.raiseSemanticError("recursive Immutable wrapping is not allowed")
			}
			return transpiler.GenericType{
				Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeImmutable},
				Params: []transpiler.Type{innerType},
			}
		}
	}

	// Check if sel.X is actually the std package before matching std-specific selector names
	isStdQualified := false
	if stdId, ok := sel.X.(*ast.Ident); ok && stdId.Name == registry.StdPackageName {
		isStdQualified = true
	}

	// IMPORTANT: Check for explicit type args BEFORE looking up metadata return types
	// This ensures Left_Apply[int, string] uses [int, string] instead of [A, B] from metadata.
	//
	// This shortcut is only valid for *constructor* calls, where the explicit
	// type args ARE the parent type's params (e.g. `Left_Apply[int, string]` ->
	// `Either[int, string]`, `Some[int]` -> `Option[int]`). It must NOT fire for
	// monomorphized generic *method* calls like `Try_FlatMap[U, T]`: there the
	// type-arg list is `[methodU, receiverT]`, not the parent's params, so
	// splicing it as `Try[U, T]` over-arity'd the parent (`Try[int, int]`) and
	// the next chained call then leaked the extra arg. Generic methods fall
	// through to the Receiver_Method resolver below, which substitutes the
	// method's type args into its declared return type (`Try[U]`).
	if isStdQualified && len(typeArgs) > 0 && t.stdCallTypeArgsAreParentParams(sel.Sel.Name) {
		if parentType := t.resolveStdConstructorParentType(sel.Sel.Name, true); parentType != "" {
			return transpiler.GenericType{
				Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: parentType},
				Params: typeArgs,
			}
		}
	}

	if id, ok := sel.X.(*ast.Ident); ok {
		// Only a qualifier bound to a GALA import reads GALA functions: Go
		// `strings` must not pick up GALA `strings` signatures loaded by a
		// sibling (see ImportManager.ClaimGalaPackageNames).
		if entry, isGala, ok := t.importForQualifier(id.Name); ok && isGala {
			pkgName := entry.PkgName
			fullName := pkgName + "." + sel.Sel.Name
			if fMeta := t.importedFunction(entry, sel.Sel.Name); fMeta != nil {
				return t.functionCallResultType(e, fMeta, typeArgs, false)
			}
			// Check Go type info (stdlib, local Go files, third-party): by the
			// import's path where it is recorded under it, else by the
			// package's name unless the package being compiled shares it.
			goKey := entry.Path + "." + sel.Sel.Name
			if !t.goTypeInfo.HasQualified(goKey) && pkgName != t.packageName {
				goKey = fullName
			}
			if retType := t.getGoFuncReturnTypeForCall(goKey, e, typeArgs); !retType.IsNil() {
				return retType
			}
			// Handle Receiver_Method (e.g., std.Some_Apply, std.Try_FlatMap)
			// Special handling for Some_Apply to infer type parameter from argument
			if sel.Sel.Name == transpiler.FuncSome+"_Apply" && len(e.Args) >= 2 {
				argType := t.getExprTypeNameManual(e.Args[1])
				if !argType.IsNil() && !argType.IsAny() {
					return transpiler.GenericType{
						Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeOption},
						Params: []transpiler.Type{argType},
					}
				}
			}
			// Try all possible underscore split points to find valid type + method
			for offset := strings.Index(sel.Sel.Name, "_"); offset != -1; {
				receiverType := pkgName + "." + sel.Sel.Name[:offset]
				for _, methodName := range loweredMethodNames(sel.Sel.Name[offset+1:]) {
					if result := t.resolveMethodCallType(receiverType, methodName, typeArgs, e.Args, e.Ellipsis.IsValid(), 0); !result.IsNil() {
						return result
					}
				}
				// Try next underscore position
				next := strings.Index(sel.Sel.Name[offset+1:], "_")
				if next == -1 {
					break
				}
				offset = offset + 1 + next
			}
			if _, ok := t.structFields[fullName]; ok {
				return transpiler.NamedType{Package: pkgName, Name: sel.Sel.Name}
			}
		} else if t.bindingScope(id.Name) == nil {
			// For external Go packages not in t.imports, check Go type info
			if retType := t.getGoFuncReturnTypeForCall(t.goQualifiedName(id.Name, sel.Sel.Name), e, typeArgs); !retType.IsNil() {
				return retType
			}
		}
	}

	xType := t.methodReceiverType(t.getExprTypeNameManual(sel.X), sel.Sel.Name)
	xTypeName := xType.String()
	if !xType.IsNil() {
		// Try exact type name first (non-generic types)
		if result := t.resolveMethodCallType(xTypeName, sel.Sel.Name, typeArgs, e.Args, e.Ellipsis.IsValid(), -1); !result.IsNil() {
			return result
		}
		// Unwrap pointer types to get to the underlying type for method lookup
		// e.g., for *Array[int].Find(), unwrap to Array[int]
		underlyingType := xType
		wasPointer := false
		if ptr, ok := xType.(transpiler.PointerType); ok {
			underlyingType = ptr.Elem
			wasPointer = true
		}
		// Fallback: try base type name for generic types
		// e.g., for Pair[int, string].Swap(), try looking up Pair
		if genType, ok := underlyingType.(transpiler.GenericType); ok {
			baseTypeName := genType.Base.String()
			if result := t.resolveMethodCallTypeWithParams(baseTypeName, sel.Sel.Name, typeArgs, e.Args, e.Ellipsis.IsValid(), -1, genType.Params); !result.IsNil() {
				return result
			}
		} else if wasPointer {
			// Fallback: for pointer to non-generic type, retry method lookup
			// against the unwrapped type name. Methods defined with pointer
			// receivers are registered under the base type name, not the
			// pointer type, so *Buffer.StyleAt → Buffer.StyleAt lookup.
			if result := t.resolveMethodCallType(underlyingType.String(), sel.Sel.Name, typeArgs, e.Args, e.Ellipsis.IsValid(), -1); !result.IsNil() {
				return result
			}
		}
		// The auto-generated `Copy()` on a GALA struct is not recorded in the
		// type's method metadata (a user-defined Copy is, and resolved above).
		// It returns the receiver's own value type, type arguments included —
		// `func (s Box[T]) Copy() Box[T]` — so `v.Copy().Field` still unwraps
		// the Immutable field.
		if nt, isNamed := underlyingType.(transpiler.NamedType); sel.Sel.Name == transpiler.FuncCopy && len(e.Args) == 0 && !(isNamed && t.isGoTyped(nt)) {
			if _, ok := t.structFields[t.resolveStructTypeName(stripTypeNameDecorations(underlyingType.String()))]; ok {
				return underlyingType
			}
		}
		// Fallback: try Go type info for method calls on Go types
		// e.g., scanner.Text() -> string, req.Header.Set() -> void — and on
		// GALA types whose Go sibling declares the method.
		if sig := t.goMethodSignature(xType, sel.Sel.Name); sig != nil {
			if len(sig.Returns) == 0 {
				return transpiler.VoidType{}
			}
			if sig.Returns[0] != nil && !sig.Returns[0].IsNil() {
				return sig.Returns[0]
			}
		}
	}

	if isStdQualified {
		if parentType := t.resolveStdConstructorParentType(sel.Sel.Name, false); parentType != "" {
			baseType := transpiler.NamedType{Package: registry.StdPackageName, Name: parentType}
			if len(typeArgs) > 0 {
				return transpiler.GenericType{Base: baseType, Params: typeArgs}
			}
			// For Left_Apply/Right_Apply, infer type parameters from the first argument (the type hint)
			// Left_Apply(std.Left[int, string]{}, value) -> Either[int, string]
			if (sel.Sel.Name == transpiler.FuncLeft+"_Apply" || sel.Sel.Name == transpiler.FuncRight+"_Apply") && len(e.Args) >= 1 {
				firstArgType := t.getExprTypeNameManual(e.Args[0])
				if genType, ok := firstArgType.(transpiler.GenericType); ok && len(genType.Params) > 0 {
					return transpiler.GenericType{Base: baseType, Params: genType.Params}
				}
			}
			// For Some_Apply, infer the type parameter from the second argument (the value)
			// Some_Apply(std.Some{}, value) -> Option[typeof(value)]
			if sel.Sel.Name == transpiler.FuncSome+"_Apply" && len(e.Args) >= 2 {
				argType := t.getExprTypeNameManual(e.Args[1])
				if !argType.IsNil() && !argType.IsAny() {
					return transpiler.GenericType{Base: baseType, Params: []transpiler.Type{argType}}
				}
			}
			return baseType
		}
	}
	if _, ok := t.structFields[sel.Sel.Name]; ok {
		return transpiler.BasicType{Name: sel.Sel.Name}
	}
	return transpiler.NilType{}
}

// hidesGoFunction reports whether sel selects from a local named like a Go
// package that has a function of sel's name. The call of a Go struct's
// function field on any other local has no type: what reads its error knows it
// by isGoErrorFieldCall.
func (t *galaASTTransformer) hidesGoFunction(sel *ast.SelectorExpr) bool {
	id, ok := sel.X.(*ast.Ident)
	return ok && t.goTypeInfo != nil && t.bindingScope(id.Name) != nil &&
		t.goTypeInfo.GetFuncSignature(id.Name+"."+sel.Sel.Name) != nil
}

// funcValueCallResult is the type of a call of a value of type fnType: a
// function type, an alias of one (`type Handler func(Request) Response`), or a
// Go named function type (`fs.WalkDirFunc`). It is the first result, or void
// for a function with none. ok is false when fnType is not a function type.
func (t *galaASTTransformer) funcValueCallResult(fnType transpiler.Type) (transpiler.Type, bool) {
	if fnType == nil || fnType.IsNil() {
		return nil, false
	}
	// A `Sendable[F]` value is called as the F it marks.
	fnType, _ = transpiler.UnwrapSendable(fnType)
	funcType, ok := fnType.(transpiler.FuncType)
	if !ok {
		// Through the alias's type arguments, if any (`Fn[int]`).
		funcType, ok = t.followAliasChain(fnType).(transpiler.FuncType)
	}
	if !ok && (fnType.GetPackage() == "" || fnType.GetPackage() == t.packageName) {
		// One declared further down the file has only the analyzer's record,
		// keyed by the package's name.
		if end, isAlias := t.aliasTargetByKey(t.packageName+"."+stripPackagePrefix(fnType.BaseName()), fnType); isAlias {
			funcType, ok = t.followAliasChain(end).(transpiler.FuncType)
		}
	}
	if _, isGeneric := fnType.(transpiler.GenericType); !ok && !isGeneric {
		if underlying, isAlias := t.lookupTypeAlias(fnType.BaseName()); isAlias {
			funcType, ok = underlying.(transpiler.FuncType)
		}
	}
	if !ok {
		goFunc := t.goNamedFuncTypeOf(fnType)
		if goFunc == nil {
			return nil, false
		}
		funcType = *goFunc
	}
	if len(funcType.Results) > 0 {
		// So is the F a `Sendable[F]` result marks.
		result, _ := transpiler.UnwrapSendable(funcType.Results[0])
		return result, true
	}
	return transpiler.VoidType{}, true
}

// functionCallResultType is the type of e, a call of the GALA function fMeta:
// its declared result with the type arguments substituted, explicit ones
// (typeArgs) or ones inferred from the arguments. A function declared with no
// result has the result VoidType, so its call is void. own reports a call by
// a bare name, whose result is spelled at this package's scope
// (hiddenSignatureFunc); a call through an import's qualifier is not.
func (t *galaASTTransformer) functionCallResultType(e *ast.CallExpr, fMeta *transpiler.FunctionMetadata, typeArgs []transpiler.Type, own bool) transpiler.Type {
	if own {
		fMeta = t.hiddenSignatureFunc(fMeta)
	}
	retType := fMeta.ReturnType
	if len(typeArgs) > 0 && len(fMeta.TypeParams) > 0 {
		retType = t.substituteConcreteTypes(retType, fMeta.TypeParams, typeArgs)
	} else if len(fMeta.TypeParams) > 0 {
		if inferred := t.inferFuncTypeParamsFromArgs(fMeta, e.Args, e.Ellipsis != token.NoPos); len(inferred) > 0 {
			retType = t.substituteConcreteTypes(retType, fMeta.TypeParams, inferred)
		}
	}
	if retType == nil {
		return transpiler.NilType{}
	}
	return retType
}

// inferCallIdentType handles type inference for call expressions with identifier function (e.g., funcName()).
func (t *galaASTTransformer) inferCallIdentType(e *ast.CallExpr, id *ast.Ident, typeArgs []transpiler.Type) transpiler.Type {
	if id.Name == transpiler.FuncNewImmutable || id.Name == transpiler.TypeImmutable {
		if len(e.Args) > 0 {
			innerType := t.getExprTypeNameManual(e.Args[0])
			if t.isImmutableType(innerType) {
				t.raiseSemanticError("recursive Immutable wrapping is not allowed")
			}
			return transpiler.GenericType{
				Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeImmutable},
				Params: []transpiler.Type{innerType},
			}
		}
	}
	if parentType := t.resolveStdConstructorParentType(id.Name, false); parentType != "" {
		baseType := transpiler.NamedType{Package: registry.StdPackageName, Name: parentType}
		// A monomorphized method (bare `Option_FlatMap[U, T]` under a std dot
		// import) lists method then receiver type args, not the parent's: the
		// same guard as inferCallSelectorType.
		if len(typeArgs) > 0 && t.stdCallTypeArgsAreParentParams(id.Name) {
			return transpiler.GenericType{Base: baseType, Params: typeArgs}
		}
		// `Type_Method` shaped names (e.g. `Try_Map`, `Option_FlatMap`) refer to
		// methods on a parent type whose return type carries the method's own
		// type-arg shape (e.g. `Map[U]` returns `Try[U]`). Returning the bare
		// parent named type here would drop the method's type argument and
		// produce uninstantiated `Try` / `Option` in the generated Go. Fall
		// through to the Receiver_Method resolver below, which substitutes
		// the inferred U into the method's declared return type. The early
		// return remains correct for direct constructor names that match the
		// parent type itself (e.g. `Left`, `Right` -> Either).
		if !strings.Contains(id.Name, "_") {
			return baseType
		}
	}
	// `len(...)` is inferred as int. Bare `len` in GALA *source* is a hard error
	// (checkForbiddenGoBuiltinCall, applied at transform time), but the
	// `.Size()`/`.ByteSize()` sugar EMITS `len(...)` as generated Go AST, and
	// downstream type inference — the common-result-type of an if-expression,
	// a binary operand like `xs.Size() - 1`, etc. — runs over that emitted node
	// via inferResultType. Without this rule the emitted `len(...)` resolves to
	// NilType and poisons the surrounding expression's type to `any`.
	if id.Name == "len" {
		return transpiler.BasicType{Name: "int"}
	}
	// Handle go_interop.SliceOf[T](elements ...T) []T
	// SliceOf is commonly used with dot imports, infer element type from arguments.
	// When explicit type args are provided (e.g., SliceOf[byte](...)),
	// use them instead of inferring from argument types. Without this fix,
	// SliceOf[byte](72, 101) would infer []int (from the int literal 72)
	// instead of []byte, causing downstream type errors like Array[int] instead of Array[byte].
	if id.Name == "SliceOf" {
		// Use explicit type argument if provided (e.g., SliceOf[byte](...))
		if len(typeArgs) > 0 {
			return transpiler.ArrayType{Elem: typeArgs[0]}
		}
		// Fall back to inferring from first argument
		if len(e.Args) > 0 {
			elemType := t.getExprTypeNameManual(e.Args[0])
			if !elemType.IsNil() {
				return transpiler.ArrayType{Elem: elemType}
			}
		}
	}
	// Handle type conversions like uint32(x), int64(y), string(z)
	// When a primitive type name is used as a function call, it's a type conversion
	if isPrimitiveType(id.Name) {
		return transpiler.BasicType{Name: id.Name}
	}
	if _, ok := t.structFields[id.Name]; ok {
		return transpiler.BasicType{Name: id.Name}
	}
	if fMeta := t.getFunction(id.Name); fMeta != nil {
		return t.functionCallResultType(e, fMeta, typeArgs, true)
	}

	// Handle calling a variable of function type (e.g., thunk() where thunk is func() Stream[T])
	if result, ok := t.funcValueCallResult(t.getType(id.Name)); ok {
		return result
	}

	// Handle generic methods transformed to standalone functions: Receiver_Method
	// e.g., Array_Zip[string](nums.Get(), strs.Get())
	// The first argument is the receiver (nums.Get() -> Array[int])
	// typeArgs are the method's explicit type arguments ([string])
	// Try all possible underscore split points to find valid type + method
	for offset := strings.Index(id.Name, "_"); offset != -1; {
		receiverType := id.Name[:offset]
		resolvedRecvType := t.lookupTypeName(receiverType)
		resolvedRecvTypeName := resolvedRecvType.String()
		if resolvedRecvType.IsNil() {
			resolvedRecvTypeName = receiverType
		}
		for _, methodName := range loweredMethodNames(id.Name[offset+1:]) {
			if result := t.resolveMethodCallType(resolvedRecvTypeName, methodName, typeArgs, e.Args, e.Ellipsis.IsValid(), 0); !result.IsNil() {
				return result
			}
		}
		// Try next underscore position
		next := strings.Index(id.Name[offset+1:], "_")
		if next == -1 {
			break
		}
		offset = offset + 1 + next
	}

	// Fallback: bare identifier that may name a Go-declared function in the
	// current package (e.g., `Make` from a hand-written `event.go` next to
	// `pipe.gala`). The analyzer registers same-directory Go functions in
	// goTypeInfo as `pkgName.FuncName`; resolve here via the current package
	// qualifier so chained generic-method type inference (ArrayFromSlice ->
	// FoldLeft lambda param type) sees a concrete element type instead of
	// the un-substituted type-parameter name.
	// In another package's default the function is one of that package's.
	goPkg := t.packageName
	if t.loweringForeignDefault() {
		if scope := t.loweringDefault.src.Scope; scope != nil && !t.importManager.IsDotImportedPath(scope.PkgPath) {
			goPkg = scope.PkgPath
		}
	}
	if goPkg != "" {
		if retType := t.getGoFuncReturnTypeForCall(goPkg+"."+id.Name, e, typeArgs); !retType.IsNil() {
			return retType
		}
	}

	// Fallback: a bare identifier naming a dot-imported Go function
	// (e.g. `ToRunes` from `import . "martianoff/gala/go_interop"`, which
	// returns `[]rune`). Resolve its return type through goTypeInfo so it
	// yields a concrete ArrayType/MapType/BasicType rather than NilType.
	// Without this, downstream consumers that key off the receiver type —
	// notably the `.Size()`/`.ByteSize()` sugar (via sizeSugarReceiverType)
	// and val-type inference for `val r = ToRunes(...)` — cannot fire and
	// fall back to a raw Go slice with no `.Size()` method. Mirrors the
	// dot-import resolution already done for parameter types in
	// resolveGoFuncParamTypes. `std` is dot-imported too but its functions
	// are GALA (resolved above via getFunction), so a `std.<name>` miss here
	// is harmless.
	for _, entry := range t.importManager.dotImports {
		if retType := t.getGoFuncReturnTypeForCall(entry.PkgName+"."+id.Name, e, typeArgs); !retType.IsNil() {
			return retType
		}
	}
	return transpiler.NilType{}
}

// inferGetMethodType types the `.Get()` calls that unwrap an Immutable: on a
// val, on an immutable struct field, and on an Immutable[T] value. It returns
// NilType for any other Get, which the caller types as an ordinary method call.
func (t *galaASTTransformer) inferGetMethodType(e *ast.CallExpr, sel *ast.SelectorExpr) transpiler.Type {
	// Get the type of x in x.Get()
	var xType transpiler.Type
	var isVal bool
	var isImmutableFieldAccess bool
	if id, ok := sel.X.(*ast.Ident); ok {
		if t.isBoxedVal(id.Name) {
			isVal = true
			// For vals, the stored type is already the inner type (e.g., Array[int] not Immutable[Array[int]])
			// So x.Get() returns the stored type directly
			xType = t.getType(id.Name)
		}
	}
	// Check if sel.X is an immutable struct field access (e.g., c.value where value is an immutable field)
	// In this case, the .Get() is unwrapping the implicit Immutable wrapper,
	// and xType from getExprTypeNameManual will be the declared field type (e.g., Option[int])
	// which is what we should return (not the result of calling Option.Get() which would be int)
	if innerSel, ok := sel.X.(*ast.SelectorExpr); ok {
		// Get the type of the receiver (e.g., for c.value, get type of c)
		recvType := t.getExprTypeNameManual(innerSel.X)
		// A field read through an alias of a pointer (`type Ref *T`) is a
		// field of T (isImmutableField).
		if ptr, isPtr := t.pointerOf(recvType); isPtr {
			recvType = ptr
		}
		if !recvType.IsNil() {
			baseRecvTypeName := recvType.String()
			if idx := strings.Index(baseRecvTypeName, "["); idx != -1 {
				baseRecvTypeName = baseRecvTypeName[:idx]
			}
			baseRecvTypeName = strings.TrimPrefix(baseRecvTypeName, "*")
			resolvedTypeName := t.resolveStructTypeName(baseRecvTypeName)
			// Check if this field is immutable
			if fields, ok := t.structFields[resolvedTypeName]; ok {
				for i, f := range fields {
					if f == innerSel.Sel.Name {
						if i < len(t.structImmutFields[resolvedTypeName]) && t.structImmutFields[resolvedTypeName][i] {
							isImmutableFieldAccess = true
						}
						break
					}
				}
			}
		}
	}
	if transpiler.IsUnusable(xType) {
		xType = t.getExprTypeNameManual(sel.X)
	}
	// For vals and immutable field access, .Get() unwraps the implicit Immutable wrapper
	// and returns the stored type directly - BUT only when there are no arguments.
	// If there are arguments (like runes.Get(i)), this is a method call on the stored type,
	// not an Immutable unwrap - fall through to generic method lookup below.
	if (isVal || isImmutableFieldAccess) && xType != nil && !xType.IsNil() && len(e.Args) == 0 {
		return xType
	}
	xBaseName := xType.BaseName()
	// For Immutable[T].Get(), return the inner type T
	if xBaseName == transpiler.TypeImmutable || xBaseName == withStdPrefix(transpiler.TypeImmutable) {
		if gen, ok := xType.(transpiler.GenericType); ok && len(gen.Params) > 0 {
			return gen.Params[0]
		}
	}
	// Any other Get is an ordinary method call: a generic container's accessor
	// (Array[T].Get(i) -> T), a user type's own Get on a value or pointer
	// receiver, generic or not, or a Go type's Get (url.Values.Get). The
	// general method-call path types all of them; guessing the receiver's own
	// type here would type `b.Get()` as `b`.
	return transpiler.NilType{}
}

// fieldValueType is fType with the `Sendable` marker dropped, bare or inside
// the Immutable a `val` field is stored in. A `Sendable[F]` field holds an F:
// the marker only flags the boundary a struct literal crosses, and Go stores
// F. So a read of the field has F's fields and methods (`p.At.X` for
// `At Sendable[Point]`, #1807).
func fieldValueType(fType transpiler.Type) transpiler.Type {
	if inner, ok := transpiler.UnwrapSendable(fType); ok {
		return inner
	}
	if g, ok := fType.(transpiler.GenericType); ok && len(g.Params) == 1 && transpiler.IsImmutableType(g) {
		if inner, ok := transpiler.UnwrapSendable(g.Params[0]); ok {
			return transpiler.GenericType{Base: g.Base, Params: []transpiler.Type{inner}}
		}
	}
	return fType
}
