/-
  # M5, step 4c1: divergence through a tail `match`

  `MatchTSF`: the lower bound on GoCore's steps (`Stut`) and the fuel claim for a tail
  `match`, beside `MatchGo.lean`'s forward simulation. galaspec's `matchPat` takes no step,
  and each arm's prefix only adds GoCore steps, so the bound is the `if`'s.
-/
import Gala.M5.DivLoop

namespace Gala.M5
open Gala.GoCore.Full

section DivHelpers
variable (cx : Ctx)

theorem execStmts_append (n : Nat) (env : Env) : ∀ (pre rest : List Stmt) (g : St),
    (execStmts cx (n + 1) env (pre ++ rest)).run.run g = match (execStmts cx (n + 1) env pre).run.run g with
      | (.ok env', g') => (execStmts cx (n + 1) env' rest).run.run g'
      | (.error e, g') => (.error e, g') := by
  intro pre
  induction pre generalizing env with
  | nil => intro rest g; rw [execStmts_nil]; rfl
  | cons s ss ih =>
    intro rest g
    rw [List.cons_append, execStmts_cons, execStmts_cons]
    rcases (execStmt cx n env s).run.run g with ⟨_ | env1, g1⟩
    · rfl
    · exact ih env1 rest g1

/-- `execStmts_append` at the fuel `M + 80`. -/
theorem execStmts_append80 (M : Nat) (env : Env) (pre rest : List Stmt) (g : St) :
    (execStmts cx (M + 6 + 74) env (pre ++ rest)).run.run g = match (execStmts cx (M + 6 + 74) env pre).run.run g with
      | (.ok env', g') => (execStmts cx (M + 6 + 74) env' rest).run.run g'
      | (.error e, g') => (.error e, g') :=
  execStmts_append cx (M + 6 + 73) env pre rest g

/-- An arm's `if`, its test `true`: its state is the then-branch's, and it runs out of fuel
    with it. -/
theorem armIf_hit_snd (M : Nat) (env : Env) (x : String) (cl : Nat) (body : List Stmt) (els : Option Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool true)) (hx : x ≠ "_") :
    ((execStmts cx (M + 74) env [.if_ none (.ident x) body els]).run.run g).2 =
        ((execStmts cx (M + 71) env.push.push body).run.run g).2 ∧
      (((execStmts cx (M + 71) env.push.push body).run.run g).1 = .error .fuel →
        ((execStmts cx (M + 74) env [.if_ none (.ident x) body els]).run.run g).1 = .error .fuel) := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 71) + 2 from rfl,
    execStmt_if_true cx (M + 71) env (.ident x) body els g g .bool
    (evalExpr_local cx (M + 71) env.push x cl _ g (by rw [Env.lookup_push]; exact hl) hc (fun _ h => by cases h) hx),
    show M + 71 + 1 = (M + 71) + 1 from rfl, execBlock_run]
  rcases (execStmts cx (M + 71) env.push.push body).run.run g with ⟨_ | _, g'⟩
  · simp [withEnv]
  · simp [withEnv, execStmts_nil]

/-- An arm's `if`, its test `false`: its state is the else block's, and it runs out of fuel
    with it. -/
theorem armIf_miss_snd (M : Nat) (env : Env) (x : String) (cl : Nat) (body X : List Stmt) (g : St)
    (hl : env.lookup x = some cl) (hc : g.cells[cl]? = some (.bool .bool false)) (hx : x ≠ "_") :
    ((execStmts cx (M + 74) env [.if_ none (.ident x) body (some (.block X))]).run.run g).2 =
        ((execStmts cx (M + 70) env.push.push X).run.run g).2 ∧
      (((execStmts cx (M + 70) env.push.push X).run.run g).1 = .error .fuel →
        ((execStmts cx (M + 74) env [.if_ none (.ident x) body (some (.block X))]).run.run g).1 = .error .fuel) := by
  rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 71) + 2 from rfl,
    execStmt_if_false cx (M + 71) env (.ident x) body _ g g .bool
    (evalExpr_local cx (M + 71) env.push x cl _ g (by rw [Env.lookup_push]; exact hl) hc (fun _ h => by cases h) hx)]
  simp only []
  rw [show M + 71 + 1 = (M + 71) + 1 from rfl, execStmt_block, show M + 71 = (M + 70) + 1 from rfl, execBlock_run]
  rcases (execStmts cx (M + 70) env.push.push X).run.run g with ⟨_ | _, g'⟩
  · simp [withEnv]
  · simp [withEnv, execStmts_nil]

end DivHelpers

