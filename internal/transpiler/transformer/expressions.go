package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"martianoff/gala/internal/transpiler"
	"slices"
	"strings"
)

// unaryOperation builds `op expr` from the lowered operand expr of the unary
// expression at, whose operand is written at operand. Taking the address of a
// val is GALA-E0058 (immutableAddressError, which reads the operand's
// text only for its diagnostic).
func (t *galaASTTransformer) unaryOperation(op string, at, operand srcNode, expr ast.Expr) (ast.Expr, error) {
	switch op {
	case "&":
		if err := t.immutableAddressError(at, operand, expr); err != nil {
			return nil, err
		}
		// `&x` of an inout binding lends its place on: the pointer x.
		var addr ast.Expr
		if ptr, ok := t.inoutAddr(expr); ok {
			addr = ptr
		} else {
			addr = &ast.UnaryExpr{Op: token.AND, X: t.sealPlainValPath(expr)}
		}
		if err := t.checkInoutLend(at, expr, addr); err != nil {
			return nil, err
		}
		return addr, nil
	case "*":
		return t.markDeref(&ast.StarExpr{X: expr}), nil
	case "!":
		expr = t.wrapWithAssertion(expr, ast.NewIdent("bool"))
	}
	// Automatic unwrapping for other unary operands
	expr = t.unwrapImmutable(expr)
	return &ast.UnaryExpr{Op: t.getUnaryToken(op), X: expr}, nil
}

// binaryOperation builds `left op right` from two lowered operands: it rejects
// a Go call's Try or Tuple as an operand (GALA-E0049) and reads vals through
// their Immutable wrapper.
func (t *galaASTTransformer) binaryOperation(op string, tok token.Token, at srcNode, left, right ast.Expr) (ast.Expr, error) {
	if err := t.checkGoResultOperands(op, at, left, right); err != nil {
		return nil, err
	}
	if err := t.checkPtrNilComparison(tok, at, left, right); err != nil {
		return nil, err
	}
	return &ast.BinaryExpr{X: t.unwrapImmutable(left), Op: tok, Y: t.unwrapImmutable(right)}, nil
}

func (t *galaASTTransformer) isBinaryOperator(op string) bool {
	switch op {
	case "||", "&&", "==", "!=", "<", "<=", ">", ">=",
		"+", "-", "|", "^", "*", "/", "%", "<<", ">>", "&", "&^":
		return true
	default:
		return false
	}
}

func (t *galaASTTransformer) getBinaryToken(op string) token.Token {
	switch op {
	case "||":
		return token.LOR
	case "&&":
		return token.LAND
	case "==":
		return token.EQL
	case "!=":
		return token.NEQ
	case "<":
		return token.LSS
	case "<=":
		return token.LEQ
	case ">":
		return token.GTR
	case ">=":
		return token.GEQ
	case "+":
		return token.ADD
	case "-":
		return token.SUB
	case "|":
		return token.OR
	case "^":
		return token.XOR
	case "*":
		return token.MUL
	case "/":
		return token.QUO
	case "%":
		return token.REM
	case "<<":
		return token.SHL
	case ">>":
		return token.SHR
	case "&":
		return token.AND
	case "&^":
		return token.AND_NOT
	default:
		return token.ILLEGAL
	}
}

func (t *galaASTTransformer) getUnaryToken(op string) token.Token {
	switch op {
	case "+":
		return token.ADD
	case "-":
		return token.SUB
	case "!":
		return token.NOT
	case "^":
		return token.XOR
	case "&":
		return token.AND
	case "<-":
		return token.ARROW
	default:
		return token.ILLEGAL
	}
}

// lowerIfExpression lowers the if-expression e to an IIFE. s is the slot it
// fills (zero when none): each branch value is lowered against it, and its
// type informs the IIFE's result type (see branchingResultType).
func (t *galaASTTransformer) lowerIfExpression(e ifExprSrc, s slot) (ast.Expr, error) {
	// 'if' '(' cond ')' thenBranch 'else' elseBranch
	// Branches can be either expressions or blocks.
	if e.node.Ok() {
		t.nativeShape(e.node, "if")
	}
	cond, err := t.lowerExpr(e.cond())
	if err != nil {
		return nil, err
	}
	line, col := e.at().start()
	// The if-expression lowers to an IIFE, which gives its branches their own
	// return slot: a `return` in a branch leaves only the IIFE (GALA-E0069
	// unless the IIFE is itself the result, see branching_calls.go). An open
	// slot type holds placeholders, so it is no return type.
	branches := e.branches()
	// An if-expression whose value a local declaration stores, and whose
	// branches hold a `return`, `break` or `continue`, is lowered as
	// statements storing its value (see hoisted_value.go): its control flow
	// acts on the enclosing function or loop.
	// In a self-tail-call loop it is so in any case (see tco_match.go).
	if s.hoist != "" && !t.branchesEscape(branches) && !t.isTailHoist(s) {
		s.hoist = ""
	}
	if s.hoist == "" {
		defer t.enterIIFEReturnSlot(s.closedType())()
	}

	// A branch with no slot type to lower against is typed by the other one
	// (see lowerBranches).
	var lowered [2]loweredIfBranch
	siblingTyped := transpiler.IsUnusable(s.typ)
	lowerBranch := func(i int, bs slot) (transpiler.Type, error) {
		b := &lowered[i]
		var err error
		if *b, err = t.lowerIfExprBranch(branches[i], bs); err != nil || !siblingTyped {
			return nil, err
		}
		if s.hoist != "" && (b.terminates || t.leaves(b.stmts)) {
			// The branch leaves the function or loop: it has no value.
			return nil, nil
		}
		return t.getExprTypeName(b.expr), nil
	}
	if err := t.lowerBranches(2, s, siblingTyped, lowerBranch); err != nil {
		return nil, err
	}
	if s.hoist != "" {
		return t.hoistIfExpression(e, cond, s, lowered)
	}
	if err := t.checkNoLoopControlInValue("an if-expression", lowered[0].stmts, lowered[1].stmts); err != nil {
		return nil, err
	}
	thenExpr, elseExpr := lowered[0].expr, lowered[1].expr

	// The if-expression is typed by unifying its branch types, as a
	// block-bodied lambda's result is (unifyBlockReturnTypes). A branch with
	// no value (empty, or a void call) does not take part: its type is not
	// the value's.
	branchTypes := [2]transpiler.Type{t.getExprTypeName(thenExpr), t.getExprTypeName(elseExpr)}
	unified := branchTypes
	novalue := 0
	for i, bt := range unified {
		if bt.IsVoid() || lowered[i].noValue {
			unified[i] = transpiler.NilType{}
			novalue++
		}
	}
	if err := t.checkIfBranchTypes(e.at(), s, unified[0], unified[1]); err != nil {
		return nil, err
	}
	retType := t.unifyBranchTypes(unified[0], unified[1])
	if novalue == len(unified) {
		// No branch has a value: the if-expression is void.
		retType = transpiler.VoidType{}
	}
	// A branch typed `any` — the value of a Go API that returns it — is a
	// known type: the if-expression's value is `any` too.
	if retType.IsNil() {
		for _, bt := range branchTypes {
			if bt.IsAny() {
				retType = bt
				break
			}
		}
	}

	// Neither branch has a type, and nothing the if-expression fills gives it
	// one. When every branch produces no value (`{}`, a trailing statement or
	// a void call) it runs like the void case below; any other untyped value
	// has no type the closure could return.
	// (Two typed branches that do not unify are rejected by
	// checkIfBranchTypes.)
	if transpiler.IsUnusable(t.branchingResultType(retType, s)) {
		for i, b := range lowered {
			if !b.noValue && !branchTypes[i].IsVoid() {
				return nil, unknownBranchTypeError(line, col)
			}
		}
		retType = transpiler.VoidType{}
	}

	// Both branches are void calls, as in the statement `if (c) a() else b()`:
	// there is no value to return, so the branches run as statements in a
	// closure with no result. Returning them would emit `func() void`, which
	// is not Go, and `return a()` of a void call, which Go rejects. Such a
	// closure can only be run as a statement (see checkBranchingCalls).
	if _, isVoid := retType.(transpiler.VoidType); isVoid {
		branchBody := func(b loweredIfBranch) *ast.BlockStmt {
			if b.needsValueReturn() && !b.noValue {
				return &ast.BlockStmt{List: b.withValue(&ast.ExprStmt{X: b.expr})}
			}
			return &ast.BlockStmt{List: b.stmts}
		}
		call := &ast.CallExpr{
			Fun: &ast.FuncLit{
				Type: &ast.FuncType{Params: &ast.FieldList{}},
				Body: &ast.BlockStmt{List: markedStmts(t.startMark(e.at()), &ast.IfStmt{
					Cond: cond,
					Body: branchBody(lowered[0]),
					Else: branchBody(lowered[1]),
				})},
			},
		}
		t.recordBranchingCall(call, "if-expression", e.at())
		return call, nil
	}

	// The if-expression's value is used, so every branch must produce one.
	if err := t.checkIfBranchValues(branches, lowered, true); err != nil {
		return nil, err
	}

	retTypeExpr := t.typeToExpr(t.branchingResultType(retType, s))

	// Each block is the branch's statements, then `return <value>` unless the
	// branch already returns: it ends in an explicit return (the synthesized
	// one would be dead code returning a placeholder), or its trailing if/else
	// chain returns the value from each of its branches.
	body := func(b loweredIfBranch) *ast.BlockStmt {
		switch {
		case b.needsValueReturn() && t.isNoReturnCallExpr(b.expr):
			// A diverging call (`Panic`) has no value to return.
			return &ast.BlockStmt{List: b.withValue(&ast.ExprStmt{X: b.expr})}
		case b.needsValueReturn():
			return &ast.BlockStmt{List: b.withValue(&ast.ReturnStmt{Results: []ast.Expr{b.expr}})}
		}
		return &ast.BlockStmt{List: b.stmts}
	}

	// Transpile to IIFE: func() T { if cond { ...thenBody } else { ...elseBody } }()
	// The `if` is led by the if-expression's line marker: the code around
	// the literal may be on another line, and its `{` may not survive (the
	// generator inlines a returned call's body as a block).
	call := &ast.CallExpr{
		Fun: &ast.FuncLit{
			Type: &ast.FuncType{
				Params: &ast.FieldList{},
				Results: &ast.FieldList{
					List: []*ast.Field{{Type: retTypeExpr}},
				},
			},
			Body: &ast.BlockStmt{
				List: markedStmts(t.startMark(e.at()), &ast.IfStmt{
					Cond: cond,
					Body: body(lowered[0]),
					Else: body(lowered[1]),
				}),
			},
		},
	}
	t.recordBranchingCall(call, "if-expression", e.at())
	t.recordMarkedType(call, retType)
	return call, nil
}

