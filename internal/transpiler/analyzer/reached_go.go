package analyzer

import (
	goparser "go/parser"
	"go/token"
	"maps"
	"slices"
	"strings"
	"sync"

	"martianoff/gala/internal/transpiler"
)

// reachedGoMemo is the Go packages one analyzedPkgs entry's exported API
// reaches (reachedGoPackages), for the entry it was computed from.
type reachedGoMemo struct {
	pkg   *transpiler.RichAST
	paths []string
}

// reachedGoInfos memoizes, per import path, the type info of a reached Go
// package (analyzeGoImport), nil when it has none, so each is analyzed once
// per analyzer whatever the number of files that reach it. Loads of different
// packages run in parallel. An entry made before the Go packages' caches were
// last invalidated (goPackageGeneration: a build hands a persistent worker
// new export files) or before the wired source directories changed
// (setGoSrcDirs) is made again. It holds the directories itself, so a loader
// a RichAST kept from before the change uses the current ones.
type reachedGoInfos struct {
	mu        sync.Mutex
	infos     map[string]*reachedGoInfo
	goSrcDirs map[string]string
	// dirOf is the source directory of a package of a GALA module (the one
	// being built included), read when the Go toolchain does not list it: a
	// module with a gala.mod and no go.mod (#1818). Nil reads none.
	dirOf func(path string) string
}

type reachedGoInfo struct {
	generation int
	once       sync.Once
	info       *transpiler.GoTypeInfo
}

// setGoSrcDirs wires dirs and drops every entry.
func (r *reachedGoInfos) setGoSrcDirs(dirs map[string]string) {
	r.mu.Lock()
	r.infos, r.goSrcDirs = nil, dirs
	r.mu.Unlock()
}

// get is the type info of the Go package at path (analyzeGoImportIn).
func (r *reachedGoInfos) get(path string) *transpiler.GoTypeInfo {
	generation := goPackageGeneration()
	r.mu.Lock()
	entry := r.infos[path]
	if entry == nil || entry.generation != generation {
		entry = &reachedGoInfo{generation: generation}
		setEntry(&r.infos, path, entry)
	}
	dirs := r.goSrcDirs
	r.mu.Unlock()
	entry.once.Do(func() {
		entry.info, _ = analyzeGoImportIn(dirs, path)
		if goTypeInfoNonEmpty(entry.info) {
			return
		}
		if own, added := r.withOwnDirs(dirs, path); added {
			entry.info, _ = analyzeGoImportIn(own, path)
		}
	})
	return entry.info
}

// withOwnDirs is dirs with the directories (dirOf) of path and of each
// package of a GALA module its type check imports, directly or through
// another, added where neither dirs nor the Go toolchain serves it: lvl's
// own imports of other packages of the module are read from source too, as
// goSrcDirsFor wires them. added reports whether it added any. Only a
// package nothing else serves is read this way.
func (r *reachedGoInfos) withOwnDirs(dirs map[string]string, path string) (_ map[string]string, added bool) {
	if r.dirOf == nil {
		return dirs, false
	}
	extra := map[string]string{}
	var add func(path string)
	add = func(path string) {
		if _, done := extra[path]; done {
			return
		}
		if _, wired := ResolveGoSrcDir(dirs, path); wired || goExportServes(path) {
			return
		}
		dir := r.dirOf(path)
		if dir == "" {
			return
		}
		extra[path] = dir
		_, imports := packageGoFiles(token.NewFileSet(), dir, "", goparser.ImportsOnly)
		prefetchGoPackages(imports)
		for _, imp := range imports {
			add(imp)
		}
	}
	add(path)
	if len(extra) == 0 {
		return dirs, false
	}
	out := maps.Clone(dirs)
	if out == nil {
		out = make(map[string]string, len(extra))
	}
	maps.Copy(out, extra)
	return out, true
}

// addReachedGo records in target the Go packages the exported API of pkg, the
// GALA package at path, reaches, as reached ones (GoTypeInfo.AddReached): a
// file importing pkg but not them still knows what their types are (#1472,
// #1494). Each is analyzed only when a lookup first needs one of its types.
func (a *galaAnalyzer) addReachedGo(target *transpiler.RichAST, path string, pkg *transpiler.RichAST) {
	// The loader keeps what it needs, not the analyzer: a RichAST outlives
	// its analysis (the LSP keeps one per document).
	if a.reachedInfos == nil {
		resolver := a.resolver
		a.reachedInfos = &reachedGoInfos{goSrcDirs: a.goSrcDirs, dirOf: func(path string) string {
			return galaPackageDirIn(resolver, path)
		}}
	}
	infos := a.reachedInfos
	for _, importPath := range a.reachedGoPackages(path, pkg) {
		if !a.reachableGo(path, importPath) {
			continue
		}
		if target.GoTypeInfo == nil {
			target.GoTypeInfo = transpiler.NewGoTypeInfo()
		}
		target.GoTypeInfo.AddReached(importPath, func() *transpiler.GoTypeInfo {
			return infos.get(importPath)
		})
	}
}

// reachableGo reports whether importPath, which the API of the GALA package
// at path names, may be a reached Go package: not a package of path's
// closure, whose types come with it (mergeClosure), nor a GALA package this
// analyzer loaded (std). A path's module or prefix does not tell: a module
// holds Go-only packages too, which a GALA package's hand-written Go imports
// without making them its closure's.
func (a *galaAnalyzer) reachableGo(path, importPath string) bool {
	if slices.Contains(a.closureOf(path), importPath) {
		return false
	}
	pkg := a.analyzedPkgs[importPath]
	return pkg == nil || !declaresGala(pkg)
}

