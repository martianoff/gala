/-
  # M5 step 4c2c: `return x match {..}`, through the theorems

  A two-arm reduction of `describeEnv` in `examples/match_type_inference.gala` (whose third
  arm adds one `else if` clause of the same shape to the CLI's text):

  ```
  func describeEnv(key string) string {
      return key match {
          case "HOME" => "home directory"
          case _ => "unknown"
      }
  }
  ```

  The gala CLI writes the `return`ed `match` as the tail `match` itself,
  `{ _subj := key; if _subj == "HOME" { return "home directory" } else { return "unknown" } }`,
  and the lowering does the same (`env_lowerFun`, by `rfl`). `describeEnv("HOME")` gives
  `"home directory"` in galaspec (`env_spec_home`) and in GoCore (`env_gocore_home`), the latter
  from `calls_correct` in the context of the lowered program (`env_lowerProg`; a string value; `KV` leaves its Go
  type, typed or untyped `string`, open).
-/
import Gala.M5.LitInst

namespace Gala.M5

open Gala.GoCore.Full

def envF : Spec.Func :=
  { name := "describeEnv", params := [⟨"key", strT⟩], defaults := [none], result := strT,
    body := .block [.ret (some (.mtch (.name "key")
      [(.lit (.str "HOME"), none, .lit (.str "home directory")), (.wild, none, .lit (.str "unknown"))]))] }

def envDs : Spec.Decls :=
  { funcs := [("describeEnv", envF)], structs := [], shorthands := [], sealeds := [], unsupported := [] }

/-- **`describeEnv` as the gala CLI writes it**: the `return`ed `match` is the tail `match`. -/
def envBody : List Stmt :=
  [.block [asgE "_subj" (.ident "key"),
    .if_ none (eqSubj (.strLit "HOME")) [.ret [.strLit "home directory"]]
      (some (.block [.ret [.strLit "unknown"]]))]]

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem env_lowerFun : lowerFun 200 (progSigs envDs) "describeEnv" envF = some envBody := rfl

def envFs : List (String × Sig × List Stmt) := [("describeEnv", lowerSigOf [("key", .str)] .str, envBody)]

set_option maxRecDepth 20000 in
open Hoist in
theorem env_lowerFuns : lowerFuns 200 envDs = some envFs := by
  have h1 : sigOf (structTable envDs) (sealedTable envDs) envF = some ([("key", .str)], .str) := by decide
  have hb : body3Ss envBody = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers,
      isNonzeroLit, isLit, isIdentE, asgE, eqSubj, subjName, envBody]
  have hf : envDs.funcs = [("describeEnv", envF)] := rfl
  unfold lowerFuns
  rw [hf]
  simp [h1, show (progSigs envDs).st = structTable envDs from rfl,
    show (progSigs envDs).se = sealedTable envDs from rfl, lowerOne, env_lowerFun, hb, envFs]

theorem env_fitsAll : fitsAll [] [] envFs = true := by
  refine fitsAll_of (by simp [envFs]) (by decide) fun M F hC hE hA hT _ => ?_
  fits_eval [envFs, envBody, asgE, eqSubj, subjName, hC, hE, hA, hT]

/-- **`lowerProg` lowers the program.** -/
theorem env_lowerProg : lowerProg 200 envDs = some (progOf [] [] envFs) := by
  simp [lowerProg, show namesOK envDs = true by decide, show sealedOK envDs = true by decide, withFmt_lowerFuns env_lowerFuns (by decide),
    show progSealeds envDs = [] from rfl, show progStructs envDs = [] from rfl, env_fitsAll]

def envCall (s : String) : Spec.Expr := .call (.name "describeEnv") [.lit (.str s)]

def envCallG (s : String) : Expr := .call (.ident "describeEnv") [.strLit s] false

set_option maxRecDepth 20000 in
set_option exponentiation.threshold 1024 in
theorem env_lowerC : lowerC 200 (progSigs envDs) (fun _ => none) (envCall "HOME") =
    some (.str, envCallG "HOME") := by
  with_unfolding_all rfl

theorem eval_lit_str_run (ds : Spec.Decls) (d k : Nat) (x : String) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.lit (.str x))).run.run s = (.ok (.str x), { s with steps := k }) := by
  rw [Spec.eval.eq_def]
  simp [tick_succ s k hs]
  rfl

/-- `describeEnv`'s body from the frame `key = "HOME"`: the block, the `return`, the `match`,
    its first arm. -/
