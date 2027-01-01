package transformer

import (
	"maps"
	"slices"

	"martianoff/gala/internal/transpiler"
)

// Scoped state vs. accumulated state
//
// The transformer carries two kinds of field. Telling them apart is what
// makes leak detection possible, so every field is classified below and a
// test fails the build if a new field is added without a classification.
//
//   - Scoped state is an expectation or a mode that applies to a bounded
//     region of the traversal: the expected type of the lambda about to be
//     lowered, the subject type of the enclosing match, whether the current
//     match sits in statement position. Whoever sets it owns restoring it.
//     Once Transform returns, every scoped field must be back at its zero
//     value — on the success path and the error path alike.
//
//   - Accumulated state is a result or a configuration: collected imports,
//     discovered type metadata, the expression-type cache, LSP hints. It is
//     expected to be non-zero when Transform returns; that is the point of it.
//
// A scoped field still set after Transform means some save/restore pair
// leaked. These are written several ways across the package — defer-restore,
// manual restore, per-branch re-set, consume-and-clear — and the manual forms
// skip their restore on early error returns. scopedStateResidue turns that
// into a test failure rather than a mis-inferred type somewhere downstream.
//
// expectedArgTypes is already leak-proof by construction: a LIFO stack whose
// push returns an idempotent unwind function (see expected_arg_stack.go).
// That is the pattern the rest should converge on. It is checked here anyway,
// since an unbalanced stack is the same bug in a different shape.

// scopedStateChecks pairs each scoped field with the test for "still set".
//
// One table rather than a list plus a parallel if-chain, so the names and the
// checks cannot drift apart. The tests are written out rather than derived by
// reflection because the zero test differs per field: expectedArgTypes is a
// struct wrapping a slice whose backing array is retained across pops, so it
// is empty at len 0 rather than at its zero value.
func (t *galaASTTransformer) scopedStateChecks() []struct {
	name  string
	isSet bool
} {
	return []struct {
		name  string
		isSet bool
	}{
		{"activeTypeParams", len(t.activeTypeParams) != 0},
		{"typeParamConstraints", len(t.typeParamConstraints) != 0},
		{"currentScope", t.currentScope != nil},
		{"returnSlot", t.returnSlot.typ != nil || t.returnSlot.fillable || t.returnSlot.deferred != nil || t.returnSlot.typeParams != nil},
		{"expectedArgTypes", len(t.expectedArgTypes.stack) != 0},
		{"loweringDefault", t.loweringDefault != nil},
		{"goCtor", t.goCtor != nil},
		{"interpolationScope", t.interpolationScope != nil},
		{"callFrames", len(t.callFrames) != 0},
		{"matchInStatementPos", t.matchInStatementPos},
		{"pendingMatchStmtBlock", t.pendingMatchStmtBlock != nil},
		{"tailLoop", t.tailLoop != nil},
		{"tryThunkLambda", t.tryThunkLambda.ok()},
		{"calleeTypeParams", len(t.calleeTypeParams) != 0},
		{"hoistedPre", len(t.hoistedPre) != 0},
		{"localDeclaration", t.localDeclaration},
		{"ownArgTrial", t.ownArgTrial},
		{"signatureDots", t.signatureDots != nil},
		{"droppedMarkers", t.droppedMarkers != nil},
		{"equalOwner", t.equalOwner != nil},
		{"typeNameDepth", t.typeNameDepth != 0},
		{"mismatchProbes", t.mismatchProbes != 0},
		{"mismatchTypes", len(t.mismatchTypes) != 0},
	}
}

// scopedStateFieldNames lists the fields that must be zero once Transform
// returns, derived from the same table that checks them.
func scopedStateFieldNames() []string {
	var zero galaASTTransformer
	checks := zero.scopedStateChecks()
	names := make([]string, 0, len(checks))
	for _, c := range checks {
		names = append(names, c.name)
	}
	return names
}

