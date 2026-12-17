package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// Taking the address of an immutable value
//
// `&x` yields a *T, and a *T writes. A val, a parameter not declared `var`, a
// receiver, an immutable field and a field reached through a val cannot be
// changed, so none of them has an address (GALA-E0076): the value is passed
// itself, or the binding is declared `var` where Go needs a *T. Neither has
// a var written Immutable[T] (a box var): it is typed T, but its value is
// held in an immutable box, which has no addressable T in it.

// immutableAddressError reports `&operand` when operand is immutable, or nil.
// at is the unary expression, operandAt its operand (a unaryExpr), and
// operand the operand's lowering, used for the field paths a bare name does
// not cover. Only a diagnostic reads the operand's source text.
func (t *galaASTTransformer) immutableAddressError(at, operandAt srcNode, operand ast.Expr) error {
	name, fixed := t.addressOperandBinding(operandAt)
	var why, hint string
	box := t.boxVarRoot(operand)
	if box != nil && t.boxVarPlace(box) == nil {
		box = nil // a val that holds a box var's box (`val y = w`) is a val
	}
	switch {
	case box != nil:
		why, hint = t.boxVarAddressReason(box)
	case fixed == fixedParam:
		why, hint = fmt.Sprintf("parameter %s is not declared `var`", name), addressHint(name, fmt.Sprintf("declare the parameter `var %s`", name))
	case fixed.isReceiver():
		why, hint = fmt.Sprintf("receiver %s is immutable", name), t.receiverAddressHint(name, fixed)
	case strings.Contains(name, "."):
		why, hint = fmt.Sprintf("%s is a val", name), addressHint(name, "copy it into a local `var`")
	case name != "":
		why, hint = fmt.Sprintf("%s is a val", name), addressHint(name, fmt.Sprintf("declare it `var %s`", name))
	default:
		why, hint = t.immutablePathReason(operand)
	}
	if why == "" {
		return nil
	}
	text := operandAt.sourceText()
	line, col := at.start()
	return galaerr.NewCodedSemanticError(galaerr.CodeAddressOfImmutable, line, col,
		fmt.Sprintf("cannot take the address of %s: %s", text, why), hint,
	).WithSpan(col + 1 + len([]rune(text)))
}

// addressOperandBinding is immutablePostfixBinding of operand, a unaryExpr,
// when it is a postfix expression with no unary operator.
func (t *galaASTTransformer) addressOperandBinding(operand srcNode) (string, fixedBinding) {
	var p postfixSrc
	if u := (native.UnaryExprNode{GalaNodeRef: operand.node}); operand.node.Ok() && !u.UnaryOp().Ok() {
		p = postfixSrc{node: u.PostfixExpr().GalaNodeRef}
	}
	return t.immutablePostfixBinding(p)
}

// receiverAddressHint is the hint for `&recv`: a pointer receiver is already
// the pointer, and a value receiver becomes one.
func (t *galaASTTransformer) receiverAddressHint(name string, fixed fixedBinding) string {
	if fixed == fixedPointerReceiver {
		return fmt.Sprintf("%s is already a pointer; pass %s itself", name, name)
	}
	typ := t.getValType(name)
	recv := "T"
	if !transpiler.IsUnusable(typ) {
		recv = displayType(typ)
	}
	return addressHint(name, fmt.Sprintf("declare a pointer receiver (%s *%s)", name, recv))
}

// boxVarPlace is the box var e, a lowered expression, reads as a place: a
// var written Immutable[T]. A val bound to a box var's box (`val y = w`) is
// no place, so nil.
func (t *galaASTTransformer) boxVarPlace(e ast.Expr) ast.Expr {
	box, ok := t.asBox(e).(*ast.Ident)
	if !ok || !t.isBoxVar(box.Name) {
		return t.importedBoxVar(e)
	}
	if b, ok := t.lookupBinding("", box.Name); ok && b.isVal {
		return nil
	}
	return box
}

