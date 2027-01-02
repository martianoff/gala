package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// A Go call's results as one GALA value
//
// GALA has no multi-value expressions: an expression is one value. A Go
// function that returns several results is therefore presented as ONE value
// wherever its call is used as a value:
//
//	(T, error)        → Try[T]               std.GoTry(call)
//	(A, B, error)     → Try[Tuple[A, B]]     std.GoTry2(call)    … GoTry10
//	(A, B)            → Tuple[A, B]          std.GoTuple(call)
//	(A, B, C)         → Tuple3[A, B, C]      std.GoTuple3(call)  … GoTuple10
//
// Go spreads a multi-value call over the parameters of the function it is
// passed to (`f(g())`), and each helper takes exactly the call's results, so
// the generated Go is the call wrapped once and the helper's type arguments
// are left to Go's inference.
//
// The conversion is made where the call is built (applyCallSuffix), so
// every single-value position sees the GALA value: a binding, a match
// subject, an argument, a lambda or function result, a branch, a receiver.
// The few positions that take the call's results one by one read the raw call
// back out of the wrapper (rawGoCall). When the call's arguments are evaluated
// into temporaries to keep their written order, the raw call is the call of
// the function literal holding them, which returns the Go call's results
// (sequenceGoResults; goCallee gives the Go call's callee):
//
//   - a multi-name binding, `val a, err = goCall()` (also var, := and `=`),
//   - `Try(goCall())` / `Try(() => goCall())`, which already mean "run this and
//     turn an error into a Failure", so they keep producing Try[T] rather
//     than Try[Try[T]] (see tryThunkValue),
//   - the sole argument of a Go function whose parameters take the results
//     one for one (`template.Must(tmpl.Parse(s))`), which Go spreads
//     (spreadGoResultArg),
//   - a statement, whose value is discarded (dropDiscardedGoResults).
//
// A call whose only result is `error` is one value already, and stays an
// `error`: a signature cannot tell a call that fails (`os.Remove`) from one
// that builds an error (`errors.New`). Only Try(...) reads it as a failure.

// goResult records one Go call converted to a GALA value.
type goResult struct {
	transpiler.GoResultValue
	raw    *ast.CallExpr // the Go call itself, or the call of the function literal sequencing its arguments (sequenceGoResults), yielding every result
	callee ast.Expr      // the Go call's callee as lowered, before sequencing may read it into a temporary
	// element is set for a call of a function read from a slice, array or map.
	element bool
	site    callSrc // the call, for quoting the callee in a diagnostic
	via     string  // the name the value was read through (`data` of `val data = os.ReadFile(p)`); "" for the call itself
}

// count is the number of the call's results, a trailing error included.
func (r *goResult) count() int {
	if r.Fails {
		return r.Values + 1
	}
	return r.Values
}

// call renders the call for a diagnostic: `os.ReadFile(...)`.
func (r *goResult) call() string {
	if r.site.calleeText() == "" {
		return "this call"
	}
	return "`" + r.source() + "`"
}

// source renders the call as a pasteable placeholder: `os.ReadFile(...)`, or
// `...` when the callee is not worth quoting.
func (r *goResult) source() string {
	callee := r.site.calleeText()
	if callee == "" {
		return "..."
	}
	return callee + "(...)"
}

// text renders the call as written, `down(k - 1)`, for a hint to paste, or
// as source does when it is not worth quoting.
func (r *goResult) text() string {
	if text := r.site.text(); text != "" {
		return text
	}
	return r.source()
}

// liftGoResults converts expr, a call just built from its suffix, to one GALA
// value when it calls a Go function with two or more results. Anything else is
// returned unchanged.
func (t *galaASTTransformer) liftGoResults(expr ast.Expr, c callSrc) (ast.Expr, error) {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return expr, nil
	}
	// The signature first: it answers at once for almost every call (no Go
	// type info, or a single result), before the guards that infer types.
	sig := t.resolveGoCallSignature(call)
	if sig != nil && (len(sig.Returns) < 2 || t.isImmutableUnwrapCall(call)) {
		return expr, nil
	}
	if sig == nil || t.isGalaCallee(call) {
		// A GALA function declaring a Go result list, or a value of a
		// function type with several results, is called as Go's are.
		sig = t.declaredGoResultsSignature(call)
	}
	if sig == nil {
		return expr, nil
	}
	returns := t.instantiateGoSignatureReturns(sig, call.Args, t.callSiteTypeArgs(call), call.Ellipsis != token.NoPos)
	value, _ := transpiler.GoResultValueOf(returns)
	element := t.marked(ast.Unparen(call.Fun), operandElement)
	if element && value.Values > transpiler.MaxGoResultValues {
		// It can still be bound to names, or spread.
		return expr, nil
	}
	// The call's source is kept by position (site): diagnostics quote the
	// callee (source) or, for a hint to paste, the whole call (text).
	res := &goResult{GoResultValue: value, raw: call, callee: calleeCopy(call.Fun), element: element, site: callSrc{post: c.post, suffix: c.suffix}}
	if value.Values > transpiler.MaxGoResultValues {
		line, col := c.start()
		return nil, galaerr.NewCodedSemanticError(galaerr.CodeGoCallResultAsValue, line, col,
			fmt.Sprintf("%s returns %d values, more than the %d a Tuple holds, so it has no GALA value", res.call(), value.Values, transpiler.MaxGoResultValues),
			fmt.Sprintf("bind the results by name: `val %s = %s`", transpiler.PlaceholderNames(res.count(), res.Fails), res.source()))
	}
	wrapper := &ast.CallExpr{Fun: t.stdHelperIdent(goResultHelper(value.Values, res.Fails)), Args: []ast.Expr{call}}
	if t.goResults == nil {
		t.goResults = make(map[*ast.CallExpr]*goResult)
		t.goResultsByRaw = make(map[*ast.CallExpr]*goResult)
	}
	t.goResults[wrapper] = res
	t.goResultsByRaw[call] = res
	if !res.Type.IsNil() {
		t.exprTypeCache[wrapper] = res.Type
	}
	return wrapper, nil
}

// goCallResults are the result types of expr when it is a Go call that
// liftGoResults converted, passed on as its raw results (see
// spreadGoResultArg), read from the one value it was converted to; nil
// otherwise.
func (t *galaASTTransformer) goCallResults(expr ast.Expr) []transpiler.Type {
	res := t.goResultsByRaw[asCall(expr)]
	if res == nil {
		return nil
	}
	results, _ := transpiler.GoResultsOf(res.Type, res.count())
	return results
}

// spreadsSoleArg is Go's `f(g())` rule: a call of a function with params
// parameters (variadic: the last one is variadic) whose arguments are
// argCount passes a sole argument that Go spreads over the parameters, one
// result each, when there is one argument and two or more parameters and the
// function is not variadic. Every place that reads such a call — the argument
// check, the raw results passed through, the type arguments inferred from
// them — goes through it.
func spreadsSoleArg(argCount, params int, variadic bool) bool {
	return argCount == 1 && params > 1 && !variadic
}

// goResultHelper names the std function that converts n values (plus an error
// when fails) to one GALA value.
func goResultHelper(n int, fails bool) string {
	switch {
	case fails && n == 1:
		return "GoTry"
	case fails:
		return fmt.Sprintf("GoTry%d", n)
	case n == 2:
		return "GoTuple"
	default:
		return fmt.Sprintf("GoTuple%d", n)
	}
}

