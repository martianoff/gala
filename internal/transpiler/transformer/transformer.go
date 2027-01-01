package transformer

import (
	"bufio"
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"io"
	"os"
	"runtime/debug"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
	"martianoff/gala/internal/transpiler/resolver"
)

// TypeTraceEntry records a single type resolution event for diagnostics.
type TypeTraceEntry struct {
	ExprStr string          // formatted expression
	Result  transpiler.Type // resolved type
	Method  string          // which resolution method was used
	File    string          // current file being transpiled
	Line    int             // line in source
}

type galaASTTransformer struct {
	currentScope        *scope
	packageName         string
	immutFields         map[string]bool
	structImmutFields   map[string][]bool
	needsStdImport      bool
	needsFmtImport      bool
	needsFmtAliasImport bool // generated code calls fmt under fmtAlias; see fmtPackage
	needsUtf8AliasImport bool // generated code calls unicode/utf8 under utf8Alias; see utf8Package
	needsUtf8Import     bool
	activeTypeParams    map[string]bool // type parameters bound by the enclosing generic declarations; see type_params.go
	// equalOwner is the type whose Equal method is being transformed, nil
	// outside one: there `==` on that type is Go's (see equalityOf).
	equalOwner *transpiler.TypeMetadata
	// reentry records, per declaration of the file, the calls an Equal can
	// reach a recursion through (see checkIndirectEqualReentry).
	reentry          *equalReentryGraph
	typeParamNames   map[string]bool // names declared as a type parameter by any known generic; built lazily per file, see declaredTypeParamNames
	structFields     map[string][]string
	structFieldTypes map[string]map[string]transpiler.Type // structName -> fieldName -> typeName
	// markedAliases is the aliases declared in a function that name a boundary
	// marker (`type Thunk Sendable[F]`), as written: typeAliases holds them
	// without it.
	markedAliases map[string]transpiler.Type
	genericMethods   map[string]map[string]bool            // receiverType -> methodName -> isGeneric
	// ptrStars holds the `*T` expressions emitted for a non-null `Ptr[T]`, so a
	// type read back from generated Go keeps the marker (see ptr.go).
	ptrStars map[*ast.StarExpr]bool
	// inoutNames holds the names of the functions and methods the file can
	// call that declare an `inout` parameter (see checkInoutArgs).
	inoutNames map[string]bool
	// inoutTypesSeen is set when the file can see an `inout` parameter or
	// function type, so a call through a function value is checked for one.
	// inoutLends is set once it lends an `inout` place (checkInoutLend), and
	// inoutApproved holds the lends a call passed to an `inout` parameter.
	inoutTypesSeen, inoutLends bool
	inoutApproved              map[ast.Node]bool
	// certainCalls holds each lowered call of a generic GALA function whose
	// arguments bind every type argument as Go binds it, asked once they are
	// lowered (settlesEveryTypeParam): Go types its result as the
	// transformer does (certainExpr). Keyed by the call node
	// transformCallWithArgsCtx returns, which is the one emitted.
	certainCalls map[*ast.CallExpr]bool
	// inoutWrapper is the Go-visible wrapper lowerFuncDecl made for the
	// function it lowered, emitted before it (splitInoutBody).
	inoutWrapper *ast.FuncDecl
	// localBindings holds the Go name of each local val or var a declaration
	// emits, with where its GALA name is written (see unused_bindings.go).
	localBindings map[*ast.Ident]localBinding
	// typeParamConstraints is the declared constraint of each active type
	// parameter that has one: any, comparable or an interface, generic or not.
	typeParamConstraints map[string]transpiler.Type
	// resultGenericMethods holds the name of every known method whose own
	// type parameters its result mentions (see isResultGenericMethodCall).
	resultGenericMethods map[string]bool
	// typeParamMethods holds the name of every known method with type
	// parameters of its own (see isGenericMethodValue).
	typeParamMethods map[string]bool
	functions            map[string]*transpiler.FunctionMetadata
	// galaPkgPaths is the set of import paths that are GALA packages, taken from
	// richAST.Packages (the analyzer fills that map only inside its GALA-package
	// branch). It lets a qualified call tell whether its qualifier names a GALA
	// package or a Go one. `functions` is keyed by package NAME and merged across
	// every file in the package, so GALA's `strings` and Go's `strings` collide
	// there — as do io, path, json, crypto and fs. Membership here is metadata,
	// not an import-path heuristic.
	galaPkgPaths map[string]bool
	// galaPathByName maps each GALA package name in richAST.Packages to its
	// one import path, "" for a name two share; built when first needed
	// (galaPackagePath).
	galaPathByName map[string]string
	// dotImportedVals maps each package-level binding registerDotImportedVals
	// bound in the file's root scope to the dot import that brought it in.
	dotImportedVals map[string]*ImportEntry
	// galaDotImports are the file's dot imports of GALA packages other than a
	// prelude package: the ones whose functions can make a bare name
	// ambiguous with a prelude type (GALA-E0087).
	galaDotImports []*ImportEntry
	// typeNameDepth is above zero while names that can only be types are
	// transformed: the type arguments of an instantiation (`None[Void]()`)
	// and the extractor of a constructor pattern (`case Some(x)`). No value
	// can stand there, so a dot-imported value never makes them ambiguous.
	typeNameDepth          int
	typeMetas              map[string]*transpiler.TypeMetadata
	variantNames           map[string]bool                                // bare name of every sealed variant in typeMetas (GALA-E0061 pre-filter)
	constructorNames       map[string]bool                                // bare name of every type in typeMetas whose Apply takes arguments (GALA-E0144 pre-filter)
	companionObjects       map[string]*transpiler.CompanionObjectMetadata // companion name -> metadata
	importManager          *ImportManager                                 // unified import tracking (includes transitive imports and dot-import usage)
	dependency             bool                                           // the file is a dependency module's (see ForDependency)
	cachedTypeResolver     *resolver.TypeResolver
	cachedTypeResolverRev  uint64 // import-manager revision cachedTypeResolver was built at
	tempVarCount           int
	sourceGenNames         map[string]bool                               // names in the file's source spelled like a generated name; see userSpells
	localRefs              map[*ast.Ident]bool                           // source references to local bindings, renamed by renameShadowingLocals
	topLevelRefs           map[*ast.Ident]bool                           // source references to top-level declarations, renamed by renameShadowingTopLevel
	callFrames             []*callFrame                                  // one per call being lowered, innermost last; see call_order.go
	defaultRefDecls        []ast.Decl                                    // package-level aliases through which a default reads a package-level name a local shadows at its use site; see default_scope.go
	defaultRefNames        map[string]bool                               // names of defaultRefDecls
	mutableVars            map[string]transpiler.Type                    // every local `var` and `var` parameter of the file by Go name, with its type (nil when two disagree); see eval_order.go
	operandMarks           map[ast.Node]operandMark                      // how lowered selectors, derefs and Get calls reach storage, for orderOperands; see eval_order.go
	returnSlot             returnSlot                                    // result type of the innermost function or lambda body (see return_slot.go)
	typeAliases            map[string]transpiler.Type                    // type alias name -> underlying type (e.g., "Handler" -> func(string) Future[string])
	fileTypeDeclTargets    map[string]transpiler.Type                    // this file's `type X Y` declarations, name -> target parsed as written; complete before any declaration is transformed
	fileAliasDecls         map[string]typeDecl                           // this file's top-level non-generic `type X Y` declarations by name; see bindForwardAliases
	genericAliasDecls      map[string]typeDecl                           // the generic ones; see boundarySlot
	forwardAliases         map[string]bool                               // the names of fileAliasDecls bound for the declaration being lowered though declared further down; see bindAllForwardAliases
	writtenFields          map[string]map[string]transpiler.Type         // this file's struct field types with their boundary markers: a block-form struct's, and any other that is itself a marker; see written_func_type.go
	writtenAliases         map[string]transpiler.Type                    // the targets of fileAliasDecls and genericAliasDecls with their boundary markers; see writtenAliasTarget
	droppedMarkers         map[ast.Expr]string                           // when set, the boundary marker lowerType dropped around each lowered type; see lowerWithMarkers
	forwardTargets         map[string]transpiler.Type                    // the targets of fileAliasDecls, lowered once per file; see bindAllForwardAliases
	hasOpaque              bool                                          // some known type is an opaque type; gates every opaque-type check
	ptrReceiverMethods     map[string]bool                               // names of the known methods on a Ptr receiver; gates the receiver nullability checks
	ptrConstraintMethods   map[string][]string                           // memo of ptrConstraint: a type-parameter constraint to its methods on a Ptr receiver
	inoutConstraints       bool                                          // some interface declares an inout method; gates GALA-E0116 on type arguments
	goTypeInfo             *transpiler.GoTypeInfo                        // type info from Go packages (stdlib, local Go files, third-party)
	// The calls reported for want of a type argument that their Go methods
	// would give, whether this run takes it from them, and whether it is
	// reading them now (see constraint_go_method.go).
	goMethodCandidates                 map[inferenceSite]bool
	settlesByGoMethods, readsGoMethods bool
	lookupGoReadOnly       func(importPath, typeName string) map[string]bool // RichAST.GoReadOnlyMethods
	filePath               string                                        // source file path (for error reporting)
	richAST                *transpiler.RichAST                           // reference to the primary RichAST for live metadata access
	traceTypeResolution    bool                                          // when true, type resolution events are recorded
	typeTraces             []TypeTraceEntry                              // recorded type resolution events (only when tracing is enabled)
	exprTypeCache          map[ast.Expr]transpiler.Type                  // cache for getExprTypeNameManual results
	operandMismatches      int                                           // binary operations lowered inside a probe whose typed numeric operands differ in type (see countOperandMismatch)
	mismatchProbes         int                                           // depth of the probe lowerings that count operandMismatches (see lowerLambdaOverWeakConst)
	mismatchTypes          []transpiler.Type                             // the number types those mismatches met, candidates for the binding a probe tries (see lowerLambdaOverWeakConst)
	goResults              map[*ast.CallExpr]*goResult                   // Go calls converted to one GALA value, keyed by the wrapping helper call (see go_results.go)
	goResultsByRaw         map[*ast.CallExpr]*goResult                   // the same conversions keyed by the raw call each wraps, the Go call or the literal sequencing it (see goCallResults)
	soleArgs               map[[2]int]ast.Expr                           // the callee of a call, by the line and column of its only argument (see noteSoleArg)
	ptrCopies              map[ast.Expr]bool                             // Copy calls on a pointer to a struct, whose value is the struct (see checkCopyForPointer)
	constThunks            map[*ast.FuncLit]ast.Expr                     // by-name thunks of an untyped constant, to the constant, whose result type the call's type arguments fix (see constThunkArg)
	genericGoResultCalls   map[*ast.CallExpr]*transpiler.GoFuncSignature // calls of a generic method lowered to a free function that declares a Go result list, with that function's signature (see declaredGoResultsSignature)
	genericMethodCalls     map[*ast.CallExpr]*transpiler.MethodMetadata  // calls of a generic method lowered to a free function, with the method (see galaCalleeResult)
	goIdentSignatures      map[string]*transpiler.GoFuncSignature        // lookupGoIdentSignature's answer per bare name (nil: no Go function)
	tryThunkLambda         lambdaSrc                                     // the lambda being lowered as the thunk of Try(...) (see tryThunkValue)
	calleeTypeParams       []string                                      // the callee's unbound type parameters a method value's slot names (see withCalleeTypeParams)
	needsEmbedImport       bool                                          // true when embed val declarations require import "embed"
	warnTypeInference      bool                                          // when true, log warnings about type inference fallbacks
	inferenceWarnings      []string                                      // collected type inference warnings
	unresolvedTypes        []UnresolvedType                              // expressions whose type could not be determined; collected only under GALA_WARN_TYPES=1. See unresolved_types.go.
	unresolvedSeen         map[ast.Expr]bool                             // AST nodes already recorded, so a re-queried expression is rendered once; diagnostics only
	diagPackageNames       map[string]bool                               // package qualifiers derived from Go type info, for the unresolved-type filter; built lazily, diagnostics only
	structMetas            map[string]*structMetaConfig                  // StructMeta configs, keyed by the resolved name of their struct
	interfaceLiterals      map[string]string                             // interface literal helper type name, keyed by the interface's resolved name; see interface_literal.go
	interfaceLiteralDecls  []ast.Decl                                    // helper type declarations for this file's interface literals
	interfaceLiteralMisses map[string]bool                               // callee names known to name no interface, so a call of them is no interface literal
	unapplyHelpers         map[string]string                             // extractor type -> name of the generic Unapply helper declared for it in this file (see unapplyHelper)
	unapplyHelperDecls     []ast.Decl                                    // their declarations
	valueMetas             map[string]*valueMetaConfig                   // generated ValueMeta structs (keyed by the value type as spelled in Go)
	instanceInterfaceNames map[string]string                             // type name -> actual generated interface name (for collision avoidance)
	parsedExprs            map[parsedExprKey]exprSrc                     // parse trees of default values and interpolated expressions, one per text per position per file (see parseExprAt)
	loweringDefault        *defaultLowering                              // non-nil while a declared default value is being lowered at a use site (see transformDefaultExpr)
	goCtor                 *goCtorLowering                               // non-nil while a default of a generic Go constructor is lowered (see goCtorDefault)
	interpolationScope     *scope                                        // non-nil while an interpolated expression, `${...}`, is lowered: the scope it is lowered in (see placeholderInInterpolation)
	expectedArgTypes       expectedArgTypeStack                          // (B1) LIFO stack of expected-type hints for downward inference; replaces a single-field side-channel. See expected_arg_stack.go for the contract.
	matchInStatementPos    bool                                          // set when transforming a `subject match { ... }` whose value is discarded (statement-position match); causes the IIFE to be lowered as void so void-returning arm calls do not appear as `return d.Skip()`
	methodReceivers        []methodReceiver                              // receivers collected during the walk, validated once the file is complete (see method_receiver_alias.go)
	loopControlSites       map[*ast.BranchStmt]loopControlSite           // source position of each `break` / `continue` lowered from source, checked by checkLoopControl once the file is complete
	branchingCalls         map[*ast.CallExpr]branchingSite               // the function-literal call each match or if-expression whose value is used lowered to, checked by checkBranchingCalls once the file is complete
	lambdaEnds             map[*ast.FuncLit]int                          // the GALA line each lambda lowered to a function literal ends on, where it is exact for the code after it (lambdaTailLine), which endBranchingCalls ends its body in the marker of
	userReturns            map[*ast.ReturnStmt]loopControlSite           // source position of each `return` lowered from source, checked by checkBranchingCalls and checkReturnValues
	voidCalls              map[*ast.CallExpr]voidCallSite                // each call of void type with its source, checked by checkVoidCalls once the file is complete
	blankReads             map[*ast.Ident]blankRead                      // each unbound `_` lowered as Go's blank identifier, checked by checkBlankReads once the file is complete
	errorCalls             map[*ast.CallExpr]loopControlSite             // source position of each call of type error, where GALA-E0101 reports one a void lambda discards (see checkDiscardedError)
	hoisted                map[*ast.Ident]hoistedValue                   // a match or if-expression lowered as statements, by the placeholder that stands for it until its consumer takes it (see hoisted_value.go)
	escapeCache            map[native.GalaNodeRef]bool                   // whether a subtree holds control flow that would leave a construct lowered to a function literal (see cachedEscape)
	hoistedPre             []ast.Stmt                                    // statements the local declaration being lowered needs before it, set when its initializer is lowered as statements (see hoisted_value.go)
	localDeclaration       bool                                          // set while lowerStatement lowers a val, var or assignment statement in a function body, whose single value may be lowered as statements (see lowerDeclarationInitializers)
	ownArgTrial            bool                                          // set while ownArgType's trial lowers an argument, where an argument nested in it keeps its thunk slot (see ownArgType)
	userLoops              map[ast.Stmt]bool                             // the for / range loops written in source: the only loops a source `break` / `continue` may control (see loop_control.go)
	synthesizedReturns     map[*ast.ReturnStmt]bool                      // tracks ReturnStmt nodes synthesized by lowering match-arm tail expressions (vs. user-written `return X`). Used to inline a statement-position match whose arms contain user returns: stripReturnStatements would otherwise convert user `return X` into a bare return that only exits the synthetic match-IIFE, leaving the enclosing function — and any surrounding `for` loop — to spin without the intended exit.
	tailLoop               *tailLoop                                     // the match being lowered as the body of a self-tail-call loop, nil when none (see tco_match.go)
	pendingMatchStmtBlock  *ast.BlockStmt                                // side-channel: when buildMatchExpressionFromClauses detects a statement-position match with user-written returns inside arm bodies, it stores the inlined block here and returns a placeholder expression. The statement lowering it takes it with takePendingMatchBlock and emits the inlined block in place of the placeholder ExprStmt, so the user's `return X` becomes a real Go return from the enclosing function.
	lspVarTypes            map[string]transpiler.Type                    // LSP: collects all resolved var types during transformation
	lspCurrentFunc         string                                        // LSP: name of the function currently being transformed (for scoping)
	lspLambdaParamHints    []transpiler.LambdaParamHint                  // LSP: positions of lambda params with inferred types
	lastLine               int                                           // last known source line (for error reporting in deeply-nested helpers)
	lastCol                int                                           // last known source column (for error reporting in deeply-nested helpers)
	goCtorClaims           map[string]int                                // Go constructor name -> how many of this package's sealed types and shorthand structs would generate it; see goCtorClaimed

	// patternDefineTypes records the Go type of each name a pattern's `:=`
	// declares, so a sub-pattern's statements can be split into declarations
	// outside a guard and assignments inside it (see hoistPatternDecls).
	patternDefineTypes map[*ast.AssignStmt][]patternType
	// patternReads records the extractor calls of patterns that only read the
	// value they test (a sealed case's generated Unapply), which siblingChain
	// runs without a guard (see runsCode).
	patternReads map[*ast.CallExpr]bool

	// valTypes, when non-nil, puts transform in the mode InferPackageValTypes
	// runs it in (inferringPackageVals): only the file's package-level
	// val/var declarations are lowered, and the element type each binding
	// takes is recorded here.
	valTypes map[string]PackageValType

	// valsByGoMethods has that mode type the bindings whose initializer fails at
	// a call its Go methods settle, and no others; settleableVal is set when there
	// is one.
	valsByGoMethods, settleableVal bool

	// onNativeDecl, when set, is told of each top-level declaration the
	// native walk lowers. It observes and changes nothing;
	// the walk tests set it to prove which tree each file's walk read.
	onNativeDecl func()
	// onRun, set by a test, is called each time the lowering of a file starts.
	onRun func()
	// onNativeStmt, when set, is told of each statement the native walk
	// lowers in a block, by its node. It observes
	// and changes nothing; the walk tests set it to count them.
	onNativeStmt func(n native.GalaNodeRef)
	// onNativeType, when set, is told of each type, and each sealed or
	// opaque type declaration, lowered off the native tree, by its first
	// line. It observes and changes nothing; TestNativeTypeCases sets it.
	onNativeType func(line int)
	// onNativeLambda, when set, is told of each lambda lowered on the
	// native tree, by its node. It observes and
	// changes nothing; the walk tests set it to count them.
	onNativeLambda func(n native.GalaNodeRef)
	// onNativeCapture, when set, is told of each Sendable capture check run
	// on the native tree. It observes and changes nothing;
	// TestNativeWalkCases sets it to prove which tree a check read.
	onNativeCapture func()
	// onNativeExpr, when set, is told of each expression the native walk
	// lowers (lowerExprNative), by its node: one of the file's tree, or of a
	// default's or an interpolated expression's, parsed on its own. It
	// observes and changes nothing; the native walk tests set it to prove
	// the native path ran.
	onNativeExpr func(n native.GalaNodeRef)
	// onNativeShape, when set, is told of each expression shape the native
	// walk lowers itself (nativeShape), by its first line. It observes and
	// changes nothing; TestNativeExprWalk sets it to check each marked line.
	onNativeShape func(line int, shape string)
	// onNativeCase, when set, is told of each case clause a match reads on the
	// native tree, by its node. It observes and
	// changes nothing; the walk tests set it to count them.
	onNativeCase func(n native.GalaNodeRef)
	// onParsedExpr, when set, is told of each tree parseExprAt parses, with
	// what it parsed and the file it is written in. It observes and changes
	// nothing; the native walk tests set it to tell those trees' nodes from
	// the file's.
	onParsedExpr func(tree *native.GalaTree, what, file string)

	// signatureDots holds, while the signature of a method is lowered whose
	// receiver type another file of the package declares, the packages that
	// file dot-imports: a bare name there may resolve through them
	// (RichAST.ReceiverDotImports).
	signatureDots []string
}

