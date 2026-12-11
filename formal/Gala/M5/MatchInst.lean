/-
  # M5 step 4c1: a tail `match`, through the lowering

  ```
  func area(s Shape) int = s match {
      case Circle(r) => 3 * r * r
      case Rect(w, h) => w * h
      case _ => 0
  }
  ```

  `area` lowers to the Go the gala CLI writes for it (`area_lowerFun`): `_subj := s`, each
  arm's prefix (`Unapply`, `IsDefined`, `Value.Get`, `_ = ..`, the binders' reads) and its
  `if`, the catch-all as the last `else`.
-/
import Gala.M5.SealedInst
import Gala.M5.MatchDiv

namespace Gala.M5

open Gala.GoCore.Full

def mul (a b : Spec.Expr) : Spec.Expr := .binary "*" a b

def areaF : Spec.Func :=
  { name := "area", params := [⟨"s", shapeT⟩], defaults := [none], result := intT,
    body := .mtch (.name "s")
      [(.extract "Circle" [.name "r"], none, mul (mul (.lit (.int 3)) (.name "r")) (.name "r")),
       (.extract "Rect" [.name "w", .name "h"], none, mul (.name "w") (.name "h")),
       (.wild, none, .lit (.int 0))] }

def areaDs : Spec.Decls := { shapeDs with funcs := shapeDs.funcs ++ [("area", areaF)] }

/-! The expected text is written out independently of the lowering's helpers. -/

def asgE (x : String) (e : Expr) : Stmt := .assign ":=" [.ident x] [e]
def mcallE (x m : String) : Expr := .call (.selector (.ident x) m) [] false
def fgetE (x F : String) : Expr := .call (.selector (.selector (.ident x) F) "Get") [] false
def unapE (C : String) : Expr := .call (.selector (.composite (some (.ident C)) []) "Unapply") [.ident "_subj"] false

