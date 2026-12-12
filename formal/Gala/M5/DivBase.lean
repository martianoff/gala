/-
  # M5, step 3d (c): divergence

  docs/FORMAL_SEMANTICS.MD, M5. Steps 3a to 3c relate galaspec's runs that end to GoCore's
  (`calls_correct`), with GoCore given at least galaspec's steps. This file adds the other
  direction of the count, a lower bound: galaspec spends at most `Q` times GoCore's steps
  plus the size of the code it starts on (`Stut`), `Q` a constant of the program (`kszOf`:
  the largest function body's size, plus one). From it: galaspec running out of steps with
  `Q * (m + 1) + esz e` of them is GoCore running out with `m` (`calls_fuel`), and galaspec
  running out at every budget is GoCore never ending normally, at any depth and any budget
  (`calls_diverge`).

  The fuel claim gives GoCore a small budget, the forward theorems a large one. A part of
  the code that galaspec finishes is related at a large budget (`shift k g`) and brought
  back down with step 3d (a)'s `simAll`: with fewer steps GoCore either runs out on that
  part, or ends it as with more, the same number of steps fewer (`down`).
-/
import Gala.M5.Loop
import Gala.M5.Prog
import Gala.M5.GoFuel
namespace Gala.M5
open Gala.GoCore.Full

/-! ## Sizes and the program's constant -/

mutual
/-- An expression's size: one for each node. galaspec's `eval` ticks once per node it
    evaluates, and evaluates each node at most once outside calls, so this bounds the steps
    galaspec spends on `e`'s own nodes. -/
def esz : Spec.Expr → Nat
  | .lit _ | .name _ | .unsupported _ => 1
  | .unary _ e | .select e _ | .paren e | .named _ e | .incdec _ e => esz e + 1
  | .binary _ l r => esz l + esz r + 1
  | .call f as => esz f + eszs as + 1
  | .tuple es | .block es | .interp es => eszs es + 1
  | .ifExpr c a b => esz c + esz a + esz b + 1
  | .mtch x cs => esz x + eszArms cs + 1
  | .ifStmt c a b => esz c + esz a + eszOpt b + 1
  | .ret v => eszOpt v + 1
  | .assign _ ts vs => eszs ts + eszs vs + 1
  | .decl _ _ _ _ vs => eszs vs + 1
  | .lambda _ _ b => esz b + 1
/-- A list's: the sum. -/
def eszs : List Spec.Expr → Nat
  | [] => 0
  | e :: es => esz e + eszs es
/-- An optional expression's. -/
def eszOpt : Option Spec.Expr → Nat
  | none => 0
  | some e => esz e
/-- A `match`'s arms': guards and bodies. -/
def eszArms : List (Spec.Pat × Option Spec.Expr × Spec.Expr) → Nat
  | [] => 0
  | (_, g, b) :: cs => eszOpt g + esz b + eszArms cs
end

/-- How many of a function's parameters have a default: a call may fill each with one
    galaspec step that GoCore matches with none (step M7). -/
def ndflt (dflts : List (Option Spec.Expr)) : Nat := (dflts.filter Option.isSome).length

/-- A function's share of `Q`: its body's size and its defaults. -/
def fsz (F : Spec.Func) : Nat := esz F.body + ndflt F.defaults

/-- `Q` bounds the steps one GoCore step pays for: at least one, and more than every
    function body's size and its defaults (the steps galaspec spends on a call's body and on
    the defaults it fills, while GoCore takes the call's one step). -/
def KszOK (ds : Spec.Decls) (Q : Nat) : Prop :=
  1 ≤ Q ∧ ∀ f F, ds.funcs.lookup f = some F → esz F.body + ndflt F.defaults + 1 ≤ Q

/-- **The program's constant**: the largest function body's size and defaults, plus one. -/
def kszOf (ds : Spec.Decls) : Nat :=
  ds.funcs.foldl (fun m p => max m (fsz p.2)) 0 + 1

theorem foldl_max_ge : ∀ (l : List (String × Spec.Func)) (m : Nat),
    m ≤ l.foldl (fun m p => max m (fsz p.2)) m
  | [], _ => Nat.le_refl _
  | _ :: l, _ => Nat.le_trans (Nat.le_max_left _ _) (foldl_max_ge l _)

theorem foldl_max_mem : ∀ (l : List (String × Spec.Func)) (m : Nat) (p : String × Spec.Func), p ∈ l →
    fsz p.2 ≤ l.foldl (fun m p => max m (fsz p.2)) m
  | [], _, _, h => nomatch h
  | q :: l, m, p, h => by
    rcases List.mem_cons.mp h with rfl | h
    · exact Nat.le_trans (Nat.le_max_right _ _) (foldl_max_ge l _)
    · exact foldl_max_mem l _ p h

/-- `kszOf` is such a constant. -/
theorem kszOf_ok (ds : Spec.Decls) : KszOK ds (kszOf ds) :=
  ⟨Nat.succ_le_succ (Nat.zero_le _), fun f F h =>
    Nat.succ_le_succ (foldl_max_mem ds.funcs 0 (f, F) (lookup_mem h))⟩

/-! ## The call-free parts' cost -/

section Cost
open Spec (H M eval)

/-- `x` spends at most `n` steps. -/
def Spend (n : Nat) (x : M α) : Prop := ∀ s, s.steps ≤ (x.run.run s).2.steps + n

/-- `x` runs out of fuel only when started with fewer than `n` steps. -/
def FuelLt (n : Nat) (x : M α) : Prop := ∀ s, (x.run.run s).1 = .error .fuel → s.steps < n

/-- A step-free computation that never runs out of fuel. -/
def HNoFuel (x : H α) : Prop := ∀ c, (x.run.run c).1 ≠ .error .fuel

theorem spend_mono {n m : Nat} {x : M α} (h : Spend n x) (hle : n ≤ m) : Spend m x :=
  fun s => Nat.le_trans (h s) (Nat.add_le_add_left hle _)
theorem fuelLt_mono {n m : Nat} {x : M α} (h : FuelLt n x) (hle : n ≤ m) : FuelLt m x :=
  fun s hs => Nat.lt_of_lt_of_le (h s hs) hle
theorem spend_pure (a : α) : Spend 0 (pure a : M α) := fun _ => Nat.le_refl _
theorem fuelLt_pure (a : α) : FuelLt 0 (pure a : M α) := fun _ h => nomatch h
theorem spend_liftM (x : H α) : Spend 0 (liftM x : M α) := fun s => by
  rw [Spec.run_liftM]; exact Nat.le_refl _
theorem fuelLt_liftM {x : H α} (hx : HNoFuel x) : FuelLt 0 (liftM x : M α) := fun s h => by
  rw [Spec.run_liftM] at h; exact absurd h (hx _)
theorem spend_tick : Spend 1 Spec.tick := fun s => by
  rcases s with ⟨c, n⟩; cases n <;> simp [tick_run]
theorem fuelLt_tick : FuelLt 1 Spec.tick := fun s h => by
  rcases s with ⟨c, n⟩; cases n <;> simp_all [tick_run]
theorem spend_bind {a b : Nat} {x : M α} {f : α → M β} (hx : Spend a x) (hf : ∀ v, Spend b (f v)) :
    Spend (a + b) (x >>= f) := fun s => by
  rw [Spec.run_bind_eq]
  rcases h : x.run.run s with ⟨r, t⟩
  have := hx s; rw [h] at this
  cases r with
  | error => simp only at this ⊢; omega
  | ok v => have h2 := hf v t; simp only at this h2 ⊢; omega
theorem fuelLt_bind {a b : Nat} {x : M α} {f : α → M β} (hs : Spend a x) (hx : FuelLt a x)
    (hf : ∀ v, FuelLt b (f v)) : FuelLt (a + b) (x >>= f) := fun s => by
  rw [Spec.run_bind_eq]
  rcases h : x.run.run s with ⟨r, t⟩
  have h1 := hs s; rw [h] at h1
  cases r with
  | error e => intro he; simp only at he; have := hx s (by rw [h]; simpa using he); omega
  | ok v => intro he; have := hf v t he; simp only at h1; omega

theorem hnf_unop (op : String) (v : Spec.Val) : HNoFuel (Spec.unop op v) := by
  intro c; unfold Spec.unop; split <;> exact fun h => nomatch h
theorem hnf_intLit (n : Int) : HNoFuel (Spec.intLit n) := by
  intro c; unfold Spec.intLit; split <;> exact fun h => nomatch h
theorem hnf_binop (op : String) (a b : Spec.Val) : HNoFuel (Spec.binop op a b) := by
  intro c; unfold Spec.binop
  split <;> (try split) <;> (try split) <;> exact fun h => nomatch h
theorem hnf_asBool (v : Spec.Val) : HNoFuel (Spec.asBool v) := by
  intro c; unfold Spec.asBool; split <;> exact fun h => nomatch h
theorem hnf_deref (v : Spec.Val) : HNoFuel (Spec.deref v) := by
  intro c; unfold Spec.deref; split
  · rw [Spec.run_get_bind]; split <;> exact fun h => nomatch h
  · exact fun h => nomatch h

theorem hnf_getCore : HNoFuel Spec.getCore := fun _ h => nomatch h

theorem spend_throw (e : Spec.Stop) : Spend 0 (throw e : M α) := fun _ => Nat.le_refl _

/-- **A call-free part's cost**: galaspec spends at most its size. -/
theorem eval_spend (ds : Spec.Decls) : ∀ (e : Spec.Expr) (d : Nat), CFShape e → Spend (esz e) (eval ds d e)
  | e, 0, _ => by rw [eval.eq_def]; exact spend_mono (spend_throw _) (Nat.zero_le _)
  | .lit l, d + 1, _ => by
    rw [eval.eq_def]
    refine spend_mono (spend_bind spend_tick fun _ => (?_ : Spend 0 _)) (by simp [esz])
    cases l <;> first | exact spend_liftM _ | exact spend_pure _
  | .name x, d + 1, _ => by
    rw [eval.eq_def]
    refine spend_mono (spend_bind spend_tick fun _ => (?_ : Spend 0 _)) (by simp [esz])
    dsimp only
    refine spend_mono (spend_bind (spend_liftM _) fun _ => (?_ : Spend 0 _)) (by omega)
    split <;> (try split) <;> first | exact spend_liftM _ | exact spend_pure _
  | .paren x, d + 1, h => by
    have ih := eval_spend ds x d h
    rw [eval.eq_def]
    exact spend_mono (spend_bind spend_tick fun _ => ih) (by simp [esz]; omega)
  | .unary op x, d + 1, h => by
    have ih := eval_spend ds x d h
    rw [eval.eq_def]
    refine spend_mono (spend_bind spend_tick fun _ => (?_ : Spend (esz x) _)) (by simp [esz]; omega)
    dsimp only
    split
    all_goals first
      | with_reducible exact spend_mono (spend_liftM _) (Nat.zero_le _)
      | with_reducible exact spend_bind ih fun _ => spend_liftM _
      | (rename_i hh; obtain ⟨rfl, rfl⟩ := hh; exact spend_bind ih fun _ => spend_liftM _)
      | (exfalso; simp_all; done)
  | .binary op l r, d + 1, h => by
    have ihl := eval_spend ds l d h.1
    have ihr := eval_spend ds r d h.2
    rw [eval.eq_def]
    refine spend_mono (spend_bind spend_tick fun _ => (?_ : Spend (esz l + esz r) _)) (by simp [esz]; omega)
    dsimp only
    split
    case h_11 | h_12 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      refine spend_bind ihl fun _ => spend_mono (spend_bind (spend_liftM _) fun b => (?_ : Spend (esz r) _)) (by omega)
      split <;> first
        | exact spend_mono (spend_bind ihr fun _ => spend_bind (spend_liftM _) fun _ => spend_pure _) (by omega)
        | exact spend_mono (spend_pure _) (Nat.zero_le _)
    case h_13 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      exact spend_bind ihl fun _ => spend_mono (spend_bind ihr fun _ => spend_liftM _) (by omega)
    all_goals (exfalso; simp_all)
  | .call .., _ + 1, h | .select .., _ + 1, h | .tuple _, _ + 1, h | .ifExpr .., _ + 1, h | .mtch .., _ + 1, h
  | .block _, _ + 1, h | .ifStmt .., _ + 1, h | .ret _, _ + 1, h | .assign .., _ + 1, h | .incdec .., _ + 1, h
  | .decl .., _ + 1, h | .interp _, _ + 1, h | .lambda .., _ + 1, h | .named .., _ + 1, h
  | .unsupported _, _ + 1, h => h.elim

/-- **A call-free part runs out of fuel** only when started with fewer steps than its size,
    given at least its size in depth. -/
theorem eval_fuelLt (ds : Spec.Decls) : ∀ (e : Spec.Expr) (d : Nat), CFShape e → esz e ≤ d →
    FuelLt (esz e) (eval ds d e)
  | .lit l, d + 1, _, _ => by
    rw [eval.eq_def]
    refine fuelLt_mono (fuelLt_bind spend_tick fuelLt_tick fun _ => (?_ : FuelLt 0 _)) (by simp [esz])
    cases l <;> first | exact fuelLt_liftM (hnf_intLit _) | exact fuelLt_pure _
  | .name x, d + 1, _, _ => by
    rw [eval.eq_def]
    refine fuelLt_mono (fuelLt_bind spend_tick fuelLt_tick fun _ => (?_ : FuelLt 0 _)) (by simp [esz])
    dsimp only
    refine fuelLt_mono (fuelLt_bind (spend_liftM _) (fuelLt_liftM hnf_getCore) fun _ => (?_ : FuelLt 0 _)) (by omega)
    split <;> (try split) <;>
      first
      | exact fuelLt_liftM (hnf_deref _)
      | exact fuelLt_pure _
      | (refine fuelLt_liftM fun c => ?_; unfold Spec.unresolved; split <;> exact fun h => nomatch h)
      | exact fuelLt_liftM fun c h => nomatch h
  | .paren x, d + 1, h, hd => by
    have ih := eval_fuelLt ds x d h (by simp [esz] at hd; omega)
    rw [eval.eq_def]
    exact fuelLt_mono (fuelLt_bind spend_tick fuelLt_tick fun _ => ih) (by simp [esz]; omega)
  | .unary op x, d + 1, h, hd => by
    have ihs := eval_spend ds x d h
    have ih := eval_fuelLt ds x d h (by simp [esz] at hd; omega)
    rw [eval.eq_def]
    refine fuelLt_mono (fuelLt_bind spend_tick fuelLt_tick fun _ => (?_ : FuelLt (esz x) _)) (by simp [esz]; omega)
    dsimp only
    split
    all_goals first
      | with_reducible exact fuelLt_mono (fuelLt_liftM (hnf_intLit _)) (Nat.zero_le _)
      | with_reducible exact fuelLt_bind ihs ih fun _ => fuelLt_liftM (hnf_unop _ _)
      | (rename_i hh; obtain ⟨rfl, rfl⟩ := hh; exact fuelLt_bind ihs ih fun _ => fuelLt_liftM (hnf_unop _ _))
      | (exfalso; simp_all; done)
  | .binary op l r, d + 1, h, hd => by
    have ihsl := eval_spend ds l d h.1
    have ihsr := eval_spend ds r d h.2
    have ihl := eval_fuelLt ds l d h.1 (by simp [esz] at hd; omega)
    have ihr := eval_fuelLt ds r d h.2 (by simp [esz] at hd; omega)
    rw [eval.eq_def]
    refine fuelLt_mono (fuelLt_bind spend_tick fuelLt_tick fun _ => (?_ : FuelLt (esz l + esz r) _))
      (by simp [esz]; omega)
    dsimp only
    split
    case h_11 | h_12 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      refine fuelLt_bind ihsl ihl fun _ => fuelLt_mono (fuelLt_bind (spend_liftM _) (fuelLt_liftM (hnf_asBool _))
        fun b => (?_ : FuelLt (esz r) _)) (by omega)
      split <;> first
        | exact fuelLt_mono (fuelLt_bind ihsr ihr fun _ => fuelLt_bind (spend_liftM _)
            (fuelLt_liftM (hnf_asBool _)) fun _ => fuelLt_pure _) (by omega)
        | exact fuelLt_mono (fuelLt_pure _) (Nat.zero_le _)
    case h_13 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      exact fuelLt_bind ihsl ihl fun _ => fuelLt_mono (fuelLt_bind ihsr ihr fun _ => fuelLt_liftM (hnf_binop _ _ _)) (by omega)
    all_goals (exfalso; simp_all)
  | .lit _, 0, _, hd | .name _, 0, _, hd | .paren _, 0, _, hd | .unary .., 0, _, hd | .binary .., 0, _, hd => by
    simp [esz] at hd
  | .call .., _, h, _ | .select .., _, h, _ | .tuple _, _, h, _ | .ifExpr .., _, h, _ | .mtch .., _, h, _
  | .block _, _, h, _ | .ifStmt .., _, h, _ | .ret _, _, h, _ | .assign .., _, h, _ | .incdec .., _, h, _
  | .decl .., _, h, _ | .interp _, _, h, _ | .lambda .., _, h, _ | .named .., _, h, _
  | .unsupported _, _, h, _ => h.elim

end Cost

/-! ## The lower bound, and coming down from a larger budget -/

/-- **galaspec spends at most `Q` times GoCore's steps, plus `z`**: where galaspec ends
    with a value or a `return`. -/
def Stut (Q z : Nat) (s : Spec.St) (g : St) : Except Spec.Stop β × Spec.St → Except Stop α × St → Prop
  | (.ok _, s'), (_, g') => s.steps + Q * g'.steps ≤ s'.steps + Q * g.steps + z
  | (.error (.ret _), s'), (_, g') => s.steps + Q * g'.steps ≤ s'.steps + Q * g.steps + z
  | _, _ => True

/-- With fewer steps, a computation runs out, or ends as with more, that many steps fewer. -/
theorem down {x : GM α} {k : Nat} (hx : GSim k x x) (g : St) {r : Except Stop α} {g1 : St}
    (h : x.run.run (shift k g) = (r, g1)) :
    (x.run.run g).1 = .error .fuel ∨ ∃ g0, x.run.run g = (r, g0) ∧ g1 = shift k g0 := by
  rcases hg : x.run.run g with ⟨r0, g0⟩
  cases r0 with
  | error e =>
    cases e with
    | fuel => exact .inl rfl
    | _ =>
      have := hx.prop g (by rw [hg]; trivial)
      rw [hg, h] at this
      cases this
      exact .inr ⟨g0, rfl, rfl⟩
  | ok a =>
    have := hx.prop g (by rw [hg]; trivial)
    rw [hg, h] at this
    cases this
    exact .inr ⟨g0, rfl, rfl⟩

theorem inv3_shift {cx : Ctx} {P : String} {sg : Sigs} {κ : String → Option Kind} {c : Spec.Core}
    {g : St} {env : Env} (k : Nat) : Inv3 cx P sg κ c (shift k g) env ↔ Inv3 cx P sg κ c g env :=
  ⟨fun h => inv3_same cx P sg h rfl rfl rfl, fun h => inv3_same cx P sg h rfl rfl rfl⟩

theorem gframe_shift {g g' : St} (k : Nat) : GFrame (shift k g) (shift k g') ↔ GFrame g g' := by
  rcases g with ⟨⟩; rcases g' with ⟨⟩
  simp only [GFrame, shift, St.mk.injEq]
  constructor <;> rintro ⟨h1, h2, h3, h4, h5, h6⟩ <;> exact ⟨h1, h2, h3, h4, by omega, h6⟩


/-! ## GoCore runs out of fuel -/

theorem gtick_zero (g : St) (hk : g.steps = 0) : ((tick : GM Unit).run.run g).1 = .error .fuel := by
  obtain ⟨cells, types, cl, out, steps, pr, gl, de, re, ma⟩ := g
  simp only at hk; subst hk; rfl

theorem grun_bind_fuel {x : GM α} {f : α → GM β} {g : St} (h : (x.run.run g).1 = .error .fuel) :
    ((x >>= f).run.run g).1 = .error .fuel := by
  rw [grun_bind]
  rcases hx : x.run.run g with ⟨r, t⟩
  rw [hx] at h; simp only at h; subst h; rfl

/-- A call with no step left runs out of fuel. -/
theorem callBody_zero (c : Ctx) (n : Nat) (P : String) (fi : Nat) (xks : List (String × Kind))
    (ρ : Kind) (body : List Stmt) (vs : List Val) (g : St) (hk : g.steps = 0) :
    ((callBody c (n + 3) (calleeEnv P fi) (lowerSigOf xks ρ) (some body) none vs false).run.run g).1 =
      .error .fuel := by
  rw [show n + 3 = (n + 2).succ from rfl, lowerSigOf, callBody.eq_2]
  exact grun_bind_fuel (gtick_zero g hk)

/-- A call whose body runs out of fuel runs out of fuel. -/
theorem callBody_fuel (c : Ctx) (n : Nat) (P : String) (fi : Nat) (xks : List (String × Kind))
    (ρ : Kind) (hρ : KindP c P ρ) (body : List Stmt) (vs : List Val) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (hargs : ArgsRel c P xks vs) (hnames : ∀ k, k.base = true → nameOwner c (calleeEnv P fi) (kindName k) = none) (g1 : St)
    (hb : (execStmts c (n + 2) (paramsBound xks vs (calleeEnv P fi).push { g with steps := k }).1 body).run.run
      { (paramsBound xks vs (calleeEnv P fi).push { g with steps := k }).2 with
        defers := [] :: g.defers } = (.error .fuel, g1)) :
    ((callBody c (n + 3) (calleeEnv P fi) (lowerSigOf xks ρ) (some body) none vs false).run.run g).1 =
      .error .fuel := by
  rw [show n + 3 = (n + 2).succ from rfl, lowerSigOf, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [List.flatMap_map, List.isEmpty_cons, Bool.false_eq_true, ite_false, List.map_cons,
    List.map_nil, flatMap_single, List.flatMap_cons, List.flatMap_nil, List.isEmpty_nil, ite_true,
    List.append_nil]
  simp only [List.length_map, argsRel_length hargs, bne_self_eq_false, Bool.false_eq_true, ite_false]
  rw [grun_bind, forIn_steps _ paramStep (fun a => ∃ k v, a.1.2 = .ident (kindName k) ∧ KindP c P k ∧ KV k v a.2)
    ?step _ _ _ (zip_args hargs)]
  case step =>
    rintro ⟨⟨x, te⟩, w⟩ env g' ⟨k', v', hte, hk', hv'⟩
    simp only at hte; subst hte
    exact param_iter c n P fi hnames x k' v' w hk' hv' env g'
  have hty : ∀ g', (evalType c (n + 2) (calleeEnv P fi) (.ident (kindName ρ))).run.run g' = (.ok (kindTy ρ), g') :=
    fun g' => evalType_kindP n (calleeEnv P fi) ρ hρ rfl (by simp [calleeEnv, Env.lookup]) rfl hnames g'
  simp only [List.mapM_cons, List.mapM_nil, grun_bind, hty, run_pureM, List.zip_cons_cons, List.zip_nil_right,
    List.forIn_cons, List.forIn_nil, emptyStr_isEmpty, Bool.not_true, Bool.false_eq_true, ite_false,
    gtryCatch, gget_run, gmodify_run, foldl_paramStep_defers]
  simp only [paramsBound] at hb
  simp only [hb]
  rfl

/-! ## A call's resolved arguments' size (step M7) -/

theorem esz_pos (e : Spec.Expr) : 1 ≤ esz e := by
  cases e <;> simp only [esz] <;> omega

theorem length_le_eszs : ∀ l : List Spec.Expr, l.length ≤ eszs l
  | [] => Nat.le_refl _
  | e :: l => by simp only [List.length_cons, eszs]; have := esz_pos e; have := length_le_eszs l; omega

theorem eszs_append : ∀ l1 l2 : List Spec.Expr, eszs (l1 ++ l2) = eszs l1 + eszs l2
  | [], _ => by simp [eszs]
  | e :: l1, l2 => by simp only [List.cons_append, eszs, eszs_append l1 l2]; omega

theorem eszs_lits : ∀ l : List Spec.Expr, (∀ e ∈ l, litArg e = true) → eszs l = l.length
  | [], _ => rfl
  | e :: l, h => by
    have he := h e (by simp)
    have ih := eszs_lits l (fun x hx => h x (by simp [hx]))
    obtain ⟨c, rfl⟩ : ∃ c, e = .lit c := by cases e <;> simp [litArg] at he; exact ⟨_, rfl⟩
    simp [eszs, esz, ih]; omega

theorem length_filter_mono {α : Type} {p q : α → Bool} : ∀ l : List α, (∀ x ∈ l, p x = true → q x = true) →
    (l.filter p).length ≤ (l.filter q).length
  | [], _ => Nat.le_refl _
  | a :: l, h => by
    have ih := length_filter_mono l (fun x hx => h x (by simp [hx]))
    have ha := h a (by simp)
    cases hp : p a <;> cases hq : q a <;> simp [hp, hq] <;> simp [hp, hq] at ha <;> omega

theorem ndflt_range : ∀ (dflts : List (Option Spec.Expr)) (n : Nat),
    ((List.range n).filter fun j => (dflts.getD j none).isSome).length ≤ ndflt dflts
  | [], n => by simp [ndflt]
  | _ :: _, 0 => by simp
  | d :: ds, n + 1 => by
    rw [List.range_succ_eq_map, List.filter_cons, List.filter_map]
    have ih := ndflt_range ds n
    have hc : ((fun j => ((d :: ds).getD j none).isSome) ∘ Nat.succ) = fun j => (ds.getD j none).isSome := by
      funext j; simp
    rw [hc]
    unfold ndflt at ih ⊢
    cases hd : d with
    | none => simp; exact ih
    | some e => simp; exact ih

/-- **A call's resolved arguments**: those written (in the order written), then literals,
    within the call's size and the callee's defaults. -/
theorem resolve_split {ar : Option (List String × List (Option Spec.Expr))} {F : Spec.Func}
    {args args' : List Spec.Expr} (har : ar = none ∨ ar = some (F.params.map (·.name), F.defaults))
    (hr : resolveArgs ar args = some args') :
    ∃ L1 L2, args' = L1 ++ L2 ∧ (∀ e ∈ L2, litArg e = true) ∧ eszs L1 ≤ eszs args ∧
      eszs L1 + L2.length ≤ eszs args + ndflt F.defaults := by
  rcases har with rfl | rfl
  · simp only [resolveArgs, Option.some.injEq] at hr; subst hr
    exact ⟨args, [], by simp, by simp, Nat.le_refl _, by simp⟩
  simp only [resolveArgs] at hr
  split at hr
  · cases hr
  rename_i slots hs
  obtain ⟨hsl, hlt, hnd⟩ := argSlots_facts hs
  generalize hn : (F.params.map (·.name)).length = n at hr hlt
  have hcnt := ndflt_range F.defaults n
  split at hr
  · rename_i hA
    obtain ⟨D, hD, rfl⟩ := Option.map_eq_some_iff.mp hr
    have hu : args.map Spec.unnamed = args := map_unnamed args (fun a ha => by
      have := List.all_eq_true.mp hA.2 a ha; simpa using this)
    rw [hu]
    obtain ⟨hDl, hDi⟩ := mapM_option _ _ _ hD
    simp only [List.length_range'] at hDl
    have hmn : args.length ≤ n := by
      rcases Nat.eq_zero_or_pos args.length with h | h
      · omega
      · have := hlt (args.length - 1) (by rw [hA.1, List.mem_range]; omega); omega
    refine ⟨args, D, rfl, fun e he => ?_, Nat.le_refl _, ?_⟩
    · obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp he
      exact (dfltLit_some (by have := hDi i (by simp; omega) hi; simpa using this)).2
    · have hsub : ((List.range' args.length (n - args.length)).filter fun j => (F.defaults.getD j none).isSome).length
          = n - args.length := by
        rw [List.filter_eq_self.mpr]
        · simp
        · intro j hj
          obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp hj
          have := hDi i hi (by rw [hDl]; simpa using hi)
          obtain ⟨h1, -⟩ := dfltLit_some this
          rw [h1]; rfl
      have hsplit : List.range n = List.range args.length ++ List.range' args.length (n - args.length) := by
        rw [List.range_eq_range', List.range_eq_range']
        have := (List.range'_append_1 (s := 0) (m := args.length) (n := n - args.length)).symm
        rw [Nat.zero_add, show args.length + (n - args.length) = n by omega] at this
        exact this
      rw [hsplit, List.filter_append, List.length_append] at hcnt
      omega
  split at hr
  · rename_i hU
    obtain ⟨hal, hai⟩ := mapM_option _ _ _ hr
    simp only [List.length_range] at hal
    obtain ⟨hleft, hsn⟩ := count_left_out n slots hnd hlt
    refine ⟨[], args', rfl, fun e he => ?_, by simp [eszs], ?_⟩
    · obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp he
      have hg := hai i (by simp; omega) hi
      simp only [List.getElem_range] at hg
      revert hg
      generalize (List.map Spec.unnamed args) = U at hU
      intro hg
      cases hl' : (slots.zip U).lookup i with
      | some a =>
        rw [hl'] at hg; simp only [Option.orElse_some, Option.some.injEq] at hg; subst hg
        exact List.all_eq_true.mp hU _ (List.of_mem_zip (lookup_zip_mem _ _ _ hl')).2
      | none =>
        rw [hl', Option.orElse_none] at hg
        exact (dfltLit_some hg).2
    · have hmono : ((List.range n).filter fun j => !decide (j ∈ slots)).length ≤
          ((List.range n).filter fun j => (F.defaults.getD j none).isSome).length := by
        apply length_filter_mono
        intro j hj hns
        simp only [List.mem_range] at hj
        simp only [Bool.not_eq_true', decide_eq_false_iff_not] at hns
        have hg := hai j (by simp; omega) (by omega)
        simp only [List.getElem_range] at hg
        have hlk : (slots.zip (args.map Spec.unnamed)).lookup j = none := by
          have := lookup_zip_isSome slots (args.map Spec.unnamed) j (by simp [hsl])
          cases h : (slots.zip (args.map Spec.unnamed)).lookup j
          · rfl
          · rw [h] at this; simp at this; exact absurd this hns
        rw [hlk, Option.orElse_none] at hg
        rw [(dfltLit_some hg).1]; rfl
      have := length_le_eszs args
      simp only [eszs] at *
      omega
  · cases hr

end Gala.M5