// stdIsInScope reports whether std's names are reachable without a qualifier:
// in std itself, or where it is dot-imported.
func (t *galaASTTransformer) stdIsInScope() bool {
	return t.packageName == registry.StdPackageName || t.importManager.IsDotImported(registry.StdPackageName)
}

// stdHelperIdent references a std function the way stdIdent does, without
// marking the std import as needed: a converted call that ends up discarded is
// unwrapped again, and an import kept only for it would be unused. The import
// is claimed for the wrappers that survive (dropDiscardedGoResults).
func (t *galaASTTransformer) stdHelperIdent(name string) ast.Expr {
	if t.stdIsInScope() {
		return ast.NewIdent(name)
	}
	return &ast.SelectorExpr{X: ast.NewIdent(registry.StdPackageName), Sel: ast.NewIdent(name)}
}

// isGalaCallee reports whether call names a GALA function or method, which
// never returns several values even when a Go function of the same name does.
func (t *galaASTTransformer) isGalaCallee(call *ast.CallExpr) bool {
	_, ok := t.galaCalleeResult(call)
	return ok
}

// galaCalleeResult returns the declared result type of the GALA function or
// method call names, and whether it names one.
func (t *galaASTTransformer) galaCalleeResult(call *ast.CallExpr) (transpiler.Type, bool) {
	fn, m, _ := t.galaCallee(call)
	switch {
	case m != nil:
		return m.ReturnType, true
	case fn != nil:
		return fn.ReturnType, true
	}
	return nil, false
}

// galaFunc is the GALA function call names (nil for none) when its callee
// is a function's name, bare or package-qualified (isFunc): no receiver's
// type is asked.
func (t *galaASTTransformer) galaFunc(call *ast.CallExpr) (fn *transpiler.FunctionMetadata, isFunc bool) {
	fun, _ := t.splitCallee(call.Fun)
	switch f := fun.(type) {
	case *ast.Ident:
		return t.getFunction(f.Name), true
	case *ast.SelectorExpr:
		if t.isImportIdent(f.X) {
			return t.getFunction(f.X.(*ast.Ident).Name + "." + f.Sel.Name), true
		}
	}
	return nil, false
}

// galaCallee is the GALA function (fn) or method (m) call names, with the
// receiver a method is called on; all nil for any other callee.
func (t *galaASTTransformer) galaCallee(call *ast.CallExpr) (fn *transpiler.FunctionMetadata, m *transpiler.MethodMetadata, recv ast.Expr) {
	// A method of a generic type, lowered to a free function of the receiver.
	if m := t.genericMethodCalls[call]; m != nil {
		if len(call.Args) > 0 {
			recv = call.Args[0]
		}
		return nil, m, recv
	}
	if fn, isFunc := t.galaFunc(call); isFunc {
		return fn, nil, nil
	}
	fun, _ := t.splitCallee(call.Fun)
	if f, isSel := fun.(*ast.SelectorExpr); isSel {
		_, key := t.resolveReceiverTypeAndLookupKey(f.X, f.Sel.Name)
		if meta := t.getTypeMeta(key); meta != nil {
			// A Go type's metadata, synthesized from Go, holds Go methods.
			if m, ok := meta.Methods[f.Sel.Name]; ok && !m.GoDeclared {
				return nil, m, f.X
			}
		}
	}
	return nil, nil, nil
}

// declaredGoResultsSignature returns the signature of a call whose callee GALA
// declares with several Go results: a GALA function or method with a Go
// result list (`func (c *Counter) Write(p []byte) (int, error)`; a generic
// one is lowered to a free function, see recordGenericGoResultCall), or a local
// value of a function type with several results (`val get =
// sync.OnceValues(...)`, a struct field, the result of a call). nil for any
// other call.
func (t *galaASTTransformer) declaredGoResultsSignature(call *ast.CallExpr) *transpiler.GoFuncSignature {
	if sig := t.genericGoResultCalls[call]; sig != nil {
		return sig
	}
	fun, _ := t.splitCallee(call.Fun)
	// A boxed (package-level) val is called through its Immutable wrapper:
	// `get.Get()()`.
	if sel := immutableGetReceiver(fun); sel != nil {
		if id, ok := sel.X.(*ast.Ident); ok && t.isBoxedVal(id.Name) {
			fun = id
		}
	}
	switch f := fun.(type) {
	case *ast.Ident:
		if t.shadowingScope(f.Name) != nil {
			if ft := t.resolveTranspilerTypeAsFuncType(t.getType(f.Name)); ft != nil && len(ft.Results) >= 2 {
				return goResultsSignature(ft.Params, nil, ft.Variadic, ft.Results, nil)
			}
			return nil
		}
		if fm := t.hiddenSignatureFunc(t.getFunction(f.Name)); fm != nil {
			if fm.GoResults != nil {
				return goResultsSignature(fm.ParamTypes, fm.ParamNames, fm.Variadic, fm.GoResults, fm.TypeParams)
			}
			return nil
		}
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && t.importManager.IsPackage(id.Name) && t.bindingScope(id.Name) == nil {
			if fm := t.getFunction(id.Name + "." + f.Sel.Name); fm != nil && fm.GoResults != nil {
				return goResultsSignature(fm.ParamTypes, fm.ParamNames, fm.Variadic, fm.GoResults, fm.TypeParams)
			}
			return nil
		}
		recvType, key := t.resolveReceiverTypeAndLookupKey(f.X, f.Sel.Name)
		if meta := t.getTypeMeta(key); meta != nil {
			if m := t.hiddenSignatureMethod(meta, meta.Methods[f.Sel.Name]); m != nil {
				if m.GoResults != nil {
					// The receiver's type arguments in place of its
					// type's parameters (`T` of a `Box[int]`).
					subst := t.receiverTypeArgSubst(recvType, withReceiverTypeParams(meta, m))
					return goResultsSignature(t.substituteGoTypeParamsIn(m.ParamTypes, subst), m.ParamNames, m.Variadic, t.substituteGoTypeParamsIn(m.GoResults, subst), m.TypeParams)
				}
				return nil
			}
		}
	}
	// Any other value of a function type with several results: a struct
	// field, a package-level val, the result of a call. Most callees are none
	// of these, so the type is probed without counting a give-up as an
	// inference failure.
	if ft := t.resolveTranspilerTypeAsFuncType(t.probeExprType(fun)); ft != nil && len(ft.Results) >= 2 {
		return goResultsSignature(ft.Params, nil, ft.Variadic, ft.Results, nil)
	}
	return nil
}

// receiverTypeArgSubst maps the type parameters of meta, the type of a method's
// receiver, to the type arguments of recvType, the receiver's type.
func (t *galaASTTransformer) receiverTypeArgSubst(recvType transpiler.Type, meta *transpiler.TypeMetadata) map[string]transpiler.Type {
	subst := map[string]transpiler.Type{}
	if meta == nil {
		return subst
	}
	args := t.getReceiverTypeArgTypes(recvType)
	for i, tp := range meta.TypeParams {
		if i < len(args) {
			subst[tp] = args[i]
		}
	}
	return subst
}

