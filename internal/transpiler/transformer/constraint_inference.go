package transformer

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// Inferring a type argument from a constraint.
//
// A constraint with type arguments can name other type parameters of the
// same list: `func f[T any, C Iterable[T, C]](xs C)`. A call `f(nums)` binds
// C from the argument, and nothing binds T directly; T is what makes the
// type of nums implement Iterable[T, C]. As Go does, inference then matches
// each method the constraint requires against the same method of C's type
// argument: `Filter(p func(T) bool) C` against `Filter(p func(int) bool)
// Nums` binds T to int. And as Go's constraint type inference does, it
// unifies the constraint's core type with C's type argument: for
// `fold[S SliceOf[E], E any](s S, ...)` with `type SliceOf[X any]
// interface{ ~[]X }` and S bound to []float64, []E against []float64 binds E
// to float64 (inferFromGoCoreTypes does the same for a Go callee).

// inferFromConstraints adds to bound the type parameters of typeParams that
// the constraints of the bound ones determine (see above), until no more are
// found.
func (t *galaASTTransformer) inferFromConstraints(typeParams []string, constraints map[string]transpiler.Type, bound map[string]transpiler.Type) {
	if len(bound) == 0 || len(bound) == len(typeParams) {
		return
	}
	owners := constraintOwners(typeParams, constraints)
	if len(owners) == 0 {
		return
	}
	// Each owner is read once its type argument is known.
	done := make(map[string]bool, len(owners))
	for grew := true; grew; {
		grew = false
		for _, tp := range owners {
			if arg := bound[tp]; arg != nil && !done[tp] {
				done[tp] = true
				if t.inferFromConstraint(constraints[tp], arg, typeParams, bound) {
					grew = true
				}
				if t.unifyCoreType(t.instanceCoreType(constraints[tp]), arg, typeParams, bound) {
					grew = true
				}
			}
		}
	}
}

// constraintOwners lists the type parameters of typeParams whose constraint
// names another of them: only such a constraint can bind it.
func constraintOwners(typeParams []string, constraints map[string]transpiler.Type) []string {
	var owners []string
	for _, tp := range typeParams {
		if c := constraints[tp]; transpiler.IsInterfaceConstraint(c) && typeMentionsTypeParam(c, typeParams) {
			owners = append(owners, tp)
		}
	}
	return owners
}

// hasCoreTypeOwner reports whether the constraint of one of typeParams has a
// core type naming another of them (`S SliceOf[E]`), so that binding S binds
// E (see inferFromConstraints).
func (t *galaASTTransformer) hasCoreTypeOwner(typeParams []string, constraints map[string]transpiler.Type) bool {
	return slices.ContainsFunc(typeParams, func(tp string) bool {
		c := constraints[tp]
		if !transpiler.IsInterfaceConstraint(c) || !typeMentionsTypeParam(c, typeParams) {
			return false
		}
		core := t.instanceCoreType(c)
		return core != nil && typeMentionsTypeParam(core, typeParams)
	})
}

// inferFromConstraintsSeeded is inferFromConstraints over bound together
// with seed, the type arguments written at the call (or given by its slot),
// which the caller keeps apart from bound: only what the constraints newly
// bind is added to bound. `mk[Floats](0, f)` with `S SliceOf[E]` binds E to
// float64 from the written Floats before the constant can bind it.
func (t *galaASTTransformer) inferFromConstraintsSeeded(typeParams []string, constraints, seed, bound map[string]transpiler.Type) {
	if len(seed) == 0 {
		t.inferFromConstraints(typeParams, constraints, bound)
		return
	}
	if len(constraintOwners(typeParams, constraints)) == 0 {
		return
	}
	view := maps.Clone(bound)
	maps.Copy(view, seed) // the written type arguments win, as in the call
	t.inferFromConstraints(typeParams, constraints, view)
	for tp, typ := range view {
		_, inBound := bound[tp]
		_, inSeed := seed[tp]
		if !inBound && !inSeed {
			bound[tp] = typ
		}
	}
}

