package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestFmtShadowedByBinding pins the code GALA lowers to Go's fmt (Println,
// Print, s"..." interpolation) where the name fmt is
// taken — by a binding, a type parameter or a function — or fmt is imported
// under another name: it calls fmt under a name that reaches the package.
func TestFmtShadowedByBinding(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		contains []string
		absent   []string
	}{
		{
			name: "a local val named fmt",
			body: `struct F(x int)
func main() {
    val fmt = F(1)
    Print(fmt.x)
    Println(s"x=${fmt.x}")
}`,
			contains: []string{`_gala_fmt "fmt"`, "_gala_fmt.Print(fmt.x.Get())", `_gala_fmt.Sprintf("x=%d", fmt.x.Get())`},
		},
		{
			name: "a parameter named fmt",
			body: `func show(fmt string, n int) string = s"$fmt:$n"
func main() { Println(show("n", 3)) }`,
			contains: []string{`_gala_fmt.Sprintf("%s:%d", fmt, n)`, "\tfmt.Println(show("},
		},
		{
			name: "a sealed type's String beside a package-level val named fmt",
			body: `val fmt = "%d"
sealed type Shape {
    case Circle(R int)
}
func main() { Println(Circle(2), fmt) }`,
			contains: []string{"_gala_fmt.Println(Circle{}.Apply(2), fmt.Get())", `std.FormatStruct("Circle", s.R.Get())`},
		},
		{
			name: "a function named fmt",
			body: `func fmt() int = 1
func main() { Println(fmt()) }`,
			contains: []string{"_gala_fmt.Println(fmt())"},
		},
		{
			name:     "a type parameter named fmt",
			body:     "func show[fmt any](x fmt) string = s\"v=$x\"\nfunc main() { Println(show(2)) }",
			contains: []string{`_gala_fmt.Sprintf("v=%v", std.Printed(x))`},
		},
		{
			name:     "fmt imported under another name",
			body:     "import f \"fmt\"\n\nfunc main() { Println(f.Sprint(1)) }",
			contains: []string{"f.Println(f.Sprint(1))"},
			absent:   []string{"_gala_fmt"},
		},
		{
			name:     "fmt imported blank",
			body:     "import _ \"fmt\"\n\nfunc main() { Println(1) }",
			contains: []string{"fmt.Println(1)", "import \"fmt\""},
			absent:   []string{"_.Println"},
		},
		{
			name:     "no binding named fmt",
			body:     `func main() { Println(1) }`,
			contains: []string{"fmt.Println(1)"},
			absent:   []string{"_gala_fmt"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := transpileBareVariant(t, "package main\n\n"+tc.body+"\n")
			require.NoError(t, err)
			for _, want := range tc.contains {
				require.Contains(t, out, want)
			}
			for _, not := range tc.absent {
				require.NotContains(t, out, not)
			}
		})
	}
}

// TestUtf8ShadowedByName is TestFmtShadowedByBinding for unicode/utf8, which
// a string's Size lowers to: where the name utf8 is taken, the package is
// imported and called under another name.
func TestUtf8ShadowedByName(t *testing.T) {
	cases := []struct {
		name     string
		body     string
		contains []string
		absent   []string
	}{
		{
			name:     "a local val named utf8",
			body:     "func main() {\n    val utf8 = \"héllo\"\n    Println(utf8.Size())\n}",
			contains: []string{`_gala_utf8 "unicode/utf8"`, "_gala_utf8.RuneCountInString(utf8)"},
		},
		{
			name:     "a parameter named utf8",
			body:     "func size(utf8 string) int = utf8.Size()\nfunc main() { Println(size(\"ab\")) }",
			contains: []string{"_gala_utf8.RuneCountInString(utf8)"},
		},
		{
			name:     "a function named utf8",
			body:     "func utf8(s string) int = s.Size()\nfunc main() { Println(utf8(\"ab\")) }",
			contains: []string{"_gala_utf8.RuneCountInString(s)"},
			absent:   []string{"\t\"unicode/utf8\""},
		},
		{
			name:     "unicode/utf8 imported under another name",
			body:     "import u \"unicode/utf8\"\n\nfunc main() { Println(\"ab\".Size(), u.RuneLen('a')) }",
			contains: []string{`u.RuneCountInString("ab")`},
			absent:   []string{"_gala_utf8"},
		},
		{
			name:     "unicode/utf8 imported as a dot import and under its name",
			body:     "import . \"unicode/utf8\"\nimport \"unicode/utf8\"\n\nfunc main() { Println(\"ab\".Size(), utf8.RuneLen('a'), ValidString(\"a\")) }",
			contains: []string{`utf8.RuneCountInString("ab")`},
			absent:   []string{"_gala_utf8"},
		},
		{
			name:     "unicode/utf8 imported blank",
			body:     "import _ \"unicode/utf8\"\n\nfunc main() { Println(\"ab\".Size()) }",
			contains: []string{`utf8.RuneCountInString("ab")`},
			absent:   []string{"_.RuneCountInString"},
		},
		{
			name:     "no name utf8",
			body:     "func main() { Println(\"ab\".Size()) }",
			contains: []string{`utf8.RuneCountInString("ab")`, `"unicode/utf8"`},
			absent:   []string{"_gala_utf8"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := transpileBareVariant(t, "package main\n\n"+tc.body+"\n")
			require.NoError(t, err)
			for _, want := range tc.contains {
				require.Contains(t, out, want)
			}
			for _, not := range tc.absent {
				require.NotContains(t, out, not)
			}
		})
	}
}
