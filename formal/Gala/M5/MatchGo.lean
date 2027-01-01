/-
  # M5, step 4c1: a tail `match` on a sealed value, in GoCore

  The transformer writes a `match` on a value of a sealed type, as a function's last value
  or an arm's, as

  ```
  {
      _subj := x
      {
          _tmp_1 := C{}.Unapply(_subj)        // per arm: its prefix,
          _tmp_2 := _tmp_1.IsDefined()        // for a case with fields
          _tmp_3 := _tmp_1.Value.Get()
          _ = _tmp_3
          _tmp_r := _tmp_3                    // a binder's field (`_tmp_3.V1.Get()` of a pair)
          if _tmp_2 {
              r := _tmp_r
              <the arm's tail>
          } else {
              <the next arms>
          }
      }
  }
  ```

  a catch-all its binder (`x := _subj`) and its tail, and after a last extractor
  `panic(..)`, which no lowered run reaches (`armsOK`: every case has an arm).
-/
import Std.Data.String.ToNat
import Gala.M5.SpecRun
import Gala.Alpha
import Gala.M5.UnapplyGo

namespace Gala.M5
open Gala.GoCore.Full

section Shapes
open Gala.GoCore.Full

/-- An expression `rhsValues` takes as one value: no type assertion and no index. -/
def rhsSimple : Expr → Bool
  | .typeAssert .. => false
  | .index .. => false
  | _ => true

theorem rhsSimple_ta {le : Expr} (h : rhsSimple le = true) : ∀ x te, le ≠ .typeAssert x te := by
  intro x te he; subst he; cases h

theorem rhsSimple_ix {le : Expr} (h : rhsSimple le = true) : ∀ x i, le ≠ .index x [i] := by
  intro x i he; subst he; cases h

theorem lowerE_simple (κ : String → Option Kind) : ∀ (e : Spec.Expr) (k : Kind) (le : Expr),
    lowerE κ e = some (k, le) → rhsSimple le = true
  | .lit l, k, le, h => by
    simp only [lowerE, Option.some.injEq] at h
    cases l <;> simp only [lowerLit] at h <;> (try split at h) <;> (obtain ⟨-, rfl⟩ := Prod.mk.inj h; rfl)
  | .name x, k, le, h => by
    simp only [lowerE] at h
    split at h
    · cases h
    · obtain ⟨_, -, h⟩ := Option.bind_eq_some_iff.mp h
      split at h <;> cases h; rfl
  | .paren x, k, le, h => by
    simp only [lowerE, Option.map_eq_some_iff] at h
    obtain ⟨_, -, h⟩ := h
    cases h; rfl
  | .unary op x, k, le, h => by
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨_, -, _, -, h⟩ := h
    cases h; rfl
  | .binary op l r, k, le, h => by
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨_, -, _, -, _, -, h⟩ := h
    split at h
    · cases h
    · simp only [Option.pure_def, Option.some.injEq] at h; cases h; rfl
  | .call .., _, _, h | .select .., _, _, h | .tuple _, _, _, h | .ifExpr .., _, _, h | .mtch .., _, _, h
  | .block _, _, _, h | .ifStmt .., _, _, h | .ret _, _, _, h | .assign .., _, _, h | .incdec .., _, _, h
  | .decl .., _, _, h | .interp _, _, _, h | .lambda .., _, _, h | .named .., _, _, h
  | .unsupported _, _, _, h => by simp [lowerE] at h

theorem lowerLeaf_simple {K : Nat} {κ : String → Option Kind} {e : Spec.Expr} {k : Kind} {le : Expr}
    (h : lowerLeaf K κ e = some (k, le)) : rhsSimple le = true := by
  simp only [lowerLeaf, lowerX] at h
  split at h
  · split at h
    · exact lowerE_simple κ e k le h
    · cases h
  · cases h

