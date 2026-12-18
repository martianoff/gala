package transformer

import (
	"fmt"
	"strconv"
	"strings"

	"martianoff/gala/internal/transpiler"
)

// anonymousStructTypeHint is the GALA-E0090 hint: the ways to reach the
// value without writing its type.
const anonymousStructTypeHint = "pass the value only between Go calls, where Go infers its type, or read its exported fields; " +
	"or give the type a name on the Go side"

// anonymousStructTypeMessage is the GALA-E0090 message for typ, a type that
// is or holds an anonymous Go struct type with an unexported field
// (transpiler.StructType.Hidden).
//
// Such a type comes only from Go: GALA has no syntax for it. It is typed, so
// a value of it can pass through, be received from or have its fields read,
// and the generated Go writes it wherever it has to (a type argument, a var,
// field or parameter type, a result type) when all its fields are exported.
// Go lets no other package write one with an unexported field or field type,
// and a field type the type model does not record exactly (unsafe.Pointer,
// an interface with an unexported method) would be written as another type,
// so there typeToExpr raises GALA-E0090 instead.
func (t *galaASTTransformer) anonymousStructTypeMessage(typ transpiler.Type) string {
	what := "holds"
	if _, ok := typ.(transpiler.StructType); ok {
		what = "is"
	}
	return fmt.Sprintf("type `%s` %s an anonymous Go struct type with an unexported field or field type, which GALA cannot write", t.diagTypeName(typ), what)
}

// embeddedFieldName is the name Go gives an embedded field of type typ: the
// name of the type, without its package, type arguments or pointer.
func embeddedFieldName(typ transpiler.Type) string {
	if p, ok := typ.(transpiler.PointerType); ok {
		typ = p.Elem
	}
	_, name := splitPackageQualifier(typ.BaseName())
	return name
}

// emptyStructSpelling is how typeToExpr writes the empty struct type.
const emptyStructSpelling = "struct{}"

// goStringLiteral is s as a Go string literal: raw, as struct tags are
// usually written, unless s holds a backquote or a carriage return.
func goStringLiteral(s string) string {
	if strings.ContainsAny(s, "`\r") {
		return strconv.Quote(s)
	}
	return "`" + s + "`"
}
