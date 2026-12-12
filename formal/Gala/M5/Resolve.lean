/-
  # M7: named arguments and constant defaults, resolved to positions

  docs/FORMAL_SEMANTICS.MD, "M7". The CLI writes a call with named arguments or omitted
  parameters as Go's positional call, in parameter order, each omitted parameter's default
  written out (`greet("World", "Hello", "!")`). galaspec evaluates the arguments the call
  writes in written order and then each default in parameter order, in the callee's scope
  (`Spec.bindArgs`, `Spec.bindDefaults`). `resolveArgs` gives the positional arguments the
  lowering writes, for two shapes only:

  * **in order**: every argument the call writes is positional and fills the first
    parameters, and every later parameter has a literal default. Nothing is evaluated in
    another order: the written arguments come first on both sides.
  * **reordered**: every argument the call writes and every default it uses is a literal
    (`litArg`), named or not. A literal's evaluation is one step and a value, so every
    order gives the same values and runs out of fuel at the same count; none can panic or
    print (by `Spec.eval`'s definition, not by assumption).

  Anything else is refused: a reorder that moves any other expression, a non-literal
  default, and every call `Spec.argSlots` rejects (an argument given twice, an unknown
  name, a positional argument after a named one, too many arguments) or that leaves out a
  parameter with no default (`resolveArgs_argSlots_error`, pinned in `ResolveInst.lean`).
  Named arguments that are not literals, given in order, are refused too: the call case
  of `lowerC` recurses structurally, so it lowers the written arguments only as they are
  (`lowerArgs`), followed by literals (`lowerLeafArgs`).

  `funcArgs_resolve`: for a function whose parameters have named types, galaspec's
  `funcArgs` on the call's arguments and `evalList` on the resolved ones end alike
  (`AgreeF`): the same result, and the same state unless they run out of fuel (a default
  that runs out leaves its frame's locals; nothing is claimed of a run out of fuel).
-/
import Gala.M5.SpecRun

namespace Gala.M5

/-- An argument or default the lowering may move: an `int` literal of `int`'s range, a
    `bool` or a `string` literal. Its evaluation is one step and its value (`argVal`). -/
def litArg : Spec.Expr → Bool
  | .lit (.int n) => decide (Spec.minInt ≤ n ∧ n ≤ Spec.maxInt)
  | .lit (.bool _) | .lit (.str _) => true
  | _ => false

/-- The value of a literal argument. -/
def argVal : Spec.Expr → Spec.Val
  | .lit (.int n) => .int n
  | .lit (.bool b) => .bool b
  | .lit (.str t) => .str t
  | _ => .unit

/-- Parameter `j`'s default, when it is a literal. -/
def dfltLit (dflts : List (Option Spec.Expr)) (j : Nat) : Option Spec.Expr :=
  match dflts.getD j none with
  | some e => if litArg e then some e else none
  | none => none

/-- **A call's arguments, resolved to positions**: given the callee's parameter names and
    defaults (`none`: arguments by position only, as before M7), the arguments in
    parameter order, or `none` where the lowering refuses the call (module doc). -/
def resolveArgs : Option (List String × List (Option Spec.Expr)) → List Spec.Expr → Option (List Spec.Expr)
  | none, args => some args
  | some (names, dflts), args =>
    match Spec.argSlots names args with
    | .error _ => none
    | .ok slots =>
      if slots = List.range args.length ∧ args.all (fun a => !Spec.isNamed a) = true then
        ((List.range' args.length (names.length - args.length)).mapM (dfltLit dflts)).map
          (args.map Spec.unnamed ++ ·)
      else if (args.map Spec.unnamed).all litArg then
        (List.range names.length).mapM fun j =>
          ((slots.zip (args.map Spec.unnamed)).lookup j).orElse fun _ => dfltLit dflts j
      else none

/-- Two galaspec results that agree: the same result, and the same state unless they ran
    out of fuel. -/
def AgreeF (r r' : Except Spec.Stop α × Spec.St) : Prop :=
  r.1 = r'.1 ∧ (r.1 ≠ .error .fuel → r.2 = r'.2)

theorem AgreeF.refl (r : Except Spec.Stop α × Spec.St) : AgreeF r r := ⟨rfl, fun _ => rfl⟩

/-- `AgreeF` survives what comes after. -/
theorem AgreeF.bind {x y : Spec.M α} {f : α → Spec.M β} {s : Spec.St}
    (h : AgreeF (x.run.run s) (y.run.run s)) : AgreeF ((x >>= f).run.run s) ((y >>= f).run.run s) := by
  rw [Spec.run_bind_eq, Spec.run_bind_eq]
  obtain ⟨h1, h2⟩ := h
  rcases hx : x.run.run s with ⟨rx, sx⟩
  rcases hy : y.run.run s with ⟨ry, sy⟩
  rw [hx, hy] at h1 h2
  simp only at h1 h2
  subst h1
  cases rx with
  | ok a =>
    have := h2 (by simp)
    subst this
    exact AgreeF.refl _
  | error e =>
    refine ⟨rfl, fun he => ?_⟩
    have hne : (Except.error e : Except Spec.Stop α) ≠ .error .fuel := fun h => he (by cases h; rfl)
    rw [h2 hne]

/-! ## galaspec's arguments, by position (step 3a) -/

section SpecCall
open Spec (eval evalList funcArgs bindArgs bindDefaults callFunc runIn argSlots)

/-- A `for` loop in a state-and-exception monad each of whose iterations changes no
    state and goes on: its result is the fold of `step`. -/
theorem forIn_fold {σ A B : Type} (F : A → B → ExceptT Spec.Stop (StateM σ) (ForInStep B)) (step : A → B → B)
    (P : A → Prop) (hF : ∀ a b s, P a → (F a b).run.run s = (.ok (.yield (step a b)), s)) :
    ∀ (l : List A) (b : B) (s : σ), (∀ a ∈ l, P a) →
      (forIn l b F).run.run s = (.ok (l.foldl (fun b a => step a b) b), s)
  | [], _, _, _ => rfl
  | a :: l, b, s, hP => by
    rw [List.forIn_cons, Spec.run_bind_eq, hF a b s (hP a (by simp))]
    exact forIn_fold F step P hF l _ s (fun x hx => hP x (by simp [hx]))

theorem eraseDups_nodup {α : Type} [BEq α] [LawfulBEq α] :
    ∀ (n : Nat) (l : List α), l.length ≤ n → l.Nodup → l.eraseDups = l
  | _, [], _, _ => rfl
  | n + 1, a :: l, hl, hnd => by
    rw [List.eraseDups_cons]
    have hnd' := List.nodup_cons.mp hnd
    have hf : l.filter (fun b => !b == a) = l := by
      rw [List.filter_eq_self]
      intro b hb
      have : b ≠ a := fun h => hnd'.1 (h ▸ hb)
      simpa using this
    rw [hf, eraseDups_nodup n l (by simp at hl; omega) hnd'.2]

/-- A positional argument takes the next slot. -/
theorem argSlots_go_pos (names : List String) (a : Spec.Expr) (as : List Spec.Expr) (slots : List Nat)
    (ha : Spec.isNamed a = false) :
    argSlots.go names (a :: as) false slots = argSlots.go names as false (slots ++ [slots.length]) := by
  cases a <;> simp [Spec.isNamed] at ha <;> rfl

theorem argSlots_go_range (names : List String) :
    ∀ (args : List Spec.Expr) (m : Nat), (∀ a ∈ args, Spec.isNamed a = false) →
      m + args.length ≤ names.length →
      argSlots.go names args false (List.range m) = .ok (List.range (m + args.length))
  | [], m, _, hl => by
    simp only [argSlots.go, List.length_nil, Nat.add_zero]
    rw [eraseDups_nodup _ _ (Nat.le_refl _) List.nodup_range]
    have : (List.range m).any (· ≥ names.length) = false := by
      simp only [List.any_eq_false, List.mem_range, decide_eq_true_eq, Nat.not_le]
      intro x hx; simp at hl; omega
    simp [this]
  | a :: as, m, ha, hl => by
    rw [argSlots_go_pos names a as _ (ha a (by simp)), List.length_range, ← List.range_succ]
    rw [argSlots_go_range names as (m + 1) (fun b hb => ha b (by simp [hb])) (by simp at hl ⊢; omega)]
    simp [Nat.add_assoc, Nat.add_comm 1]

/-- **Positional arguments covering every parameter** take the slots `0, 1, ...`. -/
theorem argSlots_pos (names : List String) (args : List Spec.Expr) (ha : ∀ a ∈ args, Spec.isNamed a = false)
    (hl : args.length = names.length) : argSlots names args = .ok (List.range args.length) := by
  unfold argSlots
  simpa using argSlots_go_range names args 0 ha (by omega)

theorem lookup_range_zip {β : Type} : ∀ (l : List β) (m j : Nat),
    ((List.range' m l.length).zip l).lookup j = if m ≤ j then l[j - m]? else none
  | [], m, j => by simp
  | b :: l, m, j => by
    rw [List.length_cons, List.range'_succ, List.zip_cons_cons, List.lookup_cons, lookup_range_zip l (m + 1) j]
    by_cases h : j = m
    · subst h; simp
    · have : (j == m) = false := by simpa using h
      rw [this]
      by_cases h2 : m + 1 ≤ j
      · have : j - m = (j - (m + 1)) + 1 := by omega
        simp [h2, show m ≤ j by omega, this]
      · simp [h2, show ¬ m ≤ j by omega]

theorem foldl_append_map {α β : Type} (f : α → β) : ∀ (l : List α) (acc : List β),
    l.foldl (fun b a => b ++ [f a]) acc = acc ++ l.map f
  | [], acc => by simp
  | a :: l, acc => by simp [foldl_append_map f l]

theorem bindDefaults_given (ds : Spec.Decls) (d : Nat) (names : List String) (tys : List (Option Spec.Ty))
    (dflts : List (Option Spec.Expr)) (fs : Bool) (vs : List Spec.Val) (hl : vs.length = names.length)
    (s : Spec.St) :
    (bindDefaults ds d names tys dflts fs ((List.range vs.length).zip vs)).run.run s = (.ok vs, s) := by
  rw [Spec.bindDefaults.eq_def]
  simp only
  rw [Spec.run_bind_eq, forIn_fold _ (fun a acc => acc ++ [vs[a.2]!]) (fun a => a.2 < vs.length) ?step _ _ _
    (fun a ha => hl ▸ List.snd_lt_of_mem_zipIdx ha)]
  case step =>
    intro a acc s' ha
    have hlk : List.lookup a.2 ((List.range vs.length).zip vs) = some vs[a.2]! := by
      rw [List.range_eq_range', lookup_range_zip vs 0 a.2]
      simp [ha]
    simp only [hlk]
    rfl
  rw [foldl_append_map (fun a : String × Nat => vs[a.2]!)]
  have hm : names.zipIdx.map (fun a : String × Nat => vs[a.2]!) = vs := by
    rw [show (fun a : String × Nat => vs[a.2]!) = (fun j => vs[j]!) ∘ Prod.snd from rfl, ← List.map_map,
      List.zipIdx_map_snd, ← hl]
    apply List.ext_getElem
    · simp
    · intro i h1 h2; simp [List.getElem?_eq_getElem h2]
  rw [hm]
  rfl

theorem evalList_length (ds : Spec.Decls) (d : Nat) : ∀ (es : List Spec.Expr) (s : Spec.St) (vs : List Spec.Val) (t : Spec.St),
    (evalList ds d es).run.run s = (.ok vs, t) → vs.length = es.length
  | [], s, vs, t, h => by
    rw [Spec.evalList.eq_def] at h; simp only at h
    cases h; rfl
  | e :: es, s, vs, t, h => by
    rw [Spec.evalList.eq_def] at h
    simp only [Spec.run_bind_eq] at h
    rcases h1 : (eval ds d e).run.run s with ⟨r1, s1⟩
    rw [h1] at h
    cases r1 with
    | error => cases h
    | ok v =>
      simp only at h
      rcases h2 : (evalList ds d es).run.run s1 with ⟨r2, s2⟩
      rw [h2] at h
      cases r2 with
      | error => cases h
      | ok vs' =>
        simp only [run_pureM] at h
        cases h
        simp [evalList_length ds d es s1 vs' _ h2]

theorem map_unnamed (args : List Spec.Expr) (ha : ∀ a ∈ args, Spec.isNamed a = false) :
    args.map Spec.unnamed = args := by
  induction args with
  | nil => rfl
  | cons a as ih =>
    rw [List.map_cons, ih (fun b hb => ha b (by simp [hb]))]
    have := ha a (by simp)
    cases a <;> simp_all [Spec.isNamed, Spec.unnamed]

theorem byNameOk_named (ds : Spec.Decls) (l : Spec.Env) (t : String) (a : Spec.Expr) (c : Spec.Core) :
    (Spec.byNameOk ds l (some (.name t)) a).run.run c = (.ok true, c) := by
  unfold Spec.byNameOk
  rw [Spec.run_get_bind]
  cases a <;> rfl

/-- **Arguments by position, one per parameter**, of parameters of named types: galaspec
    binds them as it evaluates them, left to right. -/
theorem bindArgs_posF (ds : Spec.Decls) (d : Nat) (names : List String) (tys : List (Option Spec.Ty))
    (dflts : List (Option Spec.Expr)) (fsc : Bool) (args : List Spec.Expr) (ha : ∀ a ∈ args, Spec.isNamed a = false)
    (hl : args.length = names.length) (htys : ∀ j < names.length, ∃ t, tys.getD j none = some (.name t)) (s : Spec.St) :
    (bindArgs ds d names tys dflts fsc args).run.run s = (evalList ds d args).run.run s := by
  rw [Spec.bindArgs.eq_def]
  simp only [argSlots_pos names args ha hl, Spec.run_bind_eq, run_pureM, Spec.run_liftM, Spec.run_getCore]
  rw [forIn_fold _ (fun _ _ => PUnit.unit) (fun a => ∃ t, tys.getD a.2 none = some (.name t)) ?step _ _ _
    (fun a ha => htys a.2 (by have := (List.of_mem_zip ha).2; simp at this; omega))]
  case step =>
    rintro ⟨a, j⟩ u s' ⟨t, ht⟩
    simp only [Spec.run_bind_eq, Spec.run_liftM, ht, byNameOk_named]
    rfl
  simp only [map_unnamed args ha]
  rcases he : (evalList ds d args).run.run _ with ⟨r, t⟩
  cases r with
  | error => rfl
  | ok vs =>
    have hvl := evalList_length ds d args _ vs t he
    simp only
    rw [← hvl, bindDefaults_given ds d names tys dflts fsc vs (by omega)]

/-- `bindArgs_posF` for a function's parameters. -/
theorem bindArgs_pos (ds : Spec.Decls) (d : Nat) (names : List String) (tys : List (Option Spec.Ty))
    (dflts : List (Option Spec.Expr)) (args : List Spec.Expr) (ha : ∀ a ∈ args, Spec.isNamed a = false)
    (hl : args.length = names.length) (htys : ∀ j < names.length, ∃ t, tys.getD j none = some (.name t)) (s : Spec.St) :
    (bindArgs ds d names tys dflts false args).run.run s = (evalList ds d args).run.run s :=
  bindArgs_posF ds d names tys dflts false args ha hl htys s

end SpecCall

/-! ## Loops that take a step at some elements -/

/-- **A loop whose steps either yield at once or take one tick**: it ends with the fold,
    `c` steps fewer, where `c` counts the ticking elements, when there are enough steps
    (and the depth allows a tick, `dpos`); else it runs out of fuel. -/
theorem forIn_ticks {A B : Type} (F : A → B → Spec.M (ForInStep B)) (step : A → B → B) (tk : A → Bool)
    (dpos : Bool) (P : A → Prop)
    (hpure : ∀ a b t, P a → tk a = false → (F a b).run.run t = (.ok (.yield (step a b)), t))
    (htick : ∀ a b (t : Spec.St), P a → tk a = true → dpos = true → ∀ k, t.steps = k + 1 →
      (F a b).run.run t = (.ok (.yield (step a b)), { t with steps := k }))
    (hfuel : ∀ a b (t : Spec.St), P a → tk a = true → (dpos = false ∨ t.steps = 0) →
      ((F a b).run.run t).1 = .error .fuel) :
    ∀ (l : List A) (b : B) (t : Spec.St), (∀ a ∈ l, P a) →
      ((dpos = true ∨ (l.filter tk).length = 0) ∧ (l.filter tk).length ≤ t.steps →
        (forIn l b F).run.run t = (.ok (l.foldl (fun b a => step a b) b),
          { t with steps := t.steps - (l.filter tk).length })) ∧
      (¬ ((dpos = true ∨ (l.filter tk).length = 0) ∧ (l.filter tk).length ≤ t.steps) →
        ((forIn l b F).run.run t).1 = .error .fuel)
  | [], b, t, _ => by
    refine ⟨fun _ => ?_, fun h => absurd ⟨.inr rfl, Nat.zero_le _⟩ h⟩
    cases t; rfl
  | a :: l, b, t, hP => by
    have hPa := hP a (by simp)
    have hPl : ∀ x ∈ l, P x := fun x hx => hP x (by simp [hx])
    have ih := forIn_ticks F step tk dpos P hpure htick hfuel l
    rw [List.forIn_cons]
    cases hta : tk a with
    | false =>
      have ih := ih (step a b) t hPl
      simp only [List.filter_cons, hta, Bool.false_eq_true, ↓reduceIte, List.foldl_cons] at ih ⊢
      rw [Spec.run_bind_eq, hpure a b t hPa hta]
      exact ih
    | true =>
      simp only [List.filter_cons, hta, ↓reduceIte, List.length_cons, List.foldl_cons]
      rw [Spec.run_bind_eq]
      refine ⟨fun ⟨hd, hc⟩ => ?_, fun hn => ?_⟩
      · have hdp : dpos = true := by rcases hd with h | h; exact h; omega
        obtain ⟨k, hk⟩ : ∃ k, t.steps = k + 1 := ⟨t.steps - 1, by omega⟩
        rw [htick a b t hPa hta hdp k hk]
        simp only
        rw [(ih (step a b) { t with steps := k } hPl).1 ⟨.inl hdp, by simp only; omega⟩]
        simp only [hk]
        congr 2
        omega
      · by_cases hdp : dpos = true
        · by_cases hk : t.steps = 0
          · have := hfuel a b t hPa hta (.inr hk)
            rcases hF : (F a b).run.run t with ⟨r, t'⟩
            rw [hF] at this; simp only at this; subst this; rfl
          · obtain ⟨k, hk'⟩ : ∃ k, t.steps = k + 1 := ⟨t.steps - 1, by omega⟩
            rw [htick a b t hPa hta hdp k hk']
            simp only
            exact (ih (step a b) { t with steps := k } hPl).2
              (fun ⟨_, hc⟩ => hn ⟨.inl hdp, by simp only at hc; omega⟩)
        · have := hfuel a b t hPa hta (.inl (by simpa using hdp))
          rcases hF : (F a b).run.run t with ⟨r, t'⟩
          rw [hF] at this; simp only at this; subst this; rfl

/-! ## Literals -/

theorem litArg_lit {e : Spec.Expr} (h : litArg e = true) : ∃ l, e = .lit l := by
  unfold litArg at h; split at h <;> first | exact ⟨_, rfl⟩ | cases h

/-- **A literal argument's evaluation**: one step, and its value. -/
theorem eval_litArg (ds : Spec.Decls) (d : Nat) {e : Spec.Expr} (he : litArg e = true) (t : Spec.St) (k : Nat)
    (hk : t.steps = k + 1) : (Spec.eval ds (d + 1) e).run.run t = (.ok (argVal e), { t with steps := k }) := by
  unfold litArg at he
  split at he
  · rename_i n
    rw [SpecRun.eval_lit_run, tick_succ t k hk]
    simp only [Spec.run_liftM, Spec.intLit]
    simp only [decide_eq_true_eq] at he
    simp only [he, and_self, ↓reduceIte]
    rfl
  · rw [SpecRun.eval_lit_bool_run, tick_succ t k hk]; rfl
  · rw [Spec.eval.eq_def ds (d + 1) _]
    simp only [Spec.run_bind_eq, tick_succ t k hk]
    rfl
  · cases he

/-- With no step or no depth left, a literal argument runs out of fuel. -/
theorem eval_litArg_fuel (ds : Spec.Decls) (d : Nat) (e : Spec.Expr) (t : Spec.St) (h : d = 0 ∨ t.steps = 0) :
    ((Spec.eval ds d e).run.run t).1 = .error .fuel := by
  rcases h with rfl | h
  · rw [Spec.eval.eq_def]; rfl
  · cases d with
    | zero => rw [Spec.eval.eq_def]; rfl
    | succ d => rw [eval_fuel ds d e t h]

/-- **A list of literal arguments**: one step each, and their values; or out of fuel. -/
theorem evalList_lits (ds : Spec.Decls) (d : Nat) :
    ∀ (L : List Spec.Expr) (t : Spec.St), (∀ e ∈ L, litArg e = true) →
      ((0 < d ∨ L = []) ∧ L.length ≤ t.steps →
        (Spec.evalList ds d L).run.run t = (.ok (L.map argVal), { t with steps := t.steps - L.length })) ∧
      (¬ ((0 < d ∨ L = []) ∧ L.length ≤ t.steps) → ((Spec.evalList ds d L).run.run t).1 = .error .fuel)
  | [], t, _ => by
    refine ⟨fun _ => ?_, fun h => absurd ⟨.inr rfl, Nat.zero_le _⟩ h⟩
    rw [Spec.evalList.eq_def]; cases t; rfl
  | e :: L, t, hL => by
    have he := hL e (by simp)
    have ih := evalList_lits ds d L
    rw [Spec.evalList.eq_def]
    simp only [Spec.run_bind_eq]
    refine ⟨fun ⟨hd, hc⟩ => ?_, fun hn => ?_⟩
    · obtain ⟨d', rfl⟩ : ∃ d', d = d' + 1 := ⟨d - 1, by rcases hd with h | h; omega; cases h⟩
      obtain ⟨k, hk⟩ : ∃ k, t.steps = k + 1 := ⟨t.steps - 1, by simp at hc; omega⟩
      rw [eval_litArg ds d' he t k hk]
      simp only
      rw [(ih { t with steps := k } (fun x hx => hL x (by simp [hx]))).1 ⟨.inl (by omega), by simp at hc ⊢; omega⟩]
      simp only [run_pureM, List.map_cons, List.length_cons, hk]
      congr 2
      omega
    · by_cases hdk : 0 < d ∧ 0 < t.steps
      · obtain ⟨d', rfl⟩ : ∃ d', d = d' + 1 := ⟨d - 1, by omega⟩
        obtain ⟨k, hk⟩ : ∃ k, t.steps = k + 1 := ⟨t.steps - 1, by omega⟩
        rw [eval_litArg ds d' he t k hk]
        simp only
        have := (ih { t with steps := k } (fun x hx => hL x (by simp [hx]))).2
          (fun ⟨_, hc⟩ => hn ⟨.inl hdk.1, by simp at hc ⊢; omega⟩)
        rcases h2 : (Spec.evalList ds (d' + 1) L).run.run { t with steps := k } with ⟨r, t'⟩
        rw [h2] at this; simp only at this; subst this; rfl
      · have := eval_litArg_fuel ds d e t (by omega)
        rcases h2 : (Spec.eval ds d e).run.run t with ⟨r, t'⟩
        rw [h2] at this; simp only at this; subst this; rfl

/-- **`runIn` of a literal argument**: one step and its value, the caller's locals kept. -/
theorem runIn_litArg (ds : Spec.Decls) (d : Nat) (fr : Spec.Env) {e : Spec.Expr} (he : litArg e = true)
    (t : Spec.St) (k : Nat) (hk : t.steps = k + 1) :
    (Spec.runIn ds (d + 1) fr e).run.run t = (.ok (argVal e), { t with steps := k }) := by
  rw [Spec.runIn_run, Spec.run_tryCatch_eq]
  rw [eval_litArg ds d he ({ t with locals := fr } : Spec.St) k hk]

theorem runIn_litArg_fuel (ds : Spec.Decls) (d : Nat) (fr : Spec.Env) (e : Spec.Expr) (t : Spec.St)
    (h : d = 0 ∨ t.steps = 0) : ((Spec.runIn ds d fr e).run.run t).1 = .error .fuel := by
  rw [Spec.runIn_run, Spec.run_tryCatch_eq]
  have := eval_litArg_fuel ds d e { t with locals := fr } h
  rcases h2 : (Spec.eval ds d e).run.run { t with locals := fr } with ⟨r, t'⟩
  rw [h2] at this; simp only at this; subst this; rfl

/-! ## What `argSlots` gives -/

theorem eraseDups_length_le {α : Type} [BEq α] [LawfulBEq α] :
    ∀ (n : Nat) (l : List α), l.length ≤ n → l.eraseDups.length ≤ l.length
  | _, [], _ => by simp
  | n + 1, a :: l, hl => by
    rw [List.eraseDups_cons, List.length_cons, List.length_cons]
    have := eraseDups_length_le n (l.filter fun b => !b == a)
      (Nat.le_trans (List.length_filter_le _ _) (by simp at hl; omega))
    have := List.length_filter_le (fun b => !b == a) l
    omega

/-- A list `eraseDups` keeps whole has no duplicate. -/
theorem nodup_of_eraseDups {α : Type} [BEq α] [LawfulBEq α] :
    ∀ (n : Nat) (l : List α), l.length ≤ n → l.eraseDups.length = l.length → l.Nodup
  | _, [], _, _ => List.nodup_nil
  | n + 1, a :: l, hl, h => by
    rw [List.eraseDups_cons, List.length_cons, List.length_cons] at h
    have hle := eraseDups_length_le n (l.filter fun b => !b == a)
      (Nat.le_trans (List.length_filter_le _ _) (by simp at hl; omega))
    have hf := List.length_filter_le (fun b => !b == a) l
    have hfl : (l.filter fun b => !b == a).length = l.length := by omega
    have hfe : l.filter (fun b => !b == a) = l := by
      rw [List.filter_eq_self]
      intro b hb
      cases hc : (!b == a)
      · have : (l.filter fun b => !b == a).length < l.length :=
          List.length_filter_lt_length_iff_exists.mpr ⟨b, hb, by simp [hc]⟩
        omega
      · rfl
    rw [hfe] at h
    refine List.nodup_cons.mpr ⟨fun ha => ?_, nodup_of_eraseDups n l (by simp at hl; omega) (by omega)⟩
    have := (List.filter_eq_self.mp hfe) a ha
    simp at this

theorem argSlots_go_facts (names : List String) :
    ∀ (args : List Spec.Expr) (named : Bool) (acc slots : List Nat),
      Spec.argSlots.go names args named acc = .ok slots →
      slots.length = acc.length + args.length ∧ (∀ j ∈ slots, j < names.length) ∧ slots.Nodup
  | [], _, acc, slots, h => by
    simp only [Spec.argSlots.go] at h
    split at h
    · cases h
    · rename_i hc
      cases h
      simp only [Bool.or_eq_true, bne_iff_ne, ne_eq, List.any_eq_true, ge_iff_le, decide_eq_true_eq,
        not_or, not_exists, not_and, Decidable.not_not, Nat.not_le] at hc
      exact ⟨by simp, hc.2, nodup_of_eraseDups _ acc (Nat.le_refl _) hc.1⟩
  | a :: as, named, acc, slots, h => by
    cases a <;> simp only [Spec.argSlots.go] at h <;> split at h <;>
      first
      | cases h
      | (have := argSlots_go_facts names as _ _ slots h
         simp only [List.length_append, List.length_cons, List.length_nil] at this ⊢
         exact ⟨by omega, this.2⟩)

/-- **The slots `argSlots` gives**: one per argument, each a parameter's, none twice. -/
theorem argSlots_facts {names : List String} {args : List Spec.Expr} {slots : List Nat}
    (h : Spec.argSlots names args = .ok slots) :
    slots.length = args.length ∧ (∀ j ∈ slots, j < names.length) ∧ slots.Nodup := by
  have := argSlots_go_facts names args false [] slots h
  simpa using this

/-! ## The defaults a call leaves out -/

/-- Parameter `j`'s default's value, when it is a literal. -/
def dval (dflts : List (Option Spec.Expr)) (j : Nat) : Spec.Val :=
  match dfltLit dflts j with
  | some e => argVal e
  | none => .unit

theorem dfltLit_some {dflts : List (Option Spec.Expr)} {j : Nat} {e : Spec.Expr} (h : dfltLit dflts j = some e) :
    dflts.getD j none = some e ∧ litArg e = true := by
  unfold dfltLit at h
  split at h
  · rename_i e' he; split at h
    · cases h; exact ⟨he, by assumption⟩
    · cases h
  · cases h

/-- **galaspec's defaults, when the left-out parameters' are literals**: in parameter order,
    each given argument's value or the default's, one step per default; or out of fuel. -/
theorem bindDefaults_lits (ds : Spec.Decls) (d : Nat) (names : List String) (tys : List (Option Spec.Ty))
    (dflts : List (Option Spec.Expr)) (gv : List (Nat × Spec.Val)) (t : Spec.St)
    (hcov : ∀ j < names.length, gv.lookup j = none → (dfltLit dflts j).isSome = true)
    (htys : ∀ j < names.length, ∃ ty, tys.getD j none = some (.name ty)) :
    let c := ((List.range names.length).filter fun j => (gv.lookup j).isNone).length
    ((0 < d ∨ c = 0) ∧ c ≤ t.steps → (Spec.bindDefaults ds d names tys dflts false gv).run.run t =
        (.ok ((List.range names.length).map fun j => (gv.lookup j).getD (dval dflts j)),
          { t with steps := t.steps - c })) ∧
    (¬ ((0 < d ∨ c = 0) ∧ c ≤ t.steps) → ((Spec.bindDefaults ds d names tys dflts false gv).run.run t).1 = .error .fuel) := by
  intro c
  have hzr : names.zipIdx.map (·.2) = List.range names.length := by
    rw [List.zipIdx_map_snd, List.range_eq_range']
  have hc : (names.zipIdx.filter fun x : String × Nat => (gv.lookup x.2).isNone).length = c := by
    show _ = ((List.range names.length).filter _).length
    rw [← hzr, List.filter_map, List.length_map]
    rfl
  have hmem : ∀ x ∈ names.zipIdx, x.2 < names.length := fun x hx => by
    have := List.mem_map_of_mem (f := (·.2)) hx
    rw [hzr, List.mem_range] at this; exact this
  have hdc : (decide (0 < d) = true ∨ c = 0) ↔ (0 < d ∨ c = 0) := by simp
  have key : ∀ F : String × Nat → List Spec.Val → Spec.M (ForInStep (List Spec.Val)),
      (∀ x b t', x.2 < names.length → (gv.lookup x.2).isNone = false →
        (F x b).run.run t' = (.ok (.yield (b ++ [(gv.lookup x.2).getD (dval dflts x.2)])), t')) →
      (∀ x b (t' : Spec.St), x.2 < names.length → (gv.lookup x.2).isNone = true → decide (0 < d) = true →
        ∀ k, t'.steps = k + 1 → (F x b).run.run t' =
          (.ok (.yield (b ++ [(gv.lookup x.2).getD (dval dflts x.2)])), { t' with steps := k })) →
      (∀ x b (t' : Spec.St), x.2 < names.length → (gv.lookup x.2).isNone = true →
        (decide (0 < d) = false ∨ t'.steps = 0) → ((F x b).run.run t').1 = .error .fuel) →
      ((0 < d ∨ c = 0) ∧ c ≤ t.steps → (forIn names.zipIdx [] F).run.run t =
          (.ok ((List.range names.length).map fun j => (gv.lookup j).getD (dval dflts j)),
            { t with steps := t.steps - c })) ∧
      (¬ ((0 < d ∨ c = 0) ∧ c ≤ t.steps) → ((forIn names.zipIdx [] F).run.run t).1 = .error .fuel) := by
    intro F hp ht hf
    have H := forIn_ticks (B := List Spec.Val) F (fun x b => b ++ [(gv.lookup x.2).getD (dval dflts x.2)])
      (fun x => (gv.lookup x.2).isNone) (decide (0 < d)) (fun x => x.2 < names.length) hp ht hf
      names.zipIdx [] t hmem
    rw [hc] at H
    refine ⟨fun h => ?_, fun h => H.2 (fun h' => h ⟨hdc.mp h'.1, h'.2⟩)⟩
    rw [H.1 ⟨hdc.mpr h.1, h.2⟩, foldl_append_map (fun x : String × Nat => (gv.lookup x.2).getD (dval dflts x.2)),
      List.nil_append, show (fun x : String × Nat => (gv.lookup x.2).getD (dval dflts x.2)) =
        (fun j => (gv.lookup j).getD (dval dflts j)) ∘ Prod.snd from rfl, ← List.map_map, hzr]
  rw [Spec.bindDefaults.eq_def]
  simp only [bind_pure]
  refine key _ ?pure ?tick ?fuel
  case pure =>
    intro x b t' _ htk
    cases hl : gv.lookup x.2 with
    | none => rw [hl] at htk; cases htk
    | some v => rfl
  case tick =>
    intro x b t' hx htk hdp k hk
    have hl : gv.lookup x.2 = none := by simpa using htk
    obtain ⟨e, he⟩ := Option.isSome_iff_exists.mp (hcov x.2 hx hl)
    obtain ⟨hdf, hle⟩ := dfltLit_some he
    obtain ⟨ty, hty⟩ := htys x.2 hx
    obtain ⟨d', rfl⟩ : ∃ d', d = d' + 1 := ⟨d - 1, by simp at hdp; omega⟩
    simp only [hl, hdf, Bool.false_eq_true, ↓reduceIte]
    rw [Spec.run_bind_eq, Spec.run_liftM, hty, byNameOk_named]
    simp only [↓reduceIte, Spec.run_bind_eq]
    rw [runIn_litArg ds d' _ hle _ k hk]
    simp only [run_pureM, Option.getD_none, dval, he]
  case fuel =>
    intro x b t' hx htk hd
    have hl : gv.lookup x.2 = none := by simpa using htk
    obtain ⟨e, he⟩ := Option.isSome_iff_exists.mp (hcov x.2 hx hl)
    obtain ⟨hdf, hle⟩ := dfltLit_some he
    obtain ⟨ty, hty⟩ := htys x.2 hx
    simp only [hl, hdf, Bool.false_eq_true, ↓reduceIte]
    rw [Spec.run_bind_eq, Spec.run_liftM, hty, byNameOk_named]
    simp only [↓reduceIte, Spec.run_bind_eq]
    have := runIn_litArg_fuel ds d (Spec.defaultFrame (names.zip b)) e { t' with steps := t'.steps }
      (by rcases hd with h | h; left; simpa using h; right; exact h)
    rcases h2 : (Spec.runIn ds d (Spec.defaultFrame (names.zip b)) e).run.run { t' with steps := t'.steps } with ⟨r, t2⟩
    rw [h2] at this; simp only at this; subst this; rfl

/-! ## List facts -/

theorem length_filter_add_not {α : Type} (p : α → Bool) :
    ∀ l : List α, (l.filter p).length + (l.filter fun a => !p a).length = l.length
  | [] => rfl
  | a :: l => by
    have := length_filter_add_not p l
    cases h : p a <;> simp [h] <;> omega

theorem lookup_zip_map {β γ : Type} (f : β → γ) : ∀ (ks : List Nat) (vs : List β) (j : Nat),
    (ks.zip (vs.map f)).lookup j = ((ks.zip vs).lookup j).map f
  | [], _, _ => by simp
  | _ :: _, [], _ => by simp
  | k :: ks, v :: vs, j => by
    simp only [List.map_cons, List.zip_cons_cons, List.lookup_cons]
    cases j == k
    · exact lookup_zip_map f ks vs j
    · rfl

theorem lookup_zip_isSome {β : Type} : ∀ (ks : List Nat) (vs : List β) (j : Nat), ks.length = vs.length →
    ((ks.zip vs).lookup j).isSome = decide (j ∈ ks)
  | [], [], _, _ => by simp
  | k :: ks, v :: vs, j, hl => by
    simp only [List.zip_cons_cons, List.lookup_cons, List.mem_cons]
    by_cases h : j = k
    · subst h; simp
    · have : (j == k) = false := by simpa using h
      simp only [this, h, false_or]
      exact lookup_zip_isSome ks vs j (by simpa using hl)
  | [], _ :: _, _, h | _ :: _, [], _, h => by simp at h

theorem mapM_option {α β : Type} (f : α → Option β) : ∀ (l : List α) (r : List β), l.mapM f = some r →
    r.length = l.length ∧ ∀ i (h1 : i < l.length) (h2 : i < r.length), f l[i] = some r[i]
  | [], r, h => by simp at h; subst h; simp
  | a :: l, r, h => by
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨b, hb, bs, hbs, rfl⟩ := h
    obtain ⟨hl, hi⟩ := mapM_option f l bs hbs
    refine ⟨by simp [hl], fun i h1 h2 => ?_⟩
    cases i with
    | zero => simpa using hb
    | succ i => simpa using hi i (by simpa using h1) (by simpa using h2)

/-- The parameters a call leaves out, when its slots are `slots`. -/
theorem count_left_out (n : Nat) (slots : List Nat) (hnd : slots.Nodup) (hlt : ∀ j ∈ slots, j < n) :
    ((List.range n).filter fun j => !decide (j ∈ slots)).length = n - slots.length ∧ slots.length ≤ n := by
  have hperm : ((List.range n).filter fun j => decide (j ∈ slots)).Perm slots := by
    refine (List.perm_ext_iff_of_nodup (List.Pairwise.filter _ List.nodup_range) hnd).mpr fun a => ?_
    simp only [List.mem_filter, List.mem_range, decide_eq_true_eq]
    exact ⟨fun h => h.2, fun h => ⟨hlt a h, h⟩⟩
  have := length_filter_add_not (fun j => decide (j ∈ slots)) (List.range n)
  rw [hperm.length_eq, List.length_range] at this
  omega

theorem lookup_zip_mem {β : Type} : ∀ (l : List (Nat × β)) (j : Nat) (a : β), l.lookup j = some a → (j, a) ∈ l
  | [], _, _, h => by simp at h
  | (k, b) :: l, j, a, h => by
    rw [List.lookup_cons] at h
    by_cases hk : j = k
    · subst hk; simp at h; subst h; simp
    · have : (j == k) = false := by simpa using hk
      simp only [this] at h
      exact List.mem_cons_of_mem _ (lookup_zip_mem l j a h)

/-! ## galaspec's arguments, resolved -/

/-- **`bindArgs` once `argSlots` succeeds**, its parameters of named types: the arguments
    evaluated as written, then the defaults. -/
theorem bindArgs_slots (ds : Spec.Decls) (d : Nat) (names : List String) (tys : List (Option Spec.Ty))
    (dflts : List (Option Spec.Expr)) (fsc : Bool) (args : List Spec.Expr) (slots : List Nat)
    (hs : Spec.argSlots names args = .ok slots) (htys : ∀ j < names.length, ∃ t, tys.getD j none = some (.name t))
    (s : Spec.St) :
    (Spec.bindArgs ds d names tys dflts fsc args).run.run s =
      (do Spec.bindDefaults ds d names tys dflts fsc (slots.zip (← Spec.evalList ds d (args.map Spec.unnamed)))).run.run s := by
  have hlt := (argSlots_facts hs).2.1
  rw [Spec.bindArgs.eq_def]
  simp only [hs, Spec.run_bind_eq, run_pureM, Spec.run_liftM, Spec.run_getCore]
  rw [forIn_fold _ (fun _ _ => PUnit.unit) (fun a => ∃ t, tys.getD a.2 none = some (.name t)) ?step _ _ _
    (fun a ha => htys a.2 (hlt _ (List.of_mem_zip ha).2))]
  case step =>
    rintro ⟨a, j⟩ u s' ⟨t, ht⟩
    simp only [Spec.run_bind_eq, Spec.run_liftM, ht, byNameOk_named]
    rfl

theorem evalList_append (ds : Spec.Decls) (d : Nat) : ∀ (U D : List Spec.Expr) (s : Spec.St),
    (Spec.evalList ds d (U ++ D)).run.run s = match (Spec.evalList ds d U).run.run s with
      | (.ok vs, t) => match (Spec.evalList ds d D).run.run t with
        | (.ok ws, t') => (.ok (vs ++ ws), t')
        | (.error e, t') => (.error e, t')
      | (.error e, t) => (.error e, t)
  | [], D, s => by
    rw [List.nil_append, Spec.evalList.eq_def ds d []]
    simp only [run_pureM]
    rcases (Spec.evalList ds d D).run.run s with ⟨r, t⟩
    cases r <;> rfl
  | e :: U, D, s => by
    rw [List.cons_append, Spec.evalList.eq_def ds d (e :: _), Spec.evalList.eq_def ds d (e :: U)]
    simp only [Spec.run_bind_eq]
    rcases (Spec.eval ds d e).run.run s with ⟨r, t⟩
    cases r with
    | error => rfl
    | ok v =>
      simp only
      rw [evalList_append ds d U D t]
      rcases (Spec.evalList ds d U).run.run t with ⟨r1, t1⟩
      cases r1 with
      | error => rfl
      | ok vs =>
        simp only [run_pureM]
        rcases (Spec.evalList ds d D).run.run t1 with ⟨r2, t2⟩
        cases r2 <;> rfl

theorem count_ge (m : Nat) : ∀ n, ((List.range n).filter fun j => !decide (j < m)).length = n - m
  | 0 => by simp
  | n + 1 => by
    rw [List.range_succ, List.filter_append, List.length_append, count_ge m n]
    by_cases h : n < m
    · simp [h]; omega
    · simp [h]; omega

/-- **galaspec's arguments, resolved** (`resolveArgs`): for a function whose parameters
    have named types, `funcArgs` on the call's arguments and `evalList` on the resolved
    ones agree. -/
theorem funcArgs_resolve (ds : Spec.Decls) (d : Nat) (F : Spec.Func) (args args' : List Spec.Expr)
    (htys : ∀ j < F.params.length, ∃ t, (F.params.map (·.type)).getD j none = some (.name t))
    (hr : resolveArgs (some (F.params.map (·.name), F.defaults)) args = some args') (s : Spec.St) :
    AgreeF ((Spec.funcArgs ds d F args).run.run s) ((Spec.evalList ds d args').run.run s) := by
  have htys' : ∀ j < (F.params.map (·.name)).length, ∃ t, (F.params.map (·.type)).getD j none = some (.name t) :=
    fun j hj => htys j (by simpa using hj)
  generalize hn : (F.params.map (·.name)).length = n at htys'
  simp only [resolveArgs] at hr
  split at hr
  · cases hr
  rename_i slots hs
  obtain ⟨hsl, hlt, hnd⟩ := argSlots_facts hs
  rw [hn] at hlt
  rw [Spec.funcArgs.eq_def, bindArgs_slots ds d _ _ _ false args slots hs (by rw [hn]; exact htys') s,
    Spec.run_bind_eq]
  split at hr
  · rename_i hA
    obtain ⟨hA, -⟩ := hA
    rw [hn] at hr
    obtain ⟨D, hD, rfl⟩ := Option.map_eq_some_iff.mp hr
    obtain ⟨hDl, hDi⟩ := mapM_option _ _ _ hD
    simp only [List.length_range'] at hDl
    have hmn : args.length ≤ n := by
      rcases Nat.eq_zero_or_pos args.length with h | h
      · omega
      · have := hlt (args.length - 1) (by rw [hA, List.mem_range]; omega); omega
    have hDj : ∀ i (h : i < D.length), dfltLit F.defaults (args.length + i) = some D[i] := by
      intro i h
      have := hDi i (by simp; omega) h
      simpa using this
    have hDlit : ∀ e ∈ D, litArg e = true := by
      intro e he
      obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp he
      exact (dfltLit_some (hDj i hi)).2
    rw [evalList_append]
    rcases hU : (Spec.evalList ds d (args.map Spec.unnamed)).run.run s with ⟨rU, t⟩
    cases rU with
    | error e => exact AgreeF.refl _
    | ok vs =>
    have hvl : vs.length = args.length := by have := evalList_length ds d _ s vs t hU; simpa using this
    simp only
    subst hA
    have hlk : ∀ j, ((List.range args.length).zip vs).lookup j = vs[j]? := by
      intro j; rw [List.range_eq_range', ← hvl, lookup_range_zip vs 0 j]; simp
    have hcov : ∀ j < (F.params.map (·.name)).length, ((List.range args.length).zip vs).lookup j = none →
        (dfltLit F.defaults j).isSome = true := by
      intro j hj hl
      rw [hlk, List.getElem?_eq_none_iff, hvl] at hl
      rw [hn] at hj
      have := hDj (j - args.length) (by omega)
      rw [show args.length + (j - args.length) = j by omega] at this
      rw [this]; rfl
    have hc : ((List.range (F.params.map (·.name)).length).filter fun j =>
        (((List.range args.length).zip vs).lookup j).isNone).length = D.length := by
      rw [hDl, hn, ← count_ge args.length n]
      congr 1
      apply List.filter_congr
      intro j _
      rw [hlk]
      by_cases h : j < args.length
      · simp [List.getElem?_eq_getElem (show j < vs.length by omega), h]
      · simp [List.getElem?_eq_none (show vs.length ≤ j by omega), h]
    have HB := bindDefaults_lits ds d _ _ F.defaults _ t hcov (by rw [hn]; exact htys')
    simp only [hc] at HB
    have HD := evalList_lits ds d D t hDlit
    by_cases hcond : (0 < d ∨ D.length = 0) ∧ D.length ≤ t.steps
    · rw [HB.1 hcond, HD.1 ⟨hcond.1.imp id List.length_eq_zero_iff.mp, hcond.2⟩]
      simp only
      have hv : (List.range (F.params.map (·.name)).length).map
          (fun j => (((List.range args.length).zip vs).lookup j).getD (dval F.defaults j)) = vs ++ D.map argVal := by
        apply List.ext_getElem
        · simp only [List.length_map, List.length_range, List.length_append, hn, hvl, hDl]; omega
        · intro i h1 h2
          simp only [List.getElem_map, List.getElem_range, hlk]
          by_cases hi : i < args.length
          · rw [List.getElem_append_left (by omega), List.getElem?_eq_getElem (show i < vs.length by omega)]
            rfl
          · rw [List.getElem_append_right (by omega), List.getElem?_eq_none (show vs.length ≤ i by omega)]
            have hlen : i - vs.length < D.length := by
              simp only [List.length_append, List.length_map] at h2; omega
            have := hDj (i - vs.length) hlen
            rw [show args.length + (i - vs.length) = i by omega] at this
            simp only [Option.getD_none, dval, this, List.getElem_map]
      rw [hv]
      exact AgreeF.refl _
    · have h1 := HB.2 hcond
      have h2 := HD.2 (fun h => hcond ⟨h.1.imp id (fun h => by simp [h]), h.2⟩)
      rcases hd2 : (Spec.evalList ds d D).run.run t with ⟨r2, t2⟩
      rw [hd2] at h2
      simp only at h2
      subst h2
      exact ⟨h1, fun h => absurd h1 h⟩
  · split at hr
    case isFalse => cases hr
    rename_i hU
    rw [hn] at hr
    generalize hUd : args.map Spec.unnamed = U at hU hr ⊢
    have hUl : ∀ e ∈ U, litArg e = true := fun e he => List.all_eq_true.mp hU e he
    have hUlen : U.length = args.length := by rw [← hUd, List.length_map]
    obtain ⟨hal, hai⟩ := mapM_option _ _ _ hr
    simp only [List.length_range] at hal
    obtain ⟨hcnt, hsn⟩ := count_left_out n slots hnd hlt
    have hgi : ∀ i (h1 : i < n) (h2 : i < args'.length),
        ((slots.zip U).lookup i).orElse (fun _ => dfltLit F.defaults i) = some args'[i] := by
      intro i h1 h2
      have := hai i (by simpa using h1) h2
      simpa using this
    have hlits : ∀ e ∈ args', litArg e = true := by
      intro e he
      obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp he
      have hg := hgi i (by omega) hi
      cases hl : (slots.zip U).lookup i with
      | some a =>
        rw [hl] at hg; simp only [Option.orElse_some, Option.some.injEq] at hg; subst hg
        exact hUl _ (List.of_mem_zip (lookup_zip_mem _ _ _ hl)).2
      | none =>
        rw [hl] at hg; simp only [Option.orElse_none] at hg
        exact (dfltLit_some hg).2
    have HU := evalList_lits ds d U s hUl
    have HR := evalList_lits ds d args' s hlits
    rcases hc1 : decide ((0 < d ∨ U = []) ∧ U.length ≤ s.steps) with _ | _
    · have hn1 : ¬ ((0 < d ∨ U = []) ∧ U.length ≤ s.steps) := by simpa using hc1
      have h1 := HU.2 hn1
      have h2 := HR.2 (fun ⟨ha, hb⟩ => hn1 ⟨ha.imp id (fun h => by
        rw [h, List.length_nil] at hal; rw [← List.length_eq_zero_iff]; omega),
        Nat.le_trans (by rw [hUlen, ← hsl, hal]; exact hsn) hb⟩)
      revert h1
      rcases (Spec.evalList ds d U).run.run s with ⟨r, t⟩
      intro h1; simp only at h1; subst h1
      exact ⟨h2.symm, fun h => absurd rfl h⟩
    · have hy1 : (0 < d ∨ U = []) ∧ U.length ≤ s.steps := by simpa using hc1
      rw [HU.1 hy1]
      simp only
      have hlk : ∀ j, ((slots.zip (U.map argVal)).lookup j).isNone = !decide (j ∈ slots) := by
        intro j
        have := lookup_zip_isSome slots (U.map argVal) j (by simp [hUlen, hsl])
        cases h : (slots.zip (U.map argVal)).lookup j <;> rw [h] at this <;> simp_all
      have hzm : ∀ j, (slots.zip (U.map argVal)).lookup j = ((slots.zip U).lookup j).map argVal :=
        lookup_zip_map argVal slots U
      have hcov : ∀ j < (F.params.map (·.name)).length, (slots.zip (U.map argVal)).lookup j = none →
          (dfltLit F.defaults j).isSome = true := by
        intro j hj hl
        rw [hn] at hj
        have hl' : (slots.zip U).lookup j = none := by
          rw [hzm] at hl; exact Option.map_eq_none_iff.mp hl
        have := hgi j hj (by omega)
        rw [hl', Option.orElse_none] at this
        rw [this]; rfl
      have hc : ((List.range (F.params.map (·.name)).length).filter fun j =>
          ((slots.zip (U.map argVal)).lookup j).isNone).length = n - slots.length := by
        rw [hn, ← hcnt]
        congr 1
        exact List.filter_congr fun j _ => hlk j
      have HB := bindDefaults_lits ds d _ _ F.defaults (slots.zip (U.map argVal)) { s with steps := s.steps - U.length }
        hcov (by rw [hn]; exact htys')
      simp only [hc] at HB
      have hnU : n = U.length + (n - slots.length) := by omega
      by_cases hc2 : (0 < d ∨ n - slots.length = 0) ∧ n - slots.length ≤ s.steps - U.length
      · have hyR : (0 < d ∨ args' = []) ∧ args'.length ≤ s.steps := by
          refine ⟨?_, by omega⟩
          rcases hy1.1 with h | h
          · exact .inl h
          · rcases hc2.1 with h' | h'
            · exact .inl h'
            · right; rw [← List.length_eq_zero_iff]; rw [h, List.length_nil] at hnU; omega
        rw [HB.1 hc2, HR.1 hyR]
        have hv : (List.range (F.params.map (·.name)).length).map
            (fun j => ((slots.zip (U.map argVal)).lookup j).getD (dval F.defaults j)) = args'.map argVal := by
          apply List.ext_getElem
          · simp only [List.length_map, List.length_range, hn, hal]
          · intro i h1 h2
            simp only [List.getElem_map, List.getElem_range, hzm]
            have hi : i < n := by simpa [hn] using h1
            have hg := hgi i hi (by omega)
            cases hl : (slots.zip U).lookup i with
            | some a =>
              rw [hl] at hg; simp only [Option.orElse_some, Option.some.injEq] at hg
              simp only [Option.map_some, Option.getD_some, hg]
            | none =>
              rw [hl, Option.orElse_none] at hg
              simp only [Option.map_none, Option.getD_none, dval, hg]
        rw [hv]
        have : s.steps - U.length - (n - slots.length) = s.steps - args'.length := by omega
        simp only [this]
        exact AgreeF.refl _
      · have h1 := HB.2 hc2
        have h2 := HR.2 (fun ⟨ha, hb⟩ => hc2 ⟨by
          rcases ha with h | h
          · exact .inl h
          · rw [h, List.length_nil] at hal; right; omega, by omega⟩)
        exact ⟨h1.trans h2.symm, fun h => absurd h1 h⟩

theorem AgreeF.cases {r r' : Except Spec.Stop α × Spec.St} (h : AgreeF r r') :
    r = r' ∨ (r.1 = .error .fuel ∧ r'.1 = .error .fuel) := by
  rcases r with ⟨a, t⟩
  rcases r' with ⟨a', t'⟩
  obtain ⟨h1, h2⟩ := h
  simp only at h1 h2
  subst h1
  by_cases hf : a = .error .fuel
  · exact .inr ⟨hf, hf⟩
  · exact .inl (by rw [h2 hf])

/-- **A call's arguments, as the lowering passes them**: with no parameters to resolve
    against the arguments as written, by position; else `resolveArgs`'s. galaspec's
    `funcArgs` and `evalList` of them end alike, or both run out of fuel. -/
theorem funcArgs_agree (ds : Spec.Decls) (d : Nat) (F : Spec.Func) (args args' : List Spec.Expr)
    (ar : Option (List String × List (Option Spec.Expr)))
    (har : ar = none ∨ ar = some (F.params.map (·.name), F.defaults)) (hr : resolveArgs ar args = some args')
    (hU : ∀ a ∈ args', Spec.isNamed a = false) (hL : args'.length = F.params.length)
    (htys : ∀ j < F.params.length, ∃ t, (F.params.map (·.type)).getD j none = some (.name t)) (s : Spec.St) :
    (Spec.funcArgs ds d F args).run.run s = (Spec.evalList ds d args').run.run s ∨
      (((Spec.funcArgs ds d F args).run.run s).1 = .error .fuel ∧ ((Spec.evalList ds d args').run.run s).1 = .error .fuel) := by
  rcases har with rfl | rfl
  · simp only [resolveArgs, Option.some.injEq] at hr
    subst hr
    left
    rw [Spec.funcArgs.eq_def]
    exact bindArgs_pos ds d _ _ _ _ hU (by simp [hL]) (fun j hj => htys j (by simpa using hj)) s
  · exact (funcArgs_resolve ds d F args args' htys hr s).cases

/-- **What `resolveArgs` gives**: literals only, or the arguments as written followed by
    literals (the lowering lowers the two without recursing into what is not written). -/
theorem resolveArgs_shape {ar : Option (List String × List (Option Spec.Expr))} {args args' : List Spec.Expr}
    (h : resolveArgs ar args = some args') :
    args'.all litArg = true ∨ (args' = args ++ args'.drop args.length ∧ (args'.drop args.length).all litArg = true) := by
  cases ar with
  | none =>
    simp only [resolveArgs, Option.some.injEq] at h; subst h
    right; simp
  | some p =>
  obtain ⟨names, dflts⟩ := p
  simp only [resolveArgs] at h
  split at h
  · cases h
  split at h
  · rename_i hA
    obtain ⟨D, hD, rfl⟩ := Option.map_eq_some_iff.mp h
    have hu : args.map Spec.unnamed = args := map_unnamed args (fun a ha => by
      have := List.all_eq_true.mp hA.2 a ha; simpa using this)
    rw [hu]
    right
    refine ⟨by simp, ?_⟩
    simp only [List.drop_left]
    obtain ⟨-, hDi⟩ := mapM_option _ _ _ hD
    refine List.all_eq_true.mpr fun e he => ?_
    obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp he
    exact (dfltLit_some (hDi i (by have := (mapM_option _ _ _ hD).1; simp at this ⊢; omega) hi)).2
  split at h
  · rename_i hU
    left
    obtain ⟨-, hai⟩ := mapM_option _ _ _ h
    refine List.all_eq_true.mpr fun e he => ?_
    obtain ⟨i, hi, rfl⟩ := List.mem_iff_getElem.mp he
    have hl := (mapM_option _ _ _ h).1
    have hg := hai i (by simp at hl ⊢; omega) hi
    simp only [List.getElem_range] at hg
    revert hg
    generalize (List.map Spec.unnamed args) = U at hU
    intro hg
    rename_i slots _ _
    cases hl' : (slots.zip U).lookup i with
    | some a =>
      rw [hl'] at hg; simp only [Option.orElse_some, Option.some.injEq] at hg; subst hg
      exact List.all_eq_true.mp hU _ (List.of_mem_zip (lookup_zip_mem _ _ _ hl')).2
    | none =>
      rw [hl', Option.orElse_none] at hg
      exact (dfltLit_some hg).2
  · cases h

end Gala.M5
