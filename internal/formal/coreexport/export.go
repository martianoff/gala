// Package coreexport writes GALA source as Core JSON: the surface syntax of
// the formal semantics' supported subset, with source positions, for the Lean
// reference interpreter to read (see docs/FORMAL_SEMANTICS.MD and SCHEMA.md).
//
// The exporter is a syntax dump. It resolves no names, fills in no default
// arguments, reorders no named arguments and desugars no match: those are the
// transpiler steps the spec checks, so the spec does each of them itself. A
// construct outside the subset becomes an Unsupported node in its place,
// never an error, so a coverage report can count it.
//
// It is a test-support library: no part of the gala CLI links it.
package coreexport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
)

// Source is a file to export: its path, as the document reports it, and its
// text.
type Source struct {
	Path string
	Text string
}

// LiteralTyper is the analyzer's type for an integer literal; false for none.
// It sees the literal alone, not its context, so it is the type an untyped
// constant takes by default (see SCHEMA.md, "Type hints").
type LiteralTyper func(native.LiteralNode) (string, bool)

// Options configure an export.
type Options struct {
	// LiteralType, when set, gives each integer literal a Hint.
	LiteralType LiteralTyper
}

// Export parses each source and exports the files as one document. A file
// with syntax errors is an error: the exporter dumps well-formed programs only.
func Export(srcs []Source, opts Options) (*Program, error) {
	p := &Program{Core: Version, Files: make([]*File, 0, len(srcs))}
	gp := parser.NewAntlrGalaParser()
	for _, src := range srcs {
		parsed := gp.ParseFile(src.Text)
		if err := parsed.Err(); err != nil {
			return nil, fmt.Errorf("coreexport: %s: %w", src.Path, err)
		}
		tree, err := parsed.CleanNative().Tree()
		if err != nil {
			return nil, fmt.Errorf("coreexport: %s: %w", src.Path, err)
		}
		// The parser drops a leading byte order mark; positions are in the
		// file as given, so they count it back in.
		bom := len(src.Text) - len(galaerr.StripBOM(src.Text))
		p.Files = append(p.Files, exportTree(src.Path, tree, opts, bom))
	}
	return p, nil
}

// ExportTree exports one file's native tree, positions in the tree's text.
func ExportTree(path string, tree *native.GalaTree, opts Options) *File {
	return exportTree(path, tree, opts, 0)
}

func exportTree(path string, tree *native.GalaTree, opts Options, bom int) *File {
	e := &exporter{tree: tree, opts: opts, bom: bom, base: bom}
	return e.file(path, native.SourceFileNode{GalaNodeRef: tree.Root()})
}

// Marshal is p as indented JSON, the same bytes for the same document.
func Marshal(p *Program) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(p); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// exporter exports one file's tree.
type exporter struct {
	tree *native.GalaTree
	opts Options
	// bom is the length of the byte order mark the parser dropped, 0 for none.
	bom int
	// base is the file offset of the tree's text: bom for a file's tree, and
	// where the expression starts for one embedded in an interpolated string.
	base int
}

// metaNode is a supported node, whose Meta the exporter fills in.
type metaNode interface {
	Node
	setMeta(Meta)
}

// at is n with its kind and the position of the tokens first..last.
func at[N metaNode](e *exporter, n N, first, last int) N {
	n.setMeta(Meta{Kind: n.Kind(), Pos: e.span(first, last)})
	return n
}

// of is n placed at node ref.
func of[N metaNode](e *exporter, n N, ref native.GalaNodeRef) N {
	return at(e, n, ref.StartIndex(), ref.StopIndex())
}

// unsupported is the construct what, in place of ref.
func (e *exporter) unsupported(what string, ref native.GalaNodeRef) Node {
	return &Unsupported{What: what, Pos: e.span(ref.StartIndex(), ref.StopIndex())}
}

// span is the position of tokens first..last; an empty span (last < first)
// sits at the start of token first.
func (e *exporter) span(first, last int) Pos {
	s := e.tree.Token(first)
	end := s.Start
	if last >= first {
		end = e.tree.Token(last).End
	}
	return e.pos(int(s.Line), int(s.Column), int(s.Start), int(end))
}

