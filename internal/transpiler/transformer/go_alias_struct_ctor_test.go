package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goAliasLib declares Go aliases of structs and functions taking a lambda
// over an instance whose type argument is or holds an anonymous struct.
const goAliasLib = `package lib

type Box[T any] struct{ V T }

type IntBox = Box[int]

type GBox[T any] = Box[T]

type Plain struct{ N int }

type PlainAlias = Plain

type PP = *Plain

var Anon = struct{ N int }{1}

type Node struct{ Next *Plain }

type NodeAlias = Node

func TakeS(f func(*Box[struct{}]) int) int { return f(&Box[struct{}]{}) }

func TakeR(f func(*Box[struct{ R interface{ M() } }]) int) int { return 0 }

func Hidden() struct{ n int } { return struct{ n int }{1} }

type state struct{}

func TakeE(f func(*Box[struct{ state }]) int) int { return 0 }

func TakeF(f func(*Box[struct{ S *state }]) int) int { return 0 }

func TakeI(f func(*Box[struct{ R interface{ m() } }]) int) int { return 0 }

type Inc = func(int) int

type Handler = func(*Box[int]) error

type Relay = Handler

type FnBox[T any] struct {
	F    func(T) T
	Name string
}

type IntFnBox = FnBox[int]
`

// A Go alias of a struct, generic instance or not, is constructed
// positionally as the struct it names: `IntBox(4)` is the literal
// `IntBox{V: 4}`, not a conversion of 4, which Go rejects. A value of a
// struct, or any value through an alias of a pointer, is converted as Go
// reads the call. A lambda whose Go parameter type holds an anonymous struct
// is written with it, unless a field of it is unexported (GALA-E0090); never
// with the instance's type arguments dropped (`*lib.Box`). A lambda in a
// slot of a Go alias of a function type, or for a field of a struct built
// through an alias of a generic instance, is typed from the alias's target.
// All #1456.
func TestGoAliasStructCalls(t *testing.T) {
	cases := []struct {
		name, decls, body string
		want              []string // in the generated Go
		wantErr           []string // in the error, when it fails
	}{
		{
			name: "positional construction",
			body: "val a = lib.IntBox(4)\n    val g = lib.GBox[string](\"g\")\n    val p = lib.PlainAlias(6)\n    Println(a.V, g.V, p.N)",
			want: []string{"lib.IntBox{V: 4}", `lib.GBox[string]{V: "g"}`, "lib.PlainAlias{N: 6}"},
		},
		{
			// A pointer is never converted to a struct: it fills the field.
			name: "positional construction from a pointer",
			body: "var v = lib.Plain{N: 1}\n    val n = lib.NodeAlias(&v)\n    Println(n.Next.N)",
			want: []string{"lib.NodeAlias{Next: &v}"},
		},
		{
			name: "conversions kept",
			body: "val p = lib.Plain{N: 1}\n    val q = lib.PlainAlias(p)\n    var v = lib.Plain{N: 2}\n    val r = lib.PP(&v)\n    Println(q.N, r.N)",
			want: []string{"lib.PlainAlias(p)", "lib.PP(&v)"},
		},
		{
			name:  "conversions of an anonymous struct and through this package's alias",
			decls: "type Mine lib.Plain\n\n",
			body:  "val a = lib.PlainAlias(lib.Anon)\n    val m Mine = lib.Plain{N: 3}\n    val b = lib.PlainAlias(m)\n    Println(a.N, b.N)",
			want:  []string{"lib.PlainAlias(lib.Anon)", "lib.PlainAlias(m)"},
		},
		{
			name: "an anonymous struct type argument",
			body: "Println(lib.TakeS((b) => 1))",
			want: []string{"func(b *lib.Box[struct{}]) int"},
		},
		{
			name: "an anonymous struct holding an interface literal",
			body: "Println(lib.TakeR((b) => 1))",
			want: []string{"func(b *lib.Box[struct {"},
		},
		{
			name:    "an anonymous struct with an unexported field",
			body:    "Println(Some(lib.Hidden()).IsDefined())",
			wantErr: []string{"GALA-E0090", "with an unexported field or field type"},
		},
		{
			name:    "an anonymous struct with a field of an unexported type",
			body:    "Println(lib.TakeF((b) => 1))",
			wantErr: []string{"GALA-E0090"},
		},
		{
			name:    "an anonymous struct with a field of an interface with an unexported method",
			body:    "Println(lib.TakeI((b) => 1))",
			wantErr: []string{"GALA-E0090"},
		},
		{
			name:    "an anonymous struct embedding an unexported type",
			body:    "Println(lib.TakeE((b) => 1))",
			wantErr: []string{"GALA-E0090"},
		},
		{
			// A lambda in a slot of a Go alias of a function type takes its
			// parameter types from the alias's target, generic instances
			// with their type arguments.
			name: "a lambda typed through a Go alias of a function type",
			body: "val inc lib.Inc = (x) => x + 1\n    val h lib.Handler = (b) => nil\n    val r lib.Relay = (b) => nil\n    Println(inc(1), h(&lib.Box[int](V = 1)) == nil, r(&lib.Box[int](V = 2)) == nil)",
			want: []string{"func(x int) int", "func(b *lib.Box[int]) error"},
		},
		{
			// A field of a struct built through a Go alias of a generic
			// struct instance types its lambda from the instance.
			name: "a lambda for a field of a struct built through an alias",
			body: "val fb = lib.IntFnBox(F = (x) => x + 2, Name = \"fb\")\n    Println(fb.F(1), fb.Name)",
			want: []string{"lib.IntFnBox{", "F: func(x int) int"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			goCode, err := transpileInModule(t, map[string]string{
				"go.mod":     "module example.com/goalias\n\ngo 1.25\n",
				"gala.mod":   "module example.com/goalias\n",
				"lib/lib.go": goAliasLib,
				"main.gala":  "package main\n\nimport \"example.com/goalias/lib\"\n\n" + tc.decls + "func main() {\n    " + tc.body + "\n}\n",
			}, "main.gala")
			if tc.wantErr != nil {
				require.Error(t, err, "generated Go:\n%s", goCode)
				for _, want := range tc.wantErr {
					assert.Contains(t, err.Error(), want)
				}
				return
			}
			require.NoError(t, err)
			checkGeneratedGo(t, goCode)
			for _, want := range tc.want {
				assert.Contains(t, goCode, want)
			}
		})
	}
}