// NewGalaASTTransformer creates a new instance of ASTTransformer for GALA.
//
// Capacity hints reduce map reallocations during the transform pass. The
// values are sized for a representative GALA package: ~50 types, ~50
// functions, and a few hundred expressions in the type-inference cache.
// Small packages waste a kilobyte or two of bucket space; large ones
// avoid the doubling-and-rehash cycle that an empty map walks through
// at 8, 16, 32, ... entries. CPU profile of an apex-shaped transpile
// flagged growing these maps as a contributor to allocation pressure
// (gcDrain / scanobject 18% of cumulative samples).
func NewGalaASTTransformer(opts ...Option) transpiler.ASTTransformer {
	t := &galaASTTransformer{
		immutFields:       make(map[string]bool, 64),
		structImmutFields: make(map[string][]bool, 32),
		activeTypeParams:  make(map[string]bool, 16),
		structFields:      make(map[string][]string, 32),
		structFieldTypes:  make(map[string]map[string]transpiler.Type, 32),
		markedAliases:     make(map[string]transpiler.Type),
		genericMethods:    make(map[string]map[string]bool, 16),
		functions:         make(map[string]*transpiler.FunctionMetadata, 64),
		galaPkgPaths:      make(map[string]bool, 16),
		typeMetas:         make(map[string]*transpiler.TypeMetadata, 64),
		companionObjects:  make(map[string]*transpiler.CompanionObjectMetadata, 16),
		importManager:     NewImportManager(),
		typeAliases:       make(map[string]transpiler.Type, 16),
		exprTypeCache:     make(map[ast.Expr]transpiler.Type, 256),
		structMetas:       make(map[string]*structMetaConfig, 16),
		valueMetas:        make(map[string]*valueMetaConfig, 4),
	}
	for _, opt := range opts {
		opt(t)
	}
	return t
}

