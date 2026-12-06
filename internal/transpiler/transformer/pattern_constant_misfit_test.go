package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPatternConstantMisfit covers GALA-E0091 for a constant written as a
// match pattern that the matched value's type cannot hold, as it is reported
// beside ==. Go rejected the comparison in the generated code.
func TestPatternConstantMisfit(t *testing.T) {
	trans := newDefaultsTranspiler()

	rejected := []struct {
		name, src, msg string
	}{
		{"negative on a uint", `func f(n uint) string = n match {
    case -1 => "neg"
    case _ => "other"
}`, "the constant -1 cannot be a uint, the type of the matched value: it is out of the range of uint"},
		{"fraction on an int", `func f(n int) string = n match {
    case 1.5 => "frac"
    case _ => "other"
}`, "the constant 1.5 cannot be an int"},
		{"out of range in an alternative", `func f(b byte) string = b match {
    case 1 | 300 => "big"
    case _ => "other"
}`, "the constant 300 cannot be a byte"},
		{"inside an extractor", `func f(o Option[byte]) string = o match {
    case Some(300) => "big"
    case _ => "other"
}`, "the constant 300 cannot be a byte"},
		{"a string on an int", `func f(n int) string = n match {
    case "a" => "a"
    case _ => "other"
}`, "the constant \"a\" cannot be an int"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0091")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []string{
		`func f(b byte) string = b match {
    case 'a' | 255 => "ab"
    case _ => "other"
}`,
		`func f(x float64) string = x match {
    case 1 | 1.5 => "one"
    case _ => "other"
}`,
		`func f(v any) string = v match {
    case 300 => "n"
    case _ => "other"
}`,
	}
	for _, src := range accepted {
		_, err := trans.Transpile("package main\n\n"+src+"\n", "")
		require.NoError(t, err, src)
	}
}
