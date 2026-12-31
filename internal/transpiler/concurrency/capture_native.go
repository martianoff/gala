package concurrency

import (
	"slices"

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
// variables of the lambdas and partial functions e is or chooses between, by
// an if or a match, and values the names whose values it may take. They are
// nil for any other expression, which does not show what its value captures.
func FunctionValueNative(e native.ExpressionNode) (captures, values []string) {
	var v functionValue
	v.read(e.GalaNodeRef, nil)
	return v.captures, v.values
}

// functionValue collects FunctionValueNative's result.
type functionValue struct{ captures, values []string }

// read adds what n, an expression or a statement yielding one, captures or
// names. hidden is the names n may see bound outside it: each is left out.
func (v *functionValue) read(n native.GalaNodeRef, hidden []string) {
	for n.Ok() {
		switch n.Kind() {
		case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral:
			for _, c := range FreeVariablesInSequenceNative(hidden, []native.GalaNodeRef{n}) {
				if c.Used() {
					v.captures = append(v.captures, c.Name)
				}
			}
			return
		case native.GalaKIND_identifier:
			if name := parser.NativeText(n); !slices.Contains(hidden, name) {
				v.values = append(v.values, name)
			}
			return
		case native.GalaKIND_ifExpression:
			for branch := range parser.NativeKids(n, native.GalaKIND_ifExprBranch) {
				v.read(branch, hidden)
			}
			return
		case native.GalaKIND_postfixExpr:
			if clauses := (native.PostfixExprNode{GalaNodeRef: n}).AllCaseClause(); len(clauses) > 0 {
				for _, cc := range clauses {
					bound := identifiersIn(hidden, cc.Pattern().GalaNodeRef)
					v.read(cc.GetBodyBlock().GalaNodeRef, bound)
					v.read(cc.GetBodyReturn().GalaNodeRef, bound)
					v.read(cc.GetBodyStmt().GalaNodeRef, bound)
				}
				return
			}
		case native.GalaKIND_block:
			statements := (native.BlockNode{GalaNodeRef: n}).AllStatement()
			if len(statements) == 0 {
				return
			}
			last := len(statements) - 1
			for _, s := range statements[:last] {
				hidden = identifiersIn(hidden, s.GalaNodeRef)
			}
			n = statements[last].GalaNodeRef
			continue
		case native.GalaKIND_returnStatement:
			n = (native.ReturnStatementNode{GalaNodeRef: n}).Expression().GalaNodeRef
			continue
		case native.GalaKIND_primary:
			if elems := (native.PrimaryNode{GalaNodeRef: n}).TupleExpressionList().AllExpression(); len(elems) > 0 {
				if len(elems) > 1 {
					return // a tuple
				}
				n = elems[0].GalaNodeRef
				continue
			}
		}
		if n.ChildCount() != 1 {
			return
		}
		n = n.Child(0).Node()
	}
}

// identifiersIn is names and every identifier n spells, a superset of the
// names it binds: hiding too many can only miss a capture, never invent one.
func identifiersIn(names []string, n native.GalaNodeRef) []string {
	names = slices.Clip(names)
	if n.Ok() {
		n.Walk(func(n native.GalaNodeRef) bool {
			if n.Kind() == native.GalaKIND_identifier {
				names = append(names, parser.NativeText(n))
			}
			return true
		})
	}
	return names
}

// TupleElementsNative is the elements of e when it is a written tuple
// (`(a, b)`), nil otherwise.
func TupleElementsNative(e native.ExpressionNode) []native.ExpressionNode {
	n := e.GalaNodeRef
	for n.Ok() {
		if n.Kind() == native.GalaKIND_primary {
			if elems := (native.PrimaryNode{GalaNodeRef: n}).TupleExpressionList().AllExpression(); len(elems) > 1 {
				return elems
			}
		}
		if n.ChildCount() != 1 {
			return nil
		}
		n = n.Child(0).Node()
	}
	return nil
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
