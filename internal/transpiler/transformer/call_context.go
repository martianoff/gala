package transformer

import (
	"slices"
	"strings"

	"martianoff/gala/internal/transpiler"
)

// callContext bundles everything needed to resolve expected types for arguments
// in a function or method call. It is used by resolveExpectedArgType and
// resolveNamedArgExpectedType to provide a unified expected-type resolution
// across generic method calls, regular method calls, and function calls.
type callContext struct {
	methodMeta      *transpiler.MethodMetadata   // non-nil for method calls
	funcMeta        *transpiler.FunctionMetadata // non-nil for function calls
	applyMethodMeta *transpiler.MethodMetadata   // non-nil for companion-Apply calls (Type[T](args))
	applyTypeSubst  typeSubstMap                 // type-param substitutions derived from Type[T]'s indices
	applyTypeParams []string                     // the companion type's own type-param names (for masking unresolved Apply param types)
	typeSubst       typeSubstMap                 // generic type param substitutions (type param name -> concrete type string)
	recvTypeParams  []string                     // the generic receiver type's own type-param names, for masking any left unbound

	goParamTypes            []transpiler.Type    // Go type info fallback param types (for Go-defined functions)
	valueCallee             *transpiler.FuncType // the callee's type when it is a value of function type, whose parameters are known types
	structFields            []transpiler.Type    // struct construction fallback field types
	unboundStructTypeParams []string             // type params of the struct (or sealed parent) being constructed that the call has not bound; a field type naming one is not passed down
	structLiteral           bool                 // the positional arguments build a struct literal, so each fills a field
	unresolvedTP            bool                 // if true, only pass void FuncTypes through (unresolved type params)
}

// buildMethodCallContext creates a callContext for a method call with resolved type params.
func (t *galaASTTransformer) buildMethodCallContext(
	methodMeta *transpiler.MethodMetadata,
	typeSubst typeSubstMap,
	unresolvedTP bool,
) callContext {
	return callContext{
		methodMeta:   methodMeta,
		typeSubst:    typeSubst,
		unresolvedTP: unresolvedTP,
	}
}

// buildFuncCallContext creates a callContext for a regular function call,
// including Go type info and struct field fallbacks.
func (t *galaASTTransformer) buildFuncCallContext(
	funcMeta *transpiler.FunctionMetadata,
	inferredTypeSubst typeSubstMap,
	goParamTypes []transpiler.Type,
	structFields []transpiler.Type,
) callContext {
	return callContext{
		funcMeta:     funcMeta,
		typeSubst:    inferredTypeSubst,
		goParamTypes: goParamTypes,
		structFields: structFields,
	}
}

// buildApplyCallContext creates a callContext for a companion-Apply call
// (e.g., `Try[string](() => ...)`), carrying the Apply method's metadata
// and the type-parameter substitutions derived from the call site.
func (t *galaASTTransformer) buildApplyCallContext(
	applyMeta *transpiler.MethodMetadata,
	applyTypeSubst typeSubstMap,
) callContext {
	return callContext{
		applyMethodMeta: applyMeta,
		applyTypeSubst:  applyTypeSubst,
	}
}

// paramIndex is the index in params of the parameter the argIdx-th positional
// argument fills, or -1 when it fills none. A variadic last parameter is
// recorded as its element type, which every argument from its position on
// fills.
func paramIndex(argIdx int, params []transpiler.Type, variadic bool) int {
	switch {
	case argIdx < 0:
		return -1
	case argIdx < len(params):
		return argIdx
	case variadic && len(params) > 0:
		return len(params) - 1
	}
	return -1
}

// methodParamIndex is paramIndex for an argument of m, -1 when m is nil.
func methodParamIndex(m *transpiler.MethodMetadata, argIdx int) int {
	if m == nil {
		return -1
	}
	return paramIndex(argIdx, m.ParamTypes, m.Variadic)
}

// funcParamIndex is paramIndex for an argument of f, -1 when f is nil.
func funcParamIndex(f *transpiler.FunctionMetadata, argIdx int) int {
	if f == nil {
		return -1
	}
	return paramIndex(argIdx, f.ParamTypes, f.Variadic)
}

