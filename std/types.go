package std

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"strings"
	"sync"
)

// ImmutableUnwrapper is implemented by Immutable[T] to allow interface-based unwrapping.
type ImmutableUnwrapper interface {
	GetAny() any
}

// Transparent is implemented by std's transparent wrappers, the values As
// looks through besides an ImmutableUnwrapper: an Immutable and a recovered
// panic's error. Its method is unexported, so no other type implements it.
//
// A match whose type patterns the transpiler dispatches with a Go type switch
// sends a value of Transparent or ImmutableUnwrapper to As, in the switch's
// first case; the switch matches every other value as As would, without
// boxing it for each pattern.
type Transparent interface {
	transparent()
}

var (
	_ Transparent = Immutable[int]{}
	_ Transparent = (*panicError)(nil)
)

func (Immutable[T]) transparent() {}

func (*panicError) transparent() {}

// A GALA struct field or package-level val that is not `var` is an
// Immutable[T] in Go, and the value inside it is unexported, so Go's
// reflection-based encoders and fmt would see an empty struct. These methods
// make Immutable[T] read and write as the value it holds: in encoding/json,
// in YAML libraries that use the MarshalYAML / UnmarshalYAML(func(any) error)
// convention (gopkg.in/yaml.v2 and v3), and in fmt. A struct tag on the field
// applies to the wrapped value.
var (
	_ json.Marshaler   = Immutable[int]{}
	_ json.Unmarshaler = (*Immutable[int])(nil)
	_ fmt.Formatter    = Immutable[int]{}
)

// MarshalJSON encodes the wrapped value through a pointer, so T's
// pointer-receiver MarshalJSON applies too. HTML escaping is left to the
// calling encoder, which applies its own setting to the result.
func (i Immutable[T]) MarshalJSON() ([]byte, error) {
	return marshalJSONNoEscape(&i.value)
}

