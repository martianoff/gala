package transformer

import "martianoff/gala/internal/transpiler"

// CountRuns makes tr count, in the result, the times it starts to lower a file.
func CountRuns(tr transpiler.ASTTransformer) *int {
	runs := new(int)
	tr.(*galaASTTransformer).onRun = func() { *runs++ }
	return runs
}