// Option configures a transformer made by NewGalaASTTransformer.
type Option func(*galaASTTransformer)

// ForDependency transforms the sources of a dependency module rather than of
// the module being built: an import nothing in the file refers to is not
// GALA-E0120 there, and is dropped from the generated Go as it was before
// that check, so its package is not initialized. Dependencies are not checked
// yet: a released library with a stray import must keep building.
func ForDependency() Option {
	return func(t *galaASTTransformer) { t.dependency = true }
}

func (t *galaASTTransformer) TransformForLSP(richAST *transpiler.RichAST) (*transpiler.TransformResult, error) {
	fset, file, transformErr := t.transformWithGoMethods(richAST, true)
	// Always return collected var types, even on error (partial results)
	varTypes := make(map[string]transpiler.Type, len(t.lspVarTypes))
	for name, typ := range t.lspVarTypes {
		varTypes[name] = typ
	}
	hints := make([]transpiler.LambdaParamHint, len(t.lspLambdaParamHints))
	copy(hints, t.lspLambdaParamHints)
	return &transpiler.TransformResult{
		Fset:             fset,
		File:             file,
		VarTypes:         varTypes,
		LambdaParamHints: hints,
	}, transformErr
}

func (t *galaASTTransformer) resetExprTypeCache() {
	if t.exprTypeCache == nil {
		t.exprTypeCache = make(map[ast.Expr]transpiler.Type, 256)
	} else {
		clear(t.exprTypeCache)
	}
}

func (t *galaASTTransformer) Transform(richAST *transpiler.RichAST) (*token.FileSet, *ast.File, error) {
	return t.transformWithGoMethods(richAST, false)
}

// InferPackageValTypes infers the element type of each package-level val and
// var that the file of richAST.Native declares, with the same expression inference
// the file's own transform gives them: `val Names = ArrayOf("a", "b")` is an
// Array[string]. The analyzer records a binding's type from a few initializer
// shapes only; the other files of the package and its importers see the
// binding through that record, so without this a binding typed by a generic
// call or a method chain reaches them with no type, and a lambda passed to one
// of its methods has nothing to infer its parameters from.
//
// Only the val/var declarations are lowered, in source order, each seeing the
// types settled before it. One whose initializer fails to lower is left out of
// the result (the file's real transform reports it), as is one whose type is
// unknown or void. richAST is read, not written: the caller passes a copy whose
// Types map the transform may extend.
//
// With byGoMethods, a binding whose initializer fails at a call that its Go
// methods settle is typed by them, and only such a binding is in the result.
// Without, settleable tells whether the file has such an initializer.
//
// The file is walked as its transform walks it (see newWalkSource), on its
// native tree; the result is empty when it has none.
func InferPackageValTypes(richAST *transpiler.RichAST, byGoMethods bool) (types map[string]PackageValType, settleable bool) {
	t := NewGalaASTTransformer().(*galaASTTransformer)
	t.valTypes = make(map[string]PackageValType)
	t.valsByGoMethods = byGoMethods
	_, _, _ = t.transform(richAST, false)
	return t.valTypes, t.settleableVal
}

// PackageValType is the type InferPackageValTypes gives a package-level
// binding, and whether Go types it so too (PackageValMetadata.Certain).
type PackageValType struct {
	Type    transpiler.Type
	Certain bool
}

// inferringPackageVals reports whether transform runs in the mode
// InferPackageValTypes runs it in.
func (t *galaASTTransformer) inferringPackageVals() bool {
	return t.valTypes != nil
}

// lowersCleanly lowers one top-level declaration and returns the error it fails
// with. A diagnostic raised as a panic is an error too, so one
// failing initializer does not cost the declarations after it their types.
// A failed lowering, by panic or by an early error return, can skip the
// manual restores of the scoped state it had set (see scoped_state.go), so
// that state is put back here: otherwise the next declaration would be
// lowered with it, e.g. a match lowered as a discarded statement.
func (t *galaASTTransformer) lowersCleanly(decl native.GalaNodeRef) (err error) {
	saved := t.saveScopedState()
	defer func() {
		if r := recover(); r != nil {
			var raised bool
			if err, raised = r.(*galaerr.SemanticError); !raised {
				err = fmt.Errorf("internal transpiler panic: %v", r)
			}
		}
		if err != nil {
			t.restoreScopedState(saved)
		}
	}()
	_, err = t.transformTopLevelDeclarationNative(decl)
	return err
}

// recordPackageValTypes lowers the package-level val/var declarations among
// decls and records the type each binding takes, and whether it is certain,
// in t.valTypes (InferPackageValTypes).
func (t *galaASTTransformer) recordPackageValTypes(decls []native.GalaNodeRef) {
	for _, decl := range decls {
		names, ok := bindingNames(decl)
		if !ok {
			continue
		}
		if err := t.lowersCleanly(decl); err != nil {
			t.settleableVal = t.settleableVal || t.failedAtCandidate(err)
			if !t.valsByGoMethods || !t.settlesPackageVal(decl, err) {
				continue
			}
		} else if t.valsByGoMethods {
			continue
		}
		for _, name := range names {
			if typ, _, bound := t.scopeLookup(name); bound && transpiler.HasResult(typ) {
				t.valTypes[name] = PackageValType{Type: typ, Certain: t.hasCertainType(name)}
			}
		}
	}
}

