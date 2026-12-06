/-
  # M5 step 4b: sealed values, through the lowering

  ```
  sealed type Shape {
      case Circle(R int)
      case Rect(W int, H int)
      case Empty()
  }
  func mkCircle(r int) Shape = Circle(r)
  func circW(s Shape) int = s.W
  ```

  The sealed table reads `Shape`'s cases with the transformer's tags (`shape_table`); the
  program's step factor is `2` (`shape_S`). `mkCircle` lowers to the Go the gala CLI writes for
  it, `return Circle{}.Apply(r)` (`mkCircle_lowerFun`), and `circW` to `return s.W.Get()`
  (`circW_lowerFun`). `Shape`'s declarations are the CLI's text (`shape_decls`): the struct of
  its slots and `_variant`, the tag constants, and each case's type and `Apply` (its
  `Unapply` and generated methods are left out: no lowered function reaches them). A read of
  a slot the value's case lacks gives the zero value on both sides (`circW_zero`): galaspec's
  `getField` and the slot GoCore's `Circle` value holds.
-/
import Gala.M5.StructInst
import Gala.M5.ProgMethods

namespace Gala.M5

open Gala.GoCore.Full

def shapeT : Option Spec.Ty := some (.name "Shape")

def mkCircleF : Spec.Func :=
  { name := "mkCircle", params := [⟨"r", intT⟩], defaults := [none], result := shapeT,
    body := .call (.name "Circle") [.name "r"] }

def circWF : Spec.Func :=
  { name := "circW", params := [⟨"s", shapeT⟩], defaults := [none], result := intT, body := .select (.name "s") "W" }

def shapeDs : Spec.Decls :=
  { funcs := [("mkCircle", mkCircleF), ("circW", circWF)], structs := [], shorthands := [],
    sealeds := [("Shape", [⟨"Circle", false, [{ name := "R", type := intT, mutable := false }]⟩,
      ⟨"Rect", false, [{ name := "W", type := intT, mutable := false }, { name := "H", type := intT, mutable := false }]⟩,
      ⟨"Empty", false, []⟩])],
    unsupported := [] }

def shapeCases : Cases := [("Circle", 1, [("R", .int)]), ("Rect", 2, [("W", .int), ("H", .int)]), ("Empty", 3, [])]

/-- The sealed table: `Shape`'s cases, tagged `1`, `2`, `3` as the transformer tags them. -/
theorem shape_table : sealedTable shapeDs "Shape" = some shapeCases := by decide

/-- **The program's step factor is `2`**: it has a sealed type of the table. -/
theorem shape_S : (progSigs shapeDs).S = 2 := by decide

/-- `return Circle{}.Apply(r)` -/
def mkCircleBody : List Stmt := [.ret [.call (applyCallee "Circle") [.ident "r"] false]]

/-- `return s.W.Get()` -/
def circWBody : List Stmt := [.ret [.call (.selector (.selector (.ident "s") "W") "Get") [] false]]

theorem mkCircle_lowerFun : lowerFun 24 (progSigs shapeDs) "mkCircle" mkCircleF = some mkCircleBody := rfl

theorem circW_lowerFun : lowerFun 24 (progSigs shapeDs) "circW" circWF = some circWBody := rfl

/-- `std.Immutable[int]` -/
def immIntE : Expr := immSelE (.ident "int")

/-- An `Apply` as the CLI writes it: `func (_ C) Apply(ps) Shape { return Shape{els} }`. -/
def shapeApply (C : String) (ps : List Field) (els : List Expr) : Decl :=
  .func "Apply" (some (.mk ["_"] (.ident C))) [] (.mk ps [.mk [] (.ident "Shape")] false)
    (some [.ret [.composite (some (.ident "Shape")) els]])

/-! The expected text below is written out independently of `UnapplyGo.lean`'s helpers
(`stdSel`, `vGet`, `isCaseE`), so `shape_decls` checks them against the CLI's output. -/

