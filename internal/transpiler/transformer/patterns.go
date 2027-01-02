package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"sort"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// This file contains pattern transformation logic extracted from match.go
// Functions related to pattern matching, extractors, and type extraction

// blankAssignTempVar appends `_ = varName` to suppress Go's "declared and not used" error
// for internal temporary variables (_tmp_*). User-facing pattern variables are checked
// for usage by transformCaseClauseWithType and produce a GALA compiler error if unused.
func blankAssignTempVar(stmts []ast.Stmt, varName string) []ast.Stmt {
	return append(stmts, &ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent("_")},
		Tok: token.ASSIGN,
		Rhs: []ast.Expr{ast.NewIdent(varName)},
	})
}

func (t *galaASTTransformer) transformPatternWithType(pat patSrc, objExpr ast.Expr, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	if isWildcard(pat.text()) {
		return ast.NewIdent("true"), nil, nil
	}

	switch pat.kind() {
	case patKindExpr:
		return t.transformExpressionPatternWithType(pat.expr(), objExpr, matchedType)
	case patKindTyped:
		return t.transformTypedPattern(pat, objExpr, matchedType)
	case patKindRest:
		// Rest pattern like "rest..." or "_..." - these should only appear in argument lists
		// If we get here, it's an error (rest patterns must be part of a sequence pattern)
		return nil, nil, semanticErrorAtStart(pat.at(), "rest pattern (...) can only be used as the last argument in a sequence pattern like Array(first, second, rest...)")
	default:
		line, col := pat.at().start()
		return nil, nil, galaerr.NewCodedSemanticError(
			galaerr.CodeUnknownPatternType,
			line, col,
			fmt.Sprintf("unrecognized pattern syntax (grammar rule %s)", pat.ruleName()),
			"this usually means a new grammar rule is missing transformer support; please report at github.com/martianoff/gala/issues",
		)
	}
}

func (t *galaASTTransformer) transformExpressionPatternWithType(pat patExpr, objExpr ast.Expr, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	text := pat.text()
	if isWildcard(text) {
		return ast.NewIdent("true"), nil, nil
	}

	// Parentheses only group: `(p)` is p, so `(x)` binds as `x` does, as the
	// coverage check reads it (see unparenPattern; a whole case pattern or an
	// argument's is already read without them, see nativePat).
	if inner := unparenPattern(pat); inner.node != pat.node {
		return t.transformExpressionPatternWithType(inner, objExpr, matchedType)
	}

	// A sub-pattern naming a variant of its value's sealed view tests the
	// view (see subPatternView). A whole case pattern is already matched
	// against the view when it reads one (see sealedViewForCases).
	if view, err := t.subPatternView(pat, matchedType); err != nil {
		return nil, nil, err
	} else if view != nil {
		viewObj, err := t.viewSubjectAt(objExpr, matchedType, pat.at())
		if err != nil {
			return nil, nil, err
		}
		// Read the view once for the whole sub-pattern, its alternatives
		// included.
		viewVar := t.nextTempVar()
		cond, stmts, err := t.transformExpressionPatternWithType(pat, ast.NewIdent(viewVar), view)
		if err != nil {
			return nil, nil, err
		}
		read := t.patternDefine([]string{viewVar}, []patternType{t.lazyKnownType(view)}, viewObj)
		return cond, blankAssignTempVar(append([]ast.Stmt{read}, stmts...), viewVar), nil
	}

	if strings.Contains(text, "|") {
		if alts, err := t.patternAlternatives(pat); err != nil {
			return nil, nil, err
		} else if alts != nil {
			return t.transformAlternativePattern(alts, objExpr, matchedType)
		}
	}

	// Tuple pattern with parentheses syntax: (a, b, c) => Tuple3(a, b, c)
	if elems, ok := pat.tupleElems(); ok && len(elems) >= 2 {
		// This is a tuple pattern (a, b, c) - transform to TupleN pattern
		return t.transformTuplePattern(pat, elems, objExpr, matchedType)
	}

	// Package-qualified constructor pattern: pkg.Ctor(args) or pkg.Ctor[T](args) — e.g. `case acp.Acked()`
	// or `case acp.OutcomeResult(x)`. Sealed-case companions and structs from a
	// qualified import are registered under their qualified name (e.g. "acp.Acked"),
	// so resolve that name and route through the same extractor/struct logic. This
	// MUST come before the unqualified call-pattern check, whose two-suffix branch
	// assumes `Ctor[T](...)` and would otherwise leave this shape to fall through to
	// a (wrong) simple binding of the package identifier.
	if call, ok := pat.qualifiedCallPattern(); ok {
		pkgAst, err := t.lowerPatternHead(call)
		if err != nil {
			return nil, nil, err
		}
		if pkgIdent, isIdent := pkgAst.(*ast.Ident); isIdent && t.importManager.IsPackage(pkgIdent.Name) {
			qTypeArgs := call.typeArgs.typeArgs()
			// `case pkg.R(x)` where R is an imported extractor val/var.
			if b, ok := t.lookupBinding(pkgIdent.Name, call.ctor); ok && qTypeArgs == nil {
				if expr, stmts, handled, err := t.tryBindingExtractorPattern(b, call.args, objExpr, matchedType, pat); handled {
					return expr, stmts, err
				}
			}
			pkgName := pkgIdent.Name
			if actual, ok := t.importManager.ResolveAlias(pkgName); ok {
				pkgName = actual
			}
			rawName := pkgName + "." + call.ctor
			return t.transformConstructorCallPattern(rawName, call.args, qTypeArgs, objExpr, matchedType, pat)
		}
	}

	// Extractor - check for call patterns like Left(n), Some(x), IntStack(first, second, _...) etc.
	// This check must come BEFORE the simple binding check because a pattern like `Foo(x)`
	// has a primary with identifier `Foo`, but it's not a simple binding.
	// Also handles generic patterns with explicit type arguments like Unwrap[int](v).
	if call, ok := pat.callPattern(); ok {
		// An extractor names a type or companion, never a function.
		t.typeNameDepth++
		patternExpr, err := t.lowerPatternHead(call)
		t.typeNameDepth--
		if err != nil {
			return nil, nil, err
		}

		// If it's a type name, determine how to match it.
		// First try to get the name from the transformed AST.
		rawName := t.getBaseTypeName(patternExpr)

		// If rawName is empty, the identifier may have been wrapped in .Get() (val variable).
		// Fall back to extracting the identifier directly from the parse tree.
		if rawName == "" {
			rawName = call.head.primaryIdent()
		}

		return t.transformConstructorCallPattern(rawName, call.args, call.typeArgs.typeArgs(), objExpr, matchedType, pat)
	}

	if variant, parent := t.qualifiedCase(pat); variant != nil {
		// `case shapes.Circle` spells none of the case's fields, and on a
		// subject that may hold any type `case std.None` cannot name the type
		// arguments of the case it tests: both are errors (GALA-E0039).
		if caseUntestable(variant, parent, t.holdsAnyTypeKnown(matchedType)) {
			return nil, nil, t.untestableCaseError(pat.text(), variant, parent, matchedType, pat.at())
		}
		// `case shapes.Square` is `case shapes.Square()`, as the unqualified
		// spelling is.
		return t.transformConstructorCallPattern(parent.Package+"."+variant.Name, argsSrc{}, nil, objExpr, matchedType, pat)
	}

	// Simple Binding - bind variable with the matched type
	// This check comes after the extractor check because extractors like `Foo(x)` have a primary
	// with an identifier, but they're not simple bindings.
	return t.transformSimpleBindingOrLiteral(pat, objExpr, matchedType)
}

// qualifiedZeroFieldCase returns the name a pattern `pkg.Name` resolves to —
// "shapes.Square", with an import alias resolved — when it names a zero-field
// sealed case (see qualifiedCase). It returns "" for anything else.
func (t *galaASTTransformer) qualifiedZeroFieldCase(pat patExpr) string {
	if variant, parent := t.qualifiedCase(pat); variant != nil && len(variant.FieldNames) == 0 {
		return parent.Package + "." + variant.Name
	}
	return ""
}

// qualifiedCase returns the sealed case a pattern `pkg.Name` names, and its
// sealed type, when pkg is an imported package and Name a case it declares
// and exports. It returns nils for anything else, such as a qualified
// constant (`math.MaxInt8`), which is compared by ==.
func (t *galaASTTransformer) qualifiedCase(pat patExpr) (*transpiler.SealedVariant, *transpiler.TypeMetadata) {
	pkg, name, ok := pat.qualifiedMember()
	if !ok {
		return nil, nil
	}
	if !token.IsExported(name) || t.bindingScope(pkg) != nil || !t.importManager.IsPackage(pkg) {
		return nil, nil
	}
	return sealedCaseNamed(t.findSealedParentForVariant(name, pkg), name)
}

// sealedCaseNamed returns parent's case called name, and parent; nils when
// parent is nil or has no such case.
func sealedCaseNamed(parent *transpiler.TypeMetadata, name string) (*transpiler.SealedVariant, *transpiler.TypeMetadata) {
	if parent == nil {
		return nil, nil
	}
	for i := range parent.SealedVariants {
		if parent.SealedVariants[i].Name == name {
			return &parent.SealedVariants[i], parent
		}
	}
	return nil, nil
}

// transformConstructorCallPattern lowers a call-shaped pattern whose constructor
// resolves to rawName (which may be unqualified like "Some" or qualified like
// "acp.Acked"). It handles direct-Unapply extractors, sequence patterns, tuple
// and struct field matches, and instance extractors, in that order.
func (t *galaASTTransformer) transformConstructorCallPattern(rawName string, args argsSrc, explicitTypeArgs []exprSrc, objExpr ast.Expr, matchedType transpiler.Type, pat patExpr) (ast.Expr, []ast.Stmt, error) {
	// A type parameter of the enclosing declaration shadows every extractor,
	// variant and struct of its name, and is none of them itself.
	if t.typeParamValue(rawName) {
		return nil, nil, t.typeParamMisuseErrorAt(pat.at(), rawName, "cannot be matched as a pattern")
	}
	args, err := t.normalizePatternArgs(rawName, args, matchedType)
	if err != nil {
		return nil, nil, err
	}
	// An extractor's explicit type arguments (`case Unwrap[Circle](v)`) are
	// always types, so a sealed variant among them is GALA-E0061.
	for _, arg := range explicitTypeArgs {
		if text := arg.text(); t.mayNameVariantTypeText(text) {
			line, col := arg.at().start()
			if err := t.variantTypeArgErrorAt(text, line, col); err != nil {
				return nil, nil, err
			}
		}
	}
	// Check if we can use direct Unapply call (no reflection)
	// This applies to any extractor with an Unapply method - both generic and non-generic
	// For generic extractors like Cons[T], Some[T], we infer type params from the matched type
	// For non-generic extractors like Even, we just call Even{}.Unapply(x) directly
	// Requires Unapply to return bool or Option[T] - otherwise fall back to reflection
	if meta := t.getTypeMeta(rawName); meta != nil {
		if unapplyMeta, hasUnapply := meta.Methods["Unapply"]; hasUnapply {
			var inferredTypes []transpiler.Type
			if len(meta.TypeParams) > 0 {
				// Check if explicit type arguments were provided (e.g., Unwrap[int](v))
				if len(explicitTypeArgs) > 0 {
					// Use explicit type arguments instead of inferring
					for _, typeExpr := range explicitTypeArgs {
						typeAst, err := t.lowerTypeArg(typeExpr)
						if err != nil {
							return nil, nil, err
						}
						inferredTypes = append(inferredTypes, t.resolveType(t.getBaseTypeName(typeAst)))
					}
					if len(inferredTypes) != len(meta.TypeParams) {
						return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
							fmt.Sprintf("extractor '%s' expects %d type parameters, got %d", rawName, len(meta.TypeParams), len(inferredTypes)))
					}
				} else {
					// Infer type parameters from the matched type
					inferredTypes = t.inferExtractorTypeParams(meta, matchedType)
					if len(inferredTypes) != len(meta.TypeParams) {
						return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
							fmt.Sprintf("cannot infer type parameters for extractor '%s'. Ensure the Unapply method's parameter type matches the matched type", rawName))
					}
				}
			}
			// Check if return type is supported (bool or Option[T])
			returnType := t.substituteConcreteTypes(unapplyMeta.ReturnType, meta.TypeParams, inferredTypes)
			if !t.isDirectUnapplyReturnType(returnType) {
				return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
					fmt.Sprintf("extractor '%s' must have Unapply returning bool or Option[T], got '%s'. Use Option[T] for extractors or bool for guard patterns. Unapply(any) any is not allowed",
						rawName, returnType.String()))
			}
			// Use direct Unapply call - no reflection needed!
			return t.generateDirectUnapplyPattern(rawName, meta, inferredTypes, unapplyMeta, objExpr, args, matchedType, pat)
		}
	}

	// An opaque type unwraps to its single underlying value: `case UserID(n)`.
	// No Unapply is generated for it; the pattern lowers to a conversion.
	if meta := t.opaqueMetaByName(rawName); meta != nil {
		return t.generateOpaquePattern(meta, rawName, args, explicitTypeArgs, objExpr, matchedType, pat)
	}

	// Check if this is a sequence pattern (e.g., Array(first, second, rest...) or Array(a, b, c))
	// This handles Seq types like Array and List with element extraction.
	// Must be checked BEFORE struct field match, since Array/List are also structs
	// but their pattern arguments represent elements, not struct fields.
	if t.isSeqType(matchedType) {
		return t.generateSeqPatternMatch(objExpr, args, matchedType)
	}
	if t.hasRestPattern(args) {
		return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
			fmt.Sprintf("rest pattern (...) requires a sequence type (Array, List, or type implementing Seq). Got '%s'", matchedType.String()))
	}

	// Check if this is a direct struct match for tuples (pattern type equals container type)
	// This handles cases like (a, b) matching against Tuple[A, B]
	if t.isDirectStructMatch(rawName, matchedType) {
		return t.generateDirectTupleStructMatch(objExpr, args, matchedType)
	}

	// Check if this is a non-generic struct pattern match (e.g., Person(name, age))
	// Use direct field access for known structs
	resolvedStructName := t.resolveStructTypeName(rawName)
	if fields, ok := t.structFields[resolvedStructName]; ok && len(fields) > 0 {
		return t.generateDirectStructFieldMatch(objExpr, args, explicitTypeArgs, fields, resolvedStructName, matchedType, pat)
	}

	// Check if rawName is a variable whose type has an Unapply method (instance extractor).
	// This enables patterns like: val r = regex.MustCompile("..."); x match { case r(groups) => ... }
	// where `r` is a variable of a type that defines Unapply.
	b, bound := t.lookupBinding("", rawName)
	if !bound {
		b = binding{name: rawName, typ: t.getType(rawName)}
	}
	if expr, stmts, handled, err := t.tryBindingExtractorPattern(b, args, objExpr, matchedType, pat); handled {
		return expr, stmts, err
	}

	// Extractor not found or doesn't have Unapply method.
	// B7: suggest near-matches from companion objects / registered types.
	suggestion := t.suggestExtractorName(rawName)
	msg := fmt.Sprintf("extractor '%s' must define an Unapply method. For generic extractors use: func (e Extractor[T]) Unapply(v ContainerType[T]) Option[T]. For guard patterns use: func (e Extractor) Unapply(v ConcreteType) bool",
		rawName)
	hint := ""
	if suggestion != "" {
		hint = fmt.Sprintf("did you mean '%s'?", suggestion)
	}
	return nil, nil, galaerr.NewCodedSemanticError(
		galaerr.CodeMissingUnapply,
		pat.line(), pat.col(),
		msg, hint)
}

