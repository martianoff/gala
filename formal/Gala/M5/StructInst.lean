/-
  # M5 step 4a: structs, through the lowering

  ```
  struct Point(X int, Y int)
  struct Tally(var N int)
  func mk(a int, b int) Point = Point(a, b)
  func px(p Point) int = p.X
  func tn(t Tally) int = t.N
  ```

  `mk` and `px` lower to the Go the gala CLI writes for them (`mk_lowerFun`, `px_lowerFun`):
  `return Point{X: std.NewImmutable(a), Y: std.NewImmutable(b)}` and `return p.X.Get()`, both
  `Body3` (`pt_lowerFuns`). `mk` and `tn` lower as a whole program (`tw_lowerProg`): package
  `main` importing `martianoff/gala/std` and declaring `type Point struct { X
  std.Immutable[int]; Y std.Immutable[int] }` and `type Tally struct { N int }`, beside the
  standard library's excerpt. The context GoCore builds from it meets `FunRel` with a struct
  table that is not empty (`tw_funRel`), and gc's model leaves it as written (`tw_gc`).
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

theorem mk_lowerFun : lowerFun 11 (progSigs ptDs) "mk" mkF = some mkBody := rfl

theorem px_lowerFun : lowerFun 11 (progSigs ptDs) "px" pxF = some pxBody := rfl

open Hoist in
theorem mk_body3 : body3Ss mkBody = true := by
  simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, methodRecv, triggers, mkNode, innerEffect, innerPanics, mkBody, newImmSel]

