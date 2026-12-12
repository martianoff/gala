---
layout: default
title: "Json in GALA — Zero-Reflection JSON Codec with Builder Pattern"
description: "GALA's json package provides zero-reflection, compile-time JSON serialization with builder pattern configuration, naming strategies, and pattern matching support."
keywords: "gala json, golang json alternative, go type safe json, gala json codec, gala json pattern matching, go json serialization, zero reflection json"
permalink: /docs/json/
last_modified_at: 2026-10-03
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / Json</p>

# Json — Zero-Reflection JSON Codec

GALA's `json` package provides compile-time JSON serialization powered by `StructMeta[T]`. No reflection, no struct tags, fully typed. All operations return `Try[T]` — no unchecked errors. Combined with builder pattern configuration and pattern matching, you get a clean, composable JSON pipeline.

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/json"
```

---

## Quick Start

```gala
struct Person(FirstName string, LastName string, Age int)

val codec = Codec[Person](SnakeCase())

val person = Person("Alice", "Smith", 30)
val jsonStr = codec.Encode(person).Get()
// => {"first_name":"Alice","last_name":"Smith","age":30}

val decoded = codec.Decode(jsonStr)
// decoded: Try[Person] — fully typed!
```

---

## Codec Builder Pattern

Create a codec with `Codec[T](naming)` and configure it with fluent builder methods:

<!-- doc-check: fragment -->
```gala
val codec = Codec[Person](SnakeCase())
    .Omit("Password")
    .Rename("Email", "email_address")
    .OmitEmpty("Bio")
```

Each builder method returns a new immutable codec instance — safe to share across goroutines.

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

### Naming Strategies

| Strategy | Input | Output |
|----------|-------|--------|
| `AsIs()` | `FirstName` | `FirstName` |
| `CamelCase()` | `FirstName` | `firstName` |
| `SnakeCase()` | `FirstName` | `first_name` |
| `KebabCase()` | `FirstName` | `first-name` |

---

## Serialization

<!-- doc-check: fragment -->
```gala
val person = Person("Alice", "Smith", 30)

// Compact JSON
val jsonStr = codec.Encode(person).Get()
// => {"first_name":"Alice","last_name":"Smith","age":30}

// Pretty-printed JSON
val pretty = codec.EncodePretty(person).Get()
// => {
//   "first_name": "Alice",
//   "last_name": "Smith",
//   "age": 30
// }
```

---

## Deserialization

<!-- doc-check: fragment -->
```gala
val decoded = codec.Decode(jsonStr)
// decoded: Try[Person]

// Safe access via Map
val name = decoded.Map((p) => p.FirstName).GetOrElse("unknown")

// Side effect on success
decoded.ForEach((p) => {
    Println(s"Decoded: ${p.FirstName}, age ${p.Age}")
})
```

---

## Pattern Matching

Codec instances work as pattern matching extractors via `Unapply`. If decoding fails, the case does not match — no exception, no panic:

<!-- doc-check: fragment -->
```gala
val result = jsonStr match {
    case codec(p) => s"Found: ${p.FirstName}, age ${p.Age}"
    case _ => "invalid JSON"
}
```

This is especially useful when handling input from external sources:

<!-- doc-check: fragment -->
```gala
val commandCodec = Codec[Command](SnakeCase())
val eventCodec = Codec[Event](SnakeCase())

func handleMessage(raw string) string = raw match {
    case commandCodec(cmd) => processCommand(cmd)
    case eventCodec(evt)   => processEvent(evt)
    case _                 => "unknown message format"
}
```

---

## Nested Structures and Collections

`Codec[T]` handles arbitrarily nested struct shapes — including struct fields that are themselves `Array[Struct]`, `List[Struct]`, `HashMap[string, Struct]`, or any combination of those (e.g. `Array[Array[Struct]]`). The user only writes `Codec[Top](naming)` — the transpiler discovers every reachable struct transitively, including across packages, and generates fully typed encode/decode dispatch for each.

Naming strategy propagates into nested types automatically: a `SnakeCase()` codec on the outermost type renames every nested struct's fields the same way.

```gala
struct Tag(Key string, Color string)
struct User(Name string, Tags Array[Tag])

val codec = Codec[User](SnakeCase())

val tags = EmptyArray[Tag]().Append(Tag("urgent", "red")).Append(Tag("draft", "yellow"))
val user = User("alice", tags)

val jsonStr = codec.Encode(user).Get()
// => {"name":"alice","tags":[{"key":"urgent","color":"red"},{"key":"draft","color":"yellow"}]}

