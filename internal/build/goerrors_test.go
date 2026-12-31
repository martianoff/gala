package build

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/depman/mod"
	"martianoff/gala/internal/transpiler/genheader"
)

func TestParseGoErrors(t *testing.T) {
	goDiag := func(file string, line, column int, message string) galaerr.Diagnostic {
		return galaerr.Diagnostic{Severity: "error", Source: "go", File: file, Line: line, Column: column, Message: message}
	}
	tests := []struct {
		name   string
		output string
		want   []galaerr.Diagnostic
	}{
		{name: "nothing printed", output: ""},
		{
			name: "positions with and without a column",
			output: `# gala-build-workspace/gen
gen\helper.go:4:6: declared and not used: unused
example.com/u1/main.gala:8: invalid operation: x: bool is not a function
C:\src\u1\main.gala:9:2: undefined: y
`,
			want: []galaerr.Diagnostic{
				goDiag(`gen\helper.go`, 4, 6, "declared and not used: unused"),
				goDiag("example.com/u1/main.gala", 8, 0, "invalid operation: x: bool is not a function"),
				goDiag(`C:\src\u1\main.gala`, 9, 2, "undefined: y"),
			},
		},
		{
			name:   "continuation lines, with Windows line ends",
			output: "gen/a.go:5:18: too many arguments in call to takes\r\n\thave (number, string)\r\n\twant (int)\r\ngen/a.go:6:1: undefined: z\r\n",
			want: []galaerr.Diagnostic{
				goDiag("gen/a.go", 5, 18, "too many arguments in call to takes\nhave (number, string)\nwant (int)"),
				goDiag("gen/a.go", 6, 1, "undefined: z"),
			},
		},
		{
			name:   "too many errors has no position of its own",
			output: "gen/a.go:5:18: undefined: a\ngen/a.go:5:18: too many errors\n",
			want: []galaerr.Diagnostic{
				goDiag("gen/a.go", 5, 18, "undefined: a"),
				goDiag("", 0, 0, "too many errors"),
			},
		},
		{
			name: "several packages and a note",
			output: `# example.com/a
a/a.go:1:1: undefined: a
# example.com/b
b/b.go:2:2: undefined: b
note: module requires Go 1.99
`,
			want: []galaerr.Diagnostic{
				goDiag("a/a.go", 1, 1, "undefined: a"),
				goDiag("b/b.go", 2, 2, "undefined: b\nnote: module requires Go 1.99"),
			},
		},
		{
			name:   "a linker error",
			output: "# example.com/a\nmain.main: relocation target main.missing not defined\n",
			want:   []galaerr.Diagnostic{goDiag("", 0, 0, "main.main: relocation target main.missing not defined")},
		},
		{
			name: "module errors without the progress before them",
			output: `go: downloading example.com/dep v1.0.0
go: finding module for package example.com/gone
go: gala-build-workspace/gen imports
	example.com/gone: cannot find module providing package example.com/gone
`,
			want: []galaerr.Diagnostic{
				goDiag("", 0, 0, "go: gala-build-workspace/gen imports\nexample.com/gone: cannot find module providing package example.com/gone"),
			},
		},
		{
			name:   "a go.sum that cannot be written is no progress",
			output: "go: updating go.sum: open go.sum: Access is denied.\n",
			want:   []galaerr.Diagnostic{goDiag("", 0, 0, "go: updating go.sum: open go.sum: Access is denied.")},
		},
		{
			name: "what -v and -x in GOFLAGS print is no error",
			output: `mkdir -p $WORK\b001\
example.com/a
# example.com/b
b/b.go:2:2: undefined: b
example.com/c
`,
			want: []galaerr.Diagnostic{goDiag("b/b.go", 2, 2, "undefined: b")},
		},
		{
			name: "a compiler crash is one error",
			output: `# example.com/a
a/a.go:5:3: internal compiler error: bad node

goroutine 1 [running]:
runtime/debug.Stack()
	runtime/debug/stack.go:26 +0x5e
a/a.go:9:1: undefined: z
`,
			want: []galaerr.Diagnostic{
				goDiag("a/a.go", 5, 3, "internal compiler error: bad node\ngoroutine 1 [running]:\nruntime/debug.Stack()\nruntime/debug/stack.go:26 +0x5e"),
				goDiag("a/a.go", 9, 1, "undefined: z"),
			},
		},
		{
			name: "a checksum mismatch is one error",
			output: `verifying example.com/dep@v1.0.0: checksum mismatch
	downloaded: h1:a
	go.sum:     h1:b

SECURITY ERROR
This download does NOT match an earlier download recorded in go.sum.
`,
			want: []galaerr.Diagnostic{
				goDiag("", 0, 0, "verifying example.com/dep@v1.0.0: checksum mismatch\ndownloaded: h1:a\ngo.sum:     h1:b\nSECURITY ERROR\nThis download does NOT match an earlier download recorded in go.sum."),
			},
		},
		{
			name:   "an unknown message, with nothing else to report",
			output: "flag provided but not defined: -nope\nusage: go build [-o output]\n",
			want: []galaerr.Diagnostic{
				goDiag("", 0, 0, "flag provided but not defined: -nope"),
				goDiag("", 0, 0, "usage: go build [-o output]"),
			},
		},
		{
			name: "warnings and notes of a C compiler",
			output: `# example.com/a
a.c: In function 'f':
a.c:3:5: warning: unused variable 'x'
    3 |     int x;
a.c:4:5: error: 'y' undeclared
a.c:4:5: note: each undeclared identifier is reported only once
`,
			want: []galaerr.Diagnostic{
				goDiag("a.c", 4, 5, "error: 'y' undeclared\na.c:4:5: note: each undeclared identifier is reported only once"),
			},
		},
		{
			name:   "a missing C header",
			output: "# example.com/a\na.c:1:10: fatal error: 'foo.h' file not found\n1 error generated.\nb.c: In function 'g':\nb.c:2:3: error: 'y' undeclared\n",
			want: []galaerr.Diagnostic{
				goDiag("a.c", 1, 10, "fatal error: 'foo.h' file not found"),
				goDiag("b.c", 2, 3, "error: 'y' undeclared"),
			},
		},
		{
			name: "remarks of clang, g++ and ld",
			output: `# example.com/a
a.cpp: In member function 'int A::f()':
a.cpp: At global scope:
a.cpp:9:7:   required from here
a.c:3:5: warning: unused variable 'x' [-Wunused-variable]
1 warning generated.
ld: warning: ignoring duplicate libraries: '-lm'
/usr/bin/ld: x.o: in function ` + "`f'" + `:
x.c:(.text+0x9): undefined reference to 'g'
cc1: note: unrecognized command-line option '-Wno-foo'
`,
			want: []galaerr.Diagnostic{
				goDiag("", 0, 0, "x.c:(.text+0x9): undefined reference to 'g'\ncc1: note: unrecognized command-line option '-Wno-foo'"),
			},
		},
		{
			name:   "an import cycle",
			output: "package a\n\timports b\n\timports a: import cycle not allowed\n",
			want:   []galaerr.Diagnostic{goDiag("", 0, 0, "package a\nimports b\nimports a: import cycle not allowed")},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, parseGoErrors(tc.output))
		})
	}
}

