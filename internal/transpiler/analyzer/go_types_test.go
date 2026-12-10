package analyzer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func skipIfNoGoSDK(t *testing.T) {
	t.Helper()
	if !analyzer.GoImporterAvailable() {
		t.Skip("Go SDK not available (Bazel sandbox)")
	}
}

// A function whose return type reaches a cross-package named type through a map
// or chan layer must still register that type's method set, so downstream
// completion/type-inference can see its methods even though the defining
// package was never directly imported.
func TestAnalyzeGoFiles_RegistersMapAndChanElementTypes(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := "package sample\n\n" +
		"import \"bytes\"\n\n" +
		"func MapReturn() map[string]bytes.Buffer { return nil }\n" +
		"func ChanReturn() chan bytes.Reader { return nil }\n"
	if err := os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	info := analyzer.AnalyzeGoFiles(dir, "")
	require.NotNil(t, info)
	if info.Types["bytes.Buffer"] == nil {
		t.Error("expected bytes.Buffer registered via map value type")
	}
	if info.Types["bytes.Reader"] == nil {
		t.Error("expected bytes.Reader registered via chan element type")
	}
}

// A Go signature naming a type the checker cannot load must be recovered from
// source rather than degraded.
//
// This is the shape go_interop's `OptionFromMap(...) std.Option[V]` has: `std` is
// a GALA package, so it exists as Go only after transpilation, while this analysis
// runs against the un-transpiled tree. go/types resolves such a reference to
// Invalid — whose display string, "invalid type", is not a Go identifier at all.
// Emitting it produced Go that could not be parsed. The recovery must yield the
// type as written, with its type argument intact, so a call site can instantiate it.
//
// The unresolvable import here is a nonexistent path, not a GALA one: the recovery
// is a property of unresolved types in general, with nothing specific to GALA or
// to std.
func TestAnalyzeGoFiles_RecoversUnresolvedSignatureTypesFromSource(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := "package sample\n\n" +
		"import \"example.test/nonexistent/box\"\n\n" +
		"func Wrap[K comparable, V any](m map[K]V, k K) box.Box[V] { panic(\"x\") }\n" +
		"func WrapSlice[T any](xs []T) []box.Box[T] { panic(\"x\") }\n" +
		"func Plain(s string) int { return len(s) }\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0644))

	info := analyzer.AnalyzeGoFiles(dir, "")
	require.NotNil(t, info)

	sig := info.GetFuncSignature("sample.Wrap")
	require.NotNil(t, sig, "the function must still be registered")
	require.Len(t, sig.Returns, 1)
	assert.Equal(t, "box.Box[V]", sig.Returns[0].String(),
		"the unresolvable return must be recovered as written, keeping its type argument")
	assert.NotContains(t, sig.Returns[0].String(), "invalid",
		"go/types' Invalid display string must never reach a transpiler.Type")
	assert.Equal(t, []string{"K", "V"}, sig.TypeParams,
		"type-parameter names are what make the recovered type instantiable")

	sig = info.GetFuncSignature("sample.WrapSlice")
	require.NotNil(t, sig)
	require.Len(t, sig.Returns, 1)
	assert.Equal(t, "[]box.Box[T]", sig.Returns[0].String(),
		"recovery must descend through composite types")

	// Signatures go/types DID resolve must be left exactly as they were.
	sig = info.GetFuncSignature("sample.Plain")
	require.NotNil(t, sig)
	require.Len(t, sig.Returns, 1)
	assert.Equal(t, "int", sig.Returns[0].String())
	require.Len(t, sig.Params, 1)
	assert.Equal(t, "string", sig.Params[0].Type.String())
}

