package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const markerInFunctionTypeProgram = `package main

type Id int

type Thunk Sendable[func() int]

struct Cell(var N int)

struct R(Run func(Sendable[func() int]) int)

struct Later(Run func(AsyncCallback[func() int]) int)

struct Boxed(Run func(Sendable[*Cell]) int)

struct Aliased(Run func(Thunk) int)

type Doer interface {
    Do(x Sendable[Id]) int
}

struct D(K int)

func (d D) Do(x int) int = d.K + x

func do(d Doer) int = d.Do(1)

func plain(f func() int) int = f()

func marked(f Sendable[func() int]) int = f()

func with(g func(func(Sendable[func() int]) int) int) int = g((f) => f())

func run(r R, later Later, c bool) {
    var n = 1
    n = n + 1
    val k = n
    BODY
    Println(n, k)
}

func main() {}
`

// TestMarkerInFunctionTypeCaptures: a marker inside a function type is the
// type it marks, but calls are still checked for unsafe captures by it.
func TestMarkerInFunctionTypeCaptures(t *testing.T) {
	trans := newConcurrencyTranspiler()
	cases := []struct {
		name, body string
		capture    string // "" when the program is accepted
	}{
		{"a function parameter's own Sendable parameter", "Println(with((start) => { var m = 0\n        m = m + 1\n        return start(() => m) }))", `"m"`},
		{"by a placeholder", "Println(with(_(() => n)))", `"n"`},
		{"a mutable value a slot marks", "val b = Boxed((c) => marked(() => c.N))\n    Println(b.Run(&Cell(1)))", `"c"`},
		{"an if, the marked function first", "val f = if (c) r.Run else plain\n    Println(f(() => n))", `"n"`},
		{"an if, the marked function last", "val f = if (c) plain else r.Run\n    Println(f(() => n))", `"n"`},
		{"an if, the stricter marker last", "val cell = Cell(1)\n    val f = if (c) later.Run else r.Run\n    Println(f(() => cell.N))", `"cell"`},
		{"a match, the marked function last", "val f = k match {\n        case 1 => plain\n        case _ => r.Run\n    }\n    Println(f(() => n))", `"n"`},

		{"a function parameter's snapshot", "Println(with((start) => start(() => k)))", ""},
		{"an if's snapshot", "val f = if (c) plain else r.Run\n    Println(f(() => k))", ""},
		{"a forwarded function", "Println(R((b) => marked(b)).Run(() => 1))", ""},
		{"a forwarded function, by an alias of the marker", "Println(Aliased((b) => marked(b)).Run(() => 1))", ""},
		{"an implementation of an alias a marker wraps", "Println(do(D(k)))", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(strings.Replace(markerInFunctionTypeProgram, "BODY", tc.body, 1), "")
			if tc.capture == "" {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
			assert.Contains(t, semErr.Msg, tc.capture)
		})
	}
}
