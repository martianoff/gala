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

// requireImmutableVar asserts that transpiling src fails with GALA-E0150 whose
// message contains msg and hint contains hint.
func requireImmutableVar(t *testing.T, trans *checkedTranspiler, src, msg, hint string) {
	t.Helper()
	_, err := trans.Transpile(src, "")
	requireSemanticError(t, err, msg, hint)
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeImmutableVar, semErr.Code, "got %v", err)
}

// TestImmutableVarRejected checks that a var written with the type
// Immutable[T] is GALA-E0150 wherever it is declared: a local var, a
// package-level var, a var field of a shorthand or a block-form struct, through
// an alias of Immutable[T] and in a generic function.
func TestImmutableVarRejected(t *testing.T) {
	trans := newTranspiler()
	tests := []struct {
		name, input, msg, hint string
	}{
		{
			name:  "local var",
			input: "package main\n\nfunc main() {\n    var w Immutable[int] = NewImmutable(1)\n    Println(w)\n}",
			msg:   "var w cannot be written Immutable[int]: a var can change, and an Immutable[int] cannot",
			hint:  "declare it `val w int`, or `var w int` to change it",
		},
		{
			name:  "local var with no initializer",
			input: "package main\n\nfunc main() {\n    var a, b Immutable[string]\n    Println(a, b)\n}",
			msg:   "var a cannot be written Immutable[string]",
			hint:  "declare it `val a string`, or `var a string` to change it",
		},
		{
			name:  "package-level var",
			input: "package main\n\nvar Total Immutable[int] = NewImmutable(1)\n\nfunc main() {\n    Println(Total)\n}",
			msg:   "var Total cannot be written Immutable[int]",
			hint:  "declare it `val Total int`, or `var Total int` to change it",
		},
		{
			name:  "var field of a shorthand struct",
			input: "package main\n\nstruct Cell(var Stored Immutable[int])\n\nfunc main() {\n    Println(Cell(5))\n}",
			msg:   "var field Stored cannot be written Immutable[int]",
			hint:  "declare the field `Stored int`, or `var Stored int` to change it",
		},
		{
			name:  "var field of a block-form struct",
			input: "package main\n\ntype Cell struct {\n    var Stored Immutable[string]\n}\n\nfunc main() {\n    Println(Cell(NewImmutable(\"a\")))\n}",
			msg:   "var field Stored cannot be written Immutable[string]",
			hint:  "declare the field `Stored string`, or `var Stored string` to change it",
		},
		{
			name:  "alias of Immutable[T]",
			input: "package main\n\ntype Count Immutable[int]\n\nfunc main() {\n    var c Count = NewImmutable(1)\n    Println(c)\n}",
			msg:   "var c cannot be written Count: a var can change, and an Immutable[int] cannot",
			hint:  "declare it `val c int`",
		},
		{
			name:  "generic function",
			input: "package main\n\nfunc firstOf[T any](x T) T {\n    var u Immutable[T] = NewImmutable(x)\n    u.Get()\n}\n\nfunc main() {\n    Println(firstOf(1))\n}",
			msg:   "var u cannot be written Immutable[T]",
			hint:  "declare it `val u T`",
		},
		{
			name:  "qualified std.Immutable",
			input: "package main\n\nimport \"martianoff/gala/std\"\n\nfunc main() {\n    var w std.Immutable[int] = std.NewImmutable(1)\n    Println(w)\n}",
			msg:   "var w cannot be written std.Immutable[int]",
			hint:  "declare it `val w int`",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requireImmutableVar(t, trans, tt.input, tt.msg, tt.hint)
		})
	}
}

// TestImmutableVarRemovedExamples checks that the examples which exercised
// vars written Immutable[T], before they were rejected, are each GALA-E0150.
func TestImmutableVarRemovedExamples(t *testing.T) {
	trans := newTranspiler()
	files, err := filepath.Glob(filepath.Join("testdata", "immutable_var", "*.gala"))
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, file := range files {
		t.Run(strings.TrimSuffix(filepath.Base(file), ".gala"), func(t *testing.T) {
			src, err := os.ReadFile(file)
			require.NoError(t, err)
			requireImmutableVar(t, trans, string(src), "cannot be written", "to change it")
		})
	}
}

