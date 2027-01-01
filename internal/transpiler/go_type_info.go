package transpiler

import (
	"slices"
	"strconv"
	"strings"
)

// GoTypeInfo holds type information extracted from Go source files and packages.
// It bridges the gap between Go's type system and GALA's transpiler type system,
// enabling type inference for Go function calls, struct field access, and method calls.
type GoTypeInfo struct {
	// Functions maps "pkg.FuncName" -> function signature
	Functions map[string]*GoFuncSignature
	// Types maps "pkg.TypeName" -> type metadata
	Types map[string]*GoTypeData
	// Variables maps "pkg.VarName" -> type
	Variables map[string]Type
	// Constants maps "pkg.ConstName" -> type. An untyped constant is recorded
	// under its default type (`math.MaxInt8` -> int).
	Constants map[string]Type
	// UntypedConstants holds the "pkg.ConstName" keys of constants declared
	// without a type (`const MaxInt8 = 1<<7 - 1`). Like an untyped literal,
	// such a constant takes the type of the slot it is assigned to, so its
	// Constants entry is only the fallback default.
	UntypedConstants map[string]bool
	// TypeAliases maps "pkg.AliasName" -> underlying type
	// Go type aliases (type X = Y) are resolved to their underlying type.
	TypeAliases map[string]Type
	// GalaTypeMethods maps "pkg.TypeName" of a GALA type -> the methods
	// hand-written .go files of its package declare on it (Kind
	// GoKindMethodsOnly). It is apart from Types because the two key spaces
	// overlap: a GALA package is keyed by its name, and a Go package of the
	// same name (GALA `fs` beside Go `io/fs`) may declare a type of the same
	// name, so one map would let either record overwrite the other.
	GalaTypeMethods map[string]*GoTypeData
	// reached holds, by import path, the Go packages whose types the API of
	// an imported GALA package reaches although this file does not import
	// them (a Go `func Run(f func() time.Time)` of a hand-written .go file,
	// an alias `type Stamp = time.Time`; see AddReached). Only type lookups
	// (typeData) consult it: it declares no qualifier and no name, so it
	// never makes `time.Now()` legal in a file that does not import `time`.
	// It is built when a closure is merged and is never cached. A reached
	// package answers only a key made for it (ReachedKey), never one a name
	// the file may bind to another package qualifies, and is loaded only
	// when such a key is first looked up.
	reached map[string]*reachedGoPackage
}

// reachedKeyMark starts a ReachedKey: no key a record is filed under does.
const reachedKeyMark = "\x00"

// ReachedKey is the key a lookup gives for type name of the Go package at
// importPath when the package is a reached one (see reached and Reaches).
func ReachedKey(importPath, name string) string {
	return reachedKeyMark + importPath + "." + name
}

// reachedGoPackage is a Go package an imported GALA package's API reaches,
// whose type info load gives when a lookup needs it. load memoizes it (the
// analyzer's), dropping what a newer build or other source directories
// replace, so a RichAST kept past those (the LSP's) reads the current info.
type reachedGoPackage struct {
	path string
	load func() *GoTypeInfo
}

func (r *reachedGoPackage) loaded() *GoTypeInfo {
	return r.load()
}

// GoFuncSignature describes a Go function's type signature.
type GoFuncSignature struct {
	Params     []GoParam // parameter names + types
	Returns    []Type    // return types (supports multi-return)
	IsVariadic bool      // true if last param is ...T
	// Inexact is true when a parameter or result is recorded in the lossy
	// spelling (GALA cannot spell it exactly, or it holds an anonymous struct
	// or a non-empty interface literal) and that spelling loses part of it
	// (the analyzer's inexactGoType). Go written from the signature would not
	// match the declaration.
	Inexact bool
	// TypeParams holds the declared type-parameter names of a generic Go
	// function, in declaration order (empty for a non-generic function).
	//
	// Params and Returns record the signature exactly as declared, so for
	// `func MapPut[K comparable, V any](m map[K]V, k K, v V) map[K]V` the
	// return is `map[K]V` — a type that only means something once K and V are
	// bound. Without the names there is no way to tell those identifiers apart
	// from ordinary types, so a call site cannot instantiate the signature and
	// would materialize the type parameters verbatim into generated Go.
	TypeParams []string
	// CoreTypes maps a type parameter whose constraint has a composite core
	// type (`S ~[]E`, `M ~map[K]V`; see the analyzer's interfaceCoreType) to
	// that type ([]E, map[K]V). Once S is bound, unifying its underlying type with the core
	// type binds E, K and V, as Go's constraint type inference does. Nil
	// when no type parameter has one.
	CoreTypes map[string]Type
}

