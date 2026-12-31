package transformer

import (
	"fmt"

	"martianoff/gala/galaerr"
	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/concurrency"
)

// The capture check of an `AsyncCallback[F]` boundary: a function that runs
// on another goroutine later, as Future.Map's does, may capture no
// reassignable `var` (GALA-E0037). A captured `val` of any type is allowed,
// where a `Sendable[F]` (concurrency_check.go) needs a shareable one.
//
// The var may be captured through a local function value (`val g = () => n`,
// `fut.Map((x) => x + g())`), so the scope records the var each such name's
// closure captures (recordClosureVar). A function value of any other origin,
// a parameter or a call's result, says nothing about its captures and is
// allowed, as any val is.

// varCapture is a reassignable `var` a function value captures: at is where,
// and via the local function value it is captured through, "" for none.
type varCapture struct {
	name string
	via  string
	at   transpiler.SourcePos
}

// enforceCallbackCaptures runs the capture check for v, the argument filling
// slot, an `AsyncCallback[F]`.
func (t *galaASTTransformer) enforceCallbackCaptures(slot transpiler.Type, v argValue) error {
	if v.lambda.ok() {
		return t.varInCaptures(t.lambdaCaptures(v.lambda), nil).err()
	}
	if t.fillsByName(slot, v.expr) {
		return t.varInCaptures(t.thunkCaptures(v.expr), nil).err()
	}
	return t.varInFuncValue(v.expr).err()
}

// fillsByName reports whether e, filling slot, is a by-name argument, the body
// of the thunk passed, rather than a function value of its own.
func (t *galaASTTransformer) fillsByName(slot transpiler.Type, e exprSrc) bool {
	inner, _ := transpiler.UnwrapSendable(slot)
	ft := t.resolveTranspilerTypeAsFuncType(inner)
	if ft == nil || len(ft.Params) > 0 {
		return false
	}
	return !t.lambdaIn(e).ok() && t.resolveTranspilerTypeAsFuncType(t.trialArgType(e)) == nil
}

// innerScope is what the expressions around one bind: the names an enclosing
// arm or block of an if or match hides from the scope the whole expression is
// written in, whose bindings t.currentScope holds. The nil innerScope hides
// none.
type innerScope struct {
	parent *innerScope
	// free, when set, is the names free in the arm or block: any other name
	// used in it is one it binds.
	free map[string]bool
	// name is a binding of the block, and init the value it is given,
	// written in initAt.
	name   string
	init   exprSrc
	initAt *innerScope
}

// freeIn is parent inside n, an arm or a block.
func (t *galaASTTransformer) freeIn(parent *innerScope, n native.GalaNodeRef) *innerScope {
	free := make(map[string]bool)
	for _, c := range concurrency.FreeVariablesInSequenceNative(nil, []native.GalaNodeRef{n}) {
		if _, isValue := t.valueUses(c); isValue {
			free[c.Name] = true
		}
	}
	return &innerScope{parent: parent, free: free}
}

// lookup finds name in s: hidden says that s binds it, to init, evaluated in
// at, when that is known.
func (s *innerScope) lookup(name string) (init exprSrc, at *innerScope, hidden bool) {
	for ; s != nil; s = s.parent {
		if s.free == nil && s.name == name {
			return s.init, s.initAt, true
		}
		if s.free != nil && !s.free[name] {
			return exprSrc{}, nil, true
		}
	}
	return exprSrc{}, nil, false
}

// varInCaptures is the first of caps, the captures of a closure written in s,
// that is a reassignable `var`, or a local function value that captures one;
// nil when there is none.
func (t *galaASTTransformer) varInCaptures(caps []concurrency.Capture, s *innerScope) *varCapture {
	for _, c := range caps {
		if s == nil && t.bindingScope(c.Name) == nil {
			continue // no variable (see checkSendableCaptures)
		}
		c, isValue := t.valueUses(c)
		if !isValue {
			continue
		}
		if _, _, hidden := s.lookup(c.Name); !hidden && t.isReassignable(c.Name) {
			return &varCapture{name: c.Name, at: c.Pos}
		}
		if v := t.varThrough(c.Name, c.Pos, s); v != nil {
			return v
		}
	}
	return nil
}

// varThrough is the reassignable `var` captured by the function value name,
// used at at in s, is bound to; nil for none.
func (t *galaASTTransformer) varThrough(name string, at transpiler.SourcePos, s *innerScope) *varCapture {
	if init, initAt, hidden := s.lookup(name); hidden {
		if v := t.varInValue(init, initAt); v != nil {
			return &varCapture{name: v.name, via: name, at: at}
		}
		return nil
	}
	if v := t.closureVarOf(name); v != "" && !t.isForeignDefaultName(name) {
		return &varCapture{name: v, via: name, at: at}
	}
	return nil
}

