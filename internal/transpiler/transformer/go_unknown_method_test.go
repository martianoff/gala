package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoMethodsOfTypeWithGalaMethods covers a Go struct that its package also
// gives methods in GALA: the methods declared in Go, one returning
// (int, error) included, and one promoted from an embedded GALA struct are
// found beside those. On a struct that embeds nothing a misspelled method is
// still GALA-E0044, and a call of a field that is no function GALA-E0054.
func TestGoMethodsOfTypeWithGalaMethods(t *testing.T) {
	transpile := func(body string) error {
		files, _ := samePackageModule("lib", `package lib

type Plain struct{ N int }

func (p Plain) Load() (int, error) { return p.N, nil }

type Holder struct{ Base }
`, `package lib

struct Base(Id int)

func (b Base) FromBase() int = 5

func (p Plain) Extra() int = 2

func (h Holder) Own() int = 3
`)
		files["main.gala"] = "package main\n\nimport \"example.com/sibs/lib\"\n\n" + body
		_, err := transpileInModule(t, files, "main.gala")
		return err
	}
	for name, body := range map[string]string{
		"a Go method":       "func run(p lib.Plain) Try[int] = p.Load().Map((n) => n + p.Extra())\n",
		"a promoted method": "func run(h lib.Holder) int = h.FromBase() + h.Own()\n",
	} {
		t.Run(name, func(t *testing.T) { require.NoError(t, transpile(body)) })
	}

	err := transpile("func run(p lib.Plain) int = p.Extr()\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0044")
	assert.Contains(t, err.Error(), "did you mean `Extra`?")

	err = transpile("func run(p lib.Plain) int = p.N()\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0054")
}

// TestEmbeddedFSMethods covers std's EmbeddedFS, a prelude type declared in Go:
// its methods are the ones std/embedded_fs.go declares, and another is
// GALA-E0044.
func TestEmbeddedFSMethods(t *testing.T) {
	const src = "package main\n\nembed val files EmbeddedFS = \"data/*\"\n\nfunc main() {\n    Println(files."
	out, err := newDefaultsTranspiler().Transpile(src+"ReadBytes(\"a\").Map((b) => b.Size()))\n}\n", "")
	require.NoError(t, err)
	assert.Contains(t, out, "func(b []byte) int")

	_, err = newDefaultsTranspiler().Transpile(src+"ReadByte(\"a\"))\n}\n", "")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0044")
	assert.Contains(t, err.Error(), "did you mean `ReadBytes`?")
}

// TestUnknownMethodOnGoType covers GALA-E0044 for a method a Go slice or map,
// or a value of a basic type, does not have, where the receiver's type is
// declared as written. Go rejected the call in the generated code. A receiver
// whose type inference may have guessed, and a value of a Go named type, are
// left to Go.
func TestUnknownMethodOnGoType(t *testing.T) {
	trans := newDefaultsTranspiler()

	const head = `package main

import . "martianoff/gala/go_interop"

struct Pt(X int, S string)

`
	rejected := []struct {
		name, call, msg string
	}{
		{"a Go slice", `SliceOf(1).Head()`, "[]int has no method Head"},
		{"a Go map", `MapEmpty[string, int]().Foo()`, "map[string]int has no method Foo"},
		{"an int field", `Pt(1, "a").X.Foo()`, "int has no method Foo"},
		{"a string field, with a suggestion", `Pt(1, "a").S.Sizes()`, "did you mean `Size`?"},
		{"a literal", `"ab".Foo()`, "string has no method Foo"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(head+"func main() {\n    Println("+tc.call+")\n}\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0044")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	accepted := []struct {
		name, src string
	}{
		{"the Size sugar", `import . "martianoff/gala/go_interop"

func main() {
    Println(SliceOf(1).Size(), "ab".Size(), "ab".ByteSize(), MapEmpty[string, int]().Size())
}`},
		{"pointer-receiver methods of a Go type", `import "bytes"

func main() {
    var buf bytes.Buffer
    buf.WriteString("x")
    Println(buf.Len())
}`},
		{"a Go named type's method", `import "time"

func main() {
    Println(time.Second.Seconds(), (2 * time.Second).Seconds())
}`},
		{"a val holding an operation's result", `import "time"

func main() {
    val d = 2 * time.Second
    Println(d.Seconds())
}`},
		{"a function-typed field", `import "flag"

func main() {
    val fs = flag.NewFlagSet("x", flag.ContinueOnError)
    fs.Usage()
}`},
		{"an error", `import "errors"

func main() {
    Println(errors.New("x").Error())
}`},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.NoError(t, err)
		})
	}
}