func (t *galaASTTransformer) transform(richAST *transpiler.RichAST, collectLSPMetadata bool) (fset *token.FileSet, file *ast.File, err error) {
	defer func() {
		if r := recover(); r != nil {
			if semErr, ok := r.(*galaerr.SemanticError); ok {
				err = semErr
				return
			}
			if os.Getenv("GALA_PANIC_STACK") == "1" {
				fmt.Fprintf(os.Stderr, "%v\n%s\n", r, debug.Stack())
			}
			// B4: convert any other panic into a coded internal error so CLI
			// users see a single search target (GALA-E0017) instead of a raw
			// Go stack trace. The recovered value is preserved in the message
			// for issue-filing context.
			//
			// t.lastLine/t.lastCol is wherever the transformer happened to be,
			// which for a panic raised on a concurrent parse worker is not even
			// approximately the cause. The hint says so — see
			// galaerr.InternalTransformerPanicHint for why its clause order
			// matters.
			err = galaerr.NewCodedSemanticError(
				galaerr.CodeInternalTransformerPanic,
				t.lastLine, t.lastCol,
				fmt.Sprintf("internal transpiler panic: %v", r),
				galaerr.InternalTransformerPanicHint,
			)
		}
	}()
	if t.onRun != nil {
		t.onRun()
	}
	t.currentScope = nil
	t.resetExprTypeCache()
	t.goResults = nil
	t.goResultsByRaw = nil
	t.soleArgs = nil
	t.constThunks = nil
	t.ptrCopies = nil
	t.genericGoResultCalls = nil
	t.genericMethodCalls = nil
	t.goIdentSignatures = nil
	t.loopControlSites = nil
	t.branchingCalls = nil
	t.lambdaEnds = nil
	t.mutableVars = nil
	t.operandMarks = nil
	t.defaultRefDecls, t.defaultRefNames = nil, nil
	t.userReturns = nil
	t.voidCalls = nil
	t.blankReads = nil
	t.errorCalls = nil
	t.hoisted = nil
	t.escapeCache = nil
	t.userLoops = nil
	t.reentry = nil
	if collectLSPMetadata {
		t.lspVarTypes = make(map[string]transpiler.Type)
		t.lspLambdaParamHints = t.lspLambdaParamHints[:0]
	} else {
		t.lspVarTypes = nil
		t.lspLambdaParamHints = nil
	}
	t.needsStdImport = false
	t.needsFmtImport = false
	t.needsFmtAliasImport = false
	t.needsUtf8AliasImport = false
	t.needsUtf8Import = false
	t.immutFields = make(map[string]bool)
	t.structImmutFields = make(map[string][]bool)
	t.activeTypeParams = make(map[string]bool)
	t.typeParamConstraints = make(map[string]transpiler.Type)
	t.typeParamNames = nil
	t.structFields = make(map[string][]string)
	t.structFieldTypes = make(map[string]map[string]transpiler.Type)
	t.markedAliases = make(map[string]transpiler.Type)
	t.ptrStars = nil
	t.inoutNames, t.inoutTypesSeen = collectInoutNames(richAST)
	t.inoutLends, t.inoutApproved, t.inoutWrapper = false, nil, nil
	t.certainCalls = nil
	t.localBindings = nil
	t.patternDefineTypes = nil
	t.patternReads = nil
	t.genericMethods = make(map[string]map[string]bool)
	t.resultGenericMethods = make(map[string]bool)
	t.typeParamMethods = make(map[string]bool)
	t.functions = richAST.Functions
	t.typeMetas = richAST.Types
	t.goCtorClaims = nil
	t.hasOpaque = anyOpaque(richAST.Types)
	t.ptrReceiverMethods = ptrReceiverMethodNames(richAST.Types)
	t.ptrConstraintMethods = nil
	t.inoutConstraints = declaresInoutMethod(richAST.Types)
	t.companionObjects = richAST.CompanionObjects
	if t.companionObjects == nil {
		t.companionObjects = make(map[string]*transpiler.CompanionObjectMetadata)
	}
	t.importManager = NewImportManager()
	t.cachedTypeResolver = nil
	t.cachedTypeResolverRev = 0
	t.typeAliases = make(map[string]transpiler.Type)
	t.writtenFields = make(map[string]map[string]transpiler.Type)
	t.writtenAliases = make(map[string]transpiler.Type)
	// Load type aliases from sibling files, and imported packages' under
	// their qualified names (extracted by analyzer)
	for name, underlyingType := range richAST.TypeAliases {
		t.typeAliases[name] = underlyingType
	}
	t.goTypeInfo = richAST.GoTypeInfo
	t.lookupGoReadOnly = richAST.GoReadOnlyMethods
	t.tempVarCount = 0
	t.sourceGenNames = sourceGenNames(richAST.SourceContent)
	t.localRefs = nil
	t.topLevelRefs = nil
	t.structMetas = make(map[string]*structMetaConfig)
	t.interfaceLiterals = make(map[string]string)
	t.interfaceLiteralMisses = make(map[string]bool)
	t.interfaceLiteralDecls = nil
	t.unapplyHelpers = make(map[string]string)
	t.unapplyHelperDecls = nil
	t.valueMetas = make(map[string]*valueMetaConfig)
	t.parsedExprs = nil
	t.richAST = richAST
	t.traceTypeResolution = os.Getenv("GALA_TRACE_TYPES") == "1"
	t.warnTypeInference = os.Getenv("GALA_WARN_TYPES") == "1"
	t.typeTraces = nil
	t.inferenceWarnings = nil
	t.unresolvedTypes = nil
	t.methodReceivers = nil
	t.unresolvedSeen = nil
	t.diagPackageNames = nil
	t.galaPathByName = nil
	t.filePath = richAST.FilePath

	// Populate imports from richAST.Packages (includes implicit std import from analyzer)
	t.importManager.AddFromPackages(richAST.Packages)
	for path := range richAST.Packages {
		t.galaPkgPaths[path] = true
	}

	// Populate metadata from RichAST
	for typeName, meta := range richAST.Types {
		t.structFieldTypes[typeName] = meta.Fields
		t.structFields[typeName] = meta.FieldNames
		t.structImmutFields[typeName] = meta.ImmutFlags
		if _, ok := t.genericMethods[typeName]; !ok {
			t.genericMethods[typeName] = make(map[string]bool)
		}
		for methodName, methodMeta := range meta.Methods {
			if len(methodMeta.TypeParams) > 0 || methodMeta.IsGeneric {
				t.genericMethods[typeName][methodName] = true
			}
			if len(methodMeta.TypeParams) > 0 {
				t.typeParamMethods[methodName] = true
			}
			if len(methodMeta.TypeParams) > 0 && typeMentionsTypeParam(methodMeta.ReturnType, methodMeta.TypeParams) {
				t.resultGenericMethods[methodName] = true
			}
		}
	}

	// Fail hard if GALA package analysis had unresolved imports.
	// Without resolved package metadata, type inference degrades to `any` and
	// the generated Go code will not compile.
	if len(richAST.AnalysisWarnings) > 0 {
		var msgs []string
		for _, w := range richAST.AnalysisWarnings {
			msgs = append(msgs, "  - "+w)
		}
		errLine, errCol := 1, 0
		if root, ok := richAST.Native.Root(); ok {
			start := root.Start()
			errLine, errCol = int(start.Line), int(start.Column)
		}
		return nil, nil, galaerr.NewSemanticErrorAt(errLine, errCol,
			fmt.Sprintf("cannot transpile: %d imported package(s) could not be resolved:\n%s\n"+
				"Hint: ensure all GALA dependencies are available via --search paths or gala.mod",
				len(richAST.AnalysisWarnings), strings.Join(msgs, "\n")))
	}

	t.pushScope() // Global scope
	defer t.popScope()

	// Pre-register package-level val/var symbols from every file in this
	// package (this file plus its siblings, collected by the analyzer). This
	// lets a reference to a package-level `val` declared in another file unwrap
	// its std.Immutable[T] wrapper at the use site, exactly as a same-file
	// reference does. Same-file declarations refine these entries with their
	// precisely-inferred type when their own declaration is transformed below.
	for name, meta := range richAST.PackageVals {
		if meta != nil {
			t.registerPackageVal(name, meta)
		}
	}
	// So are the embed vals, which no PackageVals entry lists.
	for name, typeName := range richAST.PackageEmbedVals {
		t.addVar(name, embedValType(typeName))
	}

	fset = token.NewFileSet()
	src, err := newWalkSource(richAST)
	if err != nil {
		return nil, nil, err
	}

	pkgName, pkgDoc := src.packageClause()
	t.packageName = pkgName
	t.reentry = newEqualReentryGraph(pkgName, richAST.Types)
	file = &ast.File{
		// This file's own package doc, from the per-file table: the merged
		// RichAST.PackageDoc can come from a sibling file of the package.
		Doc:  t.docAt(pkgDoc),
		Name: ast.NewIdent(pkgName),
	}

	// Imports
	imports := src.imports()
	var written []writtenImport
	for _, imp := range imports {
		decl, specs := t.lowerImportDecl(imp.specs)
		file.Decls = append(file.Decls, decl)
		written = append(written, specs...)
	}

	// Update actual package names from richAST.Packages for better type resolution
	for path, actualPkgName := range richAST.Packages {
		t.importManager.UpdateActualPackageName(path, actualPkgName)
	}
	t.importManager.ClaimGalaPackageNames(t.galaPkgPaths)

	// Error on symbol clashes between dot-imported packages.
	// Use the first import declaration's position for error reporting.
	importLine, importCol := 1, 0
	if len(imports) > 0 {
		importLine, importCol = imports[0].at.start()
	}
	if err := t.importManager.ValidateDotImports(richAST, importLine, importCol); err != nil {
		return nil, nil, err
	}
	// Order matters here, though not for the revision check:
	// registerDotImportedVals only reads the import manager and writes the
	// current scope, so it cannot invalidate the snapshot below. It still
	// belongs first, because cacheTypeResolver snapshots name resolution
	// against the import set and is meant to be taken once every
	// import-derived setup step has run.
	t.registerDotImportedVals()
	t.collectGalaDotImports()
	t.cacheTypeResolver()

	t.variantNames = collectVariantNames(t.typeMetas)
	t.constructorNames = collectConstructorNames(t.typeMetas)
	if err := t.checkVariantTypeNamesNative(src.root.GalaNodeRef); err != nil {
		return nil, nil, err
	}

	// t.typeAliases fills as declarations are walked, so a declaration above
	// `type Millis int64` would not see it. Record every alias target up front
	// for the lookups that must not depend on declaration order.
	t.fileTypeDeclTargets = make(map[string]transpiler.Type)
	src.aliasTargets(func(name, target string) {
		t.fileTypeDeclTargets[name] = transpiler.ParseType(target)
	})

	decls := src.topDecls()
	if t.inferringPackageVals() {
		if t.valsByGoMethods {
			t.fileAliasDecls, t.genericAliasDecls = t.aliasDeclsNative(decls)
		}
		t.recordPackageValTypes(decls)
		return nil, nil, nil
	}
	t.fileAliasDecls, t.genericAliasDecls = t.aliasDeclsNative(decls)
	// Read here, where no local type or type parameter hides a name of theirs.
	for _, aliases := range []map[string]typeDecl{t.fileAliasDecls, t.genericAliasDecls} {
		for name, d := range aliases {
			t.writtenAliasTarget(name, d)
		}
	}
	t.forwardAliases = nil
	t.forwardTargets = nil

	for _, td := range decls {
		// A function, val or var sees every alias the file declares, one
		// further down too, as it sees one above it (#1661).
		unbind := func() {}
		if declaresCode(td) {
			unbind = t.bindAllForwardAliases()
		}
		lowered, err := t.transformTopLevelDeclarationNative(td)
		unbind()
		if err != nil {
			return nil, nil, err
		}
		if lowered != nil {
			if declaresCode(td) {
				for _, d := range lowered {
					t.renameShadowingLocals(d)
				}
			}
			t.localRefs = nil
			t.attachTopDeclDocs(td, lowered)
			// Source-mapped `//line` directive: mark the declaration with its
			// originating GALA line so panics in top-level initializers report a
			// GALA position (see line_directives.go).
			if t.emitLineMarkers() {
				marker := lineMarkerDecl(int(td.Start().Line))
				// The marker turns into the `//line` directive, which has to be
				// laid out around the first declaration's doc comment (see
				// transpiler.insertLineDirectives). The doc moves onto the
				// marker so the rewrite can find it next to the marker.
				doc := declDoc(lowered[0])
				marker.Doc, *doc = *doc, nil
				file.Decls = append(file.Decls, marker)
			}
			file.Decls = append(file.Decls, lowered...)
		}
	}

	// Every function an Equal of the file can call is lowered by now.
	if err := t.checkIndirectEqualReentry(); err != nil {
		return nil, nil, err
	}

	file.Decls = append(file.Decls, t.interfaceLiteralDecls...)
	file.Decls = append(file.Decls, t.unapplyHelperDecls...)
	file.Decls = append(file.Decls, t.defaultRefDecls...)

	// Method receivers are validated here, not as each method is transformed,
	// because t.typeAliases fills as declarations are walked: a method written
	// above its own alias would otherwise see an empty table and escape the
	// check. By this point every alias in the file is registered.
	if err := t.checkMethodReceivers(); err != nil {
		return nil, nil, err
	}

	// Every source `break` / `continue` must reach a source loop in its own
	// Go function; only the finished file shows which function each sits in.
	if err := t.checkLoopControl(file); err != nil {
		return nil, nil, err
	}

	// Whether the value of a match or if-expression lowered to a function
	// literal is used, and whether a `return` in it leaves only that
	// function, also shows only in the finished file.
	if err := t.checkBranchingCalls(file); err != nil {
		return nil, nil, err
	}

	// So does whether the value of a call that produces none is used.
	if err := t.checkVoidCalls(file); err != nil {
		return nil, nil, err
	}

	// And whether a `return` has a value just when the function it leaves has
	// a result. After the check above, which says more of `return f()` when
	// f has no result.
	if err := t.checkReturnValues(file); err != nil {
		return nil, nil, err
	}

	// And whether an unbound `_`, lowered as Go's blank identifier, is read
	// (an argument lowered on trial may yet become a placeholder lambda).
	if err := t.checkBlankReads(file); err != nil {
		return nil, nil, err
	}

	// A converted Go call whose value is discarded goes back to the plain call.
	t.dropDiscardedGoResults(file)

	// GALA evaluates operands left to right; Go orders only the calls among
	// them (see eval_order.go).
	t.orderOperands(file)

	// The line the code after a match or if-expression lowered to a function
	// literal is on (see line_directives.go). It ends those literals' bodies
	// in a marker, so no pass after it may read a body's trailing statement
	// (whether it leaves, what value it returns): the passes below touch only
	// codec declarations and top-level names.
	t.endBranchingCalls(file)

	// Finalize codec/StructMeta declarations (generate Go AST for all collected intrinsics)
	if err := t.finalizeCodecs(file); err != nil {
		return nil, nil, err
	}
	// Last, once no pass reads a name back: a top-level declaration named
	// like a Go predeclared identifier gets its Go name.
	t.renameShadowingTopLevel(file.Decls)

	if t.needsStdImport && t.packageName != registry.StdPackageName {
		// Check if std is already imported (e.g., as a dot import)
		stdAlreadyImported := t.importManager.IsDotImported(registry.StdPackageName)
		// ... or written in the source under its own name, `import
		// "martianoff/gala/std"`, which is emitted as written. Adding a
		// second one would redeclare `std`.
		if e, ok := t.importManager.GetByPath(registry.StdImportPath); ok &&
			!e.Implicit() && !e.IsDot && e.Alias == registry.StdPackageName {
			stdAlreadyImported = true
		}
		if !stdAlreadyImported {
			// Add import at the beginning
			importDecl := &ast.GenDecl{
				Tok: token.IMPORT,
				Specs: []ast.Spec{
					&ast.ImportSpec{
						Path: &ast.BasicLit{
							Kind:  token.STRING,
							Value: fmt.Sprintf("\"%s\"", registry.StdImportPath),
						},
					},
				},
			}
			file.Decls = append([]ast.Decl{importDecl}, file.Decls...)
		}
	}

	// fmtPackage sets needsFmtImport only when the file does not import fmt
	// under a name it can be called by (a blank or dot import binds none).
	if t.needsFmtImport {
		if !hasPlainImport(file, "fmt") {
			importDecl := &ast.GenDecl{
				Tok: token.IMPORT,
				Specs: []ast.Spec{
					&ast.ImportSpec{
						Path: &ast.BasicLit{
							Kind:  token.STRING,
							Value: "\"fmt\"",
						},
					},
				},
			}
			// If std was added, it's at index 0. We want fmt to be there too.
			file.Decls = append([]ast.Decl{importDecl}, file.Decls...)
		}
	}

	if t.needsFmtAliasImport {
		prependImport(file, fmtAlias, "fmt")
	}
	// utf8Package sets needsUtf8Import only when the file does not import
	// unicode/utf8 under its own name.
	if t.needsUtf8Import && !hasPlainImport(file, "unicode/utf8") {
		prependImport(file, "", "unicode/utf8")
	}
	if t.needsUtf8AliasImport {
		prependImport(file, utf8Alias, "unicode/utf8")
	}

	// Add transitive imports needed by type inference (e.g., when lambda parameter
	// types are inferred from a dependency's method signature and reference packages
	// not explicitly imported in the current file).
	t.importManager.AddTransitiveImportsToFile(file, richAST.ImportPathMap)

	// Add import "embed" when embed val declarations with EmbeddedFS type are present.
	// For string embeds, Go requires import _ "embed" (blank import).
	if t.needsEmbedImport {
		// Determine if we need a blank import or a named import.
		// EmbeddedFS uses embed.FS directly, so we need the named import.
		// string/[]byte embeds only need _ "embed".
		hasEmbeddedFS := false
		for _, ed := range richAST.EmbedDirectives {
			if ed.TypeName == transpiler.TypeEmbeddedFS || ed.TypeName == "std.EmbeddedFS" {
				hasEmbeddedFS = true
				break
			}
		}
		// An import of embed the source wrote serves; a blank one
		// (`import _ "embed"`) is named when EmbeddedFS refers to embed.FS.
		hasEmbedImport := false
		for _, decl := range file.Decls {
			genDecl, ok := decl.(*ast.GenDecl)
			if !ok || genDecl.Tok != token.IMPORT {
				continue
			}
			for _, spec := range genDecl.Specs {
				importSpec, ok := spec.(*ast.ImportSpec)
				if !ok {
					continue
				}
				if strings.Trim(importSpec.Path.Value, "\"") == "embed" {
					if hasEmbeddedFS && importSpec.Name != nil && importSpec.Name.Name == "_" {
						importSpec.Name = nil
					}
					hasEmbedImport = true
					break
				}
			}
			if hasEmbedImport {
				break
			}
		}
		if !hasEmbedImport {
			spec := &ast.ImportSpec{
				Path: &ast.BasicLit{
					Kind:  token.STRING,
					Value: "\"embed\"",
				},
			}
			if !hasEmbeddedFS {
				// Blank import for string/[]byte embeds
				spec.Name = ast.NewIdent("_")
			}
			importDecl := &ast.GenDecl{
				Tok:   token.IMPORT,
				Specs: []ast.Spec{spec},
			}
			file.Decls = append([]ast.Decl{importDecl}, file.Decls...)
		}
	}

	// Dump type resolution traces to stderr when tracing is enabled.
	if t.traceTypeResolution && len(t.typeTraces) > 0 {
		fmt.Fprintf(os.Stderr, "=== Type Resolution Trace (%s) ===\n", t.filePath)
		t.DumpTypeTrace(os.Stderr)
		fmt.Fprintf(os.Stderr, "=== End Trace (%d entries) ===\n", len(t.typeTraces))
	}

	// Dump type inference warnings if enabled
	if t.warnTypeInference && len(t.inferenceWarnings) > 0 {
		fmt.Fprintf(os.Stderr, "=== Type Inference Warnings (%s) ===\n", t.filePath)
		for _, w := range t.inferenceWarnings {
			fmt.Fprintf(os.Stderr, "  WARN: %s\n", w)
		}
		fmt.Fprintf(os.Stderr, "=== End Warnings (%d) ===\n", len(t.inferenceWarnings))
	}

	// Dump the unresolved-type inventory if enabled. See unresolved_types.go
	// for why every give-up is listed and not just the ones that went on to
	// produce a visible failure.
	if t.warnTypeInference && len(t.unresolvedTypes) > 0 {
		unresolved := dedupeUnresolved(t.unresolvedTypes)
		w := bufio.NewWriter(os.Stderr)
		fmt.Fprintf(w, "=== Unresolved Types (%s) ===\n", t.filePath)
		for _, u := range unresolved {
			fmt.Fprintf(w, "  UNRESOLVED %s:%d:%d %s\n", t.filePath, u.Line, u.Col, u.Expr)
		}
		fmt.Fprintf(w, "=== End Unresolved (%d) ===\n", len(unresolved))
		w.Flush()
	}

	// A local val or var declared again in its scope, or one nothing reads,
	// is GALA's error, not Go's.
	if err := t.checkRedeclaredBindings(file); err != nil {
		return nil, nil, err
	}
	if err := t.checkUnusedBindings(file); err != nil {
		return nil, nil, err
	}

	// An import written in the source that nothing refers to is an error, in
	// the module being built (see ForDependency).
	var keepWritten map[*ast.ImportSpec]bool
	if !t.dependency {
		if err := t.checkUnusedImports(written, src, imports); err != nil {
			return nil, nil, err
		}
		keepWritten = writtenSpecs(written)
	}

	// Settle the imports the generated Go does not refer to: one the source
	// writes, which it uses in a way that lowers away (a type the Go leaves
	// out), stays as a blank import, so its package is still initialized; an
	// injected one nothing ended up needing goes, and so does any of a
	// dependency's. PruneUnused rewrites the file without touching the import
	// manager, so no cache is invalidated.
	PruneUnused(file, t.importManager.ReferencedImports(file, richAST), keepWritten)
	if err := CheckImportPaths(file); err != nil {
		return nil, nil, err
	}

	return fset, file, nil
}