// A Go type alias of a type the checker cannot load records its target as
// written, as concurrent's `type ExecutionContext =
// go_interop.ExecutionContext` must: go_interop is a package of the GALA
// module, which the checker does not load (#1030).
func TestAnalyzeGoFiles_RecoversUnresolvedAliasTargetFromSource(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := "package sample\n\n" +
		"import \"example.test/nonexistent/exec\"\n\n" +
		"type Context = exec.Context\n" +
		"type Name = string\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0644))

	info := analyzer.AnalyzeGoFiles(dir, "example.test/sample")
	require.NotNil(t, info)

	assert.Equal(t, transpiler.NamedType{Package: "exec", Name: "Context", ImportPath: "example.test/nonexistent/exec"},
		info.TypeAliases["sample.Context"], "the unresolvable alias target must be recovered as written")
	assert.Equal(t, info.TypeAliases["sample.Context"], info.TypeAliases["example.test/sample.Context"],
		"the key by import path records the same target")
	// An alias go/types DID resolve is left as it was.
	assert.Equal(t, "string", info.TypeAliases["sample.Name"].String())
}

func TestAnalyzeGoPackage_FmtPackage(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("fmt")
	require.NotNil(t, info)

	// fmt.Sprintf should return string
	sig := info.GetFuncSignature("fmt.Sprintf")
	require.NotNil(t, sig, "fmt.Sprintf should be found")
	require.Len(t, sig.Returns, 1)
	assert.Equal(t, "string", sig.Returns[0].String())
	assert.True(t, sig.IsVariadic)

	// fmt.Println should return (int, error)
	sig = info.GetFuncSignature("fmt.Println")
	require.NotNil(t, sig, "fmt.Println should be found")
	require.Len(t, sig.Returns, 2)
	assert.Equal(t, "int", sig.Returns[0].String())
	assert.Equal(t, "error", sig.Returns[1].String())

	// fmt.Errorf should return error
	retType := info.GetFuncReturnType("fmt.Errorf")
	require.NotNil(t, retType)
	assert.Equal(t, "error", retType.String())
}

// A generic Go function records the core type of each type parameter whose
// constraint has one type term (`S ~[]E` gives []E), and a generic type
// instance in its signature keeps its type arguments (iter.Seq2[K, V]), so a
// call site can bind E, K and V (#1298, #1299).
func TestAnalyzeGoPackage_CoreTypesAndInstanceTypeArgs(t *testing.T) {
	skipIfNoGoSDK(t)

	slicesInfo := analyzer.AnalyzeGoPackage("slices")
	require.NotNil(t, slicesInfo)
	sig := slicesInfo.GetFuncSignature("slices.IndexFunc")
	require.NotNil(t, sig)
	require.Equal(t, []string{"S", "E"}, sig.TypeParams)
	require.Contains(t, sig.CoreTypes, "S")
	assert.Equal(t, "[]E", sig.CoreTypes["S"].String())
	assert.NotContains(t, sig.CoreTypes, "E", "E any has no core type")

	mapsInfo := analyzer.AnalyzeGoPackage("maps")
	require.NotNil(t, mapsInfo)
	sig = mapsInfo.GetFuncSignature("maps.All")
	require.NotNil(t, sig)
	assert.Equal(t, "map[K]V", sig.CoreTypes["Map"].String())
	require.Len(t, sig.Returns, 1)
	assert.Equal(t, "iter.Seq2[K, V]", sig.Returns[0].String())
}

func TestAnalyzeGoPackage_StringsPackage(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("strings")
	require.NotNil(t, info)

	// strings.Split should return []string
	sig := info.GetFuncSignature("strings.Split")
	require.NotNil(t, sig, "strings.Split should be found")
	require.Len(t, sig.Returns, 1)
	assert.Equal(t, "[]string", sig.Returns[0].String())

	// strings.Contains should return bool
	retType := info.GetFuncReturnType("strings.Contains")
	require.NotNil(t, retType)
	assert.Equal(t, "bool", retType.String())

	// strings.NewReader should return *strings.Reader
	sig = info.GetFuncSignature("strings.NewReader")
	require.NotNil(t, sig, "strings.NewReader should be found")
	require.Len(t, sig.Returns, 1)
	retStr := sig.Returns[0].String()
	assert.Equal(t, "*strings.Reader", retStr)

	// strings.Reader should have methods
	td := info.GetTypeData("strings.Reader")
	require.NotNil(t, td, "strings.Reader type should be found")
	assert.Equal(t, "struct", td.Kind)
	// Reader.Read should exist
	readSig, ok := td.Methods["Read"]
	assert.True(t, ok, "Reader.Read method should exist")
	if ok {
		require.Len(t, readSig.Returns, 2)
		assert.Equal(t, "int", readSig.Returns[0].String())
		assert.Equal(t, "error", readSig.Returns[1].String())
	}
}

