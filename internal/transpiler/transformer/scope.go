package transformer

import (
	"go/ast"
	"go/token"
	"martianoff/gala/internal/transpiler"
	"strings"
)

type scope struct {
	vals     map[string]bool
	valTypes map[string]transpiler.Type
	// caseArm marks the scope a case clause pushes for its pattern (and body).
	// While the pattern is lowered, a name found in this scope was bound
	// earlier in the same pattern, never by the code around the match.
	caseArm bool
	// matchSubject is the Go name of the subject the match that pushed this
	// scope binds (see freshSubjectName), "" in any other scope.
	matchSubject string
	// mutable records names that are genuinely reassignable `var` bindings —
	// only real `var` declarations and `var`-marked parameters. It intentionally
	// does NOT include the many val-by-semantics bindings that also route through
	// addVar (plain parameters, match/pattern binds, lambda params, loop vars),
	// so the concurrency capture-safety check can tell a reassignment race apart
	// from an immutable binding. See isMutableVar.
	mutable map[string]bool
	// sendable records names whose DECLARED type is the `Sendable[F]` boundary
	// marker. The marker is transparently unwrapped by transformType, so the
	// type stored in valTypes is the bare `F` (e.g. a plain `func() int`); this
	// set is how the transformer remembers that the binding was declared
	// Sendable. The concurrency capture-safety check consults it to accept a
	// forwarded function value: a `Sendable`-typed capture is a caller-vouched
	// safe closure (the `Send`-style bound), so it may cross a further boundary.
	sendable map[string]bool
	// fixedParams records the parameters lowered to a plain Go parameter that
	// GALA still forbids reassigning: every function, method or lambda
	// parameter not marked `var`, and every receiver. A `val` is rejected
	// through vals; a parameter is not a val, so this set is how the
	// assignment check finds it. See fixedBindingOf. Allocated on first use.
	fixedParams map[string]fixedBinding
	// goResults records the names bound to a Go call converted to one GALA
	// value (`val data = os.ReadFile(p)`), so a misuse of the name can say
	// where its Try came from. Allocated on first use.
	goResults map[string]*goResult
	// boxedVals records the vals stored in a std.Immutable[T] box and read as
	// `name.Get()`: the package-level vals, this package's and imported ones
	// (see addBoxedVal). Every other val is a plain Go variable. The flag is
	// set by whatever emitted the declaration, so a read always matches it.
	// Allocated on first use.
	boxedVals map[string]bool
	// inout records the `inout` parameters and receivers, read through
	// their pointer (see inout.go). Allocated on first use.
	inout map[string]bool
	// inferredParams records the lambda parameters written without a type,
	// whose type the slot the lambda fills gives (see
	// basicReceiverIsCertain). Allocated on first use.
	inferredParams map[string]bool
	// certain records the names whose type the transformer knows as Go does
	// (see markCertainType). Allocated on first use.
	certain map[string]bool
	// boxVars records the vars written `Immutable[T]` (see markBoxVar).
	// Allocated on first use.
	boxVars map[string]bool
	// lambda marks the scope a function literal pushes for its parameters
	// and body (a lambda, a partial function, a placeholder lambda): a name
	// bound outside it is captured. tryRegion marks the lambda that is the
	// thunk of Try(...). See checkInoutCapture.
	lambda, tryRegion bool
	// placeholder marks the scope a placeholder lambda pushes to bind its
	// `_` (see tryRewriteAsPlaceholderLambda), as against a `_` parameter,
	// and records the `_` it takes.
	placeholder *placeholderTakes
	// hidesPlaceholder marks the scope a call owning each of its `_` is
	// lowered in: a placeholder lambda's `_` bound outside it is not one its
	// arguments are read off (see chainOwnedByCall).
	hidesPlaceholder bool
	// localTypes records the names the type declarations of the block declare
	// (see scopeLocalTypeName). Allocated on first use.
	localTypes map[string]bool
	// wildcardOf records the names a wildcard typed pattern binds on a subject
	// whose type it does not know (`case t: Tuple[_, _]` on `any`), by the
	// pattern (see transformWildcardTypedPattern). Allocated on first use.
	wildcardOf map[string]wildcardBinding
	// onPop runs, last first, when the scope is popped: it puts back what a
	// declaration scoped to the block replaced, such as the metadata a local
	// type declaration registers (see lowerLocalTypeDecl).
	onPop  []func()
	parent *scope
}

func (t *galaASTTransformer) pushScope() {
	t.currentScope = &scope{
		vals:     make(map[string]bool),
		valTypes: make(map[string]transpiler.Type),
		mutable:  make(map[string]bool),
		sendable: make(map[string]bool),
		parent:   t.currentScope,
	}
}

func (t *galaASTTransformer) popScope() {
	if t.currentScope != nil {
		for i := len(t.currentScope.onPop) - 1; i >= 0; i-- {
			t.currentScope.onPop[i]()
		}
		t.currentScope = t.currentScope.parent
	}
}

// addVal binds a val declared as a plain Go variable: a local val. A val
// declared in a std.Immutable[T] box is bound with addBoxedVal.
func (t *galaASTTransformer) addVal(name string, typeName transpiler.Type) {
	if t.currentScope != nil {
		t.currentScope.vals[name] = true
		t.currentScope.valTypes[name] = typeName
		delete(t.currentScope.fixedParams, name)
		delete(t.currentScope.boxedVals, name)
		delete(t.currentScope.inout, name)
		delete(t.currentScope.certain, name)
		delete(t.currentScope.boxVars, name)
		delete(t.currentScope.wildcardOf, name)
	}
	t.recordLSPVarType(name, typeName)
}

// addBoxedVal binds a val declared in a std.Immutable[T] box, read as
// `name.Get()`: a package-level val.
func (t *galaASTTransformer) addBoxedVal(name string, typeName transpiler.Type) {
	t.addVal(name, typeName)
	if t.currentScope == nil {
		return
	}
	if t.currentScope.boxedVals == nil {
		t.currentScope.boxedVals = make(map[string]bool)
	}
	t.currentScope.boxedVals[name] = true
}

