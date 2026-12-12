/-
  # M6 step 3: the validator with `main`'s constant declarations folded

  `validateFold K p q` accepts the transpiler's Go `q` when it is the reference lowering
  of `p` except for `main`'s body, whose top-level untyped `var` declarations of constant
  integer trees fold (`foldSs`, `Gala.M6.Fold`) to the lowering's; gc's order model must
  leave `q` as written. `validateFold_correct` and `validateFold_diverge` give M5's
  conclusions for `q` itself, with `foldDepth` more depth.

  The proof runs M5's simulation of the lowered body in the context GoCore builds for `q`,
  not for the lowering: the two differ only in `main`'s body, which no function of the
  context reaches (`progOf_funRel` and `progOf_ctx` hold for any body of `main`). There,
  `execStmts_fold_lit` and `execStmts_fold_tree` move the result between the two bodies.
-/
import Gala.M6.Fold
import Gala.M6.Validate

namespace Gala.M6

open Gala Gala.GoCore.Full Gala.M5

/-! ## `main`'s body in a program -/

/-- The body of the last declaration, when it is `func main()`. -/
def lastMain (ds : List Decl) : Option (List Stmt) :=
  match ds.getLast? with
  | some (.func "main" none [] _ (some b)) => some b
  | _ => none

/-- The last declaration, `func main()`, with body `b`. -/
def setLastMain (ds : List Decl) (b : List Stmt) : List Decl :=
  ds.dropLast ++ [.func "main" none [] mainSig (some b)]

/-- `main`'s body: the last declaration of the first package's one file. -/
def mainBody (q : Program) : Option (List Stmt) :=
  match q.packages with
  | pk :: _ => match pk.files with
    | [f] => lastMain f.decls
    | _ => none
  | [] => none

/-- `q` with `main`'s body replaced. -/
def replaceMain (q : Program) (b : List Stmt) : Program :=
  match q.packages with
  | pk :: rest => match pk.files with
    | [f] => ⟨{ pk with files := [{ f with decls := setLastMain f.decls b }] } :: rest⟩
    | _ => q
  | [] => q

theorem mainBody_progOf (sts : List (String × Fields)) (ses : List (String × Cases))
    (fs : List (String × Sig × List Stmt)) (lb : List Stmt) (u : Bool) :
    mainBody (progOf sts ses (fs ++ [mainEntry lb]) u) = some lb := by
  simp [mainBody, progOf, mainPkg, mainDecls, lastMain, funDecl, mainEntry, List.getLast?_append]

theorem replaceMain_progOf (sts : List (String × Fields)) (ses : List (String × Cases))
    (fs : List (String × Sig × List Stmt)) (lb lb' : List Stmt) (u : Bool) :
    replaceMain (progOf sts ses (fs ++ [mainEntry lb]) u) lb' = progOf sts ses (fs ++ [mainEntry lb']) u := by
  simp [replaceMain, progOf, mainPkg, mainDecls, setLastMain, funDecl, mainEntry]

/-! ## The validator -/

/-- `validateFold` against the lowering `q'`, computed once by the tool. -/
def validateFoldWith (q' q : Program) : Bool :=
  match mainBody q', mainBody q with
  | some lb, some lb' => progEq (replaceMain q' lb') q && eqSs (foldSs lb') lb && progEq (Order.gc q) q
  | _, _ => false

/-- **The validator with folding**: `q` is the lowering of `p` but for `main`'s body, which
    folds to the lowering's, and gc's order model leaves `q` as written. -/
def validateFold (K : Nat) (p : Spec.Program) (q : Program) : Bool :=
  match lowerProgram K p with
  | some q' => validateFoldWith q' q
  | none => false

theorem validateFold_sound {K : Nat} {p : Spec.Program} {q : Program} (h : validateFold K p q = true) :
    ∃ q' lb lb', lowerProgram K p = some q' ∧ mainBody q' = some lb ∧ mainBody q = some lb' ∧
      q = replaceMain q' lb' ∧ foldSs lb' = lb ∧ Order.gc q = q := by
  unfold validateFold at h
  split at h
  · rename_i q' hq
    unfold validateFoldWith at h
    split at h
    · rename_i lb lb' hb hb'
      simp only [Bool.and_eq_true] at h
      exact ⟨q', lb, lb', hq, hb, hb', (progEq_sound h.1.1).symm, eqSs_sound _ _ h.1.2, progEq_sound h.2⟩
    · cases h
  · cases h

