package transformer

import (
	"go/ast"
	"reflect"
	"testing"

	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"

	"github.com/stretchr/testify/require"
)

// TestEveryTransformerFieldIsClassified is the anti-erosion guard.
//
// scopedStateResidue can only detect a leak in a field it knows about. A new
// field added to galaASTTransformer without a classification would be silently
// exempt, and the leak detector would quietly cover less than it appears to.
// This test fails the moment that happens, forcing the author to decide
// whether the new field is scoped (restore it, add it to scopedStateChecks,
// and add a residue check) or accumulated (list it in accumulatedStateFields).
func TestEveryTransformerFieldIsClassified(t *testing.T) {
	classified := make(map[string]string, len(scopedStateFieldNames())+len(accumulatedStateFields))
	for _, name := range scopedStateFieldNames() {
		classified[name] = "scoped"
	}
	for _, name := range accumulatedStateFields {
		if kind, dup := classified[name]; dup {
			t.Fatalf("field %q is classified twice (%s and accumulated)", name, kind)
		}
		classified[name] = "accumulated"
	}

	structType := reflect.TypeOf(galaASTTransformer{})
	actual := make(map[string]bool, structType.NumField())
	var unclassified []string
	for i := 0; i < structType.NumField(); i++ {
		name := structType.Field(i).Name
		actual[name] = true
		if _, ok := classified[name]; !ok {
			unclassified = append(unclassified, name)
		}
	}

	require.Empty(t, unclassified,
		"new galaASTTransformer field(s) %v are neither scoped nor accumulated. "+
			"Scoped state must be restored on every exit path (including error returns) "+
			"and added to scopedStateChecks in scoped_state.go; "+
			"results and configuration go in accumulatedStateFields. See scoped_state.go.",
		unclassified)

	// The reverse direction: a classified name that no longer exists means a
	// field was renamed or removed and the classification was not updated, so
	// the residue check silently stopped covering it.
	var stale []string
	for name := range classified {
		if !actual[name] {
			stale = append(stale, name)
		}
	}
	require.Empty(t, stale, "classified field(s) %v no longer exist on galaASTTransformer", stale)
}

// setScopedFieldNonZero puts a recognisably non-zero value into each scoped
// field. Written as an explicit table rather than by reflection so that
// renaming a field breaks the build here instead of silently skipping it.
var setScopedFieldNonZero = map[string]func(*galaASTTransformer){
	"activeTypeParams":      func(t *galaASTTransformer) { t.activeTypeParams["T"] = true },
	"typeParamConstraints":  func(t *galaASTTransformer) { t.constrainTypeParam("T", transpiler.BasicType{Name: "any"}) },
	"currentScope":          func(t *galaASTTransformer) { t.pushScope() },
	"returnSlot":            func(t *galaASTTransformer) { t.returnSlot.typ = transpiler.BasicType{Name: "int"} },
	"expectedArgTypes":      func(t *galaASTTransformer) { t.expectedArgTypes.push(transpiler.BasicType{Name: "int"}) },
	"matchInStatementPos":   func(t *galaASTTransformer) { t.matchInStatementPos = true },
	"loweringDefault":       func(t *galaASTTransformer) { t.loweringDefault = &defaultLowering{} },
	"goCtor":                func(t *galaASTTransformer) { t.goCtor = &goCtorLowering{} },
	"interpolationScope":    func(t *galaASTTransformer) { t.interpolationScope = &scope{} },
	"argProbes":             func(t *galaASTTransformer) { t.argProbes = &argProbes{} },
	"callFrames":            func(t *galaASTTransformer) { t.callFrames = []*callFrame{{}} },
	"pendingMatchStmtBlock": func(t *galaASTTransformer) { t.pendingMatchStmtBlock = &ast.BlockStmt{} },
	"tryThunkLambda":        func(t *galaASTTransformer) { t.tryThunkLambda = lambdaSrc{node: someLambda()} },
	"calleeTypeParams":      func(t *galaASTTransformer) { t.calleeTypeParams = []string{"U"} },
	"hoistedPre":            func(t *galaASTTransformer) { t.hoistedPre = []ast.Stmt{&ast.EmptyStmt{}} },
	"localDeclaration":      func(t *galaASTTransformer) { t.localDeclaration = true },
	"ownArgTrial":           func(t *galaASTTransformer) { t.ownArgTrial = true },
	"tailLoop":              func(t *galaASTTransformer) { t.tailLoop = &tailLoop{} },
	"droppedMarkers":        func(t *galaASTTransformer) { t.droppedMarkers = map[ast.Expr]string{} },
	"signatureDots":         func(t *galaASTTransformer) { t.signatureDots = []string{"collection_immutable"} },
	"equalOwner":            func(t *galaASTTransformer) { t.equalOwner = &transpiler.TypeMetadata{Name: "Cell"} },
	"typeNameDepth":         func(t *galaASTTransformer) { t.typeNameDepth = 1 },
	"mismatchProbes":        func(t *galaASTTransformer) { t.mismatchProbes = 1 },
	"mismatchTypes":         func(t *galaASTTransformer) { t.mismatchTypes = []transpiler.Type{transpiler.BasicType{Name: "int"}} },
}

