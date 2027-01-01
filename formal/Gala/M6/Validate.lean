/-
  # M6: translation validation of the transpiler's output

  `validate K p q` decides that the reference lowering of the GALA program `p` (its Core
  JSON, as galaspec reads it) is exactly the GoCore program `q`, the transpiler's actual Go
  for `p` read back by the Go AST exporter. Equality is structural and alpha-sensitive:
  every name, temporaries included, must be the same (`progEq`, proved sound in
  `Gala.M6.SynEq`). Where it holds, M5's whole-program theorems apply to `q` itself:
  `validate_correct` and `validate_diverge` are corollaries of `program_correct_gc` and
  `program_diverge_gc`, whose only hypothesis is the lowering.

  The `validate` executable (`formal/Validate.lean`) runs this on the CLI's output in CI
  (docs/FORMAL_SEMANTICS.MD, "M6"): it finds the least `K` at which `lowerProgram` accepts
  `p`, and reports it, since the fuel bound `(K + progS) * n + 3` depends on it.
-/
import Gala.M6.SynEq
import Gala.M6.InitCheck
import Gala.M6.StdRoute
import Gala.M5.Program

namespace Gala.M6

open Gala Gala.GoCore.Full Gala.M5

/-- **The validator**: the lowering of `p` at `K` is `q`, decided by `progEq`. -/
def validate (K : Nat) (p : Spec.Program) (q : Program) : Bool :=
  match lowerProgram K p with
  | some q' => progEq q' q
  | none => false

theorem validate_lower {K : Nat} {p : Spec.Program} {q : Program} (h : validate K p q = true) :
    lowerProgram K p = some q := by
  unfold validate at h
  split at h
  · rename_i q' hq
    rw [hq, progEq_sound h]
  · cases h

/-- **A validated program does what galaspec's run of its source does**: the M5 statement,
    for the transpiler's own Go `q`. -/
