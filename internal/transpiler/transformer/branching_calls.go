package transformer

import (
	"fmt"
	"go/ast"
	"strings"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// A match or if-expression whose value is used lowers to a function literal
// called at once. Two things about that call are known only once the code
// around it is lowered, so each one is recorded with the construct's source
// position and checkBranchingCalls looks at the finished file:
//
//   - With no typed branch and no slot type, the function has no result.
//     That is right wherever its value is not used: a statement, the tail of a
//     lambda or function body that then returns nothing, an arm of such a
//     construct. Anywhere else Go rejects the call with "(no value) used as
//     value", far from the GALA source: GALA-E0068.
//   - A `return` written in one of its arms leaves only the function literal.
//     That is the same as leaving the enclosing function when the call is
//     itself returned — `return x match {...}`, the tail of a function or
//     lambda with a result — but anywhere else the enclosing function would
//     go on running with the returned value as the match's: GALA-E0069. (A
//     construct a local `val` or `var` is initialized with, or a variable
//     assigned, is lowered as statements instead, so its `return` does leave
//     the function; see hoisted_value.go.)

// branchingSite is the source position and kind ("match" or "if-expression")
// of a recorded call.
type branchingSite struct {
	loopControlSite
	kind string
	// end is the line the construct ends on, which endBranchingCalls marks
	// the end of the function literal with; 0 when markers are off.
	end int
}

// recordBranchingCall records call, the lowering of the construct of kind
// written at at whose value is used.
func (t *galaASTTransformer) recordBranchingCall(call *ast.CallExpr, kind string, at srcNode) {
	if t.branchingCalls == nil {
		t.branchingCalls = make(map[*ast.CallExpr]branchingSite)
	}
	line, col := at.start()
	t.branchingCalls[call] = branchingSite{loopControlSite{line, col}, kind, t.stopLine(at)}
}

// recordMarkedType records typ as the type of call, the lowering of an if or a
// match, when it has boundary markers: call's function literal is a Go type,
// which has none.
func (t *galaASTTransformer) recordMarkedType(call *ast.CallExpr, typ transpiler.Type) {
	if transpiler.HasMarkers(typ) {
		t.exprTypeCache[call] = typ
	}
}

// recordUserReturn records ret as lowered from a source `return` at line:col.
func (t *galaASTTransformer) recordUserReturn(ret *ast.ReturnStmt, line, col int) {
	if t.userReturns == nil {
		t.userReturns = make(map[*ast.ReturnStmt]loopControlSite)
	}
	t.userReturns[ret] = loopControlSite{line, col}
}

// checkBranchingCalls reports the first recorded call in file whose value is
// used though it has none (GALA-E0068), or the first source `return` that
// leaves only such a call (GALA-E0069). The file is walked rather than the
// maps: a lowering built for an alternative that was then thrown away is in a
// map but not in the file.
func (t *galaASTTransformer) checkBranchingCalls(file *ast.File) error {
	if len(t.branchingCalls) == 0 {
		return nil
	}
	var stack []ast.Node
	var found error
	ast.Inspect(file, func(n ast.Node) bool {
		if found != nil {
			return false
		}
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch x := n.(type) {
		case *ast.CallExpr:
			if site, ok := t.branchingCalls[x]; ok && isVoidIIFE(x) {
				if _, stmt := stack[holderIndex(stack, len(stack)-1)].(*ast.ExprStmt); !stmt {
					found = untypedBranchingError(site.kind, site.line, site.col)
				}
			}
		case *ast.ReturnStmt:
			if pos, ok := t.userReturns[x]; ok {
				if site, trapped := t.trappingCall(stack); trapped {
					found = galaerr.NewCodedSemanticError(
						galaerr.CodeReturnInBranchingValue,
						pos.line, pos.col,
						fmt.Sprintf("`return` inside %s whose value is used leaves only the %s, not the function", withArticle(site.kind), site.kind),
						fmt.Sprintf("initialize a `val` with the %s first (`val x = ...`) and use `x`: there a `return` in it leaves the function", site.kind))
				}
			}
		}
		return true
	})
	return found
}

// checkReturnValues reports the first source `return` in file that does not
// fit the function it leaves: one with no value where the function has a
// result (GALA-E0157), or one with a value where it has none (GALA-E0158),
// which Go rejects with "not enough return values" and "too many return
// values". The file is walked, as in checkBranchingCalls: whether a lambda has
// a result, and which function a `return` written in a match arm or a branch
// leaves, show only once the code around it is lowered.
func (t *galaASTTransformer) checkReturnValues(file *ast.File) error {
	if len(t.userReturns) == 0 {
		return nil
	}
	var found error
	// walk checks the body of a function with these results, lambda when it
	// is one.
	var walk func(body *ast.BlockStmt, results *ast.FieldList, lambda bool)
	visit := func(results *ast.FieldList, lambda bool) func(ast.Node) bool {
		return func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.FuncDecl:
				walk(x.Body, x.Type.Results, false)
				return false
			case *ast.FuncLit:
				walk(x.Body, x.Type.Results, true)
				return false
			case *ast.ReturnStmt:
				pos, ok := t.userReturns[x]
				switch hasResult := results.NumFields() > 0; {
				case found != nil || !ok:
				case hasResult && len(x.Results) == 0:
					found = bareReturnError(pos, t.resultValueType(results))
				case !hasResult && len(x.Results) > 0:
					found = returnValueError(pos, lambda)
				}
			}
			return found == nil
		}
	}
	walk = func(body *ast.BlockStmt, results *ast.FieldList, lambda bool) {
		if body != nil {
			ast.Inspect(body, visit(results, lambda))
		}
	}
	ast.Inspect(file, visit(nil, false))
	return found
}

