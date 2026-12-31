# GALA-E0158 — `return` with a value where there is no result

**When it fires.** A `return` with a value leaves a function, method or lambda
that has no result. The `return` may be anywhere in the body: an `if`, a loop,
an arm of a `match`, a branch of an if-expression.

**Minimal repro.** (`main.gala`)

```gala
package main

func check(n int) {
    if n < 0 { return false }
    Println(s"checking $n")
}

func main() {
    check(1)
}
```

**Error output.**

```
error[GALA-E0158]: `return` with a value in a function or lambda that has no result
  --> main.gala:4:16
  |
4 |     if n < 0 { return false }
  |                ^^^^^^ drop the value
  |
  = hint: drop the value; a function that returns one declares its result type, as in `func f() int`
```

**Fix.** Leave with a bare `return`:

```gala
package main

func check(n int) {
    if n < 0 { return }
    Println(s"checking $n")
}

func main() {
    check(1)
}
```

Or, when the caller needs the value, declare the result type and give it on
every path:

```gala
package main

func check(n int) bool {
    if n < 0 { return false }
    Println(s"checking $n")
    true
}

func main() {
    Println(check(1))
}
```

**Rationale.** A function with no result type returns nothing: GALA does not
infer one. Go rejects such a `return`; it used to pass GALA and fail
`go build` with "too many return values" against the generated code. In an arm
of the `match` a lambda ends in, it compiled and the value was lost.

**Scope.** A lambda's `return` leaves the lambda, so what counts is the
lambda's own result: declared, taken from the parameter it is passed to, or
inferred from its values. The function `ForEach` takes returns nothing, so a
`return x` in it is this error. A `return nil` a lambda with no result ends in,
itself or in an arm of its last `match`, is dropped instead. The opposite, a `return` with no value where
one is needed, is [GALA-E0157](GALA-E0157.md).