// instanceCoreType is the core type of the constraint c (coreTypeOfConstraint)
// with c's type arguments for the type parameters of the Go interface it
// instantiates: []E of `SliceOf[E]` for `type SliceOf[X any] interface{ ~[]X }`.
// nil when c has none or it is not known.
func (t *galaASTTransformer) instanceCoreType(c transpiler.Type) transpiler.Type {
	if c == nil {
		return nil
	}
	// Through a GALA alias (`type SOf[X any] SliceOf[X]`), the Go
	// interface it names, with the alias's type arguments in place.
	c = t.followAliasChain(c)
	core, _ := t.coreTypeOfConstraint(c)
	if core == nil {
		return nil
	}
	g, generic := c.(transpiler.GenericType)
	if !generic {
		return core
	}
	data := t.goConstraintData(c)
	if data == nil {
		return nil
	}
	return t.instantiateGoType(core, data.TypeParams, g.Params)
}

// inferMethodFromConstraints adds to bound the type parameters of the generic
// method m that the constraints of its bound ones determine, as
// inferFromConstraints does for a function. typeParams names m's type
// parameters, position by position, as bound does; bound may hold other
// names, and only typeParams are added. The constraints are read with the
// receiver's type parameters, recvParams, bound to its type arguments,
// recvArgs. m's own parameters are renamed to fresh names first, so a
// receiver type argument that names a type parameter of the caller spelled
// like one of m's (`T` in `Wrap[T]` inside a `func g[T any]`) stays apart
// from it (see resolveMethodCallTypeWithParams).
func (t *galaASTTransformer) inferMethodFromConstraints(m *transpiler.MethodMetadata, typeParams []string, recvParams []string, recvArgs []transpiler.Type, bound map[string]transpiler.Type) {
	// Only a constraint that names another of the method's type parameters
	// can bind it (see inferFromConstraints).
	if len(typeParams) != len(m.TypeParams) || !slices.ContainsFunc(m.TypeParams, func(tp string) bool {
		c := m.TypeParamConstraints[tp]
		return transpiler.IsInterfaceConstraint(c) && typeMentionsTypeParam(c, m.TypeParams)
	}) {
		return
	}
	fresh := make([]string, len(m.TypeParams))
	rename := make(map[string]transpiler.Type, len(m.TypeParams))
	for i, tp := range m.TypeParams {
		fresh[i] = freshMethodTypeParamName(i)
		rename[tp] = transpiler.NamedType{Name: fresh[i]}
	}
	constraints := make(map[string]transpiler.Type, len(m.TypeParams))
	own := make(map[string]transpiler.Type, len(m.TypeParams))
	for i, tp := range m.TypeParams {
		if c := m.TypeParamConstraints[tp]; c != nil {
			constraints[fresh[i]] = t.substituteConcreteTypes(t.substituteInType(c, rename), recvParams, recvArgs)
		}
		if typ, ok := bound[typeParams[i]]; ok {
			own[fresh[i]] = typ
		}
	}
	t.inferFromConstraints(fresh, constraints, own)
	for i, name := range fresh {
		if _, ok := bound[typeParams[i]]; !ok && own[name] != nil {
			bound[typeParams[i]] = own[name]
		}
	}
}

// inferFromConstraint binds, in bound, the type parameters of typeParams
// that unifying the methods the constraint c requires with those of arg, the
// type argument c constrains, determines. It reports whether it bound any.
func (t *galaASTTransformer) inferFromConstraint(c, arg transpiler.Type, typeParams []string, bound map[string]transpiler.Type) bool {
	required, ok := t.requiredMethods(t.followAliasChain(c))
	if !ok {
		return false
	}
	method, ok := t.methodsOf(arg)
	if !ok {
		// A Go type: its methods bind type parameters, but one missing here
		// may exist, so constraintMismatch does not judge it.
		method, ok = t.goMethodsOf(arg)
	}
	if !ok {
		return false
	}
	before := len(bound)
	for _, want := range required() {
		have, ok := method(want.name)
		if !ok || !want.exact || !have.exact {
			continue
		}
		t.unifyForInference(
			transpiler.FuncType{Params: want.params, Results: want.results},
			transpiler.FuncType{Params: have.params, Results: have.results},
			typeParams, bound)
	}
	return len(bound) > before
}