// varInFuncValue is the reassignable `var` the function value e evaluates to
// captures, as far as e shows it: e is a function literal, a local function
// value's name, a method value bound to the var's address, or an if or match
// choosing one of those. The rest of e runs where it is written, on the
// caller's goroutine, so a var it reads (`adder(n)`) is no capture.
func (t *galaASTTransformer) varInFuncValue(e exprSrc) *varCapture {
	return t.varInValue(e, nil)
}

// varInValue is varInFuncValue of e, written in s.
func (t *galaASTTransformer) varInValue(e exprSrc, s *innerScope) *varCapture {
	if !e.ok() {
		return nil
	}
	if t.isPlaceholderFunc(e) {
		return t.varInCaptures(t.thunkCaptures(e), s)
	}
	form := t.classifyNative(e)
	switch {
	case form.grouped.ok():
		return t.varInValue(form.grouped, s)
	case form.lambda.ok(), form.partial.ok():
		return t.varInCaptures(concurrency.FreeVariablesInSequenceNative(nil, []native.GalaNodeRef{e.node}), s)
	case form.ifExpr.ok():
		for _, b := range form.ifExpr.branches() {
			if v := t.varInArm(b.expr(), b.block(), s); v != nil {
				return v
			}
		}
		return nil
	case form.match.ok():
		for n := range galaparser.NativeKids(form.match.node, native.GalaKIND_caseClause) {
			c := caseSrc{node: n}
			var value exprSrc
			if body, ok := c.bodyStmt(); ok {
				value = body.exprSrc()
			}
			if v := t.varInArm(value, c.bodyBlock(), t.freeIn(s, n)); v != nil {
				return v
			}
		}
		return nil
	}
	return t.varInNamedValue(e, s)
}

// isPlaceholderFunc reports whether e is a placeholder lambda (`_ + n`). A `_`
// inside a call's argument may instead be that call's own (`adder(xs.Map(_ *
// 2).Size())`): then e is a function value without it.
func (t *galaASTTransformer) isPlaceholderFunc(e exprSrc) bool {
	inArg, outside := placeholderSites(e)
	return outside || inArg && t.resolveTranspilerTypeAsFuncType(t.trialArgType(e)) == nil
}

// varInArm is varInValue of a branch or arm: the expression value, or the
// block b, which ends in its value.
func (t *galaASTTransformer) varInArm(value exprSrc, b blockSrc, s *innerScope) *varCapture {
	if !b.ok() {
		return t.varInValue(value, s)
	}
	stmts := b.statements()
	if len(stmts) == 0 {
		return nil
	}
	s = t.freeIn(s, b.node)
	for _, stmt := range stmts[:len(stmts)-1] {
		before := s
		for _, bound := range t.boundValues(stmt) {
			s = &innerScope{parent: s, name: bound.name, init: bound.init, initAt: before}
		}
	}
	last := stmts[len(stmts)-1]
	for ifS := last.ifStmt(); ifS.ok(); ifS = ifS.elseIf() {
		for _, inner := range [2]blockSrc{ifS.block(0), ifS.block(1)} {
			if v := t.varInArm(exprSrc{}, inner, s); v != nil {
				return v
			}
		}
	}
	if value = last.valueExpr(); last.kind == stmtReturn {
		value = last.returnExpr()
	}
	return t.varInValue(value, s)
}

// boundValue is a name a statement binds or assigns, and the value it gives.
type boundValue struct {
	name string
	init exprSrc
}

// boundValues is the names stmt, a declaration or an assignment, gives a
// value of their own.
func (t *galaASTTransformer) boundValues(stmt stmtSrc) []boundValue {
	var names []string
	var values []exprSrc
	switch {
	case stmt.kind == stmtVal || stmt.kind == stmtVar:
		d := stmt.binding(t)
		names, values = declNameTexts(d.names), d.exprs.exprs()
		if d.tuple.ok() && len(values) == 1 {
			values = tupleComponents(values[0])
		}
	case stmt.simpleS.kind == simpleShortVar:
		d := stmt.simpleS.shortVar()
		names, values = declNameTexts(d.names), d.exprs.exprs()
	case stmt.simpleS.kind == simpleAssign:
		d := stmt.simpleS.assign()
		if d.op != "=" {
			return nil
		}
		for _, target := range d.lhs.exprs() {
			names = append(names, target.bareIdent())
		}
		values = d.rhs.exprs()
	}
	if len(names) != len(values) {
		return nil
	}
	var out []boundValue
	for i, name := range names {
		if name != "" {
			out = append(out, boundValue{name: name, init: values[i]})
		}
	}
	return out
}

// declNameTexts is the names of names.
func declNameTexts(names []declName) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = n.text
	}
	return out
}

