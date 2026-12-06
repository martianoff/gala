package transformer

import (
	"fmt"
	"go/token"
	"maps"
	"slices"
	"strings"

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
// methods included. Anything else stands down: a Go struct with an embedded
// field (a promoted field may hold a function), an alias, a type GALA
// metadata also describes, a pointer to a pointer, and a type the Go type
// information does not describe.

// stringSugar and collectionSugar are the methods a GALA call on a string,
// or on a slice or map, may name that Go does not have: the sugar lowered to
// len and utf8.RuneCountInString.
var (
	stringSugar     = map[string]bool{"Size": true, "ByteSize": true}
	collectionSugar = map[string]bool{"Size": true}
)

// unknownGoMethodError reports method, called on a value of type recvType,
// when recvType is a Go type whose whole method set is known and lacks it.
func (t *galaASTTransformer) unknownGoMethodError(recvType transpiler.Type, method string, c callSrc) error {
	if method == "" {
		return nil
	}
	methods, name, ok := t.goMethodSet(recvType, token.IsExported(method))
	if !ok || methods[method] {
		return nil
	}
	line, col, exact := callAnchorPos(c)
	names := slices.Sorted(maps.Keys(methods))
	hint := fmt.Sprintf("%s has no methods", name)
	if best := nearestName(method, names); best != "" {
		hint = fmt.Sprintf("did you mean `%s`?", best)
	} else if len(names) > 0 {
		const show = 8
		shown, suffix := names, ""
		if len(shown) > show {
			shown, suffix = shown[:show], ", ..."
		}
		hint = fmt.Sprintf("%s has: %s%s", name, strings.Join(shown, ", "), suffix)
	}
	err := galaerr.NewCodedSemanticError(galaerr.CodeUnknownMethod, line, col,
		fmt.Sprintf("%s has no method %s", name, method), hint)
	if exact {
		err = err.WithSpan(col + len([]rune(method)))
	}
	return err
}

// goMethodSet returns the names of the methods a value of type typ has, and
// how the type is written, when typ is a Go type whose method set is wholly
// known (see the notes above); ok is false otherwise. Go type information
// records the unexported methods of a type of another package only for its
// own, so a Go named type is judged only for an exported name.
func (t *galaASTTransformer) goMethodSet(typ transpiler.Type, exported bool) (methods map[string]bool, name string, ok bool) {
	if typ == nil || transpiler.ContainsUnusable(typ) {
		return nil, "", false
	}
	// Go calls a method through one pointer either way.
	if p, isPtr := typ.(transpiler.PointerType); isPtr {
		typ = p.Elem
	}
	switch v := typ.(type) {
	case transpiler.BasicType:
		// A predeclared type other than error and any; a name GALA declares
		// (a type parameter, a type of this package) is not one.
		if !transpiler.IsPrimitiveType(v.Name) || v.Name == "error" || v.IsAny() ||
			t.isActiveTypeParam(v.Name) || t.getTypeMeta(v.Name) != nil {
			return nil, "", false
		}
		if v.Name == "string" {
			return stringSugar, v.Name, true
		}
		return nil, v.Name, true
	case transpiler.ArrayType, transpiler.MapType:
		return collectionSugar, displayType(typ), true
	case transpiler.NamedType:
		if exported {
			return t.goNamedMethodSet(v, typ)
		}
	case transpiler.GenericType:
		if nt, named := v.Base.(transpiler.NamedType); named && exported {
			return t.goNamedMethodSet(nt, typ)
		}
	}
	return nil, "", false
}

// goNamedMethodSet is goMethodSet for typ, a Go named type nt or an instance
// of it.
func (t *galaASTTransformer) goNamedMethodSet(nt transpiler.NamedType, typ transpiler.Type) (map[string]bool, string, bool) {
	if !t.isGoTyped(nt) || t.goTypeInfo == nil {
		return nil, "", false
	}
	_, td := t.goTypeDataFor(nt)
	if td == nil {
		return nil, "", false
	}
	switch td.Kind {
	case "struct":
		// A field holding a function is called as a method is; one an
		// embedded struct promotes is not recorded here.
		for field, ft := range td.Fields {
			if field == transpiler.EmbeddedFieldName(ft) {
				return nil, "", false
			}
		}
	case "named", "interface":
	default:
		return nil, "", false
	}
	methods := make(map[string]bool, len(td.Methods)+len(td.Fields))
	for m := range td.Methods {
		methods[m] = true
	}
	for f := range td.Fields {
		methods[f] = true
	}
	return methods, displayType(typ), true
}
