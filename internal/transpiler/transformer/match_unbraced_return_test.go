package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUnbracedReturnArm holds `case X => return v` to the braced form,
// `case X => { return v }`: the same Go, or the same error at the same place.
// Each case writes the arm's return as `<<return v>>`; the two readings
// replace the marks with braces and with blanks, so positions agree.
func TestUnbracedReturnArm(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	trans := newCheckedTranspiler(p, analyzer.NewGalaAnalyzer(p, getStdSearchPath()),
		transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator())

	braced := strings.NewReplacer("<<", "{ ", ">>", " }")
	unbraced := strings.NewReplacer("<<", "  ", ">>", "  ")

	tests := []struct {
		name, input string
		wantErr     string // a part of the error, "" when it compiles
	}{
		{name: "statement match", input: `func f(n int) int {
    n match {
        case 1 => <<return 10>>
        case _ => Println("other")
    }
    n * 2
}`},
		{name: "bare return in a void function", input: `func f(n int) {
    n match {
        case 1 => <<return>>
        case _ => Println("other")
    }
    Println("end")
}`},
		{name: "bare return as the default arm", input: `func f(n int) {
    n match {
        case 1 => Println("one")
        case _ => <<return>>
    }
    Println("end")
}`},
		{name: "tail match with a value arm", input: `func f(o Option[int], d int) int {
    o match {
        case Some(v) if v > 9 => <<return -1>>
        case Some(v) => v
        case None() => d
    }
}`},
		{name: "every arm returns", input: `func f(o Option[int]) int {
    o match {
        case Some(v) => <<return v>>
        case None() => <<return 0>>
    }
}`},
		{name: "expression-bodied function", input: `func f(n int) string = n match {
    case 1 => <<return "one">>
    case _ => "other"
}`},
		{name: "val initializer", input: `func f(o Option[int]) int {
    val x = o match {
        case Some(v) => v
        case None() => <<return -1>>
    }
    x + 1
}`},
		{name: "tuple destructuring", input: `func f(o Option[int]) int {
    val (a, b) = o match {
        case Some(v) => (v, 1)
        case None() => <<return -1>>
    }
    a + b
}`},
		{name: "value typed by the result type", input: `func f(n int) Option[string] {
    n match {
        case 1 => <<return None()>>
        case _ => Println("other")
    }
    Some("end")
}`},
		{name: "lambda body", input: `func f(o Option[int]) Option[string] = o.Map((n) => {
    n match {
        case 1 => <<return "one">>
        case _ => Println("other")
    }
    "end"
})`},
		{name: "partial function", input: `func f(o Option[int]) Option[string] {
    val g func(int) Option[string] = {
        case 1 => <<return "one">>
        case 2 => "two"
    }
    o.FlatMap(g)
}`},
		{name: "returned match", input: `func f(n int, m int) int {
    n match {
        case 1 => <<return m match { case 1 => 1 case _ => 2 }>>
        case _ => Println("other")
    }
    0
}`},
		{name: "self call", input: `func f(n int, acc int) int {
    n match {
        case 0 => <<return acc>>
        case _ => <<return f(n - 1, acc + n)>>
    }
}`},
		{name: "match value used in an expression", input: `func f(o Option[int]) int {
    val y = 1 + (o match {
        case Some(v) => v
        case None() => <<return -1>>
    })
    y
}`, wantErr: "leaves only the match"},
		{name: "wrong value type", input: `func f(n int) int {
    n match {
        case 1 => <<return "one">>
        case _ => Println("other")
    }
    0
}`, wantErr: "string"},
		{name: "no value where one is needed", input: `func f(n int) int {
    n match {
        case 1 => <<return>>
        case _ => Println("other")
    }
    0
}`, wantErr: "return"},
		{name: "unused pattern variable", input: `func f(o Option[int]) int {
    o match {
        case Some(v) => <<return 1>>
        case None() => Println("none")
    }
    0
}`, wantErr: "unused variable 'v'"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			src := "package main\n\n" + tc.input + "\n"
			want, wantErr := trans.Transpile(braced.Replace(src), "")
			got, gotErr := trans.Transpile(unbraced.Replace(src), "")
			if tc.wantErr != "" {
				require.ErrorContains(t, wantErr, tc.wantErr)
				require.Error(t, gotErr)
				assert.Equal(t, wantErr.Error(), gotErr.Error())
				return
			}
			require.NoError(t, wantErr)
			require.NoError(t, gotErr)
			assert.Equal(t, want, got)
		})
	}
}
