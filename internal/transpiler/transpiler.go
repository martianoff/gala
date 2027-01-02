package transpiler

import (
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"martianoff/gala/galaerr"
	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/transpiler/profiler"
)

// LineMarkerPrefix is the identifier prefix the transformer stamps onto each
// statement and top-level declaration it emits, encoding the originating GALA
// source line (e.g. "__gala_line_12"). The Go AST cannot attach a `//line`
// pragma to a synthetic (token.NoPos) node, so — mirroring insertEmbedDirectives
// for //go:embed — a post-generation text pass (insertLineDirectives) rewrites
// each marker into a column-0 Go `//line <file>:<n>` directive. This makes
// runtime panics and stack traces report GALA positions (foo.gala:12) instead
// of generated-Go positions.
const LineMarkerPrefix = "__gala_line_"

// LineMarkerName returns the marker identifier for a given 1-based GALA source
// line. Statement markers are emitted as a bare identifier expression statement
// (`__gala_line_12`); top-level markers as `var __gala_line_12 int`. Both forms
// survive gofmt re-parsing and are recognized by insertLineDirectives.
func LineMarkerName(line int) string {
	return LineMarkerPrefix + strconv.Itoa(line)
}

// Type and function name constants for the std library.
// These provide semantic names for commonly used std types and functions.
// For std package metadata (exports, conflict detection), use the registry package.
const (
	TypeOption      = "Option"
	TypeImmutable   = "Immutable"
	TypeTuple       = "Tuple"
	TypeTuple3      = "Tuple3"
	TypeTuple4      = "Tuple4"
	TypeTuple5      = "Tuple5"
	TypeTuple6      = "Tuple6"
	TypeTuple7      = "Tuple7"
	TypeTuple8      = "Tuple8"
	TypeTuple9      = "Tuple9"
	TypeTuple10     = "Tuple10"
	TypeEither      = "Either"
	TypeTry         = "Try"
	TypeTraversable = "Traversable"
	TypeIterable    = "Iterable"
	TypeEmbeddedFS  = "EmbeddedFS"

	FuncSome         = "Some"
	FuncNone         = "None"
	FuncLeft         = "Left"
	FuncRight        = "Right"
	FuncSuccess      = "Success"
	FuncFailure      = "Failure"
	FuncNewImmutable  = "NewImmutable"
	FuncNewEmbeddedFS = "NewEmbeddedFS"
	FuncCopy          = "Copy"
	MethodGet        = "Get"
	MethodGetAny     = "GetAny"
	// FuncAddrOfCopy gives a pointer-receiver method an addressable copy of a
	// receiver Go cannot address (a val's Get(), a call result).
	FuncAddrOfCopy = "AddrOfCopy"
	// FuncEqualComparable is == on a type parameter constrained by
	// comparable: Go's ==, else the values' Equal.
	FuncEqualComparable = "EqualComparable"

	// Sendable is the transparent concurrency-boundary marker. A parameter
	// typed `Sendable[F]` behaves EXACTLY like its inner type `F` for
	// type-checking and code generation (it has no runtime representation and
	// never appears in generated Go), but it flags the parameter position as a
	// goroutine boundary: an explicit lambda or by-name thunk passed there is
	// subject to the compile-time capture-safety check (GALA-E0037). It is a
	// language-level marker any library can apply to its own boundary
	// parameters; the checker keys off this type, never off specific function
	// names.
	TypeSendable = "Sendable"

	// AsyncCallback is the weaker boundary marker, as transparent as Sendable:
	// `AsyncCallback[F]` marks a function that runs on another goroutine once
	// some value is ready. Its captures are checked for reassignable `var`s
	// only (GALA-E0037); a captured `val` of any type is allowed.
	TypeAsyncCallback = "AsyncCallback"
)

// EmbedDirective represents a single `embed val` declaration parsed from GALA source.
type EmbedDirective struct {
	VarName  string   // GALA variable name (e.g., "static")
	GoVar    string   // Go variable name for //go:embed target (e.g., "_embed_static" for EmbeddedFS, or same as VarName for string)
	Patterns []string // Embed patterns (e.g., ["static/*", "templates/*.html"])
	TypeName string   // Declared type: "string", "EmbeddedFS", or "" (infer)
}

// PackageValMetadata describes a package-level `val`/`var` declaration so that
// references from other files of the same package — and, through
// RichAST.ImportedVals, from other packages — resolve correctly.
//
// A package-level `val` lowers to a `std.Immutable[T]` value; reading it
// requires a `.Get()` unwrap before it can be passed where a plain `T` is
// expected. The transformer inserts that unwrap when it knows the identifier
// is a val, but it only learns this from declarations in the file it is
// currently transforming. Recording every package file's val/var symbols here
// lets the transformer pre-register them, so a cross-file reference unwraps
// the same way a same-file one does.
type PackageValMetadata struct {
	Name  string
	Type  Type // declared/inferred element type T (NilType when unknown)
	IsVal bool // true for `val` (Immutable-wrapped); false for `var` (plain)
	// Certain marks a binding Go types as Type in every file that reads it:
	// one with a written type, or one whose initializer has a type the
	// transformer knows as Go does (a literal, a call of a non-generic
	// function or constructor, a generic call whose type arguments bind as
	// Go binds them, or another such binding).
	Certain bool
	// Captures and Values say what a function value captures, as its
	// initializer shows it: the names free in the lambdas the initializer is or
	// chooses between, and the names whose values it may take (`val h = g`). The
	// capture check (GALA-E0037) follows them to a `var`, for the file's own
	// package only, so the analysis cache leaves them out.
	Captures, Values []string

	// Documentation and provenance, recorded for the same reason every other
	// declaration records them: a package-level binding is a documented symbol
	// of its package, and hover has nowhere else to read its doc comment from.
	Doc       string
	Pos       SourcePos // the binding's own identifier, not the val/var keyword
	DefinedIn string    // absolute path of the file declaring it
}

