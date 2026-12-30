package transformer

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"maps"
	"math"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// Untyped constants and the type they take.
//
// GALA follows Go's rules for untyped constants: a constant takes the type of
// the position it fills — the other operand of a binary operator, or the slot
// of an argument, a declaration or a field — and that type must hold it.
// There is no implicit conversion, so `x * 1.5` for an `int` x and
// `val s string = 3` are errors, as in Go. GALA-E0091 reports them rather than
// leaving `go build` to report "1.5 (untyped float constant) truncated to int"
// against the generated code.

// checkConstOperand rejects a binary operation tok whose left operand (written
// from leftFrom to leftTo: in a chain `1.5 + 1 + x` the left operand of the
// last `+` is `1.5 + 1`) or right operand (rightAt) is an untyped constant
// that the type of the other operand cannot hold (constMisfit): a constant
// with a fractional part for an integer (`x * 1.5`), one out of the type's
// range (`b + 300` for a `byte` b). bin is the lowered operation.
func (t *galaASTTransformer) checkConstOperand(tok token.Token, leftFrom, leftTo, rightAt srcNode, bin ast.Expr) error {
	e, ok := bin.(*ast.BinaryExpr)
	if !ok || !isConstOperator(tok) {
		return nil
	}
	t.countOperandMismatch(e)
	from, to, lit, typed := rightAt, rightAt, e.Y, e.X
	if !isUntypedConstExpr(lit) {
		from, to, lit, typed = leftFrom, leftTo, e.X, e.Y
	}
	// Two constants are Go's to combine; a bool beside a number is still
	// checked (`1 + true`).
	if !isUntypedConstExpr(lit) || (t.isUntypedConstArg(typed) && !t.isUntypedBoolConst(typed)) {
		return nil
	}
	typ := t.probeExprType(typed)
	why := t.constMisfit(lit, typ)
	if why == "" {
		return nil
	}
	return spanErrorAt(galaerr.CodeConstantMisfit, from.rng(), to.rng(),
		fmt.Sprintf("the constant %s cannot be %s, the type of the other operand of %s: %s", types.ExprString(lit), withArticle(displayType(typ)), tok, why),
		"convert the other operand to the type you mean (e.g. `float64(x)`); GALA converts no number implicitly")
}

// checkConstSlot rejects expr, the lowered value written at at that fills a
// slot of type typ, when it is an untyped constant typ cannot hold
// (constMisfit): `3` for a `string`, `1.5` for an `int`.
func (t *galaASTTransformer) checkConstSlot(expr ast.Expr, typ transpiler.Type, at srcNode) error {
	if why := t.typeParamConstMisfit(expr, typ); why != "" && t.loweringGoCtorDefault() {
		t.goCtor.untypable = true
	} else if why != "" && at.ok() {
		r := at.rng()
		return spanErrorAt(galaerr.CodeConstantMisfit, r, r,
			fmt.Sprintf("the constant %s cannot be %s, the type expected here: %s", at.sourceText(), displayType(typ), why),
			fmt.Sprintf("convert it where %[1]s is known, or give %[1]s a constraint whose types all hold it", displayType(typ)))
	}
	return t.checkConstFits(expr, typ, at, "the type expected here", "the expected type")
}

