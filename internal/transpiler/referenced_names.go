package transpiler

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"martianoff/gala/internal/interpolation"
)

// ReferencedNames returns the names that the GALA expression text spells and
// that may refer to a declaration, in order, each once: every identifier but a
// member (`x.Name`), including those an interpolated string embeds
// (`s"$name ${f(x)}"`) and none of what a string or rune literal holds
// otherwise. It reads text alone, so a name text binds itself, a lambda
// parameter or an argument's label, is among them.
func ReferencedNames(text string) []string {
	var names []string
	seen := map[string]bool{}
	scanReferencedNames(text, func(name string) {
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	})
	return names
}

func scanReferencedNames(text string, found func(string)) {
	member := false // the last token is the `.` of a member
	for i := 0; i < len(text); {
		c := text[i]
		switch {
		case (c == 's' || c == 'f') && i+1 < len(text) && text[i+1] == '"':
			end := interpolatedEnd(text, i+2)
			for _, part := range interpolation.Split(text[i+2:end], c == 'f') {
				if !part.IsLiteral {
					scanReferencedNames(part.Text, found)
				}
			}
			i, member = end+1, false
		case c == '"' || c == '\'' || c == '`':
			i, member = quotedEnd(text, i)+1, false
		default:
			r, size := utf8.DecodeRuneInString(text[i:])
			if r == '_' || unicode.IsLetter(r) {
				end := i + size
				for end < len(text) {
					r, size := utf8.DecodeRuneInString(text[end:])
					if r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
						break
					}
					end += size
				}
				if !member {
					found(text[i:end])
				}
				i, member = end, false
				continue
			}
			if unicode.IsDigit(r) {
				// A number, with its exponent or base prefix: `1e5`, `0x1F`.
				for i < len(text) && (text[i] == '_' || text[i] == '.' || isASCIIAlnum(text[i])) {
					i++
				}
				member = false
				continue
			}
			if !unicode.IsSpace(r) {
				member = r == '.'
			}
			i += size
		}
	}
}

func isASCIIAlnum(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z'
}

// quotedEnd returns the index of the quote that closes the literal text opens
// at i, or len(text) when none does. A raw string has no escapes.
func quotedEnd(text string, i int) int {
	quote := text[i]
	for i++; i < len(text) && text[i] != quote; i++ {
		if text[i] == '\\' && quote != '`' {
			i++
		}
	}
	return min(i, len(text))
}

// interpolatedEnd returns the index of the quote that closes the interpolated
// string whose content starts at i, or len(text) when none does: a quote
// inside an embedded `${...}` is part of that expression.
func interpolatedEnd(text string, i int) int {
	depth := 0
	for ; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\':
			i++
		case depth == 0 && c == '"':
			return i
		case depth == 0 && c == '$' && strings.HasPrefix(text[i+1:], "$"):
			i++
		case depth == 0 && c == '$' && strings.HasPrefix(text[i+1:], "{"):
			depth = 1
			i++
		case depth > 0 && (c == '"' || c == '\'' || c == '`'):
			i = quotedEnd(text, i)
		case depth > 0 && c == '{':
			depth++
		case depth > 0 && c == '}':
			depth--
		}
	}
	return min(i, len(text))
}
