package transformer_test

import (
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestBareConstructorValue: a name that constructs a value only when it is
// called (a sealed case with fields, `Some`), read as a value without the
// call, is GALA-E0144. It used to be emitted as the bare Go type name, which go
// build rejects ("is not an expression"). A zero-field case read bare is its
// value, a member the type declares is read from the type, and a binding named
// like the constructor is the binding.
func TestBareConstructorValue(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	trans := newCheckedTranspiler(p, a, transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator())

	const decls = `
sealed type Shape {
    case Circle(R int)
    case Rect(W int, H int)
    case Pair(Ab int, AB int)
    case Boxed(Val int)
    case Empty
}

func pick[T any](n int) int = n
`
	rejected := []struct {
		name, body, hint string
	}{
		{"val of a case with fields", "val f = Circle\n    Println(f)", "`(r) => Circle(r)`"},
		{"two fields", "Println(Rect)", "`(w, h) => Rect(w, h)`"},
		{"Some as a function value", "Println(Some(1).Map(Some))", "`(value) => Some(value)`"},
		{"with type arguments", "val o = Some[int]\n    Println(o)", "`Some(value)`"},
		{"receiver of a member", "Println(Circle.String())", "`Circle(r)`"},
		{"match subject", "Println(Circle match {\n        case _ => 1\n    })", "`Circle(r)`"},
		{"argument names stay distinct", "Println(Pair)", "`(ab, a) => Pair(ab, a)`"},
		{"no argument named like a keyword", "Println(Boxed)", "`(a) => Boxed(a)`"},
		{"a companion", "val t = Try\n    Println(t)", "GALA-E0144"},
	}
	for _, tt := range rejected {
		t.Run(tt.name, func(t *testing.T) {
			_, err := trans.Transpile("package main\n"+decls+"\nfunc main() {\n    "+tt.body+"\n}\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0144")
			assert.Contains(t, err.Error(), tt.hint)
		})
	}

	accepted := []struct {
		name, body, contains string
	}{
		{"zero-field case", "val e = Empty\n    Println(e)", "Empty{}.Apply()"},
		{"called", "Println(Circle(2))", "Circle{}.Apply(2)"},
		{"binding named like the constructor", "val Circle = 3\n    Println(Circle)", "fmt.Println(Circle)"},
		{"companion as a type argument", "Println(pick[Try[int]](1))", "pick[std.Try[int]](1)"},
	}
	for _, tt := range accepted {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile("package main\n"+decls+"\nfunc main() {\n    "+tt.body+"\n}\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.contains)
		})
	}

	// A function of a Go package nothing resolves is not known to be generic:
	// a constructor's type as its index is a type argument, as written.
	t.Run("type argument of an unresolved Go function", func(t *testing.T) {
		got, err := trans.Transpile("package main\n\nimport \"example.com/nowhere/gen\"\n\nfunc main() {\n    Println(gen.F[Try[int]](1), gen.F[std.Try[int]](2))\n}\n", "")
		require.NoError(t, err)
		assert.Contains(t, got, "gen.F[std.Try[int]](1)")
		assert.Contains(t, got, "gen.F[std.Try[int]](2)")
	})
	// A value read from a constructor there is no type argument.
	t.Run("member read from a constructor as an index", func(t *testing.T) {
		_, err := trans.Transpile("package main\n\nimport \"example.com/nowhere/gen\"\n"+decls+"\nfunc main() {\n    Println(gen.F[Circle.R](1))\n}\n", "")
		require.Error(t, err)
		assert.Contains(t, err.Error(), "GALA-E0144")
	})
}
