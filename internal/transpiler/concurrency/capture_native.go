package concurrency

import (
	"martianoff/gala/internal/parser"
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

// FunctionValueNative reads e as a function value: captures is the free
// variables of the lambda or partial function e is, and values the name e is;
// both, for an if expression, of each of its branches. They are nil for any
// other expression, which does not show what its value captures, and for a
// branch written as a block.
func FunctionValueNative(e native.ExpressionNode) (captures, values []string) {
	n := e.GalaNodeRef
	for {
		switch n.Kind() {
		case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral:
			for _, c := range FreeVariablesInSequenceNative(nil, []native.GalaNodeRef{n}) {
				if c.Used() {
					captures = append(captures, c.Name)
				}
			}
			return captures, nil
		case native.GalaKIND_identifier:
			return nil, []string{parser.NativeText(n)}
		case native.GalaKIND_ifExpression:
			for branch := range parser.NativeKids(n, native.GalaKIND_ifExprBranch) {
				if b := (native.IfExprBranchNode{GalaNodeRef: branch}).Expression(); b.Ok() {
					c, v := FunctionValueNative(b)
					captures, values = append(captures, c...), append(values, v...)
				}
			}
			return captures, values
		case native.GalaKIND_primary:
			if list := (native.PrimaryNode{GalaNodeRef: n}).TupleExpressionList(); list.Ok() {
				only, ok := parser.OnlyNativeKid(list.GalaNodeRef, native.GalaKIND_expression)
				if !ok {
					return nil, nil // a tuple
				}
				n = only
				continue
			}
		}
		if n.ChildCount() != 1 || !n.Child(0).Node().Ok() {
			return nil, nil
		}
		n = n.Child(0).Node()
	}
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
