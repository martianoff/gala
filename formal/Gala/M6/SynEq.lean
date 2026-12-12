/-
  # M6: a decision procedure for equality of GoCore programs, proved sound

  GoCore's syntax is a mutual inductive nested through `List` and `Option`, for which Lean
  derives `BEq` but not `DecidableEq`, and the derived `BEq` comes with no lemma that `true`
  means equal. The validator (`Gala.M6.Validate`) needs exactly that, so this module gives
  its own structural comparison, `progEq`, and proves it sound: `progEq q q' = true` gives
  `q = q'` (`progEq_sound`). Leaves are compared with `decide` on `String`, `Int`, `Nat`,
  `Bool` and lists or options of them (GoCore holds no `Float`: a float literal is an exact
  `num / den`). Completeness is not proved: a `false` could in principle be wrong, which
  costs a spurious rejection, never a wrong validation; the CI lane fails when the derived
  `==` says equal where `progEq` does not (`progEq_refl_*` pin it on the instances).
-/
import Gala.GoCore.Syntax

namespace Gala.GoCore.Full

mutual
def eqE : Expr → Expr → Bool
  | .ident a, .ident b => decide (a = b)
  | .intLit a, .intLit b => decide (a = b)
  | .strLit a, .strLit b => decide (a = b)
  | .charLit a, .charLit b => decide (a = b)
  | .floatLit a b, .floatLit c d => decide (a = c) && decide (b = d)
  | .composite t es, .composite t' es' => eqOE t t' && eqEs es es'
  | .keyValue a b, .keyValue c d => eqE a c && eqE b d
  | .funcLit s b, .funcLit s' b' => eqSig s s' && eqSs b b'
  | .paren x, .paren y => eqE x y
  | .selector x s, .selector y t => eqE x y && decide (s = t)
  | .index x is, .index y js => eqE x y && eqEs is js
  | .sliceExpr x a b c, .sliceExpr y a' b' c' => eqE x y && eqOE a a' && eqOE b b' && eqOE c c'
  | .typeAssert x t, .typeAssert y u => eqE x y && eqE t u
  | .call f as e, .call g bs e' => eqE f g && eqEs as bs && decide (e = e')
  | .star x, .star y => eqE x y
  | .unary o x, .unary p y => decide (o = p) && eqE x y
  | .binary o x y, .binary p u v => decide (o = p) && eqE x u && eqE y v
  | .structType fs, .structType gs => eqFs fs gs
  | .interfaceType fs, .interfaceType gs => eqFs fs gs
  | .funcType s, .funcType t => eqSig s t
  | .arrayType l e, .arrayType m f => eqOE l m && eqE e f
  | .mapType k v, .mapType k' v' => eqE k k' && eqE v v'
  | .ellipsis, .ellipsis => true
  | .unsupported a, .unsupported b => decide (a = b)
  | _, _ => false
def eqOE : Option Expr → Option Expr → Bool
  | none, none => true
  | some a, some b => eqE a b
  | _, _ => false
def eqEs : List Expr → List Expr → Bool
  | [], [] => true
  | a :: as, b :: bs => eqE a b && eqEs as bs
  | _, _ => false
def eqF : Field → Field → Bool
  | .mk ns t, .mk ms u => decide (ns = ms) && eqE t u
def eqOF : Option Field → Option Field → Bool
  | none, none => true
  | some a, some b => eqF a b
  | _, _ => false
def eqFs : List Field → List Field → Bool
  | [], [] => true
  | a :: as, b :: bs => eqF a b && eqFs as bs
  | _, _ => false
def eqSig : Sig → Sig → Bool
  | .mk ps rs v, .mk qs ss w => eqFs ps qs && eqFs rs ss && decide (v = w)
