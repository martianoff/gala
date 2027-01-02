package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
	"slices"
	"strings"
)

// lowerSimpleStatement lowers s. mutable makes the names a `:=` declares
// mutable (they can be incremented or decremented): the init statement of a
// for loop.
func (t *galaASTTransformer) lowerSimpleStatement(s simpleSrc, mutable bool) (ast.Stmt, error) {
	switch s.kind {
	case simpleIncDec:
		return t.lowerIncDec(s.incDec())
	case simpleAssign:
		return t.lowerAssignment(s.assign())
	case simpleShortVar:
		return t.lowerShortVarDecl(s.shortVar(), mutable)
	case simpleExpr:
		e := s.exprSrc()
		if bs, ok := t.lowerLoopControl(e); ok {
			return bs, nil
		}
		if err := t.checkForbiddenStatementKeywordSrc(e); err != nil {
			return nil, err
		}
		expr, err := t.lowerExpr(e)
		if err != nil {
			return nil, err
		}
		return &ast.ExprStmt{X: expr}, nil
	}
	return nil, nil
}

// forbiddenStatementKeywordSuggestions maps each Go-only statement keyword that
// GALA does NOT have in its grammar to an actionable replacement. None of these
// are GALA keywords, so the parser accepts them as a bare identifier
// expression-statement; they only ever produced working Go by accident of the
// final gofmt pass, which re-absorbs the following statement into a real Go
// DeferStmt/GoStmt/etc. (`defer` + `f.Close()` glue into one DeferStmt). That is
// undocumented, ungrammatical, and fragile, so a bare use is a hard error.
var forbiddenStatementKeywordSuggestions = map[string]string{
	"defer":       "GALA has no `defer`; use the `resource` combinators — `Using` / `Bracket` / `WithLock` from martianoff/gala/resource (or a `use x = ...` binding) — which guarantee cleanup on every exit path",
	"go":          "GALA has no bare `go` statement; use `go_interop.Spawn(() => ...)` to start a goroutine",
	"goto":        "GALA has no `goto`; use structured control flow — pattern matching, recursion, or a `for` loop",
	"fallthrough": "GALA has no `fallthrough`; `match` arms never fall through — combine patterns with `|` or restructure the match",
	"select":      "GALA has no `select` statement; use the go_interop channel helpers",
	"chan":        "GALA has no bare `chan` statement; use the go_interop channel helpers to build and operate on channels",
}

// ForbiddenStatementKeywords returns the set of Go-only statement keywords
// GALA rejects on its surface (GALA-E0036), keyed by name. It is the exported
// view of forbiddenStatementKeywordSuggestions so other passes — notably the
// analyzer's undefined-symbol check — can leave these names to the check that
// owns them instead of reporting the more generic "undefined", without
// re-declaring a list that could drift out of sync.
func ForbiddenStatementKeywords() map[string]bool {
	out := make(map[string]bool, len(forbiddenStatementKeywordSuggestions))
	for name := range forbiddenStatementKeywordSuggestions {
		out[name] = true
	}
	return out
}

// ForbiddenStatementKeywordSuggestion returns the GALA replacement GALA-E0036
// suggests for a Go-only statement keyword, so a check that meets the keyword
// in another shape (`go(f)`) can point at the same replacement.
func ForbiddenStatementKeywordSuggestion(name string) (string, bool) {
	s, ok := forbiddenStatementKeywordSuggestions[name]
	return s, ok
}

// checkForbiddenStatementKeywordSrc rejects e, a bare Go-only statement keyword
// (`defer`, `go`, `goto`, `fallthrough`, `select`, `chan`) that the parser
// accepted as a lone identifier expression-statement. Such statements only
// "work" as an accident of the final gofmt round-trip (see
// forbiddenStatementKeywordSuggestions); GALA has native replacements, so this
// is a hard error (GALA-E0036).
//
// Unlike checkForbiddenGoBuiltinCall it needs no resolver guard: these are Go
// keywords, and the analyzer rejects a declaration spelled like one
// (GALA-E0055), so the name never refers to anything the program declared.
func (t *galaASTTransformer) checkForbiddenStatementKeywordSrc(e exprSrc) error {
	// Only a bare identifier statement (`defer`) is the accident; anything with
	// a postfix (`x.defer()`), operator, or arguments is a normal expression.
	name := e.bareIdent()
	if name == "" {
		return nil
	}
	suggestion, isKeyword := forbiddenStatementKeywordSuggestions[name]
	if !isKeyword {
		return nil
	}
	line, col := e.at().start()
	return galaerr.NewCodedSemanticError(
		galaerr.CodeForbiddenStatementKeyword,
		line, col,
		fmt.Sprintf("bare Go statement keyword %q is not part of GALA's surface", name),
		suggestion,
	)
}

// isBlankTarget reports whether e, written as an assignment or inc/dec target,
// is `_`, also in grouping parentheses (`(_)`).
func (t *galaASTTransformer) isBlankTarget(e exprSrc) bool {
	for {
		if e.bareIdent() == "_" {
			return true
		}
		inner, n := t.parenthesized(e)
		if n != 1 {
			return false
		}
		e = inner
	}
}

// lowerIncDec lowers an increment or decrement.
func (t *galaASTTransformer) lowerIncDec(d incDecDecl) (ast.Stmt, error) {
	if t.isBlankTarget(d.expr) {
		op := "_++"
		if d.dec {
			op = "_--"
		}
		return nil, underscoreWriteRead(d.expr.at(), op)
	}
	if err := t.immutableWriteError(d.at, d.expr, "increment/decrement"); err != nil {
		return nil, err
	}
	expr, err := t.lowerExpr(d.expr)
	if err != nil {
		return nil, err
	}
	if err := t.immutableFieldWriteError(d.expr.at(), expr, "increment/decrement"); err != nil {
		return nil, err
	}
	expr = t.sealPlainValPath(expr)

	tok := token.INC
	if d.dec {
		tok = token.DEC
	}

	return &ast.IncDecStmt{
		X:   expr,
		Tok: tok,
	}, nil
}

// lowerStatement lowers a statement to stmt, preceded by pre: the statements
// a local declaration whose initializer is lowered as statements needs
// before it (see hoisted_value.go), or the binding of a `use`, emitted in the
// caller's own list so the name stays in its scope.
func (t *galaASTTransformer) lowerStatement(s stmtSrc) (stmt ast.Stmt, pre []ast.Stmt, err error) {
	switch s.kind {
	case stmtNone:
		return nil, nil, nil
	case stmtUse:
		// A `use x = acquire` scoped-resource binding lowers to `x := acquire`,
		// emitted before, plus `defer x.Close()`; the binding stays in scope for
		// the rest of the block and releases (LIFO) when the function returns.
		useStmts, err := t.lowerUseDecl(s.use())
		if err != nil {
			return nil, nil, err
		}
		return useStmts[1], useStmts[:1], nil
	case stmtReturn:
		line, col := s.kid.start()
		value := s.returnExpr()
		if !value.ok() {
			ret := &ast.ReturnStmt{}
			t.recordUserReturn(ret, line, col)
			return ret, nil, nil
		}
		// A lambda, if-expression or match takes its types from the result
		// type of the innermost enclosing function or lambda.
		stmt, err := t.lowerReturnValue(value)
		if isUninferredTypeArgError(err) && t.returnSlot.void {
			// No result type is what leaves the value (`return None()`)
			// untyped, and no value belongs there.
			return nil, nil, returnValueError(loopControlSite{line, col}, t.returnSlot.funcName == "")
		}
		if err != nil {
			return nil, nil, err
		}
		// `return Panic(...)` diverges: the call is the statement.
		if diverge, ok := t.divergingStmt(stmt.Results[0]); ok {
			return diverge, nil, nil
		}
		t.recordUserReturn(stmt, line, col)
		return stmt, nil, nil
	}
	prevLocal, prevPre := t.localDeclaration, t.hoistedPre
	t.localDeclaration, t.hoistedPre = s.hoistsInitializer(), nil
	decl, stmt, err := t.lowerDeclaration(s)
	pre = t.hoistedPre
	t.localDeclaration, t.hoistedPre = prevLocal, prevPre
	if err != nil {
		return nil, nil, err
	}
	if stmt == nil && decl != nil {
		stmt = &ast.DeclStmt{Decl: decl}
	}
	return stmt, pre, nil
}