/-- `std.N`, written in `main`. -/
def stdN (N : String) : Expr := .selector (.ident "std") N

/-- `v._variant == _Shape_C` -/
def shapeIs (C : String) : Expr := .binary "==" (.selector (.ident "v") "_variant") (.ident ("_Shape_" ++ C))

/-- `v.F.Get()` -/
def shapeGet (F : String) : Expr := .call (.selector (.selector (.ident "v") F) "Get") [] false

/-- An `Unapply` as the CLI writes it: `func (_ C) Unapply(v Shape) R { body }`. -/
def shapeUnapply (C : String) (res : Expr) (body : List Stmt) : Decl :=
  .func "Unapply" (some (.mk ["_"] (.ident C))) [] (.mk [.mk ["v"] (.ident "Shape")] [.mk [] res] false) (some body)

/-- `std.Tuple[int, int]` -/
def tupIntE : Expr := .index (stdN "Tuple") [.ident "int", .ident "int"]

/-- **`Shape`'s declarations, as the gala CLI writes them**: the struct, the tag constants,
    each case's type, `Apply` and `Unapply` (the generated methods `isC`, `IsC`, `Copy`,
    `Equal`, `String` and `NewShapeC` left out). -/
theorem shape_decls : sealedDecls ("Shape", shapeCases) =
    [.type [.mk "Shape" [] false (.structType [.mk ["R"] immIntE, .mk ["W"] immIntE, .mk ["H"] immIntE,
        .mk ["_variant"] (.ident "uint8")])],
     .value true [.mk ["_Shape_Circle"] (some (.ident "uint8")) [.intLit 1],
       .mk ["_Shape_Rect"] (some (.ident "uint8")) [.intLit 2],
       .mk ["_Shape_Empty"] (some (.ident "uint8")) [.intLit 3]],
     .type [.mk "Circle" [] false (.structType [])],
     shapeApply "Circle" [.mk ["R"] (.ident "int")]
       [.keyValue (.ident "R") (.call newImmSel [.ident "R"] false), .keyValue (.ident "_variant") (.ident "_Shape_Circle")],
     shapeUnapply "Circle" (.index (stdN "Option") [.ident "int"])
       [.if_ none (shapeIs "Circle")
          [.ret [.call (.selector (.composite (some (.index (stdN "Some") [.ident "int"])) []) "Apply") [shapeGet "R"] false]] none,
        .ret [.call (.selector (.composite (some (.index (stdN "None") [.ident "int"])) []) "Apply") [] false]],
     .type [.mk "Rect" [] false (.structType [])],
     shapeApply "Rect" [.mk ["W"] (.ident "int"), .mk ["H"] (.ident "int")]
       [.keyValue (.ident "W") (.call newImmSel [.ident "W"] false), .keyValue (.ident "H") (.call newImmSel [.ident "H"] false),
        .keyValue (.ident "_variant") (.ident "_Shape_Rect")],
     shapeUnapply "Rect" (.index (stdN "Option") [tupIntE])
       [.if_ none (shapeIs "Rect")
          [.ret [.call (.selector (.composite (some (.index (stdN "Some") [tupIntE])) []) "Apply")
            [.composite (some tupIntE) [.keyValue (.ident "V1") (.call newImmSel [shapeGet "W"] false),
              .keyValue (.ident "V2") (.call newImmSel [shapeGet "H"] false)]] false]] none,
        .ret [.call (.selector (.composite (some (.index (stdN "None") [tupIntE])) []) "Apply") [] false]],
     .type [.mk "Empty" [] false (.structType [])],
     shapeApply "Empty" [] [.keyValue (.ident "_variant") (.ident "_Shape_Empty")],
     shapeUnapply "Empty" (.ident "bool") [.ret [shapeIs "Empty"]]] := rfl

/-! ### `unapply_correct` on `Shape`

`C{}.Unapply(s)`, `s` a local holding a `Shape`: the result and the exact count of GoCore
steps, by `unapply_local` at `Shape`'s cases. -/

