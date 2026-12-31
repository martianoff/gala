package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/module"
	"martianoff/gala/internal/transpiler/registry"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// isStdTupleIdent reports whether `ident` refers to the `std.Tuple` (2-arity)
// type, written either as the bare `Tuple` ident (when the file dot-imports
// std) or as the qualified `std.Tuple` selector. Used to decide whether to
// rewrite a Tuple[T1,…,Tn] type expression to its arity-specific form
// std.Tuple3 / Tuple4 / … / Tuple10 when the user wrote `Tuple` with 3+ args.
func isStdTupleIdent(ident ast.Expr) bool {
	switch e := ident.(type) {
	case *ast.Ident:
		return e.Name == "Tuple"
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		return ok && x.Name == registry.StdPackageName && e.Sel != nil && e.Sel.Name == "Tuple"
	}
	return false
}

// tupleTypeNames returns the canonical std tuple type names in arity order
// (`Tuple` then `Tuple3` … `Tuple10`). Used by callers that need to iterate
// every tuple metadata entry. (B2)
func tupleTypeNames() []string {
	return []string{
		transpiler.TypeTuple, transpiler.TypeTuple3, transpiler.TypeTuple4,
		transpiler.TypeTuple5, transpiler.TypeTuple6, transpiler.TypeTuple7,
		transpiler.TypeTuple8, transpiler.TypeTuple9, transpiler.TypeTuple10,
	}
}

// isTupleTypeName reports whether `name` is one of the canonical std tuple
// type names. Mirror of transpiler.TupleArityName for recognition contexts (pattern
// matching, type unification). (B2)
func isTupleTypeName(name string) bool {
	for _, n := range tupleTypeNames() {
		if name == n {
			return true
		}
	}
	return false
}

// rewriteStdTupleIdent rewrites a bare `Tuple` (or `std.Tuple`) ident to
// the arity-specific `std.TupleN` form when the call/type expression supplies
// 3+ type/value arguments. Returns the original ident unchanged when it is
// not std.Tuple or when n < 3 (the 2-arity case keeps the canonical name).
// All four Tuple-arity rewrite sites in the transformer route through here.
func (t *galaASTTransformer) rewriteStdTupleIdent(ident ast.Expr, n int) ast.Expr {
	if n < 3 || n > 10 || !isStdTupleIdent(ident) {
		return ident
	}
	name, _ := transpiler.TupleArityName(n)
	return t.stdIdent(name)
}

// lowerType lowers the type s (types_source.go); no type
// lowers to nil.
func (t *galaASTTransformer) lowerType(s typeSrc) (ast.Expr, error) {
	if !s.ok() {
		return nil, nil
	}
	t.noteNativeType(s.at())
	// The non-null pointer `Ptr[T]` is `*T` in generated Go (see ptr.go).
	if elem := s.ptrElem(); elem.ok() {
		typ, err := t.lowerType(elem)
		if err != nil {
			return nil, err
		}
		return t.ptrStar(typ), nil
	}
	// Handle qualified identifier types (e.g., std.Option[T] or just Option[T])
	if s.named() {
		identifiers := s.nameParts()

		var ident ast.Expr
		if len(identifiers) == 1 {
			// Simple type name
			typeName := identifiers[0]
			// B12: `_` is a wildcard type, desugared to Go's `any`. It is intended
			// for pattern-matching contexts (e.g., `case Wrap[_] =>`) and generic
			// type-parameter holes where the exact type does not matter. Users who
			// write `_` outside a pattern context get `any`, which may be surprising;
			// see docs/GALA.MD "Wildcard type" for the full contract.
			if typeName == "_" {
				return ast.NewIdent("any"), nil
			}
			ident = ast.NewIdent(typeName)
			if t.activeTypeParams[typeName] && s.hasTypeArgs() {
				return nil, t.typeParamMisuseErrorAt(s.at(), typeName, "takes no type arguments")
			}
			// Use resolution to determine if this type belongs to an imported package
			resolvedType := t.lookupTypeName(typeName)
			if !resolvedType.IsNil() {
				if pkg := resolvedType.GetPackage(); pkg != "" && pkg != t.packageName {
					// Type belongs to an imported package, use package-qualified identifier
					if pkg == registry.StdPackageName {
						ident = t.stdIdent(typeName)
					} else {
						// Check if this is a dot import in the CURRENT file — don't qualify
						if t.importManager.IsDotImported(pkg) {
							t.markDotImportUsed(pkg)
						} else {
							if alias, ok := t.packageQualifier(pkg); ok {
								ident = &ast.SelectorExpr{X: ast.NewIdent(alias), Sel: ast.NewIdent(typeName)}
							}
						}
					}
				}
			} else if t.isKnownStdType(typeName) {
				// Fallback: if type resolution failed but this is a known std type,
				// qualify it with std. prefix (e.g., Tuple, Option, Either, etc.)
				ident = t.stdIdent(typeName)
			}
		} else {
			// Qualified type name (e.g., std.Option)
			// Build selector expression from left to right
			ident = ast.NewIdent(identifiers[0])
			for i := 1; i < len(identifiers); i++ {
				ident = &ast.SelectorExpr{X: ident, Sel: ast.NewIdent(identifiers[i])}
			}
		}

		if args, ok := s.typeArgs(); ok {
			if len(args) == 0 {
				return nil, t.semanticErrorAtNode(s.at(), "type "+s.nameText()+" has an empty type argument list")
			}
			// Transparent concurrency-boundary marker: `Sendable[F]` (as
			// `AsyncCallback[F]`) is exactly `F` in generated Go — it carries no
			// runtime representation. Emit the
			// inner type directly so the marker never leaks into the output. The
			// analyzer still records the un-unwrapped `Sendable[F]` in parameter
			// metadata, which is what drives the capture-safety check at call
			// sites; codegen (here) is the point that makes it disappear.
			if len(identifiers) == 1 && transpiler.IsBoundaryMarker(identifiers[0]) && len(args) == 1 {
				inner, err := t.lowerType(args[0])
				if err == nil && t.droppedMarkers != nil && inner != nil {
					t.droppedMarkers[inner] = identifiers[0]
				}
				return inner, err
			}

			// Generic type: T[A, B] -> *ast.IndexExpr or *ast.IndexListExpr
			var argExprs []ast.Expr
			for _, arg := range args {
				ae, err := t.lowerType(arg)
				if err != nil {
					return nil, err
				}
				argExprs = append(argExprs, ae)
			}
			if err := t.checkPtrTypeArgsOfType(s, argExprs, args); err != nil {
				return nil, err
			}

			// std.Tuple covers 2 type args; 3+ type args map to std.Tuple3..Tuple10.
			// Route through the unified helper so every Tuple-arity rewrite site
			// agrees on the mapping (B2).
			ident = t.rewriteStdTupleIdent(ident, len(argExprs))

			if len(argExprs) == 1 {
				return &ast.IndexExpr{X: ident, Index: argExprs[0]}, nil
			} else {
				return &ast.IndexListExpr{X: ident, Indices: argExprs}, nil
			}
		}
		return ident, nil
	}

	switch shape, elems := s.shape(); shape {
	case shapePointer:
		typ, err := t.lowerType(elems[0])
		if err != nil {
			return nil, err
		}
		return &ast.StarExpr{X: typ}, nil
	case shapeSlice:
		typ, err := t.lowerType(elems[0])
		if err != nil {
			return nil, err
		}
		return &ast.ArrayType{Elt: typ}, nil
	case shapeMap:
		keyType, err := t.lowerType(elems[0])
		if err != nil {
			return nil, err
		}
		valueType, err := t.lowerType(elems[1])
		if err != nil {
			return nil, err
		}
		return &ast.MapType{Key: keyType, Value: valueType}, nil
	case shapeFunc:
		return t.lowerSignatureType(s.node.Signature())
	}
	return ast.NewIdent(s.text()), nil
}

