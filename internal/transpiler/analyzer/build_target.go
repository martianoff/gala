package analyzer

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
)

// BuildTarget is the platform a build is for, which decides the .go files Go
// compiles into it.
type BuildTarget struct {
	GOOS, GOARCH string
	Cgo          bool
}

func (t BuildTarget) String() string {
	return fmt.Sprintf("%s/%s/cgo=%t", t.GOOS, t.GOARCH, t.Cgo)
}

var buildTarget atomic.Pointer[BuildTarget]

// UseBuildTarget makes the analyzer read hand-written Go as `go build` run from
// this process compiles it: of two declarations of a name, one for each of two
// platforms, it takes the target's (see preferBuilt). A command that knows
// what it builds for calls it before the first analysis. Without it the target
// is not known, as in a transpile action of a build system, and the first
// declaration read is taken whatever its platform.
func UseBuildTarget() {
	t := goBuildTarget(GoEnvValue, runtime.GOOS, runtime.GOARCH, GoCgoEnabled)
	buildTarget.Store(&t)
}

// goBuildTarget is the target of a `go build` on the platform hostOS/hostArch,
// as the go command reads it: GOOS and GOARCH from goenv, else the host's; cgo
// as CGO_ENABLED says, else as hostCgo for the host and off for another target.
func goBuildTarget(goenv func(string) string, hostOS, hostArch string, hostCgo func() bool) BuildTarget {
	t := BuildTarget{GOOS: cmp.Or(goenv("GOOS"), hostOS), GOARCH: cmp.Or(goenv("GOARCH"), hostArch)}
	switch strings.TrimSpace(goenv("CGO_ENABLED")) {
	case "0":
	case "1":
		t.Cgo = true
	default:
		t.Cgo = t.GOOS == hostOS && t.GOARCH == hostArch && hostCgo()
	}
	return t
}

// buildTargetKey names the target for a cache key, "" when it is not known.
func buildTargetKey() string {
	if t := buildTarget.Load(); t != nil {
		return t.String()
	}
	return ""
}

// inBuild says whether a build for t compiles the file fb describes. sure is
// false when that cannot be told: a legacy build line, a release tag with no
// Go version to hold it against (goMinor 0), or a tag of the user's own while
// GOFLAGS sets some (userTags).
func (fb fileBuild) inBuild(t BuildTarget, goMinor int, userTags bool) (built, sure bool) {
	if fb.ignored {
		return false, true
	}
	if fb.unknown {
		return false, false
	}
	if fb.expr == nil {
		return fb.buildsOn(t.GOOS, t.GOARCH, t.Cgo), true
	}
	sure = true
	holds := fb.expr.Eval(func(tag string) bool {
		if minor, isRelease := strings.CutPrefix(tag, "go1."); isRelease {
			n, err := strconv.Atoi(minor)
			sure = sure && err == nil && goMinor > 0
			return n <= goMinor
		}
		if tag == "gc" || tag == "cgo" || tag == "unix" || knownGOOS[tag] || knownGOARCH[tag] {
			return targetHasTag(tag, t.GOOS, t.GOARCH, t.Cgo)
		}
		sure = sure && !userTags
		return false
	})
	byName := fb
	byName.expr = nil
	return holds && byName.buildsOn(t.GOOS, t.GOARCH, t.Cgo), sure
}

// preferBuilt removes from files each declaration of a name that a file built
// for t declares too, when the file it is in is not built for t: `type Handle`
// of h_linux.go or _old.go beside h_windows.go's. Read together, one of the two
// would stand for the name whatever the target. A name no built file declares
// stays, and so does every declaration of a file that may or may not be built.
func preferBuilt(files []*ast.File, fset *token.FileSet, t BuildTarget, goMinor int, userTags bool) {
	built := make(map[string]bool)
	var others []*ast.File
	for _, f := range files {
		switch in, sure := newFileBuild(f, fset.Position(f.Package).Filename).inBuild(t, goMinor, userTags); {
		case !sure:
		case in:
			for _, name := range append(topLevelNames(f), methodNames(f)...) {
				built[name] = name != ""
			}
		default:
			others = append(others, f)
		}
	}
	for _, f := range others {
		f.Decls = slices.DeleteFunc(f.Decls, func(decl ast.Decl) bool {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				return built[funcDeclKey(d)]
			case *ast.GenDecl:
				had := len(d.Specs)
				d.Specs = slices.DeleteFunc(d.Specs, func(spec ast.Spec) bool {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						return built[s.Name.Name]
					case *ast.ValueSpec:
						// Named `_` rather than removed: a const's iota counts
						// the specs before it.
						for _, id := range s.Names {
							if built[id.Name] {
								id.Name = "_"
							}
						}
					}
					return false
				})
				return had > 0 && len(d.Specs) == 0
			}
			return false
		})
	}
}

// methodNames lists the methods f declares, as funcDeclKey names them.
func methodNames(f *ast.File) []string {
	var names []string
	for _, decl := range f.Decls {
		if fd, ok := decl.(*ast.FuncDecl); ok && fd.Recv != nil {
			names = append(names, funcDeclKey(fd))
		}
	}
	return names
}

// funcDeclKey names what fd declares in its package: a function by its name, a
// method as `T.name`. It is "" for `init` and `_`, which any file may declare,
// and for a method whose receiver's type cannot be told.
func funcDeclKey(fd *ast.FuncDecl) string {
	name := fd.Name.Name
	if name == "_" || fd.Recv == nil && name == "init" {
		return ""
	}
	if fd.Recv == nil {
		return name
	}
	if len(fd.Recv.List) != 1 {
		return ""
	}
	recv, _ := receiverBaseName(fd.Recv.List[0].Type)
	if recv == "" {
		return ""
	}
	return recv + "." + name
}

// goSDKMinor is N of the Go SDK's release go1.N, 0 when it is not known.
func goSDKMinor() int {
	root := GoSDKRoot()
	if root == "" {
		return 0
	}
	data, err := os.ReadFile(filepath.Join(root, "VERSION"))
	if err != nil {
		return 0
	}
	rest, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "go1.")
	if !ok {
		return 0
	}
	end := strings.IndexFunc(rest, func(r rune) bool { return r < '0' || r > '9' })
	if end >= 0 {
		rest = rest[:end]
	}
	n, _ := strconv.Atoi(rest)
	return n
}

// goFlagsSetTags reports whether the go command gets build tags from GOFLAGS.
func goFlagsSetTags() bool {
	return slices.ContainsFunc(strings.Fields(GoEnvValue("GOFLAGS")), func(f string) bool {
		f = strings.TrimPrefix(strings.TrimPrefix(f, "-"), "-")
		return f == "tags" || strings.HasPrefix(f, "tags=")
	})
}