func (t *galaASTTransformer) addVar(name string, typeName transpiler.Type) {
	if t.currentScope != nil {
		t.currentScope.vals[name] = false
		t.currentScope.valTypes[name] = typeName
		delete(t.currentScope.fixedParams, name)
		delete(t.currentScope.boxedVals, name)
		delete(t.currentScope.inout, name)
		delete(t.currentScope.certain, name)
		delete(t.currentScope.boxVars, name)
		delete(t.currentScope.wildcardOf, name)
	}
	t.recordLSPVarType(name, typeName)
}

// markCertainType records that name, just bound in the current scope, has a
// type the transformer knows as Go does: a parameter's declared type naming
// no type parameter, or a val's or var's written type or the type of its
// literal or non-generic call initializer (certainInitType), or of a lowered
// initializer of a certain type (certainExpr). A type an
// untyped constant's binding gave may differ from Go's (`fold(Limit, ...)`
// typed int where Go infers float64), so only such a name settles a type
// parameter it binds (certainTypeParams).
func (t *galaASTTransformer) markCertainType(name string) {
	if t.currentScope == nil {
		return
	}
	if t.currentScope.certain == nil {
		t.currentScope.certain = make(map[string]bool)
	}
	t.currentScope.certain[name] = true
}

// markCertainParam marks the parameter name, just bound with its written
// type declared, certain when that type names no type parameter and the
// parameter is not variadic.
func (t *galaASTTransformer) markCertainParam(name string, declared transpiler.Type, variadic bool) {
	if !variadic && t.certainType(declared) {
		t.markCertainType(name)
	}
}

// hasCertainType reports whether name resolves to a binding markCertainType
// recorded.
func (t *galaASTTransformer) hasCertainType(name string) bool {
	s := t.bindingScope(name)
	return s != nil && s.certain[name]
}

// markBoxVar records that the var name, just bound in the current scope, is
// written `Immutable[T]`: its Go var is the box, so a value it is given is
// taken as it is, never unwrapped (#1660).
func (t *galaASTTransformer) markBoxVar(name string) {
	if t.currentScope == nil {
		return
	}
	if t.currentScope.boxVars == nil {
		t.currentScope.boxVars = make(map[string]bool)
	}
	t.currentScope.boxVars[name] = true
}

// isBoxVar reports whether name resolves to a var markBoxVar recorded.
func (t *galaASTTransformer) isBoxVar(name string) bool {
	s := t.bindingScope(name)
	return s != nil && s.boxVars[name]
}

// isBoxVarRead reports whether e, a lowered expression, reads a var
// markBoxVar recorded: the box itself, or the value in it (`w.Get()`), as
// every read of the var is lowered (see lowerIdentifier).
func (t *galaASTTransformer) isBoxVarRead(e ast.Expr) bool {
	if sel := immutableGetReceiver(e); sel != nil {
		e = sel.X
	}
	id, ok := e.(*ast.Ident)
	return ok && t.isBoxVar(id.Name)
}

// readsBox reports whether e, a lowered expression, reads a var markBoxVar
// recorded as its box: the read is the box when the var is typed by its
// element. One typed as the box (a package-level box var declared later) is
// read as the value inside, through `.Get()`.
func (t *galaASTTransformer) readsBox(e ast.Expr) bool {
	return t.isBoxVarRead(e) && !t.isImmutableType(t.getExprTypeName(e))
}

// isBoxOf reports whether e, a lowered expression, reads a var markBoxVar
// recorded whose element type is elem: the box an Immutable[elem] slot takes
// as it is. A box for a slot of another type (`Immutable[any]`) is wrapped as
// any other value is.
func (t *galaASTTransformer) isBoxOf(e ast.Expr, elem transpiler.Type) bool {
	if !t.isBoxVarRead(e) {
		return false
	}
	if t.takesAnyBox(elem) {
		return true
	}
	// A package-level box var's binding is typed as the box (registerPackageVal).
	typ := t.getExprTypeName(e)
	if inner, ok := t.immutableElemType(typ); ok {
		typ = inner
	}
	return t.boxElemFits(typ, elem)
}

// boxElemFits reports whether a box of element type have fills a slot whose
// box element is elem, as isBoxOf decides it for a box var.
func (t *galaASTTransformer) boxElemFits(have, elem transpiler.Type) bool {
	if t.takesAnyBox(elem) {
		return true
	}
	same, known := t.identicalTypes(have, elem)
	return same && known
}

// takesAnyBox reports whether a slot whose box element is elem takes a box of
// any element type.
func (t *galaASTTransformer) takesAnyBox(elem transpiler.Type) bool {
	// A slot whose element type is not known yet, or is a callee's type
	// parameter (`Immutable[U]`), takes the box as its own.
	if elem == nil || transpiler.IsUnusable(elem) || t.mentionsUnboundTypeParam(elem) {
		return true
	}
	// So does one that is a bare type parameter of the function the call is
	// in: it may be the callee's own of the same name (`peek[T]` called in
	// `run[T]`). Were it the caller's, Go reports the mismatch, as it would
	// a read. An element built on one (`Shape[T]`) is compared.
	name := elem.String()
	return !strings.ContainsAny(name, ".[*") && t.isActiveTypeParam(name)
}

// boxForSlot is e, a lowered value filling a slot of type typ, as the box
// when e reads a box var (markBoxVar) and typ is an Immutable of its element
// type (see isBoxOf); e as it is otherwise.
func (t *galaASTTransformer) boxForSlot(e ast.Expr, typ transpiler.Type) ast.Expr {
	if elem, ok := t.immutableElemType(typ); ok && t.isBoxOf(e, elem) {
		return t.asBox(e)
	}
	return e
}

