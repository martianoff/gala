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
import Gala.M5.UnapplyGo
import Gala.M5.MainGo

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
      singleResult s (.selector (.ident q) m) && (isFmtFunc s (.selector (.ident q) m) == (q == "fmt")) &&
      (if q = "std" then isPkgFunc s (.selector (.ident q) m)
        else if q = "fmt" then m == "Sprintf" && isPkgFunc s (.selector (.ident q) m)
        else (s.import? q).isNone && !changeableName s q) &&
      fitsEs s args
  | .call (.selector (.composite t elts) m) args _ => isCallKind (callKind s (.selector (.composite t elts) m)) &&
      singleResult s (.selector (.composite t elts) m) && isMethodSel s (.selector (.composite t elts) m) &&
      fitsEs s elts && fitsEs s args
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
  | .decl (.value false [.mk [_] (some t) []]) => !isIfaceType s t
  | .decl (.value false [.mk [_] (some t) [e]]) => !isIfaceType s t && fitsE s e
  | .ret es => fitsEs s es
  | .block ss => fitsSs s ss
  | .if_ _ c b els => fitsE s c && fitsSs s b && fitsOS s els
  | .assign _ lhs rhs => fitsEs s lhs && fitsEs s rhs
  | .for_ _ _ _ b => fitsSs s b
  | .expr e => fitsX s e
  | _ => true
def fitsSs (s : Scope) : List Stmt → Bool
  | [] => true
  | st :: ss => fitsS s st && fitsSs (afterS s st) ss
def fitsOS (s : Scope) : Option Stmt → Bool
  | none => true
  | some st => fitsS s st
/-- `FitsX`, decided. -/
def fitsX (s : Scope) : Expr → Bool
  | .call (.selector (.ident q) f) args false => isFmtFunc s (.selector (.ident q) f) &&
      isPkgFunc s (.selector (.ident q) f) && isCallKind (callKind s (.selector (.ident q) f)) && fitsEs s args
  | _ => isBuiltinPanic (callKind s (.ident "panic"))
end

open Hoist in
theorem fitsE_callSel {s : Scope} {y : Expr} {m : String} {args : List Expr} {d : Bool} (hy : ∀ q, y ≠ .ident q)
    (hc : ∀ t es, y ≠ .composite t es) :
    fitsE s (.call (.selector y m) args d) =
      (isCallKind (callKind s (.selector y m)) && singleResult s (.selector y m) && fitsE s y && fitsEs s args) := by
  cases y <;> first | exact absurd rfl (hy _) | exact absurd rfl (hc _ _) | rfl

open Hoist in
theorem FitsE_callSel {s : Scope} {y : Expr} {m : String} {args : List Expr} {d : Bool} (hy : ∀ q, y ≠ .ident q)
    (hc : ∀ t es, y ≠ .composite t es) :
    FitsE s (.call (.selector y m) args d) =
      (callKind s (.selector y m) = .call ∧ singleResult s (.selector y m) = true ∧ FitsE s y ∧ FitsEs s args) := by
  cases y <;> first | exact absurd rfl (hy _) | exact absurd rfl (hc _ _) | rfl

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
      simp only [fitsE, FitsE, Bool.and_eq_true] at h ⊢
      refine ⟨isCallKind_eq h.1.1.1.1, h.1.1.1.2, by simpa using h.1.1.2, ?_, fitsEs_sound s args h.2⟩
      have h2 := h.1.2
      split at h2
      · simpa [*] using h2
      · split at h2
        · rename_i hqf
          subst hqf
          simp only [Bool.and_eq_true, beq_iff_eq] at h2
          obtain ⟨rfl, h3⟩ := h2
          simp [h3]
        · simp only [Bool.and_eq_true, Option.isNone_iff_eq_none, Bool.not_eq_true'] at h2
          simp [*]
    · by_cases hcm : ∃ t es, y = .composite t es
      · obtain ⟨t, es, rfl⟩ := hcm
        simp only [fitsE, FitsE, Bool.and_eq_true] at h ⊢
        exact ⟨isCallKind_eq h.1.1.1.1, h.1.1.1.2, h.1.1.2, fitsEs_sound s es h.1.2, fitsEs_sound s args h.2⟩
      have hy : ∀ q, y ≠ .ident q := fun q e => hi ⟨q, e⟩
      have hc : ∀ t es, y ≠ .composite t es := fun t es e => hcm ⟨t, es, e⟩
      rw [fitsE_callSel hy hc] at h
      rw [FitsE_callSel hy hc]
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
  | .decl (.value false [.mk [_] (some t) []]), h => by simpa [fitsS, FitsS] using h
  | .decl (.value false [.mk [_] (some t) [e]]), h => by
    simp only [fitsS, FitsS, Bool.and_eq_true, Bool.not_eq_true'] at h ⊢; exact ⟨h.1, fitsE_sound s e h.2⟩
  | .decl (.value false [.mk [_] (some _) (_ :: _ :: _)]), _ => by simp [FitsS]
  | .ret es, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsEs_sound s es h
  | .block ss, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsSs_sound s ss h
  | .if_ _ c b els, h => by
    simp only [fitsS, FitsS, Bool.and_eq_true] at h ⊢
    exact ⟨fitsE_sound s c h.1.1, fitsSs_sound s b h.1.2, fitsOS_sound s els h.2⟩
  | .assign _ lhs rhs, h => by
    simp only [fitsS, FitsS, Bool.and_eq_true] at h ⊢
    exact ⟨fitsEs_sound s lhs h.1, fitsEs_sound s rhs h.2⟩
  | .for_ _ _ _ b, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsSs_sound s b h
  | .expr e, h => by simp only [fitsS, FitsS] at h ⊢; exact fitsX_sound s e h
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
  | .decl (.value false [.mk [_] none []]), _
  | .decl (.value false [.mk [_] none (_ :: _ :: _)]), _ => by
    unfold FitsS; first | trivial | (split <;> first | trivial | simp_all | simp_all [fitsS])
theorem fitsSs_sound (s : Scope) : ∀ ss, fitsSs s ss = true → FitsSs s ss
  | [], _ => trivial
  | st :: ss, h => by
    simp only [fitsSs, FitsSs, Bool.and_eq_true] at h ⊢
    exact ⟨fitsS_sound s st h.1, fitsSs_sound _ ss h.2⟩
theorem fitsOS_sound (s : Scope) : ∀ els, fitsOS s els = true → FitsOS s els
  | none, _ => trivial
  | some st, h => by simp only [fitsOS, FitsOS] at h ⊢; exact fitsS_sound s st h
theorem fitsX_sound (s : Scope) : ∀ e, fitsX s e = true → FitsX s e
  | e, h => by
    unfold fitsX at h
    unfold FitsX
    split at h
    · rename_i q f args
      simp only [Bool.and_eq_true] at h
      exact ⟨h.1.1.1, h.1.1.2, isCallKind_eq h.1.2, fitsEs_sound s args h.2⟩
    · split
      · simp_all
      · exact h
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

/-- The sealed types of a program the lowering knows: those of the table `sealedTable ds`
    (each case's fields `val`s of base kinds), in declaration order, with their cases. -/
def progSealeds (ds : Spec.Decls) : List (String × Cases) :=
  ds.sealeds.filterMap fun x => (sealedTable ds x.1).map (x.1, ·)

/-- Each case of those sealed types, by name: its sealed type and that type's cases. -/
def caseTable (ds : Spec.Decls) (C : String) : Option (String × Cases) :=
  (progSealeds ds).find? fun x => (x.2.lookup C).isSome

mutual
/-- The most arms any `match` in `e` has (`0` with no `match`). -/
def maxArms : Spec.Expr → Nat
  | .lit _ | .name _ | .unsupported _ => 0
  | .unary _ e | .select e _ | .paren e | .named _ e | .incdec _ e => maxArms e
  | .binary _ l r => max (maxArms l) (maxArms r)
  | .call f as => max (maxArms f) (maxArmsL as)
  | .tuple es | .block es | .interp es => maxArmsL es
  | .ifExpr c a b => max (maxArms c) (max (maxArms a) (maxArms b))
  | .mtch x cs => max (max (maxArms x) cs.length) (maxArmsA cs)
  | .ifStmt c a b => max (maxArms c) (max (maxArms a) (maxArmsO b))
  | .ret v => maxArmsO v
  | .assign _ ts vs => max (maxArmsL ts) (maxArmsL vs)
  | .decl _ _ _ _ vs => maxArmsL vs
  | .lambda _ _ b => maxArms b
def maxArmsL : List Spec.Expr → Nat
  | [] => 0
  | e :: es => max (maxArms e) (maxArmsL es)
def maxArmsO : Option Spec.Expr → Nat
  | none => 0
  | some e => maxArms e
def maxArmsA : List (Spec.Pat × Option Spec.Expr × Spec.Expr) → Nat
  | [] => 0
  | (_, g, b) :: cs => max (max (maxArmsO g) (maxArms b)) (maxArmsA cs)
end

/-- **A lowered program's step factor** (step 4b): `1` with no sealed type of the table,
    step 4a's counts; else at least `2`, a case's constructor `C{}.Apply(args)` costing GoCore
    `Apply`'s step and one `NewImmutable` per field beyond its arguments against galaspec's one
    step at the node (`lowerC`'s guard `2 ≤ sg.S`), and (step 4c) at least `matchCost` of the
    program's largest `match` (`12` per arm and one), each arm's prefix tried before the arm
    that matches against galaspec's one step at the `match` (`lowerT`'s guard). The factor is
    one per program: a large `match` loosens every function's bound (sound, loose). -/
def progS (ds : Spec.Decls) : Nat :=
  if (progSealeds ds).isEmpty then 1
  else max 2 (matchCost (ds.funcs.foldl (fun m p => max m (maxArms p.2.body)) 0))

/-- Each function's parameter names and defaults, which the lowering resolves a call's
    arguments against (`resolveArgs`): for the functions the lowering calls (`sigOf`). -/
def progAr (ds : Spec.Decls) : String → Option (List String × List (Option Spec.Expr)) :=
  fun f => (ds.funcs.lookup f).bind fun F =>
    (sigOf (structTable ds) (sealedTable ds) F).map fun _ => (F.params.map (·.name), F.defaults)

/-- What the lowering knows of a program: the signatures of its functions of the lowered
    kinds (`sigOf`, its structs and sealed types those of the tables), its structs
    (`structTable`), its sealed types and their cases, and its step factor (`progS`). -/
def progSigs (ds : Spec.Decls) (fm : Bool := false) : Sigs :=
  { fn := fun f => (ds.funcs.lookup f).bind fun F =>
      (sigOf (structTable ds) (sealedTable ds) F).map fun (xks, ρ) => (xks.map (·.2), ρ)
    st := structTable ds
    se := sealedTable ds
    ce := caseTable ds
    S := progS ds
    S_pos := by unfold progS; split <;> omega
    fm := fm
    ar := progAr ds }

/-- **A program with no struct and no sealed type**: its `progSigs` is `Sigs.ofFn` of its
    signatures. -/
theorem progSigs_ofFn {ds : Spec.Decls} {fn : String → Option (List Kind × Kind)}
    (hfn : ∀ f, (progSigs ds).fn f = fn f) (hst : ds.structs = []) (hse : ds.sealeds = []) :
    progSigs ds = Sigs.ofFn fn (progAr ds) := by
  have h1 : (progSigs ds).fn = fn := funext hfn
  have h2 : structTable ds = fun _ => none := by funext S; simp [structTable, hst]
  have h3 : sealedTable ds = fun _ => none := by funext T; simp [sealedTable, hse]
  have h4 : caseTable ds = fun _ => none := by funext C; simp [caseTable, progSealeds, hse]
  have h5 : progS ds = 1 := by simp [progS, progSealeds, hse]
  unfold progSigs at h1 ⊢
  simp only [Sigs.ofFn, Sigs.mk.injEq]
  exact ⟨h1, h2, h3, h4, h5, trivial, trivial⟩

/-- **The step factor of a lowered program** is `progS`. -/
theorem progSigs_S (ds : Spec.Decls) (fm : Bool := false) : (progSigs ds fm).S = progS ds := rfl

/-- A program with no sealed type of the table runs at the step-3 and step-4a counts
    (`calls_correct_one`). -/
theorem progS_one {ds : Spec.Decls} (h : progSealeds ds = []) : progS ds = 1 := by simp [progS, h]

/-- Names a lowered function, struct or sealed type must not have: the lowering's names for
    the constants and types it uses, and `init`. -/
def reservedNames : List String := ["true", "false", "int", "bool", "string", "uint8", "init"]

/-- Go's predeclared identifiers (`types.Universe`). The transformer renames a local, and so
    an `Apply` parameter, of one of these names or `std` (`localGoName`); the lowering does
    not model the rename, so it refuses a case field of these names. -/
def goPredeclared : List String :=
  ["any", "bool", "byte", "comparable", "complex64", "complex128", "error", "float32", "float64",
   "int", "int8", "int16", "int32", "int64", "rune", "string", "uint", "uint8", "uint16", "uint32",
   "uint64", "uintptr", "true", "false", "iota", "nil", "append", "cap", "clear", "close", "complex",
   "copy", "delete", "imag", "len", "make", "max", "min", "new", "panic", "print", "println", "real",
   "recover"]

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

/-- A sealed type's struct, as the transformer writes it: `type T struct { slots; _variant uint8 }`. -/
def sealedTypeDecl (x : String × Cases) : Decl := .type [.mk x.1 [] false (.structType (sealedSpecs x.2))]

/-- A case's tag constant in the block: `_T_C uint8 = tag`. -/
def tagSpec (T : String) (c : String × Nat × List (String × BKind)) : Spec :=
  .mk [tagName T c.1] (some (.ident "uint8")) [.intLit c.2.1]

/-- A sealed type's tag constants: `const ( _T_C uint8 = tag; .. )`. -/
def tagsDecl (x : String × Cases) : Decl := .value true (x.2.map (tagSpec x.1))

/-- A case's type: `type C struct {}`. -/
def caseTypeDecl (C : String) : Decl := .type [.mk C [] false (.structType [])]

/-- A case's constructor: `func (_ C) Apply(F1 K1, ..) T { return T{..} }`. -/
def applyDecl (T : String) (cs : Cases) (c : String × Nat × List (String × BKind)) : Decl :=
  .func "Apply" (some (.mk ["_"] (.ident c.1))) [] (applyMethod 0 T c.1 cs c.2.2).sig (some (applyBody T c.1 c.2.2))

/-- A case's extractor: `func (_ C) Unapply(v T) R { .. }` (`UnapplyGo.lean`). -/
def unapplyDecl (T : String) (c : String × Nat × List (String × BKind)) : Decl :=
  .func "Unapply" (some (.mk ["_"] (.ident c.1))) [] (unapplySig T c.2.2) (some (unapplyBody T c.1 c.2.2))

/-- A case's declarations: its type, `Apply` and `Unapply`. -/
def caseDecls (T : String) (cs : Cases) (c : String × Nat × List (String × BKind)) : List Decl :=
  [caseTypeDecl c.1, applyDecl T cs c, unapplyDecl T c]

/-- **A sealed type's declarations** as the transformer writes them, in its order: the
    struct, the tag constants, then each case's type, `Apply` and `Unapply` (step 4b2). The
    transformer's other declarations of the type (`IsC`, `isC`, `Copy`, `Equal`, `String`,
    `NewTC`) are left out: no lowered function reaches them (M6's normalization). -/
def sealedDecls (x : String × Cases) : List Decl :=
  sealedTypeDecl x :: tagsDecl x :: x.2.flatMap (caseDecls x.1 x.2)

/-- `import "martianoff/gala/std"`. -/
def stdImport : Import := ⟨"", stdPath⟩

/-- Whether the lowered file uses the standard library: it declares a struct or a sealed type. -/
def usesStd (sts : List (String × Fields)) (ses : List (String × Cases)) : Bool := !(sts.isEmpty && ses.isEmpty)

/-- The declarations of the lowered program's file: its structs', its sealed types', then its
    functions'. -/
def mainDecls (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt)) :
    List Decl :=
  sts.map typeDecl ++ ses.flatMap sealedDecls ++ fs.map funDecl

/-- `import "fmt"`. -/
def fmtImport : Import := ⟨"", "fmt"⟩

/-- Package `main` of a lowered program: one file, which imports `fmt` when `fmt` is set (a
    lowered `main` that prints, step 5a) and the standard library when it declares a struct
    or a sealed type, in gofmt's order. -/
def mainPkg (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt))
    (fmt : Bool := false) : Package :=
  ⟨"main", "main", false, [⟨"main.go", (if fmt then [fmtImport] else []) ++ if usesStd sts ses then [stdImport] else [],
    mainDecls sts ses fs⟩]⟩

/-- The part of the standard library a lowered file reaches: `Immutable` (`stdExcerpt`),
    and with a sealed type also `Option` and `Tuple`, which its `Unapply` builds
    (`stdExcerptS`). -/
def stdOf (ses : List (String × Cases)) : Package := if ses.isEmpty then stdExcerpt else stdExcerptS

/-- The program of lowered structs, sealed types and functions: package `main` and, when it
    uses it, the part of the standard library lowered code reaches (`stdOf`). -/
def progOf (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt))
    (fmt : Bool := false) : Program :=
  ⟨mainPkg sts ses fs fmt :: if usesStd sts ses then [stdOf ses] else []⟩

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

