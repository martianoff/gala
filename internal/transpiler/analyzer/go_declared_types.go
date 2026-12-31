package analyzer

import (
	"maps"
	"slices"
	"strings"

	"martianoff/gala/internal/transpiler"
)

// markGoDeclaredTypes marks the metadata in richAST of each type of the package
// pkgName that hand-written Go declares, as goInfo, its type information,
// records it, and GALA gives methods (`type Plain struct{ N int }` in a .go
// file, `func (p Plain) Extra() int` in a .gala one).
//
// Collecting such a method creates the type's metadata, which a lookup of the
// type then finds and reads instead of the Go type information. Without the
// mark the type seemed to have the GALA methods and nothing else: it
// implemented no interface with its Go methods (GALA-E0100) and had no field to
// set (GALA-E0045). Its Go members are not copied into the metadata, whose
// fields and methods are the ones GALA lays out and lowers calls of; its type
// parameters are, which the GALA methods' signatures are read against.
func markGoDeclaredTypes(richAST *transpiler.RichAST, goInfo *transpiler.GoTypeInfo, pkgName string) {
	if goInfo == nil {
		return
	}
	for _, meta := range richAST.Types {
		if meta == nil || meta.Package != pkgName || meta.DefinedIn != "" || meta.Pos.Line > 0 || meta.IsInterface || hasTypeDefinition(meta) {
			continue
		}
		td := goInfo.GetTypeData(pkgName + "." + meta.Name)
		if td == nil {
			continue
		}
		meta.DeclaredInGo = true
		meta.MissesGoMethods = meta.MissesGoMethods || td.Embeds || td.Kind == "alias"
		if namesTypeParamsPlainly(meta, td.TypeParams) {
			meta.TypeParams = td.TypeParams
		}
		// The methods given to an alias (`type Q = Plain`) are its target's.
		if td.Kind == "alias" {
			if target := goInfo.TypeAliases[pkgName+"."+meta.Name]; target != nil {
				if tm := richAST.Types[qualifiedName(pkgName, simpleNameOf(target.BaseName()))]; tm != nil && tm.Package == pkgName {
					tm.MissesGoMethods = true
				}
			}
		}
	}
}

// namesTypeParamsPlainly reports whether the signatures of meta's methods can be
// read against typeParams, the names Go gives the type's parameters: each has a
// name of its own (`Phantom[_, _ any]` has none), and no method with defaults
// declares a parameter of one's name, which renameReceiverTypeParams would
// rename in its signature but not in a default's text.
func namesTypeParamsPlainly(meta *transpiler.TypeMetadata, typeParams []string) bool {
	if slices.Contains(typeParams, "_") {
		return false
	}
	for _, m := range meta.Methods {
		if len(m.DefaultExprs) > 0 && slices.ContainsFunc(m.TypeParams, func(tp string) bool { return slices.Contains(typeParams, tp) }) {
			return false
		}
	}
	return true
}

// goMethodRedeclared is GALA-E0012 for a method of filePath that a hand-written
// .go file of the package declares on the same type, whichever language
// declares the type: Go would reject the generated method. A method lowered to
// a function (MethodMetadata.IsGeneric, or type parameters of its own) is none
// in the generated Go, and does not clash.
func goMethodRedeclared(own goFilesResult, richAST *transpiler.RichAST, decls *packageDecls, pkgName, filePath string) error {
	for _, key := range slices.Sorted(maps.Keys(own.methods)) {
		typeName, method, _ := strings.Cut(key, ".")
		typeKey := qualifiedName(pkgName, typeName)
		at, ok := decls.mainFileMethod(typeKey + "." + method)
		if !ok {
			continue
		}
		if meta := richAST.Types[typeKey]; meta != nil {
			if m := meta.Methods[method]; m != nil && (m.IsGeneric || len(m.TypeParams) > 0) {
				continue
			}
		}
		site := own.methods[key]
		return methodRedefinedError(method, typeName, pkgName, at.Line, at.Column, site.file, filePath, site.pos)
	}
	return nil
}
