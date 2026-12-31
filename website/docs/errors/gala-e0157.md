---
layout: default
title: "GALA-E0157 — Return Without a Value"
description: "GALA-E0157 fires when a return with no value leaves a function or lambda that has a result. Give the return a value."
keywords: "gala-e0157, gala bare return, gala return without value, gala not enough return values, gala early return"
permalink: /docs/errors/gala-e0157/
last_modified_at: 2026-12-30
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0157</p>

# GALA-E0157 — `return` without a value where one is needed

**When it fires.** A `return` with no value leaves a function, method or
lambda that has a result. The `return` may be anywhere in the body: an `if`, a
loop, an arm of a `match`, a branch of an if-expression.

**Minimal repro.** (`main.gala`)

```gala
package main

func sign(n int) string {
    n match {
        case 0 => return
        case _ => Println(s"checking $n")
    }
    if (n < 0) "negative" else "positive"
}

func main() {
    Println(sign(1))
}
```

**Error output.**

```
error[GALA-E0157]: `return` without a value in a function or lambda that returns string
  --> main.gala:5:19
  |
5 |         case 0 => return
  |                   ^^^^^^ give the `return` a value
  |
  = hint: give the `return` a value; only a function or lambda with no result returns nothing
```

**Fix.** Return a value:

```gala
package main

func sign(n int) string {
    n match {
        case 0 => return "zero"
        case _ => Println(s"checking $n")
    }
    if (n < 0) "negative" else "positive"
}

func main() {
    Println(sign(1))
}
```

Where there may be nothing to return, give the function an `Option` result and
`return None()`. A function that returns nothing has no result type, and a bare
`return` leaves it early.

**Rationale.** Go rejects such a `return`. It used to pass GALA and fail
`go build` with "not enough return values" against the generated code. In a
`match` that holds a `use` and another `return` with a value, it compiled and
returned the zero value.

**Scope.** A lambda's `return` leaves the lambda, so what counts is the
lambda's own result, written or taken from the parameter it is passed to. A
bare `return` in an arm of a `match` whose value is used is
[GALA-E0015](/docs/errors/gala-e0015/), and a `return` with a value where the
function has no result is [GALA-E0158](/docs/errors/gala-e0158/).

---

## Related

- [GALA-E0015](/docs/errors/gala-e0015/), a bare `return` in a match whose value is used
- [All GALA error codes](/docs/errors/)