// lowerAssignment lowers an assignment.
func (t *galaASTTransformer) lowerAssignment(d assignDecl) (ast.Stmt, error) {
	targets := d.lhs.exprs()
	// A compound assignment reads its target first, so `_ += x` is
	// GALA-E0139, whatever binds `_`.
	if d.op != "=" {
		for _, target := range targets {
			if t.isBlankTarget(target) {
				return nil, underscoreWriteRead(target.at(), "_ "+d.op+" ...")
			}
		}
	}
	for _, target := range targets {
		// `if (c) a() else x = v` parses as an assignment to the whole
		// if-expression: an if-expression's branch is an expression, and an
		// assignment is not one. Lowering it would assign to a function
		// call's result, which Go rejects; the intent is the braced
		// if-statement.
		if t.ifIn(target).ok() {
			return nil, t.semanticErrorAtNode(d.at, "cannot assign to an if-expression: its else branch is an "+
				"expression, so `if (c) a() else x = v` assigns to the whole if. "+
				"Use braces to make the assignment part of a branch: `if (c) { a() } else { x = v }`")
		}
		// Only direct reassignment of a val (`v = ...`, `pkg.V = ...`) is blocked
		// here; a field or index through a val binding is checked below
		// (immutableFieldWriteError) or by Go.
		if err := t.immutableWriteError(d.at, target, "assign to"); err != nil {
			return nil, err
		}
	}

	// A `_` target of `=` (`_ = expr`, `n, _ = f()`) is Go's blank
	// identifier, not a `_` binding: it is no read (GALA-E0139), and a value
	// it discards takes no type from one.
	discards := make([]bool, len(targets))
	lhsExprs := make([]ast.Expr, len(targets))
	for i, target := range targets {
		if t.isBlankTarget(target) {
			discards[i], lhsExprs[i] = true, ast.NewIdent("_")
			continue
		}
		e, err := t.lowerExpr(target)
		if err != nil {
			return nil, err
		}
		lhsExprs[i] = e
	}
	discard := len(targets) == 1 && discards[0]
	for i, target := range lhsExprs {
		if discards[i] {
			continue
		}
		if err := t.immutableFieldWriteError(targets[i].at(), target, "assign to"); err != nil {
			return nil, err
		}
		lhsExprs[i] = t.sealPlainValPath(target)
	}

	// A single target's type is the RHS's expected type, so
	// `failure = Some(...)` emits `Some[string]{}.Apply(...)`, and so does a
	// field or element target: `s.cur = None()` for `cur Option[int]`.
	var lhsType transpiler.Type
	if lhsName, lhsOk := singleAssignmentLHSName(targets); lhsOk && !discard && !t.isInoutName(lhsName) {
		lhsType = t.getValType(lhsName)
	} else if len(lhsExprs) == 1 && !discard {
		lhsType = t.getExprTypeName(lhsExprs[0])
	}
	target := typedSlot(lhsType)
	target.written = d.op == "=" && len(lhsExprs) == 1 && !discard && t.certainExpr(lhsExprs[0])
	rhsExprs, err := t.lowerDeclarationInitializers(t.exprsOf(d.rhs), len(lhsExprs), target)
	if err != nil {
		return nil, err
	}
	// `a, b = x, y` lowers its values with no slot; a nil, or a pointer that
	// may be nil, still never fills a Ptr target, nor a pointer a target of
	// the type it points to.
	if len(lhsExprs) > 1 && len(rhsExprs) == len(lhsExprs) {
		values := d.rhs.exprs()
		for i, rhs := range rhsExprs {
			if discards[i] {
				continue
			}
			if err := t.checkAssignFill(rhs, t.getExprTypeName(lhsExprs[i]), values[i].at()); err != nil {
				return nil, err
			}
		}
	}

	// A field that can be written and holds an Immutable[T] (`h.Item` of a
	// `var Item T` with T an Immutable[int], or a Go struct's field of that
	// type) takes the box as it is, in a tuple assignment too.
	unwrappedRhs := make([]ast.Expr, len(rhsExprs))
	for i, r := range rhsExprs {
		if d.op == "=" && len(rhsExprs) == len(lhsExprs) && !discards[i] && t.assignsBoxField(lhsExprs[i]) {
			unwrappedRhs[i] = r
			continue
		}
		unwrappedRhs[i] = t.unwrapImmutable(r)
	}
	// `a, err = goCall()` takes the call's results one by one, each filling
	// its target as a value of its own would.
	if len(unwrappedRhs) == 1 && len(lhsExprs) > 1 {
		unwrappedRhs[0] = t.rawBoundCall(unwrappedRhs[0])
		if results := t.multiValueTypes(unwrappedRhs[0]); len(results) == len(lhsExprs) {
			at := d.rhs.exprs()[0].at()
			for i, result := range results {
				if discards[i] {
					continue
				}
				if err := t.checkResultFill(result, t.getExprTypeName(lhsExprs[i]), at); err != nil {
					return nil, err
				}
			}
		}
	}

	op := d.op
	var tok token.Token
	switch op {
	case "=":
		tok = token.ASSIGN
		if len(rhsExprs) == len(targets) {
			// Every value is read before any target is written (`g, h = h, g`).
			captured := make([]string, len(targets))
			for i, value := range d.rhs.exprs() {
				if name := targets[i].bareIdent(); name != "" {
					captured[i] = t.closureVarIn(t.getValType(name), value)
				}
				if field, ok := ast.Unparen(lhsExprs[i]).(*ast.SelectorExpr); ok {
					if _, slot, found := t.declaredFieldType(t.getExprTypeName(field.X), field.Sel.Name); found {
						if err := t.enforceFieldCaptures(slot, argValue{expr: value, lambda: t.lambdaIn(value)}); err != nil {
							return nil, err
						}
					}
				}
			}
			for i, target := range targets {
				if name := target.bareIdent(); name != "" {
					t.recordClosureVar(name, captured[i])
				}
			}
		}
	case "+=":
		tok = token.ADD_ASSIGN
	case "-=":
		tok = token.SUB_ASSIGN
	case "*=":
		tok = token.MUL_ASSIGN
	case "/=":
		tok = token.QUO_ASSIGN
		if len(lhsExprs) == 1 && len(unwrappedRhs) == 1 {
			if err := t.checkConstDivisor(token.QUO, lhsExprs[0], unwrappedRhs[0], d.rhs.at()); err != nil {
				return nil, err
			}
		}
	default:
		return nil, semanticErrorAtStart(d.at, fmt.Sprintf("unknown assignment operator: %s", op))
	}

	return &ast.AssignStmt{
		Lhs: lhsExprs,
		Tok: tok,
		Rhs: unwrappedRhs,
	}, nil
}

// assignsBoxField reports whether lowered, an assignment target, is a field
// that can be written and whose type is Immutable[T]: the target takes the
// box itself, not the value in it.
func (t *galaASTTransformer) assignsBoxField(lowered ast.Expr) bool {
	sel, ok := lowered.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	return t.isImmutableType(t.getExprTypeName(sel)) && !t.isImmutableField(t.getExprTypeName(sel.X), sel, sel.Sel.Name)
}

// lowerShortVarDecl lowers `names := exprs`; mutable as for
// lowerSimpleStatement.
func (t *galaASTTransformer) lowerShortVarDecl(d shortVarDecl, mutable bool) (ast.Stmt, error) {
	idsCtx := d.names
	if err := loneBlankError(d.at, d.names, "_ := ...", d.blankHint); err != nil {
		return nil, err
	}
	rhsExprs, err := t.lowerExprList(d.exprs)
	if err != nil {
		return nil, err
	}
	if err := t.checkConstInits(rhsExprs, d.exprs, nil); err != nil {
		return nil, err
	}

	// `a, b := f()` — several names from one multi-value expression. Lowered
	// like the `val a, b = f()` form; the per-name walk below handles only the
	// one-expression-per-name case.
	if len(rhsExprs) == 1 && len(idsCtx) > 1 {
		return t.shortVarDeclFromMultiValue(d, rhsExprs[0], mutable)
	}
	if len(rhsExprs) != len(idsCtx) {
		return nil, t.semanticErrorAtNode(d.at, "assignment mismatch")
	}

	inits := d.exprs.exprs()
	lhs := make([]ast.Expr, 0)
	rhs := make([]ast.Expr, 0)
	// Go reads every value before it binds a name, which may hide what a
	// later value names.
	types := make([]transpiler.Type, len(rhsExprs))
	for i, e := range rhsExprs {
		types[i] = t.getExprTypeName(e)
	}
	for i, idCtx := range idsCtx {
		name := idCtx.text
		typeName := types[i]
		if qName := t.lookupTypeName(typeName.String()); !qName.IsNil() {
			typeName = qName
		}
		captured := t.closureVarIn(typeName, inits[i])
		if mutable {
			t.addVar(name, typeName)
			t.markMutable(name)
		} else {
			t.addVal(name, typeName)
		}
		t.recordClosureVar(name, captured)
		lhs = append(lhs, ast.NewIdent(name))

		val := t.unwrapImmutable(rhsExprs[i])
		t.bindGoResult(name, val)

		if t.isNoneCall(val) {
			return nil, semanticErrorAtStart(d.at, "variable assigned to None() must have an explicit type")
		}

		// A local val is a plain Go variable, as a var is (see valsAreBoxed).
		rhs = append(rhs, val)
	}

	return &ast.AssignStmt{
		Lhs: lhs,
		Tok: token.DEFINE,
		Rhs: rhs,
	}, nil
}