func TestRenameGoErrorFiles(t *testing.T) {
	diags := []galaerr.Diagnostic{
		{File: "gen/b.go", Line: 3, Message: "f redeclared in this block\ngen/a.go:3:6: other declaration of f"},
		{Message: "gen/a.go: too many errors"},
	}
	renameGoErrorFiles(diags, func(file string) string { return strings.Replace(file, "gen/", "/src/", 1) })
	assert.Equal(t, []galaerr.Diagnostic{
		{File: "/src/b.go", Line: 3, Message: "f redeclared in this block\n/src/a.go:3:6: other declaration of f"},
		{Message: "gen/a.go: too many errors"},
	}, diags)
}

func TestGoErrorFile(t *testing.T) {
	project, workspace, pkgDir := t.TempDir(), t.TempDir(), t.TempDir()
	depGo := filepath.Join(pkgDir, "example.com", "dep@v1.0.0", "sub", "dep.go")
	depOut := filepath.Join(workspace, "deps", "example.com", "dep@v1.0.0")
	cached := filepath.Join(pkgDir, "example.com", "dep@v1.0.0", "dep.gala")
	stale := filepath.Join(project, "main.gen.go")
	for _, f := range []string{
		cached,
		depGo,
		filepath.Join(depOut, "sub", "dep.go"),
		stale,
		filepath.Join(project, "gen", "main.gen.go"),
		filepath.Join(project, "main.gala"),
		filepath.Join(project, "sub", "helper.go"),
		filepath.Join(workspace, "gen", "sub", "helper.go"),
		filepath.Join(workspace, "gen", "main.gen.go"),
	} {
		require.NoError(t, os.MkdirAll(filepath.Dir(f), 0o755))
		require.NoError(t, os.WriteFile(f, nil, 0o644))
	}
	// Left by an earlier gala transpile: the build compiles its own.
	require.NoError(t, os.WriteFile(stale, []byte(genheader.Header+"\n"), 0o644))
	inProject := filepath.Join(project, "main.gala")
	tests := []struct {
		name, module, file, want string
	}{
		{"no file", "example.com/u1", "", ""},
		{"a .gala file by its module path", "example.com/u1", "example.com/u1/main.gala", inProject},
		{"a .gala file without a gala.mod", standaloneModulePath, "main.gala", inProject},
		{"an absolute path", "example.com/u1", inProject, inProject},
		{"the project's own Go file", "example.com/u1", filepath.Join("gen", "sub", "helper.go"), filepath.Join(project, "sub", "helper.go")},
		{"generated Go", "example.com/u1", filepath.Join("gen", "main.gen.go"), filepath.Join(workspace, "gen", "main.gen.go")},
		{"generated Go without a gala.mod", standaloneModulePath, "gen/main.gen.go", filepath.Join(workspace, "gen", "main.gen.go")},
		{"a dependency's .gala file", "example.com/u1", "example.com/dep@v1.0.0/dep.gala", cached},
		{"a dependency's own Go file", "example.com/u1", "deps/example.com/dep@v1.0.0/sub/dep.go", depGo},
		{"a file that is not there", "example.com/u1", "example.com/dep@v2.0.0/dep.gala", "example.com/dep@v2.0.0/dep.gala"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			b := &Builder{
				galaMod: &mod.File{
					Module:  mod.Module{Path: tc.module},
					Require: []mod.Require{{Path: "example.com/dep", Version: "v1.0.0"}},
				},
				workspace: &Workspace{ProjectDir: project, Dir: workspace,
					GenDir: filepath.Join(workspace, "gen"), DepsDir: filepath.Join(workspace, "deps")},
				config: &Config{GalaPkgDir: pkgDir},
			}
			assert.Equal(t, tc.want, b.goErrorFile(tc.file))
		})
	}
}

