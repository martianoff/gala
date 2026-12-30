---
layout: default
title: "GALA-E0118 — use of a Value With No Close Method"
description: "GALA-E0118 fires when a use binding acquires a value with no Close method, most often a fallible Go acquire such as os.Open, whose value is a Try, or one whose Close is a field, such as *http.Response. Take the resource out first."
keywords: "gala-e0118, gala use, gala defer close, gala try close, gala os.Open use, gala resource"
permalink: /docs/errors/gala-e0118/
last_modified_at: 2026-11-15
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / <a href="/docs/errors/">Error Codes</a> / GALA-E0118</p>

# GALA-E0118 — `use` of a value with no Close method

**When it fires.** The value a `use` binding acquires has no `Close` method
that can be called with no arguments. `use x = acquire` releases `x` with
`x.Close()` when the function returns, so the resource must have one. The usual
case is a fallible Go acquire: `os.Open` returns `(*os.File, error)`, which
GALA reads as one `Try[*os.File]`, and a `Try` has no `Close`. It also fires
when `Close` is a field, or a method that takes parameters.

**Minimal repro.**

```gala
package main

import "os"

func main() {
    use f = os.Open("config.json")
    Println(f.Name())
}
```

**Error output.**

```
error[GALA-E0118]: `use f` releases its value with Close(), but `os.Open("config.json")` is a Try[*os.File], which has no Close method
  --> main.gala:6:13
  |
6 |     use f = os.Open("config.json")
  |             ^^^^^^^^^^^^^^^^^^^^^^ take the resource out of the Try
  |
  = hint: take the resource out of the Try; here, `use f = os.Open("config.json").Get()` inside a `Try(() => { ... })`, which turns a failed acquire into a Failure, or `match` it and `use` the value in its success arm
```

**Fix.** Take the resource out of the `Try` before `use` binds it. Inside a
`Try(() => { ... })` block, `.Get()` gives the file, and a failed open ends the
block as a `Failure` instead of reaching `use`:

```gala
package main

import "os"

func fileName(path string) Try[string] = Try(() => {
    use f = os.Open(path).Get()
    f.Name()
})

func main() {
    Println(fileName("config.json").IsFailure())
}
```

Or `match` the `Try` and bind the file with `use` in the `Success` arm, where
it is a `*os.File`. An `Option` is unwrapped the same way. For a GALA type of
your own, give it a `Close() error` method; a value that holds nothing to
release is bound with `val`.

An `*http.Response` has a field `Close`, a `bool`; what must be closed is its
`Body`:

<!-- doc-check: error GALA-E0118 -->
```gala
package main

import "net/http"

func status(url string) Try[int] = Try(() => {
    use resp = http.Get(url).Get()
    resp.StatusCode
})

func main() {
    Println(status("http://localhost:1").IsFailure())
}
```

```
error[GALA-E0118]: `use resp` releases its value with Close(), but `http.Get(url).Get()` is a *http.Response, whose Close is a field, not a method
  --> main.gala:6:16
  |
6 |     use resp = http.Get(url).Get()
  |                ^^^^^^^^^^^^^^^^^^^ bind the value with `val` and `use` its field Body, which ha…
  |
  = hint: bind the value with `val` and `use` its field Body, which has a Close method, as in `use body = resp.Body`
```

Bind the response with `val` and `use` its body:

```gala
package main

import (
    "io"
    "net/http"
)

func size(url string) Try[int] = Try(() => {
    val resp = http.Get(url).Get()
    use body = resp.Body
    io.ReadAll(body).Get().Size()
})

func main() {
    Println(size("http://localhost:1").IsFailure())
}
```

**Rationale.** `use` lowers to `x := acquire` and `defer x.Close()` in the
generated Go. Without this check the program reached `go build`, which
rejected the generated code with a message about Go, not GALA:
`f.Close undefined (type std.Try[*os.File] has no field or method Close)`.

**Scope.** A type with no `Close` at all is reported when it is a GALA type
whose methods the compiler knows: a struct, a sealed type, or a std type such
as `Try` or `Option`. A Go type or an interface is reported when its `Close` is
known to be a field that is not a function, or to take parameters; otherwise it
is left to Go. What `Close` returns is not checked.