// resultValueType is the type of the GALA value a function with these Go
// results gives, nil when it has none GALA names.
func (t *galaASTTransformer) resultValueType(results *ast.FieldList) transpiler.Type {
	if results.NumFields() == 1 {
		return t.astTypeToTranspilerType(results.List[0].Type)
	}
	if value, err := t.goResultsValue(results); err == nil {
		return value.Type
	}
	return nil
}

// bareSourceReturn is where the first source `return` with no value in n, not
// counting the function literals in it, is written.
func (t *galaASTTransformer) bareSourceReturn(n ast.Node) (pos loopControlSite, ok bool) {
	holdsOutsideFuncLit(n, func(m ast.Node) bool {
		if ret, isRet := m.(*ast.ReturnStmt); isRet && len(ret.Results) == 0 {
			pos, ok = t.userReturns[ret]
		}
		return ok
	})
	return pos, ok
}

// bareReturnError is GALA-E0157 for the `return` at pos that leaves a function
// or lambda whose result is of type result, unusable when it is not known.
func bareReturnError(pos loopControlSite, result transpiler.Type) error {
	returns := "a value"
	if !transpiler.IsUnusable(result) {
		returns = displayType(result)
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeBareReturn,
		pos.line, pos.col,
		fmt.Sprintf("`return` without a value in a function or lambda that returns %s", returns),
		"give the `return` a value; only a function or lambda with no result returns nothing")
}

// holdsSourceReturnValue reports whether n holds a source `return` with a
// value, not counting the function literals in it.
func (t *galaASTTransformer) holdsSourceReturnValue(n ast.Node) bool {
	return holdsOutsideFuncLit(n, func(m ast.Node) bool {
		ret, ok := m.(*ast.ReturnStmt)
		if !ok || len(ret.Results) == 0 {
			return false
		}
		_, user := t.userReturns[ret]
		return user
	})
}

// returnValueError is GALA-E0158 for the `return` with a value at pos that
// leaves a function with no result, or a lambda with none.
func returnValueError(pos loopControlSite, lambda bool) error {
	hint := "drop the value; a function that returns one declares its result type, as in `func f() int`"
	if lambda {
		hint = "drop the value; a lambda's result type is declared, as in `(x int) int => { ... }`, or inferred from where it is passed or from its last value"
	}
	return galaerr.NewCodedSemanticError(
		galaerr.CodeReturnValueNoResult,
		pos.line, pos.col,
		"`return` with a value in a function or lambda that has no result",
		hint)
}

