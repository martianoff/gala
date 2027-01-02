package transformer

import (
	"fmt"
	"go/ast"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
	"slices"
	"strings"
)

// prependStmts is body with stmts before its statements, keeping its braces;
// body itself when there are none.
func prependStmts(body *ast.BlockStmt, stmts ...ast.Stmt) *ast.BlockStmt {
	if len(stmts) == 0 {
		return body
	}
	list := make([]ast.Stmt, 0, len(stmts)+len(body.List))
	list = append(list, stmts...)
	return &ast.BlockStmt{Lbrace: body.Lbrace, List: append(list, body.List...), Rbrace: body.Rbrace}
}

// stripStdPrefix removes the "std." prefix from a type/package name if present.
func stripStdPrefix(name string) string {
	return strings.TrimPrefix(name, registry.StdPackageName+".")
}

// hasStdPrefix checks whether a type/package name starts with "std.".
func hasStdPrefix(name string) bool {
	return strings.HasPrefix(name, registry.StdPackageName+".")
}

// withStdPrefix prepends "std." to a name.
func withStdPrefix(name string) string {
	return registry.StdPackageName + "." + name
}

// isWildcard checks if a pattern text is the wildcard pattern "_".
func isWildcard(text string) bool {
	return text == "_"
}

// isBindingPattern checks if a pattern text has the shape of a variable
// default-arm binding: a simple identifier that does not start with a capital
// letter. (A capitalized name is never taken as the match's default arm; when
// it names nothing it is lowered as an ordinary binding in its own arm.)
// Constructor calls like `Some(x)`, literals like `""` or `42`,
// and keywords like `true`/`false`/`nil` are NOT bindings. The shape alone
// does not make a binding: a name that resolves to a variant or zero-field
// extractor tests the value instead (see isBindingPatternOf).
func isBindingPattern(text string) bool {
	if len(text) == 0 || text == "_" {
		return false
	}
	// Must start with a lowercase letter or underscore (uppercase = constructor)
	if !((text[0] >= 'a' && text[0] <= 'z') || text[0] == '_') {
		return false
	}
	// Must be a simple identifier (no parens, dots, quotes, operators)
	for _, ch := range text {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_') {
			return false
		}
	}
	// Exclude keywords and built-in constants
	switch text {
	case "true", "false", "nil", "iota":
		return false
	}
	return true
}

// isLiteralTrue checks if an expression is the literal `true` identifier.
func isLiteralTrue(expr ast.Expr) bool {
	if id, ok := expr.(*ast.Ident); ok {
		return id.Name == "true"
	}
	return false
}

// extractBindingDefault checks if a match clause is a catch-all binding pattern
// (generates condition `true`). If so, returns the flattened body statements
// (bindings + the if-true body) suitable for use as an else branch.
// Returns nil if the clause is not a catch-all.
func extractBindingDefault(clause ast.Stmt) []ast.Stmt {
	// Case 1: direct `if true { ... }`
	if ifStmt, ok := clause.(*ast.IfStmt); ok && isLiteralTrue(ifStmt.Cond) {
		return ifStmt.Body.List
	}
	// Case 2: BlockStmt containing [bindings..., if true { ... }]
	if block, ok := clause.(*ast.BlockStmt); ok && len(block.List) > 0 {
		last := block.List[len(block.List)-1]
		if ifStmt, ok := last.(*ast.IfStmt); ok && isLiteralTrue(ifStmt.Cond) {
			// Combine bindings with the if-true body
			result := make([]ast.Stmt, 0, len(block.List)-1+len(ifStmt.Body.List))
			result = append(result, block.List[:len(block.List)-1]...) // bindings
			result = append(result, ifStmt.Body.List...)               // body
			return result
		}
	}
	return nil
}

func (t *galaASTTransformer) nextTempVar() string {
	return t.freshTempName("_tmp_", &t.tempVarCount)
}

func (t *galaASTTransformer) isNoneCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return false
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	x, ok := sel.X.(*ast.Ident)
	if !ok {
		return false
	}
	return registry.Global.IsPreludePackage(x.Name) && sel.Sel.Name == "None"
}

