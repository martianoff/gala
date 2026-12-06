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

/-- **The lowering of a whole program**: see the module docstring. -/
def lowerProgram (K : Nat) (p : Spec.Program) : Option Program :=
  match Spec.collect (Spec.foldConstants p) with
  | (ds, gs) =>
    if gs.isEmpty && ds.unsupported.isEmpty && namesOK ds && sealedOK ds && !(declKeys ds).contains "main" then
      match ds.funcs.lookup "main", lowerFuns K ds with
      | some F, some fs =>
        match lowerMain K ds (progSigs ds) F with
        | some lb =>
          if body3Ss lb && fitsAll (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) (mainPrints F) then
            some (progOf (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) (mainPrints F))
          else none
        | none => none
      | _, _ => none
    else none

/-- What a lowering that succeeds gives. -/
theorem lowerProgram_some {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    ∃ ds F fs lb, Spec.collect (Spec.foldConstants p) = (ds, []) ∧ ds.unsupported = [] ∧ namesOK ds = true ∧
      sealedOK ds = true ∧ (declKeys ds).contains "main" = false ∧ ds.funcs.lookup "main" = some F ∧
      lowerFuns K ds = some fs ∧ lowerMain K ds (progSigs ds) F = some lb ∧ body3Ss lb = true ∧
      fitsAll (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) (mainPrints F) = true ∧
      q = progOf (progStructs ds) (progSealeds ds) (fs ++ [mainEntry lb]) (mainPrints F) := by
  unfold lowerProgram at h
  rcases hc : Spec.collect (Spec.foldConstants p) with ⟨ds, gs⟩
  rw [hc] at h
  simp only at h
  split at h
  case isFalse => cases h
  rename_i hok
  simp only [Bool.and_eq_true, List.isEmpty_iff, Bool.not_eq_true'] at hok
  obtain ⟨⟨⟨⟨hg, hu⟩, hn⟩, hs⟩, hm⟩ := hok
  subst hg
  split at h
  case h_2 => cases h
  rename_i F fs hF hfs
  split at h
  case h_2 => cases h
  rename_i lb hlb
  split at h
  case isFalse => cases h
  rename_i hb
  simp only [Bool.and_eq_true] at hb
  cases h
  exact ⟨ds, F, fs, lb, rfl, hu, hn, hs, hm, hF, hfs, hlb, hb.1, hb.2, rfl⟩

theorem mainEntry_nodup {ds : Spec.Decls} (hsok : sealedOK ds = true) (hm : (declKeys ds).contains "main" = false)
    (lb : List Stmt) : (declKeys ds ++ [mainEntry lb].map (·.1)).Nodup := by
  refine List.nodup_append.mpr ⟨declKeys_nodup hsok, by simp, ?_⟩
  intro a ha b hb hab
  simp [mainEntry] at hb
  subst hb; subst hab
  simp [ha] at hm

/-- **`FunRel` for a lowered program**, `main` and the `fmt` import added. -/
theorem lowerProgram_funRel {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    ∃ ds, Spec.collect (Spec.foldConstants p) = (ds, []) ∧ FunRel K (progSigs ds) ds (buildCtx q) "main" := by
  obtain ⟨ds, F, fs, lb, hc, -, hok, hsok, hm, -, hfs, -, -, -, rfl⟩ := lowerProgram_some h
  exact ⟨ds, hc, progOf_funRel hok hsok hfs [mainEntry lb] (by simp [mainEntry, reservedNames])
    (mainEntry_nodup hsok hm lb) (mainPrints F)⟩

/-- **gc's model leaves a lowered whole program as written** (`lowerProg_gc`'s argument, with
    `main`'s body checked as the others). -/
theorem lowerProgram_gc {K : Nat} {p : Spec.Program} {q : Program} (h : lowerProgram K p = some q) :
    Order.gc q = q := by
  obtain ⟨ds, F, fs, lb, -, -, -, -, -, -, hfs, -, hb3, hfit, rfl⟩ := lowerProgram_some h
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

end Gala.M5
