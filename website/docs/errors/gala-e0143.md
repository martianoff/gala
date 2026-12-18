---
layout: default
title: "GALA-E0143 — Go Type of an Internal Package Would Have to Be Written"
description: "GALA-E0143 fires when the generated Go would have to write a type of an internal package this package cannot import, such as a type argument or a lambda parameter of a type a library returns from its internal package. Pass the value only between Go calls."
keywords: "gala-e0143, gala internal package, gala use of internal package not allowed, gala go interop internal type"
permalink: /docs/errors/gala-e0143/
last_modified_at: 2026-12-02
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0143</p>

# GALA-E0143 — Go type of an internal package would have to be written

**When it fires.** A Go API hands GALA a value whose type is, or holds, a type
of an internal package that this package may not import. Go lets a package
import `a/internal/b` only from inside the tree rooted at `a`. A library can
still return such a type from an exported function, as in
`func New() *opts.Options` where `opts` is the library's own
`internal/opts`. GALA then reports the error wherever the generated Go would
have to write the type out:

- a type argument, as in `Some(lib.New(5))` (`std.Some[*opts.Options]`) or a
  collection of such values;
- a type GALA infers for a generic call, a lambda's parameter or result (a
  lambda passed to `func Each(f func(*opts.Options) int)`), or a var it
  declares to hold a branching value.

A value that only passes between Go calls is accepted, because Go infers its
type there: `val o = lib.New(5)` and then `lib.Use(o)`.

It fires only when this package's import path is known (a module or a Bazel
`importpath`). The standard library's own `internal/...` packages count as
internal too, and its vendored `vendor/...` packages are reported as vendored.

**Minimal repro.** A module `example.com/app` has a Go package `lib` with an
internal package `lib/internal/opts`:

```go
package opts

type Options struct{ N int }
```

```go
package lib

import "example.com/app/lib/internal/opts"

func New(n int) *opts.Options { return &opts.Options{N: n} }
```

`main.gala`, at the module root:

<!-- doc-check: fragment -->
```gala
package main

import "example.com/app/lib"

func main() {
    val o = Some(lib.New(5))
    Println(o.IsDefined())
}
```

**Error output.**

```
error[GALA-E0143]: type `opts.Options` is in internal package "example.com/app/lib/internal/opts", which this package cannot import, and the generated Go would have to write it here
  --> main.gala:6:26
  |
6 |     val o = Some(lib.New(5))
  |                          ^ pass the value only between Go calls
  |
  = hint: pass the value only between Go calls (`val o = lib.New()`, `lib.Use(o)`), where Go infers its type; or ask the library to declare the type in a package outside its internal tree
```

**Fix.** Keep the value where Go infers its type: bind it with `val`, pass it
to the library's other functions, and read its fields. Do not put it in a
GALA container or a lambda's parameter. If the program needs those, the
library has to give the type a name outside its internal tree: declare it
in another package, or export an alias of it (`type Options =
opts.Options`) and name the alias in its API (`func NewAliased(n int)
*Options`). GALA writes such an alias by its own name, `lib.Options`, as Go
code outside the library does, so `Some(lib.NewAliased(5))` and a lambda
over `*lib.Options` compile. A function that names the internal type
itself (`func New() *opts.Options`) still gives a value of that type.

**Rationale.** Go rejects the import with "use of internal package
example.com/app/lib/internal/opts not allowed". Such code used to pass every
GALA check and fail only in `go build`. The error now comes from GALA, at the
last position it tracked before writing the type: inside the call or lambda
whose type would have to be written. Bazel's Go rules do not enforce the
internal-package rule, so a Bazel build of such code used to compile; it now
reports GALA-E0143 too, as the program is not portable Go.
