package analyzer

import (
	"errors"
	"fmt"
	"go/ast"
	goparser "go/parser"
	"go/token"
	"io/ioutil"
	"iter"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"martianoff/gala/galaerr"
	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/genheader"
	"martianoff/gala/internal/transpiler/module"
	"martianoff/gala/internal/transpiler/profiler"
	"martianoff/gala/internal/transpiler/registry"
	"martianoff/gala/internal/transpiler/resolver"
	"martianoff/gala/internal/transpiler/transformer"
)

// checkInternalImport rejects an import of a package under an `internal`
// directory that the importing package is not inside the tree of, reporting it
// at the import's own position in the .gala source.
//
// GALA applies Go's rule unchanged, including to the standard library: there
// is no exemption for `martianoff/gala/...`, because std resolves through the
// same mechanism as any other GALA library.
//
// TWO signals must agree before anything is reported:
//
//  1. the import path — importPath names an internal package that importerPath
//     is outside of; and
//  2. the layout on disk — the importing file really does sit outside the
//     internal directory's parent.
//
// Requiring both is what keeps the check honest under Bazel, where a
// gala_library's declared `importpath` need not mirror where its sources live.
// This repository's own examples do exactly that, so signal 1 alone would
// reject a package importing its own internal/ subtree.
//
// Every path that cannot establish a violation returns nil. The Go compiler
// still rejects the generated code, so failing open costs a worse error
// message rather than a missed violation.
func (a *galaAnalyzer) checkInternalImport(importerPath string, imp fileImport, filePath string) error {
	importPath := imp.Path
	if module.AllowsInternalImport(importerPath, importPath) {
		return nil
	}

	// Signal 1 fired. Corroborate against the layout before reporting.
	importedDir, err := a.resolver.ResolvePackagePath(importPath)
	if err != nil || importedDir == "" {
		return nil
	}
	if !module.DirContainsInternalViolation(filepath.Dir(filePath), importedDir) {
		return nil
	}

	root, _ := module.InternalPackageRoot(importPath)
	msg := fmt.Sprintf("package %q is internal to %q and cannot be imported from %q",
		importPath, root, importerPath)
	// The first clause becomes the inline caret annotation (see
	// galaerr.terseHint), so it is kept short and free of interpolation —
	// a long module path would push it past the 60-rune cap and be truncated
	// mid-word. The specifics belong in the footer clause.
	hint := fmt.Sprintf(
		"internal packages are private to their parent tree; "+
			"import something %q exports instead, or move this package out of internal/ to make it public",
		root)

	violation := galaerr.NewCodedSemanticError(
		galaerr.CodeInternalPackageImport,
		imp.PathAt.Line,
		imp.PathAt.Column,
		msg,
		hint,
	)
	violation.FilePath = filePath
	return violation
}

// checkGoModuleRequired rejects an import of a Go package outside the
// standard library that no module the build requires provides (see
// galaAnalyzer.requiredModules). Its types are unknown without the module's
// source, so the transpiler would emit Go that calls into it blindly — a
// method on a value of an unknown type, a (T, error) result left unlowered —
// and `go build` would fail on that generated code instead.
func (a *galaAnalyzer) checkGoModuleRequired(imp fileImport, filePath string) error {
	if a.requiredModules == nil || transpiler.IsGoStdlibPath(imp.Path) {
		return nil
	}
	if slices.ContainsFunc(a.requiredModules, func(m string) bool { return moduleProvides(m, imp.Path) }) {
		return nil
	}
	err := galaerr.NewCodedSemanticError(
		galaerr.CodePackageNotFound,
		imp.PathAt.Line,
		imp.PathAt.Column,
		fmt.Sprintf("package not found: no module required in gala.mod provides Go package %q", imp.Path),
		fmt.Sprintf("require its module in gala.mod; run `gala mod add %s@<version> --go` "+
			"(for a package in a subdirectory of its module, name the module's path)", imp.Path),
	)
	err.FilePath = filePath
	return err
}

// moduleProvides reports whether the module at path module can provide the
// package at importPath: the module's root or a directory below it, except
// below a major-version suffix (`module/v2/...` is the module `module/v2`).
func moduleProvides(module, importPath string) bool {
	rest, ok := strings.CutPrefix(importPath, module)
	if !ok || rest != "" && rest[0] != '/' {
		return false
	}
	first, _, _ := strings.Cut(strings.TrimPrefix(rest, "/"), "/")
	major, isMajor := strings.CutPrefix(first, "v")
	if n, err := strconv.Atoi(major); isMajor && err == nil && n >= 2 && strconv.Itoa(n) == major {
		return false
	}
	return true
}

// CheckStdConflict returns an error if the given name conflicts with std library exports.
// The names it guards are the ones the transpiler gives built-in meaning
// (Option, Tuple, Immutable, Some, ...: constructor inference, tuple syntax,
// immutability), so a declaration of one is rejected. Every other std type is
// shadowed by a same-named declaration of the package (see
// resolver.TypeResolver).
//
// This function delegates to the registry package which is the source of truth
// for prelude package exports.
func CheckStdConflict(name, pkgName string) error {
	return registry.CheckStdConflict(name, pkgName)
}

type galaAnalyzer struct {
	baseMetadata *transpiler.RichAST
	parser       transpiler.GalaParser
	searchPaths  []string
	packageFiles []string // Explicit sibling files belonging to the same package
	// pkgImportPath is the import path of the package analyzePackage is
	// loading ("" for the compilation unit): its files record it as
	// RichAST.OwnImportPath rather than a path derived from the directory
	// layout, which under Bazel need not match the declared importpath.
	pkgImportPath string
	// analyzedPkgs caches per-package metadata across files in a batch.
	// Each entry holds an OWN-ONLY projection of the package's RichAST
	// (Types/Functions/methods/etc. originating in that package). The
	// transitive closure required by a downstream consumer is reconstructed
	// at read time by recursively merging direct-import entries via
	// analyzedPkgImports — see mergeAnalyzedClosureAt. This bounds the
	// in-memory size of the batch cache to O(packages × own_metadata)
	// instead of O(packages × full_closure), which is the in-memory
	// counterpart to PR #308's on-disk cache projection.
	analyzedPkgs       map[string]*transpiler.RichAST // Cache of analyzed packages (own-only projections)
	analyzedPkgImports map[string][]string            // path -> direct GALA import paths (for closure rehydration)
	// renamedPkgs memoizes renamedPkg per analyzedPkgs entry and renames.
	renamedPkgs map[string]*transpiler.RichAST
	// closures memoizes closureOf per analyzedPkgs entry.
	closures map[string][]string
	// reachedGo memoizes reachedGoPackages per analyzedPkgs entry.
	reachedGo map[string]reachedGoMemo
	// reachedInfos memoizes the type info of the Go packages reachedGo
	// lists, loaded on first use (addReachedGo).
	reachedInfos         *reachedGoInfos
	checkedDirs          map[string]bool
	resolver             *module.Resolver           // Handles module root discovery and package path resolution
	currentRichAST       *transpiler.RichAST        // Set during Analyze() for cross-reference in resolveTypeWithParams
	currentOwnMethods    map[string]map[string]bool // Method names the package being analyzed declares in GALA, by receiver type, from its source before any is registered
	currentOwnTypes      map[string]bool            // Top-level names the package being analyzed declares (true: a type), from its source before any is registered — a type declared further down still shadows std's
	currentDotImportPkgs map[string]bool            // Package names dot-imported by the current file OR any sibling — package-wide on purpose: sibling declarations resolve through it too, and GALA-E0025 (not this set) enforces per-file imports
	currentQualifiers    fileQualifiers             // Import table of the file whose declarations are being resolved (see fileQualifiers)
	analyzeDepth         int                        // recursion depth for profiling
	// internalErr is the first InternalError met loading a package during the
	// current top-level analysis, which fails it (see analyzeFile).
	internalErr *InternalError
	cache       *analysisCache // disk-based package analysis cache

	// pendingResolveErrors collects GALA-E0025 errors for unqualified
	// names that don't resolve through the current file's explicit
	// imports + std prelude + current package. Drained at the end of
	// each top-level Analyze (analyzeDepth == 1) so the user gets a
	// concrete error rather than the previous silent "default to
	// current package" mis-qualification. Never carries across
	// recursive analyzePackage boundaries — each sibling/dependency
	// analysis collects its own list.
	pendingResolveErrors []*galaerr.SemanticError

	// P1 (perf): per-analyzer in-memory cache of parsed sibling ASTs.
	// Key is the canonical directory path; value holds the trees and paths
	// captured on the first scan. Reused across Analyze() calls within the
	// same process so a 5-file package does not re-read and re-parse its
	// siblings 5 times — the dominant cost in the analyze phase (86.9% of
	// total transpile time for collection_immutable/list.gala, baseline
	// 2.6s on Windows).
	siblingTreeCache map[string]*siblingCacheEntry

	// Per-file parse cache used by the explicit-package-files branch (and
	// reusable by anyone else that wants to load + parse a .gala by path).
	// Keyed by canonical absolute path; invalidated by mtime+size mismatch.
	// Survives BatchAnalyzer.SetPackageFiles so a 37-file package amortizes
	// sibling parsing to roughly N parses instead of N×(N−1).
	//
	// parsedFileCacheMu guards parsedFileCache against concurrent
	// writes. Pointer type (not embedded value) so that a child
	// analyzer constructed with a shared parsedFileCache can also
	// share the mutex — otherwise a copied value-typed mutex would
	// give the child its own lock and let goroutines from parent and
	// child write to the same map under different locks.
	parsedFileCache   map[string]*parsedFileEntry
	parsedFileCacheMu *sync.Mutex

	// Per-analyzer in-memory cache of analyzePackage results, keyed by the
	// resolved package directory path. The same package directory is
	// frequently reached through several different import paths during the
	// closure walk on apex transpiles (e.g. martianoff/gala/std appears in
	// every file's import list AND inside every transitive dep's import
	// list). Without this layer, each visit re-runs hashPackageDir +
	// cache.Get + gob.Decode + rehydrateImports — a ~50 ms-per-package
	// disk-bound dance that on ubuntu-latest CI runners stretches to the
	// hundreds of seconds for a single apex action. The memoization makes
	// the work O(unique-packages) per worker process instead of
	// O(visits-during-closure-walk).
	pkgResultCache map[string]*pkgResultCacheEntry

	// When true, the undefined-symbol check (GALA-E0023) does not run. Set for
	// the LSP, whose contract is best-effort metadata for editor features
	// rather than a compile gate: Analyze surfaces a single error and drops
	// the RichAST, so one unresolved identifier would abort the whole file's
	// analysis and take completion, hover and go-to-definition down with it —
	// while the author is mid-keystroke and the name legitimately does not
	// exist yet. Reporting it as a non-fatal editor diagnostic instead needs
	// Analyze to return partial results alongside errors, which is a separate
	// change.
	skipUndefinedCheck bool
	// keepOwnErrors, set for the LSP, reports the analyzed file's own
	// analysis error even when an imported package's metadata is partial:
	// the editor shows the file's diagnostics, at their places in it, and a
	// dependency's error is the build's to report (see
	// RichAST.ReportDependencyErrors).
	keepOwnErrors bool
	// onInferInit, when set, is told of each package-level initializer
	// inferPackageValInitTypeNative types, and the type it got. It observes
	// and changes nothing; TestValInitTypeShapes sets it.
	onInferInit func(e native.ExpressionNode, got transpiler.Type)

	// goSrcDirs maps a Go import-path prefix (a module path, or an exact
	// package path) to the on-disk directory holding that package's .go
	// source. It is the module-aware escape hatch for third-party Go
	// interop: go/importer's "source" mode (AnalyzeGoPackage) is
	// GOPATH/GOROOT-based and cannot resolve a versioned module from the
	// module cache (CLI) or Bazel's external tree, so it returns nothing for
	// e.g. github.com/google/uuid. When the importer comes up empty, the
	// analyzer falls back to parsing the package's real .go sources from the
	// directory resolved here (the same code path that already resolves
	// hand-written local .go files). Populated by the builder (from gala.mod
	// + GOMODCACHE) and by the worker's --go-src flag (from the Bazel rule).
	// Nil when no Go module sources are wired in (stdlib-only projects).
	goSrcDirs map[string]string

	// requiredModules, when not nil, holds the path of every module the build
	// requires: the main module, the GALA modules it requires transitively,
	// and the Go modules all of them require, with those Go modules' own
	// requirements. A Go import no module of it provides is GALA-E0020: none
	// of its types are known, and the transpiler cannot lower calls into it.
	// Set by the CLI builder from gala.mod; nil (under Bazel, which states Go
	// dependencies in BUILD files, and in the LSP) skips the check.
	requiredModules []string

	// localGoNames caches, per package directory, the names every top-level
	// declaration in that directory's hand-written .go files introduces —
	// unexported ones included. GoTypeInfo deliberately keeps only exported
	// symbols, because that is what crosses a package boundary; but a .gala
	// file may call an unexported helper declared in a .go file of its OWN
	// package, so the undefined-symbol check needs the fuller list. Keyed by
	// canonical directory path; nil until the first mixed GALA+Go package is
	// analyzed. See undefinedSymbolLocalGoNames.
	localGoNames map[string]map[string]bool

	// packageLoadFailures records every package that failed to load during
	// this compilation, at any depth. It is the precondition the
	// undefined-symbol check needs but could not get from a file's own import
	// list: a package that failed to load contributes none of its symbols, and
	// the failure is usually in something a DEPENDENCY imported rather than
	// the file being compiled — std dot-imports go_builtins, so a missing
	// go_builtins makes bare `Panic` unresolvable in a file that imports
	// nothing at all. Shared with child analyzers, and never cleared: a
	// package that could not be loaded stays unloadable for the build.
	packageLoadFailures map[string]bool

	// importedNames caches, per resolved package directory, the names that
	// package's .gala sources declare at the top level. It backs the
	// undefined-symbol check's safety net for export kinds the merged
	// metadata does not model (package-level val/var, notably). Keyed by
	// canonical directory path. See importedTopLevelNames.
	importedNames map[string]map[string]bool

	// paths memoizes symlink resolution for every path comparison the
	// analyzer makes. See pathCache. Nil (in tests that build the struct
	// directly) resolves without caching.
	paths *pathCache
}

// siblingCacheEntry is the value stored in galaAnalyzer.siblingTreeCache.
// dirSize captures the number of .gala files discovered during the
// initial scan; on a cache hit we revalidate by re-checking that count.
// If the directory listing has changed shape since we cached, we drop
// the entry and re-scan from disk.
type siblingCacheEntry struct {
	files   []pkgFile
	failed  []string // the directory's .gala files that did not parse
	dirSize int
}

// pkgFile is a file of the analyzed package besides the analyzed one, a
// sibling: its path, as the analysis was given or found it, and its parse,
// as the parsed-file cache holds it.
type pkgFile struct {
	path string
	*parsedFileEntry
}

// docs is the sibling's doc comments.
func (f pkgFile) docs() galaparser.Docs { return f.parsed.Docs }

// pkgResultCacheEntry is one slot in galaAnalyzer.pkgResultCache. We
// stash the fully-analyzed RichAST so a subsequent analyzePackage call
// for the same directory short-circuits before doing any disk work,
// AND we stash the directImports list so the closure walker that
// already lives on the warm-cache path keeps functioning. Cached
// entries are valid for the lifetime of the worker process: source
// files don't change during a single Bazel build, and the cache is
// dropped when the BatchAnalyzer is replaced.
type pkgResultCacheEntry struct {
	pkgAST        *transpiler.RichAST
	directImports []string
}

// parsedFileEntry is one slot in galaAnalyzer.parsedFileCache. The
// (mtime, size) pair is the staleness check: if either changes between
// stat calls, the cached tree is dropped and the file is re-parsed.
type parsedFileEntry struct {
	// parsed is the file's parse: its doc comments and its native-tree
	// handle, trimmed already (see parseFileEntry), which every read of
	// the file takes (see siblings_native.go).
	parsed *galaparser.Parsed
	// nf is the native tree of parsed's handle, its declarations bucketed
	// once (nativeFileOf), for every analysis that reads the file.
	nf      nativeFile
	pkgName string
	// pkgPos is where the file's package clause starts.
	pkgPos transpiler.SourcePos
	// syntaxErr is the parse failure of a file that does not parse (parsed
	// is nil then), stamped with the file's path. Cached like a parse, so a
	// broken sibling is not re-parsed by every file of its package.
	syntaxErr error
	// internalErr is the InternalError of a file that parses but has no
	// native tree (parsed is nil then). Cached
	// like a parse; every reader of the file fails with it.
	internalErr error
	mtime       time.Time
	size        int64
}

// resolveCacheRoot returns the project root for the analysis disk cache.
// If projectRoot is provided, uses it directly. Otherwise falls back to
// walking up from cwd to find go.mod or gala.mod.
func resolveCacheRoot(projectRoot string) string {
	if projectRoot != "" {
		return projectRoot
	}
	cwd, _ := os.Getwd()
	return findProjectRoot(cwd)
}

// NewGalaAnalyzer creates a new transpiler.Analyzer implementation.
// projectRoot is the directory containing gala.mod — used for the analysis disk cache.
// Pass "" to auto-detect from the current working directory.
func NewGalaAnalyzer(p transpiler.GalaParser, searchPaths []string, projectRoot ...string) transpiler.Analyzer {
	root := ""
	if len(projectRoot) > 0 {
		root = projectRoot[0]
	}
	return &galaAnalyzer{
		parser:              p,
		searchPaths:         searchPaths,
		analyzedPkgs:        make(map[string]*transpiler.RichAST),
		analyzedPkgImports:  make(map[string][]string),
		checkedDirs:         make(map[string]bool),
		siblingTreeCache:    make(map[string]*siblingCacheEntry),
		parsedFileCache:     make(map[string]*parsedFileEntry),
		parsedFileCacheMu:   &sync.Mutex{},
		pkgResultCache:      make(map[string]*pkgResultCacheEntry),
		localGoNames:        make(map[string]map[string]bool),
		importedNames:       make(map[string]map[string]bool),
		packageLoadFailures: make(map[string]bool),
		paths:               newPathCache(),
		resolver:            module.NewResolver(searchPaths),
		cache:               newAnalysisCache(resolveCacheRoot(root)),
	}
}

// NewGalaAnalyzerWithPackageFiles creates an analyzer that uses explicit package file list
// for sibling discovery instead of directory scanning. This enables full cross-file type
// resolution for main/test packages where directory scanning is too broad.
// projectRoot is the directory containing gala.mod — used for the analysis disk cache.
// Pass "" to auto-detect from the current working directory.
func NewGalaAnalyzerWithPackageFiles(p transpiler.GalaParser, searchPaths []string, packageFiles []string, projectRoot ...string) transpiler.Analyzer {
	root := ""
	if len(projectRoot) > 0 {
		root = projectRoot[0]
	}
	return &galaAnalyzer{
		parser:              p,
		searchPaths:         searchPaths,
		packageFiles:        packageFiles,
		analyzedPkgs:        make(map[string]*transpiler.RichAST),
		analyzedPkgImports:  make(map[string][]string),
		checkedDirs:         make(map[string]bool),
		siblingTreeCache:    make(map[string]*siblingCacheEntry),
		parsedFileCache:     make(map[string]*parsedFileEntry),
		parsedFileCacheMu:   &sync.Mutex{},
		pkgResultCache:      make(map[string]*pkgResultCacheEntry),
		localGoNames:        make(map[string]map[string]bool),
		importedNames:       make(map[string]map[string]bool),
		packageLoadFailures: make(map[string]bool),
		paths:               newPathCache(),
		resolver:            module.NewResolver(searchPaths),
		cache:               newAnalysisCache(resolveCacheRoot(root)),
	}
}

// NewGalaAnalyzerForLSP creates an analyzer configured for LSP use, where the
// undefined-symbol check does not run (see skipUndefinedCheck).
func NewGalaAnalyzerForLSP(p transpiler.GalaParser, searchPaths []string, projectRoot ...string) transpiler.Analyzer {
	root := ""
	if len(projectRoot) > 0 {
		root = projectRoot[0]
	}
	return &galaAnalyzer{
		parser:              p,
		searchPaths:         searchPaths,
		analyzedPkgs:        make(map[string]*transpiler.RichAST),
		analyzedPkgImports:  make(map[string][]string),
		checkedDirs:         make(map[string]bool),
		siblingTreeCache:    make(map[string]*siblingCacheEntry),
		parsedFileCache:     make(map[string]*parsedFileEntry),
		parsedFileCacheMu:   &sync.Mutex{},
		pkgResultCache:      make(map[string]*pkgResultCacheEntry),
		localGoNames:        make(map[string]map[string]bool),
		importedNames:       make(map[string]map[string]bool),
		packageLoadFailures: make(map[string]bool),
		paths:               newPathCache(),
		resolver:            module.NewResolver(searchPaths),
		cache:               newAnalysisCache(resolveCacheRoot(root)),
		skipUndefinedCheck:  true,
		keepOwnErrors:       true,
	}
}

// BatchAnalyzer allows transpiling multiple files in a single process, sharing
// the analyzed package cache across files. This avoids redundant re-analysis of
// imports like std, collection_immutable, etc.
type BatchAnalyzer struct {
	inner *galaAnalyzer
}

// NewBatchAnalyzer creates an analyzer optimized for batch transpilation.
// Call SetPackageFiles before each Analyze to configure siblings for that file.
// projectRoot is the directory containing gala.mod — used for the analysis disk cache.
// Pass "" to auto-detect from the current working directory.
func NewBatchAnalyzer(p transpiler.GalaParser, searchPaths []string, projectRoot ...string) *BatchAnalyzer {
	root := ""
	if len(projectRoot) > 0 {
		root = projectRoot[0]
	}
	return &BatchAnalyzer{
		inner: &galaAnalyzer{
			parser:              p,
			searchPaths:         searchPaths,
			analyzedPkgs:        make(map[string]*transpiler.RichAST),
			analyzedPkgImports:  make(map[string][]string),
			checkedDirs:         make(map[string]bool),
			siblingTreeCache:    make(map[string]*siblingCacheEntry),
			parsedFileCache:     make(map[string]*parsedFileEntry),
			parsedFileCacheMu:   &sync.Mutex{},
			pkgResultCache:      make(map[string]*pkgResultCacheEntry),
			localGoNames:        make(map[string]map[string]bool),
			importedNames:       make(map[string]map[string]bool),
			packageLoadFailures: make(map[string]bool),
			paths:               newPathCache(),
			resolver:            module.NewResolver(searchPaths),
			cache:               newAnalysisCache(resolveCacheRoot(root)),
		},
	}
}

// SetPackageFiles configures the sibling files for the next Analyze call.
// Also resets checkedDirs so directory-based sibling discovery works fresh per file.
func (b *BatchAnalyzer) SetPackageFiles(files []string) {
	b.inner.packageFiles = files
	b.inner.checkedDirs = make(map[string]bool)
}

// SetGoSrcDirs wires module-aware Go source directories into the inner
// analyzer (see galaAnalyzer.goSrcDirs). Idempotent and invariant for a build,
// so callers set it once after construction.
func (b *BatchAnalyzer) SetGoSrcDirs(dirs map[string]string) {
	b.inner.SetGoSrcDirs(dirs)
}

// SetRequiredModules records the paths of every module the build requires
// (see galaAnalyzer.requiredModules). Invariant for a build, like
// SetGoSrcDirs.
func (b *BatchAnalyzer) SetRequiredModules(paths []string) {
	b.inner.requiredModules = paths
}

var _ transpiler.Analyzer = (*BatchAnalyzer)(nil)

// AnalyzeParsed delegates to the inner analyzer, sharing the package cache.
func (b *BatchAnalyzer) AnalyzeParsed(parsed *galaparser.Parsed, filePath string) (*transpiler.RichAST, error) {
	return b.inner.AnalyzeParsed(parsed, filePath)
}