/-- **`area` as the gala CLI writes it** (temporaries numbered from `_tmp_1`, as the CLI does
    for the program's first `match`). -/
def areaBody : List Stmt :=
  [.block [asgE "_subj" (.ident "s"),
    .block [asgE "_tmp_1" (unapE "Circle"),
      asgE "_tmp_2" (mcallE "_tmp_1" "IsDefined"),
      asgE "_tmp_3" (fgetE "_tmp_1" "Value"),
      .assign "=" [.ident "_"] [.ident "_tmp_3"],
      asgE "_tmp_r" (.ident "_tmp_3"),
      .if_ none (.ident "_tmp_2") [asgE "r" (.ident "_tmp_r"),
          .ret [.binary "*" (.binary "*" (.intLit 3) (.ident "r")) (.ident "r")]]
        (some (.block [
          asgE "_tmp_4" (unapE "Rect"),
          asgE "_tmp_5" (mcallE "_tmp_4" "IsDefined"),
          asgE "_tmp_6" (fgetE "_tmp_4" "Value"),
          .assign "=" [.ident "_"] [.ident "_tmp_6"],
          asgE "_tmp_w" (fgetE "_tmp_6" "V1"),
          asgE "_tmp_h" (fgetE "_tmp_6" "V2"),
          .if_ none (.ident "_tmp_5") [asgE "w" (.ident "_tmp_w"), asgE "h" (.ident "_tmp_h"),
              .ret [.binary "*" (.ident "w") (.ident "h")]]
            (some (.block [.ret [.intLit 0]]))]))]]]

/-- The program's step factor: `12` per arm of its largest `match`, and one. -/
theorem area_S : (progSigs areaDs).S = 37 := by decide

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
/-- **`area` lowers to the CLI's Go.** -/
theorem area_lowerFun : lowerFun 200 (progSigs areaDs) "area" areaF = some areaBody := rfl

/-! ### `lowerProg` lowers the program -/

def areaFs : List (String × Sig × List Stmt) :=
  shapeFs ++ [("area", lowerSigOf [("s", .sealed_ "Shape" shapeCases)] .int, areaBody)]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
open Hoist in
theorem area_lowerFuns : lowerFuns 200 areaDs = some areaFs := by
  have h1 : sigOf (structTable areaDs) (sealedTable areaDs) mkCircleF = some ([("r", .int)], .sealed_ "Shape" shapeCases) := by
    decide
  have h2 : sigOf (structTable areaDs) (sealedTable areaDs) circWF = some ([("s", .sealed_ "Shape" shapeCases)], .int) := by
    decide
  have h3 : sigOf (structTable areaDs) (sealedTable areaDs) areaF = some ([("s", .sealed_ "Shape" shapeCases)], .int) := by decide
  have hl1 : lowerFun 200 (progSigs areaDs) "mkCircle" mkCircleF = some mkCircleBody := rfl
  have hl2 : lowerFun 200 (progSigs areaDs) "circW" circWF = some circWBody := rfl
  have hb : body3Ss areaBody = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers, isNonzeroLit, isLit, selT, isIdentE,
      methodRecv, areaBody, asgE, unapE, mcallE, fgetE]
  have hf : areaDs.funcs = [("mkCircle", mkCircleF), ("circW", circWF), ("area", areaF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, h3, show (progSigs areaDs).st = structTable areaDs from rfl,
    show (progSigs areaDs).se = sealedTable areaDs from rfl, lowerOne, hl1, hl2, area_lowerFun, mkCircle_body3, circW_body3,
    hb, areaFs, shapeFs]

theorem area_sealedOK : sealedOK areaDs = true := by
  have hS := isLocal_false "Shape" (by simp [String.contains])
  have hC := isLocal_false "Circle" (by simp [String.contains])
  have hR := isLocal_false "Rect" (by simp [String.contains])
  have hE := isLocal_false "Empty" (by simp [String.contains])
  unfold sealedOK
  rw [show progSealeds areaDs = shapeSes from rfl]
  simp (config := { decide := true }) [shapeSes, shapeCases, hS, hC, hR, hE, declKeys, sealedKeys, tagName, kindNames,
    areaDs, shapeDs, mkCircleF, circWF, areaF, progStructs, slotsOf, addSlots, reservedNames, goPredeclared]

set_option maxHeartbeats 1000000 in
theorem area_fitsAll : fitsAll [] shapeSes areaFs = true := by
  refine fitsAll_of (by simp [areaFs, shapeFs]) (by decide) fun M F hC hE hA hT hF => ?_
  have hFA := hF "Apply" (by decide)
  have hFU := hF "Unapply" (by decide)
  obtain ⟨k1, k2, k3, k4, k5, k6⟩ := shape_keys
  fits_eval [areaFs, shapeFs, shapeSes, shapeCases, mkCircleBody, circWBody, areaBody, asgE, unapE, mcallE, fgetE, hC, hE, hA, hT,
    hFA, hFU, k1, k2, k3, k4, k5, k6]

/-- **`lowerProg` lowers the program**: `Shape`'s declarations, `mkCircle`, `circW` and
    `area`, beside the standard library's excerpt. -/
theorem area_lowerProg : lowerProg 200 areaDs = some (progOf [] shapeSes areaFs) := by
  simp [lowerProg, show namesOK areaDs = true by decide, area_sealedOK, withFmt_lowerFuns area_lowerFuns (by decide),
    show progSealeds areaDs = shapeSes from rfl, show progStructs areaDs = [] from rfl, area_fitsAll]

/-! ## #996's scoping, through the theorems

  ```
  func pick(s Shape, r int) int = s match {
      case Rect(r, _) => r
      case Circle(side) => side + r
      case _ => 0
  }
  pick(Circle(3), 7)
  ```

  The guard-free form of #996's program (its guarded original comes with step 4c2's
  guards): the `Rect` arm misses, and its binder `r` must not hide the parameter `r` in the
  `Circle` arm. The lowering reads the binder's field into `_tmp_r` on the miss too, but
  binds `r` only inside the arm's `if`, so the `Circle` arm reads the parameter: `3 + 7 = 10`
  on both sides. A leaky lowering binding `r` before the test would read the zero pair's
  `V1`, `0`, and give `3`: #996's 3-versus-10. -/

