package transformer

import (
	"cmp"
	"go/ast"
	"go/token"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
)

// Argument order
//
// A call evaluates its receiver, then its explicit arguments in the order
// they are written, then the defaults of the parameters it leaves out, in
// parameter order. The lowered Go passes the arguments in parameter order,
// which differs from the written order when named arguments are written out
// of order, and a default that reads an earlier parameter needs that
// parameter's value.
//
// Each call keeps a frame while it is lowered (applyCallSuffix): every
// argument lowered for it (lowerArg), every default filled in, and the
// temporaries the defaults read. sequenceCall then compares the order in
// which the finished Go evaluates them with the order GALA requires. When
// the two disagree about a value that makes a call, the literal's keyed
// elements are put in the required order, or, for any other shape, the values
// are evaluated into temporaries, in the required order, inside a function
// literal called at once that then makes the call. A call whose arguments are
// already in order is left exactly as it was lowered.

// callFrame is what sequenceCall needs to know about one call being lowered.
type callFrame struct {
	args     []frameArg  // the arguments lowered for the call, where they are written
	defaults []ast.Expr  // the defaults filled in, in parameter order
	temps    []frameTemp // values a default reads, bound to temporaries
}

// frameArg is an argument lowered to expr from source at line:col.
type frameArg struct {
	line, col int
	expr      ast.Expr
}

// frameTemp is the temporary name that holds expr, of type typ.
type frameTemp struct {
	expr ast.Expr
	name string
	typ  transpiler.Type
}

// topCallFrame is the frame of the innermost call being lowered, nil when
// none is.
func (t *galaASTTransformer) topCallFrame() *callFrame {
	if len(t.callFrames) == 0 {
		return nil
	}
	return t.callFrames[len(t.callFrames)-1]
}

// recordCallArg records expr, an argument lowered from v, on the innermost
// call's frame.
func (t *galaASTTransformer) recordCallArg(v argValue, expr ast.Expr) {
	frame := t.topCallFrame()
	if frame == nil || expr == nil || !v.at().ok() {
		return
	}
	line, col := v.at().start()
	frame.args = append(frame.args, frameArg{line: line, col: col, expr: expr})
}

// withoutCallFrame runs lower with no call frame on top. A construction no call
// wrote (a literal's omitted fields, a type's default value) fills in field
// defaults, which read no other field (GALA-E0098) and so need no sequencing;
// with no frame they are not recorded at all, nor taken for the defaults of
// the call being lowered around it.
func withoutCallFrame[T any](t *galaASTTransformer, lower func() (T, error)) (T, error) {
	t.callFrames = append(t.callFrames, nil)
	defer func() { t.callFrames = t.callFrames[:len(t.callFrames)-1] }()
	return lower()
}

// recordCallDefault records expr, a default the innermost call takes.
func (t *galaASTTransformer) recordCallDefault(expr ast.Expr) {
	if frame := t.topCallFrame(); frame != nil && expr != nil {
		frame.defaults = append(frame.defaults, expr)
	}
}

// boundArgValue is what a default reads for the earlier parameter, of type
// typ (nil when unknown), whose argument is arg: arg itself when reading it
// again is the same as reading it once (it is inert), or else a temporary the
// innermost call evaluates arg into. An inert untyped constant is read at the
// parameter's type, as a value (atParamType). An untyped constant expression with
// shifts by values (`1 << n`) takes its type where it is passed, which a
// temporary would not give it: it is read again over its shift counts' bound
// values, converted to typ when the parameter is declared with a predeclared
// numeric type, so that it has the parameter's value wherever the default
// uses it. Another type (a named one the use site may not be able to spell,
// or a type parameter, whose type Go infers) leaves the read as it is, typed
// where the default uses it.
func (t *galaASTTransformer) boundArgValue(arg ast.Expr, typ transpiler.Type) ast.Expr {
	if t.inert(arg) {
		// An untyped constant read again is the parameter's value only at
		// the parameter's type (`uint8(1 << n)` is 0 for n = 8), and only
		// as a value, not a constant Go would fold: `int(-u)` for a uint8
		// u passed 1 is 255, not the constant -1.
		if t.isConstantArg(arg) {
			return t.atParamType(arg, typ, true)
		}
		return arg
	}
	frame := t.topCallFrame()
	if frame == nil {
		return arg
	}
	// A shift count is never itself such an expression, so boundArgValue
	// gives it the inert check and a temporary.
	if read, ok := t.withShiftCountsMapped(arg, func(c ast.Expr) ast.Expr { return t.boundArgValue(c, nil) }); ok {
		return t.atParamType(read, typ, false)
	}
	tmp := t.frameTempOf(frame, arg)
	read := ast.NewIdent(tmp.name)
	if !transpiler.ContainsUnusable(tmp.typ) {
		t.exprTypeCache[read] = tmp.typ
	}
	return read
}

