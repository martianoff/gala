---
layout: default
title: "GALA-E0151 — Unexported Go Type Would Have to Be Written"
description: "GALA-E0151 fires when the generated Go would have to write a type another Go package does not export, such as the parameter of a lambda passed for a callback over an unexported type. Go outside that package cannot name it either."
keywords: "gala-e0151, gala unexported type, gala name not exported by package, gala go interop callback unexported type"
permalink: /docs/errors/gala-e0151/
last_modified_at: 2026-12-18
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0151</p>

# GALA-E0151 — Go type another package does not export would have to be written

**When it fires.** The generated Go would have to write a type that another
Go package declares and does not export. Go code outside that package cannot
name such a type, so neither can the Go that GALA generates. A Go library can
still put one in an exported signature, most often as a parameter or result
type of a callback:
`func Handle(h func(*state) error) error`, where `state` is unexported.
GALA reports the error wherever the generated Go would have to write the type
out:

- a lambda's parameter or result passed for such a callback, as in
  `lib.Handle((s) => nil)`, which would be `func(s *lib.state) error`,
  including a callback typed through an alias
  (`type Handler = func(*state) error`);
- a type argument, such as `Some(v)` for a value `v` of a library function
  that returns a `*state` (`std.Some[*lib.state]`), or a type GALA infers
  for a generic call or for a var it declares to hold a branching value.

A value that only passes between Go calls is accepted, because Go infers its
type there: bind it with `val` and pass it to another function of the
library. The unexported types of the package's own hand-written `.go` files
are its own, and GALA writes them. A library's exported alias of an
unexported type (`type State = state`) is written by its name, `lib.State`,
as Go code outside the library writes it.

**Minimal repro.** A module `example.com/callbacks` has a Go package `lib`:

```go
package lib

type state struct{ n int }

func Handle(h func(*state) error) error { return h(&state{}) }
```

`main.gala`, at the module root:

<!-- doc-check: fragment -->
```gala
package main

import "example.com/callbacks/lib"

func main() {
    Println(lib.Handle((s) => nil) == nil)
}
```

**Error output.**

```
error[GALA-E0151]: type `lib.state` is not exported by package "example.com/callbacks/lib", and the generated Go would have to write it here
  --> main.gala:6:13
  |
6 |     Println(lib.Handle((s) => nil) == nil)
  |             ^^^ Go code outside the package cannot name it either
  |
  = hint: Go code outside the package cannot name it either; ask the library to export the type
```

**Fix.** Pass the callback a function value the library itself provides, if
it has one, or keep the value between Go calls. Otherwise the library has to
export the type, for instance through an exported alias
(`type State = state`) that its signatures use, or take a callback over
exported types; ask its author. A Go caller outside the package has the same limit:
it cannot write `func(s *lib.state) error` either.

**Rationale.** Go rejects the reference with "name state not exported by
package lib". Such code used to pass every GALA check and fail only in
`go build`. The error now comes from GALA, at the last position it tracked
before writing the type: inside the call or lambda whose type would have to
be written.
