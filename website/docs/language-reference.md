---
layout: default
title: "GALA Language Reference - Complete Specification"
description: "Complete GALA language specification. Variables, functions, structs, sealed types, pattern matching, generics, lambdas, interfaces, control flow, and standard library types — the full reference for the Go alternative language."
keywords: "gala language reference, gala specification, gala syntax, gala language guide, go alternative language reference, gala documentation"
permalink: /docs/language-reference/
last_modified_at: 2026-12-17
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / Language Reference</p>

{% raw %}

**Related pages:** [Why GALA?](/docs/why-gala/) | [Code Examples](/docs/examples/) | [Immutable Collections](/docs/immutable-collections/) | [Mutable Collections](/docs/mutable-collections/) | [Streams](/docs/streams/) | [Strings](/docs/strings/) | [Time Utilities](/docs/time-utils/) | [Dependency Management](/docs/dependency-management/)

# GALA Language Specification

GALA (Go Alternative LAnguage) is a modern programming language that transpiles to Go. It combines Go's efficiency and simplicity with features inspired by Scala and other functional languages, such as immutability by default, pattern matching, and concise expression syntax.

---

## Table of Contents

1. [Project Structure](#1-project-structure)
2. [Variable Declarations](#2-variable-declarations)
3. [Functions](#3-functions)
4. [Types and Structs](#4-types-and-structs)
5. [Interfaces](#5-interfaces)
6. [Control Flow](#6-control-flow)
7. [Functional Features](#7-functional-features)
8. [Generics](#8-generics)
9. [Standard Library Types](#9-standard-library-types)
10. [Literals and Type Conversions](#10-literals-and-type-conversions)
11. [Go Built-in Functions](#11-go-built-in-functions)
12. [Immutability Under the Hood](#12-immutability-under-the-hood)
13. [GALA Packages](#13-gala-packages)
14. [Embedding Files](#14-embedding-files)
15. [Testing](#15-testing)
16. [Best Practices](#16-best-practices)
17. [Dependency Management](#17-dependency-management)
18. [Further Reading](#18-further-reading)
19. [IDE Support](#19-ide-support)

> **Note:** This is the complete language specification. For the full, continuously updated source, see the [GALA.MD file on GitHub](https://github.com/martianoff/gala/blob/master/docs/GALA.MD). The content below is a faithful copy of that specification.

---

## 1. Project Structure {#1-project-structure}

GALA files use the `.gala` extension. Every file must start with a package declaration, followed by an empty line. All GALA files in the same directory must belong to the same package.

GALA supports Go-style imports, including aliases and dot imports. Import declarations must also be followed by an empty line.

<!-- doc-check: fragment -->
```gala
package main

import (
    "fmt"
    m "math"
    . "net/http"
)
```

### Multi-File Packages

A GALA package can span multiple `.gala` files. Types, sealed types, and functions defined in one file are available in all other files of the same package. Each file must declare the same package name.

```
shapes/
  types.gala      # struct Point, sealed type Shape
  ops.gala        # func (p Point) String(), func Describe(s Shape)
```

In Bazel, list all source files in `srcs`:

```python
gala_library(
    name = "shapes",
    srcs = ["shapes/types.gala", "shapes/ops.gala"],
    importpath = "myapp/shapes",
)

gala_binary(
    name = "app",
    srcs = ["main.gala", "helpers.gala"],
)
```

## 2. Variable Declarations {#2-variable-declarations}

GALA distinguishes between immutable and mutable variables.

### Immutable (`val`)
Variables declared with `val` are immutable. They must be initialized at declaration time.

```gala
val x = 10
val a, b = 1, 2
// x = 20 // Compile error: cannot assign to immutable variable
```

### Mutable (`var`)
Variables declared with `var` are mutable and can be reassigned.

```gala
var y = 20
y = 30 // OK
```

### Discarding a value
A declaration whose only name is `_` binds nothing, so `val _ = expr` and
`var _ = expr`, with or without a type, and `_ := expr` are an error,
[GALA-E0060](/docs/errors/gala-e0060/). Write the
expression as a statement; if the value matters, bind it to a name and use it.
Inside a lambda with no result, a call that returns only an `error` cannot be a
bare statement, so wrap it: `FromError(file.Close())`
([GALA-E0101](/docs/errors/gala-e0101/)).

<!-- doc-check: error GALA-E0060 -->
```gala
func main() {
    val _ = os.Remove("out.tmp")   // error: GALA-E0060
}
```

```gala
func main() {
    os.Remove("out.tmp")           // the error is dropped
}
```

`_` among several names (`val n, _ = strconv.Atoi(s)`, `val (_, b) = pair`)
is not affected.

### Short Variable Declaration
Inside functions, `:=` declares **immutable** variables.

```gala
func main() {
    z := 40
    // z = 50 // Compile error: cannot assign to immutable variable
}
```

## 3. Functions {#3-functions}

GALA supports both Go-style block functions and Scala-style expression functions.

### Block Functions
```gala
func add(a int, b int) int {
    return a + b
}
```

A block-bodied function with a result type returns its trailing expression, exactly as
a block lambda or a match arm does — the `return` is optional. The trailing value takes
its type from the result type, as a `return` value would, and a trailing `if`/`else`
carries the value in its branches:

```gala
func logged[U any](o Option[U]) Option[U] {
    Println("visited")
    o                                  // same as `return o`
}

func sign(n int) string {
    if (n < 0) { "negative" } else { "non-negative" }
}
```

Prefer the implicit trailing value. `return` stays valid, both at the end and for early
exits such as `if (n < 0) { return None() }`. The body must end in a value, a `return`, or
a diverging call such as `Panic(...)`. A
body that can finish without a value — a trailing `Println(...)`, an assignment, an `if`
with no `else` — is a compile error. A value computed only to be thrown away (a bare
name, literal or operator expression as a statement, including the trailing statement
of a function with no result type) is rejected as evaluated but not used.

### Expression Functions
```gala
func square(x int) int = x * x
func greet(name string) = Println(s"hello $name")
```

The result type is never inferred. Without one the function is void, like `func f() { <expr> }`: a call is made and its result discarded, and a `match` or `if` runs its branches as statements. A plain value (`func answer() = 42`) is rejected as evaluated but not used; write the result type to return it, `func answer() int = 42`. The same holds for each branch of that `match` or `if`, and for the branches of any `match` or if-expression used as a statement: a branch may make a call, assign or do nothing, but a plain value in one (`func pick(c bool) = if (c) 1 else 2`) is evaluated but not used.

### Local Functions
Named functions and methods are declared only at the top level of a file. A
function local to a body is a lambda bound to a `val`; a lambda states its
result type after the parameter list, exactly where a function does:

```gala
import . "martianoff/gala/collection_immutable"

func report(scores Array[int]) string {
    val clamp = (s int) int => if (s < 0) 0 else s
    return scores.Map((s) => s"${clamp(s)}").MkString(", ")
}
```

A recursive local helper is declared through `var` and then assigned, so the
lambda can refer to it:

```gala
var fact func(int) int
fact = (n int) => if (n <= 1) 1 else n * fact(n - 1)
```

A named `func` inside a body is rejected with
[GALA-E0052](/docs/errors/gala-e0052/), whose hint spells out the equivalent
lambda. A lambda takes no type parameters, so a generic helper stays at the top
level.

### Parameters
A function, method or lambda parameter is an immutable binding, like a `val`:
reassigning it — with `=`, a compound assignment such as `+=`, or `++`/`--` —
is a compile error, `cannot assign to immutable variable data`, whose hint is
``declare it `var data` to reassign it``. Mark a parameter `var` to make it
reassignable. Like a `val`, it has no address: `&data` is
[GALA-E0076](/docs/errors/gala-e0076/) unless it is declared `var`.
Writing `val` is allowed but redundant: `val label string` means
exactly the same as `label string`. A method's receiver is never reassignable
(see [Receivers](#receivers)).

```gala
func process(data string, val label string, var count int) {
    // data = "new"    // Error: cannot assign to immutable variable data
    // label = "other" // Error: the same — `val` is the default
    count = count + 1 // OK: a `var` parameter
}
```

Whatever its keyword, a parameter is a plain Go parameter of its declared type
in the generated code — `func process(data string, label string, count int)`
above — so a call passes its arguments as they are and Go code can call the
function directly. Receivers and lambda parameters are plain Go parameters
too.

### Named Arguments

Function calls support named arguments. Named arguments can appear in any order: each one is passed to the parameter it names.

```gala
func divide(dividend int, divisor int) int = dividend / divisor

divide(divisor = 4, dividend = 20)  // 5 — reordered to divide(20, 4)
divide(20, 4)                        // 5 — positional works too
divide(20, divisor = 4)              // 5 — positional first, then named
```

Named arguments work with struct construction, `Copy()` method overrides, and regular function calls.

Positional arguments come first. Once an argument is named, every argument
after it is named too, in every call form: function and method calls, struct
and sealed case constructors, and `Copy()` (whose overrides are all named). A
positional argument after a named one is [GALA-E0105](/docs/errors/gala-e0105/):

<!-- doc-check: error GALA-E0105 -->
```gala
func divide(dividend int, divisor int) int = dividend / divisor

val q = divide(dividend = 20, 4)
// error[GALA-E0105]: positional argument `4` follows named argument `dividend`
```

Each parameter or field takes one argument. Naming it twice, or naming one
that a positional argument already fills (`divide(20, dividend = 4)`), is
[GALA-E0136](/docs/errors/gala-e0136/), in every call form:

<!-- doc-check: error GALA-E0136 -->
```gala
func divide(dividend int, divisor int) int = dividend / divisor

val q = divide(dividend = 20, divisor = 4, dividend = 2)
// error[GALA-E0136]: argument `dividend` is given more than once in call to `divide`
```

Named arguments are evaluated in the order they are written, then passed in
parameter order. This holds for function and method calls, struct and sealed
case constructors, and `Copy()`:

```gala
struct Point(X int, Y int)

func t(name string, v int) int {
    Print(name)
    v
}

val p = Point(Y = t("y", 2), X = t("x", 1))  // prints yx
```

### Default Parameter Values

Parameters can have default values. When a call leaves out a defaulted argument, the parameter takes its default. Default parameters must come after required parameters.

```gala
func connect(host string, port int = 8080, tls bool = true) string =
    s"$host:$port tls=$tls"

// Positional: omit trailing defaults
Println(connect("localhost"))                    // localhost:8080 tls=true
Println(connect("localhost", 3000))              // localhost:3000 tls=true
Println(connect("localhost", 3000, false))       // localhost:3000 tls=false

// Named arguments + defaults: skip any defaulted parameter
Println(connect("localhost", tls = false))       // localhost:8080 tls=false
Println(connect(host = "localhost", port = 443)) // localhost:443 tls=true
```

Default expressions are evaluated at each call site (not once at definition time):

```gala
func log(msg string, ts time.Time = time.Now()) {
    Println(s"[$ts] $msg")
}
```

A default is evaluated at the call site but resolved where it is written: its
names mean what the imports of the file that declares it make them mean, never
what the caller's imports do. A default in a file that dot-imports `pa` names
`pa`'s `Point`, even where the calling file dot-imports another package with a
`Point` of its own. A name that only the caller's imports resolve is undefined
([GALA-E0023](/docs/errors/gala-e0023/)), reported at the default in its own
file. This holds for a call in another package and for one in another file of
the same package.

A default is evaluated in the **callee's scope**, left to right, after the
arguments the call passes:

- It may read the parameters **before** its own, bound to the values the call
  passes for them, explicitly or by their own defaults. An argument is
  evaluated once, however many defaults read it.
- It may not read its own parameter or a later one
  ([GALA-E0094](/docs/errors/gala-e0094/)).
- It may call its own function, but a call there that leaves out its parameter
  takes that parameter's default again, which never ends: `b int = f(1)` in
  `func f(a int, b int = f(1))` is an error, directly or through the defaults
  of other functions ([GALA-E0135](/docs/errors/gala-e0135/)). `f(1, 2)` is fine.
- The caller's locals are never visible to it. A package-level name it reads
  is the callee package's, even where a local of the caller has the same name.

```gala
val prefix = "hi"

func scale(a int, b int = a * 2) int = a + b
func greet(name string, greeting string = prefix) string = s"$greeting $name"

func main() {
    val a = 100
    val prefix = "LOCAL"
    Println(scale(1))       // 3: b is 1 * 2; the caller's a is not visible
    Println(greet("bob"))  // hi bob: the package-level prefix
}
```

Field defaults are stricter. The default of a struct field or a sealed case
field may not read any field of its own struct or case, before or after it
([GALA-E0098](/docs/errors/gala-e0098/)), as in Scala: `struct Rect(W int, H int = W)`
is an error. Compute such a field in a constructor function instead. No field
is in scope in a field default, so a type, a function or an import spelled like
a field keeps its meaning there: `Retry Retry = Retry(3)` calls the type's
constructor. A package-level val or var spelled like a field is an error too
(GALA-E0098): the default would read the val where the field was almost
certainly meant.

Expression functions also support defaults:

```gala
func greet(name string, greeting string = "Hello") string = s"$greeting, $name!"
```

A default is checked against the parameter's declared type exactly as an explicit
argument would be. For a function-typed parameter, that means a lambda default
takes its parameter and result types from the declaration, and `nil` is a valid
default:

```gala
func shout(s string, decorate func(string) string = (x) => x + "!") string = decorate(s)
func run(hook func() int = nil) int = if (hook == nil) 0 else hook()

struct Backend(
    Name         string,
    Origin       func() Tuple[int, int] = () => (0, 0),
    CursorReport func(int, int)         = (r, c) => {},
)
```

The compiler validates defaults at compile time:
- Default expression type must match the parameter type
- Parameters with defaults must be contiguous at the end of the parameter list

### Evaluation Order

GALA evaluates expressions strictly **left to right**, as Scala and Kotlin do:

- the left operand of a binary operator before the right one;
- a call's receiver, then its arguments in the order they are written (named
  ones included; see [Named Arguments](#named-arguments)), then the defaults
  of the parameters it leaves out, in parameter order;
- the parts of an interpolated string, and the elements of a tuple, collection
  or struct literal, from left to right.

An operand is evaluated completely before the next one starts, so a later
operand's side effect is never visible to an earlier one, even when the later
operand is a `match` or `if` expression:

```gala
var counter = 1

func bump() int {
    counter = counter + 10
    counter
}

func main() {
    Println(counter + bump())  // 12: counter is read before bump() runs
    Println(counter)           // 11
}
```

`&&` and `||` evaluate their right operand only when it decides the result.

### Self Tail Calls

A plain function (no receiver) that calls itself in tail position compiles to a loop,
so the recursion runs in constant stack space, however deep it goes. The body is an
`if`-expression or a `match`, or a block that ends in one after leading statements; a
tail position is a branch or arm value, an `if` or `match` nested there, or the trailing
expression of an arm's block:

```gala
func sumTo(n int, acc int) int = if (n <= 0) acc else sumTo(n - 1, acc + n)

func total(xs List[int], acc int) int = xs match {
    case Cons(x, rest) if x > 0 => total(rest, acc + x)
    case Cons(_, rest) => total(rest, acc)
    case _ => acc
}
```

Each iteration evaluates the subject, the guards and the pattern bindings again, and
the arguments of a tail call all read the old parameter values before any parameter is
reassigned, exactly as the recursion would. A closure that keeps a parameter or a
binding keeps its own iteration's value.

A tail call stays a real call when its arguments are named or spread, or hold a
closure; when it is a generic call that infers another instantiation; and when a name
declared on the way to it (a local, a pattern binding) is one of the parameters, the
function or a type the step names. Methods, mutual recursion and an arm that holds a
`use` keep the recursion too, as does a function whose only tail calls are in block
branches of an `if`.

### Higher-Order Functions
Functions are first-class values:

```gala
func apply(x int, f func(int) int) int = f(x)

func main() {
    val double = (x int) => x * 2
    val result = apply(5, double) // result = 10
}
```

### By-Name Arguments (Thunk Sugar)
When a parameter's expected type is a **zero-arg** function type (`func() T` or
void `func()`), you can pass a plain expression where a lambda is expected — it
is automatically lifted into `() => expr` and evaluated lazily each time the
thunk is called. This is what lets `Try` and `Future` read like direct calls:

<!-- doc-check: fragment -->
```gala
func runTwice(body func() int) int = body() + body()

func main() {
    val a = runTwice(compute())        // sugar — lifted to () => compute()
    val b = runTwice(() => compute())  // explicit form; identical

    val f = Future(loadFromDB(id))     // same as Future(() => loadFromDB(id))
    val r = Try(parseConfig(path))     // same as Try(() => parseConfig(path))
}
```

The type parameter is inferred from the lifted expression's own type
(`Future(compute())` where `compute() int` yields `Future[int]`). The lift is
purely additive: an argument that is already a function value is passed through
untouched. So is a value of a named function type (`type Getter func() int`,
`type Action func()`) whose function type is the slot's, however it is reached —
a variable, a field, a call, a conversion: a `Getter` for a `func() int`, an
`Action` for a `func()`. Where the slot's function type is another, the value is
the thunk's result: a `Getter` for a `func() Getter`, or for a `func() T` whose
`T` is not yet inferred, as for a type's `Apply` (`Try(g)` is a `Try[Getter]`,
while a generic function that infers its `T` from `g` binds it from `g`'s
function type).
A `T` the slot names that is the enclosing function's own type parameter is
known, not left to infer: in `func h[U any](g GThunk[U]) Try[U] = Try(g)`, `g`
is the `func() U` itself. A generic call filling the slot is typed by it: with
`func run[T any](f GThunk[T]) T`, `Try(run(f))` filling a `Try[GThunk[int]]`
binds `run`'s `T` to `GThunk[int]`, so `f` is a by-name value of it, and filling
a `Try[int]` binds it to `int`, so `f` is passed as the function.
A result or `val` of the thunk type itself takes no value by name, so only
the first reading fits it: `func k(f GThunk[int]) GThunk[int] = run(f)` binds
`T` to `GThunk[int]`, so `f` is a by-name value of it.
Multi-argument function parameters still require an explicit lambda.

### Variadic Functions
```gala
func sum(numbers ...int) int {
    var total = 0
    var i = 0
    for ; i < numbers.Size() ; {
        total = total + numbers[i]
        i = i + 1
    }
    return total
}
```

### Methods
```gala
type Box[T any] struct { Value T }

func (b Box[T]) GetValue() T = b.Value
func (b Box[T]) Transform[U any](f func(T) U) Box[U] = Box[U](Value = f(b.Value))
```

A method's type parameter named like one of its receiver's (`func (b Box[T]) Fold[T any](...)`)
is the receiver's: a call may write its type argument (`Box(3).Fold[int](...)`), and writing
another one than the receiver's (`Box(3).Fold[float64](...)`) is [GALA-E0146](/docs/errors/gala-e0146/).
Give the type parameter a name of its own (`Fold[R any]`) for a method that takes another type.
Its method value takes the receiver's type argument (`val f = Box(3).Fold`), and the
method's constraint is the parameter's: `func (b Box[T]) Same[T comparable](o T) bool = b.V == o`
compares with `==`, and is called on a receiver whose type argument satisfies it.

#### Receivers
A receiver can never be rebound. `p = ...`, a compound assignment and
`for _, p = range ...` are compile errors, `cannot assign to receiver p`
(`p++` is `cannot increment/decrement receiver p`), whose hint is ``a receiver cannot be rebound; copy it into a local `var` (`var c = p`) if you need a mutable copy``.
This holds for value and pointer receivers alike; there is no `var` receiver,
and `val` on a receiver is allowed but redundant. Like a parameter, a receiver
has no address: `&p` is [GALA-E0076](/docs/errors/gala-e0076/). A pointer receiver
is already a pointer, and the address of one of its fields (`&p.count`) is a
plain `*T`.

Mutation *through* the receiver is unaffected: a method may write the
receiver's `var` fields and call its mutating methods. Through a pointer
receiver the change reaches the caller; through a value receiver it changes
the method's own copy.

```gala
struct Counter(var N int)

func (c *Counter) Bump() {
    c.N = c.N + 1      // OK: writes a `var` field through the receiver
}

func (c Counter) Clamped() Counter {
    // c = Counter(0)  // Error: cannot assign to receiver c
    var out = c        // a changing copy is a local `var`
    if (out.N < 0) {
        out = Counter(0)
    }
    out
}
```

## 4. Types and Structs {#4-types-and-structs}

### Shorthand Struct Declaration
```gala
struct Person(name string, age int, var score int)
```

### Block Struct Declaration

A field takes no Go struct tag ([GALA-E0085](/docs/errors/gala-e0085/)): JSON and YAML keys are set on `Codec[T]`.

```gala
type Person struct {
    Name string    // Immutable
    age  int       // Immutable
    var Score int  // Mutable
}
```

### Struct Construction

<!-- doc-check: fragment -->
```gala
val p1 = Person{Name: "Alice", Age: 30}   // Named fields (Go-style)
val p2 = Person("Bob", 25)                 // Positional (Functional-style)
val p3 = Person(age = 20, name = "Charlie") // Named arguments
```

A named argument that names no field is [GALA-E0045](/docs/errors/gala-e0045/), for a shorthand or block-form struct, and for a Go struct whose fields the Go type info lists. A struct declared in a hand-written `.go` file of the package itself (`package main` included) is built with named arguments as a Go composite literal, like an imported Go struct: `Bag(Items = go_interop.SliceOf("a"), Score = (n) => n * 2)`.

Outside its own package, a struct is constructible by call syntax only when every field the call sets is exported. For the shorthand form that is every field, since an omitted one takes its default in the same literal, so `lib.Box(1)` for `struct Box(N int, seen bool = false)` is [GALA-E0043](/docs/errors/gala-e0043/). Call a constructor function the package exports, or start from the zero value `lib.Box{}`.

For Go callers, which build a struct as a composite literal and so skip its defaults, an exported shorthand struct whose fields are all exported gets a constructor `New<T>(...)`: each field without a default is a parameter, and each field with one is an option, `With<T><Field>(v)`, applied over its default. `struct Cfg(Name string, Tries int = 3)` gives Go `NewCfg("a", WithCfgTries(5))`. It is not generated under a name the package already declares. See the [Go interop guide](/docs/go-interop/#shorthand-structs-have-go-constructors).

### Automatic Copy and Equal Methods

<!-- doc-check: fragment -->
```gala
val p1 = Person("Alice", 30)
val p2 = p1.Copy(age = 31) // p2 is Person("Alice", 31)
val same = p1.Equal(p2)    // false
```

A `Copy` override can be any expression, lambdas included. A lambda's parameter types come from the field's declared type, as with a named constructor argument: `calc.Copy(Op = (x) => x + 1)`.

A type may declare a `Copy` method of its own with parameters. A call with a positional argument, or one named after a parameter that is no field the calling package can name, calls that method. A call whose arguments all name fields still copies the value with those fields replaced.

#### Equality: `==` and `!=`

`==` is structural, and uses a type's `Equal` method when it has one, in generic and concrete code alike. `a == b` means `a.Equal(b)`, and `a != b` means `!a.Equal(b)`, for every type with an `Equal(other T) bool` method: every struct, sealed type and tuple, `Option`, `Either` and `Try`, the immutable collections, any type that declares its own `Equal`, and a Go type such as `time.Time` whose `Equal` takes the type itself. Values compare by value, as Scala's case classes do: `ListOf(1, 2) == ListOf(1, 2)` is `true`, and so is `==` on two structs whose `List` fields hold the same elements.

Where Go's `==` gives the same answer — a type of primitives only, through its fields, cases and type arguments, with no `Equal` of its own anywhere in it (`struct Point(x int, y int)`, `Option[int]`, `(int, string)`) — the comparison stays Go's `==` and costs nothing extra. A NaN equals nothing either way. Ordering is different: `Sorted`, `SortBy`, `TreeMap`/`TreeSet` keys, `CompareValues` and `CompareFloat` (and so the `Compare` of a named or opaque float type) order floats like Go's `cmp.Compare`, so a NaN sorts before every other value and a NaN tree key is found again. `==`, hash collections and the `test` package's `Less`/`Greater` assertions keep IEEE semantics, under which a NaN is unordered.

On a type parameter constrained by `comparable`, or by a Go interface that embeds `comparable`, `a == b` is true when Go's `==` is, or when the values' `Equal` method says so: a `List` passed as `T` compares by its elements, a struct or sealed type by value, a primitive and a pointer with Go's `==`.

A Go type compares with its `Equal` method when that method is in the value's own method set and its signature is exactly `Equal(T) bool`, `T` being the type itself: two `time.Time`s of the same instant in different locations are `==`. An `Equal` declared on the pointer only, or one that takes `*T` or another type, is not used, and `==` on that type stays Go's, in generic code as well.

`==` keeps Go's meaning where there is no `Equal`: pointers (`*T`, `Ptr[T]`, and so the mutable collections) compare by identity, interfaces as Go compares them, Go types with no `Equal(T) bool`, such as `time.Duration`, with Go's `==`, and `nil` checks as in Go. A struct *holding* a pointer compares with `Equal`, which compares what it points to.

Inside a type's own `Equal`, `==` on that same type, or on a type that holds it by value (`Option[T]`, a tuple, a `List[T]`), is Go's `==`, since lowering it would call the method being defined; on a type Go cannot compare it is [GALA-E0084](/docs/errors/gala-e0084/). A generic function that `Equal` calls is not inside it: `==` on its `comparable` type parameter calls `Equal` again. So a type's own `Equal` may not pass its type, or a type holding it by value, to a generic function or method as the type argument of a `comparable` type parameter; `same(p, o)` in `Point`'s `Equal` is [GALA-E0108](/docs/errors/gala-e0108/), and so is `Pair(p, o).Same()` for a `Pair[T comparable]`, or a function of the same file that `Equal` calls and that makes such a call. Pass the fields instead. `==` on values Go cannot compare and that have no `Equal` — a function, a Go slice or map, a Go type holding one, a `T any` — is GALA-E0084 too, and so is `==` on a struct, sealed type or tuple holding a function unless it declares its own `Equal`. With a literal on the left, `0 == a` calls `a.Equal(0)`. Go code that compares GALA values with its own `==` keeps Go's meaning.

### Type Aliases {#type-aliases}

`type X Y` declares an **alias**: a second name for an existing type, not a new type. The alias and its target are the same type and are interchangeable everywhere — a value of one *is* a value of the other, with no conversion and no separate identity.

<!-- doc-check: fragment -->
```gala
type MyString string
type Millis   int64
type Handler  func(Request) Response
type Coord    Point                    // Point is a struct in this package
```

Aliases transpile to Go type aliases (`type X = Y`), which is what makes them transparent: methods on the target are available through the alias, and an alias declared in one file is visible to every file in the same package.

An alias can take type parameters. `Conv[int, string]` below *is* `func(int) string`, so a lambda in its place is typed by it:

```gala
type Conv[A any, B any] func(A) B

struct Step[A any, B any](In A, Run Conv[A, B])

func main() {
    val step = Step(In = 3, Run = (x) => s"<$x>")   // x is int, the result string
    Println(step.Run(step.In))
}
```

A generic alias transpiles to a Go generic alias (`type Conv[A any, B any] = func(A) B`), which Go accepts from 1.24 on. The `go.mod` files `gala build` generates declare `go 1.25`, the oldest Go GALA supports.

#### Generic aliases {#generic-aliases}

A generic alias names every instance of its target at once. It can take any number of parameters, with constraints (`comparable`, an interface), fix some of the target's arguments, or name another alias:

<!-- doc-check: fragment -->
```gala
type Result[T any] Either[AppError, T]            // fixes the error type
type Pairs[K comparable, V any] Array[Tuple[K, V]]
type StrMap[V any] HashMap[string, V]               // partially applied
type Again[T any] Result[T]                         // alias of an alias
```

`Result[int]` *is* `Either[AppError, int]`: constructors take their type arguments from it (`func parse(s string) Result[int] = if (s == "") Left(AppError(1)) else Right(s.Size())`), a match on it sees `Either`'s variants, and it has `Either`'s methods, codec encoding and shareability at a concurrency boundary. A generic alias takes no methods at all, whatever it names, and neither does an alias of one (`type IntResult Result[int]`) — Go has no methods through a generic alias ([GALA-E0048](/docs/errors/gala-e0048/)). A wrong number of type arguments or an argument that breaks a constraint is reported by the Go compiler, mapped to the GALA line.

#### What an alias can do {#what-an-alias-can-do}

| Use | Example | Notes |
|---|---|---|
| Annotate a type | `val s MyString = "hello"` | The alias stands wherever the target does |
| Convert | `Millis(v)`, `MyString(s)` | The ordinary [type conversion](#type-conversions) — `Millis(v)` *is* `int64(v)` |
| Construct, when the target is a struct | `Coord(1, 2)`; `Twin(1, 2)` for `type Twin[T any] Pair[T]` | Reaches the target's fields, so named and positional construction both work. A generic alias infers its type arguments from the fields and the expected type, as the struct does (`Twin(1, 2)` is a `Twin[int]`) |
| Carry a generic instantiation | `type IntPair Pair[int]` then `IntPair(1, 2)` | The alias names the instantiation; do not re-apply type arguments. It takes no methods — see below |
| Take methods, when the target is a **plain local type** | `func (c Coord) Sum() int = c.X + c.Y` | Legal because the receiver base type `Point` is declared in this package |

#### What an alias cannot do {#what-an-alias-cannot-do}

**It cannot take a method unless its target is a plain type declared in this package.** The receiver base type is the *target*, and Go accepts a method only on a plain, locally declared type — so a built-in, an imported type, an unnamed composite (slice, map, func), an instantiated type and any generic alias are all [GALA-E0048](/docs/errors/gala-e0048/):

<!-- doc-check: fragment -->
```gala
type Millis int64
func (d Millis) Value() int64 = int64(d)     // built-in target

type Dur time.Duration
func (d Dur) Ticks() int64 = 1               // imported target

type Handler func(Request) Response
func (h Handler) Name() string = "h"         // unnamed composite

type IntPair Pair[int]
func (p IntPair) First() int = p.A           // instantiated type

type Box[T any] Cell[T]
func (b Box[T]) Show() string = "box"         // generic alias, whatever it names
```

The alias chain is followed to its end, so `type A int64; type B A` makes a method on `B` illegal for the same reason. A pointer target is fine when it points at a local type — `type PP *Point` puts the method on `Point`.

Declare an [opaque type](#opaque-types) when you need methods of your own:

```gala
opaque type Millis int64

func (m Millis) Seconds() float64 = float64(m) / 1000.0
```

**It does not create a distinct type.** An alias cannot be matched, overloaded or type-switched apart from its target, and it does not make an illegal assignment illegal — `MyString` and `string` are one type. For a separate identity, declare an [opaque type](#opaque-types).

> **Note:** Type aliases are generally not recommended. Prefer using the original type directly — it keeps code clearer and avoids indirection. Type aliases are mainly useful for Go interop scenarios where you need to bridge between GALA and existing Go type names, or when mixing `.gala` and `.go` files in the same package (where GALA type aliases avoid dot-import conflicts with Go type alias declarations).

#### Alias or single-field struct {#alias-or-single-field-struct}

To give a value a name of its own, choose between an alias and a struct with one field. They differ in what the compiler checks and in what a codec writes:

| | `type UserID int64` | `struct UserID(Value int64)` |
|---|---|---|
| Distinct type | No — an `int64` is accepted where a `UserID` is expected | Yes — an `int64` is not a `UserID` |
| Methods of its own | No — [GALA-E0048](/docs/errors/gala-e0048/) | Yes |
| Arithmetic and ordering | Yes — `id + 1`, `a < b` | No — Go rejects `+` and `<` on a struct; use `.Value` |
| `HashMap` key | Yes, hashed as its target | Only with a `Hash() uint32` method ([`Hashable`](/docs/immutable-collections/#hashable-interface)); without one, `Put` panics with `cannot hash type main.UserID: ... must be a primitive or implement std.Hashable interface` |
| JSON / YAML field, `SnakeCase()` | The bare value: `{"user_id":42}`, `user_id: 42` | An object: `{"user_id":{"value":42}}`, `user_id:` over a nested `value: 42` |

```gala
package main

import (
    "martianoff/gala/json"
    "martianoff/gala/yaml"
)

type UserID int64

struct AccountID(Value int64)

struct Login(UserID UserID, AccountID AccountID)

func main() {
    val login = Login(42, AccountID(7))
    Println(json.Codec[Login](json.SnakeCase()).Encode(login).Get())
    // {"user_id":42,"account_id":{"value":7}}
    Println(yaml.Codec[Login](yaml.SnakeCase()).Encode(login).Get())
    // user_id: 42
    // account_id:
    //   value: 7
}
```

Pick the alias to keep a plain value on the wire; pick the struct for a type a bare `int64` cannot pass for, or one with methods. The two encode differently, so switching breaks documents already written: `{"user_id":42}` read as the struct form is `Failure(json at pos 11: expected '{')`.

An [opaque type](#opaque-types) combines the two: a type a bare `int64` cannot pass for, with methods and operators, that is still written as the bare value.

### Opaque Types {#opaque-types}

`opaque type X Y` declares a **new, distinct type** whose values are represented exactly like values of `Y`, its *underlying type*. It transpiles to a Go defined type (`type X Y`), so it costs nothing at run time.

```gala
package main

opaque type UserID int64
opaque type Millis int64

func (m Millis) Seconds() float64 = float64(m) / 1000.0

func lookup(id UserID) string = s"user ${int64(id)}"

func main() {
    val id = UserID(42)              // construct: a conversion
    val raw = int64(id)              // unwrap: a conversion
    val wait = Millis(1500) + 500    // the underlying type's operators, on Millis
    Println(lookup(id), raw, wait > Millis(1000), wait.Seconds())
    // user 42 42 true 2
}
```

**Distinct.** `UserID`, `int64` and another `opaque type OrderID int64` are three types. A value never converts implicitly between an opaque type and its underlying type, or between two opaque types — at an argument, a `val` / `var` declaration or assignment, a return, or a constructor field — and GALA reports [GALA-E0064](/docs/errors/gala-e0064/) with the conversion to write:

<!-- doc-check: error GALA-E0064 -->
```gala
package main

opaque type UserID int64

func lookup(id UserID) string = s"user ${int64(id)}"

func main() {
    val raw int64 = 42
    Println(lookup(raw))      // error: write lookup(UserID(raw))
}
```

Untyped constants still mix, as in Go: `id == 42`, `lookup(7)`, `val zero Millis = 0` and `wait + 500` are all fine.

**Conversion is unrestricted.** `UserID(n)` and `int64(id)` are ordinary conversions, legal in every package, so an opaque type keeps IDs and units apart but does **not** hide its representation: any caller can build a `UserID` from any `int64`. A value that must be impossible to build without a check is a struct with a private field and a constructor function (see the comparison below). Converting one opaque type straight into another, `OrderID(userID)`, is [GALA-E0063](/docs/errors/gala-e0063/); when the change of kind is intended, go through the underlying type: `OrderID(int64(userID))`.

**Operators** come from the underlying type and work on the opaque type itself: `+`, `-`, `<`, `==` on two `Millis` give a `Millis` (or a `bool`). Whether `Millis * Millis` means anything is up to you.

**Methods.** An opaque type starts with no methods: those of its underlying type are **not** inherited — `opaque type Timeout time.Duration` has no `.Seconds()`. Declare methods in GALA, or in a hand-written `.go` file of the same package. A `String() string` method makes the type a `fmt.Stringer`, used by `Println` and string interpolation.

**Hash and Compare are generated**, so an opaque type works as a `HashMap` or `HashSet` key and in `TreeSet`, `TreeMap` and `Sorted()`: `Hash() uint32` for every opaque type, and `Compare(other T) int` (which makes it an `Ordered[T]`) for every one except those over `bool`. Each is skipped when the type already declares it, in GALA or in a `.go` file of the package. `==` is Go's, unless the type declares `Equal(other T) bool`, which `==` then calls. Hover, completion and `gala doc` list the generated methods, marked *synthesized*.

```gala
package main

import . "martianoff/gala/collection_immutable"

opaque type UserID int64

func main() {
    val names = EmptyHashMap[UserID, string]().Put(UserID(2), "bo").Put(UserID(1), "al")
    Println(names.Get(UserID(1)), ArrayOf(UserID(3), UserID(1), UserID(2)).Sorted())
    // Some(al) Array(1, 2, 3)
}
```

**Underlying types.** An opaque type is declared over a scalar; anything else is [GALA-E0062](/docs/errors/gala-e0062/):

| Underlying type | Allowed |
|---|---|
| `bool`, `string`, every integer and floating-point kind, `rune`, `byte` | Yes |
| An alias that names one of those | Yes |
| A Go named scalar (`time.Duration`, `os.FileMode`) | Yes — its methods are not inherited |
| Another opaque type | No — declare it over the underlying type instead |
| A struct, a sealed type, a GALA collection | No — a distinct type over it loses all of its methods |
| A Go slice, map, pointer or channel; an interface; a function type | No |
| A bare type parameter (`opaque type Box[T any] T`) | No |

**Encoding.** A JSON or YAML codec writes an opaque type as its underlying value — as a struct field, inside an `Option`, `Array` or `List`, and as a `HashMap` key (over `string`) or value — including an opaque type declared in another package or instantiated with phantom type arguments, and as the root value (`json.Value[UserID]().Encode(UserID(42))` is `42`). `struct User(Id UserID)` is `{"id":42}`.

**Pattern matching.** `case UserID(n)` unwraps an opaque value and matches its
one sub-pattern against the underlying value: `n` binds an `int64`,
`UserID(0)` compares it with a literal, `UserID(_)` ignores it. Any other number
of sub-patterns is [GALA-E0065](/docs/errors/gala-e0065/). On an `any`, interface or type-parameter
subject the pattern first checks the value is a `UserID` — a plain `int64` is
not — and a phantom-typed one must spell its type arguments,
`case Id[User](n)`. Literal patterns, stable identifiers (`val Admin Role = 1`
then `case Admin`) and type patterns (`case u: UserID`) work as for any type. An opaque type is not sealed,
so a match on one ends in `case _`.

```gala
package main

opaque type UserID int64

func describe(id UserID) string = id match {
    case UserID(0) => "nobody"
    case UserID(n) if n < 0 => s"invalid $n"
    case UserID(n) => s"user $n"
    case _ => "unreachable"
}

func main() {
    Println(describe(UserID(0)), describe(UserID(7)))   // nobody user 7
}
```

**Phantom type parameters.** An opaque type may take type parameters that its
underlying type does not use, so one declaration gives each entity its own ID
type. `Id[User]` and `Id[Order]` are both an `int64` at run time, but neither
passes for the other ([GALA-E0064](/docs/errors/gala-e0064/)), and converting one
into the other directly is [GALA-E0063](/docs/errors/gala-e0063/):

```gala
package main

struct User(Name string)
struct Order(Total int)

opaque type Id[T any] int64

func (i Id[T]) Next() Id[T] = i + 1

func orderTotal(id Id[Order]) int = int(id) * 10

func main() {
    val ada = Id[User](1)
    Println(ada.Next(), orderTotal(Id[Order](7)), orderTotal(Id[Order](int64(ada))))
    // 2 70 10
}
```

A bare type parameter cannot be the underlying type itself:
`opaque type Box[T any] T` is [GALA-E0062](/docs/errors/gala-e0062/).

An opaque type is declared at the top level of a file; `opaque` is a keyword. Its zero value is the underlying zero value (`UserID(0)`); use `Option[UserID]` for "no ID".

#### Alias, opaque type or private-field struct {#alias-opaque-type-or-private-field-struct}

| | `type UserID int64` | `opaque type UserID int64` | `struct Email(v string)` |
|---|---|---|---|
| Distinct from the underlying type | No — it *is* `int64` | Yes ([GALA-E0064](/docs/errors/gala-e0064/)) | Yes |
| Methods of its own | No ([GALA-E0048](/docs/errors/gala-e0048/)) | Yes | Yes |
| Operators and ordering | Yes | Yes, on the opaque type | No |
| Who can build one | Anyone — it is an `int64` | Anyone: `UserID(n)` in every package | Only its own package; others call the constructor function it exports |
| Unwrapping | Nothing to unwrap | `int64(id)` | Only through a method its package exports |
| `HashMap` key, `Sorted` | Yes | Yes (generated `Hash` / `Compare`) | Only with `Hash` / `Compare` methods |
| JSON / YAML | The bare value | The bare value | An object, decodable only through `Validate` ([private fields](/docs/json/#structs-with-private-fields)) |
| Run-time cost | None | None | A struct, with an `Immutable` box per field |

Use an alias to give an existing type a second name (mostly for Go interop), an opaque type for IDs, units and other values that must not be mixed up, and a struct with a private field for a value that must be valid by construction — an email address, a non-empty name.

### Sealed Types (Algebraic Data Types)

```gala
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
    case Point()
}

val c = Circle(3.14)
val desc = c match {
    case Circle(radius) => f"radius=$radius%.2f"
    case Rectangle(w, h) => f"$w%fx$h%f"
    case Point() => "point"
}
```

A zero-field variant needs no parentheses in its declaration, a pattern or an expression: `case Point` in the declaration, `case Point =>` in a match and `val p = Point` mean the same as with `()`. A generic one takes its type arguments from the slot it fills (`val s Option[int] = None`).

A variant is a constructor and a pattern, not a type: `Circle(3.14)` is a `Shape`. Naming a variant where a type is expected — `func radius(c Circle)`, `Array[Some[int]]`, `case c: Circle` — is [GALA-E0061](/docs/errors/gala-e0061/); take the sealed type and match on the variant.

A variant has at most 10 fields, the widest std tuple its extractor returns them in ([GALA-E0072](/docs/errors/gala-e0072/)); group related fields into a struct.

Generic sealed types:
```gala
sealed type Result[T any] {
    case Ok(Value T)
    case Err(Error error)
}
```

### Default Values {#default-values}

Where GALA code needs a value of a type and none is written, it uses the
type's **default value**: an uninitialized `var x T`, and a field a
construction leaves out, in a brace literal or a call.

- A sealed type's default value is its `default case`, built with its fields'
  declared defaults (`Option`'s is `None`); a sealed type without a default
  case has none.
- A struct's default value has each field at its declared default, or at its
  field type's default value.
- Every other type's default value is Go's zero value: numbers, strings,
  collections, slices, maps, pointers, functions, Go types and type
  parameters.

```gala
sealed type Light {
    case Off()
    default case On(Power int = 30, Room string = "Living")
}

struct Home(Name string, L Light, Rooms int = 1)

func main() {
    var l Light
    val h = Home{Name: "flat"}
    Println(l, h.L, h.Rooms)   // On(30, Living) On(30, Living) 1
}
```

A type with no default value (`Try`, `Either`, a sealed type without a default
case, or a struct holding one) must be given a value: GALA never creates one
implicitly ([`GALA-E0075`](/docs/errors/gala-e0075/)). A field private to another package's struct is that
package's to set, with a constructor it exports; a construction elsewhere
leaves it at Go's zero value. Only a value Go creates by
itself (a fresh slice slot, a missed map lookup, decoding) holds a Go zero
value no default case built.

## 5. Interfaces {#5-interfaces}

```gala
type Shaper interface {
    Area() float64
}

struct Rect(width float64, height float64)
func (r Rect) Area() float64 = r.width * r.height
```

A method spec of an interface cannot declare type parameters of its own, as in `Map[T any](f func(string) T) T`: a Go interface method cannot have them, and a call through an interface is dispatched at run time, so there is no set of instantiations to generate ([GALA-E0086](/docs/errors/gala-e0086/)). Put the type parameter on the interface (`type Named[T any] interface { ... }`), or write the operation as a generic function that takes the interface value.

### Interface Literals {#interface-literals}

An interface literal builds a value of an interface from functions, one per method, without declaring a struct. Call the interface by name and give each method as a named argument:

```gala
package main

struct User(Id int, Name string)

type UserRepo interface {
    Find(id int) Option[User]
    Count() int
}

func main() {
    val repo = UserRepo(
        Find = (id) => When(id == 1, User(1, "Ada")),
        Count = () => 1,
    )
    Println(repo.Find(1), repo.Count())
}
```

- **Every method, by name, once.** A left-out, unknown or positional argument is an error ([GALA-E0078](/docs/errors/gala-e0078/)), and a repeated one is [GALA-E0136](/docs/errors/gala-e0136/).
- **Lambda types come from the method**, so `(id) => ...` needs no annotation. A method value such as `mem.Find` works too.
- **Generic interfaces** take their type arguments as written, `Box[string](Get = () => "s")`, or from the expected type.
- **A method with a Go result list** (`(int, error)`) takes a lambda returning the GALA value of those results, a `Try[int]`. **A variadic method's** last parameter reaches the function as a slice.
- **Go interfaces** work the same way: `fmt.Stringer(String = () => "hi")`, `io.Writer(Write = ...)`, `sort.Interface(...)`.
- A literal cannot implement an unexported method of another package's interface, or a Go interface that is generic or uses a type GALA cannot spell exactly (`context.Context`'s channel).

A literal is an ordinary interface value: like any interface value it cannot be captured by a `Future` body ([GALA-E0037](/docs/errors/gala-e0037/)), and it compares equal only to itself. Interface literals are how tests fake dependencies: see the [Dependency Injection guide](/docs/dependency-injection/).

## 6. Control Flow {#6-control-flow}

### If Statement and Expression

<!-- doc-check: fragment -->
```gala
val status = if (score > 50) "pass" else "fail"
```

### Match Expression
A default case is required unless the arms cover every value: all variants of a sealed type, both `true` and `false` of a `bool`, or of a Go named type over it that is matched itself (a field of a GALA type, the result of a GALA function and a dot-imported type still need a default, as does a type with a method `Equal(T) bool`), or an unguarded arm that matches anything — `case _`, a plain binding (`case n`, or a capitalized name that is neither a value in scope nor a variant or extractor the value is tested for), a tuple pattern of the subject's arity made only of wildcards, bindings and nested such tuples (`case (_, _, err)` over a `Tuple3`), or a typed pattern of the subject's own predeclared or GALA type that is not an interface (a Go type is not counted) (`case n: int` over an `int`). A variant is covered only when its cases match every value of its fields: `case Some(0)` covers part of `Some`, and a guarded case covers nothing ([GALA-E0002](/docs/errors/gala-e0002/)). A typed sub-pattern of a field's own type covers the field only when that type is a predeclared type other than `error` or `any`, or a GALA type that is not an interface: over an interface field or a type parameter a typed pattern does not match nil, and every other field type, such as a pointer, function, slice, map or Go type, is not counted (`Some(d: time.Duration)` needs `case Some(d)` or a default).

Cases are tried in the order they are written, and the first that matches wins. A case after an unguarded case that matches every value can never run, and is rejected ([GALA-E0141](/docs/errors/gala-e0141/)). Write the catch-all last; a guarded case is not one. The same holds in a partial-function literal `{ case ... }`, where a typed or tuple pattern counts only when the expected function type gives the parameter's type.

<!-- doc-check: fragment -->
```gala
val result = x match {
    case 1 => "one"
    case 2 => "two"
    case n => s"Value is $n" // matches every value
}

// Boolean exhaustive match
val desc = flag match {
    case true  => "enabled"
    case false => "disabled"
}
```

**Precedence:** `match` binds tighter than every operator, unlike in Scala. Its subject is the operand directly before it, together with that operand's own calls, selectors and indexes. So `a + b match { ... }` means `a + (b match { ... })`, and `!ok match { ... }` means `!(ok match { ... })`. Parenthesize a subject that contains an operator:

```gala
package main

func main() {
    val whole = (1 + 2) match {
        case 3 => 10
        case _ => 20
    }
    val rightOnly = 1 + 2 match { // the subject is 2
        case 3 => 10
        case _ => 20
    }
    Println(whole, rightOnly) // 10 21
}
```

A `match` used as a statement (its value discarded) is side-effect dispatch: its arms need not share a type, and each arm is a statement. An arm may make a call, assign or do nothing, but an arm that is, or in braces ends in, a plain value (a literal, name, operator expression or lambda) is rejected as evaluated but not used.

#### Stable Identifiers (Constants in Patterns)
A capitalized identifier in a `case` pattern that names a value in scope (a local or package `val`/`var`, a parameter, a binding of an enclosing arm, or a `const`/`var` from a hand-written `.go` file of the same package) compares with `==` instead of binding. A qualified name such as `math.MaxInt8` always compares. The arm compares as `==` does: a value with an `Equal` method — a struct, a collection, an `Option` — matches when it is `Equal` to the subject, and a value that cannot be compared at all, such as a function, is [GALA-E0084](/docs/errors/gala-e0084/). Lowercase identifiers never compare with a value: they bind (unless they name a variant of the matched sealed type or a zero-field extractor), so compare against a lowercase value with a guard. A name cannot appear twice in one pattern (`case (X, X)` is rejected), and a zero-field variant or extractor of the same name takes precedence.
```gala
type Environment string

val Development Environment = "development"

func mode(env Environment, limit Environment) string = env match {
    case Development     => "dev"       // env == Development
    case x if x == limit => "limit"     // lowercase value: use a guard
    case _               => "other"
}
```

#### Alternative Patterns
`p1 | p2 | …` matches when any alternative matches, at the top of a `case` or nested inside an extractor or tuple; a sealed match is exhaustive when its alternatives cover every variant. Alternatives bind no names: `case Some(n) | None()` is rejected ([GALA-E0071](/docs/errors/gala-e0071/)), so use `_` or one case per alternative. Parentheses in a pattern only group: `(p)` matches as `p` does, so `(x)` binds. In a pattern `|` is always an alternative, also inside parentheses; match a bitwise OR with a guard (`case n if n == (FlagA | FlagB)`) or a named `val`. Parenthesize an alternative that uses `+`, `-` or `^`: `case (1 + 1) | 3`.
```gala
package main

func mode(m string) string = m match {
    case "debug" | "development" => "dev"
    case "prod" | "production"   => "prod"
    case _                       => "unknown"
}

func size(o Option[int]) string = o match {
    case Some(1 | 2 | 3)  => "small"
    case Some(_) | None() => "other"
}

func main() {
    Println(mode("debug"), size(Some(2)))
}
```

#### Named Sub-Patterns
In a pattern on a sealed variant or a struct, `Field = p` matches `p` against the field of that name, as a named argument fills it at construction. Positional sub-patterns come first, and a field given neither way matches anything:

```gala
package main

sealed type Shape {
    case Circle(Radius int)
    case Rect(Width int, Height int)
}

func height(s Shape) int = s match {
    case Circle(Radius = r)          => 2 * r
    case Rect(Height = h, Width = _) => h
}

func describe(s Shape) string = s match {
    case Rect(1, Height = 1) => "unit square"
    case Rect(Height = 0)    => "flat"
    case _                   => "other"
}

func main() {
    Println(height(Rect(1, 2)), describe(Rect(5, 0)))
}
```

A field left out counts as `_` for exhaustiveness, so `Circle(Radius = r)` and `Rect(Height = h)` cover `Shape`. Naming a field that does not exist, matching a field twice, writing a positional sub-pattern after a named one, or naming fields of an extractor with its own `Unapply` or of a sequence is [GALA-E0073](/docs/errors/gala-e0073/). A pattern on a struct from another package can read only its exported fields ([GALA-E0154](/docs/errors/gala-e0154/)); a sealed case may bind any of its fields.

#### Type-Based Pattern Matching

<!-- doc-check: fragment -->
```gala
val res = x match {
    case s: string => s"Found string: $s"
    case i: int    => s"Found int: $i"
    case _         => "Unknown type"
}
```

A match on a value of a type parameter or an interface type whose arms are type patterns without a guard, `_` arms and bindings is one Go type switch: the value is boxed once, and that box is not a heap allocation, so a generic `func hash[T any](v T)` that dispatches on `case i: int` hashes an `int` without allocating. An arm of an interface type (`case h: Hashable`) still boxes the value it binds. The arms still match in order, and a value held in an `Immutable`, or the error of a recovered panic, is matched by what it holds, as with any type pattern.

A wildcard type argument, `case w: Wrap[_]`, matches any instantiation of a generic struct, at the top level or nested in another pattern (`case Failure(e: Tagged[_])`, `case Some(w: Wrap[_])`, a tuple element, a struct field, a sequence element). The binding has the type of the value being matched: its fields can be read when that type is an instantiation, and an interface's methods when it is an interface such as `error`. On a value typed `any`, or of a type parameter, `Wrap[_]` of a generic struct or sealed type matches every instantiation too, and the binding keeps that type: the instantiation's type arguments are not known there, so reading a field of `Wrap` through it, or calling one of its methods that the subject's type does not have (a type parameter's constraint may provide one), is [GALA-E0147](/docs/errors/gala-e0147/). Write the type arguments (`case w: Wrap[int]`) to read its members. Any other generic type there (an interface, an opaque type, an alias of another generic type, a Go type) is asserted as `Wrap[any]`, which matches only a `Wrap[any]`.

#### Struct Patterns on Interface Values
A struct pattern also matches a value whose static type is an interface — `any`, `error`, an interface the program declares, a Go interface — or a type parameter. The arm matches when the value holds that struct, and binds its fields:

```gala
struct NotFound(Key string)

func (e NotFound) Error() string = s"not found: ${e.Key}"

func describe(err error) string = err match {
    case NotFound(k) => s"missing $k"
    case _           => err.Error()
}
```

A struct the interface can never hold — one missing a method of the interface, or declaring it with a pointer receiver — is a compile error rather than an arm that never matches. A generic struct names its type arguments, `case Box[int](v)`, since Go can only check for one instantiation, and so does a tuple: `case Tuple[int, string](1, s)`, not `case (1, s)`. A tuple of wildcards only, `case (_, _)`, matches a tuple of that arity whatever its element types; on an interface no tuple implements, such as `error`, any tuple pattern is a compile error.

A sealed variant or an extractor works the same way: the arm first checks that the value holds the type its `Unapply` takes. A zero-field variant of a non-generic sealed type needs no parentheses here either — `case Square` is `case Square()`, at the top level, nested (`case Wrap(Square)`) or with a guard, also when it is qualified (`case shapes.Square`) or dot-imported. A lowercase variant name still binds on such a subject.

```gala
sealed type Shape {
    case Circle(R int)
    case Square()
}

func describe(v any) string = v match {
    case Circle(r) => s"circle $r"
    case Square    => "square"
    case _         => "something else"
}
```

The bare form stops there. `case Circle` without its fields is [GALA-E0039](/docs/errors/gala-e0039/), as on a `Shape` subject — write `case Circle(_)`. So is `case None`, or any variant of a generic sealed type: an interface value can only be checked for one instantiation, so write it, `case None[int]()` or `case Some[int](n)`, match on a typed subject such as `Option[int]`, or use a lowercase name to bind the value.

#### Extractors and Unapply
```gala
type Even struct {}
func (e Even) Unapply(i int) Option[int] = if (i % 2 == 0) Some(i) else None[int]()

val parity = 42 match {
    case Even(n) => s"$n is even"
    case _       => "odd"
}
```

#### Sealed Views

A type with a method `MatchView() S`, where `S` is a sealed type, can be matched with `S`'s variants. When a case names one, the match reads the subject through `MatchView()`, once:

```gala
package main

// A maybe-absent int stored without Option's tag: a negative value is absent.
struct MaybeInt(raw int)

func (m MaybeInt) MatchView() Option[int] = When(m.raw >= 0, m.raw)

func describe(m MaybeInt) string = m match {
    case Some(n) => s"some $n"
    case None    => "none"
}

func main() {
    Println(describe(MaybeInt(7)), describe(MaybeInt(-1)))
}
```

The match is a match over `S`: binding types, guards, nested patterns, alternatives and exhaustiveness ([GALA-E0002](/docs/errors/gala-e0002/)) are those of an `S` value, and a bare `case None` is the variant, not a binding. The method is recognized by shape — no arguments, no type parameters, a sealed result — so it works for `Option`, `Either`, `Try` and your own sealed types, for generic types and pointer receivers. A match whose cases name none of the view's variants is an ordinary match over the subject. Once a match reads the view, a case that only applies to the subject (its own extractor, a literal, a typed pattern of another type) or a binding of the whole subject is [GALA-E0079](/docs/errors/gala-e0079/). Partial functions `{ case Some(n) => n }` read the view of their argument the same way. A sub-pattern decides for itself: `case Some(Some(n))` over an `Option[MaybeInt]` or `case (Some(a), None)` over two `MaybeInt`s reads the view at that position, while any other sub-pattern there (`case (Some(a), b)`) matches the value itself; exhaustiveness counts the view's variants for such a position, or the value's own constructors when a pattern of the value's own type shares it. `MatchView` is an ordinary method call: a small one is inlined by Go and allocates nothing. Keep it cheap and free of side effects, since a sub-pattern calls it each time a case tests that position.

#### Pattern Matching Filters (Guards)

A guard is a `bool`; one of another type is [GALA-E0089](/docs/errors/gala-e0089/).

<!-- doc-check: fragment -->
```gala
val res = x match {
    case i: int if i > 100 => "Large integer"
    case Person(name, age) if age < 18 => s"$name is a minor"
    case _ => "Other"
}
```

#### Sequence Pattern Matching
```gala
val arr = ArrayOf(1, 2, 3, 4, 5)
val res = arr match {
    case Array(head, tail...) => s"Head: $head, Tail size: ${tail.Size()}"
    case _ => "Empty"
}
```

### Monadic Binding (`bind` / `also`)

Inside a function whose result type is a monad `M`, `bind name = expr` unwraps `M` and binds the success value; the block lowers to a `FlatMap` chain, so every bound name stays in scope for later statements. `also` marks an *independent* clause: a `bind`+`also` group lowers through `Zip{N}` when the monad provides it — `Validated` (in the `validation` package) accumulates all errors, `Future` runs the clauses concurrently — and falls back to the sequential `FlatMap` chain for fail-fast monads (`Try`/`Option`/`Either`).

<!-- doc-check: fragment -->
```gala
// bind: each value stays in scope; the first Failure short-circuits.
func processOrder(id int) Try[Receipt] {
    bind o = fetchOrder(id)
    bind valid = validateOrder(o)
    bind payment = chargePayment(valid)
    Success(Receipt(o.Id, payment))
}

// also over Validated: report ALL invalid fields, not just the first.
func makePerson(name string, email string, age int) Validated[string, Person] {
    bind n = vName(name)
    also e = vEmail(email)
    also a = vAge(age)
    Valid(Person(n, e, a))
}
```

A Go call that returns `(T, error)` is already a `Try[T]` (see [Go functions that return several results](/docs/language-reference/#go-functions-that-return-several-results)), so `bind n = strconv.Atoi(text)` works directly inside a `Try` block.

Bound names are immutable `val`s. `bind`/`also` work over any user-defined monad that defines `FlatMap[U](f func(T) M[U]) M[U]`; a type without `FlatMap` is rejected with a clear compiler error. See [`bind` / `also` notation](https://github.com/martianoff/gala/blob/master/docs/BIND_NOTATION.MD) for the full specification and the user-monad extension guide.

### For Statement

<!-- doc-check: fragment -->
```gala
for i := 0; i < 10; i++ {
    Println(i)
}

for count < 5 {
    count++
}

for _, v := range items {
    Println(v)
}
```

`range` takes what Go ranges over: a Go slice, array, map, string, integer, channel or function. A GALA collection is a struct, so `range` over an `Array`, `List` or `HashMap` is [GALA-E0133](/docs/errors/gala-e0133/); call its `ForEach`, `ZipWithIndex()` or `FoldLeft` instead.

### Break and Continue

`break` leaves the innermost enclosing `for` loop and `continue` advances it, as in Go. Both also work in an arm of a `match` used as a statement inside the loop:

```gala
for i := 0; i < 6; i++ {
    i match {
        case 1 => continue      // skips the rest of this iteration
        case 4 => { break }     // leaves the loop
        case _ => Println(i)
    }
}
// Prints 0, 2, 3
```

A `return` in such an arm, `case 1 => return x` or `case 1 => { return x }`,
likewise returns from the enclosing function.

So do `break`, `continue` and `return` in an arm of a `match`, or a branch of an if-expression, that a local `val` or `var` is initialized with — one name, or a tuple destructuring `val (a, b) = ...` — or a variable is assigned (`val x = i match { case 2 => break ... }`): the other arms give `x` its value.

They must reach a loop written around them in the same function. Outside any loop, inside a lambda (a separate function, even when written in a loop), inside an arm of a `match` or a branch of an if-expression whose value is used otherwise (`Println(i match { case 2 => break ... })`), or used as a value, `break` and `continue` are an error: [GALA-E0059](/docs/errors/gala-e0059/). A `return` in such a value is [GALA-E0069](/docs/errors/gala-e0069/).

## 7. Functional Features {#7-functional-features}

### Lambda Expressions

A lambda is the only function value: Go's function literal, `func(x int) int { ... }`, is [GALA-E0117](/docs/errors/gala-e0117/), and is written `(x int) int => { ... }`. An assignment or an increment is a statement, so it needs a block body: `(x) => { total += x }`, not `(x) => total += x` ([GALA-E0155](/docs/errors/gala-e0155/)).

<!-- doc-check: fragment -->
```gala
val f = (x int) => x * x

// Inferred parameter types
val doubled = opt.Map((x) => x * 2)

// Inferred from a val of function type
val apply = (h func(string) string) => h("x")
val shouted = apply((s) => s + "!")

// Void closures
opt.ForEach((x) => { Println(x) })
```

A lambda parameter is immutable unless it is declared `var`, the same rule as
for a function parameter (see [Parameters](#parameters)): reassigning it is
`cannot assign to immutable variable x`, and `&x` is
[GALA-E0076](/docs/errors/gala-e0076/).

```gala
val clamp = (var n int) int => {
    if (n < 0) {
        n = 0          // OK: a `var` lambda parameter
    }
    n
}
val total = Some(5).Map((var n) => {
    n += 10            // `var` works on an inferred parameter too
    n
})
```

#### Placeholder Lambda Shorthand

Where an argument's expected type is a function type, an expression written
with `_` is a lambda with one parameter per `_`, left to right:

<!-- doc-check: fragment -->
```gala
val doubled = nums.Map(_ * 2)              // ≡ (x) => x * 2
val sum     = nums.FoldLeft(0, _ + _)      // ≡ (a, b) => a + b
```

The expression may be, or hold, an `if` expression, a `match` or a block: the
whole argument is the lambda's body. A `case` clause's `_` is a wildcard
pattern, never a placeholder, and a `_` inside a nested lambda belongs to that
lambda. A `_` in a nested call's argument is that call's placeholder when the
call's own slot takes a function, and the outer lambda's otherwise:

<!-- doc-check: fragment -->
```gala
val labels = rs.Map(if (_.Lo > 1) "a" else "b")      // ≡ (r) => if (r.Lo > 1) "a" else "b"
val words  = nums.Map(_ match {                       // ≡ (x) => x match { ... }
    case 0 => "zero"
    case _ => "other"
})
val flags  = nums.Map(if (isBig(_)) 1 else 0)        // ≡ (x) => if (isBig(x)) 1 else 0
val sizes  = rs.Map(if (_.Lo > 1) nums.Map(_ * 2).Size() else 0)
                                                      // ≡ (r) => if (r.Lo > 1) nums.Map((x) => x * 2).Size() else 0
```

An argument that is `_` or a member of it (`_.f`, `_.Inc()`) filling a generic
call's function-typed parameter is that call's own placeholder when the outer
lambda's `_` could not make it the function: nothing outside binds `_`, or the
outer `_` makes it a value that is no function. `applyC(lift(_.Inc()), c)` is
`applyC(lift((x) => x.Inc()), c)`, while `pickOp(lift(_.f), op)` for a
function field `f` is `pickOp((o) => lift(o.f), op)`.

A placeholder lambda around a string does not take a `_` inside the string.
Inside the `${...}` of an `s"..."` or `f"..."` string, a `_` may be read only
as a placeholder of a lambda written inside that `${...}`; reading a `_` that
no lambda inside the `${...}` takes is an error
([GALA-E0137](/docs/errors/gala-e0137/)). Anywhere, reading a `_` that a
parameter or typed pattern binds is an error too
([GALA-E0139](/docs/errors/gala-e0139/)): such a `_` names no value. Bind a
name instead and read the name:

<!-- doc-check: fragment -->
```gala
val labels = nums.Map((x) => s"v${x}")     // not nums.Map(s"v${_}")
val tens   = s"${nums.Map(_ * 10)}"        // fine: the placeholder lambda is inside ${...}
val v any  = nums.Size()
val kind   = v match {
    case n: int => s"int ${n}"             // not case _: int => s"int ${_}"
    case _      => "other"
}
```

### Partial Function Literals

<!-- doc-check: fragment -->
```gala
val pf = { case 1 => "one" case 2 => "two" }
val r1 = pf(1)  // Some("one")
val r2 = pf(5)  // None[string]

// Use with Collect
val evenDoubled = numbers.Collect({ case n if n % 2 == 0 => n * 2 })
```

## 8. Generics {#8-generics}

```gala
func identity[T any](x T) T = x

type Box[T any] struct { Value T }
```

A call that writes only its leading type arguments infers the rest from the arguments — for a generic function, a generic struct constructor and a companion `Apply` alike: `Pair[int64](1, "one")` is a `Pair[int64, string]`. A generic struct construction takes the type parameters its arguments leave undetermined from its expected type — the result type it is returned as, an annotated `val`, a parameter, a field — when that names the same struct, directly or through an alias: with `struct Tag[T any](Name string)`, `func label() Tag[int] = Tag("x")` is a `Tag[int]`. Any type parameter still undetermined is an error naming it.

An explicit type argument may be a function type, as any other type: `collection_mutable.EmptyArray[func() int]()`, `EmptyHashMap[string, func(int, int) int]()`. A function type is no value, so anywhere else in an expression it is an error.

### Type-parameter constraints {#type-parameter-constraints}

Every type parameter has a constraint: `any`, `comparable`, an interface, or a generic interface with type arguments. The type arguments may name parameters of the same list, so a parameter can be constrained by an interface of itself (F-bounded):

```gala
type Seq[T any, C any] interface {
    Rest() C
    Keep(p func(T) bool) C
}

func dropFirstKeep[T any, C Seq[T, C]](xs C, p func(T) bool) C = xs.Rest().Keep(p)
```

A value of a type parameter has the methods of its constraint, with the constraint's type arguments in place: `xs.Rest()` is a `C`, so calls chain and the caller gets its own type back. A call infers `T` from the methods of `C`'s type argument, as Go does: for a `Nums` whose `Keep` takes a `func(int) bool`, `dropFirstKeep(nums, (x) => x > 1)` binds `C = Nums` and `T = int`. When nothing determines such a parameter and a lambda needs it, the call is [GALA-E0104](/docs/errors/gala-e0104/).

`any` and `comparable` give a value no methods; calling one is [GALA-E0044](/docs/errors/gala-e0044/). A type argument must implement its constraint, instantiated with the call's type arguments ([GALA-E0100](/docs/errors/gala-e0100/)). The constraint is emitted to Go as written.

## 9. Standard Library Types {#9-standard-library-types}

### Option Monad
```gala
val x = Some(10)
val y = None[int]()

val msg = x match {
    case Some(v) => s"Got: $v"
    case None()  => "Empty"
}

val result = x.Map((i) => i * 2)
val value = x.GetOrElse(0)
val big = x.Exists((i) => i > 5)     // true; None never satisfies Exists
val allBig = y.ForAll((i) => i > 5)  // true; None always satisfies ForAll
```

### Tuple
```gala
val t = (1, "hello")
val (a, b) = t         // a = 1, b = "hello"

var (lo, hi) = (3, 9)  // var destructures into mutable variables
lo = lo * 2            // lo = 6
```

A destructuring declaration takes each name's type from the tuple, so it has exactly one initializer and no type annotation; anything else is [GALA-E0056](/docs/errors/gala-e0056/).

GALA functions return one value; to return several, return a Tuple and destructure it at the call site (`val (q, r) = divmod(17, 5)`).

#### Go functions that return several results {#go-functions-that-return-several-results}

Many Go functions return more than one result — most often a value and an
`error` that says whether the call worked. GALA expressions are always **one
value**, so a call like that is presented as one GALA value, automatically,
wherever it is used as a value:

| The Go function returns | A call of it is a | Example | Its GALA value |
|---|---|---|---|
| a value and an error `(T, error)` | `Try[T]` | `os.ReadFile(path)` | `Try[[]byte]` |
| two or more values and an error | `Try` of a Tuple | `net.SplitHostPort(addr)` | `Try[Tuple[string, string]]` |
| two values `(A, B)` | `Tuple[A, B]` | `math.Modf(x)` | `Tuple[float64, float64]` |
| three to ten values | `Tuple3` … `Tuple10` | `strings.Cut(s, "=")` | `Tuple3[string, string, bool]` |
| only an `error` | the `error` itself | `os.Remove(path)` | `error` (nil when it worked) |

A `Try` is `Success(value)` when the call worked and `Failure(err)` when it
returned an error, so the usual `Try` tools apply directly:

```gala
import (
    "os"
    "strconv"
    "strings"
)

val port = strconv.Atoi("8080") match {                  // Try[int]
    case Success(n) => n
    case Failure(_) => 80
}
val size = os.ReadFile("app.conf").Map((data) => data.Size()).GetOrElse(0)
val (key, value, found) = strings.Cut("port=8080", "=") // Tuple3 destructuring
```

This holds in every position that takes one value: a `val`, a match subject,
a function or method argument, a lambda or function result, an if or match
branch, a struct field, a receiver (`strconv.Atoi(s).Map(...)`). Passed to a
Go function such as `fmt.Println`, the GALA value is what is passed:
`fmt.Println(strconv.Atoi("7"))` prints `Success(7)`.

A Go function that returns only an `error` gives you that error as a value;
wrap the call in `Try(...)` to treat a non-nil error as a failure:
`Try(os.Remove(path))` is a `Try[Void]`. `FromError(os.Remove(path))` means the
same. A GALA function returning `error` works the same way inside `Try(...)`:
`Try(validate(x))` and `Try(() => validate(x))` are each a `Try[Void]` that
fails when the error is non-nil. So is a reference to a function that takes
nothing and returns only an `error`: `Try(flush)` and `Try(file.Close)` mean
`Try(() => flush())` and `Try(() => file.Close())`.

`Try(goCall())` is the call's own Try — the conversion is not applied twice —
so `Try(strconv.Atoi(s))`, `Try(() => strconv.Atoi(s))` and `strconv.Atoi(s)`
are all a `Try[int]`. Going through `Try(...)` also turns a panic inside the
call into a `Failure`. A function or method shaped like `Try` — its only
argument a `func() T`, its result `Try[T]` — takes the call the same way, and
so does Try's own `Apply`: the thunk panics on the call's error, which a body
running it through `Try(...)` turns into its `Failure`. With `func (r Runner)
Attempt(f func() int) Try[int] = Try(f)`, `r.Attempt(strconv.Atoi(s))` is a
`Try[int]` whose `Failure` is the call's error. Any other by-name parameter
takes the call's value like an ordinary argument: `Future(os.ReadFile(path))`
is a `Future[Try[[]byte]]` that completes with the `Try`.

**Taking the results one by one.** A binding of several names (no
parentheses) still receives Go's results as they are, which is the way to hand
them straight back to Go code:

```gala
import (
    "os"
    "strconv"
)

val data, err = os.ReadFile("app.conf")  // data []byte, err error
var n, parseErr = strconv.Atoi("42")     // var: raw values, reassignable
```

The sole argument of a Go function whose parameters take the results one for
one is passed the same way, as Go does: `template.Must(tmpl.Parse(text))`.

A call of a function read from a slice, array or map, `steps[0](s)`, is one value
too. As the sole argument of a call it gives its results one by one to a
function value with a parameter for each (`check(steps[0](s))` for a `check
func(int, error) bool`), to a Go function and to a variadic one. A GALA function
or method of its own declaration takes one argument per parameter, so bind the
results to names for it. `Println(steps[0](s))` prints the one value.

**Using the Try where the plain value is expected** is a compile-time error,
[GALA-E0049](/docs/errors/gala-e0049/), which names the call and the ways to the
value:

```
error[GALA-E0049]: `data` holds the result of `os.ReadFile(...)`, which can fail, so it is a `Try[[]byte]`; `[]byte` is expected here
  = hint: take the value with `.Get()` (panics on failure), `.GetOrElse(default)`, or `match { case Success(v) => ... case Failure(e) => ... }`; or bind the results Go-style: `val v, err = os.ReadFile(...)`
```

A statement whose value is not used — `sb.WriteString("x")`, `fmt.Fprintf(w, ...)`
on its own line — calls the Go function as it is. So does a branch of an
if-expression, or an arm of a match, whose value is not used:
`if (verbose) fmt.Println(msg) else log.Print(msg)` on its own line is an if
statement.

#### Returning several results to Go {#returning-several-results-to-go}

The other direction: a function that **Go** calls with several results. A
function or method may declare Go's result list, two or more types in
parentheses, in place of its result type. The body computes the results' one
GALA value by the same table — a `Try[T]` for `(T, error)`, a `Tuple[A, B]` for
`(A, B)`, a `Try[Tuple[A, B]]` for `(A, B, error)` — and Go receives the results
(a `Failure(err)` is the zero value and `err`). This is how a GALA type
implements a Go interface whose methods return several results, such as
`io.Writer` or `json.Marshaler`:

```gala
import (
    "encoding/json"
    "errors"
    "fmt"
    . "martianoff/gala/go_interop"
)

struct LineCounter(var Lines int)

// io.Writer: Write(p []byte) (n int, err error)
func (c *LineCounter) Write(p []byte) (int, error) {
    c.Lines = c.Lines + 1
    Success(p.Size())
}

struct Celsius(Degrees int)

// json.Marshaler: MarshalJSON() ([]byte, error)
func (c Celsius) MarshalJSON() ([]byte, error) =
    if (c.Degrees < -273) Failure(errors.New("below absolute zero"))
    else Success(ToBytes(s"\"${c.Degrees}C\""))

func divmod(a int, b int) (int, int) = (a / b, a % b)

var counter = LineCounter(0)
fmt.Fprintf(&counter, "hello %s\n", "go")    // calls Write
val data = json.Marshal(Celsius(21))          // calls MarshalJSON
```

In GALA, a call of such a function is one value, exactly like a call of a Go
function with those results: `divmod(17, 5)` is a `Tuple[int, int]`,
`counter.Write(b)` a `Try[int]`, and `val n, err = counter.Write(b)` takes the
results one by one. A GALA interface may declare such a method, and a function
type may have such results: `func() (int, error)`. A call of any value of such
a type — a `val`, a struct field, the result of another call — is one value
too.

**A lambda** passed where a function with several results is expected — a Go
callback such as `func() (T, error)`, or a parameter of that function type —
works the same way: its value is spread over the results, so a failure gives
Go the zero value with the error. The one exception is an expression body
that is a single Go call with those results, of a lambda
(`=> strconv.Atoi(s)`), a placeholder lambda (`strconv.Atoi(_)`) or a
function (`= strconv.Atoi(s)`): it returns the call's results as they are.
A block body is always spread, and so is an if or match that chooses between
two Go calls. With no parameters, the lambda can be written as its bare body:
`sync.OnceValues(strconv.Atoi(s))`. A
generic Go function takes its type arguments from the lambda's results:

```gala
import (
    "strconv"
    "sync"
)

val port = sync.OnceValues(() => strconv.Atoi("8080"))  // func() (int, error)
val p, err = port()                                     // 8080, nil
val next = port().Map((n) => n + 1)                     // Success(8081)
```

##### Keeping a value returned with an error: `ResultsOf` {#keeping-a-value-returned-with-an-error-resultsof}

The default, a `Try`, follows Go's usual convention: when the error is not
`nil`, the value does not matter, so a failure gives Go the zero value. Some Go
APIs break that convention and return a meaningful value **with** an error.
They have a partial-result contract:

- `io.Reader.Read` returns `n > 0` bytes together with `io.EOF`;
- `io.Writer.Write` reports a short write as `n < len(p)` with an error;
- `bufio.Reader.ReadString` and `ReadBytes` return the last line with `io.EOF`;
- `strconv.ParseInt`, `Atoi` and friends return the clamped value with a range error.

A block body that wraps one of them as a `Try` loses the value: a GALA
`io.Reader` whose `Read` is `{ inner.Read(p) }` drops the last bytes the inner
reader returned with `io.EOF`. An expression body that is the Go call itself,
`= inner.Read(p)`, passes Go's results through as they are. Anywhere else,
`ResultsOf` from `go_interop` keeps both: `ResultsOf(call)` turns a Go
`(T, error)` call into a `Tuple[T, error]` holding the value and the error as
Go returned them, and a body whose value is that Tuple gives Go both results
as they are. `ResultsOf2` does the same for `(A, B, error)`, as a
`Tuple3[A, B, error]`:

```gala
import (
    "io"
    "strconv"
    . "martianoff/gala/go_interop"
)

struct CountingReader(inner io.Reader, var reads int)

// io.Reader: the bytes read with io.EOF reach the caller.
func (r *CountingReader) Read(p []byte) (int, error) {
    r.reads = r.reads + 1
    ResultsOf(r.inner.Read(p))
}

// A tuple of the results works too, and an early return gives one as well.
func (r *CountingReader) ReadNonEmpty(p []byte) (int, error) {
    if (p.Size() == 0) {
        return (0, io.ErrShortBuffer)
    }
    val (n, err) = ResultsOf(r.inner.Read(p))
    (n, err)
}

val (big, rangeErr) = ResultsOf(strconv.Atoi("99999999999999999999"))  // the clamped value and the range error
```

`ResultsOf(r.inner.Read(p))` passes the call's two results straight to
`ResultsOf`'s two parameters, as Go passes `f(g())`. Any Go function whose
parameters take a call's results one for one receives them this way.

One body gives one kind of value, the `Try` or the `Tuple` of the results. A
body that gives a value of another type, or both kinds, is
[GALA-E0134](/docs/errors/gala-e0134/). A lambda passed where Go expects a
`func(...) (T, error)` follows the same rule, and so does an argument passed
where Go expects a `func() (T, error)` (`run(ResultsOf(strconv.Atoi(s)))`).
Each value is checked where it is written: a `return`, the trailing value,
each branch of an `if` and each arm of a `match`. A tuple of the results
(`(n, nil)`) is a `Tuple[T, error]` too, its `nil` the error. Each component
of the Tuple needs only to be assignable to its result, so
`ResultsOf(os.Open(p))` fills `(io.Reader, error)`. On a failure Go then
receives a non-nil `io.Reader` holding a nil `*os.File`, exactly as Go's own
`return os.Open(p)` gives it, so callers check `err`, not `r != nil`. A `Try`
has no such slack: a value of type `Try[*os.File]` is not a `Try[io.Reader]`,
so give `ResultsOf(...)` there. A Go call that is a whole expression body
(`= os.Open(p)`, `() => os.Open(p)`) or a whole by-name argument
(`opened(os.Open(p))`) passes its results through as they are, as Go's
`return os.Open(p)` does.

The same holds for a lambda or by-name argument passed to a **generic** Go
function whose results are still open (`sync.OnceValues`, a
`func() (T, error)` parameter of a generic callee). The first value that
fixes a result decides its type, and every other value is checked against
it, so Go infers the type arguments from the lambda:

```gala
import (
    "strconv"
    "sync"
    . "martianoff/gala/go_interop"
)

func parsePort(s string) func() (int, error) = sync.OnceValues(() => {
    if (s == "") {
        return (8080, nil)
    }
    ResultsOf(strconv.Atoi(s))
})
```

A `nil` in a tuple for a result that no value fixes has no type
(`sync.OnceValues(() => (0, nil))` is [GALA-E0067](/docs/errors/gala-e0067/)):
give that result a typed value in some other branch or `return`.

A value of a function type is passed as it is, a named one
(`type Getter func() (int, error)`) or `nil` included.

A call of the function itself is its `Try`, as any call of it is: in a body
that gives the Tuple, write a recursive call `ResultsOf(down(k - 1))`. E0134
checks the type of each value; a constructor takes its type arguments from
the result it fills, so `Success(s)` giving Go `(int, error)` is a `Try[int]`
and Go reports its argument. An `(A, B)` result list without an `error` is
checked the same way against its Tuple.

### Either
```gala
val e = Right[int, string]("success")
val msg = e match {
    case Left(code) => s"Error code: $code"
    case Right(s)   => "Result: " + s
}
```

### Try Monad

<!-- doc-check: fragment -->
```gala
val result = Try(riskyDivide(10, 0))  // by-name sugar: runs () => riskyDivide(...) lazily
val parsed = Try(strconv.Atoi("42"))  // Success(42) — the same Try[int] as strconv.Atoi("42") itself
val dir = Try(os.TempDir)             // function reference sugar (bare zero-arg call)

val msg = result match {
    case Success(n) => s"Got: $n"
    case Failure(e) => s"Error: ${e.Error()}"
}
```

#### Panic Stack Traces {#panic-stack-traces}

When `Try` turns a panic into a `Failure`, it also keeps the stack trace of the
panic, taken while the panicking frames are still on the stack. `PanicStack(err)`
reads it back: `Some(stack)` for the error of a `Failure` made from a panic (or
an error that wraps one), `None` for any other error, such as `FromError(err)`.
The frames point at `.gala` source lines, so a program that uses `Try` as a
safety boundary can log where the panic happened:

<!-- doc-check: fragment -->
```gala
Try(handle(request)).OnFailure((err) => {
    Println(s"request failed: $err")
    PanicStack(err).ForEach((stack) => Println(stack))
})
```

The stack travels with the error without changing what it says: `err.Error()`
and printing are the panic's own message, patterns (`case e: NotFound`,
`case NotFound(key)`) and `errors.Is` / `errors.As` see the panic's own error,
and two `Failure`s of the same panic value are `Equal`. The `Failure` holds a
wrapper of that error, so test it with `errors.Is(err, io.EOF)` or a pattern
rather than `==`, and with `errors.As` rather than a type switch in Go code.
The stack is captured only when a panic is recovered; a `Try` that succeeds
costs nothing extra.

#### Try with Go Functions {#try-with-go-functions}

A Go function that returns `(T, error)` already gives a `Try[T]` when its call
is used as a value (see [Go functions that return several
results](/docs/language-reference/#go-functions-that-return-several-results)): a non-nil error is the
`Failure`.

```gala
import "strconv"

val result = strconv.Atoi("42") match {
    case Success(n) => s"Parsed: $n"
    case Failure(err) => s"Error: ${err.Error()}"
}
// result: "Parsed: 42"
```

A Go function returning two or more values and an error gives a `Try` of a
Tuple, which a tuple pattern takes apart:

```gala
import "net"

// net.SplitHostPort returns (string, string, error): a Try[Tuple[string, string]]
val result = net.SplitHostPort("localhost:8080") match {
    case Success((host, port)) => s"host=$host port=$port"
    case Failure(err) => s"Error: ${err.Error()}"
}
// result: "host=localhost port=8080"
```

Writing `Try(...)` around such a call gives the same Try — never a Try inside
a Try — and additionally turns a panic inside the call into a `Failure`. It is
also how a Go function returning only an `error` becomes a `Try[Void]`:

| Go Return Signature | The call | `Try(call)` |
|---------------------|----------|-------------|
| `(T, error)` | `Try[T]` | `Try[T]` |
| `(A, B, error)` | `Try[Tuple[A, B]]` | `Try[Tuple[A, B]]` |
| `(A, B, C, error)` | `Try[Tuple3[A, B, C]]` | `Try[Tuple3[A, B, C]]` |
| `error` | `error` | `Try[Void]` |

### Future Monad

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/concurrent"

val async = Future[int](expensiveComputation())  // by-name: runs () => expensiveComputation() async
val result = async.Await()           // Returns Try[int]
val doubled = async.Map((v) => v * 2)
```

A `Future` body is a `Sendable[func() T]` concurrency boundary: it may capture only immutable, shareable values ([GALA-E0037](/docs/errors/gala-e0037/)). The functions passed to a `Future`'s methods (`Map`, `FlatMap`, `OnComplete`, …) run on another goroutine too. They are the weaker boundary `AsyncCallback[F]`: capturing a reassignable `var` is GALA-E0037 there as well, but a captured `val` of any type is allowed, so **a mutable object held in a `val` is not checked in these callbacks**. See [Concurrency Safety](/features/concurrency-safety/).

### Slices and Maps (Go Interop)
**Prefer GALA collections** over Go slices for most use cases. See [Immutable Collections](/docs/immutable-collections/).

```gala
import . "martianoff/gala/collection_immutable"
import . "martianoff/gala/go_interop"

// PREFERRED: GALA collections
val nums = ArrayOf(1, 2, 3, 4, 5)
val doubled = nums.Map((x) => x * 2)

// GO INTEROP: When you need []T (SliceOf lives in go_interop)
val goSlice = SliceOf(1, 2, 3)
```

## 10. Literals and Type Conversions {#10-literals-and-type-conversions}

### String Interpolation

<!-- doc-check: fragment -->
```gala
val name = "Alice"
val age = 30

Println(s"Hello $name!")                    // Hello Alice!
Println(s"$name is $age years old")         // Alice is 30 years old
Println(s"Next year: ${age + 1}")           // Next year: 31
Println(s"Price: $$99")                     // Price: $99

// Explicit format specs
Println(f"$count%04d items")                // 0007 items
Println(f"Total: $$$price%.2f")             // Total: $19.99
```

### How Values Print

`Println`, `Print`, and the `%v` of `s"..."` and `f"..."` print a value the way GALA writes it:

```gala
package main

import . "martianoff/gala/collection_immutable"

struct Pt(X int, Y float64)
struct Route(Name string, Stops Array[Pt], Next Option[Pt])

func main() {
    val pt = Pt(1, 2.5)
    Println(pt)                                             // Pt(1, 2.5)
    Println(s"at $pt")                                      // at Pt(1, 2.5)
    Println(Route("r", ArrayOf(pt, Pt(3, 4)), Some(pt)))    // Route(r, Array(Pt(1, 2.5), Pt(3, 4)), Some(Pt(1, 2.5)))
}
```

- A shorthand struct prints as `Name(field, …)`, as a sealed value and a Scala case class do. Each field prints in its own format: a nested struct or sealed value recursively, a collection by its elements, an `Option`, `Either` or `Try` as `Some(…)`, `Right(…)`, `Success(…)`, a tuple as `(a, b)`. Strings print without quotes, and a function field prints as `<fn>`.
- The transpiler generates the `String() string` method that does this on every shorthand struct, so Go code that prints one with `fmt` sees the same text, and every verb that uses `String` does: `%+v` and `%s` print `Pt(1, 2.5)` too, while `%#v` still prints the Go struct. A struct that declares its own `String() string` method, in GALA or in a hand-written `.go` file of its package, prints with that one instead (a `String` of another signature is GALA-E0093), and a struct with a field named `String` keeps Go's format.
- A pointer field (`Ptr[T]`, `OptionPtr[T]`, `*T`) of a struct, a sealed case or an `Option`, `Either` or `Try` prints the value it points to; a pointer to a Go struct prints as `%v` prints a pointer operand, `&{field field}`, as in `Some(&{1 2})`. A pointer field reached again while it is being printed, as in a value that refers to itself through a `var` field, prints as `<cycle>`. A cycle that passes only through collections or `Option`s, with no pointer field of a struct on it, is not detected and recurses until the stack overflows.
- A `String() string` declared on a pointer receiver, `func (p *Pt) String() string`, prints the value too: `Println`, `Print`, `s"..."` and `f"..."` (with no spec, or `%v` or `%s`; `%#v` still prints the Go struct), and a field, a sealed case or an `Option` printed in GALA's format, call it. fmt's order still applies: a value with a `Format` or an `Error` of its own prints by that, and a pointer-receiver `Format` or `Error` runs before that `String`. `Println`, `Print` and interpolation call it on the value itself when it is addressable, as any pointer-receiver method is called: a `var`, a parameter, a pattern binding, a field or element of one of these, or a value reached through a pointer (`*p`, `p.Field`), so `String` sees what was written through other pointers and a lock the value holds is not copied. A `val` and a field of one, a call's result and a field printed in GALA's format are printed through a copy, so the value need not be addressable: `Println(Pt(1, 2))` prints what that `String` returns. Printing through a copy a value that must not be copied (one holding a `sync.Mutex`, a `WaitGroup` or another lock) is [GALA-E0053](/docs/errors/gala-e0053/), as calling the method on it would be, and so is printing a struct or sealed value whose generated `String` prints a field of such a type. Printing a `val` or a call's result by a `String` declared on its pointer receiver that can change that receiver is [GALA-E0110](/docs/errors/gala-e0110/), as that call would be, and so is printing a struct or sealed value whose generated `String` prints a field by such a `String`, since it runs on a copy of the field. Where the value printed is already a copy (an element a collection or a tuple prints, a value of a type parameter or of `any`, an explicit call of a generated `String`), a change its `String` makes is lost; that is not checked. Go code that prints the value with `fmt` sees Go's format, since a pointer-receiver method is not in a value's method set.
- A block-form struct (`type T struct { … }`) and a struct declared in Go print with Go's `%v`, `{field field}`: the block form is how GALA mirrors a Go struct. Declare a `String() string` method to print one otherwise.

### Rune Literals
```gala
val asterisk = '*'
val space = ' '
val newline = '\n'
```

### Type Conversions
```gala
val n = int64(42)
val f = float64(10)
val r = rune(65)            // 'A'
val s = string(r)           // "A"
```

## 11. Go Built-in Functions {#11-go-built-in-functions}

Bare Go builtins are **not** part of GALA's surface: calling one is a transpile error ([GALA-E0035](/docs/errors/gala-e0035/)). Each has a GALA-native form or a sanctioned interop wrapper:

| Forbidden builtin | Use instead |
|---|---|
| `len(x)` | `x.Size()` (logical size; **characters** for strings) or `x.ByteSize()` (string bytes) |
| `cap(x)` | `go_interop.SliceCap(x)` |
| `new(T)` | `go_interop.New[T]()` (pointer), or a zero value / `Option[T]` |
| `append(s, v)` | `go_interop.SliceAppend(s, v)` / `SliceAppendAll(s, more)`, or an `Array`/`List` |
| `make([]T, n)` | `go_interop.SliceWithSize` / `SliceWithCapacity`; `MapEmpty` for maps |
| `delete(m, k)` | `go_interop.MapDelete(m, k)`, or `HashMap.Remove(k)` |
| `close(ch)` | `go_interop.CloseChan(ch)` (or `CloseSignal` for a `go_interop.Signal`; see [signal channels](/docs/go-interop/#signal-channels-and-anonymous-struct-types)) |
| `panic(v)` | `go_builtins.Panic(v)` — but prefer `Option` / `Try` / `Either` |
| `recover()` | not available — `Try` captures panics |
| `min(a, b)`, `max(a, b)` | `if (a < b) a else b`; `math.Min` / `math.Max` for float64; `slices.Min` / `slices.Max` on a Go slice |
| `clear(c)` | `.Clear()` on a `collection_mutable` collection; a new Go map from `go_interop.MapEmpty` |

A `make` of a Go type, `make([]T, n)` or `make(map[K]V)`, is reported by the parser, before the call is read, with the exact `go_interop` call for the type and arguments written.

### Go Declaration and Statement Forms

Go forms GALA has no syntax for are each a coded error whose hint spells the GALA form for the code written:

| Go form | GALA form | Code |
|---|---|---|
| `const N = 10`, `const ( ... )` | `val N = 10`; an `iota` enumeration is a `sealed type` | [GALA-E0121](/docs/errors/gala-e0121/) |
| `var ( ... )`, `type ( ... )` | one declaration per name | [GALA-E0122](/docs/errors/gala-e0122/) |
| `switch x { case 1, 2: ... default: ... }` | `x match { case 1 \| 2 => ... case _ => ... }`; a tagless switch is an `if` chain | [GALA-E0123](/docs/errors/gala-e0123/) |
| `x.(T)`, `switch v := x.(type)` | `x match { case v: T => ... case _ => ... }` | [GALA-E0124](/docs/errors/gala-e0124/) |
| `interface{}`, an inline interface, `[16]byte` | `any`; a declared interface; a slice or an `Array` | [GALA-E0125](/docs/errors/gala-e0125/) |
| embedded field `Base`, embedded interface `io.Reader` | a named field `Base Base`; the interface's methods | [GALA-E0126](/docs/errors/gala-e0126/) |
| `~int \| ~float64` constraints | `cmp.Ordered`, or a constraint in a `.go` file | [GALA-E0127](/docs/errors/gala-e0127/) |
| `s[i:j]`, `s[i:]`, `s[:j]` | `.Slice(i, j)`, `.Drop(i)`, `.Take(j)`; `go_interop.Slice` / `SliceDrop` / `SliceTake`; on a string, `strings.S(s).Substring(i, j)` or `go_interop.ByteSubstring(s, i, j)` | [GALA-E0128](/docs/errors/gala-e0128/) |
| `outer:`, `break outer`, `continue outer` | a flag `var`, or a function and `return` | [GALA-E0129](/docs/errors/gala-e0129/) |
| `func f() (n int, err error)` | `func f() (int, error)` | [GALA-E0130](/docs/errors/gala-e0130/) |
| `[K, V any]` | `[K any, V any]` | [GALA-E0131](/docs/errors/gala-e0131/) |
| `return a, b` | `return (a, b)`; `Success(v)` / `Failure(err)` for `(T, error)` | [GALA-E0132](/docs/errors/gala-e0132/) |

GALA has no slice syntax on purpose: Go slices are an interop type, reached through `go_interop`.

### Names That Are Go Keywords

GALA reserves some of Go's keywords itself (`func`, `type`, `struct`, `interface`, `map`, `if`, `else`, `for`, `range`, `return`, `case`, `var`, `import`, `package`). The others — `break`, `chan`, `const`, `continue`, `default`, `defer`, `fallthrough`, `go`, `goto`, `select`, `switch` — are still **reserved as names**, because every name a GALA program declares is a name in the Go it compiles to. Using one as a name is a transpile error ([GALA-E0055](/docs/errors/gala-e0055/)) in every position: a `val`, `var` or `:=` binding, a parameter or lambda parameter, a pattern binding, a struct field, a function or method, a type or type parameter, the package name, and an import alias. The error points at the declaration.

<!-- doc-check: error GALA-E0055 -->
```gala
val default = 8080          // GALA-E0055: "default" is a Go keyword
struct Job(select bool)     // GALA-E0055
```

Pick another name, such as `defaultPort` or `selected`. GALA does not rename the identifier for you: a renamed struct field or exported function would be visible to Go code, JSON field names and reflection under a name you never wrote. A bare `break` or `continue` statement in a `for` loop is loop control and is not affected; a bare `defer`, `go`, `goto`, `fallthrough`, `select` or `chan` statement is [GALA-E0036](/docs/errors/gala-e0036/).

Go's *predeclared* identifiers — `int`, `string`, `error`, `len`, `min`, `max` and so on — are not keywords. A local binding may take one, and so may a top-level function, val or var; in a value position the name then means the binding, and in a type position the type.

### Names Starting with `_gala_` or `GALA_` Are Reserved

An identifier may not start with `_gala_` or `GALA_`. Both prefixes are reserved for names the transpiler generates (`GALA_` for exported ones, since Go exports only upper-case names), so using either for a local, a parameter, a top-level function, val or var, an embed val, a field, a type or a type parameter is a transpile error ([GALA-E0097](/docs/errors/gala-e0097/)). The match is exact and case-sensitive: `Gala_x` and `GALAX` are ordinary names, a string such as `"GALA_HOME"` is just text, and a member of a Go package or value reached through a dot (`pkg.GALA_X`) or a named argument stays usable.

<!-- doc-check: error GALA-E0097 -->
```gala
val _gala_total = 3         // GALA-E0097: the _gala_ prefix is reserved
val GALA_total = 3          // GALA-E0097: the GALA_ prefix is reserved
```

### A Type May Not Take the Name of a Go Predeclared Type, Builtin Function or std

A type may not be named like one of Go's predeclared types: `bool`, `byte`, `rune`, `string`, `error`, `any`, `comparable`, `int`, `int8` to `int64`, `uint`, `uint8` to `uint64`, `uintptr`, `float32`, `float64`, `complex64` and `complex128`. GALA reads such a name as Go's type in every type position, so the declared type could not be written as a type. Nor may a type be named like a Go builtin function (`append`, `cap`, `clear`, `close`, `complex`, `copy`, `delete`, `imag`, `len`, `make`, `max`, `min`, `new`, `panic`, `print`, `println`, `real`, `recover`) or `std`: in the Go GALA generates, the type would hide the builtin or the std package that Go calls. The rule covers a struct (shorthand or block), an interface, an alias, an opaque type, a sealed type and each of its cases, and a type parameter, at the top level or in a body: such a declaration is a transpile error ([GALA-E0106](/docs/errors/gala-e0106/)). A value, a field or a function may still take the name, as above.

<!-- doc-check: error GALA-E0106 -->
```gala
struct error(Code int, Msg string)   // GALA-E0106: error is a Go predeclared type
```

## 12. Immutability Under the Hood {#12-immutability-under-the-hood}

A stored immutable value — a struct field or a package-level `val` — is a `std.Immutable[T]` in the generated Go. A local `val` is a plain Go variable: GALA rejects writing it, writing a field through it and `&` of it, and a pointer-receiver method called on it runs on a copy (one that can change its receiver is [GALA-E0110](/docs/errors/gala-e0110/)).

### Package-Level Bindings
A package-level `val` is a `std.Immutable[T]` in the generated Go but reads as a plain `T` everywhere — its own file, sibling files, and other packages (qualified, aliased, or dot-imported). A package-level `var` stays a plain, reassignable variable.

<!-- doc-check: fragment -->
```gala
// package colors
val Green = NamedColor(2)
var Hits = 0

// package main
Println(colors.ToSgr(colors.Green))  // Green reads as colors.Color
colors.Hits = colors.Hits + 1        // OK: a var
// colors.Green = NamedColor(3)      // ERROR: cannot assign to immutable variable colors.Green
```

### Go Encoders and `fmt`
Go's reflection-based encoders and `fmt` see an immutable value as the value it holds, not the `std.Immutable[T]` wrapper: `encoding/json` and YAML libraries using the `MarshalYAML`/`UnmarshalYAML` convention (`gopkg.in/yaml.v2`, `v3`) encode and decode it as a `T`, and `%v` prints the value. The keys are the field names: GALA has no struct tags ([GALA-E0085](/docs/errors/gala-e0085/)), so other keys come from `Codec[T]` in the `json` and `yaml` packages. A `json.Decoder`'s `DisallowUnknownFields` and `UseNumber` do not reach inside the field. Encoders and `fmt` only look inside exported fields: a lower-case field is skipped by encoders, and in a block-form struct printed by `%v` as its wrapper. A shorthand struct prints every field by its value ([How Values Print](#how-values-print)).

The collections of `collection_immutable` and `collection_mutable`, and `Option`, encode through `encoding/json` as the data they hold, at the root, nested, or in a field, and `json.Unmarshal` reads them back:

| Type | JSON |
|------|------|
| `Array`, `List`, `HashSet`, `TreeSet` | an array; `[]` when empty. An `Array[byte]` is an array of numbers, not base64 text |
| `HashMap` | an object, `{}` when empty, its keys sorted by their text, as a Go map's are |
| `TreeMap` | an object in the map's own key order |
| `Option` | the value of a `Some`, `null` for `None` |

A map key is written as Go writes a map's: a string or an integer by its value, an `encoding.TextMarshaler` by its text (reading one back takes an `encoding.TextUnmarshaler`). Any other key type is an error. In a decode:

- A field the document leaves out keeps its value, which in a new struct is `None` or an empty collection. `null` gives `None` or an empty collection. A field typed `Ptr` of a mutable collection is a Go pointer, which `null` sets to nil.
- An array replaces the elements. An object adds to the entries the map already has, as with a Go map, and the last of a repeated key wins.
- `Some(None())` of an `Option[Option[T]]` is written as `null`, so it reads back as `None()`.
- A `json.Decoder`'s `DisallowUnknownFields` and `UseNumber` do not reach inside a collection or an `Option`.

`Either` and `Try` have no JSON form of their own: `encoding/json` writes their fields. YAML libraries do not see inside a collection or an `Option`; use [`yaml.Codec[T]`](/docs/yaml/) for them.

### Struct Fields Declared `Immutable[T]`
A shorthand struct field declared `Immutable[T]` is the same field as one declared `T`: it takes a `T` (positionally, by name, as a `Copy` override or as its default), wrapped once, and reads as a `T`. So is one declared with an alias of `Immutable[T]` (`type Count Immutable[int]`), wherever the alias is declared. An explicit `val` field or a block-form field declared `Immutable[T]` holds the `Immutable[T]` it names.

A `var` cannot be written `Immutable[T]` or an alias of it: not a local or package-level `var` (`var total Immutable[int]`), and not a `var` field. A `var` can change and an `Immutable[T]` cannot, so it is [GALA-E0150](/docs/errors/gala-e0150/): declare it `val total int`, or `var total int` to change it.

```gala
struct Counter(Label string, Hits Immutable[int64] = 1)

val c = Counter(Hits = 3, Label = "named")
Println(c.Hits + 1)              // 4: Hits reads as an int64
```

A value whose type is still `Immutable[T]` (a parameter, a result, an explicit `val` field) reads a member of `T` through the box: `a.Size()` is `a.Get().Size()`. The box's own `Get()` and `GetAny()` take no argument, so a call of one of those names with arguments is `T`'s method when `T` has one: on an `Immutable[Array[int]]`, `a.Get(0)` is `a.Get().Get(0)`. `a.Get()` is always the box's; `a.GetAny()` is `T`'s when `T` has a `GetAny`.

```gala
func firstOf(a Immutable[Array[int]]) int = a.Get(0)   // the Array's Get
func whole(a Immutable[Array[int]]) Array[int] = a.Get() // the box's Get
```

### Pointer Types and Immutability
```gala
var data = 42
val ptr1 = &data     // immutable pointer binding
*ptr1 = 100          // OK: can modify data through pointer
// ptr1 = &other     // ERROR: cannot reassign immutable pointer
```

### Taking the Address of a Value
`&x` is a pointer (a [`Ptr[T]`](#non-null-pointers-ptrt-and-optionptrt)), and a pointer can write, so only something that can change has an address: a `var`, a `var` field of a `var`, a field of a pointee, a composite literal (`&Config(...)`). The address of a `val`, a parameter not declared `var`, a receiver, an immutable field or a field reached through a `val` is [GALA-E0076](/docs/errors/gala-e0076/). Pass the value itself, or declare the binding `var` where Go needs a `*T`.

<!-- doc-check: error GALA-E0076 -->
```gala
val data = 42
val ptr = &data  // error: GALA-E0076
```

Immutable linked data is a sealed type (`case End()` / `case Cons(head int, tail IntList)`), which needs no pointers. A type that holds itself by value any other way, such as `struct Node(next Option[Node])`, is [GALA-E0077](/docs/errors/gala-e0077/).

### Pointer-Receiver Methods on a `val`
A `var`, a function parameter, a pattern binding, `*p` and a `var` field of one of these are addressable, so a method with a pointer receiver (a GALA `func (c *Counter) Bump()` or `func (c Ptr[Counter]) Bump()`, or Go's `url.URL.String`) changes the variable itself. A `val`, a field reached through one, a call result and a literal cannot be addressed, and Go can call a pointer method on them only through a fresh copy. A method that only reads its receiver, such as `url.URL.String`, is called on that copy. A method that can change its receiver is [GALA-E0110](/docs/errors/gala-e0110/), since its change would be lost: declare the value with `var`, or hold a `Ptr` to it.

A method can change its receiver when it assigns to the receiver or a place in it, takes the address of one, uses the receiver pointer itself as a value (passes, returns, stores or captures it), or calls a method that can change its receiver on the receiver or on a field it holds by value. A write through a pointer, slice or map that a field holds does not count: the copy shares it. GALA works this out for each method from its body, and for a Go method from its Go source.

```gala
struct Counter(var n int)

func (c *Counter) Bump() int {
    c.n = c.n + 1
    return c.n
}

func (c *Counter) Peek() int = c.n

func main() {
    val c = Counter(n = 1)
    Println(c.Peek())  // 1 — Peek only reads, so it runs on a copy
    // c.Bump()        // GALA-E0110: the change would be lost

    var m = Counter(n = 10)
    m.Bump()
    Println(m.n)       // 11
}
```

The copy is shallow: writes through a map, slice or pointer the value holds reach data the `val` shares. A value that must not be copied is rejected instead with [GALA-E0053](/docs/errors/gala-e0053/): any `sync` or `sync/atomic` type, a type whose pointer has `Lock()`/`Unlock()`, a `noCopy` marker, a struct holding one of them, `strings.Builder` and `bytes.Buffer`. Hold such a value in a `var` or behind a pointer (`&sync.Mutex{}`).

### Non-null Pointers: `Ptr[T]` and `OptionPtr[T]`
`Ptr[T]` is a pointer that is never nil; `OptionPtr[T]` is a pointer that may be absent; a plain `*T` is the nullable Go interop type. `Ptr[T]` is a compile-time marker that erases to `*T` in generated Go, so it has the fields and methods of what it points to, can be a receiver (`func (c Ptr[Counter]) Bump()`), and passes to Go as a `*T`. `&x` and `&Struct(...)` are `Ptr[T]` values.

```gala
struct Counter(var N int)

func (c Ptr[Counter]) Bump() {
    c.N = c.N + 1
}

func main() {
    var c = Counter(0)
    val p = &c        // Ptr[Counter]
    p.Bump()
    Println(c.N)      // 1
}
```

A `Ptr[T]` fills a `*T` slot as it is. `nil`, or a `*T` that may be nil, never fills a `Ptr[T]`, and a `Ptr` is not compared with nil ([GALA-E0080](/docs/errors/gala-e0080/)). A pointer from Go becomes a `Ptr` once, at the boundary: `RequirePtr(p)` panics with a GALA message on nil, and `OptionPtrOf(p)` gives an `OptionPtr[T]` that is empty on nil. A `Ptr` has no default value ([GALA-E0075](/docs/errors/gala-e0075/)), a codec rejects it ([GALA-E0050](/docs/errors/gala-e0050/)), and a typed pattern cannot test for one. A `var` that later takes a Go pointer, or nil, is declared with the nullable type: `var current *Node = &head`.

A method declared on `Ptr[T]` is called only on a value that is never nil: an addressable `T` (reached as `&x`), a `val` (through a copy, when the method only reads its receiver; see [Pointer-Receiver Methods on a `val`](#pointer-receiver-methods-on-a-val)), a `Ptr[T]` or `RequirePtr(p)`. Calling it on a `*T` that may be nil, taking it as a method value from one, matching such a `*T` through a [sealed view](#sealed-views) whose `MatchView` has a `Ptr` receiver, passing it where an interface with that method is expected, or making it the type argument (written, or inferred from an argument, the expected type or the function type a function reference fills) of a type parameter whose constraint has that method is [GALA-E0080](/docs/errors/gala-e0080/), for a method of another package as for one of the same package; the receiver of a `*T` method is such a pointer too. A method declared on `*T` is still callable on any `*T`.

Where Go can be the caller, a `Ptr` parameter is checked on entry: in an exported function or method (and an exported method checks its `Ptr` receiver), and in a lambda with a `Ptr[T]` parameter filling a function slot whose parameter is a `*T` (a Go callback). Calls between GALA functions are not checked. Not covered: Go writing a struct field, reflection, Go generic code's `var zero T`, a `Ptr` converted to `any`, a `*T` held as `any` or as an interface without a `Ptr`-receiver method and then tested for one that has one, a function value taking a `Ptr` (a named function or a lambda bound to a `val`) passed as a `func(*T)`, and `p, err = goCall()`.

`OptionPtr[T]` is a std struct holding a `*T`, the size of one pointer, whose zero value is empty. `OptionPtrOf(p)`, `SomePtr(ptr)` and `EmptyOptionPtr[T]()` build one; `IsDefined`, `IsEmpty`, `Get`, `GetOrElse`, `OrElse`, `Map`, `FlatMap`, `ForEach` and `ToOption` mirror `Option`, and every pointer they hand out is a `Ptr[T]`. Match one directly with `case Some(p)` / `case None()`: its `MatchView()` gives it the [sealed view](#sealed-views) `Option[Ptr[T]]`, so the match is checked for exhaustiveness.

```gala
struct Node(Value int, Next OptionPtr[Node])

func sum(n Ptr[Node]) int = n.Value + n.Next.Map((next) => sum(next)).GetOrElse(0)

func main() {
    val tail = &Node{Value: 3}
    val head = &Node(1, SomePtr(&Node(2, SomePtr(tail))))
    Println(sum(head))  // 6
}
```

### `inout` Parameters

An `inout` parameter lends the caller's place to the callee for the call. The
callee reads and writes it like a `var`, and when the call returns the caller's
place holds the final value. `inout` is a parameter modifier, like `var`, and a
reserved word.

```gala
struct Counter(var n int, label string)

// An inout parameter: the argument is `&place`.
func bump(inout c Counter, by int) {
    c.n = c.n + by
}

// An inout receiver: called on a place, with no `&`.
func (inout c Counter) inc() int {
    c.n = c.n + 1
    c.n
}

struct Point(X int, Y int)

// Every field of Point is val: an inout place is updated by replacing it.
func moveRight(inout p Point) {
    p = p.Copy(X = p.X + 1)
}

func main() {
    var c = Counter(0, "c")
    bump(&c, 5)
    c.inc()
    Println(c.n)      // 6

    var p = Point(1, 2)
    moveRight(&p)
    Println(p.X)      // 2
}
```

- **Arguments.** An argument to an `inout` parameter is `&place`. A place is a
  `var` (local, `var` parameter or package-level), an `inout` parameter, or a
  `var` field of one of these (`&pair.left`). A `Ptr[T]` the caller holds lends
  its pointee and is passed as it is. A missing `&`, or `&` of a call result or
  a literal, is [GALA-E0111](/docs/errors/gala-e0111/); `&` of a `val` or a `val`
  field is [GALA-E0076](/docs/errors/gala-e0076/). To lend a value, copy it into a
  `var` first.
- **Receivers.** `func (inout c T) m()` is called as `v.m()` on a `var`, an
  `inout` parameter, a `var` field of one, or a `Ptr[T]`. On anything else it
  is [GALA-E0114](/docs/errors/gala-e0114/), even when `m` only reads its receiver.
- **In the body.** `c` is a mutable place of type `T`: `c.f` reads a field,
  `c.f = e` writes a `var` field, `c = e` replaces the whole value (even when
  every field of `T` is `val`), and `&c` lends the place on to another `inout`
  parameter. Reading `c` as a whole (`val copy = c`) copies the value.
- **Declarations.** `inout` is allowed on function and method parameters, on
  receivers, on lambda parameters (`(inout b Buffer) => …`), and in function
  types (`func(inout Counter)`), and on interface method specs. An `inout` parameter is neither variadic nor
  defaulted ([GALA-E0111](/docs/errors/gala-e0111/)). A generic `inout x T` is
  allowed.
- **Go.** `inout x T` is the Go parameter `x *T` and an `inout` receiver a
  pointer receiver, so `bump(&c, 5)` is the Go a programmer writes with a
  `Ptr[Counter]` parameter. A read of `x` as a whole is `*x`, and an exported
  function checks its `inout` parameters for nil on entry, as it does `Ptr`
  parameters. Go code calls an exported `inout` function or method through a
  wrapper that lends the GALA body a copy of each `inout` argument, and GALA
  code calls the body itself ([Go interop](/docs/go-interop/#inout-functions-and-methods)).
- **Interfaces.** An interface may declare a method `inout`
  (`type Stepper interface { inout Step() int }`). A value fills it only when
  its type implements that method with an `inout` receiver; a Go type only
  when its method is on the no-retain allow-list below
  ([GALA-E0116](/docs/errors/gala-e0116/)). A type argument for a type
  parameter the interface constrains is held to the same rule. An interface
  value received from Go is trusted as it is.
- **Function types.** `func(inout Counter)` and `func(Ptr[Counter])` are
  distinct GALA types with the same Go type, `func(*Counter)`. A call through
  a value of a `func(inout T)` type is checked like a call of a declared
  function. A function whose parameter is not `inout`, a `func(Ptr[T])` or
  a lambda `(k) => …`, does not fill a `func(inout T)` slot: it may keep the
  pointer it is lent (GALA-E0113). Nor does an `inout` function fill a
  `func(Ptr[T])` slot, whose callers may pass a pointer they share.

The compiler checks that an `inout` borrow is exclusive and lasts only for
the call:

- **Exclusive.** One call never lends one place twice: two `inout` arguments
  naming the same place or a place and its field (`both(&c, &c)`,
  `f(&p, &p.lex)`), an `inout` receiver lent again as an argument, or a
  lambda argument reading a place the call lends, is
  [GALA-E0112](/docs/errors/gala-e0112/). Disjoint fields of one place may be
  lent together: `both(&p.left, &p.right)`.
- **No escape.** Inside the callee, nothing keeps a reference to the place
  past the call ([GALA-E0113](/docs/errors/gala-e0113/)). `&c` is only an
  argument to another `inout` parameter: it is not bound, returned, or
  passed to a parameter that is not `inout` or to Go. `c` is not captured by
  a lambda or a by-name argument, and no method value is taken on it. A
  pointer-receiver method is called on it only when its receiver is `inout`
  or, for a method of another package, borrowed. A Go pointer method is
  called on it only when it is on the compiler's no-retain allow-list
  (`bytes.Buffer.WriteString`, `strings.Builder.Grow`, ...): each entry is
  checked in CI against the Go compiler's escape analysis, and programs
  cannot add entries. A value-receiver method
  gets a copy and is always fine. To keep the value, copy it: `val n = c.n`.
- **No partial updates.** The thunk of `Try(...)` does not use an `inout`
  place ([GALA-E0115](/docs/errors/gala-e0115/)): a panic `Try` catches would
  leave the caller's place half updated. Work on a copy and assign the place
  once `Try` has succeeded.

**Moving existing code to `inout`.** `gala fix inout` rewrites the `Ptr[T]`
receivers and parameters that are only read, written and lent on (never
stored, compared, captured or passed to Go) to `inout T`: `*p` becomes `p`, and
`p` passed on to another converted parameter becomes `&p`. It transpiles the
rewritten package and leaves alone any function whose rewrite the compiler
rejects (it does not build the Go: run `gala build` after it). Public
functions keep their `Ptr` unless `--public` is given, since
converting them changes the package's API. `--dry-run` prints the diff, and
running the fix again changes nothing.

The [Ownership guide](/docs/ownership/) covers the feature with runnable
examples, each rule with its fix, Go interop, interfaces, and what hover and
`gala doc` show.

## 13. GALA Packages {#13-gala-packages}

GALA supports Go-style imports with aliases and dot imports.

```gala
import m "math"
import . "martianoff/gala/examples/mathlib"

func main() {
    val res = m.Sqrt(16.0)
    val sum = Add(10, 20) // from mathlib via dot import
}
```

A few std names are reserved and cannot be redeclared, because the language gives them built-in meaning: `Option`, `Either`, `Try`, `Immutable`, `Tuple`…`Tuple10`, `Traversable`, `Iterable`, `Sendable`, `AsyncCallback`, `Ptr`, `EmbeddedFS`, the companions `Some`, `None`, `Left`, `Right`, `Success`, `Failure`, and helpers such as `Copy` and `Equal`. A `type`, `struct` or top-level function under one of them is an error, and a sealed variant named like a companion draws a warning.

A package-level declaration whose name a dot-imported package also exports is rejected with [GALA-E0066](/docs/errors/gala-e0066/), because Go forbids it; import that package under a name, or rename the declaration.

A bare name written as a value that std declares as a type and a dot-imported package declares as a function or `val` is ambiguous, and is rejected with [GALA-E0087](/docs/errors/gala-e0087/): `Void()` beside `import . "example.com/demo/util"`, where `util` declares `func Void()`. Write `util.Void()` through a plain import, or `std.Void` through `import "martianoff/gala/std"`. In a type position (`Try[Void]`) the name is std's type.

### Unused and Blank Imports {#unused-and-blank-imports}

Every import a file writes must be used, as in Go. An import that nothing in the file refers to is rejected with [GALA-E0120](/docs/errors/gala-e0120/). A plain or aliased import is used when its name qualifies something anywhere in the file: a value, a call, a type (`strings.Builder` in a parameter or a type argument), a pattern (`case shapes.Circle(r)`), or an expression inside an interpolated string. A dot import is used when the file writes one of the package's names. Use is read from the source alone: calling a method on a value whose type comes from the package does not use the import, and neither does code GALA generates, since GALA imports what that code needs by itself. The imports GALA adds itself, such as `std`, are never reported. Dependencies are not checked yet: the rule applies to the packages of the module being built, and a dependency module's unused import is dropped from the generated Go as before, without running its package's initialization.

To import a package only for its initialization, write a blank import. The package's package-level `val`s and `var`s are initialized before `main` runs, though the file names nothing from it:

```gala
import _ "example.com/app/plugins"
```

### Package Visibility {#package-visibility}

Visibility is controlled at two levels. **Identifiers** use casing, as in Go: a `PascalCase` type, function, field or method is exported from its package; a `camelCase` one is not.

**Packages** use `internal` directories. A package under a directory named `internal` is importable only from the tree rooted at that directory's parent — Go's rule, applied to GALA import paths:

```
mylib/
  mylib.gala                   package mylib    — public
  internal/
    detail/detail.gala         package detail   — private to example.com/mylib
  sub/
    internal/
      deep/deep.gala           package deep     — private to example.com/mylib/sub
```

`a/b/c/internal/d` is importable only from the tree rooted at `a/b/c`. Only whole path elements count — a directory named `internalize` is an ordinary public package. There is no exemption for the standard library.

This lets a library share code across its own packages without adding it to the API it must keep supporting: consumers call what the parent package exports and cannot reach `internal/detail`, so it can be renamed or deleted freely. A forbidden import is rejected with [GALA-E0041](/docs/errors/gala-e0041/).

Publishing an internal package means moving it out of the `internal` directory, which changes its import path — so it is worth deciding deliberately. For an application, the whole module is already private to you; reach for `internal` where there is a real API boundary to defend, not as a default layout.

See [Dependency Management](/docs/dependency-management/) for managing external packages.

## 14. Embedding Files {#14-embedding-files}

```gala
embed val readme = "README.md"              // string
embed val static EmbeddedFS = "static/*"    // EmbeddedFS

val content = static.ReadString("static/index.html")
```

## 15. Testing {#15-testing}

GALA provides a test framework with 22 assertions, panic recovery, timing, table-driven test support, and benchmarking.

```gala
package main

import . "martianoff/gala/test"

func TestAddition(t T) T {
    val x = 1 + 1
    return Eq(t, x, 2)
}
```

### Table-Driven Tests
```gala
func TestDouble(t T) T {
    return RunCases[int, int](t,
        (sub T, input int, expected int) => Eq(sub, input * 2, expected),
        Case[int, int](Name = "zero", Input = 0, Expected = 0),
        Case[int, int](Name = "positive", Input = 5, Expected = 10),
    )
}
```

### Benchmarking
```gala
func main() {
    RunBenchmarks(
        BenchFunc(Name = "BenchmarkAdd", Func = (b B) => {
            var sum = 0
            for i := 0; i < b.N; i++ {
                sum = sum + i
            }
        }),
    )
}
```

## 16. Best Practices {#16-best-practices}

- **Prefer `val` over `var`** - Use mutable variables only when necessary
- **All parameters, lambda parameters and receivers are immutable** - Declare a parameter or lambda parameter `var` only when its body reassigns it; a receiver is never rebound, so copy it into a local `var` instead (see [Parameters](#parameters))
- **Use `Copy()` for updates** - `person.Copy(age = 31)`
- **Prefer `match` over if-else chains** for type/value dispatch
- **Use extractors** - `case Some(x) =>` not `if opt.IsDefined() { x := opt.Get() }`
- **Omit type parameters when inferrable** - `Some(42)` not `Some[int](42)`
- **Prefer `s"..."` over `fmt.Sprintf`** - `s"Hello $name"` not `fmt.Sprintf("Hello %s", name)`
- **Prefer GALA collections over Go slices** - Use `Array` or `List` from `collection_immutable`
- **Use `Option[T]`** for nullable values, **`Try[T]`** for operations that may fail
- **Use an opaque type, not an alias, for a type of its own** - `type UserID int64` is just `int64`; `opaque type UserID int64` is distinct, takes methods, and still encodes as the bare value (see [Alias, opaque type or private-field struct](#alias-opaque-type-or-private-field-struct))
- **Document exported declarations** with a `//` run directly above them - hover and `gala doc` show it, and it is carried into the generated Go, so `go doc`, gopls, pkg.go.dev and annotation tools such as `swag` read it too. Only declaration docs are carried: comments inside function bodies, trailing comments and `//line` directives are not. A Go directive (`//go:embed`, `//go:build`, `// +build`, ...) in a GALA file is [GALA-E0119](/docs/errors/gala-e0119/): embed with `embed val`, and keep code that needs a directive in a `.go` file

## 17. Dependency Management {#17-dependency-management}

GALA provides a module system similar to Go modules. See [Dependency Management](/docs/dependency-management/) for the full guide.

```bash
gala mod init github.com/user/project
gala mod add github.com/example/utils@v1.2.3
gala mod add github.com/google/uuid@v1.6.0 --go
gala mod tidy
```

## 18. Further Reading {#18-further-reading}

- [Code Examples](/docs/examples/) - More examples of GALA code
- [Streams](/docs/streams/) - Lazy, potentially infinite sequences
- [Strings](/docs/strings/) - Free functions over `string`, `Str` wrapper, and `StringBuilder`
- [Time Utilities](/docs/time-utils/) - Duration, Instant and TimeOfDay types
- [Immutable Collections](/docs/immutable-collections/) - Array, List, HashMap, HashSet, TreeSet, TreeMap
- [Mutable Collections](/docs/mutable-collections/) - Mutable collection types
- [Why GALA?](/docs/why-gala/) - Features, trade-offs, and honest assessment
- [Dependency Management](/docs/dependency-management/) - Module system and package management

## 19. IDE Support {#19-ide-support}

Every editor integration starts the language server `gala lsp`, which is part of the `gala` binary:

- **VS Code:** the [GALA extension](https://marketplace.visualstudio.com/items?itemName=GALA.gala) (`GALA.gala`) from the Visual Studio Marketplace, or from [Open VSX](https://open-vsx.org/extension/GALA/gala) for VSCodium, Cursor and other editors that use it.
- **GoLand / IntelliJ IDEA 2025.2+:** the [GALA plugin](https://plugins.jetbrains.com/plugin/31256-gala) from the JetBrains Marketplace.
- **Neovim, Helix and other LSP clients:** run `gala lsp` over stdio for `.gala` files, with `gala.mod` as the root marker.
- **Claude Code:** `/plugin marketplace add martianoff/gala`, then `/plugin install gala@gala`.

Setup for each editor, with snippets: [IDE Support](/features/ide-support/#editor-setup).

---

> **Full specification:** This page contains a summary of the GALA language specification with all major features documented. For the complete, unabridged specification with every detail and edge case, see the [GALA.MD source file on GitHub](https://github.com/martianoff/gala/blob/master/docs/GALA.MD).

{% endraw %}
