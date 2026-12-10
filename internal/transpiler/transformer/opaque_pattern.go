package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"sort"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// The opaque-type pattern
//
// `case UserID(n)` unwraps an opaque value to its underlying value and
// matches the single sub-pattern against it: `n` binds an int64, `UserID(0)`
// compares it with a literal, `UserID(_)` ignores it. On a subject of the
// opaque type the pattern always matches; on an `any` (or interface) subject
// it first asserts the opaque type, which a value of the underlying type does
// not satisfy. Nothing is generated on the type: the pattern lowers to a Go
// conversion, so the type's method set stays as declared.

// generateOpaquePattern lowers `case Name(p)` for the opaque type meta.
func (t *galaASTTransformer) generateOpaquePattern(
	meta *transpiler.TypeMetadata,
	rawName string,
	args argsSrc,
	explicitTypeArgs []exprSrc,
	objExpr ast.Expr,
	matchedType transpiler.Type,
	pat patExpr,
) (ast.Expr, []ast.Stmt, error) {
	line, col := pat.start()
	name := t.opaqueName(meta)
	failAt := func(at srcNode, format string, a ...any) (ast.Expr, []ast.Stmt, error) {
		l, c := at.start()
		return nil, nil, galaerr.NewSemanticErrorAt(l, c, fmt.Sprintf(format, a...))
	}
	if len(args.list) != 1 {
		// The caret spans the callee as written (an import alias included).
		written := pat.sourceText()
		if i := strings.IndexAny(written, "(["); i > 0 {
			written = written[:i]
		}
		return nil, nil, galaerr.NewCodedSemanticError(galaerr.CodeOpaquePatternArity,
			line, col,
			fmt.Sprintf("the opaque-type pattern %s(...) takes exactly one sub-pattern, got %d", name, len(args.list)),
			fmt.Sprintf("%s unwraps to its one underlying value: write %s(v) to bind it, %s(_) to ignore it", name, name, name),
		).WithSpan(col + len([]rune(written)))
	}
	arg := args.list[0]
	if field, _ := arg.name(); field != "" || !arg.pattern().ok() {
		// `UserID(id = n)` names a field an opaque type does not have, and a
		// lambda is no pattern.
		return failAt(arg.at(), "the sub-pattern of %s(...) is a single pattern for its underlying value, as in %s(v)", name, name)
	}
	if explicitTypeArgs != nil {
		if n := len(explicitTypeArgs); n != len(meta.TypeParams) {
			return failAt(pat.at(), "%s takes %d type argument(s), got %d", name, len(meta.TypeParams), n)
		}
	}

	// Classify the subject: an interface value is asserted to the opaque
	// type; a value of a type parameter is asserted through `any`, so the
	// pattern never matches a value of another type with the same
	// underlying type; a value of the opaque type itself is converted. A
	// subject of unknown type is an error rather than a guess.
	if matchedType == nil || transpiler.IsUnusable(matchedType) {
		return failAt(pat.at(), "cannot infer the type of the value matched against %s(...); give it a declared type", name)
	}
	subjectType := t.followAliasChain(matchedType)
	var ifaceMethods []string
	iface, dynamic := false, false
	switch {
	case subjectType.IsAny():
		iface = true
	case t.isTypeParamSubject(subjectType):
		dynamic = true
	default:
		ifaceMethods, iface = t.interfaceMethodNames(subjectType)
	}
	if iface {
		// An interface holds the opaque type only if the type implements it.
		if missing := t.missingInterfaceMethods(meta, ifaceMethods); len(missing) > 0 {
			return failAt(pat.at(), "%s does not implement %s (missing %s), so a %s value never holds one",
				name, matchedType.String(), strings.Join(missing, ", "), matchedType.String())
		}
	}

	// The type the pattern names: asserted to, a generic (phantom-typed) one
	// must spell its type arguments, `case Id[User](n)`.
	var assertType ast.Expr
	var instantiated transpiler.Type
	if iface || dynamic || explicitTypeArgs != nil {
		var err error
		if assertType, instantiated, err = t.structPatternAssertType(rawName, explicitTypeArgs, pat); err != nil {
			return nil, nil, err
		}
	}

	chain := siblingChain{t: t}
	base := objExpr
	assertSubject := func(subject ast.Expr) {
		var stmt ast.Stmt
		var ok ast.Expr
		base, stmt, ok = t.assertPatternSubject(subject, assertType)
		// Read first: the sub-pattern below runs once it holds (see siblingChain).
		chain.stmts = append(chain.stmts, stmt)
		chain.conds = append(chain.conds, ok)
	}
	viaAny := func() ast.Expr { return &ast.CallExpr{Fun: ast.NewIdent("any"), Args: []ast.Expr{objExpr}} }
	switch {
	case iface:
		assertSubject(objExpr)
	case dynamic:
		assertSubject(viaAny())
	default:
		// A pattern spelling type arguments, `case Id[Order](n)`, must name
		// the subject's own instantiation.
		patType := subjectType
		if instantiated != nil {
			patType = instantiated
		}
		subject := t.opaqueMeta(subjectType)
		if subject == nil || !t.sameOpaqueType(subjectType, subject, patType, meta) {
			return failAt(pat.at(), "the pattern %s(...) cannot match a value of type %s", name, matchedType.String())
		}
		// When the subject's type arguments are still open (`Id[T]` inside a
		// generic declaration) or unknown, the instantiation the pattern
		// names is checked at run time.
		if explicitTypeArgs != nil && t.hasOpenTypeArg(subjectType, meta) {
			assertSubject(viaAny())
		}
	}

	sub := arg.pattern()
	if isWildcard(sub.text()) {
		if cast, asserted := base.(*ast.Ident); asserted && base != objExpr {
			// Only the assertion is checked; its value goes unused.
			chain.stmts = blankAssignTempVar(chain.stmts, cast.Name)
		}
		return chain.result()
	}
	underlying, ok := t.underlyingOf(meta)
	if !ok {
		return failAt(pat.at(), "the underlying type of opaque type %s is unknown", name)
	}
	switch sub.kind() {
	case patKindExpr:
		text := sub.expr().text()
		if inner := t.opaqueTypeOfPatternValue(sub.expr()); inner != nil {
			if inner.Package == meta.Package && inner.Name == meta.Name {
				return failAt(sub.at(), "%s is already a %s: match it with `case %s`, not inside %s(...)", text, name, text, name)
			}
			return failAt(sub.at(), "%s has type %s, but the value inside %s(...) has type %s",
				text, t.opaqueName(inner), name, underlying.String())
		}
		elemExpr := &ast.CallExpr{Fun: t.typeToExpr(underlying), Args: []ast.Expr{base}}
		nestedCond, nestedStmts, err := t.transformExpressionPatternWithType(sub.expr(), elemExpr, underlying)
		if err != nil {
			return nil, nil, err
		}
		if err := chain.add(nestedCond, nestedStmts, "", nil); err != nil {
			return nil, nil, err
		}
	case patKindTyped:
		return failAt(sub.at(), "the value inside %s(...) is always a %s; bind it with a name, not a typed pattern", name, underlying.String())
	default:
		return failAt(sub.at(), "unsupported sub-pattern inside %s(...)", name)
	}
	// A sub-pattern that reads nothing (`case UserId((_))`) leaves the
	// assertion's value unread.
	if cast, asserted := base.(*ast.Ident); asserted && base != objExpr {
		discardUnreadCast(&chain, cast.Name)
	}
	return chain.result()
}

