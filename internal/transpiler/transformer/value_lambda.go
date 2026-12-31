package transformer

import (
	"errors"
	"go/ast"
	"maps"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// The order a generic call's arguments are lowered in
//
// An argument may need a type parameter only one of the call's lambdas binds:
// `convert(5, (n) => n * 7, (n) => n + 1)` with `g func(B) B, f func(A) B`
// types the first lambda's n by the second one's result. Arguments are lowered
// in the order they are written, except that a lambda one of them needs is
// lowered ahead:
//
//   - first the lambdas that write every parameter's type, which need nothing:
//     what one binds stands over what a lambda without them would;
//   - then, just before the argument that needs it, the lambda that gives it
//     its type, and what that one needs before it.
//
// What a lambda lowered to binds the type parameters still open for the
// arguments after it, with what their constraints determine. One that needs a
// type argument for its result (`() => None()`) waits for another to bind it.
// Every argument is otherwise lowered once, and the call still evaluates its
// arguments in written order (call_order.go).

// lambdaOrder is what a generic call's arguments need of one another. The zero
// lambdaOrder orders nothing.
type lambdaOrder struct {
	t *galaASTTransformer
	// args are the call's arguments by position; each fills
	// params[args[i].slot], as declared.
	args     []callArg
	params   []transpiler.Type
	variadic bool
	// open is the type parameters nothing binds yet, and constraints those of
	// the callee's: binding one may bind what its constraint names.
	open        func() []string
	constraints map[string]transpiler.Type
	// skip reports the arguments lowered elsewhere (may be nil).
	skip func(int) bool
	// early holds the arguments lowered ahead of their turn, and waits those
	// whose lowering found no type argument for their result.
	early map[int]ast.Expr
	waits map[int]waitingArg
}

// waitingArg is why an argument waits: the error its lowering gave with open
// type parameters nothing bound.
type waitingArg struct {
	open int
	err  error
}

// reset drops the arguments lowered ahead of their turn but those of early,
// and of these a lambda over one of rebound, type parameters bound anew.
func (o *lambdaOrder) reset(early map[int]ast.Expr, rebound []string) {
	o.early, o.waits = maps.Clone(early), nil
	for j, expr := range o.early {
		if !typeMentionsTypeParam(o.param(j), rebound) {
			continue
		}
		delete(o.early, j)
		if frame := o.t.topCallFrame(); frame != nil {
			frame.args = slices.DeleteFunc(slices.Clone(frame.args), func(a frameArg) bool { return a.expr == expr })
		}
	}
}

// reorders reports whether lowering argument i may lower another first.
func (o *lambdaOrder) reorders(i int) bool {
	return o.open != nil && (o.before(i) >= 0 || o.mayWait(i))
}

// lower is argument i lowered by lowerOne, after the lambdas it needs
// (before), or as it was lowered ahead of its turn. lowerOne(j) lowers argument
// j as the bindings stand and adds those it makes.
func (o *lambdaOrder) lower(i int, lowerOne func(int) (ast.Expr, error)) (ast.Expr, error) {
	if o.open == nil {
		return lowerOne(i)
	}
	if expr, ok := o.early[i]; ok {
		return expr, nil
	}
	if err := o.lowerAhead(i, lowerOne); err != nil {
		return nil, err
	}
	if !o.mayWait(i) {
		expr, err := lowerOne(i)
		return expr, o.waitedFor(i, err)
	}
	expr, err := o.attempt(i, lowerOne)
	if o.isWaiting(i) && o.before(i) >= 0 {
		if err := o.lowerAhead(i, lowerOne); err != nil {
			return nil, err
		}
		return lowerOne(i)
	}
	return expr, o.waitedFor(i, err)
}

// isWaiting reports whether argument i was lowered and found no type argument.
func (o *lambdaOrder) isWaiting(i int) bool {
	_, waits := o.waits[i]
	return waits
}

// waitedFor is err, the error lowering argument i gave, or, where err is for
// want of a type a lambda still waiting would give, what that one's lowering
// reported.
func (o *lambdaOrder) waitedFor(i int, err error) error {
	var se *galaerr.SemanticError
	if !errors.As(err, &se) || se.Code != galaerr.CodeUntypedLambdaParam && !isUninferredTypeArgError(err) {
		return err
	}
	needs := o.needs(i, o.open())
	for j := range o.args {
		if w, waits := o.waits[j]; waits && j > i && len(needs) > 0 && o.gives(j, needs) {
			return w.err
		}
	}
	return err
}

// lowerAhead lowers the lambdas to lower before argument i.
func (o *lambdaOrder) lowerAhead(i int, lowerOne func(int) (ast.Expr, error)) error {
	for j := o.before(i); j >= 0; j = o.before(i) {
		expr, err := o.attempt(j, lowerOne)
		switch {
		case err == nil:
			if o.early == nil {
				o.early = make(map[int]ast.Expr)
			}
			o.early[j] = expr
		case !o.isWaiting(j):
			return err
		}
	}
	return nil
}

// attempt is lowerOne(i). An argument that fails for want of a type argument
// (isUninferredTypeArgError) is noted in waits, and leaves nothing behind.
func (o *lambdaOrder) attempt(i int, lowerOne func(int) (ast.Expr, error)) (ast.Expr, error) {
	restore, open := o.t.trialCheckpoint(), len(o.open())
	expr, err := lowerOne(i)
	if err != nil && isUninferredTypeArgError(err) {
		restore()
		if o.waits == nil {
			o.waits = make(map[int]waitingArg)
		}
		o.waits[i] = waitingArg{open: open, err: err}
	}
	return expr, err
}

// mayWait reports whether argument i is a lambda whose result an open type
// parameter types, so that lowering it may want one another lambda binds.
func (o *lambdaOrder) mayWait(i int) bool {
	a, param := o.args[i], o.param(i)
	if param == nil || !a.lambda.ok() || o.isWaiting(i) {
		return false
	}
	param, _ = transpiler.UnwrapSendable(param)
	ft := o.t.resolveTranspilerTypeAsFuncType(param)
	return ft != nil && funcTypeParamsMentionTypeParams(ft.Results, o.open())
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
		names, o.params, o.variadic, o.constraints = fm.ParamNames, fm.ParamTypes, fm.Variadic, fm.TypeParamConstraints
		o.open = func() []string {
			return openPlaceholders(fm.TypeParams, callCtx.inferredTypeSubst, callCtx.placeholderTypeParams)
		}
	case callCtx.literalField():
		names, o.params, o.open = callCtx.structFieldNames, callCtx.structFieldDeclared, callCtx.unboundStructTypeParams
	case callCtx.applyMethodMeta != nil && callCtx.variant != nil:
		mm := callCtx.applyMethodMeta
		names, o.params, o.variadic, o.open = mm.ParamNames, mm.ParamTypes, mm.Variadic, callCtx.unboundStructTypeParams
	case callCtx.applyMethodMeta != nil && callCtx.applyPlaceholders != nil:
		mm := callCtx.applyMethodMeta
		names, o.params, o.variadic = mm.ParamNames, mm.ParamTypes, mm.Variadic
		o.open = func() []string {
			return openPlaceholders(callCtx.applyTypeParams, callCtx.applyTypeSubst, callCtx.applyPlaceholders)
		}
	default:
		return lambdaOrder{}
	}
	if len(o.open()) == 0 {
		return lambdaOrder{}
	}
	if callCtx.funcMeta == nil {
		o.constraints = callCtx.typeParamConstraints
	}
	o.args = t.callArgs(args, names)
	if len(o.args) != len(args.list) || !slices.ContainsFunc(o.args, func(a callArg) bool { return t.takesLambda(a, o.paramOf(a)) }) {
		return lambdaOrder{}
	}
	return o
}