func TestAnalyzeGoPackage_NetHTTP(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("net/http")
	require.NotNil(t, info)

	// http.NewRequest should return (*http.Request, error)
	sig := info.GetFuncSignature("http.NewRequest")
	require.NotNil(t, sig, "http.NewRequest should be found")
	require.Len(t, sig.Returns, 2)
	assert.Equal(t, "*http.Request", sig.Returns[0].String())
	assert.Equal(t, "error", sig.Returns[1].String())

	// http.Request should be a struct with fields
	td := info.GetTypeData("http.Request")
	require.NotNil(t, td, "http.Request type should be found")
	assert.Equal(t, "struct", td.Kind)

	// Request.Method should be string
	methodType := td.Fields["Method"]
	require.NotNil(t, methodType, "Request.Method field should exist")
	assert.Equal(t, "string", methodType.String())

	// Request.URL should be *url.URL
	urlType := td.Fields["URL"]
	require.NotNil(t, urlType, "Request.URL field should exist")
	assert.Equal(t, "*url.URL", urlType.String())
}

func TestAnalyzeGoPackage_TypeAliases(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("net/http")
	require.NotNil(t, info)

	// http.Header is a type definition: type Header map[string][]string
	td := info.GetTypeData("http.Header")
	require.NotNil(t, td, "http.Header type should be found")
	// Header has methods like Set, Get, Add
	setSig, ok := td.Methods["Set"]
	assert.True(t, ok, "Header.Set method should exist")
	if ok {
		assert.Len(t, setSig.Returns, 0, "Header.Set returns nothing")
	}
	getSig, ok := td.Methods["Get"]
	assert.True(t, ok, "Header.Get method should exist")
	if ok {
		require.Len(t, getSig.Returns, 1)
		assert.Equal(t, "string", getSig.Returns[0].String())
	}
}

func TestAnalyzeGoPackage_GoTypeInfo_FieldAccess(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("net/http")
	require.NotNil(t, info)

	// Test GetFieldType helper
	methodType := info.GetFieldType("http.Request", "Method")
	require.NotNil(t, methodType)
	assert.Equal(t, "string", methodType.String())

	// Non-existent field returns nil
	nilType := info.GetFieldType("http.Request", "NonExistent")
	assert.Nil(t, nilType)

	// Non-existent type returns nil
	nilType = info.GetFieldType("http.NonExistent", "Method")
	assert.Nil(t, nilType)
}

func TestAnalyzeGoPackage_GoTypeInfo_MethodReturnType(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("strings")
	require.NotNil(t, info)

	// strings.Builder.String() should return string
	retType := info.GetMethodReturnType("strings.Builder", "String")
	require.NotNil(t, retType)
	assert.Equal(t, "string", retType.String())

	// strings.Builder.Len() should return int
	retType = info.GetMethodReturnType("strings.Builder", "Len")
	require.NotNil(t, retType)
	assert.Equal(t, "int", retType.String())
}

func TestAnalyzeGoPackage_Variables(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("os")
	require.NotNil(t, info)

	// os.Stdin, os.Stdout, os.Stderr should be *os.File
	stdinType := info.Variables["os.Stdin"]
	require.NotNil(t, stdinType, "os.Stdin should be found")
	assert.Equal(t, "*os.File", stdinType.String())
}

func TestAnalyzeGoPackage_Constants(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("math")
	require.NotNil(t, info)

	// math.Pi should be a constant
	piType := info.Constants["math.Pi"]
	require.NotNil(t, piType, "math.Pi should be found")
	assert.Contains(t, piType.String(), "float")

	// math.Abs should return float64
	retType := info.GetFuncReturnType("math.Abs")
	require.NotNil(t, retType)
	assert.Equal(t, "float64", retType.String())
}

