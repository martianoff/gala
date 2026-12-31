package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
	"slices"
	"strings"
)

// lowerDeclaration lowers s, a statement that is a declaration, other than a
// `use` (see lowerStatement).
func (t *galaASTTransformer) lowerDeclaration(s stmtSrc) (ast.Decl, ast.Stmt, error) {
	switch s.kind {
	case stmtVal:
		decl, err := t.lowerValDecl(s.binding(t))
		return decl, nil, err
	case stmtVar:
		decl, err := t.lowerVarDecl(s.binding(t))
		return decl, nil, err
	case stmtFunc:
		// lowerDeclaration only sees statements inside a body; top-level
		// functions arrive through transformTopLevelDeclarationNative.
		return nil, nil, nestedFunctionError(s.nestedFunc(t))
	case stmtType:
		decl, err := t.lowerLocalTypeDecl(s.typeDecl(t))
		return decl, nil, err
	case stmtImport:
		decl, _ := t.lowerImportDecl(s.importSpecs())
		return decl, nil, nil // a local import is no written import of the file's
	case stmtIf:
		stmt, err := t.lowerIfStatement(s.ifStmt(), tailDiscarded, slot{})
		return nil, stmt, err
	case stmtFor:
		stmt, err := t.lowerForStatement(s.forStmt())
		if err == nil {
			t.markUserLoop(stmt)
		}
		return nil, stmt, err
	case stmtSimple:
		stmt, err := t.lowerSimpleStatement(s.simpleS, false)
		return nil, stmt, err
	// walkBlock rejects an `also` and hands a `bind` to the block's end before
	// any statement reaches here; these cases keep a new caller from lowering
	// either one to nothing.
	case stmtAlso:
		return nil, nil, t.semanticErrorAtNode(s.kid, "`also` must directly follow a `bind` or `also`")
	case stmtBind:
		return nil, nil, t.semanticErrorAtNode(s.kid, "`bind` is not supported here")
	}
	return nil, nil, nil
}

// embedDecl is an embed declaration as lowerEmbedDecl reads it, from its node
// (readEmbedDeclNative): its name, its type as written ("" when it has none)
// and its patterns, quoted as written.
type embedDecl struct {
	name, typeName string
	patterns       []string
}

// lowerEmbedDecl lowers `embed val name Type = "pattern"`.
// For string embeds, generates: var name string (with //go:embed via post-processing)
// For EmbeddedFS embeds, generates: var _embed_name embed.FS; var name = std.NewEmbeddedFS(_embed_name)
func (t *galaASTTransformer) lowerEmbedDecl(d embedDecl) ([]ast.Decl, error) {
	varName := d.name

	// Determine type
	typeName := d.typeName

	// Extract patterns for type inference (same logic as analyzer)
	if typeName == "" {
		hasGlob := false
		for _, s := range d.patterns {
			p := strings.Trim(s, "\"")
			if strings.ContainsAny(p, "*?") || len(d.patterns) > 1 {
				hasGlob = true
				break
			}
		}
		if hasGlob {
			typeName = transpiler.TypeEmbeddedFS
		} else {
			typeName = "string"
		}
	}

	t.needsEmbedImport = true

	var decls []ast.Decl

	switch typeName {
	case transpiler.TypeEmbeddedFS, "std.EmbeddedFS":
		// Generate: var _embed_<name> embed.FS, under a name no binding of
		// the source has.
		embedGoVar := t.generatedName("_embed_" + varName)
		t.setEmbedGoVar(varName, embedGoVar)
		embedVarDecl := &ast.GenDecl{
			Tok: token.VAR,
			Specs: []ast.Spec{
				&ast.ValueSpec{
					Names: []*ast.Ident{ast.NewIdent(embedGoVar)},
					Type: &ast.SelectorExpr{
						X:   ast.NewIdent("embed"),
						Sel: ast.NewIdent("FS"),
					},
				},
			},
		}
		decls = append(decls, embedVarDecl)

		// Generate: var <name> = std.NewEmbeddedFS(_embed_<name>)
		t.needsStdImport = true
		wrapperDecl := &ast.GenDecl{
			Tok: token.VAR,
			Specs: []ast.Spec{
				&ast.ValueSpec{
					Names: []*ast.Ident{ast.NewIdent(varName)},
					Values: []ast.Expr{
						&ast.CallExpr{
							Fun:  t.stdIdent(transpiler.FuncNewEmbeddedFS),
							Args: []ast.Expr{ast.NewIdent(embedGoVar)},
						},
					},
				},
			},
		}
		decls = append(decls, wrapperDecl)

		// Register as var (no Immutable wrapping — EmbeddedFS is inherently immutable)
		t.addVar(varName, embedValType(typeName))

	default:
		// string or other simple type — generate: var <name> <type>
		typeExpr := ast.NewIdent(typeName)
		varDecl := &ast.GenDecl{
			Tok: token.VAR,
			Specs: []ast.Spec{
				&ast.ValueSpec{
					Names: []*ast.Ident{ast.NewIdent(varName)},
					Type:  typeExpr,
				},
			},
		}
		decls = append(decls, varDecl)
		// renameShadowingTopLevel renames a var named like a Go builtin.
		t.setEmbedGoVar(varName, localGoName(varName))

		// Register as var (no Immutable wrapping — //go:embed populates this directly)
		t.addVar(varName, embedValType(typeName))
	}

	return decls, nil
}

// embedValType is the type of an `embed val` whose directive resolves its
// type to typeName: EmbeddedFS, or a basic type such as string.
func embedValType(typeName string) transpiler.Type {
	if typeName == transpiler.TypeEmbeddedFS || typeName == "std.EmbeddedFS" {
		return transpiler.NamedType{Package: "std", Name: transpiler.TypeEmbeddedFS}
	}
	return transpiler.BasicType{Name: typeName}
}

// setEmbedGoVar records goVar as the Go var the `//go:embed` directive of
// `embed val varName` goes on (see transpiler.EmbedDirective.GoVar): the
// lowering names it, as it names every generated or renamed declaration. The
// directives are copied first, so a copy of the RichAST sharing them is not
// changed.
func (t *galaASTTransformer) setEmbedGoVar(varName, goVar string) {
	if t.richAST == nil {
		return
	}
	dirs := slices.Clone(t.richAST.EmbedDirectives)
	for i := range dirs {
		if dirs[i].VarName == varName {
			dirs[i].GoVar = goVar
		}
	}
	t.richAST.EmbedDirectives = dirs
}

// declName is a name a declaration binds, and where it is written.
type declName struct {
	text string
	at   srcNode
}

// bindingDecl is a val or var declaration as its lowering (lowerValDecl,
// lowerVarDecl, lowerTupleDestructure) reads it, from its node
// (readBindingDeclNative).
type bindingDecl struct {
	at       srcNode
	topLevel bool // a package-level declaration, not one in a body
	// names are the names the identifier list binds, or the tuple
	// pattern's; tuple is the pattern's range when there is one.
	names []declName
	tuple srcNode
	// typ is the type annotation, no type when there is none, and exprs the
	// initializer list, no list when there is none.
	typ   typeSrc
	exprs exprListSrc
	// blankForm and blankHint are GALA-E0060's form and hint, set only for a
	// declaration whose names are a lone `_` and that has an initializer
	// (see checkBlankDeclaration).
	blankForm, blankHint string
}