// expectedArgType is resolveExpectedArgType for an argument that may be a
// spread `xs...`, which fills the variadic parameter with a whole slice
// (spreadArgType). A spread at any other parameter of a GALA callee has no
// expected type: checkSpreads reports it.
func (t *galaASTTransformer) expectedArgType(ctx callContext, argIdx int, spread bool) transpiler.Type {
	if spread && !ctx.variadicAt(argIdx) {
		return transpiler.NilType{}
	}
	expected := t.resolveExpectedArgType(ctx, argIdx)
	if spread {
		return spreadArgType(expected)
	}
	return expected
}

// variadicAt reports whether argument argIdx fills the variadic last
// parameter of the GALA callee ctx describes, as boundaryParamAt picks it;
// true for a callee with no GALA metadata, whose slot is typed from its Go
// signature (goVariadicElem).
func (ctx callContext) variadicAt(argIdx int) bool {
	switch {
	case ctx.methodMeta != nil:
		return isVariadicParam(len(ctx.methodMeta.ParamTypes), ctx.methodMeta.Variadic, argIdx)
	case ctx.applyMethodMeta != nil:
		return isVariadicParam(len(ctx.applyMethodMeta.ParamTypes), ctx.applyMethodMeta.Variadic, argIdx)
	case ctx.funcMeta != nil:
		return isVariadicParam(len(ctx.funcMeta.ParamTypes), ctx.funcMeta.Variadic, argIdx)
	}
	return true
}

// isVariadicParam reports whether parameter or argument i of a callee with n
// parameters fills its variadic last one.
func isVariadicParam(n int, variadic bool, i int) bool {
	return variadic && n > 0 && i >= n-1
}

// resolveExpectedArgType resolves the expected type for a positional argument
// at the given index. The resolution logic depends on the call kind:
//
//   - For method calls with unresolved type params: only void FuncTypes pass through
//   - For method calls with resolved type params: substitute type params in param types
//   - For companion-Apply calls (Type[T](args)): substitute into Apply's param types
//   - For function calls: check GALA func metadata first (with type substitution for
//     generics), then Go type info, then struct field types
//
// Returns NilType if no expected type can be determined.
// boundaryParamAt returns the declared parameter type at argIdx together with
// the type-parameter names and substitutions in effect, drawn from whichever
// metadata source resolveExpectedArgType would consult (in the same priority
// order). It is the single point that detects the `Sendable` boundary marker on
// a raw declared parameter type — used both to resolve a transparent expected
// type and to gate the capture-safety check (checkSendableArg).
func (t *galaASTTransformer) boundaryParamAt(ctx callContext, argIdx int) (raw transpiler.Type, typeParams []string, subst typeSubstMap, ok bool) {
	switch {
	case ctx.methodMeta != nil:
		if i := methodParamIndex(ctx.methodMeta, argIdx); i >= 0 {
			return ctx.methodMeta.ParamTypes[i], ctx.methodMeta.TypeParams, ctx.typeSubst, true
		}
	case ctx.applyMethodMeta != nil:
		if i := methodParamIndex(ctx.applyMethodMeta, argIdx); i >= 0 {
			return ctx.applyMethodMeta.ParamTypes[i], ctx.applyTypeParams, ctx.applyTypeSubst, true
		}
	case ctx.funcMeta != nil:
		if i := funcParamIndex(ctx.funcMeta, argIdx); i >= 0 {
			return ctx.funcMeta.ParamTypes[i], ctx.funcMeta.TypeParams, ctx.typeSubst, true
		}
	}
	if ctx.goParamTypes != nil && argIdx < len(ctx.goParamTypes) {
		return ctx.goParamTypes[argIdx], nil, nil, true
	}
	return transpiler.NilType{}, nil, nil, false
}

