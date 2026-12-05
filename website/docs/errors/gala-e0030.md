---
layout: default
title: "GALA-E0030 — Struct Field Redeclared"
description: "\"field \"X\" already declared in struct \"Point\"\" — GALA-E0030 fires when a struct or a sealed case declares two fields with the same name. Covers the shorthand and block struct forms, with the real compiler output for each, and sealed cases."
keywords: "gala-e0030, field already declared in struct, gala duplicate struct field, gala struct shorthand, gala field name collision, field already declared in sealed case, gala declarations error"
permalink: /docs/errors/gala-e0030/
last_modified_at: 2026-12-05
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0030</p>

# GALA-E0030 — Struct field redeclared

**What it means.** A struct, or a case of a sealed type, declares two fields with the same name. Every form is covered:

- **Shorthand form** — `struct Point(X int, X int)`
- **Block form** — `type Point struct { val x int; val x int }`
- **Sealed case** — `case P(a int, a string)`, reported as `field "a" already declared in sealed case "P"`. A sealed case, unlike a struct, may repeat the blank `_`.

---

## Code that triggers it

```gala
package main

struct Point(X int, X int)

func main() {
    val p = Point(1, 2)
    Println(p.X)
}
```

---

## Compiler message

```
error[GALA-E0030]: field "X" already declared in struct "Point"
  --> main.gala:3:21
  |
3 | struct Point(X int, X int)
  |                     ^ rename or remove the duplicate field
  |
  = hint: rename or remove the duplicate field
```

The caret points at the second occurrence of the name. The block form reports identically:

```
error[GALA-E0030]: field "x" already declared in struct "Point"
  --> main.gala:5:9
  |
5 |     val x int
  |         ^ rename or remove the duplicate field
  |
  = hint: rename or remove the duplicate field
```

---

## How to fix it

Rename the duplicate, or delete it if it was a copy-paste artefact:

```gala
package main

struct Point(X int, Y int)

func main() {
    val p = Point(1, 2)
    Println(s"${p.X}, ${p.Y}")
}
```

If you wanted several values under one conceptual name, hold a collection instead of repeating the field:

```gala
import . "martianoff/gala/collection_immutable"

struct Path(Points Array[int])
```

---

## Why the rule exists

The duplicate was doubly damaging. The field-type map kept only the later type, so the earlier field's type was lost; and the ordered field-name list contained the name *twice*, which the generator emitted verbatim — producing Go with a duplicated struct field that could not compile. Because the resulting failure surfaced in generated code, it pointed at a line the author never wrote. Rejecting in the analyzer keeps the error on the declaration. A sealed case fared the same: its generated constructor took two parameters of one name.

**Scope.** Fields within one struct declaration or one sealed case; two cases of a sealed type may each declare a field of one name. A field may share its name with a *type* of the same package — that is not a redeclaration. Duplicate sealed-variant case names are [GALA-E0031](/docs/errors/gala-e0031/).

---

## Related redeclaration codes

[GALA-E0011](/docs/errors/gala-e0011/) types · [GALA-E0012](/docs/errors/gala-e0012/) methods · [GALA-E0027](/docs/errors/gala-e0027/) functions · [GALA-E0028](/docs/errors/gala-e0028/) type aliases · [GALA-E0029](/docs/errors/gala-e0029/) interface method specs · **GALA-E0030** struct fields · [GALA-E0031](/docs/errors/gala-e0031/) sealed cases

---

## Related

- [Collections](/features/collections/) — `Array` and friends instead of repeated fields
- [All GALA error codes](/docs/errors/)