// pos is the position of the tree's text off..end, which starts at line
// (from 1) and col (from 0, in code points).
func (e *exporter) pos(line, col, off, end int) Pos {
	pos := Pos{Line: line, Col: col + 1, Off: off + e.base, End: end + e.base}
	if e.bom > 0 && pos.Line == 1 {
		pos.Col++ // the mark is a code point of line 1
	}
	return pos
}

// mapNodes is f of each of xs: an empty list (never null) for none.
func mapNodes[T any](xs []T, f func(T) Node) []Node {
	out := make([]Node, 0, len(xs))
	for _, x := range xs {
		out = append(out, f(x))
	}
	return out
}

// firstToken is the text of ref's first child token, "" for none.
func firstToken(ref native.GalaNodeRef) string {
	for i := range ref.ChildCount() {
		if c := ref.Child(i); c.IsToken() {
			return c.Terminal().GetText()
		}
	}
	return ""
}

// lastToken is the text of ref's last child token, "" for none.
func lastToken(ref native.GalaNodeRef) string {
	for i := ref.ChildCount() - 1; i >= 0; i-- {
		if c := ref.Child(i); c.IsToken() {
			return c.Terminal().GetText()
		}
	}
	return ""
}

// --- Declarations ---

func (e *exporter) file(path string, sf native.SourceFileNode) *File {
	imports := []Node{}
	for _, d := range sf.AllImportDeclaration() {
		imports = append(imports, mapNodes(d.AllImportSpec(), e.importSpec)...)
	}
	return of(e, &File{Path: path, Package: sf.PackageClause().Identifier().GetText(),
		Decls: append(imports, mapNodes(sf.AllTopLevelDeclaration(), e.topLevel)...)}, sf.GalaNodeRef)
}

// importSpec is one imported package, `"path"`, `. "path"` or
// `name "path"`.
func (e *exporter) importSpec(s native.ImportSpecNode) Node {
	path, err := strconv.Unquote(s.STRING().GetText())
	if err != nil {
		return e.unsupported(UnsupportedImport, s.GalaNodeRef)
	}
	alias := ""
	switch {
	case s.Identifier().Ok():
		alias = s.Identifier().GetText()
	case firstToken(s.GalaNodeRef) == ".":
		alias = "."
	}
	return of(e, &Import{Path: path, Alias: alias}, s.GalaNodeRef)
}

// typeParams is a declaration's type parameters, `[T any, K comparable]`.
func (e *exporter) typeParams(tp native.TypeParametersNode) []Node {
	if !tp.Ok() {
		return []Node{}
	}
	return mapNodes(tp.TypeParameterList().AllTypeParameter(), func(p native.TypeParameterNode) Node {
		return of(e, &TypeParam{Name: p.Identifier().GetText(), Constraint: e.typ(p.Type_())}, p.GalaNodeRef)
	})
}

func (e *exporter) topLevel(d native.TopLevelDeclarationNode) Node {
	switch {
	case d.EmbedDeclaration().Ok():
		return e.unsupported(UnsupportedEmbed, d.GalaNodeRef)
	case d.ValDeclaration().Ok():
		return e.val(d.ValDeclaration())
	case d.VarDeclaration().Ok():
		return e.varDecl(d.VarDeclaration())
	case d.FunctionDeclaration().Ok():
		return e.function(d.FunctionDeclaration())
	case d.TypeDeclaration().Ok():
		return e.typeDecl(d.TypeDeclaration())
	case d.StructShorthandDeclaration().Ok():
		return e.structShorthand(d.StructShorthandDeclaration())
	case d.SealedTypeDeclaration().Ok():
		return e.sealed(d.SealedTypeDeclaration())
	default: // opaque type, the only alternative left
		return e.unsupported(UnsupportedOpaqueType, d.GalaNodeRef)
	}
}

// binding is the names a val or var binds and whether it destructures.
func binding(tp native.TuplePatternNode, ids native.IdentifierListNode) ([]string, bool) {
	if tp.Ok() {
		ids = tp.IdentifierList()
	}
	names := []string{}
	for _, id := range ids.AllIdentifier() {
		names = append(names, id.GetText())
	}
	return names, tp.Ok()
}

func (e *exporter) val(v native.ValDeclarationNode) Node {
	names, destructure := binding(v.TuplePattern(), v.IdentifierList())
	return of(e, &Val{Names: names, Destructure: destructure, Type: e.optType(v.Type_()),
		Values: e.exprs(v.ExpressionList())}, v.GalaNodeRef)
}

