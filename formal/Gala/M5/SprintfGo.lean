/-
  # M5 step 5b: GoCore's `fmt.Sprintf` and galaspec's interpolation on base values

  The transformer writes `s"..."` with embedded expressions as `fmt.Sprintf(format, args)`
  (`buildSprintfCall`): each literal run with its `%` doubled, `%d`, `%t` or `%s` for an
  embedded `int`, `bool` or `string` (`fmtLit`). `sprintf_correct`: on related base values
  (`IRel`, untyped constants included), GoCore's model of `fmt.Sprintf` on that format
  string returns exactly galaspec's `Print.interp` text, with no output and no step. Both
  are models: GoCore's `fmt` is trusted and tested against `go run`; the theorem shows the
  two models agree, not that Go does. Pinned with concrete text (`sprintf_inst`).
-/
import Gala.M5.PrintGo

namespace Gala.M5
open Gala.GoCore.Full

/-- The verb the transformer writes for an embedded value of base kind `k`
    (`formatVerbForBasicType`): `%d` for an `int`, `%t` for a `bool`, `%s` for a `string`. -/
def verbOf : Kind → Char
  | .int => 'd'
  | .bool => 't'
  | _ => 's'

/-- A galaspec value of base kind `k`. -/
def KVal : Spec.Val → Kind → Prop
  | .int _, .int | .bool _, .bool | .str _, .str => True
  | _, _ => False

/-- A literal run as the format string holds it: each `%` doubled. -/
def pctDouble : List Char → List Char
  | [] => []
  | c :: cs => if c = '%' then '%' :: '%' :: pctDouble cs else c :: pctDouble cs

/-- A part of an interpolation, lowered: a literal run, or an embedded value of base kind `k`. -/
inductive IPart
  | run (s : String)
  | arg (k : Kind)

/-- The format string the transformer writes (`buildSprintfCall`). -/
def fmtChars : List IPart → List Char
  | [] => []
  | .run s :: ps => pctDouble s.toList ++ fmtChars ps
  | .arg k :: ps => '%' :: verbOf k :: fmtChars ps

/-- galaspec's part values and GoCore's arguments, related part by part: a run is its string
    on galaspec's side and no argument on GoCore's; an embedded value is a base value of the
    part's kind on both sides. -/
inductive IRel : List IPart → List Spec.Val → List Val → Prop
  | nil : IRel [] [] []
  | run (s : String) {ps vs ws} : IRel ps vs ws → IRel (.run s :: ps) (.str s :: vs) ws
  | arg (k : Kind) {v w ps vs ws} : VRel v w → KVal v k → IRel ps vs ws → IRel (.arg k :: ps) (v :: vs) (w :: ws)

theorem fmtArg_verb (c : Ctx) {v : Spec.Val} {w : Val} (h : VRel v w) {k : Kind} (hk : KVal v k) (n : Nat)
    (hn : 4 ≤ n) (g : St) : (fmtArg c n w (verbOf k)).run.run g = (.ok (baseText v), g) := by
  obtain ⟨n, rfl⟩ : ∃ m, n = m + 4 := ⟨n - 4, by omega⟩
  cases h <;> cases k <;> simp [KVal] at hk <;>
    simp [verbOf, fmtArg, fmtValue, stdFormatted?, methodSet, Val.dyn, callMethod?, methodOfType, baseText] <;> rfl

theorem parseSpec_verb (k : Kind) (rest : List Char) : parseSpec (verbOf k :: rest) = ({}, verbOf k :: rest) := by
  cases k <;> simp [verbOf, parseSpec, parseSpec.flags, parseNum, Char.isDigit] <;> decide

theorem pctDouble_len : ∀ cs : List Char, cs.length ≤ (pctDouble cs).length
  | [] => Nat.le_refl _
  | c :: cs => by
    have := pctDouble_len cs
    by_cases h : c = '%' <;> simp [pctDouble, h] <;> omega

