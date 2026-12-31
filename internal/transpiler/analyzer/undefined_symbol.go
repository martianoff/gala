package analyzer

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/genheader"
	"martianoff/gala/internal/transpiler/registry"
	"martianoff/gala/internal/transpiler/scopewalk"
	"martianoff/gala/internal/transpiler/transformer"
)

// ---------------------------------------------------------------------------
// Undefined-symbol check (GALA-E0023)
//
// Before this pass existed, a name that resolved to *nothing* was simply
// carried through: the analyzer produced no metadata for it, the inference
// engine fell back to an unconstrained type variable, and the transformer
// emitted a bare Go identifier. The user's first signal was either `undefined:
// x` from the Go compiler pointed at generated code, or — worse — a silently
// erased `any` in a lambda parameter whose type could only have come from the
// unresolved symbol's signature. This pass turns both into a framed GALA
// diagnostic at the identifier's own source position.
//
// The traversal is the shared lexical-scope walker in
// internal/transpiler/scopewalk, which also backs the concurrency capture
// analysis. Both passes need the same notion of "a value-position identifier
// that no enclosing binder introduced"; this file supplies the symbol table and
// decides what an unbound reference means. See undefWalkOptions for the few
// places the two passes' policies differ, and why each is set the way it is.
//
// WHAT THIS COVERS
//
// Every *bare identifier used in value position* — a variable read, a call
// target, a bare function reference — must resolve to something the analyzer
// knows about. Identifiers inside interpolated strings (`s"…$x…"`) are included:
// such a literal is a single lexer token, so the walker re-parses each embedded
// expression and walks it in the enclosing scope. A name must resolve to:
//
//   - a binding introduced by an enclosing scope: function/method/lambda
//     parameters and type parameters, method receivers, `val`/`var`, `:=`,
//     `for`/`range` variables, `use`/`bind`/`also` bindings, and every
//     identifier bound by a `match` or partial-function case pattern;
//   - a package-level declaration of the current package, including ones
//     contributed by sibling files: functions, types, sealed variants and
//     their companions, struct shorthands, type aliases, package vals/vars
//     and `embed val`s;
//   - a symbol of any package whose metadata reached this compilation —
//     GALA (`Types` / `Functions` / `CompanionObjects` / `TypeAliases`) or Go
//     (`GoTypeInfo` / `GoExports`). The `std` prelude goes through exactly
//     this lookup like any other package; there is no std special case;
//   - a package qualifier (`os` in `os.Getenv(...)`, or an import alias);
//   - the `<Type>_<Method>` function form the transformer emits for generic
//     and synthesized methods (`Array_FoldLeft`, `Some_Apply`), anchored on a
//     type the compilation knows — see isGeneratedMethodForm;
//   - a language builtin: `Println` / `Print`, the predeclared Go type names
//     used for conversions and type arguments, the loop-control and
//     predeclared-print names GALA has not classified (`break`, `continue`,
//     `println`, `print` — see galaBuiltinValueNames), and the names other
//     coded checks own — the Go builtins of GALA-E0035 and the Go statement
//     keywords of GALA-E0036 — which must keep producing their own, more
//     specific diagnostics.
//
// A name that matches none of the above is reported as GALA-E0023 at its
// `.gala` position. When the name IS declared by a GALA package on the
// module's search paths, the hint names the import to add; that association
// is discovered by reading the candidate packages' own top-level
// declarations, never from a hardcoded name list and never from a path
// substring.
//
// WHAT THIS DELIBERATELY DOES NOT COVER
//
//   - Type compatibility. This is an *existence* check only; whether
//     `add(1, "two")` type-checks is not its business.
//   - Import discipline for Go names and for signature types. A bare name of
//     a package that is not GALA's is accepted if any such package in the
//     compilation declares it (the Go compiler has the last word), and a
//     signature type whose package this
//     file did not import is GALA-E0025's job (validateExplicitImports).
//
//     Bare names of GALA packages, declared in GALA or in their hand-written
//     Go, are the exception, because the metadata holds every
//     package the import graph reached, not just this file's imports: a name
//     declared only by GALA packages this file neither belongs to nor
//     dot-imports (std counts as dot-imported) is reported here, in value and
//     in type position. Without that, a file importing only `strings` could
//     call `ArrayOf` unqualified and the transformer would bind it to
//     whichever collection package it found. See galaScope.
//   - Selectors. In `x.foo().bar`, only `x` is checked. Field and method
//     names need the receiver's type, which is inference territory.
//   - The member of a qualified type (`Builder` in `strings.Builder`), which
//     would need the full type surface of every imported Go package. Type
//     names are checked by a separate pass over type positions — the
//     qualifier of a qualified one, and an unqualified one for existence —
//     see checkTypeNamesNative.
//   - Constructor names in `match` / `case` *patterns*. The shared walker
//     binds the names a pattern introduces and ignores the constructor or
//     extractor it names, because telling them apart in general needs the
//     scrutinee's type. A typo in a pattern's constructor position is not
//     caught; the arm's body is checked normally.
//   - Composite-literal keys (`Point{X: 1}`), named-argument labels
//     (`f(name = 1)`) and postfix selectors, which are member names rather
//     than free identifiers.
//   - Files whose imports did not all load (see fileImportsFullyLoaded) and
//     the LSP analyzer (see galaAnalyzer.skipUndefinedCheck). In both cases
//     the symbol table is knowingly incomplete or the caller's contract is
//     best-effort, so a hard error would be worse than a missed detection.
//
// Four gaps an earlier revision documented are now closed by the move onto the
// shared walker, each covered by a test: interpolated-string bodies, lambda
// parameter defaults, the assigning form of `range`, and the file-wide
// stand-down that any Go dot import used to trigger.
//
// ---------------------------------------------------------------------------

// galaBuiltinValueNames are names always in scope in expression position that
// no GALA or Go package declares. Keep this to genuine language surface —
// anything a package declares must resolve through metadata instead.
var galaBuiltinValueNames = map[string]bool{
	// Auto-imported print helpers, rewritten to fmt.Println / fmt.Print by
	// the transformer (see rewriteBuiltinPrintFuncs).
	"Println": true,
	"Print":   true,
	// The blank identifier is a binding sink, never a reference.
	"_": true,
	// Loop control. The grammar has no `break` / `continue` statement, so both
	// parse as a bare identifier expression-statement and survive to the
	// generated Go — the same mechanism GALA-E0036 rejects for `defer` / `go`
	// / `goto`. Unlike those, these two are in active use (examples/for_loops,
	// json/codec, test/bench) and have no GALA-native replacement while `for`
	// loops exist, so they are accepted here. Whether they should be grammar
	// keywords, or join E0036's forbidden set, is a language decision this
	// existence check must not pre-empt.
	"break":    true,
	"continue": true,
	// Go's predeclared `println` / `print`. Like `break` above, these are not
	// GALA surface — they reach the generated Go as bare identifiers and Go
	// resolves them — but they are in use (examples/hello, examples/complex,
	// examples/with_main) and GALA-E0035 has not claimed them the way it
	// claimed `len` / `append` / `make`. Whether they should join that set is
	// that check's decision, not this one's.
	"println": true,
	"print":   true,
}