// immutableElemType is T for typ an Immutable[T].
func (t *galaASTTransformer) immutableElemType(typ transpiler.Type) (transpiler.Type, bool) {
	if gen, ok := typ.(transpiler.GenericType); ok && len(gen.Params) == 1 && t.isImmutableType(typ) {
		return gen.Params[0], true
	}
	return nil, false
}

// asBox is r, a lowered value a var written Immutable[T] takes, as that box:
// a package-level val or a box var read through its box (`pv.Get()`,
// `w.Get()`, `other.Seed.Get()`) gives the box itself.
func (t *galaASTTransformer) asBox(r ast.Expr) ast.Expr {
	sel := immutableGetReceiver(r)
	if sel == nil {
		return r
	}
	switch x := sel.X.(type) {
	case *ast.Ident:
		if t.isBoxedVal(x.Name) || t.isBoxVar(x.Name) {
			return x
		}
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok {
			if pv := t.importedPackageVal(pkg.Name, x.Sel.Name); pv != nil && pv.IsVal {
				return x
			}
		}
	}
	return r
}

// boxFor is r, a lowered value the box var name (markBoxVar) is given, as
// its box: a box read is the box itself (asBox), a value of an Immutable type
// or of a type not known is kept as it is, and a value of the element type is
// put in a box. With no name (a field target) it is asBox(r).
func (t *galaASTTransformer) boxFor(name string, r ast.Expr) ast.Expr {
	if box := t.asBox(r); box != r || name == "" || isNilIdent(ast.Unparen(r)) {
		return box
	}
	if typ := t.getExprTypeName(r); transpiler.IsUnusable(typ) || t.isImmutableType(typ) {
		return r
	}
	return t.newImmutableFor(r, t.boxElem(name))
}

// boxElem is the element type of the box var name: its binding's type, the
// box's own for a package-level one (registerPackageVal).
func (t *galaASTTransformer) boxElem(name string) transpiler.Type {
	typ := t.getType(name)
	if elem, ok := t.immutableElemType(typ); ok {
		return elem
	}
	return typ
}

// boxUpdate is the assignment putting the value op computes from the box var
// box's value and y back in its box: `w += y` is `w = NewImmutable(w.Get() +
// y)`, as the box itself has no arithmetic.
func (t *galaASTTransformer) boxUpdate(box *ast.Ident, op token.Token, y ast.Expr) ast.Stmt {
	read := &ast.CallExpr{Fun: &ast.SelectorExpr{X: box, Sel: ast.NewIdent(transpiler.MethodGet)}}
	if _, binary := y.(*ast.BinaryExpr); binary {
		// `w *= a + b` multiplies by the whole of `a + b`.
		y = &ast.ParenExpr{X: y}
	}
	value := t.newImmutableFor(&ast.BinaryExpr{X: read, Op: op, Y: y}, t.boxElem(box.Name))
	return &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(box.Name)}, Tok: token.ASSIGN, Rhs: []ast.Expr{value}}
}

// certainInitType reports whether a val or var declared with annot (nil for
// none) and initialized by init (zero for none) has a type the transformer
// knows as Go does: annot naming no type parameter, or else the type of a
// literal (its default type) or of a call of a non-generic GALA function.
func (t *galaASTTransformer) certainInitType(annot transpiler.Type, init exprSrc) bool {
	if annot != nil {
		return t.certainType(annot)
	}
	if !init.ok() {
		return false
	}
	if text, _, _, ok := init.soleToken(); ok {
		return isBasicLiteralText(text)
	}
	p := init.solePostfix()
	if !p.ok() || p.hasCases() {
		return false
	}
	var buf [2]suffixSrc
	if suffixes := p.appendSuffixes(buf[:0]); len(suffixes) != 1 || suffixes[0].opener() != "(" {
		return false
	}
	name := p.primaryIdent()
	if name == "" || t.bindingScope(name) != nil {
		return false
	}
	return t.certainFuncResult(t.getFunction(name))
}

// initializerOf is the initializer of name i of n a declaration binds from
// exprs, one per name; zero when there is none of its own (`val a, b = f()`).
func initializerOf(exprs []exprSrc, i, n int) exprSrc {
	if len(exprs) != n || i >= len(exprs) {
		return exprSrc{}
	}
	return exprs[i]
}

// isBasicLiteralText reports whether text, one token, is a number, string,
// rune or boolean literal.
func isBasicLiteralText(text string) bool {
	if text == "true" || text == "false" {
		return true
	}
	if text == "" {
		return false
	}
	c := text[0]
	return c >= '0' && c <= '9' || c == '"' || c == '`' || c == '\''
}

func (t *galaASTTransformer) recordLSPVarType(name string, typeName transpiler.Type) {
	// A default lowered at a use site binds names of its own declaration (its
	// lambda parameters, a method's receiver), not locals of the function it is
	// lowered into; recording them would overwrite that function's real locals.
	if t.lspVarTypes == nil || t.loweringDefault != nil {
		return
	}
	key := name
	if t.lspCurrentFunc != "" {
		key = t.lspCurrentFunc + "." + name
	}
	if transpiler.IsUnusable(typeName) {
		// Record the BINDING even when its type is unknown, but never over a
		// type that did resolve.
		//
		// Consumers ask this map two different questions — what type does this
		// name have, and is this name a local at all — and a name missing from
		// it answers the second one "no". That is how a local whose type could
		// not be inferred came to be documented as the package-level val it
		// shadows. NilType renders as the empty string, which every consumer of
		// the first question already treats as "no hint".
		if _, seen := t.lspVarTypes[key]; !seen {
			t.lspVarTypes[key] = transpiler.NilType{}
		}
		return
	}
	t.lspVarTypes[key] = typeName
}

