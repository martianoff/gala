---
layout: default
title: "GALA-E0147 — Member of a Wildcard Instance Whose Type Arguments Are Unknown"
description: "GALA-E0147 fires when an arm of a wildcard typed pattern (case t: Tuple[_, _]) on an any or type-parameter subject reads a field or method of the pattern's type: its type arguments are not known there. Write the instance's type arguments to read its members."
keywords: "gala-e0147, gala wildcard type pattern, gala Tuple[_, _], gala match any generic type, gala typed pattern field"
permalink: /docs/errors/gala-e0147/
last_modified_at: 2026-12-10
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0147</p>

# GALA-E0147 — Member of a wildcard instance whose type arguments are unknown

**When it fires.** A wildcard typed pattern of a generic struct or sealed
type (`case t: Tuple[_, _]`, `case w: Wrap[_]`) matches a subject whose type
names no instance of the pattern's type: a value of type `any`, or of a type
parameter. The arm then reads a field of the pattern's type through the name
the pattern binds, or calls one of its methods that the subject's type does
not have. A method that a type parameter's constraint provides can still be
called.

The pattern holds for an instance of any type arguments. They are not known
in the arm, so the name keeps the subject's type, which has none of the
instance's members. Reading the binding as a whole (`s"$t"`) is allowed.

**Minimal repro.**

```gala
package main

func first(v any) string = v match {
    case t: Tuple[_, _] => s"first ${t.V1}"
    case _ => "other"
}

func main() {
    Println(first((1, "a")))
}
```

**Error output.**

```
error[GALA-E0147]: t matched `Tuple[_, _]`, whose type arguments are not known here, so t has no V1
  --> main.gala:4:40
  |
4 |     case t: Tuple[_, _] => s"first ${t.V1}"
  |                                        ^^ write the instance's type arguments in place of each `_` to…
  |
  = hint: write the instance's type arguments in place of each `_` to read its members
```

**Fix.** Write the instance's type arguments, so the binding has its type
and its members:

```gala
package main

func first(v any) string = v match {
    case t: Tuple[int, string] => s"first ${t.V1}"
    case _ => "other"
}

func main() {
    Println(first((1, "a")))
}
```

**Rationale.** Go has no type for "a `Tuple` of some element types". The
pattern is tested through the type's marker interface, which every instance
implements. Its binding cannot be typed as the instance, because the arm
does not know which instance it is. GALA reports the member read instead of
leaving `go build` to reject it.

---

## Related

- [Pattern matching](/features/pattern-matching/)
- [All GALA error codes](/docs/errors/)
