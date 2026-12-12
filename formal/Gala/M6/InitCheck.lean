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
    imports and whose initialization GoCore runs like any Go code it models. -/
def initPackages : List String :=
  ["martianoff/gala/std", "martianoff/gala/go_builtins", "errors"]

/-- The loop `runGo` runs before `main`: each package's initialization, in `pkgOrder`. -/
def initLoop (c : Ctx) (d : Nat) : GM Unit := do
  for path in pkgOrder c do
    initPkg c d path

/-- `initLoop` on the program `q`, as `runProgramAt .gc` builds its context, at depth `d`
    with `f` steps, from the state a run starts in. -/
def initRun (q : Program) (d f : Nat) : Except Stop Unit × St :=
  (initLoop (buildCtx (Order.gc q)) d).run.run (initSt f)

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
def initCheck (q : Program) (d f : Nat) : Option St :=
  match initRun q d f with
  | (.ok (), s) => if footOK s then some s else none
  | _ => none

/-- The loop, at a larger depth and with `k` more steps, does what it does. -/
theorem initLoop_sim (c : Ctx) (k : Nat) {d d' : Nat} (h : d ≤ d') :
    GSim k (initLoop c d) (initLoop c d') := by
  unfold initLoop
  exact sim_bind (sim_forIn _ _ fun p _ => sim_bind (initPkg_sim c k h p) fun _ => sim_pure _)
    fun _ => sim_pure _

theorem initSt_shift {f f' : Nat} (hf : f ≤ f') : initSt f' = shift (f' - f) (initSt f) := by
  simp only [initSt, shift]; congr; omega

/-- **`initCheck` is sound at every larger budget**: where it accepts at depth `d` with `f`
    steps, initialization at any depth `d' ≥ d` with any `f' ≥ f` steps ends `ok`, in the
    state it accepted with `f' - f` more steps left, which is quiet. -/
theorem initCheck_sound {q : Program} {d f : Nat} {σ : St} (h : initCheck q d f = some σ)
    {d' f' : Nat} (hd : d ≤ d') (hf : f ≤ f') :
    initRun q d' f' = (.ok (), shift (f' - f) σ) ∧ footOK (shift (f' - f) σ) = true := by
  unfold initCheck at h
  split at h
  · rename_i s hr
    by_cases hok : footOK s = true
    · simp only [hok, ↓reduceIte, Option.some.injEq] at h
      subst h
      refine ⟨?_, hok⟩
      unfold initRun at hr ⊢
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

/-- The least `x ≤ hi` with `ok x`, for `ok` monotone (`initLoop_sim`); `hi` when none. -/
def leastUpTo (ok : Nat → Bool) (hi : Nat) : Nat := Id.run do
  let mut lo := 0
  let mut hi := hi
  for _ in [0:64] do
    if lo < hi then
      let m := (lo + hi) / 2
      if ok m then hi := m else lo := m + 1
  return hi

/-- The budget the validator searches initialization's depth and steps in. -/
def initCap : Nat := 10000000

/-- Why `q`'s initialization is not accepted, or its least depth `D` and steps `S` and the
    state at them, which `initCheck q D S` accepts. -/
def initReport (q : Program) : Except String (Nat × Nat × St) :=
  match initRun q initCap initCap with
  | (.error e, _) => .error s!"initialization does not end ok: {match e with
      | .panic .. => "panic" | .fuel => "fuel" | .unsupported w => s!"unsupported {w}"
      | .stuck m => s!"stuck: {m}" | _ => "stopped"}"
  | (.ok (), s) =>
    if !s.out.isEmpty then .error "initialization prints"
    else if !footOK s then
      .error s!"initialization leaves a deferred call, a recover or a global outside {initPackages}"
    else
      let ok := fun d f => (initCheck q d f).isSome
      let D := leastUpTo (fun d => ok d initCap) initCap
      let S := leastUpTo (fun f => ok D f) initCap
      match initCheck q D S with
      | some σ => .ok (D, S, σ)
      | none => .error "initialization is not monotone in its budget"

end Gala.M6