// RichAST provides metadata about a Gala source file.
type RichAST struct {
	PackageName      string
	OwnImportPath    string // this package's import path, when known; types carrying it are emitted unqualified
	// OwnGoModImportPath is this package's import path by its go.mod alone,
	// when known: the path Go tooling checks the internal-package rule
	// against, which differs from OwnImportPath when gala.mod and go.mod
	// declare different module paths (GALA-E0143).
	OwnGoModImportPath string
	Types            map[string]*TypeMetadata
	Functions        map[string]*FunctionMetadata
	Packages         map[string]string                   // path -> pkgName
	ImportAliases    map[string]string                   // alias -> pkgName (e.g., "im" -> "collection_immutable")
	CompanionObjects map[string]*CompanionObjectMetadata // companion name -> metadata
	GoExports        map[string][]string                 // pkgName -> exported symbol names (from Go-only packages)
	GoTypeInfo       *GoTypeInfo                         // type info extracted from Go source files and packages
	// GoReadOnlyMethods gives, for a Go type by its package's import path
	// and its name, the pointer methods that only read their receiver (see
	// GoTypeData.ReadOnlyMethods), reading the package's Go source on first
	// use. Nil when no lookup is available.
	GoReadOnlyMethods func(importPath, typeName string) map[string]bool
	TypeAliases      map[string]Type                     // type alias name -> underlying type (e.g., "Handler" -> func(Request) Future[Response])
	EmbedDirectives  []EmbedDirective                    // embed val declarations
	// PackageEmbedVals holds the `embed val` declarations of every file of
	// the package, this one and its siblings, by name, each with its
	// EmbedDirective.TypeName; EmbedDirectives has this file's only.
	PackageEmbedVals map[string]string
	PackageVals      map[string]*PackageValMetadata      // package-level val/var name -> metadata (for cross-file Immutable unwrap)
	ImportedVals     map[string]map[string]*PackageValMetadata // import path -> exported package-level val/var name -> metadata (see AddImportedVals)
	// EmbedExports holds the exported `embed val`s this package
	// declares, which no PackageVals entry holds, by name, each with its
	// EmbedDirective.TypeName, for its importers (ImportedEmbedVals): they
	// read and dot-import them as the generated Go vars they are.
	EmbedExports map[string]string
	// ImportedEmbedVals holds, by import path, the EmbedExports of each
	// imported GALA package (see AddImportedEmbedVals).
	ImportedEmbedVals map[string]map[string]string
	// PackageKeys holds, by import path, the key each imported package is
	// recorded under when another package of its name is reached too (see
	// PackageKey); a package absent from it is recorded under its name.
	PackageKeys map[string]string
	// MergedPackages holds, by package name, the import path of the imported
	// package merged under that name, for finding a second package of it.
	MergedPackages map[string]string
	ImportPathMap    map[string]string                   // GALA import path -> actual Go module path (when they differ due to VCS host prefix)
	GoImportNames    map[string]string                   // this file's Go import path -> the package's real name, when the loaded Go package tells it (k8s.io/api/core/v1 -> v1)
	// GoDotImportExports holds, for each Go package this file dot-imports,
	// by import path, the exported package-level names the package itself
	// declares (nil when it did not load). GoTypeInfo cannot tell them: it
	// files a package's names under its name, which every package of that
	// name shares (math/rand, crypto/rand), beside the types its API reaches.
	GoDotImportExports map[string][]string
	// ReachedGalaPackages holds the name of every GALA package merged into r, by
	// import path. Packages leaves out those named like a program's own
	// (`main`, `test`), whose declarations are recorded under bare names.
	ReachedGalaPackages map[string]string
	// PackageImportPaths holds the GALA import paths written by this file or a sibling.
	PackageImportPaths map[string]bool
	FilePath         string                              // source file path (for error reporting)
	SourceContent    string                              // raw source text (for error snippets)
	AnalysisWarnings []string                            // warnings from package analysis (e.g., unresolved GALA imports)
	PackageDoc       string                              // doc comment above the `package` clause

	// SiblingSyntaxErrors holds the syntax errors (each stamped with its own
	// file) of the package's other files that did not parse, or nil. Those
	// files are missing from the analysis, so an error a later phase finds in
	// this file is likely their cascade; ReportSiblingSyntaxErrors reports
	// them instead.
	SiblingSyntaxErrors error

	// DependencyErrors holds, for each GALA package of the metadata (an
	// imported one, at any depth) a file of which the analysis had to leave
	// out, the error that file failed with, stamped with its own file. Such a
	// package's metadata is partial, so an error a later phase finds in this
	// file is likely their cascade; ReportDependencyErrors reports them
	// instead. Merge carries them, with the metadata they qualify; the
	// analysis cache never holds a package that has any.
	DependencyErrors []error

	// OwnGoTypes holds the bare names of the types (and type aliases) the
	// package's own hand-written .go files declare. GoTypeInfo cannot answer
	// this: it is keyed by package NAME and also holds every imported Go
	// package, so `list.List` from container/list and a `List` declared by a
	// package named list share a key.
	OwnGoTypes map[string]bool

	// ReceiverDotImports holds, by the bare name of each receiver type of this
	// file's methods that another file of the package declares, the GALA
	// packages that file dot-imports. A method's signature may name their
	// types bare, the allowance GALA-E0025 makes for method signatures; its
	// body may not. Per-file, never merged or cached.
	ReceiverDotImports map[string][]string

	// Docs is this file's doc-comment table from the parse that produced Native,
	// keyed by the line and column of each documented declaration's first
	// token (see parser.DocKey). The transpile pipeline sets it so
	// the transformer can carry documentation into the generated Go; it is
	// per-file and never merged or cached.
	Docs galaparser.Docs

	// Native is the native-tree handle of the parse of this file, or
	// nil. The transpile pipeline sets it for the transform, whose top-level
	// walk reads the native tree when there is one (see the transformer's
	// walkSource), and drops it after; it is per-file and never merged or
	// cached.
	Native *galaparser.Native

	// OwnBorrowSummaries records the borrow summaries (BorrowSummary) of
	// the analyzed package's own functions and methods in their metadata,
	// on its first call; later calls do nothing. An imported package's
	// metadata carries them already. The analyzed package's are computed
	// only when a check needs them (an `inout` place lent to a method of
	// the package). It holds the native trees of the package's files, so
	// the pipeline drops it after the transform, as it drops Native. Nil
	// when the analysis did not set it.
	OwnBorrowSummaries func()
}

// ReportSiblingSyntaxErrors returns what to report for err, a failure of a
// phase after analysis: the package's sibling syntax errors when there are
// any, err otherwise. Like the Go compiler, a package with a file that does
// not parse reports that, not the undefined names it leads to elsewhere.
func (r *RichAST) ReportSiblingSyntaxErrors(err error) error {
	if err != nil && r != nil && r.SiblingSyntaxErrors != nil {
		return r.SiblingSyntaxErrors
	}
	return err
}

// ReportDependencyErrors returns what to report for err, a failure of a
// phase after analysis: the errors of the imported packages whose metadata
// is partial when there are any, err otherwise. Like the Go compiler, a
// package whose dependency does not compile reports the dependency's error,
// not what its missing declarations lead to in the importer.
func (r *RichAST) ReportDependencyErrors(err error) error {
	if err == nil || r == nil || len(r.DependencyErrors) == 0 || isTransformerPanic(err) {
		return err
	}
	if len(r.DependencyErrors) == 1 {
		return r.DependencyErrors[0]
	}
	return &galaerr.MultiError{Errors: slices.Clone(r.DependencyErrors)}
}

// isTransformerPanic reports whether err is a transpiler bug (GALA-E0017),
// which no dependency's error explains.
func isTransformerPanic(err error) bool {
	var se *galaerr.SemanticError
	return errors.As(err, &se) && se.Code == galaerr.CodeInternalTransformerPanic
}

// AddDependencyErrors adds to r.DependencyErrors each of errs, and each error
// of a galaerr.MultiError among them, that it does not hold yet: a package
// reached through two importers brings its errors twice. The slice is never
// appended to in place, as another RichAST may share it.
func (r *RichAST) AddDependencyErrors(errs ...error) {
	for _, err := range errs {
		var multi *galaerr.MultiError
		if errors.As(err, &multi) {
			r.AddDependencyErrors(multi.Errors...)
			continue
		}
		if !slices.ContainsFunc(r.DependencyErrors, func(e error) bool { return errors.Is(e, err) }) {
			r.DependencyErrors = append(slices.Clip(r.DependencyErrors), err)
		}
	}
}

