/-
  # M5, step 4c2b: a tail `match` on an `int`, a `bool` or a `string`

  `lowerT`'s `{ _subj := x; if _subj == lit { .. } else if .. }` (`lowerLits`), run by GoCore
  as galaspec runs the `match`: a literal's test is Go's `==` against the literal, which makes
  no call, so the arms cost GoCore no step; a guard is joined to the test with `&&`; a guarded
  `_`'s test is `true && g`; a last catch-all is the final `else`; when no arm reads the
  subject, the transformer discards it (`_ = x`), still evaluating it.
-/
import Gala.M5.MatchGo

namespace Gala.M5
open Gala.GoCore.Full

/-- A literal's galaspec value. -/
def litVal : Spec.Lit → Spec.Val
  | .int v => .int v
  | .bool b => .bool b
  | .str s => .str s

/-! ## galaspec's side: an arm's pattern on a base value -/

section Spec

theorem beq_comm' {α : Type} [BEq α] [LawfulBEq α] (a b : α) : (a == b) = (b == a) := by
  rw [Bool.eq_iff_iff, beq_iff_eq, beq_iff_eq]; exact eq_comm

theorem litOK_kind {kb : Kind} {l : Spec.Lit} (h : litOK kb l = true) : valKind (litVal l) = some kb := by
  cases l <;> simp_all [litOK, lowerLit, litVal, valKind]

/-- A literal pattern matches a value of its kind exactly when the two are equal. -/
theorem matchPat_lit {ds : Spec.Decls} {L G : Spec.Env} {kb : Kind} {l : Spec.Lit} {sv : Spec.Val}
    (hk : valKind sv = some kb) (hl : litOK kb l = true) (c : Spec.Core) :
    (Spec.matchPat ds L G (.lit l) sv).run.run c =
      (.ok (if Spec.valEq sv (litVal l) then some [] else none), c) := by
  have heq : valKind sv = valKind (litVal l) := hk.trans (litOK_kind hl).symm
  cases l <;> cases sv <;> simp [valKind, litVal] at heq <;>
    simp only [Spec.matchPat, Spec.litMatches, Spec.valEq, litVal, beq_comm'] <;> rfl

theorem matchPat_wild {ds : Spec.Decls} {L G : Spec.Env} (sv : Spec.Val) (c : Spec.Core) :
    (Spec.matchPat ds L G .wild sv).run.run c = (.ok (some []), c) := rfl

/-- A binder on a value of a base kind binds it. -/
theorem matchPat_binder {ds : Spec.Decls} {L G : Spec.Env} {kb : Kind} {x : String} {sv : Spec.Val}
    (hk : valKind sv = some kb) (hkb : kb.base = true) (hx : binderOK x = true) (c : Spec.Core) :
    (Spec.matchPat ds L G (.name x) sv).run.run c = (.ok (some [(x, sv)]), c) := by
  have hcap := binderOK_cap hx
  have hns : ∀ ty c' fs, sv ≠ .sealed ty c' fs := by
    intro ty c' fs h; subst h; cases kb <;> simp_all [valKind, Kind.base]
  cases sv with
  | sealed ty c' fs => exact absurd rfl (hns ty c' fs)
  | _ => simp only [Spec.matchPat, Spec.classifyPatName, List.find?_nil, hcap]; rfl

end Spec

/-! ## GoCore's side: a literal's test -/

section Test
variable (cx : Ctx)

/-- A literal the lowering takes evaluates to its untyped constant. -/
theorem lit_go (n : Nat) (env : Env) (g : St) {kb : Kind} {l : Spec.Lit} (hl : litOK kb l = true)
    (hp : Predeclared cx env) :
    ∃ wl, (evalExpr cx (n + 3) env (lowerLit l).2).run.run g = (.ok wl, g) ∧ VRel (litVal l) wl := by
  cases l with
  | int v =>
    simp only [litOK, lowerLit, Bool.and_eq_true, decide_eq_true_eq] at hl
    refine ⟨.int (.untyped .int) v, ?_, .intU v (represents_of_range hl.2.1 hl.2.2)⟩
    simp only [lowerLit]
    split
    · rw [evalExpr_unary _ _ _ _ _ (by decide), grun_bind, evalExpr_intLit]
      simp [unary]; rfl
    · rw [evalExpr_intLit]
  | bool b => exact ⟨_, evalExpr_predeclared cx (n + 1) env b g hp, .boolU b⟩
  | str s => exact ⟨_, evalExpr_strLit cx (n + 2) env s g, .strU s⟩