// otherCheckOwnedNames are the names other coded checks own: the Go builtins of
// GALA-E0035 and the Go statement keywords of GALA-E0036. Both must keep
// producing their own, more specific diagnostics rather than being downgraded
// to a generic "undefined". The union is materialized once because each
// accessor builds a fresh map per call and the lookup sits on the
// per-identifier path.
var otherCheckOwnedNames = func() map[string]bool {
	out := transformer.ForbiddenGoBuiltins()
	for name := range transformer.ForbiddenStatementKeywords() {
		out[name] = true
	}
	for name := range builtinsReportedHere {
		delete(out, name)
	}
	return out
}()

// builtinsReportedHere are the Go builtins of GALA-E0035 this check reports
// itself, as GALA-E0035, wherever the name is used and resolves to nothing:
// the transformer's check sees calls only, and `xs.FoldLeft(0, max)` passes
// `max` as a value. The older builtins keep the transformer's check alone.
var builtinsReportedHere = map[string]bool{"min": true, "max": true, "clear": true}

// isGoPredeclaredTypeName reports whether name is one of Go's predeclared type
// names. They reach expression position as conversions (`int(x)`) and as
// explicit type arguments (`Unfold[int, string](...)`), both of which route
// through `primary: identifier`. The primitive set is shared with the rest of
// the transpiler so the two cannot drift; `comparable` is named separately
// because it is a constraint rather than a type, and so is absent there, but it
// does appear in type-argument position.
func isGoPredeclaredTypeName(name string) bool {
	return transpiler.IsPrimitiveType(name) || name == "comparable"
}

// inRepoGalaImportPrefix is the import-path prefix of packages that live in
// this module's own tree, as opposed to external GALA modules resolved
// through gala.mod. It mirrors the split the import scan in Analyze makes.
const inRepoGalaImportPrefix = "martianoff/gala/"

// hintRoot is one directory the import hint may search, together with the
// module import prefix its packages live under.
type hintRoot struct {
	dir    string
	prefix string
}

// fileImport is one `import` spec of the file under analysis, decoded once so
// the three consumers below — the eligibility precondition, the qualifier set,
// and the imported-declaration index — share a single walk of the import list.
type fileImport struct {
	// Path is the quoted import path with its quotes stripped.
	Path string
	// Alias is the explicit name given to the import (`import ci "…"`), empty
	// when none was written.
	Alias string
	// IsDot marks the `import . "…"` form, which brings the package's exports
	// into scope unqualified.
	IsDot bool
	// At is where the spec starts, so a diagnostic can point at this import
	// rather than at the file; PathAt is where its path's string starts.
	At, PathAt transpiler.SourcePos
}

// SpelledName is the alias, else the path's last segment, taken as written.
// For one path, equal spelled names mean the same binding repeated, whatever
// package name Go assigns — which is what the duplicate-import check keys on.
func (fi fileImport) SpelledName() string {
	if fi.Alias != "" {
		return fi.Alias
	}
	return transpiler.LastPathSegment(fi.Path)
}

// dotImportPaths is the paths of the dot imports among imports, in order.
func dotImportPaths(imports []fileImport) []string {
	var paths []string
	for _, fi := range imports {
		if fi.IsDot {
			paths = append(paths, fi.Path)
		}
	}
	return paths
}

// isGalaImport reports whether an import path names a GALA package, using the
// same in-repo/external split as the import scan in Analyze.
func (a *galaAnalyzer) isGalaImport(path string) bool {
	return strings.HasPrefix(path, inRepoGalaImportPrefix) ||
		(a.resolver != nil && a.resolver.IsGalaPackage(path))
}

// undefChecker consumes the shared scope walker's stream of unbound
// value-position references and reports the ones that resolve to nothing. See
// the file header for the exact scope.
type undefChecker struct {
	rich *transpiler.RichAST

	// walker owns the scope stack and the traversal; this type only decides
	// what an unbound reference means.
	walker *scopewalk.Walker

	// declared indexes every symbol the merged metadata knows about, under
	// both its qualified key ("collection_immutable.Array") and its simple
	// name ("Array"). Indexing the simple name is what makes the check
	// permissive about *which* package a symbol came from — see the header's
	// note on GALA-E0025 owning import discipline.
	declared map[string]bool

	// declaredTypes holds just the simple names of known types. It backs the
	// `<Type>_<Method>` function form the transformer emits for generic and
	// synthesized methods — see isGeneratedMethodForm.
	declaredTypes map[string]bool

	// scope says which GALA packages this file can name a symbol of without
	// a qualifier. `declared` spans every package whose metadata reached the
	// compilation — including packages that arrived only because an import
	// imports them — so a name found there is checked against scope before
	// it counts. See galaScope.
	scope galaScope

	// qualifiers holds names usable as a package qualifier (`pkg.Symbol`):
	// GALA package names, import aliases, and the trailing segment of this
	// file's Go import paths.
	qualifiers map[string]bool

	// hintRoots yields the roots to search (only when an error is already being
	// emitted) for a GALA package that declares the unresolved name. It is
	// deferred rather than materialized up front because computing the roots
	// reads each candidate's gala.mod/go.mod, and a successful compile must not
	// pay for hint machinery it never uses.
	hintRoots func() []hintRoot

	// hints is the source index behind the import hint, built on the first
	// undefined name and reused for the rest.
	hints *hintIndex

	// importResolves reports whether an import path maps to a directory, so
	// the hint can suggest a spelling the compiler will accept.
	importResolves func(importPath, dir string) bool

	errs []*galaerr.SemanticError
	// reported dedupes by name, so one misspelling used in twenty places
	// produces one actionable error rather than twenty. It maps the name to
	// its error's index in errs.
	reported map[string]int

	// types answers whether an unqualified name denotes a type — see
	// typeNameExists.
	types typeIndex

	// imports are this file's imports, for goTypeHint.
	imports []fileImport

	// sourceTypes holds the types importedTopLevelNames' source scan found in
	// the file's dot-imported packages and std, which the type check accepts
	// even where the metadata did not model them.
	sourceTypes map[string]bool

	// receiverImports returns the GALA packages the signature of a method of
	// receiver type recvType may also use: those the file declaring the type
	// dot-imports, when that is another file. See checkTypeNamesNative.
	receiverImports func(recvType string) map[string]bool

	// inTypePass is set while checkTypeNamesNative runs; see reportWith.
	inTypePass bool

	// fieldDefault is the field whose default the walk is in, nil outside
	// one (see field_default_refs.go).
	fieldDefault *fieldDefaultSite
	// onlyFieldDefaults reports GALA-E0098 alone (see checkUndefinedSymbols).
	onlyFieldDefaults bool
	// fileVals is the file's tuple-pattern and embed vals (fileLevelValNamesNative).
	fileVals map[string]bool
}

// checkUndefinedSymbols runs the existence check over nf, the file's native
// tree, whose imports are imports (scanFileImportsNative), and returns the
// collected errors in source order (see undefined_symbol_native.go).
// fileDotImportSets maps each file of the package (by canonical path) to the
// GALA package names it dot-imports; a method whose receiver type lives in
// another file may use that file's dot imports in its signature, the
// bare-name form of the allowance GALA-E0025 makes. With onlyFieldDefaults
// (the LSP analyzer, see skipUndefinedCheck) it checks the field defaults
// alone, and reports only GALA-E0098.
func (a *galaAnalyzer) checkUndefinedSymbols(
	nf nativeFile,
	imports []fileImport,
	richAST *transpiler.RichAST,
	filePath string,
	fileDotImportSets map[string]map[string]bool,
	onlyFieldDefaults bool,
) ([]*galaerr.SemanticError, error) {
	c, err := a.newUndefChecker(imports, richAST, filePath, fileDotImportSets)
	if err != nil {
		return nil, err
	}
	c.walker = scopewalk.New(c, undefWalkOptions())
	c.onlyFieldDefaults = onlyFieldDefaults
	// The value walk, then the type pass. Type positions are invisible to the
	// value walker, so they get their own pass over the same qualifier set.
	// Sharing the checker shares its `reported` map too, so a qualifier
	// missing in both a value and a type position is reported once rather
	// than twice — each report walks every search root to build its hint, so
	// the dedupe is worth real work. It runs under this function's eligibility
	// guards, which is why it lives here rather than standing alone. See
	// checkTypeNamesNative.
	root := nf.root.GalaNodeRef
	c.walkSourceFileNative(root)
	if !onlyFieldDefaults {
		c.checkTypeNamesNative(root)
	}
	if err := c.walker.Err(); err != nil {
		// Part of the file went unchecked.
		return nil, &InternalError{File: filePath, Err: err}
	}
	return c.sortedErrs(), nil
}

