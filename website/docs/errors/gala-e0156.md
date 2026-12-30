---
layout: default
title: "GALA-E0156 — A Value of One Type Where Another Is Expected"
description: "GALA-E0156 fires when a lambda returns one generic type and its parameter declares another, such as an Option returned to Array.FlatMap. Return the declared type, or call Collect."
keywords: "gala-e0156, gala type mismatch, gala flatmap option, gala lambda wrong return type, gala does not match inferred type, gala array collect"
permalink: /docs/errors/gala-e0156/
last_modified_at: 2026-12-29
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0156</p>

# GALA-E0156 — A value of one type where another is expected

**When it fires.** A lambda passed to a GALA function or method returns a
value of one generic GALA type, and the parameter it fills is declared to
return another: `Array.FlatMap` takes a `func(T) Array[U]`, and the lambda
returns an `Option[int]`. No choice of `U` makes the two agree.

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
error[GALA-E0156]: this lambda returns an Option[int], but FlatMap takes a function returning a collection_immutable.Array[U] here
  --> main.gala:7:31
  |
7 |     Println(xs.FlatMap((x) => if (x > 1) Some(x * 10) else None[int]()))
  |                               ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ return a collection_immutable.Array[U] from the lambda, or c…
  |
  = hint: return a collection_immutable.Array[U] from the lambda, or call Collect, which takes a function returning an Option[U]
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

**Rationale.** Such code used to pass GALA and fail `go build` with "type
func(x int) std.Option[int] ... does not match inferred type func(int)
collection_immutable.Array[int]" against the generated code.

**Where it stands down.** A false positive rejects a correct program, so the
check compares only two types it knows for certain, by their constructors
(`Array`, `Option`). It says nothing about two instances of one type
(`Array[int]` and `Array[string]`), interfaces, aliases, Go types, or a
function passed by name. Go still checks those.

---

## Related

- [GALA-E0149](/docs/errors/gala-e0149/), a value of a concrete type where a type parameter is expected
- [All GALA error codes](/docs/errors/)
