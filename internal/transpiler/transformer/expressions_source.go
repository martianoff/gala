package transformer

import (
	"errors"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"slices"
	"strings"

	"martianoff/gala/galaerr"
	galaparser "martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/registry"
)

// Expressions on galop's native tree. The walk below covers the operator
// chain (or, and, equality, relational, additive, multiplicative), unary
// operators, identifiers, literals, string interpolation, parenthesized
// expressions and tuples, if-expressions, and member accesses, indexes and
// calls (postfix_source.go, calls_source.go), with the values their arguments
// pass and the shape a slot-typed value is lowered by (args_source.go), and
// hands a lambda to lowerLambda (lambdas_source.go), a partial function to
// transformPartialFunctionLiteral (partialSrc) and a composite literal to
// transformCompositeLiteral (compositeSrc). The blocks of an if-expression's
// branches are lowered by lowerIfExprBranchBlock.
//
// The native readers dispatch with Kind() and read children through the rule
// handles and NativeKids, never through Typed() or the All accessors (see
// declarations_native.go).

// exprSrc is an expression node of the native tree.
type exprSrc struct {
	node native.GalaNodeRef
}

// nativeExpr is the expression node n, which its reader requires: on a
// tree that parsed a required child is always there, so a missing one is a
// bug in the walk or in galop's parser, raised as an internal error, not
// lowered silently to no expression.
func nativeExpr(n native.GalaNodeRef) exprSrc {
	if !n.Ok() {
		// invariant: native-tree — the walk reads only cleanly parsed trees.
		panic("native tree: no node, not an expression")
	}
	return exprSrc{node: n}
}

// ok reports whether e is an expression, not the zero exprSrc.
func (e exprSrc) ok() bool { return e.node.Ok() }

// at is where e is written.
func (e exprSrc) at() srcNode { return srcNode{node: e.node} }

// text is GetText of e.
func (e exprSrc) text() string { return e.at().text() }

// soleToken is the text and position of e's one token, and false when e
// spans more or none. It runs on every expression statement (loop control,
// a Go-only keyword), so it looks at the tokens rather than walking the
// precedence chain: a bare name is a single token.
func (e exprSrc) soleToken() (text string, line, col int, ok bool) {
	if !e.node.Ok() {
		return "", 0, 0, false
	}
	i := e.node.StartIndex()
	if e.node.StopIndex() != i {
		return "", 0, 0, false
	}
	tok := e.node.Start()
	return galaparser.NativeText(e.node), int(tok.Line), int(tok.Column), true
}

// bareIdent is the name e is, with no operator, suffix or call around it (a
// `match` may follow it), and "" when e is something else.
func (e exprSrc) bareIdent() string {
	p := e.solePostfix()
	if !p.ok() || p.hasSuffixes() {
		return ""
	}
	return p.primaryIdent()
}

// isNil reports whether e is the literal `nil`: a single
// token, checked without rendering the expression's text.
func (e exprSrc) isNil() bool {
	text, _, _, ok := e.soleToken()
	return ok && text == "nil"
}

// lowerExpr lowers e.
func (t *galaASTTransformer) lowerExpr(e exprSrc) (ast.Expr, error) {
	return t.lowerExprNative(e.node)
}

// trackNativePosition records the position of n, a native node: where an error
// raised by a deeply nested helper is reported.
func (t *galaASTTransformer) trackNativePosition(n native.GalaNodeRef) {
	start := n.Start()
	t.lastLine, t.lastCol = int(start.Line), int(start.Column)
}

// lowerExprNative lowers n, an expression node.
func (t *galaASTTransformer) lowerExprNative(n native.GalaNodeRef) (ast.Expr, error) {
	t.trackNativePosition(n)
	if t.onNativeExpr != nil {
		t.onNativeExpr(n)
	}
	or, ok := firstKidNode(n)
	if !ok || or.Kind() != native.GalaKIND_orExpr {
		return nil, semanticErrorAtStart(srcNode{node: n}, "expression must contain orExpr")
	}
	return t.lowerOperatorsNative(or)
}

