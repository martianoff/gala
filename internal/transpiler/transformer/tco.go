package transformer

import (
	"errors"
	"go/ast"
	"go/token"
	"maps"
	"slices"

	"martianoff/gala/internal/transpiler"
)

// NOTE (deferred forms): this slice detects tail self-calls on the parse tree
// (ifExprSrc, ifBranchSrc, callPat), before the normal lowering
// wraps an if-expression body in an IIFE (a `return self(...)` inside that
// closure would return from the closure, not the function, so a Go-AST
// post-pass would not see the tail call). A block body ending in such an if
// reuses the matcher after its leading statements; a match is lowered by the
// match lowering itself, as statements, with its tail self calls made loop
// steps (tco_match.go). Before adding the next form, decide whether to keep
// parallel matchers or pivot to a shared "expression body in tail-return
// position lowers to statements, then one Go-AST tail-call pass".

// tailCtx bundles the values that stay invariant across a single function's
// tail-recursion rewrite: the (un-mangled) self-call target name, the parameter
// names/types to reassign, and the declared return type used for assertions.
type tailCtx struct {
	funcName   string
	paramNames []string
	paramTypes []ast.Expr
	retType    ast.Expr
	// carried: the parameters a condition on the way to a loop step or a
	// tail-call argument captures (see carryCaptured), which get a variable
	// per iteration.
	carried map[string]bool
	// steps: the parameter reassignments of the loop steps, which assign a
	// carried parameter's carrier instead (see carryCapturedParams).
	steps []*ast.AssignStmt
	// generic is the function's metadata when it has type parameters, nil
	// otherwise (see instantiatesAnother).
	generic *transpiler.FunctionMetadata
}

// typeParams is the function's own type parameters, nil when it has none.
func (tc *tailCtx) typeParams() []string {
	if tc.generic == nil {
		return nil
	}
	return tc.generic.TypeParams
}

// tailResultSlot is the slot a terminal branch fills: the declared return
// type, as for transformExpressionBodiedFunction.
func (t *galaASTTransformer) tailResultSlot(tc *tailCtx) slot {
	if tc.retType == nil {
		return slot{}
	}
	return t.resultSlot(t.astTypeToTranspilerType(tc.retType))
}

// tryTransformSelfTailRecursion rewrites direct self-tail-recursion in an
// expression-bodied function whose body is an if-expression into a `for {}`
// loop, so deep recursion runs in constant stack space.
//
// Given a function like:
//
//	func factorial(n int, acc int) int = if (n <= 0) acc else factorial(n - 1, n * acc)
//
// it produces the semantic equivalent of:
//
//	func factorial(n int, acc int) int {
//		for {
//			if n <= 0 {
//				return acc
//			} else {
//				var _tmp_1 int = n - 1   // temp names come from the transformer's gensym
//				var _tmp_2 int = n * acc
//				n, acc = _tmp_1, _tmp_2
//				continue
//			}
//		}
//	}
//
// The tail self-call's argument expressions are all evaluated into temporaries
// using the OLD parameter values before any parameter is reassigned, so a call
// like factorial(n-1, n*acc) reads the original n for both arguments. A
// parameter that something in the iteration may keep (see carryCaptured) gets
// a variable per iteration instead, which the steps pass on through a carrier
// (see carryCapturedParams). A closure in a tail-call argument keeps that call
// a real call.
//
// It returns (loopBody, true, nil) when the rewrite applies. It returns
// (nil, false, nil) when the function does not match the supported pattern —
// the caller then falls back to the normal lowering, leaving behavior
// unchanged. Only a genuine tail self-call (the entire branch value is the
// self-call) is rewritten; non-tail recursion such as `n * factorial(n-1)` is
// left untouched.
//
// This slice deliberately supports only plain functions (no receiver — the
// caller must guard on that) whose body is an if-expression with
// single-expression branches, or a match (buildTailMatch); a block body
// ending in one is tryTransformBlockSelfTailRecursion's. A tail self-call
// hidden only inside a *block* branch (`if (c) { self(...) } else acc`) is not
// detected. Receiver/generic-method forms and mutual recursion are not
// handled here and fall through to the normal lowering, as does a
// generic self-call whose arguments infer another instantiation (see
// instantiatesAnother).
func (t *galaASTTransformer) tryTransformSelfTailRecursion(
	body exprSrc,
	funcName string,
	funcType *ast.FuncType,
) (*ast.BlockStmt, bool, error) {
	// The body must be a bare if-expression or match. A match of a function
	// with Go results keeps the plain lowering, which checks each arm's
	// value as one of them (lowerGoResultsValue).
	if !t.ifIn(body).ok() && (!t.bareMatch(body).ok() || t.returnSlot.goResults != nil) {
		return nil, false, nil
	}
	tc, ok := t.newTailCtx(funcName, funcType)
	// Cheap syntactic gate: only pay for the full branch lowering when a tail
	// self-call actually exists. Without this, every if-expression-bodied plain
	// function — the common case in a functional language — would have its
	// condition and terminal branches transformed here and then thrown away when
	// no tail call is found, only to be transformed a second time by the normal
	// lowering fallback. exprHasTailSelfCall walks the parse tree without
	// transforming anything.
	if !ok || !t.exprHasTailSelfCall(body, funcName, tc.typeParams(), len(tc.paramNames)) {
		return nil, false, nil
	}

	// What the trial lowering records is taken back when the rewrite does not
	// apply, as the normal lowering lowers the body again.
	undoImports, undo := t.snapshotCodecImports(), t.snapshotTrialLowering()
	stmts, found, err := t.buildTailExprBranch(body, tc)
	if err != nil {
		return nil, false, err
	}
	// Defensive: the syntactic gate said a tail self-call exists, but the full
	// pass can still reject it (e.g. named/spread args, or a match that keeps
	// the recursion) — fall back cleanly.
	if !found {
		undoImports()
		undo()
		return nil, false, nil
	}

	// The loop body is the function's expression body run once per call, so
	// it is led by the expression's marker: one above `for {` alone would let
	// the statements inside count on from it.
	loop := &ast.ForStmt{
		Body: &ast.BlockStmt{List: t.markExprStmts(body, stmts...)},
	}
	return &ast.BlockStmt{List: t.carryCapturedParams(loop, tc, t.exprMark(body))}, true, nil
}

