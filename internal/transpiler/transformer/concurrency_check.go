package transformer

import (
	"fmt"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/concurrency"
)

// Compile-time data-race-safety enforcement (PR3). A parameter typed
// `Sendable[F]` marks a concurrency boundary: an explicit lambda or a by-name
// thunk passed there may only capture bindings that are safe to share across a
// goroutine. "Safe" means a `val` binding (never reassigned) of a deeply
// immutable (Shareable) type. This file wires PR1 (the Shareable predicate) and
// PR2 (capture analysis) into the call-argument path and rejects unsafe
// captures with GALA-E0037.
//
// The check is entirely type-driven: it recognises the boundary from the
// `Sendable` marker on the parameter, never from a hardcoded function name, so
// any library — not just std's Future / go_interop.Spawn — gets enforcement by
// annotating its own boundary parameters.

// sendableMetaResolver builds the concurrency.MetadataResolver the Shareable
// predicate uses to look up user-defined struct / sealed field metadata. It is
// backed by the transformer's live type metadata (richAST.Types), so struct and
// sealed shareability is decided structurally. Types it cannot resolve (opaque
// Go-interop types, bare type params) are treated as not shareable — the safe
// direction.
func (t *galaASTTransformer) sendableMetaResolver() concurrency.MetadataResolver {
	return func(named transpiler.Type) (*transpiler.TypeMetadata, bool) {
		if transpiler.IsUnusable(named) {
			return nil, false
		}
		meta := t.getTypeMeta(named.BaseName())
		if meta == nil {
			return nil, false
		}
		// Reject metadata synthesized from an imported Go package: such a type
		// is opaque to GALA's shareability reasoning. Go has no `val`/`var`
		// field distinction, and the synthesizer only records the type's
		// EXPORTED fields — a Go struct with unexported mutable state (a
		// pointer, a mutex, a slice header) surfaces here with an empty or
		// partial field list. Structurally analysing that partial view is
		// unsound: an all-unexported Go struct would look like a field-less
		// (hence vacuously shareable) type and wrongly pass the boundary check.
		//
		// Every GALA-authored struct / sealed type records the source file it
		// was parsed from in DefinedIn (preserved across packages by the
		// metadata cache); only Go-synthesized metadata leaves it empty. So an
		// empty DefinedIn is the reliable marker of a non-GALA type, which we
		// treat as unresolvable — the checker then classifies it as not
		// shareable, the safe direction. A genuinely empty GALA struct still
		// has DefinedIn set, so it stays resolvable and shareable.
		if meta.DefinedIn == "" {
			return nil, false
		}
		return meta, true
	}
}

// checkSendableArg runs the capture-safety check for a positional call argument
// when — and only when — the declared parameter at argIdx is a boundary
// (enforceBoundaryCaptures). v is the argument's value (argContent): an
// explicit lambda is analysed directly, a by-name expression is analysed as a thunk body.
// Returns nil for non-boundary parameters.
func (t *galaASTTransformer) checkSendableArg(ctx callContext, argIdx int, v argValue) error {
	raw, typeParams, _, ok := t.boundaryParamAt(ctx, argIdx)
	if !ok {
		return nil
	}
	return t.enforceParamCaptures(raw, slices.Concat(typeParams, ctx.recvTypeParams), v)
}

// checkSendableNamedArg is the named-argument counterpart of checkSendableArg:
// it gates the capture-safety check on the declared type of the parameter whose
// name matches argName being a boundary.
func (t *galaASTTransformer) checkSendableNamedArg(ctx callContext, argName string, v argValue) error {
	raw, typeParams, ok := boundaryParamByName(ctx, argName)
	if !ok {
		return nil
	}
	return t.enforceParamCaptures(raw, slices.Concat(typeParams, ctx.recvTypeParams), v)
}

// enforceParamCaptures is enforceBoundaryCaptures for a parameter declared as
// raw by a function or method with the type parameters typeParams. One of them
// is no alias of its name, and any other name is the package's, whatever the
// caller declares.
func (t *galaASTTransformer) enforceParamCaptures(raw transpiler.Type, typeParams []string, v argValue) error {
	if transpiler.IsUnusable(raw) || slices.Contains(typeParams, raw.BaseName()) {
		return nil
	}
	return t.enforceSlotCaptures(raw, t.boundarySlot(raw, false), v)
}