// lowerValDecl lowers a val declaration.
func (t *galaASTTransformer) lowerValDecl(d bindingDecl) (ast.Decl, error) {
	// Handle tuple pattern: val (a, b) = tuple
	if d.tuple.ok() {
		return t.lowerTupleDestructure(d, false)
	}

	namesCtx := d.names
	if err := checkBlankDeclaration(d); err != nil {
		return nil, err
	}
	for _, id := range namesCtx {
		if err := t.checkReservedName(id.text, id.at); err != nil {
			return nil, err
		}
	}

	// An explicit type annotation (`val c Cmd[int] = NoCmd()`, `val f func(int) int
	// = (x) => x + 1`) is the initializer's expected type (see lowerAgainst).
	var declaredType transpiler.Type
	if d.typ.ok() && len(namesCtx) == 1 {
		if typeExpr, terr := t.lowerType(d.typ); terr == nil {
			declaredType = t.astTypeToTranspilerType(typeExpr)
		}
	}

	rhsExprs, err := t.lowerDeclarationInitializers(t.exprsOf(d.exprs), len(namesCtx), writtenSlot(declaredType))
	if err != nil {
		return nil, err
	}

	isMultiReturnFromSingleExpr := len(rhsExprs) == 1 && len(namesCtx) > 1
	if len(rhsExprs) != len(namesCtx) {
		if isMultiReturnFromSingleExpr {
			// multi-value from a single expression (e.g. function call)
		} else {
			return nil, t.semanticErrorIn(d.at.rng(), "assignment mismatch")
		}
	}

	// The annotation, if any, as a Go type (see valDeclaredType) and as a
	// GALA type; a val never boxes a value twice.
	var declType ast.Expr
	var annotType transpiler.Type
	if d.typ.ok() {
		if declType, err = t.lowerType(d.typ); err != nil {
			return nil, err
		}
		annotType = t.astTypeToTranspilerType(declType)
		if t.isImmutableType(annotType) {
			return nil, t.semanticErrorIn(d.at.rng(), "recursive Immutable wrapping is not allowed")
		}
	}
	if err := t.checkConstInits(rhsExprs, d.exprs, annotType); err != nil {
		return nil, err
	}

	// Handle multi-return from a single expression: val data, err = io.ReadAll(r.Body)
	// In a function the names take the call's results directly:
	//   var data, err = io.ReadAll(r.Body)
	//
	// At package level each name is boxed, so the results are captured in
	// temps first, named __val_data_0, __val_data_1 (see packageTempAnchor):
	//   var (
	//       __val_data_0, __val_data_1 = io.ReadAll(r.Body)
	//       data = NewImmutable(__val_data_0)
	//       err  = NewImmutable(__val_data_1)
	//   )
	// Without a type annotation, a `_` name takes its value into `_` and binds
	// nothing; with one, it still goes through a temp so its value is checked
	// against the annotation.
	if isMultiReturnFromSingleExpr {
		// A Go call converted to one GALA value is read back as the call itself.
		callValue := t.rawGoCall(t.unwrapImmutable(rhsExprs[0]))

		// Infer each binding's type from the call's multi-return signature when
		// no explicit annotation is given, so e.g. `val entries, err =
		// os.ReadDir(p)` types `entries` as its `[]os.DirEntry` return (enabling
		// `.Size()` and other receiver-typed inference) instead of NilType.
		//
		// The returns are instantiated at the call site: a generic callee's
		// declared returns still name its own type parameters, and binding one
		// of those to a name defers the failure to wherever the name is next
		// used in a position that needs a concrete type.
		var callReturns []transpiler.Type
		if annotType == nil {
			callReturns = t.multiValueTypes(callValue)
		}
		bind := func(i int, name string) {
			typeName := annotType
			if typeName == nil {
				typeName = transpiler.NilType{}
				if i < len(callReturns) && callReturns[i] != nil {
					typeName = callReturns[i]
				}
			}
			if qName := t.lookupTypeName(typeName.String()); !qName.IsNil() {
				typeName = qName
			}
			t.addDeclaredVal(name, typeName)
			if annotType != nil && t.certainType(annotType) {
				t.markWrittenType(name)
			}
		}

		if !t.valsAreBoxed() {
			names := make([]*ast.Ident, len(namesCtx))
			for i, id := range namesCtx {
				if name := id.text; name != "_" {
					bind(i, name)
				}
				names[i] = t.declaredName(d, "val", id)
			}
			return &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{
				&ast.ValueSpec{Names: names, Type: declType, Values: []ast.Expr{callValue}},
			}}, nil
		}

		anchor := packageTempAnchor(d.topLevel, namesCtx)
		tempNames := make([]string, len(namesCtx))
		tempIdents := make([]*ast.Ident, len(namesCtx))
		for i, id := range namesCtx {
			switch {
			case declType == nil && id.text == "_":
				tempNames[i] = "_"
			case anchor != "":
				tempNames[i] = t.generatedName(fmt.Sprintf("__val_%s_%d", anchor, i))
			default:
				tempNames[i] = t.nextTempVar()
			}
			tempIdents[i] = ast.NewIdent(tempNames[i])
		}
		specs := []ast.Spec{&ast.ValueSpec{Names: tempIdents, Values: []ast.Expr{callValue}}}
		for i, id := range namesCtx {
			if tempNames[i] == "_" {
				continue
			}
			name := id.text
			bind(i, name)
			specs = append(specs, &ast.ValueSpec{
				Names:  []*ast.Ident{ast.NewIdent(name)},
				Type:   t.valDeclaredType(declType),
				Values: []ast.Expr{t.valInitializer(declType, ast.NewIdent(tempNames[i]))},
			})
		}
		return &ast.GenDecl{Tok: token.VAR, Specs: specs}, nil
	}

	inits := t.newDeclInits(rhsExprs, len(namesCtx), annotType != nil)
	var idents []*ast.Ident
	var wrappedValues []ast.Expr
	for i, id := range namesCtx {
		name := id.text
		var typeName transpiler.Type = transpiler.NilType{}
		if annotType != nil {
			typeName = annotType
		} else if inits.exprs != nil {
			typeName = t.initType(inits, i)
			if t.isImmutableType(typeName) {
				if gen, ok := typeName.(transpiler.GenericType); ok && len(gen.Params) > 0 {
					typeName = gen.Params[0]
				}
			}
		}

		if qName := t.lookupTypeName(typeName.String()); !qName.IsNil() {
			typeName = qName
		}

		init := initializerOf(t.exprsOf(d.exprs), i, len(namesCtx))
		certain := t.certainBinding(annotType, init, typeName, inits, i) ||
			t.packageValCertain(name, typeName)
		captured := t.closureVarIn(typeName, init)
		t.addDeclaredVal(name, typeName)
		t.recordClosureVar(name, captured)
		if certain {
			t.markCertainType(name)
		}
		if t.writesInitType(annotType, init) || annotType == nil && i < len(rhsExprs) && isLiteralExpr(rhsExprs[i]) {
			t.markWrittenType(name)
		}
		idents = append(idents, t.declaredName(d, "val", id))

		var val ast.Expr
		switch {
		case i < len(rhsExprs):
			val = t.unwrapImmutable(rhsExprs[i])
		default:
			val = &ast.IndexExpr{X: t.unwrapImmutable(rhsExprs[0]), Index: &ast.BasicLit{Kind: token.INT, Value: fmt.Sprintf("%d", i)}}
		}

		t.bindGoResult(name, val)

		if t.isNoneCall(val) && !d.typ.ok() {
			return nil, t.semanticErrorIn(d.at.rng(), "variable assigned to None() must have an explicit type")
		}

		wrappedValues = append(wrappedValues, t.valInitializer(declType, val))
	}

	return &ast.GenDecl{
		Tok:   token.VAR,
		Specs: []ast.Spec{&ast.ValueSpec{Names: idents, Type: t.valDeclaredType(declType), Values: wrappedValues}},
	}, nil
}

// valInitializer is the initializer of a val declared here with the declared
// type declType (nil when inferred): value itself for a local val, else
// `std.NewImmutable[declType](value)` (see valsAreBoxed).
func (t *galaASTTransformer) valInitializer(declType, value ast.Expr) ast.Expr {
	if !t.valsAreBoxed() {
		return value
	}
	var fun ast.Expr = t.stdIdent(transpiler.FuncNewImmutable)
	if declType != nil {
		fun = &ast.IndexExpr{X: fun, Index: declType}
	}
	return &ast.CallExpr{Fun: fun, Args: []ast.Expr{value}}
}

// valDeclaredType is the Go type of a val declared here with the declared
// type declType: nil when inferred, declType for a local val, else
// `std.Immutable[declType]`.
func (t *galaASTTransformer) valDeclaredType(declType ast.Expr) ast.Expr {
	if declType == nil || !t.valsAreBoxed() {
		return declType
	}
	return &ast.IndexExpr{X: t.stdIdent(transpiler.TypeImmutable), Index: declType}
}

// lowerTupleDestructure lowers tuple destructuring, `val (a, b) = tuple`
// or `var (a, b) = tuple` (mutable). It generates:
//
//	var (
//	    __tuple_N = tuple
//	    a = __tuple_N.V1.Get()  // the field's value, a plain Go variable
//	    b = __tuple_N.V2.Get()
//	)
//
// At package level a val is boxed, so it takes the field, already an
// Immutable[T], as it is: `a = __tuple_N.V1`.
//
// The grammar lets the declaration carry a type annotation and, for var, omit
// the initializer; neither has a meaning here (GALA-E0056).
func (t *galaASTTransformer) lowerTupleDestructure(d bindingDecl, mutable bool) (ast.Decl, error) {
	t.noteNativeShape(d.tuple, "tuple")
	tupleAt, list := d.tuple, d.exprs
	namesCtx := d.names
	for _, id := range namesCtx {
		if err := t.checkReservedName(id.text, id.at); err != nil {
			return nil, err
		}
	}
	keyword := "val"
	if mutable {
		keyword = "var"
	}
	if d.typ.ok() {
		// The grammar ignores newlines, so in `var (a, b)` followed by
		// `Println(a)` on the next line `Println` parses as a type: the
		// declaration as written has no initializer. A val always has one, so
		// its type is an annotation wherever it is.
		if !mutable || d.typ.at().rng().line == tupleAt.rng().stopLine {
			hint := "remove the type; each name takes its type from the tuple"
			if !list.ok() {
				// `var (a, b) int`: several variables of one type.
				hint = fmt.Sprintf("to declare several variables of one type, drop the parentheses: `%s a, b T`", keyword)
			}
			return nil, malformedTupleDestructure(d.typ.at(), d.typ.at(),
				fmt.Sprintf("a tuple destructuring `%s (...)` takes no type annotation", keyword), hint)
		}
		list = exprListSrc{}
	}
	if !list.ok() {
		return nil, malformedTupleDestructure(d.at, tupleAt,
			fmt.Sprintf("a tuple destructuring `%s (...)` needs an initializer", keyword),
			"add the tuple to split: `= pair`; a variable with no value declares its own type instead, as in `var a int`")
	}
	exprs := t.exprsOf(list)
	if len(exprs) != 1 {
		return nil, malformedTupleDestructure(d.at, list.at(),
			"tuple destructuring requires exactly one expression on the right side",
			fmt.Sprintf("destructure one tuple; to bind several values, write them as one: `%s (a, b) = (x, y)`", keyword))
	}

	// The tuple is one value: a match or if-expression with a `return` in an
	// arm is lowered as statements, as for a single name (see
	// hoisted_value.go).
	rhsExprs, err := t.lowerDeclarationInitializers(exprs, 1, slot{})
	if err != nil {
		return nil, err
	}
	if err := t.checkGoResultTupleDestructure(rhsExprs[0], keyword, list.at()); err != nil {
		return nil, err
	}

	// Get the type of the tuple for type inference
	// Get the type of the tuple the temp holds: the initializer's, with a val's
	// Immutable wrapper removed as unwrapImmutable removes it from the value.
	tupleType := t.getExprTypeName(rhsExprs[0])
	if gen, ok := tupleType.(transpiler.GenericType); ok && t.isImmutableType(tupleType) && len(gen.Params) > 0 {
		tupleType = gen.Params[0]
	}
	tupleGenericType, isGeneric := tupleType.(transpiler.GenericType)
	if isGeneric && t.isTupleTypeName(tupleGenericType.Base.String()) && len(tupleGenericType.Params) != len(namesCtx) {
		noun, hint := "names", "remove the extra names"
		if len(namesCtx) == 1 {
			noun = "name"
		}
		if len(namesCtx) < len(tupleGenericType.Params) {
			hint = "bind one name per component; write `_` for a component you do not need"
		}
		return nil, malformedTupleDestructure(tupleAt, tupleAt,
			fmt.Sprintf("`%s (...)` binds %d %s, but the tuple has %d components", keyword, len(namesCtx), noun, len(tupleGenericType.Params)),
			hint)
	}

	tempName := t.tupleTempName(d.topLevel, namesCtx)

	// First spec: temp variable holding the tuple
	tempSpec := &ast.ValueSpec{
		Names:  []*ast.Ident{ast.NewIdent(tempName)},
		Values: []ast.Expr{t.unwrapImmutable(rhsExprs[0])},
	}

	specs := []ast.Spec{tempSpec}

	componentTypeOf := func(i int) transpiler.Type {
		if !isGeneric || i >= len(tupleGenericType.Params) {
			return transpiler.NilType{}
		}
		typ := tupleGenericType.Params[i]
		if gen, ok := typ.(transpiler.GenericType); ok && len(gen.Params) > 0 && t.isImmutableType(typ) {
			return gen.Params[0]
		}
		return typ
	}

	// What each function of a tuple literal captures, read before any name is
	// bound: `val (g, h) = (h, g)`.
	captured := make([]string, len(namesCtx))
	if components := tupleComponents(exprs[0]); len(components) == len(namesCtx) {
		for i, component := range components {
			captured[i] = t.closureVarIn(componentTypeOf(i), component)
		}
	}

	// Create specs for each destructured variable; a `_` component needs none.
	for i, id := range namesCtx {
		name := id.text
		if name == "_" {
			continue
		}

		componentType := componentTypeOf(i)

		// Access tuple field: __tuple_N.V1, __tuple_N.V2, etc.
		// Tuple fields are already Immutable[T], so a boxed (package-level)
		// val takes the field as it is, and a local val or a var its value.
		var value ast.Expr = &ast.SelectorExpr{
			X:   ast.NewIdent(tempName),
			Sel: ast.NewIdent(fmt.Sprintf("V%d", i+1)),
		}
		if mutable {
			// As lowerVarDecl registers a var's type.
			if qName := t.lookupTypeName(componentType.String()); !qName.IsNil() {
				componentType = qName
			}
			t.addVar(name, componentType)
			t.markMutable(name)
		} else {
			t.addDeclaredVal(name, componentType)
		}
		t.recordClosureVar(name, captured[i])
		if mutable || !t.valsAreBoxed() {
			value = &ast.CallExpr{Fun: &ast.SelectorExpr{X: value, Sel: ast.NewIdent(transpiler.MethodGet)}}
		}

		spec := &ast.ValueSpec{
			Names:  []*ast.Ident{t.declaredName(d, keyword, id)},
			Values: []ast.Expr{value},
		}

		specs = append(specs, spec)
	}

	return &ast.GenDecl{
		Tok:   token.VAR,
		Specs: specs,
	}, nil
}

