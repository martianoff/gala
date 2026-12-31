package concurrency

import (
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler/scopewalk"
	"martianoff/gala/internal/transpiler/scopewalk/nativewalk"
)

// The capture analysis on galop's native tree: each function walks the
// closure's scopes with the scope walk on the native tree (nativewalk).

// FreeVariablesInLambdaNative returns the free variables captured by an
// explicit lambda. The lambda's declared parameters are bound (never
// captured); its body may be an expression (`(x) => x + n`) or a block
// (`(x) => { ... }`).
func FreeVariablesInLambdaNative(lambda native.LambdaExpressionNode) []Capture {
	return capturesOf(func(w *scopewalk.Walker) { nativewalk.New(w, nil).Walk(lambda.GalaNodeRef) })
}

// FreeVariablesInExpressionNative returns the free variables of a bare
// expression — the shape a by-name / thunk argument desugars to.
// `Future(counter + 1)` is analyzed by calling this with the expression
// `counter + 1` and no params, which is identical to analyzing the explicit
// thunk `() => counter + 1`.
//
// paramNames lets a caller seed additional bound names (e.g. an implicit
// parameter of the thunk); pass nil/empty for the common Future/Spawn thunk.
func FreeVariablesInExpressionNative(paramNames []string, expr native.ExpressionNode) []Capture {
	return FreeVariablesInSequenceNative(paramNames, []native.GalaNodeRef{expr.GalaNodeRef})
}

// FreeVariablesInSequenceNative returns the free variables of a closure whose
// parameters are paramNames and whose body is nodes, statements or
// expressions, in order: a name one of them binds is bound in those after it.
// It is the shape of a `bind` continuation, which is written as the rest of a
// block rather than as a lambda.
func FreeVariablesInSequenceNative(paramNames []string, nodes []native.GalaNodeRef) []Capture {
	return capturesOf(func(w *scopewalk.Walker) {
		inThunkScope(w, paramNames, func() {
			for _, n := range nodes {
				nativewalk.New(w, nil).Walk(n)
			}
		})
	})
}