// unifyBranchTypes is the type two branches' value types unify to: the more
// specific of the two when both are known, the known one when only one is,
// NilType otherwise. A branch with no value passes NilType.
func (t *galaASTTransformer) unifyBranchTypes(thenT, elseT transpiler.Type) transpiler.Type {
	thenKnown, elseKnown := !transpiler.IsUnusableOrAny(thenT), !transpiler.IsUnusableOrAny(elseT)
	switch {
	case thenKnown && elseKnown:
		if thenT.String() == elseT.String() {
			return thenT
		}
		if unified := t.pickMoreSpecificType(thenT, elseT); unified != nil {
			return unified
		}
	case thenKnown:
		return thenT
	case elseKnown:
		return elseT
	}
	return transpiler.NilType{}
}

// checkIfBranchTypes rejects an if-expression filling s, written at at, when
// s has no type and its branches' value types thenT and elseT do not unify,
// as a match's arms are (inferCommonResultTypeAt), whether the if-expression
// is lowered to a function literal or to statements. Two types that do not
// unify at all, `if (c) 1 else 2.5`, are rejected; so are instances of one
// generic type that do not unify: `if (c) Some(1) else Some(2.5)` is an
// `Option[int]` and an `Option[float64]`, and neither is the value's type.
// A sealed case and its parent unify to the parent.
func (t *galaASTTransformer) checkIfBranchTypes(at srcNode, s slot, thenT, elseT transpiler.Type) error {
	if !transpiler.IsUnusable(s.typ) || transpiler.IsUnusableOrAny(thenT) || transpiler.IsUnusableOrAny(elseT) {
		return nil
	}
	if transpiler.IsUnusable(t.unifyBranchTypes(thenT, elseT)) {
		return t.ifBranchMismatchError(at, thenT, elseT)
	}
	if thenT.String() == elseT.String() || t.typesCompatible(thenT, elseT) {
		return nil
	}
	// Compared as the types they resolve to: `Option[Millis]` is an
	// `Option[int64]` for `type Millis int64`. A part still open matches.
	thenKey, closedThen := t.typeArgKey(thenT)
	elseKey, closedElse := t.typeArgKey(elseT)
	if !closedThen || !closedElse || thenKey == elseKey {
		return nil
	}
	if _, ok := t.unifyWithSealedWidening(thenT, elseT); ok {
		return nil
	}
	return t.ifBranchMismatchError(at, thenT, elseT)
}

// ifBranchMismatchError reports an if-expression at at whose then-branch has
// type thenT and else-branch elseT, which do not unify. Two numeric types
// never do: GALA, like Go, converts between them only when told to.
func (t *galaASTTransformer) ifBranchMismatchError(at srcNode, thenT, elseT transpiler.Type) error {
	err := t.semanticErrorAtNode(at, fmt.Sprintf(
		"type mismatch in if-expression: the then-branch returns '%s' but the else-branch returns '%s'. Both branches must return the same type",
		thenT, elseT))
	if t.isNumericSlotType(thenT) && t.isNumericSlotType(elseT) {
		err.Hint = fmt.Sprintf("numeric types do not convert implicitly: convert a branch, as in `%s(...)`, or declare the type the value fills", displayType(elseT))
	}
	return err
}

// loweredIfBranch is a lowered branch of an if-expression (see
// lowerIfExprBranch): stmts run first, then expr is its value, unless the
// branch terminates.
type loweredIfBranch struct {
	stmts []ast.Stmt
	expr  ast.Expr
	// mark is the line marker of the statement expr is the value of, which
	// goes before the statement returning or storing expr (see withValue):
	// stmts never end in a marker.
	mark       ast.Stmt
	terminates bool
	// valueInStmts: stmts end in an if/else chain each branch of which
	// returns the value (synthesized arm returns, see armReturn); expr is one
	// of those values, for typing.
	valueInStmts bool
	// noValue: the branch produces no value — an empty block, or one ending
	// in a declaration, an assignment, a loop or an if with a branch that
	// ends in none; expr is the placeholder `nil`.
	noValue bool
}

// needsValueReturn reports whether the branch's value expr still has to be
// returned (or stored) after its statements.
func (b loweredIfBranch) needsValueReturn() bool {
	return !b.terminates && !b.valueInStmts
}

// withValue is the branch's statements, then use, the statements that
// return, store or run its value expr, after expr's line marker.
func (b loweredIfBranch) withValue(use ...ast.Stmt) []ast.Stmt {
	// Clipped, so the appends copy: a branch's statements are never written over.
	return append(appendMark(slices.Clip(b.stmts), b.mark), use...)
}

// valueBranch is the if-expression branch e ends with value expr: its
// statements are those before e's end, and expr's line marker is e's.
func (e blockEnd) valueBranch(expr ast.Expr) loweredIfBranch {
	return loweredIfBranch{stmts: e.lowered, mark: e.mark, expr: expr}
}

// noValueBranch is a branch whose statements stmts produce no value: its
// expr is the placeholder `nil`.
func noValueBranch(stmts []ast.Stmt) loweredIfBranch {
	return loweredIfBranch{stmts: stmts, expr: ast.NewIdent("nil"), noValue: true}
}

