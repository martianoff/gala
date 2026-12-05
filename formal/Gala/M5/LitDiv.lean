/-
  # M5, step 4c2b: a tail `match` on a base subject, the bound and the fuel claim

  `LitsTSF`: GoCore's run of `lowerLits`'s chain takes at least as many steps as galaspec's
  (`Stut`), and runs out of fuel where galaspec does, as `MatchDiv.lean` shows them for a
  sealed subject. A literal's test spends no step on either side; a guard spends on both,
  `ExprSF`'s.
-/
import Gala.M5.MatchDiv
import Gala.M5.LitGo

namespace Gala.M5
open Gala.GoCore.Full

section Snd
variable (cx : Ctx)

/-- An arm's `if`, its test `true`: its state is the body's, and it runs out of fuel with it. -/
theorem condIf_hit_snd (M : Nat) (env : Env) (c : Expr) (body : List Stmt) (els : Option Stmt) (g g2 : St) (t : Ty)
    (hc : (evalExpr cx (M + 72) env.push c).run.run g = (.ok (.bool t true), g2)) :
    ((execStmts cx (M + 74) env [.if_ none c body els]).run.run g).2 =
        ((execStmts cx (M + 71) env.push.push body).run.run g2).2 ∧
      (((execStmts cx (M + 71) env.push.push body).run.run g2).1 = .error .fuel →
        ((execStmts cx (M + 74) env [.if_ none c body els]).run.run g).1 = .error .fuel) := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 71) + 2 from rfl,
    execStmt_if_true cx (M + 71) env c body els g g2 t hc, show M + 71 + 1 = (M + 71) + 1 from rfl, execBlock_run]
  rcases (execStmts cx (M + 71) env.push.push body).run.run g2 with ⟨_ | _, g'⟩
  · simp [withEnv]
  · simp [withEnv, execStmts_nil]

/-- An arm's `if`, its test `false`: its state is the `else`'s, and it runs out of fuel with it. -/
theorem condIf_miss_snd (M : Nat) (env : Env) (c : Expr) (body : List Stmt) (E : Stmt) (g g2 : St) (t : Ty)
    (hc : (evalExpr cx (M + 72) env.push c).run.run g = (.ok (.bool t false), g2)) :
    ((execStmts cx (M + 74) env [.if_ none c body (some E)]).run.run g).2 =
        ((execStmt cx (M + 72) env.push E).run.run g2).2 ∧
      (((execStmt cx (M + 72) env.push E).run.run g2).1 = .error .fuel →
        ((execStmts cx (M + 74) env [.if_ none c body (some E)]).run.run g).1 = .error .fuel) := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 71) + 2 from rfl,
    execStmt_if_false cx (M + 71) env c body _ g g2 t hc]
  simp only []
  rw [show M + 71 + 1 = M + 72 from rfl]
  rcases (execStmt cx (M + 72) env.push E).run.run g2 with ⟨_ | _, g'⟩
  · simp [withEnv]
  · simp [withEnv, execStmts_nil]

/-- The `else` hung as a block: its state is its statements'. -/
theorem elseOf_blk_snd (M : Nat) (env : Env) (X : List Stmt) (hX : ∀ i c b e, X ≠ [.if_ i c b e]) (g : St) :
    ((execStmt cx (M + 72) env.push (elseOf X)).run.run g).2 = ((execStmts cx (M + 70) env.push.push X).run.run g).2 ∧
      (((execStmts cx (M + 70) env.push.push X).run.run g).1 = .error .fuel →
        ((execStmt cx (M + 72) env.push (elseOf X)).run.run g).1 = .error .fuel) := by
  have hE : elseOf X = .block X := by
    unfold elseOf; split
    · rename_i i c b e'; exact absurd rfl (hX i c b e')
    · rfl
  rw [hE, show M + 72 = (M + 71) + 1 from rfl, execStmt_block, show M + 71 = (M + 70) + 1 from rfl, execBlock_run]
  rcases (execStmts cx (M + 70) env.push.push X).run.run g with ⟨_ | _, g'⟩
  · simp [withEnv]
  · simp [withEnv]