def eqS : Stmt → Stmt → Bool
  | .block a, .block b => eqSs a b
  | .decl d, .decl e => eqD d e
  | .expr x, .expr y => eqE x y
  | .incDec o x, .incDec p y => decide (o = p) && eqE x y
  | .assign t l r, .assign u l' r' => decide (t = u) && eqEs l l' && eqEs r r'
  | .ret a, .ret b => eqEs a b
  | .branch a, .branch b => decide (a = b)
  | .if_ i c b e, .if_ i' c' b' e' => eqOS i i' && eqE c c' && eqSs b b' && eqOS e e'
  | .switch i t cs, .switch i' t' cs' => eqOS i i' && eqOE t t' && eqCs cs cs'
  | .typeSwitch i b x cs, .typeSwitch i' b' x' cs' => eqOS i i' && decide (b = b') && eqE x x' && eqCs cs cs'
  | .for_ i c p b, .for_ i' c' p' b' => eqOS i i' && eqOE c c' && eqOS p p' && eqSs b b'
  | .range k v t x b, .range k' v' t' x' b' =>
    eqOE k k' && eqOE v v' && decide (t = t') && eqE x x' && eqSs b b'
  | .defer_ x, .defer_ y => eqE x y
  | .localType a, .localType b => eqLT a b
  | .empty, .empty => true
  | .unsupported a, .unsupported b => decide (a = b)
  | _, _ => false
def eqOS : Option Stmt → Option Stmt → Bool
  | none, none => true
  | some a, some b => eqS a b
  | _, _ => false
def eqSs : List Stmt → List Stmt → Bool
  | [], [] => true
  | a :: as, b :: bs => eqS a b && eqSs as bs
  | _, _ => false
def eqOSs : Option (List Stmt) → Option (List Stmt) → Bool
  | none, none => true
  | some a, some b => eqSs a b
  | _, _ => false
def eqC : Clause → Clause → Bool
  | .mk l d b, .mk l' d' b' => eqEs l l' && decide (d = d') && eqSs b b'
def eqCs : List Clause → List Clause → Bool
  | [], [] => true
  | a :: as, b :: bs => eqC a b && eqCs as bs
  | _, _ => false
def eqD : Decl → Decl → Bool
  | .func n r tp s b, .func n' r' tp' s' b' =>
    decide (n = n') && eqOF r r' && eqFs tp tp' && eqSig s s' && eqOSs b b'
  | .type a, .type b => eqTSs a b
  | .value c a, .value c' b => decide (c = c') && eqSps a b
  | .unsupported a, .unsupported b => decide (a = b)
  | _, _ => false
def eqTS : TypeSpec → TypeSpec → Bool
  | .mk n tp a t, .mk n' tp' a' t' => decide (n = n') && eqFs tp tp' && decide (a = a') && eqE t t'
def eqTSs : List TypeSpec → List TypeSpec → Bool
  | [], [] => true
  | a :: as, b :: bs => eqTS a b && eqTSs as bs
  | _, _ => false
def eqLT : List (TypeSpec × String) → List (TypeSpec × String) → Bool
  | [], [] => true
  | (a, s) :: as, (b, t) :: bs => eqTS a b && decide (s = t) && eqLT as bs
  | _, _ => false
def eqSp : Spec → Spec → Bool
  | .mk ns t vs, .mk ns' t' vs' => decide (ns = ns') && eqOE t t' && eqEs vs vs'
def eqSps : List Spec → List Spec → Bool
  | [], [] => true
  | a :: as, b :: bs => eqSp a b && eqSps as bs
  | _, _ => false
end

/-- The simp set that takes a comparison apart. -/
macro "eq_split" h:ident : tactic =>
  `(tactic| simp only [eqE, eqOE, eqEs, eqF, eqOF, eqFs, eqSig, eqS, eqOS, eqSs, eqOSs, eqC, eqCs, eqD,
    eqTS, eqTSs, eqLT, eqSp, eqSps, Bool.false_eq_true, Bool.and_eq_true, decide_eq_true_eq] at $h:ident)

set_option maxHeartbeats 4000000 in
mutual
theorem eqE_sound : ∀ a b : Expr, eqE a b = true → a = b
  | .ident _, b, h | .intLit _, b, h | .strLit _, b, h | .charLit _, b, h | .unsupported _, b, h => by
    cases b <;> eq_split h <;> simp [h]
  | .floatLit _ _, b, h => by cases b <;> eq_split h <;> simp [h]
  | .ellipsis, b, h => by cases b <;> eq_split h <;> rfl
  | .composite _ _, b, h => by
    cases b <;> eq_split h
    rw [eqOE_sound _ _ h.1, eqEs_sound _ _ h.2]
  | .keyValue _ _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h.1, eqE_sound _ _ h.2]
  | .funcLit _ _, b, h => by
    cases b <;> eq_split h
    rw [eqSig_sound _ _ h.1, eqSs_sound _ _ h.2]
  | .paren _, b, h | .star _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h]
  | .selector _ _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h.1, h.2]
  | .index _ _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h.1, eqEs_sound _ _ h.2]
  | .sliceExpr _ _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [eqE_sound _ _ h1, eqOE_sound _ _ h2, eqOE_sound _ _ h3, eqOE_sound _ _ h4]
  | .typeAssert _ _, b, h | .mapType _ _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h.1, eqE_sound _ _ h.2]
  | .call _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [eqE_sound _ _ h1, eqEs_sound _ _ h2, h3]
  | .unary _ _, b, h => by
    cases b <;> eq_split h
    rw [h.1, eqE_sound _ _ h.2]
  | .binary _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [h1, eqE_sound _ _ h2, eqE_sound _ _ h3]
  | .structType _, b, h | .interfaceType _, b, h => by
    cases b <;> eq_split h
    rw [eqFs_sound _ _ h]
  | .funcType _, b, h => by
    cases b <;> eq_split h
    rw [eqSig_sound _ _ h]
  | .arrayType _ _, b, h => by
    cases b <;> eq_split h
    rw [eqOE_sound _ _ h.1, eqE_sound _ _ h.2]
theorem eqOE_sound : ∀ a b : Option Expr, eqOE a b = true → a = b
  | none, b, h => by cases b <;> eq_split h <;> rfl
  | some _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h]
theorem eqEs_sound : ∀ a b : List Expr, eqEs a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | _ :: _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h.1, eqEs_sound _ _ h.2]
theorem eqF_sound : ∀ a b : Field, eqF a b = true → a = b
  | .mk _ _, .mk _ _, h => by
    eq_split h
    rw [h.1, eqE_sound _ _ h.2]
theorem eqOF_sound : ∀ a b : Option Field, eqOF a b = true → a = b
  | none, b, h => by cases b <;> eq_split h <;> rfl
  | some _, b, h => by
    cases b <;> eq_split h
    rw [eqF_sound _ _ h]
theorem eqFs_sound : ∀ a b : List Field, eqFs a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | _ :: _, b, h => by
    cases b <;> eq_split h
    rw [eqF_sound _ _ h.1, eqFs_sound _ _ h.2]
theorem eqSig_sound : ∀ a b : Sig, eqSig a b = true → a = b
  | .mk _ _ _, .mk _ _ _, h => by
    eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [eqFs_sound _ _ h1, eqFs_sound _ _ h2, h3]
theorem eqS_sound : ∀ a b : Stmt, eqS a b = true → a = b
  | .branch _, b, h | .unsupported _, b, h => by cases b <;> eq_split h <;> simp [h]
  | .empty, b, h => by cases b <;> eq_split h <;> rfl
  | .block _, b, h => by
    cases b <;> eq_split h
    rw [eqSs_sound _ _ h]
  | .decl _, b, h => by
    cases b <;> eq_split h
    rw [eqD_sound _ _ h]
  | .expr _, b, h | .defer_ _, b, h => by
    cases b <;> eq_split h
    rw [eqE_sound _ _ h]
  | .incDec _ _, b, h => by
    cases b <;> eq_split h
    rw [h.1, eqE_sound _ _ h.2]
  | .assign _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [h1, eqEs_sound _ _ h2, eqEs_sound _ _ h3]
  | .ret _, b, h => by
    cases b <;> eq_split h
    rw [eqEs_sound _ _ h]
  | .if_ _ _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [eqOS_sound _ _ h1, eqE_sound _ _ h2, eqSs_sound _ _ h3, eqOS_sound _ _ h4]
  | .switch _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [eqOS_sound _ _ h1, eqOE_sound _ _ h2, eqCs_sound _ _ h3]
  | .typeSwitch _ _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [eqOS_sound _ _ h1, h2, eqE_sound _ _ h3, eqCs_sound _ _ h4]
  | .for_ _ _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [eqOS_sound _ _ h1, eqOE_sound _ _ h2, eqOS_sound _ _ h3, eqSs_sound _ _ h4]
  | .range _ _ _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨⟨⟨h1, h2⟩, h3⟩, h4⟩, h5⟩ := h
    rw [eqOE_sound _ _ h1, eqOE_sound _ _ h2, h3, eqE_sound _ _ h4, eqSs_sound _ _ h5]
  | .localType _, b, h => by
    cases b <;> eq_split h
    rw [eqLT_sound _ _ h]
theorem eqOS_sound : ∀ a b : Option Stmt, eqOS a b = true → a = b
  | none, b, h => by cases b <;> eq_split h <;> rfl
  | some _, b, h => by
    cases b <;> eq_split h
    rw [eqS_sound _ _ h]
theorem eqSs_sound : ∀ a b : List Stmt, eqSs a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | _ :: _, b, h => by
    cases b <;> eq_split h
    rw [eqS_sound _ _ h.1, eqSs_sound _ _ h.2]
theorem eqOSs_sound : ∀ a b : Option (List Stmt), eqOSs a b = true → a = b
  | none, b, h => by cases b <;> eq_split h <;> rfl
  | some _, b, h => by
    cases b <;> eq_split h
    rw [eqSs_sound _ _ h]
theorem eqC_sound : ∀ a b : Clause, eqC a b = true → a = b
  | .mk _ _ _, .mk _ _ _, h => by
    eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [eqEs_sound _ _ h1, h2, eqSs_sound _ _ h3]
theorem eqCs_sound : ∀ a b : List Clause, eqCs a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | _ :: _, b, h => by
    cases b <;> eq_split h
    rw [eqC_sound _ _ h.1, eqCs_sound _ _ h.2]
theorem eqD_sound : ∀ a b : Decl, eqD a b = true → a = b
  | .unsupported _, b, h => by cases b <;> eq_split h <;> simp [h]
  | .func _ _ _ _ _, b, h => by
    cases b <;> eq_split h
    obtain ⟨⟨⟨⟨h1, h2⟩, h3⟩, h4⟩, h5⟩ := h
    rw [h1, eqOF_sound _ _ h2, eqFs_sound _ _ h3, eqSig_sound _ _ h4, eqOSs_sound _ _ h5]
  | .type _, b, h => by
    cases b <;> eq_split h
    rw [eqTSs_sound _ _ h]
  | .value _ _, b, h => by
    cases b <;> eq_split h
    rw [h.1, eqSps_sound _ _ h.2]
theorem eqTS_sound : ∀ a b : TypeSpec, eqTS a b = true → a = b
  | .mk _ _ _ _, .mk _ _ _ _, h => by
    eq_split h
    obtain ⟨⟨⟨h1, h2⟩, h3⟩, h4⟩ := h
    rw [h1, eqFs_sound _ _ h2, h3, eqE_sound _ _ h4]
theorem eqTSs_sound : ∀ a b : List TypeSpec, eqTSs a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | _ :: _, b, h => by
    cases b <;> eq_split h
    rw [eqTS_sound _ _ h.1, eqTSs_sound _ _ h.2]
theorem eqLT_sound : ∀ a b : List (TypeSpec × String), eqLT a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | (_, _) :: _, b, h => by
    cases b with
    | nil => eq_split h
    | cons y ys =>
      obtain ⟨_, _⟩ := y
      eq_split h
      obtain ⟨⟨h1, h2⟩, h3⟩ := h
      rw [eqTS_sound _ _ h1, h2, eqLT_sound _ _ h3]
theorem eqSp_sound : ∀ a b : Spec, eqSp a b = true → a = b
  | .mk _ _ _, .mk _ _ _, h => by
    eq_split h
    obtain ⟨⟨h1, h2⟩, h3⟩ := h
    rw [h1, eqOE_sound _ _ h2, eqEs_sound _ _ h3]
theorem eqSps_sound : ∀ a b : List Spec, eqSps a b = true → a = b
  | [], b, h => by cases b <;> eq_split h <;> rfl
  | _ :: _, b, h => by
    cases b <;> eq_split h
    rw [eqSp_sound _ _ h.1, eqSps_sound _ _ h.2]
end

/-! ## Files, packages, programs -/

-- The derived `==`, for the tool's diagnostics only (`progEq` decides; `validate check`
-- reports `incomplete` where the two disagree).
deriving instance BEq for Import, File, Package, Program

def eqDs : List Decl → List Decl → Bool
  | [], [] => true
  | a :: as, b :: bs => eqD a b && eqDs as bs
  | _, _ => false

def eqFile (a b : File) : Bool :=
  decide (a.name = b.name) && decide (a.imports.map (fun i => (i.name, i.path)) = b.imports.map (fun i => (i.name, i.path))) &&
    eqDs a.decls b.decls

def eqFiles : List File → List File → Bool
  | [], [] => true
  | a :: as, b :: bs => eqFile a b && eqFiles as bs
  | _, _ => false

def eqPkg (a b : Package) : Bool :=
  decide (a.path = b.path) && decide (a.name = b.name) && decide (a.isPartial = b.isPartial) && eqFiles a.files b.files

def eqPkgs : List Package → List Package → Bool
  | [], [] => true
  | a :: as, b :: bs => eqPkg a b && eqPkgs as bs
  | _, _ => false

/-- **Equality of GoCore programs**, decided structurally. -/
def progEq (a b : Program) : Bool := eqPkgs a.packages b.packages

theorem eqDs_sound : ∀ a b : List Decl, eqDs a b = true → a = b
  | [], b, h => by cases b <;> simp_all [eqDs]
  | _ :: _, b, h => by
    cases b <;> simp only [eqDs, Bool.false_eq_true, Bool.and_eq_true] at h
    rw [eqD_sound _ _ h.1, eqDs_sound _ _ h.2]

theorem imports_eq : ∀ a b : List Import,
    a.map (fun i => (i.name, i.path)) = b.map (fun i => (i.name, i.path)) → a = b
  | [], [], _ => rfl
  | [], _ :: _, h | _ :: _, [], h => by simp at h
  | ⟨n, p⟩ :: as, ⟨n', p'⟩ :: bs, h => by
    simp only [List.map_cons, List.cons.injEq, Prod.mk.injEq] at h
    obtain ⟨⟨rfl, rfl⟩, h⟩ := h
    rw [imports_eq as bs h]

theorem eqFile_sound {a b : File} (h : eqFile a b = true) : a = b := by
  obtain ⟨n, is, ds⟩ := a
  obtain ⟨n', is', ds'⟩ := b
  simp only [eqFile, Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨rfl, hi⟩, hd⟩ := h
  rw [imports_eq _ _ hi, eqDs_sound _ _ hd]

theorem eqFiles_sound : ∀ a b : List File, eqFiles a b = true → a = b
  | [], b, h => by cases b <;> simp_all [eqFiles]
  | _ :: _, b, h => by
    cases b <;> simp only [eqFiles, Bool.false_eq_true, Bool.and_eq_true] at h
    rw [eqFile_sound h.1, eqFiles_sound _ _ h.2]

theorem eqPkg_sound {a b : Package} (h : eqPkg a b = true) : a = b := by
  obtain ⟨p, n, i, fs⟩ := a
  obtain ⟨p', n', i', fs'⟩ := b
  simp only [eqPkg, Bool.and_eq_true, decide_eq_true_eq] at h
  obtain ⟨⟨⟨rfl, rfl⟩, rfl⟩, hf⟩ := h
  rw [eqFiles_sound _ _ hf]

theorem eqPkgs_sound : ∀ a b : List Package, eqPkgs a b = true → a = b
  | [], b, h => by cases b <;> simp_all [eqPkgs]
  | _ :: _, b, h => by
    cases b <;> simp only [eqPkgs, Bool.false_eq_true, Bool.and_eq_true] at h
    rw [eqPkg_sound h.1, eqPkgs_sound _ _ h.2]

/-- **`progEq` is sound**: `true` only for equal programs. -/
theorem progEq_sound {a b : Program} (h : progEq a b = true) : a = b := by
  obtain ⟨ps⟩ := a
  obtain ⟨ps'⟩ := b
  rw [eqPkgs_sound ps ps' h]

end Gala.GoCore.Full
