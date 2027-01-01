package transformer

import (
	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"

	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// This file contains type inference logic extracted from types.go
// Functions: getExprTypeNameManual, resolveType, substituteConcreteTypes, inferMethodTypeParamsFromArgs,
//            inferFuncTypeParamsFromArgs, unifyForInference, substituteInType, isTupleTypeName,
//            hasTupleTypePrefix, getTupleTypeFromName, getReceiverTypeArgs, getReceiverTypeArgStrings,
//            exprToTypeString, substituteTranspilerTypeParams

// arithmeticResultType types a binary arithmetic expression the way Go does:
// when one operand is an untyped constant and the other is typed, the result
// takes the TYPED operand's type.
//
// Taking the left operand unconditionally makes `15 * time.Second` an int
// rather than a time.Duration. Go itself never sees that claim — the expression
// is emitted verbatim and the Go compiler retypes it — but every consumer of
// GALA's own inference does, which is why the IDE showed `val timeout: int` for
// a duration.
func (t *galaASTTransformer) arithmeticResultType(e *ast.BinaryExpr) transpiler.Type {
	// An expression built purely from untyped constants has a default type of
	// its own, and untypedNumericConstDefault already knows how the kinds
	// combine (`1 * 1.5` is a float64) and that a shift takes its LEFT
	// operand's default whatever the count is (`1 << n` is an int). A Go
	// package's untyped constant counts as one: `2 * math.Pi` is a float64,
	// `math.MaxInt8 << n` an int.
	if def, ok := t.untypedNumericConstExprDefault(e); ok {
		return transpiler.BasicType{Name: def}
	}
	if gov := t.governingOperand(e); gov != e.X {
		// Only accept a resolved answer. Leaving the expression unresolved when
		// the typed operand cannot be typed would be a regression: before this
		// rule existed the left operand always answered, and dropping to
		// nothing would surface as `any` in the lambda return types getExprType
		// feeds.
		if typed := t.getExprTypeNameManual(gov); !transpiler.IsUnusableOrAny(typed) {
			return typed
		}
	}
	return t.getExprTypeNameManual(e.X)
}

// governingOperand returns the operand whose type a binary arithmetic
// expression takes: the typed one, when the other is an untyped constant.
//
// Shifts need no case here. `x << n` takes x's type whatever n is, and the only
// shape where that could differ — an untyped constant (a literal or a Go
// package's) shifted by something — is answered by
// untypedNumericConstExprDefault before this is reached.
//
// An untyped constant of a Go package (`math.MaxInt8`, `http.StatusOK`) is
// untyped too: `math.MaxInt8 * time.Second` is a time.Duration, as in Go, not
// the constant's default int (#1440).
func (t *galaASTTransformer) governingOperand(e *ast.BinaryExpr) ast.Expr {
	if t.isUntypedConstArg(e.X) && !t.isUntypedConstArg(e.Y) {
		return e.Y
	}
	return e.X
}

// isUntypedConstExpr reports whether expr is an untyped constant in Go's sense.
//
// The numeric cases are untypedNumericConstDefault's, which already encodes
// constant arithmetic and the shift rule; strings are the one other untyped
// kind an arithmetic operator accepts. Named constants are excluded either
// way — their type is whatever their declaration says.
func isUntypedConstExpr(expr ast.Expr) bool {
	if _, ok := untypedNumericConstDefault(expr); ok {
		return true
	}
	return isUntypedStringConst(expr)
}

func isUntypedStringConst(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING
	case *ast.ParenExpr:
		return isUntypedStringConst(e.X)
	case *ast.BinaryExpr:
		return e.Op == token.ADD && isUntypedStringConst(e.X) && isUntypedStringConst(e.Y)
	}
	return false
}

// goBareUnderlying is goNamedUnderlying of typ, a Go named type written
// bare: a dot-imported one (`Values` under `import . "net/url"`) or one of
// the package's own .go files, through Go aliases. A GALA type or a type
// parameter of the name is no Go type.
func (t *galaASTTransformer) goBareUnderlying(typ transpiler.Type) (transpiler.Type, bool) {
	name, bare := bareTypeName(typ)
	if !bare || transpiler.IsPrimitiveType(name) || t.isActiveTypeParam(name) {
		return nil, false
	}
	// A GALA type of the name is none of Go's, though a Go package of the
	// package's name may declare one so named; a type of the package's own
	// .go files may have GALA methods, which give it metadata too.
	if !t.isOwnGoType(name) && t.getTypeMeta(name) != nil {
		return nil, false
	}
	switch td, target := t.goTypeDataThroughAliases(typ); {
	case td == nil || len(td.TypeParams) > 0:
	case td.Underlying != nil && td.Underlying.IsAny():
		// The analyzer's stand-in for a struct: nothing to read through.
	case (td.Kind == "named" || td.Kind == "alias") && td.Underlying != nil:
		return td.Underlying, true
	case target != nil:
		// An alias whose target Go type info does not describe.
		return target, true
	}
	return nil, false
}

func (t *galaASTTransformer) getExprTypeNameManual(expr ast.Expr) transpiler.Type {
	if expr == nil {
		return transpiler.NilType{}
	}
	// Check cache first — AST node pointers are unique, so this is safe across scopes.
	if cached, ok := t.exprTypeCache[expr]; ok {
		return cached
	}
	result := t.getExprTypeNameManualUncached(expr)
	// Defensive backstop: Type-returning functions are contractually required to
	// return transpiler.NilType{} rather than a nil interface. This guard catches
	// any contract violation and prevents downstream .IsNil() panics. Callees
	// known to have returned nil (getGoFuncReturnTypeForCall,
	// getGoFieldType) have been fixed; leave this guard as defense-in-depth.
	if result == nil {
		return transpiler.NilType{}
	}
	// Only cache non-nil results; failed lookups may succeed later as more scope info becomes available.
	if !result.IsNil() {
		t.exprTypeCache[expr] = result
	} else if t.warnTypeInference {
		// Record the give-up for the unresolved-type inventory. This is the
		// choke point for the main type query, so one call here covers every
		// interior NilType return that funnels through it.
		//
		// The flag is tested here, in the branch that has already established
		// the result is NilType, rather than inside the recording helper: this
		// is the transpiler's busiest type query, and an unconditional call
		// would put a non-inlinable frame and a second interface dispatch on
		// the hot path for every expression in every file. Same convention as
		// warnInference in utils.go.
		t.recordUnresolved(expr)
	}
	return result
}

func (t *galaASTTransformer) getExprTypeNameManualUncached(expr ast.Expr) transpiler.Type {
	switch e := expr.(type) {
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT:
			return transpiler.BasicType{Name: "int"}
		case token.FLOAT:
			return transpiler.BasicType{Name: "float64"}
		case token.IMAG:
			return transpiler.BasicType{Name: "complex128"}
		case token.CHAR:
			return transpiler.BasicType{Name: "rune"}
		case token.STRING:
			return transpiler.BasicType{Name: "string"}
		}
	case *ast.Ident:
		if e.Name == "true" || e.Name == "false" {
			return transpiler.BasicType{Name: "bool"}
		}
		if typ := t.getType(e.Name); !typ.IsNil() {
			return typ
		}
		// Check if this is a reference to a known GALA function (e.g., passing getAnswer as func() int).
		if fm, ok := t.functionByName(e.Name); ok && len(fm.TypeParams) == 0 {
			return t.funcMetaToRawType(t.hiddenSignatureFunc(fm))
		}
		return t.goFuncValueType(e.Name, nil)
	case *ast.IndexExpr:
		// e.g., funcName[T] — instantiated reference to a generic function.
		// Resolve to the substituted FuncType so callers can unify against it.
		if id, ok := e.X.(*ast.Ident); ok {
			if fm, exists := t.functionByName(id.Name); exists && len(fm.TypeParams) == 1 {
				return t.instantiateFuncMetaType(t.hiddenSignatureFunc(fm), []transpiler.Type{t.astTypeToTranspilerType(e.Index)})
			}
			if sig := t.lookupGoIdentSignature(id.Name); sig != nil && len(sig.TypeParams) == 1 {
				return t.goFuncValueType(id.Name, []transpiler.Type{t.astTypeToTranspilerType(e.Index)})
			}
		}
		xType := t.followAliasChain(t.getExprTypeNameManual(e.X))
		// A Go type defined over a slice or map (url.Values,
		// sort.StringSlice, an instance of a generic one) is indexed as its
		// underlying type. A generic one named without type arguments is
		// the type being instantiated (`pkg.Bag[string]`), not a value.
		if _, td := t.goTypeDataFor(xType); td == nil || len(td.TypeParams) == 0 {
			if u, ok := t.goNamedUnderlying(xType); ok {
				xType = u
			}
		}
		switch v := xType.(type) {
		case transpiler.ArrayType:
			return v.Elem
		case transpiler.MapType:
			return v.Elem
		case transpiler.BasicType:
			// A string, or a Go type defined over one, indexes to a byte.
			if v.Name == "string" {
				return transpiler.BasicType{Name: "byte"}
			}
		}
		// Handle generic type expression like Option[int]
		return t.astTypeToTranspilerType(e)
	case *ast.IndexListExpr:
		// e.g., funcName[T, U] — instantiated reference to a generic function with
		// multiple type parameters. Resolve to the substituted FuncType.
		if id, ok := e.X.(*ast.Ident); ok {
			typeArgs := func() []transpiler.Type {
				var out []transpiler.Type
				for _, idx := range e.Indices {
					out = append(out, t.astTypeToTranspilerType(idx))
				}
				return out
			}
			if fm, exists := t.functionByName(id.Name); exists && len(fm.TypeParams) == len(e.Indices) {
				return t.instantiateFuncMetaType(t.hiddenSignatureFunc(fm), typeArgs())
			}
			if sig := t.lookupGoIdentSignature(id.Name); sig != nil && len(sig.TypeParams) == len(e.Indices) {
				return t.goFuncValueType(id.Name, typeArgs())
			}
		}
		// Handle generic type expression like Tuple[int, string]
		return t.astTypeToTranspilerType(e)
	case *ast.ParenExpr:
		return t.getExprTypeNameManual(e.X)
	case *ast.StarExpr:
		// Handle pointer dereference *x
		xType := t.getExprTypeNameManual(e.X)
		if ptr, ok := xType.(transpiler.PointerType); ok {
			return ptr.Elem
		}
		return transpiler.NilType{}
	case *ast.UnaryExpr:
		switch e.Op {
		case token.NOT:
			if typ := t.logicalOperandType(e.X); typ != nil {
				return typ
			}
			return transpiler.BasicType{Name: "bool"}
		case token.AND:
			return transpiler.PointerType{Elem: t.getExprTypeNameManual(e.X), NonNull: true}
		case token.MUL:
			xType := t.getExprTypeNameManual(e.X)
			if ptr, ok := xType.(transpiler.PointerType); ok {
				return ptr.Elem
			}
			return transpiler.NilType{}
		case token.ARROW:
			// A receive yields the channel's element type, also through a
			// GALA alias of a channel or a Go type defined over one.
			xType := t.followAliasChain(t.getExprTypeNameManual(e.X))
			if u, ok := t.goNamedUnderlying(xType); ok {
				xType = u
			}
			if ch, ok := xType.(transpiler.ChanType); ok {
				return ch.Elem
			}
			return transpiler.NilType{}
		default:
			return t.getExprTypeNameManual(e.X)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LAND, token.LOR:
			if typ := t.logicalOperandType(e.X, e.Y); typ != nil {
				return typ
			}
			return transpiler.BasicType{Name: "bool"}
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			return transpiler.BasicType{Name: "bool"}
		default:
			return t.arithmeticResultType(e)
		}
	case *ast.SelectorExpr:
		return t.inferSelectorExprType(e)
	case *ast.CallExpr:
		return t.inferCallExprType(e)
	case *ast.FuncLit:
		// Handle lambda expressions - extract their function type
		if e.Type != nil {
			return t.astTypeToTranspilerType(e.Type)
		}
	case *ast.CompositeLit:
		// Use astTypeToTranspilerType to preserve generic type parameters
		typ := t.astTypeToTranspilerType(e.Type)
		if !typ.IsNil() {
			return typ
		}
		typeName := t.getBaseTypeName(e.Type)
		return t.resolveType(typeName)
	}
	return transpiler.NilType{}
}