// sendableInnerExpected resolves the expected type for the inner function type
// of a `Sendable[F]` parameter, applying the same type-param substitution and
// unresolved-result masking the ordinary FuncType path uses. It returns the
// PLAIN inner expected type (not re-wrapped): the marker is transparent, so the
// value flowing to lambda / thunk inference is exactly what a bare `F` parameter
// would produce. The capture-safety check is run separately by checkSendableArg.
func (t *galaASTTransformer) sendableInnerExpected(inner transpiler.Type, typeParams []string, subst typeSubstMap) transpiler.Type {
	ft, ok := inner.(transpiler.FuncType)
	if !ok {
		if len(subst) > 0 {
			return t.substituteTranspilerTypeParams(inner, subst)
		}
		return inner
	}
	return t.funcSlotType(ft, typeParams, subst)
}

// funcSlotType is the expected type of an argument filling a parameter of
// function type ft, declared by a callee with type parameters typeParams that
// the call binds as subst:
//   - with type arguments, ft with them substituted;
//   - a void ft, or a callee with no type parameters, ft itself;
//   - when only ft's results name type parameters, ft with those results
//     masked (NilType), so a lambda infers them from its body rather than
//     emitting a literal `T`;
//   - when its parameters name them, no type (NilType): the lambda filling it
//     binds them by its own annotations (see slot.funcResult).
func (t *galaASTTransformer) funcSlotType(ft transpiler.FuncType, typeParams []string, subst typeSubstMap) transpiler.Type {
	switch {
	case len(subst) > 0:
		return t.substituteTranspilerTypeParams(ft, subst)
	case len(ft.Results) == 0 || len(typeParams) == 0:
		return ft
	case !funcTypeParamsMentionTypeParams(ft.Params, typeParams):
		return transpiler.FuncType{Params: ft.Params, Results: maskTypeParamResults(ft.Results, typeParams), Inout: ft.Inout, Variadic: ft.Variadic}
	default:
		return transpiler.NilType{}
	}
}

func (t *galaASTTransformer) resolveExpectedArgType(ctx callContext, argIdx int) transpiler.Type {
	// Concurrency boundary: a `Sendable[F]` parameter resolves transparently to
	// the expected type of its inner F, so lambda / thunk inference and codegen
	// are identical to a bare `F` parameter. The capture-safety check runs
	// separately (checkSendableArg) in the argument loops.
	if raw, typeParams, subst, ok := t.boundaryParamAt(ctx, argIdx); ok {
		if inner, isSendable := transpiler.UnwrapSendable(raw); isSendable {
			return t.sendableInnerExpected(inner, typeParams, subst)
		}
	}

	// Method call path
	if ctx.methodMeta != nil {
		i := methodParamIndex(ctx.methodMeta, argIdx)
		if i < 0 {
			return transpiler.NilType{}
		}
		if ctx.unresolvedTP {
			// Only pass void function types (avoids unresolved type params in return types)
			if ft, ok := ctx.methodMeta.ParamTypes[i].(transpiler.FuncType); ok && len(ft.Results) == 0 {
				return ft
			}
			return transpiler.NilType{}
		}
		// Resolved type params: substitute and return.
		return t.maskUnboundMethodTypeParams(t.substituteTranspilerTypeParams(ctx.methodMeta.ParamTypes[i], ctx.typeSubst), ctx)
	}

	// Companion-Apply path: Type[T](args) where Type has Apply.
	if ai := methodParamIndex(ctx.applyMethodMeta, argIdx); ai >= 0 {
		paramType := ctx.applyMethodMeta.ParamTypes[ai]
		// With concrete substitutions for the type params, substitute and return.
		if len(ctx.applyTypeSubst) > 0 {
			return t.substituteTranspilerTypeParams(paramType, ctx.applyTypeSubst)
		}
		// Without them (e.g. `Future(doSomething())` with no explicit type
		// arg), a bare `func() T` cannot be propagated verbatim: a lambda
		// argument would emit a literal `T` return type instead of inferring
		// from its body. Instead propagate a *masked* function type whose
		// type-param-bearing results become NilType. A lambda then still
		// self-infers (typeToExpr(NilType) -> `any`, isConcreteExpectedType
		// stays false), while a bare-expression argument is recognized as
		// targeting a zero-arg function type and lifted into a thunk by
		// transformArgument. Mirrors the generic-funcMeta
		// masking in resolveExpectedFuncArgType below.
		if ft, ok := paramType.(transpiler.FuncType); ok &&
			!funcTypeParamsMentionTypeParams(ft.Params, ctx.applyTypeParams) {
			return transpiler.FuncType{
				Params:   ft.Params,
				Results:  maskTypeParamResults(ft.Results, ctx.applyTypeParams),
				Inout:    ft.Inout,
				Variadic: ft.Variadic,
			}
		}
		// A parameter naming none of the type's type parameters is known
		// whatever the type arguments are (a case constructor's
		// `Move(d Option[Drag])`), so a zero-arg case constructor like `None()`
		// resolves against it, as for a function parameter. Not when the call
		// builds a struct literal instead: then the fields are the slots.
		if _, isFunc := paramType.(transpiler.FuncType); !isFunc && !ctx.structLiteral &&
			!paramType.IsNil() && !typeMentionsTypeParam(paramType, ctx.applyTypeParams) {
			return paramType
		}
	}

	// Function call path
	return t.resolveExpectedFuncArgType(ctx, argIdx)
}

