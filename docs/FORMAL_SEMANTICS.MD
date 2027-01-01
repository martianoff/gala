# Formal Semantics and Spec-Based Testing

Status: **design proposal, partly built**. Discussion: [#961](https://github.com/martianoff/gala/discussions/961).

This document describes how GALA gets an executable, machine-checked definition of what
programs mean, and how the transpiler is tested against it. What exists today (the
reference interpreter, the differential harness, gala2lean, and the theorems proved so
far) is listed in [formal/COVERAGE.md](../formal/COVERAGE.md).

## Summary

- We write **GALA's semantics in Lean 4**. A Lean definition says what every supported
  program means. Lean compiles that definition into a **reference interpreter**.
- **Today, generated code is tested by running it**: the real transpiler and the real Go
  toolchain run the program, and the reference interpreter must print the same output.
  We do not model Go as a whole.
- **The goal is a proof** that a GALA program and the Go the transpiler emits for it mean
  the same thing. We get there in milestones
  ([Theorems](#5-theorems-the-road-to-an-end-to-end-proof)): first properties of the
  spec itself, then a Lean model of only the Go subset the transpiler emits (GoCore), then
  a check of the transpiler's actual output against a lowering proved correct, one
  program at a time. Lean's kernel checks the proofs. Most of this is not done yet;
  [COVERAGE.md](../formal/COVERAGE.md) lists what is proved.
- **Coverage is partial and is published honestly.** The spec covers a stated subset of
  GALA. Every program outside that subset is counted and reported. It is never silently
  passed.

## Why

GALA has no formal definition. Its meaning is whatever the transpiler emits, and the
documentation describes that in prose. Tests compare against expected outputs that people
wrote, so a wrong expectation enshrines a bug.

A first Lean model of `match` (sealed types, arm order, pattern variables) took about an
hour to write. Writing the lowering down precisely showed that pattern variables leak into
later arms ([#996](https://github.com/martianoff/gala/issues/996)). A targeted search for
the same kinds of bug then found twelve more.

| Issue | Bug | Class |
|---|---|---|
| [#996](https://github.com/martianoff/gala/issues/996) | Match-arm pattern variables leak into later arms | wrong result, scoping |
| [#997](https://github.com/martianoff/gala/issues/997) | Match subject bound to a fixed Go name `obj` | wrong result, scoping |
| [#998](https://github.com/martianoff/gala/issues/998) | Sibling sub-patterns run their extractors after an earlier sibling failed | crash, evaluation |
| [#999](https://github.com/martianoff/gala/issues/999) | Default parameter values resolved in the caller's scope | wrong result, scoping |
| [#1000](https://github.com/martianoff/gala/issues/1000) | Named arguments evaluated in parameter order | wrong result, evaluation |
| [#1001](https://github.com/martianoff/gala/issues/1001) | Operand evaluation order unspecified | needs a decision |
| [#1002](https://github.com/martianoff/gala/issues/1002) | User names captured by generated code (`std`, `panic`, `string`, …) | rejected program, scoping |
| [#1003](https://github.com/martianoff/gala/issues/1003) | Generated declarations collide with user code | rejected program, scoping |
| [#1004](https://github.com/martianoff/gala/issues/1004) | Sealed `Copy` with another variant's field; `Equal` compares inactive fields | wrong result, values |
| [#1005](https://github.com/martianoff/gala/issues/1005) | `==` on a `comparable` type parameter is Go identity | wrong result, values |
| [#1006](https://github.com/martianoff/gala/issues/1006) | Expected type not passed to literals and empty constructors | rejected program, typing |
| [#1007](https://github.com/martianoff/gala/issues/1007) | `Try.Map` does not catch panics; `Try` of a GALA error function | wrong result, std |
| [#1008](https://github.com/martianoff/gala/issues/1008) | Programs that pass GALA's checks but fail in `go build` (collection) | rejected program |

Seven of the thirteen are about **names** or **evaluation order**. Those are exactly the
properties a formal semantics makes precise, and the existing fuzzer cannot see them: its
generator never reuses a name across scopes, and never orders side effects against each
other.

## Architecture

```mermaid
flowchart LR
    SRC[GALA program] --> P[galop parser]
    P --> EXP[core exporter<br/>surface syntax → Core JSON]
    EXP --> SPEC[galaspec<br/>Lean reference interpreter]
    SRC --> TR[gala transpiler] --> GO[go build + run]
    SPEC --> V{compare<br/>stdout + outcome}
    GO --> V
    V -->|agree| OK[AGREE]
    V -->|differ| BAD[DISAGREE<br/>fails CI]
    SPEC -->|construct outside subset| UNS[UNSUPPORTED<br/>counted in coverage]
```

The only code both sides share is the parser. That parser is already fuzzed against the
ANTLR grammar. Everything after it is independent: the spec does its own name resolution,
desugaring and evaluation, and never sees the transformer's output.

### 1. Core JSON exporter (Go)

- **Package:** `internal/formal/coreexport`, a test-support library. It is not a `gala`
  subcommand, so the CLI does not grow.
- **Input:** the galop native tree of one or more files.
- **Output:** JSON for the *surface* syntax of the supported subset, with source positions.
- **It deliberately does not:**
  - resolve names;
  - fill in default arguments;
  - reorder named arguments;
  - desugar `match`.

  Those are the transpiler steps under test, and the spec redoes each of them itself.
- **Type annotations:** the analyzer's inferred types are attached only where meaning
  depends on a type: the width and kind of a numeric literal, and the type an untyped
  constant takes. The spec checks that each annotation is consistent with its own rules.
  This is a known trust point, listed under [What is trusted](#what-is-trusted).
- **Unsupported constructs:** a construct outside the subset is exported as
  `{"unsupported": "<construct>"}`, so the spec can name what is missing.
- **Versioning:** the schema is versioned (`"core": 1`). The Lean decoder rejects a
  version it doesn't know.

### 2. `galaspec`: the semantics in Lean

The semantics lives in a Lake project at `formal/`. Its
[README](../formal/README.md) says what exists today and how to build it. The planned
layout:

```
formal/
  lean-toolchain            pinned Lean version
  lakefile.toml             no Mathlib dependency at the start
  Gala.lean                 root module
  scripts/ProofCheck.lean   fails on sorry and non-standard axioms
  Gala/GoCore/*.lean        GoCore for whole programs (M4): the Go subset the transpiler emits
  GoCoreMain.lean           `gocore run prog.json` → stdout + outcome line
  Gala/Syntax.lean          surface AST (mirrors Core JSON)
  Gala/Json.lean            decoder, rejects unknown schema versions
  Gala/Scope.lean           name resolution: binders, shadowing, defaults
  Gala/Eval.lean            big-step semantics with fuel, outcomes below
  Gala/Std/*.lean           models of Option, Either, Try, Println formatting
  Gala/Main.lean            `galaspec run prog.json` → stdout + outcome line
  Gala/Theorems.lean        proofs about the semantics
  Gala/Fuel.lean            T1, fuel adequacy
  Gala/Statements.lean      the pinned statements of the theorems COVERAGE.md calls proved
  Gala/M5/*.lean            M5: the reference lowering into GoCore and its proofs
  COVERAGE.md               hand-written now, generated later; see "Coverage"
```

- **What evaluation produces:** printed output plus one outcome: `ok`, `panic <class>`, or
  `fuel`. `fuel` means the interpreter ran out of steps. Such a run is reported as
  inconclusive, never as agreement.
- **Errors are values:** an evaluation error is a result, not a crash. "No arm matched"
  becomes `panic match`, so it can be compared with the Go panic.
- **Executable and provable:** the evaluator is an ordinary Lean function. It runs fast
  enough to serve as an oracle, and theorems can be stated about it directly.
- **Precise where Go is loose:** where Go leaves something unspecified, the spec defines it
  (see [Decisions the spec forces](#decisions-the-spec-forces)).

### 3. Differential harness (Go, under Bazel)

- **Package:** `internal/formal/difftest`.
- **For each input program:**
  1. Export it to Core JSON and run `galaspec`.
  2. Transpile, build and run it with the machinery `FuzzPrograms` already uses.
  3. Compare stdout and outcome. Each comparison is one of four verdicts: `AGREE`,
     `DISAGREE`, `UNSUPPORTED` or `INCONCLUSIVE`. A run that stops `unsupported` after
     printing (galaspec's, gala2lean's or GoCore's) is `UNSUPPORTED` only when what it
     printed is a prefix of what Go printed, and `DISAGREE` otherwise, so a stop cannot
     hide an earlier wrong line. The check is skipped, and the stop is `UNSUPPORTED`,
     only where Go's output is missing or may be cut short: a rejected program, a
     time-out, a crash for lack of stack or memory, or a kill by a signal.
  4. From M4, for a program that compiles: export the Go it ran, with the Go of the GALA
     packages it imports, to GoCore JSON, run `gocore`, and compare it with `go run` of the
     same Go: stdout, and how it ends, a panic by the exact text Go prints. This is GoCore's
     own lane, with one more verdict, `RESOURCE`: a run Go aborted for lack of stack or
     memory, or that ran past its time limit, reported and never compared. A GoCore
     `DISAGREE` is a GoCore or exporter bug, never listed as a known disagreement: it fails
     the run until it is fixed or the construct is reported as unsupported.
     `//formal:gocore` comes in as `//formal:galaspec` does, or from `GALA_GOCORE_BIN`.
  5. From M6, for a program that compiles: the validator lane. The Go it ran, main and the
     GALA packages it imports (not Go's standard library), is exported to GoCore JSON and
     checked against the reference lowering
     of the program's Core JSON (`validate check`, see
     [M6](#m6-per-program-translation-validation)). `//formal:validate` comes in as
     `//formal:galaspec` does, or from `GALA_VALIDATE_BIN`.
- **Where `galaspec` comes from:** under `--config=formal`, `//formal:galaspec`, built with
  rules_lean, is a data dependency of the target. Without the config, the
  `GALA_SPEC_BIN` environment variable names one instead, e.g. a Lake-built galaspec
  (it also wins under the config). With neither, the target fails with a clear message.
  It never passes silently.
- **Plain `bazel test //...` stays Lean-free:** the target is tagged `manual`, it refers
  to `//formal:galaspec` only under `--config=formal`, and the formal CI job runs it
  explicitly.

```mermaid
flowchart TD
    D[DISAGREE] --> Q{Does the spec match<br/>docs/GALA.MD?}
    Q -->|yes| TB[transpiler bug:<br/>file issue + regression example]
    Q -->|no| SB[spec bug:<br/>fix the Lean definition]
    Q -->|docs silent| DEC[language decision:<br/>maintainer decides, then docs + spec]
```

### 4. Program sources

| Source | What it gives | Needs Lean |
|---|---|---|
| **Metamorphic: alpha-renaming.** Rename every local binder to hostile names (`obj`, `_tmp_1`, `std`, `panic`, `string`, `__p0`, and names of other binders in scope). Output must not change. | Catches #996, #997, #999, #1002, #1003 directly. | No |
| **Metamorphic: order tracing.** Wrap operands, named arguments, sub-patterns and guards in tracing calls. The trace must match left-to-right source order, and failed patterns must stop early. | Catches #998, #1000, #1001. | No |
| **`examples/*.gala` with `.out`.** Three-way comparison: spec, `.out` file, Go. | Spec conformance on 400+ real programs; finds `.out` files that enshrine bugs. | Yes |
| **`FuzzPrograms` generator.** Its hand-written model of expected output is replaced by `galaspec`. During the switch, all three are compared. | Endless random programs, with an oracle we can review. | Yes |

The two metamorphic generators are cheap and need no spec at all. They ship first. Their
correctness argument is also a theorem we plan to prove about the spec (T2): *renaming bound variables
does not change a program's meaning*. That ties the test to the proof.

### 5. Theorems: the road to an end-to-end proof

The goal is a proof, not a test, that a GALA program and the Go program the transpiler
emits for it mean the same thing: the same output and the same outcome. We get there in
milestones. Each one makes a claim that is true on its own, names what it still trusts,
and removes something from that list or widens the subset.

Three semantics are involved:

- **galaspec** (`Gala/Eval.lean`): what a GALA program means. It is the definition, so
  it is trusted by construction; it is checked against `docs/GALA.MD` by review and
  against Go by the differential run.
- **GoCore** (`formal/Gala/GoCore/*.lean`, from M4; M3's first fragment was retired at M5
  step 4d): a Lean semantics of the *subset of Go the transpiler emits* for
  the covered GALA subset. It is not a semantics of Go. That real Go behaves as GoCore
  says is an assumption, tested by running GoCore on the transpiler's output next to
  `go run` (a fourth oracle).
- **The transformer's actual output**, read back from the generated Go (`go/ast`) into
  GoCore syntax by a small exporter.

```mermaid
flowchart LR
    SRC[GALA program] --> P[galop parser]
    P --> CJ[Core JSON] --> GS[galaspec<br/>meaning of GALA]
    P --> TR[transformer<br/>not trusted] --> GOSRC[generated Go]
    GOSRC --> GX[Go AST exporter] --> GC[GoCore program]
    GC --> GCS[GoCore semantics<br/>meaning of the emitted Go]
    GS --- EQ{same output<br/>and outcome}
    GCS --- EQ
    GOSRC --> GOR[go build + run]
    GOR -. tested against .-> GCS
```

#### The theorems

These are the properties of the spec the milestones prove (T1–T7), with the bugs each
guards against. T1 is proved for all of galaspec (`run_fuel_adequate` in
`formal/Gala/Fuel.lean`), T2 for renamings of local binders (`run_alpha` in
`formal/Gala/AlphaProg.lean`, see M2), T3 given what each part does (`formal/Gala/Order.lean`, see M2),
and T4 for the defaults phase of a call (`bindDefaults_callerLocals` and
`defaultFrame_lookup`, see M2). M5's reference lowering, `match` included, is proved
against galaspec for the programs it lowers (`calls_correct` in `formal/Gala/M5/Call.lean`;
M3's earlier `match` model is retired, see M3);
[formal/COVERAGE.md](../formal/COVERAGE.md#what-is-proved) lists what is proved.

| # | Statement (informal) | Guards against | Milestone |
|---|---|---|---|
| T1 | **Fuel adequacy and monotonicity:** if a run with fuel `n` ends in anything but `fuel`, every run with more fuel ends the same way and prints the same output. (Plain determinism holds of any Lean function and says nothing.) | an `AGREE` or `DISAGREE` verdict that changes with more fuel | M1 |
| T2 | **Alpha-invariance:** a capture-avoiding renaming of bound variables does not change the output or the outcome (see M2 for the side conditions). | #996, #997, #999, #1002 | M2 |
| T3 | **Left-to-right**, stated on what a program does, not on the evaluator's definition: the output and effects of an operand list, a call (named arguments included), a compound assignment and a pattern are those of its parts, in source order. A failed sub-pattern stops the ones after it, and a failed `match` arm leaves only its guard's effects. | #996, #998, #1000, #1001 | M2 |
| T4 | **Default arguments** are evaluated in the callee's scope, with earlier parameters bound. | #999 | M2 |
| T5 | **Exhaustiveness:** a well-typed exhaustive match on a value built by a constructor never ends in `panic match`. Needs a typing judgment, which the spec does not have. | match lowering | not scheduled |
| T6 | **Equality:** `Equal` on sealed values is an equivalence that depends only on the active variant's fields. | #1004, #1005 | M7 |
| T7 | **Type soundness** for the subset: well-typed programs do not get stuck. Needs a typing judgment too. | typing bugs | not scheduled |

A theorem counts as **proved** only if it type-checks with no `sorry`, and
`#print axioms` lists only Lean's standard axioms (`propext`, `Quot.sound`,
`Classical.choice`). CI checks both. Its statement is pinned in
`formal/Gala/Statements.lean`.

#### The milestones

Throughout, galaspec's definitions and Lean's kernel are trusted. The "Also trusted"
column lists what each milestone's claim rests on beyond them.

| # | Milestone | Claim it lets us make | Also trusted | Size |
|---|---|---|---|---|
| M1 | Fuel adequacy (T1) | galaspec's answer for a program never depends on the fuel budget, except that too little fuel ends in `fuel` | nothing | 2–3 weeks |
| M2 | Alpha-invariance, left-to-right, defaults (T2–T4) | for the subset galaspec models (S1 plus lambdas, closures, named arguments and defaults), renaming bound variables apart never changes what galaspec says a program does, its effects happen in source order, and a default sees only the callee's earlier parameters | nothing | 6–8 weeks |
| M3 | Match lowering against galaspec | the scoped `match` lowering, into a first fragment of GoCore, is correct with respect to galaspec itself (not a separate toy semantics), for every S1 pattern form | that the lowering describes what the transformer emits; that the subject, guards and bodies are lowered correctly (M5); that the subject has the inferred static type (T7) | 3–4 weeks |
| M4 | GoCore and the Go AST exporter | for every S1 program in the corpus, GoCore run on the transformer's *actual* output agrees with galaspec and with `go run` (tested, not proved) | parser, interpolation splitter, analyzer annotations, both exporters, GoCore's fidelity to Go | 5–8 weeks |
| M5 | Reference lowering for all of S1 | a lowering from galaspec's syntax to GoCore, covering everything the transformer emits for S1, is proved to preserve meaning for every program it lowers (how many it lowers is reported) | that the lowering describes what the transformer emits; GoCore's models and `stdExcerpt` (see M5) | 6–9 weeks |
| M6 | Per-program translation validation | for each S1 program the validator accepts, every run of it that galaspec ends `ok` or in a panic is proved to have the same output and outcome as the Go the transformer emitted, run in GoCore | as M4, plus the validator's run (kernel or compiled Lean) | 8–12 weeks |
| M7 | Widening the subset | M6's claim for S2 (lambdas, defaults, named arguments, interpolation), then methods, `Option`/`Either`/`Try` and generics | as M6 | 2–4 weeks per construct family |

#### M1: fuel adequacy (an oracle we can trust)

- **Claim:** galaspec's result does not depend on the fuel budget once it is large
  enough; `fuel` only ever means "not enough fuel".
- **Statement:** for every program `p` and fuels `n ≤ m`, if `(run p n).1` is not
  `.fuel` then `run p m = run p n`. `run` passes the same number to `runM` as the
  recursion depth of `eval` and as its step count, so the lemma for each function of
  `eval`'s mutual block says: unless the smaller budget ran out, more depth and more
  steps give the same result and the same final state, except for the steps left.
- **What it gives:** an `AGREE` or `DISAGREE` verdict is about the program's meaning, not
  about the budget the harness chose. It says nothing about a run that ends in `fuel`:
  `INCONCLUSIVE` stays inconclusive, since more fuel might end it any way.
- **Status: done.** `run_fuel_adequate` in `formal/Gala/Fuel.lean`, pinned in
  `Statements.lean`, covers all of `run`: `eval`'s mutual block, `initGlobals` and
  `runM`. The code that cannot spend steps runs in a monad without them (`H` in
  `Eval.lean`), so it acts the same whatever the fuel by its type, the heap included;
  `tick` is the only code that spends steps; and `runIn`'s `return` handler is shown to
  pass `fuel` on, which catching needs.

#### M2: alpha-invariance, left-to-right and defaults

- **Claim:** for the subset galaspec models (S1 plus lambdas, closures, named arguments
  and defaults), renaming bound variables apart never changes galaspec's output or
  outcome; operands, arguments and sub-patterns take effect in source order; a default
  value sees only the callee's earlier parameters.
- **Statement (T2):** `run (rename σ p) n ≈ run p n`, where `≈` means the same output and
  the same outcome up to the text of `stuck` and `unsupported` messages (those name
  variables, so renaming changes them). `σ` renames each binder together with the
  occurrences it binds, and must be capture-avoiding: no occurrence ends up bound by a
  different binder, and no free name (a builtin such as `Println` included) ends up bound
  by one. Shadowing is allowed, so two binders in different scopes may get one
  name. In addition, galaspec's name resolution needs:
  - a binder is never renamed to `_`, which binds nothing;
  - a binder is never renamed to the name of a package-level declaration (function,
    `val`/`var`, struct or sealed case): pattern names count as mentions when
    galaspec orders package-level initialization (`mentions`), and a bare pattern name
    that names a case of the subject's type is a case test;
  - the renaming keeps every name capitalized exactly when it was: a capitalized
    pattern name with a binding in scope is a stable identifier (`classifyPatName`),
    so a lowercase binder renamed to a capitalized one could turn a later pattern
    binder into a comparison;
  - renaming a function's parameter renames the named arguments at its call sites too,
    since `bindArgs` resolves `name = value` by parameter name;
  - binders inside a struct or sealed case field's default value are not renamed, and such
    a default may not pass a named argument whose name the callee's parameter renaming
    changes (it is evaluated in each program's own declarations, so equal text is not
    enough);
  - only the shapes the parser produces are related: a declaration as a block statement,
    a named argument as a call's argument.

  Renaming top-level declarations consistently is a separate lemma, not proved.
- **What it gives:** a renaming the metamorphic generator makes that meets these
  conditions cannot change galaspec's answer (the generator is checked against them on
  generated programs, see T2 below, not proved to meet them). It gives a
  binder a hostile name (another binder's in scope, `std`, `panic`, …) only where every
  reference still resolves to its own binder, which is capture avoidance; M2 also checks
  its renamings against the remaining conditions above. A renaming that changes Go's
  output is then a transpiler bug, never a spec artefact.
- **T2: done** (`formal/Gala/AlphaProg.lean`). `run_alpha`: for programs related by
  `AlphaProgram` and every fuel, `run` gives exactly the same output and the same outcome
  up to the text of `unsupported` and `stuck`. `AlphaProgram` relates the declarations
  `run` sees in order (files and declarations correspond one to one) and states the
  conditions above; renamed binders are lowercase on both sides, which is stricter than
  keeping the capitalization. Not covered: renaming top-level declarations, binders inside
  a struct or case field's default, and shapes the parser does not produce. galaspec's
  `alpha` command runs a checker, `alphaCheck`, proved sound (`alphaCheck_sound`): a pair
  it accepts is related, so it runs the same way. A test runs the generator's renamings of
  local binders through it, on a fixed batch of generated programs
  (`internal/transpiler/fuzz/alpha_check_test.go`: `FuzzAlphaRenaming`'s generator with
  the top-level names kept), and checks it rejects a capturing renaming. So the
  generator's local renamings are tested against T2's conditions, not proved to meet them
  for every input; its renaming of top-level functions to builtin names is not covered by
  T2. Making galaspec's initialization order provable needed
  `mentions` to be total; it now expands each default value at most once per chain of
  defaults, which gives the same names, since a default is expanded in a scope fixed by
  its callee and slot (#1200).
- **T3: done** (`formal/Gala/Order.lean`): given what each part does, a compound does its
  parts in source order, for operand lists, `&&`/`||`, a call's arguments, compound
  assignment, sub-patterns and `match` arms (#996). `if`, blocks, declarations and calls of
  function values have no theorem.
  [formal/COVERAGE.md](../formal/COVERAGE.md#what-is-proved) states each one and what is
  not covered.
- **T4: done.** The defaults phase of a call (`bindDefaults`) does not read the caller's
  locals (`bindDefaults_callerLocals`), and the frame `defaultFrame` binds exactly the
  parameters it is given (`defaultFrame_lookup`). That `bindDefaults` gives it the earlier
  parameters, with the values the call gave them, is `bindDefaults`'s definition, not a
  theorem; so is that the written arguments come before the defaults, and an ordering
  claim is T3's.
  [formal/COVERAGE.md](../formal/COVERAGE.md#what-is-proved) states both in full.
- **Risk:** the renaming must commute with `resolve`, pattern classification, closures'
  captured scopes and default frames. A state relation (environments renamed, heap equal)
  carries the induction. Needs M1's lemmas.

#### M3: the match lowering against galaspec

- **Claim:** the scoped lowering of `match` (the transformer's shape: a temporary for the
  subject, an `Unapply` per arm, binders scoped to their arm, a panic at the end) is
  correct with respect to galaspec, for every S1 pattern form: nested, literal,
  wildcard, tuple and extractor patterns, bare case names, stable identifiers, and
  guards.
- **Statement:** a lowering `lowerMatch` from galaspec's syntax to a first fragment of
  GoCore, and `GoCore.geval (lowerMatch e) ≈ Spec.eval e` under an environment relation.
- **What it removed:** the earlier prototype, `MatchLowering.lean`, proved a match
  lowering correct against a separate toy source semantics that no theorem tied to
  galaspec. It is gone, with its theorems `compile_correct` and `program_correct`.
- **Status: was proved, now retired** (M5 step 4d, below). `lowerMatch_correct` proved,
  relative to the match's parts as T3 is (*given that the subject, guards and bodies are
  lowered correctly*), that the scoped lowering into the fragment was correct with
  respect to galaspec, as forward simulation from galaspec's values and panics, for every
  S1 pattern form and guards. `lowerMatch_instance` met its hypotheses on one match (the
  program of `examples/formal_match_witness.gala`), and `leaky_not_correct` restated #996
  against galaspec (10 against 6). Its stated gap was the subject's static type
  (`HasTy`), and it trusted that the lowering described what the transformer emits, up to
  the six normalizations listed under M6.
- **Retired at M5 step 4d.** `formal/Gala/MatchLower.lean` and its Go fragment
  `formal/Gala/GoCore.lean` are deleted, with the theorems above. Retiring them is right,
  not only allowed: M3's theorem was about an abstract sealed layout the transformer does
  not emit and assumed correctly lowered holes, while M6's validator checks the
  transformer's output against the flat layout, so M3's result could never enter the
  end-to-end chain; a second Go model would cost maintenance for no link in it. M5 step 4
  re-proves `match` on the flat layout for whole programs (`pats_correct`,
  `guardArm_sim`, `lits_sim`, `retMatch_sim`, through `calls_correct`), with no `Part`
  holes; the subject's type follows from the simulation given `Inv3` on the initial
  state, a hypothesis step 5 discharges, in place of `HasTy`. It covers fewer pattern
  forms: stable identifiers,
  tuples, nested and struct extractors, literal sub-patterns, guarded binders on base
  subjects, guarded catch-alls of sealed subjects and `==` on structs and sealed values
  are tested only until M5 lowers them ([formal/COVERAGE.md](../formal/COVERAGE.md)).
  #996 stays pinned: on its witness program galaspec gives `10` (`w996_spec_10`) and so
  does the lowering the CLI writes (`w996_gocore_10`). The leaky behaviour is kept as a
  test: the GoCore fixture `match_leaky`, a hand-written, simplified sketch of the leaky
  and the scoped binding (not the CLI's text), prints `6` and `10` under `go run`, and
  GoCore agrees.

#### M4: GoCore and the Go AST exporter

- **Claim (tested, not proved):** for each S1 program in the corpus, GoCore run on the
  transformer's actual output prints what galaspec prints and ends the same way, and
  prints what `go run` prints.
- **What is built:**
  - GoCore: int64 arithmetic with Go's wrapping, division and shift rules; `if`; blocks
    and `:=`; function calls; structs; the sealed parent struct with its variant tag;
    `Unapply` returning an `Option`; `panic`; package-level initialization; and `fmt`'s
    printing of the values S1 has.
  - An exporter from the generated Go's `go/ast` to GoCore JSON. Nothing is dropped; a
    construct outside GoCore is reported by GoCore when a run reaches it.
- **What it changes:** the link to the real transformer exists; until M6 it is tested.
- **Status: done (tested, not proved).** Here the S1 corpus is the examples galaspec runs
  to the end. On all 30 examples where galaspec agrees with `go run`, GoCore run on the
  transformer's output agrees with `go run` too, and GoCore disagrees with `go run` on no
  program. Widening GoCore beyond S1 is the GoCore track of
  the [Plan](#plan).
  - **The exporter is built:** `internal/formal/gocoreexport`. It is a syntax dump in
    which every Go construct has its own kind. Which of them GoCore runs is decided on
    the Lean side alone.
  - **GoCore for whole programs is built:** `formal/Gala/GoCore/*.lean`, in the namespace
    `Gala.GoCore.Full`, run by the `gocore` binary.
    - It runs the exported Go as Go: the program's sealed types, `Unapply`, `Equal` and
      `String` methods, and the standard library's generated Go (`Option`, `Immutable`,
      tuples).
    - Each construct cites the Go spec section it follows.
    - Its evaluator is total, by structural fuel.
    - Only `fmt` and the hand-written, reflective standard-library functions it names
      are models. A few files of Go's standard library (`errors.go`, `strconv/atoi.go`, `quote.go`, `isprint.go`,
      `unicode/utf8/utf8.go`, `slices/sort.go`, `zsortanyfunc.go`, `cmp/cmp.go`, `math/bits/bits.go`,
      `bits_tables.go`), which import only each other or packages fmt depends on whose own
      initialization does nothing, are not modelled at all: their own source, from the pinned
      toolchain, runs with the program (`gocoreexport.RunnableStdlib`). A name those files
      lack ends the run `unsupported`, never stuck. This is tested, not proved, by
      `TestPartialPackageUnsupported` on a call of `errors.Is`, on `errors.Is` as a
      function value, and on `bits.Div` reaching `divideError` of the omitted
      `bits_errors.go`, with the document built from the pinned toolchain at test time.
      Running only some of a package's files leaves its other initializers out, which is
      right for a package whose initialization prints nothing and cannot panic. So GoCore's
      list of such packages (`quietInitPackages`) holds galaspec's (`noOutputInitImports`)
      and also `cmp`, `math/bits` and `slices`. Its comment gives the evidence for those
      three. The spec runs none of their code and does not trust them.
    - Floats are IEEE 754, one rounding per operation to the type's width, with untyped
      constants exact; Lean's `Float` is opaque to its kernel, so float code is tested
      only, never proved (see [What is trusted](#what-is-trusted)).
    - Slices, arrays and variadic calls are Go's: slices share their underlying array,
      index and slice expressions panic with Go's text. What the spec leaves to the
      implementation, the capacity a growing `append` gives, is gc's, in a module of
      its own (`formal/Gala/GoCore/GcRuntime.lean`; see [What is trusted](#what-is-trusted)).
    - Maps of integer, string and boolean keys are Go's: shared by reference, nil maps
      read as empty and panic on a store, `fmt` prints them sorted by key as
      `internal/fmtsort` does. Go leaves the order of a `range` over a map unspecified, so
      GoCore never picks one. A range over a map of two or more entries ends the run
      `unsupported`, and so does one that adds a key while it ranges. gc builds a map
      literal by storing its constant entries first, then the others, which its order
      pass may move ahead of the statement. GoCore does not model that move, so it runs
      only literals whose entries are all constants. Other key types are unsupported too.
    - Types declared in a function body are Go's: each declaration is one type, however
      often it runs, named by where its name is written (the exporter's `namePos`, which
      `//line` directives do not move), and in a generic function one type per
      instantiation. A local type's name is in scope from its spec on and shadows outer
      names. GoCore prints it as Go does, without its site. A generic local type, which
      gc 1.25.5 accepts, is not modelled: the run stops `unsupported` at its declaration.
    - Type inference is a subset of Go's: every equation GoCore uses is one Go has, so
      when it binds every type parameter it reaches the type arguments Go does; where it
      cannot, the run stops `unsupported` (Go's joint step over a generic function
      argument and an untyped constant, constraint type inference through a core type
      or through methods). Tested, not proved.
  - **The differential lane is built** (see [Differential harness](#3-differential-harness-go-under-bazel)):
    every compiled program's Go runs through GoCore and is compared with `go run`. In the
    CI run that set the baselines, GoCore agrees with `go run` on 393 programs that
    compile (359 examples, 34 generated), and on 30 examples galaspec agrees with
    `go run` too. It stops `unsupported` on the rest, naming the construct, and none
    disagrees. Tested, not proved. Both counts are ratchets (`gocore_fidelity_agreeing`,
    `gocore_agreeing_examples`); the current numbers are in the "GoCore" part of
    [COVERAGE.md](../formal/COVERAGE.md#differential-testing).
  - **One GoCore semantics:** until M5 step 4d there were two, M3's fragment
    (`formal/Gala/GoCore.lean`, abstract sealed values and pattern primitives) and this
    one, with the flat layout. M5's reference lowering targets this one, and step 4d
    retired the fragment, as the toy match model was retired before it.
- **Risk:** the transformer emits incidental shapes (helper calls, immutability wrappers,
  generated `String` methods) that GoCore must cover; `fmt` is the largest single model.
  GoCore has no stack limit, while Go aborts a deep recursion with a fatal stack
  overflow: a run Go aborts for lack of stack or memory is outside every claim here, and
  the differential run reports such runs instead of comparing them.

#### M5: the reference lowering for all of S1

- **Claim:** a lowering `lower : Spec.Program → Option GoCore.Program` that produces the
  shapes the transformer emits (M4 shows which) preserves meaning for every S1 program
  it lowers. It is partial (see [the target](#the-target)); how much of S1 it lowers is
  reported, not assumed.
- **Statement:** for every S1 program `p` whose galaspec run ends `ok` or in a panic,
  `GoCore.run (lower p)` ends the same way with the same output, and a program that runs
  out of every fuel budget in one runs out in the other. It generalizes M3 from `match`
  to arithmetic, `if`, blocks, calls, structs, sealed values, package-level
  initialization and printing. [The statement](#the-statement) below makes this precise:
  GoCore's run without its depth cap, relative to `stdExcerpt`, for every operand order
  Go allows.
- **Risk:** printing and initialization order are the largest proofs; GoCore's `fmt`
  model has to be exact for the theorem to say anything about real output.
- **Status: in progress.** Step 2a is proved: call-free expressions
  (`expr_correct` in `formal/Gala/M5/Expr.lean`, with `eval_pure` in
  `formal/Gala/M5/SpecPure.lean`). From related states, galaspec's evaluation of a
  call-free expression the lowering accepts leaves the state the program sees as it was
  (it spends steps), and wherever it ends with a value or a panic, GoCore's evaluation of
  the lowering, at every depth from a bound on, gives a related value of the
  expression's kind or the same panic, leaving GoCore's state as it was. Nothing is
  claimed when galaspec runs out of fuel or stops `stuck` or `unsupported`.
  `expr_correct_instance` meets every hypothesis, on `x + 1`. It covers
  literals, locals, parentheses, unary `-` `+` `^` `!`, `+ - * / %` and comparisons on
  `int`s, the bitwise `& | ^ &^` on `int`s, `==` and `!=` on one kind, string `+`, the
  orderings `< <= > >=` on strings, `&&` and `||`. galaspec and GoCore both order
  strings by code point; that Go's byte order agrees on UTF-8 is GoCore's model, not
  proved, tested against `go run` on the strings of the GoCore fixture `string_order`.
  galaspec
  computes the bitwise operators through Lean's `Int64`, GoCore
  exactly and then reduced to `int`; core's `BitVec` lemmas show they agree
  (`formal/Gala/M5/Bits.lean`). Shifts `<<` and `>>` of a typed `int` by an `int` count
  are covered, counts of 64 or more and negative counts included; a shift of a literal
  is not lowered (Go gives an untyped constant shifted by a variable count the type
  its context would give it), nor is a negative constant count (Go does not compile
  it). The relation on `int`s requires a value in int64's range
  (`VRel`), so the theorems assume each local `int` is in range, as galaspec's always
  are. The lowering is type-directed, as
  the transformer is: without types, galaspec's `x == "a"` on an `int` is `false` where
  Go rejects the program. The run-time panics in this subset are an integer division by
  zero and a negative shift count, each with one text. The claim is proved for GoCore's
  order, left to right, which is galaspec's; where a division and a shift both fail, the
  first in that order decides on both sides. The fixtures `panic_order_divide` and
  `panic_order_shift` pin gc 1.25.5 to the same order on the shapes they test; that gc's
  order agrees in general (with its `&&`/`||` temporaries) is carried to M6.
  Step 2b is proved: `val`/`var`, `if` statements and blocks (`stmts_correct` and
  `block_correct` in `formal/Gala/M5/Stmt.lean`). A local `val x = e` or `var x = e`
  lowers to Go's `var x = e`, an `if` with block branches (an `else` a block or another
  `if`) to Go's `if`/`else if`, a block to Go's block, as the transformer emits them.
  From related states, wherever galaspec's run of a lowered statement list ends
  normally, GoCore's run of the lowering, at every depth from a bound on, ends normally
  in related states (galaspec's locals only extended, both sides' cells only added to);
  wherever galaspec's panics, GoCore's panics the same way, with equal outputs.
  `stmts_correct_instance` meets every hypothesis on a body GALA and Go accept, and
  `inst_gocore_ok` shows galaspec's run of it ends normally, so GoCore's does too. It is
  stated for GoCore's evaluator as it is. The order hypothesis step 3's theorem will take,
  `RunsStep2AsWritten`, is met by left to right and by GoCore's model of gc's order
  (`gc_runsStep2`, `leftToRight_runsStep2`; see [Evaluation order](#evaluation-order)).
  Assignments and expression statements are later steps.
  Step 3a is proved: direct calls and `return` (`calls_correct`, `body_correct` and
  `stmts3_correct` in `formal/Gala/M5/Call.lean`). A call is of a top-level function whose
  parameters and result are `int`, `bool` or `string`, with positional arguments, one for
  each parameter: a call that names an argument or leaves a defaulted one out is not
  lowered (later steps). A function `= e` lowers to `return e`, a block body to its
  statements and `return` of its last element, and `return e` to Go's `return`. `FunRel`
  says GoCore's package declares each function the lowering calls as the lowering of
  galaspec's. From related states, with no more galaspec steps than GoCore steps,
  wherever galaspec's run ends with a value, GoCore's run of the lowering ends with a
  related value, both states only gaining cells and GoCore's otherwise unchanged, and
  GoCore spends no more steps than galaspec: its one step per call is paid by galaspec's
  step at the call node. A panic is the same panic with equal outputs, a `return` the
  same value, and an expression never ends with a `return`. The claim is for every GoCore
  depth from `K * d` on, `d` galaspec's depth and `K` a constant of the program. A
  recursive call's GoCore depth is not bounded by the program's text, and each galaspec
  level costs GoCore at most `K` levels when `K` is at least 11 (an IIFE, step 3b, takes
  the most) and at least the depth of each call-free part. The lowering at `K` checks the
  second; a larger `K` lowers the same (`lowerC_mono`, `lowerBody_mono`), so `K` excludes
  no program. Nothing is claimed when galaspec runs out of fuel or depth or stops `stuck`
  or `unsupported`; GoCore never runs out at the depths claimed.
  `calls_correct_instance` meets every hypothesis on `inc(5)`, and `inc_gocore_ok` shows
  GoCore's run of it ends with a related value, galaspec's having been computed to end
  with `6`. The order result (`gc_runs3`) holds for bodies that fit the scope gc's
  rewrite gives them; step 3d's `lowerProg` checks that each lowered body fits (see
  [Evaluation order](#evaluation-order)).
  Step 3b is proved: `if` used as a value (the same theorems, the lowering widened). The
  transformer emits such an `if` as Go's function literal called at once (an IIFE),
  `func() T { if c { .. } else { .. } }()`, and the reference lowering does the same: each
  arm is a tail (`tailOf`), its statements and then `return` of its last value, an arm
  that is itself an `if` as `{ if .. }`; a function's last value that is an `if` is that
  tail directly, with no IIFE. Both arms have one kind, and the IIFE's value has its type,
  never an untyped constant. A `return` inside an arm is not lowered: GALA's leaves the
  function, Go's would leave only the literal (`retInArm_not_lowered`). A body that would declare
  a name twice in one Go scope is not lowered either: a block whose last element is a
  block (`nestedBlock_not_lowered`), or a `val` named as a parameter at the body's top
  (`paramShadow_not_lowered`): the lowering checks that no Go scope declares a name twice
  (`scopeOK`), which Go rejects and GoCore does not check, and refuses bodies that do. The
  check rejects a second `t` in one `if` arm and accepts one `t` in each of two arms
  (`scopeOK_redecl_in_arm`, `scopeOK_sibling_arms`). The statement
  lowering takes the kind `return` may have, none inside an IIFE. GoCore's IIFE adds a
  closure to the state and takes one step for the call, which galaspec's step at the `if`
  pays for. On five functions the lowering gives exactly the transpiler's Go
  (`formal/Gala/M5/IifeInst.lean`, each next to `gala transpile`'s output, compared
  as GoCore syntax with the exporter's; the fixture `iife_shapes` runs that Go against
  `go run`); `iife_gocore_ok` runs `(if (true) 1 else 2) + 3` to a typed `4`. `match`
  used as a value is step 4's.
  Step 3c is proved: the self-tail-call loop (the same theorems, now covering callees that
  loop). Where the transformer loops a function (its body an `if` used as a value, through
  nested `if`s, with a leaf that calls the function itself with an argument per
  parameter), it emits `for { .. }`: an `if` is `if c { .. } else { .. }`, the self-call
  leaf stores each argument in a temporary of its parameter's type (`var _tmp_1 T = ..`;
  where a parameter is named as that type, `state state`, the type cannot be spelled in the
  body and the temporary is `_tmp_1 := ..`, `hidK`; the lowering writes the same; one text
  difference is left: a parameter named as a base type, `int int`, the transformer renames
  `_gala_int` and types its temporary, where the lowering keeps the name and writes `:=`,
  M6's predeclared-names item), assigns the parameters from them at once and `continue`s,
  and any other leaf is `return` of its value. (A parameter
  the transformer carries, one that something in the iteration may keep, as
  `carryCaptured` decides, is instead redeclared at the top of each iteration from a
  carrier, which `lowerFun` does not model.) The reference
  lowering of a function, `lowerFun`, does the same where the transformer's gate fires,
  and nothing where the gate fires but its loop lowering does not apply (a named
  argument, an `if` in a step's argument, a parameter named as a temporary, ...): never
  the recursive lowering the transformer did not emit. Elsewhere it is step 3b's
  `lowerBody`. On `sw(a, b, n) = if (n == 0) a - b else sw(b, a, n - 1)` the lowering is
  exactly the transpiler's Go (`sw_lowerFun`; CI's drift check compares the pinned text
  with this commit's transformer, see `factQ_eq` under step 5a2), `sw_spec_ok` computes galaspec's run of
  `sw(1, 2, 2)` to end with `-1` after two iterations that swap the parameters (assigning
  them in place without the temporaries would give `0`), and `sw_gocore_ok` draws the
  conclusion for GoCore's loop; the fixture `tail_loop` runs that Go, a loop whose
  argument panics partway through included, against `go run`. **A tail loop is proved to
  agree for as many iterations as galaspec's depth allows**: each iteration is a galaspec
  call one level deeper, so the theorems speak of runs galaspec ends within its depth.
  That a galaspec run diverging at every depth is a GoCore run that never ends normally
  (the divergence theorem) is proved in step 3d, below. Of the 194 functions of `examples/` with
  signatures of the three kinds, 49 lower: 33 directly, 10 through step 3b and 6 as
  self-tail-call loops (step 3c). Before step 3c those 6 counted as step 3b's, lowered as
  recursion, which is not the Go the transpiler emits for them (`formal/COVERAGE.md`
  gives the reasons for the rest).
  Step 3d's first part is proved: GoCore's fuel adequacy, its M1. Every function of
  GoCore's evaluator, started with `k` more steps and at any larger depth, ends a run that
  does not run out of either the same way, in the same state, with `k` more steps left
  (`simAll`: one induction over the 71 functions of the mutual block that take a depth in
  `formal/Gala/GoCore/Eval.lean`; `tick` and `forLoop`'s bound on its iterations are the
  only readers of the steps, every handler of a `Stop` passes `fuel` on, and `recover`
  reads how many deferred-call frames are open, not the evaluator's depth). For a whole
  program, `runProgramAt_adequate`: a run that does not end in `fuel` ends the same way
  and prints the same output with any larger depth and fuel; `runProgram_adequate` is the
  same for `runProgram`, whose depth is the fuel capped. The same kind of induction shows
  that every state a run reaches from a state with as many cell types as cells has as
  many (`syncAll`), and so do package initialization and the run as a whole
  (`initPkg_sync`, `runProgramAt_sync`): `Inv3.sync` holds of `runProgram`'s states,
  which start empty.
  Lean's kernel does not evaluate a whole program's GoCore run (`buildCtx` builds hash
  maps keyed by strings, whose hash it does not compute), so these are pinned on step
  3c's run of `sw(1, 2, 2)` (`sw_gocore_more`, `sw_gocore_sync`); for concrete whole
  programs, `runProgramAt_adequate`'s hypothesis is discharged by step 5's instances.
  Step 3d's second part is proved: the lowering of a whole program. `lowerProg K ds`
  lowers every function of the lowered kinds into one package `main`, with the program's
  own signatures (`progSigs`); a function whose signature is of no lowered kind (`main`,
  one returning nothing) is skipped, and step 5 widens that to `main`. It refuses a
  program whose function names repeat, or whose declared functions are named as the
  lowering's constants and types (`true`, `false`, `int`, `bool`, `string`), `init` or a
  temporary, or whose lowered bodies are not `Body3`; and `lowerProg` checks that each
  body fits gc's scope (`fitsSs`, proved sound by `fitsSs_sound`) and refuses bodies that
  don't. For what it
  lowers, the context GoCore builds (`buildCtx`) meets every side condition of `FunRel`
  (`lowerProg_funRel`, through `buildPkg`'s tables, not a hand-built context), and gc's
  model leaves the program as written (`lowerProg_gc : Order.gc p = p`). The hand-built
  contexts of 3a and 3c are now what `buildCtx` gives (`sw_buildCtx`, `inc_buildCtx`), and
  their `FunRel` follows from `lowerProg_funRel`; `isEven` and `isOdd`, calling each other,
  meet it too (`evenOdd_funRel`, `evenOdd_gc`). Of the 93 example files with a function
  of the lowered kinds, `lowerProg` lowers 21 whole; the 72 others each have a function
  that does not lower yet (none is refused for its names or for a body that does not
  fit). `Inv3`'s hypothesis that no galaspec global is named after a lowered
  function stays a hypothesis, which step 5 discharges from the initial state.
  Step 3d's third part is proved: divergence. If galaspec diverges on a lowered
  expression (a call of a lowered function included), GoCore's run of the lowering never
  ends normally, at any depth or step budget (`calls_diverge`); whole programs come with
  step 5. It rests on a lower bound on GoCore's steps, proved beside the forward
  simulation: where galaspec ends with a value, it has spent at most `Q` times the steps
  GoCore spent, plus the expression's size (`calls_stutter`), for any `Q` larger than
  every function body's size (`KszOK`; `kszOf` computes one, the largest body's size plus
  one, `kszOf_ok`). GoCore takes a step per call and per loop iteration, and
  galaspec spends at most a body's size between two of them. So where galaspec, with
  `Q * (m + 1)` steps or more beyond the expression's size and its depth no smaller than
  its steps, runs out of fuel, GoCore given `m` steps runs out too (`calls_fuel`). That
  claim gives GoCore a smaller budget than the forward theorems allow, so a part
  galaspec finishes is related at a larger budget and brought back down by fuel adequacy
  (`simAll`): with fewer steps GoCore either runs out on that part or ends it the same
  way. GoCore therefore never stops `stuck` or `unsupported` where galaspec is still
  running. `calls_diverge` follows: with `n := kszOf ds * (m + 1) + esz e`, galaspec runs
  out at depth and budget `n`, so GoCore runs out with `m` steps at every depth from
  `K * n` on, and at a smaller depth too, since were it to end otherwise there, adequacy
  would end the run the same way at the larger depth. The relations of the forward
  theorems are unchanged; the bound and the fuel claim are their own statements. The
  instances: `spin(n) = if (false) 0 else spin(n)`, which the lowering loops (`loopGate`), diverges
  in galaspec at every budget (`spin_spec_diverges`), so GoCore's loop never ends normally
  (`spin_gocore_diverges`); on `sw(1, 2, 2)`, whose `kszOf` is 15 (`spin`'s is 7),
  galaspec's 31 steps mean GoCore spends at least 2 (`sw_gocore_steps`), and
  galaspec running out with 20 steps means GoCore runs out with none (`sw_gocore_fuel`;
  true by itself, since no call is made without a step: for `sw`, with `Q = 15`, `m = 0` is
  the only budget `calls_fuel` reaches, so it shows only that the hypotheses can be met).
  The bound is sound but loose: its factor is the largest body's size. A pinned
  non-tail instance (`f(n) = f(n) + 1`) is not given; recursion is covered by the theorem.
  Step 4a is proved: structs whose fields are `int`, `bool` or `string`. A local of a
  struct kind lowers to Go's identifier, a constructor `S(a, b)` to the transformer's
  `S{X: std.NewImmutable(a), N: b}` (a `val` field wrapped in `std.Immutable`), and a
  field read of a local, a call or a constructor to `x.F` for a `var` field and
  `x.F.Get()` for a `val` one. Values are related by `KV k`: step 3's `VRel` for a base
  kind (`kv_vrel`), field by field for a struct. The step-3 statements keep their shape and
  cover these, with signatures read through the program's struct table (`sigOf sg.st`; with
  no struct it is step 3's signature, `sigOf_noSt`), and they are strengthened: an
  expression that ends with a value spends at least one GoCore step fewer than galaspec
  (statements and bodies no more), and a body galaspec runs to a value is a step ahead
  (`body_strict`). `FunRel` gains the struct table's conditions (each struct declared in
  `main` as the transformer writes it, beside the standard library's excerpt) and the
  import of `std`; `Inv3` the import and, in its condition on package-level names, the
  structs. `lowerProg` now declares the structs, imports `std` and adds `stdExcerpt`
  (`Immutable`, `Get`, `NewImmutable`) when there is a struct, and `lowerProg_funRel`
  proves the new conditions for the program's table. GoCore's model of gc has no types:
  it counts a field read as reading state a call may change and as able to panic, so a
  field read before a call in one operand list is refused, and a value that reads one may
  give a type-dependent slot; the order bridge is `canon` up to slots (`canonS_eq`), which
  no trigger reads (`triggers_noSlots`), and stays exact for step 3's shapes (`canon_eq`).
  A precise model for fields of a local struct value would have lowered no further function
  of `examples/` at step 4a, so Hoist is unchanged (since step 4b1's nested fields, one
  function is refused for a field read before a call). A Go test keeps `stdExcerpt` equal to the `std` the
  CLI embeds. `mk` and `px` lower to the CLI's Go; `mk` with a `var` field read lowers as a
  whole program meeting `FunRel` with a table of two structs and gc's order (`tw_funRel`,
  `tw_gc`), and `mk` with `px`'s `val` field read likewise (`pt_lowerProg`, `pt_funRel`,
  `pt_gc`). Of `examples/`, 59 of the 241 functions of the lowered kinds
  lower (50 of 202 before), 9 of them with structs, and 27 of the 116 files with such a
  function lower whole (22 of 98 before).
  Step 4b1 (proved) takes struct fields of a struct type that is not recursive: the
  constructor wraps such a field in `std.NewImmutable` like any `val` field, and a read
  through it is `s.A.Get().X.Get()`; a read through a `var` field of a struct type
  (`s.B.Y.Get()`) is refused. It also brings in the program's step factor `S`: GoCore
  spends at most `S` steps for each of galaspec's (`go + 1 ≤ S * gal` for an expression,
  `go ≤ S * gal` for statements and bodies), so that a construct costing GoCore more than
  galaspec at its own node can be lowered. At `S = 1` the counts are step 4a's
  (`spent_one`, `spentN_one`), `calls_correct` and `body_strict` are restated in step 4a's
  words (`calls_correct_one`, `body_strict_one`), and every program lowered so far has
  `S = 1` (`progSigs_S`); `calls_fuel` and `calls_diverge` are unchanged. Of `examples/`,
  60 of the 246 functions of the lowered kinds lower, 10 of them with structs, and 27 of
  the 118 files with such a function lower whole.
  Step 4b1b (proved) takes sealed values whose case fields are `val`s of `int`, `bool` or
  `string`. A sealed value is the transformer's struct of its slots (each case field name
  once, as `std.Immutable[K]`) and `_variant`, the case's tag; the constructor `C(args)`
  is `C{}.Apply(args)`, and GoCore runs `Apply`'s body, one step for it and one per
  field's `std.NewImmutable` beyond the arguments (`applyCall_go`). That is more than
  galaspec's one step at the node, so a program with a sealed type of the table has step
  factor `S = 2` (`progS`); the lowering takes the constructor only when `2 ≤ S`, and it is
  monotone in `S` (`lowerC_monoS`, `lowerFun_monoS`); a program without one keeps `S = 1`
  (`progS_one`). A slot read `s.F` is `s.F.Get()`, the slot's zero value where the case
  lacks the field, as galaspec's `getField` reads it (`getField_sealed`). `lowerProg`
  declares each sealed type's struct, tag constants, case types and `Apply` methods as the
  transformer writes them (`shape_decls`); `Unapply` comes with step 4b2, and the other
  generated methods are left out, since no lowered function reaches them. The program of `mkCircle` and
  `circW` lowers whole (`shape_lowerProg`, `shape_funRel`, `shape_gc`). Refused: `match` (step
  4c), `==` of sealed values, a bare nullary case (lowered by the CLI since #1519, not yet by the lowering), recursive sealed types, case
  fields of other types, a slot name at two kinds, a program declaring methods, names the transformer rewrites (a case field named like a Go
  predeclared identifier, a type or case name holding `_`), and case
  fields named so that `Apply`'s parameter would shadow what its body reads (#1535 for
  the names whose CLI output does not build). Of `examples/`, 61 of the 280 functions of
  the lowered kinds lower, 1 of them with a sealed value; the gain is small, as expected:
  most of the 34 functions step 4b1b brings into the lowered kinds have a `match`, and 4b
  exists so that step 4c can lower them. 27 of the 133 files with a function of the
  lowered kinds lower whole.
  Step 4b2 (proved) adds each case's `Unapply`, which a `match` arm calls (step 4c).
  `lowerProg` declares it after the case's `Apply`, as the transformer writes it
  (`shape_decls` holds the CLI's text for `Shape`): for a case of no field `return
  v._variant == _T_C`; for one or two fields `if v._variant == _T_C { return
  std.Some[P]{}.Apply(..) }; return std.None[P]{}.Apply()`, `P` the field's type or the
  pair `std.Tuple[K1, K2]`. A program with a sealed type now also holds `std`'s `Option`,
  its tag constants, `Some` and `None` with their `Apply`, and `Tuple` (`stdExcerptS`,
  kept equal to the `std` the CLI embeds by `TestStdExcerpt`). `unapply_correct`:
  `C{}.Unapply(e)`, where `e`'s run gives the Go value of a galaspec value `sv` of the
  sealed type, returns `sv == C` for a case of no field, else `Some` of its field (or of
  the pair of its fields) when `sv` is of case `C` and `None` when not, exactly what
  galaspec's `matchPat` branches on for the extractor `C(..)`; it takes exactly
  `unapplyU` GoCore steps beyond `e`'s: 1 for a case of no field, 4 for one field and 7
  for two on a hit, 2 on a miss. `e` is any expression with its own run, as a nested
  extractor's subject is (`unapply_local` is the case of a local). `lowerProg_unapply`
  discharges its hypotheses for every case of a lowered program. Pinned on `Shape`
  (`shape_unapply_circle`, `_rect`, `_empty`, `_mismatch`, `_empty_miss`): `Circle(5)`
  gives `Some(5)` in 4 steps, `Rect(2, 3)` `Some(Tuple(2, 3))` in 7, `Empty()` `true`
  in 1, `Circle{}.Unapply` of `Rect(2, 3)` `None` in 2 and `Empty{}.Unapply` of
  `Circle(5)` `false` in 1. The instances hold for any context `lowerProg` builds for the
  `Shape` program (`shapeCtx_of_lowerProg`), so for the lowered program's (`shape_ctx`). galaspec's
  `matchPat` takes no step, so step 4c must account for these steps (the step factor or a
  charge elsewhere). Refused: a case of three fields or more (its `Unapply` builds
  `std.Tuple3` and on, which the excerpt does not copy; one sealed type of `examples/`)
  and two cases of one tag. `fitsAll` also checks each `Unapply` body and `std`'s
  `Some.Apply` and `None.Apply` against gc's scope.
  Of `examples/`, 61 of the 277
  functions of the lowered kinds lower, and 27 of the 132 files with such a function
  lower whole.
  Step 4c1 (proved) lowers a `match` at a tail (a function's last value, or an arm's)
  whose subject is a sealed value, with no guard, each arm's pattern a case's extractor
  `C(x, _, ..)` with binders or `_`, a bare nullary case, a catch-all `_` or a binder.
  The lowering writes the CLI's Go: `{ _subj := x; { arms } }`, and for an extractor arm
  `_tmp_a := C{}.Unapply(_subj)`, `_tmp_b := _tmp_a.IsDefined()`, `_tmp_c :=
  _tmp_a.Value.Get()`, `_ = _tmp_c`, a read of each binder's field into `_tmp_x` (the
  value itself for one field, `_tmp_c.Vj.Get()` for a pair), then `if _tmp_b { x :=
  _tmp_x; body } else { next arm }`; the catch-all is the last `else`, and with none the
  CLI's `panic(..)` (`area_lowerFun` checks the whole text on a three-arm `match`). The
  binders are bound only inside the arm's `if`, so a binder of an arm that misses never
  hides a name of a later arm: the scoping #996 got wrong. `pats_correct`: for an
  extractor arm, galaspec's `matchPat` gives the case's fields as bindings when the
  subject is of case `C` and no match otherwise, and GoCore's run of the arm's prefix
  leaves the test temporary holding exactly whether it matched and each binder's
  temporary the Go value of its field, in exactly `armCost` steps, at most 12
  (`armCost_le`: `Unapply` 1, 2, 4 or 7, and for a case with fields `IsDefined` 2,
  `Value.Get` 1 and a pair's two `Get`s), a miss included, whose field reads read
  `Option`'s zero. galaspec's `match`
  takes one step and `matchPat` none, so every arm tried before the one that matches is
  paid by the step factor: a program with a sealed type has `S = max 2 (12m + 1)`, `m`
  the most arms of any of its `match`es (`progS`), one factor for the whole program, so
  a large `match` loosens every function's bound (sound, loose). `calls_correct`,
  `body_correct` and the divergence theorems (`calls_stutter`, `calls_fuel`,
  `calls_diverge`) are re-proved with the `match` case, their statements unchanged;
  `FunRel` gains the facts on each case's `Unapply` (`StdOptOK`, `SealedOK`,
  `UnapplyOK`), which `lowerProg_funRel` proves from the lowering. The final `panic` is
  never run: the lowering requires the arms to cover every case (a catch-all, or an arm
  per case; GALA rejects a `match` that does not), and galaspec's run then always picks
  an arm, so GoCore always takes one too. The CLI's panic text says it fires on a zero
  value of a sealed type without a default case; lowered code never holds one, since a
  Go value related to a galaspec sealed value carries a real case's tag (`KV`). Methods
  cannot change what the lowered code does: galaspec does not run methods, a lowered
  function calls none of the program's, and the lowering emits calls only of `Apply`,
  `Unapply`, `IsDefined` and `Get`, whose declarations `lowerProg` writes (`std`'s
  excerpt gains `Option`'s `IsDefined` and the `isSome` its body calls, kept equal to the
  CLI's `std` by `TestStdExcerpt`); a program declaring methods stays refused, since a
  method renames a field of its name. The `std.Option` methods are read in gc's order like a local's
  field (`methodRecv`), and the `panic("..")` statement is accepted where `panic` is
  Go's builtin. A binder the arm's body never reads is not checked: GALA rejects such a
  program (an unused variable), so none reaches the lowering. Each `match` needs a depth
  `K` of at least `16m + 100` for its `m` arms (`matchK`). Pinned: `area` (a `Circle`, a `Rect` and a catch-all arm) lowers to the
  CLI's text with `S = 37`, and `pick(Circle(3), 7)` gives `10` in galaspec
  (`pick_spec_10`) and in GoCore (`pick_gocore_10`), where `pick` is a guard-free form of
  #996's program: a `Rect(r, _)` arm that misses, then `Circle(side) => side + r` reading
  the parameter `r = 7`. A leaky lowering binding `r` before the test would read the
  zero pair's `0` and give `3`. Both programs lower whole (`area_lowerProg`,
  `pick_lowerProg`). The CLI numbers the temporaries across the
  program; the lowering numbers each `match`'s
  from `_tmp_1`, a renaming M6 owes. Of `examples/`, 67 of the 277 functions of the
  lowered kinds lower (6 with a `match`), and 30 of the 132 files lower whole. Left for
  4c2, each counted in its own row: guards (16 functions), literal patterns (11, and 2
  with a literal sub-pattern, the same `if`-chain shape as guards), struct extractors
  (4), nested extractors (1), a `match` in a body that interpolates a string (11), a
  `match` inside an expression (2) and other patterns (12). Lifting the refusal of
  programs that declare methods was measured: 1 more function would lower but 1 fewer
  whole program, since the newly admitted sealed types sit in programs whose other
  functions do not lower yet, and galaspec's declarations would have to record methods,
  so it waits.
  Step 4c2a (proved) adds a guard on an extractor arm. The transformer writes it two
  ways (`scopeArmBindings`): when the guard reads none of the arm's binders, it joins the
  pattern's test, `if _tmp_b && g { body } else { next }`; when it reads one, the guard
  runs in a block of its own, `var _tmp_g bool`, `if _tmp_b { x := _tmp_x; _tmp_g = g }`,
  then `if _tmp_g { x := _tmp_x; body } else { next }`. Each block binds only the binders
  its statements refer to. The lowering takes the joined form for an arm with no binder,
  and the block form for an arm whose guard and body each read every binder (checked on
  the lowered Go, a selected field `p.r` being no read), where both blocks bind them all;
  other guarded arms are refused, those on a sealed parameter whose guard or body leaves a
  binder unread in their own row.
  The guard is a lowered `bool` expression run at the arm's depth: galaspec charges its
  steps and GoCore pays at most `S` per step, as for any lowered expression; the `var`,
  the `if`s, the assignment and the bindings are statements and cost GoCore no step, so
  `matchCost` is unchanged. A false guard drops its binders on both sides (galaspec's
  `popTo`, GoCore leaving the block) and keeps its effects, and the next arm's anchor
  moves along the guard's frames. Only an arm with no guard counts for coverage
  (`armsOK`), so the final `panic` stays unreachable and `PanicRel` is unchanged.
  `guardArm_sim` is the guarded arm's simulation (`guardArm_stut` and `guardArm_fuel`
  its bound and fuel claim); `calls_correct`, `body_correct` and the divergence theorems
  are re-proved, their statements unchanged. gc's order model takes a zero-value `var x T`
  (`T` no interface in scope). Pinned: #996's witness program (`area(s, r) = s match {
  case Circle(r) if r > 100 => r;
  case Circle(side) => side + r }`), lowers to the CLI's text (`w996_lowerFun`, `S =
  25`), and `area(Circle(3), 7)` gives `10` in galaspec (`w996_spec_10`) and in GoCore
  in the lowered program's context (`w996_lowerProg`, `w996_gocore_10`), where the leaky shape gives `6`
  under `go run` (the GoCore fixture `match_leaky`). A guard runs only after its pattern matched: on `gz(s, z) = s
  match { case Empty() if 1 / z == 0 => 1; case _ => 2 }`, `gz(Circle(3), 0)` gives `2`
  on both sides and neither panics (`gz_spec_2`, `gz_gocore_2`), since Go's `&&` in `if
  _tmp_1 && 1/z == 0` reads the test first. A lowered function cannot print, so the
  effect pinned is the division's panic. Of `examples/`, the counts are unchanged (67 of
  277 functions, 30 of 132 files): the corpus's guards sit on catch-alls of base
  subjects (4c2b), in bodies that interpolate, or on the one guarded extractor whose body
  does not read its binder, whose subject is not a sealed value. The `match` rows are
  re-sorted with guards last: literal patterns 16, literal sub-patterns 6, struct
  extractors 5, nested extractors 1, interpolation 13, a `match` inside an expression 2,
  a guarded catch-all 2, a guarded extractor on a sealed parameter with a binder its guard
  or body does not read 0, other patterns 14.
  Step 4c2b (proved) lowers a tail `match` on an `int`, `bool` or `string` subject
  (`lowerLits`), as the transformer chains its arms (`chainMatchClauses`): each arm but a
  last catch-all is a clause, a literal's `if _subj == lit { body }` (with a guard joined
  by `&&`, a literal binding nothing) or a guarded `_`'s `if true && g { body }`; the next
  clause hangs as `else if`, a last unguarded `_` or binder as the final `else { x :=
  _subj; body }`, and a `match` of only a catch-all is its body inline. Which `else` an
  arm gets follows the next arm's role (clause or default, `LitChain`), not the shape of
  the lowered statements, as the transformer keeps its clauses apart from its default
  body. (No default body the lowering takes is a single `if`, so the role and the shape
  agree on every lowered program; the role is what the transformer decides by.) When no arm reads
  the subject the transformer discards it, `_ = x`, still evaluating it, as galaspec
  does. A `bool` subject whose arms include unguarded `true` and `false` needs no
  catch-all; the CLI closes the chain with `panic("unreachable")`, which no run reaches
  (galaspec always finds an arm, `LCov`), so `PanicRel` is unchanged. The test
  `_subj == lit` is Go's `==` of the subject's cell and the literal's untyped constant
  (a negative `int` is `-` of its magnitude): it is `true` exactly when galaspec's
  `matchPat` matches (`litTest_go`, `matchPat_lit`). It makes no call, so a literal arm
  costs GoCore no step and `matchCost` is unchanged; a guard is a lowered expression, its
  steps paid as for any other. `lits_sim` is the arms' forward simulation and `lits_sf`
  their bound and fuel claim; `calls_correct`, `body_correct` and the divergence theorems
  are re-proved, statements unchanged. Refused, each in its own row: a guard on a binder
  (`case n if n < 0`: the CLI binds `n` in the body only where the body reads it, and the
  frame lemma for an unread binder is deferred), literal sub-patterns (none on the
  corpus would lower), and a guarded catch-all on a sealed subject (one on the corpus,
  which also compares sealed values, so none would lower).
  Pinned: `name`, `size` (a guarded `_`), `bl` (a `bool`'s two literals) and `pz` (no
  arm reads its subject `1 / z`) lower to the CLI's text (`*_lowerFun`); `pz(0, true)`
  panics with Go's division text on both sides, the discarded subject still evaluated
  (`pz_spec_panic`, `pz_gocore_panic`), and `pz(5, true)` gives `1` on both
  (`pz_spec_1`, `pz_gocore_1`), in the lowered program's context (`lit_lowerProg`); the test of a negative literal and of a string with a
  character outside ASCII is `true` and `false` where it should be (`litTest_neg`,
  `litTest_str`). Of `examples/`, 80 of the 277 functions of the lowered kinds lower
  (19 with a `match`), and 34 of the 132 files lower whole. The `match` rows: literal
  sub-patterns 6, struct extractors 5, nested extractors 1, interpolation 17, a `match`
  inside an expression 5, a guarded catch-all of a sealed parameter 1, a guarded binder
  of another subject 1,
  a guarded extractor with an unread binder 0, other patterns 14.
  Step 4c2c (proved) takes `return x match {..}`: the transformer writes it as the tail
  `match` itself, `{ _subj := x; .. }` with a `return` in each arm, and `lowerT` does the
  same where the `match`'s kind is the function's result. galaspec's `return` takes one
  step and returns the `match`'s value; a `return` or a panic inside an arm passes
  through it (`retMatch_sim`, and `retMatch_sf` for the bound and the fuel claim, from
  the tail `match`'s simulation one level down). Pinned: `describeEnv(key) { return key
  match { case "HOME" => "home directory"; case _ => "unknown" } }` (a two-arm reduction
  of the corpus's three-arm function) lowers to the CLI's text (`env_lowerFun`), and `describeEnv("HOME")` gives `"home directory"` on both
  sides (`env_spec_home`, `env_gocore_home`, in the lowered program's context, `env_lowerProg`). Of `examples/`, 81 of the 277 functions
  lower (20 with a `match`), 34 of the 132 files lower whole; the row of a `match`
  not at a tail is 4. Deferred, each counted: a `match` used as a value (the
  transformer's IIFE `func() T { _subj := x; .. }()`, 2 functions on the corpus, one of
  which also declares a `val` with a type; to be measured again once step 5 lifts printing and calls outside the
  lowering, which stop most such functions first), a `match` as a statement whose arms
  assign a `var` (a `func() { .. }()` of no result, 2), and a `val` with a declared type
  (`var s string = ..`, which `lowerS3` does not take: 2 functions past the signature
  check, one of which also uses a `match` as a value, the other calling outside the
  lowering).
  Of step 1, the uncapped run and the order parameter are in place: GoCore runs in
  gc's order of evaluation, and `runProgramAt` takes the order (see [Evaluation
  order](#evaluation-order)); fuel adequacy is step 3d's, above.
  The rest of the plan below is not proved yet.

##### The target

`lower` targets GoCore for whole programs (`Gala.GoCore.Full`), not M3's fragment. Its
result is a `Full.Program` of two packages: `main`, lowered from the source, and
`stdExcerpt`, a fixed Lean term holding only the declarations of the generated
`martianoff/gala/std` the lowered code reaches: `Immutable` with `NewImmutable` and
`Get`; `Option` with its `Value` field and `IsDefined`; `Some[T]{}.Apply` and
`None[T]{}.Apply`; the tuple types. They are copied from the exported Go, and a test
checks that each is exactly the declaration of the same name in the exported standard
library, as GoCore syntax. The theorems hold relative to `stdExcerpt`, and say so. The
real standard library has more declarations, and package-level variables of its own;
that adding them changes no run is not proved: M6 stopped at measuring it (step 4 under
[M6](#m6-per-program-translation-validation)), so the caveat stays.
GoCore's models are trusted as GoCore is: `fmt`, the five `libFuncs` (`FormatStruct`,
`Copy`, `Equal`, `EvalOperand`, `recoveredError`), `Immutable.Format` (hand-written in
`std/types.go`), through which `FormatStruct` prints a struct's `Immutable` fields, and
`(*panicError).Format`, through which a Try Failure's error prints.

`lower` is partial, `Spec.Program → Option Full.Program`, because some shapes need a
static type the source does not write (an `if` expression's result type, a local's
type in a function literal's signature). It computes those with a small S1 type
inference of its own and returns `none` where that fails. The theorems are about every
`p` with `lower p = some q`; how many programs that covers is reported, not assumed.

##### The shapes

Each is what the transformer emits for S1 today; the lowering emits it the same way, so
M6's validator has as few normalizations as possible to prove.

| Source | Lowered Go |
|---|---|
| `int`, `bool`, `string` literal | the Go literal (an untyped constant) |
| unary and binary operators, `&&`, `\|\|` | the same operator; `/` and `%` panic on zero with Go's runtime error |
| local `val x = e`, `var x = e` | `var x = e` |
| package-level `val g = e` | `var g = std.NewImmutable(e)`, read as `g.Get()` |
| package-level `var g = e` | `var g = e` |
| local `val (a, b) = e` | a `var` block: a temporary `__tuple_n = e`, then `a = __tuple_n.V1.Get()`, ... |
| tuple `(a, b)` | `std.Tuple[A, B]{V1: std.NewImmutable(a), V2: std.NewImmutable(b)}` |
| `if (c) a else b` as an expression | `func() T { if c { return a } else { return b } }()` |
| `if` statement, block | the Go `if`, the Go block |
| function, `= e` body | `func f(params) R { return e }`, except that an `if` or `match` body returns from each branch directly, in a block, with no function literal; a block body ends in `return` of its last expression |
| `= if (c) a else f(args)`, a direct self-tail call, with no type arguments or the function's own in order (`f[T](args)`) | a `for {}` loop that reassigns the parameters and `continue`s (`internal/transpiler/transformer/tco.go`); a parameter that something in the iteration may keep (as `carryCaptured` decides) is instead redeclared at the top of each iteration from a carrier variable, which the steps assign (`tco_rebind.go`) |
| `{ stmts; if (c) a else f(args) }`, a block body whose trailing if-expression makes such a call after leading statements | the same loop, its body the whole block: the leading statements run again in each iteration, and a parameter one of them may keep gets a variable per iteration too; a block with a `bind`, or a leading statement declaring a parameter's name, keeps the plain lowering |
| `= e match { case p => f(args) ... }`, or a block body ending in such a match, whose arms (or an `if` or `match` at an arm's tail, or the trailing expression of an arm's block) make such a call | the same loop, its body the match lowered as statements (`internal/transpiler/transformer/tco_match.go`): the subject, guards and pattern bindings are evaluated in each iteration, a terminal arm `return`s its value and a tail call is a step; a binding or local on the way to a step declaring a name the step uses, or a step left inside a function literal (an arm with a `use`), keeps the plain lowering |
| struct declaration | `type S struct { ... }`: a `val` field `f std.Immutable[T]`, a `var` field plain `T`; with its `Copy`, `Equal` and `String` methods |
| `S(a, b)` | `S{f: std.NewImmutable(a), g: b}` (`NewImmutable` on `val` fields only); `s.f` is `s.f.Get()` for a `val` field, `s.g` for a `var` one |
| sealed declaration | one struct holding each distinct field once: cases that declare a field of one name and type share its slot, and a name used with different types (or clashing with a method) gets a slot per case, prefixed with the case's name (`internal/transpiler/analyzer/field_method_names.go`); a field of the sealed type itself is a pointer `*T`; `_variant uint8` (case `i` is `i + 1`) with a `_T_C` constant per case; per case `C{}.Apply`, `C{}.Unapply` (a `bool` for a case without fields, an `Option` otherwise), `isC`/`IsC` and `NewTC`; and the type's `Copy`, `Equal` and `String` methods |
| `C(a)` of a sealed case | `C{}.Apply(a)`; `Apply` stores a recursive field as `&t` |
| `match` | M3's scoped shape on this layout: `_subj` once, per arm `C{}.Unapply(_subj)`, `IsDefined()`, `Value.Get()`, the binders' values in `_tmp_<binder>`, binders scoped to their branch, the guard in its own block, a final `panic` |
| `Println(a, b)`, `Print(a)` | `fmt.Println(a', b')`, `fmt.Print(a')` |
| an operand that reads storage a later operand's call could change | `std.EvalOperand(x)` (`internal/transpiler/transformer/eval_order.go`) |

##### The relations

- **Values.** `Enc ds cells v w`, a relation between a galaspec value and a GoCore value
  over GoCore's cells, typed as Go types them. It is a relation, not a function,
  because a recursive sealed field is a pointer to a cell. An `int` is `int`; a struct
  is the named struct, a `val` field `Immutable[T]{value: w}` and a `var` field `w`
  itself, with `Enc` of the field's value and `w`; a sealed value is the flat struct:
  the slots of its active case hold its fields (a recursive one a pointer to a cell
  holding it), every other slot Go's zero value of its type, `_variant` the case's
  tag. This replaces M3's
  abstract layout: M3's `Unapply` primitive becomes the
  generated `Unapply` body run in GoCore, and `unapply_correct` shows that body returns
  `Some` of exactly the active case's fields and `None` otherwise (`true` or `false` for a
  case without fields). With it, step 4c proves the `match` shapes M5 lowers against
  `Full` (`pats_correct` in place of M3's `lowerPat_correct`), and step 4d deleted the
  fragment (`formal/Gala/GoCore.lean`) with the M3 proofs that only it used.
- **States.** `R c g` between galaspec's `Core` and GoCore's `St`: the outputs are equal;
  every local galaspec binds is bound in GoCore's innermost-first scopes to a cell
  holding a value it encodes (a `var`'s through galaspec's heap); every package-level
  variable `x` is the cell `main.x`, holding a value `v` encodes, wrapped in `Immutable`
  for a `val`. GoCore's own temporaries (`_subj`, `_tmp_n`, `_tmp_<binder>`,
  `__tuple_n`) and the closures, types and defers of its
  state are unconstrained. The lowering names its temporaries apart from every name
  of the program, so no source program is excluded. The transformer does the same
  for the names in scope (a `match` inside a function that declares `_subj` gets
  `_subj2`); its names differ from the lowering's only by a renaming, which is M6's
  first normalization.
- **Outcomes.** `ok` matches `ok`. A galaspec panic matches a GoCore panic whose text
  has the same class; for `divide` the texts are also equal. The outputs are equal byte
  for byte. The class is a Lean function that mirrors the differential run's
  `panicClass` (`internal/formal/difftest/outcome.go`), and a test keeps the two equal on
  the texts S1 programs panic with: a mismatch would let the theorem and the
  differential run judge by different classifiers.

##### The statement

GoCore's `runProgram` caps its depth at the constant `maxDepth`, while galaspec bounds
its depth by the fuel alone, so a deep recursion galaspec finishes would be `fuel` in
GoCore for every budget, and the statement above would be false. The theorems are therefore stated for `runProgramAt ord q depth fuel`,
the same run without the cap (`runProgram q fuel` is `runProgramAt .gc q (min fuel maxDepth)
fuel`). The differential run uses the capped run, which can only turn an agreement into
`fuel` (inconclusive), never into another verdict; a run Go aborts for lack of stack is
outside every claim already. For every `p` and `q` with `lower p = some q`, relative to
`stdExcerpt` and for every operand order Go allows (see below):

1. **Forward.** If `Spec.run p n` ends `ok` or in a panic, there is an `m` such that
   `runProgramAt ord q m m` ends the same way, with the same output.
2. **Divergence.** If `Spec.run p n` ends in `fuel` for every `n`, then
   `runProgramAt ord q m m` ends in `fuel` for every `m`. Conversely, if the GoCore run is
   `fuel` for every `m`, galaspec never ends `ok` or in a panic (it may end `stuck` or
   `unsupported`, where nothing is claimed).

**The M5 statement**, proved for every program `lowerProgram` accepts; on the corpus
that is 6 programs, measured by CallCount; `tco_factorial` is pinned as an instance
(step 5a2, `formal/Gala/M5/Program.lean`; step 5b added interpolation):

```lean
theorem program_correct_gc {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q)
    (n : Nat) (hend : (Spec.run p n).1 = .ok ∨ ∃ c t, (Spec.run p n).1 = .panic c t) :
    ∀ m, (K + progS (Spec.collect (Spec.foldConstants p)).1) * n + 3 ≤ m →
      (runProgramAt .gc q m m).2 = (Spec.run p n).2 ∧ ProgOut (Spec.run p n).1 (runProgramAt .gc q m m).1

theorem program_diverge_gc {K : Nat} (hK : 11 ≤ K) {p : Spec.Program} {q : Program} (hq : lowerProgram K p = some q)
    (hdiv : ∀ n, (Spec.run p n).1 = .fuel) : ∀ m, (runProgramAt .gc q m m).1 = .fuel
```

- `lower` is `lowerProgram K`: `lowerProg`'s file (the functions of the lowered kinds, the
  structs and sealed types, the standard library's excerpt) with `main` as `lowerMain`
  lowers it and `import "fmt"` exactly where a lowered body calls `fmt` (`main`'s
  `Println`, an interpolation's `fmt.Sprintf`; `lowerProgram_fmt`). It refuses a package-level variable
  and any declaration outside the subset, an import included, so the theorems are about
  programs without package-level state. `K ≥ 11` is the lowering's constant: GoCore's
  depth per galaspec level, which also bounds what it takes (the depth of call-free
  expressions and struct literals; a `match` of `m` arms needs `16 * m + 100 ≤ K`).
- The forward `m` is explicit: every depth and fuel from `(K + S) * n + 3` on, `S` the
  program's step factor (`progS`, 1 without a sealed type). `ProgOut` says both runs end
  normally, or both panic with GoCore printing galaspec's message (a runtime panic).
  Nothing is claimed where galaspec stops `stuck` or `unsupported`.
- The order is gc's: `lowerProgram_gc` shows `Order.gc` leaves the lowered program as
  written. `program_correct` and `program_diverge` hold for every order that does
  (`ord q = q`, left to right too). The converse in item 2 is the contrapositive of the
  forward direction with fuel adequacy. It is stated here, not pinned as a theorem.
- What it rests on: GoCore's fidelity to `go run` is tested (the differential run), not
  proved. GoCore's model of `fmt` is trusted: `println_correct` shows it agrees with
  galaspec's `Println`, not with Go. That `lowerProgram` is what the transformer writes
  is M6. Each instance compares it with the transpiler's output: `factQ_eq` shows that
  `tco_factorial`'s lowered file is `factProgGo`, the transpiler's Go spelled out, and the
  CI drift check (`//internal/formal/difftest/pins`, with `formal/Validate.lean`)
  transpiles the example with the commit's transformer and fails unless its Go, exported
  to GoCore, is `factProgGo` (and the loop `sw_lowerFun` pins, the same way). A transformer
  change to the emitted text fails CI instead of leaving the pin stale. These two are the
  only texts it checks: the Go the other instances quote is not compared with the
  transformer's.
- The 6 programs `lowerProgram` accepts: `hex_literals`, `if_expression_block` (step 5b),
  `match_nested_subject_unread`, `tco_deep_sum`, `tco_factorial` and `tco_match_self_call`. 3 lower at
  `K = 11` (a `match` of `m` arms needs `16 * m + 100 ≤ K`, a format string of `n` characters `n + 9 ≤ K`).
  47 programs declare a package-level variable. Instances: `fact_program` (`tco_factorial`:
  GoCore's run, from depth and fuel 1443 on, ends normally printing `3628800`, from
  galaspec's run computed through ten iterations) and `spin_program_diverges` (a `main`
  calling a diverging `spin`: GoCore runs out of fuel at every depth and fuel).

The forward direction composes sub-runs, which needs GoCore's version of M1: a run that
does not run out of steps or depth gives the same result, with the extra budget left,
under any larger budget. It is proved first, for GoCore's whole mutual block, as M1 was
for galaspec's. The divergence direction is a counting argument on GoCore's steps, each
a call or a loop iteration: the source has no loops, but the emitted Go does. Between
two source calls galaspec spends at most `K` steps, `K` fixed by the program's size, and
each source call costs GoCore at least one step (its call, or an iteration of a
self-tail-call loop; the lowering's other calls, `Get`, `Apply`, the function literals,
only add steps); so, with `Q` that constant (`kszOf`) and the expression's size `esz e`,
galaspec ending in `fuel` with `Q * (m + 1) + esz e` steps forces
`runProgramAt ord q m m` to end in `fuel` too. That needs, besides, that the lowered program
does not stop `stuck` or `unsupported` in GoCore while galaspec is still running: every
part galaspec finishes, GoCore finishes the same way (the forward simulation), and fuel
adequacy carries that to GoCore's smaller budget (step 3d).

##### Evaluation order

Go's spec orders calls, method calls and receive operations among themselves, left to
right, and leaves every other operand unordered against them. GoCore's evaluator takes
every operand list left to right; gc does not: its order pass
(`cmd/compile/internal/walk/order.go`) evaluates calls, builtins (`len`, `append`, ...),
slice expressions, type assertions and `&&`/`||` at their place, and the other
operands (variables, fields, index expressions, arithmetic) after them. So `a + f()`,
with `f` changing `a`, reads the new `a` under gc. The transformer wraps such reads in
`std.EvalOperand` when GALA's left-to-right order needs them first.

- **Fidelity (M4), done.** A run takes the order as a parameter (`runProgramAt ord`, an
  `Order` being a rewrite of the program before it runs), and `runProgram` uses gc's:
  `Order.gc` in `formal/Gala/GoCore/Hoist.lean`, a gc 1.25.5 choice kept apart as
  `GcRuntime` keeps append growth, under the same version check. It rewrites a
  statement only where the two orders can be told apart: a late operand that a call
  could change, or that could panic, before an operand gc evaluates at its place that
  can change state, or a panicking late operand before such an operand that panics with
  another text. There it hoists those operands into temporaries as order.go does;
  every other statement is left as it is. That gc's order and left to right give the
  same outcome and output on the statements left alone is a lemma a later step owes
  (`untriggered_orders_agree`, carried to M6, since it needs a model of real gc's
  copying, which `Order.gc` does not have: step 2's statements are left alone by the
  rewrite, which is proved, but real gc still copies an `&&` or `||` in them into a
  temporary); the differential run tests it meanwhile.
  One choice of gc depends on static types GoCore's syntax does not carry: a value converted to an interface is copied early or
  read late by its type; the rewrite settles it from the declared types the syntax shows
  (a declared function's parameters, a composite literal's fields) where it can. Where
  it cannot and the difference could be observed, and where the rewrite needs a place
  for statements that the statement does not have (a `for` condition, a `switch` case, a
  package-level initializer), the run ends `unsupported`
  (`eval-order-*`), not guessed. The fixtures `eval_order` to `eval_order4` and `eval_order_call` pin it
  against `go run`.
- **The theorem.** Proved for gc's order alone, it would hold for that gc release only;
  a later gc may pick any order the spec allows. So M5's theorems are stated for the
  order parameter, constrained to the orders the spec allows; the harness runs gc's.
  `Order` itself is any rewrite of the program: the theorems carry the constraint as a
  hypothesis on `ord`, a predicate step 2 defines with the statements it covers, and
  show it holds of `Order.gc` and `Order.leftToRight`. Step 2's predicate,
  `RunsStep2AsWritten`, is narrower than "every order the spec allows": it admits the
  orders that run step 2's lowered function bodies without a shift as written, and
  constrains nothing else in the program. A shift can panic with another text than a
  division, so a statement with both can trigger gc's rewrite; bodies with a shift are
  covered for GoCore's evaluator; whether gc's model runs them as written is carried to
  step 3, whether real gc does to M6. Both of GoCore's orders meet it: left to right and GoCore's model
  of gc 1.25.5's order (`gc_runsStep2`, `leftToRight_runsStep2`). Real gc copies an `&&`
  or `||` into a temporary before the statement (order.go), which rewrites these bodies
  and is outside the predicate, although in them the copy cannot be observed (they
  change no state, and their only panic, an integer division by zero, has one text).
  That such full hoisting agrees with left to right is an obligation M6 carries (it needs
  a model of real gc's copying, which `Order.gc` does not have). No
  theorem takes the predicate as a hypothesis yet: tying a function body to a run of the
  program (`runProgramAt ord`) needs calls, and step 3's theorem will take it, widened
  to the whole program.
  Step 3a's predicate, `Body3` (`formal/Gala/M5/CallOrder.lean`), admits bodies with
  calls: no statement in which an operand that may panic (`/` or `%` by a non-literal, a
  shift by a non-literal count) precedes a call in the same operand list, a call's
  arguments being a list of their own. So `x / z + f(x)` and `g(x / z, f())` are out
  (gc calls first; the fixture `eval_order_call` pins it against `go run`: `f` prints
  before the division panics), and `f(x / z) + g()` is in. It is computed on `canon`,
  the events GoCore's model of gc reads in a scope the body fits, and `canon_eq` proves
  the two agree there: a scope fits when no name the body reads may be changed by a call
  and every name it calls is a call of a single-result function. `gc_runs3` shows
  `Order.gc` leaves in place every `Body3` body that fits the scope the rewrite gives it;
  `lowerProg` (step 3d) checks that each lowered body fits gc's scope (`fitsSs`, proved
  sound) and refuses bodies that don't, so `lowerProg_gc` shows gc's model leaves a lowered
  program as written. `ordProg_gc` meets it on a
  recursive `fact` and `fact(x) + 1`, in the scopes the rewrite really builds. Like step
  2's, this is about GoCore's model of gc, not real gc, which copies every call into a
  temporary; that full hoisting agrees with left to right is carried to M6, which needs
  a model of that copying.
  Step 3b widens `Body3` to IIFEs: the call of a function literal is a call like any
  other, so `x / z + func() int { .. }()` is out (the fixture `eval_order_iife` pins it:
  the literal's body prints before the division panics), and the IIFE's body is checked
  the same way, a level of its own, in the scope the rewrite gives it. `iifeProg_gc`
  meets `gc_runs3` on `pick`'s lowering, the transpiler's own Go. An IIFE body that
  changed a variable of the function around it would make that variable one a call may
  change, so the body would not fit; the lowering has no assignment, so no lowered body
  does this.
  Step 3c widens `Body3` to the loop's statements: `for { .. }` with no init, condition
  or post; `:=` and `=` with names on the left (so the right side is the top-level
  operand list, as gc's rewrite reads it), whose operands are checked like any other;
  and `continue`, which has no operands. A parameter the loop assigns is assigned outside
  every function literal, so no call can change it and the body still fits (on the corpus
  no lowered body is excluded this way).
  `swProg_gc` meets `gc_runs3` on `sw`'s loop, the transpiler's own Go.
  Then `EvalOperand` carries weight: without it, some allowed order breaks the theorem,
  which is how a #996-class bug shows. If the parameter proves too heavy, the theorems
  fall back to gc's order and say "for gc 1.25.5's operand order".

##### Steps

Each step is its own pull request with a theorem.

1. GoCore: the run without the depth cap (`runProgramAt`), gc's operand order with
   the order as a parameter, and fuel adequacy for `Full`'s mutual block.
2. Pure expressions, `val`/`var`, `if` and blocks, with no calls: the forward simulation
   for one function body.
3. Calls and recursion, the IIFE and self-tail-call loop shapes, and the divergence
   theorem. The counting argument above is proved beside the forward simulation, not as
   a separate backward lemma: a lower bound on GoCore's steps, its own statement
   (`calls_stutter`), and fuel adequacy compares GoCore's runs at different budgets.
   3a (direct calls and `return`), 3b (the IIFE) and 3c (the self-tail-call loop) are
   proved; 3d is GoCore's M1 and what 3a to 3c leave open, and is proved: fuel
   adequacy, that `Inv3.sync` (as many cell types as cells) holds of `runProgram`'s
   states, the whole-program lowering (`lowerProg`), whose context meets `FunRel` and
   whose bodies fit gc's scope, and the divergence theorem (`calls_diverge`): if galaspec
   diverges on a lowered expression, GoCore's run of the lowering never ends normally,
   at any depth or step budget. That full hoisting agrees with left to right is not
   3d's: it needs a model of real gc's copying of every call, and M6 leaves it outside
   coverage (bodies `Body3` refuses are never lowered).
4. Structs and sealed values on the flat layout; `match` re-proved against `Full`; the
   M3 fragment retired. Done (4a to 4d); what it defers is in the Plan.
5. Package-level initialization (galaspec's `mentions` order against GoCore's
   `varDeps` order: they agree on S1 programs, which has to be proved, not assumed) and
   printing (`fmt`'s `%v` of each S1 value through the generated `String` methods and
   `FormatStruct`, against galaspec's `Print`), then the theorems above for whole
   programs.

#### M6: per-program translation validation

- **Claim:** for each S1 program it accepts, the validator proves that the Go the
  transformer emitted, run in GoCore, means the same as the program: for every run that
  galaspec ends `ok` or in a panic, the same output and outcome, and divergence in one
  exactly when in the other.
- **Statement:** a checker `validate : Spec.Program → GoCore.Program → Bool` and one
  soundness theorem, proved once: if `validate p q = true` then `q` is equivalent to
  `lower p` in GoCore, so by M5, for every `n` where `(Spec.run p n).1` is `ok` or a
  panic, some `m` gives `GoCore.run q m ≈ Spec.run p n`, and the same in the other
  direction. Per program, `validate p q = true` is then evaluated, by the kernel
  (`decide`) where that is fast enough, or by compiled Lean, which then joins the
  trusted base and is named as such.
- **What it does not cover:** a run galaspec ends `stuck` or `unsupported`. `stuck` marks a
  program GALA's type checker should reject; ruling it out statically needs T7, which is
  not scheduled, so the claim is stated per run, not per program.
- **How the checker works:** it compares the emitted Go with `lower p` up to the renaming
  of temporaries and the normal forms of incidental shapes, so a transformer change that
  keeps the reference shapes needs no new proof, and one that breaks them is rejected
  with the construct named. Its soundness needs alpha-invariance of GoCore for
  temporaries and a correctness lemma for each normalization rule; both are part of
  M6's size.
- **The lowering's shapes fit gc's scope.** M5's `lowerProg` checks each lowered body
  against gc's scope (`fitsSs`); that every body the lowering produces passes, as a theorem
  about the lowering's shapes, is not proved, and it is false today: in
  `user_names_like_generated`, `area`'s parameter `panic` hides the builtin its `match`'s
  final `panic` calls, so `lowerProg` refuses that body. The counterexample stays while the
  lowering keeps predeclared names (step 5's renaming would remove it). The check runs per
  program, so no validated program depends on the theorem.
- **Real gc's order.** M5's order results are about GoCore's model of gc's order
  (`Order.gc`), which hoists only where its trigger fires. Real gc copies every call, and
  every `&&` or `||` operand, into a temporary before the statement. On the bodies the
  lowering accepts (`Body3`), that real gc runs them as `Order.gc` does is part of
  GoCore's fidelity to Go: trusted, and tested by the differential run. A body `Body3`
  refuses is never lowered, so no validated program has one: what gc's copying does there
  is outside M6's coverage, neither proved nor trusted. Proving full hoisting against left
  to right (`untriggered_orders_agree`, carried from M5 steps 2a to 3) would need a model
  of that copying, which GoCore does not have.
- **Step 2 (done): the validator and its CI lane.** `validate K p q`
  (`formal/Gala/M6/Validate.lean`) holds when `lowerProgram K p = some q'` and `q'` is `q`;
  `validate_correct` and `validate_diverge` are `program_correct_gc` and
  `program_diverge_gc` with `validate K p q = true` and `11 ≤ K` as the hypotheses, for the
  transpiler's own Go `q`. Equality is decided by `progEq` (`formal/Gala/M6/SynEq.lean`),
  a structural comparison by recursion over GoCore's syntax, proved sound (`progEq_sound`:
  `true` gives `q' = q`); its completeness is not proved, so a wrong `false` would only
  reject. It is alpha-sensitive: every name, temporaries included, must be the lowering's,
  so the renaming and normalization lemmas below are not used yet, and a program needing
  one is rejected. The `validate check` executable (`formal/Validate.lean`) reads the
  program's Core JSON and the GoCore JSON of the CLI's Go for it, finds the least `K` from
  11 to 200 at which `lowerProgram` accepts the program and decides `validate` there,
  reporting `K`: the theorems' fuel bound is `(K + progS) * n + 3` at that `K`. A program
  no `K` up to 200 lowers is reported as not lowered, apart from the rejections, and is
  never retried at a larger `K` once rejected. It rejects, each with its reason: Go whose
  main file's imports are not the lowering's (the GALA `std` included), Go with a package
  besides `main` or more than one file, and Go that is not the lowering. If the derived
  `==` calls the two equal where `progEq` does not, the lane fails (`incomplete`).
  `ValidateInst.lean` pins `progEq q q = true` on two instances, `tco_factorial`'s text
  validating at `K = 11`, and each rejection. The differential run
  (`//internal/formal/difftest/differential`) runs it on every program that compiles,
  on the Go and Core JSON this commit's CLI produces, and fails unless the validated
  programs are exactly `validated_programs` in `baseline.json`; its report lists each
  rejection and its reason. 5 programs validate, 4 examples and 1 generated program
  (`fuzzprograms/seed-014`, `K = 132`, a `match` of two arms): `if_expression_block` (`K = 20`: its
  interpolation's format string `doubled: %d` has 11 characters, and `lowerC` needs
  `n + 9 ≤ K`), `tco_deep_sum` and `tco_factorial` (`K = 11`, the theorems' least) and
  `tco_match_self_call` (`K = 116`: a `match` of `m` arms needs `K ≥ 16m + 100`,
  `matchK`, and its matches have one arm each);
  `match_nested_subject_unread` is rejected (the CLI's Go imports the GALA `std` and its
  generated `Copy`, `Equal` and `String` methods, which the lowering does not write).
  Step 3 adds `hex_literals` (below).
  **What a validated program's guarantee rests on:**
  1. GoCore's fidelity to Go, gc's order on the bodies the lowering accepts included:
     tested by the differential run, not proved.
  2. The Go AST exporter (`gocoreexport`), which reads the CLI's Go into GoCore, and its
     normalization: the main package gets path `main`, file `main.go` and is not partial,
     as the lowering writes them; the GALA packages the Go imports are exported with it, so
     that the validator rejects them rather than never seeing them.
  3. galaspec, against GALA's intended meaning (`docs/GALA.MD`), and the Core JSON
     exporter that gives it the program. A known gap in galaspec's fidelity: it does not
     enforce the prefix GALA reserves for generated names (`_gala_`, GALA-E0097), so it
     runs a program declaring such a name, which GALA rejects. No validated program
     declares one.
  4. The lane's inputs: the Go and the Core JSON are produced in CI from the same commit
     the theorems are checked at.
  5. The Lean compiler, the JSON readers of Core JSON and GoCore JSON, and the
     `validate` executable around `validate`: the check runs compiled, not in the kernel.

  Outside coverage, and not trusted: what real gc's copying does in a body `Body3`
  refuses (above); no validated program has one.
- **Step 3 (done): constant expressions in `main`'s declarations.** The CLI writes a
  constant expression as the source does (`var sum = 0x10 + 0x01`); galaspec folds it
  before a run and the lowering writes its value (`var sum = 17`). Go evaluates such an
  expression exactly, as an untyped constant, and so does GoCore. `validateFold K p q`
  (`formal/Gala/M6/FoldValidate.lean`) holds when `q` is `lowerProgram K p` except for
  `main`'s body, whose folded form (`foldSs`, `formal/Gala/M6/Fold.lean`) is the
  lowering's, and gc's order model leaves `q` as written (`Order.gc q = q`, checked, since
  M5's `lowerProgram_gc` covers only the lowering's own text). `validateFold_correct` and
  `validateFold_diverge` are `validate_correct` and `validate_diverge` for such a `q`, with
  `foldDepthOf q` more depth in the fuel bound (the height of the deepest folded
  expression). `validate check` decides `validateFold`; a program `validate` accepts, it
  accepts too (`fact_validatesFold`).
  - **Scope:** only `main`'s top-level statements of the form `var names = values`, one
    spec, no type, every value a constant integer expression: integer literals,
    parentheses, unary `- + ^` and the binary `+ - * / % & | ^ &^ << >>`. A constant
    expression anywhere else (a typed declaration, `:=`, an argument, a nested block,
    another function) stays as the CLI writes it, so the program is rejected.
  - **Exactness:** `cval` is the expression's value as GoCore computes it, over unbounded
    integers, never wrapped: `/` and `%` truncate toward zero, `>>` is arithmetic, `^x`
    is `-x - 1` (`FoldInst.lean` pins each against Go's value). It is undefined, so
    nothing is folded, for a division by zero, a negative shift count, a shift count above
    512, or an intermediate value of 512 bits or more. gc keeps at least that much
    precision for integer constants, as galaspec's folding assumes (`Exact.maxBits`), so
    no folded expression is one gc refuses for its size.
  - **Side condition, checked per value:** a folded value must fit `int`, the type an
    untyped integer constant takes in `var x = c`. `int` is 64 bits, in GoCore as in gc on
    the platforms the differential run uses: part of entry 1 below, not a new trust item.
    The check is `foldable`'s, not an inference from the CLI's Go having compiled: GoCore
    gives an untyped constant its default type without checking that it fits, so without
    it a value past `int` would run in GoCore where gc rejects the program (`2^63` is not
    folded, `-2^63` is: `foldable_2p63`, `foldable_neg2p63`).
  - **The proof** stays in the context GoCore builds for the CLI's Go `q`, not the
    lowering's: the two differ only in `main`'s body, which no lowered function reaches, so
    M5's context facts hold for `q` too (`program_setup_main`), and `main_correct` and
    `main_fuel` run the folded body there. `evalExpr_ctree`: GoCore evaluates a constant
    expression to its untyped value with no effect from its height on, and runs out of
    fuel below. `execStmts_fold_lit`: where the folded body does not run out of fuel at
    depth `d`, the CLI's body does exactly the same (result and state) at any depth from
    `d + foldDepth` on; `execStmts_fold_tree`: where the CLI's body does not run out of
    fuel, the folded one does the same at the same depth. The first gives the forward
    statement, the second divergence. The guarantee rests on the same five entries as
    step 2's.
  - **The lowering's own literals.** The lowering writes an integer literal as it is
    (`lowerLit`), and galaspec's run stops `unsupported` only at one it evaluates
    (`Spec.intLit`), so a literal outside `int` in code no run reaches would be lowered
    into Go gc rejects. `lowerProgram` refuses a program with an integer literal outside
    `[-2^63, 2^63)` anywhere, patterns and default values included (`litsOK`,
    `formal/Gala/M5/Program.lean`; `big_lowerProgram` pins a refusal, `litsE_pat` the
    bounds and a pattern). No program the lowering accepted before is refused.
  - 6 programs validate now: step 2's 5 and `hex_literals` (`K = 11`).
- **Step 4 (stopped at the measurement): the real `std`.** `match_nested_subject_unread`'s
  Go imports the GALA `std` and adds the generated `Copy`, `Equal` and `String` methods on
  `Box`. Validating it needs a proof that initializing the real `std`, as exported to
  GoCore, ends normally, prints nothing and changes no run of `main`. Measured on that
  export: 375 declarations (308 functions, 56 types, 11 value declarations: four constant
  declarations and seven variable declarations, whose initializers call `reflect.TypeFor`
  and `reflect.TypeOf`, declare `sync.Map`s and build a map literal), and no `init`
  function. GoCore initializes a package with the same depth and step budget as `main`
  (`runProgramAt`), allocating cells and writing globals, so `std`'s initialization is not
  the no-op M5's `initPkg_nop` covers. GoCore has no model of `reflect.TypeFor`,
  `reflect.TypeOf` or `sync.Map`: those initializers are poisoned, not run, which is
  correct only under the `quietInitPackages` assumption (see [What is
  trusted](#what-is-trusted)). Deciding the initialization by evaluation in Lean's kernel
  is infeasible at this size, and a symbolic proof is last-percent work, so the step stops
  at the measurement:
  - `match_nested_subject_unread` stays rejected: the CLI's Go has packages besides
    `main` (the GALA `std` and `go_builtins`), and the generated methods, which the
    lowering does not write.
  - The `stdExcerpt` caveat stays. M5's theorems for a program with a struct or a sealed
    type hold relative to `stdExcerpt`, not the real `std`. It does not reach a validated
    program: the validator accepts only Go whose one package is `main`, so no validated
    program imports `std`. It would apply again to any future validation of Go that does.
  - Trigger to revisit: a GoCore model of `reflect.TypeFor`, `reflect.TypeOf` and
    `sync.Map`.
- **Status: M6's exit criterion is not met.** M6 is done when every program of the corpus
  `lowerProgram` accepts (6 of them) validates on the CLI's real Go in CI. 5 of the 6 do
  (`hex_literals`, `if_expression_block`, `tco_deep_sum`, `tco_factorial`,
  `tco_match_self_call`), with 1 generated program (`fuzzprograms/seed-014`): 6 validated
  programs in all. `match_nested_subject_unread` is rejected, for the reason and with the
  trigger in step 4.
- **Step 5 (measured, deferred): the lowering's text where the CLI's differs.** Compared
  function by function with the CLI's Go for `examples/` (640 files; 122 lowered
  functions: 106 written as the CLI writes them, 8 equal after numbering `_tmp_N` per
  function, 8 different), the remaining text differences gain functions but no program:
  M6's claim is per program, and a function whose text is the CLI's validates nothing
  unless its whole program does. Each is deferred, and each has the same trigger: a corpus
  program whose only remaining obstacle is that item.
  - Program-wide `_tmp_N` numbering in the lowering (the CLI numbers temporaries across
    the program; the lowering numbers each `match` and loop step from `_tmp_1`): +8
    functions, 0 programs, 1 pull request or more (a counter threaded through the
    lowering and every theorem about it).
  - The `if` chain's shape (the CLI writes `else if` and drops the condition's
    parentheses and the enclosing block): +3 functions, 0 programs, about a third of a
    pull request.
  - Locals named as a Go predeclared identifier or `std`, renamed as the CLI does
    (`len` becomes `_gala_len`): +3 functions, 0 programs, about 1 pull request (the
    relation between galaspec's and GoCore's locals over a renaming). It would also
    remove the counterexample to "the lowering's shapes fit gc's scope" above.
  - A constant expression outside step 3's scope (`constant_expressions`' `four`): +1
    function, 0 programs.

  M6 closes here, with its exit criterion not met: 6 validated programs (5 of the
  corpus's 6 and `fuzzprograms/seed-014`), `match_nested_subject_unread` rejected, and
  the deferrals above and in step 4.
- **Normalizations M3 left to prove.** M3's model of `match` (retired at M5 step 4d)
  differed from what the transformer emits in six deliberate ways. M5's lowering writes
  the CLI's text for the `match` shapes it covers (checked by `rfl` against the CLI's
  output on its instances), so for those shapes the six do not arise; each comes back as
  a normalization lemma M6 has to prove, against the transformer's actual code, for any
  pattern form M5 does not lower. They are where #996- and #998-class bugs would hide.
  1. *Temporaries inlined and renamed.* The transformer names an arm's intermediate
     results (`_tmp_1 := C{}.Unapply(_subj)`, `_tmp_2 := _tmp_1.IsDefined()`), keeps some
     of them alive with `_ = _tmp_3`, adds copies (`_tmp_y := _tmp_3`), and calls the
     subject `_subj`; M3 writes the expressions inline and numbers its temporaries.
  2. *Nested extractors evaluated eagerly.* The transformer runs a nested extractor's
     statements under the conditions before it (`if ok { ... }`, with `var` hoists); M3
     runs them unconditionally. This is valid only because generated extractors are pure
     and total; a user-defined `Unapply` (the #998 class) is outside it.
  3. *All pattern variables rebound.* The transformer binds, in a branch, only the pattern
     variables that branch reads (Go rejects unused variables); M3 binds all of them.
  4. *The general guard form.* When a guard reads no pattern variable, the transformer
     emits `if cond && guard`; M3 always evaluates the guard in a block of its own into a
     flag. The transformer decides this with a syntactic check ("the guard reads no
     binder"); if that check got scoping wrong it would be a #996 bug, so M6 must prove the
     rule against the real check.
  5. *A function literal or a direct return.* In a function's tail position the transformer
     returns from the function directly; M3 always uses a function literal called at once.
  6. *The final panic.* When no arm matches, M3 panics with class `match`, as galaspec
     does. The transformer ends an exhaustive match with another panic
     (`panic("unreachable")`, or a message naming a sealed type's zero value), whose class
     differs. That branch is unreachable only if the match is exhaustive for the subject's
     value, so this lemma needs T5 (exhaustiveness) or a check that the program's matches
     are exhaustive.
- **Normalizations M5 adds.**
  1. *Temporary renaming (program-wide numbering vs per-step).* The transformer
     numbers a self-tail-call loop's temporaries across the program (`_tmp_5`, `_tmp_6`
     in the program's third loop, and on through each later step of the same loop); M5's
     lowering numbers each step's from `_tmp_1` (step 3c). Measured and deferred at
     step 5, as is the same numbering of `match` temporaries.
  2. *Typed loop temporaries.* The transformer types its tail-call temporaries
     (`var _tmp_1 int = n - 1`), and since M6's first step the lowering writes the same
     form, so this needs no lemma.
  3. *An embedded string literal as text (step 5b).* Core marks an interpolation's
     literal run and an embedded string literal (`s"a${"b"}c"`) the same way, a string
     literal part, so M5's lowering writes `"b"` into the format string as text (`%`
     doubled), while the transformer writes `%s` with `"b"` as an argument. Both print the
     same text; the lemma is that `fmt.Sprintf` reads `%s` of a string constant as the
     string. Marking embedded literals apart in the Core export would remove it instead.
- **What it removes:** the transformer from the trusted base, for each validated program.
- **Risk:** the transformer's output must be normalized before comparison; a validator
  that is too strict rejects correct output and stalls coverage.

#### M7 and later: widening

Each family of constructs extends galaspec, GoCore, the reference lowering and the
validator together: S2 first (closures capture by reference, so GoCore needs heap cells),
then methods and the generated `Copy`/`Equal`/`String` (with T6), `Option`/`Either`/`Try`,
and erased generics. A verified lowering, the transformer replaced by Lean code proved
correct, is not planned: per-program validation gives the same guarantee for the
programs it accepts, without rewriting the transformer. T5 and T7 need a typing judgment
for the subset, which none of M1–M6 requires; they are scheduled only if the validator
comes to need typing facts.

M7's steps so far:
- **Octal literals with a leading zero (an exporter fix).** The Core exporter used to
  refuse `0644`, which GALA reads as octal, as Go does. It now exports the literal as
  written (Core JSON version 12), and galaspec's reader (`Json.parseIntLit`) takes a
  leading zero as base 8. A leading zero followed by an `8` or `9` (`0129`), which the
  transpiler rejects, stays unsupported. The exporter's tests check each accepted text's
  value with `go/constant`, and `GalaTests.lean` pins galaspec's reading of the same
  texts. `octal_binary_literals` validates on the CLI's Go (`K = 11`): 7 validated
  programs.
- **Named arguments and constant defaults, resolved to positions.** The reference
  lowering puts a call's arguments in parameter order and fills the parameters it leaves
  out with their defaults (`resolveArgs`, `formal/Gala/M5/Resolve.lean`), when the
  callee is a top-level function no local shadows. It does so in two shapes only. In
  shape A every argument is positional, and the parameters left out at the end have
  literal defaults. In shape B every written argument is a literal, in any order and by
  name or position, and every parameter left out has a literal default. Constant folding
  has already turned constant defaults such as `-1` or `1 + 2` into literals. A literal
  can neither panic nor print, so evaluating the arguments in parameter order instead of
  galaspec's written order changes nothing. `funcArgs_resolve` proves this: galaspec's
  `funcArgs` on the call's arguments and `evalList` on the resolved ones end alike, or
  both run out of fuel (`AgreeF`). A default costs galaspec one step and GoCore none, so
  `KszOK` charges each function's defaults to `Q`. The fuel half of `call_sf` covers
  galaspec running out on a default literal: either GoCore has already run out on the
  written arguments, or the claim's bound with the stutter bound on the written
  arguments leaves galaspec more steps than the defaults take. The lowering refuses any
  call whose arguments galaspec's `argSlots` rejects (a parameter named twice, an
  unknown name, a positional argument after a named one, too many arguments), a call
  that leaves out a parameter with no default, and a named argument to a local of the
  callee's name. These are pinned in `ResolveInst.lean`, including the refused
  `divide(divisor = show(4), dividend = show(20))`. `named_args` (`K = 24`) and
  `default_params` (`K = 17`) validate: 9 validated programs.
  Deferred: named arguments that are not literals and are given out of order. The CLI
  evaluates them in the written order through an IIFE with temporaries, and galaspec
  agrees. The lowering will build the same IIFE when a validated program first needs it.
- **The std route, step 1: initializing the packages besides `main` is checked.** A
  program whose Go imports the GALA `std` runs the initialization of `std`, `go_builtins`
  and Go's `errors` before `main`. The validator accepts no other package besides main
  (`initPackages`, `formal/Gala/M6/InitCheck.lean`), and its lane exports a program as the
  GoCore lane does, with the runnable files of Go's standard library it imports
  (`gocoreexport.AddStdlib`). `initCheck q d f` runs GoCore's initialization loop
  (`initLoop`, which `runProgramAt` itself calls before `main`) at depth `d` with `f` steps, and accepts it when
  it ends `ok`, has printed nothing, leaves no deferred call, `recover` or printing
  pending, and has made only those packages' variables. Every cell it made is fresh: the
  run starts with none. `initCheck_sound` proves, from GoCore's fuel adequacy, that the
  loop at any larger depth and step budget ends `ok` in the same state, with only more
  steps left. `initCheck_cells` adds that every cell, global and map is the same,
  poisoned ones included. A variable whose initializer GoCore does not model is poisoned
  by `initPkg`'s handler of `unsupported`, which `fuel` never reaches, so the poison is
  the same at every larger budget. That is proved, not inferred from one run. `validate`
  runs the check compiled, at the least depth `D` and steps `S` it finds, and its verdict
  prints them. On the real `std` (`match_nested_subject_unread`): `D = 15`, `S = 1`,
  8 globals (`errors.ErrUnsupported` and 7 of `std`'s), 10 cells and 1 map, in 0.15 s for
  the whole `validate check`. `InitCheckInst.lean` pins the check on small programs: a
  poisoned `std` variable accepted, with the same poison at a larger budget, and refusals
  of initialization that prints, panics, stops `unsupported` outside a quiet package or
  makes a variable of `main`. Lean's kernel does not evaluate `buildCtx`, so these are
  `#guard`s of the compiled evaluator.
  Six of `std`'s seven variables are poisoned (their initializers call `reflect` or
  declare a `sync.Map`). There GoCore's state after initialization differs from Go's,
  which runs those initializers. Step 2 shows this is harmless: `validateStd_correct` is
  proved from every start state that meets `Inv3`, so no validated run depends on a
  global's value. A widening that lets lowered code read a variable of `std` has to
  re-establish that, and in practice the simulation would no longer go through. `errors` is Go's
  standard library run by GoCore, so it rests on GoCore's fidelity to Go, as every other
  Go code GoCore runs. The stdlib export in the validator lane is the Go AST exporter's,
  already trusted. No new assumption: `quietInitPackages` is unchanged.
- **The std route, step 2: `main` runs from the initialized state**
  (`formal/Gala/M6/StdRoute.lean`). M5's simulation of `main` (`main_correct`,
  `main_fuel`) holds for every context that meets `FunRel` and every state that meets
  `Inv3`. So it applies to the transpiler's own program `q` directly, in the context
  `buildCtx (Order.gc q)` its run reads, from the state its initialization ends in. No
  frame lemma between two GoCore runs is needed. The rest of the real program (every
  other declaration and method of `std`, `go_builtins` and `errors`, and their
  variables, poisoned or not) gives just another context that meets the hypotheses.
  - `runProgramAt_init`: a run of `q` is `initRun q d f`, then `main`, called from the
    state that loop ends in, the state `initCheck` examined.
  - `init_end`: from `initCheck_sound`, at depth `d ≥ D` with `f ≥ S` steps that state is
    the accepted one with `f - S` more steps. Nothing has been printed and no deferred
    call is pending (`footOK`). Cells and types are in step (`initLoop_sync`).
  - `stdRoute lq q` is decided on `Order.gc q`, the program the run reads:
    - its first package is `main`, equal to the lowering's `main` and read with the
      same import names (`mainEqb`, `buildPkg_names`);
    - no package is `fmt`;
    - its `std` holds the excerpt (`stdOptOKb`).
  - `funRel_tr`: `FunRel` carries over from the lowering's context to that one.
  - `validateStd K D S p q`: the lowering at `K` meets `stdRoute` against `q`, and
    `initCheck q D S` accepts.

  `validateStd_correct` and `validateStd_diverge` are M5's statements for `q` itself,
  at every depth and fuel `m ≥ max(D, (K + progS) * n + 3 + S)`: M6's bound, with the
  initialization's steps added and its depth as a floor. `validate check` decides
  `validateStd` at the least `D` and the `S` it finds (`validateStd_of`: with the
  lowering and initialization it already has, only `stdRoute` is left), and prints
  `validated K=<k>: init D=<d> S=<s>`.

  Every hypothesis the simulation uses is decided by the validator on `Order.gc q`:

  | Hypothesis | Where it is used | Decided by, and its soundness lemma |
  |---|---|---|
  | `MainOK`, `StructOK`, `SealedOK`, `CaseOK`, `UnapplyOK`, `KindOK`, `FieldsOK`, `FunRel.pkg`, `.std`, `.fmt` imports, `Predeclared` (`true`, `false` not declared in `main`) | facts of package `main` only | `mainEqb`: `main` equal to the lowering's (`mainEqb_sound`, `buildPkg_names`), then `funRel_tr` from `progOf_funRel` |
  | `StdOK`, `StdOptOK`: `Immutable`, `NewImmutable`, `Immutable.Get`, `Option`, `Some`, `None`, `Tuple`, the tag constants, `Apply`, `isSome`, `IsDefined`, each in the file the package's table gives | the excerpt's bodies | `stdOptOKb` (`stdOptOKb_sound`), comparing with `SynEq`'s sound equalities |
  | No `uint8` and no `bool` declared by `std` (negative) | `std`'s `uint8` tag and `bool` results resolve to Go's | `stdOptOKb` |
  | No package `fmt` (negative) | GoCore's model of `fmt` | `stdRoute` (`buildCtx_none`) |
  | `c.main = "main"` and `main`'s `func main` | calling `main` | `stdRoute` (first package) and `mainEqb` |
  | `Inv3` at `main`'s body: no local, output empty, cells and types in step | the start state | `init_end`, from `initCheck_sound`, `footOK` and `initLoop_sync` |

  No hypothesis states that a type has no method of a given name. No separate check is
  needed for run-time method lookups or reads of `std`'s globals: a lookup or a read the
  proofs do not account for would make the simulation fail, not hold vacuously.
  `StdRouteInst.lean` pins the route:
  - a program whose `std` has a method of `Option` beyond the excerpt validates;
  - refused: a `std` declaring `uint8` (a name the excerpt treats as predeclared), a
    `std` missing an excerpt declaration, a dot import in `main`, and two packages of
    one path.

  No corpus program gains yet. Every program whose Go imports `std` declares a struct or
  a sealed type, and the transpiler gives each one generated `Copy`, `Equal` and
  `String` methods that the lowering's `main` does not have (step 3).

**What stays trusted at the end:** the galop parser and the interpolated-string splitter
(shared by both sides), the analyzer's type annotations, the Core JSON and Go AST
exporters, galaspec's definitions (the meaning of GALA, checked against `docs/GALA.MD`),
GoCore's fidelity to the Go compiler and runtime (tested), and Lean's kernel (and the
Lean compiler, if the validator runs compiled). [What is trusted](#what-is-trusted) lists
each with its mitigation.

### 6. gala2lean: a third oracle

galaspec is written by hand. Discussion #961 asked for a model that is derived
mechanically instead. `internal/formal/gala2lean` is that: a deterministic translator
from a program's Core JSON to ordinary Lean 4 definitions, one per GALA function. It does
not replace galaspec, which stays GALA's definition; it is a third account of each
program, and the differential harness compares all three.

```mermaid
flowchart LR
    J[Core JSON] --> SPEC[galaspec] --> V{compare}
    J --> G2L[gala2lean] --> L[Lean definitions<br/>+ trusted prelude] --> R[lean --run] --> V
    SRC[GALA program] --> TR[transpiler + Go] --> V
```

- **Provable from the start.** Every function lives in a monad with a divergence outcome
  (`ExceptT Panic (StateT St Option)`, as Aeneas does), and recursion is
  `partial_fixpoint`, so every definition has equations. No definition is `partial`. A
  function `partial_fixpoint` cannot handle is reported by name. A proof about generated
  code, unedited, is part of the proof check (`eval_total`).
- **Deterministic.** The same input gives byte-identical Lean.
- **Honest.** Code it does not translate is reported with the construct named, never
  dropped. A translated program that agrees with Go is reported as "translated" and
  "agrees", nothing stronger.
- **What it trusts:** the translator, its Lean prelude and the front end it shares with
  galaspec ([formal/README.md](../formal/README.md#what-gala2lean-trusts)).
- **Trusted Go models.** A function of Go's standard library that a program calls
  through its package is translated only where a trusted model says what it does,
  after the Go source of the release the repository pins (Go 1.25.5): prelude code, or
  a stated assumption that it matches a model the prelude already has. Each is tested,
  on the examples the differential run compares with `go run` and on edge cases whose
  output the gala CLI printed; none is proved. Modelled so far: `fmt.Println` and
  `fmt.Print`, as statements, with `int`, `string` and `bool` operands, by the
  assumption that Go's `%v` of those prints as GALA's `Println` and `Print` do, with
  the same spacing. Any other operand, or the call used as a value, is reported.
  And `strings.HasPrefix`, `HasSuffix`, `TrimPrefix`, `TrimSuffix`, `Contains`,
  `ReplaceAll` and `Repeat`, and `strconv.Itoa`, as prelude code. Those match
  characters where Go matches bytes; the two agree because every string a translated
  program holds is valid UTF-8 (a literal that is not is reported, `invalid-utf8`, and
  nothing in the subset builds a string from bytes), and on valid UTF-8 a byte match
  starts only where a character does. `strings.ToLower` and `ToUpper` are not modelled:
  Go's case mapping follows the full Unicode tables. And
  `strings.NewReplacer(oldnew...).Replace(s)`, built and used at once: at each position
  the earliest pair whose old string starts there wins, which on valid UTF-8 with
  non-empty old strings is what each of the four algorithms Go picks does. Where an empty old
  string's match is followed by a character beyond ASCII that no other old string
  takes, Go writes inside that character; there the Lean run
  stops with the outcome `unsupported:replacer-empty-old`, which the harness counts as
  unsupported, never as a verdict.
- **Phases:** gala2lean is the third track of the [Plan](#plan), which lists its phases
  and how its progress is measured.

### 7. Lowering models and the reference lowering

A lowering model is a Lean model of only the Go that GALA emits for one construct, with a
proof that the lowering preserves meaning. It is *not* a Go semantics. The first one,
M3's model of `match`, lowered galaspec's `match` into a fragment of GoCore with an
abstract sealed layout and proved it correct given correctly lowered parts; it was
retired at M5 step 4d, once M5 covered `match` on the layout the transformer emits.

The roadmap above turns these models into the **reference lowering** (`formal/Gala/M5/`),
a lowering into GoCore for whole programs in the transformer's shapes. M5 extends it to
all of S1; M6's validator checks the transformer's actual output against it,
program by program. Each further construct (closures, default and named arguments,
sealed `Equal`/`Copy`) gets its reference lowering when M7 reaches it.

## What is trusted

The table is honest about what the guarantees rest on.

| Component | Trusted because | Mitigation |
|---|---|---|
| Lean kernel | Small, widely used | none needed |
| The spec's definitions | They *are* the definition of GALA | Reviewable size; every definition cites its `docs/GALA.MD` section; the 400+ examples are a conformance suite |
| galop parser | Shared by both sides: the transpiler and the exporter both parse with galop alone | Held to ANTLR's parser on the same grammar by galop's own differential tests and fuzzing |
| Interpolated-string splitter (`internal/interpolation`) | Shared by both sides: it splits `s"..."` into text and embedded expressions | Small and lexical; the expressions it finds are parsed and checked like any other |
| Core JSON exporter | Shared by both sides | A plain syntax dump with no logic; golden and schema tests (a round-trip test, export → print → parse → export, is planned) |
| Type annotations from the analyzer | Meaning depends on them | Limited to numeric literal kinds; the spec checks they are consistent |
| gala2lean's translator and prelude | They decide what its Lean definitions mean | Mechanical rules; independent of galaspec; compared with galaspec and Go on every translated program |
| Go toolchain and runtime | GoCore models the subset the transpiler emits, as whole programs (`formal/Gala/GoCore/*.lean`, from M4). That real Go behaves as GoCore says is assumed | GoCore runs next to `go run` on the transformer's output for every program in the corpus, and on fixtures whose expectations come from `go run` (`formal/tests/gocore`); runs Go aborts for lack of stack or memory are outside every claim |
| GoCore's models of `fmt` and of the standard library's hand-written functions | GoCore runs the exported Go, but not Go's own standard library, nor the reflective functions of GALA's (`std/types.go`). `fmt`'s `Println`, `Print`, `Sprint`, `Printf`, `Sprintf` and `Errorf` (without `%w`, `errors.New` of its text; with `%v %d %s %t %x %X %e %E %f %F %g %G %c %T %%`, and flags, width and precision on integers, floats, booleans and strings, except `#` and `%+v` on floats; `%T` prints a type as `reflect` does, naming type arguments' packages by import path, except an interface type with methods or a struct type with fields in it, which `error` and tags make ambiguous to GoCore, a local type in a type argument (gc numbers it, `main.L·1`), and outside type arguments a package whose name GoCore cannot tell from its path) are modelled, and so are `slices.Clip`, `internal/stringslite.Clone` (a copy of a string, which is the string: strings are immutable; internal/stringslite/strings.go), `FormatStruct`, `Copy`, `Equal`, `EvalOperand`, `recoveredError` (a Try Failure's error, with its recorded stack left nil; a panic value neither an error nor a string gets `fmt.Errorf("panic: %v", r)`, which is `errors.New` of its text. Only `PanicStack` reads the stack, through `runtime.CallersFrames`, which GoCore does not run; `TestRecoveredErrorShape` and `TestPanicErrorPcsReaders` pin both), `Immutable.Format` and `(*panicError).Format`, replaced by name (`libFuncs` in `formal/Gala/GoCore/Eval.lean`); `fmt.Stringer` is the defined interface type of `fmt/print.go` (`libType?`). A map prints its entries sorted by key, in `internal/fmtsort`'s order. Anything `fmt` would print as `%!verb(...)` or as an address is unsupported, never imitated | Each model cites the code it follows; the differential run against `go run` tests them |
| Quiet package initialization (`quietInitPackages`, `formal/Gala/GoCore/Run.lean`) | GoCore vs Go. The packages on the list, the GALA `std` among them, are assumed to print nothing and not to panic while they initialize: `std`'s initialization is assumed to print nothing, and an initializer that needs `reflect`, `sync` or `encoding/json`, which GoCore does not model, is poisoned instead of run (reading it ends the run `unsupported`). Every claim about a program whose Go imports `std` rests on it, M5's theorems relative to `stdExcerpt` included; no validated program imports `std` | `TestQuietInitPackages` checks the GALA packages on the list (no `init` function, no package-level initializer that prints or panics), `TestRunnableStdlibIsQuiet` the Go packages GoCore runs some files of; the differential run compares every program's output with `go run`. That the real `std`'s initialization changes no run is not proved (M6, step 4) |
| GoCore's layout of a sealed value | The generated Go holds every case's fields in one struct with a tag; GoCore runs that flat struct, `_variant` included, through the generated `Unapply`, `Equal` and `String` bodies. No abstract layout remains: M3's was retired at M5 step 4d | For programs M5 lowers, the lowering is proved against GoCore's flat layout: M5's theorems run the flat struct, and `unapply_correct` shows the generated `Unapply` reads the tag and only the active case's slots. That Go lays it out and runs it as GoCore does stays GoCore's fidelity, tested against `go run`, as for every program |
| gc runtime model (append growth, size classes) | The Go spec leaves the capacity a growing `append` gives a slice to the implementation. GoCore takes gc's: `growslice`'s growth, the allocator's size classes and amd64 type layout, as Go 1.25.5 has them (`formal/Gala/GoCore/GcRuntime.lean`), and nothing outside that module encodes them. Where gc's choice depends on its escape analysis (a 32-byte stack buffer for a slice grown from empty), GoCore keeps both capacities and stops `unsupported` when a run would tell them apart | Tested against the pinned toolchain: `tools/check_repo_policy.sh` keeps the modelled release equal to MODULE.bazel's Go SDK and to the formal workflow's, the differential test refuses any other `go`, and fixtures from `go run` cover growth across the 256-element threshold, aliasing after growth, pointerful elements over 512 bytes and zero-size elements. No proof may rely on the policy's numbers, only on what the spec guarantees (capacity at least the length; growth allocates a fresh array; an append within capacity shares it), so proofs hold across Go releases |
| gc's order of evaluation | The Go spec orders only calls, method calls and receives among themselves. GoCore's run takes gc's order (`Order.gc`, `formal/Gala/GoCore/Hoist.lean`): a rewrite modelling Go 1.25.5's order pass, which evaluates calls, builtins, slice expressions, type assertions and `&&`/`\|\|` at their place and the other operands after them. Where gc's choice depends on static types (a value converted to an interface) and could be observed, the run stops `unsupported` | Read from order.go of the pinned toolchain and tested against it: the same version check as the gc runtime model, and `go run` fixtures (`eval_order` to `eval_order4`, `eval_order_call`). That the rewrite leaves alone exactly the statements on which the two orders agree is argued, not yet proved; the differential run tests it. M5's theorems take the order as a parameter, so they do not rest on gc's |
| Lean's `Float` and `Float32` (GoCore's floats, M4) | GoCore's float arithmetic is Lean's `Float`: the IEEE 754 binary64 of the build, C `double` under SSE on x86-64, with `Float32` its binary32. Trusted like the Lean compiler. Lean's kernel cannot see inside `Float`, so no theorem of M5 or M6 says anything about float values until an IEEE 754 specification is added: a proof covering a program says nothing about its float code | The rounding to and from exact values, the shortest digits and the conversions are computed exactly with `Nat` (`formal/Gala/GoCore/Float.lean`). The arithmetic is tested against `go run` by the differential run, and by fixtures whose results would differ with a fused multiply-add or without binary32 rounding (`formal/tests/gocore/src/floats.go`), on the x86-64 build of `gocore` |
| Go AST exporter (`internal/formal/gocoreexport`, M4) | It decides which GoCore program the emitted Go is | A plain syntax dump of `go/ast`: every Go construct has a kind of its own and GoCore alone decides which it runs; literals are read as the Go type checker reads them; nothing but comments is dropped. A round-trip test prints every exported file back as Go and checks that it parses to the source's syntax tree, over the Go output of every example and of the GALA packages they import |
| The validator's run (M6, M7) | Evaluated by compiled Lean: `progEq` and the lowering, and the initialization check `initCheck`, whose soundness (`initCheck_sound`) is proved, but whose verdict on the real `std` comes from the compiled run, since Lean's kernel does not evaluate `buildCtx` | The Lean compiler is trusted where it is used; the theorems the verdicts feed are kernel-checked |
| The transformer | **Not trusted.** It is what we test, and from M6 what we validate per program | — |

## Coverage

Coverage is reported in three tiers, so nobody reads "tested" as "proved":

- **Modelled:** the construct is in the spec. Programs using it can run through `galaspec`.
- **Tested against the spec:** at least N programs using the construct (examples or
  generated) agree with the spec, and none disagrees or is inconclusive. A run galaspec
  stopped `unsupported` after printing a line Go did not counts as disagreeing for every
  construct the program uses.
- **Proved:** a theorem from the table above covers it.

`formal/COVERAGE.md` is generated in CI and committed with each formal change. It holds:
- a per-construct table with the three tiers;
- the number of examples in each verdict;
- every construct galaspec stopped at, with how often it occurs (an `UNSUPPORTED`
  run, or a `DISAGREE` one that stopped after printing a line Go did not);
- the list of known disagreements.

The run writes this as the section between the `<!-- difftest:begin -->` and
`<!-- difftest:end -->` markers; `bazel run //internal/formal/difftest/splicecoverage`
puts it into the file and leaves the hand-written rest alone.

**Wording rules for docs, release notes and the README:**
- "Proved" is used only for kernel-checked theorems, and always with what they are
  about: the spec, a lowering model, or (from M5) GoCore and the reference lowering.
- "Tested against the spec" is used for differential results.
- Neither is used for constructs outside the subset.
- For gala2lean, "translated" and "agrees" are used only where true; neither means
  verified.
- We never claim the transpiler is verified. From M6, a program is "validated" when the
  validator proved its Go output equivalent to it, and the word always comes with what
  it is relative to: GoCore, runs galaspec ends `ok` or in a panic, and the trusted base.

**Ratchets in CI:**
- The number of examples that run fully inside the subset and agree may not go down
  (`internal/formal/difftest/baseline.json`).
- A `DISAGREE` fails the build, unless that exact program appears in
  `internal/formal/difftest/known_disagreements.json` with an **open** issue number. When the issue is
  closed, the CI job requires the entry to be removed.
- The number of programs GoCore agrees with `go run` on may not go down
  (`gocore_fidelity_agreeing` in `baseline.json`), so GoCore cannot quietly turn agreeing
  programs into unsupported ones. Nor may the number of examples that agree three ways,
  GoCore with `go run` and galaspec with `go run` (`gocore_agreeing_examples`).
- A GoCore `DISAGREE` always fails the build: it is a GoCore or exporter bug, and the
  known-disagreements list is only for transpiler bugs.

### Subsets

| Subset | Constructs | Out of scope until later |
|---|---|---|
| S1 | int/bool/string literals and operators; `val`/`var`; `if`; blocks; functions and recursion; structs; sealed types; `match` with nested, tuple, literal and wildcard patterns and guards; `Println`/`Print` with documented formatting | everything else |
| S2 | lambdas and closures; default and named arguments; `Option`/`Either`/`Try` (Lean models of the std behaviour); string interpolation | |
| S3 | generics (erased semantics); `Copy`/`Equal`/`==`; immutable `Array`/`List`/`HashMap` basics; partial functions | |
| Not planned | goroutines, `Future`, channels, Go interop, mutable collections, `use`/`defer`, reflection, performance | stated in COVERAGE.md |

## Decisions the spec forces

The spec must say what Go leaves open and what the docs don't cover. Each of these needs a
maintainer decision before the spec can encode it.

| Question | Decision | Issue |
|---|---|---|
| Operand evaluation order | **Strict left-to-right** for operands, arguments, interpolation parts and literals, as in Scala and Kotlin | [#1001](https://github.com/martianoff/gala/issues/1001) |
| Named arguments | **Source order**: evaluated in the order written, then passed in parameter order | [#1000](https://github.com/martianoff/gala/issues/1000) |
| Function and method defaults | **May refer to earlier parameters** (as in Kotlin). Evaluated in the callee's scope, left to right; the caller's locals are never visible | [#999](https://github.com/martianoff/gala/issues/999) |
| Struct and sealed-case field defaults | **May not refer to other fields**: a compile-time error, as in Scala. Every exported struct keeps its Go `New<T>` constructor | [#999](https://github.com/martianoff/gala/issues/999) |
| `Try(f())`, `Try(() => f())` and `Try(f)` where `f` returns `error` | **A non-nil error is a `Failure`**, whether `f` is a GALA or a Go function | [#1007](https://github.com/martianoff/gala/issues/1007) |
| Do `Try` combinators catch panics? | **Yes** for `Map`, `FlatMap`, `Filter`, `Recover`, `RecoverWith`, `Transform` (as Scala's `Try`); **no** for `ForEach`, `Fold`, `OnSuccess`, `OnFailure` | [#1007](https://github.com/martianoff/gala/issues/1007) |
| `Copy(field = ...)` on a sealed value | **Strict:** on a parent-typed value only fields every case has; otherwise a compile-time error | [#1004](https://github.com/martianoff/gala/issues/1004) |
| Identifiers starting with `_gala_` | **Reserved** for generated code: a compile-time error | [#1002](https://github.com/martianoff/gala/issues/1002) |
| How plain structs print under `Println` and interpolation | **Like sealed values and Scala case classes:** `Pt(1, 2.5)`; collections by contents, nested values recursively; a user `String()` wins | [#1008](https://github.com/martianoff/gala/issues/1008) |
| `if (c) 1 else 2.5` with no declared type | **An error** naming the int vs float64 mismatch, as `match` does (no implicit numeric conversion) | [#1008](https://github.com/martianoff/gala/issues/1008) |
| Arithmetic on literals only, `(1 << 70) >> 68` | **Go's untyped constants:** evaluated exactly, at compile time; only the result takes a type, where Go gives it one, and a value that does not fit it is a compile-time error, never wrapped. galaspec folds such expressions before it runs a program (`formal/Gala/Const.lean`) | [#1237](https://github.com/martianoff/gala/issues/1237) |
| `%` inside `s"..."` | **Literal text.** Format specs exist only in `f"..."`, as in Scala | — |
| Lambda capture | **By reference**, as in Go, Scala and Kotlin: later assignments to a captured `var` are visible inside the lambda, and the lambda's assignments are visible outside | — |
| `std.Iterable` | **Self-typed** `Iterable[T, C]`: collection-returning methods return `C`, so `Array[T]` implements `Iterable[T, Array[T]]` | [#1011](https://github.com/martianoff/gala/issues/1011) |
| Generic constraints | **Any type may be a constraint**, including generic interfaces that name other type parameters (`[T any, C Iterable[T, C]]`). Methods of a type parameter come from its constraint | [#1046](https://github.com/martianoff/gala/issues/1046) |
| A pointer to a Go struct inside a printed value | **Prints what it points to** (`Some(&{…})`), not an address; cycles print `<cycle>` | [#1044](https://github.com/martianoff/gala/issues/1044) |
| A struct whose `String()` has a pointer receiver | **Legal.** Printing a plain value uses that `String()` through the value's address | [#1044](https://github.com/martianoff/gala/issues/1044) |
| A positional argument after a named one, `f(a = 1, 2)` | **A compile-time error** for every call form (GALA-E0105): once an argument is named, the rest must be too | — |
| Do the initializers of an imported package that the file does not use run? | **Rejected at compile time** (GALA-E0120): an import that the file's source does not refer to is an error, as in Go; use is read from the source, never from the generated Go. Dependency modules are not checked yet: there an import the generated Go does not refer to is dropped, whether the source does not use it or uses it only in a way that lowers away (a type), and its initializers do not run. A blank import, `import _ "pkg"`, imports a package for its initialization only, and its initializers run, before the importer's | — |

## CI and build

```mermaid
flowchart LR
    PR[pull request] --> T[test.yml<br/>bazel test //... — unchanged, no Lean]
    PR --> M[metamorphic generators<br/>part of bazel test — no Lean]
    PR --> F[formal.yml]
    F --> B1[bazel test --config=formal //formal/...<br/>rules_lean: proofs, required theorems, galaspec tests]
    F --> L1[install Lean from lean-toolchain<br/>cache .lake]
    L1 --> L2[lake build --wfail<br/>proofs + galaspec]
    L2 --> L3[axioms check<br/>no sorryAx]
    B1 --> L4[bazel test --config=formal<br/>//internal/formal/difftest/differential:differential_test<br/>with //formal:galaspec]
    L4 --> L5[COVERAGE.md + job summary<br/>ratchets]
```

- **Lake is the primary Lean build.** Every Go part (the exporter, the harness and the
  generators) is built and tested with Bazel, as AGENTS.md requires.
- **Bazel builds Lean too, opt-in.** [rules_lean](https://github.com/martianoff/rules_lean),
  a separate Bazel module with Windows support, is a dev dependency of the `gala` module
  (so modules that depend on gala never see it). `formal/BUILD.bazel` builds the same
  modules under the same rules as Lake (warnings fail; a `lean_proof_test` checks every
  declaration but compiler auxiliaries, private ones included, and the theorems
  COVERAGE.md calls proved), runs the galaspec fixture and command-line tests, and links
  `//formal:galaspec` (a `lean_binary`), which the differential test uses under the
  config. In `formal.yml` the differential job runs
  `bazel test --config=formal //formal/...` and then the differential run, so Lean is
  fetched and galaspec built once; the Lake job runs next to it. Lake stays the primary
  path until the maintainer decides otherwise.
  - **Why opt-in:** a Lean toolchain is about 620 MB to download and 3.3 GB unpacked, and
    every Bazel output base gets its own copy. So:
    - Lean targets sit behind `--config=formal`: without it they are incompatible with
      the target platform, and `bazel build //...` skips them. `formal/lean.bzl` wraps
      the rules_lean rules so that no target can miss the gate;
    - a default `bazel build //...` or `bazel test //...` never fetches Lean;
    - agent worktrees never fetch it either.
  - **One Lean version:** `lean.toolchain(version = …)` in `MODULE.bazel` must match
    `formal/lean-toolchain`. `tools/check_repo_policy.sh` fails when they differ.
  - **Caching:** the differential job keeps Bazel's repository cache, which holds the
    downloaded Lean archive, and a disk cache. Both are private to the repository's CI;
    see Licensing.
- **Running only for formal changes:** `formal.yml` runs only on PRs that can move a
  verdict (`formal/`, `internal/formal/`, `internal/transpiler/`, the standard library
  packages and `examples/`) or touch the Bazel setup the opt-in build depends on
  (`MODULE.bazel`, `.bazelrc`, `.bazelversion`, `.bazelignore`). It is required for those
  PRs once S1 is stable.
- **Local use:** with nothing but Bazel:

  ```shell
  bazel test --config=formal //formal/...
  bazel test --config=formal //internal/formal/difftest/differential:differential_test
  ```

  For Lake, install Lean with `elan` (it reads `formal/lean-toolchain`), then:

  ```shell
  cd formal && lake build && lake exe galaspec run prog.json
  GALA_SPEC_BIN=$PWD/.lake/build/bin/galaspec bazel test \
    //internal/formal/difftest/differential:differential_test --test_env=GALA_SPEC_BIN
  ```

## Licensing

- **Lean 4 is Apache 2.0**: the compiler, Lake, the core library and the runtime. That is
  the same license as GALA.
- **The release binaries bundle third-party components.** They are listed in the
  toolchain's `LICENSES` file:
  - LLVM/clang: Apache 2.0 with LLVM exceptions
  - CaDiCaL: MIT
  - **GNU MP: LGPL v3**
  - **the GNU C library: LGPL**, in Linux builds
- **The spec and proofs are our own code.** The files in `formal/` are licensed like the
  rest of the repository. Lean's license does not extend to programs written in Lean.

To keep our obligations at zero:

1. **`galaspec` and every other Lean-built binary is a development and CI tool only.**
   None of them ships in GALA releases, the CLI, Docker images or the playground. Shipping
   one would require Lean's Apache NOTICE, and would require letting users relink the
   runtime's LGPL GNU MP code. Any change to this rule needs a maintainer decision first.
2. **The Lean toolchain is never vendored, committed, mirrored or re-hosted.** That means
   no public mirror, no archive committed to the repository, and no published image,
   Bazel mirror or cache that others download from. CI and any Bazel integration fetch
   the pinned release from `releases.lean-lang.org` (GitHub releases as a fallback) and
   verify a pinned SHA-256. Re-hosting it would make us a distributor of its LGPL
   components. A CI-private cache, such as the repository's own GitHub Actions cache, is
   allowed: it is never served to anyone, so it is not distribution.
3. **New Lean dependencies (Lake packages) must be permissively licensed**: Apache 2.0,
   MIT or BSD. Mathlib is Apache 2.0. Check a package's license before adding it.

## Plan

This is the one plan for the formal work. It has three tracks:

1. **The proof chain** (M1–M7): the critical path to a per-program proof that the Go the
   transpiler emits means what the GALA program means.
2. **GoCore fidelity and coverage:** the Lean model of the emitted Go, tested against
   `go run`. The proof chain stands on it.
3. **gala2lean:** a third oracle, and a route to proofs about users' own programs.

Done so far: M1 (T1, fuel adequacy), M2 (T2, T3 and T4), M3 (the `match` lowering proved
against galaspec, on a fragment retired at M5 step 4d), M4 (GoCore and the Go AST exporter, tested), the metamorphic
generators, the Core JSON exporter, galaspec for S1 and part of S2, the differential
harness over `examples/`, and gala2lean's phase 1.

**Priority.** A `DISAGREE` in any lane comes first: it is fixed, or the construct is
reported as unsupported, before other work goes on. After that, when work competes:

1. the proof chain's next step;
2. the GoCore work that step, or M6, needs;
3. gala2lean's current phase;
4. the cheap GoCore gaps; costly ones are deferred.

```mermaid
flowchart LR
    SRC[GALA program] --> CJ[Core JSON]
    SRC --> TR[transpiler<br/>not trusted] --> GO[generated Go]
    subgraph P1[track 1: proof chain]
        GS[galaspec<br/>meaning of GALA] --> RL[reference lowering<br/>M5, partly proved]
        VAL[validator<br/>M6, exit not met]
    end
    subgraph P2[track 2: GoCore]
        GX[Go AST exporter] --> GC[GoCore<br/>meaning of the emitted Go]
    end
    subgraph P3[track 3: gala2lean]
        G2L[gala2lean] --> LR[Lean definitions<br/>lean --run]
    end
    CJ --> GS
    CJ --> G2L
    RL --> GC
    GO --> GX
    GO --> GR[go run]
    RL --> VAL
    GX --> VAL
    GS --> D{differential<br/>same output and outcome}
    GC --> D
    LR --> D
    GR --> D
```

The differential run compares galaspec, GoCore and gala2lean with `go run` on every
program; that is testing. The proofs run along track 1. M5 proves that the reference
lowering from galaspec into GoCore preserves meaning; so far that is proved for call-free
expressions and for `val`/`var`, `if` and blocks (gc's order for them rests on
obligations M6 carries). M6 will prove, program by program, that
the transpiler's Go is that lowering up to proved normalizations. Both claims are about
GoCore, so GoCore's fidelity to Go (track 2) is what connects them to real Go.

### Track 1: the proof chain (critical path)

The milestones are described in [The milestones](#the-milestones) and sized in the table
below; this is their order and where they stand.

- **M1–M4: done.** M4's claim is tested, not proved.
- **M5: in progress.** Its [steps](#steps):
  - Step 1: the uncapped run (`runProgramAt`) and the order parameter are in place, with
    GoCore running gc's order of evaluation (#1264). Fuel adequacy is proved in step 3d.
  - Step 2a, call-free expressions (`expr_correct`, #1249): proved, for every operator in
    the subset, the bitwise operators and shifts (#1278) and the string orderings (#1282)
    included.
  - Step 2b, `val`/`var`, `if` statements and blocks (`stmts_correct`, #1276): proved.
  - Step 3, calls and recursion, the function-literal and self-tail-call shapes, and the
    divergence theorem: proved; 3a (direct calls and `return`), 3b (`if` used as a
    value, Go's IIFE), 3c (the self-tail-call loop, for as many iterations as
    galaspec's depth allows) and 3d: GoCore's fuel adequacy (`runProgramAt_adequate`),
    `Inv3.sync` for every state a run reaches, the whole-program lowering
    (`lowerProg_funRel`, `lowerProg_gc`) and divergence (`calls_diverge`: galaspec
    diverging on a lowered expression, GoCore never ends normally).
    The order obligations steps 2a and 2b left open (gc's `&&`/`||` temporaries,
    `untriggered_orders_agree`) and full hoisting are M6's.
  - Step 4, **done**: structs and sealed values on the flat layout; `match` re-proved
    against GoCore for whole programs; M3's fragment retired. 4a, structs with fields of `int`,
    `bool` or `string`: proved. 4b1, struct fields of a struct type and the step factor
    `S`: proved. 4b1b, sealed values with base case fields and `S = 2`: proved. 4b2, each
    case's `Unapply` with `std`'s `Option` and `Tuple`, and its exact step count: proved.
    4c1, a guard-free tail `match` on a sealed value with extractor, catch-all and binder
    arms (`pats_correct`): proved. 4c2a, a guard on an extractor arm, with #996's witness
    program through the theorems: proved. 4c2b, a tail `match` on an `int`, `bool` or
    `string` with literal patterns and guarded `_`s: proved. 4c2c, `return x match {..}`:
    proved. Of `examples/`, 81 of 277 functions of the lowered kinds lower, and 34 of
    the 132 files with a function of those kinds lower whole. 4d: M3's fragment
    (`GoCore.lean`, `MatchLower.lean`) retired, its #996 result kept as `w996_spec_10`,
    `w996_gocore_10` and the `go run` fixture `match_leaky`. Deferred, with the corpus
    count where measured (functions of `examples/` that stop at it): a `match` used as a
    value (the IIFE, 2, one of which also declares a typed `val`), a `match` as a
    statement (2), a `val` with a declared type (2 past the signature check), literal
    sub-patterns (6), struct extractors (5), nested extractors (1), interpolation in an
    arm (17), a guarded catch-all of a sealed subject (1), a guarded binder of an `int`,
    `bool` or `string` subject (1), other patterns, stable identifiers and tuples among
    them (14); not measured alone: `==` on structs and sealed values. Sealed types the
    table refuses: recursive (7) and in a program that declares methods (26). The forms
    M3 had proved and M5 does not lower yet are tested only
    ([COVERAGE.md](../formal/COVERAGE.md)). Re-measure the value-position `match` and the
    typed `val` after step 5, which lifts printing and calls.
  - Step 5, **done** (an optional 5c, below, only if it gains a program): `main` and printing, the theorems for whole programs, and
    interpolation.
    5a1, `main` and `Println`: proved. `lowerMain` lowers `main`'s body (step 3's
    statements, calls of the lowered functions in their expressions, and `Println` of
    `int`, `bool` and `string` values as the CLI's `fmt.Println(..)`, in a file that
    imports `fmt` where `main` prints); `main_correct` relates galaspec's run of the body to GoCore's: both
    end normally or with the same panic, with equal outputs, GoCore spending no more
    steps. The text printed is the same on both sides by `println_correct`, which relates
    two models (GoCore's `fmt`, trusted and tested against `go run`, and galaspec's
    `Println`), not either to Go; it is pinned on a negative `int`, a `bool`, a string with
    a non-ASCII character and `Println()`. gc's order: a `fmt.Println` statement is
    `Body3` when its arguments, each converted to `any` (a comparison or a negation an
    O-node of its own, `canonFmt`), fire no trigger; Hoist rewrites only statements that do, so the
    order result (`gc_runs3`) widens unchanged (`fmt.Println(x / z, f(x))` is refused).
    Of `examples/`, 7 of 573 `main`s lower (88 functions in all).
    5a2, the whole-program theorems: proved. They are [the statement](#the-statement):
    `program_correct_gc` and `program_diverge_gc`, with `lowerProgram` (`main` and the
    `fmt` import added to `lowerProg`'s file) the only hypothesis. They rest on `main`'s
    step bound (`main_sf`, step 3d's `SF` for `main`'s statements; GoCore's `fmt.Println`
    takes no step) and `main_fuel`. GoCore's start is discharged: package initialization
    does nothing with no package-level variable and no `init`, and `main`'s call is one
    step. So are `main_correct`'s and `Inv3`'s hypotheses on the initial state: the
    program holds no package `fmt`, the file imports `fmt` where `main` prints, no local
    or global yet, so no galaspec package-level name is a lowered function's, a struct's
    or a case's (`Inv3.globals`), and the file imports `std` where the lowering knows a
    struct (`Inv3.std`). 5 programs lower whole. Re-measured: a `match` used as a value
    (2 functions, 0 programs held back) and a `match` as a statement (2 functions, 1
    program).
    5b, interpolation: proved. `lowerC` lowers `s"..."` whose embedded expressions are of
    a base kind, anywhere it lowers an expression, as the CLI writes it: the plain literal
    with no embedded expression, else `fmt.Sprintf` of the format string (runs with `%`
    doubled, `%d`, `%t` or `%s` per part) and the parts. `sprintf_correct` relates GoCore's
    `fmt.Sprintf` model to galaspec's interpolation on base values (two models, the first
    trusted and tested); the expression, body and divergence theorems cover the new case
    with their statements unchanged. The file imports `fmt` exactly when a lowered body
    calls it, decided in one place (`withFmt`; `lowerProg_fmt`, `lowerProgram_fmt`). gc's
    order: a `fmt` call's arguments are read as Hoist's model reads them, a comparison an
    O-node of its own, so `Body3` refuses an interpolation only where gc's model would
    rewrite it (`cmp_body3`, `cmp_not_body3`). An embedded string literal is written as
    text, not `%s` and an argument: an M6 normalization. Pinned through `calls_correct`:
    `s"100% sure"` and `s"${inc(5)} and ${7}"` (`6 and 7` on both sides). Of `examples/`,
    113 functions lower (88 before) and `lowerProgram` accepts 6 programs
    (`if_expression_block` added; its galaspec run is not pinned, `tco_factorial` remains
    the pinned whole program). Re-measured: a `match` used as a value holds back 2
    functions and no program, a `match` as a statement 2 functions and 1 program. Deferred,
    with their measure in the step 5 design: printing as a statement outside `main` and
    unit-result functions called as statements (5c, conditional on a program gain),
    printing structs and sealed values, package-level variables, `f"..."` format specs.
- **M6:** per-program translation validation. Its first step (done) realigned the lowering's
  loop temporaries with the CLI's typed ones (`var _tmp_1 int = ..`, step 3c's proofs
  redone on that shape, the theorems' statements unchanged) and added CI's drift check of
  the pinned texts. Its second (done) is the validator (`validate`, `validate_correct`) and
  its CI lane, which checks the CLI's Go for every program against the lowering. Its third
  (done) folds `main`'s constant expressions. Its fourth, the real `std`, stopped at the
  measurement. 6 programs validate, 5 of the corpus's 6 and 1 generated program;
  `match_nested_subject_unread` is rejected, so M6's exit criterion is not met (see
  [M6](#m6-per-program-translation-validation)). Its fifth, the lowering's remaining
  text differences from the CLI (program-wide `_tmp_N` numbering, the `if` chain's shape,
  predeclared names renamed as `_gala_int`), was measured at 0 programs and deferred; M6
  closes there. The six normalization lemmas M3 left (for the pattern forms M5 does not
  lower) and the embedded string literal step 5b writes as text (where the CLI writes `%s`
  and an argument) come with the widening that needs them. What real gc's copying does in a body
  `Body3` refuses stays outside coverage: such a body is never lowered, so never validated.
- **M7:** widening, S2 first, each construct family in galaspec, GoCore, the reference
  lowering and the validator together.

galaspec's own coverage (the rest of S2, then S3, and switching `FuzzPrograms` to
galaspec as its oracle) runs alongside; M7 needs it for each family it widens to.

### Track 2: GoCore fidelity and coverage

GoCore is tested, not proved: the differential run compares it with `go run` on the
transformer's output for every program that compiles. In the CI run that set the current
baseline it agrees on 393 programs, disagrees on none, and stops `unsupported` on 79,
naming the construct; 30 examples agree three ways (GoCore and galaspec each with
`go run`). [COVERAGE.md](../formal/COVERAGE.md#differential-testing) has the current
numbers.

**Rules:**
- A GoCore `DISAGREE` is never parked: it fails the run until GoCore or the exporter is
  fixed, or the construct is reported as unsupported.
- The ratchets (`gocore_fidelity_agreeing`, `gocore_agreeing_examples`) only go up.
- Go's standard library is never committed to the repository. Where GoCore runs a
  package's own code, it reads the files from the pinned toolchain; otherwise it uses a
  model that cites the source it follows.

**Order:**
1. What M5 and M6 need for S1, then for S2: every shape the transformer emits for them,
   so that a program in the subset never stops in GoCore.
2. Then the cheap gaps, by how many programs stop at each construct (the "GoCore stopped
   at" table in COVERAGE.md): more of the standard library, `math`, generic functions
   used as values, and the like.
3. Costly long-tail items, where a construct is hard to model for the few programs that
   reach it, are deferred. They stay reported as `unsupported`; nothing pushes for 100%.

**Target:** the deterministic Go the transpiler emits for typical GALA programs runs in
GoCore, with the costly gaps above left for later. Some Go is excluded by design; these exclusions are
accepted, not open gaps. A run that reaches one ends `unsupported`, so it is reported,
never guessed, and the "GoCore stopped at" table in COVERAGE.md counts the programs that
stop at each (map range order: 2 in the current baseline):
- the order of a `range` over a map of two or more entries, which Go randomizes;
- goroutines, channels and `select`, whose output depends on scheduling;
- a slice capacity that depends on gc's escape analysis;
- reflection and `unsafe`;
- Go code GoCore does not load: third-party Go modules, and parts of the standard
  library GoCore neither runs from source nor models.

So agreement on 100% of the corpus is not a goal: the corpus includes programs that use
these, and some that reach a deferred construct. Progress is the agreeing count, and an
unsupported program that stops at an excluded construct is the expected result for it.

### Track 3: gala2lean

gala2lean ([gala2lean: a third oracle](#6-gala2lean-a-third-oracle)) translates a
program into ordinary Lean definitions. It is a third account of each program in the
differential run, and its definitions have equations, so it is also a route to proofs
about users' own programs. So far there is one: `eval_total`, about gala2lean's
translation of a single test program ([COVERAGE.md](../formal/COVERAGE.md#what-is-proved)).
Such a proof is about the translation under gala2lean's prelude, not about the Go the
transpiler emits.

| Phase | Covers | Status |
|---|---|---|
| 1 | S1 with provable output | done |
| 2 | lambdas and closures (a captured `var` becomes a reference cell in the state), interpolation, `Option`/`Either`/`Try`, and trusted models of the Go library functions programs call | in progress (placeholder lambdas, #1323) |
| 3 | generics and the immutable collections, modelled in the prelude | planned |

**Metrics:**
- **Primary:** the examples gala2lean translates whose Lean run agrees with Go: 76 in the
  current baseline. It is a ratchet, and only goes up.
- **Secondary:** how much of a real GALA code base it translates, measured on the
  galop parser generator's sources: 259 of 604 functions and methods translate at the
  last measurement. This measures reach only: a function that translates is not thereby
  compared with Go.

### Schedule

The proof-chain estimates are in weeks of one maintainer working with AI agents, and the
chart runs the proof milestones one after another (M3 needed only M1, so it finished just
ahead of M2). The GoCore and gala2lean bars show order only and carry no estimate; they
run alongside the proof chain. The dates are placeholders that show order and length, not
commitments; a done bar's length shows nothing.

```mermaid
gantt
    dateFormat  YYYY-MM-DD
    axisFormat  %b %Y
    section Proof chain
    M1 fuel adequacy                         :done, m1, 2026-11-15, 1d
    M2 alpha-invariance, T3, T4              :done, m2, 2026-11-16, 1d
    M3 match lowering against galaspec       :done, m3, 2026-11-15, 1d
    M4 GoCore and the Go AST exporter        :done, m4, 2026-11-16, 1d
    M5 reference lowering for S1             :active, m5, after m4, 56d
    M6 per-program translation validation    :m6, after m5, 70d
    M7 S2, methods, Option/Either/Try, generics :m7, after m6, 84d
    section GoCore
    what M5 and M6 need, S1 then S2          :active, g1, after m4, 126d
    cheap gaps by stop count                 :g2, after g1, 84d
    section gala2lean
    phase 1, S1                              :done, l1, 2026-11-15, 1d
    phase 2, S2 and Go library models        :active, l2, after l1, 90d
    phase 3, generics and collections        :l3, after l2, 90d
    section Spec coverage
    S2 rest, S3, FuzzPrograms oracle switch  :c1, 2026-11-23, 120d
```

| Milestone | Size | Done when |
|---|---|---|
| M1 | 2–3 weeks | Done: T1 is proved, pinned in `Statements.lean` and listed in COVERAGE.md. |
| M2 | 6–8 weeks | Done: T2, T3 and T4 are proved for the subset galaspec models, and the metamorphic renaming generator's local renamings are checked against T2 by a checker proved sound. |
| M3 | 3–4 weeks | Done: the toy source semantics is gone; the `match` lowering was proved against galaspec for every S1 pattern form (`lowerMatch_correct`), on an abstract layout; retired at M5 step 4d. |
| M4 | 5–8 weeks | Done: GoCore runs the transformer's actual output for the S1 corpus and agrees with galaspec and with `go run` on it (tested). |
| M5 | 6–9 weeks | The reference lowering covers everything the transformer emits for S1, and its correctness theorem is proved for every program it lowers. |
| M6 | 8–12 weeks | The validator's soundness theorem is proved, and CI validates every S1 program in the corpus, listing the ones it rejects and why. |
| M7 | 2–4 weeks per construct family | Each family is in galaspec, GoCore, the reference lowering and the validator. |

**Risks:**
- **The spec is wrong.** Mitigation: the three-way check against `.out` files; a reviewer
  reads every definition next to `docs/GALA.MD`.
- **Model drift.** galaspec, GoCore, the reference lowering and the transformer can each
  change without the others. Mitigation: the differential run compares galaspec and
  GoCore with `go run` on every formal-relevant PR; the validator rejects output that no
  longer fits the reference lowering, naming the construct, instead of passing it.
  Since M5 step 4d there is one GoCore semantics, M4's whole-program one; M3's fragment
  is retired.
- **GoCore's fidelity to Go is assumed, not proved.** Mitigation: GoCore runs next to
  `go run` on the transformer's output for every program in the corpus, and the
  assumption is listed in [What is trusted](#what-is-trusted).
- **Proof effort is underestimated.** Mitigation: each milestone states its claim on its
  own, and testing against the spec delivers value without the proofs.
- **Language churn.** Mitigation: the spec covers a stated subset; new features start as
  `UNSUPPORTED` and are reported, not hidden.
- **Lean expertise.** Mitigation: no Mathlib; plain functional definitions in the style
  of the prototype. AI agents write most proofs, and the kernel checks them; statements
  are pinned so a proof cannot be quietly weakened.