// enforceBoundaryCaptures runs the capture check slot, the declared type of
// the parameter or field v fills, asks for: every capture of a `Sendable[F]`
// must be shareable, an `AsyncCallback[F]` may capture no reassignable `var`,
// and any other type is no boundary. A slot may name the marker through an
// alias (`type Thunk Sendable[func() int]`); one that names a marker around no
// function (`type Pinned Sendable[Point]`) takes a value, which captures
// nothing.
func (t *galaASTTransformer) enforceBoundaryCaptures(slot transpiler.Type, v argValue) error {
	return t.enforceSlotCaptures(slot, t.boundarySlot(slot, true), v)
}

// enforceSlotCaptures is enforceBoundaryCaptures for a slot written as written,
// whose aliases lead to slot (boundarySlot).
func (t *galaASTTransformer) enforceSlotCaptures(written, slot transpiler.Type, v argValue) error {
	inner, marked := transpiler.UnwrapSendable(slot)
	if !marked {
		return nil
	}
	if _, direct := transpiler.UnwrapSendable(written); !direct && !t.takesFunction(inner, v) {
		return nil
	}
	if transpiler.IsSendable(slot) {
		return t.enforceSendableCapturesInArg(v)
	}
	return t.enforceCallbackCaptures(slot, v)
}

// enforceSendableCapturesInArg runs the capture-safety check for v, an
// argument passed to a `Sendable` parameter.
func (t *galaASTTransformer) enforceSendableCapturesInArg(v argValue) error {
	if v.lambda.ok() {
		return t.checkSendableCaptures(t.lambdaCaptures(v.lambda))
	}
	return t.enforceSendableCapturesInExpr(v.expr)
}

// takesFunction reports whether v fills a slot of type inner, a boundary
// marker's, as a function: inner is a function type, or v is a function, which
// says so where inner is a type parameter still to be inferred, or a name a
// local type hides here.
func (t *galaASTTransformer) takesFunction(inner transpiler.Type, v argValue) bool {
	if v.lambda.ok() || t.resolveTranspilerTypeAsFuncType(inner) != nil {
		return true
	}
	if transpiler.IsUnusable(inner) {
		return false
	}
	name := inner.BaseName()
	return (t.getTypeMeta(name) == nil || t.isLocalTypeName(name)) &&
		t.resolveTranspilerTypeAsFuncType(t.trialArgType(v.expr)) != nil
}

// enforceFieldCaptures runs the check of enforceBoundaryCaptures for v, a value
// given to a field whose slot is slot (fieldSlotOf), when that is not an
// argument of the constructor of a struct declared in shorthand: by an
// assignment, a Copy override or a braced literal. A value of a field that holds
// no function (`Sendable[Point]`) is no closure, and a function moved from
// another marked field was checked when that was given it.
func (t *galaASTTransformer) enforceFieldCaptures(slot transpiler.Type, v argValue) error {
	inner, marked := transpiler.UnwrapSendable(slot)
	if !marked || !t.takesFunction(inner, v) || t.movesSendableField(v) {
		return nil
	}
	return t.enforceSlotCaptures(slot, slot, v)
}

// fieldSlotOf is what the capture check reads a field of the struct named
// structName as: recorded, the field's type as the struct declares it, with the
// marker the record may have lost, followed through its aliases where the
// struct is declared. The caller substitutes the struct's type arguments after,
// for they are named where the value is given: a field typed by a type
// parameter is no boundary, whatever that is given.
func (t *galaASTTransformer) fieldSlotOf(structName, field string, recorded transpiler.Type) transpiler.Type {
	typ := t.writtenFieldType(structName, field, recorded)
	if transpiler.IsUnusable(typ) {
		return typ
	}
	if meta := t.getTypeMeta(structName); meta != nil && slices.Contains(meta.TypeParams, typ.BaseName()) {
		return typ
	}
	return t.boundarySlot(typ, t.isLocalTypeName(strings.TrimPrefix(structName, t.packageName+".")))
}

// movesSendableField reports whether v is the function a field declared
// `Sendable[F]` of a value it names holds (`h.Run`). A field holding no function
// is read when v runs, if v is made a thunk, so it is not moved.
func (t *galaASTTransformer) movesSendableField(v argValue) bool {
	name, members, ok := memberPath(v.expr)
	if !ok || len(members) == 0 {
		return false
	}
	typ, _ := t.lookupLocalBinding(name)
	var slot transpiler.Type
	for _, field := range members {
		if typ, slot, ok = t.declaredFieldType(typ, field); !ok {
			return false
		}
	}
	inner, _ := transpiler.UnwrapSendable(slot)
	return transpiler.IsSendable(slot) && t.resolveTranspilerTypeAsFuncType(inner) != nil
}

