package transformer

import (
	"fmt"
	"go/ast"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// checkTypeParamArgsAgree rejects a call of fm, a generic GALA function,
// two of whose arguments fill parameters typed by the same bare type
// parameter with values of different predeclared types (GALA-E0152):
// `both(Limit, z)` for `both[T any](a T, b T)`, Limit an int and z a
// float64. Go infers the type parameter from the first and rejects the
// other. Only a value whose type the transformer knows as Go does
// (certainExpr) and is a predeclared one counts, so two such types are never
// unified by Go: an untyped constant, an interface, a defined type and a
// value of uncertain type are left to the other checks. A call writing its
// type arguments, and a variadic parameter, are not checked.
func (t *galaASTTransformer) checkTypeParamArgsAgree(fun ast.Expr, c callSrc, args []ast.Expr, named map[string]ast.Expr, fm *transpiler.FunctionMetadata) error {
	if !typeParamTypesTwoParams(fm) {
		return nil
	}
	if _, written := splitCallFunTypeArgs(fun); len(written) > 0 {
		return nil
	}
	type firstArg struct {
		typ transpiler.Type
		arg argSrc
	}
	first := make(map[string]firstArg)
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
		tp, bare := bareTypeParamAt(fm, pi)
		if expr == nil || !bare || a.spread() || t.isUntypedConstArg(expr) || !t.certainExpr(expr) {
			continue
		}
		typ := t.getExprTypeName(expr)
		if !isPredeclaredValueType(typ) {
			continue
		}
		was, seen := first[tp]
		if !seen {
			first[tp] = firstArg{typ, a}
			continue
		}
		if canonicalScalar(was.typ.String()) == canonicalScalar(typ.String()) {
			continue
		}
		v, err := t.argContent(a)
		w, werr := t.argContent(was.arg)
		if err != nil || werr != nil || !v.at().ok() || !w.at().ok() {
			continue
		}
		at, wasText := v.at(), w.at().sourceText()
		// Only a number converts to another number type.
		hint := "pass values of one type"
		if isNumericPrimitive(typ.String()) && isNumericPrimitive(was.typ.String()) {
			hint = fmt.Sprintf("convert one of them so both are the same type (e.g. `%s(%s)`)", displayType(typ), wasText)
		}
		r := at.rng()
		return spanErrorAt(galaerr.CodeTypeParamArgsDisagree, r, r,
			fmt.Sprintf("%s is %s, but %s of %s is already %s from %s: Go infers %s from the first and converts no argument to it", at.sourceText(), withArticle(displayType(typ)), tp, fm.Name, withArticle(displayType(was.typ)), wasText, tp),
			hint)
	}
	return nil
}

// bareTypeParamAt is the type parameter of fm that parameter pi is typed
// by, when that is a bare one and pi is not fm's variadic parameter.
func bareTypeParamAt(fm *transpiler.FunctionMetadata, pi int) (string, bool) {
	if pi < 0 || pi >= len(fm.ParamTypes) || fm.Variadic && pi == len(fm.ParamTypes)-1 {
		return "", false
	}
	tp := fm.ParamTypes[pi].String()
	return tp, slices.Contains(fm.TypeParams, tp)
}

// typeParamTypesTwoParams reports whether some type parameter of fm types
// two of its parameters bare (bareTypeParamAt): only then can two arguments
// give it two types.
func typeParamTypesTwoParams(fm *transpiler.FunctionMetadata) bool {
	seen := make(map[string]bool, len(fm.TypeParams))
	for pi := range fm.ParamTypes {
		if tp, bare := bareTypeParamAt(fm, pi); bare {
			if seen[tp] {
				return true
			}
			seen[tp] = true
		}
	}
	return false
}