func (t *galaASTTransformer) getExprType(expr ast.Expr) ast.Expr {
	if expr == nil {
		return ast.NewIdent("any")
	}
	switch e := expr.(type) {
	case *ast.Ident:
		if e.Name == "true" || e.Name == "false" {
			return ast.NewIdent("bool")
		}
		typ := t.getType(e.Name)
		if !typ.IsNil() {
			return t.typeToExpr(typ)
		}
	case *ast.BinaryExpr:
		switch e.Op {
		case token.LOR, token.LAND:
			if typ := t.logicalOperandType(e.X, e.Y); typ != nil {
				return t.typeToExpr(typ)
			}
			return ast.NewIdent("bool")
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			return ast.NewIdent("bool")
		default:
			// Delegated rather than restated: arithmeticResultType owns the
			// whole rule — governing operand, the shift exception, and the
			// default of an all-constant expression — and a second spelling
			// here answered `1 * 1.5` with int where that one says float64.
			//
			// A result still carrying type parameters (`b.Get() * 2` on a
			// Box[T]) is not returned: the expression takes its left
			// operand's type expression.
			if typ := t.arithmeticResultType(e); !transpiler.IsUnusableOrAny(typ) && !t.hasTypeParams(typ) {
				return t.typeToExpr(typ)
			}
			return t.getExprType(e.X)
		}
	case *ast.UnaryExpr:
		if e.Op == token.NOT {
			if typ := t.logicalOperandType(e.X); typ != nil {
				return t.typeToExpr(typ)
			}
			return ast.NewIdent("bool")
		}
	}
	typ := t.getExprTypeName(expr)
	if !typ.IsNil() {
		return t.typeToExpr(typ)
	}
	return ast.NewIdent("any")
}

// isPrimitiveType is an alias for transpiler.IsPrimitiveType for local use.
func isPrimitiveType(name string) bool {
	return transpiler.IsPrimitiveType(name)
}

// isKnownStdType reports whether the bare name means a std type here, so it is
// emitted as std.Name: std exports it, and neither a type parameter of the
// enclosing generic declaration nor a type the package declares shadows it.
func (t *galaASTTransformer) isKnownStdType(name string) bool {
	return registry.IsStdType(name) && !t.activeTypeParams[name] && !t.packageDeclaresType(name)
}

// goChanDir is each channel direction as go/ast spells it.
var goChanDir = [...]ast.ChanDir{
	transpiler.ChanBoth: ast.SEND | ast.RECV,
	transpiler.ChanRecv: ast.RECV,
	transpiler.ChanSend: ast.SEND,
}

// typeToExpr spells typ in the generated Go. A type that is or holds an
// anonymous Go struct type with an unexported field is GALA-E0090: only its
// own package can write it (see anonymousStructTypeMessage). It is raised at
// the last tracked position. Only call it for a type the generated Go will
// contain.
func (t *galaASTTransformer) typeToExpr(typ transpiler.Type) ast.Expr {
	if !typ.IsNil() && transpiler.ContainsHiddenStruct(typ) {
		panic(galaerr.NewCodedSemanticError(galaerr.CodeAnonymousStructType, t.lastLine, t.lastCol,
			t.anonymousStructTypeMessage(typ), anonymousStructTypeHint))
	}
	if named, ok := t.unimportableType(typ); ok {
		kind := "internal"
		if strings.HasPrefix(named.ImportPath, "vendor/") {
			kind = "vendored"
		}
		panic(galaerr.NewCodedSemanticError(galaerr.CodeInternalPackageType, t.lastLine, t.lastCol,
			fmt.Sprintf("type `%s` is in %s package %q, which this package cannot import, and the generated Go would have to write it here", t.diagTypeName(named), kind, named.ImportPath),
			internalPackageTypeHint))
	}
	return t.spellType(typ)
}