// declaredFieldType is the type of the field of owner, a GALA struct or a
// pointer to one, and its slot (fieldSlotOf), with owner's type arguments.
func (t *galaASTTransformer) declaredFieldType(owner transpiler.Type, field string) (typ, slot transpiler.Type, ok bool) {
	owner = t.followAliasChain(owner)
	if ptr, isPtr := owner.(transpiler.PointerType); isPtr {
		owner = t.followAliasChain(ptr.Elem)
	}
	if transpiler.IsUnusable(owner) {
		return nil, nil, false
	}
	meta := t.getTypeMeta(owner.BaseName())
	if meta == nil {
		return nil, nil, false
	}
	declared, ok := meta.Fields[field]
	if !ok {
		return nil, nil, false
	}
	return t.substituteOwnerArgs(owner, meta, declared),
		t.substituteOwnerArgs(owner, meta, t.fieldSlotOf(owner.BaseName(), field, declared)), true
}

// boundarySlot is slot followed through its aliases to the boundary marker one
// of them names (`type Thunk Sendable[func() int]`), or to the end of the
// chain. An alias this file declares is read as it is written: typeAliases
// holds it without its marker, or not yet when it is declared further down.
// local says slot is written where the transformer is, so a type or type
// parameter declared there hides the package's of its name; an alias's target,
// and a declaration's parameter, name the package's.
func (t *galaASTTransformer) boundarySlot(slot transpiler.Type, local bool) transpiler.Type {
	for range len(t.typeAliases) + len(t.fileAliasDecls) + len(t.genericAliasDecls) + 1 {
		if _, marked := transpiler.UnwrapSendable(slot); marked || transpiler.IsUnusable(slot) {
			break
		}
		name := strings.TrimPrefix(slot.BaseName(), t.packageName+".")
		hidden := t.isLocalTypeName(name)
		var next transpiler.Type
		var ok bool
		switch {
		case local && t.activeTypeParams[name]:
		case local && t.markedAliases[name] != nil:
			return t.markedAliases[name]
		case local && hidden:
			next, ok = t.aliasTarget(slot)
		default:
			local = false
			if next, ok = t.fileAliasTarget(slot, name); ok {
				break
			}
			if hidden {
				next, ok = t.richAST.TypeAliases[name] // another file's
			} else {
				next, ok = t.aliasTarget(slot)
			}
		}
		if !ok || next.BaseName() == slot.BaseName() {
			break
		}
		slot = next
	}
	return slot
}

// fileAliasTarget is what typ stands for when it is the alias name this file
// declares at its top level, above or below: its target as written, with typ's
// type arguments in place of the alias's parameters.
func (t *galaASTTransformer) fileAliasTarget(typ transpiler.Type, name string) (transpiler.Type, bool) {
	d, declared := t.fileAliasDecls[name]
	if !declared {
		if d, declared = t.genericAliasDecls[name]; !declared {
			return nil, false
		}
	}
	target := t.writtenAliasTarget(name, d)
	if g, ok := typ.(transpiler.GenericType); ok && len(g.Params) == len(d.typeParams) {
		names := make([]string, len(d.typeParams))
		for i, p := range d.typeParams {
			names[i] = p.name
		}
		target = t.substituteConcreteTypes(target, names, g.Params)
	}
	return target, !target.IsNil()
}

// writtenFieldType is typ, the recorded type of a field of the struct named
// structName, or the boundary marker the field is declared with where the
// record lost it (writtenField).
func (t *galaASTTransformer) writtenFieldType(structName, field string, typ transpiler.Type) transpiler.Type {
	written := t.writtenField(structName, field)
	if _, marked := transpiler.UnwrapSendable(written); marked {
		return written
	}
	return typ
}

// boundaryParamByName returns the declared parameter type for the named
// parameter argName, drawn from the method or function metadata in ctx, and the
// type parameters it may name.
func boundaryParamByName(ctx callContext, argName string) (typ transpiler.Type, typeParams []string, ok bool) {
	if ctx.methodMeta != nil {
		for i, name := range ctx.methodMeta.ParamNames {
			if name == argName && i < len(ctx.methodMeta.ParamTypes) {
				return ctx.methodMeta.ParamTypes[i], ctx.methodMeta.TypeParams, true
			}
		}
	}
	if ctx.applyMethodMeta != nil {
		for i, name := range ctx.applyMethodMeta.ParamNames {
			if name == argName && i < len(ctx.applyMethodMeta.ParamTypes) {
				return ctx.applyMethodMeta.ParamTypes[i], ctx.applyTypeParams, true
			}
		}
	}
	if ctx.funcMeta != nil {
		for i, name := range ctx.funcMeta.ParamNames {
			if name == argName && i < len(ctx.funcMeta.ParamTypes) {
				return ctx.funcMeta.ParamTypes[i], ctx.funcMeta.TypeParams, true
			}
		}
	}
	return transpiler.NilType{}, nil, false
}

