package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strconv"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// This file contains lambda expression and partial function transformation logic extracted from expressions.go
// Functions: lowerLambda, inferBlockReturnType,
//            transformPartialFunctionLiteral,
//            inferPartialFunctionParamType, transformPartialCaseClause, wrapInSome, generateNoneReturn,
//            wrapBlockReturnsInSome

// ExpectedVoid is a sentinel value indicating the lambda should have no return type
var ExpectedVoid ast.Expr = &ast.Ident{Name: "__void__"}

// lambdaExpectation decomposes a function-shaped expected type — a func type,
// or a named alias of one — into what lowerLambda takes:
// the expected result type (ExpectedVoid when there is none) and the parameter
// types, and whether the last of them is variadic. ok is false when typ is
// not function-shaped.
func (t *galaASTTransformer) lambdaExpectation(typ transpiler.Type) (ret ast.Expr, params []transpiler.Type, variadic, ok bool) {
	ft := t.resolveTranspilerTypeAsFuncType(typ)
	if ft == nil {
		return nil, nil, false, false
	}
	switch {
	case len(ft.Results) >= 2:
		// Go's several results: the lambda computes the one GALA value they
		// make (spreadLambdaGoResults returns it to Go as the results). With a
		// result still unknown (a type parameter of a generic Go callee), the
		// value is inferred from the body.
		var value transpiler.Type = transpiler.NilType{}
		if v, _ := transpiler.GoResultValueOf(ft.Results); !transpiler.ContainsUnusable(v.Type) {
			value = v.Type
		}
		ret = t.typeToExpr(value)
	case len(ft.Results) == 1:
		ret = t.typeToExpr(ft.Results[0])
	default:
		ret = ExpectedVoid
	}
	return ret, ft.Params, ft.Variadic, true
}

// lambdaArgCalleeOr is lambdaArgCallee, or fallback when that names no call.
func (t *galaASTTransformer) lambdaArgCalleeOr(l lambdaSrc, fallback string) string {
	if callee := t.lambdaArgCallee(l); callee != "" {
		return callee
	}
	return fallback
}

// lambdaArgCallee names the call l is written directly as an argument of —
// the method or function name as written, `f` in `f(…)` or `x.f(…)` — for
// diagnostics. It is "" for any other shape (a lambda nested in a match arm or
// a parenthesized expression, an explicitly instantiated callee), where naming
// a call could name the wrong one.
func (t *galaASTTransformer) lambdaArgCallee(l lambdaSrc) string {
	c, ok := t.lambdaArgCall(l)
	if !ok {
		return ""
	}
	if prev, chained := c.prev(); chained {
		name, _, _ := prev.member()
		return name
	}
	return c.primaryText()
}

// lambdaArgCall is the call l is written directly as an argument of, and
// false when l is not one.
func (t *galaASTTransformer) lambdaArgCall(l lambdaSrc) (callSrc, bool) {
	arg := l.node.Parent()
	if !arg.Ok() || arg.Kind() != native.GalaKIND_argument {
		return callSrc{}, false
	}
	suffix := arg.Parent().Parent()
	if !suffix.Ok() || suffix.Kind() != native.GalaKIND_postfixSuffix {
		return callSrc{}, false
	}
	post := suffix.Parent()
	if !post.Ok() || post.Kind() != native.GalaKIND_postfixExpr {
		return callSrc{}, false
	}
	return callSrc{post: postfixSrc{node: post}, suffix: suffixSrc{node: suffix}}, true
}

// lowerTryThunkReturns lowers each return of the block body of a Try thunk
// with tryThunkValue. When some return yields a plain value that is no Void (an
// `error`, an interface of its method, nil), not an error-only call, the
// thunk's value is that, so the error-only calls returned beside it stay values
// too: lowering them to Void would give the thunk two result types. A call in
// parentheses, and an if or match of calls, is run only where no Try can be
// the thunk's value (runsHiddenCall).
func (t *galaASTTransformer) lowerTryThunkReturns(b *ast.BlockStmt) error {
	var returns []*ast.ReturnStmt
	ast.Inspect(b, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // a nested function's returns are its own
		case *ast.ReturnStmt:
			if len(n.Results) == 1 {
				returns = append(returns, n)
			}
		}
		return true
	})
	var result transpiler.Type
	if !t.returnSlot.fillable {
		result = t.returnSlot.typ
	}
	beside := t.besideHiddenCalls(returns)
	stays := make([]bool, len(returns))
	for i, ret := range returns {
		value := ret.Results[0]
		if !t.isHiddenCall(value) {
			continue
		}
		if stays[i] = t.returnSlot.givesTry || !t.runsHiddenCall(value, result, beside); stays[i] {
			if err := t.checkThunkBranches(value, result); err != nil {
				return err
			}
			continue
		}
		ret.Results[0] = t.openHiddenCall(value)
	}
	errorValue := false
	// An `any` holds the Void of a call beside any value but an `error`.
	givesAny := !t.returnSlot.fillable && t.holdsAny(t.returnSlot.typ)
	for _, ret := range returns {
		value := ret.Results[0]
		if !t.isErrorOnlyCall(value) && (isNilIdent(value) || isErrorType(t.getExprTypeName(value)) || !givesAny && t.takesError(t.getExprTypeName(value))) {
			errorValue = true
		}
	}
	for i, ret := range returns {
		if stays[i] || errorValue && t.isErrorOnlyCall(ret.Results[0]) || t.keepsErrorCall(ret.Results[0]) {
			continue
		}
		ret.Results[0] = t.tryThunkIIFE(ret.Results[0])
	}
	return nil
}

// besideHiddenCalls is what returns, those of a Try thunk with no known result,
// give beside its hidden calls. A value whose type is not known may be a Try.
func (t *galaASTTransformer) besideHiddenCalls(returns []*ast.ReturnStmt) besideCall {
	found, onlyVoid := false, true
	for _, ret := range returns {
		value := ret.Results[0]
		if t.isHiddenCall(value) {
			continue
		}
		found = true
		if res := t.goResultFails(value); res != nil {
			if !t.calleeStillKnown(res) {
				return besideCall{}
			}
			onlyVoid = false
			continue
		}
		typ := t.thunkValueType(value)
		switch {
		case isNilIdent(value):
			onlyVoid = false
		case t.holdsAny(typ), isStdVoid(t.followAliasChain(typ)):
		case t.mayHoldTry(typ, nil):
			return besideCall{}
		default:
			onlyVoid = false
		}
	}
	return besideCall{alone: len(returns) == 1, noTry: found, onlyVoid: found && onlyVoid}
}

// thunkValueType is the type of value, one a Try thunk returns: that of the
// value a construct that releases a `use` holds, where value is its temporary
// (scopeReleases), whose scope is closed by now.
func (t *galaASTTransformer) thunkValueType(value ast.Expr) transpiler.Type {
	if id, ok := value.(*ast.Ident); ok {
		if typ := t.returnSlot.held[id.Name]; typ != nil {
			return typ
		}
	}
	return t.getExprTypeName(value)
}

// checkThunkBranches reports (GALA-E0049) an if or match of Go calls at the end
// of a Try thunk that is to give result, when neither the Trys the calls
// convert to nor their values fit it: in a thunk no branch is checked as it is
// lowered.
func (t *galaASTTransformer) checkThunkBranches(expr ast.Expr, result transpiler.Type) error {
	lit, returns, value := t.goCallBranches(expr)
	if lit == nil || transpiler.IsUnusable(result) || t.fitsResult(result, value) {
		return nil
	}
	first := returns[0].Results[0]
	if res := t.goResultFails(first); res != nil {
		return t.checkGoResultAgainst(ast.Unparen(first), t.followAliasChain(result), res.site.at())
	}
	return t.checkThunkBranches(first, result)
}

// isTryThunk reports whether l is the lambda being lowered as the thunk of
// Try(...) (see tryThunkValue).
func (t *galaASTTransformer) isTryThunk(l lambdaSrc) bool {
	return l.is(t.tryThunkLambda)
}