// methodsOf returns the lookup of the methods a value of type typ has,
// instantiated with its type arguments: those of a GALA type (implTypeOf) or
// of an interface (requiredMethods). A method with type parameters of its own
// is not found. ok is false for any other type.
func (t *galaASTTransformer) methodsOf(typ transpiler.Type) (func(name string) (ifaceMethod, bool), bool) {
	if impl, ok := t.implTypeOf(typ); ok {
		return func(name string) (ifaceMethod, bool) {
			m := impl.meta.Methods[name]
			if m == nil && impl.meta.DeclaredInGo {
				return t.goIfaceMethod(typ, name)
			}
			if m == nil || len(m.TypeParams) > 0 || m.IsGeneric {
				return ifaceMethod{}, false
			}
			return t.instantiateMethod(m, impl.meta.TypeParams, impl.args), true
		}, true
	}
	listed, ok := t.requiredMethods(t.followAliasChain(typ))
	if !ok {
		return nil, false
	}
	byName := make(map[string]ifaceMethod)
	for _, m := range listed() {
		byName[m.name] = m
	}
	return func(name string) (ifaceMethod, bool) {
		m, ok := byName[name]
		return m, ok
	}, true
}

// goMethodsOf is methodsOf for a value of a Go type, with the methods its
// package gives it in GALA.
func (t *galaASTTransformer) goMethodsOf(typ transpiler.Type) (func(name string) (ifaceMethod, bool), bool) {
	base := receiverBase(derefType(typ))
	if _, data := t.goTypeDataFor(base); data == nil {
		return nil, false
	}
	return func(name string) (ifaceMethod, bool) {
		if m, ok := t.goIfaceMethod(typ, name); ok {
			return m, true
		}
		meta := t.getTypeMeta(base.BaseName())
		if meta == nil || !meta.DeclaredInGo {
			return ifaceMethod{}, false
		}
		var args []transpiler.Type
		if gen, ok := derefType(typ).(transpiler.GenericType); ok {
			args = gen.Params
		}
		if len(args) != len(meta.TypeParams) {
			return ifaceMethod{}, false
		}
		m := meta.Methods[name]
		if m == nil || m.IsGeneric || len(m.TypeParams) > 0 {
			return ifaceMethod{}, false
		}
		return t.instantiateMethod(m, meta.TypeParams, args), true
	}, true
}

// goIfaceMethod is the method name a value of type typ has from Go, as Go
// declares it.
func (t *galaASTTransformer) goIfaceMethod(typ transpiler.Type, name string) (ifaceMethod, bool) {
	sig := t.goMethodSignature(typ, name)
	if sig == nil {
		return ifaceMethod{}, false
	}
	m := ifaceMethod{name: name, results: sig.Returns, variadic: sig.IsVariadic, exact: !sig.Inexact}
	for _, p := range sig.Params {
		m.params = append(m.params, p.Type)
	}
	return m, true
}

