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
// captures, as far as e shows it: e is a function literal, an if or match
// choosing one, a local function value's name, or a method value bound to the
// var's address. The rest of e runs where it is written, on the caller's
// goroutine, so a var it reads (`adder(n)`) is no capture.
func (t *galaASTTransformer) varInFuncValue(e exprSrc) *varCapture {
	for {
		first, n := t.parenthesized(e)
		if n != 1 {
			break
		}
		e = first
	}
	if !e.ok() {
		return nil
	}
	if countPlaceholders(e) > 0 {
		return t.varInCaptures(t.thunkCaptures(e))
	}
	if p := e.solePostfix(); p.ok() && !p.hasCases() {
		if name := p.primaryIdent(); name != "" {
			line, col := e.at().start()
			at := transpiler.SourcePos{Line: line, Column: col}
			if t.bindsVarAddress(name, p) {
				return &varCapture{name: name, at: at}
			}
			if v := t.closureVarOf(name); v != "" && !p.hasSuffixes() {
				return &varCapture{name: v, via: name, at: at}
			}
			return nil
		}
	}
	literals := funcLiteralsIn(e.node, nil)
	if len(literals) == 0 {
		return nil
	}
	// A name e binds around a literal (a match arm's pattern) is free in the
	// literal but not in e.
	free := make(map[string]bool)
	for _, c := range t.thunkCaptures(e) {
		free[c.Name] = true
	}
	for _, lit := range literals {
		var caps []concurrency.Capture
		for _, c := range concurrency.FreeVariablesInSequenceNative(nil, []native.GalaNodeRef{lit}) {
			if free[c.Name] {
				caps = append(caps, c)
			}
		}
		if v := t.varInCaptures(caps); v != nil {
			return v
		}
	}
	return nil
}

// bindsVarAddress reports whether p, an expression starting from name, is a
// method value `name.m` that keeps the address of the reassignable `var`
// name: m has a pointer receiver and name holds a value. A value receiver is
// copied where the method value is written.
func (t *galaASTTransformer) bindsVarAddress(name string, p postfixSrc) bool {
	var buf [2]suffixSrc
	suffixes := p.appendSuffixes(buf[:0])
	if len(suffixes) != 1 || !t.isMutableVar(name) {
		return false
	}
	member, _, ok := suffixes[0].member()
	if !ok {
		return false
	}
	typ, _ := t.lookupLocalBinding(name)
	if _, isPtr := typ.(transpiler.PointerType); isPtr || transpiler.IsUnusable(typ) {
		return false
	}
	meta := t.getTypeMeta(typ.BaseName())
	return meta != nil && meta.Methods[member] != nil && meta.Methods[member].PointerReceiver
}

// funcLiteralsIn appends to out the lambdas and partial functions below n that
// may be n's value: none inside a call or index, whose value is its result,
// nor in the subject of a match, whose value is one of its arms'.
func funcLiteralsIn(n native.GalaNodeRef, out []native.GalaNodeRef) []native.GalaNodeRef {
	switch n.Kind() {
	case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral:
		return append(out, n)
	case native.GalaKIND_postfixExpr:
		p := postfixSrc{node: n}
		if p.hasCases() {
			for arm := range galaparser.NativeKids(n, native.GalaKIND_caseClause) {
				out = funcLiteralsIn(arm, out)
			}
			return out
		}
		if p.hasSuffixes() {
			return out
		}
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