// unexportedGoTypeHint is the GALA-E0151 hint.
const unexportedGoTypeHint = "Go code outside the package cannot name it either; ask the library to export the type"

// internalPackageTypeHint is the GALA-E0143 hint: the ways to use the value
// without writing its type.
const internalPackageTypeHint = "pass the value only between Go calls (`val o = lib.New()`, `lib.Use(o)`), where Go infers its type; " +
	"or ask the library to declare the type in a package outside its internal tree"

// unimportableType returns the Go type inside typ, typ itself included, of a
// package this package cannot import by Go's internal-package rule (GALA-E0143).
// It reports none when neither of this package's import paths, by gala.mod
// or by go.mod, is known; a package visible from either counts as importable.
func (t *galaASTTransformer) unimportableType(typ transpiler.Type) (transpiler.NamedType, bool) {
	if typ.IsNil() || t.richAST == nil {
		return transpiler.NamedType{}, false
	}
	var owns []string
	for _, own := range []string{t.richAST.OwnImportPath, t.richAST.OwnGoModImportPath} {
		if own != "" {
			owns = append(owns, own)
		}
	}
	if len(owns) == 0 {
		return transpiler.NamedType{}, false
	}
	var galaPath string
	found := transpiler.FirstType(typ, func(x transpiler.Type) bool {
		nt, isNamed := x.(transpiler.NamedType)
		if !isNamed {
			return false
		}
		path := nt.ImportPath
		if path == "" {
			path = t.galaTypePackagePath(nt)
		}
		if path == "" || slices.ContainsFunc(owns, func(own string) bool { return transpiler.ImportVisible(path, own) }) {
			return false
		}
		if nt.ImportPath == "" {
			if !t.galaTypeLayoutViolates(nt) {
				return false
			}
			galaPath = path
		}
		return true
	})
	named, ok := found.(transpiler.NamedType)
	if ok && named.ImportPath == "" {
		named.ImportPath = galaPath
	}
	return named, ok
}

// galaTypePackagePath is the import path of the GALA package that declares
// nt, a type that carries only its package's name: the one GALA package of
// that name the build loaded (richAST.Packages). It is "" for a type of this
// package and where no GALA package or more than one has the name.
func (t *galaASTTransformer) galaTypePackagePath(nt transpiler.NamedType) string {
	if nt.Package == "" || nt.Package == t.packageName {
		return ""
	}
	return t.galaPackagePath(nt.Package)
}

// galaTypeLayoutViolates confirms by the layout that this file may not
// import the package that declares nt, as GALA-E0041 confirms an import
// (module.DirContainsInternalViolation): a package's import path need not be
// its directory's (a Bazel importpath). It is false where nt's file is not
// known.
func (t *galaASTTransformer) galaTypeLayoutViolates(nt transpiler.NamedType) bool {
	meta := t.getTypeMeta(nt.Package + "." + nt.Name)
	return t.filePath != "" && meta != nil && meta.DefinedIn != "" &&
		module.DirContainsInternalViolation(filepath.Dir(t.filePath), filepath.Dir(meta.DefinedIn))
}

// galaPackagePath is the import path of the one GALA package named name the
// build loaded (richAST.Packages); "" where none or more than one is.
func (t *galaASTTransformer) galaPackagePath(name string) string {
	if t.galaPathByName == nil {
		t.galaPathByName = make(map[string]string, len(t.richAST.Packages))
		for path, pkg := range t.richAST.Packages {
			if _, seen := t.galaPathByName[pkg]; seen {
				path = ""
			}
			t.galaPathByName[pkg] = path
		}
	}
	return t.galaPathByName[name]
}