theorem validate_correct {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program}
    (h : validate K p q = true) (n : Nat)
    (hend : (Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) :
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1 :=
  program_correct_gc hK (validate_lower h) n hend

/-- **A validated program diverges where its source does.** -/
theorem validate_diverge {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program}
    (h : validate K p q = true) (hdiv : ∀ n, (Spec.run p n).1 = .fuel) :
    ∀ m, (runProgramAt .gc q m m).1 = .fuel :=
  program_diverge_gc hK (validate_lower h) hdiv

/-- The checks of `lowerProgram` that do not depend on `K`. -/
def lowerPre (p : Spec.Program) : Bool :=
  match Spec.collect (Spec.foldConstants p) with
  | (ds, gs) => gs.isEmpty && ds.unsupported.isEmpty && namesOK ds && sealedOK ds &&
      !(declKeys ds).contains "main" && (ds.funcs.lookup "main").isSome

/-- Where `lowerPre` fails, no `K` lowers the program. -/
theorem lowerPre_false {p : Spec.Program} (h : lowerPre p = false) (K : Nat) : lowerProgram K p = none := by
  unfold lowerPre at h
  unfold lowerProgram
  rcases hc : Spec.collect (Spec.foldConstants p) with ⟨ds, gs⟩
  rw [hc] at h
  simp only at h ⊢
  split
  · rename_i hok
    rcases hF : ds.funcs.lookup "main" with _ | F
    · rfl
    · exfalso; simp_all
  · rfl

/-- The least `K` from 11 to `cap` at which the lowering accepts `p`, with the lowering
    (none at once where a check that does not depend on `K` fails, `lowerPre_false`). -/
def leastK (p : Spec.Program) (cap : Nat) : Option (Nat × Program) :=
  if lowerPre p then
    ((List.range (cap + 1 - 11)).map (· + 11)).findSome? fun K => (lowerProgram K p).map (K, ·)
  else none

theorem leastK_lower {p : Spec.Program} {cap K : Nat} {lq : Program} (h : leastK p cap = some (K, lq)) :
    lowerProgram K p = some lq := by
  unfold leastK at h
  split at h
  · obtain ⟨a, -, ha⟩ := List.exists_of_findSome?_eq_some h
    obtain ⟨x, hx, he⟩ := Option.map_eq_some_iff.mp ha
    cases he
    exact hx
  · cases h

/-- `validate check`'s std route decides `validateStd`: with the lowering `leastK` found
    and the depth, steps and state `initReport` found, `stdRoute` is all that is left. -/
theorem validateStd_of {p : Spec.Program} {q lq : Program} {cap K D S : Nat} {σ : St}
    (hk : leastK p cap = some (K, lq)) (hi : initReport q = .ok (D, S, σ)) (hr : stdRoute lq q = true) :
    validateStd K D S p q = true := by
  simp [validateStd, leastK_lower hk, hr, initReport_check hi]

/-! ## The tool's verdict (`formal/Validate.lean`, `validate check`) -/

/-- The main package's files, in the order the document lists them. -/
def mainFiles (q : Program) : List File :=
  ((q.packages.find? (·.name == "main")).map (·.files)).getD []

/-- A declaration, as a diagnostic names it. -/
def declName : Decl → String
  | .func n _ _ _ _ => s!"func {n}"
  | .type _ => "type declaration"
  | .value c _ => if c then "const declaration" else "var declaration"
  | .unsupported w => s!"unsupported {w}"

/-- The largest `K` the validator tries. -/
def kCap : Nat := 200

/-- The imports of files, in order, as (name, path). -/
def importsOf (fs : List File) : List (String × String) :=
  fs.flatMap fun f => f.imports.map fun i => (i.name, i.path)

/-- Why the lowering `lq` is not the transpiler's `q`, with `progEq` false: the first
    difference found. -/
def whyDiffers (lq q : Program) : String :=
  if lq.packages.length != 1 then
    s!"the lowering's program has packages besides main: {(lq.packages.map (·.path)).drop 1}"
  else if importsOf (mainFiles lq) != importsOf (mainFiles q) then
    s!"imports differ: the transpiler's {importsOf (mainFiles q)}, the lowering's {importsOf (mainFiles lq)}"
  else
    let gd := (mainFiles q).flatMap (·.decls)
    let ld := (mainFiles lq).flatMap (·.decls)
    match ((ld.zip gd).find? fun (a, b) => a != b) with
    | some (a, _) => s!"{declName a} differs"
    | none =>
      if gd.length != ld.length then s!"{gd.length} declarations, the lowering's {ld.length}"
      else "the files differ (names or package)"

/-- An accepted initialization, as the verdict reports it. -/
def initOk (D S : Nat) (σ : St) : String :=
  s!"init ok D={D} S={S} globals={σ.globals.size} cells={σ.cells.size} maps={σ.maps.size}"

/-- What `initCheck` says of `q`'s initialization: its least depth `D`, steps `S` and the
    size of the state it leaves, or why it is not accepted (`initReport`). -/
def initNote (q : Program) : String :=
  match initReport q with
  | .ok (D, S, σ) => initOk D S σ
  | .error why => s!"init rejected: {why}"

/-- The packages of `q` besides main. -/
def otherPackages (q : Program) : List String :=
  (q.packages.filter (·.path != "main")).map (·.path)

/-- Why the transpiler's document `q` does not have the shape the validator takes, if it
    does not: one file of package main, and besides it only `initPackages` (the `std`,
    `go_builtins` and Go's `errors`), the Go of the packages it imports. -/
def shapeError (q : Program) : Option String :=
  match q.packages.filter (·.path == "main") with
  | [pk] =>
    if pk.name != "main" then some "the transpiler's Go is not package main"
    else if pk.files.length != 1 then some "the transpiler's main package is not one file"
    else match (otherPackages q).filter (!initPackages.contains ·) with
      | [] => none
      | out => some s!"the transpiler's Go has packages besides main and {initPackages}: {out}"
  | _ => some "the transpiler's Go is not package main"

/-- The verdict line and exit code of `validate check`, on a program's Core JSON `p` and
    the GoCore JSON `q` of the transpiler's Go for it, every package it runs included:
    `validated K=<k>` (0) exactly when `q` is one file of package main and `validate k p q`
    holds at the least `k` the lowering accepts; where `q` also holds `initPackages`,
    `validated K=<k>: init D=<d> S=<s>` (0) exactly when `validateStd k d s p q` holds at the
    least depth `d` and the steps `s` of `q`'s initialization (`validateStd_correct`);
    `rejected K=<k>: <why>` or
    `not-lowered cap=<kCap>` (1); `incomplete K=<k>` (3) where the derived `==` calls the
    lowering equal to `q` but `progEq` does not. `accept lq q` decides the validator
    against the lowering `lq` at that `k`, and `why lq q` names a rejection. -/
def checkWith (accept : Program → Program → Bool) (why : Program → Program → String)
    (p : Gala.Spec.Program) (q : Program) : String × UInt32 :=
  match leastK p kCap with
  | none => (s!"not-lowered cap={kCap}", 1)
  | some (K, lq) =>
    if lq == q && !progEq lq q then (s!"incomplete K={K}", 3)
    else match shapeError q with
      | some why => (s!"rejected K={K}: {why}", 1)
      | none =>
        match otherPackages q with
        | [] => if accept lq q then (s!"validated K={K}", 0) else (s!"rejected K={K}: {why lq q}", 1)
        | _ =>
          -- The std route: `validateStd` at the initialization's least depth and its steps
          -- (`validateStd_of`).
          match initReport q with
          | .error w => (s!"rejected K={K}: init rejected: {w}", 1)
          | .ok (D, S, σ) =>
            if stdRoute lq q then (s!"validated K={K}: init D={D} S={S}", 0)
            else (s!"rejected K={K}: {whyStd lq q}; {initOk D S σ}", 1)

/-- `checkWith` deciding `validate`: `progEq` against the lowering `leastK` found. -/
def check (p : Gala.Spec.Program) (q : Program) : String × UInt32 :=
  checkWith progEq whyDiffers p q

end Gala.M6
