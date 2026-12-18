---
layout: default
title: "GALA-E0150 — var Written Immutable[T]"
description: "GALA-E0150 fires when a var — local, package-level or a struct field — is declared with the type Immutable[T] or an alias of it. A var can change and an Immutable[T] cannot: use val, or a var of the plain type."
keywords: "gala-e0150, gala var immutable, gala var cannot be written immutable, gala immutable var field, gala val vs var immutable"
permalink: /docs/errors/gala-e0150/
last_modified_at: 2026-12-17
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0150</p>

# GALA-E0150 — `var` written `Immutable[T]`

**When it fires.** A `var` is declared with the type `Immutable[T]`, or an
alias of it:

- a local or package-level `var` (`var total Immutable[int]`);
- a `var` field of a shorthand struct (`struct Cell(var Stored Immutable[int])`)
  or of a block-form struct (`var Stored Immutable[int]` inside
  `type Cell struct { }`).

A `var` can change, and an `Immutable[T]` cannot. Immutability is spelled
with `val`: a `val` and a field without `var` already hold their value
immutably, so neither needs `Immutable[T]` written out.

**Minimal repro.**

```gala
package main

func main() {
    var total Immutable[int] = NewImmutable(0)
    total = NewImmutable(total.Get() + 1)
    Println(total)
}
```

**Error output.**

```
error[GALA-E0150]: var total cannot be written Immutable[int]: a var can change, and an Immutable[int] cannot
  --> main.gala:4:15
  |
4 |     var total Immutable[int] = NewImmutable(0)
  |               ^^^^^^^^^^^^^^ declare it `val total int`, or `var total int` to change it
  |
  = hint: declare it `val total int`, or `var total int` to change it
```

**Fix.** To change it, declare the `var` with the plain type:

```gala
package main

func main() {
    var total = 0
    total = total + 1
    Println(total)
}
```

To keep it from changing, declare a `val`:

```gala
package main

func main() {
    val total = 1
    Println(total)
}
```

A field is the same: `struct Cell(var Stored int)` to change it,
`struct Cell(Stored int)` to keep it from changing.

**Rationale.** `Immutable[T]` is how GALA stores a value that does not
change. A `var` written with that type would be a variable whose value
cannot change, so the declaration says two opposite things. GALA rejects it
rather than pick one.

## Related

- [GALA-E0076](/docs/errors/gala-e0076/), the address of a `val`, a parameter or a receiver
- [Immutability](/features/immutability/)
- [All GALA error codes](/docs/errors/)