// newUndefChecker is the checker of the file at filePath, whose imports are
// imports, with no walker yet: the symbol table and the scope its checks
// decide by, whichever tree they read. See checkUndefinedSymbols for
// fileDotImportSets.
func (a *galaAnalyzer) newUndefChecker(imports []fileImport, richAST *transpiler.RichAST, filePath string, fileDotImportSets map[string]map[string]bool) (*undefChecker, error) {
	declared := indexDeclaredSymbols(richAST)
	for name := range a.undefinedSymbolLocalGoNames(filePath) {
		declared[name] = true
	}
	sourceTypes := make(map[string]bool)
	imported, err := a.importedTopLevelNames(imports)
	if err != nil {
		return nil, err
	}
	for name, isType := range imported {
		declared[name] = true
		if isType {
			sourceTypes[name] = true
		}
	}
	scope := a.buildGalaScope(imports, richAST, filePath, imported)
	return &undefChecker{
		rich:           richAST,
		declared:       declared,
		declaredTypes:  indexDeclaredTypeNames(richAST),
		scope:          scope,
		qualifiers:     collectQualifiers(imports, richAST),
		hintRoots:      a.hintRoots,
		importResolves: a.importPathResolvesTo,
		reported:       make(map[string]int),
		types:          a.indexTypes(imports, richAST, filePath, scope),
		imports:        imports,
		sourceTypes:    sourceTypes,
		receiverImports: func(recvType string) map[string]bool {
			return receiverFileImports(a.paths, richAST, recvType, filePath, fileDotImportSets)
		},
	}, nil
}

// sortedErrs is the checker's errors in source order.
func (c *undefChecker) sortedErrs() []*galaerr.SemanticError {
	sort.SliceStable(c.errs, func(i, j int) bool {
		if c.errs[i].Line != c.errs[j].Line {
			return c.errs[i].Line < c.errs[j].Line
		}
		return c.errs[i].Column < c.errs[j].Column
	})
	return c.errs
}

// fileImportsFullyLoaded reports whether every import declared by this file
// actually contributed its metadata. It is the precondition for running the
// undefined-symbol check: an import whose package failed to analyze (missing
// from a search path, mid-cycle, or a transpile failure) leaves the symbol
// table without any of that package's exports, and a name the analyzer never
// saw must not be reported as one the author never defined.
//
// Three shapes make a file ineligible, all of them "the analyzer did not learn
// this package's contents", never merely "this package is Go":
//
//   - ANY package that failed to load during this compilation, at any depth —
//     see the packageLoadFailures check below,
//   - a GALA import with no successfully-analyzed entry in analyzedPkgs, and
//   - a *dot* import of a Go package that contributed no symbols at all.
//     Dot-importing is what makes a Go package's exports reachable unqualified,
//     so they have to be enumerable; they normally are, via GoTypeInfo, and
//     then the check stays fully live. They are not when the Go SDK is absent
//     (type inference is silently disabled — see the note in AGENTS.md) or when
//     the package's name differs from its path's last segment, and only then
//     does the file stand down.
//
// A NAMED Go import never disqualifies a file: its symbols are reachable only
// through a qualifier, which the check accepts on sight. An earlier revision
// stood down for any Go dot-import whatsoever, which silently disabled the
// check for whole files over a healthy `import . "math"`.
// notePackageLoadFailure records that a package could not be loaded. Called
// from analyzePackage's single deferred error path, so it catches a failure at
// any depth of the import graph.
func (a *galaAnalyzer) notePackageLoadFailure(relPath string) {
	if a.packageLoadFailures != nil {
		a.packageLoadFailures[relPath] = true
	}
}

func (a *galaAnalyzer) fileImportsFullyLoaded(imports []fileImport, richAST *transpiler.RichAST) bool {
	// Any package that failed to load, at any depth, disqualifies every file
	// in this compilation. The file's own import list is not enough to decide
	// this: the missing package is usually one a DEPENDENCY imported. std
	// dot-imports go_builtins, for instance, so a file that imports nothing
	// still resolves a bare `Panic(...)` call through std's closure — and if go_builtins
	// did not load, that name goes missing without anything in the file
	// hinting why. Reporting it as undefined would blame the author for an
	// environmental failure.
	if len(a.packageLoadFailures) > 0 {
		return false
	}
	// The implicitly dot-imported prelude is subject to the same rule: it
	// never appears in the import list, so check it explicitly. (This is not
	// a special case for std — it is the one import the language adds on the
	// author's behalf, and it must be as loaded as any they wrote.)
	if entry, present := a.analyzedPkgs[registry.StdImportPath]; !present || entry == nil {
		return false
	}
	for _, imp := range imports {
		if a.isGalaImport(imp.Path) {
			if entry, present := a.analyzedPkgs[imp.Path]; !present || entry == nil {
				return false
			}
			continue
		}
		if imp.IsDot && !goPackageContributed(richAST, imp.Path) {
			return false
		}
	}
	return true
}

// goPackageContributed reports whether the analyzer learned any symbol of the
// Go package at `importPath`. Go metadata is keyed by package name: the real
// one when the analyzer learned it (RichAST.GoImportNames), else one of the
// names the path may bind. A package that renames itself beyond those simply
// reads as "contributed nothing", which is the safe answer for the caller.
func goPackageContributed(rich *transpiler.RichAST, importPath string) bool {
	if rich == nil {
		return false
	}
	for _, n := range transpiler.ImportNames(importPath, "", rich.GoImportNames[importPath]) {
		if n.Name != "" && (len(rich.GoExports[n.Name]) > 0 || goInfoDeclaresPackage(rich.GoTypeInfo, n.Name)) {
			return true
		}
	}
	return false
}

// goPackageName is the real name of the Go package at importPath, read from
// its type info: whichever name the path may bind that the package's symbols
// are filed under. Empty when none is.
func goPackageName(gi *transpiler.GoTypeInfo, importPath string) string {
	for _, n := range transpiler.ImportNames(importPath, "", "") {
		if goInfoDeclaresPackage(gi, n.Name) {
			return n.Name
		}
	}
	return ""
}

