package analyzer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/genheader"
	"martianoff/gala/internal/transpiler/profiler"
)

// CacheVersion is incremented when the cache format or analysis semantics
// change. This ensures stale caches from older compiler versions are
// automatically invalidated.
//
// v2 (PR #318): switched from encoding/gob to a hand-rolled binary codec.
// Decode of the largest gala_team cache entry (~417 KB) dropped from
// 3.7 ms / 43k allocs (gob) to 1.16 ms / 24.5k allocs (binary) on a
// 14900KF — the wins compound across the ~26 cached packages an apex
// transpile rehydrates. The on-disk projection is unchanged; only the
// bytes-format differs. v1 caches sit under a separate version-keyed
// directory and are pruned by the existing stale-cache GC.
//
// v3: metadata carries doc comments (TypeMetadata.Doc/FieldDocs,
// MethodMetadata.Doc, FunctionMetadata.Doc, SealedVariant.Doc). The codec
// gained a string per declaration, so v2 payloads cannot be decoded by
// this reader.
//
// v4: TypeMetadata carries FieldDefaults, the source text of shorthand
// struct field default expressions. Construction sites read it to fill an
// omitted field, so a v3 payload would silently drop every cross-package
// default back to the zero value — the exact bug the field exists to fix.
//
// v5: the package's own package-level val/var bindings (PackageVals) are
// persisted. An importer reads them to unwrap `pkg.Name` from
// std.Immutable[T]; a v4 payload carries none, so every cross-package val
// reference served from it would emit the raw wrapper again.
//
// v6: PackageVals holds exported bindings only, and each entry's name is taken
// from its map key instead of being written twice.
//
// v7: default expressions (FunctionMetadata/MethodMetadata.DefaultExprs,
// TypeMetadata.FieldDefaults) are stored as written, whitespace included, and
// carry the position of their first token (transpiler.DefaultExpr). A v6
// payload holds whitespace-stripped text, which re-parses `(a int) => a` as a
// lambda with one parameter named `aint`.
//
// v8: GoTypeInfo records which Go constants are untyped (UntypedConstants).
// A v7 payload has none, so `math.MinInt8` stored in an int8 slot would be
// wrapped with its default type again and fail to compile.
//
// v9: MethodMetadata.PointerReceiver and GoTypeData.PointerMethods record
// which methods need an addressable receiver, and GoTypeData.NoCopy which
// Go types must not be copied (GALA-E0053).
// v10: PackageVals records the names a package-level tuple destructuring
// (`val (a, b) = ...` / `var (a, b) = ...`) binds.
//
// v11: GoTypeInfo records the methods a package's hand-written .go files
// declare on its GALA types (GoKindMethodsOnly). A v10 payload has none, so a
// call of one from an importing package would be GALA-E0044 again.
//
// v12: a receiver type parameter in a recovered signature of such a method
// (`func (b Box[U]) Map(f func(U) U) Box[U]` in a library package) is recorded
// as the type parameter `U`, no longer as a type `lib.U` of the package, so
// the receiver's type arguments can be substituted for it.
//
// v13: those methods move from GoTypeInfo.Types to GoTypeInfo.GalaTypeMethods,
// so a record of them no longer collides with a Go type of the same key (a
// GALA package `fs` beside Go's `io/fs`). A v12 payload keeps them in Types,
// where they would hide such a Go type again.
//
// v14: GoExports is read from a parse of each Go file, so grouped and generic
// declarations count. GALA-E0023 checks type names against it, so a v13
// payload would report the types it missed as undefined.
//
// v15: a .gen.go another generator wrote (oapi-codegen, stringer, …) is part
// of its package: GoExports and GoTypeInfo include its declarations and the
// content hash covers it. Only the GALA transpiler's own output, told by its
// header, is left out. A v14 payload lacks those types.
//
// v16: FunctionMetadata drops its per-parameter `val` flags — a `val`
// parameter is a plain Go parameter, so call sites no longer box its
// argument. A v15 payload carries the flags in its encoding.
//
// v17: TypeMetadata records opaque types (IsOpaque, Underlying). A v16
// payload would present an imported opaque type as a field-less type.
//
// v18: an opaque type also records UnderlyingBase, its underlying type
// followed through aliases and Go named types. A v17 payload lacks it.
//
// v19: a method synthesized from a Go type records that it is Go-declared
// (MethodMetadata.GoDeclared) and, when it returns several results, their
// GALA value (Try/Tuple) as its return type. A v18 payload records only the
// first result, so a call of such a method would not be lifted.
//
// v20: a GALA function or method declaring a Go result list records it
// (GoResults). A v19 payload lacks it, so a call of such a function would not
// be lifted.
//
// v21: a sealed variant records whether it is the type's default case
// (SealedVariant.IsDefault). A v20 payload lacks it, so a match on such a type
// from another package would report a zero value it in fact matches.
//
// v22: a sealed case's companion Apply records its parameter names and its
// fields' declared defaults (DefaultExprs). A v21 payload lacks them, so a
// case constructor called without a defaulted field would not fill it.
//
// v23: TypeMetadata records whether a type is a GALA interface
// (IsInterface), which an interface literal builds, and whether a method is
// variadic (MethodMetadata.Variadic), and whether a Go signature has a type
// GALA cannot spell exactly (GoFuncSignature.Inexact). A v22 payload lacks
// them.
//
// v24: a GALA function or method declared with no result, and a Go method
// with none, records the result VoidType. A v23 payload records nil, which
// now means a result that could not be resolved.
//
// v25: TypeMetadata lists the shorthand fields stored as declared
// (StoredAsDeclared): an Immutable[T] field, or one of an alias of it, with no
// keyword. A v24 payload lacks it.
//
// v26: a non-null pointer `Ptr[T]` is recorded with its own type tag. A v25
// payload records every pointer as a nullable `*T`.
//
// v27: a method records whether its receiver is a non-null `Ptr[T]`
// (MethodMetadata.PtrReceiver). A v26 payload lacks it, so a method of
// another package declared on a Ptr receiver could be called on a nullable
// `*T`.
//
// v28: a method whose result is its receiver's type with other type
// arguments is recorded as lowered to a function (MethodMetadata.IsGeneric)
// also when either is a pointer (`Ptr[Box[T]]` returning
// `Ptr[Box[Ptr[Box[T]]]]`) or the result is the first of a Go result list. A
// v27 payload lacks the flag, so a call of one from another package would be
// emitted as a method call.
//
// v29: a generic function or method records the constraint of each type
// parameter (TypeParamConstraints). A v28 payload lacks them, so a nullable
// `*T` could be the type argument of a type parameter of another package
// whose constraint has a method T declares on a `Ptr[T]` receiver.
//
// v30: a function records whether its last parameter is variadic
// (FunctionMetadata.Variadic). A v29 payload lacks it, so the arguments past
// the first filling a variadic parameter of a function of another package
// were lowered against no type: a nullable `*T` filled a `...Ptr[T]`.
//
// v31: a package-level binding whose initializer only full expression
// inference types (a generic call, a method chain) records that type in
// PackageVals. A v30 payload records NilType, so a lambda passed to one of its
// methods from another package had no parameter type to infer.
//
// v32: a default value records its declaring side (DefaultExpr.Scope): the
// package's import path, the imports its text names and the unexported vals
// it reads. A v31 payload lacks it, so a default lowered in another package
// would name an import that package lacks, or an unexported val, unqualified.
//
// v33: a sealed case records the Go names of its fields
// (SealedVariant.GoFieldNames), and a field named like a method of its type
// is stored under a Go name of its case. A v32 payload lacks both.
//
// v34: a Go type records whether == cannot compare its values
// (GoTypeData.Incomparable, GALA-E0084). A v33 payload lacks it.
//
// v35: a method that comes with its type's declaration (an interface's
// method spec, a sealed type's case predicate, a case companion's Apply and
// Unapply) is marked (MethodMetadata.OfTypeDecl). A v34 payload lacks the
// mark, so an entry re-collected after its declaration changed form kept
// them.
//
// v36: a Go channel type is a transpiler.ChanType that keeps its element type
// and direction. A v35 payload names it as an opaque NamedType, so receiving
// from it inferred nothing.
//
// v37: an anonymous Go struct type, such as a signal channel's struct{}, is a
// transpiler.StructType. A v36 payload names it as any.
//
// v38: a method declared in another file than its type records that file
// (MethodMetadata.DefinedIn) whichever file of the package was analyzed. A
// v37 payload may leave it empty, so the method's defaults get no scope.
//
// v39: an anonymous Go struct whose field is a fixed-length array, a generic
// type instance or an inline interface is a transpiler.StructType, with the
// field typed by a fixed ArrayType, a GenericType or an InterfaceType. A v38
// payload names such a struct as any.
//
// v40: every anonymous Go struct is a transpiler.StructType, one with an
// unexported field or a variadic function field included. A v39 payload
// names such a struct as any.
//
// v41: a type parameter's constraint is a transpiler.Type, which may carry
// type arguments (`C Iterable[T, C]`). A v40 payload records it as a name.
//
// v42: a Go interface records whether it embeds comparable
// (GoTypeData.EmbedsComparable), so == on a type parameter it constrains
// compares as on one constrained by comparable, and a Go type whether its
// value method set has Equal(T) bool (GoTypeData.SelfEqual), which == then
// calls. A v41 payload lacks both.
//
// v43: a Go type alias whose target go/types could not load (a package of
// the GALA module, `type ExecutionContext = go_interop.ExecutionContext`)
// records the target as written. A v42 payload records it as unresolved.
//
// v44: a function or method that takes or returns a pointer records its
// ownership borrow summary (FunctionMetadata/MethodMetadata.Borrow). A v43
// payload lacks it, so a caller in another package would see every pointer
// it lends to that function as escaping.
//
// v45: a method with a pointer receiver records what its body does with the
// receiver (MethodMetadata.ReceiverEffects), and a Go type which of its
// pointer methods only read their receiver (GoTypeData.ReadOnlyMethods). A
// v44 payload lacks both, so every such method would count as mutating.
//
// v46: a method with an `inout` receiver and a function or method with `inout`
// parameters record them (MethodMetadata.InoutReceiver, InoutParams). A v45
// payload lacks them, so a caller would not know to lend those places.
//
// v47: a function type records its `inout` parameters (FuncType.Inout), so
// `func(inout T)` and `func(Ptr[T])` stay distinct. A v46 payload lacks them.
//
// v48: a borrow summary records ownership phase 3's non-escaping function
// parameters and its closure-aware bits (BorrowSummary.NonEscapingParams,
// ClosureReceiverBorrowed, ClosureBorrowedParams, ClosureReturnsFresh), and
// a function with only function-typed parameters gets a summary. A v47
// payload lacks them.
//
// v49: a method's ReceiverEffects record the places of its receiver it
// prints (transpiler.ReceiverPrint). A v48 payload lacks them, so a method
// that prints a field by a String that changes it would count as read-only.
//
// v50: an interface's methods record their parameter names
// (MethodMetadata.ParamNames), so a call through the interface can pass
// arguments by name. A v49 payload lacks them.
//
// v51: an instance of a generic Go function, slice, map or channel type keeps
// its type arguments wherever they spell exactly (iter.Seq2[string, int]),
// and a GoFuncSignature records its type parameters' core types (CoreTypes).
//
// v52: an entry's name starts with a hash of its package's path (see
// cachePrefix), so storing a package no longer evicts its subpackages'
// entries, and two packages no longer share a name (#1354). A v51
// directory's entries would never be evicted under the new names; the bump
// leaves the directory to the stale-cache GC.
//
// v53: a Go interface records the core type of its type set
// (GoTypeData.CoreType), so a range over a type parameter it constrains to
// an integer type binds the type parameter. A v52 payload lacks it.
//
// v54: a Go interface records whether its type set provably has no core
// type (GoTypeData.NoCoreType), which GALA-E0142 reads. A v53 payload lacks
// it.
//
// v55: a generic Go alias records its underlying type exactly (instance type
// arguments, array lengths, interface methods), as it types lambdas in slots
// of its instances. A v54 payload holds the lossy spelling.
//
// v56: a Go defined type other than a struct or an interface records its
// underlying type exactly when GALA can spell it (instance type arguments,
// array lengths). A v55 payload holds the lossy spelling.
//
// v57: a function type records a variadic last parameter (FuncType.Variadic),
// so `func(...int) int` and `func(int) int` stay distinct. A v56 payload
// lacks it.
//
// v58: a Go function's parameters and results, a Go struct's fields, a Go
// package variable and a constraint's core type are recorded exactly when
// GALA can spell them, as v56 does for a defined type's underlying type, and
// a generic Go type's methods without receiver type parameters of their own
// record the type's when they name them. A v57 payload holds the lossy
// spelling.
//
// v59: the package being compiled records its own unexported types in its Go
// functions, struct fields, variables and defined types exactly, as Go
// written in that package can spell them. A v58 payload holds the lossy
// spelling.
//
// v60: a Go alias over an array (`type Key = [32]byte`) records its underlying
// type with the array's length, an alias of an unnamed type spells exactly,
// and a defined type over an array keeps its length when its element is
// spelled lossily. A v59 payload holds the slice spelling.
//
// v62: a package records its exported `embed val` names, which a dot import
// brings in as it does the package's other vals. A v60 payload has no record
// of them.
//
// v63: a package's alias of a named type (`os.FileMode`, `IntBox = Box[int]`)
// spells exactly as its target when GALA code can import every package the
// target names. A v62 payload holds the lossy spelling.
//
// v64: a package records each exported `embed val` with its type name
// (EmbedExports), so an importer reads one as its type. A v63 payload
// holds the names only.
//
// v65: a Go type holding an anonymous struct (`*Box[struct{}]`) is recorded
// exactly in signatures, struct fields and variables, so writing it is
// GALA-E0090. A v64 payload holds the lossy spelling, which drops the
// instance's type arguments.
//
// v66: a sealed case field named `_` or `_variant` is stored under a Go name
// of its case (SealedVariant.GoFieldNames). A v65 payload names it as
// written, which the generated Go cannot hold.
//
// v67: a Go struct records the fields it gets through its embedded fields
// (GoTypeData.PromotedFields), so `f.Name` of a zip.File is typed. A v66
// payload has no record of them.
//
// v68: a Go interface records the kinds of untyped constant its type set
// rejects (GoTypeData.RejectsConsts), so a generic tail call bound only by
// such a constant stays a real call. A v67 payload lacks them.
//
// v69: a package-level var written Immutable[T] is marked as the box it is
// (PackageValMetadata.Boxed), a field a v68 payload does not have. The bump
// also drops a development build's cache of std from before the wildcard
// typed pattern change (#1674), which removed std's helpers that matched only
// `[any]` instances: that cache, keyed by the same version, holds the old
// code, which reads fields through such a binding (GALA-E0147).
//
// v70: a package-level var initialized by a bare reference to a box var of
// its package is marked as a box (PackageValMetadata.Boxed). A v69 payload
// does not mark it.
//
// v71: so is a package-level val (#1701). A v70 payload marks only vars.
//
// v72: a Go interface records the default constant types that satisfy it
// (GoTypeData.SatisfiedByDefaults), so a generic tail call bound only by a
// constant calls the instantiation Go infers. A v71 payload lacks them.
//
// v73: a package-level var or val of a slice or pointer type whose element
// is Immutable (`[]Immutable[int]`) is no box (PackageValMetadata.Boxed),
// as transpiler.IsImmutableType no longer reads it as one. A v72 payload
// marks it.
//
// v74: a package-level binding records whether Go types it as its recorded
// type in every file (PackageValMetadata.Certain), so another file reads it
// as certain, as its own file does. A v73 payload lacks the field.
//
// v75: PackageValMetadata.Boxed is gone, with the vars written Immutable[T]
// it marked (GALA-E0150). A v74 payload holds the field.
//
// v76: a Go library's exported alias of a type of its internal package
// (`type Options = opts.Options`) is recorded by its own name wherever a
// signature, field or variable names it (#1509). A v75 payload holds the
// internal target, which GALA code cannot write.
//
// v77: a Go type exact apart from the anonymous structs it holds is recorded
// exactly, and a StructType records whether its fields are (Inexact), as the
// generated Go now writes such structs when it can (#1456). A v76 payload
// holds the lossy spelling and lacks the flag.
//
// v78: an exported alias of an unexported named type (`type State = state`)
// is recorded by its own name too (#1822). A v77 payload holds the
// unexported target.
//
// v79: a binding a conversion, a lambda alone, a non-generic composite
// literal or a function-typed field's call types is certain
// (PackageValMetadata.Certain). A v78 payload records it as not.
//
// v80: std's payload holds the metadata of the prelude types it declares in
// hand-written Go (EmbeddedFS), synthesized from that Go. A v79 payload lacks
// it, and the transformer no longer registers any. A Go struct records whether
// it embeds a field (GoTypeData.Embeds).
//
// v81: a package-level binding inferred from another package's type spelled
// like a type parameter (`units.T` from a method of Box[T]) is of that type. A
// v80 payload may record the type argument. A generic alias's target
// names the alias's own type parameters bare, also beside a type of the
// package named like one (#1922).
//
// v82: a GALA method of a generic type declared in Go records the names its
// receiver gives the type parameters (MethodMetadata.ReceiverTypeParams). A v81
// payload lacks them, so a call would not substitute the type arguments.
//
// v83: a Go named string type records that it has no method Size or ByteSize
// (GoTypeData.NoSizeMethods).
const CacheVersion = "v83"

