/-
  # M5 step 4c2: a guarded `match`, through the theorems

  #996's witness program, with its guard, through the step-4 theorems: its lowering is the
  gala CLI's Go (`w996_lowerFun`), galaspec's run of `area(Circle(3), 7)` gives `10`
  (`w996_spec_10`), and so does GoCore's in the context of the lowered program
  (`w996_lowerProg`, `w996_gocore_10`). The leaky shape #996 reported (binders bound before the arm's `if`)
  gives `6` under `go run`: the GoCore fixture `tests/gocore/src/match_leaky.go`, which runs
  it beside the scoped shape.

  ```
  sealed type Shape { case Circle(R int) }

  func area(s Shape, r int) int = s match {
      case Circle(r) if r > 100 => r      // matches, but the guard fails
      case Circle(side) => side + r        // r is the parameter
  }
  ```

  And a guard that is not evaluated where its arm's pattern misses (`gz_spec_2`,
  `gz_gocore_2`): `case Empty() if 1 / z == 0` on `Circle(3)` with `z = 0` panics on neither
  side, since Go's `&&` in `if _tmp_1 && 1/z == 0` reads the pattern's test first.
-/
import Gala.M5.MatchInst

namespace Gala.M5

open Gala.GoCore.Full

/-! ## #996's program -/

def w996Ds0 : Spec.Decls :=
  { funcs := [], structs := [], shorthands := [],
    sealeds := [("Shape", [⟨"Circle", false, [{ name := "R", type := intT, mutable := false }]⟩])],
    unsupported := [] }

def w996F : Spec.Func :=
  { name := "area", params := [⟨"s", shapeT⟩, ⟨"r", intT⟩], defaults := [none, none], result := intT,
    body := .mtch (.name "s")
      [(.extract "Circle" [.name "r"], some (.binary ">" (.name "r") (.lit (.int 100))), .name "r"),
       (.extract "Circle" [.name "side"], none, .binary "+" (.name "side") (.name "r"))] }

def w996Ds : Spec.Decls := { w996Ds0 with funcs := [("area", w996F)] }

/-- **`area` as the gala CLI writes it**, the guard in a block of its own binding `r`
    (temporaries numbered from `_tmp_1`, as the CLI does for the program's first `match`). -/
def w996Body : List Stmt :=
  [.block [asgE "_subj" (.ident "s"),
    .block [asgE "_tmp_1" (unapE "Circle"),
      asgE "_tmp_2" (mcallE "_tmp_1" "IsDefined"),
      asgE "_tmp_3" (fgetE "_tmp_1" "Value"),
      .assign "=" [.ident "_"] [.ident "_tmp_3"],
      asgE "_tmp_r" (.ident "_tmp_3"),
      .decl (.value false [.mk ["_tmp_4"] (some (.ident "bool")) []]),
      .if_ none (.ident "_tmp_2") [asgE "r" (.ident "_tmp_r"),
          .assign "=" [.ident "_tmp_4"] [.binary ">" (.ident "r") (.intLit 100)]] none,
      .if_ none (.ident "_tmp_4") [asgE "r" (.ident "_tmp_r"), .ret [.ident "r"]]
        (some (.block [
          asgE "_tmp_5" (unapE "Circle"),
          asgE "_tmp_6" (mcallE "_tmp_5" "IsDefined"),
          asgE "_tmp_7" (fgetE "_tmp_5" "Value"),
          .assign "=" [.ident "_"] [.ident "_tmp_7"],
          asgE "_tmp_side" (.ident "_tmp_7"),
          .if_ none (.ident "_tmp_6") [asgE "side" (.ident "_tmp_side"),
              .ret [.binary "+" (.ident "side") (.ident "r")]]
            (some (.block [.expr (.call (.ident "panic") [.strLit
              "gala: a Shape matched none of its cases: it is a zero value, which a sealed type without a default case does not have"] false)]))]))]]]

/-- The program's step factor: `12` per arm, and one. -/
theorem w996_S : (progSigs w996Ds).S = 25 := by decide

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
/-- **`area` lowers to the CLI's Go.** -/
theorem w996_lowerFun : lowerFun 200 (progSigs w996Ds) "area" w996F = some w996Body := rfl

/-! ### `lowerProg` lowers the program -/

/-- `Shape` with its one case, as this program declares it. -/
def circCases : Cases := [("Circle", 1, [("R", .int)])]

def w996Fs : List (String × Sig × List Stmt) :=
  [("area", lowerSigOf [("s", .sealed_ "Shape" circCases), ("r", .int)] .int, w996Body)]

set_option maxRecDepth 20000 in
open Hoist in
theorem w996_lowerFuns : lowerFuns 200 w996Ds = some w996Fs := by
  have h1 : sigOf (structTable w996Ds) (sealedTable w996Ds) w996F =
      some ([("s", .sealed_ "Shape" circCases), ("r", .int)], .int) := by decide
  have hb : body3Ss w996Body = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers, isNonzeroLit, isLit, selT, isIdentE,
      methodRecv, w996Body, asgE, unapE, mcallE, fgetE]
  have hf : w996Ds.funcs = [("area", w996F)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, show (progSigs w996Ds).st = structTable w996Ds from rfl,
    show (progSigs w996Ds).se = sealedTable w996Ds from rfl, lowerOne, w996_lowerFun, hb, w996Fs]

