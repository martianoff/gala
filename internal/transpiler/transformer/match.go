package transformer

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strconv"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// containsUserReturnInClauses reports whether any user-written `return X`, or
// bare `return`, appears inside the if-else clauses or default body of a
// lowered match.
func (t *galaASTTransformer) containsUserReturnInClauses(clauses []ast.Stmt, defaultBody []ast.Stmt) bool {
	for _, c := range clauses {
		if t.stmtContainsUserReturn(c) {
			return true
		}
	}
	return t.containsUserReturnStmt(defaultBody)
}

// buildMatchBodyForInline builds the if-else chain for an inlined statement-
// position match. Unlike buildMatchBody, it does NOT call stripReturnStatements
// (which would corrupt user returns) or fixupReturnStatements (only useful
// for the IIFE's value channel). Synthesized arm-tail returns are removed so
// they do not erroneously exit the enclosing function with a discarded value.
func (t *galaASTTransformer) buildMatchBodyForInline(clauses []ast.Stmt, defaultBody []ast.Stmt) []ast.Stmt {
	return t.stripSynthesizedArmReturns(chainMatchClauses(clauses, defaultBody))
}

// chainMatchClauses chains the lowered arms of a match into one if-else
// chain, the default arm's body as its final else.
func chainMatchClauses(clauses []ast.Stmt, defaultBody []ast.Stmt) []ast.Stmt {
	var rootIf ast.Stmt
	var currentIf *ast.IfStmt
	for _, clause := range clauses {
		if rootIf == nil {
			rootIf = clause
			currentIf = findLeafIf(clause)
		} else if currentIf != nil {
			currentIf.Else = clause
			currentIf = findLeafIf(clause)
		}
	}
	if rootIf == nil {
		return defaultBody
	}
	if len(defaultBody) > 0 && currentIf != nil {
		currentIf.Else = &ast.BlockStmt{List: defaultBody}
	}
	return []ast.Stmt{rootIf}
}

// buildInlinedMatchBlock wraps the match body in a Go block that binds the
// subject expr to paramName, so the if-else chain (which references
// paramName) stays well-formed: the body of the function literal a match
// lowers to, or the block a match lowered as statements is. The block also
// contains a fresh scope so the binding does not leak. typ, when not nil, is
// the type the subject is bound as, which converts it (`var _subj T =
// expr`); otherwise the binding takes the subject's own type.
//
// The binding is led by lead, the match's line marker (nil for none): it sits
// on a line of its own below the code around the block, so without it the
// subject would count on from that code's marker.
func (t *galaASTTransformer) buildInlinedMatchBlock(expr ast.Expr, paramName string, typ ast.Expr, lead ast.Stmt, body []ast.Stmt) *ast.BlockStmt {
	stmts := appendMark(make([]ast.Stmt, 0, len(body)+2), lead)
	// The subject is evaluated either way. When no arm reads it (`case _ =>`
	// only), binding it would be an unused Go variable, so it is discarded.
	name := "_"
	if readsName(body, paramName) {
		name = paramName
	}
	var bind ast.Stmt
	switch {
	case typ != nil:
		bind = seqVarDecl(name, typ, expr)
	case name == "_":
		bind = assignStmt(name, expr)
	default:
		bind = &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(name)}, Tok: token.DEFINE, Rhs: []ast.Expr{expr}}
	}
	stmts = append(stmts, bind)
	stmts = append(stmts, body...)
	return &ast.BlockStmt{List: stmts}
}

// readsName reports whether stmts read the identifier name declared before
// them. Once a statement declares name again (`name := ...` or `var name T =
// ...`, as a nested match declares its own subject), the statements after it
// read the new one, and so does a function literal with a parameter of that
// name. A selector's field name is no read.
func readsName(stmts []ast.Stmt, name string) bool {
	for _, s := range stmts {
		if values, ok := redeclaration(s, name); ok {
			return slices.ContainsFunc(values, func(r ast.Expr) bool { return nodeReadsName(r, name) })
		}
		if nodeReadsName(s, name) {
			return true
		}
	}
	return false
}

// redeclaration is the values s evaluates before name is declared again, and
// true, when s declares name: `name := ...` or `var name T = ...` (in a
// declaration group, with the values of the specs before it).
func redeclaration(s ast.Stmt, name string) ([]ast.Expr, bool) {
	switch s := s.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE && slices.ContainsFunc(s.Lhs, func(l ast.Expr) bool {
			id, ok := l.(*ast.Ident)
			return ok && id.Name == name
		}) {
			return s.Rhs, true
		}
	case *ast.DeclStmt:
		if gd, ok := s.Decl.(*ast.GenDecl); ok && gd.Tok == token.VAR {
			// A spec's names are in scope from the next spec on, so the
			// values of the specs before the one declaring name read the
			// earlier name too.
			var values []ast.Expr
			for _, spec := range gd.Specs {
				vs, ok := spec.(*ast.ValueSpec)
				if !ok {
					continue
				}
				values = append(values, vs.Values...)
				if slices.ContainsFunc(vs.Names, func(id *ast.Ident) bool { return id.Name == name }) {
					return values, true
				}
			}
		}
	}
	return nil, false
}

// nodeReadsName is readsName for one node: its blocks are scopes of their own.
// As for Go, the whole target of a plain assignment (`name = v`) is no read.
func nodeReadsName(n ast.Node, name string) bool {
	found := false
	ast.Inspect(n, func(n ast.Node) bool {
		if found {
			return false
		}
		switch x := n.(type) {
		case *ast.BlockStmt:
			found = readsName(x.List, name)
			return false
		case *ast.CaseClause:
			found = slices.ContainsFunc(x.List, func(e ast.Expr) bool { return nodeReadsName(e, name) }) || readsName(x.Body, name)
			return false
		case *ast.CommClause:
			found = (x.Comm != nil && nodeReadsName(x.Comm, name)) || readsName(x.Body, name)
			return false
		case *ast.AssignStmt:
			if x.Tok != token.ASSIGN {
				return true
			}
			found = slices.ContainsFunc(x.Lhs, func(lhs ast.Expr) bool {
				_, bare := lhs.(*ast.Ident)
				return !bare && nodeReadsName(lhs, name)
			}) || slices.ContainsFunc(x.Rhs, func(rhs ast.Expr) bool { return nodeReadsName(rhs, name) })
			return false
		case *ast.FuncLit:
			for _, f := range x.Type.Params.List {
				if slices.ContainsFunc(f.Names, func(id *ast.Ident) bool { return id.Name == name }) {
					return false
				}
			}
		case *ast.SelectorExpr:
			found = nodeReadsName(x.X, name)
			return false
		case *ast.Ident:
			found = x.Name == name
		}
		return true
	})
	return found
}

// extractVariantName extracts the variant/constructor name from a case pattern text.
// E.g. "Circle(r)" → "Circle", "Point()" → "Point", "Debug" → "Debug",
// "endFrame" → "endFrame". The name is only a candidate: callers check it
// against the variants of a sealed type, so its capitalization plays no part
// — a lowercase variant is as much a variant as a capitalized one. Callers
// leave out patterns that bind (see isBindingPatternOf).
func extractVariantName(patternText string) string {
	idx := strings.Index(patternText, "(")
	var name string
	if idx < 0 {
		// No call suffix — bare identifier form like `Debug`.
		name = patternText
	} else if idx == 0 {
		return ""
	} else {
		name = patternText[:idx]
	}
	// Strip a package qualifier: `event.Tick` → `Tick`. Sealed variants are
	// recorded by their bare case name, so a package-qualified case pattern
	// (from a qualified import, e.g. `case event.Tick(n)`) must collapse to the
	// same bare name for the exhaustiveness and arity checks to recognize it.
	if dot := strings.LastIndex(name, "."); dot >= 0 {
		name = name[dot+1:]
	}
	// Reject anything that is not a plain ASCII identifier — a literal (`42`,
	// `"x"`), an operator expression, a typed pattern (`x: int`) — with the
	// same alphabet isBindingPattern and isSimpleIdentifier use.
	if name == "" || (name[0] >= '0' && name[0] <= '9') {
		return ""
	}
	for _, ch := range name {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return ""
		}
	}
	return name
}

// qualifiedVariantName is extractVariantName keeping the package qualifier
// the pattern writes: "event.Tick(n)" → "event.Tick", "Tick(n)" → "Tick".
// A companion lookup needs it, where several packages may have a case of the
// one name.
func qualifiedVariantName(patternText string) string {
	name := extractVariantName(patternText)
	head, _, _ := strings.Cut(patternText, "(")
	qualifier, _ := splitPackageQualifier(head)
	switch {
	case name == "" || qualifier == "":
		return name
	case extractVariantName(qualifier) != qualifier:
		// `a.b.Case`: a qualifier that is no package name names no case
		// this file can look up, and the bare name would be another's.
		return ""
	}
	return qualifier + "." + name
}

// armMatchesEverything reports whether a lowered case clause (see
// transformCaseClauseWithType) tests nothing: its condition is the constant
// `true`. Used for tuple arms, where it reads the lowering itself, so an
// element that is a lowercase sealed variant, a zero-field extractor or a
// literal counts exactly as it runs. A guard makes the condition a
// conjunction, never the bare constant. (extractBindingDefault answers the
// same question but builds the default body, and an empty arm reads as nil.)
func armMatchesEverything(clause ast.Stmt) bool {
	if block, ok := clause.(*ast.BlockStmt); ok && len(block.List) > 0 {
		clause = block.List[len(block.List)-1]
	}
	ifStmt, ok := clause.(*ast.IfStmt)
	return ok && isLiteralTrue(ifStmt.Cond)
}