// packageTempAnchor is what a package-level declaration's temps are named
// after: the first name other than `_` it binds. Every file of a package
// shares one Go scope and each file's temp counter starts over, so a counter
// would name the same temp in two files; the bound name is declared once per
// package. It is "" inside a body (topLevel false), where a temp is
// function-local and the file-wide counter cannot clash, and when the
// declaration binds only `_`.
func packageTempAnchor(topLevel bool, names []declName) string {
	if !topLevel {
		return ""
	}
	return firstBoundName(names)
}

// firstBoundName is the first of names other than `_`, or "" if none is.
func firstBoundName(names []declName) string {
	for _, id := range names {
		if id.text != "_" {
			return id.text
		}
	}
	return ""
}

// tupleTempName names the temp that holds a destructured tuple: `_` when the
// declaration binds only `_`, as it then needs no temp.
func (t *galaASTTransformer) tupleTempName(topLevel bool, names []declName) string {
	if firstBoundName(names) == "" {
		return "_"
	}
	if anchor := packageTempAnchor(topLevel, names); anchor != "" {
		return t.generatedName("__tuple_" + anchor)
	}
	return t.freshTempName("__tuple_", &t.tempVarCount)
}

// checkBlankDeclaration rejects `val _ = expr` and `var _ = expr`, typed or
// not, with GALA-E0060: a declaration whose only name is `_` binds nothing, so
// the expression belongs on its own as a statement. A `_` among several names
// is left alone, and so is `var _ T` with no initializer. The reader sets
// d.blankForm exactly for the declarations this rejects.
func checkBlankDeclaration(d bindingDecl) error {
	if d.blankForm == "" {
		return nil
	}
	return loneBlankError(d.at, d.names, d.blankForm, d.blankHint)
}

// blankDeclarationForm is how GALA-E0060 spells a lone-blank declaration of
// keyword with the type annotation typ (no type when none).
func blankDeclarationForm(keyword string, typ typeSrc) string {
	if typ.ok() {
		return keyword + " _ " + typ.text() + " = ..."
	}
	return keyword + " _ = ..."
}

// isLoneBlank reports whether names is exactly `_`.
func isLoneBlank(names []declName) bool {
	return len(names) == 1 && names[0].text == "_"
}

// loneBlankError is GALA-E0060 for the declaration at at, of form, whose
// names are a lone `_`, or nil when they are not.
func loneBlankError(at srcNode, names []declName, form, hint string) error {
	if !isLoneBlank(names) {
		return nil
	}
	return spanErrorAt(galaerr.CodeBlankValDeclaration, at.rng(), names[0].at.rng(), fmt.Sprintf("`%s` binds nothing", form), hint)
}

// GALA-E0060's hints, by where the declaration sits
// (nativeBlankDeclarationHint): a package-level declaration has no statement
// to become, and only in a lambda can a bare call returning an `error` be
// refused (when the lambda has no result).
const (
	topLevelBlankHint = "to run it for its effect, call it from `func init()`; if the value matters, bind it to a name and use it"
	lambdaBlankHint   = "write the expression as a bare statement; in a lambda with no result, a call that returns only an `error` becomes `FromError(call())`; if the value matters, bind it to a name and use it"
	bodyBlankHint     = "write the expression as a bare statement; if the value matters, bind it to a name and use it"
)

// malformedTupleDestructure is the GALA-E0056 diagnostic.
func malformedTupleDestructure(from, to srcNode, msg, hint string) error {
	return spanErrorAt(galaerr.CodeMalformedTupleDestructure, from.rng(), to.rng(), msg, hint)
}

// srcRange is where a node of the source sits, as diagnostics read it: its
// first token's line and column, and its last token's line and the column
// just past that token, in code points as columns count (nativeRange).
type srcRange struct {
	line, col, stopLine, stopEnd int
}

// srcNode is a node of the native tree, as a diagnostic locates it. The
// readers keep the node and the range is read only when a diagnostic needs
// it, so a declaration that lowers cleanly pays nothing for it.
type srcNode struct {
	node native.GalaNodeRef
}

// ok reports whether n is a node, not the zero srcNode.
func (n srcNode) ok() bool { return n.node.Ok() }

// rng is n's range.
func (n srcNode) rng() srcRange { return nativeRange(n.node) }

// start is the line and column of n's first token, rng's start without
// its stop, for the clean paths that pass a position on.
func (n srcNode) start() (line, col int) {
	s := n.node.Start()
	return int(s.Line), int(s.Column)
}

// spanErrorAt is a coded diagnostic underlining from the start of from to
// the end of to when both are on one line.
func spanErrorAt(code galaerr.ErrorCode, from, to srcRange, msg, hint string) error {
	err := galaerr.NewCodedSemanticError(code, from.line, from.col, msg, hint)
	if to.stopLine == from.line {
		err = err.WithSpan(to.stopEnd)
	}
	return err
}

// immutableVarError is GALA-E0150 for a var, or a var field (what), named
// name and written typ, which lowers to written: an Immutable[T] or an alias
// of it. A var can change and an Immutable[T] cannot, so immutability is
// spelled with `val`. nil for any other type, and for none (written nil).
func (t *galaASTTransformer) immutableVarError(written transpiler.Type, typ typeSrc, what, name string) error {
	if written == nil {
		return nil
	}
	elemType, ok := t.immutableElemType(t.followAliasChain(written))
	if !ok {
		return nil
	}
	elem := displayType(elemType)
	r := typ.at().rng()
	msg := fmt.Sprintf("%s %s cannot be written %s: a var can change, and an Immutable[%s] cannot", what, name, oneLine(typ.sourceText()), elem)
	keep := "it `val " // a field is immutable without a keyword
	if what != "var" {
		keep = "the field `"
	}
	return spanErrorAt(galaerr.CodeImmutableVar, r, r, msg,
		fmt.Sprintf("declare %[1]s%[2]s %[3]s`, or `var %[2]s %[3]s` to change it", keep, name, elem))
}

// lowerVarDecl lowers a var declaration.
func (t *galaASTTransformer) lowerVarDecl(d bindingDecl) (ast.Decl, error) {
	// Handle tuple pattern: var (a, b) = tuple
	if d.tuple.ok() {
		return t.lowerTupleDestructure(d, true)
	}
	namesCtx := d.names
	if err := checkBlankDeclaration(d); err != nil {
		return nil, err
	}
	for _, id := range namesCtx {
		if err := t.checkReservedName(id.text, id.at); err != nil {
			return nil, err
		}
	}
	var writtenType transpiler.Type
	if d.typ.ok() {
		if typeExpr, terr := t.lowerType(d.typ); terr == nil {
			writtenType = t.astTypeToTranspilerType(typeExpr)
		}
	}
	if len(namesCtx) > 0 {
		if err := t.immutableVarError(writtenType, d.typ, "var", namesCtx[0].text); err != nil {
			return nil, err
		}
	}

	// As in lowerValDecl, an explicit type is the initializer's expected
	// type.
	var declaredType transpiler.Type
	if len(namesCtx) == 1 {
		declaredType = writtenType
	}

	rhsExprs := make([]ast.Expr, 0)
	if d.exprs.ok() {
		var err error
		rhsExprs, err = t.lowerDeclarationInitializers(t.exprsOf(d.exprs), len(namesCtx), writtenSlot(declaredType))
		if err != nil {
			return nil, err
		}
	}

	if !d.typ.ok() || writtenType != nil {
		if err := t.checkConstInits(rhsExprs, d.exprs, writtenType); err != nil {
			return nil, err
		}
	}

	// `var a, err = goCall()`: each name takes the matching result's type.
	var callReturns []transpiler.Type
	if len(rhsExprs) == 1 && len(namesCtx) > 1 && !d.typ.ok() {
		callReturns = t.multiValueTypes(t.rawGoCall(t.unwrapImmutable(rhsExprs[0])))
	}

	inits := t.newDeclInits(rhsExprs, len(namesCtx), d.typ.ok())
	var idents []*ast.Ident
	for i, id := range namesCtx {
		name := id.text
		var typeName transpiler.Type = transpiler.NilType{}
		if d.typ.ok() {
			if writtenType != nil {
				typeName = writtenType
			}
		} else if inits.exprs != nil {
			typeName = t.initType(inits, i)
		} else if i < len(callReturns) && callReturns[i] != nil {
			typeName = callReturns[i]
		}

		if t.isImmutableType(typeName) {
			if gen, ok := typeName.(transpiler.GenericType); ok && len(gen.Params) > 0 {
				typeName = gen.Params[0]
			}
		}

		if qName := t.lookupTypeName(typeName.String()); !qName.IsNil() {
			typeName = qName
		}

		var annot transpiler.Type
		if d.typ.ok() {
			annot = typeName
		}
		init := initializerOf(t.exprsOf(d.exprs), i, len(namesCtx))
		certain := t.certainBinding(annot, init, typeName, inits, i) ||
			t.packageValCertain(name, typeName)
		captured := t.closureVarIn(typeName, init)
		t.addVar(name, typeName)
		t.recordClosureVar(name, captured)
		t.markMutable(name) // genuine `var` declaration: reassignable
		if certain {
			t.markCertainType(name)
		}
		if t.writesInitType(annot, init) || annot == nil && i < len(rhsExprs) && isLiteralExpr(rhsExprs[i]) {
			t.markWrittenType(name)
		}
		if len(rhsExprs) == len(namesCtx) {
			t.bindGoResult(name, rhsExprs[i])
		}
		idents = append(idents, t.declaredName(d, "var", id))
	}

	spec := &ast.ValueSpec{
		Names: idents,
	}

	if len(rhsExprs) > 0 {
		if !d.typ.ok() {
			for _, r := range rhsExprs {
				if t.isNoneCall(r) {
					return nil, galaerr.NewSemanticErrorAt(d.at.rng().line, d.at.rng().col, "variable assigned to None() must have an explicit type")
				}
			}
		}

		unwrappedRhs := make([]ast.Expr, len(rhsExprs))
		for i, r := range rhsExprs {
			unwrappedRhs[i] = t.unwrapImmutable(r)
			if len(rhsExprs) == 1 && len(namesCtx) > 1 {
				// `var a, err = goCall()` takes the results one by one.
				unwrappedRhs[i] = t.rawGoCall(unwrappedRhs[i])
			}
		}
		spec.Values = unwrappedRhs
	}

	if d.typ.ok() {
		typeExpr, err := t.lowerType(d.typ)
		if err != nil {
			return nil, err
		}
		spec.Type = typeExpr
		// An uninitialized var holds its type's default value (see
		// defaultValue), built once per name.
		if len(rhsExprs) == 0 {
			typ := t.astTypeToTranspilerType(typeExpr)
			line, col := d.at.start()
			for range namesCtx {
				val, err := t.defaultValue(typ, line, col, map[string]bool{})
				if err != nil {
					return nil, err
				}
				if val == nil {
					break // Go's zero value is the default, for every name alike
				}
				spec.Values = append(spec.Values, val)
			}
		}
	}

	return &ast.GenDecl{
		Tok:   token.VAR,
		Specs: []ast.Spec{spec},
	}, nil
}

