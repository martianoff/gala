/-
  # M5, steps 3a and 3b: direct calls, `return`, and `if` used as a value

  docs/FORMAL_SEMANTICS.MD, "M5". The reference lowering of calls of a program's functions,
  `return`, `if` used as a value, and function bodies into GoCore, and its forward
  simulation (`calls_correct`, `body_correct`, `stmts3_correct`).

  * **The calls** are of top-level functions whose parameters and result are `int`, `bool`
    or `string`, with positional arguments, one for each parameter (no named argument, no
    default). GoCore's call goes `evalCall` → `declaredFunc?` → `callValue` → `callBody`;
    galaspec's `eval` → `funcArgs` → `callFunc` → `runIn`. Both are unfolded here
    (`evalCall_fn`, `callValue_fn`, `callBody_ret`; `eval_call_run`, `bindArgs_pos`,
    `callFunc_run`, `runIn_res`). A name the lowering calls is no local (`Inv3`), so
    GoCore resolves it to the package's object before any builtin.
  * **`if` used as a value** (step 3b) is Go's function literal called at once (an IIFE),
    as the transformer emits it: `func() T { if c { T(a) } else { T(b) } }()`, each arm a
    tail (`lowerT`, `tailOf`: statements, then `return` of the last value). A function's
    last value is its tail too, so an `if` there needs no IIFE. No `return` is lowered
    inside an IIFE's arms (`ρ = none`): GALA's would leave the function, Go's the literal.
    GoCore's IIFE is unfolded by `evalExpr_iife` (`callBody0_ret`, `callBody0_panic`).
  * **The state relation** (`Inv3`) is step 2b's with every local known to the lowering;
    the results (`ERes3`, `ResL3`, `ResU3`, `ResB`, and `ResT` for tails) frame GoCore's
    whole state (`GFrame`: equal but for cells, their types, closures and the steps) and
    galaspec's (`SFrame`), and match `return`s.
  * **Steps** (`Spent`): GoCore spends no more than galaspec. GoCore takes one step per
    call, in `callBody` after the arguments; galaspec took one at the call node before
    them (at the `if` node for an IIFE), so a galaspec run that ends has paid for each of
    GoCore's.
  * **Depth.** A recursive call's GoCore depth is not bounded by the program's text, so
    the claim is for GoCore depths from `K * d` on, `d` galaspec's depth: each galaspec
    level costs GoCore at most `K` levels when `K` is at least 11 (an IIFE takes the most)
    and at least the depth of each call-free part (the lowering at `K` checks it; a larger
    `K` lowers the same, `lowerC_mono`, `lowerBody_mono`).
  * **Order.** Stated for GoCore's evaluator as it is, left to right;
    `Gala/M5/CallOrder.lean` says when GoCore's model of gc's order runs a body as
    written.
-/
import Gala.M5.UnapplyDecl
import Gala.M5.SprintfGo

namespace Gala.M5
open Gala.GoCore.Full

theorem nameOwner_obj (c : Ctx) (env : Env) (f : String) (p : PkgCtx) (o : Obj)
    (hpk : c.pkgs.get? env.pkg = some p) (hobj : p.objs.get? f = some o) :
    nameOwner c env f = some env.pkg := by
  unfold nameOwner
  rw [hpk]
  simp only [Std.HashMap.contains_eq_isSome_getElem?, ← Std.HashMap.get?_eq_getElem?, hobj, Option.isSome_some, ite_true]

/-- The declared function a call names, as GoCore's value. -/
def declFn (P f : String) : Val := .func_ (.func_ [] [] false) (some (.decl P f []))

section
variable (c : Ctx) (env : Env) (f : String) (p : PkgCtx) (fi : Nat) (sig : Sig) (body : List Stmt)
  (hpk : c.pkgs.get? env.pkg = some p) (hl : env.lookup f = none) (ht : env.tenv = [])
  (hobj : p.objs.get? f = some (.func fi [] sig (some body)))
include hpk hl ht hobj

theorem typeOf_fn (n : Nat) (g : St) : (typeOf? c (n + 1) env (.ident f)).run.run g = (.ok none, g) := by
  have h2 := hobj; have h1 := hpk
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  rw [typeOf?.eq_2]
  simp [hl, ht, nameOwner_obj c env f p _ hpk hobj, h1, h2]
  rfl

omit ht in
theorem declaredFunc_fn (n : Nat) (g : St) :
    (declaredFunc? c (n + 1) env (.ident f)).run.run g = (.ok (some (declFn env.pkg f)), g) := by
  have h2 := hobj; have h1 := hpk
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  unfold declaredFunc?
  simp [hl, nameOwner_obj c env f p _ hpk hobj, h1, h2]
  rfl

omit hl ht in
/-- A call of a non-generic declared function never takes `genericArgs`. -/
theorem genericArgsNeeded_fn (args : List Expr) :
    genericArgsNeeded c env (declFn env.pkg f) args false = false := by
  have h1 := hpk; have h2 := hobj
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  simp [genericArgsNeeded, declFn, h1, h2, fieldListNames]

theorem evalCall_fn (n : Nat) (args : List Expr) (g : St) :
    (evalCall c (n + 2) env (.ident f) args false).run.run g =
      (do callValue c (n + 1) (declFn env.pkg f) (← evalArgs c (n + 1) env args) false).run.run g := by
  rw [evalCall.eq_2]
  simp only [grun_bind, typeOf_fn c env f p fi sig body hpk hl ht hobj]
  simp only [hl, nameOwner_obj c env f p _ hpk hobj, Option.isNone_some, Bool.and_false,
    Bool.false_eq_true, ite_false]
  rw [grun_bind, declaredFunc_fn c env f p fi sig body hpk hl hobj]
  simp only [genericArgsNeeded_fn c env f p fi sig body hpk hobj, Bool.false_eq_true, ite_false]
  simp only [grun_bind]
end

theorem callValue_fn (c : Ctx) (P f : String) (p : PkgCtx) (fi : Nat) (sig : Sig) (body : List Stmt)
    (hpk : c.pkgs.get? P = some p) (hobj : p.objs.get? f = some (.func fi [] sig (some body)))
    (hstd : P ≠ stdPath) (n : Nat) (vs : List Val) (g : St) :
    (callValue c (n + 1) (declFn P f) vs false).run.run g =
      (callBody c n { pkg := P, file := fi, tenv := [] } sig (some body) none vs false).run.run g := by
  have h1 := hpk; have h2 := hobj
  simp only [Std.HashMap.get?_eq_getElem?] at h1 h2
  unfold callValue
  simp [declFn, hstd, pkgCtx, h1, h2, bindTParams, fieldListNames]

/-! ### A function's body, called -/

/-- A `for` loop each of whose iterations ends normally as `step` says: the loop's result
    is the fold of `step` over the list. -/
theorem forIn_steps {A : Type} (F : A → Env → GM (ForInStep Env)) (step : A → Env × St → Env × St)
    (P : A → Prop) (hF : ∀ a env g, P a → (F a env).run.run g = (.ok (.yield (step a (env, g)).1), (step a (env, g)).2)) :
    ∀ (l : List A) (env : Env) (g : St), (∀ a ∈ l, P a) →
      (forIn l env F).run.run g = (.ok (l.foldl (fun s a => step a s) (env, g)).1, (l.foldl (fun s a => step a s) (env, g)).2)
  | [], env, g, _ => rfl
  | a :: l, env, g, hP => by
    rw [List.forIn_cons, grun_bind, hF a env g (hP a (by simp))]
    exact forIn_steps F step P hF l _ _ (fun b hb => hP b (by simp [hb]))

/-- The type a parameter's type expression names, for the kinds: a base kind's name, else
    a struct of `main`. -/
def teTy : Expr → Ty
  | .ident "int" => intTy
  | .ident "bool" => .bool
  | .ident "string" => .string
  | .ident S => .named "main" S []
  | _ => .string

theorem teTy_kind {c : Ctx} {P : String} (k : Kind) (hk : KindP c P k) : teTy (.ident (kindName k)) = kindTy k := by
  rcases hk with hb | ⟨_, hk⟩
  · cases k <;> first | rfl | cases hb
  · cases k with
    | struct_ S fs =>
      obtain ⟨⟨pm, fi, h⟩, _⟩ := hk
      have hn := structOK_name h
      simp only [List.mem_cons, List.not_mem_nil, or_false, not_or] at hn
      simp only [kindName, kindTy]
      unfold teTy; split <;> simp_all
    | sealed_ T cs =>
      obtain ⟨⟨pm, fi, h⟩, _⟩ := hk
      have hn := sealedOK_name h
      simp only [List.mem_cons, List.not_mem_nil, or_false, not_or] at hn
      simp only [kindName, kindTy]
      unfold teTy; split <;> simp_all
    | _ => rfl

theorem teTy_base (k : Kind) (hb : k.base = true) : teTy (.ident (kindName k)) = kindTy k := by
  cases k <;> first | rfl | cases hb

/-- One parameter bound: a new cell holding the argument with its type. -/
def paramStep : (String × Expr) × Val → Env × St → Env × St
  | ((x, te), v), (env, g) =>
    (env.bind x g.cells.size, { g with cells := g.cells.push (defaultVal v), types := g.types.push (teTy te) })

/-- The signature the lowering gives a function: one parameter per name, one result. -/
def lowerSigOf (xks : List (String × Kind)) (ρ : Kind) : Sig :=
  .mk (xks.map fun xk => .mk [xk.1] (.ident (kindName xk.2))) [.mk [] (.ident (kindName ρ))] false

/-- The environment a function's body is called in, before its parameters. -/
def calleeEnv (P : String) (fi : Nat) : Env := { pkg := P, file := fi, tenv := [] }

/-- The parameters of a called function, bound: GoCore's environment and state. -/
def paramsBound (xks : List (String × Kind)) (vs : List Val) (env : Env) (g : St) : Env × St :=
  ((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip vs).foldl (fun s a => paramStep a s) (env, g)

/-- An argument of a parameter's kind, a kind functions of `P` hold values of. -/
def ArgRel (c : Ctx) (P : String) (xk : String × Kind) (w : Val) : Prop := KindP c P xk.2 ∧ ∃ v, KV xk.2 v w

/-- Arguments of the parameters' kinds, one each. -/
def ArgsRel (c : Ctx) (P : String) : List (String × Kind) → List Val → Prop
  | [], [] => True
  | xk :: xks, w :: ws => ArgRel c P xk w ∧ ArgsRel c P xks ws
  | _, _ => False

theorem argsRel_length {c : Ctx} {P : String} : ∀ {xks : List (String × Kind)} {vs : List Val}, ArgsRel c P xks vs → xks.length = vs.length
  | [], [], _ => rfl
  | _ :: _, _ :: _, h => by simp [argsRel_length h.2]

theorem zip_args {c : Ctx} {P : String} : ∀ {xks : List (String × Kind)} {vs : List Val}, ArgsRel c P xks vs →
    ∀ a ∈ (xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip vs,
      ∃ k v, a.1.2 = .ident (kindName k) ∧ KindP c P k ∧ KV k v a.2
  | [], [], _, a, ha => by simp at ha
  | xk :: xks, w :: ws, ⟨⟨hkp, v, hv⟩, h⟩, a, ha => by
    simp only [List.map_cons, List.zip_cons_cons, List.mem_cons] at ha
    rcases ha with rfl | ha
    · exact ⟨xk.2, v, rfl, hkp, hv⟩
    · exact zip_args h a ha

theorem flatMap_single {α β : Type} (f : α → β) (l : List α) : l.flatMap (fun a => [f a]) = l.map f := by
  induction l with
  | nil => rfl
  | cons a l ih => simp [ih]

theorem paramStep_defers (a : (String × Expr) × Val) (s : Env × St) : (paramStep a s).2.defers = s.2.defers := by
  rcases a with ⟨⟨x, te⟩, v⟩; rfl

theorem foldl_paramStep_defers : ∀ (l : List ((String × Expr) × Val)) (s : Env × St),
    (l.foldl (fun s a => paramStep a s) s).2.defers = s.2.defers
  | [], _ => rfl
  | a :: l, s => by rw [List.foldl_cons, foldl_paramStep_defers l, paramStep_defers]


/-- One parameter bound, as `callBody`'s loop does it. -/
theorem param_iter (c : Ctx) (n : Nat) (P : String) (fi : Nat)
    (hnames : ∀ k, k.base = true → nameOwner c (calleeEnv P fi) (kindName k) = none) (x : String) (k : Kind) (v : Spec.Val)
    (w : Val) (hkp : KindP c P k) (hv : KV k v w) (env : Env) (g : St) :
    (do let t ← evalType c (n + 2) (calleeEnv P fi) (.ident (kindName k))
        let w' ← convert c (n + 2) t w
        let cell ← allocAs t w'
        pure (ForInStep.yield (env.bind x cell)) : GM (ForInStep Env)).run.run g =
      (.ok (.yield (paramStep ((x, .ident (kindName k)), w) (env, g)).1),
        (paramStep ((x, .ident (kindName k)), w) (env, g)).2) := by
  have he := evalType_kindP n (calleeEnv P fi) k hkp rfl (by simp [calleeEnv, Env.lookup]) rfl hnames g
  simp only [grun_bind, he, convert_kv c n hv g, allocAs_run, paramStep, teTy_kind k hkp]
  rfl

/-- **A lowered function's body, called.** GoCore's `callBody` on the lowered signature,
    arguments of the parameters' kinds: one step taken, the parameters bound to new
    cells holding the arguments with their types, a list of deferred calls of its own;
    when the body returns a value of the result's kind with that list still empty, the
    call's result is that value with the result's type, and the list is gone. -/
theorem callBody_ret (c : Ctx) (n : Nat) (P : String) (fi : Nat) (xks : List (String × Kind))
    (ρ : Kind) (hρ : KindP c P ρ) (body : List Stmt) (vs : List Val) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (hargs : ArgsRel c P xks vs) (hnames : ∀ k, k.base = true → nameOwner c (calleeEnv P fi) (kindName k) = none)
    (v : Spec.Val) (w : Val) (hw : KV ρ v w) (g1 : St)
    (hb : (execStmts c (n + 2) (paramsBound xks vs (calleeEnv P fi).push { g with steps := k }).1 body).run.run
      { (paramsBound xks vs (calleeEnv P fi).push { g with steps := k }).2 with
        defers := [] :: g.defers } = (.error (.ret [w]), g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 3) (calleeEnv P fi) (lowerSigOf xks ρ) (some body) none vs false).run.run g =
      (.ok [defaultVal w], { g1 with defers := g.defers }) := by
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
  have hcv : ∀ g', (convert c (n + 2) (kindTy ρ) w).run.run g' = (.ok (defaultVal w), g') :=
    fun g' => convert_kv c n hw g'
  simp only [run_pureM]
  simp [hcv, gget_run, gmodify_run, hd, grun_bind]
  rfl

/-- **`callBody_ret` for a method with a blank receiver** (`func (_ C) m(..)`, a sealed
    case's `Apply`): the receiver saved in a cell of its own first, bound to no name. -/
theorem callBody_retR (c : Ctx) (n : Nat) (P : String) (fi : Nat) (xks : List (String × Kind))
    (ρ : Kind) (hρ : KindP c P ρ) (body : List Stmt) (vs : List Val) (r : Val) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (hargs : ArgsRel c P xks vs) (hnames : ∀ k, k.base = true → nameOwner c (calleeEnv P fi) (kindName k) = none)
    (v : Spec.Val) (w : Val) (hw : KV ρ v w) (g1 : St)
    (hb : (execStmts c (n + 2) (paramsBound xks vs (calleeEnv P fi).push
        { g with steps := k, cells := g.cells.push r, types := g.types.push r.ty }).1 body).run.run
      { (paramsBound xks vs (calleeEnv P fi).push
          { g with steps := k, cells := g.cells.push r, types := g.types.push r.ty }).2 with
        defers := [] :: g.defers } = (.error (.ret [w]), g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 3) (calleeEnv P fi) (lowerSigOf xks ρ) (some body) (some ("_", r)) vs false).run.run g =
      (.ok [defaultVal w], { g1 with defers := g.defers }) := by
  rw [show n + 3 = (n + 2).succ from rfl, lowerSigOf, callBody.eq_2]
  simp only [grun_bind, gtick_succ g k hk, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  simp only [alloc, allocAs_run]
  have hbind : ∀ (e : Env) (cl : Nat), e.bind "_" cl = e := fun e cl => by simp [Env.bind]
  simp only [hbind]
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
  have hcv : ∀ g', (convert c (n + 2) (kindTy ρ) w).run.run g' = (.ok (defaultVal w), g') :=
    fun g' => convert_kv c n hw g'
  simp only [run_pureM]
  simp [hcv, gget_run, gmodify_run, hd, grun_bind]
  rfl

/-- **... and when it panics**, with its list of deferred calls still empty: the call
    panics the same way, the list gone. -/
theorem callBody_panic (c : Ctx) (n : Nat) (P : String) (fi : Nat) (xks : List (String × Kind))
    (ρ : Kind) (hρ : KindP c P ρ) (body : List Stmt) (vs : List Val) (g : St) (k : Nat) (hk : g.steps = k + 1)
    (hargs : ArgsRel c P xks vs) (hnames : ∀ k, k.base = true → nameOwner c (calleeEnv P fi) (kindName k) = none)
    (pv : Val) (rt : Bool) (g1 : St)
    (hb : (execStmts c (n + 2) (paramsBound xks vs (calleeEnv P fi).push { g with steps := k }).1 body).run.run
      { (paramsBound xks vs (calleeEnv P fi).push { g with steps := k }).2 with
        defers := [] :: g.defers } = (.error (.panic pv rt), g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 3) (calleeEnv P fi) (lowerSigOf xks ρ) (some body) none vs false).run.run g =
      (.error (.panic pv rt), { g1 with defers := g.defers }) := by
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
  simp only [run_pureM]
  simp [gget_run, gmodify_run, hd, grun_bind]
  rfl

theorem callBody0_ret (c : Ctx) (n : Nat) (env : Env) (k : Kind) (hkb : k.base = true) (body : List Stmt) (g : St) (j : Nat)
    (hj : g.steps = j + 1) (ht : env.tenv = []) (hl : env.lookup (kindName k) = none)
    (ho : nameOwner c env (kindName k) = none)
    (v : Spec.Val) (w : Val) (hw : VRel v w) (hwk : valKind v = some k) (g1 : St)
    (hb : (execStmts c (n + 2) env.push body).run.run { g with steps := j, defers := [] :: g.defers } =
      (.error (.ret [w]), g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 3) env (lowerSigOf [] k) (some body) none [] false).run.run g =
      (.ok [defaultVal w], { g1 with defers := g.defers }) := by
  rw [show n + 3 = (n + 2).succ from rfl, lowerSigOf, callBody.eq_2]
  simp only [grun_bind, gtick_succ g j hj, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  have hty : ∀ g', (evalType c (n + 2) env (.ident (kindName k))).run.run g' = (.ok (kindTy k), g') :=
    fun g' => evalType_kind c n env k g' hkb hl ht ho
  have hcv : ∀ g', (convert c (n + 2) (kindTy k) w).run.run g' = (.ok (defaultVal w), g') :=
    fun g' => convert_kind c n v w k g' hw hwk
  simp only [List.flatMap_cons, List.isEmpty_nil, ite_true, List.append_nil, List.map_nil, List.flatMap_nil, List.length_nil, bne_self_eq_false, Bool.false_eq_true, ite_false,
    List.forIn_nil, run_pureM, grun_bind, hty, List.mapM_cons, List.mapM_nil, List.zip_cons_cons,
    List.zip_nil_right, List.forIn_cons, emptyStr_isEmpty, Bool.not_true, gtryCatch, gget_run, gmodify_run]
  rw [hb]
  simp only [run_pureM]
  simp [hcv, gget_run, gmodify_run, hd, grun_bind]
  rfl

theorem callBody0_panic (c : Ctx) (n : Nat) (env : Env) (k : Kind) (hkb : k.base = true) (body : List Stmt) (g : St) (j : Nat)
    (hj : g.steps = j + 1) (ht : env.tenv = []) (hl : env.lookup (kindName k) = none)
    (ho : nameOwner c env (kindName k) = none) (pv : Val) (rt : Bool) (g1 : St)
    (hb : (execStmts c (n + 2) env.push body).run.run { g with steps := j, defers := [] :: g.defers } =
      (.error (.panic pv rt), g1))
    (hd : g1.defers = [] :: g.defers) :
    (callBody c (n + 3) env (lowerSigOf [] k) (some body) none [] false).run.run g =
      (.error (.panic pv rt), { g1 with defers := g.defers }) := by
  rw [show n + 3 = (n + 2).succ from rfl, lowerSigOf, callBody.eq_2]
  simp only [grun_bind, gtick_succ g j hj, Bool.not_false, ite_true, Bool.false_and,
    Bool.false_eq_true, ite_false, run_pureM]
  have hty : ∀ g', (evalType c (n + 2) env (.ident (kindName k))).run.run g' = (.ok (kindTy k), g') :=
    fun g' => evalType_kind c n env k g' hkb hl ht ho
  simp only [List.flatMap_cons, List.isEmpty_nil, ite_true, List.append_nil, List.map_nil, List.flatMap_nil,
    List.length_nil, bne_self_eq_false, Bool.false_eq_true, ite_false, List.forIn_nil, run_pureM, grun_bind, hty,
    List.mapM_cons, List.mapM_nil, List.zip_cons_cons, List.zip_nil_right, List.forIn_cons, emptyStr_isEmpty,
    Bool.not_true, gtryCatch, gget_run, gmodify_run]
  rw [hb]
  simp only [run_pureM]
  simp [gget_run, gmodify_run, hd, grun_bind]
  rfl

/-! ### galaspec's call, unfolded -/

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

/-- A kind galaspec checks as a type: `int`, `bool`, `string`, or a struct the program
    declares. -/
def SpecK (ds : Spec.Decls) (k : Kind) : Prop :=
  k.base = true ∨ (ds.structs.lookup (kindName k)).isSome = true ∨
    (ds.sealeds.lookup (kindName k)).isSome = true

theorem checkTy_kind (ds : Spec.Decls) (k : Kind) (hb : SpecK ds k) (c : Spec.Core) :
    (Spec.checkTy ds (.name (kindName k))).run.run c = (.ok (kindName k), c) := by
  rcases hb with hb | hb | hb
  · cases k <;> first | rfl | cases hb
  · simp only [Spec.checkTy, hb, Bool.or_true, Bool.true_or]
    rfl
  · simp only [Spec.checkTy, hb, Bool.or_true]
    rfl

/-- The frame galaspec calls a function in: its parameters bound to the arguments. -/
def specFrame (ps : List Spec.Param) (vs : List Spec.Val) : Spec.Env :=
  (ps.zip vs).foldl (fun ρ (p, v) => Spec.bind ρ p.name ⟨v, false⟩) []

/-- **A call of a function whose parameters and result are of the kinds**, on as many
    arguments as parameters: what its body gives, run in the frame of its parameters,
    unless that is `unit` (which a body of the result's kind never gives). -/
theorem callFunc_run (ds : Spec.Decls) (d : Nat) (F : Spec.Func) (vs : List Spec.Val) (s : Spec.St)
    (hp : ∀ p ∈ F.params, ∃ k, SpecK ds k ∧ p.type = some (.name (kindName k))) (ρ : Kind) (hρb : SpecK ds ρ)
    (hr : F.result = some (.name (kindName ρ))) (hl : vs.length = F.params.length)
    (r : Except Spec.Stop Spec.Val) (t : Spec.St)
    (hrun : (runIn ds d (specFrame F.params vs) F.body).run.run s = (r, t))
    (hu : r ≠ .ok .unit) :
    (callFunc ds d F vs).run.run s = (r, t) := by
  rw [Spec.callFunc.eq_def]
  simp only [hl, bne_self_eq_false, Bool.false_eq_true, ite_false]
  rw [Spec.run_bind_eq, forIn_fold _ (fun _ _ => PUnit.unit) (fun p : Spec.Param => ∃ k, SpecK ds k ∧ p.type = some (.name (kindName k)))
    ?step _ _ _ hp]
  case step =>
    rintro p u s' ⟨k, hkb, hk⟩
    simp only [Spec.run_bind_eq, run_discard, Spec.run_liftM, hk, Spec.checkOptTy, checkTy_kind _ _ hkb]
    rfl
  simp only [hr, Spec.run_bind_eq, run_discard, Spec.run_liftM, checkTy_kind _ _ hρb]
  unfold specFrame at hrun
  simp only [hrun]
  rcases r with e | v
  · rfl
  · cases v <;> first | exact absurd rfl hu | rfl

/-- galaspec's call of a name that resolves to a function `F`: one step, then `F`'s
    arguments bound, then the call. -/
theorem eval_call_run (ds : Spec.Decls) (d k : Nat) (f : String) (args : List Spec.Expr) (F : Spec.Func)
    (s : Spec.St) (hs : s.steps = k + 1) (hres : Spec.resolve ds s.locals s.globals f = .func F) :
    (eval ds (d + 1) (.call (.name f) args)).run.run s =
      (do callFunc ds d F (← funcArgs ds d F args)).run.run { s with steps := k } := by
  rw [eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  simp only [Spec.run_liftM, Spec.run_getCore]
  rw [show s.globals = ({ s with steps := k } : Spec.St).globals from rfl,
    show s.locals = ({ s with steps := k } : Spec.St).locals from rfl] at hres
  simp only [hres]
  rw [Spec.run_bind_eq]

theorem eval_ret_run (ds : Spec.Decls) (d k : Nat) (x : Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1) :
    (eval ds (d + 1) (.ret (some x))).run.run s = match (eval ds d x).run.run { s with steps := k } with
      | (.ok v, t) => (.error (.ret v), t)
      | (.error e, t) => (.error e, t) := by
  rw [eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  rcases (eval ds d x).run.run { s with steps := k } with ⟨r, t⟩
  cases r <;> rfl

end SpecCall

/-! ## The lowering of calls and `return` -/

/-- The kind of a type the lowering accepts: `int`, `bool` or `string`. -/
def tyKindS : Spec.Ty → Option Kind
  | .name "int" => some .int
  | .name "bool" => some .bool
  | .name "string" => some .str
  | _ => none

theorem tyKindS_some {t : Spec.Ty} {k : Kind} (h : tyKindS t = some k) : t = .name (kindName k) := by
  unfold tyKindS at h; split at h <;> cases h <;> rfl

theorem tyKindS_base {t : Spec.Ty} {k : Kind} (h : tyKindS t = some k) : k.base = true := by
  unfold tyKindS at h; split at h <;> cases h <;> rfl

/-- What the lowering knows of the program: the functions it calls, each one's parameters'
    kinds and its result's (`fn`, which a `Sigs` is used as), and the structs whose values it
    holds, each one's fields (`st`); and the program's step factor `S` (step 4b): GoCore
    spends at most `S` steps for each of galaspec's (`Spent`), `1` unless a construct of the
    program costs GoCore more than galaspec at its own node (`progSigs` sets it, `progSigs_S`). -/
structure Sigs where
  fn : String → Option (List Kind × Kind)
  st : String → Option Fields := fun _ => none
  /-- The sealed types whose values the lowering holds (step 4b), each one's cases. -/
  se : String → Option Cases := fun _ => none
  /-- Each case of those sealed types, by name: its sealed type and that type's cases. -/
  ce : String → Option (String × Cases) := fun _ => none
  S : Nat := 1
  S_pos : 1 ≤ S := by omega
  /-- Whether the lowered code may call `fmt` (step 5b: an interpolation with an embedded
      expression is `fmt.Sprintf`): the file imports `fmt` under its own name. -/
  fm : Bool := false

instance : CoeFun Sigs (fun _ => String → Option (List Kind × Kind)) := ⟨Sigs.fn⟩

/-- The signatures `fn`, no struct. -/
def Sigs.ofFn (fn : String → Option (List Kind × Kind)) : Sigs := { fn }

@[simp] theorem Sigs.ofFn_apply (fn : String → Option (List Kind × Kind)) (f : String) :
    (Sigs.ofFn fn) f = fn f := rfl

/-- Fields as kinds, each field's type given a kind by `tk`, with whether it is a `var`. -/
def fieldsWith (tk : Spec.Ty → Option Kind) : List Spec.Field → Option Fields
  | [] => some .nil
  | f :: fs => do
    let k ← tk (← f.type)
    let r ← fieldsWith tk fs
    pure (.cons f.name f.mutable k r)

/-- A sealed case field's kind: `int`, `bool` or `string`. -/
def bkindOf : Spec.Ty → Option BKind
  | .name "int" => some .int
  | .name "bool" => some .bool
  | .name "string" => some .str
  | _ => none

/-- A sealed case's fields: each a `val` of `int`, `bool` or `string`. -/
def caseFieldsOf : List Spec.Field → Option (List (String × BKind))
  | [] => some []
  | f :: fs => do
    if f.mutable then none
    let b ← bkindOf (← f.type)
    let r ← caseFieldsOf fs
    pure ((f.name, b) :: r)

/-- A sealed type's cases with their tags, as the transformer numbers them (`sealed.go`):
    the default case `0`, the others from `n` on in order. -/
def casesOf : Nat → List Spec.Variant → Option Cases
  | _, [] => some []
  | n, v :: vs => do
    let fl ← caseFieldsOf v.fields
    if v.isDefault then pure ((v.name, 0, fl) :: (← casesOf n vs))
    else pure ((v.name, n, fl) :: (← casesOf (n + 1) vs))

/-- Each case's field names distinct, and every field of one name of one kind: the
    transformer then keeps each field's name as its slot's (`layoutSealedFields`). -/
def slotsAgree (cs : Cases) : Bool :=
  cs.all fun c => decide (c.2.2.map (·.1)).Nodup && c.2.2.all fun f => (slotsOf cs).lookup f.1 == some f.2

/-- The methods the transformer declares on a sealed type: a case field of one of these
    names would be stored under another (`layoutSealedFields`). -/
def sealedMethodNames (cs : Cases) : List String :=
  ["Copy", "Equal", "String", "Apply", "Unapply"] ++ cs.flatMap fun c => ["is" ++ c.1, "Is" ++ c.1]

/-- Each case has at most two fields: a case's `Unapply` returns its fields as one value,
    the pair `std.Tuple` for two, `std.Tuple3` and on for more, which the standard library's
    excerpt does not copy (step 4b2). -/
def arityOK (cs : Cases) : Bool := cs.all fun c => decide (c.2.2.length ≤ 2)

/-- No two cases share a tag (two default cases would): `Unapply`'s test `v._variant == _T_C`
    tells the cases apart (step 4b2). -/
def tagsOK (cs : Cases) : Bool := decide (cs.map (·.2.1)).Nodup

/-- **The program's sealed types the lowering holds values of**: each one's cases, where
    every case field is a `val` of a base type, the slots agree (`slotsAgree`), no field is
    named like a method of the type, each case has at most two fields (`arityOK`), no two
    cases share a tag (`tagsOK`), and the
    program declares no method (a method of the type renames a field of its name,
    `layoutSealedFields`). -/
def sealedTable (ds : Spec.Decls) (T : String) : Option Cases :=
  (ds.sealeds.lookup T).bind fun vs => (casesOf 1 vs).bind fun cs =>
    if ((!ds.unsupported.contains "method" &&
        cs.all (fun c => c.2.2.all fun f => !(sealedMethodNames cs).contains f.1)) && slotsAgree cs) && (arityOK cs && tagsOK cs)
    then some cs
    else none

/-- The kind of a field's type: `int`, `bool`, `string`, a struct of the program whose
    fields have kinds, at most `d` deep, or a sealed type of the table. A recursive struct
    has no kind at any `d`. -/
def tyKindD (ds : Spec.Decls) : Nat → Spec.Ty → Option Kind
  | 0, t => tyKindS t
  | d + 1, t =>
    match tyKindS t with
    | some k => some k
    | none =>
      match t with
      | .name S =>
        match ds.structs.lookup S with
        | some l => (fieldsWith (tyKindD ds d) l).map (.struct_ S)
        | none => (sealedTable ds S).map (.sealed_ S)
      | _ => none

/-- A struct's fields as kinds, at most `d` deep. -/
def kindFieldsD (ds : Spec.Decls) (d : Nat) : List Spec.Field → Option Fields := fieldsWith (tyKindD ds d)

/-- How deep the program's types can nest: one level per declared type. -/
def typeFuel (ds : Spec.Decls) : Nat := ds.structs.length + 1

/-- A struct's fields as kinds (`kindFieldsD` at the program's nesting bound). -/
def kindFields (ds : Spec.Decls) (l : List Spec.Field) : Option Fields := kindFieldsD ds (typeFuel ds) l

/-- The program's structs whose fields have kinds: each one's fields. -/
def structTable (ds : Spec.Decls) (S : String) : Option Fields :=
  (ds.structs.lookup S).bind (kindFields ds)

/-- The kind of a type: `int`, `bool`, `string`, a struct of the table `st`, or a sealed
    type of the table `se`. -/
def tyKindT (st : String → Option Fields) (se : String → Option Cases) (t : Spec.Ty) : Option Kind :=
  match tyKindS t with
  | some k => some k
  | none =>
    match t with
    | .name S =>
      match st S with
      | some fs => some (.struct_ S fs)
      | none => (se S).map (.sealed_ S)
    | _ => none

/-- A kind of a signature: `int`, `bool`, `string`, a struct of the table `st`, or a sealed
    type of the table `se`. -/
def StK (st : String → Option Fields) (se : String → Option Cases) (k : Kind) : Prop :=
  k.base = true ∨ (∃ S fs, k = .struct_ S fs ∧ st S = some fs) ∨ ∃ T cs, k = .sealed_ T cs ∧ se T = some cs

theorem tyKindT_some {st : String → Option Fields} {se : String → Option Cases} {t : Spec.Ty} {k : Kind}
    (h : tyKindT st se t = some k) : t = .name (kindName k) ∧ StK st se k := by
  unfold tyKindT at h
  split at h
  · rename_i k' hk; cases h; exact ⟨tyKindS_some hk, Or.inl (tyKindS_base hk)⟩
  · split at h
    · rename_i S _
      split at h
      · rename_i fs hst
        cases h
        exact ⟨rfl, Or.inr (Or.inl ⟨S, fs, rfl, hst⟩)⟩
      · simp only [Option.map_eq_some_iff] at h
        obtain ⟨cs, hcs, rfl⟩ := h
        exact ⟨rfl, Or.inr (Or.inr ⟨S, cs, rfl, hcs⟩)⟩
    · cases h

/-- A function's parameters and result, when each is of a kind, its structs those of the
    table `st`, its sealed types those of `se`. -/
def sigOf (st : String → Option Fields) (se : String → Option Cases) (F : Spec.Func) :
    Option (List (String × Kind) × Kind) := do
  let xks ← F.params.mapM fun p => do pure (p.name, ← tyKindT st se (← p.type))
  let ρ ← tyKindT st se (← F.result)
  pure (xks, ρ)

/-- A name the transformer gives its temporaries (`_tmp_1`, ..., and a `match`'s subject
    `_subj`): no GALA name the lowering takes is one (`FunRel`, `lowerFun`). -/
def isTmp (x : String) : Bool := x.toList.take 5 == ['_', 't', 'm', 'p', '_'] || x == "_subj"

/-- The kinds of a struct's fields, in order. -/
def Fields.kinds : Fields → List Kind
  | .nil => []
  | .cons _ _ k r => k :: r.kinds

/-- A constructor's lowered arguments as the transformer writes them in the literal: a
    `val` field's wrapped in `std.NewImmutable`. -/
def wrapArgs : Fields → List Expr → List Expr
  | .cons _ m _ r, a :: as => (if m then a else .call newImmSel [a] false) :: wrapArgs r as
  | _, _ => []

/-- A call somewhere in an operator tree, or an `if` used as a value (Go's function literal
    called at once): an expression step 2a's lowering does not take. -/
def hasCall : Spec.Expr → Bool
  | .call .. => true
  | .ifExpr .. => true
  | .select .. => true
  | .paren e => hasCall e
  | .unary _ e => hasCall e
  | .binary _ l r => hasCall l || hasCall r
  | _ => false

/-- A call-free expression, at most `K` deep in GoCore: step 2a's lowering. -/
def lowerLeaf (K : Nat) (κ : String → Option Kind) (e : Spec.Expr) : Option (Kind × Expr) :=
  if gdepth e ≤ K then lowerX κ e else none

/-- `return le`: the tail of a value. -/
def retTail : Kind × Expr → Kind × List Stmt
  | (k, le) => (k, [.ret [le]])

/-- A tail the lowering builds from statements (`lowerT`) rather than from one expression:
    an `if` with an `else`, a block, a `return`, a `match` (step 4c). -/
def isCompound : Spec.Expr → Bool
  | .ifExpr .. | .ifStmt _ (.block _) (some _) | .block _ | .ret (some _) | .mtch .. => true
  | _ => false

/-- A block. -/
def isBlock : Spec.Expr → Bool
  | .block _ => true
  | _ => false

/-- The tail of `x`: `lowerT`'s for a compound one, else `return` of the expression. Both
    results are passed in, so the recursive calls stay on `x`. -/
def armOf (x : Spec.Expr) (t : Unit → Option (Kind × List Stmt)) (e : Unit → Option (Kind × Expr)) :
    Option (Kind × List Stmt) :=
  if isCompound x then t () else (e ()).map retTail

/-- `if lc { ta } else { tb }`. -/
def ifT (lc : Expr) (ta tb : List Stmt) : Stmt := .if_ none lc ta (some (.block tb))

/-- An `if` whose two arms end with values of one kind: its kind and the `if`. -/
def ifOf (rc : Option (Kind × Expr)) (ra rb : Option (Kind × List Stmt)) : Option (Kind × Stmt) :=
  match rc, ra, rb with
  | some (.bool, lc), some (ka, ta), some (kb, tb) => if ka = kb then some (ka, ifT lc ta tb) else none
  | _, _, _ => none

/-- Go's function literal of no parameters and result kind `k`, called at once (an IIFE). -/
def iife (k : Kind) (st : Stmt) : Expr := .call (.funcLit (lowerSigOf [] k) [st]) [] false

/-! ### A `match` (step 4c) -/

/-- The `i`-th temporary of a loop step or a `match`, `_tmp_{i+1}`. The transformer numbers its
    temporaries across the program; the reference numbers them per step (per `match`) from 1, and the
    renaming between the two is M6's normalization. -/
def tmpName (i : Nat) : String := "_tmp_" ++ toString (i + 1)

/-- The transformer's name for a `match`'s subject. -/
def subjName : String := "_subj"

/-- `x := e` -/
def defineS (x : String) (e : Expr) : Stmt := .assign ":=" [.ident x] [e]

/-- The temporary the transformer reads a binder `x`'s field into: `_tmp_x`. -/
def binderTmp (x : String) : String := "_tmp_" ++ x

/-- A pattern binder the lowering takes: a name starting with a lower-case letter (so
    galaspec binds it, never reading it as a stable identifier, and no temporary is named
    like it), neither `true` nor `false`. -/
def binderOK (x : String) : Bool :=
  (match x.toList with | c :: _ => c.isLower | [] => false) && x != "true" && x != "false"

/-- An extractor's sub-pattern the lowering takes: `_` (`none`) or a binder. -/
def subPat : Spec.Pat → Option (Option String)
  | .wild => some none
  | .name x => if binderOK x then some (some x) else none
  | _ => none

/-- **An arm's pattern**, on a subject of a sealed type: the extractor of case `C` (fields
    `fl`), each field `_` or a binder (a case of no field, `C()` or bare `C`, included); or a
    catch-all, `_` or a binder. -/
inductive ArmPat
  | ext (C : String) (fl : List (String × BKind)) (bs : List (Option String))
  | wild
  | bind (x : String)

/-- An arm's pattern on a subject of a sealed type with cases `cs`, when the lowering takes it. -/
def armPat (cs : Cases) : Spec.Pat → Option ArmPat
  | .extract C ps => do
    let (_, fl) ← cs.lookup C
    let bs ← ps.mapM subPat
    if bs.length = fl.length then some (.ext C fl bs) else none
  | .name x =>
    match cs.lookup x with
    | some (_, []) => some (.ext x [] [])
    | some _ => none
    | none => if binderOK x then some (.bind x) else none
  | .wild => some .wild
  | _ => none

/-- The binders an arm's pattern makes, each with its kind. -/
def ArmPat.binds (T : String) (cs : Cases) : ArmPat → List (String × Kind)
  | .ext _ fl bs => (fl.zip bs).filterMap fun (f, o) => o.map fun x => (x, f.2.kind)
  | .wild => []
  | .bind x => [(x, .sealed_ T cs)]

/-- The kinds after binding `l`'s names, in order. -/
def bindKinds (κ : String → Option Kind) (l : List (String × Kind)) : String → Option Kind :=
  l.foldl (fun κ xk => upd κ xk.1 xk.2) κ

/-- `C{}.Unapply(_subj)` -/
def unapplyE (C : String) : Expr := .call (unapplyCallee C) [.ident subjName] false

/-- `v.Vj.Get()`, the `j`-th field (from `0`) of a pair `v`. -/
def pairGetE (v : String) (j : Nat) : Expr :=
  .call (.selector (.selector (.ident v) ("V" ++ toString (j + 1))) "Get") [] false

/-- `_tmp_x := ..` for each binder `x` of an extractor's fields, read from `v`: `v` itself for
    a case of one field, its pair's `Vj.Get()` for two. -/
def fieldReads (v : String) (one : Bool) : List (Option String) → Nat → List Stmt
  | [], _ => []
  | none :: bs, j => fieldReads v one bs (j + 1)
  | some x :: bs, j => defineS (binderTmp x) (if one then .ident v else pairGetE v j) :: fieldReads v one bs (j + 1)

/-- The temporaries' names a binder list reads into. -/
def bindTmps : List (Option String) → List String
  | [] => []
  | none :: bs => bindTmps bs
  | some x :: bs => binderTmp x :: bindTmps bs

/-- **An extractor's prefix**, as the transformer writes it, its temporaries from
    `_tmp_{i+1}` on: `_tmp_a := C{}.Unapply(_subj)`; for a case with fields then
    `_tmp_b := _tmp_a.IsDefined()`, `_tmp_c := _tmp_a.Value.Get()`, `_ = _tmp_c` and a read
    of each binder's field. -/
def armPre (i : Nat) (C : String) (fl : List (String × BKind)) (bs : List (Option String)) : List Stmt :=
  if fl.isEmpty then [defineS (tmpName i) (unapplyE C)]
  else [defineS (tmpName i) (unapplyE C),
    defineS (tmpName (i + 1)) (.call (.selector (.ident (tmpName i)) "IsDefined") [] false),
    defineS (tmpName (i + 2)) (.call (.selector (.selector (.ident (tmpName i)) "Value") "Get") [] false),
    .assign "=" [.ident "_"] [.ident (tmpName (i + 2))]] ++ fieldReads (tmpName (i + 2)) (fl.length == 1) bs 0

/-- An extractor's test: `_tmp_a` (`Unapply`'s `bool`) for a case of no field, else `_tmp_b`
    (`IsDefined`'s). -/
def armTest (i : Nat) (fl : List (String × BKind)) : Expr := .ident (tmpName (if fl.isEmpty then i else i + 1))

/-- The temporaries an extractor's prefix declares. -/
def armTmps (i : Nat) (fl : List (String × BKind)) (bs : List (Option String)) : List String :=
  if fl.isEmpty then [tmpName i] else [tmpName i, tmpName (i + 1), tmpName (i + 2)] ++ bindTmps bs

/-- The next arm's first temporary. -/
def armNext (i : Nat) (fl : List (String × BKind)) : Nat := if fl.isEmpty then i + 1 else i + 3

/-- The binders' declarations at an arm's body: `x := _tmp_x` for an extractor's, `x := _subj`
    for a catch-all's. -/
def ArmPat.decls : ArmPat → List Stmt
  | .ext _ _ bs => bs.filterMap fun o => o.map fun x => defineS x (.ident (binderTmp x))
  | .wild => []
  | .bind x => [defineS x (.ident subjName)]

/-- What an arm checks of the names around it: its temporaries, its case's type and `_subj`
    no local's, its binders distinct and not its case's type. -/
def ArmPat.namesOK (κ : String → Option Kind) (i : Nat) : ArmPat → Bool
  | .ext C fl bs => (armTmps i fl bs).all (fun t => κ t == none) && κ C == none && !isTmp C && κ subjName == none &&
      decide ((bs.filterMap id).Nodup) && !(bs.filterMap id).contains C
  | .wild => true
  | .bind _ => κ subjName == none

/-- Whether an arm's pattern is a catch-all. -/
def ArmPat.isCatch : ArmPat → Bool
  | .ext .. => false
  | _ => true

/-- The case an extractor names. -/
def ArmPat.case? : ArmPat → Option String
  | .ext C _ _ => some C
  | _ => none

/-- The text of the transformer's `panic` closing a `match` with no catch-all: unreachable
    from a lowered program (the arms cover every case, `armsOK`). -/
def panicMsg (T : String) (cs : Cases) : String :=
  if cs.any (·.2.1 == 0) then "unreachable"
  else "gala: a " ++ T ++ " matched none of its cases: it is a zero value, which a sealed type without a default case does not have"

/-- `panic(msg)` -/
def panicS (m : String) : Stmt := .expr (.call (.ident "panic") [.strLit m] false)

/-- The arms of a `match` on a sealed subject the lowering takes: the first an extractor;
    with no catch-all last, every case of `cs` has an arm. Only an arm with no guard counts
    (step 4c2), so the closing `panic` stays unreachable. -/
def armsOK (cs : Cases) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) : Bool :=
  match arms with
  | [] => false
  | a :: _ =>
    (match armPat cs a.1 with | some (.ext ..) => true | _ => false) &&
    match arms.getLast? with
    | some l =>
      (l.2.1.isNone && match armPat cs l.1 with | some ap => ap.isCatch | none => false) ||
        cs.all fun c => arms.any fun a => a.2.1.isNone && (armPat cs a.1).bind ArmPat.case? == some c.1
    | none => false

/-- `var x bool` -/
def varBoolS (x : String) : Stmt := .decl (.value false [.mk [x] (some (.ident "bool")) []])

/-- `x = e` -/
def setS (x : String) (e : Expr) : Stmt := .assign "=" [.ident x] [e]

/-- The temporary a guard reading the arm's binders is stored in: the arm's next. -/
def guardTmp (i : Nat) (fl : List (String × BKind)) : String := tmpName (armNext i fl)

/-- The next arm's first temporary, after a guarded extractor. -/
def guardNext (i : Nat) (fl : List (String × BKind)) (bs : List (Option String)) : Nat :=
  if (bs.filterMap id).isEmpty then armNext i fl else armNext i fl + 1

/-- **A guarded extractor's arm**, as the transformer writes it (step 4c2), after the prefix.
    With no binder: `if test && g { tail } else { X }`. With binders, the guard is evaluated
    in a block of its own binding them: `var t bool; if test { binders; t = g };
    if t { binders; tail } else { X }`. -/
def guardArm (i : Nat) (C : String) (fl : List (String × BKind)) (bs : List (Option String)) (lg : Expr)
    (tl X : List Stmt) : List Stmt :=
  if (bs.filterMap id).isEmpty then
    armPre i C fl bs ++ [.if_ none (.binary "&&" (armTest i fl) lg) tl (some (.block X))]
  else
    armPre i C fl bs ++ [varBoolS (guardTmp i fl),
      .if_ none (armTest i fl) ((ArmPat.ext C fl bs).decls ++ [setS (guardTmp i fl) lg]) none,
      .if_ none (.ident (guardTmp i fl)) ((ArmPat.ext C fl bs).decls ++ tl) (some (.block X))]

mutual
/-- The names an expression reads as identifiers, in any scope: a selected field or method
    name is no read (`p.r` reads `p`), as for the transformer's `readsName`. -/
def readsE : Expr → List String
  | .ident x => [x]
  | .paren x | .unary _ x | .star x | .selector x _ => readsE x
  | .binary _ x y => readsE x ++ readsE y
  | .call f as _ => readsE f ++ readsEs as
  | .composite _ es => readsEs es
  | .keyValue _ v => readsE v
  | .funcLit _ b => readsSs b
  | _ => []
def readsEs : List Expr → List String
  | [] => []
  | e :: es => readsE e ++ readsEs es
def readsSs : List Stmt → List String
  | [] => []
  | s :: ss => readsS s ++ readsSs ss
def readsS : Stmt → List String
  | .block ss => readsSs ss
  | .decl (.value _ [.mk _ _ vs]) => readsEs vs
  | .expr x => readsE x
  | .assign _ _ r => readsEs r
  | .ret es => readsEs es
  | .if_ _ c b (some e) => readsE c ++ readsSs b ++ readsS e
  | .if_ _ c b none => readsE c ++ readsSs b
  | .for_ _ _ _ b => readsSs b
  | _ => []
end

/-- What a guarded extractor's arm checks: with binders, its guard's temporary and `bool`
    no local's, and each binder read by the guard and by the tail. The transformer binds, in
    each block, only the binders the block refers to, and marks one it names without
    reading (`_ = x`); the lowering takes the arm where both blocks read every binder. -/
def guardOK (κ : String → Option Kind) (i : Nat) (fl : List (String × BKind)) (bs : List (Option String))
    (lg : Expr) (tl : List Stmt) : Bool :=
  let xs := bs.filterMap id
  let rg := readsE lg
  let rt := readsSs tl
  xs.isEmpty || (κ (guardTmp i fl) == none && κ "bool" == none && xs.all rg.contains && xs.all rt.contains)

/-- A guarded arm the lowering takes: an extractor, its guard lowered to a `bool`, `guardOK`. -/
def guardOf (κ : String → Option Kind) (i : Nat) (ap : ArmPat) (lg? : Option (Kind × Expr)) (tl : List Stmt) :
    Option (String × List (String × BKind) × List (Option String) × Expr) :=
  match ap, lg? with
  | .ext C fl bs, some (.bool, lg) => if guardOK κ i fl bs lg tl then some (C, fl, bs, lg) else none
  | _, _ => none

theorem guardOf_none (κ : String → Option Kind) (i : Nat) (ap : ArmPat) (tl : List Stmt) :
    guardOf κ i ap none tl = none := by cases ap <;> rfl

/-- The step factor a `match` of `m` arms needs (step 4c): each arm's prefix costs GoCore at
    most `12` steps (`Unapply` `7`, `IsDefined` `2`, `Value.Get` `1`, a pair's two `Vj.Get`),
    tried in order before the arm that matches, against galaspec's one step at the `match`. -/
def matchCost (m : Nat) : Nat := 12 * m + 1

/-- The GoCore depth a `match` of `m` arms needs beyond its arms' bodies' (its blocks, `if`s
    and each arm's prefix calls). -/
def matchK (m : Nat) : Nat := 16 * m + 100

/-! ### A `match` on an `int`, a `bool` or a `string` (step 4c2b) -/

/-- An arm's pattern on a subject of a base kind: a literal, `_` or a binder. -/
inductive LitPat
  | lit (l : Spec.Lit)
  | wild
  | bind (x : String)

/-- An arm's pattern on a subject of a base kind, when the lowering takes it. -/
def litPat : Spec.Pat → Option LitPat
  | .lit l => some (.lit l)
  | .wild => some .wild
  | .name x => if binderOK x then some (.bind x) else none
  | _ => none

/-- The binder an arm's pattern makes, of the subject's kind `kb`. -/
def LitPat.binds (kb : Kind) : LitPat → List (String × Kind)
  | .bind x => [(x, kb)]
  | _ => []

/-- A literal of kind `kb` the lowering takes: an `int` one in Go's `int` range. -/
def litOK (kb : Kind) (l : Spec.Lit) : Bool :=
  (lowerLit l).1 == kb && match l with
    | .int v => decide (Spec.minInt ≤ v ∧ v ≤ Spec.maxInt)
    | _ => true

/-- `_subj == lit`, the transformer's test of a literal pattern. -/
def litTest (l : Spec.Lit) : Expr := .binary "==" (.ident subjName) (lowerLit l).2

/-- `true`, as the transformer writes the test of a guarded `_`. -/
def trueE : Expr := (lowerLit (.bool true)).2

/-- **An arm's test** (a clause of the chain): a literal's `_subj == lit`, joined to its guard
    with `&&`; a guarded `_`'s `true && g`. A catch-all with no guard is no clause (`none`),
    and neither is a guarded binder (not lowered). -/
def litCond (kb : Kind) : LitPat → Option Spec.Expr → Option (Kind × Expr) → Option Expr
  | .lit l, none, _ => if litOK kb l then some (litTest l) else none
  | .lit l, some _, some (.bool, lg) => if litOK kb l then some (.binary "&&" (litTest l) lg) else none
  | .wild, some _, some (.bool, lg) => some (.binary "&&" trueE lg)
  | _, _, _ => none

/-- A catch-all's binding at its tail: `x := _subj` for a binder. -/
def LitPat.decls : LitPat → List Stmt
  | .bind x => [defineS x (.ident subjName)]
  | _ => []

/-- Whether an arm's pattern is a catch-all. -/
def LitPat.isCatch : LitPat → Bool
  | .lit _ => false
  | _ => true

/-- A chain of arms on a base subject, lowered, by its first arm's role, as the transformer's
    `chainMatchClauses` keeps its clauses apart from its default body: a clause's `if`, or the
    default's statements (a last catch-all). -/
inductive LitChain
  | clause (s : Stmt)
  | dflt (ss : List Stmt)

/-- The chain's statements: the clause's `if`, or the default's, inline. -/
def LitChain.stmts : LitChain → List Stmt
  | .clause s => [s]
  | .dflt ss => ss

/-- The chain hung as an earlier clause's `else`: a clause as `else if ..`, the default as
    `else { .. }`. -/
def LitChain.els : LitChain → Stmt
  | .clause s => s
  | .dflt ss => .block ss

/-- Whether the arms are unguarded `true` and `false` among others: a `match` on a `bool`
    that needs no catch-all (the transformer closes it with an unreachable `panic`). -/
def litCov (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) : Bool :=
  arms.any (fun a => a.2.1.isNone && match a.1 with | .lit (.bool true) => true | _ => false) &&
  arms.any (fun a => a.2.1.isNone && match a.1 with | .lit (.bool false) => true | _ => false)

/-- Whether some arm reads the subject (a literal's test, a binder's binding): else the
    transformer discards it, `_ = x`, Go rejecting an unused `_subj`. -/
def litUses (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) : Bool :=
  arms.any fun a => match a.1 with | .wild => false | _ => true

/-- The subject's binding: `_subj := x`, or `_ = x` when no arm reads it. -/
def bindSubj (u : Bool) (lx : Expr) : Stmt :=
  if u then defineS subjName lx else .assign "=" [.ident "_"] [lx]

/-- A literal run of an interpolation: a string literal part (a `${"lit"}` embedded
    string literal reads the same in Core, and is lowered as text too: the same output). -/
def strRun : Spec.Expr → Option String
  | .lit (.str s) => some s
  | _ => none

/-- The text of an interpolation's literal runs, joined (no embedded expression). -/
def runText : List IPart → String
  | [] => ""
  | .run s :: ps => s ++ runText ps
  | .arg _ :: ps => runText ps

/-- GoCore's `fmt.Sprintf(format, args)`, the lowering of an interpolation with embedded
    expressions (`buildSprintfCall`). -/
def sprintfE (ps : List IPart) (las : List Expr) : Expr :=
  .call (.selector (.ident "fmt") "Sprintf") (.strLit (fmtLit ps) :: las) false

mutual
/-- **The lowering of an expression with calls**: a call-free part is step 2a's (at most `K`
    deep in GoCore); an operator over a call, the same operator; `f(args)` of a function the
    lowering calls (`sg`), not shadowed by a local, with its arguments by position, one for
    each parameter and of its kind, Go's call `f(args)`. No named argument and no default:
    a call that leaves a parameter out or names one is not lowered. `if (c) a else b`, its
    arms of one kind `k`, is Go's `func() k { if c { T(a) } else { T(b) } }()`, each arm's
    tail `T` (`lowerT`) with no `return` in it (Go's would leave the function literal,
    GALA's the function), and `k`'s type name no local. A local of a struct kind is Go's
    identifier; a field read `x.F`, `x` of a struct of the table `sg.st` lowered to a local
    or a call (`selOK`), is Go's `l.F` for a `var` field and `l.F.Get()` for a `val` one. -/
def lowerC (K : Nat) (sg : Sigs) (κ : String → Option Kind) : Spec.Expr → Option (Kind × Expr)
  | .paren e => if hasCall e then (lowerC K sg κ e).map fun (k, l) => (k, .paren l) else lowerLeaf K κ (.paren e)
  | .unary op e =>
    if hasCall e then do
      let (k, l) ← lowerC K sg κ e
      let k' ← unaryKind op k
      pure (k', .unary op l)
    else lowerLeaf K κ (.unary op e)
  | .binary op l r =>
    if hasCall l || hasCall r then do
      let (kl, ll) ← lowerC K sg κ l
      let (kr, lr) ← lowerC K sg κ r
      let k ← binaryKind op kl kr
      if isShift op && (isLitE l || negLitE r) then none else pure (k, .binary op ll lr)
    else lowerLeaf K κ (.binary op l r)
  | .call (.name f) args =>
    if f = "_" ∨ (κ f).isSome then none else
    match sg f with
    | some (ks, k) => do
      let las ← lowerArgs K sg κ ks args
      pure (k, .call (.ident f) las false)
    | none =>
      match sg.st f with
      | some fs =>
        if isTmp f = false ∧ κ "std" = none ∧ 8 * fs.depth + 9 ≤ K then do
          let las ← lowerArgs K sg κ fs.kinds args
          pure (.struct_ f fs, .composite (some (.ident f)) (ctorElts fs (wrapArgs fs las)))
        else none
      | none => do
        let (T, cs) ← sg.ce f
        let (_, fl) ← cs.lookup f
        if isTmp f = false ∧ 2 ≤ sg.S ∧ 24 ≤ K then do
          let las ← lowerArgs K sg κ (fl.map (·.2.kind)) args
          pure (.sealed_ T cs, .call (applyCallee f) las false)
        else none
  | .ifExpr c a b => do
    let (k, st) ← ifOf (lowerC K sg κ c)
      (armOf a (fun _ => lowerT K sg none κ a) (fun _ => lowerC K sg κ a))
      (armOf b (fun _ => lowerT K sg none κ b) (fun _ => lowerC K sg κ b))
    if (κ (kindName k)).isSome || !k.base then none else pure (k, iife k st)
  | .lit l => lowerLeaf K κ (.lit l)
  | .name x =>
    match κ x with
    | some (.struct_ S fs) => if x = "_" then none else some (.struct_ S fs, .ident x)
    | some (.sealed_ T cs) => if x = "_" then none else some (.sealed_ T cs, .ident x)
    | _ => lowerLeaf K κ (.name x)
  | .select e F => do
    let (k, le) ← lowerC K sg κ e
    match k with
    | .struct_ S fs =>
      if sg.st S = some fs ∧ selOK le = true then
        (fs.find F).map fun (_, m, kf) =>
          (kf, if m then .selector le F else .call (.selector (.selector le F) "Get") [] false)
      else none
    | .sealed_ T cs =>
      if sg.se T = some cs ∧ selOK le = true then
        ((slotsOf cs).lookup F).map fun b => (b.kind, .call (.selector (.selector le F) "Get") [] false)
      else none
    | _ => none
  | .interp parts => do
    let (ps, las) ← lowerParts K sg κ parts
    if las.isEmpty then pure (.str, .strLit (runText ps))
    else if sg.fm = true ∧ κ "fmt" = none ∧ (fmtChars ps).length + 9 ≤ K then pure (.str, sprintfE ps las)
    else none
  | _ => none
/-- **An interpolation's parts** (step 5b), as `buildSprintfCall` writes them: a literal run
    is text of the format string, an embedded expression of a base kind `k` its argument. -/
def lowerParts (K : Nat) (sg : Sigs) (κ : String → Option Kind) : List Spec.Expr → Option (List IPart × List Expr)
  | [] => some ([], [])
  | e :: es =>
    match strRun e with
    | some s => (lowerParts K sg κ es).map fun (ps, las) => (.run s :: ps, las)
    | none => do
      let (k, l) ← lowerC K sg κ e
      if k.base then
        let (ps, las) ← lowerParts K sg κ es
        pure (.arg k :: ps, l :: las)
      else none
/-- A call's arguments, by position, each of its parameter's kind. -/
def lowerArgs (K : Nat) (sg : Sigs) (κ : String → Option Kind) : List Kind → List Spec.Expr → Option (List Expr)
  | [], [] => some []
  | k :: ks, a :: as =>
    if Spec.isNamed a then none else
    match lowerC K sg κ a with
    | some (k', l) => if k' = k then (lowerArgs K sg κ ks as).map (l :: ·) else none
    | none => none
  | _, _ => none
/-- **A compound tail** (`isCompound`): what Go runs for a function's last value, or an
    IIFE's arm, ending in `return`. `if (c) a else b` is `{ if c { T(a) } else { T(b) } }`; a
    block is its statements and then its last element's tail, with no block of its own; a
    `return e` is Go's, where returning is allowed (`r`, the result's kind, `none` in an
    IIFE), and `return x match {..}` is the tail `match` itself, as the transformer writes
    it (step 4c2c; `lowerC` never takes a `match`, so that branch is reached exactly for a
    `return`ed `match`). The tail's kind is the kind of the values it returns. -/
def lowerT (K : Nat) (sg : Sigs) (r : Option Kind) (κ : String → Option Kind) : Spec.Expr →
    Option (Kind × List Stmt)
  | .ifExpr c a b =>
    (ifOf (lowerC K sg κ c)
      (armOf a (fun _ => lowerT K sg r κ a) (fun _ => lowerC K sg κ a))
      (armOf b (fun _ => lowerT K sg r κ b) (fun _ => lowerC K sg κ b))).map fun (k, st) => (k, [.block [st]])
  | .ifStmt c (.block a) (some b) =>
    (ifOf (lowerC K sg κ c) (lowerTs K sg r κ a)
      (armOf b (fun _ => lowerT K sg r κ b) (fun _ => lowerC K sg κ b))).map fun (k, st) => (k, [.block [st]])
  | .block ss => lowerTs K sg r κ ss
  | .ret (some x) =>
    match lowerC K sg κ x with
    | some (k, le) => if some k = r then some (k, [.ret [le]]) else none
    | none =>
      match x with
      | .mtch _ _ =>
        match lowerT K sg r κ x with
        | some (k, ls) => if some k = r then some (k, ls) else none
        | none => none
      | _ => none
  | .mtch x arms =>
    match lowerC K sg κ x with
    | some (.sealed_ T cs, lx) =>
      if sg.se T = some cs ∧ armsOK cs arms = true ∧ matchCost arms.length ≤ sg.S ∧ matchK arms.length ≤ K then
        (lowerArms K sg r κ T cs 0 arms).map fun (k, ch) => (k, [.block [defineS subjName lx, .block ch]])
      else none
    | some (kb, lx) =>
      if kb.base = true ∧ κ subjName = none ∧ matchK arms.length ≤ K then
        (lowerLits K sg r κ kb (litCov arms) arms).map fun (k, ch) => (k, [.block (bindSubj (litUses arms) lx :: ch.stmts)])
      else none
    | _ => none
  | _ => none
/-- **A `match`'s arms on a subject of a base kind `kb`** (step 4c2b): each arm but a last
    catch-all is a clause `if test { tail } else ..` (`litCond`, a `LitChain.clause`), the
    next clause hung as `else if`; a last unguarded `_` or binder is the default
    (`LitChain.dflt`), its binder bound to `_subj`, hung as `else { .. }`; with `cov` (a
    `bool`'s arms cover it), a last clause's `else` is the transformer's
    `panic("unreachable")`. -/
def lowerLits (K : Nat) (sg : Sigs) (r : Option Kind) (κ : String → Option Kind) (kb : Kind) (cov : Bool) :
    List (Spec.Pat × Option Spec.Expr × Spec.Expr) → Option (Kind × LitChain)
  | [] => none
  | (p, g, b) :: rest =>
    match litPat p with
    | none => none
    | some lp =>
      match armOf b (fun _ => lowerT K sg r (bindKinds κ (lp.binds kb)) b)
          (fun _ => lowerC K sg (bindKinds κ (lp.binds kb)) b) with
      | none => none
      | some (k, tl) =>
        match litCond kb lp g (lowerG K sg κ g) with
        | some c =>
          match rest with
          | [] => if cov then some (k, .clause (.if_ none c tl (some (.block [panicS "unreachable"])))) else none
          | _ :: _ =>
            match lowerLits K sg r κ kb cov rest with
            | some (k', ch) => if k' = k then some (k, .clause (.if_ none c tl (some ch.els))) else none
            | none => none
        | none => if g.isNone ∧ rest.isEmpty ∧ lp.isCatch then some (k, .dflt (lp.decls ++ tl)) else none
/-- **A `match`'s arms** on a subject of sealed type `T` (cases `cs`), their temporaries from
    `_tmp_{i+1}` on: an extractor's prefix and `if test { binders; tail } else { next arms }`;
    a catch-all its binder and tail; after the last extractor, `panic` (`armsOK`: no case
    lacks an arm). Each arm's tail is of one kind. -/
def lowerArms (K : Nat) (sg : Sigs) (r : Option Kind) (κ : String → Option Kind) (T : String) (cs : Cases)
    (i : Nat) : List (Spec.Pat × Option Spec.Expr × Spec.Expr) → Option (Kind × List Stmt)
  | [] => none
  | (p, g, b) :: rest =>
    match armPat cs p with
    | some ap =>
      if ap.namesOK κ i then
        match armOf b (fun _ => lowerT K sg r (bindKinds κ (ap.binds T cs)) b)
            (fun _ => lowerC K sg (bindKinds κ (ap.binds T cs)) b) with
        | some (k, tl) =>
          match g with
          | some _ =>
            match rest with
            | [] => (guardOf κ i ap (lowerG K sg (bindKinds κ (ap.binds T cs)) g) tl).map fun (C, fl, bs, lg) =>
                (k, guardArm i C fl bs lg tl [panicS (panicMsg T cs)])
            | _ :: _ =>
              match guardOf κ i ap (lowerG K sg (bindKinds κ (ap.binds T cs)) g) tl with
              | some (C, fl, bs, lg) =>
                match lowerArms K sg r κ T cs (guardNext i fl bs) rest with
                | some (k', ch) => if k' = k then some (k, guardArm i C fl bs lg tl ch) else none
                | none => none
              | none => none
          | none =>
          match ap with
          | .ext C fl bs =>
            match rest with
            | [] => some (k, armPre i C fl bs ++
                [.if_ none (armTest i fl) (ap.decls ++ tl) (some (.block [panicS (panicMsg T cs)]))])
            | _ :: _ =>
              match lowerArms K sg r κ T cs (armNext i fl) rest with
              | some (k', ch) =>
                if k' = k then some (k, armPre i C fl bs ++ [.if_ none (armTest i fl) (ap.decls ++ tl) (some (.block ch))])
                else none
              | none => none
          | _ => if rest.isEmpty then some (k, ap.decls ++ tl) else none
        | none => none
      else none
    | none => none
/-- An arm's guard, lowered as a value: `lowerC` under the `Option`, a member of the block so that
    `lowerArms`'s equation lemmas generate. -/
def lowerG (K : Nat) (sg : Sigs) (κ : String → Option Kind) : Option Spec.Expr → Option (Kind × Expr)
  | some e => lowerC K sg κ e
  | none => none
/-- A block's elements as a tail: its statements, then its last element's tail. The last
    element is no block: its statements would join the enclosing Go block, where a name it
    declares again would be redeclared (Go keeps the block; that shape is not lowered). -/
def lowerTs (K : Nat) (sg : Sigs) (r : Option Kind) (κ : String → Option Kind) : List Spec.Expr →
    Option (Kind × List Stmt)
  | [] => none
  | [e] => if isBlock e then none else armOf e (fun _ => lowerT K sg r κ e) (fun _ => lowerC K sg κ e)
  | s :: s' :: ss => do
    let (κ₁, l) ← lowerS3 K sg r κ s
    let (k, ls) ← lowerTs K sg r κ₁ (s' :: ss)
    pure (k, l :: ls)
/-- **The lowering of a statement**, step 2b's shapes with calls in their expressions, and
    `return e` of the result's kind `ρ` (`none`: no `return`, as in an IIFE's arm). -/
def lowerS3 (K : Nat) (sg : Sigs) (ρ : Option Kind) (κ : String → Option Kind) : Spec.Expr →
    Option ((String → Option Kind) × Stmt)
  | .decl _ [x] false none [e] =>
    if x = "_" ∨ x = "true" ∨ x = "false" then none
    else (lowerC K sg κ e).map fun (k, le) => (upd κ x k, .decl (.value false [.mk [x] none [le]]))
  | .block ss => (lowerSs3 K sg ρ κ ss).map fun (_, l) => (κ, .block l)
  | .ifStmt c (.block a) els =>
    match lowerC K sg κ c, lowerSs3 K sg ρ κ a, lowerElse3 K sg ρ κ els with
    | some (.bool, lc), some (_, la), some le => some (κ, .if_ none lc la le)
    | _, _, _ => none
  | .ret (some e) =>
    match lowerC K sg κ e with
    | some (k, le) => if some k = ρ then some (κ, .ret [le]) else none
    | none => none
  | _ => none
def lowerElse3 (K : Nat) (sg : Sigs) (ρ : Option Kind) (κ : String → Option Kind) :
    Option Spec.Expr → Option (Option Stmt)
  | none => some none
  | some (.block ss) => (lowerSs3 K sg ρ κ ss).map fun (_, l) => some (.block l)
  | some (.ifStmt c a els) => (lowerS3 K sg ρ κ (.ifStmt c a els)).map fun (_, l) => some l
  | some _ => none
def lowerSs3 (K : Nat) (sg : Sigs) (ρ : Option Kind) (κ : String → Option Kind) : List Spec.Expr →
    Option ((String → Option Kind) × List Stmt)
  | [] => some (κ, [])
  | s :: ss => do
    let (κ₁, l) ← lowerS3 K sg ρ κ s
    let (κ₂, ls) ← lowerSs3 K sg ρ κ₁ ss
    pure (κ₂, l :: ls)
end

/-- **The tail of `e`** (Go's code for a function's last value or an IIFE's arm):
    `lowerT`'s for a compound one, else `return` of the expression. -/
def tailOf (K : Nat) (sg : Sigs) (r : Option Kind) (κ : String → Option Kind) (e : Spec.Expr) :
    Option (Kind × List Stmt) :=
  armOf e (fun _ => lowerT K sg r κ e) (fun _ => lowerC K sg κ e)

theorem lowerTs_one {K : Nat} {sg : Sigs} {r : Option Kind} {κ : String → Option Kind} {e : Spec.Expr}
    {p : Kind × List Stmt} (h : lowerTs K sg r κ [e] = some p) : tailOf K sg r κ e = some p := by
  simp only [lowerTs] at h
  split at h
  · cases h
  · exact h

/-- The parameters' kinds, as the body sees them. -/
def paramKinds (xks : List (String × Kind)) : String → Option Kind :=
  xks.foldl (fun κ xk => upd κ xk.1 xk.2) fun _ => none

/-- Parameter names Go accepts and that bind: distinct, none `_`, `true` or `false`. -/
def ParamsOK (names : List String) : Prop := names.Nodup ∧ ∀ x ∈ names, x ≠ "_" ∧ x ≠ "true" ∧ x ≠ "false"

instance (names : List String) : Decidable (ParamsOK names) := by unfold ParamsOK; infer_instance

mutual
/-- **No Go scope declares a name twice**: the statements of one Go block, `declared` the
    names already declared in it (a function's parameters, for its body). Each block, `if`
    body and function literal's body is a scope of its own. Go rejects a second declaration
    of a name in one scope, and GoCore does not check it, so the lowering checks it. -/
def scopeOK (declared : List String) : List Stmt → Bool
  | [] => true
  | .decl (.value _ [.mk [x] _ vs]) :: ss => !declared.contains x && exprsOK vs && scopeOK (x :: declared) ss
  | .block b :: ss => scopeOK [] b && scopeOK declared ss
  | .if_ none c b els :: ss => exprOK c && scopeOK [] b && elseOK els && scopeOK declared ss
  | .ret es :: ss => exprsOK es && scopeOK declared ss
  | .assign ":=" [.ident x] [e] :: ss => !declared.contains x && exprOK e && scopeOK (x :: declared) ss
  | .assign "=" _ es :: ss => exprsOK es && scopeOK declared ss
  | .branch "continue" :: ss => scopeOK declared ss
  | .for_ none none none b :: ss => scopeOK [] b && scopeOK declared ss
  | .expr e :: ss => exprOK e && scopeOK declared ss
  | _ :: _ => false
def elseOK : Option Stmt → Bool
  | none => true
  | some (.block b) => scopeOK [] b
  | some (.if_ none c b els) => exprOK c && scopeOK [] b && elseOK els
  | some _ => false
def exprOK : Expr → Bool
  | .paren x | .unary _ x => exprOK x
  | .binary _ x y => exprOK x && exprOK y
  | .call fn args _ => exprOK fn && exprsOK args
  | .funcLit _ body => scopeOK [] body
  | _ => true
def exprsOK : List Expr → Bool
  | [] => true
  | e :: es => exprOK e && exprsOK es
end

/-- **The lowering of a function's body**: parameters of distinct names (none `_`, `true` or
    `false`), each of a kind, and a result of one; the body is its tail (`tailOf`): `= e` is
    Go's `return e`, a block body its statements and then its last element's tail, an `if`
    `{ if c { .. } else { .. } }` with a tail in each arm; and no Go scope of it declares a
    name twice (`scopeOK`, the parameters declared in its top scope). -/
def lowerBody (K : Nat) (sg : Sigs) (F : Spec.Func) : Option (List Stmt) :=
  match sigOf sg.st sg.se F with
  | none => none
  | some (xks, ρ) =>
    if ParamsOK (xks.map (·.1)) then
      match tailOf K sg (some ρ) (paramKinds xks) F.body with
      | some (k, lb) => if k = ρ ∧ scopeOK (xks.map (·.1)) lb = true then some lb else none
      | none => none
    else none

/-! ## The self-tail-call loop (step 3c) -/

/-- **The transformer's gate** for a self-tail-call loop (`hasTailSelfCall`,
    internal/transpiler/transformer/tco.go): a leaf of the `if` tree, through nested `if`s
    used as values only (a parenthesized one, or a block, is a leaf), calls `f` with `n`
    arguments. -/
def tailSelf (f : String) (n : Nat) : Spec.Expr → Bool
  | .ifExpr _ a b => tailSelf f n a || tailSelf f n b
  | .call (.name g) args => g == f && args.length == n
  | _ => false

/-- The transformer loops a function `f` of `n` parameters, `n` not zero, whose body is an
    `if` used as a value with a self-tail-call leaf (`tryTransformSelfTailRecursion`). -/
def loopGate (f : String) (n : Nat) : Spec.Expr → Bool
  | e@(.ifExpr ..) => n != 0 && tailSelf f n e
  | _ => false

/-- A self-tail-call leaf: `f`'s arguments, `n` of them. -/
def selfArgs (f : String) (n : Nat) : Spec.Expr → Option (List Spec.Expr)
  | .call (.name g) args => if g = f ∧ args.length = n then some args else none
  | _ => none

mutual
/-- No `if` used as a value, whose lowering is a function literal: the transformer does not
    loop a tail call with a closure in an argument (`containsFuncLit`, tco.go). -/
def noIf : Spec.Expr → Bool
  | .ifExpr .. => false
  | .paren e | .unary _ e => noIf e
  | .binary _ l r => noIf l && noIf r
  | .call _ args => noIfs args
  | _ => true
def noIfs : List Spec.Expr → Bool
  | [] => true
  | a :: as => noIf a && noIfs as
end

/-- A leaf whose parentheses could hide a self-call or an `if` from the gate: not lowered. -/
def parenHides : Spec.Expr → Bool
  | .paren (.call ..) | .paren (.ifExpr ..) | .paren (.paren _) => true
  | _ => false



/-- `var y T = le`, `T` the Go type of kind `k`: a loop step's temporary, typed with its
    parameter's type (`seqVarDecl` in `buildTailCallStep`). -/
def tmpVarS (y : String) (k : Kind) (le : Expr) : Stmt :=
  .decl (.value false [.mk [y] (some (.ident (kindName k))) [le]])

/-- A loop step's temporary: `y := le` where its parameter's type is hidden (`hid`),
    `var y T = le` elsewhere. -/
def tmpS (hid : Bool) (y : String) (k : Kind) (le : Expr) : Stmt :=
  if hid then .assign ":=" [.ident y] [le] else tmpVarS y k le

/-- The temporaries `_tmp_{i+1}, ..` of the arguments `le_1, ..`, in order, each of its
    parameter's kind; `hid k` says whether `k`'s type is hidden. -/
def tmpDecls (hid : Kind → Bool) : Nat → List Kind → List Expr → List Stmt
  | i, k :: ks, le :: les => tmpS (hid k) (tmpName i) k le :: tmpDecls hid (i + 1) ks les
  | _, _, _ => []

/-- `_tmp_{i+1}, .., _tmp_{i+n}`. -/
def tmpIdents : Nat → Nat → List Expr
  | _, 0 => []
  | i, n + 1 => .ident (tmpName i) :: tmpIdents (i + 1) n

/-- **A parameter hides kind `k`'s type** in the body: a parameter is named as the type
    (`state state`). `buildTailCallStep` then cannot spell the type there, and keeps
    `_tmp := a` for that argument (an argument of a struct or sealed type is never the
    literal it would assign directly: `isLiteralExpr` and `isLiteralConstExpr` take no
    composite literal). A parameter named as a base type (`int int`) the transformer renames
    (`_gala_int`) and types the temporary; the lowering keeps the name and writes `:=`, a
    text difference (not a semantic one) of the lowering. -/
def hidK (xks : List (String × Kind)) (k : Kind) : Bool := (paramKinds xks (kindName k)).isSome

/-- **A loop step** (`buildTailCallStep`): each argument into a temporary, of its
    parameter's type unless a parameter hides the type (`hidK`), the parameters assigned
    from them at once, `continue`. -/
def stepOf (xks : List (String × Kind)) (las : List Expr) : List Stmt :=
  tmpDecls (hidK xks) 0 (xks.map (·.2)) las ++
    [.assign "=" ((xks.map (·.1)).map .ident) (tmpIdents 0 xks.length), .branch "continue"]

/-- **The lowering of a looped function's `if` tree** (`buildTailIfStmt`): an `if` is
    `if lc { L(a) } else { L(b) }`; a self-tail-call leaf with no `if` in its arguments is a
    loop step; any other leaf, call-free or not, is `return` of its value, of the result's
    kind `ρ`. A leaf the transformer would treat differently (a block or another compound,
    a step with a closure in an argument, a parenthesized call or `if`) is not lowered. -/
def lowerLoop (K : Nat) (sg : Sigs) (f : String) (xks : List (String × Kind)) (ρ : Kind)
    (κ : String → Option Kind) : Spec.Expr → Option (List Stmt)
  | .ifExpr c a b =>
    match lowerC K sg κ c, lowerLoop K sg f xks ρ κ a, lowerLoop K sg f xks ρ κ b with
    | some (.bool, lc), some ta, some tb => some [ifT lc ta tb]
    | _, _, _ => none
  | e =>
    match selfArgs f xks.length e with
    | some args =>
      if noIfs args then (lowerArgs K sg κ (xks.map (·.2)) args).map (stepOf xks) else none
    | none =>
      if isCompound e || parenHides e then none
      else match lowerC K sg κ e with
        | some (k, le) => if k = ρ then some [.ret [le]] else none
        | none => none

/-- **The typed temporaries' types resolve in the body**: no type a step spells
    (`var _tmp_i T = a_i`, `hidK` false) is named as a temporary, which an earlier
    temporary of the step would hide. -/
def typesSeen (xks : List (String × Kind)) : Bool :=
  xks.all fun xk => hidK xks xk.2 || !isTmp (kindName xk.2)

/-- **The lowering of a function**: `for { L(tree) }` where the transformer loops it
    (`loopGate`), with parameters of distinct names, none `_`, `true`, `false` or a
    temporary's, no parameter named `f`, no typed temporary's type named as a temporary
    (`typesSeen`), `f` a function the lowering calls with this signature, and no Go scope
    declaring a name twice; where the gate holds and these do not, nothing (never the
    recursive lowering the transformer did not emit). Elsewhere, `lowerBody`. -/
def lowerFun (K : Nat) (sg : Sigs) (f : String) (F : Spec.Func) : Option (List Stmt) :=
  match sigOf sg.st sg.se F with
  | none => none
  | some (xks, ρ) =>
    if loopGate f xks.length F.body then
      if ParamsOK (xks.map (·.1)) ∧ xks.all (fun xk => !isTmp xk.1) = true ∧ paramKinds xks f = none ∧
          sg f = some (xks.map (·.2), ρ) ∧ typesSeen xks = true then
        match lowerLoop K sg f xks ρ (paramKinds xks) F.body with
        | some ls => if scopeOK (xks.map (·.1)) [.for_ none none none ls] then some [.for_ none none none ls] else none
        | none => none
      else none
    else lowerBody K sg F

/-! ## The relations, with calls -/

/-- **GoCore's state after code ran**: cells, their types and closures only added to, as many
    types as cells; the steps never more; every other part (output, deferred calls, maps, ...)
    as it was. -/
def GFrame (g g' : St) : Prop :=
  Pre g.cells g'.cells ∧ Pre g.closures g'.closures ∧ Pre g.types g'.types ∧
    g.cells.size + g'.types.size = g'.cells.size + g.types.size ∧ g'.steps ≤ g.steps ∧
    { g' with cells := g.cells, types := g.types, steps := g.steps, closures := g.closures } = g

/-- **GoCore's state after a loop's body ran** (step 3c): `GFrame`, but cells from `n` on may
    have been stored to (the loop's parameters, which `callBody` allocated from `n` on). A
    caller sees `GFrame` again (`call_frameP`). -/
def GFrameP (n : Nat) (g g' : St) : Prop :=
  g.cells.size ≤ g'.cells.size ∧ (∀ i, i < n → i < g.cells.size → g'.cells[i]? = g.cells[i]?) ∧
    Pre g.closures g'.closures ∧ Pre g.types g'.types ∧
    g.cells.size + g'.types.size = g'.cells.size + g.types.size ∧ g'.steps ≤ g.steps ∧
    { g' with cells := g.cells, types := g.types, steps := g.steps, closures := g.closures } = g

/-- **Steps**: GoCore spends no more than galaspec. -/
def Spent (sf : Nat) (s s' : Spec.St) (g g' : St) : Prop := g.steps + sf * s'.steps ≤ g'.steps + sf * s.steps

/-- **Steps, `j` fewer** (step 4a): GoCore spends at least `j` steps fewer than galaspec. An
    expression that ends normally, and a value returned, are charged with `j = 1`, a call's
    arguments with one per argument: galaspec ticks at every expression node, GoCore only at
    a call's body, so the step galaspec spends at an expression's own node pays for one
    GoCore call (a field's `std.NewImmutable`, an `Immutable.Get`). Statements and bodies
    that end normally keep `Spent` (`j = 0`). -/
def SpentN (sf : Nat) (j : Nat) (s s' : Spec.St) (g g' : St) : Prop :=
  g.steps + sf * s'.steps + j ≤ g'.steps + sf * s.steps

/-- **galaspec's state after an expression**: the heap only added to; locals, package-level
    variables and output as they were. -/
def SFrame (c c' : Spec.Core) : Prop := Pre c.heap c'.heap ∧ { c' with heap := c.heap } = c

/-- **The state relation with calls**: step 2b's (`Inv`), and: the code runs in package `P`
    with no type parameters; every local galaspec binds is one the lowering knows of, and so
    is every GoCore local but the transformer's temporaries (`isTmp`; so a name the lowering
    calls is no local); and no package-level variable of galaspec is named as a function the
    lowering calls. -/
structure Inv3 (cx : Ctx) (P : String) (sg : Sigs) (κ : String → Option Kind) (c : Spec.Core) (g : St)
    (env : Env) : Prop where
  inv : Inv cx κ c g env
  pkg : env.pkg = P
  tenv : env.tenv = []
  closed : ∀ x, κ x = none → Spec.lookup c.locals x = none ∧ (isTmp x = false → env.lookup x = none)
  globals : ∀ f, ((sg f).isSome ∨ (sg.st f).isSome ∨ (sg.ce f).isSome) → Spec.lookup c.globals f = none
  /-- As many types as cells: true of every state GoCore reaches (`allocAs` pushes both, a
      store pushes neither, a run starts with neither). -/
  sync : g.cells.size = g.types.size
  /-- Where the lowering knows of a struct, the code's file imports the standard library
      (the transformer's `std.NewImmutable`, `std.Immutable`). -/
  std : ∀ S fs, sg.st S = some fs → importOf cx env "std" = some stdPath
  /-- Where the lowered code may call `fmt` (step 5b), the code's file imports it. -/
  fmt : sg.fm = true → importOf cx env "fmt" = some "fmt"

theorem importOf_push (cx : Ctx) (env : Env) (x : String) : importOf cx env.push x = importOf cx env x := rfl

theorem importOf_bind (cx : Ctx) (env : Env) (y : String) (c : Nat) (x : String) :
    importOf cx (env.bind y c) x = importOf cx env x := by
  unfold Env.bind; split
  · rfl
  · split <;> rfl

/-- galaspec's panic and GoCore's agree, with equal outputs; GoCore's state framed. -/
def PanOK (s : Spec.St) (g : St) (pc : Spec.PanicClass) (m : String) (s' : Spec.St) :
    Except Stop α × St → Prop
  | r => ∃ pv g', r = (.error (.panic pv true), g') ∧ PanicRel pc m pv ∧ s'.out = s.out ∧ GFrame g g'

/-- A value `v` of kind `ρ` returned: GoCore returns a related one. -/
def RetOK (sf : Nat) (ρ : Option Kind) (s : Spec.St) (g : St) (v : Spec.Val) (s' : Spec.St) : Except Stop α × St → Prop
  | r => ∃ w g', r = (.error (.ret [w]), g') ∧ (∃ k, ρ = some k ∧ KV k v w) ∧ Pre s.heap s'.heap ∧
      s'.globals = s.globals ∧ s'.out = s.out ∧ GFrame g g' ∧ SpentN sf 1 s s' g g'

/-- **An expression's results agree**: a related value of kind `k` (not an untyped integer
    unless `u`), with both states framed and GoCore spending at least a step fewer; or the
    same panic.
    An expression never ends with a `return` (`False`: proved, not assumed). Nothing is
    claimed when galaspec runs out of fuel or stops `stuck` or `unsupported`. -/
def ERes3 (sf : Nat) (k : Kind) (u : Bool) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop Val × St → Prop
  | (.ok v, s'), r => ∃ w g', r = (.ok w, g') ∧ KV k v w ∧ (u = false → ¬ UInt w) ∧
      SFrame s.toCore s'.toCore ∧ GFrame g g' ∧ SpentN sf 1 s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

/-- Arguments of kinds `ks`: related values, one each. -/
def KRel : List Kind → List Spec.Val → List Val → Prop
  | [], [], [] => True
  | k :: ks, v :: vs, w :: ws => KV k v w ∧ KRel ks vs ws
  | _, _, _ => False

/-- A call's arguments' results agree, GoCore spending at least a step fewer per argument. -/
def ARes3 (sf : Nat) (ks : List Kind) (s : Spec.St) (g : St) :
    Except Spec.Stop (List Spec.Val) × Spec.St → Except Stop (List Val) × St → Prop
  | (.ok vs, s'), r => ∃ ws g', r = (.ok ws, g') ∧ KRel ks vs ws ∧ SFrame s.toCore s'.toCore ∧
      GFrame g g' ∧ SpentN sf ks.length s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

/-- **A statement list's results agree**: ending normally, related states with the kinds
    `κ'` the list declared (galaspec's locals only extended); a panic, the same panic; a
    `return` of a value of the result's kind `ρ`, the same `return`. -/
def ResL3 (cx : Ctx) (P : String) (sg : Sigs) (ρ : Option Kind) (κ' : String → Option Kind) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop Env × St → Prop
  | (.ok _, s'), r => ∃ env' g', r = (.ok env', g') ∧ Inv3 cx P sg κ' s'.toCore g' env' ∧
      Pre s.heap s'.heap ∧ s'.globals = s.globals ∧ (∃ pre, s'.locals = pre ++ s.locals) ∧
      GFrame g g' ∧ Spent sg.S s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret v), s'), r => RetOK sg.S ρ s g v s' r
  | _, _ => True

/-- The same for a block or an `if`, which leaves galaspec's locals as they were. -/
def ResU3 (sf : Nat) (ρ : Option Kind) (Q : α → Prop) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop α × St → Prop
  | (.ok _, s'), r => ∃ a g', r = (.ok a, g') ∧ Q a ∧ SFrame s.toCore s'.toCore ∧ GFrame g g' ∧ Spent sf s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret v), s'), r => RetOK sf ρ s g v s' r
  | _, _ => True

/-- **A function body's results agree**: the value galaspec's body gives or returns, of
    the result's kind, is the value GoCore's `return`s; or the same panic. -/
def ResB (sf : Nat) (ρ : Kind) (s : Spec.St) (g : St) : Except Spec.Stop Spec.Val × Spec.St → Except Stop Env × St → Prop
  | (.ok v, s'), r => RetOK sf (some ρ) s g v s' r
  | (.error (.ret v), s'), r => RetOK sf (some ρ) s g v s' r
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | _, _ => True

/-- `RetOK` of a function body's value, cells from `n` on (its parameters) stored to. -/
def RetOKP (sf : Nat) (n : Nat) (ρ : Kind) (s : Spec.St) (g : St) (v : Spec.Val) (s' : Spec.St) : Except Stop α × St → Prop
  | r => ∃ w g', r = (.error (.ret [w]), g') ∧ KV ρ v w ∧ Pre s.heap s'.heap ∧
      s'.globals = s.globals ∧ s'.out = s.out ∧ GFrameP n g g' ∧ SpentN sf 1 s s' g g'

/-- `PanOK`, cells from `n` on stored to. -/
def PanOKP (n : Nat) (s : Spec.St) (g : St) (pc : Spec.PanicClass) (m : String) (s' : Spec.St) :
    Except Stop α × St → Prop
  | r => ∃ pv g', r = (.error (.panic pv true), g') ∧ PanicRel pc m pv ∧ s'.out = s.out ∧ GFrameP n g g'

/-- **A function body's results agree** (`ResB`), its parameters' cells, from `n` on, stored
    to: a loop's body (step 3c). -/
def ResBP (sf : Nat) (n : Nat) (ρ : Kind) (s : Spec.St) (g : St) : Except Spec.Stop Spec.Val × Spec.St → Except Stop α × St → Prop
  | (.ok v, s'), r => RetOKP sf n ρ s g v s' r
  | (.error (.ret v), s'), r => RetOKP sf n ρ s g v s' r
  | (.error (.panic pc m), s'), r => PanOKP n s g pc m s' r
  | _, _ => True

/-- The parameters' cells are from `n` on, of the parameters' types. -/
def PCells (n : Nat) (κ : String → Option Kind) (env : Env) (g : St) : Prop :=
  (∀ x k, κ x = some k → ∃ cell, env.lookup x = some cell ∧ n ≤ cell ∧ g.types[cell]? = some (kindTy k)) ∧
    ∀ x y k k' c, κ x = some k → κ y = some k' → env.lookup x = some c → env.lookup y = some c → x = y

/-- The parameters' cells: from `n` on, of their kinds' types, a cell each. -/
def ParamCells (n : Nat) (xks : List (String × Kind)) (env : Env) (g : St) : Prop :=
  PCells n (paramKinds xks) env g

/-- **The functions the lowering calls are GoCore's**: package `P` of `cx` (not the
    standard library) declares no `true`, `false`, `int`, `bool` or `string`, and declares
    each function `f` with `sg f = some sig` as the lowering of galaspec's `f`, of signature
    `sig`, with the lowered signature and body (`lowerFun`: a loop where the transformer
    loops it); no such `f` is named as the transformer's temporaries. Each struct of the
    table `sg.st` is one `P` (package `main`) declares as the lowering writes it (`KindOK`),
    with the fields galaspec's program declares (`structTable`), no function of its name, and
    the context holds the standard library's `Immutable` (`StdOK`). -/
structure FunRel0 (K : Nat) (sg : Sigs) (ds : Spec.Decls) (cx : Ctx) (P : String) : Prop where
  notStd : P ≠ stdPath
  noTmp : ∀ f, (sg f).isSome → isTmp f = false
  pkg : ∃ p, cx.pkgs.get? P = some p ∧ (∀ x ∈ ["true", "false", "int", "bool", "string"], p.objs.get? x = none) ∧
    ∀ f sig, sg f = some sig → ∃ F xks ρ lb fi, ds.funcs.lookup f = some F ∧ sigOf sg.st sg.se F = some (xks, ρ) ∧
      sig = (xks.map (·.2), ρ) ∧ lowerFun K sg f F = some lb ∧
      p.objs.get? f = some (.func fi [] (lowerSigOf xks ρ) (some lb))
  structs : ∀ S fs, sg.st S = some fs → P = "main" ∧ KindOK cx (.struct_ S fs) ∧ structTable ds S = some fs ∧
    ds.funcs.lookup S = none ∧ ∃ p, StdOK cx p
  /-- Each sealed type of the table `sg.se` is one `main` declares as the transformer writes
      it (`KindOK`), with the cases galaspec's program declares (`sealedTable`). -/
  sealeds : ∀ T cs, sg.se T = some cs → P = "main" ∧ KindOK cx (.sealed_ T cs) ∧ sealedTable ds T = some cs ∧
    ∃ p, StdOK cx p
  /-- Each case of the table `sg.ce` is galaspec's case of that name, of a sealed type of the
      table, and one `main` declares as the transformer writes it (`CaseOK`). -/
  cases : ∀ C T cs, sg.ce C = some (T, cs) → sg.se T = some cs ∧ ∃ pm tag fl v, cx.pkgs.get? "main" = some pm ∧
    CaseOK cx pm T C cs tag fl ∧ ds.funcs.lookup C = none ∧ ds.structs.lookup C = none ∧
    ds.variant? C = some (T, v) ∧ v.name = C ∧ caseFieldsOf v.fields = some fl
  /-- Where the lowering knows of a struct, each file of `P` declaring a function imports
      the standard library. -/
  std : ∀ S fs, sg.st S = some fs → ∀ p f fi tps sig b, cx.pkgs.get? P = some p →
    p.objs.get? f = some (.func fi tps sig b) → importOf cx (calleeEnv P fi) "std" = some stdPath
  /-- Where the lowered code may call `fmt` (step 5b), no package is `fmt` (GoCore models
      it) and each file of `P` declaring a function imports it. -/
  fmt : sg.fm = true → cx.pkgs.get? "fmt" = none ∧ ∀ p f fi tps sig b, cx.pkgs.get? P = some p →
    p.objs.get? f = some (.func fi tps sig b) → importOf cx (calleeEnv P fi) "fmt" = some "fmt"

/-- **`FunRel0`, and each case's `Unapply`** (step 4c: a `match` arm calls it): for each case
    of each sealed type of the table, `main` declares its `Unapply` as the transformer writes
    it, and the standard library holds `Option` with `IsDefined` and `isSome`. -/
structure FunRel (K : Nat) (sg : Sigs) (ds : Spec.Decls) (cx : Ctx) (P : String) : Prop
    extends FunRel0 K sg ds cx P where
  unapply : ∀ T cs C tag fl, sg.se T = some cs → cs.lookup C = some (tag, fl) →
    ∃ pstd pm fi, StdOptOK cx pstd ∧ SealedOK cx pm fi T cs ∧ ((sealedTys cs).map (·.1)).Nodup ∧
      UnapplyOK cx pm T C cs tag fl

/-! ## galaspec's steps never grow -/

section Mono
open Spec (eval)

/-- A step that spends steps, never adds any. -/
def Mono (x : Spec.M α) : Prop := ∀ s, (x.run.run s).2.steps ≤ s.steps

theorem mono_pure (a : α) : Mono (pure a : Spec.M α) := fun _ => Nat.le_refl _
theorem mono_throw (e : Spec.Stop) : Mono (throw e : Spec.M α) := fun _ => Nat.le_refl _
theorem mono_liftM (x : Spec.H α) : Mono (liftM x : Spec.M α) := fun s => by rw [Spec.run_liftM]; exact Nat.le_refl _
theorem mono_tick : Mono Spec.tick := fun s => by
  rcases s with ⟨c, n⟩; cases n <;> simp [tick_run]
theorem mono_bind {x : Spec.M α} {f : α → Spec.M β} (hx : Mono x) (hf : ∀ a, Mono (f a)) :
    Mono (x >>= f) := fun s => by
  rw [Spec.run_bind_eq]
  rcases h : x.run.run s with ⟨r, t⟩
  have := hx s; rw [h] at this
  cases r with
  | error => exact this
  | ok a => exact Nat.le_trans (hf a t) this

/-- The shapes of step 2a's expressions. -/
def CFShape : Spec.Expr → Prop
  | .lit _ | .name _ => True
  | .paren e | .unary _ e => CFShape e
  | .binary _ l r => CFShape l ∧ CFShape r
  | _ => False

set_option hygiene false in
macro "mono_step" : tactic => `(tactic| (first
  | exact mono_pure _
  | exact mono_throw _
  | exact mono_liftM _
  | exact mono_tick
  | exact ihl
  | exact ihr
  | exact ih
  | (apply mono_bind <;> intros)
  | split))

/-- A step that, ending normally, spent at least one step. -/
def StrictOK (x : Spec.M α) : Prop := ∀ s a s', x.run.run s = (.ok a, s') → s'.steps + 1 ≤ s.steps

/-- galaspec's `tick`, then code that spends steps: never adds any, and spends one when it
    ends normally. -/
theorem tick_bind_ms {f : Unit → Spec.M α} (hf : ∀ a, Mono (f a)) :
    Mono (Spec.tick >>= f) ∧ StrictOK (Spec.tick >>= f) := by
  refine ⟨mono_bind mono_tick hf, fun s a s' h => ?_⟩
  rw [Spec.run_bind_eq] at h
  cases hs : s.steps with
  | zero => rw [tick_run, hs] at h; cases h
  | succ k =>
    rw [tick_succ _ k hs] at h
    have := hf () { s with steps := k }
    simp only at h
    rw [h] at this
    simp only at this; omega

theorem eval_ms (ds : Spec.Decls) : ∀ (e : Spec.Expr) (d : Nat), CFShape e →
    Mono (eval ds d e) ∧ StrictOK (eval ds d e)
  | _, 0, _ => by
    rw [eval.eq_def]; exact ⟨mono_throw _, fun _ _ _ h => by cases h⟩
  | .lit l, d + 1, _ => by
    rw [eval.eq_def]
    refine tick_bind_ms fun _ => ?_
    cases l <;> first | exact mono_liftM _ | exact mono_pure _
  | .name x, d + 1, _ => by
    rw [eval.eq_def]
    refine tick_bind_ms fun _ => ?_
    dsimp only
    refine mono_bind (mono_liftM _) fun _ => ?_
    split <;> (try split) <;> first | exact mono_liftM _ | exact mono_pure _
  | .paren x, d + 1, h => by
    have ih := (eval_ms ds x d h).1
    rw [eval.eq_def]; exact tick_bind_ms fun _ => ih
  | .unary op x, d + 1, h => by
    have ih := (eval_ms ds x d h).1
    rw [eval.eq_def]
    refine tick_bind_ms fun _ => ?_
    dsimp only
    split
    all_goals first
      | exact mono_liftM _
      | exact mono_bind ih fun _ => mono_liftM _
      | (exfalso; simp_all; done)
      | (rename_i hh; obtain ⟨rfl, rfl⟩ := hh; exact mono_bind ih fun _ => mono_liftM _)
  | .binary op l r, d + 1, h => by
    have ihl := (eval_ms ds l d h.1).1
    have ihr := (eval_ms ds r d h.2).1
    rw [eval.eq_def]
    refine tick_bind_ms fun _ => ?_
    dsimp only
    split
    case h_11 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      exact mono_bind ihl fun _ => mono_bind (mono_liftM _) fun b => by
        split
        · exact mono_bind ihr fun _ => mono_bind (mono_liftM _) fun _ => mono_pure _
        · exact mono_pure _
    case h_12 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      exact mono_bind ihl fun _ => mono_bind (mono_liftM _) fun b => by
        split
        · exact mono_pure _
        · exact mono_bind ihr fun _ => mono_bind (mono_liftM _) fun _ => mono_pure _
    case h_13 =>
      rename_i hh; simp only [Spec.Expr.binary.injEq] at hh; obtain ⟨rfl, rfl, rfl⟩ := hh
      exact mono_bind ihl fun _ => mono_bind ihr fun _ => mono_liftM _
    all_goals (exfalso; simp_all)

theorem eval_mono (ds : Spec.Decls) (e : Spec.Expr) (d : Nat) (h : CFShape e) : Mono (eval ds d e) :=
  (eval_ms ds e d h).1

/-- A call-free part that ends normally spent a step: the one at its own node. -/
theorem eval_strict (ds : Spec.Decls) (e : Spec.Expr) (d : Nat) (h : CFShape e) : StrictOK (eval ds d e) :=
  (eval_ms ds e d h).2

end Mono

/-! ## A call-free expression never returns -/

section NoRet
open Spec (H)

/-- A step-free computation that never ends with a `return`. -/
def NoRet (x : H α) : Prop := ∀ c v, (x.run.run c).1 ≠ .error (.ret v)

theorem noRet_pure (a : α) : NoRet (pure a : H α) := fun _ _ h => nomatch h
theorem noRet_bind {x : H α} {f : α → H β} (hx : NoRet x) (hf : ∀ a, NoRet (f a)) : NoRet (x >>= f) := by
  intro c v
  rw [Spec.run_bind_eq]
  rcases h : x.run.run c with ⟨r, t⟩
  cases r with
  | error e => intro he; cases he; exact hx c v (by rw [h])
  | ok a => exact hf a t v

theorem noRet_unop (op : String) (v : Spec.Val) : NoRet (Spec.unop op v) := by
  intro c w; unfold Spec.unop; split <;> exact fun h => nomatch h
theorem noRet_intLit (n : Int) : NoRet (Spec.intLit n) := by
  intro c w; unfold Spec.intLit; split <;> exact fun h => nomatch h
theorem noRet_binop (op : String) (a b : Spec.Val) : NoRet (Spec.binop op a b) := by
  intro c w; unfold Spec.binop
  split <;> (try split) <;> (try split) <;> exact fun h => nomatch h
theorem noRet_asBool (v : Spec.Val) : NoRet (Spec.asBool v) := by
  intro c w; unfold Spec.asBool; split <;> exact fun h => nomatch h
theorem noRet_deref (v : Spec.Val) : NoRet (Spec.deref v) := by
  intro c w; unfold Spec.deref; split
  · rw [Spec.run_get_bind]; split <;> exact fun h => nomatch h
  · exact fun h => nomatch h

theorem pureEval_noRet (ds : Spec.Decls) : ∀ e, NoRet (pureEval ds e)
  | .lit (.int n) => noRet_intLit n
  | .lit (.bool _) | .lit (.str _) => noRet_pure _
  | .paren x => pureEval_noRet ds x
  | .name x => by
    intro c w
    unfold pureEval Spec.getCore
    rw [Spec.run_get_bind]
    split
    · exact noRet_deref _ c w
    · exact fun h => nomatch h
  | .unary op x => by
    by_cases hneg : ∃ n, op = "-" ∧ x = .lit (.int n)
    · obtain ⟨n, rfl, rfl⟩ := hneg; exact noRet_intLit _
    · rw [pureEval_unary ds op x (fun n h => hneg ⟨n, h⟩)]
      exact noRet_bind (pureEval_noRet ds x) fun _ => noRet_unop _ _
  | .binary op l r => by
    by_cases hand : op = "&&"
    · subst hand
      simp only [pureEval]
      exact noRet_bind (pureEval_noRet ds l) fun _ => noRet_bind (noRet_asBool _) fun b => by
        split
        · exact noRet_bind (pureEval_noRet ds r) fun _ => noRet_bind (noRet_asBool _) fun _ => noRet_pure _
        · exact noRet_pure _
    by_cases hor : op = "||"
    · subst hor
      simp only [pureEval]
      exact noRet_bind (pureEval_noRet ds l) fun _ => noRet_bind (noRet_asBool _) fun b => by
        split
        · exact noRet_pure _
        · exact noRet_bind (pureEval_noRet ds r) fun _ => noRet_bind (noRet_asBool _) fun _ => noRet_pure _
    rw [pureEval_binary ds op l r hand hor]
    exact noRet_bind (pureEval_noRet ds l) fun _ => noRet_bind (pureEval_noRet ds r) fun _ => noRet_binop _ _ _
  | .call .. | .select .. | .tuple _ | .ifExpr .. | .mtch .. | .block _ | .ifStmt .. | .ret _
  | .assign .. | .incdec .. | .decl .. | .interp _ | .lambda .. | .named .. | .unsupported _ => by
    intro c w; unfold pureEval; exact fun h => nomatch h

end NoRet

/-! ## Frames -/

section Frames
open Gala.GoCore.Full

theorem gframe_refl (g : St) : GFrame g g :=
  ⟨pre_refl _, pre_refl _, pre_refl _, by omega, Nat.le_refl _, by cases g; rfl⟩

theorem gframe_refl' (g : St) (k : Nat) (hk : k ≤ g.steps) : GFrame g { g with steps := k } :=
  ⟨pre_refl _, pre_refl _, pre_refl _, by simp, hk, by cases g; rfl⟩

/-- A cell pushed with its type. -/
theorem gframe_push (g : St) (v : Val) (t : Ty) :
    GFrame g { g with cells := g.cells.push v, types := g.types.push t } :=
  ⟨pre_push _ _, pre_refl _, pre_push _ _, by simp; omega, Nat.le_refl _, by cases g; rfl⟩

theorem gframe_trans {g₁ g₂ g₃ : St} (h₁ : GFrame g₁ g₂) (h₂ : GFrame g₂ g₃) : GFrame g₁ g₃ := by
  refine ⟨pre_trans h₁.1 h₂.1, pre_trans h₁.2.1 h₂.2.1, pre_trans h₁.2.2.1 h₂.2.2.1,
    by have := h₁.2.2.2.1; have := h₂.2.2.2.1; omega, Nat.le_trans h₂.2.2.2.2.1 h₁.2.2.2.2.1, ?_⟩
  have e₁ := h₁.2.2.2.2.2; have e₂ := h₂.2.2.2.2.2
  cases g₁; cases g₂; cases g₃
  simp only [St.mk.injEq] at e₁ e₂ ⊢
  simp_all

theorem gframe_out {g g' : St} (h : GFrame g g') : g'.out = g.out := by
  have e := h.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e; exact e.2.2.2.1

theorem gframe_defers {g g' : St} (h : GFrame g g') : g'.defers = g.defers := by
  have e := h.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e; exact e.2.2.2.2.2.2.2.1

theorem spent_trans {s₁ s₂ s₃ : Spec.St} {g₁ g₂ g₃ : St} (h₁ : Spent sf s₁ s₂ g₁ g₂) (h₂ : Spent sf s₂ s₃ g₂ g₃) :
    Spent sf s₁ s₃ g₁ g₃ := by simp only [Spent] at *; omega

theorem spent_le {s s' : Spec.St} {g g' : St} (h : Spent sf s s' g g') (hle : sf * s.steps ≤ g.steps) :
    sf * s'.steps ≤ g'.steps := by simp only [Spent] at h; omega

theorem SpentN.weak {j : Nat} {s s' : Spec.St} {g g' : St} (h : SpentN sf j s s' g g') : Spent sf s s' g g' := by
  simp only [Spent, SpentN] at *; omega

theorem spentN_trans {j : Nat} {s₁ s₂ s₃ : Spec.St} {g₁ g₂ g₃ : St} (h₁ : Spent sf s₁ s₂ g₁ g₂)
    (h₂ : SpentN sf j s₂ s₃ g₂ g₃) : SpentN sf j s₁ s₃ g₁ g₃ := by simp only [Spent, SpentN] at *; omega

/-! The step factor's arithmetic: galaspec's steps scaled by `sf`. -/

theorem mul_eq_succ {a k : Nat} (hs : a = k + 1) : sf * a = sf * k + sf := by rw [hs, Nat.mul_succ]

set_option hygiene false in
/-- Closes a goal about steps: unfolds `Spent`/`SpentN`, distributes the step factor over
    the sums galaspec's steps are written as, and calls `omega` (the factor's products
    are atoms to it). Unhygienic: it reads galaspec's tick `hs : s.steps = k + 1` and the factor `sg.S` where
    there are. -/
macro "spent_omega" : tactic =>
  `(tactic| (
    (try have := mul_eq_succ (sf := sg.S) hs)
    (try have := sg.S_pos)
    (try simp only [Spent, SpentN, Nat.mul_succ, Nat.mul_add, Nat.mul_one, Nat.mul_zero] at *)
    omega))

theorem sframe_refl (c : Spec.Core) : SFrame c c := ⟨pre_refl _, by cases c; rfl⟩

theorem sframe_trans {c₁ c₂ c₃ : Spec.Core} (h₁ : SFrame c₁ c₂) (h₂ : SFrame c₂ c₃) : SFrame c₁ c₃ := by
  refine ⟨pre_trans h₁.1 h₂.1, ?_⟩
  have e₁ := h₁.2; have e₂ := h₂.2
  cases c₁; cases c₂; cases c₃
  simp only [Spec.Core.mk.injEq] at e₁ e₂ ⊢
  obtain ⟨a1, a2, a3, -⟩ := e₁
  obtain ⟨b1, b2, b3, -⟩ := e₂
  subst_vars
  simp

theorem sframe_parts {c c' : Spec.Core} (h : SFrame c c') :
    c'.locals = c.locals ∧ c'.globals = c.globals ∧ c'.out = c.out := by
  have e := h.2; cases c; cases c'; simp only [Spec.Core.mk.injEq] at e; exact ⟨e.1, e.2.1, e.2.2.1⟩

/-- Code that only added cells, on either side, keeps the state relation. -/
theorem inv3_frame {cx : Ctx} {P : String} {sg : Sigs} {κ : String → Option Kind} {c c' : Spec.Core}
    {g g' : St} {env : Env} (hi : Inv3 cx P sg κ c g env) (hs : SFrame c c') (hg : GFrame g g') :
    Inv3 cx P sg κ c' g' env := by
  obtain ⟨hl, hgl, ho⟩ := sframe_parts hs
  refine ⟨⟨locRel_mono hi.inv.loc hs.1 hl hg.1, ?_, hi.inv.pre⟩, hi.pkg, hi.tenv, ?_, ?_, ?_, hi.std, hi.fmt⟩
  · rw [ho, gframe_out hg]; exact hi.inv.out
  · intro x hx; rw [hl]; exact hi.closed x hx
  · intro f hf; rw [hgl]; exact hi.globals f hf
  · have := hg.2.2.2.1; have := hi.sync; omega

end Frames

/-! ## The call-free parts: step 2a -/

section Leaf
open Gala.GoCore.Full

theorem lowerE_shape (κ : String → Option Kind) : ∀ (e : Spec.Expr) (k : Kind) (le : Expr),
    lowerE κ e = some (k, le) → CFShape e
  | .lit _, _, _, _ | .name _, _, _, _ => trivial
  | .paren x, k, le, h => by
    simp only [lowerE, Option.map_eq_some_iff] at h
    obtain ⟨⟨k', l'⟩, h', -⟩ := h
    exact lowerE_shape κ x k' l' h'
  | .unary op x, k, le, h => by
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨⟨k', l'⟩, h', -⟩ := h
    exact lowerE_shape κ x k' l' h'
  | .binary op l r, k, le, h => by
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨⟨kl, ll⟩, hl, ⟨kr, lr⟩, hr, -⟩ := h
    exact ⟨lowerE_shape κ l kl ll hl, lowerE_shape κ r kr lr hr⟩

/-- **A call-free part**, step 2a's: as `expr_correct`, with both states framed, GoCore
    spending no step, and no `return`. -/
theorem leaf_sim (ds : Spec.Decls) (cx : Ctx) (P : String) (sg : Sigs) (K : Nat) (κ : String → Option Kind)
    (e : Spec.Expr) (k : Kind) (le : Expr) (hl : lowerLeaf K κ e = some (k, le)) (s : Spec.St) (g : St)
    (env : Env) (hi : Inv3 cx P sg κ s.toCore g env) (d N : Nat) (hN : K ≤ N) :
    ERes3 sg.S k (isLitE e) s g ((Spec.eval ds d e).run.run s) ((evalExpr cx N env le).run.run g) := by
  unfold lowerLeaf at hl
  split at hl
  · rename_i hK
    obtain ⟨hnc, hle⟩ := lowerX_some hl
    obtain ⟨hcore, hrel⟩ := expr_correct ds cx κ e k le hle hnc s g env hi.inv.loc hi.inv.pre d
    have hrel := hrel N (by omega)
    have hmono := eval_mono ds e d (lowerE_shape κ e k le hle) s
    have hpure := (eval_pure ds e d s (pure_of_lower κ s.toCore g.cells env hi.inv.loc e k le hle)).1
    rcases hr : (Spec.eval ds d e).run.run s with ⟨r, s'⟩
    rw [hr] at hrel hcore hmono hpure
    simp only at hcore hmono hpure
    cases r with
    | ok v =>
      obtain ⟨w, hg, hvw, hk, hu⟩ := hrel
      have hst := eval_strict ds e d (lowerE_shape κ e k le hle) s v s' hr
      exact ⟨w, g, hg, kv_of_vrel hvw hk, hu, by rw [hcore]; exact sframe_refl _, gframe_refl g,
        by unfold SpentN; have := Nat.mul_le_mul_left sg.S hst; rw [Nat.mul_succ] at this; have := sg.S_pos; omega⟩
    | error er =>
      cases er with
      | panic pc m =>
        obtain ⟨pv, hg, hpv⟩ := hrel
        exact ⟨pv, g, hg, hpv, congrArg Spec.Core.out hcore, gframe_refl g⟩
      | ret v =>
        rcases hpure with h | h
        · cases h
        · exact pureEval_noRet ds e s.toCore v h.symm
      | _ => trivial
  · cases hl

/-- A name, lowered: a local of a struct kind, or step 2a's leaf. -/
theorem lowerC_name {K : Nat} {sg : Sigs} {κ : String → Option Kind} {x : String} {k : Kind} {le : Expr}
    (h : lowerC K sg κ (.name x) = some (k, le)) :
    (κ x = some k ∧ x ≠ "_" ∧ k.base = false ∧ le = .ident x) ∨
      lowerLeaf K κ (.name x) = some (k, le) := by
  simp only [lowerC] at h
  split at h
  · rename_i S fs hκ
    split at h
    · cases h
    · rename_i hx; cases h; exact Or.inl ⟨hκ, hx, rfl, rfl⟩
  · rename_i T cs hκ
    split at h
    · cases h
    · rename_i hx; cases h; exact Or.inl ⟨hκ, hx, rfl, rfl⟩
  · exact Or.inr h

/-- An interpolation, lowered (step 5b): a `string`, its parts lowered; with no embedded
    expression the literal of its runs' text, else `fmt.Sprintf` of the format string and
    the parts' arguments, where the code may call `fmt` and no local is named `fmt`. -/
theorem lowerC_interp {K : Nat} {sg : Sigs} {κ : String → Option Kind} {parts : List Spec.Expr} {k : Kind}
    {le : Expr} (h : lowerC K sg κ (.interp parts) = some (k, le)) :
    k = .str ∧ ∃ ps las, lowerParts K sg κ parts = some (ps, las) ∧
      ((las = [] ∧ le = .strLit (runText ps)) ∨
        (las ≠ [] ∧ sg.fm = true ∧ κ "fmt" = none ∧ (fmtChars ps).length + 9 ≤ K ∧ le = sprintfE ps las)) := by
  simp only [lowerC, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
  obtain ⟨⟨ps, las⟩, hp, h⟩ := h
  simp only at h
  split at h
  · rename_i he; cases h; exact ⟨rfl, ps, las, hp, .inl ⟨List.isEmpty_iff.mp he, rfl⟩⟩
  · rename_i he
    split at h
    · rename_i hc; cases h
      exact ⟨rfl, ps, las, hp, .inr ⟨fun h' => by simp [h'] at he, hc.1, hc.2.1, hc.2.2, rfl⟩⟩
    · cases h

/-- A field read, lowered: the target's struct kind, from the table, the target lowered to a
    local, a call or a composite literal, and field `F` of the struct, read as a `var`
    (`l.F`) or a `val` (`l.F.Get()`). -/
theorem lowerC_select {K : Nat} {sg : Sigs} {κ : String → Option Kind} {x : Spec.Expr} {F : String}
    {k : Kind} {le : Expr} (h : lowerC K sg κ (.select x F) = some (k, le)) :
    (∃ S fs l i m, lowerC K sg κ x = some (.struct_ S fs, l) ∧ sg.st S = some fs ∧ selOK l = true ∧
      fs.find F = some (i, m, k) ∧
      le = (if m then .selector l F else .call (.selector (.selector l F) "Get") [] false)) ∨
    (∃ T cs l b, lowerC K sg κ x = some (.sealed_ T cs, l) ∧ sg.se T = some cs ∧ selOK l = true ∧
      (slotsOf cs).lookup F = some b ∧ k = b.kind ∧ le = .call (.selector (.selector l F) "Get") [] false) := by
  simp only [lowerC] at h
  cases hx : lowerC K sg κ x with
  | none => rw [hx] at h; cases h
  | some p =>
    obtain ⟨kx, l⟩ := p
    rw [hx] at h
    cases kx with
    | struct_ S fs =>
      simp only [bind, Option.bind] at h
      split at h
      · rename_i hc
        simp only [Option.map_eq_some_iff] at h
        obtain ⟨⟨i, m, kf⟩, hf, he⟩ := h
        simp only [Prod.mk.injEq] at he
        obtain ⟨rfl, rfl⟩ := he
        exact .inl ⟨S, fs, l, i, m, rfl, hc.1, hc.2, hf, rfl⟩
      · cases h
    | sealed_ T cs =>
      simp only [bind, Option.bind] at h
      split at h
      · rename_i hc
        simp only [Option.map_eq_some_iff] at h
        obtain ⟨b, hb, he⟩ := h
        simp only [Prod.mk.injEq] at he
        obtain ⟨rfl, rfl⟩ := he
        exact .inr ⟨T, cs, l, b, rfl, hc.1, hc.2, hb, rfl, rfl⟩
      · cases h
    | _ => simp at h

theorem kv_ne_poison {k : Kind} {v : Spec.Val} {w : Val} (h : KV k v w) : ∀ what, w ≠ .poison what := by
  intro what he; subst he
  cases k with
  | struct_ S fs => obtain ⟨vs, ws, -, h1, -⟩ := kv_struct h; cases h1
  | sealed_ T cs => obtain ⟨c, vs, ws, -, -, -, h1, -⟩ := kv_sealed h; cases h1
  | _ => cases h.1

/-- **A local of a struct kind**: galaspec's value and Go's, related; galaspec spends a
    step, GoCore none. -/
theorem sname_sim (ds : Spec.Decls) (cx : Ctx) (P : String) (sg : Sigs) (κ : String → Option Kind)
    (x : String) (k : Kind) (hκ : κ x = some k) (hx : x ≠ "_") (s : Spec.St) (g : St)
    (env : Env) (hi : Inv3 cx P sg κ s.toCore g env) (d N : Nat) :
    ERes3 sg.S k false s g ((Spec.eval ds d (.name x)).run.run s)
      ((evalExpr cx (N + 1) env (.ident x)).run.run g) := by
  obtain ⟨b, cell, v, w, hb, hv, hc, hw, hkv, hu, -⟩ := hi.inv.loc x _ hκ
  rcases d with _ | d
  · rw [Spec.eval.eq_def]; trivial
  rcases hs : s.steps with _ | k
  · rw [eval_fuel ds d _ s hs]; trivial
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  have hres : Spec.resolve ds s.locals s.globals x = .var b := by
    simp [Spec.resolve, Spec.lookupVar, hb]
  simp only [Spec.run_liftM, Spec.run_getCore]
  rw [show ({ s with steps := k } : Spec.St).toCore = s.toCore from rfl]
  simp only [hres, Spec.run_liftM, deref_bval b s.toCore v hv,
    evalExpr_local cx N env x cell w g hc hw (kv_ne_poison hkv) hx]
  exact ⟨w, g, rfl, hkv, fun _ => hu, sframe_refl _, gframe_refl g,
    by simp only [SpentN]; have := mul_eq_succ (sf := sg.S) hs; have := sg.S_pos; omega⟩

end Leaf

/-! ## The simulation -/

section Sim
open Gala.GoCore.Full

/-- galaspec's state after its `tick`: what the program sees is the same, a step fewer. -/
structure Ticked (s₁ s : Spec.St) : Prop where
  core : s₁.toCore = s.toCore
  le : s₁.steps ≤ s.steps

theorem ticked_of (s : Spec.St) (k : Nat) (hs : s.steps = k + 1) : Ticked { s with steps := k } s :=
  ⟨rfl, by simp [hs]⟩

theorem panOK_tick {s₁ s : Spec.St} (ht : Ticked s₁ s) {g : St} {pc m s'} {r : Except Stop α × St}
    (h : PanOK s₁ g pc m s' r) : PanOK s g pc m s' r := by
  obtain ⟨pv, g', hr, hp, ho, hg⟩ := h
  exact ⟨pv, g', hr, hp, by rw [ho, show s₁.out = s.out from congrArg Spec.Core.out ht.core], hg⟩

theorem retOK_tick {s₁ s : Spec.St} (ht : Ticked s₁ s) {ρ g v s'} {r : Except Stop α × St}
    (h : RetOK sf ρ s₁ g v s' r) : RetOK sf ρ s g v s' r := by
  obtain ⟨w, g', hr, hv, hh, hgl, ho, hg, hsp⟩ := h
  have hc := ht.core
  refine ⟨w, g', hr, hv, ?_, ?_, ?_, hg, ?_⟩
  · rw [show s.heap = s₁.heap from (congrArg Spec.Core.heap hc).symm]; exact hh
  · rw [hgl, show s₁.globals = s.globals from congrArg Spec.Core.globals hc]
  · rw [ho, show s₁.out = s.out from congrArg Spec.Core.out hc]
  · simp only [SpentN] at *; have := Nat.mul_le_mul_left sf ht.le; omega

theorem eRes3_tick {s₁ s : Spec.St} (ht : Ticked s₁ s) {k u g} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop Val × St} (h : ERes3 sf k u s₁ g sr r) : ERes3 sf k u s g sr r := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic pc m => exact panOK_tick ht h
    | ret => exact h
    | _ => trivial
  · obtain ⟨w, g', hr, hv, hu, hs, hg, hsp⟩ := h
    refine ⟨w, g', hr, hv, hu, ht.core ▸ hs, hg, ?_⟩
    simp only [SpentN] at *; have := Nat.mul_le_mul_left sf ht.le; omega

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- The expressions, at galaspec depth `d` and GoCore depth from `K * d` on. -/
def ExprSim (d : Nat) : Prop :=
  ∀ κ e k le, lowerC K sg κ e = some (k, le) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d ≤ N →
      ERes3 sg.S k (isLitE e) s g ((Spec.eval ds d e).run.run s) ((evalExpr cx N env le).run.run g)

/-- What `lowerC` takes apart, for a part with a call. -/
theorem lowerC_paren {κ : String → Option Kind} {x : Spec.Expr} {k : Kind} {le : Expr}
    (h : lowerC K sg κ (.paren x) = some (k, le)) (hc : hasCall x = true) :
    ∃ l, lowerC K sg κ x = some (k, l) ∧ le = .paren l := by
  simp only [lowerC, hc, ite_true, Option.map_eq_some_iff, Prod.mk.injEq] at h
  obtain ⟨⟨k', l⟩, h, rfl, rfl⟩ := h
  exact ⟨l, h, rfl⟩

theorem lowerC_unary {κ : String → Option Kind} {op : String} {x : Spec.Expr} {k : Kind} {le : Expr}
    (h : lowerC K sg κ (.unary op x) = some (k, le)) (hc : hasCall x = true) :
    ∃ kx l, lowerC K sg κ x = some (kx, l) ∧ unaryKind op kx = some k ∧ le = .unary op l := by
  simp only [lowerC, hc, ite_true, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
    Option.some.injEq, Prod.mk.injEq] at h
  obtain ⟨⟨kx, l⟩, hx, k', hk', rfl, rfl⟩ := h
  exact ⟨kx, l, hx, hk', rfl⟩

/-- A part with a call is never a literal, and its value never an untyped constant. -/
theorem isLitE_of_hasCall : ∀ (e : Spec.Expr), hasCall e = true → isLitE e = false
  | .paren x, h => isLitE_of_hasCall x h
  | .lit _, h => by simp [hasCall] at h
  | .name _, _ | .unary .., _ | .binary .., _ | .call .., _ | .select .., _ | .tuple _, _ | .ifExpr .., _
  | .mtch .., _ | .block _, _ | .ifStmt .., _ | .ret _, _ | .assign .., _ | .incdec .., _ | .decl .., _
  | .interp _, _ | .lambda .., _ | .named .., _ | .unsupported _, _ => rfl

theorem eval_paren_run (d k : Nat) (x : Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.paren x)).run.run s = (Spec.eval ds d x).run.run { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]

/-- galaspec's `unary` on an operand that is no literal. -/
theorem eval_unary_run (d k : Nat) (op : String) (x : Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1)
    (hx : isLitE x = false) :
    (Spec.eval ds (d + 1) (.unary op x)).run.run s =
      (do Spec.unop op (← Spec.eval ds d x)).run.run { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  split
  all_goals first
    | (rename_i heq; obtain ⟨-, rfl⟩ := heq; simp [isLitE] at hx; done)
    | (rename_i heq; obtain ⟨rfl, rfl⟩ := heq; rw [Spec.run_bind_eq]; done)
    | (rename_i heq; simp at heq; done)

theorem paren_sim (d : Nat) (ih : ExprSim ds cx P K sg d) (hK : 1 ≤ K) (κ : String → Option Kind)
    (x : Spec.Expr) (k : Kind) (le : Expr) (hl : lowerC K sg κ (.paren x) = some (k, le))
    (hc : hasCall x = true) (s : Spec.St) (g : St) (env : Env) (hi : Inv3 cx P sg κ s.toCore g env)
    (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.paren x)) s g ((Spec.eval ds (d + 1) (.paren x)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨l, hlx, rfl⟩ := lowerC_paren K sg hl hc
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  rw [eval_paren_run ds d k' x s hs, evalExpr_paren]
  exact eRes3_tick (ticked_of s k' hs)
    (ih κ x k l hlx { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) n (by rw [Nat.mul_succ] at hN; omega))

theorem unary_sim3 (d : Nat) (ih : ExprSim ds cx P K sg d) (hK : 3 ≤ K) (κ : String → Option Kind)
    (op : String) (x : Spec.Expr) (k : Kind) (le : Expr) (hl : lowerC K sg κ (.unary op x) = some (k, le))
    (hc : hasCall x = true) (s : Spec.St) (g : St) (env : Env) (hi : Inv3 cx P sg κ s.toCore g env)
    (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.unary op x)) s g ((Spec.eval ds (d + 1) (.unary op x)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨kx, l, hlx, hku, rfl⟩ := lowerC_unary K sg hl hc
  have hop : op ≠ "&" := by intro h; subst h; unfold unaryKind at hku; split at hku <;> simp_all
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 3 := ⟨N - 3, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  rw [eval_unary_run ds d k' op x s hs (isLitE_of_hasCall _ hc), evalExpr_unary _ _ _ _ _ hop]
  have h := ih κ x kx l hlx { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) (n + 2)
    (by rw [Nat.mul_succ] at hN; omega)
  rw [Spec.run_bind_eq, grun_bind]
  rcases hr : (Spec.eval ds d x).run.run { s with steps := k' } with ⟨r, s'⟩
  rw [hr] at h
  cases r with
  | error e =>
    cases e with
    | panic pc m =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h
      rw [hg]
      exact ⟨pv, g', rfl, hp, by rw [ho], hgf⟩
    | ret => exact h.elim
    | _ => trivial
  | ok v =>
    obtain ⟨w, g', hg, hKV_hvw, hnu, hsf, hgf, hsp⟩ := h
    obtain ⟨hvw, hkv⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvw
    rw [hg]
    simp only
    obtain ⟨v', w', hv', hw', hvw', hk', hnu'⟩ := unary_sim cx n op v w kx k g' s'.toCore hvw hkv hku
      (hnu (isLitE_of_hasCall _ hc))
    rw [Spec.run_liftM, hv', hw']
    simp only
    have hst : (Spec.unop op v).run.run s'.toCore = (.ok v', s'.toCore) := by
      have := readOnly_unop op v s'.toCore
      rw [← hv']; exact Prod.ext rfl this
    rw [hst]
    exact ⟨w', g', rfl, kv_of_vrel hvw' hk', fun _ => hnu', hsf, hgf,
      by spent_omega⟩

end Sim

section Sim2
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

theorem eval_binary_run (d k : Nat) (op : String) (l r : Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1)
    (h1 : op ≠ "&&") (h2 : op ≠ "||") :
    (Spec.eval ds (d + 1) (.binary op l r)).run.run s =
      (do let a ← Spec.eval ds d l; let b ← Spec.eval ds d r; Spec.binop op a b).run.run { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]

theorem eval_and_run (d k : Nat) (l r : Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.binary "&&" l r)).run.run s =
      (do if ← Spec.asBool (← Spec.eval ds d l) then pure (.bool (← Spec.asBool (← Spec.eval ds d r)))
          else pure (.bool false) : Spec.M Spec.Val).run.run { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]

theorem eval_or_run (d k : Nat) (l r : Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.binary "||" l r)).run.run s =
      (do if ← Spec.asBool (← Spec.eval ds d l) then pure (.bool true)
          else pure (.bool (← Spec.asBool (← Spec.eval ds d r))) : Spec.M Spec.Val).run.run { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]

end Sim2

section Sim3
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

theorem lowerC_binary {κ : String → Option Kind} {op : String} {l r : Spec.Expr} {k : Kind} {le : Expr}
    (h : lowerC K sg κ (.binary op l r) = some (k, le)) (hc : (hasCall l || hasCall r) = true) :
    ∃ kl ll kr lr, lowerC K sg κ l = some (kl, ll) ∧ lowerC K sg κ r = some (kr, lr) ∧
      binaryKind op kl kr = some k ∧ (isShift op = true → isLitE l = false) ∧ le = .binary op ll lr := by
  simp only [lowerC, hc, ite_true, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
  obtain ⟨⟨kl, ll⟩, hl, ⟨kr, lr⟩, hr, k', hk', h⟩ := h
  split at h
  · cases h
  · rename_i hs
    simp only [Option.pure_def, Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    refine ⟨kl, ll, kr, lr, hl, hr, hk', fun hsh => ?_, rfl⟩
    simp only [hsh, Bool.true_and, Bool.or_eq_true, not_or] at hs
    simpa using hs.1

/-- An operand with a call gives a value that is no untyped constant. -/
theorem nu_of_call {e : Spec.Expr} {u : Bool} (hu : u = isLitE e) {w : Val} (h : u = false → ¬ UInt w)
    (hc : hasCall e = true) : ¬ UInt w := h (hu ▸ isLitE_of_hasCall _ hc)

/-- **Binary operators over a call**, other than `&&` and `||`. -/
theorem binary_sim3 (d : Nat) (ih : ExprSim ds cx P K sg d) (hK : 4 ≤ K) (κ : String → Option Kind)
    (op : String) (l r : Spec.Expr) (k : Kind) (le : Expr) (hl : lowerC K sg κ (.binary op l r) = some (k, le))
    (hc : (hasCall l || hasCall r) = true) (hand : op ≠ "&&") (hor : op ≠ "||") (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.binary op l r)) s g ((Spec.eval ds (d + 1) (.binary op l r)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨kl, ll, kr, lr, hll, hlr, hb, hsh, rfl⟩ := lowerC_binary K sg hl hc
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 4 := ⟨N - 4, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  have ht := ticked_of s k' hs
  rw [eval_binary_run ds d k' op l r s hs hand hor, evalExpr_binary _ _ _ _ _ _ hand hor hi.inv.pre.1]
  have hL := ih κ l kl ll hll { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) (n + 3)
    (by rw [Nat.mul_succ] at hN; omega)
  rw [Spec.run_bind_eq, grun_bind]
  rcases hrl : (Spec.eval ds d l).run.run { s with steps := k' } with ⟨rl, sl⟩
  rw [hrl] at hL
  cases rl with
  | error e =>
    cases e with
    | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hL; rw [hg]; exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hL.elim
    | _ => trivial
  | ok vl =>
  obtain ⟨wl, gl, hg, hKV_hvl, hul, hsfl, hgfl, hspl⟩ := hL
  obtain ⟨hvl, hkl⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvl
  rw [hg]
  simp only
  have hR := ih κ r kr lr hlr sl gl env (inv3_frame hi hsfl hgfl)
    (spent_le hspl.weak (by show sg.S * k' ≤ g.steps; spent_omega)) (n + 3) (by rw [Nat.mul_succ] at hN; omega)
  rw [Spec.run_bind_eq, grun_bind]
  rcases hrr : (Spec.eval ds d r).run.run sl with ⟨rr, sr⟩
  rw [hrr] at hR
  cases rr with
  | error e =>
    cases e with
    | panic pc m =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hR; rw [hg]
      refine panOK_tick ht ⟨pv, g', rfl, hp, ?_, gframe_trans hgfl hgf⟩
      rw [ho, (sframe_parts hsfl).2.2]
    | ret => exact hR.elim
    | _ => trivial
  | ok vr =>
  obtain ⟨wr, gr, hg, hKV_hvr, hur, hsfr, hgfr, hspr⟩ := hR
  obtain ⟨hvr, hkr⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvr
  rw [hg]
  simp only
  have hnu : ¬ (UInt wl ∧ UInt wr) := by
    rintro ⟨h1, h2⟩
    simp only [Bool.or_eq_true] at hc
    rcases hc with hc | hc
    · exact nu_of_call rfl hul hc h1
    · exact nu_of_call rfl hur hc h2
  have hbs := binary_sim cx n op vl vr wl wr kl kr k gr sr.toCore hvl hvr hkl hkr hb hand hor hnu
    (fun hsh' => hul (hsh hsh'))
  rw [Spec.run_liftM]
  have hro := readOnly_binop op vl vr sr.toCore
  rcases hbr : (Spec.binop op vl vr).run.run sr.toCore with ⟨rb, cb⟩
  rw [hbr] at hbs hro
  simp only at hro
  subst hro
  cases rb with
  | error e =>
    cases e with
    | panic pc m =>
      obtain ⟨pv, hg, hp⟩ := hbs
      rw [hg]
      refine panOK_tick ht ⟨pv, gr, rfl, hp, ?_, gframe_trans hgfl hgfr⟩
      show sr.out = _
      rw [(sframe_parts hsfr).2.2, (sframe_parts hsfl).2.2]
    | ret v => exact (noRet_binop op vl vr sr.toCore v (by rw [hbr])).elim
    | _ => trivial
  | ok v =>
    obtain ⟨w, hg, hvw, hk, hnuw⟩ := hbs
    rw [hg]
    exact eRes3_tick ht ⟨w, gr, rfl, kv_of_vrel hvw hk, fun _ => hnuw, sframe_trans hsfl hsfr,
      gframe_trans hgfl hgfr, spentN_trans hspl.weak hspr⟩

end Sim3

section Sim4
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

theorem spec_asBool_run (b : Bool) (c : Spec.Core) : (Spec.asBool (.bool b)).run.run c = (.ok b, c) := rfl

/-- **`&&` and `||` over a call**: each operand evaluated as galaspec and Go short-circuit. -/
theorem andor_sim3 (d : Nat) (ih : ExprSim ds cx P K sg d) (hK : 4 ≤ K) (κ : String → Option Kind)
    (op : String) (hop : op = "&&" ∨ op = "||") (l r : Spec.Expr) (k : Kind) (le : Expr)
    (hl : lowerC K sg κ (.binary op l r) = some (k, le))
    (hc : (hasCall l || hasCall r) = true) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.binary op l r)) s g ((Spec.eval ds (d + 1) (.binary op l r)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨kl, ll, kr, lr, hll, hlr, hb, -, rfl⟩ := lowerC_binary K sg hl hc
  have hkb : kl = .bool ∧ kr = .bool ∧ k = .bool := by
    rcases hop with rfl | rfl <;> (unfold binaryKind at hb; split at hb <;> simp_all)
  obtain ⟨rfl, rfl, rfl⟩ := hkb
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 4 := ⟨N - 4, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  have ht := ticked_of s k' hs
  have hL := ih κ l .bool ll hll { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) (n + 3)
    (by rw [Nat.mul_succ] at hN; omega)
  rcases hop with rfl | rfl
  · rw [eval_and_run ds d k' l r s hs, evalExpr_and]
    rw [Spec.run_bind_eq, grun_bind]
    rcases hrl : (Spec.eval ds d l).run.run { s with steps := k' } with ⟨rl, sl⟩
    rw [hrl] at hL
    cases rl with
    | error e =>
      cases e with
      | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hL; rw [hg]; exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
      | ret => exact hL.elim
      | _ => trivial
    | ok vl =>
    obtain ⟨wl, gl, hg, hKV_hvl, hul, hsfl, hgfl, hspl⟩ := hL
    obtain ⟨hvl, hkl⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvl
    obtain ⟨b, t, rfl, rfl, htb⟩ := vrel_bool hvl hkl
    rw [hg]
    simp only
    rw [Spec.run_bind_eq, Spec.run_liftM, spec_asBool_run, grun_bind, gasBool]
    cases b with
    | false =>
      simp only [Bool.false_eq_true, ite_false, run_pureM]
      exact eRes3_tick ht ⟨_, gl, rfl, kv_of_vrel (vrel_of_bool false t htb) rfl, fun _ => by simp [UInt], hsfl, hgfl, hspl⟩
    | true =>
      simp only [ite_true]
      have hR := ih κ r .bool lr hlr sl gl env (inv3_frame hi hsfl hgfl)
        (spent_le hspl.weak (by show sg.S * k' ≤ g.steps; spent_omega)) (n + 3) (by rw [Nat.mul_succ] at hN; omega)
      rw [Spec.run_bind_eq, grun_bind]
      rcases hrr : (Spec.eval ds d r).run.run sl with ⟨rr, sr⟩
      rw [hrr] at hR
      cases rr with
      | error e =>
        cases e with
        | panic pc m =>
          obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hR; rw [hg]
          refine panOK_tick ht ⟨pv, g', rfl, hp, ?_, gframe_trans hgfl hgf⟩
          rw [ho, (sframe_parts hsfl).2.2]
        | ret => exact hR.elim
        | _ => trivial
      | ok vr =>
      obtain ⟨wr, gr, hg, hKV_hvr, -, hsfr, hgfr, hspr⟩ := hR
      obtain ⟨hvr, hkr⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvr
      obtain ⟨b', t', rfl, rfl, htb'⟩ := vrel_bool hvr hkr
      rw [hg]
      simp only
      rw [Spec.run_bind_eq, Spec.run_liftM, spec_asBool_run, grun_bind, gasBool]
      exact eRes3_tick ht ⟨_, gr, rfl, kv_of_vrel (vrel_of_bool b' _ (boolType_cases t t' true b' htb htb')) rfl,
        fun _ => by simp [UInt], sframe_trans hsfl hsfr, gframe_trans hgfl hgfr, spentN_trans hspl.weak hspr⟩
  · rw [eval_or_run ds d k' l r s hs, evalExpr_or]
    rw [Spec.run_bind_eq, grun_bind]
    rcases hrl : (Spec.eval ds d l).run.run { s with steps := k' } with ⟨rl, sl⟩
    rw [hrl] at hL
    cases rl with
    | error e =>
      cases e with
      | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hL; rw [hg]; exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
      | ret => exact hL.elim
      | _ => trivial
    | ok vl =>
    obtain ⟨wl, gl, hg, hKV_hvl, hul, hsfl, hgfl, hspl⟩ := hL
    obtain ⟨hvl, hkl⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvl
    obtain ⟨b, t, rfl, rfl, htb⟩ := vrel_bool hvl hkl
    rw [hg]
    simp only
    rw [Spec.run_bind_eq, Spec.run_liftM, spec_asBool_run, grun_bind, gasBool]
    cases b with
    | true =>
      simp only [ite_true, run_pureM]
      exact eRes3_tick ht ⟨_, gl, rfl, kv_of_vrel (vrel_of_bool true t htb) rfl, fun _ => by simp [UInt], hsfl, hgfl, hspl⟩
    | false =>
      simp only [Bool.false_eq_true, ite_false]
      have hR := ih κ r .bool lr hlr sl gl env (inv3_frame hi hsfl hgfl)
        (spent_le hspl.weak (by show sg.S * k' ≤ g.steps; spent_omega)) (n + 3) (by rw [Nat.mul_succ] at hN; omega)
      rw [Spec.run_bind_eq, grun_bind]
      rcases hrr : (Spec.eval ds d r).run.run sl with ⟨rr, sr⟩
      rw [hrr] at hR
      cases rr with
      | error e =>
        cases e with
        | panic pc m =>
          obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hR; rw [hg]
          refine panOK_tick ht ⟨pv, g', rfl, hp, ?_, gframe_trans hgfl hgf⟩
          rw [ho, (sframe_parts hsfl).2.2]
        | ret => exact hR.elim
        | _ => trivial
      | ok vr =>
      obtain ⟨wr, gr, hg, hKV_hvr, -, hsfr, hgfr, hspr⟩ := hR
      obtain ⟨hvr, hkr⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvr
      obtain ⟨b', t', rfl, rfl, htb'⟩ := vrel_bool hvr hkr
      rw [hg]
      simp only
      rw [Spec.run_bind_eq, Spec.run_liftM, spec_asBool_run, grun_bind, gasBool]
      exact eRes3_tick ht ⟨_, gr, rfl, kv_of_vrel (vrel_of_bool b' _ (boolType_cases t t' false b' htb htb')) rfl,
        fun _ => by simp [UInt], sframe_trans hsfl hsfr, gframe_trans hgfl hgfr, spentN_trans hspl.weak hspr⟩

end Sim4

section Args
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

theorem lowerArgs_facts (κ : String → Option Kind) : ∀ (ks : List Kind) (args : List Spec.Expr) (las : List Expr),
    lowerArgs K sg κ ks args = some las →
      (∀ a ∈ args, Spec.isNamed a = false) ∧ args.length = ks.length
  | [], [], _, _ => ⟨by simp, rfl⟩
  | k :: ks, a :: as, las, h => by
    simp only [lowerArgs] at h
    split at h
    · cases h
    · rename_i hn
      split at h
      · rename_i k' l hl
        split at h
        · simp only [Option.map_eq_some_iff] at h
          obtain ⟨ls, hls, -⟩ := h
          obtain ⟨h1, h2⟩ := lowerArgs_facts κ ks as ls hls
          refine ⟨fun b hb => ?_, by simp [h2]⟩
          simp only [List.mem_cons] at hb
          rcases hb with rfl | hb
          · simpa using hn
          · exact h1 b hb
        · cases h
      · cases h
  | [], _ :: _, _, h | _ :: _, [], _, h => by simp [lowerArgs] at h

theorem evalList_cons_run (d : Nat) (e : Spec.Expr) (es : List Spec.Expr) (s : Spec.St) :
    (Spec.evalList ds d (e :: es)).run.run s = match (Spec.eval ds d e).run.run s with
      | (.ok v, t) => match (Spec.evalList ds d es).run.run t with
        | (.ok vs, t') => (.ok (v :: vs), t')
        | (.error er, t') => (.error er, t')
      | (.error er, t) => (.error er, t) := by
  rw [Spec.evalList.eq_def]
  simp only [Spec.run_bind_eq]
  rcases (Spec.eval ds d e).run.run s with ⟨r, t⟩
  cases r with
  | error => rfl
  | ok v =>
    simp only
    rcases (Spec.evalList ds d es).run.run t with ⟨r', t'⟩
    cases r' <;> rfl

theorem evalList_nil_run (d : Nat) (s : Spec.St) : (Spec.evalList ds d []).run.run s = (.ok [], s) := by
  rw [Spec.evalList.eq_def]; rfl

/-- **A call's arguments**, left to right on both sides. -/
theorem mapM_sim (d : Nat) (ih : ExprSim ds cx P K sg d) (κ : String → Option Kind) :
    ∀ (ks : List Kind) (args : List Spec.Expr) (las : List Expr), lowerArgs K sg κ ks args = some las →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps →
    ∀ M, K * d ≤ M → ARes3 sg.S ks s g ((Spec.evalList ds d args).run.run s) ((las.mapM (evalExpr cx M env)).run.run g)
  | [], [], las, h, s, g, env, _, _, M, _ => by
    simp only [lowerArgs, Option.some.injEq] at h; subst h
    rw [evalList_nil_run]
    exact ⟨[], g, rfl, trivial, sframe_refl _, gframe_refl g, by simp [SpentN]⟩
  | k :: ks, a :: as, las, h, s, g, env, hi, hsg, M, hM => by
    simp only [lowerArgs] at h
    split at h
    · cases h
    split at h
    · rename_i k' l hl
      split at h
      · rename_i hk; subst hk
        simp only [Option.map_eq_some_iff] at h
        obtain ⟨ls, hls, rfl⟩ := h
        have hA := ih κ a k' l hl s g env hi hsg M hM
        rw [evalList_cons_run, List.mapM_cons, grun_bind]
        rcases hra : (Spec.eval ds d a).run.run s with ⟨ra, sa⟩
        rw [hra] at hA
        cases ra with
        | error e =>
          cases e with
          | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hA; rw [hg]; exact ⟨pv, g', rfl, hp, ho, hgf⟩
          | ret => exact hA.elim
          | _ => trivial
        | ok v =>
        obtain ⟨w, ga, hg, hKV_hvw, -, hsfa, hgfa, hspa⟩ := hA
        rw [hg]
        simp only
        have hR := mapM_sim d ih κ ks as ls hls sa ga env (inv3_frame hi hsfa hgfa) (spent_le hspa.weak hsg) M hM
        rw [grun_bind]
        rcases hrr : (Spec.evalList ds d as).run.run sa with ⟨rr, sr⟩
        rw [hrr] at hR
        cases rr with
        | error e =>
          cases e with
          | panic pc m =>
            obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hR; rw [hg]
            exact ⟨pv, g', rfl, hp, by rw [ho, (sframe_parts hsfa).2.2], gframe_trans hgfa hgf⟩
          | ret => exact hR.elim
          | _ => trivial
        | ok vs =>
        obtain ⟨ws, gr, hg, hkr, hsfr, hgfr, hspr⟩ := hR
        rw [hg]
        exact ⟨w :: ws, gr, rfl, ⟨hKV_hvw, hkr⟩, sframe_trans hsfa hsfr, gframe_trans hgfa hgfr,
          by simp only [SpentN, List.length_cons] at *; omega⟩
      · cases h
    · cases h
  | [], _ :: _, _, h, _, _, _, _, _, _, _ | _ :: _, [], _, h, _, _, _, _, _, _, _ => by simp [lowerArgs] at h

theorem krel_vrel : ∀ {ks : List Kind} {vs : List Spec.Val} {w : Val} {ws : List Val},
    KRel ks vs (w :: ws) → ∃ k v, KV k v w
  | _ :: _, _ :: _, _, _, h => ⟨_, _, h.1⟩
  | [], [], _, _, h | [], _ :: _, _, _, h | _ :: _, [], _, _, h => by simp [KRel] at h

/-- ... and GoCore's `evalArgs`, which passes a single call's results as they are: here a
    single argument is a value of a kind, whose results are itself. -/
theorem args_sim (d : Nat) (ih : ExprSim ds cx P K sg d) (κ : String → Option Kind) (ks : List Kind)
    (args : List Spec.Expr) (las : List Expr) (hl : lowerArgs K sg κ ks args = some las)
    (s : Spec.St) (g : St) (env : Env) (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps)
    (M : Nat) (hM : K * d ≤ M) :
    ARes3 sg.S ks s g ((Spec.evalList ds d args).run.run s) ((evalArgs cx (M + 1) env las).run.run g) := by
  have h := mapM_sim ds cx P K sg d ih κ ks args las hl s g env hi hsg M hM
  match las, h with
  | [a], h =>
    simp only [evalArgs]
    rw [List.mapM_cons, List.mapM_nil, grun_bind] at h
    rw [grun_bind]
    revert h
    rcases (evalExpr cx M env a).run.run g with ⟨r, g'⟩
    intro h
    cases r with
    | error e => simp only at h ⊢; exact h
    | ok w =>
      simp only [run_pureM, grun_bind] at h ⊢
      rcases sr : (Spec.evalList ds d args).run.run s with ⟨rs, s'⟩
      rw [sr] at h
      rcases rs with er | vs
      · cases er with
        | panic => obtain ⟨_, _, hg, _⟩ := h; cases hg
        | ret => exact h.elim
        | _ => trivial
      · obtain ⟨ws, g'', hg, hkr, rest⟩ := h
        cases hg
        obtain ⟨_, v, hv⟩ := krel_vrel hkr
        exact ⟨[w], g', by rw [kv_results hv], hkr, rest⟩
  | [], h => simpa [evalArgs] using h
  | a :: b :: rest, h => simpa [evalArgs] using h

end Args

/-! ## An interpolation (step 5b) -/

section Interp
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **An interpolation's parts' results agree**: the parts' values and GoCore's arguments
    related part by part (`IRel`), both states framed, GoCore spending no more; or the
    same panic. -/
def PRes (sf : Nat) (ps : List IPart) (s : Spec.St) (g : St) :
    Except Spec.Stop (List Spec.Val) × Spec.St → Except Stop (List Val) × St → Prop
  | (.ok vs, s'), r => ∃ ws g', r = (.ok ws, g') ∧ IRel ps vs ws ∧ SFrame s.toCore s'.toCore ∧
      GFrame g g' ∧ Spent sf s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

theorem kval_of_kv {k : Kind} {v : Spec.Val} {w : Val} (hb : k.base = true) (h : KV k v w) :
    VRel v w ∧ KVal v k := by
  obtain ⟨hv, hk⟩ := kv_vrel hb h
  refine ⟨hv, ?_⟩
  cases hv <;> simp only [valKind, Option.some.injEq] at hk <;> subst hk <;> trivial

theorem eval_strLit_run (d k : Nat) (x : String) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.lit (.str x))).run.run s = (.ok (.str x), { s with steps := k }) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  rfl

theorem strRun_some {e : Spec.Expr} {x : String} (h : strRun e = some x) : e = .lit (.str x) := by
  match e, h with
  | .lit (.str _), h => cases h; rfl

/-- **An interpolation's parts**, left to right on both sides: a literal run galaspec
    evaluates (a step) and GoCore holds in the format string; an embedded expression is a
    call's argument (`ExprSim`). -/
theorem parts_sim (d : Nat) (ih : ExprSim ds cx P K sg d) (κ : String → Option Kind) :
    ∀ (parts : List Spec.Expr) (ps : List IPart) (las : List Expr), lowerParts K sg κ parts = some (ps, las) →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps →
    ∀ M, K * d ≤ M → PRes sg.S ps s g ((Spec.evalList ds d parts).run.run s) ((las.mapM (evalExpr cx M env)).run.run g)
  | [], ps, las, h, s, g, env, _, _, M, _ => by
    simp only [lowerParts, Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    rw [evalList_nil_run]
    exact ⟨[], g, rfl, .nil, sframe_refl _, gframe_refl g, by simp [Spent]⟩
  | e :: es, ps, las, h, s, g, env, hi, hsg, M, hM => by
    simp only [lowerParts] at h
    split at h
    · rename_i x hx
      obtain rfl := strRun_some hx
      simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
      obtain ⟨⟨ps', las'⟩, hr, rfl, rfl⟩ := h
      have ihR := fun (s' : Spec.St) (hi' : Inv3 cx P sg κ s'.toCore g env) (hsg' : sg.S * s'.steps ≤ g.steps) =>
        parts_sim d ih κ es ps' las' hr s' g env hi' hsg' M hM
      rw [evalList_cons_run]
      cases d with
      | zero => rw [eval_zero]; trivial
      | succ d' =>
      cases hs : s.steps with
      | zero => rw [eval_fuel _ _ _ _ hs]; trivial
      | succ k =>
      rw [eval_strLit_run ds d' k x s hs]
      simp only
      have hR := ihR { s with steps := k } hi (by
        show sg.S * k ≤ g.steps
        rw [hs, Nat.mul_succ] at hsg; omega)
      rcases hrr : (Spec.evalList ds (d' + 1) es).run.run { s with steps := k } with ⟨rr, sr⟩
      rw [hrr] at hR
      cases rr with
      | error er =>
        cases er with
        | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hR; exact ⟨pv, g', hg, hp, ho, hgf⟩
        | ret => exact hR.elim
        | _ => trivial
      | ok vs =>
        obtain ⟨ws, g', hg, hir, hsf, hgf, hsp⟩ := hR
        refine ⟨ws, g', hg, .run x hir, hsf, hgf, ?_⟩
        simp only [Spent] at hsp ⊢
        rw [hs, Nat.mul_succ]
        omega
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
      obtain ⟨⟨k, l⟩, hl, h⟩ := h
      simp only at h
      split at h
      · rename_i hb
        simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq,
          Prod.mk.injEq] at h
        obtain ⟨⟨ps', las'⟩, hr, rfl, rfl⟩ := h
        have hA := ih κ e k l hl s g env hi hsg M hM
        rw [evalList_cons_run, List.mapM_cons, grun_bind]
        rcases hra : (Spec.eval ds d e).run.run s with ⟨ra, sa⟩
        rw [hra] at hA
        cases ra with
        | error er =>
          cases er with
          | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hA; rw [hg]; exact ⟨pv, g', rfl, hp, ho, hgf⟩
          | ret => exact hA.elim
          | _ => trivial
        | ok v =>
        obtain ⟨w, ga, hg, hkv, -, hsfa, hgfa, hspa⟩ := hA
        rw [hg]
        simp only
        have hR := parts_sim d ih κ es ps' las' hr sa ga env (inv3_frame hi hsfa hgfa) (spent_le hspa.weak hsg) M hM
        rw [grun_bind]
        rcases hrr : (Spec.evalList ds d es).run.run sa with ⟨rr, sr⟩
        rw [hrr] at hR
        cases rr with
        | error er =>
          cases er with
          | panic pc m =>
            obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hR; rw [hg]
            exact ⟨pv, g', rfl, hp, by rw [ho, (sframe_parts hsfa).2.2], gframe_trans hgfa hgf⟩
          | ret => exact hR.elim
          | _ => trivial
        | ok vs =>
        obtain ⟨ws, gr, hg, hir, hsfr, hgfr, hspr⟩ := hR
        rw [hg]
        obtain ⟨hv, hkv'⟩ := kval_of_kv hb hkv
        exact ⟨w :: ws, gr, rfl, .arg k hv hkv' hir, sframe_trans hsfa hsfr, gframe_trans hgfa hgfr,
          spent_trans hspa.weak hspr⟩
      · cases h

/-- galaspec's interpolation: one step, the parts left to right, then their text. -/
theorem eval_interp_run (d k : Nat) (parts : List Spec.Expr) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.interp parts)).run.run s =
      match (Spec.evalList ds d parts).run.run { s with steps := k } with
      | (.ok vs, t) => (do Spec.printable ds vs; pure (Spec.Val.str (← Spec.printed (Spec.Print.interp ds vs) ds)) :
          Spec.M Spec.Val).run.run t
      | (.error e, t) => (.error e, t) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  rcases (Spec.evalList ds d parts).run.run { s with steps := k } with ⟨r, t⟩
  cases r <;> rfl

/-- The values of related parts are base values. -/
theorem irel_mem : ∀ {ps : List IPart} {vs : List Spec.Val} {ws : List Val}, IRel ps vs ws → ∀ v ∈ vs,
    (∃ n, v = .int n) ∨ (∃ b, v = .bool b) ∨ ∃ x, v = .str x
  | _, _, _, .nil, _, h => by simp at h
  | _, _, _, .run x h, v, hv => by
    simp only [List.mem_cons] at hv
    rcases hv with rfl | hv
    · exact .inr (.inr ⟨x, rfl⟩)
    · exact irel_mem h v hv
  | _, _, _, .arg _ hw _ h, v, hv => by
    simp only [List.mem_cons] at hv
    rcases hv with rfl | hv
    · cases hw
      all_goals first | exact .inl ⟨_, rfl⟩ | exact .inr (.inl ⟨_, rfl⟩) | exact .inr (.inr ⟨_, rfl⟩)
    · exact irel_mem h v hv

/-- galaspec's interpolation of related parts: their text, no state change. -/
theorem interp_tail_run {ps : List IPart} {vs : List Spec.Val} {ws : List Val} (h : IRel ps vs ws) (t : Spec.St) :
    (do Spec.printable ds vs; pure (Spec.Val.str (← Spec.printed (Spec.Print.interp ds vs) ds)) :
      Spec.M Spec.Val).run.run t = (.ok (.str (interpText vs)), t) := by
  have hp : (Spec.printable ds vs).run.run t.toCore = (.ok (), t.toCore) := by
    unfold Spec.printable
    split
    · rename_i hc
      simp only [Bool.and_eq_true, List.any_eq_true] at hc
      obtain ⟨-, v, hv, hn⟩ := hc
      rcases irel_mem h v hv with ⟨_, rfl⟩ | ⟨_, rfl⟩ | ⟨_, rfl⟩ <;> simp at hn
    · rfl
  simp only [Spec.run_bind_eq, Spec.run_liftM, hp, interp_base ds h, Spec.printed]
  rfl

/-- With no argument, the parts are runs: their text is the runs'. -/
theorem irel_nil_text : ∀ {ps : List IPart} {vs : List Spec.Val}, IRel ps vs [] → interpText vs = runText ps
  | _, _, .nil => rfl
  | _, _, .run x h => by simp [interpText, String.join_cons, baseText, runText, ← irel_nil_text h]

theorem evalExpr_call (c : Ctx) (n : Nat) (env : Env) (fn : Expr) (args : List Expr) :
    evalExpr c (n + 1) env (.call fn args false) = (do Val.single (← evalCall c n env fn args false)) := by
  rw [evalExpr]

/-- GoCore's `fmt.Sprintf(args)` in an expression, `fmt` the file's import of the package
    `fmt` (which the program does not hold) and no local: the arguments, then `fmtCall`. -/
theorem evalExpr_sprintf_run (n : Nat) (env : Env) (ps : List IPart) (las : List Expr) (g : St)
    (hl : env.lookup "fmt" = none) (hi : importOf cx env "fmt" = some "fmt") (hp : cx.pkgs.get? "fmt" = none) :
    (evalExpr cx (n + 4) env (sprintfE ps las)).run.run g =
      match (evalArgs cx (n + 2) env (.strLit (fmtLit ps) :: las)).run.run g with
      | (.ok ws, g1) => (do Val.single (← fmtCall cx (n + 2) "Sprintf" ws)).run.run g1
      | (.error e, g1) => (.error e, g1) := by
  unfold sprintfE
  rw [show n + 4 = (n + 3) + 1 from rfl, evalExpr_call]
  rw [show n + 3 = (n + 2) + 1 from rfl, evalCall]
  simp only [grun_bind, typeOf_fmt cx (n + 1) env "Sprintf" g hl hi hp (by decide)]
  simp [hl, hi, fmtFuncs, spreadArgs, grun_bind]
  rcases (evalArgs cx (n + 2) env (.strLit (fmtLit ps) :: las)).run.run g with ⟨r, g1⟩
  cases r <;> rfl

/-- The format string and the arguments: the literal, then each argument. -/
theorem evalArgs_fmt (M : Nat) (env : Env) (f : String) (las : List Expr) (hne : las ≠ []) (g : St) :
    (evalArgs cx (M + 2) env (.strLit f :: las)).run.run g =
      match (las.mapM (evalExpr cx (M + 1) env)).run.run g with
      | (.ok ws, g1) => (.ok (.str (.untyped .string) f :: ws), g1)
      | (.error e, g1) => (.error e, g1) := by
  match las, hne with
  | a :: as, _ =>
    simp only [evalArgs, List.mapM_cons, grun_bind]
    rw [show (evalExpr cx (M + 1) env (.strLit f)).run.run g = (.ok (.str (.untyped .string) f), g) by
      rw [evalExpr]; rfl]
    simp only
    rcases (evalExpr cx (M + 1) env a).run.run g with ⟨r, g1⟩
    cases r with
    | error => rfl
    | ok w =>
      simp only
      rcases (as.mapM (evalExpr cx (M + 1) env)).run.run g1 with ⟨r2, g2⟩
      cases r2 <;> rfl

/-- **An interpolation** (step 5b), its parts one level down: galaspec's text is GoCore's,
    the literal of the runs' text with no embedded expression, `fmt.Sprintf` of the format
    string the lowering writes otherwise (`sprintf_correct`). -/
theorem interp_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (hK : 3 ≤ K) (ih : ExprSim ds cx P K sg d)
    (κ : String → Option Kind) (parts : List Spec.Expr) (k : Kind) (le : Expr)
    (hl : lowerC K sg κ (.interp parts) = some (k, le)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.interp parts)) s g ((Spec.eval ds (d + 1) (.interp parts)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨rfl, ps, las, hp, hc⟩ := lowerC_interp hl
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k0 =>
  rw [eval_interp_run ds d k0 parts s hs]
  have hsg' : sg.S * ({ s with steps := k0 } : Spec.St).steps ≤ g.steps := by
    show sg.S * k0 ≤ g.steps
    rw [hs, Nat.mul_succ] at hsg; omega
  rcases hc with ⟨rfl, rfl⟩ | ⟨hne, hfm, hκf, hlen, rfl⟩
  · -- no embedded expression: the runs' text, as a literal
    have hP := parts_sim ds cx P K sg d ih κ parts ps [] hp { s with steps := k0 } g env hi hsg' (K * d) (Nat.le_refl _)
    rcases hr : (Spec.evalList ds d parts).run.run { s with steps := k0 } with ⟨r, t⟩
    rw [hr] at hP
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
    have hgo : (evalExpr cx (n + 1) env (.strLit (runText ps))).run.run g =
        (.ok (.str (.untyped .string) (runText ps)), g) := by
      rw [evalExpr]; rfl
    rw [hgo]
    cases r with
    | error er =>
      cases er with
      | panic pc m => obtain ⟨pv, g', hg, -⟩ := hP; cases hg
      | ret => exact hP.elim
      | _ => trivial
    | ok vs =>
      obtain ⟨ws, g', hg, hir, hsf, -, hsp⟩ := hP
      simp only [List.mapM_nil, run_pureM, Prod.mk.injEq, Except.ok.injEq] at hg
      obtain ⟨rfl, rfl⟩ := hg
      simp only
      rw [interp_tail_run ds hir t, irel_nil_text hir]
      refine ⟨_, g, rfl, ⟨.strU _, rfl⟩, fun _ h => h, hsf, gframe_refl g, ?_⟩
      simp only [Spent, SpentN] at hsp ⊢
      rw [hs, Nat.mul_succ]
      have := sg.S_pos
      omega
  · -- `fmt.Sprintf(format, args)`
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 4 := ⟨N - 4, by rw [Nat.mul_succ] at hN; omega⟩
    have hP := parts_sim ds cx P K sg d ih κ parts ps las hp { s with steps := k0 } g env hi hsg' (n + 1)
      (by rw [Nat.mul_succ] at hN; omega)
    rw [evalExpr_sprintf_run cx n env ps las g ((hi.closed "fmt" hκf).2 (by decide)) (hi.fmt hfm) (hF.fmt hfm).1,
      evalArgs_fmt cx n env _ las hne g]
    rcases hr : (Spec.evalList ds d parts).run.run { s with steps := k0 } with ⟨r, t⟩
    rw [hr] at hP
    cases r with
    | error er =>
      cases er with
      | panic pc m =>
        obtain ⟨pv, g', hg, hpv, ho, hgf⟩ := hP
        rw [hg]
        exact ⟨pv, g', rfl, hpv, ho, hgf⟩
      | ret => exact hP.elim
      | _ => trivial
    | ok vs =>
      obtain ⟨ws, g1, hg, hir, hsf, hgf, hsp⟩ := hP
      rw [hg]
      simp only
      rw [interp_tail_run ds hir t]
      have hfc := fmtCall_sprintf cx g1 hir (n + 1) (by rw [Nat.mul_succ] at hN; omega) (.untyped .string)
      rw [grun_bind, hfc]
      refine ⟨_, g1, rfl, ⟨.str _, rfl⟩, fun _ h => h, hsf, hgf, ?_⟩
      simp only [Spent, SpentN] at hsp ⊢
      rw [hs, Nat.mul_succ]
      have := sg.S_pos
      omega

end Interp

/-! ## The callee's frame -/

section Frame
open Gala.GoCore.Full

/-- The locals galaspec and GoCore bind, related, and nothing else bound. -/
def FrameRel (κ : String → Option Kind) (c : Spec.Core) (cells : Array Val) (env : Env) : Prop :=
  LocRel κ c cells env ∧ ∀ x, κ x = none → Spec.lookup c.locals x = none ∧ env.lookup x = none

theorem bval_plain (h : Array Spec.Val) (v : Spec.Val) (hv : ∀ n, v ≠ .ref n) : bval h ⟨v, false⟩ = some v := by
  unfold bval; cases v <;> simp_all

/-- One parameter bound on both sides. -/
theorem frameRel_bind {κ : String → Option Kind} {c : Spec.Core} {cells : Array Val} {env : Env}
    (h : FrameRel κ c cells env) (y : String) (hy : y ≠ "_") (v : Spec.Val) (w : Val) (k : Kind)
    (hv : KV k v w) :
    FrameRel (upd κ y k) { c with locals := Spec.bind c.locals y ⟨v, false⟩ } (cells.push (defaultVal w))
      (env.bind y cells.size) := by
  have hb : Spec.bind c.locals y ⟨v, false⟩ = (y, ⟨v, false⟩) :: c.locals := by simp [Spec.bind, hy]
  obtain ⟨hvd, hnu, hnb, hns⟩ := kv_default hv
  refine ⟨fun x k' hk' => ?_, fun x hx => ?_⟩
  · unfold upd at hk'
    by_cases hxy : x = y
    · subst hxy
      simp only [ite_true, Option.some.injEq] at hk'
      subst hk'
      refine ⟨⟨v, false⟩, cells.size, v, defaultVal w, ?_, bval_plain _ v (kv_not_ref hv), ?_, ?_, hvd,
        hnu, hnb, hns⟩
      · show Spec.lookup (Spec.bind c.locals x ⟨v, false⟩) x = _
        rw [hb]; simp [Spec.lookup]
      · rw [Env.lookup_bind _ _ _ _ hy]; simp
      · simp
    · simp only [hxy, ite_false] at hk'
      obtain ⟨b', cell, v', w', hb', hv', hcell, hw', rest⟩ := h.1 x k' hk'
      refine ⟨b', cell, v', w', ?_, hv', ?_, pre_get (pre_push _ _) hw', rest⟩
      · show Spec.lookup (Spec.bind c.locals y ⟨v, false⟩) x = _
        rw [hb]; simp only [Spec.lookup, Ne.symm hxy, ite_false]; exact hb'
      · rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxy, ite_false]; exact hcell
  · unfold upd at hx
    by_cases hxy : x = y
    · simp [hxy] at hx
    · simp only [hxy, ite_false] at hx
      obtain ⟨h1, h2⟩ := h.2 x hx
      refine ⟨?_, ?_⟩
      · show Spec.lookup (Spec.bind c.locals y ⟨v, false⟩) x = _
        rw [hb]; simp only [Spec.lookup, Ne.symm hxy, ite_false]; exact h1
      · rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxy, ite_false]; exact h2

/-- **The parameters bound** on both sides, one by one: related, and nothing else bound. -/
theorem frameRel_params : ∀ (xks : List (String × Kind)) (ps : List Spec.Param) (vs : List Spec.Val)
    (ws : List Val) (κ : String → Option Kind) (c : Spec.Core) (env : Env) (g : St),
    ps.map (·.name) = xks.map (·.1) → KRel (xks.map (·.2)) vs ws → (∀ x ∈ xks.map (·.1), x ≠ "_") →
    FrameRel κ c g.cells env →
    FrameRel (xks.foldl (fun κ xk => upd κ xk.1 xk.2) κ)
      { c with locals := (ps.zip vs).foldl (fun ρ pv => Spec.bind ρ pv.1.name ⟨pv.2, false⟩) c.locals }
      (((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws).foldl (fun s a => paramStep a s) (env, g)).2.cells
      (((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws).foldl (fun s a => paramStep a s) (env, g)).1
  | [], [], [], [], κ, c, env, g, _, _, _, h => by simpa using h
  | (x, k) :: xks, p :: ps, v :: vs, w :: ws, κ, c, env, g, hn, hkr, hx, h => by
    simp only [List.map_cons, List.cons.injEq] at hn
    obtain ⟨hvw, hkr⟩ := hkr
    simp only [List.map_cons, List.zip_cons_cons, List.foldl_cons]
    have hstep := frameRel_bind h x (hx x (by simp)) v w k hvw
    have := frameRel_params xks ps vs ws (upd κ x k) { c with locals := Spec.bind c.locals x ⟨v, false⟩ }
      (env.bind x g.cells.size) { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy (.ident (kindName k))) }
      hn.2 hkr (fun y hy => hx y (by simp [hy])) hstep
    rw [hn.1]
    exact this
  | [], _ :: _, _, _, _, _, _, _, hn, _, _, _ | _ :: _, [], _, _, _, _, _, _, hn, _, _, _ => by simp at hn
  | [], [], _ :: _, _, _, _, _, _, _, hk, _, _ | [], [], [], _ :: _, _, _, _, _, _, hk, _, _ => by simp [KRel] at hk
  | _ :: _, _ :: _, [], _, _, _, _, _, _, hk, _, _ | _ :: _, _ :: _, _ :: _, [], _, _, _, _, _, hk, _, _ => by
    simp [KRel] at hk

end Frame

/-! ## Helpers for a call -/

section CallHelpers
open Gala.GoCore.Full

/-- galaspec's `runIn`: the body run in the frame; a `return` is its value; the caller's
    locals back when it ends normally. -/
theorem runIn_res (ds : Spec.Decls) (d : Nat) (fr : Spec.Env) (body : Spec.Expr) (s : Spec.St) :
    (Spec.runIn ds d fr body).run.run s = match (Spec.eval ds d body).run.run { s with locals := fr } with
      | (.ok v, t) => (.ok v, { t with locals := s.locals })
      | (.error (.ret v), t) => (.ok v, { t with locals := s.locals })
      | (.error e, t) => (.error e, t) := by
  rw [Spec.runIn_run, Spec.run_tryCatch_eq]
  rcases (Spec.eval ds d body).run.run { s with locals := fr } with ⟨r, t⟩
  cases r with
  | ok => rfl
  | error e => cases e <;> rfl

theorem mapM_params (st : String → Option Fields) (se : String → Option Cases) : ∀ (ps : List Spec.Param) (xks : List (String × Kind)),
    ps.mapM (fun p => do pure (p.name, ← tyKindT st se (← p.type))) = some xks →
      ps.map (·.name) = xks.map (·.1) ∧ ps.map (·.type) = xks.map (fun xk => some (.name (kindName xk.2))) ∧
        ∀ xk ∈ xks, StK st se xk.2
  | [], xks, h => by simp at h; subst h; simp
  | p :: ps, xks, h => by
    simp only [List.mapM_cons, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨⟨x, k⟩, ⟨t, ht, k', hk', hxk⟩, xs, hxs, rfl⟩ := h
    simp only [Prod.mk.injEq] at hxk
    obtain ⟨rfl, rfl⟩ := hxk
    obtain ⟨h1, h2, h3⟩ := mapM_params st se ps xs hxs
    refine ⟨by simp [h1], by simp [h2, ht, (tyKindT_some hk').1], ?_⟩
    intro xk hxk
    simp only [List.mem_cons] at hxk
    rcases hxk with rfl | hxk
    · exact (tyKindT_some hk').2
    · exact h3 xk hxk

/-- What a function's lowered signature says of its galaspec declaration. -/
theorem sigOf_facts {st : String → Option Fields} {se : String → Option Cases} {F : Spec.Func}
    {xks : List (String × Kind)} {ρ : Kind} (h : sigOf st se F = some (xks, ρ)) :
    F.params.map (·.name) = xks.map (·.1) ∧
    F.params.map (·.type) = xks.map (fun xk => some (.name (kindName xk.2))) ∧
    F.result = some (.name (kindName ρ)) := by
  simp only [sigOf, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
  obtain ⟨xs, hxs, t, ht, ρ', hρ, hpair⟩ := h
  simp only [Prod.mk.injEq] at hpair
  obtain ⟨rfl, rfl⟩ := hpair
  obtain ⟨h1, h2, -⟩ := mapM_params st se F.params xs hxs
  exact ⟨h1, h2, by rw [ht, (tyKindT_some hρ).1]⟩

/-- A lowered signature's kinds are base kinds or structs of the table. -/
theorem sigOf_stK {st : String → Option Fields} {se : String → Option Cases} {F : Spec.Func}
    {xks : List (String × Kind)} {ρ : Kind}
    (h : sigOf st se F = some (xks, ρ)) : (∀ xk ∈ xks, StK st se xk.2) ∧ StK st se ρ := by
  simp only [sigOf, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
  obtain ⟨xs, hxs, t, ht, ρ', hρ, hpair⟩ := h
  simp only [Prod.mk.injEq] at hpair
  obtain ⟨rfl, rfl⟩ := hpair
  exact ⟨(mapM_params st se F.params xs hxs).2.2, (tyKindT_some hρ).2⟩

theorem sealedTable_lookup {ds : Spec.Decls} {T : String} {cs : Cases} (h : sealedTable ds T = some cs) :
    (ds.sealeds.lookup T).isSome = true := by
  unfold sealedTable at h
  cases hl : ds.sealeds.lookup T <;> simp_all

theorem structTable_lookup {ds : Spec.Decls} {S : String} {fs : Fields} (h : structTable ds S = some fs) :
    (ds.structs.lookup S).isSome = true := by
  unfold structTable at h
  cases hl : ds.structs.lookup S <;> simp_all

/-- A struct's fields as kinds have galaspec's names, in order. -/
theorem kindFields_names {tk : Spec.Ty → Option Kind} : ∀ (fs' : List Spec.Field) (fs : Fields), fieldsWith tk fs' = some fs →
    fs'.map (·.name) = fs.tys.map (·.1)
  | [], fs, h => by simp only [fieldsWith, Option.some.injEq] at h; subst h; rfl
  | f :: fs', fs, h => by
    simp only [fieldsWith, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨t, -, k, -, r, hr, rfl⟩ := h
    simp [Fields.tys, kindFields_names fs' r hr]

/-- **galaspec's field read** of a struct whose fields have kinds: the value of field `F`,
    at the index the kinds give it. -/
theorem getField_struct (ds : Spec.Decls) {S : String} {fs' : List Spec.Field} {fs : Fields}
    (hl : ds.structs.lookup S = some fs') {tk : Spec.Ty → Option Kind} (hk : fieldsWith tk fs' = some fs) {F : String} {i : Nat} {m : Bool}
    {kf : Kind} (hf : fs.find F = some (i, m, kf)) {vs : List Spec.Val} {v : Spec.Val} (hv : vs[i]? = some v)
    (c : Spec.Core) : (Spec.getField ds (.struct_ S vs) F).run.run c = (.ok v, c) := by
  have hidx : fs'.findIdx? (·.name == F) = some i := by
    have h1 : fs'.findIdx? (·.name == F) = (fs'.map (·.name)).findIdx? (· == F) := by
      rw [List.findIdx?_map]; rfl
    have h2 : fs.tys.findIdx? (·.1 == F) = (fs.tys.map (·.1)).findIdx? (· == F) := by
      rw [List.findIdx?_map]; rfl
    rw [h1, kindFields_names fs' fs hk, ← h2]
    exact (find_some hf).2
  unfold Spec.getField
  simp only [hl, Option.getD_some, hidx, hv]
  rfl

/-- A signature's kind, where `FunRel` holds: one the package's functions hold values of. -/
theorem stK_kindP {K : Nat} {sg : Sigs} {ds : Spec.Decls} {c : Ctx} {P : String} (hF : FunRel K sg ds c P)
    {k : Kind} (h : StK sg.st sg.se k) : KindP c P k := by
  rcases h with hb | ⟨S, fs, rfl, hs⟩ | ⟨T, cs, rfl, hs⟩
  · exact kindP_base c P hb
  · obtain ⟨hp, hk, -⟩ := hF.structs S fs hs
    exact Or.inr ⟨hp, hk⟩
  · obtain ⟨hp, hk, -⟩ := hF.sealeds T cs hs
    exact Or.inr ⟨hp, hk⟩

/-- A signature's kind, where `FunRel` holds: a type galaspec checks. -/
theorem stK_specK {K : Nat} {sg : Sigs} {ds : Spec.Decls} {c : Ctx} {P : String} (hF : FunRel K sg ds c P)
    {k : Kind} (h : StK sg.st sg.se k) : SpecK ds k := by
  rcases h with hb | ⟨S, fs, rfl, hs⟩ | ⟨T, cs, rfl, hs⟩
  · exact Or.inl hb
  · exact Or.inr (Or.inl (structTable_lookup (hF.structs S fs hs).2.2.1))
  · exact Or.inr (Or.inr (sealedTable_lookup (hF.sealeds T cs hs).2.2.1))

/-- The kinds of a signature are kinds functions of `P` hold values of. -/
theorem sigOf_kindP {K : Nat} {sg : Sigs} {ds : Spec.Decls} {c : Ctx} {P : String} (hF : FunRel K sg ds c P)
    {F : Spec.Func} {xks : List (String × Kind)} {ρ : Kind}
    (h : sigOf sg.st sg.se F = some (xks, ρ)) : (∀ xk ∈ xks, KindP c P xk.2) ∧ KindP c P ρ :=
  ⟨fun xk hx => stK_kindP hF ((sigOf_stK h).1 xk hx), stK_kindP hF (sigOf_stK h).2⟩

/-- The kinds of a signature are types galaspec checks. -/
theorem sigOf_specK {K : Nat} {sg : Sigs} {ds : Spec.Decls} {c : Ctx} {P : String} (hF : FunRel K sg ds c P)
    {F : Spec.Func} {xks : List (String × Kind)} {ρ : Kind}
    (h : sigOf sg.st sg.se F = some (xks, ρ)) : (∀ xk ∈ xks, SpecK ds xk.2) ∧ SpecK ds ρ :=
  ⟨fun xk hx => stK_specK hF ((sigOf_stK h).1 xk hx), stK_specK hF (sigOf_stK h).2⟩

theorem params_typed {ds : Spec.Decls} {st : String → Option Fields} {se : String → Option Cases} {F : Spec.Func}
    {xks : List (String × Kind)} {ρ : Kind} (hs : sigOf st se F = some (xks, ρ)) (hk : ∀ xk ∈ xks, SpecK ds xk.2) :
    ∀ p ∈ F.params, ∃ k, SpecK ds k ∧ p.type = some (.name (kindName k)) := by
  intro p hp
  have h := (sigOf_facts hs).2.1
  have : p.type ∈ xks.map (fun xk => some (Spec.Ty.name (kindName xk.2))) := h ▸ List.mem_map_of_mem hp
  simp only [List.mem_map] at this
  obtain ⟨xk, hxk, he⟩ := this
  exact ⟨xk.2, hk xk hxk, he.symm⟩

theorem paramStep_env (a : (String × Expr) × Val) (s : Env × St) :
    (paramStep a s).1.pkg = s.1.pkg ∧ (paramStep a s).1.tenv = s.1.tenv ∧ (paramStep a s).1.iota = s.1.iota := by
  rcases a with ⟨⟨x, te⟩, v⟩
  rcases s with ⟨env, g⟩
  simp only [paramStep, Env.bind]
  split
  · exact ⟨rfl, rfl, rfl⟩
  · split <;> exact ⟨rfl, rfl, rfl⟩

/-- Binding the parameters keeps the file's imports. -/
theorem params_importOf (cx : Ctx) (x : String) : ∀ (l : List ((String × Expr) × Val)) (s : Env × St),
    importOf cx (l.foldl (fun s a => paramStep a s) s).1 x = importOf cx s.1 x
  | [], _ => rfl
  | a :: l, s => by
    rw [List.foldl_cons, params_importOf cx x l]
    rcases a with ⟨⟨y, te⟩, v⟩
    rcases s with ⟨env, g⟩
    exact importOf_bind cx env y _ x

/-- Binding the parameters keeps the package, the type parameters and `iota`, and `true`
    and `false` unshadowed. -/
theorem params_env : ∀ (l : List ((String × Expr) × Val)) (s : Env × St) (cx : Ctx),
    (∀ a ∈ l, a.1.1 ≠ "_" ∧ a.1.1 ≠ "true" ∧ a.1.1 ≠ "false") → Predeclared cx s.1 →
    (l.foldl (fun s a => paramStep a s) s).1.pkg = s.1.pkg ∧ (l.foldl (fun s a => paramStep a s) s).1.tenv = s.1.tenv ∧
      Predeclared cx (l.foldl (fun s a => paramStep a s) s).1
  | [], _, _, _, hp => ⟨rfl, rfl, hp⟩
  | a :: l, s, cx, hn, hp => by
    rw [List.foldl_cons]
    obtain ⟨h1, h2, h3⟩ := hn a (by simp)
    have hp' : Predeclared cx (paramStep a s).1 := by
      rcases a with ⟨⟨x, te⟩, v⟩
      exact predeclared_bind hp x _ h1 h2 h3
    obtain ⟨e1, e2, -⟩ := paramStep_env a s
    obtain ⟨f1, f2, f3⟩ := params_env l (paramStep a s) cx (fun b hb => hn b (by simp [hb])) hp'
    exact ⟨f1.trans e1, f2.trans e2, f3⟩

/-- Binding the parameters only adds cells. -/
theorem params_st : ∀ (l : List ((String × Expr) × Val)) (s : Env × St),
    GFrame s.2 (l.foldl (fun s a => paramStep a s) s).2 ∧ (l.foldl (fun s a => paramStep a s) s).2.steps = s.2.steps
  | [], s => ⟨gframe_refl _, rfl⟩
  | a :: l, s => by
    rw [List.foldl_cons]
    have hstep : GFrame s.2 (paramStep a s).2 ∧ (paramStep a s).2.steps = s.2.steps := by
      rcases a with ⟨⟨x, te⟩, v⟩
      rcases s with ⟨env, g⟩
      exact ⟨gframe_push _ _ _, rfl⟩
    obtain ⟨h1, h2⟩ := params_st l (paramStep a s)
    exact ⟨gframe_trans hstep.1 h1, h2.trans hstep.2⟩

/-- The frame of a call: parameters bound, a list of deferred calls pushed, the body run, the
    list popped: only cells added. -/
theorem call_frame {g₀ pb g₁ : St} (D : List (Val × List Val × Bool)) (hpb : GFrame g₀ pb)
    (hb : GFrame { pb with defers := D :: g₀.defers } g₁) : GFrame g₀ { g₁ with defers := g₀.defers } := by
  refine ⟨pre_trans hpb.1 hb.1, pre_trans hpb.2.1 hb.2.1, pre_trans hpb.2.2.1 hb.2.2.1,
    by have h1 := hpb.2.2.2.1; have h2 := hb.2.2.2.1; simp only at h1 h2 ⊢; omega,
    by have h1 := hpb.2.2.2.2.1; have h2 := hb.2.2.2.2.1; simp only at h1 h2 ⊢; omega, ?_⟩
  have e₁ := hpb.2.2.2.2.2; have e₂ := hb.2.2.2.2.2
  cases g₀; cases pb; cases g₁
  simp only [St.mk.injEq] at e₁ e₂ ⊢
  simp_all

theorem pre_of_get {a b : Array α} (hs : a.size ≤ b.size) (h : ∀ i, i < a.size → b[i]? = a[i]?) : Pre a b := by
  refine ⟨b.extract a.size b.size, ?_⟩
  apply Array.ext
  · simp; omega
  · intro i h1 h2
    by_cases hi : i < a.size
    · rw [Array.getElem_append_left hi]
      have := h i hi
      rw [Array.getElem?_eq_getElem h1, Array.getElem?_eq_getElem hi] at this
      exact Option.some.inj this
    · rw [Array.getElem_append_right (by omega)]
      simp [Array.getElem_extract]
      congr 1; omega

/-- A store into a cell from `g`'s size on keeps `GFrame g`. -/
theorem gframe_modify {g g2 : St} (h : GFrame g g2) (c : Nat) (hc : g.cells.size ≤ c) (f : Val → Val) :
    GFrame g { g2 with cells := g2.cells.modify c f } := by
  obtain ⟨hp, hcl, hty, hgr, hst, he⟩ := h
  have hs : g.cells.size ≤ g2.cells.size := by obtain ⟨t, ht⟩ := hp; rw [ht]; simp
  refine ⟨pre_of_get (by simpa using hs) (fun i hi => ?_), hcl, hty, by simpa using hgr, hst, ?_⟩
  · rw [Array.getElem?_modify]
    have : ¬ c = i := by omega
    simp only [this, ite_false]
    obtain ⟨t, ht⟩ := hp
    rw [ht, Array.getElem?_append_left hi]
  · cases g; cases g2; simp only [St.mk.injEq] at he ⊢; simp_all

theorem gframeP_of {n : Nat} {g g' : St} (h : GFrame g g') : GFrameP n g g' := by
  obtain ⟨⟨t, ht⟩, hc, hty, hgr, hst, he⟩ := h
  exact ⟨by rw [ht]; simp, fun i _ hi => by rw [ht, Array.getElem?_append_left hi], hc, hty, hgr, hst, he⟩

theorem gframeP_trans {n : Nat} {g₁ g₂ g₃ : St} (h₁ : GFrameP n g₁ g₂) (h₂ : GFrameP n g₂ g₃) : GFrameP n g₁ g₃ := by
  refine ⟨Nat.le_trans h₁.1 h₂.1, fun i hn hi => (h₂.2.1 i hn (Nat.lt_of_lt_of_le hi h₁.1)).trans (h₁.2.1 i hn hi),
    pre_trans h₁.2.2.1 h₂.2.2.1, pre_trans h₁.2.2.2.1 h₂.2.2.2.1,
    by have := h₁.2.2.2.2.1; have := h₂.2.2.2.2.1; omega, Nat.le_trans h₂.2.2.2.2.2.1 h₁.2.2.2.2.2.1, ?_⟩
  have e₁ := h₁.2.2.2.2.2.2; have e₂ := h₂.2.2.2.2.2.2
  cases g₁; cases g₂; cases g₃
  simp only [St.mk.injEq] at e₁ e₂ ⊢
  simp_all

theorem gframeP_out {n : Nat} {g g' : St} (h : GFrameP n g g') : g'.out = g.out := by
  have e := h.2.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e; exact e.2.2.2.1

theorem gframeP_defers {n : Nat} {g g' : St} (h : GFrameP n g g') : g'.defers = g.defers := by
  have e := h.2.2.2.2.2.2; cases g; cases g'; simp only [St.mk.injEq] at e; exact e.2.2.2.2.2.2.2.1

/-- A store into a cell from `n` on. -/
theorem gframeP_set {n : Nat} (g : St) (cell : Nat) (v : Val) (hc : n ≤ cell) :
    GFrameP n g { g with cells := g.cells.set! cell v } := by
  refine ⟨by simp, fun i hn hi => ?_, pre_refl _, pre_refl _, by simp, Nat.le_refl _, by cases g; rfl⟩
  simp only [Array.set!_eq_setIfInBounds]
  rw [Array.getElem?_setIfInBounds_ne (by omega)]

/-- **The frame of a call whose body ran as `GFrameP` says**, below the caller's cells: only
    cells added, as callers see it. -/
theorem call_frameP {g₀ pb g₁ : St} (D : List (Val × List Val × Bool)) (hpb : GFrame g₀ pb)
    (hb : GFrameP g₀.cells.size { pb with defers := D :: g₀.defers } g₁) : GFrame g₀ { g₁ with defers := g₀.defers } := by
  obtain ⟨⟨t, ht⟩, hc, hty, hgr, hst, he⟩ := hpb
  refine ⟨pre_of_get ?_ ?_, pre_trans hc hb.2.2.1, pre_trans hty hb.2.2.2.1, ?_, ?_, ?_⟩
  · have := hb.1; simp only [ht, Array.size_append] at this; simp; omega
  · intro i hi
    have := hb.2.1 i hi (by simp [ht]; omega)
    simp only at this ⊢
    rw [this, ht, Array.getElem?_append_left hi]
  · have := hb.2.2.2.2.1; simp only at this ⊢; omega
  · have := hb.2.2.2.2.2.1; simp only at this ⊢; omega
  · have e₂ := hb.2.2.2.2.2.2
    cases g₀; cases pb; cases g₁
    simp only [St.mk.injEq] at he e₂ ⊢
    simp_all

/-- The parameters bound, one by one: each in a new cell, from `n` on, of its kind's type. -/
theorem params_cells {c : Ctx} {P : String} : ∀ (xks : List (String × Kind)) (ws : List Val) (κ : String → Option Kind) (env : Env)
    (g : St) (n : Nat), xks.length = ws.length → (∀ x ∈ xks.map (·.1), x ≠ "_") → g.cells.size = g.types.size →
    n ≤ g.cells.size → (∀ xk ∈ xks, KindP c P xk.2) → PCells n κ env g →
    PCells n (xks.foldl (fun κ xk => upd κ xk.1 xk.2) κ)
      (((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws).foldl (fun s a => paramStep a s) (env, g)).1
      (((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws).foldl (fun s a => paramStep a s) (env, g)).2
  | [], [], _, _, _, _, _, _, _, _, _, h => by simpa using h
  | (y, ky) :: xks, w :: ws, κ, env, g, n, hl, hx, hs, hn, hbs, h => by
    simp only [List.map_cons, List.zip_cons_cons, List.foldl_cons]
    have hy : y ≠ "_" := hx y (by simp)
    have hky : KindP c P ky := hbs (y, ky) (by simp)
    refine params_cells xks ws (upd κ y ky) (env.bind y g.cells.size)
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy (.ident (kindName ky))) } n
      (by simpa using hl) (fun x hx' => hx x (by simp [hx'])) (by simp [hs]) (by simp; omega)
      (fun xk hxk => hbs xk (by simp [hxk])) ⟨?_, ?_⟩
    · intro x k hk
      unfold upd at hk
      by_cases hxy : x = y
      · subst hxy
        simp only [ite_true, Option.some.injEq] at hk
        subst hk
        refine ⟨g.cells.size, by rw [Env.lookup_bind _ _ _ _ hy]; simp, hn, ?_⟩
        simp only [hs, teTy_kind _ hky]
        simp
      · simp only [hxy, ite_false] at hk
        obtain ⟨cell, hc, hnc, ht⟩ := h.1 x k hk
        refine ⟨cell, by rw [Env.lookup_bind _ _ _ _ hy]; simp only [hxy, ite_false]; exact hc, hnc, ?_⟩
        exact pre_get (pre_push _ _) ht
    · -- An old parameter's cell is below the new one.
      have hold : ∀ x k c, κ x = some k → env.lookup x = some c → c < g.cells.size := by
        intro x k c hk hc
        obtain ⟨cell, hc', -, ht⟩ := h.1 x k hk
        rw [hc] at hc'; cases hc'
        rw [hs]; exact (Array.getElem?_eq_some_iff.mp ht).1
      intro x z k k' c hxk hzk hxc hzc
      unfold upd at hxk hzk
      rw [Env.lookup_bind _ _ _ _ hy] at hxc hzc
      by_cases hxy : x = y <;> by_cases hzy : z = y
      · rw [hxy, hzy]
      · simp only [hxy, ite_true] at hxc
        simp only [hzy, ite_false] at hzk hzc
        cases hxc; exact absurd (hold z _ _ hzk hzc) (Nat.lt_irrefl _)
      · simp only [hzy, ite_true] at hzc
        simp only [hxy, ite_false] at hxk hxc
        cases hzc; exact absurd (hold x _ _ hxk hxc) (Nat.lt_irrefl _)
      · simp only [hxy, hzy, ite_false] at hxk hzk hxc hzc
        exact h.2 x z k k' c hxk hzk hxc hzc
  | [], _ :: _, _, _, _, _, hl, _, _, _, _, _ | _ :: _, [], _, _, _, _, hl, _, _, _, _, _ => by simp at hl

theorem lowerFun_names {K : Nat} {sg : Sigs} {f : String} {F : Spec.Func} {xks : List (String × Kind)} {ρ : Kind}
    {lb : List Stmt} (hs : sigOf sg.st sg.se F = some (xks, ρ)) (h : lowerFun K sg f F = some lb) :
    ∀ x ∈ xks.map (·.1), x ≠ "_" ∧ x ≠ "true" ∧ x ≠ "false" := by
  unfold lowerFun at h
  rw [hs] at h
  simp only at h
  split at h
  · split at h
    · rename_i hc; exact hc.1.2
    · cases h
  · simp only [lowerBody, hs] at h
    split at h
    · rename_i hc; exact hc.2
    · cases h

/-- A name the package does not declare, and not exported, is no package's. -/
theorem nameOwner_none (cx : Ctx) (env : Env) (x : String) (p : PkgCtx) (hpk : cx.pkgs.get? env.pkg = some p)
    (ho : p.objs.get? x = none) (hx : exported x = false) : nameOwner cx env x = none := by
  unfold nameOwner
  rw [hpk]
  have hc : p.objs.contains x = false := by
    simp only [Std.HashMap.contains_eq_isSome_getElem?, ← Std.HashMap.get?_eq_getElem?, ho, Option.isSome_none]
  simp only [hc, Bool.false_eq_true, ite_false, hx, Bool.not_false, ite_true]

/-- The environment a lowered function is called in, before its parameters, has `true`
    and `false` unshadowed. -/
theorem predeclared_callee (cx : Ctx) (P : String) (fi : Nat) (p : PkgCtx) (hpk : cx.pkgs.get? P = some p)
    (hobj : ∀ x ∈ ["true", "false", "int", "bool", "string"], p.objs.get? x = none) :
    Predeclared cx (calleeEnv P fi).push := by
  refine ⟨rfl, fun x hx => ?_⟩
  have ho : p.objs.get? x = none := hobj x (by simp at hx ⊢; rcases hx with rfl | rfl <;> simp)
  have hexp : exported x = false := by simp at hx; rcases hx with rfl | rfl <;> decide
  exact ⟨by simp [calleeEnv, Env.push, Env.lookup, List.findSome?], p, hpk, ho,
    nameOwner_none cx _ x p hpk ho hexp⟩

theorem nameOwner_kinds (cx : Ctx) (P : String) (fi : Nat) (p : PkgCtx) (hpk : cx.pkgs.get? P = some p)
    (hobj : ∀ x ∈ ["true", "false", "int", "bool", "string"], p.objs.get? x = none) (k : Kind) (hb : k.base = true) :
    nameOwner cx (calleeEnv P fi) (kindName k) = none :=
  nameOwner_none cx _ _ p hpk (hobj _ (by cases k <;> (try cases hb) <;> simp [kindName]))
    (by cases k <;> (try cases hb) <;> decide)

end CallHelpers

/-! ## A call -/

section CallSim
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- The function bodies a call runs, at galaspec depth `d` and GoCore depth from `K * d + 3`
    on, the parameters' cells from `n` on (a loop stores to them). -/
def BodySim (d : Nat) : Prop :=
  ∀ f F xks ρ lb, ds.funcs.lookup f = some F → sigOf sg.st sg.se F = some (xks, ρ) → lowerFun K sg f F = some lb →
    ∀ (s : Spec.St) (g : St) (env : Env) (n : Nat), Inv3 cx P sg (paramKinds xks) s.toCore g env →
      sg.S * s.steps ≤ g.steps → ParamCells n xks env g → ∀ N, K * d + 3 ≤ N →
        ResBP sg.S n ρ s g ((Spec.eval ds d F.body).run.run s) ((execStmts cx N env lb).run.run g)

/-- The bodies `lowerBody` gives, at galaspec depth `d`: `body_correct`'s relation. -/
def BodySimB (d : Nat) : Prop :=
  ∀ F xks ρ lb, sigOf sg.st sg.se F = some (xks, ρ) → lowerBody K sg F = some lb → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg (paramKinds xks) s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 3 ≤ N →
      ResB sg.S ρ s g ((Spec.eval ds d F.body).run.run s) ((execStmts cx N env lb).run.run g)

theorem lowerC_call {κ : String → Option Kind} {f : String} {args : List Spec.Expr} {k : Kind} {le : Expr}
    (hsf : (sg f).isSome = true) (h : lowerC K sg κ (.call (.name f) args) = some (k, le)) :
    κ f = none ∧ ∃ ks las, sg f = some (ks, k) ∧ lowerArgs K sg κ ks args = some las ∧
      le = .call (.ident f) las false := by
  simp only [lowerC] at h
  split at h
  · cases h
  · rename_i hf
    have hκ : κ f = none := by cases h' : κ f <;> simp_all
    split at h
    · rename_i ks k' hsg
      simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨las, hlas, hp⟩ := h
      simp only [Prod.mk.injEq] at hp
      obtain ⟨rfl, rfl⟩ := hp
      exact ⟨hκ, ks, las, hsg, hlas, rfl⟩
    · rename_i hsg; rw [hsg] at hsf; cases hsf

/-- A constructor call, lowered: `S` a struct of the table, no function the lowering calls
    and no local, its arguments by position, one per field and of its kind; Go's keyed
    literal `S{F: a, ..}`, a `val` field's argument wrapped in `std.NewImmutable`. -/
theorem lowerC_ctor {κ : String → Option Kind} {f : String} {args : List Spec.Expr} {k : Kind} {le : Expr}
    (hsf : sg f = none) (hst : (sg.st f).isSome = true) (h : lowerC K sg κ (.call (.name f) args) = some (k, le)) :
    κ f = none ∧ f ≠ "_" ∧ isTmp f = false ∧ κ "std" = none ∧ ∃ fs las, sg.st f = some fs ∧ 8 * fs.depth + 9 ≤ K ∧
      k = .struct_ f fs ∧ lowerArgs K sg κ fs.kinds args = some las ∧
      le = .composite (some (.ident f)) (ctorElts fs (wrapArgs fs las)) := by
  simp only [lowerC] at h
  split at h
  · cases h
  · rename_i hf
    have hκ : κ f = none := by cases h' : κ f <;> simp_all
    have hu : f ≠ "_" := fun he => hf (Or.inl he)
    split at h
    · rename_i hsg; rw [hsg] at hsf; cases hsf
    · split at h
      · rename_i fs hfs
        split at h
        · rename_i hc
          simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
          obtain ⟨las, hlas, hp⟩ := h
          simp only [Prod.mk.injEq] at hp
          obtain ⟨rfl, rfl⟩ := hp
          exact ⟨hκ, hu, hc.1, hc.2.1, fs, las, hfs, hc.2.2, rfl, hlas, rfl⟩
        · cases h
      · rename_i hn; rw [hn] at hst; cases hst

/-- **A sealed case's constructor, lowered**: `C{}.Apply(las)`, the arguments by position of
    the case's fields' kinds; the step factor at least `2` (`Apply` and each field's
    `NewImmutable` cost GoCore a step more than galaspec spends at the node). -/
theorem lowerC_ctorS {κ : String → Option Kind} {f : String} {args : List Spec.Expr} {k : Kind} {le : Expr}
    (hsf : sg f = none) (hst : sg.st f = none) (h : lowerC K sg κ (.call (.name f) args) = some (k, le)) :
    κ f = none ∧ f ≠ "_" ∧ isTmp f = false ∧ 2 ≤ sg.S ∧ 24 ≤ K ∧ ∃ T cs tag fl las, sg.ce f = some (T, cs) ∧
      cs.lookup f = some (tag, fl) ∧ k = .sealed_ T cs ∧ lowerArgs K sg κ (fl.map (·.2.kind)) args = some las ∧
      le = .call (applyCallee f) las false := by
  simp only [lowerC] at h
  split at h
  · cases h
  · rename_i hf
    have hκ : κ f = none := by cases h' : κ f <;> simp_all
    have hu : f ≠ "_" := fun he => hf (Or.inl he)
    split at h
    · rename_i hsg; rw [hsg] at hsf; cases hsf
    · rw [hst] at h
      simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
      obtain ⟨⟨T, cs⟩, hce, ⟨tag, fl⟩, hlk, h⟩ := h
      split at h
      · rename_i hc
        simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
        obtain ⟨las, hlas, hp⟩ := h
        simp only [Prod.mk.injEq] at hp
        obtain ⟨rfl, rfl⟩ := hp
        exact ⟨hκ, hu, hc.1, hc.2.1, hc.2.2, T, cs, tag, fl, las, hce, hlk, rfl, hlas, rfl⟩
      · cases h

/-- A constructor's lowering, either kind: a composite literal or `C{}.Apply(las)`. -/
theorem lowerC_ctor_shape {κ : String → Option Kind} {f : String} {args : List Spec.Expr} {k : Kind} {le : Expr}
    (hsf : sg f = none) (h : lowerC K sg κ (.call (.name f) args) = some (k, le)) :
    (∃ fs las, le = .composite (some (.ident f)) (ctorElts fs (wrapArgs fs las))) ∨
      ∃ las, le = .call (applyCallee f) las false := by
  cases hst : sg.st f with
  | some fs =>
    obtain ⟨-, -, -, -, fs, las, -, -, -, -, he⟩ := lowerC_ctor K sg hsf (by rw [hst]; rfl) h
    exact .inl ⟨fs, las, he⟩
  | none =>
    obtain ⟨-, -, -, -, -, -, -, -, -, las, -, -, -, -, he⟩ := lowerC_ctorS K sg hsf hst h
    exact .inr ⟨las, he⟩

theorem lowerBody_names {F : Spec.Func} {xks : List (String × Kind)} {ρ : Kind} {lb : List Stmt}
    (hs : sigOf sg.st sg.se F = some (xks, ρ)) (h : lowerBody K sg F = some lb) :
    ∀ x ∈ xks.map (·.1), x ≠ "_" ∧ x ≠ "true" ∧ x ≠ "false" := by
  simp only [lowerBody, hs] at h
  split at h
  · rename_i hc; exact hc.2
  · cases h

theorem argsRel_of_krel {c : Ctx} {P : String} : ∀ {xks : List (String × Kind)} {vs : List Spec.Val} {ws : List Val},
    (∀ xk ∈ xks, KindP c P xk.2) → KRel (xks.map (·.2)) vs ws → ArgsRel c P xks ws
  | [], [], [], _, _ => trivial
  | _ :: _, _ :: _, _ :: _, hp, ⟨hv, h⟩ =>
    ⟨⟨hp _ (List.mem_cons_self ..), _, hv⟩, argsRel_of_krel (fun xk h => hp xk (List.mem_cons_of_mem _ h)) h⟩
  | [], _ :: _, _, _, h | [], [], _ :: _, _, h | _ :: _, [], _, _, h | _ :: _, _ :: _, [], _, h => by simp [KRel] at h

theorem krel_length : ∀ {ks : List Kind} {vs : List Spec.Val} {ws : List Val}, KRel ks vs ws →
    vs.length = ks.length
  | [], [], [], _ => rfl
  | _ :: _, _ :: _, _ :: _, ⟨_, h⟩ => by simp [krel_length h]
  | [], _ :: _, _, h | [], [], _ :: _, h | _ :: _, [], _, h | _ :: _, _ :: _, [], h => by simp [KRel] at h

theorem sframe_mk {c c' : Spec.Core} (hh : Pre c.heap c'.heap) (hl : c'.locals = c.locals)
    (hg : c'.globals = c.globals) (ho : c'.out = c.out) : SFrame c c' := by
  refine ⟨hh, ?_⟩
  cases c; cases c'; simp_all


/-! ### An IIFE, called -/

theorem typeOf_funcLit (c : Ctx) (n : Nat) (env : Env) (sig : Sig) (b : List Stmt) (g : St) :
    (typeOf? c (n + 1) env (.funcLit sig b)).run.run g = (.ok none, g) := by
  unfold typeOf?; rfl

theorem declaredFunc_funcLit (c : Ctx) (n : Nat) (env : Env) (sig : Sig) (b : List Stmt) (g : St) :
    (declaredFunc? c (n + 1) env (.funcLit sig b)).run.run g = (.ok none, g) := by
  unfold declaredFunc?; rfl

theorem evalType_func0 (c : Ctx) (n : Nat) (env : Env) (k : Kind) (g : St) (hkb : k.base = true)
    (hl : env.lookup (kindName k) = none) (ht : env.tenv = []) (ho : nameOwner c env (kindName k) = none) :
    (evalType c (n + 3) env (.funcType (lowerSigOf [] k))).run.run g = (.ok (.func_ [] [kindTy k] false), g) := by
  unfold evalType
  simp only [lowerSigOf, List.map_nil, fieldTypes, List.flatMap_nil, List.flatMap_cons, List.isEmpty_nil,
    ite_true, List.flatMap_nil, List.append_nil, List.mapM_nil, List.mapM_cons, grun_bind, run_pureM,
    evalType_kind c n env k _ hkb hl ht ho]
  rfl

/-- The closure an IIFE's function literal makes in environment `env`. -/
def iifeClosure (env : Env) (k : Kind) (st : Stmt) : Closure :=
  { pkg := env.pkg, file := env.file, scopes := env.scopes, tenv := env.tenv, targs := env.targs,
    sig := lowerSigOf [] k, body := [st] }

/-- The state an IIFE's body starts in: the closure added, one step taken, a list of
    deferred calls of its own. -/
def iifeSt (env : Env) (k : Kind) (st : Stmt) (g : St) (j : Nat) : St :=
  { g with closures := g.closures.push (iifeClosure env k st), steps := j, defers := [] :: g.defers }

theorem closure_env (env : Env) (hio : env.iota = none) :
    ({ pkg := env.pkg, file := env.file, scopes := env.scopes, tenv := env.tenv, targs := env.targs } : Env) = env := by
  cases env; simp only at hio; subst hio; rfl

section
variable (c : Ctx) (n : Nat) (env : Env) (k : Kind) (st : Stmt) (g : St)
  (hio : env.iota = none) (ht : env.tenv = [])
  (hl : env.lookup (kindName k) = none) (ho : nameOwner c env (kindName k) = none) (hkb : k.base = true)
include hio ht hl ho hkb

/-- **An IIFE, to its call**: the literal makes a closure of the environment (its type
    evaluated), and the call runs it: `callBody` in that environment, from the state with
    the closure added. -/
theorem evalExpr_iife :
    (evalExpr c (n + 6) env (iife k st)).run.run g =
      (do Val.single (← callBody c (n + 3) env (lowerSigOf [] k) (some [st]) none [] false)).run.run
        { g with closures := g.closures.push (iifeClosure env k st) } := by
  rw [iife, evalExpr_call, show n + 5 = (n + 4) + 1 from rfl, evalCall.eq_2]
  simp only [grun_bind, typeOf_funcLit, declaredFunc_funcLit]
  simp only [show n + 4 = (n + 3) + 1 from rfl, evalExpr, grun_bind]
  simp only [gget_run, gmodify_run, evalType_func0 c n env k _ hkb hl ht ho, run_pureM, evalArgs_nil]
  unfold callValue
  simp only [grun_bind, gget_run, Array.getElem?_push_size, closure_env env hio]
  rfl

/-- **An IIFE's value**: its body's `return` of a value of the result's kind, converted to
    the result's type, with the body's list of deferred calls still empty. -/
theorem evalExpr_iife_ret (j : Nat) (hj : g.steps = j + 1) (v : Spec.Val) (w : Val) (hw : VRel v w)
    (hwk : valKind v = some k) (g1 : St)
    (hb : (execStmts c (n + 2) env.push [st]).run.run (iifeSt env k st g j) = (.error (.ret [w]), g1))
    (hd : g1.defers = [] :: g.defers) :
    (evalExpr c (n + 6) env (iife k st)).run.run g = (.ok (defaultVal w), { g1 with defers := g.defers }) := by
  rw [evalExpr_iife c n env k st g hio ht hl ho hkb, grun_bind,
    callBody0_ret c n env k hkb [st] { g with closures := g.closures.push (iifeClosure env k st) } j hj ht hl ho v w hw hwk g1 hb hd]
  rfl

/-- **An IIFE's panic**: its body's, with the body's list of deferred calls still empty. -/
theorem evalExpr_iife_panic (j : Nat) (hj : g.steps = j + 1) (pv : Val) (rt : Bool) (g1 : St)
    (hb : (execStmts c (n + 2) env.push [st]).run.run (iifeSt env k st g j) = (.error (.panic pv rt), g1))
    (hd : g1.defers = [] :: g.defers) :
    (evalExpr c (n + 6) env (iife k st)).run.run g = (.error (.panic pv rt), { g1 with defers := g.defers }) := by
  rw [evalExpr_iife c n env k st g hio ht hl ho hkb, grun_bind,
    callBody0_panic c n env k hkb [st] { g with closures := g.closures.push (iifeClosure env k st) } j hj ht hl ho pv rt g1 hb hd]
end

/-- **A call of a function the lowering calls**: galaspec's call against Go's. GoCore takes
    one step for it (in `callBody`, after the arguments); galaspec took one for the call
    node before the arguments, so GoCore's steps keep up. -/
theorem call_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (hK : 7 ≤ K) (ihE : ExprSim ds cx P K sg d)
    (ihB : BodySim ds cx P K sg d) (κ : String → Option Kind) (f : String) (args : List Spec.Expr) (k : Kind)
    (le : Expr) (hsf : (sg f).isSome = true) (hl : lowerC K sg κ (.call (.name f) args) = some (k, le)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.call (.name f) args)) s g ((Spec.eval ds (d + 1) (.call (.name f) args)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨hκ, ks, las, hsgf, hlas, rfl⟩ := lowerC_call K sg hsf hl
  rw [show isLitE (.call (.name f) args) = false by simp [isLitE]]
  obtain ⟨p, hpk, hobjs, hfun⟩ := hF.pkg
  obtain ⟨F, xks, ρ, lb, fi, hFl, hsig, hks, hlb, hobj⟩ := hfun f _ hsgf
  simp only [Prod.mk.injEq] at hks
  obtain ⟨rfl, hkρ⟩ := hks
  subst k
  obtain ⟨hnames, htys, hres⟩ := sigOf_facts hsig
  obtain ⟨hargsU, hargsL⟩ := lowerArgs_facts K sg κ _ args las hlas
  obtain ⟨m, rfl⟩ : ∃ m, N = m + 6 := ⟨N - 6, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k1 =>
  obtain ⟨hlocf, henvf⟩ := hi.closed f hκ
  have henvf := henvf (hF.noTmp f (by rw [hsgf]; rfl))
  have hglob := hi.globals f (Or.inl (by rw [hsgf]; rfl))
  have hresolve : Spec.resolve ds s.locals s.globals f = .func F := by
    simp [Spec.resolve, Spec.lookupVar, hlocf, hglob, hFl]
  rw [eval_call_run ds d k1 f args F s hs hresolve]
  have hpk' : cx.pkgs.get? env.pkg = some p := hi.pkg ▸ hpk
  rw [show m + 6 = (m + 5) + 1 from rfl, evalExpr_call, grun_bind,
    evalCall_fn cx env f p fi (lowerSigOf xks ρ) lb hpk' henvf hi.tenv hobj (m + 3), grun_bind]
  have hlenP : F.params.length = xks.length := by
    have := congrArg List.length hnames; simpa using this
  have hfa : ∀ s', (Spec.funcArgs ds d F args).run.run s' = (Spec.evalList ds d args).run.run s' := by
    intro s'
    rw [Spec.funcArgs.eq_def]
    refine bindArgs_pos ds d _ _ _ args hargsU (by simp [hargsL, hlenP]) (fun j hj => ?_) s'
    rw [htys]
    simp only [List.length_map] at hj
    exact ⟨kindName xks[j].2, by simp [List.getD_eq_getElem?_getD, hlenP ▸ hj]⟩
  rw [Spec.run_bind_eq, hfa]
  have hA := args_sim ds cx P K sg d ihE κ _ args las hlas { s with steps := k1 } g env hi
    (by show sg.S * k1 ≤ g.steps; spent_omega) (m + 3) (by rw [Nat.mul_succ] at hN; omega)
  rcases hra : (Spec.evalList ds d args).run.run { s with steps := k1 } with ⟨ra, sa⟩
  rw [hra] at hA
  have ht := ticked_of s k1 hs
  cases ra with
  | error e =>
    cases e with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hA
      rw [hg]
      exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hA.elim
    | _ => trivial
  | ok vs =>
  obtain ⟨ws, ga, hg, hkr, hsfa, hgfa, hspa⟩ := hA
  rw [hg]
  simp only
  rw [hi.pkg, callValue_fn cx P f p fi _ lb hpk hobj hF.notStd (m + 3) ws ga]
  obtain ⟨k2, hk2⟩ : ∃ k2, ga.steps = k2 + 1 := ⟨ga.steps - 1, by spent_omega⟩
  have hia := inv3_frame hi hsfa hgfa
  -- The callee's frame.
  have hlenV : vs.length = F.params.length := by rw [hlenP, krel_length hkr, List.length_map]
  have hnm := lowerFun_names hsig hlb
  have hfr := frameRel_params xks F.params vs ws (fun _ => none) { sa.toCore with locals := [] }
    (calleeEnv P fi).push { ga with steps := k2 } hnames hkr (fun x hx => (hnm x hx).1)
    ⟨fun _ _ h => (by cases h), fun x _ => ⟨rfl, by simp [calleeEnv, Env.push, Env.lookup, List.findSome?]⟩⟩
  have hzip : ∀ a ∈ (xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws,
      a.1.1 ≠ "_" ∧ a.1.1 ≠ "true" ∧ a.1.1 ≠ "false" := by
    intro a ha
    have := (List.of_mem_zip ha).1
    simp only [List.mem_map] at this
    obtain ⟨xk, hxk, he⟩ := this
    rw [← he]
    exact hnm xk.1 (List.mem_map_of_mem hxk)
  obtain ⟨hepkg, hetenv, hepre⟩ := params_env _ ((calleeEnv P fi).push, { ga with steps := k2 }) cx hzip
    (predeclared_callee cx P fi p hpk hobjs)
  obtain ⟨hpst, hpsteps⟩ := params_st ((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws)
    ((calleeEnv P fi).push, { ga with steps := k2 })
  have hgac : GFrame ga { ga with steps := k2 } := gframe_refl' ga k2 (by omega)
  have hpst' := gframe_trans hgac hpst
  have hic : Inv3 cx P sg (paramKinds xks) { sa with locals := specFrame F.params vs }.toCore
      { (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).2 with defers := [] :: ga.defers }
      (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).1 := by
    refine ⟨⟨hfr.1, ?_, hepre⟩, hepkg, hetenv, fun x hx => ⟨(hfr.2 x hx).1, fun _ => (hfr.2 x hx).2⟩, ?_,
      by have := hpst'.2.2.2.1; have := hia.sync; simp only [paramsBound] at this ⊢; omega,
      fun S fs h => (params_importOf cx "std" _ _).trans ((importOf_push cx _ "std").trans
        (hF.std S fs h p f fi _ _ _ hpk hobj)),
      fun hm => (params_importOf cx "fmt" _ _).trans ((importOf_push cx _ "fmt").trans
        ((hF.fmt hm).2 p f fi _ _ _ hpk hobj))⟩
    · show sa.out = (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).2.out
      rw [paramsBound, gframe_out hpst']; exact hia.inv.out
    · intro x hx; exact hia.globals x hx
  have hpc : ParamCells ga.cells.size xks (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).1
      { (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).2 with defers := [] :: ga.defers } :=
    params_cells xks ws (fun _ => none) _ { ga with steps := k2 } ga.cells.size
      (argsRel_length (argsRel_of_krel (sigOf_kindP hF hsig).1 hkr)) (fun x hx => (hnm x hx).1) hia.sync (Nat.le_refl _) (sigOf_kindP hF hsig).1
      ⟨fun _ _ h => absurd h (by simp), fun _ _ _ _ _ h => absurd h (by simp)⟩
  have hB := ihB f F xks ρ lb hFl hsig hlb { sa with locals := specFrame F.params vs } _ _ ga.cells.size hic
    (by show sg.S * sa.steps ≤ _; simp only [paramsBound]; rw [hpsteps]; spent_omega)
    hpc (m + 2) (by rw [Nat.mul_succ] at hN; omega)
  have hnames' := nameOwner_kinds cx P fi p hpk hobjs
  have hstSteps : ((xks.map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws).foldl
      (fun s a => paramStep a s) ((calleeEnv P fi).push, { ga with steps := k2 }) =
      paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 } := rfl
  rcases hrb : (Spec.eval ds d F.body).run.run { sa with locals := specFrame F.params vs } with ⟨rb, t⟩
  rw [hrb] at hB
  -- What galaspec's call gives, from its body's result.
  have hcall : ∀ r t', r ≠ .ok .unit → (Spec.runIn ds d (specFrame F.params vs) F.body).run.run sa = (r, t') →
      (Spec.callFunc ds d F vs).run.run sa = (r, t') := fun r t' hr hrun =>
    callFunc_run ds d F vs sa (params_typed hsig (sigOf_specK hF hsig).1) ρ (sigOf_specK hF hsig).2 hres hlenV r t' hrun hr
  -- Both sides return a value: the call's result.
  have hok : ∀ v, RetOKP sg.S ga.cells.size ρ { sa with locals := specFrame F.params vs }
      { (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).2 with defers := [] :: ga.defers } v t
      ((execStmts cx (m + 2) (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).1 lb).run.run
        { (paramsBound xks ws (calleeEnv P fi).push { ga with steps := k2 }).2 with defers := [] :: ga.defers }) →
      (Spec.runIn ds d (specFrame F.params vs) F.body).run.run sa = (.ok v, { t with locals := sa.locals }) →
      ERes3 sg.S ρ false s g ((Spec.callFunc ds d F vs).run.run sa)
        ((do Val.single (← callBody cx (m + 3) (calleeEnv P fi) (lowerSigOf xks ρ) (some lb) none ws false)).run.run ga) := by
    intro v hret hrun
    obtain ⟨w, g1, hgo, hvw, hheap, hglob', hout', hgf1, hsp1⟩ := hret
    have hv1 : v ≠ .unit := kv_not_unit hvw
    rw [hcall (.ok v) _ (fun h => hv1 (by cases h; rfl)) hrun]
    rw [grun_bind, callBody_ret cx m P fi xks ρ (sigOf_kindP hF hsig).2 lb ws ga k2 hk2 (argsRel_of_krel (sigOf_kindP hF hsig).1 hkr) hnames' v w hvw g1
      hgo (by rw [gframeP_defers hgf1])]
    obtain ⟨hvd, hnu, -, -⟩ := kv_default hvw
    refine ⟨defaultVal w, { g1 with defers := ga.defers }, rfl, hvd, fun _ => hnu, ?_, ?_, ?_⟩
    · obtain ⟨hl1, hg1, ho1⟩ := sframe_parts hsfa
      exact sframe_mk (pre_trans hsfa.1 hheap) hl1 (hglob'.trans hg1) (hout'.trans ho1)
    · exact gframe_trans hgfa (call_frameP [] hpst' hgf1)
    · simp only [SpentN] at hspa hsp1 ⊢
      simp only [paramsBound] at hsp1
      rw [hpsteps] at hsp1
      spent_omega
  cases rb with
  | ok v =>
    have h := hok v hB (by rw [runIn_res, hrb])
    rw [grun_bind] at h
    simp only [calleeEnv] at h
    exact h
  | error e =>
    cases e with
    | ret v =>
      have h := hok v hB (by rw [runIn_res, hrb])
      rw [grun_bind] at h
      simp only [calleeEnv] at h
      exact h
    | panic pc msg =>
      obtain ⟨pv, g1, hgo, hp, ho, hgf1⟩ := hB
      have hcb := callBody_panic cx m P fi xks ρ (sigOf_kindP hF hsig).2 lb ws ga k2 hk2 (argsRel_of_krel (sigOf_kindP hF hsig).1 hkr) hnames' pv true g1 hgo
          (by rw [gframeP_defers hgf1])
      simp only [calleeEnv] at hcb
      rw [hcall (.error (.panic pc msg)) _ (fun h => nomatch h) (by rw [runIn_res, hrb]), hcb]
      refine panOK_tick ht ⟨pv, _, rfl, hp, ?_, gframe_trans hgfa (call_frameP [] hpst' hgf1)⟩
      rw [ho]; exact (sframe_parts hsfa).2.2
    | fuel =>
      rw [hcall (.error .fuel) _ (fun h => nomatch h) (by rw [runIn_res, hrb])]
      trivial
    | stuck m' =>
      rw [hcall (.error (.stuck m')) _ (fun h => nomatch h) (by rw [runIn_res, hrb])]
      trivial
    | unsupported a b =>
      rw [hcall (.error (.unsupported a b)) _ (fun h => nomatch h) (by rw [runIn_res, hrb])]
      trivial

end CallSim

/-! ## Expressions, assembled -/

/-! ## Statements with calls -/

section Stmts
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- A statement, at galaspec depth `d` and GoCore depth from `K * d` on. -/
def StmtSim (d : Nat) : Prop :=
  ∀ ρ κ st κ' l, lowerS3 K sg ρ κ st = some (κ', l) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d ≤ N →
      ResL3 cx P sg ρ κ' s g ((Spec.eval ds d st).run.run s) ((execStmt cx N env l).run.run g)

/-- A statement list, from `K * d + 1` on. -/
def ListSim3 (d : Nat) : Prop :=
  ∀ ρ κ ss κ' ls, lowerSs3 K sg ρ κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 1 ≤ N →
      ResL3 cx P sg ρ κ' s g ((Spec.evalBlock ds d ss).run.run s) ((execStmts cx N env ls).run.run g)

/-- A block, from `K * (d - 1) + 2` on. -/
def BlockSim3 (d : Nat) : Prop :=
  ∀ ρ κ ss κ' ls, lowerSs3 K sg ρ κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 2 ≤ N + K →
      ResU3 sg.S ρ (fun _ => True) s g ((Spec.eval ds d (.block ss)).run.run s) ((execBlock cx N env ls).run.run g)

theorem inv3_push {κ : String → Option Kind} {c : Spec.Core} {g : St} {env : Env}
    (h : Inv3 cx P sg κ c g env) : Inv3 cx P sg κ c g env.push :=
  ⟨inv_push h.inv, h.pkg, h.tenv, fun x hx => by rw [Env.lookup_push]; exact h.closed x hx, h.globals, h.sync,
  fun S fs hs => (importOf_push cx env "std").trans (h.std S fs hs),
  fun hm => (importOf_push cx env "fmt").trans (h.fmt hm)⟩

theorem retOK_trans {ρ : Option Kind} {s s₁ : Spec.St} {g g₁ : St} (hh : Pre s.heap s₁.heap) (hgl : s₁.globals = s.globals)
    (ho : s₁.out = s.out) (hg : GFrame g g₁) (hsp : Spent sf s s₁ g g₁) {v s' r}
    (h : RetOK sf ρ s₁ g₁ v s' r) : RetOK sf (α := α) ρ s g v s' r := by
  obtain ⟨w, g', hr, hv, hh', hgl', ho', hg', hsp'⟩ := h
  exact ⟨w, g', hr, hv, pre_trans hh hh', hgl'.trans hgl, ho'.trans ho, gframe_trans hg hg',
    spentN_trans hsp hsp'⟩

theorem panOK_trans {s s₁ : Spec.St} {g g₁ : St} (ho : s₁.out = s.out) (hg : GFrame g g₁) {pc m s'} {r : Except Stop α × St}
    (h : PanOK s₁ g₁ pc m s' r) : PanOK s g pc m s' r := by
  obtain ⟨pv, g', hr, hp, ho', hg'⟩ := h
  exact ⟨pv, g', hr, hp, ho'.trans ho, gframe_trans hg hg'⟩

theorem blockSim_zero : BlockSim3 ds cx P K sg 0 := by
  intro ρ κ ss κ' ls _ s g env _ _ N _
  rw [eval_zero]; trivial

/-- **A block**, from the statement lists one level down. -/
theorem blockSim_succ (d : Nat) (ihL : ListSim3 ds cx P K sg d) : BlockSim3 ds cx P K sg (d + 1) := by
  intro ρ κ ss κ' ls hl s g env hi hsg N hN
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k =>
  have ht := ticked_of s k hs
  rw [eval_block_run, tick_succ s k hs]
  simp only
  rw [execBlock_run]
  have h := ihL ρ κ ss κ' ls hl { s with steps := k } g env.push (inv3_push cx P sg hi)
    (by show sg.S * k ≤ g.steps; spent_omega) n (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.evalBlock ds d ss).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at h
  cases r with
  | error e =>
    cases e with
    | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h; rw [hg]; exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret v =>
      obtain ⟨w, g', hg, rest⟩ := h; rw [hg]; exact retOK_tick ht ⟨w, g', rfl, rest⟩
    | _ => trivial
  | ok v =>
    obtain ⟨env', g', hg, hinv, hh, hgl, ⟨pre, hl'⟩, hgf, hsp⟩ := h
    rw [hg]
    refine ⟨(), g', rfl, trivial, sframe_mk hh ?_ hgl ?_, hgf, ?_⟩
    · show Spec.exitScope t.locals s.locals.length = s.locals
      rw [hl']; simp [Spec.exitScope]
    · show t.out = s.out
      rw [hinv.inv.out, gframe_out hgf]; exact hi.inv.out.symm
    · spent_omega

/-- A list, from its statements. -/
theorem resL3_after {ρ : Option Kind} {κ' : String → Option Kind} {s t : Spec.St} {g g₁ : St}
    (hh : Pre s.heap t.heap) (hgl : t.globals = s.globals) (ho : t.out = s.out) (hg : GFrame g g₁)
    (hsp : Spent sg.S s t g g₁) {pre : List (String × Spec.Binding)} (hl : t.locals = pre ++ s.locals)
    {sr : Except Spec.Stop Spec.Val × Spec.St} {r : Except Stop Env × St}
    (h : ResL3 cx P sg ρ κ' t g₁ sr r) : ResL3 cx P sg ρ κ' s g sr r := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOK_trans ho hg h
    | ret => exact retOK_trans hh hgl ho hg hsp h
    | _ => trivial
  · obtain ⟨env', g', hr, hinv, hh', hgl', ⟨pre', hl'⟩, hg', hsp'⟩ := h
    exact ⟨env', g', hr, hinv, pre_trans hh hh', hgl'.trans hgl, ⟨pre' ++ pre, by rw [hl', hl]; simp⟩,
      gframe_trans hg hg', spent_trans hsp hsp'⟩

theorem listSim_of (d : Nat) (ihS : StmtSim ds cx P K sg d) : ListSim3 ds cx P K sg d := by
  intro ρ κ ss
  induction ss generalizing κ with
  | nil =>
    intro κ' ls hl s g env hi hsg N hN
    simp only [lowerSs3, Option.some.injEq, Prod.mk.injEq] at hl
    obtain ⟨rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
    rw [evalBlock_nil, execStmts_nil]
    exact ⟨env, g, rfl, hi, pre_refl _, rfl, ⟨[], rfl⟩, gframe_refl g, by simp only [Spent]; omega⟩
  | cons st rest ihl =>
    intro κ' ls hl s g env hi hsg N hN
    simp only [lowerSs3, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq, Prod.mk.injEq] at hl
    obtain ⟨⟨κ₁, l⟩, hst, ⟨κ₂, ls'⟩, hrest, rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
    have hs := ihS ρ κ st κ₁ l hst s g env hi hsg n (by omega)
    rw [execStmts_cons]
    have hstep : ∀ t, (Spec.eval ds d st).run.run s = t → ∀ (r' : Except Stop Env × St),
        (execStmt cx n env l).run.run g = r' →
        ResL3 cx P sg ρ κ₂ s g (match t with
          | (.ok _, t') => (Spec.evalBlock ds d rest).run.run t'
          | (.error er, t') => (.error er, t'))
          (match r' with
          | (.ok env', g') => (execStmts cx (n + 1) env' ls').run.run g'
          | (.error e, g') => (.error e, g')) := by
      intro t ht r' hr'
      rw [ht] at hs; rw [hr'] at hs
      rcases t with ⟨rt, t⟩
      cases rt with
      | error e =>
        cases e with
        | panic => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hs; subst hg; exact ⟨pv, g', rfl, hp, ho, hgf⟩
        | ret v => obtain ⟨w, g', hg, rest'⟩ := hs; subst hg; exact ⟨w, g', rfl, rest'⟩
        | _ => trivial
      | ok v =>
        obtain ⟨env', g', hg, hinv, hh, hgl, ⟨pre, hl'⟩, hgf, hsp⟩ := hs
        subst hg
        have ho : t.out = s.out := by rw [hinv.inv.out, gframe_out hgf]; exact hi.inv.out.symm
        exact resL3_after cx P sg hh hgl ho hgf hsp hl'
          (ihl κ₁ κ₂ ls' hrest t g' env' hinv (spent_le hsp hsg) (n + 1) hN)
    cases rest with
    | nil =>
      simp only [lowerSs3, Option.some.injEq, Prod.mk.injEq] at hrest
      obtain ⟨rfl, rfl⟩ := hrest
      rw [evalBlock_one]
      have := hstep _ rfl _ rfl
      rcases hrt : (Spec.eval ds d st).run.run s with ⟨rt, t⟩
      rw [hrt] at this
      rcases hrg : (execStmt cx n env l).run.run g with ⟨rg, g'⟩
      rw [hrg] at this
      cases rt with
      | error e => cases rg <;> exact this
      | ok v =>
        cases rg with
        | error e =>
          simp only at this
          rw [evalBlock_nil] at this
          obtain ⟨_, _, h, _⟩ := this
          cases h
        | ok env' =>
          simp only at this
          rw [evalBlock_nil, execStmts_nil] at this
          exact this
    | cons st' rest' =>
      rw [evalBlock_cons]
      exact hstep _ rfl _ rfl

end Stmts

section Stmts2
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- After `val x = e` or `var x = e`: the state relation with `x` of kind `k`. -/
theorem inv3_decl {κ : String → Option Kind} {t : Spec.St} {g : St} {env : Env}
    (hi : Inv3 cx P sg κ t.toCore g env) (m : Spec.Mut) (x : String) (hx_ : x ≠ "_") (hxt : x ≠ "true")
    (hxf : x ≠ "false") (v : Spec.Val) (w : Val) (k : Kind) (hvw : KV k v w) :
    Inv3 cx P sg (upd κ x k) (declSt m x v t).toCore (declG w g) (env.bind x g.cells.size) := by
  obtain ⟨b, hloc, hbv, hout, hheap⟩ := declSt_facts m x v t hx_ (kv_not_ref hvw)
  obtain ⟨hvd, hnu, hnb, hns⟩ := kv_default hvw
  have hglob : (declSt m x v t).globals = t.globals := by cases m <;> rfl
  refine ⟨⟨?_, ?_, predeclared_bind hi.inv.pre x _ hx_ hxt hxf⟩, (env_bind_parts env x _).1.trans hi.pkg,
    (env_bind_parts env x _).2.trans hi.tenv, ?_, ?_, by simp [declG, hi.sync],
    fun S fs hs => (importOf_bind cx env x _ "std").trans (hi.std S fs hs),
    fun hm => (importOf_bind cx env x _ "fmt").trans (hi.fmt hm)⟩
  · intro y k' hk'
    unfold upd at hk'
    by_cases hyx : y = x
    · subst hyx
      simp only [ite_true, Option.some.injEq] at hk'
      subst hk'
      refine ⟨b, g.cells.size, v, defaultVal w, ?_, hbv, ?_, ?_, hvd, hnu, hnb, hns⟩
      · show Spec.lookup (declSt m y v t).locals y = some b
        rw [hloc]; simp [Spec.lookup]
      · rw [Env.lookup_bind _ _ _ _ hx_]; simp
      · simp [declG]
    · simp only [hyx, ite_false] at hk'
      obtain ⟨b', cell, v', w', hb', hv', hcell, hw', rest⟩ := hi.inv.loc y k' hk'
      refine ⟨b', cell, v', w', ?_, bval_mono hheap hv', ?_, pre_get (pre_push _ _) hw', rest⟩
      · show Spec.lookup (declSt m x v t).locals y = some b'
        rw [hloc]; simp only [Spec.lookup, Ne.symm hyx, ite_false]; exact hb'
      · rw [Env.lookup_bind _ _ _ _ hx_]; simp only [hyx, ite_false]; exact hcell
  · show (declSt m x v t).out = g.out
    rw [hout]; exact hi.inv.out
  · intro y hy
    unfold upd at hy
    by_cases hyx : y = x
    · simp [hyx] at hy
    · simp only [hyx, ite_false] at hy
      obtain ⟨h1, h2⟩ := hi.closed y hy
      refine ⟨?_, fun ht => ?_⟩
      · show Spec.lookup (declSt m x v t).locals y = none
        rw [hloc]; simp only [Spec.lookup, Ne.symm hyx, ite_false]; exact h1
      · rw [Env.lookup_bind _ _ _ _ hx_]; simp only [hyx, ite_false]; exact h2 ht
  · intro f hf
    show Spec.lookup (declSt m x v t).globals f = none
    rw [hglob]; exact hi.globals f hf

/-- **A declaration**, its expression one level down. -/
theorem decl_sim3 (d : Nat) (ihE : ExprSim ds cx P K sg d) (hK : 3 ≤ K) (ρ : Option Kind) (κ κ' : String → Option Kind)
    (m : Spec.Mut) (x : String) (e : Spec.Expr) (l : Stmt)
    (hl : lowerS3 K sg ρ κ (.decl m [x] false none [e]) = some (κ', l)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ResL3 cx P sg ρ κ' s g ((Spec.eval ds (d + 1) (.decl m [x] false none [e])).run.run s)
      ((execStmt cx N env l).run.run g) := by
  simp only [lowerS3] at hl
  split at hl
  · cases hl
  rename_i hxs
  simp only [not_or] at hxs
  obtain ⟨hx_, hxt, hxf⟩ := hxs
  simp only [Option.map_eq_some_iff, Prod.mk.injEq] at hl
  obtain ⟨⟨k, le⟩, hle, rfl, rfl⟩ := hl
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 3 := ⟨N - 3, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  have ht := ticked_of s k' hs
  rw [eval_decl_run ds d k' m x e s hs]
  have hE := ihE κ e k le hle { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) (n + 1)
    (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.eval ds d e).run.run { s with steps := k' } with ⟨r, t⟩
  rw [hr] at hE
  cases r with
  | error er =>
    cases er with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
      rw [execStmt_decl_err cx n env x le g g' _ hg]
      exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hE.elim
    | _ => trivial
  | ok v =>
    obtain ⟨w, g', hg, hvw, -, hsf, hgf, hsp⟩ := hE
    rw [execStmt_decl_ok cx n env x le g g' w hg (kv_results hvw)]
    have hit := inv3_frame hi hsf hgf
    obtain ⟨b, hloc, -, hout, hheap⟩ := declSt_facts m x v t hx_ (kv_not_ref hvw)
    obtain ⟨hl1, hg1, -⟩ := sframe_parts hsf
    refine ⟨_, _, rfl, inv3_decl cx P sg hit m x hx_ hxt hxf v w k hvw, pre_trans hsf.1 hheap, ?_,
      ⟨[(x, b)], by rw [hloc]; exact congrArg _ hl1⟩, gframe_trans hgf (gframe_push _ _ _), ?_⟩
    · show (declSt m x v t).globals = s.globals
      cases m <;> exact hg1
    · have : (declSt m x v t).steps = t.steps := by cases m <;> rfl
      simp only [Spent, SpentN] at hsp ⊢; simp only [declG] at *; rw [this]; simp at hsp ⊢; spent_omega

/-- **`return e`**, its expression one level down. -/
theorem ret_sim3 (d : Nat) (ihE : ExprSim ds cx P K sg d) (hK : 3 ≤ K) (ρ : Option Kind) (κ κ' : String → Option Kind)
    (x : Spec.Expr) (l : Stmt) (hl : lowerS3 K sg ρ κ (.ret (some x)) = some (κ', l)) (s : Spec.St) (g : St)
    (env : Env) (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ResL3 cx P sg ρ κ' s g ((Spec.eval ds (d + 1) (.ret (some x))).run.run s)
      ((execStmt cx N env l).run.run g) := by
  simp only [lowerS3] at hl
  split at hl
  · rename_i k le hle
    split at hl
    · rename_i hk
      subst hk
      simp only [Option.some.injEq, Prod.mk.injEq] at hl
      obtain ⟨rfl, rfl⟩ := hl
      obtain ⟨n, rfl⟩ : ∃ n, N = n + 3 := ⟨N - 3, by rw [Nat.mul_succ] at hN; omega⟩
      cases hs : s.steps with
      | zero => rw [eval_fuel _ _ _ _ hs]; trivial
      | succ k' =>
      have ht := ticked_of s k' hs
      rw [eval_ret_run ds d k' x s hs, execStmt_ret]
      have hE := ihE κ x k le hle { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) (n + 1)
        (by rw [Nat.mul_succ] at hN; omega)
      rcases hr : (Spec.eval ds d x).run.run { s with steps := k' } with ⟨r, t⟩
      rw [hr] at hE
      cases r with
      | error er =>
        cases er with
        | panic pc msg =>
          obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
          rw [hg]; exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
        | ret => exact hE.elim
        | _ => trivial
      | ok v =>
        obtain ⟨w, g', hg, hvw, -, hsf, hgf, hsp⟩ := hE
        rw [hg]
        simp only
        rw [kv_results hvw]
        obtain ⟨hl1, hg1, ho1⟩ := sframe_parts hsf
        exact retOK_tick ht ⟨w, g', rfl, ⟨_, rfl, hvw⟩, hsf.1, hg1, ho1, hgf, hsp⟩
    · cases hl
  · cases hl

end Stmts2

section Stmts3
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- An `if`, at galaspec depth `d` and GoCore depth from `K * d` on: galaspec's locals are
    as they were after it. -/
def IfSim3 (d : Nat) : Prop :=
  ∀ ρ κ c a els κ' l, lowerS3 K sg ρ κ (.ifStmt c a els) = some (κ', l) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d ≤ N →
      ResU3 sg.S ρ (· = env) s g ((Spec.eval ds d (.ifStmt c a els)).run.run s) ((execStmt cx N env l).run.run g)

theorem resU3_withEnv {ρ : Option Kind} {Q : α → Prop} {s : Spec.St} {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop α × St} (env : Env) (h : ResU3 sf ρ Q s g sr r) : ResU3 sf ρ (· = env) s g sr (withEnv env r) := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => obtain ⟨pv, g', rfl, rest⟩ := h; exact ⟨pv, g', rfl, rest⟩
    | ret => obtain ⟨w, g', rfl, rest⟩ := h; exact ⟨w, g', rfl, rest⟩
    | _ => trivial
  · obtain ⟨a, g', rfl, -, rest⟩ := h
    exact ⟨env, g', rfl, rfl, rest⟩

theorem resU3_after {ρ : Option Kind} {Q : α → Prop} {s t : Spec.St} {g g₁ : St} (hsf : SFrame s.toCore t.toCore)
    (hg : GFrame g g₁) (hsp : Spent sf s t g g₁) {sr : Except Spec.Stop Spec.Val × Spec.St} {r : Except Stop α × St}
    (h : ResU3 sf ρ Q t g₁ sr r) : ResU3 sf ρ Q s g sr r := by
  obtain ⟨-, hgl, ho⟩ := sframe_parts hsf
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOK_trans ho hg h
    | ret => exact retOK_trans hsf.1 hgl ho hg hsp h
    | _ => trivial
  · obtain ⟨a, g', hr, hq, hsf', hg', hsp'⟩ := h
    exact ⟨a, g', hr, hq, sframe_trans hsf hsf', gframe_trans hg hg', spent_trans hsp hsp'⟩

theorem resL3_of_resU3 {ρ : Option Kind} {κ : String → Option Kind} {s : Spec.St} {g : St} {env : Env}
    (hi : Inv3 cx P sg κ s.toCore g env) {sr : Except Spec.Stop Spec.Val × Spec.St} {r : Except Stop Env × St}
    (h : ResU3 sg.S ρ (· = env) s g sr r) : ResL3 cx P sg ρ κ s g sr r := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e <;> first | trivial | exact h
  · obtain ⟨a, g', hr, rfl, hsf, hg, hsp⟩ := h
    obtain ⟨hl, hgl, -⟩ := sframe_parts hsf
    exact ⟨a, g', hr, inv3_frame hi hsf hg, hsf.1, hgl, ⟨[], by simp [hl]⟩, hg, hsp⟩

theorem lowerS3_if {ρ : Option Kind} {κ κ' : String → Option Kind} {c a : Spec.Expr} {els : Option Spec.Expr} {l : Stmt}
    (h : lowerS3 K sg ρ κ (.ifStmt c a els) = some (κ', l)) :
    κ' = κ ∧ ∃ as lc κ₁ la le, a = .block as ∧ lowerC K sg κ c = some (.bool, lc) ∧
      lowerSs3 K sg ρ κ as = some (κ₁, la) ∧ lowerElse3 K sg ρ κ els = some le ∧ l = .if_ none lc la le := by
  cases a with
  | block as =>
    simp only [lowerS3] at h
    split at h
    · rename_i lc κ₁ la le hc ha he
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      exact ⟨rfl, as, lc, κ₁, la, le, rfl, hc, ha, he, rfl⟩
    · cases h
  | _ => simp [lowerS3] at h

theorem ifSim_zero : IfSim3 ds cx P K sg 0 := by
  intro ρ κ c a els κ' l _ s g env _ _ N _
  rw [eval_zero]; trivial

/-- **An `if`**, its condition and branches one level down. -/
theorem ifSim_succ (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihB : BlockSim3 ds cx P K sg d)
    (ihI : IfSim3 ds cx P K sg d) (hK : 3 ≤ K) : IfSim3 ds cx P K sg (d + 1) := by
  intro ρ κ c a els κ' l hl s g env hi hsg N hN
  obtain ⟨rfl, as, lc, κ₁, la, le, rfl, hlc, hla, hle, rfl⟩ := lowerS3_if K sg hl
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 2 := ⟨N - 2, by rw [Nat.mul_succ] at hN; omega⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k =>
  have ht := ticked_of s k hs
  have hip := inv3_push cx P sg hi
  have hE := ihE κ' c .bool lc hlc { s with steps := k } g env.push hip (by show sg.S * k ≤ g.steps; spent_omega) (n + 1)
    (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.eval ds d c).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at hE
  cases r with
  | error er =>
    rw [eval_ifStmt_err ds d k c _ els s t er hs hr]
    cases er with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
      rw [execStmt_if_err cx n env lc la le g g' _ hg]
      exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hE.elim
    | _ => trivial
  | ok v =>
  obtain ⟨w, g', hg, hKV_hvw, -, hsf, hgf, hsp⟩ := hE
  obtain ⟨hvw, hkv⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvw
  obtain ⟨b, ty, rfl, rfl, -⟩ := vrel_bool hvw hkv
  have hsf' : SFrame s.toCore t.toCore := hsf
  have hsp' : Spent sg.S s t g g' := by spent_omega
  have hit : Inv3 cx P sg κ' t.toCore g' env.push := inv3_frame hip hsf hgf
  have hstg : sg.S * t.steps ≤ g'.steps := spent_le hsp.weak (by show sg.S * k ≤ g.steps; spent_omega)
  cases els with
  | none =>
    simp only [lowerElse3, Option.some.injEq] at hle
    subst hle
    rw [eval_ifStmt_none ds d k c (.block as) b s t hs hr]
    cases b with
    | true =>
      rw [execStmt_if_true cx n env lc la none g g' ty hg]
      simp only [ite_true]
      have hb := ihB ρ κ' as κ₁ la hla t g' env.push hit hstg (n + 1) (by rw [Nat.mul_succ] at hN; omega)
      refine resU3_after hsf' hgf hsp' ?_
      rcases hrb : (Spec.eval ds d (.block as)).run.run t with ⟨rb, tb⟩
      rw [hrb] at hb
      have := resU3_withEnv env hb
      cases rb with
      | ok => exact this
      | error e => exact this
    | false =>
      rw [execStmt_if_false cx n env lc la none g g' ty hg]
      simp only [Bool.false_eq_true, ite_false]
      exact ⟨env, g', rfl, rfl, hsf', hgf, hsp'⟩
  | some e =>
    rw [eval_ifStmt_some ds d k c (.block as) e b s t hs hr]
    refine resU3_after hsf' hgf hsp' ?_
    cases b with
    | true =>
      rw [execStmt_if_true cx n env lc la _ g g' ty hg]
      exact resU3_withEnv env (ihB ρ κ' as κ₁ la hla t g' env.push hit hstg (n + 1)
        (by rw [Nat.mul_succ] at hN; omega))
    | false =>
      rw [execStmt_if_false cx n env lc la _ g g' ty hg]
      simp only [Bool.false_eq_true, ite_false]
      match e, hle with
      | .block bs, hle =>
        simp only [lowerElse3, Option.map_eq_some_iff] at hle
        obtain ⟨⟨κ₂, lb⟩, hlb, rfl⟩ := hle
        simp only
        rw [execStmt_block, withEnv_withEnv]
        exact resU3_withEnv env (ihB ρ κ' bs κ₂ lb hlb t g' env.push hit hstg n
          (by rw [Nat.mul_succ] at hN; omega))
      | .ifStmt c₂ a₂ els₂, hle =>
        simp only [lowerElse3, Option.map_eq_some_iff] at hle
        obtain ⟨⟨κ₂, l₂⟩, hl₂, rfl⟩ := hle
        simp only
        exact resU3_withEnv env (ihI ρ κ' c₂ a₂ els₂ κ₂ l₂ hl₂ t g' env.push hit hstg (n + 1)
          (by rw [Nat.mul_succ] at hN; omega))
      | .lit _, hle | .name _, hle | .unary .., hle | .binary .., hle | .call .., hle
      | .select .., hle | .paren _, hle | .tuple _, hle | .ifExpr .., hle | .mtch .., hle
      | .ret _, hle | .assign .., hle | .incdec .., hle | .decl .., hle | .interp _, hle
      | .lambda .., hle | .named .., hle | .unsupported _, hle => simp [lowerElse3] at hle

theorem stmtSim_zero : StmtSim ds cx P K sg 0 := by
  intro ρ κ st κ' l _ s g env _ _ N _
  rw [eval_zero]; trivial

/-- **A statement** at depth `d + 1`. -/
theorem stmtSim_succ (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihB : BlockSim3 ds cx P K sg (d + 1))
    (ihI : IfSim3 ds cx P K sg (d + 1)) (hK : 3 ≤ K) : StmtSim ds cx P K sg (d + 1) := by
  intro ρ κ st κ' l hl s g env hi hsg N hN
  match st, hl with
  | .decl m [x] false none [e], hl => exact decl_sim3 ds cx P K sg d ihE hK ρ κ κ' m x e l hl s g env hi hsg N hN
  | .ret (some x), hl => exact ret_sim3 ds cx P K sg d ihE hK ρ κ κ' x l hl s g env hi hsg N hN
  | .block ss, hl =>
    simp only [lowerS3, Option.map_eq_some_iff, Prod.mk.injEq] at hl
    obtain ⟨⟨κ₁, lb⟩, hlb, rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
    rw [execStmt_block]
    exact resL3_of_resU3 cx P sg hi (resU3_withEnv env
      (ihB ρ κ ss κ₁ lb hlb s g env hi hsg n (by rw [Nat.mul_succ] at hN ⊢; omega)))
  | .ifStmt c a els, hl =>
    have hκ : κ' = κ := (lowerS3_if K sg hl).1
    subst hκ
    exact resL3_of_resU3 cx P sg hi (ihI ρ κ' c a els _ l hl s g env hi hsg N hN)
  | .decl _ [] _ _ _, hl | .decl _ (_ :: _ :: _) _ _ _, hl | .decl _ [_] true _ _, hl
  | .decl _ [_] false (some _) _, hl | .decl _ [_] false none [], hl
  | .decl _ [_] false none (_ :: _ :: _), hl | .ret none, hl
  | .lit _, hl | .name _, hl | .unary .., hl | .binary .., hl | .call .., hl | .select .., hl
  | .paren _, hl | .tuple _, hl | .ifExpr .., hl | .mtch .., hl | .assign .., hl
  | .incdec .., hl | .interp _, hl | .lambda .., hl | .named .., hl | .unsupported _, hl =>
    simp [lowerS3] at hl

end Stmts3

/-! ## Tails: a function's last value and an IIFE's arms -/

section Tails
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **A tail's results agree**: a value of kind `k` galaspec's code ends with is the value
    GoCore's `return`s, with galaspec's locals after it as `L` says; a `return` of galaspec,
    where returning is allowed (`r`), Go's `return`; or the same panic. -/
def ResT (sf : Nat) (L : Spec.Env → Spec.Env → Prop) (r : Option Kind) (k : Kind) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop α × St → Prop
  | (.ok v, s'), res => RetOK sf (some k) s g v s' res ∧ L s'.locals s.locals
  | (.error (.ret v), s'), res => RetOK sf r s g v s' res
  | (.error (.panic pc m), s'), res => PanOK s g pc m s' res
  | _, _ => True

/-- galaspec's locals extended. -/
def Ext (l l₀ : Spec.Env) : Prop := ∃ pre, l = pre ++ l₀

/-- A `return` where none is allowed never matches: a related value has a kind. -/
theorem retOK_none {s : Spec.St} {g : St} {v : Spec.Val} {s' : Spec.St} {r : Except Stop α × St}
    (h : RetOK sf none s g v s' r) : False := by
  obtain ⟨w, g', -, ⟨k, hk, -⟩, -⟩ := h
  cases hk

/-- The results of code whose GoCore run is passed on when it stops (`Y` is an error where
    `X` is). -/
theorem resT_err {L : Spec.Env → Spec.Env → Prop} {r : Option Kind} {k : Kind} {s : Spec.St} {g : St}
    {sr : Except Spec.Stop Spec.Val × Spec.St} {X : Except Stop α × St} {Y : Except Stop β × St}
    (hY : ∀ e g', X = (.error e, g') → Y = (.error e, g')) (h : ResT sf L r k s g sr X) : ResT sf L r k s g sr Y := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => obtain ⟨pv, g', hr, rest⟩ := h; exact ⟨pv, g', hY _ _ hr, rest⟩
    | ret => obtain ⟨w, g', hr, rest⟩ := h; exact ⟨w, g', hY _ _ hr, rest⟩
    | _ => trivial
  · obtain ⟨⟨w, g', hr, rest⟩, hl⟩ := h
    exact ⟨⟨w, g', hY _ _ hr, rest⟩, hl⟩

theorem resT_mono {L L' : Spec.Env → Spec.Env → Prop} (hL : ∀ a b, L a b → L' a b) {r : Option Kind} {k : Kind}
    {s : Spec.St} {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St} {X : Except Stop α × St}
    (h : ResT sf L r k s g sr X) : ResT sf L' r k s g sr X := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e; cases e <;> exact h
  · exact ⟨h.1, hL _ _ h.2⟩

theorem resT_tick {s₁ s : Spec.St} (ht : Ticked s₁ s) {L : Spec.Env → Spec.Env → Prop} {r : Option Kind} {k : Kind}
    {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St} {X : Except Stop α × St}
    (h : ResT sf L r k s₁ g sr X) : ResT sf L r k s g sr X := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOK_tick ht h
    | ret => exact retOK_tick ht h
    | _ => trivial
  · exact ⟨retOK_tick ht h.1, by rw [← show s₁.locals = s.locals from congrArg Spec.Core.locals ht.core]; exact h.2⟩

/-- From the state after a statement (locals extended, only cells added) to the one before. -/
theorem resT_after {r : Option Kind} {k : Kind} {s t : Spec.St} {g g₁ : St}
    (hh : Pre s.heap t.heap) (hgl : t.globals = s.globals) (ho : t.out = s.out) (hg : GFrame g g₁)
    (hsp : Spent sf s t g g₁) (hl : Ext t.locals s.locals) {sr : Except Spec.Stop Spec.Val × Spec.St}
    {X : Except Stop α × St} (h : ResT sf Ext r k t g₁ sr X) : ResT sf Ext r k s g sr X := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOK_trans ho hg h
    | ret => exact retOK_trans hh hgl ho hg hsp h
    | _ => trivial
  · obtain ⟨pre, hpre⟩ := hl
    obtain ⟨pre', hpre'⟩ := h.2
    exact ⟨retOK_trans hh hgl ho hg hsp h.1, ⟨pre' ++ pre, by rw [hpre', hpre]; simp⟩⟩

/-- A function body's tail, its `return`s of the result's kind: `body_correct`'s relation. -/
theorem resB_of_resT {L : Spec.Env → Spec.Env → Prop} {ρ : Kind} {s : Spec.St} {g : St}
    {sr : Except Spec.Stop Spec.Val × Spec.St} {X : Except Stop Env × St}
    (h : ResT sf L (some ρ) ρ s g sr X) : ResB sf ρ s g sr X := by
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e <;> first | trivial | exact h
  · exact h.1

/-- A tail, at galaspec depth `d` and GoCore depth from `K * d + 3` on: galaspec's locals
    as they were after it. -/
def TailSim (d : Nat) : Prop :=
  ∀ r κ e k ls, tailOf K sg r κ e = some (k, ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 3 ≤ N →
      ResT sg.S (· = ·) r k s g ((Spec.eval ds d e).run.run s) ((execStmts cx N env ls).run.run g)

/-- A block's elements as a tail, from `K * d + 3` on: galaspec's locals extended. -/
def TsSim (d : Nat) : Prop :=
  ∀ r κ ss k ls, lowerTs K sg r κ ss = some (k, ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps → ∀ N, K * d + 3 ≤ N →
      ResT sg.S Ext r k s g ((Spec.evalBlock ds d ss).run.run s) ((execStmts cx N env ls).run.run g)

/-- The `if` of a tail or an IIFE (`if (c) a else b`, or `if (c) { .. } else b`), at
    galaspec depth `d + 1` and GoCore depth from `K * d + 6` on; galaspec's step for the `if`
    already taken (`kk` steps left after it), which pays for an IIFE's call. -/
def IfTSim (d : Nat) : Prop :=
  ∀ r κ c a b k st, ifOf (lowerC K sg κ c) (tailOf K sg r κ a) (tailOf K sg r κ b) = some (k, st) →
    ∀ e, (e = .ifExpr c a b ∨ ∃ as, a = .block as ∧ e = .ifStmt c a (some b)) →
    ∀ (s : Spec.St) (kk : Nat) (g : St) (env : Env), s.steps = kk + 1 →
      Inv3 cx P sg κ s.toCore g env → sg.S * kk ≤ g.steps → ∀ N, K * d + 6 ≤ N →
        ResT sg.S (· = ·) r k { s with steps := kk } g ((Spec.eval ds (d + 1) e).run.run s)
          ((execStmt cx N env st).run.run g)

/-- **A tail `match`** (`lowerT`'s: `{ _subj := x; { arms } }`), at galaspec depth `d + 1`
    and GoCore depth from `K * (d + 1) + 3` on, galaspec's step for the `match` not yet taken. -/
def MatchTSim (d : Nat) : Prop :=
  ∀ r κ x arms k ls, lowerT K sg r κ (.mtch x arms) = some (k, ls) →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps →
      ∀ N, K * (d + 1) + 3 ≤ N →
        ResT sg.S (· = ·) r k s g ((Spec.eval ds (d + 1) (.mtch x arms)).run.run s)
          ((execStmts cx N env ls).run.run g)

/-- **A tail `match` on a subject of a base kind** (step 4c2b, `lowerT`'s
    `{ _subj := x; arms }`), at galaspec depth `d + 1`, galaspec's step for the `match` not yet
    taken. -/
def LitsTSim (d : Nat) : Prop :=
  ∀ r κ x arms kb lx ch k, lowerC K sg κ x = some (kb, lx) → kb.base = true → κ subjName = none →
    matchK arms.length ≤ K → lowerLits K sg r κ kb (litCov arms) arms = some (k, ch) →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps →
      ∀ N, K * (d + 1) + 3 ≤ N →
        ResT sg.S (· = ·) r k s g ((Spec.eval ds (d + 1) (.mtch x arms)).run.run s)
          ((execStmts cx N env [.block (bindSubj (litUses arms) lx :: ch.stmts)]).run.run g)

theorem ifOf_some {rc : Option (Kind × Expr)} {ra rb : Option (Kind × List Stmt)} {k : Kind} {st : Stmt}
    (h : ifOf rc ra rb = some (k, st)) :
    ∃ lc ta tb, rc = some (.bool, lc) ∧ ra = some (k, ta) ∧ rb = some (k, tb) ∧ st = ifT lc ta tb := by
  unfold ifOf at h
  split at h
  · rename_i lc ka ta kb tb
    split at h
    · rename_i hk; subst hk
      simp only [Option.some.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl⟩ := h
      exact ⟨lc, ta, tb, rfl, rfl, rfl, rfl⟩
    · cases h
  · cases h

theorem eval_ifE_err (d kk : Nat) (c a b e : Spec.Expr) (he : e = .ifExpr c a b ∨ ∃ as, a = .block as ∧ e = .ifStmt c a (some b))
    (s t : Spec.St) (er : Spec.Stop) (hs : s.steps = kk + 1)
    (hc : (Spec.eval ds d c).run.run { s with steps := kk } = (.error er, t)) :
    (Spec.eval ds (d + 1) e).run.run s = (.error er, t) := by
  rcases he with rfl | ⟨as, rfl, rfl⟩
  · rw [Spec.eval.eq_def ds (d + 1) _]
    simp only [Spec.run_bind_eq, tick_succ s kk hs, hc]
  · exact eval_ifStmt_err ds d kk c _ _ s t er hs hc

theorem eval_ifE_ok (d kk : Nat) (c a b e : Spec.Expr) (he : e = .ifExpr c a b ∨ ∃ as, a = .block as ∧ e = .ifStmt c a (some b))
    (bv : Bool) (s t : Spec.St) (hs : s.steps = kk + 1)
    (hc : (Spec.eval ds d c).run.run { s with steps := kk } = (.ok (.bool bv), t)) :
    (Spec.eval ds (d + 1) e).run.run s = (Spec.eval ds d (if bv then a else b)).run.run t := by
  rcases he with rfl | ⟨as, rfl, rfl⟩
  · rw [Spec.eval.eq_def ds (d + 1) _]
    simp only [Spec.run_bind_eq, tick_succ s kk hs, hc]
    cases bv <;> rfl
  · exact eval_ifStmt_some ds d kk c _ _ bv s t hs hc

/-- A tail's arm, from after the condition to before the `if`. -/
theorem resT_arm {r : Option Kind} {k : Kind} {s t : Spec.St} {g g₁ : St} (hsf : SFrame s.toCore t.toCore)
    (hg : GFrame g g₁) (hsp : Spent sf s t g g₁) {sr : Except Spec.Stop Spec.Val × Spec.St}
    {X : Except Stop α × St} (h : ResT sf (· = ·) r k t g₁ sr X) : ResT sf (· = ·) r k s g sr X := by
  obtain ⟨hl, hgl, ho⟩ := sframe_parts hsf
  rcases sr with ⟨_ | v, s'⟩
  · rename_i e
    cases e with
    | panic => exact panOK_trans ho hg h
    | ret => exact retOK_trans hsf.1 hgl ho hg hsp h
    | _ => trivial
  · exact ⟨retOK_trans hsf.1 hgl ho hg hsp h.1, h.2.trans hl⟩

theorem ifTSim_of (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihT : TailSim ds cx P K sg d) :
    IfTSim ds cx P K sg d := by
  intro r κ c a b k st hif e he s kk g env hs hi hsg N hN
  obtain ⟨lc, ta, tb, hlc, hta, htb, rfl⟩ := ifOf_some hif
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 4 := ⟨N - 4, by omega⟩
  have hip := inv3_push cx P sg hi
  have hE := ihE κ c .bool lc hlc { s with steps := kk } g env.push hip hsg (n + 3) (by omega)
  rcases hr : (Spec.eval ds d c).run.run { s with steps := kk } with ⟨rc, t⟩
  rw [hr] at hE
  cases rc with
  | error er =>
    rw [eval_ifE_err ds d kk c a b e he s t er hs hr]
    cases er with
    | panic pc msg =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
      rw [ifT, execStmt_if_err cx (n + 2) env lc ta _ g g' _ hg]
      exact ⟨pv, g', rfl, hp, ho, hgf⟩
    | ret => exact hE.elim
    | _ => trivial
  | ok v =>
  obtain ⟨w, g', hg, hKV_hvw, -, hsf, hgf, hsp⟩ := hE
  obtain ⟨hvw, hkv⟩ := kv_vrel (by first | rfl | exact (binaryKind_base hb).1 | exact (binaryKind_base hb).2 | exact unaryKind_base hku | assumption) hKV_hvw
  obtain ⟨bv, ty, rfl, rfl, -⟩ := vrel_bool hvw hkv
  rw [eval_ifE_ok ds d kk c a b e he bv s t hs hr]
  have hit : Inv3 cx P sg κ t.toCore g' env.push.push := inv3_push cx P sg (inv3_frame hip hsf hgf)
  have hstg : sg.S * t.steps ≤ g'.steps := spent_le hsp.weak hsg
  refine resT_arm hsf hgf hsp.weak ?_
  cases bv with
  | true =>
    rw [ifT, execStmt_if_true cx (n + 2) env lc ta _ g g' ty hg, execBlock_run]
    exact resT_err (fun e g'' h => by simp [h, withEnv])
      (ihT r κ a k ta hta t g' env.push.push hit hstg (n + 2) (by omega))
  | false =>
    rw [ifT, execStmt_if_false cx (n + 2) env lc ta _ g g' ty hg]
    simp only
    rw [execStmt_block, execBlock_run]
    exact resT_err (fun e g'' h => by simp [h, withEnv])
      (ihT r κ b k tb htb t g' env.push.push hit hstg (n + 1) (by omega))

theorem execStmts_ret1 (n : Nat) (env : Env) (le : Expr) (g : St) :
    (execStmts cx (n + 4) env [.ret [le]]).run.run g = match (evalExpr cx (n + 1) env le).run.run g with
      | (.ok w, g') => (.error (.ret w.results), g')
      | (.error e, g') => (.error e, g') := by
  rw [execStmts_cons, execStmt_ret]
  rcases (evalExpr cx (n + 1) env le).run.run g with ⟨r, g'⟩
  cases r <;> rfl

theorem lowerT_cases {r : Option Kind} {κ : String → Option Kind} {e : Spec.Expr} {k : Kind} {ls : List Stmt}
    (h : lowerT K sg r κ e = some (k, ls)) :
    (∃ c a b st, e = .ifExpr c a b ∧ ifOf (lowerC K sg κ c) (tailOf K sg r κ a) (tailOf K sg r κ b) = some (k, st) ∧
      ls = [.block [st]]) ∨
    (∃ c as b st, e = .ifStmt c (.block as) (some b) ∧
      ifOf (lowerC K sg κ c) (tailOf K sg r κ (.block as)) (tailOf K sg r κ b) = some (k, st) ∧ ls = [.block [st]]) ∨
    (∃ ss, e = .block ss ∧ lowerTs K sg r κ ss = some (k, ls)) ∨
    (∃ x le, e = .ret (some x) ∧ lowerC K sg κ x = some (k, le) ∧ r = some k ∧ ls = [.ret [le]]) ∨
    (∃ x arms, e = .mtch x arms ∧ lowerT K sg r κ (.mtch x arms) = some (k, ls)) ∨
    (∃ x arms, e = .ret (some (.mtch x arms)) ∧ lowerT K sg r κ (.mtch x arms) = some (k, ls) ∧ r = some k) := by
  match e, h with
  | .ifExpr c a b, h =>
    simp only [lowerT, Option.map_eq_some_iff, Prod.mk.injEq] at h
    obtain ⟨⟨k', st⟩, hst, rfl, rfl⟩ := h
    exact Or.inl ⟨c, a, b, st, rfl, hst, rfl⟩
  | .ifStmt c (.block as) (some b), h =>
    simp only [lowerT, Option.map_eq_some_iff, Prod.mk.injEq] at h
    obtain ⟨⟨k', st⟩, hst, rfl, rfl⟩ := h
    exact Or.inr (Or.inl ⟨c, as, b, st, rfl, hst, rfl⟩)
  | .block ss, h => exact Or.inr (Or.inr (Or.inl ⟨ss, rfl, h⟩))
  | .ret (some x), h =>
    simp only [lowerT] at h
    split at h
    · rename_i k' le hle
      split at h
      · rename_i hk
        simp only [Option.some.injEq, Prod.mk.injEq] at h
        obtain ⟨rfl, rfl⟩ := h
        exact Or.inr (Or.inr (Or.inr (Or.inl ⟨x, le, rfl, hle, hk.symm, rfl⟩)))
      · cases h
    · cases x with
      | mtch y arms =>
        simp only at h
        cases hm : lowerT K sg r κ (.mtch y arms) with
        | none => rw [hm] at h; cases h
        | some q =>
          rw [hm] at h
          obtain ⟨k', ls'⟩ := q
          simp only at h
          by_cases hk : some k' = r
          · simp only [hk, ite_true, Option.some.injEq, Prod.mk.injEq] at h
            obtain ⟨rfl, rfl⟩ := h
            exact Or.inr (Or.inr (Or.inr (Or.inr (Or.inr ⟨y, arms, rfl, hm, hk.symm⟩))))
          · simp only [hk, ite_false] at h; cases h
      | _ => simp at h
  | .mtch x arms, h => exact Or.inr (Or.inr (Or.inr (Or.inr (Or.inl ⟨x, arms, rfl, h⟩))))
  | .ifStmt _ (.block _) none, h | .ret none, h => simp [lowerT] at h
  | .lit _, h | .name _, h | .unary .., h | .binary .., h | .call .., h | .select .., h
  | .paren _, h | .tuple _, h | .assign .., h | .incdec .., h | .decl .., h
  | .interp _, h | .lambda .., h | .named .., h | .unsupported _, h => simp [lowerT] at h
  | .ifStmt _ (.lit _) _, h | .ifStmt _ (.name _) _, h | .ifStmt _ (.unary ..) _, h
  | .ifStmt _ (.binary ..) _, h | .ifStmt _ (.call ..) _, h | .ifStmt _ (.select ..) _, h
  | .ifStmt _ (.paren _) _, h | .ifStmt _ (.tuple _) _, h | .ifStmt _ (.ifExpr ..) _, h
  | .ifStmt _ (.mtch ..) _, h | .ifStmt _ (.ifStmt ..) _, h | .ifStmt _ (.ret _) _, h
  | .ifStmt _ (.assign ..) _, h | .ifStmt _ (.incdec ..) _, h | .ifStmt _ (.decl ..) _, h
  | .ifStmt _ (.interp _) _, h | .ifStmt _ (.lambda ..) _, h | .ifStmt _ (.named ..) _, h
  | .ifStmt _ (.unsupported _) _, h => simp [lowerT] at h

/-- A lowered `match`: on a sealed subject (step 4c1) or on one of a base kind (step 4c2b). -/
theorem lowerT_mtch {r : Option Kind} {κ : String → Option Kind} {x : Spec.Expr}
    {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} {k : Kind} {ls : List Stmt}
    (h : lowerT K sg r κ (.mtch x arms) = some (k, ls)) :
    (∃ T cs lx ch, lowerC K sg κ x = some (.sealed_ T cs, lx) ∧ sg.se T = some cs ∧
      armsOK cs arms = true ∧ matchCost arms.length ≤ sg.S ∧ matchK arms.length ≤ K ∧
      lowerArms K sg r κ T cs 0 arms = some (k, ch) ∧ ls = [.block [defineS subjName lx, .block ch]]) ∨
    (∃ kb lx ch, lowerC K sg κ x = some (kb, lx) ∧ kb.base = true ∧ κ subjName = none ∧
      matchK arms.length ≤ K ∧ lowerLits K sg r κ kb (litCov arms) arms = some (k, ch) ∧
      ls = [.block (bindSubj (litUses arms) lx :: ch.stmts)]) := by
  simp only [lowerT] at h
  split at h
  · rename_i T cs lx hlx
    split at h
    · rename_i hc
      simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
      obtain ⟨⟨k', ch⟩, hch, rfl, rfl⟩ := h
      exact .inl ⟨T, cs, lx, ch, hlx, hc.1, hc.2.1, hc.2.2.1, hc.2.2.2, hch, rfl⟩
    · cases h
  · rename_i kb lx _ hlx
    split at h
    · rename_i hc
      simp only [Option.map_eq_some_iff, Prod.mk.injEq] at h
      obtain ⟨⟨k', ch⟩, hch, rfl, rfl⟩ := h
      exact .inr ⟨kb, lx, ch, hlx, hc.1, hc.2.1, hc.2.2, hch, rfl⟩
    · cases h
  · cases h

/-- **`return x match {..}`** (step 4c2c): the transformer writes the tail `match` itself, and
    galaspec's `return` of the `match`'s value agrees with it under `ResT`: a value the `match`
    ends with is returned, a `return` or a panic inside an arm passes through, and the
    `return`'s step is galaspec's alone. -/
theorem retMatch_sim (d : Nat) (ihT : TailSim ds cx P K sg d) (κ : String → Option Kind) (x : Spec.Expr)
    (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (k : Kind) (ls : List Stmt)
    (hm : lowerT K sg (some k) κ (.mtch x arms) = some (k, ls)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) + 3 ≤ N) :
    ResT sg.S (· = ·) (some k) k s g ((Spec.eval ds (d + 1) (.ret (some (.mtch x arms)))).run.run s)
      ((execStmts cx N env ls).run.run g) := by
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ kk =>
  have ht := ticked_of s kk hs
  rw [eval_ret_run ds d kk _ s hs]
  have h := ihT (some k) κ (.mtch x arms) k ls (by simp only [tailOf, armOf, isCompound, ite_true]; exact hm)
    { s with steps := kk } g env hi (by show sg.S * kk ≤ g.steps; spent_omega) N (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.eval ds d (.mtch x arms)).run.run { s with steps := kk } with ⟨rx, t⟩
  rw [hr] at h
  cases rx with
  | error er =>
    cases er with
    | panic => exact panOK_tick ht h
    | ret => exact retOK_tick ht h
    | _ => trivial
  | ok v => exact retOK_tick ht h.1

/-- **A tail**, from its parts one level down. -/
theorem tailSim_of (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihE' : ∀ d', d = d' + 1 → ExprSim ds cx P K sg d')
    (ihTs : ∀ d', d = d' + 1 → TsSim ds cx P K sg d') (ihI : ∀ d', d = d' + 1 → IfTSim ds cx P K sg d')
    (ihM : ∀ d', d = d' + 1 → MatchTSim ds cx P K sg d') (ihT : ∀ d', d = d' + 1 → TailSim ds cx P K sg d')
    (hK : 7 ≤ K) : TailSim ds cx P K sg d := by
  intro r κ e k ls hl s g env hi hsg N hN
  cases d with
  | zero => rw [eval_zero]; trivial
  | succ d' =>
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 4 := ⟨N - 4, by rw [Nat.mul_succ] at hN; omega⟩
  unfold tailOf armOf at hl
  split at hl
  · -- a compound tail
    rcases lowerT_cases K sg hl with ⟨c, a, b, st, rfl, hst, rfl⟩ | ⟨c, as, b, st, rfl, hst, rfl⟩ |
      ⟨ss, rfl, hss⟩ | ⟨x, le, rfl, hle, rfl, rfl⟩ | ⟨x, arms, rfl, hm⟩ | ⟨x, arms, rfl, hm, rfl⟩
    · cases hs : s.steps with
      | zero => rw [eval_fuel _ _ _ _ hs]; trivial
      | succ kk =>
      have h := ihI d' rfl r κ c a b k st hst _ (Or.inl rfl) s kk g env.push hs (inv3_push cx P sg hi)
        (by spent_omega) n (by rw [Nat.mul_succ] at hN; omega)
      refine resT_tick (ticked_of s kk hs) (resT_err ?_ h)
      intro e g' he
      rw [execStmts_cons, execStmt_block, execBlock_run, execStmts_cons, he]; rfl
    · cases hs : s.steps with
      | zero => rw [eval_fuel _ _ _ _ hs]; trivial
      | succ kk =>
      have h := ihI d' rfl r κ c (.block as) b k st hst _ (Or.inr ⟨as, rfl, rfl⟩) s kk g env.push hs
        (inv3_push cx P sg hi) (by spent_omega) n (by rw [Nat.mul_succ] at hN; omega)
      refine resT_tick (ticked_of s kk hs) (resT_err ?_ h)
      intro e g' he
      rw [execStmts_cons, execStmt_block, execBlock_run, execStmts_cons, he]; rfl
    · cases hs : s.steps with
      | zero => rw [eval_fuel _ _ _ _ hs]; trivial
      | succ kk =>
      have ht := ticked_of s kk hs
      rw [eval_block_run, tick_succ s kk hs]
      simp only
      have h := ihTs d' rfl r κ ss k ls hss { s with steps := kk } g env hi (by show sg.S * kk ≤ g.steps; spent_omega) (n + 4)
        (by rw [Nat.mul_succ] at hN; omega)
      rcases hr : (Spec.evalBlock ds d' ss).run.run { s with steps := kk } with ⟨rb, t⟩
      rw [hr] at h
      cases rb with
      | error er =>
        cases er with
        | panic => exact panOK_tick ht h
        | ret => exact retOK_tick ht h
        | _ => trivial
      | ok v =>
        obtain ⟨⟨w, g', hg, hvw, hh, hgl, ho, hgf, hsp⟩, pre, hpre⟩ := h
        refine ⟨retOK_tick ht ⟨w, g', hg, hvw, hh, hgl, ho, hgf, hsp⟩, ?_⟩
        show Spec.exitScope t.locals s.locals.length = s.locals
        rw [hpre]; simp [Spec.exitScope]
    · cases hs : s.steps with
      | zero => rw [eval_fuel _ _ _ _ hs]; trivial
      | succ kk =>
      have ht := ticked_of s kk hs
      rw [eval_ret_run ds d' kk x s hs, execStmts_ret1]
      have hE := ihE' d' rfl κ x k le hle { s with steps := kk } g env hi (by show sg.S * kk ≤ g.steps; spent_omega) (n + 1)
        (by rw [Nat.mul_succ] at hN; omega)
      rcases hr : (Spec.eval ds d' x).run.run { s with steps := kk } with ⟨rx, t⟩
      rw [hr] at hE
      cases rx with
      | error er =>
        cases er with
        | panic => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE; rw [hg]; exact panOK_tick ht ⟨pv, g', rfl, hp, ho, hgf⟩
        | ret => exact hE.elim
        | _ => trivial
      | ok v =>
        obtain ⟨w, g', hg, hKV_hvw, -, hsf, hgf, hsp⟩ := hE
        rw [hg]; simp only; rw [kv_results hKV_hvw]
        obtain ⟨-, hg1, ho1⟩ := sframe_parts hsf
        exact retOK_tick ht ⟨w, g', rfl, ⟨_, by first | rfl | assumption | exact Eq.symm ‹_›, hKV_hvw⟩, hsf.1, hg1, ho1, hgf, hsp⟩
    · exact ihM d' rfl r κ x arms k ls hm s g env hi hsg (n + 4) hN
    · exact retMatch_sim ds cx P K sg d' (ihT d' rfl) κ x arms k ls hm s g env hi hsg (n + 4) hN
  · -- an expression, returned
    simp only [Option.map_eq_some_iff] at hl
    obtain ⟨⟨k', le⟩, hle, hkl⟩ := hl
    simp only [retTail, Prod.mk.injEq] at hkl
    obtain ⟨rfl, rfl⟩ := hkl
    rw [execStmts_ret1]
    have hE := ihE κ e _ le hle s g env hi hsg (n + 1) (by omega)
    rcases hr : (Spec.eval ds (d' + 1) e).run.run s with ⟨rx, t⟩
    rw [hr] at hE
    cases rx with
    | error er =>
      cases er with
      | panic => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE; rw [hg]; exact ⟨pv, g', rfl, hp, ho, hgf⟩
      | ret => exact hE.elim
      | _ => trivial
    | ok v =>
      obtain ⟨w, g', hg, hKV_hvw, -, hsf, hgf, hsp⟩ := hE
      rw [hg]; simp only; rw [kv_results hKV_hvw]
      obtain ⟨hl1, hg1, ho1⟩ := sframe_parts hsf
      exact ⟨⟨w, g', rfl, ⟨_, by first | rfl | assumption | exact Eq.symm ‹_›, hKV_hvw⟩, hsf.1, hg1, ho1, hgf, hsp⟩, hl1⟩

/-- **A block's elements as a tail**: its statements, then its last element's tail. -/
theorem tsSim_of (d : Nat) (ihS : StmtSim ds cx P K sg d) (ihT : TailSim ds cx P K sg d) : TsSim ds cx P K sg d := by
  intro r κ ss
  induction ss generalizing κ with
  | nil => intro k ls hl; simp [lowerTs] at hl
  | cons st rest ihl =>
    intro k ls hl s g env hi hsg N hN
    cases rest with
    | nil =>
      rw [evalBlock_one]
      exact resT_mono (fun a b h => ⟨[], by simp [h]⟩) (ihT r κ st k ls (lowerTs_one hl) s g env hi hsg N hN)
    | cons st' rest' =>
      simp only [lowerTs, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
        Option.some.injEq] at hl
      obtain ⟨⟨κ₁, l⟩, hst, ⟨k', ls'⟩, hrest, hkl⟩ := hl
      simp only [Prod.mk.injEq] at hkl
      obtain ⟨rfl, rfl⟩ := hkl
      obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
      have hs := ihS r κ st κ₁ l hst s g env hi hsg n (by omega)
      rw [evalBlock_cons, execStmts_cons]
      rcases hrs : (Spec.eval ds d st).run.run s with ⟨rs, t⟩
      rw [hrs] at hs
      rcases hrg : (execStmt cx n env l).run.run g with ⟨rg, g'⟩
      rw [hrg] at hs
      cases rs with
      | error e =>
        cases e with
        | panic => obtain ⟨pv, g'', hg, hp, ho, hgf⟩ := hs; rw [hg]; exact ⟨pv, g'', rfl, hp, ho, hgf⟩
        | ret v => obtain ⟨w, g'', hg, rest⟩ := hs; rw [hg]; exact ⟨w, g'', rfl, rest⟩
        | fuel => cases rg <;> trivial
        | stuck => cases rg <;> trivial
        | unsupported => cases rg <;> trivial
      | ok v =>
        obtain ⟨env', g'', hg, hinv, hh, hgl, hpre, hgf, hsp⟩ := hs
        rw [hg]
        simp only
        have ho : t.out = s.out := by rw [hinv.inv.out, gframe_out hgf]; exact hi.inv.out.symm
        exact resT_after hh hgl ho hgf hsp hpre
          (ihl κ₁ _ ls' hrest t g'' env' hinv (spent_le hsp hsg) (n + 1) hN)

end Tails

section Iife
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- `execStmts` of one statement that stops: the statement's stop. -/
theorem execStmts_one_err (n : Nat) (env : Env) (st : Stmt) (g : St) (e : Stop) (g' : St)
    (h : (execStmt cx n env st).run.run g = (.error e, g')) :
    (execStmts cx (n + 1) env [st]).run.run g = (.error e, g') := by
  rw [execStmts_cons, h]

theorem lowerC_ifExpr {κ : String → Option Kind} {c a b : Spec.Expr} {k : Kind} {le : Expr}
    (h : lowerC K sg κ (.ifExpr c a b) = some (k, le)) :
    ∃ st, ifOf (lowerC K sg κ c) (tailOf K sg none κ a) (tailOf K sg none κ b) = some (k, st) ∧
      κ (kindName k) = none ∧ k.base = true ∧ le = iife k st := by
  simp only [lowerC, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
  obtain ⟨⟨k', st⟩, hst, h⟩ := h
  split at h
  · cases h
  · rename_i hκ
    simp only [Option.pure_def, Option.some.injEq, Prod.mk.injEq] at h
    obtain ⟨rfl, rfl⟩ := h
    simp only [Bool.or_eq_true, Bool.not_eq_true', not_or, Bool.not_eq_false] at hκ
    exact ⟨st, hst, by simpa using hκ.1, hκ.2, rfl⟩

/-- The state relation sees GoCore's cells and output only. -/
theorem inv3_same {κ : String → Option Kind} {c : Spec.Core} {g g' : St} {env : Env}
    (hi : Inv3 cx P sg κ c g env) (hc : g'.cells = g.cells) (ht : g'.types = g.types) (ho : g'.out = g.out) :
    Inv3 cx P sg κ c g' env :=
  ⟨⟨hc ▸ hi.inv.loc, ho ▸ hi.inv.out, hi.inv.pre⟩, hi.pkg, hi.tenv, hi.closed, hi.globals, by rw [hc, ht]; exact hi.sync, hi.std, hi.fmt⟩

/-- An IIFE's frame: a closure added, its body run with a list of deferred calls of its own,
    the list popped: cells and closures added, nothing else changed but the steps. -/
theorem iife_frame (env : Env) (k : Kind) (st : Stmt) (g : St) (j : Nat) {g1 : St} (hj : j ≤ g.steps)
    (h : GFrame (iifeSt env k st g j) g1) : GFrame g { g1 with defers := g.defers } := by
  refine ⟨h.1, pre_trans (pre_push _ _) h.2.1, h.2.2.1, by have := h.2.2.2.1; simpa [iifeSt] using this,
    by have := h.2.2.2.2.1; simp only [iifeSt] at this ⊢; omega, ?_⟩
  have e := h.2.2.2.2.2
  cases g; cases g1
  simp only [iifeSt, St.mk.injEq] at e ⊢
  simp_all

/-- **`if (c) a else b` as a value**: Go's IIFE. Its `if` runs as `IfTSim` says, one level
    down in galaspec after its step; GoCore's call takes one step, which that step pays
    for. Its value has the arms' kind and its type: never an untyped constant. -/
theorem iife_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (hK : 11 ≤ K) (ihI : IfTSim ds cx P K sg d)
    (κ : String → Option Kind) (c a b : Spec.Expr) (k : Kind) (le : Expr)
    (hl : lowerC K sg κ (.ifExpr c a b) = some (k, le)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.ifExpr c a b)) s g ((Spec.eval ds (d + 1) (.ifExpr c a b)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨st, hst, hκ, hkb, rfl⟩ := lowerC_ifExpr K sg hl
  rw [show isLitE (.ifExpr c a b) = false from rfl]
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ kk =>
  obtain ⟨j, hj⟩ : ∃ j, g.steps = j + 1 := ⟨g.steps - 1, by spent_omega⟩
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 6 := ⟨N - 6, by rw [Nat.mul_succ] at hN; omega⟩
  obtain ⟨p, hpk, hobjs, -⟩ := hF.pkg
  have hio : env.iota = none := hi.inv.pre.1
  have hl' : env.lookup (kindName k) = none := (hi.closed _ hκ).2 (by cases k <;> (try cases hkb) <;> rfl)
  have ho : nameOwner cx env (kindName k) = none :=
    nameOwner_none cx env _ p (by rw [hi.pkg]; exact hpk) (hobjs _ (by cases k <;> (try cases hkb) <;> simp [kindName]))
      (by cases k <;> (try cases hkb) <;> decide)
  have hiI : Inv3 cx P sg κ s.toCore (iifeSt env k st g j) env.push := inv3_same cx P sg (inv3_push cx P sg hi) rfl rfl rfl
  have h := ihI none κ c a b k st hst _ (Or.inl rfl) s kk (iifeSt env k st g j) env.push hs hiI
    (by show sg.S * kk ≤ j; spent_omega) (n + 1) (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.eval ds (d + 1) (.ifExpr c a b)).run.run s with ⟨re, s'⟩
  rw [hr] at h
  rcases hx : (execStmt cx (n + 1) env.push st).run.run (iifeSt env k st g j) with ⟨rx, g1⟩
  rw [hx] at h
  cases re with
  | ok v =>
    obtain ⟨⟨w, g1', hg, ⟨k', hk', hKV⟩, hh, hgl, hout, hgf, hsp⟩, hloc⟩ := h
    cases hk'
    obtain ⟨hvw, hkv⟩ := kv_vrel hkb hKV
    cases hg
    rw [evalExpr_iife_ret cx n env k st g hio hi.tenv hl' ho hkb j hj v w hvw hkv g1
      (execStmts_one_err cx (n + 1) env.push st _ _ g1 hx) (gframe_defers hgf)]
    obtain ⟨hvd, hnu, -, -⟩ := vrel_default hvw
    refine ⟨defaultVal w, { g1 with defers := g.defers }, rfl, kv_of_vrel hvd hkv, fun _ => hnu, ?_, iife_frame env k st g j (by omega) hgf, ?_⟩
    · exact sframe_mk hh hloc hgl hout
    · simp only [iifeSt] at hsp; spent_omega
  | error e =>
    cases e with
    | ret v => exact (retOK_none h).elim
    | panic pc m =>
      obtain ⟨pv, g1', hg, hp, hout, hgf⟩ := h
      cases hg
      rw [evalExpr_iife_panic cx n env k st g hio hi.tenv hl' ho hkb j hj pv true g1
        (execStmts_one_err cx (n + 1) env.push st _ _ g1 hx) (gframe_defers hgf)]
      exact ⟨pv, _, rfl, hp, hout, iife_frame env k st g j (by omega) hgf⟩
    | _ => trivial

end Iife

/-! ## A sealed case's constructor, called -/

section SealedApply
open Gala.GoCore.Full

theorem krel_wlength : ∀ {ks : List Kind} {vs : List Spec.Val} {ws : List Val}, KRel ks vs ws →
    ws.length = ks.length
  | [], [], [], _ => rfl
  | _ :: _, _ :: _, _ :: _, ⟨_, h⟩ => by simp [krel_wlength h]
  | [], _ :: _, _, h | [], [], _ :: _, h | _ :: _, [], _, h | _ :: _, _ :: _, [], h => by simp [KRel] at h

theorem params_lookup_other (x : String) : ∀ (l : List ((String × Expr) × Val)) (env : Env) (g : St),
    x ∉ l.map (·.1.1) → (∀ a ∈ l, a.1.1 ≠ "_") →
      (l.foldl (fun s a => paramStep a s) (env, g)).1.lookup x = env.lookup x
  | [], _, _, _, _ => rfl
  | ((y, te), w) :: l, env, g, hx, hn => by
    simp only [List.map_cons, List.mem_cons, not_or] at hx
    rw [List.foldl_cons]
    show (l.foldl (fun s a => paramStep a s) (env.bind y g.cells.size,
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) })).1.lookup x = _
    rw [params_lookup_other x l _ _ hx.2 (fun a ha => hn a (by simp [ha])),
      Env.lookup_bind env y x _ (hn ((y, te), w) (by simp))]
    simp [hx.1]

/-- **The parameters' cells**: the `i`-th parameter bound to the `i`-th new cell, holding
    its argument with its type. -/
theorem params_lookup : ∀ (l : List ((String × Expr) × Val)) (env : Env) (g : St),
    (l.map (·.1.1)).Nodup → (∀ a ∈ l, a.1.1 ≠ "_") → ∀ i a, l[i]? = some a →
      (l.foldl (fun s a => paramStep a s) (env, g)).1.lookup a.1.1 = some (g.cells.size + i) ∧
      (l.foldl (fun s a => paramStep a s) (env, g)).2.cells[g.cells.size + i]? = some (defaultVal a.2)
  | [], _, _, _, _, _, _, h => by simp at h
  | b :: l, env, g, hn, hu, 0, a, h => by
    simp only [List.getElem?_cons_zero, Option.some.injEq] at h; subst h
    simp only [List.map_cons, List.nodup_cons] at hn
    rw [List.foldl_cons]
    obtain ⟨⟨y, te⟩, w⟩ := b
    show (l.foldl (fun s a => paramStep a s) (env.bind y g.cells.size,
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) })).1.lookup y = _ ∧
      (l.foldl (fun s a => paramStep a s) (env.bind y g.cells.size,
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) })).2.cells[g.cells.size + 0]? = _
    refine ⟨?_, ?_⟩
    · rw [params_lookup_other y l _ _ hn.1 (fun a ha => hu a (by simp [ha])),
        Env.lookup_bind env y y _ (hu ((y, te), w) (by simp))]
      simp
    · have hf := (params_st l (env.bind y g.cells.size,
        { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) })).1.1
      exact pre_get hf (by simp)
  | b :: l, env, g, hn, hu, i + 1, a, h => by
    simp only [List.getElem?_cons_succ] at h
    simp only [List.map_cons, List.nodup_cons] at hn
    rw [List.foldl_cons]
    obtain ⟨⟨y, te⟩, w⟩ := b
    show (l.foldl (fun s a => paramStep a s) (env.bind y g.cells.size,
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) })).1.lookup a.1.1 = _ ∧
      (l.foldl (fun s a => paramStep a s) (env.bind y g.cells.size,
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) })).2.cells[g.cells.size + (i + 1)]? = _
    have := params_lookup l (env.bind y g.cells.size)
      { g with cells := g.cells.push (defaultVal w), types := g.types.push (teTy te) } hn.2
      (fun a ha => hu a (by simp [ha])) i a h
    simp only [Array.size_push] at this
    rw [show g.cells.size + (i + 1) = g.cells.size + 1 + i by omega]
    exact this

theorem params_pkg : ∀ (l : List ((String × Expr) × Val)) (s : Env × St),
    (l.foldl (fun s a => paramStep a s) s).1.pkg = s.1.pkg ∧ (l.foldl (fun s a => paramStep a s) s).1.tenv = s.1.tenv
  | [], _ => ⟨rfl, rfl⟩
  | a :: l, s => by
    rw [List.foldl_cons]
    obtain ⟨e1, e2, -⟩ := paramStep_env a s
    obtain ⟨f1, f2⟩ := params_pkg l (paramStep a s)
    exact ⟨f1.trans e1, f2.trans e2⟩

theorem applySt_defers (vs : List Spec.Val) : ∀ (k : Nat) (L : List (String × BKind)) (g : St) (d : List (List (Val × List Val × Bool))),
    applySt vs k L { g with defers := d } = { applySt vs k L g with defers := d }
  | _, [], _, _ => rfl
  | k, (_, b) :: L, g, d => by
    simp only [applySt]
    rw [← applySt_defers vs (k + 1) L _ d]

theorem applySt_frame (vs : List Spec.Val) : ∀ (k : Nat) (L : List (String × BKind)) (g : St),
    GFrame g (applySt vs k L g) ∧ (applySt vs k L g).steps = g.steps
  | _, [], g => ⟨gframe_refl g, rfl⟩
  | k, (_, b) :: L, g => by
    simp only [applySt]
    obtain ⟨h1, h2⟩ := applySt_frame vs (k + 1) L _
    exact ⟨gframe_trans (gframe_push _ _ _) h1, h2⟩

/-- A value of a base kind, as a parameter of that kind stores it: `baseGo` of galaspec's. -/
theorem kv_bkind {b : BKind} {v : Spec.Val} {w : Val} (h : KV b.kind v w) :
    defaultVal w = baseGo v ∧ BVal b v := by
  have hb : b.kind.base = true := by cases b <;> rfl
  obtain ⟨hv, hk⟩ := (kv_base hb).1 h
  cases hv with
  | int n hr => exact ⟨rfl, hk, fun _ he => by cases he; exact hr⟩
  | intU n hr => exact ⟨rfl, hk, fun _ he => by cases he; exact hr⟩
  | bool => exact ⟨rfl, hk, fun _ he => by cases he⟩
  | boolU => exact ⟨rfl, hk, fun _ he => by cases he⟩
  | str => exact ⟨rfl, hk, fun _ he => by cases he⟩
  | strU => exact ⟨rfl, hk, fun _ he => by cases he⟩

theorem krel_bvals : ∀ {fl : List (String × BKind)} {vs : List Spec.Val} {ws : List Val},
    KRel (fl.map (·.2.kind)) vs ws → BVals fl vs ∧ ∀ i, i < fl.length → defaultVal (ws.getD i (.poison "")) = baseGo (vs.getD i .unit)
  | [], [], [], _ => ⟨trivial, fun _ h => by simp at h⟩
  | xb :: fl, v :: vs, w :: ws, ⟨hv, h⟩ => by
    obtain ⟨h1, h2⟩ := kv_bkind hv
    obtain ⟨h3, h4⟩ := krel_bvals h
    refine ⟨⟨h2, h3⟩, fun i hi => ?_⟩
    cases i with
    | zero => exact h1
    | succ i => exact h4 i (by simp at hi; omega)
  | [], _ :: _, _, h | [], [], _ :: _, h | _ :: _, [], _, h | _ :: _, _ :: _, [], h => by simp [KRel] at h

theorem bvals_get : ∀ {fl : List (String × BKind)} {vs : List Spec.Val}, BVals fl vs →
    ∀ i y b, fl[i]? = some (y, b) → BVal b (vs.getD i .unit)
  | [], _, _, _, _, _, h => by simp at h
  | _ :: _, [], h, _, _, _, _ => h.elim
  | xb :: fl, v :: vs, ⟨hv, h⟩, 0, y, b, hi => by
    simp only [List.getElem?_cons_zero, Option.some.injEq] at hi; subst hi; exact hv
  | xb :: fl, v :: vs, ⟨_, h⟩, i + 1, y, b, hi => by
    simp only [List.getElem?_cons_succ] at hi
    simpa using bvals_get h i y b hi

/-- **`Apply` called on arguments of its fields' kinds**: GoCore's struct of the case,
    `1 + |fl|` steps (its body's step and one `NewImmutable` per field), only cells added. -/
theorem applyCall_go {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {T C : String} {cs : Cases} {tag : Nat}
    {fl : List (String × BKind)} (hc : CaseOK cx pm T C cs tag fl) {fi : Nat} (hT : SealedOK cx pm fi T cs)
    (hnd : ((sealedTys cs).map (·.1)).Nodup) (n : Nat) (ws : List Val) (vs : List Spec.Val)
    (hkr : KRel (fl.map (·.2.kind)) vs ws) (g : St) (j : Nat) (hj : g.steps = j + 1 + fl.length) (cell : Nat)
    (hcell : g.cells[cell]? = some (.struct_ (.named "main" C []) [])) :
    ∃ g', (callValue cx (n + 22) (applyFn fl T C cell) ws false).run.run g =
      (.ok [.struct_ (.named "main" T []) (sealedWs cs fl vs tag)], g') ∧ GFrame g g' ∧ g'.steps = j := by
  obtain ⟨fiA, hmA, hcv⟩ := callValue_apply hc (n + 20) cell ws g hcell
  rw [hcv]
  obtain ⟨fiK, i, hK⟩ := hc.const
  obtain ⟨hbv, hdv⟩ := krel_bvals hkr
  have hlen : ws.length = fl.length := by simpa using krel_wlength hkr
  have hlen' : vs.length = fl.length := by simpa using krel_length hkr
  have hρ : KindP cx "main" (.sealed_ T cs) := Or.inr ⟨rfl, ⟨pm, fi, hT⟩, hnd⟩
  have hfk : (flKinds fl).map (·.2) = fl.map (·.2.kind) := by simp [flKinds]
  have hargs : ArgsRel cx "main" (flKinds fl) ws :=
    argsRel_of_krel (fun xk hx => by
      simp only [flKinds, List.mem_map] at hx
      obtain ⟨xb, -, rfl⟩ := hx
      exact kindP_base cx "main" (by cases xb.2 <;> rfl)) (by rw [hfk]; exact hkr)
  have hnames : ∀ k : Kind, k.base = true → nameOwner cx (calleeEnv "main" fiA) (kindName k) = none :=
    fun k hb => nameOwner_main hmA hb
  let r : Val := .struct_ (.named "main" C []) []
  let g0 : St := { g with steps := j + fl.length, cells := g.cells.push r, types := g.types.push r.ty }
  let l := ((flKinds fl).map fun xk => (xk.1, Expr.ident (kindName xk.2))).zip ws
  let PB := l.foldl (fun s a => paramStep a s) ((calleeEnv "main" fiA).push, g0)
  have hPB : paramsBound (flKinds fl) ws (calleeEnv "main" fiA).push g0 = PB := rfl
  have hlm : l.map (·.1.1) = fl.map (·.1) := by
    have : l.map Prod.fst = (flKinds fl).map fun xk => (xk.1, Expr.ident (kindName xk.2)) :=
      List.map_fst_zip (by simp [flKinds, hlen])
    rw [show l.map (·.1.1) = (l.map Prod.fst).map Prod.fst by simp, this]
    simp [flKinds]
  have hnd' : (l.map (·.1.1)).Nodup := by rw [hlm]; exact hc.pnodup
  have hnm : ∀ y ∈ l.map (·.1.1), y ≠ "_" ∧ y ≠ "std" ∧ y ≠ T ∧ y ≠ tagName T C := by
    rw [hlm]; exact hc.pnames
  have hu : ∀ a ∈ l, a.1.1 ≠ "_" := fun a ha => (hnm a.1.1 (List.mem_map_of_mem ha)).1
  have hbase : ∀ x, x ∉ l.map (·.1.1) → PB.1.lookup x = none := by
    intro x hx
    rw [params_lookup_other x l _ _ hx hu]
    simp [Env.lookup, Env.push, calleeEnv]
  obtain ⟨hpk, htv⟩ := params_pkg l ((calleeEnv "main" fiA).push, g0)
  obtain ⟨hgf, hgs⟩ := params_st l ((calleeEnv "main" fiA).push, g0)
  have hT' : ∀ y ∈ l.map (·.1.1), y ≠ T := fun y hy => (hnm y hy).2.2.1
  have hK' : ∀ y ∈ l.map (·.1.1), y ≠ tagName T C := fun y hy => (hnm y hy).2.2.2
  have hS' : ∀ y ∈ l.map (·.1.1), y ≠ "std" := fun y hy => (hnm y hy).2.1
  let gp : St := { PB.2 with defers := [] :: g.defers }
  let wT : Val := .struct_ (.named "main" T []) (sealedWs cs fl vs tag)
  have hbody : (execStmts cx (n + 19) PB.1 (applyBody T C fl)).run.run gp =
      (.error (.ret [wT]), { applySt vs 0 fl gp with steps := j }) := by
    unfold applyBody
    rw [show n + 19 = (n + 15) + 4 from rfl, execStmts_ret1 cx (n + 15) PB.1 _ gp]
    rw [show n + 15 + 1 = (n + 1) + 15 by omega,
      evalExpr_applyLit hs hT hnd C tag fiK i hK hc.tag256 hc.tagNm fl vs hc.pnodup hc.agree
        (fun i y b hi => ⟨(hc.pnames y (List.mem_map_of_mem (List.mem_of_getElem? hi))).1, bvals_get hbv i y b hi⟩)
        (n + 1) PB.1 (by rw [hpk]; rfl) (hbase T (fun h => hT' T h rfl)) (by rw [htv]; rfl)
        (hbase _ (fun h => hK' _ h rfl)) (hbase "std" (fun h => hS' _ h rfl))
        (by rw [params_importOf]; exact hmA.imp) gp j (by show PB.2.steps = _; rw [hgs])
        (fun i y b hi => ?_)]
    · rfl
    · have hli : l[i]? = some ((y, Expr.ident (kindName b.kind)), ws.getD i (.poison "")) := by
        have hi' : i < fl.length := (List.getElem?_eq_some_iff.mp hi).1
        rw [List.getElem?_zip_eq_some]
        refine ⟨by simp [flKinds, hi], ?_⟩
        simp [List.getD_eq_getElem?_getD, hlen, hi']
      obtain ⟨h1, h2⟩ := params_lookup l _ g0 hnd' hu i _ hli
      refine ⟨_, h1, ?_⟩
      simp only [gp]
      rw [h2, hdv i (List.getElem?_eq_some_iff.mp hi).1]
  have hd : ({ applySt vs 0 fl gp with steps := j } : St).defers = [] :: g.defers := by
    simp only [gp, applySt_defers]
  have hw : KV (.sealed_ T cs) (.sealed T C vs) wT := ⟨rfl, rfl, tag, fl, hc.look, hbv, rfl⟩
  have hcb := callBody_retR cx (n + 17) "main" fiA (flKinds fl) (.sealed_ T cs) hρ (applyBody T C fl) ws r g
    (j + fl.length) (by rw [hj]; omega) hargs hnames (.sealed T C vs) wT hw _ hbody hd
  refine ⟨_, hcb, ?_, ?_⟩
  · have hY := (applySt_frame vs 0 fl PB.2)
    have h0 : GFrame g g0 := gframe_trans (gframe_refl' g (j + fl.length) (by omega)) (gframe_push _ r r.ty)
    have h1 : GFrame g (applySt vs 0 fl PB.2) := gframe_trans h0 (gframe_trans hgf hY.1)
    have hY' : (applySt vs 0 fl PB.2).defers = g.defers := by
      rw [gframe_defers h1]
    have e : ({ { applySt vs 0 fl gp with steps := j } with defers := g.defers } : St) =
        { applySt vs 0 fl PB.2 with steps := j } := by
      simp only [gp, applySt_defers]
      rw [← hY']
    rw [e]
    exact gframe_trans h1 (gframe_refl' _ j (by rw [hY.2, hgs]; simp [g0]))
  · rfl

/-- A call's single result, as an expression's value.

    Kept generic in `x` on purpose: rewriting with a `callValue` equation inside a large
    goal (`rw [grun_bind, hcv]; rfl`) makes the kernel unfold `callValue` while checking
    the `rfl` (tens of GB, then a deterministic timeout). Proofs about the sealed
    constructor apply this lemma to the equation instead, and `applyCall_go'` takes the
    fuel generically so its term matches syntactically. Do not reintroduce the `rw`. -/
theorem bind_single_ok (x : GM (List Val)) (g g' : St) (w : Val) (h : x.run.run g = (.ok [w], g')) :
    (do let v ← x; Val.single v).run.run g = (.ok w, g') := by
  rw [grun_bind, h]; rfl

/-- `applyCall_go` at any fuel from `22` on. -/
theorem applyCall_go' {cx : Ctx} {p pm : PkgCtx} (hs : StdOK cx p) {T C : String} {cs : Cases} {tag : Nat}
    {fl : List (String × BKind)} (hc : CaseOK cx pm T C cs tag fl) {fi : Nat} (hT : SealedOK cx pm fi T cs)
    (hnd : ((sealedTys cs).map (·.1)).Nodup) (m : Nat) (hm : 22 ≤ m) (ws : List Val) (vs : List Spec.Val)
    (hkr : KRel (fl.map (·.2.kind)) vs ws) (g : St) (j : Nat) (hj : g.steps = j + 1 + fl.length) (cell : Nat)
    (hcell : g.cells[cell]? = some (.struct_ (.named "main" C []) [])) :
    ∃ g', (callValue cx m (applyFn fl T C cell) ws false).run.run g =
      (.ok [.struct_ (.named "main" T []) (sealedWs cs fl vs tag)], g') ∧ GFrame g g' ∧ g'.steps = j := by
  obtain ⟨n, rfl⟩ : ∃ n, m = n + 22 := ⟨m - 22, by omega⟩
  exact applyCall_go hs hc hT hnd n ws vs hkr g j hj cell hcell

end SealedApply

/-! ## Field reads -/

section Select
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- A call-free part lowered to Go's identifier `x` (a literal `true`/`false`, or a
    local): of a base kind. -/
theorem lowerE_ident (κ : String → Option Kind) (e : Spec.Expr) (k : Kind) (x : String)
    (h : lowerE κ e = some (k, .ident x)) : k.base = true := by
  cases e with
  | lit l =>
    simp only [lowerE, Option.some.injEq] at h
    cases l <;> simp only [lowerLit, Prod.mk.injEq] at h <;> rw [← h.1] <;> rfl
  | name y =>
    simp only [lowerE] at h
    split at h
    · cases h
    · obtain ⟨_, -, h⟩ := Option.bind_eq_some_iff.mp h
      split at h
      · rename_i hb; cases h; exact hb
      · cases h
  | paren y =>
    simp only [lowerE, Option.map_eq_some_iff] at h
    obtain ⟨_, -, h⟩ := h; cases h
  | unary op y =>
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨_, -, _, -, h⟩ := h; cases h
  | binary op l r =>
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨_, -, _, -, _, -, h⟩ := h
    split at h
    · cases h
    · simp only [Option.pure_def, Option.some.injEq] at h; cases h
  | _ => simp [lowerE] at h

/-- **An expression lowered to Go's identifier `x`**: of a base kind, or a local of its
    kind (the lowering's struct-kind locals), not `_`. -/
theorem lowerC_ident {κ : String → Option Kind} {e : Spec.Expr} {k : Kind} {x : String}
    (h : lowerC K sg κ e = some (k, .ident x)) : k.base = true ∨ (κ x = some k ∧ x ≠ "_") := by
  have leaf : ∀ e', lowerLeaf K κ e' = some (k, .ident x) → k.base = true := fun e' hl => by
    unfold lowerLeaf at hl; split at hl
    · exact lowerE_ident κ e' k x (lowerX_some hl).2
    · cases hl
  match e, h with
  | .lit _, h => exact Or.inl (leaf _ (by simpa only [lowerC] using h))
  | .name y, h =>
    rcases lowerC_name h with ⟨hκ, hy, -, he⟩ | hl
    · cases he; exact Or.inr ⟨hκ, hy⟩
    · exact Or.inl (leaf _ hl)
  | .paren y, h =>
    simp only [lowerC] at h; split at h
    · simp only [Option.map_eq_some_iff] at h; obtain ⟨_, -, h⟩ := h; cases h
    · exact Or.inl (leaf _ h)
  | .unary op y, h =>
    simp only [lowerC] at h; split at h
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨_, -, _, -, h⟩ := h; cases h
    · exact Or.inl (leaf _ h)
  | .binary op l r, h =>
    simp only [lowerC] at h; split at h
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
      obtain ⟨_, -, _, -, _, -, h⟩ := h
      split at h
      · cases h
      · simp only [Option.pure_def, Option.some.injEq] at h; cases h
    · exact Or.inl (leaf _ h)
  | .call (.name f) args, h =>
    cases hsf : sg f with
    | some _ => obtain ⟨-, _, _, -, -, he⟩ := lowerC_call K sg (by rw [hsf]; rfl) h; cases he
    | none => rcases lowerC_ctor_shape K sg hsf h with ⟨_, _, he⟩ | ⟨_, he⟩ <;> cases he
  | .ifExpr c a b, h =>
    obtain ⟨_, -, -, -, he⟩ := lowerC_ifExpr K sg h; simp [iife] at he
  | .select y F, h =>
    rcases lowerC_select h with ⟨_, _, _, _, m, -, -, -, -, he⟩ | ⟨_, _, _, _, -, -, -, -, -, he⟩
    · revert he; cases m <;> simp
    · cases he
  | .call (.lit _) _, h | .call (.unary ..) _, h | .call (.binary ..) _, h
  | .call (.call ..) _, h | .call (.select ..) _, h | .call (.paren _) _, h
  | .call (.tuple _) _, h | .call (.ifExpr ..) _, h | .call (.mtch ..) _, h
  | .call (.block _) _, h | .call (.ifStmt ..) _, h | .call (.ret _) _, h
  | .call (.assign ..) _, h | .call (.incdec ..) _, h | .call (.decl ..) _, h
  | .call (.interp _) _, h | .call (.lambda ..) _, h | .call (.named ..) _, h
  | .call (.unsupported _) _, h
  | .tuple _, h | .mtch .., h | .block _, h | .ifStmt .., h | .ret _, h | .assign .., h
  | .incdec .., h | .decl .., h | .lambda .., h | .named .., h
  | .unsupported _, h => simp [lowerC] at h
  | .interp _, h =>
    obtain ⟨-, _, _, -, ⟨-, he⟩ | ⟨-, -, -, -, he⟩⟩ := lowerC_interp h <;> cases he

/-- A typed value of a base kind: of the kind's type, and no typed float to materialize. -/
theorem kv_typedB {k : Kind} {v : Spec.Val} {w : Val} (hb : k.base = true) (h : KV k v w) (ht : Typed w) :
    w.ty = kindTy k ∧ w.materializeTyped = w := by
  obtain ⟨hv, hk⟩ := kv_vrel hb h
  obtain ⟨hu, hbu, hsu⟩ := ht
  cases hv with
  | int n _ => simp only [valKind, Option.some.injEq] at hk; subst hk; exact ⟨rfl, rfl⟩
  | intU n _ => exact absurd trivial hu
  | bool b => simp only [valKind, Option.some.injEq] at hk; subst hk; exact ⟨rfl, rfl⟩
  | boolU b => exact absurd rfl (hbu _ _)
  | str t => simp only [valKind, Option.some.injEq] at hk; subst hk; exact ⟨rfl, rfl⟩
  | strU t => exact absurd rfl (hsu _ _)

/-- A typed value of any kind: of the kind's type, and no typed float to materialize. -/
theorem kv_typed {k : Kind} {v : Spec.Val} {w : Val} (h : KV k v w) (ht : Typed w) :
    w.ty = kindTy k ∧ w.materializeTyped = w := by
  cases k with
  | struct_ S fs =>
    obtain ⟨vs, ws, rfl, rfl, -⟩ := kv_struct h
    exact ⟨rfl, rfl⟩
  | sealed_ T cs =>
    obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed h
    exact ⟨rfl, rfl⟩
  | _ => exact kv_typedB rfl h ht

/-- A field of fields all of base kinds: of a base kind. -/
theorem base_get : ∀ (fs : Fields) (i : Nat) (x : String) (m : Bool) (k : Kind),
    fs.base = true → fs.get? i = some (x, m, k) → k.base = true
  | .nil, _, _, _, _, _, hg => by simp [Fields.get?] at hg
  | .cons y m' k' r, 0, x, m, k, hb, hg => by
    simp only [Fields.get?, Option.some.injEq, Prod.mk.injEq] at hg
    obtain ⟨rfl, rfl, rfl⟩ := hg
    simp only [Fields.base, Bool.and_eq_true] at hb; exact hb.1
  | .cons _ _ _ r, i + 1, x, m, k, hb, hg => by
    simp only [Fields.base, Bool.and_eq_true] at hb
    exact base_get r i x m k hb.2 hg

/-- galaspec's field read: a step, the target, then the field. -/
theorem eval_select_run (d k : Nat) (x : Spec.Expr) (F : String) (s : Spec.St) (hs : s.steps = k + 1) :
    (Spec.eval ds (d + 1) (.select x F)).run.run s =
      (do Spec.getField ds (← Spec.eval ds d x) F).run.run { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]

/-! ### Sealed values' slot reads, galaspec's side -/

theorem caseFieldsOf_field : ∀ (fs' : List Spec.Field) (fl : List (String × BKind)), caseFieldsOf fs' = some fl →
    ∀ fld ∈ fs', ∃ b : BKind, (fld.name, b) ∈ fl ∧ fld.type = some (.name (kindName b.kind))
  | [], fl, _, fld, h => by cases h
  | f :: fs', fl, h, fld, hm => by
    simp only [caseFieldsOf, Option.bind_eq_bind] at h
    split at h
    · cases h
    · simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨t, ht, b, hb, r, hr, rfl⟩ := h
      rcases List.mem_cons.mp hm with rfl | hm
      · refine ⟨b, by simp, ?_⟩
        rw [ht]
        unfold bkindOf at hb
        split at hb <;> cases hb <;> rfl
      · obtain ⟨b', h1, h2⟩ := caseFieldsOf_field fs' r hr fld hm
        exact ⟨b', List.mem_cons_of_mem _ h1, h2⟩

theorem caseFieldsOf_names : ∀ (fs' : List Spec.Field) (fl : List (String × BKind)), caseFieldsOf fs' = some fl →
    fs'.map (·.name) = fl.map (·.1)
  | [], fl, h => by simp [caseFieldsOf] at h; subst h; rfl
  | f :: fs', fl, h => by
    simp only [caseFieldsOf, Option.bind_eq_bind] at h
    split at h
    · cases h
    · simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨t, -, b, -, r, hr, rfl⟩ := h
      simp [caseFieldsOf_names fs' r hr]

theorem casesOf_mem : ∀ (vs : List Spec.Variant) (n : Nat) (cs : Cases), casesOf n vs = some cs →
    ∀ C tag fl, cs.lookup C = some (tag, fl) →
      ∃ v, vs.find? (·.name == C) = some v ∧ caseFieldsOf v.fields = some fl
  | [], _, cs, h, C, tag, fl, hl => by simp [casesOf] at h; subst h; cases hl
  | v :: vs, n, cs, h, C, tag, fl, hl => by
    simp only [casesOf, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨fl', hfl, h⟩ := h
    split at h <;>
    · simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨cs', hcs, rfl⟩ := h
      simp only [List.lookup] at hl
      by_cases hc : C = v.name
      · subst hc
        simp at hl
        obtain ⟨-, rfl⟩ := hl
        exact ⟨v, by simp, hfl⟩
      · have : (C == v.name) = false := by simp [hc]
        rw [this] at hl
        obtain ⟨v', h1, h2⟩ := casesOf_mem vs _ cs' hcs C tag fl hl
        refine ⟨v', ?_, h2⟩
        simp only [List.find?_cons]
        have : (v.name == C) = false := by simp [Ne.symm hc]
        rw [this]; exact h1

/-- `casesOf`'s cases and the variants, each a case of the other's fields. -/
theorem casesOf_rel : ∀ (vs : List Spec.Variant) (n : Nat) (cs : Cases), casesOf n vs = some cs →
    (∀ c ∈ cs, ∃ v ∈ vs, caseFieldsOf v.fields = some c.2.2) ∧ (∀ v ∈ vs, ∃ c ∈ cs, caseFieldsOf v.fields = some c.2.2)
  | [], _, cs, h => by simp [casesOf] at h; subst h; simp
  | v :: vs, n, cs, h => by
    simp only [casesOf, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨fl', hfl, h⟩ := h
    split at h <;>
    · simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨cs', hcs, rfl⟩ := h
      obtain ⟨h1, h2⟩ := casesOf_rel vs _ cs' hcs
      refine ⟨fun c hc => ?_, fun w hw => ?_⟩
      · rcases List.mem_cons.mp hc with rfl | hc
        · exact ⟨v, List.mem_cons_self .., hfl⟩
        · obtain ⟨w, hw, h⟩ := h1 c hc; exact ⟨w, List.mem_cons_of_mem _ hw, h⟩
      · rcases List.mem_cons.mp hw with rfl | hw
        · exact ⟨_, List.mem_cons_self .., hfl⟩
        · obtain ⟨c, hc, h⟩ := h2 w hw; exact ⟨c, List.mem_cons_of_mem _ hc, h⟩

theorem addSlots_mem : ∀ (fl acc : List (String × BKind)) (x : String × BKind), x ∈ addSlots acc fl → x ∈ acc ∨ x ∈ fl
  | [], acc, x, h => .inl h
  | f :: fl, acc, x, h => by
    simp only [addSlots, List.foldl_cons] at h
    rcases addSlots_mem fl _ x h with h | h
    · split at h
      · exact .inl h
      · rcases List.mem_append.mp h with h | h
        · exact .inl h
        · simp at h; subst h; exact .inr (List.mem_cons_self ..)
    · exact .inr (List.mem_cons_of_mem _ h)

/-- A slot is some case's field. -/
theorem slotsOf_mem {cs : Cases} {x : String × BKind} (h : x ∈ slotsOf cs) : ∃ c ∈ cs, x ∈ c.2.2 := by
  unfold slotsOf at h
  suffices ∀ (cs : Cases) (acc : List (String × BKind)), x ∈ cs.foldl (fun acc c => addSlots acc c.2.2) acc →
      x ∈ acc ∨ ∃ c ∈ cs, x ∈ c.2.2 by
    rcases this cs [] h with h | h
    · cases h
    · exact h
  intro cs
  induction cs with
  | nil => intro acc h; exact .inl h
  | cons c cs ih =>
    intro acc h
    rcases ih _ h with h | ⟨c', hc', h⟩
    · rcases addSlots_mem c.2.2 acc x h with h | h
      · exact .inl h
      · exact .inr ⟨c, List.mem_cons_self .., h⟩
    · exact .inr ⟨c', List.mem_cons_of_mem _ hc', h⟩

theorem typed_baseGo (v : Spec.Val) : Typed (baseGo v) := by
  cases v <;> simp [Typed, baseGo, UInt]

theorem typed_zero (b : BKind) : Typed b.zero := by
  cases b <;> simp [Typed, BKind.zero, UInt]

theorem zero_bkind (ds : Spec.Decls) (b : BKind) (c : Spec.Core) :
    (Spec.zero ds 64 (kindName b.kind)).run.run c =
      (.ok (match b with | .int => .int 0 | .bool => .bool false | .str => .str ""), c) := by
  cases b <;> rfl

theorem kv_zero_bkind (b : BKind) :
    KV b.kind (match b with | .int => .int 0 | .bool => .bool false | .str => .str "") b.zero := by
  cases b
  · exact ⟨.int 0 (by decide), rfl⟩
  · exact ⟨.bool false, rfl⟩
  · exact ⟨.str "", rfl⟩

/-- **galaspec's read of a sealed value's slot `F`**: the case's field of that name, else the
    zero value of the slot's kind, as GoCore's slot holds (`slotGo`). -/
theorem bvals_length : ∀ {fl : List (String × BKind)} {vs : List Spec.Val}, BVals fl vs → vs.length = fl.length
  | [], [], _ => rfl
  | _ :: _, _ :: _, h => by simp [bvals_length h.2]
  | [], _ :: _, h | _ :: _, [], h => h.elim

theorem getField_sealed (ds : Spec.Decls) {T : String} {cs : Cases} (hT : sealedTable ds T = some cs)
    {c : String} {tag : Nat} {fl : List (String × BKind)} (hlk : cs.lookup c = some (tag, fl))
    {vs : List Spec.Val} (hbv : BVals fl vs) {F : String} {b : BKind} (hb : (slotsOf cs).lookup F = some b)
    (core : Spec.Core) :
    ∃ u w, (Spec.getField ds (.sealed T c vs) F).run.run core = (.ok u, core) ∧
      slotGo fl vs F b = .struct_ (immTy (kindTy b.kind)) [w] ∧ KV b.kind u w ∧ Typed w := by
  have hT' := hT
  unfold sealedTable at hT'
  obtain ⟨vsp, hvsp, hT'⟩ := Option.bind_eq_some_iff.mp hT'
  obtain ⟨cs, hcs, hT'⟩ := Option.bind_eq_some_iff.mp hT'
  split at hT'
  case isFalse => cases hT'
  rename_i hok
  cases hT'
  simp only [Bool.and_eq_true, slotsAgree, List.all_eq_true, decide_eq_true_eq, beq_iff_eq] at hok
  replace hok := hok.1
  obtain ⟨v, hv, hvf⟩ := casesOf_mem vsp 1 cs hcs c tag fl hlk
  have hcf : ds.caseFields T c = v.fields := by
    simp [Spec.Decls.caseFields, hvsp, hv]
  have hnames := caseFieldsOf_names v.fields fl hvf
  have hidx : v.fields.findIdx? (·.name == F) = fl.findIdx? (·.1 == F) := by
    have h1 : v.fields.findIdx? (·.name == F) = (v.fields.map (·.name)).findIdx? (· == F) := by
      rw [List.findIdx?_map]; rfl
    have h2 : fl.findIdx? (·.1 == F) = (fl.map (·.1)).findIdx? (· == F) := by
      rw [List.findIdx?_map]; rfl
    rw [h1, h2, hnames]
  have hlen : vs.length = fl.length := bvals_length hbv
  unfold Spec.getField
  simp only [hcf, hidx]
  cases hfi : fl.findIdx? (·.1 == F) with
  | some i =>
    obtain ⟨hil, hfe, -⟩ := List.findIdx?_eq_some_iff_getElem.mp hfi
    have hvi : vs[i]? = some vs[i] := List.getElem?_eq_getElem (by omega)
    simp only [hvi]
    have hFi : fl[i].1 = F := by simpa using hfe
    have hbi : fl[i].2 = b := by
      have hm : (fl[i].1, fl[i].2) ∈ fl := List.getElem_mem hil
      have := (hok.2 (c, tag, fl) (lookup_mem hlk)).2 (fl[i].1, fl[i].2) hm
      rw [hFi, hb] at this
      exact (Option.some.inj this).symm
    have hbv' := bvals_get hbv i fl[i].1 fl[i].2 (List.getElem?_eq_getElem hil)
    rw [hbi] at hbv'
    simp only [List.getD_eq_getElem?_getD, hvi, Option.getD_some] at hbv'
    obtain ⟨hvr, hk, -, -⟩ := bval_go hbv'
    refine ⟨vs[i], baseGo vs[i], rfl, ?_, kv_of_vrel hvr hk, typed_baseGo _⟩
    simp [slotGo, hfi, List.getD_eq_getElem?_getD, hvi]
  | none =>
    -- another case has the field: its type is the slot's kind
    obtain ⟨c', hc', hFc'⟩ := slotsOf_mem (lookup_mem hb)
    obtain ⟨v', hv', hvf'⟩ := (casesOf_rel vsp 1 cs hcs).1 c' hc'
    have hex : ∃ fld, vsp.findSome? (fun v => v.fields.find? (·.name == F)) = some fld := by
      have hn : (F, b) ∈ c'.2.2 := hFc'
      have hmn : F ∈ v'.fields.map (·.name) := by
        rw [caseFieldsOf_names _ _ hvf']; exact List.mem_map.mpr ⟨(F, b), hn, rfl⟩
      obtain ⟨fld, hfld, hfn⟩ := List.mem_map.mp hmn
      cases hfs : vsp.findSome? (fun v => v.fields.find? (·.name == F)) with
      | some fld' => exact ⟨fld', rfl⟩
      | none =>
        rw [List.findSome?_eq_none_iff] at hfs
        have := hfs v' hv'
        rw [List.find?_eq_none] at this
        exact absurd (by simpa using hfn) (this fld hfld)
    obtain ⟨fld, hfld⟩ := hex
    obtain ⟨v'', hv'', hfv''⟩ := List.exists_of_findSome?_eq_some hfld
    have hfm := List.mem_of_find?_eq_some hfv''
    have hfname : fld.name = F := by simpa using List.find?_some hfv''
    obtain ⟨c'', hc'', hvf''⟩ := (casesOf_rel vsp 1 cs hcs).2 v'' hv''
    obtain ⟨b'', hb''m, hty⟩ := caseFieldsOf_field v''.fields c''.2.2 hvf'' fld hfm
    have hbb : b'' = b := by
      have := (hok.2 c'' hc'').2 (fld.name, b'') hb''m
      rw [hfname, hb] at this
      exact (Option.some.inj this).symm
    subst hbb
    simp only [hvsp, Option.getD_some, hfld, Option.bind_some, hty]
    simp only [Spec.run_bind_eq, checkTy_kind ds b''.kind (Or.inl (by cases b'' <;> rfl)) core, zero_bkind]
    refine ⟨_, b''.zero, rfl, by simp [slotGo, hfi], kv_zero_bkind b'', typed_zero b''⟩

/-- **A slot read `x.F` of a sealed value**: Go's `l.F.Get()`, the case's field or the slot
    kind's zero value on both sides; galaspec spends a step and the target's, GoCore the
    target's and `Get`'s one. A panic of the target is the read's. -/
theorem selectS_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (hK : 9 ≤ K) (ih : ExprSim ds cx P K sg d)
    (κ : String → Option Kind) (x : Spec.Expr) (F : String) (T : String) (cs : Cases) (l : Expr) (b : BKind)
    (hlx : lowerC K sg κ x = some (.sealed_ T cs, l)) (hse : sg.se T = some cs) (hsel : selOK l = true)
    (hb : (slotsOf cs).lookup F = some b) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S b.kind (isLitE (.select x F)) s g ((Spec.eval ds (d + 1) (.select x F)).run.run s)
      ((evalExpr cx N env (.call (.selector (.selector l F) "Get") [] false)).run.run g) := by
  obtain ⟨hP, ⟨⟨pm, fi, hSOK⟩, hnd⟩, hT, p, hstd⟩ := hF.sealeds T cs hse
  have hid : ∀ y, l = .ident y → ∃ cell w, env.lookup y = some cell ∧ g.cells[cell]? = some w ∧
      (∀ what, w ≠ .poison what) ∧ y ≠ "_" := by
    intro y hy; subst hy
    rcases lowerC_ident K sg hlx with hb | ⟨hκ, hy⟩
    · cases hb
    · obtain ⟨b, cell, v, w, -, -, hc, hw, hkv, -⟩ := hi.inv.loc y _ hκ
      exact ⟨cell, w, hc, hw, kv_ne_poison hkv, hy⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  rw [eval_select_run ds d k' x F s hs, Spec.run_bind_eq]
  rcases d with _ | d
  · rw [eval_zero]; trivial
  have hNd : K * (d + 1) + K ≤ N := by
    have h2 : K * (d + 1 + 1) = K * (d + 1) + K := Nat.mul_succ K (d + 1)
    omega
  have h3 : K ≤ K * (d + 1) := Nat.le_mul_of_pos_right K (Nat.succ_pos d)
  have hE := fun N' (hN' : K * (d + 1) ≤ N') =>
    ih κ x (.sealed_ T cs) l hlx { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) N' hN'
  obtain ⟨i, hfi, hwi⟩ := sealedWs_slot hnd hb
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 17 := ⟨N - 17, by omega⟩
  have hgo := selValS_go hstd hSOK n env l F i hsel g hid hfi
  have h := hE (n + 11) (by omega)
  rcases hr : (Spec.eval ds (d + 1) x).run.run { s with steps := k' } with ⟨r, s'⟩
  rw [hr] at h
  cases r with
  | error e =>
    cases e with
    | panic pc mm =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h
      rw [hgo.2 _ g' hg]
      exact ⟨pv, g', rfl, hp, by rw [ho], hgf⟩
    | ret => exact h.elim
    | _ => trivial
  | ok v =>
    obtain ⟨w, g', hg, hkv, -, hsf, hgf, hsp⟩ := h
    obtain ⟨c, vs, ws, tag, fl, rfl, rfl, hlk, hbv, rfl⟩ := kv_sealed hkv
    obtain ⟨u, wu, hget, hslot, hku, hty⟩ := getField_sealed ds hT hlk hbv hb s'.toCore
    have hwi' := hwi fl vs tag
    rw [hslot] at hwi'
    obtain ⟨hwt, hmt⟩ := kv_typed hku hty
    have hsp' := hsp
    simp only [SpentN] at hsp'
    obtain ⟨j, hj⟩ : ∃ j, g'.steps = j + 1 := ⟨g'.steps - 1, by spent_omega⟩
    rw [hgo.1 _ (kindTy b.kind) wu g' j hg hwi' hj hwt hmt (kv_results hku)]
    simp only
    rw [Spec.run_liftM, hget]
    refine ⟨wu, _, rfl, hku, fun _ => hty.1, hsf, ?_, ?_⟩
    · exact gframe_trans hgf (gframe_trans (gframe_refl' g' j (by omega))
        (gframe_trans (gframe_push _ _ _) (gframe_push _ _ _)))
    · spent_omega

/-- **A field read `x.F`**: Go's `l.F` of a `var` field, `l.F.Get()` of a `val` one, `l` the
    lowered target (a local, a call): the field's value on both sides, related at its kind;
    galaspec spends a step and the target's, GoCore the target's and `Get`'s one. A panic
    of the target is the read's. -/
theorem select_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (hK : 9 ≤ K) (ih : ExprSim ds cx P K sg d)
    (κ : String → Option Kind) (x : Spec.Expr) (F : String) (k : Kind) (le : Expr)
    (hl : lowerC K sg κ (.select x F) = some (k, le)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.select x F)) s g ((Spec.eval ds (d + 1) (.select x F)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  rcases lowerC_select hl with ⟨S, fs, l, i, m, hlx, hst, hsel, hf, rfl⟩ | ⟨T, cs, l, b, hlx, hse, hsel, hb, rfl, rfl⟩
  case inr => exact selectS_sim3 ds cx P K sg d hF hK ih κ x F T cs l b hlx hse hsel hb s g env hi hsg N hN
  obtain ⟨-, ⟨⟨pm, fi, hso⟩, -⟩, hstab, -, p, hstd⟩ := hF.structs S fs hst
  unfold structTable at hstab
  obtain ⟨fs', hl', hk'⟩ := Option.bind_eq_some_iff.mp hstab
  obtain ⟨hgi, hfi⟩ := find_some hf
  have hid : ∀ y, l = .ident y → ∃ cell w, env.lookup y = some cell ∧ g.cells[cell]? = some w ∧
      (∀ what, w ≠ .poison what) ∧ y ≠ "_" := by
    intro y hy; subst hy
    rcases lowerC_ident K sg hlx with hb | ⟨hκ, hy⟩
    · cases hb
    · obtain ⟨b, cell, v, w, -, -, hc, hw, hkv, -⟩ := hi.inv.loc y _ hκ
      exact ⟨cell, w, hc, hw, kv_ne_poison hkv, hy⟩
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  rw [eval_select_run ds d k' x F s hs, Spec.run_bind_eq]
  rcases d with _ | d
  · rw [eval_zero]; trivial
  have hNd : K * (d + 1) + K ≤ N := by
    have h2 : K * (d + 1 + 1) = K * (d + 1) + K := Nat.mul_succ K (d + 1)
    omega
  have h3 : K ≤ K * (d + 1) := Nat.le_mul_of_pos_right K (Nat.succ_pos d)
  have hE := fun N' (hN' : K * (d + 1) ≤ N') =>
    ih κ x (.struct_ S fs) l hlx { s with steps := k' } g env hi (by show sg.S * k' ≤ g.steps; spent_omega) N' hN'
  cases m with
  | true =>
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 11 := ⟨N - 11, by omega⟩
    have hgo := selVar_go hstd hso n env l F i hsel g hid hfi
    have h := hE (n + 8) (by omega)
    rcases hr : (Spec.eval ds (d + 1) x).run.run { s with steps := k' } with ⟨r, s'⟩
    rw [hr] at h
    simp only [ite_true]
    cases r with
    | error e =>
      cases e with
      | panic pc mm =>
        obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h
        rw [hgo.2 _ g' hg]
        exact ⟨pv, g', rfl, hp, by rw [ho], hgf⟩
      | ret => exact h.elim
      | _ => trivial
    | ok v =>
      obtain ⟨w, g', hg, hkv, -, hsf, hgf, hsp⟩ := h
      obtain ⟨vs, ws, rfl, rfl, hfv⟩ := kv_struct hkv
      obtain ⟨vi, wi, hvi, hwi, hrel⟩ := fv_get fs vs ws i F true k hfv hgi
      simp only [ite_true] at hrel
      obtain ⟨hkvi, hty⟩ := hrel
      rw [hgo.1 ws wi g' hg hwi]
      simp only
      rw [Spec.run_liftM, getField_struct ds hl' hk' hf hvi]
      exact ⟨wi, g', rfl, hkvi, fun _ => hty.1, hsf, hgf, by spent_omega⟩
  | false =>
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 17 := ⟨N - 17, by omega⟩
    have hgo := selVal_go hstd hso n env l F i hsel g hid hfi
    have h := hE (n + 11) (by omega)
    rcases hr : (Spec.eval ds (d + 1) x).run.run { s with steps := k' } with ⟨r, s'⟩
    rw [hr] at h
    simp only [Bool.false_eq_true, ite_false]
    cases r with
    | error e =>
      cases e with
      | panic pc mm =>
        obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h
        rw [hgo.2 _ g' hg]
        exact ⟨pv, g', rfl, hp, by rw [ho], hgf⟩
      | ret => exact h.elim
      | _ => trivial
    | ok v =>
      obtain ⟨w, g', hg, hkv, -, hsf, hgf, hsp⟩ := h
      obtain ⟨vs, ws, rfl, rfl, hfv⟩ := kv_struct hkv
      obtain ⟨vi, wi, hvi, hwi, hrel⟩ := fv_get fs vs ws i F false k hfv hgi
      simp only [Bool.false_eq_true, ite_false] at hrel
      obtain ⟨w', rfl, hkvi, hty⟩ := hrel
      obtain ⟨hwt, hmt⟩ := kv_typed hkvi hty
      have hsp' := hsp
      simp only [SpentN] at hsp'
      obtain ⟨j, hj⟩ : ∃ j, g'.steps = j + 1 := ⟨g'.steps - 1, by spent_omega⟩
      rw [hgo.1 ws (kindTy k) w' g' j hg hwi hj hwt hmt (kv_results hkvi)]
      simp only
      rw [Spec.run_liftM, getField_struct ds hl' hk' hf hvi]
      refine ⟨w', _, rfl, hkvi, fun _ => hty.1, hsf, ?_, ?_⟩
      · exact gframe_trans hgf (gframe_trans (gframe_refl' g' j (by omega))
          (gframe_trans (gframe_push _ _ _) (gframe_push _ _ _)))
      · spent_omega

/-! ### Constructors -/

/-- A call-free part lowered to Go's identifier `x`: a local, or `true`/`false`. -/
theorem lowerE_idName (κ : String → Option Kind) (e : Spec.Expr) (k : Kind) (x : String)
    (h : lowerE κ e = some (k, .ident x)) : (κ x).isSome = true ∨ x = "true" ∨ x = "false" := by
  cases e with
  | lit l =>
    simp only [lowerE, Option.some.injEq] at h
    cases l with
    | bool b =>
      simp only [lowerLit, Prod.mk.injEq, Expr.ident.injEq] at h
      obtain ⟨-, h⟩ := h
      cases b <;> simp at h <;> simp [← h]
    | int v =>
      simp only [lowerLit, Prod.mk.injEq] at h
      obtain ⟨-, h⟩ := h
      split at h <;> cases h
    | str t => simp [lowerLit] at h
  | name y =>
    simp only [lowerE] at h
    split at h
    · cases h
    · obtain ⟨k', hk', h⟩ := Option.bind_eq_some_iff.mp h
      split at h
      · simp only [Option.some.injEq, Prod.mk.injEq, Expr.ident.injEq] at h
        obtain ⟨-, rfl⟩ := h
        simp [hk']
      · cases h
  | paren y =>
    simp only [lowerE, Option.map_eq_some_iff] at h
    obtain ⟨_, -, h⟩ := h; cases h
  | unary op y =>
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨_, -, _, -, h⟩ := h; cases h
  | binary op l r =>
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨_, -, _, -, _, -, h⟩ := h
    split at h
    · cases h
    · simp only [Option.pure_def, Option.some.injEq] at h; cases h
  | _ => simp [lowerE] at h

/-- A call-free part is never lowered to a selector. -/
theorem lowerE_noSel (κ : String → Option Kind) (e : Spec.Expr) (k : Kind) (a : Expr) (F : String)
    (h : lowerE κ e = some (k, .selector a F)) : False := by
  cases e with
  | lit l =>
    simp only [lowerE, Option.some.injEq] at h
    cases l with
    | bool b => simp [lowerLit] at h
    | int v =>
      simp only [lowerLit, Prod.mk.injEq] at h
      obtain ⟨-, h⟩ := h
      split at h <;> cases h
    | str t => simp [lowerLit] at h
  | name y =>
    simp only [lowerE] at h
    split at h
    · cases h
    · obtain ⟨k', -, h⟩ := Option.bind_eq_some_iff.mp h
      split at h <;> simp at h
  | paren y =>
    simp only [lowerE, Option.map_eq_some_iff] at h
    obtain ⟨_, -, h⟩ := h; cases h
  | unary op y =>
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
    obtain ⟨_, -, _, -, h⟩ := h; cases h
  | binary op l r =>
    simp only [lowerE, Option.bind_eq_bind, Option.bind_eq_some_iff] at h
    obtain ⟨_, -, _, -, _, -, h⟩ := h
    split at h
    · cases h
    · simp only [Option.pure_def, Option.some.injEq] at h; cases h
  | _ => simp [lowerE] at h

/-- **An expression lowered to Go's identifier `x`**: a local, or `true`/`false`. -/
theorem lowerC_idName {κ : String → Option Kind} {e : Spec.Expr} {k : Kind} {x : String}
    (h : lowerC K sg κ e = some (k, .ident x)) : (κ x).isSome = true ∨ x = "true" ∨ x = "false" := by
  have leaf : ∀ e', lowerLeaf K κ e' = some (k, .ident x) → (κ x).isSome = true ∨ x = "true" ∨ x = "false" :=
    fun e' hl => by
      unfold lowerLeaf at hl; split at hl
      · exact lowerE_idName κ e' k x (lowerX_some hl).2
      · cases hl
  rcases lowerC_ident K sg h with hb | ⟨hκ, -⟩
  · match e, h with
    | .lit _, h => exact leaf _ (by simpa only [lowerC] using h)
    | .name y, h =>
      rcases lowerC_name h with ⟨hκ, -, -, he⟩ | hl
      · cases he; simp [hκ]
      · exact leaf _ hl
    | .paren y, h =>
      simp only [lowerC] at h; split at h
      · simp only [Option.map_eq_some_iff] at h; obtain ⟨_, -, h⟩ := h; cases h
      · exact leaf _ h
    | .unary op y, h =>
      simp only [lowerC] at h; split at h
      · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
        obtain ⟨_, -, _, -, h⟩ := h; cases h
      · exact leaf _ h
    | .binary op l r, h =>
      simp only [lowerC] at h; split at h
      · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
        obtain ⟨_, -, _, -, _, -, h⟩ := h
        split at h
        · cases h
        · simp only [Option.pure_def, Option.some.injEq] at h; cases h
      · exact leaf _ h
    | .call (.name f) args, h =>
      cases hsf : sg f with
      | some _ => obtain ⟨-, _, _, -, -, he⟩ := lowerC_call K sg (by rw [hsf]; rfl) h; cases he
      | none => rcases lowerC_ctor_shape K sg hsf h with ⟨_, _, he⟩ | ⟨_, he⟩ <;> cases he
    | .ifExpr c a b, h =>
      obtain ⟨_, -, -, -, he⟩ := lowerC_ifExpr K sg h; simp [iife] at he
    | .select y F, h =>
      rcases lowerC_select h with ⟨_, _, _, _, m, -, -, -, -, he⟩ | ⟨_, _, _, _, -, -, -, -, -, he⟩
      · revert he; cases m <;> simp
      · cases he
    | .call (.lit _) _, h | .call (.unary ..) _, h | .call (.binary ..) _, h
    | .call (.call ..) _, h | .call (.select ..) _, h | .call (.paren _) _, h
    | .call (.tuple _) _, h | .call (.ifExpr ..) _, h | .call (.mtch ..) _, h
    | .call (.block _) _, h | .call (.ifStmt ..) _, h | .call (.ret _) _, h
    | .call (.assign ..) _, h | .call (.incdec ..) _, h | .call (.decl ..) _, h
    | .call (.interp _) _, h | .call (.lambda ..) _, h | .call (.named ..) _, h
    | .call (.unsupported _) _, h
    | .tuple _, h | .mtch .., h | .block _, h | .ifStmt .., h | .ret _, h | .assign .., h
    | .incdec .., h | .decl .., h | .lambda .., h | .named .., h
    | .unsupported _, h => simp [lowerC] at h
    | .interp _, h =>
      obtain ⟨-, _, _, -, ⟨-, he⟩ | ⟨-, -, -, -, he⟩⟩ := lowerC_interp h <;> cases he
  · simp [hκ]

/-- **An expression lowered to a selector `a.F`**: a field read, its target, if a name, a
    local. -/
theorem lowerC_selName {κ : String → Option Kind} {e : Spec.Expr} {k : Kind} {a : Expr} {F : String}
    (h : lowerC K sg κ e = some (k, .selector a F)) : ∀ q, a = .ident q → (κ q).isSome = true := by
  intro q hq; subst hq
  have leaf : ∀ e', lowerLeaf K κ e' = some (k, .selector (.ident q) F) → False := fun e' hl => by
    unfold lowerLeaf at hl; split at hl
    · exact lowerE_noSel κ e' k _ F (lowerX_some hl).2
    · cases hl
  match e, h with
  | .lit _, h => exact (leaf _ (by simpa only [lowerC] using h)).elim
  | .name y, h =>
    rcases lowerC_name h with ⟨-, -, -, he⟩ | hl
    · cases he
    · exact (leaf _ hl).elim
  | .paren y, h =>
    simp only [lowerC] at h; split at h
    · simp only [Option.map_eq_some_iff] at h; obtain ⟨_, -, h⟩ := h; cases h
    · exact (leaf _ h).elim
  | .unary op y, h =>
    simp only [lowerC] at h; split at h
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨_, -, _, -, h⟩ := h; cases h
    · exact (leaf _ h).elim
  | .binary op l r, h =>
    simp only [lowerC] at h; split at h
    · simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h
      obtain ⟨_, -, _, -, _, -, h⟩ := h
      split at h
      · cases h
      · simp only [Option.pure_def, Option.some.injEq] at h; cases h
    · exact (leaf _ h).elim
  | .call (.name f) args, h =>
    cases hsf : sg f with
    | some _ => obtain ⟨-, _, _, -, -, he⟩ := lowerC_call K sg (by rw [hsf]; rfl) h; cases he
    | none => rcases lowerC_ctor_shape K sg hsf h with ⟨_, _, he⟩ | ⟨_, he⟩ <;> cases he
  | .ifExpr c a b, h =>
    obtain ⟨_, -, -, -, he⟩ := lowerC_ifExpr K sg h; simp [iife] at he
  | .select y F', h =>
    rcases lowerC_select h with ⟨S, fs, l, _, m, hlx, -, -, -, he⟩ | ⟨_, _, _, _, -, -, -, -, -, he⟩
    · cases m with
      | true =>
        simp only [ite_true, Expr.selector.injEq] at he
        obtain ⟨rfl, -⟩ := he
        rcases lowerC_ident K sg hlx with hb | ⟨hκ, -⟩
        · cases hb
        · simp [hκ]
      | false => simp at he
    · cases he
  | .call (.lit _) _, h | .call (.unary ..) _, h | .call (.binary ..) _, h
  | .call (.call ..) _, h | .call (.select ..) _, h | .call (.paren _) _, h
  | .call (.tuple _) _, h | .call (.ifExpr ..) _, h | .call (.mtch ..) _, h
  | .call (.block _) _, h | .call (.ifStmt ..) _, h | .call (.ret _) _, h
  | .call (.assign ..) _, h | .call (.incdec ..) _, h | .call (.decl ..) _, h
  | .call (.interp _) _, h | .call (.lambda ..) _, h | .call (.named ..) _, h
  | .call (.unsupported _) _, h
  | .tuple _, h | .mtch .., h | .block _, h | .ifStmt .., h | .ret _, h | .assign .., h
  | .incdec .., h | .decl .., h | .lambda .., h | .named .., h
  | .unsupported _, h => simp [lowerC] at h
  | .interp _, h =>
    obtain ⟨-, _, _, -, ⟨-, he⟩ | ⟨-, -, -, -, he⟩⟩ := lowerC_interp h <;> cases he

/-- **A lowered expression names no generic function** (`std.NewImmutable`'s argument needs
    no type argument inferred from it): its names are locals or `true`/`false`. -/
theorem genericRef_low {κ : String → Option Kind} {e : Spec.Expr} {k : Kind} {le : Expr}
    (hl : lowerC K sg κ e = some (k, le)) {c : Spec.Core} {g : St} {env : Env}
    (hi : Inv3 cx P sg κ c g env) : genericRef? cx env le = none := by
  have hloc : ∀ y, (κ y).isSome = true → (env.lookup y).isSome = true := fun y hy => by
    obtain ⟨k', hk'⟩ := Option.isSome_iff_exists.mp hy
    obtain ⟨-, cell, -, -, -, -, hc, -⟩ := hi.inv.loc y k' hk'
    simp [hc]
  cases le with
  | ident x =>
    rcases lowerC_idName K sg hl with hx | rfl | rfl
    · simp [genericRef?, hloc x hx]
    · obtain ⟨hl1, p', hp, -, hno⟩ := hi.inv.pre.2 "true" (by simp)
      simp [genericRef?, hl1, hi.tenv, hno]
    · obtain ⟨hl1, p', hp, -, hno⟩ := hi.inv.pre.2 "false" (by simp)
      simp [genericRef?, hl1, hi.tenv, hno]
  | selector a F =>
    cases a with
    | ident q => simp [genericRef?, hloc q (lowerC_selName K sg hl q rfl)]
    | _ => rfl
  | _ => rfl

theorem lowerArgs_length (κ : String → Option Kind) : ∀ (ks : List Kind) (args : List Spec.Expr) (las : List Expr),
    lowerArgs K sg κ ks args = some las → las.length = ks.length
  | [], [], las, h => by simp only [lowerArgs, Option.some.injEq] at h; subst h; rfl
  | k :: ks, a :: as, las, h => by
    simp only [lowerArgs] at h
    split at h
    · cases h
    · split at h
      · split at h
        · simp only [Option.map_eq_some_iff] at h
          obtain ⟨ls, hls, rfl⟩ := h
          simp [lowerArgs_length κ ks as ls hls]
        · cases h
      · cases h
  | [], _ :: _, _, h | _ :: _, [], _, h => by simp [lowerArgs] at h

theorem lowerArgs_mem (κ : String → Option Kind) : ∀ (ks : List Kind) (args : List Spec.Expr) (las : List Expr),
    lowerArgs K sg κ ks args = some las → ∀ la ∈ las, ∃ a k, lowerC K sg κ a = some (k, la)
  | [], [], las, h => by simp only [lowerArgs, Option.some.injEq] at h; subst h; simp
  | k :: ks, a :: as, las, h => by
    simp only [lowerArgs] at h
    split at h
    · cases h
    · split at h
      · rename_i k' l hl
        split at h
        · simp only [Option.map_eq_some_iff] at h
          obtain ⟨ls, hls, rfl⟩ := h
          intro la hla
          simp only [List.mem_cons] at hla
          rcases hla with rfl | hla
          · exact ⟨a, k', hl⟩
          · exact lowerArgs_mem κ ks as ls hls la hla
        · cases h
      · cases h
  | [], _ :: _, _, h | _ :: _, [], _, h => by simp [lowerArgs] at h

theorem wrapArgs_length : ∀ (fs : Fields) (las : List Expr), las.length = fs.kinds.length →
    (wrapArgs fs las).length = fs.kinds.length
  | .nil, _, _ => rfl
  | .cons _ _ _ r, a :: as, h => by
    simp only [Fields.kinds, List.length_cons, Nat.add_right_cancel_iff] at h
    simp [wrapArgs, Fields.kinds, wrapArgs_length r as h]
  | .cons _ _ _ _, [], h => by simp [Fields.kinds] at h

theorem kinds_tys_length : ∀ {fs : Fields}, fs.kinds.length = fs.tys.length
  | .nil => rfl
  | .cons _ _ _ r => by simp [Fields.kinds, Fields.tys, kinds_tys_length (fs := r)]

/-- A field type's kind names it, and galaspec checks it as a type. -/
theorem tyKindD_some : ∀ (d : Nat) (t : Spec.Ty) (k : Kind), tyKindD ds d t = some k →
    t = .name (kindName k) ∧ SpecK ds k
  | 0, t, k, h => ⟨tyKindS_some h, Or.inl (tyKindS_base h)⟩
  | d + 1, t, k, h => by
    unfold tyKindD at h
    split at h
    · rename_i k' hk'; cases h; exact ⟨tyKindS_some hk', Or.inl (tyKindS_base hk')⟩
    · split at h
      · rename_i S _
        split at h
        · rename_i l hl
          simp only [Option.map_eq_some_iff] at h
          obtain ⟨fs, -, rfl⟩ := h
          exact ⟨rfl, Or.inr (Or.inl (by simp [kindName, hl]))⟩
        · simp only [Option.map_eq_some_iff] at h
          obtain ⟨cs, hcs, rfl⟩ := h
          exact ⟨rfl, Or.inr (Or.inr (sealedTable_lookup hcs))⟩
      · cases h

/-- A struct's fields as kinds are each of a type galaspec checks. -/
theorem kindFields_types {d : Nat} : ∀ (fs' : List Spec.Field) (fs : Fields), kindFieldsD ds d fs' = some fs →
    ∀ f ∈ fs', ∃ k, SpecK ds k ∧ f.type = some (.name (kindName k))
  | [], _, _, f, hf => by simp at hf
  | f0 :: fs', fs, h, f, hf => by
    simp only [kindFieldsD, fieldsWith, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨t, ht, k, hk, r, hr, rfl⟩ := h
    simp only [List.mem_cons] at hf
    rcases hf with rfl | hf
    · exact ⟨k, (tyKindD_some ds d t k hk).2, by rw [ht, (tyKindD_some ds d t k hk).1]⟩
    · exact kindFields_types fs' r hr f hf

theorem kindFields_length {tk : Spec.Ty → Option Kind} : ∀ (fs' : List Spec.Field) (fs : Fields),
    fieldsWith tk fs' = some fs → fs'.length = fs.kinds.length
  | [], fs, h => by simp only [fieldsWith, Option.some.injEq] at h; subst h; rfl
  | f :: fs', fs, h => by
    simp only [fieldsWith, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq] at h
    obtain ⟨t, -, k, -, r, hr, rfl⟩ := h
    simp [Fields.kinds, kindFields_length fs' r hr]

/-- **galaspec's `construct`** of a struct whose fields have kinds, one value per field: the
    values. -/
theorem construct_ok (S : String) {d : Nat} {fs' : List Spec.Field} {fs : Fields}
    (hk : kindFieldsD ds d fs' = some fs) (vs : List Spec.Val) (hl : vs.length = fs'.length) (c : Spec.Core) :
    (Spec.construct ds S fs' vs).run.run c = (.ok vs, c) := by
  unfold Spec.construct
  rw [Spec.run_bind_eq, forIn_fold _ (fun _ _ => PUnit.unit)
    (fun f => ∃ k, SpecK ds k ∧ f.type = some (.name (kindName k))) ?step _ _ _ (kindFields_types ds fs' fs hk)]
  case step =>
    rintro f u c' ⟨k, hkb, ht⟩
    simp only [Spec.run_bind_eq, run_discard, Spec.checkOptTy, ht, checkTy_kind ds k hkb]
    rfl
  simp [hl]
  rfl

/-- galaspec's constructor call: a step, the fields' arguments, the struct. -/
theorem eval_ctor_run (d k : Nat) (f : String) (args : List Spec.Expr) (fs' : List Spec.Field) (s : Spec.St)
    (hs : s.steps = k + 1) (hres : Spec.resolve ds s.locals s.globals f = .struct_ f fs') :
    (Spec.eval ds (d + 1) (.call (.name f) args)).run.run s =
      (do pure (Spec.Val.struct_ f (← Spec.construct ds f fs' (← Spec.fieldArgs ds d fs' args)))).run.run
        { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  simp only [Spec.run_liftM, Spec.run_getCore]
  rw [show s.globals = ({ s with steps := k } : Spec.St).globals from rfl,
    show s.locals = ({ s with steps := k } : Spec.St).locals from rfl] at hres
  simp only [hres, Spec.run_bind_eq, Spec.run_liftM]

/-- **`std.NewImmutable(la)`**: `la`'s value `w`, related to a value of a base kind `k`,
    wrapped: one step and a new cell. Or `la`'s stop. -/
theorem newImm_go {p : PkgCtx} (hs : StdOK cx p) (q : Nat) (env : Env) (la : Expr) (g : St)
    (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hgr : genericRef? cx env la = none) :
    (∀ w g' v k j, (evalExpr cx (q + 10) env la).run.run g = (.ok w, g') → KV k v w → KindOK cx k →
      8 * k.depth ≤ q → g'.steps = j + 1 →
      (evalExpr cx (q + 13) env (.call newImmSel [la] false)).run.run g =
        (.ok (.struct_ (immTy (kindTy k)) [defaultVal w]),
          { g' with steps := j, cells := g'.cells.push (defaultVal w), types := g'.types.push (kindTy k) })) ∧
    (∀ er g', (evalExpr cx (q + 10) env la).run.run g = (.error er, g') →
      (evalExpr cx (q + 13) env (.call newImmSel [la] false)).run.run g = (.error er, g')) := by
  rw [show q + 13 = (q + 12) + 1 from rfl, evalExpr_call, grun_bind,
    show q + 12 = (q + 10) + 2 from rfl, evalCall_newImm hs (q + 10) env la g hq himp hgr, grun_bind]
  refine ⟨fun w g' v k j hr hkv hko hd hj => ?_, fun er g' hr => ?_⟩
  · have hargs : (evalArgs cx (q + 10 + 1) env [la]).run.run g = (.ok [w], g') := by
      simp only [evalArgs, grun_bind, hr]; rw [kv_results hkv]; rfl
    rw [hargs]
    simp only
    cases k with
    | struct_ S fs =>
      obtain ⟨vs, ws, rfl, rfl, -⟩ := kv_struct hkv
      rw [callValue_newImm_struct hs q _ hko hd ws g' j hj]
      rfl
    | sealed_ T cs =>
      obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv
      rw [callValue_newImm_sealed hs q _ hko hd ws g' j hj]
      rfl
    | _ =>
      obtain ⟨hv, hk⟩ := kv_vrel rfl hkv
      rw [callValue_newImm_kind hs q _ hv hk g' j hj]
      rfl
  · have hargs : (evalArgs cx (q + 10 + 1) env [la]).run.run g = (.error er, g') := by
      simp only [evalArgs, grun_bind, hr]
    rw [hargs]

/-- A value's results agree, related by `R`: both states framed, GoCore spending no more. -/
def VRes (sf : Nat) (R : Spec.Val → Val → Prop) (s : Spec.St) (g : St) :
    Except Spec.Stop Spec.Val × Spec.St → Except Stop Val × St → Prop
  | (.ok v, s'), r => ∃ u g', r = (.ok u, g') ∧ R v u ∧ SFrame s.toCore s'.toCore ∧ GFrame g g' ∧ Spent sf s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

/-- What a field of a constructed struct holds, as `FV` says. -/
def FEntry (mu : Bool) (kf : Kind) (v : Spec.Val) (u : Val) : Prop :=
  if mu then KV kf v u ∧ Typed u else ∃ w', u = .struct_ (immTy (kindTy kf)) [w'] ∧ KV kf v w' ∧ Typed w'

/-- A constructor's fields' results agree, field by field (`FV`). -/
def CRes (sf : Nat) (fs : Fields) (s : Spec.St) (g : St) :
    Except Spec.Stop (List Spec.Val) × Spec.St → Except Stop (List Val) × St → Prop
  | (.ok vs, s'), r => ∃ us g', r = (.ok us, g') ∧ FV fs vs us ∧ SFrame s.toCore s'.toCore ∧
      GFrame g g' ∧ Spent sf s s' g g'
  | (.error (.panic pc m), s'), r => PanOK s g pc m s' r
  | (.error (.ret _), _), _ => False
  | _, _ => True

/-- **One field of a constructor**: its argument, converted to the field's Go type (a `val`
    field's wrapped by `std.NewImmutable` first). -/
theorem elem_sim (d : Nat) (ih : ExprSim ds cx P K sg d) (κ : String → Option Kind) {p : PkgCtx}
    (hstd : StdOK cx p) (mu : Bool) (kf : Kind) (hkf : KindOK cx kf) (a : Spec.Expr) (la : Expr)
    (hl : lowerC K sg κ a = some (kf, la)) (s : Spec.St) (g : St) (env : Env) (hi : Inv3 cx P sg κ s.toCore g env)
    (hsg : sg.S * s.steps ≤ g.steps) (hq : env.lookup "std" = none) (himp : importOf cx env "std" = some stdPath)
    (hgr : genericRef? cx env la = none) (q : Nat) (hqd : K * d ≤ q + 10) (hdq : 8 * kf.depth ≤ q) :
    VRes sg.S (FEntry mu kf) s g ((Spec.eval ds d a).run.run s)
      ((do convert cx (q + 13) (fieldTy mu kf) (← evalExpr cx (q + 13) env
        (if mu then la else .call newImmSel [la] false))).run.run g) := by
  rw [grun_bind]
  cases mu with
  | true =>
    simp only [ite_true, fieldTy]
    have h := ih κ a kf la hl s g env hi hsg (q + 13) (by omega)
    rcases hr : (Spec.eval ds d a).run.run s with ⟨r, s'⟩
    rw [hr] at h
    cases r with
    | error e =>
      cases e with
      | panic pc m => obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h; rw [hg]; exact ⟨pv, g', rfl, hp, ho, hgf⟩
      | ret => exact h.elim
      | _ => trivial
    | ok v =>
      obtain ⟨w, g', hg, hkv, -, hsf, hgf, hsp⟩ := h
      rw [hg]
      simp only
      rw [show q + 13 = (q + 11) + 2 from rfl, convert_kv cx (q + 11) hkv g']
      obtain ⟨hkd, hnu, hnb, hns⟩ := kv_default hkv
      exact ⟨_, g', rfl, by simp only [FEntry, ite_true]; exact ⟨hkd, hnu, hnb, hns⟩, hsf, hgf, hsp.weak⟩
  | false =>
    simp only [Bool.false_eq_true, ite_false, fieldTy]
    have hgo := newImm_go cx hstd q env la g hq himp hgr
    have h := ih κ a kf la hl s g env hi hsg (q + 10) hqd
    rcases hr : (Spec.eval ds d a).run.run s with ⟨r, s'⟩
    rw [hr] at h
    cases r with
    | error e =>
      cases e with
      | panic pc m =>
        obtain ⟨pv, g', hg, hp, ho, hgf⟩ := h
        rw [hgo.2 _ g' hg]
        exact ⟨pv, g', rfl, hp, ho, hgf⟩
      | ret => exact h.elim
      | _ => trivial
    | ok v =>
      obtain ⟨w, g', hg, hkv, -, hsf, hgf, hsp⟩ := h
      have hsp' := hsp
      simp only [SpentN] at hsp'
      obtain ⟨j, hj⟩ : ∃ j, g'.steps = j + 1 := ⟨g'.steps - 1, by omega⟩
      rw [hgo.1 w g' v kf j hg hkv hkf hdq hj]
      simp only
      have hc := convert_same cx (q + 12) (.struct_ (immTy (kindTy kf)) [defaultVal w])
        { g' with steps := j, cells := g'.cells.push (defaultVal w), types := g'.types.push (kindTy kf) } rfl
      simp only [Val.ty] at hc
      rw [hc]
      obtain ⟨hkd, hnu, hnb, hns⟩ := kv_default hkv
      refine ⟨_, _, rfl, ?_, hsf, ?_, ?_⟩
      · simp only [FEntry, Bool.false_eq_true, ite_false]
        exact ⟨defaultVal w, rfl, hkd, hnu, hnb, hns⟩
      · exact gframe_trans hgf (gframe_trans (gframe_refl' g' j (by omega)) (gframe_push _ _ _))
      · simp only [Spent]; omega

/-- **A constructor's arguments**, left to right on both sides: galaspec evaluates them,
    GoCore each one and converts it to its field's type in turn (`evalConv`). -/
theorem conv_sim (d : Nat) (hK : 9 ≤ K) (ih : ExprSim ds cx P K sg d) (κ : String → Option Kind) {p : PkgCtx}
    (hstd : StdOK cx p) :
    ∀ (fs : Fields) (args : List Spec.Expr) (las : List Expr), FieldsOK cx fs → 8 * fs.depth + 9 ≤ K →
    lowerArgs K sg κ fs.kinds args = some las →
    ∀ (s : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ s.toCore g env → sg.S * s.steps ≤ g.steps →
    env.lookup "std" = none → importOf cx env "std" = some stdPath →
    (∀ la ∈ las, genericRef? cx env la = none) →
    ∀ m, K * d + 4 ≤ m →
    CRes sg.S fs s g ((Spec.evalList ds d args).run.run s) ((evalConv cx m env (fs.tys.zip (wrapArgs fs las))).run.run g)
  | .nil, [], las, _, _, h, s, g, env, _, _, _, _, _, m, _ => by
    simp only [Fields.kinds, lowerArgs, Option.some.injEq] at h; subst h
    rw [evalList_nil_run]
    exact ⟨[], g, rfl, trivial, sframe_refl _, gframe_refl g, by simp [Spent]⟩
  | .cons x mu kf r, a :: as, las, hb, hdK, h, s, g, env, hi, hsg, hq, himp, hgr, m, hm => by
    simp only [Fields.kinds, lowerArgs] at h
    split at h
    · cases h
    split at h
    · rename_i k' l hl
      split at h
      · rename_i hk; subst hk
        simp only [Option.map_eq_some_iff] at h
        obtain ⟨ls, hls, rfl⟩ := h
        simp only [FieldsOK] at hb
        have hdd : 8 * k'.depth + 9 ≤ K ∧ 8 * r.depth + 9 ≤ K := by simp only [Fields.depth] at hdK; omega
        rcases d with _ | d
        · rw [evalList_cons_run, eval_zero]; trivial
        obtain ⟨q, rfl⟩ : ∃ q, m = q + 13 := ⟨m - 13, by
          have : K ≤ K * (d + 1) := Nat.le_mul_of_pos_right K (Nat.succ_pos d)
          omega⟩
        have hE := elem_sim ds cx P K sg (d + 1) ih κ hstd mu k' hb.1 a l hl s g env hi hsg hq himp
          (hgr l (by simp)) q (by omega) (by
            have : K ≤ K * (d + 1) := Nat.le_mul_of_pos_right K (Nat.succ_pos d)
            omega)
        rw [evalList_cons_run]
        simp only [Fields.tys, wrapArgs, List.zip_cons_cons, evalConv, List.mapM_cons]
        rw [grun_bind]
        rcases hra : (Spec.eval ds (d + 1) a).run.run s with ⟨ra, sa⟩
        rw [hra] at hE
        cases ra with
        | error e =>
          cases e with
          | panic pc mm =>
            obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hE
            rw [hg]; exact ⟨pv, g', rfl, hp, ho, hgf⟩
          | ret => exact hE.elim
          | _ => trivial
        | ok v =>
          obtain ⟨u, ga, hg, hent, hsfa, hgfa, hspa⟩ := hE
          rw [hg]
          simp only
          have hR := conv_sim (d + 1) hK ih κ hstd r as ls hb.2 hdd.2 hls sa ga env (inv3_frame hi hsfa hgfa)
            (spent_le hspa hsg) hq himp (fun la hla => hgr la (by simp [hla])) (q + 13) hm
          rw [grun_bind]
          rcases hrr : (Spec.evalList ds (d + 1) as).run.run sa with ⟨rr, sr⟩
          rw [hrr] at hR
          simp only [evalConv] at hR
          cases rr with
          | error e =>
            cases e with
            | panic pc mm =>
              obtain ⟨pv, g', hg', hp, ho, hgf⟩ := hR; rw [hg']
              exact ⟨pv, g', rfl, hp, by rw [ho, (sframe_parts hsfa).2.2], gframe_trans hgfa hgf⟩
            | ret => exact hR.elim
            | _ => trivial
          | ok vs =>
            obtain ⟨us, gr, hg', hfv, hsfr, hgfr, hspr⟩ := hR
            rw [hg']
            refine ⟨u :: us, gr, rfl, ⟨by simpa [FEntry] using hent, hfv⟩, sframe_trans hsfa hsfr,
              gframe_trans hgfa hgfr, spent_trans hspa hspr⟩
      · cases h
    · cases h
  | .nil, _ :: _, _, _, _, h, _, _, _, _, _, _, _, _, _, _ | .cons .., [], _, _, _, h, _, _, _, _, _, _, _, _, _, _ => by
    simp [Fields.kinds, lowerArgs] at h

theorem ctor_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (hK : 9 ≤ K) (ih : ExprSim ds cx P K sg d)
    (κ : String → Option Kind) (f : String) (args : List Spec.Expr) (k : Kind) (le : Expr) (hsf : sg f = none)
    (hst' : (sg.st f).isSome = true)
    (hl : lowerC K sg κ (.call (.name f) args) = some (k, le)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.call (.name f) args)) s g ((Spec.eval ds (d + 1) (.call (.name f) args)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨hκ, -, htmp, hstdκ, fs, las, hst, hdK, rfl, hlas, rfl⟩ := lowerC_ctor K sg hsf hst' hl
  obtain ⟨hP, ⟨⟨pm, fi, hso⟩, hnd, hfok⟩, hstab, hfn, p, hstd⟩ := hF.structs f fs hst
  unfold structTable at hstab
  obtain ⟨fs', hl', hk'⟩ := Option.bind_eq_some_iff.mp hstab
  obtain ⟨hna, hlen⟩ := lowerArgs_facts K sg κ fs.kinds args las hlas
  have hlen' := kindFields_length fs' fs hk'
  have hle : env.lookup f = none := (hi.closed f hκ).2 htmp
  have hq : env.lookup "std" = none := (hi.closed "std" hstdκ).2 (by decide)
  have himp := hi.std f fs hst
  have hgr : ∀ la ∈ las, genericRef? cx env la = none := fun la hla => by
    obtain ⟨a, k', ha⟩ := lowerArgs_mem K sg κ fs.kinds args las hlas la hla
    exact genericRef_low cx P K sg ha hi
  have hres : Spec.resolve ds s.locals s.globals f = .struct_ f fs' := by
    have h1 := (hi.closed f hκ).1
    have h2 := hi.globals f (Or.inr (Or.inl (by rw [hst]; rfl)))
    simp [Spec.resolve, Spec.lookupVar, h1, h2, hfn, hl']
  have hwl : (wrapArgs fs las).length = fs.tys.length := by
    rw [wrapArgs_length fs las (by have := lowerArgs_length K sg κ _ _ _ hlas; omega), kinds_tys_length]
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  rw [eval_ctor_run ds d k' f args fs' s hs hres]
  have hK1 : K ≤ K * (d + 1) := Nat.le_mul_of_pos_right K (Nat.succ_pos d)
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 9 := ⟨N - 9, by omega⟩
  rw [evalExpr_ctor hstd hso hnd hfok n (by omega) env (hi.pkg.trans hP) hle hi.tenv (wrapArgs fs las) hwl g, grun_bind]
  have hC := conv_sim ds cx P K sg d hK ih κ hstd fs args las hfok hdK hlas { s with steps := k' } g env hi
    (by show sg.S * k' ≤ g.steps; spent_omega) hq himp hgr (n + 7) (by have h2 : K * (d + 1) = K * d + K := Nat.mul_succ K d; omega)
  have htys : ∀ j < (fs'.map (·.name)).length, ∃ t, (fs'.map (·.type)).getD j none = some (.name t) := by
    intro j hj
    simp only [List.length_map] at hj
    obtain ⟨k₀, -, ht⟩ := kindFields_types ds fs' fs hk' fs'[j] (List.getElem_mem hj)
    refine ⟨kindName k₀, ?_⟩
    simp [List.getD_eq_getElem?_getD, hj, ht]
  rw [Spec.run_bind_eq, show (Spec.fieldArgs ds d fs' args).run.run { s with steps := k' } =
      (Spec.evalList ds d args).run.run { s with steps := k' } from by
    rw [Spec.fieldArgs.eq_def]
    exact bindArgs_posF ds d _ _ _ true args hna (by simp [hlen, hlen']) htys _]
  rcases hr : (Spec.evalList ds d args).run.run { s with steps := k' } with ⟨r, s'⟩
  rw [hr] at hC
  cases r with
  | error e =>
    cases e with
    | panic pc mm =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hC
      rw [hg]; exact ⟨pv, g', rfl, hp, by rw [ho], hgf⟩
    | ret => exact hC.elim
    | _ => trivial
  | ok vs =>
    obtain ⟨us, gr, hg, hfv, hsf, hgf, hsp⟩ := hC
    rw [hg]
    simp only
    have hvl : vs.length = fs'.length := by
      rw [evalList_length ds d args _ vs s' hr, hlen, hlen']
    rw [Spec.run_bind_eq, Spec.run_liftM, construct_ok ds f hk' vs hvl]
    refine ⟨_, gr, rfl, by simpa [KV] using hfv, fun _ => by simp [UInt], hsf, hgf, ?_⟩
    spent_omega

/-- A sealed case's fields as `caseFieldsOf` reads them: one per field, each of a base kind's type. -/
theorem caseFieldsOf_facts : ∀ (fs' : List Spec.Field) (fl : List (String × BKind)), caseFieldsOf fs' = some fl →
    fs'.length = fl.length ∧ ∀ f ∈ fs', ∃ b : BKind, f.type = some (.name (kindName b.kind))
  | [], fl, h => by simp [caseFieldsOf] at h; subst h; exact ⟨rfl, by simp⟩
  | f :: fs', fl, h => by
    simp only [caseFieldsOf, Option.bind_eq_bind] at h
    split at h
    · cases h
    · simp only [Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq] at h
      obtain ⟨t, ht, b, hb, r, hr, rfl⟩ := h
      obtain ⟨h1, h2⟩ := caseFieldsOf_facts fs' r hr
      refine ⟨by simp [h1], fun f' hf' => ?_⟩
      rcases List.mem_cons.mp hf' with rfl | hf'
      · refine ⟨b, ?_⟩
        rw [ht]
        unfold bkindOf at hb
        split at hb <;> cases hb <;> rfl
      · exact h2 f' hf'

theorem construct_okS (name : String) {fs' : List Spec.Field} {fl : List (String × BKind)}
    (hk : caseFieldsOf fs' = some fl) (vs : List Spec.Val) (hl : vs.length = fs'.length) (c : Spec.Core) :
    (Spec.construct ds name fs' vs).run.run c = (.ok vs, c) := by
  unfold Spec.construct
  rw [Spec.run_bind_eq, forIn_fold _ (fun _ _ => PUnit.unit)
    (fun f => ∃ k, SpecK ds k ∧ f.type = some (.name (kindName k))) ?step _ _ _
    (fun f hf => by
      obtain ⟨b, hb⟩ := (caseFieldsOf_facts fs' fl hk).2 f hf
      exact ⟨b.kind, Or.inl (by cases b <;> rfl), hb⟩)]
  case step =>
    rintro f u c' ⟨k, hkb, ht⟩
    simp only [Spec.run_bind_eq, run_discard, Spec.checkOptTy, ht, checkTy_kind ds k hkb]
    rfl
  simp [hl]
  rfl

/-- galaspec's case constructor: a step, the fields' arguments, the sealed value. -/
theorem eval_variant_run (d k : Nat) (f T : String) (v : Spec.Variant) (args : List Spec.Expr) (s : Spec.St)
    (hs : s.steps = k + 1) (hres : Spec.resolve ds s.locals s.globals f = .variant T v) :
    (Spec.eval ds (d + 1) (.call (.name f) args)).run.run s =
      (do pure (Spec.Val.sealed T v.name (← Spec.construct ds v.name v.fields (← Spec.fieldArgs ds d v.fields args)))).run.run
        { s with steps := k } := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_succ s k hs]
  simp only [Spec.run_liftM, Spec.run_getCore]
  rw [show s.globals = ({ s with steps := k } : Spec.St).globals from rfl,
    show s.locals = ({ s with steps := k } : Spec.St).locals from rfl] at hres
  simp only [hres, Spec.run_bind_eq, Spec.run_liftM]

/-- **A sealed case's constructor `C(args)`**: Go's `C{}.Apply(args)`. galaspec's value of the
    case and GoCore's struct of the sealed type, related; galaspec spends a step and the
    arguments', GoCore the arguments' and `1 + |fields|` (`Apply`'s and each
    `NewImmutable`'s): within `Spent` at a step factor of `2` (`lowerC`'s guard). A panic of
    an argument is the constructor's. -/
theorem sctor_sim3 (d : Nat) (hF : FunRel K sg ds cx P) (_hK : 3 ≤ K) (ih : ExprSim ds cx P K sg d)
    (κ : String → Option Kind) (f : String) (args : List Spec.Expr) (k : Kind) (le : Expr) (hsf : sg f = none)
    (hst : sg.st f = none)
    (hl : lowerC K sg κ (.call (.name f) args) = some (k, le)) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg κ s.toCore g env) (hsg : sg.S * s.steps ≤ g.steps) (N : Nat) (hN : K * (d + 1) ≤ N) :
    ERes3 sg.S k (isLitE (.call (.name f) args)) s g ((Spec.eval ds (d + 1) (.call (.name f) args)).run.run s)
      ((evalExpr cx N env le).run.run g) := by
  obtain ⟨hκ, -, htmp, h2S, h24, T, cs, tag, fl, las, hce, hlk, rfl, hlas, rfl⟩ := lowerC_ctorS K sg hsf hst hl
  obtain ⟨hse, pm, tag', fl', v, hpm, hcOK, hfn, hstr, hvar, hvn, hvf⟩ := hF.cases f T cs hce
  have hlk' := hcOK.look
  rw [hlk] at hlk'
  cases hlk'
  obtain ⟨hP, ⟨⟨pm', fi, hSOK⟩, hnd⟩, -, p, hstd⟩ := hF.sealeds T cs hse
  have hpm' : pm' = pm := by
    have := hSOK.pkg; rw [hpm] at this; exact (Option.some.inj this).symm
  subst hpm'
  obtain ⟨hna, hlen⟩ := lowerArgs_facts K sg κ _ args las hlas
  obtain ⟨hlen', htyp⟩ := caseFieldsOf_facts v.fields fl hvf
  have hle : env.lookup f = none := (hi.closed f hκ).2 htmp
  have hres : Spec.resolve ds s.locals s.globals f = .variant T v := by
    have h1 := (hi.closed f hκ).1
    have h2 := hi.globals f (Or.inr (Or.inr (by rw [hce]; rfl)))
    simp [Spec.resolve, Spec.lookupVar, h1, h2, hfn, hstr, hvar]
  have hpk : env.pkg = "main" := hi.pkg.trans hP
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ k' =>
  have hsg' : sg.S * (k' + 1) ≤ g.steps := hs ▸ hsg
  rw [eval_variant_run ds d k' f T v args s hs hres]
  have hK1 : K ≤ K * (d + 1) := Nat.le_mul_of_pos_right K (Nat.succ_pos d)
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 24 := ⟨N - 24, by omega⟩
  rw [show n + 24 = (n + 4) + 20 from rfl, evalExpr_applyCall hstd hcOK hSOK (n + 4) env hpk hle hi.tenv las g]
  let r : Val := .struct_ (.named "main" f []) []
  let g1 : St := { g with cells := g.cells.push r, types := g.types.push (.named "main" f []) }
  have hg1 : GFrame g g1 := gframe_push g r _
  have hi1 : Inv3 cx P sg κ ({ s with steps := k' } : Spec.St).toCore g1 env := inv3_frame hi (sframe_refl _) hg1
  have hA := args_sim ds cx P K sg d ih κ _ args las hlas { s with steps := k' } g1 env hi1
    (by show sg.S * k' ≤ g.steps; spent_omega) (n + 21) (by have h2 : K * (d + 1) = K * d + K := Nat.mul_succ K d; omega)
  have htys : ∀ j < (v.fields.map (·.name)).length, ∃ t, (v.fields.map (·.type)).getD j none = some (.name t) := by
    intro j hj
    simp only [List.length_map] at hj
    obtain ⟨b, hb⟩ := htyp v.fields[j] (List.getElem_mem hj)
    exact ⟨kindName b.kind, by simp [List.getD_eq_getElem?_getD, hj, hb]⟩
  rw [Spec.run_bind_eq, show (Spec.fieldArgs ds d v.fields args).run.run { s with steps := k' } =
      (Spec.evalList ds d args).run.run { s with steps := k' } from by
    rw [Spec.fieldArgs.eq_def]
    exact bindArgs_posF ds d _ _ _ true args hna (by simp [hlen, hlen']) htys _]
  rw [grun_bind]
  rcases hr : (Spec.evalList ds d args).run.run { s with steps := k' } with ⟨rr, s'⟩
  rw [hr] at hA
  cases rr with
  | error e =>
    cases e with
    | panic pc mm =>
      obtain ⟨pv, g', hg, hp, ho, hgf⟩ := hA
      rw [show n + 4 + 18 = n + 21 + 1 from rfl, hg]
      exact ⟨pv, g', rfl, hp, by rw [ho], gframe_trans hg1 hgf⟩
    | ret => exact hA.elim
    | _ => trivial
  | ok vs =>
    obtain ⟨ws, g2, hg, hkr, hsf, hgf, hsp⟩ := hA
    rw [show n + 4 + 18 = n + 21 + 1 from rfl, hg]
    simp only
    have hvl : vs.length = v.fields.length := by
      rw [evalList_length ds d args _ vs s' hr, hlen, hlen']; simp
    rw [Spec.run_bind_eq, Spec.run_liftM, construct_okS ds v.name hvf vs hvl]
    simp only [run_pureM]
    have hcell : g2.cells[g.cells.size]? = some r := pre_get hgf.1 (by simp [g1, r])
    have hkr' : KRel (fl.map (·.2.kind)) vs ws := by simpa using hkr
    have hkl := krel_length hkr
    simp only [List.length_map] at hkl
    have hg1s : g1.steps = g.steps := rfl
    have hks : ({ s with steps := k' } : Spec.St).steps = k' := rfl
    unfold SpentN at hsp
    rw [hks] at hsp
    simp only [List.length_map] at hsp
    have e1 : sg.S * (k' + 1) = sg.S * k' + sg.S := Nat.mul_succ _ _
    have hsteps : g2.steps = (g2.steps - 1 - fl.length) + 1 + fl.length := by omega
    obtain ⟨g3, hcv, hgf3, hst3⟩ := applyCall_go' hstd hcOK hSOK hnd (n + 4 + 18) (by omega) ws vs hkr' g2 _ hsteps g.cells.size hcell
    have hbv := (krel_bvals hkr').1
    refine ⟨.struct_ (.named "main" T []) (sealedWs cs fl vs tag), g3, ?_, ⟨rfl, rfl, tag, fl, by rw [hvn]; exact hlk, hbv, rfl⟩, fun _ => by simp [UInt], hsf,
      gframe_trans hg1 (gframe_trans hgf hgf3), ?_⟩
    · exact bind_single_ok _ g2 g3 _ hcv
    unfold SpentN
    rw [hs, hst3]
    dsimp only
    rw [e1]
    omega

end Select

section ExprAll
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

theorem exprSim_zero : ExprSim ds cx P K sg 0 := by
  intro κ e k le _ s g env _ _ N _
  rw [eval_zero]; trivial

/-- **Expressions with calls, at depth `d + 1`**, from the parts at depth `d`. -/
theorem exprSim_succ (d : Nat) (hF : FunRel K sg ds cx P) (hK : 11 ≤ K) (ihE : ExprSim ds cx P K sg d)
    (ihB : BodySim ds cx P K sg d) (ihI : IfTSim ds cx P K sg d) : ExprSim ds cx P K sg (d + 1) := by
  intro κ e k le hl s g env hi hsg N hN
  have hKN : K ≤ N := by rw [Nat.mul_succ] at hN; omega
  match e, hl with
  | .lit l, hl => exact leaf_sim ds cx P sg K κ _ k le (by simpa [lowerC] using hl) s g env hi _ N hKN
  | .name x, hl =>
    rcases lowerC_name hl with ⟨hκ, hx, -, rfl⟩ | hl'
    · obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
      exact sname_sim ds cx P sg κ x k hκ hx s g env hi _ n
    · exact leaf_sim ds cx P sg K κ _ k le hl' s g env hi _ N hKN
  | .paren x, hl =>
    cases hc : hasCall x
    · exact leaf_sim ds cx P sg K κ _ k le (by simpa [lowerC, hc] using hl) s g env hi _ N hKN
    · exact paren_sim ds cx P K sg d ihE (by omega) κ x k le hl hc s g env hi hsg N hN
  | .unary op x, hl =>
    cases hc : hasCall x
    · exact leaf_sim ds cx P sg K κ _ k le (by simpa [lowerC, hc] using hl) s g env hi _ N hKN
    · exact unary_sim3 ds cx P K sg d ihE (by omega) κ op x k le hl hc s g env hi hsg N hN
  | .binary op l r, hl =>
    cases hc : (hasCall l || hasCall r)
    · have hl' : lowerLeaf K κ (.binary op l r) = some (k, le) := by
        simp only [lowerC] at hl; rw [hc] at hl; simpa using hl
      exact leaf_sim ds cx P sg K κ _ k le hl' s g env hi _ N hKN
    · by_cases hab : op = "&&" ∨ op = "||"
      · exact andor_sim3 ds cx P K sg d ihE (by omega) κ op hab l r k le hl hc s g env hi hsg N hN
      · simp only [not_or] at hab
        exact binary_sim3 ds cx P K sg d ihE (by omega) κ op l r k le hl hc hab.1 hab.2 s g env hi hsg N hN
  | .call (.name f) args, hl =>
    cases hsf : sg f with
    | some _ => exact call_sim3 ds cx P K sg d hF (by omega) ihE ihB κ f args k le (by rw [hsf]; rfl) hl s g env hi hsg N hN
    | none =>
      cases hst : sg.st f with
      | some _ => exact ctor_sim3 ds cx P K sg d hF (by omega) ihE κ f args k le hsf (by rw [hst]; rfl) hl s g env hi hsg N hN
      | none => exact sctor_sim3 ds cx P K sg d hF (by omega) ihE κ f args k le hsf hst hl s g env hi hsg N hN
  | .ifExpr c a b, hl => exact iife_sim3 ds cx P K sg d hF hK ihI κ c a b k le hl s g env hi hsg N hN
  | .select x F, hl => exact select_sim3 ds cx P K sg d hF (by omega) ihE κ x F k le hl s g env hi hsg N hN
  | .interp parts, hl => exact interp_sim3 ds cx P K sg d hF (by omega) ihE κ parts k le hl s g env hi hsg N hN
  | .call (.lit _) _, hl | .call (.paren _) _, hl | .call (.unary ..) _, hl | .call (.binary ..) _, hl
  | .call (.call ..) _, hl | .call (.select ..) _, hl | .call (.tuple _) _, hl | .call (.ifExpr ..) _, hl
  | .call (.mtch ..) _, hl | .call (.block _) _, hl | .call (.ifStmt ..) _, hl | .call (.ret _) _, hl
  | .call (.assign ..) _, hl | .call (.incdec ..) _, hl | .call (.decl ..) _, hl | .call (.interp _) _, hl
  | .call (.lambda ..) _, hl | .call (.named ..) _, hl | .call (.unsupported _) _, hl
  | .tuple _, hl | .mtch .., hl | .block _, hl | .ifStmt .., hl
  | .ret _, hl | .assign .., hl | .incdec .., hl | .decl .., hl | .lambda .., hl
  | .named .., hl | .unsupported _, hl => simp [lowerC] at hl

end ExprAll


section Bodies
open Gala.GoCore.Full

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **A function's body**: its tail (`tailOf`), its `return`s of the result's kind. -/
theorem bodySimB_of (d : Nat) (ihT : TailSim ds cx P K sg d) : BodySimB ds cx P K sg d := by
  intro F xks ρ lb hsig hlb s g env hi hsg N hN
  simp only [lowerBody, hsig] at hlb
  split at hlb
  · split at hlb
    · rename_i k lb' htl
      split at hlb
      · rename_i hk
        obtain ⟨rfl, -⟩ := hk
        simp only [Option.some.injEq] at hlb
        subst hlb
        exact resB_of_resT (ihT (some k) _ F.body k lb' htl s g env hi hsg N hN)
      · cases hlb
    · cases hlb
  · cases hlb

end Bodies

/-! ## `K` is no restriction: a lowering at `K` is the same at every larger `K` -/

/-- **`sg'` knows what `sg` knows**, with a step factor no smaller: the lowering under `sg`
    is the lowering under `sg'` (`lowerC_monoS`). -/
structure SigsLe (sg sg' : Sigs) : Prop where
  fn : sg'.fn = sg.fn
  st : sg'.st = sg.st
  se : sg'.se = sg.se
  ce : sg'.ce = sg.ce
  S : sg.S ≤ sg'.S
  /-- Where `sg`'s code may call `fmt`, `sg'`'s may. -/
  fm : sg.fm = true → sg'.fm = true

theorem SigsLe.refl (sg : Sigs) : SigsLe sg sg := ⟨rfl, rfl, rfl, rfl, Nat.le_refl _, id⟩

section MonoK

variable {K K' : Nat} {sg sg' : Sigs}

theorem lowerLeaf_mono (hKK : K ≤ K') {κ : String → Option Kind} {e : Spec.Expr} {r : Kind × GoCore.Full.Expr}
    (h : lowerLeaf K κ e = some r) : lowerLeaf K' κ e = some r := by
  unfold lowerLeaf at h ⊢
  split at h
  · have : gdepth e ≤ K' := by omega
    simp only [this, ↓reduceIte]; exact h
  · cases h

theorem armOf_mono {x : Spec.Expr} {ot ot' : Option (Kind × List GoCore.Full.Stmt)}
    {oe oe' : Option (Kind × GoCore.Full.Expr)} (ht : ∀ p, ot = some p → ot' = some p)
    (he : ∀ p, oe = some p → oe' = some p) :
    ∀ p, armOf x (fun _ => ot) (fun _ => oe) = some p → armOf x (fun _ => ot') (fun _ => oe') = some p := by
  intro p h
  unfold armOf at h ⊢
  by_cases hc : isCompound x = true
  · simp only [hc, ite_true] at h ⊢; exact ht p h
  · simp only [hc, Bool.false_eq_true, ite_false, Option.map_eq_some_iff] at h ⊢
    obtain ⟨q, hq, rfl⟩ := h
    exact ⟨q, he q hq, rfl⟩

theorem ifOf_mono {rc rc' : Option (Kind × GoCore.Full.Expr)} {ra ra' rb rb' : Option (Kind × List GoCore.Full.Stmt)}
    (hc : ∀ p, rc = some p → rc' = some p) (ha : ∀ p, ra = some p → ra' = some p)
    (hb : ∀ p, rb = some p → rb' = some p) {p : Kind × GoCore.Full.Stmt} (h : ifOf rc ra rb = some p) :
    ifOf rc' ra' rb' = some p := by
  obtain ⟨k, st⟩ := p
  obtain ⟨lc, ta, tb, h1, h2, h3, rfl⟩ := ifOf_some h
  rw [hc _ h1, ha _ h2, hb _ h3]
  simp [ifOf]

mutual
theorem lowerC_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (κ : String → Option Kind) : ∀ (e : Spec.Expr) (r : Kind × GoCore.Full.Expr),
    lowerC K sg κ e = some r → lowerC K' sg' κ e = some r
  | .lit l, r, h => lowerLeaf_mono hKK h
  | .name x, r, h => by
    simp only [lowerC] at h ⊢
    try simp only [hS.fn, hS.st, hS.se, hS.ce]
    split at h
    · exact h
    · exact h
    · exact lowerLeaf_mono hKK h
  | .paren x, r, h => by
    simp only [lowerC] at h ⊢
    try simp only [hS.fn, hS.st, hS.se, hS.ce]
    split at h
    · rename_i hc
      simp only [hc, ↓reduceIte]
      cases hx : lowerC K sg κ x with
      | none => rw [hx] at h; cases h
      | some p => rw [hx] at h; rw [lowerC_monoKS hKK hS κ x p hx]; exact h
    · rename_i hc
      simp only [hc]; exact lowerLeaf_mono hKK h
  | .unary op x, r, h => by
    simp only [lowerC] at h ⊢
    try simp only [hS.fn, hS.st, hS.se, hS.ce]
    split at h
    · rename_i hc
      simp only [hc, ↓reduceIte]
      cases hx : lowerC K sg κ x with
      | none => rw [hx] at h; cases h
      | some p => rw [hx] at h; rw [lowerC_monoKS hKK hS κ x p hx]; exact h
    · rename_i hc
      simp only [hc]; exact lowerLeaf_mono hKK h
  | .binary op l r', r, h => by
    simp only [lowerC] at h ⊢
    try simp only [hS.fn, hS.st, hS.se, hS.ce]
    split at h
    · rename_i hc
      simp only [hc, ↓reduceIte]
      cases hl : lowerC K sg κ l with
      | none => rw [hl] at h; cases h
      | some p =>
        rw [hl] at h; rw [lowerC_monoKS hKK hS κ l p hl]
        cases hr : lowerC K sg κ r' with
        | none => rw [hr] at h; simp at h
        | some q => rw [hr] at h; rw [lowerC_monoKS hKK hS κ r' q hr]; exact h
    · rename_i hc
      simp only [hc]; exact lowerLeaf_mono hKK h
  | .call (.name f) args, r, h => by
    simp only [lowerC] at h ⊢
    try simp only [hS.fn, hS.st, hS.ce]
    split at h
    · cases h
    · rename_i hc
      simp only [hc, ↓reduceIte]
      cases hs : sg f with
      | none =>
        simp only [hs] at h ⊢
        cases hst : sg.st f with
        | none =>
          simp only [hst] at h ⊢
          simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h ⊢
          obtain ⟨⟨T, cs⟩, hce, ⟨tag, fl⟩, hlk, h⟩ := h
          refine ⟨(T, cs), hce, (tag, fl), hlk, ?_⟩
          split at h
          · rename_i hc
            simp only [show (isTmp f = false ∧ 2 ≤ sg'.S ∧ 24 ≤ K') = True from eq_true ⟨hc.1, Nat.le_trans hc.2.1 hS.S, by omega⟩, ite_true]
            cases ha : lowerArgs K sg κ (fl.map (·.2.kind)) args with
            | none => rw [ha] at h; cases h
            | some las => rw [ha] at h; rw [lowerArgs_monoKS hKK hS κ _ args las ha]; exact h
          · cases h
        | some fs =>
          simp only [hst] at h ⊢
          split at h
          · rename_i hc
            simp only [show (isTmp f = false ∧ κ "std" = none ∧ 8 * fs.depth + 9 ≤ K') = True from eq_true ⟨hc.1, hc.2.1, by omega⟩, ite_true]
            cases ha : lowerArgs K sg κ fs.kinds args with
            | none => rw [ha] at h; cases h
            | some las => rw [ha] at h; rw [lowerArgs_monoKS hKK hS κ fs.kinds args las ha]; exact h
          · cases h
      | some p =>
        obtain ⟨ks, k⟩ := p
        simp only [hs] at h ⊢
        cases ha : lowerArgs K sg κ ks args with
        | none => rw [ha] at h; cases h
        | some las => rw [ha] at h; rw [lowerArgs_monoKS hKK hS κ ks args las ha]; exact h
  | .ifExpr c a b, r, h => by
    simp only [lowerC, Option.bind_eq_bind, Option.bind_eq_some_iff] at h ⊢
    obtain ⟨p, hp, h⟩ := h
    exact ⟨p, ifOf_mono (lowerC_monoKS hKK hS κ c) (armOf_mono (lowerT_monoKS hKK hS none κ a) (lowerC_monoKS hKK hS κ a))
      (armOf_mono (lowerT_monoKS hKK hS none κ b) (lowerC_monoKS hKK hS κ b)) hp, h⟩
  | .select x F, r, h => by
    simp only [lowerC] at h ⊢
    try simp only [hS.st, hS.se]
    cases hx : lowerC K sg κ x with
    | none => rw [hx] at h; cases h
    | some p => rw [hx] at h; rw [lowerC_monoKS hKK hS κ x p hx]; exact h
  | .interp parts, r, h => by
    obtain ⟨k, le⟩ := r
    obtain ⟨rfl, ps, las, hp, hc⟩ := lowerC_interp h
    have hp' := lowerParts_monoKS hKK hS κ parts (ps, las) hp
    simp only [lowerC, Option.bind_eq_bind, hp', Option.bind_some]
    rcases hc with ⟨rfl, rfl⟩ | ⟨hne, hfm, hκf, hlen, rfl⟩
    · simp
    · simp [hne, hS.fm hfm, hκf, show (fmtChars ps).length + 9 ≤ K' by omega]
  | .call (.lit _) _, _, h | .call (.paren _) _, _, h | .call (.unary ..) _, _, h | .call (.binary ..) _, _, h
  | .call (.call ..) _, _, h | .call (.select ..) _, _, h | .call (.tuple _) _, _, h | .call (.ifExpr ..) _, _, h
  | .call (.mtch ..) _, _, h | .call (.block _) _, _, h | .call (.ifStmt ..) _, _, h | .call (.ret _) _, _, h
  | .call (.assign ..) _, _, h | .call (.incdec ..) _, _, h | .call (.decl ..) _, _, h | .call (.interp _) _, _, h
  | .call (.lambda ..) _, _, h | .call (.named ..) _, _, h | .call (.unsupported _) _, _, h
  | .tuple _, _, h | .mtch .., _, h | .block _, _, h | .ifStmt .., _, h
  | .ret _, _, h | .assign .., _, h | .incdec .., _, h | .decl .., _, h | .lambda .., _, h
  | .named .., _, h | .unsupported _, _, h => by simp [lowerC] at h
theorem lowerParts_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (κ : String → Option Kind) :
    ∀ (parts : List Spec.Expr) (r : List IPart × List GoCore.Full.Expr),
    lowerParts K sg κ parts = some r → lowerParts K' sg' κ parts = some r
  | [], r, h => h
  | e :: es, r, h => by
    simp only [lowerParts] at h ⊢
    split at h
    · rename_i x hx
      simp only [Option.map_eq_some_iff] at h ⊢
      obtain ⟨q, hq, rfl⟩ := h
      exact ⟨q, lowerParts_monoKS hKK hS κ es q hq, rfl⟩
    · rename_i hx
      simp only [Option.bind_eq_bind, Option.bind_eq_some_iff] at h ⊢
      obtain ⟨p, hp, h⟩ := h
      refine ⟨p, lowerC_monoKS hKK hS κ e p hp, ?_⟩
      split at h
      · rename_i hb
        simp only [hb, ite_true]
        simp only [Option.bind_eq_some_iff] at h ⊢
        obtain ⟨q, hq, h⟩ := h
        exact ⟨q, lowerParts_monoKS hKK hS κ es q hq, h⟩
      · cases h
theorem lowerArgs_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (κ : String → Option Kind) : ∀ (ks : List Kind) (args : List Spec.Expr) (las : List GoCore.Full.Expr),
    lowerArgs K sg κ ks args = some las → lowerArgs K' sg' κ ks args = some las
  | [], [], las, h => h
  | k :: ks, a :: as, las, h => by
    simp only [lowerArgs] at h ⊢
    split at h
    · cases h
    · rename_i hn
      simp only [hn]
      cases ha : lowerC K sg κ a with
      | none => rw [ha] at h; cases h
      | some p =>
        rw [ha] at h; rw [lowerC_monoKS hKK hS κ a p ha]
        simp only at h ⊢
        split at h
        · rename_i hk
          simp only [hk, ↓reduceIte]
          cases hr : lowerArgs K sg κ ks as with
          | none => rw [hr] at h; cases h
          | some ls => rw [hr] at h; rw [lowerArgs_monoKS hKK hS κ ks as ls hr]; exact h
        · cases h
  | [], _ :: _, _, h | _ :: _, [], _, h => by simp [lowerArgs] at h
theorem lowerT_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (r : Option Kind) (κ : String → Option Kind) : ∀ (e : Spec.Expr)
    (p : Kind × List GoCore.Full.Stmt), lowerT K sg r κ e = some p → lowerT K' sg' r κ e = some p
  | .ifExpr c a b, p, h => by
    simp only [lowerT, Option.map_eq_some_iff] at h ⊢
    obtain ⟨q, hq, h⟩ := h
    exact ⟨q, ifOf_mono (lowerC_monoKS hKK hS κ c) (armOf_mono (lowerT_monoKS hKK hS r κ a) (lowerC_monoKS hKK hS κ a))
      (armOf_mono (lowerT_monoKS hKK hS r κ b) (lowerC_monoKS hKK hS κ b)) hq, h⟩
  | .ifStmt c (.block as) (some b), p, h => by
    simp only [lowerT, Option.map_eq_some_iff] at h ⊢
    obtain ⟨q, hq, h⟩ := h
    exact ⟨q, ifOf_mono (lowerC_monoKS hKK hS κ c) (lowerTs_monoKS hKK hS r κ as)
      (armOf_mono (lowerT_monoKS hKK hS r κ b) (lowerC_monoKS hKK hS κ b)) hq, h⟩
  | .block ss, p, h => by
    simp only [lowerT] at h ⊢
    exact lowerTs_monoKS hKK hS r κ ss p h
  | .ret (some x), p, h => by
    have ih := lowerT_monoKS hKK hS r κ x
    simp only [lowerT] at h ⊢
    cases hx : lowerC K sg κ x with
    | none =>
      rw [hx] at h
      cases x with
      | mtch y arms =>
        rw [show lowerC K' sg' κ (.mtch y arms) = none by simp [lowerC]]
        simp only at h ⊢
        cases hm : lowerT K sg r κ (.mtch y arms) with
        | none => rw [hm] at h; cases h
        | some q => rw [hm] at h; rw [ih q hm]; exact h
      | _ => simp at h
    | some q => rw [hx] at h; rw [lowerC_monoKS hKK hS κ x q hx]; exact h
  | .mtch x arms, p, h => by
    simp only [lowerT] at h ⊢
    cases hx : lowerC K sg κ x with
    | none => rw [hx] at h; cases h
    | some q =>
      rw [hx] at h; rw [lowerC_monoKS hKK hS κ x q hx]
      obtain ⟨k, lx⟩ := q
      cases k with
      | sealed_ T cs =>
        simp only at h ⊢
        split at h
        · rename_i hc
          rw [ite_eq_left ⟨by rw [hS.se]; exact hc.1, hc.2.1, Nat.le_trans hc.2.2.1 hS.S, Nat.le_trans hc.2.2.2 hKK⟩]
          cases ha : lowerArms K sg r κ T cs 0 arms with
          | none => rw [ha] at h; cases h
          | some a => rw [ha] at h; rw [lowerArms_monoKS hKK hS r κ T cs 0 arms a ha]; exact h
        · cases h
      | struct_ _ _ => simp [Kind.base] at h
      | int | bool | str =>
        simp only at h ⊢
        split at h
        · rename_i hc
          rw [ite_eq_left ⟨hc.1, hc.2.1, Nat.le_trans hc.2.2 hKK⟩]
          cases ha : lowerLits K sg r κ _ (litCov arms) arms with
          | none => rw [ha] at h; cases h
          | some a => rw [ha] at h; rw [lowerLits_monoKS hKK hS r κ _ _ arms a ha]; exact h
        · cases h
  | .ifStmt _ (.block _) none, _, h | .ret none, _, h => by simp [lowerT] at h
  | .lit _, _, h | .name _, _, h | .unary .., _, h | .binary .., _, h | .call .., _, h | .select .., _, h
  | .paren _, _, h | .tuple _, _, h | .assign .., _, h | .incdec .., _, h | .decl .., _, h
  | .interp _, _, h | .lambda .., _, h | .named .., _, h | .unsupported _, _, h => by simp [lowerT] at h
  | .ifStmt _ (.lit _) _, _, h | .ifStmt _ (.name _) _, _, h | .ifStmt _ (.unary ..) _, _, h
  | .ifStmt _ (.binary ..) _, _, h | .ifStmt _ (.call ..) _, _, h | .ifStmt _ (.select ..) _, _, h
  | .ifStmt _ (.paren _) _, _, h | .ifStmt _ (.tuple _) _, _, h | .ifStmt _ (.ifExpr ..) _, _, h
  | .ifStmt _ (.mtch ..) _, _, h | .ifStmt _ (.ifStmt ..) _, _, h | .ifStmt _ (.ret _) _, _, h
  | .ifStmt _ (.assign ..) _, _, h | .ifStmt _ (.incdec ..) _, _, h | .ifStmt _ (.decl ..) _, _, h
  | .ifStmt _ (.interp _) _, _, h | .ifStmt _ (.lambda ..) _, _, h | .ifStmt _ (.named ..) _, _, h
  | .ifStmt _ (.unsupported _) _, _, h => by simp [lowerT] at h
theorem lowerArms_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (r : Option Kind) (κ : String → Option Kind)
    (T : String) (cs : Cases) : ∀ (i : Nat) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
    (p : Kind × List GoCore.Full.Stmt), lowerArms K sg r κ T cs i arms = some p → lowerArms K' sg' r κ T cs i arms = some p
  | _, [], _, h => by simp [lowerArms] at h
  | i, (pt, g, b) :: rest, p, h => by
    simp only [lowerArms] at h ⊢
    cases hap : armPat cs pt with
    | none => simp [hap] at h
    | some ap =>
    simp only [hap] at h ⊢
    by_cases hn : ap.namesOK κ i = true
    · simp only [hn, ite_true] at h ⊢
      cases ht : armOf b (fun _ => lowerT K sg r (bindKinds κ (ap.binds T cs)) b)
          (fun _ => lowerC K sg (bindKinds κ (ap.binds T cs)) b) with
      | none => rw [ht] at h; cases h
      | some q =>
        rw [ht] at h
        rw [armOf_mono (lowerT_monoKS hKK hS r _ b) (lowerC_monoKS hKK hS _ b) q ht]
        obtain ⟨k, tl⟩ := q
        simp only at h ⊢
        cases g with
        | some ge =>
          cases hgo : lowerG K sg (bindKinds κ (ap.binds T cs)) (some ge) with
          | none => rw [hgo, guardOf_none] at h; cases rest <;> simp at h
          | some q =>
            rw [hgo] at h
            rw [show lowerG K' sg' (bindKinds κ (ap.binds T cs)) (some ge) = some q from by
              simp only [lowerG] at hgo ⊢; exact lowerC_monoKS hKK hS _ ge q hgo]
            cases rest with
            | nil => exact h
            | cons a rest' =>
              simp only at h ⊢
              cases hgf : guardOf κ i ap (some q) tl with
              | none => rw [hgf] at h; cases h
              | some z =>
                rw [hgf] at h
                obtain ⟨C, fl, bs, lg⟩ := z
                simp only at h ⊢
                cases hr : lowerArms K sg r κ T cs (guardNext i fl bs) (a :: rest') with
                | none => rw [hr] at h; cases h
                | some q' => rw [hr] at h; rw [lowerArms_monoKS hKK hS r κ T cs _ _ q' hr]; exact h
        | none =>
        cases ap with
        | ext C fl bs =>
          cases rest with
          | nil => exact h
          | cons a rest' =>
            simp only at h ⊢
            cases hr : lowerArms K sg r κ T cs (armNext i fl) (a :: rest') with
            | none => rw [hr] at h; cases h
            | some q' => rw [hr] at h; rw [lowerArms_monoKS hKK hS r κ T cs _ _ q' hr]; exact h
        | wild => exact h
        | bind x => exact h
    · simp [hn] at h
theorem lowerLits_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (r : Option Kind) (κ : String → Option Kind)
    (kb : Kind) (cov : Bool) : ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
    (p : Kind × LitChain), lowerLits K sg r κ kb cov arms = some p → lowerLits K' sg' r κ kb cov arms = some p
  | [], _, h => by simp [lowerLits] at h
  | (pt, g, b) :: rest, p, h => by
    simp only [lowerLits] at h ⊢
    cases hlp : litPat pt with
    | none => simp [hlp] at h
    | some lp =>
    simp only [hlp] at h ⊢
    cases ht : armOf b (fun _ => lowerT K sg r (bindKinds κ (lp.binds kb)) b)
        (fun _ => lowerC K sg (bindKinds κ (lp.binds kb)) b) with
    | none => rw [ht] at h; cases h
    | some q =>
      rw [ht] at h
      rw [armOf_mono (lowerT_monoKS hKK hS r _ b) (lowerC_monoKS hKK hS _ b) q ht]
      obtain ⟨k, tl⟩ := q
      simp only at h ⊢
      have hG : lowerG K' sg' κ g = lowerG K sg κ g ∨ (g.isSome ∧ lowerG K sg κ g = none) := by
        cases g with
        | none => exact .inl rfl
        | some ge =>
          cases hq : lowerC K sg κ ge with
          | none => exact .inr ⟨rfl, by simp [lowerG, hq]⟩
          | some q => exact .inl (by simp only [lowerG] at hq ⊢; rw [hq, lowerC_monoKS hKK hS _ ge q hq])
      rcases hG with hG | ⟨hgs, hG⟩
      · rw [hG]
        cases hc : litCond kb lp g (lowerG K sg κ g) with
        | none => rw [hc] at h; exact h
        | some c =>
          rw [hc] at h
          simp only at h ⊢
          cases rest with
          | nil => exact h
          | cons a rest' =>
            simp only at h ⊢
            cases hr : lowerLits K sg r κ kb cov (a :: rest') with
            | none => rw [hr] at h; cases h
            | some q' => rw [hr] at h; rw [lowerLits_monoKS hKK hS r κ kb cov _ q' hr]; exact h
      · cases g with
        | none => simp at hgs
        | some ge =>
          have h0 : litCond kb lp (some ge) none = none := by cases lp <;> rfl
          rw [hG, h0] at h
          simp at h
theorem lowerTs_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (r : Option Kind) (κ : String → Option Kind) : ∀ (ss : List Spec.Expr)
    (p : Kind × List GoCore.Full.Stmt), lowerTs K sg r κ ss = some p → lowerTs K' sg' r κ ss = some p
  | [], _, h => by simp [lowerTs] at h
  | [e], p, h => by
    simp only [lowerTs] at h ⊢
    split at h
    · cases h
    · rename_i hb
      simp only [hb]
      exact armOf_mono (lowerT_monoKS hKK hS r κ e) (lowerC_monoKS hKK hS κ e) p h
  | st :: st' :: ss, p, h => by
    simp only [lowerTs, Option.bind_eq_bind, Option.bind_eq_some_iff] at h ⊢
    obtain ⟨⟨κ₁, l⟩, h1, q, h2, h3⟩ := h
    exact ⟨(κ₁, l), lowerS3_monoKS hKK hS r κ st _ h1, q, lowerTs_monoKS hKK hS r κ₁ (st' :: ss) q h2, h3⟩
theorem lowerS3_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (ρ : Option Kind) (κ : String → Option Kind) : ∀ (st : Spec.Expr)
    (r : (String → Option Kind) × GoCore.Full.Stmt), lowerS3 K sg ρ κ st = some r → lowerS3 K' sg' ρ κ st = some r
  | .decl m [x] false none [e], r, h => by
    simp only [lowerS3] at h ⊢
    split at h
    · cases h
    · rename_i hc
      simp only [hc, ↓reduceIte]
      cases he : lowerC K sg κ e with
      | none => rw [he] at h; cases h
      | some p => rw [he] at h; rw [lowerC_monoKS hKK hS κ e p he]; exact h
  | .block ss, r, h => by
    simp only [lowerS3] at h ⊢
    cases hs : lowerSs3 K sg ρ κ ss with
    | none => rw [hs] at h; cases h
    | some p => rw [hs] at h; rw [lowerSs3_monoKS hKK hS ρ κ ss p hs]; exact h
  | .ifStmt c (.block a) els, r, h => by
    simp only [lowerS3] at h ⊢
    cases hc : lowerC K sg κ c with
    | none => rw [hc] at h; cases h
    | some pc =>
      cases ha : lowerSs3 K sg ρ κ a with
      | none => rw [hc, ha] at h; simp at h
      | some pa =>
        cases he : lowerElse3 K sg ρ κ els with
        | none => rw [hc, ha, he] at h; simp at h
        | some pe =>
          rw [hc, ha, he] at h
          rw [lowerC_monoKS hKK hS κ c pc hc, lowerSs3_monoKS hKK hS ρ κ a pa ha, lowerElse3_monoKS hKK hS ρ κ els pe he]
          exact h
  | .ret (some e), r, h => by
    simp only [lowerS3] at h ⊢
    cases he : lowerC K sg κ e with
    | none => rw [he] at h; cases h
    | some p => rw [he] at h; rw [lowerC_monoKS hKK hS κ e p he]; exact h
  | .ifStmt _ (.lit _) _, _, h | .ifStmt _ (.name _) _, _, h | .ifStmt _ (.paren _) _, _, h
  | .ifStmt _ (.unary ..) _, _, h | .ifStmt _ (.binary ..) _, _, h | .ifStmt _ (.call ..) _, _, h
  | .ifStmt _ (.select ..) _, _, h | .ifStmt _ (.tuple _) _, _, h | .ifStmt _ (.ifExpr ..) _, _, h
  | .ifStmt _ (.mtch ..) _, _, h | .ifStmt _ (.ifStmt ..) _, _, h | .ifStmt _ (.ret _) _, _, h
  | .ifStmt _ (.assign ..) _, _, h | .ifStmt _ (.incdec ..) _, _, h | .ifStmt _ (.decl ..) _, _, h
  | .ifStmt _ (.interp _) _, _, h | .ifStmt _ (.lambda ..) _, _, h | .ifStmt _ (.named ..) _, _, h
  | .ifStmt _ (.unsupported _) _, _, h
  | .decl _ [] _ _ _, _, h | .decl _ (_ :: _ :: _) _ _ _, _, h | .decl _ [_] true _ _, _, h
  | .decl _ [_] false (some _) _, _, h | .decl _ [_] false none [], _, h
  | .decl _ [_] false none (_ :: _ :: _), _, h | .ret none, _, h
  | .lit _, _, h | .name _, _, h | .unary .., _, h | .binary .., _, h | .call .., _, h | .select .., _, h
  | .paren _, _, h | .tuple _, _, h | .ifExpr .., _, h | .mtch .., _, h | .assign .., _, h
  | .incdec .., _, h | .interp _, _, h | .lambda .., _, h | .named .., _, h | .unsupported _, _, h => by
    simp [lowerS3] at h
theorem lowerElse3_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (ρ : Option Kind) (κ : String → Option Kind) : ∀ (els : Option Spec.Expr)
    (r : Option GoCore.Full.Stmt), lowerElse3 K sg ρ κ els = some r → lowerElse3 K' sg' ρ κ els = some r
  | none, r, h => h
  | some (.block ss), r, h => by
    simp only [lowerElse3] at h ⊢
    cases hs : lowerSs3 K sg ρ κ ss with
    | none => rw [hs] at h; cases h
    | some p => rw [hs] at h; rw [lowerSs3_monoKS hKK hS ρ κ ss p hs]; exact h
  | some (.ifStmt c a els), r, h => by
    simp only [lowerElse3] at h ⊢
    cases hs : lowerS3 K sg ρ κ (.ifStmt c a els) with
    | none => rw [hs] at h; cases h
    | some p => rw [hs] at h; rw [lowerS3_monoKS hKK hS ρ κ (.ifStmt c a els) p hs]; exact h
  | some (.lit _), _, h | some (.name _), _, h | some (.paren _), _, h | some (.unary ..), _, h
  | some (.binary ..), _, h | some (.call ..), _, h | some (.select ..), _, h | some (.tuple _), _, h
  | some (.ifExpr ..), _, h | some (.mtch ..), _, h | some (.ret _), _, h | some (.assign ..), _, h
  | some (.incdec ..), _, h | some (.decl ..), _, h | some (.interp _), _, h | some (.lambda ..), _, h
  | some (.named ..), _, h | some (.unsupported _), _, h => by simp [lowerElse3] at h
theorem lowerSs3_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (ρ : Option Kind) (κ : String → Option Kind) : ∀ (ss : List Spec.Expr)
    (r : (String → Option Kind) × List GoCore.Full.Stmt), lowerSs3 K sg ρ κ ss = some r → lowerSs3 K' sg' ρ κ ss = some r
  | [], r, h => h
  | st :: ss, r, h => by
    simp only [lowerSs3, Option.bind_eq_bind, Option.bind_eq_some_iff] at h ⊢
    obtain ⟨⟨κ₁, l⟩, h1, ⟨κ₂, ls⟩, h2, h3⟩ := h
    exact ⟨(κ₁, l), lowerS3_monoKS hKK hS ρ κ st _ h1, (κ₂, ls), lowerSs3_monoKS hKK hS ρ κ₁ ss _ h2, h3⟩
end

theorem tailOf_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (r : Option Kind) (κ : String → Option Kind) (e : Spec.Expr)
    (p : Kind × List GoCore.Full.Stmt) (h : tailOf K sg r κ e = some p) : tailOf K' sg' r κ e = some p :=
  armOf_mono (lowerT_monoKS hKK hS r κ e) (lowerC_monoKS hKK hS κ e) p h

/-- **The lowering of a body at `K` is the same at every larger `K`**: `K`, the depth GoCore
    is allowed per galaspec level, excludes no program, as a large enough one lowers it. -/
theorem lowerBody_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (F : Spec.Func) (lb : List GoCore.Full.Stmt)
    (h : lowerBody K sg F = some lb) : lowerBody K' sg' F = some lb := by
  unfold lowerBody at h ⊢
  try simp only [hS.st, hS.se]
  split at h
  · cases h
  · rename_i xks ρ hs
    split at h
    · rename_i hp
      simp only [hp, ↓reduceIte]
      split at h
      · rename_i k lb' htl
        rw [tailOf_monoKS hKK hS _ _ F.body _ htl]
        exact h
      · cases h
    · cases h

theorem lowerLoop_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (f : String) (xks : List (String × Kind)) (ρ : Kind)
    (κ : String → Option Kind) : ∀ (e : Spec.Expr) (ls : List GoCore.Full.Stmt),
    lowerLoop K sg f xks ρ κ e = some ls → lowerLoop K' sg' f xks ρ κ e = some ls
  | e, ls, h => by
    cases e
    case ifExpr c a b =>
      rw [lowerLoop] at h ⊢
      split at h
      · rename_i lc ta tb hc ha hb
        rw [lowerC_monoKS hKK hS κ c _ hc, lowerLoop_monoKS hKK hS f xks ρ κ a ta ha, lowerLoop_monoKS hKK hS f xks ρ κ b tb hb]
        exact h
      · cases h
    all_goals
      simp only [lowerLoop] at h ⊢
      split at h
      · rename_i args hsa
        try simp only [hsa]
        split at h
        · rename_i hn
          simp only [hn, ↓reduceIte]
          cases hl : lowerArgs K sg κ (xks.map (·.2)) args with
          | none => rw [hl] at h; cases h
          | some las => rw [hl] at h; rw [lowerArgs_monoKS hKK hS κ _ args las hl]; exact h
        · cases h
      · rename_i hsa
        try simp only [hsa]
        split at h
        · cases h
        · rename_i hc
          simp only [hc]
          split at h
          · rename_i k le hle
            rw [lowerC_monoKS hKK hS κ _ _ hle]
            exact h
          · cases h

/-- **The lowering of a function at `K` is the same at every larger `K`**, a loop's
    included (`lowerBody_monoKS`). -/
theorem lowerFun_monoKS (hKK : K ≤ K') (hS : SigsLe sg sg') (f : String) (F : Spec.Func) (lb : List GoCore.Full.Stmt)
    (h : lowerFun K sg f F = some lb) : lowerFun K' sg' f F = some lb := by
  unfold lowerFun at h ⊢
  try simp only [hS.st, hS.se, hS.fn]
  split at h
  · cases h
  · rename_i xks ρ hs
    split at h
    · rename_i hg
      simp only [hg, ↓reduceIte]
      split at h
      · rename_i hp
        simp only [hp]
        split at h
        · rename_i ls hl
          rw [lowerLoop_monoKS hKK hS f xks ρ _ F.body ls hl]
          exact h
        · cases h
      · cases h
    · rename_i hg
      simp only [hg, Bool.false_eq_true, ↓reduceIte]
      exact lowerBody_monoKS hKK hS F lb h

end MonoK

section MonoWrap
variable {K K' : Nat} (sg : Sigs)

theorem lowerC_mono (hKK : K ≤ K') (κ : String → Option Kind) (e : Spec.Expr) (r : Kind × GoCore.Full.Expr)
    (h : lowerC K sg κ e = some r) : lowerC K' sg κ e = some r := lowerC_monoKS hKK (SigsLe.refl sg) κ e r h
theorem lowerBody_mono (hKK : K ≤ K') (F : Spec.Func) (lb : List GoCore.Full.Stmt)
    (h : lowerBody K sg F = some lb) : lowerBody K' sg F = some lb := lowerBody_monoKS hKK (SigsLe.refl sg) F lb h
theorem lowerFun_mono (hKK : K ≤ K') (f : String) (F : Spec.Func) (lb : List GoCore.Full.Stmt)
    (h : lowerFun K sg f F = some lb) : lowerFun K' sg f F = some lb := lowerFun_monoKS hKK (SigsLe.refl sg) f F lb h

/-- **The lowering is monotone in the step factor** (step 4b): what a function lowers to
    under a step factor, it lowers to under any larger one with the same tables. -/
theorem lowerC_monoS {sg sg' : Sigs} (hS : SigsLe sg sg') (κ : String → Option Kind) (e : Spec.Expr)
    (r : Kind × GoCore.Full.Expr) (h : lowerC K sg κ e = some r) : lowerC K sg' κ e = some r :=
  lowerC_monoKS (Nat.le_refl K) hS κ e r h
theorem lowerFun_monoS {sg sg' : Sigs} (hS : SigsLe sg sg') (f : String) (F : Spec.Func) (lb : List GoCore.Full.Stmt)
    (h : lowerFun K sg f F = some lb) : lowerFun K sg' f F = some lb :=
  lowerFun_monoKS (Nat.le_refl K) hS f F lb h

end MonoWrap