// resolveMethodCallType resolves the return type of a method call in Receiver_Method form.
// It handles type meta lookup, struct-level type param substitution from receiver,
// method-level type param substitution from explicit type args, and
// method-level type param inference from arguments.
//
// Parameters:
//   - receiverTypeName: the fully qualified or bare type name of the receiver (e.g., "Array", "std.Try")
//   - methodName: the method being called (e.g., "Zip", "FlatMap")
//   - typeArgs: explicit type arguments on the call (e.g., [string] for Zip[string])
//   - args: all arguments to the call expression
//   - hasSpread: whether the last argument is spread (`xs...`)
//   - receiverArgIndex: which arg is the receiver (-1 if the receiver is not among the args,
//     e.g., for receiver.Method() calls where receiver is sel.X not an arg)
func (t *galaASTTransformer) resolveMethodCallType(
	receiverTypeName string,
	methodName string,
	typeArgs []transpiler.Type,
	args []ast.Expr,
	hasSpread bool,
	receiverArgIndex int,
) transpiler.Type {
	return t.resolveMethodCallTypeWithParams(receiverTypeName, methodName, typeArgs, args, hasSpread, receiverArgIndex, nil)
}

// resolveMethodCallTypeWithParams is like resolveMethodCallType but accepts pre-resolved
// receiver generic type params. This is used when the receiver type is already known
// (e.g., from evaluating sel.X) rather than being derived from an argument.
func (t *galaASTTransformer) resolveMethodCallTypeWithParams(
	receiverTypeName string,
	methodName string,
	typeArgs []transpiler.Type,
	args []ast.Expr,
	hasSpread bool,
	receiverArgIndex int,
	preResolvedGenericParams []transpiler.Type,
) transpiler.Type {
	typeMeta := t.getTypeMeta(receiverTypeName)
	if typeMeta == nil {
		return transpiler.NilType{}
	}
	methodMeta, ok := typeMeta.Methods[methodName]
	if !ok {
		return t.synthesizedMethodResultType(typeMeta, methodName)
	}

	// A method declared with no result records VoidType; a nil result is one
	// that could not be resolved. Callers test `!result.IsNil()`, which panics
	// on a bare nil.
	// Its signature is spelled at package scope, as a call here reads it.
	methodMeta = t.hiddenSignatureMethod(typeMeta, methodMeta)
	result := methodMeta.ReturnType
	if result == nil {
		return transpiler.NilType{}
	}

	// Determine the receiver's concrete generic type params for substitution.
	// Use pre-resolved params if provided, otherwise extract from the receiver
	// argument — through the pointer for a pointer receiver (`*Array[Row]`),
	// and through an alias to the type that declares the method: a receiver
	// typed `type FBox Box[float64]` has Box's type arguments. Only a type
	// that is typeMeta's own lines its arguments up with typeMeta.TypeParams;
	// any other (a type parameter's constraint) keeps the receiver as written.
	receiverGenericParams := preResolvedGenericParams
	if len(receiverGenericParams) == 0 && receiverArgIndex >= 0 && receiverArgIndex < len(args) {
		recv := t.getExprTypeNameManual(args[receiverArgIndex])
		owner := t.methodReceiverType(recv, methodName)
		if owner.BaseName() != recv.BaseName() && t.getTypeMeta(stripTypeNameDecorations(owner.BaseName())) == typeMeta {
			recv = owner
		}
		receiverGenericParams = t.getReceiverTypeArgTypes(recv)
	}

	typeMeta = withReceiverTypeParams(typeMeta, methodMeta)
	// Alpha-rename the method's own type params to fresh sentinel names BEFORE
	// substituting struct-level params. A method type param can share its source
	// name with one of the receiver's type arguments — e.g. inside a generic
	// function `pair[A, B]`, a receiver `Validated[string, B]` whose method is
	// `Map[B]` has TWO distinct `B`s (the receiver element and the method result
	// param). Substituting the receiver arg `B` into the method's declared param
	// type `func(A) B` would make the method param textually identical to the
	// receiver element, and unification would then bind the method param from the
	// lambda's *parameter* position instead of its *result* position (or reject
	// the correct result binding as inconsistent). Renaming to sentinels keeps
	// the two apart so inference reads the method param from the return type.
	methodParamNames := methodMeta.TypeParams
	var methodRenameMap map[string]transpiler.Type
	if len(methodMeta.TypeParams) > 0 {
		methodParamNames = make([]string, len(methodMeta.TypeParams))
		methodRenameMap = make(map[string]transpiler.Type, len(methodMeta.TypeParams))
		for i, tp := range methodMeta.TypeParams {
			fresh := freshMethodTypeParamName(i)
			methodParamNames[i] = fresh
			methodRenameMap[tp] = transpiler.NamedType{Name: fresh}
		}
		result = t.substituteInType(result, methodRenameMap)
	}

	// Substitute struct-level type params (e.g., T -> int for Array[int])
	if len(receiverGenericParams) > 0 && len(typeMeta.TypeParams) > 0 {
		result = t.substituteConcreteTypes(result, typeMeta.TypeParams, receiverGenericParams)
	}

	// Substitute method-level type params (now under their fresh sentinel names).
	if len(methodMeta.TypeParams) > 0 {
		if len(typeArgs) > 0 {
			// Use explicit type args (e.g., Zip[string])
			result = t.substituteConcreteTypes(result, methodParamNames, typeArgs)
		} else {
			// Try to infer method-level type params from arguments
			// For Receiver_Method calls, the method's regular params start after the receiver
			methodArgs := args
			if receiverArgIndex >= 0 && receiverArgIndex < len(args) {
				methodArgs = args[receiverArgIndex+1:]
			}
			inferredTypeArgs := t.inferMethodTypeParamsFromArgs(methodMeta, methodRenameMap, methodParamNames, methodArgs, hasSpread, typeMeta.TypeParams, receiverGenericParams)
			if len(inferredTypeArgs) > 0 {
				result = t.substituteConcreteTypes(result, methodParamNames, inferredTypeArgs)
			}
		}
	}
	if result == nil {
		return transpiler.NilType{}
	}
	return result
}

// stdCallTypeArgsAreParentParams reports whether the explicit type args on a
// std-qualified call named `name` map directly onto the parent type's own type
// parameters. This holds for constructor calls — direct constructors (`Some`,
// `Left`, ...), their lowered `_Apply` forms (`Left_Apply`), and tuple type
// constructors (`Tuple2`) — but NOT for monomorphized generic method calls
// (`Try_FlatMap[U, T]`, `Option_Map[U, T]`), whose type-arg list mixes method-
// level and receiver-level params. Method calls instead resolve through the
// Receiver_Method path, which substitutes those args into the method's own
// declared return type.
func (t *galaASTTransformer) stdCallTypeArgsAreParentParams(name string) bool {
	if _, ok := registry.StdConstructorRule(name); ok {
		return true
	}
	if strings.HasSuffix(name, "_Apply") {
		return true
	}
	return t.isTupleTypeName(name)
}

// resolveStdConstructorParentType checks if the given name is a std constructor or has a
// std type/constructor prefix, and returns the parent type name (e.g., "Option", "Either", "Try").
// Returns empty string if the name doesn't match any known std constructor pattern.
//
// When includeDirectConstructors is true, all known direct constructor names (Some, None, Left,
// Right, Success, Failure) are matched. When false, only Left and Right are matched as direct
// names — the others are handled by function metadata lookup (getFunction) for more accurate
// type parameter inference from arguments.
//
// In both modes, prefixed patterns (Option_*, Some_*, Either_*, Left_*, etc.) and
// tuple types/prefixes are always matched.
func (t *galaASTTransformer) resolveStdConstructorParentType(name string, includeDirectConstructors bool) string {
	// Check direct constructor names
	if includeDirectConstructors {
		if rule, ok := registry.StdConstructorRule(name); ok {
			return rule.ParentType
		}
	} else {
		// Only match Left and Right as direct names
		if name == transpiler.FuncLeft || name == transpiler.FuncRight {
			return transpiler.TypeEither
		}
	}
	// Check prefixed patterns (Option_*, Some_*, Either_*, Left_*, etc.)
	if parentType, ok := registry.StdParentTypeForPrefix(name); ok {
		return parentType
	}
	// Check tuple types and tuple prefixes
	if t.isTupleTypeName(name) || t.hasTupleTypePrefix(name) {
		return t.getTupleTypeFromName(name)
	}
	return ""
}

func (t *galaASTTransformer) resolveType(name string) transpiler.Type {
	if name == "" {
		return transpiler.NilType{}
	}
	return transpiler.ParseType(name)
}

// funcMetaToRawType returns the FuncType for a (possibly generic) function as
// declared, leaving its own type parameters as type-variables in the signature.
// Use this when callers need to unify the function's signature against an
// expected param type to bind both method-level and function-level type params.
func (t *galaASTTransformer) funcMetaToRawType(fm *transpiler.FunctionMetadata) transpiler.FuncType {
	return signatureType(fm.ParamTypes, fm.InoutParams, fm.Variadic, fm.ReturnType, fm.GoResults)
}

// signatureType is the FuncType of a declaration with the given parameter
// types and result type (VoidType for none, see transpiler.HasResult). A
// declaration with a Go result list (goResults non-nil) has those results
// instead: its value is a Go function with several results, and a call of
// that value is lifted as a Go call's is. The parameters are copied.
func signatureType(paramTypes []transpiler.Type, inout []bool, variadic bool, returnType transpiler.Type, goResults []transpiler.Type) transpiler.FuncType {
	ft := transpiler.FuncType{Params: append([]transpiler.Type(nil), paramTypes...), Inout: inout, Variadic: variadic && len(paramTypes) > 0}
	if goResults != nil {
		ft.Results = append([]transpiler.Type(nil), goResults...)
	} else if transpiler.HasResult(returnType) {
		ft.Results = []transpiler.Type{returnType}
	}
	return ft
}

// instantiateFuncMetaType substitutes the function's type parameters with
// concrete types and returns the resulting FuncType.
func (t *galaASTTransformer) instantiateFuncMetaType(fm *transpiler.FunctionMetadata, typeArgs []transpiler.Type) transpiler.FuncType {
	raw := t.funcMetaToRawType(fm)
	if len(fm.TypeParams) == 0 {
		return raw
	}
	substituted := t.substituteConcreteTypes(raw, fm.TypeParams, typeArgs)
	if ft, ok := substituted.(transpiler.FuncType); ok {
		return ft
	}
	return raw
}

// lookupBareFuncRefMeta resolves an expression that is a bare (unapplied)
// reference to a GALA function — either a plain identifier `fn` or a
// package-qualified selector `pkg.Fn` — to its FunctionMetadata. Returns nil
// when the expression is anything else.
func (t *galaASTTransformer) lookupBareFuncRefMeta(expr ast.Expr) *transpiler.FunctionMetadata {
	switch e := expr.(type) {
	case *ast.Ident:
		if fm, ok := t.functionByName(e.Name); ok {
			return fm
		}
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		if !ok {
			return nil
		}
		if fm, ok := t.functionForQualifier(x.Name, e.Sel.Name); ok {
			return fm
		}
	}
	return nil
}

// bareGenericFuncRefType resolves a bare reference to a GENERIC GALA function
// against the expected parameter type and returns the function's signature with
// its OWN type parameters instantiated.
//
// unifyForInference only binds type params that appear on its *pattern* side,
// so the function's declared signature is the pattern here and the expected
// type is the concrete side (the reverse of the usual argument direction). That
// is what binds e.g. the `T` of `func Identity[T any](x T) T` to `string` when
// the expected param type is `func(string) U`.
//
// A binding is only accepted when it is fully concrete: `foreign` lists the
// consumer's own (still unresolved) type-param names, and any binding that
// mentions one of them would merely trade the function's type variable for the
// consumer's, so the whole reference is rejected instead.
func (t *galaASTTransformer) bareGenericFuncRefType(expr ast.Expr, expected transpiler.Type, foreign []string) (transpiler.FuncType, bool) {
	expectedFT, isFT := expected.(transpiler.FuncType)
	if !isFT {
		return transpiler.FuncType{}, false
	}
	fm := t.lookupBareFuncRefMeta(expr)
	if fm == nil || len(fm.TypeParams) == 0 {
		return transpiler.FuncType{}, false
	}
	typeArgs, ok := t.funcRefTypeArgs(fm, expectedFT, foreign, false)
	if !ok {
		return transpiler.FuncType{}, false
	}
	return t.instantiateFuncMetaType(fm, typeArgs), true
}