// shortVarDeclFromMultiValue lowers `a, b := f()`, binding several names from
// one multi-value expression. The call is evaluated once into temporaries and
// each name takes its own, mirroring the `val a, b = f()` lowering in
// lowerVarDecl.
func (t *galaASTTransformer) shortVarDeclFromMultiValue(
	d shortVarDecl,
	rhs ast.Expr,
	mutable bool,
) (ast.Stmt, error) {
	idsCtx := d.names
	callValue := t.rawBoundCall(t.unwrapImmutable(rhs))
	// Only a call, or a comma-ok form with two names (`v, ok := m[k]`,
	// `v, ok := <-ch`), yields several values. Anything else — a literal, a
	// name, an arithmetic expression — is one value, and binding it to
	// several names is a mismatch Go would otherwise report against the
	// generated temporaries. Each name takes its type from the callee's
	// corresponding declared return, so `n, err := strconv.Atoi(s)` types `n`
	// as int.
	callReturns := t.multiValueTypes(callValue)
	if _, isCall := callValue.(*ast.CallExpr); !isCall {
		if callReturns == nil {
			return nil, t.semanticErrorAtNode(d.at, fmt.Sprintf(
				"assignment mismatch: %d names but the right-hand side is a single value", len(idsCtx)))
		}
		if len(idsCtx) != len(callReturns) {
			return nil, t.semanticErrorAtNode(d.at, fmt.Sprintf(
				"assignment mismatch: %d names but a map index or channel receive gives at most %d values", len(idsCtx), len(callReturns)))
		}
	}
	// The callee's return count is known only for a resolved Go signature; a
	// GALA callee reports none, and the mismatch surfaces later.
	if len(callReturns) > 0 && len(callReturns) != len(idsCtx) {
		return nil, t.semanticErrorAtNode(d.at, fmt.Sprintf(
			"assignment mismatch: %d names but the call returns %d values", len(idsCtx), len(callReturns)))
	}
	typeOf := func(i int) transpiler.Type {
		var typeName transpiler.Type = transpiler.NilType{}
		if i < len(callReturns) && callReturns[i] != nil {
			typeName = callReturns[i]
		}
		if typeName.IsNil() {
			return typeName
		}
		if qName := t.lookupTypeName(typeName.String()); !qName.IsNil() {
			typeName = qName
		}
		return typeName
	}

	// A mutable binding (the `for` init position) takes the results directly.
	// With no Immutable wrapper the statement stays a SimpleStmt, which is what
	// Go's for-clause accepts.
	if mutable {
		lhs := make([]ast.Expr, 0, len(idsCtx))
		for i, idCtx := range idsCtx {
			name := idCtx.text
			t.addVar(name, typeOf(i))
			t.markMutable(name)
			lhs = append(lhs, ast.NewIdent(name))
		}
		return &ast.AssignStmt{Lhs: lhs, Tok: token.DEFINE, Rhs: []ast.Expr{callValue}}, nil
	}

	// A val binding is a `var` declaration, which, unlike `:=`, needs no new
	// name on its left: `_, _ := f()` is not Go.
	names := make([]*ast.Ident, len(idsCtx))
	for i, idCtx := range idsCtx {
		name := idCtx.text
		t.addVal(name, typeOf(i))
		names[i] = ast.NewIdent(name)
	}
	spec := &ast.ValueSpec{Names: names, Values: []ast.Expr{callValue}}
	return &ast.DeclStmt{Decl: &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{spec}}}, nil
}

// multiValueTypes returns the types of the values expr yields when several
// names bind it: a comma-ok form's value and flag, or a Go call's results.
// It is nil when they are not known.
func (t *galaASTTransformer) multiValueTypes(expr ast.Expr) []transpiler.Type {
	if types := t.commaOkTypes(expr); types != nil {
		return types
	}
	return t.resolveGoCallReturnTypes(expr)
}

// commaOkTypes returns the two results of a comma-ok expression — a Go map
// index `m[k]` (the value, and whether k is present) or a channel receive
// `<-ch` (the value, and whether it was sent rather than the zero value of a
// closed channel) — or nil when expr is not one. The forms read through a GALA
// alias or a Go type defined over a map or a channel.
func (t *galaASTTransformer) commaOkTypes(expr ast.Expr) []transpiler.Type {
	var elem transpiler.Type
	switch e := expr.(type) {
	case *ast.IndexExpr:
		if m, ok := t.underlyingTypeOf(e.X).(transpiler.MapType); ok {
			elem = m.Elem
		}
	case *ast.UnaryExpr:
		if e.Op != token.ARROW {
			return nil
		}
		if c, ok := t.underlyingTypeOf(e.X).(transpiler.ChanType); ok {
			elem = c.Elem
		}
	}
	if elem == nil {
		return nil
	}
	return []transpiler.Type{elem, transpiler.BasicType{Name: "bool"}}
}

// underlyingTypeOf is the type of expr through GALA aliases and a Go named
// type's definition: a map or a channel, however it is named.
func (t *galaASTTransformer) underlyingTypeOf(expr ast.Expr) transpiler.Type {
	typ := t.followAliasChain(t.getExprTypeName(expr))
	if u, ok := t.goNamedUnderlying(typ); ok {
		return u
	}
	return typ
}

// blockTail says what a block's trailing statement is for.
type blockTail int

const (
	// tailDiscarded: the trailing statement runs for its effect only, like
	// every other statement of the block — an if or for body, a void
	// function or lambda body. A bare value there is unused.
	tailDiscarded blockTail = iota
	// tailBranch: a branch of the trailing if-statement of a tailValue block.
	// Its trailing expression is lowered as a statement; the tailValue block
	// checks it once it knows whether the chain will be promoted (see
	// checkUnpromotedBranchTails).
	tailBranch
	// tailValue: the trailing expression is the block's value, and so is a
	// trailing if/else chain, whose branches the consumer promotes with
	// promoteIfBranchValues — a value-returning lambda body or a match arm.
	tailValue
	// tailExpr: the trailing expression is the block's value, but a trailing
	// if-statement is not promoted — a partial-function arm body.
	tailExpr
	// tailIIFE: only a trailing match or if-expression (lowered to an IIFE)
	// is known to produce the value; any other trailing statement is
	// discarded — a block lambda with no value expected of it.
	tailIIFE
	// tailReturn: the block is the body of a function declared with a result
	// type, or a branch of such a body's trailing if-statement. Its trailing
	// expression is the function's implicit return value, lowered exactly
	// like `return expr`.
	tailReturn
)

// lowerValueBlock lowers b, a block whose trailing expression, or trailing
// if/else chain, is its value (a value-returning lambda body or a match arm). s is
// the slot that value fills, zero when unknown: a lambda, if or match tail is
// lowered against it (see lowerAgainst).
//
// A block whose value is discarded (s.discarded: an arm of a statement-position
// match) lowers its tail as a statement, so a trailing match there is a
// statement-position match too rather than a value mixing value and void arms,
// and a trailing plain value is evaluated but not used, as in any statement.
func (t *galaASTTransformer) lowerValueBlock(b blockSrc, s slot) (*ast.BlockStmt, error) {
	if s.discarded {
		return t.lowerBlock(b, tailDiscarded, slot{})
	}
	return t.lowerBlock(b, tailValue, s)
}

// blockEnd is where a block walk (walkBlock) hands the block over to its
// caller's strategy for the block's end.
type blockEnd struct {
	// lowered is the lowering of the statements before rest, each discarding
	// its value (appendDiscardedStatement).
	lowered []ast.Stmt
	// mark is the line marker of rest's first statement, nil when markers
	// are off (see line_directives.go). The strategy places it before the
	// code that statement lowers to, so a block never ends in a marker.
	mark ast.Stmt
	// rest is the block's first `bind` and every statement after it, which
	// the `bind` collapses into a FlatMap chain (see bind.go); with no
	// `bind`, the block's trailing statement alone; none for an empty block.
	rest []stmtSrc
}

// bind reports whether the block ends in a `bind` chain.
func (e blockEnd) bind() bool { return len(e.rest) > 0 && e.rest[0].kind == stmtBind }

// marked is lowered, then mark: the statements the code of rest's first
// statement follows.
func (e blockEnd) marked() []ast.Stmt { return appendMark(e.lowered, e.mark) }

// walkBlock lowers stmts, the statements of a block, up to the block's end,
// which end, the caller's strategy, lowers: a block's (lowerBlock), an
// if-expression branch's (lowerIfExprBranchBlock) or a `bind`
// continuation's (buildBindBody). Every statement, the end's first included,
// is noted for the native walk and gets its line marker. An `also` reached
// here follows no `bind`: a `bind` takes the `also`s right after it into its
// group (collectBindGroup).
func walkBlock[R any](t *galaASTTransformer, stmts []stmtSrc, end func(blockEnd) (R, error)) (R, error) {
	var lowered []ast.Stmt
	var zero R
	for i, st := range stmts {
		t.noteNativeStmt(st)
		// Source-mapped `//line` directive: mark each statement with its
		// originating GALA line so a panic reports the GALA position. The marker
		// is prepended before the statement's generated code — never appended —
		// so the block's trailing statement stays real and downstream
		// trailing-expression handling is unaffected (see line_directives.go).
		var mark ast.Stmt
		if t.emitLineMarkers() {
			if line, ok := st.line(); ok {
				mark = lineMarkerStmt(line)
			}
		}
		if st.kind == stmtAlso {
			return zero, t.semanticErrorAtNode(st.at, "`also` must directly follow a `bind` or `also`")
		}
		e := blockEnd{lowered: lowered, mark: mark, rest: stmts[i:]}
		if st.kind == stmtBind || i == len(stmts)-1 {
			return end(e)
		}
		var err error
		if lowered, err = t.appendDiscardedStatement(e.marked(), st); err != nil {
			return zero, err
		}
	}
	return end(blockEnd{})
}

// appendMark appends to dst the line marker mark, when there is one.
func appendMark(dst []ast.Stmt, mark ast.Stmt) []ast.Stmt {
	if mark == nil {
		return dst
	}
	return append(dst, mark)
}