// checkConstraintTypeArgs rejects a call of a generic function (callCtx's)
// whose type argument for a parameter constrained by an interface does not
// implement that interface, instantiated with the call's type arguments
// (GALA-E0100): `dropFirstKeep(words, p)` for `C Seq[T, C]` needs the
// argument's type to implement Seq[T, C] with T and C bound. The call's type
// arguments are the ones its lambdas were lowered against
// (inferFuncTypeSubstFromArgs), placeholders left out.
func (t *galaASTTransformer) checkConstraintTypeArgs(c callSrc, callCtx functionCallContext) error {
	fm := callCtx.funcMeta
	if fm == nil || len(callCtx.inferredTypeSubst) == 0 || !slices.ContainsFunc(fm.TypeParams, func(tp string) bool {
		return transpiler.IsInterfaceConstraint(fm.TypeParamConstraints[tp])
	}) {
		return nil
	}
	bound := boundTypeArgs(callCtx)
	for _, tp := range fm.TypeParams {
		constraint, typeArg := fm.TypeParamConstraints[tp], bound[tp]
		if typeArg == nil || !transpiler.IsInterfaceConstraint(constraint) {
			continue
		}
		inst := t.substituteInType(constraint, bound)
		if typeMentionsTypeParam(inst, fm.TypeParams) {
			continue
		}
		required, ok := t.requiredMethods(t.followAliasChain(inst))
		if !ok {
			continue
		}
		why, hint := t.constraintMismatch(typeArg, required())
		if why == "" {
			continue
		}
		r := c.anchor().rng()
		return spanErrorAt(galaerr.CodeInterfaceNotImplemented, r, r,
			fmt.Sprintf("%s, the type argument for %s of %s, does not implement its constraint %s: %s",
				displayType(typeArg), tp, fm.Name, displayType(inst), why),
			hint)
	}
	return nil
}

// boundTypeArgs is the type arguments of callCtx's call that are known: those
// its lambdas were lowered against (inferFuncTypeSubstFromArgs), placeholders
// (those Go infers itself, `any` or a slot's type) left out.
func boundTypeArgs(callCtx functionCallContext) typeSubstMap {
	bound := make(typeSubstMap, len(callCtx.inferredTypeSubst))
	for tp, typ := range callCtx.inferredTypeSubst {
		if !callCtx.placeholderTypeParams[tp] {
			bound[tp] = typ
		}
	}
	return bound
}

// constraintMismatch says why typeArg lacks one of required, the methods of
// its instantiated constraint, and how to fix it; "" when it has them all or
// that cannot be told exactly. A GALA type is judged as checkInterfaceSlot
// judges it (implMismatch); an interface by its methods' signatures.
func (t *galaASTTransformer) constraintMismatch(typeArg transpiler.Type, required []ifaceMethod) (why, hint string) {
	if impl, ok := t.implTypeOf(typeArg); ok {
		for _, m := range required {
			if why, hint := t.implMismatch(impl, m); why != "" {
				return why, hint
			}
		}
		return "", ""
	}
	method, ok := t.methodsOf(typeArg)
	if !ok {
		return "", ""
	}
	for _, want := range required {
		signatureHint := "pass a type whose " + want.name + " has the constraint's exact signature"
		have, ok := method(want.name)
		if !ok {
			return "it has no method " + want.name, signatureHint
		}
		if !want.exact || !have.exact {
			continue
		}
		if why := t.signatureMismatch(have, want); why != "" {
			return why, signatureHint
		}
	}
	return "", ""
}

// checkConstraintInference rejects a call of a generic function (callCtx's)
// that inference leaves a type parameter of unbound although a lambda
// argument needs it, when the parameter appears only in the constraint of
// another, bound one (GALA-E0104): `f(s, (x) => x > 1)` for
// `func f[T any, C Seq[T, C]](xs C, p func(T) bool)` with an `s` whose type's
// methods do not reveal T. The lambda would otherwise be lowered against
// `any`. The diagnostic names the type arguments to write.
func (t *galaASTTransformer) checkConstraintInference(c callSrc, callCtx functionCallContext) error {
	fm := callCtx.funcMeta
	placeholder := callCtx.placeholderTypeParams
	if fm == nil || len(placeholder) == 0 {
		return nil
	}
	sig := genericSignature{name: fm.Name, typeParams: fm.TypeParams, constraints: fm.TypeParamConstraints, paramTypes: fm.ParamTypes, paramNames: fm.ParamNames, variadic: fm.Variadic}
	return t.constraintInferenceError(c, sig, fm.Name, func(tp string) bool { return placeholder[tp] }, callCtx.inferredTypeSubst)
}