// sealedVariantOfMatchedType reports whether name is declared as a `case`
// variant of the sealed type currently being matched. It returns the variant
// declaration together with the parent sealed type's metadata, or (nil, nil)
// when the matched type is unusable, is not sealed, or declares no such
// variant. This is deliberately scoped to the matched type: a bare identifier
// that happens to share a name with some unrelated variant elsewhere in the
// program is an ordinary binding. An alias of a sealed type (`type F frame`)
// is matched as the type it names. An unexported variant of a sealed type
// declared in another package is out of reach (see visibleHere): there the
// name is an ordinary binding too.
func (t *galaASTTransformer) sealedVariantOfMatchedType(name string, matchedType transpiler.Type) (*transpiler.SealedVariant, *transpiler.TypeMetadata) {
	if matchedType == nil || transpiler.IsUnusable(matchedType) {
		return nil, nil
	}
	meta := t.getTypeMeta(t.followAliasChain(matchedType).BaseName())
	if meta == nil || !meta.IsSealed || !t.visibleHere(name, meta) {
		return nil, nil
	}
	return sealedCaseNamed(meta, name)
}

// bareVariantBindingError reports a bare identifier in pattern position that
// names a field-bearing variant of the type being matched. Such a pattern is
// parsed as a fresh variable binding, which matches every value — so the arm
// silently becomes a catch-all and the variant it appears to test is never
// distinguished. Rejecting it cannot break a program that was not already
// misleading.
func bareVariantBindingError(name string, variant *transpiler.SealedVariant, parent *transpiler.TypeMetadata, line, col int) error {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeBareVariantBinding,
		line, col,
		fmt.Sprintf("`%s` is a variant of sealed type %q, so `case %s` binds a new variable and matches every value instead of testing for %s",
			name, parent.Name, name, name),
		fmt.Sprintf("write `case %s(%s)` to match the variant, or rename the binding if you meant to capture the whole value",
			name, repeatJoin("_", len(variant.FieldNames))),
	)
}

// repeatJoin returns n copies of elem, comma-separated: `_, _`.
func repeatJoin(elem string, n int) string {
	return strings.TrimSuffix(strings.Repeat(elem+", ", n), ", ")
}

// isStableIdentifierPattern reports whether a bare identifier in a pattern is a
// stable identifier, compared with == rather than bound (as in Scala): a
// capitalized name of a value in scope that was not bound earlier in this same
// pattern, or of a const/var in a hand-written Go file of the package.
func (t *galaASTTransformer) isStableIdentifierPattern(name string) bool {
	return t.isStableIdentifierIn(name, t.bindingScope(name))
}

// isStableIdentifierIn is isStableIdentifierPattern for a name already
// resolved to s (nil when unbound).
func (t *galaASTTransformer) isStableIdentifierIn(name string, s *scope) bool {
	if !ast.IsExported(name) {
		return false
	}
	if s != nil {
		return !t.boundInCurrentPattern(s)
	}
	// Same-package Go declarations are keyed by the package name, which an
	// imported package can share whatever alias it is imported under (GALA's
	// `fs` importing Go's `io/fs`). The key then cannot tell the two apart, so
	// the name binds.
	if t.goTypeInfo == nil || t.packageName == "" {
		return false
	}
	for _, imp := range t.importManager.All() {
		if imp.PkgName == t.packageName {
			return false
		}
	}
	qualName := t.packageName + "." + name
	if _, ok := t.goTypeInfo.Constants[qualName]; ok {
		return true
	}
	_, ok := t.goTypeInfo.Variables[qualName]
	return ok
}

// isPatternBinding reports whether a sub-pattern's text, matched against a
// value of matchedType, is a plain name that binds a new variable — rather
// than a stable identifier compared by ==, or a name that tests the value
// (see bareNameTests).
func (t *galaASTTransformer) isPatternBinding(text string, matchedType transpiler.Type) bool {
	return t.isSimpleIdentifier(text) && !t.isStableIdentifierPattern(text) && !t.bareNameTests(text, matchedType)
}

// isBindingPatternOf reports whether a whole case pattern is a binding that
// catches every value of matchedType: a plain name (isBindingPattern) that
// does not test the value (see bareNameTests).
func (t *galaASTTransformer) isBindingPatternOf(text string, matchedType transpiler.Type) bool {
	return isBindingPattern(text) && !t.bareNameTests(text, matchedType)
}

// bareNameTests reports whether a bare name in pattern position tests the
// value it is matched against instead of binding it: the name is a variant of
// the matched sealed type, or a standalone zero-field extractor (see
// transformSimpleBindingOrLiteral, which lowers both). It is decided by what
// the name resolves to, never by its capitalization — `case endFrame =>`
// against a sealed type that declares `case endFrame()` matches that variant.
// A variant of some OTHER sealed type is not a test of a value whose type is
// known: the name binds, as sealedVariantOfMatchedType documents — unless it
// is a variant of the value's sealed view (see sealedViewOf). A case the name
// cannot test (see untestableBareCase) is not a binding either: it is an
// error, which transformSimpleBindingOrLiteral reports.
func (t *galaASTTransformer) bareNameTests(name string, matchedType transpiler.Type) bool {
	if variant, _ := t.sealedVariantOfMatchedType(name, matchedType); variant != nil {
		return true
	}
	// So does a variant of the value's sealed view (see subPatternView).
	if view := t.sealedViewOf(matchedType); view != nil {
		if variant, _ := t.sealedVariantOfMatchedType(name, view); variant != nil {
			return true
		}
	}
	if meta, _ := t.bareExtractor(name, matchedType); meta != nil {
		return true
	}
	// A case the name cannot test is an error, never a binding.
	variant, _ := t.untestableBareCase(name, matchedType)
	return variant != nil
}

// untestableBareCase returns the sealed case a bare exported name names, and
// its sealed type, when the subject may hold any type (see holdsAnyType) and
// the name cannot test it for that case (see caseUntestable). Such a name is
// an error (see untestableCaseError) rather than a binding that matches every
// value; a zero-field case of a non-generic sealed type tests the subject
// (see mayHoldVariant). It returns nils for anything else: a lowercase name,
// which binds, and a value in scope (see isStableIdentifierPattern), which is
// compared.
func (t *galaASTTransformer) untestableBareCase(name string, matchedType transpiler.Type) (*transpiler.SealedVariant, *transpiler.TypeMetadata) {
	if !token.IsExported(name) || !t.holdsAnyTypeKnown(matchedType) || t.isStableIdentifierPattern(name) {
		return nil, nil
	}
	variant, parent := sealedCaseNamed(t.sealedParentMetaOfVariant(name), name)
	if variant == nil || !caseUntestable(variant, parent, true) {
		return nil, nil
	}
	return variant, parent
}

// sealedParentMetaOfVariant returns the sealed type whose case the type name
// names — the type its Unapply takes — or nil when name is no sealed case.
func (t *galaASTTransformer) sealedParentMetaOfVariant(name string) *transpiler.TypeMetadata {
	meta := t.getTypeMeta(name)
	if meta == nil {
		return nil
	}
	unapply, ok := meta.Methods["Unapply"]
	if !ok || len(unapply.ParamTypes) != 1 || unapply.ParamTypes[0] == nil {
		return nil
	}
	if parent := t.getTypeMeta(unapply.ParamTypes[0].BaseName()); parent != nil && parent.IsSealed {
		return parent
	}
	return nil
}

// caseUntestable reports whether a case pattern written without parentheses
// cannot test for variant, of sealed type parent: the case has fields, which
// it does not spell, or it is generic on a subject that may hold any type
// (see genericOnAnySubject).
func caseUntestable(variant *transpiler.SealedVariant, parent *transpiler.TypeMetadata, anySubject bool) bool {
	return len(variant.FieldNames) > 0 || genericOnAnySubject(parent, anySubject)
}

// genericOnAnySubject reports whether a case of sealed type parent, matched
// against a subject that may hold any type when anySubject, needs type
// arguments the pattern does not spell: parent is generic, and the subject's
// type does not supply them.
func genericOnAnySubject(parent *transpiler.TypeMetadata, anySubject bool) bool {
	return anySubject && len(parent.TypeParams) > 0
}

// holdsAnyTypeKnown is holdsAnyType for a subject whose type may be unknown.
func (t *galaASTTransformer) holdsAnyTypeKnown(matchedType transpiler.Type) bool {
	return !transpiler.IsUnusable(matchedType) && t.holdsAnyType(matchedType)
}

// untestableCaseError reports a case pattern written without parentheses —
// `case Circle`, or `case shapes.Circle` qualified — that cannot test a
// subject of matchedType for variant (see caseUntestable), as GALA-E0039. A
// bare name would bind a catch-all; a qualified one would not compile. A case
// of a generic sealed type on a subject that may hold any type is told to
// spell its type arguments (`case None[int]()`), which spelling its fields
// alone would not do.
func (t *galaASTTransformer) untestableCaseError(written string, variant *transpiler.SealedVariant, parent *transpiler.TypeMetadata, matchedType transpiler.Type, at srcNode) error {
	line, col := at.start()
	qualified := strings.Contains(written, ".")
	fields := repeatJoin("_", len(variant.FieldNames))
	if !genericOnAnySubject(parent, t.holdsAnyTypeKnown(matchedType)) {
		if !qualified {
			return bareVariantBindingError(written, variant, parent, line, col)
		}
		return galaerr.NewCodedSemanticError(galaerr.CodeBareVariantBinding, line, col,
			fmt.Sprintf("`case %s` names variant %s of sealed type %q without its fields, so it cannot test for it",
				written, variant.Name, parent.Name),
			fmt.Sprintf("write `case %s(%s)` to match the variant", written, fields))
	}
	typeArgs := "[" + repeatJoin("int", len(parent.TypeParams)) + "]"
	typedSubject := strings.TrimSuffix(written, variant.Name) + parent.Name + typeArgs
	subject := displayType(matchedType)
	var msg string
	if qualified {
		msg = fmt.Sprintf("`case %s` cannot test a value of type %s: %s is a variant of generic sealed type %q, and the pattern names none of %s's type arguments",
			written, subject, variant.Name, parent.Name, parent.Name)
	} else {
		msg = fmt.Sprintf("`%s` is a variant of generic sealed type %q, so `case %s` binds a new variable and matches every value: a value of type %s cannot be tested for %s without %s's type arguments",
			written, parent.Name, written, subject, variant.Name, parent.Name)
	}
	return galaerr.NewCodedSemanticError(galaerr.CodeBareVariantBinding, line, col, msg,
		fmt.Sprintf("write the type arguments (e.g. `case %s%s(%s)`), match on a typed subject (e.g. `%s`), or use a lowercase name to bind the value",
			written, typeArgs, fields, typedSubject))
}

// bareExtractor returns the zero-field extractor (see zeroFieldExtractor) a
// bare pattern name lowers to when it is not a variant of the matched type:
// a standalone guard extractor, or a zero-field variant whose Unapply then
// decides, when the subject's type is unknown or may hold any variant (see
// mayHoldVariant). A zero-field variant of a sealed type other than a known,
// concrete matched type is not one: the name binds.
func (t *galaASTTransformer) bareExtractor(name string, matchedType transpiler.Type) (*transpiler.TypeMetadata, *transpiler.MethodMetadata) {
	meta, unapplyMeta := t.zeroFieldExtractor(name)
	if meta == nil || !t.visibleHere(name, meta) ||
		(!transpiler.IsUnusable(matchedType) && !t.mayHoldVariant(name, matchedType) &&
			t.findSealedParentForVariant(name, "") != nil) {
		return nil, nil
	}
	return meta, unapplyMeta
}

// mayHoldVariant reports whether a bare exported name of a zero-field variant
// of a non-generic sealed type (see zeroFieldExtractor) tests a subject of matchedType for that variant, as it does on a subject of
// the variant's sealed type: the subject is an interface (`any` included) or a
// type parameter, so it may hold the variant. The pattern then asserts the
// subject to the sealed type before Unapply runs (see assertedUnapplyPattern),
// and a value of another type falls through. An unexported name still binds:
// on a subject that is not the variant's own sealed type, a lowercase name is
// a binding.
func (t *galaASTTransformer) mayHoldVariant(name string, matchedType transpiler.Type) bool {
	if !token.IsExported(name) {
		return false
	}
	return t.holdsAnyType(matchedType)
}