// catchAllScan finds the first case after an unguarded case that matches every
// value (see matchesEveryValue). Such a case can never run, since cases are
// tried in the order they are written; it is GALA-E0141. A match and a
// partial-function literal feed it their cases in order through next.
type catchAllScan struct {
	// first is the unguarded case that matches every value, once one is seen.
	first   caseSrc
	matched bool
}

// next reads cc, the next case, and returns GALA-E0141 when an earlier case
// matches every value. catchesAll, asked only when cc has no guard, reports
// whether cc's pattern matches every value.
func (c *catchAllScan) next(cc caseSrc, catchesAll func() bool) error {
	isCatchAll := !cc.hasGuard() && catchesAll()
	if c.matched {
		return unreachableCaseError(cc, c.first, isCatchAll)
	}
	if isCatchAll {
		c.first, c.matched = cc, true
	}
	return nil
}

// unreachableCaseError reports cc, written after first, an unguarded case that
// matches every value, as GALA-E0141. A cc that matches every value too
// would make first unreachable if moved above it, so it is only to be
// deleted.
func unreachableCaseError(cc, first caseSrc, ccCatchesAll bool) error {
	line, col := cc.at().start()
	firstLine, _ := first.at().start()
	// The pattern as written, on one line.
	firstText := strings.Join(strings.Fields(first.pattern().at().sourceText()), " ")
	hint := fmt.Sprintf("move this case above `case %s`, or delete it", firstText)
	if ccCatchesAll {
		hint = fmt.Sprintf("delete this case: `case %s` already matches every value", firstText)
	}
	return galaerr.NewCodedSemanticError(galaerr.CodeUnreachableCase, line, col,
		fmt.Sprintf("unreachable case: `case %s` on line %d matches every value, so no case after it can run",
			firstText, firstLine),
		hint)
}

// matchesEveryValue reports whether a case pattern, without its guard,
// provably matches every value of the subject: `_`, a name that binds the
// whole value (see isBindingPatternOf), a typed pattern of the subject's own
// type when that type cannot hold a value of another type, or a tuple pattern
// of the subject's arity whose elements each match every value of theirs.
// subjectType is the subject's type as written and matchedType the type its
// patterns read (see buildMatchExpressionFromClauses); typeKnown is false when
// the subject's type was guessed from the patterns, and then only `_` and a
// binding count. Any other pattern may fail to match, so it is not counted.
func (t *galaASTTransformer) matchesEveryValue(pat patSrc, subjectType, matchedType transpiler.Type, typeKnown bool) bool {
	switch pat.kind() {
	case patKindExpr:
		return t.exprMatchesEveryValue(pat.expr(), matchedType, typeKnown)
	case patKindTyped:
		return typeKnown && t.typedPatternMatchesEveryValue(pat, subjectType, matchedType)
	}
	return false
}

// exprMatchesEveryValue is matchesEveryValue for an expression pattern.
func (t *galaASTTransformer) exprMatchesEveryValue(e patExpr, matchedType transpiler.Type, typeKnown bool) bool {
	return t.exprMatchesEveryValueBinding(e, matchedType, typeKnown, nil)
}

// exprMatchesEveryValueBinding is exprMatchesEveryValue for e, a whole case
// pattern when bound is nil, else an element of a tuple pattern whose earlier
// elements bind the names in bound. A name binds as its lowering binds it:
// as a match's default (isBindingPatternOf), or in its own arm or a tuple
// (isPatternBinding). A name bound twice is an error the pattern's lowering
// reports, so such a pattern is not counted.
func (t *galaASTTransformer) exprMatchesEveryValueBinding(e patExpr, matchedType transpiler.Type, typeKnown bool, bound map[string]bool) bool {
	// Parentheses only group: `(x)` binds as `x` does.
	e = unparenPattern(e)
	text := e.text()
	if isWildcard(text) {
		return true
	}
	// A capitalized name that is neither a value nor a variant or extractor the value is tested for binds too, in its own arm.
	if bound == nil && (t.isBindingPatternOf(text, matchedType) || t.isPatternBinding(text, matchedType)) {
		return true
	}
	if bound != nil && t.isPatternBinding(text, matchedType) {
		if bound[text] {
			return false
		}
		bound[text] = true
		return true
	}
	if !typeKnown {
		return false
	}
	elems, single, ok := e.parenthesized()
	if !ok || single {
		return false
	}
	tuple, ok := t.followAliasChain(matchedType).(transpiler.GenericType)
	if !ok || tuple.Base == nil || !isTupleTypeName(stripStdPrefix(tuple.Base.BaseName())) || len(elems) != len(tuple.Params) {
		return false
	}
	if bound == nil {
		bound = map[string]bool{}
	}
	for i, elem := range elems {
		if !t.exprMatchesEveryValueBinding(elem, tuple.Params[i], typeKnown, bound) {
			return false
		}
	}
	return true
}

// typedPatternMatchesEveryValue reports whether a typed pattern `x: T` names
// the subject's own type (see typedPatternOfType), and that type is known to
// hold no value of another type (see isKnownConcreteType). Its std.As test is
// then always true.
func (t *galaASTTransformer) typedPatternMatchesEveryValue(pat patSrc, subjectType, matchedType transpiler.Type) bool {
	// A typed pattern of a Ptr is an error of its own (see transformTypedPattern).
	return t.isKnownConcreteType(subjectType) && t.isKnownConcreteType(matchedType) && !hasPtr(subjectType) &&
		t.typedPatternOfType(pat, subjectType)
}

// isKnownConcreteType reports whether typ is known, from GALA source alone,
// not to be an interface or a type parameter: a primitive other than `error`
// and `any`, or a GALA type that is not an interface. A Go type is not counted
// even when its Go type information says it is concrete: that information is
// missing when the Go SDK is not found, and the same program must compile the
// same way either way.
func (t *galaASTTransformer) isKnownConcreteType(typ transpiler.Type) bool {
	if transpiler.IsUnusable(typ) {
		return false
	}
	typ = t.followAliasChain(typ)
	if t.isTypeParamSubject(typ) {
		return false
	}
	if b, ok := typ.(transpiler.BasicType); ok && transpiler.IsPrimitiveType(b.Name) {
		return b.Name != "error" && !typ.IsAny()
	}
	base := typ
	if g, ok := typ.(transpiler.GenericType); ok && g.Base != nil {
		base = g.Base
	}
	if nt, ok := base.(transpiler.NamedType); ok && t.isGoTyped(nt) {
		return false
	}
	if td, _ := t.goTypeDataThroughAliases(typ); td != nil || t.isGoTypeWithoutInfo(typ) {
		return false
	}
	meta := t.getTypeMeta(typ.BaseName())
	return meta != nil && !meta.IsInterface
}

// isTuplePatternOfSubjectArity reports whether a case pattern is the
// parenthesized tuple syntax `(p1, …, pn)` and the subject is a Tuple of the
// same arity. A tuple pattern shorter than its subject also lowers to an
// unconditional clause (it reads only the first elements), so the arity has to
// match before such an arm may close the match.
func (t *galaASTTransformer) isTuplePatternOfSubjectArity(pat patSrc, matchedType transpiler.Type) bool {
	if pat.kind() != patKindExpr {
		return false
	}
	elems, ok := pat.expr().tupleElems()
	if !ok {
		return false
	}
	genType, ok := matchedType.(transpiler.GenericType)
	if !ok || genType.Base == nil || !isTupleTypeName(stripStdPrefix(genType.Base.BaseName())) {
		return false
	}
	return len(elems) == len(genType.Params)
}

// unreachableDefaultBody is the synthetic `panic("unreachable")` else-branch
// that closes a match whose arms already cover every value.
func unreachableDefaultBody() []ast.Stmt {
	return panicStmt("unreachable")
}

// panicStmt is `panic(msg)`.
func panicStmt(msg string) []ast.Stmt {
	return []ast.Stmt{
		&ast.ExprStmt{X: &ast.CallExpr{
			Fun:  ast.NewIdent("panic"),
			Args: []ast.Expr{&ast.BasicLit{Kind: token.STRING, Value: strconv.Quote(msg)}},
		}},
	}
}

// exhaustiveDefaultBody closes a match whose arms cover every case of
// matchedType. A sealed type without a default case numbers its cases from 1,
// so its Go zero value matches none of them: the panic says so.
func (t *galaASTTransformer) exhaustiveDefaultBody(matchedType transpiler.Type) []ast.Stmt {
	meta := t.getTypeMeta(t.followAliasChain(matchedType).BaseName())
	if meta == nil || !meta.IsSealed || meta.HasDefaultCase() {
		return unreachableDefaultBody() // a zero value is the default case, which an arm matches
	}
	name := meta.Name
	if meta.Package != "" && meta.Package != t.packageName {
		name = transpiler.PackageDisplayName(meta.Package) + "." + name
	}
	return panicStmt(fmt.Sprintf("gala: a %s matched none of its cases: it is a zero value, which a sealed type without a default case does not have", name))
}

// isNoReturnCallExpr reports whether expr is a call to a Go builtin/function
// that does not return a value (e.g., `panic(...)`). Such a call cannot be
// wrapped in a `return <expr>` statement — Go rejects `return panic(...)` as
// "no value used as value". When such a call appears at the tail of a match
// arm, the transformer must emit it as a bare statement and rely on Go's
// terminating-statement analysis (panic does not fall through) so the
// surrounding IIFE still type-checks.
//
// The diverging calls are Go's builtin `panic` and the go_builtins `Panic`
// wrapper (see isPanicWrapperCall). Any other function or method named
// `Panic` is an ordinary call that may well return a value.
func (t *galaASTTransformer) isNoReturnCallExpr(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	if ident, ok := call.Fun.(*ast.Ident); ok && ident.Name == "panic" {
		// The Go builtin. GALA source cannot spell it (GALA-E0035), so it is
		// always the transpiler's own lowering of the wrapper.
		return true
	}
	return t.isPanicWrapperCall(call)
}