// marshalJSONNoEscape encodes ptr's value as JSON without HTML escaping. It
// is not generic, so it is compiled once rather than with every Immutable.
func marshalJSONNoEscape(ptr any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(ptr); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UnmarshalJSON decodes into the wrapped value. Like any json.Unmarshaler,
// it does not see the calling Decoder's settings (DisallowUnknownFields,
// UseNumber).
func (i *Immutable[T]) UnmarshalJSON(data []byte) error {
	return json.Unmarshal(data, &i.value)
}

// IsZero reports whether the wrapped value is its type's zero value. YAML
// encoders use it for `omitempty`, and encoding/json for `omitzero`; without
// it they would judge the wrapper by its exported fields, of which it has
// none.
func (i Immutable[T]) IsZero() bool {
	return reflect.ValueOf(&i.value).Elem().IsZero()
}

// MarshalYAML returns the wrapped value for the YAML encoder to encode.
func (i Immutable[T]) MarshalYAML() (any, error) {
	return i.value, nil
}

// UnmarshalYAML decodes into the wrapped value.
func (i *Immutable[T]) UnmarshalYAML(unmarshal func(any) error) error {
	return unmarshal(&i.value)
}

// Format prints the wrapped value with the same verb, flags, width and
// precision.
func (i Immutable[T]) Format(f fmt.State, verb rune) {
	fmt.Fprintf(f, fmt.FormatString(f, verb), i.value)
}

func unwrapImmutable(obj any) any {
	if u, ok := obj.(ImmutableUnwrapper); ok {
		return u.GetAny()
	}
	return obj
}

// EvalOperand returns v. GALA evaluates operands and arguments left to right;
// Go does not order a plain variable read against a call in the same
// expression. Generated code wraps such a read in EvalOperand, a call, so it
// happens before the calls to its right.
func EvalOperand[T any](v T) T { return v }

// Copy and Equal are generic so that a value of a concrete type reaches its
// own Copy or Equal without reflection, and are called with hundreds of type
// arguments in a large program. Go compiles a generic function once per type
// argument shape, so each keeps only what needs T in its generic body and
// leaves the reflective rest to a plain function compiled once (copyAny,
// equalAny).
func Copy[T any](v T) T {
	// v is converted to any where it is used, as Equal does.
	if copiesAsIs(any(v)) {
		return v
	}
	if c, ok := any(v).(Copyable[T]); ok {
		return c.Copy()
	}
	if r, ok := copyAny(any(v), reflect.TypeFor[T]()); ok {
		return r.(T)
	}
	return v
}

// copiesAsIs reports whether Copy returns v itself without looking for a Copy
// method: v is a nil interface or a nil pointer, or a pointer whose Copy is
// its pointee's value-receiver Copy. That Copy copies the pointee, not the
// pointer, so calling it copied the whole pointee (for a linked structure,
// every node behind the pointer) only to discard the result or put the
// pointee where the pointer belongs.
func copiesAsIs(v any) bool {
	val := reflect.ValueOf(v)
	return !val.IsValid() || val.Kind() == reflect.Ptr && (val.IsNil() || copiesPointee(val.Type()))
}

// copyAny is Copy's reflective part, for a v that is not Copyable[T], where t
// is Copy's type argument T: v's own type, or an interface v implements. It
// returns v's copy, which v.(T) accepts, reporting ok, or reports !ok when v
// is copied as it is.
func copyAny(v any, t reflect.Type) (any, bool) {
	val := reflect.ValueOf(v)

	// Fallback to check Copy method via reflection if T is any or interface
	// mismatch. A Copy whose concrete result is not the value's own type is
	// skipped, since it would replace the value with one of a different type.
	if copyMeth := val.MethodByName("Copy"); copyMeth.IsValid() {
		mt := copyMeth.Type()
		if mt.NumIn() == 0 && mt.NumOut() == 1 && (mt.Out(0) == val.Type() || mt.Out(0).Kind() == reflect.Interface) {
			res := copyMeth.Call(nil)[0].Interface()
			if holds(res, t) {
				return res, true
			}
		}
	}

	// For non-struct types (primitives, slices, etc.), return as-is (shallow copy)
	if val.Kind() != reflect.Struct {
		return nil, false
	}

	newStruct := reflect.New(val.Type()).Elem()
	// Assigning the struct carries its unexported fields, which reflection
	// cannot set one by one: a time.Time is made of them. A value that must
	// not be copied starts fresh instead, so that the copy of a locked mutex
	// is not locked.
	if !mustNotCopy(val.Type()) {
		newStruct.Set(val)
	}
	for i := 0; i < val.NumField(); i++ {
		newField := newStruct.Field(i)
		if !newField.CanSet() {
			continue
		}
		field := val.Field(i)
		newField.Set(field)
		// A nil interface has no value to copy, and a Copy that returns any may
		// return what the field cannot hold.
		if copied := reflect.ValueOf(Copy(field.Interface())); copied.IsValid() && copied.Type().AssignableTo(newField.Type()) {
			newField.Set(copied)
		}
	}
	return newStruct.Interface(), true
}

// noCopyTypes memoizes mustNotCopy by reflect.Type.
var noCopyTypes sync.Map

// mustNotCopy reports whether a value of the struct type t must not be copied,
// by the rule the transpiler applies (GALA-E0053): go vet's copylocks set,
// strings.Builder and bytes.Buffer, and any struct or array holding one by
// value.
func mustNotCopy(t reflect.Type) bool {
	if known, ok := noCopyTypes.Load(t); ok {
		return known.(bool)
	}
	found := findNoCopy(t)
	noCopyTypes.Store(t, found)
	return found
}

func findNoCopy(t reflect.Type) bool {
	for t.Kind() == reflect.Array {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return false
	}
	switch path, name := t.PkgPath(), t.Name(); {
	case path == "sync" && name != "", path == "sync/atomic" && name != "",
		path == "strings" && name == "Builder",
		path == "bytes" && name == "Buffer",
		name == "noCopy",
		reflect.PointerTo(t).Implements(lockerType) && !t.Implements(lockerType):
		return true
	}
	for i := 0; i < t.NumField(); i++ {
		if findNoCopy(t.Field(i).Type) {
			return true
		}
	}
	return false
}

var lockerType = reflect.TypeFor[sync.Locker]()

// holds reports whether the type assertion v.(t) succeeds.
func holds(v any, t reflect.Type) bool {
	vt := reflect.TypeOf(v)
	if vt == nil {
		return false
	}
	if t.Kind() == reflect.Interface {
		return vt.Implements(t)
	}
	return vt == t
}

// copiesPointee reports whether the pointer type ptr's Copy is its pointee's
// value-receiver Copy and does not return ptr itself. Go forbids declaring
// Copy on both T and *T, so a Copy in the pointee's method set is the one the
// pointer has.
func copiesPointee(ptr reflect.Type) bool {
	m, ok := ptr.Elem().MethodByName("Copy")
	return ok && !(m.Type.NumOut() == 1 && m.Type.Out(0) == ptr)
}

func Equal[T any](v1, v2 T) bool {
	v1, v2 = unwrapPanic(v1), unwrapPanic(v2)
	// Each conversion to any is its own, so the boxes of the primitive path
	// stay on the stack and only the reflective fallback's escape.
	if eq, ok := equalPrimitive(any(v1), any(v2)); ok {
		return eq
	}
	if e, ok := any(v1).(Equatable[T]); ok {
		return e.Equal(v2)
	}
	return equalAny(any(v1), any(v2))
}

// equalAny is Equal's reflective part (see Copy), for values whose type is
// neither primitive nor Equatable[T] of Equal's type argument.
func equalAny(v1, v2 any) bool {
	val1 := reflect.ValueOf(v1)
	val2 := reflect.ValueOf(v2)

	// Fallback to check Equal method via reflection if T is any or interface mismatch
	if val1.IsValid() && val2.IsValid() {
		if m, ok := equalMethodTaking(val1, val2.Type()); ok {
			return m.Call([]reflect.Value{val2})[0].Bool()
		}
	}

	if val1.Kind() != reflect.Struct || val2.Kind() != reflect.Struct {
		return reflect.DeepEqual(v1, v2)
	}

	if val1.Type() != val2.Type() {
		return false
	}

	for i := 0; i < val1.NumField(); i++ {
		if !val1.Field(i).CanInterface() {
			// A Go struct with unexported fields: reflection cannot hand
			// them to Equal, so the struct compares deeply as a whole.
			return reflect.DeepEqual(v1, v2)
		}
		f1 := val1.Field(i).Interface()
		f2 := val2.Field(i).Interface()
		if !Equal(f1, f2) {
			return false
		}
	}
	return true
}

// equalPrimitive compares v1 and v2 with == when v1's dynamic type is a
// predeclared primitive type, reporting ok; that is what Equal's reflective
// path concludes for them (a NaN equals nothing, and values of different
// types differ), without its reflection. A named type is left out: it may
// declare an Equal of its own.
func equalPrimitive(v1, v2 any) (eq bool, ok bool) {
	// The predeclared primitive types; the collection packages' HashSet
	// hashes the same ones but uintptr and the complex types (std.HashesByValue).
	switch v1.(type) {
	case bool, string,
		int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, uintptr,
		float32, float64, complex64, complex128:
		return v1 == v2, true
	}
	return false, false
}

// tryRecover executes f with panic recovery, returning a Try.
// Used by TryApply (defined in try.gala) as the underlying implementation
// since GALA cannot express Go's defer/recover with named return values.
//
// A recovered panic becomes a Failure holding a *panicError, which records the
// stack of the panic. The stack is taken inside the deferred recover, while the
// panicking frames are still on the goroutine's stack; nothing is captured on
// the success path.
func tryRecover[T any](f func() T) (result Try[T]) {
	defer recoverToFailure(&result)
	v := f()
	result = Try[T]{Value: NewImmutable(v), _variant: _Try_Success}
	return
}

// tryApply is tryRecover for f(a), used by the Try combinators (Map, Recover,
// Filter). Taking the argument rather than a thunk keeps the combinator free
// of a closure: with Go's open-coded defer the success path costs about what
// a plain call does, and nothing is allocated.
func tryApply[A, R any](a A, f func(A) R) (result Try[R]) {
	defer recoverToFailure(&result)
	return Try[R]{Value: NewImmutable(f(a)), _variant: _Try_Success}
}

// tryApplyTry is tryApply for an f that already returns a Try (FlatMap,
// RecoverWith, Transform): f's Try is the result as it is, and a panic in f
// becomes a Failure.
func tryApplyTry[A, R any](a A, f func(A) Try[R]) (result Try[R]) {
	defer recoverToFailure(&result)
	return f(a)
}

// recoverToFailure is the deferred half of tryRecover, tryApply and
// tryApplyTry: it recovers a panic and stores it in *result as a Failure. It
// must be deferred directly, so that its recover() stops the panic.
func recoverToFailure[T any](result *Try[T]) {
	if r := recover(); r != nil {
		*result = Try[T]{Err: NewImmutable(recoveredError(r)), _variant: _Try_Failure}
	}
}

// recoveredError turns a recovered panic value into the error a Failure holds.
// It must be called from the deferred function that recovered r, so the stack
// it records still contains the panicking frames. A panic that re-raises a
// recovered panic's error (Try.Get inside an outer Try) keeps the original
// stack, which names where the problem started.
func recoveredError(r any) error {
	var err error
	switch e := r.(type) {
	case *panicError:
		return e
	case error:
		err = e
	case string:
		err = errors.New(e)
	default:
		err = fmt.Errorf("panic: %v", r)
	}
	// Only the program counters are recorded here: a Failure is often handled
	// without anyone reading its stack, so symbolizing waits for PanicStack.
	var pcs [maxPanicFrames]uintptr
	n := runtime.Callers(2, pcs[:])
	return &panicError{err: err, pcs: append([]uintptr(nil), pcs[:n]...)}
}

// maxPanicFrames bounds the frames kept for a recovered panic. The innermost
// frames, the ones that locate the panic, are the ones kept.
const maxPanicFrames = 64

// panicError is the error of a Failure produced by a recovered panic. It is
// transparent: Error() and fmt formatting are the panic's own, Unwrap returns
// the panic's error (so errors.Is / errors.As see it), and Equal and As (hence
// GALA type patterns) look through it. Only PanicStack reads the recorded
// stack, so two Failures of the same panic value stay equal and printing a
// Failure does not dump a stack.
type panicError struct {
	err error
	pcs []uintptr
}

func (e *panicError) Error() string { return e.err.Error() }

func (e *panicError) Unwrap() error { return e.err }

// Format prints the panic's error exactly as it prints on its own.
func (e *panicError) Format(s fmt.State, verb rune) {
	fmt.Fprintf(s, fmt.FormatString(s, verb), e.err)
}

// stack renders the recorded frames as a Go traceback lists them, a function
// and its file:line per frame, starting at the frame that panicked: the frames
// between the recover and the panic (up to runtime.gopanic) are left out.
func (e *panicError) stack() string {
	var b strings.Builder
	frames := runtime.CallersFrames(e.pcs)
	started := false
	for more := true; more; {
		var f runtime.Frame
		f, more = frames.Next()
		if started {
			fmt.Fprintf(&b, "%s(...)\n\t%s:%d\n", f.Function, f.File, f.Line)
		}
		started = started || f.Function == "runtime.gopanic"
	}
	return b.String()
}

// panicStackOf returns the stack recorded for the panic err came from, or None
// when neither err nor any error it wraps is a recovered panic. PanicStack
// (try.gala) is its GALA face.
func panicStackOf(err error) Option[string] {
	var p *panicError
	if errors.As(err, &p) {
		return Some[string]{}.Apply(p.stack())
	}
	return None[string]{}.Apply()
}

// unwrapPanic returns the panic's own error when v is a *panicError whose
// error is a T, and v unchanged otherwise.
func unwrapPanic[T any](v T) T {
	if p, ok := any(v).(*panicError); ok {
		if inner, ok := any(p.err).(T); ok {
			return inner
		}
	}
	return v
}

func As[T any](obj any) (T, bool) {
	// Direct type assertion
	if v, ok := obj.(T); ok {
		return v, true
	}

	// Try to unwrap if source is Immutable
	if u, ok := obj.(ImmutableUnwrapper); ok {
		unwrapped := u.GetAny()
		return As[T](unwrapped)
	}

	// A recovered panic matches the patterns its own error matches
	if p, ok := obj.(*panicError); ok {
		return As[T](p.err)
	}

	var zero T
	return zero, false
}

// AsInstance is As for I, the marker interface every instance of a generic
// GALA type implements (`TupleInstance` for `case t: Tuple[_, _]`), on a value
// of type any. Go matches an interface by its methods, so it also checks that
// the value is an instance of that type: the type the marker is named for
// (`Tuple`, `_` prefix and `Instance` suffix dropped), declared in the
// marker's package, and no pointer. Another type may have a method of the
// marker's name (`collection_mutable.Array`'s `IsArray`), and calling the
// marker through a nil pointer to an instance would panic.
func AsInstance[I any](obj any) (I, bool) {
	var zero I
	v, ok := As[I](obj)
	if !ok {
		return zero, false
	}
	found, marker := reflect.TypeOf(any(v)), reflect.TypeOf((*I)(nil)).Elem()
	name, _, _ := strings.Cut(found.Name(), "[")
	// The marker of a type named `_Foo` is `_FooInstance` too.
	named := strings.TrimSuffix(marker.Name(), "Instance")
	if found.Kind() == reflect.Pointer || found.PkgPath() != marker.PkgPath() ||
		name != named && name != strings.TrimPrefix(named, "_") {
		return zero, false
	}
	return v, true
}

// EqualComparable is GALA's == on two values of a type parameter constrained
// by comparable: the transpiler lowers `a == b` on such a parameter to it.
// They are equal when Go's == says so, or by their Equal method
// (KeysEqualByValue), as == compares a GALA struct, sealed type or
// collection. A pointer with no Equal taking it compares by identity, and a
// primitive costs one ==, plus a type switch when they differ.
func EqualComparable[T comparable](a, b T) bool {
	return a == b || KeysEqualByValue(a, b)
}

// KeysEqualByValue reports whether a and b, keys that are not ==, are the
// same key all the same: by their Equal method, when they have one. A List or
// a HashSet compares by its elements that way, though == compares them by
// identity. HashSet and HashMap call it only after == says no, so a lookup
// that finds its key costs what == does.
//
// Equal is found as Equatable[T]. When T is an interface type (a HashSet[any],
// or a key of an interface or sealed type), the value's Equal takes its own
// type rather than T, so it is looked up by reflection, as std.Equal does.
func KeysEqualByValue[T any](a, b T) bool {
	if _, ok := equalPrimitive(a, b); ok {
		return false
	}
	if e, ok := any(a).(Equatable[T]); ok {
		return e.Equal(b)
	}
	if reflect.TypeOf((*T)(nil)).Elem().Kind() != reflect.Interface {
		return false
	}
	x, y := reflect.ValueOf(any(a)), reflect.ValueOf(any(b))
	if !x.IsValid() || !y.IsValid() || x.Type() != y.Type() {
		return false
	}
	m, ok := equalMethodTaking(x, y.Type())
	return ok && m.Call([]reflect.Value{y})[0].Bool()
}

// equalMethodTaking returns x's Equal method, reporting ok, when it is an
// Equal(U) bool that a value of type arg can be passed to.
func equalMethodTaking(x reflect.Value, arg reflect.Type) (reflect.Value, bool) {
	m := x.MethodByName("Equal")
	if !m.IsValid() {
		return m, false
	}
	t := m.Type()
	return m, t.NumIn() == 1 && t.NumOut() == 1 && t.Out(0).Kind() == reflect.Bool && arg.AssignableTo(t.In(0))
}

// KeyIndexByValue returns the index of the first of keys that KeysEqualByValue
// calls equal to key, or -1; for a key type that never compares by value, -1
// at once. HashSet and HashMap call it after no key was == to key.
func KeyIndexByValue[T any](keys []T, key T) int {
	if KeysMayEqualByValue[T]() {
		for i, k := range keys {
			if KeysEqualByValue(k, key) {
				return i
			}
		}
	}
	return -1
}

// KeyIndex returns the index of key among keys, or -1, comparing keys as
// HashSet and HashMap do: with ==, and, when no key is ==, by Equal
// (KeysEqualByValue) for a key type that may compare by value. A lookup that
// finds its key with == costs what it did before Equal was considered.
func KeyIndex[T comparable](keys []T, key T) int {
	for i, k := range keys {
		if k == key {
			return i
		}
	}
	return KeyIndexByValue(keys, key)
}

// KeysMayEqualByValue reports whether KeysEqualByValue can call two keys of
// type T that are not == equal: whether T has an Equal method, or is an
// interface type whose values may.
func KeysMayEqualByValue[T any]() bool {
	var zero T
	if _, ok := equalPrimitive(zero, zero); ok {
		return false
	}
	if _, ok := any(zero).(Equatable[T]); ok {
		return true
	}
	return reflect.TypeOf((*T)(nil)).Elem().Kind() == reflect.Interface
}

// hashKeyByIdentity hashes v, a key HashKey found neither primitive nor
// Hashable, by its address when v is a pointer that HashSet and HashMap tell
// apart from other keys by identity alone: one with no Equal method that
// KeysEqualByValue could pass another key to. Any other v panics as HashValue
// does, since no hash of it is sure to agree with the key's equality.
//
// HashKey takes the key as any, not as the collection's key type, so an Equal
// that KeysEqualByValue would call only for an interface key type (one taking
// any, say) refuses the pointer for every key type: a panic, never a hash
// that disagrees with equality.
func hashKeyByIdentity(v any) uint32 {
	x := reflect.ValueOf(v)
	if x.Kind() != reflect.Pointer {
		return panicNotHashable(v)
	}
	if _, ok := equalMethodTaking(x, x.Type()); ok {
		return panicNotHashable(v)
	}
	return hashAddress(uint64(x.Pointer()))
}

// hashAddress hashes a pointer's address with the 64-bit finalizer of
// MurmurHash3. Addresses are aligned, and their low bits are what the
// collections index buckets by, so every bit is mixed into every other one
// first; HashUint's byte-wise FNV would leave the low bits of the hash alike
// for neighbouring allocations.
func hashAddress(a uint64) uint32 {
	a ^= a >> 33
	a *= 0xff51afd7ed558ccd
	a ^= a >> 33
	a *= 0xc4ceb3fe1a85ec53
	a ^= a >> 33
	return uint32(a)
}

// FormatStruct formats a struct as GALA prints it, `Name(field, field, …)`.
// The String method generated on every shorthand struct and every sealed
// type (Option, Either and Try among them) calls it. Each field prints as
// fmt's %v prints it, so a nested struct, sealed value, collection, Option or
// tuple prints in its own format; a field held in an Immutable prints the
// value it holds, and a function field prints as <fn>.
//
// A pointer field prints the value it points to; a pointer to a struct with
// no String method of its own, such as a Go struct, prints as %v prints a
// pointer operand, `&{field field}`. A pointer field this goroutine is
// already printing, reached again through a cycle, prints as <cycle>, so a
// value that refers to itself through a pointer field prints instead of
// recursing without end.
func FormatStruct(name string, fields ...any) string {
	var b strings.Builder
	b.WriteString(name)
	b.WriteByte('(')
	for i, f := range fields {
		if i > 0 {
			b.WriteString(", ")
		}
		formatField(&b, unwrapImmutable(f))
	}
	b.WriteByte(')')
	return b.String()
}

// formatField writes f to b as FormatStruct prints a field (see there).
func formatField(b *strings.Builder, f any) {
	v := reflect.ValueOf(f)
	switch {
	case v.Kind() == reflect.Func:
		b.WriteString("<fn>")
	case v.Kind() == reflect.Pointer && !v.IsNil():
		_, printsItself := f.(fmt.Stringer)
		if !printsItself {
			_, printsItself = f.(fmt.Formatter)
		}
		if !printsItself {
			_, printsItself = f.(error)
		}
		if !printsItself && v.Elem().Kind() != reflect.Struct {
			// A pointer to a plain value prints that value, which cannot
			// lead back here.
			fmt.Fprint(b, v.Elem().Interface())
			return
		}
		// A value that prints itself (a GALA struct, a mutable collection)
		// by its method, or a Go struct by the fields %v prints, which is
		// `&{field field}` for a pointer operand: either can lead back
		// here, so the cycle guard.
		key := printingKey{goroutineID(), v.Pointer(), v.Type()}
		if _, busy := printing.LoadOrStore(key, struct{}{}); busy {
			b.WriteString("<cycle>")
			return
		}
		defer printing.Delete(key)
		fmt.Fprint(b, f)
	default:
		fmt.Fprint(b, printed(v, f))
	}
}

var (
	stringerType  = reflect.TypeFor[fmt.Stringer]()
	formatterType = reflect.TypeFor[fmt.Formatter]()
	errorType     = reflect.TypeFor[error]()
)

// pointerStringTypes caches, per reflect.Type, whether a value of the type
// prints by a String declared on a pointer receiver only (see pointerString).
var pointerStringTypes sync.Map // reflect.Type -> bool

// printsByPointerString reports whether a value of type t prints by a String
// declared on *t: t has no String, Error or Format of its own, which fmt
// would use first, and *t has String.
func printsByPointerString(t reflect.Type) bool {
	if known, ok := pointerStringTypes.Load(t); ok {
		return known.(bool)
	}
	ok := t.Name() != "" && t.Kind() != reflect.Pointer && t.Kind() != reflect.Interface &&
		!t.Implements(stringerType) && !t.Implements(formatterType) && !t.Implements(errorType) &&
		reflect.PointerTo(t).Implements(stringerType)
	pointerStringTypes.Store(t, ok)
	return ok
}

// pointerString is the text of v, a value whose type declares String on a
// pointer receiver only, as a pointer to a copy of v prints (see
// PtrString); ok is false for any other value, which fmt prints itself, and
// for one whose String panics on the copy (a Go type that refuses to be
// copied, such as strings.Builder), which fmt then prints as it would have.
func pointerString(v reflect.Value) (s string, ok bool) {
	if !v.IsValid() || !printsByPointerString(v.Type()) {
		return "", false
	}
	defer func() {
		if recover() != nil {
			s, ok = "", false
		}
	}()
	p := reflect.New(v.Type())
	p.Elem().Set(v)
	return pointerText(p.Interface().(fmt.Stringer)), true
}

// pointerText is the text fmt prints p, a pointer with a String, as: by its
// Format or its Error, which fmt calls before String, when p has one, and
// otherwise by its String. String is called directly, so a panic in it
// reaches pointerString's recover; fmt reports one in Format or Error in the
// text, as it does when it prints the pointer itself.
func pointerText(p fmt.Stringer) string {
	switch p.(type) {
	case fmt.Formatter, error:
		return fmt.Sprint(p)
	}
	return p.String()
}

// Printed is v as GALA prints a value whose type is known only at run time:
// one of a type parameter, of `any` or of another interface type, such as an
// element a collection, a tuple or a generic function prints. A value whose
// type declares String on a pointer receiver only prints as that String gives
// it (see PtrString); any other value is v itself, which fmt prints as it
// would have. Println, Print and interpolation pass such a value through it,
// and FormatStruct prints every field by the same rule.
func Printed(v any) any {
	switch v.(type) {
	case nil, string, bool, int, int64, int32, uint8, uint32, uint64, float64, fmt.Stringer, error:
		// The common elements, and a value that prints itself, need no
		// reflection.
		return v
	}
	return printed(reflect.ValueOf(v), v)
}

// PrintedEach is vs with each element as Printed gives it: the operands a
// spread argument `Println(xs...)` passes print as the same operands passed
// one by one would. vs itself is not changed: it is copied only once an
// element prints otherwise than as itself, and returned as is when none does.
func PrintedEach(vs []any) []any {
	var out []any
	for i, v := range vs {
		p := Printed(v)
		_, was := v.(shown)
		if _, now := p.(shown); now && !was && out == nil {
			out = make([]any, len(vs))
			copy(out, vs[:i])
		}
		if out != nil {
			out[i] = p
		}
	}
	if out == nil {
		return vs
	}
	return out
}

// printed is Printed(f), for f's reflect.Value v.
func printed(v reflect.Value, f any) any {
	if s, ok := pointerString(v); ok {
		return shown{s}
	}
	return f
}

// shown is the text a value prints as, from PtrString or Printed. It prints as that
// text with fmt's %v and %s, and is not a string, so Print still puts a
// space between it and another operand that is not one.
type shown struct{ text string }

func (s shown) String() string { return s.text }

// PtrString is the text of v, whose type declares `String() string` on a
// pointer receiver: GALA prints such a value as fmt prints a pointer to a
// copy of it, by that String, or by a pointer-receiver Format or Error, which
// fmt calls first. Println, Print and interpolation call it for a value of a
// GALA type with such a String that a pointer-receiver method would get a
// copy of too (a val, a call's result); an addressable one is printed by
// StringAt. FormatStruct does the same for a field.
func PtrString[T any, P interface {
	*T
	String() string
}](v T) shown {
	return shown{pointerText(P(&v))}
}

// StringAt is the text p prints as, as PtrString's is for a copy. Println,
// Print and interpolation call it with the address of an addressable value
// whose String is declared on a pointer receiver only, so the method runs on
// the value itself.
func StringAt[P interface{ String() string }](p P) shown {
	return shown{pointerText(p)}
}

// printingKey names a pointer one goroutine is printing. The type tells a
// struct from its first field, which share an address.
type printingKey struct {
	goroutine uint64
	addr      uintptr
	typ       reflect.Type
}

// printing holds the pointers each goroutine is printing (see FormatStruct).
var printing sync.Map // printingKey -> struct{}

// goroutineID is the id of the calling goroutine, read from the first line of
// its stack trace, "goroutine 7 [running]:". A cycle of pointers is printed
// by one goroutine, so FormatStruct keys the pointers it is printing by it:
// two goroutines printing the same value do not see each other's.
func goroutineID() uint64 {
	var buf [32]byte
	n := runtime.Stack(buf[:], false)
	var id uint64
	for _, c := range buf[len("goroutine "):n] {
		if c < '0' || c > '9' {
			break
		}
		id = id*10 + uint64(c-'0')
	}
	return id
}

// stdTuple is implemented by the std tuple types, and by what embeds one: Go
// promotes an embedded field's methods, unexported ones included.
type stdTuple interface{ stdTupleArity() int }

func (Tuple[A, B]) stdTupleArity() int                           { return 2 }
func (Tuple3[A, B, C]) stdTupleArity() int                       { return 3 }
func (Tuple4[A, B, C, D]) stdTupleArity() int                    { return 4 }
func (Tuple5[A, B, C, D, E]) stdTupleArity() int                 { return 5 }
func (Tuple6[A, B, C, D, E, F]) stdTupleArity() int              { return 6 }
func (Tuple7[A, B, C, D, E, F, G]) stdTupleArity() int           { return 7 }
func (Tuple8[A, B, C, D, E, F, G, H]) stdTupleArity() int        { return 8 }
func (Tuple9[A, B, C, D, E, F, G, H, I]) stdTupleArity() int     { return 9 }
func (Tuple10[A, B, C, D, E, F, G, H, I, J]) stdTupleArity() int { return 10 }

// stdTupleTypeNames are the names of the std tuple types, without their type
// arguments.
var stdTupleTypeNames = map[string]bool{
	"Tuple": true, "Tuple3": true, "Tuple4": true, "Tuple5": true, "Tuple6": true,
	"Tuple7": true, "Tuple8": true, "Tuple9": true, "Tuple10": true,
}

// stdPackagePath is the import path of this package, which the tuple types
// are declared in.
var stdPackagePath = reflect.TypeOf(Tuple[int, int]{}).PkgPath()

// TupleArity is for generated code: a tuple pattern of wildcards only,
// `case (_, _)`, on a value of an interface or type-parameter type lowers to
// it. It is the number of elements of v when v holds a std tuple (Tuple,
// Tuple3, ..., Tuple10) of any element types, read through std's transparent
// wrappers as As reads it, and 0 for any other value: a pointer to a tuple or
// a struct embedding one included, as a typed tuple pattern matches neither.
func TupleArity(v any) int {
	t, ok := As[stdTuple](v)
	if !ok {
		return 0
	}
	rt := reflect.TypeOf(t)
	name, _, _ := strings.Cut(rt.Name(), "[")
	if rt.Kind() != reflect.Struct || rt.PkgPath() != stdPackagePath || !stdTupleTypeNames[name] {
		return 0
	}
	return t.stdTupleArity()
}