/-- `Shape`'s struct type. -/
def shapeTy : Ty := .named "main" "Shape" []

theorem shape_nodup : ((sealedTys shapeCases).map (·.1)).Nodup := by decide

/-- The hypotheses the instances share: `cx` holds `Shape` as `lowerProg` declares it
    (it holds of any context `lowerProg` builds for `shapeDs`: `shapeCtx_of_lowerProg`), `s` a local of `main` in cell
    `cell`. -/
structure ShapeCtx (cx : Ctx) (p pm : PkgCtx) (fi : Nat) (env : Env) (s : String) (cell : Nat) : Prop where
  std : StdOptOK cx p
  sealed : SealedOK cx pm fi "Shape" shapeCases
  circle : UnapplyOK cx pm "Shape" "Circle" shapeCases 1 [("R", .int)]
  rect : UnapplyOK cx pm "Shape" "Rect" shapeCases 2 [("W", .int), ("H", .int)]
  empty : UnapplyOK cx pm "Shape" "Empty" shapeCases 3 []
  pkg : env.pkg = "main"
  tenv : env.tenv = []
  cases : ∀ C ∈ ["Circle", "Rect", "Empty"], env.lookup C = none
  local_ : env.lookup s = some cell
  name : s ≠ "_"

/-- `Circle(5)`'s and `Rect(2, 3)`'s Go values. -/
def circle5 : Val := .struct_ shapeTy (sealedWs shapeCases [("R", .int)] [.int 5] 1)
def rect23 : Val := .struct_ shapeTy (sealedWs shapeCases [("W", .int), ("H", .int)] [.int 2, .int 3] 2)
def emptyV : Val := .struct_ shapeTy (sealedWs shapeCases [] [] 3)

theorem kv_circle5 : KV (.sealed_ "Shape" shapeCases) (.sealed "Shape" "Circle" [.int 5]) circle5 :=
  ⟨rfl, rfl, 1, [("R", .int)], rfl, ⟨⟨rfl, fun _ h => by cases h; decide⟩, trivial⟩, rfl⟩

theorem kv_rect23 : KV (.sealed_ "Shape" shapeCases) (.sealed "Shape" "Rect" [.int 2, .int 3]) rect23 :=
  ⟨rfl, rfl, 2, [("W", .int), ("H", .int)], rfl,
    ⟨⟨rfl, fun _ h => by cases h; decide⟩, ⟨rfl, fun _ h => by cases h; decide⟩, trivial⟩, rfl⟩

theorem kv_empty : KV (.sealed_ "Shape" shapeCases) (.sealed "Shape" "Empty" []) emptyV :=
  ⟨rfl, rfl, 3, [], rfl, trivial, rfl⟩