// isPanicWrapperCall reports whether call calls the go_builtins `Panic`
// wrapper, which std and user code use in place of the forbidden builtin. A
// bare `Panic` is the wrapper (reached by dot-import, directly or through
// std) unless it names a GALA function or a local binding. A qualified
// `q.Panic` is the wrapper only when q is an import of the go_builtins
// package — whatever its alias — and not a value: `e.Panic(x)` on a receiver
// is an ordinary method call.
func (t *galaASTTransformer) isPanicWrapperCall(call *ast.CallExpr) bool {
	switch fun := call.Fun.(type) {
	case *ast.Ident:
		return fun.Name == PanicWrapperName && t.getFunction(fun.Name) == nil && t.getType(fun.Name).IsNil()
	case *ast.SelectorExpr:
		q, ok := fun.X.(*ast.Ident)
		if !ok || fun.Sel.Name != PanicWrapperName || !t.getType(q.Name).IsNil() {
			return false
		}
		entry, ok := t.importManager.GetByAlias(q.Name)
		return ok && !entry.IsDot && entry.PkgName == goBuiltinsPkgName
	}
	return false
}

// goBuiltinsPkgName is the package name of martianoff/gala/go_builtins, whose
// wrapper PanicWrapperName diverges.
const (
	goBuiltinsPkgName = "go_builtins"
	PanicWrapperName  = "Panic"
)

// lowerMatchArmTailExpr classifies a tail expression in a match arm and
// returns the statement that should appear in its place along with the
// type that should feed common-result-type inference. (B8 — single source
// of truth for the value-vs-no-return decision that PR #209 / #214 / #260
// have each had to re-derive in slightly different ways.)
//
//   - For a no-return call (e.g. `panic("…")`), return a bare ExprStmt and
//     NilType. Wrapping in `return panic(…)` would produce invalid Go;
//     NilType keeps the arm out of common-type inference.
//   - For any other expression, return a `return <expr>` statement and
//     report the expression's inferred type.
func (t *galaASTTransformer) lowerMatchArmTailExpr(expr ast.Expr) (ast.Stmt, transpiler.Type) {
	if stmt, ok := t.divergingStmt(expr); ok {
		return stmt, transpiler.NilType{}
	}
	return t.markSynthesizedArmReturn(&ast.ReturnStmt{Results: []ast.Expr{expr}}), t.inferResultType(expr)
}

// divergingStmt is expr as a statement when it is a diverging call
// (`Panic(...)`, see isNoReturnCallExpr), lowered to Go's `panic`: a value
// position that would `return` it — a function's or lambda's result, a match
// arm's — needs no value from it, and `return panic(...)` is not Go. ok is
// false for any other expression.
func (t *galaASTTransformer) divergingStmt(expr ast.Expr) (ast.Stmt, bool) {
	if !t.isNoReturnCallExpr(expr) {
		return nil, false
	}
	return &ast.ExprStmt{X: t.lowerPanicWrapperToBuiltin(expr)}, true
}

// returnOrDiverge is the statement that makes expr a function's or lambda's
// result: `return expr`, or the diverging call alone (divergingStmt).
func (t *galaASTTransformer) returnOrDiverge(expr ast.Expr) ast.Stmt {
	if stmt, ok := t.divergingStmt(expr); ok {
		return stmt
	}
	return &ast.ReturnStmt{Results: []ast.Expr{expr}}
}

// yieldsNoValue reports whether stmts, the lowered body of a match or
// partial-function arm, can finish without a value: the body is empty, or it
// ends in a statement that neither yields a value nor leaves — a void call, a
// void IIFE, a declaration, an assignment, a loop with a condition, or an if
// with no `else` or with a branch that itself yields no value. An arm that
// returns, breaks, continues or calls a diverging function (`Panic`) needs no
// value. stmts may hold the arm's tail before or after lowerMatchArmTailExpr
// turned it into a synthesized return.
func (t *galaASTTransformer) yieldsNoValue(stmts []ast.Stmt) bool {
	if len(stmts) == 0 {
		return true
	}
	switch last := stmts[len(stmts)-1].(type) {
	case *ast.ExprStmt:
		return t.exprYieldsNoValue(last.X)
	case *ast.ReturnStmt:
		return t.isSynthesizedArmReturn(last) && len(last.Results) == 1 && t.exprYieldsNoValue(last.Results[0])
	case *ast.BranchStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.LabeledStmt:
		return false
	case *ast.BlockStmt:
		return t.yieldsNoValue(last.List)
	case *ast.ForStmt:
		return last.Cond != nil
	case *ast.IfStmt:
		if last.Body == nil || last.Else == nil || t.yieldsNoValue(last.Body.List) {
			return true
		}
		return t.yieldsNoValue([]ast.Stmt{last.Else})
	}
	return true
}

// exprYieldsNoValue reports whether expr, the trailing expression of an arm,
// produces no value: a void call or a void IIFE (a match whose every arm is
// void). A diverging call needs none, and an expression whose type is not
// known is taken to have one.
func (t *galaASTTransformer) exprYieldsNoValue(expr ast.Expr) bool {
	if t.isNoReturnCallExpr(expr) {
		return false
	}
	if isVoidIIFE(expr) {
		return true
	}
	typ := t.inferResultType(expr)
	return typ != nil && typ.IsVoid()
}

// noValueArmAt returns where an arm whose block body is block, lowered to
// stmts, finishes without a value (see yieldsNoValue): its last statement, or
// the block itself when it is empty. It returns the zero srcNode when the
// arm yields a value or leaves.
func (t *galaASTTransformer) noValueArmAt(block blockSrc, stmts []ast.Stmt) srcNode {
	if !t.yieldsNoValue(stmts) {
		return srcNode{}
	}
	if last, ok := block.lastStatement(); ok {
		return last.at
	}
	return block.at()
}

// lowerPanicWrapperToBuiltin rewrites a call to the go_builtins.Panic wrapper
// (bare `Panic` via dot-import, or qualified `go_builtins.Panic`) into a call
// to Go's builtin `panic`. It is applied at no-return TAIL positions (match-arm
// tails) where Go's terminating-statement analysis must see a construct it
// recognizes as diverging: a bare `Panic(x)` statement is an ordinary void call
// that falls through, so the enclosing match IIFE would fail with "missing
// return", whereas `panic(x)` terminates. This lowering is the generated-Go
// counterpart of the `.Size()` sugar's `len()` emission — GALA source never
// spells bare `panic`, but the transpiler emits it where Go requires it. A bare
// Go `panic(...)` (already the builtin) passes through unchanged.
func (t *galaASTTransformer) lowerPanicWrapperToBuiltin(expr ast.Expr) ast.Expr {
	call, ok := expr.(*ast.CallExpr)
	if !ok || !t.isPanicWrapperCall(call) {
		return expr
	}
	return &ast.CallExpr{Fun: ast.NewIdent("panic"), Args: call.Args, Ellipsis: call.Ellipsis}
}

// markSynthesizedArmReturn records that ret was synthesized by the match-arm
// tail-expression lowering (i.e., it was an `ExprStmt{X}` rewritten into
// `ReturnStmt{Results: [X]}` to feed the match IIFE's value channel). User-
// written `return X` statements are NOT marked. This distinction lets the
// statement-position-with-user-return inliner strip only the synthesized
// returns and leave user returns intact so they exit the enclosing function.
func (t *galaASTTransformer) markSynthesizedArmReturn(ret *ast.ReturnStmt) *ast.ReturnStmt {
	if ret == nil {
		return nil
	}
	if t.synthesizedReturns == nil {
		t.synthesizedReturns = make(map[*ast.ReturnStmt]bool)
	}
	t.synthesizedReturns[ret] = true
	return ret
}

// armReturn is the promoteTrailingValue hook for a match arm body: it marks
// each synthesized return so stripSynthesizedArmReturns can undo them when the
// arm turns out to be void.
func (t *galaASTTransformer) armReturn(ret *ast.ReturnStmt) ast.Stmt {
	return t.markSynthesizedArmReturn(ret)
}

// isSynthesizedArmReturn reports whether ret was created by the match-arm
// tail synthesizer (see markSynthesizedArmReturn).
func (t *galaASTTransformer) isSynthesizedArmReturn(ret *ast.ReturnStmt) bool {
	if ret == nil || t.synthesizedReturns == nil {
		return false
	}
	return t.synthesizedReturns[ret]
}

// containsUserReturnStmt reports whether stmts contain a bare `return`, or a
// `return X` that was NOT synthesized by the match-arm tail lowering.
// Such a return represents user intent to exit the enclosing function.
// Like containsBareReturn, this skips constructs that establish their own
// return scope (func literals).
func (t *galaASTTransformer) containsUserReturnStmt(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		if t.stmtContainsUserReturn(s) {
			return true
		}
	}
	return false
}

func (t *galaASTTransformer) stmtContainsUserReturn(stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == 0 {
			// A source `return` in a void function: the bare returns the
			// match lowering adds for void arms are added after this check
			// and inside the match's function literal, which this walk does
			// not enter. (In a match whose value is used a bare return is
			// rejected by validateNoBareReturnsInValueMatch.)
			return true
		}
		return !t.isSynthesizedArmReturn(s)
	case *ast.BlockStmt:
		return t.containsUserReturnStmt(s.List)
	case *ast.IfStmt:
		if s.Body != nil && t.containsUserReturnStmt(s.Body.List) {
			return true
		}
		if s.Else != nil && t.stmtContainsUserReturn(s.Else) {
			return true
		}
		return false
	case *ast.ForStmt:
		if s.Body != nil {
			return t.containsUserReturnStmt(s.Body.List)
		}
	case *ast.RangeStmt:
		if s.Body != nil {
			return t.containsUserReturnStmt(s.Body.List)
		}
	case *ast.SwitchStmt:
		if s.Body != nil {
			return t.containsUserReturnStmt(s.Body.List)
		}
	case *ast.TypeSwitchStmt:
		if s.Body != nil {
			return t.containsUserReturnStmt(s.Body.List)
		}
	case *ast.CaseClause:
		return t.containsUserReturnStmt(s.Body)
	case *ast.LabeledStmt:
		return t.stmtContainsUserReturn(s.Stmt)
	}
	return false
}