func TestAnalyzeGoPackage_StrconvMultiReturn(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("strconv")
	require.NotNil(t, info)

	// strconv.Atoi should return (int, error)
	sig := info.GetFuncSignature("strconv.Atoi")
	require.NotNil(t, sig)
	require.Len(t, sig.Returns, 2)
	assert.Equal(t, "int", sig.Returns[0].String())
	assert.Equal(t, "error", sig.Returns[1].String())

	// strconv.Itoa should return string
	retType := info.GetFuncReturnType("strconv.Itoa")
	require.NotNil(t, retType)
	assert.Equal(t, "string", retType.String())
}

func TestAnalyzeGoPackage_MapType(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("net/http")
	require.NotNil(t, info)

	// http.Header underlying type should be map[string][]string
	td := info.GetTypeData("http.Header")
	require.NotNil(t, td)
	assert.Equal(t, "named", td.Kind)
	underlying := td.Underlying
	require.NotNil(t, underlying)
	_, isMap := underlying.(transpiler.MapType)
	assert.True(t, isMap, "Header underlying type should be MapType, got %T: %s", underlying, underlying)
}

func TestAnalyzeGoPackage_FuncType(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("sort")
	require.NotNil(t, info)

	// sort.Slice should have func params
	sig := info.GetFuncSignature("sort.Slice")
	require.NotNil(t, sig, "sort.Slice should be found")
	require.Len(t, sig.Params, 2)
	// Second param should be a FuncType
	lessType := sig.Params[1].Type
	funcType, ok := lessType.(transpiler.FuncType)
	assert.True(t, ok, "sort.Slice second param should be FuncType, got %T", lessType)
	if ok {
		require.Len(t, funcType.Params, 2)
		assert.Equal(t, "int", funcType.Params[0].String())
		assert.Equal(t, "int", funcType.Params[1].String())
		require.Len(t, funcType.Results, 1)
		assert.Equal(t, "bool", funcType.Results[0].String())
	}
}

func TestAnalyzeGoPackage_ResolveTypeAlias(t *testing.T) {
	info := transpiler.NewGoTypeInfo()

	// Simulate a Go type alias: type MyString = string
	info.TypeAliases["mypkg.MyString"] = transpiler.BasicType{Name: "string"}

	// ResolveTypeAlias should return the underlying type
	resolved := info.ResolveTypeAlias("mypkg.MyString")
	require.NotNil(t, resolved)
	assert.Equal(t, "string", resolved.String())

	// Non-alias should return nil
	resolved = info.ResolveTypeAlias("mypkg.NotAnAlias")
	assert.Nil(t, resolved)
}

// TestAnalyzeGoPackage_ReexportedAliasTargetMethods guards the fix that makes
// methods on a type re-exported through an alias resolvable under the type's
// own canonical "pkgName.TypeName" key. `os.DirEntry` is an alias for
// `io/fs.DirEntry`; `os.ReadDir` returns `[]os.DirEntry`, which Go resolves to
// `[]fs.DirEntry`. So calling a method on an element (`entries[i].Info()`) must
// find the method set under "fs.DirEntry" even though only "os" was analyzed —
// io/fs is never directly imported. Without registering alias targets,
// info.Types["fs.DirEntry"] is nil and the method lookup misses, which in turn
// breaks `Try(entries[i].Info())` (the Try type param can't be inferred and the
// (T, error) return can't be thunked). Analyzing only "os" here mirrors the
// real GALA import surface and keeps the test adversarially honest.
func TestAnalyzeGoPackage_ReexportedAliasTargetMethods(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("os")
	require.NotNil(t, info)

	// Baseline: the alias itself is recorded under the aliasing package's name.
	require.NotNil(t, info.TypeAliases["os.DirEntry"], "os.DirEntry alias should be recorded")

	// The fix: the alias target's method set is also registered under its own
	// canonical name, so a value typed as fs.DirEntry can resolve its methods.
	sig := info.GetMethodSignature("fs.DirEntry", "Info")
	require.NotNil(t, sig, "fs.DirEntry.Info method must be resolvable from an os-only analysis")

	// fs.DirEntry.Info() returns (fs.FileInfo, error) — the (T, error) shape the
	// Try sugar depends on to thunk + catch the error.
	require.Len(t, sig.Returns, 2)
	assert.Equal(t, "error", sig.Returns[len(sig.Returns)-1].String())
	assert.Equal(t, "fs.FileInfo", sig.Returns[0].String())

	// The same must hold for os.FileInfo = io/fs.FileInfo (used by os.Stat).
	fiSig := info.GetMethodSignature("fs.FileInfo", "Size")
	require.NotNil(t, fiSig, "fs.FileInfo.Size must be resolvable from an os-only analysis")
	require.Len(t, fiSig.Returns, 1)
	assert.Equal(t, "int64", fiSig.Returns[0].String())
}