// getType resolves name as an EXPRESSION: a local binding (val, var,
// parameter, pattern bind) shadows a type of the same name, and the binding's
// type is returned. Callers that hold a name in TYPE position — a type
// annotation, a type argument, a pattern's type, a receiver type — must use
// lookupTypeName instead, or a binding that happens to share the type's name
// (`struct Spec(Align Option[Align])`, `func f(Style Style)`) answers for the
// type.
func (t *galaASTTransformer) getType(name string) transpiler.Type {
	if !strings.Contains(name, ".") {
		// Local variables have the highest priority in expression position.
		for s := t.skipUseSite(t.currentScope); s != nil; s = t.skipUseSite(s.parent) {
			if typeName, ok := s.valTypes[name]; ok {
				t.traceType(nil, typeName, "scope:local:"+name)
				return typeName
			}
		}
		if typeName := t.ownGoValueType(name); typeName != nil {
			t.traceType(nil, typeName, "scope:own-go:"+name)
			return typeName
		}
	}
	return t.lookupTypeName(name)
}

// ownGoValueType returns the type of a package-level variable or constant
// this package's hand-written Go declares, or nil. By the package's import
// path the key is exact; by its name it may be a Go package of the same name
// the file imports, so then it misses.
func (t *galaASTTransformer) ownGoValueType(name string) transpiler.Type {
	if t.goTypeInfo == nil || t.packageName == "" || name == "_" {
		return nil
	}
	lookup := func(key string) transpiler.Type {
		if typ, ok := t.goTypeInfo.Variables[key]; ok && typ != nil && !typ.IsNil() {
			return typ
		}
		if typ, ok := t.goTypeInfo.Constants[key]; ok && typ != nil && !typ.IsNil() {
			return typ
		}
		return nil
	}
	if t.richAST != nil && t.richAST.OwnImportPath != "" {
		if typ := lookup(t.richAST.OwnImportPath + "." + name); typ != nil {
			return typ
		}
	}
	for _, entry := range t.importManager.All() {
		if entry.PkgName == t.packageName && !t.galaPkgPaths[entry.Path] {
			return nil
		}
	}
	return lookup(t.packageName + "." + name)
}

// lookupTypeName resolves name in the TYPE namespace only: a (possibly
// package-qualified) type known to the type metadata. Local bindings are never
// consulted — in Go, as in GALA, a type name in type position cannot be
// shadowed by a value that merely shares the name within the same declaration
// (a struct field, a parameter).
func (t *galaASTTransformer) lookupTypeName(name string) transpiler.Type {
	// 1. If name already has a dot, it might be pkg.Type - resolve alias and check directly
	if strings.Contains(name, ".") {
		resolvedName := name
		parts := strings.Split(name, ".")
		if actual, ok := t.importManager.ResolveAlias(parts[0]); ok {
			resolvedName = actual + "." + parts[1]
		}
		if _, ok := t.typeMetas[resolvedName]; ok {
			result := transpiler.ParseType(resolvedName)
			t.traceType(nil, result, "scope:qualified:"+name)
			return result
		}
		// If it has a dot but not found in metas, don't fall through to other searches
		t.traceType(nil, transpiler.NilType{}, "scope:qualified-miss:"+name)
		return transpiler.NilType{}
	}

	// 2. Use unified type resolution for type metadata lookup
	resolved := t.resolveTypeMetaName(name)
	if resolved != "" {
		result := transpiler.ParseType(resolved)
		t.traceType(nil, result, "scope:type-meta:"+name)
		return result
	}

	t.traceType(nil, transpiler.NilType{}, "scope:miss:"+name)
	return transpiler.NilType{}
}

// bindingScope returns the innermost scope that binds name, or nil. Every
// binding is recorded in vals; valTypes may lack an entry when the binding's
// type is unknown (e.g. a match binding over an uninferable scrutinee).
//
// A type parameter of the enclosing generic declaration sits between the
// declaration's scopes and the package scope (the root), as in Go, so a
// package-level binding of its name is not found.
func (t *galaASTTransformer) bindingScope(name string) *scope {
	// A default lowered at a use site sees its own bindings and the package
	// scope, never the use site's locals (see shadowingScope).
	for s := t.skipUseSite(t.currentScope); s != nil; s = t.skipUseSite(s.parent) {
		if t.typeParamHides(s, name) {
			return nil
		}
		if _, ok := s.vals[name]; ok {
			return s
		}
	}
	return nil
}

// typeParamHides reports whether a type parameter of the enclosing generic
// declaration hides s's binding of name: s is the package scope, which the
// type parameters sit inside of (see bindingScope).
func (t *galaASTTransformer) typeParamHides(s *scope, name string) bool {
	return s.parent == nil && t.activeTypeParams[name]
}

// isTopLevelBinding reports whether name resolves to a package-level binding:
// one bound in the outermost scope, not shadowed by a local.
func (t *galaASTTransformer) isTopLevelBinding(name string) bool {
	s := t.bindingScope(name)
	return s != nil && s.parent == nil
}

// scopeLookup resolves name in the scope chain: its tracked type (NilType when
// none was recorded), whether it is a val, and whether it is bound at all.
func (t *galaASTTransformer) scopeLookup(name string) (typ transpiler.Type, isVal, bound bool) {
	s := t.bindingScope(name)
	if s == nil {
		return transpiler.NilType{}, false, false
	}
	if typ = s.valTypes[name]; typ == nil {
		typ = transpiler.NilType{}
	}
	return typ, s.vals[name], true
}

func (t *galaASTTransformer) getValType(name string) transpiler.Type {
	typ, _, _ := t.scopeLookup(name)
	return typ
}

func (t *galaASTTransformer) isVal(name string) bool {
	_, isVal, bound := t.scopeLookup(name)
	return bound && isVal
}

// A val declared at package level — this package's, or one registered from
// an import — is stored in a std.Immutable[T] box, so Go code and other
// packages read it through one accessor, `name.Get()`. A val declared in a
// function, a local val, is a plain Go variable: GALA rejects writing it,
// writing a field reached through it and taking its address, so a box would
// add only a wrapper call per read and inline cost to every function that
// declares one.

