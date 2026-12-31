# GALA Compile-Time Error Codes

Every semantic error the GALA transpiler emits carries a stable error code of
the form `GALA-Exxxx`. Codes are opaque identifiers — they never change
meaning across releases, so tools, tests, and documentation can link against
them.

Each code has a dedicated documentation page in this directory explaining:
- when the transpiler emits it
- a minimal repro
- how to fix it
- the underlying design rationale (so you can judge edge cases)

Not every code is something you can trigger. Some signal a transpiler defect,
some originate in the type-inference engine and are never surfaced, and one is
shadowed by an earlier check. Those pages open with a bold notice saying so
rather than inventing an example — trust the notice at the top of the page.

## Index

| Code | Title | Page |
|------|-------|------|
| `GALA-E0001` | Recursive `Immutable` wrap | [GALA-E0001.md](GALA-E0001.md) |
| `GALA-E0002` | Non-exhaustive sealed match | [GALA-E0002.md](GALA-E0002.md) |
| `GALA-E0003` | Missing default case | [GALA-E0003.md](GALA-E0003.md) |
| `GALA-E0004` | Sealed variant arity mismatch | [GALA-E0004.md](GALA-E0004.md) |
| `GALA-E0005` | Missing `Unapply` on extractor | [GALA-E0005.md](GALA-E0005.md) |
| `GALA-E0006` | Multiple default cases | [GALA-E0006.md](GALA-E0006.md) |
| `GALA-E0007` | Slice literal not supported | [GALA-E0007.md](GALA-E0007.md) |
| `GALA-E0008` | Map literal not supported | [GALA-E0008.md](GALA-E0008.md) |
| `GALA-E0009` | Unknown pattern type | [GALA-E0009.md](GALA-E0009.md) |
| `GALA-E0010` | Duplicate package name in directory | [GALA-E0010.md](GALA-E0010.md) |
| `GALA-E0011` | Type redefined | [GALA-E0011.md](GALA-E0011.md) |
| `GALA-E0012` | Method redefined | [GALA-E0012.md](GALA-E0012.md) |
| `GALA-E0013` | Non-defaulted parameter after defaulted parameter | [GALA-E0013.md](GALA-E0013.md) |
| `GALA-E0014` | Default expression type mismatch | [GALA-E0014.md](GALA-E0014.md) |
| `GALA-E0015` | Bare `return` inside a value-producing match | [GALA-E0015.md](GALA-E0015.md) |
| `GALA-E0017` | Internal transpiler panic | [GALA-E0017.md](GALA-E0017.md) |
| `GALA-E0018` | Sealed variant type parameter cannot be inferred | [GALA-E0018.md](GALA-E0018.md) |
| `GALA-E0019` | Empty parenthesized expression | [GALA-E0019.md](GALA-E0019.md) |
| `GALA-E0020` | Package not found | [GALA-E0020.md](GALA-E0020.md) |
| `GALA-E0023` | Undefined symbol | [GALA-E0023.md](GALA-E0023.md) |
| `GALA-E0025` | Unresolved cross-package symbol | [GALA-E0025.md](GALA-E0025.md) |
| `GALA-E0026` | Ambiguous sealed-variant reference | [GALA-E0026.md](GALA-E0026.md) |
| `GALA-E0027` | Function redeclared | [GALA-E0027.md](GALA-E0027.md) |
| `GALA-E0028` | Type alias redeclared | [GALA-E0028.md](GALA-E0028.md) |
| `GALA-E0029` | Interface method redeclared | [GALA-E0029.md](GALA-E0029.md) |
| `GALA-E0030` | Struct field redeclared | [GALA-E0030.md](GALA-E0030.md) |
| `GALA-E0031` | Sealed variant case redeclared | [GALA-E0031.md](GALA-E0031.md) |
| `GALA-E0032` | Dot-import symbol collision | [GALA-E0032.md](GALA-E0032.md) |
| `GALA-E0033` | Untyped lambda parameter | [GALA-E0033.md](GALA-E0033.md) |
| `GALA-E0034` | Untyped function/struct parameter | [GALA-E0034.md](GALA-E0034.md) |
| `GALA-E0035` | Bare Go builtin is not part of GALA's surface | [GALA-E0035.md](GALA-E0035.md) |
| `GALA-E0036` | Bare Go statement keyword is not part of GALA's surface | [GALA-E0036.md](GALA-E0036.md) |
| `GALA-E0037` | Unshareable capture across a concurrency boundary | [GALA-E0037.md](GALA-E0037.md) |
| `GALA-E0038` | Invalid string escape sequence | [GALA-E0038.md](GALA-E0038.md) |
| `GALA-E0039` | Bare variant name in a match pattern | [GALA-E0039.md](GALA-E0039.md) |
| `GALA-E0040` | Go slice or map type in an expression | [GALA-E0040.md](GALA-E0040.md) |
| `GALA-E0041` | Import of an internal package from outside its tree | [GALA-E0041.md](GALA-E0041.md) |
| `GALA-E0042` | Lambda parameter is not parenthesized | [GALA-E0042.md](GALA-E0042.md) |
| `GALA-E0043` | Type name called as a constructor | [GALA-E0043.md](GALA-E0043.md) |
| `GALA-E0044` | Type has no such method | [GALA-E0044.md](GALA-E0044.md) |
| `GALA-E0045` | Missing required field in struct construction | [GALA-E0045.md](GALA-E0045.md) |
| `GALA-E0046` | Package already imported | [GALA-E0046.md](GALA-E0046.md) |
| `GALA-E0047` | `if` takes no initializer statement | [GALA-E0047.md](GALA-E0047.md) |
| `GALA-E0048` | Method on an alias to a non-local type | [GALA-E0048.md](GALA-E0048.md) |
| `GALA-E0049` | A Go call's Try or Tuple used as its plain value | [GALA-E0049.md](GALA-E0049.md) |
| `GALA-E0050` | Codec field type has no encoding | [GALA-E0050.md](GALA-E0050.md) |
| `GALA-E0051` | Illegal character in source (invalid UTF-8, NUL, stray byte order mark) | [GALA-E0051.md](GALA-E0051.md) |
| `GALA-E0052` | Function declared inside a function body | [GALA-E0052.md](GALA-E0052.md) |
| `GALA-E0053` | Pointer method on a copy of a value that must not be copied | [GALA-E0053.md](GALA-E0053.md) |
| `GALA-E0054` | Value called as a function | [GALA-E0054.md](GALA-E0054.md) |
| `GALA-E0055` | Go keyword used as a name | [GALA-E0055.md](GALA-E0055.md) |
| `GALA-E0056` | Malformed tuple destructuring | [GALA-E0056.md](GALA-E0056.md) |
| `GALA-E0057` | Validate method with the wrong signature on a struct a codec decodes | [GALA-E0057.md](GALA-E0057.md) |
| `GALA-E0058` | Generated codec metadata named in GALA code | [GALA-E0058.md](GALA-E0058.md) |
| `GALA-E0059` | `break` or `continue` cannot reach its loop | [GALA-E0059.md](GALA-E0059.md) |
| `GALA-E0060` | `val _ =` binds nothing | [GALA-E0060.md](GALA-E0060.md) |
| `GALA-E0061` | Sealed variant used as a type | [GALA-E0061.md](GALA-E0061.md) |
| `GALA-E0062` | Opaque type over a type it cannot be declared over | [GALA-E0062.md](GALA-E0062.md) |
| `GALA-E0063` | Direct conversion between two opaque types | [GALA-E0063.md](GALA-E0063.md) |
| `GALA-E0064` | Opaque type used without a conversion | [GALA-E0064.md](GALA-E0064.md) |
| `GALA-E0065` | Opaque-type pattern with the wrong number of sub-patterns | [GALA-E0065.md](GALA-E0065.md) |
| `GALA-E0066` | Declaration collides with a dot import | [GALA-E0066.md](GALA-E0066.md) |
| `GALA-E0067` | Type argument cannot be inferred | [GALA-E0067.md](GALA-E0067.md) |
| `GALA-E0068` | Match or if-expression value has no type | [GALA-E0068.md](GALA-E0068.md) |
| `GALA-E0069` | `return` in a match or if-expression whose value is used | [GALA-E0069.md](GALA-E0069.md) |
| `GALA-E0071` | Invalid alternative pattern | [GALA-E0071.md](GALA-E0071.md) |
| `GALA-E0072` | Sealed variant with too many fields | [GALA-E0072.md](GALA-E0072.md) |
| `GALA-E0073` | Invalid named sub-pattern | [GALA-E0073.md](GALA-E0073.md) |
| `GALA-E0074` | Invalid default case | [GALA-E0074.md](GALA-E0074.md) |
| `GALA-E0075` | No default value | [GALA-E0075.md](GALA-E0075.md) |
| `GALA-E0076` | Address of an immutable value | [GALA-E0076.md](GALA-E0076.md) |
| `GALA-E0077` | Type holds itself by value | [GALA-E0077.md](GALA-E0077.md) |
| `GALA-E0078` | Invalid interface literal | [GALA-E0078.md](GALA-E0078.md) |
| `GALA-E0079` | Invalid sealed-view match | [GALA-E0079.md](GALA-E0079.md) |
| `GALA-E0080` | Pointer that may be nil where a Ptr is needed | [GALA-E0080.md](GALA-E0080.md) |
| `GALA-E0081` | Field and method of one name | [GALA-E0081.md](GALA-E0081.md) |
| `GALA-E0082` | Wrong number of arguments | [GALA-E0082.md](GALA-E0082.md) |
| `GALA-E0083` | Unexported method of another package | [GALA-E0083.md](GALA-E0083.md) |
| `GALA-E0084` | Values that cannot be compared with == | [GALA-E0084.md](GALA-E0084.md) |
| `GALA-E0085` | Struct tag on a field | [GALA-E0085.md](GALA-E0085.md) |
| `GALA-E0086` | Type parameter on an interface method | [GALA-E0086.md](GALA-E0086.md) |
| `GALA-E0087` | Name is both a std type and a dot-imported value | [GALA-E0087.md](GALA-E0087.md) |
| `GALA-E0088` | Parameter with no name | [GALA-E0088.md](GALA-E0088.md) |
| `GALA-E0089` | Case guard is not a bool | [GALA-E0089.md](GALA-E0089.md) |
| `GALA-E0090` | Anonymous Go struct type with an unexported field would have to be written | [GALA-E0090.md](GALA-E0090.md) |
| `GALA-E0091` | Constant does not fit its type | [GALA-E0091.md](GALA-E0091.md) |
| `GALA-E0092` | Copy names a field the sealed value cannot have | [GALA-E0092.md](GALA-E0092.md) |
| `GALA-E0093` | Method replaces a generated one with another signature | [GALA-E0093.md](GALA-E0093.md) |
| `GALA-E0094` | Default value reads a later parameter | [GALA-E0094.md](GALA-E0094.md) |
| `GALA-E0097` | Identifier uses a reserved prefix (`_gala_` or `GALA_`) | [GALA-E0097.md](GALA-E0097.md) |
| `GALA-E0098` | Field default reads a field | [GALA-E0098.md](GALA-E0098.md) |
| `GALA-E0099` | Pointer used where the value is expected | [GALA-E0099.md](GALA-E0099.md) |
| `GALA-E0100` | Type does not implement the interface it is used as | [GALA-E0100.md](GALA-E0100.md) |
| `GALA-E0101` | Error return discarded in a void lambda | [GALA-E0101.md](GALA-E0101.md) |
| `GALA-E0102` | Unused local val or var | [GALA-E0102.md](GALA-E0102.md) |
| `GALA-E0103` | Function type used as a value | [GALA-E0103.md](GALA-E0103.md) |
| `GALA-E0104` | Type parameter only a constraint determines cannot be inferred | [GALA-E0104.md](GALA-E0104.md) |
| `GALA-E0105` | Positional argument after a named argument | [GALA-E0105.md](GALA-E0105.md) |
| `GALA-E0106` | Type named like a Go predeclared type, builtin function or std | [GALA-E0106.md](GALA-E0106.md) |
| `GALA-E0107` | Declaration named like a Go builtin that hand-written Go refers to | [GALA-E0107.md](GALA-E0107.md) |
| `GALA-E0108` | A type's own Equal passes its type to a comparable type parameter | [GALA-E0108.md](GALA-E0108.md) |
| `GALA-E0109` | A type pattern tests for an interface a type has only through free functions | [GALA-E0109.md](GALA-E0109.md) |
| `GALA-E0110` | Pointer method that changes its receiver, called on a value that cannot be addressed | [GALA-E0110.md](GALA-E0110.md) |
| `GALA-E0111` | An `inout` argument is not `&` of a mutable place | [GALA-E0111.md](GALA-E0111.md) |
| `GALA-E0112` | One call lends overlapping `inout` places | [GALA-E0112.md](GALA-E0112.md) |
| `GALA-E0113` | An `inout` place escapes its call | [GALA-E0113.md](GALA-E0113.md) |
| `GALA-E0114` | An `inout`-receiver method called on a value that is not a mutable place | [GALA-E0114.md](GALA-E0114.md) |
| `GALA-E0115` | An `inout` place used inside `Try` | [GALA-E0115.md](GALA-E0115.md) |
| `GALA-E0116` | An `inout` interface method implemented without an `inout` receiver | [GALA-E0116.md](GALA-E0116.md) |
| `GALA-E0117` | Go function literal written as a value | [GALA-E0117.md](GALA-E0117.md) |
| `GALA-E0118` | `use` of a value with no Close method, or whose Close is a field or takes parameters | [GALA-E0118.md](GALA-E0118.md) |
| `GALA-E0119` | Go directive (`//go:embed`, `//go:build`, ...) in a GALA file | [GALA-E0119.md](GALA-E0119.md) |
| `GALA-E0120` | Import that nothing in the file refers to | [GALA-E0120.md](GALA-E0120.md) |
| `GALA-E0121` | Go `const` declaration | [GALA-E0121.md](GALA-E0121.md) |
| `GALA-E0122` | Go declaration group (`var ( ... )`, `type ( ... )`) | [GALA-E0122.md](GALA-E0122.md) |
| `GALA-E0123` | Go `switch` statement | [GALA-E0123.md](GALA-E0123.md) |
| `GALA-E0124` | Go type assertion `x.(T)` | [GALA-E0124.md](GALA-E0124.md) |
| `GALA-E0125` | Go type with no GALA spelling (`interface{}`, `[N]T`) | [GALA-E0125.md](GALA-E0125.md) |
| `GALA-E0126` | Go embedded struct field or interface | [GALA-E0126.md](GALA-E0126.md) |
| `GALA-E0127` | Go type-set constraint (`int \| float64`, `~int`) | [GALA-E0127.md](GALA-E0127.md) |
| `GALA-E0128` | Go slice expression `s[i:j]` | [GALA-E0128.md](GALA-E0128.md) |
| `GALA-E0129` | Go label, or labeled `break` / `continue` | [GALA-E0129.md](GALA-E0129.md) |
| `GALA-E0130` | Go named results | [GALA-E0130.md](GALA-E0130.md) |
| `GALA-E0131` | Go grouped type parameters `[K, V any]` | [GALA-E0131.md](GALA-E0131.md) |
| `GALA-E0132` | Go multiple return `return a, b` | [GALA-E0132.md](GALA-E0132.md) |
| `GALA-E0133` | `range` over a GALA type (a collection or struct) | [GALA-E0133.md](GALA-E0133.md) |
| `GALA-E0134` | A Go-results body gives neither the Try nor the Tuple of its results | [GALA-E0134.md](GALA-E0134.md) |
| `GALA-E0135` | A parameter or field default that depends on itself | [GALA-E0135.md](GALA-E0135.md) |
| `GALA-E0136` | Argument given more than once | [GALA-E0136.md](GALA-E0136.md) |
| `GALA-E0137` | A `_` inside an interpolated string | [GALA-E0137.md](GALA-E0137.md) |
| `GALA-E0138` | Spread `xs...` of a value that is not a Go slice of the variadic parameter's element type | [GALA-E0138.md](GALA-E0138.md) |
| `GALA-E0139` | A read of `_`: a `_` binding, an unbound `_`, or `_++` and `_ += x` | [GALA-E0139.md](GALA-E0139.md) |
| `GALA-E0141` | A case after a case that matches every value | [GALA-E0141.md](GALA-E0141.md) |
| `GALA-E0142` | `range` over a type parameter whose constraint has no core type | [GALA-E0142.md](GALA-E0142.md) |
| `GALA-E0143` | A Go type of an internal package that the generated Go would have to write | [GALA-E0143.md](GALA-E0143.md) |
| `GALA-E0144` | A constructor (a case with fields, `Some`, a companion) read as a value without being called | [GALA-E0144.md](GALA-E0144.md) |
| `GALA-E0145` | A local val or var declared again in the scope that already declares its name | [GALA-E0145.md](GALA-E0145.md) |
| `GALA-E0146` | A method's type argument other than its receiver's, for a type parameter the method names like the receiver's | [GALA-E0146.md](GALA-E0146.md) |
| `GALA-E0147` | A member of the pattern's type read through a wildcard typed pattern's name on an `any` or type-parameter subject | [GALA-E0147.md](GALA-E0147.md) |
| `GALA-E0148` | A package type a generated lambda parameter or type argument would write where a type parameter of the same name hides it | [GALA-E0148.md](GALA-E0148.md) |
| `GALA-E0149` | A value of a concrete type where a type parameter, or a type built from one, is expected | [GALA-E0149.md](GALA-E0149.md) |
| `GALA-E0150` | A `var` written `Immutable[T]`, or an alias of it: a local or package-level `var`, or a `var` field | [GALA-E0150.md](GALA-E0150.md) |
| `GALA-E0151` | A Go type another package does not export that the generated Go would have to write, such as a lambda's parameter for a callback over it | [GALA-E0151.md](GALA-E0151.md) |
| `GALA-E0152` | Two arguments of a generic call that give one type parameter two different predeclared types, such as an `int` package `val` and a `float64` | [GALA-E0152.md](GALA-E0152.md) |
| `GALA-E0153` | `p.Copy(...)` on a pointer to a struct, used where the pointer's type is expected: the copy is the struct, not a pointer | [GALA-E0153.md](GALA-E0153.md) |
| `GALA-E0154` | A struct pattern that reads a field another package's struct does not export (`case shapes.Email(a, _)` for an `address` field) | [GALA-E0154.md](GALA-E0154.md) |
| `GALA-E0155` | An assignment, increment or decrement as an expression lambda's body, `(x) => total += x` | [GALA-E0155.md](GALA-E0155.md) |
| `GALA-E0156` | A value of one type where another is declared, such as an `Option[int]` for an `int`, or a lambda returning an `Option` to `Array.FlatMap` | [GALA-E0156.md](GALA-E0156.md) |
| `GALA-E0157` | A `return` with no value in a function or lambda that has a result | [GALA-E0157.md](GALA-E0157.md) |
| `GALA-E0158` | A `return` with a value in a function or lambda that has no result | [GALA-E0158.md](GALA-E0158.md) |

