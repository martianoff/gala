package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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