// valsAreBoxed reports whether a val declaration lowered here is boxed: the
// current scope is the package scope.
func (t *galaASTTransformer) valsAreBoxed() bool {
	return t.currentScope == nil || t.currentScope.parent == nil
}

// addDeclaredVal binds a val whose declaration is lowered here, boxed or
// plain as valsAreBoxed says.
func (t *galaASTTransformer) addDeclaredVal(name string, typeName transpiler.Type) {
	if t.valsAreBoxed() {
		t.addBoxedVal(name, typeName)
		return
	}
	t.addVal(name, typeName)
}

// valKind resolves name to its binding and reports whether it is a val and
// whether that val is boxed (see addBoxedVal).
func (t *galaASTTransformer) valKind(name string) (isVal, boxed bool) {
	s := t.bindingScope(name)
	if s == nil || !s.vals[name] {
		return false, false
	}
	return true, s.boxedVals[name]
}

// isBoxedVal reports whether name resolves to a val stored in a
// std.Immutable[T] box and read as `name.Get()`: a package-level val.
func (t *galaASTTransformer) isBoxedVal(name string) bool {
	_, boxed := t.valKind(name)
	return boxed
}

// isPlainVal reports whether name resolves to a local val: immutable, but a
// plain Go variable rather than a std.Immutable[T] box.
func (t *galaASTTransformer) isPlainVal(name string) bool {
	isVal, boxed := t.valKind(name)
	return isVal && !boxed
}

func (t *galaASTTransformer) isVar(name string) bool {
	_, isVal, bound := t.scopeLookup(name)
	return bound && !isVal
}

// markMutable flags name in the innermost scope as a genuinely reassignable
// `var` binding. Call it only from real `var` declaration / `var`-parameter
// sites, never from the val-by-semantics bindings that also use addVar.
func (t *galaASTTransformer) markMutable(name string) {
	if t.currentScope != nil {
		t.currentScope.mutable[name] = true
		t.recordMutableVar(name, t.currentScope.valTypes[name])
	}
}

// isMutableVar reports whether name resolves to a genuinely reassignable `var`
// binding in the current scope chain. Plain parameters and pattern/loop binds
// (which are immutable by GALA semantics even though they live in the `var`
// bucket) return false.
func (t *galaASTTransformer) isMutableVar(name string) bool {
	// A same-named val/plain-binding in an inner scope shadows an outer
	// mutable var, so only the innermost binding counts.
	s := t.bindingScope(name)
	return s != nil && s.mutable[name]
}

// fixedBinding says why a plain Go parameter may not be reassigned.
type fixedBinding uint8

const (
	notFixed             fixedBinding = iota
	fixedParam                        // a function, method or lambda parameter not declared `var`
	fixedReceiver                     // a value receiver, which is never reassignable
	fixedPointerReceiver              // a pointer receiver, which is never reassignable either
)

// isReceiver reports whether the binding is a receiver, value or pointer.
func (f fixedBinding) isReceiver() bool {
	return f == fixedReceiver || f == fixedPointerReceiver
}

// addParam binds a function, method or lambda parameter. A parameter is
// always a plain Go parameter — an explicit `val` is a no-op marker, never a
// std.Immutable box — so it lives in the var bucket; only a reassignable
// (`var`) parameter is marked mutable, and any other is a fixed parameter the
// assignment check rejects writes to.
func (t *galaASTTransformer) addParam(name string, typeName transpiler.Type, reassignable bool) {
	if reassignable {
		t.addVar(name, typeName)
		t.markMutable(name)
		return
	}
	t.addFixed(name, typeName, fixedParam)
}

// addReceiver binds a method receiver: a plain Go receiver that can never be
// rebound, whatever its type. Mutation through it (writing a `var` field,
// calling a mutating method) is untouched; only `recv = ...` and `&recv` are
// refused. pointer says the receiver is declared `*T`; typeName is then T.
func (t *galaASTTransformer) addReceiver(name string, typeName transpiler.Type, pointer bool) {
	kind := fixedReceiver
	if pointer {
		kind = fixedPointerReceiver
	}
	t.addFixed(name, typeName, kind)
}

func (t *galaASTTransformer) addFixed(name string, typeName transpiler.Type, kind fixedBinding) {
	t.addVar(name, typeName)
	if t.currentScope == nil {
		return
	}
	if t.currentScope.fixedParams == nil {
		t.currentScope.fixedParams = make(map[string]fixedBinding)
	}
	t.currentScope.fixedParams[name] = kind
}

// fixedBindingOf reports whether name resolves to a parameter or receiver that
// may not be reassigned, and which. Shadowing mirrors isMutableVar: only the
// innermost binding counts.
func (t *galaASTTransformer) fixedBindingOf(name string) fixedBinding {
	if s := t.bindingScope(name); s != nil {
		return s.fixedParams[name]
	}
	return notFixed
}

// markInferredParam flags name in the innermost scope as a lambda parameter
// written without a type, typed by the slot the lambda fills.
func (t *galaASTTransformer) markInferredParam(name string) {
	if t.currentScope == nil {
		return
	}
	if t.currentScope.inferredParams == nil {
		t.currentScope.inferredParams = map[string]bool{}
	}
	t.currentScope.inferredParams[name] = true
}

// isInferredParam reports whether name is bound to a lambda parameter whose
// type its slot gave (markInferredParam).
func (t *galaASTTransformer) isInferredParam(name string) bool {
	s := t.bindingScope(name)
	return s != nil && s.inferredParams[name]
}

// markSendable flags name in the innermost scope as a binding whose declared
// type is the `Sendable[F]` boundary marker. Call it right after the binding is
// added (addVal/addVar) at any parameter/binding site whose type annotation is
// Sendable — see typeSrc.isSendable.
func (t *galaASTTransformer) markSendable(name string) {
	if t.currentScope != nil {
		t.currentScope.sendable[name] = true
	}
}

