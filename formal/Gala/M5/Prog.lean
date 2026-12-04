/-
  # M5 step 3d (b): the lowering of a whole program

  `lowerProg K ds`: the GoCore program the reference lowering gives the functions of a
  galaspec program, one package `main` with one file, a `func` per function, each lowered
  by `lowerFun` with the program's own signatures (`progSigs`). A function whose signature
  is not of the lowered kinds (`sigOf` is `none`: `main`, a function returning nothing, one
  with a parameter or result of another type) is skipped: no lowered body can call it, as
  `lowerC` lowers only calls of functions `progSigs` declares. Step 5 widens this to
  `main`. Every other function must lower, or the program does not.

  Checks, each what `FunRel` or the order result needs:
  * the names are pairwise distinct (`buildPkg` keeps the last of two);
  * no declared name is `true`, `false`, `int`, `bool` or `string` (the lowering's names
    for them), or `init` (which Go does not declare as a function);
  * no declared name is a temporary's (`isTmp`);
  * every lowered body is `Body3`, the order predicate, and fits the scope gc's rewrite
    gives it (`fitsSs`, proved sound by `fitsSs_sound`): requirements, so the theorems
    about lowered programs take no hypothesis about the order.

  `lowerProg_funRel`: the context GoCore builds from the lowered program meets `FunRel`.
  `lowerProg_gc`: gc's model of the order leaves the lowered program as written. `Inv3`'s
  hypothesis that no galaspec global is named after a lowered function stays a hypothesis,
  which step 5 discharges from the initial state.

  Step 4a: the program's structs whose fields have kinds (`progStructs`, the table
  `structTable ds`) are declared in `main`'s file as the transformer writes them
  (`typeDecl`), and when there is one the file imports `martianoff/gala/std` and the
  program holds the standard library's excerpt (`stdExcerpt`). The checks widen to them:
  struct and function names all distinct, no struct reserved or named like a local type,
  each struct's fields distinct, nothing named `std` beside the import. The transformer's
  file always uses `std` (every struct's generated `String` calls `std.FormatStruct`); the
  lowering leaves the generated methods no lowered code calls out (M6's normalization), so
  with only `var` fields its import is unused, which Go rejects and GoCore does not check.
  `lowerProg_funRel` proves `FunRel.structs` and
  `FunRel.std` for the table, and `lowerProg_gc` covers the excerpt's bodies and the type
  declarations.
-/
import Gala.M5.CallOrder
import Gala.M5.Loop

namespace Gala.M5

open Gala.GoCore.Full

/-! ## Fitting gc's scope, decided

`FitsSs` (the order result's hypothesis that a body fits the scope gc's rewrite gives it)
as a check the lowering runs (`fitsSs`), proved sound (`fitsSs_sound`). -/

open Hoist in
/-- A call of a function, not a conversion or a builtin. -/
def isCallKind : CallKind → Bool
  | .call => true
  | _ => false

theorem isCallKind_eq {k : Hoist.CallKind} (h : isCallKind k = true) : k = .call := by
  cases k <;> simp_all [isCallKind]

open Hoist in
mutual
/-- `FitsE`, decided. -/
def fitsE (s : Scope) : Expr → Bool
  | .ident x => !changeableName s x
  | .paren x | .unary _ x => fitsE s x
  | .binary _ x y => fitsE s x && fitsE s y
  | .call (.ident f) args _ => isCallKind (callKind s (.ident f)) && !changeableName s f &&
      singleResult s (.ident f) && fitsEs s args
  | .call (.funcLit sig b) args _ => resultCount sig == 1 && fitsSs (litScope s sig) b && fitsEs s args
  | .call (.selector (.ident q) m) args _ => isCallKind (callKind s (.selector (.ident q) m)) &&
      singleResult s (.selector (.ident q) m) && !isFmtFunc s (.selector (.ident q) m) &&
      isPkgFunc s (.selector (.ident q) m) && fitsEs s args
  | .call (.selector y m) args _ => isCallKind (callKind s (.selector y m)) && singleResult s (.selector y m) &&
      fitsE s y && fitsEs s args
  | .selector (.ident q) _ => (s.import? q).isNone && !changeableName s q
  | .selector x _ => fitsE s x
  | .composite _ elts => fitsEs s elts
  | .keyValue _ v => fitsE s v
  | _ => true
def fitsEs (s : Scope) : List Expr → Bool
  | [] => true
  | a :: as => fitsE s a && fitsEs s as
/-- `FitsS`, decided. -/
def fitsS (s : Scope) : Stmt → Bool
  | .decl (.value false [.mk [_] none [e]]) => fitsE s e
  | .ret es => fitsEs s es
  | .block ss => fitsSs s ss
  | .if_ _ c b els => fitsE s c && fitsSs s b && fitsOS s els
  | .assign _ lhs rhs => fitsEs s lhs && fitsEs s rhs
  | .for_ _ _ _ b => fitsSs s b
  | _ => true
def fitsSs (s : Scope) : List Stmt → Bool
  | [] => true
  | st :: ss => fitsS s st && fitsSs (afterS s st) ss
def fitsOS (s : Scope) : Option Stmt → Bool
  | none => true
  | some st => fitsS s st
end

open Hoist in
theorem fitsE_callSel {s : Scope} {y : Expr} {m : String} {args : List Expr} {d : Bool} (hy : ∀ q, y ≠ .ident q) :
    fitsE s (.call (.selector y m) args d) =
      (isCallKind (callKind s (.selector y m)) && singleResult s (.selector y m) && fitsE s y && fitsEs s args) := by
  cases y <;> first | exact absurd rfl (hy _) | rfl

open Hoist in
theorem FitsE_callSel {s : Scope} {y : Expr} {m : String} {args : List Expr} {d : Bool} (hy : ∀ q, y ≠ .ident q) :
    FitsE s (.call (.selector y m) args d) =
      (callKind s (.selector y m) = .call ∧ singleResult s (.selector y m) = true ∧ FitsE s y ∧ FitsEs s args) := by
  cases y <;> first | exact absurd rfl (hy _) | rfl

open Hoist in
theorem fitsE_sel {s : Scope} {x : Expr} {F : String} (hx : ∀ q, x ≠ .ident q) :
    fitsE s (.selector x F) = fitsE s x := by
  cases x <;> first | exact absurd rfl (hx _) | rfl

open Hoist in
theorem FitsE_sel {s : Scope} {x : Expr} {F : String} (hx : ∀ q, x ≠ .ident q) :
    FitsE s (.selector x F) = FitsE s x := by
  cases x <;> first | exact absurd rfl (hx _) | rfl

open Hoist in
mutual
theorem fitsE_sound (s : Scope) : ∀ e, fitsE s e = true → FitsE s e
  | .ident x, h => by simpa [fitsE, FitsE] using h
  | .paren x, h => by simp only [fitsE, FitsE] at h ⊢; exact fitsE_sound s x h
  | .unary _ x, h => by simp only [fitsE, FitsE] at h ⊢; exact fitsE_sound s x h
  | .binary _ x y, h => by
    simp only [fitsE, FitsE, Bool.and_eq_true] at h ⊢
    exact ⟨fitsE_sound s x h.1, fitsE_sound s y h.2⟩
  | .call (.ident f) args _, h => by
    simp only [fitsE, FitsE, Bool.and_eq_true, Bool.not_eq_true'] at h ⊢
    exact ⟨isCallKind_eq h.1.1.1, h.1.1.2, h.1.2, fitsEs_sound s args h.2⟩
  | .call (.funcLit sig b) args _, h => by
    simp only [fitsE, FitsE, Bool.and_eq_true, beq_iff_eq] at h ⊢
    exact ⟨h.1.1, fitsSs_sound _ b h.1.2, fitsEs_sound s args h.2⟩
  | .call (.selector y m) args _, h => by
    by_cases hi : ∃ q, y = .ident q
    · obtain ⟨q, rfl⟩ := hi
      simp only [fitsE, FitsE, Bool.and_eq_true, Bool.not_eq_true'] at h ⊢
      exact ⟨isCallKind_eq h.1.1.1.1, h.1.1.1.2, h.1.1.2, h.1.2, fitsEs_sound s args h.2⟩
    · have hy : ∀ q, y ≠ .ident q := fun q e => hi ⟨q, e⟩
      rw [fitsE_callSel hy] at h
      rw [FitsE_callSel hy]
      simp only [Bool.and_eq_true] at h
      exact ⟨isCallKind_eq h.1.1.1, h.1.1.2, fitsE_sound s y h.1.2, fitsEs_sound s args h.2⟩
  | .selector x _, h => by
    by_cases hi : ∃ q, x = .ident q
    · obtain ⟨q, rfl⟩ := hi
      simp only [fitsE, FitsE, Bool.and_eq_true, Bool.not_eq_true', Option.isNone_iff_eq_none] at h ⊢
      exact h
    · have hx : ∀ q, x ≠ .ident q := fun q e => hi ⟨q, e⟩
      rw [fitsE_sel hx] at h
      rw [FitsE_sel hx]
      exact fitsE_sound s x h
  | .composite _ elts, h => by simp only [fitsE, FitsE] at h ⊢; exact fitsEs_sound s elts h
  | .keyValue _ v, h => by simp only [fitsE, FitsE] at h ⊢; exact fitsE_sound s v h
  | .call (.intLit _) _ _, _
  | .call (.strLit _) _ _, _
  | .call (.charLit _) _ _, _
  | .call (.floatLit ..) _ _, _
  | .call (.composite ..) _ _, _
  | .call (.keyValue ..) _ _, _
  | .call (.paren _) _ _, _
  | .call (.index ..) _ _, _
  | .call (.sliceExpr ..) _ _, _
  | .call (.typeAssert ..) _ _, _
  | .call (.call ..) _ _, _
  | .call (.star _) _ _, _
  | .call (.unary ..) _ _, _
  | .call (.binary ..) _ _, _
  | .call (.structType _) _ _, _
  | .call (.interfaceType _) _ _, _
  | .call (.funcType _) _ _, _
  | .call (.arrayType ..) _ _, _
  | .call (.mapType ..) _ _, _
  | .call (.ellipsis) _ _, _
  | .call (.unsupported _) _ _, _ => trivial
  | .intLit _, _
  | .strLit _, _
  | .charLit _, _
  | .floatLit .., _
  | .funcLit .., _
  | .index .., _
  | .sliceExpr .., _
  | .typeAssert .., _
  | .star _, _
  | .structType _, _
  | .interfaceType _, _
  | .funcType _, _
  | .arrayType .., _
  | .mapType .., _
  | .ellipsis, _
  | .unsupported _, _ => trivial
theorem fitsEs_sound (s : Scope) : ∀ es, fitsEs s es = true → FitsEs s es
  | [], _ => trivial
  | e :: es, h => by
    simp only [fitsEs, FitsEs, Bool.and_eq_true] at h ⊢
    exact ⟨fitsE_sound s e h.1, fitsEs_sound s es h.2⟩
theorem fitsS_sound (s : Scope) : ∀ st, fitsS s st = true → FitsS s st
  | .decl (.value false [.mk [_] none [e]]), h => by
    simp only [fitsS, FitsS] at h ⊢; exact fitsE_sound s e h
  | .ret es, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsEs_sound s es h
  | .block ss, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsSs_sound s ss h
  | .if_ _ c b els, h => by
    simp only [fitsS, FitsS, Bool.and_eq_true] at h ⊢
    exact ⟨fitsE_sound s c h.1.1, fitsSs_sound s b h.1.2, fitsOS_sound s els h.2⟩
  | .assign _ lhs rhs, h => by
    simp only [fitsS, FitsS, Bool.and_eq_true] at h ⊢
    exact ⟨fitsEs_sound s lhs h.1, fitsEs_sound s rhs h.2⟩
  | .for_ _ _ _ b, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsSs_sound s b h
  | .expr _, _
  | .incDec .., _
  | .branch _, _
  | .switch .., _
  | .typeSwitch .., _
  | .range .., _
  | .defer_ _, _
  | .localType _, _
  | .empty, _
  | .unsupported _, _
  | .decl (.func ..), _
  | .decl (.type _), _
  | .decl (.unsupported _), _
  | .decl (.value true _), _
  | .decl (.value false []), _
  | .decl (.value false (_ :: _ :: _)), _
  | .decl (.value false [.mk [] _ _]), _
  | .decl (.value false [.mk (_ :: _ :: _) _ _]), _
  | .decl (.value false [.mk [_] (some _) _]), _
  | .decl (.value false [.mk [_] none []]), _
  | .decl (.value false [.mk [_] none (_ :: _ :: _)]), _ => by unfold FitsS; first | trivial | (split <;> first | trivial | simp_all)
theorem fitsSs_sound (s : Scope) : ∀ ss, fitsSs s ss = true → FitsSs s ss
  | [], _ => trivial
  | st :: ss, h => by
    simp only [fitsSs, FitsSs, Bool.and_eq_true] at h ⊢
    exact ⟨fitsS_sound s st h.1, fitsSs_sound _ ss h.2⟩
theorem fitsOS_sound (s : Scope) : ∀ els, fitsOS s els = true → FitsOS s els
  | none, _ => trivial
  | some st, h => by simp only [fitsOS, FitsOS] at h ⊢; exact fitsS_sound s st h
end

/-- No struct: the table of a program lowered without its structs. -/
def noSt : String → Option Fields := fun _ => none

/-- No sealed type: the sealed table of a program lowered without them. -/
def noSe : String → Option Cases := fun _ => none

/-- The signature step 3 read: `int`, `bool` and `string` only. -/
def sigOfBase (F : Spec.Func) : Option (List (String × Kind) × Kind) := do
  let xks ← F.params.mapM fun p => do pure (p.name, ← tyKindS (← p.type))
  let ρ ← tyKindS (← F.result)
  pure (xks, ρ)

/-- **With no struct and no sealed type in the tables, `sigOf` is step 3's signature**: the
    `sigOf sg.st sg.se F` wording of the pinned statements says what it said before for a
    program of neither. -/
theorem sigOf_noSt (F : Spec.Func) : sigOf noSt noSe F = sigOfBase F := by
  have h : tyKindT noSt noSe = tyKindS := by
    funext t
    unfold tyKindT
    split
    · rename_i k hk; exact hk.symm
    · rename_i hk; split <;> simp_all [noSt, noSe]
  simp only [sigOf, sigOfBase, h]

/-! ## The program's structs and signatures -/

/-- The structs of a program the lowering knows: those of the table `structTable ds` (each
    field of a kind), in declaration order, with their fields. -/
def progStructs (ds : Spec.Decls) : List (String × Fields) :=
  ds.structs.filterMap fun x => (structTable ds x.1).map (x.1, ·)

/-- What the lowering knows of a program: the signatures of its functions of the lowered
    kinds (`sigOf`, its structs those of the table), and its structs (`structTable`). -/
def progSigs (ds : Spec.Decls) : Sigs :=
  { fn := fun f => (ds.funcs.lookup f).bind fun F =>
      (sigOf (structTable ds) (sealedTable ds) F).map fun (xks, ρ) => (xks.map (·.2), ρ)
    st := structTable ds
    S := 1 }

/-- **The step factor of a lowered program is `1`** (step 4b1): no construct the lowering
    accepts costs GoCore more than galaspec at its own node, so `lowerProg_funRel`'s
    programs run at the step-3 and step-4a counts (`calls_correct_one`). -/
theorem progSigs_S (ds : Spec.Decls) : (progSigs ds).S = 1 := rfl

/-- Names a lowered function or struct must not have: the lowering's names for the
    constants and types it uses, and `init`. -/
def reservedNames : List String := ["true", "false", "int", "bool", "string", "init"]

/-- One function lowered: its name, Go signature and body, if the body is `Body3`. -/
def lowerOne (K : Nat) (sg : Sigs) (f : String) (F : Spec.Func) : Option (String × Sig × List Stmt) := do
  let (xks, ρ) ← sigOf sg.st sg.se F
  let lb ← lowerFun K sg f F
  if body3Ss lb then some (f, lowerSigOf xks ρ, lb) else none

/-- A lowered function's declaration. -/
def funDecl (d : String × Sig × List Stmt) : Decl := .func d.1 none [] d.2.1 (some d.2.2)

/-- A struct's declaration, as the transformer writes it: `type S struct { F T; ... }`, a
    `val` field of type `std.Immutable[T]` (`Fields.specs`). -/
def typeDecl (d : String × Fields) : Decl := .type [.mk d.1 [] false (.structType d.2.specs)]

/-- `import "martianoff/gala/std"`. -/
def stdImport : Import := ⟨"", stdPath⟩

/-- The declarations of the lowered program's file: its structs', then its functions'. -/
def mainDecls (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt)) : List Decl :=
  sts.map typeDecl ++ fs.map funDecl

/-- Package `main` of a lowered program: one file, which imports the standard library when
    it declares a struct. -/
def mainPkg (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt)) : Package :=
  ⟨"main", "main", false, [⟨"main.go", if sts.isEmpty then [] else [stdImport], mainDecls sts fs⟩]⟩

/-- The program of lowered structs and functions: package `main` and, when it declares a
    struct, the part of the standard library lowered code reaches (`stdExcerpt`). -/
def progOf (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt)) : Program :=
  ⟨mainPkg sts fs :: if sts.isEmpty then [] else [stdExcerpt]⟩

/-- The names of the functions of the lowered kinds: those `lowerProg` declares. -/
def kindNames (ds : Spec.Decls) : List String :=
  (ds.funcs.filter fun x => (sigOf (structTable ds) (sealedTable ds) x.2).isSome).map (·.1)

/-- The checks on the names (see the module docstring): the functions' and the declared
    structs' names all distinct; the declared ones neither reserved nor (a function's)
    temporaries'; no struct named like a local type, and each one's fields distinct; where
    the file imports `std`, nothing declared named `std`. -/
def namesOK (ds : Spec.Decls) : Bool :=
  decide (ds.funcs.map (·.1) ++ (progStructs ds).map (·.1)).Nodup &&
    !(kindNames ds ++ (progStructs ds).map (·.1)).any reservedNames.contains &&
    !(kindNames ds).any isTmp &&
    (progStructs ds).all (fun x => !isLocalTypeName x.1 && decide (x.2.tys.map (·.1)).Nodup) &&
    ((progStructs ds).isEmpty || !(kindNames ds ++ (progStructs ds).map (·.1)).contains "std")

/-- The functions of the lowered kinds, each lowered. -/
def lowerFuns (K : Nat) (ds : Spec.Decls) : Option (List (String × Sig × List Stmt)) :=
  (ds.funcs.filter fun x => (sigOf (structTable ds) (sealedTable ds) x.2).isSome).mapM fun x => lowerOne K (progSigs ds) x.1 x.2

/-- Every lowered body fits the scope gc's rewrite gives it in the program. -/
def fitsAll (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt)) : Bool :=
  fs.all fun d => fitsSs (gcScope (progOf sts fs) "main" 0 none [] d.2.1 d.2.2) d.2.2