// newTailCtx is the tailCtx of the function funcName of type funcType, and
// false when its parameters rule the rewrite out: none, a variadic one, or a
// field declaring several names.
func (t *galaASTTransformer) newTailCtx(funcName string, funcType *ast.FuncType) (*tailCtx, bool) {
	// Only simple, non-variadic, single-name parameters are supported;
	// anything else disables the rewrite.
	if funcType.Params == nil {
		return nil, false
	}
	paramNames := make([]string, 0, len(funcType.Params.List))
	paramTypes := make([]ast.Expr, 0, len(funcType.Params.List))
	for _, f := range funcType.Params.List {
		if len(f.Names) != 1 {
			return nil, false
		}
		if _, isVariadic := f.Type.(*ast.Ellipsis); isVariadic {
			return nil, false
		}
		paramNames = append(paramNames, f.Names[0].Name)
		paramTypes = append(paramTypes, f.Type)
	}
	if len(paramNames) == 0 {
		return nil, false
	}

	// The function's own type parameters, which a self-call may write as its
	// type arguments (`desc[T](n - 1, v)`).
	var generic *transpiler.FunctionMetadata
	if funcType.TypeParams != nil {
		if fm, ok := t.functionByName(funcName); ok && len(fm.TypeParams) > 0 {
			generic = fm
		}
	}

	// Terminal branches are lowered against the declared return type, matching
	// transformExpressionBodiedFunction.
	var retType ast.Expr
	if funcType.Results != nil && len(funcType.Results.List) > 0 {
		retType = funcType.Results.List[0].Type
	}
	return &tailCtx{
		funcName:   funcName,
		paramNames: paramNames,
		paramTypes: paramTypes,
		retType:    retType,
		carried:    map[string]bool{},
		generic:    generic,
	}, true
}

// tryTransformBlockSelfTailRecursion is tryTransformSelfTailRecursion for a
// block body whose trailing statement is an if-expression or match with a
// tail self-call, after leading statements:
//
//	func f(n int, acc int) int {
//		val step = n % 3
//		if (n <= 0) acc else f(n - 1, acc + step)
//	}
//
// becomes a `for {}` loop whose body is the whole block: the leading
// statements run again in each iteration, as in each call of the recursion,
// and the trailing if or match is lowered as the expression body's is. A parameter
// that something in the leading statements may keep (a closure reading it,
// its address, a method value over it; see carryCaptured) gets a variable per
// iteration, as one a condition on the way to a loop step keeps does.
//
// It returns (nil, false, nil), for the normal lowering to take over, where the
// expression body's rewrite would, and for a block with a `bind` or with a
// leading statement declaring a name the loop step relies on (see
// shadowsStep): the step would assign that binding instead of the parameter,
// call it instead of the function, or name it instead of a type.
func (t *galaASTTransformer) tryTransformBlockSelfTailRecursion(
	block blockSrc,
	funcName string,
	funcType *ast.FuncType,
) (*ast.BlockStmt, bool, error) {
	stmts := block.statements()
	if len(stmts) == 0 {
		return nil, false, nil
	}
	// An `also` only follows a `bind`, so this rules out both.
	if slices.ContainsFunc(stmts, func(st stmtSrc) bool { return st.kind == stmtBind }) {
		return nil, false, nil
	}
	tail := stmts[len(stmts)-1].valueExpr()
	if !t.ifIn(tail).ok() && !t.bareMatch(tail).ok() {
		return nil, false, nil
	}
	tc, ok := t.newTailCtx(funcName, funcType)
	if !ok || !t.exprHasTailSelfCall(tail, funcName, tc.typeParams(), len(tc.paramNames)) {
		return nil, false, nil
	}

	// Lowered as lowerBlock lowers the block: the leading statements in its
	// scope, each discarding its value, and the trailing if as the loop's.
	// What they record is taken back when the rewrite does not apply, as the
	// normal lowering lowers them again.
	undoImports, undo := t.snapshotCodecImports(), t.snapshotTrialLowering()
	t.pushScope()
	body, err := walkBlock(t, stmts, func(e blockEnd) ([]ast.Stmt, error) {
		if shadowsStep(declaredNames(e.lowered), tc) {
			return nil, nil
		}
		last, found, err := t.buildTailExprBranch(tail, tc)
		if err != nil || !found {
			return nil, err
		}
		// Each leading statement runs on the way to a loop step: what it
		// keeps of a parameter must be that iteration's.
		for _, st := range e.lowered {
			t.carryCaptured(st, tc, true)
		}
		return append(e.marked(), last...), nil
	})
	t.popScope()
	if err != nil {
		return nil, false, err
	}
	if body == nil {
		undoImports()
		undo()
		return nil, false, nil
	}
	loop := &ast.ForStmt{Body: &ast.BlockStmt{List: body}}
	return &ast.BlockStmt{List: t.carryCapturedParams(loop, tc, t.startMark(stmts[0].at))}, true, nil
}

// shadowsStep reports whether declared, the names a block body's leading
// statements declare, holds one a loop step of tc refers to: a parameter it
// assigns, the function its tail call names, a type parameter, or a name in
// a parameter or result type it writes in its temporaries and conversions.
func shadowsStep(declared []string, tc *tailCtx) bool {
	if len(declared) == 0 {
		return false
	}
	hit := func(name string) bool { return slices.Contains(declared, name) }
	if slices.ContainsFunc(tc.paramNames, hit) || hit(tc.funcName) || slices.ContainsFunc(tc.typeParams(), hit) {
		return true
	}
	if tc.retType != nil && namesAny(tc.retType, declared) {
		return true
	}
	return slices.ContainsFunc(tc.paramTypes, func(typ ast.Expr) bool { return namesAny(typ, declared) })
}