/-- **`_subj == lit`**: the test is `true` exactly when the subject equals the literal
    (galaspec's `valEq`), GoCore's state unchanged. -/
theorem litTest_go (n : Nat) (env : Env) (g : St) {kb : Kind} {l : Spec.Lit} (hl : litOK kb l = true)
    (hp : Predeclared cx env) (hkb : kb.base = true) {sv : Spec.Val} {w : Val} (hkv : KV kb sv w) (hnu : ¬ UInt w)
    {scell : Nat} (hs : env.lookup subjName = some scell) (hc : g.cells[scell]? = some w) :
    ∃ t, (evalExpr cx (n + 4) env (litTest l)).run.run g = (.ok (.bool t (Spec.valEq sv (litVal l))), g) := by
  obtain ⟨hvw, hk⟩ := (kv_base hkb).mp hkv
  have hpw : ∀ what, w ≠ .poison what := by intro what h; subst h; cases hvw
  obtain ⟨wl, hwl, hvl⟩ := lit_go cx n env g hl hp
  unfold litTest
  have h1 : (evalExpr cx (n + 3) env (.ident subjName)).run.run g = (.ok w, g) :=
    evalExpr_local cx (n + 2) env subjName scell w g hs hc hpw (by decide)
  rw [evalExpr_binary _ _ _ _ _ _ (by decide) (by decide) hp.1, grun_bind, h1]
  simp only [grun_bind, hwl]
  have hb : binaryKind "==" kb kb = some .bool := by simp [binaryKind, hkb]
  have hr := binary_sim cx n "==" sv (litVal l) w wl kb kb .bool g ⟨[], [], "", #[]⟩ hvw hvl hk (litOK_kind hl) hb
    (by decide) (by decide) (fun h => hnu h.1) (fun h => by simp [isShift] at h)
  have hbo : ((Spec.binop "==" sv (litVal l)).run.run ⟨[], [], "", #[]⟩).1 = .ok (.bool (Spec.valEq sv (litVal l))) := rfl
  rw [hbo] at hr
  obtain ⟨w', hw', hv', -, -⟩ := hr
  obtain ⟨b, t, hb', rfl, -⟩ := vrel_bool hv' rfl
  cases hb'
  exact ⟨t, hw'⟩

/-- `c && lg`, `c` `false`: `false`, `lg` not evaluated. -/
theorem evalExpr_andC_false (n : Nat) (env : Env) (c lg : Expr) (g : St) (t : Ty)
    (h1 : (evalExpr cx n env c).run.run g = (.ok (.bool t false), g)) :
    (evalExpr cx (n + 1) env (.binary "&&" c lg)).run.run g = (.ok (.bool t false), g) := by
  rw [evalExpr_and, grun_bind, h1]
  rfl

/-- `c && lg`, `c` `true`: `lg`'s value, as a `bool`. -/
theorem evalExpr_andC_true (n : Nat) (env : Env) (c lg : Expr) (g g2 : St) (t t2 : Ty) (b : Bool)
    (h1 : (evalExpr cx n env c).run.run g = (.ok (.bool t true), g))
    (h2 : (evalExpr cx n env lg).run.run g = (.ok (.bool t2 b), g2)) :
    (evalExpr cx (n + 1) env (.binary "&&" c lg)).run.run g =
      (.ok (.bool (boolType (.bool t true) (.bool t2 b)) b), g2) := by
  rw [evalExpr_and, grun_bind, h1]
  simp only [grun_bind, gasBool, ite_true, h2, run_pureM]

/-- `c && lg`, `c` `true`: `lg`'s stop. -/
theorem evalExpr_andC_err (n : Nat) (env : Env) (c lg : Expr) (g g2 : St) (t : Ty) (e : Stop)
    (h1 : (evalExpr cx n env c).run.run g = (.ok (.bool t true), g))
    (h2 : (evalExpr cx n env lg).run.run g = (.error e, g2)) :
    (evalExpr cx (n + 1) env (.binary "&&" c lg)).run.run g = (.error e, g2) := by
  rw [evalExpr_and, grun_bind, h1]
  simp only [grun_bind, gasBool, ite_true, h2]

/-- An arm's `if`, its test `true`: the body's stop is the `if`'s. -/
theorem condIf_hit (M : Nat) (env : Env) (c : Expr) (body : List Stmt) (els : Option Stmt) (g g2 : St) (t : Ty)
    (hc : (evalExpr cx (M + 72) env.push c).run.run g = (.ok (.bool t true), g2)) :
    ∀ e g'', (execStmts cx (M + 71) env.push.push body).run.run g2 = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none c body els]).run.run g = (.error e, g'') := by
  intro e g'' h
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_true cx (M + 71) env c body els g g2 t hc,
    show M + 71 + 1 = (M + 71) + 1 from rfl, execBlock_run, h]
  rfl

/-- An arm's `if`, its test `false`: the `else`'s stop is the `if`'s. -/
theorem condIf_miss (M : Nat) (env : Env) (c : Expr) (body : List Stmt) (E : Stmt) (g g2 : St) (t : Ty)
    (hc : (evalExpr cx (M + 72) env.push c).run.run g = (.ok (.bool t false), g2)) :
    ∀ e g'', (execStmt cx (M + 72) env.push E).run.run g2 = (.error e, g'') →
      (execStmts cx (M + 74) env [.if_ none c body (some E)]).run.run g = (.error e, g'') := by
  intro e g'' h
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl, execStmt_if_false cx (M + 71) env c body _ g g2 t hc]
  simp only []
  rw [show M + 71 + 1 = M + 72 from rfl, h]
  rfl

/-- An arm's `if`, its test stopping: the `if` stops. -/
theorem condIf_err (M : Nat) (env : Env) (c : Expr) (body : List Stmt) (els : Option Stmt) (g g2 : St) (e : Stop)
    (hc : (evalExpr cx (M + 72) env.push c).run.run g = (.error e, g2)) :
    (execStmts cx (M + 74) env [.if_ none c body els]).run.run g = (.error e, g2) := by
  rw [show M + 74 = (M + 73) + 1 from rfl]
  apply execStmts_one_err
  rw [show M + 73 = (M + 71) + 2 from rfl]
  exact execStmt_if_err cx (M + 71) env c body els g g2 e hc

/-- The `else` hung as a block: its statements' stop. -/
theorem elseOf_blk (M : Nat) (env : Env) (X : List Stmt) (hX : ∀ i c b e, X ≠ [.if_ i c b e]) (g : St) :
    ∀ e g'', (execStmts cx (M + 70) env.push.push X).run.run g = (.error e, g'') →
      (execStmt cx (M + 72) env.push (elseOf X)).run.run g = (.error e, g'') := by
  intro e g'' h
  have hE : elseOf X = .block X := by
    unfold elseOf; split
    · rename_i i c b e' ; exact absurd rfl (hX i c b e')
    · rfl
  rw [hE, show M + 72 = (M + 71) + 1 from rfl, execStmt_block, show M + 71 = (M + 70) + 1 from rfl,
    execBlock_run, h]
  rfl