// funcRefTypeArgs binds the type parameters of fm, a generic GALA function
// referenced bare, from expected, the function type it fills (see
// bareGenericFuncRefType), in fm.TypeParams order. They are renamed apart
// first: expected may name a type parameter of the consumer that shares its
// name (`bumpIt[B]` filling `Each[B any]`'s `func(B)`), which is another
// type (#1768). A binding naming one of foreign fails, and one to `any`
// unless anyOK: where expected is a parameter's own type, an `any` there is
// the program's (`show[any]` filling an `Array[any]`'s `Map`).
func (t *galaASTTransformer) funcRefTypeArgs(fm *transpiler.FunctionMetadata, expectedFT transpiler.FuncType, foreign []string, anyOK bool) ([]transpiler.Type, bool) {
	fresh := make([]string, len(fm.TypeParams))
	freshTypes := make([]transpiler.Type, len(fm.TypeParams))
	for i := range fm.TypeParams {
		fresh[i] = funcRefTypeParamPrefix + itoaInt(i)
		freshTypes[i] = transpiler.NamedType{Name: fresh[i]}
	}
	raw := t.instantiateFuncMetaType(fm, freshTypes)
	if len(raw.Params) != len(expectedFT.Params) {
		return nil, false
	}
	inferred := make(map[string]transpiler.Type)
	t.unifyForInference(raw, expectedFT, fresh, inferred)

	typeArgs := make([]transpiler.Type, 0, len(fresh))
	for _, tp := range fresh {
		bound, ok := inferred[tp]
		if !ok || transpiler.IsUnusable(bound) || (!anyOK && bound.IsAny()) {
			return nil, false
		}
		if len(foreign) > 0 {
			mentions := make(map[string]bool)
			t.collectReferencedParams(bound, foreign, mentions)
			if len(mentions) > 0 {
				return nil, false
			}
		}
		typeArgs = append(typeArgs, bound)
	}
	return typeArgs, true
}

// substituteConcreteTypes substitutes type parameters in a type with concrete types.
// For example, if returnType is Pair[B, A], typeParams is ["A", "B"], and concreteTypes is [int, string],
// the result will be Pair[string, int].
func (t *galaASTTransformer) substituteConcreteTypes(returnType transpiler.Type, typeParams []string, concreteTypes []transpiler.Type) transpiler.Type {
	if transpiler.IsUnusable(returnType) {
		return returnType
	}

	// Build a mapping from type parameter names to concrete types
	paramMap := make(map[string]transpiler.Type)
	for i, param := range typeParams {
		if i < len(concreteTypes) {
			paramMap[param] = concreteTypes[i]
		}
	}

	return t.substituteInType(returnType, paramMap)
}

// freshMethodTypeParamName returns a sentinel name for the i-th method type
// parameter that cannot collide with any user-written type name or type
// parameter (which are never prefixed with "__"). Used to alpha-rename a
// method's own type params so they stay distinct from identically-named
// receiver type arguments during unification-based inference.
func freshMethodTypeParamName(i int) string {
	return freshMethodTypeParamPrefix + itoaInt(i)
}

// freshMethodTypeParamPrefix starts every freshMethodTypeParamName.
const freshMethodTypeParamPrefix = "__mtp"

// itoaInt converts a small non-negative int to its decimal string without
// pulling in strconv at every call site.
func itoaInt(i int) string {
	if i == 0 {
		return "0"
	}
	var buf [20]byte
	n := len(buf)
	for i > 0 {
		n--
		buf[n] = byte('0' + i%10)
		i /= 10
	}
	return string(buf[n:])
}

// inferMethodTypeParamsFromArgs attempts to infer method-level type parameters from call arguments.
// For example, for FlatMap[U](f func(T) Try[U]) where the argument is a lambda returning Try[User],
// this function infers U = User.
//
// methodRenameMap / freshParamNames alpha-rename the method's own type params to
// collision-proof sentinels (see resolveMethodCallTypeWithParams); the returned
// slice is ordered to match freshParamNames (which is 1:1 with
// methodMeta.TypeParams). Pass a nil rename map and methodMeta.TypeParams to
// disable renaming.
func (t *galaASTTransformer) inferMethodTypeParamsFromArgs(methodMeta *transpiler.MethodMetadata, methodRenameMap map[string]transpiler.Type, freshParamNames []string, args []ast.Expr, hasSpread bool, structTypeParams []string, structTypeArgs []transpiler.Type) []transpiler.Type {
	if len(methodMeta.TypeParams) == 0 || len(methodMeta.ParamTypes) == 0 || len(args) == 0 {
		return nil
	}
	if len(freshParamNames) == 0 {
		freshParamNames = methodMeta.TypeParams
	}

	// First alpha-rename the method's own type params to sentinels, then
	// substitute struct-level type params in method param types.
	// e.g., for Try[User].FlatMap, substitute T -> User in func(T) Try[U] to get func(User) Try[U]
	substitutedParamTypes := make([]transpiler.Type, len(methodMeta.ParamTypes))
	for i, pt := range methodMeta.ParamTypes {
		renamed := pt
		if methodRenameMap != nil {
			renamed = t.substituteInType(pt, methodRenameMap)
		}
		substitutedParamTypes[i] = t.substituteConcreteTypes(renamed, structTypeParams, structTypeArgs)
	}

	// Build a mapping from method type param names to inferred concrete types
	inferredMap := make(map[string]transpiler.Type)

	// Type-param names that are NOT resolved yet at this point: binding a
	// referenced function's own type param to one of these would just swap one
	// type variable for another.
	foreign := append(append([]string{}, freshParamNames...), structTypeParams...)

	// Try to infer type params from each argument, untyped constants last
	// (constantsLast): `FoldLeft(0, f)` takes U from f when f fixes it.
	order, firstConst := constantsLast(args, t.isUntypedConstArg)
	var typed map[string]transpiler.Type
	for n, i := range order {
		if n == firstConst {
			// The constraints before the first untyped constant, as argTypeArgs.
			t.inferMethodFromConstraints(methodMeta, freshParamNames, structTypeParams, structTypeArgs, inferredMap)
			typed = maps.Clone(inferredMap)
		}
		arg := args[i]
		// A trailing argument of a variadic method fills its last parameter.
		pi := paramIndex(i, substitutedParamTypes, methodMeta.Variadic)
		if pi < 0 {
			continue
		}
		paramType := substitutedParamTypes[pi]

		// A bare (unapplied) reference to a GENERIC function has no type of its
		// own: its signature still contains its own type variables, so
		// getExprTypeNameManual cannot hand back something that unifies
		// usefully. Instantiate it against the expected parameter type
		// first, then unify with the concrete signature.
		if instFT, ok := t.bareGenericFuncRefType(arg, paramType, foreign); ok {
			t.unifyGoParam(paramType, instFT, freshParamNames, inferredMap)
			continue
		}

		// Get the actual type of the argument
		argType := t.getExprTypeNameManual(arg)
		if transpiler.IsUnusable(argType) {
			continue
		}
		// A spread `xs...` fills the variadic parameter, recorded element-wise,
		// with a whole slice: its element binds.
		if hasSpread && methodMeta.Variadic && i == len(args)-1 {
			elem, ok := t.spreadElemType(argType)
			if !ok {
				continue
			}
			argType = elem
		}

		// Try to unify paramType with argType to find type param substitutions
		t.unifyGoParam(paramType, argType, freshParamNames, inferredMap)
		if n >= firstConst {
			t.widenConstBinding(arg, paramType, freshParamNames, typed, inferredMap)
		}
	}
	t.inferMethodFromConstraints(methodMeta, freshParamNames, structTypeParams, structTypeArgs, inferredMap)

	// Build result in order of type params
	if len(inferredMap) == 0 {
		return nil
	}

	result := make([]transpiler.Type, len(freshParamNames))
	for i, paramName := range freshParamNames {
		if inferredType, ok := inferredMap[paramName]; ok {
			result[i] = inferredType
		} else {
			// Couldn't infer this type param
			return nil
		}
	}

	return result
}

// phantomTypeParams classifies the type parameters of a generic function or
// method whose parameters have types paramTypes: argBound holds those some
// parameter type mentions (Go infers them from the arguments); phantom lists
// the others, which appear only in the result (the `A` of
// `func InvalidOf[E, A](err E) Validated[E, A]`). Go can never infer a
// phantom type parameter from a call.
func (t *galaASTTransformer) phantomTypeParams(typeParams []string, paramTypes []transpiler.Type) (argBound map[string]bool, phantom []string) {
	argBound = make(map[string]bool)
	for _, pt := range paramTypes {
		t.collectReferencedParams(pt, typeParams, argBound)
	}
	for _, tp := range typeParams {
		if !argBound[tp] {
			phantom = append(phantom, tp)
		}
	}
	return argBound, phantom
}

// injectFuncPhantomTypeArgs wraps a generic free-function call target with
// explicit type arguments when it has phantom type parameters (see
// phantomTypeParams), which Go cannot infer. They come from expected, the type
// of the slot the call fills (pushed by lowerAgainst), matched against the
// declared result type — as a construction takes the type arguments its
// arguments leave open from its slot, and never from the enclosing function's
// result type unless the call is the result value. A phantom type parameter
// the slot does not determine is reported at line/col with the shared
// pasteable hint (uninferredTypeArgError) rather than emitted uninstantiated.
//
// Arg-bound params are resolved only from the arguments, never from the
// slot: a slot-derived guess could contradict the real argument. The one
// exception is a param only untyped constant arguments bind
// (constSlotTypeArgs): Go would give it the constant's default type, so the
// slot's is spelled (`Id[int64](0)`), with those before it. Since Go
// cannot infer a phantom one, the call is emitted with every type argument,
// so an arg-bound one GALA cannot type (an argument of unknown type) is an
// error too.
func (t *galaASTTransformer) injectFuncPhantomTypeArgs(fun ast.Expr, funcMeta *transpiler.FunctionMetadata, args []ast.Expr, hasSpread bool, expected transpiler.Type, line, col int) (ast.Expr, error) {
	if funcMeta == nil || len(funcMeta.TypeParams) == 0 {
		return fun, nil
	}
	// Skip when explicit type args are already present.
	switch fun.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		return fun, nil
	}
	argBound, phantom := t.phantomTypeParams(funcMeta.TypeParams, inferringParamTypes(filledParamTypes(funcMeta, len(args), hasSpread), funcMeta.Variadic, args))
	if len(phantom) == 0 && !slices.ContainsFunc(args, t.isWeakConstArg) {
		// Every type param is determined by an argument — leave it to Go.
		return fun, nil
	}
	fromSlot := t.resultSlotTypeArgs(funcMeta.ReturnType, funcMeta.TypeParams, expected)
	resolved := t.argTypeArgs(funcMeta, args, hasSpread)
	constBound := t.constSlotTypeArgs(funcMeta, args, hasSpread, resolved, fromSlot)
	// The call spells every type argument when one is phantom, else those up
	// to the last constBound one; Go infers the rest from the arguments.
	spelled := funcMeta.TypeParams
	if len(phantom) == 0 {
		end := 0
		for i, tp := range funcMeta.TypeParams {
			if constBound[tp] {
				end = i + 1
			}
		}
		if end == 0 {
			return fun, nil
		}
		spelled = funcMeta.TypeParams[:end]
	}

	// Arg-bound params come from the arguments, phantom and constBound ones
	// from the slot.
	for tp, typ := range fromSlot {
		if !argBound[tp] || constBound[tp] {
			resolved[tp] = typ
		}
	}
	t.fixConstThunks(args, funcMeta.TypeParams, func(i int) transpiler.Type {
		if pi := funcParamIndex(funcMeta, i); pi >= 0 {
			return funcMeta.ParamTypes[pi]
		}
		return nil
	}, resolved)
	instantiated, missing := t.completeTypeArgs(fun, spelled, nil, resolved)
	if missing != nil && !slices.ContainsFunc(missing, func(tp string) bool { return argBound[tp] }) {
		if typeArgs := t.goMethodTypeArgs(uninferredSite(line, col), funcMeta.TypeParams, funcMeta.TypeParamConstraints, resolved); typeArgs != nil {
			return withTypeArgs(fun, typeArgs), nil
		}
	}
	if slices.ContainsFunc(missing, func(tp string) bool { return argBound[tp] }) {
		// No slot fixes an argument whose type is unknown.
		return nil, t.unknownArgTypeError(line, col, t.argCalleeName(fun), missing, args, true)
	}
	if missing != nil {
		// `EmptyArray()` returns a Ptr[Array[T]]: an Array[int] slot does
		// not fix T because the call has the wrong type for it.
		if ptr, ok := funcMeta.ReturnType.(transpiler.PointerType); ok {
			if meta := t.pointeeOfSlot(ptr, expected); meta != nil {
				// What it would return given the slot's type arguments.
				ptr.Elem = expected
				return nil, pointerForValueError(srcRange{line: line, col: col}, t.argCalleeName(fun)+"(...)", ptr, expected, meta, "")
			}
		}
		return nil, t.uninferredCallTypeArgError(line, col, fun, funcMeta.ReturnType, funcMeta.TypeParams, resolved, missing, args)
	}
	// The slot's type arguments are checked as written ones are; the
	// arguments' are checked where the arguments are (checkPtrCallTypeArgs).
	if err := t.checkPtrSlotTypeArgs(t.argCalleeName(fun), funcMeta, resolved, argBound, line, col); err != nil {
		return nil, err
	}
	// A `nil` argument takes its parameter's type, now that the type
	// arguments it names are spelled.
	if !hasSpread {
		for i, arg := range args {
			arg = ast.Unparen(arg) // `(nil)` is the same nil
			if !isNilIdent(arg) {
				continue
			}
			pi := funcParamIndex(funcMeta, i)
			if pi < 0 {
				continue
			}
			// Typed only when every type parameter the parameter's type
			// names is resolved; a resolved one may be a type parameter of
			// the caller under the same name.
			named := map[string]bool{}
			t.collectReferencedParams(funcMeta.ParamTypes[pi], funcMeta.TypeParams, named)
			allResolved := true
			for tp := range named {
				allResolved = allResolved && !transpiler.IsUnusable(resolved[tp])
			}
			if allResolved {
				t.typeNilAs(arg, t.substituteInType(funcMeta.ParamTypes[pi], resolved))
			}
		}
	}
	return instantiated, nil
}

