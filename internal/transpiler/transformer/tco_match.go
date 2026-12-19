package transformer

import (
	"errors"
	"go/ast"
	"maps"
	"slices"

	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
)

// A match in tail position of a self-tail-recursive function.
//
// The self-tail-call loop (tco.go) lowers a trailing if-expression on its
// own, branch by branch. A trailing match, with its patterns, guards and
// bindings, is lowered by the match lowering instead, as statements (see
// hoisted_value.go) inside the loop body:
//
//	for {
//		{
//			_subj := xs
//			if <Cons pattern> {
//				h := ...; rest := ...   // fresh in each iteration
//				var _tmp_1 List[int] = rest
//				var _tmp_2 int = acc + h
//				xs, acc = _tmp_1, _tmp_2
//				continue
//			} else {
//				return acc
//			}
//		}
//	}
//
// The match stores its value in a variable no code declares (tailLoopTarget):
// a store of a value there is the function's `return` of it (tailReturn),
// and an arm's tail self call is a loop step (tailLoopStep), as is one in an
// if or match at an arm's tail, which store into the same variable. The
// subject, the guards and the pattern bindings are evaluated in each
// iteration, against that iteration's parameters.

// tailLoop is the match lowered as the body of tc's self-tail-call loop, and
// retType, tc's result type, which each of its loop steps is typed as.
type tailLoop struct {
	tc      *tailCtx
	retType transpiler.Type
}

// tailLoopTarget is the variable a match lowered as a loop body stores its
// value in (slot.hoist): never declared, as each store of it is a `return`.
const tailLoopTarget = "_tail_loop"

// errTailFallback reports that a match in tail position keeps the function's
// real recursion: the caller lowers it as a terminal value, as before.
var errTailFallback = errors.New("self tail call: keep the recursion")

// isTailHoist reports whether s is the slot of a value in tail position of
// the match lowered as the active self-tail-call loop.
func (t *galaASTTransformer) isTailHoist(s slot) bool {
	return t.tailLoop != nil && s.hoist == tailLoopTarget
}

// tailLoopForm reports whether e, the trailing value of a block filling the
// tail slot s (isTailHoist), is one the loop lowers in place: an if or a
// match, whose branches store into the slot, or a self call, a loop step.
func (t *galaASTTransformer) tailLoopForm(e exprSrc, s slot) bool {
	if !t.isTailHoist(s) || !e.ok() {
		return false
	}
	if t.ifIn(e).ok() || t.bareMatch(e).ok() {
		return true
	}
	_, ok := selfCall(e, t.tailLoop.tc.funcName, t.tailLoop.tc.typeParams())
	return ok
}

// tailLoopStep lowers e, a value filling the tail slot (isTailHoist), when
// it is a tail self call the loop can make a step (buildTailCallStep): to a
// placeholder standing for the step, which the store of the value takes in
// its place (storeValue). ok is false for any other value.
func (t *galaASTTransformer) tailLoopStep(e exprSrc) (ast.Expr, bool, error) {
	tc := t.tailLoop.tc
	stmts, ok, err := t.buildTailCallStep(e, tc)
	if err != nil || !ok {
		return nil, false, err
	}
	line, col := e.at().start()
	ph, err := t.hoistedResult(tailLoopTarget, stmts, t.tailLoop.retType, line, col)
	return ph, err == nil, err
}

// tailReturn is the store of value in target when target is the active
// loop's tail slot: the function's `return` of it.
func (t *galaASTTransformer) tailReturn(target string, value ast.Expr) (ast.Stmt, bool) {
	if t.tailLoop == nil || target != tailLoopTarget {
		return nil, false
	}
	return t.returnOrDiverge(t.wrapWithAssertion(value, t.tailLoop.tc.retType)), true
}

// buildTailMatch lowers m, a match in tail position of tc's function, to the
// statements of one iteration of its loop: terminal arms return, and tail
// self calls are loop steps. found reports whether it made a step. It returns
// errTailFallback where the loop cannot be: the lowering fails, a step ends
// up in a function literal (a `use` in an arm runs the arm in one, see
// scopeReleases), or a name declared on the way to a step is one the step
// relies on (shadowsStep), such as a pattern binding named like a parameter.
func (t *galaASTTransformer) buildTailMatch(m exprSrc, tc *tailCtx) ([]ast.Stmt, bool, error) {
	// What the trial records, in the transformer and in tc, is taken back
	// when the match keeps the recursion, and so is the scoped state a
	// failed lowering may leave set: the match is lowered again.
	first, carried := len(tc.steps), maps.Clone(tc.carried)
	undoImports, undo, restore := t.snapshotCodecImports(), t.snapshotTrialLowering(), t.captureScopedState()
	outer := t.tailLoop
	t.tailLoop = &tailLoop{tc: tc, retType: t.astTypeToTranspilerType(tc.retType)}
	defer func() { t.tailLoop = outer }()
	fallback := func() ([]ast.Stmt, bool, error) {
		restore()
		undoImports()
		undo()
		tc.steps, tc.carried = tc.steps[:first], carried
		return nil, false, errTailFallback
	}
	s := t.tailResultSlot(tc)
	s.hoist = tailLoopTarget
	expr, err := t.lowerAgainst(m, s, false)
	if err != nil {
		return fallback()
	}
	hv, ok := t.takeHoisted(expr)
	if !ok {
		return fallback()
	}
	steps := tc.steps[first:]
	if len(steps) == 0 {
		return hv.stmts, false, nil
	}
	if stepInFuncLit(hv.stmts, steps) || shadowsStep(stepScopeNames(hv.stmts, steps), tc) {
		return fallback()
	}
	// The subject, a guard or a binding may keep a parameter: it must be
	// that iteration's.
	for _, st := range hv.stmts {
		t.carryCaptured(st, tc, true)
	}
	return hv.stmts, true, nil
}

