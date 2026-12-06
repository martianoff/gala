/-
  # M5 step 4c2b: a `match` on an `int`, a `bool` or a `string`, through the theorems

  Four functions, each lowered to the gala CLI's Go exactly (`*_lowerFun`, by `rfl`):

  ```
  func name(n int) string = n match {      // literals: `if _subj == 0 {..} else if _subj == 1 {..} else {..}`
      case 0 => "zero"
      case 1 => "one"
      case _ => "other"
  }
  func size(n int) string = n match {      // a guarded `_`: `else if true && n < 10 {..}`
      case 0 => "empty"
      case _ if n < 10 => "small"
      case _ => "large"
  }
  func bl(b bool) int = b match {          // a `bool`'s two literals: `else { panic("unreachable") }`
      case false => 0
      case true => 1
  }
  func pz(z int, flag bool) int = (1 / z) match {   // no arm reads the subject: `_ = (1 / z)`
      case _ if flag => 1
      case _ => 2
  }
  ```

  `pz` evaluates its subject though no arm reads it, as galaspec does: `pz(0, true)` panics
  with Go's division text on both sides (`pz_spec_panic`, `pz_gocore_panic`), and `pz(5, true)`
  gives `1` on both (`pz_spec_1`, `pz_gocore_1`). And a literal's test, `_subj == lit`, on a
  negative `int` (Go's `-` of the magnitude) and on a string with a character outside ASCII
  (`litTest_neg`, `litTest_str`).
-/
import Gala.M5.GuardInst
import Gala.M5.LitDiv

namespace Gala.M5

open Gala.GoCore.Full

def strT : Option Spec.Ty := some (.name "string")
def boolT : Option Spec.Ty := some (.name "bool")

def nameF : Spec.Func :=
  { name := "name", params := [⟨"n", intT⟩], defaults := [none], result := strT,
    body := .mtch (.name "n")
      [(.lit (.int 0), none, .lit (.str "zero")), (.lit (.int 1), none, .lit (.str "one")),
       (.wild, none, .lit (.str "other"))] }

def sizeF : Spec.Func :=
  { name := "size", params := [⟨"n", intT⟩], defaults := [none], result := strT,
    body := .mtch (.name "n")
      [(.lit (.int 0), none, .lit (.str "empty")),
       (.wild, some (.binary "<" (.name "n") (.lit (.int 10))), .lit (.str "small")),
       (.wild, none, .lit (.str "large"))] }

def blF : Spec.Func :=
  { name := "bl", params := [⟨"b", boolT⟩], defaults := [none], result := intT,
    body := .mtch (.name "b") [(.lit (.bool false), none, .lit (.int 0)), (.lit (.bool true), none, .lit (.int 1))] }

def pzF : Spec.Func :=
  { name := "pz", params := [⟨"z", intT⟩, ⟨"flag", boolT⟩], defaults := [none, none], result := intT,
    body := .mtch (.paren (.binary "/" (.lit (.int 1)) (.name "z")))
      [(.wild, some (.name "flag"), .lit (.int 1)), (.wild, none, .lit (.int 2))] }

def litDs : Spec.Decls :=
  { funcs := [("name", nameF), ("size", sizeF), ("bl", blF), ("pz", pzF)], structs := [], shorthands := [],
    sealeds := [], unsupported := [] }

def eqSubj (e : Expr) : Expr := .binary "==" (.ident subjName) e

/-- **`name` as the gala CLI writes it**: each literal arm a clause, the next hung as `else if`. -/
def nameBody : List Stmt :=
  [.block [asgE "_subj" (.ident "n"),
    .if_ none (eqSubj (.intLit 0)) [.ret [.strLit "zero"]]
      (some (.if_ none (eqSubj (.intLit 1)) [.ret [.strLit "one"]]
        (some (.block [.ret [.strLit "other"]]))))]]

/-- **`size` as the gala CLI writes it**: the guarded `_`'s test is `true && n < 10`. -/
def sizeBody : List Stmt :=
  [.block [asgE "_subj" (.ident "n"),
    .if_ none (eqSubj (.intLit 0)) [.ret [.strLit "empty"]]
      (some (.if_ none (.binary "&&" (.ident "true") (.binary "<" (.ident "n") (.intLit 10))) [.ret [.strLit "small"]]
        (some (.block [.ret [.strLit "large"]]))))]]

/-- **`bl` as the gala CLI writes it**: the two literals cover a `bool`; the `panic` is unreachable. -/
def blBody : List Stmt :=
  [.block [asgE "_subj" (.ident "b"),
    .if_ none (eqSubj (.ident "false")) [.ret [.intLit 0]]
      (some (.if_ none (eqSubj (.ident "true")) [.ret [.intLit 1]]
        (some (.block [.expr (.call (.ident "panic") [.strLit "unreachable"] false)]))))]]

/-- **`pz` as the gala CLI writes it**: no arm reads the subject, so it is discarded, `_ = (1 / z)`,
    still evaluated. -/
def pzBody : List Stmt :=
  [.block [.assign "=" [.ident "_"] [.paren (.binary "/" (.intLit 1) (.ident "z"))],
    .if_ none (.binary "&&" (.ident "true") (.ident "flag")) [.ret [.intLit 1]]
      (some (.block [.ret [.intLit 2]]))]]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem name_lowerFun : lowerFun 200 (progSigs litDs) "name" nameF = some nameBody := rfl

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem size_lowerFun : lowerFun 200 (progSigs litDs) "size" sizeF = some sizeBody := rfl

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem bl_lowerFun : lowerFun 200 (progSigs litDs) "bl" blF = some blBody := rfl

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem pz_lowerFun : lowerFun 200 (progSigs litDs) "pz" pzF = some pzBody := rfl

/-! ### `lowerProg` lowers the program -/

def litFs : List (String × Sig × List Stmt) :=
  [("name", lowerSigOf [("n", .int)] .str, nameBody), ("size", lowerSigOf [("n", .int)] .str, sizeBody),
   ("bl", lowerSigOf [("b", .bool)] .int, blBody), ("pz", lowerSigOf [("z", .int), ("flag", .bool)] .int, pzBody)]

set_option maxRecDepth 20000 in
open Hoist in
theorem lit_lowerFuns : lowerFuns 200 litDs = some litFs := by
  have h1 : sigOf (structTable litDs) (sealedTable litDs) nameF = some ([("n", .int)], .str) := by decide
  have h2 : sigOf (structTable litDs) (sealedTable litDs) sizeF = some ([("n", .int)], .str) := by decide
  have h3 : sigOf (structTable litDs) (sealedTable litDs) blF = some ([("b", .bool)], .int) := by decide
  have h4 : sigOf (structTable litDs) (sealedTable litDs) pzF = some ([("z", .int), ("flag", .bool)], .int) := by decide
  have hb : body3Ss nameBody = true ∧ body3Ss sizeBody = true ∧ body3Ss blBody = true ∧ body3Ss pzBody = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers, mkNode, innerEffect, innerPanics,
      isNonzeroLit, isLit, isIdentE, asgE, eqSubj, subjName, nameBody, sizeBody, blBody, pzBody]
  have hf : litDs.funcs = [("name", nameF), ("size", sizeF), ("bl", blF), ("pz", pzF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, h2, h3, h4, show (progSigs litDs).st = structTable litDs from rfl,
    show (progSigs litDs).se = sealedTable litDs from rfl, lowerOne, name_lowerFun, size_lowerFun, bl_lowerFun,
    pz_lowerFun, hb, litFs]

set_option maxHeartbeats 1000000 in
theorem lit_fitsAll : fitsAll [] [] litFs = true := by
  refine fitsAll_of (by simp [litFs]) (by decide) fun M F hC hE hA hT _ => ?_
  fits_eval [litFs, nameBody, sizeBody, blBody, pzBody, asgE, eqSubj, subjName, hC, hE, hA, hT]

/-- **`lowerProg` lowers the program**: its four functions, no standard library. -/
theorem lit_lowerProg : lowerProg 200 litDs = some (progOf [] [] litFs) := by
  simp [lowerProg, show namesOK litDs = true by decide, show sealedOK litDs = true by decide, withFmt_lowerFuns lit_lowerFuns (by decide),
    show progSealeds litDs = [] from rfl, show progStructs litDs = [] from rfl, lit_fitsAll]

/-! ## `pz`: a subject no arm reads is still evaluated -/

def pzCall (z : Int) : Spec.Expr := .call (.name "pz") [.lit (.int z), .lit (.bool true)]

def pzCallG (z : Int) : Expr := .call (.ident "pz") [.intLit z, .ident "true"] false

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem pz_lowerC0 : lowerC 200 (progSigs litDs) (fun _ => none) (pzCall 0) = some (.int, pzCallG 0) := by
  with_unfolding_all rfl

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem pz_lowerC5 : lowerC 200 (progSigs litDs) (fun _ => none) (pzCall 5) = some (.int, pzCallG 5) := by
  with_unfolding_all rfl

/-- `pz`'s body from the frame `z = 5, flag = true`: `1 / 5`, then the guarded `_`, whose guard
    holds. -/
theorem pz_body5 (k : Nat) :
    ∃ t, (Spec.eval litDs 8 pzF.body).run.run
        { pick996Core with steps := k + 8, locals := specFrame pzF.params [.int 5, .bool true] } = (.ok (.int 1), t) := by
  simp only [pzF]
  rw [SpecRun.eval_mtch_run, tick_succ _ (k + 7) rfl]
  simp only
  rw [eval_paren_run litDs 6 (k + 6) _ _ rfl, eval_binary_run litDs 5 (k + 5) "/" _ _ _ rfl (by decide) (by decide)]
  simp only [Spec.run_bind_eq]
  rw [lit_run litDs 4 (k + 4) 1 (by decide) _ rfl]
  simp only
  rw [SpecRun.eval_name_run litDs 4 "z" _ ⟨.int 5, false⟩ rfl, tick_succ _ (k + 3) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 5)).run.run c = (.ok (.int 5), c) from fun _ => rfl]
  simp only
  rw [show ∀ c : Spec.Core, (Spec.binop "/" (.int 1) (.int 5)).run.run c = (.ok (.int 0), c) from fun _ => rfl]
  simp only
  rw [SpecRun.evalCases_guard litDs 7 _ _ _ _ _ _ [] rfl]
  rw [SpecRun.eval_name_run litDs 6 "flag" _ ⟨.bool true, false⟩ rfl, tick_succ _ (k + 2) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.bool true)).run.run c = (.ok (.bool true), c) from fun _ => rfl]
  simp only
  rw [lit_run litDs 6 (k + 1) 1 (by decide) _ rfl]
  exact ⟨_, rfl⟩

