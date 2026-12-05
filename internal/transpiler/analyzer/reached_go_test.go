package analyzer

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/transpiler"
)

// TestReachedGoDeclaresNoQualifier pins #1472/#1494: a Go package an imported
// GALA package's API reaches is no qualifier of the importing file, so
// `time.Now()` without `import "time"` stays GALA-E0023, and collecting the
// qualifiers loads nothing.
func TestReachedGoDeclaresNoQualifier(t *testing.T) {
	loaded := false
	rich := &transpiler.RichAST{PackageName: "main", GoTypeInfo: transpiler.NewGoTypeInfo()}
	rich.GoTypeInfo.AddReached("time", func() *transpiler.GoTypeInfo {
		loaded = true
		info := transpiler.NewGoTypeInfo()
		info.Types["time.Time"] = &transpiler.GoTypeData{Kind: "struct"}
		return info
	})
	q := collectQualifiers(nil, rich)
	assert.False(t, q["time"])
	assert.False(t, loaded)
}

// TestReachedGoPackages pins what an imported package's API reaches: the
// packages of the named types its exported Go functions, variables, types
// and aliases (Go or GALA) name, not those only unexported ones name, and
// not its own.
func TestReachedGoPackages(t *testing.T) {
	named := func(path, pkg, name string) transpiler.NamedType {
		return transpiler.NamedType{Package: pkg, Name: name, ImportPath: path}
	}
	gi := transpiler.NewGoTypeInfo()
	gi.Functions["bridge.Run"] = &transpiler.GoFuncSignature{Params: []transpiler.GoParam{{Name: "f", Type: transpiler.FuncType{Results: []transpiler.Type{named("time", "time", "Time")}}}}}
	gi.Functions["bridge.run"] = &transpiler.GoFuncSignature{Returns: []transpiler.Type{named("net/http", "http", "Client")}}
	gi.Variables["bridge.Loc"] = transpiler.PointerType{Elem: named("time", "time", "Location")}
	gi.Constants["bridge.Limit"] = named("math", "math", "Rat")
	gi.GalaTypeMethods["bridge.Event"] = &transpiler.GoTypeData{Methods: map[string]*transpiler.GoFuncSignature{
		"Stamp": {Returns: []transpiler.Type{named("net/netip", "netip", "Addr")}},
	}}
	gi.TypeAliases["bridge.Tmpl"] = named("text/template", "template", "Template")
	gi.Types["bridge.Box"] = &transpiler.GoTypeData{Kind: "struct", Fields: map[string]transpiler.Type{
		"Big":   named("math/big", "big", "Int"),
		"inner": named("os", "os", "File"),
		"Own":   named("example.com/m/bridge", "bridge", "Box"),
	}}
	pkg := &transpiler.RichAST{
		PackageName:   "bridge",
		OwnImportPath: "example.com/m/bridge",
		GoTypeInfo:    gi,
		TypeAliases:   map[string]transpiler.Type{"bridge.Moment": named("encoding/json", "json", "Number")},
		Functions: map[string]*transpiler.FunctionMetadata{
			"bridge.Now":   {Package: "bridge", ReturnType: named("os", "os", "File")},
			"bridge.Epoch": {ReturnType: named("archive/zip", "zip", "File")}, // owned by its key
		},
		Types: map[string]*transpiler.TypeMetadata{
			"bridge.Event":    {Package: "bridge", Fields: map[string]transpiler.Type{"at": named("net/url", "url", "URL")}},
			"bridge.Deadline": {Package: "bridge", Underlying: named("crypto/x509", "x509", "Certificate")},
			"bridge.Ev": {Package: "bridge", SealedVariants: []transpiler.SealedVariant{
				{Name: "At", FieldNames: []string{"when"}, FieldTypes: []transpiler.Type{named("math/rand", "rand", "Rand")}},
			}},
		},
		PackageVals: map[string]*transpiler.PackageValMetadata{
			"bridge.Start": {Name: "Start", Type: named("hash/crc32", "crc32", "Table")},
			"bridge.limit": {Name: "limit", Type: named("os/exec", "exec", "Cmd")},
		},
	}
	a := &galaAnalyzer{}
	assert.ElementsMatch(t, []string{"time", "text/template", "math/big", "encoding/json", "math", "net/netip", "os", "net/url", "hash/crc32", "math/rand", "crypto/x509", "archive/zip"},
		a.reachedGoPackages("example.com/m/bridge", pkg))
}