// declaredNames are the names stmts declare in their own scope: `n := ...`,
// `var n ...` and `type n ...`.
func declaredNames(stmts []ast.Stmt) []string {
	var names []string
	for _, st := range stmts {
		switch s := st.(type) {
		case *ast.AssignStmt:
			if s.Tok == token.DEFINE {
				for _, l := range s.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						names = append(names, id.Name)
					}
				}
			}
		case *ast.DeclStmt:
			if gd, ok := s.Decl.(*ast.GenDecl); ok {
				for _, spec := range gd.Specs {
					for _, id := range specNames(spec) {
						names = append(names, id.Name)
					}
				}
			}
		}
	}
	return names
}

// hasTailSelfCall reports — without transforming anything — whether the
// if-expression has a call to funcName with arity argc in tail position,
// written with no type arguments or with exactly typeParams. It
// mirrors the tail positions buildTailBranch rewrites (single-expression
// branches, nested if-expressions and matches, see exprHasTailSelfCall; block
// branches are not considered), so it
// is a conservative gate: true means "attempt the rewrite," false means "there
// is definitely no tail self-call to rewrite."
func (t *galaASTTransformer) hasTailSelfCall(ifExpr ifExprSrc, funcName string, typeParams []string, argc int) bool {
	for _, b := range ifExpr.branches() {
		if t.branchHasTailSelfCall(b, funcName, typeParams, argc) {
			return true
		}
	}
	return false
}

// branchHasTailSelfCall is the per-branch half of hasTailSelfCall.
func (t *galaASTTransformer) branchHasTailSelfCall(b ifBranchSrc, funcName string, typeParams []string, argc int) bool {
	e := b.expr()
	if !e.ok() {
		return false // block branch: not detected in this slice
	}
	return t.exprHasTailSelfCall(e, funcName, typeParams, argc)
}

// selfCall is the call e is when it calls funcName by its bare name, with no
// type arguments or with exactly typeParams, the function's own, in order
// (`desc[T](n - 1, v)` inside `desc[T]`, the same instantiation), and false
// when e is anything else. A call with a match on its result
// (`f(args) match { ... }`) is not one: the match, not the call, is in tail
// position.
func selfCall(e exprSrc, funcName string, typeParams []string) (callPat, bool) {
	call, ok := patExpr{exprSrc: e}.callPattern()
	if !ok || call.head.hasCases() || call.head.primaryIdent() != funcName {
		return callPat{}, false
	}
	if call.hasTypeArgList() && !ownTypeArgs(call, typeParams) {
		return callPat{}, false
	}
	return call, true
}

// ownTypeArgs reports whether call's type arguments are exactly typeParams,
// each written as its bare name, in order.
func ownTypeArgs(call callPat, typeParams []string) bool {
	args := call.typeArgs.typeArgs()
	return len(args) > 0 && slices.EqualFunc(args, typeParams, func(a exprSrc, tp string) bool { return a.bareIdent() == tp })
}

// instantiatesAnother reports whether call, a self-call of the generic
// function tc.generic, binds one of its type parameters to another type than
// itself: `show(n - 1, s"<$v>")` inside `show[T]` calls show[string], another
// function, which the loop cannot become. A binding a typed argument makes
// counts. So does one only an untyped constant makes where no constant of its
// kind is assignable to the type parameter: under `any` or `comparable`, or a
// constraint some type of whose type set cannot hold it (a string under
// `cmp.Ordered`). The call then infers the constant's default type
// (`show(n - 1, "x")` calls show[string]).
//
// Where every type of the set may hold the constant, Go's call still infers
// its default type (`desc(n - 1, 1)` inside `desc[T Number]` calls desc[int],
// whatever T is). defaults is then each type parameter the constants bind,
// mapped to that type, when the call as written builds: every default type
// satisfies its constraint, the result names none of the type parameters (a
// sum[int] is no sum[T] to return), and the arguments bind every type
// parameter. The step loops only where the type parameters already are those
// types (see guardDefaultStep), so tail calls binding one to different
// default types (`alt(n - 1, 1)` and `alt(n - 1, 2.5)`) each loop where the
// step stays in its instantiation and call the other one where it does
// not, as Go's calls do. Where Go's call would not build (`1` under
// `~int64`, a result of type T, a type parameter no argument binds, a
// constraint whose type data is missing) defaults is nil and the call stays a
// loop step, as it builds.
func (t *galaASTTransformer) instantiatesAnother(call callPat, tc *tailCtx) (another bool, defaults map[string]transpiler.Type) {
	fm := tc.generic
	// Its own type arguments, written, make it this very function: an
	// untyped constant then fills the type parameter, as in any call of it.
	if fm == nil || call.hasTypeArgList() {
		return false, nil
	}
	args := t.callArgs(call.args, fm.ParamNames)
	for _, a := range args {
		// A lambda filling a bare type parameter makes it a function type,
		// which is no type parameter of this one.
		if pi := paramIndex(a.slot, fm.ParamTypes, fm.Variadic); pi >= 0 && a.lambda.ok() && slices.Contains(fm.TypeParams, fm.ParamTypes[pi].String()) {
			return true, nil
		}
	}
	typed := map[string]transpiler.Type{}
	inferred := t.inferTypeArgsFromNonLambdaArgs(fm.TypeParams, fm.ParamTypes, fm.TypeParamConstraints, nil, fm.Variadic, args, typed)
	for tp, typ := range typed {
		if typ.String() != tp {
			return true, nil
		}
	}
	builds := fm.ReturnType != nil
	for tp, typ := range inferred {
		if _, byTyped := typed[tp]; byTyped || transpiler.IsUnusable(typ) || typ.String() == tp {
			continue
		}
		c := fm.TypeParamConstraints[tp]
		if !transpiler.IsInterfaceConstraint(c) || t.rejectsConstOf(c, typ) {
			return true, nil
		}
		if defaults == nil {
			defaults = map[string]transpiler.Type{}
		}
		defaults[tp] = typ
		// Not a return: a later type parameter whose constant its set
		// rejects still makes the call another function.
		builds = builds && t.defaultSatisfies(c, typ)
	}
	if !builds || len(defaults) == 0 {
		return false, nil
	}
	keys := slices.Collect(maps.Keys(defaults))
	if typeMentionsTypeParam(fm.ReturnType, keys) {
		return false, nil
	}
	// A parameter of another type naming one (`xs []T`) bound nothing: its
	// argument is of a type the inference could not tell, which may bind T
	// to T in Go's call, as it binds a T parameter's.
	for _, pt := range fm.ParamTypes {
		if defaults[pt.String()] == nil && typeMentionsTypeParam(pt, keys) {
			return false, nil
		}
	}
	// Go's call infers every type parameter from its arguments, or it does
	// not build (an Option[V] result whose V no argument binds). A constraint
	// naming a constant-bound one (`S SliceOf[E]`) binds that one through the
	// other's argument before the constant does (E to E for an `s S`): the
	// call is then this very function.
	for _, tp := range fm.TypeParams {
		if defaults[tp] != nil {
			continue
		}
		if _, byTyped := typed[tp]; !byTyped || typeMentionsTypeParam(fm.TypeParamConstraints[tp], keys) {
			return false, nil
		}
	}
	return false, defaults
}