// funcDecl is a function or method declaration as lowerFuncDecl reads it,
// from its node (readFuncDeclNative).
type funcDecl struct {
	name string
	recv *receiverDecl // nil for a function
	// typeParams are the declared type parameters, none when it declares
	// none: the grammar's list has at least one.
	typeParams []typeParam
	sig        sigSrc
	block      blockSrc // the zero blockSrc for an expression body
	expr       exprSrc  // the zero exprSrc for a block body
}

// receiverDecl is a method's receiver: its name, where it is written, whether
// it is declared `var`, and its type.
type receiverDecl struct {
	name  string
	at    srcNode
	isVar bool
	// isInout marks an `inout` receiver (see inout.go).
	isInout bool
	typ     typeSrc
}

// lowerFuncDecl lowers a function or method declaration.
func (t *galaASTTransformer) lowerFuncDecl(d funcDecl) (ast.Decl, error) {
	t.pushScope()
	defer t.popScope()
	name := d.name

	if t.lspVarTypes != nil {
		prevFunc := t.lspCurrentFunc
		t.lspCurrentFunc = name
		defer func() { t.lspCurrentFunc = prevFunc }()
	}

	// The signature of a method whose receiver type is declared in another
	// file may name that file's dot-imported types bare (see
	// RichAST.ReceiverDotImports); the body may not.
	prevSignatureDots := t.signatureDots
	defer func() { t.signatureDots = prevSignatureDots }()

	// Receiver
	var receiver *ast.FieldList
	var receiverTypeName string
	var originalRecvTypeExpr ast.Expr // the receiver type as written
	var recvTypeParams []*ast.Field   // the type parameters the receiver type declares
	if recv := d.recv; recv != nil {
		recvName := recv.name
		if recv.isVar {
			err := t.semanticErrorIn(recv.at.rng(), fmt.Sprintf("receiver %s cannot be declared `var`", recvName))
			err.Hint = receiverRebindHint(recvName)
			return nil, err
		}
		// The receiver's type arguments (`func (b Box[T]) ...`) declare type
		// parameters, as in Go: they are in scope for the receiver type itself,
		// the signature and the body, and shadow any same-named type declared
		// outside — std's included.
		recvTypeParams = receiverTypeParams(recv.typ)
		defer t.bindTypeParams(recvTypeParams...)()
		recvTypeExpr, err := t.lowerType(recv.typ)
		if err != nil {
			return nil, err
		}
		if recv.isInout {
			if err := checkInoutParamDecl(recv.at, recvName, recvTypeExpr, false, false); err != nil {
				return nil, err
			}
			// An `inout` receiver is the never-nil `*T` of a Ptr receiver.
			recvTypeExpr = t.ptrStar(recvTypeExpr)
		}
		originalRecvTypeExpr = recvTypeExpr

		recvBaseName := t.getBaseTypeName(recvTypeExpr)
		t.recordMethodReceiver(recv.at, recvBaseName)
		t.signatureDots = t.richAST.ReceiverDotImports[recvBaseName]

		receiverType := t.resolveType(recvBaseName)
		receiverBaseName := receiverType.BaseName()
		recvMeta := t.getTypeMeta(receiverBaseName)
		if named := nameWildcardReceiverTypeArgs(recv.typ, recvTypeExpr, recvMeta); named != nil {
			defer t.bindTypeParams(named...)()
			recvTypeParams = named
		}
		t.constrainReceiverTypeParams(recvTypeParams, recvMeta)

		// The receiver is in scope with its declared type: a pointer
		// receiver as a `*T` or a `Ptr[T]`, so its nullability is checked
		// wherever it is used.
		typeForScope := receiverType
		_, isPointer := recvTypeExpr.(*ast.StarExpr)
		if fullType := t.astTypeToTranspilerType(recvTypeExpr); !fullType.IsNil() {
			typeForScope = fullType
		}

		// The receiver is a plain Go receiver that can never be rebound; an
		// explicit `val` is a no-op marker for it.
		if recv.isInout {
			t.addInout(recvName, typeForScope)
		} else {
			t.addReceiver(recvName, typeForScope, isPointer)
		}

		receiver = &ast.FieldList{
			List: []*ast.Field{
				{
					Names: []*ast.Ident{ast.NewIdent(recvName)},
					Type:  recvTypeExpr,
				},
			},
		}

		if t.genericMethods[receiverBaseName] == nil {
			t.genericMethods[receiverBaseName] = make(map[string]bool)
		}
		if len(d.typeParams) > 0 {
			t.genericMethods[receiverBaseName][name] = true
		}

		// Keep track of the base name for standalone function transformation
		receiverTypeName = receiverBaseName

		if name == "Equal" {
			prevOwner := t.equalOwner
			t.equalOwner = t.getTypeMeta(receiverBaseName)
			defer func() { t.equalOwner = prevOwner }()
		}
	}
	// The calls the body makes are recorded under it (equal_reentry.go).
	reentryDecl, equalOf := t.reentryKey(name, ""), (*transpiler.TypeMetadata)(nil)
	if receiverTypeName != "" {
		reentryDecl = t.reentryKey(receiverTypeName, name)
		if name == "Equal" {
			equalOf = t.equalOwner
		}
	}
	defer t.enterReentryDecl(reentryDecl, equalOf)()

	// Type Parameters
	var typeParams *ast.FieldList
	if len(d.typeParams) > 0 {
		var err error
		if typeParams, err = t.lowerTypeParams(d.typeParams); err != nil {
			return nil, err
		}
	}
	// The function's own type parameters are in scope for the signature and
	// the body, and shadow any same-named type declared outside.
	defer t.bindTypeParams(fieldListOrNil(typeParams)...)()
	t.constrainSharedTypeParams(typeParams, recvTypeParams)

	// Signature
	sig := d.sig
	funcType, params, err := t.lowerSignature(sig, typeParams)
	if err != nil {
		return nil, err
	}

	// A Go result list: the body computes the results' one GALA value, as a
	// function of that result type would, and returns it to Go as the results.
	goResults, err := t.liftDeclaredGoResults(funcType, sig)
	if err != nil {
		return nil, err
	}

	// Register function parameters in scope for type inference.
	t.registerFunctionParametersInScope(params)
	t.signatureDots = prevSignatureDots

	// A generic method, or one the analyzer recorded as lowered to avoid a Go
	// instantiation cycle (MethodMetadata.IsGeneric), is a function. The
	// analyzer's record is the only decision, read here and at every call
	// site in any package, so they agree (#814).
	if receiver != nil && (funcType.TypeParams != nil || t.isMethodGenericViaTypeMeta(receiverTypeName, name)) {
		identName := receiverTypeName
		if strings.HasPrefix(identName, t.packageName+".") {
			identName = strings.TrimPrefix(identName, t.packageName+".")
		}
		identName = strings.ReplaceAll(identName, ".", "_")
		if identName == "" {
			identName = "Unknown"
		}

		name = t.genericMethodFuncName(identName, name)
		// 1. Add receiver as first parameter
		funcType.Params.List = append([]*ast.Field{receiver.List[0]}, funcType.Params.List...)

		// 2. Extract type parameters, with their constraints, from receiver
		// type and add to typeParams
		constrained := t.extractTypeParams(originalRecvTypeExpr)
		if len(constrained) > 0 {
			if funcType.TypeParams == nil {
				funcType.TypeParams = &ast.FieldList{}
			}
			// Check for duplicates
			for _, rtp := range constrained {
				exists := false
				for _, tp := range funcType.TypeParams.List {
					if tp.Names[0].Name == rtp.Names[0].Name {
						exists = true
						break
					}
				}
				if !exists {
					funcType.TypeParams.List = append(funcType.TypeParams.List, rtp)
				}
			}
		}
		receiver = nil
	}

	// Track the current function's return type so tuple literals in return statements
	// can use it as a fallback when element type inference fails.
	funcSlot := returnSlot{
		typeParams: declaredTypeParams(typeParams, recvTypeParams),
		funcName:   t.sourceFunctionName(d.name, receiverTypeName),
	}
	hasResult := funcType.Results != nil && len(funcType.Results.List) > 0
	if hasResult {
		funcSlot.typ = t.astTypeToTranspilerType(funcType.Results.List[0].Type)
		funcSlot.written = true
	}
	funcSlot.void = !hasResult
	if goResults != nil {
		if b := newGoResultsBody(t.fieldListTypes(goResults), nil, "function "+funcSlot.funcName); b != nil {
			// A call of the function itself is its own Try (see selfCall).
			b.selfName = name
			if receiver != nil && len(receiver.List) == 1 && len(receiver.List[0].Names) == 1 {
				b.selfRecv = receiver.List[0].Names[0].Name
			}
			funcSlot.goResults = b.withBody(d.expr)
		}
	}
	defer t.enterReturnSlot(funcSlot)()

	var body *ast.BlockStmt
	// markedExpr is the expression whose line marker leads the body (see
	// exprFuncBody): none for a block body, whose statements carry their own,
	// or for a self-tail-call loop, which places its markers inside the loop.
	markedExpr := d.expr
	if d.block.ok() {
		// A function with a result type returns its body's trailing
		// expression, as a lambda does: the body is lowered so that value is a
		// `return`, and one that can still finish without a value is rejected
		// here rather than left to Go's "missing return".
		var b *ast.BlockStmt
		var err error
		// The self-tail-call loop of an expression body, for a block ending
		// in one after its leading statements, which run again in each
		// iteration (tryTransformBlockSelfTailRecursion).
		var looped bool
		if hasResult && d.recv == nil && goResults == nil {
			b, looped, err = t.tryTransformBlockSelfTailRecursion(d.block, name, funcType)
		}
		if err == nil && !looped {
			tail := tailDiscarded
			if hasResult {
				tail = tailReturn
			}
			b, err = t.lowerBlock(d.block, tail, slot{})
		}
		if err != nil {
			return nil, err
		}
		if hasResult && !isTerminatingStmt(b) {
			return nil, t.missingReturnError(d.block, "function "+funcSlot.funcName, funcSlot.typ.String())
		}
		body = b
	} else if d.expr.ok() && !hasResult {
		// A function with no result type is void: GALA does not infer one, so
		// `func F() = <expr>` is `func F() { <expr> }`.
		b, err := t.transformVoidExpressionBody(d.expr, expressionFunctionDiscardHint)
		if err != nil {
			return nil, err
		}
		body = b
	} else if d.expr.ok() { // hasResult
		var exprBody *ast.BlockStmt
		if d.recv == nil {
			// Guaranteed self-tail-call optimization: rewrite direct self-tail
			// recursion in an if-expression body into a `for {}` loop so deep
			// recursion runs in constant stack space. Restricted to plain
			// functions (no receiver, so `name` is the un-mangled call target);
			// a tail call whose argument holds a closure stays a real call, and
			// a parameter a condition on the way to a loop step or a tail-call
			// argument captures gets a variable per iteration (carryCaptured,
			// carryCapturedParams);
			// receiver/generic-method forms fall through to the normal lowering.
			loopBody, ok, tcoErr := t.tryTransformSelfTailRecursion(d.expr, name, funcType)
			if tcoErr != nil {
				return nil, tcoErr
			}
			if ok {
				exprBody, markedExpr = loopBody, exprSrc{}
			}
		}
		if exprBody == nil {
			b, err := t.transformExpressionBodiedFunction(d.expr, funcType.Results.List[0].Type)
			if err != nil {
				return nil, err
			}
			exprBody = b
		}
		body = exprBody
	}
	if goResults != nil {
		// The rewrite puts the expression's marker right above the
		// statement holding its value.
		body = t.returnGoResults(body, d.expr.ok(), funcType.Results.List[0].Type, goResults, funcSlot.goResults, t.exprMark(markedExpr))
		funcType.Results = goResults
	} else {
		body = t.exprFuncBody(markedExpr, body)
	}
	// Go code can call an exported function or method with a nil pointer.
	// A method lowered to a function takes its receiver as the first
	// parameter, which is checked as the receiver.
	recvLowered := d.recv != nil && receiver == nil
	var entryChecks []ast.Stmt
	if ast.IsExported(name) {
		var recvField *ast.Field
		switch {
		case recvLowered:
			recvField = funcType.Params.List[0]
		case receiver != nil:
			recvField = receiver.List[0]
		}
		entryChecks = t.ptrReceiverEntryCheck(recvField, funcSlot.funcName)
		entryChecks = append(entryChecks, t.ptrEntryChecks(funcType.Params, funcSlot.funcName, func(pos int) bool { return !recvLowered || pos > 0 })...)
	}
	fd := &ast.FuncDecl{
		Recv: receiver,
		Name: ast.NewIdent(name),
		Type: funcType,
		Body: body,
	}
	// Go reaches a function that lends places through a wrapper, which runs
	// the nil checks; GALA calls the body (inout_interop.go).
	wrapper, err := t.splitInoutBody(d, fd, originalRecvTypeExpr, receiverBaseNameBare(receiverTypeName, t.packageName), entryChecks)
	if err != nil {
		return nil, err
	}
	if wrapper == nil {
		fd.Body = withPtrEntryChecks(fd.Body, entryChecks)
	}
	t.inoutWrapper = wrapper
	return fd, nil
}