// checkIfBranchValues rejects a branch of an if-expression whose value is
// used that produces no value — nothing could be returned for it. A branch
// that terminates or leaves needs no value. typed says the if-expression has
// a type: then every other branch needs a value. Otherwise one is needed only
// next to a branch that has one; with none, the if-expression has no type at
// all, which GALA-E0068 reports.
func (t *galaASTTransformer) checkIfBranchValues(branches [2]ifBranchSrc, lowered [2]loweredIfBranch, typed bool) error {
	missing := -1
	valued := false
	for i, b := range lowered {
		switch {
		case !b.needsValueReturn() || t.leaves(b.stmts):
			valued = valued || b.valueInStmts
		case b.noValue || (t.getExprTypeName(b.expr).IsVoid() && !t.isNoReturnCallExpr(b.expr)):
			if missing < 0 {
				missing = i
			}
		default:
			valued = true
		}
	}
	if missing >= 0 && (typed || valued) {
		return t.noValueBranchError(branches[missing].at())
	}
	return nil
}

// noValueBranchError reports that the branch at at, of an if-expression whose
// value is used, produces no value.
func (t *galaASTTransformer) noValueBranchError(at srcNode) error {
	return t.semanticErrorAtNode(at,
		"this branch of the if-expression produces no value, but the if-expression's value is used; end the branch in a value")
}

// hoistIfExpression lowers an if-expression whose value s.hoist stores, from
// its lowered branches, as an if statement storing each branch's value: a
// branch that terminates (ends in a `return`, `break` or `continue`) stores
// none. The value's type is that of the branches that store one (see
// hoistedType).
func (t *galaASTTransformer) hoistIfExpression(e ifExprSrc, cond ast.Expr, s slot, branches [2]loweredIfBranch) (ast.Expr, error) {
	line, col := e.at().start()
	if err := t.checkIfBranchValues(e.branches(), branches, false); err != nil {
		return nil, err
	}
	var types [2]transpiler.Type
	for i, b := range branches {
		// A branch ending in an if/else every path of which leaves has no
		// value either.
		if t.leaves(b.stmts) {
			branches[i].terminates, b.terminates = true, true
		}
		types[i] = transpiler.NilType{}
		if !b.terminates {
			types[i] = t.getExprTypeName(b.expr)
		}
	}
	allLeave := branches[0].terminates && branches[1].terminates
	if err := t.checkIfBranchTypes(e.at(), s, types[0], types[1]); err != nil {
		return nil, err
	}
	typ, err := t.hoistedType("if-expression", t.unifyBranchTypes(types[0], types[1]), s, allLeave,
		line, col, branches[0].stmts, branches[1].stmts)
	if err != nil {
		return nil, err
	}
	store := func(b loweredIfBranch) *ast.BlockStmt {
		switch {
		case b.valueInStmts:
			// Each branch of its trailing if/else chain stores its value.
			return &ast.BlockStmt{List: t.storeArmValues(b.stmts, s.hoist, typ)}
		case !b.terminates && t.isNoReturnCallExpr(b.expr):
			return &ast.BlockStmt{List: b.withValue(&ast.ExprStmt{X: b.expr})}
		case !b.terminates:
			return &ast.BlockStmt{List: b.withValue(t.storeValue(b.expr, s.hoist, typ)...)}
		}
		return &ast.BlockStmt{List: b.stmts}
	}
	ifStmt := &ast.IfStmt{Cond: cond, Body: store(branches[0]), Else: store(branches[1])}
	// The `if` follows the declaration of the variable, on a line of its own.
	return t.hoistedResult(s.hoist, markedStmts(t.startMark(e.at()), ifStmt), typ, line, col)
}

// isNilIdent reports whether expr is the identifier `nil`.
func isNilIdent(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	return ok && ident.Name == "nil"
}

// lowerIfExprBranchBlock lowers b, an if-expression branch that is a block,
// against s (see lowerIfExprBranch). The statements before its end are lowered
// as any block's (walkBlock); its value is its trailing expression, or the
// value of the `bind` chain or the trailing if/else chain it ends in.
//
// The branch is a block of its own: the names it declares are local to it,
// and its value is typed before they go out of scope (see typeValue), so a
// value naming a branch-local val keeps that val's type.
func (t *galaASTTransformer) lowerIfExprBranchBlock(b blockSrc, s slot) (loweredIfBranch, error) {
	t.pushScope()
	defer t.popScope()
	lowered, err := walkBlock(t, b.statements(), func(e blockEnd) (loweredIfBranch, error) {
		if len(e.rest) == 0 {
			return noValueBranch(nil), nil
		}
		if e.bind() {
			// A `bind` takes over the rest of the branch.
			expr, err := t.lowerIfExprBranchBind(e.rest, s)
			if err != nil {
				return loweredIfBranch{}, err
			}
			return e.valueBranch(expr), nil
		}
		last := e.rest[0]
		if value := last.valueExpr(); value.ok() {
			// The branch's value is its trailing expression; loop control has none.
			if bs, ok := t.lowerLoopControl(value); ok {
				if s.hoist != "" {
					return loweredIfBranch{stmts: append(e.marked(), bs), terminates: true}, nil
				}
				return loweredIfBranch{}, t.loopControlInValueError("an if-expression", bs)
			}
			expr, err := t.lowerResultAgainst(value, s, true)
			if err != nil {
				return loweredIfBranch{}, err
			}
			return e.valueBranch(expr), nil
		}

		// A trailing if/else chain carries the branch's value in its branches,
		// as at the tail of a match arm.
		if ifS := last.ifStmt(); ifS.ok() {
			b, err := t.lowerIfExprBranchTailIf(ifS, s)
			if err != nil {
				return loweredIfBranch{}, err
			}
			b.stmts = append(e.marked(), b.stmts...)
			return b, nil
		}

		// If the last statement isn't a bare expression, it is a statement
		// like the others and the block has no value (void block).
		stmts, err := t.appendDiscardedStatement(e.marked(), last)
		if err != nil {
			return loweredIfBranch{}, err
		}
		// If the last statement is an explicit return, the branch terminates:
		// the caller must skip its synthesized trailing return so we don't
		// emit dead `return nil` after a typed return. We also surface the
		// return's value expression as the branch expression so the IIFE
		// result type can be inferred from it (rather than defaulting to
		// `any`).
		if retStmt, ok := stmts[len(stmts)-1].(*ast.ReturnStmt); ok && last.kind == stmtReturn {
			var branchExpr ast.Expr = ast.NewIdent("nil")
			if len(retStmt.Results) > 0 {
				branchExpr = retStmt.Results[0]
			}
			return loweredIfBranch{stmts: stmts, expr: branchExpr, terminates: true}, nil
		}
		return noValueBranch(stmts), nil
	})
	if err == nil {
		t.typeValue(lowered.expr)
	}
	return lowered, err
}

// lowerIfExprBranchValue lowers e, an if-expression branch that is an
// expression, against s (see lowerIfExprBranch).
func (t *galaASTTransformer) lowerIfExprBranchValue(e exprSrc, s slot) (loweredIfBranch, error) {
	if bs, ok := t.lowerLoopControl(e); ok {
		if s.hoist != "" {
			// Lowered as statements, the branch acts on the loop: it
			// terminates, with no value.
			return loweredIfBranch{stmts: []ast.Stmt{bs}, terminates: true}, nil
		}
		return loweredIfBranch{}, t.loopControlInValueError("an if-expression", bs)
	}
	expr, err := t.lowerResultAgainst(e, s, true)
	if err != nil {
		return loweredIfBranch{}, err
	}
	// The statement using the value sits on its own Go line below the `if`,
	// so it is led by the expression's own marker, as a block branch's is.
	return loweredIfBranch{expr: expr, mark: t.exprMark(e)}, nil
}

// lowerIfExprBranchTailIf lowers the if/else chain ifS at the tail of an
// if-expression branch filling slot s. When each branch of the chain ends in
// a value, the chain returns it from each branch; otherwise the chain is a
// statement and the if-expression branch has no value.
func (t *galaASTTransformer) lowerIfExprBranchTailIf(ifS ifSrc, s slot) (loweredIfBranch, error) {
	promoted, ok, err := t.lowerTailIf(ifS, s, t.armReturn)
	if err != nil {
		return loweredIfBranch{}, err
	}
	if !ok {
		if err := t.checkUnpromotedBranchTails(ifS, promoted); err != nil {
			return loweredIfBranch{}, err
		}
		return noValueBranch([]ast.Stmt{promoted}), nil
	}
	if err := t.checkChainValueTypes(ifS.at(), promoted); err != nil {
		return loweredIfBranch{}, err
	}
	result := t.armBranchResult(promoted, s)
	if result == nil {
		// No branch gives a value: each one leaves.
		return loweredIfBranch{stmts: []ast.Stmt{promoted}, terminates: true}, nil
	}
	return loweredIfBranch{stmts: []ast.Stmt{promoted}, expr: result, valueInStmts: true}, nil
}