func (e *exporter) varDecl(v native.VarDeclarationNode) Node {
	names, destructure := binding(v.TuplePattern(), v.IdentifierList())
	return of(e, &Var{Names: names, Destructure: destructure, Type: e.optType(v.Type_()),
		Values: e.exprs(v.ExpressionList())}, v.GalaNodeRef)
}

func (e *exporter) function(f native.FunctionDeclarationNode) Node {
	sig := f.Signature()
	fn := of(e, &Func{Name: f.Identifier().GetText(), TypeParams: e.typeParams(f.TypeParameters()),
		Params: e.funcParams(sig.Parameters().ParameterList().AllParameter())}, f.GalaNodeRef)
	if r := f.Receiver(); r.Ok() {
		fn.Receiver = e.receiver(r)
	}
	switch {
	case sig.GoResults().Ok():
		fn.Result = e.unsupported(UnsupportedGoResults, sig.GoResults().GalaNodeRef)
	case sig.Type_().Ok():
		fn.Result = e.typ(sig.Type_())
	}
	if f.Block().Ok() {
		fn.Body = e.block(f.Block())
	} else {
		fn.Body = e.expr(f.Expression().GalaNodeRef)
	}
	return fn
}

// receiver is a method's receiver: `(c T)`, `(c *T)` with Pointer set, or
// `(inout c T)` with Inout set.
// Any other receiver type (a generic one, `Ptr[T]`) is exported as that
// type, unsupported.
func (e *exporter) receiver(r native.ReceiverNode) Node {
	if r.VAL().Ok() || r.VAR().Ok() {
		return e.unsupported(UnsupportedParamModifier, r.GalaNodeRef)
	}
	t := r.Type_()
	rec := &Receiver{Name: r.Identifier().GetText()}
	rec.Inout = r.INOUT().Ok()
	if firstToken(t.GalaNodeRef) == "*" {
		if rec.Inout {
			// An inout receiver of a pointer type is not GALA (GALA-E0111).
			return e.unsupported(UnsupportedParamModifier, r.GalaNodeRef)
		}
		rec.Pointer = true
		t = t.Type_(0)
	}
	rec.Type = e.typ(t)
	return of(e, rec, r.GalaNodeRef)
}

// unsupportedParam is what makes p, a lambda parameter or a shorthand struct
// field, unsupported; nil when nothing does. A function's variadic
// parameter is not (paramOf). A `val` or `var` mark is
// the caller's to check: it is unsupported on a parameter only.
func (e *exporter) unsupportedParam(p native.ParameterNode) Node {
	switch {
	case p.ELLIPSIS().Ok():
		return e.unsupported(UnsupportedVariadicParam, p.GalaNodeRef)
	case !p.Identifier().Ok():
		return e.unsupported(UnsupportedUnnamedParam, p.GalaNodeRef)
	}
	return nil
}

// param is a lambda's parameter, which is never variadic.
func (e *exporter) param(p native.ParameterNode) Node {
	return e.paramOf(p, false)
}

// funcParams are a function's or method's parameters, whose last may be
// variadic, `xs ...T`. A variadic parameter anywhere else is not GALA
// (Go's "can only use ... with final parameter") and is unsupported.
func (e *exporter) funcParams(ps []native.ParameterNode) []Node {
	out := make([]Node, len(ps))
	for i, p := range ps {
		out[i] = e.paramOf(p, i == len(ps)-1)
	}
	return out
}

func (e *exporter) paramOf(p native.ParameterNode, mayBeVariadic bool) Node {
	if p.VAL().Ok() || p.VAR().Ok() {
		return e.unsupported(UnsupportedParamModifier, p.GalaNodeRef)
	}
	variadic := mayBeVariadic && p.ELLIPSIS().Ok() && p.Identifier().Ok()
	if !variadic {
		if bad := e.unsupportedParam(p); bad != nil {
			return bad
		}
	}
	return of(e, &Param{Name: p.Identifier().GetText(), Type: e.optType(p.Type_()), Default: e.paramDefault(p.ParamDefault()),
		Inout: p.INOUT().Ok(), Variadic: variadic}, p.GalaNodeRef)
}

