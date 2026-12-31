package transformer

import (
	"fmt"
	"slices"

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

// innerScope is what the expressions around one bind and assign: the names an
// enclosing arm or block of an if or match hides from the scope the whole
// expression is written in, whose bindings t.currentScope holds, and the values
// it assigns. The nil innerScope has none.
type innerScope struct {
	parent *innerScope
	// free, when set, is the names free in the arm or block: any other name
	// used in it is one it binds. Such an innerScope has no name.
	free map[string]bool
	// boundValue is a name the block binds or assigns a value, written in
	// valueAt.
	boundValue
	valueAt *innerScope
	// maybe: the assignment is in a nested block, which may not run.
	maybe bool
	// captured is the var init captures, once checked says it was looked for.
	captured *varCapture
	checked  bool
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

// hides reports whether s binds name, so that it is not the outer one.
func (s *innerScope) hides(name string) bool { return s.hidesUpTo(name, nil) }

// hidesUpTo reports whether s binds name inside outer, one of its parents.
func (s *innerScope) hidesUpTo(name string, outer *innerScope) bool {
	for ; s != outer; s = s.parent {
		if s.free != nil && !s.free[name] || s.free == nil && s.name == name && !s.assigned {
			return true
		}
	}
	return false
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
		if !s.hides(c.Name) && t.isReassignable(c.Name) {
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
	for ; s != nil; s = s.parent {
		if s.free != nil {
			if !s.free[name] {
				return nil
			}
			continue
		}
		if s.name != name {
			continue
		}
		if !s.checked {
			s.checked, s.captured = true, t.varInValue(s.init, s.valueAt)
		}
		if v := s.captured; v != nil {
			return &varCapture{name: v.name, via: name, at: at}
		}
		if !s.maybe {
			return nil
		}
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
	read := false
	visitPlaceholders(e, func(n native.GalaNodeRef) {
		// A `_` a statement in e binds (`for _, x := range xs`) is none, and one
		// in a statement before the last of a block in e is that statement's.
		read = read || n.Parent().Kind() == native.GalaKIND_primary && !inEarlierStatement(n, e.node)
	})
	if !read {
		return false
	}
	inArg, outside := placeholderSites(e)
	return outside || inArg && t.resolveTranspilerTypeAsFuncType(t.trialArgType(e)) == nil
}

// inEarlierStatement reports whether n, below top, is in a statement of a
// block below top that another statement follows.
func inEarlierStatement(n, top native.GalaNodeRef) bool {
	for ; n.Ok() && n != top; n = n.Parent() {
		if n.Kind() != native.GalaKIND_statement {
			continue
		}
		if p := n.Parent(); p.Kind() == native.GalaKIND_block {
			stmts := (native.BlockNode{GalaNodeRef: p}).AllStatement()
			if stmts[len(stmts)-1].GalaNodeRef != n {
				return true
			}
		}
	}
	return false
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
	s = t.after(t.freeIn(s, b.node), stmts[:len(stmts)-1])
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

// after is s once stmts have run: with the names they bind and assign, and
// those a function literal in them assigns, which may have run by then.
func (t *galaASTTransformer) after(s *innerScope, stmts []stmtSrc) *innerScope {
	for _, stmt := range stmts {
		before := s
		if blocks := nestedBlocks(stmt.at.node, nil); len(blocks) > 0 {
			inside := t.freeIn(before, stmt.at.node)
			for _, name := range headerNames(stmt) {
				inside = &innerScope{parent: inside, boundValue: boundValue{name: name}}
			}
			for _, bound := range headerAssigns(stmt) {
				if !inside.hidesUpTo(bound.name, before) {
					s = &innerScope{parent: s, boundValue: bound, valueAt: inside, maybe: true}
				}
			}
			for _, block := range blocks {
				s = t.maybeAfter(s, before, inside, block, false)
			}
		}
		for _, lambda := range nestedLambdas(stmt.at.node, nil) {
			if block := lambda.Block(); block.Ok() {
				s = t.maybeAfter(s, before, t.freeIn(before, lambda.GalaNodeRef), block.GalaNodeRef, true)
			}
		}
		for _, bound := range t.boundValues(stmt) {
			s = &innerScope{parent: s, boundValue: bound, valueAt: before}
		}
	}
	return s
}

// headerNames is the names the header of stmt, a for, declares for its block:
// `for _, n := range xs`.
func headerNames(stmt stmtSrc) []string {
	if stmt.kind != stmtFor {
		return nil
	}
	if r, ok := stmt.forStmt().rangeClause(); ok && !r.assign {
		return declNameTexts(r.names)
	}
	if c, ok := stmt.forStmt().clause(); ok && c.init.kind == simpleShortVar {
		return declNameTexts(c.init.shortVar().names)
	}
	return nil
}

// headerAssigns is the values the header of stmt, a for, assigns:
// `for ; i < 3; h = g`.
func headerAssigns(stmt stmtSrc) []boundValue {
	if stmt.kind != stmtFor {
		return nil
	}
	c, ok := stmt.forStmt().clause()
	if !ok {
		return nil
	}
	var out []boundValue
	for _, part := range [2]simpleSrc{c.init, c.post} {
		if part.kind == simpleAssign {
			out = append(out, assignedValues(part.assign())...)
		}
	}
	return out
}

// maybeAfter is s once block, nested in a statement that starts in before and
// binds what inside adds to it, may have run: with the values the outer names
// it assigns hold at its end. A block that returns has no code after it, unless
// it is the body of a function literal, called before that code.
func (t *galaASTTransformer) maybeAfter(s, before, inside *innerScope, block native.GalaNodeRef, funcBody bool) *innerScope {
	stmts := blockStatements(block)
	if len(stmts) > 0 && stmts[len(stmts)-1].kind == stmtReturn {
		if !funcBody {
			return s
		}
		stmts = stmts[:len(stmts)-1]
	}
	if len(stmts) == 0 {
		return s
	}
	start := t.freeIn(inside, block)
	settled := make(map[string]bool)
	for in := t.after(start, stmts); in != start; in = in.parent {
		if !in.assigned || settled[in.name] || in.hidesUpTo(in.name, before) {
			continue
		}
		settled[in.name] = !in.maybe
		s = &innerScope{parent: s, boundValue: in.boundValue, valueAt: in.valueAt, maybe: true}
	}
	return s
}

// nestedBlocks appends to out the outermost blocks and match arms below n,
// outside any function literal.
func nestedBlocks(n native.GalaNodeRef, out []native.GalaNodeRef) []native.GalaNodeRef {
	switch n.Kind() {
	case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral:
		return out
	case native.GalaKIND_block, native.GalaKIND_caseClause:
		return append(out, n)
	}
	for i := range n.ChildCount() {
		if c := n.Child(i).Node(); c.Ok() {
			out = nestedBlocks(c, out)
		}
	}
	return out
}

// nestedLambdas appends to out the outermost lambdas at or below n, outside any
// block or match arm.
func nestedLambdas(n native.GalaNodeRef, out []native.LambdaExpressionNode) []native.LambdaExpressionNode {
	switch n.Kind() {
	case native.GalaKIND_lambdaExpression:
		return append(out, native.LambdaExpressionNode{GalaNodeRef: n})
	case native.GalaKIND_block, native.GalaKIND_caseClause:
		return out
	}
	for i := range n.ChildCount() {
		if c := n.Child(i).Node(); c.Ok() {
			out = nestedLambdas(c, out)
		}
	}
	return out
}

// blockStatements is the statements of n, a block or a match arm.
func blockStatements(n native.GalaNodeRef) []stmtSrc {
	if n.Kind() == native.GalaKIND_block {
		return blockSrc{node: n}.statements()
	}
	c := caseSrc{node: n}
	if body, ok := c.bodyStmt(); ok {
		return []stmtSrc{{at: body.at, kind: stmtSimple, simpleS: body}}
	}
	return c.bodyBlock().statements()
}

// boundValue is a name a statement binds or assigns, and the value it gives.
type boundValue struct {
	name     string
	init     exprSrc
	assigned bool // the statement assigns name, which another binds
}

// boundValues is the names stmt, a declaration or an assignment, gives a
// value of their own.
func (t *galaASTTransformer) boundValues(stmt stmtSrc) []boundValue {
	var names []string
	var values []exprSrc
	switch {
	case stmt.kind == stmtUse:
		// The name is bound to a resource; it hides an outer var of the name.
		names = []string{stmt.use().name}
	case stmt.kind == stmtBind || stmt.kind == stmtAlso:
		names = []string{stmt.bindClause().name}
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
		return assignedValues(stmt.simpleS.assign())
	}
	return pairValues(names, values, false)
}

// assignedValues is the names d assigns a value.
func assignedValues(d assignDecl) []boundValue {
	if d.op != "=" {
		return nil
	}
	var names []string
	for _, target := range d.lhs.exprs() {
		names = append(names, target.bareIdent())
	}
	return pairValues(names, d.rhs.exprs(), true)
}

// pairValues is each of names, but "", with its value: no expression when there
// is not one value per name (`val (n, k) = pair()`).
func pairValues(names []string, values []exprSrc, assigned bool) []boundValue {
	var out []boundValue
	for i, name := range names {
		if name != "" {
			out = append(out, boundValue{name: name, init: initializerOf(values, i, len(names)), assigned: assigned})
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
	name, members, ok := memberPath(e)
	if !ok {
		return nil
	}
	line, col := e.at().start()
	at := transpiler.SourcePos{Line: line, Column: col}
	if len(members) == 0 {
		return t.varThrough(name, at, s)
	}
	if !s.hides(name) && t.bindsVarAddress(name, members) {
		return &varCapture{name: name, at: at}
	}
	return nil
}

// memberPath is e read as a name and the members selected from it, whatever
// parentheses group them (`(h.C).Inc`); ok is false when e is anything else.
func memberPath(e exprSrc) (name string, members []string, ok bool) {
	p := e.solePostfix()
	if !p.ok() || p.hasCases() {
		return "", nil, false
	}
	if name = p.primaryIdent(); name == "" {
		inner, n := p.parenFirst()
		if n != 1 {
			return "", nil, false
		}
		if name, members, ok = memberPath(inner); !ok {
			return "", nil, false
		}
	}
	for _, s := range p.appendSuffixes(nil) {
		member, _, isMember := s.member()
		if !isMember {
			return "", nil, false
		}
		members = append(members, member)
	}
	return name, members, true
}

// bindsVarAddress reports whether the method value members select from the
// reassignable `var` name (`name.m`, `name.field.m`) keeps an address inside
// that var: the method has a pointer receiver, and the value it is selected on
// is stored in the var itself, not behind a pointer. A value receiver is copied
// where the method value is written, and so is a `val` field, which has no
// address to give (GALA-E0110).
func (t *galaASTTransformer) bindsVarAddress(name string, members []string) bool {
	if !t.isReassignable(name) {
		return false
	}
	typ, _ := t.lookupLocalBinding(name)
	last := len(members) - 1
	for _, field := range members[:last] {
		typ = t.followAliasChain(typ)
		if _, isPtr := typ.(transpiler.PointerType); isPtr || transpiler.IsUnusable(typ) {
			return false
		}
		_, meta, goType, _ := t.receiverTypeInfo(typ)
		var ok bool
		switch {
		case meta != nil && !isValField(meta, field):
			typ, ok = t.metaFieldType(typ, meta, field)
		case meta == nil && goType != nil:
			typ, ok = goType.Fields[field]
		}
		if !ok {
			return false
		}
	}
	typ = t.followAliasChain(typ)
	if _, isPtr := typ.(transpiler.PointerType); isPtr || transpiler.IsUnusable(typ) {
		return false
	}
	_, meta, goType, _ := t.receiverTypeInfo(typ)
	if meta != nil && meta.Methods[members[last]] != nil {
		return meta.Methods[members[last]].PointerReceiver
	}
	return goType != nil && goType.PointerMethods[members[last]]
}

// isValField reports whether field is a `val` field of the type meta describes.
func isValField(meta *transpiler.TypeMetadata, field string) bool {
	i := slices.Index(meta.FieldNames, field)
	return i >= 0 && i < len(meta.ImmutFlags) && meta.ImmutFlags[i]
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
	slot := t.boundarySlot(flatMap.ParamTypes[0], false)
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
