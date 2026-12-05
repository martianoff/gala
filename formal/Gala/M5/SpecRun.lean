/-
  # galaspec's evaluator, one step at a time

  Equations that unfold galaspec's `eval` by one step on a `match`, a name, a literal and
  a binary operator, and `evalCases` on an arm that matched, for the instances that run a
  concrete program through galaspec step by step (`MatchInst`, `GuardInst`, `LitInst`,
  `RetMatchInst`). They are about galaspec alone and mention no lowering.
-/
import Gala.M5.Stmt

namespace Gala.M5.SpecRun

open Gala


open Spec in
/-- A read-only `H` step followed by another: the second runs from the same state. -/
theorem run_bind_ro {x : H α} {f : α → H β} (hx : ReadOnly x) (c : Core) :
    ((x >>= f).run.run c).1 = match (x.run.run c).1 with
      | .ok a => ((f a).run.run c).1
      | .error e => .error e := by
  rw [run_bind_eq]
  have h := hx c
  rcases hr : x.run.run c with ⟨r, t⟩
  rw [hr] at h; simp only at h; subst h
  cases r <;> rfl

open Spec in
theorem matchPats_cons_run (ds : Decls) (L G : Env) (p : Pat) (ps : List Pat) (v : Val)
    (vs : List Val) (c : Core) :
    ((matchPats ds L G (p :: ps) (v :: vs)).run.run c).1 =
      match ((matchPat ds L G p v).run.run c).1 with
      | .error e => .error e
      | .ok none => .ok none
      | .ok (some b) => match ((matchPats ds L G ps vs).run.run c).1 with
        | .error e => .error e
        | .ok none => .ok none
        | .ok (some bs) => .ok (some (b ++ bs)) := by
  rw [matchPats.eq_def]
  simp only
  rw [run_bind_ro (matchPat_readOnly ds L G p v)]
  rcases ((matchPat ds L G p v).run.run c).1 with e | _ | b
  · rfl
  · rfl
  · simp only
    rw [run_bind_ro (matchPats_readOnly ds L G ps vs)]
    rcases ((matchPats ds L G ps vs).run.run c).1 with e | _ | bs <;> rfl

/-- `t` with the locals above depth `n` dropped (`popTo n`). -/
def popped (t : Spec.St) (n : Nat) : Spec.St :=
  ⟨{ t.toCore with locals := Spec.exitScope t.locals n }, t.steps⟩

/-- The state an arm's guard or body starts in: the pattern's variables pushed. -/
def withBinds (s : Spec.St) (bs : List (String × Spec.Val)) : Spec.St :=
  ⟨{ s.toCore with locals := Spec.pushed bs s.locals }, s.steps⟩

theorem evalCases_noguard (ds : Spec.Decls) (d : Nat) (v : Spec.Val) (p : Spec.Pat) (b : Spec.Expr)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (s : Spec.St) (bs : List (String × Spec.Val))
    (hm : ((Spec.matchPat ds s.locals s.globals p v).run.run s.toCore).1 = .ok (some bs)) :
    (Spec.evalCases ds d v ((p, none, b) :: rest)).run.run s =
      match (Spec.eval ds d b).run.run (withBinds s bs) with
      | (.ok r, t) => (.ok r, popped t s.locals.length)
      | (.error e, t) => (.error e, t) := by
  rw [Spec.evalCases.eq_2]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.run_getCore]
  rw [Spec.matchPat_run, hm]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.pushAll_run]
  rw [show ∀ st : Spec.St, (pure true : Spec.M Bool).run.run st = (.ok true, st) from fun _ => rfl]
  simp only [ite_true, Spec.run_bind_eq]
  rcases h : (Spec.eval ds d b).run.run (withBinds s bs) with ⟨r, t⟩
  simp only [withBinds] at h
  rw [h]
  cases r <;> rfl