// lowerLambda lowers a lambda, on the tree it comes from (see
// lambdas_source.go), applying expectedParamTypes /
// expectedRetType when present. requireTypedParams controls the untyped-parameter
// policy: when true (the bare/initializer path), a parameter with no annotation
// and no inferable type is a hard error (GALA-E0033); when false (call-argument /
// return-position path), a parameter whose slot is typed `any` is lowered to
// `any`, while one whose slot has no type at all — the callee's signature is
// unknown — or whose type could not be resolved is GALA-E0033 too: its `any`
// would reach the output unannounced and fail only in `go build`.
//
// declaredResult says expectedRetType is the result the slot declares, so an
// `any` in it is that type (`func() any`, `func() Array[any]`); otherwise an
// `any` there stands for a type not inferred yet, and the body's own result
// type is used.
//
// goResults follows the result values of a lambda Go calls with results
// ending in `error` (see goResultsBodyFor); nil for any other lambda.
//
// It returns the func literal without the nil checks of its Ptr parameters
// (entryChecks): finishLambda puts them first in the body, above the line
// marker of an expression body.
func (t *galaASTTransformer) lowerLambda(l lambdaSrc, expectedRetType ast.Expr, expectedParamTypes []transpiler.Type, variadic, requireTypedParams, declaredResult, writtenResult, fixedParams bool, goResults *goResultsBody) (lit *ast.FuncLit, entryChecks []ast.Stmt, err error) {
	if t.onNativeLambda != nil && l.node.Ok() {
		t.onNativeLambda(l.node.GalaNodeRef)
	}
	t.pushScope()
	t.currentScope.lambda, t.currentScope.tryRegion = true, t.isTryThunk(l)
	defer t.popScope()
	fieldList := &ast.FieldList{}
	if params := l.params(); len(params) > 0 {
		// Validate: reject `_` as a type annotation when other params have explicit types.
		// `_` means "infer" but has no inference context in a standalone lambda.
		hasExplicitType := false
		hasWildcardType := false
		for _, p := range params {
			if p.typ.ok() {
				typeText := p.typ.typeText()
				if typeText == "_" {
					hasWildcardType = true
				} else {
					hasExplicitType = true
				}
			}
		}
		if hasExplicitType && hasWildcardType {
			line, col := l.at().start()
			return nil, nil, galaerr.NewSemanticErrorAt(line, col, "cannot use '_' as a parameter type when other parameters have explicit types — provide the type explicitly or omit all parameter types for inference")
		}
		for i, p := range params {
			field, _, err := t.lowerParam(p, false)
			if err != nil {
				return nil, nil, err
			}
			// If param has no type annotation and we have an expected type, use it
			var expType transpiler.Type
			sendable := false
			if i < len(expectedParamTypes) && expectedParamTypes[i] != nil {
				// The body sees the type a boundary marker marks. A function
				// a Sendable slot takes was checked when it was passed; any
				// other value was not.
				expType, _ = transpiler.UnwrapSendable(expectedParamTypes[i])
				sendable = transpiler.IsSendable(t.boundarySlot(expectedParamTypes[i], false)) &&
					t.resolveTranspilerTypeAsFuncType(expType) != nil
			}
			// The slot names this parameter but (part of) its type could not be
			// resolved: see the check below.
			unresolvedSlot := expType != nil && transpiler.ContainsUnusable(expType)
			// The `...T` parameter of a variadic slot: the lambda takes it
			// so, and its body sees the slice of T.
			variadicParam := variadic && !p.isInout && i == len(expectedParamTypes)-1 && i == len(params)-1
			typeApplied := false
			// The wildcard `(z _)` takes the slot's parameter type where the
			// callee writes it (fixedParams, #1658). Elsewhere it stays as
			// lowerParam lowered it, `any`, from which Go infers a type
			// parameter itself.
			wildcard := fixedParams && p.typ.ok() && p.typ.typeText() == "_"
			if !p.typ.ok() || wildcard && expType != nil && !unresolvedSlot && !expType.IsAny() {
				if expType != nil && !unresolvedSlot && !expType.IsAny() {
					typeExpr := t.typeToExpr(expType)
					field.Type = typeExpr
					if variadicParam {
						field.Type = &ast.Ellipsis{Elt: typeExpr}
						expType = transpiler.ArrayType{Elem: expType}
					}
					ptr, isPtr := expType.(transpiler.PointerType)
					switch {
					case p.isInout && isPtr && ptr.NonNull:
						// `(inout b) => …` filling a `func(inout T)` slot.
						t.markOperand(typeExpr, operandInoutParam)
						t.addInout(p.name, expType)
					case p.isInout:
						return nil, nil, inoutError(p.at, fmt.Sprintf("lambda parameter %s is inout, but the function it fills takes a %s, not an inout parameter", p.name, displayType(expType)),
							"drop `inout`: the lambda gets a copy of the value")
					default:
						t.addParam(p.name, expType, p.isVar)
						t.markInferredParam(p.name)
					}
					if sendable {
						t.markSendable(p.name)
					}
					// The user wrote a type, `_`, where the hint would go.
					if t.lspVarTypes != nil && t.loweringDefault == nil && !wildcard {
						line, col := p.nameAt.start()
						t.lspLambdaParamHints = append(t.lspLambdaParamHints, transpiler.LambdaParamHint{
							Line:   line,
							Column: col,
							Name:   p.name,
							Type:   expType,
						})
					}
					typeApplied = true
				}
			}
			// A lambda parameter with no annotation and no inferable expected type
			// would emit `any` (lowerParam's fallback). Reject it instead of
			// generating non-concrete Go: the author must annotate the parameter or
			// place the lambda in a typed context. (Replaces the prior `any`+warning
			// fallback now that typed contexts thread expected types.)
			//
			// The relaxed call-argument path gets the same error unless the slot
			// is typed `any`: a slot with no type (the callee's signature is
			// unknown), or one whose type or a type inside it (the element of
			// *T, []T, map[K]V, G[T]) could not be resolved — a Go function whose
			// declaring package did not type-check, say. Its `any` would reach
			// the output unannounced and fail only in `go build`.
			anySlot := expType != nil && !unresolvedSlot && expType.IsAny()
			if !p.typ.ok() && !typeApplied && (requireTypedParams || !anySlot) {
				name := p.name
				msg := fmt.Sprintf("lambda parameter %q has no type and none can be inferred from context", name)
				hint := fmt.Sprintf("annotate it (e.g. `(%s int) => …`) or use the lambda in a typed context (typed val, function argument, or return)", name)
				if len(expectedParamTypes) > 0 && i >= len(expectedParamTypes) {
					// The slot is a function of fewer parameters: annotating
					// this one would only move the error to go build.
					msg = fmt.Sprintf("lambda parameter %q has no type: the lambda takes %d parameters where a function of %d is expected", name, len(params), len(expectedParamTypes))
					hint = fmt.Sprintf("give the lambda %d parameters", len(expectedParamTypes))
				}
				if unresolvedSlot {
					callee := t.lambdaArgCalleeOr(l, "the function it is passed to")
					msg = fmt.Sprintf("lambda parameter %q has no type: %s expects a function here whose parameter %d has a type that could not be resolved", name, callee, i+1)
					hint = fmt.Sprintf("check that the package declaring %s type-checks — every package it imports must resolve — or annotate the parameter (e.g. `(%s T) => …`)", callee, name)
				}
				line, col := p.at.start()
				return nil, nil, galaerr.NewCodedSemanticError(galaerr.CodeUntypedLambdaParam, line, col, msg, hint)
			}
			// A parameter filling a slot typed `any` has that type.
			if !p.typ.ok() && !typeApplied && anySlot {
				if variadicParam {
					field.Type = &ast.Ellipsis{Elt: field.Type}
					expType = transpiler.ArrayType{Elem: expType}
				}
				t.addParam(p.name, expType, p.isVar)
			}
			fieldList.List = append(fieldList.List, field)
		}
	}

	var body *ast.BlockStmt
	var retType ast.Expr // nil = void
	isVoidExpected := expectedRetType == ExpectedVoid

	// Use the expected result type when it is concrete: declared by the slot,
	// or free of `any`, which otherwise stands for a type not inferred yet.
	isConcreteExpectedType := expectedRetType != nil && expectedRetType != ExpectedVoid && (declaredResult || !containsAny(expectedRetType))

	// True when the caller has supplied a function-shaped expectation that
	// requires a return value (non-void), even if the precise return type is
	// still unresolved (`any`). Used by transformBlockLambdaBody to decide
	// whether a trailing block expression should be promoted to a return.
	// Distinct from isConcreteExpectedType (which is false when the result is
	// `any`) and from isVoidExpected (which means no return is expected).
	expectsReturnValue := expectedRetType != nil && !isVoidExpected

	// Explicit return type declared on the lambda (e.g. `(x int) int => ...`).
	// When present it wins over both the expected type supplied by the caller
	// and any body-based inference: the user asked for a specific shape.
	var explicitRetType ast.Expr
	resultType := l.resultType()
	if resultType.ok() {
		rt, err := t.lowerType(resultType)
		if err != nil {
			return nil, nil, err
		}
		explicitRetType = rt
	}

	// Use expected return type if provided and concrete
	if isConcreteExpectedType {
		retType = expectedRetType
	}
	// An explicit annotation trumps caller-supplied expectations.
	if explicitRetType != nil {
		retType = explicitRetType
		isConcreteExpectedType = true
		expectsReturnValue = true
	}

	// The lambda has its own return slot, separate from the enclosing
	// function's: a `return`, a `bind` block and the return-type fallbacks in
	// the body see this lambda's result type, never the enclosing function's.
	// A known result (annotated, or a concrete expected type) fills it;
	// otherwise the body's own values fill it (see return_slot.go).
	var lambdaSlot returnSlot
	if isConcreteExpectedType {
		lambdaSlot.typ = t.astTypeToTranspilerType(retType)
	} else {
		lambdaSlot.fillable = !isVoidExpected
	}
	lambdaSlot.void = isVoidExpected && !isConcreteExpectedType
	// A lambda Go calls with several results checks each of its values (see
	// lowerGoResultsValue), whether its result type is known or not.
	lambdaSlot.goResults = goResults
	// writtenResult: the slot's declaration, or the lambda, writes the
	// result type (see slot.written). The thunk of Try(...) returns the plain
	// value of a Go call its body lifts to a Try.
	writtenResult = (writtenResult || explicitRetType != nil) && !t.isTryThunk(l)
	lambdaSlot.written = writtenResult && isConcreteExpectedType
	lambdaSlot.tryThunk = t.isTryThunk(l)
	if lambdaSlot.tryThunk && !isVoidExpected {
		result := explicitRetType
		if result == nil {
			result = expectedRetType
		}
		if explicitRetType != nil {
			lambdaSlot.writtenError = isErrorType(lambdaSlot.typ)
		}
		if result != nil {
			_, lambdaSlot.givesTry = transpiler.TryElem(t.followAliasChain(t.astTypeToTranspilerType(result)))
		}
	}
	block := l.block()
	lambdaSlot.body = block
	defer t.enterReturnSlot(lambdaSlot)()

	// The body is lowered in a fresh context: its expected type is this
	// lambda's result type, never the slot type the lambda itself fills. An
	// `any` in a declared or annotated result is that type, so the body is
	// lowered against it (`Some(1)` for an Option[any]).
	var bodySlot slot
	if retType != nil && retType != ExpectedVoid {
		if rt := t.astTypeToTranspilerType(retType); t.resolveTranspilerTypeAsFuncType(rt) != nil || declaredResult || explicitRetType != nil || !containsAny(retType) {
			bodySlot = slot{typ: rt, written: writtenResult && goResults == nil}
		}
	}
	returnsLambda := false
	if bodySlot.typ == nil && explicitRetType == nil {
		bodySlot = t.returnedLambdaSlot(l, expectedRetType)
		returnsLambda = bodySlot.typ != nil
	}
	bodySlot.goResults = goResults

	if block.ok() {
		b, inferredRet, err := t.transformBlockLambdaBody(l, block, isVoidExpected, isConcreteExpectedType, expectsReturnValue, bodySlot)
		if err != nil {
			return nil, nil, err
		}
		body = b
		if inferredRet != nil {
			retType = inferredRet
		}
		// A lambda with a known result type must produce it on every path,
		// as a function declared with one must (see missingReturnError).
		if !isVoidExpected && retType != nil && !isVoidTypeIdent(retType) && !isTerminatingStmt(body) {
			var result string
			if resultType.ok() {
				result = resultType.text()
			} else {
				result = t.astTypeToTranspilerType(retType).String()
			}
			return nil, nil, t.missingReturnError(block, "this lambda", result)
		}
	} else if expr := l.expression(); expr.ok() {
		b, inferredRet, err := t.transformExpressionLambdaBody(l, expr, isVoidExpected, isConcreteExpectedType, bodySlot)
		if err != nil {
			return nil, nil, err
		}
		if returnsLambda {
			// Its slot takes a result, which only its body can give.
			if lit, ok := soleReturnValue(b).(*ast.FuncLit); ok && (lit.Type.Results == nil || len(lit.Type.Results.List) == 0) {
				return nil, nil, t.valuelessLambdaError(t.lambdaIn(expr))
			}
		}
		body = b
		if inferredRet != nil {
			retType = inferredRet
		}
	}

	// Build the function literal
	funcType := &ast.FuncType{
		Params: fieldList,
	}

	// Only add Results if not void (retType != nil)
	if retType != nil {
		funcType.Results = &ast.FieldList{
			List: []*ast.Field{
				{Type: retType},
			},
		}
	}

	// A lambda whose Ptr parameter fills a nullable `*T` parameter of its slot
	// (a Go function type) can be called with nil.
	entryChecks = t.ptrEntryChecks(fieldList, "lambda", func(pos int) bool {
		return pos < len(expectedParamTypes) && !transpiler.IsUnusable(expectedParamTypes[pos]) &&
			transpiler.IsNullablePtr(t.followAliasChain(expectedParamTypes[pos]))
	})

	return &ast.FuncLit{
		Type: funcType,
		Body: body,
	}, entryChecks, nil
}

// returnedLambdaSlot is the slot of l's body when that is a lambda leaving a
// parameter type out and expected, l's result type, is a function type whose
// parameters are all known though its result is not (`any` stands for a type
// not inferred yet): `(b) => b * 2` for a `func(int) C` of a call that leaves C
// to it. The slot is open, so the body gives the result. Zero otherwise.
func (t *galaASTTransformer) returnedLambdaSlot(l lambdaSrc, expected ast.Expr) slot {
	body := l.expression()
	if expected == nil || expected == ExpectedVoid || !body.ok() {
		return slot{}
	}
	inner := t.lambdaIn(body)
	if !inner.ok() || writesParamTypes(inner) {
		return slot{}
	}
	typ := t.astTypeToTranspilerType(expected)
	ft := t.resolveTranspilerTypeAsFuncType(typ)
	if ft == nil || slices.ContainsFunc(ft.Params, func(p transpiler.Type) bool {
		return transpiler.ContainsUnusable(p) || typeNameMatches(p, func(name string) bool { return name == "any" })
	}) {
		return slot{}
	}
	return slot{typ: typ, open: true}
}