open Hoist in
theorem pt_lowerFuns : lowerFuns 11 ptDs = some ptFs := by
  have h1 : sigOf (structTable ptDs) (sealedTable ptDs) mkF = some ([("a", .int), ("b", .int)], .struct_ "Point" ptFields) := rfl
  have h2 : sigOf (structTable ptDs) (sealedTable ptDs) pxF = some ([("p", .struct_ "Point" ptFields)], .int) := rfl
  have hb2 : body3Ss pxBody = true := by
    simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, selT, pxBody]
  have hf : ptDs.funcs = [("mk", mkF), ("px", pxF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, show (progSigs ptDs).st = structTable ptDs from rfl, show (progSigs ptDs).se = sealedTable ptDs from rfl, lowerOne, mk_lowerFun, px_lowerFun, mk_body3, hb2,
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
  have h1 : sigOf (structTable twDs) (sealedTable twDs) mkF = some ([("a", .int), ("b", .int)], .struct_ "Point" ptFields) := rfl
  have h2 : sigOf (structTable twDs) (sealedTable twDs) tnF = some ([("t", .struct_ "Tally" tallyFields)], .int) := rfl
  have hl1 : lowerFun 11 (progSigs twDs) "mk" mkF = some mkBody := rfl
  have hl2 : lowerFun 11 (progSigs twDs) "tn" tnF = some tnBody := rfl
  have hb2 : body3Ss tnBody = true := by
    simp [body3Ss, body3S, ccB, canon, triggers, selT, tnBody]
  have hf : twDs.funcs = [("mk", mkF), ("tn", tnF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, show (progSigs twDs).st = structTable twDs from rfl, show (progSigs twDs).se = sealedTable twDs from rfl, lowerOne, hl1, hl2, mk_body3, hb2, twFs]

open Hoist in
/-- **`lowerProg` lowers the program**: both structs declared as the transformer writes
    them, `std` imported and its excerpt beside `main`. -/
theorem tw_lowerProg : lowerProg 11 twDs = some (progOf twSts [] twFs) := by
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
  have hfit : fitsAll twSts [] twFs = true := by
    simp only [fitsAll, List.all_nil, List.isEmpty_nil, Bool.true_or, Bool.and_true, gcScope]
    rw [hm]
    simp [twFs, twSts, mkBody, tnBody, fitsSs, fitsS, fitsE, fitsEs, isCallKind, fieldListNames,
      funcScope, changeableName, Hoist.callKind, Hoist.isType, Hoist.singleResult,
      Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.env, Scope.import?, Scope.qualified?,
      Scope.enter, Scope.withIfaces, Scope.bind, sigNames, lowerSigOf, kindName, chSs, chS, chE,
      chEs, isVarObj, buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, typeDecl, Id.run,
      List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb,
      Std.HashMap.getElem?_insert, isTypeObj, resultCount, beq_iff_eq,
      Std.HashMap.get?_eq_getElem?, Std.HashMap.contains_insert, Option.bind_some,
      stdOf, stdExcerpt, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE, newImmSel,
      isPkgFunc, isFmtFunc, importOf, importName,
      stdImport, takesAddress, ptFields, tallyFields, Fields.specs, fieldTyE, rootName, newImmSig, getSig,
      stdPath, Std.HashMap.getD_insert, Std.HashMap.getElem_insert, immSelE, getMethod]
  simp [lowerProg, hn, tw_lowerFuns, tw_progStructs, hfit, show progSealeds twDs = [] from rfl, show sealedOK twDs = true by decide]

/-- **`FunRel` with a struct table that is not empty**: from the context of the lowered
    program, `FunRel.structs` (`Point` and `Tally` declared in `main` as the transformer
    writes them, the standard library's excerpt beside them) and `FunRel.std` (`main`'s
    file imports it). -/
theorem tw_funRel : FunRel 11 (progSigs twDs) twDs (buildCtx (progOf twSts [] twFs)) "main" :=
  lowerProg_funRel tw_lowerProg

/-- **gc's model leaves the program as written**, the standard library's excerpt included. -/
theorem tw_gc : Order.gc (progOf twSts [] twFs) = progOf twSts [] twFs := lowerProg_gc tw_lowerProg

/-! ## The whole program: `mk` and a `val` field's read

`mk` and `px` as a whole program. `px`'s `p.X.Get()` is a method call: its fit check reads
the methods named `Get` in the program, which `buildPkg` files under the name after the
last dot of `Immutable.Get` (`get_split`). -/

def ptSts : List (String × Fields) := [("Point", ptFields)]

open Hoist in
/-- **`lowerProg` lowers `mk` and `px` as a whole program**: `Point` declared as the
    transformer writes it, `std` imported and its excerpt beside `main`. -/
theorem pt_lowerProg : lowerProg 11 ptDs = some (progOf ptSts [] ptFs) := by
  have hl1 : isLocalTypeName "Point" = false := by
    have hs : "Point".contains '·' = false := by simp [String.contains]
    unfold isLocalTypeName localTypeSep; exact hs
  have hps : progStructs ptDs = ptSts := rfl
  have hn : namesOK ptDs = true := by
    unfold namesOK; rw [hps]
    simp [ptSts, ptFields, Fields.tys, kindNames, ptDs, mkF, pxF, sigOf, tyKindT, tyKindS, intT,
      structTable, kindFields, reservedNames, isTmp, hl1]
  have hm := allMethods_progOf ptSts ptFs (by simp [ptFs]) rfl
  have hfit : fitsAll ptSts [] ptFs = true := by
    simp only [fitsAll, List.all_nil, List.isEmpty_nil, Bool.true_or, Bool.and_true, gcScope]
    rw [hm]
    simp [ptFs, ptSts, mkBody, pxBody, fitsSs, fitsS, fitsE, fitsEs, isCallKind, fieldListNames,
      funcScope, changeableName, Hoist.callKind, Hoist.isType, Hoist.singleResult, Hoist.methodsSingle,
      Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.env, Scope.import?, Scope.qualified?,
      Scope.enter, Scope.withIfaces, Scope.bind, sigNames, lowerSigOf, kindName, chSs, chS, chE,
      chEs, isVarObj, buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, typeDecl, Id.run,
      List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb,
      Std.HashMap.getElem?_insert, isTypeObj, resultCount, beq_iff_eq,
      Std.HashMap.get?_eq_getElem?, Std.HashMap.contains_insert, Option.bind_some,
      stdOf, stdExcerpt, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE, newImmSel,
      isPkgFunc, isFmtFunc, importOf, importName, takesAddress,
      stdImport, ptFields, Fields.specs, fieldTyE, rootName, newImmSig, getSig,
      stdPath, Std.HashMap.getD_insert, Std.HashMap.getElem_insert, immSelE, getMethod]
  simp [lowerProg, hn, pt_lowerFuns, hps, hfit, show progSealeds ptDs = [] from rfl, show sealedOK ptDs = true by decide]

/-- **`FunRel` for `mk` and `px`'s program**, from the context of the lowered program. -/
theorem pt_funRel : FunRel 11 (progSigs ptDs) ptDs (buildCtx (progOf ptSts [] ptFs)) "main" :=
  lowerProg_funRel pt_lowerProg

/-- **gc's model leaves `mk` and `px`'s program as written**, `px`'s `Get` call included. -/
theorem pt_gc : Order.gc (progOf ptSts [] ptFs) = progOf ptSts [] ptFs := lowerProg_gc pt_lowerProg

/-! ## A struct field of a struct type (step 4b1)

```
struct Point(X int, Y int)
struct Seg(A Point, var B Point)
func mkSeg(a Point, b Point) Seg = Seg(a, b)
func segAX(s Seg) int = s.A.X
func segBY(s Seg) int = s.B.Y
```

The gala CLI writes `type Seg struct { A std.Immutable[Point]; B Point }`,
`return Seg{A: std.NewImmutable(a), B: b}` and `return s.A.Get().X.Get()`; `mkSeg` and
`segAX` lower to exactly that (`mkSeg_lowerFun`, `segAX_lowerFun`); a constructor with a
field of depth `n` takes GoCore `8 * n + 9` levels (`Seg`'s is `17`), so `mkSeg` lowers at
`K = 17`, and at every larger `K` (`lowerFun_mono`). A read through the
`var` field, `s.B.Y.Get()` in Go, is refused (`segBY_not_lowered`): the lowering reads a
field of a local, a call or a constructor, not of a field. -/

def ptT : Option Spec.Ty := some (.name "Point")

def mkSegF : Spec.Func :=
  { name := "mkSeg", params := [⟨"a", ptT⟩, ⟨"b", ptT⟩], defaults := [none, none],
    result := some (.name "Seg"), body := .call (.name "Seg") [.name "a", .name "b"] }

def segAXF : Spec.Func :=
  { name := "segAX", params := [⟨"s", some (.name "Seg")⟩], defaults := [none],
    result := intT, body := .select (.select (.name "s") "A") "X" }

def segBYF : Spec.Func :=
  { name := "segBY", params := [⟨"s", some (.name "Seg")⟩], defaults := [none],
    result := intT, body := .select (.select (.name "s") "B") "Y" }

def segDs : Spec.Decls :=
  { funcs := [("mkSeg", mkSegF), ("segAX", segAXF), ("segBY", segBYF)],
    structs := [("Point", [{ name := "X", type := intT, mutable := false }, { name := "Y", type := intT, mutable := false }]),
      ("Seg", [{ name := "A", type := ptT, mutable := false }, { name := "B", type := ptT, mutable := true }])],
    shorthands := ["Point", "Seg"], sealeds := [], unsupported := [] }

def segFields : Fields := .cons "A" false (.struct_ "Point" ptFields) (.cons "B" true (.struct_ "Point" ptFields) .nil)

/-- The struct table gives `Seg` its nested layout. -/
theorem seg_table : structTable segDs "Seg" = some segFields := rfl

/-- `return Seg{A: std.NewImmutable(a), B: b}` -/
def mkSegBody : List Stmt :=
  [.ret [.composite (some (.ident "Seg"))
    [.keyValue (.ident "A") (.call newImmSel [.ident "a"] false),
     .keyValue (.ident "B") (.ident "b")]]]

/-- `return s.A.Get().X.Get()` -/
def segAXBody : List Stmt :=
  [.ret [.call (.selector (.selector (.call (.selector (.selector (.ident "s") "A") "Get") [] false) "X") "Get") [] false]]

theorem mkSeg_lowerFun : lowerFun 17 (progSigs segDs) "mkSeg" mkSegF = some mkSegBody := rfl

theorem segAX_lowerFun : lowerFun 11 (progSigs segDs) "segAX" segAXF = some segAXBody := rfl

theorem segBY_not_lowered : lowerFun 11 (progSigs segDs) "segBY" segBYF = none := rfl

end Gala.M5