// lambdaCaptures is the free variables l captures, none for no lambda. It
// returns them for a GALA-E0037 check of the first unsafe one.
func (t *galaASTTransformer) lambdaCaptures(l lambdaSrc) []concurrency.Capture {
	if !l.node.Ok() {
		return nil
	}
	t.nativeCaptureCheck()
	return concurrency.FreeVariablesInLambdaNative(l.node)
}

// thunkCaptures is the free variables of e, a by-name argument, as the body
// of a thunk, none for no expression.
func (t *galaASTTransformer) thunkCaptures(e exprSrc) []concurrency.Capture {
	if !e.node.Ok() {
		return nil
	}
	t.nativeCaptureCheck()
	return concurrency.FreeVariablesInExpressionNative(nil, native.ExpressionNode{GalaNodeRef: e.node})
}

// nativeCaptureCheck tells onNativeCapture of a capture check on the
// native tree.
func (t *galaASTTransformer) nativeCaptureCheck() {
	if t.onNativeCapture != nil {
		t.onNativeCapture()
	}
}

// enforceSendableCapturesInExpr runs the capture-safety check for a by-name /
// thunk argument (`Future(counter + 1)` desugars to `() => counter + 1`). If the
// expression is itself an explicit lambda (or contains one), that lambda is
// analysed directly; otherwise the whole expression is analysed as a thunk body.
func (t *galaASTTransformer) enforceSendableCapturesInExpr(e exprSrc) error {
	if l := t.lambdaIn(e); l.ok() {
		return t.checkSendableCaptures(t.lambdaCaptures(l))
	}
	return t.checkSendableCaptures(t.thunkCaptures(e))
}

// checkSendableCaptures classifies each captured free variable and returns a
// GALA-E0037 error for the first one that is unsafe to share across a goroutine.
//
// Classification per capture:
//   - not a local binding (top-level function, type, package, import) → ignored;
//     these are not per-goroutine state and cannot race.
//   - a genuinely reassignable `var` → error (reassignment race): the enclosing
//     scope could rebind the variable slot while the goroutine reads it.
//   - a binding DECLARED `Sendable[F]` → safe: it is a caller-vouched function
//     value. The `Sendable` bound means the closure the caller passed already
//     had ITS captures checked (at the call site where the real closure literal
//     was supplied), so forwarding it across a further boundary is safe. This is
//     the propagation that makes the canonical concurrency-wrapper pattern
//     (forwarding a `compute Sendable[func() R]` into a Future) type-check.
//   - a `val` used WHOLE (as a value, or with a method called on it) whose type
//     is not Shareable → error (mutable pointee race): the goroutine and the
//     enclosing scope alias the same mutable payload. A bare `func` capture lands
//     here (a function type is never Shareable on its own), with a message
//     hinting that the parameter be made `Sendable`.
//   - a `val` used ONLY via pure field-read access paths → checked
//     FIELD-SENSITIVELY: accepted iff every accessed path reads through immutable
//     (`val`) fields to a Shareable type. Reading only the immutable fields of an
//     otherwise-unshareable value is genuinely race-free, so no `val`-snapshot
//     workaround is needed. The first path that reads through a mutable (`var`)
//     field, or bottoms out at an unshareable type, is rejected and named.
//   - a `val` of a Shareable type used whole → safe.
func (t *galaASTTransformer) checkSendableCaptures(caps []concurrency.Capture) error {
	if len(caps) == 0 {
		return nil
	}
	checker := concurrency.NewChecker(t.sendableMetaResolver())
	// Recognise Go scalar value types (time.Duration, os.FileMode, …) as
	// shareable via the shared Go-named-type underlying resolver; the predicate
	// itself accepts only a primitive-scalar underlying.
	checker.SetGoUnderlyingResolver(t.shareableUnderlying)
	checker.SetAliasResolver(t.unaliased)
	for _, c := range caps {
		if t.bindingScope(c.Name) == nil {
			// A top-level function, type or package, or a field name: not a
			// captured variable.
			continue
		}
		c, isValue := t.valueUses(c)
		if !isValue || t.isForeignDefaultName(c.Name) {
			continue
		}
		// A reassignable `var` is a race even when only its immutable fields are
		// read: the binding slot itself may be rebound while the goroutine runs.
		if t.isReassignable(c.Name) {
			return unshareableVarCaptureError(c)
		}
		typ, bound := t.lookupLocalBinding(c.Name)
		if !bound {
			// Resolves to a top-level function / type / package symbol — not a
			// captured local, so not a capture race.
			continue
		}
		// A `Sendable[F]`-declared binding is a vouched-safe function value. The
		// marker was erased from `typ` during inference (transformType unwraps
		// Sendable), so we consult the scope's recorded Sendable-ness rather than
		// the type. This must precede the IsShareable check, which would reject
		// the bare `func` type the binding actually stores.
		if t.isSendableBinding(c.Name) {
			continue
		}
		if err := t.checkCaptureShareable(checker, c, typ); err != nil {
			return err
		}
	}
	return nil
}

