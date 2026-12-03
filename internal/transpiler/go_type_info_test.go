package transpiler

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// AddImportPathKeys records a package's entries under its import path too, so
// two packages of one name stay apart; HasQualified finds either key.
func TestGoTypeInfoImportPathKeys(t *testing.T) {
	g := NewGoTypeInfo()
	g.Functions["util.Get"] = &GoFuncSignature{Returns: []Type{BasicType{Name: "string"}}}
	g.Types["util.Box"] = &GoTypeData{Kind: "struct"}
	g.Variables["util.Default"] = BasicType{Name: "int"}
	g.Functions["other.Get"] = &GoFuncSignature{}

	g.AddImportPathKeys("util", "example.com/b/util")

	cases := []struct {
		key  string
		want bool
	}{
		{"example.com/b/util.Get", true},
		{"example.com/b/util.Box", true},
		{"example.com/b/util.Default", true},
		{"util.Get", true},
		{"example.com/b/other.Get", false},
		{"example.com/b/util.Missing", false},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.want, g.HasQualified(tc.key), tc.key)
	}
	assert.Same(t, g.Functions["util.Get"], g.Functions["example.com/b/util.Get"])

	t.Run("no-op when the path is the name", func(t *testing.T) {
		g := NewGoTypeInfo()
		g.Functions["strings.Cut"] = &GoFuncSignature{}
		g.AddImportPathKeys("strings", "strings")
		assert.Len(t, g.Functions, 1)
	})
	t.Run("nil info", func(t *testing.T) {
		var g *GoTypeInfo
		g.AddImportPathKeys("util", "example.com/util")
		assert.False(t, g.HasQualified("example.com/util.Get"))
	})
}

// TestGoTypeInfoReached pins #1472/#1494: a Go package an imported GALA
// package's API reaches answers a type or alias lookup by the key made for it
// (ReachedKey), loaded once and only when such a key is looked up. It answers
// no key a bare name qualifies, which the file may bind to another package
// (its own Go `log`, a GALA package `io`), not even for a one-element path,
// and declares no name: DeclaresType and HasQualified, which the qualifier
// and declared-name checks read, do not see it.
func TestGoTypeInfoReached(t *testing.T) {
	timeInfo := NewGoTypeInfo()
	timeInfo.Types["time.Time"] = &GoTypeData{Kind: "struct"}
	tmplInfo := NewGoTypeInfo()
	tmplInfo.Types["template.Template"] = &GoTypeData{Kind: "struct"}
	tmplInfo.Types["text/template.Template"] = tmplInfo.Types["template.Template"]
	osInfo := NewGoTypeInfo()
	osInfo.TypeAliases["os.FileInfo"] = NamedType{Package: "fs", Name: "FileInfo", ImportPath: "io/fs"}
	loads := map[string]int{}
	loader := func(path string, info *GoTypeInfo) func() *GoTypeInfo {
		return func() *GoTypeInfo {
			loads[path]++
			return info
		}
	}
	g := NewGoTypeInfo()
	g.Types["bridge.Own"] = &GoTypeData{Kind: "named"}
	g.AddReached("time", loader("time", timeInfo))
	g.AddReached("text/template", loader("text/template", tmplInfo))
	g.AddReached("os", loader("os", osInfo))

	cases := []struct {
		name, key string
		want      *GoTypeData
		loads     map[string]int
	}{
		{"own record, nothing loaded", "bridge.Own", g.Types["bridge.Own"], map[string]int{}},
		{"a reached package's record", ReachedKey("time", "Time"), timeInfo.Types["time.Time"], map[string]int{"time": 1}},
		{"a reached package's record, by a longer path", ReachedKey("text/template", "Template"), tmplInfo.Types["template.Template"], map[string]int{"text/template": 1}},
		{"no reached package answers a bare key", "time.Time", nil, map[string]int{}},
		{"nor a bare name of a longer path", "template.Template", nil, map[string]int{}},
		{"a path nothing reached has", ReachedKey("net", "Conn"), nil, map[string]int{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fresh := NewGoTypeInfo()
			fresh.Merge(g) // Merge carries the reached packages, not yet loaded
			for k := range loads {
				delete(loads, k)
			}
			assert.Same(t, c.want, fresh.GetTypeData(c.key))
			fresh.GetTypeData(c.key)
			assert.Equal(t, c.loads, loads, "loaded once, and only what the key names")
		})
	}

	assert.Equal(t, NamedType{Package: "fs", Name: "FileInfo", ImportPath: "io/fs"}, g.ResolveTypeAlias(ReachedKey("os", "FileInfo")), "a reached package's alias")
	assert.Nil(t, g.ResolveTypeAlias("os.FileInfo"))
	assert.True(t, g.Reaches("time"))
	assert.False(t, g.Reaches("net"))
	assert.False(t, g.DeclaresType("time", "Time"), "a reached package declares no name")
	assert.False(t, g.HasQualified("time.Time"), "a reached package declares no qualified name")
}