// visibleHere reports whether name, a variant or type that meta's package
// declares, can be referred to from the package being compiled: it is
// exported, or that package is this one. Go's export rule, not a naming
// heuristic — `concurrent.Future`'s unexported `fut` case is invisible to
// another package, where `case FutureCmd(fut)` binds a name.
func (t *galaASTTransformer) visibleHere(name string, meta *transpiler.TypeMetadata) bool {
	return visibleFrom(name, meta, t.packageName)
}

// visibleFrom is visibleHere for code in package fromPackage.
func visibleFrom(name string, meta *transpiler.TypeMetadata, fromPackage string) bool {
	return token.IsExported(name) || meta.Package == "" || meta.Package == fromPackage
}

// zeroFieldExtractor returns the type a bare pattern name names, and its
// Unapply, when that type is a zero-field extractor: its Unapply returns bool
// (a guard extractor) and it takes no type parameters — precisely the shape
// generated for a zero-field sealed variant. Otherwise it returns nils.
func (t *galaASTTransformer) zeroFieldExtractor(name string) (*transpiler.TypeMetadata, *transpiler.MethodMetadata) {
	meta := t.getTypeMeta(name)
	if meta == nil || len(meta.TypeParams) > 0 {
		return nil, nil
	}
	unapplyMeta, ok := meta.Methods["Unapply"]
	if !ok {
		return nil, nil
	}
	if basic, ok := unapplyMeta.ReturnType.(transpiler.BasicType); !ok || basic.Name != "bool" {
		return nil, nil
	}
	return meta, unapplyMeta
}

// boundInCurrentPattern reports whether s, the scope a name resolved to, is
// the scope of the case arm whose pattern is being lowered — i.e. the name was
// bound earlier in this same pattern.
func (t *galaASTTransformer) boundInCurrentPattern(s *scope) bool {
	return s == t.currentScope && s.caseArm
}

// transformSimpleBindingOrLiteral handles the two remaining pattern shapes once a
// pattern is known not to be a tuple/extractor/constructor call: a bare identifier
// binds a variable (with a zero-field sealed-variant shortcut), and anything else
// — a literal, a qualified name, or a stable identifier (see
// isStableIdentifierPattern) — is compared for equality.
func (t *galaASTTransformer) transformSimpleBindingOrLiteral(pat patExpr, objExpr ast.Expr, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	if name := pat.identifier(); name != "" {

		// A bare identifier that names a variant of the type being matched is
		// never a binding — binding it would turn the arm into a catch-all that
		// silently swallows every other variant.
		if variant, parent := t.sealedVariantOfMatchedType(name, matchedType); variant != nil {
			if len(variant.FieldNames) > 0 {
				return nil, nil, bareVariantBindingError(name, variant, parent,
					pat.line(), pat.col())
			}
			// Zero-field variant: `case None` means exactly `case None()`. Route
			// through the constructor-call path so generic parents (Option[T],
			// Maybe[T], …) get their type arguments inferred from the matched type.
			// The call-shaped spelling reaches that path with the companion's
			// canonical name (`std.None`), because it transforms the primary
			// expression first; resolve the bare name the same way so the emitted
			// extractor carries its package qualifier.
			ctorName := name
			if _, resolved := t.getTypeMetaResolved(name); resolved != "" {
				ctorName = resolved
			}
			return t.transformConstructorCallPattern(ctorName, argsSrc{}, nil, objExpr, matchedType, pat)
		}

		// The identifier may still refer to a zero-field extractor that is not a
		// variant of the matched type — e.g. a standalone guard extractor, or a
		// sealed variant matched against a subject whose type could not be
		// inferred. Writing `case Debug =>` stays equivalent to `case Debug() =>`.
		if meta, unapplyMeta := t.bareExtractor(name, matchedType); meta != nil {
			return t.generateDirectUnapplyPattern(name, meta, nil, unapplyMeta, objExpr, argsSrc{}, matchedType, pat)
		}

		// On a subject that may hold any type, a case the bare name cannot
		// test (`case Circle`, `case None`) is an error, as a field-bearing
		// one is on a subject of its sealed type, not a catch-all binding.
		if variant, parent := t.untestableBareCase(name, matchedType); variant != nil {
			return nil, nil, t.untestableCaseError(name, variant, parent, matchedType, pat.at())
		}

		// A name bound earlier in this same pattern is neither a fresh binding
		// (Go would reject the redeclaration) nor a value to compare against.
		s := t.bindingScope(name)
		if s != nil && t.boundInCurrentPattern(s) {
			err := galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
				fmt.Sprintf("'%s' is bound more than once in this pattern", name))
			err.Hint = "bind each part to its own name and compare them in a guard: `case (a, b) if a == b =>`"
			return nil, nil, err
		}

		if !t.isStableIdentifierIn(name, s) {
			t.currentScope.vals[name] = false // Treat as var to avoid .Get() wrapping
			// Set the type of the bound variable to the matched type
			if matchedType != nil && !matchedType.IsNil() {
				// A `Sendable[F]` field binds the F it holds (fieldValueType).
				t.currentScope.valTypes[name] = fieldValueType(matchedType)
			} else {
				// Type is unknown, explicitly set to any so type inference works correctly
				t.currentScope.valTypes[name] = transpiler.BasicType{Name: "any"}
			}
			// A subject declared `any` binds as `any`: that is its type. A
			// binding that has to be hoisted out of a guard with an unknown
			// subject type takes the bound temp's declared type or is rejected
			// (see hoistPatternDecls).
			var bindingType patternType
			if matchedType != nil && matchedType.IsAny() {
				bindingType = exprType(ast.NewIdent("any"))
			} else if matchedType != nil {
				bindingType = t.lazyKnownType(matchedType)
			}
			assign := t.patternDefine([]string{name}, []patternType{bindingType}, objExpr)
			return ast.NewIdent("true"), []ast.Stmt{assign}, nil
		}
	}

	// Literal or other - use direct equality comparison
	t.nativeShape(pat.node, pat.valueShape())
	eqExpr, err := t.lowerPatExpr(pat)
	if err != nil {
		return nil, nil, err
	}
	cond, err := t.lowerPatternEquality(pat, eqExpr, objExpr, matchedType)
	if err != nil {
		return nil, nil, err
	}
	return cond, nil, nil
}

// transformTypedPattern lowers `name: Type`. matchedType is the subject's type
// as the enclosing pattern knows it, nil when it does not; objExpr may be a
// temp whose type cannot be read back, as with a value an extractor took out.
func (t *galaASTTransformer) transformTypedPattern(pat patSrc, objExpr ast.Expr, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	name := pat.typedName()
	typeExpr, err := t.lowerType(pat.typedType())
	if err != nil {
		return nil, nil, err
	}
	// A dynamic type test cannot tell a Ptr from a nil `*T`: Go's assertion
	// to `*T` accepts a nil one.
	if typ := t.astTypeToTranspilerType(typeExpr); hasPtr(typ) {
		return nil, nil, ptrErrorAt(pat.at(),
			fmt.Sprintf("a typed pattern cannot test for %s: a pointer from a dynamic value may be nil", displayType(typ)),
			"match the nullable pointer type (`case p: *T`) and pass it through RequirePtr(p) or OptionPtrOf(p)")
	}

	// A wildcard generic pattern (`Wrap[_]`, lowered Wrap[any]) holds for
	// every instance of the type: it tests the type's marker interface. On a
	// subject whose type names no instance (`any`, a type parameter) the
	// binding keeps that type, and the instance's members are GALA-E0147
	// (#1644); a type with no marker (a Go type) keeps the assertion.
	if baseExpr, baseName, isWildcard := t.isWildcardGenericType(typeExpr); isWildcard {
		objType := matchedType
		if transpiler.IsUnusable(objType) {
			objType = t.getExprTypeName(objExpr)
		}
		typeParam := !transpiler.IsUnusable(objType) && t.isTypeParamSubject(t.followAliasChain(objType))
		switch {
		case transpiler.IsUnusable(objType):
			// A subject whose type is not known keeps the assertion.
		case !t.followAliasChain(objType).IsAny() && !typeParam:
			return t.transformWildcardTypedPattern(name, baseExpr, baseName, objExpr, objType, nil)
		case !allWildcardTypeArgs(pat.typedType()):
			// A type argument written (`Tuple[int, _]`, `Wrap[any]`) is
			// tested as written on `any`; a type parameter's keeps the marker
			// test it had.
			if typeParam {
				return t.transformWildcardTypedPattern(name, baseExpr, baseName, objExpr, objType, nil)
			}
		default:
			if meta := t.instanceMarkerMeta(typeExpr, baseExpr, baseName); meta != nil {
				return t.transformWildcardTypedPattern(name, baseExpr, baseName, objExpr, objType,
					&wildcardBinding{written: pat.typedType().sourceText(), meta: meta, subject: objType, typeParam: typeParam})
			}
		}
	}

	typeName := t.resolveType(t.getBaseTypeName(typeExpr))
	if qName := t.lookupTypeName(typeName.String()); !qName.IsNil() {
		typeName = qName
	}
	if err := t.checkLoweredInterfacePattern(typeName, pat.at()); err != nil {
		return nil, nil, err
	}
	// `case p: *Stepper` tests for a pointer to the interface, an exact type.
	if _, isPtr := typeExpr.(*ast.StarExpr); !isPtr && t.inoutConstraints {
		operand := matchedType
		if transpiler.IsUnusable(operand) {
			operand = t.getExprTypeName(objExpr)
		}
		if err := t.checkInoutTypePattern(typeName, operand, pat.at()); err != nil {
			return nil, nil, err
		}
	}
	// If the type expression is a pointer (*T), wrap the resolved type
	// in PointerType so the pattern variable has the correct pointer type.
	if star, isPtr := typeExpr.(*ast.StarExpr); isPtr {
		if _, alreadyPtr := typeName.(transpiler.PointerType); !alreadyPtr {
			typeName = transpiler.PointerType{Elem: typeName}
		}
		// A pointer to a generic type keeps its type arguments
		// (`*Option[int]`), which the base name above dropped.
		switch star.X.(type) {
		case *ast.IndexExpr, *ast.IndexListExpr:
			if full, ok := t.astTypeToTranspilerType(typeExpr).(transpiler.PointerType); ok {
				if _, generic := full.Elem.(transpiler.GenericType); generic {
					typeName = full
				}
			}
		}
	}
	t.addVar(name, typeName)

	okName := t.nextTempVar()

	// v, ok := std.As[T](obj)
	assign := t.patternDefine([]string{name, okName}, []patternType{exprType(typeExpr), boolPatternType}, t.stdAsCall(typeExpr, objExpr))

	return ast.NewIdent(okName), []ast.Stmt{assign}, nil
}

// isWildcardGenericType checks if typeExpr is a generic type with wildcard
// (any) type parameters. It returns the base type as lowered (`Wrap`,
// `std.Tuple`), its name, and true if it's a wildcard generic pattern.
func (t *galaASTTransformer) isWildcardGenericType(typeExpr ast.Expr) (ast.Expr, string, bool) {
	var base ast.Expr
	switch idx := typeExpr.(type) {
	case *ast.IndexExpr:
		if ident, ok := idx.Index.(*ast.Ident); ok && ident.Name == "any" {
			base = idx.X
		}
	case *ast.IndexListExpr:
		if slices.ContainsFunc(idx.Indices, func(index ast.Expr) bool {
			ident, ok := index.(*ast.Ident)
			return ok && ident.Name == "any"
		}) {
			base = idx.X
		}
	}
	switch b := base.(type) {
	case *ast.Ident:
		return b, b.Name, true
	case *ast.SelectorExpr:
		return b, b.Sel.Name, true
	}
	return nil, "", false
}

// allWildcardTypeArgs reports whether s is written with type arguments, each
// of them `_` (`Tuple[_, _]`).
func allWildcardTypeArgs(s typeSrc) bool {
	args, ok := s.typeArgs()
	return ok && len(args) > 0 && !slices.ContainsFunc(args, func(a typeSrc) bool { return a.text() != "_" })
}

// instanceMarkerMeta is the metadata of baseName, the type typeExpr, a
// wildcard generic pattern's type, names, when it is a generic struct or
// sealed type declared in GALA: those are generated with the marker interface
// transformWildcardTypedPattern tests (generateInstanceMarker). An
// interface, an opaque type and an alias of another type (whose metadata is
// that type's) have none; nil for those. A type of another package, base
// qualified, whose marker a type of the marker's name renamed
// (generateInstanceMarker) has none this package can name.
func (t *galaASTTransformer) instanceMarkerMeta(typeExpr, base ast.Expr, baseName string) *transpiler.TypeMetadata {
	meta := t.getTypeMeta(t.resolveType(t.getBaseTypeName(typeExpr)).String())
	if meta == nil || !declaredInGala(meta) || len(meta.TypeParams) == 0 || meta.IsInterface || meta.IsOpaque ||
		stripPackagePrefix(meta.Name) != baseName {
		return nil
	}
	if _, qualified := base.(*ast.SelectorExpr); qualified && t.getTypeMeta(meta.Name+"Instance") != nil {
		return nil
	}
	return meta
}

