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
	if _, isSendable := transpiler.UnwrapSendable(typ); isSendable || t.isImmutableType(typ) || transpiler.IsPtr(typ) {
		return nil
	}
	_, meta, _, ok := t.receiverTypeInfo(typ)
	if !ok || meta == nil || !declaredInGala(meta) || meta.IsInterface || meta.IsOpaque || t.isLocalTypeName(meta.Name) ||
		t.findSealedParentForVariant(meta.Name, meta.Package) != nil {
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
	return spanErrorAt(galaerr.CodeTypeMismatch, r, r,
		fmt.Sprintf("this lambda returns %s, but %s takes a function returning %s here",
			withArticle(displayType(got.Results[0])), callee, withArticle(displayType(want.Results[0]))),
		t.lambdaResultHint(got.Results[0], want.Results[0], callee, owner))
}

// lambdaResultHint is the hint for a lambda returning got passed to callee,
// a method of owner taking a function that returns want: another method of
// owner that takes such a lambda and gives what callee gives (`Collect` for
// an `Option` in Array's `FlatMap`), when it has one.
func (t *galaASTTransformer) lambdaResultHint(got, want transpiler.Type, callee string, owner *transpiler.TypeMetadata) string {
	hint := fmt.Sprintf("return %s from the lambda", withArticle(displayType(want)))
	if owner == nil || owner.Methods[callee] == nil {
		return hint
	}
	gives := t.knownGenericType(owner.Methods[callee].ReturnType)
	takes := t.knownGenericType(got)
	if gives == nil || takes == nil {
		return hint
	}
	for _, name := range slices.Sorted(maps.Keys(owner.Methods)) {
		m := owner.Methods[name]
		if name == callee || len(m.ParamTypes) != 1 || t.knownGenericType(m.ReturnType) != gives {
			continue
		}
		if ft, ok := m.ParamTypes[0].(transpiler.FuncType); ok && len(ft.Results) == 1 && t.knownGenericType(ft.Results[0]) == takes {
			return fmt.Sprintf("%s, or call %s, which takes a function returning %s", hint, name, withArticle(displayType(ft.Results[0])))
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
