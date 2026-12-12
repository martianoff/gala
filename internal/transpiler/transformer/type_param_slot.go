package transformer

import (
	"fmt"
	"go/ast"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// checkTypedTypeParamSlot rejects expr, the lowered value written at at that
// fills a slot of type typ naming a type parameter of the enclosing
// declaration, when Go rejects it there whatever the type argument
// (typedValueMisfit): a value of a type of its own (`someInt()`, an `int`)
// for a `T`. In a generic Go constructor's default it only takes note
// (goCtorDefault): the constructor then takes the field as a parameter.
func (t *galaASTTransformer) checkTypedTypeParamSlot(expr ast.Expr, typ transpiler.Type, at srcNode) error {
	if t.loweringGoCtorDefault() {
		if t.typedIntoTypeParam(expr, typ, t.goCtor.constraints) != nil {
			t.goCtor.untypable = true
		}
		return nil
	}
	if !at.ok() {
		return nil
	}
	vt := t.typedValueMisfit(expr, typ)
	if vt == nil {
		return nil
	}
	r := at.rng()
	return spanErrorAt(galaerr.CodeTypedValueForTypeParam, r, r,
		fmt.Sprintf("%s is %s, which cannot be %s, the type expected here: Go assigns a type parameter no value of a type of its own",
			at.sourceText(), withArticle(displayType(vt)), displayType(typ)),
		fmt.Sprintf("build the value where %[1]s is known, or take it as a parameter of type %[1]s", displayType(typ)))
}

// typedValueMisfit is the type of expr when Go rejects expr where typ, naming
// a type parameter the enclosing declaration declares (its constraint is
// known: not one only bound to read another declaration's default, see
// onlyTypeParams), is expected: typedIntoTypeParam, for a slot Go assigns
// such a value to for no type argument. A type parameter takes no value of a
// named type (`int`, `Option[int]`); a value of an unnamed one (`[]int`) it
// may take, as its constraint allows. A type built from one that is no
// interface (`Option[T]`, `func(int) T`) is identical to no type that does
// not name it; an interface built from one (`Showable[T]`) may hold it.
func (t *galaASTTransformer) typedValueMisfit(expr ast.Expr, typ transpiler.Type) transpiler.Type {
	own := make(map[string]transpiler.Type, len(t.typeParamConstraints))
	for name, c := range t.typeParamConstraints {
		if t.activeTypeParams[name] {
			own[name] = c
		}
	}
	vt := t.typedIntoTypeParam(expr, typ, own)
	if vt == nil {
		return nil
	}
	if param, ok := typ.(transpiler.BasicType); ok && t.activeTypeParams[param.Name] {
		if !isNamedValueType(t.followAliasChain(vt)) {
			return nil
		}
		return vt
	}
	if t.isInterfaceType(typ) {
		return nil
	}
	return vt
}

// isNamedValueType reports whether typ is a named type, which a type
// parameter takes no value of: a predeclared type but `any` (`int`,
// `error`), or a declared one (`Box`, `Option[int]`).
func isNamedValueType(typ transpiler.Type) bool {
	switch v := typ.(type) {
	case transpiler.BasicType:
		return v.Name != "any" && v.Name != "interface{}"
	case transpiler.NamedType, transpiler.GenericType:
		return true
	}
	return false
}