// SetGoSrcDirs wires module-aware Go source directories into the analyzer
// (see galaAnalyzer.goSrcDirs). Used by the single-file/LSP analyzers that
// are not BatchAnalyzers.
func (a *galaAnalyzer) SetGoSrcDirs(dirs map[string]string) {
	// A reached Go package may resolve differently through other sources.
	// A persistent worker wires the same ones request after request.
	if a.reachedInfos != nil && !maps.Equal(a.goSrcDirs, dirs) {
		a.reachedInfos.setGoSrcDirs(dirs)
	}
	a.goSrcDirs = dirs
}

// SetPackageFiles sets the sibling files that form one package with the file
// being analyzed, as NewGalaAnalyzerWithPackageFiles does. The LSP uses it for
// multi-file `main` packages, which directory discovery skips.
func (a *galaAnalyzer) SetPackageFiles(files []string) {
	a.packageFiles = files
}

// ParsedFiles is a parsed-file cache that analyzers built one after another
// share: each file's parse and its native tree, keyed by path and
// dropped when the file's mtime or size changes, as an analyzer's own cache
// is (see parseFileEntry). The language server builds an analyzer per
// keystroke; sharing one ParsedFiles keeps it from parsing
// every sibling and imported file again each time. The entries are read, not
// written, after they are cached, so analyses running at once share them.
type ParsedFiles struct {
	mu    sync.Mutex
	files map[string]*parsedFileEntry
}

// NewParsedFiles returns an empty ParsedFiles.
func NewParsedFiles() *ParsedFiles {
	return &ParsedFiles{files: make(map[string]*parsedFileEntry)}
}

// SetParsedFiles makes the analyzer cache its parsed files in files, shared
// with the other analyzers given it, instead of a cache of its own. A nil
// files leaves the analyzer's own cache.
func (a *galaAnalyzer) SetParsedFiles(files *ParsedFiles) {
	if files == nil {
		return
	}
	a.parsedFileCache, a.parsedFileCacheMu = files.files, &files.mu
}

// analyzeGoImport returns the type info of the Go package at path.
// go/importer "source" mode resolves Go stdlib (always on GOROOT/src) but
// cannot find a versioned third-party module in the module cache or Bazel's
// external tree, so it returns nothing for e.g. github.com/google/uuid. When
// that happens and the package's real .go source directory has been wired in
// (CLI builder from gala.mod+GOMODCACHE, or the worker's --go-src flag under
// Bazel), it is parsed directly — the same path that already resolves
// hand-written local .go files, yielding concrete types instead of falling
// back to `any`.
//
// It also returns the exported names the package declares (scopeExports),
// which its type info cannot tell (see RichAST.GoDotImportExports).
func (a *galaAnalyzer) analyzeGoImport(path string) (*transpiler.GoTypeInfo, []string) {
	return analyzeGoImportIn(a.goSrcDirs, path)
}

// analyzeGoImportIn is analyzeGoImport with the wired goSrcDirs table.
func analyzeGoImportIn(goSrcDirs map[string]string, path string) (*transpiler.GoTypeInfo, []string) {
	goInfo, exports := analyzeGoPackage(path)
	if !goTypeInfoNonEmpty(goInfo) {
		if dir, ok := ResolveGoSrcDir(goSrcDirs, path); ok {
			// A package of constants only has exports but no info that counts.
			if src := analyzeGoFilesMemo(dir, path, "", goSrcDirs); goTypeInfoNonEmpty(src.info) || len(src.exports) > 0 {
				goInfo, exports = src.info, src.exports
			}
		}
	}
	return goInfo, exports
}

// goSrcDirsFor is a.goSrcDirs with each GALA package that the .go files in
// dirPath import added, at the directory this analyzer resolves it to.
// Hand-written Go in a mixed package can name one (concurrent's
// `var Spawn = go_interop.Spawn`). Its type comes from that package's .go
// files, which the Go build reads through the replace the build writes for it.
// Without the entry, the type check cannot read the package and the
// declaration is left untyped (#1496). A package the table already resolves
// keeps its entry, one the Go toolchain lists is read from its export data as
// before, and a.goSrcDirs is returned unchanged when nothing is added.
func (a *galaAnalyzer) goSrcDirsFor(dirPath, pkgName string) map[string]string {
	if a.resolver == nil {
		return a.goSrcDirs
	}
	// The files the type check reads (analyzeGoFiles), and the imports it
	// lists, listed here in the same one batch: what the Go toolchain finds
	// (a package of the module being built, say) is read from export data
	// as before, and only the rest of the GALA packages from their
	// directories.
	_, imports := packageGoFiles(token.NewFileSet(), dirPath, pkgName, goparser.ImportsOnly|goparser.ParseComments)
	listed := listedImports(imports, a.goSrcDirs)
	prefetchGoPackages(listed)
	galaImports := slices.DeleteFunc(listed, func(path string) bool {
		return !a.isGalaImport(path) || goExportServes(path)
	})
	if len(galaImports) == 0 {
		return a.goSrcDirs
	}
	dirs := maps.Clone(a.goSrcDirs)
	if dirs == nil {
		dirs = make(map[string]string)
	}
	for _, path := range galaImports {
		if dir := galaPackageDirIn(a.resolver, path); dir != "" {
			dirs[path] = dir
		}
	}
	return dirs
}

// galaPackageDirIn is the directory resolver resolves path, a package of a
// GALA module (the one being built or one it requires), to; "" for any other
// package or one it does not resolve.
func galaPackageDirIn(resolver *module.Resolver, path string) string {
	if resolver == nil || !strings.HasPrefix(path, inRepoGalaImportPrefix) && !resolver.IsGalaPackage(path) {
		return ""
	}
	dir, err := resolver.ResolvePackagePath(strings.TrimPrefix(path, inRepoGalaImportPrefix))
	if err != nil {
		return ""
	}
	return dir
}

// ResolveGoSrcDir maps a Go import path to its on-disk .go source directory
// using the given module-path -> directory table. It first tries an exact
// match, then the longest registered import-path prefix (a module path),
// appending the remaining package subpath. Returns ("", false) when nothing is
// wired or no prefix matches. Exported so the LSP can resolve third-party Go
// source directories for go-to-definition using the same table the analyzer
// uses for type inference.
func ResolveGoSrcDir(goSrcDirs map[string]string, importPath string) (string, bool) {
	if len(goSrcDirs) == 0 {
		return "", false
	}
	if dir, ok := goSrcDirs[importPath]; ok {
		return dir, true
	}
	bestKey := ""
	for k := range goSrcDirs {
		if len(k) > len(bestKey) && strings.HasPrefix(importPath, k+"/") {
			bestKey = k
		}
	}
	if bestKey == "" {
		return "", false
	}
	rel := strings.TrimPrefix(importPath, bestKey+"/")
	return filepath.Join(goSrcDirs[bestKey], filepath.FromSlash(rel)), true
}

// AnalyzeParsed analyzes parsed's native tree with its doc comments (see
// analyze). A parse with syntax errors, which an editor analyzes mid-edit, is
// analyzed on the native tree of its error-recovered tree
// (Parsed.RecoveredNative).
func (a *galaAnalyzer) AnalyzeParsed(parsed *galaparser.Parsed, filePath string) (*transpiler.RichAST, error) {
	return a.analyze(parsed.Docs, parsed.RecoveredNative(), filePath)
}

// analyze collects the metadata of the file at filePath for RichAST.
//
// docs carries the file's doc comments keyed by the line and column where the
// declaration they document starts (parser.DocKey). It may be nil —
// callers that do not care about documentation pass nothing, and every
// attachment site degrades to an empty Doc rather than failing.
//
// handle is the file's native-tree handle, which every read of the file
// takes (collect_native.go, file_checks_native.go), as the reads of its
// siblings and of the files of the packages it imports take theirs
// (siblings_native.go); nothing keeps it. A file without a native tree is an
// internal error.
//
// A sibling file of the package that does not parse is left out of the
// analysis, so a name it declares is undefined here. Its syntax errors are
// therefore what an analysis failure reports, in place of the cascade they
// cause; on success they ride on the result (RichAST.SiblingSyntaxErrors) for
// the phases after analysis to do the same.
func (a *galaAnalyzer) analyze(docs galaparser.Docs, handle *galaparser.Native, filePath string) (*transpiler.RichAST, error) {
	nf, err := nativeFileOf(handle)
	if err != nil {
		return nil, &InternalError{File: filePath, Err: err}
	}
	return a.analyzeFile(docs, handle, nf, filePath)
}