theorem stut_popArm {Q z depth : Nat} {s : Spec.St} {g : St} {sr : Except Spec.Stop Spec.Val × Spec.St}
    {r : Except Stop α × St} (h : Stut Q z s g sr r) : Stut Q z s g (popArm depth sr) r := by
  rcases sr with ⟨e | v, s'⟩ <;> rcases r with ⟨x, g'⟩
  · cases e <;> exact h
  · exact h

theorem popArm_fuel {depth : Nat} {sr : Except Spec.Stop Spec.Val × Spec.St} (h : (popArm depth sr).1 = .error .fuel) :
    sr.1 = .error .fuel := by
  rcases sr with ⟨e | v, s'⟩
  · exact h
  · cases h

theorem eszArms_cons (p : Spec.Pat) (gd : Option Spec.Expr) (b : Spec.Expr) (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) :
    eszArms ((p, gd, b) :: rest) = eszOpt gd + esz b + eszArms rest := by simp [eszArms]

/-- A bound from a later state with as many galaspec steps and no more GoCore steps. -/
theorem stut_later {Q z z' : Nat} {s s2 : Spec.St} {g g2 : St} {sr : Except Spec.Stop β × Spec.St}
    {r : Except Stop α × St} (h : Stut Q z s2 g2 sr r) (hs : s2.steps = s.steps) (hg : Q * g2.steps ≤ Q * g.steps)
    (hz : z ≤ z') : Stut Q z' s g sr r := by
  rcases sr with ⟨e | v, s'⟩ <;> rcases r with ⟨x, g'⟩
  · cases e <;> first | trivial | (simp only [Stut] at h ⊢; omega)
  · simp only [Stut] at h ⊢; omega

section ArmsSF
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

/-- **A `match`'s arms, the lower bound**: from a state with at least galaspec's steps and each
    arm's prefix's, galaspec spends at most `Q` times GoCore's steps plus the arms' size. -/
theorem arms_stut (d : Nat) (hF : FunRel K sg ds cx P) (ihTF : TailSF ds cx P K sg Q d)
    (r : Option Kind) (κ : String → Option Kind) (T : String) (cs : Cases) (hse : sg.se T = some cs)
    (sv : Spec.Val) (w : Val) (hkv : KV (.sealed_ T cs) sv w) :
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (i : Nat) (k : Kind) (ch : List Stmt),
    lowerArms K sg r κ T cs i arms = some (k, ch) →
    ∀ (t : Spec.St) (g : St) (env : Env) (scell : Nat), Inv3 cx P sg κ t.toCore g env →
      env.scopes.headD [] = [] → env.lookup subjName = some scell → g.cells[scell]? = some w →
      sg.S * t.steps + 12 * arms.length ≤ g.steps →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      Stut Q (eszArms arms) t g ((Spec.evalCases ds d sv arms).run.run t) ((execStmts cx N env ch).run.run g) := by
  intro arms
  induction arms with
  | nil => intro i k ch hl; simp [lowerArms] at hl
  | cons a rest ih =>
  intro i k ch hl t g env scell hi hfresh hsub hc hbud N hN
  obtain ⟨p, gd, b⟩ := a
  obtain ⟨rfl, ap, tl, hap, hn, htl, hcase⟩ := lowerArms_cons hl
  obtain ⟨hPm, -, hST, -⟩ := hF.sealeds T cs hse
  obtain ⟨vs, hvsT, hcs⟩ := sealedTable_vs hST
  obtain ⟨T', C', fs, rfl⟩ : ∃ T' C' fs, sv = .sealed T' C' fs := by
    cases sv <;> cases w <;> simp_all [KV]
  have hkv' := hkv
  obtain ⟨ws, rfl⟩ : ∃ ws, w = .struct_ (.named "main" T []) ws := by
    cases w <;> simp_all [KV]
  obtain ⟨hTT, -, tag', fl', hlk', hbv', -⟩ := hkv'
  subst T'
  have hm := matchPat_arm hvsT hcs hap hlk' hbv' t.locals t.globals t.toCore
  have hp : env.pkg = "main" := hi.pkg.trans hPm
  simp only [List.length_cons] at hbud hN
  rw [eszArms_cons]
  simp only [eszOpt]
  rcases hcase with ⟨C, fl, bs, rfl, hrest⟩ | ⟨hcatch, rfl, rfl⟩
  · obtain ⟨⟨tag, hlC⟩, hbl, hbok⟩ := armPat_ext hap
    obtain ⟨pstd, pm, fi, hstd, hSOK, hnd, hu⟩ := hF.unapply T cs C tag fl hse hlC
    simp only [ArmPat.namesOK, Bool.and_eq_true, List.all_eq_true, beq_iff_eq, Bool.not_eq_true',
      decide_eq_true_eq] at hn
    obtain ⟨⟨⟨⟨⟨hκT, hκC⟩, hCtmp⟩, hκS⟩, hbn⟩, hCb⟩ := hn
    have hlCenv : env.lookup C = none := (hi.closed C hκC).2 hCtmp
    have hcl := armCost_le hu.shape hbl (caseMatch C (.sealed T C' fs)).isSome
    obtain ⟨M, rfl⟩ : ∃ M, N = M + 6 + 74 := ⟨N - 80, by omega⟩
    have htn : tmpName (if fl.isEmpty then i else i + 1) ≠ "_" := tmpName_ne_us' _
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
    rw [hpre, show armTest i fl = Expr.ident (tmpName (if fl.isEmpty then i else i + 1)) from rfl]
    by_cases hCC : C' = C
    · subst hCC
      have hcm : caseMatch C' (.sealed T C' fs) = some fs := by simp [caseMatch]
      rw [hcm] at htc
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some (bindsOf bs fs)), t.toCore) := by rw [hm]; simp [armMatch]
      rw [evalCases_hit ds d _ p b rest t (bindsOf bs fs) hm']
      rw [hlC] at hlk'
      simp only [Option.some.injEq, Prod.mk.injEq] at hlk'
      obtain ⟨-, rfl⟩ := hlk'
      obtain ⟨envb, gb, hdec, hfgb, hsgb, hib, -, -⟩ := decls_go (M + 3) bs fl fs κ t g' env'.push.push tl hbv' hbl hbn hbok
        (inv3_push cx P sg (inv3_push cx P sg hi')) (fun x _ => by simp [Env.push])
        (fun x m hm => by
          obtain ⟨cl, h1, h2⟩ := hbinds fs hcm x m hm
          exact ⟨cl, by rw [Env.lookup_push, Env.lookup_push]; exact h1, h2⟩)
      let tb : Spec.St := { t with locals := pushLocals t.locals (bindsOf bs fs) }
      have hT := (ihTF r _ b k tl htl tb gb envb hib (M + 6 + 71) (by omega)).1
        (by show sg.S * t.steps ≤ gb.steps; rw [hsgb, hsg']; omega)
      have hsnd := (armIf_hit_snd cx (M + 6) env' _ tcl ((ArmPat.ext C' fl bs).decls ++ tl) (some (.block X)) g' htl' htc htn).1
      have hT' := stut_congr Q (r' := (execStmts cx (M + 6 + 74) env'
          [.if_ none (.ident (tmpName (if fl.isEmpty then i else i + 1))) ((ArmPat.ext C' fl bs).decls ++ tl)
            (some (.block X))]).run.run g')
        (by rw [hsnd]; show ((execStmts cx (M + 3 + 74) env'.push.push (declsOf bs ++ tl)).run.run g').2 = _; rw [hdec]) hT
      have hQ : Q * gb.steps ≤ Q * g.steps := Nat.mul_le_mul_left Q (by rw [hsgb, hsg']; omega)
      exact stut_popArm (stut_later hT' rfl hQ (by omega))
    · have hcm : caseMatch C (.sealed T C' fs) = none := by simp [caseMatch, hCC]
      rw [hcm] at htc
      have hmiss : armMatch (.ext C fl bs) (.sealed T C' fs) = none := by simp [armMatch, hCC]
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore = (.ok none, t.toCore) := by
        rw [hm, hmiss]
      rw [evalCases_miss ds d _ p b rest t hm']
      rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
      · rw [evalCases_nil]; trivial
      · have hsubR : env'.push.push.lookup subjName = some scell := by
          rw [Env.lookup_push, Env.lookup_push, hsame _ (subj_not_armTmps i fl bs)]; exact hsub
        have hR := ih (armNext i fl) k X hchR t g' env'.push.push scell
          (inv3_push cx P sg (inv3_push cx P sg hi')) (by simp [Env.push]) hsubR (pre_get hfg'.1 hc)
          (by rw [hsg']; omega) (M + 6 + 70) (by omega)
        have hsnd := (armIf_miss_snd cx (M + 6) env' _ tcl ((ArmPat.ext C fl bs).decls ++ tl) X g' htl' htc htn).1
        have hR' := stut_congr Q (r' := (execStmts cx (M + 6 + 74) env'
          [.if_ none (.ident (tmpName (if fl.isEmpty then i else i + 1))) ((ArmPat.ext C fl bs).decls ++ tl)
            (some (.block X))]).run.run g') hsnd hR
        have hQ : Q * g'.steps ≤ Q * g.steps := Nat.mul_le_mul_left Q (by rw [hsg']; omega)
        exact stut_later hR' rfl hQ (by omega)
  · cases ap with
    | ext => simp [ArmPat.isCatch] at hcatch
    | wild =>
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some []), t.toCore) := by rw [hm]; rfl
      rw [evalCases_hit ds d _ p b [] t [] hm']
      have hT := (ihTF r κ b k tl htl { t with locals := pushLocals t.locals [] } g env hi N (by omega)).1
        (by show sg.S * t.steps ≤ g.steps; omega)
      simp only [ArmPat.decls, List.nil_append]
      exact stut_popArm (stut_later hT rfl (Nat.le_refl _) (by simp [eszArms]))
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
      have hT := (ihTF r _ b k tl htl (declSt .val x (.sealed T C' fs) t) _ _ hi1 (M + 74) (by omega)).1
        (by simp [declSt, declG]; omega)
      show Stut _ _ _ _ _ ((execStmts cx (M + 74) env ([defineS x (.ident subjName)] ++ tl)).run.run g)
      rw [List.singleton_append, hdef]
      exact stut_popArm (stut_later hT rfl (by simp [declG]) (by simp [eszArms]))

end ArmsSF

/-- **An extractor's prefix with any budget**: GoCore runs out of fuel in it, or ends it as
    `armPre_go` says, no more steps left than it started with (`down`). -/
theorem armPre_run {cx : Ctx} {p pm : PkgCtx} (h : StdOptOK cx p) {fi : Nat} {T : String} {cs : Cases}
    (hT : SealedOK cx pm fi T cs) (hnd : ((sealedTys cs).map (·.1)).Nodup) {C : String} {tag : Nat}
    {fl : List (String × BKind)} (hu : UnapplyOK cx pm T C cs tag fl) {P : String} {sg : Sigs}
    {κ : String → Option Kind} (bs : List (Option String)) (hbl : bs.length = fl.length)
    (hbn : (bs.filterMap id).Nodup) (hbok : ∀ x ∈ bs.filterMap id, binderOK x = true)
    (i M : Nat) (env : Env) (c : Spec.Core) (g : St)
    (hi : Inv3 cx P sg κ c g env) (hp : env.pkg = "main") (hlC : env.lookup C = none)
    (hfresh : env.scopes.headD [] = []) (hκ : ∀ y ∈ armTmps i fl bs, κ y = none)
    (scell : Nat) (hsub : env.lookup subjName = some scell) (sv : Spec.Val) (w : Val)
    (hkv : KV (.sealed_ T cs) sv w) (hc : g.cells[scell]? = some w) :
    ((execStmts cx (M + 74) env (armPre i C fl bs)).run.run g).1 = .error .fuel ∨
    ∃ env' g', (execStmts cx (M + 74) env (armPre i C fl bs)).run.run g = (.ok env', g') ∧
      GFrame g g' ∧ g'.steps ≤ g.steps ∧ Inv3 cx P sg κ c g' env' ∧
      (∀ y, y ∉ armTmps i fl bs → env'.lookup y = env.lookup y) ∧
      (∃ cl, env'.lookup (tmpName (if fl.isEmpty then i else i + 1)) = some cl ∧
        g'.cells[cl]? = some (.bool .bool (caseMatch C sv).isSome)) ∧
      (∀ fs, caseMatch C sv = some fs → ∀ x m, bs[m]? = some (some x) → ∃ cl,
        env'.lookup (binderTmp x) = some cl ∧ g'.cells[cl]? = some (baseGo (fs.getD m .unit))) := by
  obtain ⟨k, hk⟩ : ∃ k, k = armCost fl bs (caseMatch C sv).isSome := ⟨_, rfl⟩
  obtain ⟨env', g1, hrun, hf1, hs1, hi1, -, -, hsame, htest, hbinds⟩ :=
    armPre_go h hT hnd hu bs hbl hbn hbok i M env c (shift k g) [] ((inv3_shift k).2 hi) hp hlC hfresh hκ scell hsub
      sv w hkv (by simpa using hc) g.steps (by simp [hk])
  rw [List.append_nil, show M + 74 = (M + 73) + 1 from rfl, execStmts_nil] at hrun
  rw [show M + 74 = (M + 73) + 1 from rfl]
  rcases down ((simAll cx k (M + 73 + 1) (M + 73 + 1) (Nat.le_refl _)).execStmts env (armPre i C fl bs)) g hrun with
    hfu | ⟨g0, hg0, rfl⟩
  · exact .inl hfu
  · refine .inr ⟨env', g0, hg0, (gframe_shift k).1 hf1, by simp at hs1; omega, (inv3_shift k).1 hi1, hsame, ?_, ?_⟩
    · obtain ⟨cl, h1, h2⟩ := htest; exact ⟨cl, h1, h2⟩
    · intro fs hfs x m hm
      obtain ⟨cl, h1, h2⟩ := hbinds fs hfs x m hm
      exact ⟨cl, h1, h2⟩

section ArmsFuel
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

/-- **A `match`'s arms, the fuel claim**: where galaspec's arms run out of fuel with `Q`
    times GoCore's steps plus the arms' size or more, GoCore's chain runs out too. -/
theorem arms_fuel (d : Nat) (hF : FunRel K sg ds cx P) (ihTF : TailSF ds cx P K sg Q d)
    (r : Option Kind) (κ : String → Option Kind) (T : String) (cs : Cases) (hse : sg.se T = some cs)
    (sv : Spec.Val) (w : Val) (hkv : KV (.sealed_ T cs) sv w) :
    ∀ (arms : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (i : Nat) (k : Kind) (ch : List Stmt),
    lowerArms K sg r κ T cs i arms = some (k, ch) →
    ∀ (t : Spec.St) (g : St) (env : Env) (scell : Nat), Inv3 cx P sg κ t.toCore g env →
      env.scopes.headD [] = [] → env.lookup subjName = some scell → g.cells[scell]? = some w →
      t.steps ≤ d → Q * (g.steps + 1) + eszArms arms ≤ t.steps →
      ∀ N, K * d + 4 * arms.length + 80 ≤ N →
      ((Spec.evalCases ds d sv arms).run.run t).1 = .error .fuel →
      ((execStmts cx N env ch).run.run g).1 = .error .fuel := by
  intro arms
  induction arms with
  | nil => intro i k ch hl; simp [lowerArms] at hl
  | cons a rest ih =>
  intro i k ch hl t g env scell hi hfresh hsub hc hd hq N hN hfu
  obtain ⟨p, gd, b⟩ := a
  obtain ⟨rfl, ap, tl, hap, hn, htl, hcase⟩ := lowerArms_cons hl
  obtain ⟨hPm, -, hST, -⟩ := hF.sealeds T cs hse
  obtain ⟨vs, hvsT, hcs⟩ := sealedTable_vs hST
  obtain ⟨T', C', fs, rfl⟩ : ∃ T' C' fs, sv = .sealed T' C' fs := by
    cases sv <;> cases w <;> simp_all [KV]
  have hkv' := hkv
  obtain ⟨ws, rfl⟩ : ∃ ws, w = .struct_ (.named "main" T []) ws := by
    cases w <;> simp_all [KV]
  obtain ⟨hTT, -, tag', fl', hlk', hbv', -⟩ := hkv'
  subst T'
  have hm := matchPat_arm hvsT hcs hap hlk' hbv' t.locals t.globals t.toCore
  have hp : env.pkg = "main" := hi.pkg.trans hPm
  simp only [List.length_cons] at hN
  rw [eszArms_cons] at hq
  simp only [eszOpt] at hq
  rcases hcase with ⟨C, fl, bs, rfl, hrest⟩ | ⟨hcatch, rfl, rfl⟩
  · obtain ⟨⟨tag, hlC⟩, hbl, hbok⟩ := armPat_ext hap
    obtain ⟨pstd, pm, fi, hstd, hSOK, hnd, hu⟩ := hF.unapply T cs C tag fl hse hlC
    simp only [ArmPat.namesOK, Bool.and_eq_true, List.all_eq_true, beq_iff_eq, Bool.not_eq_true',
      decide_eq_true_eq] at hn
    obtain ⟨⟨⟨⟨⟨hκT, hκC⟩, hCtmp⟩, hκS⟩, hbn⟩, hCb⟩ := hn
    have hlCenv : env.lookup C = none := (hi.closed C hκC).2 hCtmp
    obtain ⟨M, rfl⟩ : ∃ M, N = M + 6 + 74 := ⟨N - 80, by omega⟩
    have htn : tmpName (if fl.isEmpty then i else i + 1) ≠ "_" := tmpName_ne_us' _
    obtain ⟨X, rfl, hX⟩ : ∃ X, ch = armPre i C fl bs ++
        [.if_ none (armTest i fl) ((ArmPat.ext C fl bs).decls ++ tl) (some (.block X))] ∧
        ((rest = [] ∧ X = [panicS (panicMsg T cs)]) ∨
          ∃ chR, lowerArms K sg r κ T cs (armNext i fl) rest = some (k, chR) ∧ X = chR) := by
      rcases hrest with ⟨h1, h2⟩ | ⟨chR, h1, h2⟩
      · exact ⟨_, h2, .inl ⟨h1, rfl⟩⟩
      · exact ⟨_, h2, .inr ⟨chR, h1, rfl⟩⟩
    rw [execStmts_append80]
    rcases armPre_run hstd hSOK hnd hu bs hbl hbn hbok i (M + 6) env t.toCore g hi hp hlCenv hfresh hκT scell hsub _ _
      hkv hc with hfp | ⟨env', g', hpre, hfg', hsg', hi', hsame, ⟨tcl, htl', htc⟩, hbinds⟩
    · revert hfp
      rcases (execStmts cx (M + 6 + 74) env (armPre i C fl bs)).run.run g with ⟨_ | _, _⟩
      · intro h; simpa using h
      · intro h; cases h
    rw [hpre]
    simp only []
    rw [show armTest i fl = Expr.ident (tmpName (if fl.isEmpty then i else i + 1)) from rfl]
    have hQ1 : Q * (g'.steps + 1) ≤ Q * (g.steps + 1) := Nat.mul_le_mul_left Q (Nat.succ_le_succ hsg')
    by_cases hCC : C' = C
    · subst hCC
      have hcm : caseMatch C' (.sealed T C' fs) = some fs := by simp [caseMatch]
      rw [hcm] at htc
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some (bindsOf bs fs)), t.toCore) := by rw [hm]; simp [armMatch]
      rw [evalCases_hit ds d _ p b rest t (bindsOf bs fs) hm'] at hfu
      rw [hlC] at hlk'
      simp only [Option.some.injEq, Prod.mk.injEq] at hlk'
      obtain ⟨-, rfl⟩ := hlk'
      obtain ⟨envb, gb, hdec, hfgb, hsgb, hib, -, -⟩ := decls_go (M + 3) bs fl fs κ t g' env'.push.push tl hbv' hbl hbn hbok
        (inv3_push cx P sg (inv3_push cx P sg hi')) (fun x _ => by simp [Env.push])
        (fun x m hm => by
          obtain ⟨cl, h1, h2⟩ := hbinds fs hcm x m hm
          exact ⟨cl, by rw [Env.lookup_push, Env.lookup_push]; exact h1, h2⟩)
      have hT := (ihTF r _ b k tl htl { t with locals := pushLocals t.locals (bindsOf bs fs) } gb envb hib
        (M + 6 + 71) (by omega)).2 hd (by show _ ≤ t.steps; rw [hsgb]; omega) (popArm_fuel hfu)
      apply (armIf_hit_snd cx (M + 6) env' _ tcl ((ArmPat.ext C' fl bs).decls ++ tl) (some (.block X)) g' htl' htc htn).2
      show ((execStmts cx (M + 3 + 74) env'.push.push (declsOf bs ++ tl)).run.run g').1 = _
      rw [hdec]; exact hT
    · have hcm : caseMatch C (.sealed T C' fs) = none := by simp [caseMatch, hCC]
      rw [hcm] at htc
      have hmiss : armMatch (.ext C fl bs) (.sealed T C' fs) = none := by simp [armMatch, hCC]
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore = (.ok none, t.toCore) := by
        rw [hm, hmiss]
      rw [evalCases_miss ds d _ p b rest t hm'] at hfu
      rcases hX with ⟨rfl, -⟩ | ⟨chR, hchR, rfl⟩
      · rw [evalCases_nil] at hfu; cases hfu
      · have hsubR : env'.push.push.lookup subjName = some scell := by
          rw [Env.lookup_push, Env.lookup_push, hsame _ (subj_not_armTmps i fl bs)]; exact hsub
        have hR := ih (armNext i fl) k X hchR t g' env'.push.push scell
          (inv3_push cx P sg (inv3_push cx P sg hi')) (by simp [Env.push]) hsubR (pre_get hfg'.1 hc) hd
          (by omega) (M + 6 + 70) (by omega) hfu
        exact (armIf_miss_snd cx (M + 6) env' _ tcl ((ArmPat.ext C fl bs).decls ++ tl) X g' htl' htc htn).2 hR
  · cases ap with
    | ext => simp [ArmPat.isCatch] at hcatch
    | wild =>
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some []), t.toCore) := by rw [hm]; rfl
      rw [evalCases_hit ds d _ p b [] t [] hm'] at hfu
      simp only [ArmPat.decls, List.nil_append]
      exact (ihTF r κ b k tl htl { t with locals := pushLocals t.locals [] } g env hi N (by omega)).2 hd
        (by simp [eszArms] at hq ⊢; omega) (popArm_fuel hfu)
    | bind x =>
      obtain ⟨hx_, hxt, hxf, -⟩ := binderOK_ne (armPat_bind hap)
      have hm' : (Spec.matchPat ds t.locals t.globals p (.sealed T C' fs)).run.run t.toCore =
          (.ok (some [(x, .sealed T C' fs)]), t.toCore) := by rw [hm]; rfl
      rw [evalCases_hit ds d _ p b [] t _ hm'] at hfu
      obtain ⟨M, rfl⟩ : ∃ M, N = M + 74 := ⟨N - 74, by omega⟩
      have hdef := execStmts_define cx M env x (.ident subjName) tl g g _ hx_ (by rw [hfresh]; rfl)
        (fun _ _ h => by cases h) (fun _ _ h => by cases h)
        (evalExpr_local cx (M + 69) env subjName scell _ g hsub hc (fun _ h => by cases h) (by decide)) rfl
      have hi1 := inv3_decl cx P sg hi .val x hx_ hxt hxf _ _ (.sealed_ T cs) hkv
      show ((execStmts cx (M + 74) env ([defineS x (.ident subjName)] ++ tl)).run.run g).1 = _
      rw [List.singleton_append, hdef]
      exact (ihTF r _ b k tl htl (declSt .val x (.sealed T C' fs) t) _ _ hi1 (M + 74) (by omega)).2
        (by simpa [declSt] using hd) (by simp [declSt, declG, eszArms] at hq ⊢; omega) (popArm_fuel hfu)

end ArmsFuel

section BlockSnd
variable (cx : Ctx)

/-- `{ ss }` as a statement list's one statement: its state is the block's, and it runs out of
    fuel with it. -/
theorem block_snd (n : Nat) (env : Env) (ss : List Stmt) (g : St) :
    ((execStmts cx (n + 3) env [.block ss]).run.run g).2 = ((execStmts cx n env.push ss).run.run g).2 ∧
      (((execStmts cx n env.push ss).run.run g).1 = .error .fuel →
        ((execStmts cx (n + 3) env [.block ss]).run.run g).1 = .error .fuel) := by
  rw [show n + 3 = (n + 2) + 1 from rfl, execStmts_cons, show n + 2 = (n + 1) + 1 from rfl, execStmt_block,
    execBlock_run]
  rcases (execStmts cx n env.push ss).run.run g with ⟨_ | _, g'⟩
  · simp [withEnv]
  · simp [withEnv, execStmts_nil]

end BlockSnd

/-- A bound after a subject's: galaspec's tick, the subject's bound and the rest's. -/
theorem stut_seq {Q z1 z2 kk : Nat} {s t : Spec.St} {g gx gx' : St} {sr : Except Spec.Stop β × Spec.St}
    {r : Except Stop α × St} (h1 : kk + Q * gx.steps ≤ t.steps + Q * g.steps + z1) (h2 : Stut Q z2 t gx' sr r)
    (hgx : gx'.steps = gx.steps) (hs : s.steps = kk + 1) : Stut Q (z1 + z2 + 1) s g sr r := by
  rcases sr with ⟨e | v, s'⟩ <;> rcases r with ⟨x, g'⟩
  · cases e <;> first | trivial | (simp only [Stut] at h2 ⊢; rw [hgx] at h2; omega)
  · simp only [Stut] at h2 ⊢; rw [hgx] at h2; omega

section MatchSF
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

/-- **A tail `match`, the bound and the fuel claim**, from its parts one level down: GoCore's
    arms' prefixes only add GoCore steps, and galaspec's `matchPat` takes none. -/
theorem matchTSF_of' (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d)
    (ihEF : ExprSF ds cx P K sg Q d) (ihTF : TailSF ds cx P K sg Q d) : MatchTSF ds cx P K sg Q d := by
  intro r κ x arms T cs lx ch k hlx hse hok hcost hKm hch s g env hi N hN
  have hS1 := sg.S_pos
  simp only [matchCost, matchK] at hcost hKm
  obtain ⟨M, rfl⟩ : ∃ M, N = M + 77 := ⟨N - 77, by rw [Nat.mul_succ] at hN; omega⟩
  have hsn : subjName ≠ "_" := by decide
  have hta := rhsSimple_ta (lowerC_simple _ _ _ hlx)
  have hix := rhsSimple_ix (lowerC_simple _ _ _ hlx)
  have hκS : κ subjName = none := by
    cases arms with
    | nil => simp [armsOK] at hok
    | cons a rest =>
      obtain ⟨p, gd, b⟩ := a
      obtain ⟨-, ap, tl, hap, hn, htl, hcase⟩ := lowerArms_cons hch
      rcases hcase with ⟨C, fl, bs, rfl, -⟩ | ⟨hc, -, -⟩
      · simp only [ArmPat.namesOK, Bool.and_eq_true, beq_iff_eq] at hn
        exact hn.1.1.2
      · simp only [armsOK, Bool.and_eq_true] at hok
        rw [hap] at hok; cases ap <;> simp_all [ArmPat.isCatch]
  -- the outer block and the subject's declaration
  have hB := block_snd cx (M + 74) env [defineS subjName lx, .block ch] g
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
  -- after the subject ends with a value: its declaration, the arms' block
  have hafter : ∀ w gx, (evalExpr cx (M + 70) env.push lx).run.run g = (.ok w, gx) → w.results = [w] →
      ((execStmts cx (M + 74) env.push [defineS subjName lx, .block ch]).run.run g).2 =
        ((execStmts cx (M + 71) (env.push.bind subjName gx.cells.size).push ch).run.run (declG w gx)).2 ∧
      (((execStmts cx (M + 71) (env.push.bind subjName gx.cells.size).push ch).run.run (declG w gx)).1 = .error .fuel →
        ((execStmts cx (M + 74) env.push [defineS subjName lx, .block ch]).run.run g).1 = .error .fuel) := by
    intro w gx hg hres
    rw [execStmts_define cx M env.push subjName lx [.block ch] g gx w hsn (by simp [Env.push]) hta hix hg hres]
    exact block_snd cx (M + 71) _ ch (declG w gx)
  have hsubFuel : ((evalExpr cx (M + 70) env.push lx).run.run g).1 = .error .fuel →
      ((execStmts cx (M + 74) env.push [defineS subjName lx, .block ch]).run.run g).1 = .error .fuel := by
    intro hf
    revert hf
    rcases hg : (evalExpr cx (M + 70) env.push lx).run.run g with ⟨_ | _, g'⟩
    · rename_i e
      intro hf; simp only at hf; injection hf with hf; subst hf
      rw [show M + 74 = (M + 73) + 1 from rfl, execStmts_cons, show M + 73 = (M + 69) + 4 from rfl, defineS,
        execStmt_define_err cx (M + 69) env.push subjName lx g g' _ hta hix hg]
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
      have hres : w.results = [w] := by obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv; rfl
      have hi1 : Inv3 cx P sg κ t.toCore (declG w gx) (env.push.bind subjName gx.cells.size) :=
        inv3_tmpN (inv3_frame hip hsf hgf) subjName (by decide) hκS w
      have hcell : (declG w gx).cells[gx.cells.size]? = some w := by
        obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv
        simp [declG]; rfl
      have hA := arms_stut ds cx P K sg Q d hF ihTF r κ T cs hse v w hkv arms 0 k ch hch t (declG w gx)
        (env.push.bind subjName gx.cells.size).push gx.cells.size (inv3_push cx P sg hi1) (by simp [Env.push])
        (by rw [Env.lookup_push]; simp [Env.lookup_bind _ _ _ _ hsn]) hcell
        (by
          show sg.S * t.steps + 12 * arms.length ≤ gx.steps
          simp only [SpentN] at hsp
          rw [hs, Nat.mul_succ] at hsg; omega)
        (M + 71) (by rw [Nat.mul_succ] at hN; omega)
      have h2 := hafter w gx hg hres
      have hA' := stut_congr Q (r' := (execStmts cx (M + 77) env [.block [defineS subjName lx, .block ch]]).run.run g)
        (hB.1.trans h2.1) hA
      exact stut_seq hSx' hA' rfl hs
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
      rcases expr_down ds cx P K sg Q ihE ihEF hlx (s := { s with steps := kk }) hip (N := M + 70) (by rw [Nat.mul_succ] at hN; omega) hr with
        hgf | ⟨w, gx, hg, hkv, -, hsf, hgf, hbd, hmono⟩
      · exact hB.2 (hsubFuel hgf)
      have hres : w.results = [w] := by obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv; rfl
      have hi1 : Inv3 cx P sg κ t.toCore (declG w gx) (env.push.bind subjName gx.cells.size) :=
        inv3_tmpN (inv3_frame hip hsf hgf) subjName (by decide) hκS w
      have hcell : (declG w gx).cells[gx.cells.size]? = some w := by
        obtain ⟨c, vs, ws, -, -, rfl, rfl, -⟩ := kv_sealed hkv
        simp [declG]; rfl
      have h2 := hafter w gx hg hres
      simp only at hbd hmono
      exact hB.2 (h2.2 (arms_fuel ds cx P K sg Q d hF ihTF r κ T cs hse v w hkv arms 0 k ch hch t (declG w gx)
        (env.push.bind subjName gx.cells.size).push gx.cells.size (inv3_push cx P sg hi1) (by simp [Env.push])
        (by rw [Env.lookup_push]; simp [Env.lookup_bind _ _ _ _ hsn]) hcell (by omega)
        (by simp only [declG]; rw [Nat.mul_add] at hq ⊢; omega)
        (M + 71) (by rw [Nat.mul_succ] at hN; omega) hf))

end MatchSF

section Main
variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

/-- **A tail `match`**, the bound and the fuel claim, from its parts one level down. -/
theorem matchTSF_of (d : Nat) (hF : FunRel K sg ds cx P) (ihE : ExprSim ds cx P K sg d)
    (ihEF : ExprSF ds cx P K sg Q d) (ihTF : TailSF ds cx P K sg Q d) : MatchTSF ds cx P K sg Q d :=
  matchTSF_of' ds cx P K sg Q d hF ihE ihEF ihTF

end Main

end Gala.M5
