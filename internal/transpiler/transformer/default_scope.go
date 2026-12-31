package transformer

import (
	"fmt"
	"go/ast"
	"go/token"
	"hash/fnv"
	"path/filepath"
	"slices"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
)

// The scope of a default value
//
// A default is evaluated in the callee's scope, left to right, with the
// earlier parameters bound: `func scale(a int, b int = a * 2)` makes
// `scale(1)` scale(1, 2). The caller's locals are never visible to it, and a
// package-level name it reads is the callee package's even where the caller
// shadows it.
//
// The default is still lowered at the call site. While it is, the scope
// lookups skip the use site's scopes (skipUseSite), the earlier parameters
// are bound as vals of their declared types, and the receiver as in the
// method body. bindDefaultNames then rewrites the lowered Go:
//
//   - a parameter, or the receiver, becomes the value the call passes for it:
//     a copy when reading the value again is the same as reading it once
//     (a literal, a val), or else a temporary the call evaluates the argument
//     into once, in its place (see call_order.go);
//   - a package-level name a local of the use site shadows, a type a block
//     there declares included, is read through a package-level alias the file
//     declares for it, since Go has no other way to reach a shadowed
//     package-level name.
//
// The types the use site declares in a block give way to the package's while
// the default is lowered (hideUseSiteTypes), and are back for the arguments.

// defaultParam is an earlier parameter a default may read: its name and
// declared type, and the argument the call passes for it.
type defaultParam struct {
	name string
	typ  transpiler.Type
	arg  ast.Expr
}

// defaultParams returns, for the default of parameter i of a signature with
// the parameters names of types, the earlier parameters it may read, args
// being what the call passes for each parameter so far (nil, or shorter, where
// unknown), and the names it may not read: parameter i and those after it.
func defaultParams(names []string, types []transpiler.Type, i int, args []ast.Expr) (params []defaultParam, later []string) {
	for j, name := range names {
		if name == "" || name == "_" {
			continue
		}
		if j >= i {
			later = append(later, name)
			continue
		}
		if j >= len(args) || args[j] == nil || j >= len(types) {
			continue
		}
		params = append(params, defaultParam{name: name, typ: types[j], arg: args[j]})
	}
	return params, later
}

// laterParamError is GALA-E0094 for a default whose source reads one of later,
// its own parameter or a later one, at that name. lowered is the default as
// lowered, nil when lowering it failed: a name it binds itself (a lambda
// parameter) is no parameter, and when lowering failed, what it failed on may
// be the later parameter.
func laterParamError(def exprSrc, later []string, lowered ast.Expr) error {
	if len(later) == 0 {
		return nil
	}
	if lowered != nil {
		reads := false
		substituteFree(lowered, nil, func(name string) ast.Expr {
			reads = reads || slices.Contains(later, name)
			return nil
		})
		if !reads {
			return nil
		}
	}
	id := firstReference(def, func(id srcNode) bool {
		for _, name := range later {
			if id.text() == name {
				return true
			}
		}
		return false
	})
	if !id.ok() {
		return nil
	}
	line, col := id.start()
	name := id.text()
	if name == later[0] {
		return galaerr.NewCodedSemanticError(galaerr.CodeDefaultReadsLaterParam, line, col,
			fmt.Sprintf("the default value of parameter %s reads %s itself", name, name),
			"a default may read only the parameters before its own; give it a value that does not need the parameter")
	}
	return galaerr.NewCodedSemanticError(galaerr.CodeDefaultReadsLaterParam, line, col,
		fmt.Sprintf("the default value of parameter %s reads parameter %s, which is not bound until after it", later[0], name),
		fmt.Sprintf("a default may read only the parameters before its own; declare %s before %s, or pass %s explicitly", name, later[0], later[0]))
}