// inferringParamTypes is paramTypes, of a function or method whose last
// parameter is variadic when variadic, without the parameters args fills with
// a bare `nil`, written or a default: Go infers no type argument from an
// untyped nil, so a type parameter only such a parameter mentions is as
// phantom as one only the result does (`first[T any](p *T = nil)` called as
// `first()`). A spread argument is no bare nil, so it binds.
func inferringParamTypes(paramTypes []transpiler.Type, variadic bool, args []ast.Expr) []transpiler.Type {
	isNil := func(arg ast.Expr) bool { return isNilIdent(ast.Unparen(arg)) } // `(nil)` is the same nil
	if !slices.ContainsFunc(args, isNil) {
		return paramTypes
	}
	// A parameter binds unless an argument reaches it and every one that
	// does is a bare nil.
	reached := make([]bool, len(paramTypes))
	binds := make([]bool, len(paramTypes))
	for i, arg := range args {
		if pi := paramIndex(i, paramTypes, variadic); pi >= 0 {
			reached[pi] = true
			binds[pi] = binds[pi] || !isNil(arg)
		}
	}
	out := make([]transpiler.Type, 0, len(paramTypes))
	for pi, typ := range paramTypes {
		if !reached[pi] || binds[pi] {
			out = append(out, typ)
		}
	}
	return out
}

// filledParamTypes is the types of the parameters of funcMeta that a call with
// nargs arguments fills: a variadic parameter no argument reaches binds no
// type parameter, so `ArrayOf()` takes its `T` from the slot, as a call of a
// function with no parameters does.
func filledParamTypes(funcMeta *transpiler.FunctionMetadata, nargs int, hasSpread bool) []transpiler.Type {
	params := funcMeta.ParamTypes
	if funcMeta.Variadic && !hasSpread && nargs < len(params) {
		return params[:len(params)-1]
	}
	return params
}

// instantiateNullaryGenericCall gives a call with no arguments to a generic
// GALA function that needs none, such as `magic[T any]() Option[T]` or the
// variadic `ArrayOf[T any](elements ...T)`, its type arguments from the slot
// the call fills (see injectFuncPhantomTypeArgs): Go infers type arguments
// from call arguments only. line/col locate its `(`.
func (t *galaASTTransformer) instantiateNullaryGenericCall(fun ast.Expr, line, col int) (ast.Expr, error) {
	switch fun.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		return fun, nil
	}
	name := t.extractFuncName(fun)
	if name == "" {
		return fun, nil
	}
	meta := t.getFunction(name)
	if meta == nil || len(meta.TypeParams) == 0 || len(filledParamTypes(meta, 0, false)) > 0 {
		return fun, nil
	}
	pending := t.expectedArgTypes.peek()
	rewritten, err := t.injectFuncPhantomTypeArgs(fun, meta, nil, false, pending, line, col)
	if err == nil && pending != nil {
		t.expectedArgTypes.consume()
	}
	return rewritten, err
}

// collectReferencedParams records, into out, every name from params that appears
// anywhere within typ (matched by simple name, package prefix stripped). Used to
// distinguish type params a call's arguments can pin (they appear in a parameter
// type) from phantom params (they do not).
func (t *galaASTTransformer) collectReferencedParams(typ transpiler.Type, params []string, out map[string]bool) {
	if typ == nil || typ.IsNil() {
		return
	}
	match := func(name string) {
		stripped := stripPackagePrefix(name)
		for _, p := range params {
			if name == p || stripped == p {
				out[p] = true
			}
		}
	}
	switch v := typ.(type) {
	case transpiler.BasicType:
		match(v.Name)
	case transpiler.NamedType:
		if t.mayNameTypeParam(v) {
			match(v.Name)
		}
	case transpiler.GenericType:
		t.collectReferencedParams(v.Base, params, out)
		for _, p := range v.Params {
			t.collectReferencedParams(p, params, out)
		}
	case transpiler.ArrayType:
		t.collectReferencedParams(v.Elem, params, out)
	case transpiler.ChanType:
		t.collectReferencedParams(v.Elem, params, out)
	case transpiler.StructType, transpiler.InterfaceType:
		for _, f := range transpiler.MemberTypes(v) {
			t.collectReferencedParams(f, params, out)
		}
	case transpiler.PointerType:
		t.collectReferencedParams(v.Elem, params, out)
	case transpiler.MapType:
		t.collectReferencedParams(v.Key, params, out)
		t.collectReferencedParams(v.Elem, params, out)
	case transpiler.FuncType:
		for _, p := range v.Params {
			t.collectReferencedParams(p, params, out)
		}
		for _, r := range v.Results {
			t.collectReferencedParams(r, params, out)
		}
	}
}

// inferFuncTypeParamsFromArgs attempts to infer type parameters for standalone function calls.
// For example, for ArrayOf[T any](elements ...T) Array[T] where the arguments are [1, 2, 3],
// this function infers T = int.
func (t *galaASTTransformer) inferFuncTypeParamsFromArgs(fMeta *transpiler.FunctionMetadata, args []ast.Expr, hasEllipsis bool) []transpiler.Type {
	if len(fMeta.TypeParams) == 0 || len(args) == 0 {
		return nil
	}
	inferredMap := t.argTypeArgs(fMeta, args, hasEllipsis)
	if len(inferredMap) == 0 {
		return nil
	}
	result := make([]transpiler.Type, len(fMeta.TypeParams))
	for i, paramName := range fMeta.TypeParams {
		inferredType, ok := inferredMap[paramName]
		if !ok {
			return nil // couldn't infer this type param
		}
		result[i] = inferredType
	}
	return result
}

// constSlotTypeArgs reports the type parameters of fMeta that only untyped
// constant arguments, bare or passed by name, bind (isWeakConstArg) and that
// fromSlot, the slot the call fills, binds to another type than the
// constants'. Go infers such a parameter as the constant's default type
// (`int` for the `0` of `Id(0)` in an `int64` slot), so the call has to spell
// the slot's. bound is what all the arguments bind (argTypeArgs).
func (t *galaASTTransformer) constSlotTypeArgs(fMeta *transpiler.FunctionMetadata, args []ast.Expr, hasEllipsis bool, bound, fromSlot map[string]transpiler.Type) map[string]bool {
	if len(fromSlot) == 0 {
		return nil
	}
	typedArgs := make([]ast.Expr, len(args))
	for i, arg := range args {
		if !t.isWeakConstArg(arg) {
			typedArgs[i] = arg
		}
	}
	typed := t.argTypeArgs(fMeta, typedArgs, hasEllipsis)
	var out map[string]bool
	for tp, inferred := range bound {
		slot, ok := fromSlot[tp]
		if _, byTyped := typed[tp]; !ok || byTyped || transpiler.IsUnusableOrAny(slot) || slot.String() == inferred.String() {
			continue
		}
		if out == nil {
			out = make(map[string]bool)
		}
		out[tp] = true
	}
	return out
}

// constantsLast is the indices of args, those of the untyped constants
// (isConst) after the others. Go binds a type parameter from an untyped
// constant argument only when no typed argument binds it, so inference that
// unifies the arguments in this order binds what Go does. firstConst is the
// position in order of the first constant (len(order) when there is none).
func constantsLast(args []ast.Expr, isConst func(ast.Expr) bool) (order []int, firstConst int) {
	order = make([]int, 0, len(args))
	var consts []int
	for i, arg := range args {
		if arg != nil && isConst(arg) {
			consts = append(consts, i)
		} else {
			order = append(order, i)
		}
	}
	return append(order, consts...), len(order)
}

// widenConstBinding runs after paramType is unified with the type of arg, an
// untyped constant (constants bind last, constantsLast). When paramType is a
// type parameter that only constants bind (typed holds the bindings made
// before the first constant), it takes the default type of the largest kind
// among them, as Go infers it: `cmp.Or(0, 2.5)` binds float64, though its
// first constant is an int.
func (t *galaASTTransformer) widenConstBinding(arg ast.Expr, paramType transpiler.Type, typeParams []string, typed, inferred map[string]transpiler.Type) {
	// Spelled bare or, from another package, qualified (`lib.T`), as
	// unifyForInference matches it.
	var tp string
	switch v := unwrapValueMarkers(paramType).(type) {
	case transpiler.BasicType:
		tp = v.Name
	case transpiler.NamedType:
		if t.mayNameTypeParam(v) {
			tp = v.Name
		}
	}
	if !slices.Contains(typeParams, tp) {
		return
	}
	cur, bound := inferred[tp]
	if _, byTyped := typed[tp]; !bound || byTyped {
		return
	}
	def, numeric := t.untypedNumericConstExprDefault(arg)
	if have := numericConstRank(cur.String()); numeric && have >= 0 && numericConstRank(def) > have {
		inferred[tp] = transpiler.BasicType{Name: def}
	}
}

// argTypeArgs binds fMeta's type parameters from the lowered arguments of a
// call, unifying each parameter type with its argument's type; only those an
// argument determines appear in the result. A nil argument binds nothing.
func (t *galaASTTransformer) argTypeArgs(fMeta *transpiler.FunctionMetadata, args []ast.Expr, hasEllipsis bool) map[string]transpiler.Type {
	inferredMap := make(map[string]transpiler.Type)
	// As for a Go callee (inferGoTypeArgs), the constraints have their say
	// before the first untyped constant: `fold(floats, 0, f)` with
	// `S SliceOf[E]` takes E from floats, not from 0.
	order, firstConst := constantsLast(args, t.isUntypedConstArg)
	var typed map[string]transpiler.Type
	for n, i := range order {
		if n == firstConst {
			t.inferFromConstraints(fMeta.TypeParams, fMeta.TypeParamConstraints, inferredMap)
			typed = maps.Clone(inferredMap)
		}
		arg := args[i]
		if arg == nil {
			continue
		}
		pi := funcParamIndex(fMeta, i)
		if pi < 0 || fMeta.ParamTypes[pi] == nil {
			continue
		}
		paramType := fMeta.ParamTypes[pi]

		// Get the actual type of the argument
		argType := t.getExprTypeNameManual(arg)
		if transpiler.IsUnusable(argType) {
			continue
		}

		// When spread operator is used (e.g., ArrayOf(keys...)), the last arg's
		// type is []T but the variadic param type has already been unwrapped
		// to T, so we need to unwrap the arg type as well to get the element type.
		if hasEllipsis && i == len(args)-1 {
			elem, ok := t.spreadElemType(argType)
			if !ok {
				continue
			}
			argType = elem
		}

		// Try to unify paramType with argType to find type param substitutions
		t.unifyGoParam(paramType, argType, fMeta.TypeParams, inferredMap)
		if n >= firstConst {
			t.widenConstBinding(arg, paramType, fMeta.TypeParams, typed, inferredMap)
		}
	}
	t.inferFromConstraints(fMeta.TypeParams, fMeta.TypeParamConstraints, inferredMap)
	return inferredMap
}

