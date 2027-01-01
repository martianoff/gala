# Coverage of the Lean semantics

Written by hand, except two generated sections at the end: "Differential testing", which a
differential run generates (see [docs/FORMAL_SEMANTICS.MD](../docs/FORMAL_SEMANTICS.MD#coverage)), and
"Ownership", which `bazel run //internal/formal/ownershipcov/update` generates.

The tiers mean exactly this:

- **Modelled:** the construct is in a Lean model. For the reference interpreter
  (`galaspec`), programs using it run.
- **Tested against the spec:** generated programs and examples using it agree with the
  spec; the "Differential testing" section lists them. The fixture tests below are
  regression tests of the interpreter, not differential results.
- **Proved:** a kernel-checked theorem, with no `sorry` and only Lean's standard axioms,
  covers it.

## The reference interpreter: subset S1 and part of S2

`galaspec` (`Gala/Syntax.lean`, `Json.lean`, `Scope.lean`, `Eval.lean`, `Print.lean`,
`Cli.lean`) models subset S1 of the design, and the parts of S2 listed after it.

| Construct | Modelled | Tested against the spec | Proved |
|---|---|---|---|
| `int` literals (decimal, `0x`, `0b`, `0o`) and `+ - * / % << >> & \| ^ &^`, unary `- + ^`: Go's int64, wrapping; `/` and `%` truncate; division by zero is `panic divide`; a negative shift count is `panic other` | yes | no | no |
| `bool` literals, `! && \|\|` (short-circuit), comparisons | yes | no | short-circuit only (T3b) |
| `string` literals, `+`, comparisons (byte order) | yes | no | no |
| `==`/`!=` on structs, sealed values and tuples, by value | yes | no | no (tested only: M3's proof (`valEq_enc`) related galaspec's `==` to Go's on an abstract sealed layout the transformer does not emit, and was retired at M5 step 4d) |
| `val`/`var` (several names, tuple destructuring), `=`, `+= -= *= /=`, `++`/`--`, assignment to `var` struct fields | yes | no | that `op=` reads its target before the right side runs (T3d) |
| `var x T` with no value: the type's default value (docs/GALA.MD, "Default Values"): Go's zero value for `int`, `bool`, `string`; a struct's fields, and a sealed type's default case's, each at its declared default, else at its type's default value. The declared defaults are evaluated for each name anew, in field order and depth first, with no local in scope, as the transpiler writes the value out at each use | yes | no | no |
| Package-level `val`/`var`, initialized in Go's dependency order (a declaration with no value depends on what its type's declared field defaults refer to, and a construction on those in the default values of the fields it leaves out) | yes | no | no |
| Blocks and their scopes, shadowing | yes | no | no |
| `if` statement and expression, `return`, trailing-expression results | yes | no | no |
| Top-level functions and recursion | yes | no | no |
| Structs (block and shorthand), construction, field access | yes | no | no |
| Sealed types, construction, the default case as the default value | yes | no | no |
| `match`: wildcard, binding, literal, tuple, nested variant and struct extractor patterns, stable identifiers, guards; arms in order, subject evaluated once, binders scoped to their arm, first failing sub-pattern stops the rest, no arm ↦ `panic match` | yes | no | sub-patterns stop at the first failure; a failed arm leaves only its guard's effects; the first matching arm runs (T3e, T3f) |
| `match` lowered to Go, the forms M5 lowers: a tail `match` (or `return x match`) on a sealed value with arms that are a case's extractor with binders or `_`, a bare case without fields, a catch-all `_` or a binder, a guard on an extractor arm whose guard and body read every binder; a tail `match` on an `int`, `bool` or `string` with literal arms (guarded or not), guarded `_`s and a last catch-all | yes | no | the lowering to GoCore for whole programs, in the CLI's text, preserves meaning (M5 steps 4c1 to 4c2c: `pats_correct`, `guardArm_sim`, `lits_sim`, `retMatch_sim`, through `calls_correct`) |
| `match` lowered to Go, the other forms: stable identifiers, tuple patterns, nested extractors, struct extractors, literal sub-patterns, guarded binders on `int`, `bool` or `string` subjects, guarded catch-alls of sealed subjects; a `match` used as a value. Not lowered by M5 either, and never proved: a `match` as a statement, a `match` in a function with a typed `val`, interpolation in an arm, a recursive sealed type or one in a program that declares methods ([the deferred list](../docs/FORMAL_SEMANTICS.MD#track-1-the-proof-chain-critical-path)) | yes | no | no (tested only: M3's proof covered it relative to correctly lowered parts, on an abstract sealed layout the transformer does not emit, and was retired at M5 step 4d) |
| `Println`/`Print` formatting of every S1 value | yes | no | no |
| Strict left-to-right evaluation of operands, arguments and tuple elements | yes | no | the order, given what each part does (T3a, T3c) |
| S2: interpolated strings `s"..."`: parts left to right, each embedded value printed as `Println` prints it; `$$` is `$`; a `%...` after an embedded expression is literal text | yes | no | the order of the parts (T3a) |
| S2: lambdas `(x int) => ...` and closures: captured locals by reference (a `var` is shared with the lambda), a block body's trailing expression is its result where the context or a declaration gives a result type, and with none a trailing value is a compile error and the block is void unless it `return`s a value, `return` ends the lambda; top-level functions as values; function types; calling a function value, a function-typed field, or a call's result | yes | no | capture of the scope only |
| S2: named arguments and default values of parameters, struct fields and case fields: arguments evaluated in the order written, then passed in parameter order; each left-out parameter's default evaluated after them, in parameter order, in the callee's scope (a function's default sees the parameters before it, a field's default no field); a left-out field without a declared default (which a constructor call may leave out, among the types declared in GALA, only for a block-form `type T struct`: for a shorthand struct or a case GALA rejects it, GALA-E0045, a static check galaspec leaves to the type checker) takes its type's default value, its declared defaults evaluated in its turn, with no local in scope | yes | no | the defaults phase (T4): it does not read the caller's locals, and each default's frame binds exactly the earlier parameters; the order: written arguments, then defaults in parameter order (T3c, for calls whose every left-out parameter or field has a declared default) |

An operator expression of literals only is a Go constant expression, evaluated exactly at
compile time (#1237): `(1 << 70) >> 68` is `4`. galaspec folds each one before it runs a
program (`Gala/Const.lean`). Within such an expression, a division by zero, a negative
shift count, a value of 512 bits or more and a shift count above 1024 (bounds of the
model, within gc's), all of which Go rejects at compile time, stop a run that reaches
them `unsupported`; so does a result that does not fit `int`. None is ever wrapped. A
division of a variable by the literal `0` is not a constant expression, and stays a
run-time panic.

`int64` is accepted as a type and means the same as `int`. Every other numeric type is
outside S1 and reported as unsupported.

galaspec tries a `match`'s arms in order and does not check which arms can be reached, so
it runs programs GALA rejects with GALA-E0141 or GALA-E0006 (an arm after an unguarded
arm that matches every value) and never reaches that arm. Such a run says nothing about
GALA. M5's lowering refuses an arm after an unguarded catch-all, so its `match` theorems do not cover them.

### Printing

A shorthand struct prints as `Pt(1, 2)`, through the `String` method GALA generates for
it (docs/GALA.MD, "How Values Print"). A block-form struct (`type T struct { ... }`) prints
what Go's `fmt` prints for it: `{1 2}`, `{1}` for a lowercase `val` field (its
`Immutable` wrapper, whose `Format` method `fmt` cannot call through an unexported field),
and for a sealed value reached through such a field, its Go layout. `Gala/Print.lean`
models both.

### Where galaspec stops

A run ends `unsupported:<kind>` when it reaches:

- an `unsupported` node of Core JSON: the kind is the exporter's name (`lambda`,
  `import`, …);
- a name that resolves to nothing: the kind of the first top-level declaration outside
  S1 if there is one (most often `import`), else `unresolved-name` (Go builtins such as
  `println` or `len`, std names such as `Some`);
- a method call or method value: `method-call`, `method-value` (the generated `Copy` and
  `Equal` included);
- a local `func` or `struct` declaration (`local-func`, `local-struct`); a struct or
  variant constructor used as a value (`func-value`); a placeholder lambda `_ * 2`
  (`placeholder-lambda`); a plain expression passed as a by-name argument, which only a
  typed `func() T` parameter turns into a thunk (`by-name-arg`); the zero value of a
  function type, `nil` (`nil`); a lambda parameter with a default (`param-default`); a
  named argument to a function value (`named-arg`); a positional argument after a named
  one (`positional-after-named`); a type outside S1 (`type-<name>`); an
  integer constant outside int64 (`int-constant-overflow`), a constant division by zero
  (`constant-division-by-zero`), a negative constant shift count (`constant-negative-shift`)
  or a constant beyond the model's bounds (`constant-too-large`); a cycle in package-level
  initialization (`init-cycle`); a program without `main` (`no-main`);
- an import, before anything runs (`import`; `blank-import` for `import _ "pkg"`): it
  runs the package's initializers whether or not the run reaches a name of it, and
  galaspec does not model them. A named import of one of a fixed list of packages
  (`Json.noOutputInitImports`, exact paths: Go standard-library packages such as `fmt`
  and `strings`, and GALA's `std` and `collection_immutable`, which the generated Go
  imports for any program using `Option` or `Array`) does not stop the run: they print
  nothing during initialization, which galaspec relies on for the listed paths (for
  the two GALA packages, a gala2lean test checks their package-level initializers). A
  name of such a package still stops the run when it is reached (`import`);
- printing a struct or sealed value in a program that declares methods (a `String`
  method would change the text): `method`; a layout `fmt` would print as a pointer
  address: `print-pointer`;
- anything a program GALA accepts cannot do (a type error, a wrong arity): `stuck`.

### What is tested

`lake exe galaspec-tests` runs the fixtures in [`tests/`](tests):

- 17 programs in `tests/src/` (integer arithmetic, printing, `match`, evaluation order,
  interpolated strings, lambdas and closures, named arguments and defaults, a by-name
  default whose name a caller's local shadows,
  package-level initialization and its order (with defaults that call their own function,
  in a branch that does not run and in one that does),
  scoping, three panic classes, fuel), and a
  document with
  an unknown `core` version, which is malformed.
  Each `.out` is what the program prints when built and run with the `gala` CLI; for
  `panic_match`, which GALA rejects as not exhaustive, it is the spec's own answer.
- 14 S1 examples from `examples/`: 8 run to the end and print the example's `.out`, 2 end
  in fuel after a prefix of it, 4 are unsupported (`println`, `Some`, `Equal`).

Plus `#guard` checks of integer wrapping, literal parsing, print spacing, the decoder's
version check and the command line, run while the tests compile.

## What is proved

The proof checks (`scripts/ProofCheck.lean` under Lake, `//formal:proofs` under Bazel)
fail if a theorem listed here is missing; keep `requiredTheorems` there and
`REQUIRED_THEOREMS` in `BUILD.bazel` in step with this table. Each one's statement is
restated in `Gala/Statements.lean` and checked against its proof, so a changed statement
fails the build until that file changes too. The definitions a statement mentions are not
pinned that way.

| Theorem | Statement |
|---|---|
| `Gala.Spec.capturedEnv_captured` | **Closures capture their scope.** A lambda's call sees exactly the bindings of the scope it was written in, a `var` by the same cell, so each side sees the other's assignments. Stated for scopes whose `var`s are exactly their cells; that evaluation keeps this invariant is not proved. |
| `Gala.Spec.bindDefaults_callerLocals` | **T4, default arguments.** The defaults phase of a call (`bindDefaults`, the second half of `bindArgs`: each parameter the call leaves out takes its default, evaluated in the callee's scope) does not read the caller's locals. Run with any other locals, it gives the same values or the same `Stop` and leaves the same output, heap, package-level variables and steps. When it succeeds, the caller's locals are back as they were. This covers a function's defaults, a field's, and the declared defaults in the default value of a left-out field without one (`Gala/Defaults.lean`). It failed before galaspec resolved a by-name default's bare name in the default's own frame (fixture `default_byname`). Not covered: that a call's written arguments are evaluated first, in the caller's scope, which is `bindArgs`'s definition (an ordering statement belongs to T3). Also not covered: that the caller's locals come back after a panic inside a default, which no run can observe, since nothing catches a panic. |
| `Gala.Spec.defaultFrame_lookup`, `defaultFrame_other`, `defaultFrame_last` | **T4, the frame of a default.** The frame a default value is evaluated in binds exactly the parameters before it: each name to the value of the latest earlier parameter of that name, immutable; any other name, a local of the caller's included, is unbound there. `defaultFrame_other` and `defaultFrame_last` are special cases. That `bindDefaults` evaluates the default for parameter `j` in the frame of parameters `0..j-1`, with the values the call gave them (explicitly or by their own defaults), is its definition. |
| `Gala.Spec.evalList_acts`, `eval_binary_acts`, `eval_tuple_acts`, `eval_interp_acts`, `eval_and_acts`, `eval_or_acts`, `argSlots_eq`, `bindArgs_acts`, `bindDefaults_acts`, `eval_compound_acts`, `compound_eff`, `matchPats_append`, `matchPats_stops`, `evalCases_nil`, `evalCases_nomatch`, `evalCases_guard_false`, `evalCases_guard_true`, `evalCases_match` | **T3, left to right** (`Gala/Order.lean`). Each theorem takes, as hypotheses, what every part does: an `Eff`, a function of the starting state giving the part's result (a value or a `Stop`), the state it leaves and the exact number of steps it spends (`Acts`). Its conclusion is what the compound does, built from the parts in source order: each part runs from the state the one before it left, and none runs after one that stopped. Steps are exact, so no statement holds by running out of fuel. Operand lists (`evalList_acts`; the same for binary operands, tuples and `s"..."` parts). `&&` and `\|\|` run the right operand only when the left one does not decide. A call's written arguments run in written order, named ones included, then each left-out parameter's default runs in parameter order; `argSlots_eq` says which parameter each argument goes to (its position if positional, else the one it names). This is stated for calls whose by-name checks pass in every scope: every argument and default for a parameter that is not `func() T`, and every lambda; a bare function name passed to a `func() T` parameter is not covered. `t op= x` reads `t` before `x` runs, and stores into the state `x` left. Sub-patterns: once one fails, later ones are never tried; in S1 a pattern has no effect, so this matters only for a later sub-pattern that would be `stuck` or `unsupported`. `match` arms: a failed pattern leaves the state unchanged; a false guard leaves its own effects but drops the arm's bindings (stated for a guard that keeps the locals, which every S1 guard expression does, since blocks pop their own scope); a matching arm with no guard or a true guard runs its body and then drops its bindings (#996); with no arm left the match panics. Induction on the arms combines these: the first arm whose pattern matches and whose guard holds is the one that runs. Not covered: `if`, blocks, declarations, `++`/`--`, multi-target `=`, and calls of function values (`callValue`) beyond their arguments. `eval_bool_acts` and an example derive the `Acts` of `true && false` from its literals, so the hypotheses can be met. |
| `Gala.Gala2Lean.Examples.Match.eval_total` | About one program: gala2lean's translation of `tests/src/match.gala`, exactly as the translator writes it, under gala2lean's prelude. Its `eval` (a recursive `match` with a nested pattern, defined by `partial_fixpoint`) never panics or diverges, leaves the state unchanged, and computes the obvious fold over the expression tree. |
| `Gala.Spec.run_fuel_adequate` | **T1, fuel adequacy.** For every program and fuels `n ≤ m`: if galaspec's run with fuel `n` does not end in `fuel`, the run with fuel `m` ends the same way (`ok`, the same panic, `unsupported` or `stuck`) and prints the same output. So an `AGREE` or `DISAGREE` verdict stays the same with any larger fuel budget (a smaller one can turn it into `INCONCLUSIVE`). It says nothing about a run that ends in `fuel`: `INCONCLUSIVE` stays inconclusive. Covers all of `run` (`Gala/Fuel.lean`). |
| `Gala.Spec.lookup_rel`, `resolve_rel`, `matchPat_rel`, `argSlots_rel`, `argSlots_same_rel`, `byNameOk_rel` | **Lemmas for T2** (`run_alpha` below). `Gala/Alpha.lean` defines when one program is another with its binders renamed (`AlphaE`, with `NameR`, `PatR`, `ValR`, `EnvR`, `DeclsR`): a renamed binder is lowercase on both sides, never `_` and never a function, struct or sealed case name (nor a package-level variable's, by `AlphaProgram`); a free name (a builtin included) is bound on neither side; a function's parameters stay distinct and a named argument follows its parameter's new name, a constructor's keeps its field name. Only the shapes the parser produces are related: a declaration as a block statement, a named argument as a call's argument; and binders inside a struct or case field's default are not renamed, and such a default must be related to itself with no local in scope (`FieldR`): it may not pass a named argument whose name the callee's parameter renaming changes. These lemmas show that name lookup, name resolution, pattern matching, binding a function's or a constructor's arguments to its slots and the by-name check give related results on related programs and states, with `stuck` and `unsupported` text the only difference allowed. |
| `Gala.Spec.binop_rel`, `unop_rel`, `fmtVs_rel`, `emit_rel`, `getField_rel`, `setField_rel`, `readPlace_rel`, `assignTo_rel`, `alloc_rel`, `pushAll_rel`, `construct_rel` | **Lemmas for T2** (`Gala/AlphaStep.lean`). The evaluator's steps that evaluate no subexpression give related results on related values and states: operators (the same value, the same panic, or `stuck` on both sides), printing (the same text: closures and functions print as an error, or as `<fn>` inside a generated `String`, on both sides), reading and setting fields, reading a place and assigning to it (locals, cells and package-level variables stay related), binding names (a `var`'s new cell has the same index on both sides) and building a struct or case. Struct and sealed declarations are the same on both sides, so field layout, zero values and type checks are the same functions. |
| `Gala.Spec.eval_alpha` | **A lemma for T2** (`Gala/AlphaEval.lean`). An expression and its renaming (`AlphaE`, under the conditions above), evaluated with related declarations from related states at any depth, give related results: equal scalars, related closures and functions, or `Stop`s of the same kind (the same panic and message, `fuel`, `unsupported` of the same kind, `stuck`, or a `return` of related values), with only the text of `stuck` and `unsupported` allowed to differ. They leave related states: the same output, so what is printed before a panic is the same; related locals, package-level variables and heap; and exactly the same steps left. After a value, the locals are related along the scope the expression started in. This covers every form the relation admits (a declaration only as a block statement, a named argument only as a call's argument), through every function of `eval`'s mutual block (blocks, declarations, `match`, calls of functions, closures and constructors, named arguments and defaults). A whole program's run, which also initializes the package-level variables and calls `main`, is `run_alpha`'s. An `example` applies it to `{ val x = 1; { val x = 2; Println(x) }; Println(x) }` with the inner `x` renamed to `y`. |
| `Gala.Spec.run_alpha` | **T2, alpha-invariance** (`Gala/AlphaProg.lean`). A program and its renaming (`AlphaProgram`) print exactly the same output and end the same way, for every fuel, up to the text of `unsupported` and `stuck` (`OutcomeR`: the same panic class and message, `fuel` on both sides, `unsupported` of the same kind). `AlphaProgram` relates the declarations `run` sees (`collect`), in the same order: functions, structs, sealed types and package-level variables correspond one to one, as do files and declarations within them. The renaming covers local binders only: block declarations, function and lambda parameters, pattern variables. It is capture-avoiding (no reference ends up bound by another binder, and no free name, builtins such as `Println` included, ends up bound by one; shadowing is allowed); a renamed binder is lowercase on both sides, never `_` and never a package-level name (function, package-level variable, struct or case); a function's parameters stay distinct and a named argument at a call of it follows its parameter's new name. Not covered: renaming top-level declarations (their names are equal on both sides), binders inside a struct or case field's default (and such a default may not pass a named argument whose name the renaming changes), and shapes the parser does not produce (a declaration other than as a block statement, a named argument other than as a call's argument). Built on `eval_alpha` for the initializers and `main`, and on the initialization order: `mentions` and `reach` list the same package-level names on both sides (`mentions_alpha`, `reach_alpha`), so `initGlobals` initializes the same declarations in the same order (`initGlobals_alpha`). |
| `Gala.Spec.alphaCheck_sound`, `alphaCheck_run` | **The renaming checker is sound** (`Gala/AlphaCheck.lean`, `Gala/AlphaProg.lean`). `alphaCheck p p'`, a `Bool` function galaspec runs as `galaspec alpha a.json b.json`, accepts only related programs: `alphaCheck p p' = true → AlphaProgram (alphaPkg …) (alphaPm …) p p'`, with the package-level names and each function's parameter pairing computed from the programs; so, by `run_alpha`, the two run the same way (`alphaCheck_run`). Completeness is not claimed: where the relation leaves a choice (a pattern name kept the same that could also count as a renamed one) the checker makes one. `internal/transpiler/fuzz/alpha_check_test.go` runs it on the metamorphic generator's renamings of local binders (`FuzzAlphaRenaming`'s generator, keeping top-level names, on a fixed batch of programs) and on a capturing renaming, which it must reject; two `example`s in `Gala/AlphaProg.lean` decide one accepted and one rejected pair in the kernel. |
| `Gala.M5.eval_pure` | **M5, galaspec's side of a call-free expression** (`Gala/M5/SpecPure.lean`). For an expression of literals, locals, parentheses and unary and binary operators whose names are all locals, galaspec's `eval` runs out of fuel or gives what a step-free program, `pureEval`, gives, and leaves the state the program sees (`Core`) as it was. |
| `Gala.M5.expr_correct` | **M5, step 2a: call-free expressions against GoCore** (`Gala/M5/Expr.lean`). The reference lowering of a call-free expression into GoCore for whole programs (`Gala/GoCore/*.lean`) is correct with respect to galaspec, in GoCore's order of evaluation (left to right, which is gc's for operands that are not calls). The lowering is type-directed: it is given each local's kind (`int`, `bool`, `string`) and accepts an operator only on the kinds Go type-checks it on. For an expression it accepts and with no constant operator node (what galaspec's constant folding leaves), from related states (`LocRel`: each local the lowering knows is bound on both sides to related values of its kind, GoCore's typed; `Predeclared`: nothing shadows `true` and `false`), galaspec's state is unchanged apart from steps and, at every depth from `gdepth e` on, GoCore's evaluation gives a related value (`VRel`: the same `int`, in int64's range, `bool` or `string`, typed or an untyped constant; so `LocRel` assumes each local `int` is in range, as galaspec's always are) of the expression's kind, or the same run-time panic, leaving GoCore's state as it was. Nothing is claimed when galaspec runs out of fuel or stops `stuck` or `unsupported`. Covered: `int`, `bool` and `string` literals (a negative one as Go's `-` of its magnitude), locals, parentheses, unary `-` `+` `^` `!`, `+ - * / %`, the bitwise `& | ^ &^` and `< <= > >=` on `int`s (galaspec computes the bitwise operators through `Int64`, GoCore exactly and then reduced to `int`; they agree through core's `BitVec` lemmas, `Gala/M5/Bits.lean`), `==` and `!=` on one kind, string `+`, the orderings `< <= > >=` on strings (galaspec and GoCore both by code point; that Go's byte order agrees on UTF-8 is GoCore's model, not proved, tested against `go run` on the strings of the GoCore fixture `string_order`), `&&`, `||`. Shifts `<< >>` of a typed `int` by an `int` count, counts of 64 or more and negative ones included (a negative count panics with Go's text on both sides). Not covered yet: a shift of a literal (Go types the untyped constant from its context), a negative constant count (Go does not compile it), and everything with a call (later M5 steps). An instance in the same file meets every hypothesis, on `x + 1`; `inst_bitwise` and `inst_shift` compute each bitwise operator and shift (a typed count, `>>` of a negative, counts of 64 or more, a negative count) on both sides, with the answers Go gives; `inst_strcmp` computes the four string orderings on both sides, with typed and untyped operands. |
| `Gala.M5.stmts_correct`, `block_correct` | **M5, step 2b: `val`/`var`, `if` statements and blocks against GoCore** (`Gala/M5/Stmt.lean`). The reference lowering of a statement list (`lowerSs`) is correct with respect to galaspec, for GoCore's evaluator as it is. The shapes are the transformer's: `val x = e` and `var x = e` (one name, no type) become Go's `var x = e`; an `if` whose branches are blocks, its `else` a block or another `if`, becomes Go's `if`/`else if`; a block becomes Go's block; the expressions are step 2a's. From related states (`Inv`: `LocRel`, equal outputs, `Predeclared`), wherever galaspec's run of the list ends normally, GoCore's run of the lowering, at every depth from `sdepthL ss` on, ends normally in related states with the kinds the list declared (`ResL`: galaspec's locals only extended, both sides' cells only added to); wherever galaspec's run panics, GoCore's panics the same way, with equal outputs. `block_correct` is the same for a block, after which galaspec's locals are those before it. Nothing is claimed when galaspec runs out of fuel, stops `stuck` or `unsupported`, or ends with a `return` (step 2 has none). Not covered: assignments, expression statements, calls (step 3). A local GALA rejects as unused (GALA-E0102) is not excluded: the theorem is about GoCore's semantics, which runs such code. |
| `Gala.M5.stmts_correct_instance` | **The hypotheses can be met:** `val y = x + 1; if (y > 5) { var z = y; if (z > 0) {} } else { val w = 0; if (w > 1) {} }` (a body GALA and Go accept: every local is read) with `x = 5` on both sides, every hypothesis discharged. `inst_spec_ok` shows galaspec's run of it ends normally (computed through `eval`'s unfolding lemmas, as `eval` is well-founded), and `inst_gocore_ok` draws the conclusion: GoCore's run ends normally too, in a state related to galaspec's. `inst_runs` computes GoCore's side (cells `5`, `6`, `6`). |
| `Gala.M5.gc_runsStep2`, `leftToRight_runsStep2`, `hSs_lowered` | **The orders step 2b holds for** (`Gala/M5/StmtOrder.lean`). `RunsStep2AsWritten ord`: in every program, `ord` leaves every function body that is a lowering of step 2 without a shift (`Step2Body`) as written, in its place. A shift can panic with another text than a division, which can trigger gc's rewrite, so bodies with a shift are left to step 3 here. Left to right (the identity) meets it at once. GoCore's model of gc 1.25.5's order (`Order.gc`) meets it: `hSs_lowered` proves that the model's rewrite (`Hoist.hSs`) returns a lowered statement list unchanged in every scope, because none of its statements triggers the rewrite (no call, nothing that changes state, and the only panic is an integer division by zero, whose text is the same wherever it happens). The predicate constrains only step 2's function bodies, and no theorem takes it as a hypothesis yet: step 3's will, widened to the whole program. It is narrower than every order the Go spec allows: an order that copies an `&&` or `||` into a temporary first, as real gc's order.go does, rewrites these statements and is outside it, though here the copy cannot be observed; so the theorem is about the model, not about real gc. That full hoisting agrees with left to right is open and carried to M6, with `untriggered_orders_agree`: it needs a model of real gc's copying. |
| `Gala.M5.calls_correct`, `body_correct`, `stmts3_correct` | **M5, step 3a: direct calls and `return` against GoCore** (`Gala/M5/Call.lean`). The reference lowering of expressions with calls (`lowerC`), statements with `return` (`lowerSs3`) and function bodies (`lowerBody`) is correct with respect to galaspec, for GoCore's evaluator as it is. A call is of a top-level function whose parameters and result are `int`, `bool` or `string`, with positional arguments, one for each parameter (no named argument, no default, the subjects of later steps); `= e` is Go's `return e`, a block body its statements and `return` of its last element; `return e` inside a body is Go's `return`. `FunRel` says GoCore's package declares each function the lowering calls as the lowering of galaspec's. From related states (`Inv3`: step 2b's `Inv`, every local of both sides one the lowering knows, no package-level variable named as a called function) with no more galaspec steps than GoCore steps: wherever galaspec's run ends with a value, GoCore's run of the lowering, at every depth from `K * d` on (`d` galaspec's depth, `K` at least 11 and at least the GoCore depth of every call-free part, which the lowering at `K` checks; `lowerC_mono` and `lowerBody_mono`: a larger `K` lowers the same, so `K` excludes no program), ends with a related value, both states only gaining cells and GoCore's otherwise unchanged (`GFrame`, a record equality), and GoCore spending fewer steps than galaspec: an expression that ends with a value at least one fewer (`SpentN 1`, strict; an argument list at least one fewer per argument), a statement or body no more (`Spent`), kept through every call: GoCore's one step per call is paid by galaspec's step at the call node, and a body galaspec runs to a value is a step ahead (`body_strict`); a panic is the same panic, with equal outputs; a `return` returns a related value of the result's kind; an expression never ends with a `return` (proved). Nothing is claimed when galaspec runs out of fuel or depth or stops `stuck` or `unsupported`; GoCore never runs out at the depths claimed. The depth bound is per program because a recursive call's GoCore depth is not bounded by the program's text. Proved by induction on galaspec's depth for expressions, argument lists, statements, lists, blocks, `if`s, block bodies and bodies together. |
| `Gala.M5.calls_correct_instance`, `inc_gocore_ok` | **The hypotheses can be met:** `inc(x) = x + 1` called as `inc(5)`, every hypothesis of `calls_correct` discharged (`FunRel`, `Inv3`, the lowering, by computation). `inc_spec_ok` computes galaspec's run (through `eval`'s unfolding lemmas: `eval` is well-founded) to end with `6`, and `inc_gocore_ok` draws the conclusion: GoCore's run of `inc(5)` ends with a related `int`. GoCore's run itself cannot be computed by the kernel here (its tables are hash maps of strings, and `String.hash` is opaque to it). |
| `Gala.M5.gc_runs3`, `leftToRight_runs3`, `canon_eq` | **The orders step 3a holds for** (`Gala/M5/CallOrder.lean`). `Body3` (decidable): no statement in which an operand that may panic (`/` or `%` by a non-literal, a shift by a non-literal count) precedes a call in the same operand list, a call's arguments being a list of their own, computed on `canon`, the events GoCore's model of gc reads in a scope the body fits. `canon_eq` proves that bridge: in a scope where no name the body reads may be changed by a call and every name it calls is a call of a single-result function (`FitsE`), `Hoist.scanE` is `canon`. `RunsAsWritten3 ord`: `ord` leaves in place every `Body3` function body that fits the scope gc's rewrite gives it (`gcScope`, `FitsSs`); `gc_runs3` proves `Order.gc` does, `leftToRight_runs3` left to right. `gc_runs3` holds for bodies that fit their scope; that lowered programs' bodies fit is owed by step 3d (from `FunRel` and the program's tables). The result is about GoCore's model of gc 1.25.5, not real gc, which copies every call into a temporary; that full hoisting agrees with left to right is carried to M6, which needs a model of that copying. The reads-a-changeable-variable half of the trigger is ruled out by `FitsSs` (owed by 3d), not proved here. |
| `Gala.M5.ordProg_gc`, `body3_div_call`, `body3_div_arg_call`, `body3_div_inside_call` | **The order result can be met:** on a program of a recursive `fact` (`if n <= 1 { return 1 }; return n * fact(n - 1)`) and `g(x) = fact(x) + 1`, both bodies are `Body3` and fit the scope gc's rewrite really builds for them (computed from the program), so `gc_runs3` leaves them in place; a `#guard` runs `Order.gc` on the program and compares (an evaluation, not a proof: the kernel cannot run it). `x / z + f(x)` and `g(x / z, f())` are not `Body3` (gc calls first, so a division by zero would come after the call's effects); `f(x / z) + g()` is (the division runs before `f` in both orders). The GoCore fixture `eval_order_call` pins the first against `go run`: `f` runs, printing, before the division panics. |
| `Gala.M5.calls_correct`, `body_correct`, `stmts3_correct` (step 3b) | **M5, step 3b: `if` used as a value, Go's IIFE** (`Gala/M5/Call.lean`). The same three theorems, for a lowering widened to `if` used as a value: as an expression it is Go's function literal called at once, `func() T { if c { T(a) } else { T(b) } }()`, each arm its tail (`tailOf`: its statements, then `return` of its last value; an arm that is an `if` is `{ if .. }`); a function's last value that is an `if` is that tail itself, with no IIFE. The arms have one kind, and the IIFE's value has its type, never an untyped constant (`ERes3 _ false`). The statement lowering takes the kind a `return` may have (`none` in an IIFE's arms: GALA's `return` there leaves the function, Go's would leave only the literal; `RetOK none` cannot hold, as a related value has a kind); 3a's theorems are the case `some ρ`, their meaning unchanged. GoCore's IIFE adds a closure to the state (`GFrame` lets the closures grow, as the cells) and takes one step for the call, paid by galaspec's step at the `if`. `K` is at least 11, the depth an IIFE takes; `lowerC_mono` and `lowerBody_mono` hold for the widened lowering. Proved in the same induction on galaspec's depth, with the tails (`TailSim`, `TsSim`) and the `if` of a tail or an IIFE (`IfTSim`). `match` used as a value is step 4's. |
| `Gala.M5.tailIf_lowerBody`, `armNest_lowerBody`, `retInArm_not_lowered`, `iife_correct_instance`, `if_spec_ok`, `iife_gocore_ok` | **Step 3b on the transpiler's shapes, and a typed run** (`Gala/M5/IifeInst.lean`). On five functions (`pick`, `blk`, `tailIf`, `argIf`, `armNest`) the lowering, computed by `rfl`, is the Go `gala transpile` emits, quoted next to each; outside the proofs, the galaspec syntax was compared with `galacore`'s export of the GALA source and the lowering with `gocorejson`'s export of the transpiler's Go, all five equal, and the fixture `iife_shapes` runs that Go against `go run`. A `return` in an arm is not lowered, nor a block whose last element is a block (its statements would join the enclosing Go block, where a name declared in both would be redeclared: `nestedBlock_not_lowered`), nor a body with a `val` named as a parameter at its top (`paramShadow_not_lowered`): the lowering checks that no Go scope declares a name twice (`scopeOK`, which Go rejects and GoCore does not check) and refuses bodies that do; the check rejects a second `t` in one `if` arm and accepts one `t` in each of two arms (`scopeOK_redecl_in_arm`, `scopeOK_sibling_arms`). `iife_correct_instance` meets every hypothesis of `calls_correct` on `(if (true) 1 else 2) + 3`, `if_spec_ok` computes galaspec's run to end with `4`, and `iife_gocore_ok` draws the conclusion: GoCore's run ends with a related, typed `int`. |
| `Gala.M5.iifeProg_gc`, `body3_div_iife`, `body3_iife_div_inside` | **The order result on IIFEs** (`Gala/M5/CallOrder.lean`, `IifeInst.lean`). An IIFE is a call to gc's model (an O-node): `Body3` treats it as one, and checks its body as a level of its own in the scope the rewrite gives it (`LitsQuiet`: the rewrite leaves the body as it is). `pick`'s lowering is `Body3` and fits its scope, so `gc_runs3` leaves it in place (`#guard` cross-check by evaluation); `x / z + func() int { .. }()` is not `Body3`, a division inside an arm is. The fixture `eval_order_iife` pins against `go run` that gc runs the literal's body first. Same limits as 3a: GoCore's model of gc 1.25.5, `FitsSs` owed by step 3d. |
| `Gala.M5.calls_correct`, `body_correct`, `stmts3_correct` (step 3c), `lowerFun_mono` | **M5, step 3c: the self-tail-call loop** (`Gala/M5/Loop.lean`). The same three theorems, their statements unchanged, now covering callees that loop: `FunRel` declares each function as `lowerFun` lowers it. Where the transformer loops a function (`loopGate`: an `if` used as a value as the body, through nested `if`s, with a leaf calling the function itself with an argument per parameter), `lowerFun` is its Go, `for { L(tree) }`: an `if` is `if c { .. } else { .. }`, a self-call leaf `_tmp_1 := a_1; ..; p_1, .., p_k = _tmp_1, ..; continue`, any other leaf `return` of its value (except that a parameter the transformer carries, one that something in the iteration may keep as `carryCaptured` in `internal/transpiler/transformer/tco_rebind.go` decides, is redeclared at the top of each iteration from a carrier declared before the loop, which the self-call leaf assigns instead; `lowerFun` does not model this); where the gate fires and that lowering does not apply (a named argument, an `if` in a step's argument, a compound or parenthesized leaf, a parameter named as a temporary), nothing, never the recursive lowering; elsewhere `lowerBody`. Inside a loop the parameters' cells are stored to in place (`GFrameP`, `ParamCells`); a caller sees `GFrame` again. **A tail loop is proved to agree for as many iterations as galaspec's depth allows**: each iteration is a galaspec call one level deeper, so the claim covers the runs galaspec ends within its depth; that a run diverging at every depth is one GoCore does not end normally is step 3d's. Six definitions changed: `FunRel` declares functions by `lowerFun` and gains `noTmp` (no called name is a temporary's); `Inv3.closed`'s GoCore half is required only of names that are not temporaries'; `Inv3` gains `sync` (as many cell types as cells, a new hypothesis of the three theorems: `allocAs` pushes both, stores set only, a run starts empty; that it holds of `runProgram`'s states is proved in 3d, `syncAll`); `GFrame` gains `Pre` on the cell types, equal growth of cells and types, and steps never more. `lowerFun_mono`: a larger `K` lowers the same. |
| `Gala.M5.sw_lowerFun`, `tmpParam_not_lowered`, `tmpCall_no_funRel`, `loop_calls_instance`, `sw_spec_ok`, `sw_gocore_ok` | **Step 3c on the transpiler's shape, and a run** (`Gala/M5/LoopInst.lean`). On `sw(a, b, n) = if (n == 0) a - b else sw(b, a, n - 1)` the lowering, by `rfl`, is the Go `gala transpile` emits (quoted, each temporary typed, `var _tmp_1 int = b`; CI's drift check, `//internal/formal/difftest/pins`, fails when the transformer's text changes; the transformer numbers temporaries across the program, the lowering per step from `_tmp_1`, M6's normalization). Where a parameter is named as a parameter's type (`state state`), that argument's temporary is `_tmp_i := a`, as the transformer writes it (`hidK`); a parameter named as a base type (`int int`) the transformer renames (`_gala_int`) and types its temporary, while the lowering keeps the name and writes `:=`, a text difference M6 lists with the predeclared names. A parameter named `_tmp_1` is not lowered (`tmpParam_not_lowered`; `tmpParam_loop_lowers` shows only the temporaries' check refuses it). A body calling a function named `_tmp_1` in a step's argument is lowered (`tmpCall_lowered`), but no program declaring that function meets `FunRel` (`tmpCall_no_funRel`: Go would read the temporary there). `loop_calls_instance` meets every hypothesis of `calls_correct` on `sw(1, 2, 2)`, `sw_spec_ok` computes galaspec's run to end with `-1` after two iterations that swap the parameters (in place without the temporaries it would be `0`), and `sw_gocore_ok` draws the conclusion: GoCore's loop ends with a related `int`. The fixture `tail_loop` runs the transpiler's loops against `go run`, a swap and an argument that panics partway through included. `loop_correct`, the loop's own statement, is internal (not pinned). |
| `Gala.M5.simAll`, `runProgramAt_adequate`, `runProgram_adequate`, `syncAll`, `runProgramAt_sync`, `sw_gocore_more`, `sw_gocore_sync` | **M5, step 3d: GoCore's fuel adequacy** (`Gala/M5/GoFuel.lean`, `Gala/M5/GoFuelInst.lean`), GoCore's M1. `simAll`: every one of the 71 functions of the evaluator's mutual block that take a depth (its other two, `constTo` and `inferTArgs`, by lemmas of their own), started with `k` more steps and at any larger depth, ends a run that does not run out of either the same way, in the same state, with `k` more steps left (`GSim`); one induction on the depth. It rests on `tick` and `forLoop`'s bound being the only readers of the steps, every `Stop` handler passing `fuel` on, and `recover` reading the open deferred-call frames rather than the depth. `runProgramAt_adequate`: a program's run that does not end in `fuel` ends the same way and prints the same with any larger depth and fuel (`runProgram_adequate` with the depth capped). `syncAll`: every function keeps as many cell types as cells, and so do package initialization and the whole run (`initPkg_sync`, `runProgramAt_sync`), so `Inv3.sync` holds of `runProgram`'s states. The kernel does not evaluate a whole program's run (`buildCtx`'s hash maps keyed by strings), so the theorems are pinned on `sw(1, 2, 2)`: `sw_gocore_more` (with `j` more steps and any depth `N' ≥ N`, the same value and `j` steps left over) and `sw_gocore_sync`; the whole-program theorems are pinned on concrete programs by step 5a2's instances (`fact_program`, `spin_program_diverges`). |
| `Gala.M5.fitsSs_sound`, `lowerProg_funRel`, `lowerProg_gc`, `sw_lowerProg`, `inc_lowerProg`, `evenOdd_funRel`, `evenOdd_gc`, `dup_not_lowered`, `int_not_lowered`, `changeable_not_fits` | **M5, step 3d: the lowering of a whole program** (`Gala/M5/Prog.lean`, `ProgInst.lean`). `lowerProg K ds`: one package `main`, a `func` per function of the lowered kinds lowered by `lowerFun` with the program's own signatures (`progSigs`); functions of other signatures (`main`, unit results) are skipped (step 5 widens this). It refuses repeated names, declared functions named as the lowering's constants and types (`true`, `false`, `int`, `bool`, `string`), `init` or a temporary, and bodies that are not `Body3`; and `lowerProg` checks that each body fits gc's scope (`fitsSs`, proved sound by `fitsSs_sound`) and refuses bodies that don't. `lowerProg_funRel`: the context GoCore builds from the lowered program (`buildCtx`) meets every side condition of `FunRel`, through `buildPkg`'s tables and `HashMap` lemmas (no hash is computed). `lowerProg_gc`: gc's model leaves the lowered program as written, `Order.gc p = p`. Instances: `sw` and `inc` lower to the programs whose `buildCtx` is the context 3a and 3c built by hand (`sw_buildCtx`, `inc_buildCtx`), and their `FunRel` now follows from `lowerProg_funRel`; `isEven`/`isOdd`, calling each other, lower and meet `FunRel` (`evenOdd_funRel`) and gc's order (`evenOdd_gc`); a repeated name and a function named `int` are refused (`dup_not_lowered`, `int_not_lowered`); and the fit check is not vacuous: a body reading a variable a call may change fails it (`changeable_not_fits`). `Inv3`'s hypothesis that no galaspec global is named after a lowered function stays a hypothesis (step 5). |
| `Gala.M5.calls_stutter`, `calls_fuel`, `calls_diverge`, `kszOf_ok`, `sw_kszOf`, `spin_kszOf`, `sw_gocore_steps`, `sw_spec_fuel`, `sw_gocore_fuel`, `spin_lowerFun`, `spin_lowerProg`, `spin_funRel`, `spin_spec_diverges`, `spin_gocore_diverges` | **M5, step 3d: divergence** (`Gala/M5/DivBase.lean` to `DivMain.lean`, instances `DivInst.lean`). `calls_stutter`: from related states with at least galaspec's steps for GoCore (as `calls_correct`), where galaspec ends with a value it has spent at most `Q` times GoCore's steps plus the expression's size (`esz`, a node count), for any `Q` larger than every function body's size (`KszOK`; `kszOf ds`, the largest body's size plus one, is one: `kszOf_ok`). `calls_fuel`: where galaspec, its depth no smaller than its steps, runs out of fuel with `Q * (m + 1) + esz e` steps or more, GoCore with `m` steps runs out too, at every depth from `K * d` on. `calls_diverge`: if galaspec runs out of fuel on an expression at every budget `n` (depth `n`), GoCore's run of its lowering ends in `fuel` at every depth and every step budget: it never ends normally (at the depths below `K * n`, by `simAll`: a run ending otherwise there would end the same way at a larger depth). Proved by induction on galaspec's depth beside `sim3_all`; a part galaspec finishes is related at a larger GoCore budget and brought back down with `simAll`. A loop iteration's step pays for the body's nodes, so the loop's bound has no size left over. No result relation of the forward theorems changed. Instances: `kszOf` is 15 for `sw` and 7 for `spin(n) = if (false) 0 else spin(n)` (looped by the lowering's `loopGate`, the transformer's gate; its Go is not checked against `gala transpile`); galaspec diverges on `spin(0)` at every budget (`spin_spec_diverges`, induction on the depth), so GoCore's loop for it never ends normally (`spin_gocore_diverges`); on `sw(1, 2, 2)` galaspec's 31 steps mean GoCore spends at least 2 (`sw_gocore_steps`), and galaspec running out with 20 steps (`sw_spec_fuel`) means GoCore runs out with none (`sw_gocore_fuel`): true by itself, as no call is made without a step; with `Q = 15` it is the only budget `calls_fuel` reaches for `sw`, so it shows only that the hypotheses can be met. The bound is sound but loose, the factor being the largest body's size; `spin` is the instance that matters. No pinned non-tail instance (`f(n) = f(n) + 1`); recursion is covered by the theorem. Whole programs come with step 5. |
| `Gala.M5.canonS_eq`, `triggers_noSlots`, `kv_vrel`, `mk_lowerFun`, `px_lowerFun`, `tw_lowerProg`, `tw_funRel`, `tw_gc` | **M5, step 4a: structs** (`Gala/M5/StructGo.lean`, `Call.lean`, `CallOrder.lean`, `Prog.lean`, `StructInst.lean`). The lowering takes structs whose fields are `int`, `bool` or `string` (a field of a struct type is step 4b's): a local of a struct kind is Go's identifier; a constructor `S(a, b)` is the transformer's `S{X: std.NewImmutable(a), N: b}` (a `val` field wrapped); a field read `x.F` of a local, a call or a constructor is `x.F` for a `var` field and `x.F.Get()` for a `val` one. Values are related by `KV k`: for a base kind step 3's `VRel` (`kv_vrel`), for a struct field by field, a `val` field as `std.Immutable`'s single field. `calls_correct`, `body_correct`, `stmts3_correct`, `body_strict` and the instances keep their shape and now cover these (signatures read through the program's struct table, `sigOf sg.st`; `Inv3` gains the `std` import and the structs in its condition on package-level names). A field read of a constructor is `S{...}.F` in the AST; printed in an `if` condition, Go needs parentheses there, which the AST does not show. `lowerProg` declares each struct of the table in `main` as the transformer writes it (`type S struct { X std.Immutable[int]; N int }`) and, when there is one, imports `martianoff/gala/std` and adds the standard library's excerpt (`Immutable`, `Get`, `NewImmutable`, `Gala/M5/StdExcerpt.lean`; a Go test keeps it equal to the `std` the CLI embeds, `TestStdExcerpt`, through the `#guard` of `StdExcerptCheck.lean`); `lowerProg_funRel` proves `FunRel`'s struct and `std` conditions for that table. gc's order: `CS` adds field reads, `Get` calls, a package's function call and composite literals to `CC`; Hoist has no types, so it counts a field read as reading state a call may change and as able to panic, and a value that reads one may give a slot (a type-dependent copy) that `canon` leaves out: `canonS_eq` is the bridge up to slots, which no trigger reads (`triggers_noSlots`; a slot acts only through `blocked`, which needs a trigger). `canon_eq` stays exact for step 3's shapes. A field read before a call in the same operand list is refused by that model; none in the corpus was at step 4a (one is since step 4b1's nested fields). Instances: `mk` and `px` lower to the CLI's Go (`mk_lowerFun`, `px_lowerFun`); `mk` with a `var` field read `tn` lowers as a whole program meeting `FunRel` with a table of two structs (`tw_funRel`) and gc's order (`tw_gc`). `mk` and `px`, a `val` field read, lower as a whole program too (`pt_lowerProg`, `pt_funRel`, `pt_gc`; see the instance-gap row below). |
| `Gala.M5.spent_one`, `spentN_one`, `calls_correct_one`, `body_strict_one`, `progSigs_S`, `seg_table`, `mkSeg_lowerFun`, `segAX_lowerFun`, `segBY_not_lowered` | **M5, step 4b1: nested struct fields and the step factor** (`Gala/M5/StructGo.lean`, `Call.lean`, `Prog.lean`, `Loop.lean`, `StructInst.lean`). A struct field may be of a struct type that is not recursive (`tyKindD`, by the program's struct table with the table's size as fuel); its constructor wraps the value as for any `val` field, and a read through a `val` field is `s.A.Get().X.Get()`. `KindOK` is now mutual with `FieldsOK` (each field's kind declared as the lowering writes it), and `StructOK.base` became `fields`. A constructor whose fields are `n` struct levels deep takes `8 * n + 9` GoCore levels, so `lowerC` accepts it only for `K` that large. A read through a `var` field of a struct type (`s.B.Y.Get()` in Go) is refused (`segBY_not_lowered`). **The step factor `S`**: `Sigs` carries a per-program factor (`S ≥ 1`), and the counts compare GoCore's steps with `S` times galaspec's: `Spent S` (`go ≤ S * gal`) for statements and bodies, `SpentN S 1` (`go + 1 ≤ S * gal`) for expressions, and GoCore starts with at least `S * s.steps`. `calls_correct`, `body_correct`, `stmts3_correct`, `loop_correct`, `body_strict` and `calls_stutter` gain `S` in their precondition and counts; `calls_fuel` and `calls_diverge` keep their text (`Q` bounds galaspec's steps per GoCore step, the other direction). At `S = 1` the counts are step 4a's (`spent_one`, `spentN_one`), and `calls_correct` and `body_strict` are restated in step 4a's words (`calls_correct_one`, `body_strict_one`), and `lowerProg` sets `S = progS ds` (`progSigs_S`), which is `1` for a program with no sealed type of the table (`progS_one`, step 4b1b): no struct construct costs GoCore more than galaspec at its node. Step 4b1b's sealed constructor (`C{}.Apply(args)`) does, and sets `S = 2`. Instances: `Seg(A Point, var B Point)` lowers to the CLI's `Seg{A: std.NewImmutable(a), B: b}` and `s.A.Get().X.Get()` (`mkSeg_lowerFun`, `segAX_lowerFun`). |
| `Gala.M5.swProg_gc` | **The order result on the loop** (`Gala/M5/CallOrder.lean`, `LoopInst.lean`). `Body3` and `FitsS` widen to `for {}` with no init, condition or post, `:=` and `=` with names on the left (the right side then the top-level operand list) and `continue`; the scope after `:=` binds its names, as the rewrite's does. `sw`'s loop is `Body3` and fits the scope gc's rewrite gives it, so `gc_runs3` leaves it in place (`#guard` cross-check by evaluation). A parameter the loop assigns is assigned outside every function literal, so no call can change it. |
| `Gala.M5.progS_one`, `lowerC_monoS`, `lowerFun_monoS`, `applyCall_go`, `getField_sealed`, `shape_table`, `shape_S`, `mkCircle_lowerFun`, `circW_lowerFun`, `shape_decls`, `circW_zero` | **M5, step 4b1b: sealed values and `S = 2`** (`Gala/M5/Expr.lean`, `StructGo.lean`, `SealedGo.lean`, `Call.lean`, `DivExpr.lean`, `CallOrder.lean`, `Prog.lean`, `SealedInst.lean`). A sealed type whose case fields are `val`s of `int`, `bool` or `string` (`sealedTable`) is a kind `sealed_ T cases`, each case with the transformer's tag (`1`, `2`, ... in order, the default case `0`). Its Go value is the struct `main.T` of its slots (every case field name once, in order of first appearance, each `std.Immutable[K]`) and `_variant uint8` (`sealedWs`): the case's fields in their slots, every other slot zero, and the tag. A sealed value may be a parameter, a result, a local and a struct field. The constructor `C(args)` is the transformer's `C{}.Apply(args)`: GoCore saves the receiver, evaluates the arguments, and runs `Apply`'s body `return T{F: std.NewImmutable(F), .., _variant: _T_C}` (`applyCall_go`): one step for `Apply` and one per field beyond the arguments, against galaspec's one step at the node, so a program with a sealed type of the table has step factor `2` (`progS`, `shape_S`), and `lowerC` takes the constructor only when `2 ≤ sg.S` (and `24 ≤ K`); the lowering is monotone in `S` (`lowerC_monoS`, `lowerFun_monoS`), and a program with no sealed type keeps `S = 1` (`progS_one`). A slot read `s.F` is `s.F.Get()`: the case's field, or for a slot the case lacks the zero value of its kind, as galaspec's `getField` reads it (`getField_sealed`). `lowerProg` declares each sealed type as the transformer writes it (`sealedDecls`: the struct, the tag constant block, each case's `type C struct {}` and `Apply`; `shape_decls` is the CLI's text for `Shape`, with `Unapply` since step 4b2); `IsC`, `isC`, `Copy`, `Equal`, `String` and `NewTC` are left out, since no lowered function reaches them. gc's order: `CS` adds the method call of a composite literal `C{}.m(args)`, whose receiver reads no state when no struct field is named `m` (`isMethodSel`, checked by `fitsE`), and `fitsAll` checks each `Apply` body. Instances: `mkCircle` lowers to the CLI's `return Circle{}.Apply(r)` at `S = 2` (`mkCircle_lowerFun`), `circW` to `return s.W.Get()` (`circW_lowerFun`), and a `Circle` value's `W` reads `0` on both sides (`circW_zero`). `mkCircle` and `circW` lower as a whole program (`shape_lowerProg`, `shape_funRel`, `shape_gc`; see the instance-gap row below). Refused, each in its own row below: a `match` (step 4c), `==` of sealed values, a bare nullary case `C` (the CLI lowers it since #1519 was fixed; the lowering does not take it yet), a recursive sealed type, a case field of a struct or sealed type, of another type, a slot name at two kinds (the CLI prefixes it, `CAV`), a program that declares methods (a method renames a field of its name), a field named like a generated method, a field named `_`, `std`, `_variant`, the type or its tag constant (`Apply`'s parameter would shadow what its body reads: for `std` the CLI renames the parameter, which the lowering does not model; for the others the CLI's Go does not build, #1535), a field named like a Go predeclared identifier (`len`, `int`, ...; the CLI renames the parameter, `goPredeclared`), and a sealed type or case name holding `_` (the CLI's tag constant then carries the type name's length, `_8_My_Shape_C`). `uint8` joins the reserved names, so a program with a function or struct named `uint8` is no longer lowered, sealed type or not. |
| `Gala.M5.unapply_correct`, `unapply_local`, `lowerProg_unapply`, `shape_unapply_circle`, `shape_unapply_rect`, `shape_unapply_empty`, `shape_unapply_mismatch`, `shape_unapply_empty_miss`, `shapeCtx_of_lowerProg` | **M5, step 4b2: a case's `Unapply`** (`Gala/M5/UnapplyGo.lean`, `StdExcerpt.lean`, `Call.lean`, `Prog.lean`, `SealedInst.lean`). `lowerProg` declares each case's `Unapply` after its `Apply`, as the transformer writes it (`sealedDecls`, `shape_decls`): `return v._variant == _T_C` for a case of no field; for one or two fields `if v._variant == _T_C { return std.Some[P]{}.Apply(..) }; return std.None[P]{}.Apply()`, `P` the field's type, or the pair `std.Tuple[K1, K2]` built with a `std.NewImmutable` per field. A program with a sealed type holds `std`'s `Option`, its tag constants, `Some` and `None` with their `Apply`, and `Tuple` beside `Immutable` (`stdExcerptS`; `TestStdExcerpt` keeps all three copied files equal to the `std` the CLI embeds). `unapply_correct`: `C{}.Unapply(e)`, `e` run after the receiver is saved and giving the Go value of a galaspec value `sv` of the sealed type (`KV`), returns `unapplyVal fl (caseMatch C sv)`: whether `sv` is of case `C` for a case of no field, else `Some` of its field or of the pair of its fields when it is and `None` (`Option`'s zero, tag `0`) when not, which is what galaspec's `matchPat` branches on for the extractor `C(..)` (`c' != c`, then the fields); it takes exactly `unapplyU` steps beyond `e`'s, keeping a `GFrame`. `e` is any expression with its own run, as a nested extractor's subject is; `unapply_local` is the case of a local. `lowerProg_unapply` gives the hypotheses (`StdOptOK`, `SealedOK`, `UnapplyOK`) for every case of every sealed type of a lowered program's table. Instances on `Shape`: `Circle(5)` gives `Some(5)` in exactly 4 steps (`Unapply`, `Get`, `Some.Apply`, `NewImmutable`), `Rect(2, 3)` `Some(Tuple(2, 3))` in 7 (two more `Get`s and the pair's two `NewImmutable`s), `Empty()` `true` in 1, `Circle{}.Unapply` of `Rect(2, 3)` `None` in 2 and `Empty{}.Unapply` of `Circle(5)` `false` in 1. The instances take the context as a hypothesis, `ShapeCtx`, which holds of any context `lowerProg` builds for `shapeDs` (`shapeCtx_of_lowerProg`: its parts from `lowerProg_unapply`, its local from an environment it builds). `lowerProg` lowers `shapeDs` (`shape_lowerProg`), so the hypothesis holds of the lowered program's context (`shape_ctx`). galaspec's `matchPat` takes no step, so step 4c must account for these steps. gc's order: `fitsAll` checks each `Unapply` body and, with a sealed type, `std`'s `Some.Apply` and `None.Apply`; `lowerProg_gc` covers them. Refused, each in its own row below: a sealed type with a case of three fields or more (its `Unapply` builds `std.Tuple3` and on, which the excerpt does not copy), and one with two cases of one tag (two default cases). |
| `Gala.M5.pats_correct`, `armCost_le`, `area_S`, `area_lowerFun`, `pick996_lowerC`, `pick_spec_10`, `pick_gocore_10` | **M5, step 4c1: a tail `match`** (`Gala/M5/UnapplyDecl.lean`, `MatchGo.lean`, `MatchDiv.lean`, `Call.lean`, `CallOrder.lean`, `Prog.lean`, `StdExcerpt.lean`, `MatchInst.lean`). `lowerT` lowers a `match` at a tail whose subject is a sealed value of the table, with no guard, each arm's pattern a case's extractor with binders or `_`, a bare nullary case, a catch-all `_` or a binder, to the CLI's Go: `{ _subj := x; { arms } }`, an extractor arm `_tmp_a := C{}.Unapply(_subj); _tmp_b := _tmp_a.IsDefined(); _tmp_c := _tmp_a.Value.Get(); _ = _tmp_c`, each binder's field read into `_tmp_x`, then `if _tmp_b { x := _tmp_x; body } else { next }`; the catch-all is the last `else`, else the CLI's `panic(..)`. Binders are bound only inside the arm's `if`, so an arm that misses hides no name of a later arm (#996). `pats_correct`: for an extractor arm, galaspec's `matchPat` on a value of the sealed type gives `(caseMatch C sv).map (bindsOf bs)`, and GoCore's run of the arm's prefix leaves the test temporary holding whether that is `some` and each binder's temporary the Go value of its field, in exactly `armCost` steps, at most 12 (`armCost_le`), a miss included. galaspec's `match` takes one step and `matchPat` none, so the arms tried are paid by the step factor: `progS` is `max 2 (12m + 1)` for a program with a sealed type, `m` the most arms of its `match`es (one factor per program: sound, loose; `area_S`). `calls_correct`, `body_correct`, `calls_stutter`, `calls_fuel` and `calls_diverge` are re-proved with the `match` case, statements unchanged; `FunRel` gains the `Unapply` facts of each case (`StdOptOK`, `SealedOK`, `UnapplyOK`), which `lowerProg_funRel` proves. The final `panic` is never run: the lowering requires the arms to cover every case (`armsOK`), so galaspec always picks an arm; the CLI's panic fires only on a zero value of a sealed type, which a value related to a galaspec value never is (`KV` holds a real case's tag). `PanicRel` is unchanged. Methods cannot affect lowered code: galaspec runs none, a lowered function calls none of the program's, the lowering emits calls of `Apply`, `Unapply`, `IsDefined` and `Get` only, whose declarations `lowerProg` writes (the `std` excerpt gains `Option`'s `IsDefined` and `isSome`, checked by `TestStdExcerpt`), and a program declaring methods stays refused. gc's order: a local's method call `q.m()` reads `q` and selects (`methodRecv`), and `panic("..")` is accepted where `panic` is Go's builtin. Instances: `area` lowers to the CLI's text for a `Circle`, a `Rect` and a catch-all arm (`area_lowerFun`); `pick(Circle(3), 7)`, a guard-free form of #996's program (`case Rect(r, _) => r; case Circle(side) => side + r`), gives `10` in galaspec (`pick_spec_10`, proved step by step) and in GoCore in the lowered program's context (`pick_gocore_10`), where a leaky lowering would read the zero pair's `0` and give `3`. Both programs lower whole (`area_lowerProg`, `pick_lowerProg`). The CLI numbers temporaries across the program, the lowering per `match`: a renaming M6 owes. A binder the body never reads is not checked: GALA rejects such a program (an unused variable). Each `match` needs a depth `K ≥ 16m + 100` for its `m` arms (`matchK`): the instances' `K = 200` takes up to 6 arms, and the counts below use an unbounded `K`. Refused, each in its own row below (step 4c2): guards, literal patterns and literal sub-patterns, struct and nested extractors, a `match` inside an expression, other patterns. |
| `Gala.M5.guardArm_sim`, `w996_S`, `w996_lowerFun`, `w996_lowerC`, `w996_spec_10`, `w996_gocore_10`, `gz_lowerFun`, `gz_spec_2`, `gz_gocore_2` | **M5, step 4c2a: a guard on an extractor arm** (`Gala/M5/Call.lean`, `CallOrder.lean`, `Prog.lean`, `MatchGo.lean`, `MatchDiv.lean`, `GuardInst.lean`). An extractor arm `C(..) if g` lowers as the CLI writes it (`scopeArmBindings`, which joins a guard reading no binder to the test and gives a guard reading one a block of its own): with no binder, `if _tmp_b && g { body } else { next }`; with binders, `var _tmp_g bool; if _tmp_b { x := _tmp_x; _tmp_g = g }; if _tmp_g { x := _tmp_x; body } else { next }`. The CLI binds, in each block, only the binders its statements refer to, so the lowering takes an arm with binders whose guard and body each read every binder (`guardOK`, checked on the lowered Go with `readsE`/`readsSs`, a selected field `p.r` being no read); other guarded arms are refused, those on a sealed parameter whose guard or body leaves a binder unread in their own row. The guard is a lowered `bool` expression; its steps are galaspec's and GoCore pays at most `S` per step, while the declaration, the `if`s, the assignment and the bindings are statements, which cost GoCore nothing, so `matchCost` is unchanged. A false guard drops the binders on both sides and keeps its effects (the store into `_tmp_g` is to a cell from the arm's own frame on, `gframe_modify`). Only an arm with no guard counts for coverage (`armsOK`), so the final `panic` stays unreachable and `PanicRel` is unchanged. `guardArm_sim` is the guarded arm's forward simulation, anchored at the `match` as the other arms are; `guardArm_stut` and `guardArm_fuel` give its bound and fuel claim, and `calls_correct`, `body_correct`, `calls_stutter`, `calls_fuel` and `calls_diverge` are re-proved, statements unchanged. gc's order model (`body3S`, `NoTrigS`, `FitsS`, `afterS`) takes a zero-value declaration `var x T`, where `T` is no interface in scope. Instances: #996's witness program (`case Circle(r) if r > 100 => r; case Circle(side) => side + r`) lowers to the CLI's text (`w996_lowerFun`, `S = 25`); `area(Circle(3), 7)` gives `10` in galaspec (`w996_spec_10`, step by step) and in GoCore in the lowered program's context (`w996_gocore_10`), where the leaky shape #996 reported, binders bound before the arm's `if`, gives `6` under `go run` (the GoCore fixture `match_leaky`, hand-written Go run beside the scoped shape, which gives `10`). A guard runs only after its pattern matched: `gz(Circle(3), 0)`, with `case Empty() if 1 / z == 0 => 1; case _ => 2`, gives `2` on both sides (`gz_spec_2`, `gz_gocore_2`) and neither panics on the division, since Go's `&&` reads the test first (`gz_lowerFun`: `if _tmp_1 && 1/z == 0`). A lowered function cannot print, so the division's panic is the effect pinned. Both programs lower whole (`w996_lowerProg`, `gz_lowerProg`). |
| `Gala.M5.litTest_go`, `lits_sim`, `lits_sf`, `lcov_of_lowerLits`, `name_lowerFun`, `size_lowerFun`, `bl_lowerFun`, `pz_lowerFun`, `pz_spec_1`, `pz_spec_panic`, `pz_gocore_1`, `pz_gocore_panic`, `litTest_neg`, `litTest_str` | **M5, step 4c2b: a `match` on an `int`, `bool` or `string`** (`Gala/M5/Call.lean`, `LitGo.lean`, `LitDiv.lean`, `LitInst.lean`). `lowerLits` lowers a tail `match` on a subject of a base kind as the CLI chains its arms (`chainMatchClauses`): a literal arm is `if _subj == lit { body }`, a guard joined with `&&`; a guarded `_` is `if true && g { body }`; the next clause hangs as `else if`, a last unguarded `_` or binder as `else { x := _subj; body }`, a lone catch-all inline; the `else` follows the next arm's role (`LitChain`: clause or default), not the shape of its lowered statements. The subject is bound `_subj := x`, or discarded `_ = x` (still evaluated) when no arm reads it. A `bool` subject with unguarded `true` and `false` arms ends in the CLI's `panic("unreachable")`, never reached (`LCov`, `lcov_of_lowerLits`), so `PanicRel` is unchanged. `litTest_go`: `_subj == lit` evaluates, with no state change and no step, to whether the subject's value equals the literal (galaspec's `valEq`, which `matchPat_lit` relates to the pattern). `lits_sim` (forward simulation) and `lits_sf` (bound and fuel claim) cover the arms; `calls_correct`, `body_correct` and the divergence theorems are re-proved, statements unchanged; `matchCost` is unchanged since a literal's test makes no call. Instances: `name`, `size`, `bl` and `pz` lower to the CLI's text by `rfl`; `pz(z, flag) = (1 / z) match { case _ if flag => 1; case _ => 2 }`, whose subject no arm reads, panics with Go's division text on both sides for `z = 0` and gives `1` on both for `z = 5`; `litTest_neg` (`_subj == -5`, Go's `-` of the magnitude) and `litTest_str` (`"é"`) pin the test on the shapes where `==`'s translation could go wrong. Refused in their own rows: a guarded binder on a base subject (the CLI binds the binder in the body only where read; frame lemma deferred), literal sub-patterns, a guarded catch-all of a sealed subject. |
| `Gala.M5.retMatch_sim`, `retMatch_sf`, `env_lowerFun`, `env_spec_home`, `env_gocore_home` | **M5, step 4c2c: `return x match {..}`** (`Gala/M5/Call.lean`, `DivTail.lean`, `RetMatchInst.lean`). The CLI writes a `return`ed `match` as the tail `match` itself, and `lowerT` does the same where the `match`'s kind is the function's result. `retMatch_sim`: galaspec's `return` takes one step and returns the `match`'s value, a `return` or panic inside an arm passing through, related to GoCore's run of the tail `match` by `ResT`, from the tail simulation one level down; `retMatch_sf` is its bound and fuel claim. `calls_correct`, `body_correct` and the divergence theorems are re-proved, statements unchanged. Instance: `describeEnv(key) { return key match { case "HOME" => "home directory"; case _ => "unknown" } }` lowers to the CLI's text by `rfl`, and `describeEnv("HOME")` gives `"home directory"` in galaspec and, through `calls_correct` in the lowered program's context (`env_lowerProg`), in GoCore. The instance is a two-arm reduction of the corpus's three-arm `describeEnv` (its CLI text adds one `else if` clause of the same shape). Deferred, each counted: a `match` used as a value (the IIFE, 2 functions, one of which also declares a `val` with a type), a `match` as a statement (2), a `val` with a declared type (2). |
| `Gala.M5.mem_allMethods_progOf`, `allMethods_progOf_reads`, `structFields_progOf`, `fitsAll_of`, `pt_lowerProg`, `pt_funRel`, `pt_gc`, `shape_lowerProg`, `shape_ctx`, `shape_funRel`, `shape_gc`, `area_lowerProg`, `pick_lowerFun`, `pick_lowerProg`, `w996_lowerProg`, `gz_lowerProg`, `lit_lowerProg`, `env_lowerProg` | **The instance gap of `lowerProg`, closed** (`Gala/M5/ProgMethods.lean`, `MainGo.lean`, `StructInst.lean`, `SealedInst.lean`, `MatchInst.lean`, `GuardInst.lean`, `LitInst.lean`, `RetMatchInst.lean`). `lowerProg`'s fit check reads gc's scope, which holds the program's methods by name (`Hoist.allMethods`) and its struct field names (`Hoist.structFields`): hash maps and sets keyed by strings, built by folds in an order the kernel cannot compute, and filed by each method key's last segment, `String.splitOn`, which the kernel does not evaluate (well-founded recursion). Seven instance programs were therefore checked by evaluation (`#guard`): the GoCore instances of five of them (`pick`, `w996`, `gz`, `lit`, `env`) took `lowerProg K ds = some q` as a hypothesis, the `Shape` instances took `ShapeCtx`, and `area` had none. `mem_allMethods_progOf`: a method is filed under `k` in a lowered program iff it is one of `methsNamed k`, the methods of `main`'s cases and of the standard library excerpt whose key's last segment is `k`; `allMethods_progOf_reads` turns that into everything the fit check reads (`contains`, `isEmpty`, `all`, `takesAddress`), which do not depend on the fold order. `structFields_progOf`: every struct field name is one that `main`'s declarations or the excerpt's types declare. `fitsAll_of` then evaluates the check over abstract tables meeting these facts; an instance computes only each key's last segment (`split_lit` unfolds `String.splitOn` on two literals). Pinned: `mk` with `px`'s `val` field read (`pt_*`, gap of step 4a), the `Shape` program (`shape_*`; `shape_ctx` discharges `ShapeCtx`), and the programs of steps 4c1 to 4c2c (`area`, `pick`, `w996`, `gz`, `lit`, `env`), whose GoCore instances (`pick_gocore_10`, `w996_gocore_10`, `gz_gocore_2`, `pz_gocore_1`, `pz_gocore_panic`, `env_gocore_home`) now state the lowered program's context with no hypothesis. `pick`'s body is written out in the CLI's shape and checked against the lowering by `rfl` (`pick_lowerFun`). No `lowerProg` `#guard` is left. |
| `Gala.M5.println_correct`, `println_inst`, `println_empty`, `main_correct`, `factMain_lowerMain`, `factMain_body3`, `factMain_gc`, `print_div_call_not_body3`, `scanFmtArgs_eq` | **M5, step 5a1: `main` and `Println`** (`Gala/M5/PrintGo.lean`, `MainGo.lean`, `MainInst.lean`, `CallOrder.lean`, `Prog.lean`). `println_correct`: on related `int`, `bool` and `string` values (untyped constants included), GoCore's model of `fmt.Println` appends exactly the text galaspec's `Println` prints, and returns. Both are models: GoCore's `fmt` is trusted and tested against `go run`; the theorem shows the two models agree, not that Go does. Pinned with concrete text on both sides: `-42 true héllo` and a newline (`println_inst`), and `Println()`'s bare newline (`println_empty`). `lowerMain` lowers a `main` with no parameter and no result whose block body holds step 3's statements (`val`/`var`, `if`, blocks; expressions by `lowerC`, calls of the lowered functions included) and `Println(a1, .., an)` with each argument of a base kind, as the CLI's `fmt.Println(l1, .., ln)` (no local named `Println` or `fmt`; no function, struct or case named `Println`, and none, nor a sealed type, named `fmt`). `main_correct`: from related states with no local, galaspec's run of `main`'s body and GoCore's run of the lowering, at every depth from `K * d + 1` on, end alike: normally, or with the same panic (`PanicRel`), with equal outputs, GoCore spending no more steps; `main` never returns a value; nothing is claimed when galaspec runs out of fuel or stops `stuck` or `unsupported`. Its hypotheses beyond `Inv3` (the program holds no package `fmt`, the file imports `fmt` where `main` prints, no package-level variable is named `Println`) are discharged for whole programs in step 5a2. gc's order: a `fmt.Println` statement is `Body3` when its arguments, each converted to `any` and a comparison or a negation an O-node of its own (`canonFmt`, the model's `scanFmtArgs` up to slots: `scanFmtArgs_eq`), fire no trigger, and fits a scope when `fmt` is the file's import of a package the program does not hold (`FitsX`, decided by `fitsX`); Hoist's interface-conversion copy acts only on statements that fire the trigger, so `gc_runs3` widens with its statement unchanged. `fmt.Println(x / z, f(x))` is not `Body3` (`print_div_call_not_body3`). Instances: `tco_factorial`'s `main` lowers to the CLI's `fmt.Println(factorial(10, 1))` by `rfl` (`factMain_lowerMain`), is `Body3` and fits the scope gc's rewrite gives it in a file that imports `fmt`, so `Order.gc` leaves it as written (`factMain_gc`, with a `#guard` cross-check). Not yet: `Print` (no lowered `main` uses it), printing structs and sealed values, interpolation (step 5b). |
| `Gala.M5.main_sf`, `main_fuel`, `lowerProgram_funRel`, `lowerProgram_gc`, `program_correct`, `program_diverge`, `program_correct_gc`, `program_diverge_gc`, `factQ_eq`, `fact_lowerProgram`, `fact_spec_run`, `fact_program`, `spinM_lowerProgram`, `spinM_spec_diverges`, `spin_program_diverges` | **M5, step 5a2: whole programs, the M5 statement** (`Gala/M5/MainDiv.lean`, `Program.lean`, `ProgramInst.lean`, `Prog.lean`). `lowerProgram K p`, on `p`'s declarations after constant folding, refuses a package-level variable and any declaration outside the subset (an import included); otherwise it is `lowerProg`'s file with `main` as `lowerMain` lowers it (`Body3`, fitting gc's scope in the final file) and `import "fmt"` where `main` prints, as the CLI writes it. `program_correct_gc`: wherever galaspec's run with `n` steps ends normally or with a panic, GoCore's run in gc's order with every depth and fuel from `(K + S) * n + 3` on ends the same way (`ProgOut`) and prints the same output; `program_diverge_gc`: where galaspec runs out of fuel with every budget, GoCore runs out at every depth and fuel. The only hypothesis besides `K ≥ 11` is `lowerProgram K p = some q`; `program_correct` and `program_diverge` hold for every operand order that leaves the lowered program as written (gc's does: `lowerProgram_gc`). Nothing is claimed where galaspec stops `stuck` or `unsupported`. Discharged on the initial states: package initialization does nothing (no package-level variable, no `init`, `initPkg_nop`), `main` is called with one step, `FunRel` holds with `main` and the `fmt` import added (`lowerProgram_funRel`, `lowerProg_funRel0`'s proof generalized to extra entries), and `Inv3` and `main_correct`'s hypotheses hold with no local and no global. The divergence half rests on `main_sf`, step 3d's bound and fuel claim (`SF`) for `main`'s statements: GoCore's `fmt.Println` of base values takes no step, so a print costs galaspec one step more than its arguments and GoCore none; `main_fuel` lifts it to `main`'s body, and GoCore's fuel adequacy brings the depth down. Rests on: GoCore's fidelity to `go run` (tested), GoCore's `fmt` model (trusted), the lowering not yet tied to the transformer (M6). Instances: `tco_factorial`'s lowered file is `factProgGo`, the CLI's Go spelled out (`factQ_eq`), which CI's drift check compares with what the commit's transformer emits, `lowerProgram` accepts it (`fact_lowerProgram`), galaspec's run with 120 steps ends normally printing `3628800` (`fact_spec_run`, ten iterations through the unfolding lemmas), so GoCore's from depth and fuel 1443 on does (`fact_program`); `spin`, `Println(spin(0))`: galaspec diverges (`spinM_spec_diverges`, step 3d's argument lifted to `main`), so GoCore runs out of fuel at every depth and fuel (`spin_program_diverges`). |
| `Gala.GoCore.Full.progEq_sound`, `Gala.M6.validate_correct`, `validate_diverge`, `progEq_refl_fact`, `progEq_refl_sw`, `fact_validates` | **M6, step 2: the validator** (`Gala/M6/SynEq.lean`, `Validate.lean`, `ValidateInst.lean`). `validate K p q` holds when the lowering of `p` at `K` is `q`, compared by `progEq`, a structural, alpha-sensitive comparison over GoCore's syntax proved sound (`progEq_sound`; completeness is not proved, so a wrong `false` only rejects). `validate_correct` and `validate_diverge`: M5's whole-program statements for the transpiler's own Go, with `validate K p q = true` and `11 ≤ K` as the hypotheses. Instances: `progEq q q = true` on `factProgGo` and `swProg`, and `tco_factorial`'s text validates at `K = 11`. CI's differential run decides `validate` with the compiled `validate check` on the Go and Core JSON this commit's CLI produces, at the least `K` from 11 to 200 that lowers the program, and holds the validated programs to `validated_programs` in `baseline.json` (5 at step 2: 4 examples, 1 generated program). Rests on: GoCore's fidelity to Go (tested), the Go AST exporter and its normalization (trusted), galaspec (the definition), the Lean compiler and JSON readers (trusted); gc's copying in bodies `Body3` refuses is outside coverage (docs/FORMAL_SEMANTICS.MD, "M6"). |
| `Gala.M6.evalExpr_ctree`, `execStmts_fold_lit`, `execStmts_fold_tree`, `validateFold_correct`, `validateFold_diverge`, `fact_validatesFold`, `sum_fold`, `foldable_2p63`, `foldable_neg2p63` | **M6, step 3: constant expressions in `main`'s declarations** (`Gala/M6/Fold.lean`, `FoldValidate.lean`, `FoldInst.lean`). `validateFold K p q` holds when `q` is the lowering except for `main`'s body, whose top-level untyped one-spec `var` declarations of constant integer expressions, folded exactly (`cval`: unbounded integers, never wrapped, undefined past 512 bits, on a division by zero or a negative or too large shift), are the lowering's; each folded value must fit `int` (`foldable`, checked, not inferred from gc accepting the Go), and `Order.gc q = q` is checked. `evalExpr_ctree`: GoCore evaluates such an expression to its untyped value from its height on. `execStmts_fold_lit`/`execStmts_fold_tree`: the CLI's body and the folded one agree wherever the one compared against does not run out of fuel, with `foldDepth` more depth one way. `validateFold_correct` and `validateFold_diverge`: step 2's statements for such a `q`, with `foldDepthOf q` more fuel. Instances: `2^63` is not folded, `-2^63` is; `var sum = 16 + 1` folds to `17`; `tco_factorial` validates with folding; `FoldInst.lean` pins `cval` against Go's values for `^`, `>>`, `/` and `%` on negatives. `validate check` decides `validateFold`; `hex_literals` validates, 6 programs in all. Rests on step 2's entries; `int` is 64 bits (part of GoCore's fidelity to Go). `Gala.M5.big_lowerProgram`, `litsE_pat`: `lowerProgram` refuses a program with an integer literal outside `int` anywhere, patterns and defaults included (`litsOK`), so no lowered literal is one gc rejects; it refuses none of the programs it lowered before. |
| `Gala.M5.funcArgs_resolve`, `resolve_run`, `resolve_pins`, `resolve_lower_pins`, `resolveArgs_argSlots_error` | **M7: named arguments and constant defaults** (`Gala/M5/Resolve.lean`, `ResolveInst.lean`). The lowering resolves a call of a top-level function (no local of its name) to positions (`resolveArgs`), in two shapes. Shape A: every argument positional, with literal defaults for the trailing parameters left out. Shape B: every written argument a literal, in any order, with literal defaults for the parameters left out. Defaults are constant-folded first. `funcArgs_resolve`: galaspec's `funcArgs` on the written arguments and `evalList` on the resolved ones agree (`AgreeF`: the same result and state, or both out of fuel); a literal neither panics nor prints, so the order of evaluation does not matter. `call_sim3` and `call_sf` use it, with `KszOK` charging each function's defaults (`ndflt`) to `Q`. In the fuel half, either GoCore runs out on the written arguments or the claim's bound with the stutter bound leaves galaspec more steps than the defaults take. Pinned: the reordered `describe` and `divide`, `greet("World")` and `greet("World", punctuation = "?")` resolved and lowered; refused: `divide(divisor = show(4), dividend = show(20))` (both arguments print), a named argument to a local named `greet`, a parameter named twice, an unknown name, a positional argument after a named one, a parameter left out with no default, too many arguments. `resolve_run` computes galaspec's run of the reordered `describe` both ways. `named_args` and `default_params` validate: 9 programs. |
| `Gala.M5.initLoop_sim`, `Gala.M6.initCheck_sound`, `initCheck_cells` | **M7: the std route, step 1, initialization checked** (`Gala/M6/InitCheck.lean`, `InitCheckInst.lean`; `initLoop` is the loop `runProgramAt` itself calls, in `Gala/GoCore/Run.lean`). `initCheck q d f` runs the initialization loop `runProgramAt` runs before `main` (`initLoop`) at depth `d` with `f` steps from the start state. It accepts when the loop ends `ok` with nothing printed, no deferred call, `recover` or printing pending, and only the variables of `initPackages` (`std`, `go_builtins`, `errors`) made. `initLoop_sim`: GoCore's fuel adequacy (`initPkg_sim`) for the loop. `initCheck_sound`: at any larger depth and steps the loop ends `ok` in the accepted state, with only more steps left. `initCheck_cells`: the same cells (poisoned ones included), globals and maps, and nothing printed. A poison is made by the handler of `unsupported`, which `fuel` never reaches, so it is the same at every larger budget. `validate` runs the check compiled and prints the least `D` and `S`. On the real `std`: `D = 15`, `S = 1`, 8 globals, 10 cells, 1 map. Pinned by `#guard`s (Lean's kernel does not evaluate `buildCtx`): a poisoned `std` variable accepted, the same poison at a larger budget, no acceptance below the least depth; refused: initialization that prints, panics, stops `unsupported` in `go_builtins` (not quiet), or makes a variable of `main`, and a package outside `initPackages`. Step 2 (next row) lets such programs validate. |
| `Gala.M6.funRel_tr`, `stdOptOKb_sound`, `mainEqb_sound`, `buildPkg_names`, `runProgramAt_init`, `init_end`, `validateStd_correct`, `validateStd_diverge`, `validateStd_of` | **M7: the std route, step 2, `main` from the initialized state** (`Gala/M6/StdRoute.lean`, `StdRouteInst.lean`). M5's simulation of `main` holds for every context meeting `FunRel` and every state meeting `Inv3`, so it is applied to `buildCtx (Order.gc q)`, the transpiler's own program, from the state initialization ends in. `runProgramAt_init`: a run is `initRun`, then `main` from the state it ends in. `init_end`: that state is `initCheck`'s, quiet, cells and types in step. `stdRoute` decides on `Order.gc q`: first package `main`, equal to the lowering's and read with the same import names (`mainEqb_sound`, `buildPkg_names`); no package `fmt`; `std` holds the excerpt, each declaration in the file its table gives, and declares no `uint8` or `bool` (`stdOptOKb_sound`). `funRel_tr`: `FunRel` carries over. `validateStd_correct`, `validateStd_diverge`: M5's statements for `q` at every `m ≥ max(D, (K + progS) * n + 3 + S)`. `validate check` prints `validated K=<k>: init D=<d> S=<s>`; `validateStd_of`: that verdict is `validateStd` at those numbers. Pinned by `#guard`s: a `std` with an extra `Option` method validates; refused: `std` declaring `uint8`, `std` missing an excerpt declaration, a dot import in `main`, two packages of one path. No corpus program gains yet: the transpiler's generated `Copy`, `Equal`, `String` methods are step 3. |
| `Gala.M5.sprintf_correct`, `sprintf_inst`, `lowerProg_fmt`, `lowerProgram_fmt`, `lowerMain_fmt`, `pct_lowerC`, `pct_spec_ok`, `pct_gocore`, `sinc_lowerC`, `sinc_fmt`, `sinc_funRel`, `sinc_spec_ok`, `sinc_gocore`, `cmpOk_lowerC`, `cmpBad_lowerC`, `cmp_body3`, `cmp_not_body3` | **M5, step 5b: interpolation** (`Gala/M5/SprintfGo.lean`, `Call.lean`, `DivExpr.lean`, `CallOrder.lean`, `Prog.lean`, `Program.lean`, `InterpInst.lean`). `lowerC` lowers `s"..."` whose embedded expressions lower to `int`, `bool` or `string` (a literal string part is a run of text) as the CLI's `buildSprintfCall` writes it: with no embedded expression the plain literal of the text (`%` kept single); else `fmt.Sprintf` of the format string (each run with `%` doubled, `%d`, `%t` or `%s` per embedded expression) and the arguments, where the lowered code may call `fmt` (`Sigs.fm`), no local is named `fmt`, and the format string's length `n` has `n + 9 ≤ K` (GoCore's `sprintf` spends a unit of depth per character). `sprintf_correct`: on related base values, GoCore's `fmt.Sprintf` model returns exactly galaspec's interpolation text, with no output and no step; both are models (GoCore's `fmt` trusted, tested against `go run`), it shows they agree, not that Go does; pinned on `n=%d%% done %t %s` with `-42`, `true` and `héllo` (`sprintf_inst`). `calls_correct`, `body_correct` and the divergence theorems cover the new case unchanged in statement (`interp_sim3`, `interp_sf`: galaspec ticks at the node and at each literal run, GoCore at neither). The `fmt` import is decided in one place (`withFmt`, for `lowerProg` and `lowerProgram`): lowered with `fmt` allowed where nothing of the program is named `fmt`, the file imports `fmt` exactly when some lowered body calls it (`lowerProg_fmt`, `lowerProgram_fmt`; a `main` that prints is one, `lowerMain_fmt`), and otherwise the functions are lowered again with `fmt` not allowed. gc's order: `canon` reads a `fmt` call's arguments as Hoist's `scanFmtArgs` does (`canonFmt`, a comparison argument an O-node gc copies at its place when the statement's rewrite is on), so a body is `Body3` exactly when these events fire no trigger: `s"${x / y < 3}${inc(x)}"` is (`cmp_body3`), `s"${x / y}${inc(x) < 3}"` is not (`cmp_not_body3`). Instances through `calls_correct`: `s"100% sure"` lowers to the literal `"100% sure"` and both sides give `100% sure` (`pct_*`); `s"${inc(5)} and ${7}"` lowers to `fmt.Sprintf("%d and %d", inc(5), 7)` and, in a file that imports `fmt` (`sinc_funRel`), both sides give `6 and 7`, `inc(5)` evaluated first (`sinc_*`). An embedded string literal `${"b"}` reads as a literal run in Core and is written as text, where the CLI writes `%s` and an argument: same output, an M6 normalization. Not yet: printing as a statement outside `main`, structs and sealed values printed, `f"..."` format specs. |

### How much of `examples/` steps 3a to 5b lower

`formal/scripts/CallCount.lean` sorts every function of the examples' Core JSON
(`galacore`, constant-folded as galaspec runs it) by the first reason the lowering leaves
it out. The examples export 576 files, with 1,613 functions (on the 2026-11-27 snapshot of `examples/`;
the counts below use it):

| Reason | Functions |
|---|---|
| no result, other than `main` (functions returning nothing; step 5c, conditional) | 115 |
| a parameter or result not `int`, `bool`, `string`, a struct or a sealed type of those | 648 |
| a struct the table leaves out though each field's type is in it (a recursive struct counts under the signature row) | 0 |
| parameter names Go rejects or that do not bind (`_`, `true`, `false`, repeated) | 0 |
| the body reads a package-level name (the lowering knows only locals) | 18 |
| a call names an argument or leaves a defaulted one out | 0 |
| the body calls something not lowered (another function left out, `Println`, a lambda; a struct's or case's constructor is not counted here since step 4b1b) | 86 |
| a `match` with a literal sub-pattern, `case Rect(w, 3)` (deferred: none would lower) | 6 |
| a `match` with a struct's extractor | 5 |
| a `match` with an extractor inside an extractor | 1 |
| a `match` in a body that interpolates a string, `s"..."` (17 before step 5b) | 8 |
| a `match` as a statement of a block (deferred; would make 1 more program whole) | 2 |
| a `match` used as a value, the transformer's IIFE (deferred; would make no more program whole, a lower bound: callers of such a function are not re-lowered) | 2 |
| a `match` `return`ed from inside a statement or a lambda (`return x match` at a tail lowers since step 4c2c) | 0 |
| a `match` on a sealed parameter with a guard on a catch-all `_` or binder | 1 |
| a `match` with a guard on a binder, its subject not a sealed parameter, `case n if n < 0` (the CLI binds `n` in the body only where it reads it) | 1 |
| a `match` with a guarded extractor, on a parameter of a sealed type, whose guard or body does not read one of its binders (the CLI binds in each block only the binders it refers to) | 0 |
| another `match` (alternatives `A \| B`, named or parenthesized sub-patterns, a subject not a sealed value, ...) | 14 |
| a `return` inside an arm of an `if` used as a value (Go's would leave the IIFE, GALA's the function) | 4 |
| looped by the transformer, refused by the loop lowering where the recursive one would not | 0 |
| a field read through a `var` field of a struct type (`s.B.Y`; refused, step 4b1) | 0 |
| a bare nullary case `C` as a value (refused, step 4b1b; the CLI lowers it since #1519) | 3 |
| `==` or `!=` of sealed values (refused, step 4b1b) | 0 |
| another body shape (an assignment, a loop, ...: later steps) | 19 |
| excluded by the order predicate (`Body3`), no struct in the body | 0 |
| excluded by the order predicate, with a field read, a `Get` call or a struct literal (a field read before a call: Hoist's model counts it as changeable and able to panic) | 1 |
| refused: does not fit gc's scope (`fitsSs`, step 3d; since step 4c1, `area` in `user_names_like_generated`: see below) | 1 |
| a parameter a call may change (a function literal assigns it) | 0 |
| lowered, `Body3`, a self-tail-call loop (step 3c) | 7 |
| lowered, `Body3`, with an `if` used as a value or as the last value (step 3b) | 19 |
| lowered, `Body3`, otherwise | 79 |
| `main`, refused by `lowerMain` (step 5a1) | 565 |
| `main`, excluded by the order predicate or not fitting gc's scope | 0 |
| `main`, lowered (`lowerMain`, `Body3`, fits the scope of its file with `import "fmt"`; step 5a1) | 8 |

| Whole programs (573 with a `main`; step 5a2) | Programs |
|---|---|
| lowered whole by `lowerProgram` (the theorems' hypothesis, some `K ≥ 11`) | 6 |
| of them, lowered at `K = 11` | 3 |
| refused: a package-level variable (the theorems are for programs without package-level state) | 47 |
| would be whole if a `match` as a statement lowered (deferred; step 5a1's whole-program predicate, without the final file's fit check) | 1 |
| would be whole if a `match` used as a value lowered (deferred; same predicate) | 0 |

Of the 277 functions with signatures of the lowered kinds (280 before step 4b2, which
refuses a sealed type with a case of three fields; 246 before step 4b1b, which adds sealed
types; 241 before step 4b1, which adds structs with a field of a struct type),
81 lower (80 before step 4c2c, 67 before step 4c2b, 61 before step 4c1): 57 with no `if`
used as a value or as the last value, 17 with one (step 3b), and 7 as self-tail-call loops
(step 3c). 20 of them have a `match` (6 before step 4c2b), and 7 take or return a sealed value (1 before
step 4c1); 18 take, return, build or read a struct or a sealed value. Step 4c2b lowers 13
more functions, each with a `match`: 9 whose `match` it newly takes (on an `int`, `bool` or
`string`, or with a guarded `_`), and 4 whose `match` lowered already but that call one of
those 9; 34 of the 132 files lower whole (30 before it). Step 4c2c lowers 1 more,
`return key match {..}`, and no more files whole. Of the 66 functions the `match`
row held before step 4c1, 6 lowered in step 4c1, 9 more lower since step 4c2b, 1 more since step 4c2c, 1 is
refused for not fitting gc's scope, and the rest wait in the `match` rows above. Step 4c2a
(guards on extractor arms) lowered none of them: the corpus's guards sit on catch-alls of
base subjects (lowered since step 4c2b), in bodies that interpolate, on one binder of a
base subject, and on the one guarded extractor whose body does not read its binder
(`Some(n) if n == 0 => "zero"`, a struct seen through an extractor, not a sealed value).
The interpolation row (17) holds
back more sealed-subject candidates than any `match` shape. Most of the 34 functions step 4b1b brings into the lowered kinds have a `match`
(the `match` row grew by 25 under step 4b1a's order of reasons); step 4b1b exists to give
those their values. On the same examples,
before step 4a, 50 of 202 lowered. One function with a nested struct is excluded by the
order predicate: GoCore's model of gc counts a field read as reading state a call may
change, so a field read before a call in one operand list is refused. None is refused only
for reading through a `var` field of a struct type, which the lowering does not take.
No lowered body has an IIFE that changes a variable of the function around it (which would
make the body not fit gc's scope): the only assignment is a loop's, of its parameters,
outside every function literal, and the measured count of parameters a call may change is
0. One is refused for not fitting gc's scope (since step 4c1: `area` in `user_names_like_generated`, whose parameter
named `panic` hides the builtin the `match`'s final `panic(..)` calls): the script checks `fitsSs` in the
program of each file's lowered functions and structs, as `lowerProg` does. Whole programs: of the 132
files with a function of the lowered kinds, `lowerProg` (which lowers every such function or
none) lowers 44 (34 before step 5b, 30 before step 4c2b, 27 before step 4c1, 27 of 133 before step 4b2, 27 of 118 before step 4b1b, 27 of 116 before step 4b1, 22 of 98 before step 4a); of the 88 others, 87 have a function that does not
lower yet and 1 is refused for a body that does not fit (`user_names_like_generated`, for `area` above);
none is refused for its names or its sealed types' names (since step 4b2 the fit check covers each
`Unapply` and `std`'s `Some.Apply` and `None.Apply` too).

Step 5a1 sorts `main` on its own: 7 of the 573 `main`s lower (`hex_literals`, `match_nested_subject_unread`, `tco_deep_sum`, `tco_factorial`, `tco_match_self_call` and two whose programs have another function that does not lower), so 88 functions lower in all. Step 5a2's `lowerProgram` accepts 5 programs, the theorems' scope: `hex_literals`, `match_nested_subject_unread`, `tco_deep_sum`, `tco_factorial` and `tco_match_self_call` (the 3 without a `match` at `K = 11`: a `match` of `m` arms lowers from `K = 16 * m + 100` on). 47 programs declare a package-level variable and are refused. With a program column, the deferred `match` rows hold back: as a statement 1 program, used as a value none.

Step 5b lowers interpolation `s"..."` whose embedded expressions are of a base kind, anywhere `lowerC` lowers an expression: 25 more functions (24 of the lowered kinds, 81 to 105, and `if_expression_block`'s `main`), so 113 lower in all (88 before), and `lowerProgram` accepts 6 programs (`if_expression_block` added; 3 at `K = 11`, a format string of `n` characters needing `n + 9 ≤ K`). The `match` row for bodies that interpolate falls from 17 to 8: the rest stop at another `match` shape. Re-measured with a program column: a `match` as a statement holds back 2 functions and 1 program, a `match` used as a value 2 functions and no program.

Re-run on 2026-12-11 (master after step 5b) on the same 2026-11-27 snapshot: 113 functions and
6 programs, every row as above, and `lowerProg` lowers 44 of the 132 files. On `examples/` of
2026-12-11 (620 files, more examples): 120 functions lower, `lowerProgram` accepts the same 6
programs, and 47 of 144 files lower whole; the deferred `match` rows are unchanged.

Step 5c (printing as a statement outside `main`, unit-result functions called as statements)
is not done. 4 programs on either snapshot are held back by unit-result functions, and each
also needs something else
(`match_stmt_guard_dispatch` a `match` as a statement, `match_void_branches` `Option`,
`match_void_dispatch` a recursive sealed type, `with_main` an `init`). A `match` as a
statement alone would add 1 program, with 5c 2; both stay deferred.

Before step 4b1, 5 functions were left out only for a struct field of a struct type. Of
the examples' 90 sealed types, 40 are in the sealed table (41 before step 4b2); the
others, by the first reason: 7 recursive, 2 with a case field of a struct or sealed type, 14
with a case field of another type (a list, an option, a function), 26 in a program that
declares methods, 1 with a case of three fields or more (step 4b2); none for a `var` case
field, a slot name at two kinds, a field named like a generated method or a field
`Apply`'s parameter would shadow, and none with two cases of one tag. Lifting the refusal of
programs that declare methods was measured at step 4c1: 1 more function would lower and 1
fewer whole program, since the sealed types it admits sit in programs whose other
functions do not lower yet, and galaspec's declarations would have to record methods; it
waits.

### The subject's static type

galaspec and the transformer decide what a bare pattern name means differently: galaspec
at run time, from the value's sealed type (`classifyPatName`), the transformer statically,
from the type it inferred. M3's retired theorem took their agreement as a hypothesis
(`HasTy`). M5 needs no such hypothesis: for programs the lowering accepts, the subject's
type is a consequence of the simulation (its kind-indexed value relation, given `Inv3` at
entry, which step 5 discharges). For other programs M5 claims nothing, and T7 remains a
tested property of the analyzer.

These are theorems about the *spec* (and M5's reference lowering into GoCore, and one
program's translation under gala2lean's prelude), not about the transpiler.

Not proved: T5–T7.

## GoCore: the Go the transpiler emits (M4)

`gocore` (`Gala/GoCore/*.lean`, `GoCoreMain.lean`) runs the transformer's actual Go
output, read by the Go AST exporter (`internal/formal/gocoreexport`), together with the
Go of the GALA packages it imports: the program's sealed types and their `Unapply`,
`Equal` and `String` methods, and the standard library's generated Go, run as the Go they
are. It is a model of the Go subset the transpiler emits, not of Go, and its fidelity to
Go is tested, not proved.

| Construct (Go spec section) | Modelled |
|---|---|
| Integer types of every width, wrapping; untyped constants exact, checked representable where typed ("Constants", "Integer overflow", "Representability") | yes |
| `+ - * / % & \| ^ &^ << >>`, unary `- + ^ !`, `&& \|\|`, comparisons; division by zero and a negative shift count panic with Go's runtime text ("Arithmetic operators", "Comparison operators") | yes |
| Variables as cells: `&x`, `*p`, pointer equality by identity, field addresses ("Address operators") | yes |
| `:=`, `=` (two phases), `op=`, `++`/`--`, `var`, blocks and shadowing ("Assignment statements", "Blocks") | yes |
| `if`, expression `switch`, type `switch`, `for` with `break`/`continue` and per-iteration loop variables ("If statements", "Switch statements", "For statements") | yes |
| Functions, methods with value and pointer receivers, method sets, method values, closures, named results ("Function declarations", "Method sets", "Function literals") | yes |
| Structs, composite literals, interface values (their interface type and dynamic value; a nil pointer inside one is not nil), type assertions ("Struct types", "Composite literals", "Interface types", "Type assertions") | yes |
| Generic functions and types, type arguments explicit (in part too) or inferred from the arguments, through pointer, slice, array, generic and function types, typed arguments before untyped constants, an untyped constant's default type for a parameter no constraint mentions and whose own has no core type, a generic defined type against a type literal (inexact unification), and a generic function passed by name to a generic call (not in a `defer` statement), inferred left to right from what the other arguments fix ("Instantiations", "Type inference"; fixture `inference_generic`). This is a subset of Go's inference: every equation GoCore uses is one Go has, so when it binds every type parameter it reaches Go's unique solution, and otherwise it stops `type-inference`, at Go's joint step (a generic function argument fixed only together with an untyped constant, `unsupported_inference_generic_ref`), at constraint type inference through a core type (`unsupported_inference`) and through methods (`unsupported_inference_method`), and at a generic function used as a value elsewhere | yes |
| Package-level variables in dependency order, then `init` functions; packages in import order ("Package initialization") | yes |
| `panic` with Go's printed text: a string, an error's `Error()`, a Stringer's `String()` ("Handling panics") | yes |
| `fmt.Println`, `Print`, `Sprint`, `Printf`, `Sprintf`, and `Errorf` without `%w` (`errors.New` of its text, run from Go's `errors.go`, so tested only by the differential run: `examples/match_type_switch.gala`, `struct_pattern_interface_subject.gala`, and through std's `recoveredError` `try_panic_non_string_value.gala`), with `%v %d %s %t %x %X %e %E %f %F %g %G %c %T %%`, and on integers, booleans and strings the flags `- + space 0 #`, a width and a precision (`fmtInteger`, `fmtS`); on floats the flags `- + space 0`, a width and a precision, the digits the exact value rounded half to even (`fmtFloat`, `strconv.FormatFloat`); `String`, `Error` and `Format` by method set; `&{...}` for a top-level pointer to a struct; no methods through unexported fields | yes (a model); a flag on a composite value, `%+v`, `%#v`, `#` and `%b %x` on floats, `*` widths and argument indexes are not; nor is `%T` of a type with an interface type with methods or a struct type with fields in it, with a local type in a type argument, or, outside type arguments, of a package whose name GoCore cannot tell from its path |
| `std.FormatStruct`, `Copy`, `Equal`, `EvalOperand`, `recoveredError` (a recovered panic's error, its stack left nil; a panic value neither an error nor a string as `fmt.Errorf("panic: %v", r)`), `Immutable.Format`, `(*panicError).Format` (hand-written, reflective) | yes (models, `libFuncs` in `Gala/GoCore/Eval.lean`) |
| Slices and arrays: slices sharing an underlying array, `len`, `cap`, `make`, `append`, `copy` (from a string too), index and slice expressions (the full `a[l:h:m]` too) with Go's runtime panic text, literals with keys, `[...]T`, elided element types; arrays compared element by element, slices only with `nil` ("Slice types", "Array types", "Index expressions", "Slice expressions", "Appending to and copying slices") | yes |
| The capacity `append` gives a growing slice, which the spec leaves open | yes: gc's (Go 1.25.5, amd64), `Gala/GoCore/GcRuntime.lean`; where gc's choice depends on escape analysis, a run that would tell the two apart ends `unsupported` (`cap-escape-dependent`, `append-escape-dependent`, `slice-escape-dependent`) |
| The order of evaluation of operands, which the spec leaves open beyond the order of calls among themselves ("Order of evaluation") | yes: gc's (Go 1.25.5), `Gala/GoCore/Hoist.lean`. Calls, builtins, slice expressions, type assertions, `[]byte(s)` and `&&`/`\|\|` are evaluated at their place, the other operands after them, as gc's order pass does; a statement where gc's choice depends on a static type (a value converted to an interface, which gc copies early or reads late by its type, where the declared types the syntax shows do not settle it), or whose place cannot hold the rewrite (a `for` condition, a `switch` case, a package-level initializer), ends `unsupported` (`eval-order-*`) when the two orders could be told apart there |
| `range` over slices, arrays (through a pointer too), strings and integers; variadic functions, `f(xs...)` ("For statements with range clause", "Passing arguments to ... parameters") | yes |
| `slices.Clip` | yes (a model) |
| `fmt.Stringer`, the defined interface type `interface { String() string }`, kept distinct from an identical literal interface ("Type identity") | yes (`libType?`) |
| `errors` (`errors.go`: `New`), `strconv` (`atoi.go`, `quote.go`, `isprint.go`: `Atoi`, `ParseInt`, `ParseUint`, `Quote` and their errors, but for a bad base or bit size, which uses `Itoa`), `unicode/utf8` (`utf8.go`: `RuneCountInString` and the rest of the file), `slices` (`sort.go`, `zsortanyfunc.go`: `SortFunc`, gc's pdqsort, so a comparator is called in Go's order, tested by `examples/sort_comparator_calls.gala` on random, reversed and already sorted input and on input with repeated keys, which go_interop's index tie-break makes distinct, so pdqsort's equal-element path (`partitionEqualCmpFunc`) is never reached from GALA; `SortStableFunc`, in the same file, runs if reached but is untested, as no GALA code reaches it), `cmp` (`cmp.go`) and `math/bits` (`bits.go`, `bits_tables.go`) | yes: Go's own source, read from the pinned toolchain's GOROOT and run as it is (`gocoreexport.RunnableStdlib`), when the program uses only names those files declare (a sort that reaches pdqsort's pattern breaking, `1 << bits.Len(...)`, stops: GoCore does not type an untyped constant shifted by a non-constant from its context); `internal/stringslite.Clone`, which their errors use, is a model (strings are immutable, so the copy is the string) |
| Local `const` declarations; a shift of an untyped constant in a constant declaration, or converted (`T(1 << s)`, which gives it the type `T`); `[]byte(s)` of a constant string (capacity its length, gc's choice) and, in a range clause, of any string; `string(b)` of bytes that are valid UTF-8 ("Constant declarations", "Operators", "Conversions to and from a string type") | yes; `[]byte(s)` of a non-constant string elsewhere (its capacity depends on escape analysis), `[]rune(s)`, `string(b)` of bytes that are not valid UTF-8 (GoCore's strings are) and a shift of an untyped constant in another context are not |
| `float32` and `float64`: untyped float constants exact (rationals), with the kind order integer, rune, floating-point; IEEE 754 arithmetic, one rounding per operation to the type's width (no fused multiply-add, a gc choice); comparisons with NaN unordered; division by zero an infinity or NaN; conversions rounded to nearest, ties to even, and to integers by truncation; `%v` as `strconv`'s shortest `'g'` ("Constants", "Numeric types", "Arithmetic operators", "Conversions") | yes; a float to an integer out of range (or an infinity or NaN), `math`, and complex numbers are not |
| `defer` and `recover`: the deferred function and arguments evaluated at the `defer`, the calls run newest first when the function returns or panics, after a `return` set the results; `recover` stops a panic only called by a deferred call itself (an exact call depth); a panic in a deferred call replaces the current one; the panic's text made when it ends the run ("Defer statements", "Handling panics") | yes; recovering a runtime error, `panic(nil)` and deferring a builtin, conversion or another package's function (`defer fmt.Println`) are not modelled |
| Maps, channels, `go`, `select`, labels, `goto`, `fallthrough`, conversions between strings and slices but `[]byte(s)` and `string(b)` (above), Go's standard library beyond the `fmt` functions, `fmt.Stringer`, `slices.Clip` and the files above | no: a run that reaches one ends `unsupported:<construct>` |

A run ends `ok`, `panic` (with Go's text), `fuel` (out of steps or depth: inconclusive),
`unsupported:<construct>`, or `stuck`, which no program Go compiles reaches: a GoCore or
exporter bug. GoCore's semantics is defined for programs `go build` accepts; on others its
answer is unspecified.

Besides the constructs in the last row, a run ends `unsupported` at:
- a failed type assertion (Go's panic text names the static interface type);
- `==` on values Go cannot compare (`uncomparable`);
- an untyped constant shifted by a non-constant count (`untyped-shift`), whose type comes
  from its context;
- an interface type that embeds another (`embedded-interface`);
- a member promoted from an embedded field (`promoted-selector`);
- a `String` or `Error` method that panics while `fmt` prints, except on a nil pointer,
  which prints `<nil>` as `fmt` does.

In a package of `quietInitPackages` (`Gala/GoCore/Run.lean`, the same list as galaspec's
`noOutputInitImports`, kept equal by `TestNoOutputInitImportsInStep`), a variable whose
initializer reaches a construct outside GoCore, such as reflection in `std/types.go`, is
left poisoned: reading it ends the run `unsupported`. This rests on the assumption galaspec
and gala2lean share, that these packages print nothing and do not panic while they
initialize; it is an entry of the trusted base (docs/FORMAL_SEMANTICS.MD, "What is
trusted"), not proved for the real `std` (M6, step 4). In any other package such an
initializer ends the run `unsupported`.

**Tested:** `formal/tests/gocore` holds Go programs whose output, outcome and panic text
come from a real `go run` (`tests/gocore/regen.sh`). They cover:
- integer wrapping and shifts;
- method sets and `fmt`: a value-receiver `String` for `T` and `*T`, a pointer-receiver
  one only for `*T`, an unexported field;
- control flow and loop variables;
- initialization order;
- interface values: a nil pointer in an `error` that is not nil, comparison by dynamic
  type, reassignment to another dynamic type, method values, `init` functions, `<nil>` for
  a nil receiver;
- generics, two panics, fuel and an unsupported construct;
- gc's order of evaluation (`eval_order`, `eval_order2`, `eval_order3`, `eval_order4`,
  `eval_order_call`): a
  variable read after a call in the same statement changes it, nested calls, `&&` and `||`,
  `len`, slice expressions, method calls, `:=`, `var`, `op=`, `if` conditions, `return` and
  `defer` arguments, output from a call before an earlier operand's panic, and the
  operands gc reads late whatever their type (a field through a pointer parameter or a
  pointer assertion, a dereferenced receiver, a struct passed as a struct); and the type-dependent
  case that stops (`unsupported_eval_order`); and a division by zero written before a call
  of a function that prints (`eval_order_call`: gc calls first, so the output comes before
  the panic; M5 step 3a's `Body3` excludes such statements); the same before a function
  literal called at once, the transpiler's IIFE (`eval_order_iife`: the literal's body
  prints before the panic);
- #996 (`match_leaky`): hand-written Go, not transformer output, a simplified sketch of a lowered
  `match` on #996's witness program; the leaky shape, which binds an arm's binders before
  its `if`, prints `6` and the scoped shape `10`;
- the transpiler's self-tail-call loops (`tail_loop`): a sum, a gcd, a swap of
  parameters (`sw(1, 2, 2)` is `-1`; assigning in place without the temporaries would
  give `0`) and an argument whose division by a parameter panics on the last
  iteration, after each iteration's output;
- the transpiler's IIFEs (`iife_shapes`): its Go for `if` used as a value, as a `var`'s
  value, an argument, with an arm of statements, and a function's tail `if`, the Go M5
  step 3b's lowering gives for the same functions;
- string ordering (`string_order`): Go orders strings byte-wise, GoCore by code point,
  and on these strings (multi-byte ones differing in a lead or a continuation byte,
  prefixes, untyped constants, a defined string type, a sort) the two agree, as they
  must on valid UTF-8. Tested on these strings, not proved;
- local types (`local_types`): one type per declaration, whatever the call or iteration,
  and another declaration of the same name another type; in a generic function or a
  method of a generic type, one type per instantiation, whether the type mentions the
  type parameters or not, a function literal's included; a recursive type, a type that
  outlives its function in a closure, an alias, a local interface, a type switch; a
  definition naming local constants (`[n]T`); a local type shadowing a package-level type
  (with a `String` method) or a variable, a variable shadowing it in an inner block, and a
  later spec of the same declaration not yet in scope for an earlier one; and a conversion
  to a local type, which gc reads late like any conversion. A generic local type stops the
  run (`unsupported_local_generic_type`).

Where GoCore stops on the corpus, and why. Tested programs only: each is the first
construct a run reached, so a program may stop at another once it is modelled.
- **Out of reach by design:** a `range` over a map of two or more entries (Go randomizes
  the order), channels and goroutines (`time.After`, `go`), the file system and the
  environment (`os`, `io/fs`), output that depends on the operating system
  (`path/filepath`), `context`, `net/http`, and reflection (`encoding/json`, and the
  reflective fallback of std's `Copy` and `Equal`).
- **Deferred, reachable but costly:** `strings` and `bytes` (their Go source calls
  `internal/bytealg`, written in assembly, and `unsafe` for `strings.Builder`; models of
  both would be trusted), `time` (a large package, with time zones), complex numbers
  (arithmetic and printing), and Go library packages used by a single program each
  (`net/url`, `net`, `regexp`, `sync`, `sort`, `math`, `crypto/sha256`, `testing`,
  `fmt.Fprintf` to an `io.Writer`); a selector promoted through an embedded field.
- **Deferred, reachable but little gained:** items cheap on their own, whose programs
  stop again right after them:
  - generic local types (`type Box[T any] ...` in a function body), which gc 1.25.5
    accepts; the run stops at the declaration (one program);
  - `strconv.FormatInt` (`itoa.go` would run as it is): its only program also uses
    `math/big`;
  - `slices.IndexFunc`: `slices.go` imports `unsafe`, which the runnable-file guard
    refuses;
  - a recovered runtime error (`recover-runtime-error`): its programs then read the
    panic's stack (`PanicStack`, through `runtime.CallersFrames`, which GoCore does not
    run);
  - a `String` method on a pointer receiver and `fmt.Formatter` (`pointer-string`,
    `fmt.Formatter`): their programs also print with `%#v`, which is not modelled;
  - `runtime.Compiler`: one program; a model of the constant would add to what is
    trusted for it alone.

The differential run (`internal/formal/difftest`) runs every compiled program's Go through
GoCore and compares it with `go run`; its results are in the "GoCore" part of the
generated section below.

## gala2lean

[gala2lean](README.md#gala2lean-a-third-oracle) translates the programs it covers to
Lean definitions. It translates subset S1 and the S2 constructs galaspec models (as
galaspec models them, except as listed below):

- an operator expression of literals only, a Go untyped constant: each maximal such tree
  is evaluated before translation with Go's own constant arithmetic (`go/constant`, as
  Go's type checker does, so `(1 << 70) >> 68` is 4) and written as its value. What
  Go rejects at compile time is reported (`untyped-constant`, #1237), never wrapped:
  an integer result outside int64, an integer of more than 512 bits at any step (the
  type checker's limit), a division by zero, a negative shift count or one above
  Go's bound. A name is never a constant: a `val` lowers to a Go variable;
- interpolated strings `s"..."`, each part printed as `Println` prints it;
- named arguments and default values: arguments in the order written, then each
  left-out default in parameter order, in the callee's scope; package-level
  initialization follows the defaults a call leaves out, and only those;
- lambdas, function types and functions as values. A `var` a lambda refers to lives in a
  reference cell in the program state (one heap per type), so the lambda and the code
  around it share it, as GALA's capture by reference says; a `func() T` parameter turns
  a plain argument into a thunk;
- placeholder lambdas, `rs.Map(_.Lo)` or `nums.Map(if (_ > 2) "a" else "b")`, as the
  transformer makes them: at a call argument or default value whose slot is a function
  type of k parameters, a lambda of the k `_` written in the argument (outside nested
  lambdas, case clauses and interpolated strings), in source order, where no other slot
  could take one. Every argument around it, up to the nearest lambda or case clause,
  has a slot known not to be a function type (`int`, `int64`, `string`, `bool` or `any`, a
  declared struct or sealed type, or std's `Option`, `Either`, `Tuple`, `Tuple3`, `Tuple4`,
  `Array`, `List`, `HashMap` or `HashSet`; never a name the program declares as a type
  parameter), and so has every argument
  between it and each `_`, so the innermost function slot around each `_` is its own.
  Everything else is reported (`placeholder-lambda`): a `_` a nested function slot would
  take, one under a slot whose type is not known (a type parameter, say), one in a case
  clause, a nested lambda or `${...}`, and a count of `_` other than k;
- `Some`, `None`, `Left` and `Right`, as the prelude's `GOption` and `GEither`, with
  their patterns, and the methods std declares for them (`IsDefined`, `IsEmpty`, `Get`,
  `GetOrElse`, `OrElse`, `OnSome`, `OnNone`, `ForEach`, `Map`, `FlatMap`, `Filter`,
  `Exists`, `ForAll`; `IsLeft`, `IsRight`, `GetLeft`, `GetRight`, `Swap`, `OnRight`,
  `OnLeft`, `Fold`, `Map`, `FlatMap`), each modelled in the prelude after the std code it
  cites: the receiver, then the arguments, as Go evaluates a call, then the method, which
  calls a function argument only where std does; where std panics (`Get` on `None`,
  `GetLeft` on a `Right`, `GetRight` on a `Left`) the model panics with the same class,
  `other`. Each has a case in `internal/formal/gala2lean/testdata` whose output the gala
  CLI printed; another method of the two (`Hash`, ...) is reported (`option-method`);
- methods with a value receiver `(c T)`, a plain function `T.m` taking the receiver
  first, and with a pointer receiver, `(c *T)` or `(c Ptr[T])` (the same Go receiver;
  `Ptr[T]` only where the package cannot declare a `Ptr` of its own, which a type
  declaration Core JSON does not name might be), by state passing: `T.m` takes the value
  and returns its result with the updated value, which the caller writes back to the
  `var` it called the method on, after the arguments are evaluated and the method
  returns (a method that panics writes nothing back; no output is lost, since a panic
  ends the run); the `Copy` (with named arguments) and `Equal` GALA generates for a
  struct, and the `isC()` it generates for each case `C` of a non-generic sealed type
  (a `match` on the case), unless the type declares that method itself;
- `inout` receivers `(inout c T)`, as pointer receivers (they lower to one), whose
  body may also read and replace the receiver whole; and `inout` parameters of
  top-level functions, by the same state passing: a function with `inout` parameters
  returns their final values beside its result, and a call evaluates the other
  arguments in the order written, then reads each lent place (`&x`, `&x.f`, or an
  `inout` parameter of the caller), so the callee sees what the arguments wrote
  (`f(&x, g(&x))`), and after the call writes each final value back;
- generic functions, structs and sealed types, as Lean definitions and types with their
  type parameters as parameters, whose type arguments Lean infers, or takes as written
  where a call gives them (`id[int](x)`, `None[string]()`, `EmptyArray[int]()`: Core
  JSON's `bracket`, read as types when the callee is a generic function or constructor
  or a modelled std constructor, else reported as `index`). A type parameter's
  values print as their type prints (`GShow`), and under `comparable` compare with the
  `BEq` derived for their type, which compares as GALA's generated `Equal` does: field
  by field, and case then fields for a sealed value. `Option`, `Either`, `Tuple`,
  `Tuple3` and `Tuple4` in types are the prelude's `GOption`, `GEither` and `T2` to
  `T4`;
- std's `When`, `Unless`, `Tuple`, `Tuple3` and `Tuple4`, `collection_immutable`'s
  `ArrayTabulate` and `ArrayFill`, and Go's `int(x)` and `int64(x)` of a value that is
  already an `int` or `int64` (the same value: both are 64 bits, as galaspec takes Go's
  `int` to be; any other conversion is reported, `conversion`), each only where the name
  resolves to it: the program declares no such name, the file the name is in
  dot-imports no package but std and `collection_immutable` (the mutable collections
  have their own `ArrayTabulate`), and, for a name of `collection_immutable`
  (`ArrayOf`, `ArrayTabulate`, `Array`, ...), that file dot-imports it. A dot import
  counts only in its own file, as in the Go the transpiler writes; a library name or
  collections type a file's imports rule out is reported;
- `Array` and `List` from the dot-imported `collection_immutable`, as the prelude's
  `GArray` and `GList`, with the functions the prelude models (`ArrayOf`, `ListOf`,
  `EmptyArray`, `EmptyList`, `Size`, `Get`, `Map`, `Filter`, `FoldLeft`, `FoldRight`,
  `Reduce`, `Partition`, `MkString`, `FlatMap`, `Collect`, `Zip`, `TakeWhile`,
  `DropWhile`, `Distinct`, `FindLast`, `Grouped`, ...; `Prelude.lean` lists them), each
  after the std code it cites: the functions a call passes run in the order std runs
  them, with the same early exits, and where std panics (`Get` out of range, `Reduce`
  of an empty sequence, `Grouped` of a size below 1) the model panics with the same
  class, `other`. Each function has a case in
  `internal/formal/gala2lean/testdata` whose output the gala CLI printed;
- `SortWith(less)` on an `Array` or a `List`, where `less` is a lambda that can have no
  effect and cannot panic: its body is literals, names (read only), field reads, unary
  `!`, `-`, `+` and `^`, comparisons, `&&`, `||`, wrapping `+`, `-`, `*`, the bit
  operators, `/` and `%` by a non-zero integer literal, `if` expressions and tuples of
  these (no call, index, shift or interpolation; else `sort-less-not-pure`; a comparison
  that would call a user `Equal` is reported, `custom-equal`, as anywhere). std sorts the
  positions with gc's sort under `less`, ties broken by position; the model sorts them by
  the same order and checks it is a strict total order on every pair, so any correct
  sort, gc's included, gives its result (trusted: gc's sort sorts). Where it is not (a
  `less` that is not consistent), the Lean run stops, `unsupported:sort-inconsistent-less`;
- a function's or method's variadic parameter `xs ...T`, as a Lean `List` of its
  arguments: a call passes the trailing arguments, evaluated in the order written with
  the others, as one list (`[]` for none, or when a call with named arguments leaves it
  out; `xs = v` is one value), and a spread `f(xs...)` passes a variadic parameter on
  whole. Its only uses that translate are a spread into a declared variadic function,
  `ArrayOf` or `ListOf`, and `xs.Size()` (Go's `len`); any other use is reported
  (`slice-value`), so no slice is written, compared or printed. Reported too: a spread
  of anything else or beside other arguments, a named spread (`spread-arg`), a variadic
  function or method used as a value (`variadic-func-value`), and a function with both
  `inout` and variadic parameters (`variadic-inout`);
- in the items below, a qualifier such as `fmt` or `strings` means Go's package only
  where the file the call is in imports that package by that name, imports nothing
  else by it, and binds that name nowhere (no val, var, parameter, receiver or pattern
  binder in the file), and the program declares nothing of that name: imports resolve
  per file;
- Go's `fmt.Println` and `fmt.Print` called as statements with `int`, `string` and
  `bool` operands, where `fmt` resolves to Go's package: Go's `%v` of those prints as
  GALA's `Println` and `Print` do, with the same spacing (a trusted model, tested in
  `internal/formal/gala2lean/testdata/go_fmt.gala`). Any other operand
  (`fmt-operand`), or the call used as a value (`fmt-value`), is reported;
- Go's `strings.HasPrefix`, `HasSuffix`, `TrimPrefix`, `TrimSuffix`, `Contains`,
  `ReplaceAll` and `Repeat` (its negative-count, overflow and allocation panics, class `other`),
  and `strconv.Itoa`, where the package name resolves to Go's: trusted models in the
  prelude, after the Go 1.25.5 source, that match characters where Go matches bytes,
  which agree on the valid UTF-8 every translated string is (a string literal that is
  not valid UTF-8 is reported, `invalid-utf8`). Tested in
  `internal/formal/gala2lean/testdata/go_strings*.gala`;
- `strings.NewReplacer(oldnew...).Replace(s)`, built and used at once, with the old/new
  strings written out or spread from a variadic parameter or an `Array`'s or `List`'s
  `ToGoSlice()`: the earliest pair whose old string starts at a position wins, as Go's
  four replacer algorithms do on valid UTF-8; an odd count panics, class `other`. Where an
  empty old string's match is followed by a character beyond ASCII that no other
  old string takes, the Lean run stops,
  `unsupported:replacer-empty-old` (Go would write inside a character), counted as
  unsupported. Tested in `internal/formal/gala2lean/testdata/go_replacer*.gala`;
- the packages of the program's module it imports (`gala2lean -module`): each one's
  declarations under a Lean namespace of its own, translated where the program uses
  them; `pkg.X` means package `pkg`'s `X` unless a local hides `pkg`. Every
  package-level variable of every package it imports, directly or not, is
  initialized, used or not, in Go's order (every import of a compiled program
  initializes its package: an import its source does not use is rejected,
  GALA-E0120, and a blank import `import _ "pkg"` is there for its
  initialization): packages sorted by import path, each
  once the packages it imports are, and within a package as Go orders it. A function
  counts as translated (`-stats`) only when what it uses of other packages
  translates.

It translates a whole program or nothing: one construct outside its subset anywhere in
the program, even in a function `main` never calls, stops it, and is reported. Beyond
what Core JSON leaves out, it does not translate yet:

- a `return` or an assignment to an outer `var` inside an expression
  (`return-inside-expression`, `var-mutated-inside-expression`);
- a lambda whose parameter types neither it nor its context gives
  (`untyped-lambda-param`); the zero value of a function type (`nil`); printing a
  function, or a value whose text would hold a function's address (`print-pointer`); a
  function kept in the program state, as a package-level variable or a captured `var`
  (`func-in-state`); a type Lean cannot infer where Core JSON gives none, such as a
  `None()` printed on its own (`lean-type-inference:<function>`, reported by the run);
- tuples of more than four elements; a sealed type used as a zero value without a
  default case (`sealed-zero-value`); a `var x T` with no value whose default value takes a
  declared field default (`field-default-value`); a package-level variable whose type is not plain to
  see from its initializer (`untyped-global`); local functions and structs;
- a call of a pointer method on a place another path can reach while the method runs
  (a package-level `var`, a `var` a lambda captures), or a pointer method that uses its
  receiver other than through a field or a method call (`ptr-escape`); a pointer method
  on a value that is not a `var` (`pointer-method-on-value`); likewise for `inout`:
  lending such a place, lending overlapping places in one call, or an `inout`
  parameter or receiver a lambda refers to (`ptr-escape`), an `inout` argument that
  is not `&` of a `var` (`inout-arg`); `inout` parameters of methods
  (`inout-method-param`) and lambdas (`inout-lambda-param`) and in function types
  (`param-modifier`), a function with `inout` parameters as a value
  (`inout-func-value`), and `&x` anywhere but an `inout` argument (`address-of`);
  printing or comparing a value of a type with its own `String`, `Error`, `Format`, `GoString` or `Equal`, seen
  or not (a method with a generic receiver), or holding one
  (`custom-string`, `custom-equal`); in a program with a method whose receiver type is
  not plain to see, printing or comparing anything but `int`, `string` and `bool`
  (`method`);
- a type argument that is or holds a function (`func-type-arg`), which Go prints as an
  address; printing or comparing a value of a type parameter in a program where some
  type has its own `String` or `Equal`, holds a function, or has a method gala2lean does
  not see (`custom-string`, `custom-equal`, `print-pointer`, `method`), since the type
  argument might be that type; the zero value of a type parameter (`type-param-zero`);
  a value of a type parameter kept in the program state (`generic-in-state`); a
  constraint other than `any` and `comparable` (`type-constraint`); a generic function
  used as a value (`generic-func-value`, `index` for `id[int]` without a call); a
  bracket before a call that is an index (`fs[i](x)`) or whose items are not types
  (`index`); a type nested in itself through a generic type,
  `Next Option[Node]` (`nested-recursive-type`); printing a value whose raw text (a
  lower-case field `fmt` prints as a Go struct) reaches a generic type, a type
  parameter, `Option` or a tuple (`print-raw-generic`); methods of generic types;
- `HashMap` and `HashSet` (`hash-order`), whose printing, iteration and folding follow
  their hash trie's order, which the prelude does not model; a function of `Array` or
  `List` the prelude does not model (`collection-method`); comparing values that hold
  a function (`func-in-equal`); an import, in any file it translates, reached or
  not, of a package it is not given (`import`; `blank-import` for `import _ "pkg"`),
  whose initializers Go runs and it cannot, except an import of one of the packages
  galaspec lists (`Json.noOutputInitImports`, exact paths, the same list and the same
  assumption: they print nothing while they initialize), which is reported only where
  the program uses a name of it outside what gala2lean models; a type of a package
  outside the module (`qualified-type`), a dot import of a package of the module (`dot-import-module`),
  an `init` function (`init-func`).

The section below gives each example's gala2lean verdict next to galaspec's.

## What is not covered

Everything outside S1: the rest of S2 (`Option`/`Either`/`Try`, format strings `f"..."`), generics, methods (and so `Copy`/`Equal`
calls), collections, loops, Go interop, and the rest. The section below, generated from a differential run, gives
every example's verdict.

<!-- difftest:begin -->
## Differential testing

Generated by `internal/formal/difftest` from one run; do not edit by hand.
Each program runs through galaspec and through the transpiler and Go; the two
runs are compared on stdout and outcome. These are test results, not proofs: they
say the programs below behave as the spec says, not that the transpiler is correct.

Each program gala2lean translates is also run as Lean, a third account of what
it means, and compared with the Go run (the gala2lean columns). A program it
translates and that agrees says that the translation and Go print the same
thing for it, nothing more.

### Verdicts

| Verdict | Examples | Generated programs | gala2lean: examples | gala2lean: generated programs |
|---|---|---|---|---|
| AGREE | 30 | 1 | 80 | 3 |
| DISAGREE | 0 | 0 | 0 | 0 |
| UNSUPPORTED | 524 | 34 | 474 | 32 |
| INCONCLUSIVE | 0 | 0 | 0 | 0 |

Examples that run wholly inside the subset and agree with the spec: **30** (ratchet baseline 30).
Examples gala2lean translates whose Lean run agrees with Go: **80** (ratchet baseline 80).

### Constructs

A construct is **modelled** when galaspec ran a program using it to the end, and
**tested against the spec** when at least 3 programs using it agree and none
disagrees or is inconclusive. **Proved** lists the kernel-checked theorems about the
spec that cover it. A construct no program reached is "not seen": the run says
nothing about it.
**gala2lean** says how the programs using it that gala2lean translated fared
when run as Lean and compared with Go.

| Construct (Core JSON kind) | Modelled | Tested against the spec | Proved | gala2lean |
|---|---|---|---|---|
| `file` | yes | yes: 31 agree | no | translated: 83 agree |
| `import` | yes | no: 1 agree | no | translated: 32 agree |
| `val` | yes | yes: 12 agree | no | translated: 56 agree |
| `var` | yes | yes: 4 agree | no | translated: 7 agree |
| `func` | yes | yes: 31 agree | no | translated: 83 agree |
| `receiver` | not seen | no | no | translated: 8 agree |
| `type-param` | not seen | no | no | translated: 17 agree |
| `param` | yes | yes: 27 agree | no | translated: 68 agree |
| `struct` | yes | yes: 4 agree | no | translated: 21 agree |
| `field` | yes | yes: 8 agree | no | translated: 41 agree |
| `sealed` | yes | yes: 8 agree | no | translated: 27 agree |
| `variant` | yes | yes: 8 agree | no | translated: 27 agree |
| `type-name` | yes | yes: 28 agree | no | translated: 75 agree |
| `block` | yes | yes: 31 agree | no | translated: 83 agree |
| `if` | yes | yes: 7 agree | no | translated: 12 agree |
| `return` | yes | yes: 5 agree | no | translated: 20 agree |
| `assign` | yes | yes: 4 agree | no | translated: 7 agree |
| `incdec` | not seen | no | no | not translated |
| `int` | yes | yes: 28 agree | no | translated: 68 agree |
| `bool` | yes | yes: 9 agree | no | translated: 18 agree |
| `string` | yes | yes: 22 agree | no | translated: 65 agree |
| `name` | yes | yes: 31 agree | no | translated: 83 agree |
| `unary` | yes | yes: 6 agree | no | translated: 13 agree |
| `address-of` | not seen | no | no | not translated |
| `binary` | yes | yes: 23 agree | no | translated: 52 agree |
| `call` | yes | yes: 31 agree | no | translated: 83 agree |
| `select` | yes | yes: 4 agree | no | translated: 44 agree |
| `paren` | yes | no: 2 agree | no | translated: 6 agree |
| `tuple` | not seen | no | no | translated: 5 agree |
| `if-expr` | yes | yes: 10 agree | no | translated: 14 agree |
| `match` | yes | yes: 15 agree | no | translated: 40 agree |
| `case` | yes | yes: 15 agree | no | translated: 40 agree |
| `pat-wild` | yes | yes: 9 agree | no | translated: 23 agree |
| `pat-name` | yes | yes: 9 agree | no | translated: 30 agree |
| `pat-lit` | yes | yes: 9 agree | no | translated: 16 agree |
| `pat-tuple` | not seen | no | no | translated: 1 agree |
| `pat-extract` | yes | yes: 4 agree | no | translated: 26 agree |
| `named-arg` | yes | yes: 5 agree | no | translated: 17 agree |
| `spread` | not seen | no | no | translated: 1 agree |
| `lambda` | yes | yes: 5 agree | no | translated: 23 agree |
| `type-func` | yes | yes: 3 agree | no | translated: 8 agree |
| `interp` | yes | yes: 14 agree | no | translated: 39 agree |
| `interp-text` | yes | yes: 14 agree | no | translated: 39 agree |

### Outside the subset

The constructs galaspec stopped at, by how many programs it stopped at each (41 kinds, the top 20 shown):

| Construct | Programs |
|---|---|
| `import` | 313 |
| `method-call` | 57 |
| `generic-type` | 44 |
| `index` | 37 |
| `generic-decl` | 21 |
| `unresolved-name` | 11 |
| `address-of` | 10 |
| `composite-literal` | 8 |
| `float-literal` | 7 |
| `method` | 7 |
| `type-any` | 4 |
| `for` | 3 |
| `stuck` | 3 |
| `by-name-arg` | 2 |
| `char-literal` | 2 |
| `format-string` | 2 |
| `type-Value` | 2 |
| `typed-pattern` | 2 |
| `blank-import` | 1 |
| `defined-type` | 1 |

### Outside what gala2lean translates

The first construct gala2lean did not translate in each program, by how many programs (95 kinds, the top 20 shown):

| Construct | Programs |
|---|---|
| `import` | 112 |
| `generic-type` | 39 |
| `index` | 34 |
| `qualified-type` | 24 |
| `method-call` | 17 |
| `type-float64` | 16 |
| `pointer-type` | 14 |
| `untyped-global` | 13 |
| `fmt-operand` | 11 |
| `for` | 10 |
| `type-error` | 10 |
| `bind` | 8 |
| `slice-type` | 8 |
| `collection-method` | 7 |
| `composite-literal` | 7 |
| `partial-function` | 7 |
| `return-inside-expression` | 7 |
| `extractor` | 6 |
| `format-string` | 6 |
| `go-results` | 6 |

### Known disagreements

None.
### GoCore: the Go the transformer emitted

GoCore (`formal/Gala/GoCore/`), the Lean model of the Go the transpiler emits, runs
each compiled program's actual Go output, read back by the Go AST exporter, and is
compared with `go run` of the same Go: stdout, and how it ends, a panic by the text Go
prints. These measure GoCore's fidelity to Go, tested, not proved. RESOURCE is a run
Go aborted for lack of stack or memory, or that ran past its time limit: reported,
never compared. A GoCore DISAGREE is a GoCore or exporter bug and fails the run.

| GoCore against go run | Examples | Generated programs |
|---|---|---|
| AGREE | 369 | 34 |
| DISAGREE | 0 | 0 |
| UNSUPPORTED | 81 | 1 |
| INCONCLUSIVE | 0 | 0 |
| RESOURCE | 0 | 0 |

Programs GoCore agrees with go run on: **403** (ratchet baseline 393).
Examples where GoCore agrees with go run and galaspec agrees with go run: **30** (ratchet baseline 30).

They are: `examples/complex.gala`, `examples/composite_lit_if_cond.gala`, `examples/composite_lit_if_expr_cond.gala`, `examples/constant_expressions.gala`, `examples/default_params.gala`, `examples/default_params_expr.gala`, `examples/formal_match_witness.gala`, `examples/hex_literals.gala`, `examples/if_expr_trailing_match.gala`, `examples/if_expression_block.gala`, `examples/interpolation_percent_text.gala`, `examples/lambda_explicit_ret_block.gala`, `examples/lambda_explicit_return_type.gala`, `examples/match_nested_subject_unread.gala`, `examples/match_stmt_guard_dispatch.gala`, `examples/match_stmt_mixed_void.gala`, `examples/match_stmt_true_dangle.gala`, `examples/match_void_dispatch.gala`, `examples/named_args.gala`, `examples/sealed_case_field_defaults.gala`, `examples/sealed_func_field_string.gala`, `examples/sealed_widen_call_arg.gala`, `examples/semicolon_statement_separator.gala`, `examples/shadowed_function.gala`, `examples/tco_deep_sum.gala`, `examples/tco_factorial.gala`, `examples/tco_match_self_call.gala`, `examples/trailing_comma_params.gala`, `examples/typed_val_lambda_inference.gala`, `examples/void_expression_function.gala`.

The construct GoCore stopped at in each program it did not run to the end, by how many programs (63 kinds, the top 20 shown):

| Construct | Programs |
|---|---|
| `map-range-order` | 3 |
| `recover-runtime-error` | 3 |
| `fmt.Formatter` | 2 |
| `io.Reader` | 2 |
| `net/url.URL` | 2 |
| `net/url.Values` | 2 |
| `os.TempDir` | 2 |
| `regexp.MustCompile` | 2 |
| `slice-of-string` | 2 |
| `std.Copy-reflective` | 2 |
| `strings.ReplaceAll` | 2 |
| `strings.ToUpper` | 2 |
| `sync.OnceValues` | 2 |
| `time.After` | 2 |
| `time.Duration` | 2 |
| `type-complex64` | 2 |
| `untyped-shift` | 2 |
| `bytes.Buffer` | 1 |
| `bytes.NewBufferString` | 1 |
| `context.Background` | 1 |
<!-- difftest:end -->

<!-- ownership:begin -->
## Ownership: why pointers are not unique

Generated by `bazel run //internal/formal/ownershipcov/update`; do not edit by hand.
It is the output of phase 1 of [the ownership analysis](../docs/OWNERSHIP.MD#what-the-ide-and-gala-doc-show) (inferred
uniqueness, `internal/transpiler/ownership`) over the repository's GALA code. A pointer
binding (a `Ptr`/`*T` receiver or parameter, or a local `val` bound to a pointer) is
**unique** when it is of fresh origin, only ever lent downward, never reaches Go, and points
at an owned-shaped value. Phase 1 is what the compiler's checks rely on.

The rows marked *phase 3* are analysis only, not enforced: there the analysis treats a
closure passed to a non-escaping parameter (one the callee only calls during the call) as
borrowing the pointers it uses, where phase 1 counts a capture. These are analysis
results, not proofs.

| | Libraries | Examples | 
|---|---|---|
| Functions and methods | 1758 | 1787 | 
| …with a pointer binding | 584 | 203 | 
| …whose pointer bindings are all unique | 0 (0.0%) | 39 (19.2%) | 
| Pointer bindings | 834 | 271 | 
| …receivers unique | 0 of 467 | 10 of 69 | 
| …params unique | 0 of 90 | 27 of 89 | 
| …locals unique | 0 of 277 | 8 of 113 | 
| *Phase 3* (analysis only, not enforced): functions whose pointer bindings are all unique | 0 of 584 (0.0%) | 39 of 203 (19.2%) | 
| *Phase 3*: pointer bindings unique | 0 of 834 | 45 of 271 | 
| *Phase 3*: …of which a closure passed to a non-escaping parameter uses | 0 | 0 | 
| Packages that did not analyze | 0 | 2 | 

### Reasons

Each binding that is not unique is counted once under every reason it has. The first
location is where the analysis first met the reason.

| Reason | Meaning | Libraries | Examples | First location |
|---|---|---|---|---|
| `stored` | stored in a field, constructor, literal, tuple or Option | 18 | 5 | `collection_mutable/array.gala:431` |
| `collection` | aliased through a collection | 24 | 7 | `collection_mutable/array.gala:387` |
| `aliased` | bound to another name | 13 | 1 | `collection_immutable/array.gala:422` |
| `returned` | returned while not fresh | 75 | 5 | `collection_immutable/array.gala:499` |
| `captured` | captured by a closure, method value, by-name argument or bind | 116 | 18 | `collection_immutable/array.gala:638` |
| `passed-to-go` | it, or a reference inside its pointee, flows into Go | 318 | 45 | `collection_immutable/array.gala:184` |
| `compared` | compared or matched | 1 | 13 | `std/ptr.gala:14` |
| `passed-twice` | two arguments of one call reach it | 0 | 1 | `examples/inout_interfaces.gala:37` |
| `escaping-callee` | lent to a parameter or receiver that escapes | 295 | 77 | `collection_immutable/array.gala:98` |
| `unknown-callee` | used in a call without a summary | 22 | 15 | `collection_mutable/array.gala:106` |
| `rebound` | its name is bound more than once | 20 | 0 | `collection_immutable/treemap.gala:329` |
| `other` | another use (reassigned, indexed, address taken, an operand) | 26 | 2 | `collection_immutable/array.gala:332` |
| `origin` | not of fresh origin | 282 | 67 | `collection_immutable/array.gala:96` |
| `from-go` | received from Go | 497 | 78 | `collection_immutable/array.gala:183` |
| `shape` | the pointee is not owned-shaped | 834 | 153 | `collection_immutable/array.gala:96` |
| `nullable` | a `*T` that may be nil | 11 | 87 | `collection_immutable/array.gala:422` |

### Where pointers reach Go

The Go functions, methods and conversions that `passed-to-go` bindings reach, by how many
bindings reach each (the 15 most frequent).

| Go side | Bindings |
|---|---|
| `passed-to-go:a reference inside it` | 159 |
| `passed-to-go:a reference inside it, passed to the function value f` | 48 |
| `passed-to-go:a reference inside it, passed to go_interop.SliceAppend` | 19 |
| `passed-to-go:a reference inside it, passed to the function value p` | 19 |
| `passed-to-go:a reference inside it, passed to std.Some` | 13 |
| `passed-to-go:a reference inside it, passed to collection_immutable.treeMapNode` | 12 |
| `passed-to-go:a reference inside it, passed to collection_immutable.treeNode` | 11 |
| `passed-to-go:a reference inside it, passed to List.Append` | 8 |
| `passed-to-go:bytes.Buffer.WriteString receiver, on a field` | 8 |
| `passed-to-go:a reference inside it, passed to mutableTreeMapCompare` | 7 |
| `passed-to-go:a reference inside it, passed to treeMapCompare` | 7 |
| `passed-to-go:bytes.Buffer.WriteByte receiver, on a field` | 7 |
| `passed-to-go:a reference inside it, passed to compare` | 6 |
| `passed-to-go:a reference inside it, passed to std.Equal` | 6 |
| `passed-to-go:a reference inside it, passed to std.KeyIndex` | 6 |
<!-- ownership:end -->