def pick996F : Spec.Func :=
  { name := "pick", params := [⟨"s", shapeT⟩, ⟨"r", intT⟩], defaults := [none, none], result := intT,
    body := .mtch (.name "s")
      [(.extract "Rect" [.name "r", .wild], none, .name "r"),
       (.extract "Circle" [.name "side"], none, .binary "+" (.name "side") (.name "r")),
       (.wild, none, .lit (.int 0))] }

def pick996Ds : Spec.Decls := { shapeDs with funcs := shapeDs.funcs ++ [("pick", pick996F)] }

def pick996Call : Spec.Expr := .call (.name "pick") [.call (.name "Circle") [.lit (.int 3)], .lit (.int 7)]

def pick996CallG : Expr := .call (.ident "pick") [.call (applyCallee "Circle") [.intLit 3] false, .intLit 7] false

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem pick996_lowerC : lowerC 200 (progSigs pick996Ds) (fun _ => none) pick996Call = some (.int, pick996CallG) := by
  with_unfolding_all rfl

def pick996Core : Spec.Core := { locals := [], globals := [], out := "" }
def pick996Env : Env := { pkg := "main", file := 0 }

/-- The state relation at a call from an empty frame, in any context meeting `FunRel` for a
    program with no struct. -/
theorem empty_inv3 {K : Nat} {cx : Ctx} {ds : Spec.Decls} (hF : FunRel K (progSigs ds) ds cx "main")
    (hst : ∀ S fs, (progSigs ds).st S = some fs → False) (g : St)
    (hc : g.cells = #[]) (ht : g.types = #[]) (ho : g.out = "") :
    Inv3 cx "main" (progSigs ds) (fun _ => none) pick996Core g pick996Env := by
  obtain ⟨p, hpk, hobjs, -⟩ := hF.pkg
  refine ⟨⟨(fun _ _ h => by cases h), ho.symm, ?_⟩, rfl, rfl, fun x _ => ⟨rfl, fun _ => by simp [pick996Env, Env.lookup]⟩,
    fun _ _ => rfl, by simp [hc, ht], fun S fs h => (hst S fs h).elim, fun h => by cases h⟩
  refine ⟨rfl, fun x hx => ?_⟩
  have ho : p.objs.get? x = none := hobjs x (by simp only [List.mem_cons] at hx ⊢; rcases hx with h | h | h <;> simp_all)
  have hexp : exported x = false := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> decide
  exact ⟨by simp [pick996Env, Env.lookup], p, hpk, ho, nameOwner_none _ pick996Env x p hpk ho hexp⟩

/-! ### galaspec's run of the call

Proved step by step: `eval` is well-founded (lexicographic on depth), so the kernel does not
reduce it, and each step goes through an unfolding lemma. -/

def sv3 : Spec.Val := .sealed "Shape" "Circle" [.int 3]
def pickL : Spec.Env := specFrame pick996F.params [sv3, .int 7]

theorem pick_rect_miss (c : Spec.Core) :
    ((Spec.matchPat pick996Ds c.locals c.globals (.extract "Rect" [.name "r", .wild]) sv3).run.run c).1 = .ok none := by
  rfl

theorem pick_circle_hit (c : Spec.Core) (hc : c.locals = pickL) :
    ((Spec.matchPat pick996Ds c.locals c.globals (.extract "Circle" [.name "side"]) sv3).run.run c).1 =
      .ok (some [("side", .int 3)]) := by
  rw [hc]; rfl

theorem pick_body (k : Nat) :
    ∃ t, (Spec.eval pick996Ds 8 pick996F.body).run.run { pick996Core with steps := k + 10, locals := pickL } =
      (.ok (.int 10), t) := by
  simp only [pick996F]
  rw [SpecRun.eval_mtch_run, tick_succ _ (k + 9) rfl]
  simp only
  rw [SpecRun.eval_name_run pick996Ds 6 "s" _ ⟨sv3, false⟩ rfl, tick_succ _ (k + 8) rfl]
  simp only [Spec.run_liftM]
  rw [show (Spec.deref sv3).run.run _ = (.ok sv3, _) from rfl]
  simp only
  rw [Spec.evalCases_nomatch _ _ _ _ _ _ _ _ (pick_rect_miss _)]
  rw [SpecRun.evalCases_noguard _ _ _ _ _ _ _ [("side", .int 3)] (pick_circle_hit _ rfl)]
  rw [SpecRun.eval_binary_run pick996Ds 6 "+" _ _ _ (by decide) (by decide), tick_succ _ (k + 7) rfl]
  simp only [Spec.run_bind_eq]
  rw [SpecRun.eval_name_run pick996Ds 5 "side" _ ⟨.int 3, false⟩ rfl, tick_succ _ (k + 6) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 3)).run.run c = (.ok (.int 3), c) from fun _ => rfl]
  simp only
  rw [SpecRun.eval_name_run pick996Ds 5 "r" _ ⟨.int 7, false⟩ rfl, tick_succ _ (k + 5) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 7)).run.run c = (.ok (.int 7), c) from fun _ => rfl]
  simp only
  rw [show ∀ c : Spec.Core, (Spec.binop "+" (.int 3) (.int 7)).run.run c = (.ok (.int 10), c)
    from fun _ => rfl]
  exact ⟨_, rfl⟩