theorem env_body_home (k : Nat) :
    ∃ t, (Spec.eval envDs 8 envF.body).run.run
        { pick996Core with steps := k + 8, locals := specFrame envF.params [.str "HOME"] } =
      (.error (.ret (.str "home directory")), t) := by
  simp only [envF]
  rw [eval_block_run, tick_succ _ (k + 7) rfl]
  simp only
  rw [evalBlock_one, eval_ret_run envDs 6 (k + 6) _ _ rfl]
  rw [SpecRun.eval_mtch_run, tick_succ _ (k + 5) rfl]
  simp only
  rw [SpecRun.eval_name_run envDs 4 "key" _ ⟨.str "HOME", false⟩ rfl, tick_succ _ (k + 4) rfl]
  simp only [Spec.run_liftM]
  rw [show ∀ c : Spec.Core, (Spec.deref (.str "HOME")).run.run c = (.ok (.str "HOME"), c) from fun _ => rfl]
  simp only
  rw [evalCases_hit envDs 5 _ _ _ _ _ [] (matchPat_lit (kb := .str) rfl (by decide) _)]
  rw [eval_lit_str_run envDs 4 (k + 3) _ _ rfl]
  exact ⟨_, rfl⟩

theorem env_resolve : Spec.resolve envDs [] [] "describeEnv" = .func envF := by
  simp [Spec.resolve, Spec.lookupVar, Spec.lookup, envDs]

theorem env_args :
    (Spec.funcArgs envDs 8 envF [.lit (.str "HOME")]).run.run { pick996Core with steps := 29 } =
      (.ok [.str "HOME"], { pick996Core with steps := 28 }) := by
  rw [Spec.funcArgs.eq_def]
  rw [bindArgs_pos envDs 8 _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl; rfl) rfl
    (by intro j hj; simp [envF] at hj; rcases (by omega : j = 0) with rfl; exact ⟨_, rfl⟩)]
  rw [evalList_cons_run, eval_lit_str_run envDs 7 28 _ _ rfl]
  simp only
  rw [evalList_nil_run]

theorem env_params : ∀ p ∈ envF.params, ∃ k, SpecK envDs k ∧ p.type = some (.name (kindName k)) := by
  intro p hp
  simp [envF] at hp
  subst hp
  exact ⟨.str, Or.inl rfl, rfl⟩

/-- **galaspec's run of `describeEnv("HOME")` gives `"home directory"`.** -/
theorem env_spec_home : ∃ s', (Spec.eval envDs 9 (envCall "HOME")).run.run { pick996Core with steps := 30 } =
    (.ok (.str "home directory"), s') := by
  rw [envCall, eval_call_run envDs 8 29 "describeEnv" _ envF _ rfl env_resolve, Spec.run_bind_eq, env_args]
  simp only
  obtain ⟨t, ht⟩ := env_body_home 20
  refine ⟨{ t with locals := pick996Core.locals },
    callFunc_run envDs 8 envF _ _ env_params .str (Or.inl rfl) rfl rfl (.ok (.str "home directory")) _ ?_ (by simp)⟩
  rw [runIn_res]
  have h8 : (Spec.eval envDs 8 envF.body).run.run
      { ({ pick996Core with steps := 28 } : Spec.St) with locals := specFrame envF.params [.str "HOME"] } =
      (.error (.ret (.str "home directory")), t) := ht
  rw [h8]

/-- **`describeEnv("HOME")` gives `"home directory"` in GoCore**, as in galaspec
    (`env_spec_home`), in the context of the lowered program (`env_lowerProg`). -/
theorem env_gocore_home (g : St) (hc : g.cells = #[])
    (ht : g.types = #[]) (ho : g.out = "") (hg : (progSigs envDs).S * 30 ≤ g.steps) (N : Nat) (hN : N ≥ 200 * 9) :
    ∃ ty g', (evalExpr (buildCtx (progOf [] [] envFs)) N pick996Env (envCallG "HOME")).run.run g =
      (.ok (.str ty "home directory"), g') := by
  have hF := lowerProg_funRelF env_lowerProg
  have h := calls_correct envDs (buildCtx (progOf [] [] envFs)) "main" 200 (progSigs envDs) hF (by omega) (fun _ => none) (envCall "HOME")
    .str (envCallG "HOME") env_lowerC { pick996Core with steps := 30 } g pick996Env
    (empty_inv3 hF (fun S fs h => by simp [progSigs, structTable, envDs] at h) g hc ht ho) hg 9 N hN
  obtain ⟨s', hspec⟩ := env_spec_home
  rw [hspec] at h
  obtain ⟨w, g', hr, hkv, -⟩ := h
  rw [hr]
  obtain ⟨hv, -⟩ := (kv_base rfl).1 hkv
  cases hv <;> exact ⟨_, g', rfl⟩

end Gala.M5