// goInfoDeclaresPackage reports whether any symbol in gi is filed under the
// package name `name`.
func goInfoDeclaresPackage(gi *transpiler.GoTypeInfo, name string) bool {
	if gi == nil || name == "" {
		return false
	}
	prefix := name + "."
	for k := range gi.Functions {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	for k := range gi.Types {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	for k := range gi.Variables {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	for k := range gi.Constants {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	for k := range gi.TypeAliases {
		if strings.HasPrefix(k, prefix) {
			return true
		}
	}
	return false
}

// importedTopLevelNames returns every name declared at the top level of the
// GALA packages this file imports, read straight from those packages' sources.
//
// It is a deliberate safety net rather than the primary resolution path. The
// merged metadata is the primary path, but it is not a complete record of what
// a package exports. Package-level `val`/`var` declarations, for instance,
// cross a package boundary only as RichAST.ImportedVals — exported names,
// keyed by the declaring package's import path — never into the importer's
// own PackageVals, which the transformer pre-registers as the current
// package's names. Rather
// than tie this existence check to how each export kind is modelled for code
// generation, the declarations are read directly. Any future export kind the
// metadata does not model is covered by the same net.
//
// Names are collected only for the *existence* test; nothing here influences
// type resolution or code generation. Results are cached per package directory:
// analyzePackage has already parsed these files, so parseFile usually finds
// them in the parsed-file cache, and a package's sources do not change
// during a build.
func (a *galaAnalyzer) importedTopLevelNames(imports []fileImport) (map[string]bool, error) {
	var pkgs []string
	for _, imp := range imports {
		if !a.isGalaImport(imp.Path) {
			continue // Go package — its symbols come from GoTypeInfo
		}
		// Only a dot import puts a package's names in scope unqualified; a
		// named import is reached through its qualifier, which is checked
		// separately.
		if imp.IsDot {
			pkgs = append(pkgs, strings.TrimPrefix(imp.Path, inRepoGalaImportPrefix))
		}
	}
	// The implicit prelude is subject to the same treatment as any written
	// import — it resolves through the ordinary package path, not a bypass.
	pkgs = append(pkgs, registry.StdPackageName)
	out := make(map[string]bool)
	for _, pkg := range pkgs {
		names, err := a.packageTopLevelNames(pkg)
		if err != nil {
			return nil, err
		}
		for name, isType := range names {
			out[name] = out[name] || isType
		}
	}
	// A prelude package registers type names its sources do not declare, such
	// as the `Ptr[T]` marker, which a type argument in an expression names
	// (`None[Ptr[T]]()`). See typeNameExists.
	for _, pkg := range registry.Global.PreludePackages() {
		for _, name := range pkg.Types {
			out[name] = true
		}
	}
	return out, nil
}

// packageTopLevelNames parses the .gala sources of the package at `relPath`
// and returns the names their top-level declarations introduce. A source that
// does not parse is left out; an internal error reading one is returned.
func (a *galaAnalyzer) packageTopLevelNames(relPath string) (map[string]bool, error) {
	if a.resolver == nil {
		return nil, nil
	}
	dirPath, err := a.resolver.ResolvePackagePath(relPath)
	if err != nil || dirPath == "" {
		return nil, nil
	}
	key := a.paths.canonical(dirPath)
	if cached, ok := a.importedNames[key]; ok {
		return cached, nil
	}
	entries, rerr := os.ReadDir(dirPath)
	if rerr != nil {
		if a.importedNames != nil {
			a.importedNames[key] = nil
		}
		return nil, nil
	}
	names := make(map[string]bool)
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || filepath.Ext(n) != ".gala" || strings.HasSuffix(n, "_test.gala") {
			continue
		}
		path := filepath.Join(dirPath, n)
		entry, perr := a.parseFile(path)
		if ie := asInternal(perr); ie != nil {
			return nil, ie
		}
		if entry != nil {
			addNames(names, typeNamesNative(entry.nf.root.GalaNodeRef))
		}
	}
	if a.importedNames != nil {
		a.importedNames[key] = names
	}
	return names, nil
}

// topLevelNameRecorder is the visitor that records into out every name the
// file's top-level declarations introduce: free functions, types, struct
// shorthands, sealed types and their case variants, package vals/vars
// (including tuple-pattern destructuring), and embed bindings. A name's value
// is true when it names a type. When methods is not nil, it also records
// there, by receiver type, the name of every method the file declares, in the
// same walk.
func topLevelNameRecorder(out map[string]bool, methods map[string]map[string]bool) topLevelVisitor {
	v := topLevelVisitor{name: func(name string, _ transpiler.SourcePos, kind string) {
		addName(out, name, kind == declKindType || kind == declKindVariant)
	}}
	if methods != nil {
		v.method = func(base, name string) {
			if base != "" {
				addMethod(methods, base, name)
			}
		}
	}
	return v
}

// topLevelVisitor is what forEachTopLevelNameNative reports a file's
// top-level names to.
type topLevelVisitor struct {
	// name gets each name a top-level declaration introduces, where its
	// identifier starts, and the kind of declaration.
	name func(name string, at transpiler.SourcePos, kind string)
	// method, when not nil, gets each method's receiver base type (see
	// nativeBaseTypeName) and name.
	method func(receiverBase, name string)
}

// The kinds of top-level declaration forEachTopLevelNameNative reports.
const (
	declKindFunction = "function"
	declKindType     = "type"
	declKindVariant  = "sealed variant"
	declKindValue    = "package-level value"
)

// undefinedSymbolLocalGoNames returns every name declared at the top level of
// the hand-written .go files sitting alongside `filePath` — unexported ones
// included.
//
// This closes a real gap in the analyzer's symbol table rather than papering
// over one. A mixed GALA+Go package may have a .gala file call an unexported
// helper declared in a .go file of the same package (json/codec.gala's
// `toBytes` comes from json/byte_utils.go). That call is legal Go once
// generated, but GoTypeInfo intentionally records only *exported* symbols,
// since those are the ones that cross a package boundary. Widening
// GoTypeInfo would leak unexported names into cross-package resolution, so
// the fuller list is collected here instead and used for existence only.
//
// Results are cached per directory: a package's .go files do not change
// during a build, and a 37-file GALA package would otherwise re-parse them
// once per file.
func (a *galaAnalyzer) undefinedSymbolLocalGoNames(filePath string) map[string]bool {
	if filePath == "" {
		return nil
	}
	// A test file may also use the package's Go test helpers.
	withTests := strings.HasSuffix(filePath, "_test.gala")
	key := a.paths.canonical(filepath.Dir(filePath))
	if withTests {
		key += "\x00test"
	}
	if cached, ok := a.localGoNames[key]; ok {
		return cached
	}
	names := parseLocalGoDeclNames(filepath.Dir(filePath), withTests)
	if a.localGoNames != nil {
		a.localGoNames[key] = names
	}
	return names
}

// parseLocalGoDeclNames parses `dir`'s hand-written .go files and returns the
// names their top-level declarations introduce. Stale transpiler output is
// excluded, since it restates what the .gala sources contribute; a .gen.go
// another generator wrote is kept (see genheader). In-package test files count
// only withTests.
func parseLocalGoDeclNames(dir string, withTests bool) map[string]bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var names map[string]bool
	record := func(name string) {
		if name == "" || name == "_" {
			return
		}
		if names == nil {
			names = make(map[string]bool)
		}
		names[name] = true
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".go") || (!withTests && strings.HasSuffix(n, "_test.go")) {
			continue
		}
		path := filepath.Join(dir, n)
		if genheader.StaleFile(path) {
			continue
		}
		f, perr := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if perr != nil || f == nil || strings.HasSuffix(f.Name.Name, "_test") {
			continue
		}
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name != nil {
					record(d.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if s.Name != nil {
							record(s.Name.Name)
						}
					case *ast.ValueSpec:
						for _, id := range s.Names {
							record(id.Name)
						}
					}
				}
			}
		}
	}
	return names
}