// GoParam describes a single function parameter.
type GoParam struct {
	Name string
	Type Type
}

// GoKindMethodsOnly is the GoTypeData.Kind of a type that hand-written Go only
// declares methods on: the type itself is declared elsewhere in the package (a
// GALA struct, say), so only Methods and PointerMethods are filled in. Such a
// record is filed in GoTypeInfo.GalaTypeMethods, never in Types.
//
// The type's method set is thereby split between its GALA TypeMetadata and
// this record, and a check of "does T have method M" consults both (GALA-E0044,
// Go method-call typing, the addressable-receiver check). Folding these methods
// into TypeMetadata.Methods would cover every reader at once, but would route
// them through GALA method lowering and lose their multi-result signatures, so
// they stay on the Go side.
const GoKindMethodsOnly = "methods-only"

// ConstKinds is a set of kinds of untyped constant.
type ConstKinds uint8

const (
	ConstBool    ConstKinds = 1 << iota
	ConstString             // string constants
	ConstNumeric            // integer, rune, floating-point and complex constants

	AllConstKinds = ConstBool | ConstString | ConstNumeric
)

// ConstDefaults is a set of the default types of untyped constants: bool,
// string, int, rune, float64 and complex128.
type ConstDefaults uint8

const (
	DefaultBool ConstDefaults = 1 << iota
	DefaultString
	DefaultInt
	DefaultRune
	DefaultFloat64
	DefaultComplex128
)

// ConstDefaultOf is the bit of ConstDefaults for name, the spelling of a
// constant's default type (`rune` or its alias `int32`), and 0 for any other
// type.
func ConstDefaultOf(name string) ConstDefaults {
	switch name {
	case "bool":
		return DefaultBool
	case "string":
		return DefaultString
	case "int":
		return DefaultInt
	case "rune", "int32":
		return DefaultRune
	case "float64":
		return DefaultFloat64
	case "complex128":
		return DefaultComplex128
	}
	return 0
}

// GoTypeData describes a Go type (struct, interface, or named type).
type GoTypeData struct {
	Kind       string                    // "struct", "interface", "alias", "named", GoKindMethodsOnly
	Fields     map[string]Type           // struct fields (exported only)
	FieldOrder []string                  // exported struct fields in declaration order (parallel keys to Fields)
	// PromotedFields are the fields a struct gets through its embedded fields
	// (`zip.File.Name`, from the embedded FileHeader), by Go's promotion
	// rules: the shallowest, and none of a name two fields at that depth
	// have. They are not in Fields, which a positional literal is built from.
	PromotedFields map[string]Type
	Methods    map[string]*GoFuncSignature // method set (exported only)
	Underlying Type                      // underlying type for aliases and named types
	TypeParams []string                  // type parameter names for generic types (empty for non-generic)
	// PointerMethods names the exported methods declared on *T only (in the
	// method set of *T but not of T). Go calls these only on an addressable
	// receiver.
	PointerMethods map[string]bool
	// ReadOnlyMethods names the PointerMethods whose bodies are known not to
	// write through their receiver, directly or through a method they call:
	// `(*bytes.Buffer).Len`. Calling one on a copy loses nothing. A pointer
	// method missing here may mutate its receiver (GALA-E0110). It is
	// recorded for the types of the hand-written .go files of a package GALA
	// compiles; an imported Go package is read on demand instead (see
	// RichAST.GoReadOnlyMethods).
	ReadOnlyMethods map[string]bool
	// NoCopy names the type that makes a value of this type unsafe to copy
	// ("sync.Mutex" for a struct holding one), or "" when copying is fine.
	// See noCopyReason in the analyzer.
	NoCopy string
	// Incomparable is true when Go's == cannot compare values of this type:
	// it is, or holds by value, a slice, map or function. It is false when the
	// type is comparable or that is not known, as for a generic type.
	Incomparable bool
	// EmbedsComparable is true for an interface that embeds comparable,
	// directly or through another interface it embeds. A type parameter it
	// constrains is comparable, and == on it compares as on one constrained
	// by comparable.
	EmbedsComparable bool
	// CoreType is, for an interface whose type set is non-empty and has one
	// underlying type (`interface{ ~int64 }`, `interface{ int64 | MyInt }`),
	// that type; nil otherwise. A range over a type parameter it constrains
	// to an integer core type binds the type parameter.
	CoreType Type
	// NoCoreType is true for an interface whose type set provably has no
	// core type (`any`, methods only, `~int | ~int64`): a range over a type
	// parameter it constrains is GALA-E0142. False when that is not known,
	// as for a set with an unresolved type or one read without type
	// checking.
	NoCoreType bool
	// RejectsConsts is, for an interface, the kinds of untyped constant some
	// type of its type set cannot hold, whatever the constant's value: no
	// such constant fills a type parameter it constrains. Every kind for an
	// unrestricted set (`any`, methods only) and for `cmp.Ordered`, which
	// holds both strings and numbers; the numeric and boolean ones for
	// `~string`. A type of the set that is unresolved or mentions a type
	// parameter rejects nothing.
	RejectsConsts ConstKinds
	// SatisfiedByDefaults is, for an interface, the default types of untyped
	// constants that satisfy it as a constraint (`int` and `float64` for
	// `~int | ~float64`, none for `~int64`): a generic call bound only by such
	// a constant instantiates its type parameter with that type. Empty when
	// not known, as for an interface read without type checking.
	SatisfiedByDefaults ConstDefaults
	// SelfEqual is true when the value method set of this (non-generic,
	// non-interface) type has `Equal(T) bool` with T the type itself, as
	// time.Time's does: == on it calls that Equal.
	SelfEqual bool
	// Embeds is true for a struct with an embedded field. Methods then lacks
	// those promoted from a type the checker could not load, such as a GALA
	// struct of the package.
	Embeds bool
}

