package transformer

import (
	"bytes"
	"go/printer"
	"go/token"
	"testing"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"

	"github.com/stretchr/testify/assert"
)

// A generic parameter typed as a channel binds its type parameter from a
// channel argument of either direction: a `chan T` fills a `<-chan T`.
func TestUnifyChanTypes(t *testing.T) {
	tr := NewGalaASTTransformer().(*galaASTTransformer)
	pattern := transpiler.ChanType{Elem: transpiler.BasicType{Name: "T"}, Dir: transpiler.ChanRecv}
	concrete := transpiler.ChanType{Elem: transpiler.BasicType{Name: "int"}}

	inferred := map[string]transpiler.Type{}
	assert.True(t, tr.unifyForInference(pattern, concrete, []string{"T"}, inferred))
	assert.Equal(t, transpiler.BasicType{Name: "int"}, inferred["T"])
}

// Go reads `chan <-chan T` as `chan<- (chan T)`, so a bidirectional channel of
// a receive-only channel keeps its parentheses in emitted Go.
func TestNestedChanTypeExpr(t *testing.T) {
	tr := NewGalaASTTransformer().(*galaASTTransformer)
	inner := transpiler.ChanType{Elem: transpiler.BasicType{Name: "int"}, Dir: transpiler.ChanRecv}

	for _, tt := range []struct {
		typ  transpiler.ChanType
		want string
	}{
		{transpiler.ChanType{Elem: inner}, "chan (<-chan int)"},
		{transpiler.ChanType{Elem: inner, Dir: transpiler.ChanRecv}, "<-chan <-chan int"},
		{transpiler.ChanType{Elem: inner, Dir: transpiler.ChanSend}, "chan<- <-chan int"},
	} {
		var buf bytes.Buffer
		assert.NoError(t, printer.Fprint(&buf, token.NewFileSet(), tr.typeToExpr(tt.typ)))
		assert.Equal(t, tt.want, buf.String())
		assert.Equal(t, tt.want, tt.typ.String())
	}
}

// An anonymous Go struct type whose fields are all exported is written as
// Go declares it, tags kept, and reads back as the same type; one with an
// unexported field, however deep it sits, is GALA-E0090.
func TestStructTypeExpr(t *testing.T) {
	tr := NewGalaASTTransformer().(*galaASTTransformer)
	empty := transpiler.StructType{}
	tagged := transpiler.StructType{Fields: []transpiler.StructField{
		{Name: "X", Type: transpiler.BasicType{Name: "int"}, Tag: `json:"x"`},
		{Name: "Base", Type: transpiler.NamedType{Package: "lib", Name: "Base"}, Embedded: true},
	}}
	for _, typ := range []transpiler.Type{
		empty,
		tagged,
		transpiler.ChanType{Elem: empty, Dir: transpiler.ChanRecv},
		transpiler.GenericType{Base: transpiler.NamedType{Package: "std", Name: "Option"}, Params: []transpiler.Type{tagged}},
	} {
		expr := tr.typeToExpr(typ)
		assert.Equal(t, typ.String(), tr.astTypeToTranspilerType(expr).String())
	}
	var buf bytes.Buffer
	assert.NoError(t, printer.Fprint(&buf, token.NewFileSet(), tr.typeToExpr(tagged)))
	assert.Contains(t, buf.String(), "X\tint\t`json:\"x\"`")
	buf.Reset()
	assert.NoError(t, printer.Fprint(&buf, token.NewFileSet(), tr.typeToExpr(empty)))
	assert.Equal(t, "struct{}", buf.String())

	hidden := transpiler.StructType{Fields: []transpiler.StructField{{Name: "n", Type: transpiler.BasicType{Name: "int"}}}}
	embedded := transpiler.StructType{Fields: []transpiler.StructField{{Name: "state", Type: transpiler.NamedType{Package: "lib", Name: "state"}, Embedded: true}}}
	for _, typ := range []transpiler.Type{
		hidden,
		embedded,
		transpiler.ChanType{Elem: hidden, Dir: transpiler.ChanRecv},
		transpiler.FuncType{Results: []transpiler.Type{transpiler.PointerType{Elem: hidden}}},
		transpiler.MapType{Key: transpiler.BasicType{Name: "string"}, Elem: transpiler.ArrayType{Elem: transpiler.StructType{Fields: []transpiler.StructField{{Name: "In", Type: hidden}}}}},
	} {
		func() {
			defer func() {
				err, ok := recover().(*galaerr.SemanticError)
				if assert.True(t, ok, "%s: expected a semantic error", typ) {
					assert.Equal(t, galaerr.CodeAnonymousStructType, err.Code, typ.String())
				}
			}()
			tr.typeToExpr(typ)
		}()
	}
}

// An inline interface, and a fixed-length array (as an anonymous struct's
// field reads), are emitted as Go spells them.
func TestFieldTypeExpr(t *testing.T) {
	tr := NewGalaASTTransformer().(*galaASTTransformer)
	for _, tt := range []struct {
		typ  transpiler.Type
		want string
	}{
		{transpiler.ArrayType{Elem: transpiler.ArrayType{Elem: transpiler.BasicType{Name: "string"}, Len: 2, Fixed: true}}, "[][2]string"},
		{transpiler.InterfaceType{Methods: []transpiler.InterfaceMethod{
			{Name: "Area", Type: transpiler.FuncType{Results: []transpiler.Type{transpiler.BasicType{Name: "int"}}}},
			{Name: "Scale", Type: transpiler.FuncType{Params: []transpiler.Type{transpiler.BasicType{Name: "int"}}}},
		}}, "interface {\n\tArea() int\n\tScale(int)\n}"},
	} {
		var buf bytes.Buffer
		expr := tr.typeToExpr(tt.typ)
		assert.NoError(t, printer.Fprint(&buf, token.NewFileSet(), expr))
		assert.Equal(t, tt.want, buf.String())
		assert.Equal(t, tt.typ.String(), tr.astTypeToTranspilerType(expr).String(), "the emitted type reads back as itself")
	}
}