func TestAnalyzeGoPackage_NonExistentPackage(t *testing.T) {
	info := analyzer.AnalyzeGoPackage("nonexistent/package/path")
	require.NotNil(t, info)
	assert.Empty(t, info.Functions)
	assert.Empty(t, info.Types)
}

func TestAnalyzeGoPackage_Merge(t *testing.T) {
	info1 := transpiler.NewGoTypeInfo()
	info1.Functions["pkg1.Foo"] = &transpiler.GoFuncSignature{
		Returns: []transpiler.Type{transpiler.BasicType{Name: "string"}},
	}
	info1.TypeAliases["pkg1.MyAlias"] = transpiler.BasicType{Name: "int"}

	info2 := transpiler.NewGoTypeInfo()
	info2.Functions["pkg2.Bar"] = &transpiler.GoFuncSignature{
		Returns: []transpiler.Type{transpiler.BasicType{Name: "bool"}},
	}

	info1.Merge(info2)

	assert.NotNil(t, info1.Functions["pkg1.Foo"])
	assert.NotNil(t, info1.Functions["pkg2.Bar"])
	assert.NotNil(t, info1.TypeAliases["pkg1.MyAlias"])
}

func TestAnalyzeGoPackage_SliceType(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("strings")
	require.NotNil(t, info)

	// strings.Split returns []string
	sig := info.GetFuncSignature("strings.Split")
	require.NotNil(t, sig)
	require.Len(t, sig.Returns, 1)
	retType := sig.Returns[0]
	arrType, ok := retType.(transpiler.ArrayType)
	assert.True(t, ok, "strings.Split should return ArrayType, got %T", retType)
	if ok {
		assert.Equal(t, "string", arrType.Elem.String())
	}
}

func TestAnalyzeGoPackage_PointerType(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("bufio")
	require.NotNil(t, info)

	// bufio.NewScanner should return *bufio.Scanner
	sig := info.GetFuncSignature("bufio.NewScanner")
	require.NotNil(t, sig)
	require.Len(t, sig.Returns, 1)
	retType := sig.Returns[0]
	ptrType, ok := retType.(transpiler.PointerType)
	assert.True(t, ok, "bufio.NewScanner should return PointerType, got %T: %s", retType, retType)
	if ok {
		assert.Equal(t, "bufio.Scanner", ptrType.Elem.String())
	}

	// Scanner should have Text() method returning string
	td := info.GetTypeData("bufio.Scanner")
	require.NotNil(t, td)
	textSig, ok := td.Methods["Text"]
	assert.True(t, ok, "Scanner.Text method should exist")
	if ok {
		require.Len(t, textSig.Returns, 1)
		assert.Equal(t, "string", textSig.Returns[0].String())
	}
}

func TestAnalyzeGoPackage_OsPackage(t *testing.T) {
	skipIfNoGoSDK(t)

	info := analyzer.AnalyzeGoPackage("os")
	require.NotNil(t, info)

	// os.Open should return (*os.File, error)
	sig := info.GetFuncSignature("os.Open")
	require.NotNil(t, sig)
	require.Len(t, sig.Returns, 2)
	assert.Equal(t, "*os.File", sig.Returns[0].String())
	assert.Equal(t, "error", sig.Returns[1].String())

	// os.File should have methods
	td := info.GetTypeData("os.File")
	require.NotNil(t, td)
	readSig, ok := td.Methods["Read"]
	assert.True(t, ok, "os.File.Read method should exist")
	if ok {
		require.Len(t, readSig.Returns, 2)
		assert.Equal(t, "int", readSig.Returns[0].String())
		assert.Equal(t, "error", readSig.Returns[1].String())
	}
}

