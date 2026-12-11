# formal/: the Lean semantics of GALA

This directory holds a machine-checked definition of what GALA programs mean, written in
[Lean 4](https://lean-lang.org). The design, plan and rules are in
[docs/FORMAL_SEMANTICS.MD](../docs/FORMAL_SEMANTICS.MD). What is covered today is in
[COVERAGE.md](COVERAGE.md).

It is a Lake project with no dependencies (no Mathlib). It also builds with Bazel through
[rules_lean](https://github.com/martianoff/rules_lean), but only on request (see
[Building with Bazel](#building-with-bazel)). Nothing here is part of the `gala` CLI or a
GALA release.

## What is modelled

- **`galaspec`, the reference interpreter for subset S1 and part of S2**: the executable
  semantics of int/bool/string operators, `val`/`var`, blocks, `if`, functions and
  recursion, structs, sealed types, `match`, `Println`/`Print` and, from S2, interpolated
  strings `s"..."`, lambdas and closures, named arguments and default values. It reads a program as Core JSON (written
  by `internal/formal/coreexport`) and prints what the program prints, plus how it ends.

  ```mermaid
  flowchart LR
      J[Core JSON] --> D[Gala/Json.lean<br/>decode]
      D --> S[Gala/Syntax.lean<br/>surface AST]
      S --> E[Gala/Eval.lean<br/>big-step, fuel]
      SC[Gala/Scope.lean<br/>name resolution] --> E
      E --> P[Gala/Print.lean<br/>Println / Print]
      E --> O[stdout + outcome]
  ```

- **The reference lowering (M5)**, `Gala/M5/`: a lowering of galaspec's syntax into GoCore
  for whole programs (`Gala/GoCore/`, below), in the gala CLI's shapes, proved to preserve
  meaning for every program it lowers (`calls_correct`). It covers call-free expressions,
  `val`/`var`, `if`, blocks, calls and recursion, structs and sealed values, and a tail
  `match` (extractor, literal and catch-all arms, guards). M3's earlier `match` model, on a
  fragment of Go with an abstract sealed layout, was retired at M5 step 4d.
  [COVERAGE.md](COVERAGE.md#what-is-proved) states each theorem and what it rests on.

- **gala2lean's prelude and proofs**, `Gala/Gala2Lean/`: the runtime model that the Lean
  `internal/formal/gala2lean` writes for a GALA program imports, and theorems about one
  such translation (see [gala2lean](#gala2lean-a-third-oracle)).

[COVERAGE.md](COVERAGE.md) lists what is modelled, tested and proved.

```mermaid
flowchart LR
    S[galaspec<br/>a lowered program] -->|lowerProg| T[GoCore for whole programs<br/>the CLI's shapes]
    T --> OK[same result, bound and divergence<br/>calls_correct, calls_diverge]
    W[#996's witness program] --> V[galaspec 10, GoCore 10<br/>w996_spec_10, w996_gocore_10]
    L[leaky shape, hand-written Go] --> G[go run prints 6<br/>fixture match_leaky]
```

Each definition's doc comment says what it models, and each file's header names the
`docs/GALA.MD` sections it reflects.

## Layout

| Path | Purpose |
|---|---|
| `lean-toolchain` | The pinned Lean version. elan reads it locally; CI also needs its SHA-256 in `formal.yml` (see below). |
| `lakefile.toml` | The Lake project: the library `Gala`, built from `Gala.lean` and every file under `Gala/`, and the executables `galaspec`, `galaspec-tests` and `gocore`. |
| `Gala/GoCore/`, `GoCoreMain.lean` | GoCore for whole programs (M4): the Lean model of the Go the transpiler emits, and `gocore run [--fuel N] prog.json`, which runs a GoCore JSON document (`internal/formal/gocoreexport`) and reports like galaspec: stdout, then on stderr `gocore: panic: <text>` for a panic and `gocore: outcome=ok|panic|fuel|unsupported:X|stuck|malformed` (exit 0, 1, 2, 3, 5, 4). Its fixtures are `tests/gocore/` (`gocore_tests.sh`; regenerate them with `tests/gocore/regen.sh`). See [COVERAGE.md](COVERAGE.md#gocore-the-go-the-transpiler-emits-m4-in-progress). |
| `lake-manifest.json` | Lake's lock file; empty while there are no dependencies. |
| `BUILD.bazel` | The Bazel build of the same modules, with rules_lean. Hand-written; gazelle skips `formal/`. |
| `lean.bzl` | Wrappers of the rules_lean rules that put every Lean target behind `--config=formal`. Load Lean rules from here, not from `@rules_lean`. |
| `Gala.lean` | Root module, for `import Gala`. It imports every module, so it comes last in `GALA_SRCS` in `BUILD.bazel`. Lake and the Lake proof check find modules by directory, not through it. |
| `Gala/*.lean` | The models and proofs. `Syntax`, `Json`, `Exact` (exact arithmetic on constants), `Const` (compile-time evaluation of constant expressions), `Scope`, `Eval`, `Print`, `AlphaCheck` (the renaming checker) and `Cli` are galaspec, `Main` its executable, `Theorems`, `Fuel` (T1), `Defaults` (T4), `Order` (T3) and `Alpha`, `AlphaStep`, `AlphaEval`, `AlphaConst` and `AlphaProg` (T2) the theorems about it, `M5/SpecPure`, `M5/Bits` and `M5/Expr` M5's reference lowering of call-free expressions and its proof, `M5/Stmt` and `M5/StmtOrder` that of `val`/`var`, `if` statements and blocks, and the orders of evaluation it holds for, `M5/SpecRun` equations that run galaspec's evaluator one step at a time, for the instances, `M5/Call`, `M5/CallOrder` and `M5/CallInst` that of direct calls, `return` and `if` used as a value (Go's IIFE), its orders and its instances, `M5/IifeInst` the IIFE's instances on the transpiler's shapes, `M5/Loop` and `M5/LoopInst` the self-tail-call loop and its instances, `M5/GoFuel` and `M5/GoFuelInst` GoCore's fuel adequacy and its instances, `M5/Prog` and `M5/ProgInst` the lowering of a whole program and its instances, `M5/ProgMethods` a lowered program's methods and struct fields by name and its fit check over them (`fitsAll_of`), which the instances' `lowerProg` proofs use, `M5/DivBase`, `M5/DivExpr`, `M5/DivStmt`, `M5/DivTail`, `M5/DivLoop` and `M5/DivMain` the lower bound on GoCore's steps and the divergence theorem, `M5/DivInst` their instances, `M5/UnapplyDecl`, `M5/MatchGo` and `M5/MatchDiv` the lowering of a tail `match` (the generated declarations it calls, its simulation and its step bound), `M5/MatchInst` its instances, `M5/GuardInst` a guarded `match`'s instances (#996's witness program), `M5/LitGo`, `M5/LitDiv` and `M5/LitInst` a `match` on an `int`, `bool` or `string` (its simulation, its step bound and its instances), `M5/RetMatchInst` the instances of `return x match {..}`, `M5/PrintGo` `fmt.Println` against galaspec's `Println` on base values, `M5/SprintfGo` `fmt.Sprintf` against galaspec's interpolation, `M5/InterpInst` the interpolation's instances, `M5/MainGo` and `M5/MainInst` the lowering of `main` with `Println`, its proof and its instances, `M5/MainDiv` `main`'s step bound, `M5/Program` and `M5/ProgramInst` the lowering of a whole program with `main`, the whole-program theorems (the M5 statement) and their instances, `Statements` the pinned statements of the required theorems. |
| `Gala/Gala2Lean/` | gala2lean's prelude (`Prelude`), a translation it wrote (`Examples/`) and theorems about it (`Theorems`); see [gala2lean](#gala2lean-a-third-oracle). |
| `tests/` | galaspec's tests: `GalaTests.lean`, Core JSON fixtures with their expected `.out` and `.outcome`, the GALA sources in `tests/src/`, and `export.sh`, which re-exports the fixtures. |
| `galaspec_tests.sh` | Runs the galaspec fixture tests under Bazel, from `formal/` in the runfiles. |
| `scripts/ProofCheck.lean` | The proof check (below). |
| `scripts/CallCount.lean` | How much of a corpus of Core JSON M5 steps 3a to 5a2 lower, by reason (`main` on its own), how many whole programs `lowerProg` lowers, how many `lowerProgram` lowers with `main` and how many declare a package-level variable (formal/COVERAGE.md). |
| `COVERAGE.md` | What is modelled, tested and proved, and (generated by `bazel run //internal/formal/ownershipcov/update`) why pointers are not unique under the ownership analysis. |

## Building

Install Lean with [elan](https://github.com/leanprover/elan). It reads `lean-toolchain`
and fetches that version from Lean's official releases. Then, in this directory:

```shell
lake build --wfail                         # build and check every proof; warnings fail
lake env lean --run scripts/ProofCheck.lean  # fail on sorry or non-standard axioms
```

The proof check is needed because Lean only *warns* when a proof uses `sorry`. The script
imports every module of the library and fails if any declaration depends on `sorry` or on
an axiom other than `propext`, `Quot.sound` and `Classical.choice`, private declarations
included. It also fails if a theorem that COVERAGE.md calls proved is missing. Each such
theorem's statement is also restated in `Gala/Statements.lean` and checked against its
proof there, so changing one fails `lake build` until that file changes too;
`tools/check_repo_policy.sh` checks that every one is restated. The definitions a
statement mentions are not pinned that way. Run
`lake build` first: the script checks the built modules, so it fails without a build and
checks old code after a stale one.

CI runs both, and the galaspec tests below, in
[`.github/workflows/formal.yml`](../.github/workflows/formal.yml) on every pull request
that touches `formal/`. It does not use elan: it downloads the release `lean-toolchain`
pins, checks it against a SHA-256 in the workflow, and puts its `bin/` on `PATH`. Bumping
`lean-toolchain` therefore needs the new release's Linux SHA-256 added to the workflow;
without it the job fails. Lake is the primary build; the Bazel build below is the second
path.

## Running galaspec

```shell
lake build galaspec
lake exe galaspec run prog.json             # or .lake/build/bin/galaspec run prog.json
lake exe galaspec run --fuel 100000000 prog.json
```

`prog.json` is a Core JSON document. To export one from GALA source, from the repository
root:

```shell
bazel run //internal/formal/coreexport/galacore -- "$PWD/main.gala" > prog.json
```

galaspec prints the program's output on stdout, exactly, and on stderr ends with the
line `galaspec: outcome=<outcome>`. The exit code says the same:

| Exit | Outcome | Meaning |
|---|---|---|
| 0 | `ok` | The program ran to the end. |
| 1 | `panic:CLASS` | It panicked. CLASS is `match` (no arm matched), `divide` (integer division by zero), `index` or `other` (a negative shift count). |
| 2 | `fuel` | It used up its steps (10^6 unless `--fuel N`). Inconclusive, never agreement. |
| 3 | `unsupported:KIND` | Execution reached a construct outside S1. KIND is the exporter's `unsupported` name, or one listed in [COVERAGE.md](COVERAGE.md#where-galaspec-stops). |
| 4 | `malformed` | The input is not a Core JSON document of the version galaspec reads, or the command line is wrong. |

The line before the outcome line, when there is one, says more: the panic message, or
what was unsupported.

```shell
lake exe galaspec alpha a.json b.json
```

decides whether `b.json` is `a.json` with its local binders renamed as T2 covers
(`alphaCheck`): it prints `galaspec: alpha=related` and exits 0, or `galaspec:
alpha=unrelated` and exits 1 (`galaspec: alpha=malformed` and 4 for input it cannot
read). `related` is sound (`alphaCheck_sound`): the two programs then print the same
output and end the same way.

### Tests

```shell
lake exe galaspec-tests
```

runs every fixture `tests/<name>.json` and compares its output and outcome with
`tests/<name>.out` and `tests/<name>.outcome`. After changing the exporter or a source in
`tests/src/`, re-export the fixtures with `formal/tests/export.sh` from the repository
root, and check any changed `.out` against `gala run`.

## Building with Bazel

The same modules also build with [rules_lean](https://github.com/martianoff/rules_lean),
a dev dependency in `MODULE.bazel`. Its Lean targets are **opt-in**: they build only under
`--config=formal`. From the repository root:

```shell
bazel test --config=formal //formal/...   # build every module, check the proofs, test galaspec
```

No elan is needed: rules_lean downloads the Lean release that `MODULE.bazel` pins (the
same version as `lean-toolchain`) from Lean's official release hosts and verifies its
checksum. The download is about 600 MB and unpacks to 3.3 GB in each Bazel output base, so
it happens only under `--config=formal`. Without the config, `bazel build //...` and
`bazel test //...` skip the Lean targets and never download Lean. Switching the config
on and off in one output base makes Bazel discard its analysis cache each time.

The Bazel build is held to the same rules as Lake's: every library is built with
`warnings_as_errors` (`formal/lean.bzl` sets it), like `lake build --wfail`, and
`//formal:proofs` checks what `scripts/ProofCheck.lean` checks, with one difference: it
skips compiler-generated auxiliary declarations (`_proof_1` and the like), whose axioms
show up in the declarations that use them.

| Target | What it is |
|---|---|
| `//formal:gala` | `lean_library` of what `import Gala` covers: every module under `Gala/` except `Main`, built on `:galaspec_lib` (the interpreter modules that `galaspec` and its tests link). Module names are `Gala.X`, as with Lake. |
| `//formal:proofs` | `lean_proof_test` over every module under `Gala/`: fails on `sorry` and on axioms other than `propext`, `Quot.sound` and `Classical.choice` in any declaration, private ones included, and when a theorem in `REQUIRED_THEOREMS` (the ones COVERAGE.md calls proved) is missing. `tools/check_repo_policy.sh` keeps that list equal to `requiredTheorems` in `scripts/ProofCheck.lean`. |
| `//formal:galaspec` | `lean_binary` of `Gala.Main`: the same `galaspec` as `lake exe galaspec` (`bazel run --config=formal //formal:galaspec -- run "$PWD/prog.json"`; `bazel run` starts it in its runfiles, so pass an absolute path). |
| `//formal:galaspec_tests` | Runs the fixtures in `tests/`, like `lake exe galaspec-tests`. |
| `//formal:galaspec_cli_test` | Checks the command-line contract the differential harness relies on (exit code and outcome line on a panic, deep recursion with `--fuel`), like the smoke steps of the Lake job. |
| `//formal:gocore`, `//formal:gocore_tests`, `//formal:gocore_fuel_test` | `lean_binary` of `GoCoreMain`, the same `gocore` as `lake exe gocore`, and its fixtures in `tests/gocore/`; the `fuel` fixture, which runs the default budget out, in a target of its own. |

The differential run uses `//formal:galaspec` under the config, so it too needs nothing
but Bazel:

```shell
bazel test --config=formal //internal/formal/difftest/differential:differential_test
```

To use another galaspec, e.g. a Lake-built one, run it without the config and pass
`GALA_SPEC_BIN` (with `--test_env=GALA_SPEC_BIN`). It also overrides the Bazel-built one
under the config, but the config builds that one anyway.

**Adding a module:** add the file under `Gala/` and to `BUILD.bazel`: to `GALASPEC_SRCS`
if galaspec needs it, otherwise to `GALA_SRCS` before `Gala.lean`; in both, after the
modules it imports (rules_lean compiles `srcs` in order). Loading `//formal` fails if a
module under `Gala/` is in neither list.
**Changing the Lean version:** change `lean-toolchain` and `lean.toolchain(version = …)`
in `MODULE.bazel` together (`tools/check_repo_policy.sh` fails if they differ); rules_lean
must know the version.
**Proving a theorem COVERAGE.md lists:** add it to `requiredTheorems` in
`scripts/ProofCheck.lean` and to `REQUIRED_THEOREMS` in `BUILD.bazel`.

## gala2lean: a third oracle

galaspec is GALA's definition, written by hand. `internal/formal/gala2lean` is a second,
mechanical account: a deterministic translator from a program's Core JSON to ordinary
Lean 4 definitions, one per GALA function, which Lean runs and which can be reasoned
about like any Lean code. It does not replace galaspec; the differential run compares
both with the real transpiler and Go.

```mermaid
flowchart LR
    SRC[GALA program] --> EXP[core exporter] --> J[Core JSON]
    J --> SPEC[galaspec] --> V{compare}
    J --> G2L[gala2lean] --> LEAN[Lean module<br/>imports Gala/Gala2Lean/Prelude] --> RUN[lean --run] --> V
    SRC --> TR[transpiler + go build] --> V
```

- **Provable output.** Every function is a `def` in `Gala.Gen.Prog St`, which is
  `ExceptT Panic (StateT St Option)`: the state holds the printed output and the
  package-level variables, a panic keeps the state, and `none` is divergence, as in
  Aeneas. A function that recurses (alone or with others, in a `mutual` block) is
  defined by `partial_fixpoint`, so it has equations; no definition is `partial`. Where
  `partial_fixpoint` cannot prove a function monotone, the run reports that function by
  name (`monotonicity:<function>`) instead of falling back to `partial`.
- **Proofs about generated code.** `Gala/Gala2Lean/Examples/Match.lean` is the
  translator's output for `tests/src/match.gala`, unedited (a test fails when it differs
  from what the translator writes); `Gala/Gala2Lean/Theorems.lean` proves `eval_total`
  about it. Regenerate it after changing the translator:

  ```shell
  bazel run //internal/formal/gala2lean/cmd/gala2lean -- -namespace Gala.Gala2Lean.Examples.Match \
      "$PWD/formal/tests/src/match.gala" > formal/Gala/Gala2Lean/Examples/Match.lean
  ```

- **Deterministic.** The same Core JSON gives byte-identical Lean (tested on every
  example).
- **Nothing dropped.** A construct outside what it translates is reported, by name and
  position, for each declaration it occurs in, and nothing is written. A top-level
  declaration it does not translate (an `import`, a generic type) means nothing until a
  name refers to it, and every name it cannot resolve is reported, as that declaration's
  construct; in a program that declares methods, only `int`, `string` and `bool` values
  may be printed or compared with `==` (a `String` or `Equal` method would change them).

To run one program:

```shell
bazel run //internal/formal/gala2lean/cmd/gala2lean -- -main "$PWD/main.gala" > Main.lean
lean -o lib/Gala/Gala2Lean/Prelude.olean Gala/Gala2Lean/Prelude.lean   # once, from formal/
LEAN_PATH=$PWD/lib lean --run Main.lean
```

The tests: `bazel test //internal/formal/gala2lean:gala2lean_test` (no Lean: determinism,
the committed translation, unsupported constructs), and, with Lean,
`bazel test --config=formal //internal/formal/gala2lean:lean_test`, which runs every
fixture in `tests/src` through the translation and Lean and compares it with the
fixture's `.out` and `.outcome`. The differential run uses the same `lean` (or
`GALA_LEAN_BIN` without the config).

### What gala2lean trusts

A gala2lean result is only as good as these parts. None of them is the transformer.

| Component | Why it is trusted | Mitigation |
|---|---|---|
| The translator, `internal/formal/gala2lean` | Its rules decide what each Lean definition means | Every rule is mechanical and listed in its package doc; the output is compared with galaspec and with Go on every translated example |
| The prelude, `Gala/Gala2Lean/Prelude.lean` | It models Go's `int64` division and shifts, panics, how `Println`/`Print` lay out values, the immutable collections' functions, `Option`/`Either`, and the trusted Go models below | About 600 lines, each function citing the code it models; independent of galaspec's `Print.lean`, so a mistake in either shows up as a disagreement |
| The trusted Go models (`gofuncs.go` and the prelude's `go*` functions) | Each says what a function of Go's standard library does, after the Go 1.25.5 source: the assumption that `fmt.Println` and `fmt.Print` on `int`, `string` and `bool` print as the prelude's `Println` and `Print`, and prelude code for `strings`' `HasPrefix`, `HasSuffix`, `TrimPrefix`, `TrimSuffix`, `Contains`, `ReplaceAll`, `Repeat`, `NewReplacer(...).Replace` and `strconv.Itoa`, which match characters where Go matches bytes (equal on valid UTF-8, which every translated string is) | Tested on the examples the differential run compares with `go run`, and on `testdata/go_fmt.gala`, `testdata/go_strings*.gala` and `testdata/go_replacer*.gala`, whose output the gala CLI printed (but for `go_replacer_unsupported_empty`, whose `.out` is the Lean run's output before it stops, a prefix of Go's); none is proved |
| Go's `go/constant` (the pinned toolchain's) | gala2lean folds literal-only operator trees with it (`constfold.go`), with the type checker's limits (512-bit integers, shift counts up to 1074), as Go's type checker evaluates untyped constants | It is the code Go itself uses; the two limits are restated from go/types and pinned by unit cases; tested in `testdata/constants.gala` and `examples/constant_expressions.gala` against `go run` |
| The shared front end: galop parser, interpolated-string splitter, Core JSON exporter and the analyzer's literal hints | gala2lean and galaspec read the same Core JSON | As for galaspec (docs/FORMAL_SEMANTICS.MD, "What is trusted") |
| The Lean kernel and compiler | Lean checks the theorems and runs the programs | none needed |

A theorem about a translation, such as `eval_total`, holds for the translation under the
prelude's model. It says nothing about the Go build, which is tested, not proved.

## Honest coverage

These rules apply to every doc, release note and PR that mentions this work:

- **"Proved"** means a kernel-checked theorem, with no `sorry` and only Lean's standard
  axioms, and always comes with what it is about: the spec, a lowering model, or one
  program's translation. Nothing else is called proved.
- **"Tested against the spec"** means differential results: generated programs and
  examples agree with the spec ([COVERAGE.md](COVERAGE.md) lists them).
- Neither word is used for constructs outside the modelled subset.
- We never claim the transpiler is verified. A lowering model proves what a correct
  lowering must do, not that the transpiler does it.
- For gala2lean, a program is **translated** when gala2lean writes Lean for it, and
  **agrees** when that Lean prints what the Go build prints. Neither says the program or
  the transpiler is verified.

## Licensing

The files here are licensed like the rest of the repository. Lean is Apache 2.0, but its
release binaries bundle LGPL components, so:

- No Lean-built binary ships in GALA releases, the CLI, Docker images or the playground.
- The Lean toolchain is never vendored, committed, mirrored or re-hosted. CI and
  rules_lean fetch it from Lean's official releases and check a pinned SHA-256.
- Lake dependencies must be Apache 2.0, MIT or BSD.
- No committed file holds Go's own standard-library source, whole or re-encoded: GoCore
  runs some of it (`gocoreexport.RunnableStdlib`), always read at test time from the
  pinned toolchain's GOROOT, never from a fixture. `TestGoCoreFixturesFresh` checks
  that each GoCore fixture is the export of its own program, which adds no
  standard-library package; copying such source into a fixture's program is up to
  review. The standard library is tested through examples the differential run
  exports.

Details are in the "Licensing" section of the design.