// lowerBlock lowers a block. tail and lastValueExpected describe this block's
// trailing statement only; they are parameters, not transformer state, so
// nested and sibling blocks cannot inherit them.
func (t *galaASTTransformer) lowerBlock(b blockSrc, tail blockTail, lastValueExpected slot) (*ast.BlockStmt, error) {
	t.pushScope()
	defer t.popScope()

	stmts, err := walkBlock(t, b.statements(), func(e blockEnd) ([]ast.Stmt, error) {
		switch {
		case e.bind():
			return t.lowerBlockBind(e, tail, lastValueExpected)
		case len(e.rest) == 0:
			return nil, nil
		case tail == tailDiscarded:
			// The trailing statement discards its value like the others: the
			// caller did not signal that the block's last expression is
			// consumed (lowerValueBlock), as function bodies with a return
			// type, lambda bodies and match arm bodies do.
			return t.appendDiscardedStatement(e.marked(), e.rest[0])
		}
		stmts, err := t.lowerBlockTail(b, e.marked(), e.rest[0], tail, lastValueExpected)
		if err == nil && (tail == tailValue || tail == tailBranch || tail == tailExpr) {
			t.typeBlockValue(stmts)
		}
		return stmts, err
	})
	if err != nil {
		return nil, err
	}
	return &ast.BlockStmt{List: stmts}, nil
}

// lowerBlockBind lowers the `bind` chain e ends a block in (see lowerBlock).
func (t *galaASTTransformer) lowerBlockBind(e blockEnd, tail blockTail, lastValueExpected slot) ([]ast.Stmt, error) {
	st := e.rest[0]
	if tail == tailDiscarded {
		// The chain is the block's value, and nothing reads the value of this
		// block.
		if transpiler.IsUnusable(t.returnSlot.typ) {
			return nil, t.semanticErrorAtNode(st.at, "`bind` requires the enclosing function to declare a monad return type")
		}
		return nil, t.semanticErrorAtNode(st.at,
			"`bind` is not allowed in a block whose value is not used, such as the body of an `if` statement or a loop: "+
				"its chain would be computed and thrown away. Use it in a function or lambda body, an if-expression branch or a match arm")
	}
	// The block's monad is the type of the value the block fills: the result
	// type of the enclosing function or lambda, or of the match or
	// if-expression whose arm it is. When that is not known, a block whose
	// value is consumed takes it from its own trailing value, and fills the
	// enclosing lambda's slot with it.
	hoisted := lastValueExpected.hoist != ""
	typ := t.returnSlot.typ
	if tail != tailReturn {
		if closed := lastValueExpected.closedType(); !transpiler.IsUnusable(closed) {
			typ = closed
		} else if hoisted {
			// An arm lowered as statements has no slot of its own: the
			// function's result type is not the arm's.
			typ = nil
		}
	}
	if hoisted {
		if err := t.checkNoEscapeAfterBind(e.rest, "a match arm"); err != nil {
			return nil, err
		}
		// The chain's continuations are functions of their own.
		defer t.enterIIFEReturnSlot(typ)()
	}
	res := t.newBindResult(typ)
	expr, err := t.desugarBindChain(e.rest, res)
	if err != nil {
		return nil, err
	}
	if hoisted {
		// The chain is the arm's value, which the arm stores: a `return`
		// there would leave the function.
		return append(e.marked(), &ast.ExprStmt{X: expr}), nil
	}
	t.tryFillReturnSlot(res.typ)
	return append(e.marked(), &ast.ReturnStmt{Results: []ast.Expr{expr}}), nil
}

