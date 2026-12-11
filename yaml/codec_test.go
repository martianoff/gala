package yaml

import (
	"fmt"
	"strconv"
	"strings"
	"testing"
)

// ----- Encoder unit tests --------------------------------------------------

func TestEncoder_FlatMapping(t *testing.T) {
	e := NewYamlEncoder()
	e.WriteStartObject()
	e.WriteKey("name")
	e.WriteString("auth")
	e.WriteKey("port")
	e.WriteInt(8080)
	e.WriteKey("tls")
	e.WriteBool(true)
	e.WriteEndObject()

	got := e.String()
	want := "name: auth\nport: 8080\ntls: true"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEncoder_NestedMapping(t *testing.T) {
	e := NewYamlEncoder()
	e.WriteStartObject()
	e.WriteKey("project")
	e.WriteStartObject()
	e.WriteKey("name")
	e.WriteString("auth")
	e.WriteKey("repo")
	e.WriteString(".")
	e.WriteEndObject()
	e.WriteKey("team")
	e.WriteString("Skunkworks")
	e.WriteEndObject()

	want := strings.Join([]string{
		"project:",
		"  name: auth",
		"  repo: .",
		"team: Skunkworks",
	}, "\n")
	if got := e.String(); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEncoder_SequenceOfScalars(t *testing.T) {
	e := NewYamlEncoder()
	e.WriteStartObject()
	e.WriteKey("tags")
	e.WriteStartArray()
	e.WriteString("a")
	e.WriteString("b")
	e.WriteString("c")
	e.WriteEndArray()
	e.WriteEndObject()

	want := "tags:\n  - a\n  - b\n  - c"
	if got := e.String(); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEncoder_SequenceOfMappings_Compact(t *testing.T) {
	e := NewYamlEncoder()
	e.WriteStartObject()
	e.WriteKey("members")
	e.WriteStartArray()

	e.WriteStartObject()
	e.WriteKey("role")
	e.WriteString("lead")
	e.WriteKey("name")
	e.WriteString("Iris")
	e.WriteEndObject()

	e.WriteStartObject()
	e.WriteKey("role")
	e.WriteString("engineer")
	e.WriteKey("name")
	e.WriteString("Felix")
	e.WriteEndObject()

	e.WriteEndArray()
	e.WriteEndObject()

	want := strings.Join([]string{
		"members:",
		"  - role: lead",
		"    name: Iris",
		"  - role: engineer",
		"    name: Felix",
	}, "\n")
	if got := e.String(); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestEncoder_QuotesReservedAndNumeric(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"plain", "plain"},
		{"true", `"true"`},
		{"42", `"42"`},
		{"3.14", `"3.14"`},
		{"null", `"null"`},
		{"yes", `"yes"`},
		{"", `""`},
		{"has: colon-space", `"has: colon-space"`},
		{"trailing space ", `"trailing space "`},
		{"line1\nline2", `"line1\nline2"`},
		{"#comment", `"#comment"`},
		// A trailing colon would read back as a mapping key.
		{"key:", `"key:"`},
		{"normal text", "normal text"},
	}
	for _, c := range cases {
		got := encodeString(c.in)
		if got != c.want {
			t.Errorf("encodeString(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// ----- Decoder unit tests --------------------------------------------------

func TestDecoder_FlatMapping(t *testing.T) {
	d := NewYamlDecoder("name: auth\nport: 8080\ntls: true\n")
	d.StartObject()

	if k := d.ReadKey(); k != "name" {
		t.Fatalf("key1 = %q", k)
	}
	if s := d.ReadString(); s != "auth" {
		t.Fatalf("name = %q", s)
	}
	if k := d.ReadKey(); k != "port" {
		t.Fatalf("key2 = %q", k)
	}
	if n := d.ReadInt(); n != 8080 {
		t.Fatalf("port = %d", n)
	}
	if k := d.ReadKey(); k != "tls" {
		t.Fatalf("key3 = %q", k)
	}
	if b := d.ReadBool(); !b {
		t.Fatalf("tls = false")
	}
	if d.HasMoreFields() {
		t.Fatalf("expected no more fields")
	}
	d.EndObject()
}

func TestDecoder_NestedAndSequences(t *testing.T) {
	src := strings.Join([]string{
		"project:",
		"  name: auth-service",
		"  repo: .",
		"members:",
		"  - role: team_lead",
		"    name: Iris",
		"  - role: engineer",
		"    name: Felix",
	}, "\n")

	d := NewYamlDecoder(src)
	d.StartObject()

	if k := d.ReadKey(); k != "project" {
		t.Fatalf("key project, got %q", k)
	}
	d.StartObject()
	d.ReadKey() // name
	if s := d.ReadString(); s != "auth-service" {
		t.Fatalf("project.name = %q", s)
	}
	d.ReadKey() // repo
	if s := d.ReadString(); s != "." {
		t.Fatalf("project.repo = %q", s)
	}
	d.EndObject()

	if k := d.ReadKey(); k != "members" {
		t.Fatalf("key members, got %q", k)
	}
	d.StartArray()

	d.StartObject()
	d.ReadKey()
	if s := d.ReadString(); s != "team_lead" {
		t.Fatalf("member0.role = %q", s)
	}
	d.ReadKey()
	if s := d.ReadString(); s != "Iris" {
		t.Fatalf("member0.name = %q", s)
	}
	d.EndObject()

	d.StartObject()
	d.ReadKey()
	if s := d.ReadString(); s != "engineer" {
		t.Fatalf("member1.role = %q", s)
	}
	d.ReadKey()
	if s := d.ReadString(); s != "Felix" {
		t.Fatalf("member1.name = %q", s)
	}
	d.EndObject()

	if d.HasMoreElements() {
		t.Fatalf("expected only 2 members")
	}
	d.EndArray()
	d.EndObject()
}

func TestDecoder_LiteralBlockScalar(t *testing.T) {
	src := strings.Join([]string{
		"personality: |",
		"  Calm and",
		"  decisive.",
		"name: Iris",
	}, "\n")
	d := NewYamlDecoder(src)
	d.StartObject()
	d.ReadKey() // personality
	got := d.ReadString()
	want := "Calm and\ndecisive.\n"
	if got != want {
		t.Fatalf("personality = %q, want %q", got, want)
	}
	d.ReadKey() // name
	if s := d.ReadString(); s != "Iris" {
		t.Fatalf("name = %q", s)
	}
	d.EndObject()
}

func TestDecoder_QuotedAndComments(t *testing.T) {
	src := strings.Join([]string{
		`# comment line`,
		`label: "has: colon and \"quote\""    # trailing comment`,
		`note: 'single ''quoted'''`,
		`number: "42"`,
	}, "\n")
	d := NewYamlDecoder(src)
	d.StartObject()
	d.ReadKey()
	if s := d.ReadString(); s != `has: colon and "quote"` {
		t.Fatalf("label = %q", s)
	}
	d.ReadKey()
	if s := d.ReadString(); s != `single 'quoted'` {
		t.Fatalf("note = %q", s)
	}
	d.ReadKey()
	if s := d.ReadString(); s != `42` {
		t.Fatalf("number = %q", s)
	}
	d.EndObject()
}

// ----- Double-quoted escapes -------------------------------------------------

// Double-quoted scalars follow the YAML 1.2 escape set. \x, \u and \U name
// Unicode code points and decode to UTF-8; the one-character escapes cover the
// C0 controls and the Unicode line/space characters.
func TestDecoder_DoubleQuotedEscapes(t *testing.T) {
	tests := []struct {
		name, quoted, want string
	}{
		{"common escapes", `"a\tb\nc\r\"d\"\\e\/f"`, "a\tb\nc\r\"d\"\\e/f"},
		{"control escapes", `"\0\a\b\v\f\e"`, "\x00\a\b\v\f\x1b"},
		{"escaped space and tab", `"\ x\	y"`, " x\ty"},
		{"unicode line and space characters", `"\N\_\L\P"`, "\u0085\u00a0\u2028\u2029"},
		{"8-bit code point", `"caf\xe9"`, "café"},
		{"16-bit code point", `"caf\u00e9"`, "café"},
		{"32-bit code point", `"smile \U0001F600"`, "smile 😀"},
		{"ASCII control from the encoder", `"bell\x07"`, "bell\a"},
		{"highest code point", `"\U0010FFFF"`, "\U0010FFFF"},
		{"escaped backslash before a letter", `"\\q"`, `\q`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewYamlDecoder("value: " + tt.quoted + "\n" + tt.quoted + ": key")
			d.StartObject()
			d.ReadKey()
			if got := d.ReadString(); got != tt.want {
				t.Errorf("value %s = %q, want %q", tt.quoted, got, tt.want)
			}
			if got := d.ReadKey(); got != tt.want {
				t.Errorf("key %s = %q, want %q", tt.quoted, got, tt.want)
			}
			d.ReadString()
			d.EndObject()
		})
	}
}

// An escape YAML does not define fails the decode (#1316), in a value and in
// a key alike, instead of reaching the string as written.
func TestDecoder_UndefinedEscapesFail(t *testing.T) {
	tests := []struct{ quoted, escape string }{
		{`"\q"`, `\q`},
		{`"a\qb"`, `\q`},
		{`"\'"`, `\'`},
		{`"bad\xZZ!"`, `\xZZ`},
		{`"\x4"`, `\x4`},
		{`"\x4\n"`, `\x4`},
		{`"\u12 abc"`, `\u12`},
		{`"short\u00e"`, `\u00e`},
		{`"\u00g9"`, `\u00g9`},
		{`"\uD800"`, `\uD800`},
		{`"\U00110000"`, `\U00110000`},
		{`"\U0000"`, `\U0000`},
		{`"\U80000000"`, `\U80000000`},
		{`"\UFFFFFFFF"`, `\UFFFFFFFF`},
		{`"\é"`, `\é`},
		{`"\x4é"`, `\x4é`},
		{`"\uDE00"`, `\uDE00`},
		{`"\uD83D x"`, `\uD83D`},
		{`"\uD83D\uD83D"`, `\uD83D`},
		{"\"\\\x7f\"", `"\\\x7f"`},
		{`"\uD83D\uFFFD"`, `\uD83D`},
	}
	for _, tt := range tests {
		want := "yaml: invalid escape " + tt.escape + " in double-quoted scalar"
		for _, src := range []string{"k: " + tt.quoted, tt.quoted + ": v"} {
			_, _, err := readKeyValue(src)
			if err != want {
				t.Errorf("%s: error %q, want %q", src, err, want)
			}
		}
	}
}

// Bodies the parser never passes on still fail cleanly: one that ends in a
// lone backslash, and one with an invalid UTF-8 byte (the decoder replaces
// those before parsing), whose escape is quoted in the error.
func TestUnescapeDoubleQuoted_UnreachableBodies(t *testing.T) {
	tests := []struct{ body, want string }{
		{`a\`, `yaml: invalid escape \ in double-quoted scalar`},
		{"a\\\xff", `yaml: invalid escape "\\\xff" in double-quoted scalar`},
	}
	for _, tt := range tests {
		func() {
			defer func() {
				if r := fmt.Sprint(recover()); r != tt.want {
					t.Errorf("unescapeDoubleQuoted(%q) panicked with %q, want %q", tt.body, r, tt.want)
				}
			}()
			unescapeDoubleQuoted(tt.body)
		}()
	}
}

// A high and a low surrogate written as two escapes, as JSON writes a
// character above U+FFFF, decode to that character; either half alone is an
// error. The escapes are built from bytes, and their length checked, so that
// no editor can turn them into the character they name.
func TestDecoder_SurrogatePairEscape(t *testing.T) {
	high := string([]byte{'\\', 'u', 'D', '8', '3', 'D'})
	low := string([]byte{'\\', 'u', 'D', 'E', '0', '0'})
	if len(high) != 6 || len(low) != 6 {
		t.Fatalf("escape lengths %d and %d, want 6 and 6", len(high), len(low))
	}
	want := string(rune(0x1F600))
	for _, pair := range []string{high + low, strings.ToLower(high + low)} {
		if _, s, err := readKeyValue(`k: "` + pair + ` x"`); s != want+" x" || err != "" {
			t.Errorf("value %s => (%q, error %q), want %q", pair, s, err, want+" x")
		}
		if k, _, err := readKeyValue(`"` + pair + ` x": v`); k != want+" x" || err != "" {
			t.Errorf("key %s => (%q, error %q), want %q", pair, k, err, want+" x")
		}
	}
	for _, half := range []string{high, low, low + high} {
		wantErr := "yaml: invalid escape " + half[:6] + " in double-quoted scalar"
		for _, src := range []string{`k: "` + half + `"`, `"` + half + `": v`} {
			if _, _, err := readKeyValue(src); err != wantErr {
				t.Errorf("%s => error %q, want %q", src, err, wantErr)
			}
		}
	}
}

// Strings the encoder double-quotes decode back to the original.
func TestEncoderDecoder_QuotedStringRoundTrip(t *testing.T) {
	for _, s := range []string{"tab\tand\nnewline", "ctrl\x01\x1f", `quote " and \ backslash`, "café 😀", " padded "} {
		e := NewYamlEncoder()
		e.WriteStartObject()
		e.WriteKey("v")
		e.WriteString(s)
		e.WriteEndObject()

		d := NewYamlDecoder(e.String())
		d.StartObject()
		d.ReadKey()
		if got := d.ReadString(); got != s {
			t.Errorf("round trip of %q through %q = %q", s, e.String(), got)
		}
		d.EndObject()
	}
}

// A string that would read as a "..." document marker at column 0 is
// quoted, so a root scalar or a top-level key reads back as itself
// (#1404).
func TestEncoderDecoder_DocumentMarkerText(t *testing.T) {
	for _, s := range []string{"...", "... done", "--- x"} {
		e := NewYamlEncoder()
		e.WriteString(s)
		if got := NewYamlDecoder(e.String()).ReadString(); got != s {
			t.Errorf("root %q through %q = %q", s, e.String(), got)
		}

		e = NewYamlEncoder()
		e.WriteStartObject()
		e.WriteKey(s)
		e.WriteInt(1)
		e.WriteEndObject()
		d := NewYamlDecoder(e.String())
		d.StartObject()
		if k := d.ReadKey(); k != s {
			t.Errorf("key %q through %q = %q", s, e.String(), k)
		}
	}
}

// ----- Document roots and comments -------------------------------------------

// A key ending in ':' is quoted, so it reads back as the same key rather than
// as a nested mapping.
func TestEncoderDecoder_KeyWithTrailingColon(t *testing.T) {
	e := NewYamlEncoder()
	e.WriteStartObject()
	e.WriteKey("key:")
	e.WriteString("v")
	e.WriteEndObject()

	d := NewYamlDecoder(e.String())
	d.StartObject()
	if k := d.ReadKey(); k != "key:" {
		t.Fatalf("key = %q, document:\n%s", k, e.String())
	}
	if s := d.ReadString(); s != "v" {
		t.Fatalf("value = %q", s)
	}
	d.EndObject()
}

// A one-line document is a scalar, and a trailing comment is not part of it,
// as for a mapping value.
func TestDecoder_RootScalarComment(t *testing.T) {
	if s := NewYamlDecoder("abc # note").ReadString(); s != "abc" {
		t.Errorf("ReadString = %q, want %q", s, "abc")
	}
	if n := NewYamlDecoder("42 # answer").ReadInt(); n != 42 {
		t.Errorf("ReadInt = %d, want 42", n)
	}
	if s := NewYamlDecoder(`"a # b"`).ReadString(); s != "a # b" {
		t.Errorf("quoted ReadString = %q, want %q", s, "a # b")
	}
}

func TestDecoder_SequenceItemComment(t *testing.T) {
	d := NewYamlDecoder("- abc # note\n- 2 # two")
	d.StartArray()
	if s := d.ReadString(); s != "abc" {
		t.Errorf("item 0 = %q, want %q", s, "abc")
	}
	if n := d.ReadInt(); n != 2 {
		t.Errorf("item 1 = %d, want 2", n)
	}
	if d.HasMoreElements() {
		t.Fatalf("expected no more elements")
	}
	d.EndArray()
}

// An empty document is null — an Option root decodes it as None — and still
// reads as an empty mapping where a struct is expected.
func TestDecoder_EmptyDocumentIsNull(t *testing.T) {
	for _, src := range []string{"", "# only a comment\n"} {
		d := NewYamlDecoder(src)
		if !d.IsNull() {
			t.Fatalf("IsNull(%q) = false", src)
		}
		d.ReadNull()

		d = NewYamlDecoder(src)
		d.StartObject()
		if d.HasMoreFields() {
			t.Fatalf("empty document %q has fields", src)
		}
		d.EndObject()
	}
	if NewYamlDecoder("{}").IsNull() {
		t.Fatalf(`IsNull("{}") = true`)
	}
}

// ----- Quoted scalars --------------------------------------------------------

// readKeyValue decodes a one-pair mapping and returns its key and the string
// read for its value, or the error the decode panicked with.
func readKeyValue(src string) (k string, s string, err string) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Sprint(r)
		}
	}()
	d := NewYamlDecoder(src)
	d.StartObject()
	k = d.ReadKey()
	s = d.ReadString()
	d.EndObject()
	return k, s, ""
}

// readValueOf decodes "k: <value>" and returns the string read for k, or the
// error the decode panicked with.
func readValueOf(value string) (string, string) {
	_, s, err := readKeyValue("k: " + value)
	return s, err
}

func unterminated(s string) string { return fmt.Sprintf("yaml: unterminated quoted scalar %q", s) }

func textAfter(s string) string {
	return fmt.Sprintf("yaml: unexpected text after quoted scalar %q", s)
}

// A scalar that starts with a quote is exactly one quoted scalar, optionally
// followed by a comment (#1296). Anything else is a decode error rather than
// plain text that keeps the quote.
func TestDecoder_QuotedScalarMustBeWellFormed(t *testing.T) {
	tests := []struct{ value, want, wantErr string }{
		{`"abc"`, "abc", ""},
		{`'abc'`, "abc", ""},
		{`""`, "", ""},
		{`''`, "", ""},
		{`"a\"b"`, `a"b`, ""},
		{`"a\\"`, `a\`, ""},
		{`'it''s'`, "it's", ""},
		{`''''`, "'", ""},
		{`"it's"`, "it's", ""},
		{`'say "hi"'`, `say "hi"`, ""},
		{`"a # b"`, "a # b", ""},
		{`"abc"   # comment`, "abc", ""},
		{`'abc' # comment`, "abc", ""},
		{`abc"`, `abc"`, ""},
		{`it's`, "it's", ""},

		{`"abc`, "", unterminated(`"abc`)},
		{`'abc`, "", unterminated(`'abc`)},
		{`"`, "", unterminated(`"`)},
		{`'`, "", unterminated(`'`)},
		{`"abc\"`, "", unterminated(`"abc\"`)},
		{`'it''s`, "", unterminated(`'it''s`)},
		{`"abc" trailing`, "", textAfter(`"abc" trailing`)},
		{`'abc' trailing`, "", textAfter(`'abc' trailing`)},
		{`"a" "b"`, "", textAfter(`"a" "b"`)},
		{`"abc"#x`, "", textAfter(`"abc"#x`)},
	}
	for _, tt := range tests {
		got, err := readValueOf(tt.value)
		if err != tt.wantErr || got != tt.want {
			t.Errorf("k: %s => (%q, error %q), want (%q, error %q)", tt.value, got, err, tt.want, tt.wantErr)
		}
	}
}

// The same rule holds for a sequence item, a quoted key's value and a
// one-line document.
func TestDecoder_QuotedScalarContexts(t *testing.T) {
	tests := []struct{ src, wantErr string }{
		{"- \"abc", unterminated(`"abc`)},
		{"- 'abc' trailing", textAfter(`'abc' trailing`)},
		{"\"k\": \"abc", unterminated(`"abc`)},
		{"\"abc", unterminated(`"abc`)},
	}
	for _, tt := range tests {
		func() {
			defer func() {
				if r := recover(); r != tt.wantErr {
					t.Errorf("NewYamlDecoder(%q) panicked with %v, want %q", tt.src, r, tt.wantErr)
				}
			}()
			NewYamlDecoder(tt.src)
		}()
	}
}

// A comment after a quoted key's value is not part of the value, as it is
// not after a plain key's. A '#' with no white space before it is text.
func TestDecoder_QuotedKeyValueComment(t *testing.T) {
	tests := []struct{ src, want string }{
		{`"k": "v" # note`, "v"},
		{`"k": v # note`, "v"},
		{`'k': 'v' # note`, "v"},
		{`"k":v # note`, "v"},
		{`"k":#v`, "#v"},
		{`"k":#v # note`, "#v"},
		{`"k": v#w`, "v#w"},
	}
	for _, tt := range tests {
		if k, s, err := readKeyValue(tt.src); k != "k" || s != tt.want || err != "" {
			t.Errorf("%s => (%q, %q, error %q), want (%q, %q)", tt.src, k, s, err, "k", tt.want)
		}
	}
}

// ----- Block sequences at their key's indentation ----------------------------

// dumpNode writes a parsed document in a compact flow form, so that two
// documents can be compared by their structure.
func dumpNode(n *yNode) string { return dumpWith(n, func(s string) string { return s }) }

// dumpQuoted is dumpNode with every scalar and key quoted, so a string
// reads apart from a nested collection.
func dumpQuoted(n *yNode) string { return dumpWith(n, strconv.Quote) }

// dumpWith dumps n, writing each scalar and key with text.
func dumpWith(n *yNode, text func(string) string) string {
	switch {
	case n == nil:
		return "<nil>"
	case n.kind == yScalar && n.nullish:
		return "<null>"
	case n.kind == yScalar:
		return text(n.scalar)
	case n.kind == ySeq:
		items := make([]string, len(n.seq))
		for i, c := range n.seq {
			items[i] = dumpWith(c, text)
		}
		return "[" + strings.Join(items, ", ") + "]"
	default:
		pairs := make([]string, len(n.mapKeys))
		for i, k := range n.mapKeys {
			pairs[i] = text(k) + ": " + dumpWith(n.mapVals[i], text)
		}
		return "{" + strings.Join(pairs, ", ") + "}"
	}
}

// parseDump parses src and dumps it, or returns the error the parse
// panicked with.
func parseDump(src string) string { return parseDumpWith(src, dumpNode) }

// parseDumpQuoted is parseDump with dumpQuoted.
func parseDumpQuoted(src string) string { return parseDumpWith(src, dumpQuoted) }

func parseDumpWith(src string, dump func(*yNode) string) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = "error: " + fmt.Sprint(r)
		}
	}()
	return dump(parseYAML(src))
}

// A block sequence that is a mapping value may sit at the key's own
// indentation (#1295), as kubectl writes it. Each document parses to the
// same structure as its indented form.
func TestDecoder_SequenceAtKeyIndent(t *testing.T) {
	tests := []struct{ name, zero, indented, want string }{
		{
			"root key",
			"items:\n- 1\n- 2",
			"items:\n  - 1\n  - 2",
			"{items: [1, 2]}",
		},
		{
			"keys before and after",
			"a: x\nitems:\n- 1\n- 2\nb: y",
			"a: x\nitems:\n  - 1\n  - 2\nb: y",
			"{a: x, items: [1, 2], b: y}",
		},
		{
			"quoted key with a comment",
			"\"items\": # list\n- 1\n- 2",
			"\"items\": # list\n  - 1\n  - 2",
			"{items: [1, 2]}",
		},
		{
			"two sequences in a row",
			"n:\n- 1\nm:\n- 2\n- 3",
			"n:\n  - 1\nm:\n  - 2\n  - 3",
			"{n: [1], m: [2, 3]}",
		},
		{
			"nested mapping key",
			"spec:\n  containers:\n  - name: app\n    image: img\n  - name: side\n  restart: Always",
			"spec:\n  containers:\n    - name: app\n      image: img\n    - name: side\n  restart: Always",
			"{spec: {containers: [{name: app, image: img}, {name: side}], restart: Always}}",
		},
		{
			"key inside a sequence item",
			"- name: app\n  ports:\n  - 80\n  - 443\n  image: img",
			"- name: app\n  ports:\n    - 80\n    - 443\n  image: img",
			"[{name: app, ports: [80, 443], image: img}]",
		},
		{
			"first key of a sequence item",
			"- args:\n  - run\n  image: img",
			"- args:\n    - run\n  image: img",
			"[{args: [run], image: img}]",
		},
		{
			"sequence of sequences",
			"m:\n-\n  - 1\n  - 2\n-\n  - 3",
			"m:\n  -\n    - 1\n    - 2\n  -\n    - 3",
			"{m: [[1, 2], [3]]}",
		},
		{
			"empty items and comments",
			"m:\n# note\n-\n- x # c\nk: v",
			"m:\n  # note\n  -\n  - x # c\nk: v",
			"{m: [<null>, x], k: v}",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDump(tt.zero); got != tt.want {
				t.Errorf("zero-indented:\n%s\n=> %s, want %s", tt.zero, got, tt.want)
			}
			if got := parseDump(tt.indented); got != tt.want {
				t.Errorf("indented:\n%s\n=> %s, want %s", tt.indented, got, tt.want)
			}
		})
	}
}

// A key of a sequence item whose value is on the lines below no longer ends
// the item: the keys after it belong to the same item.
func TestDecoder_SequenceItemKeysAfterBlockValue(t *testing.T) {
	tests := []struct{ src, want string }{
		{"- a:\n    x: 1\n  b: 2", "[{a: {x: 1}, b: 2}]"},
		{"- a:\n  b: 2", "[{a: <null>, b: 2}]"},
		{"- a:\n    - 1\n  b: 2\n- c: 3", "[{a: [1], b: 2}, {c: 3}]"},
		// The item's keys line up with the first key, wherever the spaces
		// after the dash put it.
		{"-   a: 1\n    b: 2", "[{a: 1, b: 2}]"},
		{"-   a:\n    - 1\n    b: 2", "[{a: [1], b: 2}]"},
		// A line at the first key's column is a sibling key, not its value.
		{"-  a:\n   x: 1", "[{a: <null>, x: 1}]"},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}
}

// What is not a value of the key before it still fails: a sequence after a
// key that has an inline value, and a sequence less indented than its key.
func TestDecoder_SequenceAtKeyIndentErrors(t *testing.T) {
	tests := []struct{ src, want string }{
		{"a: x\n- 1", "error: yaml: unexpected content at line 2"},
		{"a:\n  b:\n- 1", "error: yaml: unexpected content at line 3"},
		{"- a: x\n  - 1", "error: yaml: unexpected indent at line 2"},
		{"-   a:\n  - 1", "error: yaml: unexpected indent at line 2"},
		{"-  a:\n  - 1\n  b: 2", "error: yaml: unexpected indent at line 2"},
		// The item's later keys must line up with its first key.
		{"-  a: 1\n  b: 2", "error: yaml: unexpected indent at line 2"},
		{"-   a:\n   x: 1", "error: yaml: unexpected indent at line 2"},
		{"-   a:\n   - 1", "error: yaml: unexpected indent at line 2"},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}
}

// ----- Quotes inside keys and plain scalars ----------------------------------

// A quote starts a quoted scalar only as its first character (#1314): inside
// a plain key or value it is text, so it hides neither the key's colon nor a
// comment. A single-quoted key may hold a quote written twice (#1315).
func TestDecoder_QuotesInsideScalars(t *testing.T) {
	tests := []struct{ src, key, value string }{
		{"it's: 1", "it's", "1"},
		{`say "hi: there`, `say "hi`, "there"},
		{`a"b: c # note`, `a"b`, "c"},
		{"S: it's # note", "S", "it's"},
		{`S: a"b # note`, "S", `a"b`},
		{"S: it's", "S", "it's"},
		{"'it''s': 1", "it's", "1"},
		{"'a''b''': v", "a'b'", "v"},
		{"'': v", "", "v"},
		{`"k\"q": v`, `k"q`, "v"},
		{"S: 'it''s' # note", "S", "it's"},
		{"'k': 'v # w' # note", "k", "v # w"},
		{`"k": "a # b" # note`, "k", "a # b"},
	}
	for _, tt := range tests {
		if k, s, err := readKeyValue(tt.src); k != tt.key || s != tt.value || err != "" {
			t.Errorf("%s => (%q, %q, error %q), want (%q, %q)", tt.src, k, s, err, tt.key, tt.value)
		}
	}
}

// The same holds for a sequence item, and for a key the encoder writes
// plain: a map with the key it's reads back.
func TestDecoder_QuotesInsideScalarsElsewhere(t *testing.T) {
	d := NewYamlDecoder("- it's # note\n- it's: 1")
	d.StartArray()
	if s := d.ReadString(); s != "it's" {
		t.Errorf("item 0 = %q, want %q", s, "it's")
	}
	d.StartObject()
	if k := d.ReadKey(); k != "it's" {
		t.Errorf("item 1 key = %q, want %q", k, "it's")
	}
	if n := d.ReadInt(); n != 1 {
		t.Errorf("item 1 value = %d, want 1", n)
	}
	d.EndObject()
	d.EndArray()

	e := NewYamlEncoder()
	e.WriteStartObject()
	e.WriteKey("it's")
	e.WriteInt(1)
	e.WriteEndObject()
	d = NewYamlDecoder(e.String())
	d.StartObject()
	if k := d.ReadKey(); k != "it's" {
		t.Errorf("encoded %q: key = %q, want %q", e.String(), k, "it's")
	}
	if n := d.ReadInt(); n != 1 {
		t.Errorf("encoded value = %d, want 1", n)
	}
	d.EndObject()
}

// A "- key: value" item splits the pair before it drops a comment, so a
// quoted value holding " #" stays whole, as in a mapping line.
func TestDecoder_CompactItemQuotedValueWithHash(t *testing.T) {
	tests := []struct{ src, want string }{
		{`- k: "a # b"`, "[{k: a # b}]"},
		{`- k: "a # b" # note`, "[{k: a # b}]"},
		{`- "k": 'a # b' # note`, "[{k: a # b}]"},
		{`- k: it's # note`, "[{k: it's}]"},
		{"- k: v\n  j: \"c # d\" # note", "[{k: v, j: c # d}]"},
		{"- # note: x", "[<null>]"},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}

	// An item whose first value the encoder quotes for its " #" reads back.
	e := NewYamlEncoder()
	e.WriteStartArray()
	e.WriteStartObject()
	e.WriteKey("S")
	e.WriteString("a # b")
	e.WriteEndObject()
	e.WriteEndArray()
	if got, want := parseDump(e.String()), "[{S: a # b}]"; got != want {
		t.Errorf("encoded %q => %s, want %s", e.String(), got, want)
	}
}

// A ": " inside a comment is not a key's colon.
func TestDecoder_ColonInCommentIsNotAKey(t *testing.T) {
	tests := []struct{ src, want string }{
		{"hello # note: x", "hello"},
		{"k: v # note: x", "{k: v}"},
		{"k: v\ntitle # the user's: x", "error: yaml: expected 'key:' at line 2, got \"title # the user's: x\""},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}
}

// Quotes in the middle of a plain scalar hide nothing (YAML 1.2): a ": "
// after them still makes a key, and a " #" after them still starts a
// comment. A value with either has to be quoted as a whole.
func TestDecoder_QuotedPartOfPlainScalar(t *testing.T) {
	tests := []struct{ src, want string }{
		{`- echo "Status: ok"`, `[{echo "Status: ok"}]`},
		{`k: echo "a # b"`, `{k: echo "a}`},
		{`- "echo Status: ok"`, `[echo Status: ok]`},
		{`k: 'echo "a # b"'`, `{k: echo "a # b"}`},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}
}

// A document that is a literal block reads as a string, whatever its body
// holds: a ": " in it does not make a key.
func TestDecoder_BareLiteralBlockIsAString(t *testing.T) {
	if got, want := parseDump("|\n  a: b\n  c\n"), "a: b\nc\n"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// ----- Blocks opened on a sequence item's line ------------------------------

// A sequence item can open a literal block ("- |") or a nested sequence
// ("- - x") on the dash's line, and a literal block on an item's first key
// ends where the item's next key starts (#1320).
func TestDecoder_BlocksOnSequenceItemLine(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"literal item", "script:\n- |\n  echo hi\n  echo bye\n- make", "{script: [echo hi\necho bye\n, make]}"},
		{"literal item, strip", "- |-\n  a\n- b", "[a, b]"},
		{"literal item, indented", "script:\n  - |\n    echo hi\n  - make", "{script: [echo hi\n, make]}"},
		{"literal on the first key", "- run: |\n    echo hi\n  name: x", "[{run: echo hi\n, name: x}]"},
		{"empty literal on the first key", "- run: |\n  name: x", "[{run: , name: x}]"},
		{"literal on a later key", "- name: x\n  run: |\n    echo hi\n  shell: sh", "[{name: x, run: echo hi\n, shell: sh}]"},
		{"nested sequence", "- - x\n  - y\n- z", "[[x, y], z]"},
		{"nested sequence of mappings", "- - a: 1\n    b: 2\n  - a: 3", "[[{a: 1, b: 2}, {a: 3}]]"},
		{"nested sequence under a key", "m:\n- - 1\n  - 2\n- - 3", "{m: [[1, 2], [3]]}"},
		{"nested bare dash", "- -\n  - x", "[[<null>, x]]"},
		{"three levels", "- - - x", "[[[x]]]"},
		{"literal item one level down", "- - |\n    a\n- b", "[[a\n], b]"},
		{"literal on a nested item's first key", "- - run: |\n    name: x", "[[{run: , name: x}]]"},
		{"literal on a nested item's first key, with body", "- - run: |\n      echo hi\n    name: x", "[[{run: echo hi\n, name: x}]]"},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%s: %q => %s, want %s", tt.name, tt.src, got, tt.want)
		}
	}
}

// A comment after a block indicator does not hide it, and a comment that
// ends in ": |" does not open a block.
func TestDecoder_LiteralBlockAndComments(t *testing.T) {
	tests := []struct{ src, want string }{
		{"script: | # shell\n  echo hi\n", "{script: echo hi\n}"},
		{"- | # note\n  a\n", "[a\n]"},
		{"parent: # list: |\n  child: 1", "{parent: {child: 1}}"},
		{"- k: v # ex: |\n  j: w", "[{k: v, j: w}]"},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}
}

// A tab between an item's dash and a block indicator ("- \t|") is white
// space like a space, so it opens the block as "- |" does (#1350).
func TestDecoder_TabBeforeItemBlockIndicator(t *testing.T) {
	tests := []struct{ src, want string }{
		{"- \t|\n  a\n- b", "[a\n, b]"},
		{"- - \t|\n    a", "[[a]]"},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %q, want %q", tt.src, got, tt.want)
		}
	}
}

// A line of nested dashes parses to that many nested sequences, up to a cap
// on the items one line may open; past it the decode fails instead of
// recursing until the stack runs out, which would end the process.
func TestDecoder_DeeplyNestedSequenceLine(t *testing.T) {
	want := fmt.Sprintf("error: yaml: more than %d nested sequence items on line 1", maxItemsPerLine)
	for _, dashes := range []int{maxItemsPerLine + 1, 4_000_000} {
		if got := parseDump(strings.Repeat("- ", dashes) + "x"); got != want {
			t.Fatalf("%d nested dashes: %.100s, want %s", dashes, got, want)
		}
	}
	depth := maxItemsPerLine
	src := strings.Repeat("- ", depth) + "x"
	n := parseYAML(src)
	for level := 0; level < depth; level++ {
		if n.kind != ySeq || len(n.seq) != 1 {
			t.Fatalf("level %d: %s, want a one-item sequence", level, n.kindName())
		}
		n = n.seq[0]
	}
	if n.kind != yScalar || n.scalar != "x" {
		t.Fatalf("innermost value %q, want %q", n.scalar, "x")
	}
}

// A "# " or ": |" inside a quoted or flow value, or inside a quoted key, is
// neither a comment nor a block indicator; a quoted key may still open a
// block.
func TestDecoder_BlockIndicatorInsideQuotes(t *testing.T) {
	tests := []struct{ src, want string }{
		{"k: 'x: | # y'\nm: 1", "{k: x: | # y, m: 1}"},
		{"- 'a: | # b'\n- c", "[a: | # b, c]"},
		{"- \"a # b\": |\n    body\n  c: 1", "[{a # b: body\n, c: 1}]"},
		{"- - 'k # x': |\n      body\n", "[[{k # x: body\n}]]"},
		{"\"a|b\": | # note\n  body\n", "{a|b: body\n}"},
		// With no space after a quoted key's colon, "|" opens no block, and
		// the error says the space is missing.
		{"\"k\":|\n  body", `error: yaml: block scalar header "|" at line 1 needs white space after the colon of its quoted key`},
		{"'k':>-", `error: yaml: block scalar header ">-" at line 1 needs white space after the colon of its quoted key`},
	}
	for _, tt := range tests {
		if got := parseDump(tt.src); got != tt.want {
			t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
		}
	}
}

// ----- Literal block chomping ------------------------------------------------

// A literal block's final line breaks follow its chomping indicator (YAML
// 1.2, section 8.1.1.2, #1349): "|" keeps one, "|-" none and "|+" all, the
// blank lines after the text included. Blank lines before the text are
// kept.
func TestDecoder_LiteralBlockChomping(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"clip", "k: |\n  a\n  b\nj: 1", "a\nb\n"},
		{"clip, blank lines after", "k: |\n  a\n\n\nj: 1", "a\n"},
		{"clip, end of document", "k: |\n  a\n", "a\n"},
		// A block that ends the document without a line break gains none.
		{"clip, no final line break", "k: |\n  a", "a"},
		{"keep, no final line break", "k: |+\n  a", "a"},
		{"keep, final line break", "k: |+\n  a\n", "a\n"},
		{"keep, two blank lines at the end", "k: |+\n  a\n\n\n", "a\n\n\n"},
		{"strip", "k: |-\n  a\n  b\nj: 1", "a\nb"},
		{"strip, blank lines after", "k: |-\n  a\n\n\nj: 1", "a"},
		{"keep", "k: |+\n  a\nj: 1", "a\n"},
		{"keep, blank lines after", "k: |+\n  a\n\n\nj: 1", "a\n\n\n"},
		{"keep, end of document", "k: |+\n  a\n\n", "a\n\n"},
		{"blank lines inside", "k: |\n  a\n\n  b\nj: 1", "a\n\nb\n"},
		{"blank lines before", "k: |\n\n\n  a\nj: 1", "\n\na\n"},
		{"empty, clip", "k: |\nj: 1", ""},
		{"empty, keep", "k: |+\n\n\nj: 1", "\n\n"},
		{"blank line holding spaces, clip", "k: |\n  a\n  \nj: 1", "a\n"},
		{"blank line holding spaces, strip", "k: |-\n  a\n  \nj: 1", "a"},
		{"short blank line inside", "k: |\n    a\n  \n    b\nj: 1", "a\n\nb\n"},
		{"blank line with spaces past the body", "k: |\n  a\n     \n  b\nj: 1", "a\n   \nb\n"},
		{"tab past the body indentation is text", "k: |\n  a\n  \t\n  b\nj: 1", "a\n\t\nb\n"},
		{"leading tab past the indentation is text", "k: |\n  \t\n  a\nj: 1", "\t\na\n"},
		// Only spaces indent, so a line of spaces and a tab is a text line
		// and sets the block's indentation like any other.
		{"a tab line sets the indentation", "k: |\n \t\n  a\nj: 1", "\t\n a\n"},
		{"final carriage return is a line break", "k: |\r\n  a\r", "a\n"},
		{"only a tab past the indentation, clip", "k: |\n  \t\nj: 1", "\t\n"},
		{"only a tab past the indentation, strip", "k: |-\n  \t\nj: 1", "\t"},
		{"only a tab past the indentation, keep", "k: |+\n  \t\n\nj: 1", "\t\n\n"},
		{"trailing tab past the indentation is text", "k: |\n  a\n  \t\n\nj: 1", "a\n\t\n"},
		{"keep, comment after", "k: |+ # note\n  a\n\nj: 1", "a\n\n"},
		{"keep, sequence item", "- |+\n  a\n\n- b", "a\n\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := NewYamlDecoder(tt.src)
			if d.root.kind == ySeq {
				d.StartArray()
			} else {
				d.StartObject()
				d.ReadKey()
			}
			if got := d.ReadString(); got != tt.want {
				t.Errorf("%q => %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}

// A blank line before the first text line of a literal block may not be
// wider than the text's indentation (YAML 1.2, section 8.1.1.1).
func TestDecoder_LiteralBlockWideLeadingBlank(t *testing.T) {
	src := "k: |\n      \n  a\nj: 1"
	want := "error: yaml: blank line at line 2 is indented more than the block scalar's text"
	if got := parseDump(src); got != want {
		t.Errorf("%q => %s, want %s", src, got, want)
	}
}

// Block scalar forms beyond the plain literal block (#1350): folded blocks,
// indentation indicators, a header on a line of its own, a scalar on the
// line below its key or dash, and white space other than one space around
// a header or after a dash. Each decodes as YAML 1.2 says.
func TestDecoder_BlockScalarForms(t *testing.T) {
	tests := []struct{ name, src, want string }{
		// Folded blocks.
		{"folded, clip", "k: >\n  a\n  b\nj: 1", "{k: a b\n, j: 1}"},
		{"folded, strip", "k: >-\n  a\n  b\nj: 1", "{k: a b, j: 1}"},
		{"folded, keep", "k: >+\n  a\n\nj: 1", "{k: a\n\n, j: 1}"},
		{"folded, blank line between", "k: >\n  a\n\n  b\nj: 1", "{k: a\nb\n, j: 1}"},
		{"folded, two blank lines between", "k: >\n  a\n\n\n  b\nj: 1", "{k: a\n\nb\n, j: 1}"},
		{"folded, more-indented line", "k: >\n  a\n    b\n  c\nj: 1", "{k: a\n  b\nc\n, j: 1}"},
		{"folded, leading blank line", "k: >\n\n  a\nj: 1", "{k: \na\n, j: 1}"},
		{"folded, empty", "k: >\nj: 1", "{k: , j: 1}"},
		{"folded item", "- >\n  echo a\n  echo b", "[echo a echo b]"},
		{"folded, YAML 1.2 example 8.10",
			">\n\n folded\n line\n\n next\n line\n   * bullet\n\n   * list\n   * lines\n\n last\n line\n\n# Comment\n",
			"\nfolded line\nnext line\n  * bullet\n\n  * list\n  * lines\n\nlast line\n"},
		// Indentation indicators.
		{"indicator on an item", "- |2\n    echo a", "[  echo a]"},
		{"indicator on a key", "k: |1\n  a\n b\nj: 1", "{k:  a\nb\n, j: 1}"},
		{"indicator then chomping", "k: |2-\n    a\nj: 1", "{k:   a, j: 1}"},
		{"chomping then indicator", "k: |-2\n    a\nj: 1", "{k:   a, j: 1}"},
		{"indicator allows a wide leading blank line", "k: |2\n     \n  a\nj: 1", "{k:    \na\n, j: 1}"},
		{"indicator on a folded block", "k: >1\n  a\n b\nj: 1", "{k:  a\nb\n, j: 1}"},
		{"indicator at the top, counted from column -1", "|1\n  a\n", "  a\n"},
		// A header on a line of its own.
		{"header below its key", "k:\n  |\n  a\nj: 1", "{k: a\n, j: 1}"},
		{"header below its dash", "-\n  >\n  a\n  b", "[a b]"},
		{"header below a dash with a comment", "- # note\n  |\n  a", "[a]"},
		{"header below a key with a comment", "k: # note\n  |\n  a", "{k: a}"},
		{"header alone at the top", "|\na\nb\n", "a\nb\n"},
		// A scalar on the line below its key or dash.
		{"scalar below a dash", "-\n  x", "[x]"},
		{"scalar below a key", "k:\n  x\nj: 1", "{k: x, j: 1}"},
		{"quoted scalar below a key", "k:\n  \"a b\"", "{k: a b}"},
		// White space around a header and after a dash.
		{"two spaces before the header", "k:  |\n  a", "{k: a}"},
		{"tab before the header", "k:\t|\n  a", "{k: a}"},
		{"tab between dash and header", "-\t|\n  a", "[a]"},
		{"tab after a dash", "-\tx\n-\ty", "[x, y]"},
		// Text that holds '>', '|' or dashes but is no header or marker.
		{"'>' inside a value", "k: a > b", "{k: a > b}"},
		{"quoted '>' value", "k: \">=1.0\"", "{k: >=1.0}"},
		{"dashes inside a value", "k: ---", "{k: ---}"},
		{"dashes and text at the top", "---x", "---x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDump(tt.src); got != tt.want {
				t.Errorf("%q => %q, want %q", tt.src, got, tt.want)
			}
		})
	}
}

// Input outside the supported subset fails with an error that names it,
// rather than decoding as text or failing on a later line (#1350).
func TestDecoder_UnsupportedFormsFail(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"indentation indicator 0", "k: |0\n  a", `yaml: "|0" is not a block scalar header, and a plain scalar cannot start with '|'; quote it`},
		{"two-digit indentation indicator", "k: |10\n  a", `yaml: "|10" is not a block scalar header, and a plain scalar cannot start with '|'; quote it`},
		{"two chomping indicators", "k: |-+\n  a", `yaml: "|-+" is not a block scalar header, and a plain scalar cannot start with '|'; quote it`},
		{"plain scalar starting with '>'", "k: >=1.0", `yaml: ">=1.0" is not a block scalar header, and a plain scalar cannot start with '>'; quote it`},
		{"long plain scalar starting with '|'", "k: |abc", `yaml: "|abc" is not a block scalar header, and a plain scalar cannot start with '|'; quote it`},
		{"plain scalar starting with '|'", "k: |x", `yaml: "|x" is not a block scalar header, and a plain scalar cannot start with '|'; quote it`},
		{"item starting with '>'", "- >foo", `yaml: ">foo" is not a block scalar header, and a plain scalar cannot start with '>'; quote it`},
		{"header with a comment", "k: >x # c", `yaml: ">x" is not a block scalar header, and a plain scalar cannot start with '>'; quote it`},
		{"text after a header", "k: | x\n  a", `yaml: "| x" is not a block scalar header, and a plain scalar cannot start with '|'; quote it`},
		{"tab indentation", "a: 1\n\tb: 2", "yaml: tab used for indentation at line 2; indent with spaces"},
		{"tab after spaces", "a:\n  \tb: 2", "yaml: tab used for indentation at line 2; indent with spaces"},
		{"tab before a quoted key", "a: 1\n\t\"k\": v", "yaml: tab used for indentation at line 2; indent with spaces"},
		{"document start", "---", `yaml: document marker "---" at line 1 is not supported`},
		{"document end", "...", `yaml: document marker "..." at line 1 is not supported`},
		{"document start before a mapping", "---\nk: v", `yaml: document marker "---" at line 1 is not supported`},
		{"document start with a value", "--- a", `yaml: document marker "---" at line 1 is not supported`},
		{"document end after a mapping", "k: v\n...\n", `yaml: document marker "..." at line 2 is not supported`},
		{"line without a colon before a pair", "on push\njobs: 1", `yaml: expected 'key:' at line 1, got "on push"`},
		{"nested line without a colon", "server:\n  host localhost\n  port: 80", `yaml: expected 'key:' at line 2, got "host localhost"`},
		{"document marker after a block at the top", "|\nfoo\n---\nbar: 1\n", `yaml: document marker "---" at line 3 is not supported`},
		{"tab before a mapping after a dash", "-\tk: v", "yaml: tab used for indentation at line 1; indent with spaces"},
		{"tab before a nested sequence after a dash", "- \t- x", "yaml: tab used for indentation at line 1; indent with spaces"},
		{"tab line inside a block", "k: |\n  a\n\t\n  b\n", "yaml: tab used for indentation at line 3; indent with spaces"},
		{"tab line after a keep block", "k: |+\n  a\n\t\nj: 1", "yaml: tab used for indentation at line 3; indent with spaces"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDump(tt.src); got != "error: "+tt.want {
				t.Errorf("%q => %s, want error: %s", tt.src, got, tt.want)
			}
		})
	}
}