// nativeShape tells the onNativeShape hook, when set, that the native walk
// lowered n, an expression of shape (an operator, a name, a literal, ...).
// It reports nothing for no node.
func (t *galaASTTransformer) nativeShape(n native.GalaNodeRef, shape string) {
	if t.onNativeShape != nil && n.Ok() {
		t.onNativeShape(int(n.Start().Line), shape)
	}
}

// operandKind is the kind of the operands of a binary-operator level, and
// the names its diagnostic gives the two; false when level is no such level.
func operandKind(level native.GalaKind) (native.GalaKind, string, string, bool) {
	switch level {
	case native.GalaKIND_orExpr:
		return native.GalaKIND_andExpr, "orExpr", "andExpr", true
	case native.GalaKIND_andExpr:
		return native.GalaKIND_equalityExpr, "andExpr", "equalityExpr", true
	case native.GalaKIND_equalityExpr:
		return native.GalaKIND_relationalExpr, "equalityExpr", "relationalExpr", true
	case native.GalaKIND_relationalExpr:
		return native.GalaKIND_additiveExpr, "relationalExpr", "additiveExpr", true
	case native.GalaKIND_additiveExpr:
		return native.GalaKIND_multiplicativeExpr, "additiveExpr", "multiplicativeExpr", true
	case native.GalaKIND_multiplicativeExpr:
		return native.GalaKIND_unaryExpr, "multiplicativeExpr", "unaryExpr", true
	}
	return 0, "", "", false
}

// lowerOperatorsNative lowers n, a level of the binary-operator chain (an
// orExpr down to a multiplicativeExpr) or a unaryExpr: its operands, left
// to right, each joined to the ones before it by the operator written
// between them.
func (t *galaASTTransformer) lowerOperatorsNative(n native.GalaNodeRef) (ast.Expr, error) {
	level := n.Kind()
	if level == native.GalaKIND_unaryExpr {
		return t.lowerUnaryNative(native.UnaryExprNode{GalaNodeRef: n})
	}
	kind, name, operandName, ok := operandKind(level)
	if !ok {
		return nil, semanticErrorAtStart(srcNode{node: n}, fmt.Sprintf("internal error: node of kind %d is no operator level", level))
	}
	var (
		result      ast.Expr
		prev, first native.GalaNodeRef
		op          string
	)
	equality := level == native.GalaKIND_equalityExpr && n.ChildCount() > 1
	for i := range n.ChildCount() {
		c := n.Child(i)
		if c.IsToken() {
			op = c.Terminal().GetText()
			continue
		}
		operand := c.Node()
		if operand.Kind() != kind {
			return nil, semanticErrorAtStart(srcNode{node: operand}, fmt.Sprintf("internal error: %s has an operand of kind %d, not %s", name, operand.Kind(), operandName))
		}
		var right ast.Expr
		var err error
		if equality {
			right, err = t.lowerEqualityOperand(n, i, result)
		} else {
			right, err = t.lowerOperatorsNative(operand)
		}
		if err != nil {
			return nil, err
		}
		if !prev.Ok() {
			result, prev, first = right, operand, operand
			continue
		}
		t.nativeShape(n, "operator")
		tok := t.getBinaryToken(op)
		if result, err = t.binaryOperation(op, tok, srcNode{node: n}, result, right); err != nil {
			return nil, err
		}
		// The left operand is the chain so far, from first to prev.
		if err = t.checkConstOperand(tok, srcNode{node: first}, srcNode{node: prev}, srcNode{node: operand}, result); err != nil {
			return nil, err
		}
		if level == native.GalaKIND_equalityExpr {
			if result, err = t.lowerEquality(srcNode{node: prev}, srcNode{node: operand}, result); err != nil {
				return nil, err
			}
		}
		prev = operand
	}
	if !prev.Ok() {
		return nil, semanticErrorAtStart(srcNode{node: n}, fmt.Sprintf("%s must have at least one %s", name, operandName))
	}
	return result, nil
}