// analyzeFile is analyze of the file whose native tree is nf.
func (a *galaAnalyzer) analyzeFile(docs galaparser.Docs, handle *galaparser.Native, nf nativeFile, filePath string) (result *transpiler.RichAST, err error) {
	a.analyzeDepth++
	isTopLevel := a.analyzeDepth == 1
	defer func() { a.analyzeDepth-- }()

	var siblingSyntaxErrs []error
	defer func() {
		// An internal error is not a cascade of a sibling's syntax error.
		if len(siblingSyntaxErrs) == 0 || asInternal(err) != nil {
			return
		}
		sibErr := siblingSyntaxErrs[0]
		if len(siblingSyntaxErrs) > 1 {
			sibErr = &galaerr.MultiError{Errors: siblingSyntaxErrs}
		}
		if err != nil {
			result, err = nil, sibErr
		} else {
			result.SiblingSyntaxErrors = sibErr
		}
	}()
	// An imported package with a file left out of its metadata is likewise
	// what a failure reports, in place of the cascade the missing
	// declarations cause here (see RichAST.ReportDependencyErrors).
	var richAST *transpiler.RichAST
	defer func() {
		if asInternal(err) == nil && !(isTopLevel && a.keepOwnErrors) {
			err = richAST.ReportDependencyErrors(err)
		}
	}()
	// An internal error met loading an imported package, however the load's
	// caller took the failure, fails the analysis of the file.
	if isTopLevel {
		a.internalErr = nil
		defer func() {
			if a.internalErr != nil {
				result, err = nil, a.internalErr
				a.internalErr = nil
			}
		}()
	}

	var analyzeStart time.Time
	if profiler.Enabled && isTopLevel {
		analyzeStart = time.Now()
	}
	logPhase := func(label string, start time.Time) {
		if profiler.Enabled && isTopLevel {
			fmt.Fprintf(os.Stderr, "  [analyze] %-35s %s\n", label, time.Since(start).Round(time.Millisecond))
		}
	}
	_ = analyzeStart
	_ = logPhase

	root := nf.root.GalaNodeRef

	// GALA-E0055: a name spelled like a Go keyword cannot reach the generated
	// Go. Checked first, so no later check reports a symptom of the same name.
	if isTopLevel {
		if err := checkGoKeywordNamesNative(root); err != nil {
			return nil, err
		}
		// GALA-E0058: generated codec metadata is not part of GALA's surface.
		if err := transformer.CheckGeneratedCodecNamesNative(root); err != nil {
			return nil, err
		}
		// GALA-E0097: the _gala_ prefix is the transpiler's.
		if err := transformer.CheckReservedPrefixNative(root); err != nil {
			return nil, err
		}
		// GALA-E0106: a type named like a Go predeclared type.
		if err := checkPredeclaredTypeNamesNative(root); err != nil {
			return nil, err
		}
	}

	clause := packageClauseNative(root, docs)
	pkgName := clause.name
	absFilePath, _ := filepath.Abs(filePath)

	phaseStart := time.Now()
	var siblings []pkgFile
	if len(a.packageFiles) > 0 {
		// Explicit package files: parse each one (with cache), validate
		// package name, add to siblings. The cache is content-addressed by
		// (path, mtime, size) and survives across SetPackageFiles calls so
		// a 37-file package amortizes sibling parsing across the batch.
		//
		// Parses run concurrently: the cold-path bottleneck on Bazel
		// batch transpiles is parsing this set sequentially when the
		// parsedFileCache is empty (first request in a worker session).
		// parseFilesConcurrent dispatches at most GOMAXPROCS goroutines
		// and routes each through parseFileEntry, so a sibling already
		// parsed by a previous SetPackageFiles call is not re-parsed.
		toParse := make([]string, 0, len(a.packageFiles))
		for _, pf := range a.packageFiles {
			if a.paths.sameFile(pf, filePath) {
				continue // skip self (resolves symlinks for Bazel on Linux)
			}
			toParse = append(toParse, pf)
		}
		entries, parseErrs := a.parseFilesConcurrent(toParse)
		for i, entry := range entries {
			if perr := parseErrs[i]; perr != nil {
				if ie := asInternal(perr); ie != nil {
					return nil, ie
				}
				siblingSyntaxErrs = append(siblingSyntaxErrs, perr)
				continue
			}
			if entry == nil {
				continue
			}
			pf := toParse[i]
			if entry.pkgName != pkgName {
				return nil, galaerr.NewCodedSemanticError(
					galaerr.CodeDuplicatePackageName,
					entry.pkgPos.Line, entry.pkgPos.Column,
					fmt.Sprintf("package file %s declares package %q but sibling files declare %q", pf, entry.pkgName, pkgName),
					"use the same package name across all sibling .gala files, or move the file to a different directory",
				)
			}
			siblings = append(siblings, pkgFile{pf, entry})
		}
	} else if filePath != "" && pkgName != "main" && pkgName != "test" {
		// Directory-discovered siblings (only for library packages, not main/test).
		// For main/test packages, directory-discovered siblings are independent programs
		// that happen to share a directory (e.g., examples/). Scanning their imports
		// would pollute the current file's type resolution with unrelated packages.
		dirPath := filepath.Dir(filePath)
		canonDir := a.paths.canonical(dirPath)

		// P1 (perf): try the in-memory sibling AST cache first. Reuses parsed
		// trees across Analyze() calls within the same process, so a 5-file
		// package does not re-read and re-parse its siblings 5 times.
		//
		// Cache validity: re-stat the directory and compare the .gala-file
		// count against the entry's recorded dirSize. If the listing has
		// changed shape, drop the entry and fall through to a fresh scan.
		// This is cheap (one ReadDir + count) and catches the common case
		// where a file was added or removed since the cache was populated.
		cached, hit, syntaxErrs, err := a.lookupSiblingCache(canonDir, dirPath, filePath, pkgName)
		if err != nil {
			return nil, err
		}
		if hit || a.checkedDirs[canonDir] { // else the scan below collects them
			siblingSyntaxErrs = append(siblingSyntaxErrs, syntaxErrs...)
		}
		if hit {
			siblings = append(siblings, cached...)
		} else if !a.checkedDirs[canonDir] {
			// Cache miss — scan the directory, parse each .gala file, and
			// cache the full set (unfiltered by current file). The per-call
			// checkedDirs guard prevents repeat scans within a single
			// Analyze() invocation; the per-analyzer siblingTreeCache
			// carries the result across subsequent calls.
			a.checkedDirs[canonDir] = true
			files, err := ioutil.ReadDir(dirPath)
			if err == nil {
				// Collect all candidate paths first so the parses can run
				// concurrently. The previous shape parsed siblings one at
				// a time; for a 5-file package like collection_immutable
				// that single loop dominated the cold-path analyze phase
				// (2.4 s / 4.6 s wall on Windows; the equivalent share on
				// CI is the largest contributor to the per-package
				// transpile time the perf-real-build workflow polices).
				var candidatePaths []string
				galaFileCount := 0
				for _, f := range files {
					if f.IsDir() || filepath.Ext(f.Name()) != ".gala" {
						continue
					}
					galaFileCount++
					candidatePaths = append(candidatePaths, filepath.Join(dirPath, f.Name()))
				}
				// parseFilesConcurrent populates parsedFileCache through
				// parseFileEntry, so a sibling already parsed by a prior
				// Analyze on the same BatchAnalyzer is not re-parsed. Its
				// doc comment explains why the concurrent parses are safe.
				entries, parseErrs := a.parseFilesConcurrent(candidatePaths)
				var dirFiles []pkgFile
				var failedPaths []string
				for i, entry := range entries {
					if perr := parseErrs[i]; perr != nil {
						// Only a sibling the analysis reads fails it.
						if ie := asInternal(perr); ie != nil && a.seesSibling(candidatePaths[i], filePath) {
							return nil, ie
						}
						failedPaths = append(failedPaths, candidatePaths[i])
						if a.seesSibling(candidatePaths[i], filePath) {
							siblingSyntaxErrs = append(siblingSyntaxErrs, perr)
						}
						continue
					}
					if entry == nil {
						continue
					}
					dirFiles = append(dirFiles, pkgFile{candidatePaths[i], entry})
				}
				// Store the full (unfiltered) set so future calls on the
				// same directory can reuse it without re-parsing.
				a.siblingTreeCache[canonDir] = &siblingCacheEntry{
					files:   dirFiles,
					failed:  failedPaths,
					dirSize: galaFileCount,
				}
				// Apply per-call filters to the freshly-scanned set.
				filtered, err := a.filterSiblingsForCurrentFile(dirFiles, filePath, pkgName, dirPath)
				if err != nil {
					return nil, err
				}
				siblings = append(siblings, filtered...)
			}
		}
	}

	logPhase("sibling-discovery ("+fmt.Sprintf("%d files", len(siblings))+")", phaseStart)

	richAST = &transpiler.RichAST{
		PackageName:      pkgName,
		PackageDoc:       clause.doc,
		Types:            make(map[string]*transpiler.TypeMetadata),
		Functions:        make(map[string]*transpiler.FunctionMetadata),
		Packages:         make(map[string]string),
		CompanionObjects: make(map[string]*transpiler.CompanionObjectMetadata),
		// Read on demand: only a pointer method called on a value Go
		// cannot address needs to know whether it writes its receiver.
		GoReadOnlyMethods: GoReadOnlyMethods,
	}

	// 0. Populate base metadata if provided (deprecated, for backward compatibility)
	if a.baseMetadata != nil {
		richAST.Merge(a.baseMetadata)
	}

	phaseStart = time.Now()
	// mergeVisited tracks which analyzedPkgs entries we've already merged
	// into richAST during this Analyze call, so each closure walk skips
	// shared-dependency subtrees (e.g., std appearing inside every import)
	// that the previous walk already brought in. This is a pure perf knob —
	// RichAST.Merge is idempotent (the COW guard at transpiler.go:124 makes
	// repeat merges no-ops for already-present types), so missing this
	// dedupe wastes cycles but never produces wrong results.
	mergeVisited := make(map[string]bool)

	// 0.25 Load std package metadata as an implicit import.
	//
	// Skipped entirely when the file being analyzed IS part of std. Merging a
	// prebuilt copy of std into the RichAST of a std file puts every declaration
	// in that file into the AST before the file's own walk reaches it, so each
	// one meets itself and is reported as a redefinition of itself. std's own
	// types resolve from the file and its siblings, the same way every other
	// package's do — it needs no prebuilt copy of itself.
	if pkgName == registry.StdPackageName {
		// nothing to import: this file is std
	} else if cachedStd, ok := a.analyzedPkgs[registry.StdImportPath]; ok && cachedStd != nil {
		// Use cached std metadata — walk its closure to materialize transitive
		// types (analyzedPkgs entries are own-only projections; see
		// projectOwnRichAST + mergeAnalyzedClosureAt for rationale).
		a.mergeAnalyzedClosureAt(richAST, registry.StdImportPath, mergeVisited)
		richAST.Packages[registry.StdImportPath] = registry.StdPackageName
	} else if _, inProgress := a.analyzedPkgs[registry.StdImportPath]; !inProgress {
		// First time analyzing std - set placeholder to prevent infinite recursion
		a.analyzedPkgs[registry.StdImportPath] = nil
		stdAST, err := a.analyzePackage(registry.StdPackageName, registry.StdImportPath)
		if err == nil {
			a.storeAnalyzedPkg(registry.StdImportPath, stdAST)
			a.mergeAnalyzedClosureAt(richAST, registry.StdImportPath, mergeVisited)
			richAST.Packages[registry.StdImportPath] = registry.StdPackageName
		}
	}

	logPhase("load-std", phaseStart)
	phaseStart = time.Now()

	// 0.5 Scan imports
	//
	// importerPath is this file's own package import path. It is computed once
	// for the whole scan and is "" whenever the module is unknown or the file
	// sits outside its root (a cached dependency being analyzed recursively,
	// an editor buffer with no gala.mod) — which makes every internal-package
	// check below fail open. See module.AllowsInternalImport.
	importerPath := a.resolver.PackageImportPath(filePath)

	// Reject a package imported twice, or a path no package can have, before
	// resolving anything, so either is reported against the source rather than
	// escaping into the generated Go.
	fileImports := scanFileImportsNative(root)
	if err := checkDuplicateImports(fileImports); err != nil {
		return nil, err
	}
	if err := checkImportPathsWellFormed(fileImports); err != nil {
		return nil, err
	}

	for _, imp := range fileImports {
		path := imp.Path

		if err := a.checkInternalImport(importerPath, imp, filePath); err != nil {
			return nil, err
		}

		// Check if this is a GALA package (internal or external)
		isInternalGala := strings.HasPrefix(path, "martianoff/gala/")
		isExternalGala := a.resolver.IsGalaPackage(path)

		if isInternalGala || isExternalGala {
			// Determine how to resolve the package
			var relPath string
			if isInternalGala {
				relPath = strings.TrimPrefix(path, "martianoff/gala/")
			} else {
				relPath = path // External packages use full path
			}

			// Check if the GALA import path differs from the actual Go module path
			// (e.g., "martianoff/gala-server" vs "github.com/martianoff/gala-server")
			if goPath := a.resolver.ResolveGoImportPath(path); goPath != "" {
				if richAST.ImportPathMap == nil {
					richAST.ImportPathMap = make(map[string]string)
				}
				richAST.ImportPathMap[path] = goPath
			}

			if cached, ok := a.analyzedPkgs[path]; ok && cached != nil {
				// Use cached metadata — walk closure to materialize transitive types.
				if name := a.mergeAnalyzedClosureAt(richAST, path, mergeVisited); name != "" && name != "main" && name != "test" {
					richAST.Packages[path] = name
				}
			} else if _, inProgress := a.analyzedPkgs[path]; !inProgress {
				// First time analyzing this package - set placeholder to prevent infinite recursion
				a.analyzedPkgs[path] = nil

				importedAST, err := a.analyzePackage(relPath, path)
				if err != nil {
					line := imp.At.Line
					warnMsg := fmt.Sprintf("failed to analyze package %s (imported at line %d): %v", relPath, line, err)
					fmt.Fprintf(os.Stderr, "Warning: %s\n", warnMsg)
					richAST.AnalysisWarnings = append(richAST.AnalysisWarnings, warnMsg)
				}
				if err == nil {
					a.storeAnalyzedPkg(path, importedAST)
					// Store package name from the imported package
					if name := a.mergeAnalyzedClosureAt(richAST, path, mergeVisited); name != "" && name != "main" && name != "test" {
						richAST.Packages[path] = name
					} else {
						// Fallback if PackageName is not set properly
						for _, typeMeta := range importedAST.Types {
							if typeMeta.Package != "" && typeMeta.Package != "main" && typeMeta.Package != "test" && !registry.Global.IsPreludePackage(typeMeta.Package) {
								richAST.Packages[path] = typeMeta.Package
								break
							}
						}
					}
				}
			}
		}
	}

	richAST.ApplyPackageKeys()
	logPhase("scan-gala-imports", phaseStart)
	phaseStart = time.Now()

	// 0.6 Analyze Go packages for type information.
	// For non-GALA imports (Go stdlib and third-party Go packages), use go/importer
	// to extract function signatures, type definitions, and type aliases.
	// GALA imports were handled above. The importer resolves the Go ones in
	// one batch first where it can.
	var goImports []string
	goDotImports := make(map[string]bool)
	for _, imp := range fileImports {
		if !a.isGalaImport(imp.Path) {
			if err := a.checkGoModuleRequired(imp, filePath); err != nil {
				return nil, err
			}
			goImports = append(goImports, imp.Path)
			if imp.IsDot {
				goDotImports[imp.Path] = true
			}
		}
	}
	prefetchGoPackages(goImports)
	for _, path := range goImports {
		goInfo, exports := a.analyzeGoImport(path)
		if goTypeInfoNonEmpty(goInfo) {
			if richAST.GoTypeInfo == nil {
				richAST.GoTypeInfo = transpiler.NewGoTypeInfo()
			}
			richAST.GoTypeInfo.Merge(goInfo)
			// The package's real name, which its path does not settle
			// (math/rand/v2 is rand, k8s.io/api/core/v1 is v1).
			if name := goPackageName(goInfo, path); name != "" {
				if richAST.GoImportNames == nil {
					richAST.GoImportNames = make(map[string]string)
				}
				richAST.GoImportNames[path] = name
			}
		}
		// Recorded even when nothing is known of it, so the dot import
		// counts as Go's and not as a GALA package's of its name.
		if goDotImports[path] {
			if richAST.GoDotImportExports == nil {
				richAST.GoDotImportExports = make(map[string][]string)
			}
			richAST.GoDotImportExports[path] = exports
		}
	}

	// 0.61 The Go packages the imported packages' defaults name through their
	// own imports, for lowering those defaults here.
	a.loadDefaultScopeGoTypes(fileImports, richAST)

	// 0.62 This file's import table (see fileQualifiers), now that its GALA and
	// Go imports are loaded, and the import aliases it records (e.g.,
	// import im "path/to/pkg" → im → actual package name).
	fileQuals := a.qualifiersFor(fileImports, richAST)
	recordImportAliases(richAST, fileQuals)

	logPhase("analyze-go-packages", phaseStart)
	phaseStart = time.Now()

	// 0.65 Scan hand-written .go files in the main file's directory.
	// When a GALA library coexists with hand-written Go in the same package
	// (e.g., `event.go` declaring `Event` and `Make() []Event` next to a
	// `pipe.gala` that consumes them), the Go-declared functions and types
	// are not reachable through any import path — they're in the local
	// package. Without this scan, calls like `Make()` from GALA resolve to
	// `NilType` and downstream type inference (e.g., `ArrayFromSlice(Make())`
	// resolving its `T` from `[]Event`) silently fails, leaving lambda
	// parameter types as the un-substituted type-parameter name.
	//
	// `package main` is no exception: a program's hand-written .go files are
	// as much a part of it as a library's. Only the files of this package are
	// read (see AnalyzeOwnGoFiles), so .go files of another package in the
	// directory, a `//go:build ignore` generator, or the output of an earlier
	// `gala transpile -o main.go` contribute nothing.
	var ownGo goFilesResult
	if filePath != "" && pkgName != "" {
		dirPath := filepath.Dir(filePath)
		// The types declared here record this package's own import path; the
		// transformer emits a type carrying it unqualified rather than as an
		// import of the package into itself.
		ownImportPath := a.pkgImportPath
		if ownImportPath == "" {
			ownImportPath = a.resolver.PackageImportPath(filePath)
		}
		richAST.OwnImportPath = goFilesImportPath(dirPath, ownImportPath)
		richAST.OwnGoModImportPath = goModImportPath(dirPath)
		ownGo = analyzeGoFilesMemo(dirPath, richAST.OwnImportPath, pkgName, a.goSrcDirsFor(dirPath, pkgName))
		goInfo, ownTypes, goImports := ownGo.info, ownGo.ownTypes, ownGo.imports
		if !goInfo.IsEmpty() {
			if richAST.GoTypeInfo == nil {
				richAST.GoTypeInfo = transpiler.NewGoTypeInfo()
			}
			richAST.GoTypeInfo.Merge(goInfo)
			richAST.OwnGoTypes = ownTypes
		}
		for _, path := range goImports {
			if path != richAST.OwnImportPath {
				a.loadGalaMetadata(path, richAST)
			}
		}
		// GALA-E0107: hand-written Go cannot reach a declaration named like
		// a Go builtin, which the transpiler renames.
		if isTopLevel {
			if err := checkBuiltinNamesReachedFromGo(root, ownGo.builtinRefs); err != nil {
				return nil, err
			}
		}
	}

	logPhase("analyze-local-go-files", phaseStart)
	phaseStart = time.Now()

	// 0.75 Also scan sibling imports to ensure all GALA packages used by siblings
	// are loaded into richAST.Types. Without this, resolveTypeWithParams for sibling
	// struct fields can't find types from packages that only siblings import.
	siblingImports := make([][]fileImport, len(siblings))
	richAST.PackageEmbedVals = embedValsNative(root, nil)
	for i, sib := range siblings {
		richAST.PackageEmbedVals = embedValsNative(sib.nf.root.GalaNodeRef, richAST.PackageEmbedVals)
		siblingImports[i] = scanFileImportsNative(sib.nf.root.GalaNodeRef)
		a.loadGalaImports(siblingImports[i], richAST, mergeVisited)
	}
	for name, typeName := range richAST.PackageEmbedVals {
		if token.IsExported(name) {
			setEntry(&richAST.EmbedExports, name, typeName)
		}
	}
	if len(richAST.PackageKeys) > 0 {
		// A sibling's import may have keyed a package merged above (see
		// keySharedNames): read this file's import table against it again.
		richAST.ApplyPackageKeys()
		fileQuals = a.qualifiersFor(fileImports, richAST)
		recordImportAliases(richAST, fileQuals)
	}

	logPhase("scan-sibling-imports", phaseStart)
	phaseStart = time.Now()

	// Every sibling's import table (see fileQualifiers).
	siblingQuals := make([]fileQualifiers, len(siblings))
	for i, imports := range siblingImports {
		siblingQuals[i] = a.qualifiersFor(imports, richAST)
	}
	packageQuals := append([]fileQualifiers{fileQuals}, siblingQuals...)
	richAST.PackageImportPaths = make(map[string]bool)
	for _, q := range packageQuals {
		q.galaImportPaths(richAST.PackageImportPaths)
	}

	// Build set of dot-imported package names for type resolution.
	// Collect from main file AND all sibling files so that when resolving types in
	// sibling struct fields, we correctly qualify types from their dot imports too.
	dotImportPkgs := make(map[string]bool)
	// Every GALA dot import of the package: package name -> paths.
	packageDotImports := make(map[string][]string)
	// Every Go dot import of the package, by import path, with the exported
	// names it declares, for GALA-E0066 below: a Go package carries no GALA
	// metadata, and its name may be a GALA package's too. Only a top-level
	// file runs that check.
	packageGoDots := make(map[string]goDotImport)
	for _, q := range packageQuals {
		for _, b := range q.dots {
			if !b.IsGala {
				if _, seen := packageGoDots[b.Path]; isTopLevel && !seen {
					packageGoDots[b.Path] = a.goDotImportOf(b)
				}
				continue
			}
			if b.PkgName == "" {
				continue
			}
			packageDotImports[b.PkgName] = append(packageDotImports[b.PkgName], b.Path)
			dotImportPkgs[b.PkgName] = true
		}
	}
	// std is always implicitly dot-imported
	dotImportPkgs[registry.StdPackageName] = true

	// Build the THIS-FILE explicit-import package set (path → pkgName).
	// Used by the unresolved-cross-package validation pass after analysis:
	// a name like `Array` that resolves to `collection_immutable.Array` is
	// only accepted if *this file* explicitly imported
	// `martianoff/gala/collection_immutable` (dot or named). Sibling
	// imports do NOT propagate — that's the GALA-E0025 contract.
	importPkgsForFile := func(q fileQualifiers) map[string]bool {
		set := make(map[string]bool)
		set[registry.StdPackageName] = true // std prelude
		set[pkgName] = true                 // self
		q.galaPackageNames(set)
		return set
	}
	explicitImportPkgs := importPkgsForFile(fileQuals)

	// Per-file import sets, keyed by canonical path, for the current file and
	// every sibling. A method whose receiver type is declared in a sibling
	// file may reference types visible in THAT file, not just its own — so
	// the E0025 check for a method's signature accepts the union of the
	// method's-file and the receiver-type's-file imports (see
	// validateExplicitImports). Free functions, fields and variants remain
	// strictly per-file.
	fileImportSets := make(map[string]map[string]bool)
	fileImportSets[a.paths.canonical(filePath)] = explicitImportPkgs
	// The GALA packages each file dot-imports. GALA-E0023's version of the
	// receiver-file allowance needs these alone: a bare name can come from
	// the receiver file's dot imports, never from its named imports. A Go dot
	// import gives no such allowance: Go scopes it to its own file.
	dotPkgsForFile := func(q fileQualifiers) map[string]bool {
		set := make(map[string]bool)
		for _, b := range q.dots {
			if b.IsGala && b.PkgName != "" {
				set[b.PkgName] = true
			}
		}
		return set
	}
	// The same dot imports by import path: a package's metadata may end up
	// filed under its PackageKey rather than its name, and only the path
	// finds that key (see receiverDotImports).
	dotPathsForFile := func(q fileQualifiers) []string {
		var out []string
		for _, b := range q.dots {
			if b.IsGala && b.PkgName != "" {
				out = append(out, b.Path)
			}
		}
		return out
	}
	fileDotImportSets := map[string]map[string]bool{a.paths.canonical(filePath): dotPkgsForFile(fileQuals)}
	fileDotImportPaths := map[string][]string{a.paths.canonical(filePath): dotPathsForFile(fileQuals)}
	for i, q := range siblingQuals {
		canon := a.paths.canonical(siblings[i].path)
		fileImportSets[canon] = importPkgsForFile(q)
		fileDotImportSets[canon] = dotPkgsForFile(q)
		fileDotImportPaths[canon] = dotPathsForFile(q)
	}

	// GALA-E0066: a package-level name a dot import also brings in.
	if isTopLevel {
		if err := dotImportCollisions(root, packageDotImports, packageGoDots, richAST); err != nil {
			return nil, err
		}
	}

	// Set currentRichAST and dot-import tracking so resolveTypeWithParams can check
	// already-known types (from dot-imported packages) before blindly qualifying with
	// the current package name. This prevents e.g. Array from collection_immutable
	// being misqualified as server.Array. currentQualifiers is the import table
	// of the file whose declarations are being resolved; sibling extraction
	// swaps in the sibling's own.
	a.currentRichAST = richAST
	a.currentDotImportPkgs = dotImportPkgs
	a.currentQualifiers = fileQuals
	// The file's own names first, then its siblings'. The result does not
	// depend on the order.
	own := ownNamesNative(root)
	for _, sib := range siblings {
		own.add(ownNamesNative(sib.nf.root.GalaNodeRef))
	}
	a.currentOwnTypes, a.currentOwnMethods = own.types, own.methods
	for name := range richAST.OwnGoTypes {
		// A .go file is not checked for the reserved std names, which keep
		// their std meaning in GALA source.
		if CheckStdConflict(name, pkgName) == nil {
			a.currentOwnTypes[name] = true
		}
	}
	defer func() {
		a.currentRichAST = nil
		a.currentDotImportPkgs = nil
		a.currentQualifiers = fileQualifiers{}
		a.currentOwnTypes = nil
		a.currentOwnMethods = nil
	}()

	// decls remembers which file of this package declared each method and each
	// top-level function, for the duration of this call. Section 2 below fills
	// it from the file being analyzed; the sibling-metadata pass (section 2.5)
	// adds the siblings and rejects any declaration that collides with one
	// already recorded from another file. Section 1 and the siblings queue the
	// shorthand fields whose type may name an alias of Immutable.
	decls := newPackageDecls(filePath)

	fd := &fileDecls{richAST: richAST, pkgName: pkgName, filePath: filePath, absFilePath: absFilePath, docs: docs, decls: decls}
	// checksUndefined says whether the undefined-symbol check (GALA-E0023,
	// below, after the collection) runs: only once every import loaded.
	// The LSP analyzer, which skips it, still runs its GALA-E0098 half: a
	// field default that reads a field is a mistake in a declaration, not a
	// name still being typed. A file with no field default costs it nothing.
	checksUndefined := isTopLevel && (!a.skipUndefinedCheck || fieldDefaultsMaySpellFieldsNative(root)) && a.fileImportsFullyLoaded(fileImports, richAST)

	// 1. Collect all types
	if err = a.collectFileTypesNative(nf, fd); err != nil {
		return nil, err
	}

	logPhase("collect-types", phaseStart)
	phaseStart = time.Now()

	// 1.5-2. Collect sealed and opaque types, methods and functions
	if err = a.collectFileFuncsNative(nf, fd); err != nil {
		return nil, err
	}

	logPhase("collect-methods-functions", phaseStart)
	phaseStart = time.Now()

	// 2.5 Extract sibling file metadata.
	// Both --package-files mode and directory scanning use full metadata extraction
	// (structs, sealed types, methods) to enable complete cross-file type resolution.
	// Directory scanning skips main/test packages since sibling files in those packages
	// may be unrelated programs sharing a directory (e.g., examples/).
	//
	// Explicit package files: full metadata extraction for ALL packages
	// including main/test. Directory-discovered siblings: the same; they are
	// already filtered to matching package name during discovery (lines
	// above), so it's safe to extract full struct field info without
	// pollution concerns.
	if len(a.packageFiles) > 0 || (pkgName != "main" && pkgName != "test") {
		for i, sib := range siblings {
			if err := a.extractSiblingFullMetadata(sib, siblingQuals[i], pkgName, richAST, decls); err != nil {
				return nil, err
			}
		}
	}

	logPhase("extract-sibling-metadata", phaseStart)
	phaseStart = time.Now()

	// A default declared in one file of the package and used in another is
	// lowered in the using file, against the declaring file's imports (see
	// transpiler.DefaultScope): record them, as for a dependency's defaults.
	// Only the import tables: unexported vals are in scope within the package,
	// so addFile's private-val bookkeeping does not apply. A sibling's Go
	// imports were not loaded here, so a Go package it dot-imports is loaded
	// for a default that names something of it.
	if filePath != "" && len(siblings) > 0 {
		scopes := newDefaultScopeRecorder(richAST.OwnImportPath)
		scopes.keepRecorded = true
		scopes.goDots = a.newGoDotLoader(richAST)
		scopes.quals[a.paths.canonical(filePath)] = fileQuals
		for i, q := range siblingQuals {
			scopes.quals[a.paths.canonical(siblings[i].path)] = q
		}
		scopes.record(richAST, a.paths.canonical)
	}

	// 2.6 The types that hand-written Go declares, before the receivers of
	// their methods are renamed to the type's own parameter names.
	markGoDeclaredTypes(richAST, ownGo.info, pkgName)
	decls.renameReceivers(richAST)

	// Resolved here, while this file's imports are in effect: a target such
	// as `Array[Millis]` needs them.
	ownAliases := a.fileTypeAliasesNative(nf, pkgName)
	addQualifiedTypeAliases(richAST, pkgName, ownAliases)

	underlying := a.declaredTypeUnderlying(ownAliases, pkgName, richAST)
	recordOpaqueBases(richAST, pkgName, underlying)
	decls.markStoredAsDeclared(aliasStep(ownAliases, pkgName, richAST))
	for _, check := range fd.pendingDefaultChecks {
		if err := validateDefaultParams(check, filePath, underlying); err != nil {
			return nil, err
		}
	}

	// 2.75 Collect embed declarations
	collectFileEmbedsNative(nf, richAST)

	// 2b. Record this file's package-level val/var declarations so cross-file
	// references unwrap their std.Immutable[T] wrapper correctly.
	a.extractPackageValsNative(nf, pkgName, richAST, docs, absFilePath)

	// 2c. A struct field and a method of one name, which Go cannot hold.
	if err := a.fieldNamedLikeMethodError(richAST, pkgName, filePath); err != nil {
		return nil, err
	}

	// 2d. Methods of the package's generic types that would instantiate
	// other generic types are functions (#872).
	markFanOutMethods(richAST, pkgName)

	// 2e. A method that hand-written Go declares too. After 2d, which decides
	// which methods stay methods. Files of main and test may be of unrelated
	// programs sharing a directory, unless the package's files are given.
	if len(a.packageFiles) > 0 || (pkgName != "main" && pkgName != "test") {
		if err := goMethodRedeclared(ownGo, richAST, decls, pkgName, filePath); err != nil {
			return nil, err
		}
	}

	// 3. Discover companion objects - types with Unapply methods that can be
	// used for pattern matching.
	a.discoverCompanionObjects(richAST)

	// 4. Optional metadata validation (enabled via GALA_VALIDATE_METADATA=1)
	if os.Getenv("GALA_VALIDATE_METADATA") == "1" {
		validationWarnings := ValidateRichAST(richAST)
		for _, w := range validationWarnings {
			fmt.Fprintln(os.Stderr, w.String())
		}
		if HasErrors(validationWarnings) {
			return nil, fmt.Errorf("metadata validation failed with %d error(s)", countErrors(validationWarnings))
		}
		// Append informational warnings to the RichAST for downstream consumers
		for _, w := range validationWarnings {
			richAST.AnalysisWarnings = append(richAST.AnalysisWarnings, w.String())
		}
	}

	// GALA-E0025: enforce explicit cross-package imports in this file.
	// We've finished collecting metadata for THIS file's own types and
	// functions (extractSiblingFullMetadata earlier did the siblings).
	// Now walk this file's entries and check that every NamedType /
	// GenericType referenced by a signature points to a package that
	// the file itself imported (or std, or this package's own name).
	// If not, that's the auto-import fallback we used to silently
	// take — fail loud so users get a clear "add the import" message.
	if isTopLevel {
		canonFile := a.paths.canonical(filePath)
		// Build the set of *known GALA package names* that appear as
		// values in richAST.Packages — those are the only packages we
		// validate against. Anything else is either a Go-side import
		// (validated separately by the Go compiler) or a typo we
		// can't usefully diagnose at this layer.
		knownGalaPkgs := make(map[string]bool, len(richAST.Packages))
		for _, name := range richAST.Packages {
			if name != "" {
				knownGalaPkgs[name] = true
			}
		}
		if errs := validateExplicitImports(a.paths, richAST, canonFile, explicitImportPkgs, knownGalaPkgs, fileImportSets, fileQuals); len(errs) > 0 {
			return nil, errs[0]
		}

		// GALA-E0023: every identifier used in value position must resolve to
		// something. Runs after all metadata for this file, its siblings and
		// its imports has been collected, so the scope-based walk sees the
		// complete symbol table. See undefined_symbol.go for the exact
		// coverage boundaries — notably that it checks existence only, never
		// type compatibility, and leaves import discipline to E0025 above.
		//
		// The check stands down when this file's own imports did not all
		// contribute their metadata: every symbol such an import exports is
		// invisible to the symbol table, and reporting those as undefined
		// would blame the author for a gap on the analyzer's side.
		if checksUndefined {
			errs, err := a.checkUndefinedSymbols(nf, fileImports, richAST, filePath, fileDotImportSets, a.skipUndefinedCheck)
			if err != nil {
				return nil, err
			}
			if len(errs) > 0 {
				return nil, errs[0]
			}
		}
	}

	logPhase("finalize", phaseStart)

	phaseStart = time.Now()
	richAST.ApplyPackageKeys()
	files := []valFile{{handle: handle, path: absFilePath}}
	for _, sib := range siblings {
		files = append(files, valFile{handle: sib.parsed.Native, path: sib.path})
	}
	a.inferPackageValTypes(richAST, files)
	logPhase("infer-package-val-types", phaseStart)
	if isTopLevel {
		richAST.ReceiverDotImports = a.receiverDotImports(methodReceiverTypesNative(nf), richAST, filePath, fileDotImportPaths)
		richAST.OwnBorrowSummaries = ownBorrowSummaries(richAST, absFilePath, nf, siblings)
	}
	if profiler.Enabled && isTopLevel {
		fmt.Fprintf(os.Stderr, "  [analyze] %-35s %s\n", "TOTAL", time.Since(analyzeStart).Round(time.Millisecond))
	}
	return richAST, nil
}

// valFile is a file of the package as inferPackageValTypes hands it to the
// transformer: its native-tree handle and its path.
type valFile struct {
	handle *galaparser.Native
	path   string
}

// inferPackageValTypes types the package-level bindings
// extractPackageValsNative left untyped — an initializer outside the shapes
// inferPackageValInitTypeNative reads, such as a generic call (`ArrayOf("a", "b")`) or a method chain — by
// the transformer's own inference over the file declaring them
// (transformer.InferPackageValTypes). The other files of the package see a
// binding only through this record, and importers through the package's
// metadata, so without it a lambda passed to one of its methods there has no
// parameter type to infer.
//
// files are the package's files, the analyzed one first. A binding can read
// another file's binding, so files are revisited while a pass still types
// something: each pass types at least one more binding or ends the loop.
func (a *galaAnalyzer) inferPackageValTypes(richAST *transpiler.RichAST, files []valFile) {
	untyped := func(path string) bool {
		for _, pv := range richAST.PackageVals {
			if pv.Type.IsNil() && a.paths.sameFile(pv.DefinedIn, path) {
				return true
			}
		}
		return false
	}
	for progress := true; progress; {
		progress = false
		for _, f := range files {
			if !untyped(f.path) {
				continue
			}
			// The transform may register metadata of its own (a local
			// type's, say) in Types; that belongs to its file's transform, not to
			// this package's record.
			view := *richAST
			view.Native = f.handle
			view.FilePath = f.path
			view.Types = maps.Clone(richAST.Types)
			for name, inferred := range transformer.InferPackageValTypes(&view) {
				if pv := richAST.PackageVals[name]; pv != nil && pv.Type.IsNil() {
					typed := *pv
					typed.Type = inferred.Type
					typed.Certain = inferred.Certain
					richAST.PackageVals[name] = &typed
					progress = true
				}
			}
		}
	}
}

// receiverDotImports builds RichAST.ReceiverDotImports: for each method of
// the file at filePath whose receiver type another file of the package
// declares, the GALA packages that file dot-imports, by the name their
// metadata is filed under (richAST.Packages after ApplyPackageKeys), sorted.
// receiverTypes is the base type of each method's receiver, in source order
// (methodReceiverTypesNative). Only a top-level analysis needs it: the field is
// per-file and never merged.
func (a *galaAnalyzer) receiverDotImports(receiverTypes iter.Seq[string], richAST *transpiler.RichAST, filePath string, fileDotImportPaths map[string][]string) map[string][]string {
	var out map[string][]string
	seen := make(map[string]bool)
	for recv := range receiverTypes {
		if recv == "" || seen[recv] {
			continue
		}
		seen[recv] = true
		var pkgs []string
		for _, path := range receiverFileImports(a.paths, richAST, recv, filePath, fileDotImportPaths) {
			if pkg := richAST.Packages[path]; pkg != "" {
				pkgs = append(pkgs, pkg)
			}
		}
		if len(pkgs) == 0 {
			continue
		}
		if out == nil {
			out = make(map[string][]string)
		}
		slices.Sort(pkgs)
		out[recv] = slices.Compact(pkgs)
	}
	return out
}