// openTypeParams names the type parameters of tc.generic that call, a self
// call instantiatesAnother does not tell to be of another instantiation, may
// still bind to another type than itself: all but one a typed argument binds
// to itself (`d` for a `d T`), and one no argument binds that the result
// names, which the value the call fills gives. None for a call that writes
// its own type arguments. `desc(n - 1, 1, None())` for `(n int, d T, acc
// Option[T])` is a desc[int] whatever T is, so its None() is no None[T]().
func (t *galaASTTransformer) openTypeParams(call callPat, tc *tailCtx) []string {
	fm := tc.generic
	if fm == nil || call.hasTypeArgList() {
		return nil
	}
	typed := map[string]transpiler.Type{}
	inferred := t.inferTypeArgsFromNonLambdaArgs(fm.TypeParams, fm.ParamTypes, fm.TypeParamConstraints, nil, fm.Variadic, t.callArgs(call.args, fm.ParamNames), typed)
	return slices.DeleteFunc(slices.Clone(fm.TypeParams), func(tp string) bool {
		if typ := typed[tp]; typ != nil {
			return typ.String() == tp
		}
		_, byConst := inferred[tp]
		return !byConst && fm.ReturnType != nil && typeMentionsTypeParam(fm.ReturnType, []string{tp})
	})
}

// plainArgs reports whether every argument of call is a positional
// expression: no named, spread or lambda argument, which keep a tail call a
// real call (see buildTailCallStep).
func (t *galaASTTransformer) plainArgs(call callPat) bool {
	for _, a := range call.args.list {
		if a.named() {
			return false
		}
		v, err := t.argContent(a)
		if err != nil || v.lambda.ok() || v.spread || !v.expr.ok() {
			return false
		}
	}
	return true
}

// rejectsConstOf reports whether no untyped constant whose default type is
// typ fills a type parameter the Go constraint c constrains: some type of
// c's type set cannot hold a constant of that kind (GoTypeData.RejectsConsts).
func (t *galaASTTransformer) rejectsConstOf(c, typ transpiler.Type) bool {
	data := t.goConstraintData(c)
	if data == nil {
		return false
	}
	var kind transpiler.ConstKinds
	switch name := typ.String(); {
	case name == "bool":
		kind = transpiler.ConstBool
	case name == "string":
		kind = transpiler.ConstString
	case isConstantNumericType(name):
		kind = transpiler.ConstNumeric
	}
	return data.RejectsConsts&kind != 0
}

// defaultSatisfies reports whether typ, the default type of an untyped
// constant, satisfies the Go constraint c (GoTypeData.SatisfiedByDefaults).
// False when that is not known.
func (t *galaASTTransformer) defaultSatisfies(c, typ transpiler.Type) bool {
	data := t.goConstraintData(c)
	return data != nil && data.SatisfiedByDefaults&transpiler.ConstDefaultOf(typ.String()) != 0
}

// buildTailIfStmt lowers an if-expression into an *ast.IfStmt whose branches are
// either tail-call loop steps, terminal returns, or further nested if
// statements. The bool reports whether a tail self-call was found anywhere in
// the tree.
func (t *galaASTTransformer) buildTailIfStmt(
	ifExpr ifExprSrc,
	tc *tailCtx,
) (*ast.IfStmt, bool, error) {
	cond, err := t.lowerExpr(ifExpr.cond())
	if err != nil {
		return nil, false, err
	}

	branches := ifExpr.branches()
	thenBody, thenFound, err := t.buildTailBranch(branches[0], tc)
	if err != nil {
		return nil, false, err
	}
	elseBody, elseFound, err := t.buildTailBranch(branches[1], tc)
	if err != nil {
		return nil, false, err
	}

	// A closure over a parameter in the condition of an if that leads to a
	// loop step (or a method value over it, or its address) would reach the
	// loop-carried variable, which that step reassigns, so the parameter
	// gets a variable per iteration. A condition only on the way to returns is evaluated in the
	// last iteration, so it needs none.
	found := thenFound || elseFound
	if found {
		t.carryCaptured(cond, tc, true)
	}

	return &ast.IfStmt{
		Cond: cond,
		Body: &ast.BlockStmt{List: thenBody},
		Else: &ast.BlockStmt{List: elseBody},
	}, found, nil
}