// receiverBaseNameBare is the bare name of a receiver type named name in the
// package pkg.
func receiverBaseNameBare(name, pkg string) string {
	return strings.TrimPrefix(strings.TrimPrefix(name, pkg+"."), "*")
}

// registerFunctionParametersInScope walks a lowered signature's parameters
// and rebinds each parameter in the current scope with its declared scope type
// (Array[T] for variadic, paramScopeType) and the parameter rule (only an
// explicit `var` is reassignable; any other is a fixed parameter).
func (t *galaASTTransformer) registerFunctionParametersInScope(params []loweredParam) {
	for _, param := range params {
		// Only an explicit `var` parameter is reassignable; an unmarked one is
		// `val` by default, and an explicit `val` is a no-op marker for it.
		if param.isInout {
			t.addInout(param.name, param.declared)
		} else {
			t.addParam(param.name, paramScopeType(param.declared, param.variadic), param.isVar)
			t.markCertainParam(param.name, param.declared, param.variadic)
		}
		// Remember a `Sendable[F]`-declared parameter: lowerType erased the
		// marker from its type, so the capture-safety check relies on this flag
		// to accept the parameter when it is forwarded across a boundary.
		if param.sendable {
			t.markSendable(param.name)
		}
	}
}

// transformVoidExpressionBody lowers the body of `func F() = <expr>`, a
// function with no result type, as the block `{ <expr> }` would lower its one
// statement: a call is made and its result discarded, a match or if-expression
// is a statement, and a value nothing uses is rejected as evaluated but not
// used, with hint. The body of an expression lambda that returns nothing is
// lowered the same way.
func (t *galaASTTransformer) transformVoidExpressionBody(e exprSrc, hint string) (*ast.BlockStmt, error) {
	t.noteNativeShape(e.at(), "body")
	stmt, err := t.lowerExprStatement(e, hint)
	if err != nil {
		return nil, err
	}
	if block, ok := stmt.(*ast.BlockStmt); ok {
		return block, nil
	}
	return &ast.BlockStmt{List: []ast.Stmt{stmt}}, nil
}

// isZeroArgGetCall reports whether e is `x.Get()`, the lowering of a val read.
func isZeroArgGetCall(e ast.Expr) bool {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == transpiler.MethodGet
}

// isUnwrittenValRead reports whether the GALA expression reads a name or a
// field without being written as a call — `x`, `b.n`, `(x)` — so a `.Get()`
// it lowers to is a val read, not a call the author made.
func (t *galaASTTransformer) isUnwrittenValRead(e exprSrc) bool {
	t.noteNativeShape(e.at(), "valread")
	p := e.solePostfix()
	if !p.ok() {
		return false
	}
	suffixes := p.suffixes()
	if n := len(suffixes); n > 0 && suffixes[n-1].opener() == "(" {
		return false
	}
	if p.primaryIdent() != "" {
		return true
	}
	if len(suffixes) == 0 {
		// `(x)`: a parenthesized expression reads what it encloses.
		if elems, ok := (patExpr{exprSrc: e}).tupleElems(); ok && len(elems) == 1 {
			return t.isUnwrittenValRead(elems[0].exprSrc)
		}
	}
	return false
}

// transformExpressionBodiedFunction handles the `func foo() T = expr` form by
// transforming the expression into a single-return block body. A lambda,
// if-expression or match body is lowered against the declared return type.
// retType is the declared result type; a void function's body is
// transformVoidExpressionBody's.
func (t *galaASTTransformer) transformExpressionBodiedFunction(e exprSrc, retType ast.Expr) (*ast.BlockStmt, error) {
	t.noteNativeShape(e.at(), "body")
	expr, err := t.lowerResultAgainst(e, t.resultSlot(t.astTypeToTranspilerType(retType)), false)
	if err != nil {
		return nil, err
	}
	if stmt, ok := t.divergingStmt(expr); ok {
		return &ast.BlockStmt{List: []ast.Stmt{stmt}}, nil
	}
	expr = t.wrapWithAssertion(expr, retType)
	return &ast.BlockStmt{
		List: []ast.Stmt{
			&ast.ReturnStmt{Results: []ast.Expr{expr}},
		},
	}, nil
}

// resolveReturnTypeAsFuncType resolves an AST type expression to a transpiler.FuncType,
// following type aliases. For example, if the type is "Filter" and Filter is aliased to
// func(Request, Handler) Future[Response], this returns the FuncType with the resolved
// param and return types. Returns nil if the type is not a function type.
func (t *galaASTTransformer) resolveReturnTypeAsFuncType(typeExpr ast.Expr) *transpiler.FuncType {
	// Convert AST type to transpiler type
	tp := t.astTypeToTranspilerType(typeExpr)
	if transpiler.IsUnusable(tp) {
		return nil
	}

	return t.resolveTranspilerTypeAsFuncType(tp)
}

// resolveTranspilerTypeAsFuncType is the transpiler.Type-input variant of
// resolveReturnTypeAsFuncType. Used at sites where the enclosing function's
// return type is already a transpiler.Type (e.g. returnSlot.typ) and
// we want to thread expected lambda param/return types into a returned
// lambda expression.
func (t *galaASTTransformer) resolveTranspilerTypeAsFuncType(tp transpiler.Type) *transpiler.FuncType {
	if transpiler.IsUnusable(tp) {
		return nil
	}

	// Check if it's already a FuncType
	if ft, ok := tp.(transpiler.FuncType); ok {
		return &ft
	}

	// Try resolving via type alias, through a chain of them
	// (`type A func(int) int; type B A`), and a Go alias's chain after it.
	end := t.aliasedValueType(tp)
	if ft, ok := end.(transpiler.FuncType); ok {
		return &ft
	}
	if target := t.goAliasEnd(end); target != nil {
		if ft, ok := target.(transpiler.FuncType); ok {
			return &ft
		}
		end = target
	}

	return t.goNamedFuncTypeOf(end)
}

// aliasedValueType is the type tp's alias chain ends at (followAliasChain),
// without the boundary marker an alias names (`type Thunk Sendable[func()
// int]` is a `func() int` value). A marker tp itself writes stays.
func (t *galaASTTransformer) aliasedValueType(tp transpiler.Type) transpiler.Type {
	end := t.followAliasChain(tp)
	if _, written := transpiler.UnwrapSendable(tp); !written {
		end, _ = transpiler.UnwrapSendable(end)
	}
	return end
}

// goAliasEnd is the type typ names when it is a Go alias, through further
// Go aliases (`type H = func(*Box[int]) error`, recorded as Go spells it);
// nil when typ is no Go alias or its target is not recorded.
func (t *galaASTTransformer) goAliasEnd(typ transpiler.Type) transpiler.Type {
	if t.goTypeInfo == nil {
		return nil
	}
	target, _ := t.goAliasTarget(typ)
	return target
}

// aliasedFuncType is resolveTranspilerTypeAsFuncType without Go named function
// types: the function type tp is, directly or through GALA or Go aliases (a
// GALA alias is a Go alias, so a slot of one has that function type), or nil. A Go named
// function type is a distinct type whose slot only a function literal fills
// by its signature.
func (t *galaASTTransformer) aliasedFuncType(tp transpiler.Type) *transpiler.FuncType {
	if transpiler.IsUnusable(tp) {
		return nil
	}
	end := t.aliasedValueType(tp)
	if target := t.goAliasEnd(end); target != nil {
		end = target
	}
	if ft, ok := end.(transpiler.FuncType); ok {
		return &ft
	}
	return nil
}