/-- The names `main` declares for a sealed type: the type's, then each case's tag constant's
    and type's. -/
def sealedKeys (x : String × Cases) : List String :=
  x.1 :: (x.2.map fun c => tagName x.1 c.1) ++ x.2.map (·.1)

/-- The names `main` declares. -/
def declKeys (ds : Spec.Decls) : List String :=
  (progStructs ds).map (·.1) ++ (progSealeds ds).flatMap sealedKeys ++ kindNames ds

/-- **The checks for sealed types** (step 4b): `main`'s names all distinct, none reserved,
    `std` or a local type's name; every case name of the program distinct and no function's
    or struct's; each sealed type of the table with no slot named `_variant`, tags that fit
    a `uint8`, and each case's fields (`Apply`'s parameters) named none of `_`, `std`, the
    type, the case's tag constant (which `Apply`'s body reads). It also refuses a sealed type
    or case name holding `_` (the transformer's tag constant then carries the type name's
    length, `_8_My_Shape_C`, which `tagName` does not model) and a case field named like a
    Go predeclared identifier (`goPredeclared`: the transformer renames the parameter).
    `tagName T C ≠ "_"` always holds; the proof reads it from the check. -/
def sealedOK (ds : Spec.Decls) : Bool :=
  decide (declKeys ds).Nodup &&
    !((progSealeds ds).flatMap sealedKeys).any reservedNames.contains &&
    ((progSealeds ds).isEmpty || !(declKeys ds).contains "std") &&
    decide (ds.sealeds.flatMap (fun x => x.2.map (·.name))).Nodup &&
    decide ((progSealeds ds).flatMap fun x => x.2.map (·.1)).Nodup &&
    (ds.sealeds.flatMap (fun x => x.2.map (·.name))).all
      (fun C => (ds.funcs.lookup C).isNone && (ds.structs.lookup C).isNone) &&
    ((progSealeds ds).all fun x => !isLocalTypeName x.1 && !(slotsOf x.2).any (·.1 == "_variant") &&
      x.2.all fun c => !isLocalTypeName c.1 && decide (c.2.1 < 256) && tagName x.1 c.1 != "_" &&
        c.2.2.all fun f => !(f.1 == "_" || f.1 == "std" || f.1 == x.1 || f.1 == tagName x.1 c.1)) &&
    ((progSealeds ds).all fun x => !x.1.toList.contains '_' &&
      x.2.all fun c => !c.1.toList.contains '_' && c.2.2.all fun f => !goPredeclared.contains f.1)

/-- The functions of the lowered kinds, each lowered, their code allowed to call `fmt` with
    `fm` (step 5b). -/
def lowerFuns (K : Nat) (ds : Spec.Decls) (fm : Bool := false) : Option (List (String × Sig × List Stmt)) :=
  (ds.funcs.filter fun x => (sigOf (structTable ds) (sealedTable ds) x.2).isSome).mapM fun x =>
    lowerOne K (progSigs ds fm) x.1 x.2

/-! ### The `fmt` import (step 5b)

The transformer imports `fmt` where the code it writes calls it (`fmtPackage`), under the
name `fmt` unless something in scope has it. The lowering lowers with `fmt` allowed when no
function, struct, sealed type or case is named `fmt` (`fmOK`; a local of that name keeps
the interpolation it is in from lowering, `lowerC`), and imports `fmt` exactly when a
lowered body calls it (`withFmt`, the one place the flag is decided; `lowerProg_fmt`). -/

mutual
/-- Whether lowered code calls a function of the package it imports as `fmt`. It scans the
    places the lowering writes code in (a `for` is written with no init, condition or post,
    an `if` with no init); a lowering that wrote a `fmt` call elsewhere would be refused by
    `withFmt`, never left without the import. -/
def fmtE : Expr → Bool
  | .call (.selector (.ident "fmt") _) _ _ => true
  | .call f as _ => fmtE f || fmtEs as
  | .paren x | .unary _ x | .star x | .selector x _ => fmtE x
  | .binary _ x y => fmtE x || fmtE y
  | .composite _ es => fmtEs es
  | .keyValue _ v => fmtE v
  | .funcLit _ b => fmtSs b
  | _ => false
def fmtEs : List Expr → Bool
  | [] => false
  | e :: es => fmtE e || fmtEs es
def fmtSs : List Stmt → Bool
  | [] => false
  | s :: ss => fmtS s || fmtSs ss
def fmtS : Stmt → Bool
  | .block ss => fmtSs ss
  | .decl (.value _ [.mk _ _ vs]) => fmtEs vs
  | .expr x => fmtE x
  | .assign _ _ r => fmtEs r
  | .ret es => fmtEs es
  | .if_ _ c b (some e) => fmtE c || fmtSs b || fmtS e
  | .if_ _ c b none => fmtE c || fmtSs b
  | .for_ _ _ _ b => fmtSs b
  | _ => false
end

/-- Whether some lowered body calls `fmt`. -/
def usesFmt (fs : List (String × Sig × List Stmt)) : Bool := fs.any fun d => fmtSs d.2.2

/-- No function, struct, sealed type or case of the program is named `fmt`: the file can
    import `fmt` under its own name. -/
def fmOK (ds : Spec.Decls) : Bool :=
  (ds.funcs.lookup "fmt").isNone && (ds.structs.lookup "fmt").isNone && (ds.sealeds.lookup "fmt").isNone &&
    (ds.variant? "fmt").isNone

/-- **The `fmt` flag, decided** (step 5b): the code lowered (`low`) with `fmt` allowed where
    the program lets the file import it (`ok`); if some body calls `fmt` (`uses`), that, the
    flag set; else the code lowered again with `fmt` not allowed, which calls no `fmt`
    either (a lowering under the smaller flag is the same under the larger, `lowerC_monoS`,
    so the two agree). The flag is then exactly whether the code calls `fmt`
    (`withFmt_some`). -/
def withFmt {α : Type} (uses : α → Bool) (ok : Bool) (low : Bool → Option α) : Option (Bool × α) :=
  match low ok with
  | some a =>
    if uses a then (if ok then some (true, a) else none)
    else match low false with
      | some a' => if uses a' then none else some (false, a')
      | none => none
  | none => none

theorem withFmt_some {α : Type} {uses : α → Bool} {ok : Bool} {low : Bool → Option α} {u : Bool} {a : α}
    (h : withFmt uses ok low = some (u, a)) : low u = some a ∧ uses a = u := by
  unfold withFmt at h
  split at h
  · rename_i a0 h0
    split at h
    · rename_i hu
      split at h
      · rename_i hok; cases h; subst hok; exact ⟨h0, hu⟩
      · cases h
    · split at h
      · rename_i a1 h1
        split at h
        · cases h
        · rename_i hu1; cases h; exact ⟨h1, by simpa using hu1⟩
      · cases h
  · cases h

/-- Whether a program's first file imports `fmt`. -/
def progFmt (p : Program) : Bool :=
  match p.packages with
  | pk :: _ => match pk.files with
    | f :: _ => f.imports.any (·.path == "fmt")
    | [] => false
  | [] => false

/-- A method's body is `Body3` and fits the scope gc's rewrite gives it in program `p`
    (package `pkg`, file `fi`, receiver `recv`). -/
def bodyFits (p : Program) (pkg : String) (fi : Nat) (recv : Option Field) (sig : Sig) (body : List Stmt) : Bool :=
  body3Ss body && fitsSs (gcScope p pkg fi recv [] sig body) body

/-- The receiver of `Option`'s case `N`'s `Apply`, `_ N[T]`. -/
def optRecv (N : String) : Option Field := some (.mk ["_"] (.index (.ident N) [.ident "T"]))

/-- The receiver `r Option[T]` of `Option`'s `isSome` and `IsDefined`. -/
def optSelf (r : String) : Option Field := some (.mk [r] (optE (.ident "T")))

/-- Every lowered body fits the scope gc's rewrite gives it in the program, and so do each
    case's `Apply` and `Unapply` and, with a sealed type, the standard library's `Some.Apply`
    and `None.Apply`, which are `Body3`. `ProgMethods.lean`'s `fitsAllIn` restates it over
    given tables; keep the two in step (`fitsAll_of` relies on their agreement). -/
def fitsAll (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt))
    (fmt : Bool := false) : Bool :=
  (fs.all fun d => fitsSs (gcScope (progOf sts ses fs fmt) "main" 0 none [] d.2.1 d.2.2) d.2.2) &&
    (ses.all fun x => x.2.all fun c =>
      bodyFits (progOf sts ses fs fmt) "main" 0 (some (.mk ["_"] (.ident c.1))) (applyMethod 0 x.1 c.1 x.2 c.2.2).sig
        (applyBody x.1 c.1 c.2.2) &&
      bodyFits (progOf sts ses fs fmt) "main" 0 (some (.mk ["_"] (.ident c.1))) (unapplySig x.1 c.2.2)
        (unapplyBody x.1 c.1 c.2.2)) &&
    (ses.isEmpty || bodyFits (progOf sts ses fs fmt) stdPath 1 (optRecv "Some") someApplySig someApplyBody &&
      bodyFits (progOf sts ses fs fmt) stdPath 1 (optRecv "None") noneApplySig noneApplyBody &&
      bodyFits (progOf sts ses fs fmt) stdPath 1 (optSelf "s") boolSig isSomeBody &&
      bodyFits (progOf sts ses fs fmt) stdPath 1 (optSelf "o") boolSig isDefinedBody)

/-- The program's lowering: see the module docstring. -/
def lowerProg (K : Nat) (ds : Spec.Decls) : Option Program :=
  if namesOK ds && sealedOK ds then
    match withFmt usesFmt (fmOK ds) (fun u => lowerFuns K ds u) with
    | some (u, fs) => if fitsAll (progStructs ds) (progSealeds ds) fs u then
        some (progOf (progStructs ds) (progSealeds ds) fs u) else none
    | none => none
  else none

/-- What a lowering that succeeds gives: the checks passed, the lowered functions, and the
    `fmt` flag, which is whether some lowered body calls `fmt`. -/