// stripSynthesizedArmReturns rewrites synthesized arm-tail `return X` statements
// inside a statement-position match body that is being inlined (so user-written
// `return X` statements are NOT touched and continue to escape the enclosing
// function). For a synthesized `return X`:
//   - If X is a valid Go expression statement (e.g., a call), replace with `X`
//     so the side effect runs even when the value is discarded.
//   - Otherwise, drop the statement entirely (the value was the only payload).
//
// User-written returns are left untouched. Recurses through BlockStmt and IfStmt
// (the only structural nodes the match lowering produces); other compound
// statements are returned unchanged.
func (t *galaASTTransformer) stripSynthesizedArmReturns(stmts []ast.Stmt) []ast.Stmt {
	return t.rewriteSynthesizedArmReturns(stmts, func(value ast.Expr) []ast.Stmt {
		if isValidGoExprStatement(value) {
			return []ast.Stmt{&ast.ExprStmt{X: value}}
		}
		// Drop entirely if not a valid expression statement; the value was
		// the only payload and is being discarded.
		return nil
	})
}

// rewriteSynthesizedArmReturns replaces each synthesized arm-tail `return X`
// in stmts (see markSynthesizedArmReturn) with replace(X), recursing through
// BlockStmt and IfStmt, the only structural nodes the match lowering
// produces. User-written returns and other statements are left as they are.
func (t *galaASTTransformer) rewriteSynthesizedArmReturns(stmts []ast.Stmt, replace func(value ast.Expr) []ast.Stmt) []ast.Stmt {
	out := make([]ast.Stmt, 0, len(stmts))
	for _, s := range stmts {
		switch n := s.(type) {
		case *ast.ReturnStmt:
			if len(n.Results) > 0 && t.isSynthesizedArmReturn(n) {
				out = append(out, replace(n.Results[0])...)
				continue
			}
			out = append(out, n)
		case *ast.BlockStmt:
			out = append(out, &ast.BlockStmt{List: t.rewriteSynthesizedArmReturns(n.List, replace)})
		case *ast.IfStmt:
			newIf := &ast.IfStmt{Init: n.Init, Cond: n.Cond}
			if n.Body != nil {
				newIf.Body = &ast.BlockStmt{List: t.rewriteSynthesizedArmReturns(n.Body.List, replace)}
			}
			if n.Else != nil {
				switch e := n.Else.(type) {
				case *ast.BlockStmt:
					newIf.Else = &ast.BlockStmt{List: t.rewriteSynthesizedArmReturns(e.List, replace)}
				case *ast.IfStmt:
					rewritten := t.rewriteSynthesizedArmReturns([]ast.Stmt{e}, replace)
					if len(rewritten) == 1 {
						newIf.Else = rewritten[0]
					} else {
						newIf.Else = &ast.BlockStmt{List: rewritten}
					}
				default:
					newIf.Else = n.Else
				}
			}
			out = append(out, newIf)
		default:
			out = append(out, s)
		}
	}
	return out
}

// containsBareReturn reports whether any statement in stmts (recursively) is a
// `return` with no results. It is used to detect "bare return" inside a branch
// of a match-as-value expression, which would generate invalid Go because the
// function that `return` leaves has a result.
//
// Only statements are traversed (blocks, if/else, loops, the top-level case
// body). Constructs that establish their own return scope (func literals,
// nested IIFEs) are NOT traversed, since a bare return inside a nested lambda
// exits that lambda, not the enclosing match IIFE.
func containsBareReturn(stmts []ast.Stmt) bool {
	for _, s := range stmts {
		if stmtContainsBareReturn(s) {
			return true
		}
	}
	return false
}

func stmtContainsBareReturn(stmt ast.Stmt) bool {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		return len(s.Results) == 0
	case *ast.BlockStmt:
		return containsBareReturn(s.List)
	case *ast.IfStmt:
		if s.Body != nil && containsBareReturn(s.Body.List) {
			return true
		}
		if s.Else != nil && stmtContainsBareReturn(s.Else) {
			return true
		}
		return false
	case *ast.ForStmt:
		return s.Body != nil && containsBareReturn(s.Body.List)
	case *ast.RangeStmt:
		return s.Body != nil && containsBareReturn(s.Body.List)
	case *ast.LabeledStmt:
		return stmtContainsBareReturn(s.Stmt)
	}
	return false
}

// validateNoBareReturnsInValueMatch rejects a match expression whose result is
// used as a value but whose case bodies contain a bare `return`, when the
// function that `return` leaves has a result: GALA-E0015.
//
// A match lowered to a function literal (hoisted false) emits Go like:
//
//	func() string { _subj := subject; ...; return /* no value */ }()
//
// which fails to compile with "not enough return values". The user intent is
// ambiguous between "exit the outer function" and "exit the match IIFE", so we
// reject it and point at explicit rewrites in docs/errors/GALA-E0015.md. In a
// match lowered as statements (hoisted, see hoisted_value.go) the `return`
// leaves the enclosing function, which fails the same way when that function
// returns a value.
//
// Called after case bodies have been transformed and the common result type
// has been inferred; no-ops when the result type is void/nil.
func (t *galaASTTransformer) validateNoBareReturnsInValueMatch(
	clauses []ast.Stmt,
	defaultBody []ast.Stmt,
	resultType transpiler.Type,
	hoisted bool,
	startLine, startCol int,
) error {
	hint := "the match is wrapped in a function that must return %s; in a function that returns nothing, initialize a `val` with the match first (a `return` in it then leaves the function)"
	if hoisted {
		resultType = t.returnSlot.typ
		hint = "the `return` leaves the enclosing function, which must return %s; give it a value (`return x`)"
	}
	if transpiler.IsUnusable(resultType) || resultType.IsVoid() {
		return nil
	}
	if !containsBareReturn(clauses) && !containsBareReturn(defaultBody) {
		return nil
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeBareReturnInValueMatch,
		startLine, startCol,
		"bare `return` inside a match branch whose result is used as a value",
		fmt.Sprintf(hint, resultType)+
			", restructure to early-exit before the match, or use combinators like .Recover / .GetOrElse. See docs/errors/GALA-E0015.md",
	)
}

// validateSealedVariantArity checks that each sealed-variant extractor pattern
// binds the same number of fields as the variant declares. Each argument of
// the pattern counts as one field whatever its shape: a binding, `_`, a
// literal, a nested constructor, or a parenthesized tuple pattern such as the
// `(n, s)` in `Some((n, s))`. The count comes from the parse tree, so commas
// inside nested patterns or string literals are never miscounted. Patterns
// that do not target a known sealed variant are skipped. The error points at
// the offending pattern.
func (t *galaASTTransformer) validateSealedVariantArity(matchedType transpiler.Type, patterns []patSrc) error {
	if transpiler.IsUnusable(matchedType) {
		return nil
	}
	meta := t.getTypeMeta(matchedType.BaseName())
	if meta == nil || !meta.IsSealed || len(meta.SealedVariants) == 0 {
		return nil
	}
	variantByName := make(map[string]*transpiler.SealedVariant, len(meta.SealedVariants))
	for i := range meta.SealedVariants {
		v := &meta.SealedVariants[i]
		variantByName[v.Name] = v
	}
	for _, pat := range patterns {
		if pat.kind() != patKindExpr {
			continue
		}
		for _, alt := range t.flatAlternatives(pat.expr()) {
			name, args, isCall := alt.callShape()
			if !isCall {
				continue
			}
			variant, ok := variantByName[name]
			if !ok {
				continue
			}
			args, err := t.normalizePatternArgs(name, args, matchedType)
			if err != nil {
				return err
			}
			got := len(args.list)
			want := len(variant.FieldNames)
			if got != want {
				line, col := alt.start()
				return galaerr.NewCodedSemanticError(
					galaerr.CodeVariantArityMismatch,
					line,
					col,
					fmt.Sprintf("sealed variant %q pattern binds %d field(s) but declares %d",
						name, got, want),
					"use `_` for unused fields",
				)
			}
		}
	}
	return nil
}