// namesNoType reports whether typ mentions a bare name that is no type in
// scope: not a predeclared type, a type parameter of an enclosing generic
// declaration, a GALA type or alias, or a Go type. Such a name is a type
// parameter of some callee, left unbound.
func (t *galaASTTransformer) namesNoType(typ transpiler.Type) bool {
	return typeNameMatches(typ, func(name string) bool {
		if !token.IsIdentifier(name) || transpiler.IsPrimitiveType(name) || t.activeTypeParams[name] {
			return false
		}
		if t.getTypeMeta(name) != nil {
			return false
		}
		if _, alias := t.typeAliases[name]; alias {
			return false
		}
		_, data := t.goTypeDataFor(transpiler.BasicType{Name: name})
		return data == nil
	})
}

// goNamedFuncTypeOf returns the underlying function type of typ when typ names
// a Go named function type with at most one result (`fs.WalkDirFunc`, a type
// of the package's own .go files, or an instance of a generic one such as
// `iter.Seq[string]` or `Pred[T]`, its type arguments substituted) that no
// GALA type of that name hides — a lambda in a slot of that type is a value of
// that signature, and a call of a value of it has its result — or nil.
func (t *galaASTTransformer) goNamedFuncTypeOf(typ transpiler.Type) *transpiler.FuncType {
	if t.goTypeInfo == nil {
		return nil
	}
	switch v := typ.(type) {
	case transpiler.NamedType, transpiler.BasicType:
	case transpiler.GenericType:
		// A type argument naming no type here (a callee's type parameter
		// the call left unbound, `iter.Seq[T]`) leaves the slot untyped: a
		// lambda there must not be written with that name.
		for _, arg := range v.Params {
			if t.namesNoType(arg) {
				return nil
			}
		}
		// goDefinedUnderlying finds no Go type a GALA type hides.
		if ft, ok := t.goDefinedUnderlying(v, nil).(transpiler.FuncType); ok && len(ft.Results) <= 1 {
			return &ft
		}
		return nil
	default:
		return nil
	}
	name := typ.String()
	if transpiler.IsPrimitiveType(name) {
		return nil
	}
	// The Go lookup misses cheaply for most names; the GALA one runs only
	// for a Go function type, to make sure no GALA type hides it.
	ft := t.goNamedFuncType(name)
	if ft == nil || len(ft.Results) > 1 || t.getTypeMeta(name) != nil {
		return nil
	}
	return ft
}

// isGoNamedFuncType reports whether typ, through any GALA aliases, is a Go
// named function type, generic or not, that no GALA type hides. A value stored
// as one must be spelled with it: Go assigns an unnamed function to it, but
// infers a generic's type argument as the unnamed type.
func (t *galaASTTransformer) isGoNamedFuncType(typ transpiler.Type) bool {
	if t.goTypeInfo == nil {
		return false
	}
	end := t.followAliasChain(typ)
	switch end.(type) {
	case transpiler.NamedType, transpiler.BasicType, transpiler.GenericType:
	default:
		return false
	}
	name := end.BaseName()
	if transpiler.IsPrimitiveType(name) {
		return false
	}
	ft, _ := t.goNamedFuncSignature(name)
	return ft != nil && t.getTypeMeta(name) == nil
}

// shorthandDecl is a struct shorthand declaration as lowerShorthandDecl reads
// it, from its node (readShorthandDeclNative).
type shorthandDecl struct {
	at         srcNode
	name       string
	nameAt     srcNode
	typeParams []typeParam
	params     []paramDecl
}

// paramDecl is a parameter of a signature, a struct shorthand or a lambda, as
// lowerParam reads it (readParamsNative): where
// it and its name are written, its name, its keyword, its type, and whether
// it is variadic or has a default clause, and that clause's value.
type paramDecl struct {
	at, nameAt   srcNode
	name         string
	isVar, isVal bool
	// isInout marks an `inout` parameter: it lends the caller's place and
	// lowers to a Go `*T` (see inout.go).
	isInout  bool
	variadic bool
	// hasDefault reports a default clause. An error-recovered tree can hold
	// one without its value (`x int = `), so def can be none when it is set.
	hasDefault bool
	def        exprSrc // the default's value; none when it has none
	typ        typeSrc // no type when it has none
}

// nativeDefault is the expression of a parameter's default d, which a
// default always has (a missing one is an internal error, see nativeExpr).
func nativeDefault(d native.ParamDefaultNode) exprSrc {
	if !d.Ok() {
		return exprSrc{}
	}
	return nativeExpr(d.Expression().GalaNodeRef)
}

// lowerShorthandDecl lowers a struct shorthand declaration.
func (t *galaASTTransformer) lowerShorthandDecl(d shorthandDecl) ([]ast.Decl, error) {
	name := d.name
	if err := t.selfContainingTypeError(name, d.nameAt); err != nil {
		return nil, err
	}
	t.pushScope()
	defer t.popScope()

	// Process Type Parameters first (mirrors lowerTypeDecl).
	var tParams *ast.FieldList
	if len(d.typeParams) > 0 {
		var err error
		if tParams, err = t.lowerTypeParams(d.typeParams); err != nil {
			return nil, err
		}
		defer t.bindTypeParams(tParams.List...)()
	}

	fields := &ast.FieldList{}
	var fieldNames []string
	var immutFlags []bool
	var paramTypes []ast.Expr // each field's type as a Go constructor takes it
	// The analyzer's record of the struct, which sees every alias of the
	// package. structFieldTypes is keyed by the qualified name outside package
	// main, so the bare name misses it there.
	meta := t.getTypeMeta(name)
	for i, param := range d.params {
		isVal := !param.isVar // Default to immutable if VAR is not present
		if param.isInout {
			return nil, inoutError(param.at,
				fmt.Sprintf("field %s cannot be inout: inout marks a parameter that lends a place for one call", param.name),
				fmt.Sprintf("declare it `var %s` to make it a mutable field", param.name))
		}

		// For shorthand structs, we want the fields in the struct to be std.Immutable if isVal
		// but lowerParam handles function parameters.
		// We'll transform it as a parameter first, then adjust for the struct field.
		field, _, err := t.lowerParam(param, true)
		if err != nil {
			return nil, err
		}
		paramType := field.Type
		if param.isVar {
			if err := t.immutableVarError(t.astTypeToTranspilerType(paramType), param.typ, "var field", param.name); err != nil {
				return nil, err
			}
		}

		if isVal {
			// A field declared Immutable[T] with no keyword, or an alias of
			// it, is stored as declared, not wrapped again, and recorded as
			// T. The analyzer decides (StoredAsDeclared), so the layout and
			// the recorded type agree. An explicit `val` field is always
			// wrapped.
			var stored bool
			if meta != nil && i < len(meta.StoredAsDeclared) {
				stored = meta.StoredAsDeclared[i]
			} else {
				stored = !param.isVal && transpiler.IsImmutableType(t.followAliasChain(t.astTypeToTranspilerType(field.Type)))
			}
			if !stored {
				field.Type = &ast.IndexExpr{
					X:     t.stdIdent("Immutable"),
					Index: field.Type,
				}
			} else if idx, ok := paramType.(*ast.IndexExpr); ok {
				paramType = idx.Index // set from its element
			} else if elem := t.storedFieldElem(meta, param.name); elem != nil {
				paramType = t.typeToExpr(elem) // an alias: set from its element
			}
		}

		fields.List = append(fields.List, field)
		for _, n := range field.Names {
			fieldNames = append(fieldNames, n.Name)
			immutFlags = append(immutFlags, isVal)
			paramTypes = append(paramTypes, paramType)
			if isVal {
				t.immutFields[n.Name] = true
			}
		}
	}

	t.structFields[name] = fieldNames
	if t.structFieldTypes[name] == nil {
		t.structFieldTypes[name] = make(map[string]transpiler.Type)
	}
	for _, param := range d.params {
		pName := param.name
		// The analyzer's types are resolved correctly; only fall back to
		// resolving the declared type here when it has none (e.g., for
		// shapes the analyzer didn't model).
		if existing, ok := t.structFieldTypes[name][pName]; ok && !existing.IsNil() {
			continue
		}
		if elem := t.storedFieldElem(meta, pName); elem != nil {
			t.structFieldTypes[name][pName] = elem
			continue
		}
		var pType transpiler.Type = transpiler.NilType{}
		if param.typ.ok() {
			_, written, _ := t.lowerWithMarkers(func() (ast.Expr, error) { return t.lowerType(param.typ) })
			pType = transpiler.ShorthandFieldType(written, param.isVal || param.isVar)
		}
		t.structFieldTypes[name][pName] = pType
	}
	t.structImmutFields[name] = immutFlags
	typeSpec := &ast.TypeSpec{
		Name:       ast.NewIdent(name),
		TypeParams: tParams,
		Type:       &ast.StructType{Fields: fields},
	}

	decls := []ast.Decl{
		&ast.GenDecl{
			Tok:   token.TYPE,
			Specs: []ast.Spec{typeSpec},
		},
	}

	// Copy and Equal methods — skip if user-defined
	hasCopy, hasEqual, hasUnapply := t.userDefinedMethodFlags(name)

	if !hasCopy {
		copyMethod, err := t.generateCopyMethod(name, fields, tParams)
		if err != nil {
			return nil, err
		}
		decls = append(decls, copyMethod)
	}

	if !hasEqual {
		equalMethod, err := t.generateEqualMethod(name, fields, tParams)
		if err != nil {
			return nil, err
		}
		decls = append(decls, equalMethod)
	}

	genString, err := t.generatesStructString(name)
	if err != nil {
		return nil, err
	}
	if genString {
		decls = append(decls, t.generateStructStringMethod(name, fieldNames, tParams))
	}

	// For generic structs, generate marker interface for wildcard pattern matching.
	if tParams != nil {
		interfaceDecl, markerMethod := t.generateInstanceMarker(name, tParams)
		decls = append(decls, interfaceDecl, markerMethod)
	}

	if !hasUnapply {
		unapplyMethod, err := t.generateUnapplyMethod(name, fields, tParams)
		if err != nil {
			return nil, err
		}
		if unapplyMethod != nil {
			decls = append(decls, unapplyMethod)
		}
	}

	// A constructor for Go callers, and the doc comment naming it.
	// Its field defaults see no field (GALA-E0098), so it is built outside
	// the scope that binds the fields.
	line, col := d.at.start()
	fieldScope := t.currentScope
	t.currentScope = fieldScope.parent
	ctor, guidance, err := t.structGoConstructor(name, fieldNames, paramTypes, tParams, line, col)
	t.currentScope = fieldScope
	if err != nil {
		return nil, err
	}
	if decl, _ := findTypeSpec(decls, name); decl != nil && guidance != "" {
		decl.Doc = docCommentGroup(guidance)
	}
	decls = append(decls, ctor...)

	return decls, nil
}