// spellType is typeToExpr without the anonymous-struct check, which
// typeToExpr has already made for the whole of typ.
func (t *galaASTTransformer) spellType(typ transpiler.Type) ast.Expr {
	if typ.IsNil() {
		return ast.NewIdent("any")
	}
	switch v := typ.(type) {
	case transpiler.BasicType:
		// Check if this is a known std type without package prefix
		if t.isKnownStdType(v.Name) {
			return t.stdIdent(v.Name)
		}
		return ast.NewIdent(v.Name)
	case transpiler.NamedType:
		if v.Package != "" {
			// CRITICAL: Primitive types must never be package-qualified
			// This can happen when type resolution incorrectly adds a package prefix
			// to a primitive type name like "uint32" or "string"
			if isPrimitiveType(v.Name) {
				return ast.NewIdent(v.Name)
			}
			if v.Package == registry.StdPackageName {
				return t.stdIdent(v.Name)
			}
			if t.hiddenOwnType(v) {
				msg, hint := hiddenOwnTypeMessage(v.Name)
				panic(galaerr.NewCodedSemanticError(galaerr.CodeHiddenPackageType, t.lastLine, t.lastCol, msg, hint))
			}
			// A foreign Go package whose *name* collides with the current GALA
			// package (e.g. `io/fs` — package name "fs" — referenced from GALA's
			// own `fs` stdlib package) carries an ImportPath, which
			// resolveTypeQualifier checks before treating the type as local.
			spelled := t.resolveTypeQualifier(v)
			if _, qualified := spelled.(*ast.SelectorExpr); qualified && v.ImportPath != "" && !token.IsExported(v.Name) {
				// Another Go package's unexported type, which Go code outside
				// it cannot write either (GALA-E0151). A GALA package's type
				// carries no import path; GALA's own rules govern it.
				panic(galaerr.NewCodedSemanticError(galaerr.CodeUnexportedGoType, t.lastLine, t.lastCol,
					fmt.Sprintf("type `%s` is not exported by package %q, and the generated Go would have to write it here", t.diagTypeName(v), v.ImportPath),
					unexportedGoTypeHint))
			}
			return spelled
		}
		// Check if this is a known std type without package prefix
		if t.isKnownStdType(v.Name) {
			return t.stdIdent(v.Name)
		}
		return ast.NewIdent(v.Name)
	case transpiler.GenericType:
		// Transparent boundary marker: `Sendable[F]` emits as `F` (see
		// transpiler.UnwrapSendable). Keeps the marker out of generated Go when a
		// type is reconstructed from metadata (e.g. a thunk's expected result).
		if inner, ok := transpiler.UnwrapSendable(v); ok {
			return t.spellType(inner)
		}
		base := t.spellType(v.Base)
		params := make([]ast.Expr, len(v.Params))
		for i, p := range v.Params {
			params[i] = t.spellType(p)
		}
		// std.Tuple covers 2 type args; 3+ type args map to std.Tuple3..Tuple10.
		// Mirrors the rewrite in transformType (source-level) so types
		// reconstructed from transpiler.GenericType values (e.g., from a match
		// subject's inferred type) emit the correct arity-specific name (B2).
		base = t.rewriteStdTupleIdent(base, len(params))
		if len(params) == 1 {
			return &ast.IndexExpr{X: base, Index: params[0]}
		}
		return &ast.IndexListExpr{X: base, Indices: params}
	case transpiler.ArrayType:
		arr := &ast.ArrayType{Elt: t.spellType(v.Elem)}
		if v.Fixed {
			arr.Len = &ast.BasicLit{Kind: token.INT, Value: strconv.FormatInt(v.Len, 10)}
		}
		return arr
	case transpiler.PointerType:
		if v.NonNull {
			return t.ptrStar(t.spellType(v.Elem))
		}
		return &ast.StarExpr{X: t.spellType(v.Elem)}
	case transpiler.MapType:
		return &ast.MapType{Key: t.spellType(v.Key), Value: t.spellType(v.Elem)}
	case transpiler.ChanType:
		elem := t.spellType(v.Elem)
		if e, ok := v.Elem.(transpiler.ChanType); ok && v.Dir == transpiler.ChanBoth && e.Dir == transpiler.ChanRecv {
			elem = &ast.ParenExpr{X: elem} // chan (<-chan T), see transpiler.ChanType
		}
		return &ast.ChanType{Dir: goChanDir[v.Dir], Value: elem}
	case transpiler.InterfaceType:
		methods := &ast.FieldList{}
		for _, m := range v.Methods {
			methods.List = append(methods.List, &ast.Field{
				Names: []*ast.Ident{ast.NewIdent(m.Name)},
				Type:  t.spellType(m.Type),
			})
		}
		return &ast.InterfaceType{Methods: methods}
	case transpiler.StructType:
		// As Go declares it: each field by name (an embedded one by its
		// type alone), its tag kept, since the tag is part of the type. The
		// empty struct is `struct{}`, which the printer would spread over
		// two lines.
		if len(v.Fields) == 0 {
			return ast.NewIdent(emptyStructSpelling)
		}
		fields := &ast.FieldList{}
		for _, f := range v.Fields {
			field := &ast.Field{Type: t.spellType(f.Type)}
			if !f.Embedded {
				field.Names = []*ast.Ident{ast.NewIdent(f.Name)}
			}
			if f.Tag != "" {
				field.Tag = &ast.BasicLit{Kind: token.STRING, Value: goStringLiteral(f.Tag)}
			}
			fields.List = append(fields.List, field)
		}
		return &ast.StructType{Fields: fields}
	case transpiler.FuncType:
		// Params is never nil: go/ast's FuncType.End reads it when there are
		// no results, so a nil list panics the printer on `func()`.
		params := &ast.FieldList{}
		for i, p := range v.Params {
			pt := t.spellType(p)
			if v.IsInout(i) {
				t.markOperand(pt, operandInoutParam)
			}
			if v.IsVariadicParam(i) {
				pt = &ast.Ellipsis{Elt: pt}
			}
			params.List = append(params.List, &ast.Field{Type: pt})
		}
		var results *ast.FieldList
		if len(v.Results) > 0 {
			results = &ast.FieldList{}
			for _, r := range v.Results {
				results.List = append(results.List, &ast.Field{Type: t.spellType(r)})
			}
		}
		return &ast.FuncType{Params: params, Results: results}
	}
	return ast.NewIdent(typ.String())
}

func (t *galaASTTransformer) wrapWithAssertion(expr ast.Expr, targetType ast.Expr) ast.Expr {
	if targetType == nil {
		return expr
	}

	// Don't wrap if target type is 'any'
	if id, ok := targetType.(*ast.Ident); ok && id.Name == "any" {
		return expr
	}

	// If it's a CallExpr to a FuncLit (like match generates), or a Get_ call, we should assert
	if call, ok := expr.(*ast.CallExpr); ok {
		isFuncLit := false
		var funcLit *ast.FuncLit
		if fl, ok := call.Fun.(*ast.FuncLit); ok {
			isFuncLit = true
			funcLit = fl
		}

		isGetter := false
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
			if strings.HasPrefix(sel.Sel.Name, "Get_") {
				isGetter = true
			}
		}

		if isFuncLit {
			// Check if the FuncLit already returns the target type
			// If so, no assertion is needed
			if funcLit.Type.Results != nil && len(funcLit.Type.Results.List) > 0 {
				resultType := funcLit.Type.Results.List[0].Type
				if t.typeExprsEqual(resultType, targetType) {
					return expr
				}
				// If result type is concrete (not 'any'), the IIFE returns a concrete type - no assertion needed
				// Concrete types include: non-any identifiers, generic types (IndexExpr), qualified types (SelectorExpr)
				if !t.isAnyType(resultType) {
					return expr
				}
			}
			return &ast.TypeAssertExpr{
				X:    expr,
				Type: targetType,
			}
		}

		if isGetter {
			return &ast.TypeAssertExpr{
				X:    expr,
				Type: targetType,
			}
		}
	}
	return expr
}

