---
layout: default
title: "GALA — Go, the functional way"
description: "Go, the functional way. Inspired by Scala, GALA is a statically typed language that compiles to Go — sealed types, exhaustive pattern matching, monads, full Go interop."
keywords: "gala language, functional programming go, scala-inspired language for go, golang sum types, golang pattern matching, golang option type, golang algebraic data types, transpile to go, golang functional programming, golang sealed types, golang zero reflection json"
schema_type: "SoftwareApplication"
permalink: /
last_modified_at: 2026-11-14
---

<div class="hero">
  <h1>Go, the functional way.</h1>
  <p class="tagline">The sum types, exhaustive pattern matching, and <code>Option</code> types Go still doesn't have — as a language, not a library. <code>Option</code>/<code>Either</code>/<code>Try</code> monads, zero-reflection JSON, first-class interop with every Go module, native binaries.</p>
  <a href="https://gala-playground.fly.dev" class="cta">Try in Playground</a>
  <a href="https://github.com/martianoff/gala" class="cta cta-secondary">View on GitHub</a>

  <div class="hero-install">
    <pre><code class="language-none">brew install martianoff/gala/gala</code></pre>
    <p>or <a href="{{ '/getting-started/' | relative_url }}">install on Windows, Linux or Nix</a></p>
  </div>

  <pre class="hero-code"><code>sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
}

func area(s Shape) string = s match {
    case Circle(r)       =&gt; f"circle: ${3.14159 * r * r}%.2f"
    case Rectangle(w, h) =&gt; f"rect:   ${w * h}%.2f"
}</code></pre>
</div>

<p class="hero-aside"><em>GALA — Go Alternative LAnguage — is a statically typed, functional-first language inspired by Scala, compiled to Go.</em></p>

## Safe. Ergonomic. Compatible.

