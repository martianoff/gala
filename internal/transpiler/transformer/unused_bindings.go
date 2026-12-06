package transformer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"slices"

	"martianoff/gala/galaerr"
)

// Unused local bindings
//
// Go rejects a local variable nothing reads ("declared and not used"), so a
// local `val` or `var` GALA code never reads used to pass GALA's checks and
// fail in `go build`, reported against the generated Go. It is reported here
// instead, at the name in the GALA source, as an unused pattern binding of a
// match arm is (see lowerCaseClause).
//
// The check runs on the generated Go, after the whole file is lowered, so it
// judges what Go will: a binding counts as read when its Go name appears after
// its declaration in the block that declares it, anywhere but as the whole
// target of a plain assignment (`x = v`), and not where an inner scope has
// declared the name again: a nested block after its own declaration of it, a
// function literal with a parameter of that name (a `bind` of the name, a
// match arm's binding). That still over-counts reads (`x += 1` counts, as
// does a name an `if` or `for` header declares), never under-counts them, so
// the check never rejects a program Go accepts.

// localBinding is a local val or var a declaration emits: its GALA keyword,
// its name and where the name is written, and whether the declaration binds
// other names too (a tuple destructuring, or `val v, ok = ...`).
type localBinding struct {
	keyword, name string
	line, col     int
	oneOfSeveral  bool
}

// declaredName is the Go name the declaration d, of keyword `val` or `var`,
// emits for its name id. A local one is recorded for checkUnusedBindings.
func (t *galaASTTransformer) declaredName(d bindingDecl, keyword string, id declName) *ast.Ident {
	ident := ast.NewIdent(id.text)
	if d.topLevel || id.text == "_" || !id.at.ok() {
		return ident
	}
	if t.localBindings == nil {
		t.localBindings = make(map[*ast.Ident]localBinding)
	}
	line, col := id.at.start()
	t.localBindings[ident] = localBinding{keyword: keyword, name: id.text, line: line, col: col, oneOfSeveral: len(d.names) > 1}
	return ident
}

// checkUnusedBindings reports the first local val or var of file, in source
// order, that nothing reads.
func (t *galaASTTransformer) checkUnusedBindings(file *ast.File) error {
	if len(t.localBindings) == 0 {
		return nil
	}
	var unused []localBinding
	ast.Inspect(file, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.BlockStmt:
			unused = t.appendUnread(unused, s.List)
		case *ast.CaseClause:
			unused = t.appendUnread(unused, s.Body)
		case *ast.CommClause:
			unused = t.appendUnread(unused, s.Body)
		}
		return true
	})
	if len(unused) == 0 {
		return nil
	}
	b := slices.MinFunc(unused, func(a, b localBinding) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.col, b.col))
	})
	hint := "use it, or remove the declaration; to run its initializer only for its effect, write the expression as a statement on its own"
	if b.oneOfSeveral {
		hint = "use it, or write `_` in its place"
	}
	err := galaerr.NewSemanticErrorInFile(t.filePath, b.line, b.col,
		fmt.Sprintf("unused %s '%s': it is declared but never used", b.keyword, b.name))
	err.Code = galaerr.CodeUnusedBinding
	err.Hint = hint
	return err.WithSpan(b.col + len([]rune(b.name)))
}

// appendUnread appends to unused the tracked bindings the statements of list
// declare that nothing after their declaration reads.
func (t *galaASTTransformer) appendUnread(unused []localBinding, list []ast.Stmt) []localBinding {
	for i, stmt := range list {
		specs := t.trackedSpecs(stmt)
		// A spec's names are in scope from the next spec on.
		for j, spec := range specs {
			for _, ident := range spec.Names {
				b, tracked := t.localBindings[ident]
				if !tracked || slices.ContainsFunc(specs[j+1:], func(s *ast.ValueSpec) bool { return readsBinding(s, ident.Name) }) {
					continue
				}
				// A later `name, ok := ...` of this scope assigns the same
				// variable, so nothing after the declaration ends its scope.
				if !slices.ContainsFunc(list[i+1:], func(s ast.Stmt) bool { return readsBinding(s, ident.Name) }) {
					unused = append(unused, b)
				}
			}
		}
	}
	return unused
}

// trackedSpecs is the specs of stmt when it is a var declaration that
// declares a tracked binding, nil otherwise.
func (t *galaASTTransformer) trackedSpecs(stmt ast.Stmt) []*ast.ValueSpec {
	decl, ok := stmt.(*ast.DeclStmt)
	if !ok {
		return nil
	}
	gen, ok := decl.Decl.(*ast.GenDecl)
	if !ok || gen.Tok != token.VAR {
		return nil
	}
	var specs []*ast.ValueSpec
	tracked := false
	for _, spec := range gen.Specs {
		if vs, ok := spec.(*ast.ValueSpec); ok {
			specs = append(specs, vs)
			tracked = tracked || slices.ContainsFunc(vs.Names, func(id *ast.Ident) bool { _, ok := t.localBindings[id]; return ok })
		}
	}
	if !tracked {
		return nil
	}
	return specs
}

// readsBinding reports whether n reads the variable name declared before it
// in an enclosing scope: it mentions name anywhere but as the whole target of
// a plain assignment, which Go does not count as a use, and outside an inner
// scope that has declared name again (see innerScopeReads).
func readsBinding(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.BlockStmt:
			found = innerScopeReads(x.List, name)
			return false
		case *ast.CaseClause:
			found = slices.ContainsFunc(x.List, func(e ast.Expr) bool { return readsBinding(e, name) }) || innerScopeReads(x.Body, name)
			return false
		case *ast.CommClause:
			found = (x.Comm != nil && readsBinding(x.Comm, name)) || innerScopeReads(x.Body, name)
			return false
		case *ast.FuncLit:
			if slices.ContainsFunc(x.Type.Params.List, func(f *ast.Field) bool {
				return slices.ContainsFunc(f.Names, func(id *ast.Ident) bool { return id.Name == name })
			}) {
				return false
			}
		case *ast.AssignStmt:
			if x.Tok != token.ASSIGN {
				return true
			}
			found = slices.ContainsFunc(x.Lhs, func(lhs ast.Expr) bool {
				_, bare := lhs.(*ast.Ident)
				return !bare && readsBinding(lhs, name)
			}) || slices.ContainsFunc(x.Rhs, func(rhs ast.Expr) bool { return readsBinding(rhs, name) })
			return false
		case *ast.SelectorExpr:
			// A field or method name is no read.
			found = readsBinding(x.X, name)
			return false
		case *ast.Ident:
			found = x.Name == name
		}
		return true
	})
	return found
}

// innerScopeReads is readsBinding for the statements of an inner scope: once
// one declares name again (see redeclaration), the statements after it read
// the new variable, so only that declaration's values can read the outer one.
func innerScopeReads(stmts []ast.Stmt, name string) bool {
	for _, s := range stmts {
		if values, ok := redeclaration(s, name); ok {
			return slices.ContainsFunc(values, func(v ast.Expr) bool { return readsBinding(v, name) })
		}
		if readsBinding(s, name) {
			return true
		}
	}
	return false
}