// transformWildcardTypedPattern generates code for wildcard generic patterns
// like w: Wrap[_]. Instead of using As[Wrap[any]], it uses the marker
// interface check, qualified as the pattern's type base is (`std.Tuple`'s is
// `std.TupleInstance`). The binding keeps the subject's type, objType. On a
// subject whose type names no instance, unknown records the pattern, and the
// binding's members are GALA-E0147 (wildcardMemberError).
func (t *galaASTTransformer) transformWildcardTypedPattern(name string, base ast.Expr, baseName string, objExpr ast.Expr, objType transpiler.Type, unknown *wildcardBinding) (ast.Expr, []ast.Stmt, error) {
	var iface ast.Expr
	if sel, ok := base.(*ast.SelectorExpr); ok {
		iface = &ast.SelectorExpr{X: sel.X, Sel: ast.NewIdent(baseName + "Instance")}
	} else {
		interfaceName := baseName + "Instance"
		// Use the actual generated interface name if it was renamed to avoid
		// collision, in this file or, by the same rule, in another of the
		// package's (generateInstanceMarker).
		if actual, ok := t.instanceInterfaceNames[baseName]; ok {
			interfaceName = actual
		} else if t.getTypeMeta(interfaceName) != nil {
			interfaceName = "_" + interfaceName
		}
		iface = ast.NewIdent(interfaceName)
	}
	methodName := "Is" + baseName

	// The variable keeps its original type from objExpr
	// We just need to verify it's an instance of the generic type
	t.addVar(name, objType)
	if unknown != nil && t.currentScope != nil {
		if t.currentScope.wildcardOf == nil {
			t.currentScope.wildcardOf = map[string]wildcardBinding{}
		}
		t.currentScope.wildcardOf[name] = *unknown
	}

	okName := t.nextTempVar()
	instName := t.nextTempVar()

	// inst, ok := std.As[WrapInstance](obj) — like a type pattern, it looks
	// through std's transparent wrappers. On a subject whose type names no
	// instance, std.AsInstance also checks the value is an instance of the
	// marker's type, not another type with its method or a pointer.
	asCall := t.stdAsCall(iface, objExpr)
	if unknown != nil {
		asCall = &ast.CallExpr{Fun: &ast.IndexExpr{X: t.stdIdent("AsInstance"), Index: iface}, Args: []ast.Expr{objExpr}}
	}
	assign1 := t.patternDefine([]string{instName, okName}, []patternType{exprType(iface), boolPatternType}, asCall)

	// name := obj (keep original concrete type). An `any` subject the test
	// looked through a transparent wrapper of binds the instance it found.
	var value ast.Expr = objExpr
	if unknown != nil && !unknown.typeParam {
		value = &ast.CallExpr{Fun: ast.NewIdent("any"), Args: []ast.Expr{ast.NewIdent(instName)}}
	}
	assign2 := t.patternDefine([]string{name}, []patternType{t.lazyKnownType(objType)}, value)

	// Condition: ok && inst.IsWrap()
	cond := &ast.BinaryExpr{
		X:  ast.NewIdent(okName),
		Op: token.LAND,
		Y: &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   ast.NewIdent(instName),
				Sel: ast.NewIdent(methodName),
			},
		},
	}

	return cond, []ast.Stmt{assign1, assign2}, nil
}

// wildcardBinding is a name a wildcard typed pattern binds on a subject whose
// type names no instance (`case t: Tuple[_, _]` on `any`): the pattern's type
// as written, the metadata of the type it names, the subject's type, and
// whether that is a type parameter, whose constraint may give the binding
// methods.
type wildcardBinding struct {
	written   string
	meta      *transpiler.TypeMetadata
	subject   transpiler.Type
	typeParam bool
}

// typeParamHasMethod reports whether a value of typ, a type parameter in
// scope, has the method name through its constraint, and whether that is
// known: a parameter constrained by `any`, `comparable` or a type set has no
// methods, and so does one with no recorded constraint; one constrained by an
// interface whose methods cannot be read is not known.
func (t *galaASTTransformer) typeParamHasMethod(typ transpiler.Type, name string) (has, known bool) {
	_, c, ok := t.constrainedTypeParam(typ)
	if !ok || !transpiler.IsInterfaceConstraint(c) {
		return false, true
	}
	methods, ok := t.requiredMethods(c)
	if !ok {
		return false, false
	}
	return slices.ContainsFunc(methods(), func(m ifaceMethod) bool { return m.name == name }), true
}

// wildcardMemberError is GALA-E0147 for the member name of base when base
// names a wildcardBinding and the pattern's type has a field or method of
// that name: the binding is of the subject's type, since the instance's type
// arguments are not known, so it has none of them. nil otherwise.
func (t *galaASTTransformer) wildcardMemberError(base ast.Expr, m memberSrc) error {
	id, ok := base.(*ast.Ident)
	if !ok {
		return nil
	}
	s := t.bindingScope(id.Name)
	if s == nil {
		return nil
	}
	w, ok := s.wildcardOf[id.Name]
	if !ok {
		return nil
	}
	name := m.ident()
	if !t.hasMemberOrGoMethod(w.meta, name) {
		return nil
	}
	// A type parameter's constraint may give it a method of the pattern's
	// type's member's name (never a field); one it may not be known to is
	// left to Go.
	if w.typeParam {
		if has, known := t.typeParamHasMethod(t.followAliasChain(w.subject), name); has || !known {
			return nil
		}
	}
	at := m.identAt().rng()
	return spanErrorAt(galaerr.CodeWildcardInstanceMember, at, at,
		fmt.Sprintf("%s matched `%s`, whose type arguments are not known here, so %s has no %s", id.Name, w.written, id.Name, name),
		"write the instance's type arguments in place of each `_` to read its members")
}

// isDirectStructMatch checks if the pattern type directly matches the container type
// AND the matched type is a generic type with type parameters.
// For example, Tuple pattern matching against Tuple[A, B] is a direct match.
// This is different from:
// - Companion objects like Some matching Option[T]
// - Non-generic struct matching (like Person matching Person) which should use UnapplyFull
func (t *galaASTTransformer) isDirectStructMatch(patternTypeName string, matchedType transpiler.Type) bool {
	if transpiler.IsUnusable(matchedType) {
		return false
	}

	// Only consider generic types for direct struct matching
	// Non-generic structs should use UnapplyFull with their own Unapply method
	genType, ok := matchedType.(transpiler.GenericType)
	if !ok || len(genType.Params) == 0 {
		return false
	}

	containerBaseName := genType.Base.BaseName()

	// Normalize names by removing package prefixes
	normalizedPattern := stripStdPrefix(patternTypeName)

	normalizedContainer := stripStdPrefix(containerBaseName)

	// Check for exact match. Only a tuple is read positionally (V1, V2, …);
	// any other declared generic struct is matched through its own fields by
	// generateDirectStructFieldMatch, so `Box(md, in)` against Box[int] reads
	// Md and In rather than tuple accessors typed by Box's type arguments.
	if normalizedPattern == normalizedContainer {
		return t.isTupleType(normalizedContainer) || len(t.structFields[t.resolveStructTypeName(patternTypeName)]) == 0
	}

	// Check for tuple pattern matching with parentheses syntax
	// When using (a, b, c) pattern, the patternTypeName might not be set,
	// but we want to match against TupleN types
	if t.isTupleType(normalizedContainer) {
		return true
	}

	return false
}

// isTupleType checks if a type name is a Tuple type (Tuple, Tuple3, ..., Tuple10).
// Thin wrapper around isTupleTypeName (B2) — kept as a method so existing
// receiver-style call sites stay readable.
func (t *galaASTTransformer) isTupleType(typeName string) bool {
	return isTupleTypeName(typeName)
}

// generateDirectTupleStructMatch generates direct field access code for tuple patterns.
// Instead of using reflection-based UnapplyTupleN, this generates direct access like:
//
//	a := obj.V1.Get()
//	b := obj.V2.Get()
//
// The condition is always true since the type already matches.
func (t *galaASTTransformer) generateDirectTupleStructMatch(objExpr ast.Expr, args argsSrc, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	if len(args.list) == 0 {
		return ast.NewIdent("true"), nil, nil
	}

	chain := siblingChain{t: t}

	// Extract element types from matched type if available
	var elementTypes []transpiler.Type
	if genType, ok := matchedType.(transpiler.GenericType); ok {
		elementTypes = genType.Params
	}

	// Generate bindings for each pattern argument using direct field access
	for i, arg := range args.list {
		argPat := arg.pattern()
		if !argPat.ok() {
			continue
		}
		patternText := argPat.text()

		if isWildcard(patternText) {
			continue
		}

		// Determine the type for this element
		var elemType transpiler.Type = transpiler.NilType{} // unknown, never erased to any
		if i < len(elementTypes) {
			elemType = elementTypes[i]
		}

		// Generate direct field access: objExpr.V{i+1}.Get()
		fieldName := fmt.Sprintf("V%d", i+1)
		elemExpr := &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X: &ast.SelectorExpr{
					X:   objExpr,
					Sel: ast.NewIdent(fieldName),
				},
				Sel: ast.NewIdent("Get"),
			},
		}

		// A binding, a nested pattern or a typed pattern, all lowered by the
		// general dispatcher.
		nestedCond, nestedStmts, err := t.transformPatternWithType(argPat, elemExpr, elemType)
		if err != nil {
			return nil, nil, err
		}
		if err := chain.add(nestedCond, nestedStmts, "", nil); err != nil {
			return nil, nil, err
		}
	}

	t.needsStdImport = true
	return chain.result()
}

// structPatternResult is chain's result, with the cast of the subject a
// struct pattern asserted (castName, "" for none) discarded when unread.
func structPatternResult(chain *siblingChain, castName string) (ast.Expr, []ast.Stmt, error) {
	if castName != "" {
		discardUnreadCast(chain, castName)
	}
	return chain.result()
}

// discardUnreadCast appends `_ = cast` to chain when nothing but the
// assertion that declares cast mentions it: a pattern that tests only the
// type (`case NotFound(_)`, `case Outer(Inner(_))`, `case UserId((_))`)
// would leave a Go variable nothing uses.
func discardUnreadCast(chain *siblingChain, cast string) {
	mentions := func(n ast.Node) bool {
		found := false
		ast.Inspect(n, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == cast {
				found = true
			}
			return !found
		})
		return found
	}
	declares := func(s ast.Stmt) bool {
		a, ok := s.(*ast.AssignStmt)
		return ok && a.Tok == token.DEFINE && slices.ContainsFunc(a.Lhs, func(l ast.Expr) bool {
			id, isIdent := l.(*ast.Ident)
			return isIdent && id.Name == cast
		})
	}
	if slices.ContainsFunc(chain.conds, func(e ast.Expr) bool { return mentions(e) }) ||
		slices.ContainsFunc(chain.stmts, func(s ast.Stmt) bool { return !declares(s) && mentions(s) }) {
		return
	}
	chain.stmts = blankAssignTempVar(chain.stmts, cast)
}

// generateDirectStructFieldMatch generates direct field access code for struct patterns.
// For example, Person(name, age) matching against Person{Name: "Alice", Age: 25}
// generates: name := obj.Name.Get(); age := obj.Age.Get() — `.Get()` only for
// non-`var` fields, which are stored as Immutable[T].
func (t *galaASTTransformer) generateDirectStructFieldMatch(objExpr ast.Expr, args argsSrc, explicitTypeArgs []exprSrc, fields []string, structName string, matchedType transpiler.Type, pat patExpr) (ast.Expr, []ast.Stmt, error) {
	chain := siblingChain{t: t}

	// When the match subject is statically an interface — `any`, `error`, or
	// another GALA or Go interface — or a type parameter, the struct's fields
	// are not directly reachable: Go requires a type assertion first. Insert
	// `castVar, ok := std.As[Struct](obj)` and gate the arm on `ok`; subsequent
	// field access reads from castVar. A concretely-typed subject keeps reading
	// fields straight off objExpr.
	baseExpr := objExpr
	castName := ""
	assertFrom, err := t.patternAssertSubject(objExpr, structName, structName, matchedType, pat)
	if err != nil {
		return nil, nil, err
	}
	if assertFrom == nil && t.neverOfType(matchedType, structName) {
		switch meta := t.getTypeMeta(structName); {
		case len(meta.TypeParams) == 0 || len(explicitTypeArgs) > 0:
			assertFrom = anyOf(objExpr)
		case len(args.list) <= len(fields) && !slices.ContainsFunc(args.list, func(arg argSrc) bool { return !isWildcard(arg.pattern().text()) }):
			// It names no instantiation to assert, and binds nothing of one.
			return ast.NewIdent("false"), nil, nil
		}
	}
	if assertFrom != nil {
		// A generic struct can only be asserted to one of its instantiations,
		// which an interface subject cannot supply: the pattern must name the
		// type arguments (`case Box[int](v, tag)`). They then type the fields too.
		assertType, instantiated, err := t.structPatternAssertType(structName, explicitTypeArgs, pat)
		if err != nil {
			return nil, nil, err
		}
		if instantiated != nil {
			matchedType = instantiated
		}
		var stmt ast.Stmt
		var ok ast.Expr
		var cast *ast.Ident
		cast, stmt, ok = t.assertPatternSubject(assertFrom, assertType)
		baseExpr = cast
		if err := chain.add(ok, []ast.Stmt{stmt}, "", nil); err != nil {
			return nil, nil, err
		}
		castName = cast.Name
	}

	if len(args.list) == 0 {
		return structPatternResult(&chain, castName)
	}

	if len(args.list) > len(fields) {
		return nil, nil, semanticErrorAtStart(args.at, fmt.Sprintf("struct '%s' has %d fields but pattern has %d arguments", structName, len(fields), len(args.list)))
	}

	// Get field types if available. They are the declared types, so for a
	// generic struct they mention its type parameters: substitute the matched
	// type's arguments (Box[int] turns `Md Mode[T]` into Mode[int]).
	fieldTypes := t.structFieldTypes[structName]
	immutFlags := t.structImmutFields[structName]
	substituteFieldType := func(ft transpiler.Type) transpiler.Type { return ft }
	meta := t.getTypeMeta(structName)
	if meta != nil && len(meta.TypeParams) > 0 {
		subject := matchedType
		if ptr, ok := subject.(transpiler.PointerType); ok {
			subject = ptr.Elem
		}
		if gen, ok := subject.(transpiler.GenericType); ok && len(gen.Params) == len(meta.TypeParams) {
			substituteFieldType = func(ft transpiler.Type) transpiler.Type {
				return t.substituteConcreteTypes(ft, meta.TypeParams, gen.Params)
			}
		}
	}

	// Generate bindings for each pattern argument using direct field access
	for i, arg := range args.list {
		argPat := arg.pattern()
		if !argPat.ok() {
			continue
		}
		patternText := argPat.text()

		if isWildcard(patternText) {
			continue
		}

		// Get the field name and type
		fieldName := fields[i]
		var fieldType transpiler.Type = transpiler.NilType{} // unknown, never erased to any
		if fieldTypes != nil {
			if ft, ok := fieldTypes[fieldName]; ok {
				fieldType = substituteFieldType(t.qualifyHiddenOwnNames(ft, structName))
			}
		}

		// baseExpr.FieldName, unwrapped with .Get() only for a non-`var`
		// (Immutable[T]) field; a `var` field is a plain Go field.
		// baseExpr is the type-asserted castVar for interface subjects, else objExpr.
		// Metadata synthesized from Go source records an immutable field's
		// type as Immutable[T]; the unwrapped read is a T.
		isImmut := i < len(immutFlags) && immutFlags[i]
		elemExpr := buildFieldAccess(baseExpr, fieldName, isImmut)
		if isImmut {
			fieldType = unwrapGalaType(fieldType)
		}

		// A binding (`name := obj.Field`, `.Get()` added when immutable), a
		// nested pattern such as `Circle(r)` or a typed pattern such as
		// `e: Tagged[_]`, all lowered by the general dispatcher against the
		// field's type.
		// Tested after the assertion and the fields before it (see
		// siblingChain).
		nestedCond, nestedStmts, err := t.transformPatternWithType(argPat, elemExpr, fieldType)
		// Reported ahead of what is wrong with the sub-pattern itself.
		if meta != nil && !visibleFrom(fieldName, meta, t.packageName) && (err != nil || readsField(nestedCond, nestedStmts, fieldName)) {
			return nil, nil, unexportedPatternFieldError(meta, fieldName, argPat.at().rng())
		}
		if err != nil {
			return nil, nil, err
		}
		if err := chain.add(nestedCond, nestedStmts, "", nil); err != nil {
			return nil, nil, err
		}
	}

	t.needsStdImport = true
	return structPatternResult(&chain, castName)
}

