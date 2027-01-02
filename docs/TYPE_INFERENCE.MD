# GALA Type Inference and Unwrapping

GALA implements a custom type inference and unwrapping system to handle its unique immutability model while transpiling to Go.

---

## Table of Contents

1. [Overview](#overview)
2. [Type Inference Architecture](#type-inference-architecture)
   - [Synthesis: `getExprTypeName`](#synthesis-getexprtypename)
   - [Checking: Lowering Against a Slot](#checking-lowering-against-a-slot)
   - [Go Type Information](#go-type-information)
3. [Variable Declarations](#variable-declarations)
   - [`val` Declarations](#val-declarations)
   - [`var` Declarations](#var-declarations)
4. [Automatic Unwrapping](#automatic-unwrapping)
   - [Identifier Transformation](#1-identifier-transformation)
   - [Expression Unwrapping](#2-expression-unwrapping)
5. [Type Resolution](#type-resolution)
6. [Supported Expressions](#supported-expressions)
7. [`bind` / `also` Element and Result Inference](#bind--also-element-and-result-inference)
8. [Downward Inference for Generic Sealed-Type Case Constructors](#downward-inference-for-generic-sealed-type-case-constructors)
9. [Untyped Constants in Immutable Slots](#untyped-constants-in-immutable-slots)
10. [Opaque Types](#opaque-types)
11. [Downward Inference for Generic Function Phantom Type Parameters](#downward-inference-for-generic-function-phantom-type-parameters)
12. [Type-Parameter Constraints](#type-parameter-constraints)
13. [Alternative Patterns](#alternative-patterns)
14. [Go Type Inference](#go-type-inference)
15. [Limitations and Edge Cases](#limitations-and-edge-cases)
16. [Key Files](#key-files)

---

## Overview

GALA distinguishes between immutable variables (`val`) and mutable variables (`var`). In the generated Go code:
- a local `val` and a `var` are plain Go variables of their raw type `T`; GALA itself rejects writing a `val` or taking its address;
- a package-level `val` and a `val` struct field are represented as `std.Immutable[T]`.

The transpiler is responsible for automatically wrapping values into `std.Immutable` where one is stored and unwrapping them using the `.Get()` method.

### `.Size()` / `.ByteSize()` sugar (replaces bare `len`)

Bare `len` is a forbidden Go builtin. On a Go primitive receiver the transpiler
lowers the size methods and infers `int`:

| Receiver | `.Size()` lowers to | `.ByteSize()` lowers to |
|---|---|---|
| `string` | `utf8.RuneCountInString(s)` (character count) | `len(s)` (bytes) |
| Go named string (`template.HTML`), see below | `utf8.RuneCountInString(string(s))` | `len(s)` |
| Go slice `[]T` / map | `len(x)` | — |
| GALA `Array`/`List`/`HashMap` | the type's real `Size()` method | — |

A Go named string type may declare a `Size` or `ByteSize` of its own, in a file GALA
does not read for its types (a test, a build tag), which is then the method
called. So the sugar applies to one only where that is ruled out
(`GoTypeData.NoSizeMethods`): for the types of Go's standard library, and, in
`gala build`, `run`, `test` and the language server, for a package none of whose
`.go` and `.gala` files declares a method of that name. Elsewhere, as in a Bazel
build, the call is emitted as written.

Both are inferred as `int` (see `inferCallSelectorType`). The sugar fires once
the receiver's type is known — including the value component of a multi-return
binding (`val xs, err = goCall()`), whose per-name types are resolved from the
call's Go signature. `go_builtins.Panic` lowers to Go's builtin `panic` in
every position.

---

## Type Inference Architecture

Inference works in two directions, the shape of local (bidirectional) type
inference that Scala, Kotlin and Java use:

- **Synthesis, bottom-up.** The type of an expression is read off its parts:
  a literal's kind, a binding's recorded type, a function's or method's declared
  result with its type arguments substituted.
- **Checking, top-down.** Where the surrounding code fixes the type a value
  must have — a declared binding, a parameter, a function or lambda result —
  that type is pushed into the value as it is lowered. This is what types
  `None()`, a bare sealed variant such as `Empty()`, an untyped lambda's
  parameters and the branches of a match or if-expression.

There is no global constraint solver. Type arguments of a generic call are
inferred locally, by unifying the call's parameter types with its argument
types (`inferFuncTypeParamsFromArgs`, `inferMethodTypeParamsFromArgs`).

### Synthesis: `getExprTypeName`

**Location:** `internal/transpiler/transformer/types.go` (entry point),
`type_inference.go` and `type_inference_calls.go` (`getExprTypeNameManual`)

`getExprTypeName(expr)` is the entry point for the type of a lowered
expression. It calls `getExprTypeNameManual`, a memoized walk over the Go AST
the expression lowered to, and records the result for `GALA_TRACE_TYPES=1`:

| Expression Type | Inference Method |
|-----------------|------------------|
| Literals (`1`, `"foo"`) | Token-based: INT→int, STRING→string |
| Identifiers (`x`) | Scope lookup via `getType()` |
| Boolean literals | Hardcoded: `true`/`false` → bool |
| Binary operations | Operator-based: `+`→operand type, `==`→bool |
| Function calls | Declared result, type arguments substituted; `void` for a function with no result |
| Struct fields | Metadata lookup in `RichAST.Types` |
| Method calls | Return type from method metadata, receiver and method type arguments substituted |
| Selector expressions | Package-qualified lookups |
| A match or if-expression (an IIFE) | The closure's result type; `void` for a closure with no result |

**When it succeeds:** Returns a concrete `transpiler.Type` (it may name type
parameters of the enclosing declaration, such as `Box[T]`).

**When it fails:** Returns `NilType`. Callers either fall back to another
route or report a coded error (GALA-E0033, GALA-E0067, GALA-E0068, …); a type
that cannot be resolved is never emitted as `any`.

Use `getExprTypeName` for any general type query; the walk's own helpers call
`getExprTypeNameManual` directly.

### Checking: Lowering Against a Slot

**Location:** `internal/transpiler/transformer/expressions.go` (`slot`,
`lowerAgainst`), `return_slot.go`, `expected_arg_stack.go`

A `slot` is the type a value is lowered against. `lowerAgainst(expr, slot)`
lowers an expression in check mode:

- a lambda takes its parameter and result types from a function-typed slot;
- an if-expression or match lowers every branch against the same slot, and
  the slot type becomes the result type of the closure it lowers to;
- a plain expression sees the slot type only if it consumes one — a nullary
  sealed variant, `None()`, an empty collection, an untyped constant.

`returnSlot` is the slot a `return` (and the trailing value of a body) fills:
the result type of the innermost function, lambda, or construct lowered to an
IIFE. `expectedArgTypes` carries the slot type to the call that fills it, so a
generic constructor or function whose type parameter only appears in its
result (`Empty()`, `magic[T]() Option[T]`) gets it from the context. The
individual contexts are described below under
[Downward Inference for Generic Sealed-Type Case Constructors](#downward-inference-for-generic-sealed-type-case-constructors)
and
[Downward Inference for Generic Function Phantom Type Parameters](#downward-inference-for-generic-function-phantom-type-parameters).

### Go Type Information

Calls into Go packages are typed from the Go SDK's type information (see
[Go Type Inference](#go-type-inference)). The generated Go is finally checked
by the Go compiler, which reports the type mismatches GALA leaves to it.

---

## Variable Declarations

### `val` Declarations
When a variable is declared using `val`:
1. The transpiler infers the type of the right-hand side (RHS) expression.
2. In a function, the RHS is the variable's value as it is; at package level, it is wrapped with a call to `std.NewImmutable(rhs)`, so another package reads it through the same accessor.
3. The variable is added to the transpiler's scope as an immutable variable. Writing it, writing a field reached through it, and `&` of it are rejected; a pointer-receiver method called on it runs on a copy (`std.AddrOfCopy(x)`) when it only reads its receiver, and is GALA-E0110 when it can change it.

Example:
```gala
val Limit = 10

func main() {
    val x = 1
}
```
Transpiles to:
```go
var Limit = std.NewImmutable(10)

func main() {
    var x = 1
}
```

### `var` Declarations
When a variable is declared using `var`:
1. The transpiler infers the type of the RHS expression.
2. If the RHS is of type `Immutable[T]`, it automatically adds a `.Get()` call to unwrap it.
3. The variable is added to the transpiler's scope as a mutable variable.

Example:
```gala
val Limit = 10

func main() {
    var y = Limit
}
```
Transpiles to:
```go
var Limit = std.NewImmutable(10)

func main() {
    var y = Limit.Get()
}
```

---

## Automatic Unwrapping

GALA uses two complementary mechanisms for automatic unwrapping of `Immutable` values:

### 1. Identifier Transformation
The most common form of unwrapping happens at the identifier level. In `internal/transpiler/transformer/constructors.go`, the `transformPrimary` method checks if an identifier refers to a package-level `val`, which is boxed. If it does, the identifier is automatically transformed into a call to its `.Get()` method. A local `val` is read by its bare name.

Example:
```gala
val Limit = 10

func next() int {
    val y = Limit + 1
    y
}
```
Transpiles to:
```go
var Limit = std.NewImmutable(10)

func next() int {
    var y = Limit.Get() + 1
    return y
}
```

### 2. Expression Unwrapping
For expressions that are not simple identifiers (e.g., function calls), GALA uses the `unwrapImmutable` method. This method uses type inference (`getExprTypeName`) to determine if an expression's result is an `Immutable` type. If it is, a `.Get()` call is appended to the expression.

This mechanism is used in:
- `var` variable declarations and assignments.
- `return` statements.
- Function arguments (in some contexts).

Example:
```gala
func getImm() Immutable[int] = NewImmutable(42)
func main() {
    var w = getImm() // getImm() is unwrapped to getImm().Get()
}
```

Unwrapping is based on the inferred type name. If the type name starts with `Immutable[` or `std.Immutable[`, it is considered unwrappable.

### 3. Package-Level Bindings Across Files and Packages
The transformer only sees the declarations of the file it is transforming, so the analyzer records every package-level `val`/`var` (`RichAST.PackageVals`) with its val/var classification and element type:

- **Same package, other file** — the transformer pre-registers the package's bindings in the global scope, so a bare reference unwraps exactly like a same-file one.
- **Another package** — the analyzer's closure walk records each imported package's *exported* bindings in `RichAST.ImportedVals`, keyed by import path and then name, so two imported packages that share a name never collide. They never enter the importer's own `PackageVals`. A selector `colors.Green` (or `c.Green` through an import alias) naming a `val` types as `std.Immutable[T]` and is unwrapped at once, as a same-package reference is; a `var` is left as written. The same lookup serves calling a val whose type has `Apply` (`colors.AddTen(5)`) and matching with a val extractor (`case colors.Halve(h)`). Under a dot-import the bindings are registered by bare name, after the current package's own. Assigning to, compound-assigning or incrementing an imported `val` is rejected, checked on the parse tree like a same-package one.

The element type is read from an explicit annotation, or from the initializer when its shape settles it without full expression inference: a literal (the whole initializer, so `s"$x" == ""` is not a string) or a signed number, a reference to another package-level binding, or a non-generic call dispatched the way the transformer dispatches it — a struct literal when the argument count matches the fields, otherwise a companion's or the struct's own `Apply` result (so `val Green = NamedColor(2)` is the sealed parent `Color`), or a function's declared return type. Otherwise — including a call to a void function — the type is unknown: the unwrap is still emitted (it needs only the val/var classification), but downstream inference has less to go on, e.g. which fields of a struct-typed val are themselves `Immutable`. This reads the initializer's parse tree rather than running full inference, so a reference to a binding declared later in the same file stays unknown.

The on-disk analysis cache persists each package's own `PackageVals`, so the same metadata reaches an importer whether the package was analyzed fresh or served from the cache, by the CLI builder or the Bazel worker.

---

## Type Resolution

Type resolution follows a 5-level precedence order (defined in `scope.go`):

1. **Current scope** - Local variables in the innermost scope
2. **Outer scopes** - Variables from enclosing functions/blocks
3. **Current package types** - Types defined in the current file
4. **Prelude packages** - Auto-imported packages (std library)
5. **Dot-imported packages** - Packages imported with `import . "..."`

The `getType(name)` method in scope.go implements this resolution order.

**Note**: A named (non-dot) import binds only its qualifier: its names are reached as `pkg.Name`, never bare. If both `. "collection_immutable"` and `cm "collection_mutable"` are imported, bare `Array` is `collection_immutable.Array` and `cm.Array` is the mutable one.

---

## Supported Expressions

### Manual Inference (`getExprTypeNameManual`)

| Expression | Inference Strategy |
|------------|-------------------|
| `1`, `1.5`, `'a'`, `"s"` | Literal kind → type |
| `true`, `false` | → `bool` |
| `nil` | → `NilType` |
| `x` | Scope lookup |
| `x.field` | Struct field lookup |
| `pkg.Type` | Package-qualified lookup |
| `f(args)` | Function metadata lookup |
| `x.Method()` | Method metadata lookup |
| `x + y`, `x == y` | Operator-based |
| `&x` | → `Ptr[type(x)]`: `PointerType{Elem: type(x), NonNull: true}`, a non-null pointer that erases to `*T` |
| `*p` | Dereference pointer type |
| `arr[i]` | Array element type |
| `Some(x)`, `None[T]()` | Option type construction |
| `Left(x)`, `Right(x)` | Either type construction |
| `expr.Get()` | On a package-level `val`, an immutable field, or an `Immutable[T]`: the unwrapped inner type. With arguments on an `Immutable[T]` whose `T` has a `Get` of its own, `T`'s `Get` (`a.Get(0)` on an `Immutable[Array[int]]` is `a.Get().Get(0)`, an `int`), since the box's `Get` takes none. Otherwise an ordinary method call: a generic container element (`Array[T].Get(i)` → `T`), a user-declared `Get` method's return type (value or pointer receiver, generic or not), or a Go type's `Get` from Go type info (`url.Values.Get` → `string`) |
| `NewImmutable(x)` | Immutable wrapper type |

> **Note:** `Get` is special-cased only for implicit `Immutable` unwrapping. Every other `Get` is inferred like any other method call, so a user type's own `Get` method (e.g. a `Get() Option[T]` accessor) keeps its declared return type and chained higher-order calls on the result (`expr.Get().FlatMap(...)`, `.Map(...)`) keep their concrete element type instead of widening to `any`. Pointer receivers (`func (b *Buffer) Get() Cell`) resolve the same way, so field chains on the result (`b.Get().St.Bold`) unwrap each immutable field. A generic receiver — value or pointer — has its type arguments substituted into the declared return type even when they are type parameters of the enclosing generic function: inside `func f[T any](b *Box[T])`, `b.Get()` on `func (b *Box[T]) Get() T` is `T`. A `Get` that cannot be resolved is never typed as the receiver itself.

### Lambda Parameter Type Inference

When a lambda is passed as an argument to a method with known parameter types, the lambda's parameter types can be inferred from the method's signature. This allows omitting explicit parameter type annotations. Combined with Go's type parameter inference, method type parameters can also be omitted:

<!-- doc-check: fragment -->
```gala
// Before: all types explicit
val doubled = opt.Map[int]((x int) => x * 2)

// After: both lambda param and method type param inferred
val doubled = opt.Map((x) => x * 2)  // x inferred as int, Map's U inferred as int
```

The inference works by extracting expected parameter types from `FuncType` metadata in the analyzer and passing them to `transformLambdaWithExpectedType`. When a parameter has no type annotation and an expected type is available, the expected type is used instead of defaulting to `any`. Method type parameters (like `U` in `Map[U]`) are inferred by Go from the concrete lambda return type.

Lambda parameter inference works for:

1. **Generic receiver types** — Methods on generic types like `Array[T]`, `Option[T]`, where receiver type params are resolved and substituted into method parameter types.

2. **Non-generic wrapper types** — Methods on concrete types like `Str` that take function parameters (e.g., `Str.Map(func(rune) rune)`, `Str.Filter(func(rune) bool)`). The expected function type is extracted from method metadata and passed to the lambda.

3. **FoldLeft/FoldRight accumulator** — The accumulator type parameter `U` in `FoldLeft[U](zero U, f func(U, T) U)` is inferred from the zero value argument's type, without requiring explicit type annotation:

<!-- doc-check: fragment -->
```gala
val sum = list.FoldLeft(0, (acc, x) => acc + x)        // acc inferred as int from 0
val joined = list.FoldLeft("", (acc, x) => acc + x)     // acc inferred as string from ""
```

4. **Function-typed declaration contexts** — When a lambda initializes a slot
   with a declared function type, that signature is threaded into the lambda so
   its parameters resolve to the declared types. This covers a direct
   initializer, both branches of an if-expression feeding the slot, and curried
   lambdas (the return type is decomposed into the body lambda):

<!-- doc-check: fragment -->
```gala
val direct func(int) int = (x) => x + 1                       // x inferred as int
val branched func(int) int = if (c) { (x) => x } else { (x) => x * 2 }
val curried func(int) func(int) int = (a) => (b) => a + b     // a, b inferred as int
```

5. **Partial explicit type arguments** — a generic call that writes only its
   leading type arguments binds those as written and infers the rest from the
   other arguments and the lambda's body, as Go does for the emitted call:
   `resource.Using[Res](open(p), (r) => r.Name())` types `r` as `Res`, and the
   lambda's result comes from its body. A generic struct constructor, a
   sealed case constructor and a companion `Apply` do the same:
   `Pair[int](1, "a")` for `struct Pair[A any, B any](First A, Second B)`
   is a `Pair[int, string]`, positionally or by name, and `Make[int](1, "a")`
   calls `Make[int, string]{}.Apply`. A type parameter the arguments leave
   undetermined is an error naming it rather than a partial list in the
   output (or GALA-E0018 first, when the argument that should determine it
   is a bare `None()`). A generic alias's written type arguments are its own
   and are not completed. A written type argument may be a function type,
   which types the lambdas it fills: in `Some[func(int) int]((x) => x + 1)`,
   `x` is an `int`.

6. **Conversion to a named function type** — for `type Handler func(int) int`,
   `Handler((x) => x + 1)` types the lambda by `Handler`'s signature. So does a
   conversion to a Go named function type: `http.HandlerFunc((w, r) => …)`.

7. **A Go function of the package's own `.go` files** — a lambda passed to it
   is typed by its signature, as for an imported Go function.

8. **A value of function type** — a lambda passed to a val, var or parameter of
   function type, or to the function a call returns, is typed by that value's
   type: after `val apply = (h func(string) string) => h("x")`,
   `apply((s) => s + "!")` types `s` as `string`, and so does
   `makeApplier()((s) => …)` for a `makeApplier` returning that function type.
   The type may be an alias of a function type or a Go named function type
   (`type Visitor func(func(int))` in the package's `.go` files). A type
   parameter the call leaves undetermined (`mk(1)` for `func mk[A any, B
   any](a A) func(func(B) A) A`) types no lambda: it is GALA-E0033.

9. **An interface literal's methods** — in `UserRepo(Find = (id) => ...)`, the
   lambda given for a method is typed by that method's signature, with a
   generic interface's type arguments (written, or from the expected type)
   substituted. A method with a Go result list takes the GALA value of those
   results, and a variadic method's last parameter is a slice. See
   [Interface Literals](GALA.MD#interface-literals).

10. **A struct field of function type** — a lambda given for a field is typed
    by the field's type, whether the struct is constructed with named
    arguments (`Rule(Test = (n) => n > 2)`) or a `T{Field: value}` literal
    (`Rule{Test: (n) => n > 2}`, `&cobra.Command{RunE: (c, args) => …}`).
    The struct may be a GALA struct or a non-generic Go struct, whose field
    may also be of a Go named function type (`type Handler func(int) string`).
    The fields may be keyed or given by position (`Rule{"big", (n) => n > 2}`).
    A generic GALA
    struct's literal writes its type arguments
    (`Mapper[int, string]{F: (n) => s"$n"}`), as Go requires of a `T{…}`
    literal: a field naming a type argument left out types no lambda, so an
    untyped parameter there is GALA-E0033.

When a lambda parameter has no annotation **and** no expected type can be
inferred — e.g. a bare `val f = (x) => x + 1` with no declared type — the
transpiler rejects it with [`GALA-E0033`](errors/GALA-E0033.md) rather than
defaulting the parameter to `any`. Annotate the parameter (`(x int) => …`) or
place the lambda in one of the typed contexts above. A call-argument lambda gets
the same error when the callee's signature is unknown, so its slot has no type
at all. A parameter whose slot the callee declares as `any` is lowered to
`any`. One typed by a type parameter of a generic function or method call that only
unannotated lambda parameters take — no other argument, written type argument,
lambda result or expected type determines it — has no type either
(`val g = compose(_ + 1, twice)`): GALA-E0033. A lambda with more parameters than
the function type it stands for is GALA-E0033 naming the mismatch.

### By-Name Argument Lifting (Thunk Sugar)

When a call argument's expected type is a **zero-arg** function type (`func() T`
or void `func()`) and the argument is a plain expression rather than a lambda or
a function value, the transpiler lifts it into `func() T { return expr }`
(`func() { expr }` for void). This lets `Future(compute())` mean
`Future(() => compute())`.

The thunk's result type `T` is resolved as follows:

- If the expected result type is already concrete (e.g. `Future[int](compute())`
  or a non-generic `func() int` parameter), it is used directly.
- Otherwise — the un-annotated generic case such as `Future(compute())` — the
  companion `Apply`'s parameter type still mentions an unresolved type parameter.
  The expected-type resolver propagates a **masked** function type whose
  type-param-bearing results become `NilType`, so the argument transformer falls
  back to the lifted expression's own inferred type (`compute()`'s `int`) for the
  thunk's declared result. The concrete `func() int` literal then drives the
  companion's type-parameter unification, yielding `Future[int]`.

The masking is what keeps the lambda and bare-expression paths consistent: a
lambda argument in the same position sees the masked result as `any`
(`typeToExpr(NilType)`), stays non-concrete, and self-infers its return type from
its body exactly as before.

The lift is purely additive — passing a bare `T` where a `func() T` is expected
is otherwise a type error. A value of a function type as written is passed
through untouched, so an existing thunk is never double-wrapped. So is a value
of a named function type (`type Getter func() int`, `type Action func()`)
whose function type is known to be the slot's, however it is reached — a
variable, a field, a call, a conversion: a `Getter` for a `func() int`, an
`Action` for a `func()`. Where the slot's function type is another, or is not
known to be the value's, the value is the thunk's result: a `Getter` for a
`func() Getter`, or for a `func() T` whose `T` is not yet inferred, as for a
type's `Apply` (`Try(g)` is a `Try[Getter]`, while a generic function that
infers its `T` from `g` binds it from `g`'s function type).
A `T` the slot names that is the enclosing function's own type parameter is
known, not left to infer: in `func h[U any](g GThunk[U]) Try[U] = Try(g)`, `g`
is the `func() U` itself. A generic call filling the slot is typed by it: with
`func run[T any](f GThunk[T]) T`, `Try(run(f))` filling a `Try[GThunk[int]]`
binds `run`'s `T` to `GThunk[int]`, so `f` is a by-name value of it, and filling
a `Try[int]` binds it to `int`, so `f` is passed as the function.
A result or `val` of the thunk type itself takes no value by name, so only
the first reading fits it: `func k(f GThunk[int]) GThunk[int] = run(f)` binds
`T` to `GThunk[int]`, so `f` is a by-name value of it.

### Function Result Type (never inferred)

A named function's result type is the one its signature declares; it is never
inferred from the body. `func f() int = 42` returns an `int`. `func f() = 42`
has no result type, so it is void: its body is a statement, as in
`func f() { 42 }`, and a value nothing uses is rejected as evaluated but not used.
A call body (`func greet() = Println("hi")`) is made and its result discarded.
Only lambdas take a result type from their body (below).

### Lambda Result Type (the Return Slot)

A lambda has its own return slot (`returnSlot` in
`internal/transpiler/transformer/return_slot.go`). A `return` and a `bind` block
in its body use it, never the enclosing function's return type.

- An annotated result (`(x int) Option[int] => …`) or a concrete expected
  function type fills the slot up front.
- Otherwise the body's own result values fill it, **in any order**. A `return`
  whose value has a fully resolved type fills the slot. A resolved type has no
  masked part, is not `any` or void, and names no type parameter left unbound by
  a callee (the `T` of `Failure(e)`'s `Try[T]`). The type parameters of the
  enclosing generic function or method, and of its receiver, count as resolved. Any other `return` (`return
  None()`, `return Failure(e)`) is deferred. Once the body is lowered, the promoted
  trailing value or a `bind` chain can also fill the slot. The deferred returns
  are then lowered again against it, so an early guard
  `if (x < 0) { return None() }` takes `Option[int]` from a later `Some(x + 1)`.
- Only a value's own type fills the slot, never the enclosing match subject's.
  A trailing value that fails to lower is deferred like a `return`.
- If nothing fills the slot, each deferred return is lowered again on its
  own. One that still has no settled type is an error: "cannot
  infer the result type of this lambda" (or the constructor's own error, such as
  [`GALA-E0018`](errors/GALA-E0018.md)).

A value-position match or if-expression lowers to an IIFE and gives its arms
and branches their own slot, since a `return` there leaves only the IIFE
(which is GALA-E0069 unless the IIFE is itself the result). A
statement-position match whose arms return is inlined instead, and so is one a
local `val` or `var` is initialized with (or a variable assigned) whose arms
return, `break` or
`continue`, so their returns fill the lambda's slot.

---

## `bind` / `also` Element and Result Inference

The `bind`/`also` lowering (`internal/transpiler/transformer/bind.go`) resolves three
things by type inference: the **result monad** `M[R]`, each clause's **bound element
type** `A`, and — for an `also` group with a `Zip` — the **product tuple** type.

- **Result monad `M[R]`.** Taken from the enclosing block's declared result type (the
  function's or lambda's return slot, or the expected type pushed onto the block). In a
  lambda whose result type is not known, a block whose value is consumed takes `M[R]`
  from its trailing value, which must then be a settled `M` value, and fills the
  lambda's slot with it (see [Lambda Result Type](#lambda-result-type-the-return-slot)). It fixes both the
  base monad `M` a clause must belong to and the FlatMap continuation's return type
  `M[R]`. The trailing value expression is transformed with `M[R]` pushed as its expected
  type, so constructors like `Success`/`Some`/`Valid` infer their type arguments from the
  block instead of needing explicit `[…]`.

- **Bound element type `A`.** For a clause `bind name = expr` whose transformed RHS has
  monad type `M[A]`, `A` is the monad's **value element** — the *last* type argument
  (`monadElemType`). For a single-argument monad (`Try[T]`, `Option[T]`) that is `T`; for
  a two-argument monad (`Either[A, B]`, `Validated[E, A]`) it is the value side (`B` /
  `A`), while the leading error/left argument is fixed. An explicit annotation on the
  clause — `bind name A = expr` — overrides the inferred element type. `name` is then
  registered as an immutable `val` of type `A`, so later reads emit a single `.Get()`
  unwrap.

- **Bindability and same-monad check.** The clause's monad base name is resolved from its
  transformed RHS and looked up in type metadata: it must expose a `FlatMap` method
  (structural — no type is special-cased) or inference fails with a "not a bindable
  monad" diagnostic. The clause's base name must also equal the result monad's base name;
  a mismatch (e.g. an `Option` clause in a `Try` block) is a "heterogeneous bind" error.

- **FlatMap type arguments.** The emitted `M_FlatMap` carries the method-level type arg
  `[R]` (the result element of `M[R]`, from `resultElemTypeArgs`); the receiver's own
  element type is appended by the generic-method emitter. The callback parameter is typed
  `A`.

- **`also` product tuple.** For a `bind` + `also` group of arity `N` (2..10) whose monad
  provides `Zip{N}`, each clause `i` contributes its inferred element type `A_i` as a
  `Zip{N}` method type argument. The `Zip{N}` result element is the std tuple
  `Tuple{N}[A_0, …, A_{N-1}]`, and the whole Zip result is `M[Tuple{N}]`. The single
  following `FlatMap` binds each `val name_i` to tuple field `V{i+1}` — tuple fields are
  already `Immutable`-wrapped, so the field is bound straight to the `val` (no extra
  wrap) and read with one `.Get()`. If the monad has no `Zip{N}`, the group falls back to
  the nested sequential `FlatMap` chain and no tuple type is formed.

---

## Downward Inference for Generic Sealed-Type Case Constructors

A generic sealed type's case constructors (e.g. `NoCmd()` for `sealed type Cmd[T any]`) carry a vestigial type parameter that cannot be inferred from the constructor's own arguments — a zero-field variant has no value of type `T` to pin against. To avoid forcing users to write `NoCmd[Msg]()` everywhere, the transpiler propagates an **expected type** downward from the surrounding context and rewrites the bare reference into an explicit instantiation (`NoCmd[Msg]{}.Apply()`).

Six contexts feed the expected type:

| # | Context | Example |
|---|---------|---------|
| 1 | `val`/`var` with explicit type | `val c Cmd[int] = NoCmd()` |
| 2 | Function return type | `func make() Cmd[Msg] = NoCmd()` |
| 3 | Function argument expected type | `runCmd(NoCmd())` where `runCmd(c Cmd[Msg])` |
| 4 | Container element type | `ArrayOf[Cmd[Msg]](NoCmd(), QuitCmd())` |
| 5 | Match arm with externally-pinned result | `val c Cmd[Msg] = m match { case Tick() => NoCmd() … }` |
| 6 | The other operand of `==` or `!=` | `cmd == NoCmd()` where `cmd` is a `Cmd[Msg]` |

A zero-field variant written without parentheses (`val c Cmd[int] = NoCmd`) is
the same construction and takes its type arguments from the same contexts.

An expected type spelled as an [alias](GALA.MD#type-aliases) works in every
one of these contexts as the type it names. With `type Checked Try[Email]`,
`func f() Checked = Failure(err)` is a `Failure[Email]`, and the same holds for
an alias of an alias, a generic alias (`type Res[T any] Try[T]`, so `Res[int]`
is `Try[int]`) and an alias imported from another package (`lib.Checked`).
The type the alias names is what the constructor's type arguments are read
from: the hint is pushed as that type (`lowerAgainst`), and the readers of the
result slot (`bind`) and
`unifyForInference` resolve it through `followAliasChain`. A value
typed by an alias has the methods of the type it names, plus any declared on
the alias itself, is matched as that type (its variants and exhaustiveness),
and can be bound in a `bind` block.

The same holds for an alias of a function type, which types a lambda in its
place. With `type Conv[A any, B any] func(A) B`, a lambda for a field `Run
Conv[A, B]` of `Step[int, string]` is a `func(int) string`, as is one passed to
a parameter typed `Conv[int, string]`, or converted with
`Conv[int, string]((x) => …)`. A placeholder lambda (`_.Size()`), a partial
function (`{ case … }`) and a by-name argument for a zero-argument alias
(`type Thunk[T any] func() T`) are typed the same way. A generic alias with no
type arguments names no function type, so a lambda converted with a bare
`Conv(…)` gets none. A Go package's alias of a function type types a lambda the same way:
with `type Handler = func(*Box[int]) error`, `val h lib.Handler = (b) => …`
takes `b` as a `*lib.Box[int]`, and so does a lambda for a field of a struct
built through a Go alias of a generic instance (`lib.IntFnBox(F = (x) => …)`
for `type IntFnBox = FnBox[int]`).

A generic alias is substituted one hop at a time (`aliasTarget`): its
arguments replace its parameters in the target, and the result is followed
further if it names an alias in turn, so `Again[int]` for `type Again[T any]
Result[T]` and `type Result[T any] Either[AppError, T]` is
`Either[AppError, int]`, and the partially applied `StrMap[int]` for `type
StrMap[V any] HashMap[string, V]` is `HashMap[string, int]`. The checks that
judge a type's shape outside inference resolve aliases the same way: the
codec's field classification (`codecUnalias`, in the declaring package's terms
for an imported struct) and the shareability check at a concurrency boundary
(`concurrency.Checker` with an alias resolver). An alias spelled with the wrong
number of type arguments names no instance of its target; it is left to the Go
compiler, which reports the count.

### Propagation mechanism

- A LIFO stack on the transformer, `expectedArgTypes` (see
  `transformer/expected_arg_stack.go`), threads expected slot types
  from setter contexts (val decl, argument transform, tuple element)
  into the call dispatcher. Each `push` returns an idempotent unwind
  function — if a downstream `consume` removes the hint first, the
  unwind is a no-op. This replaced an earlier single-field channel
  whose mismatched save/restore bookkeeping silently leaked state
  across siblings.
- For the **zero-arg call** path (`NoCmd()` with empty parens),
  `applyCallSuffix` first peeks the top hint and rewrites the receiver
  via `injectSealedVariantTypeArgs`. On a successful rewrite it
  consumes the hint so deeper sub-expressions cannot pick it up. The
  hint is the type of the slot the constructor itself fills, its only
  source: `take(None(), 1)` for
  `take[T any](d Option[Drag], v T)` inside a function returning
  `Option[int]`, or inside an arm of a match on an `Option[int]`, is
  `None[Drag]`. The enclosing function's result type reaches a
  constructor only as that hint, when the constructor is the result
  value (see the generic struct construction rule below); `val e =
  None()` in a function returning `Option[string]` is GALA-E0018. The
  match subject is never a source: in value position the arm body's
  type is the match *result* type, which differs from the subject in
  e.g. `v.AsObject() match { case Some(fields) => …; case None() => None() }`
  inside `func firstName(v) Option[string]` — the subject is
  `Option[Array[JField]]` but the result must be `Option[string]`. A
  `return` in a match or if-expression a local `val` or `var` is
  initialized with leaves the enclosing function (the construct is
  lowered as statements), so the function's result type is its slot. A
  context type is
  skipped only when it names a type parameter nobody has bound yet (the
  `T` of a callee's `Option[T]`). The type parameters of the
  declaration being lowered — its own and its receiver's — are known
  types, so `return None()` in
  `func (b Box[T]) Pick[U any](o Option[U]) Option[U]` lowers to
  `None[U]`, and so does an early `return None()` in a lambda whose
  slot is filled with `Option[U]`, and the lambda's trailing value once
  a `return` has filled it. Generic functions and generic methods
  behave the same way.
- For the **non-zero-arg call** path, `transformCallWithArgsCtx`
  consumes the top hint at dispatcher entry and invokes the same
  rewrite.
- For **function arguments** (context 3),
  `resolveExpectedFuncArgType` returns the declared param type
  verbatim for a non-FuncType param that names none of the callee's
  type parameters — every param of a non-generic function, and
  `d Option[Drag]` of `take[T any](d Option[Drag], v T)` whether the
  type arguments are explicit (`take[int](None(), 1)`) or inferred
  (`take(None(), 1)`) — so the argument-transform path can push it onto
  the stack. A param that names one (`d Option[T]`) is pushed with the
  call's type arguments substituted, once explicit type arguments or
  the other arguments fix them (`take2[int](None(), 1)`,
  `take2(None(), "x")`). Methods, generic methods and named arguments
  resolve their parameter types the same way. A positional argument of a
  struct constructor takes its field's type as the slot
  (`Pin(None(), 1)` for `struct Pin(D Option[Drag], N int)`), as a named
  argument does. A shorthand field declared `Immutable[T]` with no
  `val`/`var` keyword is recorded as `T`, so it takes a `T`, which the
  literal wraps once; a `var`, explicit `val` or block-form field declared
  `Immutable[T]` takes the `Immutable[T]`. A field
  type naming one of a generic struct's type parameters is used once that
  parameter is bound: by explicit type arguments
  (`Slot[string](None(), "x")`), or by the arguments when one of them
  fills a function-typed field (the pre-pass that types lambda
  arguments). Otherwise the other arguments do not bind it, unlike a
  function call's, so `Slot(None(), "x")` still needs `None[string]()`.
  A call that goes to the struct's companion `Apply` instead of building
  a literal (the argument count differs from the field count) takes
  `Apply`'s parameter types, and a case constructor
  (`Move(None())` for `case Move(D Option[Drag])`) its fields', when
  they name none of the type's type parameters.
- For a **generic struct construction**, the slot type completes the
  type arguments the fields leave open when it names the same struct
  (`structLiteralType`): `Tag("x")` for `struct Tag[T any](Name string)`
  is a `Tag[int]` as the value of a `Tag[int]` slot, and `Pair(1)` for
  `struct Pair[A any, B any](First A)` a `Pair[int, string]` as the value
  of a `Pair[int, string]` slot. The slot binds before the fields do, so
  an untyped constant takes its type (`Box(1)` in a `Box[int64]` slot is
  a `Box[int64]`), and it binds a lambda field's type parameters too
  (`Handler((x) => s"$x")` in a `Handler[int]` slot types `x` as `int`).
  A zero-argument construction (`Phantom()`, or `Cfg()` taking every
  field's default) is typed the same way. A slot type argument naming a
  type parameter nothing has bound binds nothing (`slotTypeArgs`).
  Every slot — an argument, a `val`, an assignment target, an expression
  body, a block's trailing value, a `return`, the branches of an if or
  match filling one, a lambda's result — pushes its type only for a
  construction or call that *is* the value (`consumesSlotType`, as for a
  tuple literal), so a construction nested in it, the receiver of a
  method called on it, or one bound to an unannotated `val` in the
  body, takes nothing from the slot's type. An alias of the struct
  (`type IntTag Tag[int]`) is followed. A type parameter neither source
  determines is an error with an annotation and an explicit-type-argument
  example (`val x Tag[int] = Tag(...)`, `Tag[int](...)`).
- For **tuple elements** (context 4 / context 2 with tuple return),
  `transformPrimary` takes the Tuple-shaped type of the slot the
  literal itself fills and pushes each per-slot type onto the stack for
  the duration of that element's transform.
- For **match arms** (context 5), each arm's expression — not just the
  first — is lowered against the slot type the match fills, as a
  result slot's value is.
- A **match or if-expression with no expected type** whose value is
  used (`val m = o match { … }`, `val m = if (b) Some(v) else None()`)
  has the type its arms or branches unify to, and that — not the
  matched value's type — types a bare `None()` among them. In
  `lowerBranches`, an
  arm that cannot be typed on its own (`None()` fails with E0018; a
  generic struct construction, companion `Apply` or generic function
  call with E0067) is lowered again, after the others, against the type
  they unify to. So inside `func pick[T any](o Option[int], v T) T`,
  `o match { case Some(_) => Some(v); case None() => None() }` is an
  `Option[T]` and the arm is `None[T]`, in either arm order, and
  `if (ok) Phantom[int]() else Phantom()` is a `Phantom[int]`. When the
  other arms unify to no fully known type, the arm's error is reported.
  A body with its own result
  slot inside an arm (a lambda, a match or if with an expected type)
  is unaffected.

If none of the contexts supplies a concrete type and the constructor
is a sealed variant of a generic parent, the transpiler fails fast
with [`GALA-E0018`](errors/GALA-E0018.md) at the offending call — it
does **not** silently emit an untyped `Variant{}` literal that Go
would later reject with an obscure deduction error far from the
source. This covers a variant called with arguments that do not carry
the parameter too: `val x = Failure(err)` or `Left("x")` with nothing
naming the other side (`tryTransformCompanionApplyOrStructCtor`). A
sibling branch still types it, as for `None()`:
`val x = if (ok) Success(1) else Failure(err)` is a `Try[int]`. The
sealed-variant gate (`isSealedVariantTypeName`) splits any
package qualifier off the name and passes it as the lookup scope: the
zero-arg path derives the name from `getBaseTypeName`, which keeps the
selector for dot-imported / std variants (`std.None`), while
sealed-variant metadata is registered under the bare case name.
Matching the qualified `std.None` against the unqualified metadata
names found nothing, so the guard never fired for `std.None()` and an
uninstantiated `std.None{}.Apply()` (invalid Go) was emitted instead of
the diagnostic. Passing the qualifier as scope (rather than searching
every package) also keeps the check precise when two packages declare
a sealed case of the same name.

### Limitations

The match-arm path (context 5) currently propagates a single type
only when the match expression is itself the immediate value of one
of the surrounding contexts. Arms inside a match used purely as a
side-effect dispatch still rely on per-arm inference.

### Pointers

| File | Role |
|------|------|
| `transformer/expected_arg_stack.go` | Push/peek/consume primitives + the idempotent-unwind contract |
| `transformer/calls.go::injectSealedVariantTypeArgs` | Rewrites `Variant(...)` → `Variant[Args]` when expected is the sealed parent |
| `transformer/calls.go::applyCallSuffix` (zero-arg branch) | Peeks/consumes the top hint for `Variant()`; emits `GALA-E0018` when no signal pins the parameter |
| `transformer/calls.go::transformCallWithArgsCtx` | Consumes the top hint for `Variant(arg, …)` |
| `transformer/call_context.go::resolveExpectedFuncArgType` | Surfaces non-FuncType param types that name none of the callee's type parameters |
| `transformer/match.go::lowerBranches` | Types a match arm or if branch with no expected type from its siblings |
| `transformer/constructors.go::transformPrimary` (paren/tuple case) | Pushes per-element expected type for tuple literals |
| `transformer/declarations.go::transformValDeclaration` / `transformVarDeclaration` | Pushes the explicit declared type before transforming RHS |
| `transformer/postfix.go::buildMatchExpressionFromClauses` | Promotes a pending slot type to `returnSlot.typ` for arm bodies |

---

## `inout` Parameters

An `inout x T` parameter has two types, and inference uses each where it
applies:

- **In the signature it is `Ptr[T]`.** The analyzer records the parameter's
  type as `Ptr[T]` (with `InoutParams` marking it), so an argument `&place`, a
  `Ptr[T]`, checks against it like any `Ptr` parameter. A function type
  `func(inout T)` has the parameter type `Ptr[T]` and records it as `inout`
  (`FuncType.Inout`): it is a type of its own, distinct from `func(Ptr[T])`,
  though both are Go's `func(*T)`. A function whose parameter is not `inout`
  does not fill a `func(inout T)` slot (GALA-E0113).
- **In the body it is `T`.** The binding is in scope as the `Ptr[T]` of its Go
  parameter, and each read is the dereference `(*x)`, whose type is `T`. So
  `val y = x` infers `T`, `x.f` is a field of `T`, and the right side of
  `x = e` is lowered against `T`: `o = None()` takes `Option[int]` from an
  `inout o Option[int]`, as a sealed case or a generic constructor would from
  a `var` of that type.
- **An untyped lambda parameter** `(inout k) => …` takes its `T` from a
  `func(inout T)` slot; in a slot whose parameter is not `inout` it is
  GALA-E0111.

---

## Untyped Constants in Immutable Slots

An untyped numeric constant takes the type of the slot it initialises, exactly
as a Go assignment converts it: `Entry(0)` for a field declared `int64`,
`p.Copy(ratio = 0.5)` for a `float32` field, `(1, 2)` returned as
`Tuple[int64, float32]`. Immutable slots are stored as `Immutable[T]`, and Go
infers `NewImmutable`'s `T` from its argument, where an untyped constant
collapses to its default type (`int`, `float64`, `rune`). So every site that
wraps a value for a slot whose type it knows goes through one helper,
`newImmutableFor` (`transformer/constructors.go`), which spells the slot type
(`std.NewImmutable[int64](0)`) whenever that default differs.

A Go package's untyped constant is untyped in Go exactly as a literal is, so
`math.MinInt8`, `math.Pi` and constant arithmetic over them (`math.MaxInt8 -
1`) follow the same rule; the analyzer records which Go constants are untyped
(`GoTypeInfo.UntypedConstants`). A typed constant such as `time.Second` keeps
its own type.

A package `val` is no constant: `val Limit = 2` is an `int`, the type of its
value, wherever it is read. A generic call whose type parameter one argument
binds to `int` from it and another to `float64` (`both(Limit, z)` for
`both[T any](a T, b T)`) is GALA-E0152, as Go infers one type for `T`.

A slot counts as numeric when its type is a predeclared numeric type, a GALA
type declared over one (`type Millis int64`, through alias chains, including
one declared further down the file), an opaque type over one
(`opaque type UserID int64`), or a Go named numeric type (`time.Duration`). The sites are the struct constructor (positional, named,
composite literal, field defaults), Copy overrides, and tuple literals with an
expected element type (return position, call argument, typed `val`, struct
field). Only the slot the tuple literal itself fills counts: a local
`val t = (1, 2)` inside a function returning `Tuple[int64, int64]` is still a
`Tuple[int, int]`. A bare `nil` always takes the slot's declared type.

Parameter defaults follow the same rule at analysis time: `func f(ms Millis =
12)` is accepted because `Millis` is declared over `int64` (as an alias or as
an opaque type), while
`ms Millis = "soon"` is still GALA-E0014.

---

## Opaque Types

`opaque type UserID int64` declares a distinct type (see
[Opaque Types](GALA.MD#opaque-types)). Inference treats it as a type of its
own and never as its underlying type:

- A conversion `UserID(n)` (or `billing.UserID(n)`) has type `UserID`; an
  arithmetic expression over a `UserID` and an untyped constant (`id + 1`) has
  type `UserID`, the governing operand's type.
- The opaque type never enters the alias tables, so unification and method
  lookup compare it by name: `UserID`, `int64` and
  `OrderID` never unify. A generic call over `UserID` values instantiates its
  type parameter with `UserID` (`ArrayOf(UserID(1))` is an `Array[UserID]`).
- Its methods are the ones declared on it — in GALA, or in a hand-written `.go`
  file of the package — plus the generated `Hash() uint32` and, for an ordered
  underlying type, `Compare(other UserID) int`. Nothing is inherited from the
  underlying type.
- Only three consumers look through it to the underlying type: the untyped
  constant rule above (a slot of an opaque type over a numeric type is
  numeric), the JSON / YAML codec (which writes the underlying scalar), and
  the Sendable/Shareable check (an opaque scalar is shareable).
- In the pattern `case UserID(n)`, `n` has the underlying type (`int64`).
- A phantom-typed opaque type's instantiations are different types:
  `Id[User]` and `Id[Order]` never unify. Type arguments are compared as the
  types they resolve to (through aliases and import aliases); one that is
  still open (a type parameter of the enclosing declaration) matches any, and
  a pattern naming an instantiation, `case Id[User](n)`, checks it at run
  time there.

Where a slot's type is known — an argument, a typed `val` / `var`, an
assignment, a return, a constructor field — a value whose type is the opaque
type's underlying type, or another opaque type, is
[GALA-E0064](errors/GALA-E0064.md). The check compares the slot type with the
inferred type of the lowered expression, follows aliases and Go named types to
the scalar at the bottom on both sides, and stands down for an untyped
constant expression (literals and operators over them), for `any`, an
interface or a type parameter, and wherever either type is unknown; Go's own
assignability check stays the backstop.

---

## Downward Inference for Generic Function Phantom Type Parameters

The same problem arises for a generic **free function** whose type parameter
appears only in its **return type**, never in a parameter — a *phantom*
result-only param. The canonical case is an error-only constructor for a
two-parameter type:

```gala
// `A` is phantom: it appears in the return type but in no parameter.
func invalidOf[E any, A any](err E) Validated[E, A] = Invalid(ArrayOf(err))

func vName(s string) Validated[string, string] =
    if (s != "") Valid(s) else invalidOf("name required")
```

`E` is inferable from the argument, but `A` is not — there is no value of
type `A` at the call site to pin it against. Go's own type inference cannot
recover it either, so emitting the call verbatim (`invalidOf("…")`) produces
Go that fails to compile with `cannot infer A`. That would violate the
"generate concrete types, or fail with an error" rule by silently emitting
un-compilable output.

### Propagation mechanism

`transformCallWithArgsCtx` resolves the call's type parameters in two steps,
via `injectFuncPhantomTypeArgs` (`transformer/type_inference.go`), just before
the verbatim-call fallback:

1. **From arguments.** Unify each declared parameter type against the
   corresponding argument type, accumulating a partial substitution map. If
   this already determines *every* type parameter, the call is left unchanged
   so Go's own inference keeps producing the existing output — no explicit args
   are injected.
2. **From the expected type.** Otherwise, unify the function's declared return
   type against the expected type to fill the remaining (phantom) params. The
   expected type is the type of the slot the call fills, the hint on the
   `expectedArgTypes` stack (consumed at dispatcher entry — e.g. an argument
   slot, a `val` with a declared type, or a `bind` block's trailing value). A
   result slot pushes it only for a call that is the result value
   (`consumesSlotType`), as for a construction: `val raw = parse()` in a
   function returning `Option[string]` takes nothing from that result type.

The call target is rewritten into an explicit instantiation
(`invalidOf[string, string]("…")`) when every type parameter resolves to a
concrete type. A phantom param the slot does not determine is
[GALA-E0067](errors/GALA-E0067.md), with the same annotation and
explicit-type-argument hint as a construction's, since Go could never infer
it. An if or match branch takes it from its siblings (see above). So is an
argument-bound param GALA cannot type (an argument whose type is unknown), as
the call must then spell every type argument. The rewrite is skipped entirely
when arguments alone suffice.

This mirrors the sealed-variant mechanism above (`injectSealedVariantTypeArgs`)
— both propagate an expected type downward to pin a parameter the call's own
arguments cannot — but applies to any generic function rather than only
sealed-case constructors.

### Pointers

| File | Role |
|------|------|
| `transformer/type_inference.go::injectFuncPhantomTypeArgs` | Fills phantom function type params from args + the slot type; wraps the target in explicit type args when all resolve, reports GALA-E0067 when a phantom one does not |
| `transformer/calls.go::transformCallWithArgsCtx` | Invokes the fill just before the verbatim-call fallback, passing the consumed call-site hint |

---

## Type-Parameter Constraints

A constraint is a type, recorded in the metadata as one
(`TypeParamConstraints map[string]transpiler.Type`), resolved in the declaring
package. Its type arguments may name parameters of the same list
(`[T any, C Seq[T, C]]`); they stay type parameters.

### Methods of a type parameter

A value whose type is a type parameter with an interface constraint has the
constraint's methods. Method lookup (`methodReceiverType`) replaces the
parameter with its constraint, type arguments included, so `xs.Rest()` on
`xs C` with `C Seq[T, C]` is typed by `Seq`'s `Rest() C`, with `Seq`'s own
parameters substituted by `T` and `C`. The result is `C`, so a chain keeps
the type, and a lambda passed to `Keep(p func(T) bool)` is typed `func(T) bool`.

A parameter constrained by `any` or `comparable` has no methods: calling one is
[GALA-E0044](errors/GALA-E0044.md).

### Inferring a parameter from a constraint

`f(nums)` for `func f[T any, C Seq[T, C]](xs C)` binds `C` from the argument;
nothing binds `T` directly. As Go does, inference (`inferFromConstraints`)
then unifies each method the constraint requires with the same method of
`C`'s type argument: `Keep(p func(T) bool) C` against
`Keep(p func(int) bool) Nums` binds `T = int`. It repeats until nothing new is
bound, and runs both before the lambda arguments are lowered (so their
parameters are typed) and when the call's result type is computed, and binds a
generic struct's type arguments at a construction (`Box(nums)` for
`struct Box[T any, C Seq[T, C]](inner C)`).

When a lambda argument needs a parameter that only a constraint mentions and
the methods of the bound type argument do not determine it (no method
mentions it, or the type has no GALA metadata), the call is
[GALA-E0104](errors/GALA-E0104.md), with the type arguments to write. With the
call's type arguments known, each one must implement its constraint,
instantiated with them; one that does not is
[GALA-E0100](errors/GALA-E0100.md).

### Pointers

| File | Role |
|------|------|
| `analyzer/collect_native.go::resolveConstraints` | Resolves a declaration's constraint texts to types |
| `transformer/type_params.go::typeParamConstraint` | The constraint whose methods a type parameter's value has |
| `transformer/constraint_inference.go` | Inference from constraints, GALA-E0100 on type arguments, GALA-E0104 |

---

## Alternative Patterns

An alternative pattern `p1 | p2` ([GALA.MD](GALA.MD#alternative-patterns)) is typed one alternative at a time:

- **Each alternative is matched against the subject's type**, as a whole pattern would be, so `case Some(1 | 2)` types both `1` and `2` against `Option[int]`'s element and `case 1 | "a"` on an `int` fails on `"a"`.
- **Nothing is bound**, so the arm's guard and body see no new names and the arm's result type comes from its body alone.
- **Exhaustiveness and variant arity count each alternative**: `case Circle(_) | Rect(_, _)` covers both variants, and a wrong field count in either one is GALA-E0004.

`transformer/alternative_pattern.go` splits the pattern and lowers each alternative through the ordinary pattern path.

## Sealed Views

A match over a subject of type `V` whose `MatchView()` returns a sealed type `S` ([GALA.MD](GALA.MD#sealed-views)) is typed as a match over `S` when a case names a variant of `S`:

- **The view type is `MatchView`'s declared result**, with `V`'s type arguments substituted: `Found[string]` with `func (f Found[T]) MatchView() Option[T]` is matched as `Option[string]`.
- **Every case is typed against `S`**, so `case Some(n)` binds `n` as `S`'s element type, nested patterns read `S`'s fields, and exhaustiveness counts `S`'s variants.
- **A view is chosen only by a variant name.** A case naming a variant of `V`'s own sealed type, or no variant at all, keeps the match over `V`.
- **A sub-pattern of type `V` is typed the same way, on its own.** `Some(None)` against `Option[MaybeInt]` types `None` against `Option[int]`; a binding in another position stays `V`.

`transformer/sealed_view.go` recognizes the view and checks the cases; `buildMatchExpressionFromClauses` and `transformPartialFunctionLiteral` then lower the match against `subject.MatchView()`, `transformExpressionPatternWithType` lowers a sub-pattern against `field.MatchView()`, and the exhaustiveness check enumerates such a position by the view's variants.

## Go Type Inference

When the Go SDK is available (via `GOROOT` or `PATH`), the transpiler can infer types from Go standard library and third-party packages:

- **Function return types**: `os.TempDir()` → inferred as `string`
- **Method return types**: `strings.NewReader("hello").Len()` → inferred from Go method signature
- **Struct field types**: `req.URL.Host` → inferred as `string`

This enables seamless interop without explicit type annotations when calling Go functions.

### Go calls that return several results

A GALA expression is one value, so a call to a Go function with several results,
used as a value, is inferred as one GALA type built from the Go signature:

| Go results | Inferred GALA type | Example |
|---|---|---|
| `(T, error)` | `Try[T]` | `strconv.Atoi(s)` → `Try[int]` |
| `(A, B, error)` … up to 10 values and an `error` | `Try[Tuple[A, B]]` … `Try[Tuple10[...]]` | `net.SplitHostPort(a)` → `Try[Tuple[string, string]]` |
| `(A, B)` … up to 10 values | `Tuple[A, B]` … `Tuple10[...]` | `strings.Cut(s, "=")` → `Tuple3[string, string, bool]` |
| `error` only | `error` | `os.Remove(p)` → `error` |

- `Try(call)` and `Try(() => call)` over such a call infer the call's own type
  (`Try[T]`, never `Try[Try[T]]`); over a call returning only an `error`, Go or GALA, they infer `Try[Void]`, and
  so does `Try(f)` over a reference to such a function (`Try(file.Close)`).
- A binding of several names (`val a, err = goCall()`, `var …`, `a, err := …`)
  gives each name the type of its Go result — `a` is `T`, `err` is `error`.
- `val (a, b, c) = strings.Cut(...)` destructures the inferred Tuple; each name
  takes its component's type (`var (a, b, c)` likewise, as reassignable variables).
- Where the plain `T` is expected but the call's `Try[T]` or Tuple is given, the
  transpiler reports GALA-E0049 instead of inferring `T`.
- A GALA function or method declaring Go's result list (`func f() (int, error)`),
  and a value of a function type with several results, is called like a Go
  function with those results: `f()` infers `Try[int]`. The body of such a
  function is inferred against that value type.
- A lambda in the slot of a function type with several results is inferred
  against their GALA value. A result that is still a type parameter of a
  generic Go callee (`sync.OnceValues(f func() (T1, T2))`) is taken from the
  lambda's body: a body of type `Try[V]` gives `(V, error)`, a `TupleN` its N
  components, and Go infers the callee's type arguments from them.
- The body of a function, lambda or by-name argument Go calls with results
  ending in `error` is lowered against their `Try`, but each of its values (a
  `return`, the trailing value, each `if` branch and `match` arm, through any
  alias) may instead be the Tuple of every result, `Tuple[T, error]`
  (go_interop's `ResultsOf`): the body then gives Go each component as it is.
  A tuple literal of one element per result is inferred against that Tuple, so
  `(n, nil)` is a `Tuple[int, error]`. One body gives one kind; a value whose
  type the results cannot hold is GALA-E0134 (the value's type is checked:
  `Success(s)` takes its type argument from the slot, and Go reports its
  argument). A call of the function itself is its Try. An `(A, B)` result list
  is checked against its Tuple the same way.
- A lambda or by-name argument passed to a generic Go function whose results
  are still open (`sync.OnceValues`, a `func() (T, error)` parameter of a
  generic callee) is checked the same way, value by value. The first value
  that fixes an open result (a `Try[V]` fixes `(V, error)`, a Tuple each
  component it has a type for) decides its type; every later value is checked
  against it, and a tuple literal is inferred against the Tuple of the results
  fixed so far, so `runG(() => (4, nil))` is a `Tuple[int, error]` (the
  slot's `error` types the `nil`). A bare `nil` for a result nothing has fixed
  waits for a later `return`, the trailing value or a sibling branch to fix
  it; with none it is GALA-E0067. Go infers the type arguments from the
  lambda's results. A `Try` value's element must be the result's own type:
  `Try` has no covariance, so a `Try[*os.File]` value for `(io.Reader, error)`
  is GALA-E0134 (a Go call that is a whole expression body or by-name
  argument passes its results through instead).
- A by-name argument whose type is a function type, named
  (`type Getter func() (int, error)`) or not, and `nil`, are the function a
  `func() (A, B)` parameter takes: they are passed as they are, not lifted
  into a thunk.
- A Go call passed as the sole argument of a Go function whose parameters take
  its results one for one (`f(g())`, `ResultsOf(r.Read(p))`) passes them as
  they are, and each result binds the callee's type parameter at its position:
  `ResultsOf2(r.ReadLine())` infers `Tuple3[[]byte, bool, error]`. The rule
  applies to non-variadic Go callees with two or more parameters; a GALA
  function does not take a Go call's results this way.

Go type inference is optional — if the Go SDK is not found, transpilation still succeeds but Go type resolution is disabled (a warning is printed to stderr).

### GOROOT discovery (`findGOROOT` in `internal/transpiler/analyzer/go_types.go`)

The transpiler resolves the Go SDK in this priority order:

1. **Hermetic Bazel SDK** — when running inside a Bazel action, the SDK that
   `rules_go` materializes in the execution root (`external/<…go_sdk…>/`) is
   preferred. This keeps type inference on the exact Go version Bazel compiles the
   generated code with, instead of whatever `go` is installed on the host.
2. `GOROOT` environment variable (e.g. via `--goroot` / `--action_env=GOROOT`).
3. `runtime.GOROOT()` of the running binary.
4. Walking up from the running binary to a Go SDK layout.
5. A `go` binary on `PATH`. Symlinks are resolved (so a Homebrew `go`, which links
   into `…/Cellar/go/<ver>/libexec`, derives the correct root), with `go env
   GOROOT` as an authoritative fallback.

Standalone `gala build` skips step 1 (no Bazel execution root) and uses the host
Go discovered in steps 2–5. An SDK from steps 3–5 is then checked against the
toolchain the build really uses: every go.mod GALA generates says `go 1.25`, so
the go command switches to a newer toolchain when its own Go is older, and to
whatever toolchain `GOTOOLCHAIN` names, newer or older. Unless the go command
surely builds with its own toolchain (`toolchainMaySwitch`), `switchedGoRoot`
runs `go env GOROOT` in a temporary module with that go line and reads the SDK
it reports, warning when that SDK is older than Go 1.25. A `GOROOT` set
explicitly (step 2) is used as given.

---

## Limitations and Edge Cases

- **String-based matching**: Type checks rely heavily on string prefixes and names, which can be fragile when dealing with type aliases or complex generic types.
- **Recursive Unwrapping**: `unwrapImmutable` currently performs only one level of unwrapping. But multiple wrapping should never happen in the first place.
- **Partial inference**: When synthesis fails it returns `NilType`. Callers must handle that case, by another route or a coded error.
- **Generic alias without type arguments**: aliases resolve to their target
  as expected types, except a generic alias written without type arguments,
  which names no type — a lambda converted with a bare `Conv(…)` is GALA-E0033
  (see
  [Downward Inference for Generic Sealed-Type Case Constructors](#downward-inference-for-generic-sealed-type-case-constructors)).

---

## Key Files

| File | Purpose |
|------|---------|
| `transformer/types.go` | Synthesis entry point (`getExprTypeName`) |
| `transformer/type_inference.go`, `transformer/type_inference_calls.go` | Synthesis walk (`getExprTypeNameManual`), generic call type-argument inference |
| `transformer/expressions.go` | Check mode (`slot`, `lowerAgainst`) |
| `transformer/return_slot.go`, `transformer/expected_arg_stack.go` | Result and argument slots for downward inference |
| `transformer/scope.go` | Type resolution (`getType`) |