// isSendableBinding reports whether name resolves to a binding DECLARED with a
// `Sendable[F]` type in the current scope chain. Shadowing mirrors isMutableVar:
// a same-named binding introduced in an inner scope (without the Sendable
// annotation) shadows an outer Sendable one, so the search stops at the first
// scope that binds the name at all.
func (t *galaASTTransformer) isSendableBinding(name string) bool {
	s := t.bindingScope(name)
	return s != nil && s.sendable[name]
}

// lookupLocalBinding returns the tracked type of a local binding (val/var/param
// or pattern/loop bind) and whether name is bound anywhere in the current scope
// chain. A name that is NOT locally bound (a top-level function, a type, a
// package, an imported symbol) returns (_, false) — the concurrency check uses
// this to ignore captures that are not local bindings.
//
// A binding whose type was never recorded counts as unbound here, so the
// concurrency check does not reject it for an unknown type.
func (t *galaASTTransformer) lookupLocalBinding(name string) (transpiler.Type, bool) {
	if s := t.bindingScope(name); s != nil {
		if typ, ok := s.valTypes[name]; ok && typ != nil {
			return typ, true
		}
	}
	return transpiler.NilType{}, false
}

// importedPackageVal returns the package-level binding the selector `x.sel`
// names in an imported GALA package, or nil when x is not a named import, the
// package declares no such binding, or a local binding named x shadows it.
// Called for every qualified selector, so the map lookups run before the
// scope walk.
func (t *galaASTTransformer) importedPackageVal(x, sel string) *transpiler.PackageValMetadata {
	if t.richAST == nil || (len(t.richAST.ImportedVals) == 0 && len(t.richAST.ImportedEmbedVals) == 0) || t.importManager == nil {
		return nil
	}
	entry, isGala, ok := t.importForQualifier(x)
	if !ok || !isGala || entry.IsDot {
		return nil
	}
	pv := t.richAST.ImportedVals[entry.Path][sel]
	if pv == nil {
		pv = t.importedEmbedVal(entry.Path, sel)
	}
	if pv == nil || t.bindingScope(x) != nil {
		return nil
	}
	return pv
}

// importedEmbedVal is the binding of the exported `embed val` name of the
// GALA package at path, or nil: of its embed type (see embedValType),
// read as the plain Go var it is (see importedEmbed).
func (t *galaASTTransformer) importedEmbedVal(path, name string) *transpiler.PackageValMetadata {
	typeName, ok := t.richAST.ImportedEmbedVals[path][name]
	if !ok {
		return nil
	}
	return &transpiler.PackageValMetadata{Name: name, Type: embedValType(typeName)}
}

// importedEmbed reports whether the selector `x.sel` names an `embed val`
// of a GALA package the file imports as x: a val to this package, though
// its binding is no Immutable box (importedEmbedVal), so no mutable place
// to lend to an `inout` parameter, as its dot-imported binding is none.
func (t *galaASTTransformer) importedEmbed(x, sel string) bool {
	if t.richAST == nil || len(t.richAST.ImportedEmbedVals) == 0 || t.importManager == nil {
		return false
	}
	entry, isGala, ok := t.importForQualifier(x)
	if !ok || !isGala || entry.IsDot || t.richAST.ImportedVals[entry.Path][sel] != nil {
		return false
	}
	_, isEmbed := t.richAST.ImportedEmbedVals[entry.Path][sel]
	return isEmbed
}

// binding is a val/var reference resolved to its declaration. pkg is the
// import qualifier of an imported package-level binding, "" for a scoped one.
type binding struct {
	pkg, name string
	typ       transpiler.Type // element type; NilType when unknown
	isVal     bool
	boxed     bool // a val read through its std.Immutable box: `name.Get()`
}

// String is the binding's source spelling: `name` or `pkg.name`.
func (b binding) String() string {
	if b.pkg == "" {
		return b.name
	}
	return b.pkg + "." + b.name
}

// lookupBinding resolves `name` from scope (dot-imported bindings included)
// when pkg is "", else `pkg.name` from the imported package's bindings.
func (t *galaASTTransformer) lookupBinding(pkg, name string) (binding, bool) {
	if pkg != "" {
		if pv := t.importedPackageVal(pkg, name); pv != nil {
			return binding{pkg: pkg, name: name, typ: pv.Type, isVal: pv.IsVal || t.importedEmbed(pkg, name), boxed: pv.IsVal && !pv.Boxed}, true
		}
		return binding{}, false
	}
	typ, isVal, bound := t.scopeLookup(name)
	return binding{name: name, typ: typ, isVal: isVal, boxed: t.isBoxedVal(name)}, bound
}

// bindingRef resolves the binding expr reads: the reference itself (`name`,
// `pkg.Name`) or a boxed val's `.Get()` unwrap of it.
func (t *galaASTTransformer) bindingRef(expr ast.Expr) (binding, bool) {
	switch e := expr.(type) {
	case *ast.CallExpr:
		// Only a `.Get()` directly on the reference is the val's unwrap; in
		// `v.Get().Get()` the outer call is a method of the unwrapped value.
		get, ok := e.Fun.(*ast.SelectorExpr)
		if !ok || get.Sel.Name != transpiler.MethodGet || len(e.Args) != 0 {
			return binding{}, false
		}
		if _, nested := get.X.(*ast.CallExpr); nested {
			return binding{}, false
		}
		b, ok := t.bindingRef(get.X)
		return b, ok && b.boxed
	case *ast.Ident:
		return t.lookupBinding("", e.Name)
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			return t.lookupBinding(x.Name, e.Sel.Name)
		}
	}
	return binding{}, false
}

