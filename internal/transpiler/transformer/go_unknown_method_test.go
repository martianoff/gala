package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoMethodsOfTypeWithGalaMethods covers a Go struct that its package also
// gives methods in GALA: the methods declared in Go, one returning
// (int, error) included, and one promoted from an embedded GALA struct are
// found beside those, and count for an interface. A misspelled method is still
// GALA-E0044 on a struct that embeds nothing.
func TestGoMethodsOfTypeWithGalaMethods(t *testing.T) {
	transpile := func(body string) error {
		files, _ := samePackageModule("lib", `package lib

type Plain struct{ N int }

func (p Plain) Load() (int, error) { return p.N, nil }

func (p Plain) Close() error { return nil }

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
		"a Go method":         "func run(p lib.Plain) Try[int] = p.Load().Map((n) => n + p.Extra())\n",
		"a promoted method":   "func run(h lib.Holder) int = h.FromBase() + h.Own()\n",
		"an interface of one": "type Closes interface {\n    Close() error\n}\n\nfunc shut(c Closes) error = c.Close()\n\nfunc run(p lib.Plain) error = shut(p)\n",
	} {
		t.Run(name, func(t *testing.T) { require.NoError(t, transpile(body)) })
	}

	err := transpile("func run(p lib.Plain) int = p.Extr()\n")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GALA-E0044")
	assert.Contains(t, err.Error(), "did you mean `Extra`?")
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