// unifyForInference attempts to unify a pattern type with a concrete type to infer type parameters.
// This is used to infer method-level type params from call arguments.
func (t *galaASTTransformer) unifyForInference(pattern, concrete transpiler.Type, typeParams []string, inferredMap map[string]transpiler.Type) bool {
	if pattern == nil || concrete == nil || pattern.IsNil() || concrete.IsNil() {
		return false
	}

	// The transparent boundary marker unifies exactly as its inner type: a
	// declared param `Sendable[func() T]` must infer T from a `func() int`
	// argument just like a plain `func() T` would. Peel it off on either side.
	if inner, ok := transpiler.UnwrapSendable(pattern); ok {
		return t.unifyForInference(inner, concrete, typeParams, inferredMap)
	}
	if inner, ok := transpiler.UnwrapSendable(concrete); ok {
		return t.unifyForInference(pattern, inner, typeParams, inferredMap)
	}

	// Check if pattern is one of the type parameters we're looking for: a
	// name, also without its package prefix ("collection_immutable.T" -> "T"),
	// but not a type of that name (mayNameTypeParam), nor a type built from
	// one (`*units.T`), whose spelling ends in it.
	var patternName string
	switch v := pattern.(type) {
	case transpiler.BasicType:
		patternName = v.Name
	case transpiler.NamedType:
		if t.mayNameTypeParam(v) {
			patternName = v.Name
		}
	}
	for _, tp := range typeParams {
		if patternName == tp {
			// Found a type parameter - record the inferred type
			if existing, ok := inferredMap[tp]; ok {
				// Already have an inference - check consistency
				return existing.String() == concrete.String()
			}
			inferredMap[tp] = concrete
			return true
		}
	}

	// Check if both are array types
	patternArr, patternIsArr := pattern.(transpiler.ArrayType)
	concreteArr, concreteIsArr := concrete.(transpiler.ArrayType)
	if patternIsArr && concreteIsArr {
		// Arrays of two lengths never unify. A Go signature recorded in the
		// lossy spelling reads an array parameter as a slice (see
		// goTypeToTranspilerType), so a slice pattern still takes an array's
		// element type.
		if patternArr.Fixed && concreteArr.Fixed && patternArr.Len != concreteArr.Len {
			return false
		}
		return t.unifyForInference(patternArr.Elem, concreteArr.Elem, typeParams, inferredMap)
	}

	// Check if both are pointer types
	patternPtr, patternIsPtr := pattern.(transpiler.PointerType)
	concretePtr, concreteIsPtr := concrete.(transpiler.PointerType)
	if patternIsPtr && concreteIsPtr {
		return t.unifyForInference(patternPtr.Elem, concretePtr.Elem, typeParams, inferredMap)
	}

	// Check if both are channel types. A `chan T` argument fills a `<-chan T`
	// parameter, so the directions need not agree.
	patternChan, patternIsChan := pattern.(transpiler.ChanType)
	concreteChan, concreteIsChan := concrete.(transpiler.ChanType)
	if patternIsChan && concreteIsChan {
		return t.unifyForInference(patternChan.Elem, concreteChan.Elem, typeParams, inferredMap)
	}

	// Anonymous structs unify field by field when their fields are the same
	// fields: name, embedding and tag, in order.
	patternStruct, patternIsStruct := pattern.(transpiler.StructType)
	concreteStruct, concreteIsStruct := concrete.(transpiler.StructType)
	if patternIsStruct && concreteIsStruct {
		if len(patternStruct.Fields) != len(concreteStruct.Fields) {
			return false
		}
		unified := true
		for i, f := range patternStruct.Fields {
			c := concreteStruct.Fields[i]
			if f.Name != c.Name || f.Embedded != c.Embedded || f.Tag != c.Tag {
				return false
			}
			unified = t.unifyForInference(f.Type, c.Type, typeParams, inferredMap) && unified
		}
		return unified
	}

	// Inline interfaces unify method by method when they have the same
	// methods, in order.
	patternIface, patternIsIface := pattern.(transpiler.InterfaceType)
	concreteIface, concreteIsIface := concrete.(transpiler.InterfaceType)
	if patternIsIface && concreteIsIface {
		if len(patternIface.Methods) != len(concreteIface.Methods) {
			return false
		}
		unified := true
		for i, m := range patternIface.Methods {
			c := concreteIface.Methods[i]
			if m.Name != c.Name {
				return false
			}
			unified = t.unifyForInference(m.Type, c.Type, typeParams, inferredMap) && unified
		}
		return unified
	}

	// Check if both are map types
	patternMap, patternIsMap := pattern.(transpiler.MapType)
	concreteMap, concreteIsMap := concrete.(transpiler.MapType)
	if patternIsMap && concreteIsMap {
		t.unifyForInference(patternMap.Key, concreteMap.Key, typeParams, inferredMap)
		t.unifyForInference(patternMap.Elem, concreteMap.Elem, typeParams, inferredMap)
		return true
	}

	// Check if both are function types
	patternFunc, patternIsFunc := pattern.(transpiler.FuncType)
	concreteFunc, concreteIsFunc := concrete.(transpiler.FuncType)
	if patternIsFunc && concreteIsFunc {
		// Unify parameter types
		for i, pParam := range patternFunc.Params {
			if i < len(concreteFunc.Params) {
				t.unifyForInference(pParam, concreteFunc.Params[i], typeParams, inferredMap)
			}
		}
		// Unify result types
		for i, pResult := range patternFunc.Results {
			if i < len(concreteFunc.Results) {
				t.unifyForInference(pResult, concreteFunc.Results[i], typeParams, inferredMap)
			}
		}
		return true
	}

	// Check if both are generic types
	patternGen, patternIsGen := pattern.(transpiler.GenericType)
	concreteGen, concreteIsGen := concrete.(transpiler.GenericType)
	// Generic types with different bases can still meet through an alias,
	// below.
	if patternIsGen && concreteIsGen &&
		stripPackagePrefix(patternGen.Base.BaseName()) == stripPackagePrefix(concreteGen.Base.BaseName()) {
		// Unify type parameters
		for i := range patternGen.Params {
			if i < len(concreteGen.Params) {
				t.unifyForInference(patternGen.Params[i], concreteGen.Params[i], typeParams, inferredMap)
			}
		}
		return true
	}

	// Check if named types match (handling package prefixes)
	if stripPackagePrefix(pattern.BaseName()) == stripPackagePrefix(concrete.BaseName()) {
		return true
	}

	// Either side may name an alias of the shape the other spells out:
	// `Checked` for `type Checked Try[Email]` against `Try[T]`. Unify against
	// what the alias names. An alias unifies with itself by the name check
	// above, without being expanded.
	if end, ok := t.unaliased(concrete); ok {
		return t.unifyForInference(pattern, end, typeParams, inferredMap)
	}
	if end, ok := t.unaliased(pattern); ok {
		return t.unifyForInference(end, concrete, typeParams, inferredMap)
	}
	return false
}

// substituteInType recursively substitutes type parameters in a type
func (t *galaASTTransformer) substituteInType(typ transpiler.Type, paramMap map[string]transpiler.Type) transpiler.Type {
	return t.substituteInTypeDepth(typ, paramMap, 0, true)
}

// substituteGoTypeParams is substituteInType for a Go signature, where a type
// parameter is never package-qualified: `testing.T` in
// `func (b Box[T]) Run(f func(*testing.T))` is not the receiver's T.
func (t *galaASTTransformer) substituteGoTypeParams(typ transpiler.Type, paramMap map[string]transpiler.Type) transpiler.Type {
	return t.substituteInTypeDepth(typ, paramMap, 0, false)
}

// substituteInTypeDepth is the depth-tracked implementation of substituteInType.
// qualifiedToo also substitutes a package-qualified NamedType whose bare name
// is a key of paramMap, as an unbound type parameter may be spelled (`std.T`),
// but not a type of that name (mayNameTypeParam).
// It guards against pathological cycles (e.g., a type map that maps T -> Foo[T])
// by bailing out past maxTypeSubstDepth levels and returning the un-substituted
// subterm. A runtime-visible panic would mask the root cause; the defensive
// return surfaces via failed type checks in the caller.
func (t *galaASTTransformer) substituteInTypeDepth(typ transpiler.Type, paramMap map[string]transpiler.Type, depth int, qualifiedToo bool) transpiler.Type {
	if transpiler.IsUnusable(typ) {
		return typ
	}
	const maxTypeSubstDepth = 64
	if depth > maxTypeSubstDepth {
		// Cycle or pathological nesting — leave the subterm unchanged rather
		// than recurse further. Callers will either notice the un-substituted
		// type parameter or fall through to the "any" fallback.
		return typ
	}
	depth++

	switch v := typ.(type) {
	case transpiler.BasicType:
		if concrete, ok := paramMap[v.Name]; ok {
			return concrete
		}
		return v
	case transpiler.NamedType:
		if concrete, ok := paramMap[v.Name]; ok && (v.Package == "" || qualifiedToo && t.mayNameTypeParam(v)) {
			return concrete
		}
		return v
	case transpiler.GenericType:
		newParams := make([]transpiler.Type, len(v.Params))
		for i, param := range v.Params {
			newParams[i] = t.substituteInTypeDepth(param, paramMap, depth, qualifiedToo)
		}
		newBase := t.substituteInTypeDepth(v.Base, paramMap, depth, qualifiedToo)
		if namedBase, ok := newBase.(transpiler.NamedType); ok {
			return transpiler.GenericType{
				Base:   namedBase,
				Params: newParams,
			}
		}
		return transpiler.GenericType{
			Base:   v.Base,
			Params: newParams,
		}
	case transpiler.ArrayType:
		v.Elem = t.substituteInTypeDepth(v.Elem, paramMap, depth, qualifiedToo)
		return v
	case transpiler.ChanType:
		return transpiler.ChanType{Elem: t.substituteInTypeDepth(v.Elem, paramMap, depth, qualifiedToo), Dir: v.Dir}
	case transpiler.StructType, transpiler.InterfaceType:
		return transpiler.MapMembers(v, func(f transpiler.Type) transpiler.Type {
			return t.substituteInTypeDepth(f, paramMap, depth, qualifiedToo)
		})
	case transpiler.PointerType:
		return transpiler.PointerType{Elem: t.substituteInTypeDepth(v.Elem, paramMap, depth, qualifiedToo), NonNull: v.NonNull}
	case transpiler.MapType:
		return transpiler.MapType{
			Key:  t.substituteInTypeDepth(v.Key, paramMap, depth, qualifiedToo),
			Elem: t.substituteInTypeDepth(v.Elem, paramMap, depth, qualifiedToo),
		}
	case transpiler.FuncType:
		newParams := make([]transpiler.Type, len(v.Params))
		for i, p := range v.Params {
			newParams[i] = t.substituteInTypeDepth(p, paramMap, depth, qualifiedToo)
		}
		newResults := make([]transpiler.Type, len(v.Results))
		for i, r := range v.Results {
			newResults[i] = t.substituteInTypeDepth(r, paramMap, depth, qualifiedToo)
		}
		return transpiler.FuncType{Params: newParams, Results: newResults, Inout: v.Inout, Variadic: v.Variadic}
	default:
		return typ
	}
}

// isFuncOrTupleType reports whether typ is a function type (directly or through
// a named function type) or a tuple type: the constructor-argument slots a
// lambda or a tuple literal is typed by even while the struct's type arguments
// are only partly known.
func (t *galaASTTransformer) isFuncOrTupleType(typ transpiler.Type) bool {
	if gt, ok := typ.(transpiler.GenericType); ok && t.isTupleTypeName(gt.Base.String()) {
		return true
	}
	return t.resolveTranspilerTypeAsFuncType(typ) != nil
}