// CompilerVersion is set by the CLI to include the compiler version and git commit
// in the cache directory path. When the transpiler binary is upgraded, the cache path
// changes automatically, preventing stale entries from causing phantom errors.
// Format: "version-gitcommit" (e.g., "0.5.0-abc1234").
// If empty, only CacheVersion is used (backward compatible).
var CompilerVersion string

// binaryHash is the SHA-256 content hash of the running gala binary, computed
// once at init. The analysis cache directory uses a short prefix of it; it is
// used to invalidate the on-disk analysis cache automatically when the
// compiler binary changes — critical for unstamped "dev" builds (Version="dev",
// GitCommit="unknown") where CompilerVersion alone cannot distinguish between
// compiler revisions. Without this, recompiling the transpiler does not bust
// the cache, and cached metadata produced by an older analyzer can poison new
// builds (e.g., a per-package pkgAST that was serialized before transitive
// type-merge was introduced will still be loaded by a newer analyzer that
// expects the merged form, producing "no typeMeta for collection_immutable.Array"
// failures at the consumer side).
//
// Returns an empty string on any I/O failure; the caller treats the empty case
// as "no extra invalidation key", which preserves the previous behaviour.
var binaryHash = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	data, err := ioutil.ReadFile(exe)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}()

// BinaryHash returns the SHA-256 content hash of the running gala binary, or
// "" when it cannot be read. Other caches key on it for the same reason the
// analysis cache does: it is the one identity that changes with every rebuild
// of an unstamped binary.
func BinaryHash() string { return binaryHash }