// importPathResolvesTo reports whether `importPath` is one the analyzer would
// resolve to `dir`. The hint uses it to pick, among the plausible spellings of
// a candidate package's import path, one that will actually work when pasted
// into the file — a directory can be reachable under the module's own prefix,
// under the GALA distribution prefix, or bare, depending on which search path
// it came from, and only the resolver knows which.
func (a *galaAnalyzer) importPathResolvesTo(importPath, dir string) bool {
	if a.resolver == nil || importPath == "" {
		return false
	}
	// Mirrors the in-repo/external split the import scan in Analyze makes.
	relPath := strings.TrimPrefix(importPath, inRepoGalaImportPrefix)
	resolved, err := a.resolver.ResolvePackagePath(relPath)
	if err != nil || resolved == "" {
		return false
	}
	return a.paths.canonical(resolved) == a.paths.canonical(dir)
}

// hintRoots returns the roots the import hint may scan, each paired with the
// module import prefix its subdirectories live under.
func (a *galaAnalyzer) hintRoots() []hintRoot {
	seen := make(map[string]bool)
	var roots []hintRoot
	add := func(dir string) {
		if dir == "" {
			return
		}
		abs, err := filepath.Abs(dir)
		if err != nil {
			abs = dir
		}
		if seen[abs] {
			return
		}
		seen[abs] = true
		roots = append(roots, hintRoot{dir: abs, prefix: modulePrefixOf(abs)})
	}
	if a.resolver != nil {
		add(a.resolver.ModuleRoot())
	}
	for _, sp := range a.searchPaths {
		add(sp)
	}
	return roots
}

// modulePrefixOf reads the module name declared by `dir`'s gala.mod (falling
// back to go.mod), which is the prefix its packages are imported under.
func modulePrefixOf(dir string) string {
	for _, name := range []string{"gala.mod", "go.mod"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
				return strings.TrimSpace(rest)
			}
		}
	}
	return ""
}

// indexDeclaredSymbols flattens every symbol in the merged metadata into a
// lookup set keyed by both qualified name and simple name.
func indexDeclaredSymbols(rich *transpiler.RichAST) map[string]bool {
	out := make(map[string]bool)
	add := func(key string) {
		if key == "" {
			return
		}
		out[key] = true
		out[simpleNameOf(key)] = true
	}
	for k := range rich.Functions {
		add(k)
	}
	for k := range rich.Types {
		add(k)
	}
	for k := range rich.CompanionObjects {
		add(k)
	}
	for k := range rich.TypeAliases {
		add(k)
	}
	for k := range rich.PackageVals {
		add(k)
	}
	if gi := rich.GoTypeInfo; gi != nil {
		for k := range gi.Functions {
			add(k)
		}
		for k := range gi.Types {
			add(k)
		}
		for k := range gi.Variables {
			add(k)
		}
		for k := range gi.Constants {
			add(k)
		}
		for k := range gi.TypeAliases {
			add(k)
		}
	}
	for pkg, symbols := range rich.GoExports {
		for _, s := range symbols {
			add(pkg + "." + s)
		}
	}
	return out
}

// collectQualifiers builds the set of identifiers that may legally appear on
// the left of a `pkg.Symbol` selector.
func collectQualifiers(imports []fileImport, rich *transpiler.RichAST) map[string]bool {
	q := make(map[string]bool)
	q[registry.StdPackageName] = true
	if rich.PackageName != "" {
		q[rich.PackageName] = true
	}
	for _, name := range rich.Packages {
		if name != "" {
			q[name] = true
		}
	}
	for alias := range rich.ImportAliases {
		q[alias] = true
	}
	for pkg := range rich.GoExports {
		q[pkg] = true
	}
	if gi := rich.GoTypeInfo; gi != nil {
		for k := range gi.Functions {
			addQualifierOf(q, k)
		}
		for k := range gi.Types {
			addQualifierOf(q, k)
		}
		for k := range gi.Variables {
			addQualifierOf(q, k)
		}
		for k := range gi.Constants {
			addQualifierOf(q, k)
		}
		for k := range gi.TypeAliases {
			addQualifierOf(q, k)
		}
	}
	// This file's own imports: every name each may bind (transpiler.ImportNames)
	// — how a Go import is referenced.
	for _, imp := range imports {
		pkgName := rich.GoImportNames[imp.Path]
		if pkgName == "" {
			pkgName = transpiler.PackageKeyName(rich.Packages[imp.Path], imp.Path) // a keyed package binds its own name
		}
		for _, n := range transpiler.ImportNames(imp.Path, imp.Alias, pkgName) {
			if n.Name != "" {
				q[n.Name] = true
			}
		}
	}
	return q
}

// indexDeclaredTypeNames returns the simple names of every type and companion
// object the merged metadata knows about. It anchors the `<Type>_<Method>`
// function form the transformer emits — see isGeneratedMethodForm.
func indexDeclaredTypeNames(rich *transpiler.RichAST) map[string]bool {
	out := make(map[string]bool)
	for k, tm := range rich.Types {
		if tm != nil && tm.Name != "" {
			out[tm.Name] = true
			continue
		}
		out[simpleNameOf(k)] = true
	}
	for k := range rich.CompanionObjects {
		out[simpleNameOf(k)] = true
	}
	if gi := rich.GoTypeInfo; gi != nil {
		for k := range gi.Types {
			out[simpleNameOf(k)] = true
		}
	}
	return out
}

// simpleNameOf strips a "pkg." qualifier from a metadata key.
func simpleNameOf(qualified string) string {
	if idx := strings.LastIndex(qualified, "."); idx > 0 && idx+1 < len(qualified) {
		return qualified[idx+1:]
	}
	return qualified
}

func addQualifierOf(q map[string]bool, qualified string) {
	if idx := strings.LastIndex(qualified, "."); idx > 0 {
		q[qualified[:idx]] = true
	}
}

// --- resolution -------------------------------------------------------------

// Reference implements scopewalk.Visitor. The shared walker calls it for every
// value-position identifier no enclosing scope binds; anything that does not
// then resolve through the compilation's symbol table is the error this pass
// exists to raise. Existence does not depend on how the name is used, but for a
// bare call of `Panic` (see resolves), which use.Called tells.
func (c *undefChecker) Reference(name string, at scopewalk.Site, use scopewalk.Use) {
	if c.resolves(name, use.Called) || c.fileVals[name] {
		c.reportFieldNamedVal(name, at)
		return
	}
	if c.reportFieldRead(name, at) || c.onlyFieldDefaults {
		return
	}
	c.report(name, at)
}

// resolves reports whether `name` denotes anything at all. Scope is already
// handled by the shared walker — it only reports names no scope binds — so this
// consults the compilation's symbol table alone. called reports whether the
// name is a call's callee.
func (c *undefChecker) resolves(name string, called bool) bool {
	if name == "" {
		return true
	}
	if galaBuiltinValueNames[name] || isGoPredeclaredTypeName(name) {
		return true
	}
	// Names owned by other coded checks keep their own, more specific
	// diagnostics — see otherCheckOwnedNames.
	if otherCheckOwnedNames[name] {
		return true
	}
	// A bare package name in value position is not a value, but rejecting it
	// is a separate concern from this existence check.
	if c.qualifiers[name] {
		return true
	}
	if c.declared[name] {
		// A bare call of go_builtins' Panic is lowered to Go's builtin, so it
		// needs no import. Used as a value, Panic is a name like any other.
		return called && name == transformer.PanicWrapperName || !c.scope.hides(name)
	}
	return c.isGeneratedMethodForm(name)
}

