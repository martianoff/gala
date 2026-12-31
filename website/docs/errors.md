---
layout: default
title: "GALA Compiler Error Codes — Complete Reference (GALA-E0001 to GALA-E0048)"
description: "Every GALA compile-time error code explained: what it means, the code that triggers it, the exact compiler message, and how to fix it. Searchable reference for GALA-E0001 through GALA-E0048."
keywords: "gala error codes, gala compiler errors, gala-e0001, gala-e0038, gala-e0039, gala-e0040, gala-e0041, gala semantic error, gala transpiler error, gala compile error reference, golang transpiler error codes"
permalink: /docs/errors/
last_modified_at: 2026-12-17
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / Error Codes</p>

# GALA Compiler Error Codes

Every semantic error the GALA transpiler emits carries a stable error code of the form `GALA-Exxxx`. Codes are opaque identifiers — they never change meaning across releases, so tools, tests, CI checks, and documentation can link against them.

If the compiler handed you a code, find it in the table below and jump straight to the page for it.

---

## Anatomy of a GALA error

`gala build`, `gala run`, and `gala transpile` print a framed diagnostic:

```
error[GALA-E0002]: non-exhaustive match: missing cases: Blue
  --> main.gala:10:5
   |
10 |     case Red()   => "red"
   |     ^^^^ add the missing variant cases, or add a `case _ => ...` defa…
   |
   = hint: add the missing variant cases, or add a `case _ => ...` default to cover them
```

| Part | Meaning |
|------|---------|
| `error[GALA-E0002]` | The stable code. Search it here, or grep for it in CI output. |
| header text | What invariant was violated. |
| `--> main.gala:10:5` | File, line, and column of the offending token. |
| `^^^` | The span of the offending token, with a condensed hint beside it. |
| `= hint: …` | The full remediation hint. Not every code emits one. |

Diagnostics raised before a source position is known — package resolution and the type-inference engine — print the header and hint with no frame.

Batch analysis and your editor show the same diagnostic in a terse single-line form, because the language server consumes that shape:

```
Error transpiling main.gala: [SemanticError GALA-E0002] main.gala:10:4 non-exhaustive match: missing cases: Blue (hint: add the missing variant cases, or add a `case _ => ...` default to cover them)
```

Same code, same message; the column is zero-based in the terse form. See [Compiler DX](/features/compiler-dx/) for more on the diagnostic renderer.

---

## All error codes