// storedFieldElem is the type the analyzer records for field of the struct
// meta describes, nil when it has none.
func (t *galaASTTransformer) storedFieldElem(meta *transpiler.TypeMetadata, field string) transpiler.Type {
	if meta == nil || meta.Fields[field] == nil || meta.Fields[field].IsNil() {
		return nil
	}
	return meta.Fields[field]
}

// typeDecl is a type declaration as lowerTypeDecl reads it, from its node
// (readTypeDeclNative).
type typeDecl struct {
	name       string
	nameAt     srcNode
	typeParams []typeParam
	kind       typeDeclKind
	fields     []structFieldDecl // a struct's
	methods    []methodSpecDecl  // an interface's
	// An alias's target: the type, or else the bare identifier.
	aliasType  typeSrc
	aliasIdent string
}

// typeDeclKind is what a type declaration declares.
type typeDeclKind int

const (
	noTypeDecl typeDeclKind = iota // parse-error recovery
	structTypeDecl
	interfaceTypeDecl
	aliasTypeDecl
)

// structFieldDecl is a field of a struct type declaration.
type structFieldDecl struct {
	name  string
	isVar bool
	typ   typeSrc
}

// methodSpecDecl is a method of an interface type declaration.
type methodSpecDecl struct {
	name       string
	typeParams []typeParam
	sig        sigSrc
}

// aliasTargetExpr lowers the target of d, an alias declaration: its type, or
// else its bare identifier, qualified as the file's imports reach it.
func (t *galaASTTransformer) aliasTargetExpr(d typeDecl) (ast.Expr, error) {
	if d.aliasType.ok() {
		return t.lowerType(d.aliasType)
	}
	if d.aliasIdent == "" {
		return nil, nil
	}
	identName := d.aliasIdent
	resolvedType := t.lookupTypeName(identName)
	if resolvedType.IsNil() {
		if t.isKnownStdType(identName) {
			return t.stdIdent(identName), nil
		}
		return ast.NewIdent(identName), nil
	}
	switch pkg := resolvedType.GetPackage(); {
	case pkg == "" || pkg == t.packageName:
	case pkg == registry.StdPackageName:
		return t.stdIdent(identName), nil
	case t.importManager.IsDotImported(pkg):
		t.markDotImportUsed(pkg)
	default:
		if alias, ok := t.packageQualifier(pkg); ok {
			return &ast.SelectorExpr{X: ast.NewIdent(alias), Sel: ast.NewIdent(identName)}, nil
		}
	}
	return ast.NewIdent(identName), nil
}

// writtenAliasTarget is aliasTargetExpr, with the target as it is written
// (lowerWithMarkers).
func (t *galaASTTransformer) writtenAliasTarget(d typeDecl) (ast.Expr, transpiler.Type, error) {
	return t.lowerWithMarkers(func() (ast.Expr, error) { return t.aliasTargetExpr(d) })
}

// lowerTypeDecl lowers a type declaration. A local one (declared in a function
// body) gets the type alone, without generated methods.
func (t *galaASTTransformer) lowerTypeDecl(d typeDecl, local bool) ([]ast.Decl, error) {
	name := d.name
	var decls []ast.Decl
	var localMeta *transpiler.TypeMetadata
	if local {
		localMeta = t.declareLocalType(d)
	}

	// Process Type Parameters first
	var tParams *ast.FieldList
	if len(d.typeParams) > 0 {
		var err error
		if tParams, err = t.lowerTypeParams(d.typeParams); err != nil {
			return nil, err
		}
		defer t.bindTypeParams(tParams.List...)()
		if localMeta != nil {
			t.constrainLocalType(localMeta)
		}
	}

	switch d.kind {
	case structTypeDecl:
		if err := t.selfContainingTypeError(name, d.nameAt); err != nil {
			return nil, err
		}
		fields := &ast.FieldList{}
		var fieldNames []string
		var immutFlags []bool

		if t.structFieldTypes[name] == nil {
			t.structFieldTypes[name] = make(map[string]transpiler.Type)
		}

		for _, fd := range d.fields {
			f, err := t.lowerStructField(fd)
			if err != nil {
				return nil, err
			}
			fields.List = append(fields.List, f)
			for _, n := range f.Names {
				fieldNames = append(fieldNames, n.Name)
				immutFlags = append(immutFlags, !fd.isVar)

				var fType transpiler.Type = transpiler.NilType{}
				if fd.typ.ok() {
					_, fType, _ = t.lowerWithMarkers(func() (ast.Expr, error) { return t.lowerType(fd.typ) })
				}
				t.structFieldTypes[name][n.Name] = fType
			}
		}
		t.structFields[name] = fieldNames
		t.structImmutFields[name] = immutFlags

		typeSpec := &ast.TypeSpec{
			Name:       ast.NewIdent(name),
			TypeParams: tParams,
			Type:       &ast.StructType{Fields: fields},
		}

		decls = append(decls, &ast.GenDecl{
			Tok:   token.TYPE,
			Specs: []ast.Spec{typeSpec},
		})
		if local {
			localMeta.Fields = t.structFieldTypes[name]
			localMeta.FieldNames = fieldNames
			localMeta.ImmutFlags = immutFlags
			// Go has no methods on a type declared in a function body.
			return decls, nil
		}

		// Methods — skip Copy/Equal/Unapply if user-defined
		hasCopy, hasEqual, hasUnapply := t.userDefinedMethodFlags(name)

		if !hasCopy {
			copyMethod, err := t.generateCopyMethod(name, fields, tParams)
			if err != nil {
				return nil, err
			}
			decls = append(decls, copyMethod)
		}

		if !hasEqual {
			equalMethod, err := t.generateEqualMethod(name, fields, tParams)
			if err != nil {
				return nil, err
			}
			decls = append(decls, equalMethod)
		}

		// For generic structs, generate marker interface for wildcard pattern matching
		if tParams != nil {
			interfaceDecl, markerMethod := t.generateInstanceMarker(name, tParams)
			decls = append(decls, interfaceDecl, markerMethod)
		}

		if !hasUnapply {
			unapplyMethod, err := t.generateUnapplyMethod(name, fields, tParams)
			if err != nil {
				return nil, err
			}
			if unapplyMethod != nil {
				decls = append(decls, unapplyMethod)
			}
		}

	case interfaceTypeDecl:
		interfaceType, err := t.lowerInterfaceType(d.methods)
		if err != nil {
			return nil, err
		}

		typeSpec := &ast.TypeSpec{
			Name:       ast.NewIdent(name),
			TypeParams: tParams,
			Type:       interfaceType,
		}

		decls = append(decls, &ast.GenDecl{
			Tok:   token.TYPE,
			Specs: []ast.Spec{typeSpec},
		})

	case aliasTypeDecl:
		targetType, underlyingType, err := t.writtenAliasTarget(d)
		if err != nil {
			return nil, err
		}

		// Store the underlying type for type alias resolution
		// (e.g., Handler -> func(string) Future[string])
		if targetType != nil {
			if !underlyingType.IsNil() {
				// Reject duplicate alias names. The map is seeded from
				// sibling files at Transform() entry, so this catches
				// both within-file dups and cross-file dups in the same
				// package. Without the guard the second alias silently
				// replaced the first in t.typeAliases.
				if _, exists := t.typeAliases[name]; exists {
					return nil, galaerr.NewCodedSemanticError(
						galaerr.CodeTypeAliasRedeclared,
						d.nameAt.rng().line, d.nameAt.rng().col,
						fmt.Sprintf("type alias %q already declared in package %q", name, t.packageName),
						"remove the duplicate declaration or rename one of the aliases",
					)
				}
				t.typeAliases[name] = underlyingType
			}
		}

		typeSpec := &ast.TypeSpec{
			Name:       ast.NewIdent(name),
			Assign:     1,
			TypeParams: tParams,
			Type:       targetType,
		}

		decls = append(decls, &ast.GenDecl{
			Tok:   token.TYPE,
			Specs: []ast.Spec{typeSpec},
		})
	}

	return decls, nil
}

// importPackageName is the real name of the package at path, empty when the
// analyzer did not learn it: the GALA package's name, or the Go package's as
// its type info reports it (k8s.io/api/core/v1 is package v1).
func (t *galaASTTransformer) importPackageName(path string) string {
	if key := t.richAST.PackageKeys[path]; key != "" {
		// A keyed package binds its own name in source; its entry takes the
		// key from Packages once the imports are read.
		return transpiler.PackageKeyName(key, path)
	}
	if name := t.richAST.Packages[path]; name != "" {
		return name
	}
	return t.richAST.GoImportNames[path]
}

// importSpecDecl is an import spec as lowerImportDecl reads it, from its
// node (readImportDeclNative): its path, unquoted, and how it
// names the package.
type importSpecDecl struct {
	path  string
	kind  importSpecKind
	alias string // an aliased spec's alias
	at    srcNode
}

// importSpecKind is how an import spec names its package.
type importSpecKind int

const (
	importPlain   importSpecKind = iota // `import "pkg"`
	importAliased                       // `import a "pkg"`
	importDot                           // `import . "pkg"`
	importUnnamed                       // something else before the path (parse-error recovery)
)

// lowerImportDecl lowers an import declaration of specs. It also returns each
// spec as written, lowered and added (see writtenImport), in order.
func (t *galaASTTransformer) lowerImportDecl(specDecls []importSpecDecl) (*ast.GenDecl, []writtenImport) {
	// import "pkg"  or import ( "pkg1" "pkg2" )
	var specs []ast.Spec
	written := make([]writtenImport, len(specDecls))
	for i, s := range specDecls {
		path := s.path
		// Map GALA import path to actual Go module path if they differ
		// (e.g., "martianoff/gala-server" → "github.com/martianoff/gala-server")
		goPath := path
		if t.richAST != nil && t.richAST.ImportPathMap != nil {
			if mapped, ok := t.richAST.ImportPathMap[path]; ok {
				goPath = mapped
			}
		}
		importSpec := &ast.ImportSpec{
			Path: &ast.BasicLit{Kind: token.STRING, Value: fmt.Sprintf("%q", goPath)},
		}
		// The actual package name from analyzed metadata, if available: the
		// directory name may differ from the Go package name (e.g., directory
		// "type_alias_lib_match" but package declaration is "typealiaslib").
		actualPkgName := ""
		if t.richAST != nil {
			actualPkgName = t.importPackageName(path)
		}
		written[i] = writtenImport{decl: s, spec: importSpec}
		switch s.kind {
		case importAliased:
			importSpec.Name = ast.NewIdent(s.alias)
			written[i].entry = t.importManager.Add(path, s.alias, false, actualPkgName)
		case importDot:
			importSpec.Name = ast.NewIdent(".")
			written[i].entry = t.importManager.Add(path, "", true, actualPkgName)
		case importPlain:
			written[i].entry = t.importManager.Add(path, "", false, actualPkgName)
		}
		specs = append(specs, importSpec)
	}
	return &ast.GenDecl{
		Tok:   token.IMPORT,
		Specs: specs,
	}, written
}

