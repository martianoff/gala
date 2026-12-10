package transformer

import (
	"go/ast"
	"go/token"
	"slices"
)

// paramRebinder gives each closure in the condition of a loop step its own
// copy of the loop-carried parameters it names (see rebindCapturedParams).
type paramRebinder struct {
	t  *galaASTTransformer
	tc *tailCtx
	// hiding: the parameter names that hide a type or package in the body
	// (see buildTailCallStep); a copy's type naming one cannot be spelled.
	hiding []string
	failed bool
}

// rebindCapturedParams makes the closures in cond, the lowered condition of
// an if on the way to a loop step, see the parameters as they are in this
// iteration. The step reassigns the parameters, so a closure kept past the
// iteration (registered, or run by a Future) would otherwise see a later
// call's values, not those of its own call as under the real recursion.
//
// A closure naming parameters is wrapped in a function taking a copy of each,
// called on the spot: `func() int { return n }` becomes
// `func(n int) func() int { return func() int { return n } }(n)`. A closure
// called on the spot (an if-expression or match lowered in the condition) is
// searched in turn. It reports false where it cannot rebind — a goroutine or
// a method value over a parameter, a copy whose name or type the body cannot
// spell, a shape it does not know — and the function then keeps its real
// recursion.
func (t *galaASTTransformer) rebindCapturedParams(cond *ast.Expr, tc *tailCtx) bool {
	r := &paramRebinder{t: t, tc: tc, hiding: slices.DeleteFunc(slices.Clone(tc.paramNames), shadowsGeneratedName)}
	r.expr(cond)
	return !r.failed
}

func (r *paramRebinder) expr(p *ast.Expr) {
	if r.failed || *p == nil {
		return
	}
	switch e := (*p).(type) {
	case *ast.Ident, *ast.BasicLit:
	case *ast.FuncLit:
		r.closure(p, e)
	case *ast.CallExpr:
		switch fun := ast.Unparen(e.Fun).(type) {
		case *ast.FuncLit:
			r.calledOnTheSpot(fun)
		case *ast.SelectorExpr:
			// A method called here, not a method value.
			r.expr(&fun.X)
		default:
			r.expr(&e.Fun)
		}
		for i := range e.Args {
			r.expr(&e.Args[i])
		}
	case *ast.SelectorExpr:
		r.methodValue(e)
		r.expr(&e.X)
	case *ast.ParenExpr:
		r.expr(&e.X)
	case *ast.UnaryExpr:
		r.expr(&e.X)
	case *ast.BinaryExpr:
		r.expr(&e.X)
		r.expr(&e.Y)
	case *ast.StarExpr:
		r.expr(&e.X)
	case *ast.IndexExpr:
		r.expr(&e.X)
		r.expr(&e.Index)
	case *ast.TypeAssertExpr:
		r.expr(&e.X)
	case *ast.CompositeLit:
		for i := range e.Elts {
			r.expr(&e.Elts[i])
		}
	case *ast.KeyValueExpr:
		r.expr(&e.Value)
	default:
		r.unknown(e)
	}
}

// closure wraps lit, the expression at p, in a function taking a copy of the
// parameters it names.
func (r *paramRebinder) closure(p *ast.Expr, lit *ast.FuncLit) {
	var params []*ast.Field
	var args []ast.Expr
	for i, name := range r.tc.paramNames {
		if !refersTo(lit, name) {
			continue
		}
		if shadowsGeneratedName(name) || namesAny(r.tc.paramTypes[i], r.hiding) {
			r.failed = true
			return
		}
		params = append(params, &ast.Field{Names: []*ast.Ident{ast.NewIdent(name)}, Type: r.tc.paramTypes[i]})
		args = append(args, ast.NewIdent(name))
	}
	if len(params) == 0 {
		return
	}
	*p = &ast.CallExpr{
		Fun: &ast.FuncLit{
			Type: &ast.FuncType{
				Params:  &ast.FieldList{List: params},
				Results: &ast.FieldList{List: []*ast.Field{{Type: lit.Type}}},
			},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{lit}}}},
		},
		Args: args,
	}
}

// methodValue fails on sel when it is a method value over a parameter
// (`c.Count`), which binds the parameter (or its address) where it stands.
func (r *paramRebinder) methodValue(sel *ast.SelectorExpr) {
	id, ok := ast.Unparen(sel.X).(*ast.Ident)
	if !ok || !slices.Contains(r.tc.paramNames, id.Name) {
		return
	}
	if r.t.resolveTranspilerTypeAsFuncType(r.t.getExprTypeName(sel)) != nil {
		r.failed = true
	}
}