// readsField reports whether the lowering of a sub-pattern, cond and stmts,
// reads a field of the given name. A sub-pattern that matches anything without
// binding it, such as `(_)`, reads none.
func readsField(cond ast.Expr, stmts []ast.Stmt, field string) bool {
	found := false
	visit := func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == field {
			found = true
		}
		return !found
	}
	if cond != nil {
		ast.Inspect(cond, visit)
	}
	for _, s := range stmts {
		ast.Inspect(s, visit)
	}
	return found
}

// unexportedPatternFieldError is GALA-E0154: a struct pattern reads field,
// which the struct meta describes, declared in another package, does not
// export. at is the sub-pattern.
func unexportedPatternFieldError(meta *transpiler.TypeMetadata, field string, at srcRange) error {
	pkg := transpiler.PackageDisplayName(meta.Package)
	return spanErrorAt(galaerr.CodeUnexportedPatternField, at, at,
		fmt.Sprintf("field %s of %s.%s is unexported, so only package %s can read it in a pattern", field, pkg, meta.Name, pkg),
		"write `_` for it, or read the value through what package "+pkg+" exports")
}

// patternAssertSubject returns the expression a pattern asserts to typeName
// before reading it — a struct pattern's struct, or the type an extractor's
// Unapply takes — or nil when the subject is of a concrete type read directly.
// An interface subject is asserted as it is, once typeName is known to
// implement the interface — a type that does not could never be held by it,
// so the arm is an error rather than one that silently never matches. A value
// of a type parameter is asserted through `any`. patternName is the pattern's
// constructor, as the error names it.
func (t *galaASTTransformer) patternAssertSubject(objExpr ast.Expr, typeName, patternName string, matchedType transpiler.Type, pat patExpr) (ast.Expr, error) {
	if matchedType == nil {
		return nil, nil
	}
	subjectType := t.followAliasChain(matchedType)
	if t.isTypeParamSubject(subjectType) {
		return anyOf(objExpr), nil
	}
	if !t.isInterfaceType(subjectType) {
		return nil, nil
	}
	required, _ := t.interfaceMethodNames(subjectType)
	reason := ""
	// Only a type declared in GALA has its whole method set in metadata; a
	// primitive has no methods at all.
	if meta := t.getTypeMeta(typeName); meta != nil && strings.HasSuffix(meta.DefinedIn, ".gala") {
		if missing := t.missingInterfaceMethods(meta, required); len(missing) > 0 {
			reason = "missing " + strings.Join(missing, ", ")
		} else if ptr := pointerReceiverMethods(meta, required); len(ptr) > 0 {
			reason = strings.Join(ptr, ", ") + " has a pointer receiver"
		}
	} else if meta == nil && transpiler.IsPrimitiveType(typeName) && len(required) > 0 {
		reason = "missing " + strings.Join(required, ", ")
	}
	if reason != "" {
		name, pattern := stripPackagePrefix(typeName), stripPackagePrefix(patternName)
		return nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
			fmt.Sprintf("%s does not implement %s (%s), so a value of type %s never holds one and the pattern %s(...) never matches",
				name, matchedType.String(), reason, matchedType.String(), pattern))
	}
	return objExpr, nil
}

// anyOf is `any(obj)`, which Go can assert to a type obj is known not to be.
func anyOf(obj ast.Expr) ast.Expr {
	return &ast.CallExpr{Fun: ast.NewIdent("any"), Args: []ast.Expr{obj}}
}

// neverOfType reports whether a value of type subject, in a default of a
// generic declaration, is none of the type named typeName. The default is
// lowered with the types a call gives its parameters, so a pattern for one of
// several types (`a match { case Spot(x, _) => … }` of an `a A`) is asserted,
// as it is in the declaration's body, and does not match at the other calls.
func (t *galaASTTransformer) neverOfType(subject transpiler.Type, typeName string) bool {
	if subject == nil || t.loweringDefault == nil || len(t.loweringDefault.src.typeParams) == 0 {
		return false
	}
	if subject = t.followAliasChain(subject); t.isTypeParamSubject(subject) || t.isInterfaceType(subject) {
		return false
	}
	pattern := t.getTypeMeta(typeName)
	if pattern == nil {
		return false
	}
	if basic, ok := subject.(transpiler.BasicType); ok && transpiler.IsPrimitiveType(basic.Name) {
		return true
	}
	meta := t.getTypeMeta(receiverBase(subject).BaseName())
	return meta != nil && meta != pattern && !slices.ContainsFunc(meta.SealedVariants, func(v transpiler.SealedVariant) bool {
		return v.Name == pattern.Name
	})
}

// pointerReceiverMethods returns the methods of required that meta's type
// declares with a pointer receiver, sorted: a value of the type lacks them.
func pointerReceiverMethods(meta *transpiler.TypeMetadata, required []string) []string {
	var ptr []string
	for _, m := range required {
		if mm := meta.Methods[m]; mm != nil && mm.PointerReceiver {
			ptr = append(ptr, m)
		}
	}
	sort.Strings(ptr)
	return ptr
}

// structPatternAssertType returns the type a struct pattern asserts an interface
// or type-parameter subject to. A non-generic struct asserts to itself. A
// generic struct needs one of its instantiations, so the pattern must spell
// the type arguments (`case Box[int](...)`); the instantiated type is
// returned as well so the fields can be typed by it. Without them the pattern
// is rejected: Go cannot assert to an uninstantiated generic type.
func (t *galaASTTransformer) structPatternAssertType(structName string, explicitTypeArgs []exprSrc, pat patExpr) (ast.Expr, transpiler.Type, error) {
	meta := t.getTypeMeta(structName)
	if meta == nil || len(meta.TypeParams) == 0 {
		return t.ident(structName), nil, nil
	}
	if len(explicitTypeArgs) != len(meta.TypeParams) {
		kind := "struct"
		if meta.IsOpaque {
			kind = "opaque type"
		}
		return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
			fmt.Sprintf("cannot match generic %s '%s' against a value of an interface or type-parameter type without its %d type argument(s): Go can only type-assert to an instantiated type. Write the type arguments in the pattern, e.g. `case %s[%s](...)`",
				kind, stripPackagePrefix(structName), len(meta.TypeParams), stripPackagePrefix(structName), strings.Join(meta.TypeParams, ", ")))
	}
	goArgs := make([]ast.Expr, len(explicitTypeArgs))
	typeArgs := make([]transpiler.Type, len(explicitTypeArgs))
	for i, e := range explicitTypeArgs {
		typeAst, err := t.lowerTypeArg(e)
		if err != nil {
			return nil, nil, err
		}
		goArgs[i] = typeAst
		typeArgs[i] = t.astTypeToTranspilerType(typeAst)
	}
	return withTypeArgs(t.ident(structName), goArgs), transpiler.GenericType{Base: transpiler.BasicType{Name: structName}, Params: typeArgs}, nil
}

// hasRestPattern checks if any argument in the argument list is a rest pattern (ends with ...).
func (t *galaASTTransformer) hasRestPattern(args argsSrc) bool {
	return slices.ContainsFunc(args.list, argSrc.spread)
}

// isSeqType checks if a type implements the Seq interface (has Size, Get, SeqDrop methods).
func (t *galaASTTransformer) isSeqType(typ transpiler.Type) bool {
	if transpiler.IsUnusable(typ) {
		return false
	}

	// Unwrap pointer types for mutable collections
	if ptrType, ok := typ.(transpiler.PointerType); ok {
		typ = ptrType.Elem
	}

	// Get the base type name
	var baseName string
	if genType, ok := typ.(transpiler.GenericType); ok {
		baseName = genType.Base.BaseName()
	} else if basicType, ok := typ.(transpiler.BasicType); ok {
		baseName = basicType.Name
	} else {
		return false
	}

	// Check if it's a known Seq type (includes both immutable and mutable collections)
	switch baseName {
	case "Array", "collection_immutable.Array", "collection_mutable.Array",
		"List", "collection_immutable.List", "collection_mutable.List":
		return true
	}

	// Check if the type has the required methods
	if meta := t.getTypeMeta(baseName); meta != nil {
		_, hasSize := meta.Methods["Size"]
		_, hasGet := meta.Methods["Get"]
		_, hasSeqDrop := meta.Methods["SeqDrop"]
		return hasSize && hasGet && hasSeqDrop
	}

	return false
}

// getSeqElementType extracts the element type from a Seq type like Array[int] or List[string].
// Also handles pointer types like *Array[int] for mutable collections.
func (t *galaASTTransformer) getSeqElementType(typ transpiler.Type) transpiler.Type {
	// Unwrap pointer types for mutable collections
	if ptrType, ok := typ.(transpiler.PointerType); ok {
		typ = ptrType.Elem
	}
	if genType, ok := typ.(transpiler.GenericType); ok {
		if len(genType.Params) > 0 {
			return genType.Params[0]
		}
	}
	return transpiler.BasicType{Name: "any"}
}

// emitRestBinding appends the var-decl + guarded-assign for a named rest
// pattern (e.g., `case Array(head, rest...) =>` — rest is the binding name).
// Extracted from generateSeqPatternMatch as part of A2 cont.
func (t *galaASTTransformer) emitRestBinding(
	restPatternName string,
	matchedType transpiler.Type,
	objExpr ast.Expr,
	nonRestCount int,
	varDecls []ast.Stmt,
	guardedAssigns []ast.Stmt,
) ([]ast.Stmt, []ast.Stmt) {
	t.currentScope.vals[restPatternName] = false
	t.currentScope.valTypes[restPatternName] = matchedType

	// var restPatternName MatchedType
	varDecl := &ast.DeclStmt{
		Decl: &ast.GenDecl{
			Tok: token.VAR,
			Specs: []ast.Spec{
				&ast.ValueSpec{
					Names: []*ast.Ident{ast.NewIdent(restPatternName)},
					Type:  t.typeToExpr(matchedType),
				},
			},
		},
	}
	varDecls = append(varDecls, varDecl)

	// restPatternName = obj.SeqDrop(n).(MatchedType)
	guardedAssigns = append(guardedAssigns, &ast.AssignStmt{
		Lhs: []ast.Expr{ast.NewIdent(restPatternName)},
		Tok: token.ASSIGN,
		Rhs: []ast.Expr{
			&ast.TypeAssertExpr{
				X: &ast.CallExpr{
					Fun: &ast.SelectorExpr{
						X:   objExpr,
						Sel: ast.NewIdent("SeqDrop"),
					},
					Args: []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: fmt.Sprintf("%d", nonRestCount)}},
				},
				Type: t.typeToExpr(matchedType),
			},
		},
	})
	return varDecls, guardedAssigns
}

// assembleSeqPatternGuardBlock wraps the accumulated guardedAssigns in an
// `if sizeCheckName { ... }` block and appends it to stmts. No-op when there
// are no guarded assigns. Extracted as part of A2 cont.
func assembleSeqPatternGuardBlock(stmts []ast.Stmt, sizeCheckName string, guardedAssigns []ast.Stmt) []ast.Stmt {
	if len(guardedAssigns) == 0 {
		return stmts
	}
	return append(stmts, &ast.IfStmt{
		Cond: ast.NewIdent(sizeCheckName),
		Body: &ast.BlockStmt{List: guardedAssigns},
	})
}