// paramDefault is the default value d declares, or nil (JSON null) for none.
func (e *exporter) paramDefault(d native.ParamDefaultNode) Node {
	if !d.Ok() {
		return nil
	}
	return e.expr(d.Expression().GalaNodeRef)
}

func (e *exporter) typeDecl(t native.TypeDeclarationNode) Node {
	switch {
	case t.InterfaceType().Ok():
		return e.unsupported(UnsupportedInterface, t.GalaNodeRef)
	case t.TypeAlias().Ok():
		return e.unsupported(UnsupportedDefinedType, t.GalaNodeRef)
	}
	fields := mapNodes(t.StructType().AllStructField(), func(f native.StructFieldNode) Node {
		return of(e, &Field{Name: f.Identifier().GetText(), Type: e.typ(f.Type_()), Mutable: f.VAR().Ok()},
			f.GalaNodeRef)
	})
	return of(e, &Struct{Name: t.Identifier().GetText(), TypeParams: e.typeParams(t.TypeParameters()), Fields: fields},
		t.GalaNodeRef)
}

func (e *exporter) structShorthand(d native.StructShorthandDeclarationNode) Node {
	return of(e, &Struct{Name: d.Identifier().GetText(), TypeParams: e.typeParams(d.TypeParameters()), Shorthand: true,
		Fields: mapNodes(d.Parameters().ParameterList().AllParameter(), e.shorthandField)}, d.GalaNodeRef)
}

func (e *exporter) shorthandField(p native.ParameterNode) Node {
	if bad := e.unsupportedParam(p); bad != nil {
		return bad
	}
	return of(e, &Field{Name: p.Identifier().GetText(), Type: e.optType(p.Type_()), Mutable: p.VAR().Ok(),
		Default: e.paramDefault(p.ParamDefault())}, p.GalaNodeRef)
}

func (e *exporter) sealed(d native.SealedTypeDeclarationNode) Node {
	return of(e, &Sealed{Name: d.Identifier().GetText(), TypeParams: e.typeParams(d.TypeParameters()),
		Variants: mapNodes(d.AllSealedCase(), e.variant)},
		d.GalaNodeRef)
}

func (e *exporter) variant(c native.SealedCaseNode) Node {
	fields := mapNodes(c.SealedCaseFieldList().AllSealedCaseField(), func(f native.SealedCaseFieldNode) Node {
		return of(e, &Field{Name: f.Identifier().GetText(), Type: e.typ(f.Type_()),
			Default: e.paramDefault(f.ParamDefault())}, f.GalaNodeRef)
	})
	return of(e, &Variant{Name: c.Identifier().GetText(), Default: c.DEFAULT().Ok(), Fields: fields},
		c.GalaNodeRef)
}

// --- Types ---

// optType is t, or nil (JSON null) when there is none.
func (e *exporter) optType(t native.TypeNode) Node {
	if !t.Ok() {
		return nil
	}
	return e.typ(t)
}

func (e *exporter) typ(t native.TypeNode) Node {
	if q := t.QualifiedIdentifier(); q.Ok() {
		// `pkg.T`: the qualifier as written, not resolved. A longer path
		// is not a type GALA can name.
		pkg, name := "", q.GetText()
		if q.Identifier(1).Ok() {
			if q.Identifier(2).Ok() {
				return e.unsupported(UnsupportedQualifiedType, t.GalaNodeRef)
			}
			pkg, name = q.Identifier(0).GetText(), q.Identifier(1).GetText()
		}
		args := []Node{}
		if ta := t.TypeArguments(); ta.Ok() {
			args = mapNodes(ta.TypeList().AllType_(), e.typ)
		}
		return of(e, &TypeName{Package: pkg, Name: name, Args: args}, t.GalaNodeRef)
	}
	if t.FUNC().Ok() {
		return e.funcType(t)
	}
	switch firstToken(t.GalaNodeRef) {
	case "[":
		return e.unsupported(UnsupportedSliceType, t.GalaNodeRef)
	case "map":
		return e.unsupported(UnsupportedMapType, t.GalaNodeRef)
	case "*": // the newline form of '*' too: its text is the same
		return e.unsupported(UnsupportedPointerType, t.GalaNodeRef)
	default: // a form of type added to the grammar later
		return e.unsupported(UnsupportedOtherType, t.GalaNodeRef)
	}
}

// --- Statements ---