/-- The `else` hung as the next clause: its state is that clause's. -/
theorem elseOf_if_snd (M : Nat) (env : Env) (i : Option Stmt) (c : Expr) (b : List Stmt) (e' : Option Stmt) (g : St) :
    ((execStmt cx (M + 72) env.push (elseOf [.if_ i c b e'])).run.run g).2 =
        ((execStmts cx (M + 73) env.push [.if_ i c b e']).run.run g).2 ∧
      (((execStmts cx (M + 73) env.push [.if_ i c b e']).run.run g).1 = .error .fuel →
        ((execStmt cx (M + 72) env.push (elseOf [.if_ i c b e'])).run.run g).1 = .error .fuel) := by
  rw [show M + 73 = (M + 72) + 1 from rfl, execStmts_cons, show elseOf [.if_ i c b e'] = .if_ i c b e' from rfl]
  rcases (execStmt cx (M + 72) env.push (.if_ i c b e')).run.run g with ⟨_ | _, g'⟩
  · simp
  · simp [execStmts_nil]

end Snd

theorem sf_congr {sg : Sigs} {Q z d : Nat} {s : Spec.St} {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop α × St} {r' : Except Stop α' × St} (he : r'.2 = r.2) (hf : r.1 = .error .fuel → r'.1 = .error .fuel)
    (h : SF sg Q z d s g sr r) : SF sg Q z d s g sr r' :=
  ⟨fun hs => stut_congr Q he (h.1 hs), fun hd hq hfu => hf (h.2 hd hq hfu)⟩

theorem sf_later {sg : Sigs} {Q z z' d : Nat} {s s2 : Spec.St} {g g2 : St} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop α × St} (h : SF sg Q z d s2 g2 sr r) (hs : s2.steps = s.steps) (hg : g2.steps = g.steps)
    (hz : z ≤ z') : SF sg Q z' d s g sr r :=
  ⟨fun hsg => stut_later (h.1 (by rw [hs, hg]; exact hsg)) hs (by rw [hg]; exact Nat.le_refl _) hz,
    fun hd hq hfu => h.2 (by rw [hs]; exact hd) (by rw [hs, hg]; omega) hfu⟩

theorem sf_popArm {sg : Sigs} {Q z d depth : Nat} {s : Spec.St} {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop α × St} (h : SF sg Q z d s g sr r) : SF sg Q z d s g (popArm depth sr) r :=
  ⟨fun hsg => stut_popArm (h.1 hsg), fun hd hq hfu => h.2 hd hq (popArm_fuel hfu)⟩

section Arms
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

/-- **A guarded clause whose first operand holds**, the bound and the fuel claim. -/
theorem guardC_sf (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihEF : ExprSF ds cx P K sg Q d)
    (ihTF : TailSF ds cx P K sg Q d) (r : Option Kind) (κ : String → Option Kind)
    (sv : Spec.Val) (p : Spec.Pat) (ge b : Spec.Expr) (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr))
    (k : Kind) (tl : List Stmt) (c1 lg : Expr) (E : Stmt)
    (htl : tailOf K sg r κ b = some (k, tl)) (hlg : lowerC K sg κ ge = some (.bool, lg))
    (t : Spec.St) (g : St) (env : Env) (hi : Inv3 cx P sg κ t.toCore g env) (M : Nat) (hM : K * d + 10 ≤ M)
    (hm : (Spec.matchPat ds t.locals t.globals p sv).run.run t.toCore = (.ok (some []), t.toCore))
    (t1 : Ty) (hc1 : (evalExpr cx (M + 71) env.push c1).run.run g = (.ok (.bool t1 true), g))
    (hE : ∀ (t2 : Spec.St) (g2 : St), Inv3 cx P sg κ t2.toCore g2 env → GFrame g g2 →
      SF sg Q (eszArms rest) d t2 g2 ((Spec.evalCases ds d sv rest).run.run t2)
        ((execStmt cx (M + 72) env.push E).run.run g2)) :
    SF sg Q (esz ge + esz b + eszArms rest) d t g ((Spec.evalCases ds d sv ((p, some ge, b) :: rest)).run.run t)
      ((execStmts cx (M + 74) env [.if_ none (.binary "&&" c1 lg) tl (some E)]).run.run g) := by
  have ht0 : ({ t with locals := pushLocals t.locals [] } : Spec.St) = t := rfl
  have hip := inv3_push cx P sg hi
  refine ⟨fun hsg => ?_, fun hd hq hfu => ?_⟩
  · -- the bound
    have hE1 := ihE κ ge .bool lg hlg t g env.push hip hsg (M + 71) (by omega)
    have hEF := (ihEF κ ge .bool lg hlg t g env.push hip (M + 71) (by omega)).1 hsg
    rcases hge : (Spec.eval ds d ge).run.run t with ⟨_ | gv, t2⟩
    · rename_i e
      rw [evalCases_guard_err ds d _ p ge b rest t [] hm e t2 (by rw [ht0]; exact hge)]
      rw [hge] at hE1
      cases e <;> first | trivial | exact hE1.elim
    · rw [hge] at hE1 hEF
      obtain ⟨w2, g2, hg2, hkv2, -, hsf2, hgf2, hsp2⟩ := hE1
      rw [hg2] at hEF
      simp only [Stut] at hEF
      obtain ⟨hv2, hk2⟩ := kv_vrel rfl hkv2
      obtain ⟨bv, tb, rfl, rfl, -⟩ := vrel_bool hv2 hk2
      rw [evalCases_guard_bool ds d _ p ge b rest t [] hm bv t2 (by rw [ht0]; exact hge)]
      have hcond := evalExpr_andC_true cx (M + 71) env.push c1 lg g g2 t1 tb bv hc1 hg2
      obtain ⟨hl2, -, -⟩ := sframe_parts hsf2
      have hi2 : Inv3 cx P sg κ t2.toCore g2 env := inv3_frame hi hsf2 hgf2
      simp only [SpentN] at hsp2
      cases bv
      · simp only [Bool.false_eq_true, ite_false]
        have ht2 : ({ t2 with locals := Spec.exitScope t2.locals t.locals.length } : Spec.St) = t2 := by
          rw [hl2, exitScope_self, ← hl2]
        rw [ht2]
        have hR := (hE t2 g2 hi2 hgf2).1 (by omega)
        have hR' := stut_congr Q (r' := (execStmts cx (M + 74) env [.if_ none (.binary "&&" c1 lg) tl (some E)]).run.run g)
          (condIf_miss_snd cx M env _ tl E g g2 _ hcond).1 hR
        exact stut_later (stut_trans Q hEF hR') rfl (Nat.le_refl _) (by omega)
      · simp only [ite_true]
        have hT := (ihTF r κ b k tl htl t2 g2 env.push.push (inv3_push cx P sg (inv3_push cx P sg hi2)) (M + 71)
          (by omega)).1 (by omega)
        have hT' := stut_congr Q (r' := (execStmts cx (M + 74) env [.if_ none (.binary "&&" c1 lg) tl (some E)]).run.run g)
          (condIf_hit_snd cx M env _ tl _ g g2 _ hcond).1 hT
        exact stut_popArm (stut_later (stut_trans Q hEF hT') rfl (Nat.le_refl _) (by omega))
  · -- the fuel claim
    have herr : ∀ e g2, (evalExpr cx (M + 71) env.push lg).run.run g = (.error e, g2) →
        ((execStmts cx (M + 74) env [.if_ none (.binary "&&" c1 lg) tl (some E)]).run.run g).1 = .error e := by
      intro e g2 h
      rw [condIf_err cx M env _ tl _ g g2 e (evalExpr_andC_err cx (M + 71) env.push c1 lg g g2 t1 e hc1 h)]
    rcases hge : (Spec.eval ds d ge).run.run t with ⟨_ | gv, t2⟩
    · rename_i e
      rw [evalCases_guard_err ds d _ p ge b rest t [] hm e t2 (by rw [ht0]; exact hge)] at hfu
      simp only at hfu
      injection hfu with hfu
      subst hfu
      have hEF := (ihEF κ ge .bool lg hlg t g env.push hip (M + 71) (by omega)).2 hd (by omega) (by rw [hge])
      revert hEF
      rcases hg2 : (evalExpr cx (M + 71) env.push lg).run.run g with ⟨_ | _, g2⟩
      · rename_i e
        intro h; simp only at h; injection h with h; subst h
        exact herr _ _ hg2
      · intro h; cases h
    · rcases expr_down ds cx P K sg Q ihE ihEF hlg (s := t) hip (N := M + 71) (by omega) hge with
        hgf | ⟨w2, g2, hg2, hkv2, -, hsf2, hgf2, hbd, hmono⟩
      · revert hgf
        rcases hg2 : (evalExpr cx (M + 71) env.push lg).run.run g with ⟨_ | _, g2⟩
        · rename_i e
          intro h; simp only at h; injection h with h; subst h
          exact herr _ _ hg2
        · intro h; cases h
      obtain ⟨hv2, hk2⟩ := kv_vrel rfl hkv2
      obtain ⟨bv, tb, rfl, rfl, -⟩ := vrel_bool hv2 hk2
      rw [evalCases_guard_bool ds d _ p ge b rest t [] hm bv t2 (by rw [ht0]; exact hge)] at hfu
      have hcond := evalExpr_andC_true cx (M + 71) env.push c1 lg g g2 t1 tb bv hc1 hg2
      obtain ⟨hl2, -, -⟩ := sframe_parts hsf2
      have hi2 : Inv3 cx P sg κ t2.toCore g2 env := inv3_frame hi hsf2 hgf2
      have hq2 : Q * (g2.steps + 1) + (esz b + eszArms rest) ≤ t2.steps := by
        rw [Nat.mul_add] at hq ⊢; omega
      cases bv
      · simp only [Bool.false_eq_true, ite_false] at hfu
        have ht2 : ({ t2 with locals := Spec.exitScope t2.locals t.locals.length } : Spec.St) = t2 := by
          rw [hl2, exitScope_self, ← hl2]
        rw [ht2] at hfu
        exact (condIf_miss_snd cx M env _ tl E g g2 _ hcond).2
          ((hE t2 g2 hi2 hgf2).2 (by omega) (by omega) hfu)
      · simp only [ite_true] at hfu
        exact (condIf_hit_snd cx M env _ tl _ g g2 _ hcond).2
          ((ihTF r κ b k tl htl t2 g2 env.push.push (inv3_push cx P sg (inv3_push cx P sg hi2)) (M + 71)
            (by omega)).2 (by omega) (by omega) (popArm_fuel hfu))

/-- **The arms of a `match` on a base value**, the bound and the fuel claim. -/
theorem lits_sf (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihEF : ExprSF ds cx P K sg Q d)
    (ihTF : TailSF ds cx P K sg Q d) (r : Option Kind) (κ : String → Option Kind) (kb : Kind) (cov : Bool)
    (hkb : kb.base = true) (sv : Spec.Val) (w : Val) (hkv : KV kb sv w) (hnu : ¬ UInt w) :
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (k : Kind) (ch : List Stmt),
    lowerLits K sg r κ kb cov arms = some (k, ch) →
    ∀ (t : Spec.St) (g : St) (env : Env), Inv3 cx P sg κ t.toCore g env →
      (∀ y, binderOK y = true → (env.scopes.headD []).lookup y = none) →
      (litUses arms = true → SubjAt env g w) →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      SF sg Q (eszArms arms) d t g ((Spec.evalCases ds d sv arms).run.run t) ((execStmts cx N env ch).run.run g) := by
  have hvk := ((kv_base hkb).mp hkv).2
  intro arms
  induction arms with
  | nil => intro k ch hl; simp [lowerLits] at hl
  | cons a rest ih =>
  intro k ch hl t g env hi hfresh hsub N hN
  obtain ⟨p, gd, b⟩ := a
  simp only [List.length_cons] at hN
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 74 := ⟨N - 74, by omega⟩
  rw [eszArms_cons]
  obtain ⟨lp, tl, hlp, htl, ⟨c, hc, hch⟩ | ⟨hc, rfl, rfl, hcat, rfl⟩⟩ := lowerLits_cons hl
  · -- a clause: its `else`
    obtain ⟨E, rfl, hE⟩ : ∃ E, ch = [.if_ none c tl (some E)] ∧
        ∀ (t2 : Spec.St) (g2 : St), Inv3 cx P sg κ t2.toCore g2 env → GFrame g g2 →
          SF sg Q (eszArms rest) d t2 g2 ((Spec.evalCases ds d sv rest).run.run t2)
            ((execStmt cx (M + 72) env.push E).run.run g2) := by
      rcases hch with ⟨rfl, -, rfl⟩ | ⟨chR, hchR, rfl⟩
      · refine ⟨_, rfl, fun t2 g2 _ _ => ?_⟩
        rw [Spec.evalCases_nil]
        exact ⟨fun _ => trivial, fun _ _ h => by cases h⟩
      · refine ⟨_, rfl, fun t2 g2 hi2 hgg2 => ?_⟩
        have hsubR : litUses rest = true → SubjAt env g2 w :=
          fun hu => subjAt_frame (hsub (litUses_tail hu)) hgg2
        by_cases hX : ∃ i c' b' e', chR = [.if_ i c' b' e']
        · obtain ⟨i, c', b', e', rfl⟩ := hX
          have hR := ih k _ hchR t2 g2 env.push (inv3_push cx P sg hi2) (fun y _ => by simp [Env.push])
            (fun hu => subjAt_push (hsubR hu)) (M + 73) (by omega)
          have hs := elseOf_if_snd cx M env i c' b' e' g2
          exact sf_congr hs.1 hs.2 hR
        · have hX' : ∀ i c' b' e', chR ≠ [.if_ i c' b' e'] := fun i c' b' e' h => hX ⟨i, c', b', e', h⟩
          have hR := ih k _ hchR t2 g2 env.push.push (inv3_push cx P sg (inv3_push cx P sg hi2))
            (fun y _ => by simp [Env.push]) (fun hu => subjAt_push (subjAt_push (hsubR hu))) (M + 70) (by omega)
          have hs := elseOf_blk_snd cx M env chR hX' g2
          exact sf_congr hs.1 hs.2 hR
    have hpre := (inv3_push cx P sg hi).inv.pre
    rcases litCond_some hc with ⟨l, rfl, rfl, hok, rfl⟩ | ⟨l, ge, lg, rfl, rfl, hlg, hok, rfl⟩ |
      ⟨ge, lg, rfl, rfl, hlg, rfl⟩
    · -- `if _subj == lit { tail } else E`
      have hp := litPat_lit hlp; subst hp
      obtain ⟨scell, hs, hcl⟩ := hsub (litUses_head (by simp))
      obtain ⟨tt, htest⟩ := litTest_go cx (M + 68) env.push g hok hpre hkb hkv hnu
        (by rw [Env.lookup_push]; exact hs) hcl
      have hm := matchPat_lit (ds := ds) (L := t.locals) (G := t.globals) hvk hok t.toCore
      simp only [eszOpt, Nat.zero_add]
      by_cases hb : Spec.valEq sv (litVal l) = true
      · rw [hb] at htest hm
        rw [evalCases_hit ds d _ _ b rest t [] (by rw [hm]; rfl)]
        have hT := ihTF r κ b k tl htl t g env.push.push (inv3_push cx P sg (inv3_push cx P sg hi)) (M + 71)
          (by omega)
        have hs' := condIf_hit_snd cx M env _ tl (some E) g g _ htest
        exact sf_popArm (sf_later (sf_congr hs'.1 hs'.2 hT) rfl rfl (by omega))
      · simp only [Bool.not_eq_true] at hb
        rw [hb] at htest hm
        rw [evalCases_miss ds d _ _ b rest t (by rw [hm]; rfl)]
        have hs' := condIf_miss_snd cx M env _ tl E g g _ htest
        exact sf_later (sf_congr hs'.1 hs'.2 (hE t g hi (gframe_refl g))) rfl rfl (by omega)
    · -- `if _subj == lit && g { tail } else E`
      have hp := litPat_lit hlp; subst hp
      have hlg' : lowerC K sg κ ge = some (.bool, lg) := by simpa [lowerG] using hlg
      obtain ⟨scell, hs, hcl⟩ := hsub (litUses_head (by simp))
      obtain ⟨tt, htest⟩ := litTest_go cx (M + 67) env.push g hok hpre hkb hkv hnu
        (by rw [Env.lookup_push]; exact hs) hcl
      have hm := matchPat_lit (ds := ds) (L := t.locals) (G := t.globals) hvk hok t.toCore
      simp only [eszOpt]
      by_cases hb : Spec.valEq sv (litVal l) = true
      · rw [hb] at htest hm
        exact guardC_sf ds cx P K sg Q d ihE ihEF ihTF r κ sv _ ge b rest k tl _ lg E htl hlg' t g env hi M
          (by omega) hm tt htest hE
      · simp only [Bool.not_eq_true] at hb
        rw [hb] at htest hm
        rw [Spec.evalCases_nomatch ds d _ _ (some ge) b rest t (by rw [hm]; rfl)]
        have hs' := condIf_miss_snd cx M env _ tl E g g _ (evalExpr_andC_false cx (M + 71) env.push _ lg g tt htest)
        exact sf_later (sf_congr hs'.1 hs'.2 (hE t g hi (gframe_refl g))) rfl rfl (by omega)
    · -- `if true && g { tail } else E`
      have hp := litPat_wild hlp; subst hp
      have hlg' : lowerC K sg κ ge = some (.bool, lg) := by simpa [lowerG] using hlg
      have htrue : (evalExpr cx (M + 71) env.push trueE).run.run g = (.ok (.bool (.untyped .bool) true), g) :=
        evalExpr_predeclared cx (M + 69) env.push true g hpre
      simp only [eszOpt]
      exact guardC_sf ds cx P K sg Q d ihE ihEF ihTF r κ sv _ ge b rest k tl _ lg E htl hlg' t g env hi M
        (by omega) (matchPat_wild sv t.toCore) _ htrue hE
  · -- the last arm, a catch-all with no guard
    simp only [eszOpt, eszArms, Nat.zero_add, Nat.add_zero]
    cases lp with
    | lit l => simp [LitPat.isCatch] at hcat
    | wild =>
      have hp := litPat_wild hlp; subst hp
      rw [evalCases_hit ds d _ _ b [] t [] (matchPat_wild sv t.toCore)]
      simp only [LitPat.decls, List.nil_append]
      exact sf_popArm (ihTF r κ b k tl htl t g env hi (M + 74) (by omega))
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
      have hT := ihTF r _ b k tl htl (declSt .val x sv t) _ _ hi1 (M + 74) (by omega)
      show SF _ _ _ _ _ _ _ ((execStmts cx (M + 74) env ([defineS x (.ident subjName)] ++ tl)).run.run g)
      rw [List.singleton_append, hdef]
      exact sf_popArm (sf_later hT rfl (by simp [declG]) (Nat.le_refl _))

end Arms

section Main
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

theorem litsTSF_of (d : Nat) (ihE : ExprSim ds cx P K sg d)
    (ihEF : ExprSF ds cx P K sg Q d) (ihTF : TailSF ds cx P K sg Q d) : LitsTSF ds cx P K sg Q d := by
  intro r κ x arms kb lx ch k hlx hkb hκS hKm hch s g env hi N hN
  have hS1 := sg.S_pos
  simp only [matchK] at hKm
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 77 := ⟨N - 77, by rw [Nat.mul_succ] at hN; omega⟩
  have hN' : K * d + 4 * arms.length + 80 ≤ M + 74 := by rw [Nat.mul_succ] at hN; omega
  have hta := rhsSimple_ta (lowerC_simple _ _ _ hlx)
  have hix := rhsSimple_ix (lowerC_simple _ _ _ hlx)
  have hB := block_snd cx (M + 74) env (bindSubj (litUses arms) lx :: ch) g
  have hesz : esz (.mtch x arms) = esz x + eszArms arms + 1 := by simp [esz]
  rw [hesz]
  cases hs : s.steps with
  | zero =>
    rw [eval_fuel _ _ _ _ hs]
    exact ⟨fun _ => trivial, fun _ h _ => by omega⟩
  | succ kk =>
  rw [eval_mtch_run ds d kk x arms s hs]
  have hip := inv3_push cx P sg hi
  have hIF := ihEF κ x _ lx hlx { s with steps := kk } g env.push hip (M + 70) (by rw [Nat.mul_succ] at hN; omega)
  -- after the subject ends with a value: its binding, then the chain
  have hchain : ∀ (v : Spec.Val) (t : Spec.St) (w : Val) (gx : St),
      (evalExpr cx (M + 70) env.push lx).run.run g = (.ok w, gx) →
      KV kb v w → Inv3 cx P sg κ t.toCore gx env.push → ∃ gx' : St, gx'.steps = gx.steps ∧
        SF sg Q (eszArms arms) d t gx' ((Spec.evalCases ds d v arms).run.run t)
          ((execStmts cx (M + 74) env.push (bindSubj (litUses arms) lx :: ch)).run.run g) := by
    intro v t w gx hg hkv hi'
    have hres : w.results = [w] := by cases ((kv_base hkb).mp hkv).1 <;> rfl
    obtain ⟨hkv', hnu', -, -⟩ := kv_default hkv
    obtain ⟨env1, g1, hg1, -, hrun, hi1, hfresh, hsub⟩ := bindSubj_ok cx P sg M env (litUses arms) lx ch g gx w hta hix hg
      hres hκS hi'
    refine ⟨g1, hg1, ?_⟩
    rw [hrun]
    exact lits_sf ds cx P K sg Q d ihE ihEF ihTF r κ kb _ hkb v (defaultVal w) hkv' hnu' arms k ch hch t g1 env1 hi1
      hfresh hsub (M + 74) hN'
  have hsubFuel : ((evalExpr cx (M + 70) env.push lx).run.run g).1 = .error .fuel →
      ((execStmts cx (M + 74) env.push (bindSubj (litUses arms) lx :: ch)).run.run g).1 = .error .fuel := by
    intro hf
    revert hf
    rcases hg : (evalExpr cx (M + 70) env.push lx).run.run g with ⟨_ | _, g'⟩
    · intro hf; simp only at hf; injection hf with hf; subst hf
      rw [bindSubj_err cx M env.push _ lx ch g g' _ hta hix hg]
    · intro hf; cases hf
  refine ⟨fun hsg => ?_, fun hd hq hf => ?_⟩
  · -- the bound
    have hE := ihE κ x _ lx hlx { s with steps := kk } g env.push hip
      (by show sg.S * kk ≤ g.steps; rw [hs, Nat.mul_succ] at hsg; omega) (M + 70) (by rw [Nat.mul_succ] at hN; omega)
    have hSx := hIF.1 (by show sg.S * kk ≤ g.steps; rw [hs, Nat.mul_succ] at hsg; omega)
    rcases hr : (Spec.eval ds d x).run.run { s with steps := kk } with ⟨_ | v, t⟩
    · rename_i er
      rw [hr] at hE
      simp only
      cases er <;> first | trivial | exact hE.elim
    · rw [hr] at hE hSx
      obtain ⟨w, gx, hg, hkv, -, hsf, hgf, hsp⟩ := hE
      rw [hg] at hSx
      simp only [Stut] at hSx
      have hSx' : kk + Q * gx.steps ≤ t.steps + Q * g.steps + esz x := hSx
      obtain ⟨gx', hgx', hA⟩ := hchain v t w gx hg hkv (inv3_frame hip hsf hgf)
      have hA1 := hA.1 (by
        rw [hgx']; simp only [SpentN] at hsp; rw [hs, Nat.mul_succ] at hsg; omega)
      have hA' := stut_congr Q (r' := (execStmts cx (M + 77) env [.block (bindSubj (litUses arms) lx :: ch)]).run.run g)
        hB.1 hA1
      exact stut_seq hSx' hA' hgx' hs
  · -- the fuel claim
    rcases hr : (Spec.eval ds d x).run.run { s with steps := kk } with ⟨_ | v, t⟩
    · rename_i er
      rw [hr] at hf
      simp only at hf
      injection hf with hf
      subst hf
      have := hIF.2 (by show kk ≤ d; omega) (by show _ ≤ kk; omega) (by rw [hr])
      exact hB.2 (hsubFuel this)
    · rw [hr] at hf
      simp only at hf
      rcases expr_down ds cx P K sg Q ihE ihEF hlx (s := { s with steps := kk }) hip (N := M + 70)
          (by rw [Nat.mul_succ] at hN; omega) hr with
        hgf | ⟨w, gx, hg, hkv, -, hsf, hgf, hbd, hmono⟩
      · exact hB.2 (hsubFuel hgf)
      obtain ⟨gx', hgx', hA⟩ := hchain v t w gx hg hkv (inv3_frame hip hsf hgf)
      simp only at hbd hmono
      exact hB.2 (hA.2 (by omega) (by rw [hgx']; rw [Nat.mul_add] at hq ⊢; omega) hf)

/-- **A tail `match`**, the bound and the fuel claim, from its parts one level down. -/
theorem matchTSF_of (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d)
    (ihEF : ExprSF ds cx P K sg Q d) (ihTF : TailSF ds cx P K sg Q d) : MatchTSF ds cx P K sg Q d :=
  matchTSF_of' ds cx P K sg Q d hF ihE ihEF ihTF (litsTSF_of ds cx P K sg Q d ihE ihEF ihTF)

end Main

end Gala.M5