// checkGenericFuncConstArgs is checkConstSlot for each untyped constant
// passed to a generic GALA function, by position (args) or by name (named),
// against its parameter with the type arguments the whole call bound: a
// later argument may bind the type parameter the constant filled to a type
// that cannot hold it, as a lambda does from its result or its written
// parameter type (`each(300, (x int8) => x)`), which Go then rejects. A
// generic method's call checks its constants the same way (see
// tryTransformGenericMethodAsFunction). A parameter naming a type parameter
// left unbound, or filled by a placeholder Go infers, is not checked; one a
// variadic parameter takes is checked against its element type.
func (t *galaASTTransformer) checkGenericFuncConstArgs(c callSrc, args []ast.Expr, named map[string]ast.Expr, callCtx functionCallContext) error {
	fm := callCtx.funcMeta
	if fm == nil || len(fm.TypeParams) == 0 || callCtx.goSig != nil || len(callCtx.inferredTypeSubst) == 0 || !t.passesUntypedConst(args, named) {
		return nil
	}
	// A type parameter only constants still bind took their unified
	// default type, which holds them all; GALA's guess, not checked.
	known := boundTypeArgs(callCtx)
	for tp := range callCtx.weakTypeParams {
		delete(known, tp)
	}
	rename, bound, unbound := renameTypeParamsApart(fm.TypeParams, known)
	boundNames := slices.Collect(maps.Keys(bound))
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
		if expr == nil || pi < 0 || pi >= len(fm.ParamTypes) || a.spread() || !t.isUntypedConstArg(expr) {
			continue
		}
		param := t.substituteInType(fm.ParamTypes[pi], rename)
		if !typeMentionsTypeParam(param, boundNames) || typeMentionsTypeParam(param, unbound) {
			continue
		}
		// Where the value is written, after the name a named one has.
		v, err := t.argContent(a)
		if err != nil {
			continue
		}
		if err := t.checkConstSlot(expr, t.followAliasChain(t.substituteTranspilerTypeParams(param, bound)), v.at()); err != nil {
			return err
		}
	}
	return nil
}

// passesUntypedConst reports whether a call passes an untyped constant, by
// position (args) or by name (named).
func (t *galaASTTransformer) passesUntypedConst(args []ast.Expr, named map[string]ast.Expr) bool {
	if slices.ContainsFunc(args, t.isUntypedConstArg) {
		return true
	}
	for _, e := range named {
		if t.isUntypedConstArg(e) {
			return true
		}
	}
	return false
}

// typeParamConstMisfit says why expr, an untyped constant, is no value of
// typ, a type parameter of the enclosing declaration whose constraint allows
// a type that cannot hold it (constConstraintMisfit). "" when typ is no such
// parameter or one whose constraint is not recorded, or expr fits.
func (t *galaASTTransformer) typeParamConstMisfit(expr ast.Expr, typ transpiler.Type) string {
	param, ok := typ.(transpiler.BasicType)
	if !ok || !t.activeTypeParams[param.Name] {
		return ""
	}
	// Code read in another declaration's scope (a parameter's default, see
	// onlyTypeParams) binds its own names without their constraints:
	// unknown. The use site's names it carries keep theirs.
	c, known := t.typeParamConstraints[param.Name]
	if !known {
		return ""
	}
	if why := t.constConstraintMisfit(c, expr); why != "" {
		return param.Name + " is " + why
	}
	return ""
}

// checkConstFits is checkConstSlot for a slot whose type the message
// describes as slot ("the type expected here") and the hint as want ("the
// expected type").
func (t *galaASTTransformer) checkConstFits(expr ast.Expr, typ transpiler.Type, at srcNode, slot, want string) error {
	if !at.ok() {
		return nil
	}
	why := t.constMisfit(expr, typ)
	if why == "" {
		return nil
	}
	return constMisfitError(at, displayType(typ), slot, why,
		fmt.Sprintf("write a constant of %s; GALA converts no constant implicitly", want))
}

// constMisfit says why typ cannot hold expr, an untyped constant written with
// literals: a number for a string or bool, a string for a number or bool, a
// fractional number for an integer, a number out of a number type's range.
// "" when it can, when expr is no such constant (a Go package's named
// constant's value is not computed here), or when typ is not a scalar type
// (an interface, a type parameter) or is unknown.
func (t *galaASTTransformer) constMisfit(expr ast.Expr, typ transpiler.Type) string {
	value, isString := constValue(expr), isUntypedStringConst(expr)
	if (value == nil && !isString) || typ == nil || transpiler.IsUnusableOrAny(typ) {
		return ""
	}
	end, kind := t.scalarThrough(typ)
	switch {
	case kind == scalarNone:
		return ""
	case isString && kind != scalarString:
		return "it is a string"
	case isString:
		return ""
	case kind == scalarString || kind == scalarBool:
		return "it is a number"
	case kind == scalarInt || kind == scalarUint:
		return intConstMisfit(value, end.String())
	case kind == scalarFloat:
		return floatConstMisfit(value, end.String())
	}
	return ""
}