// holdsAnyType reports whether a match subject of type typ (usable) may hold
// a value of a type other than its own: it is an interface (`any` included)
// or a type parameter in scope.
func (t *galaASTTransformer) holdsAnyType(typ transpiler.Type) bool {
	return t.isTypeParamSubject(t.followAliasChain(typ)) || t.isInterfaceType(typ)
}

// isTypeParamSubject reports whether a match subject's type is a type
// parameter in scope, whose values may be of any type.
func (t *galaASTTransformer) isTypeParamSubject(typ transpiler.Type) bool {
	b, ok := typ.(transpiler.BasicType)
	return ok && t.isActiveTypeParam(b.Name)
}

// opaqueTypeOfPatternValue returns the opaque type of the value a sub-pattern
// compares with when it names one (see stablePatternValueType), or nil.
func (t *galaASTTransformer) opaqueTypeOfPatternValue(expr patExpr) *transpiler.TypeMetadata {
	typ, ok := t.stablePatternValueType(expr)
	if !ok {
		return nil
	}
	return t.opaqueMeta(typ)
}

// stablePatternValueType returns the type of the value a sub-pattern compares
// with when it names one — a stable identifier (`Debug`, see
// isStableIdentifierPattern) or a qualified value (`billing.Guest`) — read
// through a val's Immutable wrapper; ok is false for any other pattern. A
// lowercase name binds instead, and other expressions are left to the pattern
// they are.
func (t *galaASTTransformer) stablePatternValueType(expr patExpr) (typ transpiler.Type, ok bool) {
	text := expr.text()
	qualifier, bare := splitPackageQualifier(text)
	if !token.IsIdentifier(bare) || (qualifier != "" && !token.IsIdentifier(qualifier)) {
		return nil, false
	}
	if qualifier != "" {
		goExpr, err := t.lowerPatExpr(expr)
		if err != nil {
			return nil, false
		}
		return unwrapGalaType(t.probeExprType(goExpr)), true
	}
	if !t.isSimpleIdentifier(text) || !t.isStableIdentifierPattern(text) {
		return nil, false
	}
	typ = t.getType(text)
	if transpiler.IsUnusable(typ) && t.richAST != nil {
		if pv := t.richAST.PackageVals[text]; pv != nil {
			typ = pv.Type
		}
	}
	return unwrapGalaType(typ), true
}