// accumulatedStateFields lists fields that are results or configuration and
// are therefore exempt from the residue check.
var accumulatedStateFields = []string{
	"packageName",
	"reentry",
	"operandMismatches",
	"variantNames",
	"constructorNames",
	"immutFields",
	"structImmutFields",
	"needsStdImport",
	"needsFmtImport",
	"needsFmtAliasImport",
	"needsUtf8Import",
	"needsUtf8AliasImport",
	"needsEmbedImport",
	"typeParamNames",
	"structFields",
	"structFieldTypes",
	"markedAliases",
	"ptrStars",
	"inoutNames",
	"inoutTypesSeen",
	"inoutLends",
	"inoutApproved",
	"certainCalls",
	"inoutWrapper",
	"localBindings",
	"genericMethods",
	"resultGenericMethods",
	"typeParamMethods",
	"functions",
	"galaPathByName",
	"galaPkgPaths",
	"dotImportedVals",
	"galaDotImports",
	"typeMetas",
	"hasOpaque",
	"ptrReceiverMethods",
	"ptrConstraintMethods",
	"inoutConstraints",
	"companionObjects",
	"importManager",
	"dependency",
	"cachedTypeResolver",
	"cachedTypeResolverRev",
	"tempVarCount",
	"sourceGenNames",
	"localRefs",
	"topLevelRefs",
	"typeAliases",
	"fileTypeDeclTargets",
	"fileAliasDecls",
	"genericAliasDecls",
	"writtenAliases",
	"writtenFields",
	"forwardAliases",
	"forwardTargets",
	"goTypeInfo",
	"settlesByGoMethods",
	"valsByGoMethods",
	"settleableVal",
	"goMethodCandidates",
	"readsGoMethods",
	"lookupGoReadOnly",
	"filePath",
	"richAST",
	"onNativeDecl",
	"onRun",
	"onNativeStmt",
	"onNativeType",
	"onNativeLambda",
	"onNativeCapture",
	"onNativeExpr",
	"onNativeShape",
	"onNativeCase",
	"onParsedExpr",
	"traceTypeResolution",
	"typeTraces",
	"exprTypeCache",
	"goResults",
	"goResultsByRaw",
	"soleArgs",
	"constThunks",
	"ptrCopies",
	"genericGoResultCalls",
	"genericMethodCalls",
	"goIdentSignatures",
	"patternDefineTypes",
	"patternReads",
	"parsedExprs",
	"warnTypeInference",
	"inferenceWarnings",
	"unresolvedTypes",
	"unresolvedSeen",
	"diagPackageNames",
	"structMetas",
	"interfaceLiterals",
	"interfaceLiteralDecls",
	"interfaceLiteralMisses",
	"unapplyHelpers",
	"unapplyHelperDecls",
	"valueMetas",
	"instanceInterfaceNames",
	"synthesizedReturns",
	"loopControlSites",
	"branchingCalls",
	"lambdaEnds",
	"mutableVars",
	"operandMarks",
	"defaultRefDecls",
	"defaultRefNames",
	"userReturns",
	"voidCalls",
	"blankReads",
	"errorCalls",
	"hoisted",
	"escapeCache",
	"userLoops",
	"methodReceivers",
	"lspVarTypes",
	"lspCurrentFunc",
	"lspLambdaParamHints",
	"valTypes",
	"lastLine",
	"lastCol",
	"goCtorClaims",
}

// scopedStateSnapshot is the scoped state at one point of the traversal, for
// putting it back after a recovered panic skipped the restores that would
// have (lowersCleanly). Fields that are zero between top-level declarations
// are not saved; restoreScopedState zeroes them.
type scopedStateSnapshot struct {
	currentScope         *scope
	activeTypeParams     map[string]bool
	typeParamConstraints map[string]transpiler.Type
	returnSlot           returnSlot
	argDepth             int
}

func (t *galaASTTransformer) saveScopedState() scopedStateSnapshot {
	return scopedStateSnapshot{
		currentScope: t.currentScope,
		// activeTypeParams is extended in place (bindTypeParams), so it is copied.
		activeTypeParams:     maps.Clone(t.activeTypeParams),
		typeParamConstraints: maps.Clone(t.typeParamConstraints),
		returnSlot:           t.returnSlot,
		argDepth:             len(t.expectedArgTypes.stack),
	}
}