/-- **`Circle{}.Unapply(s)` on `Circle(5)`: `Some(5)`, in exactly 4 steps.** -/
theorem shape_unapply_circle {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat}
    (h : ShapeCtx cx p pm fi env s cell) (n : Nat) (g : St) (hc : g.cells[cell]? = some circle5) (j : Nat)
    (hj : g.steps = j + 4) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Circle") [.ident s] false)).run.run g =
      (.ok (optV intTy (.int intTy 5) 1), g') ∧ GFrame g g' ∧ g'.steps = j :=
  unapply_local h.std h.sealed shape_nodup h.circle n env h.pkg (h.cases _ (by simp)) h.tenv s cell h.local_ h.name
    _ _ kv_circle5 g hc j hj

/-- **`Rect{}.Unapply(s)` on `Rect(2, 3)`: `Some(Tuple(2, 3))`, in exactly 7 steps.** -/
theorem shape_unapply_rect {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat}
    (h : ShapeCtx cx p pm fi env s cell) (n : Nat) (g : St) (hc : g.cells[cell]? = some rect23) (j : Nat)
    (hj : g.steps = j + 7) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Rect") [.ident s] false)).run.run g =
      (.ok (optV (stdTy "Tuple" [intTy, intTy])
        (.struct_ (stdTy "Tuple" [intTy, intTy]) [.struct_ (immTy intTy) [.int intTy 2], .struct_ (immTy intTy) [.int intTy 3]]) 1),
        g') ∧ GFrame g g' ∧ g'.steps = j :=
  unapply_local h.std h.sealed shape_nodup h.rect n env h.pkg (h.cases _ (by simp)) h.tenv s cell h.local_ h.name
    _ _ kv_rect23 g hc j hj

/-- **`Empty{}.Unapply(s)` on `Empty()`: `true`, in exactly 1 step.** -/
theorem shape_unapply_empty {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat}
    (h : ShapeCtx cx p pm fi env s cell) (n : Nat) (g : St) (hc : g.cells[cell]? = some emptyV) (j : Nat)
    (hj : g.steps = j + 1) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Empty") [.ident s] false)).run.run g =
      (.ok (.bool .bool true), g') ∧ GFrame g g' ∧ g'.steps = j :=
  unapply_local h.std h.sealed shape_nodup h.empty n env h.pkg (h.cases _ (by simp)) h.tenv s cell h.local_ h.name
    _ _ kv_empty g hc j hj

/-- **A mismatch: `Circle{}.Unapply(s)` on `Rect(2, 3)`: `None` (`Value` zero, tag `0`), in
    exactly 2 steps.** -/
theorem shape_unapply_mismatch {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat}
    (h : ShapeCtx cx p pm fi env s cell) (n : Nat) (g : St) (hc : g.cells[cell]? = some rect23) (j : Nat)
    (hj : g.steps = j + 2) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Circle") [.ident s] false)).run.run g =
      (.ok (optV intTy (.int intTy 0) 0), g') ∧ GFrame g g' ∧ g'.steps = j :=
  unapply_local h.std h.sealed shape_nodup h.circle n env h.pkg (h.cases _ (by simp)) h.tenv s cell h.local_ h.name
    _ _ kv_rect23 g hc j hj

/-- **A mismatch of a case of no field: `Empty{}.Unapply(s)` on `Circle(5)`: `false`, in
    exactly 1 step.** -/
theorem shape_unapply_empty_miss {cx : Ctx} {p pm : PkgCtx} {fi : Nat} {env : Env} {s : String} {cell : Nat}
    (h : ShapeCtx cx p pm fi env s cell) (n : Nat) (g : St) (hc : g.cells[cell]? = some circle5) (j : Nat)
    (hj : g.steps = j + 1) :
    ∃ g', (evalExpr cx (n + 70) env (.call (unapplyCallee "Empty") [.ident s] false)).run.run g =
      (.ok (.bool .bool false), g') ∧ GFrame g g' ∧ g'.steps = j :=
  unapply_local h.std h.sealed shape_nodup h.empty n env h.pkg (h.cases _ (by simp)) h.tenv s cell h.local_ h.name
    _ _ kv_circle5 g hc j hj

/-- **A read of a slot the case lacks gives zero on both sides**: `Circle(5).W` is galaspec's
    `0`, and GoCore's `Circle(5)` holds `Immutable[int]{0}` in `W`'s slot, `KV`-related. -/
theorem circW_zero (c : Spec.Core) :
    (Spec.getField shapeDs (.sealed "Shape" "Circle" [.int 5]) "W").run.run c = (.ok (.int 0), c) ∧
      sealedWs shapeCases [("R", .int)] [.int 5] 1 =
        [.struct_ (immTy intTy) [.int intTy 5], .struct_ (immTy intTy) [.int intTy 0],
         .struct_ (immTy intTy) [.int intTy 0], .int (.int .uint8) 1] ∧
      KV .int (.int 0) (.int intTy 0) := by
  refine ⟨rfl, rfl, ⟨.int 0 (by decide), rfl⟩⟩


/-! ### The hypothesis `ShapeCtx` follows from lowering

The instances above hold for any context `lowerProg` builds for `shapeDs`, and `lowerProg`
lowers `shapeDs` (`shape_lowerProg`), so they hold of the lowered program's context
(`shape_ctx`). -/

/-- The environment of the instances: `main`'s file `0`, the local `s` in cell `cell`. -/
def shapeEnv (cell : Nat) : Env := ({ pkg := "main", file := 0 } : Env).bind "s" cell

/-- **`ShapeCtx` holds of any context `lowerProg` builds for `shapeDs`**, with `s` a local
    in any cell: the instances' hypothesis follows from the lowering. -/
theorem shapeCtx_of_lowerProg {K : Nat} {q : Program} (h : lowerProg K shapeDs = some q) (cell : Nat) :
    ∃ p pm fi, ShapeCtx (buildCtx q) p pm fi (shapeEnv cell) "s" cell := by
  obtain ⟨p, pm, fi, hstd, hT, -, hC⟩ := lowerProg_unapply h shape_table (C := "Circle") rfl
  obtain ⟨p2, pm2, fi2, -, hT2, -, hR⟩ := lowerProg_unapply h shape_table (C := "Rect") rfl
  obtain ⟨p3, pm3, fi3, -, hT3, -, hE⟩ := lowerProg_unapply h shape_table (C := "Empty") rfl
  have h2 : pm2 = pm := by
    have a := hT.pkg; have b := hT2.pkg; rw [a] at b; exact (Option.some.inj b).symm
  have h3 : pm3 = pm := by
    have a := hT.pkg; have b := hT3.pkg; rw [a] at b; exact (Option.some.inj b).symm
  rw [h2] at hR
  rw [h3] at hE
  have hs : ("s" : String) ≠ "_" := by decide
  refine ⟨p, pm, fi, ⟨hstd, hT, hC, hR, hE, rfl, rfl, ?_, ?_, hs⟩⟩
  · intro C hC'
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hC'
    rcases hC' with rfl | rfl | rfl <;> (rw [shapeEnv, Env.lookup_bind _ _ _ _ hs]; simp [Env.lookup])
  · simp [shapeEnv, Env.lookup_bind _ _ _ _ hs]

/-! ### `lowerProg` lowers the program

Its fit check reads the program's methods by name and its struct fields, through tables
the kernel does not compute (hash maps keyed by strings): `fitsAll_of` reads them through
the program instead, and each method key's last segment is evaluated (`split_lit`). -/

def shapeSes : List (String × Cases) := [("Shape", shapeCases)]

def shapeFs : List (String × Sig × List Stmt) :=
  [("mkCircle", lowerSigOf [("r", .int)] (.sealed_ "Shape" shapeCases), mkCircleBody),
   ("circW", lowerSigOf [("s", .sealed_ "Shape" shapeCases)] .int, circWBody)]

theorem shape_progSealeds : progSealeds shapeDs = shapeSes := rfl

open Hoist in
theorem mkCircle_body3 : body3Ss mkCircleBody = true := by
  simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, mkCircleBody, applyCallee]

open Hoist in
theorem circW_body3 : body3Ss circWBody = true := by
  simp [body3Ss, body3S, ccB, ccBs, canon, canonArgs, triggers, circWBody, selT]

theorem shape_lowerFuns : lowerFuns 24 shapeDs = some shapeFs := by
  have h1 : sigOf (structTable shapeDs) (sealedTable shapeDs) mkCircleF = some ([("r", .int)], .sealed_ "Shape" shapeCases) := by
    decide
  have h2 : sigOf (structTable shapeDs) (sealedTable shapeDs) circWF = some ([("s", .sealed_ "Shape" shapeCases)], .int) := by
    decide
  have hb1 := mkCircle_body3
  have hb2 := circW_body3
  have hf : shapeDs.funcs = [("mkCircle", mkCircleF), ("circW", circWF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, show (progSigs shapeDs).st = structTable shapeDs from rfl,
    show (progSigs shapeDs).se = sealedTable shapeDs from rfl, lowerOne, mkCircle_lowerFun, circW_lowerFun, hb1, hb2, shapeFs]

theorem isLocalTypeName_lit {n : String} (h : n.contains '·' = false) : isLocalTypeName n = false := by
  unfold isLocalTypeName localTypeSep; exact h

theorem shape_sealedOK : sealedOK shapeDs = true := by
  have hS := isLocalTypeName_lit (n := "Shape") (by simp [String.contains])
  have hC := isLocalTypeName_lit (n := "Circle") (by simp [String.contains])
  have hR := isLocalTypeName_lit (n := "Rect") (by simp [String.contains])
  have hE := isLocalTypeName_lit (n := "Empty") (by simp [String.contains])
  unfold sealedOK
  rw [shape_progSealeds]
  simp (config := { decide := true }) [shapeSes, shapeCases, hS, hC, hR, hE, declKeys, sealedKeys, tagName, kindNames,
    shapeDs, mkCircleF, circWF, progStructs, slotsOf, addSlots, reservedNames, goPredeclared]

/-- `Shape`'s method keys, by name: each key's last segment. -/
theorem shape_keys : methName "Circle.Apply" = "Apply" ∧ methName "Circle.Unapply" = "Unapply" ∧
    methName "Rect.Apply" = "Apply" ∧ methName "Rect.Unapply" = "Unapply" ∧
    methName "Empty.Apply" = "Apply" ∧ methName "Empty.Unapply" = "Unapply" := by
  refine ⟨?_, ?_, ?_, ?_, ?_, ?_⟩ <;> (unfold methName; split_lit)

/-- The fit check: `mkCircle`'s `Circle{}.Apply(r)` and every `Apply` and `Unapply` body
    reach methods named `Apply`, `Unapply` and `Get`, and no struct field has those names. -/
theorem shape_fitsAll : fitsAll [] shapeSes shapeFs = true := by
  refine fitsAll_of (by simp [shapeFs]) (by decide) fun M F hC hE hA hT hF => ?_
  have hFA := hF "Apply" (by decide)
  have hFU := hF "Unapply" (by decide)
  obtain ⟨k1, k2, k3, k4, k5, k6⟩ := shape_keys
  fits_eval [shapeFs, shapeSes, shapeCases, mkCircleBody, circWBody, hC, hE, hA, hT, hFA, hFU, k1, k2, k3, k4, k5, k6]

/-- **`lowerProg` lowers the program**: `Shape`'s declarations, `mkCircle` and `circW`,
    beside the standard library's excerpt with `Option` and `Tuple`. -/
theorem shape_lowerProg : lowerProg 24 shapeDs = some (progOf [] shapeSes shapeFs) := by
  simp [lowerProg, show namesOK shapeDs = true by decide, shape_sealedOK, shape_lowerFuns, shape_progSealeds,
    show progStructs shapeDs = [] from rfl, shape_fitsAll]

/-- **The instances' hypothesis holds of the lowered program's context.** -/
theorem shape_ctx (cell : Nat) :
    ∃ p pm fi, ShapeCtx (buildCtx (progOf [] shapeSes shapeFs)) p pm fi (shapeEnv cell) "s" cell :=
  shapeCtx_of_lowerProg shape_lowerProg cell

/-- **`FunRel` for the program**, sealed type included. -/
theorem shape_funRel : FunRel 24 (progSigs shapeDs) shapeDs (buildCtx (progOf [] shapeSes shapeFs)) "main" :=
  lowerProg_funRel shape_lowerProg

/-- **gc's model leaves the program as written**: `Apply`, `Unapply` and `std`'s `Option`
    methods included. -/
theorem shape_gc : Order.gc (progOf [] shapeSes shapeFs) = progOf [] shapeSes shapeFs := lowerProg_gc shape_lowerProg

end Gala.M5