// ----- Flow collections -------------------------------------------------------

// Flow sequences and mappings are parsed as YAML 1.2 reads them (#1374),
// wherever a value may stand: after a key, as a sequence item, and as the
// whole document. A "#" or ": " inside a quoted item is text, a comment
// after the collection is dropped, and an apostrophe inside a plain item
// is text.
func TestDecoder_FlowCollections(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"sequence value", "k: [a, b]", `{"k": ["a", "b"]}`},
		{"mapping value", "k: {a: 1, b: x}", `{"k": {"a": "1", "b": "x"}}`},
		{"mapping item", "- {a: 1}", `[{"a": "1"}]`},
		{"JSON-like item", `- {"a": "b"}`, `[{"a": "b"}]`},
		{"mapping document", `{"a": 1}`, `{"a": "1"}`},
		{"sequence document", "[1, 2]", `["1", "2"]`},
		{"empty collections", "a: []\nb: {}\nc: [ ]", `{"a": [], "b": {}, "c": []}`},
		{"nested", "k: [[1, 2], {a: [x]}]", `{"k": [["1", "2"], {"a": ["x"]}]}`},
		{"apostrophe in a plain item", "K: [it's, b] # note", `{"K": ["it's", "b"]}`},
		{"quoted items keep # and :", `k: [a, "b # c", 'x: y'] # note`, `{"k": ["a", "b # c", "x: y"]}`},
		{"quoted mapping value", `k: {"a": "b # c"} # note`, `{"k": {"a": "b # c"}}`},
		{"escaped quote", `k: ["a\"b", 'it''s']`, `{"k": ["a\"b", "it's"]}`},
		{"trailing comma", "k: [a, b, ]", `{"k": ["a", "b"]}`},
		{"null items", "k: [~, null, '']", `{"k": [<null>, <null>, ""]}`},
		{"key with no value", "k: {a, b: 1, c: }", `{"k": {"a": <null>, "b": "1", "c": <null>}}`},
		{"JSON colon after a quoted key", `k: {"a":1}`, `{"k": {"a": "1"}}`},
		{"colon inside a plain scalar", "k: {url: http://x:80/p}", `{"k": {"url": "http://x:80/p"}}`},
		{"plain key with a colon and no space", "k: {a:1}", `{"k": {"a:1": <null>}}`},
		{"pair in a sequence", "k: [a: 1, b]", `{"k": [{"a": "1"}, "b"]}`},
		{"spaces inside items", "k: [ a b , c ]", `{"k": ["a b", "c"]}`},
		{"quoted key on the line", `"k": [a, "b # c"]`, `{"k": ["a", "b # c"]}`},
		{"quoted key with no space", `"k":{"a": "b"} # note`, `{"k": {"a": "b"}}`},
		{"compact mapping item", "- k: [a]\n  j: {b: 1}", `[{"k": ["a"], "j": {"b": "1"}}]`},
		{"item keeps a quoted # and drops its comment", `- [a, "b # c"] # d`, `[["a", "b # c"]]`},
		{"item with a quoted colon", `- ["x: y"]`, `[["x: y"]]`},
		{"item with an escaped apostrophe", `- ['it''s: x']`, `[["it's: x"]]`},
		{"quoted key, no space, sequence", `"k":[a, "b # c"]`, `{"k": ["a", "b # c"]}`},
		{"indicator before a colon starts a plain key", "k: {-: 1, ?: 2}", `{"k": {"-": "1", "?": "2"}}`},
		{"quoted key, no space, comment", `"k":{"a": "b # c"} # note`, `{"k": {"a": "b # c"}}`},
		{"block scalar header inside", "k: [a, \"b: | # c\"]\nm: 1", `{"k": ["a", "b: | # c"], "m": "1"}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDumpQuoted(tt.src); got != tt.want {
				t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
			}
		})
	}
}

// Malformed flow collections, and the forms this subset leaves out, fail
// with an error that names them (#1374).
func TestDecoder_FlowCollectionErrors(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"not closed", "k: [a, b", `yaml: flow collection "[a, b" is not closed on its line; flow collections that span lines are not supported`},
		{"spans lines", "k: [a,\n  b]", `yaml: flow collection "[a," is not closed on its line; flow collections that span lines are not supported`},
		{"text after", "k: [a] b", `yaml: unexpected text "b" after flow collection "[a]"`},
		{"comment with no space", "k: [a]#c", `yaml: unexpected text "#c" after flow collection "[a]"`},
		{"missing comma", "k: [[a] b]", `yaml: expected ',' or ']' in flow collection "[[a] b]" at "b]"`},
		// A quote inside a plain scalar is text, as in block context.
		{"quote inside a plain item", "k: [a \"b\"", `yaml: flow collection "[a \"b\"" is not closed on its line; flow collections that span lines are not supported`},
		{"empty entry", "k: [a, , b]", `yaml: expected a value in flow collection "[a, , b]" at ", b]"`},
		{"wrong closer", "k: [a}", `yaml: expected ',' or ']' in flow collection "[a}" at "}"`},
		{"collection as a key", "k: {[a]: 1}", `yaml: a flow collection as a key is not supported in flow collection "{[a]: 1}" at "[a]: 1}"`},
		{"unterminated quote", `k: ["a, b]`, `yaml: flow collection "[\"a, b]" is not closed on its line; flow collections that span lines are not supported`},
		{"comment sign with no space", "k: [a,#b]", `yaml: a plain scalar cannot start with '#' in flow collection "[a,#b]" at "#b]"`},
		{"block header sign", "k: [foo, >=1.0]", `yaml: a plain scalar cannot start with '>' in flow collection "[foo, >=1.0]" at ">=1.0]"`},
		{"comment inside", "k: [ # list\n  a, b ]", `yaml: flow collection "[ # list" is not closed on its line; flow collections that span lines are not supported`},
		{"comment after an item", "k: {a: 1, # c\n b: 2}", `yaml: flow collection "{a: 1, # c" is not closed on its line; flow collections that span lines are not supported`},
		{"comment after a colon", "k: {a: # c\n 1}", `yaml: flow collection "{a: # c" is not closed on its line; flow collections that span lines are not supported`},
		{"explicit key", "k: {? a : b}", `yaml: a plain scalar cannot start with '?' before white space or a flow indicator in flow collection "{? a : b}" at "? a : b}"`},
		{"block entry inside", "k: [- a]", `yaml: a plain scalar cannot start with '-' before white space or a flow indicator in flow collection "[- a]" at "- a]"`},
		{"lone dash", "k: [a, -]", `yaml: a plain scalar cannot start with '-' before white space or a flow indicator in flow collection "[a, -]" at "-]"`},
		{"reserved indicator", "k: [@a]", "yaml: a plain scalar cannot start with '@' in flow collection \"[@a]\" at \"@a]\""},
		{"block key that is a flow collection", "[a]: 1", `yaml: unexpected text ": 1" after flow collection "[a]"`},
		{"lines after a flow document", "{a: 1}\nb: 2", "yaml: unexpected content at line 2 after a flow collection"},
		{"text after a quoted item", `k: ["a"x]`, `yaml: expected ',' or ']' in flow collection "[\"a\"x]" at "x]"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDump(tt.src); got != "error: "+tt.want {
				t.Errorf("%q => %s, want error: %s", tt.src, got, tt.want)
			}
		})
	}
}