// TestUnknownMethodOnWrittenBasicType covers GALA-E0044 for a name of a basic
// type the source writes: a parameter, an annotated val or var, or one bound
// to a literal.
func TestUnknownMethodOnWrittenBasicType(t *testing.T) {
	trans := newDefaultsTranspiler()
	rejected := []struct {
		name, src, msg string
	}{
		{"a string parameter", "func f(s string) string = s.Drop(1)", "3:28 string has no method Drop"},
		{"an int parameter, no arguments", "func f(n int) int = n.Abs()", "3:22 int has no method Abs"},
		{"a var parameter", "func f(var n int) int = n.Abs()", "int has no method Abs"},
		{"a method's parameter", "struct P(X int)\n\nfunc (p P) f(s string) string = s.Reverse()", "string has no method Reverse"},
		{"a lambda's written parameter", "val f = (s string) => s.Reverse()", "string has no method Reverse"},
		{"a val bound to a string", "func f() {\n    val t = \"abc\"\n    Println(t.Reverse())\n}", "string has no method Reverse"},
		{"a val bound to a rune", "func f() {\n    val c = 'a'\n    Println(c.IsDigit())\n}", "rune has no method IsDigit"},
		{"an annotated val", "func g() string = \"x\"\n\nfunc f() {\n    val t string = g()\n    Println(t.Reverse())\n}", "string has no method Reverse"},
		{"an annotated var", "func f() {\n    var t int64 = 1\n    t = 2\n    Println(t.Abs())\n}", "int64 has no method Abs"},
		{"a val bound to a negative number", "func f() {\n    val n = -1\n    Println(n.Abs())\n}", "int has no method Abs"},
		{"an annotated val of several results", "import \"path\"\n\nfunc f() {\n    val a, b string = path.Split(\"a/b\")\n    Println(a.Reverse(), b)\n}", "string has no method Reverse"},
		{"a method only a struct has generated", "func f(n int) string = n.String()", "int has no method String"},
		{"a predicate only a sealed type has", "func f(s string) bool = s.isEmpty()", "string has no method isEmpty"},
		{"a captured parameter", "func f(s string) func() string = () => s.Trim()", "string has no method Trim"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0044")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	// The oracle type-checks each of these as Go.
	accepted := []struct {
		name, src string
	}{
		{"the Size sugar", `func f(s string) int {
    val t = "abc"
    s.Size() + s.ByteSize() + t.Size()
}`},
		{"a Go named type over a basic one", `import "time"

func f(d time.Duration) float64 {
    val e time.Duration = 5
    d.Seconds() + e.Seconds()
}`},
		{"a val holding a constant times a Go value", `import (
    "math"
    "time"
)

func f() float64 {
    val d = math.MaxInt8 * time.Second
    d.Seconds()
}`},
		{"a type parameter with a method", `import "fmt"

func f[T fmt.Stringer](x T) string = x.String()`},
		{"a name that hides the string", `import "time"

func f(s string) float64 {
    val g = (s time.Duration) => s.Seconds()
    g(1) + float64(s.Size())
}`},
		{"a name a case binds", `import "time"

func f(s string, o Option[time.Duration]) float64 = o match {
    case Some(s) => s.Seconds()
    case None() => float64(s.Size())
}`},
		{"an opaque type's method", `opaque type Name string

func (n Name) Shout() string = "x"

func f(n Name) string = n.Shout()`},
		{"an alias of a struct", `struct P(X int)

func (p P) Dbl() int = p.X * 2

type Q P

func f(q Q) int = q.Dbl()`},
		{"a function called as a value", `func f(g func(int) int, n int) int = g(n)`},
		{"an error parameter", `func f(e error) string = e.Error()`},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n\n"+tc.src+"\n", "")
			require.NoError(t, err)
		})
	}
}