theorem w996_sealedOK : sealedOK w996Ds = true := by
  have hS := isLocalTypeName_lit (n := "Shape") (by simp [String.contains])
  have hC := isLocalTypeName_lit (n := "Circle") (by simp [String.contains])
  unfold sealedOK
  rw [show progSealeds w996Ds = [("Shape", circCases)] from rfl]
  simp (config := { decide := true }) [circCases, hS, hC, declKeys, sealedKeys, tagName, kindNames,
    w996Ds, w996Ds0, w996F, progStructs, slotsOf, addSlots, reservedNames, goPredeclared]

set_option maxHeartbeats 1000000 in
theorem w996_fitsAll : fitsAll [] [("Shape", circCases)] w996Fs = true := by
  refine fitsAll_of (by simp [w996Fs]) (by decide) fun M F hC hE hA hT hF => ?_
  have hFA := hF "Apply" (by decide)
  have hFU := hF "Unapply" (by decide)
  obtain ⟨k1, k2, -, -, -, -⟩ := shape_keys
  fits_eval [w996Fs, circCases, w996Body, asgE, unapE, mcallE, fgetE, hC, hE, hA, hT, hFA, hFU, k1, k2]

/-- **`lowerProg` lowers the program**: `Shape` with its one case and `area`, beside the
    standard library's excerpt. -/
theorem w996_lowerProg : lowerProg 200 w996Ds = some (progOf [] [("Shape", circCases)] w996Fs) := by
  simp [lowerProg, show namesOK w996Ds = true by decide, w996_sealedOK, w996_lowerFuns,
    show progSealeds w996Ds = [("Shape", circCases)] from rfl, show progStructs w996Ds = [] from rfl, w996_fitsAll]

def w996Call : Spec.Expr := .call (.name "area") [.call (.name "Circle") [.lit (.int 3)], .lit (.int 7)]

def w996CallG : Expr := .call (.ident "area") [.call (applyCallee "Circle") [.intLit 3] false, .intLit 7] false

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem w996_lowerC : lowerC 200 (progSigs w996Ds) (fun _ => none) w996Call = some (.int, w996CallG) := by
  with_unfolding_all rfl

/-! ### galaspec's run of the call -/

def w996L : Spec.Env := specFrame w996F.params [sv3, .int 7]

/-- The guard's arm: `Circle(r)` matches, binding `r = 3`; `r > 100` is false; the next arm
    binds `side = 3` and reads the parameter `r = 7`. -/
