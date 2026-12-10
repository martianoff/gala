package transformer

import (
	"go/ast"
	"go/token"
	"slices"

	"martianoff/gala/internal/transpiler"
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
// The function returns the condition's type, `bool` when it is unknown (Go
// takes nothing else as a condition). A condition that captures no parameter
// is left as it is. It reports false where it cannot rebind — the
// condition's or a captured parameter's type cannot be spelled in the body,
// or a `var` parameter is surely captured (cond may write it, through a
// pointer-receiver method or `&`, and a write to the copy would not reach the
// loop) — and the function then keeps its real recursion. A `var` parameter
// only perhaps captured, by a selector on an operand whose methods are
// unknown, is left uncopied.
func (t *galaASTTransformer) rebindCapturedParams(cond *ast.Expr, tc *tailCtx) bool {
	captured := t.capturedParams(*cond, tc.paramNames, true)
	var params []*ast.Field
	var args []ast.Expr
	for i, name := range tc.paramNames {
		how, ok := captured[name]
		if !ok {
			continue
		}
		if t.isMutableVar(name) {
			if how == capturePerhaps {
				continue
			}
			return false
		}
		if namesAny(tc.paramTypes[i], tc.hiding) {
			return false
		}
		arg := ast.NewIdent(name)
		if shadowsGeneratedName(name) {
			// The copy's parameter is renamed with the source's (see
			// renameShadowingLocals); the argument reads the source's.
			t.recordLocalRef(arg)
		}
		params = append(params, &ast.Field{Names: []*ast.Ident{ast.NewIdent(name)}, Type: tc.paramTypes[i]})
		args = append(args, arg)
	}
	if len(params) == 0 {
		return true
	}
	result := t.knownTypeExpr(t.getExprTypeName(*cond))
	if result == nil {
		result = ast.NewIdent("bool")
	}
	if namesAny(result, tc.hiding) {
		return false
	}
	*cond = &ast.CallExpr{
		Fun: &ast.FuncLit{
			Type: &ast.FuncType{
				Params:  &ast.FieldList{List: params},
				Results: &ast.FieldList{List: []*ast.Field{{Type: result}}},
			},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{*cond}}}},
		},
		Args: args,
	}
	return true
}

// capture is how surely something keeps a parameter (see capturedParams).
type capture int

const (
	// capturePerhaps: a selector on the parameter whose operand's methods are
	// unknown, which may be a method value.
	capturePerhaps capture = iota
	// captureSurely: anything else capturedParams reports.
	captureSurely
)

// capturedParams is the set of names, among the parameter names names, that
// something in e can keep past e's evaluation: a function literal or
// goroutine reading the parameter, its address (`&n`, as a lowered generic
// method value takes it), or a pointer-receiver method value over it or a
// field of it (`c.Count`), which binds its address where it stands. With
// unknownBinds, a selector whose operand's methods are unknown counts too, as
// capturePerhaps. A function literal called on the spot (an if-expression or
// match lowered in the condition) keeps nothing itself; its body is searched
// in turn.
func (t *galaASTTransformer) capturedParams(e ast.Expr, names []string, unknownBinds bool) map[string]capture {
	captured := map[string]capture{}
	note := func(name string, how capture) {
		if prev, ok := captured[name]; !ok || how > prev {
			captured[name] = how
		}
	}
	var walk func(ast.Node) bool
	walk = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit, *ast.GoStmt:
			for _, name := range names {
				if nodeReadsName(n, name) {
					note(name, captureSurely)
				}
			}
			return false
		case *ast.UnaryExpr:
			if id := rootIdent(n.X); n.Op == token.AND && id != nil && slices.Contains(names, id.Name) {
				note(id.Name, captureSurely)
			}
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
			if id := rootIdent(n.X); id != nil && slices.Contains(names, id.Name) {
				switch binds, known := t.bindsAddress(n); {
				case binds:
					note(id.Name, captureSurely)
				case !known && unknownBinds:
					note(id.Name, capturePerhaps)
				}
			}
		}
		return true
	}
	ast.Inspect(e, walk)
	return captured
}

// bindsAddress reports whether sel, a selector not called where it stands,
// is a method value binding the address of its operand: a method declared on
// *T only, for an operand of type T. known is false when the operand's
// methods are unknown (its type unresolved, or not found by name).
func (t *galaASTTransformer) bindsAddress(sel *ast.SelectorExpr) (binds, known bool) {
	typ := t.getExprTypeName(sel.X)
	_, meta, goData, ok := t.receiverTypeInfo(typ)
	switch {
	case !ok:
		// Unresolved, or a pointer, whose method value binds the pointer.
		return false, typ != nil && !transpiler.IsUnusable(typ)
	case meta == nil && goData == nil:
		return false, false
	}
	return t.hasPointerReceiverMethod(typ, sel.Sel.Name), true
}

// rootIdent is the variable e selects or indexes into (`c` of `c.a[i].b`),
// nil when e is rooted in anything else, a pointer dereference included.
func rootIdent(e ast.Expr) *ast.Ident {
	for {
		switch x := e.(type) {
		case *ast.Ident:
			return x
		case *ast.ParenExpr:
			e = x.X
		case *ast.SelectorExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		default:
			return nil
		}
	}
}