### Retired codes

| Code | Was | Why it went |
|------|-----|-------------|
| `GALA-E0016` | Generic struct field named like another generic type of its package | Such fields are accepted now: `struct Box[T any](Mode Mode[T])` compiles. The number is not reused. |
| `GALA-E0021` | Type mismatch (unification failure) | Removed with the Hindley-Milner fallback engine; it never reached users. The number is not reused. |
| `GALA-E0022` | Occurs check failure | Removed with the Hindley-Milner fallback engine; it never reached users. The number is not reused. |
| `GALA-E0024` | Internal inference failure | Removed with the Hindley-Milner fallback engine; it never reached users. The number is not reused. |
| `GALA-E0070` | Read-only pointer where an interface is expected | `ConstPtr` was removed: `&x` of a `val`, a parameter or a receiver is now [GALA-E0076](GALA-E0076.md). The number is not reused. |

## Adding a new code

1. Append a new constant to `galaerr/errors.go` — never renumber existing codes.
2. Emit the error via `galaerr.NewCodedSemanticError(code, line, col, msg, hint)`
   at the transpiler site.
3. Add a `docs/errors/GALA-Exxxx.md` page using the template below.
4. Update the index table above.
5. Add a negative test in `internal/transpiler/transformer/error_codes_test.go`
   that exercises the new code end-to-end.

## Page template

````markdown
# GALA-Exxxx — Short title

> Optional bold notice, when the code is NOT an ordinary user error — e.g. it
> signals a transpiler defect, is not currently surfaced, or is shadowed by an
> earlier check. Put it at the very top so a reader knows immediately that the
> page will not hand them a fix.

**When it fires.** Plain-English description of the invariant that was violated.

**Minimal repro.**

```gala
// paste the smallest code that triggers the error
```

**Error output.** Paste the framed output from a real run, with `NO_COLOR=1`:

```
error[GALA-Exxxx]: <message>
  --> file.gala:L:C
  |
L |     <source line>
  |     ^^^^ <terse hint>
  |
  = hint: <full hint>
```

If the code cannot be triggered from valid source, say so plainly and quote the
message from the emit site instead — do not invent a repro.

**Fix.** How to correct the code. Every snippet must compile with `gala build`.

**Rationale.** Why the rule exists — usually the class of bug it prevents or
the semantic it protects.

**Scope.** What this code does and does not cover, with links to the neighbouring
codes a reader may have wanted instead.
````
