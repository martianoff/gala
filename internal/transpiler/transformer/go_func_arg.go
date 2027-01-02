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
// that does not settle v either, nothing of it is kept: v stays as it was lowered
// first, for the error it had.
//
// An argument that settles so is lowered three times, and one that does not,
// twice: v may hold others that settle no better, each of which would otherwise
// multiply the work of the one around it.
func (t *galaASTTransformer) lowerByGoParam(v argValue, sig *transpiler.GoFuncSignature, i int, lower func() (ast.Expr, error), against func(transpiler.Type) (ast.Expr, error)) (ast.Expr, error) {
	ft := t.goFuncParam(v, sig, i)
	if ft == nil {
		return lower()
	}
	param := goSigParamType(sig, i)
	undoFirst := t.trialCheckpoint()
	expr, err := lower()
	switch {
	case err != nil && v.lambda.ok() && isUntypedLambdaParam(err):
		// It stopped at the lambda's own parameter.
		undoFirst()
		typed, typedErr := against(param)
		if typedErr != nil {
			undoFirst()
			return nil, err
		}
		return typed, nil
	case err == nil && !v.lambda.ok() && t.readsUnbound(expr):
		undoSecond := t.trialCheckpoint()
		typed, typedErr := against(param)
		if typedErr != nil || t.readsUnbound(typed) || !t.fillsGoFunc(typed, ft) {
			undoSecond()
			return expr, nil
		}
		undoFirst()
		return against(param)
	}
	return expr, err
}

// goFuncParam is the function type of the parameter i of sig when v, an argument
// for it, is a lambda or may be a placeholder lambda; nil otherwise, for a generic
// sig, whose arguments bind its type parameters, for a lambda with each of its
// types written, which another type does not change, and for a placeholder where
// the function has several results, which its one value does not give.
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
		if slices.ContainsFunc(v.lambda.params(), func(p paramDecl) bool { return !p.typ.ok() }) {
			return ft
		}
		return nil
	case len(ft.Results) <= 1 && t.isPlaceholderLambdaArg(v.expr, param):
		return ft
	}
	return nil
}

// isUntypedLambdaParam reports whether err is GALA-E0033: a lambda's parameter
// found no type.
func isUntypedLambdaParam(err error) bool {
	var se *galaerr.SemanticError
	return errors.As(err, &se) && se.Code == galaerr.CodeUntypedLambdaParam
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
// without a result must not return a value, and it gives a function just where
// that is the result: `adder(_)`, which gives one, does not fill a `func(int) int`,
// nor a `func(int)`, which would drop it. Any other call for a function without a
// result is made for its effect, as a lambda's is (madeForEffect).
func (t *galaASTTransformer) fillsGoFunc(expr ast.Expr, ft *transpiler.FuncType) bool {
	lit, ok := ast.Unparen(expr).(*ast.FuncLit)
	if !ok {
		return true
	}
	// The types below are read with the placeholders' in scope, as in the body.
	t.pushScope()
	defer t.popScope()
	i := 0
	for _, field := range lit.Type.Params.List {
		for _, name := range field.Names {
			if i < len(ft.Params) {
				// Not by addVar, which would record a name of the program's.
				t.currentScope.vals[name.Name], t.currentScope.valTypes[name.Name] = false, ft.Params[i]
			}
			i++
		}
	}
	return !slices.ContainsFunc(lit.Body.List, func(stmt ast.Stmt) bool {
		if s, isExpr := stmt.(*ast.ExprStmt); isExpr && len(ft.Results) == 0 {
			call, isCall := s.X.(*ast.CallExpr)
			if !isCall {
				return false // a line marker
			}
			if !t.madeForEffect(call) {
				return true
			}
			have := t.getExprTypeNameManual(call)
			return !transpiler.IsUnusableOrAny(have) && t.resolveTranspilerTypeAsFuncType(have) != nil
		}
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

// madeForEffect reports whether expr, lowered as a statement, is a call, whose
// value may be dropped, and no value computed for its own sake: a conversion, or an
// if or match, lowered to a function literal called at once, that gives a value
// other than that of such a call in one of its branches.
func (t *galaASTTransformer) madeForEffect(expr ast.Expr) bool {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok || t.isConversion(call) {
		return false
	}
	lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit)
	if !ok {
		return true
	}
	effect := true
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // its returns are its own
		case *ast.ReturnStmt:
			for _, result := range n.Results {
				effect = effect && t.madeForEffect(result)
			}
		}
		return effect
	})
	return effect
}