// inferMatchedTypeFromCases attempts to infer the sealed parent type from case pattern names.
// When the match subject type cannot be inferred from the expression itself, we look at the
// case patterns (e.g., Some/None → Option, Success/Failure → Try, Left/Right → Either)
// and resolve the parent sealed type from companion object metadata.
func (t *galaASTTransformer) inferMatchedTypeFromCases(caseClauses []caseSrc) transpiler.Type {
	for _, cc := range caseClauses {
		pat := cc.pattern()
		if !pat.ok() {
			continue
		}
		patternText := pat.text()
		if isWildcard(patternText) || t.isBindingPatternOf(patternText, nil) {
			continue
		}
		variantName := qualifiedVariantName(patternText)
		if variantName == "" {
			continue
		}

		// Look up the variant in companion objects to find the parent sealed
		// type; a qualified case (`yaml.AsIs()`) is its package's.
		companion := t.lookupCompanion(variantName)
		if companion == nil {
			continue
		}

		// Resolve the parent sealed type from companion metadata.
		// companion.TargetType may already include the package prefix (e.g., "std.Try"
		// from NamedType.BaseName()), so we must NOT blindly prepend companion.Package.
		meta := t.getTypeMeta(companion.TargetType)
		if meta == nil && companion.Package != "" {
			// Only add package prefix if TargetType doesn't already contain one
			if !strings.Contains(companion.TargetType, ".") {
				meta = t.getTypeMeta(companion.Package + "." + companion.TargetType)
			}
		}
		if meta == nil {
			// Last resort: strip any package prefix and try bare name
			base := companion.TargetType
			if idx := strings.LastIndex(base, "."); idx >= 0 {
				base = base[idx+1:]
			}
			meta = t.getTypeMeta(base)
		}
		if meta == nil || !meta.IsSealed {
			continue
		}

		// Build the type. For generic sealed types (Option[T], Try[T], Either[A,B]),
		// we use 'any' as the type parameter since we can't infer the concrete type
		// from the case patterns alone.
		var baseType transpiler.Type
		if companion.Package != "" {
			// Strip package prefix from TargetType if it already contains one
			// (e.g., "std.Try" -> "Try") to avoid double prefix "std.std.Try"
			typeName := companion.TargetType
			if strings.HasPrefix(typeName, companion.Package+".") {
				typeName = typeName[len(companion.Package)+1:]
			}
			baseType = transpiler.NamedType{Package: companion.Package, Name: typeName}
		} else {
			baseType = transpiler.BasicType{Name: companion.TargetType}
		}

		if len(meta.TypeParams) > 0 {
			params := make([]transpiler.Type, len(meta.TypeParams))
			for i := range meta.TypeParams {
				params[i] = transpiler.BasicType{Name: "any"}
			}
			return transpiler.GenericType{Base: baseType, Params: params}
		}
		return baseType
	}
	return nil
}

// lookupCompanion finds the companion object a case name means in this file.
//
// The analyzer files a named package's companion under its qualified key
// only, so a name resolves as every type name does (resolveTypeName), with
// one precedence for both: a bare name is the file's own package's case, then
// std's, then a dot import's in the import manager's order; a keyless
// package's (main, test) is found under its bare key. While a default written
// in another file is lowered, the dot imports are that file's in place of this
// file's (WithForeignQualifiers), as for every type name. A qualifier imported here
// (or by that file) is first resolved by import path to the key its
// package's metadata is recorded under, which an alias or a default's foreign
// qualifier does not spell; failing that, it resolves as a type name does.
func (t *galaASTTransformer) lookupCompanion(name string) *transpiler.CompanionObjectMetadata {
	if qualifier, bare := splitPackageQualifier(name); qualifier != "" && t.richAST != nil {
		if entry, ok := t.importManager.GetByAlias(qualifier); ok {
			if pkg := t.richAST.Packages[entry.Path]; pkg != "" {
				if c := t.companionOf(pkg, bare); c != nil {
					return c
				}
			}
		}
	}
	key, ok := t.resolveTypeName(name, func(k string) bool { return t.companionObjects[k] != nil })
	if !ok {
		return nil
	}
	return t.companionObjects[key]
}

// companionOf is package pkg's companion called name, keyed as the analyzer
// keys a package's declarations (ownFunctionKey): a package with no
// qualified key (none, main, test) by the bare name, which must then be that
// package's companion.
func (t *galaASTTransformer) companionOf(pkg, name string) *transpiler.CompanionObjectMetadata {
	key := ownFunctionKey(pkg, name)
	c := t.companionObjects[key]
	if c == nil || key == name && c.Package != pkg {
		return nil
	}
	return c
}

// companionBySuffix is the companion whose qualified key alone ends in
// "."+name, or nil when none or several do: a bare case type of a package
// this file names only qualified (`dep.MsgCmd` met as `MsgCmd`). One pass,
// and no guess between several.
func (t *galaASTTransformer) companionBySuffix(name string) *transpiler.CompanionObjectMetadata {
	var found *transpiler.CompanionObjectMetadata
	for key, c := range t.companionObjects {
		if strings.HasSuffix(key, "."+name) {
			if found != nil {
				return nil
			}
			found = c
		}
	}
	return found
}

// buildMatchBody chains case clauses into an if-else chain with default body,
// and applies void stripping or return fixup based on result type.
func (t *galaASTTransformer) buildMatchBody(clauses []ast.Stmt, defaultBody []ast.Stmt, resultType transpiler.Type) []ast.Stmt {
	body := chainMatchClauses(clauses, defaultBody)

	isVoid := resultType != nil && resultType.IsVoid()
	if isVoid {
		body = t.stripReturnStatements(body)
	} else if resultType != nil && !resultType.IsNil() && !resultType.IsAny() {
		t.fixupReturnStatements(body, resultType)
	}

	return body
}

// inferResultType infers the type of an expression used as a case clause result
func (t *galaASTTransformer) inferResultType(expr ast.Expr) transpiler.Type {
	// Check if this is a call to a known multi-return function (like fmt.Printf, fmt.Println)
	// These should be treated as void for match statement purposes. A call
	// converted to a Try (see go_results.go) is judged by the call itself.
	if callee := t.goCallee(expr); callee != nil {
		if sel, ok := callee.(*ast.SelectorExpr); ok {
			if pkgIdent, ok := sel.X.(*ast.Ident); ok {
				// Check specifically for known multi-return functions
				pkgName := pkgIdent.Name
				funcName := sel.Sel.Name
				if t.isKnownMultiReturnFunction(pkgName, funcName) {
					return transpiler.VoidType{}
				}
			}
		}
	}

	return t.getExprTypeNameManual(expr)
}

// isKnownMultiReturnFunction checks if a function is known to return multiple values.
// These functions are used for side effects and their return values shouldn't be used in match expressions.
func (t *galaASTTransformer) isKnownMultiReturnFunction(pkgName, funcName string) bool {
	// Resolve package alias
	resolvedPkg := pkgName
	if pkgName == fmtAlias {
		resolvedPkg = "fmt"
	} else if actual, ok := t.importManager.ResolveAlias(pkgName); ok {
		resolvedPkg = actual
	}

	// List of known functions that return multiple values (usually (int, error) or similar)
	switch resolvedPkg {
	case "fmt":
		switch funcName {
		case "Print", "Printf", "Println",
			"Fprint", "Fprintf", "Fprintln",
			"Scan", "Scanf", "Scanln",
			"Fscan", "Fscanf", "Fscanln",
			"Sscan", "Sscanf", "Sscanln":
			return true
		}
	case "log":
		switch funcName {
		case "Print", "Printf", "Println",
			"Fatal", "Fatalf", "Fatalln",
			"Panic", "Panicf", "Panicln":
			return true
		}
	case "io":
		switch funcName {
		case "Copy", "CopyN", "CopyBuffer",
			"ReadFull", "ReadAtLeast",
			"WriteString":
			return true
		}
	}

	return false
}

// inferCommonResultTypeAt checks that all result types are compatible and returns the common type.
// at, where the match is, is optional (the zero srcNode) and used for position info in error messages.
//
// discardValue is set when the match is in statement position — its value is
// discarded by the enclosing block, so the arms are pure side-effect dispatch
// and their result types need not unify. In that case the match lowers to a
// void IIFE (the result type is overwritten with VoidType by the caller), so a
// mismatch among arm types (e.g. one arm calling a string-returning method,
// another a bool-returning one) is not an error. Skipping the unification here
// is what lets `c match { case '"' => readString(); case 't' => readBool() }`
// stand as a statement.
func (t *galaASTTransformer) inferCommonResultTypeAt(types []transpiler.Type, patterns []string, at srcNode, discardValue bool) (transpiler.Type, error) {
	if len(types) == 0 {
		line, col := t.startOrLast(at)
		return nil, galaerr.NewSemanticErrorAt(line, col, "match expression has no case branches")
	}

	// Value-discarding (statement-position) match: arms are side-effect
	// dispatch, so they need not share a type. Caller forces the lowered IIFE
	// to void.
	if discardValue {
		return transpiler.VoidType{}, nil
	}

	// Check if all branches are void (side-effect only, like fmt.Printf calls)
	allVoid := true
	for _, typ := range types {
		if !typ.IsVoid() {
			allVoid = false
			break
		}
	}
	if allVoid {
		return transpiler.VoidType{}, nil
	}

	// Find the first non-nil, non-type-parameter, non-void type as reference
	var refType transpiler.Type
	var refPattern string
	for i, typ := range types {
		if typ != nil && !typ.IsNil() {
			// Skip type parameters (like A, B, T, U) - they're not concrete types
			typeName := typ.String()
			if t.isTypeParameter(typeName) {
				continue
			}
			// Skip void types when looking for reference
			if typ.IsVoid() {
				continue
			}
			refType = typ
			refPattern = patterns[i]
			break
		}
	}

	if refType == nil {
		// Check if all non-void types are NilType (complete inference failure) vs type parameters
		hasTypeParam := false
		allNilOrVoid := true
		for _, typ := range types {
			if typ != nil && !typ.IsNil() {
				if !typ.IsVoid() {
					allNilOrVoid = false
					if t.isTypeParameter(typ.String()) {
						hasTypeParam = true
					}
				}
			}
		}

		if allNilOrVoid && !hasTypeParam {
			// Complete inference failure — no branch could be typed. The
			// match's type is then the type of the slot it fills, if any (see
			// branchingResultType); never the enclosing function's result
			// type, which is the type of the result value only. With no slot
			// type either, it is a dispatch-style match used purely for side
			// effects (all arms call void functions, recurse, or are empty
			// `{}` blocks, with none producing a typed value), which the
			// caller lowers to a void IIFE.
			t.traceType(nil, transpiler.NilType{}, "match-result-untyped-arms")
			return transpiler.NilType{}, nil
		}
		// B3: when every typed arm names the *same* type parameter AND that parameter
		// is in scope of the currently-transforming function, return it
		// directly. Without the in-scope guard the IIFE would be emitted
		// with a return type Go cannot resolve (the type param is bound at
		// the matched value's type, not at this function's signature) — so
		// we fall through to `any` for the out-of-scope case.
		var sharedTypeParam transpiler.Type
		for _, typ := range types {
			if transpiler.IsUnusable(typ) {
				continue
			}
			if typ.IsVoid() {
				continue
			}
			name := typ.String()
			if !t.isTypeParameter(name) {
				sharedTypeParam = nil
				break
			}
			if sharedTypeParam == nil {
				sharedTypeParam = typ
			} else if sharedTypeParam.String() != name {
				sharedTypeParam = nil
				break
			}
		}
		// Only a parameter the enclosing declaration binds may become the
		// result type. isActiveTypeParam also accepts a callee's unbound
		// placeholder (e.g. inside a non-generic function whose body matches
		// on a generic type), which would emit a type-param Go signature for
		// a function that doesn't declare it.
		if sharedTypeParam != nil && t.activeTypeParams[sharedTypeParam.String()] {
			t.traceType(nil, sharedTypeParam, "match-result-fallback-to-shared-type-param")
			return sharedTypeParam, nil
		}
		t.warnInference("match expression defaulting to 'any' return type (all branches are type parameters)")
		return transpiler.BasicType{Name: "any"}, nil
	}

	// Check all types are compatible with the reference type
	for i, typ := range types {
		if typ == nil {
			line, col := t.startOrLast(at)
			return nil, galaerr.NewSemanticErrorAt(line, col, fmt.Sprintf("cannot infer result type for '%s'. Please add explicit type annotation", patterns[i]))
		}
		// VoidType is compatible with any type (for mixed match where some branches are void)
		if typ.IsVoid() {
			continue
		}
		// NilType means inference failed for this branch — treat as compatible
		// when at least one other branch has a concrete type. The Go compiler
		// will catch any real type mismatch downstream.
		if typ.IsNil() {
			continue
		}
		if transpiler.SameButMarkers(refType, typ) {
			refType = transpiler.UnionMarkers(refType, typ)
			continue
		}
		// Note: NilType (from nil literal) is allowed and checked in typesCompatible
		if t.typesCompatible(refType, typ) {
			continue
		}
		// Sealed widening: when the only mismatch is a sealed-CASE in one arm
		// vs. its sealed-PARENT in another (possibly nested in a tuple slot),
		// widen both arms to the common parent type and continue. This lets a
		// match arm produce a sealed CASE value (e.g. `MsgCmd[AppMsg]`) while
		// a sibling arm produces the parent (`Cmd[AppMsg]`) without forcing
		// the user to add `: Cmd[AppMsg]` annotations. The widened parent
		// becomes the new reference type so subsequent arms unify against it.
		if widened, ok := t.unifyWithSealedWidening(refType, typ); ok {
			refType = widened
			continue
		}
		msg := fmt.Sprintf("type mismatch in match expression: '%s' returns '%s' but '%s' returns '%s'. All branches must return the same type",
			refPattern, refType.String(), patterns[i], typ.String())
		return nil, t.semanticErrorAtNode(at, msg)
	}

	return refType, nil
}