// openPlaceholders is those of typeParams subst leaves out, or fills with the
// `any` of one of placeholders.
func openPlaceholders(typeParams []string, subst typeSubstMap, placeholders map[string]bool) []string {
	return slices.DeleteFunc(slices.Clone(typeParams), func(tp string) bool {
		typ, bound := subst[tp]
		return bound && !(placeholders[tp] && typ.IsAny())
	})
}

// param is the declared type of the parameter argument i fills, nil for none.
func (o *lambdaOrder) param(i int) transpiler.Type { return o.paramOf(o.args[i]) }

func (o *lambdaOrder) paramOf(a callArg) transpiler.Type {
	if pi := paramIndex(a.slot, o.params, o.variadic); pi >= 0 {
		return o.params[pi]
	}
	return nil
}

// before is the lambda to lower before argument i, or -1.
func (o *lambdaOrder) before(i int) int {
	if o.open == nil {
		return -1
	}
	open := o.open()
	if len(open) == 0 {
		return -1
	}
	done := func(j int) bool {
		_, isEarly := o.early[j]
		// One that waits is tried again once more is bound.
		w, waits := o.waits[j]
		return j < i || isEarly || waits && w.open == len(open) || o.skip != nil && o.skip(j)
	}
	if !writesParamTypes(o.args[i].lambda) || o.isWaiting(i) {
		for j := range o.args {
			if j != i && !done(j) && writesParamTypes(o.args[j].lambda) && len(o.needs(j, open)) == 0 && o.givesAnother(j, open) {
				return j
			}
		}
	}
	return o.giver(i, open, done, map[int]bool{})
}

