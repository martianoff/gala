package transformer

import (
	"go/ast"
	"maps"
	"slices"

	"martianoff/gala/internal/transpiler"
)

// The order a generic call's arguments are lowered in
//
// An argument may need a type parameter only one of the call's lambdas binds:
// `convert(5, (n) => n * 7, (n) => n + 1)` with `g func(B) B, f func(A) B`
// types the first lambda's n by the second one's result. Arguments are lowered
// in the order they are written, except that such a lambda is lowered just
// before the argument that needs it. Each is lowered once, and what a lambda
// lowered to binds the type parameters still open for the arguments after it.
// The call still evaluates its arguments in written order (call_order.go).

// lambdaOrder is what a generic call's arguments need of one another. The zero
// lambdaOrder orders nothing.
type lambdaOrder struct {
	t *galaASTTransformer
	// args are the call's arguments by position; each fills
	// params[args[i].slot], as declared.
	args     []callArg
	params   []transpiler.Type
	variadic bool
	// open is the type parameters nothing binds yet.
	open func() []string
}

// newLambdaOrder is the lambdaOrder of n arguments, args being those written
// (callArg.slot is their position, a parameter left to its default has none).
// It is zero when no argument is a lambda or placeholder lambda.
func (t *galaASTTransformer) newLambdaOrder(args []callArg, n int, params []transpiler.Type, variadic bool, open func() []string) lambdaOrder {
	o := lambdaOrder{t: t, args: make([]callArg, n), params: params, variadic: variadic, open: open}
	for i := range o.args {
		o.args[i].slot = -1
	}
	lambdas := false
	for _, a := range args {
		if !a.lambda.ok() {
			a.lambda = t.lambdaIn(a.expr)
		}
		o.args[a.slot] = a
		lambdas = lambdas || t.takesLambda(a, o.param(a.slot))
	}
	if !lambdas || len(args) < 2 {
		return lambdaOrder{}
	}
	return o
}

// callLambdaOrder is the lambdaOrder of args, the arguments of the generic
// function, or of the construction of a generic struct or sealed case, callCtx
// describes. It reads callCtx's bindings as they stand.
func (t *galaASTTransformer) callLambdaOrder(args argsSrc, callCtx *functionCallContext) lambdaOrder {
	if len(args.list) < 2 {
		return lambdaOrder{}
	}
	var names []string
	o := lambdaOrder{t: t}
	switch fm := callCtx.funcMeta; {
	case fm != nil:
		names, o.params, o.variadic = fm.ParamNames, fm.ParamTypes, fm.Variadic
		o.open = func() []string {
			return slices.DeleteFunc(slices.Clone(fm.TypeParams), func(tp string) bool {
				typ, bound := callCtx.inferredTypeSubst[tp]
				return bound && !(callCtx.placeholderTypeParams[tp] && typ.IsAny())
			})
		}
	case callCtx.literalField():
		names, o.params, o.open = callCtx.structFieldNames, callCtx.structFieldDeclared, callCtx.unboundStructTypeParams
	case callCtx.applyMethodMeta != nil && callCtx.variant != nil:
		mm := callCtx.applyMethodMeta
		names, o.params, o.variadic, o.open = mm.ParamNames, mm.ParamTypes, mm.Variadic, callCtx.unboundStructTypeParams
	default:
		return lambdaOrder{}
	}
	if len(o.open()) == 0 {
		return lambdaOrder{}
	}
	o.args = t.callArgs(args, names)
	if len(o.args) != len(args.list) || !slices.ContainsFunc(o.args, func(a callArg) bool { return t.takesLambda(a, o.paramOf(a)) }) {
		return lambdaOrder{}
	}
	return o
}

// param is the declared type of the parameter argument i fills, nil for none.
func (o lambdaOrder) param(i int) transpiler.Type { return o.paramOf(o.args[i]) }

func (o lambdaOrder) paramOf(a callArg) transpiler.Type {
	if pi := paramIndex(a.slot, o.params, o.variadic); pi >= 0 {
		return o.params[pi]
	}
	return nil
}