// stdIdent references a std name, qualified unless std is in scope, and marks
// the std import as needed when it is qualified.
func (t *galaASTTransformer) stdIdent(name string) ast.Expr {
	ref := t.stdHelperIdent(name)
	if _, qualified := ref.(*ast.SelectorExpr); qualified {
		t.needsStdImport = true
	}
	return ref
}

// stdAsCall returns `std.As[typ](obj)`: obj asserted to typ, looking through
// std's transparent wrappers. A pattern that tests a value's dynamic type goes
// through it, so every such pattern sees the same value.
func (t *galaASTTransformer) stdAsCall(typ, obj ast.Expr) ast.Expr {
	return &ast.CallExpr{
		Fun:  &ast.IndexExpr{X: t.stdIdent("As"), Index: typ},
		Args: []ast.Expr{obj},
	}
}

func (t *galaASTTransformer) ident(name string) ast.Expr {
	if idx := strings.Index(name, "."); idx != -1 {
		pkg := name[:idx]
		base := name[idx+1:]
		if pkg == t.packageName {
			return ast.NewIdent(base)
		}
		// Check if it's dot-imported
		if t.importManager.IsDotImported(pkg) {
			t.markDotImportUsed(pkg)
			return ast.NewIdent(base)
		}
		if alias, ok := t.packageQualifier(pkg); ok {
			pkg = alias
		}
		return &ast.SelectorExpr{
			X:   ast.NewIdent(pkg),
			Sel: ast.NewIdent(base),
		}
	}
	return ast.NewIdent(name)
}

// importForQualifier resolves a qualifier as this file wrote it to its import,
// and reports whether that import is a GALA package. It is the transformer's
// one answer to "what does qualifier X mean in this file"; GALA metadata keyed
// by package NAME resolves through ImportManager.Qualifier instead.
func (t *galaASTTransformer) importForQualifier(qualifier string) (entry *ImportEntry, isGala, ok bool) {
	entry, ok = t.importManager.GetByAlias(qualifier)
	if !ok {
		return nil, false, false
	}
	return entry, t.galaPkgPaths[entry.Path], true
}

// packageQualifier is this file's qualifier for the GALA package named pkg,
// recording the import it needs — the package may have reached this file only
// through a sibling, or through a value another package returned (a generic
// method lowered to `collection_immutable.Array_Map`).
func (t *galaASTTransformer) packageQualifier(pkg string) (string, bool) {
	entry, ok := t.importManager.Qualifier(pkg)
	if !ok {
		return "", false
	}
	t.importManager.AddTransitive(entry.Path, entry.Alias)
	return entry.Alias, true
}

// isGoTyped reports whether nt is a Go type: one carrying the import path of
// a package that is not GALA.
func (t *galaASTTransformer) isGoTyped(nt transpiler.NamedType) bool {
	return nt.ImportPath != "" && !t.galaPkgPaths[nt.ImportPath]
}

// isGoNamesake reports whether typ, a pointer to it or an instance of it, is
// a Go type that the GALA type found under its package's name and its own is
// not (`http.Header` of net/http in or beside a GALA package http). Go type
// info has to describe a type so named, typ's path must be no GALA package's
// under either of its paths, and a GALA package of that name must be this one
// or imported by the file. Short of that the name decides, as it did: a
// package's .go files may declare a type that GALA gives methods, or bring in
// a GALA package the file does not import.
func (t *galaASTTransformer) isGoNamesake(typ transpiler.Type) bool {
	if p, ok := typ.(transpiler.PointerType); ok {
		typ = p.Elem
	}
	if g, ok := typ.(transpiler.GenericType); ok {
		typ = g.Base
	}
	nt, ok := typ.(transpiler.NamedType)
	if !ok || t.isOwnPath(nt.ImportPath) || t.isGalaPackagePath(nt.ImportPath) || t.goTypeInfo.GetTypeData(t.goTypeLookupName(nt)) == nil {
		return false
	}
	if nt.Package == t.packageName {
		return t.richAST != nil && t.richAST.OwnImportPath != ""
	}
	isGala := func(entry *ImportEntry) bool { return entry.PkgName == nt.Package && t.galaPkgPaths[entry.Path] }
	entry, ok := t.importManager.Qualifier(nt.Package)
	return ok && isGala(entry) || slices.ContainsFunc(t.importManager.dotImports, isGala)
}