// Merge combines metadata from another RichAST into this one.
//
// Pure read on `other`. When a key collides we copy `existing` before
// adding fields/methods, so neither `r` nor `other` ever observes a
// `TypeMetadata` mutation made on behalf of a third RichAST. Without
// the copy-on-write, repeated cross-package merges mutate cached
// `TypeMetadata.Methods` maps in place — which (a) races across
// concurrent analyses and (b) inflates each on-disk cache entry with
// methods accumulated from every package that ever transited the
// shared pointer (gala_team's app/cli cache reached 4.3 GB before the
// fix landed).
func (r *RichAST) Merge(other *RichAST) {
	if other == nil {
		return
	}
	r.AddDependencyErrors(other.DependencyErrors...)
	if r.Types == nil {
		r.Types = make(map[string]*TypeMetadata)
	}
	if r.Functions == nil {
		r.Functions = make(map[string]*FunctionMetadata)
	}
	if r.Packages == nil {
		r.Packages = make(map[string]string)
	}
	if r.CompanionObjects == nil {
		r.CompanionObjects = make(map[string]*CompanionObjectMetadata)
	}
	for k, v := range other.Types {
		existing, ok := r.Types[k]
		if !ok {
			r.Types[k] = v
			continue
		}
		// Decide whether `existing` needs any change. If `v` brings no
		// new methods, fields, type-params, or sealed-variant info, the
		// existing pointer can stand as-is.
		methodsToAdd := 0
		for mn := range v.Methods {
			if _, present := existing.Methods[mn]; !present {
				methodsToAdd++
			}
		}
		fieldsNeeded := len(v.FieldNames) > 0 && len(existing.FieldNames) == 0
		typeParamsNeeded := len(v.TypeParams) > 0 && len(existing.TypeParams) == 0
		sealedNeeded := v.IsSealed && !existing.IsSealed
		interfaceNeeded := v.IsInterface && !existing.IsInterface
		opaqueNeeded := v.IsOpaque && (!existing.IsOpaque || (existing.UnderlyingBase == nil && v.UnderlyingBase != nil))
		docNeeded := v.Doc != "" && existing.Doc == ""
		fieldDocsNeeded := len(v.FieldDocs) > 0 && len(existing.FieldDocs) == 0
		if methodsToAdd == 0 && !fieldsNeeded && !typeParamsNeeded && !sealedNeeded && !interfaceNeeded && !opaqueNeeded &&
			!docNeeded && !fieldDocsNeeded {
			continue
		}
		// Copy-on-write: clone `existing` so we never mutate a pointer
		// that another RichAST (e.g. the analyzer's std cache) shares.
		copied := *existing
		if methodsToAdd > 0 {
			merged := make(map[string]*MethodMetadata, len(existing.Methods)+methodsToAdd)
			for mn, mm := range existing.Methods {
				merged[mn] = mm
			}
			for mn, mm := range v.Methods {
				if _, present := merged[mn]; !present {
					merged[mn] = mm
				}
			}
			copied.Methods = merged
		}
		if fieldsNeeded {
			copied.Fields = v.Fields
			copied.FieldNames = v.FieldNames
			copied.ImmutFlags = v.ImmutFlags
			copied.StoredAsDeclared = v.StoredAsDeclared
		}
		if typeParamsNeeded {
			copied.TypeParams = v.TypeParams
			copied.TypeParamConstraints = v.TypeParamConstraints
		}
		if interfaceNeeded {
			copied.IsInterface = true
		}
		if sealedNeeded {
			copied.IsSealed = v.IsSealed
			copied.SealedVariants = v.SealedVariants
		}
		if opaqueNeeded {
			copied.IsOpaque = true
			copied.Underlying = v.Underlying
			copied.UnderlyingBase = v.UnderlyingBase
		}
		if docNeeded {
			copied.Doc = v.Doc
		}
		if fieldDocsNeeded {
			// Clone rather than alias. The analyzer writes into FieldDocs as it
			// walks a struct body (addFieldDoc), so a shared map would let one
			// RichAST mutate another's metadata — exactly the hazard the
			// copy-on-write above exists to prevent.
			cloned := make(map[string]string, len(v.FieldDocs))
			for fn, fd := range v.FieldDocs {
				cloned[fn] = fd
			}
			copied.FieldDocs = cloned
		}
		r.Types[k] = &copied
	}
	for k, v := range other.Functions {
		r.Functions[k] = v
	}
	for k, v := range other.Packages {
		r.Packages[k] = v
	}
	// Which packages are keyed (see PackageKey) travels with the names.
	for k, v := range other.PackageKeys {
		if r.PackageKeys == nil {
			r.PackageKeys = make(map[string]string)
		}
		r.PackageKeys[k] = v
	}
	for k, v := range other.MergedPackages {
		if _, keyed := r.PackageKeys[v]; keyed {
			continue
		}
		if r.MergedPackages == nil {
			r.MergedPackages = make(map[string]string)
		}
		if _, ok := r.MergedPackages[k]; !ok {
			r.MergedPackages[k] = v
		}
	}
	if len(other.ImportAliases) > 0 {
		if r.ImportAliases == nil {
			r.ImportAliases = make(map[string]string)
		}
		for k, v := range other.ImportAliases {
			r.ImportAliases[k] = v
		}
	}
	for k, v := range other.CompanionObjects {
		r.CompanionObjects[k] = v
	}
	if len(other.GoExports) > 0 {
		if r.GoExports == nil {
			r.GoExports = make(map[string][]string)
		}
		for pkg, symbols := range other.GoExports {
			r.GoExports[pkg] = append(r.GoExports[pkg], symbols...)
		}
	}
	if other.GoTypeInfo != nil {
		if r.GoTypeInfo == nil {
			r.GoTypeInfo = NewGoTypeInfo()
		}
		r.GoTypeInfo.Merge(other.GoTypeInfo)
	}
	if len(other.TypeAliases) > 0 {
		if r.TypeAliases == nil {
			r.TypeAliases = make(map[string]Type)
		}
		// A bare key is an alias a file of other's package declares, as its
		// siblings see it; another package names it qualified (`lib.Seq`,
		// see addQualifiedTypeAliases). Folded into an importer, the bare key
		// would make the importer's own `Seq` read as the import's alias.
		foreign := r.PackageName != "" && other.PackageName != "" && r.PackageName != other.PackageName ||
			r.OwnImportPath != "" && other.OwnImportPath != "" && r.OwnImportPath != other.OwnImportPath
		for k, v := range other.TypeAliases {
			if foreign && !strings.Contains(k, ".") {
				continue
			}
			r.TypeAliases[k] = v
		}
	}
	// PackageDoc describes the package being analyzed, so it may only travel
	// between files of that SAME package. Merge is also how an import closure
	// is folded in, and without the name check an undocumented package would
	// adopt the first documented dependency's package doc — then persist it to
	// the on-disk cache.
	if r.PackageDoc == "" && r.PackageName != "" && r.PackageName == other.PackageName {
		r.PackageDoc = other.PackageDoc
	}
	if len(other.ImportPathMap) > 0 {
		if r.ImportPathMap == nil {
			r.ImportPathMap = make(map[string]string)
		}
		for k, v := range other.ImportPathMap {
			r.ImportPathMap[k] = v
		}
	}
}

// AddImportedVals records the exported package-level bindings of the GALA
// package at importPath. Keyed by path, so two imported packages that share a
// name never collide; kept apart from PackageVals, which the transformer
// pre-registers as the current package's own unqualified names.
func (r *RichAST) AddImportedVals(importPath string, vals map[string]*PackageValMetadata) {
	if len(vals) == 0 {
		return
	}
	if r.ImportedVals == nil {
		r.ImportedVals = make(map[string]map[string]*PackageValMetadata)
	}
	if _, ok := r.ImportedVals[importPath]; !ok {
		r.ImportedVals[importPath] = vals // shared and read-only: one package's own bindings
	}
}

// AddImportedEmbedVals records the exported `embed val`s of the GALA package
// at importPath, as AddImportedVals does its other bindings.
func (r *RichAST) AddImportedEmbedVals(importPath string, vals map[string]string) {
	if len(vals) == 0 {
		return
	}
	if r.ImportedEmbedVals == nil {
		r.ImportedEmbedVals = make(map[string]map[string]string)
	}
	if _, ok := r.ImportedEmbedVals[importPath]; !ok {
		r.ImportedEmbedVals[importPath] = vals // shared and read-only
	}
}

// PreferPackageVal reports whether candidate should replace existing as the
// record of a package-level binding: a known type is never traded for an
// unknown one (a nil Type counts as unknown), and a nil candidate never wins.
func PreferPackageVal(existing, candidate *PackageValMetadata) bool {
	if candidate == nil {
		return false
	}
	return existing == nil || (IsUnusable(existing.Type) && !IsUnusable(candidate.Type))
}