// lowerEqualityOperand lowers the operand at child i of n, a chain of `==`
// and `!=`. One whose type argument only its context gives (`None()`,
// `Left("x")`, `EmptyList()`) fails on its own (isUninferredTypeArgError),
// and is lowered again against the type of the operand it is compared with:
// left, the operands before it, or, for the first one, the next. As between
// the branches of a match (lowerBranches), only an operand that has no type
// of its own takes the other's.
func (t *galaASTTransformer) lowerEqualityOperand(n native.GalaNodeRef, i int, left ast.Expr) (ast.Expr, error) {
	operand := n.Child(i).Node()
	e := exprSrc{node: operand}
	// Most operands have a type of their own on sight: an operator's value,
	// a literal, or a name that is no sealed variant's.
	name, _, _, single := e.soleToken()
	if single && !t.variantNames[name] || !e.solePostfix().ok() {
		return t.lowerOperatorsNative(operand)
	}
	restore := t.captureScopedState()
	expr, err := t.lowerOperatorsNative(operand)
	if err == nil || !isUninferredTypeArgError(err) {
		return expr, err
	}
	restore()
	var typ transpiler.Type
	if left != nil {
		typ = t.operandValueType(left)
	} else {
		typ = t.trialOperandType(n.Child(i + 2).Node())
	}
	if transpiler.IsUnusable(typ) || !t.isSettledType(typ) {
		return nil, err
	}
	expr, againstErr := t.lowerOperandAgainst(e, typ)
	if againstErr != nil && isUninferredTypeArgError(againstErr) {
		return nil, err
	}
	return expr, againstErr
}

// lowerOperandAgainst lowers e, an operand of a comparison, against typ, as
// lowerAgainst does an expression.
func (t *galaASTTransformer) lowerOperandAgainst(e exprSrc, typ transpiler.Type) (ast.Expr, error) {
	s := typedSlot(typ)
	if f := t.classifyExpr(e); f.grouped.ok() || f.ifExpr.ok() || f.match.ok() {
		return t.lowerAgainst(e, s, true)
	}
	defer t.pushSlotHint(e, s)()
	return t.lowerOperatorsNative(e.node)
}

// operandValueType is the type of expr, a lowered operand, read through its
// Immutable wrapper.
func (t *galaASTTransformer) operandValueType(expr ast.Expr) transpiler.Type {
	return t.probeExprType(t.unwrapImmutable(expr))
}

// trialOperandType is the type of the operand n, lowered as a trial (see
// trial), or nil when it does not lower.
func (t *galaASTTransformer) trialOperandType(n native.GalaNodeRef) transpiler.Type {
	var typ transpiler.Type
	t.trial(func() {
		if expr, err := t.lowerOperatorsNative(n); err == nil {
			typ = t.operandValueType(expr)
		}
	})
	return typ
}

// lowerUnaryNative lowers the unary expression u.
func (t *galaASTTransformer) lowerUnaryNative(u native.UnaryExprNode) (ast.Expr, error) {
	if op := u.UnaryOp(); op.Ok() {
		t.nativeShape(u.GalaNodeRef, "unary")
		inner := u.UnaryExpr()
		expr, err := t.lowerUnaryNative(inner)
		if err != nil {
			return nil, err
		}
		return t.unaryOperation(galaparser.NativeText(op.GalaNodeRef), srcNode{node: u.GalaNodeRef}, srcNode{node: inner.GalaNodeRef}, expr)
	}
	if p := u.PostfixExpr(); p.Ok() {
		return t.lowerPostfixNative(p)
	}
	return nil, semanticErrorAtStart(srcNode{node: u.GalaNodeRef}, "unaryExpr must have unaryOp or postfixExpr")
}

// lowerPostfixNative lowers the postfix expression p (see postfix_source.go).
func (t *galaASTTransformer) lowerPostfixNative(p native.PostfixExprNode) (ast.Expr, error) {
	prim, ok := firstKidNode(p.GalaNodeRef)
	if !ok || prim.Kind() != native.GalaKIND_primaryExpr {
		return nil, semanticErrorAtStart(srcNode{node: p.GalaNodeRef}, "postfixExpr must have primaryExpr")
	}
	var expr ast.Expr
	var err error
	if p.ChildCount() == 1 {
		expr, err = t.lowerPrimaryExprNative(prim)
	} else {
		expr, err = t.lowerSuffixedNative(p)
	}
	if err != nil {
		return nil, err
	}
	return t.bareVariantValue(expr, srcNode{node: p.GalaNodeRef}, "", true)
}

