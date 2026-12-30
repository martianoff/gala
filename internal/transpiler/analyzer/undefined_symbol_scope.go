package analyzer

import (
	"go/token"
	"sort"
	"strconv"
	"strings"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// galaScope decides whether a bare name that some GALA package declares is in
// scope for the file being checked.
//
// The merged metadata the existence check consults holds every package that
// reached the compilation, and a package reaches it when *anything* in the
// import graph imports it. Accepting a name on that basis let a file that
// imports only the GALA `strings` package call `ArrayOf(...)` unqualified:
// `strings` pulls in the collection packages, `ArrayOf` was found, and the
// transformer then bound it to whichever package declared it — which one was
// an accident of metadata order. Go's rule, and GALA's, is that a bare name
// comes from the file's own package, its dot imports, or the implicit std
// prelude; a package the file imports by name is reached through its
// qualifier, and one it does not import at all is not reachable.
//
// The hand-written Go of a GALA package declares names of that package like its
// GALA sources do: go_interop's `SliceOf`, reached only because a package this
// file imports uses go_interop, is out of scope the same way (#1850).
//
// Only the declarations of GALA packages are policed here. A bare name of a Go
// package that no dot import provides is left to the Go compiler.
type galaScope struct {
	// declarers maps a simple name to the GALA packages that declare it: in
	// GALA (functions, types, companion objects) or in their hand-written Go.
	declarers map[string][]string
	// visible holds the package names a bare name may come from: this file's
	// package, the prelude packages, and every GALA package the file
	// dot-imports.
	visible map[string]bool
	// named maps a GALA package imported by name to the qualifier it is
	// bound to in this file, for the hint.
	named map[string]string
	// imported holds the exported names the GALA sources of the packages this file
	// dot-imports, and of std, declare (importedTopLevelNames). Some, such as
	// a package's vals, are in no metadata declarers is built from; none is
	// ever hidden.
	imported map[string]bool
	// goNames holds every simple name a package that is not GALA's declares
	// in Go, plus the package's own hand-written Go declarations. A name
	// that is also such a Go symbol is never hidden.
	goNames map[string]bool
	// paths maps a loaded GALA package name to its import path(s), for the
	// hint.
	paths map[string][]string
}

func (a *galaAnalyzer) buildGalaScope(imports []fileImport, rich *transpiler.RichAST, filePath string, imported map[string]bool) galaScope {
	s := galaScope{
		imported:  make(map[string]bool, len(imported)),
		declarers: make(map[string][]string),
		visible:   map[string]bool{rich.PackageName: true},
		named:     make(map[string]string),
		goNames:   make(map[string]bool),
		paths:     make(map[string][]string),
	}
	for name := range imported {
		if token.IsExported(name) {
			s.imported[name] = true
		}
	}
	// The prelude is an implicit dot import of every registered prelude
	// package, the same set the transformer resolves prelude names from.
	for _, p := range registry.Global.PreludePackages() {
		s.visible[p.Name] = true
	}
	for path, pkg := range rich.Packages {
		if pkg != "" {
			s.paths[pkg] = append(s.paths[pkg], path)
		}
	}
	for _, imp := range imports {
		if !a.isGalaImport(imp.Path) {
			continue
		}
		pkg := rich.Packages[imp.Path]
		if pkg == "" {
			pkg = transpiler.LastPathSegment(imp.Path)
		}
		if imp.IsDot {
			s.visible[pkg] = true
		} else if _, seen := s.named[pkg]; !seen {
			s.named[pkg] = imp.SpelledName()
		}
	}

	declare := func(key, pkg string) {
		if pkg == "" {
			// A key qualified as "pkg.Name" carries its package; a bare key
			// with no recorded package is this package's own. Recording it
			// under this package keeps it in scope even when a loaded
			// package declares the same name.
			if dot := strings.LastIndexByte(key, '.'); dot > 0 {
				pkg = key[:dot]
			} else {
				pkg = rich.PackageName
			}
		}
		name := simpleNameOf(key)
		for _, p := range s.declarers[name] {
			if p == pkg {
				return
			}
		}
		s.declarers[name] = append(s.declarers[name], pkg)
	}
	for k, fm := range rich.Functions {
		if fm != nil {
			declare(k, fm.Package)
		}
	}
	for k, tm := range rich.Types {
		if tm != nil {
			declare(k, tm.Package)
		}
	}
	for k, co := range rich.CompanionObjects {
		if co != nil {
			declare(k, co.Package)
		}
	}
	// Package-level vals and type aliases carry no package field: a bare key
	// is this package's own, a qualified one names its package.
	for k := range rich.PackageVals {
		declare(k, "")
	}
	for k := range rich.TypeAliases {
		declare(k, "")
	}
	for name := range rich.PackageEmbedVals {
		declare(name, rich.PackageName)
	}
	// GoExports holds the names the hand-written Go of the GALA packages
	// declares, by package.
	galaGo := make(map[string]bool)
	for pkg, symbols := range rich.GoExports {
		for _, sym := range symbols {
			declare(sym, pkg)
			galaGo[pkg+"."+sym] = true
		}
	}
	for name := range s.declarers {
		sort.Strings(s.declarers[name])
	}

	// A Go package this file dot-imports may share its name with a GALA
	// package, so what is filed under that name counts as the Go package's.
	goDots := goDotImportNames(a, imports, rich)
	// Only this package's hand-written Go may import a GALA package, which
	// then is loaded without an entry in rich.Packages.
	pathNames := make(map[string]string)
	byPath := func(path string) string {
		name, seen := pathNames[path]
		if !seen {
			name = rich.Packages[path]
			if entry := a.analyzedPkgs[path]; name == "" && entry != nil {
				name = entry.PackageName
			}
			pathNames[path] = name
		}
		return name
	}
	addGo := func(key string) {
		name, pkg := simpleNameOf(key), ""
		if dot := strings.LastIndexByte(key, '.'); dot > 0 {
			pkg = key[:dot]
			if name := byPath(pkg); name != "" {
				pkg = name // filed under its import path too
			}
		}
		if goDots[pkg] || !galaGo[pkg+"."+name] {
			s.goNames[name] = true
		}
	}
	if gi := rich.GoTypeInfo; gi != nil {
		for _, m := range []map[string]transpiler.Type{gi.Variables, gi.Constants, gi.TypeAliases} {
			for k := range m {
				addGo(k)
			}
		}
		for k := range gi.Functions {
			addGo(k)
		}
		for k := range gi.Types {
			addGo(k)
		}
	}
	for _, symbols := range rich.GoDotImportExports {
		for _, sym := range symbols {
			s.goNames[sym] = true
		}
	}
	for name := range a.undefinedSymbolLocalGoNames(filePath) {
		s.goNames[name] = true
	}
	return s
}

// goDotImportNames returns the names the Go packages this file dot-imports
// are filed under in GoTypeInfo.
func goDotImportNames(a *galaAnalyzer, imports []fileImport, rich *transpiler.RichAST) map[string]bool {
	names := make(map[string]bool)
	for _, imp := range imports {
		if !imp.IsDot || a.isGalaImport(imp.Path) {
			continue
		}
		for _, n := range transpiler.ImportNames(imp.Path, "", rich.GoImportNames[imp.Path]) {
			names[n.Name] = true
		}
	}
	return names
}

// hides reports whether name is declared only by GALA packages this file
// cannot name it from unqualified.
func (s galaScope) hides(name string) bool {
	return s.hidesFrom(name, nil)
}

// hidesFrom is hides with extra package names also in scope.
func (s galaScope) hidesFrom(name string, extra map[string]bool) bool {
	pkgs := s.declarers[name]
	if len(pkgs) == 0 || s.goNames[name] || s.imported[name] {
		return false
	}
	for _, p := range pkgs {
		if s.visible[p] || extra[p] {
			return false
		}
	}
	return true
}

// declaresVisibly reports whether a GALA package this file can name a symbol
// of unqualified — or one in extra — declares name.
func (s galaScope) declaresVisibly(name string, extra map[string]bool) bool {
	for _, p := range s.declarers[name] {
		if s.visible[p] || extra[p] {
			return true
		}
	}
	return false
}

// namedImportQualifier returns the qualifier of a package this file imports
// by name that declares `name`, so the hint can point at `qualifier.name`.
func (s galaScope) namedImportQualifier(name string) (string, bool) {
	for _, p := range s.declarers[name] {
		if q, ok := s.named[p]; ok {
			return q, true
		}
	}
	return "", false
}

// declaringImportPaths returns the import paths of the loaded GALA packages
// that declare name, for the hint.
func (s galaScope) declaringImportPaths(name string) []string {
	var out []string
	for _, p := range s.declarers[name] {
		out = append(out, s.paths[p]...)
	}
	sort.Strings(out)
	return out
}

func quoteAll(ss []string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strconv.Quote(s)
	}
	return out
}
