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
		return t.varInCaptures(t.lambdaCaptures(v.lambda)).err()
	}
	if t.fillsByName(slot, v.expr) {
		return t.varInCaptures(t.thunkCaptures(v.expr)).err()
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

// varInCaptures is the first of caps that is a reassignable `var`, or a local
// function value that captures one; nil when there is none.
func (t *galaASTTransformer) varInCaptures(caps []concurrency.Capture) *varCapture {
	for _, c := range caps {
		if t.isMutableVar(c.Name) {
			return &varCapture{name: c.Name, at: c.Pos}
		}
		if v := t.closureVarOf(c.Name); v != "" {
			return &varCapture{name: v, via: c.Name, at: c.Pos}
		}
	}
	return nil
}

// varInFuncValue is the reassignable `var` the function value e evaluates to
// captures, as far as e shows it: e is a function literal, a local function
// value's name, a method value bound to the var's address, or an if or match
// choosing one of those. The rest of e runs where it is written, on the
// caller's goroutine, so a var it reads (`adder(n)`) is no capture.
func (t *galaASTTransformer) varInFuncValue(e exprSrc) *varCapture {
	return t.varInChosenValue(e, nil)
}

// varInChosenValue is varInFuncValue of e, a value of an enclosing if or match
// whose free names are free: any other name e uses is bound inside that
// expression, whatever the enclosing scope calls by it. A nil free, for an e
// enclosed by none, holds every name.
func (t *galaASTTransformer) varInChosenValue(e exprSrc, free map[string]bool) *varCapture {
	if !e.ok() {
		return nil
	}
	if t.isPlaceholderFunc(e) {
		return t.varInCaptures(onlyFree(t.thunkCaptures(e), free))
	}
	form := t.classifyNative(e)
	if free == nil && (form.ifExpr.ok() || form.match.ok()) {
		free = make(map[string]bool)
		for _, c := range t.thunkCaptures(e) {
			free[c.Name] = true
		}
	}
	switch {
	case form.grouped.ok():
		return t.varInChosenValue(form.grouped, free)
	case form.lambda.ok(), form.partial.ok():
		return t.varInLiterals([]native.GalaNodeRef{e.node}, free)
	case form.ifExpr.ok():
		for _, b := range form.ifExpr.branches() {
			if v := t.varInArm(b.expr(), b.block(), free); v != nil {
				return v
			}
		}
	case form.match.ok():
		for n := range galaparser.NativeKids(form.match.node, native.GalaKIND_caseClause) {
			c := caseSrc{node: n}
			var value exprSrc
			if s, ok := c.bodyStmt(); ok {
				value = s.exprSrc()
			}
			if v := t.varInArm(value, c.bodyBlock(), free); v != nil {
				return v
			}
		}
	default:
		return t.varInNamedValue(e, free)
	}
	return nil
}

// isPlaceholderFunc reports whether e is a placeholder lambda (`_ + n`). A `_`
// inside a call's argument may instead be that call's own (`adder(xs.Map(_ *
// 2).Size())`): then e is a function value without it.
func (t *galaASTTransformer) isPlaceholderFunc(e exprSrc) bool {
	inArg, outside := placeholderSites(e)
	return outside || inArg && t.resolveTranspilerTypeAsFuncType(t.trialArgType(e)) == nil
}

// varInArm is varInChosenValue of a branch or arm, the expression value or the
// block b, which ends in its value.
func (t *galaASTTransformer) varInArm(value exprSrc, b blockSrc, free map[string]bool) *varCapture {
	if !b.node.Ok() {
		return t.varInChosenValue(value, free)
	}
	stmts := b.statements()
	if len(stmts) == 0 {
		return nil
	}
	last := stmts[len(stmts)-1]
	if value = last.valueExpr(); last.kind == stmtReturn {
		value = last.returnExpr()
	}
	if name := value.bareIdent(); name != "" && !free[name] {
		// A function value the block itself binds.
		return t.varInLiterals(funcLiteralsIn(b.node, nil), free)
	}
	return t.varInChosenValue(value, free)
}

// varInLiterals is the first reassignable `var` the function literals capture.
func (t *galaASTTransformer) varInLiterals(literals []native.GalaNodeRef, free map[string]bool) *varCapture {
	for _, lit := range literals {
		caps := concurrency.FreeVariablesInSequenceNative(nil, []native.GalaNodeRef{lit})
		if v := t.varInCaptures(onlyFree(caps, free)); v != nil {
			return v
		}
	}
	return nil
}

// onlyFree is the captures of caps named in free, all of them for a nil free.
func onlyFree(caps []concurrency.Capture, free map[string]bool) []concurrency.Capture {
	if free == nil {
		return caps
	}
	var out []concurrency.Capture
	for _, c := range caps {
		if free[c.Name] {
			out = append(out, c)
		}
	}
	return out
}

// varInNamedValue is varInFuncValue of e, a name or a method value; nil when e
// is anything else.
func (t *galaASTTransformer) varInNamedValue(e exprSrc, free map[string]bool) *varCapture {
	p := e.solePostfix()
	if !p.ok() {
		return nil
	}
	name := p.primaryIdent()
	if name == "" || free != nil && !free[name] {
		return nil
	}
	line, col := e.at().start()
	at := transpiler.SourcePos{Line: line, Column: col}
	if !p.hasSuffixes() {
		if v := t.closureVarOf(name); v != "" {
			return &varCapture{name: v, via: name, at: at}
		}
		return nil
	}
	if t.bindsVarAddress(name, p) {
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
	if !t.isMutableVar(name) {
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

// funcLiteralsIn appends to out the lambdas and partial functions below n,
// but for those inside a call or index, which that takes.
func funcLiteralsIn(n native.GalaNodeRef, out []native.GalaNodeRef) []native.GalaNodeRef {
	switch n.Kind() {
	case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral:
		return append(out, n)
	case native.GalaKIND_postfixSuffix:
		return out
	}
	for i := range n.ChildCount() {
		if c := n.Child(i).Node(); c.Ok() {
			out = funcLiteralsIn(c, out)
		}
	}
	return out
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
	return t.varInCaptures(caps).err()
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
