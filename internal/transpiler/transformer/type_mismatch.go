package transformer

import (
	"fmt"
	"go/ast"
	"maps"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// A value of one type where another is expected (GALA-E0156)
//
// GALA leaves most type mismatches to `go build`, since inference may type a
// value otherwise than Go does and a false positive rejects a valid program.
// What is checked here is certain on both sides: the expected type is one a
// declaration writes, the value's one the generated Go writes, and the two
// are built by different type constructors (`Array[U]`, `Option[int]`), so
// that no type argument makes them agree.

// knownGenericType is the metadata of the GALA type typ instantiates
// (`Option[int]`), nil when typ is anything else or is not certainly that
// type and no other: an interface, an alias, a sealed case's own struct, a
// Go type, a type a block declares, or one of std's wrappers, which a value
// goes in and out of implicitly.
func (t *galaASTTransformer) knownGenericType(typ transpiler.Type) *transpiler.TypeMetadata {
	gen, ok := typ.(transpiler.GenericType)
	if !ok || transpiler.IsUnusable(gen.Base) {
		return nil
	}
	if _, isAlias := t.aliasTarget(typ); isAlias {
		return nil
	}
	if _, isSendable := transpiler.UnwrapSendable(typ); isSendable || t.isImmutableType(typ) {
		return nil
	}
	_, meta, _, ok := t.receiverTypeInfo(typ)
	if !ok || meta == nil || !declaredInGala(meta) || meta.IsInterface || meta.IsOpaque || t.isLocalTypeName(meta.Name) ||
		t.findSealedParentForVariant(meta.Name, meta.Package) != nil {
		return nil
	}
	// Metadata that says neither may be that of a generic alias declared
	// further down this file, which is not bound yet (bindAllForwardAliases).
	if !meta.IsSealed && !meta.IsShorthand && len(meta.FieldNames) == 0 {
		return nil
	}
	return meta
}

// differentGenericTypes reports whether a and b certainly instantiate two
// different GALA types (knownGenericType). Two types of one name are not
// told apart: a name a dependency's declaration writes may resolve here to
// another type of that name.
func (t *galaASTTransformer) differentGenericTypes(a, b transpiler.Type) bool {
	ma, mb := t.knownGenericType(a), t.knownGenericType(b)
	return ma != nil && mb != nil && ma.Name != mb.Name
}

// checkLambdaResult rejects arg, the lowered argument v, when it is
// a function literal whose one result is of another GALA type than that of
// param, the function type a GALA declaration writes for the parameter it
// fills: a lambda returning an `Option[int]` where `FlatMap` declares
// `func(T) Array[U]`. The literal's result is written in the generated Go, so
// Go has the same one. callee is the function's or method's name; owner is
// the metadata of a method's receiver, nil for a function.
func (t *galaASTTransformer) checkLambdaResult(param transpiler.Type, arg ast.Expr, v argValue, callee string, owner *transpiler.TypeMetadata) error {
	lit, isLit := ast.Unparen(arg).(*ast.FuncLit)
	at := v.at()
	if !isLit || !at.ok() {
		return nil
	}
	// A plain value passed by name is wrapped in a literal it did not write.
	if !v.lambda.ok() && !t.barePartial(v.expr).ok() && countPlaceholders(v.expr) == 0 {
		return nil
	}
	if inner, isSendable := transpiler.UnwrapSendable(param); isSendable {
		param = inner
	}
	want, ok := param.(transpiler.FuncType)
	if !ok || len(want.Results) != 1 {
		return nil
	}
	got, ok := t.lambdaActualFuncType(lit).(transpiler.FuncType)
	if !ok || len(got.Results) != 1 || !t.differentGenericTypes(want.Results[0], got.Results[0]) {
		return nil
	}
	if v.lambda.ok() {
		if body := v.lambda.expression(); body.ok() {
			at = body.at()
		}
	}
	r := at.rng()
	what, hint := "this lambda", t.lambdaResultHint(got, want, callee, owner)
	if !v.lambda.ok() && t.barePartial(v.expr).ok() {
		what, hint = "this partial function", "a partial function wraps what its cases give in an Option; pass a lambda with a match for their own type (`(x) => x match { ... }`)"
	}
	return spanErrorAt(galaerr.CodeTypeMismatch, r, r,
		fmt.Sprintf("%s returns %s, but %s takes a function returning %s here",
			what, withArticle(t.sourceTypeName(got.Results[0])), callee, withArticle(t.sourceTypeName(want.Results[0]))), hint)
}

// lambdaResultHint is the hint for a lambda of type got passed to callee, a
// method of owner taking a function of type want: another method of owner
// that takes such a lambda and gives what callee gives (`Collect` for a
// lambda giving an `Option` to Array's `FlatMap`), when it has one this
// package can call.
func (t *galaASTTransformer) lambdaResultHint(got, want transpiler.FuncType, callee string, owner *transpiler.TypeMetadata) string {
	hint := fmt.Sprintf("return %s from the lambda", withArticle(t.sourceTypeName(want.Results[0])))
	if owner == nil || owner.Methods[callee] == nil {
		return hint
	}
	gives := t.knownGenericType(owner.Methods[callee].ReturnType)
	takes := t.knownGenericType(got.Results[0])
	if gives == nil || takes == nil {
		return hint
	}
	for _, name := range slices.Sorted(maps.Keys(owner.Methods)) {
		m := owner.Methods[name]
		if name == callee || len(m.ParamTypes) != 1 || t.knownGenericType(m.ReturnType) != gives || owner.Package != t.packageName && !ast.IsExported(name) {
			continue
		}
		ft, ok := m.ParamTypes[0].(transpiler.FuncType)
		if ok && len(ft.Results) == 1 && slices.EqualFunc(ft.Params, want.Params, func(a, b transpiler.Type) bool { return a.String() == b.String() }) &&
			t.knownGenericType(ft.Results[0]) == takes {
			return fmt.Sprintf("%s, or call %s, which takes a function returning %s", hint, name, withArticle(t.sourceTypeName(ft.Results[0])))
		}
	}
	return hint
}

// checkFuncLambdaResults is checkLambdaResult for each argument of c, a call
// of a GALA function (args by position, named by name).
func (t *galaASTTransformer) checkFuncLambdaResults(c callSrc, args []ast.Expr, named map[string]ast.Expr, callCtx functionCallContext) error {
	fm := callCtx.funcMeta
	if fm == nil || callCtx.goSig != nil {
		return nil
	}
	i := 0
	for _, a := range c.args.list {
		var expr ast.Expr
		pi := -1
		if name, _ := a.name(); name != "" {
			expr, pi = named[name], slices.Index(fm.ParamNames, name)
		} else if i < len(args) {
			expr, pi = args[i], funcParamIndex(fm, i)
			i++
		}
		if expr == nil || pi < 0 || pi >= len(fm.ParamTypes) || a.spread() {
			continue
		}
		v, err := t.argContent(a)
		if err != nil {
			continue
		}
		if err := t.checkLambdaResult(fm.ParamTypes[pi], expr, v, fm.Name, nil); err != nil {
			return err
		}
	}
	return nil
}