// validateExplicitImports walks the metadata for entries defined in
// `canonFile` and reports any NamedType reference whose Package isn't
// in `explicit`. The check covers function signatures (params + return
// types) and struct field types — every place where the analyzer
// previously fell back to "default to current package" qualification
// when a bare name didn't resolve. Mirrors Go's compile-time rule that
// every cross-package symbol needs an explicit import in the file
// using it. `quals` is this file's import table, for the hint.
func validateExplicitImports(paths *pathCache, richAST *transpiler.RichAST, canonFile string, explicit, knownGala map[string]bool, fileImportSets map[string]map[string]bool, quals fileQualifiers) []*galaerr.SemanticError {
	var errs []*galaerr.SemanticError
	// richAST spans the full transitive closure (~1000 types and
	// functions on a large project), and many entries share a DefinedIn,
	// so answers are memoized per raw path; paths caches the resolution
	// behind them across calls.
	matches := make(map[string]bool)
	isThisFile := func(p string) bool {
		if p == "" {
			return false
		}
		m, ok := matches[p]
		if !ok {
			m = paths.canonical(p) == canonFile
			matches[p] = m
		}
		return m
	}
	check := func(t transpiler.Type, pos transpiler.SourcePos, ctxName string) {
		walkTypeForUnresolvedPackages(t, explicit, knownGala, quals, &errs, pos, ctxName)
	}
	for fname, fm := range richAST.Functions {
		if fm == nil || !isThisFile(fm.DefinedIn) {
			continue
		}
		for _, pt := range fm.ParamTypes {
			check(pt, fm.Pos, fname)
		}
		if fm.ReturnType != nil {
			check(fm.ReturnType, fm.Pos, fname)
		}
	}
	for tname, tm := range richAST.Types {
		if tm == nil {
			continue
		}
		// A type's fields and sealed variants belong to the file that
		// declares the type — validate them only when that file is the
		// one being analyzed.
		if isThisFile(tm.DefinedIn) {
			for _, ft := range tm.Fields {
				check(ft, tm.Pos, tname)
			}
			// Sealed variants — each variant's field types
			for _, sv := range tm.SealedVariants {
				for _, ft := range sv.FieldTypes {
					check(ft, sv.Pos, tname+"."+sv.Name)
				}
			}
		}
		// Methods on this type are themselves "function-like" — verify
		// their signatures too. A method may be declared in a DIFFERENT
		// file than its receiver type. Its signature types resolve
		// against the union of the method's-own-file imports and the
		// receiver-type's-file imports: a method can use types visible
		// where it is written OR where its receiver type is declared.
		// Validate each method exactly once, in the pass for its OWN
		// declaring file, so the error (if any) is reported against that
		// file and not duplicated.
		for mname, mm := range tm.Methods {
			if mm == nil || !isThisFile(mm.DefinedIn) {
				continue
			}
			allowed := explicit
			// If the receiver type lives in a sibling file, fold in that
			// file's imports too.
			if tm.DefinedIn != "" && !isThisFile(tm.DefinedIn) {
				if typeImports := fileImportSets[paths.canonical(tm.DefinedIn)]; typeImports != nil {
					allowed = make(map[string]bool, len(explicit)+len(typeImports))
					for k := range explicit {
						allowed[k] = true
					}
					for k := range typeImports {
						allowed[k] = true
					}
				}
			}
			mcheck := func(t transpiler.Type, pos transpiler.SourcePos, ctxName string) {
				walkTypeForUnresolvedPackages(t, allowed, knownGala, quals, &errs, pos, ctxName)
			}
			for _, pt := range mm.ParamTypes {
				mcheck(pt, mm.Pos, tname+"."+mname)
			}
			if mm.ReturnType != nil {
				mcheck(mm.ReturnType, mm.Pos, tname+"."+mname)
			}
		}
	}
	return errs
}

// walkTypeForUnresolvedPackages recursively descends a transpiler.Type
// looking for NamedType nodes whose Package is a known GALA package
// but isn't in `explicit`. Each such reference becomes a coded error
// against CodeUnresolvedCrossPackageSymbol (GALA-E0025): GALA mirrors
// Go's rule that every cross-package symbol needs an explicit import
// in the file using it. Packages not in `knownGala` are treated as
// Go-side (validated by the Go compiler) and skipped, as is a type that
// carries an import path: one written against a Go import (see
// fileQualifiers.qualify).
func walkTypeForUnresolvedPackages(t transpiler.Type, explicit, knownGala map[string]bool, quals fileQualifiers, errs *[]*galaerr.SemanticError, pos transpiler.SourcePos, ctxName string) {
	if t == nil {
		return
	}
	switch tt := t.(type) {
	case transpiler.NamedType:
		if tt.Package != "" && tt.ImportPath == "" && !explicit[tt.Package] && knownGala[tt.Package] {
			msg := fmt.Sprintf("undefined: %s (used in %s) — '%s' is not imported in this file",
				tt.Name, ctxName, tt.Package)
			*errs = append(*errs, galaerr.NewCodedSemanticError(
				galaerr.CodeUnresolvedCrossPackageSymbol,
				pos.Line, pos.Column, msg, unresolvedPackageHint(tt, quals)))
		}
	case transpiler.GenericType:
		walkTypeForUnresolvedPackages(tt.Base, explicit, knownGala, quals, errs, pos, ctxName)
		for _, p := range tt.Params {
			walkTypeForUnresolvedPackages(p, explicit, knownGala, quals, errs, pos, ctxName)
		}
	case transpiler.ArrayType:
		walkTypeForUnresolvedPackages(tt.Elem, explicit, knownGala, quals, errs, pos, ctxName)
	case transpiler.ChanType:
		walkTypeForUnresolvedPackages(tt.Elem, explicit, knownGala, quals, errs, pos, ctxName)
	case transpiler.StructType, transpiler.InterfaceType:
		for _, ft := range transpiler.MemberTypes(tt) {
			walkTypeForUnresolvedPackages(ft, explicit, knownGala, quals, errs, pos, ctxName)
		}
	case transpiler.MapType:
		walkTypeForUnresolvedPackages(tt.Key, explicit, knownGala, quals, errs, pos, ctxName)
		walkTypeForUnresolvedPackages(tt.Elem, explicit, knownGala, quals, errs, pos, ctxName)
	case transpiler.PointerType:
		walkTypeForUnresolvedPackages(tt.Elem, explicit, knownGala, quals, errs, pos, ctxName)
	case transpiler.FuncType:
		for _, pt := range tt.Params {
			walkTypeForUnresolvedPackages(pt, explicit, knownGala, quals, errs, pos, ctxName)
		}
		for _, rt := range tt.Results {
			walkTypeForUnresolvedPackages(rt, explicit, knownGala, quals, errs, pos, ctxName)
		}
	}
}

// unresolvedPackageHint is the GALA-E0025 hint for t. When this file binds
// t's package name to a Go import — a bare name reached the GALA package
// through a sibling's dot import — "add an explicit import" would read as
// nonsense next to that import, so the hint names it and suggests an alias
// for the qualified form.
func unresolvedPackageHint(t transpiler.NamedType, quals fileQualifiers) string {
	lead, alias := "add an explicit import to this file.", ""
	if goPath, ok := quals.goImport(t.Package); ok {
		lead = fmt.Sprintf("`%s` in this file is the Go import %q, which does not provide `%s`; import the GALA package in this file too.",
			t.Package, goPath, t.Name)
		alias = "g" + t.Package
	}
	qualifier, importName := t.Package, ""
	if alias != "" {
		qualifier, importName = alias, alias+" "
	}
	return fmt.Sprintf(
		"%s For unqualified usage: `import . \"<path-ending-in-%s>\"`. "+
			"For qualified usage: `import %s\"<path>\"` and call it as `%s.%s`. Sibling files' imports do not propagate.",
		lead, t.Package, importName, qualifier, t.Name)
}

// countErrors returns the number of Error-severity warnings in the list.
func countErrors(warnings []ValidationWarning) int {
	n := 0
	for _, w := range warnings {
		if w.Severity == SeverityError {
			n++
		}
	}
	return n
}

// sealedDecl is what nativeSealedDeclOf reads from a sealed type declaration:
// its name, doc comment, the position of its name, its type parameters with
// their constraints, and its cases in order.
type sealedDecl struct {
	name                 string
	doc                  string
	pos                  transpiler.SourcePos
	typeParams           []string
	typeParamConstraints map[string]string
	cases                []sealedCase
}

// sealedCase is a case of a sealed type declaration: its name, doc comment,
// the position of its name, whether it is the `default case`, and its fields.
type sealedCase struct {
	name      string
	doc       string
	pos       transpiler.SourcePos
	fields    []sealedCaseField
	isDefault bool
}

// sealedCaseField is a field of a sealed case: its name, its type as written
// (galaparser.NativeTypeText) and its declared default, if any.
type sealedCaseField struct {
	name     string
	typeName string
	def      *transpiler.DefaultExpr
	pos      transpiler.SourcePos
}

// registerSealedType registers metadata for a sealed type declaration.
// It creates the parent type (with all variant fields merged + _variant),
// companion types for each case, and Apply/Unapply/IsXxx methods.
// Returns a non-nil error if the declaration is rejected (e.g. duplicate
// variant case names within the same sealed type).
func (a *galaAnalyzer) registerSealedType(decl sealedDecl, pkgName, definedIn string, richAST *transpiler.RichAST) error {
	typeName := decl.name
	fullTypeName := qualifiedName(pkgName, typeName)

	typeParams := decl.typeParams
	typeParamConstraints := a.resolveConstraints(typeParams, decl.typeParamConstraints, pkgName)

	// Process each case to collect fields (two passes: collect, then resolve conflicts)
	var variants []sealedCase

	// First pass: collect all variant fields
	allFieldTypes := make(map[string]map[string]bool) // field name -> set of type texts
	for _, vi := range decl.cases {
		variantName := vi.name
		// Reject duplicate sealed-variant case names within a single sealed
		// type declaration. Without this guard the second variant's
		// companion type and Apply/Unapply/isXxx methods would be silently
		// overwritten by the later case, dropping reachable code. Scoped to
		// one parse of one sealed type, so no re-analysis guard is needed.
		for _, existing := range variants {
			if existing.name == variantName {
				return galaerr.NewCodedSemanticError(
					galaerr.CodeSealedVariantCaseRedeclared,
					vi.pos.Line, vi.pos.Column,
					fmt.Sprintf("sealed case %q already declared in sealed type %q", variantName, typeName),
					"rename or remove the duplicate case",
				)
			}
		}
		for fi, field := range vi.fields {
			// A case declaring two fields of one name is rejected as a
			// struct is: its Apply would take two parameters of that name.
			// Blank `_` fields are not redeclarations.
			if field.name != "_" && slices.ContainsFunc(vi.fields[:fi], func(f sealedCaseField) bool { return f.name == field.name }) {
				return galaerr.NewCodedSemanticError(
					galaerr.CodeStructFieldRedeclared,
					field.pos.Line, field.pos.Column,
					fmt.Sprintf("field %q already declared in sealed case %q", field.name, variantName),
					"rename or remove the duplicate field",
				)
			}
			if allFieldTypes[field.name] == nil {
				allFieldTypes[field.name] = make(map[string]bool)
			}
			allFieldTypes[field.name][field.typeName] = true
		}

		variants = append(variants, vi)

		// Warn if variant name collides with a std auto-imported companion name.
		// The variant creates a companion type that could shadow std companions
		// (e.g., Success, Failure, Some, None, Left, Right).
		if err := registry.CheckStdConflict(variantName, pkgName); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: sealed variant '%s' in type '%s' shadows %s; this may cause ambiguous symbols in generated Go code\n",
				variantName, typeName, err.Error())
		}
	}

	// The parent type, holding every case's fields + _variant. Its entry keeps
	// the methods other files declare on it: a sibling's method on this
	// sealed type (e.g. `func (w Widget) AsFixed(...)` in fluent.gala) may be
	// recorded before this declaration is reached, and dropping it would
	// break return-type resolution at the call site — which in turn breaks
	// auto-unwrap of Immutable[T] fields on chained results.
	parentMeta := a.startTypeEntry(richAST, fullTypeName, typeName, pkgName, decl.pos, definedIn)
	parentMeta.Doc = decl.doc
	parentMeta.DefinedIn = definedIn
	parentMeta.IsSealed = true
	parentMeta.TypeParams, parentMeta.TypeParamConstraints = typeParams, typeParamConstraints

	// Store variant metadata on parent
	byRef := make([][]bool, len(variants))
	for i, vi := range variants {
		sv := transpiler.SealedVariant{Name: vi.name, Doc: vi.doc, Pos: vi.pos, IsDefault: vi.isDefault}
		for _, f := range vi.fields {
			sv.FieldNames = append(sv.FieldNames, f.name)
			sv.FieldTypes = append(sv.FieldTypes, a.resolveTypeWithParams(f.typeName, pkgName, typeParams))
			// Self-referential fields use pointer indirection (not Immutable-wrapped)
			byRef[i] = append(byRef[i], f.typeName == typeName || strings.HasPrefix(f.typeName, typeName+"["))
		}
		parentMeta.SealedVariants = append(parentMeta.SealedVariants, sv)
	}

	// Lay out the Go struct holding every case, now that the type's whole
	// method set is known (a.currentOwnMethods is read from every file of the
	// package before any declaration is analyzed).
	layoutSealedFields(parentMeta, allFieldTypes, a.methodNames(richAST, parentMeta), byRef)

	// For each variant, create companion type and register methods
	for _, vi := range variants {
		companionName := vi.name
		fullCompanionName := qualifiedName(pkgName, companionName)

		companionMeta := &transpiler.TypeMetadata{
			Name:                 companionName,
			Package:              pkgName,
			Doc:                  vi.doc,
			Pos:                  vi.pos,
			Methods:              make(map[string]*transpiler.MethodMetadata),
			Fields:               make(map[string]transpiler.Type),
			DefinedIn:            definedIn,
			TypeParams:           typeParams,
			TypeParamConstraints: typeParamConstraints,
		}

		// Apply method: takes the variant's fields, returns parent type. Its
		// field defaults are lowered as declared in definedIn.
		applyMeta := &transpiler.MethodMetadata{
			Name:       "Apply",
			Package:    pkgName,
			DefinedIn:  definedIn,
			OfTypeDecl: true,
		}
		for i, f := range vi.fields {
			applyMeta.ParamTypes = append(applyMeta.ParamTypes, a.resolveTypeWithParams(f.typeName, pkgName, typeParams))
			applyMeta.ParamNames = append(applyMeta.ParamNames, f.name)
			if f.def != nil {
				if applyMeta.DefaultExprs == nil {
					applyMeta.DefaultExprs = make(map[int]transpiler.DefaultExpr)
				}
				applyMeta.DefaultExprs[i] = *f.def
			}
		}
		// Return type is the parent sealed type.
		//
		// The package qualifier follows the same rule the whole analyzer uses
		// (see resolveBaseName): types declared in `main` or `test` are keyed
		// and referenced by their bare name, because those package names never
		// become an import qualifier. Qualifying them here produced a base name
		// (`main.Maybe`) that matches no key in the type registry, so every
		// lookup keyed on the Apply return type's base silently missed — most
		// visibly exhaustiveness checking, which saw a `val m = Just(42)` as a
		// non-sealed subject and demanded a default case for a match that
		// already listed every variant.
		if len(typeParams) > 0 {
			var baseType transpiler.Type
			if pkgName != "" && pkgName != "main" && pkgName != "test" {
				baseType = transpiler.NamedType{Package: pkgName, Name: typeName}
			} else {
				baseType = transpiler.BasicType{Name: typeName}
			}
			var params []transpiler.Type
			for _, tp := range typeParams {
				params = append(params, transpiler.BasicType{Name: tp})
			}
			applyMeta.ReturnType = transpiler.GenericType{Base: baseType, Params: params}
		} else {
			if pkgName != "" && pkgName != "main" && pkgName != "test" {
				applyMeta.ReturnType = transpiler.NamedType{Package: pkgName, Name: typeName}
			} else {
				applyMeta.ReturnType = transpiler.BasicType{Name: typeName}
			}
		}
		companionMeta.Methods["Apply"] = applyMeta

		// Unapply method
		unapplyMeta := &transpiler.MethodMetadata{
			Name:       "Unapply",
			Package:    pkgName,
			OfTypeDecl: true,
		}
		// Param: the parent type
		unapplyMeta.ParamTypes = append(unapplyMeta.ParamTypes, applyMeta.ReturnType)
		// Return type depends on number of fields
		switch len(vi.fields) {
		case 0:
			unapplyMeta.ReturnType = transpiler.BasicType{Name: "bool"}
		case 1:
			fieldType := a.resolveTypeWithParams(vi.fields[0].typeName, pkgName, typeParams)
			unapplyMeta.ReturnType = transpiler.GenericType{
				Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: "Option"},
				Params: []transpiler.Type{fieldType},
			}
		default:
			// Option[Tuple[...]]. A variant wider than the widest tuple has no
			// extractor (GALA-E0072 rejects its declaration).
			tupleName, ok := transpiler.TupleArityName(len(vi.fields))
			if !ok {
				richAST.Types[fullCompanionName] = companionMeta
				continue
			}
			var tupleParams []transpiler.Type
			for _, f := range vi.fields {
				tupleParams = append(tupleParams, a.resolveTypeWithParams(f.typeName, pkgName, typeParams))
			}
			tupleType := transpiler.GenericType{
				Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: tupleName},
				Params: tupleParams,
			}
			unapplyMeta.ReturnType = transpiler.GenericType{
				Base:   transpiler.NamedType{Package: registry.StdPackageName, Name: "Option"},
				Params: []transpiler.Type{tupleType},
			}
		}
		companionMeta.Methods["Unapply"] = unapplyMeta

		richAST.Types[fullCompanionName] = companionMeta
	}

	// Register isXxx() methods on parent type (private), but for one a file
	// of the package declares itself: that one replaces the generated one.
	for _, vi := range variants {
		isMethodName := "is" + vi.name
		if m := parentMeta.Methods[isMethodName]; m != nil && !m.OfTypeDecl {
			continue
		}
		parentMeta.Methods[isMethodName] = &transpiler.MethodMetadata{
			Name:       isMethodName,
			Package:    pkgName,
			ReturnType: transpiler.BasicType{Name: "bool"},
			OfTypeDecl: true,
		}
	}
	return nil
}

// discoverCompanionObjects identifies types that can be used as pattern extractors.
// A companion object is a type that has an Unapply method and optionally an Apply method.
// From the Apply method, we can determine what container type it works with and which
// type parameter indices are extracted.
//
// A companion is filed under one key: the qualified one (`json.AsIs`) of a
// named package, or its bare name when its package has no qualified key
// (main, test, or none). No bare key is filed for a named package's
// companion: which package a bare case name means depends on the file that
// writes it, and the transformer resolves it there, with the precedence
// every bare type name has (resolver.TypeResolver). A bare key a merged
// package filed for a named package's companion is dropped. Should two
// keyless companions share a name, the file's own package's wins, else the
// one with the smaller Types key, never the order Types is iterated in.
func (a *galaAnalyzer) discoverCompanionObjects(richAST *transpiler.RichAST) {
	keyless := func(pkg string) bool { return pkg == "" || pkg == "main" || pkg == "test" }
	for key, c := range richAST.CompanionObjects {
		if c != nil && !strings.Contains(key, ".") && !keyless(c.Package) {
			delete(richAST.CompanionObjects, key)
		}
	}
	// bareFrom is, for each bare key filed here, the Types key of the
	// companion it went to and whether that companion is the file's own.
	type bareOwner struct {
		key string
		own bool
	}
	bareFrom := make(map[string]bareOwner)
	for typeName, meta := range richAST.Types {
		// Check if this type has an Unapply method
		if _, hasUnapply := meta.Methods["Unapply"]; !hasUnapply {
			continue
		}

		// Check if this type has an Apply method
		applyMethod, hasApply := meta.Methods["Apply"]
		if !hasApply {
			continue
		}

		// Get the return type of Apply to determine the target container type
		if !transpiler.HasResult(applyMethod.ReturnType) {
			continue
		}

		// Parse the return type to get the container type and its type parameters
		returnType := applyMethod.ReturnType
		var targetType string
		var containerTypeParams []string

		switch rt := returnType.(type) {
		case transpiler.GenericType:
			targetType = rt.Base.BaseName()
			for _, param := range rt.Params {
				containerTypeParams = append(containerTypeParams, param.String())
			}
		case transpiler.BasicType:
			targetType = rt.Name
		case transpiler.NamedType:
			targetType = rt.Name
		default:
			continue
		}

		// Determine which indices are extracted based on Apply method parameters
		// The Apply method's parameter types tell us which container type params are extracted
		extractIndices := computeExtractIndices(applyMethod, containerTypeParams)

		companionMeta := &transpiler.CompanionObjectMetadata{
			Name:           meta.Name,
			Package:        meta.Package,
			TargetType:     targetType,
			ExtractIndices: extractIndices,
		}

		if !keyless(meta.Package) {
			richAST.CompanionObjects[typeName] = companionMeta
			continue
		}
		own := meta.Package == richAST.PackageName
		if prev, taken := bareFrom[meta.Name]; taken && (prev.own && !own || prev.own == own && prev.key < typeName) {
			continue
		}
		richAST.CompanionObjects[meta.Name] = companionMeta
		bareFrom[meta.Name] = bareOwner{typeName, own}
	}
}

// computeExtractIndices determines which type parameter indices are
// extracted by a companion object. It looks at the Apply method's
// parameters and finds their positions in the container's type
// parameters. Zero-arity extractors (like None) get an empty slice —
// they match without binding values.
func computeExtractIndices(applyMethod *transpiler.MethodMetadata, containerTypeParams []string) []int {
	var indices []int
	for _, paramType := range applyMethod.ParamTypes {
		if transpiler.IsUnusable(paramType) {
			continue
		}
		paramTypeName := normalizeTypeName(paramType.String())
		for idx, containerParam := range containerTypeParams {
			if normalizeTypeName(containerParam) == paramTypeName {
				indices = append(indices, idx)
				break
			}
		}
	}
	return indices
}

// normalizeTypeName removes package prefixes for comparison purposes.
func normalizeTypeName(name string) string {
	// Remove common package prefixes
	if strings.HasPrefix(name, "std.") {
		return name[4:]
	}
	return name
}

// instantiationCycle is nativeCausesInstantiationCycle's decision on the text
// of the receiver type and of the return type, each with its pointers
// stripped.
func instantiationCycle(recvTypeStr, retTypeStr string) bool {
	// Extract base type and type args from receiver
	recvBase, recvArgs := extractBaseAndArgs(recvTypeStr)
	if recvBase == "" || len(recvArgs) == 0 {
		return false // Not a generic receiver
	}

	// Extract base type and type args from return type
	retBase, retArgs := extractBaseAndArgs(retTypeStr)
	if retBase == "" {
		return false
	}

	// Check if base types match
	if recvBase != retBase {
		return false
	}

	// Check if type arguments differ
	// If they're exactly the same, no cycle (e.g., MyList[T] -> MyList[T])
	// If they differ, potential cycle (e.g., MyList[T] -> MyList[Pair[T, int]])
	if len(recvArgs) != len(retArgs) {
		return true // Different number of args = different
	}

	for i, recvArg := range recvArgs {
		if recvArg != retArgs[i] {
			return true // Different arg = potential cycle
		}
	}

	return false
}