theorem lowerC_simple {K : Nat} {sg : Sigs} {κ : String → Option Kind} :
    ∀ (e : Spec.Expr) (k : Kind) (le : Expr), lowerC K sg κ e = some (k, le) → rhsSimple le = true
  | .paren x, k, le, h => by
    simp only [lowerC] at h
    split at h
    · simp only [Option.map_eq_some_iff] at h
      obtain ⟨_, -, h⟩ := h
      cases h; rfl
    · exact lowerLeaf_simple h
  | .unary op x, k, le, h => by
    simp only [lowerC] at h
    split at h
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨_, -, _, -, h⟩ := h
      cases h; rfl
    · exact lowerLeaf_simple h
  | .binary op l r, k, le, h => by
    simp only [lowerC] at h
    split at h
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
      obtain ⟨_, -, _, -, _, -, h⟩ := h
      split at h
      · cases h
      · simp only [Option.pure_def, Option.some.injEq] at h; cases h; rfl
    · exact lowerLeaf_simple h
  | .call (.name f) args, k, le, h => by
    cases hsf : sg f with
    | some _ => obtain ⟨-, _, _, _, -, -, -, rfl⟩ := lowerC_call K sg (by rw [hsf]; rfl) h; rfl
    | none => rcases lowerC_ctor_shape K sg hsf h with ⟨_, _, rfl⟩ | ⟨_, rfl⟩ <;> rfl
  | .ifExpr c a b, k, le, h => by
    simp only [lowerC, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨_, -, h⟩ := h
    split at h
    · cases h
    · simp only [Option.pure_def, Option.some.injEq] at h; cases h; rfl
  | .lit l, k, le, h => by
    simp only [lowerC] at h
    exact lowerLeaf_simple h
  | .name x, k, le, h => by
    rcases lowerC_name h with ⟨-, -, -, rfl⟩ | h
    · rfl
    · exact lowerLeaf_simple h
  | .select x F, k, le, h => by
    rcases lowerC_select h with ⟨-, -, -, -, m, -, -, -, -, rfl⟩ | ⟨-, -, -, -, -, -, -, -, -, rfl⟩
    · cases m <;> rfl
    · rfl
  | .call (.lit _) _, _, _, h | .call (.unary ..) _, _, _, h | .call (.binary ..) _, _, _, h
  | .call (.call ..) _, _, _, h | .call (.select ..) _, _, _, h | .call (.paren _) _, _, _, h
  | .call (.tuple _) _, _, _, h | .call (.ifExpr ..) _, _, _, h | .call (.mtch ..) _, _, _, h
  | .call (.block _) _, _, _, h | .call (.ifStmt ..) _, _, _, h | .call (.ret _) _, _, _, h
  | .call (.assign ..) _, _, _, h | .call (.incdec ..) _, _, _, h | .call (.decl ..) _, _, _, h
  | .call (.interp _) _, _, _, h | .call (.lambda ..) _, _, _, h | .call (.named ..) _, _, _, h
  | .call (.unsupported _) _, _, _, h
  | .tuple _, _, _, h | .mtch .., _, _, h
  | .block _, _, _, h | .ifStmt .., _, _, h | .ret _, _, _, h | .assign .., _, _, h | .incdec .., _, _, h
  | .decl .., _, _, h | .lambda .., _, _, h | .named .., _, _, h
  | .unsupported _, _, _, h => by simp [lowerC] at h
  | .interp _, _, _, h => by
    obtain ⟨-, _, _, -, ⟨-, rfl⟩ | ⟨-, -, -, -, rfl⟩⟩ := lowerC_interp h <;> rfl

end Shapes

section Defines
variable (cx : Ctx)

theorem rhsValues_one (n : Nat) (env : Env) (le : Expr) (hta : ∀ x te, le ≠ .typeAssert x te)
    (hix : ∀ x i, le ≠ .index x [i]) (g : St) :
    (rhsValues cx (n + 1) env 1 [le]).run.run g = match (evalExpr cx n env le).run.run g with
      | (.ok w, g') => if w.results.length != 1 then (.error (.stuck "assignment count mismatch"), g')
          else (.ok w.results, g')
      | (.error e, g') => (.error e, g') := by
  rw [rhsValues]
  · simp only [grun_bind]
    rcases (evalExpr cx n env le).run.run g with ⟨r, g'⟩
    cases r with
    | error => rfl
    | ok w =>
      simp only
      split <;> rfl
  · exact fun x te h => hta x te h
  · exact fun x i h => hix x i h

/-- `y := le`, `y` new in the innermost scope: a new cell holding `le`'s value. -/
theorem execStmt_define (n : Nat) (env : Env) (y : String) (le : Expr) (g g' : St) (w : Val)
    (hy : y ≠ "_") (hcur : (env.scopes.headD []).lookup y = none) (hta : ∀ x te, le ≠ .typeAssert x te)
    (hix : ∀ x i, le ≠ .index x [i]) (hr : (evalExpr cx (n + 1) env le).run.run g = (.ok w, g'))
    (hw : w.results = [w]) :
    (execStmt cx (n + 4) env (.assign ":=" [.ident y] [le])).run.run g = (.ok (env.bind y g'.cells.size), declG w g') := by
  rw [execStmt]
  show (assign cx (n + 3) env ":=" [.ident y] [le]).run.run g = _
  rw [assign]
  simp only [beq_self_eq_true, ite_true, grun_bind, List.length_singleton, rhsValues_one cx (n + 1) env le hta hix, hr, hw]
  have hcur' : List.lookup y (env.scopes.head?.getD []) = none := by simpa [List.headD_eq_head?_getD] using hcur
  simp [hcur', alloc, allocAs_run, declG]
  rfl

theorem execStmt_define_err (n : Nat) (env : Env) (y : String) (le : Expr) (g g' : St) (e : Stop)
    (hta : ∀ x te, le ≠ .typeAssert x te) (hix : ∀ x i, le ≠ .index x [i])
    (hr : (evalExpr cx (n + 1) env le).run.run g = (.error e, g')) :
    (execStmt cx (n + 4) env (.assign ":=" [.ident y] [le])).run.run g = (.error e, g') := by
  rw [execStmt]
  show (assign cx (n + 3) env ":=" [.ident y] [le]).run.run g = _
  rw [assign]
  simp only [beq_self_eq_true, ite_true, grun_bind, List.length_singleton, rhsValues_one cx (n + 1) env le hta hix, hr]

theorem evalPlace_ident (n : Nat) (env : Env) (x : String) (cell : Nat) (t : Ty) (g : St)
    (hl : env.lookup x = some cell) (ht : g.types[cell]? = some t) :
    (evalPlace cx (n + 2) env (.ident x)).run.run g = (.ok (.loc ⟨cell, []⟩ t), g) := by
  rw [evalPlace]
  · simp only [evalAddr, hl, grun_bind, cellType, gget_run, ht]; rfl
  all_goals intros; simp_all

theorem store_run (cell : Nat) (w : Val) (g : St) (hc : cell < g.cells.size) :
    (store ⟨cell, []⟩ w).run.run g = (.ok (), { g with cells := g.cells.modify cell (·.setAt [] w) }) := by
  unfold store
  simp only [grun_bind, gget_run]
  rw [Array.getElem?_eq_getElem hc]
  simp only [Val.at]
  split
  · rename_i h; cases h
  · simp only [List.isEmpty_nil, Bool.not_true, Bool.false_eq_true, ite_false, gmodify_run]
  · simp only [gmodify_run]


end Defines

section Tmps

theorem isTmp_tmpName (i : Nat) : isTmp (tmpName i) = true := by
  simp [isTmp, tmpName, String.toList_append]

theorem tmpName_inj {i j : Nat} (h : tmpName i = tmpName j) : i = j := by
  unfold tmpName at h
  have h2 := congrArg String.toList h
  simp only [String.toList_append, List.append_cancel_left_eq] at h2
  have h3 : toString (i + 1) = toString (j + 1) := String.toList_inj.mp h2
  have := Nat.repr_injective h3
  omega

theorem tmpName_ne_us (i : Nat) : tmpName i ≠ "_" := by
  intro h; have := isTmp_tmpName i; rw [h] at this; cases this

theorem tmpName_ne_true (i : Nat) : tmpName i ≠ "true" := by
  intro h; have := isTmp_tmpName i; rw [h] at this; cases this

theorem tmpName_ne_false (i : Nat) : tmpName i ≠ "false" := by
  intro h; have := isTmp_tmpName i; rw [h] at this; cases this

/-- After `_tmp_ := e` with `e`'s value `w`: the state relation, the temporary a GoCore local
    galaspec does not have. -/
theorem inv3_tmp {cx : Ctx} {P : String} {sg : Sigs} {κ : String → Option Kind} {c : Spec.Core} {g : St}
    {env : Env} (hi : Inv3 cx P sg κ c g env) (hnt : ∀ x, (κ x).isSome → isTmp x = false) (i : Nat) (w : Val) :
    Inv3 cx P sg κ c (declG w g) (env.bind (tmpName i) g.cells.size) := by
  have hy := tmpName_ne_us i
  refine ⟨⟨?_, hi.inv.out, predeclared_bind hi.inv.pre _ _ hy (tmpName_ne_true i) (tmpName_ne_false i)⟩,
    (env_bind_parts env _ _).1.trans hi.pkg, (env_bind_parts env _ _).2.trans hi.tenv, ?_, hi.globals,
    by simp [declG, hi.sync], fun S fs hs => (importOf_bind cx env _ _ "std").trans (hi.std S fs hs),
    fun hm => (importOf_bind cx env _ _ "fmt").trans (hi.fmt hm)⟩
  · intro x k hk
    have hxt : x ≠ tmpName i := by
      intro he; have := hnt x (by rw [hk]; rfl); rw [he, isTmp_tmpName] at this; cases this
    obtain ⟨b, cell, v, w', hb, hv, hcell, hw', rest⟩ := hi.inv.loc x k hk
    exact ⟨b, cell, v, w', hb, hv, by rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxt, ite_false]; exact hcell,
      pre_get (pre_push _ _) hw', rest⟩
  · intro x hx
    obtain ⟨h1, h2⟩ := hi.closed x hx
    refine ⟨h1, fun ht => ?_⟩
    have hxt : x ≠ tmpName i := by intro he; rw [he, isTmp_tmpName] at ht; cases ht
    rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxt, ite_false]; exact h2 ht

end Tmps

/-! ## galaspec's side: `evalCases` and an arm's pattern -/

theorem eval_mtch_run (ds : Spec.Decls) (d k : Nat) (x : Spec.Expr) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
    (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.mtch x arms)).run.run s = match (Spec.eval ds d x).run.run { s with steps := k } with
      | (.ok v, t) => (Spec.evalCases ds d v arms).run.run t
      | (.error e, t) => (.error e, t) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  rcases (Spec.eval ds d x).run.run { s with steps := k } with ⟨r, t⟩
  cases r <;> rfl

/-- galaspec's locals after binding `bs` (immutable), in order. -/
def pushLocals (l : Spec.Env) (bs : List (String × Spec.Val)) : Spec.Env :=
  bs.foldl (fun l xv => Spec.bind l xv.1 ⟨xv.2, false⟩) l

theorem pushAll_run : ∀ (bs : List (String × Spec.Val)) (c : Spec.Core),
    (Spec.pushAll bs false).run.run c = (.ok (), { c with locals := pushLocals c.locals bs })
  | [], c => by simp [Spec.pushAll, pushLocals]; rfl
  | (x, v) :: bs, c => by
    have ih := pushAll_run bs { c with locals := Spec.bind c.locals x ⟨v, false⟩ }
    unfold Spec.pushAll at ih ⊢
    simp only [List.forIn_cons, Bool.false_eq_true, ite_false] at ih ⊢
    simp only [Spec.run_bind_eq] at ih ⊢
    exact ih

theorem evalCases_miss (ds : Spec.Decls) (d : Nat) (v : Spec.Val) (p : Spec.Pat) (b : Spec.Expr)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (t : Spec.St)
    (hm : (Spec.matchPat ds t.locals t.globals p v).run.run t.toCore = (.ok none, t.toCore)) :
    (Spec.evalCases ds d v ((p, none, b) :: rest)).run.run t = (Spec.evalCases ds d v rest).run.run t := by
  rw [Spec.evalCases.eq_def]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.run_getCore]
  rw [hm]

/-- An arm's body's result, its binders popped where it ends with a value (`popTo depth`). -/
def popArm (depth : Nat) : Except Spec.Stop Spec.Val × Spec.St → Except Spec.Stop Spec.Val × Spec.St
  | (.ok u, t') => (.ok u, { t' with locals := Spec.exitScope t'.locals depth })
  | (.error e, t') => (.error e, t')

theorem evalCases_hit (ds : Spec.Decls) (d : Nat) (v : Spec.Val) (p : Spec.Pat) (b : Spec.Expr)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (t : Spec.St) (bs : List (String × Spec.Val))
    (hm : (Spec.matchPat ds t.locals t.globals p v).run.run t.toCore = (.ok (some bs), t.toCore)) :
    (Spec.evalCases ds d v ((p, none, b) :: rest)).run.run t =
      popArm t.locals.length ((Spec.eval ds d b).run.run { t with locals := pushLocals t.locals bs }) := by
  rw [Spec.evalCases.eq_def]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.run_getCore]
  rw [hm]
  simp only [Spec.run_bind_eq, Spec.run_liftM, pushAll_run]
  simp only [ExceptT.run_pure, StateT.run_pure]
  show (match ((Except.ok true, { t with locals := pushLocals t.locals bs }) : Except Spec.Stop Bool × Spec.St) with
    | (Except.ok a, t_1) => _
    | (Except.error e, t) => (Except.error e, t)) = _
  simp only [ite_true, Spec.run_bind_eq, Spec.run_liftM]
  rcases (Spec.eval ds d b).run.run { t with locals := pushLocals t.locals bs } with ⟨_ | u, t'⟩ <;> rfl


/-- The bindings an extractor's binders make of a case's field values, in order. -/
def bindsOf (bs : List (Option String)) (fs : List Spec.Val) : List (String × Spec.Val) :=
  (bs.zip fs).filterMap fun (o, v) => o.map (·, v)

theorem binderOK_cap {x : String} (h : binderOK x = true) : Spec.capitalized x = false := by
  unfold binderOK at h
  unfold Spec.capitalized
  cases hx : x.toList with
  | nil => rfl
  | cons c cs =>
    simp only [hx, Bool.and_eq_true] at h
    have hl := h.1.1
    simp only [Char.isLower, Char.isUpper, Bool.and_eq_true, decide_eq_true_eq, UInt32.le_iff_toNat_le] at hl ⊢
    simp only [Bool.decide_and, Bool.and_eq_false_iff, decide_eq_false_iff_not]
    have : 'A'.val.toNat = 65 := rfl
    have : 'Z'.val.toNat = 90 := rfl
    have : 'a'.val.toNat = 97 := rfl
    have : 'z'.val.toNat = 122 := rfl
    omega

theorem matchPat_run {ds : Spec.Decls} {L G : Spec.Env} {p : Spec.Pat} {v : Spec.Val} {c : Spec.Core}
    {r : Option (List (String × Spec.Val))} (h : ((Spec.matchPat ds L G p v).run.run c).1 = .ok r) :
    (Spec.matchPat ds L G p v).run.run c = (.ok r, c) := by
  have h2 := Spec.matchPat_readOnly ds L G p v c
  rcases hr : (Spec.matchPat ds L G p v).run.run c with ⟨a, b⟩
  rw [hr] at h h2; simp only at h h2; subst h h2; rfl

theorem matchPats_subs (ds : Spec.Decls) (L G : Spec.Env) : ∀ (ps : List Spec.Pat) (bs : List (Option String))
    (fs : List Spec.Val), ps.mapM subPat = some bs → fs.length = ps.length →
    (∀ v ∈ fs, ∀ T C fs', v ≠ .sealed T C fs') → ∀ c,
    ((Spec.matchPats ds L G ps fs).run.run c).1 = .ok (some (bindsOf bs fs))
  | [], bs, [], h, _, _, c => by
    simp at h; subst h; rw [Spec.matchPats.eq_def]; rfl
  | p :: ps, bs, f :: fs, h, hl, hns, c => by
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨o, ho, os, hos, rfl⟩ := h
    have ih := matchPats_subs ds L G ps os fs hos (by simpa using hl) (fun v hv => hns v (List.mem_cons_of_mem _ hv)) c
    rw [SpecRun.matchPats_cons_run, ih]
    have hp : ((Spec.matchPat ds L G p f).run.run c).1 = .ok (some ((o.map fun x => [(x, f)]).getD [])) := by
      cases p with
      | wild => simp [subPat] at ho; subst ho; rw [Spec.matchPat.eq_def]; rfl
      | name x =>
        simp only [subPat] at ho
        split at ho
        · rename_i hx
          cases ho
          rw [Spec.matchPat_name]
          have hcases : Spec.subjCases ds f = [] := by
            cases f <;> first | rfl | exact absurd rfl (hns _ (List.mem_cons_self ..) _ _ _)
          rw [hcases]
          simp only [Spec.classifyPatName, List.find?_nil, binderOK_cap hx]
          rfl
        · cases ho
      | _ => simp [subPat] at ho
    rw [hp]
    cases o <;> simp [bindsOf]
  | [], _, _ :: _, _, hl, _, _ => by simp at hl
  | _ :: _, _, [], _, hl, _, _ => by simp at hl

/-- **What galaspec's `matchPat` gives for an arm's pattern** on a value of the subject's
    sealed type: an extractor's bindings when the value is of its case, a catch-all's always. -/
def armMatch : ArmPat → Spec.Val → Option (List (String × Spec.Val))
  | .ext C _ bs, .sealed _ C' fs => if C' = C then some (bindsOf bs fs) else none
  | .ext .., _ => none
  | .wild, _ => some []
  | .bind x, v => some [(x, v)]

theorem casesOf_names : ∀ (vs : List Spec.Variant) (n : Nat) (cs : Cases), casesOf n vs = some cs →
    cs.map (·.1) = vs.map (·.name)
  | [], _, cs, h => by simp [casesOf] at h; subst h; rfl
  | v :: vs, n, cs, h => by
    simp only [casesOf, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨fl', -, h⟩ := h
    split at h <;>
    · simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨cs', hcs, rfl⟩ := h
      simp [casesOf_names vs _ cs' hcs]

theorem bval_not_sealed {b : BKind} {v : Spec.Val} (h : BVal b v) : ∀ T C fs, v ≠ .sealed T C fs := by
  intro T C fs he; subst he; cases b <;> simp [BVal, valKind] at h

theorem bvals_not_sealed : ∀ {fl : List (String × BKind)} {vs : List Spec.Val}, BVals fl vs →
    ∀ v ∈ vs, ∀ T C fs, v ≠ .sealed T C fs
  | [], [], _, _, hv => by simp at hv
  | _ :: _, _ :: _, h, v, hv => by
    rcases List.mem_cons.mp hv with rfl | hv
    · exact bval_not_sealed h.1
    · exact bvals_not_sealed h.2 v hv
  | [], _ :: _, h, _, _ | _ :: _, [], h, _, _ => h.elim

theorem mapM_length_eq {α β : Type} (f : α → Option β) : ∀ (l : List α) (l' : List β), l.mapM f = some l' →
    l'.length = l.length
  | [], l', h => by simp at h; subst h; rfl
  | a :: l, l', h => by
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨b, -, l'', hl, rfl⟩ := h
    simp [mapM_length_eq f l l'' hl]

theorem lookup_isSome_of_mem {β : Type} : ∀ {l : List (String × β)} {a : String} {b : β}, (a, b) ∈ l →
    (l.lookup a).isSome = true
  | [], _, _, h => by simp at h
  | (y, q) :: l, a, b, h => by
    simp only [List.lookup]
    by_cases hy : a = y
    · subst hy; simp
    · have : (a == y) = false := by simpa using hy
      rw [this]
      rcases List.mem_cons.mp h with h | h
      · simp only [Prod.mk.injEq] at h; exact absurd h.1 hy
      · exact lookup_isSome_of_mem h

theorem matchPat_arm {ds : Spec.Decls} {T : String} {vs : List Spec.Variant} {cs : Cases}
    (hT : ds.sealeds.lookup T = some vs) (hcs : casesOf 1 vs = some cs) {p : Spec.Pat} {ap : ArmPat}
    (hp : armPat cs p = some ap) {C' : String} {tag' : Nat} {fl' : List (String × BKind)} {fs : List Spec.Val}
    (hl : cs.lookup C' = some (tag', fl')) (hb : BVals fl' fs) (L G : Spec.Env) (c : Spec.Core) :
    (Spec.matchPat ds L G p (.sealed T C' fs)).run.run c = (.ok (armMatch ap (.sealed T C' fs)), c) := by
  apply matchPat_run
  cases p with
  | extract C ps =>
    simp only [armPat, Option.bind_eq_bind, Option.bind_eq_some_iff] at hp
    obtain ⟨⟨tag, fl⟩, hlc, bs, hbs, hp⟩ := hp
    split at hp
    · rename_i hlen
      cases hp
      obtain ⟨cv, hfind, hcf⟩ := casesOf_mem vs 1 cs hcs C tag fl hlc
      have hcvl := (caseFieldsOf_facts _ _ hcf).1
      have hpl : bs.length = ps.length := mapM_length_eq subPat ps bs hbs
      rw [Spec.matchPat.eq_def]
      simp only [hT, Option.getD_some, hfind]
      by_cases hc : C' = C
      · subst hc
        rw [hlc] at hl
        simp only [Option.some.injEq, Prod.mk.injEq] at hl
        obtain ⟨rfl, rfl⟩ := hl
        have hfl := bvals_length hb
        have hne : (cv.fields.length != ps.length || fs.length != ps.length) = false := by
          simp only [Bool.or_eq_false_iff, bne_eq_false_iff_eq]
          simp only at hlen
          omega
        simp only [bne_self_eq_false, Bool.false_eq_true, ite_false, armMatch, ite_true, hne]
        simp only at hlen
        exact matchPats_subs ds L G ps bs fs hbs (by omega) (bvals_not_sealed hb) c
      · have : (C' != C) = true := by simpa using hc
        simp only [this, ite_true, armMatch, hc, ite_false]
        rfl
    · cases hp
  | name x =>
    rw [Spec.matchPat_name]
    have hsc : Spec.subjCases ds (.sealed T C' fs) = vs := by simp [Spec.subjCases, hT]
    rw [hsc]
    simp only [armPat] at hp
    split at hp
    · rename_i tag hlx
      cases hp
      obtain ⟨cv, hfind, hcf⟩ := casesOf_mem vs 1 cs hcs x tag [] hlx
      have hnil : cv.fields = [] := List.length_eq_zero_iff.mp (caseFieldsOf_facts _ _ hcf).1
      have hname : cv.name = x := by simpa using List.find?_some hfind
      simp only [Spec.classifyPatName, hfind, Spec.nameMatch, hnil, List.isEmpty_nil, Bool.not_true,
        Bool.false_eq_true, ite_false, armMatch, hname, bindsOf, List.zip_nil_left, List.filterMap_nil]
      by_cases hc : C' = x <;> simp [hc] <;> rfl
    · cases hp
    · rename_i hlx
      split at hp
      · rename_i hx
        cases hp
        have hnf : vs.find? (·.name == x) = none := by
          rcases hf : vs.find? (·.name == x) with _ | cv
          · exact hf
          · have hm := List.mem_of_find?_eq_some hf
            have hn : cv.name = x := by simpa using List.find?_some hf
            have : x ∈ cs.map (·.1) := by rw [casesOf_names vs 1 cs hcs]; exact List.mem_map.mpr ⟨cv, hm, hn⟩
            obtain ⟨⟨y, q⟩, hy, rfl⟩ := List.mem_map.mp this
            have := lookup_isSome_of_mem hy
            simp [hlx] at this
        simp only [Spec.classifyPatName, hnf, binderOK_cap hx, Spec.nameMatch, armMatch]
        rfl
      · cases hp
  | wild => simp [armPat] at hp; subst hp; rw [Spec.matchPat.eq_def]; rfl
  | _ => simp [armPat] at hp

/-! ## GoCore's side: `IsDefined`, `isSome` and a field's `Get` on a local -/

/-- **`x.m()`, `x` a local** holding a value `v` with a method `m` (`methodSet`) and no field
    `m`: the method value (its receiver saved in a new cell), called with no argument. -/
theorem evalExpr_localMeth (cx : Ctx) (n : Nat) (env : Env) (x m : String) (cell : Nat) (v : Val) (g : St)
    (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some v) (hp : ∀ what, v ≠ .poison what)

    (fv : Val) (g1 : St)
    (hs : (selectOn cx (n + 4) v (some ⟨cell, []⟩) m).run.run g = (.ok fv, g1)) :
    (evalExpr cx (n + 8) env (.call (.selector (.ident x) m) [] false)).run.run g =
      (do Val.single (← callValue cx (n + 6) fv [] false)).run.run g1 := by
  have hty : (typeOf? cx (n + 6) env (.selector (.ident x) m)).run.run g = (.ok none, g) := by
    rw [typeOf?.eq_def]; simp [hl]; rfl
  have hdf : (declaredFunc? cx (n + 6) env (.selector (.ident x) m)).run.run g = (.ok none, g) := by
    rw [declaredFunc?.eq_def]; simp [hl]; rfl
  rw [show n + 8 = (n + 7) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [grun_bind, show n + 7 = (n + 6) + 1 from rfl, evalCall.eq_2]
  simp only [grun_bind, hty]
  simp only [hl, Option.isNone_some, Bool.false_eq_true, ite_false]
  rw [grun_bind, hdf]
  simp only [grun_bind]
  rw [show n + 6 = (n + 5) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [show n + 5 = (n + 4) + 1 from rfl, selector.eq_def]
  simp only [hl, Option.isNone_some, Bool.false_eq_true, ite_false, grun_bind]
  rw [show n + 4 = (n + 3) + 1 from rfl, operand_local cx (n + 3) env x cell v g hl hc hp]
  simp only []
  rw [hs]
  simp only [evalArgs_nil]

theorem optKey (m : String) : (toString "Option" ++ toString "." ++ toString m) = "Option." ++ m := by
  show "Option" ++ "." ++ m = "Option." ++ m
  rw [String.append_assoc]; rfl

/-- `Option[t]` has no field `m` but `Value` and `_variant`. -/
theorem field_opt_none {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (ws : List Val) (m : String)
    (hm : m ≠ "Value" ∧ m ≠ "_variant") (g : St) :
    (field? cx (n + 8) (.struct_ (optTy t) ws) m).run.run g = (.ok none, g) := by
  rw [show n + 8 = (n + 7) + 1 from rfl, field?.eq_def]
  simp only [grun_bind, underlying_opt h n t g]
  have : (optFieldTys t).findIdx? (·.1 == m) = none := by
    simp [optFieldTys, List.findIdx?_cons, Ne.symm hm.1, Ne.symm hm.2]
  simp only [this]
  rfl

/-- **`v.m`, `m` a value method of `Option`** (`isSome`, `IsDefined`): the method value, its
    receiver saved in a new cell. -/
theorem selectOn_optMeth {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {m : String} {me : Method}
    (hm : p.methods.get? ("Option." ++ m) = some me) (hr : me.ptr = false ∧ me.file = optFile p ∧ me.recvTParams = ["T"])
    (hnm : m ≠ "Value" ∧ m ≠ "_variant") (n : Nat) (t : Ty) (ws : List Val) (l : Option Loc) (ft : Ty) (g : St)
    (hsig : ∀ g', (evalType cx (n + 14) { pkg := stdPath, file := optFile p, tenv := [("T", t)] } (.funcType me.sig)).run.run g' =
      (.ok ft, g')) :
    (selectOn cx (n + 16) (.struct_ (optTy t) ws) l m).run.run g =
      (.ok (.func_ ft (some (.method stdPath "Option" m [t] g.cells.size))),
        { g with cells := g.cells.push (.struct_ (optTy t) ws), types := g.types.push (optTy t) }) := by
  have h1 := h.pkg; have hm' := hm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hm'
  obtain ⟨hr1, hr2, hr3⟩ := hr
  have hms : methodSet cx (optTy t) m = some (stdPath, "Option", [t], me) := by
    simp [methodSet, methodOf, optTy, stdTy, h1, optKey, hm', hr1]
  rw [show n + 16 = (n + 15) + 1 from rfl, selectOn.eq_def]
  simp only [grun_bind]
  rw [show n + 15 = (n + 7) + 8 from rfl, field_opt_none h (n + 7) t ws m hnm g]
  simp only [Val.ty, hms]
  simp only [pure_bind]
  rw [show n + 7 + 8 = (n + 14) + 1 from rfl, boundMethod.eq_def]
  simp only [grun_bind, alloc, allocAs_run]
  have hmo : methodOf cx stdPath "Option" m = some me := by simp [methodOf, h1, optKey, hm']
  simp only [hmo, hr3, hr2, bindTParams, fieldListNames, List.map_cons, List.map_nil, List.flatMap_cons,
    List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil, bne_self_eq_false, Bool.false_eq_true,
    ite_false, List.zip_cons_cons, List.zip_nil_right]
  simp only [pure_bind, grun_bind, hsig]
  rfl

/-- **The method value `v.m` called**, `m` a value method of `Option`: its body runs in
    `std`'s file with `T` bound to `t`, the receiver bound to its name. -/
theorem callValue_optMeth {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {m : String} {me : Method}
    (hm : p.methods.get? ("Option." ++ m) = some me) (hr : me.ptr = false ∧ me.file = optFile p ∧ me.recvTParams = ["T"])
    (n : Nat) (t ft : Ty) (cell : Nat) (ws : List Val) (g : St)
    (hcell : g.cells[cell]? = some (.struct_ (optTy t) ws)) :
    (callValue cx (n + 2) (.func_ ft (some (.method stdPath "Option" m [t] cell))) [] false).run.run g =
      (callBody cx n ((optEnv (optFile p) t)) me.sig me.body (some (me.recvName, .struct_ (optTy t) ws)) [] false).run.run g := by
  have h1 := h.pkg; have hm' := hm
  simp only [Std.HashMap.get?_eq_getElem?] at h1 hm'
  obtain ⟨hr1, hr2, hr3⟩ := hr
  have hmo : methodOf cx stdPath "Option" m = some me := by simp [methodOf, h1, optKey, hm']
  rw [callValue.eq_def]
  simp only [hmo, grun_bind, loadCell, gget_run, hcell, run_pureM]
  rw [callMethod.eq_def]
  simp [hr1, hr2, hr3, optEnv]

/-- `bool` named in `std`'s code. -/
theorem evalType_boolStd {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (g : St)
    (hpk : env.pkg = stdPath) (hl : env.lookup "bool" = none) (ht : env.tenv.lookup "bool" = none) :
    (evalType cx (n + 2) env (.ident "bool")).run.run g = (.ok .bool, g) := by
  have h1 := h.pkg; have hu := h.boolN
  simp only [Std.HashMap.get?_eq_getElem?] at h1
  have hex : exported "bool" = false := by decide
  have ho : nameOwner cx env "bool" = none := by
    unfold nameOwner; rw [hpk]
    simp [h1, hu, hex]
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  simp [hl, ht, ho, universeType?]
  rfl

/-- **A method of `Option` of no parameter and result `bool`, called**, its receiver `r`
    bound to `rn`: one step, the receiver's cell; the body's returned value converted to
    `bool`. -/
theorem callBody_bool {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (rn : String) (_hrn : rn ≠ "_")
    (body : List Stmt) (r : Val) (g : St) (k : Nat) (hk : g.steps = k + 1) (rr rv : Val) (g2 : St)
    (hb : (execStmts cx (n + 9) (((optEnv (optFile p) t)).push.bind rn g.cells.size) body).run.run
      { g with steps := k, cells := g.cells.push r, types := g.types.push r.ty, defers := [] :: g.defers } =
        (.error (.ret [rr]), g2))
    (hd : g2.defers = [] :: g.defers)
    (hcv : ∀ g', (convert cx (n + 9) .bool rr).run.run g' = (.ok rv, g')) :
    (callBody cx (n + 10) ((optEnv (optFile p) t)) boolSig (some body) (some (rn, r)) [] false).run.run g =
      (.ok [rv], { g2 with defers := g.defers }) := by
  have hB : ∀ g', (evalType cx (n + 9) ((optEnv (optFile p) t)) (.ident "bool")).run.run g' = (.ok .bool, g') :=
    fun g' => evalType_boolStd h (n + 7) ((optEnv (optFile p) t)) g' rfl (by simp [optEnv, Env.lookup]) (by simp [optEnv])
  rw [show n + 10 = (n + 9).succ from rfl, boolSig, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [alloc, allocAs_run]
  simp only [List.flatMap_cons, List.isEmpty_cons, List.isEmpty_nil, Bool.false_eq_true, ite_false, ite_true,
    List.map_nil, List.flatMap_nil, List.append_nil, List.length_cons, List.length_nil,
    bne_self_eq_false, List.zip_cons_cons, List.zip_nil_right, List.zip_nil_left, List.forIn_cons, List.forIn_nil,
    grun_bind, hB, List.mapM_cons, List.mapM_nil, run_pureM, emptyStr_isEmpty,
    Bool.not_true, gtryCatch, gget_run, gmodify_run]
  rw [hb]
  simp [hcv, gget_run, gmodify_run, grun_bind, id_pure, hd]
  rfl

/-- **`s._variant`**, `s` a local holding an `Option[t]`: its tag. -/
theorem evalExpr_optVariant {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (x : String)
    (cell : Nat) (t : Ty) (iv : Val) (tag : Nat) (hl : env.lookup x = some cell) (g : St)
    (hc : g.cells[cell]? = some (optV t iv tag)) :
    (evalExpr cx (n + 13) env (.selector (.ident x) "_variant")).run.run g = (.ok (.int (.int .uint8) tag), g) := by
  have hf : (field? cx (n + 10) (optV t iv tag) "_variant").run.run g =
      (.ok (some (.int (.int .uint8) tag, 1, .int .uint8)), g) := by
    rw [show n + 10 = (n + 9) + 1 from rfl, field?.eq_def]
    simp only [optV, grun_bind, show n + 9 = (n + 2) + 7 from rfl, underlying_opt h (n + 2) t g]
    simp [optFieldTys, List.findIdx?_cons]
    rfl
  rw [show n + 13 = (n + 12) + 1 from rfl, evalExpr.eq_def]
  simp only
  rw [show n + 12 = (n + 11) + 1 from rfl, selector.eq_def]
  simp only [hl, Option.isNone_some, Bool.false_eq_true, ite_false, grun_bind]
  rw [show n + 11 = (n + 10) + 1 from rfl,
    operand_local cx (n + 10) env x cell _ g hl hc (fun _ h => by cases h)]
  simp only []
  rw [show n + 10 = (n + 9) + 1 from rfl, selectOn.eq_def]
  simp only [optV, grun_bind]
  simp only [optV] at hf
  rw [hf]
  rfl

/-- **`isSome`'s body**, `s` holding an `Option[t]` of tag `tag`: it returns `tag == 1`. -/
theorem isSome_body {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (E : Env) (cell : Nat)
    (hE : E.lookup "s" = some cell) (hO : E.lookup "_Option_Some" = none) (hpk : E.pkg = stdPath)
    (hio : E.iota = none) (iv : Val) (tag : Nat) (G : St) (hc : G.cells[cell]? = some (optV t iv tag)) :
    (execStmts cx (n + 20) E isSomeBody).run.run G = (.error (.ret [.bool (.untyped .bool) ((tag : Int) == 1)]), G) := by
  unfold isSomeBody
  rw [show n + 20 = (n + 16) + 4 from rfl, execStmts_ret1 cx (n + 16) E _ _]
  rw [show n + 16 + 1 = (n + 16) + 1 from rfl, evalExpr_binary cx (n + 16) E "==" _ _ (by decide) (by decide) hio,
    grun_bind, show n + 16 = (n + 3) + 13 from rfl, evalExpr_optVariant h (n + 3) E "s" cell t iv tag hE G hc]
  simp only []
  rw [grun_bind, show n + 3 + 13 = (n + 10) + 6 from rfl,
    evalExpr_optTag h (n + 10) E "_Option_Some" 1 0 h.kSome (by decide) hpk hO (by decide) G]
  simp only []
  rw [show n + 10 + 6 = (n + 13) + 3 from rfl, binary_u8_eq]
  rfl

/-- `func() bool`, read in `std`'s file `1`. -/
theorem evalType_boolSig {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (g : St) :
    (evalType cx (n + 5) { pkg := stdPath, file := optFile p, tenv := [("T", t)] } (.funcType boolSig)).run.run g =
      (.ok (.func_ [] [.bool] false), g) := by
  have hB := evalType_boolStd h (n + 2) { pkg := stdPath, file := optFile p, tenv := [("T", t)] } g rfl
    (by simp [Env.lookup]) (by simp)
  rw [evalType.eq_def]
  simp only [boolSig, fieldTypes, List.flatMap_cons, List.flatMap_nil, List.map_nil, 
    List.append_nil, List.mapM_nil, grun_bind]
  simp [hB, id_pure]
  rfl

/-- The state after a method of `Option` of no parameter ran on receiver `ov`: its step, the
    method value's receiver and the body's. -/
def optCallSt (g : St) (k : Nat) (ov : Val) : St :=
  { g with steps := k, cells := (g.cells.push ov).push ov, types := (g.types.push ov.ty).push ov.ty }

/-- **`isSome` called** on an `Option[t]` of tag `tag`: one step, `tag == 1`. -/
theorem isSome_call {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (iv : Val) (tag : Nat) (g : St)
    (k : Nat) (hk : g.steps = k + 1) :
    (callBody cx (n + 30) ((optEnv (optFile p) t)) (isSomeMethod (optFile p)).sig (isSomeMethod (optFile p)).body (some ("s", optV t iv tag)) [] false).run.run g =
      (.ok [.bool .bool ((tag : Int) == 1)],
        { g with steps := k, cells := g.cells.push (optV t iv tag), types := g.types.push (optTy t) }) := by
  have hs : ("s" : String) ≠ "_" := by decide
  let E : Env := ((optEnv (optFile p) t)).push.bind "s" g.cells.size
  let G : St :=
    { g with steps := k, cells := g.cells.push (optV t iv tag), types := g.types.push (optV t iv tag).ty, defers := [] :: g.defers }
  have hb := isSome_body h (n + 9) t E g.cells.size (by simp [E, Env.lookup_bind _ _ _ _ hs])
    (by simp only [E]; rw [Env.lookup_bind _ _ _ _ hs, Env.lookup_push]; simp [optEnv, Env.lookup])
    ((env_bind_parts _ _ _).1) (by simp [E, Env.bind, Env.push, optEnv]) iv tag G (by simp [G])
  rw [show n + 9 + 20 = n + 20 + 9 from rfl] at hb
  have := callBody_bool h (n + 20) t "s" hs isSomeBody (optV t iv tag) g k hk _ _ G hb rfl
    (fun g' => convert_ubool cx (n + 27) _ g')
  rw [show (isSomeMethod (optFile p)).sig = boolSig from rfl, show (isSomeMethod (optFile p)).body = some isSomeBody from rfl, this]
  have hty : (optV t iv tag).ty = optTy t := rfl
  simp only [G, hty]

/-- **`x.m()`, `m` a method of `Option` of no parameter and result `bool`**, `x` a local
    holding an `Option[t]`: the method value's receiver saved, then the method's body run. -/
theorem optMeth_go {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {m : String} {me : Method}
    (hm : p.methods.get? ("Option." ++ m) = some me) (hr : me.ptr = false ∧ me.file = optFile p ∧ me.recvTParams = ["T"])
    (hnm : m ≠ "Value" ∧ m ≠ "_variant") (hsig : me.sig = boolSig) (n : Nat) (env : Env) (x : String) (cell : Nat)
    (t : Ty) (ws : List Val) (g : St) (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (.struct_ (optTy t) ws))
    (R : Val) (g2 : St)
    (hb : (callBody cx (n + 16) ((optEnv (optFile p) t)) me.sig me.body (some (me.recvName, .struct_ (optTy t) ws)) [] false).run.run
      { g with cells := g.cells.push (.struct_ (optTy t) ws), types := g.types.push (optTy t) } = (.ok [R], g2)) :
    (evalExpr cx (n + 20) env (.call (.selector (.ident x) m) [] false)).run.run g = (.ok R, g2) := by
  have hs := selectOn_optMeth h hm hr hnm n t ws (some ⟨cell, []⟩) (.func_ [] [.bool] false) g
    (fun g' => by rw [hsig, show n + 14 = (n + 9) + 5 from rfl]; exact evalType_boolSig h (n + 9) t g')
  rw [show n + 20 = (n + 12) + 8 from rfl,
    evalExpr_localMeth cx (n + 12) env x m cell _ g hl hc (fun _ h => by cases h) _ _ hs]
  apply bind_single_ok
  rw [show n + 12 + 6 = (n + 16) + 2 from rfl, callValue_optMeth h hm hr (n + 16) t _ g.cells.size ws _ (by simp)]
  exact hb

/-- **`x.isSome()`**, `x` a local holding an `Option[t]` of tag `tag`: `tag == 1`, two cells, one step. -/
theorem isSome_go {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (x : String) (cell : Nat)
    (t : Ty) (iv : Val) (tag : Nat) (g : St) (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (optV t iv tag))
    (k : Nat) (hk : g.steps = k + 1) :
    (evalExpr cx (n + 34) env (.call (.selector (.ident x) "isSome") [] false)).run.run g =
      (.ok (.bool .bool ((tag : Int) == 1)), optCallSt g k (optV t iv tag)) := by
  have hb := isSome_call h n t iv tag { g with cells := g.cells.push (optV t iv tag), types := g.types.push (optTy t) } k hk
  rw [show n + 30 = (n + 14) + 16 from rfl] at hb
  rw [show n + 34 = (n + 14) + 20 from rfl]
  exact optMeth_go (m := "isSome") h h.isSomeA ⟨rfl, rfl, rfl⟩ ⟨by decide, by decide⟩ rfl (n + 14) env x cell t _ g hl hc _ _ hb

/-- **`IsDefined` called** on an `Option[t]` of tag `tag`: two steps (its own, `isSome`'s), `tag == 1`. -/
theorem isDefined_call {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (iv : Val) (tag : Nat) (g : St)
    (k : Nat) (hk : g.steps = k + 2) :
    ∃ g', (callBody cx (n + 41) ((optEnv (optFile p) t)) (isDefinedMethod (optFile p)).sig (isDefinedMethod (optFile p)).body (some ("o", optV t iv tag)) [] false).run.run g =
      (.ok [.bool .bool ((tag : Int) == 1)], g') ∧ GFrame g g' ∧ g'.steps = k := by
  have ho : ("o" : String) ≠ "_" := by decide
  let E : Env := ((optEnv (optFile p) t)).push.bind "o" g.cells.size
  let G : St :=
    { g with steps := k + 1, cells := g.cells.push (optV t iv tag), types := g.types.push (optV t iv tag).ty, defers := [] :: g.defers }
  have hi := isSome_go h (n + 3) E "o" g.cells.size t iv tag G (by simp [E, Env.lookup_bind _ _ _ _ ho])
    (by simp [G]) k rfl
  have hb : (execStmts cx (n + 31 + 9) E isDefinedBody).run.run G =
      (.error (.ret [.bool .bool ((tag : Int) == 1)]), optCallSt G k (optV t iv tag)) := by
    unfold isDefinedBody
    rw [show n + 31 + 9 = (n + 36) + 4 from rfl, execStmts_ret1 cx (n + 36) E _ _,
      show n + 36 + 1 = (n + 3) + 34 from rfl, hi]
    rfl
  have := callBody_bool h (n + 31) t "o" ho isDefinedBody (optV t iv tag) g (k + 1) hk _ _ _ hb rfl
    (fun g' => convert_same cx (n + 39) _ g' rfl)
  refine ⟨_, by rw [show (isDefinedMethod (optFile p)).sig = boolSig from rfl, show (isDefinedMethod (optFile p)).body = some isDefinedBody from rfl]; exact this, ?_, rfl⟩
  have h1 : GFrame g { G with defers := g.defers } :=
    gframe_trans (gframe_push g _ _) (gframe_refl' _ (k + 1) (by simp; omega))
  have h2 : GFrame { G with defers := g.defers } { optCallSt G k (optV t iv tag) with defers := g.defers } := by
    simp only [optCallSt]
    exact gframe_trans (gframe_push _ _ _) (gframe_trans (gframe_push _ _ _) (gframe_refl' _ k (by simp [G])))
  exact gframe_trans h1 h2

/-- **`x.IsDefined()`**, `x` a local holding an `Option[t]` of tag `tag`: `tag == 1`, two steps. -/
theorem isDefined_go {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (env : Env) (x : String) (cell : Nat)
    (t : Ty) (iv : Val) (tag : Nat) (g : St) (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (optV t iv tag))
    (k : Nat) (hk : g.steps = k + 2) :
    ∃ g', (evalExpr cx (n + 45) env (.call (.selector (.ident x) "IsDefined") [] false)).run.run g =
      (.ok (.bool .bool ((tag : Int) == 1)), g') ∧ GFrame g g' ∧ g'.steps = k := by
  obtain ⟨g', hb, hf, hs⟩ := isDefined_call h n t iv tag
    { g with cells := g.cells.push (optV t iv tag), types := g.types.push (optTy t) } k hk
  rw [show n + 41 = (n + 25) + 16 from rfl] at hb
  refine ⟨g', ?_, gframe_trans (gframe_push g _ _) hf, hs⟩
  rw [show n + 45 = (n + 25) + 20 from rfl]
  exact optMeth_go (m := "IsDefined") h h.isDefA ⟨rfl, rfl, rfl⟩ ⟨by decide, by decide⟩ rfl (n + 25) env x cell t _ g hl hc _ _ hb

/-- **`x.F`, `x` a local** holding a struct with field `F` (`field?`): the field, at `x`'s cell. -/
theorem operand_selLocal (cx : Ctx) (n : Nat) (env : Env) (x : String) (cell : Nat) (t0 : Ty) (ws : List Val) (g : St)
    (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (.struct_ t0 ws))
    (F : String) (w : Val) (i : Nat) (ty : Ty)
    (hf : (field? cx (n + 10) (.struct_ t0 ws) F).run.run g = (.ok (some (w, i, ty)), g)) :
    (operand cx (n + 11) env (.selector (.ident x) F)).run.run g = (.ok (w, some ⟨cell, [i]⟩), g) := by
  have hq : (env.lookup x).isNone = false := by simp [hl]
  rw [show n + 11 = (n + 10) + 1 from rfl, operand.eq_def]
  simp only
  simp only [hq, Bool.false_eq_true, ite_false]
  rw [grun_bind, operand_local cx (n + 9) env x cell _ g hl hc (fun _ h => by cases h)]
  simp only []
  rw [grun_bind, hf]
  rfl

/-- `Option[t]`'s field `Value`. -/
theorem field_optValue {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (t : Ty) (iv : Val) (tag : Nat) (g : St) :
    (field? cx (n + 9) (optV t iv tag) "Value").run.run g = (.ok (some (.struct_ (immTy t) [iv], 0, immTy t)), g) := by
  rw [show n + 9 = (n + 8) + 1 from rfl, field?.eq_def]
  simp only [optV, grun_bind, show n + 8 = (n + 1) + 7 from rfl, underlying_opt h (n + 1) t g]
  simp [optFieldTys, List.findIdx?_cons]
  rfl

/-- `Tuple[a, b]`'s fields `V1` and `V2`. -/
theorem field_tup {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) (n : Nat) (a b : Ty) (wa wb : Val) (j : Nat) (hj : j < 2)
    (g : St) :
    (field? cx (n + 9) (.struct_ (stdTy "Tuple" [a, b]) [.struct_ (immTy a) [wa], .struct_ (immTy b) [wb]])
        ("V" ++ toString (j + 1))).run.run g =
      (.ok (some (if j = 0 then (.struct_ (immTy a) [wa], 0, immTy a) else (.struct_ (immTy b) [wb], 1, immTy b))), g) := by
  rw [show n + 9 = (n + 8) + 1 from rfl, field?.eq_def]
  simp only [grun_bind, show n + 8 = (n + 1) + 7 from rfl, underlying_tuple h (n + 1) a b g]
  rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl
  · simp [tupFieldTys, List.findIdx?_cons]; rfl
  · simp [tupFieldTys, List.findIdx?_cons]; rfl

/-- **`x.F.Get()`, `x` a local** holding a struct whose field `F` is `Immutable[t]{value: w}`:
    `w`, one step, two cells. -/
theorem localGet_go {cx : Ctx} {p : PkgCtx} (hs : StdOK cx p) (n : Nat) (env : Env) (x : String) (cell : Nat)
    (t0 : Ty) (ws : List Val) (g : St) (hl : env.lookup x = some cell) (hc : g.cells[cell]? = some (.struct_ t0 ws))
    (F : String) (t : Ty) (w : Val) (i : Nat) (ty : Ty)
    (hf : (field? cx (n + 12) (.struct_ t0 ws) F).run.run g = (.ok (some (.struct_ (immTy t) [w], i, ty)), g))
    (k : Nat) (hk : g.steps = k + 1) (hwt : w.ty = t) (hw : w.materializeTyped = w) (hres : w.results = [w]) :
    (evalExpr cx (n + 17) env (.call (.selector (.selector (.ident x) F) "Get") [] false)).run.run g =
      (.ok w, getSt g k (.struct_ (immTy t) [w]) (immTy t)) := by
  have hop := operand_selLocal cx (n + 2) env x cell t0 ws g hl hc F _ i ty hf
  have hc' : evalExpr cx (n + 17) env (.call (.selector (.selector (.ident x) F) "Get") [] false) =
      (do Val.single (← evalCall cx (n + 16) env (.selector (.selector (.ident x) F) "Get") [] false)) := by
    rw [evalExpr]
  rw [hc']
  apply bind_single_ok
  exact evalCall_get hs n env _ (fun _ h => by cases h) t w _ g g k hk hop hwt hw hres

/-! ## An extractor's prefix (`pats_correct`, GoCore's half) -/

section Pre
variable (cx : Ctx)

/-- `y := le` followed by `rest`. -/
theorem execStmts_define (M : Nat) (env : Env) (y : String) (le : Expr) (rest : List Stmt) (g g' : St) (w : Val)
    (hy : y ≠ "_") (hcur : (env.scopes.headD []).lookup y = none) (hta : ∀ x te, le ≠ .typeAssert x te)
    (hix : ∀ x i, le ≠ .index x [i]) (hr : (evalExpr cx (M + 70) env le).run.run g = (.ok w, g'))
    (hw : w.results = [w]) :
    (execStmts cx (M + 74) env (defineS y le :: rest)).run.run g =
      (execStmts cx (M + 74) (env.bind y g'.cells.size) rest).run.run (declG w g') := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 69) + 4 from rfl, defineS,
    execStmt_define cx (M + 69) env y le g g' w hy hcur hta hix hr hw]

/-- `_ = v`, `v` a local: nothing changes. -/
theorem execStmts_blank (M : Nat) (env : Env) (v : String) (cell : Nat) (w : Val) (rest : List Stmt) (g : St)
    (hl : env.lookup v = some cell) (hc : g.cells[cell]? = some w) (hp : ∀ what, w ≠ .poison what)
    (hres : w.results = [w]) (hv : v ≠ "_") :
    (execStmts cx (M + 74) env (.assign "=" [.ident "_"] [.ident v] :: rest)).run.run g =
      (execStmts cx (M + 74) env rest).run.run g := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons]
  have : (execStmt cx (M + 73) env (.assign "=" [.ident "_"] [.ident v])).run.run g = (.ok env, g) := by
    rw [execStmt]
    show (assign cx (M + 72) env "=" [.ident "_"] [.ident v]).run.run g = _
    rw [show M + 72 = (M + 71) + 1 from rfl, assign]
    simp only [show ("=" == ":=") = false from rfl, Bool.false_eq_true, ite_false]
    simp only [show ("=" == "=") = true from rfl, ite_true, grun_bind, run_pureM, List.length_singleton]
    simp only [List.mapM_cons, List.mapM_nil, grun_bind, run_pureM]
    rw [show M + 71 = (M + 70) + 1 from rfl, rhsValues_one cx (M + 70) env (.ident v) (fun _ _ h => by cases h)
      (fun _ _ h => by cases h), show M + 70 = (M + 69) + 1 from rfl, evalExpr_local cx (M + 69) env v cell w g hl hc hp hv]
    simp only [hres, List.length_singleton, bne_self_eq_false, Bool.false_eq_true, ite_false, List.zip_cons_cons,
      List.zip_nil_right, List.forIn_cons, List.forIn_nil, grun_bind, run_pureM]
  rw [this]

end Pre

/-- The component an extractor's binder reads of the payload `pv`: `pv` itself for a case of
    one field, the `m`-th `Immutable`'s value of a pair. -/
def pairComp (one : Bool) (pv : Val) (m : Nat) : Val :=
  if one then pv else
  match pv with
  | .struct_ _ ws => match ws[m]? with
    | some (.struct_ _ [w]) => w
    | _ => pv
  | _ => pv

/-- A temporary bound to a cell, no local named like it: the state relation kept. -/
theorem inv3_tmpBind {cx : Ctx} {P : String} {sg : Sigs} {κ : String → Option Kind} {c : Spec.Core} {g : St}
    {env : Env} (hi : Inv3 cx P sg κ c g env) (t : String) (ht : isTmp t = true) (hκ : κ t = none) (cl : Nat) :
    Inv3 cx P sg κ c g (env.bind t cl) := by
  have hy : t ≠ "_" := by intro e; subst e; simp [isTmp] at ht
  have hyt : t ≠ "true" := by intro e; subst e; simp [isTmp] at ht
  have hyf : t ≠ "false" := by intro e; subst e; simp [isTmp] at ht
  refine ⟨⟨?_, hi.inv.out, predeclared_bind hi.inv.pre _ _ hy hyt hyf⟩,
    (env_bind_parts env _ _).1.trans hi.pkg, (env_bind_parts env _ _).2.trans hi.tenv, ?_, hi.globals,
    hi.sync, fun S fs hs => (importOf_bind cx env _ _ "std").trans (hi.std S fs hs),
    fun hm => (importOf_bind cx env _ _ "fmt").trans (hi.fmt hm)⟩
  · intro x k hk
    have hxt : x ≠ t := by intro he; subst he; rw [hκ] at hk; cases hk
    obtain ⟨b, cell, v, w', hb, hv, hcell, hw', rest⟩ := hi.inv.loc x k hk
    exact ⟨b, cell, v, w', hb, hv, by rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxt, ite_false]; exact hcell,
      hw', rest⟩
  · intro x hx
    obtain ⟨h1, h2⟩ := hi.closed x hx
    refine ⟨h1, fun hxt' => ?_⟩
    have hxt : x ≠ t := by intro he; rw [he, ht] at hxt'; cases hxt'
    rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxt, ite_false]; exact h2 hxt'

/-- After a temporary's `:=`: the state relation, a temporary no local is named like. -/
theorem inv3_tmpN {cx : Ctx} {P : String} {sg : Sigs} {κ : String → Option Kind} {c : Spec.Core} {g : St}
    {env : Env} (hi : Inv3 cx P sg κ c g env) (t : String) (ht : isTmp t = true) (hκ : κ t = none) (w : Val) :
    Inv3 cx P sg κ c (declG w g) (env.bind t g.cells.size) :=
  inv3_tmpBind (inv3_frame hi (sframe_mk (pre_refl _) rfl rfl rfl) (gframe_push _ _ _)) t ht hκ _

theorem env_bind_file (env : Env) (x : String) (c : Nat) : (env.bind x c).file = env.file ∧ (env.bind x c).iota = env.iota := by
  unfold Env.bind; split
  · exact ⟨rfl, rfl⟩
  · split <;> exact ⟨rfl, rfl⟩

theorem headD_bind (env : Env) (x : String) (c : Nat) (hx : x ≠ "_") (y : String) :
    ((env.bind x c).scopes.headD []).lookup y = if y = x then some c else (env.scopes.headD []).lookup y := by
  unfold Env.bind
  have : (x == "_") = false := by simpa using hx
  rw [this]; simp only [Bool.false_eq_true, ite_false]
  split <;> rename_i h
  · simp only [List.headD, h, List.lookup]
    by_cases hy : y = x
    · simp [hy]
    · have : (y == x) = false := by simpa using hy
      simp [hy, this]
  · simp only [List.headD, h, List.lookup]
    by_cases hy : y = x
    · simp [hy]
    · have : (y == x) = false := by simpa using hy
      simp [hy, this]

theorem binderTmp_isTmp (x : String) : isTmp (binderTmp x) = true := by
  simp [isTmp, binderTmp, String.toList_append]

theorem binderTmp_inj {x y : String} (h : binderTmp x = binderTmp y) : x = y := by
  unfold binderTmp at h
  have h2 := congrArg String.toList h
  simp only [String.toList_append, List.append_cancel_left_eq] at h2
  exact String.toList_inj.mp h2

theorem mem_bindTmps {x : String} : ∀ {bs : List (Option String)}, some x ∈ bs → binderTmp x ∈ bindTmps bs
  | [], h => by simp at h
  | none :: bs, h => by simp only [bindTmps]; exact mem_bindTmps (by simpa using h)
  | some y :: bs, h => by
    simp only [bindTmps, List.mem_cons]
    rcases List.mem_cons.mp h with h | h
    · cases h; exact .inl rfl
    · exact .inr (mem_bindTmps h)

theorem bindTmps_mem {z : String} : ∀ {bs : List (Option String)}, z ∈ bindTmps bs → ∃ x, some x ∈ bs ∧ z = binderTmp x
  | [], h => by simp [bindTmps] at h
  | none :: bs, h => by
    simp only [bindTmps] at h
    obtain ⟨x, hx, rfl⟩ := bindTmps_mem h
    exact ⟨x, List.mem_cons_of_mem _ hx, rfl⟩
  | some y :: bs, h => by
    simp only [bindTmps, List.mem_cons] at h
    rcases h with rfl | h
    · exact ⟨y, List.mem_cons_self .., rfl⟩
    · obtain ⟨x, hx, rfl⟩ := bindTmps_mem h
      exact ⟨x, List.mem_cons_of_mem _ hx, rfl⟩

theorem bindTmps_nodup : ∀ {bs : List (Option String)}, (bs.filterMap id).Nodup → (bindTmps bs).Nodup
  | [], _ => by simp [bindTmps]
  | none :: bs, h => by simp only [bindTmps]; exact bindTmps_nodup (by simpa using h)
  | some y :: bs, h => by
    simp only [List.filterMap_cons, id, List.nodup_cons] at h
    simp only [bindTmps, List.nodup_cons]
    refine ⟨fun hm => h.1 ?_, bindTmps_nodup h.2⟩
    obtain ⟨x, hx, he⟩ := bindTmps_mem hm
    rw [binderTmp_inj he]
    exact List.mem_filterMap.mpr ⟨some x, hx, rfl⟩

theorem gframe_newGetSt' (g : St) (k : Nat) (hk : k ≤ g.steps) (w : Val) (t : Ty) :
    GFrame g (getSt g k w t) :=
  gframe_trans (gframe_push g w t) (gframe_trans (gframe_push _ w t) (gframe_refl' _ k (by simp; omega)))

/-- The payload's reads: one field's value itself, or a pair of `Immutable`s of plain values. -/
def PayOK (one : Bool) (pv : Val) : Prop :=
  if one then (∃ t, Plain pv t) ∧ defaultVal pv = pv
  else ∃ a b wa wb, pv = .struct_ (stdTy "Tuple" [a, b]) [.struct_ (immTy a) [wa], .struct_ (immTy b) [wb]] ∧
    Plain wa a ∧ Plain wb b ∧ defaultVal wa = wa ∧ defaultVal wb = wb

/-- **An extractor's binders' reads** (`_tmp_x := ..`), from `v` holding the payload `pv`. -/
theorem fieldReads_go {cx : Ctx} {p : PkgCtx} (h : StdOptOK cx p) {P : String} {sg : Sigs} {κ : String → Option Kind}
    (M : Nat) (v : String) (hv_ : v ≠ "_") (one : Bool) (pv : Val) (hpv : PayOK one pv) :
    ∀ (bs : List (Option String)) (j : Nat) (env : Env) (c : Spec.Core) (g : St) (rest : List Stmt) (k cv : Nat),
    (∀ x ∈ bs.filterMap id, v ≠ binderTmp x) → (bs.filterMap id).Nodup → (one = false → j + bs.length ≤ 2) →
    Inv3 cx P sg κ c g env → (∀ y ∈ bindTmps bs, κ y = none) →
    env.lookup v = some cv → g.cells[cv]? = some pv →
    (∀ y ∈ bindTmps bs, (env.scopes.headD []).lookup y = none) →
    g.steps = k + (if one then 0 else (bs.filterMap id).length) →
    ∃ env' g', (execStmts cx (M + 74) env (fieldReads v one bs j ++ rest)).run.run g =
        (execStmts cx (M + 74) env' rest).run.run g' ∧ GFrame g g' ∧ g'.steps = k ∧ Inv3 cx P sg κ c g' env' ∧
      env'.file = env.file ∧ env'.iota = env.iota ∧
      (∀ y, y ∉ bindTmps bs → env'.lookup y = env.lookup y) ∧
      (∀ x m, bs[m]? = some (some x) → ∃ cl, env'.lookup (binderTmp x) = some cl ∧
        g'.cells[cl]? = some (pairComp one pv (j + m)))
  | [], j, env, c, g, rest, k, cv, _, _, _, hi, _, _, _, _, hk => by
    refine ⟨env, g, rfl, gframe_refl _, by simpa using hk, hi, rfl, rfl, fun _ _ => rfl, fun x m h => by simp at h⟩
  | none :: bs, j, env, c, g, rest, k, cv, hvx, hnd, hl2, hi, hκ, hlv, hcv, hfr, hk => by
    obtain ⟨env', g', hrun, hf, hs, hi', hfile, hio, hsame, hb⟩ :=
      fieldReads_go h M v hv_ one pv hpv bs (j + 1) env c g rest k cv (by simpa using hvx) (by simpa using hnd)
        (fun h1 => by have := hl2 h1; simp at this; omega) hi (by simpa [bindTmps] using hκ) hlv hcv
        (by simpa [bindTmps] using hfr) (by simpa using hk)
    refine ⟨env', g', by simpa [fieldReads] using hrun, hf, hs, hi', hfile, hio, fun y hy => hsame y (by simpa [bindTmps] using hy),
      fun x m hm => ?_⟩
    cases m with
    | zero => simp at hm
    | succ m =>
      obtain ⟨cl, h1, h2⟩ := hb x m (by simpa using hm)
      exact ⟨cl, h1, by rw [show j + (m + 1) = j + 1 + m by omega]; exact h2⟩
  | some x :: bs, j, env, c, g, rest, k, cv, hvx, hnd, hl2, hi, hκ, hlv, hcv, hfr, hk => by
    have hbx : binderTmp x ≠ "_" := by intro e; have := binderTmp_isTmp x; rw [e] at this; simp [isTmp] at this
    -- The read: `v` or `v.Vj.Get()`.
    have hread : ∃ w g1, (evalExpr cx (M + 70) env (if one then .ident v else pairGetE v j)).run.run g = (.ok w, g1) ∧
        GFrame g g1 ∧ g1.steps + (if one then 0 else 1) = g.steps ∧ w = pairComp one pv j ∧ w.results = [w] ∧
        defaultVal w = w := by
      cases one with
      | true =>
        simp only [PayOK, ite_true] at hpv
        obtain ⟨⟨t, hpl⟩, hdv⟩ := hpv
        refine ⟨pv, g, ?_, gframe_refl _, by simp, by simp [pairComp], hpl.res, hdv⟩
        simp only [ite_true]
        exact evalExpr_local cx (M + 69) env v cv pv g hlv hcv hpl.np hv_
      | false =>
        simp only [PayOK, Bool.false_eq_true, ite_false] at hpv
        obtain ⟨a, b, wa, wb, rfl, hpa, hpb, hda, hdb⟩ := hpv
        have hj : j < 2 := by have := hl2 rfl; simp at this; omega
        obtain ⟨k1, hk1⟩ : ∃ k1, g.steps = k1 + 1 := ⟨g.steps - 1, by simp at hk; omega⟩
        rcases (by omega : j = 0 ∨ j = 1) with rfl | rfl
        · have hf := field_tup h (M + 56) a b wa wb 0 (by decide) g
          simp only [ite_true] at hf
          refine ⟨wa, _, localGet_go h.toStdOK (M + 53) env v cv _ _ g hlv hcv _ a wa 0 _ hf k1 hk1 hpa.ty hpa.mat hpa.res,
            gframe_newGetSt' g k1 (by omega) _ _, by simp [getSt]; omega, by simp [pairComp], hpa.res, hda⟩
        · have hf := field_tup h (M + 56) a b wa wb 1 (by decide) g
          simp only [show (1 : Nat) ≠ 0 from by decide, ite_false] at hf
          refine ⟨wb, _, localGet_go h.toStdOK (M + 53) env v cv _ _ g hlv hcv _ b wb 1 _ hf k1 hk1 hpb.ty hpb.mat hpb.res,
            gframe_newGetSt' g k1 (by omega) _ _, by simp [getSt]; omega, by simp [pairComp], hpb.res, hdb⟩
    obtain ⟨w, g1, hr, hf1, hs1, hwv, hres, hdw⟩ := hread
    have hcur : (env.scopes.headD []).lookup (binderTmp x) = none := hfr _ (by simp [bindTmps])
    have hdef := execStmts_define cx M env (binderTmp x) _ (fieldReads v one bs (j + 1) ++ rest) g g1 w hbx hcur
      (by cases one <;> simp [pairGetE]) (by cases one <;> simp [pairGetE]) hr hres
    let env1 := env.bind (binderTmp x) g1.cells.size
    have hi1 : Inv3 cx P sg κ c (declG w g1) env1 :=
      inv3_tmpN (inv3_frame hi (sframe_refl _) hf1) _ (binderTmp_isTmp x) (hκ _ (by simp [bindTmps])) w
    have hlv1 : env1.lookup v = some cv := by
      simp only [env1]; rw [Env.lookup_bind _ _ _ _ hbx]; simp [hvx x (by simp), hlv]
    have hcv1 : (declG w g1).cells[cv]? = some pv := pre_get (pre_push _ _) (pre_get hf1.1 hcv)
    simp only [List.filterMap_cons, id, List.nodup_cons] at hnd
    have hnotin : binderTmp x ∉ bindTmps bs := fun hm => by
      obtain ⟨y, hy, he⟩ := bindTmps_mem hm
      rw [binderTmp_inj he] at hnd
      exact hnd.1 (List.mem_filterMap.mpr ⟨some y, hy, rfl⟩)
    obtain ⟨env', g', hrun, hf, hs, hi', hfile, hio, hsame, hb⟩ :=
      fieldReads_go h M v hv_ one pv hpv bs (j + 1) env1 c (declG w g1) rest k cv
        (fun y hy => hvx y (by simp [hy])) hnd.2
        (fun h1 => by have := hl2 h1; simp at this; omega) hi1 (fun y hy => hκ y (by simp [bindTmps, hy])) hlv1 hcv1
        (fun y hy => by
          rw [headD_bind _ _ _ hbx]
          have : y ≠ binderTmp x := fun e => hnotin (e ▸ hy)
          simp only [this, ite_false]
          exact hfr y (by simp [bindTmps, hy]))
        (by
          simp only [declG]
          cases one <;> simp at hk hs1 ⊢ <;> omega)
    refine ⟨env', g', ?_, gframe_trans hf1 (gframe_trans (gframe_push _ _ _) hf), hs, hi',
      by rw [hfile]; exact (env_bind_file _ _ _).1, by rw [hio]; exact (env_bind_file _ _ _).2,
      fun y hy => ?_, fun x' m hm => ?_⟩
    · simp only [fieldReads, List.cons_append]
      rw [hdef]; exact hrun
    · have hyx : y ≠ binderTmp x := fun e => hy (by simp [bindTmps, e])
      rw [hsame y (fun h' => hy (by simp [bindTmps, h'])), Env.lookup_bind _ _ _ _ hbx]
      simp [hyx]
    · cases m with
      | zero =>
        simp only [List.getElem?_cons_zero, Option.some.injEq] at hm
        subst hm
        refine ⟨g1.cells.size, ?_, ?_⟩
        · rw [hsame _ hnotin, Env.lookup_bind _ _ _ _ hbx]; simp
        · have : (declG w g1).cells[g1.cells.size]? = some w := by simp [declG, hdw]
          rw [pre_get hf.1 this, hwv]; simp
      | succ m =>
        obtain ⟨cl, h1, h2⟩ := hb x' m (by simpa using hm)
        exact ⟨cl, h1, by rw [show j + (m + 1) = j + 1 + m by omega]; exact h2⟩

/-- **The GoCore steps of an extractor's prefix**: `Unapply`'s; for a case with fields also
    `IsDefined`'s two, `Value.Get`'s one and one per binder of a pair's field. -/
def armCost (fl : List (String × BKind)) (bs : List (Option String)) (hit : Bool) : Nat :=
  if fl.isEmpty then 1 else unapplyU fl hit + 3 + (if fl.length == 1 then 0 else (bs.filterMap id).length)

theorem defaultVal_baseGo {b : BKind} {v : Spec.Val} (h : BVal b v) : defaultVal (baseGo v) = baseGo v := by
  obtain ⟨hk, -⟩ := h
  cases v <;> simp [valKind] at hk <;> rfl

theorem defaultVal_zero (b : BKind) : defaultVal b.zero = b.zero := by cases b <;> rfl

theorem plain_zero (b : BKind) : Plain b.zero (bTy b) := by
  cases b <;> exact ⟨rfl, rfl, rfl, (fun _ h => by cases h), rfl⟩

theorem payOK_hit {fl : List (String × BKind)} (hfl : PayloadOK fl) {fs : List Spec.Val} (hb : BVals fl fs) :
    PayOK (fl.length == 1) (payloadV fl fs) := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    have hv := bvals_get hb 0 F b rfl
    simp only [PayOK, List.length_singleton, beq_self_eq_true, ite_true, payloadV]
    exact ⟨⟨_, plain_baseGo hv⟩, defaultVal_baseGo hv⟩
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    have h1 := bvals_get hb 0 F1 b1 rfl
    have h2 := bvals_get hb 1 F2 b2 rfl
    simp only [PayOK, List.length_cons, List.length_nil, show (0 + 1 + 1 == 1) = false from rfl, Bool.false_eq_true,
      ite_false, payloadV, payloadTy]
    exact ⟨_, _, _, _, rfl, plain_baseGo h1, plain_baseGo h2, defaultVal_baseGo h1, defaultVal_baseGo h2⟩

theorem payOK_miss {fl : List (String × BKind)} (hfl : PayloadOK fl) : PayOK (fl.length == 1) (payloadZ fl) := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    simp only [PayOK, List.length_singleton, beq_self_eq_true, ite_true, payloadZ]
    exact ⟨⟨_, plain_zero b⟩, defaultVal_zero b⟩
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    simp only [PayOK, List.length_cons, List.length_nil, show (0 + 1 + 1 == 1) = false from rfl, Bool.false_eq_true,
      ite_false, payloadZ, payloadTy]
    exact ⟨_, _, _, _, rfl, plain_zero b1, plain_zero b2, defaultVal_zero b1, defaultVal_zero b2⟩

theorem pairComp_hit {fl : List (String × BKind)} (hfl : PayloadOK fl) (fs : List Spec.Val) (m : Nat)
    (hm : m < fl.length) : pairComp (fl.length == 1) (payloadV fl fs) m = baseGo (fs.getD m .unit) := by
  rcases hfl with hfl | hfl
  · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
    simp at hm; subst hm
    simp [pairComp, payloadV]
  · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
      match fl, hfl with
      | [x, y], _ => exact ⟨x, y, rfl⟩
    simp at hm
    rcases (by omega : m = 0 ∨ m = 1) with rfl | rfl <;> simp [pairComp, payloadV]

theorem binderTmp_ne_tmpName {x : String} (hx : binderOK x = true) (k : Nat) : binderTmp x ≠ tmpName k := by
  intro h
  unfold binderTmp tmpName at h
  have h2 := congrArg String.toList h
  simp only [String.toList_append, List.append_cancel_left_eq] at h2
  unfold binderOK at hx
  have hd : ∀ c ∈ (toString (k + 1)).toList, c.isDigit := by
    intro c hc
    simp only [toString, Nat.repr] at hc
    exact Nat.isDigit_of_mem_toDigits (b := 10) (n := k + 1) (by decide) (by decide) (by simpa using hc)
  cases hxl : x.toList with
  | nil => simp [hxl] at hx
  | cons c cs =>
    simp only [hxl, Bool.and_eq_true] at hx
    have := hd c (by rw [← h2, hxl]; simp)
    simp only [Char.isLower, Char.isDigit, Bool.and_eq_true, decide_eq_true_eq, UInt32.le_iff_toNat_le] at hx this
    have : 'a'.val.toNat = 97 := rfl
    have : 'z'.val.toNat = 122 := rfl
    have : '0'.val.toNat = 48 := rfl
    have : '9'.val.toNat = 57 := rfl
    omega

/-- A Go value related to a galaspec value of a sealed kind is the struct of a case value. -/
theorem kv_sealed_inv {T : String} {cs : Cases} {sv : Spec.Val} {w : Val} (h : KV (.sealed_ T cs) sv w) :
    ∃ T' C fs ws, sv = .sealed T' C fs ∧ w = .struct_ (.named "main" T []) ws := by
  cases sv <;> cases w <;> simp_all [KV]

/-- What `Unapply` returns for a case with fields: an `Option` of the payload and its tag. -/
def optParts (fl : List (String × BKind)) : Option (List Spec.Val) → Val × Nat
  | some fs => (payloadV fl fs, 1)
  | none => (payloadZ fl, 0)

theorem unapplyVal_parts {fl : List (String × BKind)} (hne : fl.isEmpty = false) (r : Option (List Spec.Val)) :
    unapplyVal fl r = optV (payloadTy fl) (optParts fl r).1 (optParts fl r).2 := by
  cases r <;> simp [unapplyVal, hne, optParts]

theorem optParts_tag (fl : List (String × BKind)) (r : Option (List Spec.Val)) :
    (((optParts fl r).2 : Int) == 1) = r.isSome := by
  cases r <;> rfl

theorem plain_parts {fl : List (String × BKind)} (hfl : PayloadOK fl) {r : Option (List Spec.Val)}
    (hr : ∀ fs, r = some fs → BVals fl fs) : Plain (optParts fl r).1 (payloadTy fl) := by
  cases r with
  | some fs => exact plain_payload hfl (hr fs rfl)
  | none =>
    rcases hfl with hfl | hfl
    · obtain ⟨⟨F, b⟩, rfl⟩ : ∃ x, fl = [x] := List.length_eq_one_iff.mp hfl
      exact plain_zero b
    · obtain ⟨⟨F1, b1⟩, ⟨F2, b2⟩, rfl⟩ : ∃ x y, fl = [x, y] := by
        match fl, hfl with
        | [x, y], _ => exact ⟨x, y, rfl⟩
      exact ⟨rfl, rfl, rfl, (fun _ h => by cases h), rfl⟩

theorem payOK_parts {fl : List (String × BKind)} (hfl : PayloadOK fl) {r : Option (List Spec.Val)}
    (hr : ∀ fs, r = some fs → BVals fl fs) : PayOK (fl.length == 1) (optParts fl r).1 := by
  cases r with
  | some fs => exact payOK_hit hfl (hr fs rfl)
  | none => exact payOK_miss hfl

/-- A value of sealed type `T` (`KV`): of a case of the table, its fields `BVals`. -/
theorem caseMatch_bvals {T : String} {cs : Cases} {sv : Spec.Val} {w : Val} (hkv : KV (.sealed_ T cs) sv w)
    {C : String} {tag : Nat} {fl : List (String × BKind)} (hl : cs.lookup C = some (tag, fl)) :
    ∀ fs, caseMatch C sv = some fs → BVals fl fs := by
  intro fs hfs
  obtain ⟨T', C', fs', ws, rfl, rfl⟩ := kv_sealed_inv hkv
  obtain ⟨-, -, t', fl', hlk', hbv', -⟩ := hkv
  simp only [caseMatch] at hfs
  split at hfs
  · rename_i hc
    subst hc; cases hfs
    rw [hl] at hlk'; cases hlk'; exact hbv'
  · cases hfs

/-- **`pats_correct`, GoCore's half: an extractor's prefix**, `_subj` holding the Go value of
    a galaspec value `sv` of sealed type `T`: GoCore runs it in exactly `armCost` steps, binding
    only its temporaries; its test temporary holds whether `sv` is of case `C`
    (`caseMatch C sv`, what galaspec's `matchPat` branches on), and when it is, each binder's
    temporary the Go value of the binder's field. -/
theorem armPre_go {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    {fl : List (String × BKind)} (hu : UnapplyOK cx pm T C cs tag fl) {P : String} {sg : Sigs}
    {κ : String → Option Kind} (bs : List (Option String)) (hbl : bs.length = fl.length)
    (hbn : (bs.filterMap id).Nodup) (hbok : ∀ x ∈ bs.filterMap id, binderOK x = true)
    (i M : Nat) (env : Env) (c : Spec.Core) (g : St) (rest : List Stmt)
    (hi : Inv3 cx P sg κ c g env) (hp : env.pkg = "main") (hlC : env.lookup C = none)
    (hfresh : env.scopes.headD [] = []) (hκ : ∀ y ∈ armTmps i fl bs, κ y = none)
    (scell : Nat) (hsub : env.lookup subjName = some scell) (sv : Spec.Val) (w : Val)
    (hkv : KV (.sealed_ T cs) sv w) (hc : g.cells[scell]? = some w)
    (j : Nat) (hj : g.steps = j + armCost fl bs (caseMatch C sv).isSome) :
    ∃ env' g', (execStmts cx (M + 74) env (armPre i C fl bs ++ rest)).run.run g =
        (execStmts cx (M + 74) env' rest).run.run g' ∧
      GFrame g g' ∧ g'.steps = j ∧ Inv3 cx P sg κ c g' env' ∧ env'.file = env.file ∧ env'.iota = env.iota ∧
      (∀ y, y ∉ armTmps i fl bs → env'.lookup y = env.lookup y) ∧
      (∃ cl, env'.lookup (tmpName (if fl.isEmpty then i else i + 1)) = some cl ∧
        g'.cells[cl]? = some (.bool .bool (caseMatch C sv).isSome)) ∧
      (∀ fs, caseMatch C sv = some fs → ∀ x m, bs[m]? = some (some x) → ∃ cl,
        env'.lookup (binderTmp x) = some cl ∧ g'.cells[cl]? = some (baseGo (fs.getD m .unit))) := by
  have hsn : subjName ≠ "_" := by decide
  have hsc : sg.S = sg.S := rfl
  have hnu := tmpName_ne_us i
  have hfrNone : ∀ y, (env.scopes.headD []).lookup y = none := fun y => by rw [hfresh]; rfl
  by_cases hfe : fl.isEmpty = true
  · -- A case of no field: `_tmp_a := C{}.Unapply(_subj)`.
    have hfl : fl = [] := List.isEmpty_iff.mp hfe
    subst hfl
    have hbs : bs = [] := List.length_eq_zero_iff.mp (by simpa using hbl)
    subst hbs
    have hcost : armCost [] [] (caseMatch C sv).isSome = unapplyU [] (caseMatch C sv).isSome := by
      simp [armCost, unapplyU]
    rw [hcost] at hj
    obtain ⟨gU, hU, hfU, hsU⟩ := unapply_local h hT hnd hu M env hp hlC hi.tenv subjName scell hsub hsn sv w hkv g hc j hj
    have hval : unapplyVal [] (caseMatch C sv) = .bool .bool (caseMatch C sv).isSome := by simp [unapplyVal]
    rw [hval] at hU
    have hdef := execStmts_define cx M env (tmpName i) (unapplyE C) rest g gU _ hnu (hfrNone _)
      (fun _ _ h => by cases h) (fun _ _ h => by cases h) hU rfl
    refine ⟨_, _, by rw [show armPre i C [] [] ++ rest = defineS (tmpName i) (unapplyE C) :: rest from rfl]; exact hdef, gframe_trans hfU (gframe_push _ _ _), by simp [hsU],
      inv3_tmpN (inv3_frame hi (sframe_refl _) hfU) _ (isTmp_tmpName i) (hκ _ (by simp [armTmps])) _,
      (env_bind_file _ _ _).1, (env_bind_file _ _ _).2, fun y hy => ?_, ⟨gU.cells.size, ?_, ?_⟩, fun fs _ x m hm => by simp at hm⟩
    · have : y ≠ tmpName i := fun e => hy (by simp [armTmps, e])
      rw [Env.lookup_bind _ _ _ _ hnu]; simp [this]
    · simp [Env.lookup_bind _ _ _ _ hnu]
    · simp; rfl
  · -- A case with fields.
    have hne : fl.isEmpty = false := by simpa using hfe
    have hfl : PayloadOK fl := by
      rcases hu.shape with h0 | h0
      · subst h0; simp at hne
      · exact h0
    have hbv := caseMatch_bvals hkv hu.look
    let PV := (optParts fl (caseMatch C sv)).1
    let TG := (optParts fl (caseMatch C sv)).2
    let nr := if fl.length == 1 then 0 else (bs.filterMap id).length
    have hcost : armCost fl bs (caseMatch C sv).isSome = unapplyU fl (caseMatch C sv).isSome + 3 + nr := by
      simp [armCost, hne, nr]
    rw [hcost] at hj
    let isDefE : Expr := .call (.selector (.ident (tmpName i)) "IsDefined") [] false
    let valE : Expr := .call (.selector (.selector (.ident (tmpName i)) "Value") "Get") [] false
    let blankS : Stmt := .assign "=" [.ident "_"] [.ident (tmpName (i + 2))]
    let reads := fieldReads (tmpName (i + 2)) (fl.length == 1) bs 0 ++ rest
    have hpre : armPre i C fl bs ++ rest =
        defineS (tmpName i) (unapplyE C) :: defineS (tmpName (i + 1)) isDefE :: defineS (tmpName (i + 2)) valE ::
          blankS :: reads := by
      simp [armPre, hne, isDefE, valE, blankS, reads]
    -- `_tmp_a := C{}.Unapply(_subj)`
    obtain ⟨gU, hU, hfU, hsU⟩ := unapply_local h hT hnd hu M env hp hlC hi.tenv subjName scell hsub hsn sv w hkv g hc
      (j + 3 + nr) (by rw [hj]; omega)
    rw [unapplyVal_parts hne] at hU
    have hd1 := execStmts_define cx M env (tmpName i) (unapplyE C)
      (defineS (tmpName (i + 1)) isDefE :: defineS (tmpName (i + 2)) valE :: blankS :: reads) g gU _ hnu (hfrNone _)
      (fun _ _ h => by cases h) (fun _ _ h => by cases h) hU rfl
    let env1 := env.bind (tmpName i) gU.cells.size
    let g1 := declG (optV (payloadTy fl) PV TG) gU
    have hi1 : Inv3 cx P sg κ c g1 env1 :=
      inv3_tmpN (inv3_frame hi (sframe_refl _) hfU) _ (isTmp_tmpName i) (hκ _ (by simp [armTmps, hne])) _
    have hl1 : env1.lookup (tmpName i) = some gU.cells.size := by simp [env1, Env.lookup_bind _ _ _ _ hnu]
    have hc1 : g1.cells[gU.cells.size]? = some (optV (payloadTy fl) PV TG) := by simp [g1, declG]; rfl
    -- `_tmp_b := _tmp_a.IsDefined()`
    have hnu1 := tmpName_ne_us (i + 1)
    have hn01 : tmpName (i + 1) ≠ tmpName i := fun e => by have := tmpName_inj e; omega
    obtain ⟨gD, hD, hfD, hsD⟩ := isDefined_go h (M + 25) env1 (tmpName i) gU.cells.size (payloadTy fl) PV TG g1 hl1 hc1
      (j + 1 + nr) (by simp [g1, declG, hsU]; omega)
    have hd2 := execStmts_define cx M env1 (tmpName (i + 1)) isDefE (defineS (tmpName (i + 2)) valE :: blankS :: reads)
      g1 gD _ hnu1
      (by rw [headD_bind _ _ _ hnu, ite_eq_right hn01]; exact hfrNone _) (fun _ _ h => by simp [isDefE] at h)
      (fun _ _ h => by simp [isDefE] at h)
      (by rw [show M + 70 = M + 25 + 45 from rfl]; exact hD) rfl
    let env2 := env1.bind (tmpName (i + 1)) gD.cells.size
    let g2 := declG (.bool .bool ((TG : Int) == 1)) gD
    have hi2 : Inv3 cx P sg κ c g2 env2 :=
      inv3_tmpN (inv3_frame hi1 (sframe_refl _) hfD) _ (isTmp_tmpName (i + 1)) (hκ _ (by simp [armTmps, hne])) _
    have hl2 : env2.lookup (tmpName i) = some gU.cells.size := by
      simp only [env2]; rw [Env.lookup_bind _ _ _ _ hnu1]; simp [Ne.symm hn01, hl1]
    have hc2 : g2.cells[gU.cells.size]? = some (optV (payloadTy fl) PV TG) := pre_get (pre_push _ _) (pre_get hfD.1 hc1)
    -- `_tmp_c := _tmp_a.Value.Get()`
    have hnu2 := tmpName_ne_us (i + 2)
    have hn02 : tmpName (i + 2) ≠ tmpName i := fun e => by have := tmpName_inj e; omega
    have hn12 : tmpName (i + 2) ≠ tmpName (i + 1) := fun e => by have := tmpName_inj e; omega
    have hpl := plain_parts hfl hbv
    have hG := localGet_go h.toStdOK (M + 53) env2 (tmpName i) gU.cells.size _ _ g2 hl2 hc2 "Value" (payloadTy fl) PV 0
      _ (field_optValue h (M + 56) (payloadTy fl) PV TG g2) (j + nr) (by simp [g2, declG, hsD]; omega) hpl.ty hpl.mat hpl.res
    have hd3 := execStmts_define cx M env2 (tmpName (i + 2)) valE (blankS :: reads) g2 _ _ hnu2
      (by rw [headD_bind _ _ _ hnu1, ite_eq_right hn12, headD_bind _ _ _ hnu, ite_eq_right hn02]; exact hfrNone _)
      (fun _ _ h => by simp [valE] at h) (fun _ _ h => by simp [valE] at h) (by rw [show M + 70 = M + 53 + 17 from rfl]; exact hG) hpl.res
    let gG := getSt g2 (j + nr) (Val.struct_ (immTy (payloadTy fl)) [PV]) (immTy (payloadTy fl))
    have hfG : GFrame g2 gG := gframe_newGetSt' g2 (j + nr) (by simp [g2, declG, hsD]) _ _
    let env3 := env2.bind (tmpName (i + 2)) gG.cells.size
    let g3 := declG PV gG
    have hi3 : Inv3 cx P sg κ c g3 env3 :=
      inv3_tmpN (inv3_frame hi2 (sframe_refl _) hfG) _ (isTmp_tmpName (i + 2)) (hκ _ (by simp [armTmps, hne])) _
    have hl3 : env3.lookup (tmpName (i + 2)) = some gG.cells.size := by simp [env3, Env.lookup_bind _ _ _ _ hnu2]
    have hdpv : defaultVal PV = PV := by
      have := payOK_parts hfl hbv
      simp only [PayOK] at this
      split at this
      · exact this.2
      · obtain ⟨a, b, wa, wb, he, -⟩ := this
        show defaultVal (optParts fl (caseMatch C sv)).1 = (optParts fl (caseMatch C sv)).1
        rw [he]; rfl
    have hc3 : g3.cells[gG.cells.size]? = some PV := by simp [g3, declG, hdpv]
    -- `_ = _tmp_c`
    have hbl3 := execStmts_blank cx M env3 (tmpName (i + 2)) gG.cells.size PV reads g3 hl3 hc3 hpl.np hpl.res hnu2
    -- the binders' reads
    have hbt : ∀ x ∈ bs.filterMap id, ∀ k, binderTmp x ≠ tmpName k := fun x hx k => binderTmp_ne_tmpName (hbok x hx) k
    have hnotT : ∀ y ∈ bindTmps bs, ∀ k, y ≠ tmpName k := fun y hy k => by
      obtain ⟨x, hx, rfl⟩ := bindTmps_mem hy
      exact hbt x (List.mem_filterMap.mpr ⟨some x, hx, rfl⟩) k
    obtain ⟨env', g', hrun, hf, hs, hi', hfile, hio, hsame, hb⟩ :=
      fieldReads_go h M (tmpName (i + 2)) hnu2 (fl.length == 1) PV (payOK_parts hfl hbv) bs 0 env3 c g3 rest j
        gG.cells.size (fun x hx => Ne.symm (hbt x hx (i + 2))) hbn
        (fun h1 => by
          rcases hfl with h0 | h0
          · simp [h0] at h1
          · omega)
        hi3 (fun y hy => hκ y (by simp [armTmps, hne, hy])) hl3 hc3
        (fun y hy => by
          rw [headD_bind _ _ _ hnu2, ite_eq_right (hnotT y hy (i + 2)), headD_bind _ _ _ hnu1, ite_eq_right (hnotT y hy (i + 1)),
            headD_bind _ _ _ hnu, ite_eq_right (hnotT y hy i)]
          exact hfrNone _)
        (by simp [g3, declG, gG, getSt, nr])
    have hl3' : ∀ y, y ≠ tmpName i → y ≠ tmpName (i + 1) → y ≠ tmpName (i + 2) → env3.lookup y = env.lookup y := by
      intro y h0 h1 h2
      simp only [env3, env2, env1]
      rw [Env.lookup_bind _ _ _ _ hnu2, ite_eq_right h2, Env.lookup_bind _ _ _ _ hnu1, ite_eq_right h1,
        Env.lookup_bind _ _ _ _ hnu, ite_eq_right h0]
    refine ⟨env', g', ?_, ?_, hs, hi', ?_, ?_, fun y hy => ?_, ⟨gD.cells.size, ?_, ?_⟩, fun fs hfs x m hm => ?_⟩
    · rw [hpre, hd1, hd2, hd3, hbl3]
      exact hrun
    · exact gframe_trans hfU (gframe_trans (gframe_push _ _ _) (gframe_trans hfD (gframe_trans (gframe_push _ _ _)
        (gframe_trans hfG (gframe_trans (gframe_push _ _ _) hf)))))
    · rw [hfile]; simp only [env3, env2, env1]
      rw [(env_bind_file _ _ _).1, (env_bind_file _ _ _).1, (env_bind_file _ _ _).1]
    · rw [hio]; simp only [env3, env2, env1]
      rw [(env_bind_file _ _ _).2, (env_bind_file _ _ _).2, (env_bind_file _ _ _).2]
    · have hy' : y ∉ bindTmps bs := fun h' => hy (by simp [armTmps, hne, h'])
      rw [hsame y hy']
      exact hl3' y (fun e => hy (by simp [armTmps, hne, e])) (fun e => hy (by simp [armTmps, hne, e]))
        (fun e => hy (by simp [armTmps, hne, e]))
    · simp only [hne, Bool.false_eq_true, ite_false]
      rw [hsame _ (fun h' => hnotT _ h' (i + 1) rfl)]
      simp only [env3, env2]
      rw [Env.lookup_bind _ _ _ _ hnu2, ite_eq_right (Ne.symm hn12)]
      simp [Env.lookup_bind _ _ _ _ hnu1]
    · have : g2.cells[gD.cells.size]? = some (.bool .bool ((TG : Int) == 1)) := by simp [g2, declG]; rfl
      rw [pre_get hf.1 (pre_get (pre_push _ _) (pre_get hfG.1 this)), optParts_tag]
    · obtain ⟨cl, h1, h2⟩ := hb x m hm
      refine ⟨cl, h1, ?_⟩
      rw [h2]
      have hm' : m < fl.length := by rw [← hbl]; exact (List.getElem?_eq_some_iff.mp hm).1
      simp only [PV, hfs, optParts, Nat.zero_add]
      exact congrArg some (pairComp_hit hfl fs m hm')

/-! ## The binders, the arms and the `match` -/

theorem kv_baseGo {b : BKind} {v : Spec.Val} (h : BVal b v) : KV b.kind v (baseGo v) := by
  obtain ⟨hk, hr⟩ := h
  have hb : b.kind.base = true := by cases b <;> rfl
  refine (kv_base hb).2 ⟨?_, hk⟩
  cases v <;> simp [valKind] at hk
  · exact .int _ (hr _ rfl)
  · exact .bool _
  · exact .str _

/-- The binders' declarations of an extractor, `x := _tmp_x` each. -/
def declsOf (bs : List (Option String)) : List Stmt :=
  bs.filterMap fun o => o.map fun x => defineS x (.ident (binderTmp x))

/-- The binders an extractor's fields make, each with its kind. -/
def bindsK (fl : List (String × BKind)) (bs : List (Option String)) : List (String × Kind) :=
  (fl.zip bs).filterMap fun (f, o) => o.map fun x => (x, f.2.kind)

theorem binderOK_ne {x : String} (h : binderOK x = true) : x ≠ "_" ∧ x ≠ "true" ∧ x ≠ "false" ∧ isTmp x = false := by
  unfold binderOK at h
  simp only [Bool.and_eq_true, bne_iff_ne, ne_eq] at h
  obtain ⟨⟨hl, ht⟩, hf⟩ := h
  refine ⟨?_, ht, hf, ?_⟩
  · intro e; subst e; simp at hl
  · cases hx : x.toList with
    | nil => simp [hx] at hl
    | cons c cs =>
      simp only [hx] at hl
      have hc : c ≠ '_' := by intro e; subst e; exact absurd hl (by decide)
      unfold isTmp
      simp only [hx, Bool.or_eq_false_iff]
      constructor
      · simp [hc]
      · simp only [beq_eq_false_iff_ne, ne_eq]
        intro e; rw [e] at hx; simp at hx; exact hc hx.1.symm

/-- **The binders' declarations** (`x := _tmp_x`), galaspec binding each binder to its
    field's value: the state relation with the binders' kinds. -/
theorem decls_go {cx : Ctx} {P : String} {sg : Sigs} (M : Nat) :
    ∀ (bs : List (Option String)) (fl : List (String × BKind)) (fs : List Spec.Val) (κ : String → Option Kind)
      (t : Spec.St) (g : St) (env : Env) (rest : List Stmt),
    BVals fl fs → bs.length = fl.length → (bs.filterMap id).Nodup → (∀ x ∈ bs.filterMap id, binderOK x = true) →
    Inv3 cx P sg κ t.toCore g env →
    (∀ x ∈ bs.filterMap id, (env.scopes.headD []).lookup x = none) →
    (∀ x m, bs[m]? = some (some x) → ∃ cl, env.lookup (binderTmp x) = some cl ∧
      g.cells[cl]? = some (baseGo (fs.getD m .unit))) →
    ∃ env' g', (execStmts cx (M + 74) env (declsOf bs ++ rest)).run.run g =
        (execStmts cx (M + 74) env' rest).run.run g' ∧ GFrame g g' ∧ g'.steps = g.steps ∧
      Inv3 cx P sg (bindKinds κ (bindsK fl bs)) { t with locals := pushLocals t.locals (bindsOf bs fs) }.toCore g' env' ∧
      env'.file = env.file ∧ env'.iota = env.iota ∧ (∀ y, y ∉ bs.filterMap id → env'.lookup y = env.lookup y)
  | [], fl, fs, κ, t, g, env, rest, _, _, _, _, hi, _, _ => by
    refine ⟨env, g, rfl, gframe_refl _, rfl, ?_, rfl, rfl, fun _ _ => rfl⟩
    simpa [bindsK, bindKinds, bindsOf, pushLocals] using hi
  | o :: bs, f :: fl, v :: fs, κ, t, g, env, rest, hb, hl, hnd, hok, hi, hfr, htmp => by
    obtain ⟨hbv, hbs⟩ := hb
    cases o with
    | none =>
      obtain ⟨env', g', hrun, hf, hs, hi', hfile, hio, hlk⟩ :=
        decls_go M bs fl fs κ t g env rest hbs (by simpa using hl) (by simpa using hnd) (by simpa using hok) hi
          (by simpa using hfr) (fun x m hm => by simpa using htmp x (m + 1) (by simpa using hm))
      exact ⟨env', g', by simpa [declsOf] using hrun, hf, hs,
        by simpa [bindsK, bindKinds, bindsOf, pushLocals] using hi', hfile, hio, fun y hy => hlk y (by simpa using hy)⟩
    | some x =>
      have hxok := hok x (by simp)
      obtain ⟨hx_, hxt, hxf, hxtmp⟩ := binderOK_ne hxok
      obtain ⟨cl0, hl0, hc0⟩ := htmp x 0 rfl
      simp only [List.getD_cons_zero] at hc0
      have hbx : binderTmp x ≠ "_" := by intro e; have := binderTmp_isTmp x; rw [e] at this; simp [isTmp] at this
      have hres : (baseGo v).results = [baseGo v] := by cases v <;> rfl
      have hdef := execStmts_define cx M env x (.ident (binderTmp x)) (declsOf bs ++ rest) g g (baseGo v) hx_
        (hfr x (by simp)) (fun _ _ h => by cases h) (fun _ _ h => by cases h)
        (evalExpr_local cx (M + 69) env (binderTmp x) cl0 (baseGo v) g hl0 hc0
          (fun _ h => by cases v <;> simp [baseGo] at h <;> exact absurd hbv.1 (by simp_all [valKind])) hbx) hres
      have hi1 := inv3_decl cx P sg hi .val x hx_ hxt hxf v (baseGo v) f.2.kind (kv_baseGo hbv)
      have hxne : ∀ y, binderTmp y ≠ x := fun y e => by have := binderTmp_isTmp y; rw [e, hxtmp] at this; cases this
      simp only [List.filterMap_cons, id, List.nodup_cons] at hnd
      obtain ⟨env', g', hrun, hf, hs, hi', hfile, hio, hlk⟩ :=
        decls_go M bs fl fs (upd κ x f.2.kind) (declSt .val x v t) (declG (baseGo v) g) (env.bind x g.cells.size) rest hbs
          (by simpa using hl) hnd.2 (fun y hy => hok y (by simp [hy])) hi1
          (fun y hy => by
            rw [headD_bind _ _ _ hx_]
            have : y ≠ x := fun e => hnd.1 (e ▸ hy)
            simp only [this, ite_false]
            exact hfr y (by simp [hy]))
          (fun y m hm => by
            obtain ⟨cl, h1, h2⟩ := htmp y (m + 1) (by simpa using hm)
            refine ⟨cl, ?_, pre_get (pre_push _ _) (by simpa using h2)⟩
            rw [Env.lookup_bind _ _ _ _ hx_]; simp [hxne y, h1])
      refine ⟨env', g', ?_, gframe_trans (gframe_push _ _ _) hf, by rw [hs]; rfl, ?_,
        by rw [hfile]; exact (env_bind_file _ _ _).1, by rw [hio]; exact (env_bind_file _ _ _).2, fun y hy => ?_⟩
      · simp only [declsOf, List.filterMap_cons, Option.map_some, List.cons_append] at hdef ⊢
        rw [hdef]; exact hrun
      · have hk : bindKinds κ (bindsK (f :: fl) (some x :: bs)) = bindKinds (upd κ x f.2.kind) (bindsK fl bs) := by
          simp [bindsK, bindKinds, List.foldl_cons]
        have hl' : pushLocals t.locals (bindsOf (some x :: bs) (v :: fs)) =
            pushLocals (declSt .val x v t).locals (bindsOf bs fs) := by
          simp [bindsOf, pushLocals, declSt, List.foldl_cons]
        rw [hk, hl']
        exact hi'
      · simp only [List.filterMap_cons, id, List.mem_cons, not_or] at hy
        rw [hlk y hy.2, Env.lookup_bind _ _ _ _ hx_]
        simp only [hy.1, ite_false]
  | _ :: _, [], _, _, _, _, _, _, _, hl, _, _, _, _, _ => by simp at hl
  | _ :: _, _ :: _, [], _, _, _, _, _, hb, _, _, _, _, _, _ => hb.elim

theorem pushLocals_ext : ∀ (l : Spec.Env) (bs : List (String × Spec.Val)), ∃ pre, pushLocals l bs = pre ++ l
  | l, [] => ⟨[], rfl⟩
  | l, (x, v) :: bs => by
    obtain ⟨pre, hp⟩ := pushLocals_ext (Spec.bind l x ⟨v, false⟩) bs
    have : pushLocals l ((x, v) :: bs) = pushLocals (Spec.bind l x ⟨v, false⟩) bs := rfl
    rw [this, hp]
    unfold Spec.bind
    split
    · exact ⟨pre, rfl⟩
    · exact ⟨pre ++ [(x, ⟨v, false⟩)], by simp⟩

/-- **An arm's tail, anchored at the `match`**: its results, from the state after the arm's
    binders, are the `match`'s, from `s0` and `g0`, galaspec's binders popped. -/
theorem resT_anchor {sf : Nat} {r : Option Kind} {k : Kind} {s0 tb : Spec.St} {g0 gb : St}
    (hh : Pre s0.heap tb.heap) (hgl : tb.globals = s0.globals) (ho : tb.out = s0.out) (hg : GFrame g0 gb)
    (hsp : Spent sf s0 tb g0 gb) (hloc : ∃ pre, tb.locals = pre ++ s0.locals)
    {sr : Except Spec.Stop Spec.Val × Spec.St} {X : Except Stop α × St} (h : ResT sf (· = ·) r k tb gb sr X) :
    ResT sf (· = ·) r k s0 g0 (popArm s0.locals.length sr) X := by
  rcases sr with ⟨_ | u, t'⟩
  · rename_i e
    cases e with
    | panic => exact panOK_trans ho hg h
    | ret => exact retOK_trans hh hgl ho hg hsp h
    | _ => trivial
  · obtain ⟨⟨w, g', hr, hv, hh', hgl', ho', hg', hsp'⟩, hl⟩ := h
    refine ⟨⟨w, g', hr, hv, pre_trans hh hh', hgl'.trans hgl, ho'.trans ho, gframe_trans hg hg', spentN_trans hsp hsp'⟩, ?_⟩
    obtain ⟨pre, hp⟩ := hloc
    show Spec.exitScope t'.locals s0.locals.length = s0.locals
    rw [hl, hp]; simp [Spec.exitScope]

theorem guardOf_some {κ : String → Option Kind} {i : Nat} {ap : ArmPat} {q : Option (Kind × Expr)} {tl : List Stmt}
    {C : String} {fl : List (String × BKind)} {bs : List (Option String)} {lg : Expr}
    (h : guardOf κ i ap q tl = some (C, fl, bs, lg)) :
    ap = .ext C fl bs ∧ q = some (.bool, lg) ∧ guardOK κ i fl bs lg tl = true := by
  unfold guardOf at h
  split at h
  · split at h
    · simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl, rfl, rfl⟩ := h
      exact ⟨rfl, rfl, by assumption⟩
    · cases h
  · cases h

/-- `lowerArms` on an arm and the rest: an arm with no guard (step 4c1), or a guarded
    extractor (step 4c2). -/
theorem lowerArms_cons {K : Nat} {sg : Sigs} {r : Option Kind} {κ : String → Option Kind} {T : String} {cs : Cases}
    {i : Nat} {p : Spec.Pat} {gd : Option Spec.Expr} {b : Spec.Expr} {rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)}
    {k : Kind} {ch : List Stmt} (h : lowerArms K sg r κ T cs i ((p, gd, b) :: rest) = some (k, ch)) :
    ∃ ap tl, armPat cs p = some ap ∧ ap.namesOK κ i = true ∧
      tailOf K sg r (bindKinds κ (ap.binds T cs)) b = some (k, tl) ∧
      ((gd = none ∧
       ((∃ C fl bs, ap = .ext C fl bs ∧
        ((rest = [] ∧ ch = armPre i C fl bs ++
            [.if_ none (armTest i fl) (ap.decls ++ tl) (some (.block [panicS (panicMsg T cs)]))]) ∨
         (∃ chR, lowerArms K sg r κ T cs (armNext i fl) rest = some (k, chR) ∧
            ch = armPre i C fl bs ++ [.if_ none (armTest i fl) (ap.decls ++ tl) (some (.block chR))]))) ∨
       (ap.isCatch = true ∧ rest = [] ∧ ch = ap.decls ++ tl))) ∨
      (∃ ge C fl bs lg, gd = some ge ∧ ap = .ext C fl bs ∧
        lowerC K sg (bindKinds κ (ap.binds T cs)) ge = some (.bool, lg) ∧ guardOK κ i fl bs lg tl = true ∧
        ((rest = [] ∧ ch = guardArm i C fl bs lg tl [panicS (panicMsg T cs)]) ∨
         (∃ chR, lowerArms K sg r κ T cs (guardNext i fl bs) rest = some (k, chR) ∧
            ch = guardArm i C fl bs lg tl chR)))) := by
  unfold lowerArms at h
  cases hap : armPat cs p with
  | none => simp [hap] at h
  | some ap =>
  simp only [hap] at h
  split at h
  · rename_i hn
    cases htl : armOf b (fun _ => lowerT K sg r (bindKinds κ (ap.binds T cs)) b)
        (fun _ => lowerC K sg (bindKinds κ (ap.binds T cs)) b) with
    | none => rw [htl] at h; cases h
    | some q =>
      rw [htl] at h
      obtain ⟨kb, tl⟩ := q
      simp only at h
      refine ⟨ap, tl, rfl, hn, ?_⟩
      cases gd with
      | some ge =>
        cases rest with
        | nil =>
          simp only [Option.map_eq_some_iff] at h
          obtain ⟨⟨C, fl, bs, lg⟩, hg, h⟩ := h
          simp only [Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          obtain ⟨rfl, hq, hok⟩ := guardOf_some hg
          exact ⟨htl, .inr ⟨ge, C, fl, bs, lg, rfl, rfl, by simpa [lowerG] using hq, hok, .inl ⟨rfl, rfl⟩⟩⟩
        | cons a rest' =>
          simp only at h
          cases hg : guardOf κ i ap (lowerG K sg (bindKinds κ (ap.binds T cs)) (some ge)) tl with
          | none => rw [hg] at h; cases h
          | some z =>
            rw [hg] at h
            obtain ⟨C, fl, bs, lg⟩ := z
            obtain ⟨rfl, hq, hok⟩ := guardOf_some hg
            simp only at h
            cases hr : lowerArms K sg r κ T cs (guardNext i fl bs) (a :: rest') with
            | none => rw [hr] at h; cases h
            | some q' =>
              rw [hr] at h
              obtain ⟨k', chR⟩ := q'
              simp only at h
              split at h
              · rename_i hk
                simp only [Option.some.injEq, Prod.mk.injEq] at h
                obtain ⟨rfl, rfl⟩ := h
                subst hk
                exact ⟨htl, .inr ⟨ge, C, fl, bs, lg, rfl, rfl, by simpa [lowerG] using hq, hok, .inr ⟨chR, hr, rfl⟩⟩⟩
              · cases h
      | none =>
      cases ap with
      | ext C fl bs =>
        cases rest with
        | nil =>
          simp only [Option.some.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨htl, .inl ⟨rfl, .inl ⟨C, fl, bs, rfl, .inl ⟨rfl, rfl⟩⟩⟩⟩
        | cons a rest' =>
          simp only at h
          cases hr : lowerArms K sg r κ T cs (armNext i fl) (a :: rest') with
          | none => rw [hr] at h; cases h
          | some q' =>
            rw [hr] at h
            obtain ⟨k', chR⟩ := q'
            simp only at h
            split at h
            · rename_i hk
              simp only [Option.some.injEq, Prod.mk.injEq] at h
              obtain ⟨rfl, rfl⟩ := h
              subst hk
              exact ⟨htl, .inl ⟨rfl, .inl ⟨C, fl, bs, rfl, .inr ⟨chR, hr, rfl⟩⟩⟩⟩
            · cases h
      | wild =>
        simp only at h
        split at h
        · rename_i hre
          simp only [Option.some.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨htl, .inl ⟨rfl, .inr ⟨rfl, List.isEmpty_iff.mp hre, rfl⟩⟩⟩
        · cases h
      | bind x =>
        simp only at h
        split at h
        · rename_i hre
          simp only [Option.some.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨htl, .inl ⟨rfl, .inr ⟨rfl, List.isEmpty_iff.mp hre, rfl⟩⟩⟩
        · cases h
  · cases h

theorem subPats_ok : ∀ (ps : List Spec.Pat) (bs : List (Option String)), ps.mapM subPat = some bs →
    ∀ x ∈ bs.filterMap id, binderOK x = true
  | [], bs, h => by simp at h; subst h; simp
  | p :: ps, bs, h => by
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨o, ho, os, hos, rfl⟩ := h
    intro x hx
    cases o with
    | none => exact subPats_ok ps os hos x (by simpa using hx)
    | some y =>
      simp only [List.filterMap_cons, id, List.mem_cons] at hx
      rcases hx with rfl | hx
      · cases p with
        | name z => simp only [subPat] at ho; split at ho <;> simp_all
        | wild => simp [subPat] at ho
        | _ => simp [subPat] at ho
      · exact subPats_ok ps os hos x hx

theorem armPat_ext {cs : Cases} {p : Spec.Pat} {C : String} {fl : List (String × BKind)} {bs : List (Option String)}
    (h : armPat cs p = some (.ext C fl bs)) :
    (∃ tag, cs.lookup C = some (tag, fl)) ∧ bs.length = fl.length ∧ ∀ x ∈ bs.filterMap id, binderOK x = true := by
  cases p with
  | extract C' ps =>
    simp only [armPat, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨⟨tag, fl'⟩, hl, bs', hbs, h⟩ := h
    split at h
    · rename_i hlen
      simp only [Option.some.injEq, ArmPat.ext.injEq] at h
      obtain ⟨rfl, rfl, rfl⟩ := h
      exact ⟨⟨tag, hl⟩, hlen, subPats_ok ps _ hbs⟩
    · cases h
  | name x =>
    simp only [armPat] at h
    split at h
    · rename_i tag hl
      simp only [Option.some.injEq, ArmPat.ext.injEq] at h
      obtain ⟨rfl, rfl, rfl⟩ := h
      exact ⟨⟨tag, hl⟩, rfl, by simp⟩
    · cases h
    · split at h <;> cases h
  | wild => simp [armPat] at h
  | _ => simp [armPat] at h

theorem armPat_bind {cs : Cases} {p : Spec.Pat} {x : String} (h : armPat cs p = some (.bind x)) : binderOK x = true := by
  cases p with
  | name y =>
    simp only [armPat] at h
    split at h
    · cases h
    · cases h
    · split at h
      · rename_i hy; cases h; exact hy
      · cases h
  | extract C ps =>
    simp only [armPat, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨_, _, _, _, h⟩ := h
    split at h <;> cases h
  | wild => simp [armPat] at h
  | _ => simp [armPat] at h

theorem armCost_le {fl : List (String × BKind)} {bs : List (Option String)} (hfl : fl = [] ∨ PayloadOK fl)
    (hbl : bs.length = fl.length) (hit : Bool) : armCost fl bs hit ≤ 12 := by
  have hf : (bs.filterMap id).length ≤ bs.length := List.length_filterMap_le _ _
  rcases hfl with rfl | hfl
  · simp [armCost]
  · have hne := hfl.isEmpty
    unfold armCost unapplyU
    simp only [hne, Bool.false_eq_true, ite_false]
    rcases hfl with h1 | h2
    · simp only [h1, beq_self_eq_true, ite_true]; split <;> omega
    · simp only [h2, show (2 == 1) = false from rfl, Bool.false_eq_true, ite_false, show (2 = 1) = False from by decide]
      split <;> omega

theorem sealedTable_vs {ds : Spec.Decls} {T : String} {cs : Cases} (h : sealedTable ds T = some cs) :
    ∃ vs, ds.sealeds.lookup T = some vs ∧ casesOf 1 vs = some cs := by
  unfold sealedTable at h
  obtain ⟨vs, hvs, h⟩ := Option.bind_eq_some_iff.mp h
  obtain ⟨cs', hcs, h⟩ := Option.bind_eq_some_iff.mp h
  split at h
  · cases h; exact ⟨vs, hvs, hcs⟩
  · cases h

/-- Some arm of `arms` matches `sv`. -/
def Covers (cs : Cases) (sv : Spec.Val) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) : Prop :=
  ∃ a ∈ arms, a.2.1 = none ∧ ∃ ap, armPat cs a.1 = some ap ∧ (armMatch ap sv).isSome = true

theorem subj_ne_tmpName (k : Nat) : subjName ≠ tmpName k := by
  intro h; have := congrArg (fun s : String => s.toList.take 3) h; simp [subjName, tmpName, String.toList_append] at this

theorem subj_ne_binderTmp (x : String) : subjName ≠ binderTmp x := by
  intro h; have := congrArg (fun s : String => s.toList.take 3) h; simp [subjName, binderTmp, String.toList_append] at this

theorem subj_not_armTmps (i : Nat) (fl : List (String × BKind)) (bs : List (Option String)) :
    subjName ∉ armTmps i fl bs := by
  intro h
  unfold armTmps at h
  split at h
  · simp at h; exact subj_ne_tmpName i h
  · simp only [List.mem_append, List.mem_cons, List.not_mem_nil, or_false] at h
    rcases h with (h | h | h) | h
    · exact subj_ne_tmpName _ h
    · exact subj_ne_tmpName _ h
    · exact subj_ne_tmpName _ h
    · obtain ⟨x, -, hx⟩ := bindTmps_mem h; exact subj_ne_binderTmp x hx

section IfRuns
variable (cx : Ctx)

/-- An arm's `if`, its test `true`: the then-branch's stop is the `if`'s. -/
theorem armIf_hit (M : Nat) (env : Env) (x : String) (cl : Nat) (body : List Stmt) (els : Option Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_") :
    ∀ e g'', (execStmts cx (M + 71) env.push.push body).run.run g = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none (.ident x) body els]).run.run g = (.error e, g'') := by
  intro e g'' h
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_true cx (M + 71) env (.ident x) body els g g .bool
    (evalExpr_local cx (M + 71) env.push x cl _ g (by rw [Env.lookup_push]; exact hl) hc (fun _ h => by cases h) hx),
    show M + 71 + 1 = (M + 71) + 1 from rfl, execBlock_run, h]
  rfl

/-- An arm's `if`, its test `false`: the else block's stop is the `if`'s. -/
theorem armIf_miss (M : Nat) (env : Env) (x : String) (cl : Nat) (body X : List Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool false)) (hx : x ≠ "_") :
    ∀ e g'', (execStmts cx (M + 70) env.push.push X).run.run g = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none (.ident x) body (some (.block X))]).run.run g = (.error e, g'') := by
  intro e g'' h
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_false cx (M + 71) env (.ident x) body _ g g .bool
    (evalExpr_local cx (M + 71) env.push x cl _ g (by rw [Env.lookup_push]; exact hl) hc (fun _ h => by cases h) hx)]
  simp only []
  rw [show M + 71 + 1 = (M + 71) + 1 from rfl, execStmt_block, show M + 71 = (M + 70) + 1 from rfl, execBlock_run, h]
  rfl

end IfRuns

theorem covers_tail {cs : Cases} {sv : Spec.Val} {a : Spec.Pat × Option Spec.Expr × Spec.Expr}
    {rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)}
    (hmiss : a.2.1 = none → ∀ ap, armPat cs a.1 = some ap → armMatch ap sv = none) (h : Covers cs sv (a :: rest)) :
    Covers cs sv rest := by
  obtain ⟨a', ha, hg, ap', hap', hs⟩ := h
  rcases List.mem_cons.mp ha with rfl | ha
  · rw [hmiss hg ap' hap'] at hs; cases hs
  · exact ⟨a', ha, hg, ap', hap', hs⟩

/-! ## A guarded arm (step 4c2) -/

section GuardGo
variable (cx : Ctx)

theorem execStmt_varBool (n : Nat) (env : Env) (x : String) (g : St)
    (hl : env.lookup "bool" = none) (ht : env.tenv = []) (ho : nameOwner cx env "bool" = none) :
    (execStmt cx (n + 6) env (varBoolS x)).run.run g =
      (.ok (env.bind x g.cells.size), declG (.bool .bool false) g) := by
  have hT := evalType_kind cx (n + 3) env .bool g rfl hl ht ho
  unfold varBoolS
  rw [execStmt]
  have hZ : ∀ m g', (zero cx (m + 2) .bool).run.run g' = (.ok (.bool .bool false), g') := by
    intro m g'; rw [zero]; simp [underlying]; rfl
  have hT' : ∀ g', (evalType cx (n + 5) env (.ident "bool")).run.run g' = (.ok .bool, g') :=
    fun g' => evalType_kind cx (n + 3) env .bool g' rfl hl ht ho
  have hD : ∀ g', (declValue cx (n + 5) (some .bool) none).run.run g' = (.ok (.bool .bool false), g') := by
    intro g'; rw [declValue]; exact hZ (n + 2) g'
  have hM : (some <$> evalType cx (n + 5) env (.ident "bool")).run.run g = (.ok (some .bool), g) := by
    simp only [← bind_pure_comp, grun_bind, hT', run_pureM]
  simp only [List.forIn_cons, List.forIn_nil, grun_bind, run_pureM, Option.mapM_some, hM, List.zipIdx_cons,
    List.zipIdx_nil, List.getElem?_nil, hD, allocAs_run]
  simp [declG]
  rfl

theorem mapM_one {β : Type} (F : Expr → GM β) (e : Expr) (r : β) (g : St) (h : (F e).run.run g = (.ok r, g)) :
    ([e].mapM F).run.run g = (.ok [r], g) := by
  simp only [List.mapM_cons, List.mapM_nil, grun_bind, h, run_pureM]

/-- `x = le`, `x` a local of type `ty`: `le`'s value, converted, stored in `x`'s cell. -/
theorem execStmt_set (n : Nat) (env : Env) (x : String) (cell : Nat) (le : Expr) (g g' : St) (ty : Ty) (w v : Val)
    (hx : x ≠ "_") (hl : env.lookup x = some cell) (hty : g.types[cell]? = some ty)
    (hta : ∀ y te, le ≠ .typeAssert y te) (hix : ∀ y i, le ≠ .index y [i])
    (hr : (evalExpr cx (n + 1) env le).run.run g = (.ok w, g')) (hw : w.results = [w])
    (hcv : (convert cx (n + 1) ty w).run.run g' = (.ok v, g')) (hc : cell < g'.cells.size) :
    (execStmt cx (n + 4) env (setS x le)).run.run g =
      (.ok env, { g' with cells := g'.cells.modify cell (·.setAt [] v) }) := by
  unfold setS
  rw [execStmt]
  show (assign cx (n + 3) env "=" [.ident x] [le]).run.run g = _
  rw [show n + 3 = (n + 2) + 1 from rfl, assign]
  simp only [show ("=" == ":=") = false from rfl, show ("=" == "=") = true from rfl, Bool.false_eq_true, ite_false,
    ite_true, grun_bind, List.length_singleton]
  rw [mapM_one _ (.ident x) (some (.loc ⟨cell, []⟩ ty)) g ?hF]
  case hF =>
    split
    · rename_i h; cases h; exact absurd rfl hx
    · simp only [grun_bind, evalPlace_ident cx n env x cell ty g hl hty, run_pureM]
  simp only []
  rw [show n + 2 = (n + 1) + 1 from rfl, rhsValues_one cx (n + 1) env le hta hix, hr]
  simp only [hw, List.length_singleton, bne_self_eq_false, Bool.false_eq_true, ite_false, List.zip_cons_cons,
    List.zip_nil_right, List.forIn_cons, List.forIn_nil, grun_bind, run_pureM]
  rw [storePlace]
  simp only [grun_bind, hcv, store_run cell v g' hc, run_pureM]
  done

/-- `x = le`, `le` stopping: the assignment stops. -/
theorem execStmt_set_err (n : Nat) (env : Env) (x : String) (cell : Nat) (le : Expr) (g g' : St) (ty : Ty) (e : Stop)
    (hx : x ≠ "_") (hl : env.lookup x = some cell) (hty : g.types[cell]? = some ty)
    (hta : ∀ y te, le ≠ .typeAssert y te) (hix : ∀ y i, le ≠ .index y [i])
    (hr : (evalExpr cx (n + 1) env le).run.run g = (.error e, g')) :
    (execStmt cx (n + 4) env (setS x le)).run.run g = (.error e, g') := by
  unfold setS
  rw [execStmt]
  show (assign cx (n + 3) env "=" [.ident x] [le]).run.run g = _
  rw [show n + 3 = (n + 2) + 1 from rfl, assign]
  simp only [show ("=" == ":=") = false from rfl, show ("=" == "=") = true from rfl, Bool.false_eq_true, ite_false,
    ite_true, grun_bind, List.length_singleton]
  rw [mapM_one _ (.ident x) (some (.loc ⟨cell, []⟩ ty)) g ?hF]
  case hF =>
    split
    · rename_i h; cases h; exact absurd rfl hx
    · simp only [grun_bind, evalPlace_ident cx n env x cell ty g hl hty, run_pureM]
  simp only []
  rw [show n + 2 = (n + 1) + 1 from rfl, rhsValues_one cx (n + 1) env le hta hix, hr]

/-- `if x { body }` with no `else`, `x` true, then `rest`. -/
theorem guardIf_hit (M : Nat) (env : Env) (x : String) (cl : Nat) (body rest : List Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_") :
    (execStmts cx (M + 74) env (.if_ none (.ident x) body none :: rest)).run.run g =
      match (execStmts cx (M + 71) env.push.push body).run.run g with
      | (.ok _, g') => (execStmts cx (M + 74) env rest).run.run g'
      | (.error e, g') => (.error e, g') := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 71) + 2 from rfl,
    execStmt_if_true cx (M + 71) env (.ident x) body none g g .bool
    (evalExpr_local cx (M + 71) env.push x cl _ g (by rw [Env.lookup_push]; exact hl) hc (fun _ h => by cases h) hx),
    show M + 71 + 1 = (M + 71) + 1 from rfl, execBlock_run]
  rcases (execStmts cx (M + 71) env.push.push body).run.run g with ⟨_ | _, g'⟩ <;> rfl

/-- `if x { body }` with no `else`, `x` false, then `rest`. -/
theorem guardIf_miss (M : Nat) (env : Env) (x : String) (cl : Nat) (body rest : List Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool false)) (hx : x ≠ "_") :
    (execStmts cx (M + 74) env (.if_ none (.ident x) body none :: rest)).run.run g =
      (execStmts cx (M + 74) env rest).run.run g := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 71) + 2 from rfl,
    execStmt_if_false cx (M + 71) env (.ident x) body none g g .bool
    (evalExpr_local cx (M + 71) env.push x cl _ g (by rw [Env.lookup_push]; exact hl) hc (fun _ h => by cases h) hx)]

/-- `x && g`, `x` a local holding `false`: `false`, `g` not evaluated. -/
theorem evalExpr_andF (n : Nat) (env : Env) (x : String) (cl : Nat) (lg : Expr) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool false)) (hx : x ≠ "_") :
    (evalExpr cx (n + 2) env (.binary "&&" (.ident x) lg)).run.run g = (.ok (.bool .bool false), g) := by
  rw [evalExpr_and, grun_bind, evalExpr_local cx n env x cl _ g hl hc (fun _ h => by cases h) hx]
  rfl

/-- `x && g`, `x` a local holding `true`, `g` a `bool`: `g`'s value, typed. -/
theorem evalExpr_andT (n : Nat) (env : Env) (x : String) (cl : Nat) (lg : Expr) (g g' : St) (t : Ty) (b : Bool)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_")
    (hr : (evalExpr cx (n + 1) env lg).run.run g = (.ok (.bool t b), g')) :
    (evalExpr cx (n + 2) env (.binary "&&" (.ident x) lg)).run.run g = (.ok (.bool .bool b), g') := by
  rw [evalExpr_and, grun_bind, evalExpr_local cx n env x cl _ g hl hc (fun _ h => by cases h) hx]
  simp only [grun_bind, gasBool, ite_true, hr, run_pureM]
  rfl

/-- `x && g`, `x` a local holding `true`: `g`'s stop. -/
theorem evalExpr_andT_err (n : Nat) (env : Env) (x : String) (cl : Nat) (lg : Expr) (g g' : St) (e : Stop)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_")
    (hr : (evalExpr cx (n + 1) env lg).run.run g = (.error e, g')) :
    (evalExpr cx (n + 2) env (.binary "&&" (.ident x) lg)).run.run g = (.error e, g') := by
  rw [evalExpr_and, grun_bind, evalExpr_local cx n env x cl _ g hl hc (fun _ h => by cases h) hx]
  simp only [grun_bind, gasBool, ite_true, hr]

/-- `if x && g { body } else { X }`, `x` false: the else block's stop is the `if`'s. -/
theorem andIf_miss (M : Nat) (env : Env) (x : String) (cl : Nat) (lg : Expr) (body X : List Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool false)) (hx : x ≠ "_") :
    ∀ e g'', (execStmts cx (M + 70) env.push.push X).run.run g = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none (.binary "&&" (.ident x) lg) body (some (.block X))]).run.run g =
        (.error e, g'') := by
  intro e g'' h
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_false cx (M + 71) env _ body _ g g .bool
    (evalExpr_andF cx (M + 70) env.push x cl lg g (by rw [Env.lookup_push]; exact hl) hc hx)]
  simp only []
  rw [show M + 71 + 1 = (M + 71) + 1 from rfl, execStmt_block, show M + 71 = (M + 70) + 1 from rfl, execBlock_run, h]
  rfl

/-- `if x && g { body } else { X }`, `x` true, `g` ending with a `bool`: the branch it picks
    passes its stop on. -/
theorem andIf_hit (M : Nat) (env : Env) (x : String) (cl : Nat) (lg : Expr) (body X : List Stmt) (g g2 : St)
    (t : Ty) (b : Bool) (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_")
    (hr : (evalExpr cx (M + 71) env.push lg).run.run g = (.ok (.bool t b), g2)) :
    (b = true → ∀ e g'', (execStmts cx (M + 71) env.push.push body).run.run g2 = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none (.binary "&&" (.ident x) lg) body (some (.block X))]).run.run g =
        (.error e, g'')) ∧
    (b = false → ∀ e g'', (execStmts cx (M + 70) env.push.push X).run.run g2 = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none (.binary "&&" (.ident x) lg) body (some (.block X))]).run.run g =
        (.error e, g'')) := by
  have hcond := evalExpr_andT cx (M + 70) env.push x cl lg g g2 t b (by rw [Env.lookup_push]; exact hl) hc hx hr
  refine ⟨fun hb e g'' h => ?_, fun hb e g'' h => ?_⟩ <;> subst hb
  · rw [show M + 74 = (M + 73) + 1 from rfl]
    apply execStmts_one_err
    rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_true cx (M + 71) env _ body _ g g2 .bool hcond,
      show M + 71 + 1 = (M + 71) + 1 from rfl, execBlock_run, h]
    rfl
  · rw [show M + 74 = (M + 73) + 1 from rfl]
    apply execStmts_one_err
    rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_false cx (M + 71) env _ body _ g g2 .bool hcond]
    simp only []
    rw [show M + 71 + 1 = (M + 71) + 1 from rfl, execStmt_block, show M + 71 = (M + 70) + 1 from rfl, execBlock_run, h]
    rfl

/-- `if x && g { .. } else { .. }`, `x` true, `g` stopping: the `if` stops. -/
theorem andIf_err (M : Nat) (env : Env) (x : String) (cl : Nat) (lg : Expr) (body : List Stmt) (els : Option Stmt)
    (g g2 : St) (e : Stop) (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_")
    (hr : (evalExpr cx (M + 71) env.push lg).run.run g = (.error e, g2)) :
    (execStmts cx (M + 74) env [.if_ none (.binary "&&" (.ident x) lg) body els]).run.run g = (.error e, g2) := by
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl]
  exact execStmt_if_err cx (M + 71) env _ body els g g2 e
    (evalExpr_andT_err cx (M + 70) env.push x cl lg g g2 e (by rw [Env.lookup_push]; exact hl) hc hx hr)

end GuardGo

theorem evalCases_guard_err (ds : Spec.Decls) (d : Nat) (v : Spec.Val) (p : Spec.Pat) (ge b : Spec.Expr)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (t : Spec.St) (bs : List (String × Spec.Val))
    (hm : (Spec.matchPat ds t.locals t.globals p v).run.run t.toCore = (.ok (some bs), t.toCore))
    (e : Spec.Stop) (t2 : Spec.St)
    (hg : (Spec.eval ds d ge).run.run { t with locals := pushLocals t.locals bs } = (.error e, t2)) :
    (Spec.evalCases ds d v ((p, some ge, b) :: rest)).run.run t = (.error e, t2) := by
  rw [Spec.evalCases.eq_def]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.run_getCore]
  rw [hm]
  simp only [Spec.run_bind_eq, Spec.run_liftM, pushAll_run]
  rw [hg]

theorem evalCases_guard_bool (ds : Spec.Decls) (d : Nat) (v : Spec.Val) (p : Spec.Pat) (ge b : Spec.Expr)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (t : Spec.St) (bs : List (String × Spec.Val))
    (hm : (Spec.matchPat ds t.locals t.globals p v).run.run t.toCore = (.ok (some bs), t.toCore))
    (bv : Bool) (t2 : Spec.St)
    (hg : (Spec.eval ds d ge).run.run { t with locals := pushLocals t.locals bs } = (.ok (.bool bv), t2)) :
    (Spec.evalCases ds d v ((p, some ge, b) :: rest)).run.run t =
      if bv then popArm t.locals.length ((Spec.eval ds d b).run.run t2)
      else (Spec.evalCases ds d v rest).run.run { t2 with locals := Spec.exitScope t2.locals t.locals.length } := by
  rw [Spec.evalCases.eq_def]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.run_getCore]
  rw [hm]
  simp only [Spec.run_bind_eq, Spec.run_liftM, pushAll_run]
  rw [hg]
  simp only [spec_asBool_run]
  cases bv
  · simp only [Bool.false_eq_true, ite_false, Spec.run_bind_eq, Spec.run_liftM]
    rfl
  · simp only [ite_true, Spec.run_bind_eq, Spec.run_liftM]
    rcases (Spec.eval ds d b).run.run t2 with ⟨_ | u, t'⟩ <;> rfl
theorem bindsOf_none : ∀ (bs : List (Option String)) (fs : List Spec.Val), (bs.filterMap id).isEmpty = true →
    bindsOf bs fs = []
  | [], _, _ => by simp [bindsOf]
  | none :: bs, [], _ => by simp [bindsOf]
  | none :: bs, _ :: fs, h => by
    have := bindsOf_none bs fs (by simpa using h)
    simpa [bindsOf] using this
  | some _ :: _, _, h => by simp at h

theorem bindsK_none : ∀ (fl : List (String × BKind)) (bs : List (Option String)), (bs.filterMap id).isEmpty = true →
    bindsK fl bs = []
  | [], _, _ => by simp [bindsK]
  | _ :: _, [], _ => by simp [bindsK]
  | _ :: fl, none :: bs, h => by
    have := bindsK_none fl bs (by simpa using h)
    simpa [bindsK] using this
  | _ :: _, some _ :: _, h => by simp at h

theorem exitScope_self (l : Spec.Env) : Spec.exitScope l l.length = l := by
  simp [Spec.exitScope]

theorem exitScope_push (l : Spec.Env) (bs : List (String × Spec.Val)) :
    Spec.exitScope (pushLocals l bs) l.length = l :=
  Spec.exitScope_pushed bs l

/-- galaspec's state after an arm's guard ran with its binders, the binders dropped. -/
theorem sframe_pop {c c2 : Spec.Core} {L : Spec.Env} (h : SFrame { c with locals := L } c2) :
    SFrame c { c2 with locals := c.locals } :=
  let ⟨_, hg, ho⟩ := sframe_parts h
  sframe_mk h.1 rfl hg ho

theorem execStmts_varBool (cx : Ctx) (M : Nat) (env : Env) (x : String) (rest : List Stmt) (g : St)
    (hl : env.lookup "bool" = none) (ht : env.tenv = []) (ho : nameOwner cx env "bool" = none) :
    (execStmts cx (M + 74) env (varBoolS x :: rest)).run.run g =
      (execStmts cx (M + 74) (env.bind x g.cells.size) rest).run.run (declG (.bool .bool false) g) := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 67) + 6 from rfl,
    execStmt_varBool cx (M + 67) env x g hl ht ho]

section GuardSim
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **A guarded extractor's arm** (step 4c2), anchored at the `match` as `arms_sim`'s arms are. -/
theorem guardArm_sim (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d)
    (ihT : TailSim ds cx P K sg d)
    (r : Option Kind) (κ : String → Option Kind) (T : String) (cs : Cases) (hse : sg.se T = some cs)
    (s0 : Spec.St) (g0 : St) (hs0 : sg.S * s0.steps ≤ g0.steps)
    (sv : Spec.Val) (w : Val) (hkv : KV (.sealed_ T cs) sv w)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (i : Nat) (k : Kind)
    (ih : ∀ (i : Nat) (k : Kind) (ch : List Stmt), lowerArms K sg r κ T cs i rest = some (k, ch) → Covers cs sv rest →
      ∀ (t : Spec.St) (g : St) (env : Env) (scell : Nat), Inv3 cx P sg κ t.toCore g env →
        env.scopes.headD [] = [] → env.lookup subjName = some scell → g.cells[scell]? = some w →
        t.locals = s0.locals → SFrame s0.toCore t.toCore → GFrame g0 g →
        g0.steps + sg.S * t.steps + 12 * rest.length + 1 ≤ g.steps + sg.S * s0.steps →
        ∀ N, K * d + 4 * rest.length + 80 ≤ N →
        ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv rest).run.run t) ((execStmts cx N env ch).run.run g))
    (p : Spec.Pat) (ge b : Spec.Expr) (C : String) (fl : List (String × BKind)) (bs : List (Option String))
    (lg : Expr) (tl X : List Stmt)
    (hap : armPat cs p = some (.ext C fl bs)) (hn : (ArmPat.ext C fl bs).namesOK κ i = true)
    (htl : tailOf K sg r (bindKinds κ ((ArmPat.ext C fl bs).binds T cs)) b = some (k, tl))
    (hlg : lowerC K sg (bindKinds κ ((ArmPat.ext C fl bs).binds T cs)) ge = some (.bool, lg))
    (hok : guardOK κ i fl bs lg tl = true)
    (hX : (rest = [] ∧ X = [panicS (panicMsg T cs)]) ∨
      ∃ chR, lowerArms K sg r κ T cs (guardNext i fl bs) rest = some (k, chR) ∧ X = chR)
    (hcov : Covers cs sv ((p, some ge, b) :: rest))
    (t : Spec.St) (g : St) (env : Env) (scell : Nat) (hi : Inv3 cx P sg κ t.toCore g env)
    (hfresh : env.scopes.headD [] = []) (hsub : env.lookup subjName = some scell) (hc : g.cells[scell]? = some w)
    (hloc : t.locals = s0.locals) (hsf : SFrame s0.toCore t.toCore) (hg0 : GFrame g0 g)
    (hinv : g0.steps + sg.S * t.steps + 12 * (rest.length + 1) + 1 ≤ g.steps + sg.S * s0.steps)
    (N : Nat) (hN : K * d + 4 * (rest.length + 1) + 80 ≤ N) :
    ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv ((p, some ge, b) :: rest)).run.run t)
      ((execStmts cx N env (guardArm i C fl bs lg tl X)).run.run g) := by
  have hcovR : Covers cs sv rest := covers_tail (a := (p, some ge, b)) (fun h => by cases h) hcov
  obtain ⟨hPm, -, hST, -⟩ := hF.sealeds T cs hse
  obtain ⟨vs, hvsT, hcs⟩ := sealedTable_vs hST
  obtain ⟨T', C', fs, ws, rfl, rfl⟩ := kv_sealed_inv hkv
  have hkv' := hkv
  obtain ⟨hTT, -, tag', fl', hlk', hbv', -⟩ := hkv'
  subst T'
  have hm := matchPat_arm hvsT hcs hap hlk' hbv' t.locals t.globals t.toCore
  have hp : env.pkg = "main" := hi.pkg.trans hPm
  obtain ⟨hh0, hgl0, ho0⟩ := sframe_parts hsf
  obtain ⟨⟨tag, hlC⟩, hbl, hbok⟩ := armPat_ext hap
  obtain ⟨pstd, pm, fi, hstd, hSOK, hnd, hu⟩ := hF.unapply T cs C tag fl hse hlC
  simp only [ArmPat.namesOK, Bool.and_eq_true, List.all_eq_true, beq_iff_eq, Bool.not_eq_true',
    decide_eq_true_eq] at hn
  obtain ⟨⟨⟨⟨⟨hκT, hκC⟩, hCtmp⟩, -⟩, hbn⟩, -⟩ := hn
  have hlCenv : env.lookup C = none := (hi.closed C hκC).2 hCtmp
  have hcl := armCost_le hu.shape hbl (caseMatch C (.sealed T C' fs)).isSome
  have hgS : sg.S * t.steps + 12 * (rest.length + 1) + 1 ≤ g.steps := by omega
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 6 + 74 := ⟨N - 80, by omega⟩
  have htn : tmpName (if fl.isEmpty then i else i + 1) ≠ "_" := tmpName_ne_us _
  have hj : g.steps = (g.steps - armCost fl bs (caseMatch C (.sealed T C' fs)).isSome) +
      armCost fl bs (caseMatch C (.sealed T C' fs)).isSome := by omega
  unfold guardArm
  split
  · -- no binder: `if test && g { tail } else { X }`
    rename_i hemp
    have hκb : bindKinds κ ((ArmPat.ext C fl bs).binds T cs) = κ := by
      show bindKinds κ (bindsK fl bs) = κ; rw [bindsK_none fl bs hemp]; rfl
    rw [hκb] at hlg htl
    obtain ⟨env', g', hpre, hfg', hsg', hi', -, -, hsame, ⟨tcl, htl', htc⟩, -⟩ :=
      armPre_go hstd hSOK hnd hu bs hbl hbn hbok i (M + 6) env t.toCore g
        [.if_ none (.binary "&&" (armTest i fl) lg) tl (some (.block X))]
        hi hp hlCenv hfresh hκT scell hsub _ _ hkv hc _ hj
    rw [hpre, show armTest i fl = Expr.ident (tmpName (if fl.isEmpty then i else i + 1)) from rfl]
    by_cases hCC : C' = C
    · subst hCC
      have hcm : caseMatch C' (.sealed T C' fs) = some fs := by simp [caseMatch]
      rw [hcm] at htc
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some []), t.toCore) := by rw [hm]; simp [armMatch, bindsOf_none bs fs hemp]
      have ht0 : ({ t with locals := pushLocals t.locals [] } : Spec.St) = t := rfl
      have hE := ihE κ ge .bool lg hlg t g' env'.push (inv3_push cx P sg hi') (by omega) (M + 6 + 71)
        (by omega)
      rcases hge : (Spec.eval ds d ge).run.run t with ⟨_ | gv, t2⟩
      · rename_i e
        rw [evalCases_guard_err ds d _ p ge b rest t [] hm' e t2 (by rw [ht0]; exact hge)]
        rw [hge] at hE
        cases e with
        | panic pc m =>
          obtain ⟨pv, g2, hg2, hpr, ho, hgf⟩ := hE
          exact ⟨pv, g2, andIf_err cx (M + 6) env' _ tcl lg tl _ g' g2 _ htl' htc htn hg2, hpr,
            ho.trans ho0, gframe_trans hg0 (gframe_trans hfg' hgf)⟩
        | ret => exact hE.elim
        | _ => trivial
      · rw [hge] at hE
        obtain ⟨w2, g2, hg2, hkv2, -, hsf2, hgf2, hsp2⟩ := hE
        obtain ⟨hv2, hk2⟩ := kv_vrel rfl hkv2
        obtain ⟨bv, tb, rfl, rfl, htb⟩ := vrel_bool hv2 hk2
        rw [evalCases_guard_bool ds d _ p ge b rest t [] hm' bv t2 (by rw [ht0]; exact hge)]
        have hA := andIf_hit cx (M + 6) env' _ tcl lg tl X g' g2 tb bv htl' htc htn hg2
        obtain ⟨hl2, hgl2, ho2⟩ := sframe_parts hsf2
        have hi2 : Inv3 cx P sg κ t2.toCore g2 env'.push.push :=
          inv3_push cx P sg (inv3_frame (inv3_push cx P sg hi') hsf2 hgf2)
        cases bv
        · -- the guard is false: the next arms
          simp only [Bool.false_eq_true, ite_false]
          have ht2 : ({ t2 with locals := Spec.exitScope t2.locals t.locals.length } : Spec.St) = t2 := by
            rw [hl2, exitScope_self, ← hl2]
          rw [ht2]
          rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
          · obtain ⟨_, ha, _⟩ := hcovR; cases ha
          have hsubR : env'.push.push.lookup subjName = some scell := by
            rw [Env.lookup_push, Env.lookup_push, hsame _ (subj_not_armTmps i fl bs)]; exact hsub
          have hR := ih (guardNext i fl bs) k X hchR hcovR t2 g2 env'.push.push scell hi2 (by simp [Env.push]) hsubR
            (pre_get (gframe_trans hfg' hgf2).1 hc) (hl2.trans hloc) (sframe_trans hsf hsf2)
            (gframe_trans hg0 (gframe_trans hfg' hgf2))
            (by simp only [SpentN] at hsp2; omega) (M + 6 + 70) (by omega)
          exact resT_err (fun e g'' h => hA.2 rfl e g'' h) hR
        · -- the guard is true: the arm's tail
          simp only [ite_true]
          have hT := ihT r κ b k tl htl t2 g2 env'.push.push hi2
            (by simp only [SpentN] at hsp2; omega) (M + 6 + 71) (by omega)
          have hY := resT_err (Y := (execStmts cx (M + 6 + 74) env'
              [.if_ none (.binary "&&" (.ident (tmpName (if fl.isEmpty then i else i + 1))) lg) tl
                (some (.block X))]).run.run g')
            (fun e g'' h => hA.1 rfl e g'' h) hT
          rw [show t.locals.length = s0.locals.length from by rw [hloc]]
          refine resT_anchor (by exact (sframe_trans hsf hsf2).1) (by rw [hgl2, hgl0]) (by rw [ho2, ho0])
            (gframe_trans hg0 (gframe_trans hfg' hgf2)) ?_ ⟨[], by rw [hl2, hloc]; rfl⟩ hY
          show g0.steps + sg.S * t2.steps ≤ g2.steps + sg.S * s0.steps
          simp only [SpentN] at hsp2; omega
    · -- the pattern misses: the next arms
      have hcm : caseMatch C (.sealed T C' fs) = none := by simp [caseMatch, hCC]
      rw [hcm] at htc
      have hmiss : armMatch (.ext C fl bs) (.sealed T C' fs) = none := by simp [armMatch, hCC]
      rw [Spec.evalCases_nomatch ds d _ p (some ge) b rest t (by rw [hm, hmiss])]
      rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
      · obtain ⟨_, ha, _⟩ := hcovR; cases ha
      have hsubR : env'.push.push.lookup subjName = some scell := by
        rw [Env.lookup_push, Env.lookup_push, hsame _ (subj_not_armTmps i fl bs)]; exact hsub
      have hR := ih (guardNext i fl bs) k X hchR hcovR t g' env'.push.push scell
        (inv3_push cx P sg (inv3_push cx P sg hi')) (by simp [Env.push]) hsubR (pre_get hfg'.1 hc) hloc hsf
        (gframe_trans hg0 hfg') (by rw [hsg']; omega) (M + 6 + 70) (by omega)
      exact resT_err (fun e g'' h => andIf_miss cx (M + 6) env' _ tcl lg tl X g' htl' htc htn e g'' h) hR
  · -- binders: `var t bool; if test { binders; t = g }; if t { binders; tail } else { X }`
    rename_i hne
    simp only [guardOK, hne, Bool.false_or, Bool.and_eq_true, beq_iff_eq] at hok
    obtain ⟨⟨⟨hκg, hκB⟩, -⟩, -⟩ := hok
    have hfl : fl.isEmpty = false := by
      cases fl with
      | nil => cases bs with
        | nil => simp at hne
        | cons _ _ => simp at hbl
      | cons _ _ => rfl
    have hgt : guardTmp i fl = tmpName (i + 3) := by simp [guardTmp, armNext, hfl]
    have htest : (if fl.isEmpty then i else i + 1) = i + 1 := by simp [hfl]
    rw [htest] at htn
    have hgt_ne : tmpName (i + 1) ≠ tmpName (i + 3) := fun h => by have := tmpName_inj h; omega
    obtain ⟨env', g', hpre, hfg', hsg', hi', -, -, hsame, ⟨tcl, htl', htc⟩, hbinds⟩ :=
      armPre_go hstd hSOK hnd hu bs hbl hbn hbok i (M + 6) env t.toCore g
        [varBoolS (guardTmp i fl),
          .if_ none (armTest i fl) ((ArmPat.ext C fl bs).decls ++ [setS (guardTmp i fl) lg]) none,
          .if_ none (.ident (guardTmp i fl)) ((ArmPat.ext C fl bs).decls ++ tl) (some (.block X))]
        hi hp hlCenv hfresh hκT scell hsub _ _ hkv hc _ hj
    rw [htest] at htl'
    rw [hpre, show armTest i fl = Expr.ident (tmpName (i + 1)) from by simp [armTest, hfl], hgt]
    rw [hgt] at hκg
    obtain ⟨pP, hpk, hobjs, -⟩ := hF.pkg
    have hB : env'.lookup "bool" = none := (hi'.closed "bool" hκB).2 (by decide)
    have hO : nameOwner cx env' "bool" = none :=
      nameOwner_none cx env' "bool" pP (by rw [hi'.pkg]; exact hpk) (hobjs "bool" (by simp)) (by decide)
    rw [execStmts_varBool cx (M + 6) env' _ _ g' hB hi'.tenv hO]
    -- the guard's temporary
    let gc := g'.cells.size
    let env1 := env'.bind (tmpName (i + 3)) gc
    let g1 := declG (.bool .bool false) g'
    have hi1 : Inv3 cx P sg κ t.toCore g1 env1 := inv3_tmpN hi' _ (isTmp_tmpName _) hκg _
    have hgtn : tmpName (i + 3) ≠ "_" := tmpName_ne_us _
    have hl1 : env1.lookup (tmpName (i + 3)) = some gc := by simp [env1, Env.lookup_bind _ _ _ _ hgtn]
    have hc1 : g1.cells[gc]? = some (.bool .bool false) := by simp [g1, gc, declG]; rfl
    have hsync := hi'.sync
    have hty1 : g1.types[gc]? = some .bool := by simp [g1, gc, declG, hsync]; rfl
    have htl1 : env1.lookup (tmpName (i + 1)) = some tcl := by
      simp only [env1]; rw [Env.lookup_bind _ _ _ _ hgtn]; simp [hgt_ne, htl']
    have htc1 : g1.cells[tcl]? = some (.bool .bool (caseMatch C (.sealed T C' fs)).isSome) :=
      pre_get (pre_push _ _) htc
    have hfg1 : GFrame g' g1 := gframe_push _ _ _
    have hsubR : env1.push.push.lookup subjName = some scell := by
      rw [Env.lookup_push, Env.lookup_push]; simp only [env1]
      rw [Env.lookup_bind _ _ _ _ hgtn]
      simp only [show subjName ≠ tmpName (i + 3) from subj_ne_tmpName _, ite_false]
      rw [hsame _ (subj_not_armTmps i fl bs)]; exact hsub
    by_cases hCC : C' = C
    · subst hCC
      have hcm : caseMatch C' (.sealed T C' fs) = some fs := by simp [caseMatch]
      rw [hcm] at htc1
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some (bindsOf bs fs)), t.toCore) := by rw [hm]; simp [armMatch]
      rw [hlC] at hlk'
      simp only [Option.some.injEq, Prod.mk.injEq] at hlk'
      obtain ⟨-, rfl⟩ := hlk'
      -- the guard's block: the binders, then `t = g`
      have hbt1 : ∀ x m, bs[m]? = some (some x) → ∃ cl, env1.push.push.lookup (binderTmp x) = some cl ∧
          g1.cells[cl]? = some (baseGo (fs.getD m .unit)) := by
        intro x m hmx
        obtain ⟨cl, h1, h2⟩ := hbinds fs hcm x m hmx
        refine ⟨cl, ?_, pre_get (pre_push _ _) h2⟩
        rw [Env.lookup_push, Env.lookup_push]; simp only [env1]
        rw [Env.lookup_bind _ _ _ _ hgtn]
        have : binderTmp x ≠ tmpName (i + 3) :=
          binderTmp_ne_tmpName (hbok x (List.mem_filterMap.mpr ⟨_, List.mem_of_getElem? hmx, rfl⟩)) _
        simp only [this, ite_false]; exact h1
      obtain ⟨envb, gb, hdec, hfgb, hsgb, hib, -, -, hlkb⟩ := decls_go (M + 3) bs fl fs κ t g1 env1.push.push
        [setS (tmpName (i + 3)) lg] hbv' hbl hbn hbok (inv3_push cx P sg (inv3_push cx P sg hi1))
        (fun x _ => by simp [Env.push]) hbt1
      let tb : Spec.St := { t with locals := pushLocals t.locals (bindsOf bs fs) }
      have hgtb : envb.lookup (tmpName (i + 3)) = some gc := by
        rw [hlkb _ (fun hm => by
          have := (binderOK_ne (hbok _ hm)).2.2.2
          rw [isTmp_tmpName] at this; cases this),
          Env.lookup_push, Env.lookup_push, hl1]
      have htyb : gb.types[gc]? = some .bool := pre_get hfgb.2.2.1 hty1
      have hE := ihE _ ge .bool lg hlg tb gb envb hib
        (by show sg.S * t.steps ≤ gb.steps; rw [hsgb]; simp only [g1, declG]; omega) (M + 73) (by omega)
      have hlgT := rhsSimple_ta (lowerC_simple _ _ _ hlg)
      have hlgI := rhsSimple_ix (lowerC_simple _ _ _ hlg)
      rcases hge : (Spec.eval ds d ge).run.run tb with ⟨_ | gv, t2⟩
      · rename_i e
        rw [evalCases_guard_err ds d _ p ge b rest t _ hm' e t2 hge]
        rw [hge] at hE
        cases e with
        | panic pc m =>
          obtain ⟨pv, g2, hg2, hpr, ho, hgf⟩ := hE
          refine ⟨pv, g2, ?_, hpr, ho.trans ho0,
            gframe_trans hg0 (gframe_trans hfg' (gframe_trans hfg1 (gframe_trans hfgb hgf)))⟩
          have hset := execStmt_set_err cx (M + 72) envb _ gc lg gb g2 .bool _ hgtn hgtb htyb hlgT hlgI hg2
          rw [guardIf_hit cx (M + 6) env1 _ tcl _ _ g1 htl1 htc1 (tmpName_ne_us _)]
          rw [show (execStmts cx (M + 6 + 71) env1.push.push
              ((ArmPat.ext C' fl bs).decls ++ [setS (tmpName (i + 3)) lg])).run.run g1 =
              (execStmts cx (M + 3 + 74) envb [setS (tmpName (i + 3)) lg]).run.run gb from hdec]
          rw [execStmts_one_err cx (M + 3 + 73) envb _ gb _ g2 hset]
        | ret => exact hE.elim
        | _ => trivial
      · rw [hge] at hE
        obtain ⟨w2, g2, hg2, hkv2, -, hsf2, hgf2, hsp2⟩ := hE
        obtain ⟨hv2, hk2⟩ := kv_vrel rfl hkv2
        obtain ⟨bv, tw, rfl, rfl, htw⟩ := vrel_bool hv2 hk2
        rw [evalCases_guard_bool ds d _ p ge b rest t _ hm' bv t2 hge]
        have hcv : (convert cx (M + 72 + 1) .bool (.bool tw bv)).run.run g2 = (.ok (.bool .bool bv), g2) := by
          have := convert_kind cx (M + 71) (.bool bv) (.bool tw bv) .bool g2 hv2 hk2
          rw [show M + 72 + 1 = (M + 71) + 2 from rfl]
          refine this.trans ?_
          rcases htw with rfl | rfl <;> rfl
        have hgc2 : gc < g2.cells.size := by
          have h1 : gc < g1.cells.size := by simp [g1, gc, declG]
          obtain ⟨u, hu⟩ := (gframe_trans hfgb hgf2).1
          rw [hu]; simp; omega
        have hset := execStmt_set cx (M + 72) envb _ gc lg gb g2 .bool _ _ hgtn hgtb htyb hlgT hlgI hg2 rfl hcv hgc2
        let g3 : St := { g2 with cells := g2.cells.modify gc (·.setAt [] (.bool .bool bv)) }
        have hblock : (execStmts cx (M + 6 + 71) env1.push.push
            ((ArmPat.ext C' fl bs).decls ++ [setS (tmpName (i + 3)) lg])).run.run g1 = (.ok envb, g3) := by
          rw [show (execStmts cx (M + 6 + 71) env1.push.push
              ((ArmPat.ext C' fl bs).decls ++ [setS (tmpName (i + 3)) lg])).run.run g1 =
              (execStmts cx (M + 3 + 74) envb [setS (tmpName (i + 3)) lg]).run.run gb from hdec]
          rw [show M + 3 + 74 = (M + 3 + 73) + 1 from rfl, execStmts_cons, hset]
          exact execStmts_nil cx _ envb _
        rw [guardIf_hit cx (M + 6) env1 _ tcl _ _ g1 htl1 htc1 (tmpName_ne_us _), hblock]
        simp only []
        have hc3 : g3.cells[gc]? = some (.bool .bool bv) := by
          simp only [g3, Array.getElem?_modify, ite_true]
          rw [Array.getElem?_eq_getElem hgc2]; rfl
        have hfg3 : GFrame g' g3 :=
          gframe_modify (gframe_trans hfg1 (gframe_trans hfgb hgf2)) gc (Nat.le_refl _) _
        obtain ⟨hl2, hgl2, ho2⟩ := sframe_parts hsf2
        let t3 : Spec.St := { t2 with locals := t.locals }
        have hsf3 : SFrame t.toCore t3.toCore := sframe_pop (c := t.toCore) hsf2
        have hi3 : Inv3 cx P sg κ t3.toCore g3 env1.push.push :=
          inv3_push cx P sg (inv3_push cx P sg (inv3_tmpBind (inv3_frame hi' hsf3 hfg3) _ (isTmp_tmpName _) hκg gc))
        have hgbs : gb.steps = g'.steps := by rw [hsgb]; rfl
        cases bv
        · -- the guard is false: the next arms
          simp only [Bool.false_eq_true, ite_false]
          have ht3 : ({ t2 with locals := Spec.exitScope t2.locals t.locals.length } : Spec.St) = t3 := by
            show _ = { t2 with locals := t.locals }
            rw [hl2]
            show { t2 with locals := Spec.exitScope (pushLocals t.locals (bindsOf bs fs)) t.locals.length } = _
            rw [exitScope_push]
          rw [ht3]
          rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
          · obtain ⟨_, ha, _⟩ := hcovR; cases ha
          have hR := ih (guardNext i fl bs) k X hchR hcovR t3 g3 env1.push.push scell hi3 (by simp [Env.push]) hsubR
            (pre_get (gframe_trans hfg' hfg3).1 hc) hloc (sframe_trans hsf hsf3)
            (gframe_trans hg0 (gframe_trans hfg' hfg3))
            (by
              simp only [SpentN] at hsp2
              show g0.steps + sg.S * t2.steps + 12 * rest.length + 1 ≤ g2.steps + sg.S * s0.steps
              simp only [tb] at hsp2; omega)
            (M + 6 + 70) (by omega)
          exact resT_err (fun e g'' h => armIf_miss cx (M + 6) env1 _ gc _ _ g3 hl1 hc3 hgtn e g'' h) hR
        · -- the guard is true: the binders again, then the arm's tail
          simp only [ite_true]
          have hbt3 : ∀ x m, bs[m]? = some (some x) → ∃ cl, env1.push.push.lookup (binderTmp x) = some cl ∧
              g3.cells[cl]? = some (baseGo (fs.getD m .unit)) := by
            intro x m hmx
            obtain ⟨cl, h1, h2⟩ := hbinds fs hcm x m hmx
            have hne' : binderTmp x ≠ tmpName (i + 3) :=
              binderTmp_ne_tmpName (hbok x (List.mem_filterMap.mpr ⟨_, List.mem_of_getElem? hmx, rfl⟩)) _
            refine ⟨cl, ?_, pre_get hfg3.1 h2⟩
            rw [Env.lookup_push, Env.lookup_push]; simp only [env1]
            rw [Env.lookup_bind _ _ _ _ hgtn]
            simp only [hne', ite_false]; exact h1
          obtain ⟨envb2, g4, hdec2, hfg4, hsg4, hib2, -, -, -⟩ := decls_go (M + 3) bs fl fs κ t3 g3 env1.push.push
            tl hbv' hbl hbn hbok hi3 (fun x _ => by simp [Env.push]) hbt3
          have ht2' : ({ t3 with locals := pushLocals t3.locals (bindsOf bs fs) } : Spec.St) = t2 := by
            show { t2 with locals := pushLocals t.locals (bindsOf bs fs) } = t2
            rw [show pushLocals t.locals (bindsOf bs fs) = t2.locals from hl2.symm]
          rw [ht2'] at hib2
          have hT := ihT r _ b k tl htl t2 g4 envb2 hib2
            (by
              simp only [SpentN] at hsp2
              rw [hsg4]
              show sg.S * t2.steps ≤ g2.steps
              simp only [tb] at hsp2; omega)
            (M + 3 + 74) (by omega)
          have hY := resT_err (Y := (execStmts cx (M + 6 + 74) env1
              [.if_ none (.ident (tmpName (i + 3))) ((ArmPat.ext C' fl bs).decls ++ tl) (some (.block X))]).run.run g3)
            (fun e g'' h => armIf_hit cx (M + 6) env1 _ gc _ _ g3 hl1 hc3 hgtn e g'' (by
              show (execStmts cx (M + 3 + 74) env1.push.push (declsOf bs ++ tl)).run.run g3 = _
              rw [hdec2]; exact h)) hT
          rw [show t.locals.length = s0.locals.length from by rw [hloc]]
          obtain ⟨pre, hpre'⟩ := pushLocals_ext t.locals (bindsOf bs fs)
          refine resT_anchor (by exact pre_trans hsf.1 hsf2.1) (by rw [hgl2, hgl0]) (by rw [ho2, ho0])
            (gframe_trans hg0 (gframe_trans hfg' (gframe_trans hfg3 hfg4))) ?_
            ⟨pre, by rw [hl2]; show pushLocals t.locals (bindsOf bs fs) = _; rw [hpre', hloc]⟩ hY
          show g0.steps + sg.S * t2.steps ≤ g4.steps + sg.S * s0.steps
          simp only [SpentN] at hsp2
          rw [hsg4]
          show g0.steps + sg.S * t2.steps ≤ g2.steps + sg.S * s0.steps
          simp only [tb] at hsp2; omega
    · -- the pattern misses: `t` stays false, the next arms
      have hcm : caseMatch C (.sealed T C' fs) = none := by simp [caseMatch, hCC]
      rw [hcm] at htc1
      have hmiss : armMatch (.ext C fl bs) (.sealed T C' fs) = none := by simp [armMatch, hCC]
      rw [Spec.evalCases_nomatch ds d _ p (some ge) b rest t (by rw [hm, hmiss])]
      rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
      · obtain ⟨_, ha, _⟩ := hcovR; cases ha
      rw [guardIf_miss cx (M + 6) env1 _ tcl _ _ g1 htl1 htc1 (tmpName_ne_us _)]
      have hR := ih (guardNext i fl bs) k X hchR hcovR t g1 env1.push.push scell
        (inv3_push cx P sg (inv3_push cx P sg hi1)) (by simp [Env.push]) hsubR
        (pre_get (gframe_trans hfg' hfg1).1 hc) hloc hsf
        (gframe_trans hg0 (gframe_trans hfg' hfg1)) (by simp only [g1, declG]; rw [hsg']; omega) (M + 6 + 70) (by omega)
      exact resT_err (fun e g'' h => armIf_miss cx (M + 6) env1 _ gc _ _ g1 hl1 hc1 hgtn e g'' h) hR

end GuardSim

section Arms
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **A `match`'s arms**, anchored at the `match` (`s0`, `g0`, galaspec's step for it
    taken and its subject evaluated): galaspec's `evalCases` on the subject's value `sv`
    against GoCore's chain of arms, `_subj` holding `sv`'s Go value. Each arm's prefix costs
    GoCore at most `12` steps, which the anchor's slack (`12` per arm left) pays for. -/
theorem arms_sim (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d) (ihT : TailSim ds cx P K sg d)
    (r : Option Kind) (κ : String → Option Kind) (T : String) (cs : Cases) (hse : sg.se T = some cs)
    (s0 : Spec.St) (g0 : St) (hs0 : sg.S * s0.steps ≤ g0.steps)
    (sv : Spec.Val) (w : Val) (hkv : KV (.sealed_ T cs) sv w) :
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (i : Nat) (k : Kind) (ch : List Stmt),
    lowerArms K sg r κ T cs i arms = some (k, ch) → Covers cs sv arms →
    ∀ (t : Spec.St) (g : St) (env : Env) (scell : Nat), Inv3 cx P sg κ t.toCore g env →
      env.scopes.headD [] = [] → env.lookup subjName = some scell → g.cells[scell]? = some w →
      t.locals = s0.locals → SFrame s0.toCore t.toCore → GFrame g0 g →
      g0.steps + sg.S * t.steps + 12 * arms.length + 1 ≤ g.steps + sg.S * s0.steps →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv arms).run.run t) ((execStmts cx N env ch).run.run g) := by
  intro arms
  induction arms with
  | nil => intro i k ch hl; simp [lowerArms] at hl
  | cons a rest ih =>
  intro i k ch hl hcov t g env scell hi hfresh hsub hc hloc hsf hg0 hinv N hN
  obtain ⟨p, gd, b⟩ := a
  obtain ⟨ap, tl, hap, hn, htl, ⟨rfl, hcase⟩ | hguard⟩ := lowerArms_cons hl
  · -- galaspec's facts about the sealed type and the value
    obtain ⟨hPm, -, hST, -⟩ := hF.sealeds T cs hse
    obtain ⟨vs, hvsT, hcs⟩ := sealedTable_vs hST
    obtain ⟨T', C', fs, ws, rfl, rfl⟩ := kv_sealed_inv hkv
    have hkv' := hkv
    obtain ⟨hTT, -, tag', fl', hlk', hbv', -⟩ := hkv'
    subst T'
    have hm := matchPat_arm hvsT hcs hap hlk' hbv' t.locals t.globals t.toCore
    have hp : env.pkg = "main" := hi.pkg.trans hPm
    obtain ⟨hh0, hgl0, ho0⟩ := sframe_parts hsf
    simp only [List.length_cons] at hinv hN
    have hgS : sg.S * t.steps + 12 * (rest.length + 1) + 1 ≤ g.steps := by
      have := sframe_parts hsf; omega
    rcases hcase with ⟨C, fl, bs, rfl, hrest⟩ | ⟨hcatch, rfl, rfl⟩
    · -- An extractor `C(..)`.
      obtain ⟨⟨tag, hlC⟩, hbl, hbok⟩ := armPat_ext hap
      obtain ⟨pstd, pm, fi, hstd, hSOK, hnd, hu⟩ := hF.unapply T cs C tag fl hse hlC
      simp only [ArmPat.namesOK, Bool.and_eq_true, List.all_eq_true, beq_iff_eq, Bool.not_eq_true',
        decide_eq_true_eq] at hn
      obtain ⟨⟨⟨⟨⟨hκT, hκC⟩, hCtmp⟩, hκS⟩, hbn⟩, hCb⟩ := hn
      have hlCenv : env.lookup C = none := (hi.closed C hκC).2 hCtmp
      have hcl := armCost_le hu.shape hbl (caseMatch C (.sealed T C' fs)).isSome
      obtain ⟨M, rfl⟩ : ∃ M, N = M + 6 + 74 := ⟨N - 80, by omega⟩
      have htn : tmpName (if fl.isEmpty then i else i + 1) ≠ "_" := tmpName_ne_us _
      obtain ⟨X, rfl, hX⟩ : ∃ X, ch = armPre i C fl bs ++
          [.if_ none (armTest i fl) ((ArmPat.ext C fl bs).decls ++ tl) (some (.block X))] ∧
          ((rest = [] ∧ X = [panicS (panicMsg T cs)]) ∨
            ∃ chR, lowerArms K sg r κ T cs (armNext i fl) rest = some (k, chR) ∧ X = chR) := by
        rcases hrest with ⟨h1, h2⟩ | ⟨chR, h1, h2⟩
        · exact ⟨_, h2, .inl ⟨h1, rfl⟩⟩
        · exact ⟨_, h2, .inr ⟨chR, h1, rfl⟩⟩
      have hj : g.steps = (g.steps - armCost fl bs (caseMatch C (.sealed T C' fs)).isSome) +
          armCost fl bs (caseMatch C (.sealed T C' fs)).isSome := by omega
      obtain ⟨env', g', hpre, hfg', hsg', hi', -, -, hsame, ⟨tcl, htl', htc⟩, hbinds⟩ :=
        armPre_go hstd hSOK hnd hu bs hbl hbn hbok i (M + 6) env t.toCore g
          [.if_ none (armTest i fl) ((ArmPat.ext C fl bs).decls ++ tl) (some (.block X))]
          hi hp hlCenv hfresh hκT scell hsub _ _ hkv hc _ hj
      rw [hpre]
      by_cases hCC : C' = C
      · -- the arm matches: its binders, then its tail
        subst hCC
        have hcm : caseMatch C' (.sealed T C' fs) = some fs := by simp [caseMatch]
        rw [hcm] at htc
        have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
            (.ok (some (bindsOf bs fs)), t.toCore) := by rw [hm]; simp [armMatch]
        rw [evalCases_hit ds d _ p b rest t (bindsOf bs fs) hm']
        rw [hlC] at hlk'
        simp only [Option.some.injEq, Prod.mk.injEq] at hlk'
        obtain ⟨-, rfl⟩ := hlk'
        obtain ⟨envb, gb, hdec, hfgb, hsgb, hib, -, -, -⟩ := decls_go (M + 3) bs fl fs κ t g' env'.push.push tl hbv' hbl hbn hbok
          (inv3_push cx P sg (inv3_push cx P sg hi')) (fun x _ => by simp [Env.push])
          (fun x m hm => by
            obtain ⟨cl, h1, h2⟩ := hbinds fs hcm x m hm
            exact ⟨cl, by rw [Env.lookup_push, Env.lookup_push]; exact h1, h2⟩)
        let tb : Spec.St := { t with locals := pushLocals t.locals (bindsOf bs fs) }
        have hbud : sg.S * tb.steps ≤ gb.steps := by
          show sg.S * t.steps ≤ gb.steps
          rw [hsgb, hsg']; omega
        have hT := ihT r _ b k tl htl tb gb envb hib hbud (M + 6 + 71) (by omega)
        have hY := resT_err (Y := (execStmts cx (M + 6 + 74) env'
            [.if_ none (armTest i fl) ((ArmPat.ext C' fl bs).decls ++ tl) (some (.block X))]).run.run g')
          (fun e g'' h => armIf_hit cx (M + 6) env' _ tcl _ _ g' htl' htc htn e g'' (by
            show (execStmts cx (M + 3 + 74) env'.push.push (declsOf bs ++ tl)).run.run g' = _
            rw [hdec]; exact h)) hT
        rw [show t.locals.length = s0.locals.length from by rw [hloc]]
        obtain ⟨pre, hpre'⟩ := pushLocals_ext t.locals (bindsOf bs fs)
        refine resT_anchor (by exact hsf.1) (by exact hgl0) (by exact ho0) (gframe_trans hg0 (gframe_trans hfg' hfgb)) ?_
          ⟨pre, by show pushLocals t.locals (bindsOf bs fs) = pre ++ s0.locals; rw [hpre', hloc]⟩ hY
        show g0.steps + sg.S * t.steps ≤ gb.steps + sg.S * s0.steps
        rw [hsgb, hsg']; omega
      · -- the arm does not match: the next arms
        have hcm : caseMatch C (.sealed T C' fs) = none := by simp [caseMatch, hCC]
        rw [hcm] at htc
        have hmiss : armMatch (.ext C fl bs) (.sealed T C' fs) = none := by simp [armMatch, hCC]
        have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore = (.ok none, t.toCore) := by
          rw [hm, hmiss]
        rw [evalCases_miss ds d _ p b rest t hm']
        have hcov' := covers_tail (a := (p, none, b)) (fun _ ap' hap' => by rw [hap] at hap'; cases hap'; exact hmiss) hcov
        rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
        · obtain ⟨_, ha, _⟩ := hcov'; cases ha
        · have hsubR : env'.push.push.lookup subjName = some scell := by
            rw [Env.lookup_push, Env.lookup_push, hsame _ (subj_not_armTmps i fl bs)]; exact hsub
          have hR := ih (armNext i fl) k X hchR hcov' t g' env'.push.push scell
            (inv3_push cx P sg (inv3_push cx P sg hi')) (by simp [Env.push]) hsubR (pre_get hfg'.1 hc) hloc hsf
            (gframe_trans hg0 hfg') (by rw [hsg']; omega) (M + 6 + 70) (by omega)
          exact resT_err (fun e g'' h => armIf_miss cx (M + 6) env' _ tcl _ _ g' htl' htc htn e g'' h) hR
    · -- A catch-all, last.
      cases ap with
      | ext => simp [ArmPat.isCatch] at hcatch
      | wild =>
        have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
            (.ok (some []), t.toCore) := by rw [hm]; rfl
        rw [evalCases_hit ds d _ p b [] t [] hm']
        have hT := ihT r κ b k tl htl { t with locals := pushLocals t.locals [] } g env hi (by simp; omega) N (by omega)
        rw [show t.locals.length = s0.locals.length from by rw [hloc]]
        simp only [ArmPat.decls, List.nil_append]
        exact resT_anchor (by exact hsf.1) (by exact hgl0) (by exact ho0) hg0 (by show _ ≤ _; simp; omega)
          ⟨[], by show t.locals = [] ++ s0.locals; rw [hloc]; rfl⟩ hT
      | bind x =>
        obtain ⟨hx_, hxt, hxf, -⟩ := binderOK_ne (armPat_bind hap)
        have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
            (.ok (some [(x, .sealed T C' fs)]), t.toCore) := by rw [hm]; rfl
        rw [evalCases_hit ds d _ p b [] t _ hm']
        obtain ⟨M, rfl⟩ : ∃ M, N = M + 74 := ⟨N - 74, by omega⟩
        have hdef := execStmts_define cx M env x (.ident subjName) tl g g _ hx_ (by rw [hfresh]; rfl)
          (fun _ _ h => by cases h) (fun _ _ h => by cases h)
          (evalExpr_local cx (M + 69) env subjName scell _ g hsub hc (fun _ h => by cases h) (by decide)) rfl
        have hi1 := inv3_decl cx P sg hi .val x hx_ hxt hxf _ _ (.sealed_ T cs) hkv
        have hT := ihT r _ b k tl htl (declSt .val x (.sealed T C' fs) t) _ _ hi1 (by simp [declSt, declG]; omega)
          (M + 74) (by omega)
        show ResT _ _ _ _ _ _ _ ((execStmts cx (M + 74) env ([defineS x (.ident subjName)] ++ tl)).run.run g)
        rw [List.singleton_append, hdef, show t.locals.length = s0.locals.length from by rw [hloc]]
        exact resT_anchor (by exact hsf.1) (by exact hgl0) (by exact ho0) (gframe_trans hg0 (gframe_push _ _ _))
          (by show _ ≤ _; simp [declSt]; omega)
          ⟨[(x, ⟨.sealed T C' fs, false⟩)], by
            show pushLocals t.locals [(x, .sealed T C' fs)] = _ :: s0.locals
            rw [← hloc]; simp [pushLocals, Spec.bind, hx_]⟩ hT

  · obtain ⟨ge, C, fl, bs, lg, rfl, rfl, hlg, hok, hX⟩ := hguard
    obtain ⟨X, rfl, hX'⟩ : ∃ X, ch = guardArm i C fl bs lg tl X ∧
        ((rest = [] ∧ X = [panicS (panicMsg T cs)]) ∨
          ∃ chR, lowerArms K sg r κ T cs (guardNext i fl bs) rest = some (k, chR) ∧ X = chR) := by
      rcases hX with ⟨h1, h2⟩ | ⟨chR, h1, h2⟩
      · exact ⟨_, h2, .inl ⟨h1, rfl⟩⟩
      · exact ⟨_, h2, .inr ⟨chR, h1, rfl⟩⟩
    exact guardArm_sim ds cx P K sg d hF ihE ihT r κ T cs hse s0 g0 hs0 sv w hkv rest i k
      ih p ge b C fl bs lg tl X hap hn htl hlg hok hX' hcov t g env scell hi hfresh hsub hc
      hloc hsf hg0 hinv N hN

end Arms

/-- **The arms cover every value of the sealed type** (`armsOK`): a catch-all last, or an
    arm for each case. -/
theorem covers_of_armsOK {T : String} {cs : Cases} {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)}
    (h : armsOK cs arms = true) {sv : Spec.Val} {w : Val} (hkv : KV (.sealed_ T cs) sv w) : Covers cs sv arms := by
  obtain ⟨T', C', fs, ws, rfl, rfl⟩ := kv_sealed_inv hkv
  obtain ⟨-, -, tag', fl', hlk', -, -⟩ := hkv
  unfold armsOK at h
  split at h
  · cases h
  · rename_i a rest
    simp only [Bool.and_eq_true] at h
    obtain ⟨-, h⟩ := h
    split at h
    · rename_i l hl
      have hlm : l ∈ a :: rest := List.mem_of_getLast? hl
      simp only [Bool.or_eq_true] at h
      rcases h with h | h
      · simp only [Bool.and_eq_true, Option.isNone_iff_eq_none] at h
        obtain ⟨hg, h⟩ := h
        split at h
        · rename_i ap hap
          refine ⟨l, hlm, hg, ap, hap, ?_⟩
          cases ap <;> simp_all [ArmPat.isCatch, armMatch]
        · cases h
      · simp only [List.all_eq_true, List.any_eq_true, Bool.and_eq_true, Option.isNone_iff_eq_none] at h
        obtain ⟨a', ha', hg, hc⟩ := h (C', tag', fl') (lookup_mem hlk')
        cases hap : armPat cs a'.1 with
        | none => rw [hap] at hc; cases hc
        | some ap =>
          rw [hap] at hc
          refine ⟨a', ha', hg, ap, hap, ?_⟩
          cases ap <;> simp_all [ArmPat.case?, armMatch]
    · cases h

/-- A `match`'s arms check that no local is named `_subj` (their first is an extractor). -/
theorem lowerArms_subj {K : Nat} {sg : Sigs} {r : Option Kind} {κ : String → Option Kind} {T : String} {cs : Cases}
    {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} {k : Kind} {ch : List Stmt}
    (hok : armsOK cs arms = true) (hch : lowerArms K sg r κ T cs 0 arms = some (k, ch)) : κ subjName = none := by
  cases arms with
  | nil => simp [armsOK] at hok
  | cons a rest =>
    obtain ⟨p, gd, b⟩ := a
    obtain ⟨ap, tl, hap, hn, -⟩ := lowerArms_cons hch
    simp only [armsOK, Bool.and_eq_true] at hok
    rw [hap] at hok
    cases ap with
    | ext C fl bs =>
      simp only [ArmPat.namesOK, Bool.and_eq_true, beq_iff_eq] at hn
      exact hn.1.1.2
    | _ => simp at hok

section MatchMain
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **A tail `match`**, from its parts one level down: galaspec's step for the `match` pays
    for every arm's prefix GoCore runs before the arm that matches (`matchCost ≤ S`). -/
theorem matchTSim_of' (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d)
    (ihT : TailSim ds cx P K sg d) (hL : LitsTSim ds cx P K sg d) : MatchTSim ds cx P K sg d := by
  intro r κ x arms k ls hl s g env hi hsg N hN
  rcases lowerT_mtch K sg hl with ⟨T, cs, lx, ch, hlx, hse, hok, hcost, hKm, hch, rfl⟩ |
    ⟨kb, lx, ch, hlx, hkb, hκS, hKm, hch, rfl⟩
  rotate_left
  · exact hL r κ x arms kb lx ch k hlx hkb hκS hKm hch s g env hi hsg N hN
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ kk =>
  rw [eval_mtch_run ds d kk x arms s hs]
  have hS1 := sg.S_pos
  simp only [matchCost, matchK] at hcost hKm
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 77 := ⟨N - 77, by rw [Nat.mul_succ] at hN; omega⟩
  have hE := ihE κ x (.sealed_ T cs) lx hlx { s with steps := kk } g env.push (inv3_push cx P sg hi)
    (by show sg.S * kk ≤ g.steps; rw [hs, Nat.mul_succ] at hsg; omega) (M + 70) (by rw [Nat.mul_succ] at hN; omega)
  -- the outer blocks pass a stop on
  have hpass : ∀ e g'', (execStmts cx (M + 74) env.push [defineS subjName lx, .block ch]).run.run g = (.error e, g'') →
      (execStmts cx (M + 77) env [.block [defineS subjName lx, .block ch]]).run.run g = (.error e, g'') := by
    intro e g'' h
    rw [show M + 77 = (M + 76) + 1 from rfl]
    apply execStmts_one_err
    rw [show M + 76 = (M + 75) + 1 from rfl, execStmt_block, show M + 75 = (M + 74) + 1 from rfl, execBlock_run, h]
    rfl
  rcases hr : (Spec.eval ds d x).run.run { s with steps := kk } with ⟨_ | v, t⟩
  · rename_i er
    rw [hr] at hE
    cases er with
    | panic pc m =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
      refine ⟨pv, g', hpass _ _ ?_, hp, ho, hgf⟩
      rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 69) + 4 from rfl, defineS,
        execStmt_define_err cx (M + 69) env.push subjName lx g g' _ (rhsSimple_ta (lowerC_simple _ _ _ hlx))
          (rhsSimple_ix (lowerC_simple _ _ _ hlx)) hg]
    | ret => exact hE.elim
    | _ => trivial
  · rw [hr] at hE
    obtain ⟨w, gx, hg, hkv, -, hsf, hgf, hsp⟩ := hE
    simp only
    have hres : w.results = [w] := by
      obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv; rfl
    have hsn : subjName ≠ "_" := by decide
    have hdef := execStmts_define cx M env.push subjName lx [.block ch] g gx w hsn (by simp [Env.push])
      (rhsSimple_ta (lowerC_simple _ _ _ hlx)) (rhsSimple_ix (lowerC_simple _ _ _ hlx)) hg hres
    let env1 := env.push.bind subjName gx.cells.size
    have hκS : κ subjName = none := lowerArms_subj hok hch
    have hi1 : Inv3 cx P sg κ t.toCore (declG w gx) env1 :=
      inv3_tmpN (inv3_frame (inv3_push cx P sg hi) hsf hgf) subjName (by decide) hκS w
    have hcell : (declG w gx).cells[gx.cells.size]? = some w := by
      obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv
      simp [declG]; rfl
    obtain ⟨hl0, -, -⟩ := sframe_parts hsf
    have hA := arms_sim ds cx P K sg d hF ihE ihT r κ T cs hse s g hsg v w hkv arms 0 k ch hch (covers_of_armsOK hok hkv)
      t (declG w gx) env1.push gx.cells.size (inv3_push cx P sg hi1) (by simp [Env.push])
      (by rw [Env.lookup_push]; simp [env1, Env.lookup_bind _ _ _ _ hsn]) hcell hl0 hsf
      (gframe_trans hgf (gframe_push _ _ _))
      (by
        show g.steps + sg.S * t.steps + 12 * arms.length + 1 ≤ gx.steps + sg.S * s.steps
        have := hsp
        simp only [SpentN] at this
        rw [hs, Nat.mul_succ]; omega)
      (M + 71) (by rw [Nat.mul_succ] at hN; omega)
    refine resT_err (fun e g'' h => hpass e g'' ?_) hA
    rw [hdef, show M + 74 = (M + 73) + 1 from rfl]
    apply execStmts_one_err
    rw [show M + 73 = (M + 72) + 1 from rfl, execStmt_block, show M + 72 = (M + 71) + 1 from rfl, execBlock_run, h]
    rfl

end MatchMain

/-! ## `pats_correct` -/

theorem armMatch_ext (C : String) (fl : List (String × BKind)) (bs : List (Option String)) (sv : Spec.Val) :
    armMatch (.ext C fl bs) sv = (caseMatch C sv).map (bindsOf bs) := by
  cases sv <;> simp only [armMatch, caseMatch, Option.map]
  split <;> rfl

/-- **`pats_correct`: an extractor arm's pattern means the same on both sides.** galaspec's
    `matchPat` on a case value of the sealed type gives `(caseMatch C sv).map (bindsOf bs)`:
    the bindings when the value is case `C`, else no match. GoCore's run of the arm's prefix
    (`armPre`: `Unapply`, `IsDefined`, `Value.Get`, the binders' field reads), in exactly
    `armCost` steps (at most `12`, `armCost_le`), leaves the arm's test temporary holding
    whether that match succeeded, and each binder's temporary the Go value of the field the
    binding gives it. -/
theorem pats_correct {ds : Spec.Decls} {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String}
    {cs : Cases} {vs : List Spec.Variant} (hT : ds.sealeds.lookup T = some vs) (hcs : casesOf 1 vs = some cs)
    (hTg : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {pat : Spec.Pat} {C : String}
    {fl : List (String × BKind)} {bs : List (Option String)} (hp : armPat cs pat = some (.ext C fl bs))
    {tag : Nat} (hu : UnapplyOK cx pm T C cs tag fl)
    (hbn : (bs.filterMap id).Nodup) {P : String} {sg : Sigs} {κ : String → Option Kind}
    (i M : Nat) (env : Env) (c : Spec.Core) (g : St) (rest : List Stmt)
    (hi : Inv3 cx P sg κ c g env) (hpk : env.pkg = "main") (hlC : env.lookup C = none)
    (hfresh : env.scopes.headD [] = []) (hκ : ∀ y ∈ armTmps i fl bs, κ y = none)
    (scell : Nat) (hsub : env.lookup subjName = some scell) {C' : String} {tag' : Nat}
    {fl' : List (String × BKind)} {fs : List Spec.Val} (hl' : cs.lookup C' = some (tag', fl')) (hb : BVals fl' fs)
    (w : Val) (hkv : KV (.sealed_ T cs) (.sealed T C' fs) w) (hc : g.cells[scell]? = some w)
    (L G : Spec.Env) (j : Nat) (hj : g.steps = j + armCost fl bs (caseMatch C (.sealed T C' fs)).isSome) :
    (Spec.matchPat ds L G pat (.sealed T C' fs)).run.run c =
        (.ok ((caseMatch C (.sealed T C' fs)).map (bindsOf bs)), c) ∧
      ∃ env' g', (execStmts cx (M + 74) env (armPre i C fl bs ++ rest)).run.run g =
          (execStmts cx (M + 74) env' rest).run.run g' ∧ g'.steps = j ∧
        (∃ cl, env'.lookup (tmpName (if fl.isEmpty then i else i + 1)) = some cl ∧
          g'.cells[cl]? = some (.bool .bool (caseMatch C (.sealed T C' fs)).isSome)) ∧
        (∀ fs', caseMatch C (.sealed T C' fs) = some fs' → ∀ x m, bs[m]? = some (some x) → ∃ cl,
          env'.lookup (binderTmp x) = some cl ∧ g'.cells[cl]? = some (baseGo (fs'.getD m .unit))) := by
  refine ⟨by rw [matchPat_arm hT hcs hp hl' hb L G c, armMatch_ext], ?_⟩
  obtain ⟨-, hbl, hbok⟩ := armPat_ext hp
  obtain ⟨env', g', hr, -, hs, -, -, -, -, ht, hbt⟩ :=
    armPre_go h hTg hnd hu bs hbl hbn hbok i M env c g rest hi hpk hlC hfresh hκ scell hsub _ w hkv hc j hj
  exact ⟨env', g', hr, hs, ht, hbt⟩

end Gala.M5