type TypeMetadata struct {
	Name                 string
	Package              string
	Doc                  string            // Doc comment above the declaration ("" when undocumented)
	FieldDocs            map[string]string // Field name -> doc comment
	Pos                  SourcePos         // Position of the type name identifier in DefinedIn
	Methods              map[string]*MethodMetadata
	Fields               map[string]Type // Name -> Type
	FieldNames           []string        // To preserve order
	FieldPositions       map[string]SourcePos // Name -> (line, column) of the field declaration identifier
	// FieldDefaults maps a field name to its declared default expression, for
	// the shorthand form `struct Cfg(Tries int = 3)`. A field absent from this
	// map is required: constructing the struct with call syntax and omitting it
	// is an error. The text is re-parsed and transformed at each construction
	// site, so the default is evaluated per construction — matching how
	// function parameter defaults behave.
	FieldDefaults map[string]DefaultExpr
	// IsShorthand is true when the type came from the shorthand form
	// `struct Cfg(Name string, Tries int = 3)` rather than the block form
	// `type Cfg struct { ... }`.
	//
	// It gates the required-field check on call-syntax construction. The
	// shorthand's field list IS a constructor signature — it reuses the
	// grammar's `parameter` rule, so a field can be made optional with
	// `= value`. Block-form fields have no such syntax, so requiring all of
	// them would leave no way to opt out; block structs keep Go's partial
	// construction.
	IsShorthand          bool
	// IsInterface is true for a GALA interface declaration
	// `type Repo interface { ... }`. Companion objects and fieldless block
	// structs share an interface's shape (methods, no fields), so the shape
	// alone cannot tell them apart.
	IsInterface          bool
	TypeParams           []string
	TypeParamConstraints map[string]Type // TypeParam name -> constraint (e.g., "T" -> comparable); see ConstraintIs
	ImmutFlags           []bool
	// StoredAsDeclared marks, by position, the shorthand fields declared
	// without a keyword as Immutable[T] or an alias of it. Such a field is
	// stored as declared, not wrapped in another Immutable, and Fields records
	// it as T.
	StoredAsDeclared []bool
	IsSealed             bool            // True if this type was generated from a sealed type declaration
	SealedVariants       []SealedVariant // Variant info for sealed types (empty for non-sealed)
	DefinedIn            string          // Source file where the type definition (fields/variants) was first seen
	// IsOpaque is true for `opaque type UserID int64`: a distinct Go defined
	// type whose representation is Underlying. It is never a type alias:
	// inference, unification and method lookup never see through it. Only
	// the codec, numeric-slot admission and the Sendable/Shareable checker do.
	IsOpaque   bool
	Underlying Type // the declared underlying type of an opaque type; nil otherwise
	// UnderlyingBase is Underlying followed through aliases and Go named
	// types to the type Go sees at the bottom (`opaque type Flag Switch`
	// with `type Switch bool` has base bool), resolved by the analyzer in
	// the declaring package. Nil when not resolved.
	UnderlyingBase Type
}

// HasDefaultCase reports whether m is a sealed type with a `default case`, its
// zero value.
func (m *TypeMetadata) HasDefaultCase() bool {
	return m != nil && slices.ContainsFunc(m.SealedVariants, func(v SealedVariant) bool { return v.IsDefault })
}

// OpaqueUnderlying returns the type an opaque type is declared over, and false
// when m is nil, not an opaque type, or its underlying type is unknown.
func (m *TypeMetadata) OpaqueUnderlying() (Type, bool) {
	if m == nil || !m.IsOpaque || m.Underlying == nil || m.Underlying.IsNil() {
		return nil, false
	}
	return m.Underlying, true
}

// SynthesizedOpaqueMethods describes the methods the transpiler generates on
// an opaque type: Hash, and Compare unless the underlying type is bool,
// judged on UnderlyingBase so an alias or Go named type over bool counts (the
// transformer's transformOpaqueTypeDeclaration is the authority). Each is
// left out when the type declares it itself, in GALA or in a .go file of its
// package. rich is the viewing package's RichAST and may be nil. It is for
// presentation (hover, completion, signature help, gala doc); nil for any
// other type.
func (m *TypeMetadata) SynthesizedOpaqueMethods(rich *RichAST) []*MethodMetadata {
	underlying, ok := m.OpaqueUnderlying()
	if !ok {
		return nil
	}
	if m.UnderlyingBase != nil && !m.UnderlyingBase.IsNil() {
		underlying = m.UnderlyingBase
	}
	var goInfo *GoTypeInfo
	if rich != nil {
		goInfo = rich.GoTypeInfo
	}
	declares := func(name string) bool {
		if _, ok := m.Methods[name]; ok {
			return true
		}
		if rec := goInfo.GetGalaTypeMethods(m.Package + "." + m.Name); rec != nil {
			_, ok := rec.Methods[name]
			return ok
		}
		return false
	}
	// Compare's parameter is the type itself, spelled as the package viewing
	// it spells it: qualified from an importer.
	var self Type = NamedType{Name: m.Name}
	if rich != nil && m.Package != "" && m.Package != "main" && m.Package != rich.PackageName {
		self = NamedType{Package: m.Package, Name: m.Name}
	}
	if len(m.TypeParams) > 0 {
		params := make([]Type, len(m.TypeParams))
		for i, tp := range m.TypeParams {
			params[i] = NamedType{Name: tp}
		}
		self = GenericType{Base: self, Params: params}
	}
	var out []*MethodMetadata
	if !declares("Hash") {
		out = append(out, &MethodMetadata{Name: "Hash", Package: m.Package, ReturnType: BasicType{Name: "uint32"}})
	}
	if !declares("Compare") && underlying.String() != "bool" {
		out = append(out, &MethodMetadata{
			Name: "Compare", Package: m.Package,
			ParamNames: []string{"other"}, ParamTypes: []Type{self},
			ReturnType: BasicType{Name: "int"},
		})
	}
	return out
}

// DefaultExpr is a declared default value — of a function or method parameter,
// or of a shorthand struct field. Text is the expression exactly as written,
// whitespace included, since it is re-parsed at every call or construction site
// that omits the argument. Pos is where its first token sits in the declaring
// file, so a diagnostic raised while lowering it points at the default itself.
type DefaultExpr struct {
	Text string
	Pos  SourcePos
	// Scope is what a use site in another package needs to resolve the names
	// Text borrows from where it was written. It is recorded when the
	// declaring package is loaded as a dependency, and is nil otherwise.
	Scope *DefaultScope
}

// DefaultScope is the declaring side of a default value: what its names mean
// in the file that wrote it. A default is lowered at each use site, so one in
// another package must spell those names as that site sees them.
type DefaultScope struct {
	// PkgPath is the import path of the declaring package.
	PkgPath string
	// Imports maps each qualifier of the declaring file that Text names to
	// the import path the file binds it to: `strings` in
	// `strings.Repeat("=", 2)` is an import the use site may not have.
	Imports map[string]string
	// DotImports maps the import path of each package the declaring file
	// dot-imports to its package name: `EmptyArray` in
	// `EmptyArray[Entry]()` is collection_immutable's there.
	DotImports map[string]string
	// PrivateVals lists the declaring package's unexported package-level
	// vals and vars that Text names. They are not visible to another
	// package, so a use site there reports them.
	PrivateVals []string
}

// ShorthandFieldType is the type recorded for a field of the shorthand form
// `struct Box(X T)`, given its declared type and whether it carries a `val` or
// `var` keyword. A field with no keyword is a val field, stored as
// Immutable[T]; one declared Immutable[T] is stored as that Immutable[T]
// rather than wrapped a second time, so it is the same field as one declared
// T, and is recorded as T. Its value is a T and reading it yields a T. (Metadata
// synthesized from generated Go records a val field the same way: as the T its
// Immutable[T] holds.)
func ShorthandFieldType(declared Type, hasKeyword bool) Type {
	if elem, ok := ImmutableElem(declared); ok && !hasKeyword {
		return elem
	}
	return declared
}

// ImmutableElem returns T for typ Immutable[T].
func ImmutableElem(typ Type) (Type, bool) {
	if gt, ok := typ.(GenericType); ok && len(gt.Params) == 1 && IsImmutableType(typ) {
		return gt.Params[0], true
	}
	return nil, false
}

// IsImmutableType reports whether typ is std.Immutable[T] (under any package
// qualifier), the wrapper GALA stores a val field in.
func IsImmutableType(typ Type) bool {
	if IsUnusable(typ) {
		return false
	}
	switch typ.(type) {
	case PointerType, ArrayType:
		// Their base name is their element's behind a `*` or `[]`
		// (`*std.Immutable`); neither is a box.
		return false
	}
	base := typ.BaseName()
	return base == TypeImmutable || strings.HasSuffix(base, "."+TypeImmutable)
}

// SourcePos is a 1-based line, 0-based column (ANTLR convention) position in a source file.
type SourcePos struct {
	Line   int
	Column int
}

// SealedVariant holds metadata about a single case in a sealed type declaration.
type SealedVariant struct {
	Name       string
	Doc        string    // Doc comment above the case ("" when undocumented)
	Pos        SourcePos // Position of the variant identifier in the enclosing sealed type's DefinedIn
	FieldNames []string
	FieldTypes []Type
	// GoFieldNames are the names the fields have in the Go struct that holds
	// every case: a field's own name, or the case name + the field name when
	// the cases give the field different types or the type has a method of
	// its name. The analyzer decides them, and the transformer reads them.
	GoFieldNames []string
	// IsDefault marks the type's `default case`, its zero value.
	IsDefault bool
}