func TestGoTypeInfo_NilSafety(t *testing.T) {
	// All methods should be nil-safe
	var info *transpiler.GoTypeInfo

	assert.Nil(t, info.GetFuncReturnType("foo.Bar"))
	assert.Nil(t, info.GetFuncSignature("foo.Bar"))
	assert.Nil(t, info.GetTypeData("foo.Bar"))
	assert.Nil(t, info.GetFieldType("foo.Bar", "Baz"))
	assert.Nil(t, info.GetMethodReturnType("foo.Bar", "Baz"))
	assert.Nil(t, info.ResolveTypeAlias("foo.Bar"))
}

// A Go type declared in a hand-written Go package inside a module records the
// package's Go import path — the module path joined with the package's
// directory relative to the module root — never the directory it was read
// from. Code generation imports the type by that path, so a directory would be
// emitted as `import "C:\\…\\box"` (unparseable) or `import "/home/…/box"`
// ("not a package path").
func TestAnalyzeGoFiles_RecordsModuleImportPathNotDirectory(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "go.mod"),
		[]byte("module example.com/gosubpkg\n\ngo 1.25\n"), 0644))
	boxDir := filepath.Join(root, "internal", "box")
	require.NoError(t, os.MkdirAll(boxDir, 0755))
	require.NoError(t, os.WriteFile(filepath.Join(boxDir, "box.go"), []byte(
		"package box\n\ntype Box struct{ Size int }\n\nfunc New(size int) *Box { return &Box{Size: size} }\n"), 0644))

	cases := []struct {
		name, importPath, want string
	}{
		{"derived from the enclosing module", "", "example.com/gosubpkg/internal/box"},
		{"given by the caller", "example.org/other/box", "example.org/other/box"},
		{"a filesystem path given by the caller is replaced", boxDir, "example.com/gosubpkg/internal/box"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			info := analyzer.AnalyzeGoFiles(boxDir, tc.importPath)
			sig := info.GetFuncSignature("box.New")
			require.NotNil(t, sig)
			require.Len(t, sig.Returns, 1)
			ptr, ok := sig.Returns[0].(transpiler.PointerType)
			require.True(t, ok, "want *box.Box, got %s", sig.Returns[0])
			named, ok := ptr.Elem.(transpiler.NamedType)
			require.True(t, ok, "want *box.Box, got %s", sig.Returns[0])
			assert.Equal(t, "box", named.Package)
			assert.Equal(t, tc.want, named.ImportPath)
		})
	}
}

// A Go signature naming a type from a standard-library package whose source
// uses cgo (net, and everything importing it) must resolve on a host with no C
// compiler. Reading such a package with cgo enabled runs `go tool cgo`, which
// fails without one — the golang:alpine image is the common case — and every
// type from net came out unresolved.
//
// The check runs in a fresh copy of the test binary, for two reasons. The
// shared importer keeps every package it has read for the life of the process,
// so an earlier test that read net would make it pass regardless. And the host
// must look compiler-less: the child's PATH holds only the Go SDK's bin
// directory, CC and CGO_ENABLED are unset — which is how the go command
// decides there is no C compiler — and GOENV=off keeps a `go env -w` setting
// on the developer's machine out of it.
func TestAnalyzeGoFiles_ResolvesCgoStdlibTypesWithoutACCompiler(t *testing.T) {
	skipIfNoGoSDK(t)
	const childEnv = "GALA_TEST_CGO_FREE_IMPORT_CHILD"
	if os.Getenv(childEnv) == "" {
		env := []string{childEnv + "=1", "GOENV=off", "PATH=" + filepath.Join(analyzer.GoSDKRoot(), "bin")}
		for _, kv := range os.Environ() {
			switch strings.ToUpper(strings.SplitN(kv, "=", 2)[0]) {
			case "PATH", "CC", "CGO_ENABLED", "GOENV":
				continue
			}
			env = append(env, kv)
		}
		cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
		cmd.Env = env
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "fresh-process run failed:\n%s", out)
		require.Contains(t, string(out), "--- PASS: "+t.Name(), "the check did not run:\n%s", out)
		return
	}

	require.False(t, analyzer.GoCgoEnabled(), "with no C compiler on PATH, cgo is off, as the go command has it")
	dir := t.TempDir()
	src := "package tcp\n\n" +
		"import (\n\t\"net\"\n\t\"net/http\"\n\t\"time\"\n)\n\n" +
		"type Server struct{}\n\n" +
		"func (s *Server) Serve(handler func(net.Conn), shutdownTimeout time.Duration) error { return nil }\n\n" +
		"func Listen(addr string) (net.Listener, error) { return nil, nil }\n\n" +
		"func Client() *http.Client { return nil }\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "tcp.go"), []byte(src), 0644))

	info := analyzer.AnalyzeGoFiles(dir, "example.test/tcp")
	require.NotNil(t, info)

	td := info.GetTypeData("tcp.Server")
	require.NotNil(t, td, "tcp.Server must be registered")
	serve := td.Methods["Serve"]
	require.NotNil(t, serve, "Server.Serve must be registered")
	require.Len(t, serve.Params, 2)
	assert.Equal(t, "func(net.Conn)", serve.Params[0].Type.String())
	assert.Equal(t, "time.Duration", serve.Params[1].Type.String())

	listen := info.GetFuncSignature("tcp.Listen")
	require.NotNil(t, listen)
	require.Len(t, listen.Returns, 2)
	assert.Equal(t, "net.Listener", listen.Returns[0].String())

	client := info.GetFuncSignature("tcp.Client")
	require.NotNil(t, client)
	require.Len(t, client.Returns, 1)
	assert.Equal(t, "*http.Client", client.Returns[0].String())
}