// goResultsSignature is the signature of a callee with these parameters
// (names may be nil; the last one variadic when variadic) that declares the
// Go result list results.
func goResultsSignature(params []transpiler.Type, names []string, variadic bool, results []transpiler.Type, typeParams []string) *transpiler.GoFuncSignature {
	return &transpiler.GoFuncSignature{Params: goParams(params, names), IsVariadic: variadic && len(params) > 0, Returns: results, TypeParams: typeParams}
}

// goParams pairs parameter types with their names (names may be nil).
func goParams(types []transpiler.Type, names []string) []transpiler.GoParam {
	params := make([]transpiler.GoParam, len(types))
	for i, typ := range types {
		params[i].Type = typ
		if i < len(names) {
			params[i].Name = names[i]
		}
	}
	return params
}

// isImmutableUnwrapCall reports whether expr is the `.Get()` that
// unwrapImmutable inserts to read a val through its std.Immutable wrapper.
func (t *galaASTTransformer) isImmutableUnwrapCall(expr ast.Expr) bool {
	sel := immutableGetReceiver(expr)
	if sel == nil {
		return false
	}
	// A val's scope entry records the unwrapped type, so the wrapper is
	// recognised by the name being a boxed (package-level) val. A user-written
	// `v.Get()` on one arrives as `v.Get().Get()`, whose receiver is a call,
	// not the name; on a local val, a plain variable, it is the value's own Get.
	if id, ok := sel.X.(*ast.Ident); ok && t.isBoxedVal(id.Name) {
		return true
	}
	return t.isImmutableType(t.getExprTypeName(sel.X))
}

// immutableGetReceiver returns the selector of a zero-argument `.Get()` call,
// the shape of an Immutable unwrap, and nil for anything else.
func immutableGetReceiver(expr ast.Expr) *ast.SelectorExpr {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 0 {
		return nil
	}
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != transpiler.MethodGet {
		return nil
	}
	return sel
}

// rawGoCall returns the call inside a converted value, yielding every result
// (the Go call, or the function literal sequencing its arguments: goCallee
// gives the Go call's callee), and expr itself otherwise. Positions that take a
// call's results one by one read it back through here.
func (t *galaASTTransformer) rawGoCall(expr ast.Expr) ast.Expr {
	if call, ok := expr.(*ast.CallExpr); ok {
		if res := t.goResults[call]; res != nil {
			return res.raw
		}
	}
	return expr
}

// rawBoundCall is rawGoCall for expr, what several names are bound to, through
// parentheses: `val n, err = (ps[0](s))`. Any other value keeps its own, as
// `(m[k])` does, whose names then have no type.
func (t *galaASTTransformer) rawBoundCall(expr ast.Expr) ast.Expr {
	if raw := t.rawGoCall(ast.Unparen(expr)); raw != ast.Unparen(expr) {
		return raw
	}
	return expr
}

// goResultOf returns the conversion expr carries: expr is a converted Go call,
// or reads a val bound to one. nil otherwise, and nil when the converted
// value's type is unknown, since no misuse can then be judged.
func (t *galaASTTransformer) goResultOf(expr ast.Expr) *goResult {
	// Nothing is converted until a Go call is, so most files stop here.
	if len(t.goResults) == 0 {
		return nil
	}
	expr = ast.Unparen(expr)
	if call, ok := expr.(*ast.CallExpr); ok {
		if res := t.goResults[call]; res != nil {
			return typedGoResult(res)
		}
		// A package-level val read through its Immutable wrapper: `data.Get()`.
		// On a local val, which is a plain variable, that is a call of the
		// value's own Get.
		if sel := immutableGetReceiver(call); sel != nil {
			if id, ok := sel.X.(*ast.Ident); ok && t.isBoxedVal(id.Name) {
				expr = sel.X
			}
		}
	}
	if id, ok := expr.(*ast.Ident); ok && (t.isVal(id.Name) || t.isVar(id.Name)) {
		if res := t.boundGoResult(id.Name); res != nil {
			named := *res
			named.via = id.Name
			return typedGoResult(&named)
		}
	}
	return nil
}

func typedGoResult(res *goResult) *goResult {
	if res.Type.IsNil() {
		return nil
	}
	return res
}

// bindGoResult remembers that name is bound to a converted Go call, so a later
// misuse of the name can say where its Try or Tuple came from.
func (t *galaASTTransformer) bindGoResult(name string, value ast.Expr) {
	if t.currentScope == nil {
		return
	}
	res := t.goResultOf(value)
	if res == nil {
		if t.currentScope.goResults != nil {
			delete(t.currentScope.goResults, name)
		}
		return
	}
	if t.currentScope.goResults == nil {
		t.currentScope.goResults = make(map[string]*goResult)
	}
	t.currentScope.goResults[name] = res
}

// boundGoResult finds the conversion a name was bound to in the innermost scope
// that binds the name.
func (t *galaASTTransformer) boundGoResult(name string) *goResult {
	for s := t.skipUseSite(t.currentScope); s != nil; s = t.skipUseSite(s.parent) {
		if _, bound := s.vals[name]; bound {
			return s.goResults[name]
		}
	}
	return nil
}

// dropDiscardedGoResults unwraps converted calls whose value is discarded: an
// expression statement, and the call of a `go` or `defer` statement, which Go
// would otherwise evaluate at once as an argument of the helper. A conversion
// that remains claims the std import.
//
// One walk does both: ast.Inspect visits a node's children after the node, so
// a wrapper replaced by its raw call is never visited, and every conversion the
// walk meets is one that stays. The file is walked rather than the map because
// a conversion built while lowering an alternative that was then thrown away
// is in the map but not in the file.
func (t *galaASTTransformer) dropDiscardedGoResults(file *ast.File) {
	if len(t.goResults) == 0 {
		return
	}
	raw := func(call *ast.CallExpr) *ast.CallExpr {
		if res := t.goResults[call]; res != nil {
			return res.raw
		}
		return call
	}
	needsStd := !t.stdIsInScope()
	ast.Inspect(file, func(n ast.Node) bool {
		switch s := n.(type) {
		case *ast.ExprStmt:
			s.X = t.rawGoCall(s.X)
		case *ast.GoStmt:
			s.Call = raw(s.Call)
		case *ast.DeferStmt:
			s.Call = raw(s.Call)
		case *ast.CallExpr:
			if needsStd && t.goResults[s] != nil {
				t.needsStdImport = true
			}
		}
		return true
	})
}

// spreadGoResultArg returns the raw Go call when arg is the sole argument
// (argCount 1) of a call to a Go function whose parameters take that call's
// results one for one — `template.Must(tmpl.Parse(text))`, which Go spreads —
// and arg itself otherwise. sig may be nil.
func (t *galaASTTransformer) spreadGoResultArg(sig *transpiler.GoFuncSignature, argCount int, arg ast.Expr) ast.Expr {
	if sig == nil || !spreadsSoleArg(argCount, len(sig.Params), sig.IsVariadic) {
		return arg
	}
	if res := t.goResults[asCall(ast.Unparen(arg))]; res != nil && res.count() == len(sig.Params) {
		return res.raw
	}
	return arg
}

