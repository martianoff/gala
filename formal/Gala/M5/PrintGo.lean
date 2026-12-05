/-
  # M5 step 5a1: GoCore's `fmt.Println` and galaspec's `Println` on base values

  `println_correct`: on related `int`, `bool` and `string` values (`BRel`, untyped
  constants included), GoCore's model of `fmt.Println` appends to the output exactly the
  text galaspec's `Println` prints, and returns (no panic). Both are models: GoCore's `fmt`
  is trusted and tested against `go run`, galaspec's `Print` is the reference semantics;
  the theorem shows the two models agree, not that Go does. Pinned with concrete text on
  both sides: a negative `int`, a `bool`, a string with a non-ASCII character, and
  `Println()` (a bare newline).
-/
import Gala.M5.Expr
import Gala.Print

namespace Gala.M5
open Gala.GoCore.Full

/-- galaspec's `%v` text of a base value. -/
def baseText : Spec.Val → String
  | .int i => toString i
  | .bool b => if b then "true" else "false"
  | .str s => s
  | _ => ""

theorem fmtArg_base (c : Ctx) {v : Spec.Val} {w : Val} (h : VRel v w) (n : Nat) (hn : 4 ≤ n) (g : St) :
    (fmtArg c n w 'v').run.run g = (.ok (baseText v), g) := by
  obtain ⟨n, rfl⟩ : ∃ m, n = m + 4 := ⟨n - 4, by omega⟩
  cases h <;> simp [fmtArg, fmtValue, stdFormatted?, methodSet, Val.dyn, callMethod?, methodOfType, baseText] <;> rfl

/-- Related base values, one each. -/
def BRel : List Spec.Val → List Val → Prop
  | [], [] => True
  | v :: vs, w :: ws => VRel v w ∧ BRel vs ws
  | _, _ => False

theorem fmtArgs_base (c : Ctx) (n : Nat) (hn : 4 ≤ n) (g : St) :
    ∀ {vs : List Spec.Val} {ws : List Val}, BRel vs ws →
      (ws.mapM fun w => fmtArg c n w 'v').run.run g = (.ok (vs.map baseText), g)
  | [], [], _ => rfl
  | v :: vs, w :: ws, ⟨hv, hvs⟩ => by
    have h1 := fmtArg_base c hv n hn g
    have h2 := fmtArgs_base c n hn g hvs
    simp only [List.mapM_cons, List.map_cons] at h2 ⊢
    simp only [ExceptT.run, StateT.run] at h1 h2 ⊢
    simp [bind, ExceptT.bind, ExceptT.mk, StateT.bind, h1, h2, ExceptT.bindCont, pure, ExceptT.pure, StateT.pure]
  | [], _ :: _, h => h.elim
  | _ :: _, [], h => h.elim

