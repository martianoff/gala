/-
  # M5 step 5a2: `main`'s step bound and fuel claim

  `main_sf`: step 3d (c)'s lower bound and fuel claim (`SF`) for the statements of `main`
  as `lowerMain` lowers them, by induction on galaspec's depth beside 5a1's simulation
  (`mainSim_all`), as `DivStmt` does for step 3's statements. A declaration is step 3's
  (`decl_sf`); `Println(args)` costs galaspec one step and its arguments', and GoCore its
  arguments' only: GoCore's `fmt.Println` of base values takes no step (`println_correct`
  leaves the steps as they were). `main_fuel`: where galaspec runs out of fuel on `main`'s
  body with enough steps, GoCore runs out too; the divergence half of the whole-program
  theorem (`Program.lean`).
-/
import Gala.M5.DivMain
import Gala.M5.MainGo

namespace Gala.M5

open Gala.GoCore.Full

section MainSF

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat) (pr : Bool)

/-- A statement of `main` (`MStmtSim`'s). -/
def MStmtSF (d : Nat) : Prop :=
  ∀ κ st κ' l, lowerM K sg κ st = some (κ', l) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsM st = true → pr = true) → (pr = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → ∀ N, K * d ≤ N →
      SF sg Q (esz st) d s g ((Spec.eval ds d st).run.run s) ((execStmt cx N env l).run.run g)

/-- A list of `main`'s statements (`MListSim`'s). -/
def MListSF (d : Nat) : Prop :=
  ∀ κ ss κ' ls, lowerMs K sg κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsMs ss = true → pr = true) → (pr = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → ∀ N, K * d + 1 ≤ N →
      SF sg Q (eszs ss) d s g ((Spec.evalBlock ds d ss).run.run s) ((execStmts cx N env ls).run.run g)

/-- A block of `main` (`MBlockSim`'s). -/
def MBlockSF (d : Nat) : Prop :=
  ∀ κ ss κ' ls, lowerMs K sg κ ss = some (κ', ls) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsMs ss = true → pr = true) → (pr = true → importOf cx env "fmt" = some "fmt") →
    Spec.lookup s.globals "Println" = none → ∀ N, K * d + 2 ≤ N + K →
      SF sg Q (esz (.block ss)) d s g ((Spec.eval ds d (.block ss)).run.run s) ((execBlock cx N env ls).run.run g)

/-- An `if` of `main` (`MIfSim`'s). -/
def MIfSF (d : Nat) : Prop :=
  ∀ κ c a els κ' l, lowerM K sg κ (.ifStmt c a els) = some (κ', l) → ∀ (s : Spec.St) (g : St) (env : Env),
    Inv3 cx P sg κ s.toCore g env → (printsM (.ifStmt c a els) = true → pr = true) →
    (pr = true → importOf cx env "fmt" = some "fmt") → Spec.lookup s.globals "Println" = none → ∀ N, K * d ≤ N →
      SF sg Q (esz (.ifStmt c a els)) d s g ((Spec.eval ds d (.ifStmt c a els)).run.run s)
        ((execStmt cx N env l).run.run g)

/-- A statement of `main` galaspec ends normally, run by GoCore with any budget. -/
theorem mstmt_down {d : Nat} (hS : MStmtSim ds cx P K sg pr d) (hF : MStmtSF ds cx P K sg Q pr d)
    {κ κ' : String → Option Kind} {st : Spec.Expr} {l : Stmt} (hl : lowerM K sg κ st = some (κ', l))
    {s : Spec.St} {g : St} {env : Env} (hi : Inv3 cx P sg κ s.toCore g env) (hp : printsM st = true → pr = true)
    (hf : pr = true → importOf cx env "fmt" = some "fmt") (hG : Spec.lookup s.globals "Println" = none)
    {N : Nat} (hN : K * d ≤ N) {v : Spec.Val} {t : Spec.St} (hr : (Spec.eval ds d st).run.run s = (.ok v, t)) :
    ((execStmt cx N env l).run.run g).1 = .error .fuel ∨ ∃ env' g', (execStmt cx N env l).run.run g = (.ok env', g') ∧
      Inv3 cx P sg κ' t.toCore g' env' ∧ (pr = true → importOf cx env' "fmt" = some "fmt") ∧ t.globals = s.globals ∧
      s.steps + Q * g'.steps ≤ t.steps + Q * g.steps + esz st ∧ t.steps ≤ s.steps := by
  have hi' : Inv3 cx P sg κ s.toCore (shift (sg.S * s.steps) g) env := (inv3_shift _).2 hi
  have hsg : sg.S * s.steps ≤ (shift (sg.S * s.steps) g).steps := by simp
  have h1 := hS κ st κ' l hl s _ env hi' hp hf hG hsg N hN
  have h2 := (hF κ st κ' l hl s _ env hi' hp hf hG N hN).1 hsg
  rw [hr] at h1 h2
  obtain ⟨env', g1, hg1, hinv, hf', -, hgl, -, hgf, hsp⟩ := h1
  have hmono : t.steps ≤ s.steps :=
    Nat.le_of_mul_le_mul_left (by have := hgf.2.2.2.2.1; unfold Spent at hsp; omega) sg.S_pos
  rw [hg1] at h2
  rcases down ((simAll cx (sg.S * s.steps) N N (Nat.le_refl _)).execStmt env l) g hg1 with hfu | ⟨g0, hg0, rfl⟩
  · exact .inl hfu
  · refine .inr ⟨env', g0, hg0, (inv3_shift _).1 hinv, hf', hgl, ?_, hmono⟩
    simp only [Stut] at h2
    rw [Nat.mul_add, Nat.mul_add] at h2
    omega