// scanSeqPatternArgs walks a seq-pattern's argument list, locating the rest
// pattern (if any) and returning its index, its binding name (or "" for a
// wildcard/anonymous rest), and the count of non-rest arguments. Extracted
// from generateSeqPatternMatch as part of A2.
func scanSeqPatternArgs(args []argSrc) (restIndex int, restName string, nonRestCount int) {
	restIndex = -1
	for i, arg := range args {
		pat := arg.pattern()
		if !pat.ok() {
			nonRestCount++
			continue
		}
		if pat.kind() == patKindRest {
			restIndex = i
			exprText := pat.expr().text()
			if !isWildcard(exprText) {
				restName = exprText
			}
		} else {
			nonRestCount++
		}
	}
	return
}

// generateSeqPatternMatch generates code for sequence pattern matching.
// It orchestrates the extracted helpers scanSeqPatternArgs, emitSizeCheck,
// emitNonRestBindings, and emitRestBinding.
//
// For example, Array(first, Some(n), rest...) matching against
// Array[Option[int]] generates:
//
//	_tmp_ok := obj.Size() >= 2
//	var _tmp_1 Option[int]
//	var first Option[int]
//	var _tmp_2 Option[int]
//	var n int  // ...and the other names Some(n) declares
//	var rest Array[Option[int]]
//	if _tmp_ok {
//	    _tmp_1 = obj.Get(0)
//	    first = _tmp_1
//	    _tmp_2 = obj.Get(1)
//	    ... Some(n) lowered against _tmp_2, assigning n ...
//	    rest = obj.SeqDrop(2).(Array[Option[int]])
//	}
//	if _tmp_ok && <Some(n) condition> { ... body }
func (t *galaASTTransformer) generateSeqPatternMatch(objExpr ast.Expr, args argsSrc, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	restPatternIndex, restPatternName, nonRestCount := scanSeqPatternArgs(args.list)

	// Rest pattern must be the last argument.
	if restPatternIndex >= 0 && restPatternIndex != len(args.list)-1 {
		return nil, nil, semanticErrorAtStart(args.at, "rest pattern (...) must be the last argument in a sequence pattern")
	}

	// Emit the size check and seed the statement+condition accumulators. A
	// pattern with a rest matches a sequence at least as long as its other
	// sub-patterns; one without matches exactly as many elements, so `List()`
	// is the empty sequence.
	sizeCheckStmt, sizeCheckName := t.emitSizeCheck(objExpr, nonRestCount, restPatternIndex < 0)
	stmts := []ast.Stmt{sizeCheckStmt}
	conds := []ast.Expr{ast.NewIdent(sizeCheckName)}

	// Determine the element type for non-rest arg bindings.
	elemType := t.getSeqElementType(matchedType)
	elemTypeExpr := exprType(ast.NewIdent("any"))
	if elemType != nil {
		elemTypeExpr = t.lazyType(elemType)
	}

	// Emit bindings for the non-rest arguments.
	varDecls, guardedAssigns, extraConds, err := t.emitNonRestBindings(args.list, objExpr, elemType, elemTypeExpr)
	if err != nil {
		return nil, nil, err
	}
	conds = append(conds, extraConds...)

	// Handle rest pattern if present and named.
	if restPatternName != "" {
		varDecls, guardedAssigns = t.emitRestBinding(restPatternName, matchedType, objExpr, nonRestCount, varDecls, guardedAssigns)
	}

	stmts = append(stmts, varDecls...)
	stmts = assembleSeqPatternGuardBlock(stmts, sizeCheckName, guardedAssigns)

	t.needsStdImport = true

	return andAll(conds), stmts, nil
}

// emitSizeCheck generates `_tmpN := obj.Size() == count` (exact) or
// `_tmpN := obj.Size() >= count` and returns both the statement and the temp
// variable name (so callers can reference it in the guarded block condition).
func (t *galaASTTransformer) emitSizeCheck(objExpr ast.Expr, count int, exact bool) (ast.Stmt, string) {
	sizeCheckName := t.nextTempVar()
	op := token.GEQ
	if exact {
		op = token.EQL
	}
	stmt := t.patternDefine([]string{sizeCheckName}, []patternType{boolPatternType}, &ast.BinaryExpr{
		X: &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   objExpr,
				Sel: ast.NewIdent("Size"),
			},
		},
		Op: op,
		Y:  &ast.BasicLit{Kind: token.INT, Value: fmt.Sprintf("%d", count)},
	})
	return stmt, sizeCheckName
}

// emitNonRestBindings walks the seq pattern's non-rest arguments and generates
// the per-element bindings: a var declaration for each bound variable plus a
// guarded assignment that reads `obj.Get(i)` (or `std.As[T](obj.Get(i))` for
// typed patterns). Returns:
//
//	varDecls       — zero-value declarations outside the guard block
//	guardedAssigns — assignments that run only when the size check passes
//	extraConds     — additional boolean conditions introduced by typed/nested
//	                 patterns (e.g., the `ok` result of a type assertion)
//
// Extracted from generateSeqPatternMatch as part of A2 cont.
func (t *galaASTTransformer) emitNonRestBindings(
	args []argSrc,
	objExpr ast.Expr,
	elemType transpiler.Type,
	elemTypeExpr patternType,
) (varDecls []ast.Stmt, guardedAssigns []ast.Stmt, extraConds []ast.Expr, err error) {
	chain := siblingChain{t: t}
	argIndex := 0
	for _, arg := range args {
		patCtx := arg.pattern()
		if !patCtx.ok() {
			argIndex++
			continue
		}
		// Rest patterns are handled by emitRestBinding; skip here.
		if patCtx.kind() == patKindRest {
			continue
		}
		patternText := patCtx.text()
		if isWildcard(patternText) {
			argIndex++
			continue
		}

		// A binding (`head`), a nested pattern (`Circle(r)`) or a typed
		// pattern (`x: int`, `e: Tagged[_]`): read the element into a temp,
		// then lower the sub-pattern against it through the general
		// dispatcher. Everything runs inside the size guard, so a too-short
		// sequence never reads an element or runs a sub-pattern (a field read
		// through a nil pointer, a user Unapply) on a zero value; the names the
		// sub-pattern declares are hoisted before the guard so the arm and its
		// condition see them. An element is read and tested after the
		// elements before it matched (see siblingChain).
		tempName := t.nextTempVar()
		nestedCond, nestedStmts, nerr := t.transformPatternWithType(patCtx, ast.NewIdent(tempName), elemType)
		if nerr != nil {
			return nil, nil, nil, nerr
		}
		read := t.patternDefine([]string{tempName}, []patternType{elemTypeExpr}, &ast.CallExpr{
			Fun:  &ast.SelectorExpr{X: objExpr, Sel: ast.NewIdent("Get")},
			Args: []ast.Expr{&ast.BasicLit{Kind: token.INT, Value: fmt.Sprint(argIndex)}},
		})
		if err := chain.add(nestedCond, append([]ast.Stmt{read}, nestedStmts...), tempName, elemTypeExpr); err != nil {
			return nil, nil, nil, err
		}
		argIndex++
	}
	cond, stmts, _ := chain.result()
	varDecls, guardedAssigns, err = t.hoistPatternDecls(stmts, "", nil)
	if err != nil {
		return nil, nil, nil, err
	}
	return varDecls, guardedAssigns, []ast.Expr{cond}, nil
}

// seqVarDecl builds `var name T` (`var name T = value` with a value) as a
// DeclStmt: for seq-pattern bindings (emitNonRestBindings) and the variables
// of a construct lowered as statements (hoisted_value.go).
func seqVarDecl(name string, typeExpr ast.Expr, value ...ast.Expr) ast.Stmt {
	return &ast.DeclStmt{
		Decl: &ast.GenDecl{
			Tok: token.VAR,
			Specs: []ast.Spec{
				&ast.ValueSpec{
					Names:  []*ast.Ident{ast.NewIdent(name)},
					Type:   typeExpr,
					Values: value,
				},
			},
		},
	}
}

// transformTuplePattern transforms a tuple pattern like (a, b, c) into direct field access.
// Instead of using reflection-based UnapplyTupleN, this generates direct access to V1, V2, etc.
func (t *galaASTTransformer) transformTuplePattern(pat patExpr, patternExprs []patExpr, objExpr ast.Expr, matchedType transpiler.Type) (ast.Expr, []ast.Stmt, error) {
	n := len(patternExprs)
	if n < 2 || n > 10 {
		if n > 0 {
			return nil, nil, galaerr.NewSemanticErrorAt(patternExprs[0].line(), patternExprs[0].col(), fmt.Sprintf("tuple patterns must have 2-10 elements, got %d", n))
		}
		return nil, nil, galaerr.NewSemanticErrorAt(t.lastLine, t.lastCol, fmt.Sprintf("tuple patterns must have 2-10 elements, got %d", n))
	}

	// A value of an interface or type-parameter type has no V1..Vn to read:
	// Go has to assert it to a tuple type first, and the pattern alone does
	// not say which instantiation, as it does not for a generic struct (see
	// structPatternAssertType). A pattern of wildcards only reads nothing, so
	// it tests only that the value is a tuple of its arity.
	if t.holdsAnyTypeKnown(matchedType) {
		tuple, _ := transpiler.TupleArityName(n)
		// An interface requiring a method a tuple lacks (`error`) holds no
		// tuple at all. One whose methods a tuple has (`fmt.Stringer`) may.
		if required, ok := t.interfaceMethodNames(t.followAliasChain(matchedType)); ok && len(required) > 0 {
			if meta := t.getTypeMeta(registry.StdPackageName + "." + tuple); meta != nil {
				if missing := t.missingInterfaceMethods(meta, required); len(missing) > 0 {
					return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
						fmt.Sprintf("a tuple pattern never matches a value of type %s: a tuple has no method %s, so %s never holds one",
							matchedType.String(), strings.Join(missing, ", "), matchedType.String()))
				}
			}
		}
		if !slices.ContainsFunc(patternExprs, func(e patExpr) bool { return !isWildcard(unparenPattern(e).text()) }) {
			return t.tupleArityTest(n, objExpr)
		}
		params := make([]string, n)
		for i := range params {
			params[i] = string(rune('A' + i))
		}
		return nil, nil, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
			fmt.Sprintf("cannot match a tuple pattern against a value of type %s without its element types: Go can only type-assert to an instantiated tuple type. Write them in the pattern, e.g. `case %s[%s](...)`",
				matchedType.String(), tuple, strings.Join(params, ", ")))
	}

	chain := siblingChain{t: t}

	// Extract element types from matched type if available
	var elementTypes []transpiler.Type
	if genType, ok := matchedType.(transpiler.GenericType); ok {
		elementTypes = genType.Params
	}

	// Generate bindings for each pattern element using direct field access.
	// Conditions from nested element patterns are AND-combined; bindings from
	// every element are collected so that `(true, code)` binds `code` even
	// when an earlier element contributes a literal-equality condition.
	for i, elem := range patternExprs {
		patText := elem.text()
		if isWildcard(patText) {
			continue
		}

		// Determine the type for this element
		var elemType transpiler.Type = transpiler.NilType{} // unknown, never erased to any
		if i < len(elementTypes) {
			elemType = elementTypes[i]
		}

		// Generate direct field access: objExpr.V{i+1}.Get()
		// Tuple fields are V1, V2, V3, etc.
		fieldName := fmt.Sprintf("V%d", i+1)
		elemExpr := &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X: &ast.SelectorExpr{
					X:   objExpr,
					Sel: ast.NewIdent(fieldName),
				},
				Sel: ast.NewIdent("Get"),
			},
		}

		// A binding or a nested pattern, both lowered recursively, and
		// tested after the elements before it (see siblingChain).
		nestedCond, nestedStmts, err := t.transformExpressionPatternWithType(elem, elemExpr, elemType)
		if err != nil {
			return nil, nil, err
		}
		if err := chain.add(nestedCond, nestedStmts, "", nil); err != nil {
			return nil, nil, err
		}
	}

	t.needsStdImport = true
	return chain.result()
}

// tupleArityTest lowers a tuple pattern of n wildcards on obj, a value of an
// interface or type-parameter type: it holds when the value is a std tuple of
// n elements, of any element types (std.TupleArity, which only std's tuple
// types satisfy).
func (t *galaASTTransformer) tupleArityTest(n int, obj ast.Expr) (ast.Expr, []ast.Stmt, error) {
	arity := &ast.CallExpr{Fun: t.stdIdent("TupleArity"), Args: []ast.Expr{obj}}
	return &ast.BinaryExpr{X: arity, Op: token.EQL, Y: intLit(n)}, nil, nil
}

// inferExtractorTypeParams attempts to infer type parameters for a generic extractor
// by examining its Unapply method's first parameter type and matching it against
// the type of the expression being matched.
// For example, if Cons[T] has Unapply(l List[T]) and we're matching against List[int],
// this function will return [int] to instantiate Cons[int].
func (t *galaASTTransformer) inferExtractorTypeParams(extractorMeta *transpiler.TypeMetadata, matchedType transpiler.Type) []transpiler.Type {
	if extractorMeta == nil || len(extractorMeta.TypeParams) == 0 {
		return nil
	}

	// Get the Unapply method
	unapplyMeta, ok := extractorMeta.Methods["Unapply"]
	if !ok || len(unapplyMeta.ParamTypes) == 0 {
		return nil
	}

	// Get the first parameter type (the type we're matching against)
	unapplyParamType := unapplyMeta.ParamTypes[0]
	if transpiler.IsUnusable(unapplyParamType) {
		return nil
	}

	// Try to unify the parameter type with the matched type to infer type parameters
	// For example: unify List[T] with List[int] -> {T: int}
	substitution := make(map[string]transpiler.Type)
	if !t.unifyTypes(unapplyParamType, matchedType, extractorMeta.TypeParams, substitution) {
		return nil
	}

	// Build the result in the order of the extractor's type parameters
	result := make([]transpiler.Type, len(extractorMeta.TypeParams))
	for i, paramName := range extractorMeta.TypeParams {
		if inferredType, ok := substitution[paramName]; ok {
			result[i] = inferredType
		} else {
			// If we couldn't infer a type parameter, return nil to fall back to 'any'
			return nil
		}
	}

	return result
}