/-- `pz`'s body from the frame `z = 0, flag = true`: `1 / 0` panics before any arm. -/
theorem pz_body0 (k : Nat) :
    ∃ t, (Spec.eval litDs 8 pzF.body).run.run
        { pick996Core with steps := k + 8, locals := specFrame pzF.params [.int 0, .bool true] } =
      (.error (.panic .divide "runtime error: integer divide by zero"), t) := by
  simp only [pzF]
  rw [SpecRun.eval_mtch_run, tick_succ _ (k + 7) rfl]
  simp only
  rw [eval_paren_run litDs 6 (k + 6) _ _ rfl, eval_binary_run litDs 5 (k + 5) "/" _ _ _ rfl (by decide) (by decide)]
  simp only [Spec.run_bind_eq]
  rw [lit_run litDs 4 (k + 4) 1 (by decide) _ rfl]
  simp only
  rw [SpecRun.eval_name_run litDs 4 "z" _ ⟨.int 0, false⟩ rfl, tick_succ _ (k + 3) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.int 0)).run.run c = (.ok (.int 0), c) from fun _ => rfl]
  simp only
  rw [show ∀ c : Spec.Core, (Spec.binop "/" (.int 1) (.int 0)).run.run c =
    (.error (.panic .divide "runtime error: integer divide by zero"), c) from fun _ => rfl]
  exact ⟨_, rfl⟩