/-- The `else` hung as the next clause, `else if`: that clause's stop. -/
theorem elseOf_if (M : Nat) (env : Env) (i : Option Stmt) (c : Expr) (b : List Stmt) (e' : Option Stmt) (g : St) :
    ∀ e g'', (execStmts cx (M + 73) env.push [.if_ i c b e']).run.run g = (.error e, g'') →
      (execStmt cx (M + 72) env.push (elseOf [.if_ i c b e'])).run.run g = (.error e, g'') := by
  intro e g'' h
  rw [show M + 73 = (M + 72) + 1 from rfl, execStmts_cons] at h
  show (execStmt cx (M + 72) env.push (.if_ i c b e')).run.run g = _
  revert h
  rcases (execStmt cx (M + 72) env.push (.if_ i c b e')).run.run g with ⟨_ | env', g1⟩
  · exact id
  · simp only []
    rw [execStmts_nil]
    intro h; cases h

end Test

/-! ## The arms -/

/-- What an arm on a base value matches: a literal its equal, a catch-all anything. -/
def LitPat.hit (sv : Spec.Val) : LitPat → Bool
  | .lit l => Spec.valEq sv (litVal l)
  | _ => true

/-- Some unguarded arm matches the value: galaspec never runs out of arms. -/
def LCov (sv : Spec.Val) (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) : Prop :=
  ∃ a ∈ arms, a.2.1 = none ∧ ∃ lp, litPat a.1 = some lp ∧ lp.hit sv = true

theorem lcov_tail {sv : Spec.Val} {a : Spec.Pat × Option Spec.Expr × Spec.Expr}
    {rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)}
    (hmiss : a.2.1 = none → ∀ lp, litPat a.1 = some lp → lp.hit sv = false) (h : LCov sv (a :: rest)) :
    LCov sv rest := by
  obtain ⟨a', ha, hg, lp, hlp, hh⟩ := h
  rcases List.mem_cons.mp ha with rfl | ha
  · rw [hmiss hg lp hlp] at hh; cases hh
  · exact ⟨a', ha, hg, lp, hlp, hh⟩

section Cons
variable {K : Nat} {sg : Sigs}

theorem lowerLits_cons {r : Option Kind} {κ : String → Option Kind} {kb : Kind} {cov : Bool}
    {p : Spec.Pat} {g : Option Spec.Expr} {b : Spec.Expr} {rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)}
    {k : Kind} {ch : List Stmt} (h : lowerLits K sg r κ kb cov ((p, g, b) :: rest) = some (k, ch)) :
    ∃ lp tl, litPat p = some lp ∧ tailOf K sg r (bindKinds κ (lp.binds kb)) b = some (k, tl) ∧
      ((∃ c, litCond kb lp g (lowerG K sg κ g) = some c ∧
        ((rest = [] ∧ cov = true ∧ ch = [.if_ none c tl (some (.block [panicS "unreachable"]))]) ∨
         (∃ chR, lowerLits K sg r κ kb cov rest = some (k, chR) ∧ ch = [.if_ none c tl (some (elseOf chR))]))) ∨
       (litCond kb lp g (lowerG K sg κ g) = none ∧ g = none ∧ rest = [] ∧ lp.isCatch = true ∧ ch = lp.decls ++ tl)) := by
  unfold lowerLits at h
  cases hlp : litPat p with
  | none => simp [hlp] at h
  | some lp =>
  simp only [hlp] at h
  cases htl : armOf b (fun _ => lowerT K sg r (bindKinds κ (lp.binds kb)) b)
      (fun _ => lowerC K sg (bindKinds κ (lp.binds kb)) b) with
  | none => rw [htl] at h; cases h
  | some q =>
    rw [htl] at h
    obtain ⟨k0, tl⟩ := q
    simp only at h
    refine ⟨lp, tl, rfl, ?_⟩
    cases hc : litCond kb lp g (lowerG K sg κ g) with
    | some c =>
      rw [hc] at h
      cases rest with
      | nil =>
        by_cases hcov : cov = true
        · simp only [hcov, ite_true, Option.some.injEq, Prod.mk.injEq] at h
          obtain ⟨rfl, rfl⟩ := h
          exact ⟨htl, .inl ⟨c, rfl, .inl ⟨rfl, hcov, rfl⟩⟩⟩
        · simp [hcov] at h
      | cons a rest' =>
        simp only at h
        cases hr : lowerLits K sg r κ kb cov (a :: rest') with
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
            exact ⟨htl, .inl ⟨c, rfl, .inr ⟨chR, by first | exact hr | rfl, rfl⟩⟩⟩
          · cases h
    | none =>
      rw [hc] at h
      by_cases hh : g.isNone = true ∧ rest.isEmpty = true ∧ lp.isCatch = true
      · simp only [hh, and_self, ite_true, Option.some.injEq, Prod.mk.injEq] at h
        obtain ⟨rfl, rfl⟩ := h
        simp only [Option.isNone_iff_eq_none, List.isEmpty_iff] at hh
        obtain ⟨hg, hre, hcat⟩ := hh
        exact ⟨htl, .inr ⟨rfl, hg, hre, hcat, rfl⟩⟩
      · simp only [hh, ite_false] at h; cases h

/-- A clause's test, taken apart. -/
theorem litCond_some {kb : Kind} {lp : LitPat} {g : Option Spec.Expr} {o : Option (Kind × Expr)} {c : Expr}
    (h : litCond kb lp g o = some c) :
    (∃ l, lp = .lit l ∧ g = none ∧ litOK kb l = true ∧ c = litTest l) ∨
    (∃ l ge lg, lp = .lit l ∧ g = some ge ∧ o = some (.bool, lg) ∧ litOK kb l = true ∧
      c = .binary "&&" (litTest l) lg) ∨
    (∃ ge lg, lp = .wild ∧ g = some ge ∧ o = some (.bool, lg) ∧ c = .binary "&&" trueE lg) := by
  unfold litCond at h
  split at h
  · split at h
    · cases h; exact .inl ⟨_, rfl, rfl, by assumption, rfl⟩
    · cases h
  · split at h
    · cases h; exact .inr (.inl ⟨_, _, _, rfl, rfl, rfl, by assumption, rfl⟩)
    · cases h
  · cases h; exact .inr (.inr ⟨_, _, rfl, rfl, rfl, rfl⟩)
  · cases h

theorem litPat_lit {p : Spec.Pat} {l : Spec.Lit} (h : litPat p = some (.lit l)) : p = .lit l := by
  cases p <;> simp [litPat] at h
  subst h; rfl

theorem litPat_wild {p : Spec.Pat} (h : litPat p = some .wild) : p = .wild := by
  cases p <;> simp [litPat] at h
  rfl

theorem litPat_bind {p : Spec.Pat} {x : String} (h : litPat p = some (.bind x)) : p = .name x ∧ binderOK x = true := by
  cases p <;> simp [litPat] at h
  obtain ⟨hx, rfl⟩ := h
  exact ⟨rfl, hx⟩

end Cons

/-- The subject's cell, where some arm reads it. -/
def SubjAt (env : Env) (g : St) (w : Val) : Prop :=
  ∃ scell, env.lookup subjName = some scell ∧ g.cells[scell]? = some w

theorem subjAt_push {env : Env} {g : St} {w : Val} (h : SubjAt env g w) : SubjAt env.push g w := by
  obtain ⟨c, h1, h2⟩ := h; exact ⟨c, by rw [Env.lookup_push]; exact h1, h2⟩

theorem subjAt_frame {env : Env} {g g' : St} {w : Val} (h : SubjAt env g w) (hg : GFrame g g') : SubjAt env g' w := by
  obtain ⟨c, h1, h2⟩ := h; exact ⟨c, h1, pre_get hg.1 h2⟩

section Arms
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

/-- **A guarded clause whose first operand holds**, `if c1 && g { tail } else E`: galaspec's
    pattern matched with no binder, then the guard decides, as Go's `&&`. -/
theorem guardC_sim (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihT : TailSim ds cx P K sg d)
    (r : Option Kind) (κ : String → Option Kind) (s0 : Spec.St) (g0 : St) (hs0 : sg.S * s0.steps ≤ g0.steps)
    (sv : Spec.Val) (p : Spec.Pat) (ge b : Spec.Expr) (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
    (k : Kind) (tl : List Stmt) (c1 lg : Expr) (E : Stmt)
    (htl : tailOf K sg r κ b = some (k, tl)) (hlg : lowerC K sg κ ge = some (.bool, lg))
    (t : Spec.St) (g : St) (env : Env) (hi : Inv3 cx P sg κ t.toCore g env)
    (hloc : t.locals = s0.locals) (hsf : SFrame s0.toCore t.toCore) (hg0 : GFrame g0 g)
    (hinv : g0.steps + sg.S * t.steps ≤ g.steps + sg.S * s0.steps) (M : Nat) (hM : K * d + 10 ≤ M)
    (hm : (Spec.matchPat ds t.locals t.globals p sv).run.run t.toCore = (.ok (some []), t.toCore))
    (t1 : Ty) (hc1 : (evalExpr cx (M + 71) env.push c1).run.run g = (.ok (.bool t1 true), g))
    (hE : ∀ (t2 : Spec.St) (g2 : St), Inv3 cx P sg κ t2.toCore g2 env → t2.locals = s0.locals →
      SFrame s0.toCore t2.toCore → GFrame g0 g2 → GFrame g g2 →
      g0.steps + sg.S * t2.steps ≤ g2.steps + sg.S * s0.steps →
      ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv rest).run.run t2)
        ((execStmt cx (M + 72) env.push E).run.run g2)) :
    ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv ((p, some ge, b) :: rest)).run.run t)
      ((execStmts cx (M + 74) env [.if_ none (.binary "&&" c1 lg) tl (some E)]).run.run g) := by
  obtain ⟨hh0, hgl0, ho0⟩ := sframe_parts hsf
  have ht0 : ({ t with locals := pushLocals t.locals [] } : Spec.St) = t := rfl
  have hE' := ihE κ ge .bool lg hlg t g env.push (inv3_push cx P sg hi) (by omega) (M + 71) (by omega)
  rcases hge : (Spec.eval ds d ge).run.run t with ⟨_ | gv, t2⟩
  · rename_i e
    rw [evalCases_guard_err ds d _ p ge b rest t [] hm e t2 (by rw [ht0]; exact hge)]
    rw [hge] at hE'
    cases e with
    | panic pc m =>
      obtain ⟨pv, g2, hg2, hpr, ho, hgf⟩ := hE'
      exact ⟨pv, g2, condIf_err cx M env _ tl _ g g2 _ (evalExpr_andC_err cx (M + 71) env.push c1 lg g g2 t1 _ hc1 hg2),
        hpr, ho.trans ho0, gframe_trans hg0 hgf⟩
    | ret => exact hE'.elim
    | _ => trivial
  · rw [hge] at hE'
    obtain ⟨w2, g2, hg2, hkv2, -, hsf2, hgf2, hsp2⟩ := hE'
    obtain ⟨hv2, hk2⟩ := kv_vrel rfl hkv2
    obtain ⟨bv, tb, rfl, rfl, -⟩ := vrel_bool hv2 hk2
    rw [evalCases_guard_bool ds d _ p ge b rest t [] hm bv t2 (by rw [ht0]; exact hge)]
    have hcond := evalExpr_andC_true cx (M + 71) env.push c1 lg g g2 t1 tb bv hc1 hg2
    obtain ⟨hl2, hgl2, ho2⟩ := sframe_parts hsf2
    have hi2 : Inv3 cx P sg κ t2.toCore g2 env := inv3_frame hi hsf2 hgf2
    simp only [SpentN] at hsp2
    cases bv
    · simp only [Bool.false_eq_true, ite_false]
      have ht2 : ({ t2 with locals := Spec.exitScope t2.locals t.locals.length } : Spec.St) = t2 := by
        rw [hl2, exitScope_self, ← hl2]
      rw [ht2]
      have hR := hE t2 g2 hi2 (hl2.trans hloc) (sframe_trans hsf hsf2) (gframe_trans hg0 hgf2) hgf2 (by omega)
      exact resT_err (fun e g'' h => condIf_miss cx M env _ tl E g g2 _ hcond e g'' h) hR
    · simp only [ite_true]
      have hT := ihT r κ b k tl htl t2 g2 env.push.push (inv3_push cx P sg (inv3_push cx P sg hi2))
        (by omega) (M + 71) (by omega)
      have hY := resT_err (Y := (execStmts cx (M + 74) env [.if_ none (.binary "&&" c1 lg) tl (some E)]).run.run g)
        (fun e g'' h => condIf_hit cx M env _ tl _ g g2 _ hcond e g'' h) hT
      rw [show t.locals.length = s0.locals.length from by rw [hloc]]
      refine resT_anchor (by exact (sframe_trans hsf hsf2).1) (by rw [hgl2, hgl0]) (by rw [ho2, ho0])
        (gframe_trans hg0 hgf2) ?_ ⟨[], by rw [hl2, hloc]; rfl⟩ hY
      show g0.steps + sg.S * t2.steps ≤ g2.steps + sg.S * s0.steps
      omega

theorem litUses_tail {a : Spec.Pat × Option Spec.Expr × Spec.Expr} {rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)}
    (h : litUses rest = true) : litUses (a :: rest) = true := by
  simp only [litUses, List.any_cons, Bool.or_eq_true] at h ⊢; exact .inr h

theorem litUses_head {p : Spec.Pat} {g : Option Spec.Expr} {b : Spec.Expr}
    {rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} (hp : p ≠ .wild) : litUses ((p, g, b) :: rest) = true := by
  simp only [litUses, List.any_cons, Bool.or_eq_true]
  left; cases p <;> simp_all

/-- **The arms of a `match` on a base value** (step 4c2b), from galaspec's `evalCases` and
    GoCore's chain of clauses, the subject's cell `w` where an arm reads it. -/
theorem lits_sim (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihT : TailSim ds cx P K sg d)
    (r : Option Kind) (κ : String → Option Kind) (kb : Kind) (cov : Bool) (hkb : kb.base = true)
    (s0 : Spec.St) (g0 : St) (hs0 : sg.S * s0.steps ≤ g0.steps)
    (sv : Spec.Val) (w : Val) (hkv : KV kb sv w) (hnu : ¬ UInt w) :
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (k : Kind) (ch : List Stmt),
    lowerLits K sg r κ kb cov arms = some (k, ch) → LCov sv arms →
    ∀ (t : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ t.toCore g env →
      (∀ y, binderOK y = true → (env.scopes.headD []).lookup y = none) →
      (litUses arms = true → SubjAt env g w) →
      t.locals = s0.locals → SFrame s0.toCore t.toCore → GFrame g0 g →
      g0.steps + sg.S * t.steps ≤ g.steps + sg.S * s0.steps →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv arms).run.run t) ((execStmts cx N env ch).run.run g) := by
  have hvk := ((kv_base hkb).mp hkv).2
  intro arms
  induction arms with
  | nil => intro k ch hl; simp [lowerLits] at hl
  | cons a rest ih =>
  intro k ch hl hcov t g env hi hfresh hsub hloc hsf hg0 hinv N hN
  obtain ⟨p, gd, b⟩ := a
  obtain ⟨hh0, hgl0, ho0⟩ := sframe_parts hsf
  simp only [List.length_cons] at hN
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 74 := ⟨N - 74, by omega⟩
  obtain ⟨lp, tl, hlp, htl, ⟨c, hc, hch⟩ | ⟨hc, rfl, rfl, hcat, rfl⟩⟩ := lowerLits_cons hl
  · -- a clause: its `else`
    obtain ⟨E, rfl, hE⟩ : ∃ E, ch = [.if_ none c tl (some E)] ∧
        ∀ (t2 : Spec.St) (g2 : St), Inv3 cx P sg κ t2.toCore g2 env → t2.locals = s0.locals →
          SFrame s0.toCore t2.toCore → GFrame g0 g2 → GFrame g g2 →
          g0.steps + sg.S * t2.steps ≤ g2.steps + sg.S * s0.steps → LCov sv rest →
          ResT sg.S (· = ·) r k s0 g0 ((Spec.evalCases ds d sv rest).run.run t2)
            ((execStmt cx (M + 72) env.push E).run.run g2) := by
      rcases hch with ⟨rfl, -, rfl⟩ | ⟨chR, hchR, rfl⟩
      · exact ⟨_, rfl, fun _ _ _ _ _ _ _ _ hc' => by obtain ⟨_, ha, _⟩ := hc'; cases ha⟩
      · refine ⟨_, rfl, fun t2 g2 hi2 hl2 hsf2 hg02 hgg2 hinv2 hcov2 => ?_⟩
        have hsubR : litUses rest = true → SubjAt env g2 w :=
          fun hu => subjAt_frame (hsub (litUses_tail hu)) hgg2
        by_cases hX : ∃ i c' b' e', chR = [.if_ i c' b' e']
        · obtain ⟨i, c', b', e', rfl⟩ := hX
          have hR := ih k _ hchR hcov2 t2 g2 env.push (inv3_push cx P sg hi2) (fun y _ => by simp [Env.push])
            (fun hu => subjAt_push (hsubR hu)) hl2 hsf2 hg02 hinv2 (M + 73) (by omega)
          exact resT_err (fun e g'' h => elseOf_if cx M env i c' b' e' g2 e g'' h) hR
        · have hX' : ∀ i c' b' e', chR ≠ [.if_ i c' b' e'] := fun i c' b' e' h => hX ⟨i, c', b', e', h⟩
          have hR := ih k _ hchR hcov2 t2 g2 env.push.push (inv3_push cx P sg (inv3_push cx P sg hi2))
            (fun y _ => by simp [Env.push]) (fun hu => subjAt_push (subjAt_push (hsubR hu))) hl2 hsf2 hg02 hinv2
            (M + 70) (by omega)
          exact resT_err (fun e g'' h => elseOf_blk cx M env chR hX' g2 e g'' h) hR
    have hpre := (inv3_push cx P sg hi).inv.pre
    rcases litCond_some hc with ⟨l, rfl, rfl, hok, rfl⟩ | ⟨l, ge, lg, rfl, rfl, hlg, hok, rfl⟩ |
      ⟨ge, lg, rfl, rfl, hlg, rfl⟩
    · -- `if _subj == lit { tail } else E`
      have hp := litPat_lit hlp; subst hp
      obtain ⟨scell, hs, hcl⟩ := hsub (litUses_head (by simp))
      obtain ⟨tt, htest⟩ := litTest_go cx (M + 68) env.push g hok hpre hkb hkv hnu
        (by rw [Env.lookup_push]; exact hs) hcl
      have hm := matchPat_lit (ds := ds) (L := t.locals) (G := t.globals) hvk hok t.toCore
      by_cases hb : Spec.valEq sv (litVal l) = true
      · rw [hb] at htest hm
        rw [evalCases_hit ds d _ _ b rest t [] (by rw [hm]; rfl)]
        have hT := ihT r κ b k tl htl t g env.push.push (inv3_push cx P sg (inv3_push cx P sg hi)) (by omega)
          (M + 71) (by omega)
        have hY := resT_err (Y := (execStmts cx (M + 74) env [.if_ none (litTest l) tl (some E)]).run.run g)
          (fun e g'' h => condIf_hit cx M env _ tl _ g g _ htest e g'' h) hT
        rw [show t.locals.length = s0.locals.length from by rw [hloc]]
        exact resT_anchor (by exact hsf.1) (by exact hgl0) (by exact ho0) hg0 (by show _ ≤ _; first | omega | (simp; omega))
          ⟨[], by show t.locals = [] ++ s0.locals; rw [hloc]; rfl⟩ hY
      · simp only [Bool.not_eq_true] at hb
        rw [hb] at htest hm
        rw [evalCases_miss ds d _ _ b rest t (by rw [hm]; rfl)]
        have hcov' := lcov_tail (a := (.lit l, none, b)) (fun _ lp' hlp' => by
          rw [hlp] at hlp'; cases hlp'; exact hb) hcov
        exact resT_err (fun e g'' h => condIf_miss cx M env _ tl E g g _ htest e g'' h)
          (hE t g hi hloc hsf hg0 (gframe_refl g) hinv hcov')
    · -- `if _subj == lit && g { tail } else E`
      have hp := litPat_lit hlp; subst hp
      have hlg' : lowerC K sg κ ge = some (.bool, lg) := by simpa [lowerG] using hlg
      obtain ⟨scell, hs, hcl⟩ := hsub (litUses_head (by simp))
      obtain ⟨tt, htest⟩ := litTest_go cx (M + 67) env.push g hok hpre hkb hkv hnu
        (by rw [Env.lookup_push]; exact hs) hcl
      have hm := matchPat_lit (ds := ds) (L := t.locals) (G := t.globals) hvk hok t.toCore
      have hcov' := lcov_tail (a := (.lit l, some ge, b)) (fun h => by cases h) hcov
      by_cases hb : Spec.valEq sv (litVal l) = true
      · rw [hb] at htest hm
        exact guardC_sim ds cx P K sg d ihE ihT r κ s0 g0 hs0 sv _ ge b rest k tl _ lg E htl hlg' t g env hi
          hloc hsf hg0 hinv M (by omega) hm tt htest
          (fun t2 g2 hi2 hl2 hsf2 hg02 hgg2 hinv2 => hE t2 g2 hi2 hl2 hsf2 hg02 hgg2 hinv2 hcov')
      · simp only [Bool.not_eq_true] at hb
        rw [hb] at htest hm
        rw [Spec.evalCases_nomatch ds d _ _ (some ge) b rest t (by rw [hm]; rfl)]
        exact resT_err (fun e g'' h => condIf_miss cx M env _ tl E g g _
            (evalExpr_andC_false cx (M + 71) env.push _ lg g tt htest) e g'' h)
          (hE t g hi hloc hsf hg0 (gframe_refl g) hinv hcov')
    · -- `if true && g { tail } else E`
      have hp := litPat_wild hlp; subst hp
      have hlg' : lowerC K sg κ ge = some (.bool, lg) := by simpa [lowerG] using hlg
      have hcov' := lcov_tail (a := (.wild, some ge, b)) (fun h => by cases h) hcov
      have htrue : (evalExpr cx (M + 71) env.push trueE).run.run g = (.ok (.bool (.untyped .bool) true), g) :=
        evalExpr_predeclared cx (M + 69) env.push true g hpre
      exact guardC_sim ds cx P K sg d ihE ihT r κ s0 g0 hs0 sv _ ge b rest k tl _ lg E htl hlg' t g env hi
        hloc hsf hg0 hinv M (by omega) (matchPat_wild sv t.toCore) _ htrue
        (fun t2 g2 hi2 hl2 hsf2 hg02 hgg2 hinv2 => hE t2 g2 hi2 hl2 hsf2 hg02 hgg2 hinv2 hcov')
  · -- the last arm, a catch-all with no guard
    cases lp with
    | lit l => simp [LitPat.isCatch] at hcat
    | wild =>
      have hp := litPat_wild hlp; subst hp
      rw [evalCases_hit ds d _ _ b [] t [] (matchPat_wild sv t.toCore)]
      have hT := ihT r κ b k tl htl t g env hi (by omega) (M + 74) (by omega)
      rw [show t.locals.length = s0.locals.length from by rw [hloc]]
      simp only [LitPat.decls, List.nil_append]
      exact resT_anchor (by exact hsf.1) (by exact hgl0) (by exact ho0) hg0 (by show _ ≤ _; first | omega | (simp; omega))
        ⟨[], by show t.locals = [] ++ s0.locals; rw [hloc]; rfl⟩ hT
    | bind x =>
      obtain ⟨hp, hx⟩ := litPat_bind hlp; subst hp
      obtain ⟨hx_, hxt, hxf, -⟩ := binderOK_ne hx
      obtain ⟨scell, hs, hcl⟩ := hsub (litUses_head (by simp))
      rw [evalCases_hit ds d _ _ b [] t _ (matchPat_binder hvk hkb hx t.toCore)]
      have hpw : ∀ what, w ≠ .poison what := by
        intro what h; subst h; cases ((kv_base hkb).mp hkv).1
      have hdef := execStmts_define cx M env x (.ident subjName) tl g g _ hx_ (hfresh x hx)
        (fun _ _ h => by cases h) (fun _ _ h => by cases h)
        (evalExpr_local cx (M + 69) env subjName scell _ g hs hcl hpw (by decide))
        (by cases ((kv_base hkb).mp hkv).1 <;> rfl)
      have hi1 := inv3_decl cx P sg hi .val x hx_ hxt hxf _ _ kb hkv
      have hT := ihT r _ b k tl htl (declSt .val x sv t) _ _ hi1 (by simp [declSt, declG]; omega)
        (M + 74) (by omega)
      show ResT _ _ _ _ _ _ _ ((execStmts cx (M + 74) env ([defineS x (.ident subjName)] ++ tl)).run.run g)
      rw [List.singleton_append, hdef, show t.locals.length = s0.locals.length from by rw [hloc]]
      exact resT_anchor (by exact hsf.1) (by exact hgl0) (by exact ho0) (gframe_trans hg0 (gframe_push _ _ _))
        (by show _ ≤ _; simp [declSt]; omega)
        ⟨[(x, ⟨sv, false⟩)], by
          show pushLocals t.locals [(x, sv)] = _ :: s0.locals
          rw [← hloc]; simp [pushLocals, Spec.bind, hx_]⟩ hT

end Arms

section Blank
variable (cx : Ctx)

/-- `_ = x`: `x` evaluated, its value dropped. -/
theorem execStmts_blankE (M : Nat) (env : Env) (lx : Expr) (rest : List Stmt) (g g' : St) (w : Val)
    (hta : ∀ x te, lx ≠ .typeAssert x te) (hix : ∀ x i, lx ≠ .index x [i])
    (hr : (evalExpr cx (M + 70) env lx).run.run g = (.ok w, g')) (hres : w.results = [w]) :
    (execStmts cx (M + 74) env (.assign "=" [.ident "_"] [lx] :: rest)).run.run g =
      (execStmts cx (M + 74) env rest).run.run g' := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons]
  have : (execStmt cx (M + 73) env (.assign "=" [.ident "_"] [lx])).run.run g = (.ok env, g') := by
    rw [execStmt]
    show (assign cx (M + 72) env "=" [.ident "_"] [lx]).run.run g = _
    rw [show M + 72 = (M + 71) + 1 from rfl, assign]
    simp only [show ("=" == ":=") = false from rfl, Bool.false_eq_true, ite_false]
    simp only [show ("=" == "=") = true from rfl, ite_true, grun_bind, run_pureM, List.length_singleton]
    simp only [List.mapM_cons, List.mapM_nil, grun_bind, run_pureM]
    rw [show M + 71 = (M + 70) + 1 from rfl, rhsValues_one cx (M + 70) env lx hta hix, hr]
    simp only [hres, List.length_singleton, bne_self_eq_false, Bool.false_eq_true, ite_false, List.zip_cons_cons,
      List.zip_nil_right, List.forIn_cons, List.forIn_nil, grun_bind, run_pureM]
  rw [this]

theorem execStmts_blankE_err (M : Nat) (env : Env) (lx : Expr) (rest : List Stmt) (g g' : St) (e : Stop)
    (hta : ∀ x te, lx ≠ .typeAssert x te) (hix : ∀ x i, lx ≠ .index x [i])
    (hr : (evalExpr cx (M + 70) env lx).run.run g = (.error e, g')) :
    (execStmts cx (M + 74) env (.assign "=" [.ident "_"] [lx] :: rest)).run.run g = (.error e, g') := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons]
  have : (execStmt cx (M + 73) env (.assign "=" [.ident "_"] [lx])).run.run g = (.error e, g') := by
    rw [execStmt]
    show (assign cx (M + 72) env "=" [.ident "_"] [lx]).run.run g = _
    rw [show M + 72 = (M + 71) + 1 from rfl, assign]
    simp only [show ("=" == ":=") = false from rfl, Bool.false_eq_true, ite_false]
    simp only [show ("=" == "=") = true from rfl, ite_true, grun_bind, run_pureM, List.length_singleton]
    simp only [List.mapM_cons, List.mapM_nil, grun_bind, run_pureM]
    rw [show M + 71 = (M + 70) + 1 from rfl, rhsValues_one cx (M + 70) env lx hta hix, hr]
  rw [this]

end Blank

section Cover
variable {K : Nat} {sg : Sigs}

/-- Each unguarded literal arm the lowering takes is of the subject's kind. -/
theorem lowerLits_litOK {r : Option Kind} {κ : String → Option Kind} {kb : Kind} {cov : Bool} :
    ∀ {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} {k : Kind} {ch : List Stmt},
    lowerLits K sg r κ kb cov arms = some (k, ch) →
    ∀ a ∈ arms, a.2.1 = none → ∀ l, a.1 = .lit l → litOK kb l = true
  | [], _, _, h => by simp [lowerLits] at h
  | (p, g, b) :: rest, k, ch, h => by
    intro a ha hg l hl
    obtain ⟨lp, tl, hlp, -, ⟨c, hc, hch⟩ | ⟨hc, -, rfl, hcat, -⟩⟩ := lowerLits_cons h
    · rcases List.mem_cons.mp ha with rfl | ha
      · simp only at hg hl; subst hg hl
        simp only [litPat] at hlp; cases hlp
        rcases litCond_some hc with ⟨l', h1, -, hok, -⟩ | ⟨_, _, _, -, h2, -⟩ | ⟨_, _, -, h2, -⟩
        · cases h1; exact hok
        · cases h2
        · cases h2
      · rcases hch with ⟨rfl, -⟩ | ⟨chR, hchR, -⟩
        · cases ha
        · exact lowerLits_litOK hchR a ha hg l hl
    · rcases List.mem_cons.mp ha with rfl | ha
      · simp only at hl; subst hl
        simp only [litPat] at hlp; cases hlp; simp [LitPat.isCatch] at hcat
      · cases ha

/-- A chain ends with a catch-all, or `cov`. -/
theorem lowerLits_end {r : Option Kind} {κ : String → Option Kind} {kb : Kind} {cov : Bool} :
    ∀ {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} {k : Kind} {ch : List Stmt},
    lowerLits K sg r κ kb cov arms = some (k, ch) →
    cov = true ∨ ∃ a ∈ arms, a.2.1 = none ∧ ∃ lp, litPat a.1 = some lp ∧ lp.isCatch = true
  | [], _, _, h => by simp [lowerLits] at h
  | (p, g, b) :: rest, k, ch, h => by
    obtain ⟨lp, tl, hlp, -, ⟨c, -, hch⟩ | ⟨-, rfl, rfl, hcat, -⟩⟩ := lowerLits_cons h
    · rcases hch with ⟨-, hcov, -⟩ | ⟨chR, hchR, -⟩
      · exact .inl hcov
      · rcases lowerLits_end hchR with h | ⟨a, ha, h⟩
        · exact .inl h
        · exact .inr ⟨a, List.mem_cons_of_mem _ ha, h⟩
    · exact .inr ⟨_, List.mem_cons_self .., rfl, lp, hlp, hcat⟩

theorem lcov_of_lowerLits {r : Option Kind} {κ : String → Option Kind} {kb : Kind}
    {arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)} {k : Kind} {ch : List Stmt}
    (h : lowerLits K sg r κ kb (litCov arms) arms = some (k, ch)) (hkb : kb.base = true) {sv : Spec.Val}
    (hk : valKind sv = some kb) : LCov sv arms := by
  rcases lowerLits_end h with hc | ⟨a, ha, hg, lp, hlp, hcat⟩
  · simp only [litCov, Bool.and_eq_true, List.any_eq_true, Option.isNone_iff_eq_none] at hc
    obtain ⟨⟨at', hat, hgt, hpt⟩, ⟨af, haf, hgf, hpf⟩⟩ := hc
    have hpt' : at'.1 = .lit (.bool true) := by
      revert hpt; rcases at'.1 with _ | _ | ⟨_ | ⟨_ | _⟩ | _⟩ | _ | _ | _ <;> simp
    have hpf' : af.1 = .lit (.bool false) := by
      revert hpf; rcases af.1 with _ | _ | ⟨_ | ⟨_ | _⟩ | _⟩ | _ | _ | _ <;> simp
    have hkb' : kb = .bool := by
      have := lowerLits_litOK h at' hat hgt _ hpt'
      simp [litOK, lowerLit] at this; exact this.symm
    subst hkb'
    cases sv <;> simp [valKind] at hk
    rename_i bv
    cases bv
    · exact ⟨af, haf, hgf, .lit (.bool false), by rw [hpf']; rfl, by simp [LitPat.hit, litVal, Spec.valEq]⟩
    · exact ⟨at', hat, hgt, .lit (.bool true), by rw [hpt']; rfl, by simp [LitPat.hit, litVal, Spec.valEq]⟩
  · refine ⟨a, ha, hg, lp, hlp, ?_⟩
    cases lp <;> simp_all [LitPat.isCatch, LitPat.hit]

end Cover

section Subj
variable (cx : Ctx) (P : String) (sg : Sigs)

/-- The subject's binding stops where its expression does. -/
theorem bindSubj_err (M : Nat) (env : Env) (u : Bool) (lx : Expr) (ch : List Stmt) (g g' : St) (e : Stop)
    (hta : ∀ x te, lx ≠ .typeAssert x te) (hix : ∀ x i, lx ≠ .index x [i])
    (hg : (evalExpr cx (M + 70) env lx).run.run g = (.error e, g')) :
    (execStmts cx (M + 74) env (bindSubj u lx :: ch)).run.run g = (.error e, g') := by
  unfold bindSubj
  split
  · rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 69) + 4 from rfl, defineS,
      execStmt_define_err cx (M + 69) env subjName lx g g' _ hta hix hg]
  · rw [execStmts_blankE_err cx M env lx ch g g' _ hta hix hg]

/-- **The subject's binding** in a fresh scope, `_subj := x` or `_ = x`: the chain then runs
    in a scope that binds only `_subj` (so no binder is in it yet), from a state of as many
    steps, the subject's cell holding its value's default form where an arm reads it. -/
theorem bindSubj_ok (M : Nat) (env : Env) (u : Bool) (lx : Expr) (ch : List Stmt) (g gx : St) (w : Val)
    (hta : ∀ x te, lx ≠ .typeAssert x te) (hix : ∀ x i, lx ≠ .index x [i])
    (hg : (evalExpr cx (M + 70) env.push lx).run.run g = (.ok w, gx)) (hres : w.results = [w])
    {κ : String → Option Kind} (hκS : κ subjName = none) {c : Spec.Core} (hi : Inv3 cx P sg κ c gx env.push) :
    ∃ env1 g1, g1.steps = gx.steps ∧ GFrame gx g1 ∧
      (execStmts cx (M + 74) env.push (bindSubj u lx :: ch)).run.run g = (execStmts cx (M + 74) env1 ch).run.run g1 ∧
      Inv3 cx P sg κ c g1 env1 ∧ (∀ y, binderOK y = true → (env1.scopes.headD []).lookup y = none) ∧
      (u = true → SubjAt env1 g1 (defaultVal w)) := by
  have hsn : subjName ≠ "_" := by decide
  cases u
  · refine ⟨env.push, gx, rfl, gframe_refl gx, ?_, hi, fun y _ => by simp [Env.push], fun h => by cases h⟩
    simp only [bindSubj, Bool.false_eq_true, ite_false]
    exact execStmts_blankE cx M env.push lx ch g gx w hta hix hg hres
  · refine ⟨env.push.bind subjName gx.cells.size, declG w gx, by simp [declG], gframe_push _ _ _, ?_,
      inv3_tmpN hi subjName (by decide) hκS w, ?_,
      fun _ => ⟨gx.cells.size, by simp [Env.lookup_bind _ _ _ _ hsn], by simp [declG]⟩⟩
    · simp only [bindSubj, ite_true]
      exact execStmts_define cx M env.push subjName lx ch g gx w hsn (by simp [Env.push]) hta hix hg hres
    · intro y hy
      have hne : y ≠ subjName := by intro h; subst h; revert hy; decide
      have hb : (y == subjName) = false := by simpa using hne
      simp only [Env.bind, Env.push, show (subjName == "_") = false from rfl, Bool.false_eq_true, ite_false,
        List.headD_cons, List.lookup, hb]

end Subj

section Main
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs)

theorem litsTSim_of (d : Nat) (ihE : ExprSim ds cx P K sg d)
    (ihT : TailSim ds cx P K sg d) : LitsTSim ds cx P K sg d := by
  intro r κ x arms kb lx ch k hlx hkb hκS hKm hch s g env hi hsg N hN
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; trivial
  | succ kk =>
  rw [eval_mtch_run ds d kk x arms s hs]
  have hS1 := sg.S_pos
  simp only [matchK] at hKm
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 77 := ⟨N - 77, by rw [Nat.mul_succ] at hN; omega⟩
  have hta := rhsSimple_ta (lowerC_simple _ _ _ hlx)
  have hix := rhsSimple_ix (lowerC_simple _ _ _ hlx)
  have hE := ihE κ x kb lx hlx { s with steps := kk } g env.push (inv3_push cx P sg hi)
    (by show sg.S * kk ≤ g.steps; rw [hs, Nat.mul_succ] at hsg; omega) (M + 70) (by rw [Nat.mul_succ] at hN; omega)
  -- the outer block passes a stop on
  have hpass : ∀ e g'', (execStmts cx (M + 74) env.push (bindSubj (litUses arms) lx :: ch)).run.run g = (.error e, g'') →
      (execStmts cx (M + 77) env [.block (bindSubj (litUses arms) lx :: ch)]).run.run g = (.error e, g'') := by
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
      exact ⟨pv, g', hpass _ _ (bindSubj_err cx M env.push _ lx ch g g' _ hta hix hg), hp, ho, hgf⟩
    | ret => exact hE.elim
    | _ => trivial
  · rw [hr] at hE
    obtain ⟨w, gx, hg, hkv, -, hsf, hgf, hsp⟩ := hE
    simp only
    have hres : w.results = [w] := by cases ((kv_base hkb).mp hkv).1 <;> rfl
    obtain ⟨hkv', hnu', -, -⟩ := kv_default hkv
    obtain ⟨hl0, -, -⟩ := sframe_parts hsf
    simp only [SpentN] at hsp
    have hcov := lcov_of_lowerLits hch hkb (((kv_base hkb).mp hkv).2)
    have hst : g.steps + sg.S * t.steps + 1 ≤ gx.steps + sg.S * s.steps := by
      rw [hs, Nat.mul_succ]; omega
    have hN' : K * d + 4 * arms.length + 80 ≤ M + 74 := by rw [Nat.mul_succ] at hN; omega
    obtain ⟨env1, g1, hg1, hgf1, hrun, hi1, hfresh, hsub⟩ := bindSubj_ok cx P sg M env (litUses arms) lx ch g gx w hta hix hg
      hres hκS (inv3_frame (inv3_push cx P sg hi) hsf hgf)
    have hA := lits_sim ds cx P K sg d ihE ihT r κ kb _ hkb s g hsg v (defaultVal w) hkv' hnu' arms k ch hch hcov
      t g1 env1 hi1 hfresh hsub hl0 hsf (gframe_trans hgf hgf1)
      (by show g.steps + sg.S * t.steps ≤ g1.steps + sg.S * s.steps; omega) (M + 74) hN'
    exact resT_err (fun e g'' h => hpass e g'' (by rw [hrun, h])) hA

/-- **A tail `match`**, from its parts one level down. -/
theorem matchTSim_of (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d)
    (ihT : TailSim ds cx P K sg d) : MatchTSim ds cx P K sg d :=
  matchTSim_of' ds cx P K sg d hF ihE ihT (litsTSim_of ds cx P K sg d ihE ihT)

end Main

end Gala.M5