// frameTempOf is the temporary frame evaluates arg into, made on first use and
// typed as arg is. The type only types the temporary's reads for GALA (the Go
// temporary takes arg's own), so a type GALA cannot infer is probed for, not
// counted as an inference failure.
func (t *galaASTTransformer) frameTempOf(frame *callFrame, arg ast.Expr) frameTemp {
	for _, tmp := range frame.temps {
		if tmp.expr == arg {
			return tmp
		}
	}
	tmp := frameTemp{expr: arg, name: t.nextTempVar(), typ: t.probeExprType(arg)}
	frame.temps = append(frame.temps, tmp)
	return tmp
}

// atParamType is read, a constant expression a default reads for a parameter
// of type typ, at typ when the parameter is declared with a predeclared
// numeric type the use site does not shadow: there it has the parameter's
// value wherever the default uses it (`float64(u / 2)` reads `int64`
// division, not `float64(7.0 / 2)`). A constant read (constant set) is the
// value of a function literal called at once, `func() T { return c }()`,
// not a typed constant: Go folds a constant expression and rejects overflow
// (`-uint8(1)`) the parameter's value wraps; it makes no call that matters
// to evaluation order (operandConstRead). Another type (a named one the use site may not be
// able to spell, or a type parameter, whose type Go infers) leaves read as
// it is.
func (t *galaASTTransformer) atParamType(read ast.Expr, typ transpiler.Type, constant bool) ast.Expr {
	basic, ok := typ.(transpiler.BasicType)
	if !ok || !isConstantNumericType(basic.Name) || t.namesSomethingElse(basic.Name) {
		return read
	}
	if constant {
		return t.constantRead(read, basic.Name)
	}
	return &ast.CallExpr{Fun: ast.NewIdent(basic.Name), Args: []ast.Expr{read}}
}

// constantRead is the constant c as a value of the predeclared type typ that is
// no constant to Go: `func() typ { return c }()` (operandConstRead).
func (t *galaASTTransformer) constantRead(c ast.Expr, typ string) ast.Expr {
	call := &ast.CallExpr{Fun: thunkLit(&ast.BlockStmt{List: []ast.Stmt{&ast.ReturnStmt{Results: []ast.Expr{c}}}}, ast.NewIdent(typ))}
	t.markOperand(call, operandConstRead)
	return call
}

// isConstantArg reports whether arg, a lowered argument, is a Go constant
// expression: an untyped constant (isUntypedConstArg, a shift by a value
// included, whose type its use gives), or one built from constants with
// operators and conversions to predeclared numeric types (`uint8(1)`,
// `byte(200) + 50`), which Go folds wherever it is read.
func (t *galaASTTransformer) isConstantArg(arg ast.Expr) bool {
	if t.isUntypedConstArg(arg) {
		return true
	}
	switch e := arg.(type) {
	case *ast.ParenExpr:
		return t.isConstantArg(e.X)
	case *ast.UnaryExpr:
		return e.Op != token.AND && e.Op != token.ARROW && t.isConstantArg(e.X)
	case *ast.BinaryExpr:
		return t.isConstantArg(e.X) && t.isConstantArg(e.Y)
	case *ast.CallExpr:
		fun, ok := e.Fun.(*ast.Ident)
		return ok && len(e.Args) == 1 && isConstantNumericType(fun.Name) && !t.namesSomethingElse(fun.Name) && t.isConstantArg(e.Args[0])
	}
	return false
}

// namesSomethingElse reports whether name, a predeclared type the generated
// read spells, is bound to something else where the default is
// read: a local of the use site, or a binding or type of this package.
func (t *galaASTTransformer) namesSomethingElse(name string) bool {
	return shadowedAt(t.currentScope, name) || t.isTopLevelBinding(name) || t.packageDeclaresType(name)
}

// isConstantNumericType reports whether name is a predeclared type an untyped
// numeric constant converts to: an integer, floating-point or complex one.
func isConstantNumericType(name string) bool {
	return isNumericPrimitive(name) || name == "complex64" || name == "complex128"
}

