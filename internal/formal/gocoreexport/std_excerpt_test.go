package gocoreexport_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/bazelbuild/rules_go/go/runfiles"
	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/formal/gocoreexport"
)

// excerptDecl reports whether a declaration of std's immutable.gen.go is one
// stdExcerpt copies, keeping only the `Immutable` spec of a type declaration.
func excerptDecl(t *testing.T, d obj) bool {
	t.Helper()
	switch d["kind"] {
	case "func-decl":
		name := d["name"]
		if name == "NewImmutable" {
			return d["recv"] == nil
		}
		if name == "Get" && d["recv"] != nil {
			recv, err := json.Marshal(d["recv"])
			require.NoError(t, err)
			return strings.Contains(string(recv), `"name":"Immutable"`)
		}
	case "type-decl":
		var keep []any
		for _, s := range list(d["specs"]) {
			if s.(obj)["name"] == "Immutable" {
				keep = append(keep, s)
			}
		}
		d["specs"] = keep
		return len(keep) > 0
	}
	return false
}

// TestStdExcerpt: formal/Gala/M5/StdExcerpt.lean copies `Immutable`, its
// `Get` and `NewImmutable` from the standard library as the gala CLI embeds it
// (//std:immutable_go, which internal/stdlib embeds). StdExcerptCheck.lean
// holds their GoCore JSON, positions dropped, and checks that it decodes to
// stdExcerpt; this test keeps that JSON equal to what the exporter writes for
// the embedded file, so a change to either side fails.
func TestStdExcerpt(t *testing.T) {
	genPath, err := runfiles.Rlocation(os.Getenv("STD_IMMUTABLE_GO"))
	require.NoError(t, err)
	src, err := os.ReadFile(genPath)
	require.NoError(t, err)
	prog, err := gocoreexport.Export([]gocoreexport.PackageSource{{
		Path:  "martianoff/gala/std",
		Files: []gocoreexport.Source{{Name: "immutable.gen.go", Text: string(src)}},
	}})
	require.NoError(t, err)
	raw, err := gocoreexport.Marshal(prog)
	require.NoError(t, err)
	doc := decoded(t, raw)
	file := list(list(doc["packages"])[0].(obj)["files"])[0].(obj)
	var decls []any
	for _, d := range list(file["decls"]) {
		if excerptDecl(t, d.(obj)) {
			decls = append(decls, d)
		}
	}
	require.Len(t, decls, 3, "Immutable, Get and NewImmutable")
	file["decls"] = decls
	file["imports"] = []any{}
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
		"std's Immutable, Get or NewImmutable changed: update formal/Gala/M5/StdExcerpt.lean and the JSON in StdExcerptCheck.lean")
}