theorem pz_resolve : Spec.resolve litDs [] [] "pz" = .func pzF := by
  simp [Spec.resolve, Spec.lookupVar, Spec.lookup, litDs, List.lookup]

theorem pz_args (z : Int) (hz : -9223372036854775808 ≤ z ∧ z ≤ 9223372036854775807) :
    (Spec.funcArgs litDs 8 pzF [.lit (.int z), .lit (.bool true)]).run.run { pick996Core with steps := 29 } =
      (.ok [.int z, .bool true], { pick996Core with steps := 27 }) := by
  rw [Spec.funcArgs.eq_def]
  rw [bindArgs_pos litDs 8 _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl | rfl <;> rfl) rfl
    (by intro j hj; simp [pzF] at hj; rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl <;> exact ⟨_, rfl⟩)]
  rw [evalList_cons_run, lit_run litDs 7 28 z hz _ rfl]
  simp only
  rw [evalList_cons_run, SpecRun.eval_lit_bool_run, tick_succ _ 27 rfl]
  simp only
  rw [evalList_nil_run]

theorem pz_params : ∀ p ∈ pzF.params, ∃ k, SpecK litDs k ∧ p.type = some (.name (kindName k)) := by
  intro p hp
  simp [pzF] at hp
  rcases hp with rfl | rfl
  · exact ⟨.int, Or.inl rfl, rfl⟩
  · exact ⟨.bool, Or.inl rfl, rfl⟩

