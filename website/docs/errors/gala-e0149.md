---
layout: default
title: "GALA-E0149 — Value of Its Own Type Where a Type Parameter Is Expected"
description: "GALA-E0149 fires when a generic declaration writes a value of a concrete type (an int, an Option[int]) where its type parameter, or a non-interface type built from one, is expected. Go assigns a type parameter no value of a named type."
keywords: "gala-e0149, gala cannot use value as T, gala type parameter value, gala generic return concrete type, gala typed value type parameter"
permalink: /docs/errors/gala-e0149/
last_modified_at: 2026-12-12
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0149</p>

# GALA-E0149 — Value of its own type where a type parameter is expected

**When it fires.** Inside a generic declaration, a value of a concrete
type fills a slot whose type is one of the declaration's type parameters
(`T`), or a type built from one that is not an interface (`Option[T]`,
`func(int) T`). The slot can be the declaration's result, an annotated val,
a lambda's result, or an argument.

Go assigns a type parameter no value of a named type: `someInt()` is an
`int`, and `T` may be any type, so Go rejects it even under `[T int]`.
A type built from `T` is identical to no type that does not name `T`, so an
`Option[int]` is no `Option[T]` either. An untyped constant there is
GALA-E0091's.

A field's or parameter's default that generic code leaves out is such a slot
too: `P[T](z)` in `func mk[T any]` leaves out `Y T = someInt()` of `struct
P[T any]`. The default is valid where the type argument is `int`, so the
error is reported at the construction or call that leaves it out, and passing
the value there fixes it.

**Minimal repro.**

```gala
package main

func someInt() int = 7

func pick[T any](z T) T = someInt()

func main() {
    Println(pick(1))
}
```

**Error output.**

```
error[GALA-E0149]: someInt() is an int, which cannot be T, the type expected here: Go assigns a type parameter no value of a type of its own
  --> main.gala:5:27
  |
5 | func pick[T any](z T) T = someInt()
  |                           ^^^^^^^^^ build the value where T is known, or take it as a parameter…
  |
  = hint: build the value where T is known, or take it as a parameter of type T
```

**Fix.** Build the value where the type argument is known, and pass it in:

```gala
package main

func someInt() int = 7

func pick[T any](z T, fallback T) T = fallback

func main() {
    Println(pick(1, someInt()))
}
```

Or return the concrete type, when the result does not depend on `T`:

```gala
package main

func someInt() int = 7

func pick[T any](z T) int = someInt()

func main() {
    Println(pick(1))
}
```

**Rationale.** A generic declaration is compiled once for every type
argument, so each value it writes where `T` is expected has to be a `T` for
all of them. A value of one concrete type is a `T` only when the type
argument happens to be that type. GALA reports the value instead of leaving
`go build` to reject the generated code.

---

## Related

- [GALA-E0091](/docs/errors/gala-e0091/), an untyped constant its type cannot hold
- [Type inference](/features/type-inference/)
- [All GALA error codes](/docs/errors/)
