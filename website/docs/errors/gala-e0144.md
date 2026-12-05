---
layout: default
title: "GALA-E0144 — A Constructor Read as a Value Without Being Called"
description: "GALA-E0144 fires when a sealed case with fields, Some, or another constructor whose Apply takes arguments is written where a value is expected without being called, as in val f = Circle or xs.Map(Some). Call it, or pass a lambda that calls it."
keywords: "gala-e0144, gala constructor as value, gala sealed case without parentheses, gala type is not an expression"
permalink: /docs/errors/gala-e0144/
last_modified_at: 2026-12-05
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0144</p>

# GALA-E0144 — A constructor read as a value without being called

**When it fires.** A name that constructs a value only when it is called is
written where a value is expected, without the call:

- a sealed type's case with fields, as in `val f = Circle` for
  `case Circle(R int)`;
- `Some`, `Left`, `Right`, `Success`, `Failure`, or a companion whose `Apply`
  takes arguments, such as `Try`;
- the same name qualified (`shapes.Circle`), with type arguments
  (`Some[int]`), as the receiver of a member (`Circle.String()`) or as a
  match subject.

A case without fields is different: written bare, it is the case's value
(`val e = Empty` is `val e = Empty()`). A member the type itself declares, such
as `Circle.Unapply`, is read from the type.

**Minimal repro.**

```gala
package main

sealed type Shape {
    case Circle(R int)
    case Empty
}

func main() {
    val f = Circle
    Println(f)
}
```

**Error output.**

```
error[GALA-E0144]: `Circle` constructs a value only when it is called; read as a value it names a type
  --> main.gala:9:13
  |
9 |     val f = Circle
  |             ^^^^^^ call it with its arguments
  |
  = hint: call it with its arguments (`Circle(r)`), or pass a lambda that calls it (`(r) => Circle(r)`)
```

**Fix.** Call the constructor with its arguments:

<!-- doc-check: fragment -->
```gala
val c = Circle(2)
```

Where a function is expected, as in `xs.Map(Some)`, pass a lambda that calls
it:

<!-- doc-check: fragment -->
```gala
val opts = ArrayOf(1, 2).Map((v) => Some(v))
```

**Rationale.** In the generated Go the name is the case's struct type, and Go
rejects a type where a value is expected ("Circle (type) is not an
expression"). Such code used to pass every GALA check and fail only in
`go build`, at a line of the generated code. GALA reports it at the name, and
the hint names the arguments the constructor takes.