func (e *exporter) block(b native.BlockNode) Node {
	return of(e, &Block{Stmts: mapNodes(b.AllStatement(), e.statement)}, b.GalaNodeRef)
}

func (e *exporter) statement(s native.StatementNode) Node {
	if r := s.ReturnStatement(); r.Ok() {
		return e.returnStmt(r)
	}
	d := s.Declaration()
	switch {
	case d.ValDeclaration().Ok():
		return e.val(d.ValDeclaration())
	case d.VarDeclaration().Ok():
		return e.varDecl(d.VarDeclaration())
	case d.BindDeclaration().Ok():
		return e.unsupported(UnsupportedBind, d.GalaNodeRef)
	case d.AlsoDeclaration().Ok():
		return e.unsupported(UnsupportedAlso, d.GalaNodeRef)
	case d.UseDeclaration().Ok():
		return e.unsupported(UnsupportedUse, d.GalaNodeRef)
	case d.FunctionDeclaration().Ok():
		return e.function(d.FunctionDeclaration())
	case d.TypeDeclaration().Ok():
		return e.typeDecl(d.TypeDeclaration())
	case d.ImportDeclaration().Ok():
		return e.unsupported(UnsupportedImport, d.GalaNodeRef)
	case d.IfStatement().Ok():
		return e.ifStatement(d.IfStatement())
	case d.ForStatement().Ok():
		return e.unsupported(UnsupportedFor, d.GalaNodeRef)
	default:
		return e.simple(d.SimpleStatement())
	}
}

func (e *exporter) ifStatement(s native.IfStatementNode) Node {
	if s.SimpleStatement().Ok() {
		return e.unsupported(UnsupportedIfInit, s.GalaNodeRef)
	}
	out := of(e, &If{Cond: e.expr(s.Expression().GalaNodeRef), Then: e.block(s.Block(0))}, s.GalaNodeRef)
	switch {
	case s.Block(1).Ok():
		out.Else = e.block(s.Block(1))
	case s.IfStatement().Ok():
		out.Else = e.ifStatement(s.IfStatement())
	}
	return out
}

func (e *exporter) returnStmt(r native.ReturnStatementNode) Node {
	ret := of(e, &Return{}, r.GalaNodeRef)
	if r.Expression().Ok() {
		ret.Value = e.expr(r.Expression().GalaNodeRef)
	}
	return ret
}

func (e *exporter) simple(s native.SimpleStatementNode) Node {
	switch {
	case s.IncDecStmt().Ok():
		st := s.IncDecStmt()
		return of(e, &IncDec{Op: lastToken(st.GalaNodeRef), Target: e.expr(st.Expression().GalaNodeRef)},
			st.GalaNodeRef)
	case s.Assignment().Ok():
		a := s.Assignment()
		return of(e, &Assign{Op: firstToken(a.GalaNodeRef), Targets: e.exprs(a.ExpressionList(0)),
			Values: e.exprs(a.ExpressionList(1))}, a.GalaNodeRef)
	case s.ShortVarDecl().Ok():
		return e.unsupported(UnsupportedShortVarDecl, s.GalaNodeRef)
	default:
		return e.expr(s.Expression().GalaNodeRef)
	}
}

// --- Expressions ---

// exprs is the expressions of l, none when there is no list.
func (e *exporter) exprs(l native.ExpressionListNode) []Node {
	return mapNodes(l.AllExpression(), e.expression)
}

// expression is e.expr of x's node.
func (e *exporter) expression(x native.ExpressionNode) Node {
	return e.expr(x.GalaNodeRef)
}

// expr exports an expression from any of the expression rules.
func (e *exporter) expr(ref native.GalaNodeRef) Node {
	switch ref.Kind() {
	case native.GalaKIND_expression:
		return e.expr(native.ExpressionNode{GalaNodeRef: ref}.OrExpr().GalaNodeRef)
	case native.GalaKIND_unaryExpr:
		return e.unary(native.UnaryExprNode{GalaNodeRef: ref})
	case native.GalaKIND_postfixExpr:
		return e.postfix(native.PostfixExprNode{GalaNodeRef: ref})
	default: // orExpr .. multiplicativeExpr: operands with operators between
		return e.chain(ref)
	}
}

