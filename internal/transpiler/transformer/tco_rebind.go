package transformer

import (
	"go/ast"
	"go/token"
	"slices"
)

// rebindCapturedParams makes the closures in cond, the lowered condition of
// an if on the way to a loop step, see the parameters as they are in this
// iteration. The step reassigns the parameters, so a closure kept past the
// iteration (registered, or run by a Future) would otherwise see a later
// call's values, not those of its own call as under the real recursion.
//
// cond is evaluated in a function taking a copy of each parameter it
// captures, called where cond stood:
//
//	reg(func() int { return n }) || n == 0
//
// becomes
//
//	func(n int) bool { return reg(func() int { return n }) || n == 0 }(n)
//
// A condition that captures no parameter is left as it is. It reports false
// where it cannot rebind — cond is not a plain bool, takes a parameter's
// address, or captures one whose name or type the body cannot spell — and the
// function then keeps its real recursion.
func (t *galaASTTransformer) rebindCapturedParams(cond *ast.Expr, tc *tailCtx) bool {
	captured := t.capturedParams(*cond, tc.paramNames)
	if len(captured) == 0 {
		return true
	}
	if typ := t.getExprTypeName(*cond); typ == nil || typ.String() != "bool" || takesAddressOfAny(*cond, tc.paramNames) {
		return false
	}
	var params []*ast.Field
	var args []ast.Expr
	for i, name := range tc.paramNames {
		if !captured[name] {
			continue
		}
		if shadowsGeneratedName(name) || namesAny(tc.paramTypes[i], tc.hiding) {
			return false
		}
		params = append(params, &ast.Field{Names: []*ast.Ident{ast.NewIdent(name)}, Type: tc.paramTypes[i]})
		args = append(args, ast.NewIdent(name))
	}
	*cond = &ast.CallExpr{
		Fun: &ast.FuncLit{
			Type: &ast.FuncType{
				Params:  &ast.FieldList{List: params},
				Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("bool")}}},
			},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{*cond}}}},
		},
		Args: args,
	}
	return true
}

// capturedParams is the set of names, among the parameter names names, that
// something in e can keep past e's evaluation: a function literal or
// goroutine reading the parameter, or a method value over it (`c.Count`),
// which binds it where it stands. A function literal called on the spot (an
// if-expression or match lowered in the condition) keeps nothing itself; its
// body is searched in turn.
func (t *galaASTTransformer) capturedParams(e ast.Expr, names []string) map[string]bool {
	captured := map[string]bool{}
	var walk func(ast.Node) bool
	walk = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit, *ast.GoStmt:
			for _, name := range names {
				if nodeReadsName(n, name) {
					captured[name] = true
				}
			}
			return false
		case *ast.CallExpr:
			fun := ast.Unparen(n.Fun)
			switch f := fun.(type) {
			case *ast.FuncLit:
				ast.Inspect(f.Body, walk)
			case *ast.SelectorExpr:
				// A method called here, not a method value.
				ast.Inspect(f.X, walk)
			default:
				ast.Inspect(fun, walk)
			}
			for _, a := range n.Args {
				ast.Inspect(a, walk)
			}
			return false
		case *ast.SelectorExpr:
			if id, ok := ast.Unparen(n.X).(*ast.Ident); ok && slices.Contains(names, id.Name) &&
				t.resolveTranspilerTypeAsFuncType(t.getExprTypeName(n)) != nil {
				captured[id.Name] = true
			}
		}
		return true
	}
	ast.Inspect(e, walk)
	return captured
}

// takesAddressOfAny reports whether e takes the address of one of names
// (`&n`): a copy of the parameter would not be the variable that pointer
// writes.
func takesAddressOfAny(e ast.Expr, names []string) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if u, ok := n.(*ast.UnaryExpr); ok && u.Op == token.AND {
			if id, ok := ast.Unparen(u.X).(*ast.Ident); ok && slices.Contains(names, id.Name) {
				found = true
			}
		}
		return !found
	})
	return found
}
