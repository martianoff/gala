package analyzer

import (
	"context"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/token"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync/atomic"
	"time"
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
// what it builds for calls it before the first analysis. Without it, or when
// the go command does not say, the target is not known, as in a transpile
// action of a build system, and the first declaration read is taken whatever
// its platform.
func UseBuildTarget() {
	buildTarget.Store(goCommandTarget())
}

// goCommandTarget is the target the go command on PATH builds for: GOOS, GOARCH
// and CGO_ENABLED of the environment or `go env -w`, else its defaults. Nil
// when it does not say. It is asked outside any module, which has no say in
// the target but may ask for another toolchain.
func goCommandTarget() *BuildTarget {
	goBin, err := exec.LookPath("go")
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), goEnvTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, goBin, "env", "GOOS", "GOARCH", "CGO_ENABLED")
	cmd.WaitDelay = 5 * time.Second
	cmd.Dir = os.TempDir()
	cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOWORK=off")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	return parseBuildTarget(string(out))
}

// parseBuildTarget reads the output of `go env GOOS GOARCH CGO_ENABLED`, one
// value a line; nil when it is anything else.
func parseBuildTarget(out string) *BuildTarget {
	f := strings.Fields(out)
	if len(f) != 3 || !knownGOOS[f[0]] || !knownGOARCH[f[1]] || f[2] != "0" && f[2] != "1" {
		return nil
	}
	return &BuildTarget{GOOS: f[0], GOARCH: f[1], Cgo: f[2] == "1"}
}

// buildTargetKey names the target for a cache key, "" when it is not known.
func buildTargetKey() string {
	if t := buildTarget.Load(); t != nil {
		return t.String()
	}
	return ""
}

// truth is what is known of a condition.
type truth int

const (
	unknown truth = iota
	no
	yes
)

func truthOf(b bool) truth {
	if b {
		return yes
	}
	return no
}

// inBuild says whether a build for t compiles the file fb describes. It is
// unknown when that hangs on anything but the target: a build tag of the
// user's own, a release or toolchain one (`go1.26`, `race`, `amd64.v1`), which
// the go command sets by rules of its own, or a legacy build line.
func (fb fileBuild) inBuild(t BuildTarget) truth {
	byName := fb
	byName.expr, byName.unknown = nil, false
	switch {
	case !byName.buildsOn(t.GOOS, t.GOARCH, t.Cgo):
		return no
	case fb.unknown:
		return unknown
	case fb.expr == nil:
		return yes
	}
	return evalForTarget(fb.expr, t)
}

// evalForTarget is the value of the build constraint expr for t, whatever the
// tags that are not the target's are: `linux && purego` is no on windows, and
// `!amd64 || purego` unknown on amd64.
func evalForTarget(expr constraint.Expr, t BuildTarget) truth {
	switch e := expr.(type) {
	case *constraint.TagExpr:
		if e.Tag == "cgo" || e.Tag == "unix" || knownGOOS[e.Tag] || knownGOARCH[e.Tag] {
			return truthOf(targetHasTag(e.Tag, t.GOOS, t.GOARCH, t.Cgo))
		}
	case *constraint.NotExpr:
		switch evalForTarget(e.X, t) {
		case yes:
			return no
		case no:
			return yes
		}
	case *constraint.AndExpr:
		x, y := evalForTarget(e.X, t), evalForTarget(e.Y, t)
		if x == no || y == no {
			return no
		}
		return min(x, y)
	case *constraint.OrExpr:
		x, y := evalForTarget(e.X, t), evalForTarget(e.Y, t)
		if x == yes || y == yes {
			return yes
		}
		if x == no && y == no {
			return no
		}
	}
	return unknown
}

// preferBuilt removes from files each declaration of a name that a file built
// for t declares too, when the file it is in is not built for t: `type Handle`
// of h_linux.go or _old.go beside h_windows.go's. Read together, one of the two
// would stand for the name whatever the target. A name no built file declares
// stays, and so does every declaration of a file that may or may not be built.
func preferBuilt(files []*ast.File, fset *token.FileSet, t BuildTarget) {
	built := make(map[string]bool)
	var others []*ast.File
	for _, f := range files {
		switch newFileBuild(f, fset.Position(f.Package).Filename).inBuild(t) {
		case yes:
			for _, name := range append(topLevelNames(f), methodNames(f)...) {
				built[name] = name != ""
			}
		case no:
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