/-- `sprintf` on a character other than `%`: the character, then the rest. -/
theorem sprintf_char (c : Ctx) (n : Nat) (ch : Char) (hc : ch ≠ '%') (rest : List Char) (ws : List Val) :
    sprintf c (n + 1) (ch :: rest) ws = (do pure (String.singleton ch ++ (← sprintf c n rest ws))) := by
  conv => lhs; unfold sprintf
  split
  · rename_i h; cases h
  · rename_i h; simp at h; exact absurd h.1 hc
  · rename_i h; simp at h; exact absurd h.1 hc
  · rename_i h; simp at h; obtain ⟨rfl, rfl⟩ := h; rfl

/-- A literal run: `sprintf` reads its doubled text back, one fuel unit per character. -/
theorem sprintf_run (c : Ctx) (ws : List Val) (rest : List Char) (g : St) (r : String) :
    ∀ (cs : List Char) (m : Nat), (sprintf c m rest ws).run.run g = (.ok r, g) →
      (sprintf c (m + cs.length) (pctDouble cs ++ rest) ws).run.run g = (.ok (String.ofList cs ++ r), g)
  | [], m, h => by simpa [pctDouble] using h
  | ch :: cs, m, h => by
    have ih := sprintf_run c ws rest g r cs m h
    rw [show m + (ch :: cs).length = (m + cs.length) + 1 by simp; omega]
    simp only [ExceptT.run, StateT.run] at ih
    by_cases hc : ch = '%'
    · subst hc
      simp only [pctDouble, ite_true, List.cons_append]
      conv => lhs; unfold sprintf
      simp only [ExceptT.run, StateT.run]
      simp [bind, ExceptT.bind, ExceptT.mk, StateT.bind, ih, ExceptT.bindCont, pure, ExceptT.pure, StateT.pure,
        String.append_assoc]
    · simp only [pctDouble, hc, ite_false, List.cons_append]
      rw [sprintf_char c _ ch hc]
      simp only [ExceptT.run, StateT.run]
      simp [bind, ExceptT.bind, ExceptT.mk, StateT.bind, ih, ExceptT.bindCont, pure, ExceptT.pure, StateT.pure,
        String.append_assoc]

/-- `sprintf` on a verb the lowering writes: its argument printed plain, then the rest. -/
theorem sprintf_verb (c : Ctx) (n : Nat) (k : Kind) (rest : List Char) (w : Val) (ws : List Val) :
    sprintf c (n + 2) ('%' :: verbOf k :: rest) (w :: ws) =
      (do let s ← fmtArg c n w.materialize (verbOf k); let r ← sprintf c (n + 1) rest ws; pure (s ++ r)) := by
  have hp : (({} : FmtSpec) == {}) = true := by decide
  cases k <;> (conv => lhs; unfold sprintf) <;>
    simp [verbOf, parseSpec, parseSpec.flags, parseNum, Char.isDigit, fmtSpec, FmtSpec.plain, hp]

theorem vrel_materialize {v : Spec.Val} {w : Val} (h : VRel v w) : w.materialize = w := by
  cases h <;> rfl

/-- The text of an interpolation whose parts evaluated to base values. -/
def interpText (vs : List Spec.Val) : String := String.join (vs.map baseText)

/-- **GoCore's `sprintf` on the lowered format string and arguments** gives the parts' text,
    and leaves the state as it was, given fuel for each character and the verb's argument. -/