// declaredDefaultsReadLaterParams reports GALA-E0094 at the declaration of
// params, for a default that reads its own parameter or a later one, so a
// default no call leaves out is checked too. It judges the source alone: a
// default that binds names of its own (a lambda, a match, a block) may bind
// the parameter's name, and is left to the check at a call that lowers it
// (transformDefaultExpr). What it reports, that check reports in the same
// words at the same place.
func declaredDefaultsReadLaterParams(params []paramDecl) error {
	names := make([]string, len(params))
	for i, p := range params {
		names[i] = p.name
	}
	for i, p := range params {
		if !p.hasDefault || !p.def.node.Ok() || bindsNames(p.def) {
			continue
		}
		_, later := defaultParams(names, nil, i, nil)
		if err := laterParamError(p.def, later, nil); err != nil {
			return err
		}
	}
	return nil
}

// bindsNames reports whether e holds a construct that binds names: a lambda,
// a partial function, a match case, a block or a bind declaration.
func bindsNames(e exprSrc) bool {
	binds := false
	e.node.Walk(func(n native.GalaNodeRef) bool {
		switch n.Kind() {
		case native.GalaKIND_lambdaExpression, native.GalaKIND_partialFunctionLiteral,
			native.GalaKIND_caseClause, native.GalaKIND_block, native.GalaKIND_bindDeclaration:
			binds = true
		}
		return !binds
	})
	return binds
}

// bindDefaultNames rewrites expr, the lowered default src, for its use site,
// whose scope is useScope (see above). types are the package-level types expr
// names that a local there shadows (shadowedTypes), and args the use site's
// type arguments in expr, whose names are its own.
func (t *galaASTTransformer) bindDefaultNames(expr ast.Expr, src defaultSource, useScope *scope, shadowedTypes map[string]*ast.FieldList, args map[ast.Node]bool, useLine, useCol int) (ast.Expr, error) {
	bound := map[string]ast.Expr{}
	types := map[string]transpiler.Type{}
	for _, p := range src.params {
		bound[p.name] = p.arg
		// As declared: a type parameter is left to the type Go infers.
		types[p.name] = p.typ
	}
	if src.recv != "" {
		bound[src.recv] = src.recvExpr
	}
	var shadowErr error
	values := map[string]ast.Expr{}
	expr = substituteFree(expr, args, func(name string) ast.Expr {
		if arg, ok := bound[name]; ok {
			if v, done := values[name]; done {
				return v
			}
			// The argument is the use site's: judged in its scope.
			saved, savedScope := t.loweringDefault, t.currentScope
			t.loweringDefault, t.currentScope = nil, useScope
			v := arg
			// A receiver that makes no call is read where it is: a
			// pointer-receiver method must see the variable itself.
			if name != src.recv || t.makesEffectfulCall(arg) {
				v = t.boundArgValue(arg, types[name])
			}
			t.loweringDefault, t.currentScope = saved, savedScope
			values[name] = v
			return v
		}
		if params, isType := shadowedTypes[name]; isType {
			return t.packageTypeAlias(name, params)
		}
		if !shadowedAt(useScope, name) && !localTypeAt(useScope, name) || useSiteSpells(src, name) {
			return nil
		}
		alias, err := t.packageNameAlias(name, src)
		if err != nil {
			if shadowErr == nil {
				shadowErr = galaerr.NewSemanticErrorAt(useLine, useCol, err.Error())
			}
			return nil
		}
		return alias
	})
	return expr, shadowErr
}

// shadowedAt reports whether a local of the scopes from s up to the package
// scope binds name.
func shadowedAt(s *scope, name string) bool {
	for ; s != nil && s.parent != nil; s = s.parent {
		if _, ok := s.vals[name]; ok {
			return true
		}
	}
	return false
}

// useSiteSpells reports whether a type the use site gives the default src, a
// type argument or the receiver's, names name: where a block there declares a
// type of the name, the lowered default means that one by it.
func useSiteSpells(src defaultSource, name string) bool {
	match := func(n string) bool { return stripPackagePrefix(n) == name }
	if typeNameMatches(src.recvType, match) {
		return true
	}
	for _, arg := range src.typeArgs {
		if typeNameMatches(arg, match) {
			return true
		}
	}
	return false
}