// isTupleTypeName checks if a name is exactly a TupleN type name
// Handles both prefixed (std.Tuple3) and unprefixed (Tuple3) names
func (t *galaASTTransformer) isTupleTypeName(name string) bool {
	// Strip std. prefix if present
	normalizedName := name
	if hasStdPrefix(name) {
		normalizedName = stripStdPrefix(name)
	}
	switch normalizedName {
	case transpiler.TypeTuple, transpiler.TypeTuple3, transpiler.TypeTuple4,
		transpiler.TypeTuple5, transpiler.TypeTuple6, transpiler.TypeTuple7,
		transpiler.TypeTuple8, transpiler.TypeTuple9, transpiler.TypeTuple10:
		return true
	}
	return false
}

// hasTupleTypePrefix checks if a name has a TupleN_ prefix
func (t *galaASTTransformer) hasTupleTypePrefix(name string) bool {
	tupleTypes := []string{
		transpiler.TypeTuple10, transpiler.TypeTuple9, transpiler.TypeTuple8,
		transpiler.TypeTuple7, transpiler.TypeTuple6, transpiler.TypeTuple5,
		transpiler.TypeTuple4, transpiler.TypeTuple3, transpiler.TypeTuple,
	}
	for _, tt := range tupleTypes {
		if strings.HasPrefix(name, tt+"_") {
			return true
		}
	}
	return false
}

// getTupleTypeFromName extracts the TupleN type name from a name that starts with a tuple type
func (t *galaASTTransformer) getTupleTypeFromName(name string) string {
	// Check in order of longest to shortest to handle Tuple10 before Tuple
	tupleTypes := []string{
		transpiler.TypeTuple10, transpiler.TypeTuple9, transpiler.TypeTuple8,
		transpiler.TypeTuple7, transpiler.TypeTuple6, transpiler.TypeTuple5,
		transpiler.TypeTuple4, transpiler.TypeTuple3, transpiler.TypeTuple,
	}
	for _, tt := range tupleTypes {
		if name == tt || strings.HasPrefix(name, tt+"_") {
			return tt
		}
	}
	return transpiler.TypeTuple
}

// getReceiverTypeArgs extracts type arguments from a receiver type and converts them to ast.Expr.
// For example, for *Array[int] or Array[int], it returns [int] as []ast.Expr.
func (t *galaASTTransformer) getReceiverTypeArgs(recvType transpiler.Type) []ast.Expr {
	if transpiler.IsUnusable(recvType) {
		return nil
	}
	// Unwrap pointer type
	if ptr, ok := recvType.(transpiler.PointerType); ok {
		return t.getReceiverTypeArgs(ptr.Elem)
	}
	// Extract type params from generic type
	if gen, ok := recvType.(transpiler.GenericType); ok {
		var args []ast.Expr
		for _, param := range gen.Params {
			args = append(args, t.typeToExpr(param))
		}
		return args
	}
	return nil
}

// getReceiverTypeArgStrings extracts the printed type arguments of a receiver
// type, for messages and method-name lookups (bind).
// For example, for *Container[int], it returns ["int"].
func (t *galaASTTransformer) getReceiverTypeArgStrings(recvType transpiler.Type) []string {
	if transpiler.IsUnusable(recvType) {
		return nil
	}
	// Unwrap pointer type
	if ptr, ok := recvType.(transpiler.PointerType); ok {
		return t.getReceiverTypeArgStrings(ptr.Elem)
	}
	// Extract type params from generic type
	if gen, ok := recvType.(transpiler.GenericType); ok {
		var args []string
		for _, param := range gen.Params {
			args = append(args, param.String())
		}
		return args
	}
	return nil
}

// getReceiverTypeArgTypes extracts the receiver's type arguments as
// transpiler.Type values, preserving full type information — notably ImportPath,
// which the getReceiverTypeArgStrings + ParseType string round trip drops. This
// keeps a foreign type whose package name collides with the current GALA package
// (io/fs's "fs" vs GALA's own `fs`, distinguishable only by ImportPath) correctly
// qualified when substituted into a monadic combinator's lambda param type.
// The result aliases the receiver type's params; callers must not mutate it.
func (t *galaASTTransformer) getReceiverTypeArgTypes(recvType transpiler.Type) []transpiler.Type {
	if transpiler.IsUnusable(recvType) {
		return nil
	}
	if ptr, ok := recvType.(transpiler.PointerType); ok {
		return t.getReceiverTypeArgTypes(ptr.Elem)
	}
	if gen, ok := recvType.(transpiler.GenericType); ok {
		return gen.Params
	}
	return nil
}

// exprToTypeString converts an ast.Expr to a type string.
func (t *galaASTTransformer) exprToTypeString(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			return x.Name + "." + e.Sel.Name
		}
	case *ast.StarExpr:
		// The `*T` of a non-null Ptr[T] reads back as one (ParseType).
		if t.isPtrTypeExpr(e) {
			return galaparser.PtrTypeName + "[" + t.exprToTypeString(e.X) + "]"
		}
		return "*" + t.exprToTypeString(e.X)
	case *ast.IndexExpr:
		return t.exprToTypeString(e.X) + "[" + t.exprToTypeString(e.Index) + "]"
	case *ast.IndexListExpr:
		var params []string
		for _, idx := range e.Indices {
			params = append(params, t.exprToTypeString(idx))
		}
		return t.exprToTypeString(e.X) + "[" + strings.Join(params, ", ") + "]"
	case *ast.Ellipsis:
		if elt := t.exprToTypeString(e.Elt); elt != "" {
			return "..." + elt
		}
	case *ast.FuncType:
		// A function type written as an explicit type argument
		// (`Some[func(int) int](f)`), spelled as transpiler.FuncType is.
		params, ok := t.fieldTypeStrings(e.Params)
		results, okResults := t.fieldTypeStrings(e.Results)
		if !ok || !okResults {
			return ""
		}
		s := "func(" + strings.Join(params, ", ") + ")"
		if len(results) == 1 {
			s += " " + results[0]
		} else if len(results) > 1 {
			s += " (" + strings.Join(results, ", ") + ")"
		}
		return s
	case *ast.StructType:
		// An anonymous struct as typeToExpr emits it, spelled as
		// transpiler.StructType is.
		if st, ok := t.astTypeToTranspilerType(e).(transpiler.StructType); ok {
			return st.String()
		}
	}
	return ""
}

// fieldTypeStrings spells the type of each entry of fl, a function type's
// parameters or results, once per name; false when one has no spelling.
func (t *galaASTTransformer) fieldTypeStrings(fl *ast.FieldList) ([]string, bool) {
	if fl == nil {
		return nil, true
	}
	var out []string
	for _, f := range fl.List {
		ft := t.exprToTypeString(f.Type)
		if ft == "" {
			return nil, false
		}
		for range max(1, len(f.Names)) {
			out = append(out, ft)
		}
	}
	return out, true
}

// substituteTranspilerTypeParams substitutes type parameters in a type with their concrete values.
// Delegates to substituteInType after converting the string-keyed map to a Type-keyed map.
func (t *galaASTTransformer) substituteTranspilerTypeParams(typ transpiler.Type, subst typeSubstMap) transpiler.Type {
	if typ == nil || typ.IsNil() || len(subst) == 0 {
		return typ
	}
	return t.substituteInType(typ, subst)
}

// getGoFuncReturnTypeForCall resolves a Go function's return type AT A CALL SITE
// (package-qualified calls like fmt.Sprintf, strings.Split, go_interop.MapPut),
// instantiating the callee's declared type parameters with the type arguments the
// call binds them to.
//
// GoTypeInfo stores the signature exactly as declared, which for a generic callee
// still mentions that callee's own type parameters — e.g.
// `func MapPut[K comparable, V any](m map[K]V, …) map[K]V` yields `map[K]V`. That
// is fine for a bare `val x = MapPut(m, …)` (nothing forces the type into the
// output) but wrong the moment the transpiler must write the type down, as it must
// for a lambda's synthesized result clause: `func() map[K]V` names identifiers that
// exist only inside the callee's signature. GALA generic callees never had this
// problem because their FunctionMetadata path already substitutes; this is the same
// step for the Go path, so every Go-function return resolution goes through here.
func (t *galaASTTransformer) getGoFuncReturnTypeForCall(qualifiedName string, e *ast.CallExpr, typeArgs []transpiler.Type) transpiler.Type {
	if t.goTypeInfo == nil {
		return transpiler.NilType{}
	}
	sig := t.goTypeInfo.GetFuncSignature(qualifiedName)
	if sig == nil || len(sig.Returns) == 0 || sig.Returns[0] == nil {
		return transpiler.NilType{}
	}
	var args []ast.Expr
	hasEllipsis := false
	if e != nil {
		args = e.Args
		hasEllipsis = e.Ellipsis != token.NoPos
	}
	return t.instantiateGoSignatureReturn(sig, args, typeArgs, hasEllipsis)
}

// inferGoSignatureTypeArgs determines what a call site binds a Go generic
// callee's own type parameters to, using explicit type arguments when the call
// supplied them and otherwise unifying the DECLARED parameter types against the
// actual argument types — the same inference inferFuncTypeParamsFromArgs
// performs for GALA callees, driven off GoFuncSignature instead of
// FunctionMetadata.
//
// Inference is best-effort by design: a type parameter that neither an explicit
// type argument nor an argument determines is simply absent from the returned
// map, so substituting with it leaves that parameter alone and the result is
// never worse than the un-instantiated declared type. Returns nil when the
// callee is not generic or nothing could be determined.
func (t *galaASTTransformer) inferGoSignatureTypeArgs(
	sig *transpiler.GoFuncSignature,
	args []ast.Expr,
	typeArgs []transpiler.Type,
	hasEllipsis bool,
) map[string]transpiler.Type {
	if len(sig.TypeParams) == 0 {
		return nil
	}

	inferred := make(map[string]transpiler.Type, len(sig.TypeParams))
	// Explicit type arguments bind their positions directly; a partial prefix
	// (`f[int](x)`) leaves the rest to the argument unification below.
	for i, ta := range typeArgs {
		if i < len(sig.TypeParams) && ta != nil && !ta.IsNil() {
			inferred[sig.TypeParams[i]] = ta
		}
	}
	// A fully explicit instantiation (`go_interop.MapEmpty[string, int]()`)
	// determines every type param on its own, arguments or not.
	if len(inferred) == len(sig.TypeParams) {
		return inferred
	}

	// A sole argument that is a Go call with one result per parameter is
	// spread over them by Go (`f(g())`): each result binds its parameter.
	if spreadsSoleArg(len(args), len(sig.Params), sig.IsVariadic) {
		if results := t.goCallResults(args[0]); len(results) == len(sig.Params) {
			for i, r := range results {
				if !transpiler.IsUnusable(r) {
					t.unifyGoParam(goSigParamType(sig, i), r, sig.TypeParams, inferred)
				}
			}
			t.inferFromGoCoreTypes(sig, inferred)
			if len(inferred) == 0 {
				return nil
			}
			return inferred
		}
	}

	// As in Go, an untyped constant argument binds a type parameter only
	// after the typed arguments and the core types have had their say:
	// `Fold(floats, 0, f)` with `init E` takes E from floats, not from 0.
	order, firstConst := constantsLast(args, t.isUntypedConstArg)
	var typed map[string]transpiler.Type
	for n, i := range order {
		if n == firstConst {
			t.inferFromGoCoreTypes(sig, inferred)
			typed = maps.Clone(inferred)
		}
		arg := args[i]
		paramType := goSigParamType(sig, i)
		if paramType.IsNil() || arg == nil { // nil: a parameter not yet given (genericGoLambdaSlot)
			continue
		}
		argType := t.getExprTypeNameManual(arg)
		if transpiler.IsUnusable(argType) {
			continue
		}
		// A spread call (`SliceOf(xs...)`) passes []T where the variadic
		// parameter type is the element T, so peel one level to match.
		if _, paramIsArray := paramType.(transpiler.ArrayType); hasEllipsis && !paramIsArray && i == len(args)-1 {
			if arrType, ok := argType.(transpiler.ArrayType); ok {
				argType = arrType.Elem
			}
		}
		t.unifyGoParam(paramType, argType, sig.TypeParams, inferred)
		if n >= firstConst {
			t.widenConstBinding(arg, paramType, sig.TypeParams, typed, inferred)
		}
	}
	t.inferFromGoCoreTypes(sig, inferred)

	if len(inferred) == 0 {
		return nil
	}
	return inferred
}

