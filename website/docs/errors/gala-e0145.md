---
layout: default
title: "GALA-E0145 — Name Declared Again in the Same Scope"
description: "GALA-E0145 fires when a local val or var is declared with a name its scope already declares: twice in one block, or over a parameter at the top of a function's or lambda's body. Give it another name; shadowing is allowed in an inner block, a lambda or a match arm."
keywords: "gala-e0145, gala redeclared, gala redeclared in this block, gala val declared twice, gala shadowing"
permalink: /docs/errors/gala-e0145/
last_modified_at: 2026-12-05
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0145</p>

# GALA-E0145 — Name declared again in the same scope

**When it fires.** A local `val` or `var` is declared with a name its scope
already declares:

- twice in one block (`val x = 1` then `val x = x + 1`);
- at the top of a function's or lambda's body, with the name of one of its
  parameters, which share the body's scope.

A declaration in an inner block, a lambda or a match arm is a scope of its
own: there the name shadows the outer one, and that is allowed.

**Minimal repro.**

```gala
package main

func main() {
    val x = 1
    val x = x + 1
    Println(x)
}
```

**Error output.**

```
error[GALA-E0145]: 'x' is already declared in this scope, by the val on line 4
  --> main.gala:5:9
  |
5 |     val x = x + 1
  |         ^ give it another name
  |
  = hint: give it another name; a val of the same name may shadow it only in an inner block, a lambda or a match arm
```

**Fix.** Give the second declaration a name of its own:

```gala
package main

func main() {
    val x = 1
    val next = x + 1
    Println(next)
}
```

**Rationale.** Go rejects a second declaration of a name in one scope ("x
redeclared in this block"). Such code used to pass every GALA check and fail
in `go build`, reported against the generated Go. GALA reports it at the
second declaration instead.

---

## Related

- [Variable declarations](/docs/language-reference/#2-variable-declarations)
- [All GALA error codes](/docs/errors/)