// chain folds `a op b op c` left to right into nested Binary nodes.
func (e *exporter) chain(ref native.GalaNodeRef) Node {
	var left Node
	first, op := -1, ""
	for i := range ref.ChildCount() {
		c := ref.Child(i)
		if c.IsToken() {
			op = c.Terminal().GetText()
			continue
		}
		operand := c.Node()
		right := e.expr(operand)
		if left == nil {
			left, first = right, operand.StartIndex()
			continue
		}
		left = at(e, &Binary{Op: op, Left: left, Right: right}, first, operand.StopIndex())
	}
	return left
}

func (e *exporter) unary(u native.UnaryExprNode) Node {
	if !u.UnaryOp().Ok() {
		return e.expr(u.PostfixExpr().GalaNodeRef)
	}
	switch op := u.UnaryOp().GetText(); op {
	case "-", "+", "!", "^":
		return of(e, &Unary{Op: op, Operand: e.expr(u.UnaryExpr().GalaNodeRef)}, u.GalaNodeRef)
	case "*":
		return e.unsupported(UnsupportedDeref, u.GalaNodeRef)
	case "&":
		return of(e, &AddressOf{Operand: e.expr(u.UnaryExpr().GalaNodeRef)}, u.GalaNodeRef)
	default: // "<-"
		return e.unsupported(UnsupportedReceive, u.GalaNodeRef)
	}
}

// itemsAsTypes is the items of a bracket read as types, nil when one does
// not read as a type.
func (e *exporter) itemsAsTypes(l native.ExpressionListNode) []Node {
	var out []Node
	for _, x := range l.AllExpression() {
		t := e.exprAsType(x.GalaNodeRef)
		if t == nil {
			return nil
		}
		out = append(out, t)
	}
	return out
}

// exprAsType is expression ref read as a type, nil when it is not one: a
// name, `pkg.Name`, or such a name applied to `[items]` that read as types.
func (e *exporter) exprAsType(ref native.GalaNodeRef) Node {
	switch ref.Kind() {
	case native.GalaKIND_expression:
		return e.exprAsType(native.ExpressionNode{GalaNodeRef: ref}.OrExpr().GalaNodeRef)
	case native.GalaKIND_unaryExpr:
		u := native.UnaryExprNode{GalaNodeRef: ref}
		if u.UnaryOp().Ok() {
			return nil
		}
		return e.exprAsType(u.PostfixExpr().GalaNodeRef)
	case native.GalaKIND_postfixExpr:
		return e.postfixAsType(native.PostfixExprNode{GalaNodeRef: ref})
	}
	// orExpr .. multiplicativeExpr: a type only when it is one operand.
	if ref.ChildCount() == 1 && !ref.Child(0).IsToken() {
		return e.exprAsType(ref.Child(0).Node())
	}
	return nil
}

// postfixAsType is exprAsType of a postfix expression.
func (e *exporter) postfixAsType(p native.PostfixExprNode) Node {
	pe := p.PrimaryExpr()
	if p.MATCH().Ok() || !pe.Primary().Ok() || !pe.Primary().Identifier().Ok() {
		return nil
	}
	pkg, name := "", pe.Primary().Identifier().GetText()
	if name == "_" {
		return nil
	}
	args := []Node{}
	suffixes := p.AllPostfixSuffix()
	for i, s := range suffixes {
		switch {
		case s.Identifier().Ok() && i == 0:
			pkg, name = name, s.Identifier().GetText()
		case s.ExpressionList().Ok() && i == len(suffixes)-1:
			if args = e.itemsAsTypes(s.ExpressionList()); args == nil {
				return nil
			}
		default:
			return nil
		}
	}
	return of(e, &TypeName{Package: pkg, Name: name, Args: args}, p.GalaNodeRef)
}