// stripPackagePrefix removes package prefixes from type names for comparison.
// For example, "std.Either" becomes "Either", "main.User" becomes "User".
func stripPackagePrefix(name string) string {
	_, bare := splitPackageQualifier(name)
	return bare
}

// splitPackageQualifier splits a possibly-qualified type name at its last "."
// into its package qualifier and bare name: "std.None" → ("std", "None"),
// "User" → ("", "User"). Sealed-variant lookups follow the last-dot convention
// (the bare case name is the metadata key, the prefix is the package scope), so
// callers that need both halves should use this rather than re-deriving the
// split inline.
func splitPackageQualifier(name string) (pkg, bare string) {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[:i], name[i+1:]
		}
	}
	return "", name
}

// unifyTypes attempts to unify two types and extract type parameter substitutions.
// Delegates to unifyForInference for consistent unification logic across the codebase.
func (t *galaASTTransformer) unifyTypes(pattern, concrete transpiler.Type, typeParams []string, substitution map[string]transpiler.Type) bool {
	return t.unifyForInference(pattern, concrete, typeParams, substitution)
}

// isOptionType reports whether typ is an Option[X].
func isOptionType(typ transpiler.Type) bool {
	genType, ok := typ.(transpiler.GenericType)
	if !ok {
		return false
	}
	baseName := genType.Base.BaseName()
	return baseName == "Option" || baseName == "std.Option"
}

// unwrapOptionType unwraps Option[X] to return X
func (t *galaASTTransformer) unwrapOptionType(typ transpiler.Type) transpiler.Type {
	if genType, ok := typ.(transpiler.GenericType); ok && isOptionType(typ) && len(genType.Params) > 0 {
		return genType.Params[0]
	}
	return transpiler.NilType{}
}

// isDirectUnapplyReturnType returns true if the return type of an Unapply method
// can be handled directly without reflection. Supported types are:
// - bool (guard pattern)
// - Option[T] (extractor pattern)
func (t *galaASTTransformer) isDirectUnapplyReturnType(typ transpiler.Type) bool {
	if transpiler.IsUnusable(typ) {
		return false
	}
	// Check for bool
	if basic, ok := typ.(transpiler.BasicType); ok && basic.Name == "bool" {
		return true
	}
	return isOptionType(typ)
}

// wrapWithTypeAssertion wraps an expression with a type assertion.
// For example, wraps `std.GetSafe(res, 0)` to `std.GetSafe(res, 0).(int)`
func (t *galaASTTransformer) wrapWithTypeAssertion(expr ast.Expr, typ transpiler.Type) ast.Expr {
	typeExpr := t.typeToExpr(typ)
	if typeExpr == nil {
		return expr
	}

	return &ast.TypeAssertExpr{
		X:    expr,
		Type: typeExpr,
	}
}

// fixupReturnStatements traverses statements and adds type assertions to return statements
// that return 'any' values when the expected result type is concrete.
func (t *galaASTTransformer) fixupReturnStatements(stmts []ast.Stmt, resultType transpiler.Type) {
	for _, stmt := range stmts {
		t.fixupReturnStatement(stmt, resultType)
	}
}

// assertAnyIdent is expr asserted to typ when expr is a name of type `any`,
// and expr otherwise.
func (t *galaASTTransformer) assertAnyIdent(expr ast.Expr, typ transpiler.Type) ast.Expr {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return expr
	}
	if vt := t.getType(ident.Name); vt != nil && vt.IsAny() {
		return &ast.TypeAssertExpr{X: expr, Type: t.typeToExpr(typ)}
	}
	return expr
}

func (t *galaASTTransformer) fixupReturnStatement(stmt ast.Stmt, resultType transpiler.Type) {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		for i, result := range s.Results {
			s.Results[i] = t.assertAnyIdent(result, resultType)
		}
	case *ast.IfStmt:
		// Recursively process if body and else clause
		if s.Body != nil {
			t.fixupReturnStatements(s.Body.List, resultType)
		}
		if s.Else != nil {
			if block, ok := s.Else.(*ast.BlockStmt); ok {
				t.fixupReturnStatements(block.List, resultType)
			} else {
				t.fixupReturnStatement(s.Else, resultType)
			}
		}
	case *ast.BlockStmt:
		t.fixupReturnStatements(s.List, resultType)
	}
}

// isValidGoExprStatement reports whether expr can legally appear as a Go
// expression statement. Go restricts expression statements to function/method
// calls, channel receives (`<-ch`), and a few builtins it forwards as calls.
// A bare literal, identifier, selector, binary expression, or type assertion
// is rejected by the Go compiler ("X evaluated but not used"). We use this
// when lowering a value-producing arm into a void context: pure expressions
// have no observable effect with their value discarded, so they can be
// dropped instead of emitted as invalid Go.
func isValidGoExprStatement(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.CallExpr:
		return true
	case *ast.UnaryExpr:
		// Channel receive used for side effects (`<-ch`).
		return e.Op == token.ARROW
	case *ast.ParenExpr:
		return isValidGoExprStatement(e.X)
	default:
		return false
	}
}

// stripReturnStatements converts return statements to expression statements + empty returns for void match.
// This is used when a match is used purely for side effects (like fmt.Printf calls).
// We keep empty returns to ensure early exit after each case branch.
func (t *galaASTTransformer) stripReturnStatements(stmts []ast.Stmt) []ast.Stmt {
	result := make([]ast.Stmt, 0, len(stmts))
	for _, stmt := range stmts {
		result = append(result, t.stripReturnStatement(stmt))
	}
	return result
}

func (t *galaASTTransformer) stripReturnStatement(stmt ast.Stmt) ast.Stmt {
	switch s := stmt.(type) {
	case *ast.ReturnStmt:
		// Convert "return expr" to "expr; return" (execute the expression, then return with no value).
		// In void context the expression's value is discarded; if the expression has no
		// observable side effects (e.g. a bare literal, identifier, or selector left over from
		// a value-producing match arm), Go would reject it as an "expression evaluated but not
		// used" expression statement. Drop such expressions and keep just the empty return.
		if len(s.Results) > 0 {
			if _, user := t.userReturns[s]; user && !isNilIdent(s.Results[0]) && !t.exprYieldsNoValue(s.Results[0]) {
				// A `return` with a value from source: dropping the value
				// would hide that nothing takes it (see checkReturnValues).
				return s
			}
			list := []ast.Stmt{}
			if isValidGoExprStatement(s.Results[0]) {
				list = append(list, &ast.ExprStmt{X: s.Results[0]})
			}
			list = append(list, &ast.ReturnStmt{}) // Empty return for early exit
			return &ast.BlockStmt{List: list}
		}
		// Keep empty returns as-is
		return s
	case *ast.IfStmt:
		// Recursively process if body and else clause
		newStmt := &ast.IfStmt{
			Init: s.Init,
			Cond: s.Cond,
		}
		if s.Body != nil {
			newStmt.Body = &ast.BlockStmt{List: t.stripReturnStatements(s.Body.List)}
		}
		if s.Else != nil {
			if block, ok := s.Else.(*ast.BlockStmt); ok {
				newStmt.Else = &ast.BlockStmt{List: t.stripReturnStatements(block.List)}
			} else {
				newStmt.Else = t.stripReturnStatement(s.Else)
			}
		}
		return newStmt
	case *ast.BlockStmt:
		return &ast.BlockStmt{List: t.stripReturnStatements(s.List)}
	default:
		return stmt
	}
}

// generateDirectUnapplyPattern generates reflection-free code for generic extractors.
// Instead of using std.UnapplyFull (which uses reflection), this generates direct method calls:
//
//	_tmp_opt := Cons[int]{}.Unapply(list)
//	_tmp_ok := _tmp_opt.IsDefined()
//	_tmp_tuple := _tmp_opt.Value.Get() // zero value when None
//	head := _tmp_tuple.V1
//	tail := _tmp_tuple.V2
//	if _tmp_ok { ... body }
//
// This eliminates reflection from: UnapplyFull, UnapplyTuple, GetSafe, and As.
// The payload is read from the Option's field, which is the zero value on None, so it never panics.
func (t *galaASTTransformer) generateDirectUnapplyPattern(
	extractorName string,
	extractorMeta *transpiler.TypeMetadata,
	inferredTypes []transpiler.Type,
	unapplyMeta *transpiler.MethodMetadata,
	objExpr ast.Expr,
	args argsSrc,
	matchedType transpiler.Type,
	pat patExpr,
) (ast.Expr, []ast.Stmt, error) {
	subst := func(typ transpiler.Type) transpiler.Type {
		return t.substituteConcreteTypes(typ, extractorMeta.TypeParams, inferredTypes)
	}
	return t.assertedUnapplyPattern(objExpr, t.unapplyAssertType(unapplyMeta, subst), extractorName, matchedType, pat,
		func(obj ast.Expr, matched transpiler.Type) (ast.Expr, []ast.Stmt, error) {
			return t.lowerDirectUnapplyPattern(extractorName, extractorMeta, inferredTypes, unapplyMeta, obj, args, matched)
		})
}

// lowerDirectUnapplyPattern is generateDirectUnapplyPattern for a subject
// Unapply takes as it is.
func (t *galaASTTransformer) lowerDirectUnapplyPattern(
	extractorName string,
	extractorMeta *transpiler.TypeMetadata,
	inferredTypes []transpiler.Type,
	unapplyMeta *transpiler.MethodMetadata,
	objExpr ast.Expr,
	args argsSrc,
	matchedType transpiler.Type,
) (ast.Expr, []ast.Stmt, error) {
	var allBindings []ast.Stmt
	var conds []ast.Expr

	// Get the return type of Unapply and substitute type parameters
	// e.g., Option[Tuple[T, List[T]]] -> Option[Tuple[int, List[int]]]
	returnType := t.substituteConcreteTypes(unapplyMeta.ReturnType, extractorMeta.TypeParams, inferredTypes)

	// Check if Unapply returns bool (guard pattern) or Option[T] (extractor pattern)
	isBoolReturn := false
	if basic, ok := returnType.(transpiler.BasicType); ok && basic.Name == "bool" {
		isBoolReturn = true
	}

	// Generate: _tmp_result := Extractor[T]{}.Unapply(obj)
	resultName := t.nextTempVar()
	unapplyCall := t.patternDefine([]string{resultName}, []patternType{t.lazyKnownType(returnType)},
		t.extractorUnapplyCall(extractorName, extractorMeta, inferredTypes, unapplyMeta, objExpr, matchedType))
	allBindings = append(allBindings, unapplyCall)

	var okName string
	var innerType transpiler.Type

	if isBoolReturn {
		// For bool-returning extractors, the result IS the condition
		// No inner value to extract
		okName = resultName
		conds = append(conds, ast.NewIdent(okName))
		innerType = transpiler.NilType{}
	} else {
		// For Option-returning extractors, check IsDefined and extract inner value
		// Generate: _tmp_ok := _tmp_result.IsDefined()
		okName = t.nextTempVar()
		isDefinedAssign := t.patternDefine([]string{okName}, []patternType{boolPatternType}, &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   ast.NewIdent(resultName),
				Sel: ast.NewIdent("IsDefined"),
			},
		})
		allBindings = append(allBindings, isDefinedAssign)
		conds = append(conds, ast.NewIdent(okName))

		// Unwrap Option to get the inner type
		innerType = t.unwrapOptionType(returnType)
	}

	// Handle the pattern arguments
	if len(args.list) > 0 && !isBoolReturn {
		numArgs := len(args.list)

		// Check if the inner type is a Tuple that needs expansion
		isTupleResult := false
		var tupleParamTypes []transpiler.Type
		if genType, ok := innerType.(transpiler.GenericType); ok {
			baseName := genType.Base.BaseName()
			if t.isTupleTypeName(baseName) || baseName == "Tuple" || baseName == "std.Tuple" {
				isTupleResult = true
				tupleParamTypes = genType.Params
			}
		}

		innerName := t.nextTempVar()
		payloadType := t.lazyType(innerType)
		payload, err := t.optionPayloadDefine(innerName, resultName, payloadType)
		if err != nil {
			return nil, nil, err
		}
		allBindings = append(allBindings, payload)
		// A nested sub-pattern's statements run under an `if ok { ... }`
		// guard spliced in here (see hoistPatternDecls), after the
		// declarations they hoist; there is no guard when none do.
		guardIdx := len(allBindings)
		// Suppress "declared and not used" for inner temp var in case all pattern args are wildcards
		allBindings = blankAssignTempVar(allBindings, innerName)
		nested := siblingChain{t: t}

		// For each argument pattern, generate direct field access
		for i, arg := range args.list {
			argPat := arg.pattern()
			if !argPat.ok() {
				continue
			}
			patternText := argPat.text()

			if isWildcard(patternText) {
				continue
			}

			// Determine the type and access expression for this element
			var elemType transpiler.Type
			var elemExpr ast.Expr

			if isTupleResult && numArgs > 1 && numArgs == len(tupleParamTypes) {
				// Implicit tuple expansion: Cons(head, tail) -> access tuple.V1, tuple.V2
				if i < len(tupleParamTypes) {
					elemType = tupleParamTypes[i]
				}
				// Access tuple field directly: _tmp_inner.V1.Get(), _tmp_inner.V2.Get(), etc.
				// Note: Tuple fields are stored as Immutable[T], so we need to call .Get() to unwrap
				fieldName := fmt.Sprintf("V%d", i+1)
				elemExpr = &ast.CallExpr{
					Fun: &ast.SelectorExpr{
						X: &ast.SelectorExpr{
							X:   ast.NewIdent(innerName),
							Sel: ast.NewIdent(fieldName),
						},
						Sel: ast.NewIdent("Get"),
					},
				}
			} else if isTupleResult && numArgs == 1 {
				// Explicit Tuple pattern: Cons(Tuple(head, tail)) -> return full tuple
				elemType = innerType
				elemExpr = ast.NewIdent(innerName)
			} else {
				// Single value extraction (not a tuple)
				elemType = innerType
				elemExpr = ast.NewIdent(innerName)
			}

			// Check if this is a simple identifier binding
			if t.isPatternBinding(patternText, elemType) {
				varName := patternText
				t.currentScope.vals[varName] = false
				if elemType != nil && !elemType.IsNil() {
					t.currentScope.valTypes[varName] = fieldValueType(elemType)
				} else {
					t.currentScope.valTypes[varName] = transpiler.BasicType{Name: "any"}
				}

				// Generate: varName := elemExpr
				allBindings = append(allBindings, t.patternDefine([]string{varName}, []patternType{t.lazyKnownType(elemType)}, elemExpr))
			} else {
				// Handle nested patterns recursively. The sub-pattern reads
				// the payload, which is a zero value when the extractor did not match,
				// so it runs inside the guard; its bindings are declared
				// before the guard so the arm sees them. Each runs after the
				// ones before it matched (see siblingChain).
				subCond, subBindings, err := t.transformPatternWithType(argPat, elemExpr, elemType)
				if err != nil {
					return nil, nil, err
				}
				if err := nested.add(subCond, subBindings, innerName, payloadType); err != nil {
					return nil, nil, err
				}
			}
		}
		nestedCond, guardBlock, err := t.guardSubPatterns(&nested, okName, innerName, payloadType)
		if err != nil {
			return nil, nil, err
		}
		conds = append(conds, nestedCond)
		allBindings = spliceStmts(allBindings, guardIdx, guardBlock)
	}

	return andAll(conds), allBindings, nil
}