val decoded = codec.Decode(jsonStr).Get()
Println(s"first tag: ${decoded.Tags.Get(0).Key}/${decoded.Tags.Get(0).Color}")
```

The same applies to `HashMap[string, Tag]`, `List[Tag]`, and `Array[Array[Tag]]`. No additional builder calls or type annotations are required — declare the struct shape, ask for `Codec[T](naming)`, and the codec handles the rest.

### Field Types

A field can be any scalar kind — `string`, `bool`, `rune`, `int`, `int8`…`int64`, `uint`, `uint8`…`uint64`, `uintptr`, `byte`, `float32`, `float64` — an alias, opaque type or Go named type over one (`type Millis int64`, `opaque type UserID int64`, `time.Duration`), a struct, an alias of any of these, or an `Option`, `Array`, `List` or `HashMap[K, V]` of any of these (`K` a string, or an alias or opaque type over `string`), nested to any depth. A field of any other type — a function, a pointer, a Go slice or map, a sealed type, a generic struct, a struct with no fields, `Option[Option[T]]` — is a compile error, [GALA-E0050](/docs/errors/gala-e0050/); a field is never silently written as `null`.

A field typed by an alias or an [opaque type](/docs/language-reference/#opaque-types) is written as its underlying value. A single-field struct used to give a value its own identity is a nested object instead:

```gala
package main

import "martianoff/gala/json"

type UserID int64

struct AccountID(Value int64)

struct Login(UserID UserID, AccountID AccountID)

func main() {
    Println(json.Codec[Login](json.SnakeCase()).Encode(Login(42, AccountID(7))).Get())
    // {"user_id":42,"account_id":{"value":7}}
}
```

The choice is part of the format: a document written with the alias, `{"user_id":42}`, decodes into the struct form as `Failure(json at pos 11: expected '{')`. What else each form gives and costs is in [Alias or single-field struct](/docs/language-reference/#alias-or-single-field-struct).

Decoding checks ranges: `300` into an `int8`, `-1` into a `uint`, or `1e39` into a `float32` makes `Decode` return a `Failure`. JSON cannot represent NaN or ±Infinity, so encoding one makes `Encode` return a `Failure`.

---

## Root Arrays and Other Root Values

`Codec[T]` reads and writes a document whose root is a `T` object. Plenty of payloads are not shaped like that — a `GET /users` returns `[{"id":1},{"id":2}]`, a counter endpoint returns `42`. Two entry points cover them.

**A root array of structs.** Configure the element codec as usual, then call `.Array()` (or `.List()`). `Naming`, `Rename` and `Omit` apply to every element:

```gala
import (
    . "martianoff/gala/collection_immutable"
    . "martianoff/gala/json"
)

struct User(UserId int, FullName string, Password string)

func main() {
    val users = Codec[User](SnakeCase()).Omit("Password").Rename("UserId", "id").Array()

    val body = users.Encode(ArrayOf(User(1, "Ann", "x"), User(2, "Bo", "y"))).Get()
    Println(body)
    // => [{"id":1,"full_name":"Ann"},{"id":2,"full_name":"Bo"}]

    users.Decode("[{\"id\":3,\"full_name\":\"Cy\"}]").ForEach((us) => Println(us.Get(0).FullName))
    // => Cy
}
```

**Any other root value.** `Value[T]()` takes any shape a codec field can have — a scalar, an alias, opaque type or Go named type over one, an `Option` (`None` is `null`), an `Array` / `List`, a `HashMap[string, _]`, a struct — nested to any depth:

```gala
import (
    . "martianoff/gala/collection_immutable"
    . "martianoff/gala/json"
)

func main() {
    Println(Value[Array[int]]().Encode(ArrayOf(1, 2, 3)))   // Success([1,2,3])
    Println(Value[Array[string]]().Decode("[\"a\",\"b\"]"))  // Success(Array(a, b))
    Println(Value[float64]().Decode("1.5"))                 // Success(1.5)
    Println(Value[Option[int]]().Decode("null"))            // Success(None())
    Println(Value[uint8]().Decode("256"))                   // Failure: out of range for uint8
}
```

`Value[T]()` has a `.Naming(n)` builder for structs inside the value; it has no `Rename` / `Omit` — for those, use `Codec[T](naming).Array()`.

Decoding checks the root shape: an object where an array is expected, a string where a number is expected, or anything after the document (`[1]]`, `1 2`) is a `Failure`.

---

## Structs With Private Fields

A struct with an unexported field is usually an encapsulated value, handed out only by a constructor that checks it. Decoding would build it from whatever the input holds, so such a struct is decodable only when it declares `func (x T) Validate() Try[T]`:

```gala
package main

import (
    . "martianoff/gala/json"
    "errors"
    "strings"
)

struct Email(address string)

func (e Email) Validate() Try[Email] =
    if (strings.Contains(e.address, "@")) Success(e) else Failure(errors.New(s"not an email address: ${e.address}"))