// lowerParam lowers a single parameter to a Go field. When
// requireType is true (function/method signatures and struct-shorthand fields)
// a missing type annotation is a hard error (GALA-E0034): those sites have no
// context to infer from and Go-style grouped syntax like `(a, b int)` is not
// supported. When false (lambda parameters) a provisional `any` is returned so
// the lambda lowering can thread an expected type or reject it with E0033.
// It also returns the parameter with its declared type (NilType when it has
// none), for binding it in a function body's scope.
func (t *galaASTTransformer) lowerParam(p paramDecl, requireType bool) (*ast.Field, loweredParam, error) {
	t.noteNativeShape(p.at, "param")
	// The grammar lets a parameter be a type alone (`...int`), as a function
	// type's are; a declared parameter is bound by its name, so it needs one.
	if !p.nameAt.ok() {
		return nil, loweredParam{}, t.namelessParamError(p)
	}
	name := p.name
	field := &ast.Field{
		Names: []*ast.Ident{ast.NewIdent(name)},
	}

	var typ ast.Expr
	var declared transpiler.Type = transpiler.NilType{}
	if p.typ.ok() {
		var err error
		if typ, err = t.lowerType(p.typ); err != nil {
			return nil, loweredParam{}, err
		}
		if p.isInout {
			if err := checkInoutParamDecl(p.at, p.name, typ, p.variadic, p.hasDefault); err != nil {
				return nil, loweredParam{}, err
			}
			typ = t.inoutParamType(typ)
		}
		declared = t.astTypeToTranspilerType(typ)
	}
	qualified := declared
	if qName := t.lookupTypeName(declared.String()); !qName.IsNil() {
		qualified = qName
	}
	// A parameter is a plain Go parameter whatever its keyword; only `var`
	// makes it reassignable, for a function and a lambda alike. An `inout`
	// one is a place the body reads and writes through its pointer.
	switch {
	case p.isInout && p.typ.ok():
		t.addInout(name, declared)
	case p.isInout:
		// An untyped `(inout k) => …` is bound when its slot is known.
	default:
		t.addParam(name, paramScopeType(qualified, p.variadic), p.isVar)
		// A written type, not the wildcard `_`, which its slot types.
		if p.typ.ok() && p.typ.typeText() != "_" {
			t.markCertainParam(name, qualified, p.variadic)
		}
	}
	// A `Sendable[F]`-annotated lambda/function parameter: record the erased
	// marker so a forwarded function value is accepted by the capture check.
	lowered := loweredParam{paramDecl: p, declared: declared, sendable: p.typ.isSendable()}
	if lowered.sendable {
		t.markSendable(name)
	}

	if p.typ.ok() {
		t.isImmutableType(declared)
		if p.hasDefault {
			t.recordDefaultLambdaHints(p.def, declared)
		}
		if p.variadic {
			// Variadic parameter: ...T becomes ...T in Go
			field.Type = &ast.Ellipsis{Elt: typ}
		} else {
			field.Type = typ
		}
	} else if requireType {
		// Function/method signatures and struct-shorthand fields have no context
		// to infer a parameter type from. A missing type here comes from Go-style
		// grouped syntax like `func add(a, b int)` or `struct Point(X, Y int)`,
		// which GALA does not support. Reject it with a clear error rather than
		// silently emitting `any` (which violates the concrete-types invariant and
		// only surfaces later as a confusing Go build failure).
		line, col := p.at.start()
		return nil, loweredParam{}, galaerr.NewCodedSemanticError(
			galaerr.CodeUntypedParam,
			line, col,
			fmt.Sprintf("parameter %q has no declared type", name),
			fmt.Sprintf("type every parameter individually (e.g. `%s int`); GALA does not support Go-style grouped parameters like `(a, b int)`", name),
		)
	} else {
		// Provisional `any` for lambda parameters only: transformLambdaWithExpectedType
		// either overrides this with the threaded expected type or rejects it with
		// GALA-E0033 when no type can be inferred, so untyped lambda params never
		// reach generated Go as `any`.
		if p.variadic {
			field.Type = &ast.Ellipsis{Elt: ast.NewIdent("any")}
		} else {
			field.Type = ast.NewIdent("any")
		}
	}
	return field, lowered, nil
}

// paramScopeType is the type a parameter of type typ is bound in scope with:
// a variadic one is a Go slice at runtime (`...Route` is `[]Route`), so it is
// an ArrayType, whose index expressions (`routes[0]`) give the element type
// instead of falling through to generic type parsing.
func paramScopeType(typ transpiler.Type, variadic bool) transpiler.Type {
	if variadic && !typ.IsNil() {
		return transpiler.ArrayType{Elem: typ}
	}
	return typ
}

// namelessParamError is GALA-E0088 for p, a declared parameter written as a
// type alone (`...int`, `val ...int`). The hint names it after its keyword.
func (t *galaASTTransformer) namelessParamError(p paramDecl) *galaerr.SemanticError {
	src := oneLine(p.at.sourceText())
	named := "x " + src
	if p.isVal || p.isVar {
		kw := "val"
		if p.isVar {
			kw = "var"
		}
		named = kw + " x " + strings.TrimSpace(strings.TrimPrefix(src, kw))
	}
	err := t.semanticErrorAtNode(p.at, fmt.Sprintf("parameter `%s` has no name", src))
	err.Code = galaerr.CodeNamelessParam
	err.Hint = fmt.Sprintf("name it, as in `%s`", named)
	return err
}

// lowerStructField lowers a field of a struct type declaration.
func (t *galaASTTransformer) lowerStructField(f structFieldDecl) (*ast.Field, error) {
	name := f.name
	typ, err := t.lowerType(f.typ)
	if err != nil {
		return nil, err
	}
	if f.isVar {
		if err := t.immutableVarError(t.astTypeToTranspilerType(typ), f.typ, "var field", name); err != nil {
			return nil, err
		}
	}
	t.isImmutableType(t.astTypeToTranspilerType(typ))

	isVal := !f.isVar

	field := &ast.Field{
		Names: []*ast.Ident{ast.NewIdent(name)},
	}

	if isVal {
		t.immutFields[name] = true
		field.Type = &ast.IndexExpr{
			X:     t.stdIdent("Immutable"),
			Index: typ,
		}
	} else {
		field.Type = typ
	}
	return field, nil
}

// typeParam is a declared type parameter: its name and its constraint, a type
// (`any`, `comparable`, `Shower`, `Iterable[T, C]`).
type typeParam struct {
	name       string
	constraint typeSrc
}

// lowerTypeParams lowers a type parameter list. A constraint may name any
// parameter of the list (`[T any, C Iterable[T, C]]`), so every name is bound
// while the constraints are lowered; the caller binds them for the rest of
// the declaration (bindTypeParams).
func (t *galaASTTransformer) lowerTypeParams(params []typeParam) (*ast.FieldList, error) {
	list := &ast.FieldList{}
	for _, tp := range params {
		list.List = append(list.List, &ast.Field{Names: []*ast.Ident{ast.NewIdent(tp.name)}})
	}
	unbind := t.bindTypeParams(list.List...)
	defer unbind()
	for i, tp := range params {
		constraint, err := t.lowerType(tp.constraint)
		if err != nil {
			return nil, err
		}
		list.List[i].Type = constraint
	}
	return list, nil
}

// lowerSignature lowers the signature sig of a function, a method or a
// method spec, with the type parameters typeParams, and returns its
// parameters with their declared types, for a caller that binds them in the
// body's scope. Its results are its one result type, or each type of its Go
// result list (`(int, error)`); none when it has none.
func (t *galaASTTransformer) lowerSignature(sig sigSrc, typeParams *ast.FieldList) (*ast.FuncType, []loweredParam, error) {
	t.noteNativeShape(srcNode{node: sig.node.GalaNodeRef}, "sig")
	params := sig.params()
	if err := declaredDefaultsReadLaterParams(params); err != nil {
		return nil, nil, err
	}
	fieldList := &ast.FieldList{}
	lowered := make([]loweredParam, 0, len(params))
	for _, p := range params {
		field, lp, err := t.lowerParam(p, true)
		if err != nil {
			return nil, nil, err
		}
		fieldList.List = append(fieldList.List, field)
		lowered = append(lowered, lp)
	}

	results, err := t.lowerSignatureResults(sig.results())
	if err != nil {
		return nil, nil, err
	}

	return &ast.FuncType{
		TypeParams: typeParams,
		Params:     fieldList,
		Results:    results,
	}, lowered, nil
}

// loweredParam is a lowered parameter: its declared type (NilType when it has
// none) and whether that type is the `Sendable[F]` marker (isSendable).
type loweredParam struct {
	paramDecl
	declared transpiler.Type
	sendable bool
}

// funcTypeParamName is the Go type of a function type's parameter written
// without a type, as the identifier typeName (`func(T) bool`): typeName,
// qualified when it names a type of an imported package.
func (t *galaASTTransformer) funcTypeParamName(typeName string) ast.Expr {
	resolvedType := t.lookupTypeName(typeName)
	if resolvedType.IsNil() {
		return ast.NewIdent(typeName)
	}
	pkg := resolvedType.GetPackage()
	switch {
	case pkg == "" || pkg == t.packageName:
		return ast.NewIdent(typeName)
	case pkg == registry.StdPackageName:
		return t.stdIdent(typeName)
	case t.importManager.IsDotImported(pkg):
		// Dot-imported package: use unqualified name
		t.markDotImportUsed(pkg)
		return ast.NewIdent(typeName)
	}
	if alias, ok := t.packageQualifier(pkg); ok {
		return &ast.SelectorExpr{X: ast.NewIdent(alias), Sel: ast.NewIdent(typeName)}
	}
	return ast.NewIdent(typeName)
}

// lowerInterfaceType lowers the interface type of a type declaration, whose
// methods are specs.
func (t *galaASTTransformer) lowerInterfaceType(specs []methodSpecDecl) (*ast.InterfaceType, error) {
	methods := &ast.FieldList{}
	for _, spec := range specs {
		name := spec.name
		sig := spec.sig

		// Check for method-level type parameters
		var typeParams *ast.FieldList
		if len(spec.typeParams) > 0 {
			var err error
			if typeParams, err = t.lowerTypeParams(spec.typeParams); err != nil {
				return nil, err
			}
		}

		// The parameter names bind only within the method's signature; left
		// in the file's scope, they would shadow same-named package
		// functions for the rest of the file.
		t.pushScope()
		funcType, _, err := t.lowerSignature(sig, typeParams)
		t.popScope()
		if err != nil {
			return nil, err
		}

		methods.List = append(methods.List, &ast.Field{
			Names: []*ast.Ident{ast.NewIdent(name)},
			Type:  funcType,
		})
	}

	return &ast.InterfaceType{
		Methods: methods,
	}, nil
}
