package interpolation

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// exprs is the text of each embedded expression Split finds in content.
func exprs(content string) []string {
	var out []string
	for _, p := range Split(content, false) {
		if !p.IsLiteral {
			out = append(out, p.Text)
		}
	}
	return out
}

// TestSplitStringLiteralInEmbeddedExpr checks that a string literal inside
// `${...}` is opaque: a brace in it neither nests nor closes the block, and
// an escaped backslash in it does not unclose it (#1294).
func TestSplitStringLiteralInEmbeddedExpr(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    []string
	}{
		{"close brace in string", `${strings.ReplaceAll(s, "}", "!")}`, []string{`strings.ReplaceAll(s, "}", "!")`}},
		{"open brace in string", `${strings.ReplaceAll(s, "{", "!")}`, []string{`strings.ReplaceAll(s, "{", "!")`}},
		{"both braces in strings", `[${f("{")}|${f("}")}]`, []string{`f("{")`, `f("}")`}},
		{"escaped backslash in string", `${strings.ReplaceAll(p, "\\", "/")}`, []string{`strings.ReplaceAll(p, "\\", "/")`}},
		{"escaped backslash then brace", `${f("\\", "}")}!`, []string{`f("\\", "}")`}},
		// An escape inside a string literal keeps its usual meaning (#1304).
		{"escaped quote in string", `${strings.ReplaceAll(s, "\"", "'")}`, []string{`strings.ReplaceAll(s, "\"", "'")`}},
		{"escaped quotes in one string", `${"x\"+\""}`, []string{`"x\"+\""`}},
		{"escaped quote then brace", `${f("a\"}")}`, []string{`f("a\"}")`}},
		{"string literal in escaped-quote form", `${f(\"a\", "\"")}`, []string{`f("a", "\"")`}},
		// Unchanged forms: escaped quotes outside a string literal, nested
		// braces, and string literals without braces.
		{"escaped-quote form", `${r.Get(\"k\").GetOrElse(\"none\")}`, []string{`r.Get("k").GetOrElse("none")`}},
		{"escaped-quote form with backslash", `${f(\"a\\\")}`, []string{`f("a\\")`}},
		{"nested braces", `${xs.Map((x) => { x + 1 })}`, []string{`xs.Map((x) => { x + 1 })`}},
		{"plain string", `${strings.Repeat("ab", 3)}`, []string{`strings.Repeat("ab", 3)`}},
		// A rune literal is opaque too (#1326): its brace or quote neither
		// closes, nests nor opens.
		{"close brace rune", `${strings.IndexRune(s, '}')}`, []string{`strings.IndexRune(s, '}')`}},
		{"open brace rune", `${strings.IndexRune(s, '{')}`, []string{`strings.IndexRune(s, '{')`}},
		{"quote rune", `${strings.IndexRune(s, '"')}`, []string{`strings.IndexRune(s, '"')`}},
		{"quote rune with escaped-quote string", `${f('"', \"x\")}`, []string{`f('"', "x")`}},
		{"escaped quote rune", `${f('\"', \"x\")}`, []string{`f('"', "x")`}},
		{"escaped apostrophe rune", `${f('\'', '}')}`, []string{`f('\'', '}')`}},
		{"escaped backslash rune", `${f('\\', '}')}`, []string{`f('\\', '}')`}},
		{"multi-byte rune", `${f('é', '}')}`, []string{`f('é', '}')`}},
		{"apostrophe in string", `${f("it's", '}')}`, []string{`f("it's", '}')`}},
		// An escaped rune's closing quote opens no rune: the quote rune after
		// it stays one, and the escaped-quote string after that is unescaped.
		{"escaped rune then quote rune", `${f('\'','"', \"x\")}`, []string{`f('\'','"', "x")`}},
		{"newline rune then quote rune", `${f('\n','"', \"x\")}`, []string{`f('\n','"', "x")`}},
		// A raw string is opaque too, its apostrophe and braces included.
		{"raw string", "${f(`it's {x}`, \\\"y\\\")}", []string{"f(`it's {x}`, \"y\")"}},
		{"raw string with quote", "${f(`say \"hi\"`)}", []string{"f(`say \"hi\"`)"}},
		// An escaped quote in a raw string loses its backslash, as it did
		// before a raw string was opaque.
		{"escaped quote in raw string", "${strings.Count(x, `\\\"`)}", []string{"strings.Count(x, `\"`)"}},
		{"escaped quote after quote in raw string", "${strings.Count(x, `a\"\\\"`)}", []string{"strings.Count(x, `a\"\"`)"}},
		// So is a string in the escaped-quote form: its apostrophe, backquote
		// or brace starts nothing.
		{"apostrophe in escaped-quote string", `${f(\"it's\")}`, []string{`f("it's")`}},
		{"backquotes in escaped-quote strings", "${\\\"`\\\" + \\\"`\\\"}", []string{"\"`\" + \"`\""}},
		{"brace in escaped-quote string", `${m(\"}\")}`, []string{`m("}")`}},
		{"escaped backslash ends escaped-quote string", `${f(\"a\\\", 'b')}`, []string{`f("a\\", 'b')`}},
		// A "string" inside an escaped-quote one is copied whole, its escapes
		// kept: a nested interpolation.
		{"string in escaped-quote string", `${s\"n=${f("x\"}")}\"}`, []string{`s"n=${f("x\"}")}"`}},
		{"rune outside the BMP", `${strings.IndexRune(s, '😀')}`, []string{`strings.IndexRune(s, '😀')`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, exprs(tt.content))
		})
	}
}

func TestEndOfEmbeddedExpr(t *testing.T) {
	tests := []struct {
		name    string
		content string
		want    int
	}{
		{"simple", `${x}`, 3},
		{"brace in string", `${f("}")}x`, 8},
		{"nested", `${{}}`, 4},
		{"unterminated", `${f(`, 4},
		{"unterminated string", `${f("}`, 6},
		{"trailing backslash", `${\`, 3},
		{"brace rune", `${'}'}x`, 5},
		{"open brace rune", `${'{'}x`, 5},
		{"unterminated rune", `${'}`, 3},
		{"brace in raw string", "${f(`}`)}x", 8},
		{"unterminated raw string", "${f(`}", 6},
		{"brace in escaped-quote string", `${\"}\"}x`, 7},
		{"unterminated escaped-quote string", `${\"}`, 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, EndOfEmbeddedExpr(tt.content, 0))
		})
	}
}
