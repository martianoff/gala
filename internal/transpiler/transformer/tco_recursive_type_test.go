package transformer_test

import (
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/assert"
)

// TestSelfTailCallSelfReferentialFuncType checks that a tail-call argument
// for a function type whose result names itself (`type Loop func() Loop`)
// does not send the rewrite into an endless type comparison: the argument is
// a function either way and is passed on. The generated Go is deliberately
// invalid (Go rejects the recursive alias the type lowers to), so this file
// is in unwrappedTranspilerFiles.
func TestSelfTailCallSelfReferentialFuncType(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	trans := transpiler.NewGalaToGoTranspiler(p, a, transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator())

	for _, tail := range []string{
		"func turn(n int, f Loop) int = if (n == 0) 7 else turn(n - 1, f())",
		"func turn(n int, f func() *Loop) int = if (n == 0) 7 else turn(n - 1, f)",
		"func turn(n int, f func() Option[Loop]) int = if (n == 0) 7 else turn(n - 1, f)",
	} {
		got, err := trans.Transpile(`package main

type Loop func() Loop

func me() Loop = me

`+tail+`

func main() {
    Println(7)
}
`, "")
		assert.NoError(t, err, tail)
		assert.Contains(t, got, "for {", tail)
	}
}
