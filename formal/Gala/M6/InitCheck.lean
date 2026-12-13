/-
  # M7: the initialization check

  Before `main`, a run initializes every package of the program (`runGo`'s loop over
  `pkgOrder`, `initPkg`). M5's theorems cover a lone main package without variables, whose
  initialization does nothing. A transpiled program that imports the GALA `std` runs the
  initialization of `std`, of `go_builtins` and of Go's `errors` before `main`.

  `initCheck q d f` runs that loop, at depth `d` with `f` steps, from the state a run starts
  in (`initSt`), and accepts it when the loop ends `ok` and its end state is quiet
  (`footOK`): nothing printed, no deferred call pending, no `recover` armed, no value being
  printed, and every package-level variable it made belongs to one of `initPackages`. Every
  cell in that state is fresh: the run starts with none.

  `initCheck_sound` says what the check is worth at every larger budget. The loop at any
  depth `d' ≥ d` with any `f' ≥ f` steps ends `ok` too, in the same state, only `f' - f` more
  steps left (`initLoop_sim`, from GoCore's fuel adequacy `initPkg_sim`). In particular the
  same cells, globals and maps (`initCheck_cells`). A package of `quietInitPackages` whose
  variable's initializer reaches a construct outside GoCore gets that variable poisoned
  (`initPkg`'s handler of `unsupported`). The handler sees `unsupported`, never `fuel`, so
  the poison is the same `Val.poison what` at every larger budget. One compiled run of the
  check therefore decides the state for all of them. It is not inferred from that run.

  The `validate` executable runs `initCheck` at the least depth and steps it finds, and
  prints them (`initReport`).
-/
import Gala.M5.GoFuel

namespace Gala.M6

open Gala.GoCore.Full Gala.M5

/-- The packages besides `main` whose initialization the validator accepts in a program:
    the GALA `std`, `go_builtins` (which `std` dot-imports) and Go's `errors`, which `std`
    imports and whose initialization GoCore runs like any Go code it models. Not a subset
    of `quietInitPackages`: `go_builtins` is accepted here, but an initializer of it that
    GoCore does not model stops the run instead of being poisoned. -/
def initPackages : List String :=
  ["martianoff/gala/std", "martianoff/gala/go_builtins", "errors"]

/-- `initLoop` in the context `c`, at depth `d` with `f` steps, from the state a run
    starts in. -/
def initRunIn (c : Ctx) (d f : Nat) : Except Stop Unit × St :=
  (initLoop c d).run.run (initSt f)

/-- `initLoop` on the program `q`, in the context `runProgramAt .gc` builds. -/
def initRun (q : Program) (d f : Nat) : Except Stop Unit × St :=
  initRunIn (buildCtx (Order.gc q)) d f

/-- The global `x` (keyed `path.name`) belongs to one of `initPackages`. -/
def initGlobal (x : String) : Bool :=
  initPackages.any fun p => x.startsWith (p ++ ".")

/-- A quiet end of initialization: nothing printed, no deferred call or `recover` pending,
    nothing being printed, and only `initPackages`' package-level variables made. -/
def footOK (s : St) : Bool :=
  s.out.isEmpty && s.defers.isEmpty && s.recoverable.isNone && s.printing.isEmpty &&
    s.globals.toList.all fun (x, _) => initGlobal x

/-- **The initialization check**: the state `q`'s initialization ends in at depth `d` with
    `f` steps, when it ends `ok` there and quietly (`footOK`). -/
def initCheckIn (c : Ctx) (d f : Nat) : Option St :=
  match initRunIn c d f with
  | (.ok (), s) => if footOK s then some s else none
  | _ => none

/-- `initCheckIn` in the context `runProgramAt .gc` builds for `q`. -/
def initCheck (q : Program) (d f : Nat) : Option St :=
  initCheckIn (buildCtx (Order.gc q)) d f

/-- **`initCheck` is sound at every larger budget**: where it accepts at depth `d` with `f`
    steps, initialization at any depth `d' ≥ d` with any `f' ≥ f` steps ends `ok`, in the
    state it accepted with `f' - f` more steps left, which is quiet. -/
theorem initCheck_sound {q : Program} {d f : Nat} {σ : St} (h : initCheck q d f = some σ)
    {d' f' : Nat} (hd : d ≤ d') (hf : f ≤ f') :
    initRun q d' f' = (.ok (), shift (f' - f) σ) ∧ footOK (shift (f' - f) σ) = true := by
  unfold initCheck initCheckIn at h
  split at h
  · rename_i s hr
    by_cases hok : footOK s = true
    · simp only [hok, ↓reduceIte, Option.some.injEq] at h
      subst h
      refine ⟨?_, hok⟩
      unfold initRunIn at hr
      unfold initRun initRunIn
      rw [initSt_shift hf, (initLoop_sim _ (f' - f) hd).prop _ (by rw [hr]; trivial), hr]
    · simp only [hok] at h; cases h
  · cases h

/-- **Initialization's state is the same at every larger budget**, the poisoned variables'
    cells included: each cell, global and map is the one `initCheck` accepted, whatever
    larger depth and steps the run has. A poisoned cell holds `Val.poison what`, made by
    `initPkg`'s handler of `unsupported`; `fuel` passes that handler by, so a run with more
    budget reaches the same `unsupported` and the same poison. -/
theorem initCheck_cells {q : Program} {d f : Nat} {σ : St} (h : initCheck q d f = some σ)
    {d' f' : Nat} (hd : d ≤ d') (hf : f ≤ f') :
    (initRun q d' f').2.cells = σ.cells ∧ (initRun q d' f').2.globals = σ.globals ∧
      (initRun q d' f').2.maps = σ.maps ∧ (initRun q d' f').2.out = "" := by
  have ⟨hr, hok⟩ := initCheck_sound h hd hf
  rw [hr]
  refine ⟨rfl, rfl, rfl, ?_⟩
  simp only [footOK, Bool.and_eq_true] at hok
  exact String.isEmpty_iff.mp hok.1.1.1.1

/-! ## The tool's report -/

/-- The least `x ≤ hi` with `ok x`, for `ok` monotone (`initLoop_sim`) and `ok hi`:
    doubling from 1, then halving the last interval. -/
def leastUpTo (ok : Nat → Bool) (hi : Nat) : Nat := Id.run do
  let mut top := 1
  for _ in [0:64] do
    if top < hi && !ok top then top := 2 * top
  let mut lo := top / 2
  let mut hi := min top hi
  for _ in [0:64] do
    if lo < hi then
      let m := (lo + hi) / 2
      if ok m then hi := m else lo := m + 1
  return hi

/-- The steps the validator gives initialization, as `gocore` gives a run by default. Its
    depth is capped at GoCore's `maxDepth`, which keeps the compiled evaluator within its
    native stack: a deeper initialization ends `fuel` instead of crashing `validate`. -/
def initCap : Nat := 10000000

/-- Why `q`'s initialization is not accepted, or its least depth `D`, the steps `S` it
    takes, and the state `initCheck q D S` accepts. -/
def initReport (q : Program) : Except String (Nat × Nat × St) :=
  let c := buildCtx (Order.gc q)
  match initRunIn c maxDepth initCap with
  | (.error e, _) => .error s!"initialization does not end ok: {match e with
      | .panic .. => "panic" | .fuel => "fuel" | .unsupported w => s!"unsupported {w}"
      | .stuck m => s!"stuck: {m}" | _ => "stopped"}"
  | (.ok (), s) =>
    if !s.out.isEmpty then .error "initialization prints"
    else if !footOK s then
      .error s!"initialization leaves a deferred call, a recover, a value being printed or a global outside {initPackages}"
    else
      let S := initCap - s.steps
      let D := leastUpTo (fun d => (initCheckIn c d initCap).isSome) maxDepth
      match initCheckIn c D S with
      | some σ => .ok (D, S, σ)
      | none => .error s!"initialization at depth {D} needs more than the {S} steps it took"

theorem initReport_check {q : Program} {D S : Nat} {σ : St} (h : initReport q = .ok (D, S, σ)) :
    initCheck q D S = some σ := by
  unfold initReport at h
  dsimp only at h
  split at h
  · cases h
  · split at h
    · cases h
    split at h
    · cases h
    split at h
    · rename_i σ' hσ
      simp only [Except.ok.injEq, Prod.mk.injEq] at h
      obtain ⟨rfl, rfl, rfl⟩ := h
      exact hσ
    · cases h

end Gala.M6
