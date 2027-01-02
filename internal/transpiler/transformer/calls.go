package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"maps"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// This file contains function/method call transformation logic extracted from expressions.go
// Functions: applyCallSuffix, transformCallWithArgsCtx, handleNamedArgsCall,
//            lowerArg, transformArgument, inferTypeArgsFromApply,
//            isGenericMethodName, isGenericMethodWithImports, isMethodGenericViaTypeMeta

// forbiddenGoBuiltinSuggestions maps each bare Go builtin that GALA forbids in
// source to an actionable replacement. Bare builtins are the last symbols that
// resolve with no import and no GALA declaration; forbidding them removes that
// implicit Go-leakage special case and steers authors toward GALA-native
// idioms or the sanctioned interop wrappers.
var forbiddenGoBuiltinSuggestions = map[string]string{
	"len":     "use `.Size()` (logical size — characters for strings) or `.ByteSize()` (raw bytes) instead of `len(...)`",
	"append":  "use `go_interop.SliceAppend` / `SliceAppendAll`, or build an `Array`/`List` from collection_immutable",
	"make":    "use `go_interop.SliceWithSize` / `SliceWithCapacity` / `MapEmpty`, or an empty `Array`/`HashMap`",
	"new":     "use `go_interop.New[T]()` for a pointer, or a zero value / `Option[T]`",
	"cap":     "use `go_interop.SliceCap(...)`",
	"copy":    "use `go_interop.SliceCopy(...)`, or copy an `Array`",
	"delete":  "use `go_interop.MapDelete(...)`, or `HashMap.Remove(...)`",
	"close":   "use `go_interop.CloseChan(...)` (or `CloseSignal(...)` for a signal channel)",
	"complex": "use `go_interop.Complex(...)`",
	"real":    "use `go_interop.Real(...)`",
	"imag":    "use `go_interop.Imag(...)`",
	"panic":   "use `go_builtins.Panic(...)` — or prefer `Option` / `Try` / `Either` for recoverable failure",
	"recover": "`recover` is not available on the GALA surface; `Try` captures panics — use `Try(() => ...)` / `TryApply`",
	"min":     "use `if (a < b) a else b`, `math.Min` for float64, or `slices.Min` on a Go slice",
	"max":     "use `if (a > b) a else b`, `math.Max` for float64, or `slices.Max` on a Go slice",
	"clear":   "use `.Clear()` on a collection_mutable collection; for a Go map, start a new one with `go_interop.MapEmpty`",
}

// ForbiddenGoBuiltins returns the set of bare Go builtins that GALA forbids on
// its surface (GALA-E0035), keyed by name. It is the exported view of
// forbiddenGoBuiltinSuggestions so downstream tooling — notably the LSP
// completion provider — can avoid suggesting a builtin the compiler will
// reject, without re-declaring a list that could drift out of sync.
func ForbiddenGoBuiltins() map[string]bool {
	out := make(map[string]bool, len(forbiddenGoBuiltinSuggestions))
	for name := range forbiddenGoBuiltinSuggestions {
		out[name] = true
	}
	return out
}

// ForbiddenGoBuiltinHint is the replacement GALA-E0035 suggests for the Go
// builtin name, and whether name is one.
func ForbiddenGoBuiltinHint(name string) (string, bool) {
	hint, ok := forbiddenGoBuiltinSuggestions[name]
	return hint, ok
}

// checkForbiddenGoBuiltinCall rejects a call to a bare Go builtin as a hard
// error (GALA-E0035). It is resolver-aware: the name is only forbidden when it
// is a bare identifier that does NOT resolve to a user-defined function, a
// local binding (val/var/param), or a declared type/struct. This keeps
// user-defined functions that happen to share a builtin's name legal — e.g.
// `func delete(...)` (examples/kvstore.gala) and `func copy(...)`
// (examples/method_default_params.gala) — while forbidding the builtins
// themselves. A selector call (`x.copy()`) is never a bare builtin and is not
// checked. Returns nil when the call is allowed.
// checkForbiddenGoBuiltinCall's line/col identify the callee identifier's start.
// When exactStart is true the position is the real primary-expression token
// (via primaryStartOf), so the diagnostic can carry an EXACT span covering the
// whole identifier — the caret in the rich CLI renderer then underlines `len`
// itself rather than a single derived character. When exactStart is false the
// caller only had an approximate position, so the span is left for the renderer
// to derive.
func (t *galaASTTransformer) checkForbiddenGoBuiltinCall(fun ast.Expr, line, col int, exactStart bool) error {
	id, ok := fun.(*ast.Ident)
	if !ok {
		return nil
	}
	suggestion, isBuiltin := forbiddenGoBuiltinSuggestions[id.Name]
	if !isBuiltin {
		return nil
	}
	// Resolver-aware guards: a name that resolves to something the author
	// declared is that declaration, not the builtin.
	if t.getFunction(id.Name) != nil { // user-defined function (delete/copy stay legal)
		return nil
	}
	// A local val/var/param, a type in scope, or a declared type / companion.
	if !t.getType(id.Name).IsNil() || t.getTypeMeta(id.Name) != nil {
		return nil
	}
	if _, ok := t.structFields[id.Name]; ok { // struct layout used as a constructor
		return nil
	}
	err := galaerr.NewCodedSemanticError(
		galaerr.CodeForbiddenGoBuiltin,
		line, col,
		fmt.Sprintf("bare Go builtin %q is not part of GALA's surface", id.Name+"(...)"),
		suggestion,
	)
	if exactStart {
		// The callee is a single identifier token on one line, so its exact
		// end is the start column plus the identifier's rune length.
		err = err.WithSpan(col + len([]rune(id.Name)))
	}
	return err
}

// lowerZeroArgApply lowers `base()`, a call with no arguments of base, a type
// (typeName, with metadata typeMeta) whose Apply (methodMeta) takes none:
// `TypeName[T]{}.Apply()`, its type arguments taken from the slot the call
// fills when it does not write them. sl/sc is where the call is written. When
// the Apply is generic, the call is left to the generic method call path:
// call is nil, and next is the Apply selector to call there. When base is not
// a type, both are nil but next, which is base.
func (t *galaASTTransformer) lowerZeroArgApply(base ast.Expr, typeName string, typeMeta *transpiler.TypeMetadata, methodMeta *transpiler.MethodMetadata, sl, sc int) (call, next ast.Expr, err error) {
	baseExpr := base
	if idx, ok := base.(*ast.IndexExpr); ok {
		baseExpr = idx.X
	} else if idxList, ok := base.(*ast.IndexListExpr); ok {
		baseExpr = idxList.X
	}

	// The base must be a type, not a variable.
	if t.isTypeBaseExpr(base) {
		// Zero-argument Apply method: TypeName[T]{}.Apply()
		receiverType := base
		// A generic Apply has no Go method: the generic
		// method call lowerCallSuffix makes calls it when it knows it
		// as generic, and takes the slot.
		routesGeneric := genericApply(typeMeta) && t.callsGenericApply(&ast.CompositeLit{Type: baseExpr})
		// Downward inference: a sealed-variant zero-arg constructor
		// (e.g. `NoCmd()`) inside a context that expects the parent
		// sealed type (`Cmd[int]`) needs explicit type args injected
		// onto the variant — without them Go cannot pin the
		// vestigial type parameter from an empty composite literal.
		// Consume the top expected-type hint set by enclosing val
		// declarations / argument transforms (B1). It is the type
		// of the slot the constructor itself fills, its only
		// source: `None()` passed for `d Option[Drag]` in a
		// function returning `Option[int]` is `None[Drag]`.
		if pending := t.expectedArgTypes.peek(); pending != nil && !pending.IsNil() {
			if rewritten, ok := t.injectSealedVariantTypeArgs(base, pending); ok {
				receiverType = rewritten
				// As below, a generic Apply takes the
				// slot in the method call.
				if !routesGeneric {
					t.expectedArgTypes.consume()
				}
			} else if baseExpr == base && len(typeMeta.TypeParams) > 0 {
				// Any other companion takes them from the
				// slot as one called with arguments does:
				// `MkTag()` as a `Tagged[int]`.
				slotArgs := t.resultSlotTypeArgs(methodMeta.ReturnType, typeMeta.TypeParams, pending)
				if instantiated, missing := t.completeTypeArgs(base, typeMeta.TypeParams, nil, slotArgs); missing == nil {
					receiverType = instantiated
					// A generic Apply's own type
					// parameters take the slot too, in
					// the method call lowerCallSuffix makes.
					if !routesGeneric {
						t.expectedArgTypes.consume()
					}
				}
			}
		}
		// B6 fail-loud: if the slot hint did not resolve the
		// generic parameter, emitting an untyped `Variant{}`
		// would produce an obscure Go error far from the GALA
		// source. Surface as GALA-E0018 with a hint pointing at
		// the signals that resolve it (an annotated binding, the
		// slot it fills). Limited to sealed variants
		// of generic parents written without explicit type args
		// (`baseExpr == base`); explicit `Variant[T]()` shapes
		// fall through. Another generic companion is reported
		// the same way, without the E0018 code.
		if receiverType == base && baseExpr == base && len(typeMeta.TypeParams) > 0 {
			// The zero-arg call path derives typeName from
			// getBaseTypeName, which keeps the package selector for
			// dot-imported / std variants, but metadata is keyed by
			// the bare case name — so the qualifier is split off and
			// passed as the lookup scope (findSealedParentForVariant
			// also resolves import aliases against it). Comparing the
			// qualified `std.None` directly never matched, so this
			// guard used to miss `std.None()` and the transpiler
			// emitted an uninstantiated `std.None{}.Apply()` (invalid
			// Go) instead. The resolved parent is both the guard and
			// the hint's source for the annotation example, so it is
			// looked up once here rather than twice.
			if variant := t.sealedVariantOf(typeName); variant.parent != nil {
				return nil, nil, t.uninferredVariantError(variant, "()", nil, nil, sl, sc)
			}
			// Any other companion would be emitted as an
			// uninstantiated `MkTag{}` too.
			if _, viaAlias := t.lookupTypeAlias(typeName); !viaAlias {
				return nil, nil, t.uninferredTypeArgError(sl, sc,
					base, valueYields(methodMeta.ReturnType), typeMeta.TypeParams, nil, typeMeta.TypeParams)
			}
		}
		receiver := &ast.CompositeLit{Type: receiverType}
		if !routesGeneric {
			return &ast.CallExpr{
				Fun: &ast.SelectorExpr{
					X:   receiver,
					Sel: ast.NewIdent("Apply"),
				},
				Args: nil,
			}, nil, nil
		}
		// A generic Apply has no Go method: it is called
		// as `T{}.Apply()` written out is, by the
		// zero-argument generic method call lowerCallSuffix makes, which
		// binds its type parameters from the slot. Type
		// arguments written on a type that takes none are
		// the generic Apply's own (`Missing[int]()`).
		if _, typeArgs := splitCallFunTypeArgs(base); len(typeArgs) > 0 && len(typeMeta.TypeParams) == 0 {
			base = applySelector(&ast.CompositeLit{Type: baseExpr}, typeArgs)
		} else {
			base = applySelector(receiver, nil)
		}
	}
	return nil, base, nil
}

// applyCallSuffix lowers the call of base with the arguments of c, presents a
// call of a Go function with several results as one GALA value
// (liftGoResults), and puts its receiver, arguments and defaults in GALA's
// evaluation order (see call_order.go). GALA's own Println and Print are
// statements, not Go calls, and keep their plain form.
func (t *galaASTTransformer) applyCallSuffix(base ast.Expr, c callSrc) (ast.Expr, error) {
	lift := !t.isBuiltinPrint(base)
	frame := &callFrame{}
	t.callFrames = append(t.callFrames, frame)
	expr, err := t.lowerCallSuffix(base, c)
	t.callFrames = t.callFrames[:len(t.callFrames)-1]
	if err != nil || expr == nil {
		return expr, err
	}
	if err := t.checkInoutArgs(base, expr, c); err != nil {
		return nil, err
	}
	line, col := c.start()
	if lift {
		// The call is lifted before it is sequenced, while it is still
		// the call itself; sequencing then orders the raw call's values
		// inside the conversion (sequenceGoResults).
		lifted, err := t.liftGoResults(expr, c)
		if err != nil {
			return nil, err
		}
		if wrapper := asCall(lifted); lifted != expr && wrapper != nil {
			if res := t.goResults[wrapper]; res != nil {
				if err := t.sequenceGoResults(wrapper, res, base, frame, line, col); err != nil {
					return nil, err
				}
				return lifted, nil
			}
		}
	}
	return t.sequenceCall(expr, base, frame, line, col)
}

func (t *galaASTTransformer) lowerCallSuffix(base ast.Expr, c callSrc) (ast.Expr, error) {
	// Rewrite Println/Print to fmt.Println/fmt.Print (auto-imported)
	base = t.rewriteBuiltinPrintFuncs(base)

	// When making a function call with type arguments (e.g., Unfold[int, Tuple[int, int]](...)),
	// the type arguments need to be qualified with std. prefix if they are std types.
	// This is because at parse time we don't know if T[A, B] is a type instantiation or array access.
	base = t.qualifyTypeArgsInExpr(base)

	if !c.args.at.ok() {
		sl, sc := c.start()
		// Check for compiler intrinsic: StructMeta[T]()
		if isStructMetaIntrinsic(t.getBaseTypeName(base)) {
			return t.transformStructMetaConstruction(base, sl, sc)
		}
		// A function the package declares is called, never read as a
		// same-named type an import exports (`Void()` for `func Void()`), so
		// the paths below that read the callee as a type are skipped for it.
		ownFunc := t.namesOwnFunction(base)
		// Empty argument list - check for zero-argument Apply method
		typeName := t.getBaseTypeName(base)
		if typeName != "" && !ownFunc {
			// An alias declared further down is bound for the Apply paths
			// below, as tryTransformCompanionApplyOrStructCtor binds it.
			defer t.bindForwardAliases(typeName)()
			// Use unified resolution to find type metadata
			typeMeta := t.getTypeMeta(typeName)
			// An alias called with no arguments is called as the type it
			// names, as with arguments (aliasCompanionApplyCall): `MyCfg()`
			// for `type MyCfg Cfg` reaches Cfg's Apply. A call none of the
			// Apply paths takes is left as the alias.
			origBase, origTypeName := base, typeName
			var aliasTargetFun ast.Expr
			if typeMeta != nil {
				targetFun, targetName, targetMeta, ok, err := t.aliasApplyTarget(base, typeName, typeMeta, sl, sc)
				if err != nil {
					return nil, err
				}
				if ok {
					base, typeName, typeMeta, aliasTargetFun = targetFun, targetName, targetMeta, targetFun
				}
			}
			if typeMeta != nil {
				if methodMeta, hasApply := typeMeta.Methods["Apply"]; hasApply {
					// Check if Apply takes zero arguments (zero-arg Apply method like None[T]())
					if len(methodMeta.ParamTypes) == 0 {
						call, next, err := t.lowerZeroArgApply(base, typeName, typeMeta, methodMeta, sl, sc)
						if call != nil || err != nil {
							return call, err
						}
						base = next
					} else if parent := t.sealedVariantOf(typeName).parent; len(methodMeta.DefaultExprs) > 0 || parent != nil {
						// A sealed case with fields, or an Apply with
						// parameter defaults, called with no arguments goes
						// through the same path as a call with arguments:
						// defaults fill what they cover, and a required field
						// left out is reported.
						// The slot's type binds a generic case's type
						// parameters, as for a call with arguments.
						pending := t.expectedArgTypes.takeFor(c.post.owner)
						// A case's written type arguments settle its field
						// defaults, as collectFunctionCallContext has it for a
						// call with arguments.
						var settled map[string]bool
						if parent != nil && len(methodMeta.TypeParams) == 0 {
							settled = t.writtenCtorTypeParams(base, typeName, parent.TypeParams)
						}
						handled, expr, err := t.tryTransformCompanionApplyOrStructCtor(base, typeName, nil, argsSrc{}, pending,
							settled, sl, sc)
						if err != nil || handled {
							return expr, err
						}
					} else if len(methodMeta.ParamTypes) == 1 && t.injectedMetaParam(methodMeta.ParamTypes[0]) != noInjectedMeta {
						// An Apply that takes nothing but an auto-injected
						// metadata parameter (StructMeta[T] / ValueMeta[T]) is
						// called with no arguments of its own:
						// `Value[Array[int]]()`. Route it through the same
						// companion-Apply path as a call with arguments, which
						// injects the metadata; otherwise it would read as
						// constructing the empty struct.
						handled, expr, err := t.tryTransformCompanionApplyOrStructCtor(base, typeName, nil, argsSrc{}, nil,
							nil, sl, sc)
						if err != nil || handled {
							return expr, err
						}
					}
				}
			}
			// Unless an Apply path went on with a callee of its own (the
			// selector of a generic zero-argument Apply).
			if aliasTargetFun != nil && base == aliasTargetFun {
				base, typeName = origBase, origTypeName
			}
		}

		// Size()/ByteSize() sugar on Go primitives (string/slice/map). These are
		// zero-argument calls, so they must be intercepted here — the primary
		// dispatcher (transformCallWithArgsCtx) is only reached for calls that
		// carry an argument list. GALA collections keep their real Size() method
		// (tryTransformSizeSugar returns handled=false for non Go-primitive
		// receivers, so they fall through to the generic-method path below).
		if sel, ok := base.(*ast.SelectorExpr); ok &&
			(sel.Sel.Name == "Size" || sel.Sel.Name == "ByteSize") {
			if lowered, handled := t.tryTransformSizeSugar(sel); handled {
				return lowered, nil
			}
		}

		// A value whose type has an Apply is called as `v.Apply()` is (see
		// Section 1.5 of transformCallWithArgsCtx), unless that Apply takes
		// parameters and is no generic one: such a call is left as written,
		// as it was before Apply took every value call.
		bl, bc, _ := c.calleePos()
		if callee, ok := t.valueApplyCallee(base); ok && !takesArgs(t.calleeApplyType(base)) {
			addressed, err := t.addressedApplyCallee(callee, c, bl, bc)
			if err != nil {
				return nil, err
			}
			base = addressed
		}

		// Check for zero-argument generic method call (e.g., p.Swap())
		//
		// The resolved receiver type is hoisted so the unknown-method check at
		// the end of this branch can reuse it. Resolving it twice for the same
		// expression is not free: when manual inference cannot settle the type,
		// getExprTypeName falls through to the uncached inference pass, so the
		// expensive half would run again on the identical node.
		var zeroArgRecvType transpiler.Type = transpiler.NilType{}
		zeroArgLookupBase := ""
		if sel, ok := base.(*ast.SelectorExpr); ok {
			// Same normalization the call dispatcher uses — resolve the
			// receiver to its canonical form and derive the pointer-stripped
			// registry key — rather than repeating it inline.
			zeroArgRecvType, zeroArgLookupBase = t.resolveReceiverTypeAndLookupKey(sel.X, sel.Sel.Name)
			// A struct field whose type has an Apply is called through it.
			if callee, ok := t.fieldApplyCallee(base, zeroArgRecvType, zeroArgLookupBase, sel.Sel.Name); ok && !t.isImportIdent(sel.X) && !takesArgs(t.fieldApplyType(zeroArgRecvType, zeroArgLookupBase, sel.Sel.Name)) {
				addressed, err := t.addressedApplyCallee(callee, c, bl, bc)
				if err != nil {
					return nil, err
				}
				base = addressed
				zeroArgRecvType, zeroArgLookupBase = t.resolveReceiverTypeAndLookupKey(sel, "Apply")
			}
		} else if inner, typeArgs := splitCallFunTypeArgs(base); len(typeArgs) > 0 {
			// So is one given type arguments for its generic Apply.
			if sel, ok := inner.(*ast.SelectorExpr); ok && !t.isImportIdent(sel.X) {
				recvType, lookupBaseName := t.resolveReceiverTypeAndLookupKey(sel.X, sel.Sel.Name)
				// A generic Apply lowers to a free function, which addresses
				// its receiver itself (loweredMethodReceiver); the receiver
				// checks still apply (addressedApplyCallee).
				if callee, ok := t.fieldApplyCallee(base, recvType, lookupBaseName, sel.Sel.Name); ok {
					checked, err := t.addressedApplyCallee(callee, c, bl, bc)
					if err != nil {
						return nil, err
					}
					base = checked
				}
			}
		}
		// A generic method takes the same rewrite to a standalone function,
		// TypeName_Method[...](receiver), as a call with arguments: its
		// defaults, written type arguments and slot type included.
		if receiver, method, typeArgs := t.splitCallTarget(base); receiver != nil {
			recvType, lookupBaseName := zeroArgRecvType, zeroArgLookupBase
			if len(typeArgs) > 0 {
				recvType, lookupBaseName = t.resolveReceiverTypeAndLookupKey(receiver, method)
			}
			// Before the generic and default-filling paths below return, and
			// for `recv.m[T]()` as much as `recv.m()`.
			if err := t.checkMethodVisibility(receiver, method, lookupBaseName, c); err != nil {
				return nil, err
			}
			if err := t.checkTypeParamMethod(recvType, method, c); err != nil {
				return nil, err
			}
			if err := t.checkMethodEqualReentry(c, recvType, lookupBaseName, method); err != nil {
				return nil, err
			}
			// splitCallTarget reads an index (`obj.handlers[0]()`) as type
			// arguments too, so only a generic method is rewritten.
			if t.isGenericMethodWithImports(lookupBaseName, recvType.GetPackage(), method) {
				// Taken before the defaults are lowered, as a call with
				// arguments takes it, so no default sees it.
				pending := t.expectedArgTypes.takeFor(c.post.owner)
				handled, expr, err := t.tryTransformGenericMethodAsFunction(c, receiver, method, typeArgs, recvType, lookupBaseName, pending)
				if err != nil || handled {
					return expr, err
				}
			}
		}

		// Zero-argument call — check if function has default params that need injection
		if funcName := t.extractFuncName(base); funcName != "" {
			funcMeta := t.getFunction(funcName)
			if funcMeta != nil && ownFunc {
				t.noteReentryCall(c, t.reentryKey(funcMeta.Name, ""))
			}
			if funcMeta != nil {
				if err := funcParamList(funcMeta.Name, funcMeta).checkPositional(0, sl, sc); err != nil {
					return nil, err
				}
			}
			if funcMeta != nil && len(funcMeta.DefaultExprs) > 0 && len(funcMeta.ParamTypes) > 0 {
				// A result-only type parameter comes from the slot, as for
				// any call (`parse()` for `parse[T any](s string = "")`).
				// The slot type is the call's, taken before its defaults are
				// lowered so none of them sees it.
				pending := t.expectedArgTypes.takeFor(c.post.owner)
				// Every argument is a default, so the type parameters the
				// defaults spell are bound by the call's explicit type
				// arguments (`describe[int]()`) and, for the rest, by the
				// slot (`val p Option[int] = pick()`).
				typeSubst := maps.Clone(t.resultSlotTypeArgs(funcMeta.ReturnType, funcMeta.TypeParams, pending))
				writtenArgs := t.extractFuncCallTypeArgs(base)
				if explicit := explicitTypeArgSubst(funcMeta.TypeParams, writtenArgs); explicit != nil {
					if typeSubst == nil {
						typeSubst = explicit
					} else {
						maps.Copy(typeSubst, explicit)
					}
				}
				filled, err := t.fillDefaultArgs(nil, funcMeta, typeSubst, writtenTypeParamSet(funcMeta.TypeParams, len(writtenArgs)), sl, sc)
				if err != nil {
					return nil, err
				}
				fun, err := t.injectFuncPhantomTypeArgs(base, funcMeta, filled, false, pending,
					sl, sc)
				if err != nil {
					return nil, err
				}
				return &ast.CallExpr{Fun: fun, Args: filled}, nil
			}
		}

		// Zero-argument method call — the same injection for a method whose
		// parameters all have defaults (`box.Scale()`). The argument-carrying
		// dispatcher fills defaults for under-filled calls, but a call with no
		// argument list never reaches it.
		if sel, ok := base.(*ast.SelectorExpr); ok && zeroArgLookupBase != "" {
			if typeMeta := t.getTypeMeta(zeroArgLookupBase); typeMeta != nil {
				methodMeta := typeMeta.Methods[sel.Sel.Name]
				if methodMeta != nil && !methodMeta.GoDeclared {
					if err := methodParamList(methodMeta.Name, methodMeta).checkPositional(0, sl, sc); err != nil {
						return nil, err
					}
				}
				if methodMeta != nil && len(methodMeta.DefaultExprs) > 0 && len(methodMeta.ParamTypes) > 0 {
					// The call takes no type from its slot; its defaults
					// do not either.
					t.expectedArgTypes.takeFor(c.post.owner)
					filled, err := t.fillDefaultArgsMethod(sel.X, nil, methodMeta, zeroArgRecvType, nil, sl, sc)
					if err != nil {
						return nil, err
					}
					return &ast.CallExpr{Fun: base, Args: filled}, nil
				}
			}
		}

		// A GALA struct constructed as `Foo()`, of either form. A bare `Foo()`
		// call lowers to a Go type conversion `Foo(...)`, which requires
		// exactly one argument ("missing argument in conversion to Foo"), so
		// emit a composite literal instead: `Foo{}` for a zero-field struct,
		// and for one with fields the literal a construction with arguments
		// builds, every field taking its default. Zero-field sealed variants
		// carry a zero-arg Apply method and are already handled above.
		//
		// structFields also holds a sealed parent, whose literal would be a
		// value of none of its cases; calling it is GALA-E0043.
		if typeName != "" && !ownFunc {
			resolved := t.resolveStructTypeName(typeName)
			meta := t.getTypeMeta(resolved)
			fields, ok := t.structFields[resolved]
			if ok && meta != nil && meta.IsSealed && t.isTypeBaseExpr(base) {
				return nil, t.typeAsConstructorErrorAt(base, meta, c)
			}
			if ok && t.isTypeBaseExpr(base) && (len(fields) == 0 || meta != nil) {
				// A generic struct's type arguments come from the slot the
				// construction fills, as for one with arguments: no field
				// can bind them (`func p() Phantom[int] = Phantom()`).
				line, col := sl, sc
				// No field is supplied here, so this rejects another
				// package's shorthand struct with a private field.
				if err := t.checkPrivateFieldCtor(base, meta, fields, func(int, string) bool { return false }, c); err != nil {
					return nil, err
				}
				typed, err := t.structLiteralType(base, typeName, resolved, t.expectedArgTypes.peek(), line, col,
					func([]string, map[string]transpiler.Type, map[string]transpiler.Type) {})
				if err != nil {
					return nil, err
				}
				if typed != base {
					t.expectedArgTypes.consume()
					base = typed
				}
				if len(fields) == 0 {
					return &ast.CompositeLit{Type: base}, nil
				}
				// structLiteralType spells every type argument in the Go
				// literal, written, the alias's or the slot's: each settles
				// a placeholder default's result.
				settled := withSettled(nil, meta.TypeParams)
				// A struct called with no arguments is a real construction
				// meaning "all defaults". It has to be handled here with the
				// other zero-argument forms: `Cfg()` carries no argument
				// list, so it never reaches the positional dispatcher.
				//
				// Routing it through the same helper as every other
				// construction is what makes a struct with a required field
				// report that field by name, instead of falling through to Go
				// and coming back as "missing argument in conversion to Cfg" —
				// a message about a conversion the author never wrote.
				elts, derr := t.fillOmittedStructFields(
					typeName, resolved, fields,
					func(int, string) bool { return false },
					t.structTypeArgSubst(base, resolved), settled,
					line, col, true, nil)
				if derr != nil {
					return nil, derr
				}
				return &ast.CompositeLit{Type: base, Elts: elts}, nil
			}
		}
		// A Go struct constructed as `T()`: one an imported Go package
		// declares, or one of the package's own hand-written .go files. The
		// call form is sugar for the Go literal, as it is with named
		// arguments, so this is `T{}` rather than a zero-operand conversion.
		if td := t.goStructTypeData(base); td != nil && t.spellsTypeName(base) {
			line, col := sl, sc
			if err := goStructTypeArgsError(base, td, line, col); err != nil {
				return nil, err
			}
			return &ast.CompositeLit{Type: base}, nil
		}
		// Zero-argument bare builtin (e.g. `recover()`) is forbidden too. Point
		// the diagnostic at the callee identifier (the primary expr) so the
		// caret underlines the builtin name, not the empty argument list.
		bl, bc, exact := c.calleePos()
		if err := t.checkForbiddenGoBuiltinCall(base, bl, bc, exact); err != nil {
			return nil, err
		}
		if err := t.checkValueCalledAsFunction(base, c); err != nil {
			return nil, err
		}
		// Last stop for a zero-argument call: if the receiver's GALA type is
		// known and declares no such method, say so here rather than emitting
		// it and letting `go build` describe the generated expression.
		if err := t.checkUnknownMethodZeroArg(base, c, zeroArgRecvType, zeroArgLookupBase); err != nil {
			return nil, err
		}
		base, err := t.instantiateNullaryGenericCall(base, sl, sc)
		if err != nil {
			return nil, err
		}
		return &ast.CallExpr{Fun: base, Args: nil}, nil
	}

	call, err := t.transformCallWithArgsCtx(base, c)
	if err != nil {
		return nil, err
	}
	if err := t.checkConstConversion(call, c); err != nil {
		return nil, err
	}
	return call, nil
}

// resolveReceiverTypeAndLookupKey normalizes the inferred type of a call
// receiver into its canonical form (preserving generic type parameters when
// present) and returns both the resolved Type and the pointer-stripped base
// name used as a lookup key in t.genericMethods. method is the member the call
// selects, which decides how far an alias-typed receiver is resolved. When the
// receiver is nil (package-qualified call) the returned type is NilType and
// the key is "".
// Extracted from transformCallWithArgsCtx as part of A1.
func (t *galaASTTransformer) resolveReceiverTypeAndLookupKey(receiver ast.Expr, method string) (transpiler.Type, string) {
	recvType := t.getExprTypeName(receiver)
	// Normalize through a pointer receiver (`*Array[Row]`): getType never
	// resolves a `*`-prefixed name, so the pointee is qualified and re-wrapped.
	ptr, isPtr := recvType.(transpiler.PointerType)
	if isPtr {
		recvType = ptr.Elem
	}
	recvType = t.methodReceiverType(recvType, method)
	if gen, ok := recvType.(transpiler.GenericType); ok {
		if qBase := t.lookupTypeName(gen.Base.String()); !qBase.IsNil() {
			recvType = transpiler.GenericType{Base: qBase, Params: gen.Params}
		}
	} else if qName := t.lookupTypeName(recvType.BaseName()); !qName.IsNil() {
		recvType = qName
	}
	if isPtr {
		recvType = transpiler.PointerType{Elem: recvType, NonNull: ptr.NonNull}
	}
	// Strip pointer prefix for genericMethods lookup since methods are
	// registered under the base type name without the pointer marker.
	return recvType, strings.TrimPrefix(recvType.BaseName(), "*")
}

// methodReceiverType resolves the type of a receiver selecting method. A
// receiver typed by an alias has the methods of the type the alias names
// (`type Checked Try[Email]` has GetOrElse) as well as those declared on the
// alias itself (`func (c Coord) Sum()`), so the alias chain is followed until
// a type that declares method, or to its end.
func (t *galaASTTransformer) methodReceiverType(recv transpiler.Type, method string) transpiler.Type {
	if ptr, ok := recv.(transpiler.PointerType); ok {
		return transpiler.PointerType{Elem: t.methodReceiverType(ptr.Elem, method), NonNull: ptr.NonNull}
	}
	// A value of a type parameter has the methods of its constraint, with
	// the constraint's type arguments (`C Iterable[T, C]`): its Tail()
	// returns a C.
	if c, ok := t.typeParamConstraint(recv); ok {
		recv = c
	}
	return t.walkAliasChain(recv, func(typ transpiler.Type) bool {
		return t.typeHasMethod(typ.BaseName(), method)
	})
}

// splitCallTarget classifies a call expression `fun` as either:
//   - a package-qualified function call (returns receiver=nil, method="", typeArgs=nil)
//   - a method call (returns the receiver expression, the method name, and any
//     explicit type arguments from an IndexExpr/IndexListExpr wrapper)
//
// Extracted from transformCallWithArgsCtx as part of A1. A receiver whose
// first identifier is a known package (imported or std) is always treated as
// a package-qualified function call, never a method call.
func (t *galaASTTransformer) splitCallTarget(fun ast.Expr) (receiver ast.Expr, method string, typeArgs []ast.Expr) {
	isPkgHead := func(x ast.Expr) bool {
		id, ok := x.(*ast.Ident)
		return ok && (t.importManager.IsPackage(id.Name) || id.Name == registry.StdPackageName)
	}

	switch f := fun.(type) {
	case *ast.SelectorExpr:
		if isPkgHead(f.X) {
			return nil, "", nil
		}
		return f.X, f.Sel.Name, nil
	case *ast.IndexExpr:
		sel, ok := f.X.(*ast.SelectorExpr)
		if !ok || isPkgHead(sel.X) {
			return nil, "", nil
		}
		return sel.X, sel.Sel.Name, []ast.Expr{t.qualifyTypeExpr(f.Index)}
	case *ast.IndexListExpr:
		sel, ok := f.X.(*ast.SelectorExpr)
		if !ok || isPkgHead(sel.X) {
			return nil, "", nil
		}
		return sel.X, sel.Sel.Name, t.qualifyTypeExprs(f.Indices)
	}
	return nil, "", nil
}

// tryTransformGenericMethodAsFunction handles Section 3 of the call dispatcher:
// when a receiver method has explicit or inferred type parameters, rewrite the
// call site as `TypeName_Method[typeArgs](receiver, args...)` so Go's type
// inference can handle it cleanly. Returns:
//
//	handled=false — the section decided it does not apply (e.g., the
//	                receiver is actually a package identifier). The caller
//	                should continue to Section 4.
//	handled=true  — the section produced an output expression; the caller
//	                must return `expr` verbatim.
//
// c is the call; a diagnostic about it points at its argument list, or the
// `()` of a call with none (callSrc.anchor).
// pendingExpected is the type of the slot the call fills, when it is the
// value that fills one (see consumesSlotType).
//
// Extracted from transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) tryTransformGenericMethodAsFunction(
	c callSrc,
	receiver ast.Expr,
	method string,
	typeArgs []ast.Expr,
	recvType transpiler.Type,
	lookupBaseName string,
	pendingExpected transpiler.Type,
) (handled bool, result ast.Expr, err error) {
	// Skip if the "receiver" is actually a package identifier — that is a
	// package-qualified function call and belongs to a later section.
	if id, ok := receiver.(*ast.Ident); ok && t.importManager.IsPackage(id.Name) {
		return false, nil, nil
	}

	// Look up method metadata for parameter types using unified resolution.
	typeMeta, resolvedName := t.getTypeMetaResolved(lookupBaseName)
	var methodMeta *transpiler.MethodMetadata
	if typeMeta != nil {
		typeMeta = withReceiverTypeParams(typeMeta, typeMeta.Methods[method])
		methodMeta = t.hiddenSignatureMethod(typeMeta, typeMeta.Methods[method])
		// Update lookupBaseName to the resolved name for later use.
		lookupBaseName = resolvedName
	}

	// Build type argument substitution map: receiver type params + method type params.
	typeSubst := make(typeSubstMap)
	// Parallel ImportPath-preserving substitution for the receiver type params.
	// The string form above drops ImportPath (via String()->ParseType), which is
	// fatal when a foreign type's package name collides with the current package
	// (io/fs vs GALA's own `fs`): the lambda param would emit a bare, colliding
	// name. Carrying the receiver's actual arg Types keeps the qualifier.
	var recvTypeArgTypes []transpiler.Type
	if methodMeta != nil && typeMeta != nil {
		recvTypeArgTypes = t.getReceiverTypeArgTypes(recvType)
		for i, tp := range typeMeta.TypeParams {
			if i < len(recvTypeArgTypes) {
				typeSubst[tp] = recvTypeArgTypes[i]
			}
		}
		// The written type arguments, `[float64]` before the call.
		typeArgsAt := func() srcNode {
			if prev, ok := c.prev(); ok {
				return prev.at()
			}
			return c.anchor()
		}
		if err := t.checkMethodTypeArgsMatchReceiver(typeArgsAt, method, typeArgs, len(typeArgs), methodMeta, typeMeta, recvType); err != nil {
			return true, nil, err
		}
		for i, tp := range methodMeta.TypeParams {
			if i < len(typeArgs) {
				typeSubst[tp] = transpiler.ParseType(t.exprToTypeString(typeArgs[i]))
			}
			// Don't default to "any" — will try to infer from non-lambda args below.
		}
	}
	// The method's type parameters the call writes type arguments for: Go
	// takes those as written (see methodSettledResult).
	var writtenTPs map[string]bool
	if methodMeta != nil {
		writtenTPs = writtenTypeParamSet(methodMeta.TypeParams, len(typeArgs))
	}

	// Drive method-level type-param inference from the call's expected return
	// type (the immediately-enclosing typed slot — e.g. a named arg of a
	// surrounding constructor or a typed val initializer). When the lambda
	// body's own return type cannot be inferred locally — e.g. the body is a
	// method call on a Go universe type like `error`, whose `Error()` is not
	// resolvable through goTypeInfo — the lambda emits an `any` return,
	// unification leaves U=any, and the method's result type erases to
	// Option[any] / Try[any]. Unifying the method's declared return shape
	// (with receiver substitutions applied) against the call-site expected
	// type binds U directly from the surrounding context, making the lambda
	// see a concrete expected return type and emit `func(T) U` with the
	// correct U.
	//
	// A receiver type argument spelled like one of the method's own type
	// parameters (`U` of an enclosing `Box[U]`) reads, once substituted, as
	// that parameter. Where one does (recvRespelled), the result and each
	// argument are unified with the method's type parameters renamed apart
	// (renameTypeParamsApart) and the bindings map back (fromApart), so the
	// caller's `U` binds none of them.
	recvRespelled := methodMeta != nil && slices.ContainsFunc(recvTypeArgTypes, func(arg transpiler.Type) bool {
		return typeMentionsTypeParam(arg, methodMeta.TypeParams)
	})
	var apartRename typeSubstMap
	var apartNames []string
	if recvRespelled {
		apartRename, _, apartNames = renameTypeParamsApart(methodMeta.TypeParams, nil)
	}
	// A binding that still names a renamed parameter (an argument typed by
	// its renamed slot) binds nothing.
	fromApart := func(renamed, into map[string]transpiler.Type) {
		names := make([]string, len(methodMeta.TypeParams))
		for k := range names {
			names[k] = calleeTypeParamPrefix + itoaInt(k)
		}
		for k, tp := range methodMeta.TypeParams {
			if typ, ok := renamed[names[k]]; ok && !typeMentionsTypeParam(typ, names) {
				into[tp] = typ
			}
		}
	}
	// recvArgsOwn is recvTypeArgTypes with the method's type parameter
	// names they spell renamed apart: a parameter read with them names the
	// method's own type parameters only where the method does (`func(U) T`
	// of a `Box[U]` reads `func(U) __mtpcr0`, not `func(U) U`). It is for
	// reading a parameter's shape (the lambda probes below), never for
	// lowering against.
	recvArgsOwn := recvTypeArgTypes
	if recvRespelled {
		callerRename := make(typeSubstMap, len(methodMeta.TypeParams))
		for k, tp := range methodMeta.TypeParams {
			callerRename[tp] = transpiler.NamedType{Name: calleeTypeParamPrefix + "r" + itoaInt(k)}
		}
		recvArgsOwn = make([]transpiler.Type, len(recvTypeArgTypes))
		for k, arg := range recvTypeArgTypes {
			recvArgsOwn[k] = t.substituteInType(arg, callerRename)
		}
	}

	// A non-lambda argument of a known type binds its type parameters before
	// the slot does (FoldLeft's U is the type of its zero value, `Circle`, in
	// a `Shape` slot), since Go infers them from it too; an untyped constant
	// takes the slot's (`0` in an `int64` slot). The slot's bindings are
	// therefore kept apart (fromSlot) and only fill what the arguments leave.
	var fromSlot map[string]transpiler.Type
	// slotGiven names those the slot gives a binding, `any` included, which
	// determines a lambda parameter as a written type does.
	var slotGiven map[string]transpiler.Type
	slotTyped := map[string]bool{} // bound from the slot over an untyped constant argument
	slotConst := map[string]transpiler.Type{} // the widest default type the constants a slotTyped parameter takes give it
	if methodMeta != nil && typeMeta != nil && len(methodMeta.TypeParams) > 0 && !transpiler.IsUnusableOrAny(pendingExpected) {
		// The slot binds only what it can name: no type parameter left
		// unbound by another callee, no masked part (resultSlotTypeArgs).
		if recvRespelled {
			renamedReturn := t.substituteConcreteTypes(t.substituteInType(methodMeta.ReturnType, apartRename), typeMeta.TypeParams, recvTypeArgTypes)
			fromSlot = make(map[string]transpiler.Type)
			fromApart(t.resultSlotTypeArgs(renamedReturn, apartNames, pendingExpected), fromSlot)
		} else {
			substitutedReturn := t.substituteConcreteTypes(methodMeta.ReturnType, typeMeta.TypeParams, recvTypeArgTypes)
			fromSlot = t.resultSlotTypeArgs(substitutedReturn, methodMeta.TypeParams, pendingExpected)
		}
		slotGiven = maps.Clone(fromSlot)
		maps.DeleteFunc(fromSlot, func(tp string, inferred transpiler.Type) bool {
			_, written := typeSubst[tp]
			return written || inferred.IsAny()
		})
	}

	// The arguments in parameter order: named ones moved to their parameter,
	// and a nil slot for each parameter left to its default.
	slots, err := bindMethodArguments(c, method, methodMeta)
	if err != nil {
		return true, nil, err
	}

	// The type of the method's parameter pi with its own type parameters
	// renamed (renameTypeParamsApart) and the receiver's type arguments in.
	paramApart := func(pi int, rename typeSubstMap) transpiler.Type {
		return t.substituteConcreteTypes(t.substituteInType(methodMeta.ParamTypes[pi], rename), typeMeta.TypeParams, recvTypeArgTypes)
	}
	// ownParam is the method's parameter pi with the receiver's type
	// arguments in, naming the method's own type parameters as ownNames:
	// where the receiver respells them, renamed apart (paramApart), so the
	// caller's `U` is none of them.
	ownParam := func(pi int) transpiler.Type {
		if recvRespelled {
			return paramApart(pi, apartRename)
		}
		return t.substituteConcreteTypes(methodMeta.ParamTypes[pi], typeMeta.TypeParams, recvTypeArgTypes)
	}
	var ownNames []string
	if methodMeta != nil {
		ownNames = methodMeta.TypeParams
		if recvRespelled {
			ownNames = apartNames
		}
	}
	// ownBound is subst, a binding of the method's type parameters, for
	// ownNames.
	ownBound := func(subst typeSubstMap) typeSubstMap {
		if !recvRespelled {
			return subst
		}
		_, bound, _ := renameTypeParamsApart(methodMeta.TypeParams, subst)
		return bound
	}
	// unifyParam unifies argType with the method's parameter pi, binding
	// into the method's type parameters.
	unifyParam := func(pi int, argType transpiler.Type, into map[string]transpiler.Type) {
		if !recvRespelled {
			t.unifyGoParam(ownParam(pi), argType, ownNames, into)
			return
		}
		renamed := make(map[string]transpiler.Type)
		t.unifyGoParam(ownParam(pi), argType, ownNames, renamed)
		fromApart(renamed, into)
	}

	// Try to infer unresolved method type params from non-lambda arguments.
	// This enables FoldLeft(0, (acc, x) => acc + x) to infer U=int from the zero value 0.
	//
	// A pointer that may be nil is no type argument of a type parameter whose
	// constraint needs a Ptr receiver: each argument's bindings are checked
	// where it is lowered, and the bindings the lambdas and the slot make
	// once all are lowered.
	var methodOwner typeParamOwner
	hasPtrConstrained := false
	if methodMeta != nil && typeMeta != nil {
		methodOwner = methodTypeParamOwner(method, methodMeta)
		hasPtrConstrained = len(typeArgs) < len(methodMeta.TypeParams) && t.hasPtrConstraint(methodOwner)
	}
	checkPtrArg := func(i int, expr ast.Expr, at srcNode, spread bool) error {
		if !hasPtrConstrained {
			return nil
		}
		pi := methodParamIndex(methodMeta, i)
		if pi < 0 {
			return nil
		}
		argType := t.getExprTypeName(expr)
		if arr, isArr := argType.(transpiler.ArrayType); spread && isArr {
			argType = arr.Elem
		}
		if transpiler.IsUnusableOrAny(argType) {
			return nil
		}
		bound := make(map[string]transpiler.Type)
		unifyParam(pi, argType, bound)
		return t.checkPtrBoundTypeArgs(methodOwner, len(typeArgs), bound, argSource(at, argType), at)
	}
	// The arguments that refer to a generic function, checked once the
	// method's type arguments are known.
	type funcRefArg struct {
		i    int
		expr ast.Expr
		at   srcNode
	}
	var funcRefs []funcRefArg
	// The arguments that are a generic function reference the pre-pass
	// leaves bare, typed once the other arguments bound the method's type
	// parameters (#1768).
	var bareFuncRefs []int
	preTransformed := make(map[int]ast.Expr)
	// Where each untyped constant argument the pre-pass lowered, bare or
	// as a by-name thunk, is written: checked against its parameter once
	// the type arguments are known (checkConstSlot).
	type preConstArg struct {
		i  int
		at srcNode
	}
	var preConsts []preConstArg
	// The by-name arguments only their slot's result can type, lowered once
	// the others bound what they can (see below).
	deferred := make(map[int]bool)
	// The type parameters only an untyped constant argument binds, to its
	// default type: a lambda argument may need another (see
	// lowerLambdaOverWeakConst).
	weakConst := make(map[string]transpiler.Type)
	// funcRefSlot gives the parameter pi a generic function reference
	// fills, with the receiver's type arguments and bindings in, and the
	// names no type argument of the reference may name: the method's type
	// parameters bindings leave unbound, as the slot spells them, and the
	// receiver's own where its type arguments are not all known. Only the
	// method's own bindings go in: the receiver's are in already, and may
	// name the caller's type parameters (`T` is `U` in `P[U, int]`, whose
	// own `U` is int). Where the receiver respells the method's type
	// parameters (recvRespelled), they are renamed apart, so the caller's
	// `B` is not taken for the method's.
	funcRefSlot := func(pi int, bindings typeSubstMap) (transpiler.Type, []string) {
		var slot transpiler.Type
		var foreign []string
		if recvRespelled {
			rename, bound, unbound := renameTypeParamsApart(methodMeta.TypeParams, bindings)
			slot, foreign = t.substituteTranspilerTypeParams(paramApart(pi, rename), bound), unbound
		} else {
			own := make(typeSubstMap, len(methodMeta.TypeParams))
			for _, tp := range methodMeta.TypeParams {
				if typ, ok := bindings[tp]; ok {
					own[tp] = typ
				}
			}
			slot = t.substituteInType(t.substituteConcreteTypes(methodMeta.ParamTypes[pi], typeMeta.TypeParams, recvTypeArgTypes), own)
			foreign = unboundTypeParams(methodMeta.TypeParams, bindings)
		}
		if len(recvTypeArgTypes) < len(typeMeta.TypeParams) {
			foreign = append(foreign, typeMeta.TypeParams...)
		}
		return slot, foreign
	}
	// commitFuncRefBindings adds to typeSubst the method's type parameters
	// that the instance instFT of a function reference filling slot (from
	// funcRefSlot) binds and nothing bound before.
	commitFuncRefBindings := func(slot transpiler.Type, instFT transpiler.FuncType) {
		bound := make(map[string]transpiler.Type)
		if recvRespelled {
			renamed := make(map[string]transpiler.Type)
			t.unifyForInference(slot, instFT, apartNames, renamed)
			fromApart(renamed, bound)
		} else {
			t.unifyForInference(slot, instFT, methodMeta.TypeParams, bound)
		}
		for _, mtp := range methodMeta.TypeParams {
			if v, ok := bound[mtp]; ok && v != nil && !v.IsNil() {
				if _, alreadySet := typeSubst[mtp]; !alreadySet {
					typeSubst[mtp] = v
				}
			}
		}
	}
	// enclosingFuncRef is instantiateFuncRef where the method's type
	// parameters slot names are the enclosing declaration's of that name: a
	// type argument naming one stands as it, so `zeroOf[U]` fills `Make[U
	// any](f func() U)` inside `outer[U any]`. The reference's own type
	// parameters are renamed apart there, so a shared name equates nothing
	// (`pairUp[B, A]` filling `Call[A any, B any]`'s `func(B, A) string`).
	// Never where the receiver respells the method's, whose names in slot
	// are not the method's.
	enclosingFuncRef := func(id *ast.Ident, slot transpiler.Type) (ast.Expr, transpiler.FuncType, bool) {
		if recvRespelled {
			return nil, transpiler.FuncType{}, false
		}
		var foreign []string
		if len(recvTypeArgTypes) < len(typeMeta.TypeParams) {
			foreign = typeMeta.TypeParams
		}
		return t.instantiateFuncRef(id, slot, foreign)
	}
	// isLambdaArg reports whether v is a lambda (an argument or an
	// expression) or a partial application: its type is the slot's.
	isLambdaArg := func(v argValue) bool {
		return v.lambda.ok() || t.lambdaIn(v.expr).ok() || t.barePartial(v.expr).ok()
	}
	if methodMeta != nil && typeMeta != nil && len(methodMeta.TypeParams) > 0 && len(typeArgs) < len(methodMeta.TypeParams) {
		for i, arg := range slots {
			pi := methodParamIndex(methodMeta, i)
			if pi < 0 {
				break
			}
			if !arg.ok() {
				continue
			}
			v, extractErr := t.argContent(arg)
			if extractErr != nil {
				continue
			}
			// Skip lambda/partial args — can't infer types from them.
			// Also skip placeholder-lambda expressions (L4): they contain `_`
			// identifiers that only make sense once rewritten as a lambda,
			// which happens later in transformArgument.
			if isLambdaArg(v) || countPlaceholders(v.expr) > 0 {
				continue
			}
			substitutedParamType := t.substituteConcreteTypes(methodMeta.ParamTypes[pi], typeMeta.TypeParams, recvTypeArgTypes)
			var expr ast.Expr
			var txErr error
			// The slot a method value is lowered against, with the
			// method's own unbound type parameters renamed apart, and
			// those names: the value's type binds them (see below).
			var renamedSlot transpiler.Type
			var renamedParams []string
			byNameType, sendable := transpiler.UnwrapSendable(substitutedParamType)
			if !v.spread && t.isGenericMethodValue(v.expr) {
				// A method value of a method with type parameters of its
				// own takes them from the parameter it fills (`b.Pair` in
				// `xs.Map(b.Pair)`), as transformArgument gives it; this
				// method's own still unbound give it nothing. They are
				// renamed apart before the receiver's type arguments go
				// in: in `func f[U any](xs List[U])`, `xs.Map`'s slot is
				// `func(U) __mtpc0`, not `func(U) U`, and apart from the receiver's own
				// placeholders (calleeTypeParamPrefix). The bound ones take
				// their types after, so neither substitution rewrites
				// the other's.
				rename, bound, unbound := renameTypeParamsApart(methodMeta.TypeParams, typeSubst)
				param := t.substituteTranspilerTypeParams(paramApart(pi, rename), bound)
				expr, txErr = withCalleeTypeParams(t, unbound, func() (ast.Expr, error) {
					return t.transformArgument(v.expr, slot{typ: param, open: true}, false)
				})
				// A member named like such a method that is none (a field
				// `Map`), or one that fails to lower here, is lowered as
				// any other argument below, never adapted to a slot
				// naming the renamed placeholders.
				if txErr == nil && !t.mentionsUnboundTypeParam(t.getExprTypeName(expr)) {
					renamedSlot, renamedParams = param, unbound
				}
				// A closure over its receiver crossing a Sendable boundary
				// is checked as a lambda there is, however it is lowered.
				if sendable {
					if err := t.enforceBoundaryCaptures(substitutedParamType, v); err != nil {
						return true, nil, err
					}
				}
			}
			switch ft := t.resolveTranspilerTypeAsFuncType(byNameType); {
			case renamedSlot != nil:
				// Lowered as a method value above.
			case !v.spread && ft != nil && len(ft.Params) == 0 && !t.namesNullaryGenericFunc(v.expr):
				// Lift a by-name argument (`func() U`) to its thunk, as
				// transformArgument does for a generic function; the
				// thunk's result type (the expression's own type while U
				// is unbound) then binds U below. A thunk crossing a
				// Sendable boundary is checked as a lambda there is (a
				// lambda or partial function never reaches here, so a
				// function literal is the lifted thunk). A generic
				// function of no parameters is a thunk already, passed
				// as it is (below). One that fails to lower against the
				// slot is lowered as it was before by-name lifting here.
				// A binding only constants made so far stays open for an
				// expression with a type of its own: it replaces or widens
				// the binding, as a bare argument's does (`b.Both(5,
				// x64)`). One whose type comes from the slot (`None()`)
				// is lowered against the binding, as before.
				// Where the receiver respells the method's type parameters,
				// the slot is spelled with them renamed apart, those still
				// unbound left as the renamed names (byNameUnbound), so
				// the caller's `U` is not taken for the method's.
				recvSubstituted := byNameType
				slotOver, weakNames := recvSubstituted, slices.Collect(maps.Keys(weakConst))
				if recvRespelled {
					slotOver, _ = transpiler.UnwrapSendable(paramApart(pi, apartRename))
					weakNames = weakNames[:0]
					for k, tp := range methodMeta.TypeParams {
						if _, weak := weakConst[tp]; weak {
							weakNames = append(weakNames, apartNames[k])
						}
					}
				}
				// The slot with b's bindings in, and the method's type
				// parameters b leaves unbound as they are spelled there.
				byNameSlot := func(b typeSubstMap) (transpiler.Type, []string) {
					if !recvRespelled {
						return t.substituteTranspilerTypeParams(slotOver, b), nil
					}
					_, bound, unbound := renameTypeParamsApart(methodMeta.TypeParams, b)
					return t.substituteTranspilerTypeParams(slotOver, bound), unbound
				}
				bindings := typeSubst
				if len(weakConst) > 0 && typeMentionsTypeParam(slotOver, weakNames) {
					if weakSlot, _ := byNameSlot(typeSubst); t.hasOwnByNameType(v.expr, weakSlot) {
						bindings = withoutKeys(typeSubst, weakConst)
					}
				}
				var byNameUnbound []string
				byNameType, byNameUnbound = byNameSlot(bindings)
				open := typeMentionsTypeParam(byNameType, methodMeta.TypeParams) || typeMentionsTypeParam(byNameType, typeMeta.TypeParams) || typeMentionsTypeParam(byNameType, byNameUnbound)
				// With the receiver a name in scope (not a call or member
				// whose type some call left open), every receiver type
				// argument known and not respelled, and no method type
				// parameter left unbound or spelled by one, a type
				// parameter the result still names is the enclosing
				// declaration's (`T` of `func (c Cell[T]) OrZero() T`).
				enclosing := open && !recvRespelled && t.isNamedReceiver(receiver) && len(recvTypeArgTypes) == len(typeMeta.TypeParams) &&
					!typeMentionsTypeParam(byNameType, unboundTypeParams(methodMeta.TypeParams, bindings)) &&
					!typeNameMatches(byNameType, func(name string) bool { return name == "any" }) &&
					t.namesOnlyEnclosingTypeParams(byNameType) &&
					!t.receiverArgsRespelled(recvSubstituted, byNameType, bindings, typeMeta.TypeParams)
				// A call only the slot's result can type (`zero()`) waits
				// for the other arguments: against an open slot its type
				// argument would be the whole `func() U`, a nil function
				// passed as the thunk. Lowered with the rest, against the
				// result they bind, or reported (checkSlotTypedByNameCalls).
				if open && !enclosing && t.slotTypedGenericCall(v.expr) {
					deferred[i] = true
					continue
				}
				lower := func() (ast.Expr, error) {
					return t.transformArgument(v.expr, slot{typ: byNameType, open: open, enclosingTypeParams: enclosing, tryThunk: isTryThunkArg(callContext{methodMeta: methodMeta}, len(c.args.list), pi, false, byNameType)}, false)
				}
				if len(byNameUnbound) > 0 {
					expr, txErr = withCalleeTypeParams(t, byNameUnbound, lower)
				} else {
					expr, txErr = lower()
				}
				if _, lifted := expr.(*ast.FuncLit); txErr == nil && lifted && sendable {
					if err := t.enforceBoundaryCaptures(substitutedParamType, v); err != nil {
						return true, nil, err
					}
				}
				if txErr != nil {
					expr, txErr = t.lowerExpr(v.expr)
				}
			default:
				expr, txErr = t.lowerExpr(v.expr)
			}
			if txErr != nil {
				continue
			}
			if t.isGenericFuncRef(expr) {
				funcRefs = append(funcRefs, funcRefArg{i, expr, v.expr.at()})
			}
			// Special case: bare reference to a generic GALA function. Without
			// instantiation, Go cannot infer the function's own type params at
			// the call site (and the method's result type-param U is also left
			// unresolved). Bind the function's own type params (e.g.
			// tickerAdvance's T) from the expected param type, renamed apart
			// from the method's, which may share their names (`bumpIt[B]`
			// filling `Each[B any]`'s `func(B)`, #1768), then the
			// method-level ones (e.g. Map's U) from the instantiated
			// signature. If the function's params are fully bound, rewrite
			// the AST to an explicit instantiation `funcName[A, B, ...]` so Go
			// gets a concrete signature. One that binds only to the method's
			// (`bumpIt[B]` in main, or `zeroOf[U]` filling `Make[U any]`'s
			// `func() U`) waits for the other arguments, the call's written
			// type arguments and its expected result (bareFuncRefs).
			if id, isIdent := expr.(*ast.Ident); isIdent && substitutedParamType != nil && !substitutedParamType.IsNil() {
				if fm, exists := t.functionByName(id.Name); exists && len(fm.TypeParams) > 0 {
					slot, foreign := funcRefSlot(pi, nil)
					if inst, instFT, ok := t.instantiateFuncRef(id, slot, foreign); ok {
						expr = inst
						commitFuncRefBindings(slot, instFT)
					}
				}
			}
			if v.spread {
				// Lowered here, not by lowerArg, so its check is run here. An
				// element type naming the method's own type parameters is not
				// known yet, and a spread at a parameter that is not variadic
				// is reported by checkSpreads.
				elem := substitutedParamType
				if typeMentionsTypeParam(elem, methodMeta.TypeParams) || !isVariadicParam(len(methodMeta.ParamTypes), methodMeta.Variadic, i) {
					elem = transpiler.NilType{}
				}
				if err := t.checkSpreadArg(v.expr, expr, elem); err != nil {
					return true, nil, err
				}
			}
			preTransformed[i] = expr
			// Its type is the instance the other arguments make it.
			if id, bare := expr.(*ast.Ident); bare && t.isGenericFuncRef(id) {
				bareFuncRefs = append(bareFuncRefs, i)
				continue
			}
			untyped := t.isUntypedConstArg(expr)
			thunk := !untyped && t.constThunkArg(expr) != nil
			if !v.spread && (untyped || thunk) {
				preConsts = append(preConsts, preConstArg{i, v.expr.at()})
			}
			argType := t.getExprTypeName(expr)
			if transpiler.IsUnusableOrAny(argType) {
				continue
			}
			inferredMap := make(map[string]transpiler.Type)
			if v.spread {
				substitutedParamType = spreadArgType(substitutedParamType)
			}
			// Against the renamed slot, so a receiver type argument spelled
			// like one of the method's own (`U` in `List[U].Map`) binds
			// nothing; the names map back. So is any argument where the
			// receiver respells them (`f` of a `func(U) float64` for
			// `func(T) U` of a `Box[U]`).
			apartSlot, apartParams := renamedSlot, renamedParams
			if apartSlot == nil && recvRespelled {
				apartSlot, apartParams = paramApart(pi, apartRename), apartNames
				if v.spread {
					apartSlot = spreadArgType(apartSlot)
				}
			}
			if apartSlot != nil {
				renamed := make(map[string]transpiler.Type)
				t.unifyGoParam(apartSlot, argType, apartParams, renamed)
				fromApart(renamed, inferredMap)
			} else {
				t.unifyGoParam(substitutedParamType, argType, methodMeta.TypeParams, inferredMap)
			}
			if err := checkPtrArg(i, expr, v.expr.at(), v.spread); err != nil {
				return true, nil, err
			}
			// An untyped constant leaves the slot's binding in place.
			isConst := untyped || thunk
			for tp, inferred := range inferredMap {
				if slot, slotted := fromSlot[tp]; slotted && isConst {
					// Go would infer the constant's default type, so the
					// slot's is spelled when it differs
					// (resultOnlyMethodTypeArgs).
					// Go infers the widest of their kinds, which the
					// last alone need not show (`Pick(1.0, 2)` in an
					// `int` slot).
					if widest, seen := slotConst[tp]; !seen || numericConstRank(inferred.String()) > numericConstRank(widest.String()) {
						slotConst[tp] = inferred
					}
					slotTyped[tp] = slot.String() != slotConst[tp].String()
					continue
				}
				// A binding only constants made is weak, as in Go: a typed
				// argument replaces it, and a constant of a larger kind
				// widens it (`Pick(0, 2.5, f)` binds float64).
				weak, isWeak := weakConst[tp]
				_, alreadySet := typeSubst[tp]
				switch {
				case !alreadySet:
					typeSubst[tp] = inferred
					if isConst {
						weakConst[tp] = inferred
					}
				case !isWeak:
				case !isConst:
					typeSubst[tp] = inferred
					delete(weakConst, tp)
				case numericConstRank(weak.String()) >= 0 && numericConstRank(inferred.String()) > numericConstRank(weak.String()):
					typeSubst[tp] = inferred
					weakConst[tp] = inferred
				}
			}
		}
	}
	for tp, inferred := range fromSlot {
		if _, alreadySet := typeSubst[tp]; !alreadySet {
			typeSubst[tp] = inferred
		}
	}
	// A type parameter only a constraint mentions comes from the methods of
	// the one it constrains (constraint_inference.go).
	if methodMeta != nil && typeMeta != nil && len(methodMeta.TypeParams) > 0 {
		// As in Go, the constraints of the type parameters typed arguments
		// bound have their say before untyped constants: `o.Fold(floats, 0,
		// f)` with `S SliceOf[E]` takes E from floats, not from 0.
		if len(weakConst) > 0 {
			strong := withoutKeys(typeSubst, weakConst)
			t.inferMethodFromConstraints(methodMeta, methodMeta.TypeParams, typeMeta.TypeParams, recvTypeArgTypes, strong)
			// A binding the constraints make is typed: no longer the
			// constants' to widen or a lambda's to rebind.
			for tp := range weakConst {
				if typ := strong[tp]; typ != nil {
					typeSubst[tp] = typ
					delete(weakConst, tp)
				}
			}
		}
		t.inferMethodFromConstraints(methodMeta, methodMeta.TypeParams, typeMeta.TypeParams, recvTypeArgTypes, typeSubst)
	}
	// A generic function reference left bare takes its type arguments from
	// its parameter as the other arguments bound it (`bumpIt` filling
	// `Each`'s `func(B)` beside `&c`), and gives the method's still unbound
	// ones theirs from its instance.
	// A binding only constants made is left out where the parameter of an
	// argument the pre-pass did not lower names it: that argument, a lambda
	// (lowerLambdaOverWeakConst) or one the pre-pass could not type, may
	// rebind it (a by-name one it set aside, or a default, binds only what
	// is still unset), and the reference would keep the constant's type. The
	// parameter is read as its shape (recvArgsOwn), so a receiver's type
	// argument named like a method's type parameter names nothing. Where
	// nothing else binds a type parameter it fills, it stands as the
	// enclosing declaration's (enclosingFuncRef), but not one a constant
	// binds, nor one another parameter names (boundElsewhere): an argument
	// there, a lambda, one the pre-pass could not type, or a default, may
	// bind it, and Go infers the reference from it.
	rebindable := make(map[string]transpiler.Type)
	if len(weakConst) > 0 {
		for i, arg := range slots {
			pi := methodParamIndex(methodMeta, i)
			if _, lowered := preTransformed[i]; lowered || pi < 0 || !arg.ok() || deferred[i] {
				continue
			}
			param := t.substituteConcreteTypes(methodMeta.ParamTypes[pi], typeMeta.TypeParams, recvArgsOwn)
			for tp, typ := range weakConst {
				if typeMentionsTypeParam(param, []string{tp}) {
					rebindable[tp] = typ
				}
			}
		}
	}
	funcRefBindings := func() typeSubstMap { return withoutKeys(typeSubst, rebindable) }
	weakNames := slices.Collect(maps.Keys(weakConst))
	// The parameters the deferred references fill, which bind nothing the
	// fallback may not.
	funcRefParams := make(map[int]bool, len(bareFuncRefs))
	for _, i := range bareFuncRefs {
		funcRefParams[methodParamIndex(methodMeta, i)] = true
	}
	// boundElsewhere reports whether a parameter other than pi, and other
	// than one a deferred reference fills, names a type parameter slot
	// leaves unbound.
	boundElsewhere := func(pi int, slot transpiler.Type, bindings typeSubstMap) bool {
		named := slices.DeleteFunc(unboundTypeParams(methodMeta.TypeParams, bindings), func(tp string) bool {
			return !typeMentionsTypeParam(slot, []string{tp})
		})
		for pk, pt := range methodMeta.ParamTypes {
			if pk != pi && !funcRefParams[pk] && typeMentionsTypeParam(pt, named) {
				return true
			}
		}
		return false
	}
	// instantiate types the reference argument i from its slot as the
	// bindings stand, or, with fallback, as the enclosing declaration's
	// where that is all that can type it, and reports whether it did.
	instantiate := func(i int, fallback bool) bool {
		pi := methodParamIndex(methodMeta, i)
		id, _ := preTransformed[i].(*ast.Ident)
		if pi < 0 || id == nil {
			return false
		}
		bindings := funcRefBindings()
		slot, foreign := funcRefSlot(pi, bindings)
		inst, instFT, ok := t.instantiateFuncRef(id, slot, foreign)
		if !ok && fallback && !typeMentionsTypeParam(slot, weakNames) && !boundElsewhere(pi, slot, bindings) {
			inst, instFT, ok = enclosingFuncRef(id, slot)
		}
		if ok {
			preTransformed[i] = inst
			commitFuncRefBindings(slot, instFT)
		}
		return ok
	}
	// Each reference the others' bindings type is typed before any falls
	// back: one may bind what another's slot names (`show[string]` binds
	// Chain's B before `printIt` takes it as the enclosing B).
	pending := slices.Clone(bareFuncRefs)
	for typed := true; typed; {
		typed = false
		pending = slices.DeleteFunc(pending, func(i int) bool {
			done := instantiate(i, false)
			typed = typed || done
			return done
		})
	}
	for _, i := range pending {
		instantiate(i, true)
	}
	// A binding a reference's instance makes has its constraints' say, as
	// the arguments' had above, before a type parameter they leave unbound
	// is reported: one they do not determine either would reach a lambda
	// as `any`.
	if methodMeta != nil && typeMeta != nil && len(methodMeta.TypeParams) > 0 {
		if len(pending) < len(bareFuncRefs) {
			t.inferMethodFromConstraints(methodMeta, methodMeta.TypeParams, typeMeta.TypeParams, recvTypeArgTypes, typeSubst)
		}
		if err := t.checkMethodConstraintInference(c, typeMeta.Name, methodMeta, typeMeta.TypeParams, recvTypeArgTypes, typeSubst); err != nil {
			return true, nil, err
		}
	}
	// The method's type parameters nothing but unannotated lambda
	// parameters takes, as for a generic function (untypedLambdaTypeParams):
	// such a parameter is GALA-E0033, not `any`.
	var untypedTPs, untypedPlaceholderTPs []string
	var methodParams []transpiler.Type
	// The method's type parameters Go binds as the transformer does: those
	// the call writes, and those an argument of a certain type binds
	// (certainTypeParams), as for a generic function's settledTypeParams.
	settledTPs := writtenTPs
	// A receiver type argument spelled like one of the method's type
	// parameters (recvRespelled) would read as it once substituted, so such
	// a call is left as it was.
	if methodMeta != nil && typeMeta != nil && len(methodMeta.TypeParams) > 0 && !recvRespelled {
		methodParams = make([]transpiler.Type, len(methodMeta.ParamTypes))
		for k, p := range methodMeta.ParamTypes {
			methodParams[k] = t.substituteConcreteTypes(p, typeMeta.TypeParams, recvTypeArgTypes)
		}
		subst := maps.Clone(typeSubst)
		placeholders := map[string]bool{}
		for _, tp := range methodMeta.TypeParams {
			if _, bound := subst[tp]; !bound {
				subst[tp], placeholders[tp] = anyTypeArg, true
			}
		}
		args := t.slotCallArgs(slots)
		meta := &transpiler.FunctionMetadata{TypeParams: methodMeta.TypeParams, ParamTypes: methodParams, Variadic: methodMeta.Variadic}
		untypedTPs = t.untypedLambdaTypeParams(meta, args, subst, placeholders, slotGiven, false)
		untypedPlaceholderTPs = t.untypedLambdaTypeParams(meta, args, subst, placeholders, slotGiven, true)
		settledTPs = withSettled(settledTPs, t.certainTypeParams(meta, args, typeSubst, weakConst))
	}
	// An argument's slot also reads the receiver's type parameters, settled
	// by a receiver of a certain type (a default's are, in lowerMethodDefault).
	argSettledTPs := t.withReceiverSettled(settledTPs, receiver, typeMetaParams(typeMeta))
	// Harvest type params from earlier lambdas to refine later ones.
	// We transform args in declaration order. Each lambda is transformed with
	// a *view* of typeSubst in which still-unresolved method type params are
	// temporarily filled with "any" (so the lambda sees a concrete expected
	// FuncType and can emit concrete param/result types from its body).
	// After transformation, we unify the lambda's actual FuncType against the
	// method's declared param FuncType to discover concrete types for those
	// previously-unresolved params, and commit them to typeSubst so later
	// lambdas see the refinement.
	//
	// Example: arr.GroupMapReduce(
	//     (w) => w,        // keyFn: func(T) K    -> infers K=string
	//     (w) => 1,        // valueFn: func(T) V  -> infers V=int
	//     (a, b) => a + b, // reduce: func(V, V) V -> V is now int, not any
	// )
	var mArgs []ast.Expr
	hasSpread := false
	// Default-to-any view seen by buildMethodCallContext: resolved substitutions
	// pass through; unresolved params get "any" so the expected FuncType is
	// emittable. The real typeSubst may still gain entries via the refinement
	// step below; we only copy those into the final substitution if they
	// remain unresolved.
	anyView := func() typeSubstMap {
		view := make(typeSubstMap, len(typeSubst))
		for k, v := range typeSubst {
			view[k] = v
		}
		if methodMeta != nil {
			for _, tp := range methodMeta.TypeParams {
				if _, ok := view[tp]; !ok {
					view[tp] = anyTypeArg
				}
			}
		}
		return view
	}
	argListLine, argListCol := c.anchor().start()
	type deferredArg struct {
		i int
		v argValue
	}
	var deferredArgs []deferredArg
	loweredDeferred := make(map[int]bool)
	// The arguments the flush found to bind nothing, judged against the type
	// parameters unbound when they were lowered (see bindsAsTyped).
	nonBinding := make(map[int]bool)
	// The type parameters still unbound when each argument was lowered.
	openWhenLowered := make(map[int][]string)
	// flushDeferred lowers the by-name arguments the pre-pass set aside
	// (deferred) against what the arguments lowered so far bind, as Go
	// infers from them: `zero()` beside an `any` value is `zero[any]()`,
	// beside a typed lambda `zero[int]()`. A lambda with an untyped
	// parameter, a placeholder lambda or a partial function binds nothing:
	// its types are the `any` the open slot gave it. The method's type
	// parameters are renamed apart, so a receiver type argument spelled
	// like one (`U` of an enclosing `Cell[U]`) is not taken for it. A type
	// parameter none binds is GALA-E0067 below (checkSlotTypedByNameCalls).
	// It runs before the first parameter left to its default, which may
	// read them, and after the last argument.
	flushDeferred := func() error {
		if len(deferredArgs) == 0 {
			return nil
		}
		if typeMeta != nil {
			rename := make(typeSubstMap, len(methodMeta.TypeParams))
			fresh := make([]string, len(methodMeta.TypeParams))
			for k, tp := range methodMeta.TypeParams {
				fresh[k] = calleeTypeParamPrefix + itoaInt(k)
				rename[tp] = transpiler.NamedType{Name: fresh[k]}
			}
			for j, arg := range mArgs {
				pj := methodParamIndex(methodMeta, j)
				if arg == nil || pj < 0 || j >= len(slots) || loweredDeferred[j] || !slots[j].ok() {
					continue
				}
				v, err := t.argContent(slots[j])
				if err != nil || v.spread {
					continue
				}
				open, seen := openWhenLowered[j]
				if !seen {
					open = unboundTypeParams(methodMeta.TypeParams, typeSubst)
				}
				if nonBinding[j] || !t.bindsAsTyped(v, methodMeta.ParamTypes[pj], open, arg) {
					nonBinding[j] = true
					continue
				}
				argType := unwrapValueMarkers(t.probeExprType(arg))
				if transpiler.ContainsUnusable(argType) {
					continue
				}
				bound := make(map[string]transpiler.Type)
				param, _ := transpiler.UnwrapSendable(paramApart(pj, rename))
				t.unifyGoParam(param, argType, fresh, bound)
				for k, tp := range methodMeta.TypeParams {
					typ, ok := bound[fresh[k]]
					if _, set := typeSubst[tp]; !ok || set || transpiler.ContainsUnusable(typ) {
						continue
					}
					if hasPtrConstrained {
						if err := t.checkPtrTypeArg(methodOwner, tp, typ, argSource(v.at(), argType), v.at()); err != nil {
							return err
						}
					}
					typeSubst[tp] = typ
				}
			}
		}
		for _, d := range deferredArgs {
			expr, aerr := t.lowerDeferredByName(methodMeta, typeMeta, d.i, d.v, len(c.args.list), anyView, typeSubst)
			if aerr != nil {
				return aerr
			}
			mArgs[d.i] = expr
			loweredDeferred[d.i] = true
		}
		deferredArgs = nil
		return nil
	}
	// As transformFunctionArgs does: after a lambda rebinds a type parameter
	// only untyped constants bound, the arguments from an earlier lambda on
	// are lowered again, once, with the new binding. Not across an argument
	// set aside or left to its default, which read the bindings in between.
	type methodRerun struct {
		from, args, funcRefs int
		weak                 []string
		hasSpread            bool
		typeSubst            typeSubstMap
		early                map[int]ast.Expr // lambdaOrder.early
		restore              func()
	}
	// readsWeakParam reports whether argument i fills a function-typed
	// parameter over a type parameter only untyped constants bind.
	readsWeakParam := func(i int) bool {
		pi := methodParamIndex(methodMeta, i)
		if len(weakConst) == 0 || typeMeta == nil || pi < 0 {
			return false
		}
		// The parameter as the lambda lowering reads it (see the weak
		// probe below).
		param, _ := transpiler.UnwrapSendable(t.substituteConcreteTypes(methodMeta.ParamTypes[pi], typeMeta.TypeParams, recvArgsOwn))
		return t.resolveTranspilerTypeAsFuncType(param) != nil && typeMentionsTypeParam(param, slices.Collect(maps.Keys(weakConst)))
	}
	methodCtx := func() callContext {
		ctx := t.buildMethodCallContext(methodMeta, anyView(), false)
		if typeMeta != nil {
			ctx.recvTypeParams = typeMeta.TypeParams
		}
		return ctx
	}
	// lowerOne lowers v, the argument filling slot i, against its parameter as
	// the bindings stand, and adds those a lambda makes to typeSubst.
	lowerOne := func(i int, v argValue, genMethodCtx callContext) (ast.Expr, error) {
		openWhenLowered[i] = unboundTypeParams(methodMeta.TypeParams, typeSubst)
		lowerIn := func(ctx callContext) (ast.Expr, error) {
			expectedType := t.expectedArgType(ctx, i, v.spread)
			strict := false
			if pi := methodParamIndex(methodMeta, i); pi >= 0 && pi < len(methodParams) {
				// As lowerFunctionArg does; only those still unbound.
				unbound := func(tps []string) []string {
					return slices.DeleteFunc(slices.Clone(tps), func(tp string) bool { _, bound := typeSubst[tp]; return bound })
				}
				switch {
				case v.lambda.ok():
					expectedType, strict = t.maskUntypedLambdaParams(methodParams[pi], expectedType, unbound(untypedTPs))
				case t.isPlaceholderLambdaArg(v.expr, expectedType) && !placeholderInCallArg(v.expr):
					expectedType, strict = t.maskUntypedLambdaParams(methodParams[pi], expectedType, unbound(untypedTPs))
				case t.isPlaceholderLambdaArg(v.expr, expectedType):
					open := unbound(untypedPlaceholderTPs)
					if masked, ok := t.maskUntypedLambdaParams(methodParams[pi], expectedType, open); ok {
						if typed, ok := t.typePlaceholderFromUse(v.expr, methodParams[pi], masked, open); ok {
							expectedType = typed
						}
					}
				}
			}
			pi := methodParamIndex(methodMeta, i)
			return t.lowerArg(v, slot{
				typ:           expectedType,
				open:          len(ctx.typeSubst) > len(typeSubst),
				settledResult: t.methodSettledResult(methodMeta, typeMetaParams(typeMeta), argSettledTPs, pi),
				written:       !v.spread && t.writesMethodSlot(methodMeta, typeMetaParams(typeMeta), pi),
				tryThunk:      isTryThunkArg(ctx, len(c.args.list), pi, v.spread, expectedType),
			}, strict)
		}
		var expr ast.Expr
		var aerr error
		if pi := methodParamIndex(methodMeta, i); len(weakConst) > 0 && typeMeta != nil && pi >= 0 && (v.lambda.ok() || t.probesAsLambda(callArg{expr: v.expr, spread: v.spread}, methodMeta.ParamTypes[pi])) {
			// A probe changes typeSubst between lowerings, so each one
			// reads the context afresh.
			paramType := t.substituteConcreteTypes(methodMeta.ParamTypes[pi], typeMeta.TypeParams, recvArgsOwn)
			expr, aerr = t.lowerLambdaOverWeakConst(paramType, weakConst, typeSubst, func() (ast.Expr, error) { return lowerIn(methodCtx()) })
		} else {
			expr, aerr = lowerIn(genMethodCtx)
		}
		if aerr != nil {
			return nil, aerr
		}
		if !v.lambda.ok() {
			if err := checkPtrArg(i, expr, v.expr.at(), v.spread); err != nil {
				return nil, err
			}
		}
		if pi := methodParamIndex(methodMeta, i); pi >= 0 && t.takesLambda(callArg{expr: v.expr, lambda: v.lambda, spread: v.spread}, methodMeta.ParamTypes[pi]) {
			// Harvest newly-inferred method type params from the
			// lambda's (or placeholder lambda's) actual result/param types and commit to typeSubst.
			if typeMeta != nil {
				param, _ := transpiler.UnwrapSendable(methodMeta.ParamTypes[pi])
				ft := t.resolveTranspilerTypeAsFuncType(param)
				if ft != nil {
					param = *ft
				}
				// A lambda filling a bare type parameter is its value.
				if bare := slices.Contains(methodMeta.TypeParams, param.String()); ft != nil || bare {
					substitutedParamFT := t.substituteConcreteTypes(param, typeMeta.TypeParams, recvArgsOwn)
					if actualFT, isFT := t.lambdaActualFuncType(expr).(transpiler.FuncType); isFT {
						inferredMap := make(map[string]transpiler.Type)
						t.unifyForInference(substitutedParamFT, actualFT, methodMeta.TypeParams, inferredMap)
						grew := false
						for tp, inferred := range inferredMap {
							if _, alreadySet := typeSubst[tp]; alreadySet {
								continue
							}
							if transpiler.IsUnusableOrAny(inferred) || bare && transpiler.ContainsUnusable(inferred) {
								continue
							}
							if hasPtrConstrained {
								if err := t.checkPtrTypeArg(methodOwner, tp, inferred, typeArgSource{text: v.at().sourceText()}, v.at()); err != nil {
									return nil, err
								}
							}
							typeSubst[tp] = inferred
							grew = true
						}
						// What the constraints of those it bound determine.
						if grew {
							t.inferMethodFromConstraints(methodMeta, methodMeta.TypeParams, typeMeta.TypeParams, recvTypeArgTypes, typeSubst)
						}
					}
				}
			}
		}
		return expr, nil
	}
	var order lambdaOrder
	if methodMeta != nil && typeMeta != nil && len(methodMeta.TypeParams) > 0 {
		// The parameters read as their shapes (recvArgsOwn), as where a
		// lambda's bindings are read off it.
		order = t.newLambdaOrder(t.slotCallArgs(slots), len(slots), methodMeta.ParamTypes, methodMeta.Variadic, func() []string {
			return unboundTypeParams(methodMeta.TypeParams, typeSubst)
		})
		order.constraints = methodMeta.TypeParamConstraints
		order.skip = func(j int) bool { _, isPre := preTransformed[j]; return isPre || deferred[j] }
	}
	var rerun *methodRerun
	for i := 0; ; i++ {
		if rerun != nil && len(weakConst) < len(rerun.weak) {
			var rebound []string
			for _, tp := range rerun.weak {
				if _, still := weakConst[tp]; !still {
					rebound = append(rebound, tp)
				}
			}
			switch {
			case i-1 > rerun.from || len(order.early) > len(rerun.early):
				// The bindings are those the window started with, but the
				// rebound type parameters'.
				i = rerun.from
				mArgs, funcRefs, hasSpread = mArgs[:rerun.args], funcRefs[:rerun.funcRefs], rerun.hasSpread
				restoreSubstBut(typeSubst, rerun.typeSubst, rebound)
				rerun.restore()
				order.reset(rerun.early, rebound)
				rerun = nil
			case readsWeakParam(rerun.from):
				// The window's first argument rebound one and still reads
				// another a later argument may rebind. A rerun keeps the
				// one it rebound.
				keepBindings(rerun.typeSubst, typeSubst, rebound)
				rerun.weak = slices.Collect(maps.Keys(weakConst))
			default:
				rerun = nil
			}
		}
		if i >= len(slots) {
			break
		}
		arg := slots[i]
		if !arg.ok() {
			rerun = nil
			if err := flushDeferred(); err != nil {
				return true, nil, err
			}
			expr, derr := t.methodDefaultArg(methodMeta, i, mArgs, receiver, recvType, typeSubst, settledTPs, argListLine, argListCol)
			if derr != nil {
				return true, nil, derr
			}
			mArgs = append(mArgs, expr)
			continue
		}
		v, extractErr := t.argContent(arg)
		if extractErr != nil {
			return true, nil, extractErr
		}
		if _, pre := preTransformed[i]; pre && readsWeakParam(i) {
			// Lowered by the inference pre-pass, which a rerun does not
			// lower again.
			rerun = nil
		} else if rerun == nil && !v.spread && len(deferredArgs) == 0 && !deferred[i] && (readsWeakParam(i) || len(weakConst) > 0 && order.reorders(i)) {
			rerun = &methodRerun{
				from: i, weak: slices.Collect(maps.Keys(weakConst)), args: len(mArgs), funcRefs: len(funcRefs),
				hasSpread: hasSpread, typeSubst: maps.Clone(typeSubst), early: maps.Clone(order.early), restore: t.snapshotArgLowering(),
			}
		}
		if v.spread {
			hasSpread = true
		}
		// An argument crossing a Sendable boundary is checked however it
		// was lowered, one the inference pre-pass lowered included.
		genMethodCtx := methodCtx()
		if cerr := t.checkSendableArg(genMethodCtx, i, v); cerr != nil {
			return true, nil, cerr
		}
		// Reuse pre-transformed expression if available, recorded where
		// it is written as lowerArg records the others, so the call
		// evaluates its arguments in written order (call_order.go).
		if expr, ok := preTransformed[i]; ok {
			t.recordCallArg(v, expr)
			mArgs = append(mArgs, expr)
			continue
		}
		if deferred[i] {
			rerun = nil
			deferredArgs = append(deferredArgs, deferredArg{i, v})
			mArgs = append(mArgs, nil)
			continue
		}
		// What the argument needs of a lambda not lowered yet comes first.
		expr, aerr := order.lower(i, func(j int) (ast.Expr, error) {
			w := v
			if j != i {
				var err error
				if w, err = t.argContent(slots[j]); err != nil {
					return nil, err
				}
			}
			return lowerOne(j, w, methodCtx())
		})
		if aerr != nil {
			return true, nil, aerr
		}
		if !v.lambda.ok() && t.isGenericFuncRef(expr) {
			funcRefs = append(funcRefs, funcRefArg{i, expr, v.expr.at()})
		}
		mArgs = append(mArgs, expr)
	}
	if err := flushDeferred(); err != nil {
		return true, nil, err
	}
	if methodMeta != nil {
		for i, arg := range mArgs {
			pi := methodParamIndex(methodMeta, i)
			if pi < 0 || i >= len(slots) || !slots[i].ok() || slots[i].spread() {
				continue
			}
			v, verr := t.argContent(slots[i])
			if verr != nil {
				continue
			}
			if err := t.checkLambdaResult(methodMeta.ParamTypes[pi], arg, v, method, slices.Concat(methodMeta.TypeParams, typeMetaParams(typeMeta)), typeMeta); err != nil {
				return true, nil, err
			}
		}
	}
	// A reference to a generic function takes its type arguments from the
	// parameter it fills, once the method's own are known.
	for _, ref := range funcRefs {
		pi := methodParamIndex(methodMeta, ref.i)
		if typeMeta == nil || pi < 0 {
			continue
		}
		param := t.substituteInType(ownParam(pi), ownBound(typeSubst))
		if err := t.checkPtrFuncRefSlot(ref.expr, param, ref.at); err != nil {
			return true, nil, err
		}
	}
	writtenTypeArgs := len(typeArgs)

	// Record "any" for any method type param GALA could not resolve from the
	// arguments. This entry is a placeholder, not a committed output type: the
	// generic-method call below spells no type argument after the last
	// result-only one (resultOnlyMethodTypeArgs), so Go infers the param
	// from the concrete argument. The "any" only surfaces when building the
	// expected type for a *lambda* argument — for non-lambda callables (function
	// references like `xs.Map(step)`, placeholder lambdas like `xs.Map(_ * 2)`,
	// and partial-function literals like `xs.Collect({ case ... })`) it never
	// reaches the generated Go, because Go infers the param from the argument's
	// own type. A warning is emitted under GALA_WARN_TYPES so the unresolved site
	// is still visible.
	//
	// This is deliberately not a hard error: the cases above are valid programs
	// that compile via Go's inference. A method type param Go cannot infer
	// (one only the result mentions) is spelled out first instead, from the
	// slot the call fills, or reported (resultOnlyMethodTypeArgs).
	if methodMeta != nil && typeMeta != nil {
		recv := receiverSubst(typeMeta.TypeParams, recvTypeArgTypes)
		if typeArgs, err = t.resultOnlyMethodTypeArgs(c, methodMeta, typeArgs, typeSubst, slotTyped, recv, mArgs); err != nil {
			return true, nil, err
		}
		// A constant the pre-pass lowered with no slot, bare or as a
		// by-name thunk, fills, once the type arguments are known, a
		// parameter that may not hold it: a type parameter of the
		// enclosing declaration no constant fills for every type argument
		// (`xs.FoldLeft(1, f)` whose U the slot binds to the enclosing V),
		// or a type the slot or a lambda's result binds (`string`). The
		// method's type parameters are renamed apart, as for a method value
		// above; one still unbound skips the check.
		// A receiver type argument not known leaves its parameter's name,
		// which may be an enclosing one's: nothing is checked.
		if len(preConsts) > 0 && len(recvTypeArgTypes) == len(typeMeta.TypeParams) {
			rename, bound, unbound := renameTypeParamsApart(methodMeta.TypeParams, typeSubst)
			for _, c := range preConsts {
				pi := methodParamIndex(methodMeta, c.i)
				if pi < 0 {
					continue
				}
				param := paramApart(pi, rename)
				if typeMentionsTypeParam(param, unbound) {
					continue
				}
				param = t.substituteTranspilerTypeParams(param, bound)
				constant := preTransformed[c.i]
				if lit := t.constThunkArg(constant); lit != nil {
					// The constant it was built from: its body may lead
					// with a line directive (withLead).
					ft, ok := thunkFuncType(param)
					if !ok {
						continue
					}
					constant = t.constThunks[lit]
					param = ft.Results[0]
				}
				if err := t.checkConstSlot(constant, t.followAliasChain(param), c.at); err != nil {
					return true, nil, err
				}
			}
		}
		// Where the receiver respells them, against the parameters with
		// the method's type parameters renamed apart.
		t.fixConstThunks(mArgs, ownNames, func(i int) transpiler.Type {
			if pi := methodParamIndex(methodMeta, i); pi >= 0 {
				return ownParam(pi)
			}
			return nil
		}, ownBound(typeSubst))
		// The type arguments spelled from the slot (those the arguments
		// bind were checked with them).
		if hasPtrConstrained {
			src := typeArgSource{text: "the type the call is expected to have"}
			for i := writtenTypeArgs; i < len(typeArgs) && i < len(methodMeta.TypeParams); i++ {
				if err := t.checkPtrTypeArg(methodOwner, methodMeta.TypeParams[i], t.astTypeToTranspilerType(typeArgs[i]), src, c.anchor()); err != nil {
					return true, nil, err
				}
			}
		}
	}
	if methodMeta != nil {
		if err := t.checkEqualReentry(c, method, methodMeta.TypeParams, methodMeta.TypeParamConstraints, typeSubst); err != nil {
			return true, nil, err
		}
		if typeMeta != nil {
			if err := t.checkSlotTypedByNameCalls(c, methodMeta, typeMeta, recvTypeArgTypes, slots, mArgs, nonBinding, openWhenLowered, typeSubst); err != nil {
				return true, nil, err
			}
		}
		for _, tp := range methodMeta.TypeParams {
			if _, ok := typeSubst[tp]; !ok {
				t.warnInference("method type parameter %q defaulted to `any` (unresolved from arguments)", tp)
				typeSubst[tp] = anyTypeArg
			}
		}
	}

	nameLine, nameCol := c.methodNamePos()
	if receiver, err = t.loweredMethodReceiver(receiver, recvType, methodMeta, method, nameLine, nameCol); err != nil {
		return true, nil, err
	}
	return true, t.emitGenericMethodFreeFunc(method, receiver, recvType, lookupBaseName, typeArgs, methodMeta, mArgs, hasSpread), nil
}

// bindMethodArguments lays a call's arguments out in the method's parameter
// order: positional arguments first, in order, then each named argument in its
// parameter's slot. A zero slot is a parameter the call omits, which must have a
// default. A variadic parameter the call omits takes no argument: the slots
// returned then stop before it, one fewer than the parameters.
//
// Without metadata, or for a call of only positional arguments that omits none
// — including one spreading into a variadic parameter — the arguments are
// returned as written; without metadata, an argument passed by name is an
// error, its parameter being unknown. A positional call with too many
// arguments, or too few for the parameters without a default, is GALA-E0082,
// at the call's anchor.
func bindMethodArguments(c callSrc, method string, methodMeta *transpiler.MethodMetadata) ([]argSrc, error) {
	args := c.args.list
	spread := false
	var positional []argSrc
	var byName []namedArg[argSrc]
	for _, arg := range args {
		spread = spread || arg.spread()
		if name, _ := arg.name(); name != "" {
			byName = append(byName, namedArg[argSrc]{name, arg})
		} else {
			positional = append(positional, arg)
		}
	}
	named := len(byName) > 0
	line, col := c.anchor().start()
	if methodMeta == nil {
		// Without metadata the parameters' names are not known.
		if named {
			return nil, unknownParamNamesError(byName[0].name, method, line, col)
		}
		return args, nil
	}
	params := methodParamList(methodMeta.Name, methodMeta)
	// A spread fills only the variadic last parameter; a Go method's
	// positional arguments keep Go's own check.
	if spread && (named || !methodMeta.GoDeclared) {
		if err := params.checkSpreads(c.args); err != nil {
			return nil, err
		}
	}
	nargs := -1
	if !named {
		// A spread argument fills an unknown number of parameters, and a Go
		// method keeps Go's own check (see call_arity.go).
		if !spread && !methodMeta.GoDeclared {
			if err := params.checkPositional(len(args), line, col); err != nil {
				return nil, err
			}
		}
		if len(args) >= params.fixed() {
			return args, nil
		}
		nargs = len(args)
	}
	return layoutArgs(params, positional, byName, nargs, nil, c)
}

// methodDefaultArg is the default value of a method's i-th parameter at a call
// on callSiteReceiver, at line/col. typeSubst (may be nil) carries the type
// arguments the call has bound so far; a declared parameter type that still
// mentions an unbound type parameter is not threaded into the default.
// written names those of the method's type parameters the call writes type
// arguments for.
func (t *galaASTTransformer) methodDefaultArg(methodMeta *transpiler.MethodMetadata, i int, args []ast.Expr, callSiteReceiver ast.Expr, recvType transpiler.Type, typeSubst typeSubstMap, written map[string]bool, line, col int) (ast.Expr, error) {
	return t.lowerMethodDefault(methodMeta, i, args, true, callSiteReceiver, recvType, typeSubst, written, line, col)
}

// caseFieldDefault is the default of field i of a sealed case, whose
// companion's Apply is apply, at line/col: a field default, which sees no
// field of its case (GALA-E0098), so a name spelled like one means what it
// means outside the case.
func (t *galaASTTransformer) caseFieldDefault(apply *transpiler.MethodMetadata, i int, companion ast.Expr, companionType transpiler.Type, settled map[string]bool, line, col int) (ast.Expr, error) {
	return t.lowerMethodDefault(apply, i, nil, false, companion, companionType, nil, settled, line, col)
}

// lowerMethodDefault is methodDefaultArg, with the earlier parameters bound
// to args only when bindParams is set.
func (t *galaASTTransformer) lowerMethodDefault(methodMeta *transpiler.MethodMetadata, i int, args []ast.Expr, bindParams bool, callSiteReceiver ast.Expr, recvType transpiler.Type, typeSubst typeSubstMap, written map[string]bool, line, col int) (ast.Expr, error) {
	// A default may use the receiver (`f func(int) int = (x) => x * b.K`): it
	// is lowered with the receiver bound as in the method body, so `b.K`
	// resolves — and unwraps an immutable field — as it does there, and the
	// call-site receiver is then put in its place. A pointer receiver is bound
	// by its element type: field access reads the same through either, and the
	// element type is what the type metadata is keyed by.
	if ptr, isPtr := recvType.(transpiler.PointerType); isPtr {
		recvType = ptr.Elem
	}
	src := defaultSource{
		DefaultExpr: methodMeta.DefaultExprs[i],
		file:        methodMeta.DefinedIn,
		pkg:         methodMeta.Package,
		owner:       stripPackagePrefix(recvType.BaseName()), // the case, for a case field
		param:       paramName(methodMeta.ParamNames, i),
		typeParams:  methodMeta.TypeParams,
		recv:        methodMeta.ReceiverName,
		recvType:    recvType,
		recvExpr:    callSiteReceiver,
	}
	if bindParams {
		src.params, src.later = defaultParams(methodMeta.ParamNames, methodMeta.ParamTypes, i, args)
		src.owner += "." + methodMeta.Name
	} else {
		src.field = true
	}
	// The receiver's own type arguments (`T` of a Box[int] receiver) are bound
	// by the receiver, whichever call form reached here.
	typeMeta := t.getTypeMeta(t.resolveStructTypeName(recvType.BaseName()))
	if bare := strings.TrimPrefix(recvType.BaseName(), t.packageName+"."); typeMeta == nil {
		// A type of package main's own .go files is filed by its bare name.
		typeMeta = t.typeMetas[bare]
	}
	recvMeta := withReceiverTypeParams(typeMeta, methodMeta)
	if recvMeta != nil && len(recvMeta.TypeParams) > 0 {
		typeSubst = receiverTypeSubst(recvMeta.TypeParams, recvType, typeSubst)
		src.typeParams = append(slices.Clone(recvMeta.TypeParams), src.typeParams...)
		// A case field's companion is no receiver a certain type settles:
		// its type parameters are the case's, which the construction settles.
		if bindParams {
			written = t.withReceiverSettled(written, callSiteReceiver, recvMeta.TypeParams)
		}
	}
	src.written = written
	if i < len(methodMeta.ParamTypes) {
		t.substituteDeclared(&src, methodMeta.ParamTypes[i], typeSubst)
	}
	return t.transformDefaultExpr(src, line, col)
}

// receiverTypeSubst maps a generic receiver type's parameters to the type
// arguments recvType carries (`T` → `int` for Box[int]), overlaid on extra
// (which is not modified). extra is returned as is when recvType carries none.
func receiverTypeSubst(typeParams []string, recvType transpiler.Type, extra typeSubstMap) typeSubstMap {
	generic, ok := recvType.(transpiler.GenericType)
	if !ok || len(generic.Params) != len(typeParams) {
		return extra
	}
	subst := make(typeSubstMap, len(typeParams)+len(extra))
	for k, v := range extra {
		subst[k] = v
	}
	for i, tp := range typeParams {
		if _, bound := subst[tp]; !bound && !transpiler.IsUnusable(generic.Params[i]) {
			subst[tp] = generic.Params[i]
		}
	}
	return subst
}

// emitGenericMethodFreeFunc builds the monomorphized free-function call that a
// generic method lowers to: `pkg.TypeName_Method[typeArgs...](receiver, args...)`
// (or unqualified `TypeName_Method[...]` for a non-std/current-package type).
// It is the shared emission step used both by tryTransformGenericMethodAsFunction
// (context-driven path) and by the `bind`/`also` desugaring, which synthesizes
// the call directly. `explicitTypeArgs` are the method-level type args (e.g. U in
// FlatMap[U]); the receiver's concrete type args (e.g. T of Try[T]) are appended
// when they are all of them, and left to Go when they are a prefix.
func (t *galaASTTransformer) emitGenericMethodFreeFunc(
	method string,
	receiver ast.Expr,
	recvType transpiler.Type,
	lookupBaseName string,
	explicitTypeArgs []ast.Expr,
	methodMeta *transpiler.MethodMetadata,
	mArgs []ast.Expr,
	hasSpread bool,
) ast.Expr {
	// Build the standalone function identifier: pkg.TypeName_Method or TypeName_Method.
	var funExpr ast.Expr
	if !recvType.IsNil() {
		recvPkg := recvType.GetPackage()
		if recvPkg == registry.StdPackageName || hasStdPrefix(lookupBaseName) {
			baseName := withStdPrefix(stripStdPrefix(lookupBaseName))
			funExpr = t.stdIdent(stripStdPrefix(t.genericMethodFuncName(baseName, method)))
		} else {
			funExpr = t.ident(t.genericMethodFuncName(lookupBaseName, method))
		}
	} else {
		funExpr = ast.NewIdent(method)
	}

	// Decide whether to add type arguments:
	// - If method has its own type params (e.g., Map[U]) and no explicit type args: let Go infer.
	// - Otherwise: combine explicit type args with concrete receiver type args,
	//   which follow the method's own in the function's list; a shorter
	//   explicit list is a prefix Go completes from the arguments.
	shouldAddTypeArgs := len(explicitTypeArgs) > 0 || (methodMeta == nil || len(methodMeta.TypeParams) == 0)
	if shouldAddTypeArgs {
		allTypeArgs := explicitTypeArgs
		if methodMeta == nil || len(explicitTypeArgs) >= len(methodMeta.TypeParams) {
			allTypeArgs = append(slices.Clone(explicitTypeArgs), t.appendedReceiverTypeArgs(recvType, methodMeta, lookupBaseName)...)
		}
		if len(allTypeArgs) == 1 {
			funExpr = &ast.IndexExpr{X: funExpr, Index: allTypeArgs[0]}
		} else if len(allTypeArgs) > 1 {
			funExpr = &ast.IndexListExpr{X: funExpr, Indices: allTypeArgs}
		}
	}

	call := &ast.CallExpr{
		Fun:      funExpr,
		Args:     append([]ast.Expr{receiver}, mArgs...),
		Ellipsis: ellipsisPos(hasSpread),
	}
	if methodMeta != nil {
		if t.genericMethodCalls == nil {
			t.genericMethodCalls = make(map[*ast.CallExpr]*transpiler.MethodMetadata)
		}
		t.genericMethodCalls[call] = methodMeta
		if methodMeta.GoResults != nil {
			t.recordGenericGoResultCall(call, recvType, lookupBaseName, methodMeta)
		}
	}
	return call
}

// appendedReceiverTypeArgs is the receiver's type arguments a call of the
// free function a method lowers to gives after the method's own: those not
// left to Go (an unbound type parameter), nor of a type parameter the method
// names again (sharedTypeParams), which the function declares once.
func (t *galaASTTransformer) appendedReceiverTypeArgs(recvType transpiler.Type, methodMeta *transpiler.MethodMetadata, lookupBaseName string) []ast.Expr {
	var shared map[int]int
	if methodMeta != nil {
		if recvMeta, _ := t.getTypeMetaResolved(lookupBaseName); recvMeta != nil {
			shared = sharedTypeParams(methodMeta, withReceiverTypeParams(recvMeta, methodMeta))
		}
	}
	var out []ast.Expr
	for i, arg := range t.getReceiverTypeArgs(recvType) {
		if ident, ok := arg.(*ast.Ident); ok && t.isUnboundTypeParam(ident.Name) {
			continue
		}
		if _, isShared := shared[i]; isShared {
			continue
		}
		out = append(out, arg)
	}
	return out
}

// sharedTypeParams maps the position of each type parameter of recvMeta's
// type that methodMeta, a generic method of it, names again (`T` of `func (b
// Box[T]) Fold[T any]`) to its position among the method's. The free
// function the method lowers to declares the one parameter
// (transformFuncDecl): the method's is the receiver's.
func sharedTypeParams(methodMeta *transpiler.MethodMetadata, recvMeta *transpiler.TypeMetadata) map[int]int {
	var shared map[int]int
	for j, tp := range recvMeta.TypeParams {
		if i := slices.Index(methodMeta.TypeParams, tp); i >= 0 {
			if shared == nil {
				shared = map[int]int{}
			}
			shared[j] = i
		}
	}
	return shared
}

// checkMethodTypeArgsMatchReceiver rejects a call of methodMeta, a generic
// method of typeMeta's type, writing for a type parameter the method names
// like one of the receiver's (sharedTypeParams) a type argument other than
// the receiver's (GALA-E0146): the method's is the receiver's, so the call
// would ask for two types at once. at is where the type arguments are written;
// the first written of typeArgs are, the rest the function type the method
// value is used as gives. Types are compared as Go does, aliases followed; a
// comparison that is not known is left to Go.
func (t *galaASTTransformer) checkMethodTypeArgsMatchReceiver(at func() srcNode, method string, typeArgs []ast.Expr, written int, methodMeta *transpiler.MethodMetadata, typeMeta *transpiler.TypeMetadata, recvType transpiler.Type) error {
	if len(typeArgs) == 0 {
		return nil
	}
	shared := sharedTypeParams(methodMeta, typeMeta)
	if len(shared) == 0 {
		return nil
	}
	recvTypeArgs := t.getReceiverTypeArgTypes(recvType)
	for j := range typeMeta.TypeParams {
		i, isShared := shared[j]
		if !isShared || i >= len(typeArgs) || j >= len(recvTypeArgs) || t.mentionsUnboundTypeParam(recvTypeArgs[j]) {
			continue
		}
		given := t.astTypeToTranspilerType(typeArgs[i])
		if same, known := t.identicalTypes(given, recvTypeArgs[j]); same || !known {
			continue
		}
		recv := recvTypeArgs[j].String()
		msg := fmt.Sprintf("%s's type parameter %s is its receiver's, which is %s here, but the call writes %s for it",
			method, methodMeta.TypeParams[i], recv, given)
		hint := fmt.Sprintf("write %s, or leave the type arguments out; to let the method take another type, give its type parameter a name of its own", recv)
		if i >= written {
			msg = fmt.Sprintf("%s's type parameter %s is its receiver's, which is %s here, but the function type the method value is used as gives %s for it",
				method, methodMeta.TypeParams[i], recv, given)
			hint = fmt.Sprintf("use the method value where a function of %s is expected; to let the method take another type, give its type parameter a name of its own", recv)
		}
		err := t.semanticErrorAtNode(at(), msg)
		err.Code = galaerr.CodeMethodTypeArgConflict
		err.Hint = hint
		return err
	}
	return nil
}

// recordGenericGoResultCall remembers the signature of call, a generic method
// declaring a Go result list lowered to a free function, so that the call is
// lifted to one GALA value as other calls of such functions are: the
// receiver's type arguments substituted, and the receiver its first parameter.
func (t *galaASTTransformer) recordGenericGoResultCall(call *ast.CallExpr, recvType transpiler.Type, baseName string, m *transpiler.MethodMetadata) {
	subst := t.receiverTypeArgSubst(recvType, withReceiverTypeParams(t.getTypeMeta(baseName), m))
	// A receiver type argument spelled like one of the method's own type
	// parameters (`U` of an enclosing `Box[U]`) must not be taken for it when
	// the call instantiates them: the method's are then renamed in the same
	// pass.
	typeParams := m.TypeParams
	if slices.ContainsFunc(m.TypeParams, func(tp string) bool {
		for _, arg := range subst {
			if typeNameMatches(arg, func(name string) bool { return name == tp }) {
				return true
			}
		}
		return false
	}) {
		typeParams = make([]string, len(m.TypeParams))
		for i, tp := range m.TypeParams {
			typeParams[i] = freshMethodTypeParamName(i)
			subst[tp] = transpiler.NamedType{Name: typeParams[i]}
		}
	}
	if t.genericGoResultCalls == nil {
		t.genericGoResultCalls = make(map[*ast.CallExpr]*transpiler.GoFuncSignature)
	}
	params := append([]transpiler.Type{loweredReceiverType(recvType, m)}, t.substituteGoTypeParamsIn(m.ParamTypes, subst)...)
	t.genericGoResultCalls[call] = goResultsSignature(params, nil, m.Variadic, t.substituteGoTypeParamsIn(m.GoResults, subst), typeParams)
}

// resultOnlyMethodTypeArgs completes typeArgs, the type arguments written at a
// call of the generic method methodMeta, when the method has a type parameter
// only its result mentions (phantom, see phantomTypeParams: the `U` of
// `Convert[U any]() Option[U]`). Go infers no such parameter, so the call has
// to spell the method's type arguments up to the last such one; Go infers
// those after it from the arguments and the receiver. So does one slotTyped:
// bound from the slot over an untyped constant argument, which Go would give
// the constant's default type (`0` for a `U` in an `Option[int64]` slot).
// typeSubst holds those its arguments and the slot the call fills bound (see
// tryTransformGenericMethodAsFunction); recv is what the receiver passes for
// its type's parameters, for the hint. One left open is GALA-E0067 at the call's anchor
// (callSrc.anchor), as for a generic function (see
// injectFuncPhantomTypeArgs). typeArgs is returned as is when nothing needs
// spelling: Go infers every type argument from the arguments.
func (t *galaASTTransformer) resultOnlyMethodTypeArgs(c callSrc, methodMeta *transpiler.MethodMetadata, typeArgs []ast.Expr, typeSubst typeSubstMap, slotTyped map[string]bool, recv typeSubstMap, args []ast.Expr) ([]ast.Expr, error) {
	argBound, phantom := t.phantomTypeParams(methodMeta.TypeParams, inferringParamTypes(methodMeta.ParamTypes, methodMeta.Variadic, args))
	// The call spells a prefix of the type arguments, up to the last phantom
	// or slot-typed one; Go infers the rest from the arguments and the
	// receiver.
	end := 0
	for i, tp := range methodMeta.TypeParams {
		if slotTyped[tp] || slices.Contains(phantom, tp) {
			end = i + 1
		}
	}
	if len(typeArgs) >= end {
		return typeArgs, nil
	}
	full := slices.Clone(typeArgs)
	resolved := t.writtenTypeArgs(methodMeta.TypeParams, typeArgs)
	var missing []string
	for _, tp := range methodMeta.TypeParams[len(typeArgs):end] {
		if s, ok := typeSubst[tp]; ok {
			typ := s
			resolved[tp] = typ
			full = append(full, t.typeToExpr(typ))
		} else {
			missing = append(missing, tp)
		}
	}
	if missing == nil {
		return full, nil
	}
	name := c.methodCallName(methodMeta.Name)
	line, col := c.anchor().start()
	// No slot fixes an argument whose type is unknown.
	always := slices.ContainsFunc(missing, func(tp string) bool { return argBound[tp] })
	if err := t.unknownArgTypeError(line, col, name, missing, args, always); err != nil {
		return nil, err
	}
	return nil, t.uninferredTypeArgErrorNamed(line, col, name, valueYields(methodMeta.ReturnType), methodMeta.TypeParams, resolved, missing, recv)
}

// transformRegularMethodCall handles Section 4 of the call dispatcher: method
// calls on a receiver where the method is NOT generic (or the generic path
// declined). It has three sub-paths:
//
//  1. method metadata present + receiver has unresolved type params → emit a
//     simple method call, passing only void-function expected types so lambda
//     arguments still get their return-type stripped.
//  2. method metadata present + receiver is fully concrete → transform args
//     with named/positional handling and apply named-args / default-args
//     dispatch.
//  3. method metadata absent → emit the method call directly with
//     no expected-type threading.
//
// Extracted from transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) transformRegularMethodCall(
	c callSrc,
	receiver ast.Expr,
	method string,
	recvType transpiler.Type,
	lookupBaseName string,
) (ast.Expr, error) {
	var methodMeta *transpiler.MethodMetadata
	// Look up method metadata for ALL types (not just generic ones) so that
	// non-generic wrapper types like Str can pass expected function types to
	// lambda arguments.
	typeMeta := t.getTypeMeta(lookupBaseName)
	if typeMeta != nil {
		typeMeta = withReceiverTypeParams(typeMeta, typeMeta.Methods[method])
		methodMeta = t.hiddenSignatureMethod(typeMeta, typeMeta.Methods[method])
		if methodMeta == nil {
			methodMeta = t.synthesizedEqualMeta(typeMeta, method)
		}
	}
	if methodMeta == nil {
		// The receiver's type is known but declares no such method. When that
		// judgement can be made safely this is a GALA error (GALA-E0044) rather
		// than something to hand to `go build`, which would report it against
		// the generated expression. checkUnknownMethod stands down whenever the
		// receiver's type is not an instance of the type or the name is
		// transformer-generated; see unknown_method.go.
		if err := t.checkUnknownMethod(c, receiver, typeMeta, method, recvType); err != nil {
			return nil, err
		}
		// method metadata unresolved → emit the method call directly.
		return t.emitDirectMethodCall(c, receiver, method)
	}

	// Build type substitution map from receiver's type arguments.
	typeSubst := make(typeSubstMap)
	recvTypeArgs := t.getReceiverTypeArgTypes(recvType)
	hasUnresolvedTypeParams := false
	for i, tp := range typeMeta.TypeParams {
		if i < len(recvTypeArgs) {
			arg := recvTypeArgs[i]
			if t.isUnboundTypeParam(arg.String()) {
				hasUnresolvedTypeParams = true
				break
			}
			typeSubst[tp] = arg
		}
	}

	// Unresolved receiver type params: skip full expected-type inference but
	// still detect void function parameters for lambda return-type stripping.
	if hasUnresolvedTypeParams {
		return t.emitMethodCallWithVoidLambdaHint(c, receiver, method, methodMeta, typeSubst, recvType)
	}

	// Fully concrete receiver type: transform args (named + positional), then
	// dispatch through named-args / default-args fillers if needed.
	return t.emitMethodCallWithFullTypes(c, receiver, method, methodMeta, typeSubst, typeMeta.TypeParams, recvType)
}

// withReceiverTypeParams is meta, the type of the receiver of its method m,
// with the type parameters m's signature names where meta has none, a generic
// type declared in Go (MethodMetadata.ReceiverTypeParams), for a use of m to
// substitute the receiver's type arguments for. They are left out of the shared
// metadata, whose readers take a type with type parameters for one GALA
// declares.
func withReceiverTypeParams(meta *transpiler.TypeMetadata, m *transpiler.MethodMetadata) *transpiler.TypeMetadata {
	if meta == nil || m == nil || len(meta.TypeParams) > 0 || len(m.ReceiverTypeParams) == 0 {
		return meta
	}
	full := *meta
	full.TypeParams = m.ReceiverTypeParams
	return &full
}

// emitDirectMethodCall is the fallback used when the method's metadata
// cannot be resolved. It still generates a `receiver.method(args...)` call so
// the downstream compiler can report a meaningful error rather than having
// the receiver.method structure silently lost. Arguments passed by name are
// laid out by the Go method's parameter names (handleNamedArgsGoCall). Part of
// A1 cont.
func (t *galaASTTransformer) emitDirectMethodCall(c callSrc, receiver ast.Expr, method string) (ast.Expr, error) {
	var mArgs []ast.Expr
	var named []namedArg[ast.Expr]
	hasSpread := false
	args := c.args.list
	// The Go method's parameters, for passing a Go call's results through
	// and for naming a Try passed where its plain value is expected.
	var goSig *transpiler.GoFuncSignature
	if len(args) > 0 {
		goSig = t.lookupGoCallSignature(&ast.CallExpr{Fun: &ast.SelectorExpr{X: receiver, Sel: ast.NewIdent(method)}})
	}
	params := paramList{callee: method}
	if slices.ContainsFunc(args, argSrc.named) {
		params = goParamList(method, goSig)
		// Placed before the arguments are lowered (see checkSpreadPlacement).
		if goSig != nil && slices.ContainsFunc(args, argSrc.spread) {
			if err := params.checkSpreads(c.args); err != nil {
				return nil, err
			}
		}
	}
	for i, arg := range args {
		v, extractErr := t.argContent(arg)
		if extractErr != nil {
			return nil, extractErr
		}
		if v.spread {
			hasSpread = true
		}
		name, _ := arg.name()
		idx := params.slotOf(i, name)
		typed := !v.spread && idx >= 0
		// A lambda takes its parameter types from the Go method's parameter,
		// once the signature is instantiated (see goMethodSignature).
		expected := transpiler.Type(transpiler.NilType{})
		if typed && v.lambda.ok() && goSig != nil && len(goSig.TypeParams) == 0 {
			expected = goSigParamType(goSig, idx)
		} else if typed && !v.lambda.ok() {
			expected = t.goParamSlot(goSig, idx, v.expr)
		} else if v.spread {
			expected = spreadArgType(goVariadicElem(goSig, idx))
		}
		s := typedSlot(expected)
		s.settledResult = typed && goSig != nil && len(goSig.TypeParams) == 0
		expr, err := t.lowerArg(v, s, false)
		if err != nil {
			return nil, err
		}
		if typed {
			if name == "" {
				expr = t.spreadGoResultArg(goSig, len(args), expr)
			}
			if cerr := t.checkGoResultGoArg(goSig, idx, expr, v.at()); cerr != nil {
				return nil, cerr
			}
		}
		if name != "" {
			named = append(named, namedArg[ast.Expr]{name, expr})
			continue
		}
		mArgs = append(mArgs, expr)
	}
	fun := &ast.SelectorExpr{X: receiver, Sel: ast.NewIdent(method)}
	if len(named) > 0 {
		return handleNamedArgsGoCall(fun, goSig, params, mArgs, named, hasSpread, c)
	}
	return &ast.CallExpr{Fun: fun, Args: mArgs, Ellipsis: ellipsisPos(hasSpread)}, nil
}

// handleNamedArgsGoCall is the call of fun, the Go function or method with
// the signature sig (nil when unknown) and the parameters params, passing
// positional and the named arguments: laid out in sig's parameter order, as
// Go takes them. A spread argument fills only the variadic last parameter.
func handleNamedArgsGoCall(fun ast.Expr, sig *transpiler.GoFuncSignature, params paramList, positional []ast.Expr, named []namedArg[ast.Expr], spread bool, c callSrc) (ast.Expr, error) {
	line, col := c.anchor().start()
	if sig == nil {
		return nil, unknownParamNamesError(named[0].name, params.callee, line, col)
	}
	if spread {
		if err := params.checkSpreads(c.args); err != nil {
			return nil, err
		}
	}
	args, err := layoutArgs(params, positional, named, -1, nil, c)
	if err != nil {
		return nil, err
	}
	return &ast.CallExpr{Fun: fun, Args: args, Ellipsis: ellipsisPos(spread)}, nil
}

// goParamSlot is the slot type the i-th argument e of a call to the Go
// function sig is lowered against, as an argument of a GALA function is: its
// parameter's type, for a value that takes its type arguments from the slot
// it fills (consumesSlotType) — `Id(5)` in `strconv.FormatInt(Id(5), 10)`
// is an `Id[int64]`. NilType for any other argument, a parameter of a generic
// Go function, or one of an interface type.
func (t *galaASTTransformer) goParamSlot(sig *transpiler.GoFuncSignature, i int, e exprSrc) transpiler.Type {
	if sig == nil || len(sig.TypeParams) > 0 {
		return transpiler.NilType{}
	}
	param := goSigParamType(sig, i)
	if transpiler.IsUnusableOrAny(param) || !t.consumesSlotType(e, t.followAliasChain(param)) {
		return transpiler.NilType{}
	}
	if _, iface := t.interfaceMethodNames(param); iface {
		return transpiler.NilType{}
	}
	return param
}

// genericGoLambdaSlot is the slot a lambda fills as the i-th argument of a call
// of fun, the generic Go function sig: the parameter's function type with the
// type parameters that explicit type arguments and the earlier arguments prior
// determine substituted, and each result that still names one left open for
// the lambda's body to give (`sync.OnceValues(() => strconv.Atoi(s))`). Go
// then infers the rest from the lambda. NilType when the parameter is not a
// function type, or when one of its parameters still names a type parameter,
// which the lambda's parameters cannot be typed by. A parameter typed by a type
// parameter itself (`v V`) is of the function type the others bind it to.
func (t *galaASTTransformer) genericGoLambdaSlot(sig *transpiler.GoFuncSignature, i int, prior []ast.Expr, fun ast.Expr) transpiler.Type {
	raw := goSigParamType(sig, i)
	var ft *transpiler.FuncType
	// A generic Go defined function type (`iter.Seq[E]`, `Pred[T]`) is read
	// as written: its type arguments name the callee's own type
	// parameters, which are substituted and masked below.
	if instance, ok := raw.(transpiler.GenericType); ok {
		if u, isFunc := t.goDefinedUnderlying(instance, nil).(transpiler.FuncType); isFunc && len(u.Results) <= 1 {
			ft = &u
		}
	}
	if ft == nil {
		ft = t.resolveTranspilerTypeAsFuncType(raw)
	}
	if ft == nil && !transpiler.IsUnusable(raw) && slices.Contains(sig.TypeParams, raw.String()) {
		return t.boundGoFuncSlot(sig, raw.String(), prior, fun)
	}
	if ft == nil {
		return transpiler.NilType{}
	}
	// Which type parameters stay open is read from the signature as
	// declared: once substituted, a caller's own type parameter of the same
	// name (an `E` passed for slices' `E`) would look open.
	subst := t.inferGoSignatureTypeArgs(sig, prior, t.callSiteTypeArgs(&ast.CallExpr{Fun: fun}), false)
	open := openTypeParams(sig.TypeParams, subst)
	if funcTypeParamsMentionTypeParams(ft.Params, open) {
		return transpiler.NilType{}
	}
	inst := *ft
	if len(subst) > 0 {
		if sub, ok := t.substituteGoTypeParams(*ft, subst).(transpiler.FuncType); ok {
			inst = sub
		}
	}
	inst.Results = maskOpenResults(ft.Results, inst.Results, open)
	return inst
}

// boundGoFuncSlot is the function type explicit type arguments and the
// arguments prior, each at its parameter, bind param, a type parameter of sig, to; NilType when they
// bind it to none.
func (t *galaASTTransformer) boundGoFuncSlot(sig *transpiler.GoFuncSignature, param string, prior []ast.Expr, fun ast.Expr) transpiler.Type {
	bound := t.inferGoSignatureTypeArgs(sig, prior, t.callSiteTypeArgs(&ast.CallExpr{Fun: fun}), false)[param]
	if ft := t.resolveTranspilerTypeAsFuncType(bound); ft != nil {
		return *ft
	}
	return transpiler.NilType{}
}

// maskOpenResults is results, the substituted form of declared, with each
// result whose declared type names one of open, a type parameter no
// argument binds, masked as NilType (see maskTypeParamResults).
func maskOpenResults(declared, results []transpiler.Type, open []string) []transpiler.Type {
	if !funcTypeParamsMentionTypeParams(declared, open) {
		return results
	}
	out := make([]transpiler.Type, len(results))
	for i, r := range results {
		if i < len(declared) && typeMentionsTypeParam(declared[i], open) {
			out[i] = transpiler.NilType{}
		} else {
			out[i] = r
		}
	}
	return out
}

// readsGenericGoSlot reports whether v, an argument of a generic Go function
// filling a parameter of type slot, is typed by the type arguments the other
// arguments bind (genericGoLambdaSlot): a lambda, or a thunk for a parameter
// taking nothing and giving several results, or a placeholder lambda
// (`_ > 1`) filling a function-typed slot (`func(E) bool`, or a generic Go
// defined type over one, `Pred[T]`), which names the callee's type
// parameters until they are bound. Any other value there (a val, a spread
// slice) has a type of its own and is lowered as is.
func (t *galaASTTransformer) readsGenericGoSlot(v argValue, slot transpiler.Type) bool {
	if v.lambda.ok() || isGoResultsThunkSlot(slot) {
		return true
	}
	if v.spread {
		return false
	}
	if instance, ok := slot.(transpiler.GenericType); ok {
		// Read as written, its type arguments the callee's (genericGoLambdaSlot).
		u, isFunc := t.goDefinedUnderlying(instance, nil).(transpiler.FuncType)
		return isFunc && len(u.Results) <= 1 && v.expr.ok() && countPlaceholders(v.expr) > 0
	}
	return t.isPlaceholderLambdaArg(v.expr, slot)
}

// isGoResultsThunkSlot reports whether slot is a function type taking nothing
// and returning several results, the slot a bare expression fills as a thunk
// (see goResultsThunk); for a generic Go callee it is typed as a lambda's is,
// by genericGoLambdaSlot, so a result naming a type parameter is left open.
func isGoResultsThunkSlot(slot transpiler.Type) bool {
	ft, ok := slot.(transpiler.FuncType)
	return ok && len(ft.Params) == 0 && len(ft.Results) > 1
}

// goSigParamType is the type of the parameter the i-th positional argument of
// a call of sig fills, or NilType when there is none (sig may be nil). Every
// argument past the last parameter of a variadic signature fills that one,
// whose type is recorded element-wise: `...string` as string.
func goSigParamType(sig *transpiler.GoFuncSignature, i int) transpiler.Type {
	if sig == nil || len(sig.Params) == 0 {
		return transpiler.NilType{}
	}
	if i >= len(sig.Params) {
		if !sig.IsVariadic {
			return transpiler.NilType{}
		}
		i = len(sig.Params) - 1 // stored as the element type
	}
	if typ := sig.Params[i].Type; typ != nil {
		return typ
	}
	return transpiler.NilType{}
}

// emitMethodCallWithVoidLambdaHint handles the unresolved-receiver-type-params
// sub-path of Section 4: the receiver's generic type params can't be resolved
// so we skip full expected-type threading, but we still pass void function
// expected types so lambda arguments can strip their return types. Part of A1 cont.
func (t *galaASTTransformer) emitMethodCallWithVoidLambdaHint(
	c callSrc,
	receiver ast.Expr,
	method string,
	methodMeta *transpiler.MethodMetadata,
	typeSubst typeSubstMap,
	recvType transpiler.Type,
) (ast.Expr, error) {
	var mArgs []ast.Expr
	var named []namedArg[ast.Expr]
	hasSpread := false
	params := methodParamList(methodMeta.Name, methodMeta)
	if err := checkMethodSpreads(c, methodMeta); err != nil {
		return nil, err
	}
	// `true` here filters to void function types only, avoiding leaked
	// unresolved type params in return types.
	unresolvedCtx := t.buildMethodCallContext(methodMeta, typeSubst, true)
	for i, arg := range c.args.list {
		v, extractErr := t.argContent(arg)
		if extractErr != nil {
			return nil, extractErr
		}
		if v.spread {
			hasSpread = true
		}
		name, _ := arg.name()
		idx := params.slotOf(i, name)
		expectedType := transpiler.Type(transpiler.NilType{})
		if idx >= 0 {
			expectedType = t.expectedArgType(unresolvedCtx, idx, v.spread)
		}
		expr, err := t.lowerArg(v, slot{typ: expectedType, open: true, tryThunk: isTryThunkArg(unresolvedCtx, len(c.args.list), methodParamIndex(methodMeta, idx), v.spread, expectedType)}, false)
		if err != nil {
			return nil, err
		}
		if name != "" {
			named = append(named, namedArg[ast.Expr]{name, expr})
			continue
		}
		mArgs = append(mArgs, expr)
	}
	fun := &ast.SelectorExpr{X: receiver, Sel: ast.NewIdent(method)}
	if len(named) > 0 {
		return t.handleNamedArgsMethodCall(fun, receiver, mArgs, named, hasSpread, methodMeta, recvType, typeSubst, c)
	}
	return &ast.CallExpr{Fun: fun, Args: mArgs, Ellipsis: ellipsisPos(hasSpread)}, nil
}

// emitMethodCallWithFullTypes handles the concrete-receiver sub-path of
// Section 4: transform positional and named arguments with full expected-type
// threading, then dispatch through named-args / default-args fillers. Part of
// A1 cont.
func (t *galaASTTransformer) emitMethodCallWithFullTypes(
	c callSrc,
	receiver ast.Expr,
	method string,
	methodMeta *transpiler.MethodMetadata,
	typeSubst typeSubstMap,
	recvTypeParams []string,
	recvType transpiler.Type,
) (ast.Expr, error) {
	var mArgs []ast.Expr
	mNamedArgs := make(map[string]ast.Expr)
	if err := checkMethodSpreads(c, methodMeta); err != nil {
		return nil, err
	}
	hasSpread := false
	argIdx := 0
	// A receiver of a certain type settles its type parameters
	// (methodSettledResult).
	recvSettled := t.withReceiverSettled(nil, receiver, recvTypeParams)
	for _, arg := range c.args.list {
		v, extractErr := t.argContent(arg)
		if extractErr != nil {
			return nil, extractErr
		}
		if v.spread {
			hasSpread = true
		}
		if argName, _ := arg.name(); argName != "" {
			resolvedMethodCtx := t.buildMethodCallContext(methodMeta, typeSubst, false)
			resolvedMethodCtx.recvTypeParams = recvTypeParams
			if cerr := t.checkSendableNamedArg(resolvedMethodCtx, argName, v); cerr != nil {
				return nil, cerr
			}
			expectedType := t.resolveNamedArgExpectedType(resolvedMethodCtx, argName)
			pi := slices.Index(methodMeta.ParamNames, argName)
			if v.spread {
				// checkSpreads reports a spread at another parameter.
				expectedType = namedSpreadType(expectedType, len(methodMeta.ParamTypes), methodMeta.Variadic, pi)
			}
			s := typedSlot(expectedType)
			s.settledResult = t.methodSettledResult(methodMeta, recvTypeParams, recvSettled, pi)
			s.written = !v.spread && t.writesMethodSlot(methodMeta, recvTypeParams, pi)
			s.tryThunk = isTryThunkArg(resolvedMethodCtx, len(c.args.list), pi, v.spread, expectedType)
			expr, err := t.lowerArg(v, s, false)
			if err != nil {
				return nil, err
			}
			mNamedArgs[argName] = expr
		} else {
			resolvedMethodCtx := t.buildMethodCallContext(methodMeta, typeSubst, false)
			resolvedMethodCtx.recvTypeParams = recvTypeParams
			if cerr := t.checkSendableArg(resolvedMethodCtx, argIdx, v); cerr != nil {
				return nil, cerr
			}
			expectedType := t.expectedArgType(resolvedMethodCtx, argIdx, v.spread)
			s := typedSlot(expectedType)
			pi := methodParamIndex(methodMeta, argIdx)
			s.settledResult = t.methodSettledResult(methodMeta, recvTypeParams, recvSettled, pi)
			s.written = !v.spread && t.writesMethodSlot(methodMeta, recvTypeParams, pi)
			s.tryThunk = isTryThunkArg(resolvedMethodCtx, len(c.args.list), pi, v.spread, expectedType)
			expr, err := t.lowerArg(v, s, false)
			if err != nil {
				return nil, err
			}
			mArgs = append(mArgs, expr)
			argIdx++
		}
	}
	methodFun := &ast.SelectorExpr{X: receiver, Sel: ast.NewIdent(method)}
	al, ac := c.anchor().start()
	// A spread was placed by checkMethodSpreads.
	if len(mNamedArgs) == 0 && !hasSpread && !methodMeta.GoDeclared {
		if err := methodParamList(methodMeta.Name, methodMeta).checkPositional(len(mArgs), al, ac); err != nil {
			return nil, err
		}
	}
	if len(mNamedArgs) > 0 {
		return t.handleNamedArgsMethodCall(methodFun, receiver, mArgs, sortedNamedArgs(mNamedArgs), hasSpread, methodMeta, recvType, typeSubst, c)
	}
	if len(methodMeta.DefaultExprs) > 0 && len(mArgs) < len(methodMeta.ParamTypes) {
		filled, err := t.fillDefaultArgsMethod(receiver, mArgs, methodMeta, recvType, typeSubst, al, ac)
		if err != nil {
			return nil, err
		}
		return &ast.CallExpr{Fun: methodFun, Args: filled, Ellipsis: ellipsisPos(hasSpread)}, nil
	}
	return &ast.CallExpr{Fun: methodFun, Args: mArgs, Ellipsis: ellipsisPos(hasSpread)}, nil
}

// ownGoTypeConversion reports whether a call of typeName, whose GALA
// metadata is meta, with nargs arguments is a Go conversion to a type of the
// package's own .go files: a bare name of one, called on a single argument
// that is no spread, whose metadata holds the methods GALA gives it but no
// fields and no companion Apply. Go has no constructors, so the call converts,
// as it does in main and test, whose own Go types have no metadata under the
// package's name for the call to find (#1447).
func (t *galaASTTransformer) ownGoTypeConversion(typeName string, meta *transpiler.TypeMetadata, nargs int, spread bool) bool {
	return nargs == 1 && !spread && t.isOwnGoType(typeName) && meta != nil &&
		len(meta.FieldNames) == 0 && meta.Methods["Apply"] == nil
}

// convertsToGoTypeWithGalaMethods reports whether a call of fun, a type of an
// imported package whose metadata is meta, on arg is a Go conversion, as
// ownGoTypeConversion does for the package's own types: hand-written Go
// declares the type, and GALA only gives it methods. A generic one converts
// with its type arguments written, and a struct only from what may be a struct.
func (t *galaASTTransformer) convertsToGoTypeWithGalaMethods(fun ast.Expr, meta *transpiler.TypeMetadata, arg ast.Expr) bool {
	data := t.goDataWithGalaMethods(fun, meta)
	if _, written := splitCallFunTypeArgs(fun); data != nil && len(data.TypeParams) > 0 && len(written) == 0 {
		return false
	}
	return data != nil && (data.Kind != "struct" || !t.noStructConvertsFrom(t.getExprTypeName(arg)))
}

// goDataWithGalaMethods is the Go type info of the type fun names, whose
// metadata is meta, when hand-written Go declares it and GALA only gives it
// methods; nil otherwise.
func (t *galaASTTransformer) goDataWithGalaMethods(fun ast.Expr, meta *transpiler.TypeMetadata) *transpiler.GoTypeData {
	_, name := extractTypeNameFromExpr(fun)
	if t.goTypeInfo == nil || name == "" || meta == nil || meta.IsSealed || len(meta.FieldNames) > 0 ||
		declaredInGala(meta) || goDeclared(meta) || t.isLocalTypeName(name) {
		return nil
	}
	if data := t.goTypeInfo.GetTypeData(t.goTypeKey(name)); data != nil {
		return data
	}
	return t.dotImportedGoTypeWithGalaMethods(name)
}

// recordsConversionTo reports whether the type of a conversion to fun, a Go
// type whose metadata is meta and that GALA gives methods, is recorded. It is
// not where a program that leaves it open would change with it: a function
// type is not seen to be one, so its value would be wrapped for a `func() T`
// parameter, and `==` would call an Equal of the type's own, not Go's `==`.
func (t *galaASTTransformer) recordsConversionTo(fun ast.Expr, meta *transpiler.TypeMetadata) bool {
	data := t.goDataWithGalaMethods(fun, meta)
	if data == nil || data.Methods["Equal"] != nil || meta.Methods["Equal"] != nil {
		return false
	}
	_, isFunc := data.Underlying.(transpiler.FuncType)
	return !isFunc
}

// goTypeGivenMethods is the Go type info of the type expr names, type
// arguments aside, where GALA gives a type declared in Go methods; nil for
// any other, and for a value.
func (t *galaASTTransformer) goTypeGivenMethods(expr ast.Expr) *transpiler.GoTypeData {
	base, _ := splitCallFunTypeArgs(ast.Unparen(expr))
	switch b := base.(type) {
	case *ast.Ident:
		if t.shadowingScope(b.Name) != nil {
			return nil
		}
	case *ast.SelectorExpr:
		if !t.isImportIdent(b.X) {
			return nil
		}
	default:
		return nil
	}
	return t.goDataWithGalaMethods(base, t.getTypeMeta(t.getBaseTypeName(base)))
}

// tryTransformCompanionApplyOrStructCtor handles Section 10 of the call
// dispatcher. When the call target is a registered type with either:
//
//  1. field count matching positional args → emit a struct composite literal
//  2. an Apply method on its companion    → rewrite as either
//     `TypeName_Apply[typeArgs](receiver, args...)` (generic) or
//     `Type{}.Apply(args)` (non-generic)
//  3. no Apply but a struct layout        → emit a struct composite literal
//     with any extra positional args dropped
//
// Also handles type-parameter inference for generic Apply paths from both
// argument types (unification) and the enclosing function's return
// type. Returns handled=false if the type is not known, so the
// caller can fall through to the later sections. list is the call's
// arguments as written: a spread among them fills Apply's variadic parameter
// only (checkSpreads), and the Apply call keeps it.
//
// Extracted from transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) tryTransformCompanionApplyOrStructCtor(
	fun ast.Expr,
	typeName string,
	args []ast.Expr,
	list argsSrc,
	slotType transpiler.Type,
	settled map[string]bool,
	line, col int,
) (handled bool, result ast.Expr, err error) {
	spread := slices.ContainsFunc(list.list, argSrc.spread)
	// Tuple → TupleN arity rewrite for the bare positional constructor.
	// Routes through the unified helper (B2) so every site agrees. Without
	// this rewrite, `Tuple(a, b, c)` falls through to the Apply path and
	// emits a 2-field literal `Tuple{V1, V2}`, dropping the third arg.
	// Only applies when no explicit type args were given (bare ident or
	// qualified selector); explicit type args have already been resolved
	// to the right arity by transformType.
	if n := len(args); n >= 3 && n <= 10 && isStdTupleIdent(fun) {
		typeName, _ = transpiler.TupleArityName(n)
		fun = t.rewriteStdTupleIdent(fun, n)
	}

	// A type declared further down converts and constructs as one declared
	// above does.
	defer t.bindForwardAliases(typeName)()

	origTypeName := typeName
	typeMeta, resolvedTypeMeta := t.getTypeMetaResolved(typeName)
	if typeMeta == nil {
		if lit, ok, err := t.goAliasStructLiteral(fun, args, spread, line, col); ok || err != nil {
			return ok, lit, err
		}
		return false, nil, nil
	}
	if t.ownGoTypeConversion(typeName, typeMeta, len(args), spread) {
		// An own Go alias of a struct builds the struct from a value no
		// struct converts from, as it does without the metadata.
		if lit, ok, err := t.goAliasStructLiteral(fun, args, spread, line, col); ok || err != nil {
			return ok, lit, err
		}
		return true, &ast.CallExpr{Fun: fun, Args: args}, nil
	}
	// Update typeName to resolved name for subsequent lookups.
	typeName = resolvedTypeMeta

	resolvedTypeName := t.resolveStructTypeName(typeName)

	// A type alias naming a non-struct is a conversion target, not a
	// construction target: `Millis(v)` for `type Millis int64` emits the Go
	// conversion `Millis(v)`, the same form as `int64(v)`. An alias naming a
	// struct falls through to the construction paths below, since its resolved
	// name carries the struct's fields.
	if _, isAlias := t.lookupTypeAlias(typeName); isAlias && len(args) == 1 && len(t.structFields[resolvedTypeName]) == 0 {
		return true, &ast.CallExpr{Fun: fun, Args: args}, nil
	}
	// An alias called on a value of the type it names is a conversion too,
	// whatever that type is: `Figure(Dot())` for `type Figure Shape`. Read as
	// a construction it would map the value onto the struct's first field.
	if target, isAlias := t.lookupTypeAlias(origTypeName); isAlias && len(args) == 1 {
		want := stripPackagePrefix(t.followAliasChain(target).BaseName())
		if got := t.getExprTypeName(args[0]); !got.IsNil() && want != "" && stripPackagePrefix(t.followAliasChain(got).BaseName()) == want {
			return true, &ast.CallExpr{Fun: fun, Args: args}, nil
		}
	}
	// Any other call through an alias whose named type has a companion Apply
	// constructs as a call of that type does: `ErrTry(f)` for
	// `type ErrTry Try[error]` is `Try[error](f)`.
	if call, ok, err := t.aliasCompanionApplyCall(fun, origTypeName, typeMeta, resolvedTypeName, args, list, slotType, line, col); ok || err != nil {
		return ok, call, err
	}

	methodMeta, hasApply := typeMeta.Methods["Apply"]

	// Positional struct construction has priority over Apply: when arg count
	// equals field count, emit a struct literal directly.
	//
	// Exception: a sealed type's parent layout is synthetic (merged variant
	// fields plus a `_variant` discriminator) and is never a valid positional
	// construction target — callers construct sealed values through case
	// constructors or the companion Apply. Without this guard, calling a sealed
	// type that has an Apply method with an arg count that happens to equal the
	// synthetic field count (e.g. `Future[T](() => x, ec)` where the parent has
	// `state` + `_variant`) silently miscompiles into a wrong struct literal
	// instead of dispatching to Apply.
	if fields, structOk := t.structFields[resolvedTypeName]; structOk && len(args) == len(fields) &&
		t.positionalCallBuildsStructLiteral(typeMeta, fields, len(args)) {
		// Infer type args from positional arg types when the call site omitted
		// them. Without this, a generic struct like `Tuple(a, b)` emits
		// `Tuple{V1: a, V2: b}` — Go rejects the bare generic type.
		typedFun, err := t.inferTypeArgsFromPositionalArgs(fun, typeName, resolvedTypeName, fields, args, slotType, line, col)
		if err != nil {
			return true, nil, t.preferMissingFieldError(err, typeName, resolvedTypeName, fields, func(i int, _ string) bool { return i < len(args) }, line, col)
		}
		t.countFieldArgMismatches(typedFun, typeMeta.TypeParams, resolvedTypeName, fields, args, list)
		lit, err := t.buildStructLiteral(typedFun, typeName, resolvedTypeName, fields, args, false, settled, line, col)
		return true, lit, err
	}

	if !hasApply {
		// No Apply method. Still emit a struct literal if this is a known
		// struct layout — callers may supply a subset of fields.
		//
		// Not, however, when those fields belong to another package and are
		// private to it: a subset construction would map the arguments onto a
		// prefix of fields the caller cannot even name. That is how
		// `Array(1, 2, 3)` used to become `Array{root: 1, length: 2, depth: 3}`
		// rather than being reported as GALA-E0043.
		// Subset construction fills fields left to right, so it applies only
		// while there are at least as many fields as arguments. A call with
		// more arguments than fields is GALA-E0082 when the struct can be
		// constructed here at all; otherwise it is left unhandled and reported
		// by the type-used-as-constructor check, whose hint says why.
		fields, ok := t.structFields[resolvedTypeName]
		if ok && len(args) > len(fields) && !typeMeta.IsSealed && !t.positionalCtorIsUnavailable(typeMeta, fields, len(fields)) {
			if len(args) == 1 && !spread && t.convertsToGoTypeWithGalaMethods(fun, typeMeta, args[0]) {
				// Its type is recorded here, where fun is known to be the type:
				// later a bare name could be read as another's. Not one of a
				// default that names type parameters the call still binds.
				conversion := &ast.CallExpr{Fun: fun, Args: args}
				typ := t.astTypeToTranspilerType(fun)
				if t.recordsConversionTo(fun, typeMeta) && (t.loweringDefault == nil || !typeMentionsTypeParam(typ, t.loweringDefault.src.typeParams)) {
					t.exprTypeCache[conversion] = typ
				}
				return true, conversion, nil
			}
			return true, nil, structTooManyArgsError(origTypeName, fields, len(args), line, col)
		}
		if ok && t.positionalCallBuildsStructLiteral(typeMeta, fields, len(args)) {
			typedFun, err := t.inferTypeArgsFromPositionalArgs(fun, typeName, resolvedTypeName, fields, args, slotType, line, col)
			if err != nil {
				return true, nil, t.preferMissingFieldError(err, typeName, resolvedTypeName, fields, func(i int, _ string) bool { return i < len(args) }, line, col)
			}
			t.countFieldArgMismatches(typedFun, typeMeta.TypeParams, resolvedTypeName, fields, args, list)
			lit, err := t.buildStructLiteral(typedFun, typeName, resolvedTypeName, fields, args, true, settled, line, col)
			return true, lit, err
		}
		return false, nil, nil
	}

	// Apply path: verify the base expression is a type (not a variable).
	baseExpr, written := splitCallFunTypeArgs(fun)
	typeArgs := t.qualifyTypeExprs(written)

	isType := false
	if id, ok := baseExpr.(*ast.Ident); ok {
		if !t.isVal(id.Name) && !t.isVar(id.Name) {
			if !t.lookupTypeName(id.Name).IsNil() {
				isType = true
			}
		}
	} else if sel, ok := baseExpr.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok {
			if t.importManager.IsPackage(id.Name) || id.Name == registry.StdPackageName {
				isType = true
			}
		}
	}

	if !isType {
		return false, nil, nil
	}
	if spread {
		if err := methodParamList(origTypeName+".Apply", t.writtenApplyParams(methodMeta)).checkSpreads(list); err != nil {
			return true, nil, err
		}
	}

	isGeneric := methodMeta.IsGeneric || len(methodMeta.TypeParams) > 0

	// Infer type args from argument types and the slot type. A partial
	// list (`Mk[int](2, "c")` for `Mk[A, B]`) binds its leading type
	// parameters as written and has the rest inferred the same way.
	// A generic alias's written arguments are its own, not the leading ones of
	// the type it names, so they are left as written.
	_, viaAlias := t.lookupTypeAlias(origTypeName)
	var uninferred error
	// The type arguments the slot gives, spelled in the Go call as written
	// ones are: they settle a case's field defaults (`val s GM[float64] =
	// GOnly()`).
	var slotGiven map[string]transpiler.Type
	// Whether inference instantiated fun with every type argument: Go then
	// takes them as the transformer does, so they settle the defaults.
	inferredAll := false
	if len(typeArgs) < len(typeMeta.TypeParams) && !(viaAlias && len(typeArgs) > 0) {
		inferredMap := t.writtenTypeArgs(typeMeta.TypeParams, typeArgs)
		// The type of the slot the construction fills, matched against what
		// Apply returns, binds before the arguments do, so an untyped constant
		// takes the slot's type (`MkHalf(1)` as a `Half[int64, string]` is a
		// `MkHalf[int64, string]`), as for a struct (structLiteralType). A
		// result slot gives its type only to a construction that is the
		// result value (consumesSlotType), never to one bound to a `val` or
		// nested in the result.
		for tp, typ := range t.resultSlotTypeArgs(methodMeta.ReturnType, typeMeta.TypeParams, slotType) {
			if _, written := inferredMap[tp]; !written {
				inferredMap[tp] = typ
				if slotGiven == nil {
					slotGiven = map[string]transpiler.Type{}
				}
				slotGiven[tp] = typ
			}
		}
		// Then the Apply method's arguments, each against the parameter it
		// fills: the metadata a codec's Apply takes first is injected after
		// them. A spread last one is a slice of the variadic parameter's type
		// (checkSpreads has put it there). Untyped constants bind last and
		// widen, as in Go (constantsLast, widenConstBinding).
		params := t.writtenApplyParams(methodMeta)
		order, firstConst := constantsLast(args, t.isUntypedConstArg)
		var typed map[string]transpiler.Type
		for n, i := range order {
			if n == firstConst {
				// The constraints first, as for a function (argTypeArgs).
				t.inferFromConstraints(typeMeta.TypeParams, typeMeta.TypeParamConstraints, inferredMap)
				typed = maps.Clone(inferredMap)
			}
			arg := args[i]
			if pi := methodParamIndex(params, i); pi >= 0 {
				argType := t.getExprTypeName(arg)
				if argType != nil && !argType.IsNil() && !argType.IsAny() {
					paramType := params.ParamTypes[pi]
					if spread && i == len(args)-1 && isVariadicParam(len(params.ParamTypes), params.Variadic, i) {
						// The slice under a GALA alias or an Immutable.
						paramType = spreadArgType(paramType)
						argType = t.followAliasChain(unwrapValueMarkers(argType))
					}
					t.unifyGoParam(paramType, argType, typeMeta.TypeParams, inferredMap)
					if n >= firstConst {
						t.widenConstBinding(arg, paramType, typeMeta.TypeParams, typed, inferredMap)
					}
				}
			}
		}
		// The variant lookup scans every type, so it runs only once a
		// parameter is left open.
		var variant sealedVariant
		if len(inferredMap) < len(typeMeta.TypeParams) {
			variant = t.sealedVariantOf(typeName)
		}
		instantiated, missing := t.completeTypeArgs(baseExpr, typeMeta.TypeParams, typeArgs, inferredMap)
		// What is left open is a GALA error: the receiver would be emitted as
		// an uninstantiated `MkTag{}` (or a partial `Mk[int]{}`), which Go
		// cannot infer type arguments for. Not through a generic alias, which
		// is left as written.
		partialList := len(typeArgs) > 0
		switch {
		case missing == nil:
			fun = instantiated
			_, typeArgs = splitCallFunTypeArgs(fun)
			inferredAll = true
		case variant.parent != nil && (partialList || !viaAlias):
			return true, nil, t.uninferredVariantError(variant, "(...)", inferredMap, missing, line, col)
		case partialList:
			return true, nil, t.uninferredCallTypeArgError(line, col, baseExpr, methodMeta.ReturnType, typeMeta.TypeParams, inferredMap, missing, args)
		case !viaAlias:
			// Reported after the metadata injection below, whose error for a
			// codec call with no type argument (GALA-E0050) is the more
			// specific one.
			uninferred = t.uninferredCallTypeArgError(line, col, baseExpr, methodMeta.ReturnType, typeMeta.TypeParams, inferredMap, missing, args)
		}
	}
	// Inside a probe lowering, each typed argument is checked against the
	// type arguments the call has, written, injected from its slot (`Some[int]`
	// for `Some(x)` filling an `Option[int]`) or inferred
	// (countSlotArgMismatch). A generic alias's are its own, not the type's, an
	// Apply's own type parameters are not the type's, and arguments passed
	// by name need not be in parameter order.
	if t.mismatchProbes > 0 && !spread && !viaAlias && len(methodMeta.TypeParams) == 0 && !slices.ContainsFunc(list.list, argSrc.named) && len(typeArgs) == len(typeMeta.TypeParams) {
		bound := t.writtenTypeArgs(typeMeta.TypeParams, typeArgs)
		params := t.writtenApplyParams(methodMeta)
		for i, arg := range args {
			if pi := methodParamIndex(params, i); pi >= 0 {
				t.countSlotArgMismatch(params.ParamTypes[pi], arg, typeMeta.TypeParams, bound)
			}
		}
	}

	// Auto-inject StructMeta[T] when first Apply param is StructMeta[T] (the
	// typed interface from std/meta.gala).
	// Codec[Person](SnakeCase()) → prepend _StructMeta_Person{} before SnakeCase()
	// ValueMeta[T] is injected the same way for a value of any codec shape:
	// Value[Array[int]]() → prepend _ValueMeta_Array_int{}.
	if len(methodMeta.ParamTypes) > 0 {
		if kind := t.injectedMetaParam(methodMeta.ParamTypes[0]); kind != noInjectedMeta {
			if len(typeArgs) == 0 {
				// No metadata can be generated for a type nobody named.
				return true, nil, t.codecError(&structMetaConfig{rootName: origTypeName, line: line, col: col},
					fmt.Sprintf("the type argument of %s is not given; write %s[T](...)", origTypeName, origTypeName))
			}
			metaArg, err := t.injectedMetaTypeArg(methodMeta.ParamTypes[0], typeMeta, typeArgs, origTypeName, line, col)
			if err != nil {
				return true, nil, err
			}
			var injected []ast.Expr
			if kind == injectedValueMeta {
				injected, err = t.autoInjectValueMeta(args, metaArg, line, col)
			} else {
				injected, err = t.autoInjectStructMeta(args, methodMeta, []ast.Expr{metaArg}, line, col)
			}
			if err != nil {
				return true, nil, err
			}
			args = injected
		}
	}
	if uninferred != nil {
		return true, nil, uninferred
	}

	// Arguments left off the end take their declared defaults: a sealed
	// case's field defaults, or any companion Apply's parameter defaults. A
	// case's required field left out is reported as a struct's is.
	var variant sealedVariant
	if len(args) != len(methodMeta.ParamTypes) {
		variant = t.sealedVariantOf(typeName) // scans every type, so only on a mismatch
	}
	if len(args) < len(methodMeta.ParamTypes) && (len(methodMeta.DefaultExprs) > 0 || variant.parent != nil) ||
		len(args) > len(methodMeta.ParamTypes) && variant.parent != nil {
		var filled []ast.Expr
		var err error
		if variant.parent != nil {
			caseSettled := withSettledKeys(maps.Clone(settled), slotGiven)
			if inferredAll {
				caseSettled = withSettled(caseSettled, typeMeta.TypeParams)
			}
			filled, err = t.variantApplyArgs(fun, origTypeName, methodMeta, methodMeta.ParamNames, args, nil, caseSettled, line, col)
		} else {
			filled, err = t.fillDefaultArgsMethod(&ast.CompositeLit{Type: fun}, args, methodMeta, t.astTypeToTranspilerType(fun), nil, line, col)
		}
		if err != nil {
			return true, nil, err
		}
		args = filled
	}

	if isGeneric {
		// Generic Apply method: use standalone function form.
		fullName := typeName + "_Apply"
		var funExpr ast.Expr
		isStdType := hasStdPrefix(typeName)
		if !isStdType {
			resolvedType := t.lookupTypeName(typeName)
			isStdType = !resolvedType.IsNil() && resolvedType.GetPackage() == registry.StdPackageName
		}
		if isStdType {
			funExpr = t.stdIdent(stripStdPrefix(fullName))
		} else {
			funExpr = t.ident(fullName)
		}
		return true, &ast.CallExpr{
			Fun:      withTypeArgs(funExpr, typeArgs),
			Args:     append([]ast.Expr{&ast.CompositeLit{Type: fun}}, args...),
			Ellipsis: ellipsisPos(spread),
		}, nil
	}

	// Non-generic Apply method: call Apply on a freshly constructed instance.
	// A by-name constant takes the type the instance's type arguments give
	// it (`Try(5)` in a `Try[int64]` slot).
	// Not through an alias, whose type arguments are its own, not the type's.
	if !viaAlias {
		subst := map[string]transpiler.Type{}
		recvArgs := t.getReceiverTypeArgTypes(t.astTypeToTranspilerType(fun))
		for i, tp := range typeMeta.TypeParams {
			if i < len(recvArgs) {
				subst[tp] = recvArgs[i]
			}
		}
		t.fixConstThunks(args, typeMeta.TypeParams, func(i int) transpiler.Type {
			if pi := paramIndex(i, methodMeta.ParamTypes, methodMeta.Variadic); pi >= 0 {
				return methodMeta.ParamTypes[pi]
			}
			return nil
		}, subst)
	}
	receiver := &ast.CompositeLit{Type: fun}
	return true, &ast.CallExpr{
		Fun: &ast.SelectorExpr{
			X:   receiver,
			Sel: ast.NewIdent("Apply"),
		},
		Args:     args,
		Ellipsis: ellipsisPos(spread),
	}, nil
}

// aliasCompanionApplyCall lowers a call of the alias aliasName as a call of
// the type it names when that type has a companion Apply the call would
// reach, or is sealed: `ErrTry(f)` for `type ErrTry Try[error]` is
// `Try[error](f)`, and `Wrap[int](f)` for `type Wrap[T any] Try[T]` is
// `Try[int](f)`. An alias's own metadata carries the named type's fields but
// neither its methods nor that it is sealed, so read as itself the call would
// build a literal of those fields from the arguments: a thunk stored as the
// value, or a sealed parent that is none of its cases (`IntOpt(3)` for
// `type IntOpt Option[int]` read as None). Called as the named type, it goes
// to the Apply, or is reported as a call of a sealed type without one is.
// aliasMeta is the alias's metadata and resolvedTypeName the struct its
// fields are. A full positional call of a struct that is not sealed builds
// its literal through the alias as before; so does any call when the alias
// itself has an Apply. ok is false when the call is left to the caller.
func (t *galaASTTransformer) aliasCompanionApplyCall(
	fun ast.Expr,
	aliasName string,
	aliasMeta *transpiler.TypeMetadata,
	resolvedTypeName string,
	args []ast.Expr,
	list argsSrc,
	slotType transpiler.Type,
	line, col int,
) (ast.Expr, bool, error) {
	targetFun, targetName, targetMeta, ok, err := t.aliasApplyTarget(fun, aliasName, aliasMeta, line, col)
	if !ok || err != nil {
		return nil, err != nil, err
	}
	// Left to the alias's path so that the literal keeps the alias's spelling.
	if fields := t.structFields[resolvedTypeName]; !targetMeta.IsSealed && len(args) == len(fields) &&
		t.positionalCallBuildsStructLiteral(targetMeta, fields, len(args)) {
		return nil, false, nil
	}
	handled, call, err := t.tryTransformCompanionApplyOrStructCtor(targetFun, targetName, args, list, slotType, nil, line, col)
	if !handled && err == nil && targetMeta.IsSealed {
		return nil, true, t.aliasOfSealedError(aliasName, targetFun, targetMeta, line, col)
	}
	return call, handled, err
}

// aliasApplyTarget is the type the alias aliasName names, as the callee of a
// call of it (targetFun), when that type has a companion Apply: the named
// type with the alias's type arguments put in, written ones for its
// parameters or none at all, so that the call infers them as a call of the
// named type does. ok is false when the alias has an Apply of its own, the
// named type has none, or the alias's type arguments cannot be put in. A
// sealed named type without an Apply is an error: no call constructs it.
func (t *galaASTTransformer) aliasApplyTarget(fun ast.Expr, aliasName string, aliasMeta *transpiler.TypeMetadata, line, col int) (
	targetFun ast.Expr, targetName string, targetMeta *transpiler.TypeMetadata, ok bool, err error) {
	if !t.isTypeBaseExpr(fun) {
		// A method or value of the alias's name (`s.AppConfig()`).
		return nil, "", nil, false, nil
	}
	if qualifier, bare := splitPackageQualifier(aliasName); qualifier != "" && qualifier != t.packageName && t.packageDeclaresType(bare) {
		// `lib.Config` would be found as this package's own `type Config X`
		// by its bare name (lookupTypeAlias): not the alias called.
		return nil, "", nil, false, nil
	}
	target, isAlias := t.lookupTypeAlias(aliasName)
	if !isAlias {
		return nil, "", nil, false, nil
	}
	if _, own := aliasMeta.Methods["Apply"]; own || t.aliasChainHasOwnApply(target) {
		return nil, "", nil, false, nil
	}
	_, written := splitCallFunTypeArgs(fun)
	if len(aliasMeta.TypeParams) == 0 && len(written) > 0 {
		// Type arguments on an alias that takes none are reported on its
		// own path.
		return nil, "", nil, false, nil
	}
	target = t.followAliasChain(target)
	targetName = target.BaseName()
	targetMeta = t.getTypeMeta(targetName)
	if targetMeta == nil {
		return nil, "", nil, false, nil
	}
	if _, hasApply := targetMeta.Methods["Apply"]; !hasApply {
		if targetMeta.IsSealed {
			return nil, "", nil, false, t.aliasOfSealedError(aliasName, t.typeToExpr(target), targetMeta, line, col)
		}
		return nil, "", nil, false, nil
	}
	if _, again := t.lookupTypeAlias(targetName); again {
		// The named type's name also reads as an alias (`lib.Opt` found as
		// a local `type Opt lib.Opt[int]` by its bare name): calling it
		// would come back here.
		return nil, "", nil, false, nil
	}
	targetFun = t.typeToExpr(target)
	if params := aliasMeta.TypeParams; len(params) > 0 {
		named, isGeneric := t.aliasedStructType(target, params)
		switch {
		case !isGeneric:
			return nil, "", nil, false, nil
		case len(written) == 0 && aliasPassesParamsThrough(named, params):
			targetFun = t.typeToExpr(named.Base)
		case len(written) != len(params):
			// A partial list names alias parameters, not the named type's,
			// and an alias that fixes some of the named type's arguments
			// (`type FPair[B any] Triple[float64, B]`) cannot leave the rest
			// to the named type's inference without losing them. Too many
			// are reported on the alias's own path.
			return nil, "", nil, false, nil
		default:
			targetFun = t.typeToExpr(t.substituteInType(named, t.writtenTypeArgs(params, written)))
		}
	}
	return targetFun, targetName, targetMeta, true, nil
}

// aliasChainHasOwnApply reports whether an alias on the chain from target to
// the type it ends at declares an Apply of its own, which a call through the
// chain reaches before the named type's.
func (t *galaASTTransformer) aliasChainHasOwnApply(target transpiler.Type) bool {
	seen := make(map[string]bool)
	for name := target.BaseName(); !seen[name]; {
		seen[name] = true
		next, isAlias := t.lookupTypeAlias(name)
		if !isAlias {
			return false
		}
		if meta := t.getTypeMeta(name); meta != nil {
			if _, own := meta.Methods["Apply"]; own {
				return true
			}
		}
		name = next.BaseName()
	}
	return false
}

// aliasOfSealedError reports a call of the alias aliasName of a sealed type
// that no call constructs: as for the type itself (checkTypeUsedAsConstructor),
// but under the alias's name, which typeAsConstructorError would replace with
// the target's.
func (t *galaASTTransformer) aliasOfSealedError(aliasName string, targetFun ast.Expr, targetMeta *transpiler.TypeMetadata, line, col int) error {
	typeName, qualifiedName := extractTypeNameFromExpr(targetFun)
	return typeNotConstructorError(aliasName, t.constructorHintFor(typeName, qualifiedName, targetMeta), line, col, false)
}

// aliasPassesParamsThrough reports whether the alias's type parameters are
// the named type's arguments as they are, in order (`type Wrap[T any]
// Try[T]`), so that a call of the alias infers exactly what a call of the
// named type does.
func aliasPassesParamsThrough(named transpiler.GenericType, aliasParams []string) bool {
	if len(named.Params) != len(aliasParams) {
		return false
	}
	for i, p := range named.Params {
		if b, ok := p.(transpiler.BasicType); !ok || b.Name != aliasParams[i] {
			return false
		}
	}
	return true
}

// positionalCallBuildsStructLiteral reports whether a call of the struct type
// with nargs positional arguments builds a struct literal rather than going
// to the companion Apply (or being rejected). A full call does; a call with
// fewer arguments than fields does only when there is no Apply, and then
// takes the omitted fields' defaults. Neither does when the fields are
// private to another package, nor for a sealed parent: its layout is
// synthetic, and a literal of it is a value of none of its cases.
func (t *galaASTTransformer) positionalCallBuildsStructLiteral(typeMeta *transpiler.TypeMetadata, fields []string, nargs int) bool {
	if nargs == 0 || nargs > len(fields) || typeMeta.IsSealed || t.positionalCtorIsUnavailable(typeMeta, fields, nargs) {
		return false
	}
	_, hasApply := typeMeta.Methods["Apply"]
	return nargs == len(fields) || !hasApply
}

// buildStructLiteral emits a struct composite literal from positional args,
// wrapping immutable fields with NewImmutable as needed. When `truncate` is
// true, excess args are silently dropped (used when the arg count exceeds the
// field count); otherwise the caller is responsible for matching the counts.
// Extracted from transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) buildStructLiteral(typeExpr ast.Expr, typeName, resolvedTypeName string, fields []string, args []ast.Expr, truncate bool, settled map[string]bool, line, col int) (ast.Expr, error) {
	immutFlags := t.structImmutFields[resolvedTypeName]
	fieldTypes := t.structFieldTypes[resolvedTypeName]
	typeArgSubst := t.structTypeArgSubst(typeExpr, resolvedTypeName)
	var elts []ast.Expr
	for i, fieldName := range fields {
		if i >= len(args) {
			break
		}
		var valExpr ast.Expr
		if immutFlags != nil && i < len(immutFlags) && immutFlags[i] {
			valExpr = t.wrapImmutableFieldValue(args[i], fieldTypes[fieldName], typeArgSubst)
		} else {
			valExpr = args[i]
		}
		elts = append(elts, &ast.KeyValueExpr{
			Key:   ast.NewIdent(fieldName),
			Value: valExpr,
		})
	}

	// Positional construction fills fields left to right, so anything past
	// len(args) was omitted. `truncate` marks the under-filled call: it takes
	// each omitted field's declared default, and reports the ones that have
	// none. A full call (len(args) == len(fields)) omits nothing and skips
	// this entirely. See struct_defaults.go.
	if truncate {
		defaulted, err := t.fillOmittedStructFields(
			typeName, resolvedTypeName, fields,
			func(i int, _ string) bool { return i < len(args) },
			typeArgSubst, settled, line, col, true, nil)
		if err != nil {
			return nil, err
		}
		elts = append(elts, defaulted...)
	}

	return &ast.CompositeLit{Type: typeExpr, Elts: elts}, nil
}

// transformFunctionArgs handles Section 6 of the call dispatcher: walk the
// argument list, classify each argument as positional or named, and transform
// it with the correct expected type (for lambda parameter inference). Returns
// the positional args, named args map, and the hasSpread flag. Extracted from
// transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) transformFunctionArgs(
	fun ast.Expr,
	c callSrc,
	ctx *functionCallContext,
) (positional []ast.Expr, named map[string]ast.Expr, hasSpread bool, err error) {
	// The bindings lambdas make are the caller's to read.
	callCtx := *ctx
	defer func() { *ctx = callCtx }()
	named = make(map[string]ast.Expr)
	argIdx := 0
	args := c.args.list

	// A Go callee's parameters, for passing a Go call's results through
	// (spreadGoResultArg) and for naming a Try or Tuple passed where its plain
	// value is expected (checkGoResultGoArg).
	goSig := callCtx.goSig
	// Its parameter names, for a call passing an argument by name.
	var goParams paramList
	if goSig != nil && slices.ContainsFunc(args, argSrc.named) {
		goParams = goParamList("", goSig)
	}
	genericGo := goSig != nil && len(goSig.TypeParams) > 0
	var namedSpreads map[string]bool // the arguments passed by name that spread

	// The callee's function type as written, when it is a function value.
	var writtenFunc *transpiler.FuncType
	if len(args) > 0 && callCtx.funcMeta == nil && callCtx.applyMethodMeta == nil && goSig == nil && callCtx.structFieldExpectedTypes == nil {
		writtenFunc = t.writtenCalleeType(fun)
	}

	// The arguments of a generic Go function but its spreads, as lowered.
	var genericGoArgs []genericGoArg

	// lowerSlot lowers v, the argument filling parameter slotIdx of a Go
	// function or any positional argument, against that parameter.
	lowerSlot := func(v argValue, argName string, slotIdx int) (ast.Expr, error) {
		funcCallCtx := t.buildFuncCallContext(callCtx.funcMeta, callCtx.inferredTypeSubst, callCtx.goFuncParamTypes, callCtx.structFieldExpectedTypes)
		funcCallCtx.applyMethodMeta = callCtx.applyMethodMeta
		funcCallCtx.applyTypeSubst = callCtx.applyTypeSubst
		funcCallCtx.applyTypeParams = callCtx.applyTypeParams
		funcCallCtx.unboundStructTypeParams = callCtx.unboundStructTypeParams()
		funcCallCtx.structLiteral = callCtx.structLiteral
		place := argPlace{slot: slotIdx, name: argName}
		litField, literal := literalField(callCtx, place, v.spread)
		if writtenFunc != nil && argName == "" {
			// A function value: its parameters are read as written.
			if i := paramIndex(slotIdx, writtenFunc.Params, writtenFunc.Variadic); i >= 0 {
				if cerr := t.enforceBoundaryCaptures(writtenFunc.Params[i], v); cerr != nil {
					return nil, cerr
				}
			}
		} else if cerr := t.checkSendablePlace(callCtx, funcCallCtx, place, v); cerr != nil {
			return nil, cerr
		}
		expectedType := t.expectedArgType(funcCallCtx, slotIdx, v.spread)
		if callCtx.heldFunc && v.expr.ok() && t.isParenthesizedNil(v.expr) {
			// The nil function, not a thunk returning nil.
			expectedType = transpiler.NilType{}
		}
		field, retype, fieldSlot, valueOnly := t.literalFuncField(callCtx, slotIdx, litField, expectedType)
		if retype {
			expectedType = field
		} else if valueOnly {
			if own, ok := t.ownArgType(v); ok {
				expectedType = own
			}
		}
		switch {
		case v.spread && goSig != nil:
			// A Go callee's spread fills its variadic parameter only.
			expectedType = spreadArgType(goVariadicElem(goSig, slotIdx))
		case transpiler.IsUnusable(expectedType) && !v.spread:
			expectedType = t.goParamSlot(goSig, slotIdx, v.expr)
		}
		if genericGo && (t.readsGenericGoSlot(v, expectedType) || !v.spread && t.readsGenericGoSlot(v, goSigParamType(goSig, slotIdx))) {
			// The arguments lowered so far, each at its parameter, bind the
			// type parameters: those passed by name too.
			prior := positional
			if len(named) > 0 {
				prior = make([]ast.Expr, len(goParams.names))
				copy(prior, positional)
				for name, e := range named {
					// A spread is a slice, not the element its variadic
					// parameter is typed by; it binds nothing here.
					if j := goParams.slotOf(0, name); j >= 0 && !namedSpreads[name] {
						prior[j] = e
					}
				}
			}
			expectedType = t.genericGoLambdaSlot(goSig, slotIdx, prior, fun)
		}
		if !v.spread && !literal {
			expectedType = t.outerBoundArgSlot(v, expectedType, callCtx, slotIdx)
		}
		// The sole argument of Try(...) is its thunk: a Go call's error there is
		// the Failure itself (see tryThunkValue).
		// A literal's field is no Try thunk of the type's own Apply: a
		// fallible Go call there is reported as in a struct with no Apply.
		// In a Try[error] slot no type argument wrote (slotTryError), the
		// thunk is still a Try's: its call's error is the Failure.
		thunkSlot := expectedType
		if callCtx.slotTryError {
			thunkSlot = callCtx.applyMethodMeta.ParamTypes[0]
		}
		tryThunk := !literal && isTryThunkArg(funcCallCtx, len(args), slotIdx, v.spread, thunkSlot)
		lowerAs := func(typ transpiler.Type) (ast.Expr, error) {
			return t.lowerFunctionArg(v, typ, callCtx, funcParamIndex(callCtx.funcMeta, slotIdx), argPlace{slot: slotIdx, name: argName, fieldSlot: fieldSlot, valueOnly: valueOnly}, tryThunk)
		}
		var expr ast.Expr
		var aerr error
		if callCtx.funcMeta == nil && callCtx.applyMethodMeta == nil && !v.spread && transpiler.IsUnusable(expectedType) {
			expr, aerr = t.lowerOrTypeBy(func() (ast.Expr, error) { return lowerAs(expectedType) },
				func() transpiler.Type { return t.valueCalleeParam(fun, slotIdx) }, lowerAs)
		} else {
			expr, aerr = lowerAs(expectedType)
		}
		if aerr != nil {
			return nil, aerr
		}
		if tryThunk && callCtx.slotTryError {
			if cerr := t.checkSlotTryError(expr, v.at()); cerr != nil {
				return nil, cerr
			}
		}
		if !v.spread {
			if argName == "" {
				expr = t.spreadGoResultArg(goSig, len(args), expr)
			}
			if cerr := t.checkGoResultGoArg(goSig, slotIdx, expr, v.at()); cerr != nil {
				return nil, cerr
			}
			if genericGo {
				genericGoArgs = append(genericGoArgs, genericGoArg{expr, slotIdx, v.at()})
			}
		}
		return expr, nil
	}

	// An argument passed by name to a generic Go function whose lowering
	// reads its slot (a lambda, a placeholder lambda, or a thunk for a
	// parameter taking nothing and giving several results, see lowerSlot) is
	// lowered after every argument that does not, whatever order they are
	// written in: those bind the type parameters it is typed by.
	type deferredArg struct {
		v       argValue
		name    string
		slotIdx int
	}
	var deferred []deferredArg

	// A lambda may rebind a type parameter only untyped constants bind
	// (lowerLambdaOverWeakConst). A function argument lowered before it, over
	// that type parameter, took the constant's binding, which Go cannot unify
	// with the later one's (`g(0, (u) => u, (n) => toFloat(n))`): the
	// arguments from the first such one on are then lowered again with the
	// new binding. Each rerun follows a rebinding, so there are at most as
	// many as there are such type parameters.
	weakKeys := func() []string {
		return slices.Concat(slices.Collect(maps.Keys(callCtx.weakTypeParams)), slices.Collect(maps.Keys(callCtx.structWeakTypeParams)))
	}
	// readsWeakSlot reports whether the argument filling the parameter or
	// field of name argName, or else positional slot slot, takes a function
	// over a type parameter only untyped constants bind.
	readsWeakSlot := func(argName string, slot int) bool {
		var declared transpiler.Type
		if fm := callCtx.funcMeta; fm != nil {
			pi := funcParamIndex(fm, slot)
			if argName != "" {
				pi = slices.Index(fm.ParamNames, argName)
			}
			if pi >= 0 && pi < len(fm.ParamTypes) {
				declared = fm.ParamTypes[pi]
			}
		} else {
			if argName != "" {
				slot = -1
			}
			declared, _, _, _ = callCtx.ctorField(argPlace{slot: slot, name: argName})
		}
		if declared == nil {
			return false
		}
		declared, _ = transpiler.UnwrapSendable(declared)
		return t.resolveTranspilerTypeAsFuncType(declared) != nil && typeMentionsTypeParam(declared, weakKeys())
	}
	// lowerNamed lowers v, the argument arg passes by name to a GALA callee.
	lowerNamed := func(arg argSrc, v argValue, argName string) (ast.Expr, error) {
		// Named argument: resolve the expected type via struct-field lookup
		// first (supports generic struct construction), then function metadata,
		// then sealed-variant cases. The line/col is for the dot-import
		// ambiguity diagnostic in findSealedVariant — point at the named arg
		// itself so the error pins the exact call-site token rather than
		// the surrounding statement.
		argLine, argCol := arg.at().start()
		namedExpectedType, expErr := t.resolveNamedArgExpectedFuncType(fun, argName, callCtx, argLine, argCol)
		if expErr != nil {
			return nil, expErr
		}
		// The parameter the argument fills, -1 when the name is not one
		// of the GALA callee's parameters (or there is no GALA callee).
		paramIdx := -1
		if fm := callCtx.funcMeta; fm != nil {
			paramIdx = slices.Index(fm.ParamNames, argName)
		}
		if v.spread {
			// A named spread fills the variadic parameter with a whole
			// slice, as a positional one does (expectedArgType). One
			// naming another parameter is reported by checkSpreads, and
			// one naming a field by handleNamedArgsCall.
			if fm := callCtx.funcMeta; fm != nil {
				namedExpectedType = namedSpreadType(namedExpectedType, len(fm.ParamTypes), fm.Variadic, paramIdx)
			} else {
				namedExpectedType = transpiler.NilType{}
			}
		}

		boundaryCtx := callContext{funcMeta: callCtx.funcMeta, applyMethodMeta: callCtx.applyMethodMeta}
		if cerr := t.checkSendablePlace(callCtx, boundaryCtx, argPlace{slot: -1, name: argName}, v); cerr != nil {
			return nil, cerr
		}

		expr, aerr := t.lowerFunctionArg(v, namedExpectedType, callCtx, paramIdx, argPlace{slot: -1, name: argName}, false)
		if aerr != nil {
			return nil, aerr
		}
		return expr, nil
	}
	order := t.callLambdaOrder(c.args, &callCtx)
	var rerun *argsRerun
	for ai := 0; ; ai++ {
		if rerun != nil && len(weakKeys()) < len(rerun.weak) {
			// The arguments after the rebinding one are typed with the new
			// binding; those from the window's first on are lowered again
			// when the rebinding one came after it.
			var rebound []string
			for _, tp := range rerun.weak {
				_, fn := callCtx.weakTypeParams[tp]
				_, ctor := callCtx.structWeakTypeParams[tp]
				if !fn && !ctor {
					rebound = append(rebound, tp)
				}
			}
			switch {
			case ai-1 > rerun.from || len(order.early) > len(rerun.early):
				// The bindings are those the window started with, but the
				// rebound type parameters'.
				ai = rerun.from
				positional, argIdx, hasSpread = positional[:rerun.positional], rerun.argIdx, rerun.hasSpread
				named, namedSpreads = maps.Clone(rerun.named), maps.Clone(rerun.namedSpreads)
				deferred = deferred[:rerun.deferred]
				order.reset(rerun.early, rebound)
				rerun.restore()
				restoreSubstBut(callCtx.inferredTypeSubst, rerun.inferred, rebound)
				restoreSubstBut(callCtx.structTypeSubst, rerun.structSubst, rebound)
				restoreSubstBut(callCtx.applyTypeSubst, rerun.applySubst, rebound)
				rerun = nil
			case readsWeakSlot(rerun.name, rerun.argIdx):
				// The window's first argument rebound one and still reads
				// another a later argument may rebind. A rerun keeps the
				// one it rebound.
				keepBindings(rerun.inferred, callCtx.inferredTypeSubst, rebound)
				keepBindings(rerun.structSubst, callCtx.structTypeSubst, rebound)
				keepBindings(rerun.applySubst, callCtx.applyTypeSubst, rebound)
				rerun.weak = weakKeys()
			default:
				rerun = nil
			}
			t.rebindCtorFieldSlots(callCtx, rebound)
		}
		if ai >= len(args) {
			break
		}
		arg := args[ai]
		v, extractErr := t.argContent(arg)
		if extractErr != nil {
			return nil, nil, false, extractErr
		}
		if name, _ := arg.name(); rerun == nil && !v.spread && len(weakKeys()) > 0 && (readsWeakSlot(name, argIdx) || order.reorders(ai)) {
			rerun = &argsRerun{
				from: ai, name: name, weak: weakKeys(), restore: t.snapshotArgLowering(),
				positional: len(positional), argIdx: argIdx, hasSpread: hasSpread,
				named: maps.Clone(named), namedSpreads: maps.Clone(namedSpreads), deferred: len(deferred), early: maps.Clone(order.early),
				inferred: maps.Clone(callCtx.inferredTypeSubst), structSubst: maps.Clone(callCtx.structTypeSubst), applySubst: maps.Clone(callCtx.applyTypeSubst),
			}
		}
		if v.spread {
			hasSpread = true
		}

		// An argument passed by name to a Go function fills the parameter of
		// its name, and is typed as a positional argument there is.
		argName, _ := arg.name()
		slotIdx := argIdx
		if goSig != nil {
			slotIdx = goParams.slotOf(argIdx, argName)
		}
		byName := argName != "" && (goSig == nil || slotIdx < 0)
		// lower lowers the argument, or, for another j, a lambda it needs a
		// type argument of (lambdaOrder; none for a Go callee).
		lower := func(j int) (ast.Expr, error) {
			var expr ast.Expr
			var err error
			switch name, _ := args[j].name(); {
			case j == ai && byName:
				expr, err = lowerNamed(arg, v, argName)
			case j == ai:
				expr, err = lowerSlot(v, argName, slotIdx)
			default:
				w, werr := t.argContent(args[j])
				if werr != nil {
					return nil, werr
				}
				if name != "" {
					expr, err = lowerNamed(args[j], w, name)
				} else {
					expr, err = lowerSlot(w, "", order.args[j].slot)
				}
			}
			if err == nil {
				t.bindFromLoweredLambda(&callCtx, &order, j, expr)
			}
			return expr, err
		}
		if byName {
			expr, aerr := order.lower(ai, lower)
			if aerr != nil {
				return nil, nil, false, aerr
			}
			named[argName] = expr
			continue
		}

		// Positional argument, or one passed by name to a Go function.
		if argName != "" && genericGo && !v.spread && t.readsGenericGoSlot(v, goSigParamType(goSig, slotIdx)) {
			deferred = append(deferred, deferredArg{v, argName, slotIdx})
			continue
		}
		expr, aerr := order.lower(ai, lower)
		if aerr != nil {
			return nil, nil, false, aerr
		}
		if argName != "" {
			named[argName] = expr
			if v.spread {
				if namedSpreads == nil {
					namedSpreads = make(map[string]bool)
				}
				namedSpreads[argName] = true
			}
			continue
		}
		positional = append(positional, expr)
		argIdx++
	}
	// In the order written: one deferred argument binds type parameters for a
	// later one, as positional arguments do.
	for _, l := range deferred {
		expr, aerr := lowerSlot(l.v, l.name, l.slotIdx)
		if aerr != nil {
			return nil, nil, false, aerr
		}
		named[l.name] = expr
	}
	if err := t.checkGenericGoInoutArgs(goSig, genericGoArgs, fun); err != nil {
		return nil, nil, false, err
	}
	return positional, named, hasSpread, nil
}

// genericGoArg is an argument of a generic Go function, written at at and
// lowered to expr, which fills the function's parameter slot.
type genericGoArg struct {
	expr ast.Expr
	slot int
	at   srcNode
}

// checkGenericGoInoutArgs checks each of args, those of the call of fun, a
// generic Go function of signature sig, whose parameter is a type parameter
// the call binds to a function type: the two must agree on which parameters
// are `inout` (checkInoutFuncSlot). The written type arguments and the
// arguments of other parameters bind it (`fs` in `slices.Insert(fs, 0, f)`),
// else the first argument with a type that fills it (`SliceOf(nil, f, g)`).
func (t *galaASTTransformer) checkGenericGoInoutArgs(sig *transpiler.GoFuncSignature, args []genericGoArg, fun ast.Expr) error {
	if len(args) == 0 || !t.inoutTypesSeen {
		return nil
	}
	paramOf := func(a genericGoArg) string {
		if typ := goSigParamType(sig, a.slot); !transpiler.IsUnusable(typ) {
			return typ.String()
		}
		return ""
	}
	for _, param := range sig.TypeParams {
		var fills []genericGoArg
		var others []ast.Expr // by parameter, nil for one not in it
		for _, a := range args {
			if paramOf(a) == param {
				fills = append(fills, a)
			} else {
				others = putArg(others, a)
			}
		}
		if len(fills) == 0 {
			continue
		}
		typeArgs := t.callSiteTypeArgs(&ast.CallExpr{Fun: fun})
		bound := t.inferGoSignatureTypeArgs(sig, others, typeArgs, false)[param]
		for i := 0; i < len(fills) && transpiler.IsUnusable(bound); i++ {
			// Each in turn at the first one's parameter, of the same type.
			first := genericGoArg{expr: fills[i].expr, slot: fills[0].slot}
			others = putArg(others, first)
			bound = t.inferGoSignatureTypeArgs(sig, others, typeArgs, false)[param]
		}
		slot := t.resolveTranspilerTypeAsFuncType(bound)
		if slot == nil {
			continue // an `any` holds functions of either kind
		}
		for _, a := range fills {
			if err := t.checkInoutFuncSlot(a.expr, *slot, a.at); err != nil {
				return err
			}
		}
	}
	return nil
}

// putArg puts a at its parameter in args, which it grows with nils.
func putArg(args []ast.Expr, a genericGoArg) []ast.Expr {
	if n := a.slot + 1 - len(args); n > 0 {
		args = append(args, make([]ast.Expr, n)...)
	}
	args[a.slot] = a.expr
	return args
}

// argsRerun is where transformFunctionArgs lowers its arguments again from
// (see its use): the argument's index and name, the type parameters only
// untyped constants bound then, and the state the lowering had.
type argsRerun struct {
	from, positional, argIdx, deferred int
	name                               string
	weak                               []string
	hasSpread                          bool
	named                              map[string]ast.Expr
	namedSpreads                       map[string]bool
	early                              map[int]ast.Expr
	inferred, structSubst, applySubst  typeSubstMap
	restore                            func()
}

// keepBindings copies the bindings of tps in subst into saved, a binding
// set a rerun restores (see restoreSubstBut).
func keepBindings(saved, subst typeSubstMap, tps []string) {
	if saved == nil || subst == nil {
		return
	}
	for _, tp := range tps {
		if typ, ok := subst[tp]; ok {
			saved[tp] = typ
		}
	}
}

// restoreSubstBut sets subst back to was, but for the bindings of rebound,
// which it keeps. A nil subst is left as is.
func restoreSubstBut(subst, was typeSubstMap, rebound []string) {
	if subst == nil {
		return
	}
	kept := make(typeSubstMap, len(rebound))
	for _, tp := range rebound {
		if typ, ok := subst[tp]; ok {
			kept[tp] = typ
		}
	}
	clear(subst)
	maps.Copy(subst, was)
	maps.Copy(subst, kept)
}

// snapshotArgLowering returns a function that drops what the lowerings of a
// call's arguments recorded since (see snapshotTrialLowering), and the
// arguments they recorded on the call's frame.
func (t *galaASTTransformer) snapshotArgLowering() func() {
	undo := t.snapshotTrialLowering()
	frame := t.topCallFrame()
	var recorded int
	if frame != nil {
		recorded = len(frame.args)
	}
	return func() {
		undo()
		if frame != nil {
			frame.args = frame.args[:recorded]
		}
	}
}

// rebindCtorFieldSlots types the fields of the generic struct or sealed case
// callCtx constructs afresh, after a lambda rebound rebound, type parameters
// only untyped constants bound: the struct's field slots, and the sealed
// parent's bindings, which a written type argument keeps apart from its
// Apply's. The rebinding is in the bindings ctorField types the slots with:
// Apply's for a sealed variant, the struct's for a struct literal, whose
// Apply's (inferred from its parameters under a partial type-argument list)
// take it in turn.
func (t *galaASTTransformer) rebindCtorFieldSlots(callCtx functionCallContext, rebound []string) {
	if callCtx.structTypeSubst != nil && callCtx.applyTypeSubst != nil {
		from, to := callCtx.applyTypeSubst, callCtx.structTypeSubst
		if callCtx.literalField() {
			from, to = to, from
		}
		for _, tp := range rebound {
			if typ, ok := from[tp]; ok && slices.Contains(callCtx.structTypeParams, tp) {
				to[tp] = typ
			}
		}
	}
	if len(callCtx.structTypeParams) > 0 && len(callCtx.structFieldDeclared) == len(callCtx.structFieldExpectedTypes) {
		copy(callCtx.structFieldExpectedTypes, t.structFieldSlots(callCtx.structFieldDeclared, callCtx.structTypeSubst, callCtx.structTypeParams))
	}
}

// structFieldSlots types the declared fields of a generic struct with subst,
// the bindings of its type parameters typeParams.
func (t *galaASTTransformer) structFieldSlots(declared []transpiler.Type, subst typeSubstMap, typeParams []string) []transpiler.Type {
	slots := make([]transpiler.Type, len(declared))
	for i, ft := range declared {
		if ft == nil {
			continue
		}
		// A generic Go function-type field is typed from its declaration
		// (goInstanceSlot): which type parameters stay open is read before
		// substituting.
		if slot, ok := t.goInstanceSlot(ft, subst, typeParams); ok {
			slots[i] = slot
			continue
		}
		slots[i] = t.substituteTranspilerTypeParams(ft, subst)
	}
	return slots
}

// outerBoundArgSlot is the slot of v, a positional argument of a companion
// Apply that neither writes nor so far infers a type argument, typed by the
// bindings the slot the call fills gives where expected leaves them open:
// `func() U` for run(f) in `Try(run(f))` returning a Try[U]. Only an argument
// that calls a generic GALA function gets it, which reads the slot to tell a
// function value of its parameter's own type from a by-name value
// (ofDeclaredFuncType); any other keeps expected.
func (t *galaASTTransformer) outerBoundArgSlot(v argValue, expected transpiler.Type, callCtx functionCallContext, slotIdx int) transpiler.Type {
	// A struct literal's slots are its fields, not Apply's parameters.
	mm := callCtx.applyMethodMeta
	if mm == nil || callCtx.structLiteral || len(callCtx.applyTypeSubst) > 0 || !transpiler.ContainsUnusable(expected) || !v.expr.ok() {
		return expected
	}
	call, ok := patExpr{exprSrc: v.expr}.callPattern()
	if !ok || call.head.hasCases() {
		return expected
	}
	name := call.head.primaryIdent()
	if name == "" || t.shadowingScope(name) != nil {
		return expected
	}
	if fm := t.getFunction(name); fm == nil || len(fm.TypeParams) == 0 {
		return expected
	}
	// The parameter names none of Apply's own type parameters, which the
	// slot cannot bind.
	i := methodParamIndex(mm, slotIdx)
	if i < 0 || i >= len(mm.ParamTypes) || typeMentionsTypeParam(mm.ParamTypes[i], mm.TypeParams) {
		return expected
	}
	fromSlot := t.resultSlotTypeArgs(mm.ReturnType, callCtx.applyTypeParams, callCtx.slotType)
	if len(fromSlot) == 0 {
		return expected
	}
	// Each binding is the slot's own type, no interface: a wider slot
	// (`Try[Stringer]`) says nothing of what the inner call returns. An `any`
	// binding, the one an open slot holds too, concreteFuncSlot rejects below;
	// a Go type this file has no information on may be an interface too.
	named := map[string]bool{}
	t.collectReferencedParams(mm.ParamTypes[i], callCtx.applyTypeParams, named)
	for tp := range named {
		b, ok := fromSlot[tp]
		if !ok || t.isInterfaceType(b) || t.isGoTypeWithoutInfo(b) {
			return expected
		}
	}
	// Only a plain function slot (a thunk): a Sendable one (Future's body)
	// runs its argument elsewhere, so the inner call stays inside it.
	if bound := t.substituteTranspilerTypeParams(mm.ParamTypes[i], fromSlot); t.concreteFuncSlot(bound) {
		return bound
	}
	return expected
}

// lowerFunctionArg lowers one argument of a regular call (see lowerArg). For a
// generic struct or sealed-variant constructor, an argument whose lowering
// depends on its slot type (a lambda, a placeholder lambda, or an if/match of
// lambdas) first has the constructor's still-unbound type parameters masked out
// of that type (see genericCtorLambdaExpectation). paramIdx is the parameter
// of the GALA callee the argument fills, -1 when there is none.
func (t *galaASTTransformer) lowerFunctionArg(
	v argValue,
	expected transpiler.Type,
	callCtx functionCallContext,
	paramIdx int,
	at argPlace,
	tryThunk bool,
) (ast.Expr, error) {
	strict := false
	if len(callCtx.unboundStructTypeParams()) > 0 &&
		(v.lambda.ok() || t.needsExpectedType(v.expr) || t.isPlaceholderLambdaArg(v.expr, expected)) {
		expected, strict = t.genericCtorLambdaExpectation(expected, callCtx)
	}
	switch {
	case v.lambda.ok():
		if masked, ok := t.unboundParamLambdaExpectation(expected, callCtx, paramIdx, callCtx.untypedLambdaTypeParams); ok {
			expected, strict = masked, true
		}
	case t.isPlaceholderLambdaArg(v.expr, expected) && !placeholderInCallArg(v.expr):
		if masked, ok := t.unboundParamLambdaExpectation(expected, callCtx, paramIdx, callCtx.untypedLambdaTypeParams); ok {
			expected, strict = masked, true
		}
	case t.isPlaceholderLambdaArg(v.expr, expected):
		// A `_` in a nested call's argument: typed from the parameter it
		// fills when that says (`double(_)`, #1566), else left as it was.
		if masked, ok := t.unboundParamLambdaExpectation(expected, callCtx, paramIdx, callCtx.untypedPlaceholderTypeParams); ok {
			if typed, ok := t.typePlaceholderFromUse(v.expr, callCtx.funcMeta.ParamTypes[paramIdx], masked, callCtx.untypedPlaceholderTypeParams); ok {
				expected = typed
			}
		}
	}
	s := slot{typ: expected, open: callCtx.typeArgPlaceholders, tryThunk: tryThunk, valueOnly: at.valueOnly}
	s.written = !v.spread && t.writesArgSlot(callCtx, paramIdx, at)
	if callCtx.funcMeta != nil && paramIdx >= 0 && paramIdx < len(callCtx.funcMeta.ParamTypes) {
		s.declared = callCtx.funcMeta.ParamTypes[paramIdx]
		s.declaredResults = t.declaredThunkResults(s.declared, callCtx)
		s.callSlot = callCtx.slotType
		s.bound = s.open && !slices.ContainsFunc(callCtx.funcMeta.TypeParams, func(tp string) bool {
			typ := callCtx.inferredTypeSubst[tp]
			return (typ == nil || callCtx.placeholderTypeParams[tp] && typ.IsAny()) && typeMentionsTypeParam(s.declared, []string{tp})
		})
	}
	// A companion Apply whose type parameters its slot all binds (Try[U]
	// binds Try's T to U) leaves only the enclosing declaration's in typ.
	if callCtx.applyMethodMeta != nil && len(callCtx.applyTypeParams) > 0 && !s.open &&
		len(unboundTypeParams(callCtx.applyTypeParams, callCtx.applyTypeSubst)) == 0 && t.namesOnlyEnclosingTypeParams(expected) {
		s.enclosingTypeParams = true
	}
	// Read only by a placeholder lambda filling the slot (knownPlaceholderResult).
	if !v.lambda.ok() && t.isPlaceholderLambdaArg(v.expr, expected) {
		s.settledResult = t.settledFuncResult(callCtx, paramIdx, at)
	}
	// Read only by a lambda's wildcard parameter (`(z _)`, see lowerLambda),
	// for the argument's lambda or one in a parenthesized value.
	s.fixedParams = t.declaredFixedParams(callCtx, paramIdx)
	// A parameter `f func(A) B` (or `Sendable[func(A) B]`, positional or
	// named) whose type parameters no other argument binds has no expected
	// type (see funcSlotType), but it still takes a function with one result.
	if transpiler.IsUnusable(expected) && len(callCtx.inferredTypeSubst) == 0 {
		if ft := t.unboundFuncParam(callCtx.funcMeta, paramIdx); ft != nil && len(ft.Results) == 1 {
			s.funcResult = maskTypeParamResults(ft.Results, callCtx.funcMeta.TypeParams)[0]
		}
	}
	lower := func() (ast.Expr, error) {
		return t.lowerArg(v, s, strict)
	}
	if v.lambda.ok() || t.probesAsLambda(callArg{expr: v.expr, spread: v.spread}, expected) {
		// The parameter of a generic function, or the field of a generic
		// struct or sealed case, the lambda (or placeholder lambda, `_ *
		// 2.5`) fills, with the call's bindings and those only untyped
		// constants make.
		var declared transpiler.Type
		var weak map[string]transpiler.Type
		var subst typeSubstMap
		if len(callCtx.weakTypeParams) > 0 && paramIdx >= 0 && paramIdx < len(callCtx.funcMeta.ParamTypes) {
			declared, weak, subst = callCtx.funcMeta.ParamTypes[paramIdx], callCtx.weakTypeParams, callCtx.inferredTypeSubst
		} else if len(callCtx.structWeakTypeParams) > 0 {
			declared, _, subst, _ = callCtx.ctorField(at)
			weak = callCtx.structWeakTypeParams
		}
		// Only a slot that is the declared one with the call's bindings:
		// each lowering substitutes them afresh, since a probe changes them
		// (see lowerLambdaOverWeakConst).
		if declared != nil && subst != nil {
			param, _ := transpiler.UnwrapSendable(declared)
			if t.substituteTranspilerTypeParams(param, subst).String() == expected.String() {
				return t.lowerLambdaOverWeakConst(param, weak, subst, func() (ast.Expr, error) {
					s.typ = t.substituteTranspilerTypeParams(param, subst)
					return lower()
				})
			}
		}
	}
	if !t.isGenericMethodValue(v.expr) {
		return lower()
	}
	// A method value of a method with type parameters of its own takes
	// them from its slot, never from the callee's own left unbound there:
	// a generic function's, a generic struct or variant's, or a companion
	// Apply's type's.
	unbound := callCtx.unboundStructTypeParams()
	if callCtx.funcMeta != nil {
		for _, tp := range callCtx.funcMeta.TypeParams {
			if _, isBound := callCtx.inferredTypeSubst[tp]; !isBound {
				unbound = append(unbound, tp)
			}
		}
	}
	for _, tp := range callCtx.applyTypeParams {
		if _, isBound := callCtx.applyTypeSubst[tp]; !isBound {
			unbound = append(unbound, tp)
		}
	}
	return withCalleeTypeParams(t, unbound, lower)
}

// withCalleeTypeParams runs lower with names, the type parameters of the
// callee whose argument is being lowered that the call leaves unbound, as
// t.calleeTypeParams: a method value's slot may name them (`func(int) U` for
// `xs.Map(b.Make)`), and none is a type that slot gives (see
// bindMethodValueTypeArgs), even when the enclosing declaration has a type
// parameter of the same name.
func withCalleeTypeParams[T any](t *galaASTTransformer, names []string, lower func() (T, error)) (T, error) {
	prev := t.calleeTypeParams
	t.calleeTypeParams = names
	defer func() { t.calleeTypeParams = prev }()
	return lower()
}

// unboundFuncParam is the function type of parameter paramIdx of the GALA
// function fm — through an alias of a function type or the `Sendable`
// boundary marker — when its parameters name fm's type parameters, so that
// with no type argument bound it gives no expected type: a lambda filling it
// binds them. Nil otherwise, and for paramIdx -1.
func (t *galaASTTransformer) unboundFuncParam(fm *transpiler.FunctionMetadata, paramIdx int) *transpiler.FuncType {
	if fm == nil || paramIdx < 0 || paramIdx >= len(fm.ParamTypes) {
		return nil
	}
	param, _ := transpiler.UnwrapSendable(fm.ParamTypes[paramIdx])
	if ft := t.aliasedFuncType(param); ft != nil && funcTypeParamsMentionTypeParams(ft.Params, fm.TypeParams) {
		return ft
	}
	return nil
}

// isPlaceholderLambdaArg reports whether e, filling a slot of type
// slotType, lowers to a placeholder lambda (`_ * 10` against a function type,
// see tryRewriteAsPlaceholderLambda), so its slot type is a lambda's. Its
// `_` are counted as tryRewriteAsPlaceholderLambda counts them, nested call
// arguments included (`double(_)`): one a nested call's own function-typed slot
// takes (`compose(_ + 1, show)`) lowers there, and the slot's type arguments
// then bind from the value it produces. A bare lambda or partial function,
// which transformArgument lowers first, has none: the count skips lambdas and
// case clauses.
func (t *galaASTTransformer) isPlaceholderLambdaArg(e exprSrc, slotType transpiler.Type) bool {
	return e.ok() && t.resolveTranspilerTypeAsFuncType(slotType) != nil && countPlaceholders(e) > 0
}

// resolveNamedArgExpectedFuncType looks up the expected type for a named
// argument so the value expression can be transformed with the right
// expectation. For lambda arguments this is what gives them their parameter
// types; for non-lambda arguments (e.g. nested generic method calls) the
// expected type drives downstream type-param inference via the
// expectedArgTypes stack — without it, a generic call like
// `errOpt.Map((e) => e.Error())` whose lambda body's return type is locally
// unresolvable falls back to U=any. Tries struct-field-type resolution first
// (with generic type-param substitution for generic struct construction),
// then falls back to function metadata param names, then to sealed-variant
// case constructors. Returns NilType when no expected type can be
// determined. The error return propagates an ambiguous-dot-import diagnostic
// from the sealed-variant lookup (see findSealedVariant); other failure
// modes here surface as NilType so the caller can still transform the
// value expression without an expected type. Extracted from
// transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) resolveNamedArgExpectedFuncType(fun ast.Expr, argName string, callCtx functionCallContext, line, col int) (transpiler.Type, error) {
	// Step 1: struct-field lookup — handles lambdas passed as named struct args
	// AND non-lambda named args (so the call-site expected type can drive
	// inference of nested generic method calls).
	if callCtx.structFieldExpectedTypes != nil {
		if funcName := t.extractFuncName(fun); funcName != "" {
			_, resolvedTypeName := t.getTypeMetaResolved(funcName)
			if resolvedTypeName != "" {
				resolved := t.resolveStructTypeName(resolvedTypeName)
				if fieldTypes, ok := t.structFieldTypes[resolved]; ok {
					if rawType, ok := fieldTypes[argName]; ok && rawType != nil && !rawType.IsNil() {
						// The construction call infers the type arguments it
						// leaves unbound (structCtorTypeSubst), so a function or
						// tuple field still naming one keeps its slot. A
						// `Sendable[F]` field is F, as for a parameter.
						rawType, _ = transpiler.UnwrapSendable(rawType)
						if slotType := t.structFieldSlot(rawType, callCtx.structTypeSubst, callCtx.unboundStructTypeParams(), true); slotType != nil {
							return slotType, nil
						}
						return transpiler.NilType{}, nil
					}
				}
			}
		}
	}

	// Step 1b: a Go struct's function-typed field (directly or through a Go
	// named function type), so a lambda passed for it gets its parameter
	// types. Only for a non-generic struct, whose field types need no type
	// arguments substituted.
	if fn, ok := t.goStructFuncField(callCtx.goStruct, argName); ok {
		return fn, nil
	}

	// Step 2: function metadata lookup — handles lambdas passed as named
	// function-call args when the function has named parameters. Returns the
	// declared param type with the call's type arguments substituted, as for a
	// positional argument.
	if callCtx.funcMeta != nil && len(callCtx.funcMeta.ParamNames) > 0 {
		for i, paramName := range callCtx.funcMeta.ParamNames {
			if paramName == argName && i < len(callCtx.funcMeta.ParamTypes) {
				// A `Sendable[F]` parameter is F, as for a positional
				// argument (sendableInnerExpected).
				param, sendable := transpiler.UnwrapSendable(callCtx.funcMeta.ParamTypes[i])
				if sendable {
					return t.sendableInnerExpected(param, callCtx.funcMeta.TypeParams, callCtx.inferredTypeSubst), nil
				}
				// A generic Go function-type instance, as positionally
				// (resolveExpectedFuncArgType).
				if slotType, ok := t.goInstanceSlot(param, callCtx.inferredTypeSubst, callCtx.funcMeta.TypeParams); ok {
					return slotType, nil
				}
				// A function parameter naming type parameters no argument
				// binds takes the slot a positional argument does
				// (funcSlotType), never the declared type with them in it.
				if len(callCtx.inferredTypeSubst) == 0 {
					if ft := t.aliasedFuncType(param); ft != nil && typeMentionsTypeParam(*ft, callCtx.funcMeta.TypeParams) {
						return t.funcSlotType(*ft, callCtx.funcMeta.TypeParams, nil), nil
					}
				}
				return t.substituteTranspilerTypeParams(param, callCtx.inferredTypeSubst), nil
			}
		}
	}

	// Step 3: sealed-variant case constructor. Variants register an empty
	// companion struct, but the per-field types live on the parent sealed type's
	// SealedVariants; the call's type arguments (explicit or inferred, see
	// collectFunctionCallContext) are substituted as for a generic struct.
	if callCtx.variantErr != nil {
		return transpiler.NilType{}, callCtx.variantErr
	}
	if sv := callCtx.variant; sv != nil {
		for i, fieldName := range sv.FieldNames {
			if fieldName == argName && i < len(sv.FieldTypes) {
				if transpiler.IsUnusable(sv.FieldTypes[i]) {
					break
				}
				return t.substituteTranspilerTypeParams(sv.FieldTypes[i], callCtx.structTypeSubst), nil
			}
		}
	}

	return transpiler.NilType{}, nil
}

// sealedVariantForCall returns the sealed variant a call constructs, with its
// parent sealed type, or nils. The lookup is scoped to the variant's own
// package (from the call's qualified name) so a same-named variant in a
// sibling package cannot shadow the local one; see findSealedVariant.
func (t *galaASTTransformer) sealedVariantForCall(fun ast.Expr, line, col int) (*transpiler.SealedVariant, *transpiler.TypeMetadata, error) {
	typeName, qualifiedName := extractTypeNameFromExpr(fun)
	if typeName == "" {
		return nil, nil, nil
	}
	variantPkg := ""
	if qualifiedName != "" {
		resolvedTypeName := t.resolveStructTypeName(qualifiedName)
		if idx := strings.LastIndex(resolvedTypeName, "."); idx != -1 {
			variantPkg = resolvedTypeName[:idx]
		}
	}
	sv, err := t.findSealedVariant(typeName, variantPkg, line, col)
	if err != nil || sv == nil {
		return nil, nil, err
	}
	return sv, t.findSealedParentForVariant(typeName, variantPkg), nil
}

// findSealedVariant returns the SealedVariant metadata for a variant name by
// searching parent sealed types in typeMetas. The optional pkgQualifier
// restricts the search to a specific package; when empty, the current
// package is searched first (so a local variant always shadows a same-
// named variant in an imported sealed type) and dot-imported packages
// are searched as a deterministic fallback. Returns (variant, nil) when
// a match is found, (nil, nil) when no sealed parent contains the name,
// and (nil, err) when an unqualified call site matches in two or more
// dot-imported packages — mirrors the same package-aware lookup
// discipline as findSealedVariantFields so a same-named variant in a
// sibling package cannot shadow the local one through Go map iteration
// order.
//
// The expected-type propagation path in resolveNamedArgExpectedFuncType
// is what makes this lookup load-bearing: when a named arg's value is a
// nested generic call (e.g. `Wrap(Field = opt.Map((e) => e.Error()))`),
// the call-site's expected slot type must come from the local variant's
// FieldTypes — a wrong-package match would push the wrong type onto the
// expectedArgTypes stack and break type-param inference for the nested
// call, silently falling back to `any` in the generated Go.
func (t *galaASTTransformer) findSealedVariant(variantName, pkgQualifier string, line, col int) (*transpiler.SealedVariant, error) {
	// Resolve a possible import alias to the actual package name.
	actualPkg := pkgQualifier
	if pkgQualifier != "" {
		if resolved, ok := t.importManager.ResolveAlias(pkgQualifier); ok {
			actualPkg = resolved
		}
	}

	// First pass: explicitly named package, or current package when no
	// qualifier. Gives local declarations precedence.
	primaryPkg := actualPkg
	if primaryPkg == "" {
		primaryPkg = t.packageName
	}

	if primaryPkg != "" {
		for _, meta := range t.typeMetas {
			if !meta.IsSealed || meta.Package != primaryPkg {
				continue
			}
			for i := range meta.SealedVariants {
				if meta.SealedVariants[i].Name == variantName {
					return &meta.SealedVariants[i], nil
				}
			}
		}
	}

	// When the caller explicitly qualified the variant, do not fall
	// through to other packages — the qualifier is authoritative.
	if pkgQualifier != "" {
		return nil, nil
	}

	// Second pass: dot-imported packages. Collect every match so we can
	// reject ambiguity instead of silently picking by import order.
	type dotMatch struct {
		pkg     string
		variant *transpiler.SealedVariant
	}
	var matches []dotMatch
	for _, dotPkg := range t.importManager.GetDotImports() {
		if dotPkg == "" || dotPkg == t.packageName {
			continue
		}
		for _, meta := range t.typeMetas {
			if !meta.IsSealed || meta.Package != dotPkg {
				continue
			}
			for i := range meta.SealedVariants {
				if meta.SealedVariants[i].Name == variantName {
					matches = append(matches, dotMatch{pkg: dotPkg, variant: &meta.SealedVariants[i]})
				}
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, nil
	case 1:
		return matches[0].variant, nil
	default:
		pkgs := make([]string, len(matches))
		for i, m := range matches {
			pkgs[i] = m.pkg
		}
		return nil, galaerr.NewCodedSemanticError(
			galaerr.CodeAmbiguousSealedVariant,
			line, col,
			fmt.Sprintf("ambiguous sealed-variant reference: case %q is declared in multiple dot-imported packages (%s)", variantName, strings.Join(pkgs, ", ")),
			fmt.Sprintf("qualify the call site with the package name, e.g. `%s.%s(...)`", pkgs[0], variantName),
		)
	}
}

// functionCallContext bundles the expected-type lookups used when
// transforming a regular (non-method) function call's arguments. All fields
// may be nil/empty independently when the corresponding metadata is absent.
type functionCallContext struct {
	funcMeta *transpiler.FunctionMetadata
	// goFuncParamTypes are the callee's parameter types when it has no GALA
	// function metadata: a Go function or variable, a conversion to a named
	// function type, or a value of function type (see calleeFuncType).
	goFuncParamTypes         []transpiler.Type
	structFieldExpectedTypes []transpiler.Type
	inferredTypeSubst        typeSubstMap
	// typeArgPlaceholders: inferredTypeSubst fills some type parameter with
	// a placeholder Go infers itself (see inferFuncTypeSubstFromArgs), so
	// the call's argument slots are open.
	typeArgPlaceholders bool
	// placeholderTypeParams names the type parameters filled with a
	// placeholder: `any`, or the slot's concrete type where an untyped lambda
	// parameter needs one.
	placeholderTypeParams map[string]bool
	// untypedLambdaTypeParams names the placeholders nothing types but
	// unannotated lambda parameters (see untypedLambdaTypeParams).
	untypedLambdaTypeParams []string
	// untypedPlaceholderTypeParams is the same with a placeholder in a nested
	// call's argument counted as untyped, for a placeholder lambda argument.
	untypedPlaceholderTypeParams []string
	// weakTypeParams holds the type parameters only bare untyped constant
	// arguments bind, to the constants' default type (see
	// weakConstTypeParams): a lambda argument may give one another type (see
	// lowerLambdaOverWeakConst).
	weakTypeParams map[string]transpiler.Type
	// settledTypeParams names the type parameters the call writes type
	// arguments for, of funcMeta or of the generic struct or sealed type it
	// constructs; through a generic alias of a struct, those the alias and its
	// written type arguments fix (structCtorSlotArgs); through an alias of a
	// sealed type, none. Of funcMeta's,
	// it also names those an argument of a certain type binds
	// (certainTypeParams). Any other inferred type argument may be an untyped
	// constant's binding, or rest on one (a value an earlier such call
	// returned), which the transformer may type otherwise than Go does.
	settledTypeParams map[string]bool
	// The fields of the struct the call constructs, by name and with their
	// declared types, type parameters unsubstituted (settledFuncResult).
	structFieldNames    []string
	structFieldDeclared []transpiler.Type
	structName          string // the constructed struct's resolved name
	// A generic struct / sealed-variant constructor's type parameters and the
	// type arguments known before its lambdas are lowered (structCtorTypeSubst).
	structTypeParams []string
	structTypeSubst  typeSubstMap
	// structWeakTypeParams holds those of structTypeParams only bare untyped
	// constant arguments bind, as weakTypeParams does a function's.
	structWeakTypeParams map[string]transpiler.Type
	// structLiteral: the call's positional arguments build a struct literal
	// (see positionalCallBuildsStructLiteral), so each fills a field.
	structLiteral bool
	// structByName: the call names a GALA struct by its own name, not an
	// alias or a sealed type, whose call may be a conversion.
	structByName bool
	// goStruct is the Go type info of the Go struct the call names when it
	// is not a GALA struct or function (see goStructTypeData), else nil.
	goStruct *transpiler.GoTypeData
	// goSig is the signature of the Go function the call names, when it is
	// not a GALA function or companion Apply, else nil: its parameters
	// type the arguments, and their names place those passed by name.
	goSig *transpiler.GoFuncSignature
	// The sealed variant the call constructs and its parent (nil otherwise),
	// and the lookup's ambiguity error, reported for a named argument.
	variant       *transpiler.SealedVariant
	variantParent *transpiler.TypeMetadata
	variantErr    error
	// slotType is the type of the slot the call's value fills, when pushed
	// (see lowerAgainst): it supplies a generic struct literal's type
	// arguments that its fields leave undetermined.
	slotType transpiler.Type
	// slotByName: slotType is an argument's, which the call's value may
	// fill by name (see slotFills).
	slotByName bool
	// applyMethodMeta is set when the call site is of the form `Type[T](args)`
	// and Type has an Apply method. It lets the argument-transformation pass
	// see the Apply method's expected parameter types (with type-param
	// substitutions from `applyTypeSubst`) so lambda arguments can infer
	// concrete return / parameter types.  Without this, lambdas passed to
	// companion-Apply calls would be transformed before Section 10 resolves
	// them and would miss their expected type entirely.
	applyMethodMeta *transpiler.MethodMetadata
	applyTypeSubst  typeSubstMap
	// applyPlaceholders names the type parameters applyTypeSubst fills with
	// an `any` placeholder, under a partial type argument list.
	applyPlaceholders map[string]bool
	// typeParamConstraints are the constraints of the type parameters of the
	// type constructed, or whose Apply is called.
	typeParamConstraints map[string]transpiler.Type
	// applyTypeParams carries the companion type's own type-param names so the
	// argument pass can mask unresolved Apply parameter result types (see
	// resolveExpectedArgType's companion-Apply branch).
	applyTypeParams []string
	// applyViaAlias: the call names the type with that Apply through a GALA
	// alias (settledFuncResult).
	applyViaAlias bool
	// heldFunc: the callee is a function a `var` struct field, or a slice,
	// array or map, holds.
	heldFunc bool
	// certainCallee: the call's callee is a value of function type that is
	// a name of a certain type (certainName), whose parameter types
	// goFuncParamTypes are as Go types them (settledFuncResult).
	certainCallee bool
	// slotTryError: the slot the call fills, not a written type argument,
	// gives a Try thunk an `error` result. The thunk is still lowered as a
	// Try's, whose call's error is the Failure (see checkSlotTryError).
	slotTryError bool
}

// collectFunctionCallContext handles Section 5 of the call dispatcher:
// gather all metadata used during argument transformation. slotType is the
// type of the slot the call fills, when pushed (see functionCallContext), and
// slotByName whether it is an argument's.
// Extracted from transformCallWithArgsCtx as part of A1 cont.
func (t *galaASTTransformer) collectFunctionCallContext(fun ast.Expr, args argsSrc, slotType transpiler.Type, slotByName bool) functionCallContext {
	ctx := functionCallContext{slotType: slotType, slotByName: slotByName}

	// Look up GALA function metadata for expected parameter types
	// (enables void lambda detection and type-param inference).
	if funcName := t.extractFuncName(fun); funcName != "" {
		ctx.funcMeta = t.getFunction(funcName)
		// A bare name calls one of this package's functions, whose signature
		// is spelled at package scope.
		if !strings.Contains(funcName, ".") {
			ctx.funcMeta = t.hiddenSignatureFunc(ctx.funcMeta)
		}
	}

	// A bare name bound in scope is that binding, as for getFunction: not a Go
	// function or a named function type that happens to share its name.
	shadowed := false
	if id, isIdent := ast.Unparen(fun).(*ast.Ident); isIdent {
		shadowed = t.shadowingScope(id.Name) != nil
	}

	// When GALA function metadata is not available, try Go type
	// info. Handles Go-defined functions and variables with function types
	// (e.g., concurrent.Spawn) called via dot-imports or qualified references.
	if ctx.funcMeta == nil && !shadowed && t.goTypeInfo != nil {
		if funcName := t.extractFuncName(fun); funcName != "" {
			ctx.goFuncParamTypes = t.resolveGoFuncParamTypes(funcName)
		}
	}

	// A conversion to a named function type (`type Handler func(int) int`,
	// then `Handler((x) => x)`) takes one argument of that function type, so
	// a lambda converted this way is typed by it. So is one converted to a Go
	// named function type (`http.HandlerFunc((w, r) => …)`), and one
	// converted to an instantiated generic alias (`Conv[int, string]((x) =>
	// …)`) by the alias's signature with the type arguments substituted.
	if ctx.funcMeta == nil && !shadowed && ctx.goFuncParamTypes == nil {
		ft := t.conversionFuncType(ast.Unparen(fun))
		if ft == nil {
			ft = t.givenMethodsLambdaSlot(ast.Unparen(fun), args)
		}
		if ft != nil {
			ctx.goFuncParamTypes = []transpiler.Type{*ft}
		}
	}

	// A call of a value of function type (a parameter, var, val or call
	// result) takes its parameter types from that value's type, a generic
	// alias's type arguments substituted (`visit Visitor[int]` for `type
	// Visitor[T any] func(func(T))` is a `func(func(int))`).
	if ctx.funcMeta == nil && ctx.goFuncParamTypes == nil {
		if ft := t.calleeFuncType(fun); ft != nil {
			ctx.goFuncParamTypes = ft.Params
			ctx.certainCallee = t.certainName(fun)
		}
	}

	// Struct construction context: collect field types so lambdas passed
	// as positional struct args can infer their parameter types.
	if funcName := t.extractFuncName(fun); funcName != "" {
		typeMeta, resolvedTypeName := t.getTypeMetaResolved(funcName)
		if typeMeta != nil {
			resolved := t.resolveStructTypeName(resolvedTypeName)
			if slices.ContainsFunc(args.list, argSrc.named) {
				ctx.goStruct = t.goStructWithGalaMethods(fun, resolved)
			}
			if fields, ok := t.structFields[resolved]; ok && ctx.goStruct == nil {
				if fieldTypes, ok := t.structFieldTypes[resolved]; ok {
					if args.at.ok() {
						// A call naming a field is a construction whatever its
						// argument count (handleNamedArgsCall), never Apply: its
						// positional arguments fill the leading fields.
						named := slices.ContainsFunc(args.list, argSrc.named)
						ctx.structLiteral = (named && !typeMeta.IsSealed) ||
							t.positionalCallBuildsStructLiteral(typeMeta, fields, len(args.list))
					}
					ctx.structFieldExpectedTypes = make([]transpiler.Type, len(fields))
					for i, fieldName := range fields {
						if ft, ok := fieldTypes[fieldName]; ok {
							ctx.structFieldExpectedTypes[i] = ft
						}
					}
					ctx.structFieldNames = fields
					ctx.structName = resolved
					ctx.structByName = !typeMeta.IsSealed && t.knownGalaType(transpiler.BasicType{Name: funcName}) == typeMeta
					ctx.structFieldDeclared = slices.Clone(ctx.structFieldExpectedTypes)
					// Generic struct: a lambda for a `func(T) T` field must see
					// the call's type arguments, not the declared `T`.
					if structMeta := t.getTypeMeta(resolved); structMeta != nil && len(structMeta.TypeParams) > 0 {
						typeParams, ctorFun, fromSlot, settled := t.structCtorSlotArgs(fun, funcName, resolved, typeMeta.TypeParams, slotType)
						ctx.structTypeParams = typeParams
						ctx.settledTypeParams = settled
						ctx.typeParamConstraints = structMeta.TypeParamConstraints
						ctx.structTypeSubst, ctx.structWeakTypeParams = t.structCtorTypeSubst(ctorFun, typeParams, fields, ctx.structFieldExpectedTypes, structMeta.TypeParamConstraints, args, fromSlot)
						ctx.structFieldExpectedTypes = t.structFieldSlots(ctx.structFieldDeclared, ctx.structTypeSubst, typeParams)
					}
				}
			}
		}
	}

	// A Go struct named-argument construction can build: one of the
	// package's own .go files, or of an imported Go package.
	if ctx.goStruct == nil && ctx.funcMeta == nil && ctx.structFieldExpectedTypes == nil && slices.ContainsFunc(args.list, argSrc.named) {
		ctx.goStruct = t.goStructTypeData(fun)
	}

	// For generic functions without explicit type args (e.g.,
	// Iterate(1, (x) => x * 2)), pre-scan non-lambda arguments to infer
	// type params so that lambda params get concrete types.
	if ctx.funcMeta != nil && len(ctx.funcMeta.TypeParams) > 0 {
		explicit := explicitTypeArgSubst(ctx.funcMeta.TypeParams, t.extractFuncCallTypeArgs(fun))
		ctx.settledTypeParams = writtenTypeParamSet(ctx.funcMeta.TypeParams, len(explicit))
		if len(explicit) == len(ctx.funcMeta.TypeParams) {
			ctx.inferredTypeSubst = explicit
		} else {
			// None or only some written (`Using[Res](r, (x) => …)`): Go infers
			// the rest from the arguments, and so does this, so no lambda is
			// lowered against a bare type-parameter name.
			fromSlot := t.resultSlotTypeArgs(ctx.funcMeta.ReturnType, ctx.funcMeta.TypeParams, slotType)
			ctx.inferredTypeSubst, ctx.placeholderTypeParams, ctx.weakTypeParams = t.inferFuncTypeSubstFromArgs(ctx.funcMeta, args, explicit, fromSlot)
			callArgs := t.callArgs(args, ctx.funcMeta.ParamNames)
			for _, tp := range t.rebindByNameArgTypeParams(ctx.funcMeta, callArgs, explicit, slotType, slotByName, ctx.inferredTypeSubst) {
				delete(ctx.weakTypeParams, tp)
			}
			ctx.untypedLambdaTypeParams = t.untypedLambdaTypeParams(ctx.funcMeta, callArgs, ctx.inferredTypeSubst, ctx.placeholderTypeParams, fromSlot, false)
			ctx.untypedPlaceholderTypeParams = t.untypedLambdaTypeParams(ctx.funcMeta, callArgs, ctx.inferredTypeSubst, ctx.placeholderTypeParams, fromSlot, true)
			ctx.typeArgPlaceholders = len(ctx.placeholderTypeParams) > 0
			ctx.settledTypeParams = withSettled(ctx.settledTypeParams, t.certainTypeParams(ctx.funcMeta, callArgs, ctx.inferredTypeSubst, ctx.weakTypeParams))
		}
	}

	// Companion-Apply path: when `fun` is `Type[T]` (or `Type[T1, T2]`) whose
	// Type has an Apply method, extract the Apply method's metadata and
	// resolve any type-param substitutions so the argument-transformation
	// pass can propagate expected parameter types to lambda arguments.
	// Without this, calls like `Try[string](() => {...})` would transform
	// the lambda body with no expected return type and fail to emit the
	// `func() string` return signature.
	if ctx.funcMeta == nil {
		if funcName := t.extractFuncName(fun); funcName != "" {
			typeMeta, _ := t.getTypeMetaResolved(funcName)
			if typeMeta != nil {
				if applyMeta, hasApply := typeMeta.Methods["Apply"]; hasApply {
					ctx.applyMethodMeta = t.writtenApplyParams(applyMeta)
					_, ctx.applyViaAlias = t.lookupTypeAlias(funcName)
					ctx.applyTypeParams = typeMeta.TypeParams
					ctx.applyTypeSubst = explicitTypeArgSubst(typeMeta.TypeParams, t.extractFuncCallTypeArgs(fun))
					// A partial list (`Mk[int](2, (x) => …)`) is completed
					// from the arguments as a generic function call's is, so
					// no argument is lowered against a bare type-parameter name.
					if n := len(ctx.applyTypeSubst); n > 0 && n < len(typeMeta.TypeParams) && args.at.ok() {
						var placeholders map[string]bool
						// The slot the call fills gives what its result
						// names, as it does a generic function's
						// (`apply(Mk[int](_ + 1, twice), 3)`, #1561).
						var fromSlot map[string]transpiler.Type
						if t.concreteFuncSlot(slotType) {
							fromSlot = t.resultSlotTypeArgs(ctx.applyMethodMeta.ReturnType, typeMeta.TypeParams, slotType)
						}
						ctx.applyTypeSubst, placeholders, _ = t.inferFuncTypeSubstFromArgs(&transpiler.FunctionMetadata{
							TypeParams:           typeMeta.TypeParams,
							TypeParamConstraints: typeMeta.TypeParamConstraints,
							ParamTypes:           ctx.applyMethodMeta.ParamTypes,
							ParamNames:           ctx.applyMethodMeta.ParamNames,
							Variadic:             ctx.applyMethodMeta.Variadic,
						}, args, ctx.applyTypeSubst, fromSlot)
						ctx.typeArgPlaceholders = len(placeholders) > 0
						ctx.applyPlaceholders, ctx.typeParamConstraints = placeholders, typeMeta.TypeParamConstraints
					}
				}
			}
		}
	}

	// Sealed-variant case constructor, looked up once per call (a function or
	// a struct with fields is never one). A generic sealed type gets the same
	// two-phase inference as a generic struct, over the variant's fields.
	if ctx.applyMethodMeta != nil && ctx.funcMeta == nil && len(ctx.structFieldExpectedTypes) == 0 {
		line, col := args.at.start()
		ctx.variant, ctx.variantParent, ctx.variantErr = t.sealedVariantForCall(fun, line, col)
	}
	if sv, parent := ctx.variant, ctx.variantParent; sv != nil && parent != nil && len(parent.TypeParams) > 0 {
		ctx.structTypeParams = parent.TypeParams
		if !ctx.applyViaAlias && len(ctx.applyMethodMeta.TypeParams) == 0 {
			ctx.settledTypeParams = writtenTypeParamSet(parent.TypeParams, len(t.extractFuncCallTypeArgs(fun)))
		}
		ctx.typeParamConstraints = parent.TypeParamConstraints
		ctx.structTypeSubst, ctx.structWeakTypeParams = t.structCtorTypeSubst(fun, parent.TypeParams, sv.FieldNames, sv.FieldTypes, parent.TypeParamConstraints, args, nil)
		if len(ctx.applyTypeSubst) == 0 {
			ctx.applyTypeSubst = ctx.structTypeSubst
		}
	} else if ctx.applyMethodMeta != nil && !ctx.structLiteral && len(ctx.applyTypeParams) > 0 && len(ctx.applyTypeSubst) == 0 {
		// No type argument written, and the call is Apply's, not a struct
		// literal's (whose fields are its slots): the slot the call fills
		// binds them all before the arguments do when the call is built,
		// whatever the slot's type (see tryTransformCompanionApplyOrStructCtor),
		// so the arguments are lowered against that binding too. `Try(f)`
		// returned as a `Try[int]` takes f as its `func() int` thunk (#1694,
		// #1696).
		if fromSlot := t.resultSlotTypeArgs(ctx.applyMethodMeta.ReturnType, ctx.applyTypeParams, slotType); len(fromSlot) == len(ctx.applyTypeParams) {
			ctx.applyTypeSubst = fromSlot
			ctx.slotTryError = t.fixesTryThunkToError(ctx.applyMethodMeta, fromSlot)
		}
	}

	if ctx.funcMeta == nil && ctx.applyMethodMeta == nil && ctx.goFuncParamTypes != nil && len(args.list) > 0 {
		ctx.goSig = t.lookupGoCallSignature(&ast.CallExpr{Fun: fun})
	}

	return ctx
}

// structCtorSlotArgs returns, for the construction fun of the generic struct
// resolved named funcName, the type parameters its field types are written
// over, fun as structCtorTypeSubst reads its explicit type arguments, and the
// type arguments known from the slot it fills — bound as for the literal itself
// (see structLiteralType). typeParams are funcName's own. A generic alias
// (`Fn((x) => x + 1)` for `type Fn[U any] Box[U]`) is read as the struct it
// names: the fields are the struct's, so its type parameters are, with what
// the alias and its written type arguments fix of them; an alias of an
// instantiated generic (`IntH(...)`) is kept as written.
//
// settled names the returned type parameters whose type arguments the Go
// literal spells, so that Go takes them as the transformer does
// (settledFuncResult): those fun writes, those a generic alias and its
// written type arguments fix (`T` of `MkA[float64](...)` for `type MkA[T
// any] Mk[T]`), and those the slot gives (`val m Mk[float64] = Mk(...)`).
func (t *galaASTTransformer) structCtorSlotArgs(fun ast.Expr, funcName, resolved string, typeParams []string, slotType transpiler.Type) (_ []string, _ ast.Expr, fromSlot map[string]transpiler.Type, settled map[string]bool) {
	target, isAlias := t.lookupTypeAlias(funcName)
	if !isAlias {
		fromSlot = t.slotTypeArgs(slotType, resolved, typeParams)
		return typeParams, fun, fromSlot, withSettledKeys(t.writtenCtorTypeParams(fun, funcName, typeParams), fromSlot)
	}
	structMeta := t.getTypeMeta(resolved)
	named, isGeneric := t.aliasedStructType(target, typeParams)
	if structMeta == nil || !isGeneric || len(named.Params) != len(structMeta.TypeParams) {
		return typeParams, fun, nil, nil
	}
	base, written := splitCallFunTypeArgs(fun)
	if len(written) > len(typeParams) {
		// More type arguments than the alias takes: Go reports it at the call.
		return typeParams, fun, nil, nil
	}
	fromSlot = t.aliasFixedStructArgs(named, structMeta.TypeParams, typeParams, t.writtenTypeArgs(typeParams, written))
	for tp, typ := range t.slotTypeArgs(t.followAliasChain(slotType), resolved, structMeta.TypeParams) {
		if _, bound := fromSlot[tp]; !bound {
			fromSlot[tp] = typ
		}
	}
	return structMeta.TypeParams, base, fromSlot, withSettledKeys(nil, fromSlot)
}

// explicitTypeArgSubst maps typeParams to a call's explicit type arguments, or
// returns nil when there are none.
func explicitTypeArgSubst(typeParams, typeArgs []string) typeSubstMap {
	if len(typeArgs) == 0 {
		return nil
	}
	subst := make(typeSubstMap, len(typeParams))
	for i, tp := range typeParams {
		if i < len(typeArgs) {
			subst[tp] = transpiler.ParseType(typeArgs[i])
		}
	}
	return subst
}

// tryTransformCompositeLitApply handles Section 11: when `fun` is a composite
// literal whose type is found only by the bare name of the type it writes
// (`pkg.T{...}` with `pkg.T` not known as written, see valueApplyCallee) and
// has an Apply method, rewrite `fun(args)` as `fun.Apply(args)`, keeping the
// spread of its last argument when spread is set. Every other literal was
// called through its Apply in Section 1.5. Returns handled=false for all
// other shapes of `fun`.
func (t *galaASTTransformer) tryTransformCompositeLitApply(fun ast.Expr, args []ast.Expr, spread bool) (ast.Expr, bool) {
	if t.compositeLitApplyType(fun) == nil {
		return nil, false
	}
	return &ast.CallExpr{
		Fun:      &ast.SelectorExpr{X: fun, Sel: ast.NewIdent("Apply")},
		Args:     args,
		Ellipsis: ellipsisPos(spread),
	}, true
}

// compositeLitApplyType is the metadata of the type of fun, a composite
// literal of a type with an Apply method; nil for any other fun.
func (t *galaASTTransformer) compositeLitApplyType(fun ast.Expr) *transpiler.TypeMetadata {
	compLit, ok := fun.(*ast.CompositeLit)
	if !ok {
		return nil
	}
	var litTypeName string
	switch lt := compLit.Type.(type) {
	case *ast.Ident:
		litTypeName = lt.Name
	case *ast.SelectorExpr:
		litTypeName = lt.Sel.Name
	case *ast.IndexExpr:
		if id, ok := lt.X.(*ast.Ident); ok {
			litTypeName = id.Name
		} else if sel, ok := lt.X.(*ast.SelectorExpr); ok {
			litTypeName = sel.Sel.Name
		}
	case *ast.IndexListExpr:
		if id, ok := lt.X.(*ast.Ident); ok {
			litTypeName = id.Name
		} else if sel, ok := lt.X.(*ast.SelectorExpr); ok {
			litTypeName = sel.Sel.Name
		}
	}
	if litTypeName == "" {
		return nil
	}
	if meta := t.applyTypeMeta(litTypeName); meta != nil {
		return meta
	}
	// Package main keys its types bare, but a type its .go files declare
	// resolves to `main.T`: its GALA methods are under the bare name.
	if _, isIdent := compLit.Type.(*ast.Ident); isIdent && t.isOwnGoType(litTypeName) {
		if meta := t.typeMetas[litTypeName]; meta != nil && meta.Methods["Apply"] != nil {
			return meta
		}
	}
	return nil
}

// applyTypeMeta is the metadata of the type named name when it has an Apply
// method, nil otherwise.
func (t *galaASTTransformer) applyTypeMeta(name string) *transpiler.TypeMetadata {
	typeMeta := t.getTypeMeta(name)
	if typeMeta == nil {
		return nil
	}
	if _, hasApply := typeMeta.Methods["Apply"]; !hasApply {
		return nil
	}
	return typeMeta
}

// bindingApplyType is the metadata of the type of fun, a val or var whose
// type has an Apply method; nil for any other fun.
func (t *galaASTTransformer) bindingApplyType(fun ast.Expr) *transpiler.TypeMetadata {
	b, ok := t.bindingRef(fun)
	if !ok || b.typ.IsNil() {
		return nil
	}
	if b.pkg != "" {
		// Another package's val, its type spelled as that package spells
		// it: a pointer is called through the Apply of the type it points
		// to, looked up as a val of that type is.
		if ptr, isPtr := t.pointerOf(b.typ); isPtr {
			return t.pointeeApplyType(t.applyTypeMeta, unwrapValueMarkers(ptr.Elem))
		}
		return t.applyTypeMeta(b.typ.BaseName())
	}
	// A pointer is called through the Apply of the type it points to, and an
	// alias through that of the type it names (applyTypeVia), looked up as a
	// val of that type is.
	return t.applyTypeVia(t.applyTypeMeta, b.typ)
}

// valueApplyType is the metadata of the type whose Apply a call of fun calls
// through a value (Section 1.5), nil when it calls none.
func (t *galaASTTransformer) valueApplyType(fun ast.Expr) *transpiler.TypeMetadata {
	if cl, ok := fun.(*ast.CompositeLit); ok {
		return t.litApplyType(cl)
	}
	return t.bindingApplyType(fun)
}

// valueApplyCallee is `fun.Apply`, the method a call of fun calls when fun is
// a value whose type has an Apply: a val, var or literal (valueApplyType), a
// call's result (resultApplyType), an element, a read of an inout place
// (`(*k)`), and one
// with type arguments, `v[int](...)` for `v.Apply[int](...)` of a generic
// Apply. A struct field is found once
// its receiver's type is known (fieldApplyType). The call is lowered as
// `fun.Apply(...)` written out is: Section 3 lowers a generic Apply to its
// free function, Section 4 calls any other with its parameters' types for
// the arguments. A literal goes by the type it names, its package included;
// one found only by its bare name is left to Section 11, as that name could
// be another package's type.
func (t *galaASTTransformer) valueApplyCallee(fun ast.Expr) (ast.Expr, bool) {
	if t.calleeApplyType(fun) != nil {
		return applySelector(fun, nil), true
	}
	// No value of a struct type can be indexed, so an index of one is the
	// type arguments of its generic Apply.
	if base, typeArgs := splitCallFunTypeArgs(fun); len(typeArgs) > 0 {
		if meta := t.calleeApplyType(base); genericApply(meta) && t.isStructMeta(meta) {
			return applySelector(base, typeArgs), true
		}
	}
	return nil, false
}

// calleeApplyType is the metadata of the type of fun, a val, var, literal,
// call's result, element of a slice, array or map, or read of an inout place
// (`(*k)`) whose type has an Apply method; nil otherwise.
func (t *galaASTTransformer) calleeApplyType(fun ast.Expr) *transpiler.TypeMetadata {
	if meta := t.valueApplyType(fun); meta != nil {
		return meta
	}
	if _, isInout := t.inoutAddr(fun); isInout {
		return t.applyTypeOf(t.getExprTypeName(fun))
	}
	if t.marked(ast.Unparen(fun), operandElement) {
		// An element of a function type is called as the function it is,
		// whatever methods the type has.
		typ := t.getExprTypeName(fun)
		if t.isFuncTyped(typ) {
			return nil
		}
		return t.applyTypeOf(typ)
	}
	return t.resultApplyType(fun)
}

// isFuncTyped reports whether typ is a function type, or a GALA alias or a Go
// type that names one.
func (t *galaASTTransformer) isFuncTyped(typ transpiler.Type) bool {
	if t.resolveTranspilerTypeAsFuncType(typ) != nil {
		return true
	}
	under, _ := t.goNamedUnderlying(typ)
	_, isFunc := under.(transpiler.FuncType)
	return isFunc
}

// fieldApplyCallee is `fun.Apply` when fun is `recv.field` of the receiver
// type named lookupBaseName and field's type has an Apply method, or
// `recv.field[int]` and that Apply is generic (see valueApplyCallee).
func (t *galaASTTransformer) fieldApplyCallee(fun ast.Expr, recvType transpiler.Type, lookupBaseName, field string) (ast.Expr, bool) {
	meta := t.fieldApplyType(recvType, lookupBaseName, field)
	if meta == nil {
		return nil, false
	}
	base, typeArgs := splitCallFunTypeArgs(fun)
	if len(typeArgs) > 0 && !(genericApply(meta) && t.isStructMeta(meta)) {
		return nil, false
	}
	return applySelector(base, typeArgs), true
}

// genericApply reports whether meta, a type's metadata, has an Apply that
// lowers to a free function: one with type parameters of its own, or one the
// analyzer marks generic.
func genericApply(meta *transpiler.TypeMetadata) bool {
	if meta == nil {
		return false
	}
	apply := meta.Methods["Apply"]
	return apply != nil && (apply.IsGeneric || len(apply.TypeParams) > 0)
}

// isImportIdent reports whether e names an import, not a binding that
// shadows one: what it selects is a package's member, never a field.
func (t *galaASTTransformer) isImportIdent(e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	return ok && t.importManager.IsPackage(id.Name) && t.shadowingScope(id.Name) == nil
}

// takesArgs reports whether meta's Apply is not generic and has a parameter
// with no default (a variadic one takes none), so a call of it with no
// arguments is not a call of that Apply.
func takesArgs(meta *transpiler.TypeMetadata) bool {
	if meta == nil || genericApply(meta) {
		return false
	}
	apply := meta.Methods["Apply"]
	if apply == nil {
		return false
	}
	required := len(apply.ParamTypes) - len(apply.DefaultExprs)
	if apply.Variadic {
		required-- // a variadic parameter takes no arguments too
	}
	return required > 0
}

// callsGenericApply reports whether a call of recv's Apply is a generic method
// call, by the test Section 3 rewrites one by.
func (t *galaASTTransformer) callsGenericApply(recv ast.Expr) bool {
	recvType, lookupBaseName := t.resolveReceiverTypeAndLookupKey(recv, "Apply")
	return t.isGenericMethodWithImports(lookupBaseName, recvType.GetPackage(), "Apply")
}

// applySelector is `recv.Apply`, instantiated with typeArgs.
func applySelector(recv ast.Expr, typeArgs []ast.Expr) ast.Expr {
	return withTypeArgs(&ast.SelectorExpr{X: recv, Sel: ast.NewIdent("Apply")}, typeArgs)
}

// isStructMeta reports whether meta is a struct or sealed type's, whose
// values Go cannot index: no interface, opaque type or alias (`type Names
// []string` with an Apply could be indexed).
func (t *galaASTTransformer) isStructMeta(meta *transpiler.TypeMetadata) bool {
	if meta == nil || meta.IsOpaque || meta.IsInterface {
		return false
	}
	// An alias by the name its package keys it under: another package's
	// type is not this package's alias of the same bare name.
	key := meta.Name
	if meta.Package != "" && meta.Package != t.packageName {
		key = meta.Package + "." + meta.Name
	}
	_, isAlias := t.typeAliases[key]
	return !isAlias
}

// resultApplyType is the metadata of the type of fun when fun is a call, a
// call's result being called (`mk()(x)`, or a val field's unwrap
// `x.f.Get()(x)`), and that type has an Apply method; nil otherwise.
func (t *galaASTTransformer) resultApplyType(fun ast.Expr) *transpiler.TypeMetadata {
	if _, ok := fun.(*ast.CallExpr); !ok {
		return nil
	}
	return t.applyTypeOf(t.getExprTypeName(fun))
}

// addressedApplyCallee is callee, `recv.Apply` (valueApplyCallee,
// fieldApplyCallee), with recv checked and addressed as a written-out
// `recv.Apply(...)` is: when Apply has a pointer receiver and recv is not
// addressable (a val, a field reached through one, a call's result or a
// literal), recv becomes a pointer to a copy (addressableReceiver), or the
// call is GALA-E0110 when Apply can change its receiver; an inout place
// whose address Apply could keep is GALA-E0113 (checkInoutReceiverUse).
func (t *galaASTTransformer) addressedApplyCallee(callee ast.Expr, c callSrc, line, col int) (ast.Expr, error) {
	base, typeArgs := splitCallFunTypeArgs(callee)
	sel, ok := base.(*ast.SelectorExpr)
	if !ok {
		return callee, nil
	}
	recvType := t.getExprTypeName(sel.X)
	recv := sel.X
	// A pointer alias (`type NodeRef *Node`) is checked as the pointer it
	// names, and an alias of another type as that type (#1533).
	if ptr, isPtr := t.pointerOf(recvType); isPtr {
		recvType = ptr
	} else if end := t.aliasEnd(unwrapValueMarkers(recvType)); end != nil {
		recvType = t.ownNamesBare(end)
	}
	// A pointer that may be nil fills no Ptr receiver (GALA-E0080).
	source := func() (srcNode, srcNode, string) {
		at := c.post.primaryAt()
		text := c.calleeText()
		if text == "" {
			text = "(...)"
		}
		return at, at, text
	}
	if err := t.checkPtrReceiverIn(recv, unwrapValueMarkers(recvType), "Apply", source); err != nil {
		return nil, err
	}
	if t.hasPointerReceiverMethod(recvType, "Apply") {
		var err error
		if recv, err = t.addressableReceiver(recv, recvType, "Apply", line, col); err != nil {
			return nil, err
		}
	}
	// Outside the test above: a generic pointer Apply, which
	// hasPointerReceiverMethod leaves to its free function, may keep the
	// place's address too.
	if err := t.checkInoutReceiverUse(recv, recvType, "Apply", true, line, col); err != nil {
		return nil, err
	}
	if recv == sel.X {
		return callee, nil
	}
	return applySelector(recv, typeArgs), nil
}

// fieldApplyType is the metadata of the type of field of recvType, the
// receiver's type, keyed lookupBaseName (resolveReceiverTypeAndLookupKey),
// when that type has an Apply method; nil when field is no field of it (a
// method, say). A field typed by the struct's type parameter has the type
// the receiver's type argument names.
func (t *galaASTTransformer) fieldApplyType(recvType transpiler.Type, lookupBaseName, field string) *transpiler.TypeMetadata {
	meta := t.getTypeMeta(lookupBaseName)
	if meta == nil {
		return nil
	}
	fieldType, isField := meta.Fields[field]
	if !isField {
		return nil
	}
	fieldType = unwrapValueMarkers(fieldType)
	// typeArg is the receiver's type argument for typ when typ is the
	// struct's type parameter (nil when the receiver gives none); isParam
	// false otherwise.
	typeArg := func(typ transpiler.Type) (arg transpiler.Type, isParam bool) {
		i := slices.Index(meta.TypeParams, typ.BaseName())
		if i < 0 {
			return nil, false
		}
		if a := t.getReceiverTypeArgTypes(recvType); i < len(a) {
			return unwrapValueMarkers(a[i]), true
		}
		return nil, true
	}
	// argApply is the Apply of the receiver's type argument for typ, and
	// argPointee that of the type it points to.
	argApply := func(typ transpiler.Type) (*transpiler.TypeMetadata, bool) {
		arg, isParam := typeArg(typ)
		if arg == nil {
			return nil, isParam
		}
		return t.applyTypeOf(arg), true
	}
	argPointee := func(elem transpiler.Type) (*transpiler.TypeMetadata, bool) {
		arg, isParam := typeArg(elem)
		if arg == nil {
			return nil, isParam
		}
		return t.pointeeApplyType(t.applyTypeByName, arg), true
	}
	// A field typed by the struct's type parameter, never an alias of its
	// name.
	if applyMeta, isParam := argApply(fieldType); isParam {
		return applyMeta
	}
	// A pointer is looked up by the type it points to (applyTypeOf); an alias
	// is followed with the names its field spells qualified with the
	// struct's package, type arguments included (qualifyIn), the struct's
	// own type parameters aside. This package's struct names them as its
	// file writes them (qualifyIn's ""), which qualifyIn spells with this
	// package's name, so its chain starts there (aliasEndIn's packageName).
	foreign := meta.Package != "" && meta.Package != t.packageName
	structParam := func(n string) bool { return slices.Contains(meta.TypeParams, n) }
	spelledIn, aliasPkg := meta.Package, meta.Package
	if !foreign {
		spelledIn, aliasPkg = "", t.packageName
	}
	named, isPtr := fieldType, false
	if ptr, ok := fieldType.(transpiler.PointerType); ok {
		named, isPtr = unwrapValueMarkers(ptr.Elem), true
	} else if q, ok := t.qualifyIn(fieldType, spelledIn, structParam); ok {
		switch end := t.aliasEndIn(aliasPkg, q).(type) {
		case nil:
		case transpiler.PointerType:
			elem := unwrapValueMarkers(end.Elem)
			if applyMeta, isParam := argPointee(elem); isParam {
				return applyMeta
			}
			return t.pointeeApplyType(t.applyTypeByName, elem)
		default:
			// An alias that is the struct's type parameter (`Id[T]`) is
			// called as a field of that parameter is (#1516), and one of
			// another type as a field of that type (#1533).
			if applyMeta, isParam := argApply(end); isParam {
				return applyMeta
			}
			if !transpiler.IsUnusable(end) {
				if applyMeta := t.applyTypeByName(t.ownNamesBare(end).BaseName()); applyMeta != nil {
					return applyMeta
				}
			}
		}
	}
	if applyMeta, isParam := argPointee(named); isPtr && isParam {
		return applyMeta
	}
	// Another package's struct names its field's type as that package does:
	// a bare name is its own type, never a same-named one of this package.
	if foreign && named.GetPackage() == "" &&
		!strings.Contains(named.BaseName(), ".") && !transpiler.IsPrimitiveType(named.BaseName()) {
		name := named.BaseName()
		own := meta.Package + "." + name
		if t.getTypeMeta(own) == nil {
			// Else a std type; one it dot-imports is not known here, so the
			// call is left as written.
			own = registry.StdPackageName + "." + name
		}
		if isPtr {
			return t.pointeeApplyType(t.applyTypeByName, transpiler.NamedType{Name: own})
		}
		return t.applyTypeByName(own)
	}
	if foreign && !isPtr {
		// No alias aliasEndIn follows: it is looked up by its name alone, not
		// followed as an alias of this file's.
		if transpiler.IsUnusable(fieldType) {
			return nil
		}
		return t.applyTypeByName(fieldType.BaseName())
	}
	return t.applyTypeOf(fieldType)
}

// applyTypeOf is the metadata of typ, a value's type, when it has an Apply
// method; nil for a type not known. A pointer is called through the Apply of
// the type it points to, as `p.Apply(...)` written out is (Go selects it
// through the pointer); one that may be nil is GALA-E0080 for an Apply on a
// Ptr receiver (addressedApplyCallee).
func (t *galaASTTransformer) applyTypeOf(typ transpiler.Type) *transpiler.TypeMetadata {
	return t.applyTypeVia(t.applyTypeByName, typ)
}

// applyTypeVia is the metadata lookup finds for typ, a value's type, when it
// has an Apply method: the type a pointer points to, through value markers
// and an alias chain (aliasEnd), or the type an alias chain ends at when
// applyTypeByName finds its Apply (#1533), else typ itself.
func (t *galaASTTransformer) applyTypeVia(lookup func(string) *transpiler.TypeMetadata, typ transpiler.Type) *transpiler.TypeMetadata {
	typ = unwrapValueMarkers(typ)
	if _, isPtr := typ.(transpiler.PointerType); !isPtr {
		switch end := t.aliasEnd(typ).(type) {
		case nil:
		case transpiler.PointerType:
			typ = end
		default:
			// The type an alias names, when its Apply is no Go function
			// type's (applyTypeByName); else the alias as before.
			if end = t.ownNamesBare(end); !transpiler.IsUnusable(end) {
				if meta := t.applyTypeByName(end.BaseName()); meta != nil {
					return meta
				}
			}
		}
	}
	if ptr, isPtr := typ.(transpiler.PointerType); isPtr {
		return t.pointeeApplyType(lookup, unwrapValueMarkers(ptr.Elem))
	}
	if transpiler.IsUnusable(typ) {
		return nil
	}
	return lookup(typ.BaseName())
}

// aliasEnd is the type the alias typ, spelled as this file writes it, names
// through a chain of aliases (aliasEndIn); nil when typ is no alias. A type
// parameter is never read as an alias of its name.
func (t *galaASTTransformer) aliasEnd(typ transpiler.Type) transpiler.Type {
	if transpiler.IsUnusable(typ) || t.isActiveTypeParam(typ.BaseName()) {
		return nil
	}
	return t.aliasEndIn("", typ)
}

// pointerOf is typ as a pointer type, through value markers and an alias of
// one this package declares (`type NodeRef *Node`), and false when typ is no
// pointer. A type parameter is never read as an alias of its name.
func (t *galaASTTransformer) pointerOf(typ transpiler.Type) (transpiler.PointerType, bool) {
	typ = unwrapValueMarkers(typ)
	if ptr, isPtr := typ.(transpiler.PointerType); isPtr {
		return ptr, true
	}
	ptr, isPtr := t.aliasEnd(typ).(transpiler.PointerType)
	return ptr, isPtr
}

// aliasEndIn is the type the alias typ names, as package pkg spells it (""
// for this package), through a chain of aliases: a pointer, the type
// parameter one of another package's names, or the type the chain ends at;
// nil when typ is no alias or the chain cannot be followed. This package's
// alias is keyed by its bare name, another's by `pkg.Name`. While cur is
// spelled as this file writes it, a qualifier may be one of its import
// aliases and a bare name is this package's; this package's alias target
// keeps the names its file wrote. Once another package's alias is followed,
// every alias's type arguments and target are spelled with package names
// (qualifyIn, qualifiedAlias), where a bare name is a type parameter, never
// an alias, and a qualifier is followed only as recordedPackage accepts
// (#1469, #1516).
func (t *galaASTTransformer) aliasEndIn(pkg string, typ transpiler.Type) transpiler.Type {
	cur := typ
	// cur's qualifiers are this file's, not package names.
	written := pkg == ""
	// cur is spelled where typ is used, in the scope of the code there: a
	// bare name may be one of its type parameters. This package's alias
	// target is spelled at package scope, where they do not reach.
	atUse := written
	// From the second hop on, cur, when no alias, is the type the chain ends
	// at; typ itself, no alias, is none.
	for hop := range len(t.typeAliases) + 1 { // an alias cycle in malformed input cannot loop
		qual, bare := splitPackageQualifier(cur.BaseName())
		if qual == "" {
			qual = cur.GetPackage()
		}
		switch {
		case qual == "" && !written:
			// A type parameter, never an alias: the chain ends there.
			switch cur.(type) {
			case transpiler.NamedType, transpiler.BasicType:
				if !transpiler.IsPrimitiveType(bare) {
					return cur
				}
			}
			return nil
		case qual == "" || qual == pkg && (pkg != t.packageName || t.isOwnPath(namedBase(cur).ImportPath)):
			// pkg's own name; this package's only without another path
			// (an import sharing its name is not it, #1469).
		case written:
			// A qualifier this file wrote may be one of its import aliases.
			pkg = qual
			if actual, isImport := t.importManager.ResolveAlias(qual); isImport {
				if actual == t.packageName {
					// An import sharing this package's name is not this
					// package; aliases are keyed by package name (#1469).
					return nil
				}
				pkg = actual
			}
		case qual == t.packageName && t.isOwnPath(namedBase(cur).ImportPath):
			// This package's, as a name this file wrote reads (qualifyIn).
			pkg = ""
		case !t.recordedPackage(cur, qual):
			return nil
		default:
			pkg = qual
		}
		if pkg == t.packageName {
			pkg = ""
		}
		var target transpiler.Type
		if pkg == "" && written {
			// A generic alias's target with its type arguments substituted, or
			// none when they are not given.
			next, isAlias := t.aliasTargetByKey(bare, cur)
			if !isAlias {
				if _, declared := t.typeAliases[bare]; declared {
					// An alias whose target cannot be instantiated.
					return nil
				}
				return endOf(cur, hop)
			}
			target, atUse = next, false
		} else {
			key := bare
			if pkg != "" {
				key = pkg + "." + bare
			}
			if _, isAlias := t.typeAliases[key]; !isAlias {
				return endOf(cur, hop)
			}
			if written {
				// The type arguments this file wrote, spelled with package
				// names as the alias's target is (#1516).
				keep := func(string) bool { return false }
				if atUse {
					keep = t.isActiveTypeParam
				}
				q, ok := t.qualifyIn(cur, "", keep)
				if !ok {
					return nil
				}
				cur = q
			}
			next, isAlias := t.qualifiedAlias(key, pkg, cur)
			if !isAlias {
				return nil
			}
			target, written = next, false
		}
		cur = unwrapValueMarkers(target)
		if ptr, isPtr := cur.(transpiler.PointerType); isPtr {
			if ptr.Elem == nil {
				return nil
			}
			if !written {
				// Spelled with package names, this package's too.
				ptr.Elem = t.ownNamesBare(ptr.Elem)
			}
			return ptr
		}
		if transpiler.IsUnusable(cur) {
			return nil
		}
	}
	return nil
}

// endOf is cur, the type an alias chain reached at hop, when an alias was
// followed to it; nil for the type the chain started at (hop 0).
func endOf(cur transpiler.Type, hop int) transpiler.Type {
	if hop == 0 {
		return nil
	}
	return cur
}

// qualifiedAlias is the target of the alias keyed key, of package pkg (""
// for this package), spelled with package names: what its package declares
// qualified with them (qualifyIn), and then typ's type arguments
// substituted, which are spelled with them too. An alias that is one of its
// type parameters is that type argument alone.
func (t *galaASTTransformer) qualifiedAlias(key, pkg string, typ transpiler.Type) (transpiler.Type, bool) {
	next, isAlias := t.typeAliases[key]
	if !isAlias || next.IsNil() {
		return nil, false
	}
	var params []string
	if meta := t.getTypeMeta(key); meta != nil {
		params = meta.TypeParams
	}
	gen, isGeneric := typ.(transpiler.GenericType)
	if isGeneric != (len(params) > 0) || isGeneric && len(gen.Params) != len(params) {
		// The target cannot be instantiated: as declared it would hand its
		// parameter names (`T`) on as if they were types.
		return nil, false
	}
	declared, ok := t.qualifyIn(unwrapValueMarkers(next), pkg, func(n string) bool { return slices.Contains(params, n) })
	if !ok {
		return nil, false
	}
	if !isGeneric {
		return declared, true
	}
	if i := slices.Index(params, declared.BaseName()); i >= 0 {
		arg := gen.Params[i]
		return arg, arg != nil
	}
	// Its parameters are bare now: a qualified name is another package's type.
	args := make(map[string]transpiler.Type, len(params))
	for i, p := range params {
		args[p] = gen.Params[i]
	}
	return t.substituteGoTypeParams(declared, args), true
}

// ownNamesBare is typ with this package's qualifier, which qualifyIn gives
// the names this file writes, dropped again, through pointers, slices, maps,
// chans, funcs, struct and interface members and type arguments: this file
// names its own types bare.
func (t *galaASTTransformer) ownNamesBare(typ transpiler.Type) transpiler.Type {
	all := func(types []transpiler.Type) []transpiler.Type {
		out := make([]transpiler.Type, len(types))
		for i, a := range types {
			out[i] = t.ownNamesBare(a)
		}
		return out
	}
	switch v := typ.(type) {
	case transpiler.NamedType:
		qual, bare := splitPackageQualifier(v.Name)
		if qual == "" {
			qual = v.Package
		}
		if qual == t.packageName && t.isOwnPath(v.ImportPath) {
			return transpiler.NamedType{Name: bare}
		}
	case transpiler.PointerType:
		v.Elem = t.ownNamesBare(v.Elem)
		return v
	case transpiler.ArrayType:
		v.Elem = t.ownNamesBare(v.Elem)
		return v
	case transpiler.ChanType:
		v.Elem = t.ownNamesBare(v.Elem)
		return v
	case transpiler.MapType:
		v.Key, v.Elem = t.ownNamesBare(v.Key), t.ownNamesBare(v.Elem)
		return v
	case transpiler.FuncType:
		v.Params, v.Results = all(v.Params), all(v.Results)
		return v
	case transpiler.GenericType:
		return transpiler.GenericType{Base: t.ownNamesBare(v.Base), Params: all(v.Params)}
	case transpiler.StructType, transpiler.InterfaceType:
		return transpiler.MapMembers(v, t.ownNamesBare)
	}
	return typ
}

// namedBase is typ's name, through a generic type's base; the zero
// NamedType for any other type.
func namedBase(typ transpiler.Type) transpiler.NamedType {
	if gen, ok := typ.(transpiler.GenericType); ok {
		typ = gen.Base
	}
	named, _ := typ.(transpiler.NamedType)
	return named
}

// isOwnPath reports whether path, a type's import path, is none or this
// package's own.
func (t *galaASTTransformer) isOwnPath(path string) bool {
	return path == "" || t.richAST != nil &&
		(path == t.richAST.OwnImportPath || path == t.richAST.OwnGoModImportPath)
}

// recordedPackage reports whether qual, the qualifier of typ as another
// package's metadata records it, names a GALA package this file knows: one
// typ's import path names so (never a Go package's), or else the one package
// so named. Never this package's name.
func (t *galaASTTransformer) recordedPackage(typ transpiler.Type, qual string) bool {
	if qual == t.packageName || t.richAST == nil {
		return false
	}
	if path := namedBase(typ).ImportPath; path != "" {
		if name, isGala := t.richAST.Packages[path]; isGala {
			return name == qual
		}
		// The Go module path a GALA package's import path maps to.
		for galaPath, goPath := range t.richAST.ImportPathMap {
			if goPath == path && t.richAST.Packages[galaPath] == qual {
				return true
			}
		}
		return false
	}
	n := 0
	for _, name := range t.richAST.Packages {
		if name == qual {
			n++
		}
	}
	return n == 1
}

// qualifyIn is typ, a type package pkg spells, read from this file: a bare
// name of one of pkg's own types qualified with pkg (or with std, which
// every package names bare), through pointers, slices, maps, chans, funcs,
// struct and interface members and type arguments; a predeclared name, a
// bare one keep reports (the type parameters typ is written over), a Go type
// (named by its import path) and one qualified with pkg or a package
// recordedPackage accepts kept. False for any other qualifier, and any other
// shape of another package's, whose names are not re-spelled here. pkg "" is
// a type this file writes, its names spelled as qualifyWritten does.
func (t *galaASTTransformer) qualifyIn(typ transpiler.Type, pkg string, keep func(string) bool) (transpiler.Type, bool) {
	switch v := typ.(type) {
	case transpiler.PointerType:
		elem, ok := t.qualifyIn(v.Elem, pkg, keep)
		if !ok {
			return nil, false
		}
		v.Elem = elem
		return v, true
	case transpiler.GenericType:
		base, ok := t.qualifyIn(v.Base, pkg, keep)
		if !ok {
			return nil, false
		}
		args, ok := t.qualifyAllIn(v.Params, pkg, keep)
		if !ok {
			return nil, false
		}
		return transpiler.GenericType{Base: base, Params: args}, true
	case transpiler.ArrayType:
		elem, ok := t.qualifyIn(v.Elem, pkg, keep)
		if !ok {
			return nil, false
		}
		v.Elem = elem
		return v, true
	case transpiler.ChanType:
		elem, ok := t.qualifyIn(v.Elem, pkg, keep)
		if !ok {
			return nil, false
		}
		v.Elem = elem
		return v, true
	case transpiler.StructType, transpiler.InterfaceType:
		ok := true
		members := transpiler.MapMembers(v, func(m transpiler.Type) transpiler.Type {
			q, qok := t.qualifyIn(m, pkg, keep)
			ok = ok && qok
			return q
		})
		return members, ok
	case transpiler.MapType:
		key, ok := t.qualifyIn(v.Key, pkg, keep)
		if !ok {
			return nil, false
		}
		elem, ok := t.qualifyIn(v.Elem, pkg, keep)
		if !ok {
			return nil, false
		}
		v.Key, v.Elem = key, elem
		return v, true
	case transpiler.FuncType:
		in, ok := t.qualifyAllIn(v.Params, pkg, keep)
		if !ok {
			return nil, false
		}
		out, ok := t.qualifyAllIn(v.Results, pkg, keep)
		if !ok {
			return nil, false
		}
		v.Params, v.Results = in, out
		return v, true
	case transpiler.BasicType:
		if transpiler.IsPrimitiveType(v.Name) || keep(v.Name) {
			return v, true
		}
		if pkg == "" {
			return t.qualifyWritten(v), true
		}
		return t.qualifyNameIn(v.Name, pkg), true
	case transpiler.NamedType:
		if v.ImportPath != "" {
			// Named by its import path wherever it is read.
			return v, true
		}
		qual, bare := splitPackageQualifier(v.Name)
		if qual == "" {
			qual = v.Package
		}
		switch {
		case pkg == "" && qual == "" && keep(bare):
			return v, true
		case pkg == "":
			return t.qualifyWritten(v), true
		case qual == pkg && keep(bare):
			return transpiler.NamedType{Name: bare}, true
		case qual == pkg:
			return v, true
		case qual != "":
			return v, t.recordedPackage(v, qual)
		case transpiler.IsPrimitiveType(v.Name) || keep(v.Name):
			return v, true
		}
		return t.qualifyNameIn(v.Name, pkg), true
	}
	// A shape that names no type to re-spell, as this file writes it.
	return typ, pkg == ""
}

// qualifyWritten is typ, a name this file writes, spelled with package
// names: one qualified with an import alias as the package it imports,
// named by that import's path too (as a type the analyzer resolves is), and
// a bare name of this package's (or std's) qualified with it. A predeclared
// name and a qualifier that names no import are kept.
func (t *galaASTTransformer) qualifyWritten(typ transpiler.Type) transpiler.Type {
	qual, bare := splitPackageQualifier(typ.BaseName())
	if qual == "" {
		qual = typ.GetPackage()
	}
	if qual == "" {
		if transpiler.IsPrimitiveType(bare) {
			return typ
		}
		// std's type only when the name, read here, is std's: a type of
		// this package, its functions' own included, shadows it.
		std := registry.StdPackageName + "." + bare
		if meta := t.getTypeMeta(bare); meta != nil && meta == t.getTypeMeta(std) {
			return transpiler.NamedType{Package: registry.StdPackageName, Name: bare}
		}
		return transpiler.NamedType{Package: t.packageName, Name: bare}
	}
	entry, isImport := t.importManager.GetByAlias(qual)
	if !isImport {
		return typ
	}
	// In this file a qualifier names its import, as Go reads it, even one
	// spelled like another package's name.
	return transpiler.NamedType{Package: entry.PkgName, Name: bare, ImportPath: entry.Path}
}

// qualifyAllIn is qualifyIn over each of types.
func (t *galaASTTransformer) qualifyAllIn(types []transpiler.Type, pkg string, keep func(string) bool) ([]transpiler.Type, bool) {
	out := make([]transpiler.Type, len(types))
	for i, typ := range types {
		q, ok := t.qualifyIn(typ, pkg, keep)
		if !ok {
			return nil, false
		}
		out[i] = q
	}
	return out, true
}

// qualifyNameIn is name, a bare name package pkg spells, as one of pkg's
// own types, or std's when pkg declares none of the name.
func (t *galaASTTransformer) qualifyNameIn(name, pkg string) transpiler.Type {
	if t.getTypeMeta(pkg+"."+name) == nil && t.getTypeMeta(registry.StdPackageName+"."+name) != nil {
		pkg = registry.StdPackageName
	}
	return transpiler.NamedType{Package: pkg, Name: name}
}

// pointeeApplyType is the metadata lookup finds for elem, a pointer's element
// type, unless elem is an interface: Go selects no method through a pointer
// to one.
func (t *galaASTTransformer) pointeeApplyType(lookup func(string) *transpiler.TypeMetadata, elem transpiler.Type) *transpiler.TypeMetadata {
	if transpiler.IsUnusable(elem) {
		return nil
	}
	meta := lookup(elem.BaseName())
	if meta == nil || meta.IsInterface {
		return nil
	}
	return meta
}

// applyTypeByName is applyTypeMeta for the type named name, except a type
// with no fields whose Apply a hand-written .go file declares: that type may
// be a Go function type (`type Option func(*Config)` with an Apply), whose
// value is called as the function it is.
func (t *galaASTTransformer) applyTypeByName(name string) *transpiler.TypeMetadata {
	meta := t.applyTypeMeta(name)
	if meta == nil || meta.Methods["Apply"] == nil {
		return nil
	}
	if meta.Methods["Apply"].GoDeclared && len(meta.FieldNames) == 0 && !meta.IsShorthand && !meta.IsSealed && !meta.IsInterface {
		return nil
	}
	return meta
}

// litApplyType is the metadata of the type of the composite literal cl when
// it has an Apply method, looked up by the name the literal writes, its
// package included (`pkg.T{...}`); compositeLitApplyType goes by the bare
// name alone.
func (t *galaASTTransformer) litApplyType(cl *ast.CompositeLit) *transpiler.TypeMetadata {
	switch name, qualified := qualifiedLitType(cl); {
	case qualified:
		// The qualifier names an import first, under its alias too, then a
		// type key of that name.
		pkg, bare, _ := strings.Cut(name, ".")
		if actual, ok := t.importManager.ResolveAlias(pkg); ok {
			if meta := t.applyTypeMeta(actual + "." + bare); meta != nil {
				return meta
			}
		}
		return t.applyTypeMeta(name)
	case name == "":
		return nil
	}
	return t.compositeLitApplyType(cl)
}

// qualifiedLitType is the name of the type of the composite literal cl, its
// type arguments left out, as the literal writes it: `pkg.T` (qualified) or
// `T`; "" for any other type expression.
func qualifiedLitType(cl *ast.CompositeLit) (name string, qualified bool) {
	typ := cl.Type
	switch x := typ.(type) {
	case *ast.IndexExpr:
		typ = x.X
	case *ast.IndexListExpr:
		typ = x.X
	}
	switch x := typ.(type) {
	case *ast.Ident:
		return x.Name, false
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok {
			return pkg.Name + "." + x.Sel.Name, true
		}
	}
	return "", false
}

// transformCallWithArgsCtx is the primary entry point for transforming GALA
// call expressions (functions, methods, constructors, companion-object Apply,
// etc.) into Go AST call expressions.
//
// The body is a thin dispatcher. Each numbered section delegates to a focused
// helper and either returns eagerly or falls through to the next section.
// The dispatcher is navigated in strict order:
//
//	Section 1  Copy method short-circuit                — inline
//	Section 1.5 Value called through its Apply          — valueApplyCallee
//	Section 2  Dispatch prelude                         — splitCallTarget, resolveReceiverTypeAndLookupKey
//	Section 3  Generic method → standalone function     — tryTransformGenericMethodAsFunction
//	Section 4  Regular method call                      — transformRegularMethodCall
//	Section 5  Regular function-call context gather     — collectFunctionCallContext
//	Section 5.5 Value called as a function              — checkValueCalledAsFunction
//	Section 6  Argument transformation                  — transformFunctionArgs
//	Section 6.9 Argument count of a GALA function       — paramList.checkPositional
//	Section 7  Named-args dispatch                      — handleNamedArgs(Func|)Call
//	Section 8  Default-arg injection                    — fillDefaultArgs
//	Section 9  StructMeta[T]() intrinsic                — transformStructMetaConstruction
//	Section 10 Companion Apply / struct construction    — tryTransformCompanionApplyOrStructCtor
//	Section 11 CompositeLit with Apply                  — tryTransformCompositeLitApply
//	Section 12.9 Type name called as a constructor      — checkTypeUsedAsConstructor
//	Section 13 Fallback: emit call verbatim             — inline
//
// When extending call-site behavior, add or modify a single section's helper
// rather than growing this dispatcher. Each helper is independently testable
// and carries its own doc comment describing the sub-path it handles.
func (t *galaASTTransformer) transformCallWithArgsCtx(fun ast.Expr, c callSrc) (lowered ast.Expr, err error) {
	// Bare Go builtins (append, len, panic, ...) are a hard error: they are the
	// last symbols that resolve with no import and no GALA declaration. Reject
	// them here where the call target and the symbol tables are both available.
	// Report at the callee identifier (the primary expr) so the caret spans the
	// builtin name, or at the argument list when there is no primary (calleePos).
	al, ac := c.anchor().start()
	fl, fc, exact := c.calleePos()
	if err := t.checkForbiddenGoBuiltinCall(fun, fl, fc, exact); err != nil {
		return nil, err
	}

	// Consume the expected-type hint (pushed by lowerAgainst
	// for the immediately-enclosing call). Removed eagerly so nested arg
	// transforms inside this call don't pick up the outer call's expectation
	// (B1).
	pendingExpected, pendingByName := t.expectedArgTypes.consumeSlot()

	// A function the package declares is called, never read as a same-named
	// type an import exports (`Void(3)` for `func Void(n int)`), so the
	// sections that read the callee as a type are skipped for it.
	ownFunc := t.namesOwnFunction(fun)

	// Sealed-variant type-arg propagation: when the expected type is a
	// generic sealed parent (e.g. `Step[int]`) and `fun` names one of its
	// variants without explicit type args (`StepA(...)`), inject the parent's
	// type args into `fun` so downstream codegen emits `StepA[int]{}.Apply(...)`.
	if pendingExpected != nil && !pendingExpected.IsNil() && !ownFunc {
		if rewritten, ok := t.injectSealedVariantTypeArgs(fun, pendingExpected); ok {
			fun = rewritten
		}
	}

	// --- Section 0.5: interface literal `Repo(Find = ...)` ---
	// See interface_literal.go.
	if !ownFunc {
		if expr, handled, err := t.tryTransformInterfaceLiteral(fun, c, pendingExpected); handled || err != nil {
			return expr, err
		}
	}

	// --- Section 1: Copy method short-circuit ---
	if sel, ok := fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Copy" {
		// Skip the struct-Copy short-circuit when the receiver is a package
		// identifier — `io.Copy(dst, src)` is a regular package-qualified
		// function call, not a struct `.Copy(field = value)` override.
		// Without this guard, the dispatcher tried to type-infer the package
		// name "io" as a struct receiver and bailed out with "type of
		// receiver unknown".
		if id, ok := sel.X.(*ast.Ident); ok && t.importManager.IsPackage(id.Name) {
			// Fall through to package-qualified function dispatch.
		} else if !t.callsOwnCopy(sel.X, c.args) {
			return t.transformCopyCall(sel.X, c.args)
		}
	}

	// --- Section 1.5: a value called through its Apply ---
	// A value whose type has an Apply (a val, var, literal, struct field, call
	// result, element or inout place) is called as `v.Apply(...)` written out is
	// (valueApplyCallee): a generic Apply lowers to its free function (Section
	// 3), any other is a method call whose arguments take its parameters'
	// types (Section 4). The zero-argument call does the same in
	// lowerCallSuffix.
	if callee, ok := t.valueApplyCallee(fun); ok {
		// A spread is told where it may go against the value's type, as
		// `Joiner.Apply`, not the bare method the call is lowered as.
		if slices.ContainsFunc(c.args.list, argSrc.spread) {
			if err := t.checkValueApplySpread(fun, c); err != nil {
				return nil, err
			}
		}
		addressed, err := t.addressedApplyCallee(callee, c, fl, fc)
		if err != nil {
			return nil, err
		}
		fun = addressed
	}

	// --- Section 2: Method/function dispatch prelude ---
	// Classify `fun` as either a package-qualified function call (receiver==nil)
	// or a method call (receiver, method, typeArgs populated). Extracted into
	// splitCallTarget as part of A1.
	receiver, method, typeArgs := t.splitCallTarget(fun)

	// A1: resolve the receiver type to a canonical form and compute the
	// package-agnostic lookup key used by the generic-method registry.
	recvType, lookupBaseName := t.resolveReceiverTypeAndLookupKey(receiver, method)
	// A struct field, `x.f(...)`, whose type has an Apply is called through
	// it (Section 1.5), now that the receiver's type is known.
	if receiver == nil || t.isImportIdent(receiver) {
		// A package's member is no field.
	} else if callee, ok := t.fieldApplyCallee(fun, recvType, lookupBaseName, method); ok {
		if slices.ContainsFunc(c.args.list, argSrc.spread) {
			meta := t.fieldApplyType(recvType, lookupBaseName, method)
			if err := t.checkApplySpread(meta, t.diagQualifier(meta.Package)+meta.Name, c); err != nil {
				return nil, err
			}
		}
		addressed, err := t.addressedApplyCallee(callee, c, fl, fc)
		if err != nil {
			return nil, err
		}
		fun = addressed
		receiver, method, typeArgs = t.splitCallTarget(fun)
		recvType, lookupBaseName = t.resolveReceiverTypeAndLookupKey(receiver, method)
	}
	// Before the generic rewrite and the regular dispatch, so both are covered.
	if err := t.checkMethodVisibility(receiver, method, lookupBaseName, c); err != nil {
		return nil, err
	}
	if err := t.checkTypeParamMethod(recvType, method, c); err != nil {
		return nil, err
	}
	if err := t.checkMethodEqualReentry(c, recvType, lookupBaseName, method); err != nil {
		return nil, err
	}

	// Check for generic method - try all possible package lookups
	// `d.Hs[0](3)` calls an element of a slice, array or map field: brackets
	// hold a method's type arguments only after a GALA method, as Go has no
	// generic ones. The field's type need not be known.
	element := receiver != nil && len(typeArgs) > 0 && !t.isImportIdent(receiver) &&
		!t.mayDeclareGenericMethod(lookupBaseName, recvType.GetPackage(), method)
	isGenericMethod := !element && (len(typeArgs) > 0 || t.isGenericMethodWithImports(lookupBaseName, recvType.GetPackage(), method))

	// --- Section 3: Generic method -> standalone function rewrite ---
	if receiver != nil && isGenericMethod {
		handled, expr, err := t.tryTransformGenericMethodAsFunction(c, receiver, method, typeArgs, recvType, lookupBaseName, pendingExpected)
		if err != nil {
			return nil, err
		}
		if handled {
			return expr, nil
		}
	}

	// A `var` field of function type holds the callee, as a `val` one's
	// `.Get()` reads it: a call of a function value (Section 5), not a method.
	varField := receiver != nil && !isGenericMethod && t.isFuncField(fun, lookupBaseName)
	if element && !t.marked(ast.Unparen(fun), operandElement) {
		// Brackets after no element known as one: `o.Mapp[string](f)`.
		meta, _ := t.getTypeMetaResolved(lookupBaseName)
		if err := t.checkUnknownMethod(c, receiver, meta, method, recvType); err != nil {
			return nil, err
		}
	}
	if varField || element {
		// In parentheses it is a value whatever the field is named, never
		// the type `h.Point` would name. The call is written without them.
		callee := &ast.ParenExpr{X: fun}
		fun, receiver, method = callee, nil, ""
		defer func() {
			if call, ok := lowered.(*ast.CallExpr); ok && call.Fun == callee {
				call.Fun = callee.X
			}
		}()
	}

	// --- Section 4: Regular method call (non-generic method or generic-method
	// lookup fell through). Covers both the path with method metadata and the
	// fallback when metadata cannot be resolved.
	if receiver != nil && !isGenericMethod && method != "" {
		return t.transformRegularMethodCall(c, receiver, method, recvType, lookupBaseName)
	}

	// --- Section 5: Regular function call context gathering ---
	callCtx := t.collectFunctionCallContext(fun, c.args, pendingExpected, pendingByName)
	callCtx.heldFunc = varField || t.marked(ast.Unparen(fun), operandElement)
	if fm := callCtx.funcMeta; fm != nil && len(fm.TypeParams) > 0 && fm.ReturnType != nil {
		defer func() {
			call, isCall := lowered.(*ast.CallExpr)
			if !isCall || err != nil {
				return
			}
			// Only the call of funcMeta itself, not one on its result
			// (`.Get()`) or another wrapping it, asked once its arguments
			// are lowered, as Go reads them, in the scope they were lowered
			// in.
			if fn, isFunc := t.galaFunc(call); isFunc && fn == fm && t.settlesEveryTypeParam(fm, &callCtx, call) {
				if t.certainCalls == nil {
					t.certainCalls = make(map[*ast.CallExpr]bool)
				}
				t.certainCalls[call] = true
			}
		}()
	}
	if err := t.checkConstraintInference(c, callCtx); err != nil {
		return nil, err
	}

	// --- Section 5.5: a value whose type is not a function, called anyway ---
	// Checked before the arguments are transformed, so named arguments or an
	// argument that fails to transform cannot preempt it with an error about
	// the arguments. A type with an Apply method was called through it (Section
	// 1.5). See value_called_as_function.go.
	if err := t.checkValueCalledAsFunction(fun, c); err != nil {
		return nil, err
	}

	// --- Section 5.9: where a spread argument goes ---
	// Checked before the arguments are lowered, which checks what a spread
	// holds (GALA-E0138) against the parameter it fills.
	if err := t.checkSpreadPlacement(fun, c, callCtx); err != nil {
		return nil, err
	}

	// --- Section 6: Argument transformation ---
	// Walks the argument list, classifying each arg as positional or named,
	// and resolves an expected type for each from the gathered callCtx.
	args, namedArgs, hasSpread, err := t.transformFunctionArgs(fun, c, &callCtx)
	if err != nil {
		return nil, err
	}
	if err := t.checkPtrCallTypeArgs(fun, c.args, args, namedArgs, callCtx); err != nil {
		return nil, err
	}
	if err := t.checkGenericFuncConstArgs(c, args, namedArgs, callCtx); err != nil {
		return nil, err
	}
	if err := t.checkFuncLambdaResults(c, args, namedArgs, callCtx); err != nil {
		return nil, err
	}
	if err := t.checkConstraintTypeArgs(c, callCtx); err != nil {
		return nil, err
	}
	if fm := callCtx.funcMeta; fm != nil {
		if ownFunc {
			t.noteReentryCall(c, t.reentryKey(fm.Name, ""))
		}
		if len(fm.TypeParams) > 0 {
			if err := t.checkEqualReentry(c, fm.Name, fm.TypeParams, fm.TypeParamConstraints, boundTypeArgs(callCtx)); err != nil {
				return nil, err
			}
			if err := t.checkTypeParamArgsAgree(fun, c, args, namedArgs, fm); err != nil {
				return nil, err
			}
		}
	}

	// --- Section 6.5: opaque-type conversion `UserID(x)` ---
	// A Go conversion; a direct conversion between two opaque types is
	// rejected (opaque.go). Any other arity is left to Go, which names it.
	if len(namedArgs) == 0 && !hasSpread && !ownFunc {
		// Read through parentheses: `(OrderID)(id)` is `OrderID(id)`.
		if target := t.opaqueConversionCallee(ast.Unparen(fun)); target != nil {
			if len(args) == 1 {
				at := c.args.list[0].at()
				if err := t.checkOpaqueConversion(target, t.astTypeToTranspilerType(ast.Unparen(fun)), args[0], at); err != nil {
					return nil, err
				}
			}
			return &ast.CallExpr{Fun: fun, Args: args}, nil
		}
	}

	// --- Section 6.9: argument count of a GALA function (GALA-E0082) ---
	// A positional call is checked here; a call with named arguments is
	// checked as its arguments are laid out (handleNamedArgsFuncCall). A
	// spread argument fills an unknown number of parameters, and only the
	// variadic last one (checkSpreadPlacement).
	if callCtx.funcMeta != nil && !hasSpread && len(namedArgs) == 0 {
		if err := funcParamList(callCtx.funcMeta.Name, callCtx.funcMeta).checkPositional(len(args), al, ac); err != nil {
			return nil, err
		}
	}

	// --- Section 7: Named-args dispatch ---
	if len(namedArgs) > 0 {
		if callCtx.funcMeta != nil {
			expr, err := t.handleNamedArgsFuncCall(fun, args, namedArgs, hasSpread, callCtx.funcMeta, callCtx.inferredTypeSubst, callCtx.settledTypeParams, c)
			// A result-only type parameter comes from the slot, as for a
			// positional call (section 12.5), over the arguments in order.
			if call, ok := expr.(*ast.CallExpr); ok && err == nil {
				call.Fun, err = t.injectFuncPhantomTypeArgs(call.Fun, callCtx.funcMeta, call.Args, call.Ellipsis != token.NoPos, pendingExpected,
					al, ac)
			}
			if err != nil {
				return nil, err
			}
			return expr, nil
		}
		// A Go function, or a value of function type: laid out by the Go
		// signature's parameter names, reported when there is none to read.
		if callCtx.goFuncParamTypes != nil && callCtx.applyMethodMeta == nil {
			callee := t.argCalleeName(ast.Unparen(fun))
			if callee == "" {
				callee = "this function"
			}
			return handleNamedArgsGoCall(fun, callCtx.goSig, goParamList(callee, callCtx.goSig), args, sortedNamedArgs(namedArgs), hasSpread, c)
		}
		if typeName := t.getBaseTypeName(fun); typeName != "" && !ownFunc {
			defer t.bindForwardAliases(typeName)()
		}
		return t.handleNamedArgsCall(fun, args, namedArgs, callCtx, c)
	}

	// --- Section 8: Default-arg injection for under-filled positional calls ---
	if callCtx.funcMeta != nil && len(callCtx.funcMeta.DefaultExprs) > 0 && len(args) < len(callCtx.funcMeta.ParamTypes) {
		filled, err := t.fillDefaultArgs(args, callCtx.funcMeta, callCtx.inferredTypeSubst, callCtx.settledTypeParams, al, ac)
		if err != nil {
			return nil, err
		}
		args = filled
	}

	// --- Section 9: StructMeta[T]() compiler intrinsic ---
	typeName := t.getBaseTypeName(fun)
	if isStructMetaIntrinsic(typeName) {
		return t.transformStructMetaConstruction(fun, al, ac)
	}

	// --- Section 10: Companion Apply / positional struct construction ---
	if typeName != "" && !ownFunc {
		handled, expr, err := t.tryTransformCompanionApplyOrStructCtor(fun, typeName, args, c.args, pendingExpected,
			callCtx.settledTypeParams, al, ac)
		if err != nil {
			return nil, err
		}
		if handled {
			return expr, nil
		}
	}

	// --- Section 11: CompositeLit with Apply method ---
	// A literal whose type is found only by its bare name; any other value
	// with an Apply was called through it in Section 1.5.
	if expr, handled := t.tryTransformCompositeLitApply(fun, args, hasSpread); handled {
		return expr, nil
	}

	// --- Section 12.5: Fill phantom return-only type params ---
	// A generic free function whose type param appears only in its return type
	// (not in any parameter) cannot have that param inferred by Go from the
	// call arguments. Emit explicit type args resolved from the type of the
	// slot the call fills, so the generated Go is concrete rather than an
	// uninstantiated `Fn(args)` that fails with "cannot infer".
	if fun, err = t.injectFuncPhantomTypeArgs(fun, callCtx.funcMeta, args, hasSpread, pendingExpected,
		al, ac); err != nil {
		return nil, err
	}

	// --- Section 12.9: a type name called as a constructor ---
	// Runs last, immediately before the verbatim fallback: every constructive
	// reading (struct ctor, companion Apply, sealed variant) is resolved in the
	// sections above and has already returned, so reaching here means the
	// callee names a type and nothing callable. See type_as_constructor.go.
	if !ownFunc {
		if err := t.checkTypeUsedAsConstructor(fun, fl, fc, exact); err != nil {
			return nil, err
		}
	}

	// --- Section 13: Fallback — emit the call verbatim. ---
	// The go_builtins.Panic wrapper lowers to Go's builtin `panic` in EVERY
	// position (statement, match-arm tail, value-returning function body). A
	// void wrapper call is not a Go terminating statement, so a value/tail
	// position would fail with "missing return"; the builtin terminates. The
	// now-unused go_builtins import is pruned by the import cleanup pass. GALA
	// source never spells bare `panic` — only emitted Go does, exactly like the
	// `.Size()` sugar's `len()`.
	return t.lowerPanicWrapperToBuiltin(&ast.CallExpr{Fun: fun, Args: args, Ellipsis: ellipsisPos(hasSpread)}), nil
}

// handleNamedArgsCall is a thin dispatcher for named-argument calls. It
// classifies the call site (GALA struct, sealed variant companion, or
// Go-imported type) and delegates the heavy lifting to a section helper:
//
//  1. extractTypeNameFromExpr — decode `fun` into (typeName, qualifiedName)
//  2. findSealedVariantFields → variantApplyArgs (fields=[])
//  3. buildStructLiteralWithNamedArgs (registered GALA struct)
//  4. buildGoCompositeLiteralWithNamedArgs (a Go struct of the package's own
//     .go files or of an imported Go package, checked against its fields;
//     else a Go-imported or dot-imported type with no type info)
//  5. fallthrough → coded semantic error
//
// Keeping the body a dispatcher matches the established A1 pattern for
// `transformCallWithArgsCtx` in this file: the numbered sections map to
// the helpers below and are easy to navigate.
func (t *galaASTTransformer) handleNamedArgsCall(fun ast.Expr, args []ast.Expr, namedArgs map[string]ast.Expr, callCtx functionCallContext, c callSrc) (ast.Expr, error) {
	line, col := c.anchor().start()
	// 1. Extract the type name for struct field lookup.
	typeName, qualifiedName := extractTypeNameFromExpr(fun)
	// A field takes one value: no spread fills it, by name as by position
	// (bindPositionalStructArgs). A callee that names no type is reported
	// below.
	for _, a := range c.args.list {
		if !a.spread() || qualifiedName == "" {
			continue
		}
		if name, _ := a.name(); name != "" {
			return nil, spreadFieldError(a, name, qualifiedName)
		}
	}

	// 2. GALA struct or sealed variant companion? Use qualifiedName so a
	// Go struct type (e.g., "go_struct_bridge.Cookie") does NOT resolve
	// to a same-named GALA type.
	resolvedTypeName := t.resolveStructTypeName(qualifiedName)
	if fields, ok := t.structFields[resolvedTypeName]; ok && t.goStructWithGalaMethods(fun, resolvedTypeName) == nil {
		meta := t.getTypeMeta(resolvedTypeName)
		// Sealed variant companion (empty struct with Apply method).
		// Variants are registered with nil fields because the companion
		// struct is empty; field info lives in the parent sealed type.
		if len(fields) == 0 && len(namedArgs) > 0 {
			// Scope the sealed-parent lookup to the variant's own package.
			// resolvedTypeName is fully qualified (e.g. "pkg_a.B"), so the
			// segment before the last "." is the package the variant came
			// from — using it prevents a same-named variant in another
			// package from shadowing the local one via map-iteration order.
			variantPkg, _ := splitPackageQualifier(resolvedTypeName)
			variantFieldNames, found, ferr := t.findSealedVariantFields(typeName, variantPkg, line, col)
			if ferr != nil {
				return nil, ferr
			}
			if found {
				if err := checkUnknownStructFields(qualifiedName, variantFieldNames, c.args); err != nil {
					return nil, err
				}
				// The positional arguments bind type parameters as the named
				// ones do.
				inferArgs, err := bindPositionalStructArgs(qualifiedName, variantFieldNames, args, namedArgs, c)
				if err != nil {
					return nil, err
				}
				variantFun, err := t.inferVariantTypeArgs(fun, callCtx.variant, callCtx.variantParent, inferArgs, line, col)
				if err != nil {
					return nil, err
				}
				var apply *transpiler.MethodMetadata
				if meta != nil {
					apply = meta.Methods["Apply"]
				}
				ordered, err := t.variantApplyArgs(variantFun, typeName, apply, variantFieldNames, args, namedArgs, callCtx.settledTypeParams, line, col)
				if err != nil {
					return nil, err
				}
				return applyCall(variantFun, ordered), nil
			}
		}
		// A sealed parent is no construction target: its fields are the
		// merged payloads of its cases, and a literal of it is none of them.
		if meta != nil && meta.IsSealed {
			return nil, t.typeAsConstructorErrorAt(fun, meta, c)
		}
		// 3. Regular GALA struct construction with named args. A named
		// argument matching no field is reported as itself: before the
		// missing-field check, which would otherwise name the field the author
		// thought they had just written, and before type-argument inference,
		// which would blame the type argument that field was to bind.
		if err := checkUnknownStructFields(qualifiedName, fields, c.args); err != nil {
			return nil, err
		}
		if len(args) > len(fields) {
			return nil, structTooManyArgsError(qualifiedName, fields, len(c.args.list), line, col)
		}
		namedArgs, err := bindPositionalStructArgs(qualifiedName, fields, args, namedArgs, c)
		if err != nil {
			return nil, err
		}
		// Another package's struct is not constructible here when the literal
		// would set a field private to that package.
		provided := func(_ int, name string) bool { _, ok := namedArgs[name]; return ok }
		if err := t.checkPrivateFieldCtor(fun, meta, fields, provided, c); err != nil {
			return nil, err
		}
		return t.buildStructLiteralWithNamedArgs(fun, typeName, resolvedTypeName, fields, namedArgs, callCtx.slotType, callCtx.settledTypeParams, line, col)
	}

	// 4. A Go struct the Go type info describes: one the package's own
	// hand-written .go files declare, or one from an imported Go package. Its
	// fields are plain Go fields, never Immutable-wrapped, so the named
	// arguments become a Go composite literal as they are.
	if td := callCtx.goStruct; td != nil {
		if err := checkUnknownStructFields(qualifiedName, td.FieldOrder, c.args); err != nil {
			return nil, err
		}
		if len(args) > 0 {
			return nil, galaerr.NewSemanticErrorAt(line, col, fmt.Sprintf(
				"%s is a Go struct: construct it with named arguments only, one per field", qualifiedName))
		}
		if err := goStructTypeArgsError(fun, td, line, col); err != nil {
			return nil, err
		}
		return buildGoCompositeLiteralWithNamedArgs(fun, namedArgs, t.sortKeyValueExprs), nil
	}
	// Otherwise a Go-imported type with no type info (direct or dot-imported).
	if t.isGoImportedType(fun) {
		return buildGoCompositeLiteralWithNamedArgs(fun, namedArgs, t.sortKeyValueExprs), nil
	}
	// Dot-imported types (bare or generic). The base of a generic
	// instantiation `Foo[A]` / `Foo[A, B]` is wrapped in IndexExpr /
	// IndexListExpr; unwrap to the underlying ident before checking the
	// dot-import set, otherwise generic Go-style block-form structs
	// declared in a dot-imported package fall through to the "named
	// arguments only supported..." error while their non-generic peers
	// succeed.
	if unwrapToBaseIdent(fun) != nil {
		for _, pkg := range t.importManager.GetDotImports() {
			if pkg != "std" && pkg != t.packageName {
				return buildGoCompositeLiteralWithNamedArgs(fun, namedArgs, t.sortKeyValueExprs), nil
			}
		}
	}

	// 5. No match — the caller used named args against something we can't
	// construct with them. Emit a positioned semantic error.
	return nil, galaerr.NewSemanticErrorAt(line, col, fmt.Sprintf("named arguments only supported for Copy method or struct construction (type: %s)", typeName))
}

// checkPositionalAfterNamed reports the first positional argument written
// after a named one in args, the arguments of any call (GALA-E0105): once an
// argument is named, every later one is named too. Positional arguments fill
// the leading parameters or fields, so one after a named argument has no
// position to take. copyCall is set for a `.Copy(...)` call, whose overrides
// are all named, so its hint does not suggest moving the argument.
func checkPositionalAfterNamed(args argsSrc, copyCall bool) error {
	var firstNamed string
	for _, arg := range args.list {
		if name, _ := arg.name(); name != "" {
			if firstNamed == "" {
				firstNamed = name
			}
			continue
		}
		if firstNamed != "" {
			// The argument is quoted when it is short and on one line; the
			// span underlines it either way.
			quoted := "a positional argument"
			if text := arg.at().sourceText(); quotable(text) {
				quoted = "positional argument `" + text + "`"
			}
			hint := "name it, or move it before the named arguments"
			if copyCall {
				hint = "name it: Copy overrides are all named, Copy(field = value)"
			}
			r := arg.at().rng()
			return spanErrorAt(galaerr.CodePositionalAfterNamed, r, r,
				fmt.Sprintf("%s follows named argument `%s`", quoted, firstNamed), hint)
		}
	}
	return nil
}

// checkDuplicateNamedArgs reports the second argument of c, any call, that
// names the same parameter, field or method as an earlier one (GALA-E0136).
// Every call form collects its named arguments by name, so without this a
// later value would silently replace an earlier one. Like
// checkPositionalAfterNamed it reads only the argument list, so it runs before
// the callee is resolved, and every layout of named arguments (layoutArgs,
// struct construction, interface literals) relies on it. It runs for every call,
// and argument lists are short, so it compares names pairwise rather than
// building a set.
func checkDuplicateNamedArgs(c callSrc) error {
	for i, arg := range c.args.list {
		name, at := arg.name()
		if name == "" {
			continue
		}
		for _, earlier := range c.args.list[:i] {
			if n, _ := earlier.name(); n == name {
				return duplicateArgumentError(at, name, c.calleeText(), false)
			}
		}
	}
	return nil
}

// checkNamedFillsPositional reports the first named argument of c, as
// written, that names one of the leading npos of params, which positional
// arguments already fill (GALA-E0136).
func checkNamedFillsPositional(c callSrc, params []string, npos int) error {
	filled := params[:min(npos, len(params))]
	for _, a := range c.args.list {
		if name, at := a.name(); name != "" && slices.Contains(filled, name) {
			return duplicateArgumentError(at, name, c.calleeText(), true)
		}
	}
	return nil
}

// duplicateArgumentError is GALA-E0136 at at, the name of the argument that
// gives the parameter, field or method name its second value: after a named
// argument, or after a positional one when byPosition is set. callee is the
// call's source text (calleeText), named in the message unless it is "", too
// long to quote.
func duplicateArgumentError(at srcNode, name, callee string, byPosition bool) error {
	how := "more than once"
	if byPosition {
		how = "both by position and by name"
	}
	msg := fmt.Sprintf("argument `%s` is given %s", name, how)
	if callee != "" {
		msg += " in call to `" + callee + "`"
	}
	r := at.rng()
	return spanErrorAt(galaerr.CodeDuplicateArgument, r, r, msg,
		"remove the duplicate; each parameter, field or method takes one argument")
}

// bindPositionalStructArgs binds the positional arguments of a construction
// that also names some fields to the struct's leading fields, the rule a
// function call follows for its parameters, and returns them merged with the
// named ones. A spread argument and a field given both ways are errors;
// arguments beyond the fields are left for the caller to report.
func bindPositionalStructArgs(qualifiedName string, fields []string, args []ast.Expr, namedArgs map[string]ast.Expr, c callSrc) (map[string]ast.Expr, error) {
	if len(args) == 0 {
		return namedArgs, nil
	}
	// The positional arguments come first (checkPositionalAfterNamed, run on
	// every call), so argument i of the list is args[i].
	bound := maps.Clone(namedArgs)
	for i, arg := range args[:min(len(args), len(fields))] {
		if a := c.args.list[i]; a.spread() {
			return nil, spreadFieldError(a, fields[i], qualifiedName)
		}
		bound[fields[i]] = arg
	}
	if err := checkNamedFillsPositional(c, fields, len(args)); err != nil {
		return nil, err
	}
	return bound, nil
}

// spreadFieldError reports the spread argument a filling field of the struct
// qualifiedName, by position or by name: a field takes one value.
func spreadFieldError(a argSrc, field, qualifiedName string) error {
	line, col := a.at().start()
	return galaerr.NewSemanticErrorAt(line, col,
		fmt.Sprintf("a spread argument cannot fill field %q in construction of %q", field, qualifiedName))
}

// goStructWithGalaMethods is the Go type info of fun, the callee of a
// construction by field names, when it is a struct that hand-written Go declares
// and GALA only gives methods; nil otherwise. key is its key in structFields,
// which holds no fields for it: they are Go's.
func (t *galaASTTransformer) goStructWithGalaMethods(fun ast.Expr, key string) *transpiler.GoTypeData {
	meta := t.typeMetas[key]
	_, name := extractTypeNameFromExpr(fun)
	if meta == nil || declaredInGala(meta) || meta.IsSealed || len(meta.FieldNames) > 0 || goDeclared(meta) || t.isLocalStruct(name) {
		return nil
	}
	if td := t.goStructTypeData(fun); td != nil {
		return td
	}
	if td := t.dotImportedGoTypeWithGalaMethods(name); td != nil && td.Kind == "struct" {
		return td
	}
	return nil
}

// checkUnknownStructFields reports named arguments that match no field of the
// struct being constructed (a shorthand or block-form GALA struct, or a Go
// struct the Go type info describes), pointing at the first one. Unlike the
// required-field check it applies to every struct: for a GALA struct the
// literal is built from its fields, so an argument naming none of them was
// dropped. A field named twice is reported for every call
// (checkDuplicateNamedArgs).
func checkUnknownStructFields(qualifiedName string, fields []string, args argsSrc) error {
	var unknown []string
	var line, col int
	for _, arg := range args.list {
		name, at := arg.name()
		if name == "" || slices.Contains(fields, name) {
			continue
		}
		if len(unknown) == 0 {
			line, col = at.start()
		}
		unknown = append(unknown, name)
	}
	if len(unknown) == 0 {
		return nil
	}
	return unknownStructFieldError(qualifiedName, unknown, fields, line, col)
}

// extractTypeNameFromExpr decodes a call target into (typeName, qualifiedName).
// typeName is the bare identifier used for code generation; qualifiedName
// includes any package qualifier (e.g., "go_struct_bridge.Cookie") so
// downstream lookups can distinguish a Go type from a same-named GALA type.
// Handles Ident, IndexExpr, IndexListExpr, and SelectorExpr shapes.
func extractTypeNameFromExpr(fun ast.Expr) (typeName, qualifiedName string) {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name, f.Name
	case *ast.IndexExpr:
		return decodeGenericBase(f.X)
	case *ast.IndexListExpr:
		return decodeGenericBase(f.X)
	case *ast.SelectorExpr:
		qn := f.Sel.Name
		if pkgId, ok := f.X.(*ast.Ident); ok {
			qn = pkgId.Name + "." + f.Sel.Name
		}
		return f.Sel.Name, qn
	}
	return "", ""
}

// decodeGenericBase is the Ident/SelectorExpr branch shared by IndexExpr
// and IndexListExpr in extractTypeNameFromExpr — the generic's base expr
// is either a bare identifier or a package-qualified selector.
func decodeGenericBase(x ast.Expr) (string, string) {
	switch b := x.(type) {
	case *ast.Ident:
		return b.Name, b.Name
	case *ast.SelectorExpr:
		qn := b.Sel.Name
		if pkgId, ok := b.X.(*ast.Ident); ok {
			qn = pkgId.Name + "." + b.Sel.Name
		}
		return b.Sel.Name, qn
	}
	return "", ""
}

// inferVariantTypeArgs adds type arguments to a generic sealed variant built
// with named arguments and none or only its leading type arguments written,
// inferred from the argument values against the variant's field types. With
// none written it returns fun unchanged when inference cannot bind every type
// parameter; a partial list that cannot be completed is an error.
func (t *galaASTTransformer) inferVariantTypeArgs(fun ast.Expr, sv *transpiler.SealedVariant, parent *transpiler.TypeMetadata, namedArgs map[string]ast.Expr, line, col int) (ast.Expr, error) {
	base, written := splitCallFunTypeArgs(fun)
	switch base.(type) {
	case *ast.Ident, *ast.SelectorExpr:
	default:
		return fun, nil
	}
	if sv == nil || parent == nil || len(written) >= len(parent.TypeParams) {
		return fun, nil
	}
	inferred := t.writtenTypeArgs(parent.TypeParams, written)
	var types []transpiler.Type
	var vals []ast.Expr
	for i, fieldName := range sv.FieldNames {
		if val, ok := namedArgs[fieldName]; ok && i < len(sv.FieldTypes) {
			types, vals = append(types, sv.FieldTypes[i]), append(vals, val)
		}
	}
	t.unifyFieldArgsForInference(types, vals, parent.TypeParams, parent.TypeParamConstraints, inferred)
	instantiated, missing := t.completeTypeArgs(base, parent.TypeParams, written, inferred)
	switch {
	case missing == nil:
		return instantiated, nil
	case len(written) > 0:
		_, qualified := extractTypeNameFromExpr(base)
		pkgQualifier, bareName := splitPackageQualifier(qualified)
		return nil, t.uninferredVariantError(sealedVariant{parent, pkgQualifier, bareName}, "(...)", inferred, missing, line, col)
	}
	return fun, nil
}

// applyCall is `Companion{}.Apply(args)`, a call of a companion's Apply.
func applyCall(companion ast.Expr, args []ast.Expr) ast.Expr {
	return &ast.CallExpr{
		Fun:  &ast.SelectorExpr{X: &ast.CompositeLit{Type: companion}, Sel: ast.NewIdent("Apply")},
		Args: args,
	}
}

// variantApplyArgs orders the arguments of a call of a sealed case's
// constructor by its fields: the positional ones first, then the named ones,
// and for a field given neither way its declared default (see the companion
// Apply's DefaultExprs). A field left out that has no default is reported
// as for a struct (GALA-E0045).
func (t *galaASTTransformer) variantApplyArgs(fun ast.Expr, typeName string, apply *transpiler.MethodMetadata, fieldNames []string, args []ast.Expr, namedArgs map[string]ast.Expr, settled map[string]bool, line, col int) ([]ast.Expr, error) {
	if len(args) > len(fieldNames) {
		return nil, galaerr.NewCodedSemanticError(galaerr.CodeMissingStructField, line, col,
			fmt.Sprintf("%q has %d fields, but %d arguments are given", typeName, len(fieldNames), len(args)),
			"remove the extra arguments")
	}
	ordered := make([]ast.Expr, len(fieldNames))
	var missing []string
	defaults := make(map[string]transpiler.DefaultExpr)
	for i, name := range fieldNames {
		if apply != nil {
			if def, ok := apply.DefaultExprs[i]; ok {
				defaults[name] = def
			}
		}
		if i < len(args) {
			ordered[i] = args[i]
			continue
		}
		if val, ok := namedArgs[name]; ok {
			ordered[i] = val
			continue
		}
		if _, ok := defaults[name]; !ok {
			missing = append(missing, name)
			continue
		}
		val, err := t.caseFieldDefault(apply, i, &ast.CompositeLit{Type: fun}, t.astTypeToTranspilerType(fun), settled, line, col)
		if err != nil {
			return nil, err
		}
		ordered[i] = val
	}
	if len(missing) > 0 {
		return nil, missingStructFieldsError(typeName, missing, defaults, fieldNames, line, col)
	}
	return ordered, nil
}

// buildStructLiteralWithNamedArgs emits `TypeName[TypeArgs]{field: value, ...}`
// for a known GALA struct. It handles three concerns in order:
//
//   - type-parameter inference when the call site omitted them (e.g.
//     `Tuple(V1 = x, V2 = y)` → `Tuple[string, int]{V1: ..., V2: ...}`),
//   - nil-into-immutable-field rejection (an ergonomic error pointing
//     at Option[T]/None instead of a Go nil-deref at runtime),
//   - NewImmutable() wrapping for each immutable field value.
func (t *galaASTTransformer) buildStructLiteralWithNamedArgs(
	fun ast.Expr,
	typeName, resolvedTypeName string,
	fields []string,
	namedArgs map[string]ast.Expr,
	slotType transpiler.Type,
	settled map[string]bool,
	line, col int,
) (ast.Expr, error) {
	immutFlags := t.structImmutFields[resolvedTypeName]
	fieldTypes := t.structFieldTypes[resolvedTypeName]

	provided := func(_ int, fieldName string) bool { _, ok := namedArgs[fieldName]; return ok }
	typeExpr, err := t.inferTypeArgsFromNamedArgs(fun, typeName, resolvedTypeName, fields, namedArgs, slotType, line, col)
	if err != nil {
		return nil, t.preferMissingFieldError(err, typeName, resolvedTypeName, fields, provided, line, col)
	}
	typeArgSubst := t.structTypeArgSubst(typeExpr, resolvedTypeName)
	// As a positional construction's are: `Box(V = toFloat(n))` built as a
	// `Box[int]`. An alias's type arguments need not be its struct's, in
	// order, so its construction is not checked.
	_, isAlias := t.lookupTypeAlias(typeName)
	if typeMeta := t.getTypeMeta(resolvedTypeName); !isAlias && typeMeta != nil && len(typeMeta.TypeParams) > 0 {
		var given []string
		var vals []ast.Expr
		for _, fieldName := range fields {
			if val, ok := namedArgs[fieldName]; ok {
				given, vals = append(given, fieldName), append(vals, val)
			}
		}
		t.countFieldArgMismatches(typeExpr, typeMeta.TypeParams, resolvedTypeName, given, vals, argsSrc{})
	}

	var elts []ast.Expr
	for i, fieldName := range fields {
		val, ok := namedArgs[fieldName]
		if !ok {
			continue
		}
		if immutFlags != nil && i < len(immutFlags) && immutFlags[i] {
			if ident, isIdent := val.(*ast.Ident); isIdent && ident.Name == "nil" {
				return nil, galaerr.NewSemanticErrorAt(line, col, fmt.Sprintf(
					"cannot assign nil to immutable field '%s' — use Option[T] with None() for optional values, or 'var %s' to make it mutable",
					fieldName, fieldName))
			}
		}

		valExpr := val
		if immutFlags != nil && i < len(immutFlags) && immutFlags[i] {
			valExpr = t.wrapImmutableFieldValue(val, fieldTypes[fieldName], typeArgSubst)
		}
		elts = append(elts, &ast.KeyValueExpr{Key: ast.NewIdent(fieldName), Value: valExpr})
	}

	// Fields the call site left out take their declared default; one with no
	// default is required, and omitting it is an error rather than a silent
	// Go zero value. See struct_defaults.go.
	defaulted, err := t.fillOmittedStructFields(typeName, resolvedTypeName, fields, provided, typeArgSubst, settled, line, col, true, nil)
	if err != nil {
		return nil, err
	}
	elts = append(elts, defaulted...)

	return &ast.CompositeLit{Type: typeExpr, Elts: elts}, nil
}

// inferTypeArgsFromPositionalArgs returns the literal type for a positional
// generic struct construction; see structLiteralType. fields gives the
// position → field-name mapping.
func (t *galaASTTransformer) inferTypeArgsFromPositionalArgs(
	fun ast.Expr,
	typeName, resolvedTypeName string,
	fields []string,
	args []ast.Expr,
	slotType transpiler.Type,
	line, col int,
) (ast.Expr, error) {
	fieldTypes := t.structFieldTypes[resolvedTypeName]
	return t.structLiteralType(fun, typeName, resolvedTypeName, slotType, line, col,
		func(typeParams []string, constraints, inferred map[string]transpiler.Type) {
			var types []transpiler.Type
			var vals []ast.Expr
			for i, fieldName := range fields {
				if i >= len(args) {
					break
				}
				if fieldType, ok := fieldTypes[fieldName]; ok {
					types, vals = append(types, fieldType), append(vals, args[i])
				}
			}
			t.unifyFieldArgsForInference(types, vals, typeParams, constraints, inferred)
		})
}

// inferTypeArgsFromNamedArgs returns the literal type for a named-argument
// generic struct construction; see structLiteralType.
func (t *galaASTTransformer) inferTypeArgsFromNamedArgs(
	fun ast.Expr,
	typeName, resolvedTypeName string,
	fields []string,
	namedArgs map[string]ast.Expr,
	slotType transpiler.Type,
	line, col int,
) (ast.Expr, error) {
	fieldTypes := t.structFieldTypes[resolvedTypeName]
	return t.structLiteralType(fun, typeName, resolvedTypeName, slotType, line, col,
		func(typeParams []string, constraints, inferred map[string]transpiler.Type) {
			var types []transpiler.Type
			var vals []ast.Expr
			for _, fieldName := range fields {
				if val, ok := namedArgs[fieldName]; ok {
					if fieldType, ok := fieldTypes[fieldName]; ok {
						types, vals = append(types, fieldType), append(vals, val)
					}
				}
			}
			t.unifyFieldArgsForInference(types, vals, typeParams, constraints, inferred)
		})
}

// preferMissingFieldError returns the omitted-required-field error for a
// construction whose type arguments could not be inferred, when there is one:
// the missing field is often the one that would have bound them. Otherwise it
// returns inferErr.
func (t *galaASTTransformer) preferMissingFieldError(
	inferErr error,
	typeName, resolvedTypeName string,
	fields []string,
	provided func(i int, fieldName string) bool,
	line, col int,
) error {
	if _, missingErr := t.fillOmittedStructFields(typeName, resolvedTypeName, fields, provided, nil, nil, line, col, true, nil); missingErr != nil {
		return missingErr
	}
	return inferErr
}

// structLiteralType adds type arguments to a generic struct literal's type
// when the call site wrote none: those the field values determine (bind), then
// any left from slotType when it names the same struct (`val t Tag[int] =
// Tag(N = 1)`). A type parameter still undetermined is an error rather than an
// uninstantiated `Box{...}` literal, which Go rejects. fun is returned as is
// when it already has type arguments, names a non-generic type, or is an alias
// of an instantiated generic (`type IntPair Pair[int]`).
func (t *galaASTTransformer) structLiteralType(
	fun ast.Expr,
	typeName, resolvedTypeName string,
	slotType transpiler.Type,
	line, col int,
	bind func(typeParams []string, constraints, inferred map[string]transpiler.Type),
) (ast.Expr, error) {
	base, written := splitCallFunTypeArgs(fun)
	switch base.(type) {
	case *ast.Ident, *ast.SelectorExpr:
	default:
		return fun, nil
	}
	target, isAlias := t.lookupTypeAlias(typeName)
	if isAlias && typeName == resolvedTypeName && len(t.structFields[resolvedTypeName]) == 0 {
		// An alias of a field-less struct resolves to its own (field-less)
		// entry; its type parameters are the struct's it names. (A name with
		// fields is a struct, whatever alias of that name an import declares.)
		resolvedTypeName = t.resolveStructTypeName(t.followAliasChain(target).BaseName())
	}
	typeMeta := t.getTypeMeta(resolvedTypeName)
	if typeMeta == nil {
		return fun, nil
	}
	if isAlias && typeName != resolvedTypeName {
		return t.aliasLiteralType(fun, typeName, target, resolvedTypeName, typeMeta.TypeParams, typeMeta.TypeParamConstraints, slotType, line, col, bind)
	}
	if len(written) >= len(typeMeta.TypeParams) {
		return fun, nil
	}

	inferred := t.structTypeArgs(typeMeta.TypeParams, typeMeta.TypeParamConstraints, t.writtenTypeArgs(typeMeta.TypeParams, written), resolvedTypeName, slotType, bind)
	t.inferFromConstraints(typeMeta.TypeParams, typeMeta.TypeParamConstraints, inferred)
	instantiated, missing := t.completeTypeArgs(base, typeMeta.TypeParams, written, inferred)
	if missing != nil {
		return nil, t.uninferredTypeArgError(line, col, base, nil, typeMeta.TypeParams, inferred, missing)
	}
	return instantiated, nil
}

// structTypeArgs binds the type parameters of the generic struct
// resolvedTypeName that a construction determines: those in seed (the written
// ones, a leading part of the list as in `Pair[int](1, "a")` for `Pair[A,
// B]`), then the expected type's, then the fields' (bind). The expected type
// binds before the fields do, so an untyped constant takes the slot's type
// (`Box(1)` as a `Box[int64]` is a `Box[int64]`, not a `Box[int]`). seed is
// extended in place and returned. constraints are the type parameters'
// constraints, which bind reads.
func (t *galaASTTransformer) structTypeArgs(
	typeParams []string,
	constraints map[string]transpiler.Type,
	seed map[string]transpiler.Type,
	resolvedTypeName string,
	slotType transpiler.Type,
	bind func(typeParams []string, constraints, inferred map[string]transpiler.Type),
) map[string]transpiler.Type {
	for tp, typ := range t.slotTypeArgs(slotType, resolvedTypeName, typeParams) {
		if _, bound := seed[tp]; !bound {
			seed[tp] = typ
		}
	}
	bind(typeParams, constraints, seed)
	return seed
}

// aliasLiteralType is structLiteralType for a construction fun through the
// alias typeName of the generic struct resolvedTypeName (whose type parameters
// are structParams), target being the type the alias names. An alias of an
// instantiated generic (`type IntPair Pair[int]`), or one whose type arguments
// are all written, is returned as is. A generic alias written without (all of)
// its type arguments (`Twin(1, 2)` for `type Twin[T any] Pair[T]`) takes them
// from the struct's: what the alias and its written type arguments fix of
// them, then the expected type and the fields, matched against the struct type
// the alias names, so `Twin(1, 2)` is a `Twin[int]`. An alias type parameter
// still undetermined is an error, as for the struct itself.
func (t *galaASTTransformer) aliasLiteralType(
	fun ast.Expr,
	typeName string,
	target transpiler.Type,
	resolvedTypeName string,
	structParams []string,
	structConstraints map[string]transpiler.Type,
	slotType transpiler.Type,
	line, col int,
	bind func(typeParams []string, constraints, inferred map[string]transpiler.Type),
) (ast.Expr, error) {
	base, written := splitCallFunTypeArgs(fun)
	aliasMeta := t.getTypeMeta(typeName)
	if aliasMeta == nil || len(written) >= len(aliasMeta.TypeParams) {
		return fun, nil
	}
	aliasParams := aliasMeta.TypeParams
	inferred := t.writtenTypeArgs(aliasParams, written)

	// The struct type the alias names (`Pair[T]`) is the only route from the
	// struct's type arguments to the alias's: a parameter it does not mention
	// (`B` of `type Weird[A any, B any] Pair[A]`) must be written.
	named, isGeneric := t.aliasedStructType(target, aliasParams)
	if isGeneric && len(named.Params) == len(structParams) {
		fixed := t.aliasFixedStructArgs(named, structParams, aliasParams, inferred)
		structArgs := t.structTypeArgs(structParams, structConstraints, fixed, resolvedTypeName, t.followAliasChain(slotType), bind)
		// The first binding wins, as for the struct's own type parameters: a
		// later one that disagrees is left to Go's type check of the literal.
		for i, tp := range structParams {
			if typ, has := structArgs[tp]; has && !transpiler.IsUnusable(typ) {
				t.unifyForInference(named.Params[i], typ, aliasParams, inferred)
			}
		}
	}

	instantiated, missing := t.completeTypeArgs(base, aliasParams, written, inferred)
	if missing != nil {
		// An annotation spelled with the alias binds a missing type parameter
		// only through the struct type it names; for one that type does not
		// mention, the error asks for explicit type arguments instead.
		var yields transpiler.Type // nil: as for the struct itself
		if !isGeneric || !typeMentionsAllTypeParams(named, missing) {
			yields = transpiler.NilType{}
		}
		return nil, t.uninferredTypeArgError(line, col, base, yields, aliasParams, inferred, missing)
	}
	return instantiated, nil
}

// aliasedStructType is the generic type the alias target names, through any
// chain of aliases, over the alias's type parameters by their bare names (an
// imported alias's target spells them qualified, `shapes.T`).
func (t *galaASTTransformer) aliasedStructType(target transpiler.Type, aliasParams []string) (transpiler.GenericType, bool) {
	bare := make([]transpiler.Type, len(aliasParams))
	for i, tp := range aliasParams {
		bare[i] = transpiler.BasicType{Name: tp}
	}
	named, ok := t.substituteConcreteTypes(t.followAliasChain(target), aliasParams, bare).(transpiler.GenericType)
	return named, ok
}

// aliasFixedStructArgs returns what the alias fixes of its struct's type
// arguments (`int` of `type IntKeyed[V any] Entry[int, V]`), with the alias's
// type arguments bound so far substituted, keyed by the struct's type
// parameter. named is the struct type the alias names (aliasedStructType).
// Whether an argument is fixed is read before substituting: a bound type
// argument may itself be spelled with a type parameter of the enclosing
// function that shares an alias parameter's name (`Fn[T]` in `func g[T any]`).
func (t *galaASTTransformer) aliasFixedStructArgs(named transpiler.GenericType, structParams, aliasParams []string, bound map[string]transpiler.Type) map[string]transpiler.Type {
	unbound := make([]string, 0, len(aliasParams))
	for _, tp := range aliasParams {
		if _, has := bound[tp]; !has {
			unbound = append(unbound, tp)
		}
	}
	fixed := make(map[string]transpiler.Type)
	for i, tp := range structParams {
		if !typeMentionsTypeParam(named.Params[i], unbound) {
			fixed[tp] = t.substituteInType(named.Params[i], bound)
		}
	}
	return fixed
}

// typeMentionsAllTypeParams reports whether typ mentions every one of typeParams.
func typeMentionsAllTypeParams(typ transpiler.Type, typeParams []string) bool {
	for _, tp := range typeParams {
		if !typeMentionsTypeParam(typ, []string{tp}) {
			return false
		}
	}
	return true
}

// slotTypeArgs returns the type arguments slotType gives the generic struct
// resolvedTypeName (a structFields key) with typeParams, keyed by type
// parameter: none unless slotType instantiates that struct. A type argument
// naming a type parameter nothing has bound (the `B` of a callee's
// `Pair[A, B]`) gives nothing.
func (t *galaASTTransformer) slotTypeArgs(slotType transpiler.Type, resolvedTypeName string, typeParams []string) map[string]transpiler.Type {
	gen, ok := slotType.(transpiler.GenericType)
	if !ok || len(gen.Params) != len(typeParams) || t.resolveStructTypeName(gen.Base.String()) != resolvedTypeName {
		return nil
	}
	args := make(map[string]transpiler.Type, len(typeParams))
	for i, tp := range typeParams {
		if p := gen.Params[i]; t.slotTypeArgUsable(p) {
			args[tp] = p
		}
	}
	return args
}

// resultSlotTypeArgs is slotTypeArgs for a value whose type is result over
// typeParams — what a companion Apply or a generic function returns: the type
// arguments slotType gives typeParams where result matches it
// (`Pair[int, string]` binds both of a `Mk[A, B]` whose Apply returns
// `Pair[A, B]`).
func (t *galaASTTransformer) resultSlotTypeArgs(result transpiler.Type, typeParams []string, slotType transpiler.Type) map[string]transpiler.Type {
	if transpiler.IsUnusable(slotType) || transpiler.IsUnusable(result) {
		return nil
	}
	args := make(map[string]transpiler.Type, len(typeParams))
	slotType = t.followAliasChain(slotType)
	if !t.unifyForInference(result, slotType, typeParams, args) || len(args) == 0 {
		t.unifyThroughInterface(result, slotType, typeParams, args)
	}
	maps.DeleteFunc(args, func(_ string, p transpiler.Type) bool { return !t.slotTypeArgUsable(p) })
	return args
}

// unifyThroughInterface binds typeParams, into args, from a slot of a generic
// GALA interface type that a value of type result fills: `Array[T]` in an
// `Iterable[int, Array[int]]` slot. Each method the interface declares is unified with the
// same-named method of result's type, both instantiated (`Head() T` with
// `Head() int` binds T to int), so the binding is the one Go's
// implementation check would need.
func (t *galaASTTransformer) unifyThroughInterface(result, slotType transpiler.Type, typeParams []string, args map[string]transpiler.Type) {
	slotGen, ok := slotType.(transpiler.GenericType)
	if !ok || !typeMentionsTypeParam(result, typeParams) {
		return
	}
	iface := t.getTypeMeta(slotGen.Base.String())
	impl := t.getTypeMeta(result.BaseName())
	if iface == nil || !iface.IsInterface || impl == nil || impl.IsInterface || len(iface.TypeParams) != len(slotGen.Params) {
		return
	}
	var implArgs []transpiler.Type
	if g, ok := result.(transpiler.GenericType); ok {
		implArgs = g.Params
	}
	if len(impl.TypeParams) != len(implArgs) {
		return
	}
	signature := func(m *transpiler.MethodMetadata, params []string, typeArgs []transpiler.Type) transpiler.Type {
		ft := transpiler.FuncType{Params: m.ParamTypes, Variadic: m.Variadic && len(m.ParamTypes) > 0}
		if transpiler.HasResult(m.ReturnType) {
			ft.Results = []transpiler.Type{m.ReturnType}
		}
		return t.substituteConcreteTypes(ft, params, typeArgs)
	}
	for _, name := range slices.Sorted(maps.Keys(iface.Methods)) {
		if len(args) == len(typeParams) {
			return
		}
		want := iface.Methods[name]
		have := impl.Methods[name]
		if have == nil || len(have.TypeParams) > 0 || len(have.ParamTypes) != len(want.ParamTypes) {
			continue
		}
		t.unifyForInference(signature(have, impl.TypeParams, implArgs), signature(want, iface.TypeParams, slotGen.Params), typeParams, args)
	}
}

// slotTypeArgUsable reports whether p, a type argument an expected type
// gives, binds a type parameter: not one naming a type parameter nothing has
// bound (the `B` of a callee's `Pair[A, B]`).
func (t *galaASTTransformer) slotTypeArgUsable(p transpiler.Type) bool {
	return !typeHasMaskedPart(p) && !t.typeMentionsUnresolvedTypeParam(p)
}

// uninferredTypeArgError reports the type parameters of the generic
// construction base that neither its fields or arguments nor its expected
// type determine. yields is the type a companion construction's value has,
// over typeParams (what its Apply returns); nil means base is a struct,
// whose value is its own instantiation.
//
// The examples it prints are valid GALA where the call is: the constructor,
// and a type of its package, are named as they are reachable there
// (callSiteQualifier), and every type argument is the one the construction
// does fix, or the placeholder `int` for one it leaves open. The remedy is
// part of the message, so the error carries no separate hint (see
// isUninferredTypeArgError).
func (t *galaASTTransformer) uninferredTypeArgError(line, col int, base ast.Expr, yields transpiler.Type, typeParams []string, inferred map[string]transpiler.Type, missing []string) error {
	_, qualified := extractTypeNameFromExpr(base)
	return t.uninferredTypeArgErrorNamed(line, col, t.callSiteName(qualified), yields, typeParams, inferred, missing, nil)
}

// receiverSubst maps the type parameters of a method's receiver type to the
// type arguments a call's receiver passes for them (`U` for the `T` of a
// `Box[U]`); one with no known argument is left out. A method's result names
// the receiver's type parameters beside its own, which are substituted
// together: one after the other, a receiver type argument spelled like a
// method type parameter would be taken for it.
func receiverSubst(params []string, types []transpiler.Type) typeSubstMap {
	m := typeSubstMap{}
	for i, p := range params[:min(len(params), len(types))] {
		m[p] = types[i]
	}
	return m
}

// uninferredTypeArgErrorNamed is uninferredTypeArgError for a callee spelled
// name at the call site. For a method, yields is its declared result and recv
// what the call's receiver passes for its type's parameters; else recv is
// empty.
func (t *galaASTTransformer) uninferredTypeArgErrorNamed(line, col int, name string, yields transpiler.Type, typeParams []string, inferred map[string]transpiler.Type, missing []string, recv typeSubstMap) error {
	args := t.hintTypeArgTypes(typeParams, inferred)
	typeArgs := joinDisplayTypes(args)
	what, valueType := "generic struct "+name+" from its fields", name+"["+typeArgs+"]"
	if yields != nil {
		what, valueType = name+" from its arguments", ""
		// An annotation binds the missing ones only through the type the
		// value has.
		if typeMentionsTypeParam(yields, missing) {
			subst := maps.Clone(recv)
			if subst == nil {
				subst = typeSubstMap{}
			}
			for i, tp := range typeParams[:min(len(typeParams), len(args))] {
				subst[tp] = args[i]
			}
			valueType = displayType(t.reachedAs(t.substituteInType(yields, subst)))
		}
	}
	return galaerr.NewCodedSemanticError(galaerr.CodeUninferredTypeArgument, line, col, fmt.Sprintf(
		"cannot infer type argument %s of %s or the expected type; %s",
		strings.Join(missing, ", "), what, inferenceRemedy(valueType, name, typeArgs, "(...)")), "")
}

// valueYields is ret, the type a companion Apply or generic function returns,
// as uninferredTypeArgError's yields: never nil, which would mean a struct.
// A void result yields nothing.
func valueYields(ret transpiler.Type) transpiler.Type {
	if !transpiler.HasResult(ret) {
		return transpiler.NilType{}
	}
	return ret
}

// inferenceRemedy is the remedy every "cannot infer type argument" hint
// gives for the constructor ctor, called with args (`(...)`, `()`): annotate
// the binding with valueType — omitted when "", as no annotation binds the
// missing type arguments — or pass typeArgs explicitly.
func inferenceRemedy(valueType, ctor, typeArgs, args string) string {
	explicit := fmt.Sprintf("pass type args explicitly (`%s[%s]%s`)", ctor, typeArgs, args)
	if valueType == "" {
		return explicit
	}
	return fmt.Sprintf("annotate the binding (e.g. `val x %s = %s%s`) or %s", valueType, ctor, args, explicit)
}

// reachedAs spells typ for a hint at the call site: every named type in it
// with the qualifier the file reaches its package by (see callSiteQualifier),
// bare for this package's own.
func (t *galaASTTransformer) reachedAs(typ transpiler.Type) transpiler.Type {
	switch ty := typ.(type) {
	case transpiler.GenericType:
		params := make([]transpiler.Type, len(ty.Params))
		for i, p := range ty.Params {
			params[i] = t.reachedAs(p)
		}
		return transpiler.GenericType{Base: t.reachedAs(ty.Base), Params: params}
	case transpiler.ArrayType:
		ty.Elem = t.reachedAs(ty.Elem)
		return ty
	case transpiler.ChanType:
		return transpiler.ChanType{Elem: t.reachedAs(ty.Elem), Dir: ty.Dir}
	case transpiler.StructType:
		return transpiler.MapMembers(ty, t.reachedAs)
	case transpiler.NamedType:
		if ty.Package == t.packageName {
			return transpiler.BasicType{Name: ty.Name}
		}
		if t.importManager != nil {
			if e, ok := t.importManager.GetByPkgName(ty.Package); ok {
				prefix := t.callSiteQualifier(e.Alias)
				// A bare name the package's own type, or a type parameter in
				// scope, shadows stays qualified.
				if prefix == "" && !e.IsDot {
					r := t.resolveTypeMetaName(ty.Name)
					if t.activeTypeParams[ty.Name] || (r != "" && r != ty.Package+"."+ty.Name) {
						prefix = e.Alias + "."
					}
				}
				return transpiler.BasicType{Name: prefix + ty.Name}
			}
		}
	}
	return typ
}

// hintTypeArgTypes is the type argument list of an inference hint: per type
// parameter, the type the call already fixes as the call site names it
// (reachedAs), or the placeholder `int`.
func (t *galaASTTransformer) hintTypeArgTypes(typeParams []string, inferred map[string]transpiler.Type) []transpiler.Type {
	args := make([]transpiler.Type, len(typeParams))
	for i, tp := range typeParams {
		args[i] = transpiler.BasicType{Name: "int"}
		if typ, ok := inferred[tp]; ok && !transpiler.ContainsUnusable(typ) {
			args[i] = t.reachedAs(typ)
		}
	}
	return args
}

// joinDisplayTypes spells types as a GALA type argument list.
func joinDisplayTypes(types []transpiler.Type) string {
	names := make([]string, len(types))
	for i, typ := range types {
		names[i] = displayType(typ)
	}
	return strings.Join(names, ", ")
}

// completeTypeArgs instantiates base with a type argument for every one of
// typeParams: those written at the call site, which keep their own spelling,
// then the inferred ones. It returns the type parameters left without one
// instead when inference did not determine them all.
func (t *galaASTTransformer) completeTypeArgs(base ast.Expr, typeParams []string, written []ast.Expr, inferred map[string]transpiler.Type) (ast.Expr, []string) {
	typeArgs := slices.Clone(written)
	var missing []string
	for _, tp := range typeParams[len(written):] {
		if typ, ok := inferred[tp]; ok && !transpiler.IsUnusable(typ) {
			typeArgs = append(typeArgs, t.typeToExpr(typ))
		} else {
			missing = append(missing, tp)
		}
	}
	if missing != nil {
		return nil, missing
	}
	return withTypeArgs(base, typeArgs), nil
}

// uninferredCallTypeArgError is uninferredTypeArgError for a call with
// arguments args whose value has type yields: a generic type called through
// its companion Apply, or a generic function. When an argument is a call into
// a Go package whose types were not loaded — the usual cause, as in
// `Try(term.MakeRaw(fd))` — the error names the call and the package instead
// of asking for a type argument, with a hint (see isUninferredTypeArgError:
// no other slot can fix it).
func (t *galaASTTransformer) uninferredCallTypeArgError(line, col int, base ast.Expr, yields transpiler.Type, typeParams []string, inferred map[string]transpiler.Type, missing []string, args []ast.Expr) error {
	if err := t.unknownArgTypeError(line, col, t.argCalleeName(base), missing, args, false); err != nil {
		return err
	}
	return t.uninferredTypeArgError(line, col, base, valueYields(yields), typeParams, inferred, missing)
}

// argCalleeName spells the callee base for unknownArgTypeError: `Try`, as
// written, not `std.Try`.
func (t *galaASTTransformer) argCalleeName(base ast.Expr) string {
	_, qualified := extractTypeNameFromExpr(base)
	return t.callSiteName(stripStdPrefix(qualified))
}

// unknownArgTypeError reports the type parameters missing of the callee
// spelled name, which its arguments args should have determined but whose
// types are unknown: an argument that calls into a Go package whose types
// were not loaded is named, with that package. Otherwise it returns nil, or
// with always, a generic form. Both carry a hint, which marks the error as one
// no other slot can fix (see isUninferredTypeArgError).
func (t *galaASTTransformer) unknownArgTypeError(line, col int, name string, missing []string, args []ast.Expr, always bool) error {
	for _, arg := range args {
		if callee, pkgPath, ok := t.unloadedGoPackageCall(arg); ok {
			return galaerr.NewCodedSemanticError(galaerr.CodeUninferredTypeArgument, line, col,
				fmt.Sprintf("cannot infer type argument %s of %s: the type of its argument `%s(...)` is unknown",
					strings.Join(missing, ", "), name, callee),
				fmt.Sprintf("the type information of Go package %q could not be loaded; require its module "+
					"in gala.mod (`gala mod add --go <module>`)", pkgPath))
		}
	}
	if !always {
		return nil
	}
	return galaerr.NewCodedSemanticError(galaerr.CodeUninferredTypeArgument, line, col,
		fmt.Sprintf("cannot infer type argument %s of %s: the type of an argument it depends on is unknown",
			strings.Join(missing, ", "), name),
		"bind the argument to a `val` with a declared type, or pass every type argument explicitly")
}

// unloadedGoPackageCall reports whether expr is an untyped call `pkg.F(...)`
// into an imported package this file has no type information for, returning
// the callee as written and the package's import path.
func (t *galaASTTransformer) unloadedGoPackageCall(expr ast.Expr) (callee, path string, ok bool) {
	call, isCall := expr.(*ast.CallExpr)
	if !isCall || t.richAST == nil {
		return "", "", false
	}
	fun, _ := splitCallFunTypeArgs(call.Fun)
	sel, isSel := fun.(*ast.SelectorExpr)
	if !isSel {
		return "", "", false
	}
	qualifier, isIdent := sel.X.(*ast.Ident)
	if !isIdent {
		return "", "", false
	}
	path, ok = t.importManager.PathForQualifier(qualifier.Name)
	if !ok || t.importPackageName(path) != "" {
		return "", "", false
	}
	// A standard-library package (no dot in its first element) is never
	// required in gala.mod; its types are missing only without a Go SDK.
	if transpiler.IsGoStdlibPath(path) {
		return "", "", false
	}
	if typ := t.getExprTypeName(call); typ != nil && !typ.IsNil() && !transpiler.IsUnusable(typ) {
		return "", "", false
	}
	return formatExprForTrace(fun), path, true
}

// callSiteName spells a type name, as the transformer qualifies it, the way
// the call site can write it (see callSiteQualifier).
func (t *galaASTTransformer) callSiteName(qualified string) string {
	pkgQualifier, bareName := splitPackageQualifier(qualified)
	return t.callSiteQualifier(pkgQualifier) + bareName
}

// instantiateFuncRef is id, a bare reference to a generic GALA function, with
// the type arguments expected, the function type it fills, binds
// (funcRefTypeArgs), and its signature with them, where each is one the call
// site can spell.
func (t *galaASTTransformer) instantiateFuncRef(id *ast.Ident, expected transpiler.Type, foreign []string) (ast.Expr, transpiler.FuncType, bool) {
	expectedFT, isFT := expected.(transpiler.FuncType)
	fm, exists := t.functionByName(id.Name)
	if !isFT || !exists || len(fm.TypeParams) == 0 {
		return nil, transpiler.FuncType{}, false
	}
	typeArgs, ok := t.funcRefTypeArgs(fm, expectedFT, foreign, true)
	if !ok || slices.ContainsFunc(typeArgs, func(ta transpiler.Type) bool { return !t.namesOnlyEnclosingTypeParams(ta) }) {
		return nil, transpiler.FuncType{}, false
	}
	typeArgExprs := make([]ast.Expr, len(typeArgs))
	for k, ta := range typeArgs {
		typeArgExprs[k] = t.typeToExpr(ta)
	}
	return withTypeArgs(id, typeArgExprs), t.instantiateFuncMetaType(fm, typeArgs), true
}

// withTypeArgs instantiates base with typeArgs (none leaves it as is).
func withTypeArgs(base ast.Expr, typeArgs []ast.Expr) ast.Expr {
	switch len(typeArgs) {
	case 0:
		return base
	case 1:
		return &ast.IndexExpr{X: base, Index: typeArgs[0]}
	}
	return &ast.IndexListExpr{X: base, Indices: typeArgs}
}

// writtenTypeArgs binds the leading typeParams to the type arguments written
// at a call site (fewer than typeParams), seeding inference to complete a
// partial list; completeTypeArgs then emits them as written.
func (t *galaASTTransformer) writtenTypeArgs(typeParams []string, written []ast.Expr) map[string]transpiler.Type {
	bound := make(map[string]transpiler.Type, len(typeParams))
	for i, arg := range written {
		bound[typeParams[i]] = t.astTypeToTranspilerType(arg)
	}
	return bound
}

// unifyFieldArgsForInference binds the struct type parameters that the values
// vals supplied for fields of types fieldTypes determine (see
// unifyFieldArgForInference), untyped constants last and widened as Go
// binds them (constantsLast, widenConstBinding): `Two(0, 2.5)` is a
// Two[float64], and `Two(0, x)` for a float32 x a Two[float32]. The type
// parameters' constraints bind before the constants do (inferFromConstraints).
func (t *galaASTTransformer) unifyFieldArgsForInference(fieldTypes []transpiler.Type, vals []ast.Expr, typeParams []string, constraints map[string]transpiler.Type, inferred map[string]transpiler.Type) {
	order, firstConst := constantsLast(vals, t.isUntypedConstArg)
	var typed map[string]transpiler.Type
	for n, i := range order {
		if n == firstConst {
			t.inferFromConstraints(typeParams, constraints, inferred)
			typed = maps.Clone(inferred)
		}
		t.unifyFieldArgForInference(fieldTypes[i], vals[i], typeParams, inferred)
		if n >= firstConst {
			t.widenConstBinding(vals[i], fieldTypes[i], typeParams, typed, inferred)
		}
	}
	// And what the values leave, with no constant among them
	// (`Hold(s = floats, n = None())`).
	t.inferFromConstraints(typeParams, constraints, inferred)
}

// unifyFieldArgForInference binds the struct type parameters that the value
// supplied for a field determines. The field type is matched structurally, so a
// type parameter reached only through a nested type (`Items Array[T]`) or a
// function type (`Make func() T`, given an already-lowered lambda) is bound as
// well as a bare `T` field.
func (t *galaASTTransformer) unifyFieldArgForInference(fieldType transpiler.Type, val ast.Expr, typeParams []string, inferred map[string]transpiler.Type) {
	valType := t.getExprTypeName(val)
	if transpiler.IsUnusable(valType) {
		return
	}
	t.unifyGoParam(fieldType, valType, typeParams, inferred)
}

// buildGoCompositeLiteralWithNamedArgs emits a plain Go composite literal
// for a Go-imported or dot-imported type. No Immutable wrapping — the
// underlying type is outside GALA's immutable model. Fields are sorted
// alphabetically for deterministic output.
func buildGoCompositeLiteralWithNamedArgs(
	fun ast.Expr,
	namedArgs map[string]ast.Expr,
	sortFn func([]ast.Expr),
) ast.Expr {
	elts := make([]ast.Expr, 0, len(namedArgs))
	for fieldName, val := range namedArgs {
		elts = append(elts, &ast.KeyValueExpr{Key: ast.NewIdent(fieldName), Value: val})
	}
	sortFn(elts)
	return &ast.CompositeLit{Type: fun, Elts: elts}
}

// unwrapToBaseIdent recurses through generic instantiation wrappers
// (IndexExpr for `Foo[A]`, IndexListExpr for `Foo[A, B]`) to return the
// underlying *ast.Ident base, or nil if the base is anything else (e.g.
// a SelectorExpr, which is the qualified `pkg.Type` shape handled by
// isGoImportedType). Used to recognize `Foo`, `Foo[A]`, and `Foo[A, B]`
// uniformly as dot-import candidates.
func unwrapToBaseIdent(expr ast.Expr) *ast.Ident {
	for {
		switch e := expr.(type) {
		case *ast.Ident:
			return e
		case *ast.IndexExpr:
			expr = e.X
		case *ast.IndexListExpr:
			expr = e.X
		default:
			return nil
		}
	}
}

// goStructTypeData returns the Go type info of the Go struct a call target
// names (`Bag`, `pkg.Bag`, `pkg.Box[int]`): a type the package's own
// hand-written .go files declare, or one an imported Go package does, also
// through a non-generic Go alias of a struct instance. It
// returns nil for anything else, including a type the Go type info does not
// describe.
func (t *galaASTTransformer) goStructTypeData(fun ast.Expr) *transpiler.GoTypeData {
	_, qualifiedName := extractTypeNameFromExpr(fun)
	if t.goTypeInfo == nil || qualifiedName == "" {
		return nil
	}
	td := t.goTypeInfo.GetTypeData(t.goTypeKey(qualifiedName))
	if td == nil {
		return nil
	}
	if td.Kind == "struct" {
		return td
	}
	// A non-generic Go alias of a generic struct instance (`IntFnBox =
	// FnBox[int]`): its record carries the instance's fields with the type
	// arguments in place, so a lambda for a field is typed from it.
	if td.Kind == "alias" && len(td.TypeParams) == 0 && len(td.FieldOrder) > 0 {
		return td
	}
	return nil
}

// structFieldSlot is the type a value given for a GALA struct field of
// declared type fieldType fills: fieldType with the construction's type
// arguments subst substituted. A type still naming one of the type parameters
// in unbound would spell that parameter's bare name in the value lowered
// against it, so it is no slot (nil) — unless inferred is set and it is a
// function or tuple type: a construction that infers its type arguments
// passes it to a lambda or tuple literal, which masks those parameters (see
// genericCtorLambdaExpectation) and so binds them from the value. Both forms
// of construction, named arguments and a `T{Field: value}` literal, take a
// field's slot from here.
func (t *galaASTTransformer) structFieldSlot(fieldType transpiler.Type, subst typeSubstMap, unbound []string, inferred bool) transpiler.Type {
	slotType := t.substituteTranspilerTypeParams(fieldType, subst)
	if !typeMentionsTypeParam(slotType, unbound) {
		return slotType
	}
	if !inferred {
		return nil
	}
	// A generic Go function-type instance (`iter.Seq[T]`, `Mapper[int, U]`)
	// is typed as for a function's parameter (goInstanceSlot), the struct's
	// unbound type parameters the open ones: never the struct's T, which a
	// caller's own T would capture.
	if slot, ok := t.goInstanceSlot(fieldType, subst, unbound); ok {
		if slot.IsNil() {
			return nil
		}
		return slot
	}
	if t.isFuncOrTupleType(slotType) {
		return slotType
	}
	return nil
}

// goInstanceSlot is the expected type of a lambda filling a callee parameter
// of type param, an instance of a generic Go defined function type
// (`m Mapper[T, U]`, `s iter.Seq[T]`), with subst the call's type arguments
// for the callee's typeParams; ok is false for any other param. Its
// parameters still naming a type parameter no argument binds give the lambda
// no type (GALA-E0033), never the callee's T a caller's own T would capture.
// With every one bound it is the instance itself, a Go named type (so never a
// by-name thunk); with only results open, its function type with those
// masked, for the lambda's body to fill in.
func (t *galaASTTransformer) goInstanceSlot(param transpiler.Type, subst typeSubstMap, typeParams []string) (_ transpiler.Type, ok bool) {
	instance, isInstance := t.followAliasChain(param).(transpiler.GenericType)
	if !isInstance {
		return nil, false
	}
	u, isFunc := t.goDefinedUnderlying(instance, nil).(transpiler.FuncType)
	if !isFunc || len(u.Results) > 1 {
		return nil, false
	}
	// Which type parameters stay open is read from the declaration, before
	// substituting: a caller's own type parameter of the same name, passed
	// for one, would look open afterwards (see genericGoLambdaSlot).
	open := openTypeParams(typeParams, subst)
	switch {
	case funcTypeParamsMentionTypeParams(u.Params, open):
		return transpiler.NilType{}, true
	case !funcTypeParamsMentionTypeParams(u.Results, open) && !typeMentionsTypeParam(instance, open):
		return t.substituteGoTypeParams(instance, subst), true
	case len(u.Params) == 0 && funcTypeParamsMentionTypeParams(u.Results, open):
		return transpiler.NilType{}, true
	}
	// Results still open, or a type argument the function type does not use
	// (`Sink[T, U] func(T)`): the function type, never the instance naming
	// the open one.
	inst := u
	if sub, isSubFunc := t.substituteGoTypeParams(u, subst).(transpiler.FuncType); isSubFunc && len(subst) > 0 {
		inst = sub
	}
	return transpiler.FuncType{Params: inst.Params, Results: maskOpenResults(u.Results, inst.Results, open), Variadic: inst.Variadic}, true
}

// goStructFuncField is the function type of td's field name, directly or
// through a Go named function type (`type Handler func(int) string`), so a
// lambda filling the field gets its parameter types. Only a non-generic
// struct qualifies: its field types need no type arguments substituted.
func (t *galaASTTransformer) goStructFuncField(td *transpiler.GoTypeData, name string) (transpiler.FuncType, bool) {
	if td == nil || len(td.TypeParams) > 0 {
		return transpiler.FuncType{}, false
	}
	ft := td.Fields[name]
	if u, named := t.goNamedUnderlying(ft); named {
		ft = u
	}
	fn, isFunc := ft.(transpiler.FuncType)
	return fn, isFunc
}

// goStructTypeArgsError reports a construction of a generic Go struct that
// writes fewer type arguments than it declares: no field of a Go literal binds
// them, so they have to be written.
func goStructTypeArgsError(fun ast.Expr, td *transpiler.GoTypeData, line, col int) error {
	if _, written := splitCallFunTypeArgs(fun); len(written) >= len(td.TypeParams) {
		return nil
	}
	_, qualifiedName := extractTypeNameFromExpr(fun)
	return galaerr.NewSemanticErrorAt(line, col, fmt.Sprintf(
		"%s is a generic Go struct: write its type arguments, e.g. `%s[%s](...)`",
		qualifiedName, qualifiedName, strings.Join(td.TypeParams, ", ")))
}

// goAliasStructLiteral is `fun{F1: a1, …}` when fun names a Go alias of a
// struct (`IntBox = Box[int]`) and args fill every field it shows, in order:
// a positional construction, as of the struct it names (#1456). Go reads
// `IntBox(4)` as a conversion, which no struct takes. False for any other
// callee, a spread, or a count that does not match.
func (t *galaASTTransformer) goAliasStructLiteral(fun ast.Expr, args []ast.Expr, spread bool, line, col int) (ast.Expr, bool, error) {
	if spread || len(args) == 0 || t.goTypeInfo == nil || !t.spellsTypeName(fun) {
		return nil, false, nil
	}
	base, _ := splitCallFunTypeArgs(fun)
	typ := t.astTypeToTranspilerType(base)
	if _, named := t.goTypeDataFor(typ); named == nil || named.Kind != "alias" {
		return nil, false, nil
	}
	if target, _ := t.goAliasTarget(typ); target == nil {
		return nil, false, nil
	} else if _, isPtr := target.(transpiler.PointerType); isPtr {
		// An alias of a pointer (`PP = *Plain`) is converted to, never built.
		return nil, false, nil
	}
	td := t.goStructShape(typ)
	if td == nil || len(td.FieldOrder) != len(args) {
		return nil, false, nil
	}
	if len(args) == 1 {
		// One argument is a Go conversion, as Go reads the call, unless it
		// is of a type no struct converts from: a predeclared one, a
		// pointer, a slice, map, channel or function. A named type may be
		// a struct of the same layout.
		if !t.noStructConvertsFrom(t.getExprTypeName(args[0])) {
			return nil, false, nil
		}
	}
	// A generic alias is constructed with its type arguments written
	// (`GBox[int](4)`): Go infers none for a literal.
	if err := goStructTypeArgsError(fun, td, line, col); err != nil {
		return nil, false, err
	}
	elts := make([]ast.Expr, len(args))
	for i, arg := range args {
		elts[i] = &ast.KeyValueExpr{Key: ast.NewIdent(td.FieldOrder[i]), Value: arg}
	}
	return &ast.CompositeLit{Type: fun, Elts: elts}, true, nil
}

// noStructConvertsFrom reports whether no struct type converts from a value
// of typ, through this package's aliases: a predeclared type other than
// any, a pointer, a slice, a map, a channel or a function. False for a named
// type, which may be a struct, and for a type not known.
func (t *galaASTTransformer) noStructConvertsFrom(typ transpiler.Type) bool {
	switch v := unwrapValueMarkers(t.followAliasChain(unwrapValueMarkers(typ))).(type) {
	case transpiler.BasicType:
		return transpiler.IsPrimitiveType(v.Name) && !v.IsAny()
	case transpiler.PointerType, transpiler.ArrayType, transpiler.MapType, transpiler.ChanType, transpiler.FuncType:
		return true
	}
	return false
}

// goStructShape is the Go type info of typ when it is a Go struct, through
// aliases, or an alias of a struct instance whose record carries the
// instance's fields (`IntBox = Box[int]`); nil otherwise.
func (t *galaASTTransformer) goStructShape(typ transpiler.Type) *transpiler.GoTypeData {
	td, _ := t.goTypeDataThroughAliases(typ)
	if td != nil && (td.Kind == "struct" || td.Kind == "alias" && len(td.FieldOrder) > 0) {
		return td
	}
	return nil
}

// spellsTypeName reports whether a callee, its type arguments aside, has the
// shape of a type name: a bare name no local binding claims, or `pkg.Name`
// for an imported package. A method call on any other receiver
// (`o.In.Config()`, `mk().Config()`) does not, whatever the method is named.
func (t *galaASTTransformer) spellsTypeName(fun ast.Expr) bool {
	base, _ := splitCallFunTypeArgs(fun)
	switch e := base.(type) {
	case *ast.Ident:
		return !t.isVal(e.Name) && !t.isVar(e.Name)
	case *ast.SelectorExpr:
		id, ok := e.X.(*ast.Ident)
		return ok && t.importManager.IsPackage(id.Name)
	}
	return false
}

// isGoImportedType checks if an expression refers to a Go-imported type (not a GALA struct).
// This is used to determine if named-arg syntax should generate a plain Go composite literal.
func (t *galaASTTransformer) isGoImportedType(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		// pkg.Type — check if 'pkg' is an imported package
		if id, ok := e.X.(*ast.Ident); ok {
			return t.importManager.IsPackage(id.Name)
		}
	case *ast.IndexExpr:
		// Type[T] or pkg.Type[T] — recurse into the base
		return t.isGoImportedType(e.X)
	case *ast.IndexListExpr:
		// Type[T1, T2] or pkg.Type[T1, T2] — recurse into the base
		return t.isGoImportedType(e.X)
	}
	return false
}

// sortKeyValueExprs sorts a slice of ast.Expr (expected to be *ast.KeyValueExpr) by key name
// for deterministic output ordering.
func (t *galaASTTransformer) sortKeyValueExprs(elts []ast.Expr) {
	for i := 1; i < len(elts); i++ {
		for j := i; j > 0; j-- {
			a := elts[j-1].(*ast.KeyValueExpr).Key.(*ast.Ident).Name
			b := elts[j].(*ast.KeyValueExpr).Key.(*ast.Ident).Name
			if a > b {
				elts[j-1], elts[j] = elts[j], elts[j-1]
			}
		}
	}
}

// findSealedVariantFields looks up the field names for a sealed variant by
// searching parent sealed types in typeMetas. The optional pkgQualifier
// restricts the search to a specific package; when empty, the current
// package is searched first (so a local variant always shadows a same-
// named variant in an imported sealed type) and dot-imported packages
// are searched as a deterministic fallback. Returns (fields, true, nil)
// when a parent sealed type is found — the fields slice may be empty
// for zero-arg variants, which is distinct from "not found". Returns
// (nil, false, nil) when no sealed parent contains the name. Returns
// (nil, false, err) when an unqualified call site matches in two or
// more dot-imported packages: GALA mirrors Go's rule that an ambiguous
// name across imports is a compile error, not a silent first-wins.
//
// The package-aware search prevents a non-deterministic map-iteration
// match. Without it, two packages declaring same-named cases (e.g. a
// local `case B(P string)` and an imported `case B`) could resolve to
// either variant depending on Go's map iteration order; picking the
// wrong one drops field info and the caller emits a bare zero-value
// struct literal, losing the constructor args entirely. The fallback
// is intentionally limited to dot-imports because that is the only
// case where a same-named variant can legitimately appear at the call
// site without a qualifier — qualified references go through the
// pkgQualifier path above.
func (t *galaASTTransformer) findSealedVariantFields(variantName, pkgQualifier string, line, col int) ([]string, bool, error) {
	// Resolve a possible import alias to the actual package name.
	actualPkg := pkgQualifier
	if pkgQualifier != "" {
		if resolved, ok := t.importManager.ResolveAlias(pkgQualifier); ok {
			actualPkg = resolved
		}
	}

	// First pass: explicitly named package, or current package when no
	// qualifier. Gives local declarations precedence.
	primaryPkg := actualPkg
	if primaryPkg == "" {
		primaryPkg = t.packageName
	}

	if primaryPkg != "" {
		for _, meta := range t.typeMetas {
			if !meta.IsSealed || meta.Package != primaryPkg {
				continue
			}
			for _, sv := range meta.SealedVariants {
				if sv.Name == variantName {
					return sv.FieldNames, true, nil
				}
			}
		}
	}

	// When the caller explicitly qualified the variant, do not fall
	// through to other packages — the qualifier is authoritative and a
	// miss should propagate as such (the caller's struct-literal branch
	// handles the not-found case).
	if pkgQualifier != "" {
		return nil, false, nil
	}

	// Second pass: dot-imported packages. Collect every match so we can
	// reject ambiguity instead of silently picking by import order. The
	// dot-import slice itself is appended in declared order, so the walk
	// is deterministic regardless of typeMetas' map iteration order;
	// determinism only matters here for the error path's package list.
	type dotMatch struct {
		pkg    string
		fields []string
	}
	var matches []dotMatch
	for _, dotPkg := range t.importManager.GetDotImports() {
		if dotPkg == "" || dotPkg == t.packageName {
			continue
		}
		for _, meta := range t.typeMetas {
			if !meta.IsSealed || meta.Package != dotPkg {
				continue
			}
			for _, sv := range meta.SealedVariants {
				if sv.Name == variantName {
					matches = append(matches, dotMatch{pkg: dotPkg, fields: sv.FieldNames})
				}
			}
		}
	}
	switch len(matches) {
	case 0:
		return nil, false, nil
	case 1:
		return matches[0].fields, true, nil
	default:
		pkgs := make([]string, len(matches))
		for i, m := range matches {
			pkgs[i] = m.pkg
		}
		return nil, false, galaerr.NewCodedSemanticError(
			galaerr.CodeAmbiguousSealedVariant,
			line, col,
			fmt.Sprintf("ambiguous sealed-variant reference: case %q is declared in multiple dot-imported packages (%s)", variantName, strings.Join(pkgs, ", ")),
			fmt.Sprintf("qualify the call site with the package name, e.g. `%s.%s(...)`", pkgs[0], variantName),
		)
	}
}

// uninferredVariantError is GALA-E0018 for a call at line/col to the variant
// v. args is how the call is printed after the constructor (`()`, `(...)`);
// inferred holds the type parameters the call does fix, and missing, when
// known, names the ones left unbound.
func (t *galaASTTransformer) uninferredVariantError(v sealedVariant, args string, inferred map[string]transpiler.Type, missing []string, line, col int) error {
	params := ""
	if len(missing) > 0 {
		params = " " + strings.Join(missing, ", ")
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeSealedVariantUninferred,
		line, col,
		fmt.Sprintf("cannot infer type parameter%s for sealed variant constructor %q", params, v.bareName+args),
		t.uninferredVariantHint(v.parent, v.pkgQualifier, v.bareName, args, inferred),
	)
}

// sealedVariant is a call target resolved to the generic sealed type it is a
// variant of; parent is nil when it is not one.
type sealedVariant struct {
	parent                 *transpiler.TypeMetadata
	pkgQualifier, bareName string
}

// sealedVariantOf resolves typeName, as a call site spells it (`std.Failure`),
// to the sealed type it is a variant of.
func (t *galaASTTransformer) sealedVariantOf(typeName string) sealedVariant {
	pkgQualifier, bareName := splitPackageQualifier(typeName)
	return sealedVariant{t.findSealedParentForVariant(bareName, pkgQualifier), pkgQualifier, bareName}
}

// writtenCtorTypeParams names the typeParams the construction fun of the
// type name writes type arguments for (`Mapper[float64]()`); none through an
// alias, whose type arguments need not be the type's.
func (t *galaASTTransformer) writtenCtorTypeParams(fun ast.Expr, name string, typeParams []string) map[string]bool {
	if _, viaAlias := t.lookupTypeAlias(name); viaAlias {
		return nil
	}
	return writtenTypeParamSet(typeParams, len(t.extractFuncCallTypeArgs(fun)))
}

// uninferredVariantHint builds the GALA-E0018 remediation hint. args is the
// argument list the examples print after the constructor: `()` for a zero-arg
// variant, `(...)` for one called with arguments. Every example form it prints
// must be valid, copy-pasteable GALA at the offending call site. Three things
// decide that:
//
//   - a type annotation follows the binding name with NO colon
//     (`val x Box[int] = Empty()`);
//   - GALA's primitive spellings are lowercase (`int`, not `Int`); and
//   - both the parent type and the constructor must be spelled the way they
//     are actually reachable in this file.
//
// The parent sealed type comes from the metadata the caller already resolved to
// decide this diagnostic applies, so the annotation names a type that actually
// exists rather than a `ParentType` placeholder the user would have to
// translate.
//
// The qualifier is the subtle part. The call site's `typeName` reaches the
// caller already resolved, so its package selector may be one the user never
// typed: a bare `None()` lowers to `std.None` via the prelude. Printing that
// qualifier unconditionally yields `val x std.Option[int] = std.None()`, which
// does not compile in a file that never imports std under that name. Dropping
// it unconditionally is just as wrong the other way: for `cmdpkg.NoCmd()`
// behind a plain `import "…/cmdpkg"`, the bare `val x Cmd[int] = NoCmd()`
// fails with `undefined: NoCmd`.
//
// So the qualifier is printed exactly when it names a package this file can
// actually qualify with — an ordinary (non-dot) import, under whatever alias
// the file bound it to. Dot-imported packages and the std prelude bring their
// symbols into scope unqualified and are printed bare. An unnamed parent
// degrades the hint to the explicit-type-args form, which still carries the
// constructor exactly as the call site spells it — never to an example that
// would not compile.
func (t *galaASTTransformer) uninferredVariantHint(parent *transpiler.TypeMetadata, pkgQualifier, bareName, args string, inferred map[string]transpiler.Type) string {
	prefix := t.callSiteQualifier(pkgQualifier)

	// One type argument per type parameter of the parent: the one the call
	// already fixes, or a placeholder (`Either[string, int]` for `Left("x")`).
	typeArgs := "int"
	if parent != nil && len(parent.TypeParams) > 0 {
		typeArgs = joinDisplayTypes(t.hintTypeArgTypes(parent.TypeParams, inferred))
	}
	valueType := ""
	if parent != nil && parent.Name != "" {
		valueType = prefix + parent.Name + "[" + typeArgs + "]"
	}
	return inferenceRemedy(valueType, prefix+bareName, typeArgs, args)
}

// callSiteQualifier returns the `pkg.` prefix that a diagnostic should print
// in front of a symbol from pkgQualifier, or "" when the symbol is reachable
// unqualified in the file being transformed.
//
// It returns a prefix only for packages brought in by an ordinary import,
// using the alias the file actually bound (so `import c "…/cmdpkg"` yields
// `c.`). Dot imports and packages that are not imported here at all — most
// notably the std prelude, whose selector the resolver attaches to names the
// user wrote bare — yield "" because qualifying those would name something
// that is not in scope.
func (t *galaASTTransformer) callSiteQualifier(pkgQualifier string) string {
	if pkgQualifier == "" || t.importManager == nil {
		return ""
	}
	if !t.importManager.IsPackage(pkgQualifier) {
		// Not an ordinary import in this file: std prelude, same package, or
		// a dot import the resolver qualified behind the user's back.
		return ""
	}
	pkgName := pkgQualifier
	if resolved, ok := t.importManager.ResolveAlias(pkgQualifier); ok {
		pkgName = resolved
	}
	if t.importManager.IsDotImported(pkgName) {
		return ""
	}
	// A prelude package is an implicit dot import. Its entry here is one the
	// file did not write (seeded from the package's metadata), not an import
	// the user reaches it through.
	if e, ok := t.importManager.GetByAlias(pkgQualifier); ok && e.Implicit() && registry.Global.IsPreludePackage(pkgName) {
		return ""
	}
	return pkgQualifier + "."
}

// findSealedParentForVariant returns the parent sealed type's metadata for a
// given variant name, or nil if the name is not a known sealed variant.
//
// pkgQualifier is the optional package qualifier from the call site (e.g.
// "step" when the call target is `step.StepA(...)`). When non-empty it
// restricts the search to sealed parents whose package matches the
// qualifier; the qualifier is resolved through the import manager so an
// alias (`import alias "real/pkg"`) maps to the canonical package name
// before comparison.
func (t *galaASTTransformer) findSealedParentForVariant(variantName, pkgQualifier string) *transpiler.TypeMetadata {
	// Resolve a possible import alias to the actual package name; metadata
	// is registered under the real package, not the alias.
	actualPkg := pkgQualifier
	if pkgQualifier != "" {
		if resolved, ok := t.importManager.ResolveAlias(pkgQualifier); ok {
			actualPkg = resolved
		}
	}

	for _, meta := range t.typeMetas {
		if !meta.IsSealed {
			continue
		}
		if pkgQualifier != "" {
			// Restrict to the named package — variants from other packages
			// might happen to share a name (e.g. two `Some` variants), and
			// using one parent's type args on another parent's variant
			// would produce nonsense.
			if meta.Package != pkgQualifier && meta.Package != actualPkg {
				continue
			}
		}
		for _, sv := range meta.SealedVariants {
			if sv.Name == variantName {
				return meta
			}
		}
	}
	return nil
}

// injectSealedVariantTypeArgs rewrites a bare sealed-variant reference (an
// Ident or package-qualified SelectorExpr without explicit type args) into
// the equivalent generic instantiation when the expected type is the
// variant's parent sealed type with concrete type arguments.
//
// For same-package call sites (`ArrayOf[Step[int]](StepA(N=1))`), the
// argument's expected type is `Step[int]` and `fun` is a bare `*ast.Ident`;
// this helper rewrites it to `StepA[int]`. For cross-package call sites
// (`ArrayOf[step.Step[int]](step.StepA(N=1))`) the variant reference is a
// `*ast.SelectorExpr` and the rewrite wraps the whole selector in an
// `*ast.IndexExpr`, producing `step.StepA[int]`. Either shape lets the
// downstream sealed-variant codegen emit `<Variant>[int]{}.Apply(...)`
// instead of an uninstantiated `<Variant>{}.Apply(...)` — Go cannot infer
// the variant's vestigial type parameter from an empty composite literal
// whose `T` does not appear in any field.
//
// Returns the rewritten expression and true on success; returns the original
// expression and false when the rewrite does not apply.
func (t *galaASTTransformer) injectSealedVariantTypeArgs(fun ast.Expr, expected transpiler.Type) (ast.Expr, bool) {
	// Already has explicit type args — nothing to do.
	switch fun.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		return fun, false
	}

	// Resolve the bare variant name (and optional package qualifier) from
	// the call target. SelectorExpr corresponds to qualified references
	// like `step.StepA`; bare Ident covers same-package calls.
	var (
		variantName  string
		pkgQualifier string
	)
	switch f := fun.(type) {
	case *ast.Ident:
		variantName = f.Name
	case *ast.SelectorExpr:
		variantName = f.Sel.Name
		if pkgIdent, ok := f.X.(*ast.Ident); ok {
			pkgQualifier = pkgIdent.Name
		}
	default:
		return fun, false
	}
	if variantName == "" {
		return fun, false
	}

	parent := t.findSealedParentForVariant(variantName, pkgQualifier)
	if parent == nil || len(parent.TypeParams) == 0 {
		return fun, false
	}

	// Expected type must be the parent sealed generic with concrete params.
	// The expected type's base is package-qualified for cross-package types
	// (e.g. `step.Step`), but TypeMetadata stores Name and Package
	// separately. Compare both forms so same-package references (where
	// `gen.BaseName()` is just `Step`) still match.
	gen, ok := expected.(transpiler.GenericType)
	if !ok {
		return fun, false
	}
	expectedBase := gen.BaseName()
	parentSimple := parent.Name
	parentQualified := parent.Name
	if parent.Package != "" {
		parentQualified = parent.Package + "." + parent.Name
	}
	if expectedBase != parentSimple && expectedBase != parentQualified {
		return fun, false
	}
	if len(gen.Params) != len(parent.TypeParams) {
		return fun, false
	}

	typeArgs := make([]ast.Expr, len(gen.Params))
	for i, p := range gen.Params {
		if transpiler.IsUnusable(p) {
			return fun, false
		}
		typeArgs[i] = t.typeToExpr(p)
	}
	if len(typeArgs) == 1 {
		return &ast.IndexExpr{X: fun, Index: typeArgs[0]}, true
	}
	return &ast.IndexListExpr{X: fun, Indices: typeArgs}, true
}

// funcDefaultArg is the default value of a function's i-th parameter at a call
// at line/col. typeSubst (may be nil) carries the type arguments the call binds,
// explicitly or by inference from the arguments it does pass; written names
// those of the function's type parameters it writes type arguments for.
func (t *galaASTTransformer) funcDefaultArg(funcMeta *transpiler.FunctionMetadata, i int, args []ast.Expr, typeSubst typeSubstMap, written map[string]bool, line, col int) (ast.Expr, error) {
	src := defaultSource{
		DefaultExpr: funcMeta.DefaultExprs[i],
		file:        funcMeta.DefinedIn,
		pkg:         funcMeta.Package,
		owner:       funcMeta.Name,
		param:       paramName(funcMeta.ParamNames, i),
		typeParams:  funcMeta.TypeParams,
		written:     written,
	}
	src.params, src.later = defaultParams(funcMeta.ParamNames, funcMeta.ParamTypes, i, args)
	if i < len(funcMeta.ParamTypes) {
		t.substituteDeclared(&src, funcMeta.ParamTypes[i], typeSubst)
	}
	return t.transformDefaultExpr(src, line, col)
}

// fillDefaultArgs fills missing positional arguments with default values from function metadata.
// Called when a function has defaults and fewer args were provided than parameters.
func (t *galaASTTransformer) fillDefaultArgs(args []ast.Expr, funcMeta *transpiler.FunctionMetadata, typeSubst typeSubstMap, written map[string]bool, line, col int) ([]ast.Expr, error) {
	totalParams := len(funcMeta.ParamTypes)
	result := make([]ast.Expr, totalParams)

	// Copy provided positional args
	copy(result, args)

	// Fill missing positions with defaults
	for i := len(args); i < totalParams; i++ {
		if _, hasDefault := funcMeta.DefaultExprs[i]; !hasDefault {
			return nil, funcParamList(funcMeta.Name, funcMeta).missingError(i, len(args), line, col)
		}
		expr, err := t.funcDefaultArg(funcMeta, i, result, typeSubst, written, line, col)
		if err != nil {
			return nil, err
		}
		result[i] = expr
	}

	return result, nil
}

// handleNamedArgsFuncCall handles function calls with named arguments and default parameter values.
// Reorders named args to match parameter order and fills gaps with defaults.
// spread is whether an argument, positional or named, spreads a slice: it
// fills the variadic last parameter (checkSpreads), so the call keeps its `...`.
func (t *galaASTTransformer) handleNamedArgsFuncCall(
	fun ast.Expr,
	positionalArgs []ast.Expr,
	namedArgs map[string]ast.Expr,
	spread bool,
	funcMeta *transpiler.FunctionMetadata,
	typeSubst typeSubstMap,
	written map[string]bool,
	c callSrc,
) (ast.Expr, error) {
	line, col := c.anchor().start()
	fill := func(i int, args []ast.Expr) (ast.Expr, error) {
		return t.funcDefaultArg(funcMeta, i, args, typeSubst, written, line, col)
	}
	args, err := layoutArgs(funcParamList(funcMeta.Name, funcMeta), positionalArgs, sortedNamedArgs(namedArgs), -1, fill, c)
	if err != nil {
		return nil, err
	}
	return &ast.CallExpr{Fun: fun, Args: args, Ellipsis: ellipsisPos(spread)}, nil
}

// handleNamedArgsMethodCall handles method calls with named arguments and default parameter values.
// callSiteReceiver is the actual receiver expression at the call site (e.g., config.Get()).
// spread is as for handleNamedArgsFuncCall.
func (t *galaASTTransformer) handleNamedArgsMethodCall(
	fun ast.Expr,
	callSiteReceiver ast.Expr,
	positionalArgs []ast.Expr,
	namedArgs []namedArg[ast.Expr],
	spread bool,
	methodMeta *transpiler.MethodMetadata,
	recvType transpiler.Type,
	typeSubst typeSubstMap,
	c callSrc,
) (ast.Expr, error) {
	line, col := c.anchor().start()
	fill := func(i int, args []ast.Expr) (ast.Expr, error) {
		return t.methodDefaultArg(methodMeta, i, args, callSiteReceiver, recvType, typeSubst, nil, line, col)
	}
	args, err := layoutArgs(methodParamList(methodMeta.Name, methodMeta), positionalArgs, namedArgs, -1, fill, c)
	if err != nil {
		return nil, err
	}
	return &ast.CallExpr{Fun: fun, Args: args, Ellipsis: ellipsisPos(spread)}, nil
}

// fillDefaultArgsMethod fills missing positional arguments with default values from method metadata.
// callSiteReceiver is the actual receiver expression at the call site.
func (t *galaASTTransformer) fillDefaultArgsMethod(callSiteReceiver ast.Expr, args []ast.Expr, methodMeta *transpiler.MethodMetadata, recvType transpiler.Type, typeSubst typeSubstMap, line, col int) ([]ast.Expr, error) {
	totalParams := len(methodMeta.ParamTypes)
	result := make([]ast.Expr, totalParams)
	copy(result, args)
	for i := len(args); i < totalParams; i++ {
		if _, hasDefault := methodMeta.DefaultExprs[i]; !hasDefault {
			return nil, methodParamList(methodMeta.Name, methodMeta).missingError(i, len(args), line, col)
		}
		expr, err := t.methodDefaultArg(methodMeta, i, result, callSiteReceiver, recvType, typeSubst, nil, line, col)
		if err != nil {
			return nil, err
		}
		result[i] = expr
	}
	return result, nil
}

// lowerArg lowers one call argument, the value v (argContent), against its
// slot's expected type: a direct lambda through lowerLambdaArg, anything else
// through transformArgument. strict is the untyped-lambda-parameter policy
// (see transformArgument).
func (t *galaASTTransformer) lowerArg(v argValue, s slot, strict bool) (ast.Expr, error) {
	var expr ast.Expr
	var err error
	if v.lambda.ok() {
		expr, err = t.lowerLambdaArg(v.lambda, s, strict)
	} else {
		expr, err = t.transformArgument(v.expr, s, strict)
	}
	if err == nil && v.spread {
		err = t.checkSpreadArg(v.expr, expr, spreadSlotElem(s))
	}
	if err == nil {
		t.recordCallArg(v, expr)
	}
	return expr, err
}

// lowerLambdaArg lowers a lambda standing in argument slot s, marking it as the
// Try thunk when the slot is one.
func (t *galaASTTransformer) lowerLambdaArg(l lambdaSrc, s slot, strict bool) (ast.Expr, error) {
	if s.tryThunk {
		prev := t.tryThunkLambda
		t.tryThunkLambda = l
		defer func() { t.tryThunkLambda = prev }()
	}
	expectedRetType, expectedParamTypes, variadic, isFunc := t.lambdaExpectation(s.typ)
	declaredResult := t.declaresAnyResult(s)
	if !isFunc && s.funcResult != nil {
		// A result is expected: the parameter's own type, which may spell
		// `any`, or the body's type where it names a type parameter or does
		// not resolve (an unusable part, spelled `any` like a placeholder).
		expectedRetType = t.typeToExpr(s.funcResult)
		declaredResult = !transpiler.ContainsUnusable(s.funcResult)
	}
	if !isFunc && s.typ != nil && (s.typ.IsAny() || s.typ.String() == "interface{}") {
		// A slot typed `any` (a Go `func Register(h any)`) takes the lambda as
		// it is: each parameter is `any`, as the callee declares.
		expectedParamTypes = slices.Repeat([]transpiler.Type{s.typ}, l.paramCount())
	}
	b := t.goResultsBodyFor(s.typ, "this lambda").withBody(l.expression())
	lit, checks, err := t.lowerLambda(l, expectedRetType, expectedParamTypes, variadic, strict, declaredResult, s.written, s.fixedParams, b)
	if err != nil {
		return nil, err
	}
	if (lit.Type.Results == nil || len(lit.Type.Results.List) == 0) && t.slotWantsInferredResult(s, isFunc) {
		return nil, t.valuelessLambdaError(l)
	}
	if err := t.checkInoutFuncSlot(lit, s.typ, l.at()); err != nil {
		return nil, err
	}
	return t.finishLambda(lit, checks, s.typ, l.at(), l.expression(), b)
}

// slotWantsInferredResult reports whether slot s takes a function with one
// result whose type the lambda filling it gives: the slot has no type but a
// function result (slot.funcResult), or its function type's result is a type
// parameter the call leaves to the lambda — masked as unresolved (NilType),
// or an open slot's `any` placeholder. isFunc is whether s.typ is a function
// type.
func (t *galaASTTransformer) slotWantsInferredResult(s slot, isFunc bool) bool {
	if !isFunc {
		return s.funcResult != nil
	}
	ft := t.resolveTranspilerTypeAsFuncType(s.typ)
	if ft == nil || len(ft.Results) != 1 {
		return false
	}
	r := ft.Results[0]
	return r.IsNil() || s.open && r == anyTypeArg
}

// valuelessLambdaError reports l, a lambda filling a parameter that takes a
// function with a result (slot.funcResult), when its body has no value: a
// void call, an assignment, or a block ending in a statement. No function
// without a result fits the parameter, so Go would reject the call.
func (t *galaASTTransformer) valuelessLambdaError(l lambdaSrc) error {
	msg := fmt.Sprintf("this lambda has no value, but %s takes a function with a result here; end the lambda in the value to return", t.lambdaArgCalleeOr(l, "the function it is passed to"))
	if block := l.block(); block.ok() {
		return t.errorAtBlockEnd(block, msg)
	}
	return t.semanticErrorAtNode(l.at(), msg)
}

// declaresAnyResult reports whether slot s is a function type whose results the
// slot itself spells with `any` (`func() any`, `func() Array[any]`,
// `func() (any, error)`), so that a lambda filling it returns that type. In an expectation `any` otherwise
// stands for a type not inferred yet: a callee's unbound type parameter, or
// any type of an open slot that may hold one (slot.bound).
func (t *galaASTTransformer) declaresAnyResult(s slot) bool {
	if s.open && !s.bound {
		return false
	}
	ft := t.resolveTranspilerTypeAsFuncType(s.typ)
	if ft == nil || len(ft.Results) == 0 {
		return false
	}
	spellsAny := false
	for _, r := range ft.Results {
		if typeNameMatches(r, t.isUnboundTypeParam) {
			return false
		}
		spellsAny = spellsAny || typeNameMatches(r, func(name string) bool { return name == "any" })
	}
	return spellsAny
}

// literalField reports whether c is a struct literal (no sealed variant)
// whose slots are typed as its fields declare.
func (c functionCallContext) literalField() bool {
	return c.structLiteral && c.structFieldDeclared != nil && c.variant == nil
}

// ctorField is the field at fills of the construction callCtx makes, as
// declared, with the type parameters it is written over and the bindings the
// call's slots are typed with. A struct literal's field is as the struct
// declares it, whether the struct has an Apply or not: the literal calls
// none. A type with an Apply of its own otherwise types the call's slots
// from Apply, which need not be its fields, so only a sealed variant's
// Apply, whose parameters are its fields, is read. ctor is false when the
// call is neither; declared is nil when at fills no field.
func (c functionCallContext) ctorField(at argPlace) (declared transpiler.Type, typeParams []string, subst typeSubstMap, ctor bool) {
	switch {
	case c.literalField():
		if i := at.index(c.structFieldNames, func(slot int) int { return slot }); i >= 0 && i < len(c.structFieldDeclared) {
			declared = c.structFieldDeclared[i]
		}
		return declared, c.structTypeParams, c.structTypeSubst, true
	case c.applyMethodMeta != nil && c.variant != nil:
		mm := c.applyMethodMeta
		if i := at.index(mm.ParamNames, func(slot int) int { return methodParamIndex(mm, slot) }); i >= 0 && i < len(mm.ParamTypes) {
			declared = mm.ParamTypes[i]
		}
		return declared, slices.Concat(c.applyTypeParams, mm.TypeParams), c.applyTypeSubst, true
	}
	return nil, nil, nil, false
}

// settledFuncResult reports whether the parameter or field the argument at
// fills (paramIdx of a GALA callee's parameters) is a function whose one
// result is as declared or written: it names none of the callee's type
// parameters but those the call writes type arguments for
// (settledTypeParams); a struct literal's field, a sealed variant
// constructor's Apply parameter, or the parameter of the non-generic Apply
// of a non-generic struct the call goes through, names none of the type's or
// Apply's type parameters but those the call writes; or the callee is a Go
// function with none of its own. A call through a generic type's or a
// generic Apply, and a generic Go function, are not known to settle it.
func (t *galaASTTransformer) settledFuncResult(callCtx functionCallContext, paramIdx int, at argPlace) bool {
	// A literal of a struct with an Apply of its own: a named argument's
	// slot is its field's (resolveNamedArgExpectedFuncType), a positional
	// one's only where literalFuncField found it of the field's signature,
	// retyped or as Apply's parameter already was.
	if callCtx.literalField() && callCtx.applyMethodMeta != nil && at.name == "" && !at.fieldSlot {
		return false
	}
	// A struct literal, or a sealed variant's constructor (ctorField); a call
	// through a type's Apply is read by the cases below.
	if declared, typeParams, _, ctor := callCtx.ctorField(at); ctor {
		return declared != nil && t.declaredOwnResult(declared, unwrittenTypeParams(typeParams, callCtx.settledTypeParams))
	}
	switch {
	case callCtx.applyMethodMeta != nil && !callCtx.applyViaAlias && len(callCtx.structFieldDeclared) > 0 && !callCtx.structLiteral && at.name == "" &&
		len(callCtx.applyTypeParams) == 0 && len(callCtx.applyMethodMeta.TypeParams) == 0:
		// A positional argument of a call going through the non-generic
		// Apply of a non-generic struct with fields, named as itself, whose
		// slot is Apply's parameter, as Apply declares it. Every call naming
		// the type through an alias is left out, a valid one too: an Apply on
		// another type, or reached through an alias, may be one GALA rejects
		// (GALA-E0048), whose report must come first. A generic one's slot
		// may be a field's instead, where Apply's parameter names a type
		// parameter (resolveExpectedArgType), and a named argument's is a
		// field's first (resolveNamedArgExpectedFuncType).
		mm := callCtx.applyMethodMeta
		i := at.index(mm.ParamNames, func(slot int) int { return methodParamIndex(mm, slot) })
		if i < 0 || i >= len(mm.ParamTypes) {
			return false
		}
		return t.declaredOwnResult(mm.ParamTypes[i], slices.Concat(callCtx.applyTypeParams, mm.TypeParams))
	case callCtx.certainCallee:
		// A value of function type with a certain type (`g` of `g func(func(int) float64)`).
		return true
	case len(callCtx.structTypeParams) > 0 || callCtx.funcMeta == nil && callCtx.goSig == nil:
		return false
	case callCtx.funcMeta != nil:
		if paramIdx < 0 || paramIdx >= len(callCtx.funcMeta.ParamTypes) {
			return false
		}
		param := callCtx.funcMeta.ParamTypes[paramIdx]
		if inner, isSendable := transpiler.UnwrapSendable(param); isSendable {
			param = inner
		}
		ft := t.resolveTranspilerTypeAsFuncType(param)
		if ft == nil || len(ft.Results) != 1 {
			return false
		}
		named := map[string]bool{}
		t.collectReferencedParams(ft.Results[0], callCtx.funcMeta.TypeParams, named)
		for tp := range named {
			if !callCtx.settledTypeParams[tp] {
				return false
			}
		}
		return true
	case callCtx.goSig != nil:
		return len(callCtx.goSig.TypeParams) == 0
	}
	return false
}

// argPlace is where a call argument goes: its position among the positional
// arguments (-1 for one passed by name) and its name ("" for a positional
// one); fieldSlot says a positional argument's slot has its literal field's
// signature (see literalFuncField).
type argPlace struct {
	slot      int
	name      string
	fieldSlot bool
	// valueOnly: the argument fills a literal's field that may hold any
	// value where Apply takes a thunk (valueUnderThunk): a plain value
	// there is the field's value, never wrapped as the thunk.
	valueOnly bool
}

// index is the parameter or field the argument fills: the one of its name
// among names, or else bySlot of its position; -1 when neither.
func (a argPlace) index(names []string, bySlot func(int) int) int {
	if a.name != "" {
		return slices.Index(names, a.name)
	}
	if a.slot < 0 {
		return -1
	}
	return bySlot(a.slot)
}

// declaredOwnResult reports whether declared, a parameter's or field's type
// as written, is a function whose one result names none of typeParams: the
// result is as declared whatever the call binds them to.
func (t *galaASTTransformer) declaredOwnResult(declared transpiler.Type, typeParams []string) bool {
	if declared == nil {
		return false
	}
	if inner, isSendable := transpiler.UnwrapSendable(declared); isSendable {
		declared = inner
	}
	ft := t.resolveTranspilerTypeAsFuncType(declared)
	return ft != nil && len(ft.Results) == 1 && !typeMentionsTypeParam(ft.Results[0], typeParams)
}

// declaredFixedParams reports whether the parameter paramIdx of the call's
// callee is a function whose parameter types the callee writes, none naming
// one of its type parameters: a GALA function's, or any of a non-generic Go
// function's. A lambda filling it takes them as they are, where one bound
// by the call's inference may be typed otherwise than Go infers it (#1658).
func (t *galaASTTransformer) declaredFixedParams(callCtx functionCallContext, paramIdx int) bool {
	switch {
	case callCtx.funcMeta != nil:
		if paramIdx < 0 || paramIdx >= len(callCtx.funcMeta.ParamTypes) {
			return false
		}
		param := callCtx.funcMeta.ParamTypes[paramIdx]
		if inner, isSendable := transpiler.UnwrapSendable(param); isSendable {
			param = inner
		}
		ft := t.resolveTranspilerTypeAsFuncType(param)
		return ft != nil && !slices.ContainsFunc(ft.Params, func(p transpiler.Type) bool {
			return typeMentionsTypeParam(p, callCtx.funcMeta.TypeParams)
		})
	case callCtx.goSig != nil:
		return len(callCtx.goSig.TypeParams) == 0
	}
	return false
}

// methodSettledResult reports whether the parameter paramIdx of method mm is
// a function whose result names none of the method's own type parameters
// nor recvTypeParams, those of its receiver's type, but those the call
// settles (written: those it writes type arguments for or a certain type
// binds, see withReceiverSettled): it is as declared or written. Any other
// inferred type argument may be an untyped constant's binding, or rest on
// one (a receiver an earlier such call returned), which the transformer may
// type otherwise than Go does.
func (t *galaASTTransformer) methodSettledResult(mm *transpiler.MethodMetadata, recvTypeParams []string, written map[string]bool, paramIdx int) bool {
	if mm == nil || paramIdx < 0 || paramIdx >= len(mm.ParamTypes) {
		return false
	}
	param := mm.ParamTypes[paramIdx]
	if inner, isSendable := transpiler.UnwrapSendable(param); isSendable {
		param = inner
	}
	ft := t.resolveTranspilerTypeAsFuncType(param)
	return ft != nil && len(ft.Results) == 1 && !typeMentionsTypeParam(ft.Results[0], unwrittenTypeParams(slices.Concat(mm.TypeParams, recvTypeParams), written))
}

// withReceiverSettled is settled, the method type parameters a call settles,
// with the receiver's type parameters recvTypeParams settled when the
// receiver has a certain type (certainExpr) — Go types it as the transformer
// does — and unsettled otherwise, a method type parameter spelled like one
// of them included: in the declared types it is the receiver's. settled is
// not modified.
func (t *galaASTTransformer) withReceiverSettled(settled map[string]bool, receiver ast.Expr, recvTypeParams []string) map[string]bool {
	if len(recvTypeParams) == 0 {
		return settled
	}
	certain := t.certainExpr(receiver)
	if len(settled) == 0 && !certain {
		return settled
	}
	out := make(map[string]bool, len(settled)+len(recvTypeParams))
	maps.Copy(out, settled)
	for _, tp := range recvTypeParams {
		out[tp] = certain
	}
	return out
}

// withSettled is settled with typeParams added, made when nil and tps are
// given; settled is modified otherwise.
func withSettled(settled map[string]bool, typeParams []string) map[string]bool {
	for _, tp := range typeParams {
		if settled == nil {
			settled = make(map[string]bool, len(typeParams))
		}
		settled[tp] = true
	}
	return settled
}

// withSettledKeys is settled with bound's type parameters added, as
// withSettled.
func withSettledKeys(settled map[string]bool, bound map[string]transpiler.Type) map[string]bool {
	for tp := range bound {
		if settled == nil {
			settled = make(map[string]bool, len(bound))
		}
		settled[tp] = true
	}
	return settled
}

// instantiatedLit reports whether e is a composite literal whose type writes
// its type arguments (`Mk[float64]{}`): Go types it as written.
func instantiatedLit(e ast.Expr) bool {
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	if !ok {
		return false
	}
	_, typeArgs := splitCallFunTypeArgs(lit.Type)
	return len(typeArgs) > 0
}

// certainLit reports whether e is a composite literal Go types as written:
// one whose type writes its type arguments (instantiatedLit), or names a
// type of a certain type (certainType) with none (`H{G: ...}`), as Go
// infers no composite literal's type arguments.
func (t *galaASTTransformer) certainLit(e ast.Expr) bool {
	if instantiatedLit(e) {
		return true
	}
	lit, ok := ast.Unparen(e).(*ast.CompositeLit)
	return ok && lit.Type != nil && t.certainType(t.astTypeToTranspilerType(lit.Type))
}

// settlesEveryTypeParam reports whether call, the lowered call of the generic
// GALA function fm whose context lowering its arguments left as callCtx,
// binds each of its type parameters to a certain type (certainType) as Go
// binds it: one the call settles, or one only arguments Go reads as the
// transformer does bind (typeParamsBindAsGo). A caller's T is not the
// callee's, and a placeholder binding is not the type Go infers.
func (t *galaASTTransformer) settlesEveryTypeParam(fm *transpiler.FunctionMetadata, callCtx *functionCallContext, call *ast.CallExpr) bool {
	subst := callCtx.inferredTypeSubst
	var unbound []string
	for _, tp := range fm.TypeParams {
		switch b, has := subst[tp]; {
		case callCtx.placeholderTypeParams[tp]:
			return false
		case !has:
			unbound = append(unbound, tp)
		case !t.certainType(b):
			return false
		}
	}
	if len(unbound) > 0 {
		if subst = t.literalBindings(fm, call, subst, unbound); subst == nil {
			return false
		}
	}
	settled := callCtx.settledTypeParams
	if _, written := splitCallFunTypeArgs(ast.Unparen(call.Fun)); len(written) > 0 {
		// The lowering writes them (`pick[Shape](c, s)`): Go binds them
		// as written.
		settled = withSettled(maps.Clone(settled), fm.TypeParams[:min(len(written), len(fm.TypeParams))])
	}
	return t.typeParamsBindAsGo(fm.TypeParams, settled, subst, fm.ParamTypes, call.Args, fm.Variadic)
}

// literalBindings is subst with unbound, the type parameters of fm the
// transformer leaves to Go to infer (`apply((x int) => 2)` for
// `apply[T, U](f func(T) U)`), bound as Go binds them from the types the
// call's function literals write (lambdaActualFuncType): each to a certain
// type (certainType), and the call's type, as the transformer reads it, the
// result they make. nil when any is not.
func (t *galaASTTransformer) literalBindings(fm *transpiler.FunctionMetadata, call *ast.CallExpr, subst typeSubstMap, unbound []string) typeSubstMap {
	if fm.Variadic || len(call.Args) != len(fm.ParamTypes) {
		return nil
	}
	bound := make(typeSubstMap, len(unbound))
	for i, p := range fm.ParamTypes {
		if lit, isLit := ast.Unparen(call.Args[i]).(*ast.FuncLit); isLit && typeMentionsTypeParam(p, unbound) {
			t.unifyGoParam(p, t.lambdaActualFuncType(lit), unbound, bound)
		}
	}
	for _, tp := range unbound {
		if b, has := bound[tp]; !has || !t.certainType(b) {
			return nil
		}
	}
	maps.Copy(bound, subst)
	if !t.sameUnaliased(t.getExprTypeName(call), t.substituteInType(fm.ReturnType, bound)) {
		return nil
	}
	return bound
}

// typeParamsBindAsGo reports whether args, the lowered arguments of a call
// filling params, bind each of tps but those settled, and bind them only
// through arguments whose types Go reads as the transformer does: an untyped
// constant, whose default type both widen alike, or a value of a certain type
// (certainExpr), filling a bare type parameter, or a function literal of a
// certain type (certainType), whose lowering writes its types, and, with the
// transformer's bindings given (subst), as it binds them. A variadic
// callee's are not asked.
func (t *galaASTTransformer) typeParamsBindAsGo(tps []string, settled map[string]bool, subst typeSubstMap, params []transpiler.Type, args []ast.Expr, variadic bool) bool {
	open := slices.DeleteFunc(slices.Clone(tps), func(tp string) bool { return settled[tp] })
	if len(open) == 0 {
		return true
	}
	if variadic || len(args) != len(params) {
		return false
	}
	bound := make(map[string]bool, len(open))
	for i, p := range params {
		if !typeMentionsTypeParam(p, open) {
			continue
		}
		arg := ast.Unparen(args[i])
		switch lit, isLit := arg.(*ast.FuncLit); {
		case isLit:
			written := t.lambdaActualFuncType(lit)
			if !t.certainType(written) {
				return false // written with a caller's type parameter
			}
			if subst != nil && !t.bindsAs(p, written, open, subst) {
				return false // Go infers from the literal another type
			}
		case !slices.Contains(open, p.String()):
			return false
		case !t.isUntypedConstArg(arg):
			if !t.certainExpr(arg) || subst != nil && !t.sameUnaliased(subst[p.String()], t.getExprTypeName(arg)) {
				return false // Go binds it to the argument's type
			}
		}
		for _, tp := range open {
			bound[tp] = bound[tp] || typeMentionsTypeParam(p, []string{tp})
		}
	}
	return !slices.ContainsFunc(open, func(tp string) bool { return !bound[tp] })
}

// certainExpr reports whether e, a lowered expression, has a type Go gives it
// as the transformer does: a name of a certain type (certainName), a
// composite literal Go types as written (certainLit), a conversion
// (`int64(1)`, `MyInt(1)`, `time.Duration(1)`; isConversion), a call of a
// non-generic GALA function whose result names no type parameter (`mk()`),
// a call of a generic one whose arguments bind every type argument as Go
// does (certainCalls, settlesEveryTypeParam),
// or a call of a GALA method with a resolved result on a receiver of a
// certain type (`Mk[float64]{}.Apply(0.5)`, or the free function a generic
// type's method lowers to, `Box_Self[float64](b)`), whose own type
// parameters, if any, its arguments bind as Go does (typeParamsBindAsGo,
// `Box_Map(b, func(v float64) float64 {...})`); a call of a function
// literal or of a value of a certain function type (a name, or any certain
// value: `h.G.Get()()`), whose result is as its type writes; or a pointer to, or through, a value of a certain type (`&b`,
// `*p`). Any other generic call's result is not: Go may infer its type
// arguments otherwise.
func (t *galaASTTransformer) certainExpr(e ast.Expr) bool {
	e = ast.Unparen(e)
	if t.certainName(e) || t.certainLit(e) {
		return true
	}
	var call *ast.CallExpr
	switch v := e.(type) {
	case *ast.UnaryExpr:
		// `&b`: a pointer to a value of a certain type.
		return v.Op == token.AND && t.certainExpr(v.X)
	case *ast.StarExpr:
		// `*p`: the value a pointer of a certain type points to.
		return t.certainExpr(v.X)
	case *ast.CallExpr:
		call = v
	default:
		return false
	}
	if t.certainCalls[call] {
		return true
	}
	// A method's receiver is asked first, so no receiver of another type
	// has its method looked up (galaCallee), nor its type asked.
	recvChecked := false
	callee, _ := splitCallFunTypeArgs(ast.Unparen(call.Fun))
	switch fun := callee.(type) {
	case *ast.FuncLit:
		// Called where it is written (an IIFE): its result is as written.
		return t.certainFuncTypeResult(t.lambdaActualFuncType(fun))
	case *ast.Ident:
		if t.bindingScope(fun.Name) != nil {
			// A value of function type: of a certain type itself, its
			// result is as its type writes.
			if !t.certainName(fun) {
				return false
			}
			typ, _, _ := t.scopeLookup(fun.Name)
			return t.certainFuncTypeResult(typ)
		}
	case *ast.CallExpr:
		// `h.G.Get()()`: a certain value of function type (here a field
		// read through its immutable box) is called as its type writes.
		return t.certainExpr(fun) && t.certainFuncTypeResult(t.getExprTypeName(fun))
	case *ast.SelectorExpr:
		if !t.isImportIdent(fun.X) {
			if !t.certainExpr(fun.X) {
				return false
			}
			recvChecked = true
		}
	}
	fn, m, recv := t.galaCallee(call)
	if m != nil {
		return !transpiler.ContainsUnusable(m.ReturnType) && recv != nil && (recvChecked || t.certainExpr(recv)) && t.methodArgsBindAsGo(call, m)
	}
	if fn == nil && t.isConversion(call) {
		return true
	}
	return t.certainFuncResult(fn)
}

// isConversion reports whether call, a lowered call no GALA function or
// method makes, converts its one argument to a type of a certain type
// (certainType), which Go gives it as written: a predeclared type
// (`int64(x)`), a GALA alias (`MyInt(x)` for `type MyInt int`,
// `units.Meters(x)`), a GALA opaque type (`UserID(x)`;
// opaqueConversionCallee) or a Go one (`time.Duration(x)`, a type of the
// package's own .go files; namesGoType), one the transformer types as written
// too. A bare name a binding, a local type or a type parameter hides, and a
// qualifier a binding hides (`time.Duration(x)` with a local `time` is a
// method call), name no such type.
func (t *galaASTTransformer) isConversion(call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	fun := ast.Unparen(call.Fun)
	switch base, _ := splitCallFunTypeArgs(fun); b := base.(type) {
	case *ast.Ident:
		if t.bindingScope(b.Name) != nil || t.isLocalTypeName(b.Name) || t.isActiveTypeParam(b.Name) {
			return false
		}
		if isPredeclaredValueType(transpiler.BasicType{Name: b.Name}) {
			return true
		}
	case *ast.SelectorExpr:
		if !t.isImportIdent(b.X) {
			return false
		}
	default:
		return false
	}
	if _, isAlias := t.typeAliases[t.getBaseTypeName(fun)]; !isAlias && t.opaqueConversionCallee(fun) == nil && !t.namesGoType(fun) {
		return false
	}
	typ := t.astTypeToTranspilerType(fun)
	return t.certainType(typ) && t.sameUnaliased(t.getExprTypeName(call), typ)
}

// bindsAs reports whether typ, filling param, binds each of tps param
// names (unifyGoParam), and to the type subst gives it.
func (t *galaASTTransformer) bindsAs(param, typ transpiler.Type, tps []string, subst typeSubstMap) bool {
	bound := make(map[string]transpiler.Type)
	t.unifyGoParam(param, typ, tps, bound)
	for _, tp := range tps {
		if !typeMentionsTypeParam(param, []string{tp}) {
			continue
		}
		if b, binds := bound[tp]; !binds || !t.sameUnaliased(b, subst[tp]) {
			return false
		}
	}
	return true
}

// methodArgsBindAsGo reports whether call, of the GALA method m, binds each
// of m's own type parameters as Go does (typeParamsBindAsGo): only the free
// function a generic type's method lowers to has any, its arguments
// following its receiver, and the call writes no type argument.
func (t *galaASTTransformer) methodArgsBindAsGo(call *ast.CallExpr, m *transpiler.MethodMetadata) bool {
	if len(m.TypeParams) == 0 {
		return true
	}
	if _, written := splitCallFunTypeArgs(call.Fun); len(written) > 0 || t.genericMethodCalls[call] != m || len(call.Args) == 0 {
		return false
	}
	return t.typeParamsBindAsGo(m.TypeParams, nil, nil, m.ParamTypes, call.Args[1:], m.Variadic)
}

// certainFuncTypeResult reports whether typ is a function type whose one
// result is of a certain type (certainType), as certainFuncResult asks of a
// GALA function's metadata.
func (t *galaASTTransformer) certainFuncTypeResult(typ transpiler.Type) bool {
	ft := t.resolveTranspilerTypeAsFuncType(typ)
	return ft != nil && len(ft.Results) == 1 && t.certainType(ft.Results[0])
}

// certainFuncResult reports whether fn, a GALA function's metadata (nil for
// none), is not generic and has a result of a certain type (certainType):
// Go types a call of it as the transformer does.
func (t *galaASTTransformer) certainFuncResult(fn *transpiler.FunctionMetadata) bool {
	return fn != nil && len(fn.TypeParams) == 0 && t.certainType(fn.ReturnType)
}

// certainBinding reports whether name i a val or var declaration binds to
// typ has a certain type (markCertainType): annot naming no type parameter,
// or, with none, an initializer of a certain type, as written (init) or
// lowered (inits); through the lowered one, typ must be certain too
// (certainType).
func (t *galaASTTransformer) certainBinding(annot transpiler.Type, init exprSrc, typ transpiler.Type, inits declInits, i int) bool {
	if t.certainInitType(annot, init) {
		return true
	}
	return annot == nil && t.certainType(typ) && t.certainInit(inits, i)
}

// declInits are the lowered initializers of the names a val or var
// declaration with no written type binds, one per name (exprs). In a local
// one, their types (getExprTypeName) and, when it binds several, whether
// each is certain (certainExpr) are asked before any name binds: an
// initializer reads the bindings the declaration shadows (`val a, b = mk(),
// a`). A sole name's certainty is asked as it binds, when it is needed. At
// package level an initializer reads the declaration's own names, so each
// is typed as its name binds (initType). Zero for a declaration with a
// written type, whose type stands for both, or without one initializer per
// name.
type declInits struct {
	exprs   []ast.Expr
	types   []transpiler.Type
	certain []bool
}

// newDeclInits is the declInits of lowered, the initializers of a
// declaration of n names, annotated or not.
func (t *galaASTTransformer) newDeclInits(lowered []ast.Expr, n int, annotated bool) declInits {
	if annotated || len(lowered) != n {
		return declInits{}
	}
	d := declInits{exprs: lowered}
	if t.valsAreBoxed() {
		return d
	}
	d.types = make([]transpiler.Type, n)
	for i, e := range lowered {
		d.types[i] = t.getExprTypeName(e)
	}
	if n > 1 {
		d.certain = make([]bool, n)
		for i, e := range lowered {
			d.certain[i] = t.certainExpr(e)
		}
	}
	return d
}

// initType is the type of initializer i of d (getExprTypeName).
func (t *galaASTTransformer) initType(d declInits, i int) transpiler.Type {
	if d.types != nil {
		return d.types[i]
	}
	return t.getExprTypeName(d.exprs[i])
}

// certainInit reports whether initializer i of d has a certain type
// (certainExpr). At package level only while the analyzer records the
// bindings (InferPackageValTypes), which hands its verdict to every file of
// the package (packageValCertain, registerPackageVal).
func (t *galaASTTransformer) certainInit(d declInits, i int) bool {
	switch {
	case d.exprs == nil:
		return false
	case t.valsAreBoxed():
		return t.inferringPackageVals() && t.certainExpr(d.exprs[i])
	case d.certain != nil:
		return d.certain[i]
	}
	return t.certainExpr(d.exprs[i])
}

// certainType reports whether typ is a resolved type naming no type
// parameter, of the enclosing declaration or one left unbound (a callee's
// or receiver's), the only kind a binding or result can have certainly.
func (t *galaASTTransformer) certainType(typ transpiler.Type) bool {
	return !transpiler.ContainsUnusable(typ) && !t.hasTypeParams(typ) && !t.mentionsUnboundTypeParam(typ)
}

// certainName reports whether e, a lowered expression, reads a binding
// markCertainType recorded (bindingRef), or a field of one, read through
// its immutable box (`h.G.Get()`) or not: Go types it as the transformer
// does.
func (t *galaASTTransformer) certainName(e ast.Expr) bool {
	e = ast.Unparen(e)
	if b, bound := t.bindingRef(e); bound {
		return b.pkg == "" && t.hasCertainType(b.name)
	}
	if call, isCall := e.(*ast.CallExpr); isCall {
		get, isSel := call.Fun.(*ast.SelectorExpr)
		if !isSel || get.Sel.Name != transpiler.MethodGet || len(call.Args) != 0 {
			return false
		}
		e = get.X
	}
	field, isField := e.(*ast.SelectorExpr)
	return isField && t.certainName(field.X)
}

// unwrittenTypeParams is typeParams but those a call writes type arguments
// for (written).
func unwrittenTypeParams(typeParams []string, written map[string]bool) []string {
	if len(written) == 0 {
		return typeParams
	}
	return slices.DeleteFunc(slices.Clone(typeParams), func(tp string) bool { return written[tp] })
}

// writtenTypeParamSet names the leading typeParams a call writes n type
// arguments for; nil when it writes none.
func writtenTypeParamSet(typeParams []string, n int) map[string]bool {
	if n == 0 {
		return nil
	}
	written := make(map[string]bool, n)
	for _, tp := range typeParams[:min(n, len(typeParams))] {
		written[tp] = true
	}
	return written
}

// certainTypeParams names the type parameters of fm an argument of args
// binds with a type the transformer knows as Go does: a name whose type is
// certain (hasCertainType), filling a parameter typed by the bare type
// parameter (`fold(z, ...)` for `zero U`, with `val z = 1.5`). Go binds the
// type parameter to that type, a typed argument before any constant. Only
// where the transformer's own binding (inferred) is that very type, and no
// constant alone bound it (weak), is it settled: `both(Limit, z, ...)` binds
// U to the constant's int first, where Go infers z's float64.
func (t *galaASTTransformer) certainTypeParams(fm *transpiler.FunctionMetadata, args []callArg, inferred typeSubstMap, weak map[string]transpiler.Type) []string {
	var out []string
	for _, a := range args {
		if a.spread || a.lambda.ok() {
			continue
		}
		pi := funcParamIndex(fm, a.slot)
		if pi < 0 || pi >= len(fm.ParamTypes) || fm.Variadic && pi == len(fm.ParamTypes)-1 {
			continue
		}
		tp := fm.ParamTypes[pi].String()
		if !slices.Contains(fm.TypeParams, tp) {
			continue
		}
		if _, isWeak := weak[tp]; isWeak {
			continue
		}
		name := a.expr.bareIdent()
		if name == "" || !t.hasCertainType(name) {
			continue
		}
		typ, _, _ := t.scopeLookup(name)
		if bound, ok := inferred[tp]; ok && typ != nil && !typ.IsNil() && bound.String() == typ.String() {
			out = append(out, tp)
		}
	}
	return out
}

// knownPlaceholderResult reports whether r, the one result of the function
// slot s, is a type a placeholder lambda filling s takes as its own result
// rather than its body's: the result s declares with an `any` in it
// (declaresAnyResult), or a concrete one (`Shape`, `Option[Shape]`). Neither
// is one that is, or holds, an unusable type or an unbound type parameter.
// Unless the slot's result is settled (slot.settledResult), one holding a
// basic Go type (`int`, `string`, ...; `any` and the `error` interface aside)
// is not known either: only an untyped constant may have bound it
// (`fold(0, toFloat(_))` binds U to the `0`'s `int` until Go infers float64
// from the literal, and `foldO(0, Some(toFloat(_)))` binds Option[U] to
// Option[int]), and the body's own type is what Go infers the call from.
func (t *galaASTTransformer) knownPlaceholderResult(s slot, r transpiler.Type) bool {
	if r == nil || transpiler.ContainsUnusable(r) || t.mentionsUnboundTypeParam(r) {
		return false
	}
	basic := transpiler.FirstType(r, isPredeclaredValueType)
	if basic != nil && !s.settledResult {
		return false
	}
	return t.declaresAnyResult(s) || transpiler.FirstType(r, transpiler.IsUnusableOrAny) == nil
}

// constBoundResult reports whether r, the one result of the function slot s,
// is one knownPlaceholderResult leaves to the body only because an untyped
// constant alone may have bound it: known, were the slot's result settled.
func (t *galaASTTransformer) constBoundResult(s slot, r transpiler.Type) bool {
	if s.settledResult {
		return false
	}
	s.settledResult = true
	return t.knownPlaceholderResult(s, r)
}

// takesSlotConstResult reports whether a placeholder body of untyped
// constants alone, own their default type, takes r, the result of its slot
// only a constant may have bound (constBoundResult): unless it is r
// already, or its constants are of a wider kind than r (numericConstRank),
// which Go binds the type parameter to, as it does the widest of a call's
// untyped constants (`fold(1, if (_ > 0) 2.0 else 0)` binds float64).
func (t *galaASTTransformer) takesSlotConstResult(own, r transpiler.Type) bool {
	if t.sameUnaliased(own, r) {
		return false
	}
	ownRank, rRank := numericConstRank(own.String()), numericConstRank(r.String())
	return ownRank < 0 || rRank < 0 || ownRank <= rRank
}

// yieldsOnlyUntypedConsts reports whether e, a lowered value, is made of
// untyped constants alone: one (isUntypedConstArg), or an if, match or block
// lowered to a function literal called in place with no arguments, each
// value it returns one such (iifeReturns).
func (t *galaASTTransformer) yieldsOnlyUntypedConsts(e ast.Expr) bool {
	e = ast.Unparen(e)
	if t.isUntypedConstArg(e) {
		return true
	}
	if call, isCall := e.(*ast.CallExpr); !isCall || len(call.Args) != 0 {
		return false
	}
	lit, _ := iifeReturns(e, t.yieldsOnlyUntypedConsts)
	return lit != nil
}

// goTypeKey returns the Go type info key of a type named as written: a bare
// name the package's own .go files declare, or `qualifier.Name` of an import.
func (t *galaASTTransformer) goTypeKey(name string) string {
	if qualifier, bare, ok := strings.Cut(name, "."); ok {
		return t.goQualifiedName(qualifier, bare)
	}
	return t.ownGoTypeKey(name)
}

// conversionFuncType returns the function type a call of fun converts to when
// fun names a function type rather than a function: a GALA alias (through a
// chain of them; a generic one instantiated as written, `Conv[int, string]`),
// a Go type of the package's own .go files, or an imported Go one
// (`http.HandlerFunc`), a generic Go one written with its type arguments
// (`Pred[int]`, `iter.Seq[string]`) instantiated with them. It returns nil
// otherwise, including for a generic alias or Go named type written without
// its type arguments, which names no type yet, for an indexed value
// (`fns[0](...)`), and for a generic Go type that GALA gives methods (see
// givenMethodsLambdaSlot). A type with a companion Apply that GALA gives
// methods is called through that.
func (t *galaASTTransformer) conversionFuncType(fun ast.Expr) *transpiler.FuncType {
	name := t.extractFuncName(fun)
	if name == "" {
		return nil
	}
	if _, isAlias := t.typeAliases[name]; isAlias {
		return t.resolveTranspilerTypeAsFuncType(t.astTypeToTranspilerType(fun))
	}
	switch f := fun.(type) {
	case *ast.IndexExpr, *ast.IndexListExpr:
		base, _ := splitCallFunTypeArgs(f)
		if sel, ok := base.(*ast.SelectorExpr); ok {
			base = sel.X // a local shadowing the package qualifier
		}
		if id, ok := base.(*ast.Ident); ok && t.shadowingScope(id.Name) != nil {
			return nil
		}
		// Any number of results, as goNamedFuncType allows.
		if ft, ok := t.goDefinedUnderlying(t.astTypeToTranspilerType(fun), nil).(transpiler.FuncType); ok {
			return &ft
		}
		return nil
	}
	if ft := t.goNamedFuncType(name); ft != nil {
		return ft
	}
	// A dot-imported one that GALA gives methods has metadata, which hides its
	// Go type info from goNamedFuncType.
	// A call of one with a companion Apply is Apply's.
	meta := t.getTypeMeta(name)
	if data := t.goDataWithGalaMethods(fun, meta); data != nil && data.Kind == "named" && len(data.TypeParams) == 0 && meta.Methods["Apply"] == nil {
		if ft, isFunc := data.Underlying.(transpiler.FuncType); isFunc {
			return &ft
		}
	}
	return nil
}

// givenMethodsLambdaSlot returns the function type a lambda converted by
// fun(args) is typed by, where fun is a generic Go function type, written with
// its type arguments, that GALA gives methods (`Pred[int]((x) => x > 1)`); nil
// for any other call. Any other argument converts as it is: its own type may
// be one GALA gives methods too, which hides that it is a function. Nil too
// for a signature with a part Go type info spells without its type arguments
// (`func(T) Box[T]` recorded as `func(T) Box`), which is no type to give.
func (t *galaASTTransformer) givenMethodsLambdaSlot(fun ast.Expr, args argsSrc) *transpiler.FuncType {
	if len(args.list) != 1 {
		return nil
	}
	if _, written := splitCallFunTypeArgs(fun); len(written) == 0 {
		return nil
	}
	arg := args.list[0]
	if !arg.lambda() {
		v, err := t.argContent(arg)
		if err != nil || v.spread {
			return nil
		}
		if _, placeholder := placeholderSites(v.expr); !placeholder {
			return nil
		}
	}
	data := t.goTypeGivenMethods(fun)
	if data == nil || data.Kind != "named" || t.getTypeMeta(t.getBaseTypeName(fun)).Methods["Apply"] != nil {
		return nil
	}
	gen, ok := t.astTypeToTranspilerType(fun).(transpiler.GenericType)
	if !ok || len(gen.Params) != len(data.TypeParams) {
		return nil
	}
	ft, ok := t.instantiateGoType(data.Underlying, data.TypeParams, gen.Params).(transpiler.FuncType)
	if !ok || transpiler.ContainsUnusable(ft) || t.namesBareGoGeneric(ft) {
		return nil
	}
	return &ft
}

// goNamedFuncType returns the underlying function type of the non-generic Go
// named function type name (`http.HandlerFunc`, or a type of the package's own
// .go files), or nil.
func (t *galaASTTransformer) goNamedFuncType(name string) *transpiler.FuncType {
	if ft, generic := t.goNamedFuncSignature(name); !generic {
		return ft
	}
	return nil
}

// goNamedFuncSignature returns the underlying function type of the Go named
// function type name, generic or not, and whether it is generic; nil when
// name names no Go function type.
func (t *galaASTTransformer) goNamedFuncSignature(name string) (*transpiler.FuncType, bool) {
	if t.goTypeInfo == nil {
		return nil, false
	}
	td := t.goTypeInfo.GetTypeData(t.goTypeKey(name))
	if td == nil {
		// A dot-imported one (`HandlerFunc` under `import . "net/http"`).
		td = t.goTypeInfo.GetTypeData(t.dotImportedGoTypeKey(name))
	}
	if td != nil && td.Kind == "named" {
		if ft, isFunc := td.Underlying.(transpiler.FuncType); isFunc {
			return &ft, len(td.TypeParams) > 0
		}
	}
	return nil, false
}

// mayDeclareGenericMethod reports whether the type whose metadata key is base
// (resolveReceiverTypeAndLookupKey), of package pkg, declares a method name,
// or, where nothing is known of the type, a type of that name declares a
// generic one.
func (t *galaASTTransformer) mayDeclareGenericMethod(base, pkg, name string) bool {
	if meta, _ := t.getTypeMetaResolved(base); meta != nil {
		return meta.Methods[name] != nil
	}
	return t.isGenericMethodWithImports(base, pkg, name)
}

// isFuncField reports whether fun is `x.f` for a field f, read as it is (a
// `var` one), of function type of x's struct, whose metadata key is base
// (resolveReceiverTypeAndLookupKey).
func (t *galaASTTransformer) isFuncField(fun ast.Expr, base string) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || t.isImportIdent(sel.X) {
		return false
	}
	meta := t.getTypeMeta(base)
	if meta == nil || meta.Methods[sel.Sel.Name] != nil || meta.Fields[sel.Sel.Name] == nil {
		return false
	}
	return t.resolveTranspilerTypeAsFuncType(t.probeExprType(sel)) != nil
}

// calleeFuncType returns the function type of the value a call's callee reads
// when the callee is a value rather than a declared function: a val, var or
// parameter (the val through its `.Get()` unwrap), a struct's field (a val one
// likewise), an element of a slice, array or map, or the result of another
// call, parenthesized or not. A value typed by an alias of a function type has
// that function type, a generic alias's type arguments substituted, and one
// typed by a Go named function type has its underlying signature. It returns
// nil for any other callee, and for a value whose parameter types name a type
// parameter the code being transformed does not bind, such as the result of a
// generic function whose type arguments the call leaves undetermined: no lambda
// may be lowered against it.
func (t *galaASTTransformer) calleeFuncType(fun ast.Expr) *transpiler.FuncType {
	fun = ast.Unparen(fun)
	var typ transpiler.Type
	var calleeTypeParams []string
	if b, bound := t.bindingRef(fun); bound {
		if t.loweringDefault != nil && (b.pkg != "" || t.shadowingScope(b.name) == nil) {
			// A default is lowered at its use site but was written in its
			// own scope (see shadowingScope). A binding the default makes
			// itself is in scope; otherwise a foreign default's names are its
			// package's, and the use site's locals were not in scope: only
			// this package's own top-level vals type its own defaults.
			if t.loweringForeignDefault() || b.pkg == "" && !t.isTopLevelBinding(b.name) {
				return nil
			}
		}
		typ = b.typ
		if transpiler.IsUnusable(typ) {
			if _, isIdent := fun.(*ast.Ident); isIdent {
				// A bare name with no recorded type: inference would look the
				// name up as a type or function, not as this binding.
				return nil
			}
			// A val with no recorded type, read through its unwrap:
			// inference may still know it.
			typ = t.getExprTypeName(fun)
		}
	} else if call, isCall := fun.(*ast.CallExpr); isCall {
		typ = t.getExprTypeName(fun)
		if meta := t.getFunction(t.extractFuncName(call.Fun)); meta != nil {
			// The callee's own type parameters, which its result may still
			// name even where the caller declares a type of that name; one
			// the enclosing declaration also declares is that declaration's.
			for _, tp := range meta.TypeParams {
				if !t.activeTypeParams[tp] {
					calleeTypeParams = append(calleeTypeParams, tp)
				}
			}
		}
	} else if sel, isSel := fun.(*ast.SelectorExpr); isSel && !t.isImportIdent(sel.X) {
		if _, base := t.resolveReceiverTypeAndLookupKey(sel.X, sel.Sel.Name); !t.isFuncField(sel, base) {
			return nil
		}
		typ = t.getExprTypeName(fun)
	} else if t.marked(fun, operandElement) {
		typ = t.getExprTypeName(fun)
	} else {
		return nil
	}
	ft := t.resolveTranspilerTypeAsFuncType(typ)
	if named, isNamed := typ.(transpiler.NamedType); ft == nil && isNamed && !t.declaresType(named.Package, named.Name) {
		// A Go named function type, which no GALA type of that name hides.
		ft = t.goNamedFuncType(named.String())
	}
	if ft == nil || funcTypeParamsMentionTypeParams(ft.Params, calleeTypeParams) {
		return nil
	}
	for _, p := range ft.Params {
		if t.mentionsUnboundTypeParam(p) {
			return nil
		}
	}
	return ft
}

// valueCalleeParam is the type of the parameter argument argIdx of a call of
// fun fills, when fun is a value of function type: a name, a field, an element,
// what a pointer points to, a call's result or a lambda called at once. Nil
// otherwise.
func (t *galaASTTransformer) valueCalleeParam(fun ast.Expr, argIdx int) transpiler.Type {
	ft := t.calleeFuncType(fun)
	switch f := ast.Unparen(fun).(type) {
	case *ast.FuncLit:
		ft = t.resolveTranspilerTypeAsFuncType(t.lambdaActualFuncType(f))
	case *ast.StarExpr:
		// What a pointer points to.
		if ft == nil {
			ft = t.resolveTranspilerTypeAsFuncType(t.probeExprType(f))
		}
	}
	if ft == nil {
		return nil
	}
	if i := paramIndex(argIdx, ft.Params, ft.Variadic); i >= 0 {
		return ft.Params[i]
	}
	return nil
}

// lowerOrTypeBy is lower's result, unless the value it lowers has a type
// argument only its context gives (`None()`, `Left("x")`, `EmptyList()`) and
// so fails on its own (isUninferredTypeArgError): then it is against's, with
// the type context gives, when that is a settled one. As between the branches
// of a match (lowerBranches), a value with a type of its own keeps it. The
// first error is reported when context has no type for it either.
func (t *galaASTTransformer) lowerOrTypeBy(lower func() (ast.Expr, error), context func() transpiler.Type, against func(transpiler.Type) (ast.Expr, error)) (ast.Expr, error) {
	// What the discarded lowering recorded (editor hints, warnings) goes too.
	restore := t.trialCheckpoint()
	expr, err := lower()
	if err == nil || !isUninferredTypeArgError(err) {
		return expr, err
	}
	restore()
	typ := context()
	if transpiler.IsUnusable(typ) || !t.isSettledType(typ) {
		return nil, err
	}
	expr, againstErr := against(typ)
	if againstErr != nil && isUninferredTypeArgError(againstErr) {
		return nil, err
	}
	return expr, againstErr
}

// transformArgument lowers e, an expression standing in argument slot s.
// strict is the untyped-lambda-parameter policy of lowerLambda:
// a declared slot (a parameter or field default) passes true, so an unannotated
// lambda parameter the type does not cover is GALA-E0033; a call argument,
// whose expected type may still be partly inferred, passes false.
func (t *galaASTTransformer) transformArgument(e exprSrc, s slot, strict bool) (ast.Expr, error) {
	s.byName = true
	// A GALA alias of a function type (`f Conv[int, string]`) is a Go alias,
	// so the slot has that function type: every lowering below that keys on
	// a function type (lambdas, placeholders, partial functions, thunks)
	// sees through it.
	//
	// A Go named function type (`fs.WalkDirFunc`) is a distinct type: a
	// function literal written for it (a lambda, placeholder or partial
	// function) takes its signature, but any other value keeps the slot's
	// named type — it is never a by-name thunk.
	funcSlot := s.typ
	if _, isFunc := s.typ.(transpiler.FuncType); !isFunc {
		if ft := t.aliasedFuncType(s.typ); ft != nil {
			s.typ = *ft
			funcSlot = *ft
		} else if ft := t.resolveTranspilerTypeAsFuncType(s.typ); ft != nil {
			funcSlot = *ft
		}
	}
	expectedType := s.typ
	// A partial function literal standing alone lowers against the slot; one
	// with a suffix applied (`{ case ... }(x)`) is an ordinary expression.
	if pf := t.barePartial(e); pf.ok() {
		return t.transformPartialFunctionLiteral(pf, slot{typ: funcSlot, open: s.open})
	}

	// Try to find a lambda in this expression
	if l := t.lambdaIn(e); l.ok() {
		return t.lowerLambdaArg(l, s, strict)
	}

	// L4: Try to rewrite as a placeholder lambda if the expected type is a
	// function type and the expression contains `_` identifiers. A call
	// owning each `_` it is written with is none; it is lowered with no `_`
	// of a placeholder lambda around it in scope.
	if ft, isFunc := funcSlot.(transpiler.FuncType); isFunc && t.slotOwnsNoPlaceholders(e, ft) {
		t.hidePlaceholder()
		defer t.popScope()
	} else if expr, handled, err := t.tryRewriteAsPlaceholderLambda(e, funcSlot, s); err != nil {
		return nil, err
	} else if handled {
		// The placeholder lambda's body is e, lowered on its own: its one
		// value is checked here.
		b := t.goResultsBodyFor(funcSlot, "this lambda").withBody(e)
		if ret := soleReturnValue(expr.Body); ret != nil {
			if err := t.noteGoResultsValue(b, ret, e.at()); err != nil {
				return nil, err
			}
		}
		return t.finishLambda(expr, nil, funcSlot, e.at(), e, b)
	}

	// A by-name argument where Go expects a `func() (A, B, ...)` is that
	// thunk's one value: each value it gives — each branch of an if or match —
	// is checked as a Go-results body's (see lowerGoResultsValue).
	// A `nil` is no such value but the function itself, typed as the slot.
	byName := t.byNameGoResults(funcSlot).withBody(e)
	nilFunc := byName != nil && t.isParenthesizedNil(e)
	if nilFunc {
		byName = nil
	}
	s.goResults = byName

	// Check mode: an if-expression or match lowers its branches against the
	// slot type; anything else sees it pushed for downward inference. A call
	// passed by name is its thunk's value, so it is lowered against the
	// thunk's result (byNameCallValue).
	expr, ok := t.byNameCallValue(e, s, byName, nilFunc)
	var err error
	if !ok {
		lower := func() (ast.Expr, error) { return t.lowerAgainst(e, s, strict) }
		if f := t.classifyExpr(e); byName == nil && (f.grouped.ok() || f.ifExpr.ok() || f.match.ok()) {
			// An if or match passed by name (`if (b) None() else Some(1)` for
			// a `func() Option[int]`) is the thunk's value where its branches
			// find no type against the function type.
			expr, err = t.lowerOrTypeBy(lower, func() transpiler.Type { return t.byNameValueType(s) },
				func(typ transpiler.Type) (ast.Expr, error) {
					value := s
					value.typ, value.byName, value.declared = typ, false, nil
					return t.lowerAgainst(e, value, strict)
				})
		} else {
			expr, err = lower()
		}
	}
	if err != nil {
		return nil, err
	}
	if nilFunc && !s.open && !t.hasTypeParams(s.typ) {
		t.typeNilAs(ast.Unparen(expr), s.typ)
	}

	// Lift bare T value to Immutable[T] when the expected param type is
	// Immutable[T] but the actual arg expression is a bare T (literal,
	// arithmetic, etc.). Without this, Go rejects the bare value against
	// the Immutable[T] parameter slot — a parameter explicitly typed
	// `Immutable[T]`, or a type parameter resolved to it from another arg.
	if expectedType != nil && !expectedType.IsNil() && t.isImmutableType(expectedType) {
		expr = t.liftToImmutableForArg(expr, expectedType)
	}

	// By-name / thunk sugar: when the expected parameter type is a zero-arg
	// function type, lift a plain expression argument into a thunk so
	// `Future(doSomething())` means `Future(() => doSomething())`. Lambdas and
	// placeholder lambdas are handled by the earlier branches, so only bare
	// expressions reach here.
	// The thunk's body is led by e's line marker. A value of the parameter's
	// own named function type is passed as itself.
	if s.valueOnly || t.ofDeclaredFuncType(expr, s, expectedType) {
		return expr, nil
	}
	if wrapped, ok := t.wrapExprAsThunkIfNeeded(expr, expectedType, s.tryThunk, s.enclosingTypeParams && !s.open, t.exprMark(e), byName); ok {
		// A fallible Go call returned where `func() <basic>` is expected is
		// GALA-E0049, as in a lambda's body (#1555). Only a predeclared basic
		// result: checkGoResultAgainst compares names, which an alias of the
		// very Try (`type R Try[int]`) defeats. A Try thunk takes a Go call
		// that can fail whose value fits (see tryThunkTakes); one whose
		// value does not is checked against the result an alias names,
		// whatever it is.
		ft, _ := expectedType.(transpiler.FuncType)
		thunkCall := s.tryThunk && t.goResultFails(expr) != nil
		if len(ft.Results) == 1 && (isPredeclaredValueType(ft.Results[0]) || thunkCall) && !(s.tryThunk && t.tryThunkTakes(expr, ft.Results[0])) {
			if err := t.checkGoResultAgainst(expr, t.followAliasChain(ft.Results[0]), e.at()); err != nil {
				return nil, err
			}
		}
		if t.inoutTypesSeen {
			if err := t.checkInoutThunk(expr, s.tryThunk, e.at()); err != nil {
				return nil, err
			}
		}
		// A constant the thunk returns as a concrete result it cannot hold
		// (`300` for `func() int8`, B bound by another argument) is
		// GALA-E0091, as it is passed by value. Checked here, where the
		// result is known: such a thunk is no constThunkArg, which
		// checkGenericFuncConstArgs and a generic method's call read
		// once their type arguments are bound.
		if thunk, ok := thunkFuncType(expectedType); ok && t.isUntypedConstArg(expr) && t.certainType(thunk.Results[0]) {
			if err := t.checkConstSlot(expr, t.followAliasChain(thunk.Results[0]), e.at()); err != nil {
				return nil, err
			}
		}
		expr = wrapped
	}

	return expr, nil
}

// isPredeclaredValueType reports whether typ is one of Go's predeclared
// basic types, `any` and `error` aside: a type whose name is its identity.
func isPredeclaredValueType(typ transpiler.Type) bool {
	b, ok := typ.(transpiler.BasicType)
	return ok && transpiler.IsPrimitiveType(b.Name) && b.Name != "any" && b.Name != "error"
}

// declaredThunkResults are the results of declared, a free function's
// parameter type, when it is a thunk (`GThunk[T]`, an alias of `func() T`),
// as the type the call's value fills may bind them: `T` is `Lazy[U]` where
// `force[T](l Lazy[T]) T` fills a `Lazy[U]`. A call filling a by-name slot
// (`Try(force(l))`) may fill either that thunk or its result, so both are
// read. None when it is no such thunk, or the call's slot is unknown or
// binds nothing in the result.
func (t *galaASTTransformer) declaredThunkResults(declared transpiler.Type, callCtx functionCallContext) []transpiler.Type {
	fm := callCtx.funcMeta
	if transpiler.ContainsUnusable(callCtx.slotType) || transpiler.IsUnusable(fm.ReturnType) || len(fm.TypeParams) == 0 {
		return nil
	}
	result, ok := t.thunkResult(declared)
	if !ok {
		return nil
	}
	var results []transpiler.Type
	for _, fill := range t.slotFills(callCtx.slotType, callCtx.slotByName) {
		bound := map[string]transpiler.Type{}
		if t.unifyTypes(fm.ReturnType, fill, fm.TypeParams, bound) && len(bound) > 0 {
			results = append(results, t.substituteTranspilerTypeParams(result, bound))
		}
	}
	return results
}

// sameFuncOrType reports whether a and b are the same type as spelled, or
// name the same function type through aliases (`GThunk[U]` and `func() U`).
func (t *galaASTTransformer) sameFuncOrType(a, b transpiler.Type) bool {
	if a.String() == b.String() {
		return true
	}
	fa, fb := t.resolveTranspilerTypeAsFuncType(a), t.resolveTranspilerTypeAsFuncType(b)
	return fa != nil && fb != nil && fa.String() == fb.String()
}

// ofDeclaredFuncType reports whether expr's type is the named function type
// s.declared, a free function's parameter type as the callee writes it
// (`GThunk[T]`, an alias of `func() T`), where slotType's result still names
// a type parameter, and the slot the call itself fills is unknown (s.callSlot unusable:
// an unannotated val, an interpolation) or binds that result
// (s.declaredResults) to types other than expr's: expr is then a function
// value passed as itself, as a value of a concrete instance of the type is
// (`pass[T](f GThunk[T]) T = run(f)`, `val r = rec(n - 1, f)`). A value
// whose type is the thunk's result as the call's slot binds it (a `Lazy[U]`
// where `force(l)` fills a `Lazy[U]`) is a by-name value, lifted as ever, as
// is one where a known slot binds nothing in the result (an outer call's
// unbound type parameter). Once the slot is `func() T`, its result
// naming a type parameter leaves wrapExprAsThunkIfNeeded undecided between
// the two.
func (t *galaASTTransformer) ofDeclaredFuncType(expr ast.Expr, s slot, slotType transpiler.Type) bool {
	switch s.declared.(type) {
	case transpiler.NamedType, transpiler.GenericType:
	default:
		return false
	}
	// A slot that is known but binds nothing in the thunk's result (one of
	// an outer call's unbound type parameters) leaves the value as on master.
	// Checked before expr's type is looked up, which records a type it cannot
	// resolve.
	if len(s.declaredResults) == 0 && !transpiler.IsUnusable(s.callSlot) {
		return false
	}
	ft, ok := slotType.(transpiler.FuncType)
	if !ok || len(ft.Results) != 1 {
		return false
	}
	result := ft.Results[0]
	if transpiler.IsUnusable(result) || !t.hasTypeParams(result) {
		return false
	}
	typ := t.getExprTypeName(expr)
	if transpiler.IsUnusable(typ) || typ.BaseName() != s.declared.BaseName() {
		return false
	}
	if slices.ContainsFunc(s.declaredResults, func(r transpiler.Type) bool { return t.sameFuncOrType(typ, r) }) {
		return false
	}
	return !t.sameFuncOrType(typ, result)
}

// rebindByNameArgTypeParams rebinds, in subst, a type parameter T that an
// argument of the parameter's own named function type bound (`f GThunk[T]`
// with f a `GThunk[int]` binds T to int) to that argument's type, when the
// slot the call fills takes the call's value only so: read as the function
// (T its result) the call's result does not fill the slot, read as a by-name
// value of T (T its own type) it does. `run(f)` filling a
// `Try[GThunk[int]]`'s thunk runs f's value inside it, run's T a
// `GThunk[int]`, as the generic `Try[GThunk[U]]` does; the call's other
// arguments and defaults then see that T too, and so does a result or val
// of the thunk type itself (`func k(f GThunk[int]) GThunk[int] = run(f)`):
// slotByName says whether the slot is an argument's, which alone takes the
// call's value by name (slotFills). A T the call writes, or one another
// argument than a lambda types too (`pair(g, 1)`), keeps its binding. It
// returns the type parameters it rebinds.
func (t *galaASTTransformer) rebindByNameArgTypeParams(funcMeta *transpiler.FunctionMetadata, args []callArg, explicit typeSubstMap, slotType transpiler.Type, slotByName bool, subst typeSubstMap) []string {
	if len(subst) == 0 || transpiler.ContainsUnusable(slotType) || transpiler.IsUnusable(funcMeta.ReturnType) {
		return nil
	}
	var fills []transpiler.Type
	var rebound []string
	for _, a := range args {
		pi := paramIndex(a.slot, funcMeta.ParamTypes, funcMeta.Variadic)
		if pi < 0 || a.spread || a.lambda.ok() {
			continue
		}
		declared := funcMeta.ParamTypes[pi]
		switch declared.(type) {
		case transpiler.NamedType, transpiler.GenericType:
		default:
			continue
		}
		result, ok := t.thunkResult(declared)
		if !ok {
			continue
		}
		tp := result.String()
		bound, isBound := subst[tp]
		if _, written := explicit[tp]; written || !isBound || !slices.Contains(funcMeta.TypeParams, tp) {
			continue
		}
		others := slices.ContainsFunc(args, func(b callArg) bool {
			pj := paramIndex(b.slot, funcMeta.ParamTypes, funcMeta.Variadic)
			return b.slot != a.slot && pj >= 0 && !b.lambda.ok() && typeMentionsTypeParam(funcMeta.ParamTypes[pj], []string{tp})
		})
		if others {
			continue
		}
		typ := t.trialArgType(a.expr)
		if transpiler.IsUnusable(typ) || typ.BaseName() != declared.BaseName() {
			continue
		}
		if value, ok := t.thunkResult(typ); !ok || !t.sameFuncOrType(value, bound) {
			continue
		}
		if fills == nil {
			fills = t.slotFills(slotType, slotByName)
		}
		fits := func(x transpiler.Type) bool {
			with := maps.Clone(subst)
			with[tp] = x
			result := t.substituteTranspilerTypeParams(funcMeta.ReturnType, with)
			return slices.ContainsFunc(fills, func(fill transpiler.Type) bool { return t.sameFuncOrType(result, fill) })
		}
		if !fits(bound) && fits(typ) {
			subst[tp] = typ
			rebound = append(rebound, tp)
		}
	}
	return rebound
}

// trialArgType is the type e lowers to, lowered as a trial (see trial).
func (t *galaASTTransformer) trialArgType(e exprSrc) transpiler.Type {
	var typ transpiler.Type
	t.trial(func() {
		if expr, err := t.lowerExpr(e); err == nil {
			typ = t.getExprTypeNameManual(expr)
		}
	})
	return typ
}

// thunkResult is the one result of typ, a function type with no parameters
// and one result, as written or through a name (`GThunk[T]`).
func (t *galaASTTransformer) thunkResult(typ transpiler.Type) (transpiler.Type, bool) {
	ft := t.resolveTranspilerTypeAsFuncType(typ)
	if ft == nil || len(ft.Params) != 0 || len(ft.Results) != 1 {
		return nil, false
	}
	return ft.Results[0], true
}

// slotFills is what a call filling slotType gives: slotType itself, or, a
// call passed by name, the result of the thunk slotType is. Only an
// argument's slot (byName) takes a value by name: a result or a val of a
// thunk type takes the function alone (`func k(f GThunk[int]) GThunk[int] =
// run(f)`, #1760).
func (t *galaASTTransformer) slotFills(slotType transpiler.Type, byName bool) []transpiler.Type {
	if result, ok := t.thunkResult(slotType); ok && byName {
		return []transpiler.Type{slotType, result}
	}
	return []transpiler.Type{slotType}
}

// wrapExprAsThunkIfNeeded implements by-name / thunk sugar. When the call-site
// expected parameter type is a zero-arg function type (`func() T`, or void
// `func()`) and `expr` is a plain expression rather than a function value, it
// lifts `expr` into `func() T { return expr }` (or `func() { expr }` for void).
// This lets
//
//	val f = Future(doSomething())
//
// mean the same as `Future(() => doSomething())`.
//
// The lift only gives a meaning to what Go rejects: passing a bare `T` where a
// `func() T` is expected is otherwise a compile error, and a function value of
// the slot's function type is passed through untouched
// (returns ok=false) so an existing thunk is never double-wrapped — a value of
// a named function type where its function type is the slot's (see
// passesNamedFunctionAsThunk). Returns ok=false — leaving `expr` unchanged — when
// the sugar does not apply, including when the thunk's result type cannot be
// determined (so the normal type error surfaces instead of masking it).
//
// tryThunk marks the thunk of Try(...): a call there runs with its error
// turned into the panic Try catches (see tryThunkValue). The one function
// value that is wrapped is Try(f) with f returning only an `error`, which
// means Try(() => f()) (see errorFuncThunk).
//
// mark, the line marker of the expression (nil for none), leads the thunk's
// body; a thunk returning Go's several results takes it where returnGoResults
// places it, right above the statement holding the value. goResults followed
// the value as a by-name Go-results argument (see byNameGoResults).
func (t *galaASTTransformer) wrapExprAsThunkIfNeeded(expr ast.Expr, expectedType transpiler.Type, tryThunk, enclosing bool, mark ast.Stmt, goResults *goResultsBody) (ast.Expr, bool) {
	if expr == nil || expectedType == nil || expectedType.IsNil() {
		return expr, false
	}
	// The expected type must be a zero-arg function type.
	ft, ok := expectedType.(transpiler.FuncType)
	if !ok || len(ft.Params) != 0 {
		return expr, false
	}

	// A `nil` that the thunk could not hold is the function itself: `func()`
	// cannot evaluate it as a statement, and `func() T` cannot return it
	// when T is known to hold no nil (nilCannotBe: a scalar, a fixed array,
	// a GALA struct or sealed type, a Go struct, or a Go type declared over
	// one) (#1448, #1466). Any other T keeps the thunk returning nil, as
	// before. A parenthesized `(nil)` is the same nil.
	if bare := ast.Unparen(expr); isNilIdent(bare) {
		if len(ft.Results) == 0 || t.nilCannotBe(ft.Results[0]) {
			t.typeNilAs(bare, expectedType)
			return expr, false
		}
		// A concrete result other than a function type: typing the nil as it
		// changes no decision below (a function-typed nil would read as a
		// function value, a type-parameter one as an inferable result).
		if r := ft.Results; len(r) == 1 && !t.hasTypeParams(r[0]) && !t.mentionsUnboundTypeParam(r[0]) &&
			t.resolveTranspilerTypeAsFuncType(r[0]) == nil {
			t.typeNilAs(bare, r[0])
		}
	}

	// Already a function value: pass through untouched, handing an existing
	// thunk (a `func() T` value or a method/eta reference) directly to the
	// parameter — except Try(f) over a function returning only an error.
	exprType := t.getExprTypeName(expr)
	// Try(f) with f returning only an `error` means Try(() => f()): the error
	// is the Failure, as it is for the call (see tryThunkValue).
	if tryThunk {
		if thunk, ok := t.errorFuncThunk(expr, exprType); ok {
			return withLead(thunk, mark), true
		}
	}
	// A function value of a function type as written is passed as itself; one
	// of a named function type (`type Getter func() int`) is passed as itself
	// or wrapped as the thunk's value (see passesNamedFunctionAsThunk).
	if _, isFunc := exprType.(transpiler.FuncType); isFunc {
		return expr, false
	}
	if fn := t.resolveTranspilerTypeAsFuncType(exprType); fn != nil && t.passesNamedFunctionAsThunk(*fn, ft, enclosing) {
		return expr, false
	}

	// Several results: the expression is their one GALA value, spread over
	// them as a lambda's is (see spreadLambdaGoResults). A `nil` the slot
	// left untyped (an open one) is the function itself: no Try or Tuple is.
	if len(ft.Results) > 1 && isNilIdent(ast.Unparen(expr)) {
		return expr, false
	}

	// A result naming one of this package's types that a type parameter in
	// scope hides (`func() *T` read inside `f[T any]`) is one the thunk
	// would have to write, which Go cannot do here (#1785).
	t.rejectHiddenOwnTypes(ft.Results...)

	if len(ft.Results) > 1 {
		return t.goResultsThunk(expr, exprType, ft.Results, mark, goResults)
	}

	// Void thunk: `func()` expecting no result. The body is the expression as a
	// statement, matching the void expression-lambda form `() => expr`.
	if len(ft.Results) == 0 {
		return withLead(&ast.FuncLit{
			Type: &ast.FuncType{Params: &ast.FieldList{}},
			Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ExprStmt{X: expr}}},
		}, mark), true
	}

	// Value thunk: `func() T`. The body mirrors the expression-lambda body
	// exactly, so the sugar is equivalent to writing `() => expr` by hand.
	resultType := ft.Results[0]
	concreteResult := !resultType.IsNil() && !transpiler.IsUnusable(resultType) && !t.hasTypeParams(resultType) && !t.mentionsUnboundTypeParam(resultType)

	// Try's thunk: a Go call returning `(T, error)` (or `(A, B, error)`, …, or
	// only `error`) runs with its error turned into the panic Try catches, so
	// `Try(strconv.Atoi(s))` is a Try[int] — the same as `Try(() =>
	// strconv.Atoi(s))` — not a Try of the Try the call converts to.
	// A fallible Go call whose value is not the thunk's result is no such
	// thunk: it is lifted as it is (an alias of its very Try), or reported.
	// An if or match of such calls is one too, where its value fits.
	runs := !concreteResult || t.goResultFails(expr) == nil || t.tryThunkTakes(expr, resultType)
	if branches, _, _ := t.goCallBranches(expr); branches != nil {
		_, givesTry := transpiler.TryElem(t.followAliasChain(resultType))
		runs = !givesTry && (!concreteResult || t.branchesRun(expr, resultType))
	} else if concreteResult && t.takesError(resultType) && !isErrorType(resultType) && t.isErrorOnlyCall(expr) {
		runs = false
	}
	if tryThunk && runs {
		if thunkBody, thunkType, ok := t.tryThunkValue(ast.Unparen(expr)); ok {
			retTypeExpr := thunkType
			if concreteResult {
				retTypeExpr = t.typeToExpr(resultType)
			}
			return withLead(thunkLit(thunkBody, retTypeExpr), mark), true
		}
	}

	// Plain single-expression thunk. Determine T — prefer the concrete expected
	// result type, otherwise fall back to the argument expression's own inferred
	// type so a still-unresolved type parameter (e.g. Future's T) is bound
	// downstream from the thunk's declared result. The expression's type may
	// name a type parameter of the enclosing declaration (`x` of type T in
	// `func g[T any](x T)`), which the generated Go names too, but never a
	// placeholder some callee left unbound, bare or package-qualified
	// (namesOnlyEnclosingTypeParams). Bail out when neither yields a usable
	// type.
	var retTypeExpr ast.Expr
	if concreteResult {
		retTypeExpr = t.typeToExpr(resultType)
	} else if !exprType.IsNil() && !transpiler.IsUnusable(exprType) && t.namesOnlyEnclosingTypeParams(exprType) {
		retTypeExpr = t.typeToExpr(exprType)
	}
	if retTypeExpr == nil {
		return expr, false
	}

	lit := thunkLit(&ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{expr}}}}, retTypeExpr)
	if !concreteResult && t.isUntypedConstArg(expr) {
		// An untyped constant's result is the constant's default type only
		// until the call's type arguments are known (constThunkArg).
		if t.constThunks == nil {
			t.constThunks = make(map[*ast.FuncLit]ast.Expr)
		}
		t.constThunks[lit] = expr
	}
	return withLead(lit, mark), true
}

// nilCannotBe reports whether typ is known to be a type no `nil` can have: a
// scalar (a predeclared number, complex number, string or bool, or a Go or
// opaque type over one), a fixed-length array, a GALA struct or sealed type,
// or a Go struct type, generic ones with any type arguments included
// (`Option[T]`), or a Go defined type or alias over one of these. An instance
// of a generic Go alias is also the type its target names with the
// instance's type arguments (`Id[int]` of `type Id[T any] = T`). Anything
// else, including a Go type whose type information is missing, may hold nil.
func (t *galaASTTransformer) nilCannotBe(typ transpiler.Type) bool {
	if typ.IsNil() || transpiler.IsUnusable(typ) || typ.IsAny() {
		return false
	}
	base := t.followAliasChain(typ)
	g, generic := base.(transpiler.GenericType)
	if generic {
		// Its type arguments decide nothing, except for a generic Go alias
		// instance, whose target they fill in (below).
		base = g.Base
	}
	// A type parameter may be instantiated with a type nil can be.
	if t.hasTypeParams(base) || t.mentionsUnboundTypeParam(base) {
		return false
	}
	// A Go alias is the type it names, as Go spells it (`type P = *time.Time`
	// a pointer, `type Key = [32]byte` the array with its length;
	// goAliasTarget), rather than its own record's kind. A generic one's
	// target may name its type parameters (`type Id[T any] = T`): the
	// instance's type arguments fill them in (genericGoAliasTarget). Its
	// record still settles what the target does not (a target of a package
	// without type info), as before.
	if !generic {
		if target, isAlias := t.goAliasTarget(base); isAlias {
			return target != nil && t.nilCannotBe(target)
		}
	} else if target := t.genericGoAliasTarget(g); target != nil && t.nilCannotBe(target) {
		return true
	}
	end, kind, via := t.resolveScalar(base)
	if kind != scalarNone || via != nil {
		return true // an opaque type is declared over a scalar (checkOpaqueUnderlying)
	}
	// What a Go defined type is declared over, which resolveScalar does not
	// count as a scalar: a fixed-length array (`type ID [16]byte`, as
	// uuid.UUID is) or a complex number.
	switch e := end.(type) {
	case transpiler.ArrayType:
		return e.Fixed
	case transpiler.BasicType:
		if isConstantNumericType(e.Name) {
			return true
		}
	}
	var nt transpiler.NamedType
	switch b := base.(type) {
	case transpiler.StructType: // a Go signature's `struct{}`
		return true
	case transpiler.NamedType:
		nt = b
	case transpiler.BasicType: // a local type by its bare name
		nt = transpiler.NamedType{Name: b.Name}
	default:
		return false
	}
	// A Go type of this or another package: its kind is known from Go.
	if _, data := t.goTypeDataFor(nt); data != nil && data.Kind != transpiler.GoKindMethodsOnly {
		return data.Kind == "struct"
	}
	if t.isGoTyped(nt) {
		return false
	}
	// A GALA struct or sealed type: declared in GALA source (DefinedIn, a
	// shorthand `struct Empty()`), or with fields. A placeholder for a
	// receiver type a .go file of the package declares (a Go `type Names
	// []string`) has none of these.
	meta := t.getTypeMeta(nt.BaseName())
	return meta != nil && !meta.IsInterface &&
		(meta.IsSealed || meta.IsShorthand || meta.DefinedIn != "" || len(meta.FieldNames) > 0)
}

// genericGoAliasTarget is the type g, an instance of a generic Go alias
// (`Id[int]` of `type Id[T any] = T`), names: the target the alias table
// records with g's type arguments for the alias's type parameters. nil when
// g is no such instance or the target is not recorded.
func (t *galaASTTransformer) genericGoAliasTarget(g transpiler.GenericType) transpiler.Type {
	key, data := t.goTypeDataFor(g.Base)
	if data == nil || data.Kind != "alias" || len(data.TypeParams) != len(g.Params) {
		return nil
	}
	target := t.goTypeInfo.ResolveTypeAlias(key)
	if target == nil || target.IsNil() {
		return nil
	}
	args := make(map[string]transpiler.Type, len(g.Params))
	for i, name := range data.TypeParams {
		args[name] = g.Params[i]
	}
	return t.substituteGoTypeParams(target, args)
}

// goAliasTarget is the type typ, a Go alias (`type Stamp = time.Time`),
// names, through further aliases, as Go type info records it; isAlias is
// false when typ is no Go alias. An alias over an array is the array, with
// its length, rather than a named array it may name (`type IDAlias = ID`).
// target is nil when the alias's target is not recorded, or the chain refers
// back to itself.
func (t *galaASTTransformer) goAliasTarget(typ transpiler.Type) (target transpiler.Type, isAlias bool) {
	for hop := 0; hop < 16; hop++ {
		var key string
		var data *transpiler.GoTypeData
		switch typ.(type) {
		case transpiler.NamedType, transpiler.BasicType: // a pointer's lookup would find what it points to
			key, data = t.goTypeDataFor(typ)
		}
		if data == nil || data.Kind != "alias" {
			if hop == 0 {
				return nil, false
			}
			return typ, true
		}
		// An alias over an array is recorded with its length, also when
		// the alias table cannot spell it exactly (`[4]os.FileMode`).
		if arr, isArr := data.Underlying.(transpiler.ArrayType); isArr && arr.Fixed {
			return arr, true
		}
		if typ = t.goTypeInfo.ResolveTypeAlias(key); typ == nil || typ.IsNil() {
			return nil, true
		}
	}
	return nil, true
}

// constThunkArg is the by-name thunk expr is, of an untyped constant whose
// result type a type parameter left open when it was lowered (`lazy(5)` for
// `lazy[U any](d func() U)`), or nil. Such an argument binds its type
// parameter as the bare constant does in a `U` parameter: the slot the call
// fills fixes it over the constant's default type (fixConstThunks).
func (t *galaASTTransformer) constThunkArg(expr ast.Expr) *ast.FuncLit {
	if lit, ok := expr.(*ast.FuncLit); ok && t.constThunks[lit] != nil {
		return lit
	}
	return nil
}

// thunkFuncType is param, the type of a parameter a by-name thunk fills,
// as the `func() R` it is; a Sendable[func() R] parameter takes the thunk
// itself. ok is false for any other type.
func thunkFuncType(param transpiler.Type) (ft transpiler.FuncType, ok bool) {
	unwrapped, _ := transpiler.UnwrapSendable(param)
	ft, ok = unwrapped.(transpiler.FuncType)
	return ft, ok && len(ft.Params) == 0 && len(ft.Results) == 1
}

// renameTypeParamsApart renames each of typeParams, a callee's type
// parameters, to a fresh placeholder (calleeTypeParamPrefix), so a type
// argument spelled like one of them (an enclosing `U` a receiver spells) is
// not taken for it: rename maps each to its placeholder, bound each
// placeholder whose type parameter typeSubst binds to that binding, and
// unbound lists the others.
func renameTypeParamsApart(typeParams []string, typeSubst typeSubstMap) (rename, bound typeSubstMap, unbound []string) {
	rename = make(typeSubstMap, len(typeParams))
	bound = make(typeSubstMap)
	for i, tp := range typeParams {
		fresh := calleeTypeParamPrefix + itoaInt(i)
		rename[tp] = transpiler.NamedType{Name: fresh}
		if typ, isBound := typeSubst[tp]; isBound {
			bound[fresh] = typ
		} else {
			unbound = append(unbound, fresh)
		}
	}
	return rename, bound, unbound
}

// isWeakConstArg reports whether expr, a lowered argument, binds the type
// parameters it fills only as an untyped constant does: it is one
// (isUntypedConstArg), or a by-name thunk of one (constThunkArg). It is what
// decides whether the slot's type arguments are spelled over the constant's
// default (and a generic method's binding from it);
// places that look at the constant itself (the order constants are unified
// in) keep isUntypedConstArg.
func (t *galaASTTransformer) isWeakConstArg(expr ast.Expr) bool {
	return t.isUntypedConstArg(expr) || t.constThunkArg(expr) != nil
}

// fixConstThunks gives each by-name thunk of an untyped constant among args
// (constThunkArg) the result type its parameter has once the type arguments
// resolved, for the callee's typeParams, are known: `func() int64 { return 5 }`
// for `func() U`, U int64. paramType is the type of the parameter argument i
// fills, nil when none. A parameter naming one of typeParams that resolved
// leaves out is skipped: the name may be the caller's own. So is an `any`
// result, which may stand for a type argument nothing determines.
func (t *galaASTTransformer) fixConstThunks(args []ast.Expr, typeParams []string, paramType func(i int) transpiler.Type, resolved map[string]transpiler.Type) {
	if len(t.constThunks) == 0 {
		return
	}
	for i, arg := range args {
		lit := t.constThunkArg(arg)
		if lit == nil {
			continue
		}
		pt := paramType(i)
		if pt == nil {
			continue
		}
		named := map[string]bool{}
		t.collectReferencedParams(pt, typeParams, named)
		unresolved := false
		for tp := range named {
			if typ, ok := resolved[tp]; !ok || transpiler.IsUnusable(typ) {
				unresolved = true
			}
		}
		if unresolved {
			continue
		}
		ft, ok := thunkFuncType(t.substituteInType(pt, resolved))
		if !ok {
			continue
		}
		// A type parameter in scope here (the caller's, spelled from the
		// slot) can be named; one nothing binds cannot.
		res := ft.Results[0]
		if transpiler.IsUnusableOrAny(res) || t.mentionsUnboundTypeParam(res) {
			continue
		}
		lit.Type.Results.List[0].Type = t.typeToExpr(res)
		t.exprTypeCache[lit] = ft
	}
}

// fixesTryThunkToError reports whether binding the type parameters of the
// companion Apply meta to subst makes its sole parameter a Try thunk
// returning `error` (see isTryThunkShape).
func (t *galaASTTransformer) fixesTryThunkToError(meta *transpiler.MethodMetadata, subst typeSubstMap) bool {
	if len(meta.ParamTypes) != 1 || !isTryThunkShape(meta.ParamTypes, meta.ReturnType, 0) {
		return false
	}
	return thunkReturnsError(t.substituteTranspilerTypeParams(meta.ParamTypes[0], subst))
}

// checkSlotTryError reports thunk, the lowered thunk of a Try(...) whose slot
// is a Try[error] with no type argument written, when it was lowered as a
// call whose error is the Failure, a thunk returning Void: a non-nil error
// from `f` in Try(f), Try(f()) or Try(() => f()) is the Failure (see
// tryThunkValue, errorFuncThunk), so the Try is a Try[Void], and taking it as
// the Try[error] the slot wants would turn every error into a Success. Only
// a written Try[error](...) keeps such an error as the value; a thunk with
// no such call (`Try(() => MyErr("x"))`) is the slot's.
func (t *galaASTTransformer) checkSlotTryError(thunk ast.Expr, at srcNode) error {
	if !t.returnsVoid(thunk) && !t.isNamedErrorFunc(thunk) {
		return nil
	}
	return semanticErrorAtStart(at, "this Try(...) is a Try[Void], not the Try[error] expected here: "+
		"a non-nil error from its call is its Failure. Write Try[error](...) to keep the error as the Success value, "+
		"or expect a Try[Void]")
}

// returnsVoid reports whether thunk, a lowered Try thunk, gives Void: its
// type's result is Void (a function value or a call wrapped as a thunk), or,
// for a lambda typed by its slot, its body returns Void (tryThunkValue).
func (t *galaASTTransformer) returnsVoid(thunk ast.Expr) bool {
	if ft := t.resolveTranspilerTypeAsFuncType(t.getExprTypeName(thunk)); ft != nil && len(ft.Results) == 1 {
		if named, ok := ft.Results[0].(transpiler.NamedType); ok && named.Name == "Void" && (named.Package == registry.StdPackageName || named.Package == "") {
			return true
		}
	}
	lit, ok := ast.Unparen(thunk).(*ast.FuncLit)
	if !ok {
		return false
	}
	found := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.ReturnStmt:
			for _, r := range n.Results {
				found = found || isVoidLit(r)
			}
		}
		return !found
	})
	return found
}

// isNamedErrorFunc reports whether thunk is a value of a named function type
// over `func() error` (`type EF func() error`), passed as the thunk itself
// (passesNamedFunctionAsThunk): its call's error is the Failure as an
// unnamed one's is (errorFuncThunk), so it is no Try[error] thunk either.
func (t *galaASTTransformer) isNamedErrorFunc(thunk ast.Expr) bool {
	if _, lambda := ast.Unparen(thunk).(*ast.FuncLit); lambda {
		return false
	}
	typ := t.getExprTypeName(thunk)
	if _, unnamed := typ.(transpiler.FuncType); unnamed {
		return false
	}
	ft := t.resolveTranspilerTypeAsFuncType(typ)
	return ft != nil && len(ft.Params) == 0 && len(ft.Results) == 1 && isErrorType(ft.Results[0])
}

// isVoidLit reports whether e, a returned value, is Void as a Try thunk's
// lowering gives it: the literal Void{}, or an IIFE returning Void
// (tryThunkIIFE, errorBranches).
func isVoidLit(e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return isVoidTypeExpr(e.Type)
	case *ast.CallExpr:
		lit, ok := e.Fun.(*ast.FuncLit)
		return ok && len(e.Args) == 0 && lit.Type.Results != nil && len(lit.Type.Results.List) == 1 && isVoidTypeExpr(lit.Type.Results.List[0].Type)
	}
	return false
}

// isVoidTypeExpr reports whether e names Void (stdIdent), as std itself or
// another package names it.
func isVoidTypeExpr(e ast.Expr) bool {
	switch typ := e.(type) {
	case *ast.Ident:
		return typ.Name == "Void"
	case *ast.SelectorExpr:
		x, ok := typ.X.(*ast.Ident)
		return ok && x.Name == registry.StdPackageName && typ.Sel.Name == "Void"
	}
	return false
}

// passesNamedFunctionAsThunk reports whether a value of a named function type
// (`type Getter func() int`) whose function type is fn fills the
// zero-argument function slot ft as itself rather than as the value of a
// thunk wrapping it.
//
// It is the function itself, as a value of a function type as written is,
// where the slot has several results (no Try or Tuple is a function) and
// where fn is known to be the slot's function type: a Getter for a
// `func() int`, an Action (`type Action func()`) for a `func()` however it is
// reached — a variable, a field, a call, a conversion. It is the thunk's
// value where the slot's function type is another: a Getter for a
// `func() Getter`, or for a `func() T` whose result names a type parameter
// the callee has not inferred yet (`Try(g)` is a `Try[Getter]`). A result
// naming only the enclosing declaration's type parameters, as enclosing
// says (see slot.enclosingTypeParams), is known: a GThunk[U] is the
// `func() U` a `Try[U]` takes.
func (t *galaASTTransformer) passesNamedFunctionAsThunk(fn, ft transpiler.FuncType, enclosing bool) bool {
	if len(ft.Results) > 1 {
		return true
	}
	// A callee's uninferred type parameter and the enclosing declaration's
	// can share a name (T), so neither check alone tells them apart: a result
	// naming any type parameter is left undecided, unless the slot says they
	// are all the enclosing declaration's.
	if len(ft.Results) == 1 && (t.mentionsUnboundTypeParam(ft.Results[0]) || !enclosing && t.hasTypeParams(ft.Results[0])) {
		return false
	}
	same, known := t.identicalTypes(fn, ft)
	return same && known
}

// liftToImmutableForArg wraps `expr` with `std.NewImmutable[T](expr)` when
// the call-site expected param type is `Immutable[T]` and `expr` is a bare
// `T` value (its inferred type does not already satisfy the Immutable
// shape). Returns `expr` unchanged when no wrap is needed — including:
//   - the expression already has type `Immutable[…]`,
//   - `expr` is the `nil` literal (Immutable[T] has no nil shape — let the
//     existing Some/None / Option diagnostics fire instead),
//   - the inner type `T` can't be resolved (let the Go compiler surface a
//     real mismatch rather than masking it).
func (t *galaASTTransformer) liftToImmutableForArg(expr ast.Expr, expectedType transpiler.Type) ast.Expr {
	if expr == nil {
		return expr
	}
	// Skip nil literal — wrapping nil in NewImmutable is never desirable.
	if id, ok := expr.(*ast.Ident); ok && id.Name == "nil" {
		return expr
	}
	// If the expression is already Immutable[…], no wrap is needed.
	exprType := t.getExprTypeName(expr)
	if exprType != nil && !exprType.IsNil() && t.isImmutableType(exprType) {
		return expr
	}
	// Resolve the inner type T from Immutable[T].
	gen, ok := expectedType.(transpiler.GenericType)
	if !ok || len(gen.Params) != 1 {
		return expr
	}
	inner := gen.Params[0]
	if transpiler.IsUnusable(inner) {
		return expr
	}
	innerExpr := t.typeToExpr(inner)
	if innerExpr == nil {
		return expr
	}
	return &ast.CallExpr{
		Fun: &ast.IndexExpr{
			X:     t.stdIdent("NewImmutable"),
			Index: innerExpr,
		},
		Args: []ast.Expr{expr},
	}
}

func (t *galaASTTransformer) inferTypeArgsFromApply(
	typeMeta *transpiler.TypeMetadata,
	methodMeta *transpiler.MethodMetadata,
	args []ast.Expr,
) []transpiler.Type {
	if len(typeMeta.TypeParams) == 0 || len(methodMeta.ParamTypes) == 0 || len(args) == 0 {
		return nil
	}

	result := make([]transpiler.Type, len(typeMeta.TypeParams))

	// Build a map from type parameter name to its index
	typeParamIndex := make(map[string]int)
	for i, tp := range typeMeta.TypeParams {
		typeParamIndex[tp] = i
	}

	// For each Apply method parameter, check if it corresponds to a type parameter
	for i, paramType := range methodMeta.ParamTypes {
		if i >= len(args) {
			break
		}

		// Check if this parameter type is one of the type parameters
		// ParamTypes may be package-qualified (e.g., "std.T") so we need to check both
		paramBaseName := paramType.BaseName()
		// Strip package prefix if present (e.g., "std.T" -> "T")
		if idx := strings.LastIndex(paramBaseName, "."); idx != -1 {
			paramBaseName = paramBaseName[idx+1:]
		}
		if idx, ok := typeParamIndex[paramBaseName]; ok {
			// Get the argument's actual type
			argType := t.getExprTypeName(args[i])
			if !argType.IsNil() {
				result[idx] = argType
			}
		}
	}

	// Check if all type parameters were inferred with concrete types
	for _, tp := range result {
		if transpiler.IsUnusable(tp) {
			return nil // Could not infer all type parameters
		}
		// Make sure we didn't infer a type parameter (like T) instead of a concrete type
		if t.hasTypeParams(tp) {
			return nil // Inferred type still contains type parameters
		}
	}

	return result
}

func (t *galaASTTransformer) isGenericMethodName(typeName, methodName string) bool {
	if typeName == "" {
		return false
	}
	return t.genericMethods[typeName] != nil && t.genericMethods[typeName][methodName]
}

// isGenericMethodWithImports checks if a method is generic, searching through all possible package lookups
func (t *galaASTTransformer) isGenericMethodWithImports(lookupBaseName, recvPkg, methodName string) bool {
	// First try the simple name
	if t.isGenericMethodName(lookupBaseName, methodName) {
		return true
	}
	// Try package-qualified name if receiver package is known
	if recvPkg != "" {
		if t.isGenericMethodName(recvPkg+"."+lookupBaseName, methodName) {
			return true
		}
	}
	// Search through all imported packages (dot and non-dot)
	for _, entry := range t.importManager.All() {
		if t.isGenericMethodName(entry.PkgName+"."+lookupBaseName, methodName) {
			return true
		}
	}
	// Fallback: check typeMetas for methods with type parameters
	// This handles cases where genericMethods map wasn't fully populated
	if t.isMethodGenericViaTypeMeta(lookupBaseName, methodName) {
		return true
	}
	if recvPkg != "" {
		if t.isMethodGenericViaTypeMeta(recvPkg+"."+lookupBaseName, methodName) {
			return true
		}
	}
	for _, entry := range t.importManager.All() {
		if entry.IsDot {
			if t.isMethodGenericViaTypeMeta(entry.PkgName+"."+lookupBaseName, methodName) {
				return true
			}
		}
	}
	return false
}

// isMethodGenericViaTypeMeta reports whether the method is a function in Go:
// it has type parameters, or the analyzer recorded it as lowered to avoid an
// instantiation cycle (MethodMetadata.IsGeneric).
func (t *galaASTTransformer) isMethodGenericViaTypeMeta(typeName, methodName string) bool {
	if typeMeta := t.getTypeMeta(typeName); typeMeta != nil {
		if methodMeta, ok := typeMeta.Methods[methodName]; ok {
			return len(methodMeta.TypeParams) > 0 || methodMeta.IsGeneric
		}
	}
	return false
}

// extractFuncName extracts the base function name from a call expression's Fun node.
// Handles: Ident (f), SelectorExpr (pkg.f), IndexExpr (f[T] or pkg.f[T]),
// IndexListExpr (f[T, U] or pkg.f[T, U]).
func (t *galaASTTransformer) extractFuncName(fun ast.Expr) string {
	switch f := fun.(type) {
	case *ast.Ident:
		return f.Name
	case *ast.SelectorExpr:
		// Package-qualified function call: pkg.Func
		if id, ok := f.X.(*ast.Ident); ok {
			return id.Name + "." + f.Sel.Name
		}
	case *ast.IndexExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			return id.Name
		}
		// Package-qualified generic function call: pkg.Func[T]
		if sel, ok := f.X.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				return id.Name + "." + sel.Sel.Name
			}
		}
	case *ast.IndexListExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			return id.Name
		}
		// Package-qualified generic function call: pkg.Func[T, U]
		if sel, ok := f.X.(*ast.SelectorExpr); ok {
			if id, ok := sel.X.(*ast.Ident); ok {
				return id.Name + "." + sel.Sel.Name
			}
		}
	}
	return ""
}

// extractFuncCallTypeArgs extracts explicit type argument strings from a generic
// function call expression. For New[U] returns ["U"], for Func[A, B] returns ["A", "B"].
func (t *galaASTTransformer) extractFuncCallTypeArgs(fun ast.Expr) []string {
	switch f := fun.(type) {
	case *ast.IndexExpr:
		return []string{t.exprToTypeString(f.Index)}
	case *ast.IndexListExpr:
		var args []string
		for _, idx := range f.Indices {
			args = append(args, t.exprToTypeString(idx))
		}
		return args
	}
	return nil
}

// lambdaActualFuncType extracts the FuncType from a transformed lambda argument.
// The result captures the lambda's ACTUAL inferred param and result types, which
// may differ from the expected types (e.g., a lambda declared with expected result
// `V` may actually have result `int` once its body is typed). Returns NilType when
// expr is not a function literal with a usable Type field.
//
// Used by the lambda inference refinement: after transforming each lambda arg,
// we unify its actual type against the method's declared param FuncType to
// propagate inferred type parameters to later args.
func (t *galaASTTransformer) lambdaActualFuncType(expr ast.Expr) transpiler.Type {
	fnLit, ok := expr.(*ast.FuncLit)
	if !ok || fnLit.Type == nil {
		return transpiler.NilType{}
	}
	return t.astTypeToTranspilerType(fnLit.Type)
}

// inferFuncTypeSubstFromArgs pre-scans non-lambda arguments of a generic function call
// to infer type parameter substitutions. For example, in Iterate(1, (x) => x * 2),
// it infers T = int from the first argument (1), enabling the lambda param x to be typed as int.
// placeholders names the type parameters Go infers itself: filled with
// `any`, or with the slot's concrete type where an untyped lambda parameter
// is typed by one (`apply(compose(_ + 1, twice), 3)`).
// preset holds the type arguments the call writes explicitly — a leading
// part of the list, as in `Using[Res](r, (x) => …)` — which win over inference.
// fromSlot holds the type arguments the slot the call fills gives (see
// resultSlotTypeArgs): one replaces a binding only untyped constants make,
// so `HashMapOf(("a", 1))` in a `HashMap[string, float64]` slot lowers its
// tuple as a `Tuple[string, float64]`, as `ArrayOf(1)` in an `Array[int64]`
// one is an `ArrayOf[int64]`.
// weak holds the type parameters bare untyped constant arguments alone bind,
// for a lambda argument to rebind (see weakConstTypeParams).
func (t *galaASTTransformer) inferFuncTypeSubstFromArgs(funcMeta *transpiler.FunctionMetadata, args argsSrc, preset, fromSlot typeSubstMap) (subst typeSubstMap, placeholders map[string]bool, weak map[string]transpiler.Type) {
	callArgs := t.callArgs(args, funcMeta.ParamNames)
	// A placeholder lambda (`_ * 2.5`) may rebind a constant's binding too.
	hasLambda := slices.ContainsFunc(callArgs, func(a callArg) bool {
		if a.lambda.ok() {
			return true
		}
		pi := paramIndex(a.slot, funcMeta.ParamTypes, funcMeta.Variadic)
		return pi >= 0 && t.probesAsLambda(a, funcMeta.ParamTypes[pi])
	})
	var typed map[string]transpiler.Type
	if len(fromSlot) > 0 || hasLambda {
		typed = make(map[string]transpiler.Type)
	}
	// The constraints read the written type arguments and, under them, those
	// the call's slot gives (`val xs Floats = build(1, f)` binds S, and S
	// binds E, before the constant can).
	seed := preset
	if len(fromSlot) > 0 {
		seed = maps.Clone(fromSlot)
		maps.Copy(seed, preset)
	}
	inferred := t.inferTypeArgsFromNonLambdaArgs(funcMeta.TypeParams, funcMeta.ParamTypes, funcMeta.TypeParamConstraints, seed, funcMeta.Variadic, callArgs, typed)
	if hasLambda {
		weak = t.weakConstTypeParams(funcMeta, callArgs, inferred, typed, preset, fromSlot)
	}
	for tp, typ := range fromSlot {
		_, bound := inferred[tp]
		if _, byTyped := typed[tp]; bound && !byTyped {
			inferred[tp] = typ
		}
	}
	// A type parameter only a constraint mentions comes from the methods of
	// the one it constrains, written or inferred (constraint_inference.go).
	for tp, typ := range preset {
		if _, bound := inferred[tp]; !bound {
			inferred[tp] = typ
		}
	}
	t.inferFromConstraints(funcMeta.TypeParams, funcMeta.TypeParamConstraints, inferred)
	// A type parameter no argument binds but an untyped lambda parameter is
	// typed by takes the concrete type the slot gives it, not an `any` the
	// call's value could not be (`apply(compose(_ + 1, twice), 3)`,
	// `apply(lift(_ * 3), 3)`, #1561).
	slotTyped := maps.Clone(fromSlot)
	maps.DeleteFunc(slotTyped, func(tp string, typ transpiler.Type) bool {
		return t.isInterfaceType(typ) || t.mentionsUnboundTypeParam(typ) || !t.lambdaParamsMention(funcMeta, callArgs, tp)
	})
	slotGivesAll := !slices.ContainsFunc(funcMeta.TypeParams, func(tp string) bool {
		_, typed := slotTyped[tp]
		return !typed
	}) && !slices.ContainsFunc(callArgs, func(a callArg) bool {
		n := placeholdersOf(a)
		return n > 0 && !t.argOwnsPlaceholders(a, funcMeta, n)
	})
	if len(inferred) == 0 && len(preset) == 0 && !slotGivesAll {
		// No written type argument or argument determines any type
		// parameter, and the slot types not every one through a lambda
		// parameter of the call's own: a lambda over them has no type to
		// take, which is GALA-E0033 rather than an `any` guess.
		return nil, nil, nil
	}

	// Type params neither written nor bound by a non-lambda argument (e.g. `A`
	// in `body func(R) A`) become `any`, so the bound ones (`R`) still reach
	// the lambda. An `any` expected result means "infer from the body", and in
	// the emitted call Go infers the real type argument itself.
	subst = make(typeSubstMap, len(funcMeta.TypeParams))
	for _, tp := range funcMeta.TypeParams {
		if v, ok := preset[tp]; ok {
			subst[tp] = v
		} else if v, ok := inferred[tp]; ok {
			subst[tp] = v
		} else {
			subst[tp] = anyTypeArg
			// One the slot types (slotTyped) still stays a placeholder: Go
			// infers it from the arguments, and the call's slots stay open.
			if typ, ok := slotTyped[tp]; ok {
				subst[tp] = typ
			}
			if placeholders == nil {
				placeholders = make(map[string]bool)
			}
			placeholders[tp] = true
		}
	}
	return subst, placeholders, weak
}

// lambdaParamsMention reports whether a lambda parameter with no type
// written, or a placeholder lambda's, among args fills a parameter of
// funcMeta's function type typed by the type parameter tp.
func (t *galaASTTransformer) lambdaParamsMention(funcMeta *transpiler.FunctionMetadata, args []callArg, tp string) bool {
	return slices.ContainsFunc(args, func(a callArg) bool {
		pi := paramIndex(a.slot, funcMeta.ParamTypes, funcMeta.Variadic)
		if a.spread || pi < 0 {
			return false
		}
		param, _ := transpiler.UnwrapSendable(funcMeta.ParamTypes[pi])
		ft := t.resolveTranspilerTypeAsFuncType(param)
		switch {
		case ft == nil:
			return false
		case a.lambda.ok():
			// The parameters it writes no type for, unless it writes one
			// for another the type parameter types, which then does.
			ps := a.lambda.params()
			mentions := false
			for i, p := range ft.Params {
				if !typeMentionsTypeParam(p, []string{tp}) {
					continue
				}
				if i < len(ps) && ps[i].typ.ok() {
					return false
				}
				mentions = mentions || i < len(ps)
			}
			return mentions
		case !t.isPlaceholderLambdaArg(a.expr, param):
			return false
		}
		return funcTypeParamsMentionTypeParams(ft.Params, []string{tp})
	})
}

// weakConstTypeParams holds, with its binding, each type parameter of
// funcMeta that inferred binds and typed (the bindings without untyped
// constants) does not, that no written type argument (preset) or slot
// (fromSlot) gives, and that every argument but a lambda or placeholder
// lambda binds only as a bare `T` parameter: bound by untyped constants
// alone, which Go converts to whatever the call's typed arguments bind
// (`fold(0, (n) => toFloat(n))` binds U to float64, see
// lowerLambdaOverWeakConst).
func (t *galaASTTransformer) weakConstTypeParams(funcMeta *transpiler.FunctionMetadata, args []callArg, inferred, typed map[string]transpiler.Type, preset, fromSlot typeSubstMap) map[string]transpiler.Type {
	var weak map[string]transpiler.Type
	for tp, typ := range inferred {
		_, byTyped := typed[tp]
		_, written := preset[tp]
		_, slotted := fromSlot[tp]
		if byTyped || written || slotted {
			continue
		}
		bindsOtherwise := slices.ContainsFunc(args, func(a callArg) bool {
			pi := paramIndex(a.slot, funcMeta.ParamTypes, funcMeta.Variadic)
			if a.lambda.ok() || pi < 0 || !typeMentionsTypeParam(funcMeta.ParamTypes[pi], []string{tp}) {
				return false
			}
			// A placeholder lambda (`_ * 2`) takes its slot's types, as a
			// lambda does.
			if param, _ := transpiler.UnwrapSendable(funcMeta.ParamTypes[pi]); !a.spread && t.isPlaceholderLambdaArg(a.expr, param) {
				return false
			}
			if a.spread {
				return true
			}
			if funcMeta.ParamTypes[pi].String() == tp {
				return false
			}
			// An untyped constant passed by name (`func() B`) binds B
			// as the bare constant does.
			if ft, ok := thunkFuncType(funcMeta.ParamTypes[pi]); ok && ft.Results[0].String() == tp {
				return !a.byNameConst
			}
			return true
		})
		if !bindsOtherwise {
			if weak == nil {
				weak = make(map[string]transpiler.Type)
			}
			weak[tp] = typ
		}
	}
	return weak
}

// probesAsLambda reports whether a, an argument filling a parameter of type
// param, is a lambda, or a placeholder lambda (`_ * 2.5`) whose `_` is no
// nested call's, so it may rebind a type parameter only untyped constants
// bind as a lambda does (lowerLambdaOverWeakConst).
func (t *galaASTTransformer) probesAsLambda(a callArg, param transpiler.Type) bool {
	if a.lambda.ok() {
		return true
	}
	return t.ownPlaceholderLambda(a, param, false)
}

// ownPlaceholderLambda reports whether a, an argument filling a parameter of
// type param, is a placeholder lambda the call takes itself: one whose `_` is
// no nested call's, or, nested, may be one's (`compose(double(_), twice)`,
// typePlaceholderFromUse).
func (t *galaASTTransformer) ownPlaceholderLambda(a callArg, param transpiler.Type, nested bool) bool {
	param, _ = transpiler.UnwrapSendable(param)
	return !a.spread && t.isPlaceholderLambdaArg(a.expr, param) && (nested || !placeholderInCallArg(a.expr))
}

// callArg is one argument of a call: its expression (the zero exprSrc for a
// direct lambda), the lambda it is or holds (the zero lambdaSrc when
// neither), and the index of the parameter or field it fills (-1 when none);
// spread marks an `xs...` argument.
type callArg struct {
	expr   exprSrc
	lambda lambdaSrc
	slot   int
	spread bool
	// byNameConst marks an untyped constant passed by name, which binds the
	// type parameter its thunk returns as the bare constant does (set by
	// byNameBindings, read by weakConstTypeParams).
	byNameConst bool
}

// callArgs classifies a call's arguments. A named argument fills the slot of
// the same name in paramNames; a positional one fills the next position.
func (t *galaASTTransformer) callArgs(list argsSrc, paramNames []string) []callArg {
	var args []callArg
	argIdx := 0
	for _, arg := range list.list {
		var slot int
		if name, _ := arg.name(); name != "" {
			slot = slices.Index(paramNames, name)
		} else {
			slot = argIdx
			argIdx++
		}
		v, err := t.argContent(arg)
		if err != nil {
			continue
		}
		lambda := v.lambda
		if !lambda.ok() {
			lambda = t.lambdaIn(v.expr)
		}
		args = append(args, callArg{expr: v.expr, lambda: lambda, slot: slot, spread: v.spread})
	}
	return args
}

// slotCallArgs classifies a method call's arguments laid out in parameter
// order (bindMethodArguments), leaving out the parameters left to a default.
func (t *galaASTTransformer) slotCallArgs(slots []argSrc) []callArg {
	var args []callArg
	for k, a := range slots {
		if !a.ok() {
			continue
		}
		if v, err := t.argContent(a); err == nil {
			args = append(args, callArg{expr: v.expr, lambda: v.lambda, slot: k, spread: v.spread})
		}
	}
	return args
}

// inferTypeArgsFromNonLambdaArgs is the first phase of lowering a generic call
// whose arguments include lambdas: it binds typeParams from the arguments that
// are not lambdas (explicit, or placeholder ones such as `_ * 2` in a
// function-typed slot), unifying each against the type of the slot it fills, so the
// lambdas can then be lowered against concrete types. Values passed by name
// (`func() U`) then bind what Go would from the thunks' values, where the
// others leave it to constants (see byNameBindings). Only type parameters an
// argument determines appear in the result. typed, when not nil, receives the
// bindings the bare arguments make without their untyped constants (see
// typedPartType). constraints are the type parameters' constraints, which
// bind before the untyped constants do, read with preset, the type arguments
// written at the call (see inferFromConstraintsSeeded).
func (t *galaASTTransformer) inferTypeArgsFromNonLambdaArgs(typeParams []string, paramTypes []transpiler.Type, constraints, preset map[string]transpiler.Type, variadic bool, args []callArg, typed map[string]transpiler.Type) map[string]transpiler.Type {
	inferredMap := make(map[string]transpiler.Type)
	var lowered []ast.Expr
	var slotTypes []transpiler.Type
	var thunks []byNameThunk
	// The type parameters an argument this pass does not bind from (a
	// lambda, one that fails to lower) may yet bind: no thunk binds them.
	unseen := map[string]bool{}
	// Those a lambda alone blocks: its parameters' types are the call's to
	// give (see byNameBindings).
	lambdaOnly := map[string]bool{}
	otherBlocked := map[string]bool{}
	for ai, a := range args {
		pi := paramIndex(a.slot, paramTypes, variadic)
		if pi >= 0 && (a.lambda.ok() || t.isPlaceholderLambdaArg(a.expr, paramTypes[pi])) {
			t.collectReferencedParams(paramTypes[pi], typeParams, unseen)
			t.collectReferencedParams(paramTypes[pi], typeParams, lambdaOnly)
		}
		if a.lambda.ok() || pi < 0 || t.isPlaceholderLambdaArg(a.expr, paramTypes[pi]) {
			continue
		}
		paramType := paramTypes[pi]
		if a.spread {
			paramType = spreadArgType(paramType)
		}
		// An if or match passed where Go expects a `func() (A, B)` is the
		// thunk's value, lowered branch by branch against the slot (see
		// byNameGoResults); lowered on its own, its value types nothing.
		if isGoResultsThunkSlot(paramType) && t.needsExpectedType(a.expr) {
			t.collectReferencedParams(paramType, typeParams, unseen)
			t.collectReferencedParams(paramType, typeParams, otherBlocked)
			continue
		}
		expr, err := t.lowerExpr(a.expr)
		if err != nil {
			t.collectReferencedParams(paramType, typeParams, unseen)
			t.collectReferencedParams(paramType, typeParams, otherBlocked)
			continue
		}
		// A value passed by name (`func() U`, through Sendable or an
		// alias) is set aside for byNameBindings; a function value is the
		// function, and unifies as any other argument.
		if ft := t.aliasedFuncType(unwrapValueMarkers(paramType)); ft != nil && len(ft.Params) == 0 && len(ft.Results) == 1 && t.resolveTranspilerTypeAsFuncType(unwrapValueMarkers(t.getExprTypeNameManual(expr))) == nil {
			th := byNameThunk{src: a.expr, expr: expr, result: ft.Results[0], arg: &args[ai]}
			if t.needsExpectedType(a.expr) {
				// An if or match: only the slot types its value.
				th.expr = nil
			}
			thunks = append(thunks, th)
			continue
		}
		lowered = append(lowered, expr)
		slotTypes = append(slotTypes, paramType)
	}
	// Untyped constants bind last, as in Go (constantsLast), after the
	// constraints of the type parameters the typed arguments bound: `fold(
	// floats, 0, f)` with `S SliceOf[E]` takes E from floats, not from 0.
	// bound holds what binds before the constants do.
	var bound map[string]transpiler.Type
	beforeConsts := func() {
		t.inferFromConstraintsSeeded(typeParams, constraints, preset, inferredMap)
		if typed != nil {
			t.inferFromConstraintsSeeded(typeParams, constraints, preset, typed)
		}
		bound = maps.Clone(inferredMap)
	}
	order, firstConst := constantsLast(lowered, t.isUntypedConstArg)
	for n, i := range order {
		if n == firstConst {
			beforeConsts()
		}
		expr, paramType := lowered[i], slotTypes[i]
		argType := t.getExprTypeNameManual(expr)
		if transpiler.IsUnusable(argType) {
			continue
		}
		t.unifyGoParam(paramType, argType, typeParams, inferredMap)
		if n >= firstConst {
			t.widenConstBinding(expr, paramType, typeParams, bound, inferredMap)
		}
		if typed != nil {
			t.unifyGoParam(paramType, t.typedPartType(expr, argType), typeParams, typed)
		}
	}
	// A constant passed by name binds after the constraints too
	// (`foldBy(floats, 0, f)` with `dflt func() E`).
	if bound == nil && len(thunks) > 0 {
		beforeConsts()
	}
	if bound == nil {
		bound = maps.Clone(inferredMap)
	}
	for tp := range otherBlocked {
		delete(lambdaOnly, tp)
	}
	return t.byNameBindings(typeParams, constraints, thunks, inferredMap, bound, unseen, lambdaOnly, typed)
}

// byNameThunk is a value passed by name to a `func() R` parameter: its
// source, its lowering on its own (nil for an if or match, which only its
// slot types), and R.
type byNameThunk struct {
	src    exprSrc
	expr   ast.Expr
	result transpiler.Type
	// arg is the argument the thunk is, marked byNameConst when it is an
	// untyped constant (byNameBindings).
	arg *callArg
}

// byNameBindings adds to inferred, which the other arguments bound (strongly
// those in strong, the rest by untyped constants alone), what the values
// passed by name bind as their thunks' values, as Go binds a bare `U`
// argument: an untyped constant weakly, widened with the bare ones
// (`both(5, 2.5)` binds float64), and a typed value over a binding only
// constants made when it has a type of its own (`or(0, x64)` binds int64),
// not one its constants give it, which takes the slot's (`orElse(2.5,
// Some(1))` keeps float64); the first such value wins. A type parameter in
// blocked (one a lambda or an argument this pass could not lower may bind)
// or one some thunk's value cannot type on its own (a Go call's results, an
// if, a Go untyped constant) is left as the other arguments bound it. The
// thunks bind no type parameter the others left unbound, unless the others
// bound none and the thunks bind them all. A typed value binds only over a
// constant thunk's binding (with no constant at all, as in
// `firstOf(x64, x64)`, nothing is bound here and Go infers the call); in a
// call the others bound nothing of, that binding is recorded in typed, as a
// bare typed argument's is, so the call's own slot does not replace it. A binding over the constants' stays replaceable, as
// theirs was (`orO(0, n)` in an Option[any] slot). A value binding a type
// parameter the others left unbound whose constraint (constraints) has a core
// type naming one only constants bound binds it, and the constraint then
// binds that one, as Go reads a typed argument's constraint before untyped
// constants (`byName(floats(), 1, f)` with `s func() S`, `S SliceOf[E]`
// binds S []float64 and E float64, #1557).
func (t *galaASTTransformer) byNameBindings(typeParams []string, constraints map[string]transpiler.Type, thunks []byNameThunk, inferred, strong map[string]transpiler.Type, blocked, lambdaBlocked map[string]bool, typed map[string]transpiler.Type) map[string]transpiler.Type {
	if len(thunks) == 0 {
		return inferred
	}
	var consts, values []byNameThunk
	// Those a Go call, if or match thunk blocks: its value types them.
	thunkBlocked := map[string]bool{}
	for _, th := range thunks {
		var argType transpiler.Type = transpiler.NilType{}
		if th.expr != nil {
			argType = t.getExprTypeNameManual(th.expr)
		}
		// A Go call's results are the thunk's (a Try thunk returns the
		// value, or panics on the error), not what it converts to alone.
		goCall := th.expr != nil && (t.goResults[asCall(ast.Unparen(th.expr))] != nil || t.isErrorOnlyCall(th.expr) || t.givesTryValue(th.expr))
		switch {
		case th.expr == nil || goCall || transpiler.ContainsUnusable(argType) || argType.IsAny() || t.mentionsUnboundTypeParam(argType) || t.mentionsGalaGoUntypedConst(th.expr):
			t.collectReferencedParams(th.result, typeParams, blocked)
			t.collectReferencedParams(th.result, typeParams, thunkBlocked)
		case t.isUntypedConstArg(th.expr):
			consts = append(consts, th)
			th.arg.byNameConst = true
		default:
			values = append(values, th)
		}
	}
	// A thunk binds the type parameters of its result only where nothing
	// else may: blocked holds none of them, or a lambda alone blocks one,
	// whose parameter is typed by what the thunks bind (bindable).
	free := func(result transpiler.Type, bindable func(tp string) bool) bool {
		named := map[string]bool{}
		t.collectReferencedParams(result, typeParams, named)
		for tp := range named {
			if !bindable(tp) {
				return false
			}
		}
		return true
	}
	unblocked := func(tp string) bool { return !blocked[tp] }
	lambdaTyped := func(tp string) bool { return !thunkBlocked[tp] && (!blocked[tp] || lambdaBlocked[tp]) }
	out := maps.Clone(inferred)
	// A constant binds a type parameter only a lambda may bind otherwise, as
	// a bare constant does: weakly, its default type (`lazyMap(5, (x) => x *
	// 2)` binds U int, as `plainMap(5, ...)` does), so the lambda is typed.
	lambdaConst := map[string]bool{}
	for _, th := range consts {
		if !free(th.result, lambdaTyped) {
			continue
		}
		t.unifyGoParam(th.result, t.getExprTypeNameManual(th.expr), typeParams, out)
		t.widenConstBinding(th.expr, th.result, typeParams, strong, out)
	}
	for tp := range out {
		if _, was := inferred[tp]; !was && lambdaBlocked[tp] {
			lambdaConst[tp] = true
		}
	}
	strong = maps.Clone(strong)
	byValue := map[string]transpiler.Type{}
	// Bound here through a constraint, though the others left them unbound,
	// and what that binding makes typed.
	byConstraint := map[string]bool{}
	constraintTyped := map[string]transpiler.Type{}
	// A type parameter a value thunk binds itself is that value's (see
	// below), whatever its position.
	valueBound := map[string]bool{}
	// The step runs only where it can bind: a constraint names another type
	// parameter, and constants alone bound one. Each value's own-type trial
	// (a lowering of it) is made once.
	coreStep := len(constraintOwners(typeParams, constraints)) > 0 && slices.ContainsFunc(slices.Collect(maps.Keys(out)), func(tp string) bool {
		_, isStrong := strong[tp]
		return !isStrong
	})
	ownTyped := make([]bool, len(values))
	if coreStep {
		for i, th := range values {
			weakSlot := transpiler.FuncType{Results: []transpiler.Type{t.substituteTranspilerTypeParams(th.result, typeSubstMap(out))}}
			ownTyped[i] = free(th.result, unblocked) && t.hasOwnLoweredByNameType(th.src, th.expr, weakSlot)
		}
	}
	for i, th := range values {
		if !ownTyped[i] {
			continue
		}
		own := make(map[string]transpiler.Type)
		t.unifyGoParam(th.result, t.getExprTypeNameManual(th.expr), typeParams, own)
		for tp := range own {
			valueBound[tp] = true
		}
	}
	for i, th := range values {
		// Only a value of a type of its own (not one its constants give
		// it), binding nothing else the others left unbound.
		if !ownTyped[i] {
			continue
		}
		own := make(map[string]transpiler.Type)
		t.unifyGoParam(th.result, t.getExprTypeNameManual(th.expr), typeParams, own)
		unbound := slices.DeleteFunc(slices.Sorted(maps.Keys(own)), func(tp string) bool { _, bound := out[tp]; return bound })
		if len(unbound) != 1 {
			continue
		}
		for _, tp := range unbound {
			if c := constraints[tp]; !transpiler.IsInterfaceConstraint(c) || !typeMentionsTypeParam(c, typeParams) {
				continue
			}
			// Through the constraint's core type only (`S SliceOf[E]`).
			view := map[string]transpiler.Type{tp: own[tp]}
			if !t.unifyCoreType(t.instanceCoreType(constraints[tp]), own[tp], typeParams, view) {
				continue
			}
			// Only over a binding constants alone made, which no value
			// thunk binds and nothing but a lambda may type; one
			// the others bound by type stays theirs, and a constraint
			// contradicting it binds nothing.
			var tied []string
			conflict := false
			for other, typ := range view {
				if other == tp {
					continue
				}
				if was, isStrong := strong[other]; isStrong {
					conflict = conflict || !t.sameUnaliased(was, typ)
					continue
				}
				if _, isBound := out[other]; isBound && !valueBound[other] && lambdaTyped(other) {
					tied = append(tied, other)
				}
			}
			if conflict || len(tied) == 0 {
				continue
			}
			out[tp], strong[tp], byConstraint[tp], constraintTyped[tp] = own[tp], own[tp], true, own[tp]
			for _, other := range tied {
				out[other], strong[other], byConstraint[other], constraintTyped[other] = view[other], view[other], true, view[other]
			}
		}
	}
	for _, th := range values {
		// It replaces a constant's binding, a lambda's type too.
		if !free(th.result, lambdaTyped) {
			continue
		}
		var constOnly []string
		for tp := range out {
			if _, isStrong := strong[tp]; !isStrong && typeMentionsTypeParam(th.result, []string{tp}) {
				constOnly = append(constOnly, tp)
			}
		}
		if len(constOnly) == 0 {
			continue
		}
		weakSlot := transpiler.FuncType{Results: []transpiler.Type{t.substituteTranspilerTypeParams(th.result, typeSubstMap(out))}}
		if !t.hasOwnLoweredByNameType(th.src, th.expr, weakSlot) {
			continue
		}
		// Replaced only where the value binds them itself: one that
		// unifies with nothing (an Array in a `func() Seq[U]` slot) keeps
		// the constants' binding. The first such value wins, as for bare
		// typed arguments.
		own := make(map[string]transpiler.Type)
		t.unifyGoParam(th.result, t.getExprTypeNameManual(th.expr), typeParams, own)
		for _, tp := range constOnly {
			if typ, ok := own[tp]; ok {
				out[tp] = typ
				strong[tp] = typ
				byValue[tp] = typ
			}
		}
	}
	if len(inferred) == 0 {
		// Those left unbound only a lambda may bind, when a constant bound
		// one of them, as Go leaves them to the lambda.
		leaveToLambda := len(lambdaConst) > 0
		if slices.ContainsFunc(typeParams, func(tp string) bool {
			_, bound := out[tp]
			return !bound && !(leaveToLambda && lambdaBlocked[tp])
		}) {
			return inferred
		}
		// What a typed value bound is as a bare typed argument's, which
		// the call's own slot does not replace (`val a any =
		// firstOf(5, x64)` keeps int64).
		if typed != nil {
			maps.Copy(typed, byValue)
			maps.Copy(typed, constraintTyped)
		}
		return out
	}
	for tp := range out {
		if _, ok := inferred[tp]; !ok && !byConstraint[tp] && !lambdaConst[tp] {
			delete(out, tp)
		}
	}
	if typed != nil {
		maps.Copy(typed, constraintTyped)
	}
	return out
}

// structCtorTypeSubst returns the type arguments of a generic struct (or sealed
// variant) constructor call known before its lambda arguments are lowered: the
// explicit ones, then those fromSlot (the expected type's, see slotTypeArgs)
// gives, then those the non-lambda arguments determine — the order
// structLiteralType binds them in. An undetermined type parameter is left out,
// not defaulted to `any`; see genericCtorLambdaExpectation. weak holds those
// only bare untyped constant arguments bind, for a lambda argument to rebind
// (`Holder(0, (n) => toFloat(n))`, see weakConstTypeParams). constraints
// are the type parameters' constraints, which bind before the constants do
// and, last, what the arguments leave: `Hold(s = floats, n = None())` with
// `S SliceOf[E]` binds E, so None() is lowered as an Option[float64].
func (t *galaASTTransformer) structCtorTypeSubst(
	fun ast.Expr,
	typeParams, fields []string,
	fieldTypes []transpiler.Type,
	constraints map[string]transpiler.Type,
	list argsSrc,
	fromSlot map[string]transpiler.Type,
) (subst typeSubstMap, weak map[string]transpiler.Type) {
	defer func() { t.inferFromConstraints(typeParams, constraints, subst) }()
	explicit := maps.Clone(fromSlot)
	if explicit == nil {
		explicit = typeSubstMap{}
	}
	maps.Copy(explicit, explicitTypeArgSubst(typeParams, t.extractFuncCallTypeArgs(fun)))
	if len(explicit) == len(typeParams) || !list.at.ok() {
		return explicit, nil
	}
	// The pre-pass lowers the non-lambda arguments an extra time: run it only
	// when some argument's lowering depends on a generic function-typed slot,
	// or on a type parameter only a constraint's core type determines
	// (`Hold(s = floats, n = None())` with `S SliceOf[E]`: None() is an
	// Option[E] once floats binds S).
	args := t.callArgs(list, fields)
	if !t.hasCoreTypeOwner(typeParams, constraints) && !slices.ContainsFunc(args, func(a callArg) bool {
		if a.slot < 0 || a.slot >= len(fieldTypes) || !typeMentionsTypeParam(fieldTypes[a.slot], typeParams) {
			return false
		}
		slotType := fieldTypes[a.slot]
		return ((a.lambda.ok() || t.needsExpectedType(a.expr)) && t.resolveTranspilerTypeAsFuncType(slotType) != nil) ||
			t.isPlaceholderLambdaArg(a.expr, slotType)
	}) {
		return explicit, nil
	}
	// A partial explicit list binds its leading type parameters; the
	// arguments determine the rest.
	typed := make(map[string]transpiler.Type)
	inferred := t.inferTypeArgsFromNonLambdaArgs(typeParams, fieldTypes, constraints, explicit, false, args, typed)
	if inferred == nil {
		return explicit, nil
	}
	if slices.ContainsFunc(args, func(a callArg) bool {
		return a.lambda.ok() || a.slot >= 0 && a.slot < len(fieldTypes) && t.probesAsLambda(a, fieldTypes[a.slot])
	}) {
		weak = t.weakConstTypeParams(&transpiler.FunctionMetadata{TypeParams: typeParams, ParamTypes: fieldTypes}, args, inferred, typed, explicit, nil)
	}
	maps.Copy(inferred, explicit)
	return inferred, weak
}

// literalFuncField returns the type of the function-typed field the
// positional argument slotIdx fills when the call builds a literal of a
// struct that also has a companion Apply: the literal takes the field, which
// need not be Apply's parameter there (`struct Rate(F func(int) float64)`
// with `Apply(g func(int) int)`). The field, a `Sendable[F]` one read as F,
// and Apply's parameter at the slot (expected) are read as the function types
// they are or name (`type Handler func(int) float64`) and compared as Go
// types (identicalTypes); a slot where Apply has no function parameter lowers
// as before. A field of no function type where Apply has one is retyped too:
// the argument is the field's value (`Box(two(), two())` for `struct Box(A
// int, B int)` with `Apply(f func() int)`), never wrapped as Apply's thunk.
//
// Where the two differ, or Apply's cannot be compared (one naming a type
// parameter the call masks, `func(int) T`), retype reports the field, the
// slot's type: a literal's function field takes a value of exactly its type,
// so an argument that built typed by such an Apply parameter is one whose
// type comes from its own body or value, the field's type (`Rate(_ + 1)` for
// a `func(int) int` field), which the field's slot gives it too.
//
// fieldSlot reports whether the slot, retyped or not, has the field's very
// signature: a placeholder there takes the field's result (see
// settledFuncResult), the one type Go accepts in it. A named argument is
// typed by its field already (resolveNamedArgExpectedFuncType).
//
// valueOnly reports a field that may hold any value where Apply's parameter
// is a thunk (valueUnderThunk): the slot stays Apply's, but a plain value
// fills the field as itself, never wrapped as the thunk.
//
// field is the slot's literal field (literalField), nil for none.
func (t *galaASTTransformer) literalFuncField(callCtx functionCallContext, slotIdx int, field, expected transpiler.Type) (_ transpiler.Type, retype, fieldSlot, valueOnly bool) {
	if field == nil || callCtx.applyMethodMeta == nil {
		return nil, false, false, false
	}
	applyFt := t.resolveTranspilerTypeAsFuncType(expected)
	field, _ = transpiler.UnwrapSendable(field)
	if declared := callCtx.structFieldDeclared[slotIdx]; typeMentionsTypeParam(declared, unwrittenTypeParams(callCtx.structTypeParams, callCtx.settledTypeParams)) {
		// A field naming a type parameter of the struct the call does not
		// write is as the call binds it, which may be an untyped constant's
		// binding (`G(1, (x) => 2.5)` binds T to int) or none (`func(T) T`).
		// A function field types its argument once the call binds it, else
		// Apply's parameter does, as before. One it writes is as written
		// (`Mk[float64](...)`). But a field of no function where Apply takes
		// one is never a thunk wrapping the argument, which would bind the
		// type parameter to the thunk's type (#1737): `G(two(), two())` for
		// `struct G[T any](A T, B T)` with `Apply(f func() T)` is a G[int].
		// Until something binds the field's type parameters, the argument's
		// own type does where Apply takes a thunk (retype to no slot); a
		// parameter that takes arguments still types a lambda (`Wrap((x) =>
		// x * 2)` with `Apply(f func(int) T)`). Once something binds them, a
		// field that holds no function is the slot.
		declared, _ = transpiler.UnwrapSendable(declared)
		if applyFt == nil {
			return nil, false, false, false
		}
		bound := callCtx.boundCtorField(declared)
		if t.resolveTranspilerTypeAsFuncType(declared) != nil {
			// A function field the call binds is the slot, as the literal
			// fills it, not Apply's parameter there: `P(1, (x) => x * 2.5)`
			// for `F func(T) T` with `Apply(a T, g func(int) float64)` lowers
			// its lambda against `func(int) int`, which the constant's
			// binding of T lets it widen (#1779). Unbound, Apply's types it.
			if !bound {
				return nil, false, false, false
			}
			return t.literalFieldSlot(field, *applyFt)
		}
		if !bound {
			return nil, len(applyFt.Params) == 0, false, false
		}
		if t.holdsNoFunc(field) {
			return field, true, false, false
		}
		return nil, false, false, t.valueUnderThunk(field, *applyFt)
	}
	fieldFt := t.resolveTranspilerTypeAsFuncType(field)
	if fieldFt == nil && applyFt != nil && t.holdsNoFunc(field) {
		// A field that holds no function where Apply takes one (a thunk,
		// `Apply(f func() int)`): the argument is the field's value, not a
		// function to wrap it in (#1733).
		return field, true, false, false
	}
	if fieldFt == nil && applyFt != nil {
		return nil, false, false, t.valueUnderThunk(field, *applyFt)
	}
	if applyFt == nil {
		return nil, false, false, false
	}
	return t.literalFieldSlot(field, *applyFt)
}

// literalFieldSlot is literalFuncField's answer for field, the slot's field,
// where Apply's parameter is the function type applyFt: the slot as it is
// when the two are known to be identical Go types, else the field; nothing
// when field is no usable function type.
func (t *galaASTTransformer) literalFieldSlot(field transpiler.Type, applyFt transpiler.FuncType) (_ transpiler.Type, retype, fieldSlot, valueOnly bool) {
	fieldFt := t.resolveTranspilerTypeAsFuncType(field)
	if fieldFt == nil || transpiler.IsUnusable(*fieldFt) {
		return nil, false, false, false
	}
	if same, known := t.identicalTypes(*fieldFt, applyFt); same && known {
		return nil, false, true, false
	}
	return field, true, true, false
}

// ownArgType is the type of v, the argument of a value-only field
// (valueUnderThunk), when it has one of its own, as a trial lowering with no
// expected type shows (`Some(1)` is an Option[int], `id(1)` an int): v
// lowers against it, as in a literal of a struct with no Apply, rather than
// Apply's thunk instantiating it at the thunk's result (#1776). A lambda, a
// value only a slot types (`None()`), a function however written (a
// parenthesized lambda), and one whose type the trial left open (a type
// parameter nothing binds, or a bare `any`, the type of what it could not
// infer) keep the thunk's slot. An `any` inside a type a value gave
// (`Tuple(1, y)`, y: any, is a Tuple[int, any]) and a type parameter of the
// enclosing declaration are types of their own. An argument nested in the
// trial keeps its thunk's slot without a trial of its own: a literal's type
// does not depend on the value its `any` field holds, and a trial at each
// level of nested literals would cost 2^depth lowerings.
func (t *galaASTTransformer) ownArgType(v argValue) (transpiler.Type, bool) {
	if t.ownArgTrial || v.lambda.ok() || !v.expr.ok() {
		return nil, false
	}
	typ := func() transpiler.Type {
		t.ownArgTrial = true
		defer func() { t.ownArgTrial = false }()
		return t.trialArgType(v.expr)
	}()
	if transpiler.ContainsUnusable(typ) || typ.IsAny() || t.mentionsUnboundTypeParam(typ) ||
		t.resolveTranspilerTypeAsFuncType(typ) != nil {
		return nil, false
	}
	return typ, true
}

// valueUnderThunk reports whether field, a literal's field that holds no
// function known to holdsNoFunc, may hold any value (`any`, an empty
// interface) where Apply's parameter at the slot, applyFt, is a thunk of
// one result. The slot stays Apply's, which types a lambda, a generic call
// or a generic function reference there as before, but a plain value is the
// field's value: wrapped as the thunk it would store a function
// (`Box(two(), 1)` printing `Box(<fn>, 1)`, #1775). A thunk of no result or
// of Go's several lowers its argument as the thunk's body, which is no value.
func (t *galaASTTransformer) valueUnderThunk(field transpiler.Type, applyFt transpiler.FuncType) bool {
	return len(applyFt.Params) == 0 && len(applyFt.Results) == 1 && t.isInterfaceType(field)
}

// holdsNoFunc reports whether a value of typ is known to be no function, so
// an argument for a field of it is never a thunk: a basic type, an interface
// with methods (`error`), which no function has, an array, map, channel,
// pointer or struct type, a Go struct or named type over anything but a
// function (`time.Duration`), a GALA struct or sealed type, through any
// alias, or a type parameter of the enclosing declaration, which no function
// value is assignable to. `any`, an empty interface, and a type this file
// cannot see through (a Go function type without type information) may hold
// one.
func (t *galaASTTransformer) holdsNoFunc(typ transpiler.Type) bool {
	if transpiler.IsUnusableOrAny(typ) {
		return false
	}
	if t.isActiveTypeParam(typ.String()) {
		return true
	}
	typ = t.followAliasChain(typ)
	if methods, isInterface := t.interfaceMethodNames(typ); isInterface {
		return len(methods) > 0
	}
	if t.isInterfaceType(typ) {
		return false
	}
	switch u := typ.(type) {
	case transpiler.BasicType:
		if transpiler.IsPrimitiveType(u.Name) {
			return true
		}
	case transpiler.ArrayType, transpiler.MapType, transpiler.ChanType, transpiler.PointerType, transpiler.StructType:
		return true
	}
	if td, _ := t.goTypeDataThroughAliases(typ); td != nil {
		switch td.Kind {
		case "struct":
			return true
		case "named":
			_, isFunc := td.Underlying.(transpiler.FuncType)
			return td.Underlying != nil && !isFunc && !td.Underlying.IsAny()
		}
		return false
	}
	meta := t.getTypeMeta(typ.BaseName())
	return meta != nil && (meta.IsSealed || len(meta.FieldNames) > 0)
}

// literalField is the slot type (structFieldExpectedTypes: the declared type
// with the call's type arguments substituted) of the field the argument at
// fills, by name or position, when the call builds a struct literal; ok is
// false for any other call or argument. Such a call calls no Apply the
// struct has, so the field, not Apply's parameter there, says whether the
// argument crosses a concurrency boundary (`Sendable[F]`) and that it is no
// Try thunk.
func literalField(callCtx functionCallContext, at argPlace, spread bool) (field transpiler.Type, ok bool) {
	if spread || !callCtx.structLiteral || callCtx.variant != nil {
		return nil, false
	}
	i := at.index(callCtx.structFieldNames, func(slot int) int { return slot })
	if i < 0 || i >= len(callCtx.structFieldExpectedTypes) || i >= len(callCtx.structFieldDeclared) {
		return nil, false
	}
	field = callCtx.structFieldExpectedTypes[i]
	if field == nil || field.IsNil() {
		return nil, false
	}
	return field, true
}

// checkSendablePlace runs the capture-safety check for v, the argument filling
// at, where that is a concurrency boundary: in a struct literal, the field it
// fills being a `Sendable[F]` (literalField), unless v moves the function
// of another such field, checked when that was given it; else boundary's parameter there
// (checkSendableArg, checkSendableNamedArg).
func (t *galaASTTransformer) checkSendablePlace(callCtx functionCallContext, boundary callContext, at argPlace, v argValue) error {
	if field, literal := literalField(callCtx, at, v.spread); literal {
		i := at.index(callCtx.structFieldNames, func(slot int) int { return slot })
		name, declared := callCtx.structFieldNames[i], callCtx.structFieldDeclared[i]
		slot := t.substituteInType(t.fieldSlotOf(callCtx.structName, name, declared), callCtx.structTypeSubst)
		if t.writtenFieldType(callCtx.structName, name, nil) != nil {
			return t.enforceFieldCaptures(slot, v)
		}
		if t.movesSendableField(v) {
			return nil
		}
		if _, direct := transpiler.UnwrapSendable(field); direct {
			slot = field
		}
		return t.enforceSlotCaptures(declared, slot, v)
	}
	if at.name != "" {
		return t.checkSendableNamedArg(boundary, at.name, v)
	}
	return t.checkSendableArg(boundary, at.slot, v)
}

// unboundStructTypeParams returns the constructed struct's (or sealed
// parent's) type parameters that structCtorTypeSubst left unbound.
func (c functionCallContext) unboundStructTypeParams() []string {
	var unbound []string
	for _, tp := range c.structTypeParams {
		if _, ok := c.structTypeSubst[tp]; !ok {
			unbound = append(unbound, tp)
		}
	}
	return unbound
}

// boundCtorField reports whether every type parameter of the constructed
// struct that declared, a literal field's declared type, names is bound to a
// usable type (structTypeSubst), so the field's slot is a type the bindings
// give it.
func (c functionCallContext) boundCtorField(declared transpiler.Type) bool {
	var open []string
	for _, tp := range c.structTypeParams {
		if bound, ok := c.structTypeSubst[tp]; !ok || transpiler.ContainsUnusable(bound) {
			open = append(open, tp)
		}
	}
	return !typeMentionsTypeParam(declared, open)
}

// untypedLambdaTypeParams is those of placeholders, the type parameters of
// funcMeta inference filled with `any` (subst), that nothing types: the slot
// the call fills gives no binding for it, and every argument whose parameter
// mentions it is a lambda or placeholder lambda that takes it only as the type
// of a parameter it writes no type for. A parameter left to its default, a
// spread, another argument, a written lambda parameter type or a function
// result mentioning it determines it, or may (`pipe(xs, (x) => x + 1, (a) =>
// a * 2)`: the first lambda's result), so it is left out. A placeholder
// lambda whose `_` sits in a nested call's argument may be that call's
// (`run("", apply1(_ + 1))`), whose result then types it; nested counts it as
// untyped, for that placeholder only, which then takes the type of the
// parameter its `_` fills when that says (typePlaceholderFromUse,
// `compose(double(_), twice)`, #1566). Inside a placeholder lambda's body it
// is none when an argument holds a `_` that may be the enclosing lambda's
// (mayTakeEnclosingPlaceholder).
func (t *galaASTTransformer) untypedLambdaTypeParams(funcMeta *transpiler.FunctionMetadata, args []callArg, subst typeSubstMap, placeholders map[string]bool, fromSlot typeSubstMap, nested bool) []string {
	var out []string
	for _, tp := range funcMeta.TypeParams {
		if !placeholders[tp] || subst[tp] == nil || subst[tp].String() != anyTypeArg.String() {
			continue
		}
		if _, slotted := fromSlot[tp]; slotted {
			continue
		}
		untyped, typed := false, false
		for pi, declared := range funcMeta.ParamTypes {
			if !typeMentionsTypeParam(declared, []string{tp}) {
				continue
			}
			filled := false
			for _, a := range args {
				if paramIndex(a.slot, funcMeta.ParamTypes, funcMeta.Variadic) != pi {
					continue
				}
				filled = true
				param, _ := transpiler.UnwrapSendable(declared)
				ft := t.resolveTranspilerTypeAsFuncType(param)
				switch {
				case a.spread || ft == nil || slices.ContainsFunc(ft.Results, func(r transpiler.Type) bool { return typeMentionsTypeParam(r, []string{tp}) }):
					typed = true
				case a.lambda.ok():
					ps := a.lambda.params()
					for i, p := range ft.Params {
						if typeMentionsTypeParam(p, []string{tp}) {
							if i < len(ps) && !ps[i].typ.ok() {
								untyped = true
							} else {
								typed = true
							}
						}
					}
				case t.ownPlaceholderLambda(a, param, nested):
					untyped = true
				default:
					// A `_` in a nested call's argument may be that call's,
					// whose result then types it (`run("", apply1(_ + 1))`).
					typed = true
				}
			}
			if !filled {
				typed = true
			}
		}
		if untyped && !typed {
			out = append(out, tp)
		}
	}
	if len(out) > 0 && t.mayTakeEnclosingPlaceholder(args, funcMeta, nested) {
		return nil
	}
	return out
}

// mayTakeEnclosingPlaceholder reports whether one of args, the arguments of
// a call to funcMeta, holds a `_` that may be an enclosing placeholder
// lambda's: the call is lowered in its body before it is known whose it is
// (tryRewriteAsPlaceholderLambda), so it keeps the `any` it had. That
// lowering also tries a `_` the call takes itself (`apply(compose(_ + 1,
// twice) + 0, 3)` tries `apply`'s placeholder lambda first; a slot filled by
// the call alone leaves it to the call, callOwnsPlaceholders), unless every
// enclosing placeholder lambda takes a `_` outside its calls' arguments
// (`_ + compose(_ + 1, twice)(1)`): there the call's own placeholder lambda
// (ownPlaceholderLambda, nested as for untypedLambdaTypeParams) is the call's.
func (t *galaASTTransformer) mayTakeEnclosingPlaceholder(args []callArg, funcMeta *transpiler.FunctionMetadata, nested bool) bool {
	enclosing, direct := false, true
	// A call owning each of its `_` is lowered where no placeholder lambda
	// around it takes them (hidePlaceholder).
	for sc := t.currentScope; sc != nil && !sc.hidesPlaceholder; sc = sc.parent {
		if p := sc.placeholder; p != nil {
			enclosing, direct = true, direct && p.direct
		}
	}
	if !enclosing {
		return false
	}
	return slices.ContainsFunc(args, func(a callArg) bool {
		if a.lambda.ok() || countPlaceholders(a.expr) == 0 {
			return false
		}
		pi := paramIndex(a.slot, funcMeta.ParamTypes, funcMeta.Variadic)
		return !direct || pi < 0 || !t.ownPlaceholderLambda(a, funcMeta.ParamTypes[pi], nested)
	})
}

// unboundParamLambdaExpectation masks out of expected, the type of the
// generic function parameter paramIdx a lambda fills, the parameters typed by
// a type parameter nothing but unannotated lambda parameters types
// (callCtx.untypedLambdaTypeParams). An unannotated
// lambda parameter there has no type, which is GALA-E0033, not an `any` the
// lambda's body or the call's value could not be (`val f = compose(_ + 1,
// twice)`, #1561). Its results stay as they are: the body types them. ok is
// false when no parameter is masked.
func (t *galaASTTransformer) unboundParamLambdaExpectation(expected transpiler.Type, callCtx functionCallContext, paramIdx int, open []string) (transpiler.Type, bool) {
	fm := callCtx.funcMeta
	if fm == nil || paramIdx < 0 || paramIdx >= len(fm.ParamTypes) || len(open) == 0 {
		return expected, false
	}
	return t.maskUntypedLambdaParams(fm.ParamTypes[paramIdx], expected, open)
}

// typePlaceholderFromUse gives the parameter of masked, the masked expected
// type of placeholder lambda e filling a parameter declared as declared, that
// is a bare type parameter of open the type of the parameter e's sole `_`
// fills as a whole argument of a call of a non-generic GALA function:
// `double(_)` takes an `int` (#1566). Go then infers the type parameter from
// the lambda. ok is false when there is no such use.
func (t *galaASTTransformer) typePlaceholderFromUse(e exprSrc, declared, masked transpiler.Type, open []string) (transpiler.Type, bool) {
	known := t.placeholderArgParamType(e)
	ft := t.resolveTranspilerTypeAsFuncType(masked)
	declared, _ = transpiler.UnwrapSendable(declared)
	decl := t.resolveTranspilerTypeAsFuncType(declared)
	if known == nil || ft == nil || decl == nil || len(ft.Params) != 1 || len(decl.Params) != 1 || !slices.Contains(open, decl.Params[0].String()) {
		return masked, false
	}
	return transpiler.FuncType{Params: []transpiler.Type{known}, Results: ft.Results, Inout: ft.Inout, Variadic: ft.Variadic}, true
}

// callOwnsPlaceholders reports whether e, written with count `_`
// placeholders, is a call of a generic GALA function each of whose `_` its
// arguments own (argOwnsPlaceholders): the call's own placeholders, never a
// placeholder lambda's e is (`apply(lift(_ * 3), 3)` is
// `apply(lift((x) => x * 3), 3)`), however little its type arguments are
// bound where e is lowered.
func (t *galaASTTransformer) callOwnsPlaceholders(e exprSrc, count int) bool {
	c, meta := t.calledGalaFunc(e)
	if meta == nil || len(meta.TypeParams) == 0 {
		return false
	}
	owned := 0
	for _, a := range t.callArgs(c.args, meta.ParamNames) {
		n := placeholdersOf(a)
		if n == 0 {
			continue
		}
		if !t.argOwnsPlaceholders(a, meta, n) {
			return false
		}
		owned += n
	}
	return owned > 0 && owned == count
}

// placeholdersOf is the number of `_` a, a call argument other than a
// lambda, is written with.
func placeholdersOf(a callArg) int {
	if a.lambda.ok() || !a.expr.ok() {
		return 0
	}
	return countPlaceholders(a.expr)
}

// argOwnsPlaceholders reports whether the n `_` of a, an argument of a call
// of the generic GALA function meta, are the call's own whatever slot the
// call fills: a fills a parameter of a function type over meta's type
// parameters, of one parameter for each `_`; or a is itself a call owning
// them (`compose(lift(_ * 2), twice)`). A `_` a call in a takes otherwise
// (`gen(adder(_))`) is left to the trial lowering
// (tryRewriteAsPlaceholderLambda), and so is an a that is `_` or a member of
// it (`lift(_.f)`) where it may be the function itself (chainOwnedByCall).
func (t *galaASTTransformer) argOwnsPlaceholders(a callArg, meta *transpiler.FunctionMetadata, n int) bool {
	pi := funcParamIndex(meta, a.slot)
	if a.spread || pi < 0 {
		return false
	}
	chain := isPlaceholderChain(a.expr)
	if !chain && placeholderInCallArg(a.expr) {
		return t.callOwnsPlaceholders(a.expr, n)
	}
	param, _ := transpiler.UnwrapSendable(meta.ParamTypes[pi])
	ft := t.resolveTranspilerTypeAsFuncType(param)
	if ft == nil || len(ft.Params) != n || !funcTypeParamsMentionTypeParams(ft.Params, meta.TypeParams) {
		return false
	}
	return !chain || t.chainOwnedByCall(a.expr)
}

// chainOwnedByCall reports whether e, `_` or a member chain on it filling a
// function-typed parameter of a generic call, is a placeholder lambda of
// that call's own rather than the function itself read off the `_` of a
// placeholder lambda the call is in (`pickOp(lift(_.f), op)`, where `_.f`
// is a function). It is the call's when no placeholder lambda outside binds
// `_`, or when the `_` one binds makes e a value of a known type that is no
// function, which that reading could not pass (`applyC(lift(_.Inc()), c)`,
// #1731). A call found to own its placeholders against the slot it fills is
// lowered with no placeholder's `_` in scope (lowerOwnedPlaceholderCall).
func (t *galaASTTransformer) chainOwnedByCall(e exprSrc) bool {
	s := t.bindingScope("_")
	if s == nil || s.placeholder == nil || t.placeholderHidden(s) {
		return true
	}
	outer := s.valTypes["_"]
	if outer == nil || outer.IsAny() {
		// A placeholder lambda whose `_` read different types by position
		// binds `_` as any: no reading of it is ruled out.
		return false
	}
	// A scope of its own, so the trial takes no `_` of the lambda around.
	typ := func() transpiler.Type {
		t.bindPlaceholderScope(e, outer)
		defer t.popScope()
		return t.trialArgType(e)
	}()
	if typ == nil || transpiler.IsUnusable(typ) || typ.IsAny() || t.mentionsUnboundTypeParam(typ) {
		return false
	}
	typ, _ = transpiler.UnwrapSendable(typ)
	return t.resolveTranspilerTypeAsFuncType(typ) == nil
}

// callOwnsPlaceholdersAgainst is callOwnsPlaceholders with `_` bound to
// outer, the type a placeholder lambda e is would give it: whether e's
// placeholders are its call's own is decided against that reading.
func (t *galaASTTransformer) callOwnsPlaceholdersAgainst(e exprSrc, count int, outer transpiler.Type) bool {
	t.bindPlaceholderScope(e, outer)
	defer t.popScope()
	return t.callOwnsPlaceholders(e, count)
}

// slotOwnsNoPlaceholders reports whether e, an argument written with `_`
// standing in a slot of function type ft, is a call owning each of its `_`
// judged against the `_` a placeholder lambda e would bind
// (callOwnsPlaceholdersAgainst): then e is no placeholder lambda of the
// slot's.
func (t *galaASTTransformer) slotOwnsNoPlaceholders(e exprSrc, ft transpiler.FuncType) bool {
	count := len(newPlaceholderTakes(e).index)
	if count == 0 {
		return false
	}
	return t.callOwnsPlaceholdersAgainst(e, count, placeholderScopeType(ft.Params[:min(count, len(ft.Params))]))
}

// hidePlaceholder pushes a scope for lowering a call that owns each of its
// `_`: inside another placeholder lambda's body, that lambda's `_` is not
// the one the call's own arguments are judged against (chainOwnedByCall).
// The caller pops it.
func (t *galaASTTransformer) hidePlaceholder() {
	t.pushScope()
	t.currentScope.hidesPlaceholder = true
}

// placeholderHidden reports whether a scope between the current one and s,
// the scope binding `_`, hides it (hidePlaceholder).
func (t *galaASTTransformer) placeholderHidden(s *scope) bool {
	for c := t.currentScope; c != nil && c != s; c = c.parent {
		if c.hidesPlaceholder {
			return true
		}
	}
	return false
}

// bindPlaceholderScope pushes a scope in which `_` is a placeholder of e
// typed typ, as in a placeholder lambda's body (lowerPlaceholderBody), for a
// trial; the caller pops it. It is bound without addVar, which would record
// it as a local for the LSP.
func (t *galaASTTransformer) bindPlaceholderScope(e exprSrc, typ transpiler.Type) {
	t.pushScope()
	t.currentScope.lambda, t.currentScope.placeholder = true, newPlaceholderTakes(e)
	t.currentScope.vals["_"], t.currentScope.valTypes["_"] = false, typ
}

// calledGalaFunc is the unqualified call e is and the GALA function it
// calls by a name no local shadows; a nil function when e is no such call.
func (t *galaASTTransformer) calledGalaFunc(e exprSrc) (callPat, *transpiler.FunctionMetadata) {
	c, ok := (patExpr{exprSrc: e}).callPattern()
	if !ok {
		return c, nil
	}
	name := c.head.primaryText()
	qualifier, _, _ := strings.Cut(name, ".")
	if t.shadowingScope(qualifier) != nil {
		return c, nil
	}
	return c, t.getFunction(name)
}

// isPlaceholderChain reports whether e is `_` or a chain of suffixes on it
// (`_.f`, `_.m()`).
func isPlaceholderChain(e exprSrc) bool {
	p := e.solePostfix()
	return p.ok() && p.primaryText() == "_"
}

// isBarePlaceholder reports whether e is a lone `_`.
func isBarePlaceholder(e exprSrc) bool {
	return strings.TrimSpace(e.at().sourceText()) == "_"
}

// placeholderArgParamType is the type of the parameter the sole `_` of e
// fills as a whole, positional argument of a call of a GALA function with no
// type parameters (`double(_)`), nil when there is none.
func (t *galaASTTransformer) placeholderArgParamType(e exprSrc) transpiler.Type {
	if countPlaceholders(e) != 1 {
		return nil
	}
	c, meta := t.calledGalaFunc(e)
	if meta == nil || c.hasTypeArgList() || len(meta.TypeParams) > 0 {
		return nil
	}
	for j, a := range c.args.list {
		if argName, _ := a.name(); argName != "" {
			return nil
		}
		v, err := t.argContent(a)
		if err != nil || v.spread || v.lambda.ok() || !isBarePlaceholder(v.expr) {
			continue
		}
		pi := funcParamIndex(meta, j)
		// An inout parameter's recorded type is the pointer it lowers to.
		if pi < 0 || meta.Variadic && pi == len(meta.ParamTypes)-1 || pi < len(meta.InoutParams) && meta.InoutParams[pi] {
			return nil
		}
		// A function-typed parameter may take the `_` itself, not its value.
		if p := meta.ParamTypes[pi]; p != nil && !transpiler.ContainsUnusable(p) && !t.isInterfaceType(p) && t.resolveTranspilerTypeAsFuncType(p) == nil {
			return p
		}
		return nil
	}
	return nil
}

// maskUntypedLambdaParams masks out of expected, the type of a lambda
// argument filling a parameter declared as declared, the parameters declared
// with one of open, type parameters nothing but unannotated lambda parameters
// takes (untypedLambdaTypeParams): an unannotated lambda parameter there is
// GALA-E0033. ok is false when none is masked.
func (t *galaASTTransformer) maskUntypedLambdaParams(declared, expected transpiler.Type, open []string) (transpiler.Type, bool) {
	if len(open) == 0 {
		return expected, false
	}
	declared, _ = transpiler.UnwrapSendable(declared)
	decl := t.resolveTranspilerTypeAsFuncType(declared)
	// A Sendable slot's lambda is lowered against the function it wraps.
	inner, _ := transpiler.UnwrapSendable(expected)
	ft := t.resolveTranspilerTypeAsFuncType(inner)
	if decl == nil || ft == nil || len(decl.Params) != len(ft.Params) || !funcTypeParamsMentionTypeParams(decl.Params, open) {
		return expected, false
	}
	params := slices.Clone(ft.Params)
	for i, p := range decl.Params {
		if typeMentionsTypeParam(p, open) {
			params[i] = transpiler.NilType{}
		}
	}
	return transpiler.FuncType{Params: params, Results: ft.Results, Inout: ft.Inout, Variadic: ft.Variadic}, true
}

// genericCtorLambdaExpectation masks the type parameters structCtorTypeSubst
// left unbound out of a lambda argument's expected type. A masked result is
// inferred from the lambda's body (`Gen(Make = () => 5)` is `Gen[int]`); a
// masked parameter makes strict true, so an unannotated lambda parameter only
// that type parameter could type is GALA-E0033, not Go's "undefined: T".
func (t *galaASTTransformer) genericCtorLambdaExpectation(expected transpiler.Type, callCtx functionCallContext) (adjusted transpiler.Type, strict bool) {
	unbound := callCtx.unboundStructTypeParams()
	ft := t.resolveTranspilerTypeAsFuncType(expected)
	if len(unbound) == 0 || ft == nil {
		return expected, false
	}
	return transpiler.FuncType{
		Params:   maskTypeParamResults(ft.Params, unbound),
		Results:  maskTypeParamResults(ft.Results, unbound),
		Inout:    ft.Inout,
		Variadic: ft.Variadic,
	}, funcTypeParamsMentionTypeParams(ft.Params, unbound)
}

// resolveGoFuncParamTypes resolves parameter types for a Go-defined function or
// function-typed variable using GoTypeInfo. This is used when GALA function metadata
// is not available (e.g., Go functions/vars in mixed GALA+Go packages like concurrent.Spawn).
// It checks GoTypeInfo.Functions first, then GoTypeInfo.Variables for function-typed vars.
// For bare names (from dot imports), it tries each dot-imported package as a qualifier.
func (t *galaASTTransformer) resolveGoFuncParamTypes(funcName string) []transpiler.Type {
	if t.goTypeInfo == nil {
		return nil
	}

	// Helper: extract param types from a Go function signature
	sigToParams := func(sig *transpiler.GoFuncSignature) []transpiler.Type {
		params := make([]transpiler.Type, len(sig.Params))
		for i, p := range sig.Params {
			params[i] = p.Type
		}
		return params
	}

	// Try direct lookup (qualified name like pkg.Func)
	if sig := t.goTypeInfo.GetFuncSignature(funcName); sig != nil {
		return sigToParams(sig)
	}
	// Try as a variable with function type
	if varType, ok := t.goTypeInfo.Variables[funcName]; ok {
		if ft, ok := varType.(transpiler.FuncType); ok {
			return ft.Params
		}
	}

	// For bare names, try the package being compiled — a function of its own
	// hand-written .go files — then each dot-imported package as qualifier.
	qualifiers := make([]string, 0, len(t.importManager.dotImports)+1)
	if t.packageName != "" && !strings.Contains(funcName, ".") {
		qualifiers = append(qualifiers, t.packageName)
	}
	for _, entry := range t.importManager.dotImports {
		qualifiers = append(qualifiers, entry.PkgName)
	}
	for _, qualifier := range qualifiers {
		qualName := qualifier + "." + funcName
		if sig := t.goTypeInfo.GetFuncSignature(qualName); sig != nil {
			return sigToParams(sig)
		}
		if varType, ok := t.goTypeInfo.Variables[qualName]; ok {
			if ft, ok := varType.(transpiler.FuncType); ok {
				return ft.Params
			}
		}
	}

	// For qualified calls (alias.Func), resolve the alias to the actual package name
	if parts := splitQualifiedName(funcName); len(parts) == 2 {
		alias, name := parts[0], parts[1]
		if entry, _, ok := t.importForQualifier(alias); ok && entry.PkgName != alias {
			qualName := entry.PkgName + "." + name
			if sig := t.goTypeInfo.GetFuncSignature(qualName); sig != nil {
				return sigToParams(sig)
			}
			if varType, ok := t.goTypeInfo.Variables[qualName]; ok {
				if ft, ok := varType.(transpiler.FuncType); ok {
					return ft.Params
				}
			}
		}
	}

	return nil
}

// resolveGoCallSignature resolves the full Go function/method signature of a
// call expression via goTypeInfo, covering the shapes a `val a, b = goCall()`
// binding can take: a package-qualified function (`os.ReadDir`), a method on a
// package value (`base64.StdEncoding.DecodeString`), a method on a local
// expression, and a bare dot-imported function. It is the multi-return
// counterpart of resolveGoFuncParamTypes, used so each name in a destructuring
// binding gets its corresponding return type (enabling `.Size()` etc. on the
// value component) instead of NilType.
//
// A signature the call's arguments cannot fit is not the callee. The `.Get()`
// that reads a val field through its Immutable wrapper takes no arguments, and
// must not resolve to a Go method of the field's type that happens to be named
// Get (`(*http.Client).Get(url)` returns two values).
func (t *galaASTTransformer) resolveGoCallSignature(expr ast.Expr) *transpiler.GoFuncSignature {
	callExpr, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	if sig := t.lookupGoCallSignature(callExpr); sig != nil && goCallArgsFit(sig, callExpr) {
		return sig
	}
	return nil
}

// goCallArgsFit reports whether call's arguments can be passed to sig: one per
// parameter, at least all but the last for a variadic callee, or a sole
// argument that Go spreads over several parameters (`f(g())`).
func goCallArgsFit(sig *transpiler.GoFuncSignature, call *ast.CallExpr) bool {
	args, params := len(call.Args), len(sig.Params)
	switch {
	case args == params:
		return true
	case sig.IsVariadic:
		return args >= params-1
	default:
		return spreadsSoleArg(args, params, false)
	}
}

// lookupGoCallSignature finds the Go signature a call's callee names, without
// checking the call's arguments against it (see resolveGoCallSignature).
func (t *galaASTTransformer) lookupGoCallSignature(callExpr *ast.CallExpr) *transpiler.GoFuncSignature {
	if t.goTypeInfo == nil {
		return nil
	}
	funExpr, _ := t.splitCallee(callExpr.Fun)
	switch fun := funExpr.(type) {
	case *ast.SelectorExpr:
		// A binding named like an imported package is the receiver, not the
		// package.
		if id, ok := fun.X.(*ast.Ident); ok && t.bindingScope(id.Name) == nil {
			if sig := t.goTypeInfo.GetFuncSignature(t.goQualifiedName(id.Name, fun.Sel.Name)); sig != nil {
				return sig
			}
		}
		// A method of the receiver's type, whatever expression yields it
		// (`exec.Command(...).Output()`).
		return t.goMethodSignature(t.getExprTypeNameManual(fun.X), fun.Sel.Name)
	case *ast.Ident:
		return t.lookupGoIdentSignature(fun.Name)
	}
	return nil
}

// lookupGoIdentSignature finds the Go function a bare name refers to: one of
// the package's own hand-written .go files, or of a dot import. Outside a default declared in
// another file the answer depends on the name alone, so it is kept.
func (t *galaASTTransformer) lookupGoIdentSignature(name string) *transpiler.GoFuncSignature {
	// A local binding, or a type parameter of the enclosing declaration,
	// shadows the function.
	if t.goTypeInfo == nil || t.shadowingScope(name) != nil || t.activeTypeParams[name] {
		return nil
	}
	// A default from another file resolves against its own file's dot
	// imports, not this file's (see WithForeignQualifiers).
	memo := t.loweringDefault == nil || !t.loweringDefault.foreign
	if sig, ok := t.goIdentSignatures[name]; ok && memo {
		return sig
	}
	sig := t.ownGoFuncSignature(name)
	for _, entry := range t.importManager.dotImports {
		if sig != nil {
			break
		}
		if sig = t.goTypeInfo.GetFuncSignature(entry.Path + "." + name); sig == nil {
			sig = t.goTypeInfo.GetFuncSignature(entry.PkgName + "." + name)
		}
	}
	if memo {
		if t.goIdentSignatures == nil {
			t.goIdentSignatures = make(map[string]*transpiler.GoFuncSignature)
		}
		t.goIdentSignatures[name] = sig
	}
	return sig
}

// ownGoFuncSignature finds the Go signature of a function a bare name calls in
// the package's own hand-written .go files — the declaring package's, while a
// default declared in another package is being lowered. It misses rather than
// guesses when the name is a GALA function of the package. Found by the
// package's import path the key is exact; found by its name it may be a Go
// package of the same name the file imports, so then it misses too.
func (t *galaASTTransformer) ownGoFuncSignature(name string) *transpiler.GoFuncSignature {
	pkg := t.packageName
	if t.loweringForeignDefault() {
		pkg = t.loweringDefault.src.pkg
	}
	if pkg == "" {
		return nil
	}
	key := pkg + "." + name
	if !t.loweringForeignDefault() {
		key = t.ownGoKey(name)
	}
	sig := t.goTypeInfo.GetFuncSignature(key)
	if sig == nil {
		return nil
	}
	if _, isGala := t.unshadowedFunctionByName(name); isGala {
		return nil
	}
	if key != pkg+"."+name {
		return sig // by import path: exact
	}
	for _, entry := range t.importManager.All() {
		if entry.PkgName == pkg && !t.galaPkgPaths[entry.Path] {
			return nil
		}
	}
	return sig
}

// splitCallFunTypeArgs separates a call's function expression from any explicit
// type arguments written at the call site, so `go_interop.MapGet[string, int]`
// resolves against the same signature lookup as the bare `go_interop.MapGet`
// while the type arguments stay available for instantiation.
func splitCallFunTypeArgs(fun ast.Expr) (ast.Expr, []ast.Expr) {
	switch idx := fun.(type) {
	case *ast.IndexExpr:
		return idx.X, []ast.Expr{idx.Index}
	case *ast.IndexListExpr:
		return idx.X, idx.Indices
	}
	return fun, nil
}

// splitCallee is splitCallFunTypeArgs for the callee of a call as lowered,
// where the index of a function read from a slice, array or map (`ps[0](x)`,
// operandElement) is no type argument.
func (t *galaASTTransformer) splitCallee(fun ast.Expr) (ast.Expr, []ast.Expr) {
	if t.marked(ast.Unparen(fun), operandElement) {
		return fun, nil
	}
	return splitCallFunTypeArgs(fun)
}

// resolveGoCallReturnTypes resolves a Go call's return types with the callee's
// own type parameters instantiated to whatever the call binds them to. A
// generic callee's recorded signature still names its declared type parameters
// (`func MapGet[K comparable, V any](m map[K]V, k K) (V, bool)` returns `V`), so
// every consumer that writes a return type down — rather than merely passing it
// along — must go through here or it emits an identifier the user never wrote.
func (t *galaASTTransformer) resolveGoCallReturnTypes(expr ast.Expr) []transpiler.Type {
	callExpr, ok := expr.(*ast.CallExpr)
	if !ok {
		return nil
	}
	// A Go call whose arguments sequencing evaluated into temporaries is
	// the call of a function literal (sequenceGoResults): its results are
	// those the Go call was lifted with, not the literal's spelled types.
	if _, sequenced := callExpr.Fun.(*ast.FuncLit); sequenced {
		if types := t.goCallResults(callExpr); types != nil {
			return types
		}
	}
	sig := t.resolveGoCallSignature(callExpr)
	if sig == nil {
		sig = t.declaredGoResultsSignature(callExpr)
	}
	if sig == nil {
		return nil
	}
	return t.instantiateGoSignatureReturns(sig, callExpr.Args, t.callSiteTypeArgs(callExpr), callExpr.Ellipsis != token.NoPos)
}

// callSiteTypeArgs converts a call's explicit type arguments to transpiler types.
func (t *galaASTTransformer) callSiteTypeArgs(callExpr *ast.CallExpr) []transpiler.Type {
	_, typeArgExprs := t.splitCallee(callExpr.Fun)
	if len(typeArgExprs) == 0 {
		return nil
	}
	typeArgs := make([]transpiler.Type, 0, len(typeArgExprs))
	for _, ta := range typeArgExprs {
		typeArgs = append(typeArgs, t.astTypeToTranspilerType(ta))
	}
	return typeArgs
}

// splitQualifiedName splits "pkg.Name" into ["pkg", "Name"], or returns nil for bare names.
func splitQualifiedName(name string) []string {
	for i, c := range name {
		if c == '.' {
			return []string{name[:i], name[i+1:]}
		}
	}
	return nil
}

// withoutKeys is subst without the type parameters drop holds.
func withoutKeys(subst typeSubstMap, drop map[string]transpiler.Type) typeSubstMap {
	if len(drop) == 0 {
		return subst
	}
	out := make(typeSubstMap, len(subst))
	for tp, typ := range subst {
		if _, dropped := drop[tp]; !dropped {
			out[tp] = typ
		}
	}
	return out
}

// hasOwnByNameType reports whether expr, an argument passed by name to a
// parameter of type weakSlot (with the bindings only untyped constants made),
// has a type of its own rather than one the slot gives it: an untyped constant
// (weak, see constThunkArg), or an expression whose type stays what it is
// against the slot (`x64`, `x64 + 1`). One the slot types is not: an if,
// match or lambda, and an expression its constants alone type, which takes
// the slot's type when lowered against it (`id(1)` against a float64 slot);
// against its own default type it keeps the binding either way. The
// lowerings are trials: what they record, and any scoped state a failed one
// leaves, is undone.
func (t *galaASTTransformer) hasOwnByNameType(expr exprSrc, weakSlot transpiler.Type) bool {
	if t.needsExpectedType(expr) {
		return false
	}
	restore := t.captureScopedState()
	undo := t.snapshotTrialLowering()
	defer func() {
		undo()
		restore()
	}()
	lowered, err := t.lowerExpr(expr)
	if err != nil {
		return false
	}
	return t.ownByNameType(expr, lowered, weakSlot)
}

// hasOwnLoweredByNameType is hasOwnByNameType for expr already lowered, as
// lowered: only its lowering against the slot is a trial.
func (t *galaASTTransformer) hasOwnLoweredByNameType(expr exprSrc, lowered ast.Expr, weakSlot transpiler.Type) bool {
	if t.needsExpectedType(expr) {
		return false
	}
	restore := t.captureScopedState()
	undo := t.snapshotTrialLowering()
	defer func() {
		undo()
		restore()
	}()
	return t.ownByNameType(expr, lowered, weakSlot)
}

// ownByNameType is hasOwnByNameType's test of expr, lowered on its own as
// lowered, inside a trial.
func (t *galaASTTransformer) ownByNameType(expr exprSrc, lowered ast.Expr, weakSlot transpiler.Type) bool {
	if t.isUntypedConstArg(lowered) {
		return true
	}
	switch e := ast.Unparen(lowered).(type) {
	case *ast.FuncLit:
		return false
	case *ast.CallExpr:
		if _, lit := ast.Unparen(e.Fun).(*ast.FuncLit); lit {
			return false
		}
	}
	typ := t.probeExprType(lowered)
	if transpiler.ContainsUnusable(typ) || typ.IsAny() || t.mentionsUnboundTypeParam(typ) {
		return false
	}
	// Against the slot's result, an expression the slot types takes it.
	ft := t.resolveTranspilerTypeAsFuncType(weakSlot)
	if ft == nil || len(ft.Results) != 1 {
		return false
	}
	want := ft.Results[0]
	if against, err := t.lowerAgainst(expr, slot{typ: want}, false); err == nil {
		if got := t.probeExprType(against); got.String() == want.String() && got.String() != typ.String() {
			return false
		}
	}
	return true
}

// byNameValueType is R where a value filling the slot s (`func() R`) by name can
// be lowered against R, and nil elsewhere.
func (t *galaASTTransformer) byNameValueType(s slot) transpiler.Type {
	ft, isFunc := s.typ.(transpiler.FuncType)
	// A result naming an enclosing declaration's type parameter can be
	// spelled; one nothing binds cannot. In an open slot a type parameter
	// may be the callee's, left to Go, though it is spelled like an
	// enclosing one, and `any` anywhere in it is a placeholder: those keep
	// the slot, unless the slot says its type parameters are all the
	// enclosing declaration's (enclosingTypeParams).
	if !isFunc || len(ft.Params) != 0 || len(ft.Results) != 1 || transpiler.IsUnusable(ft.Results[0]) || t.mentionsUnboundTypeParam(ft.Results[0]) {
		return nil
	}
	result := ft.Results[0]
	if s.open && !s.enclosingTypeParams && (t.hasTypeParams(result) || typeNameMatches(result, func(name string) bool { return name == "any" })) {
		return nil
	}
	// Only a value that is no function is taken as the thunk's value, and
	// such a value never fills an R that is a function type: it is lowered
	// against the slot, where an argument may be a by-name value that makes
	// it R (rebindByNameArgTypeParams).
	if t.resolveTranspilerTypeAsFuncType(result) != nil {
		return nil
	}
	return result
}

// byNameCallValue lowers e, an argument in a by-name slot s (`func() R`), as
// the thunk's value when it is a call: against R, so a type argument the call
// takes from its slot is R's (`zero()` is `zero[int]()`, not a
// `zero[func() int]()` passed as the function), and reports whether it did.
// A call whose value is a function even against R (`mkThunk()`) is the
// function itself, lowered against the slot as before; so is anything that
// fails against R. byName and nilFunc are transformArgument's: a Go-results
// thunk and a `nil` are never lowered here.
func (t *galaASTTransformer) byNameCallValue(e exprSrc, s slot, byName *goResultsBody, nilFunc bool) (ast.Expr, bool) {
	if byName != nil || nilFunc {
		return nil, false
	}
	result := t.byNameValueType(s)
	if result == nil {
		return nil, false
	}
	// Through parentheses: `(zero())` is the call.
	call := e
	for f := t.classifyExpr(call); f.grouped.ok(); f = t.classifyExpr(call) {
		call = f.grouped
	}
	p := call.solePostfix()
	if !p.ok() || p.hasCases() {
		return nil, false
	}
	var buf [4]suffixSrc
	suffixes := p.appendSuffixes(buf[:0])
	if len(suffixes) == 0 || suffixes[len(suffixes)-1].opener() != "(" {
		return nil, false
	}
	restore := t.captureScopedState()
	undo := t.snapshotTrialLowering()
	temps := t.tempVarCount
	expr, err := t.lowerAgainst(e, slot{typ: result}, false)
	if err == nil {
		if typ := t.getExprTypeName(expr); !transpiler.ContainsUnusable(typ) && t.resolveTranspilerTypeAsFuncType(typ) == nil {
			return expr, true
		}
	}
	// A function value after all, or a failure: lowered as before, with the
	// temporaries it numbers as before.
	undo()
	restore()
	t.tempVarCount = temps
	return nil, false
}

// unboundTypeParams is the type parameters among typeParams bindings leaves
// out.
func unboundTypeParams(typeParams []string, bindings typeSubstMap) []string {
	var out []string
	for _, tp := range typeParams {
		if _, bound := bindings[tp]; !bound {
			out = append(out, tp)
		}
	}
	return out
}

// isNamedReceiver reports whether receiver's type arguments are those a
// declaration spells, not ones some call left open: a name in scope (a
// parameter, a val or a var, a package-level one included), a member of
// one, the val of an imported package read through its Immutable
// (`lib.Origin.Get()`), or what a method of one returns (`b.cellOf()`,
// `b.cell.Get()`). A method lowered as a Go method call is not generic: its
// result is its declared type on the receiver's type arguments. A generic
// method, lowered as a function call, is no such receiver.
func (t *galaASTTransformer) isNamedReceiver(receiver ast.Expr) bool {
	switch e := ast.Unparen(receiver).(type) {
	case *ast.Ident:
		return t.isVal(e.Name) || t.isVar(e.Name)
	case *ast.SelectorExpr:
		return t.isNamedReceiver(e.X)
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			return false
		}
		if member, isMember := sel.X.(*ast.SelectorExpr); isMember && sel.Sel.Name == "Get" && len(e.Args) == 0 {
			if q, ok := member.X.(*ast.Ident); ok && t.importManager.IsPackage(q.Name) && t.shadowingScope(q.Name) == nil {
				return true
			}
		}
		return t.isNamedReceiver(sel.X)
	}
	return false
}

// receiverArgsRespelled reports whether substituting bindings into typ, a
// slot type its receiver's type arguments already went into, rewrites those
// once more: a receiver type argument naming one of the receiver type's own
// parameters elsewhere (`Cell[Option[T]]`, `Pair[B, A]`) is substituted
// again. Such a slot type is not the enclosing declaration's.
func (t *galaASTTransformer) receiverArgsRespelled(typ, substituted transpiler.Type, bindings typeSubstMap, recvTypeParams []string) bool {
	drop := make(map[string]transpiler.Type, len(recvTypeParams))
	for _, tp := range recvTypeParams {
		drop[tp] = nil
	}
	return t.substituteTranspilerTypeParams(typ, withoutKeys(bindings, drop)).String() != substituted.String()
}

// mentionsGalaGoUntypedConst reports whether expr names an untyped constant
// declared in the Go files of a GALA package, its own (`Limit` for `const
// Limit = 10`) or an imported one (`lib.Limit`), which isUntypedConstArg
// cannot tell from a typed value: its type is the constant's default, though
// Go types it by where it goes. A field (`cfg.Limit`) or a key is no such
// reference.
func (t *galaASTTransformer) mentionsGalaGoUntypedConst(expr ast.Expr) bool {
	if t.goTypeInfo == nil || len(t.goTypeInfo.UntypedConstants) == 0 {
		return false
	}
	found := false
	var visit func(n ast.Node) bool
	visit = func(n ast.Node) bool {
		if found {
			return false
		}
		switch e := n.(type) {
		case *ast.SelectorExpr:
			if q, ok := e.X.(*ast.Ident); ok && t.shadowingScope(q.Name) == nil {
				if entry, isGala, ok := t.importForQualifier(q.Name); ok && isGala && t.goTypeInfo.UntypedConstants[entry.PkgName+"."+e.Sel.Name] {
					found = true
					return false
				}
			}
			ast.Inspect(e.X, visit)
			return false
		case *ast.KeyValueExpr:
			ast.Inspect(e.Value, visit)
			return false
		case *ast.Ident:
			if t.goTypeInfo.UntypedConstants[t.packageName+"."+e.Name] && t.shadowingScope(e.Name) == nil {
				found = true
			}
		}
		return !found
	}
	ast.Inspect(expr, visit)
	return found
}

// checkSlotTypedByNameCalls reports GALA-E0067 for a method type parameter
// nothing binds that a by-name parameter's result names, when the argument
// there is a call only that result could type (`c.Lazy(zero())`): its type
// argument would be the whole `func() U` and its value a nil function
// passed as the thunk. typeSubst holds what the arguments and the slot the
// call fills bound; args are the arguments as lowered, one per slot, and
// nonBinding those the deferred flush found to bind nothing, each judged
// against openWhenLowered, the type parameters open when it was lowered. A type
// parameter another parameter names, filled or left
// to its default, is Go's to infer from that argument (an `any` value, a
// typed lambda): only one nothing else can bind is reported. A parameter left
// to its default, and a lambda, placeholder lambda or partial function whose
// types the open slot gives it, bind nothing (bindsAsTyped). A variadic by-name
// parameter (`fs ...func() U`, recorded by element) is one for each argument.
func (t *galaASTTransformer) checkSlotTypedByNameCalls(c callSrc, methodMeta *transpiler.MethodMetadata, typeMeta *transpiler.TypeMetadata, recvTypeArgTypes []transpiler.Type, slots []argSrc, args []ast.Expr, nonBinding map[int]bool, openWhenLowered map[int][]string, typeSubst typeSubstMap) error {
	unbound := unboundTypeParams(methodMeta.TypeParams, typeSubst)
	if len(unbound) == 0 {
		return nil
	}
	// Which type parameters a parameter names is read off its declared type,
	// where the method's own are spelled apart from the receiver's (unlike
	// once a receiver type argument spelled `U` went in).
	missing := slices.Clone(unbound)
	named := map[string]bool{}
	for i := range slots {
		pi := methodParamIndex(methodMeta, i)
		if pi < 0 {
			continue
		}
		declared := methodMeta.ParamTypes[pi]
		param := t.substituteConcreteTypes(declared, typeMeta.TypeParams, recvTypeArgTypes)
		if t.slotTypedByNameResult(param, slots[i]) != nil {
			if ft := t.resolveTranspilerTypeAsFuncType(unwrapValueMarkers(declared)); ft != nil && len(ft.Results) == 1 {
				for _, tp := range missing {
					if typeMentionsTypeParam(ft.Results[0], []string{tp}) {
						named[tp] = true
					}
				}
			}
			continue
		}
		// A parameter left to its default binds nothing here (`None()` in
		// an `Option[U]` one), nor does an argument whose types its open slot
		// gives it.
		if !slots[i].ok() {
			continue
		}
		var lowered ast.Expr
		if i < len(args) {
			lowered = args[i]
		}
		open, seen := openWhenLowered[i]
		if !seen {
			open = unbound
		}
		if v, err := t.argContent(slots[i]); err != nil || nonBinding[i] || !t.bindsAsTyped(v, declared, open, lowered) {
			continue
		}
		missing = slices.DeleteFunc(missing, func(tp string) bool { return typeMentionsTypeParam(unwrapValueMarkers(declared), []string{tp}) })
	}
	resolved := make(map[string]transpiler.Type)
	var unresolved []string
	for _, tp := range methodMeta.TypeParams {
		if typ, ok := typeSubst[tp]; ok {
			resolved[tp] = typ
		} else if named[tp] && slices.Contains(missing, tp) {
			unresolved = append(unresolved, tp)
		}
	}

	if len(unresolved) == 0 {
		return nil
	}
	line, col := c.anchor().start()
	recv := receiverSubst(typeMeta.TypeParams, recvTypeArgTypes)
	return t.uninferredTypeArgErrorNamed(line, col, c.methodCallName(methodMeta.Name), valueYields(methodMeta.ReturnType), methodMeta.TypeParams, resolved, unresolved, recv)
}

// slotTypedByNameResult is the result R of param, a by-name parameter
// (`func() R`, Sendable or not), when arg fills it with a call only R could
// type (slotTypedGenericCall); nil otherwise, and for a slot left to its
// default.
func (t *galaASTTransformer) slotTypedByNameResult(param transpiler.Type, arg argSrc) transpiler.Type {
	if !arg.ok() {
		return nil
	}
	ft := t.resolveTranspilerTypeAsFuncType(unwrapValueMarkers(param))
	if ft == nil || len(ft.Params) != 0 || len(ft.Results) != 1 {
		return nil
	}
	v, err := t.argContent(arg)
	if err != nil || v.lambda.ok() || v.spread || !t.slotTypedGenericCall(v.expr) {
		return nil
	}
	return ft.Results[0]
}

// slotTypedGenericCall reports whether e, through parentheses, is a call
// without type arguments of a generic GALA function or method of no
// parameters that returns one of its type parameters (`zero()`,
// `c.zeroM()`): only the slot it fills can type it.
func (t *galaASTTransformer) slotTypedGenericCall(e exprSrc) bool {
	for f := t.classifyExpr(e); f.grouped.ok(); f = t.classifyExpr(e) {
		e = f.grouped
	}
	p := e.solePostfix()
	if !p.ok() || p.hasCases() {
		return false
	}
	var buf [4]suffixSrc
	suffixes := p.appendSuffixes(buf[:0])
	var fm *transpiler.FunctionMetadata
	var ok bool
	switch {
	case p.primaryIdent() == "" || t.shadowingScope(p.primaryIdent()) != nil:
	case len(suffixes) == 1 && suffixes[0].opener() == "(":
		fm, ok = t.functionByName(p.primaryIdent())
	case len(suffixes) == 2 && suffixes[1].opener() == "(":
		if sel, _, isMember := suffixes[0].member(); isMember {
			fm, ok = t.functionForQualifier(p.primaryIdent(), sel)
		}
	}
	if ok {
		return len(fm.TypeParams) > 0 && len(fm.ParamTypes) == 0 && fm.ReturnType != nil && slices.Contains(fm.TypeParams, fm.ReturnType.String())
	}
	return t.slotTypedGenericMethodCall(p, suffixes)
}

// slotTypedGenericMethodCall is slotTypedGenericCall for a method call: p,
// with suffixes, ends in `.m()` where m is a generic method of no
// parameters, written without type arguments, returning one of its own type
// parameters (`Cell(2).zeroM()`). The receiver is lowered as a trial to
// find its type.
func (t *galaASTTransformer) slotTypedGenericMethodCall(p postfixSrc, suffixes []suffixSrc) bool {
	n := len(suffixes)
	if n < 2 || suffixes[n-1].opener() != "(" || len(suffixes[n-1].args().list) != 0 {
		return false
	}
	method, _, isMember := suffixes[n-2].member()
	if !isMember {
		return false
	}
	restore := t.captureScopedState()
	undo := t.snapshotTrialLowering()
	temps := t.tempVarCount
	defer func() {
		undo()
		restore()
		t.tempVarCount = temps
	}()
	var recv ast.Expr
	var err error
	if n == 2 {
		recv, err = t.lowerPrimaryOf(p)
	} else {
		recv, err = t.lowerSuffixes(p, suffixes[:n-2])
	}
	if err != nil {
		return false
	}
	recvType := t.getExprTypeName(recv)
	if ptr, isPtr := recvType.(transpiler.PointerType); isPtr {
		recvType = ptr.Elem
	}
	if transpiler.IsUnusableOrAny(recvType) {
		return false
	}
	typeMeta, _ := t.getTypeMetaResolved(strings.TrimPrefix(recvType.BaseName(), "*"))
	if typeMeta == nil {
		return false
	}
	mm, ok := typeMeta.Methods[method]
	return ok && len(mm.TypeParams) > 0 && len(mm.ParamTypes) == 0 && mm.ReturnType != nil && slices.Contains(mm.TypeParams, mm.ReturnType.String())
}

// lowerDeferredByName lowers v, the by-name argument at slot i the generic
// method pre-pass set aside (a call only its slot's result can type), against
// what typeSubst binds now: its slot is open only for a method type
// parameter it names that is still unbound. view is the default-to-any view
// of typeSubst the method's other arguments are lowered against; nargs is
// the call's argument count (see isTryThunkArg).
func (t *galaASTTransformer) lowerDeferredByName(methodMeta *transpiler.MethodMetadata, typeMeta *transpiler.TypeMetadata, i int, v argValue, nargs int, view func() typeSubstMap, typeSubst typeSubstMap) (ast.Expr, error) {
	ctx := t.buildMethodCallContext(methodMeta, view(), false)
	if typeMeta != nil {
		ctx.recvTypeParams = typeMeta.TypeParams
	}
	expectedType := t.expectedArgType(ctx, i, false)
	open := false
	pi := methodParamIndex(methodMeta, i)
	if pi >= 0 {
		open = typeMentionsTypeParam(methodMeta.ParamTypes[pi], unboundTypeParams(methodMeta.TypeParams, typeSubst))
	}
	return t.lowerArg(v, slot{typ: expectedType, open: open, settledResult: t.methodSettledResult(methodMeta, typeMetaParams(typeMeta), nil, pi), tryThunk: isTryThunkArg(ctx, nargs, pi, false, expectedType)}, false)
}

// typeMetaParams is meta's type parameters, none for a nil meta.
func typeMetaParams(meta *transpiler.TypeMetadata) []string {
	if meta == nil {
		return nil
	}
	return meta.TypeParams
}

// bindsAsTyped reports whether v, the argument for a parameter declared as
// param, has types of its own that may bind the method's type parameters
// still unbound: not a lambda with an untyped parameter where param's
// function type names one of unbound (its type is the `any` the open slot
// gave it), nor a placeholder lambda (`_ + 1`) or a partial function filling
// such a function-typed parameter. lowered is v as lowered, nil when not yet:
// one that is no function literal (`adder(_ + 1)`, `xs.Map(_ * 2)`) is a
// call whose placeholder belongs to it.
func (t *galaASTTransformer) bindsAsTyped(v argValue, param transpiler.Type, unbound []string, lowered ast.Expr) bool {
	param = unwrapValueMarkers(param)
	if v.expr.ok() {
		for f := t.classifyExpr(v.expr); f.grouped.ok(); f = t.classifyExpr(v.expr) {
			v.expr = f.grouped
		}
	}
	if lowered != nil {
		lowered = ast.Unparen(lowered)
	}
	ft := t.resolveTranspilerTypeAsFuncType(param)
	opens := func(k int) bool {
		return ft == nil || k >= len(ft.Params) || typeMentionsTypeParam(ft.Params[k], unbound)
	}
	lambda := v.lambda
	if !lambda.ok() && v.expr.ok() {
		lambda = t.lambdaIn(v.expr)
	}
	if lambda.ok() {
		for k, p := range lambda.params() {
			if !p.typ.ok() && opens(k) {
				return false
			}
		}
		return true
	}
	if !v.expr.ok() || ft == nil {
		return true
	}
	if _, isLit := lowered.(*ast.FuncLit); (lowered == nil || isLit) && (t.barePartial(v.expr).ok() || t.isPlaceholderLambdaArg(v.expr, param)) {
		return !slices.ContainsFunc(ft.Params, func(p transpiler.Type) bool { return typeMentionsTypeParam(p, unbound) })
	}
	return true
}
