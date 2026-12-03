/-
  # M5 step 4a: a program with a struct, through `lowerProg`

  ```
  struct Point(X int, Y int)
  func mk(a int, b int) Point = Point(a, b)
  func px(p Point) int = p.X
  ```

  `lowerProg` lowers it (`pt_lowerProg`) to the Go the gala CLI writes for it: package
  `main` importing `martianoff/gala/std`, declaring `type Point struct { X std.Immutable[int];
  Y std.Immutable[int] }`, `func mk(a int, b int) Point { return Point{X: std.NewImmutable(a),
  Y: std.NewImmutable(b)} }` and `func px(p Point) int { return p.X.Get() }`, beside the
  standard library's excerpt. The context GoCore builds from it meets `FunRel` with the
  program's struct table (`pt_funRel`: `FunRel.structs` and `FunRel.std` of a table that is
  not empty), and gc's model leaves it as written (`pt_gc`).
-/
import Gala.M5.ProgInst

namespace Gala.M5

open Gala.GoCore.Full

def intT : Option Spec.Ty := some (.name "int")

def mkF : Spec.Func :=
  { name := "mk", params := [⟨"a", intT⟩, ⟨"b", intT⟩], defaults := [none, none],
    result := some (.name "Point"), body := .call (.name "Point") [.name "a", .name "b"] }

def pxF : Spec.Func :=
  { name := "px", params := [⟨"p", some (.name "Point")⟩], defaults := [none],
    result := intT, body := .select (.name "p") "X" }

def ptDs : Spec.Decls :=
  { funcs := [("mk", mkF), ("px", pxF)],
    structs := [("Point", [{ name := "X", type := intT, mutable := false }, { name := "Y", type := intT, mutable := false }])],
    shorthands := ["Point"], sealeds := [], unsupported := [] }

def ptFields : Fields := .cons "X" false .int (.cons "Y" false .int .nil)

def ptSts : List (String × Fields) := [("Point", ptFields)]

/-- `return Point{X: std.NewImmutable(a), Y: std.NewImmutable(b)}` -/
def mkBody : List Stmt :=
  [.ret [.composite (some (.ident "Point"))
    [.keyValue (.ident "X") (.call newImmSel [.ident "a"] false),
     .keyValue (.ident "Y") (.call newImmSel [.ident "b"] false)]]]

/-- `return p.X.Get()` -/
def pxBody : List Stmt := [.ret [.call (.selector (.selector (.ident "p") "X") "Get") [] false]]

def ptFs : List (String × Sig × List Stmt) :=
  [("mk", lowerSigOf [("a", .int), ("b", .int)] (.struct_ "Point" ptFields), mkBody),
   ("px", lowerSigOf [("p", .struct_ "Point" ptFields)] .int, pxBody)]

theorem pt_structTable : structTable ptDs "Point" = some ptFields := rfl

theorem pt_progStructs : progStructs ptDs = ptSts := rfl

theorem mk_lowerFun : lowerFun 11 (progSigs ptDs) "mk" mkF = some mkBody := rfl

theorem px_lowerFun : lowerFun 11 (progSigs ptDs) "px" pxF = some pxBody := rfl