// boundToSameNamed reports whether paramType names a type parameter of
// typeParams and subst binds each one it names to the enclosing
// declaration's type parameter of that name (`T` → `T`): substituting leaves
// paramType spelled as declared, though every type parameter in it is bound.
func (t *galaASTTransformer) boundToSameNamed(paramType transpiler.Type, typeParams []string, subst typeSubstMap) bool {
	named := false
	for _, tp := range typeParams {
		if !typeMentionsTypeParam(paramType, []string{tp}) {
			continue
		}
		bound, ok := subst[tp]
		if !ok || bound == nil || bound.String() != tp || !t.activeTypeParams[tp] {
			return false
		}
		named = true
	}
	return named
}

// resolveExpectedFuncArgType resolves the expected type for a positional argument
// in a function call. It cascades through: GALA func metadata -> Go type info -> struct fields.
func (t *galaASTTransformer) resolveExpectedFuncArgType(ctx callContext, argIdx int) transpiler.Type {
	var expectedType transpiler.Type = transpiler.NilType{}
	fi := funcParamIndex(ctx.funcMeta, argIdx)

	if fi >= 0 {
		// A parameter typed by an alias of a function type (`t Thunk[T]` for
		// `type Thunk[T any] func() T`) is that function type, so it takes
		// the function-type path, type-parameter masking included.
		ft := t.aliasedFuncType(ctx.funcMeta.ParamTypes[fi])
		// One typed by a generic Go defined function type (`m Mapper[T, U]`,
		// `s iter.Seq[T]`) is read as written, the callee's own type
		// parameters known here (goInstanceSlot).
		if ft == nil {
			if slotType, ok := t.goInstanceSlot(ctx.funcMeta.ParamTypes[fi], ctx.typeSubst, ctx.funcMeta.TypeParams); ok {
				return slotType
			}
		}
		if ft != nil {
			expectedType = t.funcSlotType(*ft, ctx.funcMeta.TypeParams, ctx.typeSubst)
		}
	}

	// Non-FuncType expected type with resolved generic substitution: propagate
	// the concrete element type so downstream inference (e.g. sealed-variant
	// type-arg propagation in transformCallWithArgsCtx) can use it. Only emit
	// when the substitution binds the callee's type parameters the slot names:
	// one left unbound is no type here. A binding to the enclosing
	// declaration's type parameter of the same name (`ArrayOf(1)` filling an
	// `Array[T]` in a `func b[T any]`) leaves the slot spelled as declared,
	// but it is bound: the slot is the enclosing `T`.
	if expectedType.IsNil() && fi >= 0 && len(ctx.typeSubst) > 0 {
		paramType := ctx.funcMeta.ParamTypes[fi]
		if !paramType.IsNil() {
			if _, isFunc := paramType.(transpiler.FuncType); !isFunc {
				substituted := t.substituteTranspilerTypeParams(paramType, ctx.typeSubst)
				if substituted != nil && !substituted.IsNil() &&
					(substituted.String() != paramType.String() || t.boundToSameNamed(paramType, ctx.funcMeta.TypeParams, ctx.typeSubst)) {
					expectedType = substituted
				}
			}
		}
	}

	// Non-FuncType param that names none of the callee's type parameters
	// (every param of a non-generic function, `d Option[Drag]` of a generic
	// one): its declared type is known whatever the type arguments are, so it
	// passes through verbatim and sealed-variant downward inference (the
	// expectedArgTypes push in lowerAgainst) can resolve a zero-arg case
	// constructor like `NoCmd()` or `None()` against it. Skipping FuncType is
	// intentional: those have a dedicated path above with masking logic.
	if expectedType.IsNil() && fi >= 0 {
		paramType := ctx.funcMeta.ParamTypes[fi]
		if !paramType.IsNil() && !typeMentionsTypeParam(paramType, ctx.funcMeta.TypeParams) {
			if _, isFunc := paramType.(transpiler.FuncType); !isFunc {
				expectedType = paramType
			}
		}
	}

	// A value of function type takes each argument at its parameter's type,
	// as a declared function with no type parameters does.
	if ft := ctx.valueCallee; expectedType.IsNil() && ft != nil {
		if i := paramIndex(argIdx, ft.Params, ft.Variadic); i >= 0 && !transpiler.ContainsUnusable(ft.Params[i]) {
			return ft.Params[i]
		}
	}

	// Fall back to Go type info for lambda expected types
	if expectedType.IsNil() && ctx.goParamTypes != nil && argIdx < len(ctx.goParamTypes) {
		switch pt := ctx.goParamTypes[argIdx].(type) {
		case transpiler.FuncType:
			expectedType = pt
		case transpiler.BasicType:
			// `func Register(h any)`: a lambda here is lowered as declared.
			if pt.IsAny() || pt.Name == "interface{}" {
				expectedType = pt
			}
		}
	}

	// If this is struct construction and we have field type info, use it as
	// fallback, as a named argument does: a function-typed field gives a lambda
	// its parameter types, a tuple-typed field gives a tuple literal its
	// element types (`Span((5, 6))`; for a generic struct, with the call's type
	// arguments substituted), and any other field type lets a zero-arg case
	// constructor like `None()` resolve against it. Such a field type is passed
	// down only when the call builds a struct literal (not when it goes to a
	// companion Apply, whose parameters are not the fields) and the type names
	// none of the struct's still-unbound type params.
	if expectedType.IsNil() && argIdx < len(ctx.structFields) {
		// A `Sendable[F]` field is F, as for a parameter; the capture check
		// runs in the argument loop (checkSendablePlace).
		ft, _ := transpiler.UnwrapSendable(ctx.structFields[argIdx])
		switch {
		case ft == nil || ft.IsNil():
			// A generic Go function-type field whose parameters name an
			// unbound type parameter (see collectFunctionCallContext,
			// goInstanceSlot) is recorded as NilType: no slot.
		case t.isFuncOrTupleType(ft), ctx.structLiteral && !typeMentionsTypeParam(ft, ctx.unboundStructTypeParams):
			// The field's recorded type is its value's type
			// (see transpiler.ShorthandFieldType).
			expectedType = ft
		}
	}

	return expectedType
}

