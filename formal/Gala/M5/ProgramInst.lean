/-
  # M5 step 5a2: the whole-program theorems on corpus programs

  `examples/tco_factorial.gala`, whole: `lowerProgram` accepts it (`fact_lowerProgram`, the
  file the transpiler emits, `factQ_eq`: `import "fmt"`, `factorial`'s loop, `main`), galaspec's run ends
  normally printing `3628800` (`fact_spec_run`, ten iterations through the unfolding lemmas:
  `eval` is well-founded, so the kernel does not compute it), and so GoCore's does, with every
  depth and fuel from `12 * 120 + 3` on (`fact_program`, from `program_correct_gc`).

  `spin`, whole: `func main() { Println(spin(0)) }` beside `spin(n) = if (false) 0 else
  spin(n)`: galaspec runs out of fuel with every budget (`spinM_spec_diverges`, step 3d's
  `spin_spec_diverges` lifted to `main`), so GoCore's run of the lowered program runs out of
  fuel at every depth and fuel (`spin_program_diverges`, from `program_diverge_gc`).
-/
import Gala.M5.Program
import Gala.M5.MainInst
import Gala.M5.DivInst

namespace Gala.M5

open Gala.GoCore.Full

/-! ## `tco_factorial`: the lowering -/

/-- The lowering writes `factorial` as the transpiler does (`factorialGo`). -/
theorem fact_lowerFun : lowerFun 11 factSg "factorial" factorialF = some factorialGo := rfl

/-- `examples/tco_factorial.gala`, as the frontend exports it (`formal/tests/ex_tco_factorial.json`). -/
def factProg : Spec.Program := ⟨[⟨"examples/tco_factorial.gala", "main", [.func factorialF, .func factMainF]⟩]⟩

theorem fact_collect : Spec.collect (Spec.foldConstants factProg) = (factDs, []) := by
  rfl

theorem fact_progSigs : progSigs factDs = factSg := by
  refine progSigs_ofFn (fun f => ?_) rfl rfl
  unfold progSigs
  by_cases h : f = "factorial"
  · subst h; rfl
  · by_cases hm : f = "main"
    · subst hm; rfl
    · have h' : (f == "factorial") = false := by simp [h]
      have hm' : (f == "main") = false := by simp [hm]
      simp [h, h', hm', factDs, List.lookup]

def factFs : List (String × Sig × List Stmt) := [("factorial", lowerSigOf [("n", .int), ("acc", .int)] .int, factorialGo)]

/-- The lowered file: `import "fmt"`, `factorial`'s loop, `main`. -/
def factQ : Program := progOf [] [] (factFs ++ [mainEntry factMainGo]) true

open Hoist in
theorem fact_lowerOne :
    lowerOne 11 factSg "factorial" factorialF = some ("factorial", lowerSigOf [("n", .int), ("acc", .int)] .int, factorialGo) := by
  have h1 : sigOf noSt noSe factorialF = some ([("n", .int), ("acc", .int)], .int) := rfl
  have h3 : body3Ss factorialGo = true := by
    simp [body3Ss, body3S, body3OS, ccB, ccBs, canon, canonArgs, canonOps, triggers,
      isNonzeroLit, isLit, isIdentE, factorialGo]
  simp [lowerOne, show factSg.st = noSt from rfl, show factSg.se = noSe from rfl, h1, fact_lowerFun, h3]

theorem fact_lowerFuns : lowerFuns 11 factDs = some factFs := by
  have hf : factDs.funcs = [("factorial", factorialF), ("main", factMainF)] := rfl
  unfold lowerFuns
  rw [fact_progSigs, hf]
  simp [show (sigOf (structTable factDs) (sealedTable factDs) factorialF).isSome = true from rfl,
    show (sigOf (structTable factDs) (sealedTable factDs) factMainF).isSome = false from rfl, fact_lowerOne, factFs]

open Hoist in
/-- **`lowerProgram` accepts `tco_factorial`** (its file: `factQ_eq`). -/
theorem fact_lowerProgram : lowerProgram 11 factProg = some factQ := by
  have hb : body3Ss factMainGo = true := by
    simp [body3Ss, body3S, printS, ccB, ccBs, canonFmt, canon, canonArgs, triggers, mkNode, innerEffect,
      innerPanics, isBoolOp, factMainGo]
  have hfit : fitsAll [] [] (factFs ++ [mainEntry factMainGo]) true = true := by
    simp [fitsAll, factFs, mainEntry, fitsSs, fitsS, fitsOS, fitsE, fitsEs, fitsX, fieldListNames, factorialGo, factMainGo,
      printS, afterS, gcScope, funcScope, changeableName, callKind, isType, isCallKind,
      Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.obj?, Scope.env, nameOwner, singleResult, resultCount,
      Scope.enter, Scope.withIfaces, Scope.bind, Scope.import?, importOf, isFmtFunc, isPkgFunc, fmtFuncs,
      sigNames, mainSig, lowerSigOf, kindName, chSs, chS, chE, chEs, chSpecs, isIfaceType, declExpr?, declVar?, declTV?, chOS, chOE, isTypeObj, isVarObj,
      buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, fmtImport, Id.run, importName,
      Std.HashMap.getD_insert, Std.HashMap.getD_empty, fmt_split, Scope.qualified?, Std.HashMap.get?_eq_getElem?,
      List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb,
      Std.HashMap.getElem?_insert, Std.HashMap.getElem_insert]
  have hm : lowerMain 11 factDs (progSigs factDs true) factMainF = some factMainGo := by
    show lowerMain 11 factDs { progSigs factDs with fm := true } factMainF = _
    rw [fact_progSigs]; rfl
  simp [lowerProgram, fact_collect, show namesOK factDs = true by decide, show sealedOK factDs = true by decide,
    withFmt_lowerAll (by decide) (lowerFuns_fm fact_lowerFuns true) hm (by rfl),
    hb, hfit, show progStructs factDs = [] from rfl, show progSealeds factDs = [] from rfl,
    show factDs.funcs.lookup "main" = some factMainF from rfl, factQ, show factDs.unsupported = [] from rfl]
  decide

/-- **The lowered file is the transpiler's Go for `tco_factorial`**, `MainInst`'s
    `factProgGo`; the CI drift check (`formal/Validate.lean`) fails when the transpiler's
    text no longer is `factProgGo`. -/
theorem factQ_eq : factQ = factProgGo := rfl

/-! ## `tco_factorial`: galaspec's run

Ten iterations of `factorial`'s body through the unfolding lemmas (`fact_step`), the last
(`fact_last`), the call from `main` and the `Println`. -/

def factFr (n a : Int) : Spec.Env := specFrame factorialF.params [.int n, .int a]

theorem fact_name (d k : Nat) (n a : Int) (x : String) (v : Int) (hx : (x = "n" ∧ v = n) ∨ (x = "acc" ∧ v = a)) :
    (Spec.eval factDs (d + 1) (.name x)).run.run { incCore with steps := k + 1, locals := factFr n a } =
      (.ok (.int v), { incCore with steps := k, locals := factFr n a }) := by
  rw [Spec.eval.eq_def]
  rcases hx with ⟨rfl, rfl⟩ | ⟨rfl, rfl⟩ <;>
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.run_getCore, factFr, specFrame, factorialF, iParam, Spec.bind,
    Spec.resolve, Spec.lookupVar, Spec.lookup, Spec.deref] <;> rfl

