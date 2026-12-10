package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestUnknownMethodOnGoType covers GALA-E0044 for a method a value of a Go
// type, a Go slice or map, or a basic type does not have. Go rejected the
// call in the generated code. Methods Go does have (promoted, pointer
// receiver, of a generic instance, a function-typed field) are accepted.
func TestUnknownMethodOnGoType(t *testing.T) {
	trans := newDefaultsTranspiler()

	const head = `package main

import "time"
import . "martianoff/gala/go_interop"

struct Pt(X int)

`
	rejected := []struct {
		name, call, msg string
	}{
		{"a Go struct", `time.Now().Foo()`, "time.Time has no method Foo"},
		{"a Go named type", `time.Second.Foo()`, "time.Duration has no method Foo"},
		{"a Go slice", `SliceOf(1).Head()`, "[]int has no method Head"},
		{"a Go map", `MapEmpty[string, int]().Foo()`, "map[string]int has no method Foo"},
		{"an int field", `Pt(1).X.Foo()`, "int has no method Foo"},
		{"a typo with a suggestion", `time.Second.Second()`, "did you mean `Seconds`?"},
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
		{"pointer-receiver methods", `import "bytes"

func main() {
    var buf bytes.Buffer
    buf.WriteString("x")
    Println(buf.Len())
}`},
		{"promoted methods", `import "archive/zip"

func main() {
    var f = zip.File{}
    Println(f.Mode(), f.FileInfo().Name())
}`},
		{"a generic Go type's instance", `import "sync/atomic"

func main() {
    var p atomic.Pointer[int]
    Println(p.Load() == nil)
}`},
		{"a function-typed field", `import "flag"

func main() {
    val fs = flag.NewFlagSet("x", flag.ContinueOnError)
    fs.Usage()
}`},
		{"the Size sugar", `import . "martianoff/gala/go_interop"

func main() {
    Println(SliceOf(1).Size(), "ab".Size(), "ab".ByteSize(), MapEmpty[string, int]().Size())
}`},
		{"an operation's result", `import "time"

func main() {
    Println((2 * time.Second).Seconds())
}`},
		{"a val holding an operation's result", `import "time"

func main() {
    val d = 2 * time.Second
    Println(d.Seconds())
}`},
		{"a struct that embeds a field", `import "bufio"
import "strings"

func main() {
    val rw = bufio.NewReadWriter(bufio.NewReader(strings.NewReader("x")), bufio.NewWriter(nil))
    Println(rw.Available())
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
