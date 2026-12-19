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
	if len(args)+len(named) < 2 {
		return nil
	}
	if _, written := splitCallFunTypeArgs(fun); len(written) > 0 {
		return nil
	}
	type firstArg struct {
		typ  transpiler.Type
		text string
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
		if expr == nil || pi < 0 || pi >= len(fm.ParamTypes) || a.spread() || fm.Variadic && pi == len(fm.ParamTypes)-1 {
			continue
		}
		tp := fm.ParamTypes[pi].String()
		if !slices.Contains(fm.TypeParams, tp) || t.isUntypedConstArg(expr) || !t.certainExpr(expr) {
			continue
		}
		typ := t.getExprTypeName(expr)
		if !isPredeclaredValueType(typ) {
			continue
		}
		v, err := t.argContent(a)
		if err != nil || !v.at().ok() {
			continue
		}
		at := v.at()
		was, seen := first[tp]
		if !seen {
			first[tp] = firstArg{typ, at.sourceText()}
			continue
		}
		if predeclaredIdentity(was.typ) == predeclaredIdentity(typ) {
			continue
		}
		r := at.rng()
		return spanErrorAt(galaerr.CodeTypeParamArgsDisagree, r, r,
			fmt.Sprintf("%s is %s, but %s of %s is already %s from %s: Go infers %s from the first and converts no argument to it", at.sourceText(), withArticle(displayType(typ)), tp, fm.Name, withArticle(displayType(was.typ)), was.text, tp),
			fmt.Sprintf("convert one of them so both are the same type (e.g. `%s(%s)`)", displayType(typ), was.text))
	}
	return nil
}

// predeclaredIdentity is the name of typ, a predeclared type, with Go's
// predeclared aliases spelled as the types they stand for: `byte` is
// `uint8` and `rune` is `int32`.
func predeclaredIdentity(typ transpiler.Type) string {
	switch name := typ.String(); name {
	case "byte":
		return "uint8"
	case "rune":
		return "int32"
	default:
		return name
	}
}