// spreadElementResults passes the results of a call of a slice's, array's or
// map's element one by one where it is the sole argument of call, as Go spreads
// them: `f(ps[0](x))` for a function value f of as many parameters, or a variadic
// function (takesSpread). A call of a function by its name is passed as its one
// value there; a Println or Print takes one of either (#1951).
func (t *galaASTTransformer) spreadElementResults(call *ast.CallExpr) {
	if outer := t.goResults[call]; outer != nil {
		// A call with several results of its own, `fmt.Printf(ps[0](x))`.
		call = outer.raw
	}
	if len(call.Args) != 1 || call.Ellipsis.IsValid() {
		return
	}
	res := t.goResults[asCall(ast.Unparen(call.Args[0]))]
	if res == nil || !res.element {
		return
	}
	if t.takesSpread(call, res.count()) {
		call.Args[0] = res.raw
	}
}

// takesSpread reports whether call's callee takes n results spread over its
// parameters. It does unless it is known to have no parameter for each: one
// that is not variadic takes the one value, which Go rejected n results for.
func (t *galaASTTransformer) takesSpread(call *ast.CallExpr, n int) bool {
	params, variadic := 0, false
	shadows := false
	sig := t.lookupGoCallSignature(call)
	if sel, isSel := call.Fun.(*ast.SelectorExpr); isSel {
		// A binding named like an imported package is the receiver, not the
		// package.
		if id, isIdent := sel.X.(*ast.Ident); isIdent && t.bindingScope(id.Name) != nil {
			sig, shadows = t.goMethodSignature(t.getExprTypeNameManual(id), sel.Sel.Name), true
		}
	}
	if sig != nil {
		params, variadic = len(sig.Params), sig.IsVariadic
	} else if fn, m, _ := t.galaCallee(call); m != nil {
		params, variadic = len(m.ParamTypes), m.Variadic
	} else if fn != nil {
		params, variadic = len(fn.ParamTypes), fn.Variadic
	} else if ft := t.calleeFuncType(call.Fun); ft != nil {
		params, variadic = len(ft.Params), ft.Variadic
	} else if shadows {
		// Its type would be probed as the package's function.
		return true
	} else if ft := t.valueFuncType(call.Fun); ft != nil {
		params, variadic = len(ft.Params), ft.Variadic
	} else {
		return true
	}
	return variadic && params-1 <= n || !variadic && params == n
}

// valueFuncType is the function type of fun, a callee that is any value: one
// calleeFuncType knows, a lambda called at once, a Go struct's field or what a
// pointer points to. Nil when it has none.
func (t *galaASTTransformer) valueFuncType(fun ast.Expr) *transpiler.FuncType {
	if ft := t.calleeFuncType(fun); ft != nil {
		return ft
	}
	if lit, isLit := ast.Unparen(fun).(*ast.FuncLit); isLit {
		return t.resolveTranspilerTypeAsFuncType(t.lambdaActualFuncType(lit))
	}
	return t.resolveTranspilerTypeAsFuncType(t.probeExprType(fun))
}

// noteSoleArg records the callee of a call with one argument that may be a call
// of an element, for checkGoResultAgainst to let its results be spread.
func (t *galaASTTransformer) noteSoleArg(base ast.Expr, c callSrc) {
	if len(c.args.list) != 1 || c.args.list[0].spread() || c.args.list[0].named() {
		return
	}
	at := c.args.list[0].at()
	if !strings.Contains(at.sourceText(), "[") {
		return
	}
	if t.soleArgs == nil {
		t.soleArgs = make(map[[2]int]ast.Expr)
	}
	line, col := at.start()
	t.soleArgs[[2]int{line, col}] = base
}

// tryThunkValue is the value a Try thunk computes from expr: Try(...) already
// turns an error into a Failure, so a Go call's error becomes the panic Try
// catches instead of a Try inside the Try. For a call that returns (T, error),
// or (A, B, error) and so on, that is a func body running the call and
// panicking on the error; for a call returning only `error`, Go or GALA, one
// that yields Void. An if or match with such a call in every branch runs the
// one it takes (goCallBranches, errorBranches). ok is false when expr is none
// of these. A call in parentheses is run only where runsHiddenCall says so.
func (t *galaASTTransformer) tryThunkValue(expr ast.Expr) (body *ast.BlockStmt, resultType ast.Expr, ok bool) {
	if res := t.goResults[asCall(expr)]; res != nil && !res.Fails {
		// A Tuple of values that cannot fail is the thunk's value as it is.
		return nil, nil, false
	}
	raw := t.rawGoCall(expr)
	if block, retType := t.tryWrapGoMultiReturnWithErrorPanic(raw); block != nil {
		return block, retType, true
	}
	if lit, returns := t.errorBranches(raw); lit != nil {
		// Each branch's call runs as a thunk of its own would run it, and the
		// IIFE yields Void.
		for _, ret := range returns {
			ret.Results[0] = t.tryThunkIIFE(ret.Results[0])
		}
		void := t.stdIdent("Void")
		lit.Type.Results = &ast.FieldList{List: []*ast.Field{{Type: void}}}
		return &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{raw}}}}, void, true
	}
	if lit, returns, value := t.goCallBranches(raw); lit != nil {
		for _, ret := range returns {
			ret.Results[0] = t.tryThunkIIFE(ret.Results[0])
		}
		lit.Type.Results = &ast.FieldList{List: []*ast.Field{{Type: t.typeToExpr(value)}}}
		delete(t.exprTypeCache, raw)
		return &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{raw}}}}, t.typeToExpr(value), true
	}
	if !t.isErrorOnlyCall(raw) {
		return nil, nil, false
	}
	body, resultType = t.errorThunk(raw)
	return body, resultType, true
}

// isErrorOnlyCall reports whether expr is a call returning only an `error`,
// Go or GALA, whose error a Try thunk turns into the Failure — or an if or
// match whose every branch is one (see errorBranches).
func (t *galaASTTransformer) isErrorOnlyCall(expr ast.Expr) bool {
	raw := t.rawGoCall(expr)
	if t.isErrorReturningCall(raw) {
		return true
	}
	lit, _ := t.errorBranches(raw)
	return lit != nil
}

// isErrorOnlyInParens is isErrorOnlyCall for a call that stands in
// parentheses, or an if or match with one that does.
func (t *galaASTTransformer) isErrorOnlyInParens(expr ast.Expr) bool {
	var inParens func(expr ast.Expr) bool
	inParens = func(expr ast.Expr) bool {
		expr = t.rawGoCall(ast.Unparen(expr))
		if t.isErrorReturningCall(expr) {
			return true
		}
		lit, _ := t.errorBranchesOf(expr, inParens)
		return lit != nil
	}
	return !t.isErrorOnlyCall(expr) && inParens(expr)
}

// isErrorReturningCall reports whether expr is one call returning only an
// `error`: a Go call (isGoErrorOnlyCall) or a GALA one (isErrorCall).
func (t *galaASTTransformer) isErrorReturningCall(expr ast.Expr) bool {
	_, ok := expr.(*ast.CallExpr)
	return ok && (t.isGoErrorOnlyCall(expr) || t.isErrorCall(expr))
}

// errorBranches returns the func literal of expr, an IIFE returning `error`
// (an if or match expression lowered to one), and its returns, when every
// return yields an error-only call (isErrorOnlyCall, so a nested if or match
// counts too). Inside Try(...) its error is then the Failure, as a single
// call's is. lit is nil otherwise: a branch yielding a plain error value
// keeps every branch's error a value, so the IIFE keeps one result type.
func (t *galaASTTransformer) errorBranches(expr ast.Expr) (lit *ast.FuncLit, returns []*ast.ReturnStmt) {
	return t.errorBranchesOf(expr, t.isErrorOnlyCall)
}