func main() {
    val codec = Codec[Email](CamelCase())
    Println(codec.Decode("{\"address\":\"ada@example.com\"}").IsSuccess())   // true
    Println(codec.Decode("{\"address\":\"junk\"}"))                          // Failure(not an email address: junk)
}
```

`Decode` builds the raw value and returns what `Validate` returns, so a `Failure` carries your error unchanged. The check runs wherever the struct sits — the root, a nested field, inside an `Option`, `Array`, `List` or `HashMap`, under `.Array()` or `Value[T]()` — and for a field missing from the input, whose empty value is validated too.

Without `Validate`, a codec that reaches such a struct is [GALA-E0050](/docs/errors/gala-e0050/) where the codec is built; a `Validate` with another signature is [GALA-E0057](/docs/errors/gala-e0057/). A codec both encodes and decodes, so encode-only use needs `Validate` as well: declare `Validate() Try[T] = Success(x)` when every value is acceptable, or encode a struct of exported fields built from it. Structs whose fields are all exported are unaffected.

---

## Unknown Fields

The decoder silently drops any field in the input that is not declared on the target struct. This is the default and only behaviour today — there is no strict mode or unknown-field error.

```gala
struct Point(X int, Y int)
val codec = Codec[Point](SnakeCase())

// "z" is not declared on Point — it is skipped on decode.
val raw = "{\"x\":1,\"y\":2,\"z\":99}"
val decoded = codec.Decode(raw).Get()
Println(s"x=${decoded.X} y=${decoded.Y}")
// => x=1 y=2
```

Skipping handles all JSON value shapes — strings, numbers, booleans, `null`, and nested objects/arrays — so an unknown field can carry an arbitrarily complex payload without breaking the decode. The skipped payload must still be valid JSON: a malformed number, string or structure inside it is a `Failure`.

---

## Qualified Import

For projects that prefer explicit package prefixes:

<!-- doc-check: fragment -->
```gala
import "martianoff/gala/json"

val codec = json.Codec[Person](json.SnakeCase())
codec.Encode(person)
```

---

## How It Works

`Codec[T]` is powered by `StructMeta[T]` — a compiler intrinsic that generates type-safe field access at compile time. When you write:

<!-- doc-check: fragment -->
```gala
val codec = Codec[Person](SnakeCase())
```

The transpiler:
1. Detects that `Codec[T].Apply` expects `StructMeta[T]` as first parameter
2. Auto-generates `_StructMeta_Person` with typed `EncodeFields` / `DecodeFields` / `FieldIsEmpty` methods
3. Injects it as the first argument: `Codec[Person]{}.Apply(_StructMeta_Person{}, SnakeCase())`

No reflection at runtime. Field names, types, and access patterns are all resolved at compile time.

A struct declared in a library package carries its own metadata: that package emits an exported `StructMeta_X` for each struct `X` it declares, and any package encoding an `X` — including one with unexported fields, which only its own package can read — uses it. Structs of the `main` package get `_StructMeta_X` generated where the codec is requested. The generated types are not part of GALA's surface: naming one in GALA code is [GALA-E0058](/docs/errors/gala-e0058/).

`Value[T]()` works the same way with `ValueMeta[T]`, the intrinsic for a whole value of any codec shape: the transpiler generates `_ValueMeta_X` with typed `EncodeValue` / `DecodeValue` methods and injects it, so `Value[int]()` takes no arguments of its own. Metadata generated on demand — a `_ValueMeta_X`, or a `main` package `_StructMeta_X` — gets a file-specific name, so two files of one package can use the same codec.

---

## API Reference

| Method | Signature | Description |
|--------|-----------|-------------|
| `Codec[T](naming)` | `Naming → JsonEncoder[T]` | Create codec (StructMeta auto-injected) |
| `.Naming(n)` | `Naming → JsonEncoder[T]` | Set naming strategy |
| `.Omit(field)` | `string → JsonEncoder[T]` | Exclude field from serialization |
| `.Rename(field, key)` | `string, string → JsonEncoder[T]` | Map field to custom JSON key |
| `.OmitEmpty(field)` | `string → JsonEncoder[T]` | Skip field when its value is empty (`""`, `0`, `false`, `None`, no elements) |
| `.Encode(v)` | `T → Try[string]` | Serialize to compact JSON |
| `.EncodePretty(v)` | `T → Try[string]` | Serialize to pretty-printed JSON |
| `.Decode(s)` | `string → Try[T]` | Deserialize from JSON string |
| `.Unapply(s)` | `string → Option[T]` | Pattern matching extractor |
| `.Array()` | `→ JsonArrayEncoder[T]` | Codec for a root array of `T`: `Encode(Array[T])`, `EncodePretty`, `Decode → Try[Array[T]]`, `Unapply` |
| `.List()` | `→ JsonListEncoder[T]` | The same over `List[T]` |
| `Value[T]()` | `→ JsonValueEncoder[T]` | Codec for a root value of any codec shape (ValueMeta auto-injected): `.Naming`, `Encode`, `EncodePretty`, `Decode`, `Unapply` |

---

## Further Reading

- [Yaml](/docs/yaml/) — same builder API, block-style YAML output
- [Error Handling](/features/error-handling/) — Option, Either, and Try monads
- [Pattern Matching](/features/pattern-matching/) — extractors, guards, and exhaustive matching
- [Regex](/docs/regex/) — regular expressions with pattern matching extractors
