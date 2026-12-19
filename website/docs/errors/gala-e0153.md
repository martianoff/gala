---
layout: default
title: "GALA-E0153 — Copy of a Pointer's Struct Used as the Pointer"
description: "GALA-E0153 fires when p.Copy(...) on a pointer to a struct is used where the pointer type is expected. Copy returns the struct, not a pointer. Take the address of a var holding the copy."
keywords: "gala-e0153, gala copy pointer, gala cannot use value of struct type as pointer, gala Copy returns value, gala pointer receiver copy"
permalink: /docs/errors/gala-e0153/
last_modified_at: 2026-12-18
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0153</p>

# GALA-E0153 — Copy of a pointer's struct used as the pointer

**When it fires.** `p.Copy(...)` is called on a pointer to a struct
(`p *Cfg`), and the result is used where the pointer's type (`*Cfg`) is
expected: returned from a function declared to return it, passed as an
argument of that type, or bound to a `val` declared with it. `Copy` always
makes a new struct value, a `Cfg`, whatever the receiver is: through a
pointer it copies the struct the pointer points to. A `Cfg` is not a `*Cfg`.

**Minimal repro.**

```gala
package main

struct Cfg(Level int)

func bump(r *Cfg) *Cfg = r.Copy(Level = 2)

func main() {
    var c = Cfg(1)
    Println(bump(&c).Level)
}
```

**Error output.**

```
error[GALA-E0153]: r.Copy(Level = 2) is a Cfg, a copy of the struct the pointer points to, not a *Cfg
  --> main.gala:5:26
  |
5 | func bump(r *Cfg) *Cfg = r.Copy(Level = 2)
  |                          ^^^^^^^^^^^^^^^^^ take the address of a var holding the copy
  |
  = hint: take the address of a var holding the copy (`var c = r.Copy(Level = 2)`, then `&c`)
```

**Fix.** For a pointer to the copy, bind the copy to a `var` and take its
address:

```gala
package main

struct Cfg(Level int)

func bump(r *Cfg) *Cfg {
    var c = r.Copy(Level = 2)
    &c
}

func main() {
    var c = Cfg(1)
    Println(bump(&c).Level)
}
```

Or, if a value is what you need, declare the result as the struct
(`func bump(r *Cfg) Cfg = r.Copy(Level = 2)`).

**Rationale.** `Copy` returns the same type whether its receiver is a
value or a pointer, so a copy never aliases the original. Such code used to
pass GALA and fail `go build` with "cannot use ... (value of struct type
Cfg) as *Cfg value" against the generated code.

---

## Related

- [GALA-E0099](/docs/errors/gala-e0099/), a pointer where the value it points to is expected
- [All GALA error codes](/docs/errors/)