// hasOpenTypeArg reports whether the type arguments of typ, a subject of the
// generic opaque type meta, are not all known: one is still open (a type
// parameter in scope), or typ names the type without them.
func (t *galaASTTransformer) hasOpenTypeArg(typ transpiler.Type, meta *transpiler.TypeMetadata) bool {
	g, ok := typ.(transpiler.GenericType)
	if !ok {
		return len(meta.TypeParams) > 0
	}
	for _, p := range g.Params {
		if _, closed := t.typeArgKey(p); !closed {
			return true
		}
	}
	return false
}

// assertPatternSubject asserts an interface-typed match subject to
// assertType: it declares `cast, ok := std.As[assertType](subject)` and
// returns the cast value, the declaration, and the condition that the
// assertion held. std.As is the Go assertion plus a look through std's own
// transparent wrappers (Immutable, a recovered panic's error), as for a type
// pattern `case x: T`.
func (t *galaASTTransformer) assertPatternSubject(objExpr, assertType ast.Expr) (*ast.Ident, ast.Stmt, *ast.Ident) {
	castName := t.nextTempVar()
	okName := t.nextTempVar()
	stmt := t.patternDefine([]string{castName, okName}, []patternType{exprType(assertType), boolPatternType},
		t.stdAsCall(assertType, objExpr))
	return ast.NewIdent(castName), stmt, ast.NewIdent(okName)
}

