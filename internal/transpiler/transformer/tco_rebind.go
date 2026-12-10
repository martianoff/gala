package transformer

import (
	"go/ast"
	"go/token"
	"slices"

	"martianoff/gala/internal/transpiler"
)

// carryCapturedParams gives every iteration of loop, the rewritten body of a
// self-tail-recursive function, its own variable for each parameter in
// tc.carried, as each call of the recursion has its own: a closure, method
// value or address taken in the iteration then reaches that iteration's
// variable, written or read later in it, not the one a later iteration
// reassigns. The parameter's value is carried between
// iterations in a temporary, which the loop steps assign instead:
//
//	_tmp_2 := n
//	for {
//		n := _tmp_2
//		...
//		_tmp_2 = _tmp_1
//		continue
//	}
//
// It returns the statements of the function's body.
func (t *galaASTTransformer) carryCapturedParams(loop *ast.ForStmt, tc *tailCtx) []ast.Stmt {
	if len(tc.carried) == 0 {
		return []ast.Stmt{loop}
	}
	var before, top []ast.Stmt
	carrier := map[string]string{}
	for _, name := range tc.paramNames {
		if !tc.carried[name] {
			continue
		}
		tmp := t.nextTempVar()
		carrier[name] = tmp
		param := ast.NewIdent(name)
		if shadowsGeneratedName(name) {
			t.recordLocalRef(param) // the parameter, renamed by name hygiene
		}
		before = append(before, &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{param}})
		top = append(top, &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(name)}, Tok: token.DEFINE, Rhs: []ast.Expr{ast.NewIdent(tmp)}})
	}
	for _, step := range tc.steps {
		for i, l := range step.Lhs {
			if tmp, ok := carrier[l.(*ast.Ident).Name]; ok {
				step.Lhs[i] = ast.NewIdent(tmp)
			}
		}
	}
	loop.Body.List = append(top, loop.Body.List...)
	return append(before, loop)
}

// carryCaptured adds to tc.carried the parameters that something in e can
// keep past e's evaluation: a function literal or goroutine reading the
// parameter, its address (`&n`, as a lowered generic method takes it), a
// pointer-receiver method value over it or a field of it (`c.Count`), which
// binds its address where it stands, or a call of a pointer-receiver method
// on it returning a pointer or a function, which may hold that address
// (`c.Self()`). With unknownBinds, a selector on it whose operand's methods
// are unknown counts too. A function literal called on the spot (an
// if-expression or match lowered in the condition) keeps nothing itself; its
// body is searched in turn.
func (t *galaASTTransformer) carryCaptured(e ast.Expr, tc *tailCtx, unknownBinds bool) {
	names := slices.DeleteFunc(slices.Clone(tc.paramNames), func(name string) bool { return name == "_" })
	// param is the parameter the path e is rooted at, untyped first: a
	// selector through a pointer roots at the pointee instead, which the
	// parameter's reassignment leaves alone.
	param := func(e ast.Expr) (string, bool) {
		id, ok := pathRootIdent(e)
		if !ok || !slices.Contains(names, id.Name) || t.selectsThroughPointerOn(e) {
			return "", false
		}
		return id.Name, true
	}
	var walk func(ast.Node) bool
	walk = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit, *ast.GoStmt:
			for _, name := range names {
				if nodeReadsName(n, name) {
					tc.carried[name] = true
				}
			}
			return false
		case *ast.UnaryExpr:
			if name, ok := param(n.X); ok && n.Op == token.AND {
				tc.carried[name] = true
			}
		case *ast.CallExpr:
			fun := ast.Unparen(n.Fun)
			switch f := fun.(type) {
			case *ast.FuncLit:
				ast.Inspect(f.Body, walk)
			case *ast.SelectorExpr:
				// A method called here, not a method value.
				if name, ok := param(f.X); ok && t.mayKeepReceiver(n, f) {
					tc.carried[name] = true
				}
				ast.Inspect(f.X, walk)
			default:
				ast.Inspect(fun, walk)
			}
			for _, a := range n.Args {
				ast.Inspect(a, walk)
			}
			return false
		case *ast.SelectorExpr:
			if name, ok := param(n.X); ok {
				if takes, known := t.receiverAddressed(t.operandType(n.X), n.Sel.Name); takes || !known && unknownBinds {
					tc.carried[name] = true
				}
			}
		}
		return true
	}
	ast.Inspect(e, walk)
}

// mayKeepReceiver reports whether call, a call of the method sel, takes its
// operand's address and returns a pointer or a function, which may hold it.
func (t *galaASTTransformer) mayKeepReceiver(call *ast.CallExpr, sel *ast.SelectorExpr) bool {
	if takes, _ := t.receiverAddressed(t.operandType(sel.X), sel.Sel.Name); !takes {
		return false
	}
	result := t.getExprTypeName(call)
	if result == nil || transpiler.IsUnusable(result) {
		return false
	}
	_, isPtr := result.(transpiler.PointerType)
	return isPtr || t.resolveTranspilerTypeAsFuncType(result) != nil
}

// operandType is the type of e, a selector's operand, through the aliases
// that name it, where its methods are declared.
func (t *galaASTTransformer) operandType(e ast.Expr) transpiler.Type {
	typ := t.getExprTypeName(e)
	if typ == nil || transpiler.IsUnusable(typ) {
		return typ
	}
	if u, ok := t.unaliasedType(typ, nil); ok && u != nil {
		return u
	}
	return typ
}

// selectsThroughPointerOn reports whether the path e selects a field through
// a pointer on the way to its root.
func (t *galaASTTransformer) selectsThroughPointerOn(e ast.Expr) bool {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			if typ := t.getExprTypeName(x.X); typ != nil && t.selectsThroughPointer(typ) {
				return true
			}
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		default:
			return false
		}
	}
}