// changeableInScope reports whether name is bound to a variable a call could
// change: a `var`, local or package-level.
func (t *galaASTTransformer) changeableInScope(name string) bool {
	return t.isMutableVar(name) || (t.isTopLevelBinding(name) && t.isVar(name))
}

// callOperand is one value of a call, in the order GALA evaluates it.
type callOperand struct {
	expr   ast.Expr
	pinned bool   // a receiver its method may take the address of: it stays where it is unless it makes a call
	temp   string // the temporary a default reads it through; "" when none
}

// sequenceCall puts the values of the call lowered to expr, whose callee was
// lowered to fun, in GALA's order (see above).
func (t *galaASTTransformer) sequenceCall(expr, fun ast.Expr, frame *callFrame, line, col int) (ast.Expr, error) {
	if len(frame.temps) == 0 && (len(frame.args)+len(frame.defaults) < 2 || passedAsWritten(expr, frame)) {
		return expr, nil
	}
	var ops []callOperand
	if call, ok := expr.(*ast.CallExpr); ok && t.genericMethodCalls[call] != nil && len(call.Args) > 0 {
		// A method with type parameters of its own is a function whose
		// first argument is the receiver as the method takes it (`*p` for
		// a value receiver through a pointer): read first, as a value.
		ops = append(ops, callOperand{expr: call.Args[0]})
	} else if sel, ok := fun.(*ast.SelectorExpr); ok {
		// A receiver is copied ahead of the arguments only where the method
		// does not need the variable itself (a pointer receiver).
		ops = append(ops, callOperand{expr: sel.X, pinned: !t.copyableReceiver(t.getExprTypeName(sel.X), sel.Sel.Name)})
	}
	args := slices.Clone(frame.args)
	slices.SortStableFunc(args, func(a, b frameArg) int {
		return cmp.Or(cmp.Compare(a.line, b.line), cmp.Compare(a.col, b.col))
	})
	// An untyped constant expression with shifts by values (`1 << n`) takes
	// its type where it is used, which a temporary would not give it: it
	// stays in place, and its shift counts, which have types of their own and
	// are all it evaluates, are its operands.
	addOperand := func(e ast.Expr) {
		if counts := t.untypedShiftCounts(e); counts != nil {
			for _, c := range counts {
				ops = append(ops, callOperand{expr: c})
			}
			return
		}
		ops = append(ops, callOperand{expr: e})
	}
	for _, a := range args {
		addOperand(a.expr)
	}
	for _, d := range frame.defaults {
		addOperand(d)
	}
	for _, tmp := range frame.temps {
		for i := range ops {
			if ops[i].expr == tmp.expr {
				ops[i].temp = tmp.name
			}
		}
	}

	at := evalPositions(expr, ops)
	var placed []int // indexes into ops of the operands expr evaluates, in GALA order
	for i := range ops {
		if _, ok := at[ops[i].expr]; ok {
			placed = append(placed, i)
		}
	}
	if len(frame.temps) == 0 && !t.outOfOrder(ops, placed, at) {
		return expr, nil
	}
	if lit, ok := expr.(*ast.CompositeLit); ok && len(frame.temps) == 0 {
		t.orderKeyedElements(lit, ops, placed)
		return lit, nil
	}
	return t.evaluateInOrder(expr, ops, at, frame.temps, line, col)
}

// passedAsWritten reports whether expr is a plain call whose arguments are the
// frame's, in the order they are written and with no default: the common
// positional call, already in GALA's order.
func passedAsWritten(expr ast.Expr, frame *callFrame) bool {
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(frame.defaults) != 0 || len(call.Args) != len(frame.args) {
		return false
	}
	for i, a := range frame.args {
		if call.Args[i] != a.expr || (i > 0 && cmp.Or(cmp.Compare(a.line, frame.args[i-1].line), cmp.Compare(a.col, frame.args[i-1].col)) < 0) {
			return false
		}
	}
	return true
}

// outOfOrder reports whether expr evaluates two of the placed operands in the
// opposite order to GALA, at least one of them making a call the other could
// observe.
func (t *galaASTTransformer) outOfOrder(ops []callOperand, placed []int, at map[ast.Expr]int) bool {
	effectful := make([]bool, len(ops))
	inert := make([]bool, len(ops))
	for _, i := range placed {
		effectful[i] = t.makesEffectfulCall(ops[i].expr)
		inert[i] = !effectful[i] && t.inert(ops[i].expr)
	}
	for i, a := range placed {
		for _, b := range placed[i+1:] {
			if at[ops[a].expr] > at[ops[b].expr] && ((effectful[a] && !inert[b]) || (effectful[b] && !inert[a])) {
				return true
			}
		}
	}
	return false
}