/-- An integer literal in range, one step. -/
theorem lit_run (ds : Spec.Decls) (d k : Nat) (c : Int) (hc : -9223372036854775808 ≤ c ∧ c ≤ 9223372036854775807)
    (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.lit (.int c))).run.run s = (.ok (.int c), { s with steps := k }) := by
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_succ s k hs, Spec.run_liftM, Spec.intLit, minInt_eq, maxInt_eq, hc]
  rfl

/-- `Circle(3)`, in any program whose `Circle` is the case of one `int` field `R` of `Shape`. -/
theorem circle3_run (ds : Spec.Decls) (k : Nat)
    (hres : Spec.resolve ds [] [] "Circle" =
      .variant "Shape" ⟨"Circle", false, [{ name := "R", type := intT, mutable := false }]⟩) :
    (Spec.eval ds 8 (.call (.name "Circle") [.lit (.int 3)])).run.run { pick996Core with steps := k + 2 } =
      (.ok sv3, { pick996Core with steps := k }) := by
  rw [eval_variant_run ds 7 (k + 1) "Circle" "Shape" ⟨"Circle", false, [{ name := "R", type := intT, mutable := false }]⟩
    _ _ rfl hres]
  rw [Spec.run_bind_eq, show (Spec.fieldArgs ds 7 _ [.lit (.int 3)]).run.run { pick996Core with steps := k + 1 } =
      (Spec.evalList ds 7 [.lit (.int 3)]).run.run { pick996Core with steps := k + 1 } from by
    rw [Spec.fieldArgs.eq_def]
    exact bindArgs_posF ds 7 _ _ _ true _ (by intro x hx; simp at hx; subst hx; rfl) rfl
      (by intro j hj; simp at hj; subst hj; exact ⟨"int", rfl⟩) _]
  rw [evalList_cons_run, lit_run ds 6 k 3 (by decide) _ rfl]
  simp only
  rw [evalList_nil_run]
  rfl

theorem pick_resolve : Spec.resolve pick996Ds [] [] "pick" = .func pick996F := by
  simp [Spec.resolve, Spec.lookupVar, Spec.lookup, pick996Ds, shapeDs, List.lookup]

/-- **galaspec's run of `pick(Circle(3), 7)` gives `10`**: the `Rect` arm misses, the `Circle`
    arm binds `side = 3` and reads the parameter `r = 7`. Proved through the unfolding lemmas,
    not `rfl` or `decide`: galaspec's `eval` block is well-founded (lexicographic on depth), so
    the kernel does not reduce it. -/
