package analyzer

import (
	"go/ast"
	"go/types"

	"martianoff/gala/internal/transpiler"
)

// recordSplitMethods records in info, for each type of pkg, the methods that
// files, its source, may declare differently for another platform
// (GoTypeData.SplitMethods): the method, the type declaring it, the type it is
// promoted to or a type its signature names has more than one declaration. The
// type check keeps the first, whichever the build compiles.
func recordSplitMethods(files []*ast.File, pkg *types.Package, info *transpiler.GoTypeInfo) {
	declarations := make(map[string]int)
	for _, f := range files {
		for _, name := range topLevelNames(f) {
			declarations[name]++
		}
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv != nil && len(fd.Recv.List) == 1 {
				recv, _ := receiverBaseName(ast.Unparen(fd.Recv.List[0].Type))
				declarations[recv+"."+fd.Name.Name]++
			}
		}
	}
	split := func(name string) bool { return declarations[name] > 1 }
	for _, name := range pkg.Scope().Names() {
		tn, isType := pkg.Scope().Lookup(name).(*types.TypeName)
		data := info.Types[pkg.Name()+"."+name]
		if !isType || data == nil {
			continue
		}
		for method := range data.Methods {
			if split(name) || methodIsSplit(tn.Type(), method, pkg, split) {
				if data.SplitMethods == nil {
					data.SplitMethods = make(map[string]bool)
				}
				data.SplitMethods[method] = true
			}
		}
	}
}

// methodIsSplit reports whether split holds for the method name of typ, for the
// type declaring it, or for a type of pkg its signature names.
func methodIsSplit(typ types.Type, name string, pkg *types.Package, split func(string) bool) bool {
	obj, _, _ := types.LookupFieldOrMethod(typ, true, pkg, name)
	fn, ok := obj.(*types.Func)
	if !ok {
		return true // declared on a type this one only sometimes embeds
	}
	sig := fn.Type().(*types.Signature)
	if recv := sig.Recv(); recv != nil {
		t := recv.Type()
		if p, isPtr := t.(*types.Pointer); isPtr {
			t = p.Elem()
		}
		if named, isNamed := types.Unalias(t).(*types.Named); isNamed && named.Obj().Pkg() == pkg {
			if declaring := named.Obj().Name(); split(declaring) || split(declaring+"."+name) {
				return true
			}
		}
	}
	return namesSplitType(sig.Params(), pkg, split) || namesSplitType(sig.Results(), pkg, split)
}

// namesSplitType reports whether split holds for a type of pkg that t names.
func namesSplitType(t types.Type, pkg *types.Package, split func(string) bool) bool {
	inArgs := func(args *types.TypeList) bool {
		for i := range args.Len() {
			if namesSplitType(args.At(i), pkg, split) {
				return true
			}
		}
		return false
	}
	named := func(obj *types.TypeName) bool { return obj.Pkg() == pkg && split(obj.Name()) }
	switch t := t.(type) {
	case *types.Alias:
		// Its target may name another.
		return named(t.Obj()) || inArgs(t.TypeArgs()) || namesSplitType(t.Rhs(), pkg, split)
	case *types.Named:
		return named(t.Obj()) || inArgs(t.TypeArgs())
	case *types.Pointer:
		return namesSplitType(t.Elem(), pkg, split)
	case *types.Slice:
		return namesSplitType(t.Elem(), pkg, split)
	case *types.Array:
		// Its length may be a constant of each platform's.
		return true
	case *types.Chan:
		return namesSplitType(t.Elem(), pkg, split)
	case *types.Map:
		return namesSplitType(t.Key(), pkg, split) || namesSplitType(t.Elem(), pkg, split)
	case *types.Signature:
		return namesSplitType(t.Params(), pkg, split) || namesSplitType(t.Results(), pkg, split)
	case *types.Tuple:
		for i := range t.Len() {
			if namesSplitType(t.At(i).Type(), pkg, split) {
				return true
			}
		}
	}
	return false
}
