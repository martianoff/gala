---
layout: default
title: "GALA-E0084 — Values That Cannot Be Compared with =="
description: "GALA-E0084 fires when == or != (or a stable-identifier pattern) compares values that Go cannot compare and that have no Equal method: a function, a Go map, a type parameter constrained by any, or a Go type holding a slice or map. Constrain T with comparable or compare with Equal."
keywords: "gala-e0084, gala cannot be compared, gala incomparable types in type set, gala equal, gala ==, gala comparable, gala equality"
permalink: /docs/errors/gala-e0084/
last_modified_at: 2026-10-28
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0084</p>

# GALA-E0084 — Values that cannot be compared with ==

**When it fires.** `a == b` compares with the operands' `Equal` method when
their type has one — every struct, sealed type and tuple, `Option`, the
collections, and any type that declares its own — and with Go's `==`
otherwise. This error is the case where neither works: Go cannot compare the
type, and it has no `Equal`. That is an operand of type

- a function value;
- a Go map;
- a type parameter constrained by `any` (`func same[T any](a T, b T)`), whose
  type is not known statically;
- a Go type that holds a slice, map or function, such as `bytes.Buffer`;
- a struct, sealed type or tuple that holds a function and does not declare
  its own `Equal`: the synthesized one would find the function equal to
  nothing, not even itself.

A [stable-identifier pattern](/docs/language-reference/#stable-identifiers-constants-in-patterns)
(`case Answer`) compares the matched value as `==` does, and fires the same
way.

It also fires inside a type's own `Equal` method, on `==` between values of
that same type: there `==` is Go's, since calling `Equal` would call the method
being defined, and a type that holds a function or a Go slice or map is
not one Go can compare.

A comparison with `nil` is not this error. A type GALA does not know is left
to the Go compiler, and so are two Go slices compared directly: Go reports
`slice can only be compared to nil`.

A field's or parameter's default that generic code leaves out is checked
too: `P[T](z)` in `func mk[T any]` leaves out `Eq func(T, T) bool = (a, b)
=> a == b` of `struct P[T any]`. The default is valid where the type argument
is comparable, so the error is reported at the construction or call that
leaves it out, and passing the value there fixes it.

**Minimal repro.**

```gala
package main

func same[T any](a T, b T) bool = a == b

func main() {
    Println(same(1, 1))
}
```

**Error output.**

```
error[GALA-E0084]: == cannot compare T values: T is a type parameter constrained by any
  --> main.gala:3:35
  |
3 | func same[T any](a T, b T) bool = a == b
  |                                   ^^^^^^ constrain T with comparable where it is declared
  |
  = hint: constrain T with comparable where it is declared (`T comparable`); or compare with `Equal(a, b)`
```

A function value reads `func(int) int is a function`, a Go map or Go type
hints `compare with Equal: Equal(m, n)`, and a stable identifier reports
`case Answer compares the matched value with Answer by ==, which cannot
compare ...`. Inside a type's own `Equal`, the message reads `== inside Bag's
own Equal is Go's ==, which cannot compare Bag values: field items has type
func() int, a function`.

**Fix.** In a generic function, constrain the type parameter with
`comparable`, or compare with `Equal(a, b)`, which takes any type and calls
the value's `Equal` method. Either way `==` compares by `Equal`: on a
`List[T]`, and on a `T comparable` that a `List` is passed as:

```gala
package main

import . "martianoff/gala/collection_immutable"

func sameList[T comparable](a List[T], b List[T]) bool = a == b

func sameKey[T comparable](a T, b T) bool = a == b

func main() {
    Println(sameList(ListOf(1), ListOf(1))) // true: List's Equal
    Println(sameKey(ListOf(1), ListOf(1)))  // true: List's Equal
}
```

A function value cannot be compared at all: compare the values it returns.
Inside a type's own `Equal`, compare its fields one by one instead of the
whole value.

**Rationale.** Without this check, the comparison was emitted as written and
`go build` rejected it against the generated code — `incomparable types in
type set`, or a message naming the `std.Immutable` wrapper a `val` field is
stored in rather than the field.