// TestScopedStateResidueCoversEveryScopedField asserts the hand-written
// residue checks stay in step with scopedStateChecks: setting a scoped field
// must make it show up in the residue. A field listed without a matching check
// would otherwise be reported clean no matter what it held.
func TestScopedStateResidueCoversEveryScopedField(t *testing.T) {
	require.Len(t, setScopedFieldNonZero, len(scopedStateFieldNames()),
		"every scoped field needs an entry in setScopedFieldNonZero")

	for _, name := range scopedStateFieldNames() {
		t.Run(name, func(t *testing.T) {
			set, ok := setScopedFieldNonZero[name]
			require.True(t, ok, "no setter for scoped field %q", name)

			tr, ok := NewGalaASTTransformer().(*galaASTTransformer)
			require.True(t, ok)
			require.Empty(t, tr.scopedStateResidue(), "a fresh transformer must have no residue")

			set(tr)
			require.Contains(t, tr.scopedStateResidue(), name,
				"scopedStateChecks lists %q but scopedStateResidue has no check for it", name)
		})
	}
}

// TestRestoreScopedStateCoversEveryScopedField: restoring a snapshot puts the
// saved scope, type parameters and expected-argument depth back and clears
// every other scoped field, so a declaration lowered after a failed one
// (lowersCleanly) starts from the state before it. A scoped field added
// without a restore shows up here as residue.
func TestRestoreScopedStateCoversEveryScopedField(t *testing.T) {
	t.Run("clean snapshot", func(t *testing.T) {
		tr, ok := NewGalaASTTransformer().(*galaASTTransformer)
		require.True(t, ok)
		saved := tr.saveScopedState()
		for _, name := range scopedStateFieldNames() {
			setScopedFieldNonZero[name](tr)
		}
		require.Len(t, tr.scopedStateResidue(), len(scopedStateFieldNames()))

		tr.restoreScopedState(saved)
		require.Empty(t, tr.scopedStateResidue())
	})

	t.Run("saved values come back", func(t *testing.T) {
		tr, ok := NewGalaASTTransformer().(*galaASTTransformer)
		require.True(t, ok)
		tr.pushScope()
		outer := tr.currentScope
		tr.activeTypeParams["T"] = true
		tr.constrainTypeParam("T", transpiler.BasicType{Name: "comparable"})
		tr.expectedArgTypes.push(transpiler.BasicType{Name: "int"})
		saved := tr.saveScopedState()

		tr.pushScope()
		tr.activeTypeParams["U"] = true
		tr.constrainTypeParam("U", transpiler.BasicType{Name: "any"})
		tr.expectedArgTypes.push(transpiler.BasicType{Name: "string"})
		tr.matchInStatementPos = true

		tr.restoreScopedState(saved)
		require.Same(t, outer, tr.currentScope)
		require.Equal(t, map[string]bool{"T": true}, tr.activeTypeParams)
		require.Equal(t, map[string]transpiler.Type{"T": transpiler.BasicType{Name: "comparable"}}, tr.typeParamConstraints)
		require.Len(t, tr.expectedArgTypes.stack, 1)
		require.False(t, tr.matchInStatementPos)
	})
}

// someLambda is a lambda expression node, for a non-zero lambdaSrc.
func someLambda() native.LambdaExpressionNode {
	expr, err := galaparser.ParseExpressionCheckedAt("() => 1", 1, 0, "expression")
	if err != nil {
		panic(err)
	}
	var lambda native.LambdaExpressionNode
	expr.Walk(func(n native.GalaNodeRef) bool {
		if n.Kind() == native.GalaKIND_lambdaExpression {
			lambda = native.LambdaExpressionNode{GalaNodeRef: n}
		}
		return !lambda.Ok()
	})
	return lambda
}