// checkChainValueTypes rejects a promoted if/else chain (written at at)
// whose branch values have types that do not unify: each is a value of the
// one block the chain ends.
func (t *galaASTTransformer) checkChainValueTypes(at srcNode, promoted *ast.IfStmt) error {
	var unified transpiler.Type = transpiler.NilType{}
	var err error
	ast.Inspect(promoted, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok || err != nil {
			return false
		}
		ret, ok := n.(*ast.ReturnStmt)
		if !ok || len(ret.Results) != 1 || !t.isSynthesizedArmReturn(ret) {
			return true
		}
		typ := t.getExprTypeName(ret.Results[0])
		if transpiler.IsUnusableOrAny(typ) || typ.IsVoid() {
			return true
		}
		if transpiler.IsUnusable(unified) {
			unified = typ
		} else if next := t.unifyBranchTypes(unified, typ); !next.IsNil() {
			unified = next
		} else {
			err = t.semanticErrorAtNode(at, fmt.Sprintf(
				"the branches of this `if` end in values of different types, %s and %s; end them in values of one type", unified, typ))
		}
		return true
	})
	return err
}

// lowerIfExprBranchBind lowers stmts, the rest of an if-expression branch from
// its first `bind`, to a FlatMap chain over the branch's monad: the type of the
// slot s the if-expression fills, or, when that is not known, the branch's
// trailing value. Never the enclosing function's result type — the
// if-expression's value need not be what the function returns. The chain's
// bound names are local to the branch, whose scope lowerIfExprBranchBlock
// pushes.
func (t *galaASTTransformer) lowerIfExprBranchBind(stmts []stmtSrc, s slot) (ast.Expr, error) {
	if err := t.checkNoEscapeAfterBind(stmts, "an if-expression branch"); err != nil {
		return nil, err
	}
	typ := s.closedType()
	// A hoisted if-expression enters no IIFE slot of its own, so the chain's
	// result would otherwise come from the enclosing function's.
	defer t.enterIIFEReturnSlot(typ)()
	return t.desugarBindChain(stmts, t.newBindResult(typ))
}

// closedType is the slot's type, or nil when the slot is open: an open type's
// placeholders are no result type.
func (s slot) closedType() transpiler.Type {
	if s.open {
		return nil
	}
	return s.typ
}

// slot is the type a value is lowered against (see lowerAgainst), with the
// way the value is lowered: an open, by-name or discarded slot.
type slot struct {
	typ transpiler.Type
	// declared: a free function's parameter type as the callee writes it,
	// before its type parameters are substituted and its aliases followed,
	// which typ has lost (see ofDeclaredFuncType); nil for any other slot,
	// which the check leaves alone.
	declared transpiler.Type
	// declaredResults: the results of declared, a thunk, as the type the
	// call's value fills may bind them (declaredThunkResults).
	declaredResults []transpiler.Type
	// callSlot: for an argument of a free function, the type of the slot
	// the call fills (see ofDeclaredFuncType). An unusable one says nothing
	// of it (an unannotated val, an interpolation). A slot known in part, an
	// outer call's thunk whose type parameter is not bound yet
	// (`Try(force(l))`), is not unknown: it may still take the thunk's
	// result, so the value there is lifted as before.
	callSlot transpiler.Type
	// byName: the slot is an argument's, where a plain value filling a thunk
	// is passed by name (wrapExprAsThunkIfNeeded); the call that is its
	// value is told so (functionCallContext.slotByName).
	byName bool
	// tryThunk: the slot is the thunk parameter of Try(...), which turns an
	// error into a Failure, so a Go call there yields its plain value and
	// panics on the error rather than producing a Try (see tryThunkValue).
	tryThunk bool
	// valueOnly: the slot is a literal's field that may hold any value,
	// typed by Apply's thunk (argPlace.valueOnly): a plain value fills it as
	// itself, never wrapped as the thunk.
	valueOnly bool
	// discarded: nothing reads the value filling the slot — the arms of a
	// statement-position match. A block filling it lowers its trailing match
	// or if as a statement, not as the block's value (see lowerValueBlock).
	discarded bool
	// open: typ may hold placeholders for type parameters the call left
	// unbound (an `any` fill, see inferFuncTypeSubstFromArgs, or the generic
	// method path's default-to-any view). An open slot type never overrides
	// the branches' own type (see branchingResultType); user-written `any` is
	// not a placeholder and does not make a slot open.
	open bool
	// bound: the slot is open, but typ holds no placeholder: the call binds
	// every type parameter the declared parameter names, so an `any` in typ
	// is a type the program spells (declaresAnyResult).
	bound bool
	// settledResult: typ is a function whose result no untyped constant
	// alone binds — the callee declares it, or the call binds its type
	// parameters otherwise (see settledFuncResult) — so a placeholder lambda
	// filling the slot takes it even where it holds a basic type
	// (knownPlaceholderResult).
	settledResult bool
	// fixedParams: typ is a function whose parameter types the callee
	// declares, none a type argument the call infers (declaredFixedParams),
	// so a lambda's wildcard parameter `(z _)` filling the slot takes them.
	fixedParams bool
	// enclosingTypeParams: every type parameter typ names is the enclosing
	// declaration's, none a placeholder or the callee's own, so a call passed
	// by name can be lowered against its result (byNameCallValue) and a
	// function value of typ itself fills it as itself (passesNamedFunctionAsThunk).
	enclosingTypeParams bool
	// hoist: the value is a local declaration's initializer, or an arm of
	// one lowered as statements, and is stored in this variable: a match or
	// if-expression whose arms hold a `return`, `break` or `continue` is
	// lowered as statements storing its value there (see hoisted_value.go).
	hoist string
	// goResults: the slot is a result value of a body Go calls with results
	// ending in `error`, which each value filling it is checked against
	// (lowerGoResultsValue); an if or match passes it to its branches.
	goResults *goResultsBody
	// goCallBody: the value is the expression body of this Go-results body,
	// lowered by lowerGoResultsValue once it cleared goResults (the two are
	// never both set). A Go call there that passes its results through (see
	// passesThrough) is checked by noteGoResultsValue, not against typ, the
	// body's Try, which need not be its own.
	goCallBody *goResultsBody
	// funcResult: typ is unusable, but the slot is a function with one result
	// — a parameter `f func(A) B` of a generic callee whose type parameters
	// only the lambda filling it binds — and this is that result, NilType
	// where it names a type parameter. A lambda there produces a value of it,
	// a block lambda its trailing value, as one filling a known `func(A) B`
	// does. lowerLambdaArg reads it, for the argument's lambda or for one in
	// a parenthesized, if or match value: lowerAgainst passes the slot on,
	// and so does lowerBlockTail for a branch block ending in such a value
	// (carriesLambda). A branch lowerBranches retries gets a typed slot
	// instead, without it. It is set only when the call binds no type
	// argument, so such a slot is never open, and a Try thunk, which takes no
	// parameter, never has it. Nil for any other slot.
	funcResult transpiler.Type
	// written: typ, or for a function its result, is the type a declaration
	// writes for the slot, but for type arguments the call binds: a value
	// certainly of another type is GALA-E0156 (checkWrittenType).
	written bool
}

// typedSlot is the slot of type typ: an argument, a declaration, a function
// or lambda result. Each gives typ to the value that fills it, and only to it
// (see consumesSlotType).
func typedSlot(typ transpiler.Type) slot { return slot{typ: typ} }

// writtenSlot is typedSlot for a type a declaration writes (slot.written).
func writtenSlot(typ transpiler.Type) slot { return slot{typ: typ, written: true} }

// exprForm classifies an expression by the forms whose lowering depends on
// the slot they fill; at most one field is set.
type exprForm struct {
	grouped exprSrc // e for `(e)`
	lambda  lambdaSrc
	partial partialSrc
	ifExpr  ifExprSrc
	match   postfixSrc
}