// markDotImportUsed records that a symbol from a dot-imported package was referenced.
// Delegates to ImportManager.MarkDotImportUsed for unified tracking.
func (t *galaASTTransformer) markDotImportUsed(pkgName string) {
	t.importManager.MarkDotImportUsed(pkgName)
}

// raiseSemanticError panics with a SemanticError positioned at the last tracked
// source location. It is used by deeply-nested Type-returning helpers that cannot
// thread an error return through their signatures. The panic is caught by the
// recover() at the top of Transform and converted back to a normal error return.
//
// Do NOT add intermediate recover() calls in callers of this helper — they would
// swallow the error and leave the transformer in an inconsistent state.
func (t *galaASTTransformer) raiseSemanticError(msg string) {
	panic(galaerr.NewCodedSemanticError(galaerr.CodeRecursiveImmutable, t.lastLine, t.lastCol, msg, ""))
}

// semanticErrorAtNode creates a SemanticError at n's first token, or at the
// last tracked position when n is no node.
func (t *galaASTTransformer) semanticErrorAtNode(n srcNode, msg string) *galaerr.SemanticError {
	if !n.ok() {
		return galaerr.NewSemanticErrorAt(t.lastLine, t.lastCol, msg)
	}
	line, col := n.start()
	return galaerr.NewSemanticErrorInFile(t.filePath, line, col, msg)
}