// CachedRichAST is the serializable subset of RichAST (no parse tree).
//
// Only the package's OWN metadata is persisted on disk. Transitive
// imports are NOT inlined — instead, DirectImports lists the GALA import
// paths that the package directly references, and the analyzer is
// responsible for re-loading them (which is itself cache-served) and
// merging their metadata back into the returned RichAST after a cache
// hit. This avoids the O(N×M) blowup that occurred when every downstream
// pkgAST inlined the full transitive type closure of its imports — a
// pattern that produced multi-GB .gob files for the most-downstream
// package in a deep dependency graph.
type CachedRichAST struct {
	PackageName      string
	PackageDoc       string
	Types            map[string]*transpiler.TypeMetadata
	Functions        map[string]*transpiler.FunctionMetadata
	Packages         map[string]string
	CompanionObjects map[string]*transpiler.CompanionObjectMetadata
	GoExports        map[string][]string
	GoTypeInfo       *transpiler.GoTypeInfo
	TypeAliases      map[string]transpiler.Type
	ImportPathMap    map[string]string
	PackageVals      map[string]*transpiler.PackageValMetadata // this package's own exported package-level val/var bindings
	EmbedExports     map[string]string                         // this package's own exported `embed val`s: name -> type name
	DepsHash         string                                    // hash of transitive dependency content (for invalidation)
	DirectImports    []string                                  // GALA import paths this package directly imports (for re-merge on load)
}