// errorBranchesOf is errorBranches with isErrorCall saying which branches are
// an error-only call.
func (t *galaASTTransformer) errorBranchesOf(expr ast.Expr, isErrorCall func(ast.Expr) bool) (lit *ast.FuncLit, returns []*ast.ReturnStmt) {
	call, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	lit, ok = call.Fun.(*ast.FuncLit)
	if !ok || lit.Type.Results == nil || len(lit.Type.Results.List) != 1 || len(lit.Type.Results.List[0].Names) > 1 {
		return nil, nil
	}
	if id, ok := lit.Type.Results.List[0].Type.(*ast.Ident); !ok || id.Name != "error" {
		return nil, nil
	}
	return iifeReturns(expr, isErrorCall)
}

// goCallBranches is errorBranches for Go calls with a value: the func literal
// of expr, an IIFE returning a Try, its returns, each a converted Go call that
// can fail or a nested if or match of them, and the type of the value they all
// have. lit is nil otherwise: beside a branch that gives a Try of its own the
// calls stay the Trys they are, as does one whose callee is known only inside
// its branch.
func (t *galaASTTransformer) goCallBranches(expr ast.Expr) (lit *ast.FuncLit, returns []*ast.ReturnStmt, value transpiler.Type) {
	if call := asCall(ast.Unparen(expr)); len(t.goResults) == 0 || call == nil {
		return nil, nil, nil
	} else if _, made := call.Fun.(*ast.FuncLit); !made {
		return nil, nil, nil // a lambda written and called in place is in parentheses
	}
	lit, returns = iifeReturns(expr, func(branch ast.Expr) bool {
		var typ transpiler.Type
		if res := t.goResultFails(branch); res != nil {
			if !t.calleeStillKnown(res) {
				return false
			}
			typ, _ = transpiler.TryElem(res.Type)
		} else if nested, _, of := t.goCallBranches(branch); nested != nil {
			typ = of
		}
		if transpiler.IsUnusable(typ) || value != nil && !t.sameGoType(value, typ) {
			return false
		}
		if value == nil {
			value = typ
		}
		return true
	})
	return lit, returns, value
}

// calleeStillKnown reports whether the callee of res has the results recorded
// for it when looked up now: a local function may be out of scope once the
// block that binds it is lowered, or hide another of its name.
func (t *galaASTTransformer) calleeStillKnown(res *goResult) bool {
	recorded, _ := transpiler.GoResultsOf(res.Type, res.count())
	results := t.resolveGoCallReturnTypes(res.raw)
	return len(results) >= 2 && slices.EqualFunc(results, recorded, t.sameGoType)
}

// iifeReturns returns the func literal of expr, one called in place (an if,
// match or block lowered to one, or an applied partial function, which
// passes its argument), and its own returns (a nested function's are its
// own), when it has some and each yields one value yield accepts. lit is
// nil otherwise.
func iifeReturns(expr ast.Expr, yield func(ast.Expr) bool) (lit *ast.FuncLit, returns []*ast.ReturnStmt) {
	call, ok := ast.Unparen(expr).(*ast.CallExpr)
	if !ok {
		return nil, nil
	}
	lit, ok = ast.Unparen(call.Fun).(*ast.FuncLit)
	if !ok || lit.Body == nil {
		return nil, nil
	}
	all := true
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			all = all && len(n.Results) == 1 && yield(n.Results[0])
			returns = append(returns, n)
		}
		return all
	})
	if !all || len(returns) == 0 {
		return nil, nil
	}
	return lit, returns
}

// errorThunk is the body of a Try thunk running call, which returns only an
// `error`: the error is the panic Try catches, and the thunk's value is Void.
func (t *galaASTTransformer) errorThunk(call ast.Expr) (*ast.BlockStmt, ast.Expr) {
	// func() std.Void { if _err := call; _err != nil { panic(_err) }; return std.Void{} }
	void, errName := t.stdIdent("Void"), t.generatedName("_err")
	return &ast.BlockStmt{List: []ast.Stmt{
		&ast.IfStmt{
			Init: &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(errName)}, Tok: token.DEFINE, Rhs: []ast.Expr{call}},
			Cond: &ast.BinaryExpr{X: ast.NewIdent(errName), Op: token.NEQ, Y: ast.NewIdent("nil")},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: &ast.CallExpr{
				Fun: ast.NewIdent("panic"), Args: []ast.Expr{ast.NewIdent(errName)},
			}}}},
		},
		&ast.ReturnStmt{Results: []ast.Expr{&ast.CompositeLit{Type: void}}},
	}}, void
}

// isGoErrorOnlyCall reports whether expr calls a Go function or method whose
// only result is `error` — any callee shape resolveGoCallSignature knows,
// dot-imported and generic ones included.
func (t *galaASTTransformer) isGoErrorOnlyCall(expr ast.Expr) bool {
	sig := t.resolveGoCallSignature(expr)
	if sig == nil || len(sig.Returns) != 1 || !isErrorType(sig.Returns[0]) {
		return false
	}
	return !t.isGalaCallee(expr.(*ast.CallExpr))
}

// isErrorCall reports whether expr is a call of type `error` to a GALA
// function, method or function value. Inside Try(...) its error is the
// Failure, exactly as a Go call's is (isGoErrorOnlyCall), so the language the
// callee is written in does not change what Try(f()) means. A GALA callee
// whose declared result is a type parameter (`errs.Head()` on a List[error])
// and an IIFE the transpiler made of an if or match yield an error as a value.
func (t *galaASTTransformer) isErrorCall(expr ast.Expr) bool {
	call, ok := expr.(*ast.CallExpr)
	// The call's own type, already inferred, rules out almost every call
	// before its callee is looked at.
	if !ok || !isErrorType(t.getExprTypeName(call)) {
		return false
	}
	if _, iife := call.Fun.(*ast.FuncLit); iife {
		return false
	}
	if result, ok := t.galaCalleeResult(call); ok {
		return isErrorType(result)
	}
	// A function value.
	return true
}

// errorFuncThunk is the thunk of Try(f) for f, of type typ, a function value
// that takes nothing and returns only an `error` — a GALA function `fail`, a
// method value `conn.Close`, a field `c.conn.Close` — so that Try(f) means
// Try(() => f()). ok is false for any other f.
//
// A name, or a selector on a name, is called inside the thunk as it is. Any
// other f is evaluated once, before the thunk runs, as passing it would:
// func(_f func() error) func() Void { return func() Void { ... _f() ... } }(f).
func (t *galaASTTransformer) errorFuncThunk(f ast.Expr, typ transpiler.Type) (ast.Expr, bool) {
	fn, ok := typ.(transpiler.FuncType)
	if !ok || len(fn.Params) != 0 || len(fn.Results) != 1 || !isErrorType(fn.Results[0]) {
		return nil, false
	}
	// A lambda written at the call is lowered as the thunk itself, where
	// only a returned call's error is the Failure (see tryThunkValue).
	if _, lambda := f.(*ast.FuncLit); lambda {
		return nil, false
	}
	if isNameRef(f) {
		body, resultType := t.errorThunk(&ast.CallExpr{Fun: f})
		return thunkLit(body, resultType), true
	}
	fName := t.generatedName("_f")
	body, resultType := t.errorThunk(&ast.CallExpr{Fun: ast.NewIdent(fName)})
	thunk := thunkLit(body, resultType)
	errorFunc := &ast.FuncType{Params: &ast.FieldList{}, Results: &ast.FieldList{List: []*ast.Field{{Type: ast.NewIdent("error")}}}}
	bind := &ast.FuncLit{
		Type: &ast.FuncType{
			Params:  &ast.FieldList{List: []*ast.Field{{Names: []*ast.Ident{ast.NewIdent(fName)}, Type: errorFunc}}},
			Results: &ast.FieldList{List: []*ast.Field{{Type: thunk.Type}}},
		},
		Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{thunk}}}},
	}
	return &ast.CallExpr{Fun: bind, Args: []ast.Expr{f}}, true
}