// StructGeneratedMethods and SealedGeneratedMethods are the methods the
// transformer generates on every struct and every sealed type that does not
// declare them itself (a struct's Unapply only when all its fields are
// exported, its String only when it is a shorthand struct with no field named
// String).
var (
	StructGeneratedMethods = []string{"Copy", "Equal", "Unapply", "String"}
	SealedGeneratedMethods = []string{"Copy", "Equal", "String"}
)

// GeneratedMethodNames returns the names of the methods the transformer
// generates on the struct or sealed type m, other than the Go case predicates
// (see SealedGoPredicateNames): StructGeneratedMethods (Unapply only when
// every field is exported, String only on a shorthand struct with no field
// named String) or SealedGeneratedMethods, the predicates
// is<Case> of a sealed type, and the instance marker Is<Type> of a generic
// type.
func GeneratedMethodNames(m *TypeMetadata) map[string]bool {
	names := make(map[string]bool, len(m.SealedVariants)+4)
	if m.IsSealed {
		for _, n := range SealedGeneratedMethods {
			names[n] = true
		}
		for _, v := range m.SealedVariants {
			names["is"+v.Name] = true
		}
	} else {
		for _, n := range StructGeneratedMethods {
			names[n] = true
		}
		if _, field := m.Fields["String"]; field || !m.IsShorthand {
			delete(names, "String")
		}
		for _, f := range m.FieldNames {
			if !token.IsExported(f) {
				delete(names, "Unapply")
				break
			}
		}
	}
	if len(m.TypeParams) > 0 {
		names["Is"+m.Name] = true
	}
	return names
}

// SealedGoPredicateNames returns the names of the Is<Case> predicates the
// transformer generates for Go callers of sealed type m: one per exported
// case of an exported type. A case field of the predicate's name keeps its
// name, and the predicate is left out.
func SealedGoPredicateNames(m *TypeMetadata) map[string]bool {
	names := make(map[string]bool, len(m.SealedVariants))
	if !token.IsExported(m.Name) {
		return names
	}
	for _, v := range m.SealedVariants {
		if token.IsExported(v.Name) {
			names["Is"+v.Name] = true
		}
	}
	return names
}

// IsGalaField reports whether GALA code reads the field name of type m by
// that name: every field but, on a sealed type, its case tag and the case
// fields stored under a Go name of their case (see
// SealedVariant.GoFieldNames), which never equals the name of a case field.
func (m *TypeMetadata) IsGalaField(name string) bool {
	if !m.IsSealed {
		return true
	}
	if name == "_variant" {
		return false
	}
	for _, v := range m.SealedVariants {
		for i, goName := range v.GoFieldNames {
			if goName == name && i < len(v.FieldNames) && goName != v.FieldNames[i] {
				return false
			}
		}
	}
	return true
}

type MethodMetadata struct {
	Name         string
	Package      string
	Doc          string    // Doc comment above the declaration ("" when undocumented)
	Pos          SourcePos // Position of the method name identifier in DefinedIn
	ParamTypes   []Type
	ParamNames   []string // Parameter names (for named argument matching)
	ReturnType   Type     // VoidType for no result; nil when it could not be resolved (see HasResult)
	TypeParams   []string
	DefaultExprs map[int]DefaultExpr // Param index -> declared default (absent = required)
	ReceiverName string              // Receiver parameter name (e.g., "s" in "func (s Server)") for default expr substitution
	IsGeneric    bool                // Force transformation to standalone function
	DefinedIn    string              // Source file where this method was defined (for redefinition detection)
	// PointerReceiver is true for `func (r *T) M()`. Go calls such a method
	// only on an addressable receiver, so a call through a val (whose Get()
	// returns a copy) needs an addressable temporary.
	PointerReceiver bool
	// PtrReceiver is true for `func (r Ptr[T]) M()`, a receiver that is never
	// nil (PointerReceiver is true as well). Such a method is selected only on
	// a value that cannot be nil (GALA-E0080).
	PtrReceiver bool
	// InoutReceiver is true for `func (inout r T) M()`: the receiver lends the
	// caller's place for the call (docs/OWNERSHIP.MD#inout-basics). It lowers
	// to the never-nil `*T` of a Ptr receiver, so PointerReceiver and
	// PtrReceiver are true as well.
	InoutReceiver bool
	// InoutParams is index-aligned with ParamTypes: true for an `inout`
	// parameter, whose ParamTypes entry is the `Ptr[T]` it lowers to. Nil
	// when no parameter is `inout`.
	InoutParams []bool
	// Variadic is true when the last parameter is `...T`; ParamTypes records
	// it as T.
	Variadic bool
	// GoDeclared is true for a method of a type declared in a Go package,
	// whose metadata the analyzer synthesizes from the Go type. A call of it
	// is a Go call: several results are one GALA value (Try/Tuple), which
	// ReturnType already records.
	GoDeclared bool
	// OfTypeDecl is true for a method that comes with its type's
	// declaration rather than one a file declares on the type: an
	// interface's method spec, a sealed type's case predicate (`isCircle`),
	// a case companion's Apply and Unapply. Collecting the declaration again
	// gives them again, so an entry reset for it drops them.
	OfTypeDecl bool
	// GoResults is the Go result list a GALA method declares,
	// `Write(p []byte) (int, error)`; nil for a single result type. Go sees
	// these results, and a call of the method is a Go call: ReturnType holds
	// its GALA value (Try/Tuple).
	GoResults []Type
	// TypeParamConstraints maps a type parameter to the constraint it is
	// declared with: a bare name (`B Bumper`, `K comparable`) or a generic
	// interface with type arguments (`C Iterable[T, C]`), resolved in the
	// declaring package.
	TypeParamConstraints map[string]Type
	// Borrow is the ownership analysis's borrow summary of the method (see
	// BorrowSummary); nil when it has no pointer receiver, parameter or
	// result, or was not analyzed.
	Borrow *BorrowSummary
	// ReceiverEffects lists what the body of a method with a pointer
	// receiver does with that receiver, beyond reading it: the places it
	// writes, the methods it calls on it or on its fields, and whether the
	// pointer itself escapes. Whether the method can mutate its receiver
	// follows from these and the field types (see GALA-E0110). Nil for a
	// method whose body only reads its receiver, or that has a value
	// receiver.
	ReceiverEffects []ReceiverEffect
	// ReceiverTypeParams is the names the receiver gives the type parameters
	// of its type (`E` of `func (b Box[E]) Get() E`), which the signature
	// uses, where the type is a generic one declared in Go: its metadata has
	// no type parameters to spell the signature with. Nil otherwise.
	ReceiverTypeParams []string
}

// ReceiverEffectKind is what a ReceiverEffect does with its place.
type ReceiverEffectKind uint8

const (
	// ReceiverWrite assigns, increments or takes the address of the place.
	ReceiverWrite ReceiverEffectKind = iota + 1
	// ReceiverCall selects Method on the place: calls it, or takes it as a
	// method value. When Method names a field of the place, it only reads it.
	ReceiverCall
	// ReceiverEscape uses the receiver pointer itself as a value: passes,
	// returns, stores or captures it. Path is empty.
	ReceiverEscape
	// ReceiverPrint prints the place, as an argument of Println or Print or
	// an expression a string interpolates: GALA prints a value that has a
	// String on its pointer receiver only through its address, so the method
	// it prints by runs on the receiver's own memory.
	ReceiverPrint
)

// ReceiverIndex is the Path element of an index expression (`r.items[i]`).
const ReceiverIndex = "[]"

// ReceiverEffect is one use of a pointer receiver r in its method's body.
// Path is the place, as the field selectors from r (`r.a.b` is ["a", "b"]),
// with ReceiverIndex for an index; an empty Path is *r.
type ReceiverEffect struct {
	Kind   ReceiverEffectKind
	Path   []string
	Method string // the method a ReceiverCall calls
}