// isGeneratedMethodForm reports whether `name` is the function form of a
// method on a known type — `Array_FoldLeft`, `Some_Apply`, `Option_Map`.
//
// Go forbids a method from introducing its own type parameters, so the
// transformer emits such methods (and the synthesized Apply / Unapply / Copy /
// Equal on structs and sealed variants) as top-level `<Type>_<Method>`
// functions, and GALA source may call that form directly. Those names exist
// only after transformation, so the analyzer's metadata has no entry for them.
//
// The test is anchored on real metadata: the part before an underscore has to
// be a type this compilation actually knows. It is deliberately not anchored
// on the suffix, because the suffix may name a method the transformer
// synthesizes rather than one the author declared — which is exactly the set
// the analyzer cannot enumerate. The cost is that a misspelling after the
// underscore (`Array_Fldleft`) is not caught here; the Go compiler still
// rejects it.
func (c *undefChecker) isGeneratedMethodForm(name string) bool {
	for i, r := range name {
		if r != '_' || i == 0 {
			continue
		}
		if c.declaredTypes[name[:i]] {
			return true
		}
	}
	return false
}

func (c *undefChecker) report(name string, at scopewalk.Site) {
	c.reportWith(name, at, "", "")
}

// isReported reports whether name already has an error.
func (c *undefChecker) isReported(name string) bool {
	_, seen := c.reported[name]
	return seen
}

// reportWith reports name at site at with msg and hint. An empty msg means
// `undefined: name`, an empty hint hintFor's. A name with no site (no token)
// is not reported.
func (c *undefChecker) reportWith(name string, at scopewalk.Site, msg, hint string) {
	if at.NoSite() {
		return
	}
	// The span covers the reported token, which is normally the identifier
	// itself. For a name found inside an interpolated string the token is the
	// whole literal (a re-parsed fragment has no file position of its own), so
	// deriving the span from the token's text underlines the literal rather
	// than a name-length slice of it.
	span := at.Column + utf8.RuneCountInString(at.Text)
	if idx, seen := c.reported[name]; seen {
		// The type pass runs after the value pass, so a name both report may
		// first be used in a type position earlier in the file: point there.
		prev := c.errs[idx]
		if c.inTypePass && (at.Line < prev.Line || (at.Line == prev.Line && at.Column < prev.Column)) {
			moved := *prev
			moved.Line, moved.Column = at.Line, at.Column
			c.errs[idx] = moved.WithSpan(span)
		}
		return
	}
	code := galaerr.CodeUndefinedVariable
	if builtinsReportedHere[name] && msg == "" && hint == "" {
		if suggestion, ok := transformer.ForbiddenGoBuiltinHint(name); ok {
			code = galaerr.CodeForbiddenGoBuiltin
			msg = fmt.Sprintf("bare Go builtin %q is not part of GALA's surface", name+"(...)")
			hint = suggestion
		}
	}
	if msg == "" {
		msg = fmt.Sprintf("undefined: %s", name)
	}
	if hint == "" {
		hint = c.hintFor(name)
	}
	err := galaerr.NewCodedSemanticError(
		code,
		at.Line, at.Column, msg, hint,
	).WithSpan(span)
	c.reported[name] = len(c.errs)
	c.errs = append(c.errs, err)
}

// hintFor produces the actionable half of the diagnostic. When the name is
// declared by GALA packages the search paths can see, it names the import(s)
// that would bring it into scope; otherwise it falls back to generic guidance.
func (c *undefChecker) hintFor(name string) string {
	// The file imports a package that declares the name, but by name rather
	// than with a dot, so the name is reached through its qualifier.
	if qualifier, ok := c.scope.namedImportQualifier(name); ok {
		return fmt.Sprintf(
			"%s is declared in a package this file imports by name; call it as `%s.%s`, "+
				"or dot-import that package to use it unqualified.",
			name, qualifier, name)
	}
	if c.hints == nil {
		c.hints = newHintIndex(c.hintRoots())
	}
	candidates := galaPackagesDeclaring(name, c.hints, c.importResolves)
	switch len(candidates) {
	case 0:
		// Not on the search roots, but the compilation loaded a package that
		// declares it (typically another package of this module, reached
		// through the import graph): name its import path.
		if paths := c.scope.declaringImportPaths(name); len(paths) > 0 {
			return fmt.Sprintf(
				"%s is declared in %s, which this file does not import. "+
					"Add `import . \"<path>\"` to use it unqualified, or import it plainly and qualify the call.",
				name, strings.Join(quoteAll(paths), ", "))
		}
		return "check the spelling, add the import that introduces this name, or declare it — " +
			"every identifier must resolve to a binding, a declaration in this package, or an imported symbol"
	case 1:
		p := candidates[0]
		return fmt.Sprintf(
			"%s is declared in the GALA package %q, which this file does not import. "+
				"Add `import . %q` to use it unqualified, or `import %q` and call it as `%s.%s`.",
			name, p.importPath, p.importPath, p.importPath, p.pkgName, name)
	default:
		var quoted []string
		for _, p := range candidates {
			quoted = append(quoted, fmt.Sprintf("%q", p.importPath))
		}
		return fmt.Sprintf(
			"%s is declared in these GALA packages, none of which this file imports: %s. "+
				"Add `import . \"<the one you want>\"` to use it unqualified, "+
				"or import it plainly and qualify the call.",
			name, strings.Join(quoted, ", "))
	}
}

// --- walking ----------------------------------------------------------------

// undefWalkOptions configures the shared scope walker for this pass. Every
// choice is the one that cannot invent a reference, because a false positive
// here is a hard compile error on code that works:
//
//   - ParseInterpolations descends into `s"…$x"` bodies, so a name used only
//     inside an interpolation is checked like any other.
//   - RequireCleanInterpolationParse drops a fragment whose re-parse reported
//     errors, so the parser's error recovery can never become a diagnostic. Narrow
//     by nature: the expression parser stops at the longest valid prefix
//     without complaining, so `${x +}` still yields `x`.
//   - SkipCompositeLiteralKeys omits `T{Field: v}`'s key, which names a struct
//     field rather than a value.
//   - SkipTypedPatternArgument omits the identifier of an `x: T` pattern in
//     argument position, which is not clearly a value reference.
//   - BindWholePattern stays FALSE, so a `case` binds only the names it
//     actually introduces instead of every identifier it mentions. Constructor
//     and extractor names in a pattern are still neither bound nor checked —
//     the walker ignores them — but they no longer leak into the arm's scope,
//     so the arm's BODY is checked against the names the pattern really
//     introduces rather than a set inflated by its constructors. Strictly
//     tighter, and it cannot add a reference the blunt form did not have.
//   - The walk on the native tree binds the two binders the walker does not
//     model, a declaration's type parameters and a method's receiver, through
//     its enter hook (bindFunctionDeclarationScopeNative).
func undefWalkOptions() scopewalk.Options {
	return scopewalk.Options{
		ParseInterpolations:            true,
		RequireCleanInterpolationParse: true,
		SkipCompositeLiteralKeys:       true,
		SkipTypedPatternArgument:       true,
	}
}

// --- import hint discovery --------------------------------------------------

// galaPkgExport names a GALA package that declares a sought-after symbol.
type galaPkgExport struct {
	importPath string
	pkgName    string
}