// orderKeyedElements sorts the elements of lit, a struct literal, by the
// first operand each holds; an element holding none keeps its place ahead of
// them. Go evaluates a literal's elements in the order they are written, and
// the keys name the fields whatever the order.
func (t *galaASTTransformer) orderKeyedElements(lit *ast.CompositeLit, ops []callOperand, placed []int) {
	rank := func(elt ast.Expr) int {
		at := evalPositions(elt, ops)
		for _, i := range placed {
			if _, ok := at[ops[i].expr]; ok {
				return i
			}
		}
		return -1
	}
	slices.SortStableFunc(lit.Elts, func(a, b ast.Expr) int { return cmp.Compare(rank(a), rank(b)) })
}

// evaluateInOrder evaluates the operands of expr that are not inert into
// temporaries, in GALA order, inside a function literal that is called at
// once and returns expr with the temporaries in their place. A receiver stays
// where it is unless it makes a call: a pointer-receiver method must see the
// variable itself, not a copy.
func (t *galaASTTransformer) evaluateInOrder(expr ast.Expr, ops []callOperand, at map[ast.Expr]int, temps []frameTemp, line, col int) (ast.Expr, error) {
	unknown := func() error {
		return galaerr.NewSemanticErrorAt(line, col,
			"cannot evaluate the arguments of this call in the order they are written: the type of its result is unknown; write the arguments in parameter order, or bind them to vals first")
	}
	var results *ast.FieldList
	if lit, ok := expr.(*ast.CompositeLit); ok && lit.Type != nil {
		results = &ast.FieldList{List: []*ast.Field{{Type: lit.Type}}}
	} else if res := t.goResultsByRaw[asCall(expr)]; res != nil {
		// A Go call lifted to one GALA value (sequenceGoResults): the
		// literal returns the call's results as the call does.
		// A type parameter nothing binds here cannot be spelled.
		if results = t.goResultsOfValue(res.Type, res.count()); results == nil || t.mentionsUnboundTypeParam(res.Type) {
			return nil, unknown()
		}
	} else {
		typ := t.getExprTypeName(expr)
		switch {
		case transpiler.IsUnusable(typ):
			return nil, unknown()
		case !typ.IsVoid():
			results = t.resultFieldList([]transpiler.Type{typ})
		}
	}
	replace := map[ast.Expr]ast.Expr{}
	var stmts []ast.Stmt
	bind := func(name string, value ast.Expr) {
		stmts = append(stmts, &ast.AssignStmt{Lhs: []ast.Expr{ast.NewIdent(name)}, Tok: token.DEFINE, Rhs: []ast.Expr{value}})
		replace[value] = ast.NewIdent(name)
	}
	// The method value or func field of a call through a pointer p whose
	// target Go reads when it makes the call (operandPointerReceiver).
	var throughP, method ast.Expr
	if call, ok := expr.(*ast.CallExpr); ok {
		if sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && t.marked(sel.X, operandPointerReceiver) {
			throughP, method = sel.X, call.Fun
		}
	}
	for _, op := range ops {
		if _, placed := at[op.expr]; !placed {
			continue
		}
		switch {
		case op.temp != "":
			bind(op.temp, op.expr)
		case op.expr == throughP:
			// Read what the call reads through p here, ahead of the
			// operands after it, not only p.
			bind(t.nextTempVar(), method)
		case op.pinned && !t.makesEffectfulCall(op.expr), t.inert(op.expr):
		default:
			bind(t.nextTempVar(), op.expr)
		}
	}
	// A temporary a default reads whose argument is no operand of expr (it was
	// rewritten on the way) is still evaluated once, in its place.
	for _, tmp := range temps {
		if _, done := replace[tmp.expr]; !done {
			bind(tmp.name, tmp.expr)
		}
	}
	expr = replaceExprs(expr, replace)
	fn := &ast.FuncLit{Type: &ast.FuncType{Params: &ast.FieldList{}}, Body: &ast.BlockStmt{List: stmts}}
	if results == nil {
		fn.Body.List = append(fn.Body.List, &ast.ExprStmt{X: expr})
	} else {
		fn.Type.Results = results
		fn.Body.List = append(fn.Body.List, &ast.ReturnStmt{Results: []ast.Expr{expr}})
	}
	return &ast.CallExpr{Fun: fn}, nil
}

