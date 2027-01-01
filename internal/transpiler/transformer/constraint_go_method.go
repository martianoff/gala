package transformer

import (
	"errors"
	"go/ast"
	"go/token"
	"maps"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
)

// Inferring a type argument from a Go method.
//
// Inference from a constraint reads the methods of GALA types (see
// constraint_inference.go). That leaves a call open whose argument is of a type
// Go declares: `advance(lib.MakePlain(), (n) => n + 1)` with `C Nexter[T, C]`.
// The type's Go method determines T there, but GALA does not always know which
// method a value has, and elsewhere something else in the call may bind T. So a
// Go method is read only for a file that is rejected for want of such a type
// argument. That is known once the whole file has failed: the error can be
// caught and the value lowered again against another type. Then the file is
// lowered a second time, from scratch, with each call GALA would report so
// taking the type arguments its Go methods give, as if they were written. They
// are the only ones it can have: C implements the constraint with no other T.

// inferenceSite is a call GALA reports as leaving a type argument open, by the
// error's code and position.
type inferenceSite struct {
	code      galaerr.ErrorCode
	line, col int
}

// uninferredSite is the call reported at line, col with GALA-E0067.
func uninferredSite(line, col int) inferenceSite {
	return inferenceSite{galaerr.CodeUninferredTypeArgument, line, col}
}

// transformWithGoMethods is transform, run a second time for a file rejected at
// a call that its Go methods settle. A file that is accepted, or rejected for
// another reason, is lowered once. The second run starts from what the first
// did: another transformer, and richAST without what lowering adds to it. When
// it fails too, all of it is dropped, and the first run's error and results
// stand.
func (t *galaASTTransformer) transformWithGoMethods(richAST *transpiler.RichAST, collectLSPMetadata bool) (*token.FileSet, *ast.File, error) {
	t.goMethodCandidates = nil
	fresh := *richAST
	fresh.Types = maps.Clone(richAST.Types)
	fset, file, err := t.transform(richAST, collectLSPMetadata)
	if !t.failedAtCandidate(err) {
		return fset, file, err
	}
	second := t.again()
	secondSet, secondFile, secondErr := second.transform(&fresh, collectLSPMetadata)
	if secondErr != nil {
		return fset, file, err
	}
	*richAST = fresh
	*t = *second
	// The next file t lowers starts with a first run.
	t.settlesByGoMethods = false
	return secondSet, secondFile, nil
}

// failedAtCandidate reports whether err, what lowering failed with, is at a call
// that its Go methods settle.
func (t *galaASTTransformer) failedAtCandidate(err error) bool {
	var se *galaerr.SemanticError
	return errors.As(err, &se) && t.goMethodCandidates[inferenceSite{se.Code, se.Line, se.Column}]
}

// settlesPackageVal lowers decl, a package-level val or var that failed to lower
// with err, by the Go methods of its calls, and reports whether that settles it.
// The declaration is lowered once more without them first, now as its file's own
// transform does it, with every alias of the file in scope: one that lowers so
// has a type that does not come from a Go method.
func (t *galaASTTransformer) settlesPackageVal(decl native.GalaNodeRef, err error) bool {
	if !t.failedAtCandidate(err) {
		return false
	}
	defer t.bindAllForwardAliases()()
	if err := t.lowersCleanly(decl); !t.failedAtCandidate(err) {
		return false
	}
	t.settlesByGoMethods = true
	defer func() { t.settlesByGoMethods = false }()
	return t.lowersCleanly(decl) == nil
}

// again is a transformer configured as t is, with none of its state, that
// settles calls by their Go methods.
func (t *galaASTTransformer) again() *galaASTTransformer {
	second := NewGalaASTTransformer().(*galaASTTransformer)
	second.dependency = t.dependency
	// Known for the files lowered before this one, too.
	second.galaPkgPaths = maps.Clone(t.galaPkgPaths)
	second.onRun = t.onRun
	second.onNativeDecl, second.onNativeStmt, second.onNativeType = t.onNativeDecl, t.onNativeStmt, t.onNativeType
	second.onNativeLambda, second.onNativeCapture, second.onNativeExpr = t.onNativeLambda, t.onNativeCapture, t.onNativeExpr
	second.onNativeShape, second.onNativeCase, second.onParsedExpr = t.onNativeShape, t.onNativeCase, t.onParsedExpr
	second.settlesByGoMethods = true
	return second
}

