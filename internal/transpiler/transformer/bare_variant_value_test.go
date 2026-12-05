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

// TestBareVariantValue: a zero-field sealed variant written without
// parentheses where a value is expected is the variant's value, as with
// them: `Empty` is `Empty()`, bare or qualified, and a generic one takes its
// type arguments from the slot it fills as `Vacant()` does. It used to be
// emitted as the bare Go type name, which go build rejects ("is not an
// expression"). A binding of the same name is still the binding.
func TestBareVariantValue(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	trans := newCheckedTranspiler(p, a, transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator())

	const decls = `
sealed type Shape {
    case Circle(R int)
    case Empty
}

sealed type Slot[T any] {
    case Full(Value T)
    case Vacant()
}
`
	tests := []struct {
		name     string
		imports  string
		body     string
		contains []string
		wantErr  string
	}{
		{
			name:     "function result",
			body:     "func mk() Shape = Empty\n\nfunc main() {\n    Println(mk())\n}\n",
			contains: []string{"return Empty{}.Apply()"},
		},
		{
			name:     "argument and val",
			body:     "func id(s Shape) Shape = s\n\nfunc main() {\n    val e = Empty\n    Println(id(Empty), e)\n}\n",
			contains: []string{"e = Empty{}.Apply()", "id(Empty{}.Apply())"},
		},
		{
			name:     "receiver of a member and match subject",
			body:     "func main() {\n    Println(Empty.String())\n    Println(Empty match {\n        case Circle(_) => 1\n        case Empty => 2\n    })\n}\n",
			contains: []string{"Empty{}.Apply().String()", "_subj := Empty{}.Apply()"},
		},
		{
			name:     "generic variant with written type arguments",
			body:     "func main() {\n    val v = Vacant[int]\n    Println(v, Vacant[string].String())\n}\n",
			contains: []string{"v = Vacant[int]{}.Apply()", "Vacant[string]{}.Apply().String()"},
		},
		{
			name:     "generic variant takes the slot's type arguments",
			body:     "func pick(n int) Slot[int] = if (n > 0) Full(n) else Vacant\n\nfunc main() {\n    val s Slot[string] = Vacant\n    Println(pick(1), s)\n}\n",
			contains: []string{"Vacant[int]{}.Apply()", "Vacant[string]{}.Apply()"},
		},
		{
			name:    "generic variant with no slot is GALA-E0018",
			body:    "func main() {\n    val s = Vacant\n    Println(s)\n}\n",
			wantErr: "GALA-E0018",
		},
		{
			name:     "qualified variant of another package",
			imports:  "\nimport \"martianoff/gala/json\"\n",
			body:     "func main() {\n    val n json.Naming = json.AsIs\n    Println(n)\n}\n",
			contains: []string{"json.AsIs{}.Apply()"},
		},
		{
			name:     "a binding named like the variant is the binding",
			body:     "func show(Empty int) int = Empty + 1\n\nfunc main() {\n    Println(show(1))\n}\n",
			contains: []string{"return Empty + 1"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile("package main\n"+tt.imports+decls+"\n"+tt.body, "")
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			for _, want := range tt.contains {
				assert.Contains(t, got, want)
			}
		})
	}
}
