package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
)

// Source-mapped line directives
// -----------------------------
// GALA transpiles to Go, so a runtime panic or stack trace defaults to reporting
// positions in the generated Go rather than the GALA source the developer wrote.
// To restore GALA positions, the transformer stamps each emitted statement and
// top-level declaration with a marker node encoding its originating GALA line;
// after code generation, a text pass (transpiler.insertLineDirectives) rewrites
// those markers into Go `//line <file>:<n>` directives.
//
// The marker route is used because synthetic Go AST nodes are position-less
// (token.NoPos) — the same reason //go:embed pragmas are injected as a text pass
// (see transpiler.insertEmbedDirectives). Markers survive gofmt re-parsing and
// are rewritten to column-0 `//line` directives, which the Go compiler honors.
//
// Granularity: a marker goes before
//   - each statement in a block (walkBlock),
//   - the body of a Go function whose source is an expression: an
//     expression-bodied function or method, an expression or placeholder
//     lambda, an argument lifted into a thunk (exprFuncBody),
//   - the statement holding each expression branch of an if-expression and
//     each expression arm of a match (exprMark, markExprStmts), an `else if`
//     of a discarded if-expression included,
//   - the lowered match or if-expression itself: the `if` of an
//     if-expression, the subject binding of a match (startMark), inside the
//     function literal or block it lowers to,
//   - the body and each expression branch of a self-tail-call loop (tco.go),
//   - each top-level declaration.
// A directive maps the first physical Go line of the statement's generated
// code back to its GALA line. A match or if-expression lowered to a function
// literal whose value is used also ends that literal's body in the marker of
// the line it ends on (endBranchingCalls), so the code after the call, in the
// same Go statement, counts on from the GALA line it is on.
//
// Precision:
//   - Exact for a GALA statement, branch or arm that lowers to a single Go
//     statement (one physical line, or a multi-line expression whose panic
//     originates on its first line): the panic reports the GALA line.
//   - Exact for the condition of an if-expression, the subject of a match,
//     and the code after one in its statement, when the code after it is on
//     the line it ends on.
//   - Approximate for a GALA statement that expands to MULTIPLE Go statements
//     (e.g. `use x = acquire` → `x := acquire` plus `defer x.Close()`): only the
//     first Go line carries the directive, so later Go lines auto-increment and
//     attribute to the following GALA source line.
//   - Approximate for the generated lines of a match that no marker leads:
//     the tests of its arms and a `bind` chain's plumbing count on from the
//     marker above them, so a panic there reports a line near, not
//     necessarily at, the GALA code.
//   - Exact after a lambda when the construct holding it (a statement the
//     next one of its block follows, a function or top-level declaration,
//     an enclosing lambda, or an if-expression's condition) ends on the
//     line the lambda ends on, and every function literal around it ends in
//     a marker too: its body ends in the marker of that line (lambdaTailLine,
//     endBranchingCalls). Elsewhere (a block's last statement, one an `also`
//     or `bind` follows, a match arm, an if-expression branch, an if
//     statement's condition, a `bind`, `also` or `use`, a parameter's
//     default, a named argument, a partial function, a for header, a string
//     interpolation, a thunk an argument is lifted into) Go counts on as
//     before. A default argument a call fills in after a lambda written over
//     several lines reports the call's last line.
//   - Approximate after a lambda when the code after it runs onto later
//     lines: Go puts that code on one line, which counts on from the marker
//     in the lambda's body.
//   - Approximate after a thunk an argument is lifted into: the marker in its
//     body resets Go's line counter in the middle of the enclosing
//     statement, so the Go lines of that statement after the func literal
//     count on from the argument's line.
//
// These approximations are accepted limitations of this slice.

// emitLineMarkers reports whether source-mapped `//line` directives should be
// emitted. They require a known source file to point at; when transpiling an
// anonymous snippet (empty filePath, e.g. LSP completion) there is no source map
// to build, so markers are suppressed. They are also suppressed inside a default
// value declared in another file, whose line numbers are not this file's.
func (t *galaASTTransformer) emitLineMarkers() bool {
	return t.filePath != "" && (t.loweringDefault == nil || !t.loweringDefault.foreign)
}

// lineMarkerStmt builds the statement-position marker for a 1-based GALA line: a
// bare identifier expression statement (`__gala_line_<n>`). insertLineDirectives
// rewrites it into a `//line` directive. It is always emitted immediately before
// the statement it annotates and is never the trailing statement of a block
// while the file is lowered, so downstream trailing-expression-to-return
// promotion never wraps it; only endBranchingCalls, which runs once the file
// is complete, ends a block in one.
func lineMarkerStmt(line int) ast.Stmt {
	return &ast.ExprStmt{X: ast.NewIdent(transpiler.LineMarkerName(line))}
}

