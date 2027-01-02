package transformer

import (
	"errors"
	"go/ast"
	"maps"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// returnSlot is the result type that a `return` and a `bind` block see in the
// body being lowered: the result type of the innermost function, lambda, or
// construct lowered to an IIFE.
//
// A lambda has its own slot, never the enclosing function's. When its result
// type is known (an annotation, or a concrete expected type) typ holds it. When
// it is not, the slot is fillable: the body's own values fill it, in any order.
// A `return` whose value has a settled type fills the slot; one whose value
// does not (`return None()`, `return Failure(e)`) is deferred and lowered again
// once the whole body is lowered (see settleReturnSlot).
type returnSlot struct {
	typ      transpiler.Type
	fillable bool
	void     bool     // a function's or lambda's that has no result: a `return` in it takes no value
	written  bool     // typ is as a declaration writes it (see slot.written)
	body     blockSrc // a lambda's block body: its trailing value is a result value
	deferred []deferredReturn
	// typeParams are the type parameters of the enclosing function
	// declaration and its receiver, in scope for every slot inside it: a type
	// naming one of them is resolved (see isSettledType).
	typeParams map[string]bool
	// funcName is the GALA name of the function declaration the slot belongs
	// to (see sourceFunctionName), for diagnostics; "" for a lambda.
	funcName string
	// goResults follows the result values of a body Go calls with results
	// ending in `error` (see resultSlot); nil for any other body.
	goResults *goResultsBody
	// givesTry is set for a lambda whose result is to be a Try, its type
	// argument known or not, or, with no expected result, one of whose values
	// is a Try other than a fallible Go call's (noteTryValue). Read for the
	// thunk of a Try (see lowerTryThunkReturns).
	givesTry bool
	// writtenError is set for the thunk of a Try written with the result type
	// `error`: an error-only call is that value.
	writtenError bool
}

// deferredReturn is a result value (a `return` value or the body's trailing
// value) in a fillable slot that had no settled type when it was reached.
// value is the expression emitted for it so far, replaced wherever it appears
// once the value is settled; scope is the lexical scope it is lowered in
// again, and bound the names bound there then (boundNow): one the block binds
// further down is not in scope at the return.
type deferredReturn struct {
	value ast.Expr
	expr  exprSrc
	scope *scope
	bound []map[string]bool
}

// boundNow is the names bound in s and each scope around it, innermost first.
func (s *scope) boundNow() []map[string]bool {
	var bound []map[string]bool
	for ; s != nil; s = s.parent {
		bound = append(bound, maps.Clone(s.vals))
	}
	return bound
}

// withBound takes the names bound in s, and the scopes around it, since bound
// (boundNow) out of them, and returns the function that puts them back.
func (s *scope) withBound(bound []map[string]bool) func() {
	var back []func()
	for _, then := range bound {
		for name := range maps.Clone(s.vals) {
			if _, ok := then[name]; !ok {
				back = append(back, saveEntry(s.vals, name), saveEntry(s.valTypes, name),
					saveEntry(s.boxedVals, name), saveEntry(s.mutable, name), saveEntry(s.sendable, name))
			}
		}
		s = s.parent
	}
	return func() {
		for _, restore := range back {
			restore()
		}
	}
}

// enterReturnSlot makes s the current return slot and returns the function
// that restores the previous one, for `defer t.enterReturnSlot(s)()`. A slot
// nested in a function (a lambda's, an IIFE's) keeps the function's type
// parameters.
func (t *galaASTTransformer) enterReturnSlot(s returnSlot) func() {
	prev := t.returnSlot
	if s.typeParams == nil {
		s.typeParams = prev.typeParams
	}
	t.returnSlot = s
	return func() { t.returnSlot = prev }
}

// declaredTypeParams is the set of type parameter names a function declaration
// brings into scope: its own and its receiver's. It is never nil, so a
// function's slot does not inherit an outer declaration's.
func declaredTypeParams(own *ast.FieldList, receiver []*ast.Field) map[string]bool {
	names := map[string]bool{}
	fields := receiver
	if own != nil {
		fields = append(append([]*ast.Field{}, own.List...), receiver...)
	}
	for _, f := range fields {
		for _, n := range f.Names {
			names[n.Name] = true
		}
	}
	return names
}

// enterIIFEReturnSlot is enterReturnSlot for a value-position construct
// lowered to an IIFE (a match or an if-expression), whose value fills a slot
// of type typ. A `return` in it leaves only the IIFE, so it sees typ — none
// when the slot has no type — and never the enclosing function's result type,
// nor an enclosing lambda's fillable slot.
func (t *galaASTTransformer) enterIIFEReturnSlot(typ transpiler.Type) func() {
	return t.enterReturnSlot(returnSlot{typ: typ})
}

// isSettledType reports whether typ can fix a lambda's result slot: it is
// concrete and fully resolved — no masked part, not any or void, and no leaf
// naming a type parameter that is not in scope (the `T` of `Failure(e)`'s
// `Try[T]` before T is known).
func (t *galaASTTransformer) isSettledType(typ transpiler.Type) bool {
	return !typeHasMaskedPart(typ) && !typ.IsAny() && !typ.IsVoid() && !t.typeMentionsUnresolvedTypeParam(typ)
}

// typeMentionsUnresolvedTypeParam reports whether typ has a leaf that is
// neither a primitive, a known type, nor a type parameter of the declaration
// being lowered: a type parameter of some callee left unbound.
func (t *galaASTTransformer) typeMentionsUnresolvedTypeParam(typ transpiler.Type) bool {
	switch v := typ.(type) {
	case transpiler.BasicType:
		return t.isUnresolvedTypeParamName(v.Name)
	case transpiler.NamedType:
		return v.Package == "" && t.isUnresolvedTypeParamName(v.Name)
	case transpiler.GenericType:
		for _, p := range v.Params {
			if t.typeMentionsUnresolvedTypeParam(p) {
				return true
			}
		}
		return false
	case transpiler.ArrayType:
		return t.typeMentionsUnresolvedTypeParam(v.Elem)
	case transpiler.ChanType:
		return t.typeMentionsUnresolvedTypeParam(v.Elem)
	case transpiler.StructType, transpiler.InterfaceType:
		return slices.ContainsFunc(transpiler.MemberTypes(v), t.typeMentionsUnresolvedTypeParam)
	case transpiler.PointerType:
		return t.typeMentionsUnresolvedTypeParam(v.Elem)
	case transpiler.MapType:
		return t.typeMentionsUnresolvedTypeParam(v.Key) || t.typeMentionsUnresolvedTypeParam(v.Elem)
	case transpiler.FuncType:
		for _, p := range v.Params {
			if t.typeMentionsUnresolvedTypeParam(p) {
				return true
			}
		}
		for _, r := range v.Results {
			if t.typeMentionsUnresolvedTypeParam(r) {
				return true
			}
		}
	}
	return false
}

func (t *galaASTTransformer) isUnresolvedTypeParamName(name string) bool {
	if name == "" || transpiler.IsPrimitiveType(name) || t.activeTypeParams[name] || t.returnSlot.typeParams[name] {
		return false
	}
	// A type the hand-written Go of a dot-imported GALA package declares has
	// no GALA metadata, but it is a type all the same.
	return t.lookupTypeName(name).IsNil() && t.dotImportedGoTypeKey(name) == ""
}

// tryFillReturnSlot fills a fillable, still empty slot with typ when typ is
// settled. It reports whether the slot now has a type.
func (t *galaASTTransformer) tryFillReturnSlot(typ transpiler.Type) bool {
	s := &t.returnSlot
	if !transpiler.IsUnusable(s.typ) {
		return true
	}
	if !s.fillable || transpiler.IsUnusable(typ) || !t.isSettledType(typ) {
		return false
	}
	s.typ = typ
	return true
}

// lowerReturnValue lowers the value of a `return` statement against the
// current slot; in a fillable slot that is still empty, through
// lowerFillingValue.
func (t *galaASTTransformer) lowerReturnValue(e exprSrc) (*ast.ReturnStmt, error) {
	if t.returnSlotPending() {
		expr, err := t.lowerFillingValue(e, true)
		if err != nil {
			return nil, err
		}
		return &ast.ReturnStmt{Results: []ast.Expr{expr}}, nil
	}
	expr, err := t.lowerResultAgainst(e, t.resultSlot(t.returnSlot.typ), false)
	if err != nil {
		return nil, err
	}
	expr = t.unwrapImmutable(expr)
	t.noteTryValue(expr)
	return &ast.ReturnStmt{Results: []ast.Expr{expr}}, nil
}

// noteTryValue records on a fillable slot that value, one of the lambda's, is
// a Try (returnSlot.givesTry).
func (t *galaASTTransformer) noteTryValue(value ast.Expr) {
	if !t.returnSlot.fillable || t.returnSlot.givesTry || t.goResultFails(value) != nil {
		return
	}
	if lit, _, _ := t.goCallBranches(value); lit != nil {
		return
	}
	_, t.returnSlot.givesTry = transpiler.TryElem(t.followAliasChain(t.getExprTypeName(value)))
}

// resultSlot is the slot of type typ a result value of the current function
// or lambda fills: it carries the body's goResultsBody, so each value is
// checked as the Go results it becomes (see lowerGoResultsValue). Such a value
// may be a Try or a Tuple, so typ is not the one type it can have (written).
func (t *galaASTTransformer) resultSlot(typ transpiler.Type) slot {
	return slot{typ: typ, goResults: t.returnSlot.goResults, written: t.returnSlot.written && t.returnSlot.goResults == nil}
}

// returnSlotPending reports whether the current slot is fillable and still
// empty: its lambda's result values are lowered through lowerFillingValue.
func (t *galaASTTransformer) returnSlotPending() bool {
	return t.returnSlot.fillable && transpiler.IsUnusable(t.returnSlot.typ)
}

// lowerFillingValue lowers a result value of a lambda whose slot is pending —
// a `return` value, or the body's trailing value — on its own. A settled type
// fills the slot. A value that fails to lower is deferred until the body is
// lowered (see settleReturnSlot) and emitted as a placeholder meanwhile, so a
// `return` still reads as a value return (a statement-position match whose
// arm holds it is inlined, not lowered to a void IIFE). A `return` value whose
// type is not settled is deferred too (deferUnsettled); a trailing value is
// not, since it may legitimately be void or have a type the transpiler cannot
// name.
//
// A value of a lambda Go calls with several results is checked as it is
// lowered (see lowerGoResultsValue); a value it rejects (GALA-E0134) is an
// error at once, since lowering it again cannot make it fit.
func (t *galaASTTransformer) lowerFillingValue(e exprSrc, deferUnsettled bool) (ast.Expr, error) {
	expr, err := t.lowerAgainst(e, t.resultSlot(nil), false)
	if err == nil {
		expr = t.unwrapImmutable(expr)
		t.noteTryValue(expr)
		// A diverging call (`Panic(...)`) yields no value to type the slot
		// with, and none to settle later: it lowers to a statement.
		if t.isNoReturnCallExpr(expr) || t.tryFillReturnSlot(t.getExprTypeName(expr)) || !deferUnsettled {
			return expr, nil
		}
	} else if isGoResultsBodyValueError(err) {
		return nil, err
	} else {
		expr = ast.NewIdent("nil")
		t.returnSlot.givesTry = true // a `Failure(e)`, or no value a Go call goes with
	}
	t.returnSlot.deferred = append(t.returnSlot.deferred, deferredReturn{
		value: expr, expr: e, scope: t.currentScope, bound: t.currentScope.boundNow(),
	})
	return expr, nil
}

// isGoResultsBodyValueError reports whether err is GALA-E0134.
func isGoResultsBodyValueError(err error) bool {
	var se *galaerr.SemanticError
	return errors.As(err, &se) && se.Code == galaerr.CodeGoResultsBodyValue
}

// errorAtOutermostCall reports whether err is a semantic error anchored at the
// argument list of the call e is (`Failure(e)`), as opposed to one nested
// inside it (`describe(Failure(e))`). A constructor call's errors are
// anchored at its argument list, or at its `(` when it has none.
func (t *galaASTTransformer) errorAtOutermostCall(err error, e exprSrc) bool {
	var se *galaerr.SemanticError
	p := e.solePostfix()
	if !errors.As(err, &se) || !p.ok() || p.hasCases() {
		return false
	}
	suffixes := p.suffixes()
	if len(suffixes) == 0 {
		return false
	}
	call := suffixes[len(suffixes)-1]
	if call.opener() != "(" {
		return false
	}
	anchor := call.at()
	if args := call.args(); args.at.ok() {
		anchor = args.at
	}
	line, col := anchor.start()
	return se.Line == line && se.Column == col
}

// unresolvedLambdaResultMsg reports a lambda whose result type nothing settles.
const unresolvedLambdaResultMsg = "cannot infer the result type of this lambda: no `return` or result value has a fully known type — annotate the lambda's result type (e.g. `(x int) Option[int] => { ... }`)"

// settleReturnSlot finishes a fillable slot once the lambda body is lowered.
// If no `return` filled it, the body's other result values (the promoted
// trailing value, a `bind` chain) are tried. Each deferred return is then
// lowered again in its own scope: against the filled slot, or — when nothing
// filled it — on its own, where a value that still has no settled type is an
// error.
func (t *galaASTTransformer) settleReturnSlot(body *ast.BlockStmt) error {
	s := &t.returnSlot
	if !s.fillable || len(s.deferred) == 0 {
		return nil
	}
	// The deferred values must not fill the slot.
	deferred := make(map[ast.Expr]bool, len(s.deferred))
	for _, d := range s.deferred {
		deferred[d.value] = true
	}
	if transpiler.IsUnusable(s.typ) {
		ast.Inspect(body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncLit:
				return false // a nested function's returns are its own
			case *ast.ReturnStmt:
				if len(n.Results) == 1 && !deferred[n.Results[0]] {
					t.tryFillReturnSlot(t.getExprTypeName(n.Results[0]))
				}
			}
			return transpiler.IsUnusable(s.typ)
		})
	}
	filled := !transpiler.IsUnusable(s.typ)
	settled := make(map[ast.Expr]ast.Expr, len(s.deferred))
	outerScope := t.currentScope
	defer func() { t.currentScope = outerScope }()
	for _, d := range s.deferred {
		t.currentScope = d.scope
		// Against the body's slot, so a value of a Go-results lambda is
		// checked (see lowerGoResultsValue).
		rebind := d.scope.withBound(d.bound)
		expr, err := t.lowerResultAgainst(d.expr, t.resultSlot(s.typ), false)
		settles := filled
		if err == nil {
			expr = t.unwrapImmutable(expr)
			settles = settles || t.isSettledType(t.getExprTypeName(expr))
		}
		rebind()
		// A constructor with no type argument that is itself the value of an
		// unfilled slot (`return Failure(e)`) is the lambda's missing result
		// type, which is what the user has to annotate. One nested deeper
		// keeps its own GALA-E0018.
		if err != nil {
			if filled || !isUninferredTypeArgError(err) || !t.errorAtOutermostCall(err, d.expr) {
				return err
			}
			return t.semanticErrorAtNode(d.expr.at(), unresolvedLambdaResultMsg)
		}
		if !settles {
			return t.semanticErrorAtNode(d.expr.at(), unresolvedLambdaResultMsg)
		}
		settled[d.value] = expr
	}
	// Put each settled value where its placeholder was emitted: a return
	// (possibly inside a bind continuation), the trailing statement, or the
	// store of a return's value in a match whose `use` is released at its end
	// (see scopeReleases).
	placed := make(map[ast.Expr]bool, len(settled))
	place := func(slot *ast.Expr) {
		if expr, ok := settled[*slot]; ok {
			placed[*slot] = true
			*slot = expr
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ReturnStmt:
			if len(n.Results) == 1 {
				place(&n.Results[0])
			}
		case *ast.ExprStmt:
			place(&n.X)
		case *ast.AssignStmt:
			if len(n.Rhs) == 1 {
				place(&n.Rhs[0])
			}
		}
		return true
	})
	for _, d := range s.deferred {
		if !placed[d.value] {
			return t.semanticErrorAtNode(d.expr.at(), "internal error: the lowered result value was not found in the lambda body")
		}
	}
	s.deferred = nil
	return nil
}
