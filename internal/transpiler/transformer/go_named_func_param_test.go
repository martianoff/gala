package transformer_test

import (
	"strings"
	"testing"
	"time"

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
	Make(f func(int) Fn) int
	Take(f func(Fn) int) int
	Each(f func(int))
	Many(f func(...Fn) []Fn) int
	Wrap(f func(Ran) Runs) int
}

func NewPicker() Picker { return nil }

type Runs interface{ Go() int }

type Ran func() int

func (r Ran) Go() int { return r() }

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
		"no function of the other's":   {use: `NewPicker().Pick(3, same(_ + 1))`, want: "Pick(3, same"},
		"a placeholder left unbound":   {use: `NewPicker().PickFn(1 + (_ + "a"))`, err: "GALA-E0139"},
		"a function for an int":        {use: `Run(adder(_))`, err: "GALA-E0139"},
		"one an if picks":              {use: `NewPicker().PickFn(if (_ > 1) double else adder(3))`, err: "GALA-E0139"},
		"a function dropped":           {use: `NewPicker().Each(adder(_))`, err: "GALA-E0139"},
		"an if of plain values":        {use: `NewPicker().Each(if (_ > 1) 1 else 2)`, err: "GALA-E0139"},
		"one of a value and a call":    {use: `NewPicker().Each(if (_ > 1) double(1) else 2)`, err: "GALA-E0139"},
		"an if of calls":               {use: `NewPicker().Each(if (_ > 1) double(1) else double(2))`, want: "Each(func("},
		"a conversion":                 {use: `NewPicker().Each(string(_))`, err: "GALA-E0139"},
		"a bare one for a function":    {use: `NewPicker().Make(_)`, err: "GALA-E0139"},
		"a bare function for an int":   {use: `NewPicker().Take(_)`, err: "GALA-E0139"},
		"a bare one":                   {use: `Run(_)`, want: "Run(func("},
		"a call of a bare one":         {use: `NewPicker().Take(_(1))`, want: "Take(func("},
		"an if of reads of a val":      {use: `NewPicker().Each(if (_ > 1) five else five)`, err: "GALA-E0139"},
		"a read of a field":            {use: `NewPicker().Each(Held(_).N)`, err: "GALA-E0139"},
		"an if that loses an error":    {use: `NewPicker().Each(if (_ > 1) fails(1) else fails(2))`, err: "GALA-E0139"},
		"a conversion to any":          {use: `NewPicker().Each(any(_))`, err: "GALA-E0139"},
		"an if of conversions":         {use: `NewPicker().Each(if (_ > 1) string(1) else string(2))`, err: "GALA-E0139"},
		"a copy made with a call":      {use: `NewPicker().Each(held.Copy(N = double(_)))`, want: "Each(func("},
		"a variadic one of functions":  {use: `NewPicker().Many(_)`, want: "Many(func("},
		"a function as an interface":   {use: `NewPicker().Wrap(_)`, want: "Wrap(func("},
		"a call for its effect":        {use: `NewPicker().Each(double(_))`, want: "Each(func("},
		"a value for no result":        {use: `NewPicker().Each(_ + 1)`, err: "GALA-E0139"},
		"a result of another type":     {use: `Run((x) => "a")`, err: "GALA-E0033"},
		"a parameter too many":         {use: `Run((x, y) => x)`, err: "GALA-E0033"},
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
				call := "Println(" + use + ")"
				if strings.Contains(use, ".Each(") {
					call = use // it gives no value to print
				}
				file := dir + "use.gala"
				files[file] = "package " + pkg + "\n\n" + header + "func double(x int) int = x * 2\n\nstruct Held(N int)\n\nval held = Held(1)\n\nval five = 5\n\nfunc fails(x int) error = nil\n\nfunc adder(n int) func(int) int = (x int) => x + n\n\nfunc twice(f func(int) int) func(int) int = (x int) => f(f(x))\n\nfunc same[T any](f func(T) T) func(T) T = f\n\nfunc Use() {\n    " + call + "\n}\n"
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

// TestGoFuncArgNestedFailures: the time to report an argument no type settles does
// not multiply with each call around it. The placeholder form would take the
// product of each level's lowerings, the lambda form that of each retry.
func TestGoFuncArgNestedFailures(t *testing.T) {
	const depth = 24
	nest := func(open, inner string) string {
		return strings.Repeat(open, depth) + inner + strings.Repeat(")", depth)
	}
	for name, tc := range map[string]struct{ use, err string }{
		"placeholders":             {nest("NewPicker().Pick(3, double(", `_ + "a"`) + strings.Repeat(")", depth), "GALA-E0139"},
		"lambdas with their types": {nest("Run((x int) => x + ", "Run((a, b) => 1)"), "GALA-E0033"},
	} {
		t.Run(name, func(t *testing.T) {
			files, _ := samePackageModule("lib", namedFuncParamGo, "package lib\n\nfunc double(x int) int = x * 2\n\nfunc Use() {\n    Println("+tc.use+")\n}\n")
			done := make(chan error, 1)
			go func() {
				_, err := transpileInModule(t, files, "lib/program.gala")
				done <- err
			}()
			select {
			case err := <-done:
				require.ErrorContains(t, err, tc.err)
			case <-time.After(time.Minute):
				t.Fatal("still lowering after a minute")
			}
		})
	}
}