// isForeignDefaultName reports whether name, found in this package's scope, is
// written in another package's default argument being lowered: it means that
// package's declaration, not this one's of the same name.
func (t *galaASTTransformer) isForeignDefaultName(name string) bool {
	if !t.loweringForeignDefault() {
		return false
	}
	s := t.bindingScope(name)
	return s != nil && (s.parent == nil || s.defaultPlain[name])
}

// valueUses is c with only the uses that read a value, and false when it has
// none: a struct literal's key (`Node{Value: 7}`) names a field, a map's or a
// slice's is a value.
func (t *galaASTTransformer) valueUses(c concurrency.Capture) (concurrency.Capture, bool) {
	if c.Whole {
		return c, true
	}
	for _, key := range c.Keys {
		if t.writtenHasValueKeys(key.Type, key.In) {
			if !c.Used() {
				c.Pos = key.Pos
			}
			c.Whole = true
			break
		}
	}
	return c, c.Used()
}

// writtenHasValueKeys is hasValueKeys of typ, a literal's type as written, in
// the string literal in when that is a node. A type declared in the function
// around it is read off its declaration, which is not lowered yet when the
// literal's closure is checked.
func (t *galaASTTransformer) writtenHasValueKeys(typ native.TypeNode, in native.GalaNodeRef) bool {
	name, at := galaparser.NativeText(typ.QualifiedIdentifier().GalaNodeRef), typ.GalaNodeRef
	for {
		decl, ok := localTypeDecl(name, at)
		if !ok && in.Ok() {
			// An interpolated expression has a tree of its own.
			at, in = in, native.GalaNodeRef{}
			decl, ok = localTypeDecl(name, at)
		}
		if !ok {
			break
		}
		alias := decl.TypeAlias()
		if !alias.Ok() {
			return false // a struct
		}
		at = decl.GalaNodeRef
		if id := alias.Identifier(); id.Ok() {
			name, typ = galaparser.NativeText(id.GalaNodeRef), native.TypeNode{}
			continue
		}
		if typ = alias.Type_(); !typ.QualifiedIdentifier().Ok() {
			return true // spelled out: a map or a slice, for a literal of it
		}
		name = galaparser.NativeText(typ.QualifiedIdentifier().GalaNodeRef)
	}
	if !typ.Ok() {
		// `type Tally Counts`: the target is a bare name.
		if named := t.lookupTypeName(name); !named.IsNil() {
			return t.hasValueKeys(named)
		}
		return t.hasValueKeys(transpiler.ParseType(name))
	}
	return t.hasValueKeys(t.trialWrittenType(nativeType(typ)))
}

// localTypeDecl is the declaration of the type name in a block around at and
// before it.
func localTypeDecl(name string, at native.GalaNodeRef) (native.TypeDeclarationNode, bool) {
	for n := at; n.Ok(); n = n.Parent() {
		if n.Kind() != native.GalaKIND_block {
			continue
		}
		for _, stmt := range (blockSrc{node: n}).statements() {
			if stmt.at.node.StopIndex() >= at.StartIndex() {
				break
			}
			if stmt.kind != stmtType {
				continue
			}
			decl := native.TypeDeclarationNode{GalaNodeRef: stmt.kid.node}
			if galaparser.NativeText(decl.Identifier().GalaNodeRef) == name {
				return decl, true
			}
		}
	}
	return native.TypeDeclarationNode{}, false
}

// trialWrittenType is the type s names, lowered as a trial (see trial): the
// literal it is written in lowers it for good.
func (t *galaASTTransformer) trialWrittenType(s typeSrc) transpiler.Type {
	var typ transpiler.Type = transpiler.NilType{}
	t.trial(func() {
		if expr, err := t.lowerType(s); err == nil {
			typ = t.astTypeToTranspilerType(expr)
		}
	})
	return typ
}