// calledOnTheSpot searches the body of lit, a function literal called where
// it stands. One declaring a parameter's name would hide the parameter from a
// copy made inside it.
func (r *paramRebinder) calledOnTheSpot(lit *ast.FuncLit) {
	if declaresAny(lit, r.tc.paramNames) {
		if r.capturesParam(lit.Body) {
			r.failed = true
		}
		return
	}
	r.stmts(lit.Body.List)
}

func (r *paramRebinder) stmts(list []ast.Stmt) {
	for _, s := range list {
		r.stmt(s)
	}
}

func (r *paramRebinder) stmt(s ast.Stmt) {
	if r.failed || s == nil {
		return
	}
	switch s := s.(type) {
	case *ast.ReturnStmt:
		for i := range s.Results {
			r.expr(&s.Results[i])
		}
	case *ast.ExprStmt:
		r.expr(&s.X)
	case *ast.AssignStmt:
		for i := range s.Rhs {
			r.expr(&s.Rhs[i])
		}
	case *ast.DeclStmt:
		r.decl(s)
	case *ast.BlockStmt:
		r.stmts(s.List)
	case *ast.IfStmt:
		r.stmt(s.Init)
		r.expr(&s.Cond)
		r.stmts(s.Body.List)
		r.stmt(s.Else)
	case *ast.SwitchStmt:
		r.stmt(s.Init)
		r.expr(&s.Tag)
		r.stmts(s.Body.List)
	case *ast.TypeSwitchStmt:
		r.stmt(s.Init)
		r.stmt(s.Assign)
		r.stmts(s.Body.List)
	case *ast.CaseClause:
		for i := range s.List {
			r.expr(&s.List[i])
		}
		r.stmts(s.Body)
	case *ast.LabeledStmt:
		r.stmt(s.Stmt)
	case *ast.BranchStmt, *ast.EmptyStmt:
	default:
		r.unknown(s)
	}
}

func (r *paramRebinder) decl(s *ast.DeclStmt) {
	gd, ok := s.Decl.(*ast.GenDecl)
	if !ok {
		r.unknown(s)
		return
	}
	for _, spec := range gd.Specs {
		if vs, ok := spec.(*ast.ValueSpec); ok {
			for i := range vs.Values {
				r.expr(&vs.Values[i])
			}
		}
	}
}

// unknown fails on n, a shape the rebinder does not walk, when a closure or
// goroutine in it names a parameter.
func (r *paramRebinder) unknown(n ast.Node) {
	if r.capturesParam(n) {
		r.failed = true
	}
}

// capturesParam reports whether a function literal or goroutine in n names a
// parameter.
func (r *paramRebinder) capturesParam(n ast.Node) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.FuncLit, *ast.GoStmt:
			found = slices.ContainsFunc(r.tc.paramNames, func(name string) bool { return refersTo(n, name) })
		}
		return !found
	})
	return found
}

// refersTo reports whether an identifier in n reads name: not a selected
// name (`x.name`) or a composite literal's key.
func refersTo(n ast.Node, name string) bool {
	found := false
	var walk func(ast.Node) bool
	walk = func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.Ident:
			found = n.Name == name
		case *ast.SelectorExpr:
			ast.Inspect(n.X, walk)
			return false
		case *ast.KeyValueExpr:
			if _, isName := n.Key.(*ast.Ident); !isName {
				ast.Inspect(n.Key, walk)
			}
			ast.Inspect(n.Value, walk)
			return false
		}
		return true
	}
	ast.Inspect(n, walk)
	return found
}

// declaresAny reports whether lit declares one of names: as a parameter or
// with a `:=` or `var` in its body.
func declaresAny(lit *ast.FuncLit, names []string) bool {
	found := false
	declares := func(ids ...*ast.Ident) {
		for _, id := range ids {
			found = found || slices.Contains(names, id.Name)
		}
	}
	for _, f := range lit.Type.Params.List {
		declares(f.Names...)
	}
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok == token.DEFINE {
				for _, l := range n.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						declares(id)
					}
				}
			}
		case *ast.ValueSpec:
			declares(n.Names...)
		}
		return !found
	})
	return found
}