// transformBlockLambdaBody handles the `{ ... }` form of a lambda body.
// It returns (body, inferredReturnType, error). inferredReturnType is nil
// when the expected return type is already concrete (caller keeps its own)
// or when the lambda is void. Extracted from lowerLambda
// as part of A6.
func (t *galaASTTransformer) transformBlockLambdaBody(l lambdaSrc, block blockSrc, isVoidExpected, isConcreteExpectedType, expectsReturnValue bool, bodySlot slot) (*ast.BlockStmt, ast.Expr, error) {
	// A value-returning lambda's body is a value block: its last expression
	// is promoted to the implicit return. Otherwise a trailing bare `match`
	// whose value becomes the lambda's return would be marked
	// statement-position and forced to void.
	var b *ast.BlockStmt
	var err error
	bodySlot.tryThunk = t.isTryThunk(l)
	switch {
	case isVoidExpected:
		b, err = t.lowerBlock(block, tailDiscarded, slot{})
	case expectsReturnValue:
		b, err = t.lowerValueBlock(block, bodySlot)
	default:
		// With no value expected, only a trailing IIFE is promoted below.
		b, err = t.lowerBlock(block, tailIIFE, bodySlot)
	}
	if err != nil {
		return nil, nil, err
	}
	// Reject block lambdas in void context that discard error returns.
	if isVoidExpected {
		line, col := l.at().start()
		if err := t.checkDiscardedErrors(b, line, col); err != nil {
			return nil, nil, err
		}
	}
	// When void is expected, strip any trailing "return nil" (legacy pattern).
	if isVoidExpected && len(b.List) > 0 {
		if ret, ok := b.List[len(b.List)-1].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
			if ident, ok := ret.Results[0].(*ast.Ident); ok && ident.Name == "nil" {
				b.List = b.List[:len(b.List)-1]
			}
		}
	}
	// Convert trailing expression statement to a return statement for non-void
	// lambdas. GALA's grammar treats the last expression of a block as the
	// implicit return value (no `return` keyword needed). Two cases are promoted:
	//   1. IIFEs (CallExpr wrapping FuncLit) — match/if-expressions compile to
	//      these and we can always trust them to produce a value. This is safe
	//      regardless of caller context (even with no expected type, since the
	//      promotion gives downstream type inference something to work with).
	//   2. Arbitrary trailing expressions, but ONLY when the caller has
	//      signalled that the lambda must produce a value (expectsReturnValue).
	//      Without that signal, we cannot tell whether a block like
	//      `{ doSideEffect() }` is meant to discard the call's result (void
	//      lambda) or to forward it (value lambda), so we keep the existing
	//      void interpretation. Inside a generic method like `Array.Map[U]`,
	//      the caller-supplied FuncType sets expectsReturnValue=true even when
	//      U is still unresolved (`any`), which lets us infer U from the
	//      trailing expression's type — including val-bound identifiers whose
	//      static type may not be reachable from getExprTypeName (e.g. they
	//      compile to `result.Get()` on an Immutable wrapper).
	//
	// A trailing void IIFE is NOT promoted: it has no value to return. This
	// fires when the lambda body terminates in a statement-position match
	// whose every arm is void (assignment / `{}` / void call). Promoting it
	// would emit `return <void-IIFE>`, which Go rejects with "(no value)
	// used as value". Leaving it as a bare expression statement lets the
	// lambda's return type fall through to void.
	if !isVoidExpected && len(b.List) > 0 {
		// A `return` that gave the lambda its result type makes it a lambda
		// with a value, whose trailing value is a result value too.
		if expectsReturnValue || (!transpiler.IsUnusable(t.returnSlot.typ) && returnsValue(b)) {
			// A trailing bare expression, a trailing `match` and a trailing
			// `if (c) { a } else { b }` all carry the block's value; the shared
			// helper covers each shape.
			if promoted, ok := t.promoteTrailingValue(b, plainReturn); ok {
				b.List = promoted.List
			}
		} else if last, ok := b.List[len(b.List)-1].(*ast.ExprStmt); ok && isIIFE(last.X) && !isVoidIIFE(last.X) {
			// With no caller signal, only an IIFE is known to produce a value —
			// a bare call could equally be a discarded side effect.
			b.List[len(b.List)-1] = &ast.ReturnStmt{Results: []ast.Expr{last.X}}
		}
	}
	// The thunk of Try(...): a returned call's error is the Failure (see
	// tryThunkValue), not a Try inside the Try. Every return of the thunk is
	// lowered alike, so an early `return f()` agrees with the trailing one.
	if t.isTryThunk(l) {
		if err := t.lowerTryThunkReturns(b); err != nil {
			return nil, nil, err
		}
	}
	// Returns deferred until the slot was known are lowered now, before the
	// result type is read off the body.
	if err := t.settleReturnSlot(b); err != nil {
		return nil, nil, err
	}
	var retType ast.Expr
	if !isConcreteExpectedType && !isVoidExpected {
		if inferredType := t.inferBlockReturnType(b); inferredType != nil {
			// `inferBlockReturnType` may surface VoidType (rendered as the
			// literal ident `void`) when every observed return path's
			// inferred type was VoidType — e.g. all `return` statements
			// reference void IIFEs that the previous block left untouched.
			// `void` is not a valid Go return type; treat it the same way
			// we treat "no return type detected" and let the lambda be
			// emitted without a Results clause.
			if !isVoidTypeIdent(inferredType) {
				retType = inferredType
			}
		} else if slotType := t.returnSlot.typ; !transpiler.IsUnusable(slotType) && !t.isTryThunk(l) && t.holdsSourceReturnValue(b) {
			// A `return` where the inference does not look (a loop), or of a
			// name out of scope by now, still gave the slot its type. Not a
			// Try thunk's, whose `return` of a Go call gives the call's plain
			// value by now (see lowerTryThunkReturns), not the slot's Try.
			retType = t.typeToExpr(slotType)
		}
		// If retType is still nil (void), strip trailing "return nil" from the block.
		if retType == nil && len(b.List) > 0 {
			if ret, ok := b.List[len(b.List)-1].(*ast.ReturnStmt); ok && len(ret.Results) == 1 {
				if ident, ok := ret.Results[0].(*ast.Ident); ok && ident.Name == "nil" {
					b.List = b.List[:len(b.List)-1]
				}
			}
		}
	}
	return b, retType, nil
}

// isVoidIIFE reports whether expr is a CallExpr whose callee is a FuncLit
// declaring no return type (i.e. the immediately-invoked function returns
// nothing). Match expressions whose every arm is void lower to a void IIFE
// in this exact shape, and they must NOT be promoted to `return <expr>`.
func isVoidIIFE(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	funcLit, ok := call.Fun.(*ast.FuncLit)
	if !ok {
		return false
	}
	if funcLit.Type == nil {
		return false
	}
	if funcLit.Type.Results == nil {
		return true
	}
	return len(funcLit.Type.Results.List) == 0
}

// isVoidTypeIdent reports whether expr is the literal ident `void`. The
// transpiler synthesises this name when typeToExpr is asked for a VoidType
// fallthrough — useful as a sentinel internally, but invalid Go in an
// emitted FuncType.Results clause.
func isVoidTypeIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "void"
}

// transformExpressionLambdaBody handles the `=> expr` form of a lambda body.
// Returns (body, inferredReturnType, error). Extracted from
// lowerLambda.
func (t *galaASTTransformer) transformExpressionLambdaBody(l lambdaSrc, bodyExpr exprSrc, isVoidExpected, isConcreteExpectedType bool, bodySlot slot) (*ast.BlockStmt, ast.Expr, error) {
	bodySlot.tryThunk = t.isTryThunk(l)
	// A lambda that returns nothing runs its body as a statement, as a void
	// function does: a call is made, a match or if-expression runs its
	// branches as statements, and a plain value is evaluated but not used.
	if isVoidExpected {
		body, err := t.transformVoidExpressionBody(bodyExpr, lambdaDiscardHint)
		if err != nil {
			return nil, nil, err
		}
		// Silently dropping an error-only return is a bug, not a discard.
		line, col := l.at().start()
		if err := t.checkDiscardedErrors(body, line, col); err != nil {
			return nil, nil, err
		}
		return body, nil, nil
	}
	expr, err := t.lowerResultAgainst(bodyExpr, bodySlot, true)
	if err != nil {
		return nil, nil, err
	}
	var body *ast.BlockStmt
	var retType ast.Expr

	// Use expected type if concrete, otherwise infer from expression.
	if !isConcreteExpectedType {
		// Expression lambda `() => nil` is treated as void.
		if isNilIdent(expr) {
			body = &ast.BlockStmt{}
		}
		// A void call, or a match or if-expression with no value, makes the
		// lambda return nothing, as it does at the tail of a block lambda.
		if body == nil && isVoidIIFE(expr) {
			body = &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: expr}}}
		} else if body == nil {
			if typ := t.getExprType(expr); isVoidTypeIdent(typ) {
				body = &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: expr}}}
			} else {
				retType = typ
			}
		}
	}
	if body != nil {
		// Already set (e.g., expression lambda `() => nil` treated as void).
		return body, retType, nil
	}
	// The thunk of Try(...): a Go call's error is the Failure, so the body runs
	// the call and panics on the error (see tryThunkValue). Anywhere else the
	// body's value is the call converted to a Try or Tuple, like any value.
	runs := t.isTryThunk(l) && !t.keepsErrorCall(expr)
	if runs && t.isHiddenCall(expr) {
		var result transpiler.Type
		if !t.returnSlot.fillable {
			result = t.returnSlot.typ
		}
		if runs = !t.returnSlot.givesTry && t.runsHiddenCall(expr, result, besideCall{alone: true}); runs {
			expr = t.openHiddenCall(expr)
		}
	}
	if runs {
		if thunkBody, thunkType, ok := t.tryThunkValue(expr); ok {
			if !isConcreteExpectedType {
				retType = thunkType
			}
			return thunkBody, retType, nil
		}
	}
	body = &ast.BlockStmt{List: []ast.Stmt{t.returnOrDiverge(expr)}}
	return body, retType, nil
}

// checkDiscardedError rejects expr, a statement of a lambda that returns
// nothing, when it is a call returning only an `error`, Go or GALA: dropping
// that error silently is a bug, not a discard (GALA-E0101). A call returning
// (T, error) is one GALA value (see go_results.go), and a discarded one is
// dropped back to the plain call; a generic method returning its type
// parameter yields a value even when that is `error` (see isErrorCall).
// It is reported at the call, or at line:col, the lambda, for a call whose
// position was not recorded (see recordCallSite).
func (t *galaASTTransformer) checkDiscardedError(expr ast.Expr, line, col int) error {
	if !t.isErrorReturningCall(expr) {
		return nil
	}
	call := expr.(*ast.CallExpr)
	if site, ok := t.errorCalls[call]; ok {
		line, col = site.line, site.col
	}
	name := t.calleeName(call)
	return galaerr.NewCodedSemanticError(galaerr.CodeDiscardedErrorReturn, line, col,
		fmt.Sprintf("cannot discard error return from %s in void lambda", name),
		fmt.Sprintf("use FromError(%s(...)) to handle the error", name))
}

// checkDiscardedErrors applies checkDiscardedError to every statement of
// body, the lowered body of a lambda that returns nothing, also to one nested
// in an if, a switch case, a loop or a block, and in a result-less func
// literal called as a statement (an if or match run for its effects). Any
// other func literal is a lambda of its own, checked where it is lowered.
func (t *galaASTTransformer) checkDiscardedErrors(body *ast.BlockStmt, line, col int) error {
	var err error
	ast.Inspect(body, func(n ast.Node) bool {
		if err != nil {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ExprStmt:
			if isVoidIIFE(n.X) {
				err = t.checkDiscardedErrors(n.X.(*ast.CallExpr).Fun.(*ast.FuncLit).Body, line, col)
			} else {
				err = t.checkDiscardedError(t.firstErrorCall(n.X), line, col)
			}
			return false
		}
		return true
	})
	return err
}

// firstErrorCall is the error-only call expr's error comes from when expr is
// an if or match whose every branch yields one (see errorBranches): the
// first branch's. expr itself otherwise.
func (t *galaASTTransformer) firstErrorCall(expr ast.Expr) ast.Expr {
	if lit, returns := t.errorBranches(expr); lit != nil && len(returns) > 0 {
		return t.firstErrorCall(t.rawGoCall(returns[0].Results[0]))
	}
	return expr
}

// calleeName is the name a diagnostic gives the callee of call, as the
// source spells it: `f`, `pkg.F`, `conn.Close`, `h.conn.Close`, also for a
// generic method lowered to a free function.
func (t *galaASTTransformer) calleeName(call *ast.CallExpr) string {
	if m := t.genericMethodCalls[call]; m != nil && len(call.Args) > 0 {
		if recv, ok := t.sourcePath(call.Args[0]); ok {
			return recv + "." + m.Name
		}
		return m.Name
	}
	fun, _ := splitCallFunTypeArgs(call.Fun)
	if name, ok := t.sourcePath(fun); ok {
		return name
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		return sel.Sel.Name
	}
	return "the function"
}

// sourcePath spells expr, a name or a chain of selectors on one, as the GALA
// source does: a val field's Immutable unwrap (`x.Get()`) and an implicit
// address-of are left out. ok is false for any other expression.
func (t *galaASTTransformer) sourcePath(expr ast.Expr) (string, bool) {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name, true
	case *ast.SelectorExpr:
		x, ok := t.sourcePath(e.X)
		return x + "." + e.Sel.Name, ok
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return t.sourcePath(e.X)
		}
	case *ast.ParenExpr:
		return t.sourcePath(e.X)
	case *ast.CallExpr:
		if t.isImmutableUnwrapCall(e) || t.isValFieldUnwrap(e) {
			return t.sourcePath(immutableGetReceiver(e).X)
		}
	}
	return "", false
}

// isValFieldUnwrap reports whether expr is the `.Get()` that reads a val
// field, `x.field.Get()`, through its std.Immutable wrapper.
func (t *galaASTTransformer) isValFieldUnwrap(expr ast.Expr) bool {
	get := immutableGetReceiver(expr)
	if get == nil {
		return false
	}
	field, ok := get.X.(*ast.SelectorExpr)
	return ok && t.isImmutableField(t.getExprTypeName(field.X), field, field.Sel.Name)
}