// lineMarkerDecl builds the top-level marker for a 1-based GALA line
// (`var __gala_line_<n> int`). A bare identifier statement is not valid at file
// scope, so top-level markers use a var declaration; insertLineDirectives
// rewrites it (dropping gofmt's separating blank line) into a `//line` directive.
func lineMarkerDecl(line int) *ast.GenDecl {
	return &ast.GenDecl{
		Tok: token.VAR,
		Specs: []ast.Spec{
			&ast.ValueSpec{
				Names: []*ast.Ident{ast.NewIdent(transpiler.LineMarkerName(line))},
				Type:  ast.NewIdent("int"),
			},
		},
	}
}

// checkReservedName rejects a user GALA identifier that intrudes on the reserved
// `__gala_line_` marker namespace. Such a name (e.g. a top-level
// `var __gala_line_7 int`) is byte-for-byte identical to a source-map marker, so
// the post-generation //line rewrite could not tell it apart and would silently
// delete the user's declaration. Rejecting it up front — with the offending
// identifier's position — turns a silent miscompile into a clear error. at is
// the identifier being declared.
func (t *galaASTTransformer) checkReservedName(name string, at srcNode) error {
	if strings.HasPrefix(name, transpiler.LineMarkerPrefix) {
		return t.semanticErrorIn(at.rng(), fmt.Sprintf(
			"identifier %q uses the reserved %q prefix (reserved for transpiler-internal source-map markers); rename it",
			name, transpiler.LineMarkerPrefix))
	}
	return nil
}

// exprFuncBody is body, a Go block holding the lowering of the expression e,
// led by the line marker of e (markExprStmts). Such a block is the body of a
// Go function whose GALA source is an expression: an expression-bodied
// function or method (`= expr`), an expression lambda (`=> expr`), a
// placeholder lambda (`f(_ + 1)`) or an argument lifted into a thunk
// (`Try(expr)`). A block body marks each of its statements (walkBlock), but an
// expression body has no statement of its own to mark: without this marker
// the Go statement it lowers to sits on the line after the enclosing
// directive, so Go reports a panic in it one GALA line late.
//
// The marker sits directly above the statement holding the expression, below
// the nil checks of Ptr parameters (withPtrEntryChecks), which a function
// gets after this call. A body whose value is spread over Go's results is
// not marked here: returnGoResults takes the marker (and a lambda's checks)
// and puts it right above the statement that holds the value, inside the
// spread's thunk when there is one (see finishLambda, lowerFuncDecl and,
// for an argument lifted into a thunk, goResultsThunk).
//
// A zero e (a block lambda's expression) leaves body as it is.
func (t *galaASTTransformer) exprFuncBody(e exprSrc, body *ast.BlockStmt) *ast.BlockStmt {
	if body == nil || len(body.List) == 0 {
		return body
	}
	mark := t.exprMark(e)
	if mark == nil {
		return body
	}
	return prependStmts(body, mark)
}

// markExprStmts is stmts, the lowering of the expression e, led by the line
// marker of e (exprMark). Expression arms of a match and expression branches
// of a discarded if-expression mark their statements with it, and the
// self-tail-call loop its body and branches (tco.go).
func (t *galaASTTransformer) markExprStmts(e exprSrc, stmts ...ast.Stmt) []ast.Stmt {
	return markedStmts(t.exprMark(e), stmts...)
}

// markedStmts is stmts led by mark, in a new slice; stmts as they are when
// there is no marker or no statement, so a marker never ends a block.
func markedStmts(mark ast.Stmt, stmts ...ast.Stmt) []ast.Stmt {
	if mark == nil || len(stmts) == 0 {
		return stmts
	}
	return append(append(make([]ast.Stmt, 0, len(stmts)+1), mark), stmts...)
}

// exprMark is the line marker of the expression e, or nil when markers are
// off or e is zero. An if-expression branch that is an expression carries it
// as its mark (lowerIfExprBranchValue), which withValue puts right above the
// statement that returns, stores or runs the branch's value.
func (t *galaASTTransformer) exprMark(e exprSrc) ast.Stmt {
	if !e.ok() {
		return nil
	}
	return t.startMark(e.at())
}

// startMark is the line marker of the line at starts on, or nil when markers
// are off.
func (t *galaASTTransformer) startMark(at srcNode) ast.Stmt {
	if !t.emitLineMarkers() {
		return nil
	}
	line, _ := at.start()
	return lineMarkerStmt(line)
}