// goMethodTypeArgs is the type argument of every one of typeParams, those bound
// has and those the Go methods its constraints require give, for the call about
// to be reported at site. It is nil when they do not give them all, and in the
// first run, which only notes that they would (transformWithGoMethods).
func (t *galaASTTransformer) goMethodTypeArgs(site inferenceSite, typeParams []string, constraints, bound map[string]transpiler.Type) []ast.Expr {
	all := maps.Clone(bound)
	for tp, typ := range all {
		if transpiler.IsUnusable(typ) || typ.IsAny() {
			delete(all, tp)
		}
	}
	t.readsGoMethods = true
	defer func() { t.readsGoMethods = false }()
	t.inferFromConstraints(typeParams, constraints, all)
	for _, tp := range typeParams {
		if typ := all[tp]; typ == nil || !t.isSettledType(typ) || !t.spellableHere(typ) {
			return nil
		}
	}
	for _, tp := range typeParams {
		if c := constraints[tp]; transpiler.IsInterfaceConstraint(c) && !t.hasMethodsOf(all[tp], t.substituteInType(c, all)) {
			return nil
		}
	}
	if !t.settlesByGoMethods {
		if t.goMethodCandidates == nil {
			t.goMethodCandidates = make(map[inferenceSite]bool)
		}
		t.goMethodCandidates[site] = true
		return nil
	}
	typeArgs := make([]ast.Expr, len(typeParams))
	for i, tp := range typeParams {
		typeArgs[i] = t.typeToExpr(all[tp])
	}
	return typeArgs
}

// hasMethodsOf reports whether typ, a type argument, is known to have every
// method its constraint requires, with the signature it requires.
func (t *galaASTTransformer) hasMethodsOf(typ, constraint transpiler.Type) bool {
	required, ok := t.requiredMethods(t.followAliasChain(constraint))
	if !ok {
		return false
	}
	method, listed := t.methodsOf(typ)
	for _, want := range required() {
		var have ifaceMethod
		found := false
		if listed {
			have, found = method(want.name)
		}
		if !found {
			have, found = t.goMethodOf(typ, want.name)
		}
		if !found || !want.exact || !have.exact || t.signatureMismatch(have, want) != "" {
			return false
		}
	}
	return true
}

// spellableHere reports whether the generated Go can name typ in this package.
// It cannot where the file does not import the type's package and the package is
// not named by the last segment of its path: the import GALA adds is dropped
// again (#1995).
func (t *galaASTTransformer) spellableHere(typ transpiler.Type) bool {
	if transpiler.ContainsUnusable(typ) || transpiler.ContainsHiddenStruct(typ) {
		return false
	}
	if _, internal := t.unimportableType(typ); internal {
		return false
	}
	if transpiler.FirstType(typ, func(x transpiler.Type) bool {
		nt, isNamed := x.(transpiler.NamedType)
		return isNamed && nt.ImportPath != "" && !t.isOwnPackageType(nt) && !t.importsGoPath(nt.ImportPath) &&
			transpiler.LastPathSegment(nt.ImportPath) != nt.Package
	}) != nil {
		return false
	}
	return !transpiler.ContainsUnexportedOf(typ, func(pkg string) bool { return pkg != "" && !t.isLocalPackage(pkg) })
}

// goMethodOf is the method name a value of type typ has from Go, while a call is
// settled by its Go methods (goMethodTypeArgs): of a type Go declares, whether
// or not GALA gives it methods too. A method Go declares on the pointer is not a
// value's. One that is not found may still exist, promoted or declared once per
// platform, where it is not known which one the value has
// (GoTypeData.UnsureMethods). So its absence says nothing.
func (t *galaASTTransformer) goMethodOf(typ transpiler.Type, name string) (ifaceMethod, bool) {
	if !t.readsGoMethods {
		return ifaceMethod{}, false
	}
	typ = t.followAliasChain(typ)
	sig := t.goMethodSignature(typ, name)
	if sig == nil {
		return ifaceMethod{}, false
	}
	ptr, isPtr := typ.(transpiler.PointerType)
	if isPtr {
		typ = ptr.Elem
	}
	if _, data := t.goTypeDataFor(receiverBase(typ)); data == nil || data.UnsureMethods[name] || !isPtr && data.PointerMethods[name] {
		return ifaceMethod{}, false
	}
	m := ifaceMethod{name: name, results: sig.Returns, variadic: sig.IsVariadic, exact: !sig.Inexact && !sig.IsVariadic}
	for _, p := range sig.Params {
		m.params = append(m.params, p.Type)
	}
	return m, true
}