// declaresGala reports whether pkg, an analyzedPkgs entry, declares anything
// in GALA: a Go-only package loaded as an import has its Go types only.
func declaresGala(pkg *transpiler.RichAST) bool {
	return len(pkg.Types) > 0 || len(pkg.Functions) > 0 || len(pkg.TypeAliases) > 0 ||
		len(pkg.CompanionObjects) > 0 || len(pkg.PackageVals) > 0
}

// reachedGoPackages is the import paths of the packages, other than pkg's own
// (path), that the exported API of pkg reaches: those of the named types its
// exported Go functions, variables, constants, types, methods and aliases, and
// its exported GALA functions, types and aliases, name. Only those pkg names
// itself: what a reached package's own API reaches is not followed.
// Memoized per analyzedPkgs entry.
func (a *galaAnalyzer) reachedGoPackages(path string, pkg *transpiler.RichAST) []string {
	if memo, ok := a.reachedGo[path]; ok && memo.pkg == pkg {
		return memo.paths
	}
	seen := map[string]bool{path: true, pkg.OwnImportPath: true, "": true}
	var paths []string
	walk := func(t transpiler.Type) {
		transpiler.FirstType(t, func(x transpiler.Type) bool {
			if nt, ok := x.(transpiler.NamedType); ok && nt.Package != "" && !seen[nt.ImportPath] {
				seen[nt.ImportPath] = true
				paths = append(paths, nt.ImportPath)
			}
			return false
		})
	}
	walkSig := func(sig *transpiler.GoFuncSignature) {
		if sig == nil {
			return
		}
		for _, p := range sig.Params {
			walk(p.Type)
		}
		for _, r := range sig.Returns {
			walk(r)
		}
		for _, c := range sig.CoreTypes {
			walk(c)
		}
	}
	// An entry is filed under the package's name and, by AddImportPathKeys,
	// under its import path too: the name's are walked.
	prefix := pkg.PackageName + "."
	exported := func(key string) bool {
		return strings.HasPrefix(key, prefix) && token.IsExported(key[len(prefix):])
	}
	if g := pkg.GoTypeInfo; g != nil {
		for key, sig := range g.Functions {
			if exported(key) {
				walkSig(sig)
			}
		}
		for key, typ := range g.Variables {
			if exported(key) {
				walk(typ)
			}
		}
		for key, typ := range g.Constants {
			if exported(key) {
				walk(typ)
			}
		}
		for key, data := range g.GalaTypeMethods {
			if !exported(key) || data == nil {
				continue
			}
			for name, m := range data.Methods {
				if token.IsExported(name) {
					walkSig(m)
				}
			}
		}
		for key, typ := range g.TypeAliases {
			if exported(key) {
				walk(typ)
			}
		}
		for key, data := range g.Types {
			if !exported(key) || data == nil {
				continue
			}
			walk(data.Underlying)
			walk(data.CoreType)
			for name, f := range data.Fields {
				if token.IsExported(name) {
					walk(f)
				}
			}
			for name, m := range data.Methods {
				if token.IsExported(name) {
					walkSig(m)
				}
			}
		}
	}
	for key, typ := range pkg.TypeAliases {
		if exported(key) {
			walk(typ)
		}
	}
	for key, val := range pkg.PackageVals {
		if val != nil && token.IsExported(key[strings.LastIndexByte(key, '.')+1:]) {
			walk(val.Type)
		}
	}
	walkAll := func(types ...[]transpiler.Type) {
		for _, ts := range types {
			for _, t := range ts {
				walk(t)
			}
		}
	}
	walkConstraints := func(constraints map[string]transpiler.Type) {
		for _, c := range constraints {
			walk(c)
		}
	}
	// An entry is the package's own as projectOwnRichAST keeps it.
	own := func(key, entryPkg string) bool {
		return entryPkg == pkg.PackageName || entryPkg == "" && belongsToPkg(key, pkg.PackageName)
	}
	for key, fn := range pkg.Functions {
		if !exported(key) || fn == nil || !own(key, fn.Package) {
			continue
		}
		walkAll(fn.ParamTypes, fn.GoResults)
		walk(fn.ReturnType)
		walkConstraints(fn.TypeParamConstraints)
	}
	for key, meta := range pkg.Types {
		if !exported(key) || meta == nil || !own(key, meta.Package) {
			continue
		}
		// A GALA field is its importers' to read or match, whatever its case
		// (`case At(when time.Time)`).
		for _, f := range meta.Fields {
			walk(f)
		}
		walk(meta.Underlying) // an opaque type's (`opaque type Deadline time.Time`)
		walk(meta.UnderlyingBase)
		walkConstraints(meta.TypeParamConstraints)
		for name, m := range meta.Methods {
			if m == nil || !token.IsExported(name) {
				continue
			}
			walkAll(m.ParamTypes, m.GoResults)
			walk(m.ReturnType)
			walkConstraints(m.TypeParamConstraints)
		}
		for _, v := range meta.SealedVariants {
			if !token.IsExported(v.Name) {
				continue
			}
			for _, f := range v.FieldTypes {
				walk(f)
			}
		}
	}
	setEntry(&a.reachedGo, path, reachedGoMemo{pkg: pkg, paths: paths})
	return paths
}