type FunctionMetadata struct {
	Name       string
	Package    string
	Doc        string    // Doc comment above the declaration ("" when undocumented)
	Pos        SourcePos // Position of the function name identifier in DefinedIn
	ParamTypes []Type
	ParamNames []string // Parameter names (for named argument matching and default injection)
	ReturnType   Type   // VoidType for no result; nil when it could not be resolved (see HasResult)
	TypeParams   []string
	DefaultExprs map[int]DefaultExpr // Param index -> declared default (absent = required)
	DefinedIn    string              // Source file where this function was defined
	// Variadic is MethodMetadata.Variadic.
	Variadic bool
	// GoResults is the Go result list the function declares (see
	// MethodMetadata.GoResults); ReturnType holds a call's GALA value.
	GoResults []Type
	// TypeParamConstraints is MethodMetadata.TypeParamConstraints.
	TypeParamConstraints map[string]Type
	// InoutParams is MethodMetadata.InoutParams.
	InoutParams []bool
	// Borrow is MethodMetadata.Borrow.
	Borrow *BorrowSummary
}

// BorrowSummary is what the ownership analysis (internal/transpiler/ownership,
// inferred uniqueness) infers about a GALA function or method
// that takes or returns a pointer (`Ptr[T]` or `*T`). A borrowed pointer is
// only lent downward for the duration of the call: the callee never stores
// it, returns it, captures it in a closure, aliases it into a binding, or
// passes it to Go or to a callee that does not borrow it. No part of the
// transpiler reads it, so it never changes the generated Go.
type BorrowSummary struct {
	// ReceiverBorrowed is true for a pointer receiver that is borrowed.
	ReceiverBorrowed bool
	// BorrowedParams is index-aligned with the parameters: true for a pointer
	// parameter that is borrowed, false for any other.
	BorrowedParams []bool
	// ReturnsFresh is true for a pointer result that is always a new
	// allocation no other binding refers to.
	ReturnsFresh bool

	// The fields below are ownership phase 3's: a closure passed to a
	// non-escaping parameter borrows, rather than captures, what it uses.
	// The analysis reads them; the compiler's checks do not yet, so they
	// change no diagnostic.

	// NonEscapingParams is index-aligned with the parameters: true for a
	// function-typed or by-name parameter that the callee only calls during
	// the call (or passes to another such parameter, or captures in a
	// closure passed to one), never storing, returning or sending it.
	NonEscapingParams []bool
	// ClosureReceiverBorrowed, ClosureBorrowedParams and ClosureReturnsFresh
	// are ReceiverBorrowed, BorrowedParams and ReturnsFresh with a capture
	// by a closure passed directly to a non-escaping parameter counted as a
	// lend rather than an escape.
	ClosureReceiverBorrowed bool
	ClosureBorrowedParams   []bool
	ClosureReturnsFresh     bool
}

// bit is bits[i], false out of range.
func bit(bits []bool, i int) bool { return i >= 0 && i < len(bits) && bits[i] }

// ParamBorrowed reports whether parameter i is a borrowed pointer.
func (s *BorrowSummary) ParamBorrowed(i int) bool { return s != nil && bit(s.BorrowedParams, i) }

// ParamNonEscaping reports whether parameter i is a function the callee
// only calls during the call (NonEscapingParams).
func (s *BorrowSummary) ParamNonEscaping(i int) bool { return s != nil && bit(s.NonEscapingParams, i) }

// ParamClosureBorrowed is ParamBorrowed for ClosureBorrowedParams.
func (s *BorrowSummary) ParamClosureBorrowed(i int) bool {
	return s != nil && bit(s.ClosureBorrowedParams, i)
}

// NonEscapingNames is the names, of names (the parameters'), of the
// non-escaping parameters; nil for none.
func (s *BorrowSummary) NonEscapingNames(names []string) []string {
	var out []string
	for i, n := range names {
		if s.ParamNonEscaping(i) {
			out = append(out, n)
		}
	}
	return out
}

// Equal reports whether s and o are the same summary.
func (s *BorrowSummary) Equal(o *BorrowSummary) bool {
	if s == nil || o == nil {
		return s == o
	}
	return s.ReceiverBorrowed == o.ReceiverBorrowed && s.ReturnsFresh == o.ReturnsFresh &&
		slices.Equal(s.BorrowedParams, o.BorrowedParams) &&
		slices.Equal(s.NonEscapingParams, o.NonEscapingParams) &&
		s.ClosureReceiverBorrowed == o.ClosureReceiverBorrowed && s.ClosureReturnsFresh == o.ClosureReturnsFresh &&
		slices.Equal(s.ClosureBorrowedParams, o.ClosureBorrowedParams)
}

// CompanionObjectMetadata stores information about companion objects that can be used
// for pattern matching (types with Unapply methods).
type CompanionObjectMetadata struct {
	Name           string // e.g., "Some", "Left", "Right"
	Package        string // e.g., "std"
	TargetType     string // The container type this extracts from, e.g., "Option", "Either"
	ExtractIndices []int  // Which type param indices to extract (e.g., [0] for Some, [1] for Right)
}

// GalaParser defines the interface for parsing Gala source code.
//
// ParseFile returns the parse of a source file: its tree, with the syntax
// errors and the doc comments, keyed by where each declaration's first token
// starts (see parser.DocKey). On a syntax error the tree is error-recovered:
// it may contain error nodes but is structurally valid enough for the
// analyzer to extract types, methods, and functions, which keeps the language
// server's completion, hover and definition working mid-edit. When the parse
// cannot run at all (no engine can be chosen) there is no tree, only the
// error. Comments ride the lexer's hidden channel, so they cost the parse
// nothing and never reach the grammar; pairing them with declarations happens
// in a linear walk afterwards. Callers take the result's Strict or Lenient
// view.
type GalaParser interface {
	ParseFile(input string) *galaparser.Parsed
}

// Analyzer analyzes a parse of a GALA file and produces a RichAST. It reads
// the parse's tree and doc comments and attaches neither to the result: the
// transpile pipeline sets RichAST.Docs.
type Analyzer interface {
	AnalyzeParsed(parsed *galaparser.Parsed, filePath string) (*RichAST, error)
}

// TransformResult holds the output of a GALA-to-Go AST transformation.
type TransformResult struct {
	Fset *token.FileSet
	File *ast.File
	// VarTypes maps variable names to their resolved GALA types.
	// Populated from the transformer's scope after transformation.
	// Used by the LSP server for inlay hints and type-aware completion.
	VarTypes map[string]Type
	// LambdaParamHints lists lambda parameter positions whose types were
	// inferred from the expected call-site type. Used by the LSP for
	// reliable inlay hint placement without text-based parsing.
	LambdaParamHints []LambdaParamHint
}

// LambdaParamHint records a single lambda parameter whose type was inferred
// by the transformer. Line is 1-based, Column is 0-based (ANTLR convention),
// pointing at the start of the parameter identifier.
type LambdaParamHint struct {
	Line   int
	Column int
	Name   string
	Type   Type
}

// ASTTransformer transforms a Gala RichAST into a Go AST file and its FileSet.
//
// Both methods MUTATE richAST in place. The transformer adopts richAST.Types as
// its live type table rather than copying it, and adds entries to it while it
// runs — a local type's metadata among them. That is deliberate: callers read
// those additions back off richAST afterwards, so copying instead would hide
// them.
//
// The consequence is an ownership rule. A caller must not publish richAST
// anywhere concurrent readers can reach it until the call has returned. The LSP
// broke this once, storing richAST for hover and completion before transforming
// it, and a request arriving mid-transform iterated a map that was still being
// assigned into — a `concurrent map read and map write` fatal that kills the
// server. See GalaHandler.transformAndPublish for the shape that holds.
type ASTTransformer interface {
	Transform(richAST *RichAST) (*token.FileSet, *ast.File, error)
	// TransformForLSP is like Transform but also returns resolved variable types.
	TransformForLSP(richAST *RichAST) (*TransformResult, error)
}

// CodeGenerator generates Go source code from a Go AST file and its FileSet.
type CodeGenerator interface {
	Generate(fset *token.FileSet, file *ast.File) (string, error)
}

// Transpiler defines the high-level interface for the Gala to Go conversion.
type Transpiler interface {
	Transpile(input string, filePath string) (string, error)
}

// GalaToGoTranspiler orchestrates the transpilation process.
type GalaToGoTranspiler struct {
	parser      GalaParser
	analyzer    Analyzer
	transformer ASTTransformer
	generator   CodeGenerator

	// lineFile is the file name the //line directives give the source, when
	// it is not the path the source is read from (see SetLineFile).
	lineFile string
}

