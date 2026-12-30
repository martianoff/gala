---
layout: default
title: "GALA-E0156 — A Value of One Type Where Another Is Expected"
description: "GALA-E0156 fires when a value of one type fills a place declared with another, such as an Option[int] for an int, or a lambda returning an Option to Array.FlatMap."
keywords: "gala-e0156, gala type mismatch, gala expected int found Option, gala flatmap option, gala lambda wrong return type, gala does not match inferred type, gala array collect"
permalink: /docs/errors/gala-e0156/
last_modified_at: 2026-12-29
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0156</p>

# GALA-E0156 — A value of one type where another is expected

**When it fires.** A value's type is known for certain, the place it fills is
declared with another type, and Go takes neither for the other: an
`Option[int]` where an `int` is declared, a struct `P` where a `string` is. The
places are:

- a `val` or `var` with a written type, and an assignment to a variable;
- the result of a function or lambda: an expression body, a `return`, or a
  branch or arm that gives it;
- an argument of a GALA function or method;
- a field of a struct or sealed case constructed by a call (`P(X = v)`).

It also fires for a lambda passed to a function or method whose parameter
declares another generic type as the result: `Array.FlatMap` takes a
`func(T) Array[U]`, and the lambda returns an `Option[int]`. No choice of `U`
makes the two agree.

An untyped constant of the wrong kind (`val a int = "s"`) is
[GALA-E0091](/docs/errors/gala-e0091/).

**Minimal repro.**

```gala
package main

import . "martianoff/gala/collection_immutable"

func main() {
    val xs = ArrayOf(1, 2, 3)
    Println(xs.FlatMap((x) => if (x > 1) Some(x * 10) else None[int]()))
}
```

**Error output.**

```
error[GALA-E0156]: this lambda returns an Option[int], but FlatMap takes a function returning an Array[U] here
  --> main.gala:7:31
  |
7 |     Println(xs.FlatMap((x) => if (x > 1) Some(x * 10) else None[int]()))
  |                               ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ return an Array[U] from the lambda, or call Collect, which t…
  |
  = hint: return an Array[U] from the lambda, or call Collect, which takes a function returning an Option[U]
```

**Fix.** Return the declared type from the lambda, or call a method that takes
the lambda as it is. `Collect` keeps the values of the `Option`s that hold
one:

```gala
package main

import . "martianoff/gala/collection_immutable"

func main() {
    val xs = ArrayOf(1, 2, 3)
    Println(xs.Collect((x) => if (x > 1) Some(x * 10) else None[int]()))
}
```

For a value of the wrong type, give one of the declared type, or change the
declaration:

```gala
package main

func half(n int) Option[int] = if (n % 2 == 0) Some(n / 2) else None()

func main() {
    val h int = half(4).GetOrElse(0)
    Println(h)
}
```

**Rationale.** Such code used to pass GALA and fail `go build`, with an error
that names the generated Go: "cannot use std.Some[int]{}.Apply(1) (value of
struct type std.Option[int]) as int value", or "type func(x int)
std.Option[int] ... does not match inferred type func(int)
collection_immutable.Array[int]".

**Where it stands down.** A false positive rejects a correct program, so the
check compares only predeclared types (`int`, `string`) and GALA structs and
sealed types, and only when both types are certain. It says nothing about:

- a value whose type inference may have guessed, such as the result of an
  arithmetic expression, or an argument of a function's tail call of itself;
- interfaces, type parameters, aliases, opaque types and Go named types;
- two instances of one type (`Array[int]` and `Array[string]`);
- a value GALA converts: one passed by name, a Go call's `Try`, an
  `Immutable`.

Go still checks those.

---

## Related

- [GALA-E0091](/docs/errors/gala-e0091/), an untyped constant its type cannot hold
- [GALA-E0149](/docs/errors/gala-e0149/), a value of a concrete type where a type parameter is expected
- [All GALA error codes](/docs/errors/)