// findMatchingCloseBracket returns the index of the `]` that matches the `[`
// at position openIdx, respecting bracket nesting. Returns -1 if not found or
// if openIdx does not point at a `[`. Used by the map[K]V return-type parser
// to correctly split a key (which may itself be a generic type like `Pair[A,B]`)
// from the value.
func findMatchingCloseBracket(s string, openIdx int) int {
	if openIdx >= len(s) || s[openIdx] != '[' {
		return -1
	}
	depth := 0
	for i := openIdx; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// extractBaseAndArgs extracts the base type name and type arguments from a type string.
// For example, "MyList[T]" returns ("MyList", ["T"])
// "MyList[Pair[T, int]]" returns ("MyList", ["Pair[T, int]"])
// "Sendable[func(U, int) U]" returns ("Sendable", ["func(U, int) U"])
func extractBaseAndArgs(typeStr string) (string, []string) {
	// Find the first '[' to separate base from args
	bracketIdx := strings.Index(typeStr, "[")
	if bracketIdx == -1 {
		return typeStr, nil
	}

	base := typeStr[:bracketIdx]
	argsStr := typeStr[bracketIdx+1 : len(typeStr)-1] // Remove outer brackets

	// Parse the type arguments: a comma nested in brackets, a function type's
	// parentheses or a struct's braces separates no type argument.
	var args []string
	depth := 0
	start := 0
	for i, ch := range argsStr {
		switch ch {
		case '[', '(', '{':
			depth++
		case ']', ')', '}':
			depth--
		case ',':
			if depth == 0 {
				arg := strings.TrimSpace(argsStr[start:i])
				if arg != "" {
					args = append(args, arg)
				}
				start = i + 1
			}
		}
	}
	// Add the last argument
	lastArg := strings.TrimSpace(argsStr[start:])
	if lastArg != "" {
		args = append(args, lastArg)
	}

	return base, args
}

func (a *galaAnalyzer) resolveType(typeName string, pkgName string) transpiler.Type {
	return a.resolveTypeWithParams(typeName, pkgName, nil)
}

// resolveTypeWithParams resolves a type name, taking into account type parameters
// that should not be prefixed with the package name.
func (a *galaAnalyzer) resolveTypeWithParams(typeName string, pkgName string, typeParams []string) transpiler.Type {
	if typeName == "" {
		return transpiler.NilType{}
	}

	// Handle function types: func(params) results
	if strings.HasPrefix(typeName, "func(") {
		return a.resolveFuncType(typeName, pkgName, typeParams)
	}

	// Handle array/slice types: []T - recursively resolve element type
	if strings.HasPrefix(typeName, "[]") {
		elemType := a.resolveTypeWithParams(typeName[2:], pkgName, typeParams)
		return transpiler.ArrayType{Elem: elemType}
	}

	// Handle pointer types: *T - recursively resolve element type
	if strings.HasPrefix(typeName, "*") {
		elemType := a.resolveTypeWithParams(typeName[1:], pkgName, typeParams)
		return transpiler.PointerType{Elem: elemType}
	}

	// GALA's non-null pointer `Ptr[T]` is a pointer type, marked non-null.
	if idx := strings.IndexByte(typeName, '['); idx != -1 && galaparser.IsPtrTypeName(typeName[:idx]) {
		if _, args := extractBaseAndArgs(typeName); len(args) == 1 {
			elemType := a.resolveTypeWithParams(strings.TrimSpace(args[0]), pkgName, typeParams)
			return transpiler.PointerType{Elem: elemType, NonNull: true}
		}
	}

	// Handle map types: map[K]V — split at the bracket that closes the key.
	// Must be recognized BEFORE the generic-type branch below, otherwise the
	// `map` token gets mistaken for a named type and picks up the current
	// package prefix (e.g., `collection_immutable.map`), corrupting downstream
	// type inference for `for k, v := range` over method-returned maps.
	if strings.HasPrefix(typeName, "map[") {
		keyEnd := findMatchingCloseBracket(typeName, 3) // index of `[` after "map"
		if keyEnd != -1 && keyEnd+1 < len(typeName) {
			keyStr := typeName[4:keyEnd]
			valStr := typeName[keyEnd+1:]
			keyType := a.resolveTypeWithParams(keyStr, pkgName, typeParams)
			valType := a.resolveTypeWithParams(valStr, pkgName, typeParams)
			return transpiler.MapType{Key: keyType, Elem: valType}
		}
	}

	// If it's already package-qualified, handle it. Only the base name counts:
	// a dot inside the type arguments (`Array[leaf.Command]`) qualifies an
	// argument, not the base, which still resolves through this file's scope.
	baseText, _, hasArgs := strings.Cut(typeName, "[")
	if strings.Contains(baseText, ".") {
		// For qualified generic types like lazy.Lazy[Array[rune]],
		// recursively resolve type arguments so inner types get proper prefixes
		if hasArgs {
			baseType := a.currentQualifiers.qualify(transpiler.ParseType(baseText), a.currentGoTypeInfo())

			_, argStrs := extractBaseAndArgs(typeName)
			var params []transpiler.Type
			for _, argStr := range argStrs {
				params = append(params, a.resolveTypeWithParams(strings.TrimSpace(argStr), pkgName, typeParams))
			}
			if len(params) > 0 {
				return transpiler.StdTupleOfArity(transpiler.GenericType{Base: baseType, Params: params})
			}
		}
		return a.currentQualifiers.qualify(transpiler.ParseType(typeName), a.currentGoTypeInfo())
	}

	// Check if it's a type parameter - these should not be prefixed
	for _, tp := range typeParams {
		if typeName == tp {
			return transpiler.BasicType{Name: typeName}
		}
	}

	// Check if it's a builtin/primitive type - these should never be package-qualified
	if transpiler.IsPrimitiveType(typeName) {
		return transpiler.ParseType(typeName)
	}

	// Handle generic types: Option[T], Tuple[A, B] - recursively resolve type args
	if hasArgs {
		// Resolve base type using shared resolver
		baseType := a.resolveBaseName(baseText, pkgName)

		// Parse and recursively resolve type arguments
		_, argStrs := extractBaseAndArgs(typeName)
		var params []transpiler.Type
		for _, argStr := range argStrs {
			params = append(params, a.resolveTypeWithParams(strings.TrimSpace(argStr), pkgName, typeParams))
		}

		// Only wrap in GenericType if there are params
		if len(params) > 0 {
			return transpiler.StdTupleOfArity(transpiler.GenericType{Base: baseType, Params: params})
		}
	}

	// Resolve non-generic base name using shared resolver
	return a.resolveBaseName(typeName, pkgName)
}

// loadGalaImports loads the metadata of the GALA packages among imports, a
// sibling's (scanFileImportsNative), into richAST (see loadGalaImport). This is
// used to ensure sibling files' dependencies are available for type
// resolution during extractSiblingFullMetadata.
//
// mergeVisited is the closure-walk dedup set scoped to the enclosing top-level
// Analyze call, shared across the whole call so sibling imports don't re-walk
// the std/collection_immutable subtree the main file already merged.
func (a *galaAnalyzer) loadGalaImports(imports []fileImport, richAST *transpiler.RichAST, mergeVisited map[string]bool) {
	for _, imp := range imports {
		a.loadGalaImport(imp.Path, richAST, mergeVisited)
	}
}

// loadGalaImport analyzes the GALA package at path, when path names one, and
// merges its metadata and its closure into richAST, recording it among
// richAST.Packages (an implicit import of the file until the file names it).
func (a *galaAnalyzer) loadGalaImport(path string, richAST *transpiler.RichAST, mergeVisited map[string]bool) {
	isInternalGala := strings.HasPrefix(path, "martianoff/gala/")
	if !isInternalGala && !a.resolver.IsGalaPackage(path) {
		return
	}
	relPath := path
	if isInternalGala {
		relPath = strings.TrimPrefix(path, "martianoff/gala/")
	}
	if cached, ok := a.analyzedPkgs[path]; ok && cached != nil {
		if name := a.mergeAnalyzedClosureAt(richAST, path, mergeVisited); name != "" && name != "main" && name != "test" {
			richAST.Packages[path] = name
		}
		return
	}
	if _, inProgress := a.analyzedPkgs[path]; inProgress {
		return
	}
	a.analyzedPkgs[path] = nil
	importedAST, err := a.analyzePackage(relPath, path)
	if err != nil {
		return
	}
	a.storeAnalyzedPkg(path, importedAST)
	if name := a.mergeAnalyzedClosureAt(richAST, path, mergeVisited); name != "" && name != "main" && name != "test" {
		richAST.Packages[path] = name
		return
	}
	for _, typeMeta := range importedAST.Types {
		if typeMeta.Package != "" && typeMeta.Package != "main" && typeMeta.Package != "test" && !registry.Global.IsPreludePackage(typeMeta.Package) {
			richAST.Packages[path] = typeMeta.Package
			return
		}
	}
}

// loadGalaMetadata merges the metadata of the GALA package at path, when path
// names one, into richAST: the types and functions a type of that package
// reaching the GALA code through the package's own hand-written Go needs —
// a map of its structs, say. Unlike loadGalaImport it does not make the
// package an import of the file, so it claims no package name a Go import
// of the file may hold; the file imports it only by emitting one of its types,
// which carry their import path.
func (a *galaAnalyzer) loadGalaMetadata(path string, richAST *transpiler.RichAST) {
	known := make(map[string]bool, len(richAST.Packages))
	for p := range richAST.Packages {
		known[p] = true
	}
	a.loadGalaImport(path, richAST, make(map[string]bool))
	for p := range richAST.Packages {
		if !known[p] {
			delete(richAST.Packages, p)
		}
	}
}

// findKnownTypePackage checks if a type name is already known in richAST.Types
// under a different package. This prevents incorrectly qualifying types from
// imported packages (e.g., Array from collection_immutable) with the current
// package name (e.g., server.Array).
//
// Returns the correct package name if found, or empty string if not.
func (a *galaAnalyzer) findKnownTypePackage(typeName string, currentPkg string) string {
	if a.currentRichAST == nil || len(a.currentDotImportPkgs) == 0 {
		return ""
	}
	// First check if the type is already defined in the current package.
	// If so, the current package qualification is correct - do not override.
	currentKey := currentPkg + "." + typeName
	if _, ok := a.currentRichAST.Types[currentKey]; ok {
		return ""
	}
	// Also check without package prefix (for main/test packages)
	if _, ok := a.currentRichAST.Types[typeName]; ok {
		return ""
	}
	// Check if the type exists in a dot-imported package.
	// Only dot-imported packages bring names into scope unqualified,
	// so only those should be considered for unqualified type resolution.
	for dotPkg := range a.currentDotImportPkgs {
		key := dotPkg + "." + typeName
		if _, ok := a.currentRichAST.Types[key]; ok {
			return dotPkg
		}
	}
	return ""
}

// resolveBaseName resolves a simple (unqualified, non-generic) type name to a transpiler.Type
// using the shared resolver.TypeResolver for consistent precedence with the transformer.
func (a *galaAnalyzer) resolveBaseName(typeName string, pkgName string) transpiler.Type {
	// A type the package declares shadows every import's, std's included,
	// even while it is not registered yet (declared further down, or in a
	// sibling file analyzed later).
	if a.currentOwnTypes[typeName] {
		return ownTypeRef(typeName, pkgName)
	}
	tr := a.buildTypeResolver(pkgName)
	exists := func(name string) bool {
		if a.currentRichAST == nil {
			return false
		}
		_, ok := a.currentRichAST.Types[name]
		return ok
	}

	if resolved, ok := tr.Resolve(typeName, exists); ok {
		// Parse the resolved name to extract package and type
		if dotIdx := strings.LastIndex(resolved, "."); dotIdx != -1 {
			return transpiler.NamedType{
				Package: resolved[:dotIdx],
				Name:    resolved[dotIdx+1:],
			}
		}
		return transpiler.BasicType{Name: resolved}
	}

	// Fallback: check std via registry (covers cases where type is known
	// to std but not yet in currentRichAST.Types, e.g., during initial analysis)
	if a.isStdType(typeName) {
		return transpiler.NamedType{Package: registry.StdPackageName, Name: typeName}
	}

	// A type of a dot-imported Go package (`Duration` under `import .
	// "time"`), or of a dot-imported GALA package's .go files, which is no
	// type of the package's own.
	if goType, ok := a.currentQualifiers.goDotImportedType(typeName, a.currentGoTypeInfo()); ok {
		return goType
	}

	return ownTypeRef(typeName, pkgName)
}

// ownTypeRef is the type a bare name of package pkgName's own refers to:
// qualified by the package in a library, bare in main and test.
func ownTypeRef(typeName, pkgName string) transpiler.Type {
	if pkgName != "" && pkgName != "main" && pkgName != "test" {
		return transpiler.NamedType{Package: pkgName, Name: typeName}
	}
	return transpiler.BasicType{Name: typeName}
}

// buildTypeResolver creates a resolver.TypeResolver from the analyzer's current state.
func (a *galaAnalyzer) buildTypeResolver(pkgName string) *resolver.TypeResolver {
	var imports []resolver.PackageInfo
	if a.currentDotImportPkgs != nil {
		for dotPkg := range a.currentDotImportPkgs {
			imports = append(imports, resolver.PackageInfo{
				PkgName: dotPkg,
				IsDot:   true,
			})
		}
	}
	return &resolver.TypeResolver{
		PackageName: pkgName,
		Imports:     imports,
	}
}

// resolveFuncType resolves a function type string like "func(T) Option[U]"
func (a *galaAnalyzer) resolveFuncType(typeName string, pkgName string, typeParams []string) transpiler.Type {
	// Find the matching closing parenthesis for the parameters
	openParen := strings.Index(typeName, "(")
	if openParen == -1 {
		return transpiler.ParseType(typeName)
	}

	parenCount := 0
	closeParen := -1
	for i := openParen; i < len(typeName); i++ {
		switch typeName[i] {
		case '(':
			parenCount++
		case ')':
			parenCount--
			if parenCount == 0 {
				closeParen = i
				break
			}
		}
		if closeParen != -1 {
			break
		}
	}

	if closeParen == -1 {
		return transpiler.ParseType(typeName)
	}

	paramsStr := typeName[openParen+1 : closeParen]
	resultStr := strings.TrimSpace(typeName[closeParen+1:])

	// Parse parameters
	var params []transpiler.Type
	var inout []bool
	variadic := false
	if paramsStr != "" {
		paramStrs := a.splitTypeList(paramsStr)
		for i, p := range paramStrs {
			p = strings.TrimSpace(p)
			if rest, isInout := strings.CutPrefix(p, transpiler.InoutPrefix); isInout {
				p = rest
				inout = transpiler.WithInout(inout, i)
			}
			if rest, isVariadic := strings.CutPrefix(p, transpiler.VariadicPrefix); isVariadic && i == len(paramStrs)-1 {
				p = rest
				variadic = true
			}
			params = append(params, a.resolveTypeWithParams(p, pkgName, typeParams))
		}
	}

	// Parse results
	var results []transpiler.Type
	if resultStr != "" {
		// Handle tuple results like (int, string)
		if strings.HasPrefix(resultStr, "(") && strings.HasSuffix(resultStr, ")") {
			resultStrs := a.splitTypeList(resultStr[1 : len(resultStr)-1])
			for _, r := range resultStrs {
				results = append(results, a.resolveTypeWithParams(strings.TrimSpace(r), pkgName, typeParams))
			}
		} else {
			results = append(results, a.resolveTypeWithParams(resultStr, pkgName, typeParams))
		}
	}

	return transpiler.FuncType{Params: params, Results: results, Inout: inout, Variadic: variadic}
}

// splitTypeList splits a comma-separated type list, respecting brackets
func (a *galaAnalyzer) splitTypeList(s string) []string {
	var result []string
	bracketCount := 0
	parenCount := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			bracketCount++
		case ']':
			bracketCount--
		case '(':
			parenCount++
		case ')':
			parenCount--
		case ',':
			if bracketCount == 0 && parenCount == 0 {
				result = append(result, s[start:i])
				start = i + 1
			}
		}
	}
	if start < len(s) {
		result = append(result, s[start:])
	}
	return result
}

// isStdType checks if a type name is a known std library type
func (a *galaAnalyzer) isStdType(name string) bool {
	return registry.IsStdType(name)
}

// analyzePackage loads the GALA package the importing file names importPath;
// relPath is the form the resolver and the caches key it by. importPath is
// what the package's hand-written Go types record as theirs (AnalyzeGoFiles),
// so code generation imports them the way the source does.
func (a *galaAnalyzer) analyzePackage(relPath, importPath string) (_ *transpiler.RichAST, retErr error) {
	hadInternal := a.internalErr != nil
	// Every failure to load a package is recorded, whatever the reason. The
	// undefined-symbol check consults the record: a package that did not load
	// contributes none of its symbols, and its callers' callers cannot tell
	// that from a name the author never defined. See notePackageLoadFailure.
	defer func() {
		if retErr != nil {
			a.notePackageLoadFailure(relPath)
		}
		// Its callers take a package that did not load as a gap (a
		// warning, or no metadata); an internal error fails the analysis
		// that loads it instead (see analyzeFile). The package is not left
		// marked as analyzed, so every later analysis that imports it loads
		// it again, from the parsed-file cache, and fails the same way.
		if ie := asInternal(retErr); ie != nil {
			if a.internalErr == nil {
				a.internalErr = ie
			}
			delete(a.analyzedPkgs, importPath)
		}
	}()

	var pkgStart time.Time
	if profiler.Enabled {
		pkgStart = time.Now()
		defer func() {
			fmt.Fprintf(os.Stderr, "    [analyzePackage] %-30s %s\n", relPath, time.Since(pkgStart).Round(time.Millisecond))
		}()
	}

	// Save and clear packageFiles to prevent them from interfering with recursive
	// Analyze calls. packageFiles are specific to the current compilation unit's package
	// and must not be applied when analyzing other packages (e.g., std).
	savedPackageFiles, savedPkgImportPath := a.packageFiles, a.pkgImportPath
	a.packageFiles, a.pkgImportPath = nil, importPath
	defer func() { a.packageFiles, a.pkgImportPath = savedPackageFiles, savedPkgImportPath }()

	// Use the resolver to find the package directory
	dirPath, err := a.resolver.ResolvePackagePath(relPath)
	if err != nil {
		return nil, galaerr.NewCodedSemanticError(
			galaerr.CodePackageNotFound,
			0, 0,
			fmt.Sprintf("package not found: %s", relPath),
			"check that the directory exists on a search path; for cross-module imports verify gala.mod has a `require` (and `replace` if local) for the module",
		)
	}

	// In-memory result cache: same dirPath → same RichAST, for the lifetime
	// of this analyzer. Avoids the disk-cache.Get + gob.Decode +
	// rehydrateImports re-walk that the original disk-only path performed
	// every time analyzePackage was called for a package the closure walker
	// had already visited via a different import path. The visit count for
	// a hub package like std on cmd/main.gala can reach the dozens; even
	// at ~50 ms per visit on CI, this dominates the apex transpile.
	if a.pkgResultCache != nil {
		if entry, ok := a.pkgResultCache[dirPath]; ok && entry != nil {
			// entry.pkgAST is already fully merged: both producers
			// (post-fresh-analyze at the bottom of this function and
			// post-disk-rehydrate after a cache.Get) store the AST after
			// its closure has been merged in. Re-walking the closure on
			// every subsequent visit just re-runs idempotent merges and
			// the closure walker — pure overhead, multiplied by the
			// number of times a hub package (std, collection_immutable)
			// is reached via different import paths during one apex
			// transpile. Skipping the rehydrate keeps the in-memory
			// fast-path O(1) per visit instead of O(closure size).
			return entry.pkgAST, nil
		}
	}

	// Check disk cache before doing expensive analysis.
	// The cache key combines the package's own content hash with a hash of its
	// import paths (dependency identity). This ensures the cache invalidates when:
	// 1. Any source file in the package changes (contentHash)
	// 2. The set of imports changes (depsHash identity)
	// 3. Any imported package's content changes (depsHash includes resolved dep hashes)
	contentHash := hashPackageDir(dirPath)
	depsHash := hashImportPaths(dirPath)
	directImports := extractDirectImportPaths(dirPath)
	if contentHash != "" && a.cache != nil {
		cacheStart := time.Now()
		if cached, cachedDirectImports := a.cache.Get(relPath, contentHash, depsHash); cached != nil {
			cached.OwnImportPath = goFilesImportPath(dirPath, importPath)
			cached.OwnGoModImportPath = goModImportPath(dirPath)
			// Re-merge the package's direct imports into the cached own-only
			// pkgAST. Each import resolves through analyzePackage, which is
			// itself cache-served — so a deep dependency graph is recovered
			// in memory without any of the transitive duplication that
			// previously bloated the on-disk representation.
			a.rehydrateImports(relPath, cached, cachedDirectImports)
			if a.pkgResultCache != nil {
				a.pkgResultCache[dirPath] = &pkgResultCacheEntry{
					pkgAST:        cached,
					directImports: cachedDirectImports,
				}
			}
			logCache(true, relPath, time.Since(cacheStart))
			return cached, nil
		}
		logCache(false, relPath, time.Since(cacheStart))
	}

	files, err := ioutil.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}

	pkgAST := &transpiler.RichAST{
		Types:            make(map[string]*transpiler.TypeMetadata),
		Functions:        make(map[string]*transpiler.FunctionMetadata),
		Packages:         make(map[string]string),
		CompanionObjects: make(map[string]*transpiler.CompanionObjectMetadata),
		// The key its Go type info is recorded under besides its name (see
		// GoTypeInfo.AddImportPathKeys); the own-package projection keeps it.
		OwnImportPath:      goFilesImportPath(dirPath, importPath),
		OwnGoModImportPath: goModImportPath(dirPath),
	}

	// Collect candidate file paths so the parses can run in parallel.
	// Only non-test .gala files are eligible; the per-file analysis loop
	// below still runs sequentially because Analyze mutates galaAnalyzer
	// state (currentRichAST, currentDotImportPkgs) that is not safe to
	// share across goroutines. Parse, however, is the dominant per-file
	// cost (~80% of analyzePackage on a freshly-loaded package), and the
	// parsedFileCache it populates is the same one that subsequent
	// SetPackageFiles + Analyze passes hit.
	var candidatePaths []string
	for _, f := range files {
		if !f.IsDir() && filepath.Ext(f.Name()) == ".gala" && !strings.HasSuffix(f.Name(), "_test.gala") {
			candidatePaths = append(candidatePaths, filepath.Join(dirPath, f.Name()))
		}
	}
	// A file that does not parse is left out of the package's metadata, as
	// one whose analysis fails is; an internal error fails the load.
	entries, parseErrs := a.parseFilesConcurrent(candidatePaths)
	for _, perr := range parseErrs {
		if ie := asInternal(perr); ie != nil {
			return nil, ie
		}
	}
	// What the package's defaults mean where they were written, for a use
	// site in an importing package (see defaultScopeRecorder).
	scopes := newDefaultScopeRecorder(importPath)
	// The error of the first file left out of the package's metadata — it
	// did not parse, or its analysis failed — is why the metadata is
	// partial (see RichAST.DependencyErrors). The first only: two files
	// declaring a type each fail on the other. It is reported for an
	// importer, so it carries the file (see attributeTo).
	dropped := false
	drop := func(err error, filePath string) {
		if err == nil || dropped {
			return
		}
		dropped = true
		pkgAST.AddDependencyErrors(attributeTo(err, filePath))
	}

	for i, entry := range entries {
		filePath := candidatePaths[i]
		if entry == nil {
			drop(parseErrs[i], filePath)
			continue
		}
		// Mimic the original per-file loop body — Analyze does the heavy
		// recursive work and is intentionally serialized; parsing is the
		// part that benefited from parallelism above.
		{
			res, err := a.analyzeFile(entry.parsed.Docs, entry.parsed.Native, entry.nf, filePath)
			if ie := asInternal(err); ie != nil {
				return nil, ie
			}
			drop(err, filePath)
			if err == nil {
				if pkgAST.PackageName == "" {
					pkgAST.PackageName = res.PackageName
				} else if pkgAST.PackageName != res.PackageName {
					// Mirror the explicit --package-files path (line ~308) which
					// already raises CodeDuplicatePackageName for the same
					// condition. The auto-discovery walk had been emitting an
					// uncoded fmt.Errorf; both paths now produce the same code
					// so tools and CI can match on a single identifier.
					return nil, galaerr.NewCodedSemanticError(
						galaerr.CodeDuplicatePackageName,
						0, 0,
						fmt.Sprintf("multiple package names in directory %s: %s and %s", dirPath, pkgAST.PackageName, res.PackageName),
						"use the same package name across all sibling .gala files, or move the file to a different directory",
					)
				}
				// Called once per type, so answers are memoized per raw path.
				// A different base name cannot be the same file (bar a
				// cross-name symlink), so those skip resolution entirely.
				canonFile := a.paths.canonical(filePath)
				canonFileBase := filepath.Base(canonFile)
				matches := map[string]bool{filePath: true}
				sameAsFilePath := func(p string) bool {
					if p == "" {
						return false
					}
					m, ok := matches[p]
					if !ok {
						abs, _ := filepath.Abs(p)
						m = abs == canonFile || (filepath.Base(abs) == canonFileBase && a.paths.canonical(abs) == canonFile)
						matches[p] = m
					}
					return m
				}
				for typeName, newMeta := range res.Types {
					if !sameAsFilePath(newMeta.DefinedIn) {
						continue
					}
					if existingMeta, ok := pkgAST.Types[typeName]; ok {
						if hasTypeDefinition(existingMeta) && existingMeta.DefinedIn != "" && !sameAsFilePath(existingMeta.DefinedIn) {
							return nil, typeRedefinedError(newMeta.Name, res.PackageName,
								newMeta.Pos.Line, newMeta.Pos.Column,
								existingMeta.DefinedIn, filePath, existingMeta.Pos)
						}
					}
				}
				pkgAST.Merge(res)
				mergeOwnPackageVals(pkgAST, res, sameAsFilePath)
				// Merge does not carry a package's own embed vals.
				for name, typeName := range res.EmbedExports {
					setEntry(&pkgAST.EmbedExports, name, typeName)
				}
				scopes.addFile(canonFile, a.qualifiersFor(scanFileImportsNative(entry.nf.root.GalaNodeRef), res), res)
			}
		}
	}
	scopes.record(pkgAST, a.paths.canonical)
	// The ownership analysis's borrow summaries, for importers (see
	// internal/transpiler/ownership). They never change the generated Go.
	ownershipSummaries(pkgAST, candidatePaths, entries)

	// Scan .go files for exported symbols and type information.
	// Extract GoExports unconditionally. Even in mixed GALA+Go packages
	// we need to know the full set of exported Go-level symbols for
	// dot-import collision detection — otherwise facade packages that
	// re-export callables from another Go package via `var X = other.X`
	// (e.g. concurrent re-exporting go_interop's helpers) silently collide
	// at Go compile time instead of producing a clean GALA-level error.
	//
	// In mixed GALA+Go packages we deliberately *exclude* the GALA
	// transpiler's own output (told by its header, see genheader) from this
	// scan: those files are derivatives of the .gala source and contribute
	// the exact same symbols that already entered pkgAST.Types/Functions
	// through the GALA analyzer above. Re-extracting them here is at best
	// redundant and at worst actively harmful — a stale .gen.go left behind
	// after its .gala counterpart was moved/renamed (e.g. extracted into a
	// subpackage) would otherwise re-introduce a phantom export under the
	// parent package's name and trip the dot-import collision check when a
	// sibling subpackage re-exports the same symbol. Every other .go file is
	// scanned: hand-written ones, where facade-pattern `var X = other.X`
	// re-exports live, and a .gen.go another generator wrote (oapi-codegen,
	// stringer, …), whose types are the package's own.
	//
	// When no .gala source contributed metadata for this package (e.g., the
	// directory only contains .gen.go from a precompiled artifact), allow
	// the transpiler's output to participate so cross-module GoExports stay
	// populated.
	// All four maps must be empty: a func-only or alias-only .gala package
	// would otherwise fall through to includeGenerated=true and re-introduce
	// the phantom-export bug PR #237 fixed (B5).
	includeGenerated := len(pkgAST.Types) == 0 &&
		len(pkgAST.Functions) == 0 &&
		len(pkgAST.CompanionObjects) == 0 &&
		len(pkgAST.TypeAliases) == 0
	a.extractGoFileExports(files, dirPath, relPath, pkgAST, includeGenerated)
	// Always extract Go type information from .go files, even in mixed GALA+Go packages.
	// This ensures Go-defined functions and variables (e.g., concurrent.Spawn) are available
	// for type inference when GALA code calls them.
	goInfo := analyzeGoFilesMemo(dirPath, importPath, "", a.goSrcDirsFor(dirPath, "")).info
	if !goInfo.IsEmpty() {
		if pkgAST.GoTypeInfo == nil {
			pkgAST.GoTypeInfo = transpiler.NewGoTypeInfo()
		}
		pkgAST.GoTypeInfo.Merge(goInfo)
	}
	// Synthesize TypeMetadata entries for Go-defined struct types when no
	// .gala source contributed metadata for this package. This covers
	// pure-Go packages (e.g. a hand-written `bridge.go` exposing a generic
	// struct) so the transformer can lower constructor calls to struct
	// literals or `{}.Apply()` shapes rather than bare function-call form
	// that Go would interpret as a type conversion. In-repo packages with
	// .gala source are unaffected because their TypeMetadata is already
	// populated by the GALA analyzer.
	//
	// A prelude type a package with .gala source declares in Go (std's
	// EmbeddedFS) gets one too: it is named without an import, as the GALA
	// types of the prelude are, and is resolved through its metadata.
	if includeGenerated {
		synthesizeTypeMetadataFromGo(pkgAST, goInfo, nil)
	} else {
		synthesizeTypeMetadataFromGo(pkgAST, goInfo, func(qualName string) bool {
			name := simpleNameOf(qualName)
			info, ok := registry.Global.IsPreludeType(name)
			return ok && info.ImportPath == importPath && qualName == info.Name+"."+name
		})
	}

	// A package it imports met an internal error while it loaded: it has
	// none of that package's metadata, so it fails too, and is neither
	// cached nor kept as analyzed (see the deferred record above). Every
	// later analysis reaching the failing package through it fails as well.
	if !hadInternal && a.internalErr != nil {
		return nil, a.internalErr
	}

	// Store in disk cache for future processes. Only the package's OWN
	// metadata (types, functions, methods declared in this package) is
	// persisted — the direct import list is recorded separately so the
	// transitive type closure can be reconstructed at load time without
	// inflating each on-disk entry to N×M of the dependency graph. A package
	// with a file of its own left out is not stored: the entry would hold its
	// partial metadata without the error. One that is whole is, even when a
	// package it imports is partial: loading it reloads that package, which
	// brings its errors back (see rehydrateImports).
	if contentHash != "" && a.cache != nil && !dropped {
		a.cache.Put(relPath, contentHash, depsHash, pkgAST, directImports)
	}

	// Memoize for in-process reuse so the closure walker doesn't re-do the
	// disk-cache lookup + rehydrate dance the next time this package is
	// reached through a different import path.
	if a.pkgResultCache != nil {
		a.pkgResultCache[dirPath] = &pkgResultCacheEntry{
			pkgAST:        pkgAST,
			directImports: directImports,
		}
	}

	return pkgAST, nil
}