// declaredNamed is the GALA type of the name typ spells, for the type of a
// binding, or typ where GALA declares none or another (isGoNamesake).
func (t *galaASTTransformer) declaredNamed(typ transpiler.Type) transpiler.Type {
	if named := t.lookupTypeName(typ.String()); !named.IsNil() && !t.isGoNamesake(typ) {
		return named
	}
	return typ
}

// resolveTypeQualifier emits the package-qualified type v (v.Package != "",
// not std) as this file refers to it — the transformer's one resolver for a
// type's qualifier:
//   - a type carrying its import path resolves by that path, before any check
//     keyed by package name: a Go `strings.Builder` keeps the Go qualifier
//     even when this file also imports, or dot-imports, a GALA package named
//     `strings`;
//   - a Go type whose path was lost resolves through this file's Go import of
//     that name (goImportForPathlessType);
//   - a dot-imported package emits the bare name; the current package too;
//   - a GALA type uses this file's qualifier for its package (e.g., im for
//     collection_immutable), with the import recorded in case the package
//     reached this file through a sibling.
func (t *galaASTTransformer) resolveTypeQualifier(v transpiler.NamedType) ast.Expr {
	if v.ImportPath != "" {
		return t.selectorForImportPath(v)
	}
	if entry, ok := t.goImportForPathlessType(v); ok {
		return &ast.SelectorExpr{X: ast.NewIdent(entry.QualifierFor(v.Package)), Sel: ast.NewIdent(v.Name)}
	}
	if t.importManager.IsDotImported(v.Package) {
		t.markDotImportUsed(v.Package)
		return ast.NewIdent(v.Name)
	}
	if v.Package == t.packageName {
		return ast.NewIdent(v.Name)
	}
	qualifier := v.Package
	if alias, ok := t.packageQualifier(v.Package); ok {
		qualifier = alias
	}
	return &ast.SelectorExpr{X: ast.NewIdent(qualifier), Sel: ast.NewIdent(v.Name)}
}

// isOwnPackageType reports whether v, which carries an import path, is
// declared by this file's own package (its hand-written Go): a package does
// not import itself, so such a type is emitted unqualified.
func (t *galaASTTransformer) isOwnPackageType(v transpiler.NamedType) bool {
	return t.richAST != nil && v.ImportPath == t.richAST.OwnImportPath
}

// selectorForImportPath emits a type that carries its import path, resolved
// by that path.
func (t *galaASTTransformer) selectorForImportPath(v transpiler.NamedType) ast.Expr {
	if t.isOwnPackageType(v) {
		return ast.NewIdent(v.Name)
	}
	entry, ok := t.importManager.GetByPath(v.ImportPath)
	if ok && entry.IsDot {
		t.markDotImportUsed(entry.PkgName)
		return ast.NewIdent(v.Name)
	}
	var qualifier string
	if ok {
		qualifier = entry.QualifierFor(v.Package)
		if entry.Implicit() {
			t.importManager.AddTransitive(entry.Path, qualifier)
		}
	} else {
		// Not imported by this file (e.g., os.Stat returns fs.FileInfo —
		// "io/fs"): a qualifier no import of this file binds.
		qualifier = t.importManager.TransitiveQualifier(v.ImportPath, v.Package)
		t.importManager.AddTransitive(v.ImportPath, qualifier)
	}
	return &ast.SelectorExpr{X: ast.NewIdent(qualifier), Sel: ast.NewIdent(v.Name)}
}

