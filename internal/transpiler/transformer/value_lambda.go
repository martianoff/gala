package transformer

import (
	"go/ast"
	"slices"

	"martianoff/gala/internal/transpiler"
)

// Type parameters a lambda argument binds. A lambda with its parameter types
// written has a type of its own, as if it were passed through a val, so it
// binds type parameters before the call's other lambdas are lowered
// (bindFromTypedLambdas); any other binds what its lowering against its slot
// gave it, for the arguments after it (bindFromLoweredLambda).

// bindFromTypedLambdas adds to inferred the type parameters the lambdas among
// args with every parameter type written bind: a bare one the lambda fills
// (`fold((x int) => x, (acc, n) => …)` with `z U` binds U to func(int) int),
// or those of the function type it fills (`pipe((x int) => x + 1, (b) => …)`
// with `f func(A) B` binds A and B to int). Only type parameters nothing else
// gives are bound: neither given (written type arguments, the call's slot) nor
// inferred holds them. typed, when not nil, receives the bindings as well: a
// lambda is no untyped constant. args fill paramTypes as callArg.slot says.
//
// The lambda is lowered an extra time for its type, so only where another
// argument may need it: one filling a parameter that names the bare type
// parameter (a lambda's body may, whatever its parameters), or, for a function
// type, a lambda or placeholder lambda with a parameter an unbound type
// parameter types. Elsewhere Go's own inference is enough. It returns the bindings it made, for the caller's checks of them.
func (t *galaASTTransformer) bindFromTypedLambdas(typeParams []string, paramTypes []transpiler.Type, variadic bool, args []callArg, given, inferred, typed map[string]transpiler.Type) []lambdaBinding {
	var made []lambdaBinding
	unbound := func(tp string) bool { return given[tp] == nil && inferred[tp] == nil }
	for i, a := range args {
		pi := paramIndex(a.slot, paramTypes, variadic)
		if pi < 0 || a.spread || !writesParamTypes(a.lambda) {
			continue
		}
		open := slices.DeleteFunc(slices.Clone(typeParams), func(tp string) bool { return !unbound(tp) })
		param, _ := transpiler.UnwrapSendable(paramTypes[pi])
		if !typeMentionsTypeParam(param, open) {
			continue
		}
		bare := slices.Contains(open, param.String())
		ft := t.resolveTranspilerTypeAsFuncType(param)
		if !bare && ft == nil {
			continue
		}
		needed := false
		for j, b := range args {
			pj := paramIndex(b.slot, paramTypes, variadic)
			switch {
			case j == i || pj < 0:
			case bare:
				needed = needed || typeMentionsTypeParam(paramTypes[pj], []string{param.String()})
			default:
				needed = needed || t.leavesParamsToSlot(b, paramTypes[pj], open)
			}
		}
		if !needed {
			continue
		}
		// A lambda whose own type is not known (its body is `None()`)
		// binds nothing: the next one may.
		var s slot
		if ft != nil && len(ft.Results) == 1 {
			// Its result is wanted, as where it is lowered for good: a
			// block's trailing value is it.
			s.funcResult = maskTypeParamResults(ft.Results, typeParams)[0]
		}
		typ := t.trialLambdaType(a.lambda, s)
		if transpiler.ContainsUnusable(typ) {
			continue
		}
		bound := make(map[string]transpiler.Type)
		t.unifyForInference(param, typ, open, bound)
		for _, tp := range open {
			b, ok := bound[tp]
			if !ok {
				continue
			}
			inferred[tp] = b
			if typed != nil {
				typed[tp] = b
			}
			made = append(made, lambdaBinding{tp: tp, typ: b, at: a.lambda.at()})
		}
	}
	return made
}

// lambdaBinding is a type parameter tp bound to typ by the lambda at at.
type lambdaBinding struct {
	tp  string
	typ transpiler.Type
	at  srcNode
}

// writesParamTypes reports whether l is a lambda with every parameter's type
// written, so it has a type with no slot to give it one.
func writesParamTypes(l lambdaSrc) bool {
	return l.ok() && !slices.ContainsFunc(l.params(), func(p paramDecl) bool { return !p.typ.ok() })
}

// leavesParamsToSlot reports whether a, an argument filling a parameter of
// type declared, is a lambda with a parameter it writes no type for, or a
// placeholder lambda, where declared types that parameter by one of tps.
func (t *galaASTTransformer) leavesParamsToSlot(a callArg, declared transpiler.Type, tps []string) bool {
	declared, _ = transpiler.UnwrapSendable(declared)
	ft := t.resolveTranspilerTypeAsFuncType(declared)
	switch {
	case ft == nil || a.spread:
		return false
	case a.lambda.ok():
		for i, p := range a.lambda.params() {
			if !p.typ.ok() && i < len(ft.Params) && typeMentionsTypeParam(ft.Params[i], tps) {
				return true
			}
		}
		return false
	}
	return t.isPlaceholderLambdaArg(a.expr, declared) && funcTypeParamsMentionTypeParams(ft.Params, tps)
}

// bindFromLoweredLambda binds the type parameters of callCtx's generic
// function that are still an `any` placeholder to what expr, the lambda or
// placeholder lambda v lowered to, gives them, so the arguments after it are
// lowered against its types (`convert(5, (f) => f + 1, (n) => n * 7)` with
// `f func(A) B, g func(B) B`), as a generic method's are. paramIdx is the
// parameter it fills. The function literal spells its types, so Go infers the
// same ones.
func (t *galaASTTransformer) bindFromLoweredLambda(callCtx functionCallContext, paramIdx int, v argValue, expr ast.Expr) {
	fm := callCtx.funcMeta
	if fm == nil || paramIdx < 0 || paramIdx >= len(fm.ParamTypes) || len(callCtx.placeholderTypeParams) == 0 ||
		!t.probesAsLambda(callArg{expr: v.expr, lambda: v.lambda, spread: v.spread}, fm.ParamTypes[paramIdx]) {
		return
	}
	open := slices.DeleteFunc(slices.Clone(fm.TypeParams), func(tp string) bool {
		return !callCtx.placeholderTypeParams[tp] || !callCtx.inferredTypeSubst[tp].IsAny()
	})
	if !typeMentionsTypeParam(fm.ParamTypes[paramIdx], open) {
		return
	}
	bound := make(map[string]transpiler.Type)
	t.unifyForInference(fm.ParamTypes[paramIdx], t.lambdaActualFuncType(expr), open, bound)
	for tp, typ := range bound {
		if !transpiler.ContainsUnusable(typ) {
			callCtx.inferredTypeSubst[tp] = typ
		}
	}
}

// trialLambdaType is the type l has lowered against s as a trial (see trial),
// or an unusable type when it does not lower or mixes number types.
func (t *galaASTTransformer) trialLambdaType(l lambdaSrc, s slot) transpiler.Type {
	var typ transpiler.Type = transpiler.NilType{}
	t.trial(func() {
		// Mixes are counted only inside a probe (countOperandMismatch).
		t.mismatchProbes++
		mismatches := t.operandMismatches
		if lit, err := t.lowerLambdaArg(l, s, true); err == nil && t.operandMismatches == mismatches {
			typ = t.lambdaActualFuncType(lit)
		}
	})
	return typ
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