/-- **galaspec's run of `pz(5, true)` gives `1`.** -/
theorem pz_spec_1 : ∃ s', (Spec.eval litDs 9 (pzCall 5)).run.run { pick996Core with steps := 30 } = (.ok (.int 1), s') := by
  rw [pzCall, eval_call_run litDs 8 29 "pz" _ pzF _ rfl pz_resolve, Spec.run_bind_eq, pz_args 5 (by decide)]
  simp only
  obtain ⟨t, ht⟩ := pz_body5 19
  refine ⟨{ t with locals := pick996Core.locals },
    callFunc_run litDs 8 pzF _ _ pz_params .int (Or.inl rfl) rfl rfl (.ok (.int 1)) _ ?_ (by simp)⟩
  rw [runIn_res]
  have h8 : (Spec.eval litDs 8 pzF.body).run.run
      { ({ pick996Core with steps := 27 } : Spec.St) with locals := specFrame pzF.params [.int 5, .bool true] } =
      (.ok (.int 1), t) := ht
  rw [h8]

/-- **galaspec's run of `pz(0, true)` panics** on the division of its subject, though no arm
    reads the subject. -/
theorem pz_spec_panic : ∃ s', (Spec.eval litDs 9 (pzCall 0)).run.run { pick996Core with steps := 30 } =
    (.error (.panic .divide "runtime error: integer divide by zero"), s') := by
  rw [pzCall, eval_call_run litDs 8 29 "pz" _ pzF _ rfl pz_resolve, Spec.run_bind_eq, pz_args 0 (by decide)]
  simp only
  obtain ⟨t, ht⟩ := pz_body0 19
  refine ⟨t, callFunc_run litDs 8 pzF _ _ pz_params .int (Or.inl rfl) rfl rfl _ _ ?_ (by simp)⟩
  rw [runIn_res]
  have h8 : (Spec.eval litDs 8 pzF.body).run.run
      { ({ pick996Core with steps := 27 } : Spec.St) with locals := specFrame pzF.params [.int 0, .bool true] } =
      (.error (.panic .divide "runtime error: integer divide by zero"), t) := ht
  rw [h8]

/-- **`pz(5, true)` gives `1` in GoCore**, as in galaspec (`pz_spec_1`), in the context of
    the lowered program (`lit_lowerProg`). -/
theorem pz_gocore_1 (g : St) (hc : g.cells = #[])
    (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs litDs).S * 30 ≤ g.steps) (N : Nat) (hN : N ≥ 200 * 9) :
    ∃ g', (evalExpr (buildCtx (progOf [] [] litFs)) N pick996Env (pzCallG 5)).run.run g = (.ok (.int intTy 1), g') := by
  have hF := lowerProg_funRelF lit_lowerProg
  have h := calls_correct litDs (buildCtx (progOf [] [] litFs)) "main" 200 (progSigs litDs) hF (by omega) (fun _ => none) (pzCall 5) .int
    (pzCallG 5) pz_lowerC5 { pick996Core with steps := 30 } g pick996Env
    (empty_inv3 hF (fun S fs h => by simp [progSigs, structTable, litDs] at h) g hc ht ho) hg 9 N hN
  obtain ⟨s', hspec⟩ := pz_spec_1
  rw [hspec] at h
  obtain ⟨w, g', hr, hkv, hu, -⟩ := h
  refine ⟨g', ?_⟩
  rw [hr]
  obtain ⟨hv, -⟩ := (kv_base rfl).1 hkv
  cases hv with
  | int _ _ => rfl
  | intU _ _ => exact absurd trivial (hu rfl)