// hasValueKeys reports whether the keys of a composite literal of the named
// type typ are values: typ is a map or a slice, or nothing is known of it.
func (t *galaASTTransformer) hasValueKeys(typ transpiler.Type) bool {
	if transpiler.IsUnusable(typ) {
		return true
	}
	under, _ := t.goUnderlying(typ)
	switch under.(type) {
	case transpiler.MapType, transpiler.ArrayType:
		return true
	}
	named := t.followAliasChain(typ)
	return t.getTypeMeta(named.BaseName()) == nil && t.goStructShape(named) == nil
}

// isReassignable reports whether name is a `var` the package may reassign: a
// local one, or a package-level one of this package, whichever GALA file
// declares it and wherever in the file. (A file's own package-level var is
// marked mutable only once its declaration is lowered.) A var of another
// package is none, nor is one a .go file declares.
func (t *galaASTTransformer) isReassignable(name string) bool {
	if t.isForeignDefaultName(name) {
		return false
	}
	if t.isMutableVar(name) {
		return true
	}
	s := t.bindingScope(name)
	if s == nil || s.parent != nil || t.richAST == nil {
		return false
	}
	meta := t.richAST.PackageVals[name]
	return meta != nil && !meta.IsVal
}

// checkCaptureShareable enforces the shareability of a single non-var, non-
// Sendable `val` capture. A capture used WHOLE (as a value, call callee, method
// receiver, index/match subject) must have its ENTIRE type Shareable. A capture
// used only via pure field-read access paths is checked path-by-path: every path
// must read through immutable fields to a Shareable type.
func (t *galaASTTransformer) checkCaptureShareable(checker *concurrency.Checker, c concurrency.Capture, typ transpiler.Type) error {
	if c.Whole || len(c.Paths) == 0 {
		if !checker.IsShareable(typ) {
			return unshareableValCaptureError(checker, c, typ)
		}
		return nil
	}
	for _, path := range c.Paths {
		fieldType, allImmutable, ok := t.resolveFieldPathType(typ, path)
		if !ok {
			// A hop could not be resolved (opaque Go type, unknown field): fall
			// back to the conservative whole-type check for this capture.
			if !checker.IsShareable(typ) {
				return unshareableValCaptureError(checker, c, typ)
			}
			return nil
		}
		if !allImmutable || !checker.IsShareable(fieldType) {
			return unshareableFieldPathCaptureError(checker, c, path, fieldType, allImmutable)
		}
	}
	return nil
}

// resolveFieldPathType walks a dotted field-read path (e.g. "policy.workspaceMode")
// off a binding's type using the transformer's struct metadata, returning the
// type the path resolves to, whether EVERY field hop along it is immutable
// (`val`), and whether the whole path resolved. A `var` field anywhere on the
// path clears allImmutable (reading a reassignable field races); an unresolvable
// hop (opaque Go-interop type, unknown field) returns ok=false so the caller can
// fall back conservatively.
func (t *galaASTTransformer) resolveFieldPathType(base transpiler.Type, path string) (finalType transpiler.Type, allImmutable bool, ok bool) {
	cur := base
	allImmutable = true
	for _, field := range strings.Split(path, ".") {
		ft, immutable, hopOK := t.resolveStructFieldType(cur, field)
		if !hopOK {
			return transpiler.NilType{}, false, false
		}
		if !immutable {
			allImmutable = false
		}
		cur = ft
	}
	return cur, allImmutable, true
}

// resolveStructFieldType resolves a single field of a GALA struct/sealed type via
// its metadata, returning the field's type (with the owner's type arguments
// substituted for the declaration's type parameters), whether the field is an
// immutable (`val`) field, and whether resolution succeeded. Go-synthesized
// (opaque) metadata — recognised by an empty DefinedIn, exactly as
// sendableMetaResolver does — is treated as unresolvable, the safe direction.
func (t *galaASTTransformer) resolveStructFieldType(owner transpiler.Type, field string) (fieldType transpiler.Type, immutable bool, ok bool) {
	if transpiler.IsUnusable(owner) {
		return transpiler.NilType{}, false, false
	}
	// An alias has no fields of its own; read them off the struct it names.
	if target, isAlias := t.unaliased(owner); isAlias {
		owner = target
	}
	meta := t.getTypeMeta(owner.BaseName())
	if meta == nil || meta.DefinedIn == "" {
		return transpiler.NilType{}, false, false
	}
	ft, ok := t.metaFieldType(owner, meta, field)
	if !ok {
		return transpiler.NilType{}, false, false
	}
	immutable = true
	for i, fn := range meta.FieldNames {
		if fn == field {
			if i < len(meta.ImmutFlags) {
				immutable = meta.ImmutFlags[i]
			}
			break
		}
	}
	return ft, immutable, true
}