func (e *exporter) postfix(p native.PostfixExprNode) Node {
	first := p.StartIndex()
	cur := e.primaryExpr(p.PrimaryExpr())
	suffixes := p.AllPostfixSuffix()
	isCall := func(s native.PostfixSuffixNode) bool { return !s.Identifier().Ok() && !s.ExpressionList().Ok() }
	for i := 0; i < len(suffixes); i++ {
		s := suffixes[i]
		switch {
		case s.Identifier().Ok():
			cur = at(e, &Select{Target: cur, Name: s.Identifier().GetText()}, first, s.StopIndex())
		case s.ExpressionList().Ok() && i+1 < len(suffixes) && isCall(suffixes[i+1]):
			// `callee[items](args)`: the items in both readings (Bracket).
			b := &Bracket{Exprs: e.exprs(s.ExpressionList()), Types: e.itemsAsTypes(s.ExpressionList())}
			i++
			cur = at(e, &Call{Callee: cur, Bracket: b, Args: mapNodes(suffixes[i].ArgumentList().AllArgument(), e.arg)},
				first, suffixes[i].StopIndex())
		case s.ExpressionList().Ok():
			cur = &Unsupported{What: UnsupportedIndex, Pos: e.span(first, s.StopIndex())}
		default:
			cur = at(e, &Call{Callee: cur, Args: mapNodes(s.ArgumentList().AllArgument(), e.arg)},
				first, s.StopIndex())
		}
	}
	if !p.MATCH().Ok() {
		return cur
	}
	return of(e, &Match{Subject: cur, Cases: mapNodes(p.AllCaseClause(), e.caseClause)}, p.GalaNodeRef)
}

// unsupportedArg is what makes a, an extractor's
// sub-pattern, unsupported; nil when nothing does, and a is a pattern.
func (e *exporter) unsupportedArg(a native.ArgumentNode) Node {
	switch {
	case a.Identifier().Ok():
		return e.unsupported(UnsupportedNamedSubPattern, a.GalaNodeRef)
	case a.LambdaExpression().Ok():
		return e.unsupported(UnsupportedExprPattern, a.GalaNodeRef)
	}
	return nil
}

func (e *exporter) arg(a native.ArgumentNode) Node {
	if a.Identifier().Ok() {
		// `name = value`: the value is exported as a positional argument would be,
		// unsupported or not, so the argument keeps its name.
		return of(e, &NamedArg{Name: a.Identifier().GetText(), Value: e.argValue(a)}, a.GalaNodeRef)
	}
	return e.argValue(a)
}

// argValue exports the value of call argument a: a lambda or an expression.
func (e *exporter) argValue(a native.ArgumentNode) Node {
	if l := a.LambdaExpression(); l.Ok() {
		return e.lambda(l)
	}
	p := a.Pattern()
	if ep, ok := p.AsExpressionPattern(); ok {
		return e.expr(ep.Expression().GalaNodeRef)
	}
	if rp, ok := p.AsRestPattern(); ok {
		return of(e, &Spread{Value: e.expr(rp.Expression().GalaNodeRef)}, rp.GalaNodeRef)
	}
	return e.unsupported(UnsupportedTypedPattern, a.GalaNodeRef)
}

func (e *exporter) primaryExpr(p native.PrimaryExprNode) Node {
	switch {
	case p.Primary().Ok():
		return e.primary(p.Primary())
	case p.IfExpression().Ok():
		return e.ifExpr(p.IfExpression())
	case p.LambdaExpression().Ok():
		return e.lambda(p.LambdaExpression())
	default:
		return e.unsupported(UnsupportedPartialFunction, p.GalaNodeRef)
	}
}

func (e *exporter) primary(p native.PrimaryNode) Node {
	switch {
	case p.Identifier().Ok() && p.Identifier().GetText() == "_":
		// A placeholder lambda `_ * 2`, rewritten from the expected type.
		return e.unsupported(UnsupportedPlaceholder, p.GalaNodeRef)
	case p.Identifier().Ok():
		return of(e, &Name{Name: p.Identifier().GetText()}, p.GalaNodeRef)
	case p.Literal().Ok():
		return e.literal(p.Literal())
	case p.CompositeLiteral().Ok():
		return e.unsupported(UnsupportedCompositeLiteral, p.GalaNodeRef)
	case p.Signature().Ok():
		return e.unsupported(UnsupportedFuncType, p.GalaNodeRef)
	}
	elems, bad := e.parenthesised(p)
	switch {
	case bad != nil:
		return bad
	case len(elems) == 1:
		return of(e, &Paren{Expr: e.expression(elems[0])}, p.GalaNodeRef)
	}
	return of(e, &Tuple{Elems: mapNodes(elems, e.expression)}, p.GalaNodeRef)
}