// checkConstInits checks each of lowered, the lowered initializers written as
// list of a declaration with the written type annot (nil when there is
// none): checkConstSlot against annot, which only a sole initializer was
// lowered against, or checkConstDefault with none.
func (t *galaASTTransformer) checkConstInits(lowered []ast.Expr, list exprListSrc, annot transpiler.Type) error {
	if !list.ok() || annot != nil && len(lowered) == 1 {
		return nil
	}
	exprs := list.exprs()
	for i, e := range lowered {
		if i >= len(exprs) {
			break
		}
		var err error
		if annot != nil {
			err = t.checkConstSlot(e, annot, exprs[i].at())
		} else {
			err = t.checkConstDefault(e, exprs[i].at())
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// checkConstDefault rejects expr, the initializer written at at of a binding
// declared without a type, when it is an untyped constant its default type
// cannot hold (`val big = 1 << 70`), as Go does.
func (t *galaASTTransformer) checkConstDefault(expr ast.Expr, at srcNode) error {
	if !at.ok() {
		return nil
	}
	v := constValue(expr)
	if v == nil {
		return nil
	}
	name := constDefaultType(expr, v)
	why := t.constMisfit(expr, transpiler.BasicType{Name: name})
	if why == "" {
		return nil
	}
	return constMisfitError(at, name, "the default type of a constant bound without a type", why,
		fmt.Sprintf("write the type of the binding, one that holds the constant, or a constant that fits %s", withArticle(name)))
}

// constDefaultType is the type Go gives expr, an untyped numeric constant of
// value v, when nothing else types it. A constant shift is an integer
// whatever its left operand is (`1.0 << 3`), which v's kind tells.
func constDefaultType(expr ast.Expr, v constant.Value) string {
	if v.Kind() != constant.Int {
		return "float64"
	}
	if name, ok := untypedNumericConstDefault(expr); ok && name == "rune" {
		return name
	}
	return "int"
}

// checkConstConversion rejects call, the lowered call c, when it converts an
// untyped numeric constant to a number type that cannot hold it
// (`int8(200)`, `int(1.5)`): Go converts a constant only when it keeps its
// value. An integer constant converts to a string, so only a number type is
// judged.
func (t *galaASTTransformer) checkConstConversion(lowered ast.Expr, c callSrc) error {
	call, ok := lowered.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 || len(c.args.list) != 1 || constValue(call.Args[0]) == nil {
		return nil
	}
	if t.namesOwnFunction(call.Fun) || !t.isConversion(call) {
		return nil
	}
	typ := t.astTypeToTranspilerType(call.Fun)
	if t.numberKind(typ) == scalarNone {
		return nil
	}
	why := t.constMisfit(call.Args[0], typ)
	if why == "" {
		return nil
	}
	arg, err := t.argContent(c.args.list[0])
	if err != nil || !arg.at().ok() {
		return nil
	}
	return constMisfitError(arg.at(), displayType(typ), "the type it is converted to", why,
		"a constant conversion must keep the value; write one the type holds, or convert a variable instead, which truncates or wraps around")
}

// constMisfitError is GALA-E0091 for the constant written at at, which typ,
// the type described as role, cannot hold because of why.
func constMisfitError(at srcNode, typ, role, why, hint string) error {
	r := at.rng()
	return spanErrorAt(galaerr.CodeConstantMisfit, r, r,
		fmt.Sprintf("the constant %s cannot be %s, %s: %s", at.sourceText(), withArticle(typ), role, why), hint)
}

// checkConstDivisor rejects x tok y when it divides by y, a constant zero
// written at at, and x is an integer or a constant: Go rejects it at compile
// time. A float variable divided by zero is an infinity or NaN, and an x
// whose type is not certain (certainInteger) is left to Go.
func (t *galaASTTransformer) checkConstDivisor(tok token.Token, x, y ast.Expr, at srcNode) error {
	if tok != token.QUO && tok != token.REM {
		return nil
	}
	v := constValue(y)
	if v == nil || constant.Sign(v) != 0 {
		return nil
	}
	if _, isConst := t.untypedNumericConstExprDefault(x); !isConst && !t.certainInteger(x) {
		return nil
	}
	r := at.rng()
	return spanErrorAt(galaerr.CodeConstantMisfit, r, r,
		fmt.Sprintf("the constant %s cannot be the divisor of %s: it is zero", at.sourceText(), tok),
		"division by a constant zero never has a value; write another divisor, or test a variable one before dividing")
}

// certainInteger reports whether e, a lowered expression, certainly has an
// integer type in Go: a value of a certain type (certainExpr), or arithmetic
// on one, whose other operand has its type.
func (t *galaASTTransformer) certainInteger(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.UnaryExpr:
		return (x.Op == token.ADD || x.Op == token.SUB || x.Op == token.XOR) && t.certainInteger(x.X)
	case *ast.BinaryExpr:
		switch x.Op {
		case token.SHL, token.SHR:
			return t.certainInteger(x.X)
		case token.ADD, token.SUB, token.MUL, token.QUO, token.REM,
			token.AND, token.OR, token.XOR, token.AND_NOT:
			return t.certainInteger(x.X) || t.certainInteger(x.Y)
		}
		return false
	}
	if !t.certainExpr(e) {
		return false
	}
	kind := t.numberKind(unwrapGalaType(t.probeExprType(e)))
	return kind == scalarInt || kind == scalarUint
}

// numberKind is the kind of typ, or of the type it is defined over, when it
// is a number type; scalarNone otherwise.
func (t *galaASTTransformer) numberKind(typ transpiler.Type) scalarKind {
	if transpiler.IsUnusable(typ) {
		return scalarNone
	}
	_, kind := t.scalarThrough(typ)
	if kind != scalarInt && kind != scalarUint && kind != scalarFloat {
		return scalarNone
	}
	return kind
}

// scalarThrough is the scalar type typ is, or is defined over, and its kind
// (see resolveScalar).
func (t *galaASTTransformer) scalarThrough(typ transpiler.Type) (transpiler.Type, scalarKind) {
	end, kind, via := t.resolveScalar(typ)
	if via != nil {
		if u, ok := t.underlyingOf(via); ok {
			end, kind, _ = t.resolveScalar(u)
		}
	}
	return end, kind
}

// countOperandMismatch counts, in operandMismatches, a binary operation whose
// two typed operands are numbers of different types (`acc + x` for an `int`
// acc and a `float64` x), which Go rejects. Only a probe lowering reads the
// count, to reject a candidate type (see lowerLambdaOverWeakConst), so
// nothing is counted outside one.
func (t *galaASTTransformer) countOperandMismatch(e *ast.BinaryExpr) {
	if t.mismatchProbes == 0 || t.isUntypedConstArg(e.X) || t.isUntypedConstArg(e.Y) {
		return
	}
	t.countNumberMismatch(t.probeExprType(e.X), t.probeExprType(e.Y))
}

// countNumberMismatch counts, in operandMismatches, a and b when they are
// numbers of different types that Go puts where one type is needed: the
// operands of a binary operation, or an argument and the type its parameter
// is bound to (see countSlotArgMismatch). Both are recorded in mismatchTypes,
// as types the binding a probe tries may take (see lowerLambdaOverWeakConst).
func (t *galaASTTransformer) countNumberMismatch(a, b transpiler.Type) {
	numeric := func(typ transpiler.Type) (transpiler.Type, bool) {
		end, kind, via := t.resolveScalar(typ)
		if via != nil || (kind != scalarInt && kind != scalarUint && kind != scalarFloat) {
			return nil, false
		}
		return end, true
	}
	x, okX := numeric(a)
	y, okY := numeric(b)
	if okX && okY && canonicalScalar(x.String()) != canonicalScalar(y.String()) {
		t.operandMismatches++
		t.mismatchTypes = append(t.mismatchTypes, x, y)
	}
}

// countSlotArgMismatch counts, inside a probe lowering (see
// countNumberMismatch), arg, a lowered argument filling a parameter of type
// param of a generic construction whose type arguments (for typeParams) bound
// holds: `Some(toFloat(n))` filling an `Option[int]` is a `Some[int]`, and
// its float64 argument does not fit, which Go rejects. An untyped constant
// takes the type it fills.
func (t *galaASTTransformer) countSlotArgMismatch(param transpiler.Type, arg ast.Expr, typeParams []string, bound map[string]transpiler.Type) {
	if t.mismatchProbes == 0 || t.isUntypedConstArg(arg) {
		return
	}
	own := make(map[string]transpiler.Type)
	t.unifyGoParam(param, t.probeExprType(arg), typeParams, own)
	for _, tp := range slices.Sorted(maps.Keys(own)) {
		if was, ok := bound[tp]; ok {
			t.countNumberMismatch(own[tp], was)
		}
	}
}

// countFieldArgMismatches is countSlotArgMismatch for args, the positional
// arguments of a construction of the generic struct resolvedTypeName (type
// parameters typeParams) as typedFun, with its type arguments, filling fields
// in order: `Box(toFloat(n))` built as a `Box[int]`. A positional call with an
// argument passed by name (list) is not checked: its arguments need not be in
// field order. A construction by name passes the fields it names, in order,
// with their values (buildStructLiteralWithNamedArgs).
func (t *galaASTTransformer) countFieldArgMismatches(typedFun ast.Expr, typeParams []string, resolvedTypeName string, fields []string, args []ast.Expr, list argsSrc) {
	if t.mismatchProbes == 0 || slices.ContainsFunc(list.list, argSrc.named) {
		return
	}
	_, typeArgs := splitCallFunTypeArgs(typedFun)
	if len(typeParams) == 0 || len(typeArgs) != len(typeParams) {
		return
	}
	bound := t.writtenTypeArgs(typeParams, typeArgs)
	fieldTypes := t.structFieldTypes[resolvedTypeName]
	for i, arg := range args {
		if i < len(fields) && fieldTypes[fields[i]] != nil {
			t.countSlotArgMismatch(fieldTypes[fields[i]], arg, typeParams, bound)
		}
	}
}

// lowerLambdaOverWeakConst lowers, with lower, a lambda argument filling a
// parameter of type param, of a generic function or method call in which an untyped
// constant argument alone binds a type parameter (weak, to its default type;
// typeSubst holds the bindings lower sees). `FoldLeft(0, (acc, x) => acc + x)`
// over an `Array[float64]` binds U to the `0`'s `int`, and the lambda then
// adds an `int` to a `float64`, which Go rejects. The constant takes the
// type its position needs, as in Go: when the lambda lowered with the default
// type mixes number types, each number type the lambda's other parameters
// have (`float64`) that the constant converts to is tried instead, and the
// first under which the lambda mixes none is the binding. A constant in the
// lambda the default type cannot hold (GALA-E0091, `acc * 0.5`) is such a
// mix too. Go then infers the same type argument from the lambda (the
// constant argument binds last, see constantsLast). With none, the lambda is
// lowered with the default type, and GALA-E0091 or Go reports the operation.
// A lambda that mixes none but whose written parameter types or body give
// the type parameter another type of its own (weakConstLambdaBindings,
// `each(5, (x float64) => x)`, or `fold(0, (n) => toFloat(n))` for
// `func fold[U any](zero U, f func(int) U) U`) takes that type, as Go infers
// it from the lambda.
func (t *galaASTTransformer) lowerLambdaOverWeakConst(param transpiler.Type, weak map[string]transpiler.Type, typeSubst typeSubstMap, lower func() (ast.Expr, error)) (ast.Expr, error) {
	ft := t.resolveTranspilerTypeAsFuncType(param)
	var tps []string
	for _, tp := range slices.Sorted(maps.Keys(weak)) {
		if ft != nil && typeMentionsTypeParam(*ft, []string{tp}) {
			tps = append(tps, tp)
		}
	}
	if len(tps) == 0 {
		return lower()
	}
	t.mismatchProbes++
	// The types the mixes of the lowering kept meet stay candidates of an
	// enclosing probe, as its mismatch count keeps them.
	outerTypes := t.mismatchTypes
	defer func() {
		t.mismatchProbes--
		t.mismatchTypes = slices.Concat(outerTypes, t.mismatchTypes)
		if t.mismatchProbes == 0 {
			t.mismatchTypes = nil
		}
	}()
	// Each lowering starts from the same state: what a discarded one
	// recorded (the mismatches it counted, its editor hints, the call
	// arguments it recorded, see snapshotTrialLowering) is dropped.
	start := t.operandMismatches
	undo := t.snapshotTrialLowering()
	frame := t.topCallFrame()
	var recorded int
	if frame != nil {
		recorded = len(frame.args)
	}
	try := func() (ast.Expr, bool, error) {
		undo()
		if frame != nil {
			frame.args = frame.args[:recorded]
		}
		t.mismatchTypes = nil
		expr, err := lower()
		if isConstMisfit(err) {
			return nil, false, err
		}
		return expr, err == nil && t.operandMismatches == start, err
	}
	expr, clean, err := try()
	if clean {
		// The lambda's written parameter types or body may give a type
		// parameter another type of its own (`(x float64) => x` filling
		// `func(B) B`, `(n) => toFloat(n)` filling `func(int) U`), which Go
		// binds over the constant's.
		if rebind := t.weakConstLambdaBindings(expr, *ft, tps, typeSubst); len(rebind) > 0 {
			maps.Copy(typeSubst, rebind)
			if probe, ok, _ := try(); ok {
				for tp := range rebind {
					delete(weak, tp)
				}
				t.operandMismatches = start
				return probe, nil
			}
			for tp := range rebind {
				typeSubst[tp] = weak[tp]
			}
			expr, _, err = try()
		}
		return expr, err
	}
	if err != nil && !isConstMisfit(err) {
		return expr, err
	}
	// The number types the mixes met are candidates too: the lambda's body
	// may bring one (`acc + toFloat(n)`, `Some(toFloat(n))`). A constant the
	// default type cannot hold for its fraction (GALA-E0091, `x * 2.5`)
	// brings float64; one out of the integer's range is left an error.
	met := t.mismatchTypes
	if isConstMisfit(err) && strings.Contains(err.Error(), notWholeNumber) {
		met = append(slices.Clone(met), transpiler.BasicType{Name: "float64"})
	}
	for _, tp := range tps {
		def := weak[tp]
		for _, candidate := range t.weakConstCandidates(*ft, tps, def, met) {
			typeSubst[tp] = candidate
			if probe, ok, _ := try(); ok {
				// Its body may then give another its own type, as a clean
				// lowering's may (`(x) => toFloat(2) + x` filling `func(V)
				// U`: V float64 makes the body, and so U, float64).
				others := slices.DeleteFunc(slices.Clone(tps), func(o string) bool { return o == tp })
				if rebind := t.weakConstLambdaBindings(probe, *ft, others, typeSubst); len(rebind) > 0 {
					was := make(typeSubstMap, len(rebind))
					for o := range rebind {
						was[o] = typeSubst[o]
					}
					maps.Copy(typeSubst, rebind)
					if again, ok, _ := try(); ok {
						delete(weak, tp)
						for o := range rebind {
							delete(weak, o)
						}
						t.operandMismatches = start
						return again, nil
					}
					maps.Copy(typeSubst, was)
					if probe, ok, _ = try(); !ok {
						continue
					}
				}
				delete(weak, tp)
				t.operandMismatches = start
				return probe, nil
			}
		}
		typeSubst[tp] = def
	}
	expr, _, err = try()
	return expr, err
}

// weakConstLambdaBindings is what lit, a lowered lambda filling a function
// of type ft, binds those of tps to, where that differs from typeSubst's
// binding: first through the types its parameters are written with
// (`(x float64) => x` filling `func(B) B`), then, for those ft's one result
// names, through its body, from each value it returns that has a type of
// its own (`toFloat(n)`, or `v` of `(acc, v) => v` filling `func(U, float64)
// U`, not an untyped constant, which takes the result's type) and is no value
// of the bound type, as the lowering typed it (lowerResultAgainst). The first
// to bind one wins. Nil when lit is no function literal.
func (t *galaASTTransformer) weakConstLambdaBindings(lit ast.Expr, ft transpiler.FuncType, tps []string, typeSubst typeSubstMap) map[string]transpiler.Type {
	fn, ok := ast.Unparen(lit).(*ast.FuncLit)
	if !ok || fn.Body == nil {
		return nil
	}
	var out map[string]transpiler.Type
	bind := func(slot, typ transpiler.Type) {
		if transpiler.ContainsUnusable(typ) || typ.IsAny() || t.mentionsUnboundTypeParam(typ) {
			return
		}
		bound := make(map[string]transpiler.Type)
		t.unifyGoParam(slot, typ, tps, bound)
		for tp, b := range bound {
			_, seen := out[tp]
			was, ok := typeSubst[tp]
			if seen || !ok || transpiler.IsUnusableOrAny(b) || t.sameUnaliased(b, was) {
				continue
			}
			if out == nil {
				out = make(map[string]transpiler.Type)
			}
			out[tp] = b
		}
	}
	// A parameter lowered with no written type takes the slot's, so binds
	// nothing new.
	if actual, ok := t.lambdaActualFuncType(fn).(transpiler.FuncType); ok && len(actual.Params) == len(ft.Params) {
		for i, p := range ft.Params {
			if typeMentionsTypeParam(p, tps) {
				bind(p, actual.Params[i])
			}
		}
	}
	if len(ft.Results) != 1 {
		return out
	}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			if len(n.Results) != 1 || t.isUntypedConstArg(n.Results[0]) {
				return true
			}
			bind(ft.Results[0], t.probeExprType(n.Results[0]))
		}
		return true
	})
	return out
}

