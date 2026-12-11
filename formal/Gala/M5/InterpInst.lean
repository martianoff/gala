/-
  # M5 step 5b: interpolation, on concrete expressions

  * `s"100% sure"`, no embedded expression: lowered to the plain literal `"100% sure"` (the
    `%` kept single, as the CLI writes it), and through `calls_correct` both sides give
    `100% sure` (`pct_spec_ok`, `pct_gocore`).
  * `s"${inc(5)} and ${7}"`: lowered to `fmt.Sprintf("%d and %d", inc(5), 7)` and, in the
    context of the lowered file importing `fmt` (`fmtCtx`, `FunRel` from `progOf_funRel`),
    through `calls_correct` both sides give `6 and 7`, the call evaluated before the second
    argument on both (`sinc_spec_ok`, `sinc_gocore`).
  * The order predicate on `fmt.Sprintf` arguments is gc's model's (`canonFmt`): a
    comparison argument is copied at its place, so `s"${x / y < 3}${inc(x)}"` fires no
    trigger and is `Body3` (`cmp_body3`), while `s"${x / y}${inc(x) < 3}"`, the division read
    before a call inside the comparison, fires it and is not (`cmp_not_body3`).
-/
import Gala.M5.CallInst

namespace Gala.M5

open Gala.GoCore.Full
open Std (HashMap)

/-! ## `s"100% sure"`: no embedded expression -/

def pctE : Spec.Expr := .interp [.lit (.str "100% sure")]

/-- The lowering: the plain literal, `%` not doubled. -/
theorem pct_lowerC : lowerC 11 incSg (fun _ => none) pctE = some (.str, .strLit "100% sure") := rfl

theorem pct_calls (steps d : Nat) (hs : steps ≤ 10) :
    ∀ N ≥ 11 * d, ERes3 1 .str (isLitE pctE) { incCore with steps } incSt
      ((Spec.eval incDs d pctE).run.run { incCore with steps })
      ((evalExpr incCtx N incEnv (.strLit "100% sure")).run.run incSt) :=
  calls_correct incDs incCtx "main" 11 incSg inc_funRel (by omega) (fun _ => none) pctE .str _
    pct_lowerC { incCore with steps } incSt incEnv inc_inv3 (by show 1 * steps ≤ 10; omega) d

/-- galaspec's text: `100% sure`. -/
theorem pct_spec_ok : (Spec.eval incDs 2 pctE).run.run { incCore with steps := 10 } =
    (.ok (.str "100% sure"), { incCore with steps := 8 }) := by
  show (Spec.eval incDs (1 + 1) (.interp [.lit (.str "100% sure")])).run.run _ = _
  rw [eval_interp_run incDs 1 9 _ _ rfl, evalList_cons_run, eval_strLit_run incDs 0 8 _ _ rfl]
  simp only
  rw [evalList_nil_run]
  simp only
  rw [interp_tail_run incDs (IRel.run "100% sure" IRel.nil)]
  rfl