// typeExprsEqual checks if two type expressions represent the same type
func (t *galaASTTransformer) typeExprsEqual(a, b ast.Expr) bool {
	switch aTyped := a.(type) {
	case *ast.Ident:
		if bTyped, ok := b.(*ast.Ident); ok {
			return aTyped.Name == bTyped.Name
		}
	case *ast.SelectorExpr:
		if bTyped, ok := b.(*ast.SelectorExpr); ok {
			return t.typeExprsEqual(aTyped.X, bTyped.X) && aTyped.Sel.Name == bTyped.Sel.Name
		}
	case *ast.IndexExpr:
		if bTyped, ok := b.(*ast.IndexExpr); ok {
			return t.typeExprsEqual(aTyped.X, bTyped.X) && t.typeExprsEqual(aTyped.Index, bTyped.Index)
		}
	case *ast.StarExpr:
		if bTyped, ok := b.(*ast.StarExpr); ok {
			return t.typeExprsEqual(aTyped.X, bTyped.X)
		}
	case *ast.ArrayType:
		if bTyped, ok := b.(*ast.ArrayType); ok {
			if aTyped.Len == nil && bTyped.Len == nil {
				return t.typeExprsEqual(aTyped.Elt, bTyped.Elt)
			}
		}
	}
	return false
}

// isAnyType checks if a type expression represents the 'any' type
func (t *galaASTTransformer) isAnyType(typeExpr ast.Expr) bool {
	if id, ok := typeExpr.(*ast.Ident); ok {
		return id.Name == "any"
	}
	// Generic types (IndexExpr), qualified types (SelectorExpr), etc. are not 'any'
	return false
}

// extractTypeParams is the type parameters the receiver type typ declares
// (`Box[T]`, `*Pair[A, B]`), each with the constraint its type declares for
// it, named as the receiver names the parameters (constrainReceiverTypeParams).
func (t *galaASTTransformer) extractTypeParams(typ ast.Expr) []*ast.Field {
	var args []ast.Expr
	switch e := typ.(type) {
	case *ast.StarExpr:
		// Handle pointer types like *Array[T] - recurse into the base type
		return t.extractTypeParams(e.X)
	case *ast.IndexExpr:
		args = []ast.Expr{e.Index}
	case *ast.IndexListExpr:
		args = e.Indices
	}
	var params []*ast.Field
	for _, arg := range args {
		id, ok := arg.(*ast.Ident)
		if !ok {
			continue
		}
		constraint := ast.Expr(ast.NewIdent("any"))
		if c, ok := t.typeParamConstraints[id.Name]; ok {
			constraint = t.typeToExpr(c)
		}
		params = append(params, &ast.Field{Names: []*ast.Ident{id}, Type: constraint})
	}
	return params
}

// lowerWithMarkers is a type lower lowers, and that type with the boundary
// markers (`Sendable[F]`, `AsyncCallback[F]`) written in the function types it
// holds, which lowering drops from the Go type: a later call of a function of
// that type reads there which parameters are boundaries. A type that is itself
// a marker, or holds one elsewhere, is the type it wraps, as in generated Go.
func (t *galaASTTransformer) lowerWithMarkers(lower func() (ast.Expr, error)) (ast.Expr, transpiler.Type, error) {
	prev := t.droppedMarkers
	t.droppedMarkers = make(map[ast.Expr]string)
	defer func() { t.droppedMarkers = prev }()
	expr, err := lower()
	if err != nil || expr == nil {
		return expr, transpiler.NilType{}, err
	}
	return expr, unmarkValues(t.astTypeToTranspilerType(expr)), nil
}

// unmarkValues is typ without the boundary markers outside a function type.
func unmarkValues(typ transpiler.Type) transpiler.Type {
	if inner, marked := transpiler.UnwrapSendable(typ); marked {
		return unmarkValues(inner)
	}
	switch v := typ.(type) {
	case transpiler.GenericType:
		params := make([]transpiler.Type, len(v.Params))
		for i, p := range v.Params {
			params[i] = unmarkValues(p)
		}
		v.Params = params
		return v
	case transpiler.ArrayType:
		v.Elem = unmarkValues(v.Elem)
		return v
	case transpiler.ChanType:
		v.Elem = unmarkValues(v.Elem)
		return v
	case transpiler.PointerType:
		v.Elem = unmarkValues(v.Elem)
		return v
	case transpiler.MapType:
		v.Key, v.Elem = unmarkValues(v.Key), unmarkValues(v.Elem)
		return v
	case transpiler.StructType, transpiler.InterfaceType:
		return transpiler.MapMembers(v, unmarkValues)
	}
	return typ
}

func (t *galaASTTransformer) astTypeToTranspilerType(expr ast.Expr) transpiler.Type {
	if expr == nil {
		return transpiler.NilType{}
	}
	typ := t.unmarkedAstType(expr)
	if marker, ok := t.droppedMarkers[expr]; ok {
		return transpiler.GenericType{
			Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: marker},
			Params: []transpiler.Type{typ},
		}
	}
	return typ
}