/-- The program's lowering: see the module docstring. -/
def lowerProg (K : Nat) (ds : Spec.Decls) : Option Program :=
  if namesOK ds then
    match lowerFuns K ds with
    | some fs => if fitsAll (progStructs ds) fs then some (progOf (progStructs ds) fs) else none
    | none => none
  else none

/-- What a lowering that succeeds gives: the checks passed, and the lowered functions. -/
theorem lowerProg_some {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    ∃ fs, namesOK ds = true ∧ lowerFuns K ds = some fs ∧ fitsAll (progStructs ds) fs = true ∧
      p = progOf (progStructs ds) fs := by
  unfold lowerProg at h
  split at h
  · rename_i hok
    split at h
    · rename_i fs hfs
      split at h
      · rename_i hfit; cases h; exact ⟨fs, hok, hfs, hfit, rfl⟩
      · cases h
    · cases h
  · cases h

/-! ## `buildCtx` of a lowered program -/

theorem forIn_yield {σ α : Type} (L : List α) (init : σ) (f : α → σ → σ) (body : α → σ → Id (ForInStep σ))
    (hb : ∀ a ∈ L, ∀ s, body a s = pure (ForInStep.yield (f a s))) :
    (forIn L init body).run = L.foldl (fun s a => f a s) init := by
  induction L generalizing init with
  | nil => rfl
  | cons a L ih =>
    simp only [List.forIn_cons, List.foldl_cons, hb a (List.mem_cons_self ..)]
    exact ih _ fun a' ha' => hb a' (List.mem_cons_of_mem _ ha')

