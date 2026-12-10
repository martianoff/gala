package transformer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"slices"

	"martianoff/gala/galaerr"
)

// Redeclared local bindings
//
// Go rejects a second declaration of a name in the scope that already
// declares it ("x redeclared in this block"): two `val`s of one name in a
// block, or a `val` at the top of a function's or lambda's body named like
// one of its parameters, which Go puts in the body's scope. Such code used to
// pass GALA's checks and fail in `go build`. It is reported here instead, at
// the second declaration (GALA-E0145).
//
// Like checkUnusedBindings, the check runs on the generated Go, so it judges
// exactly what Go will: only a tracked local val or var (see declaredName),
// emitted as a `var` declaration, is judged, and only against names declared
// earlier in the same Go scope. A declaration in an inner block, a lambda or
// a match arm is a scope of its own, where the name shadows the outer one as
// Go allows.

// declSite is how a name was first declared in a scope: as a parameter, by a
// tracked binding (b), or by anything else the generated code declares. A
// function's type parameters count as its parameters: they share its body's
// scope.
type declSite struct {
	param bool
	b     *localBinding
}

// describe says how the name was declared, for the diagnostic.
func (d declSite) describe() string {
	switch {
	case d.param:
		return "as a parameter"
	case d.b != nil:
		return fmt.Sprintf("by the %s on line %d", d.b.keyword, d.b.line)
	}
	return "by an earlier declaration"
}

// redeclaredBinding is a tracked binding declared again in its scope, and
// how the name was declared before it there.
type redeclaredBinding struct {
	b      localBinding
	before declSite
}

// checkRedeclaredBindings reports the first local val or var of file, in
// source order, whose scope already declares its name.
func (t *galaASTTransformer) checkRedeclaredBindings(file *ast.File) error {
	if len(t.localBindings) == 0 {
		return nil
	}
	var found []redeclaredBinding
	// A function's body is judged with its parameters, once, and a type
	// switch's clause with the variable the switch declares in it.
	bodies := map[*ast.BlockStmt]bool{}
	clauses := map[*ast.CaseClause][]string{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.TypeSwitchStmt:
			if assign, ok := s.Assign.(*ast.AssignStmt); ok && len(assign.Lhs) == 1 {
				if id, ok := assign.Lhs[0].(*ast.Ident); ok {
					for _, c := range s.Body.List {
						clauses[c.(*ast.CaseClause)] = []string{id.Name}
					}
				}
			}
		case *ast.FuncDecl:
			if s.Body != nil {
				bodies[s.Body] = true
				found = t.appendRedeclared(found, s.Body.List, s.Recv, s.Type)
			}
		case *ast.FuncLit:
			bodies[s.Body] = true
			found = t.appendRedeclared(found, s.Body.List, nil, s.Type)
		case *ast.BlockStmt:
			if !bodies[s] {
				found = t.appendRedeclared(found, s.List, nil, nil)
			}
		case *ast.CaseClause:
			found = t.appendRedeclared(found, s.Body, nil, nil, clauses[s]...)
		case *ast.CommClause:
			// `case v := <-ch:` declares v in the clause's scope.
			var received []string
			if a, ok := s.Comm.(*ast.AssignStmt); ok && a.Tok == token.DEFINE {
				for _, l := range a.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						received = append(received, id.Name)
					}
				}
			}
			found = t.appendRedeclared(found, s.Body, nil, nil, received...)
		}
		return true
	})
	if len(found) == 0 {
		return nil
	}
	r := slices.MinFunc(found, func(a, b redeclaredBinding) int {
		return cmp.Or(cmp.Compare(a.b.line, b.b.line), cmp.Compare(a.b.col, b.b.col))
	})
	err := galaerr.NewSemanticErrorInFile(t.filePath, r.b.line, r.b.col,
		fmt.Sprintf("'%s' is already declared in this scope, %s", r.b.name, r.before.describe()))
	err.Code = galaerr.CodeRedeclaredBinding
	err.Hint = "give it another name; a val of the same name may shadow it only in an inner block, a lambda or a match arm"
	return err.WithSpan(r.b.col + len([]rune(r.b.name)))
}

// appendRedeclared appends to found the tracked bindings that the statements
// of list declare again, in a scope that starts with the receiver and
// parameters of fn when list is its body (recv and fn nil otherwise), or with
// clauseVars when list is a clause that declares them, of a type switch or a
// select. A list that declares no tracked binding is not walked.
func (t *galaASTTransformer) appendRedeclared(found []redeclaredBinding, list []ast.Stmt, recv *ast.FieldList, fn *ast.FuncType, clauseVars ...string) []redeclaredBinding {
	if !slices.ContainsFunc(list, func(s ast.Stmt) bool { return t.trackedSpecs(s) != nil }) {
		return found
	}
	declared := map[string]declSite{}
	// note records the first declaration of name in the scope.
	note := func(name string, site declSite) {
		if _, seen := declared[name]; !seen && name != "_" {
			declared[name] = site
		}
	}
	for _, v := range clauseVars {
		note(v, declSite{})
	}
	if recv != nil {
		for _, f := range recv.List {
			for _, tp := range receiverTypeParamNames(f.Type) {
				note(tp, declSite{param: true})
			}
		}
	}
	if fn != nil {
		for _, fields := range []*ast.FieldList{recv, fn.TypeParams, fn.Params, fn.Results} {
			if fields == nil {
				continue
			}
			for _, f := range fields.List {
				for _, id := range f.Names {
					note(id.Name, declSite{param: true})
				}
			}
		}
	}
	for _, stmt := range list {
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			if s.Tok == token.DEFINE {
				for _, l := range s.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						note(id.Name, declSite{})
					}
				}
			}
		case *ast.DeclStmt:
			gen, ok := s.Decl.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range gen.Specs {
				for _, id := range specNames(spec) {
					b, tracked := t.localBindings[id]
					if !tracked || gen.Tok != token.VAR {
						note(id.Name, declSite{})
					} else if before, seen := declared[id.Name]; seen {
						found = append(found, redeclaredBinding{b: b, before: before})
					} else {
						note(id.Name, declSite{b: &b})
					}
				}
			}
		}
	}
	return found
}

// receiverTypeParamNames is the type parameters a method's receiver type
// declares: the `T` of `(b *Box[T])`.
func receiverTypeParamNames(typ ast.Expr) []string {
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	var params []ast.Expr
	switch t := typ.(type) {
	case *ast.IndexExpr:
		params = []ast.Expr{t.Index}
	case *ast.IndexListExpr:
		params = t.Indices
	}
	var names []string
	for _, p := range params {
		if id, ok := p.(*ast.Ident); ok {
			names = append(names, id.Name)
		}
	}
	return names
}

// specNames is the names spec declares.
func specNames(spec ast.Spec) []*ast.Ident {
	switch s := spec.(type) {
	case *ast.ValueSpec:
		return s.Names
	case *ast.TypeSpec:
		return []*ast.Ident{s.Name}
	}
	return nil
}