// exprHasTailSelfCall reports, without lowering anything, whether e has a
// self call of funcName with argc arguments in tail position: e itself, a
// branch of an if-expression e is (hasTailSelfCall), or an arm of a match e
// is (matchHasTailSelfCall).
func (t *galaASTTransformer) exprHasTailSelfCall(e exprSrc, funcName string, typeParams []string, argc int) bool {
	if nested := t.ifIn(e); nested.ok() {
		return t.hasTailSelfCall(nested, funcName, typeParams, argc)
	}
	if m := t.bareMatch(e); m.ok() {
		return t.matchHasTailSelfCall(m, funcName, typeParams, argc)
	}
	call, ok := selfCall(e, funcName, typeParams)
	return ok && len(call.args.list) == argc
}

// matchHasTailSelfCall is exprHasTailSelfCall of the arms of the match m: an
// arm's expression, or the trailing expression of its block. It reads the
// clauses without reporting them to the onNativeCase hook, as matchEscapes
// does.
func (t *galaASTTransformer) matchHasTailSelfCall(m postfixSrc, funcName string, typeParams []string, argc int) bool {
	for c := range galaparser.NativeKids(m.node, native.GalaKIND_caseClause) {
		cc := caseSrc{node: c}
		var e exprSrc
		if body, ok := cc.bodyStmt(); ok {
			e = body.exprSrc()
		} else if b := cc.bodyBlock(); b.ok() {
			if last, ok := b.lastStatement(); ok {
				e = last.valueExpr()
			}
		}
		if e.ok() && t.exprHasTailSelfCall(e, funcName, typeParams, argc) {
			return true
		}
	}
	return false
}

// stepInFuncLit reports whether one of steps is inside a function literal of
// stmts, however deep, where its `continue` would name no loop.
func stepInFuncLit(stmts []ast.Stmt, steps []*ast.AssignStmt) bool {
	found := false
	for _, st := range stmts {
		ast.Inspect(st, func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok && !found {
				ast.Inspect(lit.Body, func(m ast.Node) bool {
					a, ok := m.(*ast.AssignStmt)
					found = found || ok && slices.Contains(steps, a)
					return !found
				})
			}
			return !found
		})
	}
	return found
}

// holdsStep reports whether n holds one of steps outside function literals.
func holdsStep(n ast.Node, steps []*ast.AssignStmt) bool {
	return holdsOutsideFuncLit(n, func(m ast.Node) bool {
		a, ok := m.(*ast.AssignStmt)
		return ok && slices.Contains(steps, a)
	})
}

// stepScopeNames is the names declared, outside function literals, in each
// scope of stmts that holds one of steps: a statement list, an if's or
// switch's init, a type switch's binding. A step's assignments, temporaries
// and call would name those instead of the function's own (see shadowsStep).
func stepScopeNames(stmts []ast.Stmt, steps []*ast.AssignStmt) []string {
	var names []string
	var visit func(list []ast.Stmt)
	visit = func(list []ast.Stmt) {
		holding := slices.DeleteFunc(slices.Clone(list), func(st ast.Stmt) bool { return !holdsStep(st, steps) })
		if len(holding) == 0 {
			return
		}
		names = append(names, declaredNames(list)...)
		for _, st := range holding {
			switch st := st.(type) {
			case *ast.BlockStmt:
				visit(st.List)
			case *ast.LabeledStmt:
				visit([]ast.Stmt{st.Stmt})
			case *ast.IfStmt:
				visit(append(initStmts(st.Init), st.Body))
				if st.Else != nil {
					visit([]ast.Stmt{st.Else})
				}
			case *ast.SwitchStmt:
				visit(append(initStmts(st.Init), st.Body))
			case *ast.TypeSwitchStmt:
				visit(append(initStmts(st.Init, st.Assign), st.Body))
			case *ast.CaseClause:
				visit(st.Body)
			}
		}
	}
	visit(stmts)
	return names
}

// initStmts is the statements of stmts that are present, those an if or
// switch declares its names in before its body.
func initStmts(stmts ...ast.Stmt) []ast.Stmt {
	return slices.DeleteFunc(stmts, func(st ast.Stmt) bool { return st == nil })
}