// buildTailBranch lowers a single if-expression branch. A single-expression
// branch is inspected for (a) a nested if-expression, (b) a direct tail
// self-call, or (c) a terminal value that becomes a `return`. Block branches
// are treated as terminal returns via the shared branch transform.
func (t *galaASTTransformer) buildTailBranch(
	branch ifBranchSrc,
	tc *tailCtx,
) ([]ast.Stmt, bool, error) {
	if e := branch.expr(); e.ok() {
		stmts, found, err := t.buildTailExprBranch(e, tc)
		if err != nil {
			return nil, false, err
		}
		// The branch's statements sit on their own Go lines below the `if`, so
		// they are led by the marker of the expression they lower.
		return t.markExprStmts(e, stmts...), found, nil
	}

	// Block branch: reuse the shared branch transform and append a terminal
	// return when it does not already terminate. Tail self-calls hidden inside
	// block branches are not detected in this slice.
	b, err := t.lowerIfExprBranch(branch, t.tailResultSlot(tc))
	if err != nil {
		return nil, false, err
	}
	if b.noValue && !t.leaves(b.stmts) {
		return nil, false, t.noValueBranchError(branch.at())
	}
	if b.needsValueReturn() {
		return b.withValue(&ast.ReturnStmt{Results: []ast.Expr{t.wrapWithAssertion(b.expr, tc.retType)}}), false, nil
	}
	return b.stmts, false, nil
}

// buildTailExprBranch is buildTailBranch for a branch that is the expression e.
func (t *galaASTTransformer) buildTailExprBranch(e exprSrc, tc *tailCtx) ([]ast.Stmt, bool, error) {
	// Nested if-expression: recurse so `if a x else if b self(...) else y`
	// keeps the tail self-call in tail position.
	if nested := t.ifIn(e); nested.ok() {
		ifStmt, found, err := t.buildTailIfStmt(nested, tc)
		if err != nil {
			return nil, false, err
		}
		return []ast.Stmt{ifStmt}, found, nil
	}
	// A match with a tail self-call in an arm is lowered by the match
	// lowering, as statements (buildTailMatch). One that keeps the recursion
	// is a terminal value, below, as before: the other branches still loop.
	// So is one in a function with Go results, whose arm values the plain
	// lowering checks as such (lowerGoResultsValue).
	if m := t.bareMatch(e); m.ok() && t.returnSlot.goResults == nil &&
		t.matchHasTailSelfCall(m, tc.funcName, tc.typeParams(), len(tc.paramNames)) {
		stmts, found, err := t.buildTailMatch(e, tc)
		if !errors.Is(err, errTailFallback) {
			return stmts, found, err
		}
	}

	// Direct tail self-call.
	if stmts, ok, err := t.buildTailCallStep(e, tc); err != nil {
		return nil, false, err
	} else if ok {
		return stmts, true, nil
	}

	// Terminal value: return it.
	value, err := t.lowerResultAgainst(e, t.tailResultSlot(tc), false)
	if err != nil {
		return nil, false, err
	}
	if stmt, ok := t.divergingStmt(value); ok {
		return []ast.Stmt{stmt}, false, nil
	}
	value = t.wrapWithAssertion(value, tc.retType)
	return []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{value}}}, false, nil
}