// unmarkedAstType is astTypeToTranspilerType of expr, not nil, without the
// marker lowering dropped around expr itself.
func (t *galaASTTransformer) unmarkedAstType(expr ast.Expr) transpiler.Type {
	switch e := expr.(type) {
	case *ast.Ident:
		if e.Name == emptyStructSpelling {
			return transpiler.StructType{}
		}
		// Resolve in the type namespace first (handles dot imports, std types, etc.)
		if resolved := t.lookupTypeName(e.Name); !resolved.IsNil() {
			return resolved
		}
		// Fall back to simple resolution (for type parameters like T, U, etc.)
		return t.resolveType(e.Name)
	case *ast.SelectorExpr:
		x, ok := e.X.(*ast.Ident)
		if !ok {
			return transpiler.NilType{}
		}
		named := transpiler.NamedType{Package: x.Name, Name: e.Sel.Name}
		// The qualifier is whatever name this file binds the import to; a
		// type names its package by the package's own name, which is how
		// struct and type metadata are keyed. Under `import l "pkg/lib"`
		// the literal `l.Point{...}` is a `lib.Point`.
		if entry, ok := t.importManager.GetByAlias(x.Name); ok && !entry.IsDot && entry.PkgName != "" {
			named.Package = entry.PkgName
		}
		// Preserve the import path so this AST->type round trip stays lossless.
		// Without it a foreign package whose name collides with the current GALA
		// package (io/fs — package "fs" — inside GALA's own `fs`) becomes
		// indistinguishable from a local type, which drops its qualifier at
		// generation (`fs.DirEntry` -> bare `DirEntry`) and blocks method lookup.
		if path, ok := t.importManager.PathForQualifier(x.Name); ok {
			named.ImportPath = path
		}
		return named
	case *ast.IndexExpr:
		base := t.astTypeToTranspilerType(e.X)
		param := t.astTypeToTranspilerType(e.Index)
		return transpiler.GenericType{Base: base, Params: []transpiler.Type{param}}
	case *ast.IndexListExpr:
		base := t.astTypeToTranspilerType(e.X)
		params := make([]transpiler.Type, len(e.Indices))
		for i, idx := range e.Indices {
			params[i] = t.astTypeToTranspilerType(idx)
		}
		return transpiler.GenericType{Base: base, Params: params}
	case *ast.StarExpr:
		return transpiler.PointerType{Elem: t.astTypeToTranspilerType(e.X), NonNull: t.isPtrTypeExpr(e)}
	case *ast.ArrayType:
		arr := transpiler.ArrayType{Elem: t.astTypeToTranspilerType(e.Elt)}
		if e.Len != nil {
			// A fixed-length array as typeToExpr emits it; a length that is
			// not an integer literal has no spelling here.
			lit, ok := e.Len.(*ast.BasicLit)
			if !ok || lit.Kind != token.INT {
				return transpiler.NilType{}
			}
			n, err := strconv.ParseInt(lit.Value, 0, 64)
			if err != nil {
				return transpiler.NilType{}
			}
			arr.Len, arr.Fixed = n, true
		}
		return arr
	case *ast.InterfaceType:
		// An inline interface as typeToExpr emits it: methods only.
		if e.Methods == nil {
			return transpiler.NilType{}
		}
		var it transpiler.InterfaceType
		for _, f := range e.Methods.List {
			ft, ok := t.astTypeToTranspilerType(f.Type).(transpiler.FuncType)
			if !ok || len(f.Names) == 0 {
				return transpiler.NilType{}
			}
			for _, name := range f.Names {
				it.Methods = append(it.Methods, transpiler.InterfaceMethod{Name: name.Name, Type: ft})
			}
		}
		if len(it.Methods) == 0 {
			return transpiler.NilType{}
		}
		return it
	case *ast.StructType:
		// An anonymous struct as typeToExpr emits it, tags kept.
		var st transpiler.StructType
		if e.Fields == nil {
			return st
		}
		for _, f := range e.Fields.List {
			ft := t.astTypeToTranspilerType(f.Type)
			if ft.IsNil() {
				return transpiler.NilType{}
			}
			var tag string
			if f.Tag != nil {
				var err error
				if tag, err = strconv.Unquote(f.Tag.Value); err != nil {
					return transpiler.NilType{}
				}
			}
			if len(f.Names) == 0 {
				st.Fields = append(st.Fields, transpiler.StructField{Name: transpiler.EmbeddedFieldName(ft), Type: ft, Embedded: true, Tag: tag})
				continue
			}
			for _, name := range f.Names {
				st.Fields = append(st.Fields, transpiler.StructField{Name: name.Name, Type: ft, Tag: tag})
			}
		}
		return st
	case *ast.MapType:
		// A Go map is legal in every type position a Go slice is, so it has to
		// round-trip here for the same reasons. Without this case a declared
		// `map[K]V` collapsed to NilType, and anything typed from it — a struct
		// field read, a val annotated with a map type — lost its type silently
		// and only failed further downstream.
		return transpiler.MapType{
			Key:  t.astTypeToTranspilerType(e.Key),
			Elem: t.astTypeToTranspilerType(e.Value),
		}
	case *ast.ChanType:
		dir := transpiler.ChanBoth
		switch e.Dir {
		case ast.RECV:
			dir = transpiler.ChanRecv
		case ast.SEND:
			dir = transpiler.ChanSend
		}
		return transpiler.ChanType{Elem: t.astTypeToTranspilerType(e.Value), Dir: dir}
	case *ast.FuncType:
		// Handle function types like func(S) Option[Tuple[T, S]]
		var params []transpiler.Type
		var results []transpiler.Type
		variadic := false
		if e.Params != nil {
			for _, field := range e.Params.List {
				typ := field.Type
				// A variadic `...T` is recorded element-wise, as a
				// declaration's is.
				if ell, ok := typ.(*ast.Ellipsis); ok {
					typ, variadic = ell.Elt, true
				}
				paramType := t.astTypeToTranspilerType(typ)
				// If there are multiple names, repeat the type for each
				if len(field.Names) > 0 {
					for range field.Names {
						params = append(params, paramType)
					}
				} else {
					params = append(params, paramType)
				}
			}
		}
		if e.Results != nil {
			for _, field := range e.Results.List {
				resultType := t.astTypeToTranspilerType(field.Type)
				if len(field.Names) > 0 {
					for range field.Names {
						results = append(results, resultType)
					}
				} else {
					results = append(results, resultType)
				}
			}
		}
		return transpiler.FuncType{Params: params, Results: results, Inout: t.inoutFuncParams(e.Params), Variadic: variadic}
	}
	return transpiler.NilType{}
}