// lowerBlockTail appends to dst the lowering of st, the trailing statement of
// b, a value-carrying block (see lowerBlock).
func (t *galaASTTransformer) lowerBlockTail(b blockSrc, dst []ast.Stmt, st stmtSrc, tail blockTail, lastValueExpected slot) ([]ast.Stmt, error) {
	value := st.valueExpr()
	var stmt ast.Stmt
	// pre: statements a local declaration needs before it (see
	// lowerStatement).
	var pre []ast.Stmt
	var err error
	// The trailing value of a lambda's block body is a result value.
	slotBody := b.is(t.returnSlot.body)
	// The trailing value of a lambda whose result type is not known yet is
	// one of its result values, like a `return` value.
	fillsPendingSlot := slotBody && value.ok() && t.returnSlotPending()
	// Once an earlier `return` has filled that slot, the trailing value fills
	// a slot of that type like any other result value.
	if slotBody && t.returnSlot.fillable &&
		transpiler.IsUnusable(lastValueExpected.typ) && !transpiler.IsUnusable(t.returnSlot.typ) {
		lastValueExpected = t.resultSlot(t.returnSlot.typ)
	}
	ifS := st.ifStmt()
	if bs, ok := t.lowerLoopControl(value); ok {
		// Loop control is a statement wherever it sits, the tail of a
		// value-carrying block included: it is never the block's value.
		stmt = bs
	} else if tail == tailReturn && value.ok() {
		// The function's implicit return value.
		stmt, err = t.lowerFunctionTail(value)
	} else if ifS.ok() && (tail == tailReturn || tail == tailValue || tail == tailBranch) {
		// A trailing if/else carries the block's value in its branches, and
		// so does an if/else nested at the tail of such a branch.
		branchTail := tailBranch
		if tail == tailReturn {
			branchTail = tailReturn
		}
		stmt, err = t.lowerIfStatement(ifS, branchTail, lastValueExpected)
		if ifStmt, ok := stmt.(*ast.IfStmt); ok && err == nil && tail == tailValue {
			// The consumer promotes the chain only when every branch ends in
			// a value; otherwise its branch tails are discarded.
			if _, promotes := t.promoteIfBranchValues(ifStmt, plainReturn); !promotes {
				inFunction := t.returnSlot.funcName != "" && !transpiler.IsUnusable(t.returnSlot.typ)
				if pos, ok := t.bareSourceReturn(ifStmt); ok && (slotBody || inFunction) {
					// The function or lambda has a result, so the branch that
					// leaves it with none is at fault, not the one with a value.
					return nil, bareReturnError(pos, t.returnSlot.typ)
				}
				if err = t.checkMixedBranchValues(ifS, ifStmt); err == nil {
					err = t.checkUnpromotedBranchTails(ifS, ifStmt)
				}
			}
		}
	} else if lastValueExpected.hoist != "" && (t.hoistable(value) || t.tailLoopForm(value, lastValueExpected)) {
		// The value of an arm lowered as statements is stored, and so is that
		// of a match or if-expression at its tail (see hoisted_value.go). In
		// a self-tail-call loop, so is any such value, and a tail self call
		// is a loop step (see tco_match.go).
		var expr ast.Expr
		if expr, err = t.lowerAgainst(value, lastValueExpected, true); err == nil {
			stmt = &ast.ExprStmt{X: expr}
		}
	} else if !transpiler.IsUnusable(lastValueExpected.typ) &&
		(t.needsExpectedType(value) || t.consumesSlotType(value, t.followAliasChain(lastValueExpected.typ)) ||
			value.isNil() || value.ok() && lastValueExpected.goResults != nil) ||
		(lastValueExpected.funcResult != nil && t.carriesLambda(t.classifyExpr(value))) {
		// The block's value fills a typed slot: a lambda, if or match tail is
		// lowered against it, and so is a tuple literal, construction or call
		// that takes the slot's type (consumesSlotType), and a `nil`, which
		// takes the slot's type as its own (lowerResultAgainst), and any value
		// of a Go-results body, which is checked (lowerGoResultsValue). So is
		// a value carrying a lambda (carriesLambda) where the slot has no type
		// but a function result (slot.funcResult): its lambdas return a value.
		// Any other plain tail stays an ordinary statement.
		var expr ast.Expr
		if expr, err = t.lowerResultAgainst(value, lastValueExpected, true); err == nil {
			stmt = &ast.ExprStmt{X: expr}
		}
	} else if fillsPendingSlot {
		if err = t.checkForbiddenStatementKeywordSrc(value); err == nil {
			var expr ast.Expr
			if expr, err = t.lowerFillingValue(value, false); err == nil {
				stmt = &ast.ExprStmt{X: expr}
			}
		}
	} else if lastValueExpected.goResults != nil && value.ok() {
		// A value of a Go-results body whose slot has no type yet (a branch
		// in a generic Go callee's slot) is checked all the same.
		var expr ast.Expr
		if expr, err = t.lowerResultAgainst(value, lastValueExpected, true); err == nil {
			stmt = &ast.ExprStmt{X: expr}
		}
	} else {
		stmt, pre, err = t.lowerStatement(st)
		// A trailing untyped constant is the block's value: it takes the
		// slot's type, as a branch's value does (typeConstAs).
		if es, ok := stmt.(*ast.ExprStmt); ok && err == nil && value.ok() && !lastValueExpected.open {
			t.typeConstAs(es.X, lastValueExpected.typ)
			if lastValueExpected.written && !lastValueExpected.tryThunk {
				err = t.checkWrittenType(es.X, lastValueExpected.typ, value.at())
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if inlined := t.takePendingMatchBlock(); inlined != nil {
		return append(dst, inlined), nil
	}
	// At the tail of a tailIIFE block only a match or if-expression carries
	// the value — even when it fills a pending slot, any other value is never
	// promoted to the lambda's return.
	if tail == tailIIFE && !t.needsExpectedType(value) && value.ok() {
		if err := t.checkValueUsedHint(value, stmt, lambdaDiscardHint); err != nil {
			return nil, err
		}
	}
	return append(append(dst, pre...), stmt), nil
}

// appendDiscardedStatement appends to dst the lowering of st, a block
// statement whose value nothing reads — every statement of a block but the
// trailing one of a value-carrying block. An expression there is lowered as
// lowerExprStatement lowers it: a bare match is a statement-position match,
// an if-expression an if statement, and a plain value is evaluated but not
// used. Any other statement is lowered by lowerStatement, after the
// statements a local declaration needs before it. st's own statement is
// always the last one appended.
func (t *galaASTTransformer) appendDiscardedStatement(dst []ast.Stmt, st stmtSrc) ([]ast.Stmt, error) {
	if value := st.valueExpr(); value.ok() {
		stmt, err := t.lowerExprStatement(value, functionDiscardHint)
		if err != nil {
			return nil, err
		}
		return append(dst, stmt), nil
	}
	stmt, pre, err := t.lowerStatement(st)
	if err != nil {
		return nil, err
	}
	if inlined := t.takePendingMatchBlock(); inlined != nil {
		stmt = inlined
	}
	return append(append(dst, pre...), stmt), nil
}

// takePendingMatchBlock takes the inlined block a statement-position match
// left in pendingMatchStmtBlock, and nil when there is none. A match with a
// user-written `return X` in an arm cannot be lowered as an IIFE (the bare
// return stripReturnStatements emits only exits the synthetic lambda, leaving
// any enclosing for-loop spinning forever), so buildMatchExpressionFromClauses
// builds it as an inlined block and lowers to a placeholder; the block stands
// in for the placeholder's statement, so `return X` returns from the
// enclosing function.
func (t *galaASTTransformer) takePendingMatchBlock() *ast.BlockStmt {
	block := t.pendingMatchStmtBlock
	t.pendingMatchStmtBlock = nil
	return block
}

// typeBlockValue types the trailing value of a value-carrying block, whose
// lowered statements are stmts, while the block's scope is still open (see
// typeValue).
func (t *galaASTTransformer) typeBlockValue(stmts []ast.Stmt) {
	if len(stmts) == 0 {
		return
	}
	switch last := stmts[len(stmts)-1].(type) {
	case *ast.ExprStmt:
		t.typeValue(last.X)
	case *ast.ReturnStmt:
		if len(last.Results) == 1 {
			t.typeValue(last.Results[0])
		}
	}
}

// typeValue types value, the value of a block — a value-carrying block's
// trailing value or an if-expression branch's — while the block's scope is
// still open.
//
// The block's consumer — a match arm, a partial-function arm, a branch of a
// trailing if/else, an if-expression — types the value only after the scope
// closes. A value that reads a local the block declares
// (`{ val tag = s"item-$x"; tag }`) no longer resolves by then, or resolves to
// an outer name it shadows: a match whose arms were all like it was lowered
// as void and its value used. A successful lookup is cached on the expression
// node, so typing it here is what the consumer's later query finds.
func (t *galaASTTransformer) typeValue(value ast.Expr) {
	if value != nil && !t.isNoReturnCallExpr(value) {
		t.inferResultType(value)
	}
}

// lowerUseDecl lowers a `use x = acquire` scoped-resource binding to
// the two Go statements that implement it: `x := acquire` and `defer x.Close()`.
// The resource is bound for the rest of the enclosing block and released — via
// its Close() method — when the function returns, on every path (normal or
// panic), LIFO with any other `use`/defer. This is the GALA-native, non-
// forgettable replacement for the (now-forbidden) bare Go `defer x.Close()`;
// emitting Go `defer` here is the sanctioned internal lowering — it lives in the
// generated Go, never on the GALA surface.
//
// The binding is registered with its concrete resource type (not wrapped in
// Immutable), so `x` and `x.Close()` read as plain Go and no `.Get()` unwrap is
// injected. Acquisition is a single-value expression; a fallible Go acquire that
// returns `(resource, error)` should be error-checked first (or use the
// resource combinators directly).
func (t *galaASTTransformer) lowerUseDecl(d useDecl) ([]ast.Stmt, error) {
	name := d.name
	acquire, err := t.lowerExpr(d.expr)
	if err != nil {
		return nil, err
	}
	acquire = t.unwrapImmutable(acquire)

	// Register the binding with its concrete type so downstream references and
	// the Close() call resolve directly (no Immutable unwrapping). Prefer an
	// explicit annotation when present; otherwise infer from the acquire expr.
	resType := t.getExprTypeName(acquire)
	if d.typ.ok() {
		if typeExpr, terr := t.lowerType(d.typ); terr == nil {
			if annotated := t.astTypeToTranspilerType(typeExpr); annotated != nil && !annotated.IsNil() {
				resType = annotated
			}
		}
	}
	// The binding holds the plain resource (`x := acquire`), not an Immutable
	// wrapper, so strip any inferred Immutable[T] to T and register it with
	// mutable-storage (addVar) semantics. A `val` binding is always
	// Immutable-wrapped, so every read of it is rewritten to `x.Get()`
	// (lowerPrimaryNative); `use` stores the resource directly, so its reads and
	// `x.Close()` must stay plain — addVar gives exactly that.
	if t.isImmutableType(resType) {
		if gen, ok := resType.(transpiler.GenericType); ok && len(gen.Params) > 0 {
			resType = gen.Params[0]
		}
	}
	if err := t.useWithoutCloseError(d, resType); err != nil {
		return nil, err
	}
	t.addVar(name, resType)

	assign := &ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent(name)},
		Tok: token.DEFINE,
		Rhs: []ast.Expr{acquire},
	}
	deferStmt := &ast.DeferStmt{
		Call: &ast.CallExpr{
			Fun: &ast.SelectorExpr{X: ast.NewIdent(name), Sel: ast.NewIdent("Close")},
		},
	}
	return []ast.Stmt{assign, deferStmt}, nil
}

// useWithoutCloseError is GALA-E0118 for `use x = acquire` whose resource,
// of type resType, has no Close method that can be called with no arguments:
// the binding's `defer x.Close()` would otherwise fail `go build` against the
// generated Go. The commonest case is a fallible Go acquire,
// `use f = os.Open(p)`, whose value is a Try[*os.File]; another is
// *http.Response, whose Close is a bool field (see closeProblem).
func (t *galaASTTransformer) useWithoutCloseError(d useDecl, resType transpiler.Type) error {
	why := t.closeProblem(resType)
	if why == "" {
		return nil
	}
	acquire := d.expr.text()
	hint := "bind the value with `val` if it holds nothing to release"
	impl, isGala := t.implTypeOf(resType)
	field := t.closableField(resType)
	switch {
	case why == closeTakesArguments:
		hint = "`use` calls Close() with no arguments: bind the value with `val`, and call its Close with the arguments it takes"
	case isGala && impl.meta.Package == registry.StdPackageName && (impl.meta.Name == "Try" || impl.meta.Name == "Option"):
		hint = fmt.Sprintf("take the resource out of the %s; here, `use %s = %s.Get()` inside a `Try(() => { ... })`, which turns a failed acquire into a Failure, or `match` it and `use` the value in its success arm", impl.meta.Name, d.name, acquire)
	case why == closeIsGeneric:
		hint = "declare Close without type parameters and with no result but an `error`: this one is lowered to a Go function, which `use` cannot call"
	default:
		if field != "" {
			hint = fmt.Sprintf("bind the value with `val` and `use` its field %s, which has a Close method", field)
			if name := strings.ToLower(field); name != d.name && !token.IsKeyword(name) && !isGalaOnlyKeyword(name) {
				hint += fmt.Sprintf(", as in `use %s = %s.%s`", name, d.name, field)
			}
		}
		if isGala && why == closeMissing {
			hint = fmt.Sprintf("give %s a `Close() error` method, or %s", displayType(resType), hint)
		}
	}
	line, col := d.expr.at().start()
	err := galaerr.NewCodedSemanticError(
		galaerr.CodeUseWithoutClose, line, col,
		fmt.Sprintf("`use %s` releases its value with Close(), but `%s` is a %s, %s", d.name, acquire, displayType(resType), why),
		hint,
	)
	if !strings.Contains(acquire, "\n") {
		err = err.WithSpan(col + len([]rune(acquire)))
	}
	return err
}

// The reasons closeProblem gives.
const (
	closeMissing        = "which has no Close method"
	closeIsField        = "whose Close is a field, not a method"
	closeTakesArguments = "whose Close method takes parameters"
	closeIsGeneric      = "whose Close method is generic"
)

// closeProblem says why `defer x.Close()` does not compile for an x of type
// typ, or returns "" when it does or that is not known. A type with no member
// Close at all is judged only when it is a GALA type whose method set is known,
// as the unknown-method check does (unknownMethodError); a Close that is there
// is judged by what it is, in Go types and interfaces too. Its result is left
// to Go, which discards it.
func (t *galaASTTransformer) closeProblem(typ transpiler.Type) string {
	if found, why := t.closeMethod(typ); found {
		return why
	}
	if impl, ok := t.implTypeOf(typ); ok {
		field, isField := impl.meta.Fields["Close"]
		if !isField {
			// A struct declared in Go that has GALA methods too may have a
			// Close its metadata does not record.
			inGo := !declaredInGala(impl.meta) && t.goStructData(typ) != nil
			if !inGo && t.canJudgeMembers(impl.meta, typ) && !t.hasMemberOrGoMethod(impl.meta, "Close") && !t.declaredOnAlias(impl.meta, "Close") {
				return closeMissing
			}
			return ""
		}
		// A `val` field is stored as an Immutable, which is not callable.
		i := slices.Index(impl.meta.FieldNames, "Close")
		immutable := i >= 0 && i < len(impl.meta.ImmutFlags) && impl.meta.ImmutFlags[i]
		if immutable {
			return closeIsField
		}
		return t.closeFieldProblem(field, impl.meta.TypeParams)
	}
	if data := t.goStructData(typ); data != nil && data.Methods["Close"] == nil {
		field := data.Fields["Close"]
		if field == nil {
			field = data.PromotedFields["Close"]
		}
		return t.closeFieldProblem(field, data.TypeParams)
	}
	return ""
}

// closeFieldProblem is closeProblem for a field Close stored as its type typ:
// one holding a function is called as a method is. typeParams are those of the
// type declaring the field.
func (t *galaASTTransformer) closeFieldProblem(typ transpiler.Type, typeParams []string) string {
	// A type parameter is whatever its instance makes it, even when an alias
	// has its name.
	if transpiler.IsUnusable(typ) || slices.Contains(typeParams, typ.BaseName()) {
		return ""
	}
	if fn := t.resolveTranspilerTypeAsFuncType(typ); fn != nil {
		return closeArity(len(fn.Params), fn.Variadic)
	}
	switch typ.(type) {
	case transpiler.PointerType, transpiler.ArrayType, transpiler.MapType, transpiler.ChanType:
		return closeIsField
	}
	if t.nonCallableType(typ, typeParams) {
		return closeIsField
	}
	return ""
}

// closeArity is closeProblem for a function of params parameters, the last of
// them `...T` when variadic.
func closeArity(params int, variadic bool) string {
	if variadic {
		params--
	}
	if params > 0 {
		return closeTakesArguments
	}
	return ""
}

// closeMethod reports whether typ is known to have a method Close, and why it
// cannot be called as `x.Close()`, "" when it can.
func (t *galaASTTransformer) closeMethod(typ transpiler.Type) (found bool, why string) {
	if transpiler.IsUnusable(typ) {
		return false, ""
	}
	var meta *transpiler.TypeMetadata
	if impl, ok := t.implTypeOf(typ); ok {
		meta = impl.meta
	} else if base, m, _, ok := t.receiverTypeInfo(typ); ok && m != nil && m.IsInterface && !t.isActiveTypeParam(base.BaseName()) {
		meta = m
	}
	if meta != nil && meta.Methods["Close"] != nil {
		m := meta.Methods["Close"]
		if m.IsGeneric || len(m.TypeParams) > 0 {
			return true, closeIsGeneric // lowered to a function, not a method
		}
		return true, closeArity(len(m.ParamTypes), m.Variadic)
	}
	if sig := t.goMethodSignature(typ, "Close"); sig != nil {
		return true, closeArity(len(sig.Params), sig.IsVariadic)
	}
	return false, ""
}

// goStructData is the Go type information of typ, a Go struct or a pointer to
// one, or nil.
func (t *galaASTTransformer) goStructData(typ transpiler.Type) *transpiler.GoTypeData {
	if p, ok := typ.(transpiler.PointerType); ok {
		typ = p.Elem
	}
	base := receiverBase(typ)
	if _, ok := base.(transpiler.NamedType); !ok {
		return nil
	}
	if _, data := t.goTypeDataFor(base); data != nil && data.Kind == "struct" {
		return data
	}
	return nil
}

// closableField returns the first field of typ, a struct or a pointer to one,
// that this package can read and whose own Close method `use` can call:
// `Body` of an *http.Response. "" when there is none, and for a sealed type,
// whose value holds the fields of one case only.
func (t *galaASTTransformer) closableField(typ transpiler.Type) string {
	var names []string
	var types map[string]transpiler.Type
	if impl, ok := t.implTypeOf(typ); ok {
		if impl.meta.IsSealed {
			return ""
		}
		for _, name := range impl.meta.FieldNames {
			if visibleFrom(name, impl.meta, t.packageName) {
				names = append(names, name)
			}
		}
		types = impl.meta.Fields
	} else if data := t.goStructData(typ); data != nil {
		names, types = data.FieldOrder, data.Fields
	}
	for _, name := range names {
		if found, why := t.closeMethod(types[name]); found && why == "" {
			return name
		}
	}
	return ""
}

// lowerIfExpressionStatement lowers an if-expression whose value is discarded —
// `if (ok) fmt.Println("a") else fmt.Println("b")` on its own line — as a Go if
// statement whose branches are statements, as an if statement's are: a Go call
// there is made as it is rather than converted to a value, no branch has to
// produce a value, and a `return` in a block branch returns from the enclosing
// function. A plain value in a branch is evaluated but not used.
func (t *galaASTTransformer) lowerIfExpressionStatement(e ifExprSrc) (ast.Stmt, error) {
	cond, err := t.lowerExpr(e.cond())
	if err != nil {
		return nil, err
	}
	ifStmt := &ast.IfStmt{Cond: cond}
	for i, branch := range e.branches() {
		if !branch.ok() {
			continue // parse-error recovery
		}
		var stmt ast.Stmt
		// mark leads an expression branch, which sits on its own Go line below
		// the `if` or the `else`: the marker of its expression. A block
		// branch's statements carry their own.
		var mark ast.Stmt
		if b := branch.block(); b.ok() {
			stmt, err = t.lowerBlock(b, tailDiscarded, slot{})
		} else {
			stmt, err = t.lowerExprStatement(branch.expr(), functionDiscardHint)
			mark = t.exprMark(branch.expr())
		}
		if err != nil {
			return nil, err
		}
		if s, isIf := stmt.(*ast.IfStmt); isIf && i > 0 && mark == nil {
			// An else branch that is itself an if stays an `else if` when
			// there is no marker to lead its condition.
			ifStmt.Else = s
			continue
		}
		body, isBlock := stmt.(*ast.BlockStmt)
		switch {
		case !isBlock:
			body = &ast.BlockStmt{List: markedStmts(mark, stmt)}
		case mark != nil && len(body.List) > 0:
			body = prependStmts(body, mark)
		}
		if i == 0 {
			ifStmt.Body = body
		} else {
			ifStmt.Else = body
		}
	}
	return ifStmt, nil
}

// lowerExprStatement lowers an expression whose value nothing reads the way a
// block lowers such a statement: a bare match is a statement-position match,
// a bare if-expression an if statement whose branches are lowered the same
// way, and a plain value (a literal, name, operator expression or lambda) is
// rejected as evaluated but not used, with hint. A plain value in a branch
// gets the branch hint (functionDiscardHint) whatever encloses it.
func (t *galaASTTransformer) lowerExprStatement(e exprSrc, hint string) (ast.Stmt, error) {
	if ifExpr := t.ifIn(e); ifExpr.ok() {
		return t.lowerIfExpressionStatement(ifExpr)
	}
	if bs, ok := t.lowerLoopControl(e); ok {
		return bs, nil
	}
	if err := t.checkForbiddenStatementKeywordSrc(e); err != nil {
		return nil, err
	}
	prev := t.matchInStatementPos
	t.matchInStatementPos = t.bareMatch(e).ok()
	expr, err := t.lowerExpr(e)
	t.matchInStatementPos = prev
	if err != nil {
		return nil, err
	}
	if inlined := t.takePendingMatchBlock(); inlined != nil {
		return inlined, nil
	}
	stmt := &ast.ExprStmt{X: expr}
	if err := t.checkValueUsedHint(e, stmt, hint); err != nil {
		return nil, err
	}
	return stmt, nil
}

// lowerFunctionTail lowers the trailing expression of a function declared with
// a result type. It is the function's implicit return value, lowered exactly
// like `return expr`, so it takes its types from the result type the same way.
// A diverging call (`panic`/`Panic`) is left a statement, since it needs no
// value; an expression that produces no value is rejected, since the function
// would then finish without one.
func (t *galaASTTransformer) lowerFunctionTail(e exprSrc) (ast.Stmt, error) {
	if err := t.checkForbiddenStatementKeywordSrc(e); err != nil {
		return nil, err
	}
	ret, err := t.lowerReturnValue(e)
	if err != nil {
		return nil, err
	}
	value := ret.Results[0]
	if stmt, ok := t.divergingStmt(value); ok {
		return stmt, nil
	}
	if _, void := t.getExprTypeName(value).(transpiler.VoidType); void || isVoidIIFE(value) {
		return nil, t.semanticErrorAtNode(e.at(), fmt.Sprintf(
			"function %s returns %s, but ends in `%s`, which produces no value; end the body in the value to return, or add a `return`",
			t.returnSlot.funcName, t.returnSlot.typ, e.text()))
	}
	return ret, nil
}

// sourceFunctionName is the name a diagnostic gives the function declaration
// name: `Name`, or `Type.Name` for a method. It is the GALA spelling, never
// the standalone `Type_Name` a generic method is lowered to. receiverTypeName
// is the receiver's resolved base type name, "" for a plain function.
func (t *galaASTTransformer) sourceFunctionName(name, receiverTypeName string) string {
	if receiverTypeName == "" {
		return name
	}
	return strings.TrimPrefix(receiverTypeName, t.packageName+".") + "." + name
}

// missingReturnError reports a body that can finish without the value its
// result type promises — subject is "function F" or "this lambda" — at the
// body's last statement (or its closing brace when it is empty).
func (t *galaASTTransformer) missingReturnError(body blockSrc, subject, result string) error {
	return t.errorAtBlockEnd(body, fmt.Sprintf("%s returns %s, but its body can finish without a value; end it in the value to return, or add a `return`", subject, result))
}

// errorAtBlockEnd is the error msg at the end of body, where a missing value
// belongs: its last statement, or its closing brace when it is empty.
func (t *galaASTTransformer) errorAtBlockEnd(body blockSrc, msg string) error {
	if last, ok := body.lastStatement(); ok {
		return t.semanticErrorAtNode(last.at, msg)
	}
	if line, col, ok := body.stop(); ok {
		return galaerr.NewSemanticErrorInFile(t.filePath, line, col, msg)
	}
	return t.semanticErrorAtNode(body.at(), msg)
}

// isTerminatingStmt reports whether s is a terminating statement in the sense
// of the Go specification, so a function body ending in it cannot fall off its
// end. It errs toward true: a loop without a condition, a switch, a select
// and a labeled statement count as terminating without checking them for a
// `break`, so it never rejects a body Go would accept.
func isTerminatingStmt(s ast.Stmt) bool {
	switch s := s.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return s.Tok == token.GOTO || s.Tok == token.FALLTHROUGH
	case *ast.ExprStmt:
		call, ok := s.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		ident, ok := call.Fun.(*ast.Ident)
		return ok && ident.Name == "panic"
	case *ast.BlockStmt:
		for i := len(s.List) - 1; i >= 0; i-- {
			if _, empty := s.List[i].(*ast.EmptyStmt); !empty {
				return isTerminatingStmt(s.List[i])
			}
		}
		return false
	case *ast.IfStmt:
		return s.Else != nil && isTerminatingStmt(s.Body) && isTerminatingStmt(s.Else)
	case *ast.ForStmt:
		return s.Cond == nil
	case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.LabeledStmt:
		return true
	}
	return false
}

