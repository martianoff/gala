package analyzer

import (
	"go/token"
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
	entry.once.Do(func() { entry.info, _ = analyzeGoImportIn(dirs, path) })
	return entry.info
}

// addReachedGo records in target the Go packages the exported API of pkg, the
// GALA package at path, reaches, as reached ones (GoTypeInfo.AddReached): a
// file importing pkg but not them still knows what their types are (#1472,
// #1494). Each is analyzed only when a lookup first needs one of its types.
func (a *galaAnalyzer) addReachedGo(target *transpiler.RichAST, path string, pkg *transpiler.RichAST) {
	// The loader keeps what it needs, not the analyzer: a RichAST outlives
	// its analysis (the LSP keeps one per document).
	if a.reachedInfos == nil {
		a.reachedInfos = &reachedGoInfos{goSrcDirs: a.goSrcDirs}
	}
	infos := a.reachedInfos
	for _, importPath := range a.reachedGoPackages(path, pkg) {
		if !a.reachableGo(importPath) {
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

// reachableGo reports whether importPath may be a reached Go package: not a
// GALA package, whose types come with the closure (mergeClosure). Memoized
// per path until the wired source directories change (SetGoSrcDirs).
func (a *galaAnalyzer) reachableGo(importPath string) bool {
	if ok, done := a.reachableGoMemo[importPath]; done {
		return ok
	}
	ok := !a.isGalaImport(importPath)
	setEntry(&a.reachableGoMemo, importPath, ok)
	return ok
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
	var walk func(transpiler.Type)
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
	}
	walk = func(t transpiler.Type) {
		switch t := t.(type) {
		case transpiler.NamedType:
			if !seen[t.ImportPath] && t.Package != "" {
				seen[t.ImportPath] = true
				paths = append(paths, t.ImportPath)
			}
		case transpiler.GenericType:
			walk(t.Base)
			for _, p := range t.Params {
				walk(p)
			}
		case transpiler.PointerType:
			walk(t.Elem)
		case transpiler.ArrayType:
			walk(t.Elem)
		case transpiler.MapType:
			walk(t.Key)
			walk(t.Elem)
		case transpiler.ChanType:
			walk(t.Elem)
		case transpiler.FuncType:
			for _, p := range t.Params {
				walk(p)
			}
			for _, r := range t.Results {
				walk(r)
			}
		case transpiler.StructType, transpiler.InterfaceType:
			for _, m := range transpiler.MemberTypes(t) {
				walk(m)
			}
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
	for key, fn := range pkg.Functions {
		if !exported(key) || fn == nil || fn.Package != pkg.PackageName {
			continue
		}
		for _, p := range fn.ParamTypes {
			walk(p)
		}
		walk(fn.ReturnType)
	}
	for key, meta := range pkg.Types {
		if !exported(key) || meta == nil || meta.Package != pkg.PackageName {
			continue
		}
		for name, f := range meta.Fields {
			if token.IsExported(name) {
				walk(f)
			}
		}
		for name, m := range meta.Methods {
			if m == nil || !token.IsExported(name) {
				continue
			}
			for _, p := range m.ParamTypes {
				walk(p)
			}
			walk(m.ReturnType)
		}
		for _, v := range meta.SealedVariants {
			if !token.IsExported(v.Name) {
				continue
			}
			for i, f := range v.FieldTypes {
				if i < len(v.FieldNames) && token.IsExported(v.FieldNames[i]) {
					walk(f)
				}
			}
		}
	}
	setEntry(&a.reachedGo, path, reachedGoMemo{pkg: pkg, paths: paths})
	return paths
}