// semanticErrorAtStart is galaerr.NewSemanticErrorAt n's first token: a
// diagnostic without the file's path.
func semanticErrorAtStart(n srcNode, msg string) *galaerr.SemanticError {
	line, col := n.start()
	return galaerr.NewSemanticErrorAt(line, col, msg)
}

// semanticErrorIn is a SemanticError at the start of r, in the file.
func (t *galaASTTransformer) semanticErrorIn(r srcRange, msg string) *galaerr.SemanticError {
	return galaerr.NewSemanticErrorInFile(t.filePath, r.line, r.col, msg)
}

var _ transpiler.ASTTransformer = (*galaASTTransformer)(nil)

// resolveTypeName is a unified type resolution function that searches for a type name
// using a consistent resolution order. It takes a check function to determine if a
// candidate name exists in the target data structure.
//
// Resolution Order (documented and consistent):
//  1. Exact match
//  2. If name has package prefix: try replacing prefix with std/current/imported packages
//     (but NOT for external Go packages like "time", "fmt", etc.)
//  3. Try current package prefix
//  4. Try std package prefix
//  5. Try dot-imported packages
//
// A named (non-dot) import binds only its qualifier, so step 2 is the only
// way to reach its names.
//
// Returns the resolved name and whether resolution succeeded.
func (t *galaASTTransformer) resolveTypeName(typeName string, exists func(string) bool) (string, bool) {
	// A type parameter of the enclosing generic declaration shadows every
	// name outside it — std's, an import's, the package's own — as in Go, so
	// a bare name it binds resolves to no declared type.
	if t.activeTypeParams[typeName] {
		return "", false
	}

	// 1. Try exact match first — except a bare name in a foreign default
	// lowered at a bare-keyed use site, which never resolves to the use
	// site's own declarations (see useSiteBareKeysForeign).
	if exists(typeName) && (strings.Contains(typeName, ".") || !t.useSiteBareKeysForeign()) {
		return typeName, true
	}

	// 2. If typeName has a package prefix (e.g., "pkg.Type"), the qualifier is
	// authoritative — the user explicitly anchored the lookup to that package.
	// Resolve any alias on the qualifier and re-check; if still unresolved, do
	// NOT fall through to a simple-name search across other packages. Falling
	// back would let `session.Snapshot` (a struct in `session`) silently match
	// a same-named symbol in a dot-imported sibling (`gala_tui.Snapshot`
	// function), producing a misleading "unknown parameter" error at the call
	// site.
	if idx := strings.LastIndex(typeName, "."); idx != -1 {
		pkgPrefix := typeName[:idx]
		simpleName := typeName[idx+1:]

		// Resolve import alias to actual package name (e.g., "libalias" -> "lib",
		// "im" -> "collection_immutable") since types are registered under actual
		// package names, not user-chosen aliases.
		if actualPkg, ok := t.importManager.ResolveAlias(pkgPrefix); ok && actualPkg != pkgPrefix {
			resolvedName := actualPkg + "." + simpleName
			if exists(resolvedName) {
				return resolvedName, true
			}
		}

		// This package's own name, no import's, qualifies one of its types
		// keyed bare (package main's): the spelling of a type a type
		// parameter in scope hides (qualifyHiddenOwnNames).
		if pkgPrefix == t.packageName && !t.useSiteBareKeysForeign() && exists(simpleName) {
			if _, isImport := t.importManager.GetByAlias(pkgPrefix); !isImport {
				return simpleName, true
			}
		}

		// Qualifier was provided but no match in that package. Stop here
		// rather than allowing a cross-package shadow match.
		return "", false
	}

	// 3. Unqualified name — try resolving through all package prefixes
	// (current package, std, dot imports; never a named import).
	if resolved, found := t.tryResolveSimpleName(typeName, exists); found {
		return resolved, true
	}

	return "", false
}

// tryResolveSimpleName attempts to resolve a simple (unqualified) type name
// by trying various package prefixes in order of precedence.
// Delegates to the shared resolver.TypeResolver for consistent resolution logic.
func (t *galaASTTransformer) tryResolveSimpleName(name string, exists func(string) bool) (string, bool) {
	// Validity is derived rather than announced: the snapshot records the
	// import manager's revision, and every mutation of the entry set moves
	// that revision. A site that adds, renames or drops an import therefore
	// cannot leave resolution reading a stale copy, whether or not it knows
	// this cache exists. Rebuilding here rather than only on a nil pointer
	// also puts the cache back, so an import added mid-walk costs one rebuild
	// instead of a fresh allocation on every later resolution in the file.
	if t.cachedTypeResolver == nil || t.cachedTypeResolverRev != t.importManager.Revision() ||
		t.cachedTypeResolver.PackageName != t.resolutionPackage() || t.cachedTypeResolver.SkipBare != t.useSiteBareKeysForeign() {
		t.cacheTypeResolver()
	}
	if resolved, ok := t.cachedTypeResolver.Resolve(name, exists); ok {
		return resolved, true
	}
	for _, pkg := range t.signatureDots {
		if fullName := pkg + "." + name; exists(fullName) {
			return fullName, true
		}
	}
	return "", false
}

// cacheTypeResolver snapshots the imports this file resolves names against,
// stamped with the revision they were taken at.
func (t *galaASTTransformer) cacheTypeResolver() {
	t.cachedTypeResolver = t.buildTypeResolver()
	t.cachedTypeResolverRev = t.importManager.Revision()
}

// buildTypeResolver creates a resolver.TypeResolver from the transformer's current state.
func (t *galaASTTransformer) buildTypeResolver() *resolver.TypeResolver {
	entries := t.importManager.All()
	imports := make([]resolver.PackageInfo, len(entries))
	for i, entry := range entries {
		imports[i] = resolver.PackageInfo{
			PkgName: entry.PkgName,
			IsDot:   entry.IsDot,
		}
	}
	return &resolver.TypeResolver{
		PackageName: t.resolutionPackage(),
		Imports:     imports,
		SkipBare:    t.useSiteBareKeysForeign(),
	}
}

// useSiteBareKeysForeign reports whether a default declared in another
// package is being lowered at a use site that keys its own declarations bare
// (`main`, `test`; see ownFunctionKey). Those bare keys are the use site's,
// which the declaring package cannot see, so while the default is lowered a
// bare name does not resolve to them.
func (t *galaASTTransformer) useSiteBareKeysForeign() bool {
	return t.loweringForeignDefault() && ownFunctionKey(t.packageName, "_") == "_"
}

// resolutionPackage is the package whose declarations a bare name resolves
// to first: the one being compiled, or, while a default declared in another
// package is lowered, that package (see transformDefaultExpr).
func (t *galaASTTransformer) resolutionPackage() string {
	if t.loweringForeignDefault() {
		return t.loweringDefault.src.pkg
	}
	return t.packageName
}

// lookupTypeAlias resolves name to the type it aliases. typeAliases is keyed by
// simple name while callers often hold a package-qualified one, so a qualified
// miss retries on the bare half.
func (t *galaASTTransformer) lookupTypeAlias(name string) (transpiler.Type, bool) {
	if underlying, ok := t.typeAliases[name]; ok {
		return underlying, true
	}
	if dotIdx := strings.LastIndex(name, "."); dotIdx != -1 {
		bare := name[dotIdx+1:]
		// std's type is never the package's own alias that shadows its name.
		if name[:dotIdx] == registry.StdPackageName && t.packageDeclaresType(bare) {
			return transpiler.NilType{}, false
		}
		if underlying, ok := t.typeAliases[bare]; ok {
			return underlying, true
		}
	}
	return transpiler.NilType{}, false
}

// bindForwardAliases puts in t.typeAliases a `type Name T` this file declares
// further down, with its target lowered as its declaration lowers it, so a
// call `Name(...)` above the declaration converts or constructs as one below
// it does. A target declared further down in turn is bound too, so a chain
// resolves whole. The returned func takes the bindings back out: the
// declaration registers the alias itself once it is walked.
//
// A generic alias, a name a local type or a type parameter in scope declares,
// and a name read inside another package's default are left as they are.
func (t *galaASTTransformer) bindForwardAliases(name string) func() {
	var restores []func()
	if t.loweringForeignDefault() {
		return func() {}
	}
	// Each hop binds its name before following the target, so a cycle stops
	// at a name already bound.
	for {
		qualifier, bare := splitPackageQualifier(name)
		d, declared := t.fileAliasDecls[bare]
		if _, walked := t.typeAliases[bare]; !declared || walked ||
			(qualifier != "" && qualifier != t.packageName) || t.activeTypeParams[bare] || t.isLocalTypeName(bare) {
			break
		}
		target, err := t.aliasTargetExpr(d)
		if err != nil || target == nil {
			break
		}
		underlying := t.astTypeToTranspilerType(target)
		if underlying.IsNil() {
			break
		}
		restores = append(restores, saveEntry(t.typeAliases, bare))
		t.typeAliases[bare] = underlying
		name = underlying.BaseName()
	}
	return func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
	}
}

// bindAllForwardAliases is bindForwardAliases for every alias this file
// declares that is not bound yet, so a field read, a match or a lambda
// result through one declared further down resolves as through one above.
// The returned func takes the bindings back out.
//
// A name it binds is recorded in forwardAliases, so a type parameter of the
// declaration spelled like it hides it (bindTypeParams), as it would before
// the alias is declared.
func (t *galaASTTransformer) bindAllForwardAliases() func() {
	if len(t.fileAliasDecls) == 0 {
		return func() {}
	}
	// Each target is lowered once per file, as bindForwardAliases lowers it.
	if t.forwardTargets == nil {
		t.forwardTargets = make(map[string]transpiler.Type, len(t.fileAliasDecls))
		for name, d := range t.fileAliasDecls {
			if target, err := t.aliasTargetExpr(d); err == nil && target != nil {
				if underlying := t.astTypeToTranspilerType(target); !underlying.IsNil() {
					t.forwardTargets[name] = underlying
				}
			}
		}
	}
	var restores []func()
	t.forwardAliases = map[string]bool{}
	for name, target := range t.forwardTargets {
		if _, walked := t.typeAliases[name]; walked {
			continue
		}
		t.forwardAliases[name] = true
		restores = append(restores, saveEntry(t.typeAliases, name))
		t.typeAliases[name] = target
	}
	return func() {
		for i := len(restores) - 1; i >= 0; i-- {
			restores[i]()
		}
		t.forwardAliases = nil
	}
}