// untypedShiftCounts returns the shift counts of expr, in the order Go
// evaluates them, when expr is an untyped constant expression whose only
// parts that are not constant are the counts of its shifts (`1 << n`,
// `(1 << n) + 1`); nil otherwise. A count that is itself such an expression
// contributes its own counts.
func (t *galaASTTransformer) untypedShiftCounts(expr ast.Expr) []ast.Expr {
	if !t.isUntypedConstArg(expr) {
		return nil
	}
	var counts []ast.Expr
	var walk func(e ast.Expr)
	walk = func(e ast.Expr) {
		switch e := e.(type) {
		case *ast.ParenExpr:
			walk(e.X)
		case *ast.UnaryExpr:
			walk(e.X)
		case *ast.BinaryExpr:
			walk(e.X)
			if (e.Op == token.SHL || e.Op == token.SHR) && !t.isUntypedConstArg(e.Y) {
				counts = append(counts, e.Y)
			} else {
				walk(e.Y)
			}
		}
	}
	walk(expr)
	return counts
}

// withShiftCountsMapped returns a copy of e, when it is an untyped constant
// expression with shifts by values (see untypedShiftCounts), with each shift
// count c replaced by f(c), and true; false when e is none. e itself is left
// as it is: unlike replaceExprs, which rewrites in place, the copy can be
// read beside it.
func (t *galaASTTransformer) withShiftCountsMapped(e ast.Expr, f func(ast.Expr) ast.Expr) (ast.Expr, bool) {
	counts := t.untypedShiftCounts(e)
	if counts == nil {
		return nil, false
	}
	with := make(map[ast.Expr]ast.Expr, len(counts))
	for _, c := range counts {
		with[c] = f(c)
	}
	return t.copyUntypedReplacing(e, with), true
}

// copyUntypedReplacing copies expr, an untyped constant expression (see
// untypedShiftCounts), with every node that is a key of with replaced by its
// value; expr itself is left as it is. A rebuilt node keeps the operand marks
// of the one it copies.
func (t *galaASTTransformer) copyUntypedReplacing(expr ast.Expr, with map[ast.Expr]ast.Expr) ast.Expr {
	if r, ok := with[expr]; ok {
		return r
	}
	var rebuilt ast.Expr
	switch e := expr.(type) {
	case *ast.ParenExpr:
		rebuilt = &ast.ParenExpr{X: t.copyUntypedReplacing(e.X, with)}
	case *ast.UnaryExpr:
		rebuilt = &ast.UnaryExpr{Op: e.Op, X: t.copyUntypedReplacing(e.X, with)}
	case *ast.BinaryExpr:
		rebuilt = &ast.BinaryExpr{X: t.copyUntypedReplacing(e.X, with), Op: e.Op, Y: t.copyUntypedReplacing(e.Y, with)}
	default:
		return expr
	}
	t.copyMarks(expr, rebuilt)
	return rebuilt
}

// sequenceGoResults puts the values of res.raw, the raw Go call that wrapper
// (from liftGoResults) converts to one GALA value, in GALA's order, as
// sequenceCall does for any call. When they are evaluated into temporaries,
// the function literal holding them returns the call's results as they are,
// and stands for the raw call in wrapper and everywhere the raw call is read
// back (rawGoCall): a multi-name binding, Try(...), a discarded statement.
func (t *galaASTTransformer) sequenceGoResults(wrapper *ast.CallExpr, res *goResult, fun ast.Expr, frame *callFrame, line, col int) error {
	seq, err := t.sequenceCall(res.raw, fun, frame, line, col)
	if err != nil || seq == res.raw {
		return err
	}
	// A call sequenced into temporaries is the call of the literal holding
	// them (evaluateInOrder).
	wrapped, ok := seq.(*ast.CallExpr)
	if !ok {
		return galaerr.NewSemanticErrorAt(line, col, "cannot evaluate the arguments of this call in the order they are written; write the arguments in parameter order, or bind them to vals first")
	}
	wrapper.Args[0] = wrapped
	delete(t.goResultsByRaw, res.raw)
	res.raw = wrapped
	t.goResultsByRaw[wrapped] = res
	return nil
}

