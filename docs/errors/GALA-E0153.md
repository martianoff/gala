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