// belongsToPkg reports whether a fully-qualified key like "pkgName.SymName"
// (or a bare "SymName" in main/test packages) belongs to the named package.
// Empty pkgName matches keys without a dot prefix (main/test packages).
func belongsToPkg(key, pkgName string) bool {
	dot := strings.IndexByte(key, '.')
	if dot < 0 {
		// Bare name — only main/test packages should keep these.
		return pkgName == "" || pkgName == "main" || pkgName == "test"
	}
	return key[:dot] == pkgName
}

// toCachedRichAST builds the on-disk projection of `r`. It strips the
// transitive type closure that Merge accumulated from imports, keeping
// only metadata that originated in this package. The resulting object
// is small and bounded by the package's own source size.
func toCachedRichAST(r *transpiler.RichAST, depsHash string, directImports []string) *CachedRichAST {
	if r == nil {
		return nil
	}
	pkg := r.PackageName

	// Filter Types to entries owned by this package.
	var ownTypes map[string]*transpiler.TypeMetadata
	if len(r.Types) > 0 {
		ownTypes = make(map[string]*transpiler.TypeMetadata)
		for k, v := range r.Types {
			if v == nil {
				continue
			}
			// Authoritative check: the metadata's own Package field.
			// Falls back to key-prefix when Package is unset (defensive;
			// some entries set Package="" for main/test packages).
			if v.Package == pkg {
				ownTypes[k] = v
			} else if v.Package == "" && belongsToPkg(k, pkg) {
				ownTypes[k] = v
			}
		}
	}

	// Filter Functions similarly.
	var ownFuncs map[string]*transpiler.FunctionMetadata
	if len(r.Functions) > 0 {
		ownFuncs = make(map[string]*transpiler.FunctionMetadata)
		for k, v := range r.Functions {
			if v == nil {
				continue
			}
			if v.Package == pkg {
				ownFuncs[k] = v
			} else if v.Package == "" && belongsToPkg(k, pkg) {
				ownFuncs[k] = v
			}
		}
	}

	// Filter CompanionObjects similarly.
	var ownCos map[string]*transpiler.CompanionObjectMetadata
	if len(r.CompanionObjects) > 0 {
		ownCos = make(map[string]*transpiler.CompanionObjectMetadata)
		for k, v := range r.CompanionObjects {
			if v == nil {
				continue
			}
			if v.Package == pkg {
				ownCos[k] = v
			} else if v.Package == "" && belongsToPkg(k, pkg) {
				ownCos[k] = v
			}
		}
	}

	// GoExports[pkg] is keyed by package name; keep only this package's row.
	// When pkg is "" (the analyzer's fallback uses relPath), we can't filter
	// reliably — but in that case the map is small enough to keep verbatim.
	var ownGoExports map[string][]string
	if len(r.GoExports) > 0 {
		if pkg != "" {
			if syms, ok := r.GoExports[pkg]; ok && len(syms) > 0 {
				ownGoExports = map[string][]string{pkg: syms}
			}
		} else {
			ownGoExports = r.GoExports
		}
	}

	// GoTypeInfo entries are keyed "pkgName.SymName" — keep only this package's.
	var ownGoTypeInfo *transpiler.GoTypeInfo
	if r.GoTypeInfo != nil {
		ownGoTypeInfo = filterGoTypeInfo(r.GoTypeInfo, pkg, r.OwnImportPath)
	}

	return &CachedRichAST{
		PackageName:      r.PackageName,
		PackageDoc:       r.PackageDoc,
		Types:            ownTypes,
		Functions:        ownFuncs,
		Packages:         nil, // reconstructed at load time from DirectImports
		CompanionObjects: ownCos,
		GoExports:        ownGoExports,
		GoTypeInfo:       ownGoTypeInfo,
		TypeAliases:      r.TypeAliases, // small; alias entries originate from this package's source
		ImportPathMap:    r.ImportPathMap,
		PackageVals:      r.PackageVals, // own by construction: Merge never widens it across packages
		EmbedExports:     r.EmbedExports,
		DepsHash:         depsHash,
		DirectImports:    directImports,
	}
}