// stopLine is the line at ends on, the last line of its last token (a
// multi-line string spans several), or 0 when markers are off: the line the
// code after it in the same Go statement is on (see endBranchingCalls).
func (t *galaASTTransformer) stopLine(at srcNode) int {
	i := at.node.StopIndex()
	if !t.emitLineMarkers() || i < 0 {
		return 0
	}
	tree := at.node.Tree()
	return int(tree.Token(i).Line) + strings.Count(tree.Text(i), "\n")
}

// recordLambdaEnd records the GALA line at, a lambda lowered to fn, ends on,
// for endBranchingCalls to end fn's body in its marker, when that line is
// exact for the Go code after fn (lambdaTailLine).
func (t *galaASTTransformer) recordLambdaEnd(fn *ast.FuncLit, at srcNode) {
	end := t.lambdaTailLine(at)
	if end <= 0 {
		return
	}
	if t.lambdaEnds == nil {
		t.lambdaEnds = make(map[*ast.FuncLit]int)
	}
	t.lambdaEnds[fn] = end
}

// lambdaTailLine is the line the lambda at ends on, when the code after it
// in the same Go statement is all on that line: the construct holding at
// whose Go code shares at's statement (tailBound) ends on it too. Go puts that
// code on the line closing the func literal, under one line, so where the
// GALA code after the lambda runs onto later lines no one line is right for
// it, and the lambda gets no end marker (0): Go counts on from its body's
// marker, as it always has. 0 too for a lambda in a parameter's default,
// lowered at each call, or when markers are off.
func (t *galaASTTransformer) lambdaTailLine(at srcNode) int {
	end := t.stopLine(at)
	if end <= 0 || t.loweringDefault != nil {
		return 0
	}
	bound, ok := tailBound(at.node)
	if !ok || t.stopLine(srcNode{node: bound}) != end {
		return 0
	}
	// An enclosing lambda without its own end marker would count the code
	// after it on from this one's: each must be marked too. A partial
	// function literal never is.
	for cur := at.node.Parent(); cur.Ok(); cur = cur.Parent() {
		if cur.Kind() == native.GalaKIND_partialFunctionLiteral {
			return 0
		}
		if cur.Kind() == native.GalaKIND_lambdaExpression {
			if t.lambdaTailLine(srcNode{node: cur}) == 0 {
				return 0
			}
			break
		}
	}
	return end
}

// tailBound is the nearest construct holding the lambda n whose lowering ends
// the Go statement n's func literal sits in, and whose Go code is followed by
// code with a marker of its own: a statement the next statement of its block
// follows (not an `also` or `bind`), a function or top-level declaration, an
// enclosing lambda, or the condition of an if-expression. ok is false for a
// lambda in a parameter's default, a named argument, a for header's clauses,
// a match arm, an if-expression branch, a `bind`, `also` or `use`, an if
// statement's condition, or a block's last statement.
func tailBound(n native.GalaNodeRef) (bound native.GalaNodeRef, ok bool) {
	for cur := n.Parent(); cur.Ok(); cur = cur.Parent() {
		switch cur.Kind() {
		case native.GalaKIND_paramDefault:
			return native.GalaNodeRef{}, false
		case native.GalaKIND_argument:
			// A named argument (`f = () => n`) may be reordered, so code
			// written before the lambda can follow its func literal.
			if i := cur.StartIndex(); i+1 < len(cur.Tree().Tokens) && cur.Tree().Text(i+1) == "=" {
				return native.GalaNodeRef{}, false
			}
		case native.GalaKIND_ifStatement:
			// Its then-block may hold no statement before an unmarked
			// `else if`.
			return native.GalaNodeRef{}, false
		case native.GalaKIND_forClause:
			// Go keeps a for header's condition and post on the line of its
			// init.
			return native.GalaNodeRef{}, false
		case native.GalaKIND_caseClause, native.GalaKIND_ifExprBranch:
			// The next arm's test, or an `else if` condition, follows with
			// no marker of its own.
			return native.GalaNodeRef{}, false
		case native.GalaKIND_functionDeclaration, native.GalaKIND_topLevelDeclaration, native.GalaKIND_lambdaExpression:
			return cur, true
		case native.GalaKIND_bindDeclaration, native.GalaKIND_alsoDeclaration, native.GalaKIND_useDeclaration:
			// The statements after one are lowered into its continuation,
			// an `also` with no marker of its own.
			return native.GalaNodeRef{}, false
		case native.GalaKIND_statement, native.GalaKIND_simpleStatement, native.GalaKIND_returnStatement,
			native.GalaKIND_valDeclaration, native.GalaKIND_varDeclaration:
			// Only a statement the next statement of its block follows,
			// which carries its own marker: after a block's last one comes
			// unmarked Go (`} else if c {`), and so after one an `also` or
			// `bind` follows. A match arm's or if-expression branch's body
			// is a statement of its own.
			if p := cur.Parent(); p.Ok() && (p.Kind() == native.GalaKIND_forClause || p.Kind() == native.GalaKIND_caseClause || p.Kind() == native.GalaKIND_ifExprBranch) {
				return native.GalaNodeRef{}, false
			}
			if next := nextCodeText(cur); next == "}" || next == "also" || next == "bind" || next == "" {
				return native.GalaNodeRef{}, false
			}
			return cur, true
		case native.GalaKIND_expression:
			// An if-expression's branches carry their own markers; an if
			// statement's then-block may hold none.
			if p := cur.Parent(); p.Ok() && p.Kind() == native.GalaKIND_ifExpression {
				return cur, true
			}
		}
	}
	return native.GalaNodeRef{}, false
}

