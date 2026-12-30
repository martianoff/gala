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