// boxVarRoot is the box var operand, a lowered address operand, reads or
// reaches a field or fixed-array element of (`w`, `w.n`, `w.arr[0]`), or
// nil. A path through a pointer (`w.n` for an Immutable[*P]) reaches the
// pointee, which has an address, so nil; so does one through a type not
// resolved, which may be a pointer.
func (t *galaASTTransformer) boxVarRoot(operand ast.Expr) ast.Expr {
	for {
		operand = ast.Unparen(operand)
		if box, ok := t.asBox(operand).(*ast.Ident); ok && t.isBoxVar(box.Name) {
			return box
		}
		if box := t.importedBoxVar(operand); box != nil {
			return box
		}
		var x ast.Expr
		switch e := operand.(type) {
		case *ast.SelectorExpr:
			x = e.X
			if xType := t.getExprTypeName(x); t.selectsThroughPointer(xType) || transpiler.IsUnusable(xType) {
				return nil
			}
		case *ast.IndexExpr:
			x = e.X
			if arr, ok := t.getExprTypeName(x).(transpiler.ArrayType); !ok || !arr.Fixed {
				return nil
			}
		default:
			return nil
		}
		operand = x
	}
}

// boxAddressState is a box var's address (boxAddress): its GALA-E0076, and
// whether a slot took it. The error stays once taken: a later slot it does
// not fit still reports it.
type boxAddressState struct {
	err   error
	taken bool
}

// boxAddress is `&box`, the address of the box var box's own box, written
// at at: typed `*Immutable[T]`, and held in boxAddresses until a slot that
// spells that box takes it (takesBoxAddress).
func (t *galaASTTransformer) boxAddress(box ast.Expr, at srcNode) ast.Expr {
	addr := &ast.UnaryExpr{Op: token.AND, X: box}
	t.markOperand(addr, operandBoxAddress)
	t.exprTypeCache[addr] = transpiler.PointerType{Elem: transpiler.GenericType{
		Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: transpiler.TypeImmutable},
		Params: []transpiler.Type{t.boxVarElem(box)},
	}, NonNull: true}
	if t.boxAddresses == nil {
		t.boxAddresses = make(map[ast.Node]*boxAddressState)
	}
	t.boxAddresses[addr] = &boxAddressState{err: t.boxAddressError(at, box)}
	return addr
}

// checkStrayBoxAddresses reports the first `&w` of a box var in file that no
// slot took (boxAddresses): an untyped one (`val p = &w`), or one on a path
// that never asked for its slot (GALA-E0076). A lowering that was thrown
// away is not in file.
func (t *galaASTTransformer) checkStrayBoxAddresses(file *ast.File) error {
	if len(t.boxAddresses) == 0 {
		return nil
	}
	var stray error
	ast.Inspect(file, func(n ast.Node) bool {
		if st, ok := t.boxAddresses[n]; ok && !st.taken && stray == nil {
			stray = st.err
		}
		return stray == nil
	})
	return stray
}

// boxAddressForSlot reports `&w` of a box var, arg lowered as the box's
// address (operandBoxAddress), filling a parameter s that does not take that
// box (takesBoxAddress), GALA-E0076. The parameter as the callee writes it
// (declared) must take it too: a bare type parameter (`u U`) does not spell
// the box, whatever the argument binds it to. Any other arg is nil.
func (t *galaASTTransformer) boxAddressForSlot(arg ast.Expr, s slot) error {
	if !t.isBoxAddress(arg) {
		return nil
	}
	addr := ast.Unparen(arg).(*ast.UnaryExpr)
	typ := s.typ
	if typ == nil || transpiler.IsUnusable(typ) {
		typ = s.declared
	}
	declaredFits := s.declared == nil || transpiler.IsUnusable(s.declared) || t.fitsBoxAddress(addr, s.declared)
	if declaredFits && t.takesBoxAddress(addr, typ) {
		return nil
	}
	if st := t.boxAddresses[addr]; st != nil {
		st.taken = true // reported here
		return st.err
	}
	return nil
}

// takesBoxAddress reports whether a slot of type typ takes addr, a box var's
// address (boxAddress), and if so settles it: a `*Immutable[T]` (also
// `Ptr[Immutable[T]]`, an alias of one, or a by-name one) of the var's
// element type T. An `inout Immutable[T]` parameter's type is that pointer.
func (t *galaASTTransformer) takesBoxAddress(addr *ast.UnaryExpr, typ transpiler.Type) bool {
	if !t.fitsBoxAddress(addr, typ) {
		return false
	}
	t.takeBoxAddress(addr)
	return true
}