// checkMixedBranchValues rejects a complete if/else chain, lowered with
// tailBranch at the tail of a value block, where one branch ends in a value
// and another produces none (a void call, an assignment, an empty block). The
// chain is then not the block's value, and neither is the value the other
// branch computes. A branch ending in a `return` or a diverging call needs no
// value; an `if` with no `else`, here or nested at a branch's tail, is left to
// checkUnpromotedBranchTails.
func (t *galaASTTransformer) checkMixedBranchValues(ifS ifSrc, stmt *ast.IfStmt) error {
	if stmt.Else == nil {
		return nil
	}
	valueSeen := false
	var noValue srcNode
	var walk func(ifSrc, *ast.IfStmt)
	branch := func(b blockSrc, blk *ast.BlockStmt) {
		last, ok := b.lastStatement()
		if !ok || blk == nil || len(blk.List) == 0 {
			if !noValue.ok() {
				noValue = b.at()
			}
			return
		}
		yields := false
		switch lowered := blk.List[len(blk.List)-1].(type) {
		case *ast.IfStmt:
			if inner := last.ifStmt(); inner.ok() {
				if lowered.Else != nil {
					walk(inner, lowered)
				}
				return
			}
		case *ast.ReturnStmt:
			return
		case *ast.ExprStmt:
			if t.isNoReturnCallExpr(lowered.X) {
				return
			}
			_, void := t.getExprTypeName(lowered.X).(transpiler.VoidType)
			yields = !void && !isVoidIIFE(lowered.X)
		}
		if yields {
			valueSeen = true
		} else if !noValue.ok() {
			noValue = last.at
		}
	}
	walk = func(ifS ifSrc, stmt *ast.IfStmt) {
		branch(ifS.block(0), stmt.Body)
		switch e := stmt.Else.(type) {
		case *ast.BlockStmt:
			if b := ifS.block(1); b.ok() {
				branch(b, e)
			}
		case *ast.IfStmt:
			if elseIf := ifS.elseIf(); elseIf.ok() {
				walk(elseIf, e)
			}
		}
	}
	walk(ifS, stmt)
	if valueSeen && noValue.ok() {
		return t.semanticErrorAtNode(noValue,
			"this branch of the `if` produces no value, but another branch does; end every branch in a value, since the `if` is the block's value")
	}
	return nil
}