// isNameRef reports whether expr is a name or a selector on a name, which
// reading later gives the same value as reading now.
func isNameRef(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		_, ok := e.X.(*ast.Ident)
		return ok
	}
	return false
}

// thunkLit is the zero-parameter func literal returning resultType.
func thunkLit(body *ast.BlockStmt, resultType ast.Expr) *ast.FuncLit {
	return &ast.FuncLit{
		Type: &ast.FuncType{Params: &ast.FieldList{}, Results: &ast.FieldList{List: []*ast.Field{{Type: resultType}}}},
		Body: body,
	}
}

// tryThunkIIFE is tryThunkValue as an expression: the func literal, called.
func (t *galaASTTransformer) tryThunkIIFE(expr ast.Expr) ast.Expr {
	body, retType, ok := t.tryThunkValue(expr)
	if !ok {
		return expr
	}
	return &ast.CallExpr{Fun: thunkLit(body, retType)}
}

func asCall(expr ast.Expr) *ast.CallExpr {
	call, _ := expr.(*ast.CallExpr)
	return call
}

// calleeCopy is fun with its selector copied, through any type arguments and
// parentheses around it, so that reading a receiver into a temporary
// (evaluateInOrder) leaves the copy as written.
func calleeCopy(fun ast.Expr) ast.Expr {
	switch f := fun.(type) {
	case *ast.SelectorExpr:
		return &ast.SelectorExpr{X: f.X, Sel: f.Sel}
	case *ast.IndexExpr:
		return &ast.IndexExpr{X: calleeCopy(f.X), Index: f.Index}
	case *ast.IndexListExpr:
		return &ast.IndexListExpr{X: calleeCopy(f.X), Indices: f.Indices}
	case *ast.ParenExpr:
		return &ast.ParenExpr{X: calleeCopy(f.X)}
	}
	return fun
}

// goCallee is the callee of the Go call expr converts to one GALA value
// (goResult.callee), or of expr itself when it is a call converting none; nil
// otherwise.
func (t *galaASTTransformer) goCallee(expr ast.Expr) ast.Expr {
	if res := t.goResults[asCall(expr)]; res != nil {
		return res.callee
	}
	if call := asCall(expr); call != nil {
		return call.Fun
	}
	return nil
}

// isTryThunkArg reports whether an argument is the thunk of a callee that
// turns a panic into a Failure: the call's sole argument, not spread, at
// parameter pi, which is `func() T` while the callee returns `Try[T]` —
// `Try(...)`, `TryApply(...)`, Try's own Apply, or a function or method of
// that shape (`func (r R) Attempt(f func() T) Try[T]`). The slot must be the
// thunk's function type — not one left unresolved, which lifts no thunk —
// and not one whose result is already `error` (see thunkReturnsError).
func isTryThunkArg(callCtx callContext, nargs, pi int, spread bool, slotType transpiler.Type) bool {
	if transpiler.IsUnusable(slotType) || nargs != 1 || spread || thunkReturnsError(slotType) {
		return false
	}
	var params []transpiler.Type
	var ret transpiler.Type
	switch {
	case callCtx.applyMethodMeta != nil:
		params, ret = callCtx.applyMethodMeta.ParamTypes, callCtx.applyMethodMeta.ReturnType
	case callCtx.methodMeta != nil:
		params, ret = callCtx.methodMeta.ParamTypes, callCtx.methodMeta.ReturnType
	case callCtx.funcMeta != nil:
		params, ret = callCtx.funcMeta.ParamTypes, callCtx.funcMeta.ReturnType
	}
	return isTryThunkShape(params, ret, pi)
}

// tryThunkTakes reports whether a Try thunk returning result takes expr as
// its call: a converted Go call that can fail, run with its error turned
// into the Failure (see tryThunkValue), whose value result holds. A val
// bound to such a call, a call that cannot fail, and one whose value is not
// the thunk's are each the Try or Tuple they are anywhere.
func (t *galaASTTransformer) tryThunkTakes(expr ast.Expr, result transpiler.Type) bool {
	res := t.goResultFails(expr)
	if res == nil {
		return false
	}
	elem, ok := transpiler.TryElem(res.Type)
	if !ok {
		return false
	}
	result = t.followAliasChain(result)
	// `byte` and `uint8` are one type (goTypeSpelling).
	if goTypeSpelling(stripPackagePrefix(result.String())) == goTypeSpelling(stripPackagePrefix(elem.String())) {
		return true
	}
	return !t.cannotHold(result, elem)
}

// sameGoType reports whether a and b are one type to Go, through the aliases
// that GALA and Go declare (`os.FileInfo` is `fs.FileInfo`, `byte` is `uint8`),
// in the types it is made of too.
func (t *galaASTTransformer) sameGoType(a, b transpiler.Type) bool {
	var resolve func(typ transpiler.Type) transpiler.Type
	resolve = func(typ transpiler.Type) transpiler.Type {
		typ, _ = t.unaliasedType(typ, nil)
		switch v := typ.(type) {
		case transpiler.ArrayType:
			v.Elem = resolve(v.Elem)
			return v
		case transpiler.PointerType:
			v.Elem = resolve(v.Elem)
			return v
		case transpiler.MapType:
			v.Key, v.Elem = resolve(v.Key), resolve(v.Elem)
			return v
		case transpiler.GenericType:
			v.Params = slices.Clone(v.Params)
			for i, p := range v.Params {
				v.Params[i] = resolve(p)
			}
			return v
		}
		return typ
	}
	if transpiler.IsUnusable(a) || transpiler.IsUnusable(b) {
		return false
	}
	return goTypeSpelling(resolve(a).String()) == goTypeSpelling(resolve(b).String())
}

// takesError reports whether a Try thunk that is to give result takes an
// error-only call as its value, as it does for a written `error`: result is an
// `error`, or an interface whose one method is its `Error`. An `any` holds the
// Void of a call that did not fail too, so the thunk runs the call for it.
func (t *galaASTTransformer) takesError(result transpiler.Type) bool {
	if transpiler.IsUnusable(result) {
		return false
	}
	if result, _ = t.unaliasedType(result, nil); isErrorType(result) {
		return true
	}
	methods, ok := t.interfaceMethodNames(result)
	return ok && len(methods) == 1 && methods[0] == "Error"
}

// holdsAny reports whether result is an interface any value fills.
func (t *galaASTTransformer) holdsAny(result transpiler.Type) bool {
	if transpiler.IsUnusable(result) {
		return false
	}
	result, _ = t.unaliasedType(result, nil)
	methods, _ := t.interfaceMethodNames(result)
	return t.isInterfaceType(result) && len(methods) == 0
}

