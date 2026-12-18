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
// reassigns. The parameter's value is carried between iterations in a
// temporary, which the loop steps assign instead:
//
//	_tmp_2 := n
//	for {
//		n := _tmp_2
//		_ = n
//		...
//		_tmp_2 = _tmp_1
//		continue
//	}
//
// The `_ = n` keeps a parameter carried for a name it only seems to read (a
// closure's own binding of the name) from being unused. mark, the line marker
// of the function's expression, leads the carriers and the iteration's
// variables. It returns the statements of the function's body.
func (t *galaASTTransformer) carryCapturedParams(loop *ast.ForStmt, tc *tailCtx, mark ast.Stmt) []ast.Stmt {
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
		before = append(before, &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{t.carriedRef(name)}})
		top = append(top,
			&ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(name)}, Tok: token.DEFINE, Rhs: []ast.Expr{ast.NewIdent(tmp)}},
			&ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent("_")}, Tok: token.ASSIGN, Rhs: []ast.Expr{t.carriedRef(name)}})
	}
	for _, step := range tc.steps {
		for i, l := range step.Lhs {
			if tmp, ok := carrier[l.(*ast.Ident).Name]; ok {
				step.Lhs[i] = ast.NewIdent(tmp)
			}
		}
	}
	loop.Body.List = append(markedStmts(mark, top...), loop.Body.List...)
	return append(markedStmts(mark, before...), loop)
}

// carriedRef is a reference to the parameter name, or to its iteration's
// variable, renamed with it by name hygiene.
func (t *galaASTTransformer) carriedRef(name string) *ast.Ident {
	id := ast.NewIdent(name)
	if shadowsGeneratedName(name) {
		t.recordLocalRef(id)
	}
	return id
}

// carryCaptured adds to tc.carried the parameters that something in e, an
// expression or a statement, can keep past e's evaluation: a function
// literal or goroutine reading the parameter, its address (`&n`, as a
// lowered generic method takes it), or a pointer-receiver method value over
// it or a field of it (`c.Count`), or a call of one, which take its address
// where they stand and may keep it.
// With unknownBinds, a selector on it whose operand's methods are unknown
// counts too. A function literal called on the spot (an if-expression or
// match lowered in the condition) keeps nothing itself; its body is searched
// in turn.
func (t *galaASTTransformer) carryCaptured(e ast.Node, tc *tailCtx, unknownBinds bool) {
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
				if name, ok := param(f.X); ok {
					if takes, _ := t.operandAddressed(f); takes {
						tc.carried[name] = true
					}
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
				if takes, known := t.operandAddressed(n); takes || !known && unknownBinds {
					tc.carried[name] = true
				}
			}
		}
		return true
	}
	ast.Inspect(e, walk)
}

// operandAddressed is receiverAddressed for the method sel selects, looked up
// on its operand's type and on every type that names through its aliases: a
// type named after another (`type Tally Counter`) has the other's methods as
// well as its own, and so on down the chain.
func (t *galaASTTransformer) operandAddressed(sel *ast.SelectorExpr) (takes, known bool) {
	typ := t.getExprTypeName(sel.X)
	if typ == nil || transpiler.IsUnusable(typ) {
		return t.receiverAddressed(typ, sel.Sel.Name)
	}
	visit := func(hop transpiler.Type) bool {
		hopTakes, hopKnown := t.receiverAddressed(hop, sel.Sel.Name)
		takes, known = takes || hopTakes, known || hopKnown
		return takes
	}
	end := t.walkAliasChain(typ, visit)
	visit(end)
	if u, ok := t.unaliasedType(end, nil); ok && u != nil {
		visit(u)
	}
	return takes, known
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
