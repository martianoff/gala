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

// valueScope is what precedes an expression in e: the statements before it in
// each block around it, and the patterns of the match arms around it, outermost
// first.
type valueScope []native.GalaNodeRef

// and is s with n inside it.
func (s valueScope) and(n native.GalaNodeRef) valueScope { return append(slices.Clip(s), n) }

// bind walks s, binding the names it declares. A pattern binds every identifier
// it spells: hiding too many can only miss a capture, never invent one.
func (s valueScope) bind(w *scopewalk.Walker) {
	for _, n := range s {
		switch n.Kind() {
		case native.GalaKIND_expressionPattern, native.GalaKIND_typedPattern, native.GalaKIND_restPattern:
			nativewalk.BindIdentifiersIn(w, n)
		default:
			nativewalk.New(w, nil).Walk(n)
		}
	}
}

// free is the free variables of n, written in s.
func (s valueScope) free(n native.GalaNodeRef) []Capture {
	c := newCaptureCollector()
	c.walker.PushScope()
	s.bind(c.walker)
	c.out, c.index = nil, map[string]int{} // the scope's own uses
	nativewalk.New(c.walker, nil).Walk(n)
	return c.result()
}

// read adds what n, an expression or a statement yielding one, written in s,
// captures or names.
func (v *functionValue) read(n native.GalaNodeRef, s valueScope) {
	for n.Ok() {
		switch n.Kind() {
		case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral:
			for _, c := range s.free(n) {
				if c.Used() {
					v.captures = append(v.captures, c.Name)
				}
			}
			return
		case native.GalaKIND_ifExpression:
			for branch := range parser.NativeKids(n, native.GalaKIND_ifExprBranch) {
				v.read(branch, s)
			}
			return
		case native.GalaKIND_ifStatement:
			ifs := native.IfStatementNode{GalaNodeRef: n}
			for _, b := range ifs.AllBlock() {
				v.read(b.GalaNodeRef, s)
			}
			n = ifs.IfStatement().GalaNodeRef
			continue
		case native.GalaKIND_postfixExpr:
			if clauses := (native.PostfixExprNode{GalaNodeRef: n}).AllCaseClause(); len(clauses) > 0 {
				for _, cc := range clauses {
					arm := s.and(cc.Pattern().GalaNodeRef)
					v.read(cc.GetBodyBlock().GalaNodeRef, arm)
					v.read(cc.GetBodyReturn().GalaNodeRef, arm)
					v.read(cc.GetBodyStmt().GalaNodeRef, arm)
				}
				return
			}
		case native.GalaKIND_block:
			statements := (native.BlockNode{GalaNodeRef: n}).AllStatement()
			if len(statements) == 0 {
				return
			}
			last := len(statements) - 1
			for _, before := range statements[:last] {
				s = s.and(before.GalaNodeRef)
			}
			n = statements[last].GalaNodeRef
			continue
		case native.GalaKIND_returnStatement:
			n = (native.ReturnStatementNode{GalaNodeRef: n}).Expression().GalaNodeRef
			continue
		case native.GalaKIND_primary:
			prim := native.PrimaryNode{GalaNodeRef: n}
			if prim.Identifier().Ok() {
				if len(s.free(n)) > 0 {
					v.values = append(v.values, parser.NativeText(n))
					return
				}
				n, s = s.valOf(n)
				continue
			}
			if elems := prim.TupleExpressionList().AllExpression(); len(elems) > 0 {
				if len(elems) > 1 {
					return // a tuple
				}
				n = elems[0].GalaNodeRef
				continue
			}
		}
		n = soleChild(n)
	}
}

// valOf is the initializer of the `val` that use, the expression naming what s
// binds, reads, and the scope it is written in; no node when s binds the name
// otherwise.
func (s valueScope) valOf(use native.GalaNodeRef) (native.GalaNodeRef, valueScope) {
	for i := len(s) - 1; i >= 0; i-- {
		if len(s[i:i+1].free(use)) > 0 {
			continue // bound further out
		}
		n := s[i]
		for n.Ok() && n.Kind() != native.GalaKIND_valDeclaration {
			n = soleChild(n)
		}
		if !n.Ok() {
			break
		}
		d := native.ValDeclarationNode{GalaNodeRef: n}
		names, inits := d.IdentifierList().AllIdentifier(), d.ExpressionList().AllExpression()
		if len(names) != len(inits) {
			break
		}
		for k, name := range names {
			if name.GetText() == parser.NativeText(use) {
				return inits[k].GalaNodeRef, s[:i]
			}
		}
		break
	}
	return native.GalaNodeRef{}, nil
}

// soleChild is n's one child when that is a node, no node otherwise.
func soleChild(n native.GalaNodeRef) native.GalaNodeRef {
	if n.ChildCount() != 1 {
		return native.GalaNodeRef{}
	}
	return n.Child(0).Node()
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
		n = soleChild(n)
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
