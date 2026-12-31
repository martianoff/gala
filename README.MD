# GALA

**Go, the functional way.**

Inspired by Scala: sum types, exhaustive pattern matching, and `Option`/`Try` — as a language that compiles to Go, not a library.

[![Build](https://github.com/martianoff/gala/actions/workflows/test.yml/badge.svg)](https://github.com/martianoff/gala/actions/workflows/test.yml)
[![Release](https://github.com/martianoff/gala/actions/workflows/release.yml/badge.svg)](https://github.com/martianoff/gala/releases)
[![GitHub release (latest SemVer)](https://img.shields.io/github/v/release/martianoff/gala?sort=semver)](https://github.com/martianoff/gala/releases/latest)
[![VS Code Marketplace](https://img.shields.io/visual-studio-marketplace/v/GALA.gala?label=VS%20Code%20Marketplace)](https://marketplace.visualstudio.com/items?itemName=GALA.gala)
[![Open VSX](https://img.shields.io/open-vsx/v/GALA/gala?label=Open%20VSX)](https://open-vsx.org/extension/GALA/gala)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)
[![Go](https://img.shields.io/badge/Go-1.25+-00ADD8?logo=go&logoColor=white)](https://go.dev)
[![Bazel](https://img.shields.io/badge/Built%20with-Bazel-43A047)](https://bazel.build)
[![PRs Welcome](https://img.shields.io/badge/PRs-welcome-brightgreen.svg)](CONTRIBUTING.MD)

<img alt="GALA Logo" height="384" src="gala_escape.png" width="700"/>

```gala
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
}

func area(s Shape) string = s match {
    case Circle(r)       => f"circle area: ${3.14159 * r * r}%.2f"
    case Rectangle(w, h) => f"rect area: ${w * h}%.2f"
}
```

**[Try it in your browser](https://gala-playground.fly.dev)** — no install.

**For Go developers:** keep your Go modules, Go libraries and native binaries; write the code that benefits from sum types, exhaustive `match`, `Option`/`Try` and immutable collections in `.gala` files beside your `.go` files.

### Five-minute start

1. **Install** (GALA compiles through Go, so it needs [Go 1.25+](https://go.dev/dl/) on `PATH`):

   ```bash
   curl -fsSL https://raw.githubusercontent.com/martianoff/gala/master/tools/install/install.sh | sh
   ```

   On Windows: `irm https://raw.githubusercontent.com/martianoff/gala/master/tools/install/install.ps1 | iex`. Homebrew, Scoop, Nix and manual downloads: [all install options](#1-install).
2. **Create a project:** `gala new hello && cd hello`
3. **Run it:** `gala run main.gala` prints `Hello, GALA!`; `gala build` makes a native binary.

Already have a Go module? `gala mod init` in it, then [add `.gala` files beside your `.go` files](docs/ADD_GALA_TO_GO_REPO.MD). Porting Go code: [From Go to GALA](docs/PORTING_FROM_GO.MD) maps each Go construct to its GALA form, and [examples/cobra_cli](examples/cobra_cli/main.gala) is a cobra CLI written in GALA. Editors: the [VS Code extension](https://marketplace.visualstudio.com/items?itemName=GALA.gala), the GoLand/IntelliJ plugin, and `gala lsp` for Neovim and others ([IDE Support](#ide-support)).

### Limits, by design

- **Go 1.25+ must be on `PATH`.** GALA emits Go and builds it with your Go toolchain, which also supplies the types of the Go packages you import ([Go interop gotchas](docs/GO_INTEROP.MD#gotchas-and-limitations)).
- **No Go slice syntax.** No `s[a:b]`, slice or map literals, or bare `append`/`len`/`make`. Go slices and maps are interop types; GALA code uses `Array`, `List` and `HashMap`, and `go_interop` at the Go boundary ([slices and maps](docs/PORTING_FROM_GO.MD#slices-and-maps-go_interop-at-the-boundary), [forbidden builtins](docs/GALA.MD#11-go-built-in-functions-are-forbidden)).
- **No `go`, `chan`, `select` or `defer` statements.** Concurrency is `Future`, cleanup is `use` ([goroutines and channels](docs/PORTING_FROM_GO.MD#goroutines-channels-and-select), [`defer`](docs/PORTING_FROM_GO.MD#defer-use-and-the-resource-package)).
- **Generics follow Go's.** Each type parameter names its own constraint (`[K any, V any]`), type-set constraints such as `~int | ~float64` come from Go (`cmp.Ordered`) or a `.go` file, and an interface method takes no type parameters of its own ([Generics](docs/GALA.MD#8-generics), [Go forms without GALA syntax](docs/GALA.MD#go-declaration-and-statement-forms), [Interfaces](docs/GALA.MD#5-interfaces)).
- **`.gala` files build with `gala` or Bazel**, not a plain `go build`. A Go module that must build without GALA uses a library written out with `gala export` ([Using GALA from a plain Go module](docs/GO_INTEROP.MD#part-5-using-gala-from-a-plain-go-module)).

---

## What is GALA?

GALA is a statically typed, functional-first language that transpiles to Go. You get sealed types, exhaustive pattern matching, immutable collections, and a real monad stack (`Option`, `Either`, `Try`, `Future`, `IO`) — and you keep the entire Go ecosystem, including third-party modules, working out of the box.

It's aimed at Go developers who have used Scala, Kotlin, F#, or OCaml and miss the type system.

*(GALA stands for Go Alternative LAnguage.)*

---

## Why GALA? — Safe, Ergonomic, Compatible

**Safe — Go's runtime bugs, caught by the compiler.**
- **Sealed types with exhaustive matching.** The compiler rejects incomplete matches at build time — including nested patterns, alternatives, and generic extractors, while a guarded or partial case does not count as covering its variant. An incomplete `match` is a build error, not a production panic.
- **No `nil`.** `Option` / `Either` / `Try` replace nil checks and naked error returns, and `&x` is a `Ptr[T]` that is never nil: a Go pointer that may be nil is converted once (`RequirePtr` / `OptionPtrOf`) before it can fill one.
- **Compile-time data-race safety.** A value crossing a goroutine boundary must be *deeply immutable*, and the compiler checks it — including what a closure captures. Because GALA is already immutable by default the check is silent in ordinary code; it fires on `collection_mutable` values, `var` fields, raw Go slices/maps/pointers, and opaque Go handles.
- **Immutable by default.** `val` bindings, immutable struct fields, no address for a `val`; always concrete types, never a silent `any`.
- **Zero-reflection JSON.** `Codec[T]` is backed by a compiler-generated `StructMeta[T]` intrinsic — no `reflect`, no struct tags, and it doubles as a pattern-match extractor.

**Ergonomic — the functional code you want to write, minus the ceremony.**
- **`bind` / `also` do-notation.** Flat monadic binding over any monad — sequential `bind`, plus `also` for independent steps that accumulate errors (`Validated`) or run concurrently (`Future`). No nested `FlatMap` staircases.
- **Functional standard library.** `Option`, `Either`, `Try`, `Future`, `IO` with `Map` / `FlatMap` / `Recover`, plus immutable `List`, `Array`, `HashMap`, `HashSet`, `TreeSet`, `TreeMap`.
- **Less syntax.** String interpolation (`s"…"` / `f"…"`), named arguments and default parameters, type inference everywhere, expression functions, and regex extractors that destructure capture groups directly inside `match`.
- **Diagnostics that point at the fix.** Framed, Rust/Elm-style compile errors carrying a stable `GALA-Exxxx` code, the offending span, and a hint — and runtime panics that report *GALA* source positions (`foo.gala:12`), not generated Go. `gala build --json` and `gala explain` hand the same diagnostics to tools and coding agents.

**Compatible — every Go library, no bindings, native binaries.**
- **Full Go third-party module interop.** Any Go package works — not just stdlib. Return types are inferred **directly from the Go SDK** (no declaration files), and `(T, error)` returns are wrapped into `Try[T]` automatically.
- **Go can call GALA, too.** `gala export` writes a GALA library as a plain Go module over [`go.gala.fyi/stdlib`](docs/GO_INTEROP.MD#part-5-using-gala-from-a-plain-go-module); Go programs `go get` it and build it with `go build`, no GALA toolchain needed.
- **Shipped IDE tooling.** GoLand/IntelliJ plugin, a [VS Code extension](https://marketplace.visualstudio.com/items?itemName=GALA.gala), an LSP server (`gala lsp`) for Neovim and other editors, and a Claude Code plugin — diagnostics, hover with docs, go-to-definition, inlay hints, completion, across GALA *and* Go stdlib/third-party types. Batched transpilation and analysis caching keep multi-file rebuilds fast.

### Recent highlights

- **Cold builds in less than half the memory, and a much smaller Go cache** (0.101) — GALA's generics now generate far less Go machine code, and `gala build` and `gala test` share one Go build cache. The largest Go `compile` process of a cold build needs 55–59% less memory (gala-tui's test build: 16.5 GB → 7.4 GB), a cold `gala build` of galop takes 135 s instead of 316 s, and a `gala build` right after `gala test` takes 12 s instead of 256 s with no cache growth. Test plus build leaves 4.4 GB of Go cache instead of 14.2 GB ([0.101.0 notes](https://github.com/martianoff/gala/releases/tag/0.101.0)).
- **Faster builds in a fifth of the memory** (0.95–0.100) — GALA now parses with [galop](https://github.com/martianoff/galop), a parser generator written in GALA, and the whole compiler reads galop's tree directly. Against 0.93.2, the last release before galop, `gala build` is 40% faster (10.0 s → 6.03 s) and the GALA compiler itself peaks at 178 MB instead of 859 MB; `gala test` runs in 9.14 s instead of 15.4 s at 180 MB instead of 880 MB; and an editor keystroke is re-checked in 24 ms instead of 82 ms. Measured on [gala-tui](https://github.com/martianoff/gala-tui), medians ([0.100.0 notes](https://github.com/martianoff/gala/releases/tag/0.100.0)). Generated Go and error messages are unchanged.
- **Composite map keys** (0.94–0.95) — `Tuple`, `Option`, `Either`, `List` and `HashSet` work as `HashMap` keys and `HashSet` elements, compared by value. A key made of several values no longer needs a wrapper type or a string encoding.
- **Errors in your code, not in the generated Go** (0.93–0.95) — a wrong argument count, `==` on a value Go can't compare, a field and method with one name, and Go struct tags are now reported by GALA at the line that causes them ([GALA-E0082](docs/errors/GALA-E0082.md), [GALA-E0084](docs/errors/GALA-E0084.md), [GALA-E0081](docs/errors/GALA-E0081.md), [GALA-E0085](docs/errors/GALA-E0085.md)).
- **[Non-null pointers](docs/GALA.MD#non-null-pointers-ptrt-and-optionptrt)** (0.92) — `&x` is a `Ptr[T]` that can never be nil; `OptionPtr[T]` is the form that may be empty, matched as `Some(p)` / `None()`.
- **[Go can call GALA](#using-gala-from-go)** (0.86–0.90) — `gala export` turns a GALA project into a plain Go module that Go programs `go get` and build with `go build`.
- **[Interface literals](docs/GALA.MD#interface-literals)** (0.89) — `UserRepo(Find = (id) => None(), Count = () => 0)` builds an interface value inline, so test doubles need no fake struct.

Also: opt-in `inout` parameters and receivers (0.101), richer pattern matching with `case 1 | 2` and named sub-patterns (0.88, 0.91), explicit default values instead of implicit zero values (0.88), [opaque types](docs/GALA.MD#opaque-types) (0.85), and faster loading of imported Go packages (0.95). Every change is in the [release notes](https://github.com/martianoff/gala/releases).

---

## Install and First Program

### 1. Install

Linux and macOS:

```bash
curl -fsSL https://raw.githubusercontent.com/martianoff/gala/master/tools/install/install.sh | sh
```

Windows (PowerShell):

```powershell
irm https://raw.githubusercontent.com/martianoff/gala/master/tools/install/install.ps1 | iex
```

Or with [Homebrew](https://brew.sh): `brew install martianoff/gala/gala` (installs Go too), or [Scoop](https://scoop.sh): `scoop bucket add gala https://github.com/martianoff/gala` then `scoop install gala/gala`.

The installers download the latest release for your OS and CPU, check its SHA-256 against the release's `checksums-sha256.txt`, and install `gala` into `~/.local/bin` (Windows: `%LOCALAPPDATA%\Programs\gala\bin`, added to your user `PATH`). To pick a release or directory, end the Linux/macOS command with `| sh -s -- --version 0.101.0 --dir ~/bin`, or on Windows set `$env:GALA_VERSION` / `$env:GALA_INSTALL_DIR` first; all options are listed at the top of [install.sh](tools/install/install.sh) and [install.ps1](tools/install/install.ps1).

GALA transpiles to Go, so it needs [Go 1.25+](https://go.dev/dl/) on your `PATH` to compile programs. The installers check for it and tell you if it is missing; they do not install it.

Manual install: download the binary for your platform from [Releases](https://github.com/martianoff/gala/releases), rename it to `gala` (or `gala.exe` on Windows), and put it on your `PATH`.

Or build from source (needs [Bazelisk](https://github.com/bazelbuild/bazelisk)):

```bash
git clone https://github.com/martianoff/gala.git && cd gala
bazel build //cmd/gala:gala
```

#### Updating GALA

Install the new release the same way you installed GALA:

| Installed with | Update with |
|----------------|-------------|
| `install.sh` (Linux, macOS) | Run the same `curl … install.sh \| sh` command again |
| `install.ps1` (Windows) | Run the same `irm … install.ps1 \| iex` command again |
| Homebrew | `brew upgrade gala` |
| Scoop | `scoop update gala` |
| Nix | `nix profile upgrade --all` |
| A downloaded binary | Download the new one from [Releases](https://github.com/martianoff/gala/releases) and replace the old file |
| A source checkout | `git pull`, then `bazel build //cmd/gala:gala` |

The installers replace `gala` in place and print the new `gala version`. Add `--version` (or `$env:GALA_VERSION`) to pick a release other than the latest. On Windows, the one-line installer can update `gala.exe` while it is running, for example as an editor's language server; the running copy keeps the old version until it restarts. Scoop and replacing the file by hand can't, so close anything running `gala.exe` first.

After updating:

- Run `gala version` to check that the new release is the one on your `PATH`.
- Restart your editor's GALA language server (or the editor). A running `gala lsp` keeps using the old binary until it restarts.
- Read the [release notes](https://github.com/martianoff/gala/releases) for breaking changes and how to migrate.
- Run `gala doctor` if something looks off. It checks your Go install and gala's caches.
- The `gala` line in a project's `gala.mod` records the version the project was last tidied with. `gala mod tidy` sets it to the installed version.

### 2. Create a project

```bash
gala new hello && cd hello
```

This writes `gala.mod`, a `main.gala`, and a `.claude/settings.json` that enables the [Claude Code plugin](#claude-code).

**Already have a Go repo?** Run `gala mod init` in it and put `.gala` files beside your `.go` files: [Add GALA to an Existing Go Repository](docs/ADD_GALA_TO_GO_REPO.MD). Porting Go code? [From Go to GALA](docs/PORTING_FROM_GO.MD) maps each Go construct to its GALA form.

### 3. Write and run

Replace `main.gala` with:

```gala
package main

struct Person(Name string, Age int)

func greet(p Person) string = p match {
    case Person(name, age) if age < 18 => s"Hey, $name!"
    case _                             => s"Hello, ${p.Name}"
}

func main() {
    Println(greet(Person("Alice", 25)))
}
```

```bash
gala run main.gala     # transpile, compile, and run
gala build             # build a native binary
gala test              # run tests
```

**Need help?** Ask in [GitHub Discussions](https://github.com/martianoff/gala/discussions).

---

## GALA vs Go

### Pattern Matching vs Switch

<table>
<tr><th>GALA</th><th>Go</th></tr>
<tr>
<td>

```gala
val msg = shape match {
    case Circle(r)      => f"r=$r%.1f"
    case Rectangle(w,h) => f"$w%.0fx$h%.0f"
    case Point()        => "point"
}
```

</td>
<td>

```go
var msg string
switch s := shape.(type) {
case Circle:
    msg = fmt.Sprintf("r=%.1f", s.Radius)
case Rectangle:
    msg = fmt.Sprintf("%.0fx%.0f", s.Width, s.Height)
case Point:
    msg = "point"
}
```

</td>
</tr>
</table>

### Option Handling vs nil Checks

<table>
<tr><th>GALA</th><th>Go</th></tr>
<tr>
<td>

```gala
val name = user.Name
    .Map(strings.ToUpper)
    .GetOrElse("ANONYMOUS")
```

</td>
<td>

```go
name := "ANONYMOUS"
if user.Name != nil {
    name = strings.ToUpper(*user.Name)
}
```

</td>
</tr>
</table>

### Immutable Structs vs Manual Copying

<table>
<tr><th>GALA</th><th>Go</th></tr>
<tr>
<td>

```gala
struct Config(Host string, Port int)
val updated = config.Copy(Port = 8080)
```

</td>
<td>

```go
type Config struct {
    Host string
    Port int
}
updated := config     // value copy; both stay mutable
updated.Port = 8080
```

</td>
</tr>
</table>

### Error Handling: Go's `(T, error)` is a `Try[T]`

<table>
<tr><th>GALA</th><th>Go</th></tr>
<tr>
<td>

```gala
func loadConfig(path string) Config =
    os.ReadFile(path)
        .FlatMap((b) => codec.Decode(ToString(b)))
        .GetOrElse(Config(Host = "localhost"))
```

</td>
<td>

```go
func loadConfig(path string) Config {
    data, err := os.ReadFile(path)
    if err != nil {
        return Config{Host: "localhost", Port: 8080}
    }
    var cfg Config
    if err := json.Unmarshal(data, &cfg); err != nil {
        return Config{Host: "localhost", Port: 8080}
    }
    return cfg
}
```

</td>
</tr>
</table>

`os.ReadFile` is Go's own function, called directly: its `([]byte, error)` result arrives as a `Try[[]byte]`, so the failure path composes instead of branching. `Config` is `struct Config(Host string, Port int = 8080)` — the field default fills in `Port`, and `codec` is a zero-reflection JSON codec (`Codec[Config](SnakeCase())`).

---

## Built with GALA

### Flagship: [gala-tui](https://github.com/martianoff/gala-tui)

[![gala-tui demo: a build-server dashboard across eight screens](https://raw.githubusercontent.com/martianoff/gala-tui/0.15.3/docs/gala-tui-demo.gif)](https://github.com/martianoff/gala-tui)

An Elm-architecture terminal UI framework, written from scratch in GALA. It is not a wrapper around a Go TUI library such as Bubble Tea or tview: the layout engine, differential renderer, widgets, input parsing, and async runtime are all GALA. Its only Go dependency is `golang.org/x/term`, for putting the terminal into raw mode. It is also the largest GALA codebase, and it leans on the language's features to do real work:

- **Sealed types drive the architecture.** An app's messages are a `sealed type`, so `update` is an exhaustive `match`: add a message and `update` stops compiling until it handles it. Side effects are data too — `Cmd[T]` is a sealed type (`NoCmd`, `QuitCmd`, `BatchCmd`, `FutureCmd`, …) that the runtime interprets.
- **Immutable widgets, minimal redraws.** Widgets are plain immutable values, and a differential renderer writes only the cells that changed.
- **`Future` for async work.** `FutureCmd` and `AsyncTry` run work off the UI loop and deliver the result back as a message.
- **Go interop without bindings.** `golang.org/x/term` is imported straight into GALA, with no wrapper layer.
- **Tested without a terminal.** `Snapshot` renders a widget to a string for golden-file tests; `Harness` runs the real key-decoding, update, and render loop against a fake terminal you can assert on.

The demo above is a build-server dashboard: eight screens that between them show every widget, plus a fuzzy command palette, modals, toasts, mouse input, and four themes. The recording is generated from a committed script of keystrokes and clicks, not shot by hand. [Run it yourself](https://github.com/martianoff/gala-tui#quick-demo).

### More projects written in GALA

| Project | Description |
|---------|-------------|
| [GALA Team](https://github.com/martianoff/gala-team) | Multi-agent Claude CLI orchestrator — a Team Lead delegates to Engineers and QAs, reviews their work, and hands you a PR for sign-off. Its interface is a gala-tui app |
| [GALA Server](https://github.com/martianoff/gala-server) | Immutable HTTP server library with builder-pattern configuration, route groups, filters, and pattern matching |
| [GALA Playground](https://github.com/martianoff/gala-playground) | Web playground ([live](https://gala-playground.fly.dev)) — write and run GALA in the browser |

GALA is dogfooded, not just demoed: its own tooling and these projects are written in the language, which is how its ergonomics get stress-tested.

---

## Monadic Binding: `bind` / `also`

`Map`/`FlatMap` chains nest badly the moment a later step needs an earlier value. `bind` flattens them — every binding is a normal immutable local that stays in scope, and the block short-circuits on the first failure:

```gala
func processOrder(id int) Try[Receipt] {
    bind o       = fetchOrder(id)
    bind valid   = validateOrder(o)
    bind payment = chargePayment(valid)
    Success(Receipt(o.Id, payment))   // `o` still in scope; no nested FlatMap
}
```

`also` marks a bind as **independent** of its group, and the block's type decides what that unlocks. Over `Validated` it **accumulates every error** instead of stopping at the first:

```gala
import . "martianoff/gala/validation"

func makePerson(name string, email string, age int) Validated[string, Person] {
    bind n = vName(name)
    also e = vEmail(email)
    also a = vAge(age)
    Valid(Person(n, e, a))
}
// makePerson("", "", -1).GetErrors().Size() == 3  — all failures at once
```

`Validated[E, A]` is a sealed type (`Valid` / `Invalid`) in its own `validation` package, deliberately separate from `Either`'s fail-fast semantics. It works without `bind`/`also` too: `Zip2` … `Zip10` combine up to ten independent checks and return **every** failure, and `ToEither()` converts back when you want to stop accumulating.

Over `Future`, an `also` group runs its clauses **concurrently**. And it's not special-cased to the standard library: any type with a `FlatMap` method is bindable, resolved structurally at transpile time — no higher-kinded types. See [Monadic binding](docs/BIND_NOTATION.MD).

---

## More Language Features

**Expressions everywhere** — single-expression functions skip braces, `if` is an expression, and a block returns its trailing value, so `return` is only needed for an early exit.

```gala
func square(x int) int = x * x

func label(score int) string {
    val grade = if (score >= 90) "A" else if (score >= 75) "B" else "C"
    s"$score -> $grade"
}
```

**Named arguments and defaults** — on functions and on struct fields. Arguments can come in any order; the compiler reorders them to match the declaration.

```gala
func connect(host string, port int = 8080, tls bool = true) Connection = Connection(host, port, tls)

connect("localhost")                  // port=8080, tls=true
connect("localhost", tls = false)     // port=8080, tls=false
connect(host = "db", port = 5432)     // tls=true

struct Config(Host string, Port int = 8080, Debug bool = false)
val cfg = Config(Host = "db", Debug = true)   // Port = 8080
```

**Sealed defaults** — sealed-type cases take field defaults too, and a `default case` is the type's zero value: what an uninitialized `var`, or a field left out of a struct literal, holds. A sealed type without one cannot be left unset (`GALA-E0075`).

```gala
sealed type Light {
    case On(Power int = 30)
    default case Off()
}

var l Light                         // nothing assigned: the default case
Println(l, On(), On(Power = 80))    // Off() On(30) On(80)
```

**Interface literals** — build an interface value inline, one function per method, with the lambda types taken from the interface. It is how GALA fakes a dependency in a test, and Go interfaces work the same way.

```gala
type UserRepo interface {
    Find(id int) Option[User]
    Count() int
}

val fake = UserRepo(
    Find = (id) => When(id == 1, User(1, "Ada")),
    Count = () => 1,
)
val label = fmt.Stringer(String = () => "a Go interface, too")
```

Leaving out a method is `GALA-E0078`. See [Dependency Injection](docs/DEPENDENCY_INJECTION.MD).

**Lambda type inference** — parameter types and method type parameters are inferred from context.

```gala
val list = ListOf(1, 2, 3)
val doubled = list.Map((x) => x * 2)
val sum = list.FoldLeft(0, (acc, x) => acc + x)
```

**Guaranteed tail-call elimination** — a function that calls *itself* in tail position compiles to a loop, so it runs in constant stack space.

```gala
func sumTo(n int, acc int) int = if (n <= 0) acc else sumTo(n - 1, acc + n)

Println(sumTo(1000000, 0))   // 500000500000 — no stack overflow
```

The guarantee is deliberately narrow: **plain functions** (no receiver) whose body is an **if-expression** or a **`match`**, or a block ending in one, calling themselves **directly** in tail position. Method receivers, a tail call hidden inside a block branch of an `if`, and mutual recursion all fall back to ordinary recursion. Verified in [`examples/tco_deep_sum.gala`](examples/tco_deep_sum.gala) and [`examples/tco_factorial.gala`](examples/tco_factorial.gala).

**`use` — scoped resource binding** — binds a resource for the rest of the block and guarantees `Close()` on every exit path, normal or panic. Multiple bindings release LIFO.

```gala
func work() {
    use a = open("a")
    use b = open("b")                          // acquired last, closes first
    Println(s"body sees ${a.name} and ${b.name}")
}
```

`use` is the replacement for Go's `defer x.Close()` — `defer`, `go`, `goto`, `fallthrough`, `select`, and `chan` are all rejected on the GALA surface (`GALA-E0036`), routed instead through `use`, the `resource` combinators (`Using` / `Bracket` / `WithLock`), and `go_interop`. Bare Go builtins are rejected the same way (`GALA-E0035`): `len(x)` becomes `x.Size()` (characters) or `x.ByteSize()` (bytes), and `append` / `make` / `new` / `delete` become `go_interop` helpers or GALA collections. Both checks are resolver-aware — a function you declared yourself that happens to share the name is left alone.

**Tuples with destructuring** — up to `Tuple10`, with pattern matching.

```gala
val pair = (1, "hello")
val (x, y) = pair
```

**Opaque types** — `type X Y` is only an alias; `opaque type X Y` is a distinct type with `Y`'s representation and operators, so IDs and units stop mixing at no run-time cost. Conversion is explicit both ways, and the codecs write the bare scalar.

```gala
opaque type UserID int64
opaque type Millis int64

func (m Millis) Seconds() float64 = float64(m) / 1000.0

func lookup(id UserID) string = s"user ${int64(id)}"

val wait = Millis(1500) + 500
Println(lookup(UserID(42)), wait.Seconds())   // user 42 2
// lookup(int64(42)) is GALA-E0064: write lookup(UserID(n))
```

**Non-null pointers** — `&x` is a `Ptr[T]`, a pointer that is never nil and is a plain `*T` in the generated Go. Only a `var` has an address (`&` of a `val` is `GALA-E0076`), and `OptionPtr[T]` is the pointer that may be absent:

```gala
struct Node(Value int, Next OptionPtr[Node])   // a nullable link, one pointer wide

func last(n Ptr[Node]) Ptr[Node] = n.Next match {
    case Some(next) => last(next)
    case None()     => n
}

var data = 42
val p = &data         // Ptr[int]
*p = 100              // OK: data is a var

val head = &Node(1, SomePtr(&Node(2, EmptyOptionPtr())))
Println(data, last(head).Value)   // 100 2
```

A Go `*T` that may be nil cannot fill a `Ptr` (`GALA-E0080`); convert it once where it enters GALA code, with `RequirePtr(p)` (panics on nil) or `OptionPtrOf(p)`.

**String interpolation** — `s"..."` with auto-inferred format verbs and `f"..."` with explicit format specs. No imports needed.

```gala
val name = "Alice"
val age = 30
Println(s"$name is $age years old")       // Alice is 30 years old
Println(f"Pi = ${3.14159}%.2f")           // Pi = 3.14
Println(s"${nums.MkString(", ")}")        // 1, 2, 3
```

**Zero-reflection JSON codec** — `Codec[T]` uses the compiler-generated `StructMeta[T]` intrinsic for fully typed serialization with no reflection, no struct tags, and pattern matching support.

```gala
struct Person(FirstName string, LastName string, Age int)

val codec = Codec[Person](SnakeCase())
val jsonStr = codec.Encode(Person("Alice", "Smith", 30)).Get()
// {"first_name":"Alice","last_name":"Smith","age":30}

val decoded = codec.Decode(jsonStr)       // Try[Person]
val name = jsonStr match {
    case codec(p) => p.FirstName          // pattern matching!
    case _        => "unknown"
}
```

**Regex with pattern matching** — compile-safe regex with extractors that destructure capture groups directly in `match`.

```gala
val dateRegex = regex.MustCompile("(\\d{4})-(\\d{2})-(\\d{2})")

val shown = "2024-01-15" match {
    case dateRegex(Array(year, month, day)) => s"$year/$month/$day"
    case _ => "not a date"
}
```

**Pattern matching with guards.**

```gala
val status = p match {
    case Person(name, age) if age < 18 => s"$name is a minor"
    case Person(name, age) if age > 65 => s"$name is a senior"
    case _                             => s"${p.Name} is an adult"
}
```

**Alternative and named sub-patterns** — `|` joins alternatives in one arm (it is never a bitwise OR in a pattern), and `Field = p` matches a field by name. Exhaustiveness sees both: these matches need no `case _`.

```gala
sealed type Shape {
    case Circle(Radius int)
    case Rect(Width int, Height int)
    case Empty()
}

func kind(s Shape) string = s match {
    case Circle(_) | Rect(_, _) => "solid"
    case Empty()                => "empty"
}

func height(s Shape) int = s match {
    case Circle(Radius = r) => 2 * r
    case Rect(Height = h)   => h
    case Empty()            => 0
}
// kind(Rect(1, 2)) == "solid", height(Rect(5, 3)) == 3
```

Alternatives bind no names (`case Some(n) | None()` is `GALA-E0071`).

**Collect — filter and transform in one pass.**

```gala
val nums = ArrayOf(1, 2, 3, 4, 5, 6)
val evenDoubled = nums.Collect({ case n if n % 2 == 0 => n * 2 })
// Array(4, 8, 12)

val options = ArrayOf(Some(1), None(), Some(2), None(), Some(3))
val values = options.Collect({ case Some(v) => v * 10 })
// Array(10, 20, 30)
```

---

## Concurrency — and Data Races the Compiler Catches

`Future[T]` is a monad first: `Map`, `FlatMap`, `Recover`, `Zip2`…`Zip10`, `Sequence`, `Traverse`, plus `Succeeded` / `Failed` / `Completed` extractors for `match`. On top of that sits **structured concurrency** — a Future carries an opaque cancellation token, and the scope constructors cancel the work they abandon:

```gala
val bounded = slow.WithTimeout(Milliseconds(500)).Recover((e) => 0)
val winner  = Race(ArrayOf(a, b))   // first result; losers cancelled

val chain = source.Map(step1).FlatMap(step2)
chain.Cancel()   // pending stages fail with CancellationError
```

Honest limits: cancellation is checked at **combinator boundaries**, so it short-circuits stages that have not started but cannot preempt a body already running (Go has no goroutine interruption). It is **graph-level** — a derived chain shares one token — while `Race`, `Sequence`, `FirstCompletedOf`, and `WithTimeout` open a fresh scope. `.Cancel()` on a completed Future does nothing. Full semantics: [Concurrent](docs/CONCURRENT.MD).

### The data-race check

Sharing a value across goroutines is safe when the value is **deeply immutable** — concurrent reads of something nobody can mutate never conflict. GALA turns that into a compile-time rule at every goroutine boundary, checking not just the value's type but what the closure **captures**:

```gala
var counter = 0
Future(counter + 1)            // GALA-E0037: captures a reassignable `var`

val buffer = collection_mutable.ArrayOf(1, 2, 3)
Future(buffer.Size())          // GALA-E0037: a method call on a mutable value

val xs = collection_immutable.ArrayOf(1, 2, 3)
Future(xs.Size())              // OK — deeply immutable
```

The check is **field-access-sensitive**: a closure that reads only immutable (`val`) fields of shareable type is accepted even when the enclosing value is unshareable as a whole. A boundary is marked by the `Sendable[F]` type — transparent (`Sendable[func() T]` *is* `func() T` in the generated Go, no wrapper, no cost) and available to any library, not just the standard one. Application code passing closure literals never writes `Sendable`; only a reusable wrapper annotates its forwarded parameter, pushing the obligation to whoever writes the closure:

```gala
func afterCompute(compute Sendable[func() int]) Future[int] = Future(compute() + 1)

val base = 41
afterCompute(() => base).Get()   // checked here, at the closure literal
```

The functions passed to a `Future`'s own methods (`Map`, `OnComplete`, …) are a weaker boundary, `AsyncCallback[F]`: they may not capture a reassignable `var`, but a mutable object held in a `val` is not checked there.

The escape hatch is explicit: `go_interop.Spawn` / `SpawnWithRecover` are **not** `Sendable`, so raw goroutine plumbing is unchecked and synchronizing it is on you. See [Concurrency Safety](docs/CONCURRENCY_SAFETY.MD) and [GALA-E0037](docs/errors/GALA-E0037.md).

---

## Diagnostics and Debugging

Compile errors are framed in the Rust/Elm style: a stable code, the offending span, and a hint.

```
error[GALA-E0035]: bare Go builtin "len(...)" is not part of GALA's surface
  --> foo.gala:4:13
  |
4 |     val n = len(s)
  |             ^^^ use `.Size()`
  |
  = hint: use `.Size()` (logical size — characters for strings) or `.ByteSize()` (raw bytes) instead of `len(...)`
```

Codes are opaque and never change meaning, so tools and tests can pin to them, and each one has a page explaining when it fires, a minimal repro, and the fix — see the [error code index](docs/errors/README.md).

The same information is available to tools and coding agents without scraping text:

```bash
gala build --json .                       # diagnostics as JSON: code, message, hint, file, line, column, docsUrl, source
gala explain GALA-E0035                   # a code's full reference page, offline
gala doc collection_immutable.Array       # every method on Array, from the terminal (add --json for tools)
```

**Panics report GALA source positions**, not generated Go:

```
panic: runtime error: integer divide by zero
main.divide(...)
	foo.gala:4
main.main()
	foo.gala:8
```

This rides on Go's own `//line` directives, so there is no source-map file and no runtime cost. Imported GALA packages map too — a single trace can span your files and a library's `.gala` source. The mapping is exact for ordinary statements; it is *approximate* (right file, line possibly off by a few within the construct) for statements that lower to several Go statements, such as `use x = …`, and for IIFE-lowered constructs (`match`, `if`-expressions, `bind`/`also`). Details: [Performance and Debugging](docs/PERFORMANCE_DEBUGGING.MD).

---

## Standard Library

### Functional Types

| Type | Description |
|------|-------------|
| `Option[T]` | Optional values — `Some(value)` / `None()` |
| `Either[A, B]` | Disjoint union — `Left(a)` / `Right(b)` |
| `Try[T]` | Failable computation — `Success(value)` / `Failure(err)` |
| `Validated[E, A]` | Error-**accumulating** validation — `Valid(a)` / `Invalid(errors)`, with `Zip2`…`Zip10` |
| `Future[T]` | Async computation with `Map`, `FlatMap`, `Zip`, `Await`, `WithTimeout`, `Cancel` |
| `IO[T]` | Lazy, composable effect type — `Suspend`, `Map`, `FlatMap`, `Recover` |
| `Tuple[A, B]` | Tuples with `(a, b)` syntax and destructuring (up to `Tuple10`) |

### Serialization, Regex, IO, Processes

| Type | Description |
|------|-------------|
| `Codec[T]` | Zero-reflection JSON codec with `Encode`, `Decode`, `Rename`, `Omit`, pattern matching |
| `yaml.Codec[T]` | YAML codec sharing the same `StructMeta[T]` intrinsic |
| `Regex` | Compiled regex with `Matches`, `FindFirst`, `FindAll`, `ReplaceAll`, pattern matching |
| `IO[T]` | Lazy effect — separates description from execution, re-runs on every `.Run()` |
| `resource` | `Using` / `Bracket` / `WithLock` — cleanup that runs on every exit path, including panics |
| `subprocess.Process` | Value-type handle to a spawned child — `ReadLine`, `WriteLine`, `Wait`, `Kill`, `KillAfter` |

`subprocess` also ships `ReadLineAsync` / `WriteLineAsync` / `CloseStdinAsync`, which return a `Future` and own the goroutine-safety invariant internally — so you drive a child off-thread without capturing the handle across a `Sendable` boundary. See [Subprocess](docs/SUBPROCESS.MD).

### Collections

| Type | Kind | Key Operations | Best for |
|------|------|----------------|----------|
| `List[T]` | Immutable | O(1) prepend, O(n) index | Recursive processing, prepend-heavy workloads |
| `Array[T]` | Immutable | O(1) random access | General-purpose indexed sequences |
| `HashMap[K,V]` | Immutable | O(1) lookup | Functional key-value storage |
| `HashSet[T]` | Immutable | O(1) membership | Unique element collections |
| `TreeSet[T]` | Immutable | O(log n) sorted ops | Ordered unique elements, range queries |
| `TreeMap[K,V]` | Immutable | O(log n) sorted ops | Sorted key-value storage, range queries |

All collections support `Map`, `Filter`, `FoldLeft`, `ForEach`, `Exists`, `Find`, `Collect`, `MkString`, `Sorted`, `SortWith`, `SortBy`, and more.

`TreeMap[K,V]` is a Red-Black tree that maintains entries in sorted key order. It provides `MinKey`, `MaxKey`, `Range(from, to)`, `RangeFrom`, `RangeTo`, and conversion to `HashMap`, Go maps, or sorted arrays.

Mutable variants of all collection types are available in `collection_mutable` for performance-sensitive code.

---

## Dependency Management

```bash
gala mod init github.com/user/project
gala mod add github.com/example/utils@v1.2.3
gala mod add github.com/google/uuid@v1.6.0 --go
gala mod tidy
```

Third-party Go modules are first-class. GALA reads the Go SDK to infer return types, and a Go call returning several results is one GALA value: `(T, error)` is a `Try[T]`, `(A, B)` a `Tuple[A, B]`.

### Using GALA from Go

A Go module built with plain `go build` can depend on GALA code. Every GALA release publishes the standard library as the Go module `go.gala.fyi/stdlib` at the same version, and `gala export` writes a GALA project as an ordinary Go module that requires it:

```gala
package pricing

// LineItem is one priced line of an order.
struct LineItem(SKU string, UnitCents int64, Qty int = 1)

// Total returns the line's price in cents.
func (l LineItem) Total() int64 = l.UnitCents * int64(l.Qty)
```

```bash
gala export --go-module github.com/you/pricing --out ../pricing-go
```

Commit the export to that repository at a `vX.Y.Z` tag, and a Go program uses it after `go get github.com/you/pricing`. An exported shorthand struct gets a `New…` constructor that applies its field defaults, with a `With…` option for each defaulted field, and the doc comments are carried into the generated Go for `go doc` and gopls:

```go
import "github.com/you/pricing"

item := pricing.NewLineItem("A-1", 1000, pricing.WithLineItemQty(3))
fmt.Println(item.SKU.Get(), item.Total()) // A-1 3000
```

Exported sealed types get `NewT<Case>(...)` constructors and `IsCase()` predicates the same way. To implement a Go interface whose methods return several results, a GALA method declares Go's result list and gives the `Try` in its body:

```gala
struct LineCounter(var Lines int)

func (c Ptr[LineCounter]) Write(p []byte) (int, error) {
    c.Lines = c.Lines + strings.Count(ToString(p), "\n")
    Success(p.Size())
}
// var lc = LineCounter(0); fmt.Fprintf(&lc, "a\nb\nc\n") leaves lc.Lines == 3
```

Publishing, versions, and the current limits (an exported project cannot yet import another GALA module): [Using GALA from a plain Go module](docs/GO_INTEROP.MD#part-5-using-gala-from-a-plain-go-module).

---

## IDE Support

GALA ships with a GoLand/IntelliJ plugin, a [VS Code extension](https://marketplace.visualstudio.com/items?itemName=GALA.gala), and an LSP server (`gala lsp`) for editor-agnostic support.

### GoLand / IntelliJ IDEA

1. Install the GALA CLI (see [Install](#1-install)).
2. Install the plugin: **Settings > Plugins > Marketplace**, search for **GALA** ([plugin page](https://plugins.jetbrains.com/plugin/31256-gala); GoLand or IntelliJ IDEA 2025.2+). Each [release](https://github.com/martianoff/gala/releases) also attaches `gala-intellij-plugin.zip` for **Install Plugin from Disk**.
3. Restart the IDE — the LSP server starts automatically when a `.gala` file is opened.

The plugin works locally (ANTLR parser, semantic highlighting, structure view, 13 live templates). The LSP server (`gala lsp`) adds real-time diagnostics including match-exhaustiveness, hover with inferred types and doc comments, type-aware completion with documentation, signature help, cross-file go-to-definition, find references, and inlay hints — for VS Code and Neovim too.

Go interop is wired end to end: completion and go-to-definition resolve Go stdlib **and third-party Go modules**, navigating into the module's cached source the same way native GALA symbols do. The `.Size()` / `.ByteSize()` sugar type-resolves and completes on Go primitives, the `use` keyword is highlighted with its binding clickable, and the forbidden-builtin / forbidden-statement rules surface inline as `GALA-E0035` / `GALA-E0036`. Full feature list: [IDE Support](https://gala.fyi/features/ide-support/).

### VS Code

Install the **GALA extension** from the [Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=GALA.gala): search for **GALA** in the Extensions view, or run

```bash
code --install-extension GALA.gala
```

VSCodium, Cursor and other editors that use Open VSX can install it from [Open VSX](https://open-vsx.org/extension/GALA/gala). Each [release](https://github.com/martianoff/gala/releases) also attaches `gala-vscode-<version>.vsix` for offline installs (**Extensions** > `...` > **Install from VSIX...**). The extension adds syntax highlighting for `.gala` files and starts `gala lsp` for diagnostics, hover, go-to-definition, references, completion, signature help, inlay hints and document/workspace symbols. It requires the GALA CLI on `PATH` (check `gala version`); to run another binary, set `gala.serverPath`, or the `GALA_PATH` environment variable when that setting is not set.

### Neovim

Neovim 0.11 and later, in `init.lua` (Helix, other LSP clients and older Neovim: [Editor Setup](https://gala.fyi/features/ide-support/#editor-setup)):

```lua
vim.filetype.add({ extension = { gala = 'gala' } })

vim.lsp.config('gala', {
  cmd = { 'gala', 'lsp' },
  filetypes = { 'gala' },
  root_markers = { 'gala.mod', '.git' },
})
vim.lsp.enable('gala')
```

### Claude Code

The GALA plugin for [Claude Code](https://code.claude.com) connects Claude to `gala lsp`. Claude then gets diagnostics pushed into its context after every edit, and can look up hover types, definitions and references.

The plugin starts the `gala` binary but does not include it: install the GALA CLI and check that `gala version` works first. Then, in Claude Code:

```
/plugin marketplace add martianoff/gala
/plugin install gala@gala
```

Projects created with `gala new` include a `.claude/settings.json`, so Claude Code installs and enables the plugin once you trust the project folder. Details and troubleshooting: [ide/claude-code](ide/claude-code/README.md).

---

## Installation

### Pre-built Binaries

Download from [Releases](https://github.com/martianoff/gala/releases):

| Platform | Binary |
|----------|--------|
| Linux (x64) | `gala-linux-amd64` |
| Linux (ARM64) | `gala-linux-arm64` |
| macOS (x64) | `gala-darwin-amd64` |
| macOS (Apple Silicon) | `gala-darwin-arm64` |
| Windows (x64) | `gala-windows-amd64.exe` |

After downloading, rename the binary to `gala` (or `gala.exe` on Windows) and add it to your `PATH`.

**Prerequisite:** GALA needs [Go 1.25+](https://go.dev/dl/) on your `PATH` to compile programs. Install Go before running `gala build` or `gala run`.

### Build from Source

Building from source needs [Bazelisk](https://github.com/bazelbuild/bazelisk), which runs the Bazel version pinned in `.bazelversion`. The CLI lands at `bazel-bin/cmd/gala/gala_/gala`.

```bash
git clone https://github.com/martianoff/gala.git
cd gala
bazel build //cmd/gala:gala
```

### Nix

The flake builds the CLI from source and also provides an overlay and a development shell:

```bash
nix profile install github:martianoff/gala
```

### Using Bazel

```python
load("@rules_gala//gala:defs.bzl", "gala_binary", "gala_library")

gala_binary(
    name = "myapp",
    src = "main.gala",
)
```

---

## Documentation

- [Language Specification](docs/GALA.MD) — complete language reference
- [Why GALA?](docs/WHY_GALA.MD) — feature deep-dive and honest trade-offs
- [Examples](docs/EXAMPLES.MD) — code examples for all features
- [Cookbook](docs/COOKBOOK.MD) — tested recipes for day-one tasks: files, flags, HTTP and JSON, env vars, errors, collections, concurrency, tests, Go libraries
- [Type Inference](docs/TYPE_INFERENCE.MD) — how type inference works
- [Monadic Binding](docs/BIND_NOTATION.MD) — `bind` / `also` do-notation over any monad
- [Error Codes](docs/errors/README.md) — every `GALA-Exxxx` diagnostic, with repro and fix
- [JSON Codec](https://gala.fyi/docs/json/) — zero-reflection JSON serialization
- [Regex](https://gala.fyi/docs/regex/) — pattern matching with regex extractors
- [IO Effect](https://gala.fyi/docs/io/) — lazy, composable side effects
- [Go Interop](https://gala.fyi/features/go-interop/) — seamless Go library integration
- [Go Interop Guide](docs/GO_INTEROP.MD) — mixing GALA and Go in both directions, mixed packages, builds, gotchas
- [Concurrent](docs/CONCURRENT.MD) — Future, Promise, cancellation, and ExecutionContext
- [Concurrency Safety](docs/CONCURRENCY_SAFETY.MD) — the shareability model and the `Sendable` boundary
- [Subprocess](docs/SUBPROCESS.MD) — spawning and driving child processes
- [Performance and Debugging](docs/PERFORMANCE_DEBUGGING.MD) — GALA stack traces and profiling knobs
- [Stream](docs/STREAM.MD) — lazy, potentially infinite sequences
- [Immutable Collections](docs/IMMUTABLE_COLLECTIONS.MD) — List, Array, HashMap, HashSet, TreeSet, TreeMap
- [Mutable Collections](docs/MUTABLE_COLLECTIONS.MD) — mutable variants for performance
- [Strings](docs/STRINGS.MD) — free functions over `string`, `Str` wrapper, and `StringBuilder`
- [Time Utils](docs/TIME_UTILS.MD) — Duration and Instant types
- [Dependency Management](docs/DEPENDENCY_MANAGEMENT.MD) — module system

---

## Contributing

Contributions are welcome. Please ensure:

1. `bazel build //...` passes
2. `bazel test //...` passes
3. `bazel run //:gazelle` has been run if files were added or removed
4. New features include examples in `examples/`
5. Documentation is updated for grammar/feature changes
6. The change has been through `/gala-lint`, `/simplify`, and `/review`
7. CI is green on the final commit

See [CONTRIBUTING.MD](CONTRIBUTING.MD) for details.

### AI policy

AI-assisted PRs, crawlers, and model training are all welcome — see the
[AI policy](CONTRIBUTING.MD#ai-assisted-contributions). Agents follow [AGENTS.md](AGENTS.md).

---

## License

[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)

Apache License 2.0. See [LICENSE](LICENSE) for details.