// nextCodeText is the text of the first token after n that is code, not a
// blank or `;`, or "" at the end of the file.
func nextCodeText(n native.GalaNodeRef) string {
	tree := n.Tree()
	for i := n.StopIndex() + 1; i < len(tree.Tokens); i++ {
		if text := strings.TrimSpace(tree.Text(i)); text != "" && text != ";" {
			return text
		}
	}
	return ""
}

// endBranchingCalls ends the body of each function literal a match or
// if-expression whose value is used lowered to (recordBranchingCall), and of
// each lambda (recordLambdaEnd), in the line marker of the line the construct
// ends on. The markers of its branches and arms, or of the lambda's body,
// reset Go's line counter inside the literal, and the Go code after it, on
// the line that closes the literal, would count on from the last of them:
// `(if (c) a else b) + 100 / n` would report a panic in `100 / n` on the else
// branch's line plus one, `reg(() => n) || 10 / d == 0` one in `10 / d` on
// the line after the lambda's. The marker is added once the file is
// complete: no lowering reads the literal's body after that, so none takes
// the marker for the body's trailing statement. The file is walked, as
// checkBranchingCalls walks it, so a lowering built for an alternative and
// then thrown away is left alone.
func (t *galaASTTransformer) endBranchingCalls(file *ast.File) {
	if len(t.branchingCalls) == 0 && len(t.lambdaEnds) == 0 {
		return
	}
	// The function literals that end in a marker. A lambda's marker is added
	// only where each function literal around it ends in one too: the
	// marker would otherwise reset Go's line counter inside a literal (a
	// thunk an argument is lifted into, a lambda whose code after it runs on)
	// whose code after it counts on from there.
	ended := make(map[*ast.FuncLit]bool)
	for call, site := range t.branchingCalls {
		if lit, isLit := call.Fun.(*ast.FuncLit); isLit && site.end > 0 {
			ended[lit] = true
		}
	}
	var enclosing []*ast.FuncLit
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		lit, isLit := n.(*ast.FuncLit)
		if !isLit {
			return true
		}
		if end := t.lambdaEnds[lit]; end > 0 && lit.Body != nil && !slices.ContainsFunc(enclosing, func(e *ast.FuncLit) bool { return !ended[e] }) {
			ended[lit] = true
			lit.Body.List = append(lit.Body.List, lineMarkerStmt(end))
		}
		enclosing = append(enclosing, lit)
		ast.Inspect(lit.Body, func(m ast.Node) bool {
			if m == lit.Body {
				return true
			}
			return visit(m)
		})
		enclosing = enclosing[:len(enclosing)-1]
		return false
	}
	ast.Inspect(file, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if lit, isLit := call.Fun.(*ast.FuncLit); isLit {
				if end := t.branchingCalls[call].end; end > 0 {
					lit.Body.List = append(lit.Body.List, lineMarkerStmt(end))
				}
			}
		}
		return true
	})
	ast.Inspect(file, visit)
}

// withLead is expr with its body led by mark, an expression's line marker
// (exprMark), when expr is a func literal with a body and mark is not nil;
// any other expr is returned as it is. It marks a thunk an argument is lifted
// into (wrapExprAsThunkIfNeeded), as exprFuncBody marks an expression body.
func withLead(expr ast.Expr, mark ast.Stmt) ast.Expr {
	if lit, ok := expr.(*ast.FuncLit); ok && mark != nil && lit.Body != nil && len(lit.Body.List) > 0 {
		lit.Body = prependStmts(lit.Body, mark)
	}
	return expr
}