// A mapping that repeats a key fails with an error that names the key, and
// in block style both lines (#1429). The same key in two different
// mappings is fine.
func TestDecoder_DuplicateMappingKeys(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"root", "a: 1\nb: 2\na: 3", `error: yaml: mapping key "a" at line 3 is already defined at line 1`},
		{"nested", "s:\n  p: 1\n  p: 2", `error: yaml: mapping key "p" at line 3 is already defined at line 2`},
		{"in a sequence item", "- a: 1\n  a: 2", `error: yaml: mapping key "a" at line 2 is already defined at line 1`},
		{"quoted and plain", "a: 1\n\"a\": 2", `error: yaml: mapping key "a" at line 2 is already defined at line 1`},
		{"block value of the first", "a:\n  x: 1\na: 2", `error: yaml: mapping key "a" at line 3 is already defined at line 1`},
		{"flow", "k: {a: b, a: c}", `error: yaml: mapping key "a" is already defined in flow collection "{a: b, a: c}" at "a: c}"`},
		{"flow, key with no value", "k: {a, a: 1}", `error: yaml: mapping key "a" is already defined in flow collection "{a, a: 1}" at "a: 1}"`},
		{"flow, quoted", `k: {"a": 1, a: 2}`, `error: yaml: mapping key "a" is already defined in flow collection "{\"a\": 1, a: 2}" at "a: 2}"`},
		{"two block mappings", "- a: 1\n- a: 2", "[{a: 1}, {a: 2}]"},
		{"two flow pairs", "k: [a: 1, a: 2]", "{k: [{a: 1}, {a: 2}]}"},
		{"nested and outer", "a:\n  a: 1", "{a: {a: 1}}"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := parseDump(tt.src); got != tt.want {
				t.Errorf("%q => %s, want %s", tt.src, got, tt.want)
			}
		})
	}
}

// Flow collections nested past the cap fail instead of recursing until the
// stack runs out, which would end the process.
func TestDecoder_DeeplyNestedFlowCollection(t *testing.T) {
	src := strings.Repeat("[", maxFlowDepth+1) + strings.Repeat("]", maxFlowDepth+1)
	want := fmt.Sprintf("error: yaml: flow collections nested more than %d deep", maxFlowDepth)
	if got := parseDump(src); got != want {
		t.Errorf("got %.80s, want %s", got, want)
	}
	ok := strings.Repeat("[", maxFlowDepth) + strings.Repeat("]", maxFlowDepth)
	if got := parseDump(ok); strings.HasPrefix(got, "error: ") {
		t.Errorf("%d levels: %.80s", maxFlowDepth, got)
	}
}