// before is the argument to lower before argument i, or -1: a lambda not done
// yet that binds an open type parameter i needs, and itself needs none, or
// first one that gives it what it needs.
func (o lambdaOrder) before(i int, done func(int) bool) int {
	if o.open == nil {
		return -1
	}
	open := o.open()
	if len(open) == 0 {
		return -1
	}
	return o.giver(i, open, done, map[int]bool{})
}

func (o lambdaOrder) giver(i int, open []string, done func(int) bool, visiting map[int]bool) int {
	visiting[i] = true
	needs := o.needs(i, open)
	if len(needs) == 0 {
		return -1
	}
	for j := range o.args {
		if visiting[j] || done(j) || !o.gives(j, needs) {
			continue
		}
		if k := o.giver(j, open, done, visiting); k >= 0 {
			return k
		}
		if len(o.needs(j, open)) == 0 {
			return j
		}
	}
	return -1
}

// needs is those of open argument i takes a type from its parameter by.
func (o lambdaOrder) needs(i int, open []string) []string {
	if param := o.param(i); param != nil {
		needed := make(map[string]bool)
		o.t.neededTypeParams(o.args[i], param, open, needed)
		return slices.Sorted(maps.Keys(needed))
	}
	return nil
}

// neededTypeParams adds to needed those of open that type a, an argument
// filling a parameter of type declared: those of the parameters a lambda
// writes no type for, or a placeholder lambda takes, and of a lambda it
// returns, and any the parameter of another value names.
func (t *galaASTTransformer) neededTypeParams(a callArg, declared transpiler.Type, open []string, needed map[string]bool) {
	declared, _ = transpiler.UnwrapSendable(declared)
	ft := t.resolveTranspilerTypeAsFuncType(declared)
	switch {
	case a.spread:
	case a.lambda.ok() && ft != nil:
		for i, p := range a.lambda.params() {
			if !p.typ.ok() && i < len(ft.Params) {
				t.collectReferencedParams(ft.Params[i], open, needed)
			}
		}
		if body := a.lambda.expression(); body.ok() && len(ft.Results) == 1 && !a.lambda.resultType().ok() {
			if inner := t.lambdaIn(body); inner.ok() {
				t.neededTypeParams(callArg{lambda: inner}, ft.Results[0], open, needed)
			}
		}
	case a.lambda.ok():
		// One filling a bare type parameter is its value.
		if !writesParamTypes(a.lambda) {
			t.collectReferencedParams(declared, open, needed)
		}
	case t.isPlaceholderLambdaArg(a.expr, declared):
		for _, p := range ft.Params {
			t.collectReferencedParams(p, open, needed)
		}
	default:
		t.collectReferencedParams(declared, open, needed)
	}
}

// gives reports whether argument j is a lambda or placeholder lambda that
// binds one of tps: by its result, a parameter type it writes, or, where it
// fills a bare type parameter, its own type.
func (o lambdaOrder) gives(j int, tps []string) bool {
	a, declared := o.args[j], o.param(j)
	if declared == nil || !o.t.takesLambda(a, declared) {
		return false
	}
	declared, _ = transpiler.UnwrapSendable(declared)
	ft := o.t.resolveTranspilerTypeAsFuncType(declared)
	if ft == nil {
		return writesParamTypes(a.lambda) && slices.Contains(tps, declared.String())
	}
	if funcTypeParamsMentionTypeParams(ft.Results, tps) {
		return true
	}
	if a.lambda.ok() {
		for i, p := range a.lambda.params() {
			if p.typ.ok() && i < len(ft.Params) && typeMentionsTypeParam(ft.Params[i], tps) {
				return true
			}
		}
	}
	return false
}

// takesLambda reports whether a, an argument filling a parameter of type
// declared, is a lambda or a placeholder lambda.
func (t *galaASTTransformer) takesLambda(a callArg, declared transpiler.Type) bool {
	if a.spread || declared == nil {
		return false
	}
	declared, _ = transpiler.UnwrapSendable(declared)
	return a.lambda.ok() || t.isPlaceholderLambdaArg(a.expr, declared)
}

// writesParamTypes reports whether l is a lambda with every parameter's type
// written, so it has a type with no slot to give it one.
func writesParamTypes(l lambdaSrc) bool {
	return l.ok() && !slices.ContainsFunc(l.params(), func(p paramDecl) bool { return !p.typ.ok() })
}