// galaDeclarationKeywords are the top-level declaration forms of a .gala
// source file; goDeclarationKeywords the same for the hand-written .go half of
// a GALA package (go_interop and friends export their symbols that way).
var (
	galaDeclarationKeywords = []string{"func ", "type ", "struct ", "sealed type ", "val ", "var "}
	goDeclarationKeywords   = []string{"func ", "type ", "var ", "const "}
)

// hintSource is one source file the import hint may search — a non-test
// .gala file, or a hand-written .go file of a GALA package — reduced to what
// the hint needs: its directory, its package name and its top-level names.
type hintSource struct {
	dir   string
	pkg   string
	names map[string]bool
}

// hintIndex holds, per hint root (in root order), the source files under it.
// It is built once per checker and shared by every undefined name the file
// reports: rescanning the tree for each name cost seconds on a
// repository-sized root once a file had a few typos. A root is read only when
// every earlier root came up empty, so the common case — the name is declared
// under the first root — never walks the later ones.
type hintIndex struct {
	roots []hintRoot
	files [][]hintSource
	read  []bool
}

func newHintIndex(roots []hintRoot) *hintIndex {
	return &hintIndex{roots: roots, files: make([][]hintSource, len(roots)), read: make([]bool, len(roots))}
}

// filesUnder returns root i's source files, reading them on first use. It only
// runs when an error is already being emitted, so a successful compile never
// pays for the directory walk.
func (idx *hintIndex) filesUnder(i int) []hintSource {
	if idx.read[i] {
		return idx.files[i]
	}
	idx.read[i] = true
	root := idx.roots[i]
	if root.dir == "" {
		return nil
	}
	// WalkDir, not Walk: Walk lstats every entry, most of them files this
	// search never opens. WalkDir reads the entry type from the directory
	// listing; like Walk, it does not follow links.
	_ = filepath.WalkDir(root.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d == nil {
			return nil
		}
		if d.IsDir() {
			base := filepath.Base(path)
			if path != root.dir && (strings.HasPrefix(base, ".") || strings.HasPrefix(base, "bazel-") ||
				base == "node_modules" || base == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		var keywords []string
		switch {
		case filepath.Ext(path) == ".gala" && !strings.HasSuffix(path, "_test.gala"):
			keywords = galaDeclarationKeywords
		case filepath.Ext(path) == ".go" && !strings.HasSuffix(path, "_test.go"):
			keywords = goDeclarationKeywords
		default:
			return nil
		}
		data, rerr := os.ReadFile(path)
		// The transpiler's own output restates a .gala file the walk reads.
		if rerr != nil || genheader.Stale(path, data) {
			return nil
		}
		pkg, names := scanHintSource(string(data), keywords)
		if pkg == "" || pkg == "main" {
			return nil
		}
		idx.files[i] = append(idx.files[i], hintSource{dir: filepath.Dir(path), pkg: pkg, names: names})
		return nil
	})
	return idx.files[i]
}

// galaPackagesDeclaring finds every importable package in idx that declares a
// top-level `name`. Declarations are read from the candidate packages' own
// source — their `func` / `type` / `struct` / `sealed type` / `val` / `var`
// declarations — so the association comes from real declarations rather than
// a name list or a path substring. Roots are tried in order and the first one
// with a match wins.
func galaPackagesDeclaring(name string, idx *hintIndex, resolves func(importPath, dir string) bool) []galaPkgExport {
	var found []galaPkgExport
	for i, root := range idx.roots {
		seenDir := make(map[string]bool)
		for _, f := range idx.filesUnder(i) {
			if seenDir[f.dir] || !f.names[name] {
				continue
			}
			rel, rerr := filepath.Rel(root.dir, f.dir)
			if rerr != nil {
				continue
			}
			rel = filepath.ToSlash(rel)
			if rel == "." || rel == "" || strings.HasPrefix(rel, "..") {
				continue
			}
			importPath := pickImportPath(rel, root.prefix, f.dir, resolves)
			if importPath == "" {
				continue
			}
			seenDir[f.dir] = true
			found = append(found, galaPkgExport{importPath: importPath, pkgName: f.pkg})
		}
		if len(found) > 0 {
			break
		}
	}
	// Lexicographic order keeps the hint stable across runs and filesystems.
	sort.Slice(found, func(i, j int) bool { return found[i].importPath < found[j].importPath })
	return found
}

// pickImportPath chooses the spelling of `dir`'s import path that the resolver
// actually maps back to `dir`, so the hint never suggests a path the compiler
// would reject. Candidates, in preference order: the containing module's own
// prefix, the GALA distribution prefix (how the packages shipped with the
// toolchain are written), and the bare relative path. When the resolver cannot
// confirm any of them — it is absent, or the package sits somewhere it does not
// search — the module-prefixed form is returned as the best available guess,
// since suppressing the hint entirely would be less useful than an approximate
// one.
func pickImportPath(rel, modulePrefix, dir string, resolves func(importPath, dir string) bool) string {
	var candidates []string
	if modulePrefix != "" {
		candidates = append(candidates, modulePrefix+"/"+rel)
	}
	candidates = append(candidates, inRepoGalaImportPrefix+rel, rel)
	if resolves != nil {
		for _, c := range candidates {
			if resolves(c, dir) {
				return c
			}
		}
	}
	return candidates[0]
}

// scanHintSource returns, in one pass over `src`, its package clause and the
// names it declares at the top level: the identifier right after one of
// `keywords`. Top-level declarations start in column 0 in both GALA and
// gofmt'd Go; anything indented belongs to a nested scope and is not an
// export.
func scanHintSource(src string, keywords []string) (string, map[string]bool) {
	pkg := ""
	names := make(map[string]bool)
	for line := range strings.Lines(src) {
		if pkg == "" {
			if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "package "); ok {
				pkg = strings.TrimSpace(rest)
				continue
			}
		}
		if line == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		for _, kw := range keywords {
			rest, ok := strings.CutPrefix(line, kw)
			if !ok {
				continue
			}
			rest = strings.TrimLeft(rest, " \t")
			end := strings.IndexFunc(rest, func(r rune) bool {
				return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r)
			})
			if end < 0 {
				end = len(rest)
			}
			if end > 0 {
				names[rest[:end]] = true
			}
		}
	}
	return pkg, names
}

// --- type-position names -----------------------------------------------------

// checkTypeQualifier checks name, the package qualifier of a qualified type
// name, written at at.
func (c *undefChecker) checkTypeQualifier(name string, at scopewalk.Site) {
	if !c.qualifiers[name] {
		c.report(name, at)
	}
}

// checkBareTypeName checks name, an unqualified type name written at at.
// Besides a TypeContext's, the grammar spells three type positions as a bare
// identifier: an alias target (`type Coord Point`), a type parameter's
// constraint (`[T Number]`) and an unnamed parameter of a function type
// (`func(Widget) int`).
func (c *undefChecker) checkBareTypeName(name string, at scopewalk.Site, typeParams, extra map[string]bool) {
	switch {
	case typeParams[name]:
	case name == "_":
		// `_` is a wildcard the transformer gives its meaning to: any type
		// argument in a type pattern (`case a: Array[_]`), an inferred lambda
		// parameter type (`(x _) => x`), and its own errors elsewhere.
	case c.sourceTypes[name]:
		// The source of a package this file dot-imports declares it as a type,
		// whatever the metadata recorded.
	case c.scope.hidesFrom(name, extra):
		c.report(name, at)
	case c.typeNameExists(name, extra):
	case len(c.types.galaOwners[name]) > 0:
		c.report(name, at)
	case c.isReported(name):
		// report moves the existing error to the first use; the hint below
		// would be thrown away.
		c.report(name, at)
	default:
		if hint := c.goTypeHint(name); hint != "" {
			// Only a Go package this file does not dot-import declares it.
			c.reportWith(name, at, "", hint)
		} else if c.scope.declaresVisibly(name, extra) {
			// A function or value this file can name: say so rather than
			// suggest an import the file may already have.
			c.reportWith(name, at, fmt.Sprintf("%s is not a type", name),
				fmt.Sprintf("%s names a function or value; a type position needs a type", name))
		} else {
			c.report(name, at)
		}
	}
}