// takeBoxAddress marks expr, when it is a box var's address, taken, so
// checkStrayBoxAddresses leaves it: for a use that reads the box itself
// (`(&w).Get()`), which any box address fits.
func (t *galaASTTransformer) takeBoxAddress(expr ast.Expr) {
	if st := t.boxAddresses[ast.Unparen(expr)]; st != nil {
		st.taken = true
	}
}

// isBoxAddress reports whether expr is a box var's address (boxAddress).
func (t *galaASTTransformer) isBoxAddress(expr ast.Expr) bool {
	addr, ok := ast.Unparen(expr).(*ast.UnaryExpr)
	return ok && t.marked(addr, operandBoxAddress)
}

// fitsBoxAddress is takesBoxAddress without settling expr.
func (t *galaASTTransformer) fitsBoxAddress(expr ast.Expr, typ transpiler.Type) bool {
	addr, ok := ast.Unparen(expr).(*ast.UnaryExpr)
	if !ok {
		return false
	}
	// A by-name parameter (`p => *Immutable[T]`) takes its thunk's result.
	if ft, ok := typ.(transpiler.FuncType); ok && len(ft.Params) == 0 && len(ft.Results) == 1 {
		typ = ft.Results[0]
	}
	if typ == nil {
		return false
	}
	elem, ok := t.boxPointerElem(typ)
	if !ok {
		return false
	}
	if box, isIdent := addr.X.(*ast.Ident); isIdent {
		return t.isBoxOf(box, elem)
	}
	// A box var of another package (`lib.W`), compared as isBoxOf compares.
	return t.boxElemFits(t.boxVarElem(addr.X), elem)
}

// boxPointerElem is the element type T of typ when typ spells a pointer to a
// box: `*Immutable[T]`, also through Ptr or a named pointer type.
func (t *galaASTTransformer) boxPointerElem(typ transpiler.Type) (transpiler.Type, bool) {
	view, _ := t.pointerView(typ, nil)
	ptr, ok := view.(transpiler.PointerType)
	if !ok {
		return nil, false
	}
	return t.immutableElemType(ptr.Elem)
}

// importedBoxVar is e, a lowered read (`lib.W.Get()`) or place (`lib.W`), as
// the selector of the box var of another package it reads: a package-level
// var written `Immutable[T]`. Any other e is nil.
func (t *galaASTTransformer) importedBoxVar(e ast.Expr) ast.Expr {
	if get := immutableGetReceiver(e); get != nil {
		e = get.X
	}
	return t.importedBoxed(e, false)
}

// boxVarElem is the element type T of box, a box var (`w`, or `lib.W` of
// another package) written `Immutable[T]`.
func (t *galaASTTransformer) boxVarElem(box ast.Expr) transpiler.Type {
	if id, ok := box.(*ast.Ident); ok {
		return t.boxElem(id.Name)
	}
	if sel, ok := box.(*ast.SelectorExpr); ok {
		if pkg, ok := sel.X.(*ast.Ident); ok {
			if pv := t.importedPackageVal(pkg.Name, sel.Sel.Name); pv != nil {
				if elem, ok := t.immutableElemType(pv.Type); ok {
					return elem
				}
				return pv.Type
			}
		}
	}
	return transpiler.NilType{}
}

// settleBoxAddress lets a typed slot other than a parameter (a typed val, a
// field, a result) take expr when it is a box var's address
// (takesBoxAddress); one it does not take stays for checkStrayBoxAddresses.
func (t *galaASTTransformer) settleBoxAddress(expr ast.Expr, typ transpiler.Type) {
	if t.isBoxAddress(expr) {
		t.takesBoxAddress(ast.Unparen(expr).(*ast.UnaryExpr), typ)
	}
}

