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
		if typedErr != nil || t.readsUnbound(typed) || !t.fillsGoFunc(v.expr, typed, ft) {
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

// fillsGoFunc reports whether expr, the argument e written with a `_` and lowered
// for a parameter of type ft, can fill it. A placeholder lambda gives a function
// just where that is the result: `adder(_)`, which gives one, does not fill a
// `func(int) int`. For a function without a result it must be what the body of a
// lambda may be there (dropsValue).
func (t *galaASTTransformer) fillsGoFunc(e exprSrc, expr ast.Expr, ft *transpiler.FuncType) bool {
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
				t.currentScope.vals[name.Name], t.currentScope.valTypes[name.Name] = false, bodyParamType(ft, i)
			}
			i++
		}
	}
	return !slices.ContainsFunc(lit.Body.List, func(stmt ast.Stmt) bool {
		switch s := stmt.(type) {
		case *ast.ExprStmt:
			call, isCall := s.X.(*ast.CallExpr)
			return isCall && len(ft.Results) == 0 && t.dropsValue(e, call, ft)
		case *ast.ReturnStmt:
			if len(s.Results) == 0 {
				return false
			}
			if len(ft.Results) == 0 {
				return true
			}
			want, have := ft.Results[0], t.getExprTypeNameManual(s.Results[0])
			if transpiler.IsUnusableOrAny(want) || transpiler.IsUnusableOrAny(have) {
				return false
			}
			if _, isIface := t.interfaceMethodNames(want); isIface {
				return false // which a function type may implement
			}
			return t.isFunction(have) != t.isFunction(want)
		}
		return false
	})
}

// bodyParamType is the type parameter i of a function literal for ft has in its
// body: a slice for the variadic one.
func bodyParamType(ft *transpiler.FuncType, i int) transpiler.Type {
	if ft.IsVariadicParam(i) {
		return transpiler.ArrayType{Elem: ft.Params[i]}
	}
	return ft.Params[i]
}

func (t *galaASTTransformer) isFunction(typ transpiler.Type) bool {
	return !transpiler.IsUnusableOrAny(typ) && t.resolveTranspilerTypeAsFuncType(typ) != nil
}

// dropsValue reports whether call, the body of the placeholder lambda e lowers to
// for ft, a function without a result, gives a value that is lost and was not a
// call made for its effect: a function, a conversion, the read of a val or a field,
// or what an explicit lambda with an if or a match as its body is rejected for, a
// plain value in a branch or the error of a call.
func (t *galaASTTransformer) dropsValue(e exprSrc, call *ast.CallExpr, ft *transpiler.FuncType) bool {
	if _, branches := t.branchingCalls[call]; branches {
		return !t.fillsAsLambdaBody(e, ft)
	}
	return t.isFunction(t.getExprTypeNameManual(call)) || t.convertsValue(call) ||
		isZeroArgGetCall(call) && t.isUnwrittenValRead(e)
}

// fillsAsLambdaBody reports whether e, an if or a match, lowers as the body of a
// lambda for ft, a function without a result: on trial, nothing of it is kept.
func (t *galaASTTransformer) fillsAsLambdaBody(e exprSrc, ft *transpiler.FuncType) bool {
	count := len(newPlaceholderTakes(e).index)
	if count > len(ft.Params) {
		return true
	}
	types := make([]transpiler.Type, count)
	for i := range types {
		types[i] = bodyParamType(ft, i)
		if i > 0 && types[i].String() != types[0].String() {
			return true // no one type of `_` to lower it with
		}
	}
	temps := t.tempVarCount
	defer func() { t.tempVarCount = temps }()
	defer t.trialCheckpoint()()
	t.bindPlaceholderScope(e, placeholderScopeType(types))
	body, err := t.transformVoidExpressionBody(e, lambdaDiscardHint)
	if err != nil || t.checkDiscardedErrors(body, 0, 0) != nil {
		return false
	}
	converts := false
	ast.Inspect(body, func(n ast.Node) bool {
		if s, ok := n.(*ast.ExprStmt); ok {
			call, isCall := ast.Unparen(s.X).(*ast.CallExpr)
			converts = converts || isCall && t.convertsValue(call)
		}
		return !converts
	})
	return !converts
}

// convertsValue reports whether call is a conversion, one to `any` included, which
// Go does not take for a statement.
func (t *galaASTTransformer) convertsValue(call *ast.CallExpr) bool {
	if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok && id.Name == "any" && len(call.Args) == 1 {
		return t.bindingScope(id.Name) == nil
	}
	return t.isConversion(call)
}