// bindingRead builds the Go expression reading b, with a boxed val unwrapped
// from its std.Immutable[T].
func (t *galaASTTransformer) bindingRead(b binding) ast.Expr {
	if b.pkg != "" {
		return t.unwrapImmutable(&ast.SelectorExpr{X: ast.NewIdent(b.pkg), Sel: ast.NewIdent(b.name)})
	}
	id := ast.NewIdent(b.name)
	t.markSourceRef(id)
	if b.boxed {
		return &ast.CallExpr{Fun: &ast.SelectorExpr{X: id, Sel: ast.NewIdent(transpiler.MethodGet)}}
	}
	return id
}

// isBoxedPackageVal reports whether name is a package-level val of this
// package that the analyzer marked as the box of the box var it reads
// (#1701).
func (t *galaASTTransformer) isBoxedPackageVal(name string) bool {
	if t.richAST == nil {
		return false
	}
	pv := t.richAST.PackageVals[name]
	return pv != nil && pv.IsVal && pv.Boxed
}

// importedValBox is the box `pkg.Name` that e, the lowered read
// `pkg.Name.Get()`, unwraps, when pkg.Name is an imported val that is the box
// of a box var (#1701); nil otherwise. Asked only of the suffix that reads
// pkg.Name (lowerSuffix): a later `.Get()` is a call on what the box holds.
func (t *galaASTTransformer) importedValBox(e ast.Expr) ast.Expr {
	get := immutableGetReceiver(e)
	if get == nil {
		return nil
	}
	return t.importedBoxed(get.X, true)
}

// importedBoxed is e, a selector `pkg.Name`, when pkg.Name is a package-level
// val (isVal) or var of another GALA package that holds a box: a box var, or
// a val that is a box var's box (#1701). nil otherwise.
func (t *galaASTTransformer) importedBoxed(e ast.Expr, isVal bool) ast.Expr {
	sel, ok := e.(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return nil
	}
	if pv := t.importedPackageVal(pkg.Name, sel.Sel.Name); pv != nil && pv.IsVal == isVal && pv.Boxed {
		return sel
	}
	return nil
}

// registerPackageVal binds a package-level val/var in the current scope.
func (t *galaASTTransformer) registerPackageVal(name string, meta *transpiler.PackageValMetadata) {
	switch {
	case meta.IsVal && meta.Boxed:
		// A val that reads a box var is that box (#1701), read as a box
		// var is.
		t.addVal(name, meta.Type)
		t.markBoxVar(name)
	case meta.IsVal:
		t.addBoxedVal(name, meta.Type)
	default:
		t.addVar(name, meta.Type)
		if meta.Boxed {
			t.markBoxVar(name)
		}
	}
	if meta.Certain && t.certainType(meta.Type) {
		t.markCertainType(name)
	}
}

// packageValCertain reports whether name, a package-level binding this file
// declares with type typ, is one the analyzer marked certain with that type
// (PackageValMetadata.Certain), as every other file of the package reads it
// (registerPackageVal).
func (t *galaASTTransformer) packageValCertain(name string, typ transpiler.Type) bool {
	if !t.valsAreBoxed() || t.richAST == nil {
		return false
	}
	meta := t.richAST.PackageVals[name]
	return meta != nil && meta.Certain && t.certainType(meta.Type) && t.sameUnaliased(meta.Type, typ)
}

// registerDotImportedVals binds the bindings of every dot-imported GALA package
// under their bare names, after the current package's own (which win a clash).
func (t *galaASTTransformer) registerDotImportedVals() {
	t.dotImportedVals = nil
	if t.richAST == nil || (len(t.richAST.ImportedVals) == 0 && len(t.richAST.ImportedEmbedVals) == 0) || t.currentScope == nil {
		return
	}
	bind := func(name string, entry *ImportEntry, register func()) {
		if _, bound := t.currentScope.vals[name]; !bound {
			register()
			if t.dotImportedVals == nil {
				t.dotImportedVals = make(map[string]*ImportEntry)
			}
			t.dotImportedVals[name] = entry
		}
	}
	for _, entry := range t.importManager.All() {
		if !entry.IsDot {
			continue
		}
		for name, meta := range t.richAST.ImportedVals[entry.Path] {
			if meta != nil {
				bind(name, entry, func() { t.registerPackageVal(name, meta) })
			}
		}
		// An embed val is a val, but no Immutable box (importedEmbedVal).
		for name := range t.richAST.ImportedEmbedVals[entry.Path] {
			meta := t.importedEmbedVal(entry.Path, name)
			bind(name, entry, func() { t.addVal(name, meta.Type) })
		}
	}
}

func (t *galaASTTransformer) getFunction(name string) *transpiler.FunctionMetadata {
	// A qualified name resolves against what this file binds the qualifier to
	// (see qualifiedFunction): Go's `time.Now()` must not pick up the defaults
	// or parameter types of a GALA `time.Now` that a sibling file imported. A
	// default lowered from another package was written against THAT package's
	// imports, so it keeps the package-name lookup below.
	qualifier, sel, qualified := strings.Cut(name, ".")
	// A type parameter of the enclosing declaration shadows every function of
	// its name.
	if !qualified && t.activeTypeParams[name] {
		return nil
	}
	if qualified && !t.loweringForeignDefault() {
		if fm, bound := t.qualifiedFunction(qualifier, sel); bound {
			return fm
		}
	}
	// A bare name bound in scope (a val, var, parameter or lambda parameter)
	// shadows a package-level function of that name, as in Go: the call is to
	// the binding, so its result and argument types must not come from the
	// function's signature.
	if !qualified && t.shadowingScope(name) != nil {
		return nil
	}
	// Use unified resolution to find the function
	resolved, found := t.resolveTypeName(name, func(n string) bool {
		_, ok := t.functions[n]
		return ok
	})
	if found {
		return t.functions[resolved]
	}
	fm, _ := t.unshadowedFunctionByName(name)
	return fm
}