// goImportForPathlessType reports the Go import this file means by a
// package-qualified type that carries no import path — one that lost it in
// the transformer's string round-trips, since the analyzer records it on a
// type written against a Go import. If only one of the Go import and the
// GALA package of that name declares the type, that one is meant. A name both
// declare (`fs.FileInfo` in Go's `io/fs` and GALA's `fs`) is taken as GALA
// when this file imports the GALA package itself, and as Go otherwise.
func (t *galaASTTransformer) goImportForPathlessType(v transpiler.NamedType) (*ImportEntry, bool) {
	entry, isGala, ok := t.importForQualifier(v.Package)
	if !ok || isGala || entry.IsDot {
		return nil, false
	}
	key := v.Package + "." + v.Name
	if _, galaDeclares := t.richAST.Types[key]; galaDeclares {
		if owner, ok := t.importManager.Qualifier(v.Package); ok && !owner.Implicit() {
			return nil, false
		}
		if !t.richAST.GoTypeInfo.DeclaresType(v.Package, v.Name) {
			return nil, false
		}
	}
	return entry, true
}

// qualifyTypeExpr recursively transforms a type expression to ensure std types
// are properly qualified with the std. prefix. This is needed for type arguments
// in generic function calls like Unfold[int, Tuple[int, int]].
func (t *galaASTTransformer) qualifyTypeExpr(expr ast.Expr) ast.Expr {
	switch e := expr.(type) {
	case *ast.Ident:
		// Check if this is a std type
		if t.isKnownStdType(e.Name) {
			return t.stdIdent(e.Name)
		}
		return e
	case *ast.IndexExpr:
		// Generic type with single param: T[A]
		return &ast.IndexExpr{
			X:     t.qualifyTypeExpr(e.X),
			Index: t.qualifyTypeExpr(e.Index),
		}
	case *ast.IndexListExpr:
		// Generic type with multiple params: T[A, B]
		indices := make([]ast.Expr, len(e.Indices))
		for i, idx := range e.Indices {
			indices[i] = t.qualifyTypeExpr(idx)
		}
		return &ast.IndexListExpr{
			X:       t.qualifyTypeExpr(e.X),
			Indices: indices,
		}
	case *ast.StarExpr:
		// Pointer type: *T, a Ptr[T] staying one, and the type of an `inout`
		// parameter that.
		if t.marked(e, operandInoutParam) {
			return t.inoutParamType(t.qualifyTypeExpr(e.X))
		}
		if t.isPtrTypeExpr(e) {
			return t.ptrStar(t.qualifyTypeExpr(e.X))
		}
		return &ast.StarExpr{X: t.qualifyTypeExpr(e.X)}
	case *ast.ArrayType:
		// Array/slice type: []T
		return &ast.ArrayType{
			Len: e.Len,
			Elt: t.qualifyTypeExpr(e.Elt),
		}
	case *ast.MapType:
		// Map type: map[K]V
		return &ast.MapType{
			Key:   t.qualifyTypeExpr(e.Key),
			Value: t.qualifyTypeExpr(e.Value),
		}
	case *ast.SelectorExpr:
		// Already qualified: pkg.Type
		return e
	case *ast.FuncType:
		// Function type: func(A) B
		return t.qualifyFuncType(e)
	default:
		return e
	}
}

// qualifyTypeExprs transforms a slice of type expressions
func (t *galaASTTransformer) qualifyTypeExprs(exprs []ast.Expr) []ast.Expr {
	result := make([]ast.Expr, len(exprs))
	for i, expr := range exprs {
		result[i] = t.qualifyTypeExpr(expr)
	}
	return result
}

// qualifyTypeArgsInExpr qualifies type arguments in an expression if it's an IndexExpr
// or IndexListExpr (e.g., Unfold[int, Tuple[int, int]] -> Unfold[int, std.Tuple[int, int]])
func (t *galaASTTransformer) qualifyTypeArgsInExpr(expr ast.Expr) ast.Expr {
	switch e := expr.(type) {
	case *ast.IndexExpr:
		// An element read (markIndex) has no type arguments: it is kept as
		// the node orderOperands knows it by, its index included.
		if t.marked(e, operandThroughPointer) {
			return e
		}
		x, index := t.qualifyTypeArgsInExpr(e.X), t.qualifyTypeExpr(e.Index)
		if x == e.X && index == e.Index {
			return e
		}
		return &ast.IndexExpr{X: x, Index: index}
	case *ast.IndexListExpr:
		return &ast.IndexListExpr{
			X:       t.qualifyTypeArgsInExpr(e.X),
			Indices: t.qualifyTypeExprs(e.Indices),
		}
	case *ast.SelectorExpr:
		// For selector expressions like stream.Of, don't qualify the base
		return e
	default:
		return expr
	}
}