// bareVariantValue is expr, a postfix expression written at at and read as a
// value, unless it names a zero-field sealed variant, bare, qualified or with
// type arguments (`Empty`, `shapes.Empty`, `Vacant[int]`): that is the
// variant's value, the call of it with no arguments (`Empty()`), as the
// parentheses are optional on such a variant in its declaration and in a
// pattern. Where only a type can stand (a type argument, an extractor) the
// name is the type. A call's callee never comes here: lowerSuffixedNative
// lowers it as part of the call. member is the member read from expr ("" when
// none): one the variant's own type declares (`Empty.Unapply`) is read from
// the type. Only a value standing alone (slotted) takes its type arguments
// from the slot it fills; a receiver or a match subject fills none.
func (t *galaASTTransformer) bareVariantValue(expr ast.Expr, at srcNode, member string, slotted bool) (ast.Expr, error) {
	typeName, typeMeta, apply := t.zeroFieldVariantNamed(expr)
	if typeMeta == nil {
		return expr, t.bareConstructorError(expr, at, member)
	}
	if typeMeta.Methods[member] != nil {
		return expr, nil
	}
	if !slotted {
		// An empty hint over the stack: the slot below is another value's.
		release := t.expectedArgTypes.push(nil)
		defer release()
	}
	line, col := at.start()
	// A sealed case's Apply has no type parameters of its own, so it is not
	// left to the generic method call path (call nil).
	call, _, err := t.lowerZeroArgApply(expr, typeName, typeMeta, apply, line, col)
	if call == nil && err == nil {
		return expr, nil
	}
	return call, err
}

// zeroFieldVariantNamed is the type name, metadata and Apply of the zero-field
// sealed variant expr names, bare, package-qualified or with type arguments,
// where a value can stand; nil metadata when it names none.
func (t *galaASTTransformer) zeroFieldVariantNamed(expr ast.Expr) (string, *transpiler.TypeMetadata, *transpiler.MethodMetadata) {
	typeName, typeMeta, _ := t.typeReadAsValue(expr, t.variantNames)
	if typeMeta == nil {
		return "", nil, nil
	}
	apply := typeMeta.Methods["Apply"]
	if apply == nil || len(apply.ParamTypes) > 0 || t.sealedVariantOf(typeName).parent == nil {
		return "", nil, nil
	}
	return typeName, typeMeta, apply
}

// typeReadAsValue is the name and metadata of the GALA type expr names, bare,
// package-qualified or with type arguments, where a value can stand, when its
// bare name is one of names (a pre-filter); nil metadata otherwise. written
// is the name as the file reaches it (`Circle`, `shapes.Circle`, `Some`).
func (t *galaASTTransformer) typeReadAsValue(expr ast.Expr, names map[string]bool) (typeName string, typeMeta *transpiler.TypeMetadata, written string) {
	base, _ := splitCallFunTypeArgs(expr)
	// Nearly every name is no type's: one map lookup settles it.
	var name, qualifier string
	switch e := base.(type) {
	case *ast.Ident:
		name = e.Name
	case *ast.SelectorExpr:
		// A binding named like an import is the binding.
		pkg, ok := e.X.(*ast.Ident)
		if !ok || t.shadowingScope(pkg.Name) != nil {
			return "", nil, ""
		}
		name, qualifier = e.Sel.Name, pkg.Name
	}
	if !names[name] || t.typeNameDepth > 0 || !t.isTypeBaseExpr(expr) || t.namesOwnFunction(base) {
		return "", nil, ""
	}
	typeName = t.getBaseTypeName(base)
	return typeName, t.getTypeMeta(typeName), t.callSiteQualifier(qualifier) + name
}