// parenthesised is the expressions of p, a parenthesised list: one for
// `(a)`, more for a tuple. `()` and `(a,)` are unsupported instead.
func (e *exporter) parenthesised(p native.PrimaryNode) ([]native.ExpressionNode, Node) {
	l := p.TupleExpressionList()
	elems := l.AllExpression()
	switch {
	case len(elems) == 0:
		return nil, e.unsupported(UnsupportedUnit, p.GalaNodeRef)
	case len(elems) == 1 && l.ChildCount() > 1: // `(a,)`
		return nil, e.unsupported(UnsupportedOneTuple, p.GalaNodeRef)
	}
	return elems, nil
}

func (e *exporter) literal(l native.LiteralNode) Node {
	switch {
	case l.INT_LIT().Ok():
		text := l.GetText()
		if parser.BadOctalDigit(text) >= 0 {
			// `0129`: no octal number, so Go and the transpiler reject it.
			return e.unsupported(UnsupportedLeadingZero, l.GalaNodeRef)
		}
		n := of(e, &Int{Text: text}, l.GalaNodeRef)
		if e.opts.LiteralType != nil {
			if typ, ok := e.opts.LiteralType(l); ok {
				n.Hint = &Hint{Type: typ}
			}
		}
		return n
	case l.STRING().Ok():
		text := l.GetText()
		value, err := strconv.Unquote(text)
		if err != nil {
			// The lexer accepts any backslash pair; Go's escapes are the
			// meaning a string has once transpiled, so one Go rejects has
			// none to export.
			return e.unsupported(UnsupportedStringEscape, l.GalaNodeRef)
		}
		if !utf8.ValidString(value) {
			// `"\xff"`: JSON would carry U+FFFD for the bytes, another string.
			return e.unsupported(UnsupportedInvalidUTF8, l.GalaNodeRef)
		}
		return of(e, &String{Text: text, Value: value}, l.GalaNodeRef)
	case l.RAW_STRING().Ok():
		text := l.GetText()
		// As in Go, a raw string holds no carriage returns.
		value := strings.ReplaceAll(text[1:len(text)-1], "\r", "")
		if !utf8.ValidString(value) {
			// Its bytes are the source's; a guard, should a source that is not
			// valid UTF-8 ever reach the exporter.
			return e.unsupported(UnsupportedInvalidUTF8, l.GalaNodeRef)
		}
		return of(e, &String{Text: text, Value: value, Raw: true}, l.GalaNodeRef)
	case l.FLOAT_LIT().Ok():
		return e.unsupported(UnsupportedFloatLiteral, l.GalaNodeRef)
	case l.CHAR_LIT().Ok():
		return e.unsupported(UnsupportedCharLiteral, l.GalaNodeRef)
	case l.INTERPOLATED_STRING().Ok():
		return e.interpolated(l)
	case l.FORMAT_STRING().Ok():
		return e.unsupported(UnsupportedFormatString, l.GalaNodeRef)
	}
	switch l.GetText() {
	case "true":
		return of(e, &Bool{Value: true}, l.GalaNodeRef)
	case "false":
		return of(e, &Bool{Value: false}, l.GalaNodeRef)
	default:
		return e.unsupported(UnsupportedNil, l.GalaNodeRef)
	}
}

func (e *exporter) ifExpr(x native.IfExpressionNode) Node {
	return of(e, &IfExpr{Cond: e.expr(x.Expression().GalaNodeRef), Then: e.branch(x.IfExprBranch(0)),
		Else: e.branch(x.IfExprBranch(1))}, x.GalaNodeRef)
}

func (e *exporter) branch(b native.IfExprBranchNode) Node {
	if b.Block().Ok() {
		return e.block(b.Block())
	}
	return e.expr(b.Expression().GalaNodeRef)
}

func (e *exporter) caseClause(c native.CaseClauseNode) Node {
	out := of(e, &Case{Pattern: e.pattern(c.Pattern())}, c.GalaNodeRef)
	if g := c.GetGuard(); g.Ok() {
		out.Guard = e.expr(g.GalaNodeRef)
	}
	if b := c.GetBodyBlock(); b.Ok() {
		out.Body = e.block(b)
	} else if r := c.GetBodyReturn(); r.Ok() {
		// `=> return v` is `=> { return v }`.
		out.Body = of(e, &Block{Stmts: []Node{e.returnStmt(r)}}, r.GalaNodeRef)
	} else {
		out.Body = e.simple(c.GetBodyStmt())
	}
	return out
}
