package parser

import (
	"fmt"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
)

// GALA-E0155: an assignment or an increment as the body of an expression
// lambda, `(x) => total += x`. It is a statement and gives no value, so GALA
// writes it in a block, `(x) => { total += x }`. The parser used to read
// `(x) => total` and stop at the operator, reporting raw errors at an earlier
// `(` of the line and at the operator.
//
// It is found from the tokens as the Go constructs of go_habits.go are, and
// the parse is retried as if the body were its target alone. A lambda that is
// a statement of its own parses, as an assignment to the lambda, and is found
// in the tree (lambdaTargets).

// lambdaAssignmentError is GALA-E0155 at line:col for the lambda whose
// parameters are written params and whose body is the assignment or increment
// body, with operator op. The hint leaves out a result type the lambda
// declares: the block gives no value.
func lambdaAssignmentError(line, col int, params, body, op string) *galaerr.SemanticError {
	what := "an assignment"
	switch op {
	case "++":
		what = "an increment"
	case "--":
		what = "a decrement"
	}
	return galaerr.NewCodedSemanticError(galaerr.CodeLambdaAssignment, line, col,
		fmt.Sprintf("%s is a statement, not a lambda's result", what),
		fmt.Sprintf("write the body as a block: `%s => { %s }`", short(oneLine(params)), short(oneLine(body))))
}

// lambdaAssignment is GALA-E0155 for the lambda whose `=>` is at i.
func (s *habitScanner) lambdaAssignment(i int) {
	params := s.lambdaParams(i)
	if params < 0 || s.namesList(params) || s.opensFuncType(params) {
		return
	}
	op := s.assignmentOp(i + 1)
	if op < 0 || s.inCaseHead(i) {
		return
	}
	end := op
	if txt := s.text(op); txt != "++" && txt != "--" {
		end = s.assignedValueEnd(op, s.insideParens(i))
		if end == op {
			return // no value: `(x) => total =`
		}
	}
	body := s.src(i+1, end)
	// The head is the `=>` alone: a construct in the target or the value is
	// reported too.
	h := s.add(galaerr.CodeLambdaAssignment, i+1, end, i, "", "")
	if h == nil {
		return
	}
	err := lambdaAssignmentError(h.err.Line, h.err.Column, s.src(params, s.match(params)), body, s.text(op))
	err.EndColumn = h.err.EndColumn
	h.err = err
	h.cut = [2]int{op, end} // the target stays, as the lambda's body
}

// lambdaTargets is GALA-E0155 for each assignment and increment of tree whose
// target is a whole lambda: the statement `(x) => total += x`, which the
// grammar reads as `((x) => total) += x`. tree is of a parse without errors:
// in an error-recovered one, a case arm can read as a lambda.
func lambdaTargets(tree *native.GalaTree) []*galaerr.SemanticError {
	var out []*galaerr.SemanticError
	for i, n := range tree.Nodes {
		if n.Rule != native.GalaRULE_assignment && n.Rule != native.GalaRULE_incDecStmt {
			continue
		}
		stmt := tree.Node(i)
		lambda := innermostLambda(stmt.Child(0).Node())
		body := lambda.Expression()
		if stmt.ChildCount() < 2 || !isPlace(body.GalaNodeRef) {
			continue // no lambda, or one whose body no assignment can set
		}
		start, stop := body.Start(), stmt.Stop()
		text := tree.Src[start.Start:stop.End]
		err := lambdaAssignmentError(int(start.Line), int(start.Column),
			lambda.Parameters().SourceText(), text, stmt.Child(1).Terminal().GetText())
		if !strings.Contains(text, "\n") {
			err = err.WithSpan(int(start.Column) + len([]rune(text)))
		}
		out = append(out, err)
	}
	return out
}

// innermostLambda is the lambda that n, an assignment's target, is and
// nothing more; for a curried one, `(x) => (y) => n`, the innermost. It is no
// node when n is no lambda.
func innermostLambda(n native.GalaNodeRef) native.LambdaExpressionNode {
	var lambda native.LambdaExpressionNode
	for n.Ok() {
		if n.Rule() == native.GalaRULE_lambdaExpression {
			lambda = native.LambdaExpressionNode{GalaNodeRef: n}
			n = lambda.Expression().GalaNodeRef
			continue
		}
		if n.ChildCount() != 1 {
			break
		}
		n = n.Child(0).Node()
	}
	return lambda
}

// isPlace reports whether the expression n is written as an assignment's
// target is: a name, a chain of selectors, indexes and calls, or `*` of one.
func isPlace(n native.GalaNodeRef) bool {
	for n.Ok() {
		switch n.Rule() {
		case native.GalaRULE_postfixExpr:
			p := native.PostfixExprNode{GalaNodeRef: n}
			return !p.MATCH().Ok() && (len(p.AllPostfixSuffix()) > 0 || p.PrimaryExpr().Primary().Identifier().Ok())
		case native.GalaRULE_unaryExpr:
			u := native.UnaryExprNode{GalaNodeRef: n}
			if op := u.UnaryOp(); op.Ok() {
				if op.GetText() != "*" {
					return false
				}
				n = u.UnaryExpr().GalaNodeRef
				continue
			}
		}
		if n.ChildCount() != 1 {
			return false
		}
		n = n.Child(0).Node()
	}
	return false
}

