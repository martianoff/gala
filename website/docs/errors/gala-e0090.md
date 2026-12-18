---
layout: default
title: "GALA-E0090 — Anonymous Go Struct Type with an Unexported Field Would Have to Be Written"
description: "GALA-E0090 fires when the generated Go would have to write an anonymous Go struct type with an unexported field, which only its own package can write. Anonymous structs with exported fields, such as the struct{} of ctx.Done(), are written as Go declares them."
keywords: "gala-e0090, gala chan struct{}, gala ctx.Done, gala anonymous struct type, gala signal channel, go_interop.Signal"
permalink: /docs/errors/gala-e0090/
last_modified_at: 2026-12-18
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0090</p>

# GALA-E0090 — Anonymous Go struct type with an unexported field would have to be written

**When it fires.** A Go API hands GALA a value whose type is, or holds, an
anonymous Go struct type with an unexported field, such as
`struct{ hits int }`, and the generated Go would have to write that type
out. That happens wherever GALA spells a type:

- a type argument, as in `Some(lib.Stats())`, or a collection of such values;
- a type GALA infers for a generic call, a method such as `Map`, a lambda's
  parameter or result, or a var it declares to hold a branching value
  (`if`/`match` as an expression).

Go lets only the package that declares such a type write it, so the
generated Go, in another package, cannot. An embedded field of an unexported
type counts as unexported too, and so does a field whose type GALA cannot
write as Go declares it: an unexported type, `unsafe.Pointer`, or an
interface with an unexported method. An anonymous struct whose fields are all
exported, such as the `struct{}` of a signal channel (`<-chan struct{}` from
`ctx.Done()`) or `struct{ X int "json:\"x\"" }`, is written as Go declares
it, tags kept, so `Some(ctx.Done())` compiles.

A value of a type GALA cannot write is still accepted where its type is never
written: `val s = lib.Stats()`, a Go call's result passed straight to another
Go call, and reading an exported field of a returned struct.

**Minimal repro.** A module `example.com/stats` has a Go package `lib`:

```go
package lib

func Stats() struct{ hits int } { return struct{ hits int }{3} }
```

`main.gala`, at the module root:

<!-- doc-check: fragment -->
```gala
package main

import "example.com/stats/lib"

func main() {
    val s = Some(lib.Stats())
    Println(s.IsDefined())
}
```

**Error output.**

```
error[GALA-E0090]: type `struct{hits int}` is an anonymous Go struct type with an unexported field or field type, which GALA cannot write
  --> main.gala:6:18
  |
6 |     val s = Some(lib.Stats())
  |                  ^^^ pass the value only between Go calls, where Go infers its ty…
  |
  = hint: pass the value only between Go calls, where Go infers its type, or read its exported fields; or give the type a name on the Go side
```

**Fix.** Keep the value where Go infers its type: bind it with `val` and pass
it to the library's other functions. If the program needs it in a type
argument or a lambda, the library has to give the type a name on the Go side
(`type Stats struct{ hits int }`), or export its fields.

**Rationale.** GALA generates concrete Go types and never erases one to
`any`. Go rejects a composite type with an unexported field of another
package wherever it is written, so GALA reports the use instead of
generating Go that does not compile.

---

## Related

- [Go Interop: signal channels and anonymous struct types](/docs/go-interop/#signal-channels-and-anonymous-struct-types)
- [All GALA error codes](/docs/errors/)
