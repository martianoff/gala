/-
  # M5: GoCore's small steps the call lowering's proofs share

  A base kind's type and conversion, and runs of GoCore's state primitives, `return` and
  an empty argument list. `Gala/M5/StructGo.lean` builds on them as `Gala/M5/Call.lean` does.
-/
import Gala.M5.Stmt

namespace Gala.M5
open Gala.GoCore.Full

/-- A value's kind is a base kind. -/
theorem valKind_base {v : Spec.Val} {k : Kind} (h : valKind v = some k) : k.base = true := by
  cases v <;> simp [valKind] at h <;> subst h <;> rfl

theorem evalType_kind (c : Ctx) (n : Nat) (env : Env) (k : Kind) (g : St) (hb : k.base = true)
    (hl : env.lookup (kindName k) = none) (ht : env.tenv = [])
    (ho : nameOwner c env (kindName k) = none) :
    (evalType c (n + 2) env (.ident (kindName k))).run.run g = (.ok (kindTy k), g) := by
  unfold evalType
  simp only [grun_bind]
  rw [typeOf?.eq_2]
  cases k; case struct_ => cases hb
  case sealed_ => cases hb
  all_goals simp only [kindName] at hl ho ⊢ <;>
    simp [kindTy, hl, ht, ho, universeType?, IntKind.ofName?] <;> rfl

theorem convert_kind (c : Ctx) (n : Nat) (v : Spec.Val) (w : Val) (k : Kind) (g : St)
    (hv : VRel v w) (hk : valKind v = some k) :
    (convert c (n + 2) (kindTy k) w).run.run g = (.ok (defaultVal w), g) := by
  cases hv <;> simp only [valKind, Option.some.injEq] at hk <;> subst hk
  · simp [convert, kindTy, Val.materializeTyped, Val.ty, defaultVal]; rfl
  · rename_i x hx; simpa [kindTy, defaultVal, UKind.default] using convert_uint c n x g hx
  · simp [convert, kindTy, Val.materializeTyped, Val.ty, defaultVal]; rfl
  · simpa [kindTy, defaultVal] using convert_ubool c n _ g
  · simp [convert, kindTy, Val.materializeTyped, Val.ty, defaultVal]; rfl
  · simpa [kindTy, defaultVal] using convert_ustr c n _ g

theorem gget_run (g : St) : (get : GM St).run.run g = (.ok g, g) := rfl

theorem gmodify_run (f : St → St) (g : St) : (modify f : GM Unit).run.run g = (.ok (), f g) := rfl

theorem emptyStr_isEmpty : ("" : String).isEmpty = true := rfl

theorem gtryCatch {α : Type} (x : GM α) (h : Stop → GM α) (g : St) :
    (tryCatch x h).run.run g = match x.run.run g with
      | (.ok a, t) => (.ok a, t)
      | (.error e, t) => (h e).run.run t := by
  show (ExceptT.tryCatch x h).run.run g = _
  simp only [ExceptT.tryCatch, ExceptT.run_mk, StateT.run_bind]
  rcases hx : x.run.run g with ⟨r, t⟩
  have h2 : StateT.run x g = (r, t) := hx
  rw [h2]; cases r <;> rfl

theorem gtick_succ (g : St) (k : Nat) (hk : g.steps = k + 1) :
    (tick : GM Unit).run.run g = (.ok (), { g with steps := k }) := by
  obtain ⟨cells, types, cl, out, steps, pr, gl, de, re, ma⟩ := g
  simp only at hk; subst hk; rfl

/-- `allocAs`, run. -/
theorem allocAs_run (t : Ty) (v : Val) (g : St) :
    (allocAs t v).run.run g = (.ok g.cells.size, { g with cells := g.cells.push v, types := g.types.push t }) := rfl

theorem execStmt_ret (c : Ctx) (n : Nat) (env : Env) (le : Expr) (g : St) :
    (execStmt c (n + 3) env (.ret [le])).run.run g = match (evalExpr c (n + 1) env le).run.run g with
      | (.ok w, g') => (.error (.ret w.results), g')
      | (.error e, g') => (.error e, g') := by
  rw [execStmt]
  simp only [evalArgs, grun_bind]
  rcases (evalExpr c (n + 1) env le).run.run g with ⟨r, g'⟩
  cases r <;> rfl

theorem evalArgs_nil (c : Ctx) (n : Nat) (env : Env) (g : St) :
    (evalArgs c (n + 1) env []).run.run g = (.ok [], g) := by
  unfold evalArgs; rfl

theorem env_bind_parts (env : Env) (x : String) (c : Nat) :
    (env.bind x c).pkg = env.pkg ∧ (env.bind x c).tenv = env.tenv := by
  unfold Env.bind; split
  · exact ⟨rfl, rfl⟩
  · split <;> exact ⟨rfl, rfl⟩

end Gala.M5