The [2024 Go Developer Survey](https://go.dev/blog/survey2024-h1-results) found that **sum types are the #1 most-requested missing feature** in Go, and Go still does not have them. GALA delivers them — and organizes everything else around three promises.

### Safe — Go's runtime bugs, caught by the compiler

Sum types with **exhaustive** pattern matching (an incomplete `match` is a build error, not a production panic), no `nil` (`Option`/`Either`/`Try` instead, and `&x` is a [`Ptr[T]`]({{ '/features/immutability/#pointers-that-are-never-nil-ptrt-and-optionptrt' | relative_url }}) that is never nil yet compiles to a plain `*T`), immutable by default (`val`, immutable structs, no address for a `val`), always-concrete types — never a silent `any` — and zero-reflection typed JSON.

That extends to Go's worst production bug class: **data races are a compile error**. A value crossing a goroutine boundary must be deeply immutable, and the transpiler proves it before the program runs — no sampling, no `-race` build, no interleaving you happened not to hit. Because GALA is immutable by default the check is silent in the common case; it fires only on genuinely mutable state ([GALA-E0037]({{ '/features/concurrency-safety/' | relative_url }})).

<pre><code>sealed type Payment {
    case Card(Last4 string)
    case Cash()
}

func describe(p Payment) string = p match {
    case Card(n) =&gt; s"card ****$n"
    case Cash()  =&gt; "cash"
}   // omit a case and it won't compile</code></pre>

### Ergonomic — the functional code you want to write, minus the ceremony

`bind`/`also` do-notation for composing monads, string interpolation (`s"…"` / `f"…"`), named arguments and default parameters, type inference everywhere, expression functions, and `Map`/`Filter`/`FoldLeft`/`Collect` collections. These are language features with clean syntax — not patterns bolted onto Go like samber/lo or IBM/fp-go.

<pre><code>func checkout(id int) Try[Receipt] {
    bind order   = fetchOrder(id)     // unwraps Try, or short-circuits
    bind payment = charge(order)
    Success(Receipt(order.Id, payment))
}</code></pre>

### Compatible — every Go library, no bindings, native binaries

Full third-party Go interop with return types inferred **directly from the Go SDK — no declaration files to write or generate**. A Go `(T, error)` call is a `Try[T]` with no wrapping, the generated Go is clean and readable, and it builds to a single native binary inside your existing Go project. No runtime overhead beyond hand-written Go. Build time and memory for recent releases are measured and published on the [Performance]({{ '/performance/' | relative_url }}) page.

<pre><code>import "strconv"

// a Go (int, error) call is a Try[int]
val port = strconv.Atoi("8080").GetOrElse(80)</code></pre>

## GALA vs Go — A Quick Look

Pattern matching is one of the most visible differences between GALA and Go. Idiomatic Go handles a closed set with a type switch, but it destructures nothing for you and never checks that every case is covered. GALA destructures values directly and enforces exhaustiveness at compile time.

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>val msg = shape match {
    case Circle(r)       =&gt; f"r=$r%.1f"
    case Rectangle(w, h) =&gt; f"$w%.0fx$h%.0f"
    case Point()         =&gt; "point"
}</code></pre>
</div>
<div>
<p><strong>Go</strong></p>
<pre><code>var msg string
switch s := shape.(type) {
case Circle:
    msg = fmt.Sprintf("r=%.1f",
        s.Radius)
case Rectangle:
    msg = fmt.Sprintf("%.0fx%.0f",
        s.Width, s.Height)
case Point:
    msg = "point"
}</code></pre>
</div>
</div>

GALA's version is shorter, handles destructuring automatically, and produces a compile-time error if you forget a case. See the [full GALA vs Go comparison]({{ '/vs-go/' | relative_url }}) for more examples including Option handling, immutable structs, and error handling.

## Built with GALA: gala-tui

[![gala-tui demo: a build-server dashboard across eight screens](https://raw.githubusercontent.com/martianoff/gala-tui/0.15.3/docs/gala-tui-demo.gif)](https://github.com/martianoff/gala-tui)

[gala-tui](https://github.com/martianoff/gala-tui) is an Elm-architecture terminal UI framework, written from scratch in GALA. It is not a wrapper around a Go TUI library such as Bubble Tea or tview: the layout engine, differential renderer, widgets, input parsing, and async runtime are all GALA. Its only Go dependency is `golang.org/x/term`, for putting the terminal into raw mode. The demo above is a build-server dashboard: eight screens that between them show every widget, plus a fuzzy command palette, modals, toasts, mouse input, and four themes.

- **Sealed types drive the architecture.** An app's messages are a `sealed type`, so `update` is an exhaustive `match`: add a message and `update` stops compiling until it handles it. Side effects are data too — `Cmd[T]` is a sealed type the runtime interprets.
- **Immutable widgets, minimal redraws.** Widgets are plain immutable values, and a differential renderer writes only the cells that changed.
- **`Future` for async work.** `FutureCmd` and `AsyncTry` run work off the UI loop and deliver the result back as a message.
- **Go interop without bindings.** `golang.org/x/term` is imported straight into GALA, with no wrapper layer.

[Run the demo yourself](https://github.com/martianoff/gala-tui#quick-demo), or see the other [projects built with GALA](#showcase-projects).

## Features

<div class="feature-grid">

<div class="feature-card">
<h3>Sealed Types</h3>
<p>Define closed type hierarchies. The compiler rejects incomplete matches — no forgotten cases at runtime.</p>
<pre><code>sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
}</code></pre>
<p><a href="{{ '/features/sealed-types/' | relative_url }}">Learn about sealed types</a></p>
</div>

<div class="feature-card">
<h3>Built for Coding Agents</h3>
<p>Diagnostics as JSON, every error code's reference page offline, package APIs from the terminal, and a <a href="{{ '/for-ai/' | relative_url }}">Claude Code plugin</a> that feeds GALA diagnostics back after every edit.</p>
<pre><code>gala build --json .
gala explain GALA-E0002
gala doc collection_immutable.Array</code></pre>
<p><a href="{{ '/for-ai/' | relative_url }}">GALA for AI agents</a></p>
</div>

<div class="feature-card">
<h3>Compile-Time Data-Race Safety</h3>
<p>Only deeply-immutable values may cross a goroutine boundary. A <code>Future</code> body that captures mutable state is a build error (<strong>GALA-E0037</strong>), not a race you find in production.</p>
<pre><code>var counter = 0
Future(counter + 1)
// GALA-E0037: captures
// reassignable var "counter"</code></pre>
<p><a href="{{ '/features/concurrency-safety/' | relative_url }}">Learn about data-race safety</a></p>
</div>

<div class="feature-card">
<h3>Structured Concurrency &amp; Cancellation</h3>
<p><code>Future[T]</code> composes with <code>Map</code>/<code>FlatMap</code>/<code>Zip</code>, and bounds itself: <code>Cancel()</code>, <code>WithTimeout</code>, and <code>Race</code> short-circuit pending stages instead of leaking them.</p>
<pre><code>val bounded = slow
    .WithTimeout(Milliseconds(500))
    .Recover((e) =&gt; 0)</code></pre>
<p><a href="{{ '/features/concurrency/' | relative_url }}">Learn about concurrency</a></p>
</div>

<div class="feature-card">
<h3>A Compiler That Works For You</h3>
<p>Rust/Elm-style framed diagnostics with a caret and a fix. Panics report <code>foo.gala:12</code>, not generated Go. Self-tail-recursive functions become constant-stack loops.</p>
<pre><code>error[GALA-E0035]: bare Go builtin
"len(...)" is not part of GALA's surface
  --&gt; bare_len.gala:5:13
  |
5 |     val n = len(s)
  |             ^^^ use `.Size()`</code></pre>
<p><a href="{{ '/features/compiler-dx/' | relative_url }}">Learn about compiler DX</a></p>
</div>

<div class="feature-card">
<h3>Immutability by Default</h3>
<p><code>val</code> bindings are immutable. Struct fields are immutable. Auto-generated <code>Copy()</code> for safe updates.</p>
<pre><code>struct Config(Host string, Port int)
val updated = config.Copy(Port = 8080)</code></pre>
<p><a href="{{ '/features/immutability/' | relative_url }}">Learn about immutability</a></p>
</div>

<div class="feature-card">
<h3>Monadic Error Handling</h3>
<p><code>Option[T]</code>, <code>Either[A,B]</code>, and <code>Try[T]</code> replace nil checks and <code>if err != nil</code> with composable pipelines.</p>
<pre><code>func loadConfig(path string) Config =
    os.ReadFile(path)
        .FlatMap((b) =&gt; codec.Decode(ToString(b)))
        .GetOrElse(Config(Host = "localhost"))</code></pre>
<p><a href="{{ '/features/error-handling/' | relative_url }}">Learn about error handling</a></p>
</div>

<div class="feature-card">
<h3>Monadic Binding (<code>bind</code> / <code>also</code>)</h3>
<p>Do-notation for any monad. <code>bind</code> flattens <code>FlatMap</code> chains; <code>also</code> marks independent steps that accumulate errors (<code>Validated</code>) or run concurrently (<code>Future</code>).</p>
<pre><code>func processOrder(id int) Try[Receipt] {
    bind o       = fetchOrder(id)
    bind valid   = validateOrder(o)
    bind payment = chargePayment(valid)
    Success(Receipt(o.Id, payment))
}</code></pre>
<p><a href="{{ '/features/monadic-binding/' | relative_url }}">Learn about bind / also</a></p>
</div>

<div class="feature-card">
<h3>Functional Collections</h3>
<p>Immutable <code>List</code>, <code>Array</code>, <code>HashMap</code>, <code>HashSet</code>, <code>TreeSet</code>, <code>TreeMap</code> with <code>Map</code>, <code>Filter</code>, <code>FoldLeft</code>, <code>Collect</code>, and more.</p>
<pre><code>val nums = ArrayOf(1, 2, 3, 4, 5)
val evens = nums.Filter((x) =&gt; x % 2 == 0)
val sum = nums.FoldLeft(0, (acc, x) =&gt; acc + x)</code></pre>
<p><a href="{{ '/features/collections/' | relative_url }}">Learn about collections</a></p>
</div>

<div class="feature-card">
<h3>Zero-Reflection JSON &amp; YAML</h3>
<p>Compile-time <code>StructMeta[T]</code> generates typed serialization with no reflection, no struct tags — for <a href="{{ '/docs/json/' | relative_url }}">JSON</a> and <a href="{{ '/docs/yaml/' | relative_url }}">YAML</a> alike. Builder pattern for <code>Rename</code>, <code>Omit</code>, and naming strategies.</p>
<pre><code>val codec = Codec[Person](SnakeCase())
val jsonStr = codec.Encode(person).Get()
val decoded = codec.Decode(jsonStr)</code></pre>
<p><a href="{{ '/docs/json/' | relative_url }}">Learn about JSON codec</a></p>
</div>

<div class="feature-card">
<h3>Regex Pattern Matching</h3>
<p>Compile-safe regex with extractors that destructure capture groups directly in <code>match</code> expressions. No manual group indexing.</p>
<pre><code>val date = regex.MustCompile(
    "(\\d{4})-(\\d{2})-(\\d{2})")

val shown = input match {
    case date(Array(y, m, d)) =&gt;
        s"$y/$m/$d"
    case _ =&gt; "not a date"
}</code></pre>
<p><a href="{{ '/docs/regex/' | relative_url }}">Learn about regex</a></p>
</div>

<div class="feature-card">
<h3>Full Go Interop</h3>
<p>Use any Go module — standard library or third-party — with no bindings. Types come straight from the Go SDK, and a Go call returning <code>(T, error)</code> is a <code>Try[T]</code>.</p>
<pre><code>import "github.com/google/uuid"

// uuid.Parse returns (UUID, error)
val id = uuid.Parse(raw)
    .Map((u) =&gt; u.String())
    .GetOrElse("invalid")</code></pre>
<p><a href="{{ '/features/go-interop/' | relative_url }}">Learn about Go interop</a></p>
</div>

<div class="feature-card">
<h3>Go Can Call GALA</h3>
<p>Exported shorthand structs and sealed types get <code>NewT</code> constructors that apply GALA's field defaults, plus <code>IsCase()</code> predicates. <code>gala export</code> writes a project as a plain Go module over <code>go.gala.fyi/stdlib</code>, so a Go program needs only <code>go get</code>.</p>
<pre><code>// Go code calling a GALA package
item := pricing.NewLineItem("C-3", 475,
    pricing.WithLineItemQty(2))
fmt.Println(item.Qty.Get()) // 2

d := pricing.NewDiscountPercent()
fmt.Println(d.IsPercent())  // true</code></pre>
<p><a href="{{ '/features/go-interop/#calling-gala-from-go' | relative_url }}">Learn about calling GALA from Go</a></p>
</div>

<div class="feature-card">
<h3>IDE Support with LSP</h3>
<p>GoLand/IntelliJ plugin with syntax highlighting, type-aware dot completion, inlay type hints, and structure view, and a <a href="https://marketplace.visualstudio.com/items?itemName=GALA.gala">VS Code extension</a>. The LSP server adds diagnostics, hover, and go-to-definition — including into Go stdlib and third-party Go module sources.</p>
<img src="{{ '/assets/images/ide/dot-completion.png' | relative_url }}" alt="GALA code completion in IntelliJ" style="max-width: 100%; border: 1px solid #e1e4e8; border-radius: 4px; margin: 0.5rem 0;">
<p><a href="{{ '/features/ide-support/' | relative_url }}">See IDE features</a></p>
</div>

</div>

## Get Started in 3 Steps

### 1. Install

```bash
# Linux and macOS
curl -fsSL https://raw.githubusercontent.com/martianoff/gala/master/tools/install/install.sh | sh
```

```powershell
# Windows (PowerShell)
irm https://raw.githubusercontent.com/martianoff/gala/master/tools/install/install.ps1 | iex
```

The installer verifies the download's SHA-256 and installs `gala` (on Windows it also adds it to your `PATH`; on Linux and macOS it prints the line to add). GALA compiles through Go, so you also need [Go 1.25+](https://go.dev/dl/). Homebrew, Scoop, Nix and manual downloads are covered in [Getting Started]({{ '/getting-started/' | relative_url }}#installation).

### 2. Write

```bash
gala new hello && cd hello
```

Then replace `main.gala` with:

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

### 3. Run

```bash
gala run main.gala
```

`gala new` also writes a `.claude/settings.json` that enables the GALA plugin for Claude Code. For larger projects, GALA has first-class Bazel rules.

See the full [Getting Started guide]({{ '/getting-started/' | relative_url }}) for project setup, Bazel integration, and dependency management.

## Standard Library

GALA ships with a standard library of type-safe data structures and monads, all built on sealed types and functional programming patterns.

### Types

| Type | Description | Documentation |
|------|-------------|---------------|
| `Option[T]` | Optional values — `Some(value)` / `None()` | [Monadic types]({{ '/features/error-handling/' | relative_url }}) |
| `Either[A, B]` | Disjoint union — `Left(a)` / `Right(b)` | [Monadic types]({{ '/features/error-handling/' | relative_url }}) |
| `Try[T]` | Failable computation — `Success(value)` / `Failure(err)` | [Monadic types]({{ '/features/error-handling/' | relative_url }}) |
| `Future[T]` | Async computation with `Map`, `FlatMap`, `Zip`, `Await`, `Cancel`, `WithTimeout` | [Concurrency]({{ '/features/concurrency/' | relative_url }}) |
| `Sendable[F]` | Transparent concurrency-boundary marker — compile-time capture safety | [Concurrency safety]({{ '/features/concurrency-safety/' | relative_url }}) |
| `AsyncCallback[F]` | Weaker marker for functions run later on another goroutine — no captured `var` | [Concurrency safety]({{ '/features/concurrency-safety/#the-weaker-asynccallbackf-boundary' | relative_url }}) |
| `Validated[E, A]` | Accumulating validation — `Valid` / `Invalid`, `Zip2`…`Zip10` | [Monadic binding]({{ '/features/monadic-binding/' | relative_url }}) |
| `Tuple[A, B]` | Tuples with `(a, b)` syntax and destructuring, up to `Tuple10` | [Language spec]({{ '/features/pattern-matching/' | relative_url }}) |
| `Codec[T]` | Zero-reflection JSON codec — `Encode`, `Decode`, `Rename`, `Omit`, pattern matching | [JSON codec]({{ '/docs/json/' | relative_url }}) |
| `Regex` | Regular expressions with `Unapply` for pattern matching | [Regex]({{ '/docs/regex/' | relative_url }}) |
| `IO[T]` | Lazy composable effects — `Of`, `Suspend`, `Map`, `FlatMap` | [IO effect]({{ '/docs/io/' | relative_url }}) |

### Collections

| Type | Kind | Key Operations | Best for |
|------|------|----------------|----------|
| `List[T]` | Immutable | O(1) prepend, O(n) index | Recursive processing |
| `Array[T]` | Immutable | O(1) random access | General-purpose sequences |
| `HashMap[K,V]` | Immutable | O(1) lookup | Key-value storage |
| `HashSet[T]` | Immutable | O(1) membership | Unique element collections |
| `TreeSet[T]` | Immutable | O(log n) sorted ops | Ordered unique elements |
| `TreeMap[K,V]` | Immutable | O(log n) sorted ops | Sorted key-value storage |

All collections support `Map`, `Filter`, `FoldLeft`, `ForEach`, `Exists`, `Find`, `Collect`, `MkString`, `Sorted`, and more. Mutable variants are available in `collection_mutable` for performance-sensitive code. See the [collections documentation]({{ '/features/collections/' | relative_url }}) for details.

## Documentation

| Document | Description |
|----------|-------------|
| [Language Reference]({{ '/docs/language-reference/' | relative_url }}) | Complete reference for GALA syntax and semantics |
| [All Documentation]({{ '/docs/' | relative_url }}) | Documentation hub — every guide and standard-library page |
| [Getting Started]({{ '/getting-started/' | relative_url }}) | Installation, project setup, and first program |
| [GALA vs Go]({{ '/vs-go/' | relative_url }}) | Side-by-side comparison with idiomatic Go |
| [Performance]({{ '/performance/' | relative_url }}) | Measured build time, compiler memory and Go cache size, from the release notes |
| [Sealed Types]({{ '/features/sealed-types/' | relative_url }}) | Algebraic data types and closed hierarchies |
| [Pattern Matching]({{ '/features/pattern-matching/' | relative_url }}) | Exhaustive matching, destructuring, and guards |
| [Immutability]({{ '/features/immutability/' | relative_url }}) | `val`, immutable structs, and `Copy()` |
| [Error Handling]({{ '/features/error-handling/' | relative_url }}) | `Option[T]`, `Either[A,B]`, `Try[T]` monads |
| [Collections]({{ '/features/collections/' | relative_url }}) | Immutable and mutable functional collections |
| [Concurrency]({{ '/features/concurrency/' | relative_url }}) | `Future[T]`, `Promise[T]`, `ExecutionContext`, cancellation, timeouts, `Race` |
| [Concurrency Safety]({{ '/features/concurrency-safety/' | relative_url }}) | Compile-time data-race safety — `Shareable`, `Sendable`, GALA-E0037 |
| [Compiler DX]({{ '/features/compiler-dx/' | relative_url }}) | Framed diagnostics, GALA-source stack traces, guaranteed TCO, `use` |
| [Subprocess]({{ '/docs/subprocess/' | relative_url }}) | Spawn and drive child processes, with Future-returning async methods |
| [JSON Codec]({{ '/docs/json/' | relative_url }}) | Zero-reflection JSON serialization with `Codec[T]` |
| [YAML Codec]({{ '/docs/yaml/' | relative_url }}) | Zero-reflection YAML serialization with the same builder API |
| [Regex]({{ '/docs/regex/' | relative_url }}) | Pattern matching with regex extractors |
| [IO Effect]({{ '/docs/io/' | relative_url }}) | Lazy, composable side effects |
| [Go Interop]({{ '/features/go-interop/' | relative_url }}) | Using Go libraries from GALA, and GALA packages from Go |
| [Playground]({{ '/playground/' | relative_url }}) | Try GALA in your browser — no install needed |

### Showcase Projects

| Project | Description |
|---------|-------------|
| [GALA TUI](https://github.com/martianoff/gala-tui) | Flagship. Elm-architecture TUI framework built from scratch in GALA, not a wrapper around a Go TUI library — immutable widgets, differential renderer, async runtime, mouse, themes |
| [GALA Team](https://github.com/martianoff/gala-team) | Multi-agent Claude CLI orchestrator — Team Lead delegates to Engineers and QAs, reviews work, hands you a PR. Its interface is a gala-tui app |
| [GALA Server](https://github.com/martianoff/gala-server) | Immutable HTTP server library with builder-pattern configuration |
| [GALA Playground](https://github.com/martianoff/gala-playground) | Web-based playground — [try it live](https://gala-playground.fly.dev) |
