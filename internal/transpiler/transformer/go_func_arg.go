package transformer

import (
	"errors"
	"go/ast"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// A lambda or a placeholder lambda passed to Go is typed by the parameter it
// fills. Most are lowered so to begin with. Two are not: one for a parameter of a
// Go named function type (`type Fn func(int) int`) of a Go function, and a
// placeholder for any parameter of a Go method. They are lowered without the
// parameter first, as an argument with types of its own, or with a `_` that an
// enclosing placeholder lambda takes (`fs.ForEach(s.Use(_))`), needs nothing
// more. Only one that finds no type so is lowered again, against the parameter.

// lowerByGoParam is the result of lower, the lowering of v, the argument of a call
// of the Go function or method sig that fills its parameter i, without that
// parameter's type. When v is a lambda whose parameter found no type
// (GALA-E0033), or is written with a `_` that nothing binds (GALA-E0139, which the
// finished file reports), it is that of against with the parameter's type. When
// that does not settle v either, nothing of it is kept: v is lowered as it was,
// for the error it had.
func (t *galaASTTransformer) lowerByGoParam(v argValue, sig *transpiler.GoFuncSignature, i int, lower func() (ast.Expr, error), against func(transpiler.Type) (ast.Expr, error)) (ast.Expr, error) {
	ft := t.goFuncParam(v, sig, i)
	if ft == nil {
		return lower()
	}
	restore := t.trialCheckpoint()
	expr, err := lower()
	if !t.findsNoType(v, expr, err) {
		return expr, err
	}
	restore()
	typed, typedErr := against(goSigParamType(sig, i))
	if typedErr == nil && !t.readsUnbound(typed) && (v.lambda.ok() || t.fillsGoFunc(typed, ft)) {
		return typed, nil
	}
	restore()
	return lower()
}

// goFuncParam is the function type of the parameter i of sig when v, an argument
// for it, is a lambda or may be a placeholder lambda; nil otherwise, for a generic
// sig, whose arguments bind its type parameters, and for a placeholder where the
// function has several results, which its one value does not give.
func (t *galaASTTransformer) goFuncParam(v argValue, sig *transpiler.GoFuncSignature, i int) *transpiler.FuncType {
	if sig == nil || len(sig.TypeParams) > 0 || v.spread {
		return nil
	}
	param := goSigParamType(sig, i)
	ft := t.resolveTranspilerTypeAsFuncType(param)
	switch {
	case ft == nil:
		return nil
	case v.lambda.ok():
		return ft
	case len(ft.Results) <= 1 && t.isPlaceholderLambdaArg(v.expr, param):
		return ft
	}
	return nil
}

// findsNoType reports whether expr and err, what lowering v gave, say that v
// needs the type of the function it fills (lowerByGoParam).
func (t *galaASTTransformer) findsNoType(v argValue, expr ast.Expr, err error) bool {
	if err == nil {
		return !v.lambda.ok() && t.readsUnbound(expr)
	}
	var se *galaerr.SemanticError
	return v.lambda.ok() && errors.As(err, &se) && se.Code == galaerr.CodeUntypedLambdaParam
}

// readsUnbound reports whether expr, as lowered, reads a `_` that nothing binds
// (checkBlankReads).
func (t *galaASTTransformer) readsUnbound(expr ast.Expr) bool {
	if expr == nil || len(t.blankReads) == 0 {
		return false
	}
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == "_" {
			_, read := t.blankReads[id]
			found = found || read
		}
		return !found
	})
	return found
}

// fillsGoFunc reports whether expr, an argument written with a `_` and lowered
// for a parameter of type ft, can fill it. A placeholder lambda for a function
// without a result must not return a value, and it returns a function just where
// that is the result: the `_` of `adder(_)`, which gives a function, is no
// argument of the one a `func(int) int` takes.
func (t *galaASTTransformer) fillsGoFunc(expr ast.Expr, ft *transpiler.FuncType) bool {
	lit, ok := ast.Unparen(expr).(*ast.FuncLit)
	if !ok {
		return true
	}
	return !slices.ContainsFunc(lit.Body.List, func(stmt ast.Stmt) bool {
		ret, returns := stmt.(*ast.ReturnStmt)
		if !returns || len(ret.Results) == 0 {
			return false
		}
		if len(ft.Results) == 0 {
			return true
		}
		want, have := ft.Results[0], t.getExprTypeNameManual(ret.Results[0])
		return !transpiler.IsUnusableOrAny(want) && !transpiler.IsUnusableOrAny(have) &&
			(t.resolveTranspilerTypeAsFuncType(have) != nil) != (t.resolveTranspilerTypeAsFuncType(want) != nil)
	})
}