// shadowingScope returns the innermost scope whose binding of name shadows a
// package-level function of that name, or nil. While a declared default is
// being lowered at a use site, only the scopes the default opens itself (its
// receiver, its lambdas' parameters) count: the use site's locals were not in
// scope where the default was written.
func (t *galaASTTransformer) shadowingScope(name string) *scope {
	var useScope *scope
	if t.loweringDefault != nil {
		useScope = t.loweringDefault.useScope
	}
	for s := t.currentScope; s != nil && s != useScope; s = s.parent {
		if _, ok := s.vals[name]; ok {
			return s
		}
	}
	return nil
}

// functionByName looks up a GALA function referenced by a bare name. While a
// default declared in another package is being lowered, a bare name there is
// one of THAT package's functions: `OnClose func() int = DefaultClose`
// references lib's DefaultClose, which this package knows only as
// "lib.DefaultClose". Type queries on the lowered default (the by-name sugar's
// "is this already a function?", a call's result type) resolve it through
// here; the name itself is qualified once the whole default is lowered.
//
// A name bound in scope (a local, a parameter; see shadowingScope) is that
// binding, not a function. Functions are keyed the way the analyzer keys
// them: bare in `main`/`test`, "pkg.Name" in any other package — the current
// package's own, then the ones a dot import brings into scope. Looking up only
// the bare name would miss every same-package function of a named package and
// every dot-imported one.
func (t *galaASTTransformer) functionByName(name string) (*transpiler.FunctionMetadata, bool) {
	if t.shadowingScope(name) != nil {
		return nil, false
	}
	return t.unshadowedFunctionByName(name)
}

// unshadowedFunctionByName is functionByName for a name already known not to
// be shadowed by a local binding.
func (t *galaASTTransformer) unshadowedFunctionByName(name string) (*transpiler.FunctionMetadata, bool) {
	// A foreign default's bare names are its own package's, then those of
	// the packages its file dot-imports (in scope while it is lowered, see
	// WithForeignQualifiers). At a use site that keys its own functions bare,
	// those bare keys are out of its reach (see useSiteBareKeysForeign).
	if !t.useSiteBareKeysForeign() {
		if fm, ok := t.functions[name]; ok {
			return fm, true
		}
	}
	if t.loweringForeignDefault() {
		if fm := t.functions[t.loweringDefault.src.pkg+"."+name]; fm != nil {
			return fm, true
		}
	} else if key := ownFunctionKey(t.packageName, name); key != name {
		if fm := t.functions[key]; fm != nil {
			return fm, true
		}
	}
	if t.importManager != nil {
		for _, entry := range t.importManager.All() {
			if !entry.IsDot || !t.galaPkgPaths[entry.Path] {
				continue
			}
			if fm := t.importedFunction(entry, name); fm != nil {
				return fm, true
			}
		}
	}
	return nil, false
}

// loweringForeignDefault reports whether a default declared in another
// package is being lowered, so its names resolve in that package.
func (t *galaASTTransformer) loweringForeignDefault() bool {
	d := t.loweringDefault
	return d != nil && d.src.pkg != "" && d.src.pkg != t.packageName
}

// lexicallyScoped reports whether src, the default being lowered, is from
// another file — of this package or another one — whose imports were
// recorded: its names then resolve through that file's imports alone (see
// WithForeignQualifiers).
func (t *galaASTTransformer) lexicallyScoped(src defaultSource) bool {
	d := t.loweringDefault
	return d != nil && d.foreign && src.Scope != nil
}

// ownFunctionKey is the t.functions key of function name declared in package
// pkg, mirroring the analyzer: `main` and `test` register bare names, every
// other package registers "pkg.Name".
func ownFunctionKey(pkg, name string) string {
	if pkg == "" || pkg == "main" || pkg == "test" {
		return name
	}
	return pkg + "." + name
}

// qualifiedFunction resolves the selector `qualifier.name`, as written in THIS
// file, to GALA function metadata. t.functions is keyed by package NAME and
// merged across every file of the package, so a qualifier only reads it when
// this file binds that qualifier to a GALA import: Go's `strings` must not
// pick up the signatures of GALA's `strings` that a sibling imported.
//
// bound reports whether this file binds the qualifier at all — to a local (the
// selector is then a method or field of that value), a Go import, or a GALA
// import. When it does, fm is the whole answer, nil unless the qualifier is a
// GALA import declaring name.
func (t *galaASTTransformer) qualifiedFunction(qualifier, name string) (fm *transpiler.FunctionMetadata, bound bool) {
	if t.bindingScope(qualifier) != nil {
		return nil, true
	}
	if t.importManager == nil {
		return nil, false
	}
	entry, isGala, ok := t.importForQualifier(qualifier)
	if !ok {
		return nil, false
	}
	if !isGala {
		return nil, true
	}
	return t.importedFunction(entry, name), true
}

// importedFunction returns the function name of the GALA package entry
// imports, or nil. A package that shares its name with another the file
// reaches is recorded under its own key, which entry.PkgName holds (see
// transpiler.PackageKey).
func (t *galaASTTransformer) importedFunction(entry *ImportEntry, name string) *transpiler.FunctionMetadata {
	if entry.PkgName == t.packageName {
		return nil // the compiled package's own functions hold that key
	}
	return t.functions[ownFunctionKey(entry.PkgName, name)]
}

// functionForQualifier is qualifiedFunction for callers that only need the
// GALA function, if there is one.
func (t *galaASTTransformer) functionForQualifier(qualifier, name string) (*transpiler.FunctionMetadata, bool) {
	fm, _ := t.qualifiedFunction(qualifier, name)
	return fm, fm != nil
}

// skipUseSite returns s, or, when s is the use site of the default being
// lowered, the package scope: a default sees its own bindings and the package
// scope, never the locals of the code it is lowered into.
func (t *galaASTTransformer) skipUseSite(s *scope) *scope {
	if t.loweringDefault == nil || s == nil || s != t.loweringDefault.useScope {
		return s
	}
	for s.parent != nil {
		s = s.parent
	}
	return s
}
