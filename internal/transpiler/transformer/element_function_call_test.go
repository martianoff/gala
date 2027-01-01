package transformer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestElementFunctionCallCaptures checks that a closure passed to a function
// held in a slice or map field is checked for unsafe captures as one passed to
// a function a field holds itself is (TestVarFieldCaptures).
func TestElementFunctionCallCaptures(t *testing.T) {
	const program = `package main

import . "martianoff/gala/go_interop"

type Start func(Sendable[func() int]) int

struct Pool(
    var Fs []func(Sendable[func() int]) int,
    val Gs []func(Sendable[func() int]) int,
    var Named map[string]func(Sendable[func() int]) int,
    var Deep [][]func(Sendable[func() int]) int,
    var Starts []Start,
    var Plain []func(func() int) int,
)

type Block struct {
    var Fs []func(Sendable[func() int]) int
}

func run(r Pool, b Block) {
    var n = 1
    n = n + 1
    val k = n
    Println(CALL, n, k)
}

func main() = Println(SliceOf(1))
`
	trans := newConcurrencyTranspiler()
	cases := []struct {
		call     string
		rejected bool
	}{
		{"r.Fs[0](() => n)", true},
		{"r.Fs[0](n + 1)", true},
		{"r.Gs[0](() => n)", true},
		{`r.Named["a"](() => n)`, true},
		{"r.Deep[0][0](() => n)", true},
		{"r.Starts[0](() => n)", true},
		{"b.Fs[0](() => n)", true},

		{"r.Fs[0](() => k)", false},
		{"r.Fs[0](k + 1)", false},
		{"b.Fs[0](() => k)", false},
		{"r.Plain[0](() => n)", false},
	}
	for _, tc := range cases {
		t.Run(tc.call, func(t *testing.T) {
			_, err := trans.Transpile(strings.Replace(program, "CALL", tc.call, 1), "")
			if !tc.rejected {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
			assert.Contains(t, semErr.Msg, `"n"`)
		})
	}
}

// TestElementFunctionCallInout checks the places lent to an `inout` function
// held in a slice or map field.
func TestElementFunctionCallInout(t *testing.T) {
	const program = `package main

struct Table(var Fs []func(inout int, inout int), var Named map[string]func(inout int))

func run(t Table) {
    var x = 1
    var y = 2
    CALL
    Println(x, y)
}

func main() {}
`
	cases := []struct {
		call string
		code galaerr.ErrorCode // "" when the program is accepted
	}{
		{"t.Fs[0](&x, &x)", galaerr.CodeInoutOverlap},
		{"t.Fs[0](x, &y)", galaerr.CodeInoutArgument},
		{`t.Named["a"](x)`, galaerr.CodeInoutArgument},
		{"t.Fs[0](&x, &y)", ""},
		{`t.Named["a"](&x)`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.call, func(t *testing.T) {
			_, err := newTranspiler().Transpile(strings.Replace(program, "CALL", tc.call, 1), "")
			if tc.code == "" {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, tc.code, semErr.Code, "%v", err)
		})
	}
}

// TestElementFunctionCallOverImportedMethod: another package's type of the
// receiver type's name declares a generic method of the field's name. The
// field is still the receiver's own.
func TestElementFunctionCallOverImportedMethod(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		full := filepath.Join(root, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0755))
		require.NoError(t, os.WriteFile(full, []byte(content), 0644))
	}
	write("gala.mod", "module example.com/element\n\ngala dev\n")
	write("lib/lib.gala", `package lib

struct Box(N int)

func (b Box) Conv[U any](f func(int) U) U = f(b.N)
`)
	out, err := transpileCrossPkg(t, root, `package main

import "example.com/element/lib"

struct Box(var Conv []func(int) int)

func both(b Box, l lib.Box) string {
    val n = b.Conv[0](3)
    return l.Conv[string]((k) => s"$k $n")
}

func main() {}
`)
	require.NoError(t, err)
	assert.Contains(t, out, "b.Conv[0](3)")
	assert.Contains(t, out, "Box_Conv[string](l, ")
}

// TestElementFunctionCallUnknownMethod: brackets after a name the receiver's
// type does not have are the type arguments of a mistyped method.
func TestElementFunctionCallUnknownMethod(t *testing.T) {
	for _, call := range []string{`Some(1).Mapp[string]((n int) => s"$n")`, `Some(1).Mapp[string]((n) => s"$n")`} {
		_, err := newTranspiler().Transpile("package main\n\nfunc main() {\n    Println("+call+")\n}\n", "")
		var semErr *galaerr.SemanticError
		require.ErrorAs(t, err, &semErr, call)
		assert.Equal(t, galaerr.CodeUnknownMethod, semErr.Code, "%v", err)
		assert.Contains(t, semErr.Msg, "Mapp")
	}
}

// TestElementFunctionCallNamedLikeImportedType: a call of an element is typed
// and checked the same when the struct has the name of an imported type with a
// generic method of the field's name (List.Map).
func TestElementFunctionCallNamedLikeImportedType(t *testing.T) {
	const program = `package main

import "martianoff/gala/collection_immutable"

struct List(FIELD Map []func(Sendable[func() int]) int, FIELD FlatMap []func(func(int) int) int)

func run(l List, other collection_immutable.List[int]) {
    var n = 1
    n = n + 1
    Println(CALL, n, other.Map((x) => x + 1))
}

func main() {}
`
	trans := newConcurrencyTranspiler()
	for _, field := range []string{"var", "val"} {
		src := strings.ReplaceAll(program, "FIELD", field)
		_, err := trans.Transpile(strings.Replace(src, "CALL", "l.FlatMap[0]((x) => x + 1)", 1), "")
		require.NoError(t, err, field)

		_, err = trans.Transpile(strings.Replace(src, "CALL", "l.Map[0](() => n)", 1), "")
		var semErr *galaerr.SemanticError
		require.ErrorAs(t, err, &semErr, field)
		assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
	}
}

// TestElementApplySpread: a misplaced spread in a call of an element through
// its Apply names the element's type.
func TestElementApplySpread(t *testing.T) {
	_, err := newTranspiler().Transpile(`package main

struct Joiner(Sep string)

func (j Joiner) Apply(a string, xs ...string) int = xs.Size()

func f(js []Joiner, parts []string) int = js[0](parts...)

func main() {}
`, "")
	require.ErrorContains(t, err, "Joiner.Apply")
}