theorem fact_cond (d k : Nat) (n a : Int) :
    (Spec.eval factDs (d + 2) (.binary "<=" (.name "n") (.lit (.int 0)))).run.run
        { incCore with steps := k + 3, locals := factFr n a } =
      (.ok (.bool (decide (n ≤ 0))), { incCore with steps := k, locals := factFr n a }) := by
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run]
  rw [Spec.eval.eq_def, Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.run_getCore, factFr, specFrame, factorialF, iParam, Spec.bind,
    Spec.resolve, Spec.lookupVar, Spec.lookup, Spec.deref, Spec.intLit, Spec.binop, id_pure, minInt_eq, maxInt_eq]

theorem fact_dec (d k : Nat) (n a : Int) :
    (Spec.eval factDs (d + 2) (.binary "-" (.name "n") (.lit (.int 1)))).run.run
        { incCore with steps := k + 3, locals := factFr n a } =
      (.ok (.int (Spec.wrap (n - 1))), { incCore with steps := k, locals := factFr n a }) := by
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run]
  rw [Spec.eval.eq_def, Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.run_getCore, factFr, specFrame, factorialF, iParam, Spec.bind,
    Spec.resolve, Spec.lookupVar, Spec.lookup, Spec.deref, Spec.intLit, Spec.binop, id_pure, minInt_eq, maxInt_eq]