// tupleComponents is the components of the tuple literal e, nil when e is
// none.
func tupleComponents(e exprSrc) []exprSrc {
	elems, _ := patExpr{exprSrc: e}.tupleElems()
	out := make([]exprSrc, len(elems))
	for i, el := range elems {
		out[i] = el.exprSrc
	}
	return out
}

// varInNamedValue is varInFuncValue of e, a name or a method value written in
// s; nil when e is anything else.
func (t *galaASTTransformer) varInNamedValue(e exprSrc, s *innerScope) *varCapture {
	p := e.solePostfix()
	if !p.ok() {
		return nil
	}
	name := p.primaryIdent()
	for name == "" {
		// A receiver in parentheses, `(c).Inc`.
		inner, n := p.parenFirst()
		if p = inner.solePostfix(); n != 1 || !p.ok() || p.hasSuffixes() || p.hasCases() {
			return nil
		}
		name = p.primaryIdent()
	}
	p = e.solePostfix()
	line, col := e.at().start()
	at := transpiler.SourcePos{Line: line, Column: col}
	if !p.hasSuffixes() {
		return t.varThrough(name, at, s)
	}
	if _, _, hidden := s.lookup(name); !hidden && t.bindsVarAddress(name, p) {
		return &varCapture{name: name, at: at}
	}
	return nil
}

// bindsVarAddress reports whether p, an expression starting from name, is a
// method value `name.m` or `name.field.m` that keeps an address inside the
// reassignable `var` name: m has a pointer receiver, and the value it is
// selected on is stored in the var itself, not behind a pointer. A value
// receiver is copied where the method value is written.
func (t *galaASTTransformer) bindsVarAddress(name string, p postfixSrc) bool {
	if !t.isReassignable(name) {
		return false
	}
	typ, _ := t.lookupLocalBinding(name)
	suffixes := p.appendSuffixes(nil)
	for i, s := range suffixes {
		member, _, ok := s.member()
		if !ok || transpiler.IsUnusable(typ) {
			return false
		}
		typ = t.followAliasChain(typ)
		if _, isPtr := typ.(transpiler.PointerType); isPtr {
			return false
		}
		meta := t.getTypeMeta(typ.BaseName())
		if meta == nil {
			return false
		}
		if i == len(suffixes)-1 {
			method := meta.Methods[member]
			return method != nil && method.PointerReceiver
		}
		if typ, ok = t.metaFieldType(typ, meta, member); !ok {
			return false
		}
	}
	return false
}

// closureVarIn is the reassignable `var` captured by init, the initializer of
// a local binding of type typ, when that is a function value; "" for none.
func (t *galaASTTransformer) closureVarIn(typ transpiler.Type, init exprSrc) string {
	if !init.ok() || t.resolveTranspilerTypeAsFuncType(typ) == nil {
		return ""
	}
	if v := t.varInFuncValue(init); v != nil {
		return v.name
	}
	return ""
}

// checkBindCaptures runs the capture check for the continuation of a `bind`
// group, the callback its lowering passes to the monad's FlatMap, when that
// parameter is a boundary, as for the same FlatMap written out. group is the
// clauses the continuation binds; its body is later, the clauses it goes on to
// evaluate itself, then rest, the statements after them.
func (t *galaASTTransformer) checkBindCaptures(group, later []preppedBind, rest []stmtSrc) error {
	flatMap := group[0].typeMeta.Methods["FlatMap"]
	if len(flatMap.ParamTypes) == 0 {
		return nil
	}
	slot := flatMap.ParamTypes[0]
	if _, boundary := transpiler.UnwrapSendable(slot); !boundary {
		return nil
	}
	names := make([]string, len(group))
	for i, p := range group {
		names[i] = p.name
	}
	body := make([]native.GalaNodeRef, 0, len(later)+len(rest))
	for _, p := range later {
		body = append(body, p.at.node)
	}
	for _, s := range rest {
		body = append(body, s.at.node)
	}
	t.nativeCaptureCheck()
	caps := concurrency.FreeVariablesInSequenceNative(names, body)
	if transpiler.IsSendable(slot) {
		return t.checkSendableCaptures(caps)
	}
	return t.varInCaptures(caps, nil).err()
}

// err is the GALA-E0037 error for v, nil for no capture.
func (v *varCapture) err() error {
	if v == nil {
		return nil
	}
	if v.via == "" {
		return unshareableVarCaptureError(concurrency.Capture{Name: v.name, Pos: v.at})
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUnshareableCapture,
		v.at.Line, v.at.Column,
		fmt.Sprintf("function value %q crosses a concurrency boundary and captures reassignable var %q — a data race, because the enclosing scope may reassign it while the goroutine runs", v.via, v.name),
		fmt.Sprintf("snapshot %q into an immutable `val` and capture that in %q", v.name, v.via),
	)
}