| Code | What it means | Category |
|------|---------------|----------|
| [GALA-E0001](/docs/errors/gala-e0001/) | Recursive `Immutable[T]` wrap | Immutability |
| [GALA-E0002](/docs/errors/gala-e0002/) | Non-exhaustive match on a sealed type | Pattern matching |
| [GALA-E0003](/docs/errors/gala-e0003/) | Match expression missing a default case | Pattern matching |
| [GALA-E0004](/docs/errors/gala-e0004/) | Sealed variant pattern binds the wrong number of fields | Pattern matching |
| [GALA-E0005](/docs/errors/gala-e0005/) | Extractor has no `Unapply` method | Pattern matching |
| [GALA-E0006](/docs/errors/gala-e0006/) | Multiple default cases in one match | Pattern matching |
| [GALA-E0007](/docs/errors/gala-e0007/) | Slice literal `[]T{…}` is not a GALA construct | Collections |
| [GALA-E0008](/docs/errors/gala-e0008/) | Map literal `map[K]V{…}` is not a GALA construct | Collections |
| [GALA-E0009](/docs/errors/gala-e0009/) | Unrecognized pattern syntax (transpiler bug) | Internal |
| [GALA-E0010](/docs/errors/gala-e0010/) | Sibling `.gala` files declare different package names | Packages |
| [GALA-E0011](/docs/errors/gala-e0011/) | Type redefined in the same package | Declarations |
| [GALA-E0012](/docs/errors/gala-e0012/) | Method redefined on the same type | Declarations |
| [GALA-E0013](/docs/errors/gala-e0013/) | Non-defaulted parameter follows a defaulted one | Declarations |
| [GALA-E0014](/docs/errors/gala-e0014/) | Default value type does not match the parameter type | Declarations |
| [GALA-E0015](/docs/errors/gala-e0015/) | Bare `return` inside a value-producing match | Pattern matching |
| [GALA-E0017](/docs/errors/gala-e0017/) | Internal transpiler panic | Internal |
| [GALA-E0018](/docs/errors/gala-e0018/) | Cannot infer the type parameter of a sealed variant constructor | Type inference |
| [GALA-E0019](/docs/errors/gala-e0019/) | Empty parenthesized expression `()` used as a value | Expressions |
| [GALA-E0020](/docs/errors/gala-e0020/) | Package not found | Packages |
| [GALA-E0023](/docs/errors/gala-e0023/) | Undefined variable | Type inference |
| [GALA-E0025](/docs/errors/gala-e0025/) | Unresolved cross-package symbol (missing import) | Packages |
| [GALA-E0026](/docs/errors/gala-e0026/) | Ambiguous sealed-variant reference across dot imports | Packages |
| [GALA-E0027](/docs/errors/gala-e0027/) | Top-level function redeclared in the same package | Declarations |
| [GALA-E0028](/docs/errors/gala-e0028/) | Type alias redeclared in the same package | Declarations |
| [GALA-E0029](/docs/errors/gala-e0029/) | Interface lists two method specs with the same name | Declarations |
| [GALA-E0030](/docs/errors/gala-e0030/) | Struct declares two fields with the same name | Declarations |
| [GALA-E0031](/docs/errors/gala-e0031/) | Sealed type lists two cases with the same name | Declarations |
| [GALA-E0032](/docs/errors/gala-e0032/) | Two dot-imported packages export the same identifier | Packages |
| [GALA-E0033](/docs/errors/gala-e0033/) | Lambda parameter has no type and none can be inferred | Type inference |
| [GALA-E0034](/docs/errors/gala-e0034/) | Function/struct parameter has no declared type | Declarations |
| [GALA-E0035](/docs/errors/gala-e0035/) | Bare Go builtin (`len`, `append`, `panic`, …) called as a function | Go surface |
| [GALA-E0036](/docs/errors/gala-e0036/) | Bare Go statement keyword (`defer`, `go`, `select`, …) | Go surface |
| [GALA-E0037](/docs/errors/gala-e0037/) | Non-shareable value crosses a goroutine boundary | Concurrency safety |
| [GALA-E0038](/docs/errors/gala-e0038/) | Invalid escape sequence in a string literal | Literals |
| [GALA-E0039](/docs/errors/gala-e0039/) | Bare variant name in a match pattern | Pattern matching |
| [GALA-E0040](/docs/errors/gala-e0040/) | Go slice or map type in an expression | Go surface |
| [GALA-E0041](/docs/errors/gala-e0041/) | Import of an internal package from outside its tree | Packages |
| [GALA-E0042](/docs/errors/gala-e0042/) | Lambda parameter is not parenthesized | Syntax |
| [GALA-E0043](/docs/errors/gala-e0043/) | Type name called as a constructor | Collections |
| [GALA-E0044](/docs/errors/gala-e0044/) | Type has no such method | Types |
| [GALA-E0045](/docs/errors/gala-e0045/) | Missing required field in struct construction | Declarations |
| [GALA-E0046](/docs/errors/gala-e0046/) | Package already imported | Packages |
| [GALA-E0047](/docs/errors/gala-e0047/) | `if` takes no initializer statement | Go surface |
| [GALA-E0048](/docs/errors/gala-e0048/) | Method on an alias to a non-local type | Declarations |
| [GALA-E0049](/docs/errors/gala-e0049/) | A Go call's Try or Tuple used as its plain value | Types |
| [GALA-E0050](/docs/errors/gala-e0050/) | Codec field type has no encoding | Types |
| [GALA-E0051](/docs/errors/gala-e0051/) | Illegal character in source (invalid UTF-8, NUL, stray byte order mark) | Literals |
| [GALA-E0052](/docs/errors/gala-e0052/) | Function declared inside a function body | Declarations |
| [GALA-E0053](/docs/errors/gala-e0053/) | Pointer method on a copy of a value that must not be copied | Immutability |
| [GALA-E0054](/docs/errors/gala-e0054/) | Value called as a function | Types |
| [GALA-E0055](/docs/errors/gala-e0055/) | Go keyword used as a name | Go surface |
| [GALA-E0056](/docs/errors/gala-e0056/) | Malformed tuple destructuring | Declarations |
| [GALA-E0057](/docs/errors/gala-e0057/) | Validate method with the wrong signature on a struct a codec decodes | Types |
| [GALA-E0058](/docs/errors/gala-e0058/) | Generated codec metadata named in GALA code | Types |
| [GALA-E0059](/docs/errors/gala-e0059/) | `break` or `continue` cannot reach its loop | Control flow |
| [GALA-E0060](/docs/errors/gala-e0060/) | `val _ =` binds nothing | Declarations |
| [GALA-E0061](/docs/errors/gala-e0061/) | Sealed variant used as a type | Types |
| [GALA-E0062](/docs/errors/gala-e0062/) | Opaque type over a type it cannot be declared over | Types |
| [GALA-E0063](/docs/errors/gala-e0063/) | Direct conversion between two opaque types | Types |
| [GALA-E0064](/docs/errors/gala-e0064/) | Opaque type used without a conversion | Types |
| [GALA-E0065](/docs/errors/gala-e0065/) | Opaque-type pattern with the wrong number of sub-patterns | Types |
| [GALA-E0066](/docs/errors/gala-e0066/) | Declaration collides with a dot import | Declarations |
| [GALA-E0067](/docs/errors/gala-e0067/) | Type argument cannot be inferred | Types |
| [GALA-E0068](/docs/errors/gala-e0068/) | Match or if-expression value has no type | Type inference |
| [GALA-E0069](/docs/errors/gala-e0069/) | `return` in a match or if-expression whose value is used | Control flow |
| [GALA-E0071](/docs/errors/gala-e0071/) | Invalid alternative pattern | Pattern matching |
| [GALA-E0072](/docs/errors/gala-e0072/) | Sealed variant with too many fields | Pattern matching |
| [GALA-E0073](/docs/errors/gala-e0073/) | Invalid named sub-pattern | Pattern matching |
| [GALA-E0074](/docs/errors/gala-e0074/) | Invalid default case | Sealed types |
| [GALA-E0075](/docs/errors/gala-e0075/) | No default value | Types |
| [GALA-E0076](/docs/errors/gala-e0076/) | Address of an immutable value | Immutability |
| [GALA-E0077](/docs/errors/gala-e0077/) | Type holds itself by value | Types |
| [GALA-E0078](/docs/errors/gala-e0078/) | Invalid interface literal | Declarations |
| [GALA-E0079](/docs/errors/gala-e0079/) | Invalid sealed-view match | Pattern matching |
| [GALA-E0080](/docs/errors/gala-e0080/) | Pointer that may be nil where a Ptr is needed | Types |
| [GALA-E0081](/docs/errors/gala-e0081/) | Field and method of one name | Declarations |
| [GALA-E0082](/docs/errors/gala-e0082/) | Wrong number of arguments | Declarations |
| [GALA-E0083](/docs/errors/gala-e0083/) | Unexported method of another package | Sealed types |
| [GALA-E0084](/docs/errors/gala-e0084/) | Values that cannot be compared with == | Types |
| [GALA-E0085](/docs/errors/gala-e0085/) | Struct tag on a field | Go surface |
| [GALA-E0086](/docs/errors/gala-e0086/) | Type parameter on an interface method | Declarations |
| [GALA-E0087](/docs/errors/gala-e0087/) | Name is both a std type and a dot-imported value | Packages |
| [GALA-E0088](/docs/errors/gala-e0088/) | Parameter with no name | Declarations |
| [GALA-E0089](/docs/errors/gala-e0089/) | Case guard is not a bool | Pattern matching |
| [GALA-E0090](/docs/errors/gala-e0090/) | Anonymous Go struct type with an unexported field would have to be written | Go surface |
| [GALA-E0091](/docs/errors/gala-e0091/) | Constant does not fit its type | Types |
| [GALA-E0092](/docs/errors/gala-e0092/) | Copy names a field the sealed value cannot have | Sealed types |
| [GALA-E0093](/docs/errors/gala-e0093/) | Method replaces a generated one with another signature | Sealed types |
| [GALA-E0094](/docs/errors/gala-e0094/) | Default value reads a later parameter | Functions |
| [GALA-E0097](/docs/errors/gala-e0097/) | Identifier uses a reserved prefix (`_gala_` or `GALA_`) | Declarations |
| [GALA-E0098](/docs/errors/gala-e0098/) | Field default reads a field | Declarations |
| [GALA-E0099](/docs/errors/gala-e0099/) | Pointer used where the value is expected | Types |
| [GALA-E0100](/docs/errors/gala-e0100/) | Type does not implement the interface it is used as | Types |
| [GALA-E0101](/docs/errors/gala-e0101/) | Error return discarded in a void lambda | Functions |
| [GALA-E0102](/docs/errors/gala-e0102/) | Unused local val or var | Declarations |
| [GALA-E0103](/docs/errors/gala-e0103/) | Function type used as a value | Types |
| [GALA-E0104](/docs/errors/gala-e0104/) | Type parameter only a constraint determines cannot be inferred | Types |
| [GALA-E0105](/docs/errors/gala-e0105/) | Positional argument after a named argument | Functions |
| [GALA-E0106](/docs/errors/gala-e0106/) | Type named like a Go predeclared type, builtin function or std | Declarations |
| [GALA-E0107](/docs/errors/gala-e0107/) | Declaration named like a Go builtin that hand-written Go refers to | Declarations |
| [GALA-E0108](/docs/errors/gala-e0108/) | A type's own Equal passes its type to a comparable type parameter | Types |
| [GALA-E0109](/docs/errors/gala-e0109/) | A type pattern tests for an interface a type has only through free functions | Types |
| [GALA-E0110](/docs/errors/gala-e0110/) | Pointer method that changes its receiver, called on a value that cannot be addressed | Immutability |
| [GALA-E0111](/docs/errors/gala-e0111/) | An `inout` argument is not `&` of a mutable place | Ownership |
| [GALA-E0112](/docs/errors/gala-e0112/) | One call lends overlapping `inout` places | Ownership |
| [GALA-E0113](/docs/errors/gala-e0113/) | An `inout` place escapes its call | Ownership |
| [GALA-E0114](/docs/errors/gala-e0114/) | An `inout`-receiver method called on a value that is not a mutable place | Ownership |
| [GALA-E0115](/docs/errors/gala-e0115/) | An `inout` place used inside `Try` | Ownership |
| [GALA-E0116](/docs/errors/gala-e0116/) | An `inout` interface method implemented without an `inout` receiver | Ownership |
| [GALA-E0117](/docs/errors/gala-e0117/) | Go function literal written as a value | Go surface |
| [GALA-E0118](/docs/errors/gala-e0118/) | `use` of a value with no Close method, or whose Close is a field or takes parameters | Declarations |
| [GALA-E0119](/docs/errors/gala-e0119/) | Go directive (`//go:embed`, `//go:build`, ...) in a GALA file | Go surface |
| [GALA-E0120](/docs/errors/gala-e0120/) | Import that nothing in the file refers to | Packages |
| [GALA-E0121](/docs/errors/gala-e0121/) | Go `const` declaration | Go surface |
| [GALA-E0122](/docs/errors/gala-e0122/) | Go declaration group (`var ( ... )`, `type ( ... )`) | Go surface |
| [GALA-E0123](/docs/errors/gala-e0123/) | Go `switch` statement | Go surface |
| [GALA-E0124](/docs/errors/gala-e0124/) | Go type assertion `x.(T)` | Go surface |
| [GALA-E0125](/docs/errors/gala-e0125/) | Go type with no GALA spelling (`interface{}`, `[N]T`) | Go surface |
| [GALA-E0126](/docs/errors/gala-e0126/) | Go embedded struct field or interface | Go surface |
| [GALA-E0127](/docs/errors/gala-e0127/) | Go type-set constraint (`int \| float64`, `~int`) | Go surface |
| [GALA-E0128](/docs/errors/gala-e0128/) | Go slice expression `s[i:j]` | Go surface |
| [GALA-E0129](/docs/errors/gala-e0129/) | Go label, or labeled `break` / `continue` | Go surface |
| [GALA-E0130](/docs/errors/gala-e0130/) | Go named results | Go surface |
| [GALA-E0131](/docs/errors/gala-e0131/) | Go grouped type parameters `[K, V any]` | Go surface |
| [GALA-E0132](/docs/errors/gala-e0132/) | Go multiple return `return a, b` | Go surface |
| [GALA-E0133](/docs/errors/gala-e0133/) | `range` over a GALA type (a collection or struct) | Collections |
| [GALA-E0134](/docs/errors/gala-e0134/) | A Go-results body gives neither the Try nor the Tuple of its results | Types |
| [GALA-E0135](/docs/errors/gala-e0135/) | A parameter or field default that depends on itself | Declarations |
| [GALA-E0136](/docs/errors/gala-e0136/) | Argument given more than once | Declarations |
| [GALA-E0137](/docs/errors/gala-e0137/) | A `_` inside an interpolated string | Functions |
| [GALA-E0138](/docs/errors/gala-e0138/) | Spread `xs...` of a value that is not a Go slice of the variadic parameter's element type | Collections |
| [GALA-E0139](/docs/errors/gala-e0139/) | A read of `_`: a `_` binding, an unbound `_`, or `_++` and `_ += x` | Functions |
| [GALA-E0141](/docs/errors/gala-e0141/) | A case after a case that matches every value | Pattern matching |
| [GALA-E0142](/docs/errors/gala-e0142/) | `range` over a type parameter whose constraint has no core type | Collections |
| [GALA-E0143](/docs/errors/gala-e0143/) | A Go type of an internal package that the generated Go would have to write | Go surface |
| [GALA-E0144](/docs/errors/gala-e0144/) | A constructor (a case with fields, `Some`, a companion) read as a value without being called | Pattern matching |
| [GALA-E0145](/docs/errors/gala-e0145/) | A local val or var declared again in the scope that already declares its name | Declarations |
| [GALA-E0146](/docs/errors/gala-e0146/) | A method's type argument other than its receiver's, for a type parameter the method names like the receiver's | Type inference |
| [GALA-E0147](/docs/errors/gala-e0147/) | A member of the pattern's type read through a wildcard typed pattern's name on an `any` or type-parameter subject | Pattern matching |
| [GALA-E0148](/docs/errors/gala-e0148/) | A package type a generated lambda parameter or type argument would write where a type parameter of the same name hides it | Type inference |
| [GALA-E0149](/docs/errors/gala-e0149/) | A value of a concrete type where a type parameter, or a type built from one, is expected | Type inference |
| [GALA-E0150](/docs/errors/gala-e0150/) | A `var` written `Immutable[T]`, or an alias of it: a local or package-level `var`, or a `var` field | Immutability |
| [GALA-E0151](/docs/errors/gala-e0151/) | A Go type another package does not export that the generated Go would have to write, such as a lambda's parameter for a callback over it | Go surface |
| [GALA-E0152](/docs/errors/gala-e0152/) | Two arguments of a generic call that give one type parameter two different predeclared types, such as an `int` and a `float64` | Type inference |
| [GALA-E0153](/docs/errors/gala-e0153/) | `p.Copy(...)` on a pointer to a struct, used where the pointer's type is expected | Types |
| [GALA-E0154](/docs/errors/gala-e0154/) | A struct pattern that reads a field another package's struct does not export (`case shapes.Email(a, _)` for an `address` field) | Pattern matching |
| [GALA-E0155](/docs/errors/gala-e0155/) | An assignment, increment or decrement as an expression lambda's body, `(x) => total += x` | Syntax |
| [GALA-E0156](/docs/errors/gala-e0156/) | A value of one type where another is declared, such as an `Option[int]` for an `int`, or a lambda returning an `Option` to `Array.FlatMap` | Types |
| [GALA-E0157](/docs/errors/gala-e0157/) | A `return` with no value in a function or lambda that has a result | Control flow |
| [GALA-E0158](/docs/errors/gala-e0158/) | A `return` with a value in a function or lambda that has no result | Control flow |