// mayHoldTry reports whether a slot of type result may hold try, a Try whose
// type argument is nil where it is not known: result is a Try, or an interface
// a Try fills, or it is not known what it is.
func (t *galaASTTransformer) mayHoldTry(result, try transpiler.Type) bool {
	result = t.followAliasChain(result)
	if _, isTry := transpiler.TryElem(result); isTry || transpiler.IsUnusable(result) {
		return true
	}
	if required, ok := t.requiredMethods(result); ok {
		meta := t.getTypeMeta(registry.StdPackageName + "." + transpiler.TypeTry)
		if meta == nil {
			return true
		}
		impl, known := t.implTypeOf(try)
		return !slices.ContainsFunc(required(), func(m ifaceMethod) bool {
			if known {
				why, _ := t.implMismatch(impl, m)
				return why != ""
			}
			return meta.Methods[m.name] == nil && !t.mayBeGeneratedMethod(meta, m.name)
		})
	}
	if t.isInterfaceType(result) || t.isGoTypeWithoutInfo(result) {
		return true
	}
	// A bare name that nothing is known of.
	name, bare := bareTypeName(result)
	return bare && !transpiler.IsPrimitiveType(name) && !t.isActiveTypeParam(name) && !t.isOwnGoType(name) && t.getTypeMeta(name) == nil
}

// fitsResult reports whether value, the type of a Go call's value, may be
// returned as result: cannotHold compares names, and a named slice or map takes
// a value of the type it is made of, as that takes one of its.
func (t *galaASTTransformer) fitsResult(result, value transpiler.Type) bool {
	result = t.followAliasChain(result)
	if t.isInterfaceType(result) || !t.cannotHold(result, value) {
		return true
	}
	underlying := func(typ transpiler.Type) transpiler.Type {
		if u, ok := t.goNamedUnderlying(typ); ok {
			return u
		}
		return typ
	}
	switch result.(type) {
	case transpiler.ArrayType, transpiler.MapType, transpiler.PointerType:
		return t.sameGoType(underlying(result), underlying(t.followAliasChain(value)))
	}
	return false
}

// isHiddenCall reports whether expr is a call that a Try thunk runs only where
// its result is certain (runsHiddenCall): a fallible Go call or an error-only
// one in parentheses, or an if or match of them. Written alone a call is
// always run. Elsewhere expr is the value it has anywhere, a Try or an `error`.
func (t *galaASTTransformer) isHiddenCall(expr ast.Expr) bool {
	if _, inParens := expr.(*ast.ParenExpr); inParens && t.goResultFails(expr) != nil {
		return true
	}
	lit, _, _ := t.goCallBranches(expr)
	return lit != nil || t.isErrorOnlyInParens(expr)
}

// besideCall is what a Try thunk with no known result returns beside its hidden
// calls (isHiddenCall), as far as it decides whether they run.
type besideCall struct {
	alone    bool // nothing, and there is one hidden call
	noTry    bool // values none of which is a Try or may hold one; an `any` counts
	onlyVoid bool // values that go with the Void of an error-only call: Void, or an `any`
}

// runsHiddenCall reports whether a Try thunk runs expr, a hidden call
// (isHiddenCall), for its value. Where the thunk is to give result, it does when
// that is the call's value, holds any value (an `any`) or cannot hold a Try.
// Where result is nil, not known, beside decides. Anywhere else the call stays
// the value it is.
func (t *galaASTTransformer) runsHiddenCall(expr ast.Expr, result transpiler.Type, beside besideCall) bool {
	known := !transpiler.IsUnusable(result)
	if t.isErrorOnlyInParens(expr) {
		if !known {
			return beside.alone || beside.onlyVoid
		}
		return t.holdsAny(result) || isStdVoid(t.followAliasChain(result))
	}
	value, try := t.hiddenCallValue(expr)
	if value == nil {
		return false
	}
	if !known {
		return beside.alone || beside.noTry
	}
	return t.holdsAny(result) || t.sameGoType(result, value) || !t.mayHoldTry(result, try) && t.fitsResult(result, value)
}

// hiddenCallValue is the type of the value of expr, a hidden call that is no
// error-only one, and the Try it converts to: value is nil where the callee is
// not known any more.
func (t *galaASTTransformer) hiddenCallValue(expr ast.Expr) (value, try transpiler.Type) {
	if res := t.goResultFails(expr); res != nil {
		if !t.calleeStillKnown(res) {
			return nil, nil
		}
		value, _ = transpiler.TryElem(res.Type)
		return value, res.Type
	}
	_, returns, value := t.goCallBranches(expr)
	if len(returns) == 0 {
		return nil, nil
	}
	if res := t.goResultFails(returns[0].Results[0]); res != nil {
		return value, res.Type
	}
	_, try = t.hiddenCallValue(returns[0].Results[0])
	return value, try
}

// openHiddenCall takes the parentheses off expr, a hidden call, and off the
// branches of an if or match that are in some, for tryThunkValue to run it.
func (t *galaASTTransformer) openHiddenCall(expr ast.Expr) ast.Expr {
	expr = ast.Unparen(expr)
	if t.goResults[asCall(expr)] == nil {
		_, returns := iifeReturns(expr, func(ast.Expr) bool { return true })
		for _, ret := range returns {
			ret.Results[0] = t.openHiddenCall(ret.Results[0])
		}
	}
	return expr
}

// keepsErrorCall reports whether the Try thunk being lowered, whose result is
// known, takes the error-only call expr as its value. An `error` the Try's own
// slot expects is not one the thunk is written to give (checkSlotTryError).
func (t *galaASTTransformer) keepsErrorCall(expr ast.Expr) bool {
	s := &t.returnSlot
	return !s.fillable && t.takesError(s.typ) && (s.writtenError || !isErrorType(s.typ)) && t.isErrorOnlyCall(expr)
}

// goResultFails is expr's converted Go call that can fail, parentheses
// aside; nil for anything else.
func (t *galaASTTransformer) goResultFails(expr ast.Expr) *goResult {
	if res := t.goResults[asCall(ast.Unparen(expr))]; res != nil && res.Fails {
		return res
	}
	return nil
}

// isTryThunkShape reports whether parameter pi of a callee with params and
// result ret is `func() T` with the callee returning `Try[T]`.
func isTryThunkShape(params []transpiler.Type, ret transpiler.Type, pi int) bool {
	if pi < 0 || pi >= len(params) || ret == nil {
		return false
	}
	elem, ok := transpiler.TryElem(ret)
	if !ok {
		return false
	}
	ft, ok := params[pi].(transpiler.FuncType)
	return ok && len(ft.Params) == 0 && len(ft.Results) == 1 && ft.Results[0].String() == elem.String()
}

// thunkReturnsError reports whether the thunk slot's result is already fixed
// to `error` — `Try[error](...)`, or a Try-shaped helper taking a
// `func() error`. The error is then the Try's value, not its failure.
func thunkReturnsError(slot transpiler.Type) bool {
	ft, ok := slot.(transpiler.FuncType)
	return ok && len(ft.Results) == 1 && isErrorType(ft.Results[0])
}

// isErrorType reports whether typ is the predeclared `error`.
func isErrorType(typ transpiler.Type) bool {
	return typ != nil && typ.String() == "error"
}