// ambiguousLocalTypes returns the names of the types a block around the scope
// use declares that the use site also gives the default src (useSiteSpells):
// one name cannot mean both that type and the package's in the lowered
// default.
func (t *galaASTTransformer) ambiguousLocalTypes(src defaultSource, use *scope) []string {
	var names []string
	for s := use; s != nil; s = s.parent {
		for name := range s.localTypes {
			if useSiteSpells(src, name) {
				names = append(names, name)
			}
		}
	}
	return names
}

// shadowedTypes returns, by name, the package-level types the lowered default
// expr of src names that a local of the use site's scopes shadows, with their
// type parameters, nil for none. It is asked while the use site's types are
// hidden (hideUseSiteTypes), so a name means what it means to the default.
func (t *galaASTTransformer) shadowedTypes(expr ast.Expr, src defaultSource, useScope *scope) map[string]*ast.FieldList {
	var types map[string]*ast.FieldList
	substituteFree(expr, nil, func(name string) ast.Expr {
		if _, seen := types[name]; seen || !shadowedAt(useScope, name) && !localTypeAt(useScope, name) || useSiteSpells(src, name) {
			return nil
		}
		if t.isTopLevelBinding(name) || t.getFunction(name) != nil {
			return nil
		}
		_, isAlias := t.typeAliases[name]
		meta := t.getTypeMeta(name)
		if !isAlias && meta == nil && !t.packageDeclaresType(name) && t.dotImportedGoTypeKey(name) == "" {
			return nil
		}
		if types == nil {
			types = map[string]*ast.FieldList{}
		}
		types[name] = nil
		if meta != nil && len(meta.TypeParams) > 0 {
			params := &ast.FieldList{}
			for _, tp := range meta.TypeParams {
				constraint := ast.Expr(ast.NewIdent("any"))
				if c := meta.TypeParamConstraints[tp]; !transpiler.IsUnusable(c) {
					constraint = t.typeToExpr(c)
				}
				params.List = append(params.List, &ast.Field{Names: []*ast.Ident{ast.NewIdent(tp)}, Type: constraint})
			}
			types[name] = params
		}
		return nil
	})
	return types
}

// defaultAliasName is the name of the package-level alias this file declares
// for name, a package-level name a default reads where a local shadows it.
func (t *galaASTTransformer) defaultAliasName(name string) string {
	h := fnv.New32a()
	h.Write([]byte(filepath.Base(t.filePath)))
	return fmt.Sprintf("_gala_default_%s_%08x", name, h.Sum32())
}

// declareDefaultAlias adds decl, the declaration of alias, to the file, once.
func (t *galaASTTransformer) declareDefaultAlias(alias string, decl func() ast.Decl) {
	if t.defaultRefNames[alias] {
		return
	}
	if t.defaultRefNames == nil {
		t.defaultRefNames = map[string]bool{}
	}
	t.defaultRefNames[alias] = true
	t.defaultRefDecls = append(t.defaultRefDecls, decl())
}

// packageTypeAlias returns the name of a package-level alias the file declares
// for name, a package-level type with the type parameters params, where a
// local shadows it.
func (t *galaASTTransformer) packageTypeAlias(name string, params *ast.FieldList) ast.Expr {
	alias := t.defaultAliasName(name)
	t.declareDefaultAlias(alias, func() ast.Decl {
		ref := ast.NewIdent(name)
		t.markTopLevelRef(ref)
		spec := &ast.TypeSpec{Name: ast.NewIdent(alias), TypeParams: params, Assign: 1, Type: ref}
		if params != nil {
			args := make([]ast.Expr, len(params.List))
			for i, p := range params.List {
				args[i] = ast.NewIdent(p.Names[0].Name)
			}
			if len(args) == 1 {
				spec.Type = &ast.IndexExpr{X: ref, Index: args[0]}
			} else {
				spec.Type = &ast.IndexListExpr{X: ref, Indices: args}
			}
		}
		return &ast.GenDecl{Tok: token.TYPE, Specs: []ast.Spec{spec}}
	})
	return ast.NewIdent(alias)
}