// lambdaParams is the `(` of the parameter list of the lambda whose `=>` is
// at i, or -1 when none is written before it on its line: a bare parameter
// (GALA-E0042), or a case pattern that is no parenthesized one. The list may
// be followed by a result type.
func (s *habitScanner) lambdaParams(i int) int {
	for k := i - 1; k >= 0 && s.endLine(k) == s.line(i); k-- {
		switch txt := s.text(k); {
		case txt == ")":
			k = s.match(k)
			if k < 0 || s.typ(k-1) == native.GalaIF {
				return -1 // `if (c) x => ...`, or a guard
			}
			if s.typ(k-1) != native.GalaFUNC {
				return k
			}
			k-- // the parameters of a function type, the lambda's result
		case txt == "]":
			if k = s.match(k); k < 0 {
				return -1
			}
		case s.isIdent(k) && (k == i-1 || !s.isIdent(k+1)), txt == ".", txt == "*", txt == "map":
			// part of a result type
		default:
			return -1
		}
	}
	return -1
}

// namesList reports whether the `(` at i follows a name, type arguments or
// `func` on its line, so that it opens no lambda's parameters: an extractor's
// `case Some(x) =>`, or a declaration mistyped as `func f(x int) => int = x`.
func (s *habitScanner) namesList(i int) bool {
	if i == 0 || s.endLine(i-1) < s.line(i) {
		return false
	}
	return s.isIdent(i-1) || s.text(i-1) == "]" || s.typ(i-1) == native.GalaFUNC
}

// opensFuncType reports whether the `(` at i opens a function type written
// as Scala writes one, where a declaration has its type:
// `val f: (int) => int = g`, `func f() (int) => int = g`.
func (s *habitScanner) opensFuncType(i int) bool {
	if i == 0 {
		return false
	}
	switch s.text(i - 1) {
	case ":":
		return true
	case ")":
		// The parameters of a declaration, not an `if`'s condition.
		open := s.match(i - 1)
		return open >= 0 && s.line(i-1) == s.line(i) && s.namesList(open)
	case "=>":
		// `(int) => (int) => int`
		outer := s.lambdaParams(i - 1)
		return outer >= 0 && (s.opensFuncType(outer) ||
			s.namesList(outer) && (s.typ(outer-2) == native.GalaVAL || s.typ(outer-2) == native.GalaVAR))
	}
	return false
}

// assignmentOp is the assignment or increment operator of the statement at
// token i, whose target is one operand on one line, `total`, `p.x`, `m[k]`
// or `*p`, or -1 when no such statement is there.
func (s *habitScanner) assignmentOp(i int) int {
	from := i
	for s.text(from) == "*" {
		from++
	}
	for k := from; k < s.n; k++ {
		if k > from && s.line(k) > s.endLine(k-1) {
			return -1
		}
		switch s.text(k) {
		case "=", "+=", "-=", "*=", "/=", "++", "--":
			if k == from {
				return -1
			}
			if s.isIdent(k-1) || s.text(k-1) == ")" || s.text(k-1) == "]" {
				if start, _ := s.operand(k - 1); start == from {
					return k
				}
			}
			return -1
		case "(", "[":
			k = s.closeOf(k)
		case ".":
		default:
			if !s.isIdent(k) {
				return -1
			}
		}
	}
	return -1
}

// inCaseHead reports whether the `=>` at i ends the head of a case clause,
// `case (a, b) =>`, rather than a lambda's parameters. An arm's body may
// itself be a lambda, `case 1 => (x) => ...`.
func (s *habitScanner) inCaseHead(i int) bool {
	for k := i - 1; k >= 0; k-- {
		switch s.text(k) {
		case "case":
			return true
		case "=>", "(", "[", "{":
			return false
		case ")", "]", "}":
			if k = s.match(k); k < 0 {
				return false
			}
		}
	}
	return false
}

// insideParens reports whether token i is in `(...)` or `[...]` before any
// block, where a line break ends nothing. A bracket that is never closed
// encloses nothing.
func (s *habitScanner) insideParens(i int) bool {
	for k := i - 1; k >= 0; k-- {
		switch s.text(k) {
		case "(", "[":
			if s.match(k) >= 0 {
				return true
			}
		case "{":
			return false
		case ")", "]", "}":
			if k = s.match(k); k < 0 {
				return false
			}
		}
	}
	return false
}

// assignedValueEnd is the last token of the value after the assignment
// operator at op, or op when it has none: up to a `,`, a `;`, a bracket that
// closes what the lambda is in, or the `else` of an `if` it is a branch of.
// Outside parentheses (inParens) a line break ends it too, unless an operator
// or an `if ... else` of the value goes on over it.
func (s *habitScanner) assignedValueEnd(op int, inParens bool) int {
	k := op
	ifs := 0      // the value's `if`s with no `else` yet
	condEnd := -1 // the `)` of the last one's condition
	for k+1 < s.n {
		next := k + 1
		switch s.text(next) {
		case ",", ";", ")", "]", "}", "case":
			return k
		case "else":
			if ifs == 0 {
				return k
			}
		}
		switch s.typ(next) {
		case native.GalaNL_STAR, native.GalaNL_AMP:
			return k // begins a statement
		}
		if !inParens && k > op && k != condEnd && s.line(next) > s.endLine(k) &&
			!continues(s.text(k)) && !continues(s.text(next)) {
			return k
		}
		k = next
		switch s.text(k) {
		case "if":
			ifs++
			if s.text(k+1) == "(" {
				condEnd = s.closeOf(k + 1)
			}
		case "else":
			ifs--
		}
		if s.isOpen(k) {
			k = s.closeOf(k)
		}
	}
	return k
}

// continues reports whether the token text, at a line break, joins the lines
// into one expression.
func continues(text string) bool {
	return text != "" && strings.Contains(" . + - * / % | || & && ^ &^ << >> == != < <= > >= => else match ", " "+text+" ")
}