// TestImmutableValueDeclarationsAccepted checks what stays allowed: a plain
// var, a val inferred from a box, a parameter and a val field of type
// Immutable[T].
func TestImmutableValueDeclarationsAccepted(t *testing.T) {
	assertTranspiled(t, `package main

struct Stock(val Items Immutable[int], Count Immutable[int])

func show(b Immutable[int]) int = b.Get()

func main() {
    var n int = 1
    val fromBox = NewImmutable(2)
    var copied = NewImmutable(3)
    copied = NewImmutable(4)
    Println(n, fromBox, copied, show(NewImmutable(5)), Stock(NewImmutable(6), 7))
}`, []string{"var n int = 1", "var copied = std.NewImmutable(3).Get()", "copied = std.NewImmutable(4).Get()"}, nil)
}

// TestImmutableGetRouting checks which Get a call on a value of type
// Immutable[T] calls: the box's methods (Get, GetAny) take no argument, so a
// call with arguments is T's method of that name when T has one, and the
// box's otherwise. `a.Get()` is always the box's; `a.GetAny()` is T's when T
// has a GetAny.
func TestImmutableGetRouting(t *testing.T) {
	const prelude = "package main\n\nimport . \"martianoff/gala/collection_immutable\"\n\n" +
		"struct Shelf(names Array[string])\n\nfunc (s Shelf) Get(i int) string = s.names.Get(i)\n\n" +
		"struct Stock(val Items Immutable[Array[int]])\n\n"
	tests := []struct {
		name     string
		body     string
		contains []string
	}{
		{
			name:     "a parameter's Get with an argument is the element's",
			body:     "func firstOf(a Immutable[Array[int]]) int = a.Get(0)\n",
			contains: []string{"return a.Get().Get(0)"},
		},
		{
			name:     "a HashMap's Get with a key",
			body:     "func lookup(m Immutable[HashMap[string, int]]) Option[int] = m.Get(\"a\")\n",
			contains: []string{`return m.Get().Get("a")`},
		},
		{
			name:     "a GALA type's own Get",
			body:     "func at(s Immutable[Shelf], i int) string = s.Get(i)\n",
			contains: []string{"return s.Get().Get(i)"},
		},
		{
			name:     "a function result's Get with an argument",
			body:     "func mk() Immutable[Array[int]] = NewImmutable(ArrayOf(1, 2))\n\nfunc main() {\n    Println(mk().Get(1))\n}\n",
			contains: []string{"mk().Get().Get(1)"},
		},
		{
			name:     "a val field's Get with an argument",
			body:     "func main() {\n    val s = Stock(NewImmutable(ArrayOf(5, 6)))\n    Println(s.Items.Get(1))\n}\n",
			contains: []string{"s.Items.Get().Get().Get(1)"},
		},
		{
			name:     "Get with no argument is the box's",
			body:     "func whole(a Immutable[Array[int]]) Array[int] = a.Get()\n\nfunc opt(o Immutable[Option[int]]) Option[int] = o.Get()\n",
			contains: []string{"return a.Get()\n", "return o.Get()\n"},
		},
		{
			name:     "GetAny is the box's when the element has none",
			body:     "func anyOf(a Immutable[Array[int]]) any = a.GetAny()\n",
			contains: []string{"return a.GetAny()\n"},
		},
		{
			name:     "GetAny is the element's when it has one",
			body:     "struct Tag(n int)\n\nfunc (g Tag) GetAny() any = g.n * 10\n\nfunc tagOf(a Immutable[Tag]) any = a.GetAny()\n",
			contains: []string{"return a.Get().GetAny()\n"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertTranspiled(t, prelude+tt.body, tt.contains, nil)
		})
	}

	// T with no Get of its own: the call is the box's, which takes no
	// argument.
	_, err := newTranspiler().Transpile("package main\n\nfunc f(n Immutable[int]) int = n.Get(0)\n", "")
	require.Error(t, err)
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeArgumentCountMismatch, semErr.Code, "got %v", err)
}

// TestImmutableFieldAssignKeepsBox checks that a field that can be written
// and whose type is Immutable[T] (a `var` field of type T, with T an
// Immutable[int]) takes the box it is assigned, not the value in it.
func TestImmutableFieldAssignKeepsBox(t *testing.T) {
	assertTranspiled(t, `package main

struct Holder[T any](var Item T)

func main() {
    var h = Holder[Immutable[int]](NewImmutable(1))
    h.Item = NewImmutable(2)
    Println(h.Item.Get())
}`, []string{"h.Item = std.NewImmutable"}, []string{"NewImmutable(2).Get()", "NewImmutable[int](2).Get()"})
}
