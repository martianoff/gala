---
layout: default
title: "GALA-E0091 — Constant Does Not Fit Its Type"
description: "GALA-E0091 fires when an untyped constant cannot take the type of the position it fills, such as x * 1.5 for an int x. Convert the other operand or write a constant the type holds."
keywords: "gala-e0091, gala constant truncated to int, gala untyped constant, gala implicit conversion, gala int times float"
permalink: /docs/errors/gala-e0091/
last_modified_at: 2026-12-29
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0091</p>

# GALA-E0091 — Constant does not fit its type

**When it fires.** An untyped constant written with literals takes the type
of the position it fills, and that type cannot hold it. The position is the
other operand of a binary operator (`x * 1.5` for an `int` x), the matched
value of a match pattern (`case 300` on a `byte`), or a slot
whose type is known: an argument, a declaration, a field. The constant does
not fit when it is:

- a number with a fractional part where an integer type is expected (`1.5`
  for an `int`);
- a number out of the type's range (`300` for a `byte`, `1e40` for a
  `float32`);
- a number where a `string` or `bool` is expected, or a string where a number
  or `bool` is;
- a number or string where a type parameter is expected whose constraint allows
  a type that cannot hold it (`1` for a `T any`, `"s"` for a `T cmp.Ordered`).

The value of a constant expression counts, not its parts: `1 << 10` does not
fit an `int8`, and `(1 << 70) >> 60` fits an `int`. Three more constants are
reported here, as Go rejects them too:

- a constant converted to a number type that cannot hold it (`int8(200)`,
  `int(1.5)`);
- a constant bound without a type that its default type cannot hold
  (`val big = 1 << 70`, an `int`);
- a constant zero dividing an integer or another constant (`n / 0`, `n % 0`).
  A `float64` variable divided by zero is an infinity or NaN, and is allowed.

A field's or parameter's default that generic code leaves out is such a slot
too: `P[T](z)` in `func mk[T any]` leaves out `Y T = 1` of `struct P[T
any]`. The default is valid where the type argument is known (`P[float64](z)`),
so the error is reported at the construction or call that leaves it out, and
passing the value there fixes it.

An argument of a generic function or method is such a slot once the call's
other arguments bind its type: in `each(300, (x int8) => x)` for `func
each[B any](x B, g func(B) B) B`, the lambda binds `B` to `int8`, which cannot
hold `300`.

**Minimal repro.**

```gala
package main

func main() {
    val x = 3
    Println(x * 1.5)
}
```

**Error output.**

```
error[GALA-E0091]: the constant 1.5 cannot be an int, the type of the other operand of *: it is not a whole number
  --> main.gala:5:17
  |
5 |     Println(x * 1.5)
  |                 ^^^ convert the other operand to the type you mean
  |
  = hint: convert the other operand to the type you mean (e.g. `float64(x)`); GALA converts no number implicitly
```

**Fix.** Convert the other operand, so both have the type you mean:

```gala
package main

func main() {
    val x = 3
    Println(float64(x) * 1.5)
}
```

Or write a constant the type holds (`x * 2`), or declare the value with the
type you mean (`val x = 3.0`).

**Rationale.** GALA follows Go's rules for untyped constants and converts no
number implicitly: `x * 1.5` would silently change either the constant or the
type of `x`. Such code used to pass GALA and fail in `go build`, which
reported "1.5 (untyped float constant) truncated to int" against the
generated code.

---

## Related

- [Type Inference](/features/type-inference/) — how an untyped constant takes its type
- [All GALA error codes](/docs/errors/)