// replaceExprs returns expr with every node that is a key of with replaced by
// its value.
func replaceExprs(expr ast.Expr, with map[ast.Expr]ast.Expr) ast.Expr {
	if r, ok := with[expr]; ok {
		return r
	}
	holder := &ast.ParenExpr{X: expr}
	ast.Inspect(holder, func(n ast.Node) bool {
		if n == nil {
			return false
		}
		for _, slot := range evalSlots(n) {
			if r, ok := with[*slot]; ok {
				*slot = r
			}
		}
		return true
	})
	return holder.X
}

// evalSlots returns the expression slots of n.
func evalSlots(n ast.Node) []*ast.Expr {
	switch n := n.(type) {
	case *ast.KeyValueExpr:
		return []*ast.Expr{&n.Key, &n.Value}
	case *ast.CompositeLit:
		slots := make([]*ast.Expr, len(n.Elts))
		for i := range n.Elts {
			slots[i] = &n.Elts[i]
		}
		return slots
	case *ast.ReturnStmt:
		slots := make([]*ast.Expr, len(n.Results))
		for i := range n.Results {
			slots[i] = &n.Results[i]
		}
		return slots
	case *ast.ExprStmt:
		return []*ast.Expr{&n.X}
	case *ast.AssignStmt:
		slots := make([]*ast.Expr, len(n.Rhs))
		for i := range n.Rhs {
			slots[i] = &n.Rhs[i]
		}
		return slots
	}
	return referenceSlots(n)
}

// evalPositions numbers the operands of ops that expr evaluates when it is
// evaluated, in the order Go evaluates them: a function literal called at
// once runs after its arguments, one not called is not evaluated here, and
// nothing inside an operand counts on its own.
func evalPositions(expr ast.Expr, ops []callOperand) map[ast.Expr]int {
	want := make(map[ast.Expr]bool, len(ops))
	for _, op := range ops {
		want[op.expr] = true
	}
	at := map[ast.Expr]int{}
	var walk func(n ast.Node)
	walk = func(n ast.Node) {
		if e, ok := n.(ast.Expr); ok && want[e] {
			if _, seen := at[e]; !seen {
				at[e] = len(at)
			}
			return
		}
		switch n := n.(type) {
		case nil:
			return
		case *ast.FuncLit:
			return
		case *ast.CallExpr:
			if lit, ok := ast.Unparen(n.Fun).(*ast.FuncLit); ok {
				for _, arg := range n.Args {
					walk(arg)
				}
				walk(lit.Body)
				return
			}
		}
		ast.Inspect(n, func(c ast.Node) bool {
			if c == n {
				return true
			}
			if c != nil {
				walk(c)
			}
			return false
		})
	}
	walk(expr)
	return at
}

// makesEffectfulCall reports whether evaluating e, in the current scope, makes
// a call that could have an effect (see makesCallExcept); a val's `.Get()`
// has none.
func (t *galaASTTransformer) makesEffectfulCall(e ast.Expr) bool {
	return t.makesCallExcept(e, t.changeableInScope, func(call *ast.CallExpr) bool {
		_, isGet := t.immutableGetOperand(call)
		return isGet
	})
}

// inert reports whether e neither makes an effectful call nor reads a
// variable: evaluating it earlier or later gives the same value.
func (t *galaASTTransformer) inert(e ast.Expr) bool {
	if t.makesEffectfulCall(e) {
		return false
	}
	reads := false
	var walk func(ast.Node) bool
	walk = func(n ast.Node) bool {
		if reads {
			return false
		}
		switch n := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.SelectorExpr:
			if pkg, ok := n.X.(*ast.Ident); ok {
				if pv := t.importedPackageVal(pkg.Name, n.Sel.Name); pv != nil {
					reads = !pv.IsVal // another package's var
					return false
				}
			}
			// A field read through a pointer reads its target, which any
			// call may change (operandThroughPointer).
			reads = t.marked(n, operandThroughPointer)
			ast.Inspect(n.X, walk) // not the field name
			return false
		case *ast.StarExpr:
			reads = true
		case *ast.IndexExpr:
			// An element of a slice or map (operandThroughPointer).
			reads = t.marked(n, operandThroughPointer)
		case *ast.Ident:
			if t.changeableInScope(n.Name) {
				reads = true
			}
		}
		return !reads
	}
	ast.Inspect(e, walk)
	return !reads
}