// tryWrapGoMultiReturnWithErrorPanic checks if expr is a call to a Go function
// whose last return value is error. If so, generates a block that captures all
// returns, panics on error, and returns the non-error values.
//
// Supported patterns:
//   - (T, error)       -> returns T
//   - (A, B, error)    -> returns Tuple[A, B]
//   - (A, B, C, error) -> returns Tuple3[A, B, C]
//   - etc. up to Tuple10
//
// This enables patterns like Try(() => os.MkdirTemp("", "prefix-*")) where
// os.MkdirTemp returns (string, error) -- the error is converted to a panic
// which Try catches as Failure.
func (t *galaASTTransformer) tryWrapGoMultiReturnWithErrorPanic(expr ast.Expr) (*ast.BlockStmt, ast.Expr) {
	callExpr, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, nil
	}

	// The callee's returns — a package function, a method on any receiver
	// expression, or a dot-imported function. They are written into the
	// generated func literal's result clause, so a generic callee's returns
	// come back instantiated; otherwise the emitted Go would name the callee's
	// own type parameters.
	returns := t.resolveGoCallReturnTypes(callExpr)
	if len(returns) < 2 {
		return nil, nil
	}

	// Check that the LAST return is error
	lastRet := returns[len(returns)-1]
	if lastRet == nil || lastRet.String() != "error" {
		return nil, nil
	}

	// Number of non-error return values
	valueCount := len(returns) - 1

	// Build LHS variable names: _v0, _v1, ... _vN, _err
	var lhsExprs []ast.Expr
	valueNames := make([]string, valueCount)
	for i := range valueNames {
		valueNames[i] = t.generatedName(fmt.Sprintf("_v%d", i))
		lhsExprs = append(lhsExprs, ast.NewIdent(valueNames[i]))
	}
	errName := t.generatedName("_err")
	lhsExprs = append(lhsExprs, ast.NewIdent(errName))

	// Build the return expression and type
	var returnExpr ast.Expr
	var returnTypeExpr ast.Expr
	if valueCount == 1 {
		// (T, error) -> return _v0, type is T
		returnExpr = ast.NewIdent(valueNames[0])
		returnTypeExpr = t.typeToExpr(returns[0])
	} else {
		// (A, B, error) -> return std.Tuple[A, B]{V1: _v0, V2: _v1}
		// (A, B, C, error) -> return std.Tuple3[A, B, C]{V1: _v0, V2: _v1, V3: _v2}
		// etc.
		tupleName, _ := transpiler.TupleArityName(valueCount)

		// Build type args from the non-error return types
		var typeArgs []ast.Expr
		for i := 0; i < valueCount; i++ {
			typeArgs = append(typeArgs, t.typeToExpr(returns[i]))
		}

		// Build tuple type expression: std.Tuple[A, B] or std.Tuple3[A, B, C]
		var tupleType ast.Expr
		tupleBase := t.stdIdent(tupleName)
		if len(typeArgs) == 1 {
			tupleType = &ast.IndexExpr{X: tupleBase, Index: typeArgs[0]}
		} else {
			tupleType = &ast.IndexListExpr{X: tupleBase, Indices: typeArgs}
		}

		// Build field key-value pairs: V1: NewImmutable(_v0), V2: NewImmutable(_v1), ...
		// Tuple fields are Immutable[T] (val fields)
		var elts []ast.Expr
		for i := 0; i < valueCount; i++ {
			elts = append(elts, &ast.KeyValueExpr{
				Key: ast.NewIdent(fmt.Sprintf("V%d", i+1)),
				Value: &ast.CallExpr{
					Fun:  t.stdIdent("NewImmutable"),
					Args: []ast.Expr{ast.NewIdent(valueNames[i])},
				},
			})
		}

		returnExpr = &ast.CompositeLit{
			Type: tupleType,
			Elts: elts,
		}
		returnTypeExpr = tupleType
		t.needsStdImport = true
	}

	return &ast.BlockStmt{
		List: []ast.Stmt{
			// _v0, _v1, ..., _err := goFunc(args...)
			&ast.AssignStmt{
				Lhs: lhsExprs,
				Tok: token.DEFINE,
				Rhs: []ast.Expr{callExpr},
			},
			// if _err != nil { panic(_err) }
			&ast.IfStmt{
				Cond: &ast.BinaryExpr{
					X:  ast.NewIdent(errName),
					Op: token.NEQ,
					Y:  ast.NewIdent("nil"),
				},
				Body: &ast.BlockStmt{
					List: []ast.Stmt{
						&ast.ExprStmt{X: &ast.CallExpr{
							Fun:  ast.NewIdent("panic"),
							Args: []ast.Expr{ast.NewIdent(errName)},
						}},
					},
				},
			},
			// return _v0  (or std.Tuple[A,B]{V1: _v0, V2: _v1})
			&ast.ReturnStmt{Results: []ast.Expr{returnExpr}},
		},
	}, returnTypeExpr
}

// inferBlockReturnType tries to infer the return type from a block's return statements.
// Returns nil if no concrete type can be inferred.
func (t *galaASTTransformer) inferBlockReturnType(block *ast.BlockStmt) ast.Expr {
	// Collect return types from ALL return paths (including nested if/else
	// blocks), typing a returned local by its declaration in this block when
	// the scope no longer can.
	var returnTypes []ast.Expr
	t.collectReturnTypes(block, &blockLocals{t: t, block: block}, &returnTypes)

	if len(returnTypes) == 0 {
		return nil
	}
	if len(returnTypes) == 1 {
		return returnTypes[0]
	}

	// Unify all collected return types.
	return t.unifyBlockReturnTypes(returnTypes)
}

// collectReturnTypes recursively walks a block statement collecting inferred return
// types from every return statement, including those nested inside if/else blocks.
func (t *galaASTTransformer) collectReturnTypes(block *ast.BlockStmt, locals *blockLocals, out *[]ast.Expr) {
	if block == nil {
		return
	}
	for _, stmt := range block.List {
		switch s := stmt.(type) {
		case *ast.ReturnStmt:
			if len(s.Results) > 0 {
				if typ := t.inferReturnExprType(s.Results[0], locals); typ != nil {
					*out = append(*out, typ)
				}
			}
		case *ast.IfStmt:
			// Recurse into if body and else branch
			t.collectReturnTypes(s.Body, locals, out)
			if s.Else != nil {
				switch els := s.Else.(type) {
				case *ast.BlockStmt:
					t.collectReturnTypes(els, locals, out)
				case *ast.IfStmt:
					// else-if chain: wrap in a synthetic block for recursion
					t.collectReturnTypes(&ast.BlockStmt{List: []ast.Stmt{els}}, locals, out)
				}
			}
		case *ast.BlockStmt:
			t.collectReturnTypes(s, locals, out)
		}
	}
}

// inferReturnExprType infers the type of a single return expression with
// getExprType, falling back to the block's declaration of a returned local.
func (t *galaASTTransformer) inferReturnExprType(expr ast.Expr, locals *blockLocals) ast.Expr {
	// A local the block declares (`return result`) is typed by its
	// declaration: the block's scope is gone by now, so the name may resolve
	// to an outer binding it shadows.
	if ident, ok := expr.(*ast.Ident); ok {
		if typ, declared := locals.typeOf(ident.Name); declared {
			return concreteReturnType(typ)
		}
	}
	// Otherwise direct type inference (getExprTypeName), which uses the full
	// type inference pipeline.
	return concreteReturnType(t.getExprType(expr))
}

// concreteReturnType is typ, or nil when it is unknown or `any`, which says
// nothing about a block's return type.
func concreteReturnType(typ ast.Expr) ast.Expr {
	if ident, ok := typ.(*ast.Ident); ok && ident.Name == "any" {
		return nil
	}
	return typ
}

// unifyBlockReturnTypes takes a list of inferred return type expressions and attempts
// to find a single unified type. If all types are identical, that type is returned.
// If they differ only in generic type parameters, the most specific (non-primitive
// inner parameter) type is preferred. Returns nil if unification is not possible.
func (t *galaASTTransformer) unifyBlockReturnTypes(types []ast.Expr) ast.Expr {
	if len(types) == 0 {
		return nil
	}

	// Convert to transpiler types for structural comparison.
	tTypes := make([]transpiler.Type, len(types))
	for i, te := range types {
		tTypes[i] = t.astTypeToTranspilerType(te)
	}

	// Start with the first type as candidate.
	best := tTypes[0]
	bestExpr := types[0]

	for i := 1; i < len(tTypes); i++ {
		cur := tTypes[i]
		if best.String() == cur.String() {
			continue // identical
		}

		// Try to pick the more specific type.
		unified := t.pickMoreSpecificType(best, cur)
		if unified != nil {
			best = unified
			bestExpr = t.typeToExpr(unified)
			continue
		}

		// Types are incompatible — return the first non-primitive/non-simple type
		// as a best-effort (matches the old behaviour of picking the first return).
		// A future enhancement could emit a SemanticError here when we have access
		// to the source node for position info.
		return bestExpr
	}

	return bestExpr
}

// pickMoreSpecificType compares two types and returns the more specific one.
// For generic types with the same base (e.g., Future[string] vs Future[Response]),
// it picks the one whose inner type parameter is a non-primitive named type.
// Types that differ only in boundary markers are one type.
// Returns nil if neither is clearly more specific or the types are incompatible.
func (t *galaASTTransformer) pickMoreSpecificType(a, b transpiler.Type) transpiler.Type {
	if transpiler.SameButMarkers(a, b) {
		return transpiler.UnionMarkers(a, b)
	}
	genA, aIsGen := a.(transpiler.GenericType)
	genB, bIsGen := b.(transpiler.GenericType)

	if aIsGen && bIsGen {
		baseA := stripPackagePrefix(genA.Base.BaseName())
		baseB := stripPackagePrefix(genB.Base.BaseName())
		if baseA == baseB && len(genA.Params) == len(genB.Params) {
			// Same generic base — compare each type parameter.
			// Prefer the one with more specific (non-primitive) parameters.
			aScore := 0
			bScore := 0
			for i := range genA.Params {
				pa := genA.Params[i]
				pb := genB.Params[i]
				if pa.String() == pb.String() {
					continue
				}
				if isSimpleOrPrimitive(pa) && !isSimpleOrPrimitive(pb) {
					bScore++
				} else if !isSimpleOrPrimitive(pa) && isSimpleOrPrimitive(pb) {
					aScore++
				}
			}
			if aScore >= bScore {
				return a
			}
			return b
		}
	}

	// If one is generic and the other is a basic/named type with the same base name,
	// prefer the generic (more informative).
	if aIsGen && !bIsGen && stripPackagePrefix(genA.Base.BaseName()) == stripPackagePrefix(b.BaseName()) {
		return a
	}
	if bIsGen && !aIsGen && stripPackagePrefix(genB.Base.BaseName()) == stripPackagePrefix(a.BaseName()) {
		return b
	}

	return nil // incompatible
}

// isSimpleOrPrimitive returns true for primitive types (int, string, bool, float64, etc.)
// or types named "any".
func isSimpleOrPrimitive(typ transpiler.Type) bool {
	name := typ.BaseName()
	return transpiler.IsPrimitiveType(name) || name == "any"
}

// blockLocals types the locals a block declares, for a returned name the
// scope can no longer type. A local is typed only when it is looked up: most
// return expressions are typed directly, and typing a local whose type the
// generated Go never writes could raise GALA-E0090 for nothing.
type blockLocals struct {
	t     *galaASTTransformer
	block *ast.BlockStmt
	decls map[string]blockLocal // nil until the first lookup
}

// blockLocal is a local's last declaration in its block: its declared type,
// else its value, and whether it has been typed.
type blockLocal struct {
	typ, value ast.Expr
	typed      bool
}

// typeOf returns the type of the local name declared in the block — `var name
// T = x`, `var name = x` or `name := x` — and whether the block declares it;
// the type is nil when the declaration cannot be typed.
func (b *blockLocals) typeOf(name string) (ast.Expr, bool) {
	if b.decls == nil {
		b.decls = make(map[string]blockLocal)
		for _, stmt := range b.block.List {
			switch s := stmt.(type) {
			case *ast.DeclStmt:
				genDecl, ok := s.Decl.(*ast.GenDecl)
				if !ok || genDecl.Tok != token.VAR {
					continue
				}
				for _, spec := range genDecl.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok && len(vs.Names) == len(vs.Values) {
						for i, n := range vs.Names {
							b.decls[n.Name] = blockLocal{typ: vs.Type, value: vs.Values[i]}
						}
					}
				}
			case *ast.AssignStmt:
				if s.Tok != token.DEFINE || len(s.Lhs) != len(s.Rhs) {
					continue
				}
				for i, lhs := range s.Lhs {
					if id, ok := lhs.(*ast.Ident); ok {
						b.decls[id.Name] = blockLocal{value: s.Rhs[i]}
					}
				}
			}
		}
	}
	local, declared := b.decls[name]
	if declared && !local.typed {
		// By its declared type, else by its value's (nil when that cannot
		// be typed).
		if local.typ == nil {
			local.typ = b.t.getExprType(local.value)
		}
		local.typed = true
		b.decls[name] = local
	}
	return local.typ, declared
}