// filterGoTypeInfo returns a new GoTypeInfo containing only entries keyed
// "pkgName.SymName" by the given package, or "importPath.SymName" by its own
// import path (see GoTypeInfo.AddImportPathKeys). Returns nil if no entries
// belong to this package.
func filterGoTypeInfo(g *transpiler.GoTypeInfo, pkg, ownImportPath string) *transpiler.GoTypeInfo {
	if g == nil {
		return nil
	}
	prefix := pkg + "."
	pathPrefix := ownImportPath + "."
	own := func(k string) bool {
		return strings.HasPrefix(k, prefix) || ownImportPath != "" && strings.HasPrefix(k, pathPrefix)
	}
	out := transpiler.NewGoTypeInfo()
	any := false
	for k, v := range g.Functions {
		if own(k) {
			out.Functions[k] = v
			any = true
		}
	}
	for k, v := range g.Types {
		if own(k) {
			out.Types[k] = v
			any = true
		}
	}
	for k, v := range g.Variables {
		if own(k) {
			out.Variables[k] = v
			any = true
		}
	}
	for k, v := range g.Constants {
		if own(k) {
			out.Constants[k] = v
			any = true
		}
	}
	for k, v := range g.UntypedConstants {
		if own(k) {
			out.UntypedConstants[k] = v
		}
	}
	for k, v := range g.TypeAliases {
		if own(k) {
			out.TypeAliases[k] = v
			any = true
		}
	}
	for k, v := range g.GalaTypeMethods {
		if own(k) {
			out.GalaTypeMethods[k] = v
			any = true
		}
	}
	if !any {
		return nil
	}
	return out
}

// projectOwnRichAST returns an in-memory own-only projection of `r`. It is
// the live counterpart of toCachedRichAST: produces a *RichAST (instead of
// the gob-serializable *CachedRichAST) so it can be stored in the analyzer's
// analyzedPkgs map without the transitive type closure that Merge accumulated
// from imports.
//
// Why this exists: the BatchAnalyzer keeps `analyzedPkgs[path]` for the entire
// run so std and shared deps are not re-analyzed per file. Without projection,
// each entry is the post-Merge "full closure" RichAST, which on a project
// like gala_team (16 first-party packages + ~80 transitive) blows past 16 GB
// of RSS because every package re-stores cloned (COW'd) copies of the same
// transitive types. Projection retains only the metadata that *originated* in
// this package; downstream consumers reconstruct the closure on demand by
// recursively merging direct imports' projections via mergeAnalyzedClosureAt.
//
// Tree, FilePath, SourceContent, AnalysisWarnings, EmbedDirectives, and
// ImportAliases are intentionally dropped — they belong to the per-file
// Analyze invocation, not to the package-level shared cache. PackageName,
// Types, Functions, CompanionObjects, GoExports, GoTypeInfo, TypeAliases,
// and ImportPathMap follow the same own-package filter as toCachedRichAST.
//
// Packages is set to nil; the recursive closure walker re-establishes
// path→pkgName mappings from analyzedPkgImports + analyzedPkgs[imp].PackageName.
func projectOwnRichAST(r *transpiler.RichAST) *transpiler.RichAST {
	if r == nil {
		return nil
	}
	pkg := r.PackageName

	var ownTypes map[string]*transpiler.TypeMetadata
	if len(r.Types) > 0 {
		ownTypes = make(map[string]*transpiler.TypeMetadata)
		for k, v := range r.Types {
			if v == nil {
				continue
			}
			if v.Package == pkg {
				ownTypes[k] = v
			} else if v.Package == "" && belongsToPkg(k, pkg) {
				ownTypes[k] = v
			}
		}
	}

	var ownFuncs map[string]*transpiler.FunctionMetadata
	if len(r.Functions) > 0 {
		ownFuncs = make(map[string]*transpiler.FunctionMetadata)
		for k, v := range r.Functions {
			if v == nil {
				continue
			}
			if v.Package == pkg {
				ownFuncs[k] = v
			} else if v.Package == "" && belongsToPkg(k, pkg) {
				ownFuncs[k] = v
			}
		}
	}

	var ownCos map[string]*transpiler.CompanionObjectMetadata
	if len(r.CompanionObjects) > 0 {
		ownCos = make(map[string]*transpiler.CompanionObjectMetadata)
		for k, v := range r.CompanionObjects {
			if v == nil {
				continue
			}
			if v.Package == pkg {
				ownCos[k] = v
			} else if v.Package == "" && belongsToPkg(k, pkg) {
				ownCos[k] = v
			}
		}
	}

	var ownGoExports map[string][]string
	if len(r.GoExports) > 0 {
		if pkg != "" {
			if syms, ok := r.GoExports[pkg]; ok && len(syms) > 0 {
				ownGoExports = map[string][]string{pkg: syms}
			}
		} else {
			ownGoExports = r.GoExports
		}
	}

	var ownGoTypeInfo *transpiler.GoTypeInfo
	if r.GoTypeInfo != nil {
		ownGoTypeInfo = filterGoTypeInfo(r.GoTypeInfo, pkg, r.OwnImportPath)
	}

	return &transpiler.RichAST{
		PackageName:      r.PackageName,
		PackageDoc:       r.PackageDoc,
		Types:            ownTypes,
		Functions:        ownFuncs,
		Packages:         nil, // re-established by mergeAnalyzedClosureAt walker
		CompanionObjects: ownCos,
		GoExports:        ownGoExports,
		GoTypeInfo:       ownGoTypeInfo,
		TypeAliases:      r.TypeAliases,
		ImportPathMap:    r.ImportPathMap,
		PackageVals:      r.PackageVals,
		EmbedExports:     r.EmbedExports,
		DependencyErrors: r.DependencyErrors,
	}
}

// extractDirectGalaImports returns the GALA import paths declared by the
// package whose RichAST is `r`. We reuse `r.Packages` because it is built
// up at line ~478 of Analyze with one entry per direct GALA import scanned
// from the source file (transitive paths are also added there via Merge,
// but those entries' values are still resolved by the time we project, and
// the recursive closure walker is idempotent under repeated visits — over-
// reporting is harmless, missing edges would lose types). When projecting
// the post-Merge form for storage in analyzedPkgs, we therefore record
// every Packages key as a "direct" import for traversal purposes.
//
// This is deliberately broader than the on-disk DirectImports list (which
// uses extractDirectImportPaths to read source). The on-disk list is the
// authoritative direct-import set used for cache invalidation and disk
// rehydration; the in-memory list is just a closure traversal map and only
// needs to cover all paths reachable via Merge so the walker doesn't miss
// types.
func extractDirectGalaImports(r *transpiler.RichAST) []string {
	if r == nil || len(r.Packages) == 0 {
		return nil
	}
	out := make([]string, 0, len(r.Packages))
	for path := range r.Packages {
		out = append(out, path)
	}
	return out
}

