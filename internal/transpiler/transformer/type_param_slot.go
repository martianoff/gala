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
	if len(t.activeTypeParams) == 0 {
		return nil
	}
	if t.unconstrainedCarried(typ) {
		return nil
	}
	if t.loweringGoCtorDefault() {
		if t.typedIntoTypeParam(expr, typ) != nil {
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

// typedValueMisfit is the type of expr when Go rejects expr where typ is
// expected for every type argument: typedIntoTypeParam, for a slot Go
// assigns such a value to for none. A type parameter takes no value of a
// named type (`int`, `Option[int]`); a value of an unnamed one (`[]int`) it
// may take, as its constraint allows. A type built from one that is no
// interface (`Option[T]`, `func(int) T`) is identical to no type that does
// not name it; an interface built from one (`Showable[T]`) may hold it.
func (t *galaASTTransformer) typedValueMisfit(expr ast.Expr, typ transpiler.Type) transpiler.Type {
	vt := t.typedIntoTypeParam(expr, typ)
	if vt == nil {
		return nil
	}
	if _, _, bare := t.constrainedTypeParam(t.followAliasChain(typ)); bare {
		if isNamedValueType(t.followAliasChain(vt)) {
			return vt
		}
		return nil
	}
	if t.isInterfaceType(typ) {
		return nil
	}
	return vt
}

// ownTypeParamConstraint is the constraint of name, a type parameter in
// scope whose constraint is known: the enclosing declaration's, and in a
// default the use site's it carries, not one only bound to read a default in
// its own declaration's scope (onlyTypeParams).
func (t *galaASTTransformer) ownTypeParamConstraint(name string) (transpiler.Type, bool) {
	if !t.activeTypeParams[name] {
		return nil, false
	}
	c, ok := t.typeParamConstraints[name]
	return c, ok
}

// isNamedValueType reports whether typ is a named type, which a type
// parameter takes no value of: any basic type but `any` (`int`, `error`, a
// declared type), or a generic or package-qualified one (`Option[int]`).
func isNamedValueType(typ transpiler.Type) bool {
	switch v := typ.(type) {
	case transpiler.BasicType:
		return !v.IsAny()
	case transpiler.NamedType, transpiler.GenericType:
		return true
	}
	return false
}