// bareConstructorError is GALA-E0144 when expr, a postfix expression written
// at at and read as a value (member, as for bareVariantValue, is a member read
// from it), names a type whose Apply takes arguments, bare, qualified or with
// type arguments: a sealed case with fields (`Circle`), `Some`, a companion
// such as `Try`. Such a name only constructs a value when it is called; read
// as a value it is a type, which Go rejects ("is not an expression"). A member
// the type itself declares, in GALA or in a hand-written .go file of its
// package (`Circle.Unapply`, `Circle.Area`), is read from the type.
func (t *galaASTTransformer) bareConstructorError(expr ast.Expr, at srcNode, member string) error {
	typeName, typeMeta, name := t.typeReadAsValue(expr, t.constructorNames)
	if typeMeta == nil || typeMeta.Methods[member] != nil || t.goMethodsOnGalaType(typeMeta)[member] != nil {
		return nil
	}
	apply := t.constructorApply(typeName, typeMeta)
	if apply == nil {
		return nil
	}
	params := exampleArgNames(apply.ParamNames, len(apply.ParamTypes))
	list := strings.Join(params, ", ")
	args := list
	if apply.Variadic {
		args += "..." // the lambda's last parameter is the variadic one's slice
	}
	r := at.rng()
	return spanErrorAt(galaerr.CodeBareConstructorValue, r, r,
		fmt.Sprintf("`%s` constructs a value only when it is called; read as a value it names a type", name),
		fmt.Sprintf("call it with its arguments (`%s(%s)`), or pass a lambda that calls it (`(%s) => %s(%s)`)", name, list, list, name, args))
}

// constructorTypeIndex reports whether err, from lowering e, an index, is the
// GALA-E0144 of e itself: e is spelled as a type, a name, qualified or not,
// with type arguments or not (`Try[int]`), and the error is at its start. Not
// of a value nested in it (`m[f(Circle)]`), nor of a member read from it or a
// match on it (`F[Circle.String()]`).
func (t *galaASTTransformer) constructorTypeIndex(e exprSrc, err error) bool {
	var se *galaerr.SemanticError
	if !errors.As(err, &se) || se.Code != galaerr.CodeBareConstructorValue {
		return false
	}
	p := e.solePostfix()
	if !p.ok() || p.hasCases() || p.primaryIdent() == "" {
		return false
	}
	suffixes := p.suffixes()
	if n := len(suffixes); n > 0 && suffixes[n-1].opener() == "[" {
		suffixes = suffixes[:n-1]
	}
	qualifier := p.primaryIdent()
	if len(suffixes) > 1 || len(suffixes) == 1 && (suffixes[0].opener() != "." || !t.isImportIdent(ast.NewIdent(qualifier)) && qualifier != registry.StdPackageName) {
		return false
	}
	line, col := e.at().start()
	return se.Line == line && se.Column == col
}

// mayBeUnresolvedGeneric reports whether base, an indexed expression, may be
// a generic function or type GALA has no signature of: a member of an
// imported package, or a name no binding, GALA function or GALA type has (a
// function of a dot-imported Go package or of the package's own .go files).
// Its indices may then be type arguments.
func (t *galaASTTransformer) mayBeUnresolvedGeneric(base ast.Expr) bool {
	switch b := base.(type) {
	case *ast.SelectorExpr:
		return t.isImportIdent(b.X)
	case *ast.Ident:
		return t.bindingScope(b.Name) == nil && t.getFunction(b.Name) == nil && t.getTypeMeta(b.Name) == nil
	}
	return false
}

// constructorApply is the Apply of typeMeta, the metadata of the type
// typeName, when it takes arguments and builds a value of the type or of its
// sealed parent (a case with fields, `Some`, `Try`), not when it looks one up
// (`HashMap`'s); nil otherwise.
func (t *galaASTTransformer) constructorApply(typeName string, typeMeta *transpiler.TypeMetadata) *transpiler.MethodMetadata {
	apply := typeMeta.Methods["Apply"]
	if apply == nil || len(apply.ParamTypes) == 0 || apply.ReturnType == nil {
		return nil
	}
	ret := stripPackagePrefix(apply.ReturnType.BaseName())
	if ret == stripPackagePrefix(typeName) {
		return apply
	}
	if parent := t.sealedVariantOf(typeName).parent; parent != nil && stripPackagePrefix(parent.Name) == ret {
		return apply
	}
	return nil
}