theorem lowerProg_some {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    ∃ fs u, namesOK ds = true ∧ sealedOK ds = true ∧ lowerFuns K ds u = some fs ∧ usesFmt fs = u ∧
      fitsAll (progStructs ds) (progSealeds ds) fs u = true ∧ p = progOf (progStructs ds) (progSealeds ds) fs u := by
  unfold lowerProg at h
  split at h
  · rename_i hok
    simp only [Bool.and_eq_true] at hok
    split at h
    · rename_i u fs hw
      obtain ⟨hfs, hu⟩ := withFmt_some hw
      split at h
      · rename_i hfit; cases h; exact ⟨fs, u, hok.1, hok.2, hfs, hu, hfit, rfl⟩
      · cases h
    · cases h
  · cases h

/-- A program of lowered functions with `fmt` flag `u` imports `fmt` exactly when `u`. -/
theorem progFmt_progOf (sts : List (String × Fields)) (ses : List (String × Cases))
    (fs : List (String × Sig × List Stmt)) (u : Bool) : progFmt (progOf sts ses fs u) = u := by
  cases u <;> cases h : usesStd sts ses <;> simp [progFmt, progOf, mainPkg, h, fmtImport, stdImport] <;> decide

/-- **The `fmt` import, pinned** (step 5b): a lowered program imports `fmt` exactly when some
    lowered body calls it. -/
theorem lowerProg_fmt {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    ∃ fs, p = progOf (progStructs ds) (progSealeds ds) fs (progFmt p) ∧
      (progFmt p = true ↔ ∃ d ∈ fs, fmtSs d.2.2 = true) := by
  obtain ⟨fs, u, -, -, -, hu, -, rfl⟩ := lowerProg_some h
  rw [progFmt_progOf]
  exact ⟨fs, rfl, by rw [← hu]; simp [usesFmt]⟩

/-- **A lowering with `fmt` not allowed is the same with it allowed** (`lowerFun_monoS`). -/
theorem lowerFuns_fm {K : Nat} {ds : Spec.Decls} {fs : List (String × Sig × List Stmt)}
    (h : lowerFuns K ds = some fs) (fm : Bool) : lowerFuns K ds fm = some fs := by
  unfold lowerFuns at h ⊢
  have hS : SigsLe (progSigs ds) (progSigs ds fm) := ⟨rfl, rfl, rfl, rfl, Nat.le_refl _, fun h => (by cases h), rfl⟩
  have key : ∀ (l : List (String × Spec.Func)) (fs : List (String × Sig × List Stmt)),
      l.mapM (fun x => lowerOne K (progSigs ds) x.1 x.2) = some fs →
      l.mapM (fun x => lowerOne K (progSigs ds fm) x.1 x.2) = some fs := by
    intro l
    induction l with
    | nil => intro fs h; exact h
    | cons x l ih =>
      intro fs h
      simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
        Option.some.injEq] at h ⊢
      obtain ⟨y, hy, ys, hys, rfl⟩ := h
      refine ⟨y, ?_, ys, ih ys hys, rfl⟩
      simp only [lowerOne, Option.bind_eq_bind, Option.bind_eq_some_iff] at hy ⊢
      obtain ⟨sig, hsig, lb, hlb, hy⟩ := hy
      exact ⟨sig, hsig, lb, lowerFun_monoS hS x.1 x.2 lb hlb, hy⟩
  exact key _ fs h

/-- Functions whose lowering calls no `fmt`: the flag is `false`, the bodies those of the
    lowering with `fmt` not allowed. -/
theorem withFmt_lowerFuns {K : Nat} {ds : Spec.Decls} {fs : List (String × Sig × List Stmt)}
    (hl : lowerFuns K ds = some fs) (hu : usesFmt fs = false) :
    withFmt usesFmt (fmOK ds) (fun u => lowerFuns K ds u) = some (false, fs) := by
  simp [withFmt, lowerFuns_fm hl, hu]

/-! ## `buildCtx` of a lowered program -/

theorem forIn_yield {σ α : Type} (L : List α) (init : σ) (f : α → σ → σ) (body : α → σ → Id (ForInStep σ))
    (hb : ∀ a ∈ L, ∀ s, body a s = pure (ForInStep.yield (f a s))) :
    (forIn L init body).run = L.foldl (fun s a => f a s) init := by
  induction L generalizing init with
  | nil => rfl
  | cons a L ih =>
    simp only [List.forIn_cons, List.foldl_cons, hb a (List.mem_cons_self ..)]
    exact ih _ fun a' ha' => hb a' (List.mem_cons_of_mem _ ha')

/-- Each entry of `l` inserted into `m`, in order. -/
def insAll {β : Type} (m : Std.HashMap String β) (l : List (String × β)) : Std.HashMap String β :=
  l.foldl (fun m e => m.insert e.1 e.2) m

theorem insAll_append {β : Type} (m : Std.HashMap String β) (a b : List (String × β)) :
    insAll m (a ++ b) = insAll (insAll m a) b := by
  simp [insAll, List.foldl_append]

theorem insAll_flatMap {α β : Type} (g : α → List (String × β)) :
    ∀ (L : List α) (m : Std.HashMap String β), insAll m (L.flatMap g) = L.foldl (fun m d => insAll m (g d)) m
  | [], _ => rfl
  | d :: L, m => by
    rw [List.flatMap_cons, insAll_append, List.foldl_cons, insAll_flatMap g L]

/-- A constant block's objects (in file 0), its specs' `iota`s from `i` on; a spec without
    a type or values does not occur in a lowered file. -/
def constEntries : List Spec → Nat → List (String × Obj)
  | [], _ => []
  | .mk ns ty vs :: rest, i => ns.zipIdx.map (fun xk => (xk.1, .const 0 ty vs[xk.2]? i)) ++ constEntries rest (i + 1)

/-- The objects a declaration of the lowered file declares (in file 0). -/
def dEntries : Decl → List (String × Obj)
  | .type [s@(.mk n _ _ _)] => [(n, .type 0 s)]
  | .func n none tps sig b => [(n, .func 0 tps sig b)]
  | .value true specs => constEntries specs 0
  | _ => []

/-- The methods a declaration of the lowered file declares (in file 0). -/
def dMeths : Decl → List (String × Method)
  | .func n (some (.mk rn rty)) _ sig b =>
    match recvBase rty with
    | some (base, tps, ptr) =>
      [(toString base ++ toString "." ++ toString n,
        { file := 0, recvName := rn.head?.getD "", ptr, recvTParams := tps, sig, body := b })]
    | none => []
  | _ => []

/-- **A sealed type's tag constants**, as `buildPkg`'s loop reads the block. -/
theorem tags_forIn (T : String)
    (body : Spec → Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat →
      Id (ForInStep (Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat)))
    (hb : ∀ c st, body (tagSpec T c) st = pure (.yield
      (st.1.insert (tagName T c.1) (.const 0 (some (.ident "uint8")) (some (.intLit c.2.1)) st.2.2),
        (none, some (.ident "uint8"), [.intLit c.2.1]), st.2.2 + 1))) :
    ∀ (cs : Cases) (st : Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat),
      (forIn (cs.map (tagSpec T)) st body).run.1 = insAll st.1 (constEntries (cs.map (tagSpec T)) st.2.2)
  | [], st => rfl
  | c :: cs, st => by
    simp only [List.map_cons, List.forIn_cons, hb]
    show (forIn (cs.map (tagSpec T)) _ body).run.1 = _
    rw [tags_forIn T body hb cs]
    simp [constEntries, tagSpec, insAll]

/-- The state of `buildPkg`'s loop over a file's declarations. -/
abbrev PkgSt := Std.HashMap String Obj × Std.HashMap String Method × Array VarDecl × Array (Nat × Option (List Stmt))

/-- One declaration of the lowered file read into the tables. -/
def declStep (d : Decl) (s : PkgSt) : PkgSt := (insAll s.1 (dEntries d), insAll s.2.1 (dMeths d), s.2.2)

theorem declStep_fold (L : List Decl) (s : PkgSt) :
    L.foldl (fun s d => declStep d s) s = (insAll s.1 (L.flatMap dEntries), insAll s.2.1 (L.flatMap dMeths), s.2.2) := by
  induction L generalizing s with
  | nil => rfl
  | cons d L ih =>
    rw [List.foldl_cons, ih]
    simp [declStep, List.flatMap_cons, insAll_append]

theorem mem_mainDecls {sts : List (String × Fields)} {ses : List (String × Cases)} {fs : List (String × Sig × List Stmt)}
    {d : Decl} (h : d ∈ mainDecls sts ses fs) :
    (∃ t, d = typeDecl t) ∨ (∃ x, d = sealedTypeDecl x) ∨ (∃ x, d = tagsDecl x) ∨ (∃ C, d = caseTypeDecl C) ∨
      (∃ x ∈ ses, ∃ c ∈ x.2, d = applyDecl x.1 x.2 c) ∨ (∃ x ∈ ses, ∃ c ∈ x.2, d = unapplyDecl x.1 c) ∨
      ∃ y ∈ fs, d = funDecl y := by
  simp only [mainDecls, List.mem_append, List.mem_map, List.mem_flatMap, sealedDecls, caseDecls, List.mem_cons] at h
  rcases h with (⟨t, -, rfl⟩ | ⟨x, hx, rfl | rfl | h⟩) | ⟨y, hy, rfl⟩
  · exact .inl ⟨t, rfl⟩
  · exact .inr (.inl ⟨x, rfl⟩)
  · exact .inr (.inr (.inl ⟨x, rfl⟩))
  · obtain ⟨c, hc, h⟩ := h
    try simp only [List.not_mem_nil, or_false] at h
    rcases h with rfl | rfl | rfl
    · exact .inr (.inr (.inr (.inl ⟨c.1, rfl⟩)))
    · exact .inr (.inr (.inr (.inr (.inl ⟨x, hx, c, hc, rfl⟩))))
    · exact .inr (.inr (.inr (.inr (.inr (.inl ⟨x, hx, c, hc, rfl⟩)))))
  · exact .inr (.inr (.inr (.inr (.inr (.inr ⟨y, hy, rfl⟩)))))

/-- **Package `main`'s tables**: each declaration's objects and methods under their names,
    and the file's imports. -/