// mergeOwnPackageVals folds one file's exported package-level bindings into the
// package metadata, which importers read to unwrap `pkg.Name`. A binding's own
// file infers its type most completely, so its entry beats a sibling's view.
func mergeOwnPackageVals(pkgAST, res *transpiler.RichAST, isThisFile func(string) bool) {
	for name, pv := range res.PackageVals {
		if pv == nil || !ast.IsExported(name) {
			continue
		}
		if pkgAST.PackageVals == nil {
			pkgAST.PackageVals = make(map[string]*transpiler.PackageValMetadata)
		}
		if isThisFile(pv.DefinedIn) || transpiler.PreferPackageVal(pkgAST.PackageVals[name], pv) {
			pkgAST.PackageVals[name] = pv
		}
	}
}

// attributeTo returns err, the error of the file at filePath, with the file
// on each error it holds: stamped on a GALA error that has none, and named
// in the text of any other error, which has no place for it. An error that
// already has its file, a dependency's error an importer's file failed with,
// keeps it.
func attributeTo(err error, filePath string) error {
	var multi *galaerr.MultiError
	if errors.As(err, &multi) {
		errs := make([]error, len(multi.Errors))
		for i, e := range multi.Errors {
			errs[i] = attributeTo(e, filePath)
		}
		return &galaerr.MultiError{Errors: errs}
	}
	var ge galaerr.GalaError
	var fe *fileError
	switch {
	case errors.As(err, &fe):
		return err
	case !errors.As(err, &ge):
		return &fileError{file: filePath, err: err}
	}
	return galaerr.WithFilePath(err, filePath)
}

// fileError is an error of the file at file that has no place of its own
// for the file to be recorded in.
var _ error = (*fileError)(nil)

type fileError struct {
	file string
	err  error
}

func (e *fileError) Error() string { return e.file + ": " + e.err.Error() }
func (e *fileError) Unwrap() error { return e.err }

// storeAnalyzedPkg projects `importedAST` to its own-only form and records
// it in analyzedPkgs along with the direct imports needed to recover the
// transitive closure on demand. Returning the projection lets the caller
// substitute it for `importedAST` in subsequent richAST.Merge calls so the
// immediate Merge into the consumer is bounded by the package's own metadata
// rather than its full closure (the closure is reconstructed by walking
// directImports recursively — see mergeAnalyzedClosureAt).
//
// The projection shares Type/Function/Method pointers with `importedAST`
// (it filters keys, not data), so this is cheap and the caller's continued
// use of `importedAST` is safe.
func (a *galaAnalyzer) storeAnalyzedPkg(path string, importedAST *transpiler.RichAST) *transpiler.RichAST {
	if importedAST == nil {
		return nil
	}
	own := projectOwnRichAST(importedAST)
	a.analyzedPkgs[path] = own
	// A new entry can extend other packages' closures; a renamed projection
	// is made from one entry, so only path's go stale.
	a.closures = nil
	for memo := range a.renamedPkgs {
		if strings.HasPrefix(memo, path+"\x00") {
			delete(a.renamedPkgs, memo)
		}
	}
	if a.analyzedPkgImports != nil {
		a.analyzedPkgImports[path] = extractDirectGalaImports(importedAST)
	}
	return own
}

// mergeAnalyzedClosureAt walks the in-memory analyzedPkgs entry for `path`
// and recursively merges the own-only projections of all transitively-
// reachable GALA packages into `target`. This reconstructs, on demand, the
// type closure that was previously stored eagerly at every analyzedPkgs
// entry — except the closure now lives only in `target` (the consumer's
// richAST), so the analyzedPkgs cache stays small.
//
// `visited` deduplicates work within a single closure walk. It is allocated
// fresh per call site (one per direct import in the consumer's source file)
// because RichAST.Merge is idempotent under repeated visits — the COW guard
// at transpiler.go:124 short-circuits when the existing entry already has
// every method/field/sealed-variant the merged copy would contribute. An
// over-eager walk costs only map lookups, never data duplication.
//
// Returns the package name of `path` if known (so callers can populate
// target.Packages[path]).
func (a *galaAnalyzer) mergeAnalyzedClosureAt(target *transpiler.RichAST, path string, visited map[string]bool) string {
	if visited == nil || target == nil {
		return ""
	}
	if !visited[path] {
		a.keySharedNames(target, path)
	}
	return a.mergeClosure(target, path, visited)
}

// mergeClosure is mergeAnalyzedClosureAt once the packages of path's closure
// that share a name with another package target reaches are keyed.
func (a *galaAnalyzer) mergeClosure(target *transpiler.RichAST, path string, visited map[string]bool) string {
	if visited[path] {
		// Already merged in this walk — but caller may still want pkgName.
		if key, ok := target.PackageKeys[path]; ok {
			return key
		}
		if cached := a.analyzedPkgs[path]; cached != nil {
			return cached.PackageName
		}
		return ""
	}
	visited[path] = true
	cached := a.analyzedPkgs[path]
	if cached == nil {
		return ""
	}
	src := cached
	if renames := a.viewRenames(target, path); len(renames) > 0 {
		src = a.renamedPkg(path, cached, renames)
	}
	target.Merge(src)
	target.AddImportedVals(path, src.PackageVals)
	target.AddImportedEmbedVals(path, src.EmbedExports)
	a.addReachedGo(target, path, cached)
	for _, imp := range a.analyzedPkgImports[path] {
		if imp == "" || imp == path {
			continue
		}
		impPkg := a.mergeClosure(target, imp, visited)
		if impPkg != "" && impPkg != "main" && impPkg != "test" {
			if target.Packages == nil {
				target.Packages = make(map[string]string)
			}
			if _, ok := target.Packages[imp]; !ok {
				target.Packages[imp] = impPkg
			}
		}
	}
	return src.PackageName
}

// keySharedNames keys, in target, every package of path's closure that
// shares its name with another package target reaches: the package target
// is, another package of the closure, or one target already holds. One merged
// under its name before is keyed in place. The package target is keeps its
// name. Keys are settled for the whole closure before any of it is merged,
// so a package's names are known when it is (see viewRenames).
func (a *galaAnalyzer) keySharedNames(target *transpiler.RichAST, path string) {
	byName := make(map[string][]string)
	for _, q := range a.closureOf(path) {
		name := a.analyzedPkgs[q].PackageName
		if name == "" || name == "main" || name == "test" || q == target.OwnImportPath {
			continue
		}
		if _, keyed := target.PackageKeys[q]; keyed || target.MergedPackages[name] == q {
			continue
		}
		byName[name] = append(byName[name], q)
	}
	for name, paths := range byName {
		merged, wasMerged := target.MergedPackages[name]
		if len(paths) == 1 && !wasMerged && name != target.PackageName && !hasKeyedPackage(target, name) {
			setEntry(&target.MergedPackages, name, paths[0])
			continue
		}
		if wasMerged {
			key := transpiler.PackageKey(name, merged)
			target.RenamePackagesIn(map[string]string{name: key})
			setEntry(&target.PackageKeys, merged, key)
			delete(target.MergedPackages, name)
		}
		for _, q := range paths {
			setEntry(&target.PackageKeys, q, transpiler.PackageKey(name, q))
		}
	}
}

// recordImportAliases records in richAST.ImportAliases the GALA package each
// alias of the file's import table q names (e.g., import im "path/to/pkg" →
// im → the package's name). A keyed package (see transpiler.PackageKey) is
// recorded under the name it binds even without an alias: its name alone
// does not tell it from another package of that name.
func recordImportAliases(richAST *transpiler.RichAST, q fileQualifiers) {
	for name, b := range q.named {
		keyed := transpiler.PackageKeyName(b.PkgName, b.Path) != b.PkgName
		if b.IsGala && (b.Alias == name || keyed) && b.PkgName != "" {
			setEntry(&richAST.ImportAliases, name, b.PkgName)
		}
	}
}

// hasKeyedPackage reports whether target keys a package named name.
func hasKeyedPackage(target *transpiler.RichAST, name string) bool {
	for path, key := range target.PackageKeys {
		if transpiler.PackageKeyName(key, path) == name {
			return true
		}
	}
	return false
}

// viewRenames returns the renames that record the package at p as target
// does: each name p's metadata uses for a package target keys, mapped to its
// key. A name means, to p, p itself or the one package of that name in p's
// closure; a package of a name the closure holds more than once is keyed in
// p's metadata already (by the same key: see transpiler.PackageKey).
func (a *galaAnalyzer) viewRenames(target *transpiler.RichAST, p string) map[string]string {
	if len(target.PackageKeys) == 0 {
		return nil
	}
	closure := a.closureOf(p)
	count := make(map[string]int, len(closure))
	for _, q := range closure {
		count[a.analyzedPkgs[q].PackageName]++
	}
	var renames map[string]string
	for _, q := range closure {
		name := a.analyzedPkgs[q].PackageName
		if key, keyed := target.PackageKeys[q]; keyed && (q == p || count[name] == 1) {
			setEntry(&renames, name, key)
		}
	}
	return renames
}

// closureOf returns the analyzed packages p reaches through its GALA
// imports, p first.
func (a *galaAnalyzer) closureOf(p string) []string {
	if c, ok := a.closures[p]; ok {
		return c
	}
	var out []string
	seen := map[string]bool{p: true}
	for queue := []string{p}; len(queue) > 0; queue = queue[1:] {
		q := queue[0]
		if a.analyzedPkgs[q] == nil {
			continue
		}
		out = append(out, q)
		for _, imp := range a.analyzedPkgImports[q] {
			if imp != "" && !seen[imp] {
				seen[imp] = true
				queue = append(queue, imp)
			}
		}
	}
	setEntry(&a.closures, p, out)
	return out
}

// renamedPkg returns the analyzedPkgs entry pkg of path with renames applied
// (see transpiler.RichAST.RenamePackages), built once per renames.
func (a *galaAnalyzer) renamedPkg(path string, pkg *transpiler.RichAST, renames map[string]string) *transpiler.RichAST {
	names := make([]string, 0, len(renames))
	for from, to := range renames {
		names = append(names, from+"="+to)
	}
	sort.Strings(names)
	memo := path + "\x00" + strings.Join(names, ",")
	if renamed, ok := a.renamedPkgs[memo]; ok {
		return renamed
	}
	renamed := pkg.RenamePackages(renames)
	setEntry(&a.renamedPkgs, memo, renamed)
	return renamed
}

// setEntry sets (*m)[k] = v, making the map first if it is nil.
func setEntry[V any](m *map[string]V, k string, v V) {
	if *m == nil {
		*m = make(map[string]V)
	}
	(*m)[k] = v
}

// addQualifiedTypeAliases records the aliases a file of package pkgName
// declares under their qualified names (`clock.Millis`), the form an
// importer's types name them by. An importer resolves a field of an imported
// struct through them — the codec, for one, has to see that a `Millis` field
// is an int64. The bare keys cannot serve: they hold only the sibling files'
// aliases, so a one-file package would export none, and a bare key would
// clash with an importer's own alias of the same name. main cannot be
// imported, so its aliases are not recorded.
func addQualifiedTypeAliases(richAST *transpiler.RichAST, pkgName string, aliases map[string]transpiler.Type) {
	if pkgName == "" || pkgName == "main" || len(aliases) == 0 {
		return
	}
	if richAST.TypeAliases == nil {
		richAST.TypeAliases = make(map[string]transpiler.Type, len(aliases))
	}
	for name, underlying := range aliases {
		richAST.TypeAliases[pkgName+"."+name] = underlying
	}
}

// rehydrateImports re-merges the metadata of each direct import into the
// loaded own-only pkgAST. The recursion bottoms out at packages with no
// imports; cycle protection is handled by the analyzer's analyzedPkgs map
// (a placeholder nil entry blocks re-entry while a package is in progress).
//
// pkgPath is the path of the package being rehydrated and is excluded from
// its own import list as a defensive guard against pathological cycles
// where a serialized cache might list itself.
//
// Note: analyzedPkgs entries are themselves own-only projections (see
// projectOwnRichAST), so a single Merge of `analyzedPkgs[imp]` would only
// bring `imp`'s own types in. We use mergeAnalyzedClosureAt to walk the
// transitive closure and pull every reachable package's own metadata into
// pkgAST — this is the same closure walk that callers of analyzedPkgs use
// during a fresh Analyze, applied here to a disk-cache-hit pkgAST.
func (a *galaAnalyzer) rehydrateImports(pkgPath string, pkgAST *transpiler.RichAST, directImports []string) {
	if pkgAST == nil || len(directImports) == 0 {
		return
	}
	if pkgAST.Packages == nil {
		pkgAST.Packages = make(map[string]string)
	}
	visited := make(map[string]bool)
	// The pkgAST itself is own-only (loaded from disk cache); mark it visited
	// so the closure walk doesn't re-merge its own entries.
	visited[pkgPath] = true
	for _, imp := range directImports {
		if imp == "" || imp == pkgPath {
			continue
		}
		// Reuse the in-memory analyzedPkgs cache when possible — this
		// avoids redundant disk reads and keeps cycle detection simple.
		if cached, ok := a.analyzedPkgs[imp]; ok {
			if cached != nil {
				if name := a.mergeAnalyzedClosureAt(pkgAST, imp, visited); name != "" && name != "main" && name != "test" {
					pkgAST.Packages[imp] = name
				}
			}
			continue
		}

		// Determine whether this is a GALA package; non-GALA imports
		// (e.g. Go stdlib) don't have a pkgAST and are handled elsewhere.
		isInternalGala := strings.HasPrefix(imp, "martianoff/gala/")
		isExternalGala := a.resolver != nil && a.resolver.IsGalaPackage(imp)
		if !isInternalGala && !isExternalGala {
			continue
		}
		var relPath string
		if isInternalGala {
			relPath = strings.TrimPrefix(imp, "martianoff/gala/")
		} else {
			relPath = imp
		}

		// Mark as in-progress so a cycle through this import does not loop.
		a.analyzedPkgs[imp] = nil
		importedAST, err := a.analyzePackage(relPath, imp)
		if err != nil || importedAST == nil {
			continue
		}
		a.storeAnalyzedPkg(imp, importedAST)
		if name := a.mergeAnalyzedClosureAt(pkgAST, imp, visited); name != "" && name != "main" && name != "test" {
			pkgAST.Packages[imp] = name
		}
	}
}

// synthesizeTypeMetadataFromGo populates pkgAST.Types with TypeMetadata
// entries derived from Go type information (`pkgAST.GoTypeInfo`). It is
// intentionally narrow: a struct type becomes a TypeMetadata so the
// transformer can find its methods (e.g. Apply) and field names. Types
// that already have a TypeMetadata entry from a real .gala source are
// left untouched. only, when not nil, selects the types by their "pkg.Name" key.
//
// The synthesized metadata is the minimum required for the call dispatcher's
// gates (zero-arg Apply, generic Apply detection, struct-literal construction)
// to recognize the type. Field information is included so downstream callers
// that build composite literals from positional args still work.
func synthesizeTypeMetadataFromGo(pkgAST *transpiler.RichAST, goInfo *transpiler.GoTypeInfo, only func(qualName string) bool) {
	if goInfo == nil || len(goInfo.Types) == 0 {
		return
	}
	if pkgAST.Types == nil {
		pkgAST.Types = make(map[string]*transpiler.TypeMetadata)
	}
	for qualName, td := range goInfo.Types {
		if td == nil || td.Kind != "struct" || only != nil && !only(qualName) {
			continue
		}
		if _, exists := pkgAST.Types[qualName]; exists {
			continue
		}
		// Split "pkg.Name" into package and simple name. qualName is always
		// dotted ("pkg.Name") for entries originating from extractPackageInfo.
		dot := strings.LastIndex(qualName, ".")
		if dot < 0 {
			continue
		}
		pkgName := qualName[:dot]
		simpleName := qualName[dot+1:]

		methods := make(map[string]*transpiler.MethodMetadata, len(td.Methods))
		for mName, sig := range td.Methods {
			if sig == nil {
				continue
			}
			paramTypes := make([]transpiler.Type, 0, len(sig.Params))
			paramNames := make([]string, 0, len(sig.Params))
			for _, p := range sig.Params {
				paramTypes = append(paramTypes, p.Type)
				paramNames = append(paramNames, p.Name)
			}
			// A call of the method is a Go call: several results are one
			// GALA value, Try[T] for (T, error) and a Tuple for (A, B). One
			// that has no GALA value (an unresolved result, more than ten)
			// keeps its first result. One with no result is void.
			var retType transpiler.Type = transpiler.VoidType{}
			if value, several := transpiler.GoResultValueOf(sig.Returns); several && !value.Type.IsNil() {
				retType = value.Type
			} else if len(sig.Returns) > 0 {
				retType = sig.Returns[0]
			}
			methods[mName] = &transpiler.MethodMetadata{
				Name:            mName,
				Package:         pkgName,
				ParamTypes:      paramTypes,
				ParamNames:      paramNames,
				ReturnType:      retType,
				PointerReceiver: td.PointerMethods[mName],
				Variadic:        sig.IsVariadic,
				GoDeclared:      true,
			}
		}

		// Use the declaration-order slice captured during Go-type extraction
		// so positional composite literals match the field layout. Iterating
		// the Fields map directly is non-deterministic and produces wrong
		// codegen on platforms whose iteration order differs from the
		// struct's declared field order.
		var fieldNames []string
		if len(td.FieldOrder) > 0 {
			fieldNames = append(fieldNames, td.FieldOrder...)
		} else {
			// Fallback for callers that hand-build a GoTypeData without
			// setting FieldOrder. Sorts lexicographically so the result is
			// at least deterministic across runs.
			fieldNames = make([]string, 0, len(td.Fields))
			for fName := range td.Fields {
				fieldNames = append(fieldNames, fName)
			}
			sort.Strings(fieldNames)
		}

		// Derive ImmutFlags from each field type: a field whose Go type is
		// std.Immutable[T] (the wrapper produced by GALA codegen for `val`
		// struct fields) must be flagged immutable so downstream auto-unwrap
		// in comparisons like `t.Field == x` inserts the required `.Get()`.
		// Without this, cross-package access through a Go-only metadata
		// source emits `Immutable[T] == T` and Go rejects the comparison.
		// Such a field's recorded type is its value's type, T, as for one
		// read from GALA source: the literal wraps the value, and a read
		// unwraps it.
		immutFlags := make([]bool, len(fieldNames))
		fields := make(map[string]transpiler.Type, len(td.Fields))
		for fName, fType := range td.Fields {
			fields[fName] = fType
		}
		for i, fName := range fieldNames {
			if fType, ok := td.Fields[fName]; ok && transpiler.IsImmutableType(fType) {
				immutFlags[i] = true
				if gt, isGeneric := fType.(transpiler.GenericType); isGeneric && len(gt.Params) == 1 {
					fields[fName] = gt.Params[0]
				}
			}
		}

		pkgAST.Types[qualName] = &transpiler.TypeMetadata{
			Name:       simpleName,
			Package:    pkgName,
			Methods:    methods,
			Fields:     fields,
			FieldNames: fieldNames,
			ImmutFlags: immutFlags,
			TypeParams: td.TypeParams,
		}
	}
}