// NewGoTypeInfo creates an empty GoTypeInfo.
func NewGoTypeInfo() *GoTypeInfo {
	return &GoTypeInfo{
		Functions:        make(map[string]*GoFuncSignature),
		Types:            make(map[string]*GoTypeData),
		Variables:        make(map[string]Type),
		Constants:        make(map[string]Type),
		UntypedConstants: make(map[string]bool),
		TypeAliases:      make(map[string]Type),
		GalaTypeMethods:  make(map[string]*GoTypeData),
	}
}

// IsEmpty reports whether g declares nothing: no functions, types, variables,
// constants, type aliases or methods on GALA types.
func (g *GoTypeInfo) IsEmpty() bool {
	return len(g.Functions) == 0 && len(g.Types) == 0 && len(g.Variables) == 0 &&
		len(g.Constants) == 0 && len(g.TypeAliases) == 0 && len(g.GalaTypeMethods) == 0
}

// AddReached records the Go package at importPath as one the API of an
// imported GALA package reaches (see reached); load gives its type info when
// a lookup first needs it.
func (g *GoTypeInfo) AddReached(importPath string, load func() *GoTypeInfo) {
	if g == nil || importPath == "" || load == nil {
		return
	}
	g.addReached(&reachedGoPackage{path: importPath, load: load})
}

func (g *GoTypeInfo) addReached(r *reachedGoPackage) {
	if _, have := g.reached[r.path]; have {
		return
	}
	if g.reached == nil {
		g.reached = make(map[string]*reachedGoPackage)
	}
	g.reached[r.path] = r
}

// Reaches reports whether the Go package at importPath is a reached one (see
// reached): a key qualified by its import path finds its types.
func (g *GoTypeInfo) Reaches(importPath string) bool {
	if g == nil {
		return false
	}
	_, ok := g.reached[importPath]
	return ok
}

// reachedInfo is, for key a ReachedKey, the reached package's type info and
// the key its records are filed under there ("importPath.Name"); nil
// otherwise.
func (g *GoTypeInfo) reachedInfo(key string) (*GoTypeInfo, string) {
	if !strings.HasPrefix(key, reachedKeyMark) {
		return nil, ""
	}
	key = key[len(reachedKeyMark):]
	dot := strings.LastIndexByte(key, '.')
	if dot <= 0 {
		return nil, ""
	}
	if r := g.reached[key[:dot]]; r != nil {
		return r.loaded(), key
	}
	return nil, ""
}

// typeData is the record of the Go type filed under key: this file's own
// (Types), or, for a ReachedKey, the reached package's.
func (g *GoTypeInfo) typeData(key string) *GoTypeData {
	if info, inner := g.reachedInfo(key); info != nil {
		return info.Types[inner]
	}
	return g.Types[key]
}

