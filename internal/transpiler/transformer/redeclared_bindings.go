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

// redeclaredBinding is a tracked binding declared again in its scope, and
// how the name was declared before it there.
type redeclaredBinding struct {
	b      localBinding
	before string
}

// checkRedeclaredBindings reports the first local val or var of file, in
// source order, whose scope already declares its name.
func (t *galaASTTransformer) checkRedeclaredBindings(file *ast.File) error {
	if len(t.localBindings) == 0 {
		return nil
	}
	var found []redeclaredBinding
	// A function's body is judged with its parameters, once.
	bodies := map[*ast.BlockStmt]bool{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.FuncDecl:
			if s.Body != nil {
				bodies[s.Body] = true
				found = t.appendRedeclared(found, s.Body.List, paramNames(s.Recv, s.Type))
			}
		case *ast.FuncLit:
			bodies[s.Body] = true
			found = t.appendRedeclared(found, s.Body.List, paramNames(nil, s.Type))
		case *ast.BlockStmt:
			if !bodies[s] {
				found = t.appendRedeclared(found, s.List, nil)
			}
		case *ast.CaseClause:
			found = t.appendRedeclared(found, s.Body, nil)
		case *ast.CommClause:
			found = t.appendRedeclared(found, s.Body, nil)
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
		fmt.Sprintf("'%s' is already declared in this scope, %s", r.b.name, r.before))
	err.Code = galaerr.CodeRedeclaredBinding
	err.Hint = "give it another name; a val of the same name may shadow it only in an inner block, a lambda or a match arm"
	return err.WithSpan(r.b.col + len([]rune(r.b.name)))
}

// paramNames maps the names a function's receiver and parameters declare to
// how they are described, for appendRedeclared.
func paramNames(recv *ast.FieldList, typ *ast.FuncType) map[string]string {
	names := map[string]string{}
	for _, list := range []*ast.FieldList{recv, typ.Params, typ.Results} {
		if list == nil {
			continue
		}
		for _, f := range list.List {
			for _, id := range f.Names {
				names[id.Name] = "as a parameter"
			}
		}
	}
	return names
}

// appendRedeclared appends to found the tracked bindings that the statements
// of list declare again, in a scope that starts with the names of declared
// (a function's parameters, nil for none).
func (t *galaASTTransformer) appendRedeclared(found []redeclaredBinding, list []ast.Stmt, declared map[string]string) []redeclaredBinding {
	if declared == nil {
		declared = map[string]string{}
	}
	for _, stmt := range list {
		switch s := stmt.(type) {
		case *ast.AssignStmt:
			if s.Tok != token.DEFINE {
				continue
			}
			for _, l := range s.Lhs {
				if id, ok := l.(*ast.Ident); ok && id.Name != "_" {
					if _, seen := declared[id.Name]; !seen {
						declared[id.Name] = "earlier in it"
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
					if id.Name == "_" {
						continue
					}
					if b, tracked := t.localBindings[id]; tracked && gen.Tok == token.VAR {
						if before, seen := declared[id.Name]; seen {
							found = append(found, redeclaredBinding{b: b, before: before})
							continue
						}
						declared[id.Name] = fmt.Sprintf("by the %s on line %d", b.keyword, b.line)
						continue
					}
					if _, seen := declared[id.Name]; !seen {
						declared[id.Name] = "earlier in it"
					}
				}
			}
		}
	}
	return found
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
