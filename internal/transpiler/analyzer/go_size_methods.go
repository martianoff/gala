package analyzer

import (
	"go/types"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"

	"martianoff/gala/internal/transpiler"
)

// GALA gives a string .Size() and .ByteSize(). A value of a Go named string type
// has them only when its type surely declares neither itself: a method GALA does
// not see would silently give way to the length. It may be declared in a file
// the analysis leaves out (a test, a build tag), in GALA on another name of the
// type, or in a package it does not load. So GoTypeData.NoSizeMethods is set
// where nothing can hide one: for the types of Go's standard library, and, when
// the package's folder holds all its files (UseWholePackages), for a package
// with no such name declared in any of them.

var wholePackages atomic.Bool

// UseWholePackages tells the analyzer that the folder of a package holds every
// file it is built from, as for a project `gala build` compiles. A build system
// may generate more of them elsewhere.
func UseWholePackages() { wholePackages.Store(true) }

// sizeMethod matches a declaration of Size or ByteSize, or what may be one: a use
// of the name before a parameter list that no `.` leads to.
var sizeMethod = regexp.MustCompile(`(^|[^.\w])(Size|ByteSize)\s*[(\[]`)

// declaresSizeMethod reports whether a .go or .gala file of dir, whatever its name
// or build constraint, may declare a method Size or ByteSize. It is true as well
// when that cannot be told.
func declaresSizeMethod(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, e := range entries {
		if ext := filepath.Ext(e.Name()); e.IsDir() || ext != ".go" && ext != ".gala" {
			continue
		}
		src, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil || sizeMethod.Match(src) {
			return true
		}
	}
	return false
}

// SizeMethodsKey is what an analysis of dir read of declaresSizeMethod, for a
// cache key: it depends on files the analysis does not read otherwise.
func SizeMethodsKey(dir string) string {
	switch {
	case !wholePackages.Load():
		return ""
	case declaresSizeMethod(dir):
		return "sizes:declared"
	}
	return "sizes:none"
}

// recordNoSizeMethods sets GoTypeData.NoSizeMethods for the named strings declared
// in pkg, the package of the folder dir.
func recordNoSizeMethods(dir string, pkg *types.Package, info *transpiler.GoTypeInfo) {
	if !wholePackages.Load() {
		return
	}
	scanned, free := false, false
	for _, name := range pkg.Scope().Names() {
		tn, ok := pkg.Scope().Lookup(name).(*types.TypeName)
		if !ok || tn.IsAlias() || !isStringType(tn.Type()) {
			continue
		}
		if !scanned {
			scanned, free = true, !declaresSizeMethod(dir)
		}
		if data := info.Types[pkg.Name()+"."+name]; data != nil && free {
			data.NoSizeMethods = true
		}
	}
}

// stdNoSizeMethods reports whether typ, declared by tn, is a named string of Go's
// standard library without a method Size or ByteSize.
func stdNoSizeMethods(tn *types.TypeName, typ types.Type) bool {
	if tn.Pkg() == nil || tn.IsAlias() || !isStringType(typ) || !isStdPackage(tn.Pkg().Path()) {
		return false
	}
	methods := types.NewMethodSet(types.NewPointer(typ))
	return methods.Lookup(tn.Pkg(), "Size") == nil && methods.Lookup(tn.Pkg(), "ByteSize") == nil
}

func isStringType(typ types.Type) bool {
	basic, ok := typ.Underlying().(*types.Basic)
	return ok && basic.Kind() == types.String
}

var stdPackages sync.Map // import path -> bool

// isStdPackage reports whether the Go SDK has a package path.
func isStdPackage(path string) bool {
	if first, _, _ := strings.Cut(path, "/"); strings.Contains(first, ".") || path == "main" {
		return false
	}
	if known, ok := stdPackages.Load(path); ok {
		return known.(bool)
	}
	info, err := os.Stat(filepath.Join(GoSDKRoot(), "src", filepath.FromSlash(path)))
	std := GoSDKRoot() != "" && err == nil && info.IsDir()
	stdPackages.Store(path, std)
	return std
}