// typeNameExists reports whether an unqualified type name denotes a type: a Go
// predeclared one, one of typeIndex's, or one the prelude registers. Type
// parameters and types declared inside function bodies are bound by the
// caller. extra holds the packages a method signature may also use, as for
// galaScope.hidesFrom.
func (c *undefChecker) typeNameExists(name string, extra map[string]bool) bool {
	if isGoPredeclaredTypeName(name) || c.types.has(name, extra) {
		return true
	}
	// A prelude package registers its type surface, which includes types its
	// .gala sources do not declare: the `Sendable[F]` marker, which nothing
	// declares, and Go-defined ones such as std's `EmbeddedFS`, whose Go type
	// info is not always loaded. The transformer resolves prelude types from
	// the same registry.
	_, ok := registry.Global.IsPreludeType(name)
	return ok
}

// typeIndex holds what may denote a type in one file. Unlike the value check's
// table it leaves out functions and values, and every type is checked against
// the packages this file can name it from unqualified, so `func f(d Duration)`
// under a plain `import "time"` is reported.
type typeIndex struct {
	// localGo holds the declarations of this package's own Go files.
	localGo map[string]bool
	// galaOwners maps a name to the GALA packages declaring it as a type,
	// alias or companion, or in their own Go files (GoExports, which holds the
	// scanned Go files of GALA packages only, without telling types apart).
	galaOwners map[string][]string
	// galaVisible is galaScope's visible set: this package, the prelude and
	// the GALA packages this file dot-imports.
	galaVisible map[string]bool
	// goVisible holds the names the Go packages this file dot-imports are
	// filed under in GoTypeInfo.
	goVisible map[string]bool
	goInfo    *transpiler.GoTypeInfo
}

// has reports whether name is a type here. extra adds the GALA packages a
// method signature may also use; a Go dot import is scoped to its own file, in
// Go as here, so it gives no such allowance.
func (ti typeIndex) has(name string, extra map[string]bool) bool {
	if ti.localGo[name] {
		return true
	}
	for _, pkg := range ti.galaOwners[name] {
		if ti.galaVisible[pkg] || extra[pkg] {
			return true
		}
	}
	if gi := ti.goInfo; gi != nil {
		for pkg := range ti.goVisible {
			if gi.Types[pkg+"."+name] != nil {
				return true
			}
			if _, ok := gi.TypeAliases[pkg+"."+name]; ok {
				return true
			}
		}
	}
	// A Go package's type info comes from the host's build context, which
	// lacks the types only another platform's files declare, and, when the
	// package itself did not load, holds just the types other packages
	// mention. So in a file that dot-imports a Go package, a name not found
	// may still be one of its types, and is not reported.
	return len(ti.goVisible) > 0
}

func (a *galaAnalyzer) indexTypes(imports []fileImport, rich *transpiler.RichAST, filePath string, scope galaScope) typeIndex {
	ti := typeIndex{
		localGo:     a.undefinedSymbolLocalGoNames(filePath),
		galaOwners:  make(map[string][]string),
		galaVisible: scope.visible,
		goVisible:   goDotImportNames(a, imports, rich),
		goInfo:      rich.GoTypeInfo,
	}
	addGala := func(key, pkg string) {
		name := simpleNameOf(key)
		if pkg == "" {
			pkg = rich.PackageName
			if dot := strings.LastIndexByte(key, '.'); dot > 0 {
				pkg = key[:dot]
			}
		}
		ti.galaOwners[name] = append(ti.galaOwners[name], pkg)
	}
	for k, tm := range rich.Types {
		if tm != nil {
			addGala(k, tm.Package)
		}
	}
	for k := range rich.TypeAliases {
		addGala(k, "")
	}
	for k, co := range rich.CompanionObjects {
		if co != nil {
			addGala(k, co.Package)
		}
	}
	for pkg, symbols := range rich.GoExports {
		for _, s := range symbols {
			ti.galaOwners[s] = append(ti.galaOwners[s], pkg)
		}
	}
	return ti
}

// goTypeHint is the hint for a type name only Go packages this file does not
// dot-import declare, or "" when none does. It names the qualifier of one the
// file imports by name, if any, and otherwise one that declares it.
func (c *undefChecker) goTypeHint(name string) string {
	gi := c.rich.GoTypeInfo
	if gi == nil {
		return ""
	}
	declares := func(pkg string) bool {
		_, alias := gi.TypeAliases[pkg+"."+name]
		return gi.Types[pkg+"."+name] != nil || alias
	}
	for _, imp := range c.imports {
		if imp.IsDot || imp.Alias == "_" {
			continue
		}
		pkgName := c.rich.GoImportNames[imp.Path]
		if pkgName == "" || !declares(pkgName) {
			continue
		}
		qualifier := imp.Alias
		if qualifier == "" {
			qualifier = pkgName
		}
		return fmt.Sprintf("%s is a type of the Go package %q, which this file imports by name; write `%s.%s`",
			name, imp.Path, qualifier, name)
	}
	var owners []string
	for _, m := range []map[string]bool{goKeyPackages(gi.Types, name), goKeyPackages(gi.TypeAliases, name)} {
		for pkg := range m {
			owners = append(owners, pkg)
		}
	}
	if len(owners) == 0 {
		return ""
	}
	owner := slices.Min(owners)
	return fmt.Sprintf("%s is a type of the Go package %s, which this file does not import; import the package that declares it and write `%s.%s`",
		name, owner, owner, name)
}

// goKeyPackages returns the packages m files name under ("pkg.name" keys).
func goKeyPackages[V any](m map[string]V, name string) map[string]bool {
	out := make(map[string]bool)
	suffix := "." + name
	for k := range m {
		if strings.HasSuffix(k, suffix) && len(k) > len(suffix) {
			out[k[:len(k)-len(suffix)]] = true
		}
	}
	return out
}

// receiverBaseTypeOf is the bare type name of text, a receiver type's
// pointee as written (`Box[T]`): its text before the type arguments.
func receiverBaseTypeOf(text string) string {
	if i := strings.IndexByte(text, '['); i >= 0 {
		text = text[:i]
	}
	return text
}

// receiverFileImports returns the per-file import entry (a set of GALA
// package names, a list of import paths) of the file that declares recvType,
// when that is a different file from filePath.
func receiverFileImports[V any](paths *pathCache, rich *transpiler.RichAST, recvType, filePath string, fileImportSets map[string]V) V {
	var zero V
	tm := rich.Types[recvType]
	if tm == nil {
		tm = rich.Types[rich.PackageName+"."+recvType]
	}
	if tm == nil || tm.DefinedIn == "" {
		return zero
	}
	declaring := paths.canonical(tm.DefinedIn)
	if declaring == paths.canonical(filePath) {
		return zero
	}
	return fileImportSets[declaring]
}
