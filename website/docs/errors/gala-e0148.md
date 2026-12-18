---
layout: default
title: "GALA-E0148 — Package Type Hidden by a Type Parameter"
description: "GALA-E0148 fires when the generated Go would have to write one of the package's types inside a generic declaration whose type parameter has the same name, as a lambda's parameter or an inferred type argument. Rename the type parameter."
keywords: "gala-e0148, gala type parameter shadows type, gala hidden type, gala generic type parameter name clash, gala lambda parameter type"
permalink: /docs/errors/gala-e0148/
last_modified_at: 2026-12-12
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0148</p>

# GALA-E0148 — Package type hidden by a type parameter

**When it fires.** A generic declaration has a type parameter with the same
name as one of the package's own types (`func call[T any]` in a package that
declares `struct T`). Inside the declaration, the code reads a value of the
package's type through something declared at package scope, such as a
struct field (`struct Box(R T)`), an alias (`type Ref *T`), or a function's
or method's signature (`func mk() *T`). The generated Go would then have to
write that type: as a lambda's parameter, as a type argument GALA infers
(`Some(b.R)`), or as the result of the thunk a value passed for a by-name
parameter is wrapped in (`lazy(mk())` for `func lazy(g func() *T)`).

Inside the declaration, Go reads the bare name `T` as the type parameter,
and it has no other way to name the package's `T` there. Calling the value,
reading its fields and calling its methods all work, because none of them
write the type.

**Minimal repro.**

```gala
package main

struct T(V int)

struct Box(R T)

func with[A any](a A, f func(A) int) int = f(a)

func call[T any](b Box, x T) int = with(b.R, (v) => v.V + 1)

func main() {
    Println(call(Box(R = T(V = 5)), "a"))
}
```

**Error output.**

```
error[GALA-E0148]: the generated Go would have to write the package's type `T` here, where the type parameter `T` hides it
  --> main.gala:9:41
  |
9 | func call[T any](b Box, x T) int = with(b.R, (v) => v.V + 1)
  |                                         ^ rename the type parameter `T`
  |
  = hint: rename the type parameter `T`
```

**Fix.** Rename the type parameter, so the package's type keeps its name
inside the declaration:

```gala
package main

struct T(V int)

struct Box(R T)

func with[A any](a A, f func(A) int) int = f(a)

func call[X any](b Box, x X) int = with(b.R, (v) => v.V + 1)

func main() {
    Println(call(Box(R = T(V = 5)), "a"))
}
```

**Rationale.** A type parameter hides every outer name it shares, in Go as
in GALA. GALA still knows which type a package-scope declaration means, so
it can type the value and check calls on it. Go code can only spell the
type by its bare name, which inside the declaration means the type
parameter. GALA reports the place instead of writing the wrong type there
and leaving `go build` to reject it.

---

## Related

- [Type inference](/features/type-inference/)
- [All GALA error codes](/docs/errors/)
