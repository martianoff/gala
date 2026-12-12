/-
  # M5 step 5a2: whole programs

  `lowerProgram K p`: the GoCore program the reference lowering gives a whole galaspec
  program, or `none`. On `p`'s declarations after constant folding (`collect`, what
  `Spec.run` runs), it refuses a package-level variable (deferred: the theorems are for
  programs without package-level state) and any declaration outside the subset (an import
  included: the lowered file would not run its initializers); otherwise it is `lowerProg`'s
  file (the functions of the lowered kinds, the structs and sealed types, the standard
  library's excerpt) with `main` added as `lowerMain` lowers it, and `import "fmt"` when
  `main` prints, as the CLI writes it. Every body is checked to be `Body3` and to fit gc's
  scope in the final program, so gc's model leaves it as written (`lowerProgram_gc`).

  `program_correct` and `program_diverge`: the M5 statement (docs/FORMAL_SEMANTICS.MD).
-/
import Gala.M5.MainDiv

namespace Gala.M5

open Gala.GoCore.Full

/-! ## The lowering of a whole program -/

/-- `main`'s entry among the lowered functions. -/
def mainEntry (lb : List Stmt) : String × Sig × List Stmt := ("main", mainSig, lb)

/-- The functions of the lowered kinds and `main`, lowered with `fmt` allowed by `u`. -/
def lowerAll (K : Nat) (ds : Spec.Decls) (F : Spec.Func) (u : Bool) :
    Option (List (String × Sig × List Stmt) × List Stmt) := do
  let fs ← lowerFuns K ds u
  let lb ← lowerMain K ds (progSigs ds u) F
  pure (fs, lb)

/-! ## Integer literals fit `int`

The lowering writes an integer literal as it is (`lowerLit`), and Go gives an untyped
constant in a value position the type `int`, so one outside `[-2^63, 2^63)` is Go gc
rejects. galaspec's run stops `unsupported` at such a literal (`Spec.intLit`), but only when
it evaluates it: `lowerProgram` refuses a program with one anywhere, run or not. -/

/-- `l` is not an integer literal outside `int`. -/
def litFits : Spec.Lit → Bool
  | .int v => decide (Spec.intMin ≤ v ∧ v ≤ Spec.intMax)
  | _ => true

mutual
/-- Every integer literal pattern in `p` fits `int`. -/
def litsP : Spec.Pat → Bool
  | .lit l => litFits l
  | .tuple ps => litsPs ps
  | .extract _ ps => litsPs ps
  | .wild | .name _ | .unsupported _ => true
  termination_by structural p => p
def litsPs : List Spec.Pat → Bool
  | [] => true
  | p :: ps => litsP p && litsPs ps
  termination_by structural ps => ps
end

mutual
/-- Every integer literal in `e`, its patterns' included, fits `int`. -/
def litsE : Spec.Expr → Bool
  | .lit l => litFits l
  | .unary _ e | .paren e | .select e _ | .incdec _ e | .lambda _ _ e | .named _ e => litsE e
  | .binary _ l r => litsE l && litsE r
  | .call c as => litsE c && litsEs as
  | .tuple es | .block es | .interp es => litsEs es
  | .ifExpr c a b => litsE c && litsE a && litsE b
  | .mtch s cs => litsE s && litsCases cs
  | .ifStmt c a b => litsE c && litsE a && litsOE b
  | .ret v => litsOE v
  | .assign _ ts vs => litsEs ts && litsEs vs
  | .decl _ _ _ _ vs => litsEs vs
  | .name _ | .unsupported _ => true
  termination_by structural e => e
def litsEs : List Spec.Expr → Bool
  | [] => true
  | e :: es => litsE e && litsEs es
  termination_by structural es => es
def litsOE : Option Spec.Expr → Bool
  | none => true
  | some e => litsE e
  termination_by structural o => o
def litsCases : List (Spec.Pat × Option Spec.Expr × Spec.Expr) → Bool
  | [] => true
  | (p, g, b) :: cs => litsP p && litsOE g && litsE b && litsCases cs
  termination_by structural cs => cs
end

/-- Every integer literal of `ds` fits `int`: in each function's body and default values,
    and in each struct's and sealed case's field defaults. -/
def litsOK (ds : Spec.Decls) : Bool :=
  let fld (f : Spec.Field) := litsOE f.default
  ds.funcs.all (fun x => litsE x.2.body && x.2.defaults.all litsOE) &&
    ds.structs.all (fun x => x.2.all fld) &&
    ds.sealeds.all (fun x => x.2.all fun v => v.fields.all fld)

/-- **The lowering of a whole program**: see the module docstring. The `fmt` flag is decided
    as for `lowerProg` (`withFmt`), over every body, `main`'s included. -/
def lowerProgram (K : Nat) (p : Spec.Program) : Option Program :=
  match Spec.collect (Spec.foldConstants p) with
  | (ds, gs) =>
    if gs.isEmpty && ds.unsupported.isEmpty && namesOK ds && sealedOK ds && !(declKeys ds).contains "main" &&
        litsOK ds then
      match ds.funcs.lookup "main" with
      | some F =>
        match withFmt (fun r => usesFmt (r.1 ++ [mainEntry r.2])) (fmOK ds) (lowerAll K ds F) with
        | some (u, fs, lb) =>
          if body3Ss lb && fitsAll (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) u then
            some (progOf (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) u)
          else none
        | none => none
      | none => none
    else none

/-- What a lowering that succeeds gives: the `fmt` flag `u` is whether some body calls `fmt`. -/
theorem lowerProgram_some {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    ∃ ds F fs lb u, Spec.collect (Spec.foldConstants p) = (ds, []) ∧ ds.unsupported = [] ∧ namesOK ds = true ∧
      sealedOK ds = true ∧ (declKeys ds).contains "main" = false ∧ ds.funcs.lookup "main" = some F ∧
      lowerFuns K ds u = some fs ∧ lowerMain K ds (progSigs ds u) F = some lb ∧ body3Ss lb = true ∧
      usesFmt (fs ++ [mainEntry lb]) = u ∧
      fitsAll (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) u = true ∧
      q = progOf (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) u := by
  unfold lowerProgram at h
  rcases hc : Spec.collect (Spec.foldConstants p) with ⟨ds, gs⟩
  rw [hc] at h
  simp only at h
  split at h
  case isFalse => cases h
  rename_i hok
  simp only [Bool.and_eq_true, List.isEmpty_iff, Bool.not_eq_true'] at hok
  obtain ⟨⟨⟨⟨⟨hg, hu⟩, hn⟩, hs⟩, hm⟩, -⟩ := hok
  subst hg
  split at h
  case h_2 => cases h
  rename_i F hF
  split at h
  case h_2 => cases h
  rename_i u fs lb hw
  obtain ⟨hlow, huses⟩ := withFmt_some hw
  simp only [lowerAll, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq,
    Prod.mk.injEq] at hlow
  obtain ⟨fs', hfs, lb', hlb, rfl, rfl⟩ := hlow
  split at h
  case isFalse => cases h
  rename_i hb
  simp only [Bool.and_eq_true] at hb
  cases h
  exact ⟨ds, F, fs', lb', u, rfl, hu, hn, hs, hm, hF, hfs, hlb, hb.1, huses, hb.2, rfl⟩

/-- A program some lowered body of which calls `fmt` (a `main` that prints): the flag is
    `true`, the bodies those of the lowering with `fmt` allowed. -/
theorem withFmt_lowerAll {K : Nat} {ds : Spec.Decls} {F : Spec.Func} {fs : List (String × Sig × List Stmt)}
    {lb : List Stmt} (hok : fmOK ds = true) (hl : lowerFuns K ds true = some fs)
    (hm : lowerMain K ds (progSigs ds true) F = some lb) (hu : usesFmt (fs ++ [mainEntry lb]) = true) :
    withFmt (fun r => usesFmt (r.1 ++ [mainEntry r.2])) (fmOK ds) (lowerAll K ds F) = some (true, fs, lb) := by
  simp [withFmt, hok, lowerAll, hl, hm, hu]

/-- **The `fmt` import of a whole program, pinned** (step 5b): the lowered file imports `fmt`
    exactly when some lowered body, `main`'s included, calls it. -/
theorem lowerProgram_fmt {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    ∃ ds fs, q = progOf (progStructs ds) (progSealeds ds) fs (progFmt q) ∧
      (progFmt q = true ↔ ∃ d ∈ fs, fmtSs d.2.2 = true) := by
  obtain ⟨ds, F, fs, lb, u, -, -, -, -, -, -, -, -, -, hu, -, rfl⟩ := lowerProgram_some h
  rw [progFmt_progOf]
  exact ⟨ds, _, rfl, by rw [← hu]; simp [usesFmt]⟩

mutual
/-- A statement of `main` that prints is lowered to code that calls `fmt`. -/
theorem lowerM_fmt {K : Nat} {sg : Sigs} : ∀ (e : Spec.Expr) (κ κ' : String → Option Kind) (l : Stmt),
    lowerM K sg κ e = some (κ', l) → printsM e = true → fmtS l = true
  | .call f args, κ, κ', l, h, hp => by
    cases f with
    | name f =>
      simp only [lowerM] at h
      split at h
      · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq,
          Prod.mk.injEq] at h
        obtain ⟨_, -, _, -, -, rfl⟩ := h
        simp [printS, fmtS, fmtE]
      · cases h
    | _ => simp [printsM] at hp
  | .block ss, κ, κ', l, h, hp => by
    simp only [lowerM, Option.map_eq_some_iff, Prod.mk.injEq] at h
    obtain ⟨⟨κ₁, lb⟩, hlb, -, rfl⟩ := h
    simp only [fmtS]
    exact lowerMs_fmt ss κ κ₁ lb hlb (by simpa [printsM] using hp)
  | .ifStmt c a els, κ, κ', l, h, hp => by
    cases a with
    | block as =>
      obtain ⟨-, as', lc, κ₁, la, le, ha', -, ha, he, rfl⟩ := lowerM_if K sg h
      cases ha'
      rw [printsM_ifBlock, Bool.or_eq_true] at hp
      rcases hp with hp | hp
      · have := lowerMs_fmt as κ κ₁ la ha hp
        cases le <;> simp [fmtS, this]
      · obtain ⟨l', rfl, hl'⟩ := lowerElseM_fmt els κ le he hp
        simp [fmtS, hl']
    | _ => simp [printsM] at hp
  | .lit _, _, _, _, _, hp | .name _, _, _, _, _, hp | .unary .., _, _, _, _, hp | .binary .., _, _, _, _, hp
  | .select .., _, _, _, _, hp | .paren _, _, _, _, _, hp | .tuple _, _, _, _, _, hp | .ifExpr .., _, _, _, _, hp
  | .mtch .., _, _, _, _, hp | .ret _, _, _, _, _, hp | .assign .., _, _, _, _, hp | .incdec .., _, _, _, _, hp
  | .decl .., _, _, _, _, hp | .interp _, _, _, _, _, hp | .lambda .., _, _, _, _, hp | .named .., _, _, _, _, hp
  | .unsupported _, _, _, _, _, hp => by simp [printsM] at hp
theorem lowerElseM_fmt {K : Nat} {sg : Sigs} : ∀ (els : Option Spec.Expr) (κ : String → Option Kind) (le : Option Stmt),
    lowerElseM K sg κ els = some le → printsElseM els = true → ∃ l, le = some l ∧ fmtS l = true
  | some (.block ss), κ, le, h, hp => by
    simp only [lowerElseM, Option.map_eq_some_iff] at h
    obtain ⟨⟨κ₁, lb⟩, hlb, rfl⟩ := h
    exact ⟨_, rfl, by simp only [fmtS]; exact lowerMs_fmt ss κ κ₁ lb hlb (by simpa [printsElseM] using hp)⟩
  | some (.ifStmt c a els), κ, le, h, hp => by
    simp only [lowerElseM, Option.map_eq_some_iff] at h
    obtain ⟨⟨κ₁, l⟩, hl, rfl⟩ := h
    exact ⟨l, rfl, lowerM_fmt (.ifStmt c a els) κ κ₁ l hl (by rwa [printsElseM_if] at hp)⟩
  | none, _, _, _, hp => by simp [printsElseM] at hp
  | some (.lit _), _, _, _, hp | some (.name _), _, _, _, hp | some (.unary ..), _, _, _, hp
  | some (.binary ..), _, _, _, hp | some (.select ..), _, _, _, hp | some (.paren _), _, _, _, hp
  | some (.call ..), _, _, _, hp | some (.tuple _), _, _, _, hp | some (.ifExpr ..), _, _, _, hp
  | some (.mtch ..), _, _, _, hp | some (.ret _), _, _, _, hp | some (.assign ..), _, _, _, hp
  | some (.incdec ..), _, _, _, hp | some (.decl ..), _, _, _, hp | some (.interp _), _, _, _, hp
  | some (.lambda ..), _, _, _, hp | some (.named ..), _, _, _, hp | some (.unsupported _), _, _, _, hp => by
    simp [printsElseM] at hp
theorem lowerMs_fmt {K : Nat} {sg : Sigs} : ∀ (ss : List Spec.Expr) (κ κ' : String → Option Kind) (ls : List Stmt),
    lowerMs K sg κ ss = some (κ', ls) → printsMs ss = true → fmtSs ls = true
  | [], _, _, _, _, hp => by simp [printsMs] at hp
  | s :: ss, κ, κ', ls, h, hp => by
    simp only [lowerMs, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq,
      Prod.mk.injEq] at h
    obtain ⟨⟨κ₁, l⟩, hl, ⟨κ₂, ls'⟩, hls, -, rfl⟩ := h
    simp only [printsMs, Bool.or_eq_true] at hp
    rcases hp with hp | hp
    · simp [fmtSs, lowerM_fmt s κ κ₁ l hl hp]
    · simp [fmtSs, lowerMs_fmt ss κ₁ κ₂ ls' hls hp]
end

/-- **A `main` that prints is lowered to a body that calls `fmt`**: its file imports `fmt`. -/
theorem lowerMain_fmt {K : Nat} {ds : Spec.Decls} {sg : Sigs} {F : Spec.Func} {lb : List Stmt}
    (h : lowerMain K ds sg F = some lb) (hp : mainPrints F = true) : fmtSs lb = true := by
  unfold lowerMain at h
  split at h
  case isFalse => cases h
  unfold mainPrints at hp
  split at h
  case h_2 => cases h
  rename_i ss hb
  rw [hb] at hp
  simp only at hp
  split at h
  case h_2 => cases h
  rename_i κ' lb' hl
  split at h
  case isFalse => cases h
  cases h
  exact lowerMs_fmt ss _ κ' _ hl hp

theorem mainEntry_nodup {ds : Spec.Decls} (hsok : sealedOK ds = true) (hm : (declKeys ds).contains "main" = false)
    (lb : List Stmt) : (declKeys ds ++ [mainEntry lb].map (·.1)).Nodup := by
  refine List.nodup_append.mpr ⟨declKeys_nodup hsok, by simp, ?_⟩
  intro a ha b hb hab
  simp [mainEntry] at hb
  subst hb; subst hab
  simp [ha] at hm

/-- **`FunRel` for a lowered program**, `main` and the `fmt` import added. -/
theorem lowerProgram_funRel {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    ∃ ds, Spec.collect (Spec.foldConstants p) = (ds, []) ∧ FunRel K (progSigs ds (progFmt q)) ds (buildCtx q) "main" := by
  obtain ⟨ds, F, fs, lb, u, hc, -, hok, hsok, hm, -, hfs, -, -, -, -, rfl⟩ := lowerProgram_some h
  rw [progFmt_progOf]
  exact ⟨ds, hc, progOf_funRel hok hsok hfs [mainEntry lb] (by simp [mainEntry, reservedNames])
    (mainEntry_nodup hsok hm lb)⟩

/-- **gc's model leaves a lowered whole program as written** (`lowerProg_gc`'s argument, with
    `main`'s body checked as the others). -/
theorem lowerProgram_gc {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    Order.gc q = q := by
  obtain ⟨ds, F, fs, lb, u, -, -, -, -, -, -, hfs, -, hb3, -, hfit, rfl⟩ := lowerProgram_some h
  simp only [fitsAll, Bool.and_eq_true, List.all_eq_true, Bool.or_eq_true, List.isEmpty_iff] at hfit
  obtain ⟨⟨hf1, hf2⟩, hf3⟩ := hfit
  refine gc_progOf _ _ _ _ (fun d hd => ?_) (fun d hd => fitsSs_sound _ _ (hf1 d hd))
    (fun x hx c hc => bodyFits_sound (hf2 x hx c hc).1) (fun x hx c hc => bodyFits_sound (hf2 x hx c hc).2)
    (fun hne => by
      rcases hf3 with he | ⟨⟨⟨hS, hN⟩, hI⟩, hD⟩
      · exact absurd he hne
      · exact ⟨bodyFits_sound hS, bodyFits_sound hN, bodyFits_sound hI, bodyFits_sound hD⟩)
  rcases List.mem_append.mp hd with hd | hd
  · unfold lowerFuns at hfs
    obtain ⟨x, hx, hxy⟩ := mapM_some_mem' hfs hd
    obtain ⟨_, _, -, -, -, hb⟩ := lowerOne_some hxy
    exact hb
  · simp only [List.mem_singleton] at hd
    subst hd
    exact hb3

/-! ## GoCore's run of a lowered program: the packages -/

theorem forIn_id_inv {α β : Type} (P : β → Prop) : ∀ (L : List α) (b : β) (f : α → β → Id (ForInStep β)),
    P b → (∀ a b, P b → P (f a b).run.value) → P (forIn L b f).run
  | [], b, f, h0, _ => h0
  | a :: L, b, f, h0, hf => by
    rw [List.forIn_cons]
    have := hf a b h0
    rcases hfa : (f a b).run with c | c
    · rw [hfa] at this; simpa [hfa] using this
    · rw [hfa] at this
      simp only [Id.run_bind, hfa]
      exact forIn_id_inv P L c f this hf

/-- The packages GoCore initializes are the program's. -/
theorem pkgOrder_mem (c : Ctx) : ∀ q ∈ pkgOrder c, ∃ p, c.pkgs.get? q = some p := by
  unfold pkgOrder
  simp only [Id.run]
  rw [Std.Legacy.Range.forIn_eq_forIn_range']
  intro q hq
  simp only [bind_pure] at hq
  refine forIn_id_inv (fun o : List String => ∀ q ∈ o, ∃ p, c.pkgs.get? q = some p) _ [] _ (by simp) ?_ q hq
  intro a o ho
  split
  · rename_i q' hf
    have hp := List.find?_some hf
    intro x hx
    simp only [ForInStep.value, Id.run_pure, List.mem_append, List.mem_singleton] at hx
    rcases hx with hx | rfl
    · exact ho x hx
    · simp only [Bool.and_eq_true] at hp
      obtain ⟨-, hp⟩ := hp
      revert hp
      cases h : c.pkgs.get? x <;> simp
  · simpa using ho

/-- A package with no package-level variable and no `init`: initializing it does nothing. -/
theorem initPkg_nop (c : Ctx) (n : Nat) (path : String) (p : PkgCtx) (hp : c.pkgs.get? path = some p)
    (hv : p.vars = #[]) (hi : p.inits = #[]) (g : St) : (initPkg c n path).run.run g = (.ok (), g) := by
  have h1 := hp
  simp only [Std.HashMap.get?_eq_getElem?] at h1
  simp [initPkg, pkgCtx, h1, hv, hi]
  rfl

theorem stdOf_novars (names : Std.HashMap String String) (ses : List (String × Cases)) :
    (buildPkg names (stdOf ses)).vars = #[] ∧ (buildPkg names (stdOf ses)).inits = #[] := by
  unfold stdOf; split <;>
  simp [buildPkg, stdExcerptS, stdExcerpt, stdOptFiles, stdOptionDecls, stdImmFile, stdImmutableDecl, stdGetDecl,
      stdNewImmutableDecl, stdOptTagsDecl, optApplyDecl, optMethodDecl, immSpec, recvBase, immE, optSpec, optCaseSpec,
      tupleSpec, optE]

/-- `main`'s type: a function of no parameter and no result. -/
theorem evalType_mainSig (c : Ctx) (n : Nat) (env : Env) (g : St) :
    (evalType c (n + 2) env (.funcType mainSig)).run.run g = (.ok (.func_ [] [] false), g) := by
  simp [evalType, mainSig, fieldTypes]
  rfl

section MainCall
variable (c : Ctx) (p : PkgCtx) (lb : List Stmt) (hpk : c.pkgs.get? "main" = some p)
  (hobj : p.objs.get? "main" = some (.func 0 [] mainSig (some lb)))
include hpk hobj

/-- `main` as a value. -/
theorem funcVal_main (n : Nat) (g : St) :
    (funcVal c (n + 3) "main" "main" []).run.run g = (.ok (.func_ (.func_ [] [] false) (some (.decl "main" "main" []))), g) := by
  have h1 := hpk; have h2 := hobj
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  simp [funcVal, pkgCtx, h1, h2, fieldListNames, bindTParams, evalType_mainSig]
  rfl

/-- `main`, called: its body. -/
theorem callValue_main (t : Ty) (n : Nat) (g : St) :
    (callValue c (n + 1) (.func_ t (some (.decl "main" "main" []))) [] false).run.run g =
      (callBody c n { pkg := "main", file := 0, tenv := [] } mainSig (some lb) none [] false).run.run g := by
  have h1 := hpk; have h2 := hobj
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  unfold callValue
  simp [show ("main" : String) ≠ stdPath by simp [stdPath], pkgCtx, h1, h2, bindTParams, fieldListNames]

end MainCall

/-- **`main`'s body, called**: one step, a list of deferred calls of its own; ending
    normally with that list still empty, the call returns nothing. -/
theorem callBody_main_ok (c : Ctx) (n : Nat) (env : Env) (lb : List Stmt) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (env' : Env) (g1 : St)
    (hb : (execStmts c n env.push lb).run.run { g with steps := k, defers := [] :: g.defers } = (.ok env', g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 1) env mainSig (some lb) none [] false).run.run g = (.ok [], { g1 with defers := g.defers }) := by
  rw [mainSig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [List.flatMap_nil, List.isEmpty_nil, ite_true, List.length_nil, bne_self_eq_false, Bool.false_eq_true,
    ite_false, List.forIn_nil, run_pureM, grun_bind, List.mapM_nil, List.zip_nil_left, gtryCatch, gget_run, gmodify_run]
  rw [hb]
  simp [gget_run, gmodify_run, hd, grun_bind]
  rfl

/-- **... and when it panics**, with its list of deferred calls still empty. -/
theorem callBody_main_panic (c : Ctx) (n : Nat) (env : Env) (lb : List Stmt) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (pv : Val) (rt : Bool) (g1 : St)
    (hb : (execStmts c n env.push lb).run.run { g with steps := k, defers := [] :: g.defers } = (.error (.panic pv rt), g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 1) env mainSig (some lb) none [] false).run.run g =
      (.error (.panic pv rt), { g1 with defers := g.defers }) := by
  rw [mainSig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [List.flatMap_nil, List.isEmpty_nil, ite_true, List.length_nil, bne_self_eq_false, Bool.false_eq_true,
    ite_false, List.forIn_nil, run_pureM, grun_bind, List.mapM_nil, List.zip_nil_left, gtryCatch, gget_run, gmodify_run]
  rw [hb]
  simp only [run_pureM]
  simp [gget_run, gmodify_run, hd, grun_bind]
  rfl

/-- **... and when it runs out of fuel.** -/
theorem callBody_main_fuel (c : Ctx) (n : Nat) (env : Env) (lb : List Stmt) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (g1 : St)
    (hb : (execStmts c n env.push lb).run.run { g with steps := k, defers := [] :: g.defers } = (.error .fuel, g1)) :
    ((callBody c (n + 1) env mainSig (some lb) none [] false).run.run g).1 = .error .fuel := by
  rw [mainSig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [List.flatMap_nil, List.isEmpty_nil, ite_true, List.length_nil, bne_self_eq_false, Bool.false_eq_true,
    ite_false, List.forIn_nil, run_pureM, grun_bind, List.mapM_nil, List.zip_nil_left, gtryCatch, gget_run, gmodify_run]
  rw [hb]
  rfl

theorem callBody_main_zero (c : Ctx) (n : Nat) (env : Env) (lb : List Stmt) (g : St) (hk : g.steps = 0) :
    ((callBody c (n + 1) env mainSig (some lb) none [] false).run.run g).1 = .error .fuel := by
  rw [mainSig, callBody.eq_2]
  exact grun_bind_fuel (gtick_zero g hk)

/-- **The context GoCore builds for a lowered whole program**: package `main` is the main
    one and declares `main` as lowered; no package has a package-level variable or an
    `init`; no package is `fmt`; and where `main` prints, its file imports `fmt`. -/
theorem progOf_ctx {K : Nat} {ds : Spec.Decls} {fs0 : List (String × Sig × List Stmt)} (hok : namesOK ds = true)
    (hsok : sealedOK ds = true) {fm : Bool} (hfs : lowerFuns K ds fm = some fs0) (hm : (declKeys ds).contains "main" = false)
    (lb : List Stmt) (fmt : Bool) :
    (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ [mainEntry lb]) fmt)).main = "main" ∧
    (∃ p, (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ [mainEntry lb]) fmt)).pkgs.get? "main" = some p ∧
      p.objs.get? "main" = some (.func 0 [] mainSig (some lb))) ∧
    (∀ path p, (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ [mainEntry lb]) fmt)).pkgs.get? path = some p →
      p.vars = #[] ∧ p.inits = #[]) ∧
    (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ [mainEntry lb]) fmt)).pkgs.get? "fmt" = none ∧
    (fmt = true →
      importOf (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ [mainEntry lb]) fmt)) (calleeEnv "main" 0) "fmt" =
        some "fmt") := by
  have hkeys0 : fs0.map (·.1) = kindNames ds := mapM_some_map hfs _ _ fun x y hy => lowerOne_fst hy
  have hok' := hok
  simp only [namesOK, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq, List.any_eq_false,
    List.all_eq_true] at hok'
  obtain ⟨⟨⟨⟨-, hres⟩, -⟩, -⟩, -⟩ := hok'
  have hinit : ∀ d ∈ fs0 ++ [mainEntry lb], d.1 ≠ "init" := by
    intro d hd he
    rcases List.mem_append.mp hd with hd | hd
    · have hm' : d.1 ∈ kindNames ds := by rw [← hkeys0]; exact List.mem_map_of_mem hd
      have := hres _ (List.mem_append_left _ hm')
      rw [he] at this; exact absurd (by decide) this
    · simp only [List.mem_singleton] at hd; subst hd; simp [mainEntry] at he
  obtain ⟨names, -, hmain, -, hfmtN⟩ := buildCtx_progOf (progStructs ds) (progSealeds ds) (fs0 ++ [mainEntry lb]) fmt
  obtain ⟨hobjs, -, himps, -, -⟩ := buildPkg_main names _ _ _ hinit fmt
  refine ⟨by simp [buildCtx, progOf, mainPkg], ⟨_, hmain, ?_⟩, ?_, ?_, ?_⟩
  · rw [Std.HashMap.get?_eq_getElem?, hobjs]
    refine insAll_mem ?_ ?_ ∅
    · rw [entries_keys]
      have : (progStructs ds).map (·.1) ++ (progSealeds ds).flatMap sealedKeys ++ (fs0 ++ [mainEntry lb]).map (·.1) =
          declKeys ds ++ [mainEntry lb].map (·.1) := by
        simp only [List.map_append, hkeys0, declKeys, List.append_assoc]
      rw [this]; exact mainEntry_nodup hsok hm lb
    · exact List.mem_flatMap.mpr ⟨funDecl (mainEntry lb), by simp [mainDecls], by simp [funDecl, dEntries, mainEntry]⟩
  · intro path p hp
    simp only [buildCtx, Std.HashMap.get?_eq_getElem?] at hp
    rcases foldl_insert_val _ _ _ _ _ _ hp with h0 | ⟨pk, hpk, rfl⟩
    · simp at h0
    · simp only [progOf, List.mem_cons] at hpk
      rcases hpk with rfl | hpk
      · exact (buildPkg_main _ _ _ _ hinit fmt).2.2.2
      · split at hpk
        · simp only [List.mem_singleton] at hpk; subst hpk; exact stdOf_novars _ _
        · simp at hpk
  · simp only [buildCtx, Std.HashMap.get?_eq_getElem?]
    rw [foldl_insert_not_mem]
    · simp
    · intro pk hpk
      simp only [progOf, List.mem_cons] at hpk
      rcases hpk with rfl | hpk
      · simp [mainPkg]
      · split at hpk
        · simp only [List.mem_singleton] at hpk; subst hpk
          unfold stdOf; split <;> simp [stdExcerpt, stdExcerptS]
        · simp at hpk
  · intro hf; subst hf
    have hmain' := hmain
    rw [Std.HashMap.get?_eq_getElem?] at hmain'
    simp [importOf, calleeEnv, hmain', himps, hfmtN, List.lookup]

theorem gforIn_nop {α β : Type} (b : β) (f : α → β → GM (ForInStep β)) :
    ∀ (L : List α), (∀ a ∈ L, ∀ g, (f a b).run.run g = (.ok (.yield b), g)) → ∀ g, (forIn L b f).run.run g = (.ok b, g)
  | [], _, g => rfl
  | a :: L, hf, g => by
    rw [List.forIn_cons, grun_bind, hf a (by simp) g]
    exact gforIn_nop b f L (fun a' ha' => hf a' (by simp [ha'])) g

section RunGo
variable {c : Ctx} {p : PkgCtx} {lb : List Stmt} (hmain : c.main = "main") (hpk : c.pkgs.get? "main" = some p)
  (hobj : p.objs.get? "main" = some (.func 0 [] mainSig (some lb)))
  (hnov : ∀ path p, c.pkgs.get? path = some p → p.vars = #[] ∧ p.inits = #[])
include hmain hpk hobj hnov

/-- GoCore's run of the program, up to `main`'s body: the packages initialized (nothing to
    do), `main` called (one step, its own list of deferred calls). -/
theorem runGo_main (N : Nat) (g : St) :
    (runGo c (N + 3)).run.run g = (tryCatch (do
        let _ ← callBody c (N + 2) { pkg := "main", file := 0, tenv := [] } mainSig (some lb) none [] false
        pure none) fun
      | .panic v runtime => do
        let text ← if runtime then asStr v else panicText c (N + 3) v
        pure (some text)
      | e => throw e : GM (Option String)).run.run g := by
  unfold runGo initLoop
  simp only [gtryCatch, grun_bind]
  rw [gforIn_nop _ _ _ (fun path hp g' => by
    rw [grun_bind]
    obtain ⟨p', hp'⟩ := pkgOrder_mem c path hp
    obtain ⟨hv, hi⟩ := hnov path p' hp'
    rw [initPkg_nop c _ path p' hp' hv hi]
    rfl) g]
  simp only
  rw [hmain, funcVal_main c p lb hpk hobj N g]
  simp only
  rw [callValue_main c p lb hpk hobj _ (N + 2) g]
  rfl

end RunGo

/-! ## galaspec's run of a program with no package-level variable -/

/-- How galaspec's `run` reads the end of `main`'s body (`runIn` takes a `return`'s value). -/
def specOut : Except Spec.Stop Spec.Val × Spec.St → Spec.Outcome × String
  | (.ok _, s) => (.ok, s.out)
  | (.error (.ret _), s) => (.ok, s.out)
  | (.error (.panic c m), s) => (.panic c m, s.out)
  | (.error .fuel, s) => (.fuel, s.out)
  | (.error (.unsupported k m), s) => (.unsupported k m, s.out)
  | (.error (.stuck m), s) => (.stuck m, s.out)

/-- **galaspec's run of a program with no import, no package-level variable and a `main` of
    no parameter and no result** is `main`'s body, from no local, no global, no output. -/
theorem spec_run_main {p : Spec.Program} {ds : Spec.Decls} {F : Spec.Func}
    (hc : Spec.collect (Spec.foldConstants p) = (ds, [])) (hu : ds.unsupported = [])
    (hF : ds.funcs.lookup "main" = some F) (hpar : F.params = []) (hres : F.result = none) (n : Nat) :
    Spec.run p n = specOut ((Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n }) := by
  unfold Spec.run Spec.runM
  rw [hc]
  simp only [hu, List.find?_nil, hF]
  have hig : ∀ s, (Spec.initGlobals ds n []).run.run s = (.ok (), s) := by
    intro s; unfold Spec.initGlobals; rfl
  simp only [Spec.run_bind_eq, hig, run_discard]
  rw [Spec.callFunc.eq_def]
  simp only [hpar, hres, List.length_nil, bne_self_eq_false, Bool.false_eq_true, ite_false, List.forIn_nil,
    Spec.run_bind_eq, run_pureM, List.zip_nil_left, List.foldl_nil, Spec.runIn_run, Spec.run_tryCatch_eq]
  rcases (Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n } with ⟨r, t⟩
  rcases r with e | v
  · cases e <;> rfl
  · rfl

/-! ## The whole-program theorems -/

/-- How the two runs end alike: both normally, or both with a panic whose text GoCore prints
    is galaspec's message (`PanicRel`: a runtime panic, integer division by zero or a
    negative shift amount). -/
def ProgOut : Spec.Outcome → Outcome → Prop
  | .ok, .ok => True
  | .panic c t, .panic t' => PanicRel c t (.str .string t')
  | _, _ => False

theorem lowerMain_sig {K : Nat} {ds : Spec.Decls} {sg : Sigs} {F : Spec.Func} {lb : List Stmt}
    (h : lowerMain K ds sg F = some lb) : F.params = [] ∧ F.result = none := by
  unfold lowerMain at h
  split at h
  · rename_i hc
    obtain ⟨hp, hr, -⟩ := hc
    exact ⟨List.isEmpty_iff.mp hp, Option.isNone_iff_eq_none.mp hr⟩
  · cases h

/-- The state GoCore runs `main`'s body from, with `k` steps left. -/
def mainSt (k : Nat) : St := { initSt (k + 1) with steps := k, defers := [] :: (initSt (k + 1)).defers }

/-- The environment of `main`'s body. -/
def mainEnvB : Env := (calleeEnv "main" 0).push

/-- The facts the two theorems share: the context GoCore builds meets `FunRel`, runs `main`
    as `runGo_main` says, and relates the start of `main`'s body to galaspec's (`Inv3`). -/
theorem program_setup {K : Nat} {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q) :
    ∃ ds F lb, Spec.collect (Spec.foldConstants p) = (ds, []) ∧
      FunRel K (progSigs ds (progFmt q)) ds (buildCtx q) "main" ∧ lowerMain K ds (progSigs ds (progFmt q)) F = some lb ∧
      (buildCtx q).pkgs.get? "fmt" = none ∧
      (∀ n, Spec.run p n = specOut ((Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n })) ∧
      (∀ N g, (runGo (buildCtx q) (N + 3)).run.run g = (tryCatch (do
        let _ ← callBody (buildCtx q) (N + 2) { pkg := "main", file := 0, tenv := [] } mainSig (some lb) none [] false
        pure none) fun
          | .panic v runtime => do
            let text ← if runtime then asStr v else panicText (buildCtx q) (N + 3) v
            pure (some text)
          | e => throw e : GM (Option String)).run.run g) ∧
      (∀ n k, Inv3 (buildCtx q) "main" (progSigs ds (progFmt q)) (fun _ => none)
        ({ locals := [], globals := [], out := "", steps := n } : Spec.St).toCore (mainSt k) mainEnvB) ∧
      (mainPrints F = true → importOf (buildCtx q) mainEnvB "fmt" = some "fmt") := by
  obtain ⟨ds, F, fs, lb, u, hc, hu, hok, hsok, hm, hF, hfs, hlb, -, huses, -, rfl⟩ := lowerProgram_some hq
  rw [progFmt_progOf]
  have hFR := progOf_funRel hok hsok hfs [mainEntry lb] (by simp [mainEntry, reservedNames])
    (mainEntry_nodup hsok hm lb)
  obtain ⟨hmainC, ⟨pm, hpk, hobj⟩, hnov, hfpk, hfimp⟩ := progOf_ctx hok hsok hfs hm lb u
  have hpu : mainPrints F = true → u = true := fun hp => by
    rw [← huses]; simp [usesFmt, mainEntry, lowerMain_fmt hlb hp]
  obtain ⟨hpar, hres⟩ := lowerMain_sig hlb
  obtain ⟨p', hp', hobjs, -⟩ := hFR.pkg
  rw [hpk] at hp'; cases hp'
  refine ⟨ds, F, lb, hc, hFR, hlb, hfpk, spec_run_main hc hu hF hpar hres, runGo_main hmainC hpk hobj hnov,
    fun n k => ?_, fun h => (importOf_push _ _ _).trans (hfimp (hpu h))⟩
  refine ⟨⟨(fun x k hk => by simp at hk), rfl, predeclared_callee _ "main" 0 pm hpk hobjs⟩, rfl, rfl, fun x _ =>
    ⟨by simp [Spec.lookup], fun _ => by simp [mainEnvB, calleeEnv, Env.push, Env.lookup, List.findSome?]⟩,
    fun f _ => by simp [Spec.lookup], rfl, fun S fs hS => ?_,
    fun hm => (importOf_push _ _ _).trans ((hFR.fmt hm).2 pm "main" 0 [] mainSig (some lb) hpk hobj)⟩
  exact (importOf_push _ _ _).trans (hFR.std S fs hS pm "main" 0 [] mainSig (some lb) hpk hobj)

/-- **M5: whole programs, forward.** A program `p` the reference lowering accepts
    (`lowerProgram K p = some q`; `K ≥ 11`), run by GoCore in an operand order `ord` that
    leaves `q` as written (gc's does: `program_correct_gc`): wherever galaspec's run with
    `n` steps ends normally or with a panic, GoCore's run with every depth and fuel `m`
    from `(K + S) * n + 3` on (`S` the program's step factor, `progS`) ends the same way
    (`ProgOut`: normally, or with the panic text galaspec's message) and prints the same
    output. Nothing is claimed where galaspec runs out of fuel or stops `stuck` or
    `unsupported`. GoCore's fidelity to `go run` is tested, not proved; its model of `fmt`
    is trusted; that the lowering is what the transformer writes is M6. -/
theorem program_correct {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q)
    {ord : Order} (hord : ord q = q) {n : Nat}
    (hend : (Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) :
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt ord q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt ord q m m).1 := by
  obtain ⟨ds, F, lb, hc, hFR, hlb, hfpk, hrun, hgo, hinv, hfimp⟩ := program_setup hq
  intro m hm
  rw [hc] at hm
  simp only at hm
  obtain ⟨N, rfl⟩ : ∃ N, m = N + 3 := ⟨m - 3, by omega⟩
  rw [runProgramAt_eq, hord, hgo]
  rw [hrun] at hend ⊢
  have hsg : (progSigs ds (progFmt q)).S * n ≤ (mainSt (N + 2)).steps := by
    rw [progSigs_S ds (progFmt q)]; simp only [mainSt]; rw [Nat.add_mul] at hm; omega
  have h := main_correct ds (buildCtx q) "main" K (progSigs ds (progFmt q)) hFR hK hfpk F lb hlb _ (mainSt (N + 2)) mainEnvB
    (hinv n (N + 2)) hfimp (by simp [Spec.lookup]) hsg n (N + 1) (by rw [Nat.add_mul] at hm; omega)
  rcases hr : (Spec.eval ds n F.body).run.run { locals := [], globals := [], out := "", steps := n } with ⟨r, s'⟩
  try rw [hr] at h
  try rw [hr] at hend
  rcases r with e | v
  · cases e with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hpr, hout, hgf⟩ := h
      have hcb := callBody_main_panic (buildCtx q) (N + 1) (calleeEnv "main" 0) lb (initSt (N + 3)) (N + 2) rfl pv true g'
        hg (gframeO_defers hgf)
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
    have hcb := callBody_main_ok (buildCtx q) (N + 1) (calleeEnv "main" 0) lb (initSt (N + 3)) (N + 2) rfl env' g'
      hg (gframeO_defers hgf)
    simp only [gtryCatch, grun_bind, calleeEnv] at hcb ⊢
    rw [hcb]
    exact ⟨by show _ = s'.out; rw [hout]; rfl, trivial⟩

/-- **M5: whole programs, divergence.** A program `p` the reference lowering accepts, on
    which galaspec runs out of fuel with every budget `n`: GoCore's run of the lowering, in
    an operand order that leaves it as written, runs out of fuel at every depth and fuel
    `m`. The proof gives galaspec `kszOf ds * (m + 1) + esz` of `main`'s body steps
    (`main_fuel`) and GoCore a depth large enough, then brings the depth down with GoCore's
    fuel adequacy (`runProgramAt_adequate`). -/
theorem program_diverge {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q)
    {ord : Order} (hord : ord q = q) (hdiv : ∀ n, (Spec.run p n).1 = .fuel) :
    ∀ m, (runProgramAt ord q m m).1 = .fuel := by
  obtain ⟨ds, F, lb, hc, hFR, hlb, hfpk, hrun, hgo, hinv, hfimp⟩ := program_setup hq
  intro m
  obtain ⟨n, hn⟩ : ∃ n, n = kszOf ds * (m + 1) + esz F.body := ⟨_, rfl⟩
  obtain ⟨N, hN⟩ : ∃ N, N = K * n + m := ⟨_, rfl⟩
  have hbig : (runProgramAt ord q (N + 3) m).1 = .fuel := by
    rw [runProgramAt_eq, hord, hgo]
    have hcb : ((callBody (buildCtx q) (N + 1 + 1) { pkg := "main", file := 0, tenv := [] } mainSig (some lb) none [] false).run.run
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
        have h := main_fuel ds (buildCtx q) "main" K (progSigs ds (progFmt q)) (kszOf ds) hFR hK (kszOf_ok ds) hfpk F lb hlb _
          (mainSt k) mainEnvB (hinv n k) hfimp (by simp [Spec.lookup]) n (Nat.le_refl _)
          (by show kszOf ds * (k + 1) + esz F.body ≤ n; rw [hn, Nat.mul_succ (kszOf ds) (k + 1)]; omega) hfu (N + 1) (by omega)
        rcases hx : (execStmts (buildCtx q) (N + 1) mainEnvB lb).run.run (mainSt k) with ⟨rx, g1⟩
        rw [hx] at h
        simp only at h
        subst h
        exact callBody_main_fuel _ _ _ _ (initSt (k + 1)) k rfl g1 hx
    simp only [gtryCatch, grun_bind]
    rcases hx : (callBody (buildCtx q) (N + 1 + 1) { pkg := "main", file := 0, tenv := [] } mainSig (some lb) none [] false).run.run
        (initSt m) with ⟨rx, g1⟩
    rw [hx] at hcb
    simp only at hcb
    subst hcb
    rfl
  by_cases hne : (runProgramAt ord q m m).1 = .fuel
  · exact hne
  have := runProgramAt_adequate ord q (d := m) (d' := N + 3) (f := m) (f' := m) (by omega) (Nat.le_refl _) hne
  rw [this] at hbig
  exact absurd hbig hne

/-- **The M5 statement, forward, in gc's order of evaluation**: its only hypothesis is the
    lowering (`program_correct` with gc's order, which leaves the lowered program as written,
    `lowerProgram_gc`). `K ≥ 11` is the lowering's constant: GoCore's depth per galaspec level,
    which also bounds what it lowers (call-free expressions' depth, `lowerLeaf`; a `match`
    of `m` arms from `matchK m ≤ K` on); a larger `K` lowers more programs and asks GoCore
    for more depth. -/
theorem program_correct_gc {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q)
    (n : Nat) (hend : (Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) :
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 :=
  program_correct hK hq (lowerProgram_gc hq) hend

/-- **The M5 statement, divergence, in gc's order of evaluation**: its only hypothesis is the
    lowering. -/
theorem program_diverge_gc {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q)
    (hdiv : ∀ n, (Spec.run p n).1 = .fuel) : ∀ m, (runProgramAt .gc q m m).1 = .fuel :=
  program_diverge hK hq (lowerProgram_gc hq) hdiv

end Gala.M5