/-- **`pz(0, true)` panics in GoCore with Go's division text**, as galaspec does
    (`pz_spec_panic`), in the context of the lowered program (`lit_lowerProg`): the discarded
    subject `_ = (1 / z)` is still evaluated. -/
theorem pz_gocore_panic (g : St) (hc : g.cells = #[])
    (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs litDs).S * 30 ≤ g.steps) (N : Nat) (hN : N ≥ 200 * 9) :
    ∃ g', (evalExpr (buildCtx (progOf [] [] litFs)) N pick996Env (pzCallG 0)).run.run g =
      (.error (.panic (.str .string "runtime error: integer divide by zero") true), g') := by
  have hF := lowerProg_funRelF lit_lowerProg
  have h := calls_correct litDs (buildCtx (progOf [] [] litFs)) "main" 200 (progSigs litDs) hF (by omega) (fun _ => none) (pzCall 0) .int
    (pzCallG 0) pz_lowerC0 { pick996Core with steps := 30 } g pick996Env
    (empty_inv3 hF (fun S fs h => by simp [progSigs, structTable, litDs] at h) g hc ht ho) hg 9 N hN
  obtain ⟨s', hspec⟩ := pz_spec_panic
  rw [hspec] at h
  obtain ⟨pv, g', hr, hp, -⟩ := h
  refine ⟨g', ?_⟩
  rw [hr]
  cases pv with
  | str ty m =>
    cases ty <;> simp [PanicRel] at hp
    rw [hp]
  | _ => exact hp.elim

/-! ## A literal's test -/

section Test
variable (cx : Ctx)

/-- `_subj == -5` is Go's `-` of the magnitude, as step 2a lowers a negative literal. -/
theorem litTest_neg_text : litTest (.int (-5)) = eqSubj (.unary "-" (.intLit 5)) := rfl

/-- **`_subj == -5`**: `true` on `-5`, `false` on `5`. -/
theorem litTest_neg (n : Nat) (env : Env) (g : St) (hp : Predeclared cx env) {scell : Nat}
    (hs : env.lookup subjName = some scell) :
    (g.cells[scell]? = some (.int intTy (-5)) →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.int (-5)))).run.run g = (.ok (.bool t true), g)) ∧
    (g.cells[scell]? = some (.int intTy 5) →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.int (-5)))).run.run g = (.ok (.bool t false), g)) :=
  ⟨fun hc => litTest_go cx n env g (kb := .int) (by decide) hp rfl (sv := .int (-5)) ⟨.int _ (by decide), rfl⟩
      (by simp [UInt]) hs hc,
    fun hc => litTest_go cx n env g (kb := .int) (by decide) hp rfl (sv := .int 5) ⟨.int _ (by decide), rfl⟩
      (by simp [UInt]) hs hc⟩

theorem litTest_str_text : litTest (.str "é") = eqSubj (.strLit "é") := rfl

/-- **`_subj == "é"`**: `true` on `"é"`, `false` on `"e"` (strings compare by their code points
    on both sides). -/
theorem litTest_str (n : Nat) (env : Env) (g : St) (hp : Predeclared cx env) {scell : Nat}
    (hs : env.lookup subjName = some scell) :
    (g.cells[scell]? = some (.str .string "é") →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.str "é"))).run.run g = (.ok (.bool t true), g)) ∧
    (g.cells[scell]? = some (.str .string "e") →
      ∃ t, (evalExpr cx (n + 4) env (litTest (.str "é"))).run.run g = (.ok (.bool t false), g)) :=
  ⟨fun hc => litTest_go cx n env g (kb := .str) (by decide) hp rfl (sv := .str "é") ⟨.str _, rfl⟩
      (by simp [UInt]) hs hc,
    fun hc => litTest_go cx n env g (kb := .str) (by decide) hp rfl (sv := .str "e") ⟨.str _, rfl⟩
      (by simp [UInt]) hs hc⟩

end Test

end Gala.M5
