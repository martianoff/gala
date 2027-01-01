package analyzer

import (
	"go/ast"
	"go/token"
	"go/types"

	"martianoff/gala/internal/transpiler"
)

// recordUnsureMethods records in info, for each type of pkg, the methods not
// known from files, its source, to be what the type has in every build
// (GoTypeData.UnsureMethods). A sure one is declared on the type itself, once,
// in a file every target builds, as is the type and each type of pkg its
// signature names. The files read are those of every platform. And a promoted
// method may give way to one that GALA declares on an embedded type, on an
// alias or on the type itself, none of which the type check sees.
func recordUnsureMethods(files []*ast.File, fset *token.FileSet, pkg *types.Package, info *transpiler.GoTypeInfo) {
	// Declarations of a name, one in a file only some targets build counted
	// as two.
	declarations := make(map[string]int)
	for _, f := range files {
		n := 1
		if newFileBuild(f, fset.Position(f.Package).Filename) != (fileBuild{}) {
			n = 2
		}
		for _, name := range topLevelNames(f) {
			declarations[name] += n
		}
		for _, decl := range f.Decls {
			if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv != nil && len(fd.Recv.List) == 1 {
				recv, _ := receiverBaseName(ast.Unparen(fd.Recv.List[0].Type))
				// A receiver may be written through an alias of the type.
				if tn, isType := pkg.Scope().Lookup(recv).(*types.TypeName); isType {
					if named, isNamed := types.Unalias(tn.Type()).(*types.Named); isNamed {
						recv = named.Obj().Name()
					}
				}
				declarations[recv+"."+fd.Name.Name] += n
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
			if split(name) || !methodIsSure(tn.Type(), method, pkg, split) {
				if data.UnsureMethods == nil {
					data.UnsureMethods = make(map[string]bool)
				}
				data.UnsureMethods[method] = true
			}
		}
	}
}

// methodIsSure reports whether pkg declares the method name on typ itself, an
// alias of it included, and split holds for none of the method, the type and
// the types of pkg the signature names.
func methodIsSure(typ types.Type, name string, pkg *types.Package, split func(string) bool) bool {
	named, ok := types.Unalias(typ).(*types.Named)
	if !ok || named.Obj().Pkg() != pkg || split(named.Obj().Name()) {
		return false
	}
	var fn *types.Func
	if iface, isInterface := named.Underlying().(*types.Interface); isInterface {
		for i := range iface.NumExplicitMethods() {
			if m := iface.ExplicitMethod(i); m.Name() == name {
				fn = m
			}
		}
	} else {
		for i := range named.NumMethods() {
			if m := named.Method(i); m.Name() == name {
				fn = m
			}
		}
	}
	if fn == nil || split(named.Obj().Name()+"."+name) {
		return false
	}
	sig := fn.Type().(*types.Signature)
	return !namesSplitType(sig.Params(), pkg, split) && !namesSplitType(sig.Results(), pkg, split)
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
