---
layout: default
title: "GALA-E0154 — A Pattern Reads an Unexported Field of Another Package's Struct"
description: "GALA-E0154 fires when a struct pattern binds or tests a lower-case field of a struct declared in another package. Write _ for the field and read the value through what the package exports."
keywords: "gala-e0154, gala unexported field, gala struct pattern, gala cannot refer to unexported field, gala pattern matching visibility"
permalink: /docs/errors/gala-e0154/
last_modified_at: 2026-12-29
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0154</p>

# GALA-E0154 — A pattern reads an unexported field of another package's struct

**When it fires.** A struct pattern binds or tests a field that starts with a
lower-case letter, and the struct is declared in another package. Visibility
follows Go: only the package that declares such a field can read it.

**Minimal repro.**

`shapes/shapes.gala`:

```gala
package shapes

struct Email(address string, Verified bool = false)

func ParseEmail(s string) Option[Email] = When(s.Size() > 2, Email(s))

func (e Email) Address() string = e.address
```

`main.gala`:

<!-- doc-check: fragment -->
```gala
package main

import "example.com/demo/shapes"

func show(e shapes.Email) string = e match {
    case shapes.Email(a, true) => s"$a, verified"
    case _                     => "not verified"
}

func main() {
    Println(shapes.ParseEmail("a@b").Map((e) => show(e)))
}
```

**Error output.**

```
error[GALA-E0154]: field address of shapes.Email is unexported, so only package shapes can read it in a pattern
  --> main.gala:6:23
  |
6 |     case shapes.Email(a, true) => s"$a, verified"
  |                       ^ write `_` for it, or read the value through what package sha…
  |
  = hint: write `_` for it, or read the value through what package shapes exports
```

**Fix.** Write `_` for the field and read its value through what the package
exports (this program needs the `shapes` package above beside it):

<!-- doc-check: fragment -->
```gala
package main

import "example.com/demo/shapes"

func show(e shapes.Email) string = e match {
    case shapes.Email(_, true) => s"${e.Address()}, verified"
    case _                     => "not verified"
}

func main() {
    Println(shapes.ParseEmail("a@b").Map((e) => show(e)))
}
```

A pattern can also name only the fields it needs:
`case shapes.Email(Verified = true)`. If you own the package, capitalize the
field to export it.

**Rationale.** The pattern used to pass GALA, and `go build` rejected the
generated code: `_subj.address undefined (cannot refer to unexported field
address)`.

**Scope.** A pattern in the struct's own package may read every field. A case
of a sealed type is matched through its generated extractor, which hands out
all of the case's fields, so a pattern may bind them from any package.
