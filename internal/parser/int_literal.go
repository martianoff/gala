package parser

import "strings"

// BadOctalDigit is the index of the first `8` or `9` in an INT_LIT the lexer
// admits but Go does not: a leading zero followed by decimal digits only
// (`08`, `0129`), which Go reads as octal. It is -1 for every other literal,
// `0644` and `0x89` included.
func BadOctalDigit(text string) int {
	if len(text) < 2 || text[0] != '0' || strings.IndexFunc(text, func(r rune) bool { return r < '0' || r > '9' }) >= 0 {
		return -1
	}
	return strings.IndexAny(text, "89")
}