// captureScopedState returns what puts every field scopedStateChecks lists
// back to its value now. Unlike restoreScopedState, which zeroes those it
// does not save, it serves a lowering in the middle of an expression that
// failed and is tried again (lowerMixedPlaceholderBody): a failure may skip
// the restores that would have balanced what it set.
func (t *galaASTTransformer) captureScopedState() func() {
	saved := t.saveScopedState()
	loweringDefault, tryThunk, pending := t.loweringDefault, t.tryThunkLambda, t.pendingMatchStmtBlock
	goCtor := t.goCtor
	interpolation, frames := t.interpolationScope, t.callFrames
	matchPos, localDecl, hoistedPre := t.matchInStatementPos, t.localDeclaration, t.hoistedPre
	ownArgTrial, tailLoop := t.ownArgTrial, t.tailLoop
	dots, owner, nameDepth, probes := t.signatureDots, t.equalOwner, t.typeNameDepth, t.mismatchProbes
	calleeTypeParams, mismatchTypes := t.calleeTypeParams, slices.Clone(t.mismatchTypes)
	markers := t.droppedMarkers
	return func() {
		// Pop the scopes the failure left open, running what each puts
		// back on pop (a local type's metadata, see lowerLocalTypeDecl).
		for s := t.currentScope; s != nil; s = s.parent {
			if s == saved.currentScope {
				for t.currentScope != saved.currentScope {
					t.popScope()
				}
				break
			}
		}
		t.restoreScopedState(saved)
		t.loweringDefault, t.tryThunkLambda, t.pendingMatchStmtBlock = loweringDefault, tryThunk, pending
		t.goCtor = goCtor
		t.interpolationScope, t.callFrames = interpolation, frames
		t.matchInStatementPos, t.localDeclaration, t.hoistedPre = matchPos, localDecl, hoistedPre
		t.ownArgTrial, t.tailLoop = ownArgTrial, tailLoop
		t.signatureDots, t.equalOwner, t.typeNameDepth, t.mismatchProbes = dots, owner, nameDepth, probes
		t.calleeTypeParams, t.mismatchTypes = calleeTypeParams, mismatchTypes
		t.droppedMarkers = markers
	}
}

// restoreScopedState puts back every field scopedStateChecks lists: the saved
// ones from s, the rest to their zero value.
func (t *galaASTTransformer) restoreScopedState(s scopedStateSnapshot) {
	t.currentScope, t.activeTypeParams, t.returnSlot = s.currentScope, s.activeTypeParams, s.returnSlot
	t.typeParamConstraints = s.typeParamConstraints
	t.expectedArgTypes.stack = t.expectedArgTypes.stack[:s.argDepth]
	t.loweringDefault, t.tryThunkLambda, t.pendingMatchStmtBlock = nil, lambdaSrc{}, nil
	t.goCtor = nil
	t.calleeTypeParams = nil
	t.droppedMarkers = nil
	t.interpolationScope = nil
	t.callFrames = nil
	t.matchInStatementPos, t.localDeclaration, t.hoistedPre = false, false, nil
	t.ownArgTrial, t.tailLoop = false, nil
	t.signatureDots, t.equalOwner, t.typeNameDepth = nil, nil, 0
	t.mismatchProbes, t.mismatchTypes = 0, nil
}

// scopedStateResidue reports the scoped fields that are still set. It is the
// leak detector: an empty result means every save/restore pair in the
// traversal balanced.
func (t *galaASTTransformer) scopedStateResidue() []string {
	var residue []string
	for _, c := range t.scopedStateChecks() {
		if c.isSet {
			residue = append(residue, c.name)
		}
	}
	return residue
}

// ScopedStateResidue reports scoped transformer state left behind by a
// completed transform, by field name. An empty slice means no leak.
//
// It is exported so the full-pipeline tests can assert the invariant: those
// live in the external transformer_test package, because the analyzer imports
// the transformer and an in-package test could not link against it.
//
// Returns nil for a transformer this package did not construct.
func ScopedStateResidue(a transpiler.ASTTransformer) []string {
	t, ok := a.(*galaASTTransformer)
	if !ok {
		return nil
	}
	return t.scopedStateResidue()
}