theorem w996_body (k : Nat) :
    ∃ t, (Spec.eval w996Ds 8 w996F.body).run.run { pick996Core with steps := k + 12, locals := w996L } =
      (.ok (.int 10), t) := by
  simp only [w996F]
  rw [SpecRun.eval_mtch_run, tick_succ _ (k + 11) rfl]
  simp only
  rw [SpecRun.eval_name_run w996Ds 6 "s" _ ⟨sv3, false⟩ rfl, tick_succ _ (k + 10) rfl]
  simp only [Spec.run_liftM]
  rw [show (Spec.deref sv3).run.run _ = (.ok sv3, _) from rfl]
  simp only
  rw [SpecRun.evalCases_guard w996Ds 7 _ _ _ _ _ _ [("r", .int 3)] rfl]
  rw [SpecRun.eval_binary_run w996Ds 6 ">" _ _ _ (by decide) (by decide), tick_succ _ (k + 9) rfl]
  simp only [Spec.run_bind_eq]
  rw [SpecRun.eval_name_run w996Ds 5 "r" _ ⟨.int 3, false⟩ rfl, tick_succ _ (k + 8) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 3)).run.run c = (.ok (.int 3), c) from fun _ => rfl]
  simp only
  rw [SpecRun.eval_lit_run, tick_succ _ (k + 7) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.intLit 100).run.run c = (.ok (.int 100), c) from fun _ => rfl]
  simp only
  rw [show ∀ c : Spec.Core, (Spec.binop ">" (.int 3) (.int 100)).run.run c = (.ok (.bool false), c)
    from fun _ => rfl]
  simp only
  rw [SpecRun.evalCases_noguard w996Ds 7 _ _ _ _ _ [("side", .int 3)] rfl]
  rw [SpecRun.eval_binary_run w996Ds 6 "+" _ _ _ (by decide) (by decide), tick_succ _ (k + 6) rfl]
  simp only [Spec.run_bind_eq]
  rw [SpecRun.eval_name_run w996Ds 5 "side" _ ⟨.int 3, false⟩ rfl, tick_succ _ (k + 5) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 3)).run.run c = (.ok (.int 3), c) from fun _ => rfl]
  simp only
  rw [SpecRun.eval_name_run w996Ds 5 "r" _ ⟨.int 7, false⟩ rfl, tick_succ _ (k + 4) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 7)).run.run c = (.ok (.int 7), c) from fun _ => rfl]
  simp only
  rw [show ∀ c : Spec.Core, (Spec.binop "+" (.int 3) (.int 7)).run.run c = (.ok (.int 10), c)
    from fun _ => rfl]
  exact ⟨_, rfl⟩

theorem w996_resolve : Spec.resolve w996Ds [] [] "area" = .func w996F := by
  simp [Spec.resolve, Spec.lookupVar, Spec.lookup, w996Ds, w996Ds0]

/-- **galaspec's run of `area(Circle(3), 7)` gives `10`**: the guarded arm matches and binds
    `r = 3`, its guard `r > 100` is false and drops the binding, and the next arm reads the
    parameter `r = 7`. Proved through the unfolding lemmas (galaspec's `eval` is
    well-founded, so the kernel does not reduce it). -/
theorem w996_spec_10 : ∃ s', (Spec.eval w996Ds 9 w996Call).run.run { pick996Core with steps := 32 } =
    (.ok (.int 10), s') := by
  rw [w996Call, eval_call_run w996Ds 8 31 "area" _ w996F _ rfl w996_resolve, Spec.run_bind_eq]
  have hargs : (Spec.funcArgs w996Ds 8 w996F [.call (.name "Circle") [.lit (.int 3)], .lit (.int 7)]).run.run
      { pick996Core with steps := 31 } = (.ok [sv3, .int 7], { pick996Core with steps := 28 }) := by
    rw [Spec.funcArgs.eq_def]
    rw [bindArgs_pos w996Ds 8 _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl | rfl <;> rfl) rfl
      (by intro j hj; simp [w996F] at hj; rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl <;> exact ⟨_, rfl⟩)]
    rw [evalList_cons_run, circle3_run w996Ds 29 rfl]
    simp only
    rw [evalList_cons_run, lit_run w996Ds 7 28 7 (by decide) _ rfl]
    simp only
    rw [evalList_nil_run]
  rw [hargs]
  simp only
  obtain ⟨t, ht⟩ := w996_body 16
  refine ⟨{ t with locals := pick996Core.locals },
    callFunc_run w996Ds 8 w996F _ _ ?_ .int (Or.inl rfl) rfl rfl (.ok (.int 10)) _ ?_ (by simp)⟩
  · intro p hp
    simp [w996F] at hp
    rcases hp with rfl | rfl
    · exact ⟨.sealed_ "Shape" [("Circle", 1, [("R", .int)])], Or.inr (Or.inr rfl), rfl⟩
    · exact ⟨.int, Or.inl rfl, rfl⟩
  · rw [runIn_res]
    have h8 : (Spec.eval w996Ds 8 w996F.body).run.run
        { ({ pick996Core with steps := 28 } : Spec.St) with locals := specFrame w996F.params [sv3, .int 7] } =
        (.ok (.int 10), t) := ht
    rw [h8]