// An interface that embeds comparable, directly or through another interface,
// is recorded as such: a type parameter it constrains compares as one
// constrained by comparable does. An interface with methods only, or a union
// of primitives, is not.
func TestAnalyzeGoFiles_EmbedsComparable(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := "package sample\n\n" +
		"type Key interface{ comparable }\n" +
		"type Named interface {\n\tKey\n\tName() string\n}\n" +
		"type Plain interface{ Name() string }\n" +
		"type Num interface{ ~int | ~string }\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0644))
	info := analyzer.AnalyzeGoFiles(dir, "")
	require.NotNil(t, info)
	for name, want := range map[string]bool{"Key": true, "Named": true, "Plain": false, "Num": false} {
		data := info.Types["sample."+name]
		require.NotNil(t, data, name)
		assert.Equal(t, want, data.EmbedsComparable, name)
	}
}

// A Go type records whether its value method set has Equal(T) bool with T the
// type itself, which == calls: an alias of such a type does too; an Equal
// taking *T, declared on the pointer, or returning something else does not.
func TestAnalyzeGoFiles_SelfEqual(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := "package sample\n\n" +
		"type V struct{ n int }\n\nfunc (v V) Equal(o V) bool { return v.n == o.n }\n\n" +
		"type A = V\n\n" +
		"type P struct{ n int }\n\nfunc (p P) Equal(o *P) bool { return p.n == o.n }\n\n" +
		"type R struct{ n int }\n\nfunc (r *R) Equal(o R) bool { return r.n == o.n }\n\n" +
		"type I struct{ n int }\n\nfunc (i I) Equal(o I) int { return 0 }\n\n" +
		"type W struct{ V }\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0644))
	info := analyzer.AnalyzeGoFiles(dir, "")
	require.NotNil(t, info)
	for name, want := range map[string]bool{"V": true, "A": true, "P": false, "R": false, "I": false, "W": false} {
		data := info.Types["sample."+name]
		require.NotNil(t, data, name)
		assert.Equal(t, want, data.SelfEqual, name)
	}
}