theorem sprintf_parts (c : Ctx) (g : St) : ∀ {ps : List IPart} {vs : List Spec.Val} {ws : List Val},
    IRel ps vs ws → ∀ n, 6 + (fmtChars ps).length ≤ n →
      (sprintf c n (fmtChars ps) ws).run.run g = (.ok (interpText vs), g)
  | _, _, _, .nil, n, hn => by
    obtain ⟨n, rfl⟩ : ∃ m, n = m + 1 := ⟨n - 1, by omega⟩
    rfl
  | _, _, _, .run s (ps := ps) (vs := vs) (ws := ws) h, n, hn => by
    have hl := pctDouble_len s.toList
    have hn' : 6 + ((pctDouble s.toList).length + (fmtChars ps).length) ≤ n := by simpa [fmtChars] using hn
    have ih := sprintf_parts c g h (n - s.toList.length) (by omega)
    have := sprintf_run c ws (fmtChars ps) g _ s.toList _ ih
    rw [show n - s.toList.length + s.toList.length = n by omega] at this
    simp only [fmtChars]
    rw [this]
    simp [interpText, String.join_cons, baseText]
  | _, _, _, .arg k (v := v) (w := w) (ps := ps) (vs := vs) (ws := ws) hv hk h, n, hn => by
    obtain ⟨n, rfl⟩ : ∃ m, n = m + 2 := ⟨n - 2, by simp [fmtChars] at hn; omega⟩
    have ih := sprintf_parts c g h (n + 1) (by simp [fmtChars] at hn; omega)
    have ha := fmtArg_verb c hv hk n (by simp [fmtChars] at hn; omega) g
    have hverb : verbOf k ≠ '%' := by cases k <;> simp [verbOf]
    simp only [ExceptT.run, StateT.run] at ih ha
    simp only [fmtChars]
    rw [sprintf_verb, vrel_materialize hv]
    simp only [ExceptT.run, StateT.run]
    simp [bind, ExceptT.bind, ExceptT.mk, StateT.bind, ih, ha, ExceptT.bindCont, pure, ExceptT.pure, StateT.pure,
      interpText, String.join_cons]

/-- The format string as the lowered program's literal holds it. -/
def fmtLit (ps : List IPart) : String := String.ofList (fmtChars ps)

/-- **GoCore's `fmt.Sprintf`** on the lowered format string and arguments returns the parts'
    text and leaves the state as it was (no output, no step). -/
theorem fmtCall_sprintf (c : Ctx) (g : St) {ps : List IPart} {vs : List Spec.Val} {ws : List Val}
    (h : IRel ps vs ws) (n : Nat) (hn : 6 + (fmtChars ps).length ≤ n) (t : Ty := .string) :
    (fmtCall c (n + 1) "Sprintf" (.str t (fmtLit ps) :: ws)).run.run g =
      (.ok [.str .string (interpText vs)], g) := by
  have hs := sprintf_parts c g h n hn
  simp only [ExceptT.run, StateT.run] at hs
  simp [fmtCall, fmtLit, asStr, ExceptT.run, StateT.run, bind, ExceptT.bind, ExceptT.mk, StateT.bind, hs,
    ExceptT.bindCont, pure, ExceptT.pure, StateT.pure]

/-- galaspec's text of the parts: each part's `%v` text, joined. -/
theorem interp_base (ds : Spec.Decls) : ∀ {ps : List IPart} {vs : List Spec.Val} {ws : List Val},
    IRel ps vs ws → Spec.Print.interp ds vs = .ok (interpText vs)
  | _, _, _, h => by
    have key : ∀ {ps vs ws}, IRel ps vs ws → Spec.Print.fmtVs ds true vs = .ok (vs.map baseText) := by
      intro ps vs ws h
      induction h with
      | nil => simp [Spec.Print.fmtVs]; rfl
      | run s _ ih =>
        simp [Spec.Print.fmtVs, Spec.Print.fmtV, ih, bind, Except.bind, pure, Except.pure, baseText]
      | arg k hv _ _ ih =>
        simp [Spec.Print.fmtVs, fmtV_base ds hv, ih, bind, Except.bind, pure, Except.pure]
    simp [Spec.Print.interp, key h, bind, Except.bind, pure, Except.pure, interpText]