// containsAny checks if the given type expression contains "any" as a type or type parameter.
// This is used to determine if an expected type is concrete enough to use for lambda return type.
func containsAny(expr ast.Expr) bool {
	if expr == nil {
		return false
	}
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name == "any"
	case *ast.IndexExpr:
		// Generic type like Option[any]
		return containsAny(e.X) || containsAny(e.Index)
	case *ast.IndexListExpr:
		// Multiple type args like Map[K, V]
		if containsAny(e.X) {
			return true
		}
		for _, idx := range e.Indices {
			if containsAny(idx) {
				return true
			}
		}
		return false
	case *ast.SelectorExpr:
		// pkg.Type - check X for any
		return containsAny(e.X)
	case *ast.StarExpr:
		return containsAny(e.X)
	case *ast.ArrayType:
		return containsAny(e.Elt)
	case *ast.MapType:
		return containsAny(e.Key) || containsAny(e.Value)
	case *ast.FuncType:
		if e.Params != nil {
			for _, f := range e.Params.List {
				if containsAny(f.Type) {
					return true
				}
			}
		}
		if e.Results != nil {
			for _, f := range e.Results.List {
				if containsAny(f.Type) {
					return true
				}
			}
		}
		return false
	}
	return false
}

// partialFunctionSlot is slot s seen by a partial-function literal filling it:
// its type is the function type s names — directly, through a GALA alias or as
// a Go named function type — or nil when s names none.
func (t *galaASTTransformer) partialFunctionSlot(s slot) slot {
	if ft := t.resolveTranspilerTypeAsFuncType(s.typ); ft != nil {
		s.typ = *ft
	} else {
		s.typ = nil
	}
	return s
}

// partialFunctionResultElem is the element type X of the `Option[X]` result of
// s's function type, which the arms of a partial function filling s produce,
// or nil when s does not give one: s is open, X holds an unresolved type or a
// callee's unbound type parameter, or X spells a placeholder `any` (user-written
// `any` counts, see declaresAnyResult).
func (t *galaASTTransformer) partialFunctionResultElem(s slot) transpiler.Type {
	ft, ok := s.typ.(transpiler.FuncType)
	if !ok || s.open || len(ft.Results) != 1 {
		return nil
	}
	elem := t.unwrapOptionType(ft.Results[0])
	if transpiler.ContainsUnusable(elem) || t.mentionsUnboundTypeParam(elem) {
		return nil
	}
	if typeNameMatches(elem, func(name string) bool { return name == "any" }) && !t.declaresAnyResult(s) {
		return nil
	}
	return elem
}

// nonOptionFuncResult describes the result of s's function type, and is true,
// when s surely takes a function whose result is no Option, which a partial
// function literal (a function returning an Option) cannot be: s is not open,
// and its function has no result, or one that is known and names no type
// parameter.
func (t *galaASTTransformer) nonOptionFuncResult(s slot) (string, bool) {
	ft, ok := s.typ.(transpiler.FuncType)
	if !ok || s.open || len(ft.Results) > 1 {
		return "", false
	}
	if len(ft.Results) == 0 {
		return "nothing", true
	}
	result := t.followAliasChain(ft.Results[0])
	// hasTypeParams covers the enclosing declaration's type parameters;
	// mentionsUnboundTypeParam a callee's fresh ones too.
	if transpiler.ContainsUnusable(result) || t.hasTypeParams(result) || t.mentionsUnboundTypeParam(result) || isOptionType(result) {
		return "", false
	}
	// An `any` result counts only where the slot spells it: elsewhere it
	// stands for a callee's type parameter not inferred yet.
	if typeNameMatches(result, func(name string) bool { return name == "any" }) && !t.declaresAnyResult(s) {
		return "", false
	}
	return ft.Results[0].String(), true
}

// transformPartialFunctionLiteral lowers the partial-function literal f, on
// the tree it comes from, filling slot s, whose type is a function type or nil
// (see partialFunctionSlot). The slot's function type gives the literal its
// parameter type, which the patterns are matched against, and the element type
// of its Option result (see partialFunctionResultElem), which each arm's value
// is lowered against.
func (t *galaASTTransformer) transformPartialFunctionLiteral(f partialSrc, s slot) (ast.Expr, error) {
	t.nativeShape(f.node, "partial")
	caseClauses := f.cases(t)
	if len(caseClauses) == 0 {
		return nil, semanticErrorAtStart(f.at(), "partial function must have at least one case")
	}
	if result, ok := t.nonOptionFuncResult(s); ok {
		return nil, semanticErrorAtStart(f.at(), "a partial function literal is a function returning an Option, but this slot takes one returning "+
			result+"; write a lambda, `(x) => x match { ... }`, or make the result an Option")
	}

	// Try to infer parameter type from expected function type or from patterns
	var paramType transpiler.Type
	if funcType, ok := s.typ.(transpiler.FuncType); ok && len(funcType.Params) > 0 {
		paramType = funcType.Params[0]
	}
	typedBySlot := !transpiler.IsUnusable(paramType)
	resultElem := t.partialFunctionResultElem(s)

	// If we couldn't infer from context, try to infer from the patterns themselves
	if transpiler.IsUnusable(paramType) {
		paramType = t.inferPartialFunctionParamType(caseClauses)
	}

	// Fall back to 'any' if we still can't infer
	if transpiler.IsUnusable(paramType) {
		t.warnInference("partial function param type defaulting to 'any' — could not infer from context")
		paramType = transpiler.BasicType{Name: "any"}
	}

	paramName := t.generatedName("_pf_arg")
	t.pushScope()
	t.currentScope.lambda = true
	defer t.popScope()
	t.addVar(paramName, paramType)

	var clauses []ast.Stmt
	// A parameter whose cases name the variants of its sealed view (see
	// sealedViewForCases) is matched as that view, read once on entry.
	casesParam := paramName
	viewExpr, casesType, viewed, err := t.matchViewSubjectAt(ast.NewIdent(paramName), paramType, caseClauses, f.at())
	if err != nil {
		return nil, err
	}
	if viewed {
		casesParam = t.generatedName("_pf_view")
		t.addVar(casesParam, casesType)
		clauses = append(clauses, &ast.AssignStmt{
			Lhs: []ast.Expr{ast.NewIdent(casesParam)}, Tok: token.DEFINE, Rhs: []ast.Expr{viewExpr},
		})
	}
	var resultTypes []transpiler.Type
	var casePatterns []string

	// Transform each case clause, wrapping results in Some(...). Cases are
	// tried in order, so one after a case that matches every value is
	// GALA-E0141. A parameter type guessed from the patterns is the type one
	// of them names, so only the slot's type counts as the subject's.
	var catchAll catchAllScan
	for _, cc := range caseClauses {
		patternText := cc.pattern().text()
		catchesAll := func() bool { return t.matchesEveryValue(cc.pattern(), casesType, casesType, typedBySlot) }
		if err := catchAll.next(cc, catchesAll); err != nil {
			return nil, err
		}

		// Even wildcard case gets wrapped in Some for partial functions
		clause, resultType, err := t.transformPartialCaseClause(cc, casesParam, casesType, resultElem)
		if err != nil {
			return nil, err
		}
		if clause != nil {
			clauses = append(clauses, clause)
		}
		if resultType != nil {
			resultTypes = append(resultTypes, resultType)
			casePatterns = append(casePatterns, fmt.Sprintf("case %s", patternText))
		}
	}

	// Infer common inner result type T from all branches, unless the slot
	// gives it. A match used as a lambda's value is value-producing, so arms
	// must unify (discardValue=false).
	innerResultType := resultElem
	if innerResultType == nil {
		var err error
		innerResultType, err = t.inferCommonResultTypeAt(resultTypes, casePatterns, f.at(), false)
		if err != nil {
			return nil, err
		}
	}

	// The enclosing declaration's type parameters can be named here
	// (`{ case x => x }` inside `func f[T any]` returns Option[T]); a callee's
	// leftover placeholder cannot.
	if transpiler.IsUnusable(innerResultType) || t.mentionsUnboundTypeParam(innerResultType) {
		innerResultType = transpiler.BasicType{Name: "any"}
	}

	// The final result type is Option[T]
	optionResultType := transpiler.GenericType{
		Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeOption},
		Params: []transpiler.Type{innerResultType},
	}

	// Generate default case: return None[T]()
	noneReturn := t.generateNoneReturn(innerResultType)

	// Build the function body
	var stmts []ast.Stmt
	stmts = append(stmts, clauses...)
	stmts = append(stmts, noneReturn)

	// Build function literal returning Option[T]
	t.needsStdImport = true
	funcLit := &ast.FuncLit{
		Type: &ast.FuncType{
			Params:  &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent(paramName)}, Type: t.typeToExpr(paramType)}}},
			Results: &ast.FieldList{List: []*ast.Field{{Type: t.typeToExpr(optionResultType)}}},
		},
		Body: &ast.BlockStmt{List: stmts},
	}

	return funcLit, nil
}

// inferPartialFunctionParamType tries to infer the parameter type from the patterns
func (t *galaASTTransformer) inferPartialFunctionParamType(caseClauses []caseSrc) transpiler.Type {
	for _, cc := range caseClauses {
		pat := cc.pattern()
		switch pat.kind() {
		case patKindTyped:
			// A typed pattern like "x: int"
			typeExpr, err := t.lowerType(pat.typedType())
			if err == nil {
				return t.astTypeToTranspilerType(typeExpr)
			}
		case patKindExpr:
			// An extractor pattern like Some(n), Left(x), etc.
			patternText := pat.text()
			// Common Option patterns
			if strings.HasPrefix(patternText, "Some(") || patternText == "None()" {
				return transpiler.GenericType{
					Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeOption},
					Params: []transpiler.Type{transpiler.BasicType{Name: "any"}},
				}
			}
			// Common Either patterns
			if strings.HasPrefix(patternText, "Left(") || strings.HasPrefix(patternText, "Right(") {
				return transpiler.GenericType{
					Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeEither},
					Params: []transpiler.Type{transpiler.BasicType{Name: "any"}, transpiler.BasicType{Name: "any"}},
				}
			}
		}
	}
	return nil
}

// partialArmNoValueMsg reports a partial-function arm that finishes without a
// value (see yieldsNoValue): the case matched, so the function must return
// Some of a value, not fall through to None.
const partialArmNoValueMsg = "this case of the partial function produces no value; end it in a value, since a partial function returns `Some(value)` when a case matches"

// transformPartialCaseClause transforms a case clause for partial function
// The result expression is wrapped in Some(...). resultElem, when not nil, is
// the Option element type the slot gives the literal: the arm's value is
// lowered against it and wrapped in Some of it.
func (t *galaASTTransformer) transformPartialCaseClause(cc caseSrc, paramName string, matchedType, resultElem transpiler.Type) (ast.Stmt, transpiler.Type, error) {
	t.pushScope()
	defer t.popScope()
	t.currentScope.caseArm = true

	cond, bindings, err := t.transformPatternWithType(cc.pattern(), ast.NewIdent(paramName), matchedType)
	if err != nil {
		return nil, nil, err
	}

	guard, err := t.lowerCaseGuard(cc)
	if err != nil {
		return nil, nil, err
	}
	cond = joinGuard(cond, guard)

	var body []ast.Stmt
	var resultType transpiler.Type

	if block := cc.bodyBlock(); block.ok() {
		// Partial function arm body: the trailing expression is wrapped in
		// Some(...) below, so it is value-consumed.
		b, err := t.lowerBlock(block, tailExpr, typedSlot(resultElem))
		if err != nil {
			return nil, nil, err
		}
		if at := t.noValueArmAt(block, b.List); at.ok() {
			return nil, nil, t.semanticErrorAtNode(at, partialArmNoValueMsg)
		}
		// A trailing expression is the arm's value, lowered like a match
		// arm's tail; it was left as a bare statement, so the arm had no
		// result and the whole literal failed with "no case branches".
		if n := len(b.List); n > 0 {
			if exprStmt, ok := b.List[n-1].(*ast.ExprStmt); ok {
				b.List[n-1], _ = t.lowerMatchArmTailExpr(exprStmt.X)
			}
		}
		// Wrap the last expression/return in Some
		body = t.wrapBlockReturnsInSome(b.List, resultElem)
		// Infer type from the original (unwrapped) last statement
		if len(b.List) > 0 {
			if ret, ok := b.List[len(b.List)-1].(*ast.ReturnStmt); ok && len(ret.Results) > 0 {
				resultType = t.inferResultType(ret.Results[0])
			}
		}
	} else if stmt, ok := cc.bodyStmt(); ok {
		if e := stmt.exprSrc(); e.ok() {
			if err := t.checkForbiddenStatementKeywordSrc(e); err != nil {
				return nil, nil, err
			}
			expr, err := t.lowerAgainst(e, typedSlot(resultElem), true)
			if err != nil {
				return nil, nil, err
			}
			if t.exprYieldsNoValue(expr) {
				return nil, nil, t.semanticErrorAtNode(stmt.at, partialArmNoValueMsg)
			}
			// Lowered like the tail of a block arm: a diverging call stays a
			// statement, and any other value is returned wrapped in Some.
			tail, typ := t.lowerMatchArmTailExpr(expr)
			body = t.wrapBlockReturnsInSome([]ast.Stmt{tail}, resultElem)
			if _, ok := tail.(*ast.ReturnStmt); ok {
				resultType = typ
			}
		} else {
			// An assignment or increment yields no value.
			return nil, nil, t.semanticErrorAtNode(stmt.at, partialArmNoValueMsg)
		}
	}

	bodyBlock := &ast.BlockStmt{List: body}
	ifStmt := &ast.IfStmt{
		Cond: cond,
		Body: bodyBlock,
	}

	if len(bindings) > 0 {
		return &ast.BlockStmt{
			List: append(bindings, ifStmt),
		}, resultType, nil
	}

	return ifStmt, resultType, nil
}

