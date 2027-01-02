# GALA Language Specification

GALA (Go Alternative LAnguage) is a modern programming language that transpiles to Go. It combines Go's efficiency and simplicity with features inspired by Scala and other functional languages, such as immutability by default, pattern matching, and concise expression syntax.

---

## Table of Contents

1. [Project Structure](#1-project-structure)
2. [Variable Declarations](#2-variable-declarations)
3. [Functions](#3-functions)
   - [Local Functions](#local-functions)
   - [Named Arguments](#named-arguments)
   - [Default Parameter Values](#default-parameter-values)
   - [Evaluation Order](#evaluation-order)
   - [Self Tail Calls](#self-tail-calls)
4. [Types and Structs](#4-types-and-structs)
   - [Sealed Types (ADTs)](#sealed-types-algebraic-data-types)
   - [Type Aliases](#type-aliases)
   - [Opaque Types](#opaque-types)
5. [Interfaces](#5-interfaces)
   - [Interface Literals](#interface-literals)
6. [Control Flow](#6-control-flow)
   - [If Statement and Expression](#if-statement-and-expression)
   - [Match Expression](#match-expression)
   - [For Statement](#for-statement)
7. [Functional Features](#7-functional-features)
   - [Lambda Expressions](#lambda-expressions)
   - [Partial Function Literals](#partial-function-literals)
8. [Generics](#8-generics)
9. [Standard Library Types](#9-standard-library-types)
   - [Option Monad](#option-monad)
   - [Tuple](#tuple)
   - [Either](#either)
   - [Try Monad](#try-monad)
   - [Future Monad](#future-monad)
   - [Json](#json)
   - [Yaml](#yaml)
   - [Regex](#regex)
   - [IO Effect](#io-effect)
   - [Path](#path)
   - [Filesystem](#filesystem)
   - [Strings (free functions)](#strings-free-functions)
   - [Slices](#slices)
   - [Maps](#maps)
   - [HashMap](#hashmap)
10. [Literals and Type Conversions](#10-literals-and-type-conversions)
   - [String Interpolation](#string-interpolation)
11. [Go Built-in Functions](#11-go-built-in-functions)
12. [Immutability Under the Hood](#12-immutability-under-the-hood)
    - [Taking the Address of a Value](#taking-the-address-of-a-value)
13. [GALA Packages](#13-gala-packages)
14. [Embedding Files](#14-embedding-files)
15. [Testing](#15-testing)
16. [Best Practices](#16-best-practices)
17. [Dependency Management](#17-dependency-management)
18. [Further Reading](#18-further-reading)
19. [Documentation Comments](#19-documentation-comments)
20. [IDE Support](#20-ide-support)

---

## 1. Project Structure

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

In Bazel, run `bazel run //:gazelle` to generate and maintain these targets —
it lists every `.gala` file in `srcs` for you (and handles mixed GALA+GO
packages in the same pass). The generated rules look like:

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

The transpiler automatically passes sibling file information so that each file can resolve types, sealed types, and methods defined in other files of the same package.

### Multi-Package Projects

A project can contain many packages. One directory is one package, and a package imports another in the same module by its **full module path plus the directory path** — the same spelling Go uses:

```
myapp/
  gala.mod                     module example.com/myapp
  cmd/myapp/main.gala          package main
  internal/greet/greet.gala    package greet
```

```gala
package main

import "example.com/myapp/internal/greet"

func main() {
    Println(greet.Hello("world"))
}
```

Only `gala.mod` is required. A `go.mod` is not needed — the build generates one for its workspace.

There is no restriction on nesting depth or on directory names: `internal/`, `pkg/foo/`, and `lib/a/b/` all work, and an intermediate directory (`internal/` above) need not contain any source files of its own.

`internal` is the one directory name that carries meaning beyond layout: a package under it is importable only from the tree rooted at that directory's parent. The example above is legal because `cmd/myapp` sits inside `example.com/myapp`, the parent of `internal/`. Another module importing `example.com/myapp/internal/greet` is rejected with [GALA-E0041](errors/GALA-E0041.md). See [Package Visibility](#package-visibility).

> **Version note.** Projects where *no* top-level directory directly contains `.gala` files require a build containing the fix from PR #465. Earlier versions failed with `cannot find module providing package …: 404 Not Found`, because the project's own module path was not redirected into the build workspace. Bazel builds were never affected.

Bazel builds the same layout with one `gala_library` per directory; `bazel run //:gazelle` generates and maintains them. See [DEPENDENCY_MANAGEMENT.MD](DEPENDENCY_MANAGEMENT.MD) for depending on *other* modules, which is a separate mechanism from importing your own packages.

## 2. Variable Declarations

GALA distinguishes between immutable and mutable variables.

### Immutable (`val`)
Variables declared with `val` are immutable. They must be initialized with a value at the time of declaration. Multiple variables can be declared at once.

```gala
val x = 10
val a, b = 1, 2
// x = 20 // Compile error: cannot assign to immutable variable
```

### Mutable (`var`)
Variables declared with `var` are mutable and can be reassigned. Multiple variables can be declared at once.

```gala
var y = 20
var a, b int = 10, 20
y = 30 // OK
```

### Discarding a value
A declaration whose only name is `_` binds nothing, so `val _ = expr` and
`var _ = expr`, with or without a type, and `_ := expr` are an error,
[GALA-E0060](errors/GALA-E0060.md). Write the
expression as a statement; if the value matters, bind it to a name and use it.
Inside a lambda with no result, a call that returns only an `error` cannot be a
bare statement, so wrap it: `FromError(file.Close())`
([GALA-E0101](errors/GALA-E0101.md)).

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
Inside functions, you can use the short variable declaration operator `:=`. Variables declared this way are **immutable** in GALA.

```gala
func main() {
    z := 40
    // z = 50 // Compile error: cannot assign to immutable variable
}
```

## 3. Functions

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

> **Note:** Every parameter states its own type. GALA does not support Go-style
> grouped parameters (`func add(a, b int)`); write `func add(a int, b int)`
> instead. The same applies to struct-shorthand fields. A grouped declaration
> is rejected with [GALA-E0034](errors/GALA-E0034.md).

### Expression Functions
For simple functions, you can use the `=` syntax.

```gala
func square(x int) int = x * x
```

The result type is never inferred. Without one the function is void, exactly like
`func f() { <expr> }`: the expression is a statement, so a call is made and its result
discarded, and a `match` or `if` runs its branches as statements. A plain value — a
literal, name, operator expression or lambda — is rejected as evaluated but not used;
write the result type to return it. The same holds for each branch of that `match` or
`if`, and for the branches of any `match` or if-expression used as a statement: a branch
may make a call, assign or do nothing, but a plain value in one is evaluated but not used.

```gala
func welcome(name string) = if (name == "") Println("hello") else Println(s"hello $name")

// func pick(c bool) = if (c) 1 else 2   // error: `1` is evaluated but not used
func pick(c bool) int = if (c) 1 else 2  // returns 1 or 2
```

```gala
func greet(name string) = Println(s"hello $name")

func describe(n int) = n match {
    case 0 => Println("zero")
    case _ => Println(s"n = $n")
}

// func answer() = 42       // error: `42` is evaluated but not used
func answer() int = 42      // returns 42
```

> **Note:** In a function with a result type, the expression after `=` is implicitly the
> return value, so it is not written with `return` (`= return 42` is a parse error). In a
> match there, let each arm be its value:
>
> ```gala
> func classify(x int) string = x match {
>     case 0 => "zero"
>     case _ => "other"
> }
>
> // `case 0 => return "zero"` means the same here, and the `return` adds nothing.
> ```

### Local Functions
Named functions and methods are declared only at the top level of a file. A
function local to a body is a [lambda](#lambda-expressions) bound to a `val`; a
lambda states its result type after the parameter list, exactly where a
function does:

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
[GALA-E0052](errors/GALA-E0052.md), whose hint spells out the equivalent lambda.
A lambda takes no type parameters, so a generic helper stays at the top level.

### Parameters
A function, method or lambda parameter is an immutable binding, like a `val`:
reassigning it — with `=`, a compound assignment such as `+=`, or `++`/`--` —
is a compile error, `cannot assign to immutable variable data`, whose hint is
``declare it `var data` to reassign it``. Mark a parameter `var` to make it
reassignable. Like a `val`, it has no address: `&data` is
[GALA-E0076](errors/GALA-E0076.md) unless it is declared `var`.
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

#### Multi-Line Parameters and Trailing Commas
Parameter lists support trailing commas, enabling clean multi-line formatting:

<!-- doc-check: fragment -->
```gala
func createServer(
    host string,
    port int = 8080,
    tls bool = true,
    maxConnections int = 100,
) Server = ...

struct Cookie(
    Name string,
    Value string,
    Path string,
    MaxAge int,
)
```

Trailing commas are optional — single-line parameter lists work with or without them. This also applies to sealed type case fields, function call arguments, and tuple literals (e.g. `(model, cmd,)`), so a multi-line tuple body in a `match` arm parses cleanly.

### Named Arguments

Function calls support named arguments. Named arguments can appear in any order: each one is passed to the parameter it names.

```gala
func divide(dividend int, divisor int) int = dividend / divisor

divide(divisor = 4, dividend = 20)  // 5 — reordered to divide(20, 4)
divide(20, 4)                        // 5 — positional works too
divide(20, divisor = 4)              // 5 — positional first, then named
```

Named arguments work with struct construction, `Copy()` method overrides, function calls and method calls — including methods with type parameters of their own, such as `arr.FoldLeft(initial = 0, f = (acc, x) => acc + x)`.

Positional arguments come first. Once an argument is named, every argument
after it is named too, in every call form: function and method calls, struct
and sealed case constructors, and `Copy()` (whose overrides are all named). A
positional argument after a named one is [GALA-E0105](errors/GALA-E0105.md):

<!-- doc-check: error GALA-E0105 -->
```gala
func divide(dividend int, divisor int) int = dividend / divisor

val q = divide(dividend = 20, 4)
// error[GALA-E0105]: positional argument `4` follows named argument `dividend`
```

Each parameter or field takes one argument. Naming it twice, or naming one
that a positional argument already fills (`divide(20, dividend = 4)`), is
[GALA-E0136](errors/GALA-E0136.md), in every call form:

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
func log(msg string, timestamp time.Time = time.Now()) {
    Println(s"[$timestamp] $msg")
}
log("starting")  // timestamp = current time at each call
```

A default is evaluated at the call site but resolved where it is written: its
names mean what the imports of the file that declares it make them mean, never
what the caller's imports do. A default in a file that dot-imports `pa` names
`pa`'s `Point`, even where the calling file dot-imports another package with a
`Point` of its own. A name that only the caller's imports resolve is undefined
([GALA-E0023](errors/GALA-E0023.md)), reported at the default in its own file.
This holds for a call in another package and for one in another file of the
same package.

A default is evaluated in the **callee's scope**, left to right, after the
arguments the call passes:

- It may read the parameters **before** its own, bound to the values the call
  passes for them, explicitly or by their own defaults. An argument is
  evaluated once, however many defaults read it.
- It may not read its own parameter or a later one
  ([GALA-E0094](errors/GALA-E0094.md)).
- It may call its own function, but a call there that leaves out its parameter
  takes that parameter's default again, which never ends: `b int = f(1)` in
  `func f(a int, b int = f(1))` is an error, directly or through the defaults
  of other functions ([GALA-E0135](errors/GALA-E0135.md)). `f(1, 2)` is fine.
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
([GALA-E0098](errors/GALA-E0098.md)), as in Scala: `struct Rect(W int, H int = W)`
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
- Default expression type must match the parameter type (e.g., `x int = "hello"` is a compile error)
- Parameters with defaults must be contiguous at the end of the parameter list
- Missing required arguments produce a clear error pointing to the GALA source line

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

### Function Type Parameters (Higher-Order Functions)
GALA supports functions as first-class values. You can pass functions as parameters and return them from other functions.

#### Basic Function Parameters
Use the `func` keyword followed by the parameter and return types:

```gala
func apply(x int, f func(int) int) int = f(x)

func main() {
    val double = (x int) => x * 2
    val result = apply(5, double) // result = 10
}
```

#### Generic Function Parameters
Function type parameters work seamlessly with generics:

```gala
func transform[T any, U any](value T, f func(T) U) U = f(value)

func main() {
    val result = transform[int, string](42, (x int) => fmt.Sprintf("%d", x))
}
```

#### Functions Returning Functions
Functions can return other functions:

```gala
func multiplier(factor int) func(int) int {
    return (x int) => x * factor
}

func main() {
    val triple = multiplier(3)
    val result = triple(10) // result = 30
}
```

#### Function Parameters with Multiple Arguments
Function types can have multiple parameters:

```gala
func combine(a int, b int, f func(int, int) int) int = f(a, b)

func main() {
    val sum = combine(3, 4, (x int, y int) => x + y)      // sum = 7
    val product = combine(3, 4, (x int, y int) => x * y)  // product = 12
}
```

#### Function Parameters in Generic Methods
Methods on generic structs can accept function parameters:

```gala
type Box[T any] struct { Value T }

func (b Box[T]) Transform[U any](f func(T) U) Box[U] = Box[U](Value = f(b.Value))

func main() {
    val intBox = Box[int](Value = 42)
    val strBox = intBox.Transform((x int) => fmt.Sprintf("Value: %d", x))
}
```

#### By-Name Arguments (Thunk Sugar)
When a parameter's expected type is a **zero-arg** function type (`func() T` or
the void `func()`), you may pass a plain expression where a lambda is expected.
The expression is automatically lifted into `() => expr`, so it is evaluated
lazily — each time the thunk is invoked — instead of eagerly at the call site:

<!-- doc-check: fragment -->
```gala
func runTwice(body func() int) int = body() + body()

func main() {
    // These two calls are identical — the bare expression is lifted to a thunk.
    val a = runTwice(compute())        // sugar: compute() runs on each body() call
    val b = runTwice(() => compute())  // explicit lambda

    // The headline case — the async constructor takes a `func() T`:
    val f = Future(loadFromDB(id))     // same as Future(() => loadFromDB(id))
    val g = Future[int](expensive())   // T may be explicit or inferred from the body
}
```

The element type `T` is inferred from the lifted expression's own type, so
`Future(compute())` where `compute() int` yields a `Future[int]`.

This sugar is purely additive: it only applies where a `func() T` is expected
(passing a bare `T` there would otherwise be a type error), and an argument that
is *already* a function value is passed through untouched — never double-wrapped.
So is a value of a named function type (`type Getter func() int`,
`type Action func()`) whose function type is the slot's, however it is
reached — a variable, a field, a call, a conversion: a `Getter` for a
`func() int`, an `Action` for a `func()`. Where the slot's function type is
another, the value is the thunk's result: a `Getter` for a `func() Getter`,
or for a `func() T` whose `T` is not yet inferred, as for a type's `Apply`
(`Try(g)` is a `Try[Getter]`, while a generic function that infers its `T`
from `g` binds it from `g`'s function type).
A `T` the slot names that is the enclosing function's own type parameter is
known, not left to infer: in `func h[U any](g GThunk[U]) Try[U] = Try(g)`, `g`
is the `func() U` itself. A generic call filling the slot is typed by it: with
`func run[T any](f GThunk[T]) T`, `Try(run(f))` filling a `Try[GThunk[int]]`
binds `run`'s `T` to `GThunk[int]`, so `f` is a by-name value of it, and filling
a `Try[int]` binds it to `int`, so `f` is passed as the function.
A result or `val` of the thunk type itself takes no value by name, so only
the first reading fits it: `func k(f GThunk[int]) GThunk[int] = run(f)` binds
`T` to `GThunk[int]`, so `f` is a by-name value of it.
For multi-argument function parameters (`func(a, b) T`) you must still write an
explicit lambda; only zero-arg function parameters accept a bare expression.

Related: a zero-arg *function reference* can likewise be passed directly (the
"Function reference sugar" under Error Handling, e.g. `Try(os.TempDir)`). The
difference is that a reference passes the existing function value, whereas
by-name sugar wraps an arbitrary expression in a fresh thunk.

### Variadic Functions
GALA supports variadic functions using the `...T` syntax, allowing functions to accept a variable number of arguments. The variadic parameter must be the last parameter.

```gala
// Simple variadic function
func sum(numbers ...int) int {
    var total = 0
    var i = 0
    for ; i < numbers.Size() ; {
        total = total + numbers[i]
        i = i + 1
    }
    return total
}

// Usage
val result = sum(1, 2, 3, 4, 5) // result = 15
```

#### Generic Variadic Functions
Variadic functions can be combined with generics for flexible factory functions.

```gala
func listOf[T any](elements ...T) List[T] {
    var result = EmptyList[T]()
    var i = elements.Size() - 1
    for ; i >= 0 ; {
        result = result.Prepend(elements[i])
        i = i - 1
    }
    return result
}

// Usage
val numbers = listOf(1, 2, 3)
val names = listOf("Alice", "Bob", "Charlie")
```

Collections are built through these named constructor functions — `ListOf`,
`ArrayOf`, `HashMapOf`, `EmptyList` — never by calling the type itself. Scala's
`List(1, 2, 3)` is [GALA-E0043](errors/GALA-E0043.md), and calling a method a
type does not declare is [GALA-E0044](errors/GALA-E0044.md).

#### Spreading Slices
You can spread a slice into a variadic function call using `...`.

<!-- doc-check: fragment -->
```gala
val items = SliceOf(1, 2, 3, 4)
val total = sum(items...)  // Spreads slice as variadic arguments
```

### Methods
GALA supports methods as well as generic methods on structs. Methods are declared by providing a receiver before the function name. GALA methods can have their own type parameters.

```gala
type Box[T any] struct { Value T }

// Simple method
func (b Box[T]) GetValue() T = b.Value

// Generic method on a generic struct
func (b Box[T]) Transform[U any](f func(T) U) Box[U] = Box[U](Value = f(b.Value))

func main() {
    val b = Box[int](Value = 10)
    val s = b.Transform((i int) => "Value is " + fmt.Sprintf("%d", i))
}
```

A method's type parameter named like one of its receiver's (`func (b Box[T]) Fold[T any](...)`)
is the receiver's: a call may write its type argument (`Box(3).Fold[int](...)`), and writing
another one than the receiver's (`Box(3).Fold[float64](...)`) is [GALA-E0146](errors/GALA-E0146.md).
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
has no address: `&p` is [GALA-E0076](errors/GALA-E0076.md). A pointer receiver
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

## 4. Types and Structs

### Structs
GALA supports two ways to define structs: traditional Go-style blocks and concise shorthand declarations. In both cases, fields are **immutable by default**. To make a field mutable, use the `var` keyword.

#### Shorthand Struct Declaration
A concise way to define a struct, similar to Scala case classes.

```gala
struct Person(name string, age int, var score int)
```

Generic type parameters are supported in the same position as for generic functions — between the name and the `(`:

```gala
struct Box[T any](Value T)
struct Pair[A any, B any](First A, Second B)

val b = Box[int](Value = 42)
val p = Pair(First = 1, Second = "two") // type params inferred from arguments
```

A field may share its name with a type, generic or not. In type position the name always means the type, so `b.Mode` below is the field and `Mode[T]` is the sealed type:

```gala
sealed type Mode[T any] {
    case Count(Fn func(int) T)
    case Text(Fn func(string) T)
}

struct Box[T any](Mode Mode[T])

func (b Box[T]) Run(n int) T = b.Mode match {
    case Count(fn) => fn(n)
    case Text(fn) => fn(s"$n")
}
```

#### Block Struct Declaration
Traditional Go-style declaration. A field takes no Go struct tag ([GALA-E0085](errors/GALA-E0085.md)): JSON and YAML keys are set on [`Codec[T]`](#json).

```gala
type Person struct {
    Name string    // Immutable
    age  int       // Immutable
    var Score int  // Mutable
}
```

#### Struct Construction
Structs can be constructed using traditional Go-style named fields or using a functional shorthand (positional or named arguments).

<!-- doc-check: fragment -->
```gala
// Named fields (Go-style)
val p1 = Person{Name: "Alice", Age: 30}

// Positional fields (Functional-style)
val p2 = Person("Bob", 25)

// Named arguments (Functional-style)
val p3 = Person(age = 20, name = "Charlie")
```

#### Struct Field Defaults

A shorthand struct's field list reuses the parameter syntax, so a field can
declare a default. A construction that omits the field gets that default:

```gala
struct Cfg(Name string, Mask rune = '•', Tries int = 3)

val a = Cfg(Name = "a")            // Mask = '•', Tries = 3
val b = Cfg("b")                   // same, positionally
val c = Cfg(Name = "c", Tries = 9) // Mask = '•', Tries = 9
```

Defaults are evaluated at each construction, not once at declaration — the same
rule [default parameter values](#default-parameter-values) follow:

```gala
struct Entry(Msg string, At time.Time = time.Now())
```

A field default may not read a field of the struct, its own or another, nor a
package-level val spelled like one ([GALA-E0098](errors/GALA-E0098.md)); it
may read other package-level names.

Omitting a field that declares **no** default is an error
([GALA-E0045](errors/GALA-E0045.md)), so a constructor call cannot quietly leave
a zero where a value belongs:

<!-- doc-check: error GALA-E0045 -->
```gala
struct Cfg(Name string, Tries int)

val c = Cfg(Name = "a")
// error[GALA-E0045]: missing required field "Tries" in construction of "Cfg"
```

A default is set in the same literal as the supplied fields, so outside its own
package a shorthand struct with an unexported field has no constructor call,
even when that field has a default: `lib.Box(1)` for
`struct Box(N int, seen bool = false)` is
[GALA-E0043](errors/GALA-E0043.md). Call a constructor function the package
exports, or start from the zero value `lib.Box{}`.

For Go callers, which build a struct as a composite literal and so skip its
defaults, an exported shorthand struct whose fields are all exported gets a
constructor `New<T>(...)`: each field without a default is a parameter, and
each field with one is an option, `With<T><Field>(v)`, applied over its
default. `struct Cfg(Name string, Tries int = 3)` gives Go
`NewCfg("a", WithCfgTries(5))`. It is not generated under a name the package
already declares. See the
[Go interop guide](GO_INTEROP.MD#shorthand-structs-have-go-constructors).

##### What stays partial, and why

The check applies to **shorthand-declared GALA structs only**. Everything that is
or mirrors a Go struct keeps Go's partial-literal semantics, because Go's
zero-value contract is what the Go boundary runs on:

| Form | Partial construction | An omitted field takes |
|------|----------------------|-------------------------|
| `struct Cfg(...)` via call syntax — `Cfg(Name = "a")`, `Cfg("a")` | rejected | its declared default |
| `struct Cfg(...)` via literal — `Cfg{Name: "a"}` | allowed | its declared default, else its type's default value |
| `type Cfg struct { ... }` — any syntax | allowed | its type's default value |
| A Go-imported type — `url.URL{...}` or `url.URL(Scheme = "x")` | allowed | Go's zero value |

A field whose type has no [default value](#default-values) (`Try`, a sealed
type without a default case) cannot be left out of any GALA struct
([`GALA-E0075`](errors/GALA-E0075.md)).

This is the Go-interop boundary, not an inconsistency:

- **A Go struct can only be constructed partially.** `url.URL` has ten fields and
  callers set two; `http.Server` and `tls.Config` are the same shape. Requiring
  every field would make the entire Go standard library unconstructable. So a
  Go-imported type stays partial *whichever syntax names it* — the call form is
  sugar for the literal, not a GALA constructor.
- **The block form is GALA's Go-shaped struct.** `type Cfg struct { ... }`
  mirrors a Go declaration field for field, which is what makes it the right
  choice for a type crossing into Go — and it has no syntax for a field default,
  so requiring every field would leave no way to opt out. The standard library
  depends on this: a HAMT node in `collection_immutable` sets two of its four
  fields and means the rest to be zero.
- **`Cfg{...}` is a literal, not a constructor call.** It may leave out a field
  that has no declared default, and that field takes its type's default value
  — Go's zero value for a number or a string. A field it leaves out that
  declares a default still takes it, so no spelling skips a declared default.

The shorthand form is the one place GALA declares a *constructor* rather than a
*layout*, so it is the one place the language can promise a fully-initialized
value. Prefer it for GALA-native types; use the block form for types that exist
to meet Go.

`Copy` is unaffected by all of this: it carries every field forward from the
receiver, so an omitted field keeps its current value rather than being
re-defaulted.

A named argument that names no field is an error for every form called with
call syntax — shorthand, block form, and a Go struct whose fields the Go type
info lists (a field named twice is [GALA-E0136](errors/GALA-E0136.md)):

<!-- doc-check: error GALA-E0045 -->
```gala
type Cfg struct {
    Name string
    Tries int
}

val c = Cfg(Name = "a", Retries = 2)
// error[GALA-E0045]: unknown field "Retries" in construction of "Cfg"
```

A struct declared in a hand-written `.go` file of the package itself (`package
main` included) is built with named arguments like an imported Go struct: a Go
composite literal of plain fields, its unexported fields usable since they are
the package's own, and a lambda passed for a function-typed field typed by it.

<!-- doc-check: fragment -->
```gala
// sibling.go: type Bag struct { Items []string; Score func(int) int }
val b = Bag(Items = go_interop.SliceOf("a"), Score = (n) => n * 2)
```

### Automatic Copy and Equal Methods
Every GALA struct automatically provides `Copy()` and `Equal(other)` methods. A shorthand struct also gets a `String()` method, which prints it as `Name(field, …)` ([How Values Print](#how-values-print)).

#### Copy Method with Overrides
The `Copy()` method allows creating a copy of a struct with optional field overrides. This is similar to Scala's `copy` method.

<!-- doc-check: fragment -->
```gala
val p1 = Person("Alice", 30)
val p2 = p1.Copy(age = 31) // p2 is Person("Alice", 31)
```

If no overrides are provided, it performs a complete copy of the original object.

A type may declare a `Copy` method of its own with parameters. A call with a positional argument, or one named after a parameter that is no field the calling package can name, calls that method. A call whose arguments all name fields still copies the value with those fields replaced.

An override can be any expression, including a lambda, a partial function, or an `if`/`match` expression. The overridden field's declared type is the expected type, the same as for a named constructor argument, so a lambda's parameter types are inferred from the field. On a generic struct, the receiver's type arguments fill in the field type. The receiver is evaluated exactly once:

```gala
struct Calc(Label string, Op func(int) int)

val c = Calc(Label = "id", Op = (x) => x)
val inc = c.Copy(Op = (x) => x + 1) // x is int, taken from the field type
```

**Note:** Providing an override on non-struct types will result in a compilation error.

On a pointer to a struct (`p *Person`), `p.Copy(...)` copies the struct the pointer points to and is a `Person`, not a `*Person`. Using it where a `*Person` is expected is [GALA-E0153](errors/GALA-E0153.md); for a pointer to the copy, take the address of a `var` holding it.

#### Equal Method
The `Equal(other)` method compares the struct with another of the same type, deeply comparing all fields.

<!-- doc-check: fragment -->
```gala
val p1 = Person("Alice", 30)
val p2 = Person("Alice", 30)
val same = p1.Equal(p2) // true
```

#### Equality: `==` and `!=`
`==` is structural, and uses a type's `Equal` method when it has one, in generic and concrete code alike. `a == b` means `a.Equal(b)`, and `a != b` means `!a.Equal(b)`, for every type with an `Equal(other T) bool` method: every struct, sealed type and tuple (their `Equal` is synthesized), `Option`, `Either` and `Try`, the immutable collections (`List`, `Array`, `HashSet`, `HashMap`, `TreeSet`, `TreeMap`), any type that declares its own `Equal`, and a Go type such as `time.Time` whose `Equal` takes the type itself. Values compare by value, as Scala's case classes do: two values built separately with the same contents are `==`.

```gala
package main

import . "martianoff/gala/collection_immutable"

struct Route(name string, stops List[string])

func main() {
    val a = Route("r", ListOf("a", "b"))
    val b = Route("r", ListOf("b").Prepend("a"))
    Println(a == b)                             // true: Equal compares the stops
    Println(ListOf(1, 2) == ListOf(1, 2))       // true
    Println(HashSetOf(1, 2) != HashSetOf(2, 1)) // false: same elements
}
```

Where Go's `==` gives the same answer as `Equal`, the comparison stays Go's `==` and costs nothing extra: a type made of primitives only, through its fields, cases and type arguments, with no `Equal` of its own anywhere in it — `struct Point(x int, y int)`, `Option[int]`, `(int, string)`, a sealed type whose cases hold primitives. A float compares by IEEE rules either way, so a NaN equals nothing. Ordering is different: `Sorted`, `SortBy`, `TreeMap`/`TreeSet` keys, `CompareValues` and `CompareFloat` (and so the `Compare` of a named or opaque float type) order floats like Go's `cmp.Compare`, so a NaN sorts before every other value and a NaN tree key is found again. `==`, hash collections and the `test` package's `Less`/`Greater` assertions keep IEEE semantics, under which a NaN is unordered.

On a type parameter constrained by `comparable`, or by a Go interface that embeds `comparable` (`interface { comparable; Name() string }`), `a == b` is true when Go's `==` is, or when the values' `Equal` method says so: a `List` passed as `T` compares by its elements, a struct or sealed type by value, a primitive and a pointer with Go's `==`. A generic function gives the same answer as the comparison written out.

A Go type compares with its `Equal` method when that method is in the value's own method set and its signature is exactly `Equal(T) bool`, `T` being the type itself. `time.Time` is one: its `Equal` compares instants, so two `time.Time`s of the same instant in different locations are `==`. An `Equal` declared on the pointer only (`func (x *T) Equal(o T) bool`), or one that takes `*T` or another type, is not used, and `==` on that type stays Go's, in generic code as well.

`==` keeps Go's meaning where there is no `Equal`:

| Operands | `==` compares |
|----------|---------------|
| pointers (`*T`, `Ptr[T]`), and so a mutable collection, which is used through one | identity. A struct *holding* a pointer compares with `Equal`, which compares what the pointer points to |
| interfaces (`any`, a GALA interface) | as Go compares interface values |
| a Go type with no `Equal(T) bool` of its own (`time.Duration`, a plain Go struct) | with Go's `==` |
| a value and `nil` | as Go does |

**Inside a type's own `Equal`**, `==` on that same type, or on a type that holds it by value (`Option[T]`, a tuple, a `List[T]`), is Go's `==`: lowering it would call the method being defined. On a type Go cannot compare it is [GALA-E0084](errors/GALA-E0084.md); compare the fields instead. `==` on a field of another type still compares with that type's `Equal`.

A generic function that `Equal` calls is not inside it: `==` on its `comparable` type parameter calls `Equal`, which would call the function again. So a type's own `Equal` may not pass its type, or a type that holds it by value, to a generic function or method as the type argument of a `comparable` type parameter (or of one whose constraint embeds `comparable`): `same(p, o)` in `Point`'s `Equal`, for `func same[T comparable](a T, b T) bool`, is [GALA-E0108](errors/GALA-E0108.md). Pass the fields instead (`same(p.x, o.x)`). The same holds for a method of a generic type with a `comparable` type parameter (`Pair(p, o).Same()`), and for a call that a function or method of the same file makes when `Equal` calls it. A call made through a function value, or by a function declared in another file or package, is not checked and recurses the same way.

```gala
package main

struct Code(value string)

// Codes are equal ignoring a "#" prefix. `c == o` in here is Go's ==.
func (c Code) Equal(o Code) bool = c == o || "#" + c.value == o.value || c.value == "#" + o.value

func main() {
    Println(Code("a1") == Code("#a1")) // true: == calls Code's Equal
}
```

`==` on values that Go cannot compare and that have no `Equal` — a function, a Go slice or map, a Go type holding one, a type parameter constrained by `any` — is [GALA-E0084](errors/GALA-E0084.md). So is `==` on a struct, sealed type or tuple that holds a function, unless it declares its own `Equal`: the synthesized one would find the function equal to nothing, not even itself. With a literal on the left, `0 == a` calls `a.Equal(0)`. Hand-written Go that compares GALA values with its own `==` keeps Go's meaning; see [Go Interop](GO_INTEROP.MD).

#### Apply Method
If a struct has an `Apply` method, it can be called like a function. GALA automatically expands `object(args)` to `object.Apply(args)`.

```gala
type Append struct { Name string }
func (a Append) Apply(param string) string = param + a.Name

val a = Append("cherry")
val res = a("apple") // expanded to a.Apply("apple")
```

If the struct has no properties, it can be called using the type name directly without explicit instantiation:

```gala
type Implode struct {}
func (i Implode) Apply(params []string) string = strings.Join(params, "")

val res = Implode(SliceOf("a", "b")) // expanded to Implode{}.Apply(SliceOf("a", "b"))
```

### Type Aliases

`type X Y` declares an **alias**: a second name for an existing type, not a new
type. The alias and its target are the same type and are interchangeable
everywhere — a value of one *is* a value of the other, with no conversion and no
separate identity.

<!-- doc-check: fragment -->
```gala
type MyString string
type Millis   int64
type Handler  func(Request) Response
type Coord    Point                    // Point is a struct in this package
```

Aliases transpile to Go type aliases (`type X = Y`), which is what makes them
transparent: methods on the target are available through the alias, and an
alias declared in one file is visible to every file in the same package.

An alias can take type parameters. `Conv[int, string]` below *is*
`func(int) string`, so a lambda in its place is typed by it:

```gala
type Conv[A any, B any] func(A) B

struct Step[A any, B any](In A, Run Conv[A, B])

func main() {
    val step = Step(In = 3, Run = (x) => s"<$x>")   // x is int, the result string
    Println(step.Run(step.In))
}
```

A generic alias transpiles to a Go generic alias
(`type Conv[A any, B any] = func(A) B`), which Go accepts from 1.24 on. The
`go.mod` files `gala build` generates declare `go 1.25`, the oldest Go GALA supports.

#### Generic aliases

A generic alias names every instance of its target at once. It can take any
number of parameters, with constraints (`comparable`, an interface), fix some
of the target's arguments, or name another alias:

<!-- doc-check: fragment -->
```gala
type Result[T any] Either[AppError, T]            // fixes the error type
type Pairs[K comparable, V any] Array[Tuple[K, V]]
type StrMap[V any] HashMap[string, V]               // partially applied
type Again[T any] Result[T]                         // alias of an alias
type Labels[L Labeled] Array[L]                     // interface constraint
```

`Result[int]` *is* `Either[AppError, int]`, so everything that reads a type's
structure sees the target with the arguments substituted:

| Use | Example |
|---|---|
| Parameters, results, fields, `val`s, element types | `func parse(s string) Result[int]`, `Array[Result[int]]` |
| Constructors typed from the expected type | `func parse(s string) Result[int] = if (s == "") Left(AppError(1)) else Right(s.Size())` |
| Matching an alias-typed value | `r match { case Right(v) => …; case Left(e) => … }` |
| Methods of the target | `val r Res[int] = Success(2)` then `r.Map((v) => v + 1)` |
| Codecs | a struct field typed `Maybe[string]` encodes as the `Option[string]` it is |
| Concurrency boundaries | a `val` typed `Items[int]` (an alias of an immutable `Array`) may be captured by a `Future`; an alias of a `collection_mutable` type may not ([GALA-E0037](errors/GALA-E0037.md)) |

A generic alias takes no methods at all, whatever it names, and neither does
an alias of one (`type IntResult Result[int]`) — Go has no methods through a
generic alias ([GALA-E0048](errors/GALA-E0048.md)). A wrong number of type
arguments (`Result[int, string]`) or an argument that breaks a constraint
(`Pairs[func(), int]`, where `K` is `comparable`) is reported by the Go
compiler, mapped to the GALA line.

An alias is only a name. It is not a struct, which is a type of its own with
its own fields, methods and identity, and not the planned `opaque type`, which
will hide its representation behind a distinct type. Reach for a generic alias
to shorten a long instantiation that recurs; reach for a struct when the value
needs an identity or methods.

#### What an alias can do

| Use | Example | Notes |
|---|---|---|
| Annotate a type | `val s MyString = "hello"` | The alias stands wherever the target does |
| Convert | `Millis(v)`, `MyString(s)` | The ordinary [type conversion](#type-conversions) — `Millis(v)` *is* `int64(v)` |
| Construct, when the target is a struct | `Coord(1, 2)`; `Twin(1, 2)` for `type Twin[T any] Pair[T]` | Reaches the target's fields, so named and positional construction both work. A generic alias infers its type arguments from the fields and the expected type, as the struct does (`Twin(1, 2)` is a `Twin[int]`) |
| Carry a generic instantiation | `type IntPair Pair[int]` then `IntPair(1, 2)` | The alias names the instantiation; do not re-apply type arguments. It takes no methods — see below |
| Take methods, when the target is a **plain local type** | `func (c Coord) Sum() int = c.X + c.Y` | Legal because the receiver base type `Point` is declared in this package |

#### What an alias cannot do

**It cannot take a method unless its target is a plain type declared in this
package.** The receiver base type is the *target*, and Go accepts a method only
on a plain, locally declared type — so a built-in, an imported type, an unnamed
composite (slice, map, func), an instantiated type and any generic alias are
all [GALA-E0048](errors/GALA-E0048.md):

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

The alias chain is followed to its end, so `type A int64; type B A` makes a
method on `B` illegal for the same reason. A pointer target is fine when it
points at a local type — `type PP *Point` puts the method on `Point`.

Declare an [opaque type](#opaque-types) when you need methods of your own:

```gala
opaque type Millis int64

func (m Millis) Seconds() float64 = float64(m) / 1000.0
```

**It does not create a distinct type.** An alias cannot be matched, overloaded
or type-switched apart from its target, and it does not make an illegal
assignment illegal — `MyString` and `string` are one type. For a separate
identity, declare an [opaque type](#opaque-types).

> **Note:** Type aliases are generally not recommended. Prefer using the original type directly — it keeps code clearer and avoids indirection. Type aliases are mainly useful for Go interop scenarios where you need to bridge between GALA and existing Go type names, or when mixing `.gala` and `.go` files in the same package (where GALA type aliases avoid dot-import conflicts with Go type alias declarations).

#### Alias or single-field struct

To give a value a name of its own, choose between an alias and a struct with
one field. They differ in what the compiler checks and in what a codec writes:

| | `type UserID int64` | `struct UserID(Value int64)` |
|---|---|---|
| Distinct type | No — an `int64` is accepted where a `UserID` is expected | Yes — an `int64` is not a `UserID` |
| Methods of its own | No — [GALA-E0048](errors/GALA-E0048.md) | Yes |
| Arithmetic and ordering | Yes — `id + 1`, `a < b` | No — Go rejects `+` and `<` on a struct; use `.Value` |
| `HashMap` key | Yes, hashed as its target | Only with a `Hash() uint32` method ([`Hashable`](#custom-key-types)); without one, `Put` panics with `cannot hash type main.UserID: ... must be a primitive or implement std.Hashable interface` |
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

Pick the alias to keep a plain value on the wire; pick the struct for a type a
bare `int64` cannot pass for, or one with methods. The two encode differently,
so switching breaks documents already written: `{"user_id":42}` read as the
struct form is `Failure(json at pos 11: expected '{')`.

An [opaque type](#opaque-types) combines the two: a type a bare `int64` cannot
pass for, with methods and operators, that is still written as the bare value.

### Opaque Types

`opaque type X Y` declares a **new, distinct type** whose values are
represented exactly like values of `Y`, its *underlying type*. It transpiles to
a Go defined type (`type X Y`), so it costs nothing at run time.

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

**Distinct.** `UserID`, `int64` and another `opaque type OrderID int64` are
three types. A value never converts implicitly between an opaque type and its
underlying type, or between two opaque types — at an argument, a `val` / `var`
declaration or assignment, a return, or a constructor field — and GALA reports
[GALA-E0064](errors/GALA-E0064.md) with the conversion to write:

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

Untyped constants still mix, as in Go: `id == 42`, `lookup(7)`,
`val zero Millis = 0` and `wait + 500` are all fine.

**Conversion is unrestricted.** `UserID(n)` and `int64(id)` are ordinary
conversions, legal in every package, so an opaque type keeps IDs and units
apart but does **not** hide its representation: any caller can build a
`UserID` from any `int64`. A value that must be impossible to build without a
check is a struct with a private field and a constructor function (see the
comparison below). Converting one opaque type straight into another,
`OrderID(userID)`, is [GALA-E0063](errors/GALA-E0063.md); when the change of
kind is intended, go through the underlying type: `OrderID(int64(userID))`.

**Operators** come from the underlying type and work on the opaque type
itself: `+`, `-`, `<`, `==` on two `Millis` give a `Millis` (or a `bool`).
Whether `Millis * Millis` means anything is up to you.

**Methods.** An opaque type starts with no methods: those of its underlying
type are **not** inherited — `opaque type Timeout time.Duration` has no
`.Seconds()`. Declare methods in GALA, or in a hand-written `.go` file of the
same package. A `String() string` method makes the type a
`fmt.Stringer`, used by `Println` and string interpolation.

**Hash and Compare are generated**, so an opaque type works as a `HashMap` or
`HashSet` key and in `TreeSet`, `TreeMap` and `Sorted()`: `Hash() uint32` for
every opaque type, and `Compare(other T) int` (which makes it an `Ordered[T]`)
for every one except those over `bool`. Each is skipped when the type already
declares it, in GALA or in a `.go` file of the package. `==` is Go's, unless the
type declares `Equal(other T) bool`, which `==` then calls.
Hover, completion and `gala doc` list the generated methods, marked
*synthesized*.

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

**Underlying types.** An opaque type is declared over a scalar; anything else
is [GALA-E0062](errors/GALA-E0062.md):

| Underlying type | Allowed |
|---|---|
| `bool`, `string`, every integer and floating-point kind, `rune`, `byte` | Yes |
| An alias that names one of those | Yes |
| A Go named scalar (`time.Duration`, `os.FileMode`) | Yes — its methods are not inherited |
| Another opaque type | No — declare it over the underlying type instead |
| A struct, a sealed type, a GALA collection | No — a distinct type over it loses all of its methods |
| A Go slice, map, pointer or channel; an interface; a function type | No |
| A bare type parameter (`opaque type Box[T any] T`) | No |

**Encoding.** A JSON or YAML codec writes an opaque type as its underlying
value — as a struct field, inside an `Option`, `Array` or `List`, and as a
`HashMap` key (over `string`) or value — including an opaque type declared in
another package or instantiated with phantom type arguments, and as the root
value (`json.Value[UserID]().Encode(UserID(42))` is `42`). `struct User(Id
UserID)` is `{"id":42}`.

**Pattern matching.** `case UserID(n)` unwraps an opaque value and matches its
one sub-pattern against the underlying value: `n` binds an `int64`,
`UserID(0)` compares it with a literal, `UserID(_)` ignores it. Any other number
of sub-patterns is [GALA-E0065](errors/GALA-E0065.md). On an `any`, interface or type-parameter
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
passes for the other ([GALA-E0064](errors/GALA-E0064.md)), and converting one
into the other directly is [GALA-E0063](errors/GALA-E0063.md):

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
`opaque type Box[T any] T` is [GALA-E0062](errors/GALA-E0062.md).

An opaque type is declared at the top level of a file; `opaque` is a keyword.
Its zero value is the underlying zero value (`UserID(0)`); use
`Option[UserID]` for "no ID".

#### Alias, opaque type or private-field struct

| | `type UserID int64` | `opaque type UserID int64` | `struct Email(v string)` |
|---|---|---|---|
| Distinct from the underlying type | No — it *is* `int64` | Yes ([GALA-E0064](errors/GALA-E0064.md)) | Yes |
| Methods of its own | No ([GALA-E0048](errors/GALA-E0048.md)) | Yes | Yes |
| Operators and ordering | Yes | Yes, on the opaque type | No |
| Who can build one | Anyone — it is an `int64` | Anyone: `UserID(n)` in every package | Only its own package; others call the constructor function it exports |
| Unwrapping | Nothing to unwrap | `int64(id)` | Only through a method its package exports |
| `HashMap` key, `Sorted` | Yes | Yes (generated `Hash` / `Compare`) | Only with `Hash` / `Compare` methods |
| JSON / YAML | The bare value | The bare value | An object, decodable only through `Validate` ([Structs With Private Fields](#structs-with-private-fields)) |
| Run-time cost | None | None | A struct, with an `Immutable` box per field |

Use an alias to give an existing type a second name (mostly for Go interop),
an opaque type for IDs, units and other values that must not be mixed up, and
a struct with a private field for a value that must be valid by construction —
an email address, a non-empty name.

### Sealed Types (Algebraic Data Types)

Sealed types define algebraic data types (ADTs) concisely. The transpiler auto-generates the parent struct, companion objects, `Apply`/`Unapply` methods, `Copy`, and `Equal`. To test which variant a value is, `match` on it — that is the idiomatic (and exhaustive) approach.

A variant has at most 10 fields, the widest std tuple its `Unapply` returns them in ([GALA-E0072](errors/GALA-E0072.md)); group related fields into a struct.

#### Basic Sealed Type
```gala
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
    case Point()
}
```

Parentheses are optional on zero-field variants. The declaration above can also be written as:

```gala
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
    case Point                   // bare identifier is equivalent to `case Point()`
}
```

The same applies in match patterns — `case Point` and `case Point()` are interchangeable:

<!-- doc-check: fragment -->
```gala
val desc = s match {
    case Circle(r) => ...
    case Rectangle(w, h) => ...
    case Point => "a point"       // bare form
    // case Point() => "a point"  // equivalent
}
```

And in expressions: a zero-field variant written without parentheses where a value is expected is that variant's value, so `val p = Point` is `val p = Point()`. A generic one takes its type arguments from the slot it fills, as with the parentheses (`val s Option[int] = None`).

Variants with one or more fields always require parentheses (`case Rectangle(w, h)`, not `case Rectangle`). Writing the bare form for a field-bearing variant is rejected with [GALA-E0039](errors/GALA-E0039.md): a bare identifier is otherwise a variable binding, and a binding matches *every* value, so the arm would silently become a catch-all.

A zero-field variant of another package is written the same way, qualified (`case shapes.Point`, or through an import alias) or bare under a dot import.

On a subject whose type is an interface (`any` included) or a type parameter, a bare capitalized zero-field variant of a non-generic sealed type tests for that variant too, exactly as `case Point()` does there: the arm matches only when the value holds a `Shape` that is a `Point` ([Struct Patterns on Interface Values](#struct-patterns-on-interface-values)). A lowercase variant name binds on such a subject. The bare name of any other variant there is rejected with [GALA-E0039](errors/GALA-E0039.md) rather than bound: a field-bearing variant needs its fields (`case Rectangle(_, _)`), and a variant of a generic sealed type (`case None`) needs its type arguments (`case None[int]()`), since the subject does not supply them — or match on a typed subject such as `Option[int]`.

Otherwise the rule is scoped to the type being matched. A bare identifier that does not name a variant of the match subject's type — and, if capitalized, does not name an in-scope value (see [Stable Identifiers](#stable-identifiers-constants-in-patterns)) — is an ordinary binding:

```gala
val n = 42
val d = n match {
    case Rectangle => s"bound $Rectangle"   // OK — `int` has no `Rectangle` variant
}
```

This generates:
- Parent struct `Shape` with all variant fields merged + `_variant` discriminator
- Empty companion structs `Circle{}`, `Rectangle{}`, `Point{}`
- `Apply` methods on each companion for construction
- `Unapply` methods for pattern matching
- `Copy()` and `Equal(other Shape) bool` on `Shape` — the same auto-synthesis as for ordinary structs (see [§4 Automatic Copy and Equal Methods](#automatic-copy-and-equal-methods)). `Equal` first compares the `_variant` tag, then compares only that case's fields via `std.Equal`, so sealed values compare structurally. `Copy(field = ...)` on a `Shape` value sets only a field every case has, since the value may be any case; on a constructor call, such as `Circle(1.0).Copy(Radius = 2.0)`, it sets that case's own fields. To set a field of one case, match the case and build it anew: `case Circle(_) => Circle(2.0)`. Any other field is [GALA-E0092](errors/GALA-E0092.md). `a == b` is `a.Equal(b)` ([Equality](#equality--and-)); it stays Go's `==` when every case holds primitives only, which gives the same answer.

A variant is a constructor and a pattern, not a type. Every value `Circle(...)` builds is a `Shape`, and GALA has no type for a single variant: narrowing to one is what a `match` arm does. Naming a variant where a type is expected — a parameter, result, field, `val`/`var` annotation, type argument (`Array[Some[int]]`, `ArrayOf[Circle](...)`), typed pattern (`case c: Circle`), receiver or alias target — is rejected with [GALA-E0061](errors/GALA-E0061.md). Take the sealed type instead and match on the variant:

```gala
sealed type Shape {
    case Circle(R float64)
    case Square(S float64)
}

// func radius(c Circle) float64 = c.R   // GALA-E0061: Circle is a variant, not a type
func radius(s Shape) Option[float64] = s match {
    case Circle(r) => Some(r)
    case _ => None()
}
```

#### Construction and Pattern Matching

<!-- doc-check: fragment -->
```gala
val c = Circle(3.14)
val r = Rectangle(10.0, 20.0)

// Pattern matching — the idiomatic way to test/branch on a variant
val desc = c match {
    case Circle(radius) => fmt.Sprintf("radius=%.2f", radius)
    case Rectangle(w, h) => fmt.Sprintf("%fx%f", w, h)
    case Point() => "point"
}
```

#### Generic Sealed Types
Sealed types support type parameters:
```gala
sealed type Result[T any] {
    case Ok(Value T)
    case Err(Error error)
}

val success = Ok[int](42)
val failure = Err[int](fmt.Errorf("oops"))
```

When a generic sealed variant takes no fields that mention the parent's
type parameter (e.g. `case None()` of `Option[T]`, or `case NoCmd()` of
`Cmd[T]`), the parameter is pinned by downward inference from the
surrounding context — `val`/`var` annotation, parameter, function
return, or a sibling branch. If no signal is available, the transpiler rejects the
call with [`GALA-E0018`](errors/GALA-E0018.md). The full set of
contexts and the propagation mechanism are described in
[Downward Inference for Generic Sealed-Type Case Constructors](TYPE_INFERENCE.MD#downward-inference-for-generic-sealed-type-case-constructors).

#### Case Field Defaults

A case's fields can declare defaults, written as a function's parameter
defaults are. A constructor call leaves a defaulted field out, by position or
by name, and the default is evaluated at each construction:

```gala
sealed type Shape {
    case Circle(Radius int, Label string = "circle")
    case Square(Side int)
}

func main() {
    Println(Circle(3), Circle(Radius = 4), Circle(5, Label = "big"))
    // Circle(3, circle) Circle(4, circle) Circle(5, big)
}
```

Fields with defaults come after the fields without
([`GALA-E0013`](errors/GALA-E0013.md)), and, like a struct field's, a case
field's default may not read a field of its case
([GALA-E0098](errors/GALA-E0098.md)). A default case's defaults also make
the type's [default value](#default-values): what an uninitialized `var` or an
omitted field holds.

#### Default Case

A sealed type can mark one case `default`. The default case is the type's
**zero value**: what a value holds when nothing constructed it — an
uninitialized `var`, a field a struct literal leaves out, a slot of a fresh
Go slice, a missed Go map lookup.

```gala
sealed type Mode {
    case On(Level int)
    default case Off()
}

struct Cfg(Name string, M Mode)

func main() {
    var m Mode
    val c = Cfg{Name: "a"}   // M left out
    Println(m, c.M)          // Off() Off()
}
```

The default case is also the type's [default value](#default-values), built
with its fields' declared defaults, wherever GALA code needs one and none is
written. `Option`'s default case is `None()`, so an uninitialized `Option` is
`None`.

A sealed type **without** a default case has no default value: GALA code that
would leave a value of it unset is an error
([`GALA-E0075`](errors/GALA-E0075.md)). A Go zero value of one can still come
from Go (a fresh slice slot, decoding); it is none of its cases, and an
exhaustive match without a wildcard panics on it, naming the type, rather than
reading it as one of the cases. A `case _` or binding arm matches it like any
value. Give a type a default case when a value of it may be left unset; leave
it out when every value must be built from a case, as for `Try` and `Either`.

A sealed type marks at most one case `default`, and its default case has no field of the type itself, which a zero value could not hold ([`GALA-E0074`](errors/GALA-E0074.md)).

#### Go Constructors

Go can build a value without calling any GALA code, as a composite literal or a
zero value, and so skip the field defaults GALA applies. An exported sealed
type therefore gets constructors for Go callers, and its doc comment says to
use them:

- `New<T>()` returns the type's [default value](#default-values), when it has a
  default case;
- `New<T><Case>(...)` builds a case: each field without a default is a
  parameter, and each field with one is an option, `With<T><Case><Field>(v)`,
  applied over its default.

For

```gala
package lights

sealed type Light {
    case Off()
    default case On(Power int = 30, Room string = "Living")
}
```

a Go caller writes:

```go
l := lights.NewLight()                                  // On(30, Living)
dim := lights.NewLightOn(lights.WithLightOnPower(5))    // On(5, Living)
off := lights.NewLightOff()
```

A sealed type without a default case gets no `New<T>()`, and its doc comment
lists its case constructors instead. A constructor is not generated under a
name the package's non-test files already declare (in GALA or hand-written
Go), or that two of its types would both generate; a case constructor is skipped when any name it needs (its
options included) is taken.

Each exported case also gets a predicate for Go callers, `Is<Case>()`, true
when the value is that case: `d.IsPercent()`. It is not generated when the
type declares a method of that name or has a field of it. See the
[Go interop guide](GO_INTEROP.MD#sealed-types-have-go-constructors) for the
generated Godoc.

#### Wildcard Catch-All in Sealed Match
When you only care about a subset of variants, use `case _ =>` as a catch-all instead of listing every variant. This is valid for exhaustive matching:

<!-- doc-check: fragment -->
```gala
sealed type Animal {
    case Dog(Name string)
    case Cat(Name string)
    case Bird(Name string)
}

// Only match specific variants, catch rest with wildcard
val msg = animal match {
    case Dog(name) => s"Woof! I'm $name"
    case _ => "I'm not a dog"
}
```

A **guarded** wildcard (`case _ if cond`) is conditional, not a catch-all:
control falls through to later cases when the guard is false. So a guarded
wildcard may precede a real `case _` default without conflicting with it — only
an *unguarded* `case _` counts as the default:

<!-- doc-check: fragment -->
```gala
val label = n match {
    case 0           => "zero"
    case _ if n < 10 => "small"   // conditional — not the default
    case _           => "large"   // the actual default
}
```

#### Match in statement position (side-effect dispatch)
When a `match` is used as a statement — its value is discarded — the arms are
pure side-effect dispatch and need not produce a common type. This lets each
arm call a different function whose result is ignored:

<!-- doc-check: fragment -->
```gala
// value discarded: arms may return different types (string, bool, void)
c match {
    case '"' => { readString() }   // returns string
    case 't' => { readBool() }     // returns bool
    case _   => { skipOther() }    // returns nothing
}
```

When the match's value *is* used (assigned to a `val`, returned, passed as an
argument), all arms must still unify to one type.

Each arm of a statement match is itself a statement. An arm may make a call,
assign or do nothing, but an arm that is — or, in braces, ends in — a plain
value (a literal, name, operator expression or lambda) is rejected as evaluated
but not used, since nothing could read it:

<!-- doc-check: fragment -->
```gala
mode match {
    case Read() => { seen = 1 }      // fine: an assignment
    case Write() => { seen = 2; true } // error: `true` is evaluated but not used
    case _ => Println("other")         // fine: a call
}
```

#### Standard Library Sealed Types
The `std` package defines `Option[T]`, `Either[A, B]`, and `Try[T]` as sealed types. See [Standard Library Types](#9-standard-library-types) for details.

### Default Values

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
implicitly ([`GALA-E0075`](errors/GALA-E0075.md)). A field private to another package's struct is that
package's to set, with a constructor it exports; a construction elsewhere
leaves it at Go's zero value. Only a value Go creates by
itself (a fresh slice slot, a missed map lookup, decoding) holds a Go zero
value no default case built.

## 5. Interfaces

GALA supports interfaces with semantics similar to Go. Interfaces define a set of method signatures that a type must implement to satisfy the interface.

```gala
type Shaper interface {
    Area() float64
}

struct Rect(width float64, height float64)

func (r Rect) Area() float64 = r.width * r.height

func main() {
    val r = Rect(10.0, 5.0)
    val s Shaper = r
    fmt.Println(s.Area())
}
```

Interfaces can also be generic:

```gala
type Container[T any] interface {
    Get() T
}

struct MyInt(v int)
func (m MyInt) Get() int = m.v

func main() {
    val c Container[int] = MyInt(42)
    fmt.Println(c.Get())
}
```

A method spec of an interface cannot declare type parameters of its own, as in `Map[T any](f func(string) T) T`: a Go interface method cannot have them, and a call through an interface is dispatched at run time, so there is no set of instantiations to generate ([GALA-E0086](errors/GALA-E0086.md)). Put the type parameter on the interface, or write the operation as a generic function that takes the interface value.

### Interface Literals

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

- **Every method, by name, once.** Each argument names the method it implements, and the literal gives every method of the interface. A left-out, unknown or positional argument is an error ([`GALA-E0078`](errors/GALA-E0078.md)), and a repeated one is [`GALA-E0136`](errors/GALA-E0136.md).
- **Lambda types come from the method.** A lambda's parameter and result types are the method's, so `(id) => ...` needs no annotation. Any value of the method's function type works too, such as a method value: `UserRepo(Find = mem.Find, Count = () => 0)`.
- **Generic interfaces** take their type arguments as written, `Box[string](Get = () => "s")`, or from the expected type: a declared result type, a typed `val`, or a parameter.
- **A method with a Go result list**, such as `Write(p []byte) (int, error)`, takes a lambda that returns the GALA value of those results, here a `Try[int]`, as a lambda passed to a Go function does.
- **A variadic method's** last parameter reaches the function as a slice.
- **Go interfaces** work the same way: `fmt.Stringer(String = () => "hi")`, `io.Writer(Write = ...)`, `sort.Interface(Len = ..., Less = ..., Swap = ...)`.
- **What a literal cannot implement:** an unexported method of an interface from another package, which only that package can implement; and a Go interface that is generic or has a method using a type GALA cannot spell exactly, such as `context.Context`, whose `Done` returns a receive-only channel.

A literal is an ordinary interface value. Its functions can close over local state, including `var`s, so, like any interface value, it cannot be captured by a `Future` body ([`GALA-E0037`](errors/GALA-E0037.md)). It compares equal only to itself, through any copy of it, and never to another literal, even one with the same functions.

Interface literals are how tests fake dependencies: see the [Dependency Injection guide](DEPENDENCY_INJECTION.MD).

## 6. Control Flow

### If Statement and Expression
GALA supports `if` in two forms: as a **statement** (with blocks) and as an **expression** (without blocks). These two forms have different syntax and cannot be mixed.

#### If Statement (with blocks)
Use blocks `{ ... }` for side effects. The `else` branch is optional. Braces are required.

<!-- doc-check: fragment -->
```gala
if x > 10 {
    fmt.Println("large")
} else {
    fmt.Println("small")
}

// else-if chain
if x > 100 {
    fmt.Println("huge")
} else if x > 10 {
    fmt.Println("large")
} else {
    fmt.Println("small")
}
```

#### If Expression
Use the expression form to produce a value. Parentheses around the condition are required, and both branches must be present. Branches can be either simple expressions or blocks.

<!-- doc-check: fragment -->
```gala
// Simple expressions
val status = if (score > 50) "pass" else "fail"
val abs = if (x >= 0) x else -x

// Block branches — last expression in the block is the result
val url = if (query != "") {
    val encoded = encode(query)
    s"$base?$encoded"
} else {
    base
}

// Mixed: one block, one expression
val label = if (count > 1) {
    val suffix = "s"
    s"$count item$suffix"
} else "1 item"
```

Both forms compile to a Go IIFE (immediately invoked function expression), so they can be used anywhere an expression is expected: `val` initializers, function arguments, return values, etc.

### Match Expression
The `match` expression provides powerful pattern matching, supporting literals, variable bindings, and extractors. GALA follows Scala semantics for pattern matching, where the pattern (or an extractor) is responsible for matching against the object. A default case (`_`) is required unless matching on a sealed type with all variants covered (exhaustive match) or matching on boolean values with both `true` and `false` cases, those of a Go named type over `bool` included, unless it has a method `Equal(T) bool` on the value, by which a literal is compared. Such a type still needs a default inside another pattern (`Some(true)`), and an imported one also as a field of a GALA type, as the result of a GALA function, or under a dot import. A variant is covered only when its cases match every value of its fields: `case Some(0)` covers part of `Some`, a guarded case covers nothing, and `Some(Some(_))` with `Some(None())` covers all of `Some` for an `Option[Option[T]]` ([GALA-E0002](errors/GALA-E0002.md)). A typed sub-pattern of a field's own type covers the field under the same rule as a typed catch-all arm below: when that type is a predeclared type other than `error` or `any`, or a GALA type that is not an interface (`Some(n: int)` covers `Some` for an `Option[int]`). Every other field type does not count: over an interface field or a type parameter a typed pattern does not match nil, so a nil field needs a case of its own, and a pointer, function, slice, map, channel or Go-typed field is not counted either (`Some(d: time.Duration)` needs `case Some(d)` or a default). An unguarded arm that matches every value serves as the default: `case _`, a plain binding (`case n`, or a capitalized name that is neither a value in scope nor a variant or extractor the value is tested for, which binds too), or a tuple pattern of the subject's arity whose every element is a wildcard, a binding, or a nested such tuple (`case (_, _, err)` over a `Tuple3`). So does a typed pattern of the subject's own type when that type is a predeclared type other than `error` or `any`, or a GALA type that is not an interface (`case n: int` over an `int`, `case p: Point` over a `Point`); a Go type is not counted.

Cases are tried in the order they are written, and the first that matches wins. A case written after an unguarded case that matches every value can never run, and is rejected ([GALA-E0141](errors/GALA-E0141.md)). Write the catch-all last. A guarded case (`case n if n > 0`) is not a catch-all, so cases after it stay reachable. The same holds in a partial-function literal `{ case ... }`, where a typed or tuple pattern counts only when the expected function type gives the parameter's type.

<!-- doc-check: fragment -->
```gala
val result = x match {
    case 1 => "one"
    case 2 => "two"
    case n => "Value is " + fmt.Sprintf("%d", n) // Binding: n is bound to x, and matches every value
}

// Boolean exhaustive match — no default case needed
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

**Unused variable rule:** All variables extracted in match patterns must be referenced in the branch body or guard expression. Unused variables cause a compiler error. Use `_` to explicitly discard values you don't need:

<!-- doc-check: fragment -->
```gala
// ERROR: unused variable 'y' in match branch
case Some(y) => "has value"

// OK: use '_' to discard
case Some(_) => "has value"

// OK: variable is used in body
case Some(y) => fmt.Sprintf("got %d", y)

// OK: variable is used in guard
case Some(y) if y > 0 => "positive"
```

#### Stable Identifiers (Constants in Patterns)
As in Scala, a **capitalized** bare identifier in a `case` pattern that names a value in scope is a *stable identifier*: the arm compares the subject with that value as `==` does ([Equality](#equality--and-)) instead of binding a new variable. The value can be:

- a local `val`/`var` or a function parameter,
- a package-level `val`/`var` from any file of the package,
- a name bound by an enclosing `case` arm,
- a `const`/`var` declared in a hand-written `.go` file of the same package. This does not work when the file imports a package with the same name as its own (such as GALA's `fs` importing Go's `io/fs`): the Go declarations of the two cannot be told apart, so the name binds.

```gala
type Environment string

val Development Environment = "development"
val Production Environment = "production"

func describe(env Environment) string = env match {
    case Development => "dev"            // env == Development
    case Production  => "prod"           // env == Production
    case _           => s"other: $env"
}
```

Stable identifiers work anywhere a sub-pattern does: `case Some(Answer)`, `case (Answer, s)`, `case Point(Origin, y)`, and in partial functions. A qualified name such as `case math.MaxInt8` is always compared, never bound. A value with an `Equal` method — a struct, a collection, an `Option` — matches when it is `Equal` to the subject, so `case Home` with `val Home = ListOf("home")` matches any list holding just `"home"`. A value that cannot be compared at all, such as a function, is [GALA-E0084](errors/GALA-E0084.md). A stable-identifier arm is conditional, so the match still needs a `case _` default.

A few edge cases:

- **Variants and extractors come first.** A name that is a zero-field variant of the matched sealed type, or a standalone zero-field extractor (`case None`, `case Debug`, `case endFrame`), matches that variant, whatever the case of its first letter, even if a value has the same name. A variant of some other sealed type is an ordinary binding — unless the subject has a [sealed view](#sealed-views) onto that type, or is an interface or type-parameter value, where a capitalized zero-field variant of a non-generic sealed type matches that variant and any other capitalized variant is an error ([GALA-E0039](errors/GALA-E0039.md)).
- **Lowercase values never compare.** Any other lowercase identifier is a fresh binding, even when an outer value has the same name: it shadows that value and matches everything. To compare against a lowercase value, use a guard (below).
- **A name cannot appear twice in one pattern.** `case (X, X)` and `case (x, x)` are rejected, because a name bound earlier in the same pattern is not a value to compare with. To match equal parts, use `case (a, b) if a == b`.
- **Unknown names bind.** A capitalized identifier that names no value, variant or extractor still binds, as shown in [Basic Sealed Type](#basic-sealed-type).
- **Declarations bind.** Destructuring declarations such as `val (A, b) = pair` are not patterns in this sense: every name in them is a new binding.

```gala
val limit = 10
val n = 12
val r = n match {
    case x if x == limit => "at the limit"
    case x               => s"bound $x"
}
```

#### Alternative Patterns
As in Scala, `p1 | p2 | …` matches when any of its alternatives matches. Alternatives work at the top of a `case` and nested inside an extractor or a tuple, and a sealed match is exhaustive when its alternatives cover every variant:

```gala
package main

sealed type Shape {
    case Circle(Radius int)
    case Rect(Width int, Height int)
    case Empty()
}

func mode(m string) string = m match {
    case "debug" | "development" => "dev"
    case "prod" | "production"   => "prod"
    case _                       => "unknown"
}

func kind(s Shape) string = s match {
    case Circle(_) | Rect(_, _) => "solid"
    case Empty()                => "empty"
}

func size(o Option[int]) string = o match {
    case Some(1 | 2 | 3) => "small"
    case Some(_) | None() => "other"
}

func main() {
    Println(mode("development"), kind(Rect(1, 2)), size(Some(2)))
}
```

The rules:

- **Alternatives bind no names.** `case Some(n) | None()` is rejected ([GALA-E0071](errors/GALA-E0071.md)), because `n` would have no value when `None()` matched. Use `_`, or give each alternative its own case.
- **Parentheses in a pattern only group**: `(p)` matches as `p` does, so `case Some((x))` binds `x` as `case Some(x)` does, and `case (k)` is a default case like `case k`.
- **`|` is always an alternative in a pattern**, also inside parentheses: `case (A | B)` is the same as `case A | B`. To match the bitwise OR of two values, use a guard, `case n if n == (FlagA | FlagB)`, or name the value with a `val` and match the name as a [stable identifier](#stable-identifiers-constants-in-patterns).
- **`|` cannot be mixed with `+`, `-` or `^` in one alternative without parentheses.** They share its precedence, so `case 1 + 1 | 3` is rejected; write `case (1 + 1) | 3`.
- **`|` cannot appear inside a comparison or boolean expression of a pattern** (`case Some(1 | 2 > 1)`), and **`_` cannot be an alternative** (`case Some(1) | _`): write the comparison as a guard, and the catch-all as `case _`.
- **A guard applies to the whole pattern.** In `case 1 | 2 if ok`, the guard is checked whichever alternative matched.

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

A field left out counts as `_` for exhaustiveness, so `Circle(Radius = r)` and `Rect(Height = h)` cover `Shape`. Naming a field that does not exist, matching a field twice, writing a positional sub-pattern after a named one, or naming fields of an extractor with its own `Unapply` or of a sequence is [GALA-E0073](errors/GALA-E0073.md). A pattern on a struct from another package can read only its exported fields ([GALA-E0154](errors/GALA-E0154.md)); a sealed case may bind any of its fields.

#### Type-Based Pattern Matching
GALA supports matching based on the type of an object. This is useful when working with `any` or interface types.

<!-- doc-check: fragment -->
```gala
val res = x match {
    case s: string => "Found string: " + s
    case i: int    => "Found int: " + fmt.Sprintf("%d", i)
    case _         => "Unknown type"
}
```

A match on a value of a type parameter or an interface type whose arms are type patterns without a guard, `_` arms and bindings is one Go type switch: the value is boxed once, and that box is not a heap allocation, so a generic `func hash[T any](v T)` that dispatches on `case i: int` hashes an `int` without allocating. An arm of an interface type (`case h: Hashable`) still boxes the value it binds. The arms still match in order, and a value held in an `Immutable`, or the error of a recovered panic, is matched by what it holds, as with any type pattern.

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

A sealed variant or an extractor works the same way: the arm first checks that the value holds the type its `Unapply` takes. A zero-field variant of a non-generic sealed type needs no parentheses here either — `case Square` is `case Square()`, at the top level, nested (`case Wrap(Square)`) or with a guard:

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

The bare form stops there. `case Circle` without its fields is [GALA-E0039](errors/GALA-E0039.md), as on a `Shape` subject — write `case Circle(_)`. So is `case None`, or any variant of a generic sealed type: an interface value can only be checked for one instantiation, so write it, `case None[int]()` or `case Some[int](n)`, match on a typed subject such as `Option[int]`, or use a lowercase name to bind the value.

#### Generic Type Pattern Matching
GALA supports matching against generic types. This is particularly useful for generic containers like `Option[T]`, `Either[A, B]`, or custom generic structs.

```gala
type Wrap[T any] struct { Value T }

val w any = Wrap[int](Value = 42)
val res = w match {
    case i: Wrap[int]    => s"Wrapped int ${i.Value}"
    case s: Wrap[string] => s"Wrapped string ${s.Value}"
    case _               => "Other"
}
```

Typed patterns can also be nested within other patterns:

```gala
val opt = Some(42)
opt match {
    case Some(i: int) => fmt.Println("Integer:", i)
    case Some(s: string) => fmt.Println("String:", s)
    case _ => fmt.Println("Other")
}
```

#### Wildcard Type Patterns
GALA supports using the underscore `_` as a type in typed patterns. This matches any type and is equivalent to matching against `any`.

<!-- doc-check: fragment -->
```gala
val res = x match {
    case v: _ => "Matched any type: " + fmt.Sprintf("%T", v)
    case _    => "unknown"
}
```

#### Generic Wildcard Type Patterns
GALA supports wildcard matching for generic types using `Name[_]`. It matches any instantiation of a generic struct, at the top level of a `match` and nested anywhere a pattern can sit: in an extractor such as `Failure(...)` or `Some(...)`, a tuple element, a struct field or a sequence element.

```gala
type Wrap[T any] struct { Value T }
func (w Wrap[T]) GetValue() any = w.Value

val w = Wrap[int](Value = 42)
val res = w match {
    case w1: Wrap[_] => "Wrapped value: " + fmt.Sprintf("%v", w1.GetValue())
    case _           => "Other"
}
```

The binding has the type of the value being matched. When that type is an instantiation (a `Wrap[int]`, or the element of an `Option[Wrap[int]]`), the binding's fields can be read. When it is an interface such as `error`, call the interface's methods on it:

```gala
struct Tagged[T any](Tag T)
func (e Tagged[T]) Error() string = s"tag ${e.Tag}"

val msg = Failure[int](Tagged(Tag = "x")) match {
    case Failure(e: Tagged[_]) => s"tagged: ${e.Error()}"   // e is an error
    case _                     => "other"
}
```

On a value typed `any`, or of a type parameter, `Name[_]` of a generic struct or sealed type matches every instantiation too, and the binding keeps that type: the instantiation's type arguments are not known there, so reading a field of `Name` through it, or calling one of its methods that the subject's type does not have (a type parameter's constraint may provide one), is [GALA-E0147](errors/GALA-E0147.md). Write the type arguments (`case t: Tuple[int, string]`) to read its members. Any other generic type there (an interface, an opaque type, an alias of another generic type, a Go type) is asserted as `Name[any]`, which matches only a `Name[any]`.

#### Extractors and `Unapply`
GALA follows Scala semantics for extractors. When a struct or object is used as a pattern, its `Unapply` method is called with the matched object as an argument.

Every GALA struct automatically generates an `Unapply` method, provided all its fields are public (starting with an uppercase letter). This allows for positional property extraction.

```gala
struct Person(Name string, Age int)

val p = Person("Alice", 30)
val msg = p match {
    case Person(name, 30) => name + " is 30"
    case Person(_, age)   => "Someone else is " + fmt.Sprintf("%d", age)
    case _                => "Unknown"
}
```

##### Defining Custom Extractors

Custom extractors must implement an `Unapply` method with one of the following signatures:

**1. Option-returning extractors** (for extracting values):
```gala
// Non-generic extractor with concrete parameter type
type Even struct {}
func (e Even) Unapply(i int) Option[int] = if (i % 2 == 0) Some(i) else None[int]()

// Generic extractor with parameterized type
struct Wrap[T any](Value T)
type Wrapper[T any] struct {}
func (w Wrapper[T]) Unapply(o Wrap[T]) Option[T] = Some[T](o.Value)
```

**2. Boolean-returning extractors** (for guard patterns):
```gala
type Positive struct {}
func (p Positive) Unapply(i int) bool = i > 0
```

**Important:** The parameter and return types must be concrete or properly parameterized. The following is **NOT allowed**:

<!-- doc-check: fragment -->
```gala
// INVALID - will cause a compile error
func (e MyExtractor) Unapply(v any) any  // Unapply(any) any is not supported
```

##### Generic Extractors

For extractors that work with generic container types, define a generic extractor that mirrors the container's type parameters:

<!-- doc-check: fragment -->
```gala
// Extractor for Wrap[T] containers
type Wrapper[T any] struct {}
func (w Wrapper[T]) Apply(v T) Wrap[T] = Wrap[T](Value = v)
func (w Wrapper[T]) Unapply(o Wrap[T]) Option[T] = Some[T](o.Value)

val w = Wrapper(100)  // Creates Wrap[int]
val res = w match {
    case Wrapper(i: int) => fmt.Sprintf("Extracted: %d", i)
    case _ => "Other"
}
```

The transpiler infers the type parameter `T` from the matched type, so `Wrapper` in the pattern becomes `Wrapper[int]`.

**Pointer types** are also supported for extractor type inference:

<!-- doc-check: fragment -->
```gala
// Extractor for pointer to generic container
type Unwrap[T any] struct {}
func (u Unwrap[T]) Unapply(w *Container[T]) Option[T] = Some[T](w.value)

val c = &Container[int](value = 42)
val res = c match {
    case Unwrap(v) => v  // T inferred as int from *Container[int]
    case _ => 0
}
```

**Explicit type parameters** can also be provided when needed:

<!-- doc-check: fragment -->
```gala
val res = c match {
    case Unwrap[int](v) => v  // Explicit type parameter
    case _ => 0
}
```

##### Using Extractors

Extractors can be nested: `case Some(Even(n)) => ...`. You can use the underscore `_` to skip variable bindings in any extractor: `case Some(_) => "Got something"`.

##### Mixing guard and Option extractors in one match

Boolean-returning and `Option`-returning extractors can appear side-by-side in the same `match` expression. The transpiler dispatches on the `Unapply` method's return type: `bool` becomes an `if`-style guard with no binding, `Option[T]` unwraps the inner value via `IsDefined` + `Get` and exposes it to the case body. This lets a single match express "shape" checks (guards) and "shape-plus-destructure" checks (extractors) without having to choose one style upfront.

```gala
type IsZero struct {}
func (_ IsZero) Unapply(n int) bool = n == 0

type NonZero struct {}
func (_ NonZero) Unapply(n int) Option[int] =
    if (n == 0) None[int]() else Some(n)

func classify(n int) string = n match {
    case IsZero()              => "zero"                // bool-return guard
    case NonZero(v) if v < 0   => s"negative($v)"       // Option-return extractor + guard
    case NonZero(v)            => s"positive($v)"       // Option-return extractor
    case _                     => "impossible"
}
```

See `examples/mixed_guard_extractor.gala` for a runnable version.

##### Sealed-Variant Pattern Arity

Each variant pattern must bind the exact number of fields the variant
declares — use `_` for fields you don't care about. See
[docs/errors/GALA-E0004.md](errors/GALA-E0004.md).

#### Sealed Views

A type that is not itself sealed can still be matched with a sealed type's
variants. Give it a method `MatchView() S`, where `S` is a sealed type, and a
`match` whose cases name `S`'s variants reads the subject through `MatchView()`:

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

The match is a match over `S`: binding types, guards, nested patterns,
alternatives and exhaustiveness ([GALA-E0002](errors/GALA-E0002.md)) are
exactly those of matching an `S` value, and a bare zero-field variant such as
`case None` is the variant, not a binding. The subject of the match is
evaluated and viewed once. `MatchView` is an ordinary method call: a small
one, like the one above, is inlined by Go and allocates nothing. Keep it cheap
and free of side effects, since a [sub-pattern](#sub-pattern-views) calls it
each time a case tests that position.

The rules:

- **Recognized by shape.** Any type with a `MatchView()` method taking no
  arguments and no type parameters, whose result is a sealed type, has a view:
  `Option`, `Either`, `Try` or a sealed type of your own. A generic type works
  too (`func (f Found[T]) MatchView() Option[T]`), and so does a pointer
  receiver.
- **Only when a case names a variant of the view.** A match whose cases name
  none — `case MaybeInt(r)`, `case _` — is an ordinary match over the subject's
  own type. When the subject's type is sealed itself, its own variants win.
- **Every case applies to the view.** Once a match reads the view, a case that
  only applies to the subject — its own extractor, a literal, a typed pattern
  of another type — or a binding of the whole subject (`case other =>`, which
  would bind the view) is [GALA-E0079](errors/GALA-E0079.md). Use `_` for the
  rest; a subject held in a variable is still in scope by that name. A stable
  identifier holding a value of the view type (`case Zero =>` with
  `val Zero = Some(0)`) compares with the view.
- **Partial functions too.** `{ case Some(n) => n }` over a `MaybeInt` reads
  the view of its argument the same way.

##### Sub-pattern views

A field of an extractor or an element of a tuple pattern is not the subject of
the match, so it is not switched to its view as a whole. Each sub-pattern
decides for itself: one that names a variant of its value's view tests that
value's `MatchView()` — `case Some(Some(n))` over an `Option[MaybeInt]`, or
`case (Some(a), None)` over two `MaybeInt`s — and every alternative of it is
a variant of the view, `_` or a stable identifier. Any other sub-pattern in the
same position, in the same case or another one, matches the value itself:
`case (Some(a), b)` binds `b` as a `MaybeInt`. Exhaustiveness counts the
view's variants for a position where the sub-patterns read the view. A position
that also holds a pattern of the value's own type (`Some(MaybeInt(r))`, or an
own variant of a sealed type with a view) is counted by the value's own
constructors instead, and the view patterns there cover none of them.

The method is named `MatchView`, not `View`, so it does not collide with the
`View()` methods that UI components commonly declare.

#### Pattern Matching Filters (Guards)
Similar to Scala, GALA supports additional `if` conditions in pattern match clauses, often referred to as guards. These filters allow you to apply additional constraints to the extracted variables. A guard is a `bool`; one of another type is [GALA-E0089](errors/GALA-E0089.md).

<!-- doc-check: fragment -->
```gala
val res = x match {
    case i: int if i > 100 => "Large integer"
    case i: int if i > 0   => "Positive integer"
    case Person(name, age) if age < 18 => s"$name is a minor"
    case _ => "Other"
}
```

#### Sequence Pattern Matching
GALA supports Scala-like sequence pattern matching for collections that implement the `Seq` interface (such as `Array` and `List` from `collection_immutable`). This allows extracting elements from sequences with rest patterns.

##### Basic Sequence Patterns
Use the `...` suffix to match zero or more remaining elements:

```gala
import . "martianoff/gala/collection_immutable"

val arr = ArrayOf(1, 2, 3, 4, 5)

// Extract first two elements, ignore rest
val res1 = arr match {
    case Array(first, second, _...) => fmt.Sprintf("First: %d, Second: %d", first, second)
    case _ => "Not enough elements"
}

// Extract head and capture tail
val res2 = arr match {
    case Array(head, tail...) => fmt.Sprintf("Head: %d, Tail size: %d", head, tail.Size())
    case _ => "Empty"
}
```

##### Rest Pattern Variants
- `_...` - Match and discard remaining elements (wildcard rest)
- `name...` - Match and capture remaining elements as a sequence
- No rest - Match exactly that many elements: `Array(x, y)` matches a two-element array only, and `List()` the empty list

```gala
val list = ListOf("a", "b", "c", "d")

// Capture the rest as a variable
val res = list match {
    case List(first, second, rest...) => fmt.Sprintf("First: %s, Second: %s, Rest size: %d", first, second, rest.Size())
    case _ => "Not enough elements"
}

// Check minimum length without capturing
val hasThree = list match {
    case List(_, _, _, _...) => "Has at least 3 elements"
    case _ => "Less than 3 elements"
}
```

##### How It Works
Sequence patterns work with any type implementing the `Seq[T]` interface:

```gala
type Seq[T any] interface {
    Size() int
    Get(index int) T
    SeqDrop(n int) any
}
```

The pattern generates a size check before extracting elements, ensuring safe access: `Size() == N` for a pattern of `N` elements and no rest, `Size() >= N` for one with a rest. The rest pattern (`...`) captures remaining elements using `SeqDrop(N)`.

### `bind` / `also` — Monadic Binding

Inside a block whose result type is a bindable monad `M` (any type with a `FlatMap`
method — `Try`, `Option`, `Either`, `Future`, `Validated`, or your own), `bind name = expr`
unwraps `M[A]` and binds the success value as an **immutable `val`** that stays in scope
for the rest of the block. The first failure short-circuits the whole block. This flattens
the nested `FlatMap` "pyramid" — every intermediate value is in scope, even one reused
several steps later (the "graph" shape a linear pipe cannot express):

<!-- doc-check: fragment -->
```gala
func processOrder(id int) Try[Receipt] {
    bind o = fetchOrder(id)
    bind valid = validateOrder(o)
    bind payment = chargePayment(valid)
    Success(Receipt(o.Id, payment))   // `o` still in scope; trailing value is the result
}
```

`bind` lowers to `FlatMap`; the block is an ordinary expression of type `M[R]` (not a
`?`-style non-local return). The trailing expression must be `M[R]` — write the
constructor (`Success`/`Some`/`Right`/`Valid`); it infers its type argument from the block.

A Go call that returns `(T, error)` is already a `Try[T]` (see [Go functions that return
several results](#go-functions-that-return-several-results)), so it can be bound directly
inside a `Try` block: `bind n = strconv.Atoi(text)`.

`also name = expr` marks an **independent** clause. A leading `bind` plus one or more
`also` form a product group. The behavior is per type: for `Future` the group runs
**concurrently**, for `Validated` it **accumulates all errors**, and for the fail-fast
`std` monads (`Try`/`Option`/`Either`) it falls back to the sequential `FlatMap` chain.
`also` clauses may not reference each other — use `bind` when a later step needs an
earlier value.

<!-- doc-check: fragment -->
```gala
// Validated: report ALL invalid fields at once, not just the first
func makePerson(name string, email string, age int) Validated[string, Person] {
    bind n = vName(name)
    also e = vEmail(email)
    also a = vAge(age)
    Valid[string, Person](Person(n, e, a))
}
```

See [`bind` / `also` notation](BIND_NOTATION.MD) for the full spec, the `Zip{N}` rule, and
how to make your own monad bindable.

### For Statement
GALA supports Go-style for loops with the following variants:

#### Full For Loop
The classic C-style for loop with init, condition, and post statements:

```gala
for i := 0; i < 10; i++ {
    fmt.Println(i)
}
```

Variables declared with `:=` in the init statement are **mutable**, allowing them to be modified by the post statement (`i++` or `i--`).

#### Condition-Only Loop
A while-style loop that runs as long as the condition is true:

```gala
var count = 0
for count < 5 {
    fmt.Println(count)
    count++
}
```

#### Infinite Loop
An infinite loop that runs until explicitly broken:

<!-- doc-check: fragment -->
```gala
for {
    // Process forever or break when done
    if shouldStop() {
        break
    }
}
```

#### Range Loop
Iterate over slices, arrays, or maps:

```gala
val items = SliceOf(1, 2, 3)
for i, v := range items {
    fmt.Printf("index %d: %d\n", i, v)
}
```

`range` takes what Go ranges over: a Go slice, array, map, string, integer, channel or function. A GALA collection is a struct, so `range` over an `Array`, `List` or `HashMap` is [GALA-E0133](errors/GALA-E0133.md); call its `ForEach`, `ZipWithIndex()` or `FoldLeft` instead.

#### Break and Continue
GALA supports `break` and `continue` statements inside for loops, with the same semantics as Go.

- `break` exits the innermost enclosing loop immediately
- `continue` skips the rest of the current iteration and advances to the next

```gala
// Break: exit loop early
for i := 0; i < 10; i++ {
    if i >= 3 {
        break
    }
    fmt.Println(i) // Prints 0, 1, 2
}

// Continue: skip even numbers
for i := 0; i < 6; i++ {
    if i % 2 == 0 {
        continue
    }
    fmt.Println(i) // Prints 1, 3, 5
}
```

`break` and `continue` also work in an arm of a `match` used as a statement
inside the loop — the arm leaves or advances the enclosing loop, exactly as an
`if` would:

```gala
for i := 0; i < 6; i++ {
    i match {
        case 1 => continue      // skips the rest of this iteration
        case 4 => { break }     // leaves the loop
        case _ => fmt.Println(i)
    }
}
// Prints 0, 2, 3
```

A `return` in such an arm, `case 1 => return x` or `case 1 => { return x }`,
likewise returns from the enclosing function.

So do `break`, `continue` and `return` in an arm of a `match`, or a branch of
an if-expression, that a local `val` or `var` is initialized with — one name,
or a tuple destructuring `val (a, b) = ...` — or a variable is assigned
(`val x = i match { case 2 => break ... }`): the other arms give `x` its value.

They must reach a loop written around them in the same function. Each of these
is an error, [GALA-E0059](errors/GALA-E0059.md):

- outside any `for` loop;
- inside a lambda, even one written in a loop — a lambda is a separate function;
- inside an arm of a `match`, or a branch of an if-expression, whose value is
  used otherwise (`Println(i match { case 2 => break ... })`) — such a
  construct has to produce a value on every path. A `return` there is
  [GALA-E0069](errors/GALA-E0069.md);
- used as a value itself (`val x = break`).

#### Increment and Decrement Operators
GALA supports `++` and `--` operators for incrementing and decrementing mutable variables:

```gala
var x = 0
x++  // x is now 1
x--  // x is now 0

// Commonly used in for loops
for i := 0; i < 10; i++ {
    // ...
}
```

**Note:** The `++` and `--` operators can only be used on **mutable** variables (declared with `var` or `:=` in for loop init).

#### Unary Operators
GALA supports unary prefix operators:

```gala
val x = 10
val negated = -x        // -10
val negLit = -42         // negative literal
val negFloat = -3.14     // negative float
val notTrue = !true      // false

func negate(x int) int = -x
fmt.Println(negate(-5))  // 5
```

Supported unary operators: `+`, `-`, `!`, `^`, `*` (dereference), `&` (address-of), `<-` (channel receive).

## 7. Functional Features

### Lambda Expressions
Lambdas use the `=>` syntax. Parameter types can be omitted when inferrable from context (e.g., as arguments to typed methods, or to a val, var or parameter of function type). The parameter list is always parenthesized, including for a single parameter — a bare `x => e` is [GALA-E0042](errors/GALA-E0042.md). A lambda is the only function value: Go's function literal, `func(x int) int { ... }`, is [GALA-E0117](errors/GALA-E0117.md), and is written `(x int) int => { ... }`. An assignment or an increment is a statement, so it needs a block body: `(x) => { total += x }`, not `(x) => total += x` ([GALA-E0155](errors/GALA-E0155.md)).

```gala
// Explicit parameter types
val f = (x int) => x * x
val g = (a int, b int) => {
    val sum = a + b
    return sum * sum
}

// Inferred parameter types (when passed to typed methods)
val opt = Some(42)
val doubled = opt.Map((x) => x * 2)             // x inferred as int
val filtered = opt.Filter((x) => x > 10)        // x inferred as int

// Inferred from a val of function type
val apply = (h func(string) string) => h("x")
val shouted = apply((s) => s + "!")             // s inferred as string

// Void closures (no return value)
opt.ForEach((x) => {
    fmt.Println(x)
})
```

A lambda parameter is immutable unless it is declared `var`, the same rule as
for a function parameter (see [Parameters](#parameters)): reassigning it is
`cannot assign to immutable variable x`, and `&x` is
[GALA-E0076](errors/GALA-E0076.md).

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

For single-expression lambdas, you can omit the parameter list entirely and
use `_` as a placeholder for each argument. The transpiler rewrites the
expression into a lambda whose parameter count equals the number of `_`
tokens, left-to-right:

<!-- doc-check: fragment -->
```gala
val nums = ArrayOf[int](1, 2, 3, 4, 5)

// Single placeholder — one parameter.
val doubled = nums.Map(_ * 2)              // ≡ (x) => x * 2
val evens   = nums.Filter(_ % 2 == 0)      // ≡ (x) => x % 2 == 0
val names   = people.Map(_.Name)           // ≡ (p) => p.Name

// Multiple placeholders — positional, each becomes a separate parameter.
val sum     = nums.FoldLeft(0, _ + _)      // ≡ (a, b) => a + b
val product = nums.FoldLeft(1, _ * _)      // ≡ (a, b) => a * b

// Parenthesized subexpressions are fine.
val plus1Doubled = nums.Map((_ + 1) * 2)   // ≡ (x) => (x + 1) * 2
```

The expression may be, or hold, an `if` expression, a `match` or a block: the
whole argument is the lambda's body, under the same rules.

<!-- doc-check: fragment -->
```gala
val labels = people.Map(if (_.Age > 17) "adult" else "minor")
                                           // ≡ (p) => if (p.Age > 17) "adult" else "minor"
val words  = nums.Map(_ match {            // ≡ (x) => x match { ... }
    case 1 => "one"
    case _ => "other"                      // a pattern: the wildcard, not a placeholder
})
val bumped = nums.Map(if (limit > 2) {    // ≡ (x) => if (limit > 2) { val d = x * 10 ... } else 0
    val d = _ * 10
    d + 1
} else 0)
val score  = nums.FoldLeft(0, _ + (if (_ % 2 == 0) 10 else 1))
                                           // ≡ (a, b) => a + (if (b % 2 == 0) 10 else 1)
```

Which `_` the lambda takes:

- A `_` in a `case` clause — its pattern, guard or body — is not a
  placeholder: in a pattern it is the wildcard.
- A `_` inside a nested lambda belongs to that lambda, never to the outer
  placeholder lambda.
- A `_` in the argument of a nested call is that call's own placeholder when
  the call's slot takes a function (`nums.Map(_ * 2)` inside the expression),
  and the outer lambda's otherwise: `nums.Map(if (isBig(_)) 1 else 0)` is
  `(x) => if (isBig(x)) 1 else 0`.
- An argument that is `_` or a member of it (`_.f`, `_.Inc()`) filling a
  generic call's function-typed parameter is that call's own placeholder
  when the outer lambda's `_` could not make it the function: nothing
  outside binds `_`, or the outer `_` makes it a value that is no function.
  `applyC(lift(_.Inc()), c)` is `applyC(lift((x) => x.Inc()), c)`, while
  `pickOp(lift(_.f), op)` for a function field `f` is
  `pickOp((o) => lift(o.f), op)`.

The rewrite is gated on the argument's expected type being a function type
— GALA only rewrites when it can see that a lambda is wanted at the call
site. Outside that context, `_` retains its existing meanings: the wildcard
pattern in `match`, the unused-binding marker in `val (a, _) = tuple`, and
the "any" type when written in a type position.

Parameter types are inferred from the expected function type (e.g. `Map`
on an `Array[int]` gives `_` type `int`). Placeholder lambdas may not
escape an argument position: you cannot assign `_ * 2` to a val, return it
from a function, or use it as a standalone expression.

A placeholder lambda around a string does not take a `_` inside the string.
Inside the `${...}` of an `s"..."` or `f"..."` string, a `_` may be read only
as a placeholder of a lambda written inside that `${...}`; reading a `_` that
no lambda inside the `${...}` takes is an error
([GALA-E0137](errors/GALA-E0137.md)). Anywhere, reading a `_` that a parameter
or typed pattern binds is an error too ([GALA-E0139](errors/GALA-E0139.md)):
such a `_` names no value. Bind a name instead and read the name:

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
GALA supports Scala-style partial function syntax where `{ case pattern => result }` creates a function that returns `Option[T]`. This enables concise pattern matching that automatically wraps results in `Some` and returns `None` for unmatched cases.

```gala
// Basic partial function with literal patterns
val pf = { case 1 => "one" case 2 => "two" }

val r1 = pf(1)  // Some("one")
val r2 = pf(5)  // None[string]
```

#### Syntax
A partial function literal is a block that starts with `case` clauses:

<!-- doc-check: fragment -->
```gala
{ case pattern1 => result1 case pattern2 => result2 }
```

The resulting function has type `func(T) Option[U]` where:
- `T` is inferred from the patterns or calling context
- `U` is the type of the result expressions

#### Return Type Behavior
- Matched cases automatically wrap results in `Some(result)`
- Unmatched cases return `None[U]()`

```gala
val describeNumber = { case 1 => "one" case 2 => "two" }

// Equivalent to:
val describeNumber = (x any) => x match {
    case 1 => Some("one")
    case 2 => Some("two")
    case _ => None[string]()
}
```

#### Use Cases
Partial functions are especially useful with collection operations that expect optional results:

```gala
// Filter and transform in one operation
val numbers = ArrayOf(1, 2, 3, 4, 5)
val evenDoubled = numbers.Collect({ case n if n % 2 == 0 => n * 2 })
// Result: [4, 8]
```

**Tip**: `Collect` is preferred over chaining `.Filter(p).Map(f)` as it combines both operations in a single pass.

#### Extractors in Partial Functions
When using extractors like `Some(n)`, the parameter type needs to be inferrable from context:

```gala
// Type inferred from collection element type
val options = ArrayOf(Some(1), None[int](), Some(2))
val values = options.Collect({ case Some(n) => n * 2 })
// Result: [2, 4]
```

## 8. Generics

GALA supports generics using square brackets `[]`.

```gala
func identity[T any](x T) T = x

type Box[T any] struct {
    Value T
}
```

Type arguments are usually left to inference. A call that writes only its
leading type arguments binds those as written and infers the rest from the
arguments — for a generic function, a generic struct constructor (positional or
named) and a companion `Apply` alike. A generic struct construction takes the
type parameters its arguments leave undetermined from its expected type — the
result type it is returned as, an annotated `val`, a parameter, a field — when
that names the same struct, directly or through an alias. Any type parameter
still undetermined is an error naming it.

```gala
struct Pair[A any, B any](First A, Second B)
struct Tag[T any](Name string)

val p = Pair[int64](1, "one")   // Pair[int64, string]

func label() Tag[int] = Tag("x")   // Tag[int]: no field names T
```

An explicit type argument may be a function type, as any other type. A function
type is no value, so anywhere else in an expression it is an error:

```gala
import "martianoff/gala/collection_mutable"

val thunks = collection_mutable.EmptyArray[func() int]()
```

### Type-parameter constraints

Every type parameter has a constraint, written after its name. The constraint
is a type: `any`, `comparable`, an interface, or a generic interface with type
arguments. The type arguments may name parameters of the same list, so a
parameter can be constrained by an interface of itself (an F-bounded
constraint):

```gala
type Seq[T any, C any] interface {
    Rest() C
    Keep(p func(T) bool) C
}

func dropFirstKeep[T any, C Seq[T, C]](xs C, p func(T) bool) C = xs.Rest().Keep(p)

func evens[C Seq[int, C]](xs C) C = xs.Rest().Keep((x) => x % 2 == 0)
```

A value of a type parameter has the methods of its constraint, with the
constraint's type arguments in place: in `dropFirstKeep`, `xs.Rest()` is a `C`,
so the calls chain and the caller gets its own type back. A type that
implements `Seq[int, Nums]` with `Nums` itself can be passed:

```gala
type Seq[T any, C any] interface {
    Rest() C
    Keep(p func(T) bool) C
}

func dropFirstKeep[T any, C Seq[T, C]](xs C, p func(T) bool) C = xs.Rest().Keep(p)

struct Nums(xs Array[int])

func (s Nums) Rest() Nums = Nums(s.xs.Tail())
func (s Nums) Keep(p func(int) bool) Nums = Nums(s.xs.Filter(p))

val kept = dropFirstKeep(Nums(ArrayOf(1, 2, 3)), (x) => x > 1)   // a Nums
```

`any` and `comparable` give a value no methods. Calling a method on a value of
a parameter constrained by them is an error (GALA-E0044); constrain the
parameter by an interface that declares the method instead. On a parameter
constrained by `comparable`, `==` compares as described in
[Equality: `==` and `!=`](#equality--and-).

A type argument must implement its constraint, instantiated with the call's
type arguments; one that does not is GALA-E0100. The constraint is emitted to
Go as written.

## 9. Standard Library Types

GALA provides several built-in types in the `std` package for common patterns.

### Option Monad
`Option[T]` is a sealed type for handling optional values safely.

```gala
// Defined as a sealed type in std:
//   sealed type Option[T any] {
//       case Some(Value T)
//       case None()
//   }

val x = Some(10)
val y = None[int]()

// Pattern matching (exhaustive - no case _ needed)
val msg = x match {
    case Some(v) => s"Got: $v"
    case None()  => "Empty"
}

// Monadic operations
val result = x.Map((i) => i * 2)

// Safe value extraction
val value = x.GetOrElse(0)
val alternative = x.OrElse(Some(99))

// Predicates over the value: None never satisfies Exists and always ForAll
val big = x.Exists((i) => i > 5)        // true
val allBig = y.ForAll((i) => i > 5)     // true

// Side-effect methods (return original value for chaining)
x.OnSome((v) => { Println(s"Found: $v") })
 .OnNone(() => { Println("Not found") })
 .Map((i) => i * 2)
```

#### Key Methods
| Method | Description |
|--------|-------------|
| `IsDefined()` / `IsEmpty()` | Check the state |
| `Get()` | Get value or panic |
| `GetOrElse(default)` | Get value or return default |
| `OrElse(alternative)` | Return this if Some, otherwise alternative |
| `OnSome(f)` | Execute side-effect if Some, return original Option |
| `OnNone(f)` | Execute side-effect if None, return original Option |
| `ForEach(f)` | Apply procedure if nonempty |
| `Map[U](f)` | Transform value if Some |
| `FlatMap[U](f)` | Chain operations returning Option |
| `Filter(predicate)` | Keep Some if predicate holds |
| `Exists(predicate)` | True if Some and the predicate holds for its value (None: false) |
| `ForAll(predicate)` | True if None, or the predicate holds for the value (None: true) |

### Tuple
`Tuple[A, B]` represents a pair of values. GALA supports concise parenthesis syntax for tuples (up to Tuple10).

```gala
// Concise syntax (preferred)
val t = (1, "hello")
val triple = (1, "hello", true)

// Verbose syntax (when needed)
val t2 = Tuple[int, string](V1 = 1, V2 = "hello")

// Pattern matching works with both
val msg = t match {
    case (a, b) => s"Got $a and $b"
}

// Tuple destructuring in val declarations
val (a, b) = t         // a = 1, b = "hello"
val (x, y, z) = triple // x = 1, y = "hello", z = true

// `var` destructures the same way, into mutable variables
var (lo, hi) = (3, 9)
lo = lo * 2            // lo = 6
hi += 1                // hi = 10

// Accessing fields directly
val first = t.V1   // 1
val second = t.V2  // "hello"
```

A destructuring declaration takes each name's type from the tuple, so it has exactly one
initializer and no type annotation: `var (a, b)` with no `= tuple`, or
`val (a, b) Tuple[int, int] = t`, is rejected with [GALA-E0056](errors/GALA-E0056.md).

#### Multiple Return Values

A GALA expression is one value, so use **Tuple types** to return multiple values from a function, and **tuple destructuring** at the call site. (Calling a *Go* function that returns several results is covered in [Go functions that return several results](#go-functions-that-return-several-results); a function that *Go* calls with several results, such as an `io.Writer`'s `Write`, declares them as in [Returning several results to Go](#returning-several-results-to-go).)

```gala
// Return two values using Tuple[A, B]
func swap(a int, b int) Tuple[int, int] = (b, a)

// Return three values using Tuple3[A, B, C]
func divmod(a int, b int) Tuple3[int, int, string] {
    if (b == 0) {
        return (0, 0, "division by zero")
    }
    return (a / b, a % b, "ok")
}

// Destructure at call site (note parentheses around variable names)
val (x, y) = swap(3, 7)            // x = 7, y = 3
val (q, r, status) = divmod(17, 5) // q = 3, r = 2, status = "ok"

// Or use pattern matching
val result = divmod(10, 3) match {
    case (q, r, "ok") => s"$q remainder $r"
    case (_, _, err)   => s"Error: $err"
}
```

**Tuple type reference:**
| Arity | Type | Construction |
|-------|------|-------------|
| 2 | `Tuple[A, B]` | `(a, b)` |
| 3 | `Tuple3[A, B, C]` | `(a, b, c)` |
| 4 | `Tuple4[A, B, C, D]` | `(a, b, c, d)` |
| 5+ | `Tuple5[...]` ... `Tuple10[...]` | `(a, b, c, d, e, ...)` |

#### Go functions that return several results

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
[GALA-E0049](errors/GALA-E0049.md), which names the call and the ways to the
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

#### Returning several results to Go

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

##### Keeping a value returned with an error: `ResultsOf`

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
[GALA-E0134](errors/GALA-E0134.md). A lambda passed where Go expects a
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
(`sync.OnceValues(() => (0, nil))` is [GALA-E0067](errors/GALA-E0067.md)):
give that result a typed value in some other branch or `return`.

A value of a function type is passed as it is, a named one
(`type Getter func() (int, error)`) or `nil` included.

A call of the function itself is its `Try`, as any call of it is: in a body
that gives the Tuple, write a recursive call `ResultsOf(down(k - 1))`. E0134
checks the type of each value; a constructor takes its type arguments from
the result it fills, so `Success(s)` giving Go `(int, error)` is a `Try[int]`
and Go reports its argument. An `(A, B)` result list without an `error` is
checked the same way against its Tuple.

See [Either](#either) for typed error handling, and [Try](#try-monad) for exception-safe error handling.

### Either
`Either[A, B]` is a sealed type representing a value that can be one of two types. It is often used for error handling where `Left` is the error and `Right` is the success value.

```gala
// Defined as a sealed type in std:
//   sealed type Either[A any, B any] {
//       case Left(LeftValue A)
//       case Right(RightValue B)
//   }

val e = Right[int, string]("success")
val msg = e match {
    case Left(code) => s"Error code: $code"
    case Right(s)   => "Result: " + s
}

// Monadic operations are biased towards Right
val length = e.Map((s) => s.Size())

// FlatMap chains computations that return Either
val result = Right[string, int](5).FlatMap((x) => Right[string, int](x + 100))

// Chaining Map and FlatMap
val chained = Right[string, int](3).Map((x) => x * 10).FlatMap((x) => Right[string, int](x + 1))

// Side-effect methods (return original value for chaining)
val logged = Right[string, int](42)
    .OnRight((v) => { Println(s"Success: $v") })
    .OnLeft((e) => { Println(s"Error: $e") })
    .Map((x) => x * 2)
```

### Validated

`Validated[E, A]` is a sealed type for **error-accumulating** validation. Unlike
`Either`/`Try`, which fail fast on the first error, `Validated` collects every error so a
form or config can report all of its problems at once. It lives in the `validation`
package (`import . "martianoff/gala/validation"`), kept separate from `Either`'s
fail-fast semantics.

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/validation"

// Defined as a sealed type in the validation package:
sealed type Validated[E any, A any] {
    case Valid(Value A)
    case Invalid(Errors Array[E])
}

func vName(s string) Validated[string, string] =
    if (s != "") Valid[string, string](s)
    else InvalidOf[string, string]("name required")   // InvalidOf wraps one error

val ok = vName("Ada")
Println(s"valid? ${ok.IsValid()}")                    // true

val bad = vName("")
Println(s"errors: ${bad.GetErrors().Size()}")         // 1
```

Accumulation happens through `Validated`'s `Zip{N}`, which is exactly what the `also`
notation uses: a `bind` + `also` group over `Validated` reports **all** invalid clauses at
once rather than stopping at the first. See [`bind` / `also` notation](BIND_NOTATION.MD)
and the [Monadic Binding](#bind--also--monadic-binding) subsection.

### Try Monad
`Try[T]` is a sealed type representing a computation that may either succeed with a value of type T or fail with an error. It provides a functional approach to error handling, similar to Scala's Try monad.

<!-- doc-check: fragment -->
```gala
// Defined as a sealed type in std:
sealed type Try[T any] {
    case Success(Value T)
    case Failure(Err error)
}

// Create Try values
val success = Success(42)
val failure = Failure[int](NoSuchElementError(Message = "not found"))

// Try: safely execute code that may panic. Try's parameter is a `func() T`
// thunk, so by the by-name sugar (see §3, By-Name Arguments) a bare expression
// is lifted into `() => expr` and run lazily inside Try — no explicit lambda:
val result = Try(riskyDivide(10, 0))  // same as Try(() => riskyDivide(10, 0)) — Failure (catches panic)
val safe = Try(riskyDivide(10, 2))    // Success(5)
val parsed = Try(strconv.Atoi("42"))  // Success(42) — the same Try[int] as strconv.Atoi("42") itself

// Function reference sugar: when the body is exactly a zero-arg call, pass the
// function itself for the most concise form.
val dir = Try(os.TempDir)               // same as Try(() => os.TempDir())
val answer = Try(getAnswer)             // works with GALA functions too

// Pattern matching (exhaustive - no case _ needed)
val msg = success match {
    case Success(n) => s"Got: $n"
    case Failure(e) => s"Error: ${e.Error()}"
}

// Monadic operations
val doubled = success.Map((n) => n * 2)
val result = success.FlatMap((n) => divide(n, 2))

// Recovery
val recovered = failure.Recover((e) => 0)
val recoveredWith = failure.RecoverWith((e) => Success(0))

// Side-effect methods (return original value for chaining)
val logged = success
    .OnSuccess((n) => { Println(s"Got: $n") })
    .OnFailure((e) => { Println(s"Error: ${e.Error()}") })
    .Map((x) => x * 2)

// Safe value extraction
val value = failure.GetOrElse(0)
val alternative = failure.OrElse(Success(100))

// Conversion
val opt = success.ToOption()      // Option[int]
val either = success.ToEither()   // Either[error, int]
```

#### Railway-Oriented Programming
Try enables elegant error handling pipelines where errors short-circuit the chain:

<!-- doc-check: fragment -->
```gala
func processOrder(id int) Try[Receipt] =
    fetchOrder(id)
        .FlatMap(validateOrder)
        .FlatMap(chargePayment)
        .FlatMap(createReceipt)
        .RecoverWith((e) => {
            logError(e)
            Failure(e)
        })
```

#### Key Methods
| Method | Description |
|--------|-------------|
| `Try[T](f)` | Execute f, catch panics as Failure |
| `Try(funcRef)` | Pass a zero-arg function reference directly (sugar) |
| `IsSuccess()` / `IsFailure()` | Check the state |
| `Get()` | Get value or panic |
| `GetOrElse(default)` | Get value or return default |
| `OrElse(alternative)` | Return this if Success, otherwise alternative |
| `OnSuccess(f)` | Execute side-effect if Success, return original Try |
| `OnFailure(f)` | Execute side-effect if Failure, return original Try |
| `Map[U](f)` | Transform value if Success |
| `FlatMap[U](f)` | Chain operations returning Try |
| `Filter(predicate)` | Keep Success if predicate holds |
| `Recover(f)` | Recover from Failure with a value |
| `RecoverWith(f)` | Recover from Failure with a new Try |
| `Transform[U](onSuccess, onFailure)` | Handle both cases |
| `Fold[U](onFailure, onSuccess)` | Reduce to a single value |
| `ToOption()` | Convert to Option |
| `ToEither()` | Convert to Either[error, T] |

#### Panic Stack Traces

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

#### Try with Go Functions

A Go function that returns `(T, error)` already gives a `Try[T]` when its call
is used as a value (see [Go functions that return several
results](#go-functions-that-return-several-results)): a non-nil error is the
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

`Future[T]` represents an asynchronous computation that will eventually produce a value of type T or fail with an error. It provides a functional approach to concurrent programming, similar to Scala's Future monad.

**Compile-time data-race safety.** A `Future` body is a `Sendable[func() T]` *concurrency boundary*: the transpiler statically checks that the async closure only captures immutable, shareable values. Capturing a reassignable `var` or a `val` of a non-immutable type (e.g. a `collection_mutable` value, or a struct with a `var` field) is rejected with [GALA-E0037](errors/GALA-E0037.md). Snapshot such data into an immutable `val`, or use `collection_immutable`. `Sendable[F]` is a transparent, general marker — it is exactly `F` at runtime, and any library can annotate its own boundary parameters with it. The functions passed to a `Future`'s methods (`Map`, `FlatMap`, `OnComplete`, …) run on another goroutine too. They are the weaker boundary `AsyncCallback[F]`: capturing a reassignable `var` is GALA-E0037 there as well, but a captured `val` of any type is allowed, so **a mutable object held in a `val` is not checked in these callbacks**, unlike in the `Future(...)` body. `go_interop.Spawn` is the low-level, *unchecked* escape hatch. See [CONCURRENCY_SAFETY.MD](CONCURRENCY_SAFETY.MD).

**Value type (handle pattern):** `Future[T]` is a value type — pass it by value, never as `*Future[T]`. Although a Future holds mutable shared state (mutex, signal, completion flag), that state lives behind a pointer wrapped inside the Future, so copying a Future copies the handle and preserves its identity and synchronization. Use `Future[T]` in explicit type annotations (function signatures, struct fields):

<!-- doc-check: fragment -->
```gala
// Function returning a Future — use Future[T]
func fetchUser(id int) Future[User] = Future[User](loadFromDB(id))

// Struct with a Future field — use Future[T]
type AsyncResult struct {
    future Future[string]
}
```

The async constructor is the type name itself: `Future[T](body)` runs body
asynchronously on `GlobalEC()`. Its parameter is a `func() T` thunk, so by the
by-name sugar (see §3, By-Name Arguments) a bare expression is lifted into
`() => expr` — `Future(loadFromDB(id))` means `Future(() => loadFromDB(id))` and
defers the work onto the execution context rather than running it eagerly at the
call site. With `val` and type inference, the type parameter is inferred from the
body automatically (`Future(expr)` needs no explicit `[T]`):

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/concurrent"

// Create Futures — type is inferred as Future[T]
val immediate = FutureOf[int](42)                    // Already completed with value
val async = Future[int](expensiveComputation())  // Runs asynchronously

// Blocking operations
val result = async.Await()           // Returns Try[int]
val value = async.GetOrElse(0)       // Returns int, default on failure

// Monadic operations
val doubled = async.Map((v) => v * 2)
val chained = async.FlatMap((v) => fetchName(v))

// Pattern matching
val msg = async match {
    case Succeeded(v) => s"Got: $v"
    case Failed(e) => s"Error: ${e.Error()}"
    case _ => "Unknown"
}
```

For comprehensive documentation including Promise, ExecutionContext, sequence operations, and all methods, see [Concurrent](CONCURRENT.MD).

### Json

The `json` package provides zero-reflection, compile-time JSON serialization with builder pattern configuration. Located in the `json` package.

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/json"
```

#### Codec — Builder Pattern API

```gala
struct Person(FirstName string, LastName string, Age int)

// Create codec with naming strategy
val codec = Codec[Person](SnakeCase())

// Builder methods for field configuration
val codec = Codec[Person](SnakeCase())
    .Omit("Password")
    .Rename("Email", "email_address")
    .OmitEmpty("Bio")
```

`.OmitEmpty(field)` leaves the field out of the encoded output whenever its value is empty: `""` for a string kind, `0` for a numeric kind (`rune` included, and a float `-0.0`, which decodes back as `0`), `false` for `bool`, `None` for an `Option`, and no elements for an `Array`, `List` or `HashMap`. A nested struct is never empty: as in Go's `encoding/json`, an all-zero struct is still written. The test runs per value at encode time, so the elements of a root array each keep or drop the field on their own. `Omit` wins over `OmitEmpty`. Decoding a document without the field gives the field that empty value, so an omitted field round-trips. Like `Omit` and `Rename`, `OmitEmpty` names a field of `T` itself; the fields of a nested struct are always written.

Every field that is not omitted needs a key of its own. Two fields with the same key would be written twice, and decoding would give both values to one field. So `Codec(...)` and each builder step panic when they leave two fields with the same key, and the message names both fields and the key: with `struct Ids(UserID int, UserId int)`, `Codec[Ids](SnakeCase())` panics with `json: fields UserID and UserId both map to the key "user_id"; Rename or Omit one of them first`. A `Rename` takes precedence over the naming strategy, so to keep such a struct, rename or omit one field before choosing the naming that makes the keys clash:

<!-- doc-check: fragment -->
```gala
val codec = Codec[Ids](AsIs())
    .Rename("UserId", "user_id_2")
    .Naming(SnakeCase())   // user_id, user_id_2
```

Each step is checked on its own, so the order of renames matters too: under `SnakeCase()`, swapping the keys of `A` and `B` clashes at whichever `Rename` comes first. Do the renames under `AsIs()`, where the keys are the field names, and set the naming last: `Codec[Two](AsIs()).Rename("A", "b").Rename("B", "a").Naming(SnakeCase())`.

The fields of a nested struct, and of every struct inside a `Value[T]()`, take their keys from the naming alone, as `Rename` and `Omit` reach only the fields of `T` itself. So the codec is checked for those too: with `struct Outer(Inner Ids)`, `Codec[Outer](SnakeCase())` panics with `json: fields UserID and UserId of the struct Ids both map to the key "user_id"; its fields take their keys from the naming alone, so choose a naming that keeps them apart`, and so does `.Naming(SnakeCase())` on a codec or on a `Value[Ids]()`. A struct is checked wherever it is nested: in a field, an `Option`, an `Array`, a `List` or a `HashMap` value, at any depth. A field the codec omits is never written, so the structs only it holds are not checked: `Codec[Account](AsIs()).Omit("Inner").Naming(SnakeCase())` builds, as the naming comes after the `Omit`.

#### Encode and Decode

All operations return `Try[T]` for safe error handling:

<!-- doc-check: fragment -->
```gala
val person = Person("Alice", "Smith", 30)

// Encode to JSON string
val jsonStr = codec.Encode(person).Get()
// => {"first_name":"Alice","last_name":"Smith","age":30}

// Pretty-printed JSON
val pretty = codec.EncodePretty(person).Get()

// Decode from JSON — returns Try[Person], fully typed
val decoded = codec.Decode(jsonStr)
decoded.ForEach((p) => Println(s"Name: ${p.FirstName}"))
```

A JSON document is exactly one value: content after it, such as `{"age":1} x`, makes `Decode` a `Failure`.

#### Pattern Matching

Codec instances work as pattern matching extractors via `Unapply`:

<!-- doc-check: fragment -->
```gala
val result = jsonStr match {
    case codec(p) => s"Found: ${p.FirstName}, age ${p.Age}"
    case _ => "invalid JSON"
}
```

#### Naming Strategies

| Strategy | Example | Result |
|----------|---------|--------|
| `AsIs()` | `FirstName` | `FirstName` |
| `CamelCase()` | `FirstName` | `firstName` |
| `SnakeCase()` | `FirstName` | `first_name` |
| `KebabCase()` | `FirstName` | `first-name` |

#### Qualified Import

<!-- doc-check: fragment -->
```gala
import "martianoff/gala/json"

val codec = json.Codec[Person](json.SnakeCase())
```

#### API Reference

| Method | Signature | Description |
|--------|-----------|-------------|
| `Codec[T](naming)` | `Naming → JsonEncoder[T]` | Create codec (StructMeta auto-injected) |
| `.Naming(n)` | `Naming → JsonEncoder[T]` | Set naming strategy |
| `.Omit(field)` | `string → JsonEncoder[T]` | Exclude field |
| `.Rename(field, key)` | `string, string → JsonEncoder[T]` | Custom key |
| `.OmitEmpty(field)` | `string → JsonEncoder[T]` | Skip field when its value is empty (`""`, `0`, `false`, `None`, no elements) |
| `.Encode(v)` | `T → Try[string]` | Serialize to JSON |
| `.EncodePretty(v)` | `T → Try[string]` | Pretty-printed JSON |
| `.Decode(s)` | `string → Try[T]` | Deserialize from JSON |
| `.Unapply(s)` | `string → Option[T]` | Pattern matching extractor |
| `.Array()` | `→ JsonArrayEncoder[T]` | Codec for a root array of `T` (`Encode(Array[T])`, `Decode → Try[Array[T]]`) |
| `.List()` | `→ JsonListEncoder[T]` | Codec for a root array of `T` as a `List[T]` |
| `Value[T]()` | `→ JsonValueEncoder[T]` | Codec for a root value of any codec shape (ValueMeta auto-injected) |

#### Root Arrays and Other Root Values

`Codec[T]` reads and writes a document whose root is a `T` object. Two entry points cover the other root shapes a REST or interop payload takes:

- `.Array()` / `.List()` on a configured codec give a codec for a root **array of structs** — `[{"id":1},{"id":2}]`, as returned by a typical `GET /users`. The element codec's `Naming`, `Rename` and `Omit` apply to every element.
- `Value[T]()` gives a codec for a root of **any shape a codec field can have**: a scalar (`42`, `"abc"`, `true`, `1.5`), an alias or Go named type over one, an `Option` (`None` is `null`), an `Array` or `List` (`[1,2,3]`), a `HashMap[string, _]`, a struct, nested to any depth. `.Naming(n)` sets the key naming for structs inside the value; it has no `Rename` / `Omit` — configure a struct element with `Codec[T](naming).Array()` instead.

```gala
import (
    . "martianoff/gala/collection_immutable"
    . "martianoff/gala/json"
)

struct User(UserId int, FullName string, Password string)

func main() {
    val users = Codec[User](SnakeCase()).Omit("Password").Rename("UserId", "id").Array()
    val body = users.Encode(ArrayOf(User(1, "Ann", "x"), User(2, "Bo", "y"))).Get()
    // => [{"id":1,"full_name":"Ann"},{"id":2,"full_name":"Bo"}]
    Println(users.Decode(body))                             // Success(Array(...)): Try[Array[User]]

    Println(Value[Array[int]]().Encode(ArrayOf(1, 2, 3)))   // Success([1,2,3])
    Println(Value[int8]().Decode("42"))                     // Success(42)
    Println(Value[int8]().Decode("300"))                    // Failure: out of range for int8
    Println(Value[Option[string]]().Decode("null"))         // Success(None())
}
```

Decoding checks the root shape: an object where an array is expected, an array where a number is expected, or anything after the document (`[1]]`, `1 2`) is a `Failure`. Sized integers and `float32` are range-checked exactly as struct fields are.

#### Nested Structures and Unknown Fields

`Codec[T]` handles nested struct fields including `Array[Struct]`, `List[Struct]`, `HashMap[string, Struct]`, and combinations such as `Array[Array[Struct]]`. The transpiler discovers reachable structs transitively (including across packages), and the naming strategy propagates into nested fields automatically.

```gala
struct Tag(Key string, Color string)
struct User(Name string, Tags Array[Tag])

val codec = Codec[User](SnakeCase())
val tags = EmptyArray[Tag]().Append(Tag("urgent", "red"))
val user = User("alice", tags)
codec.Encode(user).Get()
// => {"name":"alice","tags":[{"key":"urgent","color":"red"}]}
```

The decoder silently drops fields that are not declared on the target struct — there is no strict mode. See the website [Json docs](https://martianov.dev/docs/json/) for the long-form treatment.

#### Field Types

A codec field can be any scalar kind — `string`, `bool`, `rune`, `int`, `int8`…`int64`, `uint`, `uint8`…`uint64`, `uintptr`, `byte`, `float32`, `float64` — an alias, opaque type or Go named type over one (`type Millis int64`, `opaque type UserID int64`, `time.Duration`), a struct, an alias of any of these, or an `Option`, `Array`, `List` or `HashMap[K, V]` of any of these (with `K` a string, or an alias or opaque type over `string`), nested to any depth. Anything else — a function, a pointer, a Go slice or map, a sealed type, a generic struct, a struct with no fields, `Option[Option[T]]` — is rejected where the codec is requested with [GALA-E0050](errors/GALA-E0050.md); a field is never silently encoded as `null`. A struct with an unexported field is decodable only through its `Validate() Try[T]` method — see [Structs With Private Fields](#structs-with-private-fields).

An alias field and an [opaque type](#opaque-types) field are written as their
underlying value; a single-field struct is a nested
object — see [Alias or single-field struct](#alias-or-single-field-struct).

Decoding is range-checked: `300` into an `int8`, `-1` into a `uint` and a float that overflows `float32` make `Decode` return a `Failure`. JSON has no spelling for NaN or ±Infinity, so `Encode` of one returns a `Failure`; YAML writes them as `.nan`, `.inf` and `-.inf` and reads them back. YAML writes an empty `Array`, `List`, `HashMap` or struct in flow style (`[]`, `{}`), so it reads back as empty rather than as `null`.

### Yaml

The `yaml` package mirrors `json` exactly: same builder API, same auto-injected `StructMeta[T]`, same `Encode` / `Decode` / `Unapply` surface. The only difference is the emitted format — block-style YAML instead of JSON. Located in the `yaml` package.

```gala
import . "martianoff/gala/yaml"

struct Person(FirstName string, LastName string, Age int)

val codec = Codec[Person](SnakeCase())

val yamlStr = codec.Encode(Person("Alice", "Smith", 30)).Get()
// =>
// first_name: Alice
// last_name: Smith
// age: 30

val decoded = codec.Decode(yamlStr)  // Try[Person]

// Pattern matching extractor
val msg = yamlStr match {
    case codec(p) => s"Hello ${p.FirstName}"
    case _ => "invalid"
}
```

Builder methods (`Naming`, `Omit`, `Rename`), naming strategies (`AsIs`, `CamelCase`, `SnakeCase`, `KebabCase`), nested struct collections, root arrays (`.Array()` / `.List()` → `YamlArrayEncoder[T]` / `YamlListEncoder[T]`), root values of any shape (`Value[T]()` → `YamlValueEncoder[T]`), and the silent-drop behaviour for unknown fields all match the JSON codec — see the [Json](#json) section for details. There is no `EncodePretty` for YAML; block-style output is already readable.

```gala
import (
    . "martianoff/gala/collection_immutable"
    . "martianoff/gala/yaml"
)

struct Tag(Key string, TagColor string)

func main() {
    val tags = Codec[Tag](SnakeCase()).Array()
    Println(tags.Encode(ArrayOf(Tag("a", "red"), Tag("b", "blue"))).Get())
    // - key: a
    //   tag_color: red
    // - key: b
    //   tag_color: blue
    Println(Value[Array[int]]().Decode("- 1\n- 2"))   // Success(Array(1, 2))
    Println(Value[int]().Encode(42))                  // Success(42)
}
```

A root scalar is written on its own line (`42`, `abc`, a quoted `"true"` for a string that would otherwise read as a bool), and an empty root array as `[]`.

Field types follow the JSON [Field Types](#field-types) rules, so an alias or
opaque type field is written as its underlying value and a single-field struct as a nested mapping.

#### Supported YAML Subset

The codec covers a focused subset: block-style mappings, block-style sequences, scalars (`string`, `int`, `float`, `bool`, `null`), literal (`|`) and folded (`>`) block scalars (read only: the encoder writes a multi-line string double-quoted; a folded block joins its lines with spaces as YAML 1.2 folds them; an indentation indicator such as `|2` sets the body's indentation; the header may stand on the line below its key or dash; chomped as YAML 1.2 says: with no chomping indicator one final line break is kept (none for a block with no text), with `-` none, and with `+` every line break after the text, trailing blank lines included; a block that ends the document without a line break gains none there, and blank lines before the text are kept, and without an indentation indicator may not be indented further than it), comments, nested structures, flow sequences and mappings on one line (`[a, b]`, `{a: 1}`; read only, and the encoder writes only the empty `[]` and `{}`, for an empty collection or struct), and a document that is a single scalar or a flow collection. Indentation is spaces only: a tab in a line's indentation is an error. A mapping that repeats a key decodes with the last value winning, for a struct field and a `HashMap` entry alike: it replaces the earlier value whole, and keys are compared as text. Out of scope: YAML anchors and aliases (`&a`, `*a`), flow collections that span lines or use a collection as a key, custom tags, plain and quoted scalars that span lines, document markers (`---`, `...`). A document marker is an error, and so is a value that starts with `|` or `>` but is no header the codec can read: a plain value cannot start with either, so quote it (`version: ">=1.0"`).

See the website [Yaml docs](https://martianov.dev/docs/yaml/) for the long-form treatment.

### StructMeta — Compile-Time Struct Introspection

`StructMeta[T]` is a compiler intrinsic that provides zero-reflection, type-safe access to struct fields. It is the foundation for building codecs and any code that needs to inspect struct layout at compile time.

```gala
struct Person(FirstName string, LastName string, Age int)

val meta = StructMeta[Person]()
meta.NumFields()     // 3
meta.FieldName(0)    // "FirstName"
```

The transpiler generates a specialised struct (`_StructMeta_Person`) that satisfies the generic `StructMeta[Person]` interface from `std/meta.gala`. Every dispatch method is typed end to end — no `any`, no reflection, no runtime type assertions on user data.

#### Structs From Other Packages

A struct declared in a library package (any package but `main`) gets its metadata from that package: the transpiler emits an exported `StructMeta_X` next to every struct `X` the codec can describe, and every other file and package that encodes `X` — directly, as a field, or inside an `Option`, `Array`, `List` or `HashMap` — references it. Only the declaring package can read and construct unexported fields, so this is what lets a struct like `billing.Secret` below round-trip from another package:

```gala
// package billing
struct Email(V string)
struct Secret(token string, uses int)

func (s Secret) Validate() Try[Secret] = Success(s)
```

<!-- doc-check: fragment -->
```gala
// package main
struct User(Mail billing.Email, Key billing.Secret)

val codec = Codec[User](SnakeCase())   // also Codec[billing.Secret](SnakeCase())
```

A field may be typed by an alias the struct's package declares (`type Millis int64`); the importer sees through it as the declaring package does. A struct whose fields have no encoding gets no `StructMeta_X`, and neither does a struct of a Go package; asking for its codec from any package fails with [GALA-E0050](errors/GALA-E0050.md), naming the field. Structs of the `main` package, which cannot be imported, keep the on-demand `_StructMeta_X` form.

The generated `StructMeta_X`, `_StructMeta_X` and `_ValueMeta_X` types are not part of GALA's surface: naming one in GALA code, qualified or not, is [GALA-E0058](errors/GALA-E0058.md). Reach the metadata through `Codec[T]` or `StructMeta[T]()`, which check the rule below.

#### Structs With Private Fields

A struct with an unexported field is usually an encapsulated value: its package hands out instances only through a constructor that checks them. A codec builds a struct from whatever the input holds, so a struct with **any** unexported field is decodable only when it declares a `Validate` method with exactly this signature — a value receiver, no parameters, a `Try` of the struct itself:

```gala
package billing

import (
    "errors"
    "strings"
)

struct Email(address string)

func ParseEmail(s string) Option[Email] = When(strings.Contains(s, "@"), Email(s))

func (e Email) Validate() Try[Email] =
    if (strings.Contains(e.address, "@")) Success(e) else Failure(errors.New(s"not an email address: ${e.address}"))
```

Decoding builds the raw value and returns what `Validate` returns, so a `Failure` is the `Decode` call's `Failure` and carries the author's error unchanged: `Codec[billing.Email](AsIs()).Decode("{\"address\":\"junk\"}")` is `Failure(not an email address: junk)`. The check runs wherever the struct sits — the root, a nested field, inside an `Option`, `Array`, `List` or `HashMap`, under `.Array()` / `.List()` or `Value[T]()` — and also for a field absent from the input, whose empty value goes through `Validate` like any other. A struct whose fields are all exported decodes as before.

Without a `Validate` method, any codec that reaches such a struct is [GALA-E0050](errors/GALA-E0050.md) at the `Codec[T]` / `StructMeta[T]()` / `Value[T]()` call; a `Validate` with another signature (a pointer receiver, a parameter, a `bool` or `error` result) is [GALA-E0057](errors/GALA-E0057.md). The rule applies to structs of every package, `main` included. A codec value both encodes and decodes, so the check is made where the codec is built, and an encode-only use needs `Validate` too. Encoding never needs a check — every existing value is valid — so a struct whose every value is acceptable declares `func (s Secret) Validate() Try[Secret] = Success(s)`; otherwise encode a struct of exported fields built from it.

#### Auto-Injection

When a generic type's `Apply` method declares its first parameter as `StructMeta[T]` (the typed interface in `std/meta.gala`), the transpiler auto-generates and injects the appropriate `_StructMeta_T{}` value. This is how `Codec[Person](SnakeCase())` works — the user never needs to write `StructMeta[Person]()` explicitly. `Codec[T]` itself is implemented as a pure GALA library (`json/json.gala`, with the `yaml` package as its YAML twin) built on top of the neutral `FieldEncoder` / `FieldDecoder` interfaces from `std/meta.gala`; the transpiler carries no format-specific knowledge.

#### Building Custom Codecs

`StructMeta` is format-agnostic. To support a new format (YAML, TOML, etc.), implement the `FieldEncoder` / `FieldDecoder` interfaces from `std/meta.gala`:

```gala
type FieldEncoder interface {
    WriteKey(name string)
    WriteString(v string)
    WriteInt(v int)
    WriteInt64(v int64)
    WriteUint64(v uint64)
    WriteFloat64(v float64)
    WriteFloat32(v float32)
    WriteBool(v bool)
    WriteRune(v rune)
    WriteNull()
    WriteStartObject()
    WriteEndObject()
    WriteStartArray()
    WriteEndArray()
}
```

The decoder side mirrors it (`ReadString`, `ReadInt`, `ReadInt64`, `ReadFloat64`, …). The sized kinds are range-checked by the decoder: `ReadIntN(bitSize)` and `ReadUintN(bitSize)` must reject a value that does not fit `bitSize` bits (`0` is the platform `uint` size), and `ReadFloat32` one that overflows `float32` — generated code converts their result to the field's kind, so a decoder that wraps instead would corrupt data. The encoder writes int8…int32 through `WriteInt64` and every unsigned kind through `WriteUint64`.

Then create a codec type with an `Apply(meta StructMeta[T], ...)` method — the transpiler will auto-inject StructMeta for your format too.

#### StructMeta API

| Method | Signature | Description |
|--------|-----------|-------------|
| `NumFields` | `() int` | Number of fields in the struct |
| `FieldName` | `(i int) string` | Name of field at index i |
| `EncodeFields` | `(w FieldEncoder, t T, nameFn func(int) string, omitFn func(int) bool, naming func(string) string)` | Typed serialise of a T via the writer interface; `naming` propagates into nested struct dispatch |
| `DecodeFields` | `(r FieldDecoder, lookup func(string) int, naming func(string) string) T` | Typed construct of a T via the reader interface; `naming` propagates into nested struct dispatch. A field absent from the input gets its empty value (`None` for an `Option`, an empty `List`, ...). A struct with private fields is returned through its `Validate` method, whose `Failure` panics with the author's error — the codec's `Try` turns it back into a `Failure` |
| `FieldIsEmpty` | `(t T, i int) bool` | Whether field i of t holds its empty value — the test behind `OmitEmpty`. A nested struct is never empty |
| `KeyClash` | `(naming func(string) string, omitFn func(int) bool) string` | `""` when every struct nested in T has distinct keys under `naming`, otherwise a description of the first clash. T's own fields are left to the codec, which can `Rename` or `Omit` them, and the structs held only by fields `omitFn` omits are skipped |

#### ValueMeta — Values of Any Codec Shape

`StructMeta[T]` describes the fields of a struct. `ValueMeta[T]` (also in `std/meta.gala`) describes a whole value of any shape a codec field can have — a scalar kind, an alias or Go named type over one, a struct, or an `Option`, `Array`, `List` or `HashMap[string, _]` of those, nested to any depth. It is what lets a codec handle a document whose root is not a struct:

```gala
type ValueMeta[T any] interface {
    EncodeValue(w FieldEncoder, v T, naming func(string) string)
    DecodeValue(r FieldDecoder, naming func(string) string) T
    KeyClash(naming func(string) string) string
}
```

It is auto-injected the same way: a generic type whose `Apply` declares `ValueMeta[T]` as its first parameter receives a generated `_ValueMeta_X{}` value, so `Value[Array[int]]()` becomes `Value[Array[int]]{}.Apply(_ValueMeta_Array_int{})`. When the meta is `Apply`'s only parameter, the call takes no arguments. The generated methods hold the same typed dispatch a field of type `T` gets, so a root value and a field never encode differently, and a `T` with no encoding is [GALA-E0050](errors/GALA-E0050.md) at the call site.

A parameter is injected because of its type's shape, not its name: an interface whose methods are exactly those of `StructMeta[T]` or `ValueMeta[T]`, with or without `KeyClash`. A type of your own that happens to be called `ValueMeta` is an ordinary parameter. The metadata describes the receiver's type argument that the parameter names, so `Apply(meta ValueMeta[V])` on `Pair[K, V]` describes `V`. Metadata generated on demand — every `_ValueMeta_X`, and a `main` package `_StructMeta_X` — is declared by each file that uses it, under a file-specific name (the name above plus a suffix), so two files of one package can use the same codec. A library struct's `StructMeta_X` is declared once, by the file that declares the struct.

### Regex

`Regex` provides regular expression support with pattern matching extractors. Located in the `regex` package.

<!-- doc-check: fragment -->
```gala
import "martianoff/gala/regex"
import . "martianoff/gala/collection_immutable"
```

#### Compilation

```gala
// Safe compilation (returns Try[Regex])
val r = regex.Compile("\\d+")

// Panicking compilation (for known-good patterns)
val digits = regex.MustCompile("\\d+")
```

#### Matching and Searching

<!-- doc-check: fragment -->
```gala
digits.Matches("abc123")          // true
digits.FindFirst("abc 123 def")   // Some("123"); Some("") for an empty leftmost match, None for no match
digits.FindAll("a1 b2 c3")       // Array("1", "2", "3")
digits.ReplaceAll("a1b2", "X")   // "aXbX"
digits.Split("a1b2c3")           // Array("a", "b", "c")
```

#### Regex Pattern Matching with Array Destructuring

The `Unapply` method enables regex extractors in `match` expressions. It searches the string, like `FindFirst`, and gives the capture groups; a pattern without groups gives an empty `Array`, so `case digits(_) =>` tests for a match. Combined with `Array` sequence patterns, capture groups destructure into individual variables:

```gala
val dateRegex = regex.MustCompile("(\\d{4})-(\\d{2})-(\\d{2})")

val result = "2024-01-15" match {
    case dateRegex(Array(year, month, day)) => s"$year-$month-$day"
    case _ => "not a date"
}

val emailRegex = regex.MustCompile("([\\w.]+)@([\\w.]+)")
val parts = "user@example.com" match {
    case emailRegex(Array(user, domain)) => s"User: $user, Domain: $domain"
    case _ => "not an email"
}
```

### IO Effect

`IO[T]` is a lazy, composable effect type for separating pure and impure code. Located in the `io` package. Unlike `Lazy[T]` (which caches results), `IO[T]` re-executes on every `.Run()`.

<!-- doc-check: fragment -->
```gala
import "martianoff/gala/io"
```

#### Creating IO Values

<!-- doc-check: fragment -->
```gala
// Pure value (no side effects)
val pure = io.Of(42)

// Lazy thunk (panics caught as Failure)
val suspended = io.Suspend(expensiveComputation())

// Failing IO
val failing = io.Fail[int](errors.New("boom"))

// Side-effecting void operation
val logging = io.Effect(() => { Println("log message") })

// From existing Try
val fromTry = io.FromTry(Success(42))
```

#### Running IO

<!-- doc-check: fragment -->
```gala
val result = pure.Run()        // Try[int] — Success(42)
val value = pure.UnsafeRun()   // int — 42 (panics on failure)
```

#### Composing IO

<!-- doc-check: fragment -->
```gala
// Map: transform success value
val doubled = io.Map(io.Of(21), (x) => x * 2)

// FlatMap: chain dependent computations
val chained = io.FlatMap(io.Of(10), (x) => io.Of(x + 32))

// AndThen: sequence, discard first result
val program = io.AndThen(
    io.Effect(() => { Println("setup") }),
    io.Of("done"),
)

// Recover: handle errors
val safe = io.Recover(failing, (err) => -1)

// ForEach: side effect on success
io.ForEach(io.Of(42), (v) => { Println(v) }).Run()
```

#### IO vs Lazy

| | `Lazy[T]` | `IO[T]` |
|---|---|---|
| Re-execution | Cached — `.Get()` returns same result | Fresh — every `.Run()` re-executes |
| Thread safety | Yes (via `sync.Once`) | No memoization |
| Use case | Expensive pure computations | Side effects (HTTP, file I/O, logging) |

### Path

The `path` package wraps Go's `path/filepath` in a string-in / string-out
surface so consumers can reach for `path.Join(...)`, `path.Dir(...)`, etc.
without dropping back to the Go stdlib. Names mirror `filepath` so
migration is mechanical.

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/path"
```

#### Surface

| Function | Signature | Notes |
|----------|-----------|-------|
| `Join` | `(parts ...string) string` | Variadic; joins with the OS separator. |
| `Dir` | `(p string) string` | Drops the last element. |
| `Base` | `(p string) string` | Returns the last element. |
| `Ext` | `(p string) string` | Returns the suffix at the final dot. |
| `IsAbs` | `(p string) bool` | Platform-aware absolute check. |
| `Abs` | `(p string) Try[string]` | Resolves against cwd; `Failure` if cwd is unreadable. |
| `ToSlash` | `(p string) string` | Replaces OS separators with `/`. Useful for printing. |
| `FromSlash` | `(p string) string` | Reverse of `ToSlash`. |
| `Clean` | `(p string) string` | Lexical normalisation (collapses `..`, `.`, repeated separators). |

```gala
val full = Join("workspace", "src", "main.go")
Println(ToSlash(Dir(full)))   // workspace/src
Println(Base(full))           // main.go
Println(Ext(full))            // .go
Println(IsAbs("relative"))    // false
val abs = Abs(".").GetOrElse("")
```

There is no `Path` type and no string wrapper — `path` operates on plain
strings so every call site is a one-line replacement for raw `filepath`.

### Filesystem

The `fs` package is the GALA wrapper around the parts of Go's `os` that
consumers reach for to read, write, and stat regular files. Every
fallible operation returns `Try[T]`; non-fallible convenience checks
return `bool`. Bytes flow through `Array[byte]` (immutable) at the
language boundary, with `ToGoSlice` / `ArrayFromSlice` round trips
internally at the Go-interop seam.

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/fs"
```

#### Surface

| Function | Signature |
|----------|-----------|
| `ReadFile` | `(path string) Try[Array[byte]]` |
| `ReadFileString` | `(path string) Try[string]` |
| `WriteFile` | `(path string, data Array[byte], mode int) Try[bool]` |
| `WriteFileString` | `(path string, contents string, mode int) Try[bool]` |
| `Stat` | `(path string) Try[FileInfo]` |
| `Exists` | `(path string) bool` — non-fallible; `false` on any error |
| `MkdirAll` | `(path string, mode int) Try[bool]` |
| `MkdirTemp` | `(dir string, pattern string) Try[string]` — returns the created path |
| `RemoveAll` | `(path string) Try[bool]` — `Success` if path didn't exist |
| `ReadDir` | `(path string) Try[Array[FileInfo]]` |

`FileInfo` is the immutable snapshot returned by `Stat` and `ReadDir`:

```gala
struct FileInfo(
    Name    string,
    Size    int64,
    IsDir   bool,
    Mode    int,
    ModTime time_utils.Instant,
)
```

The raw `os.FileInfo` interface is intentionally not leaked.

```gala
import . "martianoff/gala/fs"
import "martianoff/gala/path"

val dir = MkdirTemp("", "scratch_").Get()
val target = path.Join(dir, "greeting.txt")
WriteFileString(target, "hello", 0o644).Get()
val info = Stat(target).Get()
Println(s"size=${info.Size} dir=${info.IsDir}")
val payload = ReadFileString(target).Get()
RemoveAll(dir).Get()
```

`Try`-returning ops chain naturally with `FlatMap` so a multi-step
filesystem flow short-circuits on the first failure:

<!-- doc-check: fragment -->
```gala
val flow = MkdirTemp("", "x_")
    .FlatMap[string]((d) => WriteFileString(path.Join(d, "f"), "ok", 0o644)
        .Map((_) => d))
    .FlatMap[bool]((d) => RemoveAll(d))
```

Modes are passed as plain `int` (e.g. `0o644`, `0o755`); GALA does not
introduce a separate `FileMode` wrapper.

### Strings

The `strings` package is GALA's unified string library. One package, two surfaces:

- **Free functions** over plain Go `string` — `TrimSpace`, `Split`, `Contains`, etc. — mirroring Go's `strings.X` names exactly.
- **`Str`** — an immutable wrapper that caches the Go string and lazily materialises an `Array[rune]` for functional methods. Chainable: every transform returns a new `Str`.
- **`StringBuilder`** — a mutable, O(n)-assembly builder for hot-path concatenation.

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/strings"
```

Pick the shape that fits the call site. Free functions are right for one-shots and `strings.X` migrations; `Str` is right for multi-step pipelines that benefit from caching the rune view. See [STRINGS.MD](STRINGS.MD) for the full reference.

#### Free function API

| Function | Signature | Notes |
|---|---|---|
| `Contains` | `(s, substr string) bool` | |
| `HasPrefix` | `(s, prefix string) bool` | |
| `HasSuffix` | `(s, suffix string) bool` | |
| `EqualFold` | `(a, b string) bool` | Unicode case-folding (rune-by-rune; ß≠"ss"). |
| `LastIndex` | `(s, substr string) int` | -1 when absent. |
| `TrimSpace` | `(s string) string` | |
| `Trim` | `(s, cutset string) string` | |
| `TrimLeft` | `(s, cutset string) string` | |
| `TrimRight` | `(s, cutset string) string` | |
| `TrimPrefix` | `(s, prefix string) string` | |
| `TrimSuffix` | `(s, suffix string) string` | |
| `ToLower` | `(s string) string` | |
| `ToUpper` | `(s string) string` | |
| `Repeat` | `(s string, count int) string` | |
| `Replace` | `(s, old, new string, n int) string` | `n < 0` ⇒ replace all. |
| `ReplaceAll` | `(s, old, new string) string` | |
| `Split` | `(s, sep string) Array[string]` | |
| `SplitN` | `(s, sep string, n int) Array[string]` | |
| `Fields` | `(s string) Array[string]` | |
| `Join` | `(parts Array[string], sep string) string` | |
| `JoinStrs` | `(strs Array[Str], sep string) Str` | `Str`-shaped sibling of `Join`. |

`Split`, `SplitN`, and `Fields` return a GALA `Array[string]` (from `collection_immutable`), not a Go `[]string`. `Join` accepts an `Array[string]` for symmetry. See `examples/strings_basics.gala` for a runnable tour of every function.

#### `Str` wrapper

`Str` adds chainable, immutable transformations on top of the free functions, plus a lazily evaluated rune view for functional ops. Construct with `S(...)`. Pattern-match with `NonEmptyStr(head, tail)` / `EmptyStr(_)`. Build incrementally with `NewStringBuilder()`. Full reference in [STRINGS.MD](STRINGS.MD).

#### Example

```gala
import . "martianoff/gala/strings"
import . "martianoff/gala/collection_immutable"

func main() {
    val ok = HasPrefix("/api/v1/users", "/api/")        // true
    val parts = Split("alpha,beta,gamma", ",")           // Array("alpha", "beta", "gamma")
    val joined = Join(ArrayOf("a", "b", "c"), " - ")     // "a - b - c"
    Println(s"$ok $parts $joined")

    val cleaned = S("  Hello, World!  ").Trim().ToLower().ReplaceAll(",", "")
    Println(cleaned.ToString())                          // hello world!
}
```

### Slices (Go Interop)

**Prefer GALA collections** (`Array`, `List`) over Go slices for most use cases. GALA collections provide rich functional APIs (Map, Filter, FoldLeft, ForEach, etc.) and are immutable by default. See [Immutable Collections](IMMUTABLE_COLLECTIONS.MD) for details.

Use Go slices only when interfacing with Go libraries or when you specifically need Go's `[]T` semantics. Native Go slice literals (`[]int{1,2,3}`) and `make()` are not supported in GALA.

```gala
// PREFERRED: Use GALA collections
import . "martianoff/gala/collection_immutable"

val nums = ArrayOf(1, 2, 3, 4, 5)       // Immutable Array with functional API
val names = ListOf("Alice", "Bob")       // Immutable List
val doubled = nums.Map((x) => x * 2)    // Functional operations
val sum = nums.FoldLeft(0, (acc, x) => acc + x)

// GO INTEROP: Use go_interop slice functions when you need []T
import . "martianoff/gala/go_interop"

val goSlice = SliceOf(1, 2, 3, 4, 5)    // Creates Go []int
val empty = SliceEmpty[int]()            // Creates Go []int{}
```

> **Note:** A file cannot dot-import both `go_interop` and `concurrent`. `concurrent` re-exports `go_interop`'s execution-context helpers as a convenience facade, so the two packages export thirteen identical names and the combination is rejected with [GALA-E0032](errors/GALA-E0032.md). Dot-import `concurrent` and qualify `go_interop` — see [Using `go_interop` in the same file](CONCURRENT.MD#using-go_interop-in-the-same-file).

**When to use Go slices vs GALA collections:**

| Use Case | Recommendation |
|----------|---------------|
| General programming | `Array` or `List` from `collection_immutable` |
| Need Map/Filter/FoldLeft | `Array` or `List` (have full functional API) |
| Passing data to Go libraries | `SliceOf` from `go_interop`, or `.ToGoSlice()` on GALA collections |
| Variadic function arguments | Go slices (`[]T`) with `SliceOf` |
| Performance-critical Go interop | `SliceOf` / `SliceWithCapacity` from `go_interop` |

**Available Slice Functions** (from `go_interop` package):

| Function | Description |
|----------|-------------|
| `SliceOf(elements...)` | Create Go slice from values |
| `SliceEmpty[T]()` | Create empty Go slice |
| `SliceWithCapacity[T](cap)` | Empty slice with capacity |
| `SliceWithSize[T](size)` | Zero-initialized slice |
| `SliceWithSizeAndCapacity[T](size, cap)` | Slice with length and capacity |
| `SliceCopy(slice)` | Copy a slice |
| `SliceClip(s)` | Drop unused capacity, so appending always reallocates |
| `SliceSortStable(s, cmp)` | Stable in-place sort; `cmp(i, j)` compares `s[i]` and `s[j]` |
| `SliceSortedStable(s, cmp)` | Stably sorted copy, leaving `s` unchanged |
| `SliceAppendAll(dst, src)` | Append all elements |
| `SlicePrepend(s, value)` | Insert at front |
| `SlicePrependAll(s, values)` | Prepend all elements |
| `SliceInsert(s, index, value)` | Insert at index |
| `SliceRemoveAt(s, index)` | Remove at index |
| `SliceDrop(s, n)` | Drop first n elements |
| `SliceTake(s, n)` | Take first n elements |
| `ByteSubstring(s, from, to)` | `s[from:to]` of a string, at **byte** offsets from Go (such as regexp's `Find*Index`) |

<a id="where-go-slice-and-map-types-may-be-written"></a>

#### Where Go slice and map types may be written

Go slice (`[]T`) and map (`map[K]V`) types are an **interop surface**, not
first-class GALA types. The rule is positional, and it is exhaustive: a Go slice
or map type may be written **only where a type is expected, and never inside an
expression.**

These are every position where a type is expected, and a Go slice or map type is
valid in all of them:

| Position | Example |
|----------|---------|
| Function / method parameter | `func f(xs []int)` |
| Function / method return type | `func f() map[string]int` |
| Struct field | `type B struct { data []byte }` |
| Interface method result | `type R interface { Read() []byte }` |
| `val` / `var` annotation | `val b []byte = ToBytes("hi")` |
| Lambda parameter annotation | `(xs []int) => xs` |
| Type alias | `type Bytes []byte` |
| Inside a `func` type | `func([]byte) string` |
| Type argument of a generic **type** in any position above | `func take(m HashMap[string, []byte])` |

Everywhere else — that is, anywhere a value is expected — is an expression, and a
Go slice or map type may not appear there. The three shapes Go allows and GALA
does not:

<!-- doc-check: error GALA-E0040 -->
```gala
val m = EmptyHashMap[string, []byte]()   // NO: explicit type argument on a call
val b = []byte("hi")                     // NO: conversion
val xs = []int{1, 2, 3}                  // NO: composite literal
```

The first two are [GALA-E0040](errors/GALA-E0040.md); the literal forms are
[GALA-E0007](errors/GALA-E0007.md) and [GALA-E0008](errors/GALA-E0008.md).

Note the last row of the table against the first bad line: `HashMap[string,
[]byte]` is fine as a parameter type, a struct field type, a `val` annotation or
a type alias, because those are type positions. The identical text after
`EmptyHashMap` is not, because that is an expression.

**Write it the GALA way instead.** `[]T` is `Array[T]`, and `map[K]V` is
`HashMap[K, V]`:

```gala
import . "martianoff/gala/collection_immutable"

val m = EmptyHashMap[string, Array[byte]]()
```

For `[]byte` in particular, ask what the bytes are: text is `string` in GALA, and
that is usually the type wanted.

```gala
val m = EmptyHashMap[string, string]()
```

When the value genuinely has to be a Go `[]T` — because it crosses into a Go API
— keep the Go type out of the expression by giving it a name, which puts it back
in a type position:

```gala
type Bytes []byte

val m = EmptyHashMap[string, Bytes]()
```

### Maps

GALA does not support direct Go map literals (`map[K]V{}`). Instead, use the type-safe collection types.

#### Recommended: Type-Safe HashMaps

For most use cases, use the collection types which provide rich functional APIs:

```gala
import "martianoff/gala/collection_immutable"
import "martianoff/gala/collection_mutable"

// Immutable HashMap (functional, thread-safe)
val m1 = collection_immutable.EmptyHashMap[string, int]()
val m2 = m1.Put("a", 1).Put("b", 2)  // Returns new map

// Mutable HashMap (imperative, single-threaded)
var m3 = collection_mutable.EmptyHashMap[string, int]()
m3.Put("a", 1)  // Modifies in place
```

#### Go Interoperability: std.Map Functions

When you need Go-native `map[K]V` for interoperability with Go libraries:

```gala
// Create and populate
var goMap = MapEmpty[string, int]()
goMap = MapPut(goMap, "key", 42)

// Query
val value, ok = MapGet(goMap, "key")
val exists = MapContains(goMap, "key")
val size = MapLen(goMap)

// Iterate
MapForEach(goMap, (k string, v int) => {
    fmt.Println(k, v)
})

// Iterate Go maps with complex value types (e.g., map[string][]string).
// V can be any type including slices — MapForEach[K comparable, V any] handles
// it. The value type needs a NAME here: MapEmpty's type arguments sit in an
// expression, and a Go slice type cannot be written there (GALA-E0040). A type
// alias puts it back in a type position.
type StrList []string

var headers = MapEmpty[string, StrList]()
headers = MapPut(headers, "Accept", SliceOf("text/html", "application/json"))
MapForEach(headers, (k string, v StrList) => {
    fmt.Printf("%s: %v\n", k, v)
})

// You can also use for-range directly on Go maps
for k, v := range headers {
    fmt.Printf("%s: %v\n", k, v)
}

// Convert between HashMap and Go map
val hashMap = collection_immutable.HashMapFromGoMap(goMap)
val backToGoMap = hashMap.ToGoMap()
```

**Available std.Map Functions:**

| Function | Description |
|----------|-------------|
| `MapEmpty[K, V]()` | Create empty map |
| `MapWithCapacity[K, V](n)` | Create map with capacity hint |
| `MapPut(m, k, v)` | Add/update entry, returns map |
| `MapGet(m, k)` | Get value and existence flag |
| `MapContains(m, k)` | Check if key exists |
| `MapDelete(m, k)` | Remove key, returns map |
| `MapLen(m)` | Get entry count |
| `MapForEach(m, fn)` | Iterate over entries |
| `MapKeys(m)` | Get all keys as slice |
| `MapValues(m)` | Get all values as slice |
| `MapCopy(m)` | Shallow copy |

**Where map types may be written.** `map[K]V` follows exactly the same
positional rule as `[]T`: valid wherever a type is expected — a signature, a
struct field, a `val`/`var` annotation, a type alias, a lambda parameter
annotation, or as a type argument of a generic type in one of those positions —
and never inside an expression. See
[Where Go slice and map types may be written](#where-go-slice-and-map-types-may-be-written)
for the full table, the three shapes that are rejected, and the GALA spellings
to use instead. Writing one in an expression is
[GALA-E0040](errors/GALA-E0040.md); a `map[K]V{}` literal is
[GALA-E0008](errors/GALA-E0008.md).

### HashMap

GALA provides both immutable and mutable HashMap implementations for key-value storage. Both support generic key and value types, with keys requiring the `comparable` constraint.

#### Immutable HashMap (collection_immutable)

The immutable HashMap uses a Hash Array Mapped Trie (HAMT) structure for effectively O(1) operations while maintaining immutability. All operations return new maps, leaving the original unchanged.

```gala
import . "martianoff/gala/collection_immutable"

// Creating maps
val m1 = EmptyHashMap[string, int]()
val m2 = m1.Put("apple", 1).Put("banana", 2).Put("cherry", 3)

// Using factory with tuple syntax
val m3 = HashMapOf[string, int](("a", 1), ("b", 2))

// Getting values
val opt = m2.Get("apple")           // Option[int]
val value = m2.GetOrElse("apple", 0) // int
val exists = m2.Contains("banana")   // bool

// Immutability: original map unchanged
val m5 = m2.Remove("banana")
fmt.Println(m2.Contains("banana"))  // true
fmt.Println(m5.Contains("banana"))  // false
```

**Key Methods:**

| Method | Description |
|--------|-------------|
| `Put(key, value)` | Add/update entry, returns new map |
| `Get(key)` | Get value as Option[V] |
| `GetOrElse(key, default)` | Get value or default |
| `Contains(key)` | Check if key exists |
| `Remove(key)` | Remove entry, returns new map |
| `PutAll(other)` | Merge another map |
| `Merge(other, f)` | Merge with custom combine function |
| `Filter(predicate)` | Filter entries |
| `MapValues[U](f)` | Transform values |
| `FoldLeft[U](init, f)` | Reduce to single value |
| `Keys()` | Get HashSet of keys |
| `Values()` | Get List of values |
| `ToGoMap()` | Convert to Go map |
| `Sorted()` | Sort entries by natural key order, returns `Array[Tuple[K, V]]` |
| `SortWith(less)` | Sort entries with custom comparator |
| `SortBy(f)` | Sort entries by key function |
| `MkString(sep)` | Join entries as `"key -> value"` with separator |

`Sorted`, `SortWith` and `SortBy` are stable: entries that compare equal keep their original relative order.

#### Mutable HashMap (collection_mutable)

The mutable HashMap uses hash buckets with O(1) average operations. It modifies the map in place for better performance when mutation is acceptable.

```gala
import . "martianoff/gala/collection_mutable"

// Creating maps
val m = EmptyHashMap[string, int]()
m.Put("apple", 1)
m.Put("banana", 2)
m.Put("cherry", 3)

// Advanced operations
m.PutIfAbsent("apple", 99)  // No change, key exists
m.Update("apple", (v int) => v * 2)  // Double apple's value

// Get or compute
val value = m.GetOrElseUpdate("date", () => {
    fmt.Println("Computing...")
    return 4
})

// In-place transformations
m.FilterInPlace((k, v) => v > 1)
m.UpdateAll((k string, v int) => v * 10)

// Cloning for immutability when needed
val snapshot = m.Clone()
m.Clear()
fmt.Println(snapshot.Size())  // Still has data
```

**Key Methods:**

| Method | Description |
|--------|-------------|
| `Put(key, value)` | Add/update entry in place |
| `PutIfAbsent(key, value)` | Add only if key missing |
| `GetOrElseUpdate(key, f)` | Get or compute and store |
| `Update(key, f)` | Update value with function |
| `Remove(key)` | Remove entry in place |
| `Clear()` | Remove all entries |
| `FilterInPlace(predicate)` | Filter entries in place |
| `UpdateAll(f)` | Update all values in place |
| `Clone()` | Create a copy |
| `Merge(other, f)` | Merge another map |
| `Sorted()` | Sort entries by natural key order, returns `Ptr[Array[Tuple[K, V]]]` |
| `SortWith(less)` | Sort entries with custom comparator |
| `SortBy(f)` | Sort entries by key function |
| `MkString(sep)` | Join entries as `"key -> value"` with separator |

`Sorted`, `SortWith` and `SortBy` are stable: entries that compare equal keep their original relative order.

#### Custom Key Types

Primitive keys (numbers, strings, bools) are hashed by value. `Tuple` (every arity), `Option` and `Either` implement `Hashable` by combining the hashes of the values they hold, so they are keys as they are, nested or not, as long as the values inside are hashable. So do the immutable `List` and `Array` (in order) and `HashSet` (in any order), which compare by their elements:

```gala
val edges = HashMapOf(((1, 2), "a"), ((2, 3), "b"))
val byNick = EmptyHashMap[Option[string], string]().Put(None[string](), "anonymous") // immutable HashMap
val byPath = HashMapOf((ListOf("a", "b"), 1))                                         // List keys
val seen = HashSetOf(ListOf(1, 2), ListOf(2, 1), ListOf(2).Prepend(1))              // 2 elements
val rows = HashSetOf(ArrayOf(1, 2), ArrayOf(1).Append(2))                           // 1 element
```

A `HashSet` keeps its hash up to date as it is built, so its `Hash` is O(1). An `Array` hashes its elements on the first `Hash` and keeps the result for every `Array` that shares them, so later calls are O(1). A `List`'s `Hash` visits every element (O(n)) each time.

For custom types as keys, implement the `Hashable` interface:

```gala
type Person struct {
    Name string
    Age  int
}

func (p Person) Hash() uint32 {
    return HashCombine(HashString(p.Name), HashInt(int64(p.Age)))
}

// Now Person can be used as a map key
val scores = EmptyHashMap[Person, int]()
val alice = Person(Name = "Alice", Age = 30)
val m = scores.Put(alice, 100)
```

`HashValue(v)` hashes a value held inside a key by the same rules, which helps when a field is itself a tuple or another `Hashable`; `HashOf(v)` hashes it alike without boxing it into an `any`, so a primitive field costs no allocation. Keys are compared with `==`, and keys that are not `==` by their `Equal` method when they have one (every GALA struct has one, the collections included), so a `List` key, or a struct holding one, compares by value. A `Hash` method must give equal keys the same hash. A pointer key (a `HashSet[*Node]`) is compared by identity: two pointers are the same key only when they point to the same value. It hashes through its target's `Hash` method when there is one, and by its address otherwise; a pointer with an `Equal` method of its own that takes the pointer, and no `Hash`, is not hashable. A struct or tuple holding such a pointer compares it by the value it points to, so it is not hashable that way. A key that is neither primitive nor `Hashable` (including a tuple holding one) compiles, then panics on the first hash with `cannot hash type main.Point: ... must be a primitive or implement std.Hashable interface`.

#### Performance Characteristics

| Operation | Immutable HashMap | Mutable HashMap |
|-----------|------------------|-----------------|
| Put | O(log32 n) ≈ O(1) | O(1) amortized |
| Get | O(log32 n) ≈ O(1) | O(1) average |
| Remove | O(log32 n) ≈ O(1) | O(1) amortized |
| Contains | O(log32 n) ≈ O(1) | O(1) average |
| Size | O(1) | O(1) |

Choose immutable when you need:
- Thread safety without locks
- Undo/redo functionality
- Functional programming patterns

Choose mutable when you need:
- Maximum performance
- Frequent updates in a single thread
- Memory efficiency

## 10. Literals and Type Conversions

### Numeric Literals

Integer and floating-point literals match Go's literal syntax.

```gala
// Decimal integers
val n = 42

// Hexadecimal integers (0x or 0X prefix, mixed-case digits allowed)
val red    = 0xFF
val mask   = 0x1F
val color  = 0xDEADBEEF
val upper  = 0X1f     // uppercase prefix works too

// Floats
val pi     = 3.14
val scaled = 1.5e-3   // scientific notation
```

Hex literals transpile to Go as-is, so any valid Go hex integer is a valid GALA hex integer.

Binary (`0b1010`) and octal (`0o644`, or Go's classic `0644`) integers work the same way. As in
Go, a leading `0` makes an integer literal octal, so `08` or `0129` is a syntax error ("invalid
digit '8' in octal literal"); drop the leading zeros for a decimal number. Floats may keep
leading zeros (`08.5`).

### Source Text

A `.gala` file is UTF-8 text, under the same rules as Go source: it must be valid UTF-8 and may
not contain a NUL character or a byte order mark — except one byte order mark as the very first
character, which is ignored. The rule covers comments and literals too. To put one of these
values in a string, write it as an escape (`"\x00"`, `"\xff"`, `"\uFEFF"`). A violation is
reported as [GALA-E0051](errors/GALA-E0051.md) at the offending character.

### String Literals
GALA supports Go-style string literals:

```gala
// Double-quoted strings with escape sequences
val greeting = "Hello, World!\n"
val tab = "col1\tcol2"
val quote = "She said \"hello\""

// Raw strings with backticks (no escape processing)
val raw = `C:\Users\path\to\file`
val multiLine = `line one
line two
line three`
```

**Escape sequences** in double-quoted strings:
| Escape | Character |
|--------|-----------|
| `\n` | Newline |
| `\t` | Tab |
| `\"` | Double quote |
| `\\` | Backslash |
| `\r` | Carriage return |

**Raw strings** (backtick-delimited) can span multiple lines and do not process escape sequences. They are useful for regular expressions, file paths, and multi-line text.

### String Interpolation

GALA supports string interpolation with two prefixes: `s` for auto-inferred formatting and `f` for explicit format control. No `import "fmt"` is needed — the transpiler auto-imports it.

#### `s"..."` — Auto-Inferred Format Verbs

Use `$variable` for simple references and `${expression}` for arbitrary expressions:

```gala
val name = "Alice"
val age = 30
val pi = 3.14159

Println(s"Hello $name!")                    // Hello Alice!
Println(s"$name is $age years old")         // Alice is 30 years old
Println(s"Pi ≈ $pi")                        // Pi ≈ 3.14159
Println(s"Next year: ${age + 1}")           // Next year: 31
Println(s"Price: $$99")                     // Price: $99 (use $$ for literal $)
```

Format verbs are chosen from the expression type:

| Type | Format verb |
|------|-------------|
| `string` | `%s` |
| `int`, `int64`, etc. | `%d` |
| `float64`, `float32` | `%g` |
| `bool` | `%t` |
| `rune` | `%c` |
| everything else | `%v` |

#### `f"..."` — Explicit Format Specs

Add a Go printf format specifier after `$variable` or `${expression}`:

```gala
val count = 7
val price = 19.99

Println(f"$count%04d items")                // 0007 items
Println(f"Total: $$$price%.2f")             // Total: $19.99
Println(f"Hex: $count%x")                   // Hex: 7
Println(f"${count * 100}%010d")             // 0000000700
```

If no `%spec` is given after a variable in an `f"..."` string, the format verb is auto-inferred (same as `s"..."`).

Format specs exist only in `f"..."`. In an `s"..."` string a `%` is literal text, even right
after an embedded expression: with `count = 7`, `s"$count%d"` is `7%d`.

#### Nested Strings in `${...}`

String literals can be used freely inside `${...}` expressions — the lexer correctly tracks brace nesting and embedded quotes:

<!-- doc-check: fragment -->
```gala
import "strings"
import . "martianoff/gala/collection_immutable"

// Function call with string argument
Println(s"result: ${strings.Repeat("ab", 3)}")         // result: ababab

// Multiple string arguments
Println(s"${strings.Replace("hello world", "world", "gala", 1)}")  // hello gala

// Collection methods with string separators
val nums = ArrayOf(1, 2, 3)
Println(s"nums: ${nums.MkString(", ")}")                // nums: 1, 2, 3

// Escaped quotes inside ${...} expressions
val sub = s"${r.CtxGet(\"jwt-sub\").GetOrElse(\"none\")}"

// Rune literals and raw strings too: a brace or quote in one neither closes, nests nor opens
Println(s"${strings.IndexRune("a}b", '}')}")             // 1
Println(s"${strings.Count(`it's {x}`, `'`)}")            // 1
```

A string in the escaped-quote form, `${f(\"it's {\")}`, is opaque in the same way. Outside a
string literal, a `'` inside `${...}` always starts a rune literal and a backquote a raw string,
so an apostrophe in a comment there (`${x /* it's */}`) is a syntax error.

#### `Println` / `Print`

`Println` and `Print` are available without any import. They map directly to `fmt.Println` and `fmt.Print`:

<!-- doc-check: fragment -->
```gala
// No import needed
Println("Hello, World!")
Println(s"Result: $x")
Print("no newline")
```

#### How Values Print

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
- A `String() string` declared on a pointer receiver, `func (p *Pt) String() string`, prints the value too: `Println`, `Print`, `s"..."` and `f"..."` (with no spec, or `%v` or `%s`; `%#v` still prints the Go struct), and a field, a sealed case or an `Option` printed in GALA's format, call it. fmt's order still applies: a value with a `Format` or an `Error` of its own prints by that, and a pointer-receiver `Format` or `Error` runs before that `String`. `Println`, `Print` and interpolation call it on the value itself when it is addressable, as any pointer-receiver method is called: a `var`, a parameter, a pattern binding, a field or element of one of these, or a value reached through a pointer (`*p`, `p.Field`), so `String` sees what was written through other pointers and a lock the value holds is not copied. A `val` and a field of one, a call's result and a field printed in GALA's format are printed through a copy, so the value need not be addressable: `Println(Pt(1, 2))` prints what that `String` returns. Printing through a copy a value that must not be copied (one holding a `sync.Mutex`, a `WaitGroup` or another lock) is [GALA-E0053](errors/GALA-E0053.md), as calling the method on it would be, and so is printing a struct or sealed value whose generated `String` prints a field of such a type. Printing a `val` or a call's result by a `String` declared on its pointer receiver that can change that receiver is [GALA-E0110](errors/GALA-E0110.md), as that call would be, and so is printing a struct or sealed value whose generated `String` prints a field by such a `String`, since it runs on a copy of the field. Where the value printed is already a copy (an element a collection or a tuple prints, a value of a type parameter or of `any`, an explicit call of a generated `String`), a change its `String` makes is lost; that is not checked. Go code that prints the value with `fmt` sees Go's format, since a pointer-receiver method is not in a value's method set.
- A block-form struct (`type T struct { … }`) and a struct declared in Go print with Go's `%v`, `{field field}`: the block form is how GALA mirrors a Go struct. Declare a `String() string` method to print one otherwise.

### Rune Literals
GALA supports Go-style character literals using single quotes:

```gala
val asterisk = '*'
val space = ' '
val newline = '\n'
val letterA = 'a'
val zero = '0'
```

Character literals produce `rune` values. Standard escape sequences are supported: `'\n'`, `'\t'`, `'\\'`, `'\''`.

Alternatively, you can use the `rune()` type conversion for integer codes:

```gala
val asterisk = rune(42)     // '*'
val letterA = rune(97)      // 'a'
```

### Type Conversions
GALA supports Go-style type conversions using function call syntax:

<!-- doc-check: fragment -->
```gala
// Numeric conversions
val n = int64(42)
val f = float64(10)
val i = int(3.14)           // truncates to 3

// Rune/string conversions
val r = rune(65)            // int to rune: 'A'
val s = string(r)           // rune to string: "A"
val code = int(r)           // rune to int: 65

// String/byte conversions (use go_interop helpers — import . "martianoff/gala/go_interop")
val bytes = ToBytes("hello")  // string to byte slice
val str = ToString(bytes)     // byte slice to string
val runes = ToRunes("hello")  // string to rune slice
```

> **Important:** The Go syntax `[]byte(expr)` and `[]rune(expr)` are **not supported** by GALA's parser.
> Use `ToBytes()`, `ToString()`, and `ToRunes()` from the `go_interop` package instead.
> The reverse direction `string(bytes)` works natively since it looks like a function call.

**Note:** Type conversions are explicit in GALA — there is no implicit numeric widening or narrowing.

## 11. Go Built-in Functions Are Forbidden

Bare Go builtins are **not** part of GALA's surface. Calling one is a hard
transpile error (**GALA-E0035**). They were the last symbols that resolved with
no import and no GALA declaration — a silent Go-leakage special case GALA
removes. Each has a GALA-native form or a sanctioned interop wrapper:

| Forbidden builtin | Use instead |
|---|---|
| `len(x)` | `x.Size()` (logical size; **characters** for strings) or `x.ByteSize()` (string bytes) |
| `cap(x)` | `go_interop.SliceCap(x)` |
| `new(T)` | `go_interop.New[T]()` (pointer), or a zero value / `Option[T]` |
| `append(s, v)` | `go_interop.SliceAppend(s, v)` / `SliceAppendAll(s, more)`, or an `Array`/`List` |
| `make([]T, n)` | `go_interop.SliceWithSize` / `SliceWithCapacity`; `MapEmpty` for maps |
| `delete(m, k)` | `go_interop.MapDelete(m, k)`, or `HashMap.Remove(k)` |
| `close(ch)` | `go_interop.CloseChan(ch)` (or `CloseSignal` for a `go_interop.Signal`; see [signal channels](GO_INTEROP.MD#signal-channels-and-anonymous-struct-types)) |
| `complex`/`real`/`imag` | `go_interop.Complex` / `Real` / `Imag` |
| `panic(v)` | `go_builtins.Panic(v)` — but prefer `Option` / `Try` / `Either` |
| `recover()` | not available — `Try` captures panics (`Try(() => …)` / `TryApply`) |
| `min(a, b)`, `max(a, b)` | `if (a < b) a else b`; `math.Min` / `math.Max` for float64; `slices.Min` / `slices.Max` on a Go slice |
| `clear(c)` | `.Clear()` on a `collection_mutable` collection; a new Go map from `go_interop.MapEmpty` |

A `make` of a Go type, `make([]T, n)` or `make(map[K]V)`, is reported by the
parser, before the call is read, with the exact `go_interop` call for the type
and arguments written.

The check is **resolver-aware**: a user-defined function that happens to share a
builtin's name (e.g. `func delete(...)`) is that function, not the builtin, and
is left alone.

> `.Size()` fixes a real footgun: Go's `len(string)` returns **bytes**, so any
> non-ASCII text mis-counts. `.Size()` means logical size (`"héllo".Size() == 5`);
> `.ByteSize()` is there when you actually want bytes (`== 6`).

```gala
import . "martianoff/gala/collection_immutable"

val nums = ArrayOf(1, 2, 3)
val size = nums.Size()          // 3
val chars = "héllo".Size()      // 5  (characters)
val bytes = "héllo".ByteSize()  // 6  (raw bytes)
```

For guaranteed resource cleanup, prefer the `resource` combinators
(`Using`/`Bracket`/`WithLock`) over a hand-written `Close()` call — they release
on every exit path, including panics (see the `resource` package).

### Go statement keywords are forbidden too

The Go statement keywords `defer`, `go`, `goto`, `fallthrough`, `select`, and
`chan` are **not** part of GALA's grammar. A bare use is a hard transpile error
(**GALA-E0036**). Historically they appeared to "work" only as an accident of
the final gofmt pass, which glued the following statement onto the keyword — an
undocumented, fragile artifact GALA removes. The replacements:

| Forbidden statement | Use instead |
|---|---|
| `defer x.Close()` | a `use x = …` binding, or a `resource` combinator (`Using`/`Bracket`/`WithLock`) |
| `go f()` | `go_interop.Spawn(() => f())` |
| `goto`, `fallthrough`, `select`, `chan` | structured control flow / pattern matching; `go_interop` channel helpers |

Unlike the builtin check, no declaration can share these names: every Go
keyword is reserved as a name (see [Names that are Go
keywords](#names-that-are-go-keywords)).

### Go declaration and statement forms

Go forms GALA has no syntax for are each a coded error whose hint spells the
GALA form for the code written:

| Go form | GALA form | Code |
|---|---|---|
| `const N = 10`, `const ( ... )` | `val N = 10`; an `iota` enumeration is a `sealed type` | [GALA-E0121](errors/GALA-E0121.md) |
| `var ( ... )`, `type ( ... )` | one declaration per name | [GALA-E0122](errors/GALA-E0122.md) |
| `switch x { case 1, 2: ... default: ... }` | `x match { case 1 \| 2 => ... case _ => ... }`; a tagless switch is an `if` chain | [GALA-E0123](errors/GALA-E0123.md) |
| `x.(T)`, `switch v := x.(type)` | `x match { case v: T => ... case _ => ... }` | [GALA-E0124](errors/GALA-E0124.md) |
| `interface{}`, an inline interface, `[16]byte` | `any`; a declared interface; a slice or an `Array` | [GALA-E0125](errors/GALA-E0125.md) |
| embedded field `Base`, embedded interface `io.Reader` | a named field `Base Base`; the interface's methods | [GALA-E0126](errors/GALA-E0126.md) |
| `~int \| ~float64` constraints | `cmp.Ordered`, or a constraint in a `.go` file | [GALA-E0127](errors/GALA-E0127.md) |
| `s[i:j]`, `s[i:]`, `s[:j]` | `.Slice(i, j)`, `.Drop(i)`, `.Take(j)`; `go_interop.Slice` / `SliceDrop` / `SliceTake`; on a string, `strings.S(s).Substring(i, j)` or `go_interop.ByteSubstring(s, i, j)` | [GALA-E0128](errors/GALA-E0128.md) |
| `outer:`, `break outer`, `continue outer` | a flag `var`, or a function and `return` | [GALA-E0129](errors/GALA-E0129.md) |
| `func f() (n int, err error)` | `func f() (int, error)` | [GALA-E0130](errors/GALA-E0130.md) |
| `[K, V any]` | `[K any, V any]` | [GALA-E0131](errors/GALA-E0131.md) |
| `return a, b` | `return (a, b)`; `Success(v)` / `Failure(err)` for `(T, error)` | [GALA-E0132](errors/GALA-E0132.md) |

GALA has no slice syntax on purpose: Go slices are an interop type, reached
through `go_interop`.

### Names that are Go keywords

GALA reserves some of Go's keywords itself (`func`, `type`, `struct`,
`interface`, `map`, `if`, `else`, `for`, `range`, `return`, `case`, `var`,
`import`, `package`). The others — `break`, `chan`, `const`, `continue`,
`default`, `defer`, `fallthrough`, `go`, `goto`, `select`, `switch` — are not
GALA keywords, but they are still **reserved as names**, because every name a
GALA program declares is a name in the Go it compiles to. Using one as a name is
a hard transpile error (**GALA-E0055**) in every position: a `val`, `var` or
`:=` binding, a parameter or lambda parameter, a pattern binding (`case go =>`,
`Some(go)`, `val (go, b) = …`), a struct field, a function or method, a type or
type parameter, the package name, and an import alias. The error points at the
declaration.

<!-- doc-check: fragment -->
```gala
val default = 8080          // GALA-E0055: "default" is a Go keyword
func go(task string) = …    // GALA-E0055
struct Job(select bool)     // GALA-E0055
```

Pick another name — `defaultPort`, `start`, `selected`. GALA does not rename the
identifier behind your back: a renamed struct field or exported function would
be visible to Go code, JSON field names and reflection under a name you never
wrote.

Two uses of these words are not names and are not affected: a bare `break` or
`continue` statement inside a `for` loop is loop control, and a bare `defer`,
`go`, `goto`, `fallthrough`, `select` or `chan` statement is GALA-E0036 (above).

Go's *predeclared* identifiers — `int`, `string`, `error`, `len`, `min`, `max`,
`copy` and so on — are not keywords. A local binding may take one
(`val min = m.PopMinEntry()`), and so may a top-level function, val or var; in
a value position the name then means the binding for the rest of its scope,
and in a type position the type, so `val string = "a"` followed by a lambda
parameter typed `string` compiles.

### Names starting with `_gala_` or `GALA_` are reserved

An identifier may not start with `_gala_` or `GALA_`. Both prefixes are reserved
for names the transpiler generates (`GALA_` for exported ones, since Go exports
only upper-case names), so using either for a local, a parameter, a top-level
function, val or var, an embed val, a field, a type or a type parameter is a
transpile error (**GALA-E0097**). The match is exact and case-sensitive:
`Gala_x` and `GALAX` are ordinary names, a string such as `"GALA_HOME"` is
just text, and a member of a Go package or value reached through a dot
(`pkg.GALA_X`) or a named argument stays usable.

<!-- doc-check: fragment -->
```gala
val _gala_total = 3         // GALA-E0097: the _gala_ prefix is reserved
val GALA_total = 3          // GALA-E0097: the GALA_ prefix is reserved
```

### A type may not take the name of a Go predeclared type, builtin function or std

A type may not be named like one of Go's predeclared types: `bool`, `byte`,
`rune`, `string`, `error`, `any`, `comparable`, `int`, `int8` to `int64`,
`uint`, `uint8` to `uint64`, `uintptr`, `float32`, `float64`, `complex64` and
`complex128`. GALA reads such a name as Go's type in every type position, so
the declared type could not be written as a type. Nor may a type be named like
a Go builtin function (`append`, `cap`, `clear`, `close`, `complex`, `copy`,
`delete`, `imag`, `len`, `make`, `max`, `min`, `new`, `panic`, `print`,
`println`, `real`, `recover`) or `std`: in the Go GALA generates, the type
would hide the builtin or the std package that Go calls. The rule covers a struct
(shorthand or block), an interface, an alias, an opaque type, a sealed type and
each of its cases, and a type parameter, at the top level or in a body: such a declaration is a transpile error
(**GALA-E0106**). A value, a field or a function may still take the name, as
above.

<!-- doc-check: fragment -->
```gala
struct error(Code int, Msg string)   // GALA-E0106: error is a Go predeclared type
```

### The `if` initializer statement is forbidden

Go's `if init; cond { … }` — a binding, a `;`, then the condition — is **not**
part of GALA's statement surface. A use is a hard transpile error
(**GALA-E0047**).

<!-- doc-check: fragment -->
```gala
// NOT GALA
if n, err := strconv.Atoi(text); err != nil { … }
```

A Go `(T, error)` call is the shape this form is reached for, and in GALA such
a call already is a `Try[T]` — `Success` / `Failure` (see [Go functions that
return several results](#go-functions-that-return-several-results)):

```gala
func parseOr(text string, fallback int) int =
    strconv.Atoi(text) match {
        case Success(n) => n
        case Failure(_) => fallback
    }

// Or, when the failure is simply a fallback:
func parseOr2(text string, fallback int) int =
    strconv.Atoi(text).GetOrElse(fallback)
```

Only the initializer slot is rejected. A plain condition, `else`, `else if`,
and the if-*expression* `if (cond) a else b` are all unaffected.

#### `use` — scoped resource binding

`use x = acquire` binds `x` for the rest of the enclosing block and guarantees
`x.Close()` runs when the function returns, on every path (normal or panic). It
is the top-to-bottom replacement for Go's `defer x.Close()` — the resource must
satisfy `Close() error`. Multiple `use` bindings release **LIFO** (last acquired
closes first), so nested resources unwind in the right order. No import is
needed.

The acquire is the resource itself. A fallible Go acquire such as `os.Open`
gives a `Try[*os.File]`, which has no `Close`, so `use f = os.Open(p)` is
[GALA-E0118](errors/GALA-E0118.md): take the file out first, with
`use f = os.Open(p).Get()` inside a `Try(() => { ... })` (a failed open ends
the block as a `Failure`), or `use` it in the `Success` arm of a `match`.

A `use` in an arm of a `match`, or in a branch of an if-expression whose value
is used, is released when that match or if-expression ends, not when the
function returns — also when another arm has a `return`, `break` or `continue`
that leaves the function or loop around it.

<!-- doc-check: fragment -->
```gala
// Two resources; `out` (acquired last) closes first, `in` closes last.
func copyFile(src string, dst string) Try[int] = Try(() => {
    use in  = OpenFile(src)
    use out = CreateFile(dst)
    out.Write(in.ReadString())
})
```

`use` lowers to Go `x := acquire` plus `defer x.Close()` in the generated code —
so Go's own `defer` still exists, but only as this sanctioned internal lowering,
never on the GALA surface.

## 12. Immutability Under the Hood

When GALA transpiles to Go, an immutable value that is stored — a struct field or a package-level `val` — is wrapped in a `std.Immutable[T]` container, so Go code and other packages read it through one accessor. A local `val` is a plain Go variable: GALA already rejects writing it, writing a field reached through it and taking its address, and a pointer-receiver method called on it runs on a copy (or, when the method can change its receiver, is rejected), so it needs no wrapper at run time.

### Package-Level Bindings

A package-level `val` is a `std.Immutable[T]` in the generated Go, but it reads as a plain `T` wherever it is referenced: in its own file, in another file of the same package, and from another package — qualified (`colors.Green`), through an import alias (`c.Green`), or bare under a dot-import. A package-level `var` is a plain Go variable and stays reassignable from any package that can see it. Reassigning another package's `val` is an error, as it is for a same-package one.

<!-- doc-check: fragment -->
```gala
// package colors
val Green = NamedColor(2)
var Hits = 0

// package main
import "example.com/app/colors"

Println(colors.ToSgr(colors.Green))  // Green reads as colors.Color
colors.Hits = colors.Hits + 1        // OK: a var
// colors.Green = NamedColor(3)      // ERROR: cannot assign to immutable variable colors.Green
```

### Go Encoders and `fmt`

Go's reflection-based encoders and `fmt` see an immutable value as the value it holds, not as the `std.Immutable[T]` wrapper. `encoding/json` encodes and decodes it as a `T`, YAML libraries that use the `MarshalYAML`/`UnmarshalYAML` convention (`gopkg.in/yaml.v2` and `v3`) do the same, and `%v` prints the value. `json.Marshal` of `struct LineItem(SKU string, Qty int)` gives `{"SKU":"A-1","Qty":3}`, and `json.Unmarshal` fills the fields back in. The keys are the field names: GALA has no struct tags ([GALA-E0085](errors/GALA-E0085.md)), so other keys come from [`Codec[T]`](#json). Like any `json.Unmarshaler`, the field does not see a `json.Decoder`'s `DisallowUnknownFields` or `UseNumber`. As for any Go struct, encoders and `fmt` only look inside exported fields: a field whose name starts with a lower-case letter is skipped by encoders, and in a block-form struct printed by `%v` as its wrapper. A shorthand struct prints every field by its value ([How Values Print](#how-values-print)).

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

`Either` and `Try` have no JSON form of their own: `encoding/json` writes their fields. YAML libraries do not see inside a collection or an `Option`; use [`yaml.Codec[T]`](#yaml) for them.

### Struct Fields Declared `Immutable[T]`

A shorthand struct field is a `val` field, stored as a `std.Immutable[T]`. One declared `Immutable[T]` is stored as that `Immutable[T]` rather than wrapped twice, so it is the same field as one declared `T`: it takes a `T` positionally, by name, as a `Copy` override or as its default, and reading it yields a `T`. The same holds for a field declared with an alias of `Immutable[T]` (`type Count Immutable[int]`), wherever the alias is declared. A field written with an explicit `val`, or a block-form (`type ... struct { }`) field, holds the `Immutable[T]` it names, so its value is that `Immutable[T]`.

A `var` cannot be written `Immutable[T]`, or an alias of it: not a local or package-level `var` (`var total Immutable[int]`), and not a `var` field (`struct Cell(var Stored Immutable[int])`). A `var` can change and an `Immutable[T]` cannot, so the declaration is [GALA-E0150](errors/GALA-E0150.md). Declare it `val total int` to keep it from changing, or `var total int` to change it.

```gala
struct Counter(Label string, Hits Immutable[int64] = 1)

val c = Counter(Hits = 3, Label = "named")
Println(c.Hits + 1)              // 4: Hits reads as an int64
Println(c.Copy(Hits = 5).Hits)   // 5
```

#### Calling a Method of the Value Inside

A value whose type is still `Immutable[T]` (a parameter, a result, a field written with an explicit `val`) reads a member of `T` through the box: `a.Size()` on an `Immutable[Array[int]]` is `a.Get().Size()`. The box's own methods, `Get()` and `GetAny()`, take no argument, so a call of one of those names that passes arguments is `T`'s method when `T` has one: `a.Get(0)` is `a.Get().Get(0)`, the array's first element. `a.Get()` is always the box's, and gives the `Array[int]`; `a.GetAny()` is `T`'s when `T` has a `GetAny`. When `T` has no method of that name, the call is the box's, and an argument is [GALA-E0082](errors/GALA-E0082.md).

```gala
func firstOf(a Immutable[Array[int]]) int = a.Get(0)   // the Array's Get
func whole(a Immutable[Array[int]]) Array[int] = a.Get() // the box's Get
```

### Pointer Types and Immutability

GALA distinguishes between **pointer binding immutability** (whether the pointer itself can be reassigned) and **pointed-to data mutability** (whether the target data can be modified through the pointer).

#### val vs var Pointer Bindings

<!-- doc-check: fragment -->
```gala
var data = 42

// Immutable pointer binding - pointer cannot be reassigned
val ptr1 = &data
*ptr1 = 100      // OK: can modify data through pointer
// ptr1 = &other // ERROR: cannot reassign immutable pointer

// Mutable pointer binding - pointer can be reassigned
var ptr2 = &data
*ptr2 = 200      // OK: can modify data
ptr2 = &other    // OK: can reassign pointer
```

#### Pointer Fields in Structs

For pointer fields in structs, you must consider whether the pointer needs to be reassigned after construction:

```gala
// WRONG: Immutable pointer field (default)
type BrokenNode struct {
    value int
    next *Node    // immutable pointer - cannot be reassigned!
}

// CORRECT: Mutable pointer field for linked structures
type Node struct {
    value int
    var next *Node  // mutable pointer - can traverse and modify
}
```

**Compile-time error:** GALA prevents assigning `nil` to an immutable pointer field, since it would be useless (forever nil):

<!-- doc-check: fragment -->
```gala
type BadNode struct {
    next *Node  // immutable pointer
}

// ERROR: cannot assign nil to immutable pointer field 'next' - use 'var next' to make it mutable
val node = BadNode(next = nil)
```

#### Use Cases for Pointer Mutability

| Use Case | Pattern | Example |
|----------|---------|---------|
| Linked list/tree | `var next *Node` | Navigation requires reassigning pointers |
| Shared reference | `val ref *Data` | Multiple owners, pointer never changes |
| Optional data | `var data *T` | May be nil initially, assigned later |
| Cache/memo | `var cached *Result` | Lazily populated pointer |

#### Building Linked Structures

A linked structure of pointers is built from `var` nodes, since only a `var`
has an address:

```gala
// Node with immutable value but mutable pointer for navigation
type Node struct {
    value int
    var next *Node
}

var node3 = Node(value = 30, next = nil)
var node2 = Node(value = 20, next = &node3)
var node1 = Node(value = 10, next = &node2)

// Traverse the list
var current *Node = &node1
for current != nil {
    fmt.Println(current.value)
    current = current.next
}
```

Immutable linked data is a sealed type, which needs no pointers at all:

```gala
sealed type IntList {
    case End()
    case Cons(head int, tail IntList)
}

val list = Cons(10, Cons(20, Cons(30, End())))
```

A case field whose type is the sealed type itself is held by reference. A
type that holds itself by value any other way — `struct Node(next
Option[Node])`, a `Tuple` or `List` of itself — has no finite size and is
[GALA-E0077](errors/GALA-E0077.md).

### Taking the Address of a Value

`&x` is a pointer — a [`Ptr[T]`](#non-null-pointers-ptrt-and-optionptrt) —
and a pointer can write. So only something that can change has an
address: a `var`, a `var` field of a `var`, a field of a pointee, a composite
literal (`&Config(...)`). Taking the address of anything immutable is
[GALA-E0076](errors/GALA-E0076.md):

| Operand | Example | Instead |
|---------|---------|---------|
| a `val` | `val c = Counter(0); bump(&c)` | pass `c` itself, or declare it `var c` |
| a parameter not declared `var` | `func f(n int) { g(&n) }` | pass `n`, or declare the parameter `var n` |
| a receiver | `func (c Counter) F() { g(&c) }` | pass `c`, or declare a pointer receiver (`c *Counter`) |
| an immutable field | `var o = Obj(1); &o.n` for `struct Obj(n int)` | read `o.n`, or declare the field `var n` |
| a field reached through a `val` | `val o = Obj(1); &o.n` | declare it `var o` |

<!-- doc-check: error GALA-E0076 -->
```gala
package main

struct Counter(var N int)

func bump(c *Counter) {
    c.N = c.N + 1
}

func main() {
    val c = Counter(0)
    bump(&c)   // error: GALA-E0076
}
```

A `val` that holds a pointer is a fixed binding to data that can still change,
as with C++'s `T* const`: `val p = &counter` (of a `var counter`) cannot be
rebound, but `p.N = 5` and `*p = Counter(0)` write through it.

To read a value without changing it, pass the value: a `val`, a parameter and a
struct field are already immutable, and GALA's collections are persistent, so
sharing them by value is cheap and nothing can change them underneath you.

#### Pointer-Receiver Methods on a `val`

A `var`, a function parameter, a pattern binding, `*p` and a `var` field of
one of these are addressable Go variables, so a method with a pointer
receiver — a GALA `func (c *Counter) Bump()` or `func (c Ptr[Counter]) Bump()`,
or a Go one such as `url.URL.String` — works on the variable itself. A `val`,
a field reached through one, a call result and a literal cannot be addressed.
Go can call a pointer method on them only through a fresh copy
(`std.AddrOfCopy`), so:

- a method that only reads its receiver, such as `url.URL.String`, is called
  on a copy;
- a method that can change its receiver is
  [GALA-E0110](errors/GALA-E0110.md): its change would be made to the copy
  and lost. Declare the value with `var`, or hold a `Ptr` to it.

A method can change its receiver when it assigns to the receiver or a place
in it, takes the address of one, uses the receiver pointer itself as a value
(passes, returns, stores or captures it), or calls a method that can change
its receiver on the receiver or on a field it holds by value. A write through
a pointer, slice or map that a field holds does not count: the copy shares it.
GALA works this out for each method, from its body; for a Go method, from its
Go source.

```gala
package main

import "net/url"

struct Counter(var n int)

func (c *Counter) Bump() int {
    c.n = c.n + 1
    return c.n
}

func (c *Counter) Peek() int = c.n

func main() {
    val u = url.URL(Scheme = "https", Host = "example.com")
    Println(u.String())  // https://example.com

    val c = Counter(n = 1)
    Println(c.Peek())    // 1 — Peek only reads, so it runs on a copy
    // c.Bump()          // GALA-E0110: the change would be lost

    var m = Counter(n = 10)
    m.Bump()
    Println(m.n)         // 11
}
```

The copy is shallow. A method that writes through a map, slice or pointer the
value holds (`http.Request.AddCookie` writes into the `Header` map) changes data
the `val` shares.

A value that must not be copied is rejected instead
([GALA-E0053](errors/GALA-E0053.md)): on a copy, `mu.Lock()` would lock nothing
and `sb.WriteString(s)` would be lost. That covers `go vet`'s copylocks set —
any `sync` or `sync/atomic` type (`Mutex`, `WaitGroup`, `Once`, `atomic.Int64`,
…), a type whose pointer has `Lock()`/`Unlock()`, a `noCopy` marker, and any
struct holding one of them — plus `strings.Builder` and `bytes.Buffer`. Hold
such a value in a `var` field or local, or behind a pointer (`&sync.Mutex{}`).

#### Comparison with C++

| C++ Concept | C++ Syntax | GALA Equivalent |
|-------------|------------|-----------------|
| Mutable pointer to mutable data | `T*` | `var ptr *T` |
| Const pointer to mutable data | `T* const` | `val ptr *T` (where target is `var`) |
| Read-only data | `const T`, `const T*` | a `val` of `T`, passed by value |

### Non-null Pointers: `Ptr[T]` and `OptionPtr[T]`

GALA has three pointer types:

| Type | Can be nil | Use |
|------|------------|-----|
| `Ptr[T]` | never | a pointer created and used in GALA code |
| `OptionPtr[T]` | it is empty instead | a pointer that may be absent |
| `*T` | yes | Go interop: what Go functions take and return |

**`Ptr[T]`** is a pointer that is never nil. It is a compile-time marker: the
generated Go spells it `*T`, so a `Ptr[T]` has the fields and methods of what
it points to, can be a method receiver (`func (c Ptr[Counter]) Bump()` is Go's
`func (c *Counter) Bump()`), and passes to Go as a `*T`. `&x` and
`&Struct(...)` are `Ptr[T]` values, so a binding inferred from one is a `Ptr`:

```gala
package main

struct Counter(var N int)

func (c Ptr[Counter]) Bump() {
    c.N = c.N + 1
}

func bumpTwice(c Ptr[Counter]) {
    c.Bump()
    c.Bump()
}

func main() {
    var c = Counter(0)
    val p = &c          // Ptr[Counter]
    bumpTwice(p)
    Println(c.N)        // 2
}
```

A `Ptr[T]` fills a `*T` slot as it is. The other way is checked: `nil`, or a
`*T` that may be nil, never fills a `Ptr[T]`, and a `Ptr` is not compared with
nil ([GALA-E0080](errors/GALA-E0080.md)). A pointer from Go becomes a `Ptr` at
the boundary, once:

- `RequirePtr(p)` returns `p` as a `Ptr[T]` and panics with a GALA message when
  it is nil;
- `OptionPtrOf(p)` returns an `OptionPtr[T]`, empty when `p` is nil.

A `Ptr` has no default value: an uninitialized `var p Ptr[T]`, or a `Ptr` field
left out of a construction, is [GALA-E0075](errors/GALA-E0075.md). A codec
rejects a `Ptr` field like any pointer ([GALA-E0050](errors/GALA-E0050.md)), a
`Ptr` is not shareable across a concurrency boundary, and a typed pattern
cannot test for one (`case p: Ptr[T]`), since Go's type test accepts a nil
`*T`.

Because `&x` is a `Ptr`, a `var` that later takes a pointer from Go, or nil, is
declared with the nullable type:

```gala
package main

struct Node(Value int, var Next *Node)

func main() {
    var tail = Node(Value = 2, Next = nil)
    var head = Node(Value = 1, Next = &tail)
    var current *Node = &head
    for current != nil {
        Println(current.Value)
        current = current.Next
    }
}
```

**Methods on a `Ptr[T]` receiver.** A method declared on `Ptr[T]` is called
only on a value that is never nil: a `T` that can be addressed (a `var`, which
the call reaches as `&x`), a `val` (through an addressed copy, when the
method only reads its receiver; see
[Pointer-Receiver Methods on a `val`](#pointer-receiver-methods-on-a-val)), a `Ptr[T]`, or
`RequirePtr(p)`. Selecting it on a `*T` that may be nil is
[GALA-E0080](errors/GALA-E0080.md), for a call (`p.Bump()`) and a method value
(`p.Bump`) alike, and so are matching such a `*T` through a
[sealed view](#sealed-views) whose `MatchView` has a `Ptr` receiver, and
passing it where an interface is expected when the interface has a method `T`
declares on a `Ptr` receiver, or making it the type argument — written or
inferred — of a type parameter whose constraint has such a method: of a
function (`bumpIt(lookup(true))` for `func bumpIt[B Bumper](b B)`), a method,
or a type (`Holder[*Counter]` for `struct Holder[B Bumper](b B)`), whether it
is inferred from an argument, from the expected type, or from the function
type a reference to the function fills (`each(bumpIt)` where `each` takes a
`func(*Counter)`). A `Ptr[T]` type argument, such as one inferred from `&c`,
is fine. The receiver of a `*T` method is such a pointer too. A method
declared on `*T` can still be called on any `*T`.

```gala
package main

struct Counter(var N int)

func (c Ptr[Counter]) Bump() {
    c.N = c.N + 1
}

func lookup(found bool, c Ptr[Counter]) *Counter {
    if found {
        return c
    }
    return nil
}

func main() {
    var c = Counter(0)
    c.Bump()                            // through &c
    RequirePtr(lookup(true, &c)).Bump() // checked once
    // lookup(true, &c).Bump()          // GALA-E0080: may be nil
    Println(c.N)                        // 2
}
```

The receiver's non-nullness is part of the method's metadata, so it holds for
a method of another package too.

**Entry checks.** Go code can call GALA code with a nil pointer, so where Go
can be the caller a `Ptr` parameter is checked on entry, as Kotlin checks the
parameters of its public functions:

- an exported function or method checks each `Ptr` parameter, and an exported
  method its `Ptr` receiver;
- a lambda with a `Ptr[T]` parameter checks it when it fills a function slot
  whose parameter is a `*T` — a Go callback such as `func(*T)`.

The check panics with the function and parameter (or receiver) name. A call
between GALA functions needs no check, so an unexported function or method has
none.

What the type cannot see: a Go function writing a struct field, reflection,
Go generic code's `var zero T` (`go_interop.New[Ptr[T]]()` among them), a
`Ptr` converted to `any`, a `*T` held as `any` or as an interface without a
`Ptr`-receiver method and then tested for one that has one
(`case b: Bumper`), a function value taking a `Ptr` (a named function, or
a lambda already bound to a `val`) passed where a `func(*T)` is expected, and a
Go call's several results assigned at once (`p, err = goCall()`).

**`OptionPtr[T]`** is an ordinary std struct holding a `*T`: the size of one
pointer, where an `Option[Ptr[T]]` also carries a tag. Its zero value is empty,
so a field of this type left out of a brace literal is empty. Every nil check
is inside it, and what it hands out is a `Ptr[T]`:

| Member | Result |
|--------|--------|
| `OptionPtrOf(p *T)` | empty when `p` is nil |
| `SomePtr(p Ptr[T])` | holds `p` |
| `EmptyOptionPtr[T]()` | empty |
| `IsDefined()`, `IsEmpty()` | `bool` |
| `Get()` | `Ptr[T]`; panics when empty |
| `GetOrElse(other Ptr[T])` | `Ptr[T]` |
| `OrElse(other OptionPtr[T])` | `OptionPtr[T]` |
| `Map(f func(Ptr[T]) U)` | `Option[U]` |
| `FlatMap(f func(Ptr[T]) OptionPtr[U])` | `OptionPtr[U]` |
| `ForEach(f func(Ptr[T]))` | — |
| `ToOption()` | `Option[Ptr[T]]` |
| `MatchView()` | `Option[Ptr[T]]`, its [sealed view](#sealed-views) |

```gala
package main

struct Node(Value int, Next OptionPtr[Node])

func sum(n Ptr[Node]) int = n.Value + n.Next.Map((next) => sum(next)).GetOrElse(0)

func last(n Ptr[Node]) Ptr[Node] = n.Next match {
    case Some(next) => last(next)
    case None()     => n
}

func main() {
    val tail = &Node{Value: 3}
    val head = &Node(1, SomePtr(&Node(2, SomePtr(tail))))
    Println(sum(head))         // 6
    Println(last(head).Value)  // 3
}
```

An `OptionPtr` is matched with `Option`'s variants directly — `case Some(p)`
binds `p` as a `Ptr[T]`, and a match without `case _` must cover `Some` and
`None` — because `MatchView()` gives it the sealed view `Option[Ptr[T]]` (see
[Sealed Views](#sealed-views)).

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
  a literal, is [GALA-E0111](errors/GALA-E0111.md); `&` of a `val` or a `val`
  field is [GALA-E0076](errors/GALA-E0076.md). To lend a value, copy it into a
  `var` first.
- **Receivers.** `func (inout c T) m()` is called as `v.m()` on a `var`, an
  `inout` parameter, a `var` field of one, or a `Ptr[T]`. On anything else it
  is [GALA-E0114](errors/GALA-E0114.md), even when `m` only reads its receiver.
- **In the body.** `c` is a mutable place of type `T`: `c.f` reads a field,
  `c.f = e` writes a `var` field, `c = e` replaces the whole value (even when
  every field of `T` is `val`), and `&c` lends the place on to another `inout`
  parameter. Reading `c` as a whole (`val copy = c`) copies the value.
- **Declarations.** `inout` is allowed on function and method parameters, on
  receivers, on lambda parameters (`(inout b Buffer) => …`), and in function
  types (`func(inout Counter)`), and on interface method specs. An `inout` parameter is neither variadic nor
  defaulted ([GALA-E0111](errors/GALA-E0111.md)). A generic `inout x T` is
  allowed.
- **Go.** `inout x T` is the Go parameter `x *T` and an `inout` receiver a
  pointer receiver, so `bump(&c, 5)` is the Go a programmer writes with a
  `Ptr[Counter]` parameter. A read of `x` as a whole is `*x`, and an exported
  function checks its `inout` parameters for nil on entry, as it does `Ptr`
  parameters. Go code calls an exported `inout` function or method through a
  wrapper that lends the GALA body a copy of each `inout` argument, and GALA
  code calls the body itself ([GO_INTEROP.MD](GO_INTEROP.MD#inout-functions-and-methods)).
- **Interfaces.** An interface may declare a method `inout`
  (`type Stepper interface { inout Step() int }`). A value fills it only when
  its type implements that method with an `inout` receiver; a Go type only
  when its method is on the no-retain allow-list below
  ([GALA-E0116](errors/GALA-E0116.md)). A type argument for a type parameter
  the interface constrains is held to the same rule. An interface value
  received from Go is trusted as it is.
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
  [GALA-E0112](errors/GALA-E0112.md). Disjoint fields of one place may be
  lent together: `both(&p.left, &p.right)`.
- **No escape.** Inside the callee, nothing keeps a reference to the place
  past the call ([GALA-E0113](errors/GALA-E0113.md)). `&c` is only an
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
  place ([GALA-E0115](errors/GALA-E0115.md)): a panic `Try` catches would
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

[OWNERSHIP.MD](OWNERSHIP.MD) is the guide to the feature: runnable examples,
each rule with its fix, Go interop, interfaces, and what hover and `gala doc`
show.

### val vs var with Go Functions

A local `val` holds a Go call's result as the raw Go value, exactly as a `var` does, so it can be passed straight back to Go APIs.

A single name bound to a Go call that returns several results gets one GALA value — `val data = os.ReadFile(path)` is a `Try[[]byte]` (see [Go functions that return several results](#go-functions-that-return-several-results)). A binding of **several names** takes Go's results one by one, as raw Go values:

<!-- doc-check: fragment -->
```gala
import "net/http"
import "io"

val goReq, reqErr = http.NewRequest("GET", url, nil)
if reqErr != nil {
    return Left[ApiError, HttpResponse](NetworkError(Message = reqErr.Error()))
}
goReq.Header.Set("Content-Type", "application/json")  // goReq is a *http.Request

val resp, doErr = http.DefaultClient.Do(goReq)
if doErr != nil {
    return Left[ApiError, HttpResponse](NetworkError(Message = doErr.Error()))
}
val bodyBytes, readErr = io.ReadAll(resp.Body)
```

**When to use `val` vs `var` with Go functions:**

| Scenario | Use | Why |
|----------|-----|-----|
| Go value used or passed back to Go APIs | `val` | Immutable binding, raw Go value |
| Go `(value, error)` return handled in GALA | `val x = call` | `x` is a `Try[T]`: match on it, `.GetOrElse`, `.Map` |
| Go `(value, error)` return passed back to Go | `val v, err = call` | Both values are raw Go types |
| Go struct value whose fields you write | `var` | A field reached through a `val` cannot be written |
| Go value whose pointer-receiver methods must change it | `var` | On a `val`, such a method is GALA-E0110 |

## 13. GALA Packages

GALA supports importing other GALA packages. Since GALA transpiles to Go, a GALA package is essentially a Go package after transpilation. To import a GALA package, you use its Go import path.

### Multi-File Packages

A GALA package can consist of multiple `.gala` files. All files must declare the same package name. Types (structs, sealed types, interfaces) and functions defined in any file are visible to all other files in the package:

```gala
// types.gala
package shapes

struct Point(X int, Y int)

sealed type Shape {
    case Circle(Radius float64)
    case Rect(Width float64, Height float64)
}
```

<!-- doc-check: fragment -->
```gala
// ops.gala
package shapes

import "fmt"

func (p Point) String() string = fmt.Sprintf("(%d, %d)", p.X, p.Y)

func Describe(s Shape) string = s match {
    case Circle(r) => fmt.Sprintf("Circle(%.1f)", r)
    case Rect(w, h) => fmt.Sprintf("Rect(%.0fx%.0f)", w, h)
}
```

In Bazel, the recommended way to generate and maintain the BUILD target is to
run `bazel run //:gazelle`. It discovers all `.gala` files in the package,
groups them by package name, and emits the `gala_library` target (`srcs`,
`importpath`, and `deps`) for you — including mixed GALA+GO packages, in the
same pass. GALA support ships from rules-gala as the `gala_gazelle` Bazel module
and uses the `gala imports` CLI subcommand as its parse-only import helper.

For reference, the generated target looks like:

```python
gala_library(
    name = "shapes",
    srcs = ["shapes/types.gala", "shapes/ops.gala"],
    importpath = "myapp/shapes",
)
```

Cross-file resolution supports: structs (with immutability flags), sealed types (with pattern matching), shorthand struct declarations, generic types, methods, and functions.

### Import Syntax

GALA uses Go-style import declarations. You can import multiple packages in a block or individually.

<!-- doc-check: fragment -->
```gala
import "fmt"
import (
    "math"
    "martianoff/gala/examples/mathlib"
)
```

### Aliases and Dot Imports

You can use aliases to avoid name conflicts or to use a shorter name. Dot imports allow you to access symbols from a package without using the package prefix.

```gala
import m "math"
import . "martianoff/gala/examples/mathlib"

func main() {
    val res = m.Sqrt(16.0)
    val sum = Add(10, 20) // Add is from mathlib via dot import
}
```

> **Note:** If your package mixes `.gala` and `.go` files, dot imports may conflict with type aliases declared in `.go` files. Prefer GALA [type aliases](#type-aliases) over Go type aliases to avoid this. See the [Type Aliases](#type-aliases) section for details.

Two dot-imported packages that export the same name are rejected with [GALA-E0032](errors/GALA-E0032.md); qualify or alias one of them. This is by design for packages that deliberately re-export another's API — `concurrent` is a facade over `go_interop`'s execution-context helpers, so dot-importing both is never meaningful. See [Using `go_interop` in the same file](CONCURRENT.MD#using-go_interop-in-the-same-file).

A few std names are reserved and cannot be redeclared, because the language gives them built-in meaning: `Option`, `Either`, `Try`, `Immutable`, `Tuple`…`Tuple10`, `Traversable`, `Iterable`, `Sendable`, `AsyncCallback`, `Ptr`, `EmbeddedFS`, the companions `Some`, `None`, `Left`, `Right`, `Success`, `Failure`, and helpers such as `Copy` and `Equal`. A `type`, `struct` or top-level function under one of them is an error, and a sealed variant named like a companion draws a warning.

A package-level declaration whose name a dot-imported package also exports is rejected with [GALA-E0066](errors/GALA-E0066.md), because Go forbids it; import that package under a name, or rename the declaration.

A bare name written as a value that std declares as a type and a dot-imported package declares as a function or `val` is ambiguous, and is rejected with [GALA-E0087](errors/GALA-E0087.md): `Void()` beside `import . "example.com/demo/util"`, where `util` declares `func Void()`. Write `util.Void()` through a plain import, or `std.Void` through `import "martianoff/gala/std"`. In a type position (`Try[Void]`) the name is std's type.

### Unused and Blank Imports

Every import a file writes must be used, as in Go. An import that nothing in the file refers to is rejected with [GALA-E0120](errors/GALA-E0120.md). A plain or aliased import is used when its name qualifies something anywhere in the file: a value, a call, a type (`strings.Builder` in a parameter or a type argument), a pattern (`case shapes.Circle(r)`), or an expression inside an interpolated string. A dot import is used when the file writes one of the package's names. Use is read from the source alone: calling a method on a value whose type comes from the package does not use the import, and neither does code GALA generates, since GALA imports what that code needs by itself. The imports GALA adds itself, such as `std`, are never reported. Dependencies are not checked yet: the rule applies to the packages of the module being built, and a dependency module's unused import is dropped from the generated Go as before, without running its package's initialization.

To import a package only for its initialization, write a blank import. The package's package-level `val`s and `var`s are initialized before `main` runs, though the file names nothing from it:

```gala
import _ "example.com/app/plugins"
```

### Using Symbols from Other Packages

Types and functions from other packages are accessed using the package name (or alias) followed by a dot.

#### Generic Methods and Standalone Functions

GALA methods on generic structs are transpiled to standalone functions in Go (named `Struct_Method`). When calling these from another package, the transpiler handles the name resolution automatically. You can use the method call syntax, and it will be correctly transpiled.

```gala
package main

import (
    "fmt"
    "martianoff/gala/examples/lib"
)

func main() {
    val w = lib.Wrapper[int](V = 10)
    val w2 = w.Map((x int) => x + 1)
    fmt.Println(w2.V)
}
```

### Package Visibility

GALA controls visibility at two levels.

**Identifier level** — casing, as in Go. A `PascalCase` type, function, field or method is exported from its package; a `camelCase` one is not. This is per-package: everything in a package sees everything else in that package, regardless of casing.

**Package level** — `internal` directories. A package that lives under a directory named `internal` is importable only from within the tree rooted at that directory's parent:

```
mylib/
  gala.mod                     module example.com/mylib
  mylib.gala                   package mylib          — public
  internal/
    detail/detail.gala         package detail         — private to example.com/mylib
  sub/
    sub.gala                   package sub            — public
    internal/
      deep/deep.gala           package deep           — private to example.com/mylib/sub
```

The rule is Go's, applied to GALA import paths: `a/b/c/internal/d` is importable only from the tree rooted at `a/b/c`. Concretely, for the layout above:

| Importer | `.../mylib/internal/detail` | `.../mylib/sub/internal/deep` |
|---|---|---|
| `example.com/mylib` | ✅ | ❌ — not under `sub/` |
| `example.com/mylib/sub` | ✅ | ✅ |
| `example.com/mylib/sub/other` | ✅ | ✅ |
| another module | ❌ | ❌ |

Only whole path elements count — a directory named `internalize` is an ordinary public package.

This lets a library share code across its own packages without adding it to the API it has to keep supporting. Consumers of `example.com/mylib` can call whatever `mylib` exports; they cannot reach `internal/detail`, so it can be renamed, resplit or deleted without breaking them.

A forbidden import is rejected at the `import` line with [GALA-E0041](errors/GALA-E0041.md):

```
error[GALA-E0041]: package "example.com/mylib/sub/internal/deep" is internal to
"example.com/mylib/sub" and cannot be imported from "example.com/mylib"
  --> main.gala:3:8
  |
3 | import "example.com/mylib/sub/internal/deep"
  |        ^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^^ internal packages are private to their parent tree
```

There is no exemption for the standard library: `martianoff/gala/*` packages resolve through the same mechanism as any other GALA library and obey the same rule.

To make an internal package public, move it out of the `internal` directory. Because visibility is directory layout, this changes the package's import path — so the decision to publish a package is worth making deliberately, and reversing it is a breaking change for anyone who has started importing it.

> **When to reach for it.** `internal` earns its keep when you ship a library to consumers you do not control and want a small supported surface. For an application or a single-binary project, the whole module is already private to you, and an `internal` tree mostly adds a directory level. Use it where there is a real API boundary to defend, not as a default layout.

### Creating GALA Libraries

A GALA library is a reusable package that other GALA (or Go) projects can depend on.

#### Directory Structure

```
mylib/
  math_utils.gala     # package mathutils
  geom_utils.gala     # package mathutils (same package)
  BUILD.bazel
```

Each `.gala` file must declare the same package name. The package name does not need to match the directory name, but it is conventional.

#### Bazel Setup

Run `bazel run //:gazelle` to generate and maintain the `BUILD.bazel`. It emits
the `gala_library` target for the package; set the `# gazelle:gala_prefix`
directive to your module's import prefix so the generated `importpath` and
`deps` resolve correctly. GALA support is provided by the `gala_gazelle` Bazel
module from rules-gala, which uses the `gala imports` CLI subcommand as a
parse-only import helper. The directive reference (`gala_prefix`, `gala_helper`,
`gala_stdlib_prefix`, `gala_stdlib_repo`, `gala_implicit_dep`) lives in
rules-gala's `gazelle/README.md`.

For reference, the generated `gala_library` rule looks like:

```python
gala_library(
    name = "mathutils",
    srcs = ["math_utils.gala", "geom_utils.gala"],
    importpath = "github.com/user/project/mathutils",
    visibility = ["//visibility:public"],
)
```

- `importpath` — the Go import path consumers will use
- `visibility` — set to `["//visibility:public"]` to allow use from other packages

#### Consuming a Library

Add the import to your GALA source and re-run `bazel run //:gazelle`; it resolves
the import to the right target and adds it to `deps`. For reference, the
generated consumer target looks like:

```python
gala_binary(
    name = "app",
    srcs = ["main.gala"],
    deps = ["//mathutils"],
)
```

Then import it in GALA:

```gala
package main

import "github.com/user/project/mathutils"

func main() {
    Println(mathutils.Add(1, 2))
}
```

## 14. Embedding Files

GALA provides a native `embed val` declaration for embedding files into the compiled binary at compile time. This is GALA's alternative to Go's `//go:embed` directive, offering a type-safe, keyword-driven syntax.

### String Embed

Embed a single file as a `string`:

```gala
embed val readme = "README.md"
embed val config string = "config.json"
```

### EmbeddedFS

For directories, globs, or multiple patterns, use `EmbeddedFS` — a GALA wrapper around Go's `embed.FS` with a functional API:

```gala
embed val static EmbeddedFS = "static/*"
embed val assets EmbeddedFS = "templates/*.html", "static/*.css"
```

`EmbeddedFS` is defined in `std` and available without explicit import. Methods:

| Method | Signature | Description |
|--------|-----------|-------------|
| `ReadString` | `(path string) Try[string]` | Read file as string, returns `Try` |
| `ReadBytes` | `(path string) ([]byte, error)` | Read file as raw bytes (Go interop) |

Example usage:

```gala
embed val templates EmbeddedFS = "templates/*"

func loadTemplate(name string) string {
    val result = templates.ReadString(s"templates/$name")
    return result match {
        case Success(content) => content
        case Failure(err) => s"Error: $err"
    }
}
```

### Type Inference

| Pattern | Inferred Type |
|---------|---------------|
| Single file path (no glob) | `string` |
| Glob pattern (`*`, `?`) | `EmbeddedFS` |
| Multiple patterns | `EmbeddedFS` |

```gala
embed val readme = "README.md"          // string (single file)
embed val static = "static/*"           // EmbeddedFS (glob)
embed val all = "a/*", "b/*"            // EmbeddedFS (multiple patterns)
embed val icon EmbeddedFS = "icon.png"  // EmbeddedFS (explicit)
```

### Bazel Integration

In `BUILD.bazel`, pass embedded files via `embedsrcs`:

```bzl
gala_binary(
    name = "server",
    srcs = ["main.gala"],
    embedsrcs = glob(["templates/**", "static/**"]),
)
```

### Rules

- A `//go:embed` line in a GALA file is [GALA-E0119](errors/GALA-E0119.md); `embed val` is the only way to embed
- `embed val` is **top-level only** — cannot be used inside functions
- Embedded variables are **immutable** — cannot be reassigned
- The `embed` import is auto-injected by the transpiler (no explicit `import "embed"` needed)
- `EmbeddedFS` is in `std` — available everywhere without import

## 15. Testing

GALA provides a comprehensive test framework with 22 assertions, panic recovery, timing, table-driven test support, and benchmarking. Tests are collocated with source code and use familiar patterns.

### Test File Convention

Test files use the `_test.gala` suffix and are placed alongside source files:

```
mypackage/
  mycode.gala
  mycode_test.gala    # Test file (same package as source)
```

### Writing Tests

Test functions must:
- Declare the **same package** as their sibling `.gala` files in the directory (see *Package rule* below)
- Start with `Test` prefix (e.g., `TestAddition`)
- Take a single parameter of type `T` and return `T`
- Return the modified test context after assertions

#### Package rule

GALA enforces the same one-package-per-directory rule as Go. Every `.gala` file in a directory — including `_test.gala` files — must declare the same package. Mixing packages (for example, a `_test.gala` file declaring `package main` next to library files declaring `package mypackage`) is rejected with [GALA-E0010](errors/GALA-E0010.md), and the resulting Go output would not compile either.

This means there is exactly one valid in-directory test pattern: the **internal test**, where the test file declares the same package as the library it tests. Internal tests have full access to unexported identifiers, which is the same trade-off Go makes.

#### Internal Tests (Library Packages)

Internal tests use the same package as the library, allowing access to unexported identifiers:

<!-- doc-check: fragment -->
```gala
package mypackage

import (
    . "martianoff/gala/test"
)

func TestInternalLogic(t T) T {
    // Can access unexported fields, functions, and types
    val result = internalHelper(42)
    return Eq(t, result, 84)
}
```

#### Standalone Tests (Separate Directory)

A standalone test program is a `package main` GALA file that imports the modules under test by their public API. Place it in its **own directory** (no library sources alongside it), so the package rule above is satisfied:

```
mymodule/
  mypackage/
    code.gala            # package mypackage
    code_test.gala       # package mypackage  (internal test)
  smoke_tests/
    smoke_test.gala      # package main       (standalone test, own directory)
```

```gala
// smoke_tests/smoke_test.gala
package main

import (
    . "martianoff/gala/test"
    . "mymodule/mypackage"
)

func TestAddition(t T) T {
    val x = 1 + 1
    return Eq(t, x, 2)
}
```

> **Migration note:** earlier versions of this guide showed `package main` test files living next to library sources. That layout was always invalid (it violates the per-directory package rule) and broke `gala test`; switch any such files to the internal pattern by renaming `package main` to the library's package name and dropping the now-redundant self-import.

### Panic Recovery

The test runner automatically recovers from panics in test functions and subtests. A panicking test is reported as failed with the panic message, but the runner continues executing remaining tests:

```
=== RUN   TestPanicking
    ERROR: PANIC: something went wrong
--- FAIL: TestPanicking (0.000s)
=== RUN   TestNextTest
--- PASS: TestNextTest (0.000s)
```

### Timing

Test output includes elapsed time for each test:
```
--- PASS: TestFast (0.001s)
--- FAIL: TestSlow (1.234s)
```

### Assertions

All assertions are free functions that return `T` for functional composition. Chain assertions by passing the result of one to the next:

```gala
func TestChained(t T) T {
    var t1 = Eq(t, 1 + 1, 2)
    var t2 = IsTrue(t1, true)
    return Contains(t2, "hello world", "hello")
}
```

#### Equality (5)

| Assertion | Description |
|-----------|-------------|
| `Eq(t, actual, expected)` | Deep equality via `std.Equal` |
| `NotEq(t, actual, expected)` | Not equal |
| `EqMsg(t, actual, expected, msg)` | Eq with custom message |
| `IsNil(t, value)` | Checks `value == nil` |
| `NotNil(t, value)` | Checks `value != nil` |

#### Boolean (2)

| Assertion | Description |
|-----------|-------------|
| `IsTrue(t, condition)` | Asserts true |
| `IsFalse(t, condition)` | Asserts false |

#### Comparison (4)

| Assertion | Description |
|-----------|-------------|
| `Greater(t, a, b)` | `a > b` via `std.CompareValues` |
| `GreaterOrEq(t, a, b)` | `a >= b` |
| `Less(t, a, b)` | `a < b` |
| `LessOrEq(t, a, b)` | `a <= b` |

```gala
func TestComparisons(t T) T {
    var t1 = Greater(t, 10, 5)
    var t2 = LessOrEq(t1, 5, 5)
    return Less(t2, "a", "b")
}
```

#### String (4)

| Assertion | Description |
|-----------|-------------|
| `Contains(t, haystack, needle)` | String contains substring |
| `NotContains(t, haystack, needle)` | String does not contain substring |
| `HasPrefix(t, s, prefix)` | String starts with prefix |
| `HasSuffix(t, s, suffix)` | String ends with suffix |

```gala
func TestStrings(t T) T {
    var t1 = Contains(t, "hello world", "world")
    return HasPrefix(t1, "hello world", "hello")
}
```

#### Option/Try (4)

| Assertion | Description |
|-----------|-------------|
| `IsSome(t, opt)` | Asserts Option is Some |
| `IsNone(t, opt)` | Asserts Option is None |
| `IsSuccess(t, try)` | Asserts Try is Success |
| `IsFailure(t, try)` | Asserts Try is Failure |

```gala
func TestOption(t T) T {
    var t1 = IsSome(t, Some(42))
    return IsNone(t1, None[int]())
}
```

#### Panic (2)

| Assertion | Description |
|-----------|-------------|
| `Panics(t, f)` | Asserts `f()` panics |
| `NotPanics(t, f)` | Asserts `f()` does not panic |

```gala
func doPanic() { go_builtins.Panic("boom") }

func TestPanics(t T) T = Panics(t, doPanic)
```

#### Utility (1)

| Assertion | Description |
|-----------|-------------|
| `Fail(t, msg)` | Unconditional fail with message |

### Subtests

Use `t.Run()` to create subtests for better organization:

```gala
func TestMath(t T) T {
    var t1 = t.Run("addition", (sub T) => Eq(sub, 1 + 1, 2))
    return t1.Run("multiplication", (sub T) => Eq(sub, 2 * 3, 6))
}
```

### Table-Driven Tests

Use `Case[In, Out]` and `RunCases` for structured table-driven tests. Each case runs as a subtest with its own pass/fail reporting:

```gala
func TestDouble(t T) T {
    return RunCases[int, int](t,
        (sub T, input int, expected int) => Eq(sub, input * 2, expected),
        Case[int, int](Name = "zero", Input = 0, Expected = 0),
        Case[int, int](Name = "positive", Input = 5, Expected = 10),
        Case[int, int](Name = "negative", Input = -3, Expected = -6),
    )
}
```

Output:
```
=== RUN   TestDouble/zero
--- PASS: TestDouble/zero (0.000s)
=== RUN   TestDouble/positive
--- PASS: TestDouble/positive (0.000s)
=== RUN   TestDouble/negative
--- PASS: TestDouble/negative (0.000s)
--- PASS: TestDouble (0.000s)
```

### Benchmarking

GALA provides auto-calibrating benchmarks similar to Go's `testing.B`:

```gala
package main

import (
    . "martianoff/gala/test"
)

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

The benchmark runner auto-calibrates by doubling `N` until the elapsed time reaches 1 second, then reports ns/op:

```
=== STARTING BENCHMARKS ===
BenchmarkAdd                               1073741824              1 ns/op
=== BENCHMARKS DONE ===
```

### Test Context Methods

The `T` test context provides methods:
- `t.Run(name, func(T) T) T` - Run a subtest (with panic recovery)
- `t.Log(msg)` - Log a message
- `t.Error(msg) T` - Log error and mark test as failed
- `t.Fatal(msg)` - Log error and stop test execution (panics)
- `t.Fail() T` - Mark test as failed
- `t.Skip() T` - Skip the test
- `t.Name() string` - Get the test name
- `t.Failed() bool` - Check if test has failed
- `t.Skipped() bool` - Check if test was skipped

### BUILD.bazel Configuration

The recommended way to generate and maintain these `gala_test` targets is to run
`bazel run //:gazelle`, which discovers `*_test.gala` files and emits the
appropriate target (including for mixed GALA+GO packages) in one pass. The blocks
below show the rules it produces for reference and for cases you tune by hand.

#### Internal Tests (same package)

For tests collocated with the library — the standard pattern — use `pkg` to match the library package name and `lib_srcs` to include the library source files:

```python
load("@rules_gala//gala:defs.bzl", "gala_test")

_SRCS = glob(["*.gala"], exclude = ["*_test.gala"])

gala_test(
    name = "mypackage_test",
    srcs = glob(["*_test.gala"]),
    pkg = "mypackage",
    lib_srcs = _SRCS,
    deps = ["@gala//collection_immutable", "@gala//concurrent"],
)
```

The macro uses `go_test` with `embed` for internal tests, properly handling the package compilation that `go_binary` cannot support. Add any GALA stdlib packages your library imports to `deps` — the macro auto-adds `@gala//test` and `@gala//std`.

#### Standalone Tests (package main, separate directory)

For a `package main` test program that lives in its own directory and imports the library by its public path, omit `pkg` (it defaults to `"main"`):

```python
load("@rules_gala//gala:defs.bzl", "gala_test")

gala_test(
    name = "smoke_test",
    srcs = ["smoke_test.gala"],
    deps = ["//mypackage"],
)
```

Do not use this pattern for a `_test.gala` file that lives next to library sources — Bazel will still build it, but `gala test`, `go test`, and the GALA semantic checker all reject the mixed-package layout. See the *Package rule* note above.

#### Output Comparison Tests

For tests that compare program output against expected files, use `gala_exec_test`:

```python
load("@rules_gala//gala:defs.bzl", "gala_exec_test")

gala_exec_test(
    name = "output_test",
    src = "output_test.gala",
    expected = "output_test.out",
)
```

### Running Tests

#### Using `gala test` (recommended)

The `gala test` command automatically discovers `_test.gala` files, transpiles them, discovers `TestXxx` functions, generates a test runner, and executes tests — no manual wrappers or Bazel configuration needed.

```bash
gala test                     # Test current directory
gala test ./myproject         # Test specific directory
gala test -v                  # Verbose output
gala test --junit report.xml  # Also write a JUnit XML report for CI
```

Every run ends with a summary of the passed, failed and skipped tests per package, followed by each failure and its reason. `--junit` writes the same results as JUnit XML; see [gala test](DEPENDENCY_MANAGEMENT.MD#gala-test) for the report format and a GitHub Actions example.

`gala test` handles both project types:
- **`package main` projects** (e.g. a single-binary CLI): source and test files are compiled together as `package main`.
- **Library packages and multi-package projects**: each directory's source and test files are compiled together in the **same package**, enabling internal tests that can access unexported identifiers. Under the hood, `gala test` generates a `_test.go` harness with `TestMain` per package and runs tests via `go test ./...`.

Test files must follow the *Package rule*: every `.gala` file in a directory declares the same package name. A `_test.gala` file declaring `package main` while its siblings declare a library package will be rejected with [GALA-E0010](errors/GALA-E0010.md). Standalone `package main` test programs belong in their own directory.

#### Using Bazel

For Bazel-based projects, use the `gala_test` and `gala_exec_test` macros (see [BUILD.bazel Configuration](#buildbazel-configuration) above).

##### Prerequisites

- **Bazel** (via [Bazelisk](https://github.com/bazelbuild/bazelisk)): manages Bazel versions automatically
- **Go SDK**: required for Go type inference (resolving function return types, struct fields, and method signatures from Go packages). Ensure `go` is on PATH or set the `GOROOT` environment variable.

##### Commands

Build the entire project:
```bash
bazel build //...
```

Run all tests:
```bash
bazel test //...
```

Run with verbose output (shows error details on failure):
```bash
bazel test //... --test_output=errors --verbose_failures
```

Run a specific test:
```bash
bazel test //mypackage:mycode_test
```

Run a specific example:
```bash
bazel test //examples:match_type_inference
```

#### Bazel Configuration

Transpilation genrules in `gala.bzl` use `tags = ["no-sandbox"]` to allow the transpiler filesystem access to the Go SDK for type inference via `go/importer`.

The transpiler needs `GOROOT` to find the Go SDK. Pass it explicitly when invoking Bazel:

```bash
GOROOT_PATH=$(go env GOROOT)
bazel build //... --action_env=GOROOT="$GOROOT_PATH" --action_env=PATH
```

> **Note**: The `.bazelrc` includes `build --action_env=GOROOT` which passes through the shell's GOROOT. This works when GOROOT is already set, but some environments (e.g., GitHub Actions `setup-go`) don't export it. Using `go env GOROOT` inline is always reliable. See [Go Type Inference Setup](#go-type-inference-setup-linuxci) for CI-specific guidance.

If the Go SDK is not found, transpilation still succeeds but Go type inference is disabled — a warning is printed to stderr. This only affects type resolution for Go stdlib and third-party packages; GALA's own type system works without it.

## 16. Best Practices

> **Quick reference:** [GALA_BEST_PRACTICES.MD](GALA_BEST_PRACTICES.MD) — the same rules in scannable form, with anchors back into this document.

### Immutability
- **Prefer `val` over `var`** - Use mutable variables only when necessary (accumulators, loop counters)
- **Use `Copy()` for updates** - Instead of mutating, create modified copies: `person.Copy(age = 31)`

### Optional Values in Immutable Fields
Use `Option[T]` instead of nil for fields that may have no value. This follows the Scala idiom where null is avoided entirely.

```gala
// BAD: Using nil with mutable field
type Node[T any] struct {
    value T
    var next func() Node[T]  // mutable just to allow nil
}
val end = Node[int](value = 0, next = nil)
```

```gala
// GOOD: Using Option with immutable field
type Node[T any] struct {
    value T
    next func() Option[Node[T]]  // immutable, returns None at end
}
val end = Node[int](value = 0, next = () => None[Node[int]]())
```

**Why this matters:**
- `val` (immutable) means "this value never changes" - it says nothing about whether the value can represent "nothing"
- `Option[T]` explicitly models "may or may not have a value" in the type system
- Avoids the billion-dollar mistake of null pointer errors
- Enables pattern matching: `case Some(node) =>` vs `case None =>`

**Common patterns:**
| Use Case | Pattern |
|----------|---------|
| Optional field | `val data Option[T]` |
| Lazy computation that may fail | `val compute func() Option[T]` |
| Optional callback | `val callback Option[func(T)]` |
| Linked list termination | `next func() Option[Node[T]]` |

### Functional Patterns
- **Use FoldLeft for accumulation** - Replace `var acc; for { acc = f(acc, x) }` with `FoldLeft(init, f)`. The accumulator type is inferred from the initial value
- **Keep loops for short-circuit ops** - `Exists`, `ForAll`, `Find`, `Contains` benefit from early exit
- **Chain operations** - `list.Filter((x) => x > 0).Map((x) => x * 2)` is clearer than nested loops

### Lambda Syntax

<!-- doc-check: fragment -->
```gala
// Prefer implicit parameter types — the compiler infers them from context
list.Map((x) => x * 2)
list.Filter((x) => x > 0)
list.FoldLeft(0, (acc, x) => acc + x)
str.Exists((r) => r == 'a')

// Multiple statements - use block body with explicit return
list.Map((x) => {
    val doubled = x * 2
    return doubled + 1
})

// Explicit types only when inference is unavailable
val f = (x int) => x * 2
```

### Sealed Types
- **Prefer `sealed type` for fixed variant sets** - When a type has a known, closed set of variants, use sealed types instead of interfaces or manual discriminator fields. The standard library uses sealed types for `Option[T]`, `Either[A, B]`, and `Try[T]`
- **Exhaustive matching** - Match expressions covering all variants of a sealed type don't need `case _ =>`. The transpiler verifies exhaustiveness and reports missing variants
- **Use sealed types instead of iota enums** - `sealed type Color { case Red() case Green() case Blue() }` instead of `const ( Red = iota; Green; Blue )`

<!-- doc-check: fragment -->
```gala
// BAD: Manual discriminator with iota
type Shape struct {
    kind int
    var radius float64
    var width float64
    var height float64
}

// GOOD: Sealed type with exhaustive matching
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
    case Point()
}


val desc = shape match {
    case Circle(r) => f"radius=$r%.2f"
    case Rectangle(w, h) => s"${w}x${h}"
    case Point() => "point"
}
```

### Pattern Matching
- **Prefer `match` over if-else chains** for type/value dispatch
- **Use extractors** - `case Some(x) =>` not `if opt.IsDefined() { x := opt.Get() }`
- **Add guards for conditions** - `case n: int if n > 0 =>` not nested if inside case

### Type Inference
- **Omit type parameters when inferrable** - `Some(42)` not `Some[int](42)`, `ListOf(1, 2, 3)` not `ListOf[int](1, 2, 3)`
- **Omit lambda parameter types when inferrable** - `(x) => x * 2` not `(x int) => x * 2` when passed to a method with known parameter types
- **Omit variable types** - `val x = 42` not `val x int = 42`
- **Omit method type params** - `list.Map((x) => x * 2)` not `list.Map[int]((x int) => x * 2)`

### If-Expressions
- **Prefer if-expressions over var+mutation** - `val x = if (cond) a else b` instead of `var x = a; if (cond) { x = b }`
- **Block branches for complex logic** - `val url = if (q != "") { val e = encode(q); s"$base?$e" } else { base }` — last expression in each block is the result
- **Simple form for one-liners** - `val status = if (score > 50) "pass" else "fail"` — no braces needed

### Multi-Line Formatting
- **Use trailing commas** for multi-line parameter lists — `func f(\n    a string,\n    b int,\n) T`
- **Break long lines** (>100 chars) into multi-line with trailing commas for readability
- **Applies to functions, structs, and sealed type case fields**

### String Formatting
- **Prefer `s"..."` over `fmt.Sprintf`** - `s"Hello $name"` not `fmt.Sprintf("Hello %s", name)`. Format verbs are auto-inferred from types
- **Use `f"..."` for explicit format control** - `f"$price%.2f"` when you need specific formatting like padding or precision
- **Escaped quotes in `${...}`** - `s"${r.CtxGet(\"key\").GetOrElse(\"default\")}"` works — the interpolation parser handles escaped quotes inside expression blocks
- **Use `Println`/`Print`** - No `import "fmt"` needed for `Println(...)` and `Print(...)`
- **Only import `fmt` for specialized functions** - `fmt.Errorf`, `fmt.Fprintf`, `fmt.Stringer` still require the import

### Type Conversions
- **Use `go_interop` for byte/rune conversion** - `ToBytes("str")`, `ToString(bytes)`, `ToRunes("str")` instead of Go's `[]byte("str")` which is not supported in GALA syntax
- **FoldLeft/FoldRight — omit accumulator type** - `list.FoldLeft(0, (acc, x) => acc + x)` not `list.FoldLeft[int](0, (acc int, x int) => acc + x)`. The accumulator type is inferred from the zero value
- **Non-generic wrapper methods — omit types too** - `str.Filter((r) => r == 'a')` not `str.Filter((r rune) => r == 'a')`. Lambda params are inferred from concrete method signatures
- **Explicit types only when needed** - `None[int]()`, `Left[string, int]()`, empty collections, standalone lambdas not passed to a typed method, or ambiguous contexts
```gala
// Good - types inferred everywhere
val list = ListOf(1, 2, 3)
val doubled = list.Map((x) => x * 2)
val sum = list.FoldLeft(0, (acc, x) => acc + x)
val opt = Some("hello")
val length = opt.Map((s) => s.Size())
val s = S("hello")
val upper = s.Exists((r) => r >= 'A' && r <= 'Z')

// Explicit types needed - no value to infer from
val empty = None[int]()
val fallback = Left[string, int]("error")
val f = (x int) => x * 2  // standalone lambda, no method context
```

### Library API Design

When designing library APIs, use concrete function types so that callers benefit from lambda parameter type inference:

<!-- doc-check: fragment -->
```gala
// GOOD: Concrete param types — callers can write (req) => ...
type Handler func(Request) Response

func GET(path string, handler Handler) { ... }

// Usage — param type inferred from Handler
GET("/", (req) => Ok("hello"))
GET("/users", (req) => JsonResponse(getUsers()))
```

<!-- doc-check: fragment -->
```gala
// BAD: 'any' params — callers must annotate lambda types
func GET(path string, handler func(any) any) { ... }

// Usage — explicit types required
GET("/", (req Request) => Ok("hello"))
```

Prefer function types with concrete types (not `any`) so that callers can omit type annotations on lambda parameters.

### Tuple Syntax
- **Prefer parenthesis syntax** - `(1, "hello")` not `Tuple[int, string](V1 = 1, V2 = "hello")`
- **Use for map entries** - `HashMapOf[K, V](("a", 1), ("b", 2))`
- **Unpack with pattern matching** - `case (a, b) =>` or `val (x, y) = tuple`

### Collections
- **Prefer GALA collections over Go slices** - Use `Array` or `List` from `collection_immutable` instead of Go `[]T` slices. GALA collections provide Map, Filter, FoldLeft, ForEach, ZipWithIndex, and other functional operations that Go slices lack
- **Use `go_interop` slices only for Go interop** - `SliceOf`, `SliceEmpty`, etc. live in the `go_interop` package and create Go `[]T` slices. Use them only when passing data to Go libraries or as variadic arguments
- **Convert between types** - Use `.ToGoSlice()` to convert GALA collections to Go slices, and `ArrayFromSlice()`/`ListFromSlice()` to go the other direction

| Operation | GALA Collections (preferred) | Go Slices (interop only) |
|-----------|------------------------------|--------------------------|
| Create | `ArrayOf(1,2,3)` / `ListOf(1,2,3)` | `SliceOf(1,2,3)` (from `go_interop`) |
| Tabulate | `ArrayTabulate(n, (i) => f(i))` | Manual `for` loop |
| Fill | `ArrayFill(n, value)` | Manual `for` loop |
| Empty | `EmptyArray[int]()` / `EmptyList[int]()` | `SliceEmpty[int]()` (from `go_interop`) |
| Transform | `arr.Map(f)`, `arr.Filter(p)` | Not available on `[]T` |
| Accumulate | `arr.FoldLeft(init, f)` | Manual `for` loop |
| Join | `arr.MkString(", ")` | Manual `for` loop |
| Iterate | `arr.ForEach(f)` | `for _, x := range slice` |
| Size | `arr.Size()` | `len(slice)` |
| Access | `arr.Get(i)` / `arr.GetOption(i)` | `slice[i]` (may panic) |

```gala
// GOOD: GALA collections with functional API
import . "martianoff/gala/collection_immutable"

val nums = ArrayOf(1, 2, 3, 4, 5)
val evens = nums.Filter((x) => x % 2 == 0)
val sum = nums.FoldLeft(0, (acc, x) => acc + x)

// AVOID: Go slices without functional API
import . "martianoff/gala/go_interop"

val nums = SliceOf(1, 2, 3, 4, 5)  // No .Map(), .Filter(), etc.
```

### Error Handling
- **Use `Option[T]`** for nullable values
- **Use `Try[T]`** for operations that may fail
- **Use `Either[E, T]`** when error type matters
- **Chain with `FlatMap`** for railway-oriented programming

### Naming
- **PascalCase** for types, exported functions/fields
- **camelCase** for local variables, unexported fields
- **Short lambda params** - `(x) => x * 2` in simple lambdas, descriptive names for complex ones

### Performance
- **Prefer `Array` over `List`** for random access (O(log32 n) vs O(n))
- **Prefer `List` for prepend-heavy** workloads (O(1) vs O(n))
- **Use `arrayBuilder`** when building arrays incrementally

## 17. Dependency Management

GALA provides a module system similar to Go modules for managing external dependencies.

### gala.mod vs go.mod

GALA projects use `gala.mod` instead of `go.mod` directly:

| Aspect | `gala.mod` | `go.mod` |
|--------|-----------|----------|
| Purpose | Declare GALA and Go dependencies together | Go-only dependency management |
| When to use | All GALA projects (recommended) | Pure Go projects or advanced overrides |
| Generates | `gala.sum`, and a clean `go.mod` automatically | N/A |

**Always prefer `gala.mod`** for GALA projects. It tracks which dependencies are GALA libraries vs plain Go libraries, and ensures `gala mod tidy` keeps everything in sync.

The workflow is: edit `gala.mod` (or use `gala mod add`) -> run `gala mod tidy` -> build with `gala build` or `bazel build`.

`gala mod tidy` generates a portable `go.mod` containing only pure Go dependencies. GALA stdlib dependencies (`martianoff/gala/std`, `collection_immutable`, etc.) are resolved automatically by `gala build` or by Bazel's bzlmod extension — they do not appear in `go.mod`.

> **Warning:** Do not run `go mod tidy` directly — it will remove dependencies that are only referenced by `.gala` files. Always use `gala mod tidy` instead.

### Quick Start

```bash
# Initialize a new module
gala mod init github.com/user/project

# Add a GALA dependency
gala mod add github.com/example/utils@v1.2.3

# Add a Go dependency
gala mod add github.com/google/uuid@v1.6.0 --go
```

### gala.mod File

The `gala.mod` file declares your module's dependencies:

```
module github.com/user/project

gala 1.0

require (
    github.com/example/utils v1.2.3
    github.com/google/uuid   v1.6.0 // go
)

replace github.com/example/utils => ../local-utils
```

### CLI Commands

| Command | Description |
|---------|-------------|
| `gala mod init` | Initialize a new gala.mod file |
| `gala mod add` | Add a dependency |
| `gala mod remove` | Remove a dependency |
| `gala mod update` | Update dependencies |
| `gala mod tidy` | Sync gala.mod with imports |
| `gala mod graph` | Print dependency tree |
| `gala mod verify` | Verify gala.sum hashes |

### Bazel Integration

Load dependencies from `gala.mod` in your WORKSPACE:

```python
load("@rules_gala//gala:repositories.bzl", "gala_dependencies")
gala_dependencies()
```

Then run `bazel run //:gazelle` to generate the BUILD targets and wire up `deps`
from the imports in your GALA sources. For reference, a generated target looks
like:

```python
gala_library(
    name = "mylib",
    src = "mylib.gala",
    importpath = "github.com/user/project/mylib",
    deps = ["@com_github_example_utils//:utils"],
)
```

For comprehensive documentation, see [DEPENDENCY_MANAGEMENT.MD](DEPENDENCY_MANAGEMENT.MD).

### Third-Party Go Dependencies

To add a third-party Go library (e.g., `github.com/google/uuid`):

```bash
# Add the dependency via gala CLI (handles gala.mod + go.mod + go.sum)
gala mod add github.com/google/uuid@v1.6.0 --go

# Sync all dependency files
gala mod tidy
```

Then in your Bazel config:
- `MODULE.bazel`: Add `use_repo(go_deps, "com_github_google_uuid")`
- `BUILD.bazel`: Add `@com_github_google_uuid//:uuid` to `deps`

Import in `.gala` files as you would in Go:
<!-- doc-check: fragment -->
```gala
import "github.com/google/uuid"
```

> **Warning:** Always use `gala mod tidy` instead of `go mod tidy`. The Go tool removes
> dependencies that are only referenced by `.gala` files (not direct `.go` source),
> which will break your build.

---

## 18. Further Reading

- [Why GALA?](WHY_GALA.MD) - The feature-by-feature case for GALA, with side-by-side Go comparisons.
- [Design and Tradeoffs](DESIGN.MD) - Why GALA is built the way it is, and what each decision costs.
- [Examples](EXAMPLES.MD) - More examples of GALA code.
- [Ownership](OWNERSHIP.MD) - `inout` parameters: lending a place for one call, the rules the compiler checks, and Go interop.
- [Dependency Injection](DEPENDENCY_INJECTION.MD) - Explicit wiring: interfaces as ports, constructor parameters, a composition root, and fakes built with interface literals.
- [Concurrent](CONCURRENT.MD) - Future, Promise, and ExecutionContext for async programming.
- [Subprocess](SUBPROCESS.MD) - Spawn and drive external child processes with a goroutine-safe `Process` handle.
- [Stream](STREAM.MD) - Lazy, potentially infinite sequences.
- [Strings](STRINGS.MD) - Free functions over `string`, the immutable `Str` wrapper, and `StringBuilder` — all in one package.
- [Time Utils](TIME_UTILS.MD) - Duration, Instant and TimeOfDay types for immutable time handling.
- [Immutable Collections](IMMUTABLE_COLLECTIONS.MD) - Array, List, HashMap, HashSet, TreeSet.
- [Mutable Collections](MUTABLE_COLLECTIONS.MD) - Mutable collection types.
- [`bind` / `also` notation](BIND_NOTATION.MD) - Monadic binding notation: flat, named, in-scope bindings over `Try`/`Option`/`Either`/`Future`/`Validated` — and any user-defined monad — that lower to `FlatMap`/`Zip`, with an applicative independence axis (`also`). OCaml `let*`/`and*` semantics without the `*`.

## 19. Documentation Comments

A `//` comment run directly above a declaration documents it. There is no
separate doc syntax — no `///`, no `/** */` — because GALA transpiles to Go and
follows Go's convention exactly.

```gala
// GetOrElse returns the option's value if the option is Some, otherwise
// returns defaultValue. The argument is evaluated before the call either way.
// defaultValue: the default value to return if the option is empty.
func (o Option[T]) GetOrElse(defaultValue T) T {
    if o.isSome() {
        return o.Value
    }
    return defaultValue
}
```

### What counts as documentation

- The run must sit **directly above** the declaration. A blank line between them
  severs it — the comment then documents nothing.
- A comment that **begins on the same line as code** is a trailing remark, not
  documentation:
  ```gala
  val x = 1 // this documents nothing
  func Next() int = 2
  ```
- A blank `//` line is a **paragraph break**. Indented lines are preserved, so an
  indented run reads as a code sample.
- `//line` is a **directive**, not prose. It contributes nothing to the text but
  does not break a run that continues past it. A Go directive (`//go:` or
  `// +build`) in a GALA file is [GALA-E0119](errors/GALA-E0119.md).
- Comment syntax inside a string is not a comment — `val s = "// not a comment"`
  is a string, and the declaration below it is undocumented.

Every kind of declaration can be documented: packages, types, struct fields,
methods, functions, and sealed cases.

```gala
// Package shapes draws things.
package shapes

// Shape is a closed set of drawable things.
sealed type Shape {
    // Circle is round.
    case Circle(Radius float64)
    case Square(Side float64)
}

// Box holds a width and a height.
type Box struct {
    // Width is the horizontal extent.
    val Width int
    val Height int
}
```

### Documenting parameters

A line of the form `name: description`, where `name` matches a declared
parameter, documents that parameter. Signature help shows it against the
parameter being typed rather than repeating the whole comment.

<!-- doc-check: fragment -->
```gala
// Map builds a new option by applying a function to all values of this option.
// f: the function to apply.
// Returns a new Option containing the result if this option is nonempty.
func (o Option[T]) Map[U any](f func(T) U) Option[U] { ... }
```

Only labels matching a real parameter are treated this way, so ordinary prose is
safe — `Note: ...` and `Example: ...` stay in the summary. Each parameter's
description is a single line; text on the following line is prose, which is why
the `Returns ...` sentence above stays with the summary rather than attaching
itself to `f`.

### Where documentation surfaces

Doc comments are captured during parsing and travel with the metadata the
transpiler already builds, so every tool reads the same source of truth:

| Surface | Shows |
|---|---|
| Hover | the declaration's signature and its documentation |
| Completion | documentation for the highlighted entry, fetched on demand |
| Signature help | the callee's summary, plus each parameter's own line |
| `gala doc` | the package's whole documented API, as text or `--json` |
| Generated Go | the same comment directly above the Go declaration, so `go doc`, gopls, pkg.go.dev and comment-annotation tools such as `swag` read it |

Nothing needs to be enabled, and no separate doc build step exists.

In the generated Go, each doc comment lands on the declaration that carries the
GALA one: the package clause, functions and methods, types, struct fields,
interface methods, sealed types (on the generated parent type) and each sealed
case (on its companion type), and top-level `val`/`var`/`embed val` bindings. The
text is the captured prose, written as a `//` run and laid out the way gofmt
lays out a Go doc comment — so a `/* */` block comes out as `//` lines, and every
line of an annotation block such as swag's `// @Summary ...` / `// @Router ...`
is kept in order.

Only declaration documentation is carried. Comments inside function bodies,
trailing comments, and comments that document nothing (separated from the next
declaration by a blank line) do not appear in the generated Go. Neither does a
`//line` line, which is a directive, not documentation. A Go directive —
`//go:embed`, `//go:build`, `//go:noinline`, `// +build` — would not reach the
generated Go either, so a GALA file may not hold one
([GALA-E0119](errors/GALA-E0119.md)): embed with `embed val`, and keep code that
needs a directive in a `.go` file of the package.

## 20. IDE Support

GALA provides a VS Code extension, a full-featured GoLand/IntelliJ plugin and a Language Server Protocol (LSP) server for editor-agnostic IDE support. The IntelliJ plugin runs a local ANTLR parser for instant feedback, while the LSP server (`gala lsp`, part of the `gala` binary) connects to the transpiler for type-aware features. Every editor below starts `gala lsp`, so install the GALA CLI first (the one-line installer in the [README](../README.MD#1-install), or a binary from [releases](https://github.com/martianoff/gala/releases) on your `PATH`) and check that `gala version` works.

### VS Code

1. Install **GALA** (`GALA.gala`) from the [Visual Studio Marketplace](https://marketplace.visualstudio.com/items?itemName=GALA.gala): search for **GALA** in the Extensions view, or run `code --install-extension GALA.gala`. VSCodium, Cursor and other editors that use Open VSX can install it from [Open VSX](https://open-vsx.org/extension/GALA/gala).
2. Open a `.gala` file. The extension starts `gala lsp`.

The extension registers the `gala` language for `.gala` files and starts `gala lsp`, which gives syntax highlighting plus diagnostics, hover, go-to-definition, references, completion, signature help, inlay hints, and document/workspace symbols — all the [LSP features](#lsp-features-via-gala-lsp) listed below. It runs `gala` from `PATH`. To run another binary, set `gala.serverPath` to its path; when that setting is not set, the `GALA_PATH` environment variable is used before `PATH`. Each [release](https://github.com/martianoff/gala/releases) also attaches `gala-vscode-<version>.vsix` for offline installs.

### GoLand / IntelliJ IDEA

#### Installation

1. Open **Settings > Plugins > Marketplace**, search for **GALA** ([plugin page](https://plugins.jetbrains.com/plugin/31256-gala)), install it and restart the IDE.
2. Open a `.gala` file. The plugin starts `gala lsp`.

The plugin needs GoLand or IntelliJ IDEA 2025.2 or later. It runs the binary named by the `GALA_PATH` environment variable, or `gala` from `PATH`. Each [release](https://github.com/martianoff/gala/releases) also attaches `gala-intellij-plugin.zip`, which installs with **Settings > Plugins** > gear icon > **Install Plugin from Disk...**.

Alternatively, build the plugin from source:

```bash
bazel build //ide/intellij:plugin
# or: cd ide/intellij && gradle buildPlugin
```

The resulting ZIP file will be at `bazel-bin/ide/intellij/gala-intellij-plugin.zip`.

#### Plugin Features (local, no LSP needed)

The plugin includes a full ANTLR-based parser that builds a complete PSI tree, providing instant editor features without waiting for the LSP server:

- **Syntax highlighting** — keywords, types, strings, comments, operators, built-in functions, std types
- **Semantic annotator** — built-in types (`Option`, `Either`, `Try`, etc.), std types, built-in functions (`Println`, `SliceOf`, etc.), string interpolation variables
- **Code folding** — function/method blocks, sealed type bodies, import groups
- **Brace matching** — parentheses, brackets, braces
- **Structure view** — navigate functions, types, sealed types with their cases
- **Comment/uncomment** — toggle line comments with `Ctrl+/`
- **Live templates** — 12 templates for common patterns:

| Prefix | Expands to |
|--------|------------|
| `func` | Function declaration |
| `val` | Immutable variable |
| `var` | Mutable variable |
| `match` | Match expression |
| `if` | If expression |
| `for` | For loop |
| `sealed` | Sealed type declaration |
| `struct` | Struct declaration |
| `lambda` | Lambda expression |
| `main` | Main function |
| `println` | Println call |
| `sinterp` | String interpolation |

- **Color settings page** — customize all token colors via Settings > Editor > Color Scheme > GALA

#### LSP Features (via `gala lsp`)

The LSP server leverages the full transpiler pipeline for deep, type-aware analysis:

- **Real-time diagnostics** — parse errors, transpilation errors, unused variables, match exhaustiveness warnings
- **Hover** — signatures and [documentation](#19-documentation-comments) for types, methods, fields, functions, local bindings, sealed cases and packages
- **Go to Definition** — cross-file navigation via analyzer metadata (a directory holding a single `main` program is analyzed as one package), local declarations, pattern bindings, named arg fields
- **Find References** — occurrences across all files of the package
- **Completion** — type-aware dot completion (fields, methods), sealed case patterns with destructuring, keywords, built-in functions; documentation is fetched per entry as it is highlighted
  - Completing a method or function writes out its required parameters as named arguments, with a tab stop for each value: `WithName(name = |)`
  - Inside an argument list, the parameters not given yet are offered as named arguments first — for functions, methods (resolved through builder chains) and constructors
- **Signature help** — the callee's summary and each parameter's own documentation line as you type the argument
- **Inlay hints** — displays inferred types from the transpiler's VarTypes for `val`, `var`, and other declarations
- **Document symbols** — the file's own types, sealed variants, methods, functions and package-level vals in the document outline
- **Workspace symbols** — declarations matching a name across every `.gala` file under the project root (hidden directories and Bazel output skipped)
- **Cancel-and-restart analysis** — each edit starts a fresh analysis and abandons the one in flight, so results always reflect the current buffer

### Neovim

Neovim 0.11 and later configure a language server without plugins. In `init.lua`:

```lua
vim.filetype.add({ extension = { gala = 'gala' } })

vim.lsp.config('gala', {
  cmd = { 'gala', 'lsp' },
  filetypes = { 'gala' },
  root_markers = { 'gala.mod', '.git' },
})
vim.lsp.enable('gala')
```

Neovim has no GALA syntax file, so this gives diagnostics, hover, completion and navigation but no syntax highlighting. On Neovim 0.10, register the same command, file type and root markers as a custom server in [nvim-lspconfig](https://github.com/neovim/nvim-lspconfig).

### Claude Code

The GALA plugin for [Claude Code](https://code.claude.com) connects Claude to `gala lsp`: diagnostics are pushed into Claude's context after every edit, and Claude can look up hover types, definitions and references. The plugin starts the `gala` binary but does not include it. In Claude Code:

```
/plugin marketplace add martianoff/gala
/plugin install gala@gala
```

Projects created with `gala new` include a `.claude/settings.json`, so Claude Code installs and enables the plugin once you trust the project folder. Details and troubleshooting: [ide/claude-code](../ide/claude-code/README.md).

### Helix and Other Editors

Any editor with LSP support can use the GALA language server, which speaks JSON-RPC over stdin and stdout. Point your editor's LSP client at:

- **Command:** `gala lsp`
- **File types:** `gala`
- **Root markers:** `gala.mod`, `.git`

For [Helix](https://helix-editor.com), add to `languages.toml`:

```toml
[language-server.gala]
command = "gala"
args = ["lsp"]

[[language]]
name = "gala"
scope = "source.gala"
file-types = ["gala"]
roots = ["gala.mod"]
comment-token = "//"
language-servers = ["gala"]
```

As in Neovim, there is no GALA grammar for Helix, so the language server gives diagnostics, hover, completion and navigation without syntax highlighting.

## 21. Performance Profiling

### Compilation Profiling

Enable detailed timing output for the transpilation pipeline by setting `GALA_PROFILE=1`:

```bash
GALA_PROFILE=1 gala transpile main.gala
```

This prints a per-phase breakdown to stderr:

```
=== GALA PROFILE: main.gala (total: 1.089s) ===
  parse          89ms    8.1%  ████
  analyze       983ms   90.2%  █████████████████████████████████████████████
  transform      17ms    1.6%
  generate        1ms    0.1%
```

The analyzer sub-phases are also shown:

```
  [analyze] sibling-discovery (6 files)   346ms
  [analyze] load-std                        3ms
  [analyze] scan-gala-imports               6ms
  [analyze] analyze-go-packages           619ms
  [analyze] scan-sibling-imports            8ms
  [analyze] collect-types                   0s
  [analyze] collect-methods-functions       1ms
  [analyze] extract-sibling-metadata        1ms
```

Cache hits/misses are reported when the disk cache is active:

```
    [cache] HIT   std                       1ms
    [cache] HIT   collection_immutable      2ms
    [cache] MISS  my_new_package            0s
```

### Analysis Cache

The transpiler caches analyzed package metadata on disk in `.gala/cache/`. The cache is keyed by a SHA-256 hash of all source files in the package, so it automatically invalidates when any file changes.

The cache stores the `RichAST` metadata (types, functions, companion objects, Go type info) but not the parse tree. This avoids redundant re-analysis of imports like `std` and `collection_immutable` across separate transpilation processes.

**Cache location:** `.gala/cache/` in the project root (detected by walking up to `go.mod` or `gala.mod`).

**Clear the cache** if you suspect stale data:

```bash
rm -rf .gala/cache/
```

### Batch Transpilation

For packages with multiple source files, use `gala transpile-package` to transpile all files in a single process. This shares the analyzer's in-memory cache across files, avoiding redundant work:

```bash
gala transpile-package \
  --inputs types.gala,request.gala,server.gala \
  --outputs types.gen.go,request.gen.go,server.gen.go \
  --search /path/to/gala
```

The `gala_library`, `gala_binary`, and `gala_test` Bazel macros automatically use batch transpilation for multi-file packages via the `gala_transpile_package` rule.

#### Bazel Rule

```python
load("@rules_gala//gala:defs.bzl", "gala_transpile_package")

gala_transpile_package(
    name = "my_package_transpile",
    srcs = ["types.gala", "server.gala", "router.gala"],
    outs = ["types.gen.go", "server.gen.go", "router.gen.go"],
)
```

### Go Type Inference Setup (Linux/CI)

GALA's transpiler uses Go's `go/importer` to resolve types from Go stdlib and third-party packages. This requires the Go SDK to be discoverable via `GOROOT` (see [Bazel Configuration](#bazel-configuration)).

**Verify** Go type inference is working:

```bash
GALA_PROFILE=1 gala transpile myfile.gala 2>&1 | grep "Go SDK"
```

If you see "Go SDK not found", set GOROOT:

```bash
export GOROOT=$(go env GOROOT)
```

**GitHub Actions CI**: `setup-go` does not export GOROOT to subsequent steps. Resolve it inline with `go env GOROOT`:

```yaml
- name: Setup Go
  uses: actions/setup-go@v5
  with:
    go-version: '1.25'

- name: Build
  run: |
    GOROOT_PATH=$(go env GOROOT)
    bazel build //... --repo_env=GOROOT="$GOROOT_PATH" --action_env=GOROOT="$GOROOT_PATH" --action_env=PATH
```

Without Go type inference, GALA code that calls Go functions (e.g., `strconv.Atoi`, `bytes.NewBufferString`) may fail to infer return types. Pure GALA code and GALA stdlib types (`Option`, `Try`, etc.) work without it.

### Performance Tips

1. **Warm cache**: After the first build, subsequent builds of unchanged dependencies are ~10x faster.
2. **Batch transpilation**: Multi-file packages transpile ~7x faster in batch mode vs per-file.
3. **Go imports**: `gala build`, `gala run`, `gala test`, `gala export`, `gala transpile` and `gala transpile-package` read the types of imported Go packages from the export data `go list -export -deps` compiles into the Go build cache — one `go list` per batch of imports, so the first run in a cold cache pays that compile. A package with no export data (it does not build, or the SDK's `go` command cannot list it) is read from source instead. The Bazel worker always reads Go packages from source, where each imported Go package costs ~100-600ms; group Go interop in fewer files there.
4. **Profile first**: Always use `GALA_PROFILE=1` to identify the actual bottleneck before optimizing.