// isConstMisfit reports whether err is GALA-E0091.
func isConstMisfit(err error) bool {
	var se *galaerr.SemanticError
	return errors.As(err, &se) && se.Code == galaerr.CodeConstantMisfit
}

// weakConstCandidates lists the number types among the parameters of ft that
// name none of tps, then those of met (the types a probe's mixes met), in
// order, that a constant of default type def converts to: any number type
// for an integer constant, a float type for a float one.
func (t *galaASTTransformer) weakConstCandidates(ft transpiler.FuncType, tps []string, def transpiler.Type, met []transpiler.Type) []transpiler.Type {
	_, defKind, _ := t.resolveScalar(def)
	var out []transpiler.Type
	for _, p := range slices.Concat(ft.Params, met) {
		same := func(o transpiler.Type) bool { return canonicalScalar(o.String()) == canonicalScalar(p.String()) }
		if typeMentionsTypeParam(p, tps) || same(def) || slices.ContainsFunc(out, same) {
			continue
		}
		_, kind, via := t.resolveScalar(p)
		switch {
		case via != nil:
		case kind == scalarFloat, (kind == scalarInt || kind == scalarUint) && defKind != scalarFloat:
			out = append(out, p)
		}
	}
	return out
}

// isConstOperator reports whether tok is an arithmetic, bitwise or ordering
// operator, whose untyped constant operand takes its type from the other.
func isConstOperator(tok token.Token) bool {
	switch tok {
	case token.ADD, token.SUB, token.MUL, token.QUO, token.REM,
		token.AND, token.OR, token.XOR, token.AND_NOT,
		token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
		return true
	}
	return false
}