Every code the compiler can emit now has a page. Codes are never renumbered and never change meaning, so a code you find in an old build log still means the same thing here.

Five codes are retired, and their numbers are not reused. **GALA-E0016** rejected a generic struct field named like another generic type of its package, such as `struct Box[T any](Mode Mode[T])`; such fields are accepted now. **GALA-E0070** rejected the read-only `ConstPtr` that `&x` of a `val` used to produce where an interface was expected; taking that address is now [GALA-E0076](/docs/errors/gala-e0076/). **GALA-E0021**, **GALA-E0022** and **GALA-E0024** belonged to a Hindley-Milner fallback engine that was removed; none of them ever reached a user.

---

## Codes you will not see in practice

Three codes exist in the compiler but no valid source reaches them. Each still has a page, because a stable code is worth documenting even when it is a backstop:

| Code | Why you will not see it |
|------|-------------------------|
| [GALA-E0009](/docs/errors/gala-e0009/) | Fires only if the grammar and the pattern transformer disagree — a transpiler bug. |
| [GALA-E0017](/docs/errors/gala-e0017/) | A recovered panic inside the transformer — a transpiler bug. |
| [GALA-E0026](/docs/errors/gala-e0026/) | Its precondition is a strict subset of [GALA-E0032](/docs/errors/gala-e0032/)'s, which is checked first. |

