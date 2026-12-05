---
layout: default
title: "GALA vs fp-go — Functional Programming in Go: Library or Language?"
description: "IBM's fp-go brings Option, Either, Result, IO and Reader to plain Go as a library. GALA builds the same ideas into a language that compiles to Go. A side-by-side look at pipelines, type inference, sum types and exhaustive matching, and when fp-go is the better choice."
keywords: "gala vs fp-go, fp-go alternative, ibm fp-go, functional programming in go, golang functional programming library, golang option type, golang either result, golang monads, fp-ts for go, golang pipe flow, golang sum types, golang pattern matching"
permalink: /vs-fp-go/
last_modified_at: 2026-12-05
---

<div class="breadcrumb">
  <a href="{{ '/' | relative_url }}">Home</a> &raquo; GALA vs fp-go
</div>

*The same goal from two directions: a library that works inside Go, and a language that compiles to it.*

*Checked on 2026-12-05 against [fp-go v2.13.4](https://pkg.go.dev/github.com/IBM/fp-go/v2), the current major version (v1 is `github.com/IBM/fp-go`, v2 is `github.com/IBM/fp-go/v2` and needs Go 1.24+). Every Go snippet below was compiled against that release. If something here is out of date, please [open an issue](https://github.com/martianoff/gala/issues).*

# GALA vs fp-go

[fp-go](https://github.com/IBM/fp-go) is IBM's functional programming library for Go, modelled on TypeScript's [fp-ts](https://gcanti.github.io/fp-ts/). It gives plain Go code `Option`, `Either`, `Result`, `IO`, `Reader`, `State`, optics and a long list of combinators, all with generics. It is well documented, Apache-2.0 licensed and actively released.

GALA wants the same things: no nil for absent values, errors as values you compose, small functions in a pipeline. It gets there differently. GALA is a language that compiles to Go, so `Option`, `Try`, sealed types and `match` are syntax with compiler checks behind them, not types from an imported package.

Neither approach is better in general. fp-go asks nothing of your toolchain and pays for that in notation. GALA's notation is shorter and its checks are stricter, and it costs you a compiler step. This page shows where that trade lands in real code.

---

## At a glance

| | GALA | fp-go (v2) |
|---|---|---|
| What it is | A language that compiles to Go | A Go library |
| Toolchain | `gala` CLI or Bazel rules, then the Go compiler | `go get`, Go 1.24+ |
| Adopting it | New `.gala` files, in a GALA project or [beside existing Go]({{ '/docs/add-gala-to-go-repo/' | relative_url }}) | Any Go file, one function at a time |
| `Option` / `Either` / errors | `Option`, `Either`, `Try`, with methods | `Option`, `Either`, `Result` structs plus package functions |
| Composition | Method chains: `.Map(...).GetOrElse(...)` | `Pipe1`…`Pipe20`, `Flow1`…`Flow20` |
| Lambdas | `(n) => n * 2`, parameter types inferred | Go `func` literals with full signatures |
| Your own sum types | `sealed type` | Not available (Go has none) |
| Exhaustive matching | Compile error when a case is missing | Not checked (`Fold` covers the two cases of `Option`/`Either`) |
| Do-notation | `bind` / `also` | `Do` / `Bind` / `Let` with setter functions |
| Breadth of FP vocabulary | `Option`/`Either`/`Try`/`Future`/`IO`, `Validated`, immutable collections | Much wider: `Reader`, `State`, `IOEither`, `ReaderIOResult`, `Effect`, lenses and prisms, monoids, retry, circuit breaker |
| License | Apache 2.0 | Apache 2.0 |

---

## 1. Pipelines: arity-numbered functions vs method chains

Go does not allow type parameters on methods, so a library can't give `Option[A]` a `Map` method that returns `Option[B]`. fp-go's `Option` and `Either` are structs, and operations such as `Map`, `Chain` and `GetOrElse` are package-level functions. You compose them with `function.Pipe2`, `Pipe3`, …, where the number is how many functions follow the input.

Here is one pipeline in both: parse a string, keep it only if it is positive, double it, and fall back to `0`.

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>import "strconv"

func doubled(s string) int =
    strconv.Atoi(s)
        .Filter((n) =&gt; n &gt; 0)
        .Map((n) =&gt; n * 2)
        .GetOrElse(0)</code></pre>
</div>
<div>
<p><strong>Go + fp-go</strong></p>
<pre><code>import (
    "fmt"
    "strconv"

    F "github.com/IBM/fp-go/v2/function"
    R "github.com/IBM/fp-go/v2/result"
)

var parse = R.Eitherize1(strconv.Atoi)

func doubled(s string) int {
    return F.Pipe4(
        s,
        parse,
        R.Chain(R.FromPredicate(
            func(n int) bool { return n &gt; 0 },
            func(n int) error {
                return fmt.Errorf("%d is not positive", n)
            },
        )),
        R.Map(func(n int) int { return n * 2 }),
        R.GetOrElse(func(error) int { return 0 }),
    )
}</code></pre>
</div>
</div>

Three things show up on the fp-go side, and none of them is a flaw in the library. Each one comes from Go:

- **The arity is in the name.** Add a step and `Pipe4` becomes `Pipe5`. fp-go generates the family up to `Pipe20` and `Flow20`.
- **Go functions need an adapter.** `strconv.Atoi` returns `(int, error)`. `R.Eitherize1` turns it into a function returning `Result[int]`, and there is an `EitherizeN` for each arity up to 15. In GALA, a Go call that returns `(T, error)` is already a `Try[T]`, so there is nothing to wrap.
- **Every lambda carries its signature.** Go has no short lambda syntax and does not infer a function literal's parameter types, so `func(n int) int { return n * 2 }` is the shortest form. GALA infers `n` from the method it is passed to.

The fp-go `Pipe`/`Flow` style has a real upside: `Flow4(...)` without the input is a first-class, reusable function, and fp-go's README encourages building pipelines that way. GALA gets the same reuse from an ordinary named function.

---

## 2. Type arguments Go cannot infer

Go infers type arguments from a call's arguments, not from where the result goes. A call with no arguments has nothing to infer from:

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>func positive(n int) Option[int] =
    if (n &gt; 0) Some(n) else None()</code></pre>
</div>
<div>
<p><strong>Go + fp-go</strong></p>
<pre><code>func positive(n int) O.Option[int] {
    if n &gt; 0 {
        return O.Some(n)
    }
    return O.None[int]() // O.None() does not compile:
                         // "cannot infer T"
}</code></pre>
</div>
</div>

fp-go v2 reorders its type parameters so the ones that can't be inferred come first, and that removed most of the explicit instantiations v1 needed. Some stay, wherever a type appears only in the result: `O.None[int]()`, `F.Constant1[error](0)`, `S.Format[int]("%d")`. GALA's inference also runs from the expected type down, so the declared return type `Option[int]` fixes `None()`.

---

## 3. Sum types and exhaustive matching

fp-go gives you a fixed set of two-case types, `Option` and `Either`/`Result`. You take them apart with `Fold`, which takes one function per case:

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>func describe(s string) string =
    strconv.Atoi(s) match {
        case Success(n)   =&gt; s"got $n"
        case Failure(err) =&gt; s"error: ${err.Error()}"
    }</code></pre>
</div>
<div>
<p><strong>Go + fp-go</strong></p>
<pre><code>func describe(s string) string {
    return R.Fold(
        func(err error) string {
            return "error: " + err.Error()
        },
        func(n int) string {
            return fmt.Sprintf("got %d", n)
        },
    )(parse(s))
}</code></pre>
</div>
</div>

For two cases these are equivalent: `Fold` can't forget a case, because it needs both functions. The difference shows up with your own domain types. Go has no sum types, and a library can't add them. You get an interface, a set of structs and a type switch, and nothing tells you when a new variant is missing from a switch. fp-go's own [pattern-matching guide](https://github.com/IBM/fp-go/blob/main/v2/docs/PATTERN_MATCHING.md) is upfront about this: "Go does not check exhaustiveness."

In GALA, a closed set of variants is a `sealed type`, and `match` over it has to cover every case:

```gala
sealed type Payment {
    case Card(Last4 string)
    case Transfer(Iban string)
    case Cash()
}

func label(p Payment) string = p match {
    case Card(last4)    => s"card ending in $last4"
    case Transfer(iban) => s"bank transfer from $iban"
    case Cash()         => "cash"
}
```

Leave out a case and the build fails, at every `match` that needs updating, instead of a `default:` branch catching the new variant at runtime:

<!-- doc-check: error GALA-E0002 -->
```gala
sealed type Payment {
    case Card(Last4 string)
    case Transfer(Iban string)
    case Cash()
}

func label(p Payment) string = p match {
    case Card(last4)    => s"card ending in $last4"
    case Transfer(iban) => s"bank transfer from $iban"
}
```

This is the one difference no library can close. It needs a type checker that knows the set of variants is closed.

---

## 4. Do-notation

Both have do-notation for steps that depend on earlier results, and that surprises people who expect it only in a language. fp-go builds it out of functions: `Do` starts from an empty state struct, and each `Bind` takes a setter that writes the new value into that struct.

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>func sum(x string, y string) Try[int] {
    bind a = strconv.Atoi(x)
    also b = strconv.Atoi(y)
    Success(a + b)
}</code></pre>
</div>
<div>
<p><strong>Go + fp-go</strong></p>
<pre><code>type sums struct{ a, b int }

func sum(x, y string) R.Result[int] {
    return F.Pipe3(
        R.Do(sums{}),
        R.Bind(
            func(a int) func(sums) sums {
                return func(s sums) sums { s.a = a; return s }
            },
            func(sums) R.Result[int] { return parse(x) },
        ),
        R.Bind(
            func(b int) func(sums) sums {
                return func(s sums) sums { s.b = b; return s }
            },
            func(sums) R.Result[int] { return parse(y) },
        ),
        R.Map(func(s sums) int { return s.a + s.b }),
    )
}</code></pre>
</div>
</div>

The fp-go version is a faithful encoding of do-notation, and it composes with everything else in the library. The cost is the state struct and the setter for every step. In GALA, each `bind` is an ordinary immutable local. `also` marks a step as independent of the others in its group. Over `Try` that changes nothing, but over `Validated` it collects every error and over `Future` it runs the steps concurrently (see [Monadic Binding]({{ '/features/monadic-binding/' | relative_url }})).

---

## When fp-go is the better choice

These are real reasons, not consolation prizes:

- **You can't add a compiler.** fp-go is a `go get`. Your build, CI, linters, coverage, debugger and code review stay exactly as they are. GALA adds a compile step and generated Go between your source and the binary, and you debug through that generated Go.
- **You want to adopt one function at a time.** fp-go fits into any existing Go function, so a team can try it in one package without a migration. GALA can live in a Go repo too, but it is still a second language in that repo.
- **You need the wider vocabulary.** fp-go has `Reader`, `State`, `IOEither`, `ReaderIOResult`, an `Effect` type for dependency injection, lenses and prisms, monoids and semigroups, plus retry and circuit-breaker packages built on them. GALA's standard library covers `Option`/`Either`/`Try`/`Future`/`IO`, `Validated`, immutable collections and codecs, and stops short of the full fp-ts hierarchy.
- **Your team already thinks in fp-ts.** fp-go's names and structure follow fp-ts closely, so that knowledge carries over directly.
- **Performance-critical paths.** fp-go v2's `idiomatic` packages run the same combinators over Go's native `(value, bool)` and `(value, error)` tuples, and its README reports 2–10x speedups and zero allocations from that.
- **Your team writes Go.** Everyone who can read Go can read fp-go code. GALA is a new syntax, with a smaller community than a widely used Go library.

## When GALA fits better

- **You want your own sum types with exhaustive matching.** Language support is the only way to get it.
- **The notation is the cost.** If `PipeN`, adapters and full lambda signatures are why FP-style Go doesn't stick on your team, a language removes them instead of wrapping them.
- **New code, or a new service.** GALA earns its compile step most clearly where there is no existing Go to keep consistent with.

---

## Try GALA

**[Run GALA in your browser](https://gala-playground.fly.dev)** — no install — or read [GALA vs Go]({{ '/vs-go/' | relative_url }}) for side-by-side code, [Error Handling]({{ '/features/error-handling/' | relative_url }}) for `Option`/`Either`/`Try`, and [Monadic Binding]({{ '/features/monadic-binding/' | relative_url }}) for `bind`/`also`. To add GALA to an existing Go codebase, see [Add GALA to a Go repo]({{ '/docs/add-gala-to-go-repo/' | relative_url }}).