// resolveNamedArgExpectedType resolves the expected type for a named argument
// by matching the argument name to the parameter list. For method calls it uses
// methodMeta.ParamNames/ParamTypes with type substitution. For function calls
// it uses funcMeta.ParamNames/ParamTypes, or falls back to struct field types.
func (t *galaASTTransformer) resolveNamedArgExpectedType(ctx callContext, argName string) transpiler.Type {
	// Method call path
	if ctx.methodMeta != nil {
		for pi, pName := range ctx.methodMeta.ParamNames {
			if pName == argName && pi < len(ctx.methodMeta.ParamTypes) {
				raw := ctx.methodMeta.ParamTypes[pi]
				if inner, isSendable := transpiler.UnwrapSendable(raw); isSendable {
					return t.sendableInnerExpected(inner, ctx.methodMeta.TypeParams, ctx.typeSubst)
				}
				return t.maskUnboundMethodTypeParams(t.substituteTranspilerTypeParams(raw, ctx.typeSubst), ctx)
			}
		}
		return transpiler.NilType{}
	}

	// Function call path — handled separately since function named args have
	// struct field and Go type info fallback, but these are resolved inline
	// in transformCallWithArgsCtx due to needing additional context (funcName, fun expr).
	// This branch covers the funcMeta case only.
	if ctx.funcMeta != nil && len(ctx.funcMeta.ParamNames) > 0 {
		for i, paramName := range ctx.funcMeta.ParamNames {
			if paramName == argName && i < len(ctx.funcMeta.ParamTypes) {
				if inner, isSendable := transpiler.UnwrapSendable(ctx.funcMeta.ParamTypes[i]); isSendable {
					return t.sendableInnerExpected(inner, ctx.funcMeta.TypeParams, ctx.typeSubst)
				}
				if ft, ok := ctx.funcMeta.ParamTypes[i].(transpiler.FuncType); ok {
					return ft
				}
				break
			}
		}
	}

	return transpiler.NilType{}
}