// followAliasChain walks typ through successive alias declarations and returns
// the type the chain ends at. `type A int64; type B A` resolves B to int64,
// which is the type Go sees as the base of any receiver or literal naming B.
//
// The hop count bounds a chain that refers back to itself.
func (t *galaASTTransformer) followAliasChain(typ transpiler.Type) transpiler.Type {
	return t.walkAliasChain(typ, nil)
}

// sameUnaliased reports whether a and b name the same type once each is
// followed to the end of its alias chain (followAliasChain).
func (t *galaASTTransformer) sameUnaliased(a, b transpiler.Type) bool {
	return t.followAliasChain(a).String() == t.followAliasChain(b).String()
}

// walkAliasChain is followAliasChain stopping early at the first type stop
// accepts (a nil stop never does). The alias lookup runs first, so a type
// that names no alias costs one map lookup and never reaches stop.
func (t *galaASTTransformer) walkAliasChain(typ transpiler.Type, stop func(transpiler.Type) bool) transpiler.Type {
	for hop := 0; hop < len(t.typeAliases); hop++ {
		next, ok := t.aliasTarget(typ)
		if !ok || next.BaseName() == typ.BaseName() || stop != nil && stop(typ) {
			break
		}
		typ = next
	}
	return typ
}

// unaliased is typ followed to the end of its alias chain, and whether that
// reached a type that is not itself an alias. A chain that loops back on
// itself (malformed input) never does, so a caller recursing on the result
// cannot cycle.
func (t *galaASTTransformer) unaliased(typ transpiler.Type) (transpiler.Type, bool) {
	end := t.followAliasChain(typ)
	if end.BaseName() == typ.BaseName() {
		return typ, false
	}
	_, stillAlias := t.aliasTarget(end)
	return end, !stillAlias
}

// returnShape is the current result slot's type as the type an alias names,
// for readers that match its structure. returnSlot.typ keeps the alias
// spelling for what is emitted and reported.
func (t *galaASTTransformer) returnShape() transpiler.Type {
	return t.followAliasChain(t.returnSlot.typ)
}

// aliasTarget returns the type the alias typ names, one step down the chain,
// and false when typ does not name an alias or names a generic alias without
// its type arguments. A generic alias's target has the alias's type arguments
// substituted: `Res[int]` for `type Res[T any] Try[T]` is `Try[int]`.
//
// Exact keys only. lookupTypeAlias falls back to the bare half of a qualified
// name, which on a chain would let `geom.Point` continue through an unrelated
// local alias that happens to be called `Point`. This package's own aliases
// are keyed by bare name, so a name qualified with this package drops the
// qualifier.
func (t *galaASTTransformer) aliasTarget(typ transpiler.Type) (transpiler.Type, bool) {
	if typ == nil {
		return nil, false
	}
	key := typ.BaseName()
	if pkg := typ.GetPackage(); pkg != "" && pkg == t.packageName {
		key = strings.TrimPrefix(key, pkg+".")
	}
	return t.aliasTargetByKey(key, typ)
}

// aliasTargetByKey is aliasTarget for typ looked up under the typeAliases key
// key: a bare name for this package's aliases, `pkg.Name` for another's.
// Callers that resolve names in a package other than this one (the codec,
// reading an imported struct's fields) build the key themselves.
func (t *galaASTTransformer) aliasTargetByKey(key string, typ transpiler.Type) (transpiler.Type, bool) {
	next, ok := t.typeAliases[key]
	if !ok || next.IsNil() {
		return nil, false
	}
	// The target is spelled at package scope, where a type parameter of the
	// code here does not reach.
	next = t.qualifyHiddenOwnNames(next, key)
	meta := t.getTypeMeta(key)
	gen, isGeneric := typ.(transpiler.GenericType)
	if !isGeneric {
		if meta != nil && len(meta.TypeParams) > 0 {
			// Its target would hand the parameter names on as types.
			return nil, false
		}
		return next, true
	}
	if meta == nil || len(meta.TypeParams) != len(gen.Params) {
		// The target cannot be instantiated: returning it as declared would
		// hand its parameter names (`T`) on as if they were types.
		return nil, false
	}
	return t.substituteConcreteTypes(next, meta.TypeParams, gen.Params), true
}

// resolveStructTypeName resolves a type name to the key used in structFields/structImmutFields maps.
// Returns the original typeName if not found (for backward compatibility).
func (t *galaASTTransformer) resolveStructTypeName(typeName string) string {
	declares := func(name string) bool {
		_, ok := t.structFields[name]
		return ok
	}
	resolved, found := t.resolveTypeName(typeName, declares)
	if !found {
		resolved = typeName
	} else if len(t.structFields[resolved]) > 0 {
		return resolved
	}

	// Every declared type has a structFields entry, empty for a `type Coord
	// Point` alias, so the lookup above stops at the alias itself. Follow the
	// alias chain to reach the original's field list, which is what lets an
	// alias be constructed through. The walk starts from the name as written
	// because typeAliases is keyed by simple name.
	//
	// A chain longer than the alias map has revisited a name, so that length
	// bounds it.
	name := typeName
	for hop := 0; hop < len(t.typeAliases); hop++ {
		alias, ok := t.lookupTypeAlias(name)
		if !ok || alias.IsNil() {
			break
		}
		// BaseName drops the type arguments: `type Coords Point[int]` has to
		// look up `Point`, which is the name the field map is keyed by.
		next := alias.BaseName()
		// A primitive target has no fields and never will, so the resolver
		// sweep it would trigger can only miss.
		if next == "" || next == name || transpiler.IsPrimitiveType(next) {
			break
		}
		if r, ok := t.resolveTypeName(next, declares); ok && len(t.structFields[r]) > 0 {
			return r
		}
		name = next
	}

	return resolved
}

// isOwnGoType reports whether name is a bare type name declared by a
// hand-written .go file of the package being compiled.
func (t *galaASTTransformer) isOwnGoType(name string) bool {
	return t.richAST != nil && t.richAST.OwnGoTypes[name]
}

// packageDeclaresType reports whether the package being compiled declares a type
// named by the bare name, in a .gala file or a hand-written .go one. Such a
// name is the package's own type wherever it is written unqualified: a
// package-level declaration outranks every import, the implicit std import
// included, so a same-named std type is reachable only as `std.Name`.
func (t *galaASTTransformer) packageDeclaresType(name string) bool {
	if name == "" || strings.Contains(name, ".") {
		return false
	}
	if t.isOwnGoType(name) {
		return true
	}
	key := name
	if t.packageName != "" && t.packageName != "main" && t.packageName != "test" {
		key = t.packageName + "." + name
	}
	meta, ok := t.typeMetas[key]
	return ok && meta != nil && meta.Package == t.packageName
}

// packageDeclaresFunction reports whether the package bare names resolve in
// first (see resolutionPackage) declares a function named by the bare name, in
// a .gala file or a hand-written .go one. Written as a value (`Void()`,
// `apply(Void)`), such a name is that function, whatever type an import
// exports under it: a package-level declaration outranks every import, the
// implicit std import included. A type position still names the type, as the
// function is no type. A type parameter of the enclosing declaration hides
// the function, as it does in getFunction.
func (t *galaASTTransformer) packageDeclaresFunction(name string) bool {
	if name == "" || strings.Contains(name, ".") || t.activeTypeParams[name] {
		return false
	}
	pkg := t.resolutionPackage()
	if fm := t.functions[ownFunctionKey(pkg, name)]; fm != nil && fm.Package == pkg {
		return true
	}
	return t.ownGoFuncSignature(name) != nil
}

// namesOwnFunction reports whether a call target, with any type arguments
// (`Void[int]`), is a bare name the package declares a function under (see
// packageDeclaresFunction) and no local binding shadows (see
// shadowingScope), so the call is to that function rather than a
// construction of a same-named type an import exports.
func (t *galaASTTransformer) namesOwnFunction(fun ast.Expr) bool {
	base, _ := splitCallFunTypeArgs(fun)
	id, ok := base.(*ast.Ident)
	return ok && t.shadowingScope(id.Name) == nil && t.packageDeclaresFunction(id.Name)
}

// preludeDotImportAmbiguity reports GALA-E0087 for name, a bare name written
// as a value at ctx that the dot import dot brings in as a kind ("function" or
// "value"), when a prelude package (imported into every file without an import
// declaration) declares a type of that name. Neither import outranks the
// other: the package's own declarations and local bindings are resolved before
// this is asked, and both imports bring the name in without a qualifier. A
// type position never asks, because only the prelude's name is a type there.
// A dot import of a prelude package brings in nothing the prelude does not,
// and a default lowered from another package was written against that
// package's imports, not this file's, so neither is ambiguous here.
func (t *galaASTTransformer) preludeDotImportAmbiguity(at srcNode, name string, dot *ImportEntry, kind string) error {
	if dot == nil || t.typeNameDepth > 0 || t.loweringForeignDefault() || registry.Global.IsPreludePackage(dot.PkgName) {
		return nil
	}
	prelude := t.preludeTypePackage(name)
	if prelude == nil {
		return nil
	}
	pkg := transpiler.PackageDisplayName(dot.PkgName)
	// The prelude's qualifier: the name the file imports it under, when it
	// does, else its own name after an import the hint asks for.
	typeFix := fmt.Sprintf("add `import %q` and write `%s.%s`", prelude.ImportPath, prelude.Name, name)
	for _, entry := range t.importManager.All() {
		if entry.Path == prelude.ImportPath && !entry.IsDot && !entry.Implicit() {
			typeFix = fmt.Sprintf("write `%s.%s`", entry.Alias, name)
			break
		}
	}
	line, col := at.start()
	return galaerr.NewCodedSemanticError(
		galaerr.CodeDotImportPreludeAmbiguity,
		line, col,
		fmt.Sprintf("%q is ambiguous: it is a type of the implicitly imported package %s and a %s of the dot-imported package %s",
			name, prelude.Name, kind, pkg),
		fmt.Sprintf("qualify the name to pick one; for the %s, drop the dot from the import of %s and write `%s.%s`; for the type, %s",
			kind, pkg, pkg, name, typeFix),
	).WithSpan(col + len([]rune(name)))
}