// NewGalaToGoTranspiler creates a new instance of GalaToGoTranspiler with its dependencies.
func NewGalaToGoTranspiler(
	parser GalaParser,
	analyzer Analyzer,
	transformer ASTTransformer,
	generator CodeGenerator,
) *GalaToGoTranspiler {
	return &GalaToGoTranspiler{
		parser:      parser,
		analyzer:    analyzer,
		transformer: transformer,
		generator:   generator,
	}
}

// SetLineFile sets the file name the generated `//line` directives give the
// source, which panics and stack traces report. It defaults to the path
// Transpile is given; a build that keeps host paths out of its binary passes
// a module-relative one.
func (t *GalaToGoTranspiler) SetLineFile(name string) {
	t.lineFile = name
}

// Transpile executes the full transpilation pipeline.
func (t *GalaToGoTranspiler) Transpile(input string, filePath string) (string, error) {
	return t.transpile(input, filePath, nil)
}

func (t *GalaToGoTranspiler) TranspileWithSummary(input string, filePath string, summary *profiler.Summary) (string, error) {
	return t.transpile(input, filePath, summary)
}

func (t *GalaToGoTranspiler) transpile(input string, filePath string, summary *profiler.Summary) (string, error) {
	prof := profiler.New(filePath)
	defer func() {
		if summary != nil {
			summary.Add(prof)
		}
		prof.Report()
	}()

	done := prof.Phase("parse")
	parsed := t.parser.ParseFile(input)
	done()
	if err := parsed.Err(); err != nil {
		// Same stamping the analyze phase does below: a parse-phase diagnostic
		// carries a position but not the file it came from, and the CLI
		// renderer needs the path to re-read the source for its snippet. This
		// covers plain ANTLR syntax errors as well as coded ones — without it
		// the build and run paths, which pass the renderer no fallback source,
		// printed a syntax error with no locus at all.
		return "", galaerr.WithFilePath(err, filePath)
	}

	done = prof.Phase("analyze")
	richAST, err := t.analyzer.AnalyzeParsed(parsed, filePath)
	done()
	// After the analysis, the native tree's one reader is the transform,
	// which reads the file on it alone (the transformer's walkSource).
	handle := parsed.CleanNative()
	parsed.Native = nil
	if err != nil {
		// Stamp the file being compiled onto any positional error that lacks
		// one, so the CLI's rich renderer can re-read the source for a snippet.
		return "", galaerr.WithFilePath(err, filePath)
	}
	richAST.FilePath = filePath
	// The parser strips a leading BOM, so every token index on the tree is
	// relative to the stripped text; keep the source hung off the AST in step
	// with them rather than three bytes ahead.
	richAST.SourceContent = galaerr.StripBOM(input)
	richAST.Docs = parsed.Docs
	richAST.Native = handle

	done = prof.Phase("transform")
	fset, file, err := t.transformer.Transform(richAST)
	done()
	// The transform is the native tree's last reader: drop the handle, and
	// with it the tree, before generating.
	richAST.Native = nil
	richAST.OwnBorrowSummaries = nil // it holds the package's native trees too
	if err != nil {
		return "", galaerr.WithFilePath(richAST.ReportSiblingSyntaxErrors(richAST.ReportDependencyErrors(err)), filePath)
	}

	done = prof.Phase("generate")
	code, err := t.generator.Generate(fset, file)
	done()
	if err != nil {
		return "", err
	}

	// Post-process: insert //go:embed directives before the matching var declarations.
	// The Go AST doesn't support attaching pragmas to synthetic nodes (position 0),
	// so we insert them as a string transformation on the formatted output.
	if len(richAST.EmbedDirectives) > 0 {
		done = prof.Phase("postprocess-embed")
		code = insertEmbedDirectives(code, richAST.EmbedDirectives)
		done()
	}

	// Post-process: rewrite the transformer's per-statement / per-declaration
	// GALA line markers into Go `//line <file>:<n>` directives so runtime panics
	// and stack traces report GALA source positions. Only when we know the
	// originating file — an empty filePath (e.g. LSP snippet transpilation) has
	// no source map to point at, so markers are simply not emitted upstream.
	if filePath != "" {
		lineFile := t.lineFile
		if lineFile == "" {
			lineFile = filePath
		}
		code, err = insertLineDirectivesWithProfiler(code, lineFile, prof)
		if err != nil {
			return "", galaerr.WithFilePath(err, filePath)
		}
	}

	return code, nil
}

// markerRewriteBugHint is the hint carried by both marker-rewrite failures.
// Neither is something a user can fix in their own source, so it points at the
// same place the transformer's internal-error path does.
const markerRewriteBugHint = "this is a transpiler bug, not an error in your code — " +
	"please file an issue at https://github.com/martianoff/gala/issues with the source that triggered it"

// describeUnparseableDump writes the Go the transpiler just produced to a temp
// file and returns a fragment naming it, or "" if it could not be written.
//
// When the marker rewrite fails the generated source is otherwise discarded — it
// never reaches disk, because writing the output file is downstream of this step.
// That leaves the one artifact needed to diagnose the bug visible to nobody,
// including whoever has to fix it: a report can quote the parser's complaint
// ("missing ',' in argument list") but not the text that caused it. Naming a dump
// turns that into a one-line diagnosis.
//
// Failure to write is deliberately silent. This path is already reporting a
// transpiler bug; a temp-dir problem must not replace that diagnostic with a less
// useful one.
func describeUnparseableDump(code, sourceFile string) string {
	base := strings.TrimSuffix(filepath.Base(sourceFile), filepath.Ext(sourceFile))
	if base == "" {
		base = "gala"
	}
	f, err := os.CreateTemp("", "gala-unparseable-"+base+"-*.go")
	if err != nil {
		return ""
	}
	defer f.Close()
	if _, err := f.WriteString(code); err != nil {
		return ""
	}
	return fmt.Sprintf(" (the generated Go was written to %s for inspection)", filepath.ToSlash(f.Name()))
}

// insertLineDirectives rewrites the transformer's GALA line markers into Go
// `//line <file>:<n>` directives. A `//line` directive re-maps the reported
// position of the FOLLOWING source line, so each directive is emitted on its own
// line, at column 0 (the Go compiler ignores indented `//line` comments), and
// immediately before the code it annotates.
//
// Two marker shapes are produced by the transformer (see LineMarkerName):
//   - statement position: a bare identifier statement `__gala_line_12`
//   - top-level position: `var __gala_line_12 int`
//
// Markers are identified from the PARSED AST, not a raw text scan. A raw scan
// would misfire on a `__gala_line_N` sequence sitting inside a string literal
// (e.g. a GALA raw/backtick string), silently corrupting the string's runtime
// value. In the AST such content is an *ast.BasicLit — never an ExprStmt or
// GenDecl — so it is never collected. The `__gala_line_` identifier prefix is
// reserved for user code (rejected by the analyzer), so a genuine `var
// __gala_line_N int` declaration is always our marker.
//
// gofmt inserts a blank line after a top-level `var` marker (declaration
// separation); that blank is dropped here so the directive stays adjacent to the
// declaration and the reported line is exact.
//
// A documented declaration needs a different layout. The transformer puts the
// doc comment on the declaration's marker, and a directive placed between that
// doc and the declaration detaches the doc for tools built with Go before 1.25:
// their go/parser attaches a comment group as documentation only when the
// group's last line, after //line remapping, is the line just above the
// declaration's, and a directive as the last line puts the two in different
// files. (Go 1.25 groups by physical line, but `go doc`, gopls, swag and pkgsite
// run with whatever Go they were built with.) gofmt also moves any directive in
// a doc comment to its end, so the directive cannot lead the group either. The
// directive therefore goes above the doc instead, as its own comment group
// separated by a blank line, numbered so that the remapping lands the
// declaration on its GALA line:
//
//	//line foo.gala:9
//
//	// Add returns the sum of a and b.
//	func Add(a int, b int) int {   <- foo.gala:11
//
// The doc lines map to the GALA lines above the declaration. Should that put
// the directive below line 1 — only possible when gofmt has grown the doc to
// more lines than precede the declaration in GALA — the directive stays between
// doc and declaration: the line mapping is exact, and only tools built with Go
// before 1.25 lose that declaration's prose.
//
// After rewriting, the source is re-run through gofmt (format.Source) to
// canonicalize blank lines between top-level declarations — gofmt separates
// adjacent top-level decls with a blank line, which it inserts BEFORE the
// directive while keeping the directive attached to its declaration, so the
// final output is gofmt-idempotent (verified by generated_format_test.go)
// without shifting any mapped line.
//
// The file path is emitted with forward slashes: a Windows drive path with
// backslashes (C:\...) confuses the compiler's `//line` parser, whereas the
// forward-slash form (C:/...) is handled correctly.
//
// Failure is reported, never absorbed. Two conditions abort the rewrite with an
// error rather than returning the input unchanged:
//
//   - the generated Go does not parse, so markers cannot be located, and
//   - a marker identifier appears somewhere the rewrite does not rewrite
//     (anything other than a bare statement or a top-level var declaration).
//
// Either way the markers would survive into the emitted file as undefined
// identifiers — output the Go compiler rejects with an error naming a symbol
// the user never wrote. Both conditions mean a transpiler bug upstream, so the
// error is reported as an internal failure and the transpile aborts; silently
// shipping marker-laden Go with a success status is strictly worse.
//
// The unparseable case additionally dumps the offending Go (see
// describeUnparseableDump) — it is the only copy that will ever exist.
func insertLineDirectives(code, sourceFile string) (string, error) {
	return insertLineDirectivesWithProfiler(code, sourceFile, nil)
}