// Merge combines another GoTypeInfo into this one.
func (g *GoTypeInfo) Merge(other *GoTypeInfo) {
	if other == nil {
		return
	}
	for _, r := range other.reached {
		g.addReached(r)
	}
	for k, v := range other.Functions {
		g.Functions[k] = v
	}
	for k, v := range other.Types {
		g.Types[k] = v
	}
	for k, v := range other.Variables {
		g.Variables[k] = v
	}
	for k, v := range other.Constants {
		g.Constants[k] = v
	}
	if len(other.UntypedConstants) > 0 && g.UntypedConstants == nil {
		g.UntypedConstants = make(map[string]bool, len(other.UntypedConstants))
	}
	for k, v := range other.UntypedConstants {
		g.UntypedConstants[k] = v
	}
	for k, v := range other.TypeAliases {
		g.TypeAliases[k] = v
	}
	if len(other.GalaTypeMethods) > 0 && g.GalaTypeMethods == nil {
		g.GalaTypeMethods = make(map[string]*GoTypeData, len(other.GalaTypeMethods))
	}
	for k, v := range other.GalaTypeMethods {
		g.GalaTypeMethods[k] = v
	}
}

// GetGalaTypeMethods returns the methods hand-written .go files declare on the
// GALA type keyed "pkg.TypeName", or nil.
func (g *GoTypeInfo) GetGalaTypeMethods(qualifiedName string) *GoTypeData {
	if g == nil {
		return nil
	}
	return g.GalaTypeMethods[qualifiedName]
}

// GetFuncReturnType returns the first return type of a Go function, or nil if unknown.
// This is the most common case for type inference (single-return functions).
func (g *GoTypeInfo) GetFuncReturnType(qualifiedName string) Type {
	if g == nil {
		return nil
	}
	if sig, ok := g.Functions[qualifiedName]; ok && len(sig.Returns) > 0 {
		return sig.Returns[0]
	}
	return nil
}

// AddImportPathKeys records every entry of the package named pkgName again
// under its import path, `importPath.Name` beside `pkgName.Name`. A key by
// name alone cannot tell two packages of one name apart (two `util` packages
// of a module, GALA's `strings` and Go's); a key by import path is exact, and
// a lookup through an import prefers it (see HasQualified).
func (g *GoTypeInfo) AddImportPathKeys(pkgName, importPath string) {
	if g == nil || pkgName == "" || importPath == "" || importPath == pkgName {
		return
	}
	prefix := pkgName + "."
	copyKeys := func(keys []string, add func(from, to string)) {
		for _, k := range keys {
			if rest, ok := strings.CutPrefix(k, prefix); ok {
				add(k, importPath+"."+rest)
			}
		}
	}
	copyKeys(mapKeys(g.Functions), func(from, to string) { g.Functions[to] = g.Functions[from] })
	copyKeys(mapKeys(g.Types), func(from, to string) { g.Types[to] = g.Types[from] })
	copyKeys(mapKeys(g.Variables), func(from, to string) { g.Variables[to] = g.Variables[from] })
	copyKeys(mapKeys(g.Constants), func(from, to string) { g.Constants[to] = g.Constants[from] })
	copyKeys(mapKeys(g.UntypedConstants), func(from, to string) { g.UntypedConstants[to] = g.UntypedConstants[from] })
	copyKeys(mapKeys(g.TypeAliases), func(from, to string) { g.TypeAliases[to] = g.TypeAliases[from] })
	copyKeys(mapKeys(g.GalaTypeMethods), func(from, to string) { g.GalaTypeMethods[to] = g.GalaTypeMethods[from] })
}

// KeyedByPath returns the entries of g recorded under importPath (see
// AddImportPathKeys) and no others: the type info of a package that is
// reached by path alone, without claiming its name for the file reading it.
func (g *GoTypeInfo) KeyedByPath(importPath string) *GoTypeInfo {
	out := NewGoTypeInfo()
	if g == nil || importPath == "" {
		return out
	}
	prefix := importPath + "."
	copyPrefixed(out.Functions, g.Functions, prefix)
	copyPrefixed(out.Types, g.Types, prefix)
	copyPrefixed(out.Variables, g.Variables, prefix)
	copyPrefixed(out.Constants, g.Constants, prefix)
	copyPrefixed(out.UntypedConstants, g.UntypedConstants, prefix)
	copyPrefixed(out.TypeAliases, g.TypeAliases, prefix)
	copyPrefixed(out.GalaTypeMethods, g.GalaTypeMethods, prefix)
	return out
}