// wrapInSome generates: Some[T]{}.Apply(expr), with T elem when not nil and
// the type of expr otherwise.
func (t *galaASTTransformer) wrapInSome(expr ast.Expr, elem transpiler.Type) ast.Expr {
	exprType := elem
	if exprType == nil {
		exprType = t.getExprTypeNameManual(expr)
	}

	var someTypeExpr ast.Expr
	if exprType != nil && !exprType.IsNil() && !exprType.IsAny() {
		someTypeExpr = &ast.IndexExpr{
			X:     t.stdIdent("Some"),
			Index: t.typeToExpr(exprType),
		}
	} else {
		someTypeExpr = &ast.IndexExpr{
			X:     t.stdIdent("Some"),
			Index: ast.NewIdent("any"),
		}
	}

	// Generate: Some[T]{}.Apply(expr)
	return &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   &ast.CompositeLit{Type: someTypeExpr},
			Sel: ast.NewIdent("Apply"),
		},
		Args: []ast.Expr{expr},
	}
}

// generateNoneReturn generates: return None[T]{}.Apply()
func (t *galaASTTransformer) generateNoneReturn(innerType transpiler.Type) ast.Stmt {
	var noneTypeExpr ast.Expr
	if innerType != nil && !innerType.IsNil() && !innerType.IsAny() {
		noneTypeExpr = &ast.IndexExpr{
			X:     t.stdIdent("None"),
			Index: t.typeToExpr(innerType),
		}
	} else {
		noneTypeExpr = &ast.IndexExpr{
			X:     t.stdIdent("None"),
			Index: ast.NewIdent("any"),
		}
	}

	// Generate: return None[T]{}.Apply()
	noneCall := &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   &ast.CompositeLit{Type: noneTypeExpr},
			Sel: ast.NewIdent("Apply"),
		},
	}

	return &ast.ReturnStmt{Results: []ast.Expr{noneCall}}
}

// wrapBlockReturnsInSome wraps the final return/expression in a block with Some
// (see wrapInSome for elem).
func (t *galaASTTransformer) wrapBlockReturnsInSome(stmts []ast.Stmt, elem transpiler.Type) []ast.Stmt {
	if len(stmts) == 0 {
		return stmts
	}

	result := make([]ast.Stmt, len(stmts))
	copy(result, stmts)

	// Only wrap the last statement if it's a return
	last := result[len(result)-1]
	if ret, ok := last.(*ast.ReturnStmt); ok && len(ret.Results) > 0 {
		result[len(result)-1] = &ast.ReturnStmt{
			Results: []ast.Expr{t.wrapInSome(ret.Results[0], elem)},
		}
	}

	return result
}

// isIIFE checks if an expression is an immediately-invoked function expression
// (a CallExpr whose Fun is a FuncLit). Match expressions and if-else expressions
// are compiled to IIFEs by the transpiler.
func isIIFE(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	// Check if Fun is a FuncLit (plain IIFE) or an IndexExpr/IndexListExpr wrapping a FuncLit
	// (generic IIFE, though rare)
	switch fun := call.Fun.(type) {
	case *ast.FuncLit:
		return true
	case *ast.IndexExpr:
		_, ok := fun.X.(*ast.FuncLit)
		return ok
	}
	return false
}

// blockEndsWithReturn checks if a block's last statement is a return statement.
// This is used to avoid adding duplicate return statements.
func blockEndsWithReturn(block *ast.BlockStmt) bool {
	if block == nil || len(block.List) == 0 {
		return false
	}
	_, ok := block.List[len(block.List)-1].(*ast.ReturnStmt)
	return ok
}

// ---- L4: Placeholder lambda shorthand (`_ * 2` ⇒ `(x) => x * 2`) ----
//
// When an expression contains `_` identifiers and is passed as an argument to
// a function expecting a function type, the transformer rewrites the
// expression into a lambda, replacing each `_` with a fresh parameter.
// Multiple underscores in a single expression become multiple parameters in
// left-to-right order, matching Scala semantics:
//
//	list.Map(_ * 2)               → list.Map((x) => x * 2)
//	list.Filter(_ > 0)            → list.Filter((x) => x > 0)
//	list.Map(_.Name)              → list.Map((x) => x.Name)
//	list.FoldLeft(0, _ + _)       → list.FoldLeft(0, (a, b) => a + b)
//
// The rewrite is gated on the argument's expected type being a function
// type. Outside that context, `_` is still only legal in pattern positions
// and yields a scope-lookup error at Go compile time.

// placeholderTakes is what a placeholder lambda takes: the `_` written in its
// argument that are its parameters (visitPlaceholders), each by its position
// among them, and the Go identifiers lowering them gave.
type placeholderTakes struct {
	// index is the position of each taken `_`, by its node.
	index map[native.GalaNodeRef]int
	// reads is the position of the `_` each lowered identifier reads. The
	// argument may be lowered more than once on the way to its final form,
	// so only the identifiers left in the lambda's body count.
	reads map[*ast.Ident]int
	// names, when set, is the name each taken `_` is lowered as, by its
	// position: the placeholder scope binds each to its own parameter's type
	// (see lowerPlaceholderBody). Unset, every `_` reads the one `_` binding.
	names []string
	// direct: a `_` it takes sits outside every call argument of its
	// argument, so the lambda takes it whatever those calls take.
	direct bool
}

// newPlaceholderTakes is the placeholderTakes of e, a placeholder lambda's
// argument, before any `_` of it is lowered.
func newPlaceholderTakes(e exprSrc) *placeholderTakes {
	_, direct := placeholderSites(e)
	p := &placeholderTakes{direct: direct}
	visitPlaceholders(e, func(n native.GalaNodeRef) {
		if p.index == nil {
			p.index, p.reads = map[native.GalaNodeRef]int{}, map[*ast.Ident]int{}
		}
		p.index[n] = len(p.index)
	})
	return p
}

// take records ident, the lowering of the `_` primary at, when at is a `_`
// the lambda takes, and reports whether it is.
func (p *placeholderTakes) take(ident *ast.Ident, at srcNode) bool {
	id, ok := firstKidNode(at.node)
	if !ok {
		return false
	}
	if i, ok := p.index[id]; ok {
		p.reads[ident] = i
		if p.names != nil {
			ident.Name = p.names[i]
		}
		return true
	}
	return false
}

// rename renames each taken `_` in body, function literals included, to its
// parameter, and returns the parameters in source order: one per `_` written
// that is read in body, named by fresh. A `_` lowered into body more than
// once reads the one parameter.
func (p *placeholderTakes) rename(body ast.Node, fresh func() string) []string {
	var names []string
	for _, ids := range p.found(body) {
		if len(ids) == 0 {
			continue
		}
		name := fresh()
		for _, id := range ids {
			id.Name = name
		}
		names = append(names, name)
	}
	return names
}

// found is the identifiers in body, function literals included, that read
// each `_` written, by its position.
func (p *placeholderTakes) found(body ast.Node) [][]*ast.Ident {
	if len(p.reads) == 0 {
		return nil
	}
	found := make([][]*ast.Ident, len(p.index))
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok {
			if i, taken := p.reads[id]; taken {
				found[i] = append(found[i], id)
			}
		}
		return true
	})
	return found
}

// taken is the positions of the `_` written that body reads, in order: the
// k-th is the `_` that is the lambda's k-th parameter.
func (p *placeholderTakes) taken(body ast.Node) []int {
	var taken []int
	for i, ids := range p.found(body) {
		if len(ids) > 0 {
			taken = append(taken, i)
		}
	}
	return taken
}

