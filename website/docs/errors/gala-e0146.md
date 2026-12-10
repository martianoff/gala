---
layout: default
title: "GALA-E0146 — Method Type Argument Other Than Its Receiver's"
description: "GALA-E0146 fires when a call of a generic method writes, for a type parameter the method names like its receiver's, a type argument other than the receiver's. Write the receiver's type argument or none, or give the method's type parameter a name of its own."
keywords: "gala-e0146, gala generic method type parameter, gala method type argument receiver, gala got 2 type arguments but want 1"
permalink: /docs/errors/gala-e0146/
last_modified_at: 2026-12-10
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0146</p>

# GALA-E0146 — Method type argument other than its receiver's

**When it fires.** A generic method declares a type parameter with the name
of one of its receiver's (`func (b Box[T]) Fold[T any](...)`), and a call
writes, for that type parameter, a type argument other than the one the
receiver has:

- `Box(3).Fold[float64](...)`, where the receiver is a `Box[int]`;
- a method value, `Box(3).Fold[float64]`, the same way.

The method's `T` is the receiver's `T`: there is one type parameter, which
the receiver already gives. Writing the receiver's type argument
(`Box(3).Fold[int](...)`), or none, is allowed.

**Minimal repro.**

```gala
package main

struct Box[T any](V T)

func (b Box[T]) Fold[T any](zero T, f func(T) T) T = f(b.V)

func main() {
    Println(Box(3).Fold[float64](0, (n) => n * 2))
}
```

**Error output.**

```
error[GALA-E0146]: Fold's type parameter T is its receiver's, which is int here, but the call writes float64 for it
  --> main.gala:8:24
  |
8 |     Println(Box(3).Fold[float64](0, (n) => n * 2))
  |                        ^ write int, or leave the type arguments out
  |
  = hint: write int, or leave the type arguments out; to let the method take another type, give its type parameter a name of its own
```

**Fix.** Write the receiver's type argument, or none. For a method that
should take a type of its own, give its type parameter a name of its own:

```gala
package main

struct Box[T any](V T)

func (b Box[T]) Fold[R any](zero R, f func(T) R) R = f(b.V)

func main() {
    Println(Box(3).Fold[float64](0, (n) => float64(n) * 1.5))
}
```

**Rationale.** A generic method lowers to a Go function that takes the
receiver's type parameters and its own; one named like the receiver's is
declared once. A call writing another type argument for it asked Go for two
type arguments where the function has one ("got 2 type arguments but want
1"), so such code used to pass every GALA check and fail in `go build`. GALA
reports it at the type arguments instead.

---

## Related

- [Methods and generic methods](/docs/language-reference/)
- [All GALA error codes](/docs/errors/)