// bindFromLoweredLambda binds the type parameters of callCtx's callee still
// open that expr, the lambda or placeholder lambda argument i of o lowered to,
// gives, for the arguments lowered after it (`convert(5, (f) => f + 1, (n) =>
// n * 7)` with `f func(A) B, g func(B) B`). The function literal spells its
// types, so Go infers the same ones. Where nothing bound any type parameter
// yet, only one another argument reads is bound; elsewhere Go's own inference
// is enough.
func (t *galaASTTransformer) bindFromLoweredLambda(callCtx *functionCallContext, o *lambdaOrder, i int, expr ast.Expr) {
	if o.open == nil || !t.takesLambda(o.args[i], o.param(i)) {
		return
	}
	open := o.open()
	param, _ := transpiler.UnwrapSendable(o.param(i))
	if !typeMentionsTypeParam(param, open) {
		return
	}
	bound := make(map[string]transpiler.Type)
	t.unifyForInference(param, t.lambdaActualFuncType(expr), open, bound)
	maps.DeleteFunc(bound, func(_ string, typ transpiler.Type) bool { return transpiler.ContainsUnusable(typ) })
	if len(bound) == 0 {
		return
	}
	fm := callCtx.funcMeta
	if fm != nil && callCtx.inferredTypeSubst != nil {
		maps.Copy(callCtx.inferredTypeSubst, bound)
		// Typed now, they are no parameter of a lambda without a type.
		isBound := func(tp string) bool { return bound[tp] != nil }
		callCtx.untypedLambdaTypeParams = slices.DeleteFunc(slices.Clone(callCtx.untypedLambdaTypeParams), isBound)
		callCtx.untypedPlaceholderTypeParams = slices.DeleteFunc(slices.Clone(callCtx.untypedPlaceholderTypeParams), isBound)
		return
	}
	if !o.readElsewhere(i, slices.Collect(maps.Keys(bound)), slices.Contains(open, param.String())) {
		return
	}
	if fm == nil {
		if callCtx.structTypeSubst == nil {
			callCtx.structTypeSubst = typeSubstMap{}
		}
		maps.Copy(callCtx.structTypeSubst, bound)
		if callCtx.applyTypeSubst != nil {
			maps.Copy(callCtx.applyTypeSubst, bound)
		}
		t.rebindCtorFieldSlots(*callCtx, slices.Collect(maps.Keys(bound)))
		return
	}
	// The others are placeholders, as those inferFuncTypeSubstFromArgs
	// leaves; a lambda parameter only they type has no type (GALA-E0033).
	callCtx.inferredTypeSubst = make(typeSubstMap, len(fm.TypeParams))
	callCtx.placeholderTypeParams = make(map[string]bool, len(fm.TypeParams))
	callCtx.typeArgPlaceholders = true
	for _, tp := range fm.TypeParams {
		callCtx.placeholderTypeParams[tp] = true
		if typ, ok := bound[tp]; ok {
			callCtx.inferredTypeSubst[tp] = typ
			continue
		}
		callCtx.inferredTypeSubst[tp] = anyTypeArg
		callCtx.untypedLambdaTypeParams = append(callCtx.untypedLambdaTypeParams, tp)
	}
	callCtx.untypedPlaceholderTypeParams = callCtx.untypedLambdaTypeParams
}

// readElsewhere reports whether an argument other than i needs one of tps
// from its parameter, or, with mentions set, names one in it at all: the body
// of a lambda that writes its own parameter types may read its result's
// (`() => None()`).
func (o lambdaOrder) readElsewhere(i int, tps []string, mentions bool) bool {
	for j := range o.args {
		param := o.param(j)
		if j != i && param != nil && (mentions && typeMentionsTypeParam(param, tps) || len(o.needs(j, tps)) > 0) {
			return true
		}
	}
	return false
}

// trial runs lower, a lowering done only to read a type: nothing it records,
// hoists or numbers stays.
func (t *galaASTTransformer) trial(lower func()) {
	restore := t.captureScopedState()
	undo := t.snapshotTrialLowering()
	temps := t.tempVarCount
	defer func() {
		undo()
		restore()
		t.tempVarCount = temps
	}()
	lower()
}
