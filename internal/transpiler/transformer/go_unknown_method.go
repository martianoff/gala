package transformer

import (
	"fmt"
	"go/ast"
	"maps"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// Unknown method on a Go slice, map or basic value
//
// A method call on a Go slice or map, or on a value of a basic type
// (`SliceOf(1).Head()`, `p.X.Foo()` for an int field), used to be emitted as
// written and left to `go build`, which reported it against the generated
// expression. It is GALA-E0044 here, as on a GALA type.
//
// A false positive rejects a program Go accepts, so the receiver's whole
// method set must be known, and its type must be certain. A slice, map or
// basic type has no methods in Go (apart from the Size/ByteSize sugar,
// lowered before this is reached), but inference can give a value one of
// those types when Go gives it another: a fallback to an untyped constant
// operand's type, a generic result unified through its core type
// (`slices.Clone` of a sort.StringSlice). So only a receiver whose type is
// declared as written is judged: a literal, a field of a GALA struct declared
// with that kind of type, the result of a function declared to return one, or
// a parameter, or local val or var, of a basic type the source writes: its annotation,
// or the literal it is initialized with (hasWrittenType). Any other val is
// left to Go.
//
// A value of a Go named type (`time.Now().Foo()`) is left to Go: its method
// set comes from the Go type information of the SDK on the host, which may
// be another version, or see other build tags, than the toolchain that
// builds the code.

// stringSugar and collectionSugar are the methods a GALA call on a string,
// or on a slice or map, may name that Go does not have: the sugar lowered to
// len and utf8.RuneCountInString.
var (
	stringSugar     = map[string]bool{"Size": true, "ByteSize": true}
	collectionSugar = map[string]bool{"Size": true}
)

// unknownGoMethodError reports method, called on receiver, a value of type
// recvType, when recvType is certainly a Go slice, map or basic type, which
// has no such method. It runs for every method call on a receiver without
// GALA metadata, so a call it does not judge returns before anything is built.
func (t *galaASTTransformer) unknownGoMethodError(receiver ast.Expr, recvType transpiler.Type, method string, c callSrc) error {
	// A method the transformer generates (`Apply`, which a value called as
	// a function lowers to) is not the user's to misspell. The others it
	// generates (`String`, `Equal`, `is<Case>`) are a struct's.
	if method == "" || method == "Apply" {
		return nil
	}
	sugar, name, ok := t.certainGoMethodSet(receiver, recvType)
	if !ok || sugar[method] {
		return nil
	}
	line, col, exact := callAnchorPos(c)
	err := galaerr.NewCodedSemanticError(galaerr.CodeUnknownMethod, line, col,
		fmt.Sprintf("%s has no method %s", name, method),
		methodListHint(name, "has", slices.Sorted(maps.Keys(sugar)), method))
	if exact {
		err = err.WithSpan(col + len([]rune(method)))
	}
	return err
}

// certainGoMethodSet returns the methods a value of type typ has, all of them
// GALA's sugar, and how the type is written, when typ is a basic type, slice
// or map and receiver certainly has it (see the notes above); ok is false
// otherwise.
func (t *galaASTTransformer) certainGoMethodSet(receiver ast.Expr, typ transpiler.Type) (sugar map[string]bool, name string, ok bool) {
	if typ == nil || transpiler.ContainsUnusable(typ) {
		return nil, "", false
	}
	switch v := typ.(type) {
	case transpiler.BasicType:
		// A predeclared type other than error and any; a name GALA declares
		// (a type parameter, a type of this package) is not one.
		if !transpiler.IsPrimitiveType(v.Name) || v.Name == "error" || v.IsAny() ||
			t.isActiveTypeParam(v.Name) || t.getTypeMeta(v.Name) != nil || !t.declaresReceiverType(receiver, typ) {
			return nil, "", false
		}
		if v.Name == "string" {
			return stringSugar, v.Name, true
		}
		return nil, v.Name, true
	case transpiler.ArrayType, transpiler.MapType:
		if !t.declaresReceiverType(receiver, typ) {
			return nil, "", false
		}
		return collectionSugar, displayType(typ), true
	}
	return nil, "", false
}

// declaresReceiverType reports whether receiver, a value inference typed as
// typ (a basic type, slice or map), is declared with that kind of type as
// written: a literal of a basic type, a name of one whose type the source
// writes (hasWrittenType), a field of a struct declared in GALA, read through
// a value of it, or a call of a function whose declared result is one.
func (t *galaASTTransformer) declaresReceiverType(receiver ast.Expr, typ transpiler.Type) bool {
	switch x := unwrapValueReads(receiver).(type) {
	case *ast.BasicLit:
		_, basic := typ.(transpiler.BasicType)
		return basic
	case *ast.Ident:
		// A default is lowered at its use site, whose names are not its own.
		_, basic := typ.(transpiler.BasicType)
		if !basic || t.loweringDefault != nil || !t.hasWrittenType(x.Name) {
			return false
		}
		declared, _, _ := t.scopeLookup(x.Name)
		return sameTypeKind(declared, typ)
	case *ast.SelectorExpr:
		owner := receiverBase(unwrapGalaType(t.probeExprType(x.X)))
		if p, isPtr := owner.(transpiler.PointerType); isPtr {
			owner = receiverBase(p.Elem)
		}
		if transpiler.IsUnusable(owner) {
			return false
		}
		meta := t.getTypeMeta(owner.BaseName())
		if meta == nil || !declaredInGala(meta) {
			return false
		}
		return sameTypeKind(unwrapGalaType(meta.Fields[x.Sel.Name]), typ)
	case *ast.CallExpr:
		sig := t.calleeGoSignature(x.Fun)
		return sig != nil && len(sig.Returns) == 1 && sameTypeKind(sig.Returns[0], typ)
	}
	return false
}

// sameTypeKind reports whether declared, a type as a declaration writes it,
// is a slice, map or the very basic type that typ is: not a type parameter
// or a named type over one.
func sameTypeKind(declared, typ transpiler.Type) bool {
	switch v := typ.(type) {
	case transpiler.BasicType:
		d, ok := declared.(transpiler.BasicType)
		return ok && d.Name == v.Name
	case transpiler.ArrayType:
		_, ok := declared.(transpiler.ArrayType)
		return ok
	case transpiler.MapType:
		_, ok := declared.(transpiler.MapType)
		return ok
	}
	return false
}

// calleeGoSignature is the signature of fun, the callee of a call, when it is
// a function of a Go package this file imports, named bare through a dot
// import (`SliceOf`) or qualified (`strings.Fields`), with or without type
// arguments; nil otherwise.
func (t *galaASTTransformer) calleeGoSignature(fun ast.Expr) *transpiler.GoFuncSignature {
	if t.goTypeInfo == nil {
		return nil
	}
	switch f := fun.(type) {
	case *ast.IndexExpr:
		fun = f.X
	case *ast.IndexListExpr:
		fun = f.X
	}
	switch f := fun.(type) {
	case *ast.Ident:
		if t.nameTaken(f.Name) {
			return nil
		}
		for _, pkg := range t.importManager.GetDotImports() {
			if sig := t.goTypeInfo.Functions[pkg+"."+f.Name]; sig != nil {
				return sig
			}
		}
	case *ast.SelectorExpr:
		if pkg, ok := f.X.(*ast.Ident); ok && t.importManager.IsPackage(pkg.Name) {
			if e, ok := t.importManager.GetByAlias(pkg.Name); ok {
				return t.goTypeInfo.Functions[e.PkgName+"."+f.Sel.Name]
			}
		}
	}
	return nil
}

// unwrapValueReads is e read through parentheses and a val's Get.
func unwrapValueReads(e ast.Expr) ast.Expr {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.CallExpr:
			sel, ok := x.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Get" || len(x.Args) != 0 {
				return e
			}
			e = sel.X
		default:
			return e
		}
	}
}