/-- **GoCore's `fmt.Println` on base values** prints galaspec's text. -/
theorem fmtCall_println (c : Ctx) (n : Nat) (hn : 5 ≤ n) (g : St) {vs : List Spec.Val} {ws : List Val}
    (h : BRel vs ws) :
    ∃ r, (fmtCall c n "Println" ws).run.run g =
      (.ok r, { g with out := g.out ++ (" ".intercalate (vs.map baseText) ++ "\n") }) := by
  obtain ⟨n, rfl⟩ : ∃ m, n = m + 5 := ⟨n - 5, by omega⟩
  have ha := fmtArgs_base c (n + 4) (by omega) g h
  simp only [ExceptT.run, StateT.run] at ha
  refine ⟨[.int (.int .int) (" ".intercalate (vs.map baseText) ++ "
").utf8ByteSize, .nilIface errorTy], ?_⟩
  simp [fmtCall, ExceptT.run, StateT.run, bind, ExceptT.bind, ExceptT.mk, StateT.bind, ha, ExceptT.bindCont,
    pure, ExceptT.pure, emit, modify, modifyGet, MonadStateOf.modifyGet, ExceptT.lift, monadLift, MonadLift.monadLift]
  rfl

theorem fmtV_base (ds : Spec.Decls) {v : Spec.Val} {w : Val} (h : VRel v w) :
    Spec.Print.fmtV ds true v = .ok (baseText v) := by
  cases h <;> simp [Spec.Print.fmtV, baseText] <;> rfl

theorem fmtVs_base (ds : Spec.Decls) : ∀ {vs : List Spec.Val} {ws : List Val}, BRel vs ws →
    Spec.Print.fmtVs ds true vs = .ok (vs.map baseText)
  | [], [], _ => by simp [Spec.Print.fmtVs]; rfl
  | v :: vs, w :: ws, ⟨hv, hvs⟩ => by
    simp [Spec.Print.fmtVs, fmtV_base ds hv, fmtVs_base ds hvs, bind, Except.bind, pure, Except.pure]
  | [], _ :: _, h => h.elim
  | _ :: _, [], h => h.elim

/-- **`println_correct`**: on related base values, galaspec's `Println` text and the text GoCore's
    `fmt.Println` model appends are the same. Both are models: GoCore's `fmt` is trusted and tested
    against `go run`; this shows the two models agree, not that Go does. -/
theorem println_correct (ds : Spec.Decls) (c : Ctx) (n : Nat) (hn : 5 ≤ n) (g : St) {vs : List Spec.Val}
    {ws : List Val} (h : BRel vs ws) :
    ∃ t r, Spec.Print.println ds vs = .ok t ∧
      (fmtCall c n "Println" ws).run.run g = (.ok r, { g with out := g.out ++ t }) := by
  obtain ⟨r, hr⟩ := fmtCall_println c n hn g h
  exact ⟨_, r, by simp [Spec.Print.println, fmtVs_base ds h, bind, Except.bind, pure, Except.pure], hr⟩

def printDs : Spec.Decls := { funcs := [], structs := [], shorthands := [], sealeds := [], unsupported := [] }

/-- Pinned, through `println_correct`: a negative `int`, a `bool` and a string with a non-ASCII
    character print `-42 true héllo` and a newline on both sides, for any context and state. -/
theorem println_inst (c : Ctx) (g : St) :
    Spec.Print.println printDs [.int (-42), .bool true, .str "héllo"] = .ok "-42 true héllo
" ∧
    ∃ r, (fmtCall c 5 "Println" [.int intTy (-42), .bool .bool true, .str .string "héllo"]).run.run g =
      (.ok r, { g with out := g.out ++ "-42 true héllo
" }) := by
  obtain ⟨t, r, ht, hg⟩ := println_correct printDs c 5 (Nat.le_refl _) g
    (vs := [.int (-42), .bool true, .str "héllo"]) (ws := [.int intTy (-42), .bool .bool true, .str .string "héllo"])
    (show BRel _ _ from ⟨.int _ (by decide), .bool _, .str _, trivial⟩)
  have : t = "-42 true héllo
" := by
    have h' : Spec.Print.println printDs [.int (-42), .bool true, .str "héllo"] = .ok "-42 true héllo
" := rfl
    rw [h'] at ht; cases ht; rfl
  subst this
  exact ⟨ht, r, hg⟩

/-- Pinned: `Println()` prints a bare newline on both sides. -/
theorem println_empty (c : Ctx) (g : St) :
    Spec.Print.println printDs [] = .ok "
" ∧
    ∃ r, (fmtCall c 5 "Println" []).run.run g = (.ok r, { g with out := g.out ++ "
" }) := by
  obtain ⟨t, r, ht, hg⟩ := println_correct printDs c 5 (Nat.le_refl _) g (vs := []) (ws := []) trivial
  have h' : Spec.Print.println printDs [] = .ok "
" := rfl
  rw [h'] at ht; cases ht
  exact ⟨rfl, r, hg⟩

end Gala.M5