// startOrLast is where at starts, or the last tracked position when at is no
// node or has no first token.
func (t *galaASTTransformer) startOrLast(at srcNode) (line, col int) {
	if at.node.Ok() {
		return at.start()
	}
	return t.lastLine, t.lastCol
}

// unifyWithSealedWidening attempts to unify two match arm result types by
// widening sealed-variant CASE positions to their declared sealed PARENT
// when the sibling arm carries the parent in the same position. Returns
// (widenedType, true) on success and (nil, false) when no widening can
// reconcile the two types.
//
// Handles three shapes:
//
//  1. Direct case ↔ parent: `MsgCmd[AppMsg]` and `Cmd[AppMsg]` widen to
//     `Cmd[AppMsg]`.
//  2. Generic container with mismatching params, where exactly one slot
//     differs and that slot is a sealed-case-vs-parent: `Tuple[A, MsgCmd[X]]`
//     and `Tuple[A, Cmd[X]]` widen to `Tuple[A, Cmd[X]]`.
//  3. Recursive descent for nested generics (e.g. `Array[Tuple[A, Cmd[X]]]`)
//     by reusing this helper on each parameter slot.
//
// The widening direction is fixed: when one operand is the case and the
// other is the parent, the parent wins. This mirrors the value semantics —
// every CASE value is a value of the PARENT type via the case's Apply
// method — so widening never loses information at the Go-level.
func (t *galaASTTransformer) unifyWithSealedWidening(a, b transpiler.Type) (transpiler.Type, bool) {
	if a == nil || b == nil {
		return nil, false
	}
	if t.typesCompatible(a, b) {
		return a, true
	}
	// Direct sealed case → parent widening (in either direction).
	if parent := t.sealedCaseParent(a); parent != nil && t.typesCompatible(parent, b) {
		return b, true
	}
	if parent := t.sealedCaseParent(b); parent != nil && t.typesCompatible(parent, a) {
		return a, true
	}
	// Same generic base, recurse into params. This covers the tuple-slot
	// case from the bug report: Tuple[A, MsgCmd[X]] vs Tuple[A, Cmd[X]].
	gen1, ok1 := a.(transpiler.GenericType)
	gen2, ok2 := b.(transpiler.GenericType)
	if !ok1 || !ok2 {
		return nil, false
	}
	if gen1.Base.String() != gen2.Base.String() && !t.typesCompatible(gen1.Base, gen2.Base) {
		return nil, false
	}
	if len(gen1.Params) != len(gen2.Params) {
		return nil, false
	}
	mergedParams := make([]transpiler.Type, len(gen1.Params))
	for i := range gen1.Params {
		merged, ok := t.unifyWithSealedWidening(gen1.Params[i], gen2.Params[i])
		if !ok {
			return nil, false
		}
		mergedParams[i] = merged
	}
	return transpiler.GenericType{Base: gen1.Base, Params: mergedParams}, true
}

// typesCompatible checks if two types are compatible (same type, both any, or type parameter with any)
func (t *galaASTTransformer) typesCompatible(t1, t2 transpiler.Type) bool {
	if t1 == nil || t2 == nil {
		return false
	}

	// NilType (from nil literal) is compatible with any type
	if t1.IsNil() || t2.IsNil() {
		return true
	}

	// Types are compatible if they have the same string representation
	if t1.String() == t2.String() || transpiler.SameButMarkers(t1, t2) {
		return true
	}

	// Check qualified vs unqualified equivalence: "Response" should match "server.Response"
	// when server is dot-imported, is the current package, or is a known imported package.
	// Type alias resolution can produce qualified names from any of these sources.
	s1, s2 := t1.String(), t2.String()
	if strings.Contains(s2, ".") && !strings.Contains(s1, ".") {
		// s2 is qualified (pkg.Type), s1 is bare (Type)
		dotIdx := strings.Index(s2, ".")
		pkg := s2[:dotIdx]
		bareName := s2[dotIdx+1:]
		if bareName == s1 {
			if t.importManager.IsDotImported(pkg) || pkg == t.packageName || t.importManager.IsPackage(pkg) {
				return true
			}
		}
	}
	if strings.Contains(s1, ".") && !strings.Contains(s2, ".") {
		// s1 is qualified (pkg.Type), s2 is bare (Type)
		dotIdx := strings.Index(s1, ".")
		pkg := s1[:dotIdx]
		bareName := s1[dotIdx+1:]
		if bareName == s2 {
			if t.importManager.IsDotImported(pkg) || pkg == t.packageName || t.importManager.IsPackage(pkg) {
				return true
			}
		}
	}

	// any is compatible with everything
	if t1.IsAny() || t2.IsAny() {
		return true
	}

	// Type parameters (like T, U, std.T, std.U) are compatible with any
	if t.isTypeParameter(t1.String()) || t.isTypeParameter(t2.String()) {
		return true
	}

	// Check generic types with same base but different parameters
	// e.g., Option[T] is compatible with Option[any] if T is a type parameter
	gen1, ok1 := t1.(transpiler.GenericType)
	gen2, ok2 := t2.(transpiler.GenericType)
	if ok1 && ok2 {
		// Same base type? Use typesCompatible for base to handle qualified vs unqualified names.
		basesMatch := gen1.Base.String() == gen2.Base.String() || t.typesCompatible(gen1.Base, gen2.Base)
		if basesMatch && len(gen1.Params) == len(gen2.Params) {
			allParamsCompatible := true
			for i := range gen1.Params {
				if !t.typesCompatible(gen1.Params[i], gen2.Params[i]) {
					allParamsCompatible = false
					break
				}
			}
			if allParamsCompatible {
				return true
			}
		}
	}

	return false
}

// isTypeParameter checks if a type name represents a type parameter (like T, U, std.T).
// Delegates to isActiveTypeParam for consistent type parameter detection.
func (t *galaASTTransformer) isTypeParameter(typeName string) bool {
	return t.isActiveTypeParam(typeName)
}

// isSimpleIdentifier checks if a string is a simple identifier (not underscore, not complex)
func (t *galaASTTransformer) isSimpleIdentifier(s string) bool {
	if s == "_" || s == "" {
		return false
	}
	// The literal keywords `true`, `false`, and `nil` lex as the `literal`
	// grammar rule, not `identifier`. In a constructor sub-pattern like
	// `case Cat(name, true)` they must be matched as literal-equality
	// conditions, never bound as variables — otherwise the extractor path
	// would create a binding named `true`/`false`/`nil` and later reject it
	// as an unused variable.
	if s == "true" || s == "false" || s == "nil" {
		return false
	}
	// Simple identifiers start with a letter and contain only letters, digits, or underscores
	for i, c := range s {
		if i == 0 {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_') {
				return false
			}
		} else {
			if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_') {
				return false
			}
		}
	}
	// Exclude patterns that contain parentheses, brackets, or colons (complex patterns)
	for _, c := range s {
		if c == '(' || c == ')' || c == '[' || c == ']' || c == ':' {
			return false
		}
	}
	return true
}

