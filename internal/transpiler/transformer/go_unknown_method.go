package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// Unknown method on a Go-typed value
//
// A method call on a value of a Go type, a Go slice or map, or a basic type
// (`time.Now().Foo()`, `SliceOf(1).Head()`, `p.X.Foo()` for an int field)
// used to be emitted as written and left to `go build`, which reported it
// against the generated expression. It is GALA-E0044 here, as on a GALA type.
//
// A false positive rejects a program Go accepts, so the receiver's whole
// method set must be known: a basic type, slice or map has none (apart from
// the Size/ByteSize sugar, lowered before this is reached); a Go named type
// has the method set its Go type information records, promoted and pointer
// methods included, and its fields, one of which may hold a function. Anything
// else stands down: a Go type whose record may miss members (a struct that
// embeds a field, exported or not, an interface that embeds another, a type
// type checking left unresolved; see GoTypeData.OpenMembers), a method GALA
// source declares on a Go type of this package, an alias, a type GALA metadata also describes, a pointer to anything but a
// named type, a type the Go type information does not describe, and a
// receiver that is an operation's result.

// stringSugar and collectionSugar are the methods a GALA call on a string,
// or on a slice or map, may name that Go does not have: the sugar lowered to
// len and utf8.RuneCountInString.
var (
	stringSugar     = map[string]bool{"Size": true, "ByteSize": true}
	collectionSugar = map[string]bool{"Size": true}
)

// goMethodSet is the method set of a Go-typed receiver that is wholly known:
// the sugar of a basic type, slice or map, or the Go type information of a
// named type.
type goMethodSet struct {
	name  string // the type as a diagnostic writes it
	sugar map[string]bool
	td    *transpiler.GoTypeData
}

// has reports whether the receiver has method, as a method or a field.
func (m goMethodSet) has(method string) bool {
	if m.td == nil {
		return m.sugar[method]
	}
	_, isMethod := m.td.Methods[method]
	_, isField := m.td.Fields[method]
	return isMethod || isField
}

// names is every method and field name of the receiver, sorted.
func (m goMethodSet) names() []string {
	if m.td == nil {
		return slices.Sorted(maps.Keys(m.sugar))
	}
	names := slices.AppendSeq(make([]string, 0, len(m.td.Methods)+len(m.td.Fields)), maps.Keys(m.td.Methods))
	for f := range m.td.Fields {
		if _, dup := m.td.Methods[f]; !dup {
			names = append(names, f)
		}
	}
	slices.Sort(names)
	return names
}

// unknownGoMethodError reports method, called on receiver, a value of type
// recvType, when recvType is a Go type whose whole method set is known and
// lacks it. It runs for every method call on a receiver without GALA
// metadata, so a method the receiver has returns before anything is built.
func (t *galaASTTransformer) unknownGoMethodError(receiver ast.Expr, recvType transpiler.Type, method string, c callSrc) error {
	// A method the transformer generates (`Apply`, which a value called as
	// a function lowers to) is not the user's to misspell. A receiver that
	// is an operation's result (`(2 * d).Seconds()`) is typed by inference
	// rules that fall back to an operand's type, so it is left to Go.
	if method == "" || isSynthesizedMethodName(method) || isOperationResult(receiver) {
		return nil
	}
	set, ok := t.knownGoMethodSet(recvType, token.IsExported(method))
	if !ok || set.has(method) || set.td != nil && set.td.OpenMembers || t.galaDeclaresGoTypeMethod(recvType, method) {
		return nil
	}
	line, col, exact := callAnchorPos(c)
	err := galaerr.NewCodedSemanticError(galaerr.CodeUnknownMethod, line, col,
		fmt.Sprintf("%s has no method %s", set.name, method),
		methodListHint(set.name, "has", set.names(), method))
	if exact {
		err = err.WithSpan(col + len([]rune(method)))
	}
	return err
}

// isOperationResult reports whether receiver, read through parentheses and a
// val's Get, is the result of a unary or binary operation.
func isOperationResult(receiver ast.Expr) bool {
	for {
		switch e := receiver.(type) {
		case *ast.ParenExpr:
			receiver = e.X
		case *ast.CallExpr:
			sel, ok := e.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "Get" || len(e.Args) != 0 {
				return false
			}
			receiver = sel.X
		case *ast.BinaryExpr, *ast.UnaryExpr:
			return true
		default:
			return false
		}
	}
}

// knownGoMethodSet returns the method set of a value of type typ when typ is
// a Go type whose method set is wholly known (see the notes above); ok is
// false otherwise. Go type information records the unexported methods of a
// type of another package only for its own, so a Go named type is judged only
// for an exported name.
func (t *galaASTTransformer) knownGoMethodSet(typ transpiler.Type, exported bool) (goMethodSet, bool) {
	if typ == nil || transpiler.ContainsUnusable(typ) {
		return goMethodSet{}, false
	}
	// Go calls a method through one pointer either way. A pointer to
	// anything but a named type is left to Go: no GALA code calls a method
	// on one, so a receiver typed that way was likely inferred wrongly.
	if p, isPtr := typ.(transpiler.PointerType); isPtr {
		switch p.Elem.(type) {
		case transpiler.NamedType, transpiler.GenericType:
			typ = p.Elem
		default:
			return goMethodSet{}, false
		}
	}
	switch v := typ.(type) {
	case transpiler.BasicType:
		// A predeclared type other than error and any; a name GALA declares
		// (a type parameter, a type of this package) is not one.
		if !transpiler.IsPrimitiveType(v.Name) || v.Name == "error" || v.IsAny() ||
			t.isActiveTypeParam(v.Name) || t.getTypeMeta(v.Name) != nil {
			return goMethodSet{}, false
		}
		if v.Name == "string" {
			return goMethodSet{name: v.Name, sugar: stringSugar}, true
		}
		return goMethodSet{name: v.Name}, true
	case transpiler.ArrayType, transpiler.MapType:
		return goMethodSet{name: displayType(typ), sugar: collectionSugar}, true
	case transpiler.NamedType:
		if exported {
			return t.goNamedMethodSet(v, typ)
		}
	case transpiler.GenericType:
		if nt, named := v.Base.(transpiler.NamedType); named && exported {
			return t.goNamedMethodSet(nt, typ)
		}
	}
	return goMethodSet{}, false
}

// goNamedMethodSet is knownGoMethodSet for typ, a Go named type nt or an
// instance of it.
func (t *galaASTTransformer) goNamedMethodSet(nt transpiler.NamedType, typ transpiler.Type) (goMethodSet, bool) {
	if !t.isGoTyped(nt) || t.goTypeInfo == nil {
		return goMethodSet{}, false
	}
	_, td := t.goTypeDataFor(nt)
	if td == nil || td.Kind != "struct" && td.Kind != "named" && td.Kind != "interface" {
		return goMethodSet{}, false
	}
	return goMethodSet{name: displayType(typ), td: td}, true
}