// metaFieldType is the type of owner's field, whose metadata is meta, with
// owner's type arguments substituted for the declaration's type parameters.
func (t *galaASTTransformer) metaFieldType(owner transpiler.Type, meta *transpiler.TypeMetadata, field string) (transpiler.Type, bool) {
	ft, ok := meta.Fields[field]
	if !ok {
		return nil, false
	}
	return t.substituteOwnerArgs(owner, meta, ft), true
}

// substituteOwnerArgs is ft, the type of a field meta declares, with owner's
// type arguments in place of the declaration's type parameters.
func (t *galaASTTransformer) substituteOwnerArgs(owner transpiler.Type, meta *transpiler.TypeMetadata, ft transpiler.Type) transpiler.Type {
	if g, isGeneric := owner.(transpiler.GenericType); isGeneric && len(meta.TypeParams) > 0 && len(g.Params) > 0 {
		return t.substituteConcreteTypes(ft, meta.TypeParams, g.Params)
	}
	return ft
}

// unshareableVarCaptureError builds the GALA-E0037 error for a captured
// reassignable `var`. The position points at the exact offending identifier.
func unshareableVarCaptureError(c concurrency.Capture) error {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUnshareableCapture,
		c.Pos.Line, c.Pos.Column,
		fmt.Sprintf("closure crossing a concurrency boundary captures reassignable var %q — a data race, because the enclosing scope may reassign it while the goroutine runs", c.Name),
		fmt.Sprintf("snapshot it into an immutable `val` before the boundary (e.g. `val %s = %s` outside the closure) so the goroutine captures a stable copy", c.Name, c.Name),
	)
}

// unshareableValCaptureError builds the GALA-E0037 error for a captured `val`
// whose type is not deeply immutable (Shareable). A captured function value gets
// a distinct message: a bare `func` type carries no guarantee about its own
// captures, so the fix is to make the forwarded parameter `Sendable`, whose
// bound propagates the safety obligation to the caller (the Send-style rule).
func unshareableValCaptureError(checker *concurrency.Checker, c concurrency.Capture, typ transpiler.Type) error {
	if ft, ok := typ.(transpiler.FuncType); ok {
		return galaerr.NewCodedSemanticError(
			galaerr.CodeUnshareableCapture,
			c.Pos.Line, c.Pos.Column,
			fmt.Sprintf("closure crossing a concurrency boundary captures function value %q (type %s) — a function value may itself close over mutable state, so it cannot cross the boundary unless it is Sendable", c.Name, ft.String()),
			fmt.Sprintf("declare the parameter as `%s Sendable[%s]` — the Sendable bound requires each caller to pass a closure whose own captures are shareable, and propagates the check to the call site where the closure is written", c.Name, ft.String()),
		)
	}
	if unknownIsTheCause(checker, typ) {
		// The value is rejected only because (part of) its type is unknown, so
		// it cannot be shown safe: the check fails closed. Usually the
		// expression that defined it does not resolve — a misspelled or missing
		// function of another package — and saying "not safe to share" would
		// send the reader after a data race that does not exist. A type whose
		// known part is itself unshareable (say a Go slice of an unresolved
		// element) keeps the data-race message.
		return galaerr.NewCodedSemanticError(
			galaerr.CodeUnshareableCapture,
			c.Pos.Line, c.Pos.Column,
			fmt.Sprintf("closure crossing a concurrency boundary captures %q, whose type %s", c.Name, uninferredReason),
			uninferredCaptureHint(c.Name),
		)
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUnshareableCapture,
		c.Pos.Line, c.Pos.Column,
		fmt.Sprintf("closure crossing a concurrency boundary captures %q (type %s), whose type is not safe to share — a data race on its mutable contents", c.Name, typ.String()),
		"use an immutable collection (collection_immutable) or snapshot the needed data into an immutable `val`; or restructure so the closure returns the value instead of capturing it",
	)
}