A type mismatch GALA is certain of is [GALA-E0156](/docs/errors/gala-e0156/) or [GALA-E0091](/docs/errors/gala-e0091/). Any other transpiles cleanly and surfaces from the **Go compiler** afterwards, pointing back at your `.gala` line.

---

## By category

**Pattern matching and sealed types** — [E0002](/docs/errors/gala-e0002/), [E0003](/docs/errors/gala-e0003/), [E0004](/docs/errors/gala-e0004/), [E0005](/docs/errors/gala-e0005/), [E0006](/docs/errors/gala-e0006/), [E0015](/docs/errors/gala-e0015/), [E0018](/docs/errors/gala-e0018/), [E0031](/docs/errors/gala-e0031/), [E0039](/docs/errors/gala-e0039/) bare variant name, [E0061](/docs/errors/gala-e0061/) a variant used as a type, [E0071](/docs/errors/gala-e0071/) an alternative pattern that binds a name, [E0072](/docs/errors/gala-e0072/) a variant with more than 10 fields, [E0073](/docs/errors/gala-e0073/) a malformed named sub-pattern, [E0074](/docs/errors/gala-e0074/) an invalid default case, [E0079](/docs/errors/gala-e0079/) a case that does not apply to a sealed view, [E0083](/docs/errors/gala-e0083/) a sealed type's private `is<Variant>` predicate called from another package, [E0089](/docs/errors/gala-e0089/) a case guard that is not a bool, [E0092](/docs/errors/gala-e0092/) a `Copy` of a field the sealed value cannot have, [E0093](/docs/errors/gala-e0093/) a sealed type's or struct's own `String`, or a sealed type's `is<Case>`, with another signature than the generated one, [E0141](/docs/errors/gala-e0141/) a case after one that matches every value, [E0144](/docs/errors/gala-e0144/) a constructor (a case with fields, `Some`, a companion) read as a value without being called, [E0147](/docs/errors/gala-e0147/) a member read through a wildcard typed pattern (`case t: Tuple[_, _]`) on an `any` or type-parameter subject, [E0154](/docs/errors/gala-e0154/) a struct pattern that reads another package's unexported field. Start with [Pattern Matching](/features/pattern-matching/) and [Sealed Types](/features/sealed-types/).

