package transformer

import (
	"go/ast"
	"strings"

	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
)

// Argument probes
//
// A call of a generic function lowers each argument twice: on its own, for
// its type to bind the callee's type parameters (a probe, see
// inferTypeArgsFromNonLambdaArgs), and then against its parameter. Both
// lowerings of an argument that is such a call probe its own arguments, with
// the same result, so nested calls (`same(same(same(1)))`) would take twice
// the time for each level. The probes made while an outermost call is lowered
// are therefore kept, and one asked for again in the state it was made in
// (probeState) is read back. What a probe lowers is read for its type only,
// never emitted, so its callers may share it.

// argProbes holds the probes made since an outermost call's lowering began.
// Its maps are made on first use: most calls probe nothing.
type argProbes struct {
	made map[probeState]argProbe
	// order lists the keys of made, oldest first, for forget.
	order []probeState
	// byName holds the answers of keepByNameAnswer. Asking is a trial, which
	// records nothing, so an answer outlives the trial it is asked in.
	byName map[byNameQuestion]byNameAnswer
}

// argProbe is one probe: what it gave, and what lowering it again would
// change.
type argProbe struct {
	expr ast.Expr
	err  error
	loweringTrace
}

// byNameQuestion asks whether an argument, lowered on its own in state, has a
// type of its own where a parameter of type slot takes it by name. probe is
// that lowering, nil when asking makes it.
type byNameQuestion struct {
	state probeState
	probe ast.Expr
	slot  string
}

// byNameAnswer is the answer to a byNameQuestion, and what asking it again
// would change.
type byNameAnswer struct {
	own bool
	loweringTrace
}

// loweringTrace is what a lowering changes that later ones see: how many
// temporary names it numbers, and the position it ends at.
type loweringTrace struct {
	temps             int
	lastLine, lastCol int
}

// maxProbeTemps bounds what retrace adds to tempVarCount: names numbered past
// it need not be those a lowering again would have given.
const maxProbeTemps = 1 << 30

// traceSince is the trace of the lowering made since tempVarCount was temps.
func (t *galaASTTransformer) traceSince(temps int) loweringTrace {
	return loweringTrace{t.tempVarCount - temps, t.lastLine, t.lastCol}
}

// retrace changes what the lowering tr is the trace of would, made again. The
// temporaries it numbers double for each level of nested calls.
func (t *galaASTTransformer) retrace(tr loweringTrace) {
	if t.tempVarCount+tr.temps <= maxProbeTemps {
		t.tempVarCount += tr.temps
	}
	t.lastLine, t.lastCol = tr.lastLine, tr.lastCol
}

// probeState is an expression and the state of the transformer its lowering
// on its own depends on, beyond the results it accumulates: the scope, by
// identity and by how many bindings it and those around it got, and the other
// scoped state (see scopedStateChecks). Type parameters in scope change with a
// declaration or with loweringDefault only.
type probeState struct {
	node                                          native.GalaNodeRef
	scope, interpolation                          *scope
	bindings                                      int
	loweringDefault                               *defaultLowering
	goCtor                                        *goCtorLowering
	tailLoop                                      *tailLoop
	equalOwner                                    *transpiler.TypeMetadata
	pendingMatch                                  *ast.BlockStmt
	tryThunk                                      lambdaSrc
	hint                                          string // the type on top of expectedArgTypes
	hints, hoisted, typeNames, mismatches         int
	calleeTypeParams                              string
	returnFilled, givesTry                        bool
	statementMatch, localDeclaration, ownArgTrial bool
}

// probeStateOf is the probeState of e now.
func (t *galaASTTransformer) probeStateOf(e exprSrc) probeState {
	s := probeState{
		node: e.node, scope: t.currentScope, interpolation: t.interpolationScope,
		loweringDefault: t.loweringDefault, goCtor: t.goCtor, tailLoop: t.tailLoop,
		equalOwner: t.equalOwner, pendingMatch: t.pendingMatchStmtBlock, tryThunk: t.tryThunkLambda,
		hints: t.expectedArgTypes.depth(), hoisted: len(t.hoistedPre), typeNames: t.typeNameDepth, mismatches: t.mismatchProbes,
		calleeTypeParams: strings.Join(t.calleeTypeParams, ","),
		returnFilled:     !transpiler.IsUnusable(t.returnSlot.typ), givesTry: t.returnSlot.givesTry,
		statementMatch: t.matchInStatementPos, localDeclaration: t.localDeclaration, ownArgTrial: t.ownArgTrial,
	}
	if hint := t.expectedArgTypes.peek(); hint != nil {
		s.hint = hint.String()
	}
	for sc := t.currentScope; sc != nil; sc = sc.parent {
		s.bindings += len(sc.vals) + sc.rebound
	}
	return s
}

// keepArgProbes keeps the probes made from here on, until the function it
// returns is called: for the outermost call only, which the calls in its
// arguments share them with.
func (t *galaASTTransformer) keepArgProbes() func() {
	if t.argProbes != nil {
		return func() {}
	}
	t.argProbes = &argProbes{}
	return func() { t.argProbes = nil }
}

// probeArg lowers e on its own, for its type to be read, or reads back the
// probe already made of it in this state.
func (t *galaASTTransformer) probeArg(e exprSrc) (ast.Expr, error) {
	if _, _, _, sole := e.soleToken(); sole || t.argProbes == nil {
		return t.lowerExpr(e)
	}
	state := t.probeStateOf(e)
	if p, ok := t.argProbes.made[state]; ok {
		t.retrace(p.loweringTrace)
		return p.expr, p.err
	}
	temps, mismatches := t.tempVarCount, t.operandMismatches
	expr, err := t.lowerExpr(e)
	// One that leaves scoped state changed (a failure skips restores), or
	// counts operands that differ, is made again each time.
	if t.operandMismatches == mismatches && t.probeStateOf(e) == state {
		if t.argProbes.made == nil {
			t.argProbes.made = make(map[probeState]argProbe)
		}
		t.argProbes.made[state] = argProbe{expr, err, t.traceSince(temps)}
		t.argProbes.order = append(t.argProbes.order, state)
	}
	return expr, err
}

// keepByNameAnswer is what ask answers to the byNameQuestion of e, probe and
// slot now, or what it answered to it before.
func (t *galaASTTransformer) keepByNameAnswer(e exprSrc, probe ast.Expr, slot transpiler.Type, ask func() bool) bool {
	if t.argProbes == nil {
		return ask()
	}
	q := byNameQuestion{t.probeStateOf(e), probe, slot.String()}
	if a, ok := t.argProbes.byName[q]; ok {
		t.retrace(a.loweringTrace)
		return a.own
	}
	temps := t.tempVarCount
	own := ask()
	if t.argProbes.byName == nil {
		t.argProbes.byName = make(map[byNameQuestion]byNameAnswer)
	}
	t.argProbes.byName[q] = byNameAnswer{own, t.traceSince(temps)}
	return own
}

// count is the number of probes kept.
func (p *argProbes) count() int {
	if p == nil {
		return 0
	}
	return len(p.order)
}

// forget drops the probes made since there were n: what they recorded has
// been undone with the trial they were made in (see snapshotTrialLowering).
func (p *argProbes) forget(n int) {
	if p == nil || len(p.order) <= n {
		return
	}
	for _, state := range p.order[n:] {
		delete(p.made, state)
	}
	p.order = p.order[:n]
}