theorem pick_spec_10 : ∃ s', (Spec.eval pick996Ds 9 pick996Call).run.run { pick996Core with steps := 30 } =
    (.ok (.int 10), s') := by
  rw [pick996Call, eval_call_run pick996Ds 8 29 "pick" _ pick996F _ rfl pick_resolve, Spec.run_bind_eq]
  have hargs : (Spec.funcArgs pick996Ds 8 pick996F [.call (.name "Circle") [.lit (.int 3)], .lit (.int 7)]).run.run
      { pick996Core with steps := 29 } = (.ok [sv3, .int 7], { pick996Core with steps := 26 }) := by
    rw [Spec.funcArgs.eq_def]
    rw [bindArgs_pos pick996Ds 8 _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl | rfl <;> rfl) rfl
      (by intro j hj; simp [pick996F] at hj; rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl <;> exact ⟨_, rfl⟩)]
    rw [evalList_cons_run, circle3_run pick996Ds 27 rfl]
    simp only
    rw [evalList_cons_run, lit_run pick996Ds 7 26 7 (by decide) _ rfl]
    simp only
    rw [evalList_nil_run]
  rw [hargs]
  simp only
  obtain ⟨t, ht⟩ := pick_body 16
  refine ⟨{ t with locals := pick996Core.locals },
    callFunc_run pick996Ds 8 pick996F _ _ ?_ .int (Or.inl rfl) rfl rfl (.ok (.int 10)) _ ?_ (by simp)⟩
  · intro p hp
    simp [pick996F] at hp
    rcases hp with rfl | rfl
    · exact ⟨.sealed_ "Shape" shapeCases, Or.inr (Or.inr rfl), rfl⟩
    · exact ⟨.int, Or.inl rfl, rfl⟩
  · rw [runIn_res]
    have h8 : (Spec.eval pick996Ds 8 pick996F.body).run.run
        { ({ pick996Core with steps := 26 } : Spec.St) with locals := specFrame pick996F.params [sv3, .int 7] } =
        (.ok (.int 10), t) := ht
    rw [h8]

/-- **`pick`'s lowering**, in the shape the gala CLI writes (`area`'s): the `Rect` arm reads its binder's field, `V1`,
    into `_tmp_r` before its test, and binds `r` only inside its `if`. -/
def pickBody : List Stmt :=
  [.block [asgE "_subj" (.ident "s"),
    .block [asgE "_tmp_1" (unapE "Rect"),
      asgE "_tmp_2" (mcallE "_tmp_1" "IsDefined"),
      asgE "_tmp_3" (fgetE "_tmp_1" "Value"),
      .assign "=" [.ident "_"] [.ident "_tmp_3"],
      asgE "_tmp_r" (fgetE "_tmp_3" "V1"),
      .if_ none (.ident "_tmp_2") [asgE "r" (.ident "_tmp_r"), .ret [.ident "r"]]
        (some (.block [
          asgE "_tmp_4" (unapE "Circle"),
          asgE "_tmp_5" (mcallE "_tmp_4" "IsDefined"),
          asgE "_tmp_6" (fgetE "_tmp_4" "Value"),
          .assign "=" [.ident "_"] [.ident "_tmp_6"],
          asgE "_tmp_side" (.ident "_tmp_6"),
          .if_ none (.ident "_tmp_5") [asgE "side" (.ident "_tmp_side"),
              .ret [.binary "+" (.ident "side") (.ident "r")]]
            (some (.block [.ret [.intLit 0]]))]))]]]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
/-- **`pick` lowers to `pickBody`.** -/
theorem pick_lowerFun : lowerFun 200 (progSigs pick996Ds) "pick" pick996F = some pickBody := rfl

/-! ### `lowerProg` lowers the program -/

def pickFs : List (String × Sig × List Stmt) :=
  shapeFs ++ [("pick", lowerSigOf [("s", .sealed_ "Shape" shapeCases), ("r", .int)] .int, pickBody)]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
open Hoist in
theorem pick_lowerFuns : lowerFuns 200 pick996Ds = some pickFs := by
  have h1 : sigOf (structTable pick996Ds) (sealedTable pick996Ds) mkCircleF = some ([("r", .int)], .sealed_ "Shape" shapeCases) := by
    decide
  have h2 : sigOf (structTable pick996Ds) (sealedTable pick996Ds) circWF = some ([("s", .sealed_ "Shape" shapeCases)], .int) := by
    decide
  have h3 : sigOf (structTable pick996Ds) (sealedTable pick996Ds) pick996F = some ([("s", .sealed_ "Shape" shapeCases), ("r", .int)], .int) := by decide
  have hl1 : lowerFun 200 (progSigs pick996Ds) "mkCircle" mkCircleF = some mkCircleBody := rfl
  have hl2 : lowerFun 200 (progSigs pick996Ds) "circW" circWF = some circWBody := rfl
  have hb : body3Ss pickBody = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers, isNonzeroLit, isLit, selT, isIdentE,
      methodRecv, pickBody, asgE, unapE, mcallE, fgetE]
  have hf : pick996Ds.funcs = [("mkCircle", mkCircleF), ("circW", circWF), ("pick", pick996F)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, h3, show (progSigs pick996Ds).st = structTable pick996Ds from rfl,
    show (progSigs pick996Ds).se = sealedTable pick996Ds from rfl, lowerOne, hl1, hl2, pick_lowerFun, mkCircle_body3, circW_body3,
    hb, pickFs, shapeFs]