// trappingCall reports the recorded call a `return` — the top of stack, the
// path from the file to it — leaves without leaving the enclosing function:
// the innermost function literal around it is a recorded call's (stack[j] the
// literal, stack[j-1] the call, holderIndex what holds the call), and that
// call's value is neither returned nor the trailing statement of a function
// body (where leaving it is leaving that function).
func (t *galaASTTransformer) trappingCall(stack []ast.Node) (branchingSite, bool) {
	i := len(stack) - 1
	for {
		j := i - 1
		for j >= 0 {
			if _, ok := stack[j].(*ast.FuncLit); ok {
				break
			}
			if _, ok := stack[j].(*ast.FuncDecl); ok {
				return branchingSite{}, false
			}
			j--
		}
		if j < 2 {
			return branchingSite{}, false
		}
		call, ok := stack[j-1].(*ast.CallExpr)
		if !ok || call.Fun != stack[j] {
			return branchingSite{}, false
		}
		site, ok := t.branchingCalls[call]
		if !ok {
			return branchingSite{}, false
		}
		h := holderIndex(stack, j-1)
		switch stack[h].(type) {
		case *ast.ReturnStmt:
			i = h
			continue
		case *ast.ExprStmt:
			if h >= 2 && isTrailingStmtOfFuncBody(stack[h-2], stack[h-1], stack[h]) {
				i = h
				continue
			}
		}
		return site, true
	}
}

// holderIndex is the index in stack of the node that holds stack[i], looking
// through parentheses around it.
func holderIndex(stack []ast.Node, i int) int {
	h := i - 1
	for h > 0 {
		if _, paren := stack[h].(*ast.ParenExpr); !paren {
			break
		}
		h--
	}
	return h
}

// isTrailingStmtOfFuncBody reports whether stmt is the last statement of
// block, the body of fn, a function literal or declaration.
func isTrailingStmtOfFuncBody(fn, block, stmt ast.Node) bool {
	b, ok := block.(*ast.BlockStmt)
	if !ok || len(b.List) == 0 || b.List[len(b.List)-1] != stmt {
		return false
	}
	switch f := fn.(type) {
	case *ast.FuncLit:
		return f.Body == b
	case *ast.FuncDecl:
		return f.Body == b
	}
	return false
}

// withArticle is name, such as "match", "if-expression" or a type name,
// after "a" or "an" (by its first letter: "a uint8", "an int").
func withArticle(name string) string {
	if name != "" && strings.ContainsRune("aeioAEIO", rune(name[0])) {
		return "an " + name
	}
	return "a " + name
}

// branchNoun names a branch of a construct of kind: an arm of a match, a
// branch of an if-expression.
func branchNoun(kind string) string {
	if kind == "match" {
		return "arm"
	}
	return "branch"
}

// untypedBranchingError is GALA-E0068 for the construct of kind at line:col
// whose value is used though no branch of it has a typed value.
func untypedBranchingError(kind string, line, col int) error {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUntypedBranchingValue,
		line, col,
		fmt.Sprintf("cannot infer the type of this %s: its value is used, but no %s has a typed value", kind, branchNoun(kind)),
		fmt.Sprintf("end each %s in the value the %s stands for (e.g. `Some(1)`, or `None[int]()` with its type spelled out), or use the %s as a statement on its own line", branchNoun(kind), kind, kind))
}

// leavingBranchingError is GALA-E0068 for the construct of kind at line:col
// that initializes a declaration though every branch of it leaves with a
// `break`, `continue` or a `return` with no value: the declaration is never
// reached, and nothing gives it a type.
func leavingBranchingError(kind string, line, col int) error {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUntypedBranchingValue,
		line, col,
		fmt.Sprintf("this %s has no value: every %s leaves with `return`, `break` or `continue`", kind, branchNoun(kind)),
		fmt.Sprintf("use the %s as a statement on its own line; nothing after it in the block runs", kind))
}

// unknownBranchTypeError is GALA-E0068 for an if-expression at line:col whose
// branches have values, but of no known type (`if (c) nil else nil`): unlike
// a construct with no value, a declared type gives it one.
func unknownBranchTypeError(line, col int) error {
	return galaerr.NewCodedSemanticError(
		galaerr.CodeUntypedBranchingValue,
		line, col,
		"cannot infer the type of this if-expression: no branch has a known type",
		"declare the type its value fills (e.g. `val x Option[int] = if (...) ...`) or give a branch a typed value (e.g. `None[int]()`)")
}