theorem evalCases_guard (ds : Spec.Decls) (d : Nat) (v : Spec.Val) (p : Spec.Pat) (ge b : Spec.Expr)
    (rest : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (s : Spec.St) (bs : List (String × Spec.Val))
    (hm : ((Spec.matchPat ds s.locals s.globals p v).run.run s.toCore).1 = .ok (some bs)) :
    (Spec.evalCases ds d v ((p, some ge, b) :: rest)).run.run s =
      match (Spec.eval ds d ge).run.run (withBinds s bs) with
      | (.error e, t) => (.error e, t)
      | (.ok (.bool true), t) => match (Spec.eval ds d b).run.run t with
        | (.ok r, t') => (.ok r, popped t' s.locals.length)
        | (.error e, t') => (.error e, t')
      | (.ok (.bool false), t) => (Spec.evalCases ds d v rest).run.run (popped t s.locals.length)
      | (.ok gv, t) => (.error (.stuck s!"condition is not a bool: {repr gv}"), t) := by
  rw [Spec.evalCases.eq_2]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.run_getCore]
  rw [Spec.matchPat_run, hm]
  simp only [Spec.run_bind_eq, Spec.run_liftM, Spec.pushAll_run]
  rcases h : (Spec.eval ds d ge).run.run (withBinds s bs) with ⟨r, t⟩
  simp only [withBinds] at h
  rw [h]
  rcases r with e | gv
  · rfl
  · simp only
    cases gv with
    | bool bb =>
      cases bb
      · rfl
      · simp only [Spec.asBool_run, ite_true, Spec.run_bind_eq]
        rcases (Spec.eval ds d b).run.run t with ⟨r', t'⟩
        cases r' <;> rfl
    | _ => rfl

theorem eval_mtch_run (ds : Spec.Decls) (d : Nat) (subj : Spec.Expr)
    (cs : List (Spec.Pat × Option Spec.Expr × Spec.Expr)) (s : Spec.St) :
    (Spec.eval ds (d + 1) (.mtch subj cs)).run.run s =
      match Spec.tick.run.run s with
      | (.ok _, s1) => match (Spec.eval ds d subj).run.run s1 with
        | (.ok v, t1) => (Spec.evalCases ds d v cs).run.run t1
        | (.error e, t1) => (.error e, t1)
      | (.error e, s1) => (.error e, s1) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq]
  rcases Spec.tick.run.run s with ⟨r, s1⟩
  cases r
  · rfl
  · simp only
    rcases (Spec.eval ds d subj).run.run s1 with ⟨r', t1⟩
    cases r' <;> rfl

/-- A name bound to `b`: its value, read through `deref`. -/
theorem eval_name_run (ds : Spec.Decls) (d : Nat) (x : String) (s : Spec.St) (b : Spec.Binding)
    (hb : Spec.lookupVar s.locals s.globals x = some b) :
    (Spec.eval ds (d + 1) (.name x)).run.run s =
      match Spec.tick.run.run s with
      | (.ok _, s1) => ((liftM (Spec.deref b.val) : Spec.M Spec.Val)).run.run s1
      | (.error e, s1) => (.error e, s1) := by
  have hres : Spec.resolve ds s.locals s.globals x = .var b := by simp [Spec.resolve, hb]
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq, tick_run]
  rcases s.steps with _ | k
  · rfl
  · simp only [Spec.run_liftM, Spec.run_getCore]
    rw [hres]; rfl

/-- One step of galaspec's `eval` on a literal. -/
theorem eval_lit_run (ds : Spec.Decls) (d : Nat) (n : Int) (s : Spec.St) :
    (Spec.eval ds (d + 1) (.lit (.int n))).run.run s =
      match Spec.tick.run.run s with
      | (.ok _, s1) => ((Spec.intLit n : Spec.H Spec.Val) |> fun x => (liftM x : Spec.M Spec.Val)).run.run s1
      | (.error e, s1) => (.error e, s1) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq]
  rcases Spec.tick.run.run s with ⟨r, s1⟩
  cases r <;> rfl

/-- One step of galaspec's `eval` on a bool literal. -/
theorem eval_lit_bool_run (ds : Spec.Decls) (d : Nat) (b : Bool) (s : Spec.St) :
    (Spec.eval ds (d + 1) (.lit (.bool b))).run.run s =
      match Spec.tick.run.run s with
      | (.ok _, s1) => (.ok (.bool b), s1)
      | (.error e, s1) => (.error e, s1) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq]
  rcases Spec.tick.run.run s with ⟨r, s1⟩
  cases r <;> rfl

theorem eval_binary_run (ds : Spec.Decls) (d : Nat) (op : String) (l r : Spec.Expr) (s : Spec.St)
    (h1 : op ≠ "&&") (h2 : op ≠ "||") :
    (Spec.eval ds (d + 1) (.binary op l r)).run.run s =
      match Spec.tick.run.run s with
      | (.ok _, s1) => (do
          let a ← Spec.eval ds d l
          let b ← Spec.eval ds d r
          (liftM (Spec.binop op a b) : Spec.M Spec.Val)).run.run s1
      | (.error e, s1) => (.error e, s1) := by
  rw [Spec.eval.eq_def ds (d + 1) _]
  simp only [Spec.run_bind_eq]
  rcases Spec.tick.run.run s with ⟨rt, s1⟩
  cases rt
  · rfl
  · simp only

end Gala.M5.SpecRun