// checkUnpromotedBranchTails runs checkValueUsed on the trailing statement of
// every branch of an if/else chain lowered with tailBranch, once it is known
// the chain will not be promoted: its branch tails are then discarded like
// any other statement. ifS is the GALA chain and stmt its lowering.
func (t *galaASTTransformer) checkUnpromotedBranchTails(ifS ifSrc, stmt *ast.IfStmt) error {
	checkBlock := func(b blockSrc, blk *ast.BlockStmt) error {
		last, ok := b.lastStatement()
		if !ok || blk == nil || len(blk.List) == 0 {
			return nil
		}
		lowered := blk.List[len(blk.List)-1]
		if inner, ok := lowered.(*ast.IfStmt); ok {
			if innerS := last.ifStmt(); innerS.ok() {
				return t.checkUnpromotedBranchTails(innerS, inner)
			}
		}
		if value := last.valueExpr(); value.ok() {
			return t.checkValueUsed(value, lowered)
		}
		return nil
	}
	if err := checkBlock(ifS.block(0), stmt.Body); err != nil {
		return err
	}
	switch e := stmt.Else.(type) {
	case *ast.BlockStmt:
		if b := ifS.block(1); b.ok() {
			return checkBlock(b, e)
		}
	case *ast.IfStmt:
		if elseIf := ifS.elseIf(); elseIf.ok() {
			return t.checkUnpromotedBranchTails(elseIf, e)
		}
	}
	return nil
}

// checkValueUsed rejects an expression statement whose value is discarded
// without any effect: a bare name, literal, field access or operator
// expression. Go accepts only calls and receives as expression statements; a
// bare package-level `val` name or immutable field lowers to a call (its
// `.Get()`), which Go would accept
// silently, so the GALA source decides. stmt is e's lowering.
func (t *galaASTTransformer) checkValueUsed(e exprSrc, stmt ast.Stmt) error {
	return t.checkValueUsedHint(e, stmt, functionDiscardHint)
}

// Hints for checkValueUsedHint's diagnostic: how to keep a discarded value.
const (
	functionDiscardHint = "remove it, or return it from a function that declares a result type"
	// lambdaDiscardHint is for the trailing value of a block lambda with no
	// value expected of it, which a declared result type or a `return` makes
	// the lambda's result.
	lambdaDiscardHint = "remove it, or make it the lambda's result: declare a result type, as in `(x int) int => { ... }`, or write `return` before it"
	// expressionFunctionDiscardHint is for the body of `func F() = <expr>`:
	// a function with no result type returns nothing, and GALA does not
	// infer one.
	expressionFunctionDiscardHint = "declare the function's result type to return it, as in `func f() int = 42`; a function with no result type returns nothing"
)

// checkValueUsedHint is checkValueUsed with the diagnostic's hint given.
func (t *galaASTTransformer) checkValueUsedHint(e exprSrc, stmt ast.Stmt, hint string) error {
	exprStmt, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return nil
	}
	x := ast.Unparen(exprStmt.X)
	switch x := x.(type) {
	case *ast.CallExpr:
		// A call lowered from a name or field that was not written as a call
		// is a val read through `.Get()` (`x`, `b.n`).
		if !isZeroArgGetCall(x) || !t.isUnwrittenValRead(e) {
			return nil
		}
	case *ast.UnaryExpr:
		if x.Op == token.ARROW {
			return nil
		}
	}
	return t.semanticErrorAtNode(e.at(), fmt.Sprintf(
		"`%s` is evaluated but not used; %s", e.text(), hint))
}

// lowerForStatement lowers a for-statement.
func (t *galaASTTransformer) lowerForStatement(f forSrc) (ast.Stmt, error) {
	t.pushScope()
	t.currentScope.loop = true
	defer t.popScope()

	// Handle condition-only for loop: for condition { ... }
	if c := f.cond(); c.ok() {
		cond, err := t.lowerExpr(c)
		if err != nil {
			return nil, err
		}
		body, err := t.lowerBlock(f.body(), tailDiscarded, slot{})
		if err != nil {
			return nil, err
		}
		return &ast.ForStmt{
			Cond: cond,
			Body: body,
		}, nil
	}

	// Handle range clause: for x := range expr
	if rangeClause, ok := f.rangeClause(); ok {
		// Push scope for range variables - they should be visible in the body
		t.pushScope()
		t.currentScope.loop = true
		defer t.popScope()

		// Transform the range expression
		rangeExpr, err := t.lowerExpr(rangeClause.expr)
		if err != nil {
			return nil, err
		}

		rangeType := t.getExprTypeName(rangeExpr)
		if err := t.rangeOverGalaTypeError(rangeClause.expr, rangeType); err != nil {
			return nil, err
		}
		if err := t.rangeOverTypeParamError(rangeClause.expr, rangeType); err != nil {
			return nil, err
		}

		// Infer key/value types from range expression
		keyType, valueType := t.inferRangeTypes(rangeType)

		// Determine if using := or =
		tok := token.DEFINE
		if rangeClause.assign {
			tok = token.ASSIGN
		}

		// Set up key and value identifiers
		var key, value ast.Expr
		ids := rangeClause.names
		// `for k, v = range xs` assigns the existing bindings, so it is
		// rejected for a val, a parameter not declared `var` or a receiver,
		// like any other assignment. Checked before the names are rebound.
		if tok == token.ASSIGN {
			for _, id := range ids {
				name, fixed := t.immutableBinding("", id.text)
				if err := t.immutableNameWriteError(rangeClause.at, name, fixed, "assign to"); err != nil {
					return nil, err
				}
			}
		}
		if len(ids) >= 1 {
			keyName := ids[0].text
			t.addVar(keyName, keyType)
			key = ast.NewIdent(keyName)
		}
		if len(ids) >= 2 {
			valueName := ids[1].text
			t.addVar(valueName, valueType)
			value = ast.NewIdent(valueName)
		}

		// Transform body AFTER range variables are in scope
		body, err := t.lowerBlock(f.body(), tailDiscarded, slot{})
		if err != nil {
			return nil, err
		}

		return &ast.RangeStmt{
			Key:   key,
			Value: value,
			Tok:   tok,
			X:     rangeExpr,
			Body:  body,
		}, nil
	}

	// Handle for clause: for init; condition; post
	if forClause, ok := f.clause(); ok {
		// Push scope for init variables - they should be visible in condition, post, and body
		t.pushScope()
		t.currentScope.loop = true
		defer t.popScope()

		var init ast.Stmt
		var cond ast.Expr
		var post ast.Stmt
		var err error

		// Both slots of `for init; cond; post` are optional, so the statement
		// list is positionally ambiguous: with the init omitted, the post is
		// the only entry and reading it as element 0 turned `for ; i < 3; i =
		// i + 1` into `for i = i + 1; i < 3; {`, running the step once before
		// the loop instead of on every iteration. The reader decides the slot
		// by how many `;` separators precede each statement (forSrc.clause).

		// Process init FIRST so variables are in scope for condition and body.
		// Its := declarations are mutable, so the loop can step them.
		if forClause.init.ok() {
			init, err = t.lowerSimpleStatement(forClause.init, true)
			if err != nil {
				return nil, err
			}
		}

		// Process condition (can use init variables)
		if forClause.cond.ok() {
			cond, err = t.lowerExpr(forClause.cond)
			if err != nil {
				return nil, err
			}
		}

		// Process post (can use init variables)
		if forClause.post.ok() {
			post, err = t.lowerSimpleStatement(forClause.post, false)
			if err != nil {
				return nil, err
			}
			// A multi-value `a, b := f()` lowers to a `var (...)` block, which
			// Go accepts in neither the post nor any other SimpleStmt slot. It
			// reads as a loop step but binds names nothing can use, so it is
			// reported here rather than reaching the Go parser as an
			// unparseable-output internal error.
			if _, isDecl := post.(*ast.DeclStmt); isDecl {
				return nil, t.semanticErrorAtNode(forClause.post.at, "a `for` post statement cannot bind a multi-value call; move the binding into the loop body")
			}
		}

		// Transform body LAST - after init variables are in scope
		body, err := t.lowerBlock(f.body(), tailDiscarded, slot{})
		if err != nil {
			return nil, err
		}

		return &ast.ForStmt{
			Init: init,
			Cond: cond,
			Post: post,
			Body: body,
		}, nil
	}

	// Infinite loop: for { ... }
	body, err := t.lowerBlock(f.body(), tailDiscarded, slot{})
	if err != nil {
		return nil, err
	}
	return &ast.ForStmt{
		Body: body,
	}, nil
}