func insertLineDirectivesWithProfiler(code, sourceFile string, prof *profiler.Profiler) (string, error) {
	parseDone := prof.Phase("postprocess-line-parse")
	fset := token.NewFileSet()
	astFile, err := parser.ParseFile(fset, "", code, parser.ParseComments)
	parseDone()
	if err != nil {
		return "", galaerr.NewCodedSemanticError(
			galaerr.CodeInternalTransformerPanic, 0, 0,
			fmt.Sprintf("internal transpiler error: the generated Go for %s is not parseable, so its source-map markers (%s*) could not be rewritten into //line directives: %v%s",
				sourceFile, LineMarkerPrefix, err, describeUnparseableDump(code, sourceFile)),
			markerRewriteBugHint,
		)
	}

	// marker records how to rewrite one physical source line.
	type marker struct {
		galaLine int  // the line number the directive names
		isDecl   bool // top-level var marker (drops the following gofmt blank)
		// docLines, when nonzero, is the length of the doc comment directly
		// above a top-level marker: the directive goes above that doc instead,
		// and galaLine is already adjusted for it.
		docLines int
	}
	// Keyed by 1-based physical line number of the marker node in `code`.
	markers := make(map[int]marker)

	// Every marker identifier in the file must land in one of the two shapes
	// below. Counting both totals lets the reconciliation check below catch any
	// that did not. A recognized marker's Ident is visited both via its
	// enclosing node and on its own, so the two counters advance together.
	//
	// Note the counters track IDENTIFIERS, not `markers` map entries, and the
	// map is keyed by physical line — so two markers sharing one generated line
	// collide silently and the map is the smaller of the two. That is not a
	// leak: deleting the shared line removes both, and gofmt puts statements on
	// their own lines anyway. The check proves no marker sits in an unhandled
	// POSITION; it does not prove the map is one entry per marker.
	var identCount, claimedCount int

	scanDone := prof.Phase("postprocess-line-scan")
	ast.Inspect(astFile, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.Ident:
			if _, ok := lineFromMarkerName(node.Name); ok {
				identCount++
			}
		case *ast.ExprStmt:
			// Statement marker: a bare identifier statement `__gala_line_N`.
			if ident, ok := node.X.(*ast.Ident); ok {
				if galaLine, ok := lineFromMarkerName(ident.Name); ok {
					markers[fset.Position(ident.Pos()).Line] = marker{galaLine: galaLine}
					claimedCount++
				}
			}
		case *ast.GenDecl:
			// Top-level marker: `var __gala_line_N int` — a single ungrouped
			// var spec with one name and no initializer.
			if node.Tok == token.VAR && len(node.Specs) == 1 {
				if vs, ok := node.Specs[0].(*ast.ValueSpec); ok &&
					len(vs.Names) == 1 && len(vs.Values) == 0 {
					if galaLine, ok := lineFromMarkerName(vs.Names[0].Name); ok {
						m := marker{galaLine: galaLine, isDecl: true}
						line := fset.Position(node.Pos()).Line
						if node.Doc != nil {
							// See the doc comment above for this layout.
							docLines := line - fset.Position(node.Doc.Pos()).Line
							if hoisted := galaLine - 1 - docLines; hoisted >= 1 {
								m.galaLine, m.docLines = hoisted, docLines
							}
						}
						markers[line] = m
						claimedCount++
					}
				}
			}
		}
		return true
	})
	scanDone()

	// A marker identifier anywhere else would be emitted verbatim as Go code and
	// fail to compile as an undefined identifier the user never wrote.
	if identCount != claimedCount {
		return "", galaerr.NewCodedSemanticError(
			galaerr.CodeInternalTransformerPanic, 0, 0,
			fmt.Sprintf("internal transpiler error: %d of %d source-map markers (%s*) in the generated Go for %s sit in a position the //line rewrite does not handle, so they would be emitted as Go code",
				identCount-claimedCount, identCount, LineMarkerPrefix, sourceFile),
			markerRewriteBugHint,
		)
	}

	if len(markers) == 0 {
		return code, nil
	}

	rewriteDone := prof.Phase("postprocess-line-rewrite")
	slashPath := filepath.ToSlash(sourceFile)
	lines := strings.Split(code, "\n")
	result := make([]string, 0, len(lines))

	for i := 0; i < len(lines); i++ {
		if m, ok := markers[i+1]; ok {
			directive := fmt.Sprintf("//line %s:%d", slashPath, m.galaLine)
			if m.docLines > 0 {
				// The doc is already in result; slot the directive and a blank
				// line in above it.
				result = slices.Insert(result, len(result)-m.docLines, directive, "")
			} else {
				result = append(result, directive)
			}
			// For a top-level marker, drop the single gofmt-inserted blank line
			// that separates it from its declaration so the directive stays
			// adjacent (statement markers are not blank-separated).
			if m.isDecl && i+1 < len(lines) && strings.TrimSpace(lines[i+1]) == "" {
				i++
			}
			continue
		}
		result = append(result, lines[i])
	}

	rewritten := strings.Join(result, "\n")
	rewriteDone()

	// Canonicalize so the emitted directives are gofmt-idempotent. The generated
	// header comment is preserved by gofmt as a leading comment. If gofmt rejects
	// the buffer (should not happen on the build path), fall back to the
	// rewritten text — directives are still correctly placed, only the blank-line
	// canonicalization is skipped.
	formatDone := prof.Phase("postprocess-line-format")
	formatted, formatErr := format.Source([]byte(rewritten))
	formatDone()
	if formatErr == nil {
		return string(formatted), nil
	}
	return rewritten, nil
}

// lineFromMarkerName decodes a marker identifier (e.g. "__gala_line_12") into its
// encoded 1-based GALA source line. Returns ok=false for any other identifier.
func lineFromMarkerName(name string) (int, bool) {
	if !strings.HasPrefix(name, LineMarkerPrefix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(name, LineMarkerPrefix))
	if err != nil {
		return 0, false
	}
	return n, true
}

// insertEmbedDirectives inserts //go:embed comments before matching var declarations
// in the generated Go source code.
func insertEmbedDirectives(code string, directives []EmbedDirective) string {
	lines := strings.Split(code, "\n")
	var result []string

	// Build lookup: Go var name → embed directive
	lookup := make(map[string]*EmbedDirective)
	for i := range directives {
		lookup[directives[i].GoVar] = &directives[i]
	}

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		// Match "var <name> " or "var <name>\t" patterns
		for goVar, ed := range lookup {
			// Check for: "var _embed_x embed.FS" or "var readme string"
			prefix := "var " + goVar + " "
			prefixTab := "var " + goVar + "\t"
			if strings.HasPrefix(trimmed, prefix) || strings.HasPrefix(trimmed, prefixTab) {
				// Insert //go:embed directives (one per pattern)
				for _, pattern := range ed.Patterns {
					result = append(result, "//go:embed "+pattern)
				}
				delete(lookup, goVar)
				break
			}
		}

		result = append(result, line)
	}

	return strings.Join(result, "\n")
}