func (t *galaASTTransformer) getBaseTypeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.ArrayType:
		return "[]" + t.getBaseTypeName(e.Elt)
	case *ast.IndexExpr:
		return t.getBaseTypeName(e.X)
	case *ast.IndexListExpr:
		return t.getBaseTypeName(e.X)
	case *ast.StarExpr:
		return t.getBaseTypeName(e.X)
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			if t.importManager.IsPackage(x.Name) {
				pkgName := x.Name
				if actual, ok := t.importManager.ResolveAlias(pkgName); ok {
					pkgName = actual
				}
				return pkgName + "." + e.Sel.Name
			}
		}
		return e.Sel.Name
	case *ast.FuncType:
		return "func"
	}
	return ""
}

// isTypeBaseExpr reports whether a call-target expression names a type (as
// opposed to a value of that type). It mirrors the isType detection used by the
// Apply-constructor paths: a bare identifier resolves to a known type only when
// it is not shadowed by a local val/var, and a package-qualified selector is a
// type when its head is a known package. Generic instantiations (`Foo[T]`) are
// unwrapped to their base before the check.
func (t *galaASTTransformer) isTypeBaseExpr(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.IndexExpr:
		return t.isTypeBaseExpr(e.X)
	case *ast.IndexListExpr:
		return t.isTypeBaseExpr(e.X)
	case *ast.Ident:
		return !t.isVal(e.Name) && !t.isVar(e.Name) && !t.lookupTypeName(e.Name).IsNil()
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok {
			return t.importManager.IsPackage(id.Name) || id.Name == registry.StdPackageName
		}
	}
	return false
}

func (t *galaASTTransformer) isImmutableType(typ transpiler.Type) bool {
	if typ == nil || typ.IsNil() {
		return false
	}
	isImm := transpiler.IsImmutableType(typ)
	if isImm {
		if gen, ok := typ.(transpiler.GenericType); ok {
			for _, p := range gen.Params {
				if t.isImmutableType(p) {
					t.raiseSemanticError("recursive Immutable wrapping is not allowed")
				}
			}
		}
	}

	return isImm
}

// getExprTypeName is the type of a lowered expression (see
// getExprTypeNameManual), recorded for GALA_TRACE_TYPES=1.
func (t *galaASTTransformer) getExprTypeName(expr ast.Expr) transpiler.Type {
	if expr == nil {
		return transpiler.NilType{}
	}

	res := t.getExprTypeNameManual(expr)
	t.traceType(expr, res, "manual")
	return res
}

func (t *galaASTTransformer) hasTypeParams(typ transpiler.Type) bool {
	return typeNameMatches(typ, t.isActiveTypeParam)
}

// namesOnlyEnclosingTypeParams reports whether every type parameter typ names
// is one of the enclosing declaration, which the generated Go can name: none
// a callee left unbound (mentionsUnboundTypeParam), bare or package-qualified.
func (t *galaASTTransformer) namesOnlyEnclosingTypeParams(typ transpiler.Type) bool {
	if t.mentionsUnboundTypeParam(typ) {
		return false
	}
	// A package-qualified placeholder (`std.T`) is no parameter of the
	// enclosing declaration, which is always bare.
	return !typeNameMatches(typ, func(name string) bool {
		return t.isActiveTypeParam(name) && !t.activeTypeParams[name]
	})
}

// mentionsUnboundTypeParam reports whether typ names a type parameter the code
// being transformed does not bind (see isUnboundTypeParam), a method's own
// type parameter that inference left as its sentinel name included. A type of
// the package's own .go files is a type, whatever its name.
func (t *galaASTTransformer) mentionsUnboundTypeParam(typ transpiler.Type) bool {
	return typeNameMatches(typ, func(name string) bool {
		_, bare := splitPackageQualifier(name)
		if strings.HasPrefix(bare, freshMethodTypeParamPrefix) {
			return true
		}
		return bare == name && !t.isOwnGoType(name) && t.isUnboundTypeParam(name)
	})
}