// qualifyFuncType transforms function type to ensure std types are qualified
func (t *galaASTTransformer) qualifyFuncType(ft *ast.FuncType) *ast.FuncType {
	var params, results *ast.FieldList
	if ft.Params != nil {
		fields := make([]*ast.Field, len(ft.Params.List))
		for i, f := range ft.Params.List {
			fields[i] = &ast.Field{
				Names: f.Names,
				Type:  t.qualifyTypeExpr(f.Type),
			}
		}
		params = &ast.FieldList{List: fields}
	}
	if ft.Results != nil {
		fields := make([]*ast.Field, len(ft.Results.List))
		for i, f := range ft.Results.List {
			fields[i] = &ast.Field{
				Names: f.Names,
				Type:  t.qualifyTypeExpr(f.Type),
			}
		}
		results = &ast.FieldList{List: fields}
	}
	return &ast.FuncType{
		Params:  params,
		Results: results,
	}
}

// stripTypeNameDecorations returns the bare type name from a stringified
// transpiler.Type, with generic parameters and leading pointer markers removed.
// For example, "*List[int]" -> "List", "Tuple[A,B]" -> "Tuple", "Person" -> "Person".
//
// This is the single authoritative helper for the "strip generics + unwrap pointer"
// pattern previously duplicated inline across postfix.go, type_inference_calls.go,
// and statements.go. Callers that need a lookup key into structFields, typeMetas,
// or companion registries should route through this function.
func stripTypeNameDecorations(typeName string) string {
	base := typeName
	if idx := strings.Index(typeName, "["); idx != -1 {
		base = typeName[:idx]
	}
	return strings.TrimPrefix(base, "*")
}

// warnInference records a type inference warning (only when GALA_WARN_TYPES=1).
func (t *galaASTTransformer) warnInference(format string, args ...interface{}) {
	if t.warnTypeInference {
		t.inferenceWarnings = append(t.inferenceWarnings, fmt.Sprintf(format, args...))
	}
}

// suggestExtractorName returns the nearest known extractor (companion object or
// type with Unapply) to the given name, or "" if nothing is close enough.
// Uses a simple case-insensitive prefix/substring match first, then falls back
// to Levenshtein distance <= 2.
func (t *galaASTTransformer) suggestExtractorName(name string) string {
	if name == "" {
		return ""
	}
	candidates := make([]string, 0, len(t.companionObjects)+len(t.typeMetas))
	for k := range t.companionObjects {
		if idx := strings.LastIndex(k, "."); idx >= 0 {
			candidates = append(candidates, k[idx+1:])
		} else {
			candidates = append(candidates, k)
		}
	}
	for k, m := range t.typeMetas {
		if m == nil {
			continue
		}
		if _, ok := m.Methods["Unapply"]; !ok {
			continue
		}
		if idx := strings.LastIndex(k, "."); idx >= 0 {
			candidates = append(candidates, k[idx+1:])
		} else {
			candidates = append(candidates, k)
		}
	}
	bestName := ""
	bestDist := 3
	lowerIn := strings.ToLower(name)
	for _, c := range candidates {
		if c == "" || c == name {
			continue
		}
		if strings.EqualFold(c, name) {
			return c
		}
		if strings.HasPrefix(strings.ToLower(c), lowerIn) || strings.HasPrefix(lowerIn, strings.ToLower(c)) {
			return c
		}
		d := levenshteinDistance(lowerIn, strings.ToLower(c))
		if d < bestDist {
			bestDist = d
			bestName = c
		}
	}
	return bestName
}

// levenshteinDistance returns the edit distance between two strings.
func levenshteinDistance(a, b string) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := 0; j <= len(b); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

func findLeafIf(stmt ast.Stmt) *ast.IfStmt {
	switch s := stmt.(type) {
	case *ast.IfStmt:
		return s
	case *ast.BlockStmt:
		if len(s.List) > 0 {
			return findLeafIf(s.List[len(s.List)-1])
		}
	}
	return nil
}