// unapplyAssertType returns the type an extractor's Unapply takes when it is a
// concrete one — a sealed parent such as `Shape` for `case Circle(r)`, or
// `int` for a guard extractor — and nil otherwise. A subject of an interface
// type (`any`, `error`, a GALA or Go interface) or of a type parameter holds a
// value of some other, dynamic type, which Go passes to such an Unapply only
// once it is asserted to that type (see patternAssertSubject); a value of
// another type does not match the arm. An Unapply taking an interface takes
// the subject as it is.
// subst instantiates the Unapply's declared parameter type.
func (t *galaASTTransformer) unapplyAssertType(unapplyMeta *transpiler.MethodMetadata, subst func(transpiler.Type) transpiler.Type) transpiler.Type {
	if len(unapplyMeta.ParamTypes) != 1 {
		return nil
	}
	paramType := subst(unapplyMeta.ParamTypes[0])
	if transpiler.IsUnusable(paramType) || t.hasTypeParams(paramType) || t.isInterfaceType(paramType) {
		return nil
	}
	return paramType
}

// assertedUnapplyPattern lowers an extractor pattern with lower, asserting an
// interface or type-parameter subject to paramType, the concrete type its
// Unapply takes (see unapplyAssertType; nil when there is none), first:
//
//	_tmp_1, _tmp_2 := std.As[Shape](obj)
//	var _tmp_3 std.Option[int]
//	...
//	if _tmp_2 { _tmp_3 = Circle{}.Unapply(_tmp_1); ... }
//
// The extractor runs, as a sub-pattern does, only once the assertion holds: a
// user Unapply never sees the zero value of a type the subject did not hold.
// Its declarations are hoisted before the guard so the arm sees its bindings.
// Any other subject is lowered as it is.
func (t *galaASTTransformer) assertedUnapplyPattern(
	objExpr ast.Expr,
	paramType transpiler.Type,
	patternName string,
	matchedType transpiler.Type,
	pat patExpr,
	lower func(obj ast.Expr, matched transpiler.Type) (ast.Expr, []ast.Stmt, error),
) (ast.Expr, []ast.Stmt, error) {
	if paramType == nil {
		return lower(objExpr, matchedType)
	}
	assertFrom, err := t.patternAssertSubject(objExpr, paramType.BaseName(), patternName, matchedType, pat)
	if err != nil {
		return nil, nil, err
	}
	if assertFrom == nil && t.neverOfType(matchedType, paramType.BaseName()) {
		assertFrom = anyOf(objExpr)
	}
	if assertFrom == nil {
		return lower(objExpr, matchedType)
	}
	assertType := t.typeToExpr(paramType)
	cast, assign, ok := t.assertPatternSubject(assertFrom, assertType)
	cond, stmts, err := lower(cast, paramType)
	if err != nil {
		return nil, nil, err
	}
	decls, guarded, err := t.hoistPatternDecls(stmts, cast.Name, exprType(assertType))
	if err != nil {
		return nil, nil, err
	}
	out := assembleSeqPatternGuardBlock(append([]ast.Stmt{assign}, decls...), ok.Name, guarded)
	return &ast.BinaryExpr{X: ok, Op: token.LAND, Y: cond}, out, nil
}

// tryBindingExtractorPattern matches against a val/var — `r`, or an imported
// `pkg.R` — whose type defines Unapply: `case r(groups) =>`. handled is false
// when the binding's type has no Unapply.
func (t *galaASTTransformer) tryBindingExtractorPattern(
	b binding,
	args argsSrc,
	objExpr ast.Expr,
	matchedType transpiler.Type,
	pat patExpr,
) (ast.Expr, []ast.Stmt, bool, error) {
	if b.typ == nil || b.typ.IsNil() {
		return nil, nil, false, nil
	}
	varTypeName := b.typ.BaseName()
	varMeta := t.getTypeMeta(varTypeName)
	if varMeta == nil {
		return nil, nil, false, nil
	}
	unapplyMeta, hasUnapply := varMeta.Methods["Unapply"]
	if !hasUnapply {
		return nil, nil, false, nil
	}
	if returnType := unapplyMeta.ReturnType; !t.isDirectUnapplyReturnType(returnType) {
		return nil, nil, true, galaerr.NewSemanticErrorAt(pat.line(), pat.col(),
			fmt.Sprintf("extractor variable '%s' (type '%s') must have Unapply returning bool or Option[T], got '%s'",
				b, varTypeName, returnType.String()))
	}
	if i := firstNamedPatArg(args); i >= 0 {
		return nil, nil, true, noFieldNamesError(args, i, b.String(), "it is an extractor whose result has no field names")
	}
	subst := func(typ transpiler.Type) transpiler.Type { return t.substituteBindingTypeParams(typ, b, varMeta) }
	expr, stmts, err := t.assertedUnapplyPattern(objExpr, t.unapplyAssertType(unapplyMeta, subst), b.String(), matchedType, pat,
		func(obj ast.Expr, matched transpiler.Type) (ast.Expr, []ast.Stmt, error) {
			return t.generateVariableUnapplyPattern(b, varMeta, unapplyMeta, obj, args, matched)
		})
	return expr, stmts, true, err
}

// substituteBindingTypeParams instantiates typ, a type in the methods of
// varTypeMeta's type, with the type arguments of the binding b of that type:
// for a JsonEncoder[Person], T is Person.
func (t *galaASTTransformer) substituteBindingTypeParams(typ transpiler.Type, b binding, varTypeMeta *transpiler.TypeMetadata) transpiler.Type {
	// Unwrap Immutable[X] to get X (vals are wrapped)
	genType, ok := unwrapGalaType(b.typ).(transpiler.GenericType)
	if !ok || len(varTypeMeta.TypeParams) == 0 {
		return typ
	}
	typeSubst := make(typeSubstMap)
	for i, tp := range varTypeMeta.TypeParams {
		if i < len(genType.Params) {
			typeSubst[tp] = genType.Params[i]
		}
	}
	if len(typeSubst) == 0 {
		return typ
	}
	return t.substituteTranspilerTypeParams(typ, typeSubst)
}

// generateVariableUnapplyPattern generates a pattern match using a variable's Unapply method.
// Instead of Type{}.Unapply(obj), it generates variableName.Unapply(obj).
// This enables instance extractors like:
//
//	val dateRegex = regex.MustCompile("(\d{4})-(\d{2})-(\d{2})")
//	input match { case dateRegex(groups) => ... }
//
// which generates: _tmp := dateRegex.Unapply(input)
func (t *galaASTTransformer) generateVariableUnapplyPattern(
	b binding,
	varTypeMeta *transpiler.TypeMetadata,
	unapplyMeta *transpiler.MethodMetadata,
	objExpr ast.Expr,
	args argsSrc,
	matchedType transpiler.Type,
) (ast.Expr, []ast.Stmt, error) {

	var allBindings []ast.Stmt
	var conds []ast.Expr

	// Get the return type of Unapply, substituting type params from the variable's concrete type.
	// e.g., if variable is JsonEncoder[Person] and Unapply returns Option[T], resolve T=Person → Option[Person]
	returnType := t.substituteBindingTypeParams(unapplyMeta.ReturnType, b, varTypeMeta)

	// Check if Unapply returns bool (guard pattern) or Option[T] (extractor pattern)
	isBoolReturn := false
	if basic, ok := returnType.(transpiler.BasicType); ok && basic.Name == "bool" {
		isBoolReturn = true
	}

	// The receiver reads the variable, unwrapping a val's Immutable[T].
	receiverExpr := t.bindingRead(b)

	// Generate: _tmp_result := variableName[.Get()].Unapply(obj)
	resultName := t.nextTempVar()
	unapplyCall := t.patternDefine([]string{resultName}, []patternType{t.lazyKnownType(returnType)}, &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   receiverExpr,
			Sel: ast.NewIdent("Unapply"),
		},
		Args: []ast.Expr{objExpr},
	})
	allBindings = append(allBindings, unapplyCall)

	var okName string
	var innerType transpiler.Type

	if isBoolReturn {
		okName = resultName
		conds = append(conds, ast.NewIdent(okName))
		innerType = transpiler.NilType{}
	} else {
		// For Option-returning extractors, check IsDefined and extract inner value
		okName = t.nextTempVar()
		isDefinedAssign := t.patternDefine([]string{okName}, []patternType{boolPatternType}, &ast.CallExpr{
			Fun: &ast.SelectorExpr{
				X:   ast.NewIdent(resultName),
				Sel: ast.NewIdent("IsDefined"),
			},
		})
		allBindings = append(allBindings, isDefinedAssign)
		conds = append(conds, ast.NewIdent(okName))

		// Unwrap Option to get the inner type
		innerType = t.unwrapOptionType(returnType)
	}

	// Handle the pattern arguments
	if len(args.list) > 0 && !isBoolReturn {
		numArgs := len(args.list)

		// Check if the inner type is a Tuple that needs expansion
		isTupleResult := false
		var tupleParamTypes []transpiler.Type
		if genType, ok := innerType.(transpiler.GenericType); ok {
			baseName := genType.Base.BaseName()
			if t.isTupleTypeName(baseName) || baseName == "Tuple" || baseName == "std.Tuple" {
				isTupleResult = true
				tupleParamTypes = genType.Params
			}
		}

		innerName := t.nextTempVar()
		payloadType := t.lazyType(innerType)
		payload, err := t.optionPayloadDefine(innerName, resultName, payloadType)
		if err != nil {
			return nil, nil, err
		}
		allBindings = append(allBindings, payload)
		guardIdx := len(allBindings)
		allBindings = blankAssignTempVar(allBindings, innerName)
		nested := siblingChain{t: t}

		for i, arg := range args.list {
			argPat := arg.pattern()
			if !argPat.ok() {
				continue
			}
			patternText := argPat.text()

			if isWildcard(patternText) {
				continue
			}

			var elemType transpiler.Type
			var elemExpr ast.Expr

			if isTupleResult && numArgs > 1 && numArgs == len(tupleParamTypes) {
				if i < len(tupleParamTypes) {
					elemType = tupleParamTypes[i]
				}
				fieldName := fmt.Sprintf("V%d", i+1)
				elemExpr = &ast.CallExpr{
					Fun: &ast.SelectorExpr{
						X: &ast.SelectorExpr{
							X:   ast.NewIdent(innerName),
							Sel: ast.NewIdent(fieldName),
						},
						Sel: ast.NewIdent("Get"),
					},
				}
			} else if isTupleResult && numArgs == 1 {
				elemType = innerType
				elemExpr = ast.NewIdent(innerName)
			} else {
				elemType = innerType
				elemExpr = ast.NewIdent(innerName)
			}

			if t.isPatternBinding(patternText, elemType) {
				varName := patternText
				t.currentScope.vals[varName] = false
				if elemType != nil && !elemType.IsNil() {
					t.currentScope.valTypes[varName] = fieldValueType(elemType)
				} else {
					t.currentScope.valTypes[varName] = transpiler.BasicType{Name: "any"}
				}

				allBindings = append(allBindings, t.patternDefine([]string{varName}, []patternType{t.lazyKnownType(elemType)}, elemExpr))
			} else {
				// As in generateDirectUnapplyPattern: run the sub-pattern
				// inside the guard, declare its bindings before it.
				subCond, subBindings, err := t.transformPatternWithType(argPat, elemExpr, elemType)
				if err != nil {
					return nil, nil, err
				}
				if err := nested.add(subCond, subBindings, innerName, payloadType); err != nil {
					return nil, nil, err
				}
			}
		}
		nestedCond, guardBlock, err := t.guardSubPatterns(&nested, okName, innerName, payloadType)
		if err != nil {
			return nil, nil, err
		}
		conds = append(conds, nestedCond)
		allBindings = spliceStmts(allBindings, guardIdx, guardBlock)
	}

	return andAll(conds), allBindings, nil
}