func fromCachedRichAST(c *CachedRichAST) *transpiler.RichAST {
	if c == nil {
		return nil
	}
	return &transpiler.RichAST{
		PackageName:      c.PackageName,
		PackageDoc:       c.PackageDoc,
		Types:            c.Types,
		Functions:        c.Functions,
		Packages:         c.Packages,
		CompanionObjects: c.CompanionObjects,
		GoExports:        c.GoExports,
		GoTypeInfo:       c.GoTypeInfo,
		TypeAliases:      c.TypeAliases,
		ImportPathMap:    c.ImportPathMap,
		PackageVals:      c.PackageVals,
		EmbedExports:     c.EmbedExports,
	}
}

// analysisCache handles disk-based caching of analyzed package metadata.
type analysisCache struct {
	dir     string // .gala/cache directory path
	enabled bool
}

// goSDKTag is a short hash of GoSDKIdentity for the analysis cache directory:
// cached metadata includes the Go types of hand-written Go packages, which
// depend on the SDK they were read from and its cgo setting.
var goSDKTag = sync.OnceValue(func() string {
	sum := sha256.Sum256([]byte(GoSDKIdentity()))
	return "go" + hex.EncodeToString(sum[:])[:8]
})

// newAnalysisCache creates a cache rooted at the given project directory.
// Returns a disabled cache if the directory can't be created.
//
// The cache directory path embeds:
//   - CacheVersion: bump on serialization-format changes.
//   - CompilerVersion: when stamping is active (Version + "-" + GitCommit).
//   - binaryHash: short hash of the gala binary itself, so unstamped "dev"
//     builds also invalidate when the binary changes. Without this, the
//     analyzer's serialized pkgAST from an older revision (e.g. before
//     transitive-type-merge in scanImports) could outlive the binary upgrade
//     and silently feed stale metadata to a newer transformer expecting the
//     merged shape — producing failures like
//     `firstD = NewImmutable(dirs.Get().Get(0))` typed as `Array[T]` instead
//     of `T` because `collection_immutable.Array` had been pruned from the
//     cached `directive` package's metadata.
//   - goSDKTag: the Go SDK and cgo setting Go package types were read with.
func newAnalysisCache(projectRoot string) *analysisCache {
	if projectRoot == "" {
		return &analysisCache{enabled: false}
	}
	cacheDir := CacheVersion
	if CompilerVersion != "" {
		cacheDir = CacheVersion + "-" + CompilerVersion
	}
	if binaryHash != "" {
		cacheDir = cacheDir + "-" + binaryHash[:12]
	}
	cacheDir = cacheDir + "-" + goSDKTag()
	parent := filepath.Join(projectRoot, ".gala", "cache")
	dir := filepath.Join(parent, cacheDir)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return &analysisCache{enabled: false}
	}
	// Asynchronously prune sibling cache directories whose binary hash
	// differs from the current binary's. Without this, every rebuild of
	// an unstamped dev binary leaves a fresh v1-dev-<hash>/ behind, and
	// the .gala/cache/ tree grows without bound. Pruning is gated by
	// GALA_KEEP_STALE_CACHES=1 for users who want to inspect prior
	// generations; failures are silent (best-effort cleanup).
	if os.Getenv("GALA_KEEP_STALE_CACHES") != "1" {
		go pruneStaleCaches(parent, cacheDir)
	}
	return &analysisCache{dir: dir, enabled: true}
}

// pruneStaleCaches removes sibling directories under parent that look like
// analysis caches from a previous binary (v1-* / v1-<ver>-* / v1-dev-*) but
// don't match keepName. Only directories older than staleCacheMaxAge are
// removed so that concurrent compiles using a slightly different binary
// (e.g. a rolling upgrade or two parallel invocations) don't trip on each
// other. The function is intentionally conservative: it only removes
// directories whose name starts with the CacheVersion prefix and looks
// like a cache directory.
func pruneStaleCaches(parent, keepName string) {
	// Best-effort cleanup — never crash the host. We do log the
	// recovered value to stderr so a misbehaving filesystem
	// (permission errors, OS-level corruption) leaves a breadcrumb
	// instead of being silently absorbed.
	defer func() {
		if r := recover(); r != nil {
			fmt.Fprintf(os.Stderr, "gala: pruneStaleCaches recovered from panic: %v\n", r)
		}
	}()

	entries, err := ioutil.ReadDir(parent)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-staleCacheMaxAge)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if name == keepName {
			continue
		}
		// Only consider directories that look like analysis caches: a version
		// token, optionally suffixed (e.g. "v1", "v2-dev-abcdef"). Matching ANY
		// version rather than only the current one is what lets a CacheVersion
		// bump reclaim the directories it just orphaned; keying on the current
		// version left every previous generation on disk forever.
		if !looksLikeCacheDir(name) {
			continue
		}
		if e.ModTime().After(cutoff) {
			continue
		}
		_ = os.RemoveAll(filepath.Join(parent, name))
	}
}

// looksLikeCacheDir reports whether a directory name is one of this analyzer's
// version-keyed cache directories: "v" followed by digits, optionally followed
// by "-" and a build/hash suffix (e.g. "v2", "v3-dev-abcdef").
//
// Deliberately matches every generation, not just the current CacheVersion. The
// prune runs beside the directory currently in use, so a version bump is exactly
// the moment its predecessors become garbage — and those entries run to hundreds
// of megabytes per project.
func looksLikeCacheDir(name string) bool {
	rest, ok := strings.CutPrefix(name, "v")
	if !ok {
		return false
	}
	digits := 0
	for digits < len(rest) && rest[digits] >= '0' && rest[digits] <= '9' {
		digits++
	}
	if digits == 0 {
		return false
	}
	rest = rest[digits:]
	return rest == "" || rest[0] == '-'
}

// staleCacheMaxAge is the age threshold beyond which a non-matching
// sibling cache directory is eligible for removal. 7 days is long
// enough that an active developer's hot caches survive normal use,
// but short enough that abandoned dev-build directories from prior
// branches don't accumulate indefinitely.
const staleCacheMaxAge = 7 * 24 * time.Hour