// unifyGoParam unifies a callee's parameter type param with the type arg
// of the value filling it. A Go generic defined type (`iter.Seq[E]`,
// `Pred[T]`) filled by a value of an unnamed type (a GALA function, a slice,
// directly, through a GALA alias or behind an Immutable or Sendable marker)
// unifies through its underlying type.
func (t *galaASTTransformer) unifyGoParam(param, arg transpiler.Type, typeParams []string, inferred map[string]transpiler.Type) {
	if instance, paramIsInstance := t.followAliasChain(unwrapValueMarkers(param)).(transpiler.GenericType); paramIsInstance {
		switch unaliased := t.followAliasChain(unwrapValueMarkers(arg)); unaliased.(type) {
		case transpiler.FuncType, transpiler.ArrayType, transpiler.MapType, transpiler.ChanType, transpiler.PointerType:
			if u := t.goDefinedUnderlying(instance, nil); u != nil {
				param, arg = u, unaliased
			}
		}
	} else if instance, argIsInstance := t.followAliasChain(unwrapValueMarkers(arg)).(transpiler.GenericType); argIsInstance {
		// And the mirror: a value of a Go generic defined type
		// (`Pred[int]`, `iter.Seq[int]`) filling a parameter of an unnamed
		// type (`func(T) bool`) unifies through the value's underlying type.
		switch unaliased := t.followAliasChain(unwrapValueMarkers(param)); unaliased.(type) {
		case transpiler.FuncType, transpiler.ArrayType, transpiler.MapType, transpiler.ChanType, transpiler.PointerType:
			if u := t.goDefinedUnderlying(instance, nil); u != nil {
				param, arg = unaliased, u
			}
		}
	}
	t.unifyForInference(param, arg, typeParams, inferred)
}

// inferFromGoCoreTypes adds to inferred the type parameters of sig that the
// core types of its bound ones determine, until no more are found, as Go's
// constraint type inference does: for `func IndexFunc[S ~[]E, E any](s S,
// f func(E) bool)` with S bound to []int (or a Go type defined over it),
// unifying []E with []int binds E to int.
func (t *galaASTTransformer) inferFromGoCoreTypes(sig *transpiler.GoFuncSignature, inferred map[string]transpiler.Type) {
	if len(sig.CoreTypes) == 0 || len(inferred) == len(sig.TypeParams) {
		return
	}
	done := make(map[string]bool, len(sig.CoreTypes))
	for grew := true; grew; {
		grew = false
		for _, tp := range sig.TypeParams {
			core, arg := sig.CoreTypes[tp], inferred[tp]
			if core == nil || arg == nil || done[tp] {
				continue
			}
			done[tp] = true
			grew = t.unifyCoreType(core, arg, sig.TypeParams, inferred) || grew
		}
	}
}

// unifyCoreType unifies core, the core type of the constraint of a type
// parameter bound to arg, with arg's underlying type, binding in bound the
// typeParams it names. It reports whether that bound any.
func (t *galaASTTransformer) unifyCoreType(core, arg transpiler.Type, typeParams []string, bound map[string]transpiler.Type) bool {
	if core == nil {
		return false
	}
	under, _ := t.goUnderlying(unwrapValueMarkers(arg))
	before := len(bound)
	t.unifyForInference(core, under, typeParams, bound)
	return len(bound) > before
}

// goFuncValueType is the type of name as a value when it is a Go function the
// file reaches unqualified (its package's hand-written Go, or a dot import),
// instantiated with typeArgs when it is generic. NilType otherwise, and for a
// generic one without its type arguments, which is no value Go can hold.
func (t *galaASTTransformer) goFuncValueType(name string, typeArgs []transpiler.Type) transpiler.Type {
	sig := t.lookupGoIdentSignature(name)
	if sig == nil || len(typeArgs) != len(sig.TypeParams) {
		return transpiler.NilType{}
	}
	params := make([]transpiler.Type, len(sig.Params))
	for i, p := range sig.Params {
		params[i] = p.Type
	}
	results := sig.Returns
	if subst := t.inferGoSignatureTypeArgs(sig, nil, typeArgs, false); len(subst) > 0 {
		params, results = t.substituteGoTypeParamsIn(params, subst), t.substituteGoTypeParamsIn(results, subst)
	}
	return transpiler.FuncType{Params: params, Results: results, Variadic: sig.IsVariadic && len(params) > 0}
}

// instantiateGoSignatureReturn substitutes a Go generic signature's type
// parameters into its first return type. See inferGoSignatureTypeArgs for how
// the substitution is derived and why it is best-effort; whatever is left
// un-substituted stays a type parameter of the signature.
func (t *galaASTTransformer) instantiateGoSignatureReturn(
	sig *transpiler.GoFuncSignature,
	args []ast.Expr,
	typeArgs []transpiler.Type,
	hasEllipsis bool,
) transpiler.Type {
	return t.instantiateGoSignatureReturns(sig, args, typeArgs, hasEllipsis)[0]
}

// openTypeParams is the type parameters of typeParams that subst does not
// bind: those a call left open.
func openTypeParams(typeParams []string, subst map[string]transpiler.Type) []string {
	var open []string
	for _, tp := range typeParams {
		if _, bound := subst[tp]; !bound {
			open = append(open, tp)
		}
	}
	return open
}

// bareOpenInstances is types with each instance of a generic Go type whose
// type arguments still name one of open, a type parameter of the callee
// left unbound (iter.Seq2[K, V]), written as its bare type name
// (iter.Seq2), as Go signatures typed every instance before they kept their
// type arguments: a type argument naming the callee's own type parameter
// must not reach a binding or the generated Go. An instance of a GALA type
// (the Go results of a GALA function) keeps its type arguments.
func (t *galaASTTransformer) bareOpenInstances(types []transpiler.Type, open []string) []transpiler.Type {
	if !funcTypeParamsMentionTypeParams(types, open) {
		return types
	}
	out := make([]transpiler.Type, len(types))
	for i, typ := range types {
		out[i] = t.bareOpenInstance(typ, open)
	}
	return out
}

// bareOpenInstance is bareOpenInstances for one type.
func (t *galaASTTransformer) bareOpenInstance(typ transpiler.Type, open []string) transpiler.Type {
	if typ == nil || !typeMentionsTypeParam(typ, open) {
		return typ
	}
	switch v := typ.(type) {
	case transpiler.GenericType:
		if t.getTypeMeta(v.Base.BaseName()) == nil {
			return v.Base
		}
		v.Params = t.bareOpenInstances(v.Params, open)
		return v
	case transpiler.ArrayType:
		v.Elem = t.bareOpenInstance(v.Elem, open)
		return v
	case transpiler.MapType:
		v.Key, v.Elem = t.bareOpenInstance(v.Key, open), t.bareOpenInstance(v.Elem, open)
		return v
	case transpiler.PointerType:
		v.Elem = t.bareOpenInstance(v.Elem, open)
		return v
	case transpiler.ChanType:
		v.Elem = t.bareOpenInstance(v.Elem, open)
		return v
	case transpiler.FuncType:
		v.Params, v.Results = t.bareOpenInstances(v.Params, open), t.bareOpenInstances(v.Results, open)
		return v
	case transpiler.StructType:
		fields := make([]transpiler.StructField, len(v.Fields))
		for i, f := range v.Fields {
			f.Type = t.bareOpenInstance(f.Type, open)
			fields[i] = f
		}
		v.Fields = fields
		return v
	case transpiler.InterfaceType:
		methods := make([]transpiler.InterfaceMethod, len(v.Methods))
		for i, m := range v.Methods {
			if ft, ok := t.bareOpenInstance(m.Type, open).(transpiler.FuncType); ok {
				m.Type = ft
			}
			methods[i] = m
		}
		v.Methods = methods
		return v
	}
	return typ
}

// instantiateGoSignatureReturns is the multi-value counterpart of
// instantiateGoSignatureReturn: it instantiates EVERY return slot, for the
// paths that consume more than the first one — a destructuring binding
// (`val v, ok = go_interop.MapGet(m, k)`) and the (T, error) auto-destructure
// wrapper. Those paths write each bound name's type down, so leaving the
// callee's declared type parameters in place there materializes identifiers
// like `V` that exist only inside the callee's signature.
func (t *galaASTTransformer) instantiateGoSignatureReturns(
	sig *transpiler.GoFuncSignature,
	args []ast.Expr,
	typeArgs []transpiler.Type,
	hasEllipsis bool,
) []transpiler.Type {
	subst := t.inferGoSignatureTypeArgs(sig, args, typeArgs, hasEllipsis)
	results := sig.Returns
	if len(subst) > 0 {
		results = t.substituteGoTypeParamsIn(results, subst)
	}
	return t.bareOpenInstances(results, openTypeParams(sig.TypeParams, subst))
}

// substituteGoTypeParamsIn is substituteGoTypeParams over each of types, into
// a new slice; a nil entry stays nil.
func (t *galaASTTransformer) substituteGoTypeParamsIn(types []transpiler.Type, subst map[string]transpiler.Type) []transpiler.Type {
	out := make([]transpiler.Type, len(types))
	for i, typ := range types {
		if typ != nil {
			out[i] = t.substituteGoTypeParams(typ, subst)
		}
	}
	return out
}

// goTypeDataThroughAliases returns the Go type info record of typ (as
// goTypeLookupName keys it, or, for a bare name, as the hand-written Go of a
// dot-imported GALA package declares it), following Go type aliases to the
// type they name: the record of `type ExecutionContext =
// go_interop.ExecutionContext` is the alias's own, of kind "alias", while
// what the type is — an interface, a struct — is its target's. nil when Go
// type info does not describe typ.
//
// A record still of kind "alias" is one whose target Go type info does not
// describe, or an instance of a generic type other than an interface (its
// record's types name the type's own parameters, which only the target
// binds); target is then that target as the alias names it (`error`, a type
// of a package this file has no Go type information for, `Box[int]`), nil
// when unknown.
func (t *galaASTTransformer) goTypeDataThroughAliases(typ transpiler.Type) (td *transpiler.GoTypeData, target transpiler.Type) {
	if t.goTypeInfo == nil {
		return nil, nil
	}
	// An instance of a generic Go type (`lib.Iter[int]`) is what the type is:
	// its record is filed under the type's name. A GALA type's instance is
	// not looked up: a Go type may share its `pkg.Name` key.
	if gen, isGeneric := typ.(transpiler.GenericType); isGeneric {
		if nt, named := gen.Base.(transpiler.NamedType); named && (t.isGoTyped(nt) || t.getTypeMeta(nt.BaseName()) == nil) {
			typ = gen.Base
		}
	}
	key, td := t.goTypeDataFor(typ)
	// The hop bound stops an alias chain that refers back to itself.
	for hop := 0; hop < 16 && td != nil && td.Kind == "alias"; hop++ {
		target = t.goTypeInfo.ResolveTypeAlias(key)
		if target == nil {
			break
		}
		// A target that is an instance of a generic Go interface
		// (`IntIterAlias = Iter[int]`) is filed under the interface's name:
		// what it is, an interface with those methods, does not depend on
		// its type arguments. An instance of another generic type stops
		// here, its record's field and underlying types naming the type's
		// own parameters, which only the target binds.
		next := t.goTypeLookupName(target)
		if gen, isGeneric := target.(transpiler.GenericType); isGeneric {
			base := t.goTypeLookupName(gen.Base)
			if btd := t.goTypeInfo.GetTypeData(base); btd != nil && btd.Kind == "interface" {
				next = base
			}
		}
		nextTD := t.goTypeInfo.GetTypeData(next)
		if nextTD == nil {
			break
		}
		key, td, target = next, nextTD, nil
	}
	return td, target
}

// goTypeDataFor is the Go type information of typ, as it is, and the key it
// is filed under: typ's lookup name, or for a bare name a dot-imported Go
// type's. data is nil when there is none.
func (t *galaASTTransformer) goTypeDataFor(typ transpiler.Type) (key string, data *transpiler.GoTypeData) {
	if t.goTypeInfo == nil {
		return "", nil
	}
	key = t.goTypeLookupName(typ)
	data = t.goTypeInfo.GetTypeData(key)
	if name, bare := bareTypeName(typ); data == nil && bare {
		if key = t.dotImportedGoTypeKey(name); key != "" {
			data = t.goTypeInfo.GetTypeData(key)
		}
	}
	return key, data
}

// bareTypeName returns the name of typ written without a package qualifier.
func bareTypeName(typ transpiler.Type) (string, bool) {
	switch v := typ.(type) {
	case transpiler.BasicType:
		return v.Name, true
	case transpiler.NamedType:
		return v.Name, v.Package == "" && v.ImportPath == ""
	}
	return "", false
}

