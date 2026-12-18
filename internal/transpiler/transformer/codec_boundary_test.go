package transformer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCodec_NoJsonSpecificHardcodingOutsideTypedCodegen guards the Option-C
// codec architecture: the transpiler must not reach into JSON-specific method
// names (WriteString, ReadInt, BeginObject, etc.) as fixed string literals
// anywhere outside the typed codegen dispatcher in codec_typed.go. All such
// references belong in std/json/codec.gala's FieldEncoder/FieldDecoder impls.
//
// If this test fails, the transpiler has likely regressed and reintroduced
// format-specific logic. The fix is to move that logic into a library
// (std/json/codec.gala or a new format peer) and have the transpiler emit
// only calls against the neutral FieldEncoder / FieldDecoder interfaces.
func TestCodec_NoJsonSpecificHardcodingOutsideTypedCodegen(t *testing.T) {
	// Method names that belong exclusively to the FieldEncoder / FieldDecoder
	// interfaces — they are meaningful only at the boundary between the
	// transpiler (which emits calls to them) and the library (which
	// implements them).
	forbidden := []string{
		`"WriteString"`,
		`"WriteInt"`,
		`"WriteInt64"`,
		`"WriteUint64"`,
		`"WriteFloat32"`,
		`"WriteFloat64"`,
		`"WriteBool"`,
		`"WriteRune"`,
		`"WriteNull"`,
		`"WriteKey"`,
		`"WriteStartObject"`,
		`"WriteEndObject"`,
		`"WriteStartArray"`,
		`"WriteEndArray"`,
		`"ReadString"`,
		`"ReadInt64"`,
		`"ReadIntN"`,
		`"ReadUintN"`,
		`"ReadFloat32"`,
		`"ReadFloat64"`,
		`"ReadBool"`,
		`"ReadRune"`,
		`"ReadNull"`,
		// NOTE: "ReadInt", "ReadKey" also live in codec_typed.go but may
		// conflict with unrelated helpers in the transpiler (std.EmbeddedFS
		// has a ReadString method, for instance). We rely on the negative
		// list below to whitelist the typed codegen file.
		`"BeginObject"`,
		`"EndObject"`,
		`"BeginArray"`,
		`"EndArray"`,
	}

	// Files allowed to reference these names.  codec_typed.go is the sole
	// owner of Option-C typed dispatch emission; test files obviously
	// reference them as part of coverage assertions.
	allowed := func(path string) bool {
		base := filepath.Base(path)
		if base == "codec_typed.go" {
			return true
		}
		if strings.HasSuffix(base, "_test.go") {
			return true
		}
		return false
	}

	// Uses that are not codec dispatch, by file and literal, with how many
	// times each occurs. A further occurrence in the same file still fails.
	notCodec := map[string]map[string]int{
		// io.WriteString in the list of Go calls run for their side effects.
		"match.go": {`"WriteString"`: 1},
		// The ReadString method of std.EmbeddedFS, registered by hand (its
		// key and its name).
		"transformer.go": {`"ReadString"`: 2},
	}

	// The sources are data deps of the test (BUILD.bazel), staged in its
	// working directory. Finding none fails: a check that reads nothing
	// passes without checking anything.
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("list the transformer's sources: %v", err)
	}
	scanned := 0
	for _, path := range files {
		if allowed(path) {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		scanned++
		content := string(data)
		for _, needle := range forbidden {
			if strings.Count(content, needle) > notCodec[path][needle] {
				t.Errorf("%s: contains forbidden JSON-specific method literal %s — move format-specific dispatch into std/json/codec.gala", path, needle)
			}
		}
	}
	if scanned == 0 {
		t.Fatal("no transformer source file found to check; stage the package's .go files as data deps of the test")
	}
}