// packageNameAlias returns the expression that reads the package-level name
// through an alias the file declares for it, where a local shadows it.
func (t *galaASTTransformer) packageNameAlias(name string, src defaultSource) (ast.Expr, error) {
	if t.importManager != nil && t.importManager.IsPackage(name) {
		return nil, fmt.Errorf("the default value of a parameter reads the package %s, which a local of this call site shadows; rename the local", name)
	}
	alias := t.defaultAliasName(name)
	// The alias is bound in the package scope beside name, so the code around
	// the lowered default infers its type as it would name's.
	root := t.currentScope
	for root != nil && root.parent != nil {
		root = root.parent
	}
	// The reference to the package-level name, which keeps reaching it if
	// renameShadowingTopLevel renames it.
	ref := ast.NewIdent(name)
	t.markTopLevelRef(ref)
	var value ast.Expr
	deref := false
	switch {
	case t.isTopLevelBinding(name) && root != nil && root.vals[name]:
		// A val never changes: the alias holds its value.
		value = ref
		root.vals[alias], root.valTypes[alias] = true, root.valTypes[name]
		if root.boxedVals[name] {
			root.boxedVals[alias] = true // non-nil: it holds name
		}
	case t.isTopLevelBinding(name) && root != nil:
		// A var does: the alias points at it.
		value, deref = &ast.UnaryExpr{Op: token.AND, X: ref}, true
		root.vals[alias], root.valTypes[alias] = false, transpiler.PointerType{Elem: root.valTypes[name]}
	default:
		fm, ok := t.unshadowedFunctionByName(name)
		if !ok || len(fm.TypeParams) > 0 {
			return nil, fmt.Errorf("the default value of a parameter reads %s, which a local of this call site shadows; rename the local", name)
		}
		value = ref
	}
	t.declareDefaultAlias(alias, func() ast.Decl {
		return &ast.GenDecl{Tok: token.VAR, Specs: []ast.Spec{
			&ast.ValueSpec{Names: []*ast.Ident{ast.NewIdent(alias)}, Values: []ast.Expr{value}},
		}}
	})
	if deref {
		return &ast.ParenExpr{X: t.markDeref(&ast.StarExpr{X: ast.NewIdent(alias)})}, nil
	}
	return ast.NewIdent(alias), nil
}

// substituteFree replaces each free identifier of expr — a reference, not a
// member or a name a function literal of expr binds — by what with returns
// for its name, when that is not nil, in one pass: a replacement is not
// itself searched, nor is a node of skip.
func substituteFree(expr ast.Expr, skip map[ast.Node]bool, with func(name string) ast.Expr) ast.Expr {
	inserted := map[ast.Node]bool{}
	var walk func(n ast.Node, shadowed map[string]bool)
	holder := &ast.ParenExpr{X: expr}
	walk = func(n ast.Node, shadowed map[string]bool) {
		ast.Inspect(n, func(c ast.Node) bool {
			if c == nil || inserted[c] || skip[c] {
				return false
			}
			if fl, ok := c.(*ast.FuncLit); ok && c != n {
				inner := map[string]bool{}
				for k := range shadowed {
					inner[k] = true
				}
				for k := range boundNames(fl) {
					inner[k] = true
				}
				walk(fl, inner)
				return false
			}
			for _, slot := range referenceSlots(c) {
				id, ok := (*slot).(*ast.Ident)
				if !ok || shadowed[id.Name] || skip[id] {
					continue
				}
				if r := with(id.Name); r != nil {
					*slot = r
					inserted[r] = true
				}
			}
			return true
		})
	}
	walk(holder, map[string]bool{})
	return holder.X
}