// buildTailCallStep detects whether e is a direct call to tc.funcName with an
// argument count matching the parameters, and if so emits the loop-step
// statements: evaluate every argument into a temporary using the OLD parameter
// values, assign the temporaries back to the parameters simultaneously, then
// `continue`. Returns ok=false (with no statements) when e is not a supported
// tail self-call, so the caller can treat it as a terminal value.
func (t *galaASTTransformer) buildTailCallStep(
	e exprSrc,
	tc *tailCtx,
) ([]ast.Stmt, bool, error) {
	// The call target must be exactly the enclosing function's (un-mangled)
	// name, with no type arguments or its own (self[T](...)).
	call, ok := selfCall(e, tc.funcName, tc.typeParams())
	if !ok {
		return nil, false, nil
	}
	args := call.args.list
	if len(args) != len(tc.paramNames) {
		return nil, false, nil
	}
	// Only plain positional expression arguments are supported.
	if !t.plainArgs(call) {
		return nil, false, nil
	}
	// The parameter names that hide a type or package in the body: those
	// name hygiene does not rename (an `int` parameter becomes `_gala_int`).
	hiding := slices.DeleteFunc(slices.Clone(tc.paramNames), shadowsGeneratedName)
	another, defaults := t.instantiatesAnother(call, tc)
	if another {
		return nil, false, nil
	}
	open := t.openTypeParams(call, tc)
	lowered := make([]ast.Expr, len(args))
	// nilThunk[i]: the argument is a `nil` lifted into a thunk (see
	// lowerTailArg), which captures nothing.
	nilThunk := make([]bool, len(args))
	hidden := make([]bool, len(args))
	// bound[i]: the type parameter the constants bind that parameter i is
	// of, "" for any other parameter.
	bound := make([]string, len(args))
	for i, a := range args {
		v, err := t.argContent(a)
		if err != nil {
			return nil, false, err
		}
		nilThunk[i] = t.isParenthesizedNil(v.expr)
		t.nativeShape(v.expr.node, "tail call")
		paramType := t.astTypeToTranspilerType(tc.paramTypes[i])
		// A parameter whose type names a type parameter the call may bind to
		// another type types no argument.
		isOpen := typeMentionsTypeParam(paramType, open)
		// Nor does one whose type another parameter hides: it could not be
		// spelled in the body.
		hidden[i] = namesAny(tc.paramTypes[i], hiding)
		undoImports, undo := t.snapshotCodecImports(), t.snapshotTrialLowering()
		arg, err := t.lowerTailArg(v.expr, paramType, !hidden[i] && !isOpen, hiding)
		// An argument only that type would type (`None()` or `(1, 2)` for an
		// Option[T] or a Tuple[T, T], a constant for a func() T) keeps the
		// real call, which types it by the instantiation it is of.
		if isOpen && t.untypedAlone(v.expr, arg, paramType, open, err) {
			undoImports()
			undo()
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		// The argument rebinds the parameter: a nil, or a pointer that may be
		// nil, never fills a Ptr parameter.
		if err := t.checkSlotFill(arg, paramType, v.expr.at()); err != nil {
			return nil, false, err
		}
		if asserted := t.wrapWithAssertion(arg, tc.paramTypes[i]); asserted != arg {
			// The assertion spells the parameter's type in the body; where a
			// parameter hides it, keep the real recursion.
			if hidden[i] {
				return nil, false, nil
			}
			arg = asserted
		}
		lowered[i] = arg
		if id, ok := tc.paramTypes[i].(*ast.Ident); ok && defaults[id.Name] != nil {
			bound[i] = id.Name
			// Each such argument is a constant: one the inference could not
			// type (a Go call's result) may be a T, which makes the call this
			// very function, kept a plain loop step.
			if !t.isUntypedConstArg(arg) {
				defaults = nil
			}
		}
	}
	// The guard and the step spell `any`, the default types and the type
	// parameters, which a binding or type of the package or a parameter may
	// name: the call is then the call alone, as Go's call names none of
	// them.
	if len(defaults) > 0 {
		shadowed := t.namesSomethingElse("any")
		for tp, d := range defaults {
			shadowed = shadowed || slices.Contains(hiding, tp) || t.namesSomethingElse(d.String())
		}
		if shadowed {
			return nil, false, nil
		}
	}

	rhsExprs := make([]ast.Expr, len(args)) // what each parameter is assigned
	stmts := make([]ast.Stmt, 0, len(args)+2)
	for i, arg := range lowered {
		// A constant of a type parameter the constants bind goes in as its
		// default type (`1` as a float64 beside a `2.5`) through any: a
		// constant only some types of the set hold (`2.5` under
		// `~int | ~float64`) is no T for Go, though the guard runs the step
		// only where T is that type (see guardDefaultStep), so the assertion
		// holds.
		if tp := bound[i]; tp != "" && defaults != nil {
			def := &ast.CallExpr{Fun: ast.NewIdent(defaults[tp].String()), Args: []ast.Expr{arg}}
			arg = &ast.TypeAssertExpr{X: &ast.CallExpr{Fun: ast.NewIdent("any"), Args: []ast.Expr{def}}, Type: ast.NewIdent(tp)}
		}
		// A tail call whose argument lowers to a function literal (a lambda,
		// a by-name value, an if-expression or match) is not rewritten: it
		// stays a real call, the normal lowering.
		// A `nil` lifted into a thunk returning nil (see lowerTailArg)
		// captures nothing and keeps the loop.
		if containsFuncLit(arg) && !nilThunk[i] {
			return nil, false, nil
		}
		// A method value over a parameter (`c.Count`) or its address binds
		// the parameter where it stands: the parameter gets a variable per
		// iteration (see carryCapturedParams).
		t.carryCaptured(arg, tc, false)
		// Use the package gensym so temps can't collide with a user identifier
		// and participate in the shared `_tmp_*` internal-temp convention.
		// The temporary has the parameter's type: `:=` would give an
		// untyped constant argument (`5`, `1 << i`) its default type, which
		// the parameter may not accept (#1426). The type is spelled inside
		// the body, where it cannot be when it names any parameter (a
		// parameter hides a type or package of its name: `state state`,
		// `time time.Duration`, or `fmt int` beside `s fmt.Stringer`). Such
		// an argument goes straight into the parameter assignment when it is
		// a literal or an untyped constant expression of literals (`1 << 3`,
		// #1633): it neither panics nor depends on when it runs, and there it
		// takes the parameter's type. Otherwise (`1 << n` too) it keeps a `:=`
		// temporary.
		if hidden[i] {
			if isLiteralExpr(arg) || isLiteralConstExpr(arg) {
				rhsExprs[i] = arg
				continue
			}
			tmp := t.nextTempVar()
			rhsExprs[i] = ast.NewIdent(tmp)
			stmts = append(stmts, &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(tmp)}, Tok: token.DEFINE, Rhs: []ast.Expr{arg}})
			continue
		}
		tmp := t.nextTempVar()
		rhsExprs[i] = ast.NewIdent(tmp)
		stmts = append(stmts, seqVarDecl(tmp, tc.paramTypes[i], arg))
	}

	// Simultaneous reassignment of every parameter from its temporary (or
	// its literal argument).
	lhs := make([]ast.Expr, len(tc.paramNames))
	rhs := make([]ast.Expr, len(tc.paramNames))
	for i := range tc.paramNames {
		param := ast.NewIdent(tc.paramNames[i])
		if shadowsGeneratedName(param.Name) {
			t.recordLocalRef(param)
		}
		lhs[i] = param
		rhs[i] = rhsExprs[i]
	}
	step := &ast.AssignStmt{Lhs: lhs, Tok: token.ASSIGN, Rhs: rhs}
	tc.steps = append(tc.steps, step)
	stmts = append(stmts, step, &ast.BranchStmt{Tok: token.CONTINUE})
	if len(defaults) > 0 {
		return t.guardDefaultStep(e, tc, stmts, defaults)
	}
	return stmts, true, nil
}