// typeNameMatches reports whether typ, or any type inside it, is a name
// (qualified as written: `testing.B` is Go's type, not a parameter B) for
// which match holds.
func typeNameMatches(typ transpiler.Type, match func(string) bool) bool {
	if typ == nil || typ.IsNil() {
		return false
	}
	switch v := typ.(type) {
	case transpiler.BasicType:
		return match(v.Name)
	case transpiler.NamedType:
		if v.Package != "" {
			return match(v.Package + "." + v.Name)
		}
		return match(v.Name)
	case transpiler.GenericType:
		for _, p := range v.Params {
			if typeNameMatches(p, match) {
				return true
			}
		}
		return typeNameMatches(v.Base, match)
	case transpiler.ArrayType:
		return typeNameMatches(v.Elem, match)
	case transpiler.PointerType:
		return typeNameMatches(v.Elem, match)
	case transpiler.MapType:
		return typeNameMatches(v.Key, match) || typeNameMatches(v.Elem, match)
	case transpiler.ChanType:
		return typeNameMatches(v.Elem, match)
	case transpiler.StructType, transpiler.InterfaceType:
		for _, f := range transpiler.MemberTypes(v) {
			if typeNameMatches(f, match) {
				return true
			}
		}
	case transpiler.FuncType:
		for _, p := range v.Params {
			if typeNameMatches(p, match) {
				return true
			}
		}
		for _, r := range v.Results {
			if typeNameMatches(r, match) {
				return true
			}
		}
		return false
	}
	return false
}

// inferRangeTypes returns the key and value types a range statement over a
// value of type exprType binds, as Go types them:
//   - a slice or array: an int key and the element
//   - a map: its key and element
//   - a string: an int key and a rune
//   - a channel: the element (one variable)
//   - an integer type, predeclared or defined in Go (time.Duration) or GALA
//     (`opaque type Millis int64`), or a type parameter whose constraint
//     has an integer core type: that type (one variable)
//   - a `func(yield func(K, V) bool)`, such as iter.Seq[V] or
//     iter.Seq2[K, V]: the yield function's parameters
//
// A Go alias or defined type (url.Values, http.Header, iter.Seq2[K, V]) is
// ranged over as its underlying type, except that a defined integer type
// binds the loop variable to itself.
func (t *galaASTTransformer) inferRangeTypes(exprType transpiler.Type) (keyType transpiler.Type, valueType transpiler.Type) {
	if exprType.IsNil() {
		return transpiler.NilType{}, transpiler.NilType{}
	}
	under, defined := t.goUnderlying(exprType)

	switch v := under.(type) {
	case transpiler.ArrayType:
		return transpiler.BasicType{Name: "int"}, v.Elem
	case transpiler.MapType:
		return v.Key, v.Elem
	case transpiler.ChanType:
		// `for v := range ch` binds the one variable to each received value.
		return v.Elem, transpiler.NilType{}
	case transpiler.BasicType:
		if v.Name == "string" {
			return transpiler.BasicType{Name: "int"}, transpiler.BasicType{Name: "rune"}
		}
		if isIntegerName(v.Name) {
			// `for i := range n` binds i to n's type, a Go defined integer
			// type (time.Duration) included (#1317).
			if defined {
				named, _ := t.unaliasedType(exprType, nil) // os.FileMode is fs.FileMode
				return named, transpiler.NilType{}
			}
			if v.Name == "rune" {
				// Go binds i to rune; int32 is the same type, and keeps
				// `s"$i"` printing numbers (%d), not characters (%c).
				return transpiler.BasicType{Name: "int32"}, transpiler.NilType{}
			}
			return v, transpiler.NilType{}
		}
	case transpiler.FuncType:
		if key, value, ok := rangeFuncYieldTypes(v); ok {
			return key, value
		}
	}
	// An opaque type over an integer type (`opaque type Millis int64`, a Go
	// defined type) binds i to itself too; one over string ranges as a string.
	if _, _, via := t.resolveScalar(exprType); via != nil {
		switch _, kind, _ := t.resolveScalar(t.underlyingType(via)); kind {
		case scalarInt, scalarUint:
			return exprType, transpiler.NilType{}
		case scalarString:
			return transpiler.BasicType{Name: "int"}, transpiler.BasicType{Name: "rune"}
		}
	}
	// A type parameter whose constraint has an integer core type (a Go
	// `interface{ ~int64 }`) binds i to itself (#1378); one with no core
	// type is GALA-E0142 before this runs.
	// Sendable[T] and Immutable[T] range as T.
	if param := unwrapValueMarkers(exprType); param != nil {
		if _, c, ok := t.constrainedTypeParam(param); ok {
			core, _ := t.coreTypeOfConstraint(c)
			if basic, isBasic := core.(transpiler.BasicType); isBasic && isIntegerName(basic.Name) {
				return param, transpiler.NilType{}
			}
		}
	}

	// Default: int key, unknown value
	return transpiler.BasicType{Name: "int"}, transpiler.NilType{}
}

// isIntegerName reports whether name is a predeclared integer type.
func isIntegerName(name string) bool {
	k := scalarKindOfPrimitive(name)
	return k == scalarInt || k == scalarUint
}

// rangeFuncYieldTypes is the key and value types a range-over-func loop binds
// for f, a `func(yield func() bool)`, `func(yield func(V) bool)` or
// `func(yield func(K, V) bool)`: the yield function's parameters, NilType for
// each it does not have. False when f is no such function.
func rangeFuncYieldTypes(f transpiler.FuncType) (key, value transpiler.Type, ok bool) {
	if len(f.Params) != 1 || len(f.Results) != 0 {
		return nil, nil, false
	}
	yield, isFunc := f.Params[0].(transpiler.FuncType)
	if !isFunc || len(yield.Params) > 2 || len(yield.Results) != 1 {
		return nil, nil, false
	}
	if b, isBasic := yield.Results[0].(transpiler.BasicType); !isBasic || b.Name != "bool" {
		return nil, nil, false
	}
	key, value = transpiler.NilType{}, transpiler.NilType{}
	if len(yield.Params) >= 1 {
		key = yield.Params[0]
	}
	if len(yield.Params) == 2 {
		value = yield.Params[1]
	}
	return key, value, true
}

// Type inference functions moved to type_inference.go
