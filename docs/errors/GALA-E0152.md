# GALA-E0152 — Arguments give one type parameter two types

**When it fires.** A generic function is called with two arguments that fill
parameters typed by the same type parameter, and the arguments have
different predeclared types: an `int` and a `float64`, a `string` and an
`int`. Go infers the type parameter from the first such argument and
converts no other argument to it, so the call cannot compile. A package
`val` counts as the type of its value: `val Limit = 2` is an `int`.

Only arguments whose types are known exactly are compared: a local or
package `val`, a parameter, a conversion, a call of a non-generic function.
An untyped constant takes the type the call settles on (`both(z, 2)` is a
`float64` call), and an interface, struct or other defined type is left to
Go.

**Minimal repro.**

```gala
package main

val Limit = 2

func both[T any](a T, b T) T = b

func main() {
    val z = 1.5
    Println(both(Limit, z))
}
```

**Error output.**

```
error[GALA-E0152]: z is a float64, but T of both is already an int from Limit: Go infers T from the first and converts no argument to it
  --> main.gala:9:25
  |
9 |     Println(both(Limit, z))
  |                         ^ convert one of them so both are the same type
  |
  = hint: convert one of them so both are the same type (e.g. `float64(Limit)`)
```

**Fix.** Convert one argument, so both have the type you mean:

```gala
package main

val Limit = 2

func both[T any](a T, b T) T = b

func main() {
    val z = 1.5
    Println(both(float64(Limit), z))
}
```

Or declare the value with the type you mean (`val Limit = 2.0`).

**Rationale.** GALA converts no number implicitly, and neither does Go's
type inference: a type parameter has one type for the whole call. Calls of
this shape used to pass GALA and fail `go build` with "type float64 of z does
not match inferred type int for T" against the generated code. When the two
types are not both numbers (a `string` and an `int`), no conversion joins
them, and the hint says to pass values of one type.