// Get retrieves a cached RichAST for the given package path and content hash.
// depsHash is the hash of transitive dependency content — must match for a valid hit.
// Returns (nil, nil) on cache miss / corruption / stale deps. On a hit, returns
// the deserialized own-only RichAST and the package's direct GALA import paths;
// the caller is responsible for re-loading and merging those imports.
func (c *analysisCache) Get(pkgPath string, contentHash string, depsHash string) (*transpiler.RichAST, []string) {
	if !c.enabled {
		return nil, nil
	}
	path := c.cachePath(pkgPath, contentHash)
	data, err := ioutil.ReadFile(path)
	if err != nil {
		return nil, nil
	}

	cached, err := decodeCachedRichAST(data)
	if err != nil || cached == nil {
		os.Remove(path)
		return nil, nil
	}

	// Validate transitive dependency hash
	if depsHash != "" && cached.DepsHash != depsHash {
		os.Remove(path)
		return nil, nil
	}

	return fromCachedRichAST(cached), cached.DirectImports
}

// Put stores a RichAST in the cache using atomic write (temp file + rename).
// This prevents parallel Bazel genrules from reading partially-written files.
// Also removes stale entries for the same package (different content hashes).
//
// The serialized form is the package's OWN metadata only — transitive imports
// are recorded as a list of direct import paths and re-loaded at Get time. This
// avoids the multi-GB blowup that occurred when each pkgAST inlined the full
// type closure of every package it transitively depended on.
func (c *analysisCache) Put(pkgPath string, contentHash string, depsHash string, richAST *transpiler.RichAST, directImports []string) {
	if !c.enabled || richAST == nil {
		return
	}
	// Clean up stale entries for this package before writing new one
	c.evictStale(pkgPath, contentHash)

	path := c.cachePath(pkgPath, contentHash)
	os.MkdirAll(filepath.Dir(path), 0755)

	// Write to a temp file first, then rename atomically.
	// This prevents concurrent readers from seeing partial writes.
	tmpFile, err := ioutil.TempFile(c.dir, ".tmp-cache-*")
	if err != nil {
		return
	}
	tmpPath := tmpFile.Name()

	cached := toCachedRichAST(richAST, depsHash, directImports)
	encoded, err := encodeCachedRichAST(cached)
	if err != nil {
		tmpFile.Close()
		os.Remove(tmpPath)
		return
	}
	if _, err := tmpFile.Write(encoded); err != nil {
		tmpFile.Close()
		os.Remove(tmpPath)
		return
	}
	tmpFile.Close()

	// Atomic rename — readers see either the old file or the new complete file
	if err := os.Rename(tmpPath, path); err != nil {
		os.Remove(tmpPath)
	}
}

// evictStale removes old cache entries for the same package with different
// content hashes. It finds them by the hash that leads their names (see
// cachePrefix) alone, which no other package's names start with, and which
// a file system that rewrites names (normalizing a non-ASCII readable part,
// say) leaves as it is.
func (c *analysisCache) evictStale(pkgPath string, keepHash string) {
	if !c.enabled {
		return
	}
	hashPrefix := pathHash(pkgPath) + "_"
	// The kept entry is told by its end, which no rewriting touches either.
	keepSuffix := cacheName("_", keepHash)

	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() && strings.HasPrefix(name, hashPrefix) && !strings.HasSuffix(name, keepSuffix) {
			os.Remove(filepath.Join(c.dir, name))
		}
	}
}

// cachePrefix is the start of the name of every entry of the package at
// pkgPath: a hash of the path (pathHash), then the path made a file name,
// for reading. Led by the hash, no package's prefix starts another's entry
// names, as the path alone did (lib_ those of lib/util; a/b_c and a_b/c,
// both a_b_c, each other's). The hash tells packages apart, so the readable
// part is cut to keep a long path's names within file-name limits.
func cachePrefix(pkgPath string) string {
	slashed := strings.ReplaceAll(pkgPath, "\\", "/")
	readable := strings.ReplaceAll(slashed, "/", "_")
	if cut := len(readable) - maxReadableCacheName; cut > 0 {
		// The cut moves on to a rune's start: a file name of invalid
		// UTF-8 is rejected (APFS) or rewritten (Windows), and then no
		// listing matches the prefix.
		for cut < len(readable) && !utf8.RuneStart(readable[cut]) {
			cut++
		}
		readable = readable[cut:]
	}
	return pathHash(pkgPath) + "_" + readable + "_"
}

// pathHash is the first 12 hex digits of the SHA-256 of pkgPath, with `\`
// made `/`: the part of the package's entry names that tells it apart.
func pathHash(pkgPath string) string {
	sum := sha256.Sum256([]byte(strings.ReplaceAll(pkgPath, "\\", "/")))
	return hex.EncodeToString(sum[:6])
}

// maxReadableCacheName bounds, in bytes, the readable part of an entry's
// name (see cachePrefix); its end, the most specific part of a path, is kept.
const maxReadableCacheName = 96

func (c *analysisCache) cachePath(pkgPath, contentHash string) string {
	return filepath.Join(c.dir, cacheName(cachePrefix(pkgPath), contentHash))
}

// cacheName is the name of the entry for contentHash of the package whose
// prefix is prefix. The extension is decorative — the directory's
// CacheVersion key is the real format identifier. Kept as ".bin" for v2 to
// make the binary codec switch visible at a glance when inspecting the cache
// tree.
func cacheName(prefix, contentHash string) string {
	return prefix + contentHash[:12] + ".bin"
}

// pkgFingerprint is the per-process memo of the three derived quantities
// the analyzer pulls out of a package directory on every analyzePackage call:
// the source content hash, the imports hash, and the sorted direct-import
// list. Computing each one independently — as the original code did — costs
// three full file reads of every .gala/.go file in the package, which on
// the apex transpile of a project like gala_team (~100 transitive packages,
// ~5 files each) explodes to 1500+ tiny reads. On ubuntu-latest's I/O-
// bound CI runners that round-trips through readahead/page-cache and slows
// the cmd/main.gala apex transpile to 600+ s, even after PR #316
// concentrated cold-start cost in a single process.
//
// We key by (dirPath, dirModTime, fileCount) so a write to the directory
// (touch / new / delete) invalidates the entry on the next access. Within
// a stable build that signature is invariant, so the heavy reads happen
// once per package per worker process instead of (3 × visits-during-walk).
type pkgFingerprint struct {
	contentHash   string
	depsHash      string
	directImports []string
}

type pkgFingerprintCache struct {
	mu      sync.Mutex
	entries map[string]*pkgFingerprintEntry
}

type pkgFingerprintEntry struct {
	dirSize int64     // st.Size() of the directory inode
	mtime   time.Time // st.ModTime() of the directory inode
	count   int       // number of relevant non-test files
	fp      pkgFingerprint
}

