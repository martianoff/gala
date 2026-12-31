package analyzer

import (
	"go/ast"
	"slices"
	"strings"
)

// goIgnoresName reports whether the go command skips a .go file of this name
// (`_old.go`, `.#sample.go`), whatever the target. rules_go does compile a
// `_cgo*.go` one listed in srcs.
func goIgnoresName(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") && !strings.HasPrefix(name, "_cgo")
}

// preferDeclared removes from files each declaration of a name that a file
// preferred holds for declares too, when the file it is in is not one: `type
// Handle` of _old.go beside handle.go's. Read together, one of the two would
// stand for the name, whichever the build has. A name no preferred file
// declares stays.
func preferDeclared(files []*ast.File, preferred func(*ast.File) bool) {
	declared := make(map[string]bool)
	var others []*ast.File
	for _, f := range files {
		if !preferred(f) {
			others = append(others, f)
			continue
		}
		for _, name := range append(topLevelNames(f), methodNames(f)...) {
			declared[name] = true
		}
	}
	for _, f := range others {
		removeDeclarations(f, declared)
	}
}

// removeDeclarations removes from f its declarations of names, methods given as
// funcDeclKey names them.
func removeDeclarations(f *ast.File, names map[string]bool) {
	f.Decls = slices.DeleteFunc(f.Decls, func(decl ast.Decl) bool {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			return names[funcDeclKey(d)]
		case *ast.GenDecl:
			had := len(d.Specs)
			d.Specs = slices.DeleteFunc(d.Specs, func(spec ast.Spec) bool {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					return names[s.Name.Name]
				case *ast.ValueSpec:
					// Named `_` rather than removed: a const's iota counts the
					// specs before it.
					for _, id := range s.Names {
						if names[id.Name] {
							id.Name = "_"
						}
					}
				}
				return false
			})
			return had > 0 && len(d.Specs) == 0
		}
		return false
	})
}

// methodNames lists the methods f declares, as funcDeclKey names them.
func methodNames(f *ast.File) []string {
	var names []string
	for _, decl := range f.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv != nil {
			names = append(names, funcDeclKey(fd))
		}
	}
	return names
}

// funcDeclKey names what fd declares in its package: a function by its name, a
// method as `T.name`. It is "" for `init` and `_`, which any file may declare.
func funcDeclKey(fd *ast.FuncDecl) string {
	name := fd.Name.Name
	if name == "_" || fd.Recv == nil && name == "init" {
		return ""
	}
	if fd.Recv == nil || len(fd.Recv.List) != 1 {
		return name
	}
	recv, _ := receiverBaseName(fd.Recv.List[0].Type)
	return recv + "." + name
}