// checkMethodConstraintInference is checkConstraintInference for a call of
// m, a generic method of the type owner, whose type parameters inference
// bound in subst as far as it could: `ops.Keep(s, (x) => x > 1)` for
// `func (o Ops) Keep[T any, C Seq[T, C]](xs C, p func(T) bool)`. m's
// constraints are read with the receiver's type parameters, recvParams,
// bound to its type arguments, recvArgs.
func (t *galaASTTransformer) checkMethodConstraintInference(c callSrc, owner string, m *transpiler.MethodMetadata, recvParams []string, recvArgs []transpiler.Type, subst typeSubstMap) error {
	unbound := func(tp string) bool { return subst[tp] == nil || subst[tp].IsNil() }
	if !slices.ContainsFunc(m.TypeParams, unbound) {
		return nil
	}
	constraints := make(map[string]transpiler.Type, len(m.TypeParamConstraints))
	for tp, ct := range m.TypeParamConstraints {
		constraints[tp] = t.substituteConcreteTypes(ct, recvParams, recvArgs)
	}
	sig := genericSignature{name: owner + "." + m.Name, typeParams: m.TypeParams, constraints: constraints, paramTypes: m.ParamTypes, paramNames: m.ParamNames, variadic: m.Variadic}
	return t.constraintInferenceError(c, sig, m.Name, unbound, subst)
}

// genericSignature is what checking the inference of a generic call reads
// of the function or method called.
type genericSignature struct {
	name        string // the callee, as the diagnostic names it
	typeParams  []string
	constraints map[string]transpiler.Type
	paramTypes  []transpiler.Type
	paramNames  []string
	variadic    bool
}

// constraintInferenceError is the GALA-E0104 of a call of sig, which the
// hint spells as callee, when inference left a type parameter unbound (as
// unbound reports; subst holds the bound ones) that appears only in the
// constraint of a bound one and that a lambda argument needs. It is nil when
// there is none.
func (t *galaASTTransformer) constraintInferenceError(c callSrc, sig genericSignature, callee string, unbound func(string) bool, subst map[string]transpiler.Type) error {
	for _, tp := range sig.typeParams {
		if !unbound(tp) {
			continue
		}
		// The bound parameter whose constraint names tp.
		var owner string
		var constraint transpiler.Type
		for _, other := range sig.typeParams {
			if oc := sig.constraints[other]; !unbound(other) && transpiler.IsInterfaceConstraint(oc) && typeMentionsTypeParam(oc, []string{tp}) {
				owner, constraint = other, oc
				break
			}
		}
		if owner == "" || !t.lambdaNeedsTypeParam(sig, c.args, tp) {
			continue
		}
		spelled := make([]string, len(sig.typeParams))
		for k, p := range sig.typeParams {
			if unbound(p) {
				spelled[k] = "<" + p + ">"
			} else {
				spelled[k] = displayType(subst[p])
			}
		}
		r := c.anchor().rng()
		return spanErrorAt(galaerr.CodeConstraintInference, r, r,
			fmt.Sprintf("cannot infer %s in this call of %s: %s appears only in %s, the constraint of %s, and the methods of %s's type argument %s do not determine it",
				tp, sig.name, tp, displayType(constraint), owner, owner, displayType(subst[owner])),
			fmt.Sprintf("write the type arguments: %s[%s](...)", callee, strings.Join(spelled, ", ")))
	}
	return nil
}

// lambdaNeedsTypeParam reports whether a lambda among args with a parameter
// that declares no type fills a parameter of sig whose type mentions the
// type parameter tp. A lambda whose parameters are all annotated binds tp
// itself.
func (t *galaASTTransformer) lambdaNeedsTypeParam(sig genericSignature, args argsSrc, tp string) bool {
	for _, a := range t.callArgs(args, sig.paramNames) {
		pi := paramIndex(a.slot, sig.paramTypes, sig.variadic)
		if !a.lambda.ok() || pi < 0 || !typeMentionsTypeParam(sig.paramTypes[pi], []string{tp}) {
			continue
		}
		if slices.ContainsFunc(a.lambda.params(), func(p paramDecl) bool { return !p.typ.ok() }) {
			return true
		}
	}
	return false
}
