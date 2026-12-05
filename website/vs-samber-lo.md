---
layout: default
title: "GALA vs samber/lo and samber/mo — Functional Go as a Library or as a Language"
description: "samber/lo and samber/mo bring Lodash-style helpers and Option/Result/Either to Go as libraries. GALA builds the same ideas into a language that compiles to Go. Side-by-side code and an honest look at the trade-offs."
keywords: "samber/lo, samber/mo, lo vs gala, golang lodash, go functional programming library, golang option type, golang either, golang result type, go generics map filter, golang sum types, golang exhaustive pattern matching, samber lo alternative, functional go"
permalink: /vs-samber-lo/
last_modified_at: 2026-12-05
---

<div class="breadcrumb">
  <a href="{{ '/' | relative_url }}">Home</a> &raquo; GALA vs samber/lo and samber/mo
</div>

*The same functional ideas, delivered two ways: as a Go library, or as a language that compiles to Go.*

*Checked on 2026-12-05 against [samber/lo](https://github.com/samber/lo) v1.53.0 and [samber/mo](https://github.com/samber/mo) v1.17.0. Every Go snippet on this page compiles against those versions. If something here is out of date, please [open an issue](https://github.com/martianoff/gala/issues).*

# GALA vs samber/lo and samber/mo

[samber/lo](https://github.com/samber/lo) is one of the most popular Go libraries there is: over 21,000 stars and several hundred generic helpers (`Map`, `Filter`, `GroupBy`, `Uniq`, `Chunk`, …) in the style of JavaScript's Lodash. Its sibling [samber/mo](https://github.com/samber/mo) adds `Option`, `Result`, `Either`, `Future`, `IO` and `Task`. Both are MIT-licensed, well tested and actively maintained, and they are the default answer to "how do I write functional-style Go?".

GALA starts from the same demand and answers it differently: instead of a library on top of Go, it is a language that compiles to Go. Collection methods, `Option`/`Either`/`Try`, sum types and exhaustive pattern matching are part of the language and its standard library, and the output is ordinary Go that uses the same runtime and the same modules.

This page is not a case against lo or mo. They do about as much as a Go library can. The interesting question is what a library *can't* do, because of the rules of the language it lives in, and whether those limits matter for your code.

---

## At a glance

| | GALA | samber/lo + samber/mo |
|---|---|---|
| What it is | A language that compiles to Go | Go libraries |
| Adoption | A `.gala` file in your Go module and a compile step | `go get`, use it in one function |
| Collection helpers | Methods on immutable `Array`/`List`/`HashMap` (`xs.Map(f)`) | Free functions over Go slices and maps (`lo.Map(xs, f)`) |
| Lambdas | `(u) => u.Name` or `_.Name`; types inferred | Go `func` literals with full parameter and result types |
| Index parameter | Not passed; `ZipWithIndex` when you want it | `Map`, `Filter`, `Reduce`, `ForEach` callbacks take `(item, index)` |
| `Option`/`Either` methods that change the type | Methods: `opt.Map((s) => s.Size())` | Package-level functions (`option.Map[I, O]`): Go methods can't declare type parameters |
| Getting a value out | `match` with `Some`/`None` cases, checked for exhaustiveness | `Get() (T, bool)`, `OrElse`, `MustGet` (panics) |
| Sum types | `sealed type` with named cases | Not expressible in Go; `mo.Either3`–`Either5` cover up to five positional types |
| Exhaustive matching | Yes: a missing case is a compile error | No |
| `(T, error)` results | A Go call returning `(T, error)` is a `Try[T]` | `mo.TupleToResult(f())`, `lo.Must(f())` |
| Tooling | GALA LSP, GoLand/IntelliJ plugin, VS Code extension; generated Go works with Go's tools | Everything Go has: gopls, `go vet`, linters, debuggers |
| License | Apache 2.0 | MIT |

---

## 1. Lambdas, and the index you didn't ask for

The everyday case: keep the active adults, take their names, join them.

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>val names = users
    .Filter((u) =&gt; u.Active &amp;&amp; u.Age &gt;= 18)
    .Map(_.Name)
    .MkString(", ")</code></pre>
</div>
<div>
<p><strong>Go + lo</strong></p>
<pre><code>names := strings.Join(lo.Map(
    lo.Filter(users, func(u User, _ int) bool {
        return u.Active &amp;&amp; u.Age &gt;= 18
    }),
    func(u User, _ int) string { return u.Name },
), ", ")</code></pre>
</div>
</div>

Two things make the Go side longer, and neither is lo's fault:

- **Go has no short lambda syntax.** Every callback is a full `func` literal with its parameter and result types written out, a `return`, and braces. Go's type inference fills in the type arguments of `lo.Map` itself, but not the parameter types of the function literal you pass to it.
- **The index parameter.** lo's core slice helpers (`Map`, `Filter`, `Reduce`, `ForEach`, `FlatMap`, `FilterMap`) pass `(item, index)` to the callback, so one API serves both the indexed and the plain case. When you don't need the index you still write `_ int`. (Not all of lo does this: `GroupBy`, `Find`, `SumBy` and the `iter.Seq` helpers in `lo/it` take just the item.)

The order of the code differs too. lo's helpers are free functions, so a pipeline reads inside-out, or gets split into intermediate variables. GALA's collections have the operations as methods, so it reads top to bottom.

## 2. Methods can't be generic in Go

That last point isn't a style choice. **Go does not allow a method to declare its own type parameters.** `func (o Option[T]) Map[U any](f func(T) U) Option[U]` is not valid Go. It is the single rule that shapes both libraries:

- lo's operations are free functions over `[]T`, because a slice method `Map[U]` can't be written.
- mo's `Option[T].Map` exists, but it maps `T` to `T`: its signature is `Map(mapper func(value T) (T, bool)) Option[T]`. To turn an `Option[string]` into an `Option[int]` you use the package-level, curried `option.Map` / `option.FlatMap` from `github.com/samber/mo/option` (and `option.Pipe1`…`Pipe10` to chain several).

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>func parsePort(raw Option[string]) Option[int] =
    raw.FlatMap((s) =&gt; strconv.Atoi(s).ToOption())</code></pre>
</div>
<div>
<p><strong>Go + mo</strong></p>
<pre><code>func parsePort(raw mo.Option[string]) mo.Option[int] {
    return option.FlatMap(func(s string) mo.Option[int] {
        n, err := strconv.Atoi(s)
        if err != nil {
            return mo.None[int]()
        }
        return mo.Some(n)
    })(raw)
}</code></pre>
</div>
</div>

GALA's `Option[T]` declares `Map[U]` and `FlatMap[U]` as methods, and so do `Array`, `List`, `Either` and `Try`. The transpiler lowers them to Go that compiles. The `mo.None[int]()` on the Go side is another inference limit: Go infers type arguments from a call's arguments, never from the result type it is assigned to, so `var x mo.Option[int] = mo.None()` does not compile. In GALA, `None()` takes its type from the context.

Note also `strconv.Atoi(s)` on the GALA side: a Go function that returns `(T, error)` is a `Try[T]` when called from GALA, so `.ToOption()` drops the error. No wrapper is needed (more in section 5 below).

## 3. Option, without exhaustiveness

mo's `Option[T]` is a struct holding a value and a presence flag. It gives you every safe way to read it (`Get() (T, bool)`, `OrElse`, `OrEmpty`, `ForEach`) and one unsafe way, `MustGet()`, which panics on `None`. Nothing in Go's type system can make you check before you read: `mo.None[int]().MustGet()` compiles.

GALA's `Option[T]` is a sealed type with two cases, `Some` and `None`, and you take it apart with `match`:

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>func describe(o Option[int]) string = o match {
    case Some(v) =&gt; s"got $v"
    case None()  =&gt; "nothing"
}</code></pre>
</div>
<div>
<p><strong>Go + mo</strong></p>
<pre><code>func describe(o mo.Option[int]) string {
    if v, ok := o.Get(); ok {
        return fmt.Sprintf("got %d", v)
    }
    return "nothing"
}</code></pre>
</div>
</div>

Leave out the `None()` arm and GALA refuses to compile:

```text
error[GALA-E0002]: non-exhaustive match: missing cases: None
```

To be fair about it: GALA's `Option` also has a `Get()` that panics on `None`, for code that has already checked. The difference is that `match` gives you a form the compiler *checks*. mo's `Match` method is a different thing: it takes two callbacks and returns another `Option[T]`, so it transforms an option rather than consuming it.

## 4. Sum types are a language feature

`Option` and `Either` are two fixed shapes. Real domains need their own: a payment is a card, a bank transfer or cash; a request is pending, done or failed. That needs a **sum type**, a closed set of named variants, and the compiler checking that every `match` handles all of them. No Go library can add one, because Go has no way to declare a closed set of types.

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>sealed type Payment {
    case Card(Last4 string)
    case Transfer(IBAN string)
    case Cash()
}

func label(p Payment) string = p match {
    case Card(last4)    =&gt; s"card *$last4"
    case Transfer(iban) =&gt; s"transfer $iban"
    case Cash()         =&gt; "cash"
}</code></pre>
</div>
<div>
<p><strong>Go</strong></p>
<pre><code>type Payment interface{ isPayment() }
type Card struct{ Last4 string }
type Transfer struct{ IBAN string }
type Cash struct{}
func (Card) isPayment()     {}
func (Transfer) isPayment() {}
func (Cash) isPayment()     {}

func label(p Payment) string {
    switch p := p.(type) {
    case Card:
        return "card *" + p.Last4
    case Transfer:
        return "transfer " + p.IBAN
    }
    return "" // Cash forgotten: still compiles
}</code></pre>
</div>
</div>

The Go version is the usual idiom: a marker-method interface and a type switch. It works, but the compiler doesn't check the type switch for exhaustiveness, so adding a fourth payment method means finding every switch by hand. (Linters can help from outside the compiler: `gochecksumtype` checks type switches over interfaces you annotate as sum types, and `exhaustive` checks switches over enum constants.) mo's closest tool is `Either3`, `Either4` and `Either5`: a union of up to five types, read by position with `Arg1()`, `Arg2()`, `IsArg3()` and so on. That is useful for an ad-hoc "one of these", but the variants have no names and the reads aren't checked.

In GALA, dropping the `Cash()` arm is the same compile error as above: `missing cases: Cash`.

## 5. Go functions that return `(T, error)`

lo and mo both have helpers for Go's `(value, error)` pair: `lo.Must` panics on the error, and `mo.TupleToResult` (or `mo.Try`) turns it into a `Result[T]`.

<div class="comparison">
<div>
<p><strong>GALA</strong></p>
<pre><code>func port(raw string) int =
    strconv.Atoi(raw).GetOrElse(8080)</code></pre>
</div>
<div>
<p><strong>Go + mo</strong></p>
<pre><code>func port(raw string) int {
    return mo.TupleToResult(strconv.Atoi(raw)).OrElse(8080)
}</code></pre>
</div>
</div>

Here the two are close. The difference is that in GALA the conversion is the language's rule for every Go call, not a wrapper you remember to apply: `strconv.Atoi(raw)` *is* a `Try[int]`, with `Map`, `FlatMap`, `Recover` and `match` on it, and using it where an `int` is expected is a compile error rather than an ignored error. Several fallible steps in a row compose with [`bind`/`also`]({{ '/features/monadic-binding/' | relative_url }}) instead of nested callbacks.

## 6. Immutability

lo's functions don't modify their input (the in-place variants live in `lo/mutable`), but the slices and maps they return are ordinary Go values that any later code can change. GALA's `Array`, `List`, `HashMap` and `HashSet` are persistent immutable collections, struct fields are immutable by default, and updates are copies (`user.Copy(Age = 31)`). If your goal is "data that doesn't change under me", that is a property a language can promise and a library can only encourage.

---

## The whole example as one program

The GALA side of this page as a complete program; save it as `main.gala` and run it with `gala run main.gala`.

```gala
package main

import (
    "strconv"

    . "martianoff/gala/collection_immutable"
)

struct User(Name string, Age int, Active bool)

struct Order(Customer string, Amount float64)

func adultNames(users Array[User]) string =
    users
        .Filter((u) => u.Active && u.Age >= 18)
        .Map(_.Name)
        .MkString(", ")

// Total per customer: lo.GroupBy + lo.MapValues + lo.SumBy in Go.
func totals(orders Array[Order]) map[string]float64 =
    orders.GroupMapReduce(_.Customer, _.Amount, (a, b) => a + b)

func parsePort(raw Option[string]) Option[int] =
    raw.FlatMap((s) => strconv.Atoi(s).ToOption())

func describe(o Option[int]) string = o match {
    case Some(v) => s"got $v"
    case None()  => "nothing"
}

func port(raw string) int = strconv.Atoi(raw).GetOrElse(8080)

sealed type Payment {
    case Card(Last4 string)
    case Transfer(IBAN string)
    case Cash()
}

func label(p Payment) string = p match {
    case Card(last4)    => s"card *$last4"
    case Transfer(iban) => s"transfer $iban"
    case Cash()         => "cash"
}

func main() {
    val users = ArrayOf(User("Ann", 30, true), User("Bob", 15, true), User("Cy", 40, false))
    Println(adultNames(users))                                              // Ann
    Println(totals(ArrayOf(Order("a", 1), Order("a", 2), Order("b", 5))))   // map[a:3 b:5]
    Println(parsePort(Some("8080")), parsePort(Some("x")))                  // Some(8080) None()
    Println(describe(Some(3)), describe(None()))                            // got 3 nothing
    Println(port("x"), port("90"))                                          // 8080 90
    Println(label(Card("1234")), label(Cash()))                             // card *1234 cash
}
```

---

## When to pick lo/mo instead

The honest case for staying with the libraries is strong:

- **You want it in an existing Go codebase today, with no new tooling.** lo is a `go get` away, works one function at a time, and touches nothing else. GALA can live in the same module as your Go code ([Add GALA to a Go repository]({{ '/docs/add-gala-to-go-repo/' | relative_url }})), but it is still a second language with its own compiler step.
- **Your team writes Go and wants to keep writing Go.** Reviewers, onboarding, hiring, Stack Overflow answers: all of it is Go. That is worth a lot, and a few `_ int` parameters are a small price for it.
- **You need a helper GALA's standard library doesn't have.** lo has several hundred functions, including `lo/parallel` for concurrent maps, `lo/it` for `iter.Seq`, and many string, map, channel and time helpers. GALA's collections cover the common operations, not lo's whole catalogue.
- **You work on plain Go slices and maps end to end.** lo operates on `[]T` and `map[K]V` directly. GALA's immutable collections are persistent data structures; at a Go boundary you convert (`ArrayFromSlice`, `ToGoSlice`), which copies.
- **Mature tooling matters most.** gopls, `go vet`, staticcheck, delve and every Go linter work on lo code as on any Go code. GALA has its own LSP, a GoLand/IntelliJ plugin and a VS Code extension, and the generated Go works with Go's tools, but it is a younger toolchain.

GALA is the better fit when the limits in sections 1–4 are what you keep running into: when you want sum types and a compiler that checks every `match`, `Option` and `Try` as the normal way to model absence and failure rather than an add-on, and pipelines that read top to bottom.

---

## Try GALA

**[Run GALA in your browser](https://gala-playground.fly.dev)** (no install), or read [GALA vs Go]({{ '/vs-go/' | relative_url }}) for more side-by-side code, [Pattern Matching]({{ '/features/pattern-matching/' | relative_url }}) and [Sealed Types]({{ '/features/sealed-types/' | relative_url }}) for the features lo and mo can't provide, and [Monadic Binding]({{ '/features/monadic-binding/' | relative_url }}) for composing `Option`/`Try`/`Either` with `bind`/`also`.