// boxAddressError is the GALA-E0076 of `&box`, written at at, filling a
// parameter that does not take the box.
func (t *galaASTTransformer) boxAddressError(at srcNode, box ast.Expr) error {
	why, hint := t.boxVarAddressReason(box)
	text := at.sourceText()
	line, col := at.start()
	return galaerr.NewCodedSemanticError(galaerr.CodeAddressOfImmutable, line, col,
		fmt.Sprintf("cannot take the address of %s: %s", strings.TrimPrefix(text, "&"), why), hint,
	).WithSpan(col + 1 + len([]rune(text)))
}

// boxVarAddressReason is why `&w`, or `&w.n`, of the box var box has no
// address, and the hint: its value is held in an immutable box, so a var of
// the plain type is what has one.
func (t *galaASTTransformer) boxVarAddressReason(box ast.Expr) (why, hint string) {
	elem := "T"
	if typ := t.boxVarElem(box); !transpiler.IsUnusable(typ) {
		elem = displayType(typ)
	}
	name := types.ExprString(box)
	why = fmt.Sprintf("%s holds its value immutably, in an Immutable[%s], which has no addressable %s", name, elem, elem)
	if id, ok := box.(*ast.Ident); ok {
		return why, addressHint(name, fmt.Sprintf("declare it `var %s %s`", id.Name, elem))
	}
	return why, addressHint(name, fmt.Sprintf("copy it into a local `var x %s`", elem))
}

// addressHint is the hint for the address of the immutable binding name: how
// to make it addressable.
func addressHint(name, how string) string {
	return fmt.Sprintf("pass %s itself; %s where a pointer is needed", name, how)
}

// immutableFieldWriteError reports a write (`o.n = v`, `o.n++`) to a field
// that is immutable or reached through a val, or returns nil. target is the
// lowered target; a bare name is checked by immutableWriteError.
func (t *galaASTTransformer) immutableFieldWriteError(targetAt srcNode, target ast.Expr, verb string) error {
	if _, bare := target.(*ast.Ident); bare {
		return nil
	}
	why, hint := t.immutablePathReason(target)
	if why == "" {
		return nil
	}
	err := t.semanticErrorAtNode(targetAt, fmt.Sprintf("cannot %s %s: %s", verb, targetAt.sourceText(), why))
	err.Hint = hint
	return err
}

// immutablePathReason says why a lowered field path is immutable — it
// reaches an immutable field, or a val, before any pointer — with a hint, or
// returns "" when it is addressable and writable. A field of a pointee is
// always writable, so the walk stops at the first pointer, and at a type it
// cannot resolve, which may be one.
func (t *galaASTTransformer) immutablePathReason(expr ast.Expr) (why, hint string) {
	switch e := expr.(type) {
	case *ast.CompositeLit:
		return "", "" // a fresh value
	case *ast.Ident:
		// A local val is a plain Go variable, so Go would let the write
		// through; a package-level one is read through `.Get()` (below).
		if t.isPlainVal(e.Name) {
			return reachedThroughVal(e.Name)
		}
	case *ast.ParenExpr:
		return t.immutablePathReason(e.X)
	case *ast.SelectorExpr:
		if xType := t.getExprTypeName(e.X); t.selectsThroughPointer(xType) || transpiler.IsUnusable(xType) {
			return "", ""
		}
		return t.immutablePathReason(e.X)
	case *ast.CallExpr:
		// `.Get()` is how a val, an immutable field or an imported val is read.
		x, ok := t.immutableGetOperand(e)
		if !ok {
			return "", ""
		}
		switch x := x.(type) {
		case *ast.Ident:
			return reachedThroughVal(x.Name)
		case *ast.SelectorExpr:
			if pkg, ok := x.X.(*ast.Ident); ok && t.importedPackageVal(pkg.Name, x.Sel.Name) != nil {
				return fmt.Sprintf("it is reached through val %s.%s", pkg.Name, x.Sel.Name),
					"copy it into a local `var`"
			}
			return fmt.Sprintf("field %s is immutable", x.Sel.Name),
				fmt.Sprintf("declare the field `var %s`", x.Sel.Name)
		}
		return "it is immutable", "copy it into a local `var`"
	}
	if t.isImmutableType(t.getExprTypeName(expr)) {
		return "it is immutable", "copy it into a local `var`"
	}
	return "", ""
}