// TestReachedGoPackages_FromCache pins the warm path of #1472/#1494: the
// reached packages are derived when a closure is merged, from the imported
// package's own metadata, so a package loaded from the analysis cache (whose
// payload holds no reached table) gives the same ones as a fresh analysis.
func TestReachedGoPackages_FromCache(t *testing.T) {
	named := func(path, pkg, name string) transpiler.NamedType {
		return transpiler.NamedType{Package: pkg, Name: name, ImportPath: path}
	}
	gi := transpiler.NewGoTypeInfo()
	gi.Functions["bridge.Run"] = &transpiler.GoFuncSignature{Params: []transpiler.GoParam{{Name: "f", Type: transpiler.FuncType{Results: []transpiler.Type{named("time", "time", "Time")}}}}}
	gi.TypeAliases["bridge.Stamp"] = named("text/template", "template", "Template")
	fresh := &transpiler.RichAST{
		PackageName:   "bridge",
		OwnImportPath: "example.com/m/bridge",
		GoTypeInfo:    gi,
		TypeAliases:   map[string]transpiler.Type{"bridge.Moment": named("encoding/json", "json", "Number")},
	}
	data, err := encodeCachedRichAST(toCachedRichAST(fresh, "deps", nil))
	require.NoError(t, err)
	decoded, err := decodeCachedRichAST(data)
	require.NoError(t, err)
	loaded := fromCachedRichAST(decoded)

	want := []string{"time", "text/template", "encoding/json"}
	assert.ElementsMatch(t, want, (&galaAnalyzer{}).reachedGoPackages("example.com/m/bridge", fresh))
	assert.ElementsMatch(t, want, (&galaAnalyzer{}).reachedGoPackages("example.com/m/bridge", loaded),
		"a package loaded from the cache reaches the same Go packages")
}

// TestReachedGoInfos_Reloads pins that a reached Go package's memoized type
// info is analyzed again once the Go packages' caches are invalidated (a
// persistent worker handed new export files) or the wired source directories
// change, and reused otherwise.
func TestReachedGoInfos_Reloads(t *testing.T) {
	r := &reachedGoInfos{}
	entry := func() *reachedGoInfo { return r.infos["example.com/dep"] }
	r.get("example.com/dep")
	before := entry()
	r.get("example.com/dep")
	assert.Same(t, before, entry(), "reused")
	forgetGoPackages([]string{"example.com/dep"}, false)
	r.get("example.com/dep")
	assert.NotSame(t, before, entry(), "analyzed again after the Go packages' caches were invalidated")
	before = entry()
	r.setGoSrcDirs(map[string]string{"example.com/dep": t.TempDir()})
	r.get("example.com/dep")
	assert.NotSame(t, before, entry(), "analyzed again after the source directories changed")
	assert.NotNil(t, r.goSrcDirs, "with the new directories")
}

// TestReachableGo pins that a reached path is a Go package unless it is a GALA
// package the analyzer loaded: a Go-only package of this repository or of the
// module being compiled is reachable, whatever its path's prefix.
func TestReachableGo(t *testing.T) {
	a := &galaAnalyzer{analyzedPkgs: map[string]*transpiler.RichAST{
		"martianoff/gala/std": {PackageName: "std", Functions: map[string]*transpiler.FunctionMetadata{"std.Some": {}}},
		// A Go-only package a GALA package's import loaded: Go types only.
		"martianoff/gala/x/goonly": {PackageName: "goonly", GoTypeInfo: transpiler.NewGoTypeInfo()},
		"example.com/m/lib":        {PackageName: "lib"},
		"example.com/m/dep":        {PackageName: "dep"},
		"martianoff/gala/x/half":   nil, // still loading
	}}
	a.analyzedPkgImports = map[string][]string{"example.com/m/lib": {"example.com/m/dep"}}
	assert.False(t, a.reachableGo("example.com/m/lib", "martianoff/gala/std"), "a GALA package")
	assert.False(t, a.reachableGo("example.com/m/lib", "example.com/m/dep"), "a package of the closure")
	assert.True(t, a.reachableGo("example.com/m/lib", "martianoff/gala/x/goonly"), "a Go-only package loaded as an import")
	assert.True(t, a.reachableGo("example.com/m/lib", "martianoff/gala/x/half"))
	assert.True(t, a.reachableGo("example.com/m/lib", "martianoff/gala/examples/go_alias_target_bridge"))
	assert.True(t, a.reachableGo("example.com/m/lib", "time"))
}
