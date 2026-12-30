---
layout: default
title: "GALA-E0155 — Assignment as a Lambda Body"
description: "GALA-E0155 fires when an assignment or increment is the body of an expression lambda, (x) => total += x. Write the body as a block: (x) => { total += x }."
keywords: "gala-e0155, gala lambda assignment, gala foreach accumulate, gala lambda block body, gala lambda increment"
permalink: /docs/errors/gala-e0155/
last_modified_at: 2026-12-29
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0155</p>

# GALA-E0155 — Assignment as an expression lambda's body

**When it fires.** The body of an expression lambda, `(x) => body`, is an
assignment (`=`, `+=`, `-=`, `*=`, `/=`), an increment or a decrement. Those
are statements and give no value, while the body of an expression lambda is
the lambda's result.

**Minimal repro.** (`main.gala`)

```gala
package main

import . "martianoff/gala/collection_immutable"

func main() {
    var total = 0
    ListOf(1, 2).ForEach((x) => total += x)
    Println(total)
}
```

**Error output.**

```
error[GALA-E0155]: an assignment is a statement, not a lambda's result
  --> main.gala:7:33
  |
7 |     ListOf(1, 2).ForEach((x) => total += x)
  |                                 ^^^^^^^^^^ write the body as a block: `(x) => { total += x }`
  |
  = hint: write the body as a block: `(x) => { total += x }`
```

**Fix.** Write the body as a block:

```gala
package main

import . "martianoff/gala/collection_immutable"

func main() {
    var total = 0
    ListOf(1, 2).ForEach((x) => { total += x })
    Println(total)
}
```

To compute a value from a collection, a fold needs no `var` at all:
`ListOf(1, 2).FoldLeft(0, (acc, x) => acc + x)`.

**Rationale.** Scala (`x => total += x`) and Kotlin (`{ total += it }`) accept
an assignment there. In GALA the braces say that the lambda runs a statement
and returns nothing.

---

## Related

- [GALA-E0042](/docs/errors/gala-e0042/), a lambda parameter without parentheses
- [All GALA error codes](/docs/errors/)