// collectGalaDotImports records the file's dot imports that can make a bare
// name ambiguous with a prelude type (see galaDotImports).
func (t *galaASTTransformer) collectGalaDotImports() {
	t.galaDotImports = nil
	for _, entry := range t.importManager.All() {
		if entry.IsDot && t.galaPkgPaths[entry.Path] && !registry.Global.IsPreludePackage(entry.PkgName) {
			t.galaDotImports = append(t.galaDotImports, entry)
		}
	}
}

// preludeTypePackage returns the prelude package that declares a type named
// name, nil when none does.
func (t *galaASTTransformer) preludeTypePackage(name string) *registry.PackageInfo {
	for _, p := range registry.Global.PreludePackages() {
		if _, ok := t.typeMetas[p.Name+"."+name]; ok {
			return p
		}
	}
	return nil
}

// dotImportedFunction returns the dot import whose GALA package declares a
// function named name, nil when none does. The package-level vals of a dot
// import are bound in scope instead (see dotImportedVals).
func (t *galaASTTransformer) dotImportedFunction(name string) *ImportEntry {
	for _, entry := range t.galaDotImports {
		if t.importedFunction(entry, name) != nil {
			return entry
		}
	}
	return nil
}

// dotImportedGoTypeKey returns the Go type info key of the type named name
// that the hand-written .go files of a dot-imported GALA package declare
// (`ExecutionContext` under `import . "martianoff/gala/concurrent"`), or a
// dot-imported Go package (`StringSlice` under `import . "sort"`), "" when
// none does. Such a type has no GALA metadata, so a bare reference to it
// resolves to no package. A name a GALA type answers to (the package's own,
// std's, a dot import's) is that type instead.
func (t *galaASTTransformer) dotImportedGoTypeKey(name string) string {
	if t.goTypeInfo == nil || name == "" || strings.Contains(name, ".") || t.isActiveTypeParam(name) {
		return ""
	}
	key := t.dotImportedGoTypeKeyOf(name)
	// A GALA type of the name wins. Asked only on a hit, which is rare, so a
	// miss stays a few map lookups.
	if key != "" && t.resolveTypeMetaName(name) != "" {
		return ""
	}
	return key
}

// dotImportedGoTypeKeyOf is dotImportedGoTypeKey before a GALA type of the
// name is ruled out.
func (t *galaASTTransformer) dotImportedGoTypeKeyOf(name string) string {
	// Keyed by import path only: a Go package sharing the GALA package's name
	// (io/fs beside GALA's fs) files its types under the same `pkg.Name`.
	for _, entry := range t.galaDotImports {
		if key := entry.Path + "." + name; t.goTypeInfo.GetTypeData(key) != nil {
			return key
		}
	}
	if t.importManager == nil {
		return ""
	}
	for _, entry := range t.importManager.dotImports {
		if t.galaPkgPaths[entry.Path] {
			continue // a GALA package's .go files: the loop above
		}
		if key := entry.Path + "." + name; t.goTypeInfo.GetTypeData(key) != nil {
			return key
		}
	}
	return ""
}

// dotImportedGoTypeWithGalaMethods is the Go type info of the type named name,
// whose GALA metadata the caller found to hold only the methods GALA gives it,
// when a dot-imported package declares it in Go; nil otherwise.
// dotImportedGoTypeKey takes a name with metadata for a GALA type.
func (t *galaASTTransformer) dotImportedGoTypeWithGalaMethods(name string) *transpiler.GoTypeData {
	if t.goTypeInfo == nil || name == "" || strings.Contains(name, ".") || t.isActiveTypeParam(name) {
		return nil
	}
	return t.goTypeInfo.GetTypeData(t.dotImportedGoTypeKeyOf(name))
}

// resolveTypeMetaName resolves a type name to the key used in typeMetas map.
// Returns empty string if not found. A bare name the package's own .go files
// declare resolves to its `pkg.Name` key though typeMetas has no entry for it:
// the name is taken, so no other type — an import's, through the fallbacks
// of getTypeMeta — may answer for it.
func (t *galaASTTransformer) resolveTypeMetaName(typeName string) string {
	// A type parameter of the enclosing generic declaration is no declared
	// type, whatever else shares its name (see resolveTypeName).
	if t.activeTypeParams[typeName] {
		return ""
	}
	// A bare name the package's own hand-written .go files declare is that
	// type, whatever an import also exports under the name: Go resolves it in
	// the package scope first, and so must the transpiler. It has no GALA
	// metadata, so the key it resolves to names it without being in typeMetas;
	// the type is emitted unqualified, as every current-package type is.
	if t.isOwnGoType(typeName) {
		return t.packageName + "." + typeName
	}
	resolved, _ := t.resolveTypeName(typeName, func(name string) bool {
		_, ok := t.typeMetas[name]
		return ok
	})
	return resolved
}

// getTypeMeta resolves a type name and returns the corresponding TypeMetadata.
// This is the preferred method for accessing type metadata - it handles all
// resolution scenarios including package prefixes, std library fallback, and imports.
//
// Resolution precedence:
//  1. Exact match
//  2. Current package prefix (the package's own types shadow std's)
//  3. std package prefix (for standard library types)
//  4. Dot-imported packages
//
// A named import's types are reached only as `pkg.Name`.
//
// Returns nil if the type is not found.
func (t *galaASTTransformer) getTypeMeta(typeName string) *transpiler.TypeMetadata {
	resolved := t.resolveTypeMetaName(typeName)
	if resolved == "" {
		// Fallback: check the primary RichAST directly in case metadata was added
		// after the initial copy (e.g., by sibling scanning or late analysis).
		if t.richAST != nil {
			resolved2, found := t.resolveTypeName(typeName, func(name string) bool {
				_, ok := t.richAST.Types[name]
				return ok
			})
			if found {
				return t.richAST.Types[resolved2]
			}
		}
		return nil
	}
	return t.typeMetas[resolved]
}

// userDefinedMethodFlags reports whether the user has explicitly declared
// Copy / Equal / Unapply methods on the given type. The transpiler auto-generates
// each of these methods on every struct (and sealed parent), but a user-supplied
// definition must take precedence — emitting both would produce a duplicate-method
// error in the generated Go.
func (t *galaASTTransformer) userDefinedMethodFlags(typeName string) (hasCopy, hasEqual, hasUnapply bool) {
	declared := t.declaresMethods(typeName, "Copy", "Equal", "Unapply")
	return declared["Copy"], declared["Equal"], declared["Unapply"]
}

// declaresMethods reports, keyed by method name, which of names the type
// declares itself — in GALA, or in a hand-written .go file of its package — so
// a method the transformer would synthesize is skipped instead of colliding.
func (t *galaASTTransformer) declaresMethods(typeName string, names ...string) map[string]bool {
	declared := make(map[string]bool, len(names))
	meta := t.getTypeMeta(typeName)
	if meta == nil {
		return declared
	}
	goMethods := t.goMethodsOnGalaType(meta)
	for _, name := range names {
		_, inGala := meta.Methods[name]
		_, inGo := goMethods[name]
		declared[name] = inGala || inGo
	}
	return declared
}

// getTypeMetaResolved returns the type metadata and the resolved (canonical) type name.
// Use this when you need both the metadata and the resolved name to avoid double resolution.
func (t *galaASTTransformer) getTypeMetaResolved(typeName string) (*transpiler.TypeMetadata, string) {
	resolved := t.resolveTypeMetaName(typeName)
	if resolved == "" {
		// Fallback: check the primary RichAST directly for late-added metadata.
		if t.richAST != nil {
			resolved2, found := t.resolveTypeName(typeName, func(name string) bool {
				_, ok := t.richAST.Types[name]
				return ok
			})
			if found {
				return t.richAST.Types[resolved2], resolved2
			}
		}
		return nil, ""
	}
	return t.typeMetas[resolved], resolved
}

// traceType records a type resolution event when tracing is enabled.
// This is a no-op when traceTypeResolution is false, so it is safe to
// call on every resolution path without measurable overhead.
func (t *galaASTTransformer) traceType(expr ast.Expr, result transpiler.Type, method string) {
	if !t.traceTypeResolution {
		return
	}
	line := 0
	// We don't have a Go token.FileSet for position mapping (the GALA source
	// positions come from ANTLR, not from Go AST nodes), so line stays 0 for
	// Go AST expressions. The file path is still useful for multi-file builds.
	t.typeTraces = append(t.typeTraces, TypeTraceEntry{
		ExprStr: formatExprForTrace(expr),
		Result:  result,
		Method:  method,
		File:    t.filePath,
		Line:    line,
	})
}

// DumpTypeTrace writes all recorded type resolution events to w.
// Each line has the format: [file:line] exprStr -> result (via method)
func (t *galaASTTransformer) DumpTypeTrace(w io.Writer) {
	for _, entry := range t.typeTraces {
		resultStr := "<nil>"
		if entry.Result != nil {
			resultStr = entry.Result.String()
			if resultStr == "" {
				resultStr = "<NilType>"
			}
		}
		fmt.Fprintf(w, "[%s:%d] %s -> %s (via %s)\n", entry.File, entry.Line, entry.ExprStr, resultStr, entry.Method)
	}
}

// formatExprForTrace produces a short human-readable representation of a Go AST expression.
func formatExprForTrace(expr ast.Expr) string {
	if expr == nil {
		return "<nil>"
	}
	// Use go/printer for a compact representation, falling back to type name.
	var buf strings.Builder
	fset := token.NewFileSet()
	if err := printer.Fprint(&buf, fset, expr); err != nil {
		return fmt.Sprintf("<%T>", expr)
	}
	s := buf.String()
	// Truncate very long expressions for readability.
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}