theorem foldl_fst {σ τ α : Type} (L : List α) (g : σ → α → σ) (init : σ × τ) :
    (L.foldl (fun s a => (g s.1 a, s.2)) init).1 = L.foldl g init.1 := by
  induction L generalizing init with
  | nil => rfl
  | cons a L ih => exact ih _

/-- The name a declaration of the lowered file declares. -/
def dKey : Decl → String
  | .type [.mk n _ _ _] => n
  | .func n _ _ _ _ => n
  | _ => ""

/-- The object a declaration of the lowered file declares (in file 0). -/
def dObj : Decl → Obj
  | .type [s] => .type 0 s
  | .func _ _ tps sig b => .func 0 tps sig b
  | _ => .type 0 (.mk "" [] false (.ident ""))

/-- **Package `main`'s tables**: each declaration's object under its name, and the file's
    imports. -/
theorem buildPkg_main (names : Std.HashMap String String) (sts : List (String × Fields))
    (fs : List (String × Sig × List Stmt)) (h : ∀ d ∈ fs, d.1 ≠ "init") :
    (buildPkg names (mainPkg sts fs)).objs = (mainDecls sts fs).foldl (fun m d => m.insert (dKey d) (dObj d)) ∅ ∧
    (buildPkg names (mainPkg sts fs)).imports[0]? =
      some (if sts.isEmpty then [] else [(importName names stdImport, stdPath)]) := by
  constructor
  · simp [buildPkg, mainPkg]
    rw [forIn_yield _ _ (fun d (s : Std.HashMap String Obj × Std.HashMap String Method × Array VarDecl ×
      Array (Nat × Option (List Stmt))) => (s.1.insert (dKey d) (dObj d), s.2))]
    · exact foldl_fst _ (fun (m : Std.HashMap String Obj) d => m.insert (dKey d) (dObj d)) _
    · intro d hd s
      simp only [mainDecls, List.mem_append, List.mem_map] at hd
      rcases hd with ⟨t, -, rfl⟩ | ⟨y, hy, rfl⟩
      · simp [typeDecl, dKey, dObj]
      · simp [funDecl, dKey, dObj, h y hy]
  · cases hs : sts.isEmpty <;> simp [buildPkg, mainPkg, hs, stdImport]