// typeMentionsTypeParam reports whether typ's structure mentions any name from
// typeParams as a leaf BasicType/NamedType identifier. Used to decide whether
// a generic function's parameter shape can be propagated to a lambda argument
// before the type parameters have been inferred from sibling arguments.
func typeMentionsTypeParam(typ transpiler.Type, typeParams []string) bool {
	if len(typeParams) == 0 {
		return false
	}
	// Only bare names (no package) can be type parameters.
	return typeNameMatches(typ, func(name string) bool {
		return !strings.Contains(name, ".") && slices.Contains(typeParams, name)
	})
}

// funcTypeParamsMentionTypeParams reports whether any element of params
// references one of the type parameter names in typeParams.
func funcTypeParamsMentionTypeParams(params []transpiler.Type, typeParams []string) bool {
	for _, p := range params {
		if typeMentionsTypeParam(p, typeParams) {
			return true
		}
	}
	return false
}

// maskTypeParamResults replaces any result type that mentions one of the
// supplied type parameters with NilType. This signals to downstream lambda
// inference that the return type is still unresolved (so the body should drive
// it) while preserving fully-concrete result types unchanged.
func maskTypeParamResults(results []transpiler.Type, typeParams []string) []transpiler.Type {
	if len(results) == 0 {
		return results
	}
	out := make([]transpiler.Type, len(results))
	for i, r := range results {
		if typeMentionsTypeParam(r, typeParams) {
			out[i] = transpiler.NilType{}
		} else {
			out[i] = r
		}
	}
	return out
}

// maskUnboundMethodTypeParams drops what a method argument's expected type
// cannot say: a type parameter of the method or of its receiver type that the
// call left unbound and that is not in scope here. A function type keeps its
// parameters when they are concrete and loses only the results that name one
// (the lambda's body then types them); otherwise the expected type is
// unknown, and an unannotated lambda is GALA-E0033 rather than Go naming a
// type parameter it never declared.
func (t *galaASTTransformer) maskUnboundMethodTypeParams(typ transpiler.Type, ctx callContext) transpiler.Type {
	var unbound []string
	for _, names := range [][]string{ctx.recvTypeParams, ctx.methodMeta.TypeParams} {
		for _, name := range names {
			// A bound one was substituted: a name left that spells it is the
			// type argument itself (a user type called `A`). An unbound one is
			// the callee's, even when the enclosing declaration has a type
			// parameter of the same name.
			if _, bound := ctx.typeSubst[name]; !bound {
				unbound = append(unbound, name)
			}
		}
	}
	if !typeMentionsTypeParam(typ, unbound) {
		return typ
	}
	if ft, ok := typ.(transpiler.FuncType); ok && !funcTypeParamsMentionTypeParams(ft.Params, unbound) {
		return transpiler.FuncType{Params: ft.Params, Results: maskTypeParamResults(ft.Results, unbound), Inout: ft.Inout, Variadic: ft.Variadic}
	}
	return transpiler.NilType{}
}
