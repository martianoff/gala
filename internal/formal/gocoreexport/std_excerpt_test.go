package gocoreexport_test

import (
	"encoding/json"
	"os"
	"regexp"
	"slices"
	"testing"

	"github.com/bazelbuild/rules_go/go/runfiles"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/formal/gocoreexport"
)

// excerptFile is one file of std the excerpt copies from: its name, the
// environment variable holding its runfiles path, and the type specs,
// constants and functions (a method as `Recv.Name`) the excerpt keeps.
type excerptFile struct {
	name, env string
	types     []string
	consts    []string
	funcs     []string
	decls     int
}

// excerptFiles are the declarations formal/Gala/M5/StdExcerpt.lean copies, and
// how many declarations of each file that makes.
var excerptFiles = []excerptFile{
	{name: "immutable.gen.go", env: "STD_IMMUTABLE_GO",
		types: []string{"Immutable"}, funcs: []string{"Immutable.Get", "NewImmutable"}, decls: 3},
	{name: "option.gen.go", env: "STD_OPTION_GO",
		types: []string{"Option", "Some", "None"}, consts: []string{"_Option_Some"},
		funcs: []string{"Some.Apply", "None.Apply", "Option.isSome", "Option.IsDefined"}, decls: 8},
	{name: "tuple.gen.go", env: "STD_TUPLE_GO", types: []string{"Tuple"}, decls: 1},
}

// funcKey is a function declaration's name, `Recv.Name` for a method of a
// type `Recv`, `Recv[T, ..]` or a pointer to one; "" for a receiver of
// another shape, which the excerpt keeps none of.
func funcKey(d obj) string {
	name, _ := d["name"].(string)
	recv, ok := d["recv"].(obj)
	if !ok {
		return name
	}
	ty, _ := recv["type"].(obj)
	for _, wrap := range []string{"star", "index"} {
		if ty["kind"] == wrap {
			ty, _ = ty["x"].(obj)
		}
	}
	base, ok := ty["name"].(string)
	if !ok {
		return ""
	}
	return base + "." + name
}

// keepDecl reports whether a declaration of the file is one the excerpt
// copies, keeping only the copied specs of a type declaration.
func keepDecl(f excerptFile, d obj) bool {
	switch d["kind"] {
	case "func-decl":
		return slices.Contains(f.funcs, funcKey(d))
	case "value-decl":
		for _, s := range list(d["specs"]) {
			for _, n := range list(s.(obj)["names"]) {
				if slices.Contains(f.consts, n.(string)) {
					return true
				}
			}
		}
	case "type-decl":
		var keep []any
		for _, s := range list(d["specs"]) {
			if slices.Contains(f.types, s.(obj)["name"].(string)) {
				keep = append(keep, s)
			}
		}
		d["specs"] = keep
		return len(keep) > 0
	}
	return false
}

// TestStdExcerpt: formal/Gala/M5/StdExcerpt.lean copies declarations of the
// standard library as the gala CLI embeds it (//std:immutable_go,
// //std:option_go and //std:tuple_go, which internal/stdlib embeds; see
// excerptFiles). StdExcerptCheck.lean holds their GoCore JSON, positions and
// imports dropped, and checks that it decodes to stdExcerpt; this test keeps
// that JSON equal to what the exporter writes for the embedded files, so a
// change to either side fails.
func TestStdExcerpt(t *testing.T) {
	var srcs []gocoreexport.Source
	for _, f := range excerptFiles {
		genPath, err := runfiles.Rlocation(os.Getenv(f.env))
		require.NoError(t, err)
		src, err := os.ReadFile(genPath)
		require.NoError(t, err)
		srcs = append(srcs, gocoreexport.Source{Name: f.name, Text: string(src)})
	}
	prog, err := gocoreexport.Export([]gocoreexport.PackageSource{{Path: "martianoff/gala/std", Files: srcs}})
	require.NoError(t, err)
	raw, err := gocoreexport.Marshal(prog)
	require.NoError(t, err)
	doc := decoded(t, raw)
	files := list(list(doc["packages"])[0].(obj)["files"])
	require.Len(t, files, len(excerptFiles))
	for i, f := range excerptFiles {
		file := files[i].(obj)
		var decls []any
		for _, d := range list(file["decls"]) {
			if keepDecl(f, d.(obj)) {
				decls = append(decls, d)
			}
		}
		require.Len(t, decls, f.decls, "the declarations of %s the excerpt copies", f.name)
		file["decls"] = decls
		file["imports"] = []any{}
	}
	walk(doc, func(n obj) { delete(n, "pos"); delete(n, "namePos") })
	want, err := json.Marshal(doc)
	require.NoError(t, err)

	leanPath, err := runfiles.Rlocation(os.Getenv("STD_EXCERPT_CHECK_LEAN"))
	require.NoError(t, err)
	lean, err := os.ReadFile(leanPath)
	require.NoError(t, err)
	m := regexp.MustCompile(`(?s)def stdExcerptJson : String := r#"(.*?)"#`).FindSubmatch(lean)
	require.NotNil(t, m, "stdExcerptJson in StdExcerptCheck.lean")
	require.Equal(t, string(want), string(m[1]),
		"std changed where the excerpt copies it: update formal/Gala/M5/StdExcerpt.lean and the JSON in StdExcerptCheck.lean")
}