theorem fact_mul (d k : Nat) (n a : Int) :
    (Spec.eval factDs (d + 2) (.binary "*" (.name "n") (.name "acc"))).run.run
        { incCore with steps := k + 3, locals := factFr n a } =
      (.ok (.int (Spec.wrap (n * a))), { incCore with steps := k, locals := factFr n a }) := by
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run]
  rw [Spec.eval.eq_def, Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.run_getCore, factFr, specFrame, factorialF, iParam, Spec.bind,
    Spec.resolve, Spec.lookupVar, Spec.lookup, Spec.deref, Spec.binop, id_pure]

theorem fact_resolve (fr : Spec.Env) (hfr : Spec.lookupVar fr [] "factorial" = none) :
    Spec.resolve factDs fr [] "factorial" = .func factorialF := by
  simp [Spec.resolve, hfr, factDs]

theorem fact_args (m k : Nat) (n a : Int) :
    (Spec.funcArgs factDs (m + 2) factorialF [.binary "-" (.name "n") (.lit (.int 1)), .binary "*" (.name "n") (.name "acc")]).run.run
        { incCore with steps := k + 6, locals := factFr n a } =
      (.ok [.int (Spec.wrap (n - 1)), .int (Spec.wrap (n * a))], { incCore with steps := k, locals := factFr n a }) := by
  rw [Spec.funcArgs.eq_def]
  rw [bindArgs_pos factDs (m + 2) _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl | rfl <;> rfl) rfl
    (by intro j hj; simp [factorialF] at hj; rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl <;>
      exact ⟨"int", rfl⟩)]
  rw [evalList_cons_run, fact_dec m (k + 3) n a]
  simp only
  rw [evalList_cons_run, fact_mul m k n a]
  simp only
  rw [evalList_nil_run]