// A build that fails in `go build`, of a program or of a library, reports
// each Go error with its place, and still says what failed as text.
func TestBuild_GoErrorsAreDiagnostics(t *testing.T) {
	const helper = "\n\nfunc helper() int {\n\tvar unused int\n\treturn takes(1, \"x\")\n}\n\nfunc takes(a int) int { return a }\n"
	tests := []struct {
		name    string
		files   map[string]string
		message string
	}{
		{"program", map[string]string{
			"main.gala": "package main\n\nfunc main() {\n    Println(1)\n}\n",
			"helper.go": "package main" + helper,
		}, "go build: exit status 1"},
		{"library", map[string]string{
			"lib.gala":  "package lib\n\nfunc One() int = 1\n",
			"helper.go": "package lib" + helper,
		}, "go build (compile check): exit status 1"},
	}
	goCache := t.TempDir() // the builds share the compiled standard library
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			projectDir := newForeignGenGoProject(t, "example.com/goerr", tc.files)
			setEnvForTest(t, "GOCACHE", goCache)
			chdirForTest(t, projectDir)
			b, err := NewBuilder(projectDir, "test", false)
			require.NoError(t, err)
			_, err = b.Build("")
			require.Error(t, err)
			var goErr *galaerr.GoToolError
			require.ErrorAs(t, err, &goErr)
			if isToolchainEnvError(goErr.Diagnostics[0].Message) {
				t.Skipf("Go toolchain unavailable/mismatched in this environment: %v", goErr.Diagnostics)
			}
			assert.Equal(t, tc.message, err.Error())
			file := filepath.Join(b.Workspace().ProjectDir, "helper.go")
			assert.Equal(t, []galaerr.Diagnostic{
				{Severity: "error", Source: "go", File: file, Line: 4, Column: 6, Message: "declared and not used: unused"},
				{Severity: "error", Source: "go", File: file, Line: 5, Column: 18, Message: "too many arguments in call to takes\nhave (number, string)\nwant (int)"},
			}, galaerr.Diagnostics(err))
		})
	}
}