// unshareableFieldPathCaptureError builds the GALA-E0037 error for a capture used
// ONLY via field-read paths where one accessed path is unsafe: it either reads
// through a mutable (`var`) field — a race with the field's reassignment — or
// bottoms out at a type that is itself not deeply immutable. The message names
// the specific offending field path (e.g. `m.sessions`) and why, and the caret
// points at the captured base identifier.
func unshareableFieldPathCaptureError(checker *concurrency.Checker, c concurrency.Capture, path string, fieldType transpiler.Type, allImmutable bool) error {
	fullPath := c.Name + "." + path
	var why, hint string
	if !allImmutable {
		why = "it reads through a mutable (`var`) field — a data race, because the enclosing scope may reassign that field while the goroutine reads it"
		hint = fmt.Sprintf("read only immutable (`val`) fields of %q across the boundary, or snapshot the needed field into an immutable `val` before it", c.Name)
	} else if unknownIsTheCause(checker, fieldType) {
		why = "its type " + uninferredReason
		hint = fmt.Sprintf("check the declared type of field %q — a type that does not resolve leaves it unknown", fullPath)
	} else {
		why = fmt.Sprintf("its type (type %s) is not safe to share — a data race on its mutable contents", fieldType.String())
		hint = fmt.Sprintf("read a deeply-immutable field of %q instead, or snapshot the needed data into an immutable `val` before the boundary", c.Name)
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUnshareableCapture,
		c.Pos.Line, c.Pos.Column,
		fmt.Sprintf("closure crossing a concurrency boundary reads field path %q on captured %q, which is not safe to share: %s", fullPath, c.Name, why),
		hint,
	)
}

// uninferredReason is the GALA-E0037 reason for a capture or field path
// rejected only because its type is (partly) unknown.
const uninferredReason = "could not be inferred, so it cannot be shown safe to share"

// uninferredCaptureHint is the GALA-E0037 hint for a capture whose type is
// unknown: the defining expression, not a data race, is what to fix.
func uninferredCaptureHint(name string) string {
	return fmt.Sprintf("check that the expression defining %q resolves — an undefined function or a type error leaves its type unknown", name)
}

// unknownIsTheCause reports whether typ is rejected only because part of it is
// unknown: with every unknown part taken as a shareable scalar it would pass.
// An immutable collection of an unresolved element (`Array[<unknown>]`) is
// such a type; a Go slice of one is not, its known outer type already races.
func unknownIsTheCause(checker *concurrency.Checker, typ transpiler.Type) bool {
	return transpiler.ContainsUnusable(typ) && checker.IsShareable(withKnownLeaves(typ))
}

// withKnownLeaves returns typ with every unknown part replaced by int, walking
// the composite types transpiler.ContainsUnusable looks inside (a function
// type is left as it is: a function value is never shareable on its own).
func withKnownLeaves(typ transpiler.Type) transpiler.Type {
	if transpiler.IsUnusable(typ) {
		return transpiler.BasicType{Name: "int"}
	}
	switch v := typ.(type) {
	case transpiler.ArrayType:
		v.Elem = withKnownLeaves(v.Elem)
		return v
	case transpiler.ChanType:
		v.Elem = withKnownLeaves(v.Elem)
		return v
	case transpiler.StructType:
		return transpiler.MapMembers(v, withKnownLeaves)
	case transpiler.PointerType:
		v.Elem = withKnownLeaves(v.Elem)
		return v
	case transpiler.MapType:
		return transpiler.MapType{Key: withKnownLeaves(v.Key), Elem: withKnownLeaves(v.Elem)}
	case transpiler.GenericType:
		params := make([]transpiler.Type, len(v.Params))
		for i, p := range v.Params {
			params[i] = withKnownLeaves(p)
		}
		return transpiler.GenericType{Base: withKnownLeaves(v.Base), Params: params}
	}
	return typ
}

// isSendable reports whether s, a parameter's or binding's declared type
// annotation, is the `Sendable[F]` boundary marker, in any qualified form:
// `Sendable[...]`, a package-qualified `std.Sendable[...]`, or a dot-imported
// re-export. lowerType erases the transparent marker before the type reaches
// scope (the stored type is the bare inner `F`), so this purely syntactic check
// is how a Sendable-declared binding is remembered — see markSendable.
func (s typeSrc) isSendable() bool {
	// The marker's own name is the last identifier; any leading qualifier (a
	// package alias) is ignored, matching transpiler.UnwrapSendable's
	// package-agnostic base-name comparison.
	return s.boundaryMarker() == transpiler.TypeSendable
}

// boundaryMarker is the name of the boundary marker (transpiler.IsBoundaryMarker)
// s is written with, "" for none.
func (s typeSrc) boundaryMarker() string {
	if !s.ok() || !s.named() || !transpiler.IsBoundaryMarker(s.lastName()) {
		return ""
	}
	if args, ok := s.typeArgs(); !ok || len(args) != 1 {
		return ""
	}
	return s.lastName()
}