**Collections and Go interop** — [E0007](/docs/errors/gala-e0007/), [E0008](/docs/errors/gala-e0008/), [E0043](/docs/errors/gala-e0043/) type name called as a constructor, [E0049](/docs/errors/gala-e0049/) a Go call's Try or Tuple used as its plain value, [E0067](/docs/errors/gala-e0067/) a type argument nothing determines, often a Go package whose types were not loaded, [E0080](/docs/errors/gala-e0080/) a pointer that may be nil where a non-null `Ptr` is needed, [E0099](/docs/errors/gala-e0099/) a pointer where the value it points to is expected, [E0153](/docs/errors/gala-e0153/) a `Copy` through a pointer, a struct, where the pointer is expected, [E0133](/docs/errors/gala-e0133/) `range` over a collection or other GALA struct, [E0134](/docs/errors/gala-e0134/) a `(T, error)` body that gives neither a `Try` nor `ResultsOf`'s Tuple, [E0138](/docs/errors/gala-e0138/) a spread `xs...` of a collection or of a slice whose elements do not fit, [E0142](/docs/errors/gala-e0142/) `range` over a type parameter whose constraint has no core type. See [Collections](/features/collections/) and [Go Interop](/features/go-interop/).

**Declarations** — [E0011](/docs/errors/gala-e0011/), [E0012](/docs/errors/gala-e0012/), [E0013](/docs/errors/gala-e0013/), [E0014](/docs/errors/gala-e0014/), [E0034](/docs/errors/gala-e0034/), [E0045](/docs/errors/gala-e0045/) missing required struct field, [E0048](/docs/errors/gala-e0048/) method on an alias to a non-local type, [E0052](/docs/errors/gala-e0052/) named function inside a body, [E0056](/docs/errors/gala-e0056/) malformed tuple destructuring, [E0060](/docs/errors/gala-e0060/) `val _ =` that binds nothing, [E0066](/docs/errors/gala-e0066/) a declaration named like a dot-imported name, [E0077](/docs/errors/gala-e0077/) a type that holds itself by value, [E0078](/docs/errors/gala-e0078/) an invalid interface literal, [E0081](/docs/errors/gala-e0081/) a struct field and method of one name, [E0082](/docs/errors/gala-e0082/) a call with the wrong number of arguments, [E0086](/docs/errors/gala-e0086/) a type parameter on an interface method, [E0088](/docs/errors/gala-e0088/) a parameter with no name, [E0097](/docs/errors/gala-e0097/) a name starting with the reserved `_gala_` or `GALA_` prefix, [E0098](/docs/errors/gala-e0098/) a field default that reads a field, [E0102](/docs/errors/gala-e0102/) a local `val` or `var` nothing reads, [E0103](/docs/errors/gala-e0103/) a function type written where a value is expected, [E0106](/docs/errors/gala-e0106/) a type named like a Go predeclared type, builtin function or `std`, [E0135](/docs/errors/gala-e0135/) a default that depends on itself, [E0136](/docs/errors/gala-e0136/) an argument given more than once, [E0145](/docs/errors/gala-e0145/) a local `val` or `var` declared again in its scope.

