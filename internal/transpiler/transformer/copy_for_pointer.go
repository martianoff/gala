package transformer

import (
	"fmt"
	"go/ast"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// notePointerCopy records copied, a lowered `p.Copy(...)` whose receiver is
// a pointer (isPointerCopy).
func (t *galaASTTransformer) notePointerCopy(copied ast.Expr) {
	if t.ptrCopies == nil {
		t.ptrCopies = make(map[ast.Expr]bool)
	}
	t.ptrCopies[copied] = true
}

// isPointerRecv reports whether recv, a lowered Copy receiver, is a pointer
// (through aliases of the pointer type too).
func (t *galaASTTransformer) isPointerRecv(recv ast.Expr) bool {
	typ, _ := t.copyReceiverType(t.probeExprType(recv))
	_, isPtr := typ.(transpiler.PointerType)
	return isPtr
}

// isPointerCopy reports whether expr is a Copy whose receiver is a pointer:
// one with field overrides, whose lowering notePointerCopy recorded, or
// `p.Copy()`, a call of the struct's Copy method Go reaches through the
// pointer, which does not go through transformCopyCall. Either is a copy of
// the struct, not a pointer.
func (t *galaASTTransformer) isPointerCopy(expr ast.Expr) bool {
	if t.ptrCopies[expr] {
		return true
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) > 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Copy" && t.isPointerRecv(sel.X)
}

// checkCopyForPointer rejects expr, a Copy of the struct a pointer points to
// (isPointerCopy), filling a slot of type expected, a pointer to that
// struct (`func bump(r *Cfg) *Cfg = r.Copy(Level = 2)`): the copy is a
// `Cfg`, which Go does not take for a `*Cfg` (GALA-E0153). It is the
// mirror of GALA-E0099 (checkPointerForValue), a pointer where its struct
// is expected.
func (t *galaASTTransformer) checkCopyForPointer(expr ast.Expr, expected transpiler.Type, at srcNode) error {
	if !at.ok() {
		return nil
	}
	ptr, isPtr := t.followAliasChain(expected).(transpiler.PointerType)
	if !isPtr || !t.isPointerCopy(ast.Unparen(expr)) {
		return nil
	}
	valType := t.probeExprType(expr)
	if _, isPtrVal := t.followAliasChain(valType).(transpiler.PointerType); isPtrVal {
		return nil
	}
	if t.pointeeOfSlot(ptr, valType) == nil {
		return nil
	}
	text := at.sourceText()
	r := at.rng()
	return spanErrorAt(galaerr.CodeCopyForPointer, r, r,
		fmt.Sprintf("%s is %s, a copy of the struct the pointer points to, not %s", text, withArticle(displayType(valType)), withArticle(displayType(expected))),
		fmt.Sprintf("take the address of a var holding the copy (`var c = %s`, then `&c`)", text))
}
