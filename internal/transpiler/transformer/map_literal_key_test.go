package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLiteralKeysReadInOrder: only the key of a map literal is read, ahead of
// a later call. A constant index or a field name is none, also where a
// captured variable has its name.
func TestLiteralKeysReadInOrder(t *testing.T) {
	const program = `package main

import (
    . "martianoff/gala/go_interop"
    . "math/bits"
    "net/http"
    "net/url"
    "sort"
)

type Query url.Values

var Name = "n"

func mk() string {
    Name = "m"
    "v"
}

func one() int = 1

func main() {
    val bump = () => {
        var UintSize = 5
        val add = () => {
            UintSize = UintSize + 1
        }
        add()
        Println(UintSize)
    }
    bump()
    Println(LITERAL, url.Values{}.Encode(), http.StatusOK, sort.IntSlice{}.Len(), UintSize, one(), SliceOf(mk()))
}
`
	for literal, read := range map[string]bool{
		`url.Values{Name: SliceOf(mk())}`:       true,
		`Query{Name: SliceOf(mk())}`:            true,
		`url.Values{"k": SliceOf(mk())}`:        false,
		`sort.IntSlice{UintSize: one()}`:        false,
		`sort.IntSlice{0: one(), 1: one()}`:     false,
		`http.Cookie{Name: mk(), Value: mk()}`:  false,
		`http.Cookie{Value: mk(), Name: "set"}`: false,
	} {
		t.Run(literal, func(t *testing.T) {
			out, err := newTranspiler().Transpile(strings.Replace(program, "LITERAL", literal, 1), "")
			require.NoError(t, err)
			if read {
				assert.Contains(t, out, "{std.EvalOperand(Name):")
			} else {
				assert.NotContains(t, out, "{std.EvalOperand(")
			}
		})
	}
}

// TestLiteralKeysOfGalaStruct: the field names of a GALA struct are none of the
// keys of the map type that a Go package of the same name declares.
func TestLiteralKeysOfGalaStruct(t *testing.T) {
	out, err := newTranspiler().Transpile(`package http

import nh "net/http"

struct Header(Name string, Value string)

var Name = "n"

func mk() string {
    Name = "m"
    nh.MethodGet
}

func Make() Header = Header{Name: "a", Value: mk()}
`, "")
	require.NoError(t, err)
	assert.NotContains(t, out, "EvalOperand")
}

// TestLiteralKeysOfTypeParam: a literal of a type parameter constrained to a
// map type is a map literal.
func TestLiteralKeysOfTypeParam(t *testing.T) {
	out, err := newTranspiler().Transpile(`package main

import (
    . "martianoff/gala/go_interop"
    "net/url"
)

var Name = "n"

func mk() string {
    Name = "m"
    "v"
}

func build[M url.Values]() M = M{Name: SliceOf(mk())}

func main() = Println(build[url.Values]().Encode())
`, "")
	require.NoError(t, err)
	assert.Contains(t, out, "M{std.EvalOperand(Name):")
}
