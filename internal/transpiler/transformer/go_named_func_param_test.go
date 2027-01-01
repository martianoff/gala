package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const namedFuncParamGo = `package lib

type Fn func(int) int

type Mapper[T any] func(T) T

func Run(f Fn) int { return f(2) }

func RunAll(n int, fs ...Fn) int { return fs[0](n) }

func Apply(m Mapper[string]) string { return m("a") }

type Picker interface {
	Pick(n int, f func(int) int) int
	PickFn(f Fn) int
}

func NewPicker() Picker { return nil }

type T struct{ N int }

func MkT() T { return T{N: 1} }

func (t T) Use(f Fn) int { return f(t.N) }
`

// TestGoNamedFuncParam: a lambda or a placeholder lambda passed to a Go function
// or method is typed by the parameter it fills, a Go named function type as one
// written out (#1968, #2013). Any other argument is lowered as it was.
func TestGoNamedFuncParam(t *testing.T) {
	for name, tc := range map[string]struct{ use, want, err string }{
		"a lambda":                     {use: `Run((x) => x + 1)`, want: "Run(func(x int) int {"},
		"a placeholder":                {use: `Run(_ + 1)`, want: "Run(func("},
		"a lambda by name":             {use: `Run(f = (x) => x + 1)`, want: "Run(func(x int) int {"},
		"a variadic parameter":         {use: `RunAll(1, (x) => x, _ + 1)`, want: "RunAll(1, func(x int) int {"},
		"an instance of a generic one": {use: `Apply(_ + "b")`, want: " string) string {"},
		"a method":                     {use: `MkT().Use(_ + 1)`, want: "MkT().Use(func("},
		"an interface's method":        {use: `NewPicker().PickFn(_ + 1)`, want: "PickFn(func("},
		"one written out":              {use: `NewPicker().Pick(3, _ + 1)`, want: "Pick(3, func("},
		"a placeholder in a call":      {use: `NewPicker().Pick(3, double(_))`, want: "Pick(3, func("},
		"a placeholder a call takes":   {use: `NewPicker().PickFn(twice(_ + 1))`, want: "PickFn(twice(func("},
		"a function":                   {use: `NewPicker().PickFn(double)`, want: "PickFn(double)"},
		"a result of another type":     {use: `Run((x) => "a")`, err: "GALA-E0091"},
		"a parameter too many":         {use: `Run((x, y) => x)`, err: "takes 2 parameters where a function of 1"},
	} {
		for imp, q := range map[string]string{"imported": "lib.", "own": ""} {
			t.Run(name+", "+imp, func(t *testing.T) {
				use := tc.use
				pkg, dir := "lib", "lib/"
				header := ""
				if q != "" {
					pkg, dir = "main", ""
					header = "import \"example.com/sibs/lib\"\n\n"
					for _, fn := range []string{"RunAll(", "Run(", "Apply(", "NewPicker(", "MkT("} {
						if len(use) >= len(fn) && use[:len(fn)] == fn {
							use = q + use
							break
						}
					}
				}
				files, _ := samePackageModule("lib", namedFuncParamGo, "package lib\n\nfunc One() int = 1\n")
				file := dir + "use.gala"
				files[file] = "package " + pkg + "\n\n" + header + "func double(x int) int = x * 2\n\nfunc twice(f func(int) int) func(int) int = (x int) => f(f(x))\n\nfunc Use() {\n    Println(" + use + ")\n}\n"
				out, err := transpileInModule(t, files, file)
				if tc.err != "" {
					require.ErrorContains(t, err, tc.err)
					return
				}
				require.NoError(t, err)
				assert.Contains(t, out, tc.want)
			})
		}
	}
}