var fpCache = &pkgFingerprintCache{
	entries: make(map[string]*pkgFingerprintEntry),
}

// pkgFingerprintForDir returns the (cached) content hash, deps hash, and
// direct-imports list for a package directory. On cache miss it does ONE
// pass over the directory, ONE read per file, and computes all three
// derived values from the same buffer — vs the previous three-pass shape
// that read every file three times. The result is memoized per process
// keyed by (dirPath, directory mtime + size + entry count) so a churn-
// free build pays the read cost once per package per worker process.
func pkgFingerprintForDir(dirPath string) pkgFingerprint {
	dirInfo, err := os.Stat(dirPath)
	if err != nil {
		return pkgFingerprint{}
	}
	files, err := ioutil.ReadDir(dirPath)
	if err != nil {
		return pkgFingerprint{}
	}
	// First pass: collect only the relevant filenames so the cache key
	// doesn't oscillate when irrelevant files are touched (Bazel sandbox
	// drops have a habit of scattering symlinks). Sort for hash stability.
	type fileEntry struct {
		name   string
		isGala bool
	}
	var entries []fileEntry
	for _, f := range files {
		if f.IsDir() {
			continue
		}
		name := f.Name()
		ext := filepath.Ext(name)
		if ext != ".gala" && ext != ".go" {
			continue
		}
		if strings.HasSuffix(name, "_test.gala") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		entries = append(entries, fileEntry{name: name, isGala: ext == ".gala"})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].name < entries[j].name })

	fpCache.mu.Lock()
	if e, ok := fpCache.entries[dirPath]; ok {
		if e.mtime.Equal(dirInfo.ModTime()) && e.dirSize == dirInfo.Size() && e.count == len(entries) {
			fp := e.fp
			fpCache.mu.Unlock()
			return fp
		}
	}
	fpCache.mu.Unlock()

	// Cache miss: do the heavy work once, then memoize. Read each file
	// exactly once; both the content hash and the import-line scan share
	// the same buffer.
	contentH := sha256.New()
	importSet := make(map[string]struct{})
	for _, e := range entries {
		content, err := ioutil.ReadFile(filepath.Join(dirPath, e.name))
		if err != nil {
			return pkgFingerprint{}
		}
		// The transpiler's own output restates the .gala source already
		// hashed; any other Go file, a .gen.go another generator wrote
		// included, is read by the analysis and so keys it.
		if genheader.Stale(e.name, content) {
			continue
		}
		contentH.Write([]byte(e.name))
		contentH.Write(content)
		// Imports only come from .gala source — scan the same buffer.
		if e.isGala {
			scanImportsLineByLine(content, importSet)
		}
	}
	// Read from files that are no other input, tests among them.
	if slices.ContainsFunc(entries, func(e fileEntry) bool { return !e.isGala }) {
		contentH.Write([]byte(SizeMethodsKey(dirPath)))
	}
	directImports := make([]string, 0, len(importSet))
	for p := range importSet {
		directImports = append(directImports, p)
	}
	sort.Strings(directImports)
	depsH := sha256.New()
	for _, p := range directImports {
		depsH.Write([]byte(p))
	}
	fp := pkgFingerprint{
		contentHash:   hex.EncodeToString(contentH.Sum(nil)),
		depsHash:      hex.EncodeToString(depsH.Sum(nil)),
		directImports: directImports,
	}
	fpCache.mu.Lock()
	fpCache.entries[dirPath] = &pkgFingerprintEntry{
		dirSize: dirInfo.Size(),
		mtime:   dirInfo.ModTime(),
		count:   len(entries),
		fp:      fp,
	}
	fpCache.mu.Unlock()
	return fp
}

// scanImportsLineByLine extracts quoted "path/with/slashes" import strings
// from a .gala source buffer. Mirrors the original line-based scan; we
// pull it into a helper so the fingerprint loop and the test path can
// share the implementation without re-reading the file.
func scanImportsLineByLine(content []byte, into map[string]struct{}) {
	for _, line := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimSpace(line)
		if idx := strings.Index(trimmed, "\""); idx >= 0 {
			if end := strings.Index(trimmed[idx+1:], "\""); end >= 0 {
				importPath := trimmed[idx+1 : idx+1+end]
				if strings.Contains(importPath, "/") {
					into[importPath] = struct{}{}
				}
			}
		}
	}
}

// hashPackageDir computes a content hash for all .gala and .go files in a directory.
// Memoized by pkgFingerprintForDir; see that function for cache semantics.
func hashPackageDir(dirPath string) string {
	return pkgFingerprintForDir(dirPath).contentHash
}

// hashImportPaths computes a hash of the import paths found in .gala files in a directory.
// This is used as a "dependency identity" — if imports change, the cache invalidates.
// Combined with the content hash of each resolved dependency, this ensures transitive
// invalidation when any dependency's source changes.
func hashImportPaths(dirPath string) string {
	return pkgFingerprintForDir(dirPath).depsHash
}

// extractDirectImportPaths reads all non-test .gala files in dirPath and
// returns the set of import paths that appear in their import declarations.
// Memoized by pkgFingerprintForDir.
//
// The list is sorted and deduplicated so it can be persisted in a cache
// entry and replayed deterministically.
//
// This is a quick line-based scan (no full parse) that mirrors the
// scan used by hashImportPaths. It treats any quoted string containing a
// "/" on a non-comment line as a possible import. The analyzer further
// filters this list — entries that don't resolve to GALA packages are
// silently ignored at re-merge time.
func extractDirectImportPaths(dirPath string) []string {
	src := pkgFingerprintForDir(dirPath).directImports
	if src == nil {
		return nil
	}
	// Defensive copy so callers that append/sort don't mutate the cached slice.
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// findProjectRoot walks up from startDir looking for go.mod or gala.mod.
func findProjectRoot(startDir string) string {
	dir := startDir
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		if _, err := os.Stat(filepath.Join(dir, "gala.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

// logCache prints a cache hit/miss message if profiling is enabled.
func logCache(hit bool, pkgPath string, elapsed time.Duration) {
	if !profiler.Enabled {
		return
	}
	status := "MISS"
	if hit {
		status = "HIT"
	}
	fmt.Fprintf(os.Stderr, "    [cache] %-5s %-30s %s\n", status, pkgPath, elapsed.Round(time.Millisecond))
}