// givesAnother reports whether argument j binds a type parameter of open that
// types another's own parameters, or fills a bare one another's parameter
// names. A value, or a lambda returning one, takes what it needs in its turn.
func (o *lambdaOrder) givesAnother(j int, open []string) bool {
	if o.param(j) == nil {
		return false
	}
	bare, _ := transpiler.UnwrapSendable(o.param(j))
	isBare := slices.Contains(open, bare.String())
	for k := range o.args {
		param := o.param(k)
		if k == j || param == nil {
			continue
		}
		if isBare && typeMentionsTypeParam(param, []string{bare.String()}) {
			return true
		}
		needed := make(map[string]bool)
		o.t.untypedParamTypeParams(o.args[k], param, open, needed)
		if len(needed) > 0 && o.gives(j, slices.Collect(maps.Keys(needed))) {
			return true
		}
	}
	return false
}

// giver is the lambda to lower for what argument i needs: one not done that
// binds it and itself needs none of open, or first one that gives it what it
// needs. -1 for none.
func (o *lambdaOrder) giver(i int, open []string, done func(int) bool, visiting map[int]bool) int {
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
func (o *lambdaOrder) needs(i int, open []string) []string {
	if param := o.param(i); param != nil {
		needed := make(map[string]bool)
		o.t.neededTypeParams(o.args[i], param, open, needed)
		if o.isWaiting(i) {
			o.t.collectReferencedParams(param, open, needed)
		}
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
	t.untypedParamTypeParams(a, declared, open, needed)
	switch {
	case a.spread:
	case a.lambda.ok() && ft != nil:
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
	default:
		t.collectReferencedParams(declared, open, needed)
	}
}

// untypedParamTypeParams adds to needed those of open that type a parameter
// a, a lambda filling a parameter of type declared, writes no type for, or one
// a placeholder lambda there takes.
func (t *galaASTTransformer) untypedParamTypeParams(a callArg, declared transpiler.Type, open []string, needed map[string]bool) {
	declared, _ = transpiler.UnwrapSendable(declared)
	ft := t.resolveTranspilerTypeAsFuncType(declared)
	if ft == nil || a.spread {
		return
	}
	if a.lambda.ok() {
		for i, p := range a.lambda.params() {
			if !p.typ.ok() && i < len(ft.Params) {
				t.collectReferencedParams(ft.Params[i], open, needed)
			}
		}
		return
	}
	if t.isPlaceholderLambdaArg(a.expr, declared) {
		for _, p := range ft.Params {
			t.collectReferencedParams(p, open, needed)
		}
	}
}

// gives reports whether argument j is a lambda or placeholder lambda that
// binds one of tps: by its result, a parameter type it writes, or, where it
// fills a bare type parameter, its own type. One it binds whose constraint
// names one of tps gives that too (inferFromConstraints).
func (o *lambdaOrder) gives(j int, tps []string) bool {
	for grew := len(o.constraints) > 0; grew; {
		grew = false
		for tp, c := range o.constraints {
			if !slices.Contains(tps, tp) && transpiler.IsInterfaceConstraint(c) && typeMentionsTypeParam(c, tps) {
				tps, grew = append(slices.Clip(tps), tp), true
			}
		}
	}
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
	// With what the constraints of those it binds determine.
	fm := callCtx.funcMeta
	typeParams, subst := callCtx.structTypeParams, callCtx.structTypeSubst
	switch {
	case fm != nil:
		typeParams, subst = fm.TypeParams, callCtx.inferredTypeSubst
	case callCtx.applyPlaceholders != nil:
		typeParams, subst = callCtx.applyTypeParams, callCtx.applyTypeSubst
	}
	view := maps.Clone(bound)
	for tp, typ := range subst {
		if !slices.Contains(open, tp) {
			view[tp] = typ
		}
	}
	t.inferFromConstraints(typeParams, o.constraints, view)
	for _, tp := range open {
		if typ := view[tp]; typ != nil {
			bound[tp] = typ
		}
	}
	switch {
	case fm != nil && subst != nil:
		maps.Copy(subst, bound)
		// Typed now, they are no parameter of a lambda without a type.
		isBound := func(tp string) bool { return bound[tp] != nil }
		callCtx.untypedLambdaTypeParams = slices.DeleteFunc(slices.Clone(callCtx.untypedLambdaTypeParams), isBound)
		callCtx.untypedPlaceholderTypeParams = slices.DeleteFunc(slices.Clone(callCtx.untypedPlaceholderTypeParams), isBound)
		return
	case fm == nil && callCtx.applyPlaceholders != nil:
		maps.Copy(subst, bound)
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
func (o *lambdaOrder) readElsewhere(i int, tps []string, mentions bool) bool {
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