theorem pick_sealedOK : sealedOK pick996Ds = true := by
  have hS := isLocal_false "Shape" (by simp [String.contains])
  have hC := isLocal_false "Circle" (by simp [String.contains])
  have hR := isLocal_false "Rect" (by simp [String.contains])
  have hE := isLocal_false "Empty" (by simp [String.contains])
  unfold sealedOK
  rw [show progSealeds pick996Ds = shapeSes from rfl]
  simp (config := { decide := true }) [shapeSes, shapeCases, hS, hC, hR, hE, declKeys, sealedKeys, tagName, kindNames,
    pick996Ds, shapeDs, mkCircleF, circWF, pick996F, progStructs, slotsOf, addSlots, reservedNames, goPredeclared]

set_option maxHeartbeats 1000000 in
theorem pick_fitsAll : fitsAll [] shapeSes pickFs = true := by
  refine fitsAll_of (by simp [pickFs, shapeFs]) (by decide) fun M F hC hE hA hT hF => ?_
  have hFA := hF "Apply" (by decide)
  have hFU := hF "Unapply" (by decide)
  obtain ⟨k1, k2, k3, k4, k5, k6⟩ := shape_keys
  fits_eval [pickFs, shapeFs, shapeSes, shapeCases, mkCircleBody, circWBody, pickBody, asgE, unapE, mcallE, fgetE, hC, hE, hA, hT,
    hFA, hFU, k1, k2, k3, k4, k5, k6]

/-- **`lowerProg` lowers the program**: `Shape`'s declarations, `mkCircle`, `circW` and
    `pick`, beside the standard library's excerpt. -/
theorem pick_lowerProg : lowerProg 200 pick996Ds = some (progOf [] shapeSes pickFs) := by
  simp [lowerProg, show namesOK pick996Ds = true by decide, pick_sealedOK, withFmt_lowerFuns pick_lowerFuns (by decide),
    show progSealeds pick996Ds = shapeSes from rfl, show progStructs pick996Ds = [] from rfl, pick_fitsAll]

/-- **`pick(Circle(3), 7)` gives `10` in GoCore**, as in galaspec (`pick_spec_10`):
    `calls_correct`, in the context of the lowered program (`pick_lowerProg`), from any state
    with no cells and the step budget the factor asks for. -/
theorem pick_gocore_10 (g : St) (hc : g.cells = #[])
    (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs pick996Ds).S * 30 ≤ g.steps) (N : Nat) (hN : N ≥ 200 * 9) :
    ∃ g', (evalExpr (buildCtx (progOf [] shapeSes pickFs)) N pick996Env pick996CallG).run.run g = (.ok (.int intTy 10), g') := by
  have hF := lowerProg_funRelF pick_lowerProg
  have h := calls_correct pick996Ds (buildCtx (progOf [] shapeSes pickFs)) "main" 200 (progSigs pick996Ds) hF (by omega) (fun _ => none) pick996Call .int
    pick996CallG pick996_lowerC { pick996Core with steps := 30 } g pick996Env (empty_inv3 hF (fun S fs h => by simp [progSigs, structTable, pick996Ds, shapeDs] at h) g hc ht ho) hg 9 N hN
  obtain ⟨s', hspec⟩ := pick_spec_10
  rw [hspec] at h
  obtain ⟨w, g', hr, hkv, hu, -⟩ := h
  refine ⟨g', ?_⟩
  rw [hr]
  obtain ⟨hv, -⟩ := (kv_base rfl).1 hkv
  cases hv with
  | int _ _ => rfl
  | intU _ _ => exact absurd trivial (hu rfl)

end Gala.M5