// isInterfaceType reports whether typ is statically an interface — `any`,
// `error`, or another GALA or Go interface — so a value of it holds some
// other, dynamic type.
func (t *galaASTTransformer) isInterfaceType(typ transpiler.Type) bool {
	if transpiler.IsUnusable(typ) {
		return false
	}
	typ = t.followAliasChain(typ)
	if typ.IsAny() {
		return true
	}
	if b, ok := typ.(transpiler.BasicType); ok && transpiler.IsPrimitiveType(b.Name) {
		return b.Name == "error"
	}
	// A Go type is what its Go declaration says; an alias, what its target
	// is, which for one Go type info does not describe is known only when it
	// is predeclared (`type Failure = error`).
	if td, target := t.goTypeDataThroughAliases(typ); td != nil {
		if td.Kind == "alias" {
			return target != nil && (target.IsAny() || isErrorType(target))
		}
		return td.Kind == "interface"
	}
	// Unlike interfaceMethodNames, a GALA interface with no methods counts:
	// it holds any value.
	meta := t.getTypeMeta(typ.BaseName())
	return meta != nil && meta.IsInterface
}

// isGoTypeWithoutInfo reports whether typ, through any GALA aliases, is a type
// of a Go package that this file's Go type information does not describe:
// one reached through another GALA package, such as the `io.Reader` field of
// a struct that package declares, when this file does not import `io`. So is
// a Go alias of such a type (`type ExecutionContext =
// go_interop.ExecutionContext` in a mixed GALA+Go package, when this file has
// no Go type information for go_interop).
func (t *galaASTTransformer) isGoTypeWithoutInfo(typ transpiler.Type) bool {
	if td, target := t.goTypeDataThroughAliases(typ); td != nil && td.Kind == "alias" {
		// An instance of a generic type (`otherpkg.Iter[int]`) is a type of
		// its base's package, described when the base is.
		if gen, isGeneric := target.(transpiler.GenericType); isGeneric {
			if t.goTypeInfo.GetTypeData(t.goTypeLookupName(gen.Base)) != nil {
				return false
			}
			target = gen.Base
		}
		nt, named := target.(transpiler.NamedType)
		return named && !t.isOwnPackageType(nt)
	}
	nt, ok := t.followAliasChain(typ).(transpiler.NamedType)
	if !ok || !t.isGoTyped(nt) || t.isOwnPackageType(nt) {
		return false
	}
	return t.goTypeInfo == nil || t.goTypeInfo.GetTypeData(t.goTypeLookupName(nt)) == nil
}

// interfaceMethodNames returns the methods an interface type requires, and
// false when typ is not an interface that may hold an opaque value among
// other things: `error`, a GALA interface, or a Go interface type.
func (t *galaASTTransformer) interfaceMethodNames(typ transpiler.Type) ([]string, bool) {
	if transpiler.IsUnusable(typ) {
		return nil, false
	}
	if b, ok := typ.(transpiler.BasicType); ok && b.Name == "error" {
		return []string{"Error"}, true
	}
	// A Go type (of a Go package, or of this package's .go files) is what its
	// Go declaration says, whatever metadata was synthesized for it.
	if td, target := t.goTypeDataThroughAliases(typ); td != nil {
		if td.Kind == "alias" && isErrorType(target) {
			return []string{"Error"}, true
		}
		if td.Kind != "interface" {
			return nil, false
		}
		return slices.Collect(maps.Keys(td.Methods)), true
	}
	if meta := t.getTypeMeta(typ.BaseName()); meta != nil {
		if !meta.IsInterface || len(meta.Methods) == 0 {
			return nil, false
		}
		return slices.Collect(maps.Keys(meta.Methods)), true
	}
	return nil, false
}

// missingInterfaceMethods returns the methods of required (an interface's
// method set) that the type meta describes does not have — declared in GALA, in
// a .go file of its package, or generated (Hash, Compare) — sorted.
func (t *galaASTTransformer) missingInterfaceMethods(meta *transpiler.TypeMetadata, required []string) []string {
	if len(required) == 0 {
		return nil
	}
	goMethods := t.goMethodsOnGalaType(meta)
	var missing []string
	for _, m := range required {
		_, inGala := meta.Methods[m]
		_, inGo := goMethods[m]
		if !inGala && !inGo && !t.isSynthesizedOpaqueMethod(meta, m) {
			missing = append(missing, m)
		}
	}
	sort.Strings(missing)
	return missing
}