// checkGoResultAgainst reports a converted Go call — or a val bound to one —
// standing where its plain value is expected: `val data = os.ReadFile(p)`
// passed to a `[]byte` parameter. Go would report a type mismatch against
// generated code; this names the call and the ways to reach the value.
func (t *galaASTTransformer) checkGoResultAgainst(expr ast.Expr, expected transpiler.Type, at srcNode) error {
	res := t.goResultOf(expr)
	if res == nil || !t.cannotHold(expected, res.Type) {
		return nil
	}
	if res.element {
		// Spread over the parameters of the call (spreadElementResults).
		line, col := at.start()
		if fun := t.soleArgs[[2]int{line, col}]; fun != nil && t.takesSpread(&ast.CallExpr{Fun: fun}, res.count()) {
			return nil
		}
	}
	return t.goResultMisuseAt(res, fmt.Sprintf("`%s` is expected here", displayType(expected)), at)
}

// checkGoResultGoArg is checkGoResultAgainst for argument i of a call to a Go
// function or method, whose parameter types come from its Go signature rather
// than from a slot (sig may be nil: nothing is checked).
func (t *galaASTTransformer) checkGoResultGoArg(sig *transpiler.GoFuncSignature, i int, expr ast.Expr, at srcNode) error {
	param := goSigParamType(sig, i)
	if param.IsNil() {
		return nil
	}
	return t.checkGoResultAgainst(expr, param, at)
}

// cannotHold reports whether a slot of type expected certainly cannot hold a
// value of type got. It is conservative: an interface, a type parameter or an
// unresolved type may hold anything, so only concrete non-interface shapes are
// judged.
func (t *galaASTTransformer) cannotHold(expected, got transpiler.Type) bool {
	if transpiler.IsUnusable(expected) || expected.IsAny() || t.hasTypeParams(expected) {
		return false
	}
	// A val slot, Immutable[T], is filled with a T.
	if gen, ok := expected.(transpiler.GenericType); ok && len(gen.Params) == 1 && t.isImmutableType(expected) {
		return t.cannotHold(gen.Params[0], got)
	}
	if stripPackagePrefix(expected.String()) == stripPackagePrefix(got.String()) {
		return false
	}
	switch e := expected.(type) {
	case transpiler.BasicType:
		return e.Name != "error" && e.Name != "interface{}"
	case transpiler.FuncType:
		// A `func() T` slot takes a plain value as its thunk (`Future(x)`).
		return len(e.Params) > 0
	case transpiler.ArrayType, transpiler.MapType, transpiler.PointerType:
		return true
	case transpiler.GenericType:
		// A GALA generic type (Array[T], Option[T], a Tuple, Try[U]); its
		// type arguments are concrete, checked above.
		return isStructOrSealed(t.getTypeMeta(stripTypeNameDecorations(e.Base.String())))
	case transpiler.NamedType:
		return isStructOrSealed(t.getTypeMeta(e.String()))
	}
	return false
}

// isStructOrSealed reports whether meta describes a struct or sealed type —
// never an interface, which a Try or Tuple might satisfy.
func isStructOrSealed(meta *transpiler.TypeMetadata) bool {
	return meta != nil && (meta.IsSealed || len(meta.FieldNames) > 0)
}

// checkGoResultMember reports a member the converted value does not have, read
// off a converted Go call or a val bound to one: `val resp = http.Get(url)`
// then `resp.StatusCode`. A Try or Tuple member (Map, GetOrElse, V1) is fine.
func (t *galaASTTransformer) checkGoResultMember(base ast.Expr, member string, at srcNode) error {
	res := t.goResultOf(base)
	if res == nil {
		return nil
	}
	gen, ok := res.Type.(transpiler.GenericType)
	if !ok {
		return nil
	}
	meta := t.getTypeMeta(gen.Base.String())
	if meta == nil || hasMember(meta, member) {
		return nil
	}
	return t.goResultMisuseAt(res, fmt.Sprintf("a %s has no member `%s`", stripPackagePrefix(gen.Base.String()), member), at)
}

// hasMember reports whether a type declares member as a method or field, of
// itself or of one of its sealed cases, or has it synthesized.
func hasMember(meta *transpiler.TypeMetadata, member string) bool {
	if _, ok := meta.Methods[member]; ok {
		return true
	}
	if _, ok := meta.Fields[member]; ok || isSynthesizedMethodName(member) {
		return true
	}
	for _, v := range meta.SealedVariants {
		for _, f := range v.FieldNames {
			if f == member {
				return true
			}
		}
	}
	return false
}

// checkGoResultOperands reports a converted Go call — or a val bound to one —
// used as an operand of op: `strconv.Atoi(s) * 2`. A Tuple compares with
// `==` and `!=` like any Tuple; no other operator applies to a Try or a Tuple.
func (t *galaASTTransformer) checkGoResultOperands(op string, at srcNode, operands ...ast.Expr) error {
	for _, e := range operands {
		if res := t.goResultOf(e); res != nil && !(!res.Fails && (op == "==" || op == "!=")) {
			return t.goResultMisuseAt(res, fmt.Sprintf("it cannot be an operand of `%s`", op), at)
		}
	}
	return nil
}

// checkGoResultTupleDestructure reports `val (a, b) = goCall()` (or `var`) over a Go call
// that can fail: its value is a Try, not a Tuple. at is the initializer list.
func (t *galaASTTransformer) checkGoResultTupleDestructure(expr ast.Expr, keyword string, at srcNode) error {
	res := t.goResultOf(expr)
	if res == nil || !res.Fails {
		return nil
	}
	return t.goResultMisuseAt(res, fmt.Sprintf("a Try is not a Tuple, so it cannot be destructured with `%s (...)`", keyword), at)
}

// goResultMisuseAt builds the GALA-E0049 diagnostic for a converted Go call
// used as something it is not, at a node, or at the position
// last lowered when at is the zero srcNode.
func (t *galaASTTransformer) goResultMisuseAt(res *goResult, what string, at srcNode) error {
	shape := fmt.Sprintf("returns %d values", res.count())
	if res.Fails {
		shape = "can fail"
	}
	var msg string
	if res.via == "" {
		msg = fmt.Sprintf("%s %s, so it produces `%s`; %s", res.call(), shape, displayType(res.Type), what)
	} else {
		msg = fmt.Sprintf("`%s` holds the result of %s, which %s, so it is a `%s`; %s", res.via, res.call(), shape, displayType(res.Type), what)
	}
	names := transpiler.PlaceholderNames(res.count(), res.Fails)
	hint := fmt.Sprintf("read the values with `val (%s) = ...` or `.V1`, `.V2`, ...; or bind the results Go-style: `val %s = %s`",
		names, names, res.source())
	if res.Fails {
		hint = fmt.Sprintf("take the value with `.Get()` (panics on failure), `.GetOrElse(default)`, or `match { case Success(v) => ... case Failure(e) => ... }`; or bind the results Go-style: `val %s = %s`",
			names, res.source())
	}
	// No node to point at: the last tracked position.
	if !at.ok() {
		return galaerr.NewCodedSemanticError(galaerr.CodeGoCallResultAsValue, t.lastLine, t.lastCol, msg, hint)
	}
	r := at.rng()
	return spanErrorAt(galaerr.CodeGoCallResultAsValue, r, r, msg, hint)
}

// displayType renders a type as GALA source spells it.
func displayType(typ transpiler.Type) string {
	return strings.ReplaceAll(transpiler.DisplayType(typ), registry.StdPackageName+".", "")
}