// guardDefaultStep is the tail call e whose type parameters only constants
// bind, to defaults (see instantiatesAnother): the loop step stmts where each
// type parameter already is its default type, as the call Go makes is then
// this very function, and that call where it is not. So `desc(n - 1, 1)`
// inside `desc[T Number]` is
//
//	if any((*T)(nil)) == any((*int)(nil)) { <step> }
//	return desc(n-1, 1)
//
// which runs desc[int] once from a desc[float64] and loops there.
func (t *galaASTTransformer) guardDefaultStep(e exprSrc, tc *tailCtx, stmts []ast.Stmt, defaults map[string]transpiler.Type) ([]ast.Stmt, bool, error) {
	call, err := t.lowerResultAgainst(e, t.tailResultSlot(tc), false)
	if err != nil {
		return nil, false, err
	}
	ret := &ast.ReturnStmt{Results: []ast.Expr{t.wrapWithAssertion(call, tc.retType)}}
	var same []ast.Expr
	for _, tp := range slices.Sorted(maps.Keys(defaults)) {
		same = append(same, &ast.BinaryExpr{X: nilPtrAsAny(tp), Op: token.EQL, Y: nilPtrAsAny(defaults[tp].String())})
	}
	return []ast.Stmt{&ast.IfStmt{Cond: andAll(same), Body: &ast.BlockStmt{List: stmts}}, ret}, true, nil
}

// nilPtrAsAny is `any((*typ)(nil))`: two such values are equal exactly when
// their types are identical.
func nilPtrAsAny(typ string) ast.Expr {
	ptr := &ast.CallExpr{Fun: &ast.ParenExpr{X: &ast.StarExpr{X: ast.NewIdent(typ)}}, Args: []ast.Expr{ast.NewIdent("nil")}}
	return &ast.CallExpr{Fun: ast.NewIdent("any"), Args: []ast.Expr{ptr}}
}

// lowerTailArg lowers e, a tail call's argument for a parameter of type
// paramType. A generic call, a construction or `None()` takes its type
// arguments from that type, as in any other call (takesTailSlot); with typed
// false the type says nothing here (see buildTailCallStep). Anything else is
// lowered on its own.
//
// For a function parameter, a `_` placeholder expression becomes its lambda
// and a by-name value (see byNameValue) is lifted into its thunk, as in any
// call; either is a closure, which keeps the call a real call. A `nil` is
// lowered as a call lowers it: for a func() R whose R can be nil, a thunk
// returning nil, which captures nothing and so keeps the loop; else the nil
// function. Where that thunk spells a name one of hiding (the parameters that
// hide a type or package) names, it could not be written in the body, and the
// nil is passed as it is. Any other value is passed on as it is.
func (t *galaASTTransformer) lowerTailArg(e exprSrc, paramType transpiler.Type, typed bool, hiding []string) (ast.Expr, error) {
	// Every type parameter paramType names is the function's own.
	in := slot{typ: paramType, enclosingTypeParams: true}
	ft := t.resolveTranspilerTypeAsFuncType(paramType)
	if ft == nil {
		if typed && (t.needsExpectedType(e) || t.takesTailSlot(e, paramType)) {
			return t.transformArgument(e, in, false)
		}
		return t.lowerExpr(e)
	}
	if typed && (t.needsExpectedType(e) || t.takesTailSlot(e, paramType)) || len(newPlaceholderTakes(e).index) > 0 {
		return t.transformArgument(e, in, false)
	}
	if t.isParenthesizedNil(e) {
		// The thunk, when dropped, takes back what spelling it recorded: the
		// imports its type named among them.
		undoImports, undo := t.snapshotCodecImports(), t.snapshotTrialLowering()
		arg, err := t.transformArgument(e, in, false)
		if err != nil || !namesAny(arg, hiding) {
			return arg, err
		}
		undoImports()
		undo()
		return t.lowerExpr(e)
	}
	arg, err := t.lowerExpr(e)
	if err != nil || !t.byNameValue(arg, ft) {
		return arg, err
	}
	return t.transformArgument(e, in, false)
}

// ungrouped is e without the parentheses around it.
func (t *galaASTTransformer) ungrouped(e exprSrc) exprSrc {
	for f := t.classifyExpr(e); f.grouped.ok(); f = t.classifyExpr(e) {
		e = f.grouped
	}
	return e
}

// untypedAlone reports whether e, an argument for a parameter of type
// paramType lowered with no type to arg or the error err, has no type of its
// own where paramType names one of open: a construction or generic call whose
// type arguments nothing gives, a tuple literal with a constant there
// (`(1, 2)` for a Tuple[T, T], or by name for a func() of one), or a constant
// passed by name.
func (t *galaASTTransformer) untypedAlone(e exprSrc, arg ast.Expr, paramType transpiler.Type, open []string, err error) bool {
	if err != nil {
		return isUninferredTypeArgError(err)
	}
	slotType := paramType
	if ft := t.resolveTranspilerTypeAsFuncType(paramType); ft != nil {
		if t.isUntypedConstArg(arg) || len(ft.Params) > 0 || len(ft.Results) != 1 {
			return t.isUntypedConstArg(arg)
		}
		slotType = ft.Results[0]
	}
	slotType = t.followAliasChain(slotType)
	if !t.isTupleLiteralFor(t.ungrouped(e), slotType) {
		return false
	}
	want, _ := slotType.(transpiler.GenericType)
	got, ok := t.typedPartType(ast.Unparen(arg), t.getExprTypeName(arg)).(transpiler.GenericType)
	if !ok || len(got.Params) != len(want.Params) {
		return false
	}
	for i, p := range want.Params {
		if typeMentionsTypeParam(p, open) && transpiler.ContainsUnusable(got.Params[i]) {
			return true
		}
	}
	return false
}

// takesTailSlot reports whether e, a tail call's argument for a parameter of
// type paramType, takes its type arguments from that type
// (consumesSlotType), or, passed by name, from a thunk's result.
func (t *galaASTTransformer) takesTailSlot(e exprSrc, paramType transpiler.Type) bool {
	e = t.ungrouped(e)
	if t.consumesSlotType(e, t.followAliasChain(paramType)) {
		return true
	}
	ft := t.resolveTranspilerTypeAsFuncType(paramType)
	return ft != nil && len(ft.Params) == 0 && len(ft.Results) == 1 && t.consumesSlotType(e, t.followAliasChain(ft.Results[0]))
}