// hasTypeDefinition returns true if the TypeMetadata represents a full type definition
// (struct with fields or sealed type with variants), as opposed to a type entry that
// only has methods added from another file.
func hasTypeDefinition(meta *transpiler.TypeMetadata) bool {
	return len(meta.FieldNames) > 0 || (meta.IsSealed && len(meta.SealedVariants) > 0) || meta.IsOpaque
}

// isSameFile reports whether two paths refer to the same file, resolving
// symlinks without caching. Hot paths use galaAnalyzer.paths instead; see
// pathCache.sameFile for the rules.
func isSameFile(pathA, pathB string) bool {
	return (*pathCache)(nil).sameFile(pathA, pathB)
}

// canonicalPath returns path made absolute with its symlinks resolved, without
// caching. Hot paths use galaAnalyzer.paths instead; see pathCache.canonical.
func canonicalPath(path string) string {
	return (*pathCache)(nil).canonical(path)
}

// exportedGoNames returns the package name a Go source declares and the
// exported names its package-level declarations introduce: functions (not
// methods), types and aliases, vars and consts, in any form — plain, generic
// or grouped. It parses the source, so text in comments or strings does not
// count. Build constraints are not consulted: every file counts, as it did
// for the line scan this replaced, whatever platform, cgo setting or tag it
// needs.
func exportedGoNames(src string) (pkg string, names []string) {
	f, _ := goparser.ParseFile(token.NewFileSet(), "", src, goparser.SkipObjectResolution)
	if f == nil || f.Name == nil {
		return "", nil
	}
	add := func(id *ast.Ident) {
		if id != nil && id.IsExported() {
			names = append(names, id.Name)
		}
	}
	for _, decl := range f.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv == nil {
				add(d.Name)
			}
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.TypeSpec:
					add(s.Name)
				case *ast.ValueSpec:
					for _, id := range s.Names {
						add(id)
					}
				}
			}
		}
	}
	return f.Name.Name, names
}

// extractGoFileExports scans .go files in a directory for exported symbol names
// and stores them in pkgAST.GoExports (separate from Types/Functions so they
// don't interfere with type resolution). Used for dot-import clash detection,
// and as the Go side of a GALA package's type surface.
//
// includeGenerated controls whether files the GALA transpiler wrote contribute
// to the result. Pass true only when the package is consumed without GALA
// source (cross-module compiled artifacts); when false, they are skipped
// because their contents are duplicates of the .gala source already reflected
// in pkgAST.Types/Functions, and a stale one (left behind after its .gala
// counterpart was moved) would otherwise pollute GoExports with phantom
// symbols that the dot-import collision check would then flag. A .gen.go
// another generator wrote is part of the package and always counts.
func (a *galaAnalyzer) extractGoFileExports(files []os.FileInfo, dirPath, relPath string, pkgAST *transpiler.RichAST, includeGenerated bool) {
	var symbols []string
	seen := make(map[string]bool)

	for _, f := range files {
		if f.IsDir() || filepath.Ext(f.Name()) != ".go" || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		content, err := ioutil.ReadFile(filepath.Join(dirPath, f.Name()))
		if err != nil || (!includeGenerated && genheader.Stale(f.Name(), content)) {
			continue
		}
		pkg, names := exportedGoNames(string(content))
		if pkgAST.PackageName == "" && pkg != "" {
			pkgAST.PackageName = pkg
		}
		for _, name := range names {
			if !seen[name] {
				seen[name] = true
				symbols = append(symbols, name)
			}
		}
	}

	if len(symbols) > 0 {
		pkg := pkgAST.PackageName
		if pkg == "" {
			pkg = relPath // fallback
		}
		if pkgAST.GoExports == nil {
			pkgAST.GoExports = make(map[string][]string)
		}
		pkgAST.GoExports[pkg] = symbols
	}
}

// packageDeclSite is where one declaration of a package-level symbol was seen.
type packageDeclSite struct {
	file string
	pos  transpiler.SourcePos
}

// packageDecls records the methods and top-level functions declared by the
// files of the package under analysis, during a single Analyze call: the file
// being analyzed plus its sibling files.
//
// Only declarations parsed in this call are recorded. Entries that reached
// richAST some other way — merged from an imported package, restored from the
// analysis cache, or synthesized from Go metadata — are deliberately excluded:
// their DefinedIn paths can be spelled differently from the sources on disk
// (sandbox vs. source tree), and treating those as a second declaration would
// report a redefinition for a file that only declares the symbol once.
type packageDecls struct {
	// mainFile is the file Analyze was called on. Diagnostics are rendered
	// against this file, so a redefinition is only worth reporting when one
	// of the two declarations lives here — that is the only case where the
	// caret can point at real source.
	mainFile string
	methods  map[string]packageDeclSite
	funcs    map[string]packageDeclSite
	// receivers holds the methods whose receiver spells type arguments, for
	// renameReceiverTypeParams once every type of the package is known.
	receivers []receiverDecl
	// keywordlessFields holds the shorthand fields declared without `val` or
	// `var`, for markStoredAsDeclared once every alias is known.
	keywordlessFields []shorthandField
}

// shorthandField is the field at index of the shorthand struct meta
// describes, declared as type declared.
type shorthandField struct {
	meta     *transpiler.TypeMetadata
	index    int
	declared transpiler.Type
}

// recordShorthandField records field of the shorthand struct meta, declared
// as type declared, with `val` (hasVal) or `var` (hasVar) or neither, and
// queues one with no keyword for markStoredAsDeclared.
func (d *packageDecls) recordShorthandField(meta *transpiler.TypeMetadata, field string, declared transpiler.Type, hasVal, hasVar bool) {
	hasKeyword := hasVal || hasVar
	meta.Fields[field] = transpiler.ShorthandFieldType(declared, hasKeyword)
	meta.FieldNames = append(meta.FieldNames, field)
	meta.ImmutFlags = append(meta.ImmutFlags, !hasVar)
	meta.StoredAsDeclared = append(meta.StoredAsDeclared, false)
	if !hasKeyword {
		d.keywordlessFields = append(d.keywordlessFields, shorthandField{meta, len(meta.FieldNames) - 1, declared})
	}
}

// markStoredAsDeclared marks each queued field whose declared type is
// Immutable[T], or follows aliases (one step of aliasStep at a time) to it,
// as stored as declared, and records it as T: it is already immutable, and a
// construction passes its element.
func (d *packageDecls) markStoredAsDeclared(aliasStep func(transpiler.Type) (transpiler.Type, bool)) {
	for _, f := range d.keywordlessFields {
		if slices.Contains(f.meta.TypeParams, f.declared.String()) {
			continue // the struct's type parameter, not an alias it shadows
		}
		if elem, ok := transpiler.ImmutableElem(walkTypeChain(f.declared, aliasStep)); ok {
			f.meta.Fields[f.meta.FieldNames[f.index]] = elem
			f.meta.StoredAsDeclared[f.index] = true
		}
	}
}

// mainFileMethod is where the analyzed file declares the method key, the
// receiver type's metadata key and the method's name.
func (d *packageDecls) mainFileMethod(key string) (transpiler.SourcePos, bool) {
	site, ok := d.methods[key]
	return site.pos, ok && isSameFile(site.file, d.mainFile)
}

// receiverDecl is a method's metadata, the names its receiver gives its
// type's parameters, and the metadata key of that type.
type receiverDecl struct {
	meta      *transpiler.MethodMetadata
	recvNames []string
	typeKey   string
}

// recordReceiver queues meta, a method whose receiver names its type's
// parameters recvNames, for renameReceivers.
func (d *packageDecls) recordReceiver(meta *transpiler.MethodMetadata, recvNames []string, typeKey string) {
	if recvNames != nil {
		d.receivers = append(d.receivers, receiverDecl{meta, recvNames, typeKey})
	}
}

// renameReceivers gives each queued method's signature its type's parameter
// names (renameReceiverTypeParams). It runs after the sibling pass, so a
// receiver type declared in any file of the package is known.
func (d *packageDecls) renameReceivers(richAST *transpiler.RichAST) {
	for _, r := range d.receivers {
		if typeMeta, ok := richAST.Types[r.typeKey]; ok {
			renameReceiverTypeParams(r.meta, r.recvNames, typeMeta.TypeParams)
		}
	}
}

func newPackageDecls(mainFile string) *packageDecls {
	return &packageDecls{
		mainFile: mainFile,
		methods:  make(map[string]packageDeclSite),
		funcs:    make(map[string]packageDeclSite),
	}
}

// recordDeclSite registers a declaration of key at (file, pos) and returns the
// previous declaration when the symbol was already declared elsewhere in the
// package. The first declaration wins: a duplicate never overwrites the
// recorded site, so every later duplicate is reported against the same
// original.
//
// The very same declaration seen twice — the same position in the same file,
// which happens when a file is listed more than once among the package files,
// or is reachable under two path spellings — is not a duplicate.
func recordDeclSite(sites map[string]packageDeclSite, key, file string, pos transpiler.SourcePos) (packageDeclSite, bool) {
	prev, ok := sites[key]
	if !ok {
		sites[key] = packageDeclSite{file: file, pos: pos}
		return packageDeclSite{}, false
	}
	if prev.pos == pos && isSameFile(prev.file, file) {
		return packageDeclSite{}, false
	}
	return prev, true
}

// recordMethod registers a method declaration. key is the fully qualified
// receiver type plus the method name.
func (d *packageDecls) recordMethod(key, file string, pos transpiler.SourcePos) (packageDeclSite, bool) {
	return recordDeclSite(d.methods, key, file, pos)
}

// recordFunc registers a top-level function declaration.
func (d *packageDecls) recordFunc(key, file string, pos transpiler.SourcePos) (packageDeclSite, bool) {
	return recordDeclSite(d.funcs, key, file, pos)
}

// declSiteRef renders the location of the *other* declaration named by a
// redefinition diagnostic. The message is attached to a caret in errorFile,
// so a site in that same file is rendered as a bare line number and a site in
// another file carries the file name — never the file the caret is already
// pointing at, which would make the message self-referential.
func declSiteRef(otherFile, errorFile string, pos transpiler.SourcePos) string {
	if otherFile == "" || isSameFile(otherFile, errorFile) {
		if pos.Line > 0 {
			return fmt.Sprintf("line %d", pos.Line)
		}
		return "another declaration in this file"
	}
	if pos.Line > 0 {
		return fmt.Sprintf("%s:%d", otherFile, pos.Line)
	}
	return otherFile
}

// typeRedefinedError, methodRedefinedError and funcRedeclaredError build the
// GALA-E0011 / E0012 / E0027 diagnostics. Every site that reports a duplicate
// declaration goes through one of these, so the wording cannot drift between
// the same-file, cross-file and sibling paths that all raise the same code —
// docs/errors/GALA-E0011.md and GALA-E0012.md quote this output verbatim.
//
// line/column place the caret. (otherFile, otherPos) is the *other*
// declaration the message points at, spelled relative to errorFile — the file
// the diagnostic is rendered against — by declSiteRef.
func typeRedefinedError(typeName, pkgName string, line, column int, otherFile, errorFile string, otherPos transpiler.SourcePos) *galaerr.SemanticError {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeTypeRedefinition, line, column,
		fmt.Sprintf("type %q in package %q redefined (also declared at %s)",
			typeName, pkgName, declSiteRef(otherFile, errorFile, otherPos)),
		"remove the duplicate declaration or rename one of the types",
	)
}

func methodRedefinedError(methodName, baseType, pkgName string, line, column int, otherFile, errorFile string, otherPos transpiler.SourcePos) *galaerr.SemanticError {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeMethodRedefinition, line, column,
		fmt.Sprintf("method %q on type %q in package %q redefined (also declared at %s)",
			methodName, baseType, pkgName, declSiteRef(otherFile, errorFile, otherPos)),
		"remove the duplicate method or rename it",
	)
}

func funcRedeclaredError(funcName, pkgName string, line, column int, otherFile, errorFile string, otherPos transpiler.SourcePos) *galaerr.SemanticError {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeFunctionRedeclared, line, column,
		fmt.Sprintf("function %q in package %q redeclared (also declared at %s)",
			funcName, pkgName, declSiteRef(otherFile, errorFile, otherPos)),
		"remove the duplicate declaration or rename one of the functions",
	)
}

// siblingTypeRedefinedError builds the E0011 diagnostic for a type that a
// sibling file declares a second time. When the earlier declaration lives in
// the file being analyzed, the diagnostic is rendered against that file, with
// the caret on it, and the message names the sibling. Otherwise neither
// declaration is in that file: the diagnostic is rendered against the
// sibling, with the caret on its declaration, and the message names the
// earlier file. Either way the message points somewhere other than the caret.
//
// sibPath is the sibling's path as the caller spelled it, so the message
// quotes it the same way the build driver named the file rather than as an
// absolute path next to a relative caret.
func siblingTypeRedefinedError(typeName, pkgName string, existing *transpiler.TypeMetadata, sibPath string, sibPos transpiler.SourcePos, mainFile string) *galaerr.SemanticError {
	if isSameFile(existing.DefinedIn, mainFile) {
		return typeRedefinedError(typeName, pkgName, existing.Pos.Line, existing.Pos.Column, sibPath, mainFile, sibPos)
	}
	err := typeRedefinedError(typeName, pkgName, sibPos.Line, sibPos.Column, existing.DefinedIn, sibPath, existing.Pos)
	err.FilePath = sibPath
	return err
}

// siblingDeclSeen checks the entry richAST.Types[key] before the type
// typeName that the sibling at sibPath (shown as sibDisplay) declares at pos
// is collected into it, when declared says the entry holds a declaration
// whose file is recorded. Another file's is a redefinition. One the analyzed
// file's collection made, the sibling being that file under another
// spelling, already holds the declaration as the file now reads: seen is
// true, and the sibling skips it. Any other entry the declaration is
// collected into again, since an earlier collection or a cache load may hold
// an older form of it.
func (a *galaAnalyzer) siblingDeclSeen(richAST *transpiler.RichAST, key, typeName, pkgName string, declared func(*transpiler.TypeMetadata) bool,
	sibPath, sibDisplay string, pos transpiler.SourcePos, decls *packageDecls) (seen bool, err error) {
	existing, ok := richAST.Types[key]
	if !ok || existing.DefinedIn == "" || !declared(existing) {
		return false, nil
	}
	if !a.paths.sameFile(existing.DefinedIn, sibPath) {
		return false, siblingTypeRedefinedError(typeName, pkgName, existing, sibDisplay, pos, decls.mainFile)
	}
	return a.paths.sameFile(existing.DefinedIn, decls.mainFile), nil
}

// hasFields says whether meta records fields, as a struct, shorthand struct
// or sealed type does.
func hasFields(meta *transpiler.TypeMetadata) bool { return len(meta.FieldNames) > 0 }

// isSealedEntry says whether meta records a sealed type.
func isSealedEntry(meta *transpiler.TypeMetadata) bool { return meta.IsSealed }

// extractSiblingFullMetadata extracts full type metadata from a sibling .gala file.
// This includes struct fields, sealed types, shorthand structs, and all method/function
// signatures. Used for both --package-files mode and directory-discovered siblings
// to enable full cross-file type resolution.
//
// decls carries the declarations already seen for this package in this Analyze
// call, so a method or function that a sibling declares a second time is
// rejected here rather than silently overwriting — or being silently dropped
// by — the first declaration and reaching the Go compiler as "already
// declared".
//
// The sibling is read on its native tree (see extractSiblingDeclsNative).
func (a *galaAnalyzer) extractSiblingFullMetadata(sib pkgFile, sibQuals fileQualifiers, pkgName string, richAST *transpiler.RichAST, decls *packageDecls) error {
	// The sibling's declarations resolve against the sibling's own imports.
	outerQualifiers := a.currentQualifiers
	a.currentQualifiers = sibQuals
	defer func() { a.currentQualifiers = outerQualifiers }()
	// sibDisplay is how diagnostics name this sibling: the caller's spelling,
	// which matches how the caret path is printed for the file under
	// compilation. absSibPath stays the identity used for comparisons.
	sx := siblingExtraction{pkgName: pkgName, richAST: richAST, absSibPath: a.parsedFileCacheKey(sib.path), sibDisplay: sib.path, docs: sib.docs(), decls: decls}
	return a.extractSiblingDeclsNative(sib.nf, sx)
}

// siblingExtraction is what extractSiblingFullMetadata's reader of a
// sibling's declarations takes: the package, the RichAST it records into,
// the sibling's canonical path and its spelling for diagnostics, its doc
// comments, and the package's declarations seen so far.
type siblingExtraction struct {
	pkgName                string
	richAST                *transpiler.RichAST
	absSibPath, sibDisplay string
	docs                   galaparser.Docs
	decls                  *packageDecls
}

// defaultExprSpan is the source span of a parameter's default expression,
// captured while collecting metadata so a later validation error can point an
// exact caret at the offending default value. Columns are 0-based rune indices;
// endCol is exclusive.
type defaultExprSpan struct {
	line     int
	startCol int
	endCol   int
}

// validateDefaultParams checks that default parameter values follow the rules:
// 1. Parameters with defaults must come after all required parameters
// 2. Variadic parameters cannot have defaults
// 3. Default expression types must be compatible with parameter types (for literals)
//
// defaultSpans (optional, keyed by param index) carries each default
// expression's source span so the type-mismatch diagnostic can render an exact
// caret over the offending value.
//
// underlying (optional) sees through a declared type name to the type it is
// declared over, so a literal default for a parameter typed `Millis` (declared
// `type Millis int64`) or `time.Duration` is checked the way Go converts it: a
// numeric literal is a valid default for any type whose underlying type is
// numeric.
func validateDefaultParams(check pendingDefaultCheck, filePath string, underlying func(transpiler.Type) transpiler.Type) error {
	_ = filePath // filePath is retained for future use; position info now travels via the coded error
	funcMeta, line, column, defaultSpans := check.meta, check.line, check.col, check.spans
	if len(funcMeta.DefaultExprs) == 0 {
		return nil
	}
	// In parameter order, so the first mismatch reported is the same each
	// time.
	order := slices.Sorted(maps.Keys(funcMeta.DefaultExprs))
	if check.paramReadsOnly {
		for _, i := range order {
			if i >= len(funcMeta.ParamTypes) {
				continue
			}
			if got := paramReadTypeMismatch(funcMeta, i, strings.TrimSpace(funcMeta.DefaultExprs[i].Text)); got != "" {
				return defaultTypeMismatchError(funcMeta, i, got, funcMeta.ParamTypes[i].String(), line, column, defaultSpans)
			}
		}
		return nil
	}

	// Check ordering: once a default is seen, all subsequent params must have defaults (or be variadic)
	seenDefault := false
	for i := range funcMeta.ParamTypes {
		_, hasDefault := funcMeta.DefaultExprs[i]
		if hasDefault {
			seenDefault = true
		} else if seenDefault {
			paramName := ""
			if i < len(funcMeta.ParamNames) {
				paramName = funcMeta.ParamNames[i]
			}
			return galaerr.NewCodedSemanticError(
				galaerr.CodeParamMissingDefaultAfterDefault,
				line, column,
				fmt.Sprintf("parameter %q in %s has no default but follows a parameter with a default", paramName, funcMeta.Name),
				"move parameters with defaults to the end of the parameter list",
			)
		}
	}

	// Check literal type compatibility
	for _, i := range order {
		def := funcMeta.DefaultExprs[i]
		if i >= len(funcMeta.ParamTypes) {
			continue
		}
		paramType := funcMeta.ParamTypes[i].String()
		if paramType == "" || paramType == "<nil>" {
			continue
		}
		literalType := inferLiteralType(def.Text)
		if literalType == "" {
			// A default that is an earlier parameter is that parameter's
			// value, of its type: `z int64 = u` for a `u int` does not fit,
			// whatever the call passes for u (a constant included).
			if mismatch := paramReadTypeMismatch(funcMeta, i, strings.TrimSpace(def.Text)); mismatch != "" && !check.fields {
				return defaultTypeMismatchError(funcMeta, i, mismatch, paramType, line, column, defaultSpans)
			}
			continue // non-literal expression, can't validate statically
		}
		if !typesCompatibleForDefault(paramType, literalType) &&
			(underlying == nil || !typesCompatibleForDefault(underlying(funcMeta.ParamTypes[i]).String(), literalType)) {
			return defaultTypeMismatchError(funcMeta, i, literalType, paramType, line, column, defaultSpans)
		}
	}

	return nil
}

// paramReadTypeMismatch is the type of the earlier parameter text names, when
// the default of parameter i is exactly that parameter and both are
// predeclared types of different names (`z int64 = u` for a `u int`), and ""
// otherwise. Only predeclared types are compared: a default of an interface,
// named or generic type needs the type checker.
func paramReadTypeMismatch(funcMeta *transpiler.FunctionMetadata, i int, text string) string {
	want, ok := funcMeta.ParamTypes[i].(transpiler.BasicType)
	if !ok || !isConcretePredeclared(want.Name) {
		return ""
	}
	for j := 0; j < i && j < len(funcMeta.ParamNames) && j < len(funcMeta.ParamTypes); j++ {
		if funcMeta.ParamNames[j] != text {
			continue
		}
		got, ok := funcMeta.ParamTypes[j].(transpiler.BasicType)
		if !ok || !isConcretePredeclared(got.Name) || canonicalBasic(got.Name) == canonicalBasic(want.Name) {
			return ""
		}
		return got.Name
	}
	return ""
}

// isConcretePredeclared reports whether name is a predeclared type a value
// converts to only by conversion: not `any` or `error`, which are interfaces.
func isConcretePredeclared(name string) bool {
	return transpiler.IsPrimitiveType(name) && name != "any" && name != "error"
}

// canonicalBasic is name with Go's predeclared aliases resolved: byte is
// uint8 and rune is int32.
func canonicalBasic(name string) string {
	switch name {
	case "byte":
		return "uint8"
	case "rune":
		return "int32"
	}
	return name
}

// defaultTypeMismatchError is GALA-E0014 for the default of parameter i of
// funcMeta, of type got where want is declared: at the default expression,
// with an exact caret span, when its position was captured, and at the
// declaration's start (line:column) otherwise.
func defaultTypeMismatchError(funcMeta *transpiler.FunctionMetadata, i int, got, want string, line, column int, defaultSpans map[int]defaultExprSpan) error {
	paramName := ""
	if i < len(funcMeta.ParamNames) {
		paramName = funcMeta.ParamNames[i]
	}
	derr := galaerr.NewCodedSemanticError(
		galaerr.CodeParamDefaultTypeMismatch,
		line, column,
		fmt.Sprintf("default for parameter %q has type %s, expected %s", paramName, got, want),
		"fix the default expression or change the parameter type",
	)
	if sp, ok := defaultSpans[i]; ok && sp.line > 0 {
		derr.Line = sp.line
		derr.Column = sp.startCol
		derr = derr.WithSpan(sp.endCol)
	}
	return derr
}