// exampleArgNames names n example arguments after paramNames, initial
// lowercased (`r` for `R`), else a, b, ...: each one distinct, and none a Go
// or GALA keyword, so the hint's lambda parses.
func exampleArgNames(paramNames []string, n int) []string {
	usable := func(p string, taken []string) bool {
		return p != "" && p != "_" && !token.IsKeyword(p) && !isGalaOnlyKeyword(p) && types.Universe.Lookup(p) == nil && !slices.Contains(taken, p)
	}
	names := make([]string, 0, n)
	for i := range n {
		if i < len(paramNames) {
			if p := lowerInitial(paramNames[i]); usable(p, names) {
				names = append(names, p)
				continue
			}
		}
		name := fmt.Sprintf("a%d", i) // with every letter taken
		for c := 'a'; c <= 'z'; c++ {
			if usable(string(c), names) {
				name = string(c)
				break
			}
		}
		names = append(names, name)
	}
	return names
}

// isGalaOnlyKeyword reports whether p is a GALA keyword or literal Go does
// not reserve, which no example argument may be named.
func isGalaOnlyKeyword(p string) bool {
	switch p {
	case "val", "match", "case", "sealed", "inout", "bind", "also", "use", "opaque",
		"struct", "embed", "primary", "true", "false", "nil":
		return true
	}
	return false
}

// lowerPrimaryExprNative lowers n, a primaryExpr node.
func (t *galaASTTransformer) lowerPrimaryExprNative(n native.GalaNodeRef) (ast.Expr, error) {
	if kid, ok := firstKidNode(n); ok {
		switch kid.Kind() {
		case native.GalaKIND_primary:
			return t.lowerPrimaryNative(native.PrimaryNode{GalaNodeRef: kid})
		case native.GalaKIND_lambdaExpression:
			// The context-free form: no expected type.
			l := lambdaSrc{node: native.LambdaExpressionNode{GalaNodeRef: kid}}
			lit, checks, err := t.lowerLambda(l, nil, nil, false, true, false, false, nil)
			if err != nil {
				return nil, err
			}
			return t.finishLambda(lit, checks, nil, l.at(), l.expression(), nil)
		case native.GalaKIND_ifExpression:
			return t.lowerIfExpression(ifExprSrc{node: kid}, slot{})
		case native.GalaKIND_partialFunctionLiteral:
			return t.transformPartialFunctionLiteral(partialSrc{node: kid}, slot{})
		}
	}
	return nil, semanticErrorAtStart(srcNode{node: n}, "primaryExpr must have primary, lambda, if expression, or partial function")
}

// lowerPrimaryNative lowers the primary p.
func (t *galaASTTransformer) lowerPrimaryNative(p native.PrimaryNode) (ast.Expr, error) {
	at := srcNode{node: p.GalaNodeRef}
	var list native.GalaNodeRef
	if kid, ok := firstKidNode(p.GalaNodeRef); ok {
		switch kid.Kind() {
		case native.GalaKIND_identifier:
			t.nativeShape(kid, "name")
			return t.lowerIdentifier(galaparser.NativeText(kid), at)
		case native.GalaKIND_literal:
			t.nativeShape(kid, "literal")
			return t.lowerLiteral(nativeLiteral(native.LiteralNode{GalaNodeRef: kid}))
		case native.GalaKIND_compositeLiteral:
			return t.transformCompositeLiteral(compositeSrc{node: kid})
		case native.GalaKIND_signature:
			return t.lowerFuncTypeArgument(native.SignatureNode{GalaNodeRef: kid}, at)
		case native.GalaKIND_tupleExpressionList:
			list = kid
		}
	}
	t.nativeShape(p.GalaNodeRef, "parens")
	// Most parentheses hold one expression or two: no allocation for them.
	var buf [2]exprSrc
	elems := buf[:0]
	for e := range galaparser.NativeKids(list, native.GalaKIND_expression) {
		elems = append(elems, nativeExpr(e))
	}
	return t.lowerParenthesized(elems, at)
}

// litKind is what a literal is.
type litKind uint8

const (
	litNone litKind = iota
	litInt
	litFloat
	litString
	litChar
	litRawString
	litInterpolated
	litFormat
	litWord // true, false or nil
)

// litTok is a literal's token: its text and where it starts.
type litTok struct {
	text      string
	line, col int
}

// literalSrc is a literal, as its lowering reads it.
type literalSrc struct {
	kind litKind
	tok  litTok
}