**Redeclaration** — one name declared twice: [E0011](/docs/errors/gala-e0011/) types · [E0012](/docs/errors/gala-e0012/) methods · [E0027](/docs/errors/gala-e0027/) functions · [E0028](/docs/errors/gala-e0028/) type aliases · [E0029](/docs/errors/gala-e0029/) interface method specs · [E0030](/docs/errors/gala-e0030/) struct fields · [E0031](/docs/errors/gala-e0031/) sealed cases · [E0145](/docs/errors/gala-e0145/) local vals and vars in one scope. GALA has no overloading, so a second declaration is always a mistake.

**Type inference** — [E0018](/docs/errors/gala-e0018/), [E0023](/docs/errors/gala-e0023/), [E0033](/docs/errors/gala-e0033/), [E0044](/docs/errors/gala-e0044/) unknown method on a known type, [E0054](/docs/errors/gala-e0054/) a value that is not a function called as one, [E0068](/docs/errors/gala-e0068/) a match or if-expression whose value is used but has no type, [E0084](/docs/errors/gala-e0084/) `==` on values Go cannot compare, [E0091](/docs/errors/gala-e0091/) an untyped constant its type cannot hold (`x * 1.5` for an `int` x), [E0100](/docs/errors/gala-e0100/) a value whose type does not implement the interface it is used as, [E0104](/docs/errors/gala-e0104/) a type parameter only a constraint mentions that inference cannot bind, [E0108](/docs/errors/gala-e0108/) a type's own `Equal` that passes its type to a `comparable` type parameter, [E0109](/docs/errors/gala-e0109/) a type pattern for an interface a type has only through free functions, [E0146](/docs/errors/gala-e0146/) a method's type argument other than its receiver's for a type parameter named like the receiver's, [E0148](/docs/errors/gala-e0148/) a package type that a type parameter of the same name hides where the generated Go would write it, [E0149](/docs/errors/gala-e0149/) a value of a concrete type where a type parameter is expected, [E0152](/docs/errors/gala-e0152/) two arguments that give one type parameter two types (`both(Limit, z)`, an `int` and a `float64`), [E0156](/docs/errors/gala-e0156/) a value of one type where another is declared (`val n int = Some(1)`). See [Type Inference](/features/type-inference/).