theorem foldl_snd {σ τ α : Type} (L : List α) (g : σ → α → σ) (init : σ × τ) :
    (L.foldl (fun s a => (g s.1 a, s.2)) init).2 = init.2 := by
  induction L generalizing init with
  | nil => rfl
  | cons a L ih => exact ih _

/-- Package `main` declares no method. -/
theorem buildPkg_main_methods (names : Std.HashMap String String) (sts : List (String × Fields))
    (fs : List (String × Sig × List Stmt)) (h : ∀ d ∈ fs, d.1 ≠ "init") :
    (buildPkg names (mainPkg sts fs)).methodsByName = ∅ := by
  simp [buildPkg, mainPkg]
  rw [forIn_yield _ _ (fun d (s : Std.HashMap String Obj × Std.HashMap String Method × Array VarDecl ×
    Array (Nat × Option (List Stmt))) => (s.1.insert (dKey d) (dObj d), s.2))]
  · rw [foldl_snd _ (fun (m : Std.HashMap String Obj) d => m.insert (dKey d) (dObj d))]
    simp [Std.HashMap.fold_eq_foldl_toList, Std.HashMap.toList_empty]
  · intro d hd s
    simp only [mainDecls, List.mem_append, List.mem_map] at hd
    rcases hd with ⟨t, -, rfl⟩ | ⟨y, hy, rfl⟩
    · simp [typeDecl, dKey, dObj]
    · simp [funDecl, dKey, dObj, h y hy]

theorem toList_singleton {β : Type} (k : String) (v : β) :
    ((∅ : Std.HashMap String β).insert k v).toList = [(k, v)] :=
  List.perm_singleton.mp (Std.HashMap.toList_insert_perm.trans (by simp [Std.HashMap.toList_empty]))

/-- The key GoCore's `buildPkg` files `Immutable.Get` under in `methodsByName` (the name
    after the last dot, `String.splitOn`, which Lean's kernel does not evaluate). -/
def getKey : String := ("Immutable.Get".splitOn ".").getLast?.getD ""

/-- The standard library's excerpt declares one method, `Get`. -/
theorem buildPkg_std_methods (names : Std.HashMap String String) :
    (buildPkg names stdExcerpt).methodsByName = (∅ : Std.HashMap String (List Method)).insert getKey [getMethod] := by
  simp [buildPkg, stdExcerpt, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE,
    Std.HashMap.fold_eq_foldl_toList, toList_singleton, getMethod,
    show (toString "Immutable" ++ toString "." ++ toString "Get") = "Immutable.Get" from rfl,
    getKey]

