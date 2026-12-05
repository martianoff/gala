---
layout: default
title: "GALA vs Lisette — Two Expressive Languages That Compile to Go"
description: "GALA and Lisette both add sum types, pattern matching, and Option/Result to Go. The differences: GALA is Scala-flavored, infers Go types with no declaration files and checks data races at compile time; Lisette is Rust-flavored, with typedefs that track Go nilability and a built-in linter and formatter."
keywords: "gala vs lisette, lisette alternative, lisette language, compile to go language, rust on go, scala-inspired language for go, golang sum types, golang pattern matching, go interop language, golang option result type"
permalink: /vs-lisette/
last_modified_at: 2026-12-05
---

<div class="breadcrumb">
  <a href="{{ '/' | relative_url }}">Home</a> &raquo; GALA vs Lisette
</div>

*Two actively developed languages in the same space. This is an honest guide to choosing between them.*

*As of December 2026: this page compares **GALA 0.105.0** (released 2026-12-04) with **Lisette v0.13.2** (released 2026-12-05). The Lisette facts were checked on 2026-12-05 against [lisette.run](https://lisette.run), its [documentation](https://lisette.run/docs/intro/quickstart/), the [Lisette repository](https://github.com/ivov/lisette) and its [release notes](https://github.com/ivov/lisette/releases). Both languages release often; if something here is out of date, please [open an issue](https://github.com/martianoff/gala/issues).*

# GALA vs Lisette

[Lisette](https://lisette.run) is a well-made language that compiles to Go, with Rust-inspired syntax, algebraic data types, Hindley-Milner inference, `Option`/`Result`, a linter and formatter, and LSP support. If you're evaluating expressive languages that target the Go runtime, it's a serious option — and so is GALA.

Both share the same premise: Go's runtime and deployment story are great, but the language lacks sum types, exhaustive pattern matching, and a way to handle errors without `if err != nil`. Both fix that and generate readable Go. They are genuinely close in spirit, so this page focuses on the real, checkable differences rather than claiming a winner.

We'll say up front: Lisette is a strong, actively maintained project with real momentum — a release every week or two through 2026, and a safety story aimed squarely at Go's runtime panics. If Rust's syntax is what you want on top of Go, it's a good choice. Here's where GALA differs.

---

## At a glance

| | GALA | Lisette |
|---|---|---|
| Syntax family | Scala-style | Rust-style |
| Type inference | Bidirectional, context-driven | Hindley-Milner |
| Sum types + exhaustive matching | Yes | Yes |
| No-nil error handling | `Option` / `Either` / `Try` | `Option` / `Result` / `Partial` |
| Immutable by default | Yes | Yes |
| Controlled mutation | `inout` parameters lend a value to one call, and the compiler checks that nothing else reaches it meanwhile ([Ownership]({{ '/docs/ownership/' | relative_url }})) | Write permission in types (`mut`), including which Go functions write to their arguments; by its own docs this means explicitness, not exclusivity |
| Data races | Checked at compile time: only deeply immutable values may cross a goroutine boundary ([Concurrency Safety]({{ '/features/concurrency-safety/' | relative_url }})) | Typed channel directions, and channel operations that don't panic; we found no compile-time data-race check |
| Nil from Go | `(T, error)` becomes `Try[T]` and `(T, bool)` a tuple; a Go pointer, map or interface result is used as Go returns it | Typedefs wrap Go results that may be nil (pointers, maps, interfaces) in `Option` |
| Compiler written in | Go | Rust |
| License | Apache 2.0 | MIT |
| Third-party Go modules | Yes — types inferred **directly from the Go module's source**, no declaration files | Yes — `lis add` fetches the module and the compiler generates typedefs (`.d.lis`); `lis sync` adds and removes modules to match your imports |
| Go code calling the language | Yes — a GALA package is a Go package, and `gala export` writes a plain Go module ([Go interop]({{ '/docs/go-interop/' | relative_url }})) | Yes — a library project emits Go packages for Go users to import |
| Monadic do-notation | `bind` / `also` | `try` blocks, `?` propagation and a pipeline operator |
| Standard library | `Option`/`Either`/`Try`/`Future`/`IO`, immutable and mutable collections, streams, JSON + YAML codecs, regex, crypto, fs, subprocess | A prelude (`Option`, `Result`, `Slice`, `Map`, `Array`, channels, ranges, …) plus the Go standard library through typedefs built into the compiler |
| Diagnostics | Coded, framed errors; `gala explain GALA-E0037` prints a code's reference page offline, and `gala build --json` emits diagnostics for tools ([error reference]({{ '/docs/errors/' | relative_url }})) | 500+ coded diagnostics across errors, warnings and lints; `lis check --fix` applies autofixes |
| Formatter and linter | No formatter yet; lint rules ship as a [Claude Code](https://code.claude.com) skill | Built in: `lis format`, and lints with autofixes |
| Editor tooling | GoLand/IntelliJ plugin ([JetBrains Marketplace](https://plugins.jetbrains.com/plugin/31256-gala)), VS Code extension ([Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=GALA.gala) and Open VSX), a Claude Code plugin, and `gala lsp` for Neovim, Helix and other LSP clients ([IDE support]({{ '/features/ide-support/' | relative_url }})) | `lis lsp`, with extensions for VS Code, Zed and JetBrains IDEs, setups for Neovim and Helix, a community Emacs mode, and a tree-sitter grammar |
| In-browser playground | Yes — [GALA Playground](https://gala-playground.fly.dev) | Yes — with LSP-backed editor features since v0.13.1 |
| Build performance | Published with recent releases: build time, compiler memory and Go cache size — see [Performance]({{ '/performance/' | relative_url }}) | Describes its compiler as fast and incremental; we found no published benchmark numbers |

---

## The four differences that actually matter

### 1. Syntax family: Scala vs Rust

This is the most visible difference and largely a matter of taste. Lisette reads like Rust; GALA reads like Scala. If your team comes from Kotlin, Scala, Swift, or F#, GALA's syntax will feel more native:

```gala
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
}

func area(s Shape) string = s match {
    case Circle(r)       => f"circle: ${3.14159 * r * r}%.2f"
    case Rectangle(w, h) => f"rect:   ${w * h}%.2f"
}
```

Neither flavor is more correct. Pick the one your team will enjoy reading a year from now.

### 2. Go interop: declaration-free vs generated typedefs

Both languages can call third-party Go modules, and Go code can call both — but they bridge the type systems differently, and this is the difference most likely to affect day-to-day work.

**GALA reads the Go source directly** to infer types. There are no declaration files to write or generate: you add a Go dependency, import it, and GALA infers return types from the Go source, wrapping `(T, error)` results into `Try[T]` at the call site.

<!-- doc-check: fragment -->
```gala
// A Go function returning (T, error) is inferred as Try[T] — no declaration step
val user = fetchUser(id)          // Try[User]
    .Map((u) => u.Name)
    .GetOrElse("anonymous")
```

**Lisette bridges the type systems with declaration files** (`.d.lis`): Go standard library typedefs are built into the compiler, and third-party modules are brought in with `lis add`, which downloads the module, generates typedefs and records it in `lisette.toml`. Typedefs for further packages are generated on demand when you write the import, and `lis sync` keeps the manifest in step with your imports, like `go mod tidy`. The typedefs are compiler-written, never hand-written. It's a capable approach in the spirit of TypeScript's `.d.ts` — and the generation step buys something: the typedefs record which Go results may be nil (wrapped in `Option`) and which Go functions write to their arguments (so passing an immutable binding to `slices.Sort` is a compile error).

If deep, low-friction reuse of the existing Go ecosystem is central to your project, GALA's direct-inference model has fewer moving parts. If you want the compiler to police nil and mutation at the Go boundary, Lisette's typedefs go further there.

### 3. Concurrency safety

This is where the two safety stories differ most. Lisette's [Safety page](https://lisette.run/docs/intro/safety/) targets Go's runtime panics: nil values, zero values, bad indexes, closed and nil channels, unmarked writes. GALA covers much of the same ground in GALA code — immutable values, `Option`/`Try` instead of `nil`, exhaustive matches — and adds a check Lisette doesn't make: **a data race is a compile error**. A value that crosses a goroutine boundary must be deeply immutable, and the transpiler proves it before the program runs:

```gala
package main

import (
    . "martianoff/gala/concurrent"
    . "martianoff/gala/collection_immutable"
)

func main() {
    val xs = ArrayOf(10, 20, 30)
    // xs is deeply immutable, so the Future may read it on another goroutine
    val total = Future(xs.FoldLeft(0, (acc, x) => acc + x))
    Println(total.Get())
}
```

Capture a `var` or a mutable collection there instead, and the build fails with [GALA-E0037]({{ '/features/concurrency-safety/#gala-e0037--the-diagnostic' | relative_url }}), pointing at the variable. For mutation that has to happen, [`inout` parameters]({{ '/docs/ownership/' | relative_url }}) lend a caller's value to one call with exclusive access, checked at compile time.

### 4. Standard library and maturity of the functional stack

GALA's standard library reaches past the basics into the I/O-shaped corners: `Future`/`IO` for effects and concurrency, zero-reflection JSON **and** YAML codecs sharing one compiler intrinsic, regex extractors that work inside `match`, and `crypto`/`fs`/`path` packages whose fallible operations return `Try` instead of panicking. It also has `bind`/`also` do-notation for composing that stack, and is dogfooded by real frameworks written in the language (a TUI framework and a multi-agent orchestrator).

Lisette takes a different route on purpose: a compact prelude, with the Go standard library — typed through its typedefs — doing the heavy lifting.

If a broad functional standard library out of the box matters to you, that's GALA's strong suit.

---

## When Lisette might be the better fit

Intellectual honesty is the point of this page:

- **You prefer Rust's syntax.** If Rust is your reference point, Lisette will feel more at home than GALA's Scala flavor.
- **You want Hindley-Milner inference specifically.** Lisette leans on a classic HM type system; if that's a deliberate preference, it's front and center there.
- **You want nil and mutation tracked at the Go boundary.** Lisette's typedefs wrap Go results that may be nil in `Option` and know which Go functions write to their arguments. GALA turns `(T, error)` into `Try`, but takes a Go pointer, map or interface as Go returns it.
- **Broader editor coverage today.** Lisette ships extensions for VS Code, Zed and JetBrains IDEs, setups for Neovim and Helix, and a tree-sitter grammar for highlighting. GALA has a GoLand/IntelliJ plugin, a [VS Code extension](https://marketplace.visualstudio.com/items?itemName=GALA.gala) and a Claude Code plugin; Neovim and Helix get diagnostics, hover and completion through `gala lsp`, but no syntax highlighting yet.
- **A built-in linter and formatter.** Lisette's `lis check` reports 500+ diagnostics with autofixes, and `lis format` formats your code. GALA has no formatter yet.

Both projects are moving quickly. The best way to decide is to write a small program in each.

---

## Try GALA

**[Run GALA in your browser](https://gala-playground.fly.dev)** — no install — or read [GALA vs Go]({{ '/vs-go/' | relative_url }}) for side-by-side code, [Monadic Binding]({{ '/features/monadic-binding/' | relative_url }}) for the `bind`/`also` do-notation, and [Concurrency Safety]({{ '/features/concurrency-safety/' | relative_url }}) for the compile-time data-race check. For measured build times and memory, see [Performance]({{ '/performance/' | relative_url }}).