// nativeLiteral reads the literal l: its one token, or the word true, false
// or nil.
func nativeLiteral(l native.LiteralNode) literalSrc {
	if l.ChildCount() == 1 {
		if c := l.Child(0); c.IsToken() {
			term := c.Terminal()
			tok := term.Token()
			lt := litTok{text: term.GetText(), line: int(tok.Line), col: int(tok.Column)}
			switch tok.Type {
			case native.GalaINT_LIT:
				return literalSrc{kind: litInt, tok: lt}
			case native.GalaFLOAT_LIT:
				return literalSrc{kind: litFloat, tok: lt}
			case native.GalaSTRING:
				return literalSrc{kind: litString, tok: lt}
			case native.GalaCHAR_LIT:
				return literalSrc{kind: litChar, tok: lt}
			case native.GalaRAW_STRING:
				return literalSrc{kind: litRawString, tok: lt}
			case native.GalaINTERPOLATED_STRING:
				return literalSrc{kind: litInterpolated, tok: lt}
			case native.GalaFORMAT_STRING:
				return literalSrc{kind: litFormat, tok: lt}
			}
			return wordLiteral(lt.text)
		}
	}
	return literalSrc{}
}

// wordLiteral is the literal `true`, `false` or `nil` written as text; no
// literal for any other text. Its lowering reads only the text.
func wordLiteral(text string) literalSrc {
	switch text {
	case "true", "false", "nil":
		return literalSrc{kind: litWord, tok: litTok{text: text}}
	}
	return literalSrc{}
}

// ifExprSrc is an if-expression node.
type ifExprSrc struct {
	node native.GalaNodeRef
}

// at is where e is written.
func (e ifExprSrc) at() srcNode { return srcNode{node: e.node} }

// cond is e's condition.
func (e ifExprSrc) cond() exprSrc {
	return nativeExpr(native.IfExpressionNode{GalaNodeRef: e.node}.Expression().GalaNodeRef)
}

// branches is e's then and else branches.
func (e ifExprSrc) branches() [2]ifBranchSrc {
	var out [2]ifBranchSrc
	i := 0
	for b := range galaparser.NativeKids(e.node, native.GalaKIND_ifExprBranch) {
		if i == len(out) {
			break
		}
		out[i] = ifBranchSrc{node: b}
		i++
	}
	return out
}

// branchesEscape reports whether a branch of branches escapes its construct (escapesAt).
func (t *galaASTTransformer) branchesEscape(branches [2]ifBranchSrc) bool {
	for _, b := range branches {
		if b.node.Ok() && t.escapesAt(b.at()) {
			return true
		}
	}
	return false
}

// ifBranchSrc is a branch of an if-expression: an expression or a block.
type ifBranchSrc struct {
	node native.GalaNodeRef
}

// ok reports whether b is a branch, not the zero ifBranchSrc.
func (b ifBranchSrc) ok() bool { return b.node.Ok() }

// block is b's block, and the zero blockSrc when b is an expression.
func (b ifBranchSrc) block() blockSrc {
	if blk := (native.IfExprBranchNode{GalaNodeRef: b.node}).Block(); blk.Ok() {
		return blockSrc{node: blk.GalaNodeRef}
	}
	return blockSrc{}
}

// at is where b is written.
func (b ifBranchSrc) at() srcNode { return srcNode{node: b.node} }

// expr is b's expression, and the zero exprSrc when b is a block.
func (b ifBranchSrc) expr() exprSrc {
	if e := (native.IfExprBranchNode{GalaNodeRef: b.node}).Expression(); e.Ok() {
		return nativeExpr(e.GalaNodeRef)
	}
	return exprSrc{}
}

// lowerIfExprBranch lowers b, an if-expression branch, an expression or a
// block, against s, the if-expression's slot (see lowerAgainst). A block's
// value is its trailing expression, or its trailing if/else chain; its other
// statements run first. A branch that already terminates (it ends in an
// explicit `return`) gets no synthesized `return <expr>`: that would be dead
// code returning a placeholder (see loweredIfBranch.needsValueReturn).
func (t *galaASTTransformer) lowerIfExprBranch(b ifBranchSrc, s slot) (loweredIfBranch, error) {
	if e := b.expr(); e.ok() {
		return t.lowerIfExprBranchValue(e, s)
	}
	return t.lowerIfExprBranchBlock(b.block(), s)
}