theorem fact_step (m k k' : Nat) (n a n' a' : Int) (hn : 0 < n) (hn' : Spec.wrap (n - 1) = n')
    (ha' : Spec.wrap (n * a) = a') (v : Spec.Val) (hv : v ≠ .unit)
    (h : (Spec.eval factDs (m + 2) factorialF.body).run.run { incCore with steps := k, locals := factFr n' a' } =
      (.ok v, { incCore with steps := k', locals := factFr n' a' })) :
    (Spec.eval factDs (m + 4) factorialF.body).run.run { incCore with steps := k + 11, locals := factFr n a } =
      (.ok v, { incCore with steps := k', locals := factFr n a }) := by
  rw [show factorialF.body = .ifExpr (.binary "<=" (.name "n") (.lit (.int 0))) (.name "acc")
      (.call (.name "factorial") [.binary "-" (.name "n") (.lit (.int 1)), .binary "*" (.name "n") (.name "acc")]) from rfl]
  rw [eval_ifE_ok factDs (m + 3) (k + 10) _ _ _ _ (.inl rfl) false _
    { incCore with steps := k + 7, locals := factFr n a } rfl
    (by rw [fact_cond (m + 1) (k + 7) n a, show decide (n ≤ 0) = false by simp; omega])]
  simp only [Bool.false_eq_true, ite_false]
  rw [eval_call_run factDs (m + 2) (k + 6) "factorial" _ factorialF _ rfl (fact_resolve (factFr n a) (by
    simp [factFr, specFrame, factorialF, iParam, Spec.bind, Spec.lookupVar, Spec.lookup])), Spec.run_bind_eq,
    fact_args m k n a]
  simp only
  rw [hn', ha']
  rw [callFunc_run factDs (m + 2) factorialF _ _ (by simp [factorialF, iParam]; exact ⟨.int, Or.inl rfl, rfl⟩) .int
    (Or.inl rfl) rfl rfl (.ok v) _ (by rw [runIn_res]; erw [h]) (by simpa using hv)]

theorem fact_last (m k : Nat) (a : Int) :
    (Spec.eval factDs (m + 3) factorialF.body).run.run { incCore with steps := k + 5, locals := factFr 0 a } =
      (.ok (.int a), { incCore with steps := k, locals := factFr 0 a }) := by
  rw [show factorialF.body = .ifExpr (.binary "<=" (.name "n") (.lit (.int 0))) (.name "acc")
      (.call (.name "factorial") [.binary "-" (.name "n") (.lit (.int 1)), .binary "*" (.name "n") (.name "acc")]) from rfl]
  rw [eval_ifE_ok factDs (m + 2) (k + 4) _ _ _ _ (.inl rfl) true _
    { incCore with steps := k + 1, locals := factFr 0 a } rfl (by rw [fact_cond m (k + 1) 0 a]; rfl)]
  simp only [ite_true]
  exact fact_name (m + 1) k 0 a "acc" a (.inr ⟨rfl, rfl⟩)

/-- **`factorial(10, 1)`'s body**, from the frame `n = 10, acc = 1`: `3628800`, in 115 steps. -/
theorem fact_body_run (m k : Nat) :
    (Spec.eval factDs (m + 23) factorialF.body).run.run { incCore with steps := k + 115, locals := factFr 10 1 } =
      (.ok (.int 3628800), { incCore with steps := k, locals := factFr 10 1 }) := by
  have h0 := fact_last m k 3628800
  have h1 := fact_step (m + 1) (k + 5) k 1 3628800 0 3628800 (by decide) (by decide) (by decide) _ (by simp) h0
  have h2 := fact_step (m + 3) (k + 16) k 2 1814400 1 3628800 (by decide) (by decide) (by decide) _ (by simp) h1
  have h3 := fact_step (m + 5) (k + 27) k 3 604800 2 1814400 (by decide) (by decide) (by decide) _ (by simp) h2
  have h4 := fact_step (m + 7) (k + 38) k 4 151200 3 604800 (by decide) (by decide) (by decide) _ (by simp) h3
  have h5 := fact_step (m + 9) (k + 49) k 5 30240 4 151200 (by decide) (by decide) (by decide) _ (by simp) h4
  have h6 := fact_step (m + 11) (k + 60) k 6 5040 5 30240 (by decide) (by decide) (by decide) _ (by simp) h5
  have h7 := fact_step (m + 13) (k + 71) k 7 720 6 5040 (by decide) (by decide) (by decide) _ (by simp) h6
  have h8 := fact_step (m + 15) (k + 82) k 8 90 7 720 (by decide) (by decide) (by decide) _ (by simp) h7
  have h9 := fact_step (m + 17) (k + 93) k 9 10 8 90 (by decide) (by decide) (by decide) _ (by simp) h8
  exact fact_step (m + 19) (k + 104) k 10 1 9 10 (by decide) (by decide) (by decide) _ (by simp) h9

theorem fact_lit (d k : Nat) (c : Int) (hc : -9223372036854775808 ≤ c ∧ c ≤ 9223372036854775807) :
    (Spec.eval factDs (d + 1) (.lit (.int c))).run.run { incCore with steps := k + 1 } =
      (.ok (.int c), { incCore with steps := k }) := by
  rw [Spec.eval.eq_def]
  simp [Spec.run_bind_eq, tick_run, Spec.run_liftM, Spec.intLit, minInt_eq, maxInt_eq, hc]
  rfl

/-- `factorial(10, 1)`, `main`'s call. -/
def factCall : Spec.Expr := .call (.name "factorial") [.lit (.int 10), .lit (.int 1)]

theorem fact_call_args : (Spec.funcArgs factDs 117 factorialF [.lit (.int 10), .lit (.int 1)]).run.run
      { incCore with steps := 117 } = (.ok [.int 10, .int 1], { incCore with steps := 115 }) := by
  rw [Spec.funcArgs.eq_def]
  rw [bindArgs_pos factDs 117 _ _ _ _ (by intro x hx; simp at hx; rcases hx with rfl | rfl <;> rfl) rfl
    (by intro j hj; simp [factorialF] at hj; rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl <;>
      exact ⟨"int", rfl⟩)]
  rw [evalList_cons_run, fact_lit 116 116 10 (by decide)]
  simp only
  rw [evalList_cons_run, fact_lit 116 115 1 (by decide)]
  simp only
  rw [evalList_nil_run]

/-- **galaspec's `factorial(10, 1)`** from `main`: `3628800`. -/
theorem fact_call_run : (Spec.eval factDs 118 factCall).run.run { incCore with steps := 118 } =
    (.ok (.int 3628800), { incCore with steps := 0 }) := by
  rw [factCall, eval_call_run factDs 117 117 "factorial" _ factorialF _ rfl (fact_resolve [] rfl), Spec.run_bind_eq,
    fact_call_args]
  simp only
  rw [callFunc_run factDs 117 factorialF _ _ (by simp [factorialF, iParam]; exact ⟨.int, Or.inl rfl, rfl⟩) .int
    (Or.inl rfl) rfl rfl (.ok (.int 3628800)) _ (by rw [runIn_res]; erw [fact_body_run 94 0]) (by simp)]

/-- **galaspec's run of `main`'s body**: `Println(factorial(10, 1))` prints `3628800`. -/
theorem fact_main_run : (Spec.eval factDs 120 factMainF.body).run.run { incCore with steps := 120 } =
    (.ok .unit, { incCore with steps := 0, out := "3628800\n" }) := by
  rw [show factMainF.body = .block [.call (.name "Println") [factCall]] from rfl, eval_block_run factDs 119,
    tick_succ _ 119 rfl]
  simp only
  rw [evalBlock_one, eval_println_run factDs 118 118 [factCall] _ rfl
    (resolve_println (by decide) rfl rfl) (by simp [factCall, Spec.isNamed])]
  rw [evalList_cons_run, fact_call_run]
  simp only
  rw [evalList_nil_run]
  simp only
  rw [print_tail_run factDs (vs := [.int 3628800]) (ws := [.int intTy 3628800])
    (show VRel _ _ ∧ True from ⟨.int 3628800 (by decide), trivial⟩) (by rfl)]
  simp only [Spec.exitScope, incCore]
  rfl

/-- **galaspec's run of `tco_factorial`** with 120 steps: it ends normally, printing
    `3628800` (the corpus' expected output, `formal/tests/ex_tco_factorial.out`). -/
theorem fact_spec_run : Spec.run factProg 120 = (.ok, "3628800\n") := by
  rw [spec_run_main fact_collect rfl rfl rfl rfl 120]
  rw [show ({ locals := [], globals := [], out := "", steps := 120 } : Spec.St) = { incCore with steps := 120 } from rfl,
    fact_main_run]
  rfl

/-- **`program_correct_gc` on `tco_factorial`**: GoCore's run of the lowered file, in gc's
    order, with every depth and fuel from `(11 + 1) * 120 + 3` on, ends normally and prints
    `3628800`. Only the galaspec side is computed; GoCore's run comes from the theorem. -/
theorem fact_program : ∀ m, 12 * 120 + 3 ≤ m → runProgramAt .gc factQ m m = (.ok, "3628800\n") := by
  intro m hm
  have h := program_correct_gc (Nat.le_refl _) fact_lowerProgram 120 (.inl (by rw [fact_spec_run])) m
    (by rw [fact_collect, show progS factDs = 1 from rfl]; omega)
  rw [fact_spec_run] at h
  obtain ⟨h2, h1⟩ := h
  revert h1 h2
  rcases runProgramAt .gc factQ m m with ⟨o, out⟩
  cases o <;> simp [ProgOut]

/-! ## `spin`, whole: a program that diverges

```gala
func spin(n int) int = if (false) 0 else spin(n)

func main() {
    Println(spin(0))
}
```
-/

def spinMainF : Spec.Func :=
  { name := "main", params := [], defaults := [], result := none,
    body := .block [.call (.name "Println") [spinCall]] }

def spinMDs : Spec.Decls :=
  { funcs := [("spin", spinF), ("main", spinMainF)], structs := [], shorthands := [], sealeds := [], unsupported := [] }

def spinProg : Spec.Program := ⟨[⟨"spin.gala", "main", [.func spinF, .func spinMainF]⟩]⟩

theorem spinM_collect : Spec.collect (Spec.foldConstants spinProg) = (spinMDs, []) := rfl

def spinMainGo : List Stmt := [printS [.call (.ident "spin") [.intLit 0] false]]

/-- The lowered file: `import "fmt"`, `spin`'s loop, `main`. -/
def spinQ : Program := progOf [] [] (spinFs ++ [mainEntry spinMainGo]) true

theorem spinM_progAr : progAr spinMDs = progAr spinDs := by
  funext f
  by_cases h : f = "spin"
  · subst h; rfl
  · by_cases hm : f = "main"
    · subst hm; rfl
    · have h' : (f == "spin") = false := by simp [h]
      have hm' : (f == "main") = false := by simp [hm]
      simp [progAr, h', hm', spinMDs, spinDs, List.lookup]

theorem spinM_progSigs : progSigs spinMDs = spinSg := by
  rw [show spinSg = Sigs.ofFn _ (progAr spinMDs) by rw [spinM_progAr]; rfl]
  refine progSigs_ofFn (fun f => ?_) rfl rfl
  unfold progSigs
  by_cases h : f = "spin"
  · subst h; rfl
  · by_cases hm : f = "main"
    · subst hm; rfl
    · have h' : (f == "spin") = false := by simp [h]
      have hm' : (f == "main") = false := by simp [hm]
      simp [h, h', hm', spinMDs, List.lookup]

theorem spinM_lowerFuns : lowerFuns 11 spinMDs = some spinFs := by
  have hf : spinMDs.funcs = [("spin", spinF), ("main", spinMainF)] := rfl
  unfold lowerFuns
  rw [spinM_progSigs, hf]
  simp [show (sigOf (structTable spinMDs) (sealedTable spinMDs) spinF).isSome = true from rfl,
    show (sigOf (structTable spinMDs) (sealedTable spinMDs) spinMainF).isSome = false from rfl, spin_lowerOne, spinFs]

theorem spinMain_lowerMain : lowerMain 11 spinMDs spinSg spinMainF = some spinMainGo := rfl

open Hoist in
/-- **`lowerProgram` accepts the program.** -/
theorem spinM_lowerProgram : lowerProgram 11 spinProg = some spinQ := by
  have hb : body3Ss spinMainGo = true := by
    simp [body3Ss, body3S, printS, ccB, ccBs, canonFmt, canon, canonArgs, triggers, mkNode, innerEffect,
      innerPanics, isBoolOp, spinMainGo]
  have hfit : fitsAll [] [] (spinFs ++ [mainEntry spinMainGo]) true = true := by
    simp [fitsAll, spinFs, mainEntry, fitsSs, fitsS, fitsOS, fitsE, fitsEs, fitsX, fieldListNames, spinGo, spinMainGo,
      printS, afterS, gcScope, funcScope, changeableName, callKind, isType, isCallKind,
      Scope.isLocal, Scope.isLType, Scope.ltype?, Scope.obj?, Scope.env, nameOwner, singleResult, resultCount,
      Scope.enter, Scope.withIfaces, Scope.bind, Scope.import?, importOf, isFmtFunc, isPkgFunc, fmtFuncs,
      sigNames, mainSig, lowerSigOf, kindName, chSs, chS, chE, chEs, chSpecs, isIfaceType, declExpr?, declVar?, declTV?, chOS, chOE, isTypeObj, isVarObj,
      buildCtx, buildPkg, progOf, mainPkg, mainDecls, usesStd, funDecl, fmtImport, Id.run, importName,
      Std.HashMap.getD_insert, Std.HashMap.getD_empty, fmt_split, Scope.qualified?, Std.HashMap.get?_eq_getElem?,
      List.forIn_cons, List.forIn_nil, List.foldl_cons, List.foldl_nil, id_pure, idb,
      Std.HashMap.getElem?_insert, Std.HashMap.getElem_insert, sw_tmps.1]
  have hm : lowerMain 11 spinMDs (progSigs spinMDs true) spinMainF = some spinMainGo := by
    show lowerMain 11 spinMDs { progSigs spinMDs with fm := true } spinMainF = _
    rw [spinM_progSigs]; rfl
  simp [lowerProgram, spinM_collect, show namesOK spinMDs = true by decide, show sealedOK spinMDs = true by decide,
    withFmt_lowerAll (by decide) (lowerFuns_fm spinM_lowerFuns true) hm (by rfl),
    hb, hfit, show progStructs spinMDs = [] from rfl, show progSealeds spinMDs = [] from rfl,
    show spinMDs.funcs.lookup "main" = some spinMainF from rfl, spinQ, show spinMDs.unsupported = [] from rfl]
  decide

/-- **galaspec diverges on the program**: `main`'s `spin(0)` runs out of fuel with every
    budget (`spin_spec_diverges_in`, step 3d's argument lifted to `main`). -/
theorem spinM_spec_diverges : ∀ n, (Spec.run spinProg n).1 = .fuel := by
  intro n
  rw [spec_run_main spinM_collect rfl rfl rfl rfl n,
    show ({ locals := [], globals := [], out := "", steps := n } : Spec.St) = { incCore with steps := n } from rfl]
  have hres : ∀ fr, Spec.lookupVar fr [] "spin" = none → Spec.resolve spinMDs fr [] "spin" = .func spinF := by
    intro fr hfr; simp [Spec.resolve, hfr, spinMDs]
  have hbody : ((Spec.eval spinMDs n spinMainF.body).run.run { incCore with steps := n }).1 = .error .fuel := by
    match n with
    | 0 => rw [eval_zero]
    | 1 =>
      rw [show spinMainF.body = .block [.call (.name "Println") [spinCall]] from rfl, eval_block_run spinMDs 0,
        tick_succ _ 0 rfl]
      simp only
      rw [evalBlock_one, eval_zero]
    | d + 2 =>
      rw [show spinMainF.body = .block [.call (.name "Println") [spinCall]] from rfl, eval_block_run spinMDs (d + 1),
        tick_succ _ (d + 1) rfl]
      simp only
      rw [evalBlock_one, eval_println_run spinMDs d d [spinCall] _ rfl (resolve_println (by decide) rfl rfl)
        (by simp [spinCall, Spec.isNamed]), evalList_cons_run]
      have h := spin_spec_diverges_in spinMDs hres d
      rcases hr : (Spec.eval spinMDs d spinCall).run.run { incCore with steps := d } with ⟨r, t⟩
      rw [hr] at h
      simp only at h
      subst h
      rfl
  revert hbody
  rcases (Spec.eval spinMDs n spinMainF.body).run.run { incCore with steps := n } with ⟨r, t⟩
  intro h
  simp only at h
  subst h
  rfl

/-- **`program_diverge_gc` on the program**: GoCore's run of the lowered file, in gc's order,
    runs out of fuel at every depth and fuel. -/
theorem spin_program_diverges : ∀ m, (runProgramAt .gc spinQ m m).1 = .fuel :=
  program_diverge_gc (Nat.le_refl _) spinM_lowerProgram spinM_spec_diverges

/-! ## A literal outside `int` is refused -/

/-- `tco_factorial` with `factorial(2^63, 1)` for `factorial(10, 1)`: gc rejects the
    literal, so the lowering refuses the program, though every other check passes. -/
def bigProg : Spec.Program :=
  ⟨[⟨"examples/tco_factorial.gala", "main", [.func factorialF, .func { factMainF with
    body := .block [.call (.name "Println") [.call (.name "factorial") [.lit (.int (2 ^ 63)), .lit (.int 1)]]] }]⟩]⟩

theorem big_lowerProgram : lowerProgram 11 bigProg = none := by decide +kernel

/-- The literal check reads patterns too, and `-2^63` and `2^63 - 1` fit. -/
theorem litsE_pat : litsE (.mtch (.name "n") [(.lit (.int (2 ^ 63)), none, .lit (.int 0))]) = false ∧
    litsE (.binary "+" (.lit (.int (-2 ^ 63))) (.lit (.int (2 ^ 63 - 1)))) = true := by decide +kernel

end Gala.M5