open Hoist in
theorem pt_lowerFuns : lowerFuns 11 ptDs = some ptFs := by
  have h1 : sigOf (structTable ptDs) mkF = some ([("a", .int), ("b", .int)], .struct_ "Point" ptFields) := rfl
  have h2 : sigOf (structTable ptDs) pxF = some ([("p", .struct_ "Point" ptFields)], .int) := rfl
  have hb1 : body3Ss mkBody = true := by
    simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, mkBody, newImmSel]
  have hb2 : body3Ss pxBody = true := by
    simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, selT, pxBody]
  have hf : ptDs.funcs = [("mk", mkF), ("px", pxF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, show (progSigs ptDs).st = structTable ptDs from rfl, lowerOne, mk_lowerFun, px_lowerFun, hb1, hb2,
    ptFs]

/-! ## The whole program: `mk` and a `var` field's read

```
struct Point(X int, Y int)
struct Tally(var N int)
func mk(a int, b int) Point = Point(a, b)
func tn(t Tally) int = t.N
```

A whole-program instance with a `val` field's read (`px`) is not pinned: `lowerProg`'s fit
check reads the method key GoCore's `buildPkg` computes for `Immutable.Get` with
`String.splitOn` (`getKey`), which Lean's kernel does not evaluate. `px`'s lowering is
pinned above (`px_lowerFun`), and the read itself is covered by `select_sim3` in the
general theorems. -/

def tnF : Spec.Func :=
  { name := "tn", params := [⟨"t", some (.name "Tally")⟩], defaults := [none],
    result := intT, body := .select (.name "t") "N" }

def twDs : Spec.Decls :=
  { funcs := [("mk", mkF), ("tn", tnF)],
    structs := [("Point", [{ name := "X", type := intT, mutable := false }, { name := "Y", type := intT, mutable := false }]),
                ("Tally", [{ name := "N", type := intT, mutable := true }])],
    shorthands := ["Point", "Tally"], sealeds := [], unsupported := [] }

def tallyFields : Fields := .cons "N" true .int .nil

def twSts : List (String × Fields) := [("Point", ptFields), ("Tally", tallyFields)]

/-- `return t.N` -/
def tnBody : List Stmt := [.ret [.selector (.ident "t") "N"]]

def twFs : List (String × Sig × List Stmt) :=
  [("mk", lowerSigOf [("a", .int), ("b", .int)] (.struct_ "Point" ptFields), mkBody),
   ("tn", lowerSigOf [("t", .struct_ "Tally" tallyFields)] .int, tnBody)]

theorem tw_progStructs : progStructs twDs = twSts := rfl

open Hoist in
theorem tw_lowerFuns : lowerFuns 11 twDs = some twFs := by
  have h1 : sigOf (structTable twDs) mkF = some ([("a", .int), ("b", .int)], .struct_ "Point" ptFields) := rfl
  have h2 : sigOf (structTable twDs) tnF = some ([("t", .struct_ "Tally" tallyFields)], .int) := rfl
  have hl1 : lowerFun 11 (progSigs twDs) "mk" mkF = some mkBody := rfl
  have hl2 : lowerFun 11 (progSigs twDs) "tn" tnF = some tnBody := rfl
  have hb1 : body3Ss mkBody = true := by
    simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkNode, innerEffect, innerPanics, mkBody, newImmSel]
  have hb2 : body3Ss tnBody = true := by
    simp [body3Ss, body3S, ccB, canon, triggers, selT, tnBody]
  have hf : twDs.funcs = [("mk", mkF), ("tn", tnF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, show (progSigs twDs).st = structTable twDs from rfl, lowerOne, hl1, hl2, hb1, hb2, twFs]

open Hoist in
/-- **`lowerProg` lowers the program**: both structs declared as the transformer writes
    them, `std` imported and its excerpt beside `main`. -/
theorem tw_lowerProg : lowerProg 11 twDs = some (progOf twSts twFs) := by
  have hl1 : isLocalTypeName "Point" = false := by
    have hs : "Point".contains '·' = false := by simp [String.contains]
    unfold isLocalTypeName localTypeSep; exact hs
  have hl2 : isLocalTypeName "Tally" = false := by
    have hs : "Tally".contains '·' = false := by simp [String.contains]
    unfold isLocalTypeName localTypeSep; exact hs
  have hn : namesOK twDs = true := by
    unfold namesOK; rw [tw_progStructs]
    simp [twSts, ptFields, tallyFields, Fields.tys, kindNames, twDs, mkF, tnF, sigOf, tyKindT, tyKindS, intT,
      structTable, kindFields, reservedNames, isTmp, hl1, hl2]
  have hm := allMethods_progOf twSts twFs (by simp [twFs]) rfl
  have hfit : fitsAll twSts twFs = true := by
    simp only [fitsAll, gcScope]
    rw [hm]
    simp [twFs, twSts, mkBody, tnBody, fitsSs, fitsS, fitsE, fitsEs, isCallKind, fieldListNames,
      funcScope, changeableName, Hoist.callKind, Hoist.isType, Hoist.singleResult,
      Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.env, Scope.import?, Scope.qualified?,
      Scope.enter, Scope.withIfaces, Scope.bind, sigNames, lowerSigOf, kindName, chSs, chS, chE,
      chEs, isVarObj, buildCtx, buildPkg, progOf, mainPkg, mainDecls, funDecl, typeDecl, Id.run,
      List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb,
      Std.HashMap.getElem?_insert, isTypeObj, resultCount, beq_iff_eq,
      Std.HashMap.get?_eq_getElem?, Std.HashMap.contains_insert, Option.bind_some,
      stdExcerpt, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE, newImmSel,
      isPkgFunc, isFmtFunc, importOf, importName,
      stdImport, takesAddress, ptFields, tallyFields, Fields.specs, fieldTyE, rootName, newImmSig, getSig,
      stdPath, Std.HashMap.getD_insert, Std.HashMap.getElem_insert, immSelE, getMethod]
    by_cases hk : getKey = "N" <;> simp [hk]
  simp [lowerProg, hn, tw_lowerFuns, tw_progStructs, hfit]

/-- **`FunRel` with a struct table that is not empty**: from the context of the lowered
    program, `FunRel.structs` (`Point` and `Tally` declared in `main` as the transformer
    writes them, the standard library's excerpt beside them) and `FunRel.std` (`main`'s
    file imports it). -/
theorem tw_funRel : FunRel 11 (progSigs twDs) twDs (buildCtx (progOf twSts twFs)) "main" :=
  lowerProg_funRel tw_lowerProg

/-- The table `tw_funRel` speaks of is not empty. -/
theorem tw_table : (progSigs twDs).st "Point" = some ptFields ∧ (progSigs twDs).st "Tally" = some tallyFields :=
  ⟨rfl, rfl⟩

/-- **gc's model leaves the program as written**, the standard library's excerpt included. -/
theorem tw_gc : Order.gc (progOf twSts twFs) = progOf twSts twFs := lowerProg_gc tw_lowerProg

end Gala.M5