// classifyExpr reads e's form.
func (t *galaASTTransformer) classifyExpr(e exprSrc) exprForm {
	if !e.ok() {
		return exprForm{}
	}
	return t.classifyNative(e)
}

// needsExpectedType reports whether e is a lambda, a partial function, an
// if-expression or a match, possibly parenthesized.
func (t *galaASTTransformer) needsExpectedType(e exprSrc) bool {
	f := t.classifyExpr(e)
	if f.grouped.ok() {
		return t.needsExpectedType(f.grouped)
	}
	return f.partial.ok() || t.carriesLambda(f)
}

// carriesLambda reports whether a value of form f is one whose lambdas
// lowerAgainst reaches with a slot that has a function result
// (slot.funcResult): a lambda, or a parenthesized, if or match value. It
// reads the form only: an if or match whose branches are plain values counts
// too, and those branches lower as before.
func (t *galaASTTransformer) carriesLambda(f exprForm) bool {
	if f.grouped.ok() {
		return t.carriesLambda(t.classifyExpr(f.grouped))
	}
	return f.lambda.ok() || f.ifExpr.ok() || f.match.ok()
}

// lowerAgainst lowers e in check mode against the slot it fills. A lambda
// takes its parameter and result types from a function type (strict is
// lowerLambda's untyped-parameter policy), and so does a
// partial function (see transformPartialFunctionLiteral); an if-expression
// or match lowers each branch against the same slot (branch lambdas strictly);
// a plain expression sees the slot type only if it consumes it
// (consumesSlotType). A lambda body is never lowered against the outer slot:
// it gets typedSlot(the lambda's result type).
func (t *galaASTTransformer) lowerAgainst(e exprSrc, s slot, strict bool) (ast.Expr, error) {
	// A tail self call in a match lowered as a self-tail-call loop is a loop
	// step (see tco_match.go).
	if t.isTailHoist(s) {
		if step, ok, err := t.tailLoopStep(e); err != nil || ok {
			return step, err
		}
	}
	untyped := transpiler.IsUnusable(s.typ)
	// A result value of a Go-results body is checked where it is written:
	// each branch of an if or match lowered against the slot is one, with a
	// slot type or without one (a generic Go callee's).
	// A slot with a function result but no type (slot.funcResult) still
	// reaches each lambda inside a parenthesized, if or match value.
	if untyped && s.goResults == nil && s.hoist == "" && s.funcResult == nil {
		return t.lowerExpr(e)
	}
	f := t.classifyExpr(e)
	if s.goResults != nil && !f.grouped.ok() && !f.ifExpr.ok() && !f.match.ok() {
		return t.lowerGoResultsValue(e, s, strict)
	}
	if untyped && s.goResults == nil && !t.hoistableForm(f) && !(s.funcResult != nil && t.carriesLambda(f)) {
		return t.lowerExpr(e)
	}
	if e.node.Ok() {
		t.nativeShape(e.node, "slot")
	}
	switch {
	case f.grouped.ok():
		expr, err := t.lowerAgainst(f.grouped, s, strict)
		if err != nil {
			return nil, err
		}
		return &ast.ParenExpr{X: expr}, nil
	case f.lambda.ok():
		if expectedRetType, expectedParamTypes, variadic, ok := t.lambdaExpectation(s.typ); ok {
			b := t.goResultsBodyFor(s.typ, "this lambda").withBody(f.lambda.expression())
			lit, checks, err := t.lowerLambda(f.lambda, expectedRetType, expectedParamTypes, variadic, strict, t.declaresAnyResult(s), s.written, s.fixedParams, b)
			if err != nil {
				return nil, err
			}
			return t.finishLambda(lit, checks, s.typ, f.lambda.at(), f.lambda.expression(), b)
		}
		if s.funcResult != nil {
			return t.lowerLambdaArg(f.lambda, s, strict)
		}
		return t.lowerExpr(e)
	case f.partial.ok():
		return t.transformPartialFunctionLiteral(f.partial, t.partialFunctionSlot(s))
	case f.ifExpr.ok():
		return t.lowerIfExpression(f.ifExpr, s)
	case f.match.ok():
		return t.lowerMatch(f.match, s)
	}
	// A tuple literal filling a slot (`func f() Tuple[int64, int64] = (1, 2)`)
	// takes its element types from it, and so does a construction of the
	// generic struct the slot names (`func f() Tag[int] = Tag("x")`), for the
	// type arguments its fields leave open, and a generic function or method
	// call whose type parameters the slot can give (`func f() Option[int] =
	// parse()`). They are the only plain expressions a slot pushes for
	// (consumesSlotType), and only the literal or the call that is the value
	// reads the entry: its receiver does not (expectedArgTypeStack.withhold),
	// and the call takes it before its arguments are lowered, so nothing
	// nested inside it sees the slot type.
	//
	// The hint is the type an alias names, not the alias: the constructors and
	// generic calls that read it match its structure (`Try[Email]` for
	// `type Checked Try[Email]`) to bind their type arguments.
	defer t.pushSlotHint(e, s)()
	expr, err := t.lowerExpr(e)
	if err != nil {
		return nil, err
	}
	// A Go call converted to a Try or Tuple where its plain value is expected
	// is named here, not left to Go's type mismatch on the generated code.
	// One that passes its results through as an expression body is checked
	// by noteGoResultsValue instead (see slot.goCallBody).
	if !s.open && !s.tryThunk && (s.goCallBody == nil || !t.passesThrough(s.goCallBody, expr, e.at())) {
		if err := t.checkGoResultAgainst(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
	}
	// An opaque type and its underlying type (or another opaque type) never
	// convert implicitly; say so in GALA rather than leave it to Go. An open
	// slot is not a type the value has to have.
	if !s.open {
		if err := t.checkOpaqueMismatch(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		// A nil, or a pointer that may be nil, never fills a Ptr.
		if err := t.checkPtrSlot(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		// Nor does a pointer fill a slot of the type it points to.
		if err := t.checkPointerForValue(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		// Nor a Copy of a pointer's struct a slot of the pointer's type.
		if err := t.checkCopyForPointer(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		if err := t.checkConstSlot(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		if err := t.checkTypedTypeParamSlot(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		if err := t.checkInterfaceSlot(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
		if err := t.checkInoutFuncSlot(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
	}
	if s.written && !s.tryThunk {
		if err := t.checkWrittenType(expr, s.typ, e.at()); err != nil {
			return nil, err
		}
	}
	return expr, nil
}

// pushSlotHint pushes the type of slot s for e, when e is a value that takes
// it (consumesSlotType), and returns what releases it.
func (t *galaASTTransformer) pushSlotHint(e exprSrc, s slot) func() {
	hint := t.followAliasChain(s.typ)
	if !t.consumesSlotType(e, hint) {
		return func() {}
	}
	return t.expectedArgTypes.pushSlotFor(hint, t.hintKey(e.solePostfix()), s.byName)
}

// lowerResultAgainst is lowerAgainst for a result value: the value a function
// or lambda returns (`return v`, its expression body, its trailing value), or
// a branch of an if-expression or an arm of a match, which its IIFE returns
// wherever the construct itself sits. A bare `nil` there takes the slot's
// type, as Go gives an untyped nil the type of the result it is returned as.
// `nil` has no type of its own, so whatever asks for the value's type
// afterwards — the void check on a function's trailing value, the branch
// unification of an if-expression, the common type of a match's arms — would
// otherwise find none. An untyped constant there takes the slot's type too
// (typeConstAs), so constant branches unify to it, not to their default type.
//
// A `nil` that is itself a call argument or a tuple element is lowered by
// lowerAgainst and keeps no type: the call reads it as untyped (an explicit
// nil to a by-name parameter is a thunk returning nil, and a generic call
// spells its type argument out).
func (t *galaASTTransformer) lowerResultAgainst(e exprSrc, s slot, strict bool) (ast.Expr, error) {
	expr, err := t.lowerAgainst(e, s, strict)
	if err != nil {
		return nil, err
	}
	if !s.open {
		t.typeNilAs(expr, s.typ)
		t.typeConstAs(expr, s.typ)
	}
	// Inside a probe, the value is typed while the names it reads are in
	// scope: the probe asks for its type once the lowering is done
	// (weakConstLambdaBindings), when a lambda's parameters and locals are
	// out of scope (`v` of `(acc, v) => v`).
	if t.mismatchProbes > 0 {
		t.probeExprType(expr)
	}
	return expr, nil
}

// typeConstAs gives expr, when it is an untyped constant (isUntypedConst),
// the type typ of the slot it fills when that is a scalar type (`int64`,
// `float64`, `string`, `bool`, or a type defined over one, see resolveScalar)
// of the constant's kind, as a Go assignment converts a constant: the `1` of
// `val x int64 = if (c) 1 else 0` is an int64, so the if-expression is one
// too. An opaque slot's kind is its underlying type's. A constant of another
// kind (a string for an int64) and any other slot leave expr its default
// type.
func (t *galaASTTransformer) typeConstAs(expr ast.Expr, typ transpiler.Type) {
	if transpiler.IsUnusable(typ) || !isUntypedConst(expr) && !t.isUntypedConstArg(expr) {
		return
	}
	// A constant the slot cannot hold (`0.5` for an int64, `300` for an
	// int8) keeps its type, so the mismatch is reported as before.
	if t.constMisfit(expr, typ) != "" {
		return
	}
	// An opaque type over a scalar takes a constant too, as Go and
	// checkOpaqueMismatch let it, of its underlying type's kind (#1659).
	_, slotKind, via := t.resolveScalar(typ)
	if via != nil {
		_, slotKind, _ = t.resolveScalar(t.underlyingType(via))
	}
	if slotKind == scalarNone {
		return
	}
	if _, defKind, _ := t.resolveScalar(t.getExprTypeName(expr)); constKindOf(defKind) == constKindOf(slotKind) {
		t.exprTypeCache[expr] = typ
	}
}

// constKindOf is the kind of untyped constant a scalar of kind k takes: any
// number for an integer or floating-point type.
func constKindOf(k scalarKind) scalarKind {
	if k == scalarUint || k == scalarFloat {
		return scalarInt
	}
	return k
}

// typeNilAs gives expr, when it is a bare `nil`, the type typ of the slot it
// fills. The type is cached on the expression node, which is fresh for each
// `nil` written. A type nil cannot have gives it nothing, so the mismatch
// stays visible.
func (t *galaASTTransformer) typeNilAs(expr ast.Expr, typ transpiler.Type) {
	if isNilIdent(expr) && t.holdsNil(typ) {
		t.exprTypeCache[expr] = typ
	}
}

// holdsNil reports whether typ is a type `nil` can have: a pointer, slice,
// map, function, or an interface other than `any`. A Ptr is a struct, and a
// fixed-length array an array, never nil.
func (t *galaASTTransformer) holdsNil(typ transpiler.Type) bool {
	if typeHasMaskedPart(typ) || typ.IsAny() {
		return false
	}
	switch b := t.followAliasChain(typ).(type) {
	case transpiler.ArrayType:
		return !b.Fixed
	case transpiler.PointerType, transpiler.MapType, transpiler.FuncType:
		return true
	}
	return t.isInterfaceType(typ)
}

// branchingResultType picks the result type of an if-expression or match from
// its branches' inferred type and its slot. The slot type is the fallback when
// inference fails. It also wins over function-typed branches (it is what they
// were lowered against, and its spelling is what the value must be assignable
// to), unless the slot is open or has a masked (nil) part: then the branches'
// own type is the concrete one. Branches of a non-function type keep theirs: a
// by-name thunk slot (`Future(x match {...})`) receives a value, not a function.
func (t *galaASTTransformer) branchingResultType(inferred transpiler.Type, s slot) transpiler.Type {
	if transpiler.IsUnusable(s.typ) {
		return inferred
	}
	if transpiler.IsUnusable(inferred) {
		return s.typ
	}
	// A branch type naming a type parameter nothing bound (the `T` of
	// `Try[T]`) is not a type the generated Go can spell; a concrete slot is.
	if !s.open && !typeHasMaskedPart(s.typ) && t.typeMentionsUnresolvedTypeParam(inferred) {
		return s.typ
	}
	if !s.open && !typeHasMaskedPart(s.typ) &&
		t.resolveTranspilerTypeAsFuncType(s.typ) != nil && t.resolveTranspilerTypeAsFuncType(inferred) != nil {
		return s.typ
	}
	return inferred
}

// typeHasMaskedPart reports whether typ contains a nil part: a type parameter
// masked out as unresolved (see maskTypeParamResults). Unlike `any`, nil is
// never written in GALA source.
func typeHasMaskedPart(typ transpiler.Type) bool {
	if typ == nil || typ.IsNil() {
		return true
	}
	switch v := typ.(type) {
	case transpiler.FuncType:
		return slices.ContainsFunc(v.Params, typeHasMaskedPart) || slices.ContainsFunc(v.Results, typeHasMaskedPart)
	case transpiler.GenericType:
		return slices.ContainsFunc(v.Params, typeHasMaskedPart)
	case transpiler.ArrayType:
		return typeHasMaskedPart(v.Elem)
	case transpiler.ChanType:
		return typeHasMaskedPart(v.Elem)
	case transpiler.StructType, transpiler.InterfaceType:
		return slices.ContainsFunc(transpiler.MemberTypes(v), typeHasMaskedPart)
	case transpiler.PointerType:
		return typeHasMaskedPart(v.Elem)
	case transpiler.MapType:
		return typeHasMaskedPart(v.Key) || typeHasMaskedPart(v.Elem)
	}
	return false
}

// consumesSlotType reports whether e is a plain expression that takes
// the type of the slot it fills (see lowerAgainst) — an argument, a
// declaration, a function or lambda result — given as hint, the type an alias
// names: a tuple literal of that tuple type, a construction of a value of
// that generic type (isConstructionOf), a call of a generic function whose
// result mentions its type parameters (isResultGenericCall),
// or a call of a method whose own type parameters its result mentions
// (isResultGenericMethodCall). A zero-field sealed variant written without
// parentheses (`Vacant`, see bareVariantValue) is its construction.
//
// This is the one place a slot type reaches a value's type arguments, and it
// reaches only the call or literal that is the value: never a receiver it is
// applied to (see expectedArgTypeStack.withhold), an argument nested in it,
// or a value elsewhere in the enclosing function.
func (t *galaASTTransformer) consumesSlotType(e exprSrc, hint transpiler.Type) bool {
	if t.isTupleLiteralFor(e, hint) {
		return true
	}
	if name := bareValueName(e); name != "" && t.isConstructionOf(name, hint) {
		var ref ast.Expr = ast.NewIdent(name)
		if pkg, member, qualified := strings.Cut(name, "."); qualified {
			ref = &ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(member)}
		}
		if _, meta, _ := t.zeroFieldVariantNamed(ref); meta != nil {
			return true
		}
	}
	name, typeArgs, noArgs := calleeOfCall(e)
	if name != "" && (t.isConstructionOf(name, hint) || !typeArgs && (t.isResultGenericCall(name, noArgs) || t.isResultGenericValueApply(name))) {
		return true
	}
	return t.isResultGenericMethodCall(e) || t.isResultGenericLitApply(e) || t.isGenericMethodValue(e) && t.slotFuncType(hint) != nil ||
		t.isPartialApplyCall(e, hint)
}

// concreteFuncSlot reports whether slot is a function type naming no `any`
// (the placeholder an open slot holds, see typeArgPlaceholders) or unresolved
// part, and not Sendable-wrapped.
func (t *galaASTTransformer) concreteFuncSlot(slot transpiler.Type) bool {
	if slot == nil || transpiler.ContainsUnusable(slot) || t.isInterfaceType(slot) {
		return false
	}
	if _, sendable := transpiler.UnwrapSendable(slot); sendable {
		return false
	}
	return t.resolveTranspilerTypeAsFuncType(slot) != nil && !typeNameMatches(slot, func(name string) bool { return name == "any" })
}

// isPartialApplyCall reports whether e calls a type's companion Apply with
// fewer type arguments written than the type has, where Apply's result is a
// function type naming one left out and hint, the slot's type, is a concrete
// function type (`Mk[int](_ + 1, twice)` for `Mk[B, A]` whose Apply returns
// `func(A) B`, in a `func(int) int` slot, see concreteFuncSlot): the slot gives it, as it does a
// generic function's (#1561). A function type is invariant, so the binding is
// the one the call's value must have anyway. A name bound here, a function the
// package declares, an alias (whose written type arguments are its own) and a
// call building the struct are not such a call.
func (t *galaASTTransformer) isPartialApplyCall(e exprSrc, hint transpiler.Type) bool {
	if !t.concreteFuncSlot(hint) {
		return false
	}
	c, ok := (patExpr{exprSrc: e}).callPattern()
	if !ok || !c.hasTypeArgList() {
		return false
	}
	name := c.head.primaryText()
	if _, isAlias := t.lookupTypeAlias(name); isAlias || t.shadowingScope(name) != nil || t.namesOwnFunction(ast.NewIdent(name)) {
		return false
	}
	typeMeta, _ := t.getTypeMetaResolved(name)
	if typeMeta == nil || typeMeta.IsSealed || t.firstCallBuilds(typeMeta, c.args) {
		return false
	}
	apply := typeMeta.Methods["Apply"]
	n := indexSrc{c.typeArgs}.count()
	return apply != nil && n < len(typeMeta.TypeParams) && t.resolveTranspilerTypeAsFuncType(apply.ReturnType) != nil &&
		typeMentionsTypeParam(apply.ReturnType, typeMeta.TypeParams[n:])
}

// isGenericMethodValue reports whether e is a method value, `recv.m` or
// `recv.m[A]` not called, where some type declares a method m with type
// parameters of its own: the function type of the slot it fills gives those
// type parameters (see loweredMethodValue). As for isResultGenericMethodCall,
// the receiver's type is not known yet, so any such m qualifies.
func (t *galaASTTransformer) isGenericMethodValue(e exprSrc) bool {
	if len(t.typeParamMethods) == 0 {
		return false
	}
	p := e.solePostfix()
	if !p.ok() || p.hasCases() {
		return false
	}
	var buf [4]suffixSrc
	suffixes := p.appendSuffixes(buf[:0])
	n := len(suffixes)
	if n > 1 && suffixes[n-1].opener() == "[" {
		n--
	}
	if n < 1 {
		return false
	}
	member, _, ok := suffixes[n-1].member()
	return ok && t.typeParamMethods[member]
}

// isResultGenericValueApply reports whether name (see calleeOfCall) is a val
// or var, or an imported `pkg.Name` one, whose type's Apply has type
// parameters its result mentions: the call is `name.Apply(...)` (Section 1.5
// of transformCallWithArgsCtx), which the slot it fills binds them for as for
// any such method call (isResultGenericMethodCall).
func (t *galaASTTransformer) isResultGenericValueApply(name string) bool {
	if !t.resultGenericMethods["Apply"] {
		return false
	}
	var ref ast.Expr = ast.NewIdent(name)
	if pkg, member, qualified := strings.Cut(name, "."); qualified {
		if !t.importManager.IsPackage(pkg) || t.shadowingScope(pkg) != nil {
			return false
		}
		ref = &ast.SelectorExpr{X: ast.NewIdent(pkg), Sel: ast.NewIdent(member)}
	}
	return resultGenericApply(t.bindingApplyType(ref))
}

// isResultGenericLitApply reports whether e is a construction called at once,
// `T(...)(...)`, `pkg.T(...)(...)` or either with type arguments
// (`T[int](...)(...)`), whose type's Apply has type parameters its result
// mentions, as isResultGenericValueApply does for a val. The first call must
// build the struct, not call that Apply as a companion (firstCallBuilds).
func (t *galaASTTransformer) isResultGenericLitApply(e exprSrc) bool {
	if !t.resultGenericMethods["Apply"] {
		return false
	}
	p := e.solePostfix()
	if !p.ok() || p.hasCases() {
		return false
	}
	name := p.primaryIdent()
	if name == "" {
		return false
	}
	var typ ast.Expr = ast.NewIdent(name)
	// A binding of the name, or a function the package declares, is called,
	// never the same-named type.
	if t.shadowingScope(name) != nil || t.namesOwnFunction(typ) {
		return false
	}
	suffixes := p.suffixes()
	if member, _, ok := firstMember(suffixes); ok {
		if !t.importManager.IsPackage(name) {
			return false
		}
		typ = &ast.SelectorExpr{X: typ, Sel: ast.NewIdent(member)}
		suffixes = suffixes[1:]
	}
	if len(suffixes) > 0 && suffixes[0].opener() == "[" {
		suffixes = suffixes[1:]
	}
	if len(suffixes) != 2 || suffixes[0].opener() != "(" || suffixes[1].opener() != "(" {
		return false
	}
	meta := t.valueApplyType(&ast.CompositeLit{Type: typ})
	return resultGenericApply(meta) && t.firstCallBuilds(meta, suffixes[0].args())
}

// firstCallBuilds reports whether a call of the type meta describes with args
// builds the struct rather than calling its Apply as a companion: by name,
// when every name given is a field; with no arguments, when Apply takes parameters
// none of which has a default (lowerCallSuffix); otherwise by position
// (positionalCallBuildsStructLiteral).
func (t *galaASTTransformer) firstCallBuilds(meta *transpiler.TypeMetadata, args argsSrc) bool {
	if len(args.list) == 0 {
		// A sealed case's Apply is generated, never generic, so only the
		// parameters, their defaults and a sole injected metadata one decide
		// (lowerCallSuffix).
		apply := meta.Methods["Apply"]
		return len(apply.ParamTypes) > 0 && len(apply.DefaultExprs) == 0 && !meta.IsSealed &&
			!(len(apply.ParamTypes) == 1 && t.injectedMetaParam(apply.ParamTypes[0]) != noInjectedMeta)
	}
	if slices.ContainsFunc(args.list, argSrc.named) {
		// Positional arguments fill the leading fields; each named one must
		// name a field. A sealed parent is no construction target.
		if meta.IsSealed || len(args.list) > len(meta.FieldNames) {
			return false
		}
		for _, a := range args.list {
			if name, _ := a.name(); name != "" && !slices.Contains(meta.FieldNames, name) {
				return false
			}
		}
		return true
	}
	return t.positionalCallBuildsStructLiteral(meta, meta.FieldNames, len(args.list))
}

// firstMember is the member the first of suffixes selects, `.name`.
func firstMember(suffixes []suffixSrc) (string, srcNode, bool) {
	if len(suffixes) == 0 {
		return "", srcNode{}, false
	}
	return suffixes[0].member()
}

// resultGenericApply reports whether meta, a type's metadata, has an Apply
// whose own type parameters its result mentions. An Apply genericApply routes
// only because the analyzer marks it generic has no type parameters of its
// own, so there is none for a slot to bind.
func resultGenericApply(meta *transpiler.TypeMetadata) bool {
	if meta == nil {
		return false
	}
	apply := meta.Methods["Apply"]
	return apply != nil && typeMentionsTypeParam(apply.ReturnType, apply.TypeParams)
}

// isResultGenericMethodCall reports whether e is a method call written
// without type arguments, `recv.m(...)`, where some type declares a method m
// whose own type parameters its result mentions (`Convert[U any]() Option[U]`,
// `Map[U any](f func(T) U) Option[U]`): the slot the call fills can bind
// them. The receiver's type is not known before it is lowered, so any such m
// qualifies; the method call itself takes the slot type only when it is one.
func (t *galaASTTransformer) isResultGenericMethodCall(e exprSrc) bool {
	p := e.solePostfix()
	if !p.ok() || p.hasCases() {
		return false
	}
	suffixes := p.suffixes()
	n := len(suffixes)
	if n < 2 || suffixes[n-1].opener() != "(" {
		return false
	}
	// The method is the member the suffix before the call selects.
	member, _, ok := suffixes[n-2].member()
	return ok && t.resultGenericMethods[member]
}

// isTupleLiteralFor reports whether e is exactly a tuple literal
// `(a, b, ...)` whose arity matches the tuple type typ.
func (t *galaASTTransformer) isTupleLiteralFor(e exprSrc, typ transpiler.Type) bool {
	gen, ok := typ.(transpiler.GenericType)
	if !ok || !t.isTupleTypeName(gen.Base.String()) {
		return false
	}
	_, n := t.parenthesized(e)
	return n > 1 && n == len(gen.Params)
}

// isConstructionOf reports whether a call of name (see calleeOfCall) is a
// construction of a value of the generic type typ instantiates — of that
// struct (`Tag("x")`, `Pair[int](1)`, `geo.Tag(name = "x")` for `Tag[int]`),
// or through a companion Apply returning it (`Mk(1)` for a
// `Pair[int, string]` when `Mk[A, B]`'s Apply returns `Pair[A, B]`;
// `Left("x")` for an `Either[string, int]`). calleeOfCall rules out a value
// derived from one (`Tag("x").Rename()`).
func (t *galaASTTransformer) isConstructionOf(name string, typ transpiler.Type) bool {
	gen, ok := typ.(transpiler.GenericType)
	if !ok {
		return false
	}
	// `Tuple(a, b, c)` constructs the std tuple of its arity, `Tuple3`
	// (rewriteStdTupleIdent).
	if stripPackagePrefix(name) == transpiler.TypeTuple && isTupleTypeName(stripPackagePrefix(gen.Base.BaseName())) {
		return true
	}
	// Most result values call a function, not a type: that settles it before
	// the slot's type is resolved.
	resolved := t.resolveTypeMetaName(name)
	if resolved == "" {
		return false
	}
	// A generic alias of a struct (`Twin(1, 2)` for `type Twin[T any]
	// Pair[T]`) constructs that struct: its type arguments come from the
	// struct's (see aliasLiteralType).
	meta := t.typeMetas[resolved]
	if t.isGenericStructAlias(name, resolved, meta) {
		target, _ := t.lookupTypeAlias(name)
		want := t.resolveTypeMetaName(gen.Base.String())
		return want != "" && t.resolveTypeMetaName(t.followAliasChain(target).BaseName()) == want
	}
	// Compared by their metadata keys: the field map has both a bare and a
	// package-qualified key for a type of this package (`Q`, `units.Q`).
	if _, isStruct := t.structFields[resolved]; isStruct && stripPackagePrefix(name) == stripPackagePrefix(gen.Base.BaseName()) {
		return resolved == t.resolveTypeMetaName(gen.Base.String())
	}
	if meta == nil {
		return false
	}
	apply, hasApply := meta.Methods["Apply"]
	if !hasApply {
		return false
	}
	ret, ok := apply.ReturnType.(transpiler.GenericType)
	if !ok {
		return false
	}
	want := t.resolveTypeMetaName(gen.Base.String())
	return want != "" && t.resolveTypeMetaName(ret.Base.String()) == want
}

// calleeOfCall returns the callee of an expression that is exactly one call
// of a name, optionally package-qualified and with type arguments (`Tag("x")`,
// `geo.Tag[int](1)`, `parse()`), as written without its type arguments, and
// whether it has any type arguments and whether it passes no arguments; ""
// for anything else.
func calleeOfCall(e exprSrc) (name string, typeArgs, noArgs bool) {
	if p := e.solePostfix(); !p.ok() || p.hasCases() {
		return "", false, false
	}
	pe := patExpr{exprSrc: e}
	if c, ok := pe.callPattern(); ok {
		return c.head.primaryText(), c.hasTypeArgList(), len(c.args.list) == 0
	}
	if c, ok := pe.qualifiedCallPattern(); ok {
		return c.head.primaryText() + "." + c.ctor, c.hasTypeArgList(), len(c.args.list) == 0
	}
	return "", false, false
}

// bareValueName is the name e is, bare or package-qualified (`Vacant`,
// `geo.Vacant`), with no call, index or operator around it; "" for anything
// else.
func bareValueName(e exprSrc) string {
	if p := e.solePostfix(); !p.ok() || p.hasCases() {
		return ""
	}
	if name := e.bareIdent(); name != "" {
		return name
	}
	if pkg, name, ok := (patExpr{exprSrc: e}).qualifiedMember(); ok {
		return pkg + "." + name
	}
	return ""
}

// isResultGenericCall reports whether name (see calleeOfCall, called without
// type arguments) is a generic function whose result mentions one of its type
// parameters: the slot the call fills gives one only its result mentions
// (`parse()` for `func parse[T any]() Option[T]`), and one only untyped
// constant arguments bind (`Id(0)` in an `int64` slot), which Go would infer
// as the constant's default type (see injectFuncPhantomTypeArgs). It also
// gives every type parameter of a call with noArgs whose parameters all take
// their defaults (`val p Option[int] = pick()` for
// `func pick[T any](d Option[T] = None[T]()) Option[T]`).
func (t *galaASTTransformer) isResultGenericCall(name string, noArgs bool) bool {
	meta := t.getFunction(name)
	if meta == nil || len(meta.TypeParams) == 0 {
		return false
	}
	if noArgs && len(meta.ParamTypes) > 0 && len(meta.DefaultExprs) == len(meta.ParamTypes) {
		return true
	}
	mentioned := make(map[string]bool)
	t.collectReferencedParams(meta.ReturnType, meta.TypeParams, mentioned)
	return len(mentioned) > 0
}

// isGenericStructAlias reports whether name, resolving to the typeMetas key
// resolved with metadata meta, is a generic alias of a plain (not sealed)
// struct — a name with fields of its own is the struct, whatever local alias
// shares its bare name.
func (t *galaASTTransformer) isGenericStructAlias(name, resolved string, meta *transpiler.TypeMetadata) bool {
	if meta == nil || len(meta.TypeParams) == 0 || len(t.structFields[resolved]) > 0 {
		return false
	}
	target, isAlias := t.lookupTypeAlias(name)
	if !isAlias {
		return false
	}
	end := t.followAliasChain(target).BaseName()
	endMeta := t.getTypeMeta(t.resolveTypeMetaName(end))
	_, isStruct := t.structFields[t.resolveStructTypeName(end)]
	return endMeta != nil && !endMeta.IsSealed && isStruct
}

// unwrapImmutable is the single canonical unwrap helper for val-wrapped
// Immutable[T] values. Given an expression of type Immutable[T], it returns
// a .Get() call to produce the underlying T; otherwise it returns the
// expression unchanged (pure type names and non-Immutable values are
// pass-through). All transformer paths that need to read through an
// Immutable wrapper MUST route through this function — do not re-implement
// the logic inline.
func (t *galaASTTransformer) unwrapImmutable(expr ast.Expr) ast.Expr {
	if expr == nil {
		return nil
	}
	if paren, ok := expr.(*ast.ParenExpr); ok {
		return &ast.ParenExpr{
			X: t.unwrapImmutable(paren.X),
		}
	}

	// Don't unwrap if it's a type name (identifier or selector)
	if ident, ok := expr.(*ast.Ident); ok {
		// `nil` is a keyword, never a val, so it is never wrapped; asking for
		// its type (`err == nil` unwraps both operands) only finds none.
		if ident.Name == "nil" {
			return expr
		}
		if !t.isVal(ident.Name) && !t.isVar(ident.Name) {
			if !t.lookupTypeName(ident.Name).IsNil() {
				return expr
			}
			// Nor a function name, for the same reason. This arrives via
			// resolveIndexAccess: `ArrayOf[Tuple[bool, string]](...)` parses as
			// an index access, so the base is probed for an Immutable wrapper
			// on the way past. Asking is not free — a generic function's ident
			// resolves to NilType, which getExprTypeNameManual declines to
			// cache, so every such query re-runs the walk.
			//
			// getFunction is checked last: it builds a resolver and an imports
			// slice per call, so the cheap scope and type lookups go first.
			if t.getFunction(ident.Name) != nil {
				return expr
			}
		}
	}
	if sel, ok := expr.(*ast.SelectorExpr); ok {
		if xIdent, ok := sel.X.(*ast.Ident); ok {
			fullPath := xIdent.Name + "." + sel.Sel.Name
			if !t.isVal(fullPath) && !t.isVar(fullPath) {
				if !t.lookupTypeName(fullPath).IsNil() {
					return expr
				}
			}
		}
	}

	typeObj := t.getExprTypeName(expr)
	if t.isImmutableType(typeObj) {
		return &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   expr,
				Sel: ast.NewIdent(transpiler.MethodGet),
			},
		}
	}
	return expr
}