theorem mstmtSF_zero : MStmtSF ds cx P K sg Q pr 0 := by
  intro κ st κ' l _ s g env _ _ _ _ N _
  rw [eval_zero]; exact ⟨fun _ => trivial, fun _ h _ => by have := esz_pos st; omega⟩

theorem mblockSF_zero : MBlockSF ds cx P K sg Q pr 0 := by
  intro κ ss κ' ls _ s g env _ _ _ _ N _
  rw [eval_zero]; exact ⟨fun _ => trivial, fun _ h _ => by have := esz_pos (.block ss); omega⟩

theorem mifSF_zero : MIfSF ds cx P K sg Q pr 0 := by
  intro κ c a els κ' l _ s g env _ _ _ _ N _
  rw [eval_zero]; exact ⟨fun _ => trivial, fun _ h _ => by have := esz_pos (.ifStmt c a els); omega⟩

/-- **A block of `main`**, from the statement lists one level down. -/
theorem mblockSF_succ (d : Nat) (ihL : MListSF ds cx P K sg Q pr d) : MBlockSF ds cx P K sg Q pr (d + 1) := by
  intro κ ss κ' ls hl s g env hi hp hf hG N hN
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
  simp only [esz]
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; exact ⟨fun _ => trivial, fun _ h _ => by omega⟩
  | succ k =>
  rw [eval_block_run, tick_succ s k hs]
  simp only
  rw [execBlock_run]
  have h := ihL κ ss κ' ls hl { s with steps := k } g env.push (inv3_push cx P sg hi) hp
    (fun h => (importOf_push cx env "fmt").trans (hf h)) hG n (by rw [Nat.mul_succ] at hN; omega)
  refine ⟨fun hsg => ?_, fun hd hq hfu => ?_⟩
  · have hS := h.1 (by show sg.S * k ≤ g.steps; spent_omega)
    rcases hr : (Spec.evalBlock ds d ss).run.run { s with steps := k } with ⟨r, t⟩
    rw [hr] at hS
    rcases hx : (execStmts cx n env.push ls).run.run g with ⟨rx, g'⟩
    rw [hx] at hS
    cases r with
    | ok v =>
      cases rx <;> (simp only [Stut] at hS ⊢; have : ({ s with steps := k } : Spec.St).steps = k := rfl; omega)
    | error e =>
      cases e <;> cases rx <;> first | trivial | (simp only [Stut] at hS ⊢; have : ({ s with steps := k } : Spec.St).steps = k := rfl; omega)
  · rcases hr : (Spec.evalBlock ds d ss).run.run { s with steps := k } with ⟨r, t⟩
    rw [hr] at hfu
    cases r with
    | ok => simp at hfu
    | error e =>
    simp only at hfu
    cases hfu
    have := h.2 (by show k ≤ d; omega) (by show _ ≤ k; omega) (by rw [hr])
    rcases hx : (execStmts cx n env.push ls).run.run g with ⟨rx, g'⟩
    rw [hx] at this
    simp only at this
    subst this
    rfl