// tryRewriteAsPlaceholderLambda is the L4 entry point called by
// transformArgument. It returns (expr, handled, error):
//
//	handled=false — the expression is not a placeholder lambda candidate;
//	                caller should fall through to ordinary expression
//	                transformation.
//	handled=true  — the expression was successfully rewritten into a lambda;
//	                the caller must use expr verbatim.
//
// Preconditions for a rewrite:
//  1. expectedType is a FuncType
//  2. The expression contains at least one `_` identifier in a
//     non-pattern, non-lambda position
//
// The rewrite binds `_` in a new scope, each `_` typed by the parameter it
// stands for, so ordinary expression transformation succeeds, then walks the
// produced Go AST and renames each `_` ident to a fresh `__pN`, finally
// wrapping the result in a `*ast.FuncLit` whose parameter list matches the
// expected FuncType.
//
// The literal's result is the expected one when that is known, as for an
// explicit lambda (lowerLambda): declared by slot s (an `any` in it is that
// type, `func(int) any`) or concrete (`func(int) Shape`). Go accepts a
// function literal only of the exact type, so the body's own type
// (`func(int) Square`) would not do. A result not inferred yet takes the
// body's type, and so does one holding a basic type that an untyped constant
// alone may have bound (a slot whose result is not settledResult): there the
// rule is stricter than lowerLambda's (see knownPlaceholderResult).
func (t *galaASTTransformer) tryRewriteAsPlaceholderLambda(
	e exprSrc,
	expectedType transpiler.Type,
	s slot,
) (*ast.FuncLit, bool, error) {
	ft, ok := expectedType.(transpiler.FuncType)
	if !ok {
		return nil, false, nil
	}
	placeholderCount := len(newPlaceholderTakes(e).index)
	if placeholderCount == 0 {
		return nil, false, nil
	}
	if e.node.Ok() {
		t.nativeShape(e.node, "placeholder")
	}

	// Choose the parameter types from the expected FuncType. A placeholder it
	// leaves untyped is bound to `any` only for lowering the body; it is
	// rejected below once the placeholders that survived are known.
	paramTypes := make([]transpiler.Type, placeholderCount)
	for i := 0; i < placeholderCount; i++ {
		if i < len(ft.Params) && ft.Params[i] != nil && !ft.Params[i].IsNil() {
			// The body sees the type a boundary marker marks.
			paramTypes[i], _ = transpiler.UnwrapSendable(ft.Params[i])
			// A variadic slot's `...T` parameter is a slice of T in the body.
			if ft.IsVariadicParam(i) {
				paramTypes[i] = transpiler.ArrayType{Elem: paramTypes[i]}
			}
		} else {
			paramTypes[i] = transpiler.BasicType{Name: "any"}
		}
	}

	// Lower the body in a scope binding `_` to the placeholder's parameter
	// type, so the normal expression transformation resolves the identifier
	// AND applies the same type-directed rewrites the explicit lambda path
	// uses — most importantly the Immutable field auto-unwrap (`.Field` ->
	// `.Field.Get()`), which a `_` bound to `any` would skip.
	//
	// When every placeholder maps to the same parameter type, all of them
	// share the one `_` binding of that type. When they differ (FoldLeft's
	// `func(U, T) U` in `rs.FoldLeft(0, _ + _.Lo)`), each `_` reads the type
	// of its own parameter instead (lowerPlaceholderBody).
	//
	// The count is of the `_` written, some of which may not be this lambda's
	// parameters: one a nested call whose own slot takes a function takes
	// (`if (_.Lo > 1) xs.Map(_ * 2).Size() else 0`), or a discard. A count
	// past the expected function's parameters is such a `_` (or is rejected
	// below), so it does not widen the type.
	typed := paramTypes[:min(placeholderCount, len(ft.Params))]
	scopeType := placeholderScopeType(typed)
	// A callback with no results, or a known one, never writes the body's
	// type, so it is not inferred: inferring spells it, which fails
	// (GALA-E0143) for a type the generated Go may not name, as the explicit
	// lambda path does not. A Go callback of several results takes the body's
	// one value (a Try, a Tuple) spread over them, so it needs that value's type.
	knownResult := len(ft.Results) == 1 && t.knownPlaceholderResult(s, ft.Results[0])
	want := placeholderResult{infer: len(ft.Results) > 0 && !knownResult}
	if knownResult {
		want.known = ft.Results[0]
	}
	mixed := scopeType.IsAny() && slices.ContainsFunc(typed, func(p transpiler.Type) bool { return !p.IsAny() })
	lowerBody := func(want placeholderResult) (ast.Expr, ast.Expr, *placeholderTakes, error) {
		if mixed {
			return t.lowerMixedPlaceholderBody(e, scopeType, paramTypes, len(ft.Params), want)
		}
		return t.lowerPlaceholderBody(e, scopeType, nil, want)
	}
	// A body of untyped constants alone (`if (_ > 0) 1 else 0`) has no type
	// of its own: its constants take the result the slot gives, though only
	// a constant bound it (constBoundResult), as a constant argument filling
	// the same type parameter does. Go then infers the call from the
	// literal's written result, as from that argument. Constants of a wider
	// kind, or that do not fit it (GALA-E0091), keep the body its own type.
	// A discarded lowering is undone whole, as a trial's is (trialArgType).
	constBound := want.infer && len(ft.Results) == 1 && t.constBoundResult(s, ft.Results[0])
	var undo func()
	if constBound {
		trial, restore, temps := t.snapshotTrialLowering(), t.captureScopedState(), t.tempVarCount
		undo = func() {
			trial()
			restore()
			t.tempVarCount = temps
		}
	}
	body, bodyResultType, takes, err := lowerBody(want)
	if err != nil {
		return nil, false, err
	}
	if constBound && t.yieldsOnlyUntypedConsts(body) && t.takesSlotConstResult(t.astTypeToTranspilerType(bodyResultType), ft.Results[0]) {
		undo()
		if constBody, _, constTakes, constErr := lowerBody(placeholderResult{known: ft.Results[0]}); constErr == nil {
			body, bodyResultType, takes, knownResult = constBody, nil, constTakes, true
		} else {
			undo()
			if body, bodyResultType, takes, err = lowerBody(want); err != nil {
				return nil, false, err
			}
		}
	}
	line, col := e.at().start()

	// Rename each `_` the lambda took to its parameter, one parameter per
	// `_` written, left to right. The lowered body may hold function
	// literals of its own (an if, a match or a block lowers to one), so a
	// taken `_` is found wherever it ended up; a Go blank the lowering wrote
	// itself (`_ = subject`) is not one taken, and stays.
	paramCounter := -1
	paramNames := takes.rename(body, func() string { return t.freshTempName("__p", &paramCounter) })
	if takes.names != nil && hasPlaceholderName(body) {
		return nil, false, semanticErrorAtStart(e.at(),
			"internal error: a placeholder `_` was copied where it could not be renamed to its parameter")
	}

	if len(paramNames) == 0 {
		// Lexical scan found `_` tokens but none survived transformation
		// (they were in dead or comment positions). Fall through to ordinary
		// transformation.
		return nil, false, nil
	}

	// A placeholder takes its type from the expected function type exactly as
	// an unannotated lambda parameter does (lowerLambda):
	// one the type has no parameter for, or whose parameter has no type (a
	// type parameter only the callback could bind, masked out) or one that
	// could not be resolved, is GALA-E0033, never `any`.
	for i := range paramNames {
		if len(paramNames) != len(ft.Params) {
			// Too few is an error as too many is: a Go function literal takes
			// exactly the parameters of the type it is passed as. A `_` a
			// nested call takes is that call's (`_ + ys.Map(_ * 2).Size()`).
			return nil, false, galaerr.NewCodedSemanticError(galaerr.CodeUntypedLambdaParam, line, col,
				fmt.Sprintf("placeholder lambda has %d parameters where a function of %d is expected", len(paramNames), len(ft.Params)),
				fmt.Sprintf("use %d placeholders, or a lambda", len(ft.Params)))
		}
		if p := ft.Params[i]; p == nil || p.IsNil() || transpiler.ContainsUnusable(p) {
			return nil, false, galaerr.NewCodedSemanticError(galaerr.CodeUntypedLambdaParam, line, col,
				"placeholder `_` has no type and none can be inferred from context",
				"bind the type parameter it stands for from another argument, write the type arguments explicitly, or use an annotated lambda (e.g. `(x int) => …`)")
		}
	}

	// Build the lambda parameter list.
	fieldList := &ast.FieldList{}
	for i, name := range paramNames {
		typeExpr := t.typeToExpr(paramTypes[i])
		if ft.IsVariadicParam(i) {
			if elem := t.typeToExpr(ft.Params[i]); elem != nil {
				typeExpr = &ast.Ellipsis{Elt: elem}
			}
		}
		if typeExpr == nil {
			typeExpr = ast.NewIdent("any")
		}
		fieldList.List = append(fieldList.List, &ast.Field{
			Names: []*ast.Ident{ast.NewIdent(name)},
			Type:  typeExpr,
		})
	}

	// A callback that returns nothing must lower to a result-less func literal.
	// This mirrors the explicit lambda path, where an expected FuncType with no
	// results is signalled by the ExpectedVoid sentinel and produces
	// `func(x T) { body }`. Go has no `void` type, so neither the expected
	// result nor a VoidType inferred from the body may be emitted as a result.
	expectsVoid := len(ft.Results) == 0 || isVoidTypeIdent(bodyResultType)

	// Build the result type. A known result is written as expected (see the
	// doc comment). Otherwise prefer the concrete type inferred from the
	// body — this matches the explicit lambda path and avoids widening a
	// resolvable result (e.g. `string`) to the `any` of a type parameter not
	// inferred yet. Fall back to the expected FuncType's result only when the
	// body type could not be resolved concretely.
	var resultField *ast.FieldList
	switch {
	case expectsVoid:
		// No results: the func literal returns nothing.
	case knownResult:
		resultField = t.resultFieldList(ft.Results)
	case !isAnyTypeExpr(bodyResultType):
		resultField = &ast.FieldList{
			List: []*ast.Field{{Type: bodyResultType}},
		}
	case len(ft.Results) > 0 && !ft.Results[0].IsNil():
		resultField = &ast.FieldList{
			List: []*ast.Field{{Type: t.typeToExpr(ft.Results[0])}},
		}
	case bodyResultType != nil:
		resultField = &ast.FieldList{
			List: []*ast.Field{{Type: bodyResultType}},
		}
	}

	// A result-less literal evaluates the body for its side effects: `return
	// body` is invalid Go when the literal declares no results (and when the
	// body itself yields no value). Only a call may stand alone as a statement.
	var bodyStmt ast.Stmt
	if resultField == nil {
		if _, isCall := body.(*ast.CallExpr); isCall {
			// Same contract as the explicit void lambda: silently dropping an
			// error-only return is a bug, not a discard.
			if err := t.checkDiscardedError(body, line, col); err != nil {
				return nil, false, err
			}
			bodyStmt = &ast.ExprStmt{X: body}
		}
	}
	if bodyStmt == nil {
		bodyStmt = t.returnOrDiverge(body)
	}

	funcLit := &ast.FuncLit{
		Type: &ast.FuncType{
			Params:  fieldList,
			Results: resultField,
		},
		Body: &ast.BlockStmt{
			List: []ast.Stmt{bodyStmt},
		},
	}
	return funcLit, true, nil
}

// placeholderNamePrefix starts the name lowerPlaceholderBody gives each taken
// `_` it binds to its own parameter's type, until it is renamed to that
// parameter. No GALA identifier can spell it; it holds no `.`, which would
// make a scope lookup take it for a qualified name.
const placeholderNamePrefix = "_#"

// placeholderResult is what a placeholder lambda's body is lowered for: a
// known result it is lowered against (`Some(Square(_))` for a
// `func(int) Option[Shape]`, as an explicit lambda's body is), or else
// whether its own result type is inferred.
type placeholderResult struct {
	known transpiler.Type
	infer bool
}

// lowerPlaceholderBody lowers e, a placeholder lambda's argument, in a scope
// binding the `_` it takes, and returns the body, the body's result type
// (resolved while the `_` are still bound; nil unless want.infer) and what
// it took. With byPosition
// nil every taken `_` reads the one `_` binding, of type shared; otherwise
// each reads a binding of its own, of byPosition[i] for the i-th `_` written.
func (t *galaASTTransformer) lowerPlaceholderBody(
	e exprSrc,
	shared transpiler.Type,
	byPosition []transpiler.Type,
	want placeholderResult,
) (ast.Expr, ast.Expr, *placeholderTakes, error) {
	takes := newPlaceholderTakes(e)
	t.pushScope()
	defer t.popScope()
	t.currentScope.lambda, t.currentScope.placeholder = true, takes
	t.addVar("_", shared)
	if byPosition != nil {
		// The names shadow nothing; each taken `_` is renamed to its
		// parameter once lowered. Bound without
		// addVar, which would record them as locals for the LSP.
		// Numbered by depth too: a placeholder lambda nested in another's
		// body does not shadow the outer one's names.
		depth := 0
		for s := t.currentScope.parent; s != nil; s = s.parent {
			if s.placeholder != nil {
				depth++
			}
		}
		takes.names = make([]string, len(byPosition))
		for i, typ := range byPosition {
			takes.names[i] = placeholderNamePrefix + strconv.Itoa(depth) + "#" + strconv.Itoa(i)
			t.currentScope.vals[takes.names[i]] = false
			t.currentScope.valTypes[takes.names[i]] = typ
		}
	}
	var body ast.Expr
	var err error
	if want.known != nil {
		body, err = t.lowerAgainst(e, typedSlot(want.known), false)
	} else {
		body, err = t.lowerExpr(e)
	}
	if err != nil {
		return nil, nil, takes, err
	}
	// Resolve the body's concrete result type while `_` is still bound in
	// scope. This mirrors the explicit lambda path, which infers its return
	// type from the body rather than from the expected callback result — the
	// latter is frequently an unresolved `any` (e.g. `Array.Map`'s
	// `func(T) U` where `U` is a free type param). Doing it here keeps
	// `_.Name` producing a `string` result, exactly like `(p) => p.Name`,
	// instead of a widened `any`.
	if !want.infer {
		return body, nil, takes, nil
	}
	return body, t.getExprType(body), takes, nil
}

// hasPlaceholderName reports whether body holds an identifier still named as
// lowerPlaceholderBody names a taken `_`: a copy of one rename could not find.
func hasPlaceholderName(body ast.Node) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && strings.HasPrefix(id.Name, placeholderNamePrefix) {
			found = true
		}
		return !found
	})
	return found
}