/-- **`s"100% sure"` through `calls_correct`**: GoCore's literal is galaspec's text. -/
theorem pct_gocore : ∃ t g', (evalExpr incCtx 22 incEnv (.strLit "100% sure")).run.run incSt =
    (.ok (.str t "100% sure"), g') := by
  have h := pct_calls 10 2 (Nat.le_refl _) 22 (by omega)
  rw [pct_spec_ok] at h
  obtain ⟨w, g', hg, ⟨hv, -⟩, -⟩ := h
  cases hv <;> exact ⟨_, _, hg⟩

/-! ## `s"${inc(5)} and ${7}"`, in a file importing `fmt` -/

def sincE : Spec.Expr := .interp [incCall, .lit (.str " and "), .lit (.int 7)]

/-- The lowering's signatures with `fmt` allowed. -/
def fmtSg : Sigs := { incSg with fm := true }

def sincPs : List IPart := [.arg .int, .run " and ", .arg .int]
def sincG : Expr := sprintfE sincPs [incCallG, .intLit 7]

/-- The lowering: `fmt.Sprintf("%d and %d", inc(5), 7)`. -/
theorem sinc_lowerC : lowerC 20 fmtSg (fun _ => none) sincE = some (.str, sincG) := rfl

theorem sinc_fmt : fmtLit sincPs = "%d and %d" := by decide

theorem inc_progSigsF : progSigs incDs true = fmtSg := by
  rw [← show { progSigs incDs with fm := true } = progSigs incDs true from rfl, inc_progSigs]; rfl

open Hoist in
theorem inc_lowerFuns20 : lowerFuns 20 incDs true = some incFs := by
  have hf : incDs.funcs = [("inc", incF)] := rfl
  have h3 : body3Ss incBody = true := by simp [body3Ss, body3S, ccB, canon, triggers, isNonzeroLit, isLit, incBody]
  unfold lowerFuns
  rw [inc_progSigsF, hf]
  simp [show (fmtSg).st = noSt from rfl, show (fmtSg).se = noSe from rfl, show structTable incDs = noSt from rfl,
    show sealedTable incDs = noSe from rfl, lowerOne, h3, incFs,
    show sigOf noSt noSe incF = some ([("x", .int)], .int) from rfl,
    show lowerFun 20 fmtSg "inc" incF = some incBody from rfl]

/-- The file of `inc`, importing `fmt`. -/
def fmtQ : Program := progOf [] [] incFs true

/-- **`FunRel` with `fmt` allowed**: the file imports it, and no package is `fmt`. -/
theorem sinc_funRel : FunRel 20 fmtSg incDs (buildCtx fmtQ) "main" := by
  have h := progOf_funRel (by decide) (by decide) inc_lowerFuns20 [] (by simp) (by decide)
  rw [inc_progSigsF] at h
  simpa [fmtQ, show progStructs incDs = [] from rfl, show progSealeds incDs = [] from rfl] using h

theorem fmtQ_main : (buildCtx fmtQ).pkgs.get? "main" =
    some { incPkg with imports := #[[("fmt", "fmt")]] } := by
  simp [buildCtx, fmtQ, progOf, mainPkg, mainDecls, usesStd, incFs, incPkg, buildPkg, funDecl, fmtImport,
    importName, fmt_split, Std.HashMap.fold_eq_foldl_toList, Std.HashMap.getD_insert]

/-- GoCore's state, with steps for galaspec's eleven. -/
def sincSt : St := { incSt with steps := 20 }

theorem sinc_inv3 : Inv3 (buildCtx fmtQ) "main" fmtSg (fun _ => none) incCore sincSt incEnv := by
  have hpk : (buildCtx fmtQ).pkgs.get? incEnv.pkg = some { incPkg with imports := #[[("fmt", "fmt")]] } := fmtQ_main
  refine ⟨⟨(fun _ _ h => by cases h), rfl, ?_⟩, rfl, rfl, fun x _ => ⟨rfl, fun _ => by simp [incEnv, Env.lookup]⟩,
    fun _ _ => rfl, rfl, (fun _ _ h => nomatch h), fun _ => by
      show ((buildCtx fmtQ).pkgs.get? incEnv.pkg).bind _ = _
      rw [hpk]; rfl⟩
  refine ⟨rfl, fun x hx => ?_⟩
  have ho : ({ incPkg with imports := #[[("fmt", "fmt")]] } : PkgCtx).objs.get? x = none := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> simp [incPkg]
  have hexp : exported x = false := by
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
    rcases hx with rfl | rfl <;> decide
  exact ⟨by simp [incEnv, Env.lookup], _, hpk, ho, nameOwner_none _ incEnv x _ hpk ho hexp⟩

/-- **`calls_correct` on `s"${inc(5)} and ${7}"`**, every hypothesis discharged. -/
theorem sinc_calls (steps d : Nat) (hs : steps ≤ 20) :
    ∀ N ≥ 20 * d, ERes3 1 .str (isLitE sincE) { incCore with steps } sincSt
      ((Spec.eval incDs d sincE).run.run { incCore with steps })
      ((evalExpr (buildCtx fmtQ) N incEnv sincG).run.run sincSt) :=
  calls_correct incDs (buildCtx fmtQ) "main" 20 fmtSg sinc_funRel (by omega) (fun _ => none) sincE .str sincG
    sinc_lowerC { incCore with steps } sincSt incEnv sinc_inv3 (by show 1 * steps ≤ 20; omega) d

/-- galaspec's text: `6 and 7`, `inc(5)` evaluated first. -/
theorem sinc_spec_ok : (Spec.eval incDs 5 sincE).run.run { incCore with steps := 11 } =
    (.ok (.str "6 and 7"), { incCore with steps := 3 }) := by
  show (Spec.eval incDs (4 + 1) (.interp [incCall, .lit (.str " and "), .lit (.int 7)])).run.run _ = _
  rw [eval_interp_run incDs 4 10 _ _ rfl, evalList_cons_run, inc_spec_ok]
  simp only
  rw [evalList_cons_run, eval_strLit_run incDs 3 4 _ _ rfl]
  simp only
  rw [evalList_cons_run, show (Spec.eval incDs 4 (.lit (.int 7))).run.run { incCore with steps := 4 } =
      (.ok (.int 7), { incCore with steps := 3 }) by
    rw [Spec.eval.eq_def]
    simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.intLit, minInt_eq, maxInt_eq]
    rfl]
  simp only
  rw [evalList_nil_run]
  simp only
  have hir : IRel sincPs [.int 6, .str " and ", .int 7] [.int intTy 6, .int intTy 7] :=
    IRel.arg (v := .int 6) .int (.int 6 (by decide)) trivial (IRel.run " and "
      (IRel.arg (v := .int 7) .int (.int 7 (by decide)) trivial IRel.nil))
  rw [interp_tail_run incDs hir]
  rfl

/-- **`s"${inc(5)} and ${7}"` through `calls_correct`**: GoCore's `fmt.Sprintf` gives
    galaspec's text, `6 and 7`. -/
theorem sinc_gocore : ∃ t g', (evalExpr (buildCtx fmtQ) 100 incEnv sincG).run.run sincSt =
    (.ok (.str t "6 and 7"), g') := by
  have h := sinc_calls 11 5 (by omega) 100 (by omega)
  rw [sinc_spec_ok] at h
  obtain ⟨w, g', hg, ⟨hv, -⟩, -⟩ := h
  cases hv <;> exact ⟨_, _, hg⟩

/-! ## The order predicate on `fmt.Sprintf`'s arguments -/

def xyKappa : String → Option Kind := fun v => if v = "x" ∨ v = "y" then some .int else none

def cmpOkE : Spec.Expr :=
  .interp [.binary "<" (.binary "/" (.name "x") (.name "y")) (.lit (.int 3)), .call (.name "inc") [.name "x"]]
def cmpBadE : Spec.Expr :=
  .interp [.binary "/" (.name "x") (.name "y"), .binary "<" (.call (.name "inc") [.name "x"]) (.lit (.int 3))]

def cmpOkG : Expr := sprintfE [.arg .bool, .arg .int]
  [.binary "<" (.binary "/" (.ident "x") (.ident "y")) (.intLit 3), .call (.ident "inc") [.ident "x"] false]
def cmpBadG : Expr := sprintfE [.arg .int, .arg .bool]
  [.binary "/" (.ident "x") (.ident "y"), .binary "<" (.call (.ident "inc") [.ident "x"] false) (.intLit 3)]

theorem cmpOk_lowerC : lowerC 40 fmtSg xyKappa cmpOkE = some (.str, cmpOkG) := rfl
theorem cmpBad_lowerC : lowerC 40 fmtSg xyKappa cmpBadE = some (.str, cmpBadG) := rfl

open Hoist in
/-- **A comparison argument is copied at its place**: `s"${x / y < 3}${inc(x)}"` is `Body3`,
    the division inside the comparison's O-node, before no call of its own level. -/
theorem cmp_body3 : body3Ss [.ret [cmpOkG]] = true := by
  simp [cmpOkG, sprintfE, body3Ss, body3S, ccB, ccBs, canonFmt, canon, canonArgs, triggers, mkNode, innerEffect,
    innerPanics, isBoolOp, isNonzeroLit, PK.differs]

open Hoist in
/-- **... and refused where the trigger fires**: in `s"${x / y}${inc(x) < 3}"` the division
    is read before the call inside the comparison: not `Body3`. -/
theorem cmp_not_body3 : body3Ss [.ret [cmpBadG]] = false := by
  simp [cmpBadG, sprintfE, body3Ss, body3S, ccB, ccBs, canonFmt, canon, canonArgs, triggers, mkNode, innerEffect,
    innerPanics, isBoolOp, isNonzeroLit, PK.differs]

end Gala.M5