theorem buildPkg_main (names : Std.HashMap String String) (sts : List (String × Fields))
    (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt)) (h : ∀ d ∈ fs, d.1 ≠ "init")
    (fmt : Bool := false) :
    (buildPkg names (mainPkg sts ses fs fmt)).objs = insAll ∅ ((mainDecls sts ses fs).flatMap dEntries) ∧
    (buildPkg names (mainPkg sts ses fs fmt)).methods = insAll ∅ ((mainDecls sts ses fs).flatMap dMeths) ∧
    (buildPkg names (mainPkg sts ses fs fmt)).imports[0]? =
      some ((if fmt then [(importName names fmtImport, "fmt")] else []) ++
        if usesStd sts ses then [(importName names stdImport, stdPath)] else []) ∧
    (buildPkg names (mainPkg sts ses fs fmt)).vars = #[] ∧ (buildPkg names (mainPkg sts ses fs fmt)).inits = #[] := by
  have key : ∀ (body : Decl → PkgSt → Id (ForInStep PkgSt)),
      (∀ d ∈ mainDecls sts ses fs, ∀ s, body d s = pure (ForInStep.yield (declStep d s))) →
      (forIn (mainDecls sts ses fs) ((∅, ∅, #[], #[]) : PkgSt) body).run =
        (insAll ∅ ((mainDecls sts ses fs).flatMap dEntries), insAll ∅ ((mainDecls sts ses fs).flatMap dMeths), #[], #[]) := by
    intro body hb
    rw [forIn_yield _ _ declStep body hb, declStep_fold]
  refine ⟨?_, ?_, ?_, ?_, ?_⟩
  · simp [buildPkg, mainPkg]
    rw [key]
    intro d hd s
    rcases mem_mainDecls hd with ⟨t, rfl⟩ | ⟨x, rfl⟩ | ⟨x, rfl⟩ | ⟨C, rfl⟩ | ⟨x', -, c, -, rfl⟩ | ⟨x', -, c, -, rfl⟩ |
      ⟨y, hy, rfl⟩
    · simp [typeDecl, declStep, dEntries, dMeths, insAll]
    · simp [sealedTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp only [tagsDecl, declStep, dEntries, dMeths]
      rw [show ∀ (y : Id (Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat)),
          (fun a => ForInStep.yield (a.1, s.2.1, s.2.2.1, s.2.2.2)) <$> y =
            pure (ForInStep.yield (y.run.1, s.2.1, s.2.2.1, s.2.2.2)) from fun y => rfl]
      rw [tags_forIn x.1 _ ?_ x.2 (s.1, (none, none, []), 0)]
      · rfl
      · intro c st; simp [tagSpec]
    · simp [caseTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp [applyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [unapplyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [funDecl, declStep, dEntries, dMeths, insAll, h y hy]
  · simp [buildPkg, mainPkg]
    rw [key]
    intro d hd s
    rcases mem_mainDecls hd with ⟨t, rfl⟩ | ⟨x, rfl⟩ | ⟨x, rfl⟩ | ⟨C, rfl⟩ | ⟨x', -, c, -, rfl⟩ | ⟨x', -, c, -, rfl⟩ |
      ⟨y, hy, rfl⟩
    · simp [typeDecl, declStep, dEntries, dMeths, insAll]
    · simp [sealedTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp only [tagsDecl, declStep, dEntries, dMeths]
      rw [show ∀ (y : Id (Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat)),
          (fun a => ForInStep.yield (a.1, s.2.1, s.2.2.1, s.2.2.2)) <$> y =
            pure (ForInStep.yield (y.run.1, s.2.1, s.2.2.1, s.2.2.2)) from fun y => rfl]
      rw [tags_forIn x.1 _ ?_ x.2 (s.1, (none, none, []), 0)]
      · rfl
      · intro c st; simp [tagSpec]
    · simp [caseTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp [applyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [unapplyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [funDecl, declStep, dEntries, dMeths, insAll, h y hy]
  · cases hs : usesStd sts ses <;> cases fmt <;> simp [buildPkg, mainPkg, hs, stdImport, fmtImport]
  · simp [buildPkg, mainPkg]
    rw [key]
    intro d hd s
    rcases mem_mainDecls hd with ⟨t, rfl⟩ | ⟨x, rfl⟩ | ⟨x, rfl⟩ | ⟨C, rfl⟩ | ⟨x', -, c, -, rfl⟩ | ⟨x', -, c, -, rfl⟩ |
      ⟨y, hy, rfl⟩
    · simp [typeDecl, declStep, dEntries, dMeths, insAll]
    · simp [sealedTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp only [tagsDecl, declStep, dEntries, dMeths]
      rw [show ∀ (y : Id (Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat)),
          (fun a => ForInStep.yield (a.1, s.2.1, s.2.2.1, s.2.2.2)) <$> y =
            pure (ForInStep.yield (y.run.1, s.2.1, s.2.2.1, s.2.2.2)) from fun y => rfl]
      rw [tags_forIn x.1 _ ?_ x.2 (s.1, (none, none, []), 0)]
      · rfl
      · intro c st; simp [tagSpec]
    · simp [caseTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp [applyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [unapplyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [funDecl, declStep, dEntries, dMeths, insAll, h y hy]
  · simp [buildPkg, mainPkg]
    rw [key]
    intro d hd s
    rcases mem_mainDecls hd with ⟨t, rfl⟩ | ⟨x, rfl⟩ | ⟨x, rfl⟩ | ⟨C, rfl⟩ | ⟨x', -, c, -, rfl⟩ | ⟨x', -, c, -, rfl⟩ |
      ⟨y, hy, rfl⟩
    · simp [typeDecl, declStep, dEntries, dMeths, insAll]
    · simp [sealedTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp only [tagsDecl, declStep, dEntries, dMeths]
      rw [show ∀ (y : Id (Std.HashMap String Obj × (Option Expr × Option Expr × List Expr) × Nat)),
          (fun a => ForInStep.yield (a.1, s.2.1, s.2.2.1, s.2.2.2)) <$> y =
            pure (ForInStep.yield (y.run.1, s.2.1, s.2.2.1, s.2.2.2)) from fun y => rfl]
      rw [tags_forIn x.1 _ ?_ x.2 (s.1, (none, none, []), 0)]
      · rfl
      · intro c st; simp [tagSpec]
    · simp [caseTypeDecl, declStep, dEntries, dMeths, insAll]
    · simp [applyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [unapplyDecl, declStep, dEntries, dMeths, insAll, recvBase]
    · simp [funDecl, declStep, dEntries, dMeths, insAll, h y hy]

/-! ## Lookups in the tables -/

theorem foldl_insert_not_mem {β : Type} (g : α → β) (key : α → String) (ds : List α) (m : Std.HashMap String β)
    (x : String) (h : ∀ d ∈ ds, key d ≠ x) :
    (ds.foldl (fun m d => m.insert (key d) (g d)) m)[x]? = m[x]? := by
  induction ds generalizing m with
  | nil => rfl
  | cons d ds ih =>
    simp only [List.foldl_cons]
    rw [ih _ (fun e he => h e (List.mem_cons_of_mem _ he)), Std.HashMap.getElem?_insert]
    have : (key d == x) = false := by simp [h d (List.mem_cons_self ..)]
    simp [this]

theorem foldl_insert_mem {β : Type} (g : α → β) (key : α → String) (ds : List α) (m : Std.HashMap String β)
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


theorem foldl_insert_val {β : Type} (g : α → β) (key : α → String) (ds : List α) (m : Std.HashMap String β)
    (x : String) (o : β) (h : (ds.foldl (fun m d => m.insert (key d) (g d)) m)[x]? = some o) :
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

/-- **`stdExcerptS`, built, is what `StdOptOK` asks.** -/
theorem stdOptOK_buildPkg (cx : Ctx) (names : Std.HashMap String String)
    (h : cx.pkgs.get? stdPath = some (buildPkg names stdExcerptS)) : StdOptOK cx (buildPkg names stdExcerptS) := by
  have hS : (toString "Some" ++ toString "." ++ toString "Apply") = "Some.Apply" := rfl
  have hN : (toString "None" ++ toString "." ++ toString "Apply") = "None.Apply" := rfl
  have hG : (toString "Immutable" ++ toString "." ++ toString "Get") = "Immutable.Get" := rfl
  have hI : (toString "Option" ++ toString "." ++ toString "isSome") = "Option.isSome" := rfl
  have hD : (toString "Option" ++ toString "." ++ toString "IsDefined") = "Option.IsDefined" := rfl
  refine ⟨⟨h, ?_, ?_, ?_, ?_⟩, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_, ?_⟩ <;>
    simp [buildPkg, stdExcerptS, stdExcerpt, stdOptFiles, stdOptionDecls, stdImmFile, stdImmutableDecl, stdGetDecl,
      stdNewImmutableDecl, immSpec, recvBase, immE, optSpec, optCaseSpec, tupleSpec, stdOptTagsDecl, optApplyDecl,
      optMethodDecl, optE, getMethod, someApplyMethod, noneApplyMethod, isSomeMethod, isDefinedMethod, hG, hS, hN, hI, hD,
      Std.HashMap.getElem_insert, Std.HashMap.contains_insert]

/-- The context of a lowered program: its package `main`, and the standard library's
    excerpt when `main` declares a struct, both read with the program's package names,
    under which `main`'s import of the standard library is named `std`. -/
theorem buildCtx_progOf (sts : List (String × Fields)) (ses : List (String × Cases))
    (fs : List (String × Sig × List Stmt)) (fmt : Bool := false) :
    ∃ names : Std.HashMap String String, (usesStd sts ses = true → importName names stdImport = "std") ∧
      (buildCtx (progOf sts ses fs fmt)).pkgs.get? "main" = some (buildPkg names (mainPkg sts ses fs fmt)) ∧
      (usesStd sts ses = true →
        (buildCtx (progOf sts ses fs fmt)).pkgs.get? stdPath = some (buildPkg names (stdOf ses))) ∧
      importName names fmtImport = "fmt" := by
  have hpath : (stdOf ses).path = stdPath := by unfold stdOf; split <;> rfl
  have hname : (stdOf ses).name = "std" := by unfold stdOf; split <;> rfl
  refine ⟨(progOf sts ses fs fmt).packages.foldl (fun m p => m.insert p.path p.name) {}, ?_, ?_, ?_, ?_⟩
  · intro hs; simp [progOf, hs, mainPkg, importName, stdImport, hpath, hname, stdPath]
  · cases hs : usesStd sts ses <;> simp [buildCtx, progOf, hs, mainPkg, hpath, Std.HashMap.getElem_insert, stdPath]
  · intro hs
    simp [buildCtx, progOf, hs, mainPkg, hpath, stdPath]
  · cases hs : usesStd sts ses <;>
      simp [progOf, hs, mainPkg, importName, fmtImport, hpath, stdPath, Std.HashMap.getD_insert, fmt_split]

/-- **The standard library's excerpt, built, is what `StdOK` asks**, with or without
    `Option` and `Tuple`. -/
theorem stdOK_buildPkg (cx : Ctx) (names : Std.HashMap String String) (ses : List (String × Cases))
    (h : cx.pkgs.get? stdPath = some (buildPkg names (stdOf ses))) : StdOK cx (buildPkg names (stdOf ses)) := by
  unfold stdOf at h ⊢
  split
  all_goals rename_i hse; simp only [hse, ite_true, ite_false, Bool.false_eq_true] at h
  · exact { pkg := h
            imm := by
              simp [buildPkg, stdExcerpt, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase,
                immE, Std.HashMap.getElem_insert]
            newImm := by
              simp [buildPkg, stdExcerpt, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase, immE]
            get := by
              simp [buildPkg, stdExcerpt, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase,
                immE, getMethod, show (toString "Immutable" ++ toString "." ++ toString "Get") = "Immutable.Get" from rfl]
            imports := by
              simp [buildPkg, stdExcerpt, stdImmFile, stdImmutableDecl, stdGetDecl, stdNewImmutableDecl, immSpec, recvBase,
                immE] }
  · exact (stdOptOK_buildPkg cx names h).toStdOK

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
        cases hl : ds.structs.lookup S with
        | none => simp only [hl] at h ⊢; exact h
        | some l =>
          simp only [hl, Option.map_eq_some_iff] at h ⊢
          obtain ⟨fs, hf, rfl⟩ := h
          exact ⟨fs, fieldsWith_mono (tyKindD_succ d) l fs hf, rfl⟩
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
        cases hl : ds.structs.lookup S with
        | none =>
          simp only [hl, Option.map_eq_some_iff] at h
          obtain ⟨_, -, he⟩ := h; cases he
        | some l =>
          simp only [hl, Option.map_eq_some_iff] at h
          obtain ⟨fs', hf, he⟩ := h
          cases he
          exact ⟨l, d, Nat.lt_succ_self d, hl, hf⟩
      | _ => cases h

/-- A sealed kind at any depth is a sealed type of the table. -/
theorem tyKindD_sealed {ds : Spec.Decls} : ∀ (d : Nat) (t : Spec.Ty) (T : String) (cs : Cases),
    tyKindD ds d t = some (.sealed_ T cs) → sealedTable ds T = some cs
  | 0, t, T, cs, h => by
    simp only [tyKindD] at h; exact absurd (tyKindS_base h) (by simp [Kind.base])
  | d + 1, t, T, cs, h => by
    cases hs : tyKindS t with
    | some k' =>
      simp only [tyKindD, hs, Option.some.injEq] at h; subst h
      exact absurd (tyKindS_base hs) (by simp [Kind.base])
    | none =>
      simp only [tyKindD, hs] at h
      cases t with
      | name S =>
        cases hl : ds.structs.lookup S with
        | none =>
          simp only [hl, Option.map_eq_some_iff] at h
          obtain ⟨cs', hcs, he⟩ := h; cases he; exact hcs
        | some l =>
          simp only [hl, Option.map_eq_some_iff] at h
          obtain ⟨_, -, he⟩ := h; cases he
      | _ => cases h

/-- Each struct kind among `fs`'s fields is one of the struct table, each sealed kind one of
    the sealed table. -/
def TableClosed (ds : Spec.Decls) : Fields → Prop
  | .nil => True
  | .cons _ _ k r => (∀ P fs, k = .struct_ P fs → structTable ds P = some fs) ∧
      (∀ T cs, k = .sealed_ T cs → sealedTable ds T = some cs) ∧ TableClosed ds r

theorem tableClosed {ds : Spec.Decls} {d : Nat} (hd : d ≤ typeFuel ds) :
    ∀ (l : List Spec.Field) (fs : Fields), fieldsWith (tyKindD ds d) l = some fs → TableClosed ds fs
  | [], fs, h => by simp only [fieldsWith, Option.some.injEq] at h; subst h; trivial
  | f :: l, fs, h => by
    simp only [fieldsWith, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨t, -, k, hk, r, hr, rfl⟩ := h
    refine ⟨fun P fs' he => ?_, fun T cs he => by subst he; exact tyKindD_sealed d t T cs hk, tableClosed hd l r hr⟩
    subst he
    obtain ⟨l', d', hd', hl', hf⟩ := tyKindD_struct d t P fs' hk
    unfold structTable kindFields kindFieldsD
    rw [hl']
    exact fieldsWith_mono (fun t k h => tyKindD_le (by omega) h) l' fs' hf

theorem structTable_closed {ds : Spec.Decls} {S : String} {fs : Fields} (h : structTable ds S = some fs) :
    TableClosed ds fs := by
  obtain ⟨l, -, hk⟩ := Option.bind_eq_some_iff.mp h
  exact tableClosed (Nat.le_refl _) l fs hk

/-- Each field's kind resolves in `pm`, where every struct and sealed type of the tables is
    declared. -/
theorem fields_decl {ds : Spec.Decls} {pm : PkgCtx}
    (hdecl : ∀ P fs, structTable ds P = some fs → isLocalTypeName P = false ∧
      ∃ fi, pm.objs.get? P = some (.type fi (.mk P [] false (.structType fs.specs))))
    (hdeclS : ∀ T cs, sealedTable ds T = some cs → isLocalTypeName T = false ∧
      ∃ fi, pm.objs.get? T = some (.type fi (.mk T [] false (.structType (sealedSpecs cs))))) :
    ∀ fs : Fields, TableClosed ds fs → fs.decl pm
  | .nil, _ => trivial
  | .cons _ _ k r, ⟨hk, hk', hr⟩ => by
    refine ⟨?_, fields_decl hdecl hdeclS r hr⟩
    cases k with
    | struct_ P fs' => exact hdecl P fs' (hk P fs' rfl)
    | sealed_ T cs => exact hdeclS T cs (hk' T cs rfl)
    | _ => trivial

mutual
/-- Where every struct of the table is declared as the lowering writes it, its kind is a
    `KindOK` one, nested structs included. -/
theorem kindOK_table {ds : Spec.Decls} {cx : Ctx}
    (hS : ∀ S fs, structTable ds S = some fs → (∃ pm fi, StructOK cx pm fi S fs) ∧ (fs.tys.map (·.1)).Nodup)
    (hT : ∀ T cs, sealedTable ds T = some cs → KindOK cx (.sealed_ T cs)) :
    ∀ k : Kind, (∀ P fs, k = .struct_ P fs → structTable ds P = some fs) →
      (∀ T cs, k = .sealed_ T cs → sealedTable ds T = some cs) → KindOK cx k
  | .struct_ S fs, hk, _ => by
    have ht := hk S fs rfl
    obtain ⟨ho, hn⟩ := hS S fs ht
    exact ⟨ho, hn, fieldsOK_table hS hT fs (structTable_closed ht)⟩
  | .sealed_ T cs, _, hk => hT T cs (hk T cs rfl)
  | .int, _, _ => trivial
  | .bool, _, _ => trivial
  | .str, _, _ => trivial
theorem fieldsOK_table {ds : Spec.Decls} {cx : Ctx}
    (hS : ∀ S fs, structTable ds S = some fs → (∃ pm fi, StructOK cx pm fi S fs) ∧ (fs.tys.map (·.1)).Nodup)
    (hT : ∀ T cs, sealedTable ds T = some cs → KindOK cx (.sealed_ T cs)) :
    ∀ fs : Fields, TableClosed ds fs → FieldsOK cx fs
  | .nil, _ => trivial
  | .cons _ _ k r, hc => ⟨kindOK_table hS hT k hc.1 hc.2.1, fieldsOK_table hS hT r hc.2.2⟩
end

/-! ## The sealed types' declarations, read -/

theorem insAll_mem {β : Type} {L : List (String × β)} (hn : (L.map (·.1)).Nodup) {k : String} {v : β}
    (h : (k, v) ∈ L) (m : Std.HashMap String β) : (insAll m L)[k]? = some v :=
  foldl_insert_mem Prod.snd Prod.fst L m hn (k, v) h

theorem insAll_not_mem {β : Type} {L : List (String × β)} {x : String} (h : ∀ e ∈ L, e.1 ≠ x)
    (m : Std.HashMap String β) : (insAll m L)[x]? = m[x]? :=
  foldl_insert_not_mem Prod.snd Prod.fst L m x h

theorem insAll_val {β : Type} {L : List (String × β)} (m : Std.HashMap String β) {x : String} {o : β}
    (h : (insAll m L)[x]? = some o) : m[x]? = some o ∨ ∃ e ∈ L, e.2 = o :=
  foldl_insert_val Prod.snd Prod.fst L m x o h

theorem constEntries_keys (T : String) : ∀ (cs : Cases) (i : Nat),
    (constEntries (cs.map (tagSpec T)) i).map (·.1) = cs.map fun c => tagName T c.1
  | [], _ => rfl
  | c :: cs, i => by
    simp [constEntries, tagSpec, constEntries_keys T cs (i + 1)]

theorem constEntries_mem (T : String) : ∀ (cs : Cases) (i : Nat) (c : String × Nat × List (String × BKind)),
    c ∈ cs → ∃ j, (tagName T c.1, Obj.const 0 (some (.ident "uint8")) (some (.intLit c.2.1)) j) ∈
      constEntries (cs.map (tagSpec T)) i
  | [], _, _, h => by cases h
  | c' :: cs, i, c, h => by
    rcases List.mem_cons.mp h with rfl | h
    · exact ⟨i, by simp [constEntries, tagSpec]⟩
    · obtain ⟨j, hj⟩ := constEntries_mem T cs (i + 1) c h
      exact ⟨j, by simp only [List.map_cons, constEntries, tagSpec]; exact List.mem_append_right _ hj⟩

theorem constEntries_obj (T : String) : ∀ (cs : Cases) (i : Nat) (e : String × Obj),
    e ∈ constEntries (cs.map (tagSpec T)) i → ∃ ty v j, e.2 = .const 0 ty v j
  | [], _, _, h => by cases h
  | c :: cs, i, e, h => by
    simp only [List.map_cons, constEntries, tagSpec, List.mem_append] at h
    rcases h with h | h
    · simp at h; subst h; exact ⟨_, _, _, rfl⟩
    · exact constEntries_obj T cs (i + 1) e h

theorem caseDecls_keys (T : String) (cs : Cases) : ∀ L : Cases,
    ((L.flatMap (caseDecls T cs)).flatMap dEntries).map (·.1) = L.map (·.1)
  | [] => rfl
  | c :: L => by
    rw [List.flatMap_cons, List.flatMap_append, List.map_append, caseDecls_keys T cs L]
    simp [caseDecls, caseTypeDecl, applyDecl, unapplyDecl, dEntries]

theorem sealedDecls_keys (x : String × Cases) : ((sealedDecls x).flatMap dEntries).map (·.1) = sealedKeys x := by
  simp only [sealedDecls, List.flatMap_cons, List.map_append]
  rw [caseDecls_keys x.1 x.2 x.2]
  simp only [sealedTypeDecl, tagsDecl, dEntries, constEntries_keys, sealedKeys]
  simp

theorem flatMap_keys (L : List Decl) :
    (L.flatMap dEntries).map (·.1) = L.flatMap fun d => (dEntries d).map (·.1) := by
  induction L with
  | nil => rfl
  | cons d L ih => simp [List.flatMap_cons, ih]

theorem entries_keys (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt)) :
    ((mainDecls sts ses fs).flatMap dEntries).map (·.1) = sts.map (·.1) ++ ses.flatMap sealedKeys ++ fs.map (·.1) := by
  have h1 : ∀ sts : List (String × Fields), ((sts.map typeDecl).flatMap dEntries).map (·.1) = sts.map (·.1) := by
    intro sts; induction sts with
    | nil => rfl
    | cons t sts ih => rw [List.map_cons, List.flatMap_cons, List.map_append, ih]; simp [typeDecl, dEntries]
  have h2 : ∀ ses : List (String × Cases), ((ses.flatMap sealedDecls).flatMap dEntries).map (·.1) = ses.flatMap sealedKeys := by
    intro ses; induction ses with
    | nil => rfl
    | cons x ses ih => rw [List.flatMap_cons, List.flatMap_append, List.map_append, ih, sealedDecls_keys, List.flatMap_cons]
  have h3 : ∀ fs : List (String × Sig × List Stmt), ((fs.map funDecl).flatMap dEntries).map (·.1) = fs.map (·.1) := by
    intro fs; induction fs with
    | nil => rfl
    | cons y fs ih => rw [List.map_cons, List.flatMap_cons, List.map_append, ih]; simp [funDecl, dEntries]
  simp only [mainDecls, List.flatMap_append, List.map_append, h1, h2, h3]

theorem entries_file0 {sts : List (String × Fields)} {ses : List (String × Cases)} {fs : List (String × Sig × List Stmt)}
    {e : String × Obj} (h : e ∈ (mainDecls sts ses fs).flatMap dEntries) :
    (∃ s, e.2 = .type 0 s) ∨ (∃ tps sig b, e.2 = .func 0 tps sig b) ∨ ∃ ty v j, e.2 = .const 0 ty v j := by
  obtain ⟨d, hd, he⟩ := List.mem_flatMap.mp h
  rcases mem_mainDecls hd with ⟨t, rfl⟩ | ⟨x, rfl⟩ | ⟨x, rfl⟩ | ⟨C, rfl⟩ | ⟨x', -, c, -, rfl⟩ | ⟨x', -, c, -, rfl⟩ |
    ⟨y, -, rfl⟩
  · simp [typeDecl, dEntries] at he; subst he; exact .inl ⟨_, rfl⟩
  · simp [sealedTypeDecl, dEntries] at he; subst he; exact .inl ⟨_, rfl⟩
  · simp only [tagsDecl, dEntries] at he; exact .inr (.inr (constEntries_obj x.1 x.2 0 e he))
  · simp [caseTypeDecl, dEntries] at he; subst he; exact .inl ⟨_, rfl⟩
  · simp [applyDecl, dEntries] at he
  · simp [unapplyDecl, dEntries] at he
  · simp [funDecl, dEntries] at he; subst he; exact .inr (.inl ⟨_, _, _, rfl⟩)

/-- The keys `buildPkg` files a case's `Apply` and `Unapply` under. -/
def applyKey (C : String) : String := toString C ++ toString "." ++ toString "Apply"
def unapplyKey (C : String) : String := toString C ++ toString "." ++ toString "Unapply"

/-- A case's methods, keyed as `buildPkg` files them. -/
def caseMeths (T : String) (cs : Cases) (c : String × Nat × List (String × BKind)) : List (String × Method) :=
  [(applyKey c.1, applyMethod 0 T c.1 cs c.2.2), (unapplyKey c.1, unapplyMethod 0 T c.1 c.2.2)]

/-- The methods of the lowered file: each case's `Apply` and `Unapply`. -/
theorem meths_eq (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt)) :
    (mainDecls sts ses fs).flatMap dMeths = ses.flatMap fun x => x.2.flatMap (caseMeths x.1 x.2) := by
  simp only [mainDecls, List.flatMap_append]
  have h1 : (sts.map typeDecl).flatMap dMeths = [] := by
    induction sts with
    | nil => rfl
    | cons t sts ih => simp [typeDecl, dMeths, ih]
  have h3 : (fs.map funDecl).flatMap dMeths = [] := by
    induction fs with
    | nil => rfl
    | cons y fs ih => simp [funDecl, dMeths, ih]
  rw [h1, h3, List.nil_append, List.append_nil]
  have hc : ∀ (T : String) (cs L : Cases), (L.flatMap (caseDecls T cs)).flatMap dMeths =
      L.flatMap (caseMeths T cs) := by
    intro T cs L
    induction L with
    | nil => rfl
    | cons c L ih =>
      rw [List.flatMap_cons, List.flatMap_append, ih, List.flatMap_cons]
      simp [caseDecls, caseMeths, caseTypeDecl, applyDecl, unapplyDecl, dMeths, recvBase, applyMethod, unapplyMethod,
        applyKey, unapplyKey]
  induction ses with
  | nil => rfl
  | cons x ses ih =>
    rw [List.flatMap_cons, List.flatMap_append, ih, List.flatMap_cons]
    congr 1
    simp only [sealedDecls, List.flatMap_cons, sealedTypeDecl, tagsDecl, dMeths, List.nil_append]
    exact hc x.1 x.2 x.2


theorem applyKey_inj {a b : String} (h : applyKey a = applyKey b) : a = b := by
  have h' : toString a = toString b := by simpa [applyKey] using h
  exact h'

theorem unapplyKey_inj {a b : String} (h : unapplyKey a = unapplyKey b) : a = b := by
  have h' : toString a = toString b := by simpa [unapplyKey] using h
  exact h'

theorem caseMeths_keys (T : String) (cs : Cases) : ∀ L : Cases,
    (L.flatMap (caseMeths T cs)).map (·.1) = (L.map (·.1)).flatMap fun C => [applyKey C, unapplyKey C]
  | [] => rfl
  | c :: L => by simp [caseMeths, caseMeths_keys T cs L]

theorem applyKey_ne (a b : String) : applyKey a ≠ unapplyKey b := by
  intro h
  have := congrArg (fun s => s.toList.reverse.take 6) h
  have e1 : (toString "Apply").toList.reverse = ['y', 'l', 'p', 'p', 'A'] := by decide
  have e2 : (toString "Unapply").toList.reverse = ['y', 'l', 'p', 'p', 'a', 'n', 'U'] := by decide
  have e3 : (toString ".").toList.reverse = ['.'] := by decide
  simp [applyKey, unapplyKey, String.toList_append, e1, e2, e3] at this

/-- **The lowered file's method keys are distinct**, its case names being distinct. -/
theorem meths_nodup {ses : List (String × Cases)} (h : (ses.flatMap fun x => x.2.map (·.1)).Nodup) :
    ((ses.flatMap fun x => x.2.flatMap (caseMeths x.1 x.2)).map (·.1)).Nodup := by
  have hk : ∀ L : List (String × Cases), (L.flatMap fun x => x.2.flatMap (caseMeths x.1 x.2)).map (·.1) =
      (L.flatMap fun x => x.2.map (·.1)).flatMap fun C => [applyKey C, unapplyKey C] := by
    intro L
    induction L with
    | nil => rfl
    | cons x L ih =>
      simp only [List.flatMap_cons, List.map_append, ih, List.flatMap_append, caseMeths_keys]
  rw [hk]
  generalize (ses.flatMap fun x => x.2.map (·.1)) = L at h ⊢
  induction L with
  | nil => simp
  | cons C L ih =>
    simp only [List.nodup_cons] at h
    simp only [List.flatMap_cons, List.cons_append, List.nil_append, List.nodup_cons, List.mem_cons, List.mem_flatMap]
    refine ⟨?_, ?_, ih h.2⟩
    · rintro (he | ⟨D, hD, hD'⟩)
      · exact applyKey_ne C C he
      · simp only [List.not_mem_nil, or_false] at hD'
        rcases hD' with he | he
        · exact h.1 (applyKey_inj he ▸ hD)
        · exact applyKey_ne C D he
    · rintro ⟨D, hD, hD'⟩
      simp only [List.not_mem_nil, or_false] at hD'
      rcases hD' with he | he
      · exact applyKey_ne D C he.symm
      · exact h.1 (unapplyKey_inj he ▸ hD)

theorem progSealeds_table {ds : Spec.Decls} {x : String × Cases} (h : x ∈ progSealeds ds) :
    sealedTable ds x.1 = some x.2 := by
  obtain ⟨y, -, hy⟩ := List.mem_filterMap.mp h
  simp only [Option.map_eq_some_iff] at hy
  obtain ⟨cs, h1, rfl⟩ := hy
  exact h1

theorem progSealeds_mem {ds : Spec.Decls} {T : String} {cs : Cases} (h : sealedTable ds T = some cs) :
    (T, cs) ∈ progSealeds ds := by
  have h' := h
  unfold sealedTable at h'
  obtain ⟨l, hl, -⟩ := Option.bind_eq_some_iff.mp h'
  exact List.mem_filterMap.mpr ⟨(T, l), lookup_mem hl, by simp [h]⟩

theorem addSlots_nodup : ∀ (fl acc : List (String × BKind)), (acc.map (·.1)).Nodup → ((addSlots acc fl).map (·.1)).Nodup
  | [], acc, h => h
  | f :: fl, acc, h => by
    simp only [addSlots, List.foldl_cons]
    apply addSlots_nodup fl
    split
    · exact h
    · rename_i hn
      simp only [List.any_eq_true, beq_iff_eq, not_exists, not_and] at hn
      simp only [List.map_append, List.map_cons, List.map_nil]
      refine List.nodup_append.mpr ⟨h, by simp, ?_⟩
      intro a ha b hb e
      simp at hb
      obtain ⟨x, hx, hxa⟩ := List.mem_map.mp ha
      exact hn x hx (by rw [hxa, e, hb])

theorem slotsOf_nodup (cs : Cases) : ((slotsOf cs).map (·.1)).Nodup := by
  unfold slotsOf
  suffices ∀ (cs : Cases) (acc : List (String × BKind)), (acc.map (·.1)).Nodup →
      ((cs.foldl (fun acc c => addSlots acc c.2.2) acc).map (·.1)).Nodup from this cs [] List.nodup_nil
  intro cs
  induction cs with
  | nil => intro acc h; exact h
  | cons c cs ih => intro acc h; exact ih _ (addSlots_nodup c.2.2 acc h)

theorem slotFields_names (l : List (String × BKind)) : (slotFields l).tys.map (·.1) = l.map (·.1) := by
  induction l with
  | nil => rfl
  | cons a l ih => obtain ⟨x, b⟩ := a; simp [slotFields, Fields.tys, ih]

theorem sealedTys_nodup {cs : Cases} (h : (slotsOf cs).any (·.1 == "_variant") = false) :
    ((sealedTys cs).map (·.1)).Nodup := by
  simp only [sealedTys, List.map_append, slotFields_names]
  refine List.nodup_append.mpr ⟨slotsOf_nodup cs, by simp, ?_⟩
  intro a ha b hb e
  simp at hb
  obtain ⟨x, hx, he⟩ := List.mem_map.mp ha
  simp only [List.any_eq_false, beq_iff_eq] at h
  exact h x hx (by rw [he, e, hb])

/-- What `sealedTable` says of a case: `slotsAgree`'s facts. -/
theorem sealedTable_agree {ds : Spec.Decls} {T : String} {cs : Cases} (h : sealedTable ds T = some cs)
    {c : String × Nat × List (String × BKind)} (hc : c ∈ cs) :
    (c.2.2.map (·.1)).Nodup ∧ ∀ y b, (y, b) ∈ c.2.2 → (slotsOf cs).lookup y = some b := by
  unfold sealedTable at h
  obtain ⟨vs, -, h⟩ := Option.bind_eq_some_iff.mp h
  obtain ⟨cs', -, h⟩ := Option.bind_eq_some_iff.mp h
  split at h
  · rename_i hok
    cases h
    simp only [Bool.and_eq_true, slotsAgree, List.all_eq_true, decide_eq_true_eq, beq_iff_eq] at hok
    exact ⟨(hok.1.2 c hc).1, fun y b hy => (hok.1.2 c hc).2 (y, b) hy⟩
  · cases h

/-- galaspec's case of a name: the one sealed type the program declares with a case of it. -/
theorem variant_of {L : List (String × List Spec.Variant)} (hn : (L.flatMap (fun x => x.2.map (·.name))).Nodup)
    {T C : String} {vs : List Spec.Variant} (hl : L.lookup T = some vs) {v : Spec.Variant}
    (hv : vs.find? (·.name == C) = some v) :
    L.findSome? (fun x => (x.2.find? (·.name == C)).map (x.1, ·)) = some (T, v) := by
  induction L with
  | nil => cases hl
  | cons a L ih =>
    obtain ⟨T', vs'⟩ := a
    simp only [List.flatMap_cons, List.nodup_append] at hn
    simp only [List.lookup] at hl
    rw [List.findSome?_cons]
    by_cases hT : T = T'
    · subst hT
      simp at hl; subst hl
      simp [hv]
    · have : (T == T') = false := by simp [hT]
      rw [this] at hl
      have hnone : vs'.find? (·.name == C) = none := by
        rw [List.find?_eq_none]
        intro w hw hwc
        simp only [beq_iff_eq] at hwc
        have h1 : C ∈ vs'.map (·.name) := List.mem_map.mpr ⟨w, hw, hwc⟩
        have hv' := List.mem_of_find?_eq_some hv
        have hvn := List.find?_some hv
        simp only [beq_iff_eq] at hvn
        have h2 : C ∈ L.flatMap (fun x => x.2.map (·.name)) :=
          List.mem_flatMap.mpr ⟨(T, vs), lookup_mem hl, List.mem_map.mpr ⟨v, hv', hvn⟩⟩
        exact hn.2.2 C h1 C h2 rfl
      simp only [hnone, Option.map_none]
      exact ih hn.2.1 hl

/-- **`FunRel` for lowered programs.** The context GoCore builds from a lowered program
    (`buildCtx`) meets every side condition of `FunRel`, with the program's own
    signatures, structs and sealed types: its package is not the standard library's, no
    function is a temporary's, none shadows a name the lowering uses, each function of the
    lowered kinds is declared with its signature and the body `lowerFun` gives it, each
    struct and sealed type of the tables is declared in `main` as the transformer writes it,
    with each case's type, tag constant and `Apply`, beside the standard library's excerpt,
    and `main`'s file imports it. -/
theorem progOf_funRel0 {K : Nat} {ds : Spec.Decls} {fs0 : List (String × Sig × List Stmt)} (hok : namesOK ds = true)
    (hsok : sealedOK ds = true) {fmt : Bool} (hfs : lowerFuns K ds fmt = some fs0) (ex : List (String × Sig × List Stmt))
    (hex : ∀ y ∈ ex, reservedNames.contains y.1 = false) (hexnd : (declKeys ds ++ ex.map (·.1)).Nodup) :
    FunRel0 K (progSigs ds fmt) ds (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ ex) fmt)) "main" := by
  generalize hfsdef : fs0 ++ ex = fs
  simp only [namesOK, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq, List.any_eq_false,
    List.all_eq_true] at hok
  obtain ⟨⟨⟨⟨hnd, hres⟩, htmp⟩, hst⟩, -⟩ := hok
  simp only [sealedOK, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq, List.any_eq_false,
    List.all_eq_true, Bool.or_eq_true] at hsok
  obtain ⟨⟨⟨⟨⟨⟨⟨hndK, hresS⟩, hstdS⟩, hndC⟩, hndC'⟩, hCfs⟩, hses⟩, -⟩ := hsok
  obtain ⟨hndF, hndS, hdis⟩ := List.nodup_append.mp hnd
  -- the lowered functions' names are the kinds-filtered functions' names
  have hkeys0 : fs0.map (·.1) = kindNames ds :=
    mapM_some_map hfs _ _ fun x y hy => lowerOne_fst hy
  have hkeys : fs.map (·.1) = kindNames ds ++ ex.map (·.1) := by rw [← hfsdef, List.map_append, hkeys0]
  have hnames : ∀ d ∈ fs0, d.1 ∈ kindNames ds := by
    intro d hd
    rw [← hkeys0]; exact List.mem_map_of_mem hd
  have hresF : ∀ d ∈ fs, reservedNames.contains d.1 = false := fun d hd => by
    rw [← hfsdef] at hd
    rcases List.mem_append.mp hd with hd | hd
    · simpa using hres _ (List.mem_append_left _ (hnames d hd))
    · exact hex d hd
  have hinit : ∀ d ∈ fs, d.1 ≠ "init" := fun d hd he => by
    have := hresF d hd; rw [he] at this; exact absurd this (by decide)
  have hdK : declKeys ds ++ ex.map (·.1) =
      (progStructs ds).map (·.1) ++ (progSealeds ds).flatMap sealedKeys ++ fs.map (·.1) := by
    rw [hkeys]; simp [declKeys]
  generalize hsts : progStructs ds = sts at hst hndS hdis hres hdK ⊢
  generalize hses' : progSealeds ds = ses at hdK hresS hstdS hndC' hses ⊢
  obtain ⟨names, hin, hmain, hstd, hfmtN⟩ := buildCtx_progOf sts ses fs fmt
  obtain ⟨hobjs, hmeths, himps, -, -⟩ := buildPkg_main names sts ses fs hinit fmt
  have hmain' := hmain
  rw [Std.HashMap.get?_eq_getElem?] at hmain'
  let E := (mainDecls sts ses fs).flatMap dEntries
  have hEk : E.map (·.1) = declKeys ds ++ ex.map (·.1) := by rw [entries_keys, hdK]
  have hndE : (E.map (·.1)).Nodup := by rw [hEk]; exact hexnd
  have hlook : ∀ x, (buildPkg names (mainPkg sts ses fs fmt)).objs.get? x = (insAll ∅ E)[x]? := by
    intro x; rw [Std.HashMap.get?_eq_getElem?, hobjs]
  have hresK : ∀ e ∈ E, reservedNames.contains e.1 = false := by
    intro e he
    have hm : e.1 ∈ declKeys ds ++ ex.map (·.1) := by rw [← hEk]; exact List.mem_map_of_mem he
    rw [hdK] at hm
    rcases List.mem_append.mp hm with hm | hm
    · rcases List.mem_append.mp hm with hm | hm
      · simpa using hres _ (List.mem_append_right _ hm)
      · simpa using hresS _ hm
    · obtain ⟨d, hd, hde⟩ := List.mem_map.mp hm; rw [← hde]; exact hresF d hd
  have hnone : ∀ x, reservedNames.contains x = true → (buildPkg names (mainPkg sts ses fs fmt)).objs.get? x = none := by
    intro x hx
    rw [hlook, insAll_not_mem fun e he heq => by
      have := hresK e he; rw [heq, hx] at this; cases this]
    simp
  have hnames3 : ∀ x ∈ ["int", "bool", "string"], (buildPkg names (mainPkg sts ses fs fmt)).objs.contains x = false := by
    intro x hx
    have hx' : reservedNames.contains x = true := by
      simp only [List.mem_cons, List.not_mem_nil, or_false] at hx
      rcases hx with rfl | rfl | rfl <;> decide
    have := hnone x hx'
    rw [Std.HashMap.get?_eq_getElem?] at this
    simp [Std.HashMap.contains_eq_isSome_getElem?, this]
  -- every object of `main` is in file 0, which imports `std` when the file uses it
  have hfile0 : ∀ x fi s, (buildPkg names (mainPkg sts ses fs fmt)).objs.get? x = some (.type fi s) → fi = 0 := by
    intro x fi s hx
    rw [hlook] at hx
    rcases insAll_val _ hx with h0 | ⟨e, he, hdo⟩
    · simp at h0
    · rcases entries_file0 he with ⟨s', hs'⟩ | ⟨_, _, _, hs'⟩ | ⟨_, _, _, hs'⟩ <;> rw [hs'] at hdo <;> cases hdo
      rfl
  have himp0 : usesStd sts ses = true → importOf (buildCtx (progOf sts ses fs fmt)) (mainEnv 0) "std" = some stdPath := by
    intro hu
    cases fmt <;> simp [importOf, mainEnv, hmain', himps, hu, hin hu, hfmtN, List.lookup]
  have hmainOK : usesStd sts ses = true → MainOK (buildCtx (progOf sts ses fs fmt)) (buildPkg names (mainPkg sts ses fs fmt)) 0 :=
    fun hu => ⟨hmain, himp0 hu, hnames3⟩
  -- the struct table's structs are the declared ones
  have hsts' : ∀ S fs', (progSigs ds fmt).st S = some fs' → (S, fs') ∈ sts ∧ usesStd sts ses = true := by
    intro S fs' hS
    have hm : (S, fs') ∈ sts := hsts ▸ progStructs_mem hS
    exact ⟨hm, by cases sts with | nil => cases hm | cons _ _ => rfl⟩
  have hses'' : ∀ T cs, sealedTable ds T = some cs → (T, cs) ∈ ses ∧ usesStd sts ses = true := by
    intro T cs hT
    have hm : (T, cs) ∈ ses := hses' ▸ progSealeds_mem hT
    refine ⟨hm, ?_⟩
    simp only [usesStd, Bool.not_eq_true', Bool.and_eq_false_iff]
    right; cases ses with | nil => cases hm | cons _ _ => rfl
  have hentry : ∀ e ∈ E, (buildPkg names (mainPkg sts ses fs fmt)).objs.get? e.1 = some e.2 := by
    intro e he
    rw [hlook]; exact insAll_mem hndE (by simpa using he) ∅
  have hdeclT : ∀ P fsP, structTable ds P = some fsP → isLocalTypeName P = false ∧
      ∃ fi, (buildPkg names (mainPkg sts ses fs fmt)).objs.get? P =
        some (.type fi (.mk P [] false (.structType fsP.specs))) := by
    intro P fsP hP
    obtain ⟨hm, -⟩ := hsts' P fsP hP
    obtain ⟨hloc, -⟩ := hst (P, fsP) hm
    refine ⟨by simpa using hloc, 0, ?_⟩
    have he : (P, Obj.type 0 (.mk P [] false (.structType fsP.specs))) ∈ E :=
      List.mem_flatMap.mpr ⟨typeDecl (P, fsP), by simp [mainDecls, List.mem_map_of_mem hm], by simp [typeDecl, dEntries]⟩
    exact hentry _ he
  have hdeclS : ∀ T cs, sealedTable ds T = some cs → isLocalTypeName T = false ∧
      ∃ fi, (buildPkg names (mainPkg sts ses fs fmt)).objs.get? T =
        some (.type fi (.mk T [] false (.structType (sealedSpecs cs)))) := by
    intro T cs hT
    obtain ⟨hm, -⟩ := hses'' T cs hT
    have hloc := (hses (T, cs) hm).1.1
    refine ⟨by simpa using hloc, 0, ?_⟩
    have he : (T, Obj.type 0 (.mk T [] false (.structType (sealedSpecs cs)))) ∈ E :=
      List.mem_flatMap.mpr ⟨sealedTypeDecl (T, cs), by
        simp only [mainDecls, List.mem_append, List.mem_flatMap]; exact .inl (.inr ⟨(T, cs), hm, by simp [sealedDecls]⟩),
        by simp [sealedTypeDecl, dEntries]⟩
    exact hentry _ he
  have hSOK : ∀ T cs, sealedTable ds T = some cs →
      SealedOK (buildCtx (progOf sts ses fs fmt)) (buildPkg names (mainPkg sts ses fs fmt)) 0 T cs := by
    intro T cs hT
    obtain ⟨-, hu⟩ := hses'' T cs hT
    obtain ⟨hloc, fi, hd⟩ := hdeclS T cs hT
    have hfi := hfile0 _ _ _ hd; subst hfi
    have hu8 := hnone "uint8" (by decide)
    rw [Std.HashMap.get?_eq_getElem?] at hu8
    exact { toMainOK := hmainOK hu, decl := hd, local_ := hloc,
            u8 := by simp [Std.HashMap.contains_eq_isSome_getElem?, hu8] }
  have hKT : ∀ T cs, sealedTable ds T = some cs → KindOK (buildCtx (progOf sts ses fs fmt)) (.sealed_ T cs) := by
    intro T cs hT
    obtain ⟨hm, -⟩ := hses'' T cs hT
    exact ⟨⟨_, 0, hSOK T cs hT⟩, sealedTys_nodup (by simpa using (hses (T, cs) hm).1.2)⟩
  have hOK : ∀ P fsP, structTable ds P = some fsP →
      (∃ pm fi, StructOK (buildCtx (progOf sts ses fs fmt)) pm fi P fsP) ∧ (fsP.tys.map (·.1)).Nodup := by
    intro P fsP hP
    obtain ⟨hm, hne⟩ := hsts' P fsP hP
    obtain ⟨-, hnd'⟩ := hst (P, fsP) hm
    obtain ⟨hloc, fi, hdP⟩ := hdeclT P fsP hP
    have hfi := hfile0 _ _ _ hdP; subst hfi
    refine ⟨⟨buildPkg names (mainPkg sts ses fs fmt), 0,
      { toMainOK := hmainOK hne, decl := hdP, local_ := hloc,
        fields := fields_decl hdeclT hdeclS fsP (structTable_closed hP) }⟩, by simpa using hnd'⟩
  refine ⟨by decide, ?_, ⟨_, hmain, ?_, ?_⟩, ?_, ?_, ?_, ?_, ?_,
    fun f F hF => by
      show progAr ds f = none ∨ progAr ds f = _
      cases hs : sigOf (structTable ds) (sealedTable ds) F <;> simp [progAr, hF, hs]⟩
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
    obtain ⟨y, hy0, hly⟩ := mapM_some_mem hfs hmem
    have hy : y ∈ fs := by rw [← hfsdef]; exact List.mem_append_left _ hy0
    obtain ⟨xks', ρ', hs', hsig', hl, -⟩ := lowerOne_some hly
    rw [show (progSigs ds fmt).st = structTable ds from rfl, show (progSigs ds fmt).se = sealedTable ds from rfl,
      show (f, F).snd = F from rfl, hs] at hs'
    cases hs'
    have hy1 : y.1 = f := lowerOne_fst hly
    refine ⟨F, xks, ρ, y.2.2, 0, hF, hs, rfl, hl, ?_⟩
    have he : (y.1, Obj.func 0 [] y.2.1 (some y.2.2)) ∈ E :=
      List.mem_flatMap.mpr ⟨funDecl y, by simp [mainDecls, List.mem_map_of_mem hy], by simp [funDecl, dEntries]⟩
    rw [← hy1, hentry _ he, hsig']
  · -- the structs
    intro S fs' hS
    obtain ⟨hm, hne⟩ := hsts' S fs' hS
    have hS' : structTable ds S = some fs' := hS
    refine ⟨rfl, kindOK_table hOK hKT (.struct_ S fs') (fun P fsP he => by cases he; exact hS') (fun _ _ he => by cases he),
      hS', ?_, _, stdOK_buildPkg _ names ses (hstd hne)⟩
    · cases hl : ds.funcs.lookup S with
      | none => rfl
      | some F =>
        exact absurd rfl (hdis S (List.mem_map_of_mem (lookup_mem hl) :) S
          (by simpa using List.mem_map_of_mem (f := (·.1)) hm))
  · -- the sealed types
    intro T cs hT
    obtain ⟨-, hu⟩ := hses'' T cs hT
    exact ⟨rfl, hKT T cs hT, hT, _, stdOK_buildPkg _ names ses (hstd hu)⟩
  · -- the cases
    intro C T cs hce
    have hce' : (progSealeds ds).find? (fun x => (x.2.lookup C).isSome) = some (T, cs) := hce
    rw [hses'] at hce'
    have hm : (T, cs) ∈ ses := List.mem_of_find?_eq_some hce'
    have hsome : (cs.lookup C).isSome = true := by simpa using List.find?_some hce'
    have hT : sealedTable ds T = some cs := progSealeds_table (x := (T, cs)) (hses' ▸ hm)
    obtain ⟨⟨tag, fl⟩, hlk⟩ := Option.isSome_iff_exists.mp hsome
    have hc : (C, tag, fl) ∈ cs := lookup_mem hlk
    obtain ⟨-, hu⟩ := hses'' T cs hT
    have hsx := hses (T, cs) hm
    have hsc := hsx.2 (C, tag, fl) hc
    -- galaspec's case
    have hT' := hT
    unfold sealedTable at hT'
    obtain ⟨vs, hvs, hT'⟩ := Option.bind_eq_some_iff.mp hT'
    obtain ⟨cs', hcs', hT'⟩ := Option.bind_eq_some_iff.mp hT'
    have hcs : cs' = cs := by
      split at hT'
      · exact Option.some.inj hT'
      · cases hT'
    subst hcs
    obtain ⟨v, hv, hvf⟩ := casesOf_mem vs 1 cs' hcs' C tag fl hlk
    have hvn : v.name = C := by simpa using List.find?_some hv
    have hvar : ds.variant? C = some (T, v) := variant_of hndC hvs hv
    have hCmem : C ∈ ds.sealeds.flatMap (fun x => x.2.map (·.name)) :=
      List.mem_flatMap.mpr ⟨(T, vs), lookup_mem hvs, List.mem_map.mpr ⟨v, List.mem_of_find?_eq_some hv, hvn⟩⟩
    have hCf := hCfs C hCmem
    simp only [Option.isNone_iff_eq_none] at hCf
    have hdm : ∀ d ∈ sealedDecls (T, cs'), d ∈ mainDecls sts ses fs := fun d hd => by
      simp only [mainDecls, List.mem_append, List.mem_flatMap]; exact .inl (.inr ⟨(T, cs'), hm, hd⟩)
    have hCdecl : caseTypeDecl C ∈ mainDecls sts ses fs :=
      hdm _ (by simp only [sealedDecls, List.mem_cons, List.mem_flatMap]; exact .inr (.inr ⟨(C, tag, fl), hc, by simp [caseDecls]⟩))
    have hEC : (C, Obj.type 0 (.mk C [] false (.structType []))) ∈ E :=
      List.mem_flatMap.mpr ⟨_, hCdecl, by simp [caseTypeDecl, dEntries]⟩
    obtain ⟨j, hj⟩ := constEntries_mem T cs' 0 (C, tag, fl) hc
    have hEK : (tagName T C, Obj.const 0 (some (.ident "uint8")) (some (.intLit tag)) j) ∈ E :=
      List.mem_flatMap.mpr ⟨tagsDecl (T, cs'), hdm _ (by simp [sealedDecls]), hj⟩
    obtain ⟨hpn, hag⟩ := sealedTable_agree hT hc
    refine ⟨hT, _, tag, fl, v, hmain, ?_, hCf.1, hCf.2, hvar, hvn, hvf⟩
    have hmeth : methodOf (buildCtx (progOf sts ses fs fmt)) "main" C "Apply" = some (applyMethod 0 T C cs' fl) := by
      unfold methodOf
      rw [hmain]
      simp only [Option.bind_some]
      rw [Std.HashMap.get?_eq_getElem?, hmeths, meths_eq]
      exact insAll_mem (meths_nodup hndC') (List.mem_flatMap.mpr ⟨(T, cs'), hm, List.mem_flatMap.mpr ⟨(C, tag, fl), hc,
        by simp [caseMeths, applyKey]⟩⟩) ∅
    obtain ⟨⟨⟨hlocC, h256⟩, htn⟩, hpar⟩ := hsc
    have hCOK : StructOK (buildCtx (progOf sts ses fs fmt)) (buildPkg names (mainPkg sts ses fs fmt)) 0 C .nil :=
      ⟨hmainOK hu, hentry _ hEC, hlocC, trivial⟩
    have htn' : tagName T C ≠ "_" := by simpa using htn
    refine ⟨hlk, ⟨0, hCOK⟩, ⟨0, hmainOK hu, hmeth⟩, ⟨0, j, hentry _ hEK⟩, h256, htn', hpn, ?_, hag⟩
    intro y hy
    obtain ⟨f, hf, rfl⟩ := List.mem_map.mp hy
    have := hpar f hf
    simp only [Bool.or_eq_false_iff, beq_eq_false_iff_ne] at this
    exact ⟨this.1.1.1, this.1.1.2, this.1.2, this.2⟩
  · -- each file of `main` declaring a function imports the standard library
    intro S fs' hS p' f fi tps sig b hp hf
    obtain ⟨-, hne⟩ := hsts' S fs' hS
    rw [hmain] at hp
    cases hp
    rw [hlook] at hf
    rcases insAll_val _ hf with h0 | ⟨e, he, hdo⟩
    · simp at h0
    · have hfi : fi = 0 := by
        rcases entries_file0 he with ⟨s', hs'⟩ | ⟨_, _, _, hs'⟩ | ⟨_, _, _, hs'⟩ <;> rw [hs'] at hdo <;> cases hdo
        rfl
      subst hfi
      cases fmt <;> simp [importOf, calleeEnv, hmain', himps, hne, hin hne, hfmtN, List.lookup]
  · -- with `fmt` allowed: no package is `fmt`, and `main`'s file imports it
    intro hfmt
    change fmt = true at hfmt
    subst hfmt
    refine ⟨?_, ?_⟩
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
    · intro p' f fi tps sig b hp hf
      rw [hmain] at hp
      cases hp
      rw [hlook] at hf
      rcases insAll_val _ hf with h0 | ⟨e, he, hdo⟩
      · simp at h0
      · have hfi : fi = 0 := by
          rcases entries_file0 he with ⟨s', hs'⟩ | ⟨_, _, _, hs'⟩ | ⟨_, _, _, hs'⟩ <;> rw [hs'] at hdo <;> cases hdo
          rfl
        subst hfi
        simp [importOf, calleeEnv, hmain', himps, hfmtN, List.lookup]

theorem declKeys_nodup {ds : Spec.Decls} (hsok : sealedOK ds = true) : (declKeys ds).Nodup := by
  simp only [sealedOK, Bool.and_eq_true, decide_eq_true_eq] at hsok
  exact hsok.1.1.1.1.1.1.1

theorem lowerProg_funRel0 {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    FunRel0 K (progSigs ds (progFmt p)) ds (buildCtx p) "main" := by
  obtain ⟨fs, u, hok, hsok, hfs, -, -, rfl⟩ := lowerProg_some h
  have := progOf_funRel0 hok hsok hfs [] (by simp) (by simpa using declKeys_nodup hsok)
  rw [progFmt_progOf]
  simpa using this

theorem tagName_ne_v (T C : String) : tagName T C ≠ "v" := by
  intro h
  have := congrArg String.toList h
  simp [tagName, String.toList_append] at this

theorem nodup_map_inj {α β : Type} {f : α → β} : ∀ {l : List α}, (l.map f).Nodup → ∀ {a b : α}, a ∈ l → b ∈ l →
    f a = f b → a = b
  | [], _, _, _, ha, _, _ => by cases ha
  | x :: l, hn, a, b, ha, hb, he => by
    simp only [List.map_cons, List.nodup_cons] at hn
    rcases List.mem_cons.mp ha with h1 | h1 <;> rcases List.mem_cons.mp hb with h2 | h2
    · rw [h1, h2]
    · subst h1; exact absurd (List.mem_map.mpr ⟨b, h2, he.symm⟩) hn.1
    · subst h2; exact absurd (List.mem_map.mpr ⟨a, h1, he⟩) hn.1
    · exact nodup_map_inj hn.2 h1 h2 he

theorem lookup_isSome_mem {β : Type} {l : List (String × β)} {C : String} (h : (l.lookup C).isSome = true) :
    C ∈ l.map (·.1) := by
  obtain ⟨b, hb⟩ := Option.isSome_iff_exists.mp h
  exact List.mem_map.mpr ⟨_, lookup_mem hb, rfl⟩

/-- The sealed type a case name is of: the one holding it, case names being distinct. -/
theorem find_case : ∀ {L : List (String × Cases)}, (L.flatMap fun x => x.2.map (·.1)).Nodup →
    ∀ {T : String} {cs : Cases} {C : String}, (T, cs) ∈ L → (cs.lookup C).isSome = true →
      L.find? (fun x => (x.2.lookup C).isSome) = some (T, cs)
  | [], _, _, _, _, hm, _ => by cases hm
  | x :: L, hn, T, cs, C, hm, hc => by
    rw [List.flatMap_cons] at hn
    obtain ⟨hnx, hnL, hdis⟩ := List.nodup_append.mp hn
    rcases List.mem_cons.mp hm with rfl | hm
    · simp [hc]
    · have hx : (x.2.lookup C).isSome = false := by
        cases hxs : (x.2.lookup C).isSome
        · rfl
        · exact absurd rfl (hdis C (lookup_isSome_mem hxs) C
            (List.mem_flatMap.mpr ⟨(T, cs), hm, lookup_isSome_mem hc⟩))
      simp only [List.find?_cons, hx]
      exact find_case hnL hm hc

/-- **A lowered program meets `unapply_correct`'s hypotheses** for each case of each
    sealed type of its table: the standard library holds `Option` and `Tuple`
    (`StdOptOK`), `main` declares the type (`SealedOK`) and the case with its `Unapply`
    as the transformer writes them, and no other case has its tag (`UnapplyOK`). -/
theorem progOf_unapply {K : Nat} {ds : Spec.Decls} {fs0 : List (String × Sig × List Stmt)} (hok : namesOK ds = true)
    (hsok : sealedOK ds = true) {fmt : Bool} (hfs : lowerFuns K ds fmt = some fs0) (ex : List (String × Sig × List Stmt))
    (hex : ∀ y ∈ ex, reservedNames.contains y.1 = false) (hexnd : (declKeys ds ++ ex.map (·.1)).Nodup) {T : String} {cs : Cases} (hT : sealedTable ds T = some cs) {C : String} {tag : Nat} {fl : List (String × BKind)}
    (hlk : cs.lookup C = some (tag, fl)) :
    ∃ pstd pm fi, StdOptOK (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ ex) fmt)) pstd ∧
      SealedOK (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ ex) fmt)) pm fi T cs ∧
      ((sealedTys cs).map (·.1)).Nodup ∧
      UnapplyOK (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ ex) fmt)) pm T C cs tag fl := by
  have hFR := progOf_funRel0 hok hsok hfs ex hex hexnd
  obtain ⟨-, ⟨⟨pm0, fi, hSOK⟩, hndT⟩, -, -⟩ := hFR.sealeds T cs hT
  generalize hfsdef : fs0 ++ ex = fs at hFR hSOK ⊢
  simp only [namesOK, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq, List.any_eq_false,
    List.all_eq_true] at hok
  obtain ⟨⟨⟨⟨-, hres⟩, -⟩, -⟩, -⟩ := hok
  simp only [sealedOK, Bool.and_eq_true, Bool.not_eq_true', decide_eq_true_eq, List.any_eq_false,
    List.all_eq_true, Bool.or_eq_true] at hsok
  obtain ⟨⟨⟨⟨⟨⟨⟨-, -⟩, -⟩, -⟩, hndC'⟩, -⟩, -⟩, -⟩ := hsok
  have hm : (T, cs) ∈ progSealeds ds := progSealeds_mem hT
  have hc : (C, tag, fl) ∈ cs := lookup_mem hlk
  have hne : progSealeds ds ≠ [] := by intro he; rw [he] at hm; cases hm
  have hu : usesStd (progStructs ds) (progSealeds ds) = true := by
    simp only [usesStd, Bool.not_eq_true', Bool.and_eq_false_iff]
    right; cases hs : progSealeds ds with
    | nil => exact absurd hs hne
    | cons _ _ => rfl
  -- the case, from `FunRel.cases`
  have hce : (progSigs ds fmt).ce C = some (T, cs) := find_case hndC' hm (by simp [hlk])
  obtain ⟨-, pm, tag', fl', v, hpmain, hcase, -⟩ := hFR.cases C T cs hce
  have hlk' := hcase.look
  rw [hlk] at hlk'
  cases hlk'
  -- `main`'s package, its methods
  have hkeys : fs0.map (·.1) = kindNames ds :=
    mapM_some_map hfs _ _ fun x y hy => lowerOne_fst hy
  have hinit : ∀ d ∈ fs, d.1 ≠ "init" := by
    intro d hd he
    rw [← hfsdef] at hd
    rcases List.mem_append.mp hd with hd | hd
    · have hm' : d.1 ∈ kindNames ds := by rw [← hkeys]; exact List.mem_map_of_mem hd
      have := hres _ (List.mem_append_left _ hm')
      rw [he] at this; exact absurd (by decide) this
    · have := hex d hd; rw [he] at this; exact absurd this (by decide)
  obtain ⟨names, hin, hmain, hstd, -⟩ := buildCtx_progOf (progStructs ds) (progSealeds ds) fs fmt
  obtain ⟨-, hmeths, -, -, -⟩ := buildPkg_main names (progStructs ds) (progSealeds ds) fs hinit fmt
  have hpm : pm = buildPkg names (mainPkg (progStructs ds) (progSealeds ds) fs fmt) := by
    rw [hmain] at hpmain; exact (Option.some.inj hpmain).symm
  subst hpm
  have hpm0 : pm0 = buildPkg names (mainPkg (progStructs ds) (progSealeds ds) fs fmt) := by
    have := hSOK.pkg; rw [hmain] at this; exact (Option.some.inj this).symm
  subst hpm0
  have hstdS : stdOf (progSealeds ds) = stdExcerptS := by
    unfold stdOf; cases hs : progSealeds ds with
    | nil => exact absurd hs hne
    | cons _ _ => rfl
  have hstd' := hstd hu
  rw [hstdS] at hstd'
  have hmeth : methodOf (buildCtx (progOf (progStructs ds) (progSealeds ds) fs fmt)) "main" C "Unapply" =
      some (unapplyMethod 0 T C fl) := by
    unfold methodOf
    rw [hmain]
    simp only [Option.bind_some]
    rw [Std.HashMap.get?_eq_getElem?, hmeths, meths_eq]
    exact insAll_mem (meths_nodup hndC') (List.mem_flatMap.mpr ⟨(T, cs), hm, List.mem_flatMap.mpr ⟨(C, tag, fl), hc,
      by simp [caseMeths, unapplyKey]⟩⟩) ∅
  -- at most two fields, and no two cases of one tag (`sealedTable`)
  have hcok : (∀ c ∈ cs, c.2.2.length ≤ 2) ∧ (cs.map (·.2.1)).Nodup := by
    have hT' := hT
    unfold sealedTable at hT'
    obtain ⟨vs, -, hT'⟩ := Option.bind_eq_some_iff.mp hT'
    obtain ⟨cs', -, hT'⟩ := Option.bind_eq_some_iff.mp hT'
    split at hT'
    · rename_i hok
      cases hT'
      simp only [Bool.and_eq_true, arityOK, tagsOK, List.all_eq_true, decide_eq_true_eq] at hok
      exact hok.2
    · cases hT'
  have hshape : fl = [] ∨ PayloadOK fl := by
    have hl := hcok.1 _ hc
    simp only at hl
    rcases fl with _ | ⟨a, _ | ⟨b, _ | ⟨c, l⟩⟩⟩
    · exact .inl rfl
    · exact .inr (.inl rfl)
    · exact .inr (.inr rfl)
    · simp at hl
  -- the tag picks the case
  have huniq : ∀ C' t' fl', cs.lookup C' = some (t', fl') → t' = tag → C' = C := by
    intro C' t' fl' hl' ht'
    have := nodup_map_inj hcok.2 (lookup_mem hl') hc (by simp [ht'])
    simp only [Prod.mk.injEq] at this
    exact this.1
  -- `main`'s file is `0`: `Apply` is declared there
  obtain ⟨fiA, hmA, hmeA⟩ := hcase.method
  have hmethA : methodOf (buildCtx (progOf (progStructs ds) (progSealeds ds) fs fmt)) "main" C "Apply" =
      some (applyMethod 0 T C cs fl) := by
    unfold methodOf
    rw [hmain]
    simp only [Option.bind_some]
    rw [Std.HashMap.get?_eq_getElem?, hmeths, meths_eq]
    exact insAll_mem (meths_nodup hndC') (List.mem_flatMap.mpr ⟨(T, cs), hm, List.mem_flatMap.mpr ⟨(C, tag, fl), hc,
      by simp [caseMeths, applyKey]⟩⟩) ∅
  rw [hmethA] at hmeA
  have hfiA : fiA = 0 := (congrArg Method.file (Option.some.inj hmeA)).symm
  subst hfiA
  refine ⟨_, _, fi, stdOptOK_buildPkg _ names hstd', hSOK, hndT, ?_⟩
  exact { ty := hcase.ty, method := ⟨0, hmA, hmeth⟩, shape := hshape,
          const := hcase.const, tag256 := hcase.tag256, tagNm := hcase.tagNm, tagV := tagName_ne_v T C,
          look := hlk, uniq := huniq, pnodup := hcase.pnodup, agree := hcase.agree }

/-- **The context GoCore builds for a lowered program meets `FunRel`**: `FunRel0`
    (`lowerProg_funRel0`), and each case's `Unapply` (`lowerProg_unapply`). -/
theorem lowerProg_unapply {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) {T : String}
    {cs : Cases} (hT : sealedTable ds T = some cs) {C : String} {tag : Nat} {fl : List (String × BKind)}
    (hlk : cs.lookup C = some (tag, fl)) :
    ∃ pstd pm fi, StdOptOK (buildCtx p) pstd ∧ SealedOK (buildCtx p) pm fi T cs ∧
      ((sealedTys cs).map (·.1)).Nodup ∧ UnapplyOK (buildCtx p) pm T C cs tag fl := by
  obtain ⟨fs, u, hok, hsok, hfs, -, -, rfl⟩ := lowerProg_some h
  have := progOf_unapply hok hsok hfs [] (by simp) (by simpa using declKeys_nodup hsok) hT hlk
  rw [List.append_nil] at this
  exact this

theorem progOf_funRel {K : Nat} {ds : Spec.Decls} {fs0 : List (String × Sig × List Stmt)} (hok : namesOK ds = true)
    (hsok : sealedOK ds = true) {fmt : Bool} (hfs : lowerFuns K ds fmt = some fs0) (ex : List (String × Sig × List Stmt))
    (hex : ∀ y ∈ ex, reservedNames.contains y.1 = false) (hexnd : (declKeys ds ++ ex.map (·.1)).Nodup) :
    FunRel K (progSigs ds fmt) ds (buildCtx (progOf (progStructs ds) (progSealeds ds) (fs0 ++ ex) fmt)) "main" :=
  { progOf_funRel0 hok hsok hfs ex hex hexnd with
    unapply := fun _ _ _ _ _ hT hlk => progOf_unapply hok hsok hfs ex hex hexnd hT hlk }

/-- **`FunRel` for a lowered program**, its code allowed to call `fmt` exactly where the
    file imports it (`progFmt`; `false` for a program whose bodies call no `fmt`). -/
theorem lowerProg_funRel {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    FunRel K (progSigs ds (progFmt p)) ds (buildCtx p) "main" := by
  obtain ⟨fs, u, hok, hsok, hfs, -, -, rfl⟩ := lowerProg_some h
  have := progOf_funRel hok hsok hfs [] (by simp) (by simpa using declKeys_nodup hsok)
  rw [progFmt_progOf]
  simpa using this

/-- `lowerProg_funRel` for a program whose bodies call no `fmt`. -/
theorem lowerProg_funRelF {K : Nat} {ds : Spec.Decls} {sts : List (String × Fields)} {ses : List (String × Cases)}
    {fs : List (String × Sig × List Stmt)} (h : lowerProg K ds = some (progOf sts ses fs)) :
    FunRel K (progSigs ds) ds (buildCtx (progOf sts ses fs)) "main" := by
  have := lowerProg_funRel h
  rwa [progFmt_progOf] at this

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

/-- A body `bodyFits` checks: `Body3`, and fitting gc's scope. -/
def BodyOK (p : Program) (pkg : String) (fi : Nat) (recv : Option Field) (sig : Sig) (body : List Stmt) : Prop :=
  Body3 body ∧ FitsSs (gcScope p pkg fi recv [] sig body) body

theorem bodyFits_sound {p : Program} {pkg : String} {fi : Nat} {recv : Option Field} {sig : Sig} {body : List Stmt}
    (h : bodyFits p pkg fi recv sig body = true) : BodyOK p pkg fi recv sig body := by
  simp only [bodyFits, Bool.and_eq_true] at h
  exact ⟨h.1, fitsSs_sound _ _ h.2⟩

/-- A method declaration whose body is `BodyOK` where it is declared: gc's model leaves it. -/
theorem hDecl_method (prog : Program) (pkg : String) (fi : Nat) (name : String) (recv : Field) (sig : Sig)
    (body : List Stmt) (hb : BodyOK prog pkg fi (some recv) sig body) (h : Hoist.HState) :
    ((Hoist.hDecl (buildCtx prog) (Hoist.structFields (buildCtx prog)) (Hoist.allMethods (buildCtx prog)) pkg fi
      (.func name (some recv) [] sig (some body))).run h).1 = .func name (some recv) [] sig (some body) := by
  simp only [Hoist.hDecl, StateT.run_bind, StateT.run_pure]
  erw [hSs_noTrig _ _ (noTrigSs_of _ _ hb.1 hb.2) h]
  rfl

/-- A lowered program whose bodies are `Body3` and fit gc's scope: gc's model of the order
    of evaluation (`Order.gc`) leaves it as written, every body in its place (each case's
    `Apply` and `Unapply` too), and so the standard library's excerpt, the type and the
    constant declarations. -/
theorem gc_progOf (sts : List (String × Fields)) (ses : List (String × Cases)) (fs : List (String × Sig × List Stmt))
    (fmt : Bool) (hb : ∀ d ∈ fs, Body3 d.2.2)
    (hf : ∀ d ∈ fs, FitsSs (gcScope (progOf sts ses fs fmt) "main" 0 none [] d.2.1 d.2.2) d.2.2)
    (ha : ∀ x ∈ ses, ∀ c ∈ x.2, BodyOK (progOf sts ses fs fmt) "main" 0 (some (.mk ["_"] (.ident c.1)))
      (applyMethod 0 x.1 c.1 x.2 c.2.2).sig (applyBody x.1 c.1 c.2.2))
    (hu : ∀ x ∈ ses, ∀ c ∈ x.2, BodyOK (progOf sts ses fs fmt) "main" 0 (some (.mk ["_"] (.ident c.1)))
      (unapplySig x.1 c.2.2) (unapplyBody x.1 c.1 c.2.2))
    (hstd : ses ≠ [] → BodyOK (progOf sts ses fs fmt) stdPath 1 (optRecv "Some") someApplySig someApplyBody ∧
      BodyOK (progOf sts ses fs fmt) stdPath 1 (optRecv "None") noneApplySig noneApplyBody ∧
      BodyOK (progOf sts ses fs fmt) stdPath 1 (optSelf "s") boolSig isSomeBody ∧
      BodyOK (progOf sts ses fs fmt) stdPath 1 (optSelf "o") boolSig isDefinedBody) :
    Order.gc (progOf sts ses fs fmt) = progOf sts ses fs fmt := by
  refine gcOrder_id _ fun pk hpk x hx hs => mapM_run_id _ _ (fun d hd h => ?_) hs
  simp only [progOf, List.mem_cons] at hpk
  rcases hpk with rfl | hpk
  · simp only [mainPkg, List.zipIdx_cons, List.zipIdx_nil, List.mem_cons, List.not_mem_nil, or_false] at hx
    subst hx
    rcases mem_mainDecls hd with ⟨t, rfl⟩ | ⟨x, rfl⟩ | ⟨x, rfl⟩ | ⟨C, rfl⟩ | ⟨x, hx, c, hc, rfl⟩ | ⟨x, hx, c, hc, rfl⟩ |
      ⟨y, hy, rfl⟩
    · rfl
    · rfl
    · rfl
    · rfl
    · exact hDecl_method _ _ 0 "Apply" _ _ _ (ha x hx c hc) h
    · exact hDecl_method _ _ 0 "Unapply" _ _ _ (hu x hx c hc) h
    · simp only [funDecl, Hoist.hDecl, StateT.run_bind, StateT.run_pure]
      rw [show (mainPkg sts ses fs fmt).path = "main" from rfl]
      erw [hSs_noTrig _ y.2.2 (noTrigSs_of _ y.2.2 (hb y hy) (hf y hy)) h]
      rfl
  · cases hs' : usesStd sts ses
    · simp [hs'] at hpk
    · simp only [hs', ite_true, List.mem_singleton] at hpk
      subst hpk
      rw [show (stdOf ses).path = stdPath by unfold stdOf; split <;> rfl]
      have himm : ∀ d ∈ stdImmFile.decls, ((Hoist.hDecl (buildCtx (progOf sts ses fs fmt))
          (Hoist.structFields (buildCtx (progOf sts ses fs fmt))) (Hoist.allMethods (buildCtx (progOf sts ses fs fmt)))
          stdPath 0 d).run h).1 = d := by
        intro d hd
        simp only [stdImmFile, List.mem_cons, List.not_mem_nil, or_false] at hd
        rcases hd with rfl | rfl | rfl
        · rfl
        · simp only [stdGetDecl, Hoist.hDecl, StateT.run_bind, StateT.run_pure]
          rw [hSs_getBody]
          rfl
        · simp only [stdNewImmutableDecl, Hoist.hDecl, StateT.run_bind, StateT.run_pure]
          rw [hSs_newImmBody]
          rfl
      unfold stdOf at hx
      split at hx
      · simp only [stdExcerpt, List.zipIdx_cons, List.zipIdx_nil, List.mem_cons, List.not_mem_nil, or_false] at hx
        subst hx
        exact himm d hd
      · rename_i hse
        obtain ⟨hS, hN, hI, hD⟩ := hstd (by intro he; simp [he] at hse)
        simp only [stdExcerptS, stdExcerpt, stdOptFiles, List.zipIdx_cons, List.zipIdx_nil, List.mem_cons,
          List.not_mem_nil, or_false] at hx
        rcases hx with rfl | rfl | rfl
        · exact himm d hd
        · simp only [stdOptionDecls, List.mem_cons, List.not_mem_nil, or_false] at hd
          rcases hd with rfl | rfl | rfl | rfl | rfl | rfl | rfl | rfl
          · rfl
          · rfl
          · rfl
          · exact hDecl_method _ _ 1 "Apply" _ _ _ hS h
          · rfl
          · exact hDecl_method _ _ 1 "Apply" _ _ _ hN h
          · exact hDecl_method _ _ 1 "isSome" _ _ _ hI h
          · exact hDecl_method _ _ 1 "IsDefined" _ _ _ hD h
        · simp only [List.mem_cons, List.not_mem_nil, or_false] at hd
          subst hd
          rfl

/-- **gc's model leaves every lowered program as written.** The program `lowerProg` gives
    has `Body3` bodies (checked by `lowerOne`, and for each `Apply` and `Unapply` and `std`'s
    `Some.Apply` and `None.Apply` by `fitsAll`) that fit gc's
    scope (checked by `fitsAll`, sound by `fitsSs_sound`), so `Order.gc` returns it
    unchanged (`gc_runs3`'s argument, for the whole program). -/
theorem lowerProg_gc {K : Nat} {ds : Spec.Decls} {p : Program} (h : lowerProg K ds = some p) :
    Order.gc p = p := by
  obtain ⟨fs, u, -, -, hfs, -, hfit, rfl⟩ := lowerProg_some h
  simp only [fitsAll, Bool.and_eq_true, List.all_eq_true, Bool.or_eq_true, List.isEmpty_iff] at hfit
  obtain ⟨⟨hf1, hf2⟩, hf3⟩ := hfit
  refine gc_progOf _ _ fs u (fun d hd => ?_) (fun d hd => fitsSs_sound _ _ (hf1 d hd))
    (fun x hx c hc => bodyFits_sound (hf2 x hx c hc).1) (fun x hx c hc => bodyFits_sound (hf2 x hx c hc).2)
    (fun hne => by
      rcases hf3 with he | ⟨⟨⟨hS, hN⟩, hI⟩, hD⟩
      · exact absurd he hne
      · exact ⟨bodyFits_sound hS, bodyFits_sound hN, bodyFits_sound hI, bodyFits_sound hD⟩)
  unfold lowerFuns at hfs
  obtain ⟨x, hx, hxy⟩ := mapM_some_mem' hfs hd
  obtain ⟨_, _, -, -, -, hb⟩ := lowerOne_some hxy
  exact hb

end Gala.M5