/-- **`sprintf_correct`**: an interpolation whose parts are related base values (`IRel`) has
    the same text in galaspec's `Print.interp` and in GoCore's `fmt.Sprintf` model run on the
    format string the transformer writes (`fmtLit`: runs with `%` doubled, `%d`, `%t`, `%s`
    by kind), which returns it without output or step. Both are models: GoCore's `fmt` is
    trusted and tested against `go run`; this shows the two models agree, not that Go does. -/
theorem sprintf_correct (ds : Spec.Decls) (c : Ctx) (g : St) {ps : List IPart} {vs : List Spec.Val}
    {ws : List Val} (h : IRel ps vs ws) (n : Nat) (hn : 7 + (fmtChars ps).length ≤ n) (ft : Ty := .string) :
    ∃ t, Spec.Print.interp ds vs = .ok t ∧
      (fmtCall c n "Sprintf" (.str ft (fmtLit ps) :: ws)).run.run g = (.ok [.str .string t], g) := by
  obtain ⟨n, rfl⟩ : ∃ m, n = m + 1 := ⟨n - 1, by omega⟩
  exact ⟨_, interp_base ds h, fmtCall_sprintf c g h n (by omega) ft⟩

/-- `fmt.f`, `fmt` the file's import of the package `fmt` (which the program does not hold) and
    no local: no type. -/
theorem typeOf_fmt (cx : Ctx) (n : Nat) (env : Env) (f : String) (g : St)
    (hl : env.lookup "fmt" = none) (hi : importOf cx env "fmt" = some "fmt") (hp : cx.pkgs.get? "fmt" = none)
    (hf : f ≠ "Stringer") :
    (typeOf? cx (n + 1) env (.selector (.ident "fmt") f)).run.run g = (.ok none, g) := by
  rw [typeOf?]
  have hp' : cx.pkgs["fmt"]? = none := by simpa [Std.HashMap.get?_eq_getElem?] using hp
  simp [hl, hi, hp', libType?, hf]
  rfl

/-- `s"n=${a}% done ${b} ${s}"` with `a = -42`, `b = true`, `s = "héllo"`. -/
def sprintfPs : List IPart := [.run "n=", .arg .int, .run "% done ", .arg .bool, .run " ", .arg .str]

/-- Pinned, through `sprintf_correct`: the transformer's format string is
    `n=%d%% done %t %s` (the run's `%` doubled), and both sides give `n=-42% done true héllo`. -/
theorem sprintf_inst (c : Ctx) (g : St) :
    fmtLit sprintfPs = "n=%d%% done %t %s" ∧
    Spec.Print.interp printDs [.str "n=", .int (-42), .str "% done ", .bool true, .str " ", .str "héllo"] =
      .ok "n=-42% done true héllo" ∧
    (fmtCall c 40 "Sprintf" [.str .string "n=%d%% done %t %s", .int intTy (-42), .bool .bool true,
      .str .string "héllo"]).run.run g = (.ok [.str .string "n=-42% done true héllo"], g) := by
  have hl : fmtLit sprintfPs = "n=%d%% done %t %s" := by decide
  have h : IRel sprintfPs [.str "n=", .int (-42), .str "% done ", .bool true, .str " ", .str "héllo"]
      [.int intTy (-42), .bool .bool true, .str .string "héllo"] :=
    .run _ (.arg _ (.int _ (by decide)) trivial (.run _ (.arg _ (.bool _) trivial (.run _
      (.arg _ (.str _) trivial .nil)))))
  obtain ⟨t, ht, hg⟩ := sprintf_correct printDs c g h 40 (by decide)
  have h' : Spec.Print.interp printDs [.str "n=", .int (-42), .str "% done ", .bool true, .str " ", .str "héllo"] =
      .ok "n=-42% done true héllo" := rfl
  rw [h'] at ht; cases ht
  rw [hl] at hg
  exact ⟨hl, rfl, hg⟩

end Gala.M5