// copyPrefixed copies the entries of src whose key starts with prefix into dst.
func copyPrefixed[V any](dst, src map[string]V, prefix string) {
	for k, v := range src {
		if strings.HasPrefix(k, prefix) {
			dst[k] = v
		}
	}
}

// HasQualified reports whether any entry is recorded under key.
func (g *GoTypeInfo) HasQualified(key string) bool {
	if g == nil {
		return false
	}
	if _, ok := g.Functions[key]; ok {
		return true
	}
	if _, ok := g.Types[key]; ok {
		return true
	}
	if _, ok := g.Variables[key]; ok {
		return true
	}
	if _, ok := g.Constants[key]; ok {
		return true
	}
	if _, ok := g.GalaTypeMethods[key]; ok {
		return true
	}
	_, ok := g.TypeAliases[key]
	return ok
}

func mapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

// GetFuncSignature returns the full function signature, or nil if unknown.
func (g *GoTypeInfo) GetFuncSignature(qualifiedName string) *GoFuncSignature {
	if g == nil {
		return nil
	}
	return g.Functions[qualifiedName]
}

// DeclaresType reports whether the Go package filed under pkgName, a name or
// an import path (see AddImportPathKeys), declares a type (or type alias)
// called name.
func (g *GoTypeInfo) DeclaresType(pkgName, name string) bool {
	if g == nil {
		return false
	}
	key := pkgName + "." + name
	_, isType := g.Types[key]
	_, isAlias := g.TypeAliases[key]
	return isType || isAlias
}

// GetTypeData returns type metadata for a Go type, or nil if unknown.
func (g *GoTypeInfo) GetTypeData(qualifiedName string) *GoTypeData {
	if g == nil {
		return nil
	}
	return g.typeData(qualifiedName)
}

// DeclaredTypeParams is the type parameters of the type meta describes: its
// own, or, for a type a hand-written .go file declares and GALA only gives
// methods, whose metadata has none, those of the Go declaration. A blank one
// (`type Phantom[_ any]`), which a method's receiver may name, is `_` and its
// position.
func (g *GoTypeInfo) DeclaredTypeParams(meta *TypeMetadata) []string {
	if g == nil || len(meta.TypeParams) > 0 || meta.DefinedIn != "" || meta.Pos.Line > 0 {
		return meta.TypeParams
	}
	data := g.typeData(meta.Package + "." + meta.Name)
	if data == nil {
		return nil
	}
	params := slices.Clone(data.TypeParams)
	for i, name := range params {
		if name == "_" {
			params[i] = "_" + strconv.Itoa(i)
		}
	}
	return params
}

// GetFieldType returns the type of a struct field, its own or promoted, or
// nil if unknown.
func (g *GoTypeInfo) GetFieldType(typeName, fieldName string) Type {
	if g == nil {
		return nil
	}
	td := g.typeData(typeName)
	if td == nil {
		return nil
	}
	return td.Field(fieldName)
}

// Field is the type of the struct field name, one of its own or one an
// embedded struct promotes, or nil.
func (td *GoTypeData) Field(name string) Type {
	if ft, ok := td.Fields[name]; ok {
		return ft
	}
	return td.PromotedFields[name]
}

// GetMethodSignature returns the full method signature, or nil if unknown.
func (g *GoTypeInfo) GetMethodSignature(typeName, methodName string) *GoFuncSignature {
	if g == nil {
		return nil
	}
	td := g.typeData(typeName)
	if td == nil {
		return nil
	}
	if sig, ok := td.Methods[methodName]; ok {
		return sig
	}
	return nil
}

// GetMethodReturnType returns the first return type of a method, or nil if unknown.
func (g *GoTypeInfo) GetMethodReturnType(typeName, methodName string) Type {
	if g == nil {
		return nil
	}
	td := g.typeData(typeName)
	if td == nil {
		return nil
	}
	if sig, ok := td.Methods[methodName]; ok && len(sig.Returns) > 0 {
		return sig.Returns[0]
	}
	return nil
}

// ResolveTypeAlias returns the underlying type if the given name is a Go type alias,
// or nil if it's not an alias.
func (g *GoTypeInfo) ResolveTypeAlias(qualifiedName string) Type {
	if g == nil {
		return nil
	}
	// An alias a reached package declares (`os.FileInfo = fs.FileInfo`).
	if info, inner := g.reachedInfo(qualifiedName); info != nil {
		return info.TypeAliases[inner]
	}
	return g.TypeAliases[qualifiedName]
}