/-- **`area(Circle(3), 7)` gives `10` in GoCore**, as in galaspec (`w996_spec_10`):
    `calls_correct`, in the context of the lowered program (`w996_lowerProg`), from any state
    with no cells and the step budget the factor asks for. The leaky shape #996 reported gives
    `6` on this program under `go run` (the GoCore fixture `match_leaky`). -/
theorem w996_gocore_10 (g : St) (hc : g.cells = #[])
    (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs w996Ds).S * 32 ≤ g.steps) (N : Nat) (hN : N ≥ 200 * 9) :
    ∃ g', (evalExpr (buildCtx (progOf [] [("Shape", circCases)] w996Fs)) N pick996Env w996CallG).run.run g = (.ok (.int intTy 10), g') := by
  have hF := lowerProg_funRel w996_lowerProg
  have h := calls_correct w996Ds (buildCtx (progOf [] [("Shape", circCases)] w996Fs)) "main" 200 (progSigs w996Ds) hF (by omega) (fun _ => none) w996Call .int
    w996CallG w996_lowerC { pick996Core with steps := 32 } g pick996Env (empty_inv3 hF (fun S fs h => by simp [progSigs, structTable, w996Ds, w996Ds0] at h) g hc ht ho) hg 9 N hN
  obtain ⟨s', hspec⟩ := w996_spec_10
  rw [hspec] at h
  obtain ⟨w, g', hr, hkv, hu, -⟩ := h
  refine ⟨g', ?_⟩
  rw [hr]
  obtain ⟨hv, -⟩ := (kv_base rfl).1 hkv
  cases hv with
  | int _ _ => rfl
  | intU _ _ => exact absurd trivial (hu rfl)

/-! ## A guard that is not evaluated

  ```
  func gz(s Shape, z int) int = s match {
      case Empty() if 1 / z == 0 => 1
      case _ => 2
  }
  gz(Circle(3), 0)
  ```

  The `Empty()` arm has no binder, so the transformer joins its guard to the pattern's test:
  `if _tmp_1 && 1/z == 0`. On `Circle(3)` the test is false and Go's `&&` does not evaluate
  `1/z`, as galaspec does not evaluate a guard whose pattern missed: both give `2`, and
  neither panics on the division by zero. -/

def gzF : Spec.Func :=
  { name := "gz", params := [⟨"s", shapeT⟩, ⟨"z", intT⟩], defaults := [none, none], result := intT,
    body := .mtch (.name "s")
      [(.extract "Empty" [], some (.binary "==" (.binary "/" (.lit (.int 1)) (.name "z")) (.lit (.int 0))),
          .lit (.int 1)),
       (.wild, none, .lit (.int 2))] }

def gzDs : Spec.Decls := { shapeDs with funcs := shapeDs.funcs ++ [("gz", gzF)] }

/-- **`gz` as the gala CLI writes it**: the guard joined to the test with `&&`. -/
def gzBody : List Stmt :=
  [.block [asgE "_subj" (.ident "s"),
    .block [asgE "_tmp_1" (unapE "Empty"),
      .if_ none (.binary "&&" (.ident "_tmp_1") (.binary "==" (.binary "/" (.intLit 1) (.ident "z")) (.intLit 0)))
        [.ret [.intLit 1]] (some (.block [.ret [.intLit 2]]))]]]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
/-- **`gz` lowers to the CLI's Go.** -/
theorem gz_lowerFun : lowerFun 200 (progSigs gzDs) "gz" gzF = some gzBody := rfl

/-! ### `lowerProg` lowers the program -/

def gzFs : List (String × Sig × List Stmt) :=
  shapeFs ++ [("gz", lowerSigOf [("s", .sealed_ "Shape" shapeCases), ("z", .int)] .int, gzBody)]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