// constValue is the value of expr, an untyped numeric constant built from
// literals (see untypedNumericConstDefault), or nil when it is not one.
func constValue(expr ast.Expr) constant.Value {
	switch e := expr.(type) {
	case *ast.BasicLit:
		switch e.Kind {
		case token.INT, token.FLOAT, token.CHAR:
			if v := constant.MakeFromLiteral(e.Value, e.Kind, 0); v.Kind() != constant.Unknown {
				return v
			}
		}
	case *ast.ParenExpr:
		return constValue(e.X)
	case *ast.UnaryExpr:
		x := constValue(e.X)
		if x != nil && (e.Op == token.ADD || e.Op == token.SUB || e.Op == token.XOR && x.Kind() == constant.Int) {
			return constant.UnaryOp(e.Op, x, 0)
		}
	case *ast.BinaryExpr:
		x, y := constValue(e.X), constValue(e.Y)
		if x == nil || y == nil {
			return nil
		}
		switch e.Op {
		case token.ADD, token.SUB, token.MUL:
			return constant.BinaryOp(x, e.Op, y)
		case token.QUO:
			if constant.Sign(y) == 0 {
				return nil
			}
			if x.Kind() == constant.Int && y.Kind() == constant.Int {
				return constant.BinaryOp(x, token.QUO_ASSIGN, y)
			}
			return constant.BinaryOp(x, e.Op, y)
		case token.REM:
			if x.Kind() == constant.Int && y.Kind() == constant.Int && constant.Sign(y) != 0 {
				return constant.BinaryOp(x, e.Op, y)
			}
		case token.AND, token.OR, token.XOR, token.AND_NOT:
			if x.Kind() == constant.Int && y.Kind() == constant.Int {
				return constant.BinaryOp(x, e.Op, y)
			}
		case token.SHL, token.SHR:
			// A constant shift is an integer, of a left operand Go converts
			// to one (`1.0 << 3`).
			x, y = constant.ToInt(x), constant.ToInt(y)
			if x.Kind() != constant.Int || y.Kind() != constant.Int {
				return nil
			}
			if n, ok := constant.Uint64Val(y); ok && n <= maxConstShift {
				return constant.Shift(x, e.Op, uint(n))
			}
		}
	}
	return nil
}