// aliasStep returns a resolver that follows a type one alias declaration
// further, through this file's own aliases (local) and those of its siblings
// and imports, instantiating a generic alias with the type's arguments.
// Unlike declaredTypeUnderlying it never sees through an opaque or a Go
// named type, which are distinct types.
func aliasStep(local map[string]transpiler.Type, pkgName string, richAST *transpiler.RichAST) func(transpiler.Type) (transpiler.Type, bool) {
	ownPrefix := pkgName + "."
	return func(typ transpiler.Type) (transpiler.Type, bool) {
		if typ == nil || typ.IsNil() {
			return nil, false
		}
		var args []transpiler.Type
		if gt, ok := typ.(transpiler.GenericType); ok {
			typ, args = gt.Base, gt.Params
		}
		name := typ.BaseName()
		for _, key := range []string{name, strings.TrimPrefix(name, ownPrefix)} {
			target, ok := lookupAlias(local, richAST, key)
			if !ok {
				continue
			}
			var params []string
			if meta := richAST.Types[key]; meta != nil {
				params = meta.TypeParams
			} else if meta := richAST.Types[ownPrefix+key]; meta != nil {
				params = meta.TypeParams
			}
			if len(params) != len(args) {
				return nil, false
			}
			subst := make(map[string]transpiler.Type, len(params))
			for i, p := range params {
				subst[p] = args[i]
			}
			return transpiler.SubstituteTypeParams(target, subst), true
		}
		return nil, false
	}
}

// lookupAlias returns the target of the alias named name: one this file
// declares (local), or one of its siblings or imports.
func lookupAlias(local map[string]transpiler.Type, richAST *transpiler.RichAST, name string) (transpiler.Type, bool) {
	if next, ok := local[name]; ok {
		return next, true
	}
	if next, ok := richAST.TypeAliases[name]; ok && !next.IsNil() {
		return next, true
	}
	return nil, false
}

// walkTypeChain follows typ through step until step stops. The hop bound
// stops a chain that refers back to itself.
func walkTypeChain(typ transpiler.Type, step func(transpiler.Type) (transpiler.Type, bool)) transpiler.Type {
	for hop := 0; hop < 16; hop++ {
		next, ok := step(typ)
		if !ok || next.String() == typ.String() {
			break
		}
		typ = next
	}
	return typ
}

// declaredTypeUnderlying returns a resolver that follows a named type to the
// type it is declared over: a `type Millis int64` of this file or a sibling
// (through alias chains), or a Go named type such as `time.Duration`. Types it
// cannot see through are returned unchanged. local holds this file's own
// aliases (fileTypeAliasesNative): richAST.TypeAliases keys them only by qualified
// name, and holds the siblings' under their bare names.
func (a *galaAnalyzer) declaredTypeUnderlying(local map[string]transpiler.Type, pkgName string, richAST *transpiler.RichAST) func(transpiler.Type) transpiler.Type {
	declared := func(name string) (transpiler.Type, bool) {
		if next, ok := lookupAlias(local, richAST, name); ok {
			return next, true
		}
		// An opaque type is distinct, but an untyped constant default fits
		// it as it fits its underlying type.
		key := name
		if pkgName != "" && pkgName != "main" && pkgName != "test" {
			key = pkgName + "." + name
		}
		if u, ok := richAST.Types[key].OpaqueUnderlying(); ok {
			return u, true
		}
		return nil, false
	}
	step := func(typ transpiler.Type) (transpiler.Type, bool) {
		// A bare declared name (`Millis`) resolves to a BasicType carrying it.
		if basic, ok := typ.(transpiler.BasicType); ok {
			return declared(basic.Name)
		}
		named, ok := typ.(transpiler.NamedType)
		if !ok {
			return typ, false
		}
		if named.Package == "" || named.Package == pkgName {
			return declared(named.Name)
		}
		if u, ok := richAST.Types[named.Package+"."+named.Name].OpaqueUnderlying(); ok {
			return u, true
		}
		if richAST.GoTypeInfo != nil {
			if td := richAST.GoTypeInfo.GetTypeData(named.Package + "." + named.Name); td != nil && td.Underlying != nil {
				return td.Underlying, true
			}
		}
		return typ, false
	}
	return func(typ transpiler.Type) transpiler.Type { return walkTypeChain(typ, step) }
}

// signedNumberType is the type of an initializer that is not a single
// operand, by its text: of those, only a signed number literal is
// recognised.
func signedNumberType(text string) transpiler.Type {
	if typ := numericLiteralType(text); typ != "" {
		return transpiler.BasicType{Name: typ}
	}
	return transpiler.NilType{}
}

// packageValOperand is the binding or callee an initializer names.
type packageValOperand struct {
	name string
	// importPath and pkg are the package a qualifier names, with the
	// package's name (else the qualifier as written, so never empty); both
	// empty for an unqualified name.
	importPath, pkg string
}

// qualified reports whether op is a qualified name: the initializer's first
// suffix is the selector naming it, so only the suffixes after that one
// apply to it.
func (op packageValOperand) qualified() bool { return op.pkg != "" }

// packageValOperand is the operand an initializer names, from name, the
// identifier it starts from, and sel, the selector of its first suffix, if
// any (`name.sel`). A name that is a qualifier of the file's imports
// (a.currentQualifiers) names sel in that package; ok is false when sel
// follows a name that is no qualifier.
func (a *galaAnalyzer) packageValOperand(name, sel string) (packageValOperand, bool) {
	if sel == "" {
		return packageValOperand{name: name}, true
	}
	b, ok := a.currentQualifiers.named[name]
	if !ok {
		return packageValOperand{}, false
	}
	pkg := b.PkgName
	if pkg == "" {
		pkg = name
	}
	return packageValOperand{name: sel, importPath: b.Path, pkg: pkg}, true
}

// packageValRefMeta is the record of the package-level binding op names, nil
// when none is recorded.
func packageValRefMeta(op packageValOperand, richAST *transpiler.RichAST) *transpiler.PackageValMetadata {
	if op.importPath != "" {
		return richAST.ImportedVals[op.importPath][op.name]
	}
	return richAST.PackageVals[op.name]
}

// packageValCallType is the type of a call of op, a constructor or function,
// with args arguments.
func (a *galaAnalyzer) packageValCallType(op packageValOperand, args int, pkgName string, richAST *transpiler.RichAST) transpiler.Type {
	name, pkg := op.name, op.pkg
	key := name
	if pkg != "" {
		key = pkg + "." + name
	} else if pkgName != "" && pkgName != "main" && pkgName != "test" {
		key = pkgName + "." + name
	}
	if meta := richAST.Types[key]; meta != nil {
		if len(meta.TypeParams) > 0 {
			return transpiler.NilType{}
		}
		// Mirror the transformer's constructor dispatch
		// (tryTransformCompanionApplyOrStructCtor): a positional struct literal
		// when the arguments match the fields — unless the type is a sealed
		// parent with an Apply, or those fields are private to another package —
		// and otherwise its Apply (a sealed case's companion, or the struct's
		// own). Without an Apply, private fields leave the call unlowered. A
		// sealed parent without an Apply is typed as itself here; the
		// transformer reports any call of one as GALA-E0043.
		apply := meta.Methods["Apply"]
		fields := len(meta.FieldNames)
		private := transformer.PositionalCtorUnavailable(meta, pkgName, meta.FieldNames, args)
		literal := fields > 0 && args > 0 && args == fields && !(meta.IsSealed && apply != nil) && !private
		switch {
		case apply != nil && !literal:
			if len(apply.TypeParams) > 0 {
				return transpiler.NilType{}
			}
			return knownType(apply.ReturnType)
		case apply != nil || (!private && (fields > 0 || args == 0)):
			if pkg != "" {
				return transpiler.NamedType{Package: pkg, Name: name}
			}
			return a.resolveTypeWithParams(name, pkgName, nil)
		case pkg == "" && args == 1 && fields == 0 && richAST.OwnGoTypes[name]:
			// A Go conversion to a type of the package's own .go files that
			// GALA gives methods (the transformer's ownGoTypeConversion).
			return a.resolveTypeWithParams(name, pkgName, nil)
		}
		return transpiler.NilType{}
	}
	if fn := richAST.Functions[key]; fn != nil && len(fn.TypeParams) == 0 {
		return knownType(fn.ReturnType)
	}
	return transpiler.NilType{}
}

// knownType returns t, or NilType when t is unknown or void.
func knownType(t transpiler.Type) transpiler.Type {
	if !transpiler.HasResult(t) {
		return transpiler.NilType{}
	}
	return t
}

// inferLiteralType returns the type of a literal expression, or "" if not a literal.
func inferLiteralType(expr string) string {
	if expr == "true" || expr == "false" {
		return "bool"
	}
	if expr == "nil" {
		return "" // nil is compatible with many types
	}
	if len(expr) >= 2 && expr[0] == '"' && expr[len(expr)-1] == '"' {
		return "string"
	}
	if len(expr) >= 2 && expr[0] == '\'' && expr[len(expr)-1] == '\'' {
		return "rune"
	}
	return numericLiteralType(expr)
}

// Numeric literals with an optional sign, as gala.g4's INT_LIT and FLOAT_LIT
// lex them.
var (
	intLiteral   = regexp.MustCompile(`^[+-]?(0[xX][0-9a-fA-F]+|0[bB][01]+|0[oO][0-7]+|[0-9]+)$`)
	floatLiteral = regexp.MustCompile(`^[+-]?([0-9]+\.[0-9]*([eE][+-]?[0-9]+)?|\.[0-9]+([eE][+-]?[0-9]+)?|[0-9]+[eE][+-]?[0-9]+)$`)
)

// numericLiteralType is the type of s when s is a numeric literal with an
// optional sign, "int" or "float64", and "" otherwise. It reads s as the
// lexer does: an identifier is no literal, even one named like an exponent
// (`E+1`), and a hex digit E is no exponent (`0xE`).
func numericLiteralType(s string) string {
	switch {
	case intLiteral.MatchString(s):
		return "int"
	case floatLiteral.MatchString(s):
		return "float64"
	}
	return ""
}

// typesCompatibleForDefault checks if a literal type is compatible with a parameter type.
func typesCompatibleForDefault(paramType, literalType string) bool {
	if paramType == literalType {
		return true
	}
	// Numeric widening, as Go converts an untyped constant: an int literal
	// can be used for any integer, float or complex type
	if literalType == "int" {
		switch paramType {
		case "int", "int8", "int16", "int32", "int64",
			"uint", "uint8", "uint16", "uint32", "uint64", "uintptr",
			"float32", "float64", "complex64", "complex128", "byte", "rune":
			return true
		}
	}
	// and a float literal for any float or complex type.
	if literalType == "float64" {
		switch paramType {
		case "float32", "float64", "complex64", "complex128":
			return true
		}
	}
	// any accepts everything
	if paramType == "any" || paramType == "interface{}" {
		return true
	}
	return false
}

var _ transpiler.Analyzer = (*galaAnalyzer)(nil)

// parseFileEntry reads and parses a .gala file and reads its package clause,
// caching the result on the analyzer keyed by canonical absolute path. Cache
// entries are invalidated when the file's mtime or size changes between
// calls. It is nil for a file that cannot be read or has no package clause,
// an entry with syntaxErr set for one that does not parse, syntaxErr being
// its syntax error stamped with the file's path, and an entry with
// internalErr set for one whose clean parse has no native tree.
// The caller decides whether a syntax error is fatal (see Analyze's
// siblingSyntaxErrs); an internal error always is.
//
// Used by the explicit-package-files branch in Analyze (to amortize
// sibling parsing across BatchAnalyzer calls) and by analyzePackage (so
// when the same project files were just parsed during sibling discovery,
// the import-resolution pass does not redo the work).
func (a *galaAnalyzer) parseFileEntry(path string) *parsedFileEntry {
	canonPath := a.parsedFileCacheKey(path)
	info, err := os.Stat(canonPath)
	if err != nil {
		return nil
	}
	if a.parsedFileCache != nil {
		a.parsedFileCacheMu.Lock()
		entry, ok := a.parsedFileCache[canonPath]
		if ok {
			if entry.mtime.Equal(info.ModTime()) && entry.size == info.Size() {
				a.parsedFileCacheMu.Unlock()
				return entry
			}
			delete(a.parsedFileCache, canonPath)
		}
		a.parsedFileCacheMu.Unlock()
	}
	content, err := ioutil.ReadFile(canonPath)
	if err != nil {
		return nil
	}
	parsed := a.parser.ParseFile(string(content))
	if err := parsed.Err(); err != nil {
		return a.cacheParsedFile(canonPath, &parsedFileEntry{syntaxErr: galaerr.WithFilePath(err, path), mtime: info.ModTime(), size: info.Size()})
	}
	// Trimmed here, on the goroutine that parsed it (parseFilesConcurrent),
	// rather than by its first reader: every reader takes the native tree
	// (see parser.Parsed.Native). A clean parse without one is a parser bug,
	// which no reader can work around: every reader fails with it, as an
	// internal error (not as the file's syntax error). The entry keeps the
	// native tree, trimmed (Native.TreeOnly) before the cache shares it, as
	// the cache keeps the entry for the life of a build worker.
	kept := parsed.CleanNative().TreeOnly()
	// The handle, not kept, which is nil when there is no tree: its error
	// says why.
	nf, err := nativeFileOf(parsed.CleanNative())
	if err != nil {
		return a.cacheParsedFile(canonPath, &parsedFileEntry{internalErr: &InternalError{File: path, Err: err}, mtime: info.ModTime(), size: info.Size()})
	}
	clause := nf.root.PackageClause()
	name := clause.Identifier()
	if !clause.Ok() || !name.Ok() {
		return nil
	}
	return a.cacheParsedFile(canonPath, &parsedFileEntry{
		parsed:  &galaparser.Parsed{Docs: parsed.Docs, Native: kept},
		nf:      nf,
		pkgName: galaparser.NativeText(name.GalaNodeRef),
		pkgPos:  nativePos(clause.GalaNodeRef),
		mtime:   info.ModTime(),
		size:    info.Size(),
	})
}

// cacheParsedFile records a parse result in parsedFileCache, when the analyzer
// keeps one, and returns the entry the cache holds for the file. That is an
// entry of the same file version cached meanwhile by another analysis
// sharing the cache (see ParsedFiles), when there is one, so that every
// analysis sharing the cache reads one parse of each file version.
func (a *galaAnalyzer) cacheParsedFile(canonPath string, entry *parsedFileEntry) *parsedFileEntry {
	if a.parsedFileCache == nil {
		return entry
	}
	a.parsedFileCacheMu.Lock()
	defer a.parsedFileCacheMu.Unlock()
	if old, ok := a.parsedFileCache[canonPath]; ok && old.mtime.Equal(entry.mtime) && old.size == entry.size {
		return old
	}
	a.parsedFileCache[canonPath] = entry
	return entry
}

// addFieldDoc records a struct field's doc comment, allocating the map on first
// use. A blank doc is dropped rather than stored, so FieldDocs holds only fields
// that are actually documented.
func addFieldDoc(meta *transpiler.TypeMetadata, fieldName, doc string) {
	if doc == "" {
		return
	}
	if meta.FieldDocs == nil {
		meta.FieldDocs = make(map[string]string)
	}
	meta.FieldDocs[fieldName] = doc
}

// parsedFileCacheKey derives the parsedFileCache key for a path.
func (a *galaAnalyzer) parsedFileCacheKey(path string) string {
	canonPath, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return canonPath
}

// parseFile is the parse of path (parseFileEntry), or its syntax error or
// InternalError: no entry for a file that does not parse or has no native tree, nor for
// one that cannot be read or has no package clause.
func (a *galaAnalyzer) parseFile(path string) (*parsedFileEntry, error) {
	entry := a.parseFileEntry(path)
	switch {
	case entry == nil:
		return nil, nil
	case entry.internalErr != nil:
		return nil, entry.internalErr
	case entry.syntaxErr != nil:
		return nil, entry.syntaxErr
	}
	return entry, nil
}

// parseFilesConcurrent parses the given paths in parallel, populating
// parsedFileCache for each one. Files already in the cache (and still
// fresh per mtime+size) are returned without re-parsing — same staleness
// rule as parseFileEntry. Files that fail to parse, fail to stat, or
// lack a package clause are returned with no entry at the matching
// index, so callers keep their slice-position semantics; the second
// result holds, at the same index, the syntax error of a file that did
// not parse.
//
// Concurrency: every parse builds its own tokens and tree, but galop's
// generated parser shares its prediction DFA caches across all parses, on
// whatever goroutine, through package-level state it synchronises itself.
// parsedFileCache reads and writes go through parsedFileCacheMu, taken
// inside parseFileEntry and cacheParsedFile.
//
// Because the failure mode is a low-rate heisenbug that surfaces as a
// panic blamed on whichever file a worker happened to hold, this path is
// covered by race-detector tests rather than by reasoning alone:
// TestParseConcurrentStress in internal/parser and
// TestConcurrentSiblingParse in this package. The `race` job in
// .github/workflows/test.yml runs them under -race on every PR.
//
// Parallelism is capped at min(len(paths), GOMAXPROCS) to avoid
// over-saturating small CI runners (ubuntu-latest = 4 vCPU). For the
// common 5-file package this means 4 parses run concurrently and the
// last one queues — still ~4× faster than the sequential loop on the
// cold path that previously dominated `analyze` time.
func (a *galaAnalyzer) parseFilesConcurrent(paths []string) ([]*parsedFileEntry, []error) {
	out := make([]*parsedFileEntry, len(paths))
	errs := make([]error, len(paths))
	if len(paths) == 0 {
		return out, errs
	}
	if len(paths) == 1 {
		out[0], errs[0] = a.parseFile(paths[0])
		return out, errs
	}
	workers := runtime.GOMAXPROCS(0)
	if workers > len(paths) {
		workers = len(paths)
	}
	if workers < 1 {
		workers = 1
	}
	idxCh := make(chan int, len(paths))
	for i := range paths {
		idxCh <- i
	}
	close(idxCh)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range idxCh {
				out[i], errs[i] = a.parseFile(paths[i])
			}
		}()
	}
	wg.Wait()
	return out, errs
}

// lookupSiblingCache returns the parsed siblings from the in-memory cache,
// filtered for the current file, whether there are any (a miss when not, so
// the caller can fall through to a fresh scan), and the syntax errors of the
// siblings that do not parse. Returns a non-nil error when a cached entry
// surfaces a still-relevant GALA-E0010 package-name mismatch; the caller
// propagates the error.
//
// Validity check: compare the cached dirSize (.gala file count at
// capture time) against the current ReadDir count. A mismatch drops
// the entry as stale. This is cheap compared to re-parsing and covers
// the common mutation modes (file added/removed). A sibling that did not
// parse is re-checked through parseFileEntry (mtime+size), so fixing it
// drops the entry too: its parse is not in it.
func (a *galaAnalyzer) lookupSiblingCache(canonDir, dirPath, filePath, pkgName string) ([]pkgFile, bool, []error, error) {
	entry, ok := a.siblingTreeCache[canonDir]
	if !ok {
		return nil, false, nil, nil
	}
	stale := func() ([]pkgFile, bool, []error, error) {
		delete(a.siblingTreeCache, canonDir)
		delete(a.checkedDirs, canonDir)
		return nil, false, nil, nil
	}
	// Revalidate: if the directory's .gala count changed, invalidate.
	files, err := ioutil.ReadDir(dirPath)
	if err != nil {
		return nil, false, nil, nil
	}
	count := 0
	for _, f := range files {
		if !f.IsDir() && filepath.Ext(f.Name()) == ".gala" {
			count++
		}
	}
	if count != entry.dirSize {
		return stale()
	}
	var syntaxErrs []error
	for _, path := range entry.failed {
		_, perr := a.parseFile(path)
		if perr == nil {
			return stale()
		}
		if a.seesSibling(path, filePath) {
			if ie := asInternal(perr); ie != nil {
				return nil, false, nil, ie
			}
			syntaxErrs = append(syntaxErrs, perr)
		}
	}
	siblings, err := a.filterSiblingsForCurrentFile(entry.files, filePath, pkgName, dirPath)
	return siblings, len(siblings) > 0, syntaxErrs, err
}

// seesSibling reports whether the analysis of filePath takes in the package
// file at path: not when it is filePath itself, nor a test file seen from a
// file that is not one (the same rule filterSiblingsForCurrentFile applies to
// the siblings that parse).
func (a *galaAnalyzer) seesSibling(path, filePath string) bool {
	if a.paths.sameFile(path, filePath) {
		return false
	}
	return !strings.HasSuffix(path, "_test.gala") || strings.HasSuffix(filePath, "_test.gala")
}

// filterSiblingsForCurrentFile applies per-Analyze filters to a set of
// pre-parsed siblings: excludes the current file (via symlink-aware
// isSameFile), enforces the package-name contract (with Go-style
// `_test.gala` relaxation), and drops test files from non-test callers.
//
// Mirrors the filtering logic that previously lived inline in the
// directory-discovery loop; extracting it lets both the cache-hit path
// and the cache-miss path share the same rules.
func (a *galaAnalyzer) filterSiblingsForCurrentFile(files []pkgFile, filePath, pkgName, dirPath string) ([]pkgFile, error) {
	currentIsTest := strings.HasSuffix(filePath, "_test.gala")
	var out []pkgFile
	for _, f := range files {
		if a.paths.sameFile(f.path, filePath) {
			continue
		}
		siblingIsTest := strings.HasSuffix(f.path, "_test.gala")
		if f.pkgName != pkgName && !(siblingIsTest || currentIsTest) {
			return nil, galaerr.NewCodedSemanticError(
				galaerr.CodeDuplicatePackageName,
				f.pkgPos.Line, f.pkgPos.Column,
				fmt.Sprintf("directory %s has files with different package names: %q and %q", dirPath, pkgName, f.pkgName),
				"use the same package name across all sibling .gala files, or move the file to a different directory",
			)
		}
		if f.pkgName == pkgName && (!siblingIsTest || currentIsTest) {
			out = append(out, f)
		}
	}
	return out, nil
}

// checkImportPathsWellFormed rejects an import whose path no package can have:
// a filesystem or relative path (`./util`, `C:\lib`), or one with a space or
// an empty element. Such a path would otherwise pass through as a Go import
// and fail the transformer's last check on generated imports
// (transformer.CheckImportPaths), which reports a transpiler defect — this
// reports it against the import that wrote it.
func checkImportPathsWellFormed(imports []fileImport) error {
	for _, imp := range imports {
		if transpiler.IsValidGoImportPath(imp.Path) {
			continue
		}
		return galaerr.NewCodedSemanticError(
			galaerr.CodePackageNotFound,
			imp.At.Line, imp.At.Column,
			fmt.Sprintf("package not found: %q is not an import path", imp.Path),
			"import a package by its module path joined with its directory (e.g. \"example.com/app/util\"), not by a relative or filesystem path",
		)
	}
	return nil
}

// checkDuplicateImports rejects a file that imports the same package twice
// under the same local name.
//
// The emitter concatenates a file's import declarations without deduping them,
// so a repeated path reached `go build` as two identical import lines and was
// reported against the generated file:
//
//	gen/main.gen.go:6:8: strings redeclared in this block
//	  gen/main.gen.go:5:8: other declaration of strings
//	gen/main.gen.go:6:8: "strings" imported and not used
//
// Nothing in that points at the source, and the second line is actively
// misleading — the package is used exactly as often as it is imported. The
// case arises in practice by adding an import block to a file that already has
// one further down, past a comment banner.
//
// Only a same-name repeat is rejected. Go permits the same path under two
// different aliases (`import "strings"` plus `import gostr "strings"`), and
// that emits two distinct identifiers, so it stays legal here — which is why
// the key is the path plus the LOCAL name rather than the path alone.
func checkDuplicateImports(imports []fileImport) error {
	seen := make(map[string]int) // path+local -> line of the first occurrence
	for _, imp := range imports {
		local := imp.SpelledName()
		if imp.IsDot {
			// A dot import binds no name of its own, but repeating one still
			// redeclares every symbol it introduces.
			local = "."
		}
		key := imp.Path + " " + local

		if first, ok := seen[key]; ok {
			return galaerr.NewCodedSemanticError(
				galaerr.CodeDuplicateImport,
				imp.At.Line, imp.At.Column,
				fmt.Sprintf("package %q is already imported at line %d", imp.Path, first),
				"remove this import — a file's import blocks are merged, so a package listed in one block is in scope for the whole file",
			)
		}
		seen[key] = imp.At.Line
	}
	return nil
}