/-! ## M5's setup, for any body of `main` -/

/-- **`program_setup` with `main`'s body left open**: for a lowered program, the program with
    the same declarations and any body `lb'` of `main` has the context facts M5's whole-program
    theorems use, and GoCore's run of it calls `lb'`. -/
theorem program_setup_main {K : Nat} {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q) :
    ∃ ds F lb sts ses fs u, q = progOf sts ses (fs ++ [mainEntry lb]) u ∧
      Spec.collect (Spec.foldConstants p) = (ds, []) ∧ lowerMain K ds (progSigs ds u) F = some lb ∧
      (∀ n, Spec.run p n = specOut ((Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n })) ∧
      ∀ lb' : List Stmt,
        FunRel K (progSigs ds u) ds (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) "main" ∧
        (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)).pkgs.get? "fmt" = none ∧
        (∀ N g, (runGo (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 3)).run.run g = (tryCatch (do
          let _ ← callBody (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 2)
            { pkg := "main", file := 0, tenv := [] } mainSig (some lb') none [] false
          pure none) fun
            | .panic v runtime => do
              let text ← if runtime then asStr v else panicText (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 3) v
              pure (some text)
            | e => throw e : GM (Option String)).run.run g) ∧
        (∀ n k, Inv3 (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) "main" (progSigs ds u) (fun _ => none)
          ({ locals := [], globals := [], out := "", steps := n } : Spec.St).toCore (mainSt k) mainEnvB) ∧
        (mainPrints F = true → importOf (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) mainEnvB "fmt" = some "fmt") := by
  obtain ⟨ds, F, fs, lb, u, hc, hu, hok, hsok, hm, hF, hfs, hlb, -, huses, -, rfl⟩ := lowerProgram_some hq
  refine ⟨ds, F, lb, _, _, fs, u, rfl, hc, hlb, ?_, fun lb' => ?_⟩
  · obtain ⟨hpar, hres⟩ := lowerMain_sig hlb
    exact spec_run_main hc hu hF hpar hres
  have hFR := progOf_funRel hok hsok hfs [mainEntry lb'] (by simp [mainEntry, reservedNames])
    (mainEntry_nodup hsok hm lb')
  obtain ⟨hmainC, ⟨pm, hpk, hobj⟩, hnov, hfpk, hfimp⟩ := progOf_ctx hok hsok hfs hm lb' u
  have hpu : mainPrints F = true → u = true := fun hp => by
    rw [← huses]; simp [usesFmt, mainEntry, lowerMain_fmt hlb hp]
  obtain ⟨p', hp', hobjs, -⟩ := hFR.pkg
  rw [hpk] at hp'; cases hp'
  refine ⟨hFR, hfpk, runGo_main hmainC hpk hobj hnov, fun n k => ?_,
    fun h => (importOf_push _ _ _).trans (hfimp (hpu h))⟩
  refine ⟨⟨(fun x k hk => by simp at hk), rfl, predeclared_callee _ "main" 0 pm hpk hobjs⟩, rfl, rfl, fun x _ =>
    ⟨by simp [Spec.lookup], fun _ => by simp [mainEnvB, calleeEnv, Env.push, Env.lookup, List.findSome?]⟩,
    fun f _ => by simp [Spec.lookup], rfl, fun S fs hS => ?_,
    fun hm => (importOf_push _ _ _).trans ((hFR.fmt hm).2 pm "main" 0 [] mainSig (some lb') hpk hobj)⟩
  exact (importOf_push _ _ _).trans (hFR.std S fs hS pm "main" 0 [] mainSig (some lb') hpk hobj)

/-! ## The theorems -/

/-- The depth `validateFold`'s theorems add: that of the trees in `main`'s body. -/
def foldDepthOf (q : Program) : Nat := foldDepth ((mainBody q).getD [])

/-- **A program validated with folding does what galaspec's run of its source does**: M5's
    statement for the transpiler's own Go `q`, with `foldDepthOf q` more depth. -/
theorem validateFold_correct {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program}
    (h : validateFold K p q = true) (n : Nat)
    (hend : (Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) :
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 + foldDepthOf q ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 := by
  obtain ⟨q', lb, lb', hq, hmb, hmb', hqe, hfold, hgc⟩ := validateFold_sound h
  obtain ⟨ds, F, lb0, sts, ses, fs, u, rfl, hc, hlb, hrun, hset⟩ := program_setup_main hq
  rw [mainBody_progOf] at hmb; cases hmb; subst hfold
  rw [replaceMain_progOf] at hqe
  subst hqe
  obtain ⟨hFR, hfpk, hgo, hinv, hfimp⟩ := hset lb'
  simp only [foldDepthOf, hmb', Option.getD_some] at ⊢
  intro m hm
  rw [hc] at hm
  simp only at hm
  obtain ⟨N, rfl⟩ : ∃ N, m = N + 3 := ⟨m - 3, by omega⟩
  rw [runProgramAt_eq, hgc, hgo]
  rw [hrun] at hend ⊢
  have hsg : (progSigs ds u).S * n ≤ (mainSt (N + 2)).steps := by
    rw [progSigs_S ds u]; simp only [mainSt]; rw [Nat.add_mul] at hm; omega
  have h := main_correct ds (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) "main" K (progSigs ds u) hFR hK hfpk
    F (foldSs lb') hlb _ (mainSt (N + 2)) mainEnvB (hinv n (N + 2)) hfimp (by simp [Spec.lookup]) hsg n
    (N + 1 - foldDepth lb') (by rw [Nat.add_mul] at hm; omega)
  have hS2 := execStmts_fold_lit (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) mainEnvB lb'
    (d := N + 1 - foldDepth lb') (d' := N + 1) (by omega)
  rcases hr : (Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n } with ⟨r, s'⟩
  try rw [hr] at h
  try rw [hr] at hend
  rcases r with e | v
  · cases e with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hpr, hout, hgf⟩ := h
      have hg' := (gsim0 hS2 _ (by rw [hg]; trivial)).trans hg
      have hcb := callBody_main_panic _ (N + 1) (calleeEnv "main" 0) lb' (initSt (N + 3)) (N + 2) rfl pv true g'
        hg' (gframeO_defers hgf)
      obtain ⟨rfl, -⟩ : pv = .str .string msg ∧ True := by
        unfold PanicRel at hpr; split at hpr
        · exact ⟨by rw [hpr.2], trivial⟩
        · exact hpr.elim
      simp only [gtryCatch, grun_bind, calleeEnv] at hcb ⊢
      rw [hcb]
      exact ⟨by show _ = s'.out; rw [hout]; rfl, hpr⟩
    | ret => exact h.elim
    | fuel => simp [specOut] at hend
    | unsupported => simp [specOut] at hend
    | stuck => simp [specOut] at hend
  · obtain ⟨env', g', hg, hout, hgf, -⟩ := h
    have hg' := (gsim0 hS2 _ (by rw [hg]; trivial)).trans hg
    have hcb := callBody_main_ok _ (N + 1) (calleeEnv "main" 0) lb' (initSt (N + 3)) (N + 2) rfl env' g'
      hg' (gframeO_defers hgf)
    simp only [gtryCatch, grun_bind, calleeEnv] at hcb ⊢
    rw [hcb]
    exact ⟨by show _ = s'.out; rw [hout]; rfl, trivial⟩

/-- **A program validated with folding diverges where its source does.** -/
theorem validateFold_diverge {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program}
    (h : validateFold K p q = true) (hdiv : ∀ n, (Spec.run p n).1 = .fuel) :
    ∀ m, (runProgramAt .gc q m m).1 = .fuel := by
  obtain ⟨q', lb, lb', hq, hmb, -, hqe, hfold, hgc⟩ := validateFold_sound h
  obtain ⟨ds, F, lb0, sts, ses, fs, u, rfl, hc, hlb, hrun, hset⟩ := program_setup_main hq
  rw [mainBody_progOf] at hmb; cases hmb; subst hfold
  rw [replaceMain_progOf] at hqe
  subst hqe
  obtain ⟨hFR, hfpk, hgo, hinv, hfimp⟩ := hset lb'
  intro m
  obtain ⟨n, hn⟩ : ∃ n, n = kszOf ds * (m + 1) + esz F.body := ⟨_, rfl⟩
  obtain ⟨N, hN⟩ : ∃ N, N = K * n + m := ⟨_, rfl⟩
  have hbig : (runProgramAt .gc (progOf sts ses (fs ++ [mainEntry lb']) u) (N + 3) m).1 = .fuel := by
    rw [runProgramAt_eq, hgc, hgo]
    have hcb : ((callBody (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 1 + 1)
        { pkg := "main", file := 0, tenv := [] } mainSig (some lb') none [] false).run.run
        (initSt m)).1 = .error .fuel := by
      cases m with
      | zero => exact callBody_main_zero _ _ _ _ _ rfl
      | succ k =>
        have hs := hdiv n
        rw [hrun] at hs
        have hfu : ((Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n }).1 =
            .error .fuel := by
          revert hs
          rcases (Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n } with ⟨r, s'⟩
          rcases r with e | v
          · cases e <;> simp [specOut]
          · simp [specOut]
        have h := main_fuel ds (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) "main" K (progSigs ds u)
          (kszOf ds) hFR hK (kszOf_ok ds) hfpk F (foldSs lb') hlb _
          (mainSt k) mainEnvB (hinv n k) hfimp (by simp [Spec.lookup]) n (Nat.le_refl _)
          (by show kszOf ds * (k + 1) + esz F.body ≤ n; rw [hn, Nat.mul_succ (kszOf ds) (k + 1)]; omega) hfu (N + 1) (by omega)
        -- The transpiler's body runs out of fuel too: where it does not, it runs as the
        -- folded one (`execStmts_fold_tree`), which does.
        have hx' : ((execStmts (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 1) mainEnvB lb').run.run
            (mainSt k)).1 = .error .fuel := by
          by_cases hnf : GNotFuel ((execStmts (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 1) mainEnvB
              lb').run.run (mainSt k)).1
          · have he := gsim0 (execStmts_fold_tree _ mainEnvB lb' (N + 1)) _ hnf
            rw [he] at h
            rw [h] at hnf; exact hnf.elim
          · revert hnf
            rcases (execStmts (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 1) mainEnvB lb').run.run
              (mainSt k) with ⟨r, g1⟩
            rcases r with e | v
            · cases e <;> simp [GNotFuel]
            · simp [GNotFuel]
        rcases hx : (execStmts (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 1) mainEnvB lb').run.run
          (mainSt k) with ⟨rx, g1⟩
        rw [hx] at hx'
        simp only at hx'
        subst hx'
        exact callBody_main_fuel _ _ _ _ (initSt (k + 1)) k rfl g1 hx
    simp only [gtryCatch, grun_bind]
    rcases hx : (callBody (buildCtx (progOf sts ses (fs ++ [mainEntry lb']) u)) (N + 1 + 1)
        { pkg := "main", file := 0, tenv := [] } mainSig (some lb') none [] false).run.run (initSt m) with ⟨rx, g1⟩
    rw [hx] at hcb
    simp only at hcb
    subst hcb
    rfl
  by_cases hne : (runProgramAt .gc (progOf sts ses (fs ++ [mainEntry lb']) u) m m).1 = .fuel
  · exact hne
  have := runProgramAt_adequate .gc (progOf sts ses (fs ++ [mainEntry lb']) u) (d := m) (d' := N + 3) (f := m)
    (f' := m) (by omega) (Nat.le_refl _) hne
  rw [this] at hbig
  exact absurd hbig hne

/-! ## The tool's verdict (`formal/Validate.lean`, `validate check`) -/

/-- Why `validateFold` rejects `q` against the lowering `lq`: gc's order model changes `q`,
    or the first difference between the lowering and `q` with `main`'s body folded. -/
def whyFold (lq q : Program) : String :=
  if !progEq (Order.gc q) q then "gc's order model changes the transpiler's Go"
  else match mainBody q with
    | some lb' => whyDiffers lq (replaceMain q (foldSs lb'))
    | none => s!"no func main last in the transpiler's file; {whyDiffers lq q}"

/-- The verdict line and exit code of `validate check`, as `check` but deciding
    `validateFold`: `validated K=<k>` (0) exactly when `q` is one file of package main and
    `validateFold k p q` holds at the least `k` the lowering accepts. -/
def checkFold (p : Gala.Spec.Program) (q : Program) : String × UInt32 :=
  checkWith validateFoldWith whyFold p q

end Gala.M6