/-- **The methods of a lowered program with structs**, by name: `std`'s `Get` only. -/
theorem allMethods_progOf (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt))
    (h : ∀ d ∈ fs, d.1 ≠ "init") (hs : sts.isEmpty = false) :
    Hoist.allMethods (buildCtx (progOf sts fs)) =
      (∅ : Std.HashMap String (List Method)).insert getKey ([getMethod] ++ []) := by
  let N : Std.HashMap String String := ((∅ : Std.HashMap String String).insert "main" "main").insert stdPath "std"
  have hpk : (buildCtx (progOf sts fs)).pkgs =
      ((∅ : Std.HashMap String PkgCtx).insert "main" (buildPkg N (mainPkg sts fs))).insert stdPath
        (buildPkg N stdExcerpt) := by
    simp [buildCtx, progOf, hs, mainPkg, stdExcerpt, N, stdPath]
  have hp : (buildCtx (progOf sts fs)).pkgs.toList.Perm
      [(stdPath, buildPkg N stdExcerpt), ("main", buildPkg N (mainPkg sts fs))] := by
    rw [hpk]
    refine Std.HashMap.toList_insert_perm.trans ?_
    rw [toList_singleton]
    simp [stdPath]
  have hA := buildPkg_main_methods N sts fs h
  have hB := buildPkg_std_methods N
  unfold Hoist.allMethods
  rw [Std.HashMap.fold_eq_foldl_toList, hp.foldl_eq' ?_]
  · simp [hA, hB, Std.HashMap.fold_eq_foldl_toList, toList_singleton, Std.HashMap.toList_empty]
  · intro x hx y hy z
    rw [hp.mem_iff] at hx hy
    simp only [List.mem_cons, List.not_mem_nil, or_false] at hx hy
    rcases hx with rfl | rfl <;> rcases hy with rfl | rfl <;>
      simp [hA, Std.HashMap.fold_eq_foldl_toList, Std.HashMap.toList_empty]

/-! ## Lookups in the tables -/

theorem foldl_insert_not_mem (g : α → Obj) (key : α → String) (ds : List α) (m : Std.HashMap String Obj)
    (x : String) (h : ∀ d ∈ ds, key d ≠ x) :
    (ds.foldl (fun m d => m.insert (key d) (g d)) m)[x]? = m[x]? := by
  induction ds generalizing m with
  | nil => rfl
  | cons d ds ih =>
    simp only [List.foldl_cons]
    rw [ih _ (fun e he => h e (List.mem_cons_of_mem _ he)), Std.HashMap.getElem?_insert]
    have : (key d == x) = false := by simp [h d (List.mem_cons_self ..)]
    simp [this]

theorem foldl_insert_mem (g : α → Obj) (key : α → String) (ds : List α) (m : Std.HashMap String Obj)
    (hn : (ds.map key).Nodup) (d : α) (hd : d ∈ ds) :
    (ds.foldl (fun m d => m.insert (key d) (g d)) m)[key d]? = some (g d) := by
  induction ds generalizing m with
  | nil => cases hd
  | cons e es ih =>
    simp only [List.foldl_cons]
    simp only [List.map_cons, List.nodup_cons] at hn
    rcases List.mem_cons.mp hd with rfl | he
    · rw [foldl_insert_not_mem _ _ _ _ _ (fun e' he' heq => hn.1 (by rw [← heq]; exact List.mem_map_of_mem he'))]
      simp
    · exact ih _ hn.2 he

theorem mapM_some_mem {f : α → Option β} {xs : List α} {ys : List β} (h : xs.mapM f = some ys) {x : α}
    (hx : x ∈ xs) : ∃ y ∈ ys, f x = some y := by
  induction xs generalizing ys with
  | nil => cases hx
  | cons a as ih =>
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨b, hb, bs, hbs, rfl⟩ := h
    rcases List.mem_cons.mp hx with rfl | hx
    · exact ⟨b, List.mem_cons_self .., hb⟩
    · obtain ⟨y, hy, hy'⟩ := ih hbs hx
      exact ⟨y, List.mem_cons_of_mem _ hy, hy'⟩

theorem mapM_some_mem' {f : α → Option β} {xs : List α} {ys : List β} (h : xs.mapM f = some ys) {y : β}
    (hy : y ∈ ys) : ∃ x ∈ xs, f x = some y := by
  induction xs generalizing ys with
  | nil => simp at h; subst h; cases hy
  | cons a as ih =>
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨b, hb, bs, hbs, rfl⟩ := h
    rcases List.mem_cons.mp hy with rfl | hy
    · exact ⟨a, List.mem_cons_self .., hb⟩
    · obtain ⟨x, hx, hx'⟩ := ih hbs hy
      exact ⟨x, List.mem_cons_of_mem _ hx, hx'⟩

theorem mapM_some_map {f : α → Option β} {xs : List α} {ys : List β} (h : xs.mapM f = some ys)
    (k : α → γ) (k' : β → γ) (hk : ∀ x y, f x = some y → k' y = k x) : ys.map k' = xs.map k := by
  induction xs generalizing ys with
  | nil => simp at h; subst h; rfl
  | cons a as ih =>
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨b, hb, bs, hbs, rfl⟩ := h
    simp [hk a b hb, ih hbs]

theorem lowerOne_fst {K : Nat} {sg : Sigs} {f : String} {F : Spec.Func} {y : String × Sig × List Stmt}
    (h : lowerOne K sg f F = some y) : y.1 = f := by
  unfold lowerOne at h
  simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
  obtain ⟨_, _, lb, _, h⟩ := h
  split at h
  · cases h; rfl
  · cases h

theorem lowerOne_some {K : Nat} {sg : Sigs} {f : String} {F : Spec.Func} {y : String × Sig × List Stmt}
    (h : lowerOne K sg f F = some y) : ∃ xks ρ, sigOf sg.st sg.se F = some (xks, ρ) ∧ y.2.1 = lowerSigOf xks ρ ∧
      lowerFun K sg f F = some y.2.2 ∧ body3Ss y.2.2 = true := by
  unfold lowerOne at h
  simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
  obtain ⟨⟨xks, ρ⟩, hs, lb, hl, h⟩ := h
  split at h
  · rename_i hb; cases h; exact ⟨xks, ρ, hs, rfl, hl, hb⟩
  · cases h

theorem lookup_mem {l : List (String × β)} {a : String} {b : β} (h : l.lookup a = some b) :
    (a, b) ∈ l := by
  induction l with
  | nil => cases h
  | cons kv l ih =>
    obtain ⟨k, v⟩ := kv
    simp only [List.lookup] at h
    by_cases hk : a = k
    · subst hk; simp at h; subst h; exact List.mem_cons_self ..
    · have : (a == k) = false := by simp [hk]
      rw [this] at h
      exact List.mem_cons_of_mem _ (ih h)

theorem foldl_insert_val (g : α → Obj) (key : α → String) (ds : List α) (m : Std.HashMap String Obj)
    (x : String) (o : Obj) (h : (ds.foldl (fun m d => m.insert (key d) (g d)) m)[x]? = some o) :
    m[x]? = some o ∨ ∃ d ∈ ds, g d = o := by
  induction ds generalizing m with
  | nil => exact Or.inl h
  | cons d ds ih =>
    rcases ih _ h with h' | ⟨e, he, hg⟩
    · rw [Std.HashMap.getElem?_insert] at h'
      split at h'
      · cases h'; exact Or.inr ⟨d, List.mem_cons_self .., rfl⟩
      · exact Or.inl h'
    · exact Or.inr ⟨e, List.mem_cons_of_mem _ he, hg⟩

/-- The context of a lowered program: its package `main`, and the standard library's
    excerpt when `main` declares a struct, both read with the program's package names,
    under which `main`'s import of the standard library is named `std`. -/
theorem buildCtx_progOf (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt)) :
    ∃ names : Std.HashMap String String, (sts.isEmpty = false → importName names stdImport = "std") ∧
      (buildCtx (progOf sts fs)).pkgs.get? "main" = some (buildPkg names (mainPkg sts fs)) ∧
      (sts.isEmpty = false → (buildCtx (progOf sts fs)).pkgs.get? stdPath = some (buildPkg names stdExcerpt)) := by
  refine ⟨(progOf sts fs).packages.foldl (fun m p => m.insert p.path p.name) {}, ?_, ?_, ?_⟩
  · intro hs; simp [progOf, hs, mainPkg, importName, stdImport, stdExcerpt, stdPath]
  · cases hs : sts.isEmpty <;> simp [buildCtx, progOf, hs, mainPkg, stdExcerpt, Std.HashMap.getElem_insert]
  · intro hs
    simp [buildCtx, progOf, hs, mainPkg, stdExcerpt, stdPath]

/-- **The standard library's excerpt, built, is what `StdOK` asks.** -/
theorem stdOK_buildPkg (cx : Ctx) (names : Std.HashMap String String)
    (h : cx.pkgs.get? stdPath = some (buildPkg names stdExcerpt)) : StdOK cx (buildPkg names stdExcerpt) where
  pkg := h
  imm := by
    simp [buildPkg, stdExcerpt, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE,
      Std.HashMap.getElem_insert]
  newImm := by
    simp [buildPkg, stdExcerpt, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE]
  get := by
    simp [buildPkg, stdExcerpt, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE,
      getMethod, show (toString "Immutable" ++ toString "." ++ toString "Get") = "Immutable.Get" from rfl]
  imports := by
    simp [buildPkg, stdExcerpt, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE]

theorem progStructs_mem {ds : Spec.Decls} {S : String} {fs : Fields} (h : structTable ds S = some fs) :
    (S, fs) ∈ progStructs ds := by
  have h' := h
  unfold structTable at h'
  obtain ⟨l, hl, -⟩ := Option.bind_eq_some_iff.mp h'
  exact List.mem_filterMap.mpr ⟨(S, l), lookup_mem hl, by simp [h]⟩

theorem progStructs_table {ds : Spec.Decls} {x : String × Fields} (h : x ∈ progStructs ds) :
    structTable ds x.1 = some x.2 := by
  obtain ⟨y, -, hy⟩ := List.mem_filterMap.mp h
  simp only [Option.map_eq_some_iff] at hy
  obtain ⟨fs, h1, rfl⟩ := hy
  exact h1

theorem fieldsWith_mono {tk tk' : Spec.Ty → Option Kind} (h : ∀ t k, tk t = some k → tk' t = some k) :
    ∀ (l : List Spec.Field) (fs : Fields), fieldsWith tk l = some fs → fieldsWith tk' l = some fs
  | [], _, hl => hl
  | f :: l, fs, hl => by
    simp only [fieldsWith, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at hl ⊢
    obtain ⟨t, ht, k, hk, r, hr, rfl⟩ := hl
    exact ⟨t, ht, k, h t k hk, r, fieldsWith_mono h l r hr, rfl⟩

/-- A field type's kind at one depth is its kind at the next. -/
theorem tyKindD_succ {ds : Spec.Decls} : ∀ (d : Nat) (t : Spec.Ty) (k : Kind),
    tyKindD ds d t = some k → tyKindD ds (d + 1) t = some k
  | 0, t, k, h => by simp only [tyKindD] at h ⊢; simp [h]
  | d + 1, t, k, h => by
    cases hs : tyKindS t with
    | some k' => simp only [tyKindD, hs] at h ⊢; exact h
    | none =>
      simp only [tyKindD, hs] at h ⊢
      cases t with
      | name S =>
        simp only [Option.map_eq_some_iff, Option.bind_eq_some_iff] at h ⊢
        obtain ⟨fs, ⟨l, hl, hf⟩, rfl⟩ := h
        exact ⟨fs, ⟨l, hl, fieldsWith_mono (tyKindD_succ d) l fs hf⟩, rfl⟩
      | _ => cases h

theorem tyKindD_le {ds : Spec.Decls} {d e : Nat} (hde : d ≤ e) {t : Spec.Ty} {k : Kind}
    (h : tyKindD ds d t = some k) : tyKindD ds e t = some k := by
  induction hde with
  | refl => exact h
  | step _ ih => exact tyKindD_succ _ _ _ ih

/-- A struct kind at depth `d` is a struct the program declares, its fields' kinds those
    at a smaller depth. -/
theorem tyKindD_struct {ds : Spec.Decls} : ∀ (d : Nat) (t : Spec.Ty) (P : String) (fs : Fields),
    tyKindD ds d t = some (.struct_ P fs) →
    ∃ l d', d' < d ∧ ds.structs.lookup P = some l ∧ fieldsWith (tyKindD ds d') l = some fs
  | 0, t, P, fs, h => by
    simp only [tyKindD] at h; exact absurd (tyKindS_base h) (by simp [Kind.base])
  | d + 1, t, P, fs, h => by
    cases hs : tyKindS t with
    | some k' =>
      simp only [tyKindD, hs, Option.some.injEq] at h; subst h
      exact absurd (tyKindS_base hs) (by simp [Kind.base])
    | none =>
      simp only [tyKindD, hs] at h
      cases t with
      | name S =>
        simp only [Option.map_eq_some_iff, Option.bind_eq_some_iff] at h
        obtain ⟨fs', ⟨l, hl, hf⟩, he⟩ := h
        cases he
        exact ⟨l, d, Nat.lt_succ_self d, hl, hf⟩
      | _ => cases h

/-- Each struct kind among `fs`'s fields is one of the struct table. -/
def TableClosed (ds : Spec.Decls) : Fields → Prop
  | .nil => True
  | .cons _ _ k r => (∀ P fs, k = .struct_ P fs → structTable ds P = some fs) ∧ TableClosed ds r

theorem tableClosed {ds : Spec.Decls} {d : Nat} (hd : d ≤ typeFuel ds) :
    ∀ (l : List Spec.Field) (fs : Fields), fieldsWith (tyKindD ds d) l = some fs → TableClosed ds fs
  | [], fs, h => by simp only [fieldsWith, Option.some.injEq] at h; subst h; trivial
  | f :: l, fs, h => by
    simp only [fieldsWith, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨t, -, k, hk, r, hr, rfl⟩ := h
    refine ⟨fun P fs' he => ?_, tableClosed hd l r hr⟩
    subst he
    obtain ⟨l', d', hd', hl', hf⟩ := tyKindD_struct d t P fs' hk
    unfold structTable kindFields kindFieldsD
    rw [hl']
    exact fieldsWith_mono (fun t k h => tyKindD_le (by omega) h) l' fs' hf

theorem structTable_closed {ds : Spec.Decls} {S : String} {fs : Fields} (h : structTable ds S = some fs) :
    TableClosed ds fs := by
  obtain ⟨l, -, hk⟩ := Option.bind_eq_some_iff.mp h
  exact tableClosed (Nat.le_refl _) l fs hk

/-- Each field's kind resolves in `pm`, where every struct of the table is declared. -/
theorem fields_decl {ds : Spec.Decls} {pm : PkgCtx}
    (hdecl : ∀ P fs, structTable ds P = some fs → isLocalTypeName P = false ∧
      ∃ fi, pm.objs.get? P = some (.type fi (.mk P [] false (.structType fs.specs)))) :
    ∀ fs : Fields, TableClosed ds fs → fs.decl pm
  | .nil, _ => trivial
  | .cons _ _ k r, ⟨hk, hr⟩ => by
    refine ⟨?_, fields_decl hdecl r hr⟩
    cases k with
    | struct_ P fs' => exact hdecl P fs' (hk P fs' rfl)
    | _ => trivial

mutual
/-- Where every struct of the table is declared as the lowering writes it, its kind is a
    `KindOK` one, nested structs included. -/
theorem kindOK_table {ds : Spec.Decls} {cx : Ctx}
    (hS : ∀ S fs, structTable ds S = some fs → (∃ pm fi, StructOK cx pm fi S fs) ∧ (fs.tys.map (·.1)).Nodup) :
    ∀ k : Kind, (∀ P fs, k = .struct_ P fs → structTable ds P = some fs) → KindOK cx k
  | .struct_ S fs, hk => by
    have ht := hk S fs rfl
    obtain ⟨ho, hn⟩ := hS S fs ht
    exact ⟨ho, hn, fieldsOK_table hS fs (structTable_closed ht)⟩
  | .int, _ => trivial
  | .bool, _ => trivial
  | .str, _ => trivial
theorem fieldsOK_table {ds : Spec.Decls} {cx : Ctx}
    (hS : ∀ S fs, structTable ds S = some fs → (∃ pm fi, StructOK cx pm fi S fs) ∧ (fs.tys.map (·.1)).Nodup) :
    ∀ fs : Fields, TableClosed ds fs → FieldsOK cx fs
  | .nil, _ => trivial
  | .cons _ _ k r, hc => ⟨kindOK_table hS k hc.1, fieldsOK_table hS r hc.2⟩
end

/-- **`FunRel` for lowered programs.** The context GoCore builds from a lowered program
    (`buildCtx`) meets every side condition of `FunRel`, with the program's own
    signatures and structs: its package is not the standard library's, no function is a
    temporary's, none shadows a name the lowering uses, each function of the lowered kinds
    is declared with its signature and the body `lowerFun` gives it, each struct of the
    table is declared in `main` as the transformer writes it, its fields distinct, beside
    the standard library's excerpt, and `main`'s file imports it. -/
theorem lowerProg_funRel {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    FunRel K (progSigs ds) ds (buildCtx p) "main" := by
  obtain ⟨fs, hok, hfs, -, rfl⟩ := lowerProg_some h
  simp only [namesOK, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq, List.any_eq_false,
    List.all_eq_true] at hok
  obtain ⟨⟨⟨⟨hnd, hres⟩, htmp⟩, hst⟩, -⟩ := hok
  obtain ⟨hndF, hndS, hdis⟩ := List.nodup_append.mp hnd
  -- the lowered functions' names are the kinds-filtered functions' names
  have hkeys : fs.map (·.1) = kindNames ds :=
    mapM_some_map hfs _ _ fun x y hy => lowerOne_fst hy
  have hkSub : (kindNames ds).Sublist (ds.funcs.map (·.1)) := List.Sublist.map _ List.filter_sublist
  have hnames : ∀ d ∈ fs, d.1 ∈ kindNames ds := by
    intro d hd
    rw [← hkeys]; exact List.mem_map_of_mem hd
  have hresF : ∀ d ∈ fs, reservedNames.contains d.1 = false := fun d hd => by
    simpa using hres _ (List.mem_append_left _ (hnames d hd))
  have hinit : ∀ d ∈ fs, d.1 ≠ "init" := fun d hd he => by
    have := hresF d hd; rw [he] at this; exact absurd this (by decide)
  generalize hsts : progStructs ds = sts at hst hndS hdis hres ⊢
  obtain ⟨names, hin, hmain, hstd⟩ := buildCtx_progOf sts fs
  obtain ⟨hobjs, himps⟩ := buildPkg_main names sts fs hinit
  have hmain' := hmain
  rw [Std.HashMap.get?_eq_getElem?] at hmain'
  have hdk : (mainDecls sts fs).map dKey = sts.map (·.1) ++ fs.map (·.1) := by
    simp [mainDecls, typeDecl, funDecl, dKey, Function.comp_def]
  have hndk : ((mainDecls sts fs).map dKey).Nodup := by
    rw [hdk, hkeys]
    refine List.nodup_append.mpr ⟨hndS, hkSub.nodup hndF, fun a ha b hb e => ?_⟩
    exact hdis b (hkSub.subset hb) a ha e.symm
  have hresK : ∀ d ∈ mainDecls sts fs, reservedNames.contains (dKey d) = false := by
    intro d hd
    have hm : dKey d ∈ (mainDecls sts fs).map dKey := List.mem_map_of_mem hd
    rw [hdk, hkeys] at hm
    rcases List.mem_append.mp hm with hm | hm
    · simpa using hres _ (List.mem_append_right _ hm)
    · simpa using hres _ (List.mem_append_left _ hm)
  have hlook : ∀ x, (buildPkg names (mainPkg sts fs)).objs.get? x =
      ((mainDecls sts fs).foldl (fun (m : Std.HashMap String Obj) d => m.insert (dKey d) (dObj d)) ∅)[x]? := by
    intro x; rw [Std.HashMap.get?_eq_getElem?, hobjs]
  have hnone : ∀ x, reservedNames.contains x = true → (buildPkg names (mainPkg sts fs)).objs.get? x = none := by
    intro x hx
    rw [hlook, foldl_insert_not_mem _ _ _ _ _ fun d hd he => by
      have := hresK d hd; rw [he, hx] at this; cases this]
    simp
  -- the struct table's structs are the declared ones
  have hsts' : ∀ S fs', (progSigs ds).st S = some fs' → (S, fs') ∈ sts ∧ sts.isEmpty = false := by
    intro S fs' hS
    have hm : (S, fs') ∈ sts := hsts ▸ progStructs_mem hS
    exact ⟨hm, by cases sts with | nil => cases hm | cons _ _ => rfl⟩
  refine ⟨by decide, ?_, ⟨_, hmain, ?_, ?_⟩, ?_, ?_⟩
  · -- no called name is a temporary's
    intro f hf
    unfold progSigs at hf
    rcases hF : ds.funcs.lookup f with _ | F
    · simp [hF] at hf
    have hs : (sigOf (structTable ds) (sealedTable ds) F).isSome = true := by
      cases hsF : sigOf (structTable ds) (sealedTable ds) F with
      | none => simp [hF, hsF] at hf
      | some _ => rfl
    have hm : f ∈ kindNames ds :=
      List.mem_map.mpr ⟨(f, F), List.mem_filter.mpr ⟨lookup_mem hF, hs⟩, rfl⟩
    simpa using htmp f hm
  · intro x hx
    exact hnone x (by
      simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
      rcases hx with rfl | rfl | rfl | rfl | rfl <;> decide)
  · intro f sig hsig
    simp only [progSigs, Option.bind_eq_some_iff, Option.map_eq_some_iff] at hsig
    obtain ⟨F, hF, ⟨xks, ρ⟩, hs, rfl⟩ := hsig
    have hmem : (f, F) ∈ ds.funcs.filter fun x => (sigOf (structTable ds) (sealedTable ds) x.2).isSome :=
      List.mem_filter.mpr ⟨lookup_mem hF, by simp [hs]⟩
    obtain ⟨y, hy, hly⟩ := mapM_some_mem hfs hmem
    obtain ⟨xks', ρ', hs', hsig', hl, -⟩ := lowerOne_some hly
    rw [show (progSigs ds).st = structTable ds from rfl, show (f, F).snd = F from rfl, hs] at hs'
    cases hs'
    have hy1 : y.1 = f := lowerOne_fst hly
    refine ⟨F, xks, ρ, y.2.2, 0, hF, hs, rfl, hl, ?_⟩
    have hd : funDecl y ∈ mainDecls sts fs := List.mem_append_right _ (List.mem_map_of_mem hy)
    rw [hlook, ← hy1, show y.1 = dKey (funDecl y) from rfl, foldl_insert_mem _ _ _ _ hndk _ hd]
    simp [dObj, funDecl, hsig']
  · -- the structs
    have hdeclT : ∀ P fsP, structTable ds P = some fsP → isLocalTypeName P = false ∧
        ∃ fi, (buildPkg names (mainPkg sts fs)).objs.get? P =
          some (.type fi (.mk P [] false (.structType fsP.specs))) := by
      intro P fsP hP
      obtain ⟨hm, -⟩ := hsts' P fsP hP
      obtain ⟨hloc, -⟩ := hst (P, fsP) hm
      have hd : typeDecl (P, fsP) ∈ mainDecls sts fs := List.mem_append_left _ (List.mem_map_of_mem hm)
      refine ⟨by simpa using hloc, 0, ?_⟩
      rw [hlook, show P = dKey (typeDecl (P, fsP)) from rfl, foldl_insert_mem _ _ _ _ hndk _ hd]
      rfl
    have hOK : ∀ P fsP, structTable ds P = some fsP →
        (∃ pm fi, StructOK (buildCtx (progOf sts fs)) pm fi P fsP) ∧ (fsP.tys.map (·.1)).Nodup := by
      intro P fsP hP
      obtain ⟨hm, hne⟩ := hsts' P fsP hP
      obtain ⟨-, hnd'⟩ := hst (P, fsP) hm
      obtain ⟨hloc, fi, hdP⟩ := hdeclT P fsP hP
      refine ⟨⟨buildPkg names (mainPkg sts fs), fi, hmain, hdP, ?_, ?_, hloc,
        fields_decl hdeclT fsP (structTable_closed hP)⟩, by simpa using hnd'⟩
      · -- every declaration of `main` is in file 0, which imports `std`
        have : fi = 0 := by
          rw [hlook] at hdP
          rcases foldl_insert_val _ _ _ _ _ _ hdP with h0 | ⟨d, hd, hdo⟩
          · simp at h0
          · simp only [mainDecls, List.mem_append, List.mem_map] at hd
            rcases hd with ⟨t, -, rfl⟩ | ⟨y, -, rfl⟩
            · simp only [typeDecl, dObj, Obj.type.injEq] at hdo; exact hdo.1.symm
            · simp [funDecl, dObj] at hdo
        subst this
        simp [importOf, mainEnv, hmain', himps, hne, hin hne]
      · intro x hx
        have hx' : reservedNames.contains x = true := by
          simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
          rcases hx with rfl | rfl | rfl <;> decide
        have := hnone x hx'
        rw [Std.HashMap.get?_eq_getElem?] at this
        simp [Std.HashMap.contains_eq_isSome_getElem?, this]
    intro S fs' hS
    obtain ⟨hm, hne⟩ := hsts' S fs' hS
    have hS' : structTable ds S = some fs' := hS
    refine ⟨rfl, kindOK_table hOK (.struct_ S fs') (fun P fsP he => by cases he; exact hS'), hS', ?_, _,
      stdOK_buildPkg _ names (hstd hne)⟩
    · cases hl : ds.funcs.lookup S with
      | none => rfl
      | some F =>
        exact absurd rfl (hdis S (List.mem_map_of_mem (lookup_mem hl) :) S
          (by simpa using List.mem_map_of_mem (f := (·.1)) hm))
  · -- each file of `main` declaring a function imports the standard library
    intro S fs' hS p' f fi tps sig b hp hf
    obtain ⟨-, hne⟩ := hsts' S fs' hS
    rw [hmain] at hp
    cases hp
    rw [hlook] at hf
    rcases foldl_insert_val _ _ _ _ _ _ hf with h0 | ⟨d, hd, hdo⟩
    · simp at h0
    · have hfi : fi = 0 := by
        simp only [mainDecls, List.mem_append, List.mem_map] at hd
        rcases hd with ⟨t, -, rfl⟩ | ⟨y, -, rfl⟩
        · simp [typeDecl, dObj] at hdo
        · simp only [funDecl, dObj, Obj.func.injEq] at hdo
          exact hdo.1.symm
      subst hfi
      simp [importOf, calleeEnv, hmain', himps, hne, hin hne]

/-! ## gc's order leaves a lowered program as written -/

theorem mapM_run_map {σ α β : Type} (g : α → StateM σ β) (k : α → β) :
    ∀ (xs : List α), (∀ x ∈ xs, ∀ h, ((g x).run h).1 = k x) → ∀ h, ((xs.mapM g).run h).1 = xs.map k
  | [], _, _ => rfl
  | a :: as, hg, h => by
    simp only [List.mapM_cons, StateT.run_bind, StateT.run_pure]
    have h1 := hg a (List.mem_cons_self ..) h
    have h2 := mapM_run_map g k as (fun x hx => hg x (List.mem_cons_of_mem _ hx)) ((g a).run h).2
    show (_ :: _) = _
    rw [h1, h2]; rfl

theorem mapM_run_id {σ α : Type} (f : α → StateM σ α) (xs : List α)
    (hf : ∀ x ∈ xs, ∀ h, ((f x).run h).1 = x) (h : σ) : ((xs.mapM f).run h).1 = xs :=
  (mapM_run_map f id xs hf h).trans (List.map_id xs)

/-- **gc's model leaves a program as written** when it leaves each file's declarations so. -/
theorem gcOrder_id (prog : Program)
    (h : ∀ pk ∈ prog.packages, ∀ x ∈ pk.files.zipIdx, ∀ hs,
      ((x.1.decls.mapM (Hoist.hDecl (buildCtx prog) (Hoist.structFields (buildCtx prog))
        (Hoist.allMethods (buildCtx prog)) pk.path x.2)).run hs).1 = x.1.decls) :
    Order.gc prog = prog := by
  obtain ⟨ps⟩ := prog
  simp only [Order.gc, Hoist.gcOrder, StateT.run']
  refine congrArg Program.mk ?_
  show (StateT.run (σ := Hoist.HState) (m := Id) (List.mapM _ ps) {}).fst = ps
  refine (mapM_run_map _ id ps ?_ ({} : Hoist.HState)).trans (List.map_id _)
  intro pk hpk hs
  simp only [StateT.run_bind, StateT.run_pure]
  refine Eq.trans (congrArg (fun fs => (Package.mk pk.path pk.name pk.isPartial fs)) (mapM_run_map _ Prod.fst pk.files.zipIdx ?_ hs)) ?_
  · intro x hx h'
    simp only [StateT.run_bind, StateT.run_pure]
    refine Eq.trans (congrArg (fun ds => File.mk x.1.name x.1.imports ds)
      (h pk hpk x hx h')) ?_
    rfl
  · simp only [List.zipIdx_map_fst]
    rfl

open Hoist in
/-- `return i.value`, `Get`'s body: no trigger fires on it, in any scope. -/
theorem hSs_getBody (s : Scope) (h : HState) : (hSs s getBody).run h = (getBody, h) := by
  refine hSs_noTrig s getBody ⟨⟨_, rfl, ⟨trivial, rfl⟩, trivial, ?_⟩, trivial⟩ h
  simp only [scanOperands, scanE]
  split <;> simp [triggers]

open Hoist in
/-- `return Immutable[T]{value: v}`, `NewImmutable`'s body: no trigger fires on it, in any scope. -/
theorem hSs_newImmBody (s : Scope) (h : HState) : (hSs s newImmBody).run h = (newImmBody, h) := by
  refine hSs_noTrig s newImmBody ⟨⟨_, rfl, ⟨trivial, trivial⟩, ⟨trivial, trivial⟩, ?_⟩, trivial⟩ h
  simp only [scanOperands, scanE, scanElems, List.nil_append, List.append_nil]
  rw [← triggers_noSlots, noSlots_append, noSlots_ite_slotEv]
  simp [noSlots, triggers]

/-- A lowered program whose bodies are `Body3` and fit gc's scope: gc's model of the order
    of evaluation (`Order.gc`) leaves it as written, every body in its place, and so the
    standard library's excerpt and the type declarations. -/
theorem gc_progOf (sts : List (String × Fields)) (fs : List (String × Sig × List Stmt))
    (hb : ∀ d ∈ fs, Body3 d.2.2)
    (hf : ∀ d ∈ fs, FitsSs (gcScope (progOf sts fs) "main" 0 none [] d.2.1 d.2.2) d.2.2) :
    Order.gc (progOf sts fs) = progOf sts fs := by
  refine gcOrder_id _ fun pk hpk x hx hs => mapM_run_id _ _ (fun d hd h => ?_) hs
  simp only [progOf, List.mem_cons] at hpk
  rcases hpk with rfl | hpk
  · simp only [mainPkg, List.zipIdx_cons, List.zipIdx_nil, List.mem_cons, List.not_mem_nil, or_false] at hx
    subst hx
    simp only [mainDecls, List.mem_append, List.mem_map] at hd
    rcases hd with ⟨t, -, rfl⟩ | ⟨y, hy, rfl⟩
    · rfl
    · simp only [funDecl, Hoist.hDecl, StateT.run_bind, StateT.run_pure]
      rw [show (mainPkg sts fs).path = "main" from rfl]
      erw [hSs_noTrig _ y.2.2 (noTrigSs_of _ y.2.2 (hb y hy) (hf y hy)) h]
      rfl
  · cases hs' : sts.isEmpty
    · simp only [hs', Bool.false_eq_true, ite_false, List.mem_singleton] at hpk
      subst hpk
      simp only [stdExcerpt, List.zipIdx_cons, List.zipIdx_nil, List.mem_cons, List.not_mem_nil, or_false] at hx
      subst hx
      simp only [List.mem_cons, List.not_mem_nil, or_false] at hd
      rcases hd with rfl | rfl | rfl
      · rfl
      · simp only [stdGetDecl, Hoist.hDecl, StateT.run_bind, StateT.run_pure]
        rw [hSs_getBody]
        rfl
      · simp only [stdNewImmutableDecl, Hoist.hDecl, StateT.run_bind, StateT.run_pure]
        rw [hSs_newImmBody]
        rfl
    · simp [hs'] at hpk

/-- **gc's model leaves every lowered program as written.** The program `lowerProg` gives
    has `Body3` bodies (checked by `lowerOne`) that fit gc's scope (checked by `fitsAll`,
    sound by `fitsSs_sound`), so `Order.gc` returns it unchanged (`gc_runs3`'s argument, for
    the whole program). -/
theorem lowerProg_gc {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    Order.gc p = p := by
  obtain ⟨fs, -, hfs, hfit, rfl⟩ := lowerProg_some h
  refine gc_progOf _ fs (fun d hd => ?_) (fun d hd => fitsSs_sound _ _ (List.all_eq_true.mp hfit d hd))
  unfold lowerFuns at hfs
  obtain ⟨x, hx, hxy⟩ := mapM_some_mem' hfs hd
  obtain ⟨_, _, -, -, -, hb⟩ := lowerOne_some hxy
  exact hb

end Gala.M5