// singleAssignmentLHSName returns the bare variable name targets, the targets
// of an assignment, are when there is one (`x = ...`). Returns ("", false) for
// tuple-style assignments (`a, b = ...`), field/index targets (`v.f = ...`,
// `v[i] = ...`), and any other expression that is not a plain identifier.
//
// Used by lowerAssignment to look up the variable's declared type so
// downward inference can drive sealed-variant constructors on the RHS.
func singleAssignmentLHSName(targets []exprSrc) (string, bool) {
	if len(targets) != 1 {
		return "", false
	}
	name := targets[0].bareIdent()
	return name, name != ""
}

// immutableBindingName returns the source spelling of the val or the
// parameter not declared `var` that e names directly — `Name`, or
// `pkg.Name` for an imported package-level val — or "" for anything else (a
// var, a field or index through a val, a call). fixed reports a parameter or
// a receiver, and which.
func (t *galaASTTransformer) immutableBindingName(e exprSrc) (name string, fixed fixedBinding) {
	return t.immutablePostfixBinding(e.solePostfix())
}

// immutablePostfixBinding is immutableBindingName for a postfix expression:
// a name, or a name and one member it selects (`pkg.Name`).
func (t *galaASTTransformer) immutablePostfixBinding(p postfixSrc) (name string, fixed fixedBinding) {
	if !p.ok() {
		return "", notFixed
	}
	pkg, name := "", p.primaryIdent()
	if name == "" {
		return "", notFixed
	}
	if first, ok := p.firstSuffix(); ok {
		sel := first.ident()
		if sel == "" || len(p.suffixes()) > 1 {
			return "", notFixed
		}
		pkg, name = name, sel
	}
	return t.immutableBinding(pkg, name)
}

// immutableBinding is immutableBindingName for a name already split into its
// package qualifier (or "") and identifier.
func (t *galaASTTransformer) immutableBinding(pkg string, name string) (string, fixedBinding) {
	// `_` is the blank identifier, never a binding: `_ = expr` is a discard even
	// where a `_` parameter or a `bind _ = m` clause binds `_`.
	if pkg == "" && name == "_" {
		return "", notFixed
	}
	if b, ok := t.lookupBinding(pkg, name); ok && b.isVal {
		return b.String(), notFixed
	}
	if pkg != "" {
		return "", notFixed
	}
	if fixed := t.fixedBindingOf(name); fixed != notFixed {
		return name, fixed
	}
	return "", notFixed
}

// immutableWriteError rejects writing (`verb`: "assign to", "increment/
// decrement") the immutable binding target names directly, or returns nil.
// A parameter not marked `var` is immutable like a val; its error says how to
// make it reassignable. A receiver can never be rebound.
func (t *galaASTTransformer) immutableWriteError(at srcNode, target exprSrc, verb string) error {
	name, fixed := t.immutableBindingName(target)
	return t.immutableNameWriteError(at, name, fixed, verb)
}

// immutableNameWriteError builds the error for writing the immutable binding
// name (as immutableBinding reports it), or returns nil when name is "".
func (t *galaASTTransformer) immutableNameWriteError(at srcNode, name string, fixed fixedBinding, verb string) error {
	switch {
	case name == "":
		return nil
	case fixed.isReceiver():
		err := t.semanticErrorAtNode(at, fmt.Sprintf("cannot %s receiver %s", verb, name))
		err.Hint = receiverRebindHint(name)
		return err
	}
	err := t.semanticErrorAtNode(at, fmt.Sprintf("cannot %s immutable variable %s", verb, name))
	if fixed == fixedParam {
		err.Hint = fmt.Sprintf("declare it `var %s` to reassign it", name)
	}
	return err
}

// receiverRebindHint is the hint for a receiver that is reassigned or
// declared `var`: a receiver is never rebound, so a mutable copy is a local.
func receiverRebindHint(name string) string {
	return fmt.Sprintf("a receiver cannot be rebound; copy it into a local `var` (`var c = %s`) if you need a mutable copy", name)
}

// lowerIfStatement lowers an if-statement whose branch blocks end as tail
// says: tailDiscarded for an if run for its effect, or the branch tail of a
// value block's trailing if/else. s is the slot that value block fills: each
// branch's value is lowered against it, as the block's own would be.
func (t *galaASTTransformer) lowerIfStatement(ifS ifSrc, tail blockTail, s slot) (ast.Stmt, error) {
	if err := checkIfInitializer(ifS); err != nil {
		return nil, err
	}

	cond, err := t.lowerExpr(ifS.cond())
	if err != nil {
		return nil, err
	}
	body, err := t.lowerBlock(ifS.block(0), tail, s)
	if err != nil {
		return nil, err
	}
	stmt := &ast.IfStmt{
		Cond: cond,
		Body: body,
	}

	if b := ifS.block(1); b.ok() {
		elseBody, err := t.lowerBlock(b, tail, s)
		if err != nil {
			return nil, err
		}
		stmt.Else = elseBody
	} else if elseIf := ifS.elseIf(); elseIf.ok() {
		elseStmt, err := t.lowerIfStatement(elseIf, tail, s)
		if err != nil {
			return nil, err
		}
		stmt.Else = elseStmt
	}

	return stmt, nil
}

// checkIfInitializer rejects Go's `if init; cond { }` with GALA-E0047.
//
// The initializer slot exists in the grammar (`ifStatement: 'if'
// (simpleStatement ';')? expression block`) but is not part of GALA's
// statement surface, alongside the Go-only keywords in
// forbiddenStatementKeywordSuggestions. Only the initializer is rejected; a
// plain condition, `else`, `else if` and the if-expression are unaffected.
//
// The hint points at `Try`, which auto-wraps the Go `(T, error)` return this
// slot is typically used to nil-test into Success/Failure.
func checkIfInitializer(ifS ifSrc) error {
	if !ifS.hasInit() {
		return nil
	}
	line, col := ifS.at().start()
	return galaerr.NewCodedSemanticError(
		galaerr.CodeIfInitializer,
		line, col,
		"`if` takes no initializer statement",
		"wrap the call in `Try(...)` and `match` on `Success(v)` / `Failure(e)` — a Go `(T, error)` return is auto-wrapped",
	).WithSpan(col + len("if"))
}

// lowerTailIf lowers ifS, the if/else chain at the tail of a block whose
// value is used, against s, and promotes it to carry its branches' values
// (promoteIfBranchValues, with mkReturn). When it cannot be — a branch ends
// in no value, or the chain has no `else` — it returns the chain as lowered
// and promoted false, unless one branch has a value and another none, which
// is an error.
func (t *galaASTTransformer) lowerTailIf(ifS ifSrc, s slot, mkReturn func(*ast.ReturnStmt) ast.Stmt) (*ast.IfStmt, bool, error) {
	stmt, err := t.lowerIfStatement(ifS, tailBranch, s)
	if err != nil {
		return nil, false, err
	}
	ifStmt := stmt.(*ast.IfStmt)
	if promoted, ok := t.promoteIfBranchValues(ifStmt, mkReturn); ok {
		return promoted, true, nil
	}
	return ifStmt, false, t.checkMixedBranchValues(ifS, ifStmt)
}