// goTypeLookupName returns the name Go type info records typ under, one
// pointer level stripped: the key by the import path the type carries when one
// is recorded (see GoTypeInfo.AddImportPathKeys), else, for a type written
// against an aliased Go import (`gostrings "strings"`), the package's real name
// — `gostrings.Builder` is recorded as `strings.Builder`. Every other type
// keeps its printed form.
func (t *galaASTTransformer) goTypeLookupName(typ transpiler.Type) string {
	if ptr, ok := typ.(transpiler.PointerType); ok {
		typ = ptr.Elem
	}
	nt, ok := typ.(transpiler.NamedType)
	if !ok {
		if basic, isBasic := typ.(transpiler.BasicType); isBasic {
			return t.ownGoTypeKey(basic.Name)
		}
		return typ.String()
	}
	if nt.Package == "" {
		return t.ownGoTypeKey(nt.Name)
	}
	// A Go package an imported GALA package's API reaches, which this file
	// does not import, is looked up by its key only: the bare `time.Time` of
	// a one-element path may be another package's this file binds `time` to.
	if nt.ImportPath != "" && !t.importsGoPath(nt.ImportPath) {
		if key, ok := t.reachedGoKey(nt); ok {
			return key
		}
	}
	if key := nt.ImportPath + "." + nt.Name; nt.ImportPath != "" && t.goTypeInfo.HasQualified(key) {
		return key
	}
	if t.isGoTyped(nt) {
		if name, ok := t.goImportRealName(nt.ImportPath); ok {
			return name + "." + nt.Name
		}
	}
	return nt.Package + "." + nt.Name
}

// importsGoPath reports whether this file imports the package at importPath.
func (t *galaASTTransformer) importsGoPath(importPath string) bool {
	if t.importManager == nil {
		return false
	}
	_, ok := t.importManager.GetByPath(importPath)
	return ok
}

// reachedGoKey is the key of nt, a type of a Go package an imported GALA
// package's API reaches although this file does not import it
// (GoTypeInfo.Reaches), and true when the package's type info answers it.
// Such a package is looked up by that key only, never by a name the file may
// bind to another package.
func (t *galaASTTransformer) reachedGoKey(nt transpiler.NamedType) (string, bool) {
	if nt.ImportPath == "" || !t.goTypeInfo.Reaches(nt.ImportPath) {
		return "", false
	}
	key := transpiler.ReachedKey(nt.ImportPath, nt.Name)
	return key, t.goTypeInfo.GetTypeData(key) != nil || t.goTypeInfo.ResolveTypeAlias(key) != nil
}

// ownGoTypeKey returns the Go type info key of a type the package being
// compiled declares, given the bare name it is written with: a `package main`
// type is not qualified by its package, while Go type info files every type
// under one. A name the package's Go type info does not file is returned as
// it is, as is a type parameter in scope that shadows such a name.
func (t *galaASTTransformer) ownGoTypeKey(name string) string {
	if t.packageName != "" && !strings.Contains(name, ".") {
		if key := t.ownGoKey(name); t.goTypeInfo.GetTypeData(key) != nil && !t.isActiveTypeParam(name) {
			return key
		}
	}
	return name
}

// ownGoKey returns the Go type info key of name declared by this package's
// hand-written Go: the key by the package's import path when one is recorded,
// which an imported package of the same name cannot shadow, else
// `packageName.name`.
func (t *galaASTTransformer) ownGoKey(name string) string {
	if t.richAST != nil && t.richAST.OwnImportPath != "" {
		if key := t.richAST.OwnImportPath + "." + name; t.goTypeInfo.HasQualified(key) {
			return key
		}
	}
	return t.packageName + "." + name
}

// goQualifiedName returns the name Go type info records the package-level
// `qualifier.name` under. Through an import it is the key by the import's
// path when one is recorded (`st.Load` with `st "mymod/store"` is
// `mymod/store.Load`, whatever the alias and whatever other package shares the
// name); otherwise a Go import's real name (`gourl.ParseQuery` with
// `gourl "net/url"` is `url.ParseQuery`). Any other qualifier, including a
// local binding that shadows an import, is kept as written.
func (t *galaASTTransformer) goQualifiedName(qualifier, name string) string {
	if t.importManager != nil && t.bindingScope(qualifier) == nil {
		if entry, isGala, ok := t.importForQualifier(qualifier); ok && !entry.IsDot {
			if key := entry.Path + "." + name; t.goTypeInfo.HasQualified(key) {
				return key
			}
			if !isGala {
				if real, ok := t.goImportRealName(entry.Path); ok {
					return real + "." + name
				}
			}
		}
	}
	return qualifier + "." + name
}

// goImportRealName returns the real package name of the Go package this file
// imports from importPath. Go type info is keyed by that name alone, so it is
// reported only when no other Go import of this file shares it: with
// `crand "crypto/rand"` beside `"math/rand"`, `rand.Int` could be either
// package's, and the lookup must miss rather than guess.
func (t *galaASTTransformer) goImportRealName(importPath string) (string, bool) {
	if t.importManager == nil {
		return "", false
	}
	entry, ok := t.importManager.GetByPath(importPath)
	if !ok || entry.PkgName == "" {
		return "", false
	}
	for _, other := range t.importManager.All() {
		if other.Path != importPath && other.PkgName == entry.PkgName && !t.galaPkgPaths[other.Path] {
			return "", false
		}
	}
	return entry.PkgName, true
}

// goMethodSignature returns the Go type info signature of method on a value of
// type recv (one pointer level stripped), or nil: a method of a Go type
// (`scanner.Text()`), through a Go type alias too, or one a hand-written .go
// file of the package declares on a GALA type (see siblingMethodSignature).
//
// A generic receiver (`Box[int]`) is looked up under its base type, and its
// type arguments are substituted for the type parameters the method's
// receiver declares: `func (b Box[T]) Get() T` called on a Box[int] returns
// int. Go methods declare no type parameters of their own, so the signature's
// type parameters are exactly the receiver's; when their count does not match
// the type arguments, the signature cannot be instantiated and nil is returned
// rather than a signature naming type parameters that mean nothing here.
func (t *galaASTTransformer) goMethodSignature(recv transpiler.Type, method string) *transpiler.GoFuncSignature {
	if sig := universeMethodSignature(recv, method); sig != nil {
		return sig
	}
	if it, ok := recv.(transpiler.InterfaceType); ok {
		return interfaceMethodSignature(it, method)
	}
	if t.goTypeInfo == nil || transpiler.IsUnusable(recv) {
		return nil
	}
	if ptr, ok := recv.(transpiler.PointerType); ok {
		recv = ptr.Elem
	}
	gen, isGeneric := recv.(transpiler.GenericType)
	// A method the GALA type's Go sibling declares; a Go type of the same key
	// is another type, so it is not consulted then.
	sig, declaredBySibling := t.siblingMethodSignature(recv, method)
	if !isGeneric {
		if declaredBySibling {
			if sig != nil && len(sig.TypeParams) > 0 {
				return nil // a generic type's method, without type arguments
			}
			return sig
		}
		key := t.goTypeLookupName(recv)
		if sig := t.goTypeInfo.GetMethodSignature(key, method); sig != nil {
			// A generic type's method reached without type arguments: its
			// results name the receiver's type parameters, none bound.
			if len(sig.TypeParams) > 0 {
				open := *sig
				open.Returns = t.bareOpenInstances(sig.Returns, sig.TypeParams)
				open.Params = make([]transpiler.GoParam, len(sig.Params))
				for i, p := range sig.Params {
					p.Type = t.bareOpenInstance(p.Type, sig.TypeParams)
					open.Params[i] = p
				}
				return &open
			}
			return sig
		}
		// An alias may name an instantiation (`= atomic.Pointer[int]`).
		if aliased := t.goTypeInfo.ResolveTypeAlias(key); aliased != nil {
			return t.goMethodSignature(aliased, method)
		}
		return nil
	}
	if !declaredBySibling {
		sig = t.goTypeInfo.GetMethodSignature(t.goTypeLookupName(gen.Base), method)
	}
	if sig != nil && len(sig.TypeParams) == 0 {
		// A method that names none of the type's parameters (one promoted
		// from an embedded non-generic field): nothing to substitute.
		return sig
	}
	if sig == nil || len(sig.TypeParams) != len(gen.Params) {
		return nil
	}
	subst := make(map[string]transpiler.Type, len(gen.Params))
	for i, name := range sig.TypeParams {
		subst[name] = gen.Params[i]
	}
	inst := &transpiler.GoFuncSignature{
		Params:     make([]transpiler.GoParam, len(sig.Params)),
		Returns:    t.substituteGoTypeParamsIn(sig.Returns, subst),
		IsVariadic: sig.IsVariadic,
		Inexact:    sig.Inexact,
	}
	for i, p := range sig.Params {
		inst.Params[i] = transpiler.GoParam{Name: p.Name, Type: p.Type}
		if p.Type != nil {
			inst.Params[i].Type = t.substituteGoTypeParams(p.Type, subst)
		}
	}
	return inst
}

// interfaceMethodSignature returns the signature of method on a value of the
// inline interface type it, or nil: the type lists its own methods, so no
// package's type info records them.
func interfaceMethodSignature(it transpiler.InterfaceType, method string) *transpiler.GoFuncSignature {
	ft, ok := it.Method(method)
	if !ok {
		return nil
	}
	return goResultsSignature(ft.Params, nil, ft.Variadic, ft.Results, nil)
}

// universeMethodSignature returns the signature of method on a predeclared
// Go type that has methods — `error`'s Error() — or nil. Such a type belongs
// to no package, so no package's type info records it; its method set is read
// from Go's universe scope instead. Only basic parameter and result types are
// converted, which is all a predeclared type's methods use.
func universeMethodSignature(recv transpiler.Type, method string) *transpiler.GoFuncSignature {
	b, ok := recv.(transpiler.BasicType)
	if !ok {
		return nil
	}
	tn, ok := types.Universe.Lookup(b.Name).(*types.TypeName)
	if !ok {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(tn.Type(), false, nil, method)
	fn, ok := obj.(*types.Func)
	if !ok {
		return nil
	}
	gosig := fn.Type().(*types.Signature)
	sig := &transpiler.GoFuncSignature{IsVariadic: gosig.Variadic()}
	for i := 0; i < gosig.Params().Len(); i++ {
		p := gosig.Params().At(i)
		pt, ok := p.Type().(*types.Basic)
		if !ok {
			return nil
		}
		sig.Params = append(sig.Params, transpiler.GoParam{Name: p.Name(), Type: transpiler.BasicType{Name: pt.Name()}})
	}
	for i := 0; i < gosig.Results().Len(); i++ {
		rt, ok := gosig.Results().At(i).Type().(*types.Basic)
		if !ok {
			return nil
		}
		sig.Returns = append(sig.Returns, transpiler.BasicType{Name: rt.Name()})
	}
	return sig
}

// getGoFieldType returns the type of the field fieldName of a value of the Go
// type typ (one pointer level stripped): `req.Header`, `resp.StatusCode`. A
// Go type alias has its target's fields, through every alias of a chain (see
// goTypeDataThroughAliases).
func (t *galaASTTransformer) getGoFieldType(typ transpiler.Type, fieldName string) transpiler.Type {
	// An instance of a generic struct (one pointer level stripped, as the
	// lookup strips it) is looked up by its base name, and its field
	// instantiated with its type arguments.
	recv := typ
	if ptr, isPtr := recv.(transpiler.PointerType); isPtr {
		recv = ptr.Elem
	}
	gen, isGeneric := recv.(transpiler.GenericType)
	if isGeneric {
		typ = gen.Base
		// A generic alias's type arguments are not its target's: they are
		// not matched up here.
		if _, direct := t.goTypeDataFor(typ); direct != nil && direct.Kind == "alias" {
			return transpiler.NilType{}
		}
	}
	if td, _ := t.goTypeDataThroughAliases(typ); td != nil {
		// A field of its own, or of an embedded struct read through it.
		if fType := td.Field(fieldName); fType != nil {
			if isGeneric && len(td.TypeParams) > 0 {
				if inst := t.instantiateGoType(fType, td.TypeParams, gen.Params); inst != nil {
					return inst
				}
			}
			// Reached through the bare name: the struct's type parameters
			// are open in the field's type.
			return t.bareOpenInstance(fType, td.TypeParams)
		}
	}
	return transpiler.NilType{}
}