open Hoist in
theorem gz_lowerFuns : lowerFuns 200 gzDs = some gzFs := by
  have h1 : sigOf (structTable gzDs) (sealedTable gzDs) mkCircleF = some ([("r", .int)], .sealed_ "Shape" shapeCases) := by
    decide
  have h2 : sigOf (structTable gzDs) (sealedTable gzDs) circWF = some ([("s", .sealed_ "Shape" shapeCases)], .int) := by
    decide
  have h3 : sigOf (structTable gzDs) (sealedTable gzDs) gzF = some ([("s", .sealed_ "Shape" shapeCases), ("z", .int)], .int) := by decide
  have hl1 : lowerFun 200 (progSigs gzDs) "mkCircle" mkCircleF = some mkCircleBody := rfl
  have hl2 : lowerFun 200 (progSigs gzDs) "circW" circWF = some circWBody := rfl
  have hb : body3Ss gzBody = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers, mkNode, innerEffect, innerPanics,
      isNonzeroLit, isLit, isIdentE, gzBody, asgE, unapE]
  have hf : gzDs.funcs = [("mkCircle", mkCircleF), ("circW", circWF), ("gz", gzF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, h3, show (progSigs gzDs).st = structTable gzDs from rfl,
    show (progSigs gzDs).se = sealedTable gzDs from rfl, lowerOne, hl1, hl2, gz_lowerFun, mkCircle_body3, circW_body3,
    hb, gzFs, shapeFs]

theorem gz_sealedOK : sealedOK gzDs = true := by
  have hS := isLocalTypeName_lit (n := "Shape") (by simp [String.contains])
  have hC := isLocalTypeName_lit (n := "Circle") (by simp [String.contains])
  have hR := isLocalTypeName_lit (n := "Rect") (by simp [String.contains])
  have hE := isLocalTypeName_lit (n := "Empty") (by simp [String.contains])
  unfold sealedOK
  rw [show progSealeds gzDs = shapeSes from rfl]
  simp (config := { decide := true }) [shapeSes, shapeCases, hS, hC, hR, hE, declKeys, sealedKeys, tagName, kindNames,
    gzDs, shapeDs, mkCircleF, circWF, gzF, progStructs, slotsOf, addSlots, reservedNames, goPredeclared]

set_option maxHeartbeats 1000000 in
theorem gz_fitsAll : fitsAll [] shapeSes gzFs = true := by
  refine fitsAll_of (by simp [gzFs, shapeFs]) (by decide) fun M F hC hE hA hT hF => ?_
  have hFA := hF "Apply" (by decide)
  have hFU := hF "Unapply" (by decide)
  obtain ⟨k1, k2, k3, k4, k5, k6⟩ := shape_keys
  fits_eval [gzFs, shapeFs, shapeSes, shapeCases, mkCircleBody, circWBody, gzBody, asgE, unapE, mcallE, fgetE, hC, hE, hA, hT,
    hFA, hFU, k1, k2, k3, k4, k5, k6]

/-- **`lowerProg` lowers the program**: `Shape`'s declarations, `mkCircle`, `circW` and
    `gz`, beside the standard library's excerpt. -/
theorem gz_lowerProg : lowerProg 200 gzDs = some (progOf [] shapeSes gzFs) := by
  simp [lowerProg, show namesOK gzDs = true by decide, gz_sealedOK, gz_lowerFuns,
    show progSealeds gzDs = shapeSes from rfl, show progStructs gzDs = [] from rfl, gz_fitsAll]

def gzCall : Spec.Expr := .call (.name "gz") [.call (.name "Circle") [.lit (.int 3)], .lit (.int 0)]

def gzCallG : Expr := .call (.ident "gz") [.call (applyCallee "Circle") [.intLit 3] false, .intLit 0] false

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem gz_lowerC : lowerC 200 (progSigs gzDs) (fun _ => none) gzCall = some (.int, gzCallG) := by
  with_unfolding_all rfl

theorem gz_body (k : Nat) :
    ∃ t, (Spec.eval gzDs 8 gzF.body).run.run
        { pick996Core with steps := k + 4, locals := specFrame gzF.params [sv3, .int 0] } = (.ok (.int 2), t) := by
  simp only [gzF]
  rw [SpecRun.eval_mtch_run, tick_succ _ (k + 3) rfl]
  simp only
  rw [SpecRun.eval_name_run gzDs 6 "s" _ ⟨sv3, false⟩ rfl, tick_succ _ (k + 2) rfl]
  simp only [Spec.run_liftM]
  rw [show (Spec.deref sv3).run.run _ = (.ok sv3, _) from rfl]
  simp only
  rw [Spec.evalCases_nomatch _ _ _ _ _ _ _ _ rfl]
  rw [SpecRun.evalCases_noguard _ _ _ _ _ _ _ [] rfl]
  rw [lit_run gzDs 6 (k + 1) 2 (by decide) _ rfl]
  exact ⟨_, rfl⟩

theorem gz_resolve : Spec.resolve gzDs [] [] "gz" = .func gzF := by
  simp [Spec.resolve, Spec.lookupVar, Spec.lookup, gzDs, shapeDs, List.lookup]

/-- **galaspec's run of `gz(Circle(3), 0)` gives `2`**: the `Empty()` arm misses, so its guard
    `1 / z == 0` is not evaluated; the catch-all gives `2`. -/
theorem gz_spec_2 : ∃ s', (Spec.eval gzDs 9 gzCall).run.run { pick996Core with steps := 30 } =
    (.ok (.int 2), s') := by
  rw [gzCall, eval_call_run gzDs 8 29 "gz" _ gzF _ rfl gz_resolve, Spec.run_bind_eq]
  have hargs : (Spec.funcArgs gzDs 8 gzF [.call (.name "Circle") [.lit (.int 3)], .lit (.int 0)]).run.run
      { pick996Core with steps := 29 } = (.ok [sv3, .int 0], { pick996Core with steps := 26 }) := by
    rw [Spec.funcArgs.eq_def]
    rw [bindArgs_pos gzDs 8 _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl | rfl <;> rfl) rfl
      (by intro j hj; simp [gzF] at hj; rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl <;> exact ⟨_, rfl⟩)]
    rw [evalList_cons_run, circle3_run gzDs 27 rfl]
    simp only
    rw [evalList_cons_run, lit_run gzDs 7 26 0 (by decide) _ rfl]
    simp only
    rw [evalList_nil_run]
  rw [hargs]
  simp only
  obtain ⟨t, ht⟩ := gz_body 22
  refine ⟨{ t with locals := pick996Core.locals },
    callFunc_run gzDs 8 gzF _ _ ?_ .int (Or.inl rfl) rfl rfl (.ok (.int 2)) _ ?_ (by simp)⟩
  · intro p hp
    simp [gzF] at hp
    rcases hp with rfl | rfl
    · exact ⟨.sealed_ "Shape" shapeCases, Or.inr (Or.inr rfl), rfl⟩
    · exact ⟨.int, Or.inl rfl, rfl⟩
  · rw [runIn_res]
    have h8 : (Spec.eval gzDs 8 gzF.body).run.run
        { ({ pick996Core with steps := 26 } : Spec.St) with locals := specFrame gzF.params [sv3, .int 0] } =
        (.ok (.int 2), t) := ht
    rw [h8]

/-- **`gz(Circle(3), 0)` gives `2` in GoCore**, as in galaspec (`gz_spec_2`), in the context of
    the lowered program (`gz_lowerProg`): GoCore's `&&` leaves the guard's division unevaluated, so no panic. -/
theorem gz_gocore_2 (g : St) (hc : g.cells = #[])
    (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs gzDs).S * 30 ≤ g.steps) (N : Nat) (hN : N ≥ 200 * 9) :
    ∃ g', (evalExpr (buildCtx (progOf [] shapeSes gzFs)) N pick996Env gzCallG).run.run g = (.ok (.int intTy 2), g') := by
  have hF := lowerProg_funRel gz_lowerProg
  have h := calls_correct gzDs (buildCtx (progOf [] shapeSes gzFs)) "main" 200 (progSigs gzDs) hF (by omega) (fun _ => none) gzCall .int
    gzCallG gz_lowerC { pick996Core with steps := 30 } g pick996Env
    (empty_inv3 hF (fun S fs h => by simp [progSigs, structTable, gzDs, shapeDs] at h) g hc ht ho) hg 9 N hN
  obtain ⟨s', hspec⟩ := gz_spec_2
  rw [hspec] at h
  obtain ⟨w, g', hr, hkv, hu, -⟩ := h
  refine ⟨g', ?_⟩
  rw [hr]
  obtain ⟨hv, -⟩ := (kv_base rfl).1 hkv
  cases hv with
  | int _ _ => rfl
  | intU _ _ => exact absurd trivial (hu rfl)

end Gala.M5