// lowerMixedPlaceholderBody is lowerPlaceholderBody for a placeholder lambda
// whose params parameters, typed paramTypes by the `_` written, differ in
// type: each `_` it takes reads its own parameter's type.
//
// The k-th parameter is the k-th `_` the lambda takes, which is the k-th `_`
// written unless a nested call took one before it (`_ + xs.Map(_ *
// 2).Size() + _.Lo`), and what a nested call takes may depend on the type of
// the `_` it is called on (`_.Items.Map(_.Lo)`). So each choice of params of
// the `_` written is tried, in order, the `_` left to right first: lowered
// with the chosen `_` typed by their parameters, the first whose lowering
// takes exactly them is the body. With none, every `_` is lowered as reading
// one binding of type shared, as when the types agree: one that takes other
// than params `_` is rejected for its arity (unless it takes more, and the
// `_` left to right failed: that error is reported), and otherwise the
// lowering by the `_` it takes is the program's, an error of it reported.
func (t *galaASTTransformer) lowerMixedPlaceholderBody(
	e exprSrc,
	shared transpiler.Type,
	paramTypes []transpiler.Type,
	params int,
	want placeholderResult,
) (ast.Expr, ast.Expr, *placeholderTakes, error) {
	// A parameter type not yet resolved throughout (a type parameter
	// nothing has bound) types its `_` as `any`, as it would one shared
	// binding; one that is taken is GALA-E0033 below.
	paramTypes = slices.Clone(paramTypes)
	for i, typ := range paramTypes {
		if transpiler.ContainsUnusable(typ) {
			paramTypes[i] = transpiler.BasicType{Name: "any"}
		}
	}
	undo := t.snapshotTrialLowering()
	lowerTaking := func(taken []int) (ast.Expr, ast.Expr, *placeholderTakes, error) {
		undo()
		restoreScoped := t.captureScopedState()
		body, result, takes, err := t.lowerPlaceholderBody(e, shared, typesByParameter(paramTypes, taken), want)
		if err != nil {
			restoreScoped()
		}
		return body, result, takes, err
	}
	var firstErr error
	choice := make([]int, params)
	for i := range choice {
		choice[i] = i
	}
	// Each try lowers the placeholder lambdas nested in the body again, with
	// their own tries, so a nested one tries fewer.
	limit := maxPlaceholderChoices
	for s := t.currentScope; s != nil; s = s.parent {
		if s.placeholder != nil {
			limit = max(limit/4, minPlaceholderChoices)
		}
	}
	for tries := 0; params <= len(paramTypes) && tries < limit; tries++ {
		body, result, takes, err := lowerTaking(choice)
		if err == nil && slices.Equal(takes.taken(body), choice) {
			return body, result, takes, nil
		}
		if tries == 0 {
			firstErr = err
		}
		if !nextChoice(choice, len(paramTypes)) {
			break
		}
	}
	undo()
	restoreScoped := t.captureScopedState()
	body, result, takes, err := t.lowerPlaceholderBody(e, shared, nil, want)
	if err != nil {
		restoreScoped()
		if firstErr != nil {
			return nil, nil, nil, firstErr
		}
		return nil, nil, nil, err
	}
	taken := takes.taken(body)
	if len(taken) > params && firstErr != nil {
		// Typed `any`, a `_` hid the function slot of a nested call made on
		// it, which left its `_` to this lambda: the error of the `_` left
		// to right is the program's.
		return nil, nil, nil, firstErr
	}
	if len(taken) != params {
		return body, result, takes, nil
	}
	body, result, takes, err = lowerTaking(taken)
	if err != nil {
		return nil, nil, nil, err
	}
	if slices.Equal(takes.taken(body), taken) {
		// A choice past those tried.
		return body, result, takes, nil
	}
	line, col := e.at().start()
	return nil, nil, nil, galaerr.NewCodedSemanticError(galaerr.CodeUntypedLambdaParam, line, col,
		"cannot tell which parameter each placeholder `_` stands for",
		"use a lambda with named parameters")
}

// maxPlaceholderChoices bounds the choices of `_` lowerMixedPlaceholderBody
// tries, divided by 4 for each placeholder lambda it is nested in, down to
// minPlaceholderChoices: each try lowers the nested ones again with their
// own. A body with that many has a lambda with named parameters to spare.
const (
	maxPlaceholderChoices = 32
	minPlaceholderChoices = 4
)

// nextChoice advances choice, an increasing choice of len(choice) of 0..n-1,
// to the next in lexicographic order, and reports whether there is one.
func nextChoice(choice []int, n int) bool {
	k := len(choice)
	for i := k - 1; i >= 0; i-- {
		if choice[i] < n-k+i {
			choice[i]++
			for j := i + 1; j < k; j++ {
				choice[j] = choice[j-1] + 1
			}
			return true
		}
	}
	return false
}

// snapshotTrialLowering records what lowering a placeholder lambda's body
// adds to the file, and returns what puts it back: a lowering discarded for
// typing a `_` by another parameter than its own leaves neither the types it
// could not resolve, warned about or counted as mixed operands, which are no
// gap of the program, nor the editor hints it recorded, nor the dot imports
// only it used, nor the local vars only it declared. Other imports it added are dropped with the file's unused
// ones (PruneUnused), and the helpers it declared are kept with theirs.
func (t *galaASTTransformer) snapshotTrialLowering() func() {
	unresolved, warnings, hints := len(t.unresolvedTypes), len(t.inferenceWarnings), len(t.lspLambdaParamHints)
	mismatches, mismatchTypes := t.operandMismatches, len(t.mismatchTypes)
	usedDot, mutable := maps.Clone(t.importManager.usedDotImports), maps.Clone(t.mutableVars)
	goCtor, untypable := t.goCtor, t.goCtor != nil && t.goCtor.untypable
	return func() {
		// What a Go constructor's default noted is its own lowering's.
		if goCtor != nil {
			goCtor.untypable = untypable
		}
		// A copy each time: the lowering after a restore writes to the map.
		t.unresolvedTypes = t.unresolvedTypes[:unresolved]
		t.inferenceWarnings = t.inferenceWarnings[:warnings]
		t.lspLambdaParamHints = t.lspLambdaParamHints[:hints]
		t.operandMismatches = mismatches
		if len(t.mismatchTypes) > mismatchTypes {
			t.mismatchTypes = t.mismatchTypes[:mismatchTypes]
		}
		t.importManager.usedDotImports, t.mutableVars = maps.Clone(usedDot), maps.Clone(mutable)
	}
}

// typesByParameter is the type each `_` written reads when the lambda took
// those at taken: the k-th taken reads paramTypes[k], the type of the k-th
// parameter; one it did not take reads `any`.
func typesByParameter(paramTypes []transpiler.Type, taken []int) []transpiler.Type {
	types := make([]transpiler.Type, len(paramTypes))
	for i := range types {
		types[i] = transpiler.BasicType{Name: "any"}
	}
	for k, i := range taken {
		types[i] = paramTypes[k]
	}
	return types
}

// isAnyTypeExpr reports whether a Go type expression is the untyped `any`
// placeholder that getExprType emits when it cannot resolve a concrete type.
// Used to decide whether a placeholder-lambda's body yielded a usable result
// type or whether we should fall back to the expected callback result type.
func isAnyTypeExpr(e ast.Expr) bool {
	if e == nil {
		return true
	}
	if id, ok := e.(*ast.Ident); ok {
		return id.Name == "any"
	}
	if _, ok := e.(*ast.InterfaceType); ok {
		return true
	}
	return false
}

// placeholderScopeType picks the type of the one `_` binding every
// placeholder of a placeholder-lambda body shares. When every placeholder
// maps to the same (non-nil) parameter type we return it — this is the common
// single-placeholder case (`_.Field`, `_.Method()`) and the homogeneous
// multi-placeholder case (`_ + _`). Otherwise we return `any`, and each
// placeholder whose parameter has a type is bound by its own
// (tryRewriteAsPlaceholderLambda). Binding the concrete type is
// what lets resolveFieldAccess apply the Immutable field auto-unwrap, keeping
// `_.Field` identical to `(p) => p.Field`.
func placeholderScopeType(paramTypes []transpiler.Type) transpiler.Type {
	anyType := transpiler.BasicType{Name: "any"}
	if len(paramTypes) == 0 {
		return anyType
	}
	first := paramTypes[0]
	if first == nil || first.IsNil() || first.IsAny() {
		return anyType
	}
	firstName := first.String()
	for _, pt := range paramTypes[1:] {
		if pt == nil || pt.IsNil() || pt.String() != firstName {
			return anyType
		}
	}
	return first
}

// isGenericMethodName checks if a method is marked as generic for a given type name
// isGenericMethodName, isGenericMethodWithImports, isMethodGenericViaTypeMeta moved to calls.go

// plainReturn is the promoteTrailingValue hook for a block whose returns need
// no further marking. Match arm bodies pass markSynthesizedArmReturn instead,
// so a void arm can have the synthesized returns stripped again.
func plainReturn(ret *ast.ReturnStmt) ast.Stmt { return ret }

// promoteTrailingValue returns blk with its trailing expression rewritten into
// a return built by mkReturn, so the block can stand as the value of an
// enclosing value-producing context. A block already ending in a return is
// returned unchanged; a trailing if/else chain carries the value in its
// branches and recurses through promoteIfBranchValues.
//
// It reports ok=false when the trailing statement produces no value — a void
// call, a void IIFE (a statement-position match whose every arm is void), or
// any other statement kind — leaving the block as written.
func (t *galaASTTransformer) promoteTrailingValue(blk *ast.BlockStmt, mkReturn func(*ast.ReturnStmt) ast.Stmt) (*ast.BlockStmt, bool) {
	if blk == nil || len(blk.List) == 0 {
		return nil, false
	}
	switch last := blk.List[len(blk.List)-1].(type) {
	case *ast.ReturnStmt:
		// A bare `return` carries no value, so the branch cannot supply the
		// chain's result type.
		return blk, len(last.Results) > 0
	case *ast.ExprStmt:
		// A no-return call such as `Panic(...)` never falls through, so the
		// branch needs no value and is left as written — `if c { return x }
		// else { panic(...) }` is what Go wants here. `return panic(...)` is
		// not a Go expression.
		if t.isNoReturnCallExpr(last.X) {
			return blk, true
		}
		// A void IIFE (a statement-position match whose every arm is void)
		// produces nothing and does not diverge, so the chain has no value.
		if isVoidIIFE(last.X) {
			return nil, false
		}
		// Nor does a void call such as `Println(...)`: `return Println(...)`
		// is not Go.
		if _, void := t.getExprTypeName(last.X).(transpiler.VoidType); void {
			return nil, false
		}
		return replaceLastStmt(blk, mkReturn(&ast.ReturnStmt{Results: []ast.Expr{last.X}})), true
	case *ast.IfStmt:
		promoted, ok := t.promoteIfBranchValues(last, mkReturn)
		if !ok {
			return nil, false
		}
		return replaceLastStmt(blk, promoted), true
	}
	return nil, false
}

// promoteIfBranchValues rewrites the trailing expression of every branch in an
// if/else chain into a return, letting the chain stand as the value of an
// enclosing value-producing context. GALA's `statement` rule lists ifStatement
// before simpleStatement, so a trailing if-expression is parsed as a statement
// and its value is carried by the branches rather than by an IIFE.
//
// It applies only to a complete chain whose every branch ends in a value. An
// `if` with no `else` has a fall-through path that produces nothing, so the
// chain is left as written.
func (t *galaASTTransformer) promoteIfBranchValues(stmt *ast.IfStmt, mkReturn func(*ast.ReturnStmt) ast.Stmt) (*ast.IfStmt, bool) {
	if stmt.Body == nil || stmt.Else == nil {
		return nil, false
	}
	body, ok := t.promoteTrailingValue(stmt.Body, mkReturn)
	if !ok {
		return nil, false
	}
	var elseStmt ast.Stmt
	switch e := stmt.Else.(type) {
	case *ast.BlockStmt:
		promoted, ok := t.promoteTrailingValue(e, mkReturn)
		if !ok {
			return nil, false
		}
		elseStmt = promoted
	case *ast.IfStmt:
		promoted, ok := t.promoteIfBranchValues(e, mkReturn)
		if !ok {
			return nil, false
		}
		elseStmt = promoted
	default:
		return nil, false
	}
	// Copy so a rejected else-branch leaves the original chain untouched; the
	// copy also carries the `if` token position the printer needs.
	promoted := *stmt
	promoted.Body = body
	promoted.Else = elseStmt
	return &promoted, true
}

// firstBranchResult returns the expression the first value-producing branch of
// an if/else chain returns. Callers that record an arm's result type infer it
// from this, since every branch of a promoted chain yields the same type.
//
// It searches past branches that carry no value — one ending in a diverging
// call such as `panic(...)` — so a chain whose first branch aborts still
// reports the type the rest of it produces.
func firstBranchResult(stmt *ast.IfStmt) ast.Expr {
	if result := blockResult(stmt.Body); result != nil {
		return result
	}
	switch e := stmt.Else.(type) {
	case *ast.BlockStmt:
		return blockResult(e)
	case *ast.IfStmt:
		return firstBranchResult(e)
	}
	return nil
}

func blockResult(blk *ast.BlockStmt) ast.Expr {
	if blk == nil || len(blk.List) == 0 {
		return nil
	}
	switch last := blk.List[len(blk.List)-1].(type) {
	case *ast.ReturnStmt:
		if len(last.Results) > 0 {
			return last.Results[0]
		}
	case *ast.IfStmt:
		return firstBranchResult(last)
	}
	return nil
}

// replaceLastStmt returns a copy of blk with its final statement swapped. The
// copy is what lets a rejected branch leave the original block untouched.
func replaceLastStmt(blk *ast.BlockStmt, stmt ast.Stmt) *ast.BlockStmt {
	list := make([]ast.Stmt, len(blk.List))
	copy(list, blk.List)
	list[len(list)-1] = stmt
	return &ast.BlockStmt{Lbrace: blk.Lbrace, List: list, Rbrace: blk.Rbrace}
}

// returnsValue reports whether body holds a `return` with a value, outside
// any nested function literal.
func returnsValue(body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			found = found || len(n.Results) > 0
		}
		return !found
	})
	return found
}