// extractUserPatternVarNames walks pattern bindings AST and collects user-defined variable names.
// It skips internal temp vars (_tmp_* prefix) and blank identifiers (_).
func (t *galaASTTransformer) extractUserPatternVarNames(bindings []ast.Stmt) []string {
	var names []string
	for _, stmt := range bindings {
		t.extractUserVarsFromStmt(stmt, &names)
	}
	return names
}

func (t *galaASTTransformer) extractUserVarsFromStmt(stmt ast.Stmt, names *[]string) {
	addName := func(name string) {
		if name != "_" && !t.isTransformerTemp(name) {
			*names = append(*names, name)
		}
	}
	switch s := stmt.(type) {
	case *ast.AssignStmt:
		if s.Tok == token.DEFINE {
			for _, lhs := range s.Lhs {
				if ident, ok := lhs.(*ast.Ident); ok {
					addName(ident.Name)
				}
			}
		}
	case *ast.DeclStmt:
		// A binding declared before a guard and assigned inside it (a
		// sequence element, a rest binding, a sub-pattern hoisted out of an
		// extractor's guard) is a `var`, not a `:=`.
		if gen, ok := s.Decl.(*ast.GenDecl); ok && gen.Tok == token.VAR {
			for _, spec := range gen.Specs {
				if vs, ok := spec.(*ast.ValueSpec); ok {
					for _, n := range vs.Names {
						addName(n.Name)
					}
				}
			}
		}
	case *ast.BlockStmt:
		for _, inner := range s.List {
			t.extractUserVarsFromStmt(inner, names)
		}
	case *ast.IfStmt:
		// Walk the body (guarded assignments may define vars inside if blocks)
		if s.Body != nil {
			for _, inner := range s.Body.List {
				t.extractUserVarsFromStmt(inner, names)
			}
		}
	}
}

// collectReferencedIdents walks Go AST nodes and collects all referenced identifier names.
//
// A match or if-expression lowered as statements is still a placeholder in
// nodes (see hoistedResult); the names its statements reference count too.
func (t *galaASTTransformer) collectReferencedIdents(nodes []ast.Node) map[string]bool {
	refs := make(map[string]bool)
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		if ident, ok := n.(*ast.Ident); ok {
			refs[ident.Name] = true
			if hv, ok := t.hoisted[ident]; ok {
				for _, s := range hv.stmts {
					ast.Inspect(s, visit)
				}
			}
		}
		return true
	}
	for _, node := range nodes {
		if node != nil {
			ast.Inspect(node, visit)
		}
	}
	return refs
}

// lowerCaseGuard is the lowered guard of cc, `case p if guard`, and nil when
// cc has none. A guard whose type is known and is not a bool is GALA-E0089:
// joined to the pattern's test with &&, it would fail in go build. A guard of
// a defined bool type is converted to bool. A guard whose type inference
// cannot tell, or reads as any, is left to Go: an inferred any is also what
// inference falls back to, so it does not show the guard is not a bool.
func (t *galaASTTransformer) lowerCaseGuard(cc caseSrc) (ast.Expr, error) {
	g := cc.guard()
	if !g.ok() {
		return nil, nil
	}
	expr, err := t.lowerExpr(g)
	if err != nil {
		return nil, err
	}
	typ := t.probeExprType(expr)
	if transpiler.IsUnusableOrAny(typ) {
		return expr, nil
	}
	if t.isBoolValued(typ) {
		if b, plain := typ.(transpiler.BasicType); !plain || b.Name != "bool" {
			// Go joins a defined bool type only to an untyped test with &&;
			// an extractor's or a variant's test is a typed bool.
			expr = &ast.CallExpr{Fun: ast.NewIdent("bool"), Args: []ast.Expr{expr}}
		}
		return expr, nil
	}
	at := g.at().rng()
	return nil, spanErrorAt(galaerr.CodeNonBoolGuard, at, at,
		fmt.Sprintf("case guard `%s` has type %s, not bool", oneLine(g.text()), t.sourceTypeName(typ)),
		"a guard must be a bool condition, such as a comparison")
}

// isBoolValued reports whether typ is bool at the bottom: bool itself, an
// alias of it, a Go type defined over it, or an opaque type over one of them
// (an opaque type cannot be declared over another).
func (t *galaASTTransformer) isBoolValued(typ transpiler.Type) bool {
	_, kind, via := t.resolveScalar(typ)
	if via != nil {
		_, kind, _ = t.resolveScalar(t.underlyingType(via))
	}
	return kind == scalarBool
}

// joinGuard is cond && guard, or cond when there is no guard.
func joinGuard(cond, guard ast.Expr) ast.Expr {
	if guard == nil {
		return cond
	}
	return &ast.BinaryExpr{X: cond, Op: token.LAND, Y: guard}
}

// transformCaseClauseWithType transforms a case clause and returns its result
// type, and where the arm finishes without a value (the zero srcNode when it
// yields one or leaves; see yieldsNoValue). armSlot is the slot the match fills (see
// transformCaseBodyStmt).
func (t *galaASTTransformer) transformCaseClauseWithType(cc caseSrc, paramName string, matchedType transpiler.Type, armSlot slot) (ast.Stmt, transpiler.Type, srcNode, error) {
	t.pushScope()
	defer t.popScope()
	t.currentScope.caseArm = true

	cond, bindings, err := t.transformPatternWithType(cc.pattern(), ast.NewIdent(paramName), matchedType)
	if err != nil {
		return nil, nil, srcNode{}, err
	}

	// The guard is kept apart, for the unused-binding check below and to bind
	// the pattern variables it reads (see scopeArmBindings).
	guardExpr, err := t.lowerCaseGuard(cc)
	if err != nil {
		return nil, nil, srcNode{}, err
	}

	var body []ast.Stmt
	var resultType transpiler.Type
	var noValue srcNode

	if block := cc.bodyBlock(); block.ok() {
		// The case body's block last expression becomes the arm's value, so
		// it is value-consumed (not statement-position).
		b, err := t.lowerValueBlock(block, armSlot)
		if err != nil {
			return nil, nil, srcNode{}, err
		}
		body = b.List
		noValue = t.noValueArmAt(block, body)
		// In GALA, a block used as an expression returns its last expression.
		// Convert the last expression statement to a return statement.
		if len(body) > 0 {
			lastStmt := body[len(body)-1]
			if lastStmt != nil {
				if exprStmt, ok := lastStmt.(*ast.ExprStmt); ok {
					// B8: classify and lower via the unified helper.
					stmt, typ := t.lowerMatchArmTailExpr(exprStmt.X)
					body[len(body)-1] = stmt
					resultType = typ
				} else if ret, ok := lastStmt.(*ast.ReturnStmt); ok && len(ret.Results) > 0 && armSlot.hoist == "" {
					// In a match lowered to a function literal, a `return`
					// yields the arm's value; in one lowered as statements it
					// leaves the function, and the arm has no value.
					resultType = t.inferResultType(ret.Results[0])
				} else if ifStmt, ok := lastStmt.(*ast.IfStmt); ok {
					// A trailing if/else is the arm's value too, carried by its
					// branches. Every branch yields the same type, so the first
					// one gives the arm's result type.
					if promoted, ok := t.promoteIfBranchValues(ifStmt, t.armReturn); ok {
						body[len(body)-1] = promoted
						if result := t.armBranchResult(promoted, armSlot); result != nil {
							resultType = t.inferResultType(result)
						}
					}
				}
			}
		}
		// If resultType is still nil, this is a void (side-effect) branch:
		// either empty block `{}` or last statement is an assignment/loop
		if resultType == nil {
			resultType = transpiler.VoidType{}
		}
	} else if stmt, ok := cc.bodyStmt(); ok {
		bodyStmts, bodyType, err := t.transformCaseBodyStmt(stmt, armSlot)
		if err != nil {
			return nil, nil, srcNode{}, err
		}
		body = bodyStmts
		resultType = bodyType
		if t.yieldsNoValue(body) {
			noValue = stmt.at
		}
	}

	// Check for unused pattern variables: user vars that appear in bindings but
	// are not referenced in the body or guard expression.
	userVars := t.extractUserPatternVarNames(bindings)
	if len(userVars) > 0 {
		// Collect identifiers referenced in body and guard
		var nodesToCheck []ast.Node
		for _, s := range body {
			nodesToCheck = append(nodesToCheck, s)
		}
		if guardExpr != nil {
			nodesToCheck = append(nodesToCheck, guardExpr)
		}
		refs := t.collectReferencedIdents(nodesToCheck)

		for _, varName := range userVars {
			if !refs[varName] {
				line, col := cc.at().start()
				return nil, nil, srcNode{}, galaerr.NewSemanticErrorAt(line, col,
					fmt.Sprintf("unused variable '%s' in match branch — use '_' to discard this value", varName))
			}
		}
	}

	return t.scopeArmBindings(cond, bindings, userVars, guardExpr, body), resultType, noValue, nil
}

// matchArm is one lowered case clause of a match: a regular arm's clause, or
// the default arm's body. hasResult reports whether the arm contributes
// resultType to the match's result type. noValue is where the arm finishes
// without a value (see yieldsNoValue), the zero srcNode when it yields one or
// leaves.
type matchArm struct {
	clause      ast.Stmt
	defaultBody []ast.Stmt
	resultType  transpiler.Type
	hasResult   bool
	noValue     srcNode
}