// byNameValue reports whether arg, an argument for a parameter of the
// function type ft, is surely a value the parameter takes by name rather than
// the function itself. For a `func()`: a void call, or a value surely of no
// function type (staticNoFunc). For a `func() R`, R no function type: a value
// of type R as written, an untyped constant where R is a predeclared type, or,
// where R is an interface (`error`, `any`), a value surely of no function
// type. The types are compared as spelled, which a type naming itself
// (`type Loop func() Loop`) cannot send into endless recursion. A value of any
// other or unknown type is left to Go.
func (t *galaASTTransformer) byNameValue(arg ast.Expr, ft *transpiler.FuncType) bool {
	if len(ft.Params) != 0 || len(ft.Results) > 1 {
		return false
	}
	typ := t.getExprTypeName(arg)
	if transpiler.IsUnusable(typ) {
		return false
	}
	if len(ft.Results) == 0 {
		return typ.IsVoid() || t.staticNoFunc(typ)
	}
	result := ft.Results[0]
	if t.resolveTranspilerTypeAsFuncType(result) != nil {
		return false // a function result: its value would be a function too
	}
	if typ.String() == result.String() {
		return true
	}
	if t.isInterfaceType(result) && t.staticNoFunc(typ) {
		return true
	}
	_, isBasic := result.(transpiler.BasicType)
	return isBasic && transpiler.IsPrimitiveType(result.String()) && t.isUntypedConstArg(arg)
}

// staticNoFunc reports whether typ is surely no function type, so a value of
// it cannot fill a function parameter itself: a pointer, a predeclared type
// (`any` and `error` included: their values are no function statically), a
// data type nonCallableType knows, a GALA interface or struct (one with an
// Apply method too), a Go struct or interface, a Go named type whose
// underlying type is no function, or a type parameter whose constraint's type
// set holds a type that is no function (typeParamNoFunc). An unresolved name,
// a Go alias and a type defined over a function type are not.
func (t *galaASTTransformer) staticNoFunc(typ transpiler.Type) bool {
	switch v := typ.(type) {
	case transpiler.PointerType:
		return true
	case transpiler.BasicType:
		if transpiler.IsPrimitiveType(v.Name) {
			return true
		}
	case transpiler.NamedType, transpiler.GenericType:
	default:
		return false
	}
	if t.nonCallableType(typ, nil) {
		return true
	}
	name := typ.BaseName()
	if transpiler.IsUnusable(typ) || t.resolveTranspilerTypeAsFuncType(typ) != nil {
		return false
	}
	if t.isActiveTypeParam(name) {
		return t.typeParamNoFunc(typ)
	}
	if meta := t.getTypeMeta(name); meta != nil {
		return meta.IsInterface || meta.IsSealed || meta.IsShorthand || len(meta.FieldNames) > 0
	}
	if t.goTypeInfo != nil {
		if td := t.goTypeInfo.GetTypeData(t.goTypeKey(name)); td != nil {
			switch td.Kind {
			case "struct", "interface":
				return true
			case "named":
				_, isFunc := td.Underlying.(transpiler.FuncType)
				return !isFunc
			}
		}
	}
	return false
}

// typeParamNoFunc reports whether a value of typ, a type parameter of the
// enclosing declaration, is surely no function value: its constraint's type
// set holds a type that is no function, so Go assigns no value of typ to a
// function type. That is so for `any` and `comparable`, and for a constraint
// whose type set has no core type or a core type that is no function. One
// whose core type is a function, or is not known, is not.
func (t *galaASTTransformer) typeParamNoFunc(typ transpiler.Type) bool {
	_, c, ok := t.constrainedTypeParam(typ)
	if !ok {
		return false
	}
	core, known := t.coreTypeOfConstraint(c)
	return known && (core == nil || t.resolveTranspilerTypeAsFuncType(core) == nil)
}

// isLiteralExpr reports whether e is a basic literal, possibly signed or
// parenthesized, or nil: `5`, `-1`, `(0.5)`, `nil`.
func isLiteralExpr(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return e.Name == "nil"
	case *ast.ParenExpr:
		return isLiteralExpr(e.X)
	case *ast.UnaryExpr:
		return (e.Op == token.SUB || e.Op == token.ADD) && isLiteralExpr(e.X)
	}
	return false
}

// isLiteralConstExpr reports whether e is an untyped constant expression
// (isUntypedConstExpr) made of literals alone: `1 << 3`, `2 * 0.5`, `"a" +
// "b"`. A shift's count must be one too (`1 << n` is no constant).
func isLiteralConstExpr(e ast.Expr) bool {
	leaves := true
	ast.Inspect(e, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.BasicLit, *ast.ParenExpr, *ast.UnaryExpr, *ast.BinaryExpr:
			return true
		case nil:
			return false
		}
		leaves = false
		return false
	})
	return leaves && isUntypedConstExpr(e)
}

// namesAny reports whether the type expression typ refers to any of names: a
// type or package name in it, not a selected name (`x.Sel`) or a parameter
// or field name of a function or struct type inside it.
func namesAny(typ ast.Expr, names []string) bool {
	found := false
	var walk func(ast.Node) bool
	walk = func(n ast.Node) bool {
		if found {
			return false
		}
		switch n := n.(type) {
		case *ast.Ident:
			found = slices.Contains(names, n.Name)
		case *ast.SelectorExpr:
			ast.Inspect(n.X, walk)
			return false
		case *ast.Field:
			if n.Type != nil {
				ast.Inspect(n.Type, walk)
			}
			return false
		}
		return !found
	}
	ast.Inspect(typ, walk)
	return found
}

// containsFuncLit reports whether e contains a function literal (closure)
// anywhere in its subtree; one in a tail-call argument keeps that call a real
// call, but for a lifted nil thunk (see buildTailCallStep).
func containsFuncLit(e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			found = true
			return false
		}
		return !found
	})
	return found
}
