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
// declaration writes (slot.written), the value's one Go gives it as the
// transformer does (certainExpr) or the generated Go writes, and the two are
// different predeclared types, or built by different GALA type constructors
// (`Array[U]`, `Option[int]`), so that no type argument makes them agree.

// knownGalaType is the metadata of the GALA struct or sealed type typ is, or
// instantiates (`Option[int]`), nil when typ is anything else or is not
// certainly that type and no other: an interface, an alias, a type
// parameter, a sealed case's own struct, a Go type, a type a block declares,
// or one of std's wrappers, which a value goes in and out of implicitly.
func (t *galaASTTransformer) knownGalaType(typ transpiler.Type) *transpiler.TypeMetadata {
	switch v := typ.(type) {
	case transpiler.GenericType:
		if transpiler.IsUnusable(v.Base) {
			return nil
		}
	case transpiler.NamedType, transpiler.BasicType:
		if name, bare := bareTypeName(typ); transpiler.IsUnusable(typ) || bare && (transpiler.IsPrimitiveType(name) || t.isActiveTypeParam(name)) {
			return nil
		}
	default:
		return nil
	}
	if _, isAlias := t.aliasTarget(typ); isAlias {
		return nil
	}
	if name, bare := bareTypeName(typ); bare {
		if _, isAlias := t.fileAliasDecls[name]; isAlias {
			return nil
		}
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

// knownScalar is the name of the predeclared value type typ is, `rune` and
// `byte` by the types they alias; "" for any other type, or a name that
// means something else here.
func (t *galaASTTransformer) knownScalar(typ transpiler.Type) string {
	if transpiler.IsUnusable(typ) || !isPredeclaredValueType(typ) {
		return ""
	}
	name := typ.String()
	if t.isActiveTypeParam(name) || t.isLocalTypeName(name) || t.getTypeMeta(name) != nil {
		return ""
	}
	return canonicalScalar(name)
}

// knownType reports whether typ is a type differentTypes compares.
func (t *galaASTTransformer) knownType(typ transpiler.Type) bool {
	return t.knownScalar(typ) != "" || t.knownGalaType(typ) != nil
}

// differentTypes reports whether a and b are certainly two types neither of
// which Go takes for the other: two predeclared types, two GALA types
// (knownGalaType), or one of each. Two GALA types of one name are not told
// apart: a name a dependency's declaration writes may resolve here to
// another type of that name.
func (t *galaASTTransformer) differentTypes(a, b transpiler.Type) bool {
	sa, sb := t.knownScalar(a), t.knownScalar(b)
	if sa != "" && sb != "" {
		return sa != sb
	}
	ma, mb := t.knownGalaType(a), t.knownGalaType(b)
	if ma != nil && mb != nil {
		return ma.Name != mb.Name
	}
	return sa != "" && mb != nil || ma != nil && sb != ""
}

// writesSlotType reports whether declared, the type a GALA declaration writes
// for a parameter or field, gives the type of the slot an argument fills, or
// of the result of the function it takes: a known type (knownType), not a
// type parameter among typeParams, which the call binds.
func (t *galaASTTransformer) writesSlotType(declared transpiler.Type, typeParams []string) bool {
	if transpiler.IsUnusable(declared) {
		return false
	}
	declared, _ = transpiler.UnwrapSendable(declared)
	if ft, isFunc := declared.(transpiler.FuncType); isFunc {
		if len(ft.Results) != 1 {
			return false
		}
		declared = ft.Results[0]
	}
	return !slices.Contains(typeParams, declared.String()) && t.knownType(declared)
}

// writesMethodSlot is writesSlotType for the parameter pi of method mm, whose
// receiver's type has the type parameters recvTypeParams.
func (t *galaASTTransformer) writesMethodSlot(mm *transpiler.MethodMetadata, recvTypeParams []string, pi int) bool {
	return mm != nil && pi >= 0 && pi < len(mm.ParamTypes) &&
		t.writesSlotType(mm.ParamTypes[pi], slices.Concat(mm.TypeParams, recvTypeParams))
}

// writesArgSlot is writesSlotType for the slot a call's argument fills: the
// parameter paramIdx of a GALA function, or the field at of a construction.
func (t *galaASTTransformer) writesArgSlot(callCtx functionCallContext, paramIdx int, at argPlace) bool {
	if fm := callCtx.funcMeta; fm != nil {
		return callCtx.goSig == nil && paramIdx >= 0 && paramIdx < len(fm.ParamTypes) &&
			t.writesSlotType(fm.ParamTypes[paramIdx], fm.TypeParams)
	}
	// Through an alias, or of a sealed type, the call may be a conversion. A
	// positional argument of a struct with an Apply is typed by Apply's
	// parameter, not the field (see settledFuncResult).
	if callCtx.variant == nil && (!callCtx.structByName || callCtx.applyMethodMeta != nil && at.name == "" && !at.fieldSlot) {
		return false
	}
	declared, typeParams, _, ctor := callCtx.ctorField(at)
	return ctor && t.writesSlotType(declared, typeParams)
}

// certainConstructor reports whether e, typed typ, is a call that gives a
// value of typ's constructor whatever its type arguments are, which Go may
// infer otherwise: a call of a GALA function declared to return one
// (`ListOf(1)`, a `List[T]`), or of a method so declared on such a value, or
// on one of a certain type (certainExpr).
func (t *galaASTTransformer) certainConstructor(e ast.Expr, typ transpiler.Type) bool {
	call, isCall := ast.Unparen(e).(*ast.CallExpr)
	if !isCall {
		return false
	}
	var declared *transpiler.TypeMetadata
	switch fn, m, recv := t.galaCallee(call); {
	case fn != nil:
		if fn.ReturnType != nil && !slices.Contains(fn.TypeParams, fn.ReturnType.String()) {
			declared = t.knownGalaType(fn.ReturnType)
		}
	case m != nil && recv != nil:
		of := t.probeExprType(recv)
		owner := t.knownGalaType(of)
		if owner != nil && m.ReturnType != nil && !slices.Contains(slices.Concat(m.TypeParams, owner.TypeParams), m.ReturnType.String()) &&
			(t.certainExpr(recv) || t.certainConstructor(recv, of)) {
			declared = t.knownGalaType(m.ReturnType)
		}
	}
	got := t.knownGalaType(typ)
	return declared != nil && got != nil && declared.Name == got.Name
}

// checkWrittenType rejects expr, the lowered value written at at, when it is
// certainly (certainExpr, certainConstructor) of another type
// (differentTypes) than typ, the type a declaration writes for the slot it
// fills. An untyped constant takes the slot's type (checkConstSlot). Nothing
// is judged in a probe, whose types are guesses.
func (t *galaASTTransformer) checkWrittenType(expr ast.Expr, typ transpiler.Type, at srcNode) error {
	if t.mismatchProbes > 0 || !at.ok() || !t.knownType(typ) || isUntypedConst(expr) || t.isUntypedConstArg(expr) {
		return nil
	}
	if t.rawGoCall(expr) != expr {
		return nil // a Go call lifted to a Try or Tuple
	}
	got := t.probeExprType(expr)
	if !t.differentTypes(typ, got) || !t.certainExpr(expr) && !t.certainConstructor(expr, got) {
		return nil
	}
	r := at.rng()
	return spanErrorAt(galaerr.CodeTypeMismatch, r, r,
		fmt.Sprintf("expected %s here, found %s", withArticle(t.sourceTypeName(typ)), withArticle(t.sourceTypeName(got))),
		fmt.Sprintf("give a value of type %s, or change the type declared for it", t.sourceTypeName(typ)))
}

// checkLambdaResult rejects arg, the lowered argument v, when it is a
// function literal whose one result is of another type than that of param,
// the function type a GALA declaration writes for the parameter it fills: a
// lambda returning an `Option[int]` where `FlatMap` declares
// `func(T) Array[U]`. The literal's result is written in the generated Go, so
// Go has the same one, but in a probe, whose types are guesses. callee is the
// function's or method's name, typeParams the type parameters its declaration
// may name, and owner the metadata of a method's receiver, nil for a function.
func (t *galaASTTransformer) checkLambdaResult(param transpiler.Type, arg ast.Expr, v argValue, callee string, typeParams []string, owner *transpiler.TypeMetadata) error {
	lit, isLit := ast.Unparen(arg).(*ast.FuncLit)
	at := v.at()
	if !isLit || !at.ok() || t.mismatchProbes > 0 {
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
	if !ok || len(want.Results) != 1 || !t.writesSlotType(want, typeParams) {
		return nil
	}
	got, ok := t.lambdaActualFuncType(lit).(transpiler.FuncType)
	if !ok || len(got.Results) != 1 || !t.differentTypes(want.Results[0], got.Results[0]) {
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
	gives := t.knownGalaType(owner.Methods[callee].ReturnType)
	takes := t.knownGalaType(got.Results[0])
	if gives == nil || takes == nil {
		return hint
	}
	for _, name := range slices.Sorted(maps.Keys(owner.Methods)) {
		m := owner.Methods[name]
		if name == callee || len(m.ParamTypes) != 1 || t.knownGalaType(m.ReturnType) != gives || owner.Package != t.packageName && !ast.IsExported(name) {
			continue
		}
		ft, ok := m.ParamTypes[0].(transpiler.FuncType)
		if ok && len(ft.Results) == 1 && slices.EqualFunc(ft.Params, want.Params, func(a, b transpiler.Type) bool { return a.String() == b.String() }) &&
			t.knownGalaType(ft.Results[0]) == takes {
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
		if err := t.checkLambdaResult(fm.ParamTypes[pi], expr, v, fm.Name, fm.TypeParams, nil); err != nil {
			return err
		}
	}
	return nil
}