// TestAnalyzeGoFiles_KeepsArrayLengths pins #1476: a Go alias over an array
// records its underlying type with the length, as a defined type does, and
// a signature keeps every array length (a lambda or thunk filling a
// function-typed parameter is spelled from it).
func TestAnalyzeGoFiles_KeepsArrayLengths(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := "package sample\n\n" +
		"import \"os\"\n\n" +
		"type Key = [32]byte\n\n" +
		"type Row = [2]os.FileMode\n\n" +
		"type Grid [3][2]os.FileMode\n\n" +
		"type RowGrid [3]Row\n\n" +
		"type Gen = func() [4]byte\n\n" +
		"func Run(f func() [4]byte, a [2]int) func() [3]int { return nil }\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0o600))
	info := analyzer.AnalyzeGoFiles(dir, "")
	require.NotNil(t, info)

	key := info.Types["sample.Key"]
	require.NotNil(t, key)
	assert.Equal(t, transpiler.ArrayType{Elem: transpiler.BasicType{Name: "byte"}, Len: 32, Fixed: true}, key.Underlying)

	// An element GALA cannot spell exactly (a package's alias of a named
	// type) keeps the lossy spelling, every array its length.
	grid := info.Types["sample.Grid"]
	require.NotNil(t, grid)
	outer, ok := grid.Underlying.(transpiler.ArrayType)
	require.True(t, ok)
	assert.Equal(t, int64(3), outer.Len)
	assert.True(t, outer.Fixed)
	inner, ok := outer.Elem.(transpiler.ArrayType)
	require.True(t, ok)
	assert.Equal(t, int64(2), inner.Len)
	assert.True(t, inner.Fixed)
	// The same through an alias of the row.
	rowGrid := info.Types["sample.RowGrid"]
	require.NotNil(t, rowGrid)
	assert.Equal(t, grid.Underlying, rowGrid.Underlying)

	// The alias table spells an alias of an unnamed type exactly.
	assert.Equal(t, transpiler.FuncType{Results: []transpiler.Type{
		transpiler.ArrayType{Elem: transpiler.BasicType{Name: "byte"}, Len: 4, Fixed: true},
	}}, info.TypeAliases["sample.Gen"])

	run := info.Functions["sample.Run"]
	require.NotNil(t, run)
	require.Len(t, run.Params, 2)
	assert.Equal(t, transpiler.FuncType{Results: []transpiler.Type{
		transpiler.ArrayType{Elem: transpiler.BasicType{Name: "byte"}, Len: 4, Fixed: true},
	}}, run.Params[0].Type)
	assert.Equal(t, transpiler.ArrayType{Elem: transpiler.BasicType{Name: "int"}, Len: 2, Fixed: true}, run.Params[1].Type)
	require.Len(t, run.Returns, 1)
	assert.Equal(t, transpiler.FuncType{Results: []transpiler.Type{
		transpiler.ArrayType{Elem: transpiler.BasicType{Name: "int"}, Len: 3, Fixed: true},
	}}, run.Returns[0])
}

// A struct records the fields it gets through its embedded fields, as Go
// promotes them: through a pointer too, the shallowest one of a name, none of
// a name two embedded fields at that depth have or a method shadows. A field
// of its own is in Fields only.
func TestAnalyzeGoFiles_PromotedFields(t *testing.T) {
	skipIfNoGoSDK(t)
	dir := t.TempDir()
	src := `package sample

type Inner struct {
	Name  string
	Depth int
}

type Other struct {
	Depth float64
	Shown bool
}

type Deep struct{ Inner }

type Meth struct{}

func (Meth) Shown() bool { return true }

type Outer struct {
	*Inner
	Other
	Deep
	Own int
}

type Shadowed struct {
	Other
	Meth
}
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample.go"), []byte(src), 0644))
	info := analyzer.AnalyzeGoFiles(dir, "")
	require.NotNil(t, info)

	outer := info.Types["sample.Outer"]
	require.NotNil(t, outer)
	assert.Equal(t, "string", outer.PromotedFields["Name"].String(), "through *Inner, shallower than Deep's")
	assert.Equal(t, "bool", outer.PromotedFields["Shown"].String())
	assert.NotContains(t, outer.PromotedFields, "Depth", "Inner and Other tie at depth 1")
	assert.NotContains(t, outer.PromotedFields, "Own", "a field of its own")
	assert.Contains(t, outer.Fields, "Own")
	assert.NotContains(t, outer.Fields, "Name")

	shadowed := info.Types["sample.Shadowed"]
	require.NotNil(t, shadowed)
	assert.NotContains(t, shadowed.PromotedFields, "Shown", "a method of the same depth ties with it")
	assert.Equal(t, "float64", shadowed.PromotedFields["Depth"].String())
}