/-- **An `if` of `main`**, its condition and branches one level down. -/
theorem mifSF_succ (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihEF : ExprSF ds cx P K sg Q d)
    (ihB : MBlockSF ds cx P K sg Q pr d) (ihI : MIfSF ds cx P K sg Q pr d) (hK : 3 ≤ K) :
    MIfSF ds cx P K sg Q pr (d + 1) := by
  intro κ c a els κ' l hl s g env hi hp hf hG N hN
  obtain ⟨rfl, as, lc, κ₁, la, le, rfl, hlc, hla, hle, rfl⟩ := lowerM_if K sg hl
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 2 := ⟨N - 2, by rw [Nat.mul_succ] at hN; omega⟩
  have hsz : esz (.ifStmt c (.block as) els) = esz c + esz (.block as) + eszOpt els + 1 := rfl
  rw [hsz]
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; exact ⟨fun _ => trivial, fun _ h _ => by omega⟩
  | succ k =>
  have hip := inv3_push cx P sg hi
  have hfp : pr = true → importOf cx env.push "fmt" = some "fmt" := fun h => (importOf_push cx env "fmt").trans (hf h)
  have hpa : printsMs as = true → pr = true := fun h => hp (by simp [printsM, h])
  have hpb : ∀ bs, els = some (.block bs) → printsMs bs = true → pr = true := fun bs he h => hp (by
    rw [he]; simp [printsM, printsElseM, h])
  have hpi : ∀ c₂ a₂ els₂, els = some (.ifStmt c₂ a₂ els₂) → printsM (.ifStmt c₂ a₂ els₂) = true → pr = true :=
    fun c₂ a₂ els₂ he h => hp (by rw [he, printsM_ifBlock, printsElseM_if, h, Bool.or_true])
  have hN' : K * d ≤ n + 1 := by rw [Nat.mul_succ] at hN; omega
  have hNb : K * d + 2 ≤ n + 1 + K := by rw [Nat.mul_succ] at hN; omega
  have hIC := ihEF κ' c .bool lc hlc { s with steps := k } g env.push hip (n + 1) hN'
  have hk : ({ s with steps := k } : Spec.St).steps = k := rfl
  refine ⟨fun hsg => ?_, fun hd hq hfu => ?_⟩
  · have hE := ihE κ' c .bool lc hlc { s with steps := k } g env.push hip (by show sg.S * k ≤ g.steps; spent_omega) (n + 1) hN'
    have hSC := hIC.1 (by show sg.S * k ≤ g.steps; spent_omega)
    rcases hr : (Spec.eval ds d c).run.run { s with steps := k } with ⟨r, t⟩
    rw [hr] at hE hSC
    cases r with
    | error er =>
      rw [eval_ifStmt_err ds d k c _ els s t er hs hr]
      cases er with
      | ret => exact hE.elim
      | _ => trivial
    | ok v =>
    obtain ⟨w, g', hg, hKV_hvw, -, hsf, hgf, hsp⟩ := hE
    obtain ⟨hvw, hkv⟩ := kv_vrel rfl hKV_hvw
    obtain ⟨b, ty, rfl, rfl, -⟩ := vrel_bool hvw hkv
    rw [hg] at hSC
    simp only [Stut] at hSC
    have hb1 : s.steps + Q * g'.steps ≤ t.steps + Q * g.steps + (esz c + 1) := by omega
    have hit : Inv3 cx P sg κ' t.toCore g' env.push := inv3_frame hip hsf hgf
    have hstg : sg.S * t.steps ≤ g'.steps := spent_le hsp.weak (by show sg.S * k ≤ g.steps; spent_omega)
    have hGt : Spec.lookup t.globals "Println" = none := by rw [(sframe_parts hsf).2.1]; exact hG
    cases els with
    | none =>
      simp only [lowerElseM, Option.some.injEq] at hle
      subst hle
      rw [eval_ifStmt_none ds d k c (.block as) b s t hs hr]
      cases b with
      | true =>
        rw [execStmt_if_true cx n env lc la none g g' ty hg]
        simp only [ite_true]
        have h := (ihB κ' as κ₁ la hla t g' env.push hit hpa hfp hGt (n + 1) hNb).1 hstg
        exact stut_mono Q (by simp [eszOpt]; omega) (stut_trans Q hb1 (stut_unit Q (stut_congr Q (withEnv_snd _ _) h)))
      | false =>
        rw [execStmt_if_false cx n env lc la none g g' ty hg]
        simp only [Bool.false_eq_true, ite_false, Stut]
        omega
    | some e =>
      rw [eval_ifStmt_some ds d k c (.block as) e b s t hs hr]
      cases b with
      | true =>
        rw [execStmt_if_true cx n env lc la _ g g' ty hg]
        simp only [ite_true]
        have h := (ihB κ' as κ₁ la hla t g' env.push hit hpa hfp hGt (n + 1) hNb).1 hstg
        exact stut_mono Q (by simp [eszOpt]; omega) (stut_trans Q hb1 (stut_congr Q (withEnv_snd _ _) h))
      | false =>
        rw [execStmt_if_false cx n env lc la _ g g' ty hg]
        simp only [Bool.false_eq_true, ite_false]
        match e, hle with
        | .block bs, hle =>
          simp only [lowerElseM, Option.map_eq_some_iff] at hle
          obtain ⟨⟨κ₂, lb⟩, hlb, rfl⟩ := hle
          simp only
          rw [execStmt_block, withEnv_withEnv]
          have h := (ihB κ' bs κ₂ lb hlb t g' env.push hit (hpb bs rfl) hfp hGt n
            (by rw [Nat.mul_succ] at hN; omega)).1 hstg
          exact stut_mono Q (by simp [eszOpt]; omega) (stut_trans Q hb1 (stut_congr Q (withEnv_snd _ _) h))
        | .ifStmt c₂ a₂ els₂, hle =>
          simp only [lowerElseM, Option.map_eq_some_iff] at hle
          obtain ⟨⟨κ₂, l₂⟩, hl₂, rfl⟩ := hle
          simp only
          have h := (ihI κ' c₂ a₂ els₂ κ₂ l₂ hl₂ t g' env.push hit (hpi c₂ a₂ els₂ rfl) hfp hGt (n + 1) hN').1 hstg
          exact stut_mono Q (by simp [eszOpt]; omega) (stut_trans Q hb1 (stut_congr Q (withEnv_snd _ _) h))
        | .lit _, hle | .name _, hle | .unary .., hle | .binary .., hle | .call .., hle
        | .select .., hle | .paren _, hle | .tuple _, hle | .ifExpr .., hle | .mtch .., hle
        | .ret _, hle | .assign .., hle | .incdec .., hle | .decl .., hle | .interp _, hle
        | .lambda .., hle | .named .., hle | .unsupported _, hle => simp [lowerElseM] at hle
  · rcases hr : (Spec.eval ds d c).run.run { s with steps := k } with ⟨r, t⟩
    cases r with
    | error er =>
      rw [eval_ifStmt_err ds d k c _ els s t er hs hr] at hfu
      simp only at hfu
      cases hfu
      have h := hIC.2 (by show k ≤ d; omega) (by show _ ≤ k; omega) (by rw [hr])
      rcases hg : (evalExpr cx (n + 1) env.push lc).run.run g with ⟨rg, g'⟩
      rw [hg] at h
      simp only at h
      subst h
      rw [execStmt_if_err cx n env lc la le g g' _ hg]
    | ok v =>
    rcases expr_down ds cx P K sg Q ihE ihEF (s := { s with steps := k }) hlc hip hN' hr with
      hgf | ⟨w, g', hg, hKV, -, hsf, hgf, hbd, hmono⟩
    · rcases hg : (evalExpr cx (n + 1) env.push lc).run.run g with ⟨rg, g'⟩
      rw [hg] at hgf
      simp only at hgf
      subst hgf
      rw [execStmt_if_err cx n env lc la le g g' _ hg]
    obtain ⟨hvw, hkv⟩ := kv_vrel rfl hKV
    obtain ⟨b, ty, rfl, rfl, -⟩ := vrel_bool hvw hkv
    have hit : Inv3 cx P sg κ' t.toCore g' env.push := inv3_frame hip hsf hgf
    have hGt : Spec.lookup t.globals "Println" = none := by rw [(sframe_parts hsf).2.1]; exact hG
    rw [hk] at hbd hmono
    rw [Nat.mul_succ] at hq
    cases els with
    | none =>
      simp only [lowerElseM, Option.some.injEq] at hle
      subst hle
      rw [eval_ifStmt_none ds d k c (.block as) b s t hs hr] at hfu
      cases b with
      | true =>
        rw [execStmt_if_true cx n env lc la none g g' ty hg]
        simp only [ite_true] at hfu ⊢
        exact withEnv_fuel env ((ihB κ' as κ₁ la hla t g' env.push hit hpa hfp hGt (n + 1) hNb).2 (by omega)
          (by rw [Nat.mul_succ]; omega) (fuel_unit hfu))
      | false => simp at hfu
    | some e =>
      rw [eval_ifStmt_some ds d k c (.block as) e b s t hs hr] at hfu
      cases b with
      | true =>
        rw [execStmt_if_true cx n env lc la _ g g' ty hg]
        simp only [ite_true] at hfu ⊢
        exact withEnv_fuel env ((ihB κ' as κ₁ la hla t g' env.push hit hpa hfp hGt (n + 1) hNb).2 (by omega)
          (by rw [Nat.mul_succ]; omega) hfu)
      | false =>
        rw [execStmt_if_false cx n env lc la _ g g' ty hg]
        simp only [Bool.false_eq_true, ite_false] at hfu ⊢
        match e, hle with
        | .block bs, hle =>
          simp only [lowerElseM, Option.map_eq_some_iff] at hle
          obtain ⟨⟨κ₂, lb⟩, hlb, rfl⟩ := hle
          simp only
          rw [execStmt_block, withEnv_withEnv]
          exact withEnv_fuel env ((ihB κ' bs κ₂ lb hlb t g' env.push hit (hpb bs rfl) hfp hGt n
            (by rw [Nat.mul_succ] at hN; omega)).2 (by omega) (by simp only [eszOpt] at hq; rw [Nat.mul_succ]; omega) hfu)
        | .ifStmt c₂ a₂ els₂, hle =>
          simp only [lowerElseM, Option.map_eq_some_iff] at hle
          obtain ⟨⟨κ₂, l₂⟩, hl₂, rfl⟩ := hle
          simp only
          exact withEnv_fuel env ((ihI κ' c₂ a₂ els₂ κ₂ l₂ hl₂ t g' env.push hit (hpi c₂ a₂ els₂ rfl) hfp hGt (n + 1)
            hN').2 (by omega) (by simp only [eszOpt] at hq; rw [Nat.mul_succ]; omega) hfu)
        | .lit _, hle | .name _, hle | .unary .., hle | .binary .., hle | .call .., hle
        | .select .., hle | .paren _, hle | .tuple _, hle | .ifExpr .., hle | .mtch .., hle
        | .ret _, hle | .assign .., hle | .incdec .., hle | .decl .., hle | .interp _, hle
        | .lambda .., hle | .named .., hle | .unsupported _, hle => simp [lowerElseM] at hle

/-- **A list of `main`'s statements**, from its statements. -/
theorem mlistSF_of (d : Nat) (ihS : MStmtSim ds cx P K sg pr d) (ihSF : MStmtSF ds cx P K sg Q pr d) :
    MListSF ds cx P K sg Q pr d := by
  intro κ ss
  induction ss generalizing κ with
  | nil =>
    intro κ' ls hl s g env hi _ _ _ N hN
    simp only [lowerMs, Option.some.injEq, Prod.mk.injEq] at hl
    obtain ⟨rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
    rw [evalBlock_nil, execStmts_nil]
    exact ⟨fun _ => by simp only [Stut, eszs]; omega, fun _ _ h => by simp at h⟩
  | cons st rest ihl =>
    intro κ' ls hl s g env hi hp hf hG N hN
    simp only [lowerMs, Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def,
      Option.some.injEq, Prod.mk.injEq] at hl
    obtain ⟨⟨κ₁, l⟩, hst, ⟨κ₂, ls'⟩, hrest, rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by omega⟩
    have hp1 : printsM st = true → pr = true := fun h => hp (by simp [printsMs, h])
    have hp2 : printsMs rest = true → pr = true := fun h => hp (by simp [printsMs, h])
    have hIS := ihSF κ st κ₁ l hst s g env hi hp1 hf hG n (by omega)
    rw [execStmts_cons]
    cases rest with
    | nil =>
      simp only [lowerMs, Option.some.injEq, Prod.mk.injEq] at hrest
      obtain ⟨rfl, rfl⟩ := hrest
      rw [evalBlock_one]
      have hsz : eszs [st] = esz st := by simp [eszs]
      rw [hsz]
      refine ⟨fun hsg => ?_, fun hd hq hfu => ?_⟩
      · refine stut_congr Q ?_ (hIS.1 hsg)
        rcases (execStmt cx n env l).run.run g with ⟨_ | _, _⟩
        · rfl
        · simp only; rw [execStmts_nil]
      · have h := hIS.2 hd hq hfu
        rcases hx : (execStmt cx n env l).run.run g with ⟨rx, g'⟩
        rw [hx] at h
        simp only at h
        subst h
        rfl
    | cons st' rest' =>
      rw [evalBlock_cons]
      simp only [eszs]
      refine ⟨fun hsg => ?_, fun hd hq hfu => ?_⟩
      · have hs := ihS κ st κ₁ l hst s g env hi hp1 hf hG hsg n (by omega)
        have hSS := hIS.1 hsg
        rcases hrs : (Spec.eval ds d st).run.run s with ⟨rs, t⟩
        rw [hrs] at hs hSS
        cases rs with
        | error e => cases e with
          | ret v => exact hs.elim
          | _ => trivial
        | ok v =>
        obtain ⟨env', g', hg, hinv, hf', -, hgl, -, -, hsp⟩ := hs
        rw [hg] at hSS ⊢
        simp only [Stut] at hSS
        have h := (ihl κ₁ κ₂ ls' hrest t g' env' hinv hp2 hf' (by rw [hgl]; exact hG) (n + 1) hN).1 (spent_le hsp hsg)
        exact stut_mono Q (by simp only [eszs]; omega) (stut_trans Q hSS h)
      · rcases hrs : (Spec.eval ds d st).run.run s with ⟨rs, t⟩
        rw [hrs] at hfu
        cases rs with
        | error e =>
          simp only at hfu
          cases hfu
          have h := hIS.2 hd (by omega) (by rw [hrs])
          rcases hx : (execStmt cx n env l).run.run g with ⟨rx, g'⟩
          rw [hx] at h
          simp only at h
          subst h
          rfl
        | ok v =>
        simp only at hfu
        rcases mstmt_down ds cx P K sg Q pr ihS ihSF hst hi hp1 hf hG (by omega : K * d ≤ n) hrs with
          hgf | ⟨env', g', hg, hinv, hf', hgl, hbd, hmono⟩
        · rcases hx : (execStmt cx n env l).run.run g with ⟨rx, g'⟩
          rw [hx] at hgf
          simp only at hgf
          subst hgf
          rfl
        rw [hg]
        simp only
        exact (ihl κ₁ κ₂ ls' hrest t g' env' hinv hp2 hf' (by rw [hgl]; exact hG) (n + 1) hN).2 (by omega)
          (by simp only [eszs] at hq ⊢; rw [Nat.mul_succ] at hq ⊢; omega) hfu

/-- **`Println(args)`**: galaspec's step and its arguments', GoCore's arguments' (GoCore's
    `fmt.Println` of base values takes no step, `println_correct`). -/
theorem printSF (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihEF : ExprSF ds cx P K sg Q d) (hK : 11 ≤ K)
    (hpd : PrintlnDs ds) (hpk : cx.pkgs.get? "fmt" = none) (κ κ' : String → Option Kind) (f : String)
    (args : List Spec.Expr) (l : Stmt) (hl : lowerM K sg κ (.call (.name f) args) = some (κ', l)) (s : Spec.St) (g : St)
    (env : Env) (hi : Inv3 cx P sg κ s.toCore g env) (hp : printsM (.call (.name f) args) = true → pr = true)
    (hf : pr = true → importOf cx env "fmt" = some "fmt") (hG : Spec.lookup s.globals "Println" = none) (N : Nat)
    (hN : K * (d + 1) ≤ N) :
    SF sg Q (esz (.call (.name f) args)) (d + 1) s g ((Spec.eval ds (d + 1) (.call (.name f) args)).run.run s)
      ((execStmt cx N env l).run.run g) := by
  simp only [lowerM] at hl
  split at hl
  case isFalse => cases hl
  rename_i hc
  obtain ⟨rfl, hκp, hκf⟩ := hc
  simp only [Option.bind_eq_bind, Option.bind_eq_some_iff, Option.pure_def, Option.some.injEq, Prod.mk.injEq] at hl
  obtain ⟨ks, hks, las, hlas, rfl, rfl⟩ := hl
  have hf' := hf (hp (by simp [printsM]))
  obtain ⟨n, rfl⟩ : ∃ n, N = n + 5 := ⟨N - 5, by rw [Nat.mul_succ] at hN; omega⟩
  have hsz : esz (.call (.name "Println") args) = eszs args + 2 := by simp [esz]; omega
  rw [hsz]
  cases hs : s.steps with
  | zero => rw [eval_fuel _ _ _ _ hs]; exact ⟨fun _ => trivial, fun _ h _ => by omega⟩
  | succ k =>
  have hres := resolve_println hpd (hi.closed "Println" hκp).1 hG
  rw [eval_println_run ds d k args s hs hres (lowerArgs_facts K sg κ ks args las hlas).1]
  rw [exec_print_run cx n env las g ((hi.closed "fmt" hκf).2 (by decide)) hf' hpk]
  have hM : K * d ≤ n + 1 := by rw [Nat.mul_succ] at hN; omega
  have hMS := mapM_sf ds cx P K sg Q d ihE ihEF κ ks args las hlas { s with steps := k } g env hi (n + 1) hM
  have hEA := evalArgs_mapM cx (n + 1) env las g
  have hk : ({ s with steps := k } : Spec.St).steps = k := rfl
  refine ⟨fun hsg => ?_, fun hd hq hfu => ?_⟩
  · have hA := args_sim ds cx P K sg d ihE κ ks args las hlas { s with steps := k } g env hi
      (by show sg.S * k ≤ g.steps; spent_omega) (n + 1) hM
    have hS := stut_congr Q hEA.1 (hMS.1 (by show sg.S * k ≤ g.steps; spent_omega))
    rcases hr : (Spec.evalList ds d args).run.run { s with steps := k } with ⟨r, t⟩
    rw [hr] at hA hS
    cases r with
    | error er =>
      cases er with
      | ret => exact hA.elim
      | _ => trivial
    | ok vs =>
      obtain ⟨ws, g1, hg, hkr, -, -, -⟩ := hA
      rw [hg] at hS ⊢
      simp only
      have hb := krel_brel (printKinds_base hks) hkr
      obtain ⟨txt, rr, htxt, hfc⟩ := println_correct ds cx (n + 2) (by rw [Nat.mul_succ] at hN; omega) g1 hb
      rw [print_tail_run ds hb htxt t, hfc]
      simp only [Stut] at hS ⊢
      omega
  · rcases hr : (Spec.evalList ds d args).run.run { s with steps := k } with ⟨r, t⟩
    rw [hr] at hfu
    cases r with
    | error e =>
      simp only at hfu
      cases hfu
      have h := hEA.2.mpr (hMS.2 (by show k ≤ d; omega) (by show _ ≤ k; omega) (by rw [hr]))
      rcases hx : (evalArgs cx (n + 2) env las).run.run g with ⟨rx, gx⟩
      rw [hx] at h
      simp only at h
      subst h
      rfl
    | ok vs =>
      rcases args_down ds cx P K sg Q ihE ihEF (s := { s with steps := k }) hlas hi hM hr with hgf | ⟨ws, g1, hg, hkr, -⟩
      · rcases hx : (evalArgs cx (n + 2) env las).run.run g with ⟨rx, gx⟩
        rw [hx] at hgf
        simp only at hgf
        subst hgf
        rfl
      · exfalso
        have hb := krel_brel (printKinds_base hks) hkr
        obtain ⟨txt, rr, htxt, -⟩ := println_correct ds cx (n + 2) (by rw [Nat.mul_succ] at hN; omega) g1 hb
        simp only at hfu
        rw [print_tail_run ds hb htxt t] at hfu
        cases hfu

/-- **A statement of `main`** at depth `d + 1`. -/
theorem mstmtSF_succ (d : Nat) (ihE : ExprSim ds cx P K sg d) (ihEF : ExprSF ds cx P K sg Q d)
    (ihB : MBlockSF ds cx P K sg Q pr (d + 1)) (ihI : MIfSF ds cx P K sg Q pr (d + 1)) (hK : 11 ≤ K)
    (hpd : PrintlnDs ds) (hpk : cx.pkgs.get? "fmt" = none) : MStmtSF ds cx P K sg Q pr (d + 1) := by
  intro κ st κ' l hl s g env hi hp hf hG N hN
  match st, hl with
  | .decl m [x] false none [e], hl =>
    exact decl_sf ds cx P K sg Q d ihE ihEF (by omega) none κ κ' m x e l hl s g env hi N hN
  | .call (.name f) args, hl =>
    exact printSF ds cx P K sg Q pr d ihE ihEF hK hpd hpk κ κ' f args l hl s g env hi hp hf hG N hN
  | .block ss, hl =>
    simp only [lowerM, Option.map_eq_some_iff, Prod.mk.injEq] at hl
    obtain ⟨⟨κ₁, lb⟩, hlb, rfl, rfl⟩ := hl
    obtain ⟨n, rfl⟩ : ∃ n, N = n + 1 := ⟨N - 1, by rw [Nat.mul_succ] at hN; omega⟩
    rw [execStmt_block]
    have h := ihB κ ss κ₁ lb hlb s g env hi (fun h => hp (by simp [printsM, h])) hf hG n
      (by rw [Nat.mul_succ] at hN ⊢; omega)
    exact ⟨fun hsg => stut_congr Q (withEnv_snd _ _) (h.1 hsg), fun hd hq hfu => withEnv_fuel env (h.2 hd hq hfu)⟩
  | .ifStmt c a els, hl =>
    have hκ : κ' = κ := (lowerM_if K sg hl).1
    subst hκ
    exact ihI κ' c a els _ l hl s g env hi hp hf hG N hN
  | .call (.lit _) _, hl | .call (.unary ..) _, hl | .call (.binary ..) _, hl | .call (.call ..) _, hl
  | .call (.select ..) _, hl | .call (.paren _) _, hl | .call (.tuple _) _, hl | .call (.ifExpr ..) _, hl
  | .call (.mtch ..) _, hl | .call (.ret _) _, hl | .call (.assign ..) _, hl | .call (.incdec ..) _, hl
  | .call (.decl ..) _, hl | .call (.interp _) _, hl | .call (.lambda ..) _, hl | .call (.named ..) _, hl
  | .call (.unsupported _) _, hl | .call (.block _) _, hl | .call (.ifStmt ..) _, hl
  | .decl _ [] _ _ _, hl | .decl _ (_ :: _ :: _) _ _ _, hl | .decl _ [_] true _ _, hl
  | .decl _ [_] false (some _) _, hl | .decl _ [_] false none [], hl
  | .decl _ [_] false none (_ :: _ :: _), hl | .ret _, hl
  | .lit _, hl | .name _, hl | .unary .., hl | .binary .., hl | .select .., hl
  | .paren _, hl | .tuple _, hl | .ifExpr .., hl | .mtch .., hl | .assign .., hl
  | .incdec .., hl | .interp _, hl | .lambda .., hl | .named .., hl | .unsupported _, hl =>
    simp [lowerM] at hl

/-- **`main_sf`: the bound and the fuel claim of `main`'s statements at every depth**, by
    induction on the depth beside `mainSim_all` and steps 3d (c)'s `sf_all`. -/
theorem main_sf (hF : FunRel K sg ds cx P) (hK : 11 ≤ K) (hQ : KszOK ds Q) (hpd : PrintlnDs ds)
    (hpk : cx.pkgs.get? "fmt" = none) : ∀ d,
    MStmtSF ds cx P K sg Q pr d ∧ MListSF ds cx P K sg Q pr d ∧ MBlockSF ds cx P K sg Q pr d ∧ MIfSF ds cx P K sg Q pr d
  | 0 => ⟨mstmtSF_zero ds cx P K sg Q pr,
      mlistSF_of ds cx P K sg Q pr 0 (mainSim_all ds cx P K sg pr hF hK hpd hpk 0).1 (mstmtSF_zero ds cx P K sg Q pr),
      mblockSF_zero ds cx P K sg Q pr, mifSF_zero ds cx P K sg Q pr⟩
  | d + 1 => by
    obtain ⟨-, hL, hB, hI⟩ := main_sf hF hK hQ hpd hpk d
    have hE := (sim3_all ds cx P K sg hF hK d).1 d (Nat.le_refl _)
    have hEF := (sf_all ds cx P K sg Q hF hK hQ d).1 d (Nat.le_refl _)
    have hB1 := mblockSF_succ ds cx P K sg Q pr d hL
    have hI1 := mifSF_succ ds cx P K sg Q pr d hE hEF hB hI (by omega)
    have hS1 := mstmtSF_succ ds cx P K sg Q pr d hE hEF hB1 hI1 hK hpd hpk
    exact ⟨hS1, mlistSF_of ds cx P K sg Q pr (d + 1) (mainSim_all ds cx P K sg pr hF hK hpd hpk (d + 1)).1 hS1,
      hB1, hI1⟩

end MainSF

section MainFuel

variable (ds : Spec.Decls) (cx : Ctx) (P : String) (K : Nat) (sg : Sigs) (Q : Nat)

/-- **`main` runs out of fuel**: `main`'s body as `lowerMain` lowers it, run by galaspec at a
    depth no smaller than its steps, with `Q * (m + 1) + esz F.body` steps or more, and by
    GoCore with `m` steps from related states (as in `main_correct`) at every depth from
    `K * d + 1` on: where galaspec runs out of fuel, GoCore does. -/
theorem main_fuel (hF : FunRel K sg ds cx P) (hK : 11 ≤ K) (hQ : KszOK ds Q) (hpk : cx.pkgs.get? "fmt" = none)
    (F : Spec.Func) (lb : List Stmt) (hl : lowerMain K ds sg F = some lb) (s : Spec.St) (g : St) (env : Env)
    (hi : Inv3 cx P sg (fun _ => none) s.toCore g env) (hf : mainPrints F = true → importOf cx env "fmt" = some "fmt")
    (hG : Spec.lookup s.globals "Println" = none) (d : Nat) (hsd : s.steps ≤ d)
    (hq : Q * (g.steps + 1) + esz F.body ≤ s.steps) (hfu : ((Spec.eval ds d F.body).run.run s).1 = .error .fuel) :
    ∀ N ≥ K * d + 1, ((execStmts cx N env lb).run.run g).1 = .error .fuel := by
  intro N hN
  unfold lowerMain at hl
  split at hl
  case isFalse => cases hl
  rename_i hc
  obtain ⟨-, -, hpd⟩ := hc
  split at hl
  case h_2 => cases hl
  rename_i ss hb
  split at hl
  case h_2 => cases hl
  rename_i κ' lb' hss
  split at hl
  case isFalse => cases hl
  cases hl
  rw [hb] at hfu hq
  simp only [esz] at hq
  cases d with
  | zero => omega
  | succ d =>
  cases hs : s.steps with
  | zero => omega
  | succ k =>
  rw [eval_block_run, tick_succ s k hs] at hfu
  simp only at hfu
  have h := (main_sf ds cx P K sg Q (mainPrints F) hF hK hQ hpd hpk d).2.1 _ ss κ' lb hss { s with steps := k } g env hi
    (fun h => by simp [mainPrints, hb, h]) hf hG N (by rw [Nat.mul_succ] at hN; omega)
  rcases hr : (Spec.evalBlock ds d ss).run.run { s with steps := k } with ⟨r, t⟩
  rw [hr] at hfu
  cases r with
  | ok => simp at hfu
  | error e =>
    cases hfu
    exact h.2 (by show k ≤ d; omega) (by show _ ≤ k; omega) (by rw [hr])

end MainFuel

end Gala.M5
