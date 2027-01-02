# Regression corpus

Small GALA programs, each with the result it must have. Each one pins behavior that broke
once, or that a review found a change would break. `bazel test //regression:regression_test`
builds and runs them all with the `gala` binary of this tree.

Use it for a program of several packages, one with hand-written `.go` files, one that must
be rejected, or one that is still wrong because of an open bug. A program that demonstrates
a feature belongs in [`examples/`](../examples).

## Adding a program

Add a directory `testdata/<name>/`, in lower_snake_case. No BUILD file changes are needed.

The directory is the root of a module `example.com/app`:

```
testdata/own_copy_two_packages_one_name/
  main.gala          package main
  a/lib/lib.gala     package lib, imported as example.com/app/a/lib
  a/lib/copy.go      hand-written Go of the same package
  b/lib/lib.gala
  expected.out       what the program must print
  program.json       optional, see below
```

The runner writes `gala.mod`. A program can import GALA's standard library and Go's, and
nothing else.

The result is exactly one of:

- `expected.out`: the program must compile, run, and print exactly this;
- `"error"` in `program.json`: the compiler must reject the program;
- `"builds": true` in `program.json`: the program must compile, and is not run.

`program.json` has these fields, all optional:

| Field | Meaning |
|-------|---------|
| `issues` | Numbers of the issues the program covers |
| `error` | The diagnostic code the program must be rejected with (`"GALA-E0112"`), or a part of the message when it has no code |
| `at` | Where the error must be reported: `"main.gala:9"` |
| `builds` | `true` for a program that must compile and is not run |
| `exit`, `stderr` | With `expected.out`: the exit status the program must end with, and a part of what it must print to stderr |
| `via` | `"build"`: compile the program with the `gala build` command (see [How it runs](#how-it-runs)) |
| `open` | The program is still wrong: see below |

### Open bugs

A program that is wrong because of an open bug says so, and keeps its **correct** result:

```json
{
  "issues": [2045],
  "open": {
    "issue": 2045,
    "symptom": "w 1 other"
  }
}
```

`symptom` is what shows the bug: whole lines of the wrong output, or a part of the error, of
4 characters or more. The test fails when the program is wrong in another way, and when it comes out right: the
change that fixes the bug also removes `open`. Never write a wrong result into
`expected.out`.

## Running it

```bash
bazel test //regression:regression_test                 # every program, this tree's gala
bazel build //cmd/gala
bazel run //regression/cmd/regress -- --gala <gala>     # every program, any gala binary
bazel run //regression/cmd/regress -- --gala <gala> try_error_only_call_in_parens
```

Running a new program with the `gala` of an older release shows whether the program catches
its bug.

With `--release <gala>`, the command compares two binaries instead. It reports each program
that compiled with the release and now does not compile, prints something else, or exits
differently.

## How it runs

The runner gives the binary an empty `GALA_HOME`, so each binary uses the standard library
it carries. A few `gala` processes transpile one program after another through the
persistent-worker protocol that Bazel builds use; one `go build` then compiles all the
generated Go. Starting `gala build` for every program would take seconds for each.

`gala build` has steps of its own, which that path skips. A program with `"via": "build"`
runs the real command. They cost seconds each, so they are few, one for each such step:

| Program | What only `gala build` does |
|---------|-----------------------------|
| `build_module_not_required` | rejects an import of a module `gala.mod` does not require |
| `build_several_mains` | rejects a project with several main packages and none at its root |
| `build_main_in_cmd` | finds the one main package below the root, and compiles the project's own packages under the build workspace's module |
| `build_embed` | copies the files that `embed` names |
| `build_library` | compiles a project that has no main package |

## What it does not cover

- **`gala test`**: `_test.gala` files are copied and not compiled.
- **The language server** (`gala lsp`): its tests are in `internal/lsp`.
- **gazelle and the Bazel rules**, which generate BUILD files and compile GALA packages
  separately.
- **Programs of several modules**: GALA dependencies, third-party Go modules, `replace`, and
  a `go.mod` beside `gala.mod`. `tools/ci/cli_path` has projects for these.
- **Other commands**, such as `gala export` and `gala transpile`, and build caching: every
  program is built once, from nothing.
- **Other platforms**: CI runs the corpus on Linux.