// reachedThroughVal is immutablePathReason's answer for a path rooted at the
// val name.
func reachedThroughVal(name string) (why, hint string) {
	return fmt.Sprintf("it is reached through val %s", name), fmt.Sprintf("declare it `var %s`", name)
}

// A local val is a plain Go variable, so Go itself would let a write, an `&`
// or a pointer-receiver call through any path rooted at it. GALA rejects the
// ones it can judge (immutablePathReason, addressableReceiver); a path it
// cannot judge — one that indexes (a Go array and a slice look alike to it)
// or crosses a value of unresolved type — keeps the val's boxed shape at its
// root: `std.NewImmutable(x).Get()`, a call result, which Go addresses
// exactly as it did the boxed val's `x.Get()`. Go then rejects a write to an
// array element or a struct field, and lets one through a slice, map or
// pointer.

// sealPlainValPath returns path with its root re-boxed when the path is
// rooted at a local val, crosses no known pointer, and indexes or crosses a
// value of unresolved type; otherwise path itself.
func (t *galaASTTransformer) sealPlainValPath(path ast.Expr) ast.Expr {
	root, judged := t.plainValPathRoot(path)
	if root == nil || judged {
		return path
	}
	boxed := &ast.CallExpr{Fun: &ast.SelectorExpr{
		X:   &ast.CallExpr{Fun: t.stdIdent(transpiler.FuncNewImmutable), Args: []ast.Expr{root}},
		Sel: ast.NewIdent(transpiler.MethodGet),
	}}
	t.markOperand(boxed, operandBoxGet) // reads the val, changes nothing
	return t.replacePathRoot(path, boxed)
}

// plainValPathRoot returns the local val a selector/index path is rooted at,
// or nil when the path crosses a known pointer or has another root. judged
// reports that every value on the path has a resolved type and none is
// indexed, so GALA's own checks already decided it.
func (t *galaASTTransformer) plainValPathRoot(path ast.Expr) (root *ast.Ident, judged bool) {
	// Find the root first, without typing anything: most paths are not
	// rooted at a local val.
	if id, ok := pathRootIdent(path); !ok || !t.isPlainVal(id.Name) {
		return nil, false
	}
	judged = true
	for {
		switch e := path.(type) {
		case *ast.Ident:
			return e, judged && !transpiler.IsUnusable(t.getExprTypeName(e))
		case *ast.ParenExpr:
			path = e.X
		case *ast.SelectorExpr:
			xType := t.getExprTypeName(e.X)
			if t.selectsThroughPointer(xType) {
				return nil, false
			}
			judged = judged && !transpiler.IsUnusable(xType)
			path = e.X
		case *ast.IndexExpr:
			switch t.getExprTypeName(e.X).(type) {
			case transpiler.PointerType:
				return nil, false
			case transpiler.MapType:
				// A map element is written in the shared map, whichever
				// way the map is reached, and is never addressable.
				return nil, false
			}
			judged = false
			path = e.X
		default:
			return nil, false
		}
	}
}

// replacePathRoot rebuilds a selector/index path with its root ident
// replaced by root. Each rebuilt node keeps the operand marks of the node it
// replaces, for orderOperands.
func (t *galaASTTransformer) replacePathRoot(path, root ast.Expr) ast.Expr {
	var rebuilt ast.Expr
	switch e := path.(type) {
	case *ast.ParenExpr:
		rebuilt = &ast.ParenExpr{X: t.replacePathRoot(e.X, root)}
	case *ast.SelectorExpr:
		rebuilt = &ast.SelectorExpr{X: t.replacePathRoot(e.X, root), Sel: e.Sel}
	case *ast.IndexExpr:
		rebuilt = &ast.IndexExpr{X: t.replacePathRoot(e.X, root), Index: e.Index}
	default:
		return root
	}
	t.copyMarks(path, rebuilt)
	return rebuilt
}

// pathRootIdent returns the ident a selector/index path starts from.
func pathRootIdent(path ast.Expr) (*ast.Ident, bool) {
	for {
		switch e := path.(type) {
		case *ast.Ident:
			return e, true
		case *ast.ParenExpr:
			path = e.X
		case *ast.SelectorExpr:
			path = e.X
		case *ast.IndexExpr:
			path = e.X
		default:
			return nil, false
		}
	}
}