**Opaque types** — [E0062](/docs/errors/gala-e0062/) an underlying type that is not a scalar · [E0063](/docs/errors/gala-e0063/) a direct conversion between two opaque types · [E0064](/docs/errors/gala-e0064/) an implicit conversion to or from an opaque type · [E0065](/docs/errors/gala-e0065/) an opaque-type pattern with other than one sub-pattern. Start with [Opaque Types](/docs/language-reference/#opaque-types).

**Packages and imports** — [E0010](/docs/errors/gala-e0010/), [E0020](/docs/errors/gala-e0020/), [E0025](/docs/errors/gala-e0025/), [E0026](/docs/errors/gala-e0026/), [E0032](/docs/errors/gala-e0032/), [E0041](/docs/errors/gala-e0041/) internal-package visibility, [E0046](/docs/errors/gala-e0046/) duplicate import, [E0087](/docs/errors/gala-e0087/) a name that is both a std type and a dot-imported value, [E0120](/docs/errors/gala-e0120/) an import nothing refers to. See [Dependency Management](/docs/dependency-management/).

**Go constructs with no GALA surface** — [E0007](/docs/errors/gala-e0007/) slice literals · [E0008](/docs/errors/gala-e0008/) map literals · [E0035](/docs/errors/gala-e0035/) builtins like `len` and `panic` · [E0036](/docs/errors/gala-e0036/) statement keywords like `defer` and `go` · [E0040](/docs/errors/gala-e0040/) slice/map types in an expression · [E0047](/docs/errors/gala-e0047/) the `if` initializer statement · [E0055](/docs/errors/gala-e0055/) a Go keyword used as a name · [E0085](/docs/errors/gala-e0085/) a struct tag on a field · [E0117](/docs/errors/gala-e0117/) a Go function literal (`func(x int) int { ... }`) where a lambda goes · [E0090](/docs/errors/gala-e0090/) an anonymous struct type with an unexported field that would have to be written · [E0143](/docs/errors/gala-e0143/) a type of an internal package that would have to be written · [E0151](/docs/errors/gala-e0151/) a type another Go package does not export that would have to be written · [E0121](/docs/errors/gala-e0121/) `const` · [E0122](/docs/errors/gala-e0122/) `var ( ... )` groups · [E0123](/docs/errors/gala-e0123/) `switch` · [E0124](/docs/errors/gala-e0124/) `x.(T)` · [E0125](/docs/errors/gala-e0125/) `interface{}` and `[N]T` · [E0126](/docs/errors/gala-e0126/) embedding · [E0127](/docs/errors/gala-e0127/) `~int | float64` constraints · [E0128](/docs/errors/gala-e0128/) `s[i:j]` · [E0129](/docs/errors/gala-e0129/) labels · [E0130](/docs/errors/gala-e0130/) named results · [E0131](/docs/errors/gala-e0131/) `[K, V any]` · [E0132](/docs/errors/gala-e0132/) `return a, b`. Each names its GALA replacement or the fix.

**Literals** — [E0038](/docs/errors/gala-e0038/) invalid string escape · [E0051](/docs/errors/gala-e0051/) illegal source character · [E0019](/docs/errors/gala-e0019/) empty `()` used as a value.

**Syntax** — [E0042](/docs/errors/gala-e0042/) unparenthesized lambda parameter (`x => e`); GALA always writes `(x) => e` · [E0155](/docs/errors/gala-e0155/) an assignment as an expression lambda's body (`(x) => total += x`); write `(x) => { total += x }`.

**Control flow** — [E0015](/docs/errors/gala-e0015/) bare `return` in a match whose value is used · [E0059](/docs/errors/gala-e0059/) `break` or `continue` that cannot reach its loop (outside a loop, in a lambda, or in a match or if-expression whose value is used) · [E0069](/docs/errors/gala-e0069/) a `return` that would leave only a match or if-expression whose value is used · [E0157](/docs/errors/gala-e0157/) a `return` with no value where the function or lambda has a result · [E0158](/docs/errors/gala-e0158/) a `return` with a value where it has none.

**Immutability and concurrency safety** — [E0001](/docs/errors/gala-e0001/), [E0037](/docs/errors/gala-e0037/), [E0053](/docs/errors/gala-e0053/) pointer method or print on a copy of a lock or builder · [E0110](/docs/errors/gala-e0110/) a pointer method that changes its receiver, called on a `val` · [E0076](/docs/errors/gala-e0076/) the address of a `val`, a parameter or a receiver · [E0150](/docs/errors/gala-e0150/) a `var` written `Immutable[T]`. See [Immutability](/features/immutability/) and [Concurrency Safety](/features/concurrency-safety/).

**Ownership (`inout`)** — [E0111](/docs/errors/gala-e0111/) an `inout` argument that is not `&` of a mutable place · [E0112](/docs/errors/gala-e0112/) one call lending a place twice · [E0113](/docs/errors/gala-e0113/) an `inout` place that escapes its call · [E0114](/docs/errors/gala-e0114/) an `inout`-receiver method called on a value that is not a place · [E0115](/docs/errors/gala-e0115/) an `inout` place used inside `Try` · [E0116](/docs/errors/gala-e0116/) an `inout` interface method implemented without an `inout` receiver. See [`inout` parameters](/docs/language-reference/#inout-parameters).

**Transpiler bugs** — [E0009](/docs/errors/gala-e0009/), [E0017](/docs/errors/gala-e0017/). These mean the transpiler hit a case it does not handle; please [file an issue](https://github.com/martianoff/gala/issues) with the source snippet.

---

## Further Reading

- [Documentation Hub](/docs/) — language reference, standard library, and guides
- [Compiler DX](/features/compiler-dx/) — framed diagnostics, carets, and GALA source positions in stack traces
- [Pattern Matching](/features/pattern-matching/) — exhaustive matching, destructuring, and guards
- [Sealed Types](/features/sealed-types/) — closed hierarchies with compile-time exhaustiveness
- [Concurrency Safety](/features/concurrency-safety/) — the shareability model behind GALA-E0037
- [Error Handling](/features/error-handling/) — `Option`, `Either`, and `Try` for *runtime* failures (compile-time codes are on this page)
