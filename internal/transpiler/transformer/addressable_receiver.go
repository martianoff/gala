package transformer

import (
	"fmt"
	"go/ast"
	"go/token"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// Go calls a pointer-receiver method (`func (u *URL) String()`) only on an
// addressable operand. A package-level val is read through Get(), which
// returns a copy — a call result, not addressable — and the same holds for an
// immutable field (`w.link.Get()`), any other call result and a composite
// literal. A local val is a plain Go variable Go could address, but calling a
// mutating method on it in place would change the val, so it counts as not
// addressable too (isAddressable).
//
// Such a receiver is handed to a method that only reads it as
// `std.AddrOfCopy(recv)`: a pointer to a fresh copy.
//
// A method that can mutate its receiver (see pointerMethodMutates) would
// change only that copy, and the change would be lost, so such a call is
// GALA-E0110. A value that must not be copied (see noCopyReason) is rejected
// with GALA-E0053 whatever the method: on a copy, a Mutex locks nothing.

// addressableReceiver returns the receiver to select `method` on. It is recv
// itself unless the method has a pointer receiver and recv is not
// addressable, in which case it is recv wrapped in std.AddrOfCopy — or
// GALA-E0053 when the receiver's type must not be copied, or GALA-E0110 when
// the method can mutate its receiver. line and col locate the method name.
func (t *galaASTTransformer) addressableReceiver(recv ast.Expr, recvType transpiler.Type, method string, line, col int) (ast.Expr, error) {
	if !t.hasPointerReceiverMethod(recvType, method) {
		return t.sealPlainValPath(recv), nil
	}
	// An inout receiver is lent a place, never a copy (GALA-E0114).
	if _, meta, _, _ := t.receiverTypeInfo(recvType); meta != nil {
		if err := t.checkInoutReceiver(recv, recvType, meta.Methods[method], line, col); err != nil {
			return nil, err
		}
	}
	if t.isAddressable(recv) {
		return t.sealPlainValPath(recv), nil
	}
	return t.addressedCopy(recv, recvType, method, line, col)
}

// loweredMethodReceiver returns the receiver argument of a call of a method
// lowered to a function that takes its receiver as the first argument (see
// emitGenericMethodFreeFunc). Go takes the address of an addressable operand
// only for a method call, so a pointer-receiver method called on a value gets
// `&recv` when recv is addressable, and otherwise an addressed copy (or
// GALA-E0053) as addressableReceiver gives a method call. A receiver that is
// a pointer already is passed as it is to a pointer-receiver method, and as
// its pointee to a value-receiver method: Go dereferences a pointer for a
// method call, but not for an argument.
func (t *galaASTTransformer) loweredMethodReceiver(recv ast.Expr, recvType transpiler.Type, m *transpiler.MethodMetadata, method string, line, col int) (ast.Expr, error) {
	if m == nil {
		return recv, nil
	}
	if !m.PointerReceiver {
		return t.derefPointer(recv, recvType), nil
	}
	if _, _, _, isValue := t.receiverTypeInfo(recvType); !isValue {
		return recv, nil
	}
	if err := t.checkInoutReceiver(recv, recvType, m, line, col); err != nil {
		return nil, err
	}
	if t.isAddressable(recv) {
		return &ast.UnaryExpr{Op: token.AND, X: t.sealPlainValPath(recv)}, nil
	}
	return t.addressedCopy(recv, recvType, method, line, col)
}

// derefPointer is `*expr` when typ is a pointer (`x` for `&x`), and expr
// otherwise.
func (t *galaASTTransformer) derefPointer(expr ast.Expr, typ transpiler.Type) ast.Expr {
	if _, isPtr := typ.(transpiler.PointerType); !isPtr {
		return expr
	}
	if addr, ok := expr.(*ast.UnaryExpr); ok && addr.Op == token.AND {
		return addr.X
	}
	return t.markDeref(&ast.StarExpr{X: expr})
}

// loweredReceiverType is the type of the receiver argument
// loweredMethodReceiver gives m: a pointer to a value for a pointer receiver,
// the pointee of a pointer for a value receiver.
func loweredReceiverType(recvType transpiler.Type, m *transpiler.MethodMetadata) transpiler.Type {
	ptr, isPtr := recvType.(transpiler.PointerType)
	switch {
	case m.PointerReceiver && !isPtr:
		return transpiler.PointerType{Elem: recvType}
	case !m.PointerReceiver && isPtr:
		return ptr.Elem
	}
	return recvType
}

// addressedCopy hands recv, a value that cannot be addressed, to a
// pointer-receiver method as `std.AddrOfCopy(recv)`, or reports GALA-E0053
// when its type must not be copied, or GALA-E0110 when the method can mutate
// its receiver.
func (t *galaASTTransformer) addressedCopy(recv ast.Expr, recvType transpiler.Type, method string, line, col int) (ast.Expr, error) {
	if typeName, why := t.noCopyWhy(recvType); why != "" {
		return nil, galaerr.NewCodedSemanticError(
			galaerr.CodeNoCopyReceiverCopied,
			line, col,
			fmt.Sprintf("cannot call %s on this %s: it cannot be addressed here, so the call would run on a copy, and %s", method, typeName, why),
			"declare it with `var`, or hold a pointer (`&T{...}`)",
		)
	}
	if t.pointerMethodMutates(recvType, method) {
		return nil, mutatingCallOnCopyError(method, false, recvType, line, col)
	}
	return &ast.CallExpr{
		Fun:  t.stdIdent(transpiler.FuncAddrOfCopy),
		Args: []ast.Expr{recv},
	}, nil
}

// noCopyWhy names typ's base type and says why a value of typ must not be
// copied ("sync.Mutex must not be copied", "Guarded contains sync.Mutex,
// which must not be copied"); why is "" when copying it is fine.
func (t *galaASTTransformer) noCopyWhy(typ transpiler.Type) (typeName, why string) {
	reason := t.noCopyReason(typ, make(map[string]bool))
	if reason == "" {
		return "", ""
	}
	typeName = receiverBase(typ).String()
	if reason == typeName {
		return typeName, fmt.Sprintf("%s must not be copied", reason)
	}
	return typeName, fmt.Sprintf("%s contains %s, which must not be copied", typeName, reason)
}

// receiverBase strips a generic instantiation to its base type.
func receiverBase(typ transpiler.Type) transpiler.Type {
	if gen, ok := typ.(transpiler.GenericType); ok {
		return gen.Base
	}
	return typ
}

// receiverTypeInfo resolves a value (non-pointer) receiver type to its GALA
// metadata and its Go type data; either may be nil. A Go type's package NAME
// can match a GALA package (io/fs's `fs.X` beside GALA's `fs.X`), so a type
// known to be Go gets no GALA metadata, and callers consult the GALA metadata
// first when both are found. ok is false for a pointer or any other type that
// is not a named value type.
func (t *galaASTTransformer) receiverTypeInfo(typ transpiler.Type) (base transpiler.Type, meta *transpiler.TypeMetadata, goData *transpiler.GoTypeData, ok bool) {
	if typ == nil || transpiler.IsUnusable(typ) {
		return nil, nil, nil, false
	}
	base = receiverBase(typ)
	switch base.(type) {
	case transpiler.NamedType, transpiler.BasicType:
	default:
		return nil, nil, nil, false // a pointer already addresses its target
	}
	named, isNamed := base.(transpiler.NamedType)
	if !isNamed || !t.isGoTyped(named) {
		meta = t.getTypeMeta(base.BaseName())
	}
	// The Go-declared methods of a GALA type are filed apart from Go types,
	// whose key they may share (see GoTypeInfo.GalaTypeMethods).
	if meta != nil {
		goData = t.galaTypeGoMethods(meta)
	}
	if goData == nil {
		goData = t.goTypeInfo.GetTypeData(t.goTypeLookupName(base))
	}
	return base, meta, goData, true
}

// noCopyReason names the type that makes a value of typ unsafe to copy, or
// returns "" (the rule is go vet's copylocks; see the analyzer's
// noCopyReason). A Go type carries the answer in its type data, computed with
// go/types over all its fields, unexported ones included; that answer is taken
// even when GALA metadata was synthesized for the same type (a Go struct of a
// mixed package), because the synthesized field list holds exported fields
// only. A GALA struct is unsafe when *T has Lock() and Unlock() and T lacks
// one of them, when it is named noCopy, or when it has such a field — through
// struct fields only, with a generic struct's type arguments substituted, not
// through pointers, slices, maps or collections. seen guards a recursive
// struct.
func (t *galaASTTransformer) noCopyReason(typ transpiler.Type, seen map[string]bool) string {
	base, meta, goData, ok := t.receiverTypeInfo(typ)
	switch {
	case !ok:
		return ""
	case goData != nil && goData.NoCopy != "":
		return goData.NoCopy
	case meta == nil || seen[typ.String()]:
		return ""
	}
	seen[typ.String()] = true
	if meta.Name == "noCopy" || isPointerOnlyLocker(meta) || isPointerOnlyGoLocker(goData) {
		return base.String()
	}
	typeArgs := make(map[string]transpiler.Type, len(meta.TypeParams))
	if gen, isGeneric := typ.(transpiler.GenericType); isGeneric && len(gen.Params) == len(meta.TypeParams) {
		for i, name := range meta.TypeParams {
			typeArgs[name] = gen.Params[i]
		}
	}
	for _, field := range meta.FieldNames {
		fieldType := meta.Fields[field]
		if arg, isParam := typeArgs[fieldType.String()]; isParam {
			fieldType = arg
		}
		if reason := t.noCopyReason(fieldType, seen); reason != "" {
			return reason
		}
	}
	return ""
}

// isPointerOnlyLocker reports whether *T has niladic Lock() and Unlock()
// methods and T lacks one of them (go vet's sync.Locker test): a GALA type
// that locks through its own address.
func isPointerOnlyLocker(typeMeta *transpiler.TypeMetadata) bool {
	pointerOnly := false
	for _, name := range []string{"Lock", "Unlock"} {
		m := typeMeta.Methods[name]
		if m == nil || len(m.ParamTypes) != 0 || transpiler.HasResult(m.ReturnType) {
			return false
		}
		pointerOnly = pointerOnly || m.PointerReceiver
	}
	return pointerOnly
}

// isPointerOnlyGoLocker is isPointerOnlyLocker for the Lock and Unlock a
// hand-written .go file declares on a GALA type (GoKindMethodsOnly).
func isPointerOnlyGoLocker(goData *transpiler.GoTypeData) bool {
	if goData == nil || goData.Kind != transpiler.GoKindMethodsOnly {
		return false
	}
	pointerOnly := false
	for _, name := range []string{"Lock", "Unlock"} {
		sig := goData.Methods[name]
		if sig == nil || len(sig.Params) != 0 || len(sig.Returns) != 0 {
			return false
		}
		pointerOnly = pointerOnly || goData.PointerMethods[name]
	}
	return pointerOnly
}

// hasPointerReceiverMethod reports whether `method` is declared on *T only,
// for a value (non-pointer) receiver type T — a GALA type, or a Go type from
// the analyzer's Go type info. Methods lowered to free functions (a method
// with its own type parameters, or one flagged IsGeneric) take their receiver
// as an ordinary argument and are left to loweredMethodReceiver.
func (t *galaASTTransformer) hasPointerReceiverMethod(recvType transpiler.Type, method string) bool {
	_, meta, goData, _ := t.receiverTypeInfo(recvType)
	if meta != nil {
		if m := meta.Methods[method]; m != nil {
			return m.PointerReceiver && !m.IsGeneric && len(m.TypeParams) == 0
		}
	}
	return goData != nil && goData.PointerMethods[method]
}

// receiverAddressed reports whether a call or method value of method on a
// receiver of type typ takes the receiver's address: method is declared on
// *T only, for a typ of T. known is false when typ's methods are unknown (typ
// unresolved, or not found by name); a pointer, function or interface value
// is known and taken as it is.
func (t *galaASTTransformer) receiverAddressed(typ transpiler.Type, method string) (takes, known bool) {
	if transpiler.IsUnusable(typ) {
		return false, false
	}
	_, meta, goData, named := t.receiverTypeInfo(typ)
	switch {
	case !named:
		return false, true
	case meta == nil && goData == nil:
		return false, false
	}
	return t.hasPointerReceiverMethod(typ, method), true
}

// isAddressable reports whether Go can take the address of expr, following
// the language spec: a variable, a pointer indirection, a field selector of
// an addressable struct or of a pointer, or a slice index — except that a
// local val, and a field reached through one, counts as not addressable. When the answer
// depends on a type the transformer cannot resolve it reports true, so an
// unknown shape is emitted unchanged, exactly as before.
func (t *galaASTTransformer) isAddressable(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.CallExpr, *ast.CompositeLit, *ast.BasicLit, *ast.FuncLit, *ast.TypeAssertExpr:
		return false
	case *ast.Ident:
		// A local val is a plain Go variable Go could address, but a val is
		// never written: a pointer-receiver method gets a copy of it, as it
		// gets a copy of a package-level val read through `.Get()`.
		return !t.isPlainVal(e.Name)
	case *ast.ParenExpr:
		return t.isAddressable(e.X)
	case *ast.SelectorExpr:
		if id, ok := e.X.(*ast.Ident); ok && t.importManager.IsPackage(id.Name) {
			return true // a package-level variable
		}
		xType := t.getExprTypeName(e.X)
		if xType == nil || transpiler.IsUnusable(xType) {
			return true
		}
		// Through `type PC Ptr[Counter]`, `type GP = *T`, Go's `type NP *T`.
		if t.selectsThroughPointer(xType) {
			return true // implicit dereference
		}
		return t.isAddressable(e.X)
	case *ast.IndexExpr:
		// A map element is never addressable. A slice element always is; an
		// array element only when the array is — the type does not tell the
		// two apart, so both are left alone.
		_, isMap := t.getExprTypeName(e.X).(transpiler.MapType)
		return !isMap
	}
	return true
}