// maxConstShift is the largest count Go shifts a constant by.
const maxConstShift = 1074

// notWholeNumber is intConstMisfit's reason for a constant with a fraction,
// which lowerLambdaOverWeakConst reads to try float64.
const notWholeNumber = "it is not a whole number"

// intConstMisfit says why the integer type name cannot hold the constant v,
// as Go requires of an untyped constant; "" when it can.
func intConstMisfit(v constant.Value, name string) string {
	i := constant.ToInt(v)
	if i.Kind() != constant.Int {
		return notWholeNumber
	}
	lo, hi, ok := intRange(name)
	if ok && (constant.Compare(i, token.LSS, lo) || constant.Compare(i, token.GTR, hi)) {
		return "it is out of the range of " + name
	}
	return ""
}

// floatConstMisfit says why the float type name cannot hold the constant v:
// it rounds to an infinity. "" when it can.
func floatConstMisfit(v constant.Value, name string) string {
	f, _ := constant.Float64Val(v)
	if name == "float32" {
		f32, _ := constant.Float32Val(v)
		f = float64(f32)
	}
	if math.IsInf(f, 0) {
		return "it is out of the range of " + name
	}
	return ""
}

// intRange is the range of the predeclared integer type name, with int and
// uint 64 bits wide.
func intRange(name string) (lo, hi constant.Value, ok bool) {
	signed := func(bits uint) (constant.Value, constant.Value, bool) {
		one := constant.MakeInt64(1)
		hi := constant.BinaryOp(constant.Shift(one, token.SHL, bits-1), token.SUB, one)
		return constant.UnaryOp(token.SUB, constant.Shift(one, token.SHL, bits-1), 0), hi, true
	}
	unsigned := func(bits uint) (constant.Value, constant.Value, bool) {
		one := constant.MakeInt64(1)
		return constant.MakeInt64(0), constant.BinaryOp(constant.Shift(one, token.SHL, bits), token.SUB, one), true
	}
	switch name {
	case "int8":
		return signed(8)
	case "int16":
		return signed(16)
	case "int32", "rune":
		return signed(32)
	case "int", "int64":
		return signed(64)
	case "uint8", "byte":
		return unsigned(8)
	case "uint16":
		return unsigned(16)
	case "uint32":
		return unsigned(32)
	case "uint", "uint64", "uintptr":
		return unsigned(64)
	}
	return nil, nil, false
}