// checkMixedArmValues rejects a match whose value is used where one arm yields
// a value and another finishes without one (an empty block, a trailing
// declaration, assignment or void call). The match would then have no value on
// that arm's path. An arm that leaves (a `return`, `break` or diverging call)
// needs no value, and a match none of whose arms yields one is left to the
// lowering of a void match.
func (t *galaASTTransformer) checkMixedArmValues(arms []matchArm) error {
	var noValue srcNode
	valueSeen := false
	for _, arm := range arms {
		switch {
		case arm.noValue.ok():
			if !noValue.ok() {
				noValue = arm.noValue
			}
		case arm.resultType != nil && !arm.resultType.IsVoid() && !arm.resultType.IsNil():
			valueSeen = true
		}
	}
	if valueSeen && noValue.ok() {
		return t.semanticErrorAtNode(noValue,
			"this arm of the `match` produces no value, but another arm does; end every arm in a value, since the match's value is used")
	}
	return nil
}

// lowerDefaultMatchArm lowers the default arm of a match (a wildcard, or the
// catch-all binding pattern, binds) against armSlot. Its body's trailing value, or
// the value its trailing if/else carries, is the arm's value.
func (t *galaASTTransformer) lowerDefaultMatchArm(cc caseSrc, paramName string, matchedType transpiler.Type, binds bool, armSlot slot) (matchArm, error) {
	var arm matchArm
	// For binding patterns, register the variable and add assignment
	var bindingStmts []ast.Stmt
	if binds {
		patternText := cc.pattern().text()
		t.currentScope.vals[patternText] = false
		if matchedType != nil && !matchedType.IsNil() {
			t.currentScope.valTypes[patternText] = matchedType
		}
		bindingStmts = append(bindingStmts, &ast.AssignStmt{
			Lhs: []ast.Expr{ast.NewIdent(patternText)},
			Tok: token.DEFINE,
			Rhs: []ast.Expr{ast.NewIdent(paramName)},
		})
	}

	if block := cc.bodyBlock(); block.ok() {
		// The default arm's block-body last expression becomes the
		// arm's value, so it is value-consumed.
		b, err := t.lowerValueBlock(block, armSlot)
		if err != nil {
			return matchArm{}, err
		}
		arm.defaultBody = append(bindingStmts, b.List...)
		arm.noValue = t.noValueArmAt(block, b.List)
		if len(b.List) > 0 {
			last := len(arm.defaultBody) - 1
			switch lastStmt := b.List[len(b.List)-1].(type) {
			case *ast.ReturnStmt:
				// See transformCaseClauseWithType.
				if len(lastStmt.Results) > 0 && armSlot.hoist == "" {
					arm.resultType, arm.hasResult = t.inferResultType(lastStmt.Results[0]), true
				}
			case *ast.ExprStmt:
				// Block's last expression statement becomes the return value
				arm.defaultBody[last] = t.markSynthesizedArmReturn(&ast.ReturnStmt{Results: []ast.Expr{lastStmt.X}})
				arm.resultType, arm.hasResult = t.inferResultType(lastStmt.X), true
			case *ast.IfStmt:
				// A trailing if/else is the arm's value too, carried by
				// its branches. Every branch yields the same type, so
				// the first one gives the arm's result type.
				if promoted, ok := t.promoteIfBranchValues(lastStmt, t.armReturn); ok {
					arm.defaultBody[last] = promoted
					if result := t.armBranchResult(promoted, armSlot); result != nil {
						arm.resultType, arm.hasResult = t.inferResultType(result), true
					}
				}
			}
		}
	} else if stmt, ok := cc.bodyStmt(); ok {
		bodyStmts, bodyType, err := t.transformCaseBodyStmt(stmt, armSlot)
		if err != nil {
			return matchArm{}, err
		}
		arm.defaultBody = append(bindingStmts, bodyStmts...)
		arm.resultType, arm.hasResult = bodyType, true
		if t.yieldsNoValue(bodyStmts) {
			arm.noValue = stmt.at
		}
	}
	// A binding the body never reads is an error, as in any other arm (see
	// transformCaseClauseWithType); Go would reject the unused variable.
	if binds && len(bindingStmts) > 0 && len(arm.defaultBody) >= len(bindingStmts) {
		name := cc.pattern().text()
		nodes := make([]ast.Node, 0, len(arm.defaultBody))
		for _, s := range arm.defaultBody[len(bindingStmts):] {
			nodes = append(nodes, s)
		}
		if !t.collectReferencedIdents(nodes)[name] {
			line, col := cc.at().start()
			return matchArm{}, galaerr.NewSemanticErrorAt(line, col,
				fmt.Sprintf("unused variable '%s' in match branch — use '_' to discard this value", name))
		}
	}
	return arm, nil
}

// lowerBranches lowers the n branches of a match or if-expression filling slot
// s: lower(i, s) lowers branch i against s, records it, and returns its value
// type (nil when it has none).
//
// siblingTyped is set for a construct whose value is used but whose slot has
// no type. Its type is then the one its branches unify to, and a branch that
// cannot be typed on its own takes it from its siblings: a bare `None()` arm
// next to `Some(v)` is `None[T]`, and `Phantom()` next to `Phantom[int]()` is
// `Phantom[int]`. A branch whose construction or generic call has no type
// argument fails its first lowering (isUninferredTypeArgError) and is lowered
// again against the type the other branches unify to, in either order. When
// they unify to no settled type, the first such error is reported; when the
// construction still has no type argument against it (it is not the branch's
// value, as in `val d = None()` inside the branch), so is that error. Any
// other error is reported as it is.
func (t *galaASTTransformer) lowerBranches(n int, s slot, siblingTyped bool, lower func(i int, s slot) (transpiler.Type, error)) error {
	var types []transpiler.Type
	var retry []int
	var firstErr error
	for i := range n {
		typ, err := lower(i, s)
		switch {
		case err != nil && siblingTyped && isUninferredTypeArgError(err):
			retry = append(retry, i)
			if firstErr == nil {
				firstErr = err
			}
		case err != nil:
			return err
		case typ != nil:
			types = append(types, typ)
		}
	}
	if len(retry) == 0 {
		return nil
	}
	common := t.siblingsType(types)
	if common == nil {
		return firstErr
	}
	// A construct lowered as statements (s.hoist) keeps doing so; its
	// `return`s leave the enclosing function, so they keep its slot.
	retrySlot := typedSlot(common)
	retrySlot.hoist, retrySlot.goResults = s.hoist, s.goResults
	for _, i := range retry {
		restore := func() {}
		if s.hoist == "" {
			restore = t.enterReturnSlot(returnSlot{typ: common})
		}
		_, err := lower(i, retrySlot)
		restore()
		if err != nil {
			return err
		}
	}
	return nil
}

// isUninferredTypeArgError reports whether err says a type argument has no
// source: GALA-E0018 (a sealed variant constructor) or GALA-E0067 (a generic
// struct, companion Apply or generic function call) found none in its
// arguments or the slot it fills. Another slot can still give it one — unless
// an argument's own type is unknown (the GALA-E0067 that carries a hint, see
// uninferredCallTypeArgError), which no slot fixes.
func isUninferredTypeArgError(err error) bool {
	var se *galaerr.SemanticError
	if !errors.As(err, &se) {
		return false
	}
	return se.Code == galaerr.CodeSealedVariantUninferred || se.Code == galaerr.CodeUninferredTypeArgument && se.Hint == ""
}

// siblingsType is the settled type the value types of a construct's typed
// branches unify to, or nil.
func (t *galaASTTransformer) siblingsType(types []transpiler.Type) transpiler.Type {
	if len(types) == 0 {
		return nil
	}
	common, err := t.inferCommonResultTypeAt(types, make([]string, len(types)), srcNode{}, false)
	if err != nil || transpiler.IsUnusable(common) || !t.isSettledType(common) {
		return nil
	}
	return common
}

// transformCaseBodyStmt transforms a simpleStatement case body.
// Returns (stmts, resultType, error) where stmts are the Go statements for the body,
// and resultType is the type (VoidType for assignments/incDec, or the expression type).
// armSlot is the slot the match fills (zero when none); an
// expression body is lowered against it (see lowerAgainst).
func (t *galaASTTransformer) transformCaseBodyStmt(s simpleSrc, armSlot slot) ([]ast.Stmt, transpiler.Type, error) {
	if e := s.exprSrc(); e.ok() {
		// `case x => break` runs loop control; the arm has no value.
		if bs, ok := t.lowerLoopControl(e); ok {
			return []ast.Stmt{bs}, transpiler.VoidType{}, nil
		}
		// In a statement match the arm's value is discarded, so its body is a
		// statement, exactly like the tail of a braced arm: a nested match or
		// if-expression runs as a statement (its own arms may hold loop
		// control), and a plain value is evaluated but not used.
		// Either way the arm's statement sits on its own Go line below the
		// arm's test, so it is led by the expression's own marker.
		if armSlot.discarded {
			stmt, err := t.lowerExprStatement(e, functionDiscardHint)
			if err != nil {
				return nil, nil, err
			}
			return t.markExprStmts(e, stmt), transpiler.VoidType{}, nil
		}
		// Otherwise the body is the arm's value: wrap it in a return.
		if err := t.checkForbiddenStatementKeywordSrc(e); err != nil {
			return nil, nil, err
		}
		expr, err := t.lowerResultAgainst(e, armSlot, true)
		if err != nil {
			return nil, nil, err
		}
		// B8: route through the unified value-vs-no-return classifier so
		// every match-arm-tail decision agrees.
		stmt, typ := t.lowerMatchArmTailExpr(expr)
		return t.markExprStmts(e, stmt), typ, nil
	}
	// Otherwise it's a side-effect statement (assignment, incDec, shortVarDecl)
	stmt, err := t.lowerSimpleStatement(s, false)
	if err != nil {
		return nil, nil, err
	}
	return []ast.Stmt{stmt}, transpiler.VoidType{}, nil
}

// Pattern transformation functions moved to patterns.go
