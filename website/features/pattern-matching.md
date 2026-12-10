---
layout: default
title: "Golang Pattern Matching: Exhaustive match for Go"
description: "Go has no pattern matching, only switch and type switch. GALA compiles to Go and adds match expressions with destructuring, guards and compile-time exhaustiveness checks."
keywords: "golang pattern matching, go pattern matching, golang match expression, go switch alternative, go exhaustive match, go destructuring, golang guard clauses, go struct pattern matching, golang case expression"
permalink: /features/pattern-matching/
last_modified_at: 2026-11-20
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/features/">Features</a> / Pattern Matching</p>

# Golang Pattern Matching — Beyond Go's Switch Statement

**Does Go have pattern matching?** No. Go has `switch` on values and the type switch `switch v := x.(type)`. Neither destructures a struct, neither returns a value, and neither tells you when you forgot a case: a type switch over an interface compiles even when a new implementation is never handled. GALA, a language that compiles to Go, adds a `match` expression that does all three.

Go's `switch` is limited to value comparison. Runtime pattern matching libraries like [go-pattern-match](https://github.com/alexpantyukhin/go-pattern-match) try to fill the gap but lack compile-time safety and clean syntax. GALA's `match` expression gives you **structural destructuring, exhaustive checking, guard clauses, nested patterns, custom extractors, and sequence matching** — all as expressions that return values, with errors caught at compile time.

---

## Overview

The `match` expression takes a subject and tests it against a series of `case` branches. The first matching branch wins, and its body becomes the result. A `case _` default is required unless the match is provably exhaustive (sealed types with all variants covered, or booleans with both `true` and `false`). An unguarded binding (`case n`, or a capitalized name that is neither a value in scope nor a variant or extractor the value is tested for), a tuple pattern of bindings and wildcards, or a typed pattern of the subject's own non-interface GALA or primitive type also serves as the default. Because the first match wins, the default goes last: a case written after one that matches every value can never run, and is rejected ([GALA-E0141](/docs/errors/gala-e0141/)).

<!-- doc-check: fragment -->
```gala
val result = x match {
    case 1 => "one"
    case 2 => "two"
    case _ => "other"
}
```

Every match branch is an expression. You can assign the result directly to a `val`, pass it to a function, or use it inline.

---

## Literal and Variable Binding

Match against literal values or bind the subject to a new variable:

<!-- doc-check: fragment -->
```gala
val result = x match {
    case 1 => "one"
    case 2 => "two"
    case n => s"Value is $n"   // n is bound to x
}
```

**Unused variable rule:** All variables extracted in match patterns must be referenced in the branch body or guard. Use `_` to discard values you do not need:

<!-- doc-check: fragment -->
```gala
// ERROR: unused variable 'y' in match branch
case Some(y) => "has value"

// OK: use '_' to discard
case Some(_) => "has value"

// OK: variable is used in body
case Some(y) => s"got $y"

// OK: variable is used in guard
case Some(y) if y > 0 => "positive"
```

---

## Struct Destructuring

Structs with public fields automatically generate `Unapply` methods, enabling positional extraction in match patterns:

```gala
struct Person(Name string, Age int)

val people = ArrayOf(
    Person("Alice", 25),
    Person("Bob", 15),
    Person("Charlie", 70),
)

people.ForEach((p) => {
    val status = p match {
        case Person(name, age) if age < 18 => s"$name is a minor"
        case Person(name, age) if age > 65 => s"$name is a senior"
        case Person(name, _)               => s"$name is an adult"
        case _                             => "Unknown"
    }
    Println(status)
})
```

You can match on specific field values and ignore others with `_`:

<!-- doc-check: fragment -->
```gala
val msg = p match {
    case Person(name, 30) => s"$name is 30"
    case Person(_, age)   => s"Someone is $age"
    case _                => "Unknown"
}
```

---

## Sealed Type Matching (Exhaustive)

When matching on a [sealed type](/features/sealed-types/), the compiler knows every variant. If you cover them all, no `case _` is required:

```gala
sealed type Shape {
    case Circle(Radius float64)
    case Rectangle(Width float64, Height float64)
    case Point()
}

func describe(s Shape) string = s match {
    case Circle(r)       => f"circle r=$r%.2f"
    case Rectangle(w, h) => f"rect $w%.0f x $h%.0f"
    case Point()         => "point"
}
```

Forget a variant and the compiler rejects your code.

### What Covers a Variant

A variant counts as covered only when its cases match every value of its fields. A literal sub-pattern such as `Some(0)` covers part of `Some`, and a guarded case covers nothing, since its guard may be false. This match needs its `Some(_)` arm:

```gala
package main

func sign(o Option[int]) string = o match {
    case Some(0)          => "zero"
    case Some(n) if n > 0 => "positive"
    case Some(_)          => "negative"
    case None()           => "none"
}

func main() {
    Println(sign(Some(-3)), sign(Some(0)), sign(Some(7)), sign(None()))
    // negative zero positive none
}
```

Without `case Some(_)` the build fails with [GALA-E0002](/docs/errors/gala-e0002/), `missing cases: Some(...)`, rather than panicking at run time on a negative number. Nested patterns are checked the same way: for an `Option[Option[int]]`, `Some(Some(_))` and `Some(None())` together cover `Some`.

---

## Guard Clauses

Add `if` conditions after a pattern to refine the match. Guards have access to all variables extracted by the pattern:

<!-- doc-check: fragment -->
```gala
val res = x match {
    case i: int if i > 100 => "Large integer"
    case i: int if i > 0   => "Positive integer"
    case Person(name, age) if age < 18 => s"$name is a minor"
    case _ => "Other"
}
```

Guards are evaluated after the pattern matches. If the guard fails, the next `case` is tried.

---

## Alternative Patterns

Several patterns can share one arm, separated by `|`. The arm matches when any alternative matches, at the top of a `case` or nested inside an extractor or tuple. Alternatives count toward exhaustiveness, so `Click(_, _) | Tap(_, _)` covers both variants:

```gala
package main

sealed type Event {
    case Click(X int, Y int)
    case Tap(X int, Y int)
    case Key(Code int)
    case Quit()
}

func describe(e Event) string = e match {
    case Click(_, _) | Tap(_, _) => "pointer"
    case Key(9 | 13 | 32)        => "whitespace key"
    case Key(_)                  => "other key"
    case Quit()                  => "quit"
}

func main() {
    Println(describe(Tap(1, 2)))
    Println(describe(Key(13)))
    Println(describe(Key(65)))
    Println(describe(Quit()))
}
```

Alternatives bind no names: `case Some(n) | None()` is rejected ([GALA-E0071](/docs/errors/gala-e0071/)). In a pattern `|` is never Go's bitwise OR; match a bitwise value with a guard.

---

## Named Sub-Patterns

In a pattern on a sealed variant or a struct, `Field = p` matches the field of that name, as a named argument fills it at construction. Fields left out match anything:

```gala
package main

sealed type Shape {
    case Circle(Radius int)
    case Rect(Width int, Height int)
}

func height(s Shape) int = s match {
    case Circle(Radius = r) => 2 * r
    case Rect(Height = h)   => h
}

func main() {
    Println(height(Rect(1, 2)))
}
```

A name that matches no field, or a field matched twice, is [GALA-E0073](/docs/errors/gala-e0073/).

---

## Type-Based Matching

Match on the runtime type of a value. This is useful with `any` or interface types:

```gala
val x any = "hello"

val res = x match {
    case s: string => s"string: $s"
    case i: int    => s"int: $i"
    case _         => "unknown"
}
```

### Generic Type Matching

Match against specific instantiations of generic types:

```gala
type Wrap[T any] struct { Value T }

val w any = Wrap[int](Value = 42)
val res = w match {
    case w: Wrap[int]    => s"Wrapped int: ${w.Value}"
    case w: Wrap[string] => s"Wrapped string: ${w.Value}"
    case _               => "Other"
}
```

### Wildcard Generic Type Matching

Use `[_]` to match any instantiation of a generic type:

```gala
type Wrap[T any] struct { Value T }
func (w Wrap[T]) GetValue() any = w.Value

val w = Wrap(Value = "hello")
val res = w match {
    case w1: Wrap[_] => s"Matched Wrap[_]: ${w1.GetValue()}"
    case _           => "Other"
}
```

---

## Nested Patterns

Patterns compose. You can nest extractors inside extractors for deep matching:

```gala
type Even struct {}
func (e Even) Unapply(i int) Option[int] = if (i % 2 == 0) Some(i) else None()

val opt = Some(10)
opt match {
    case Some(Even(n)) => Println("Found some even number", n)
    case Some(n)       => Println("Found some odd number", n)
    case None()        => Println("Nothing found")
}
```

Nested patterns work to arbitrary depth. The transpiler chains the `Unapply` calls automatically.

---

## Sequence Patterns

GALA supports Scala-like sequence pattern matching for collections that implement the `Seq` interface (such as `Array` and `List` from `collection_immutable`). Use `...` to match remaining elements:

```gala
import . "martianoff/gala/collection_immutable"

val arr = ArrayOf(1, 2, 3, 4, 5)

// Extract head and capture tail
val res = arr match {
    case Array(head, tail...) => s"Head: $head, Tail size: ${tail.Size()}"
    case _ => "Empty"
}
```

### Rest Pattern Variants

- `_...` — match and discard remaining elements
- `name...` — match and capture remaining elements as a sequence
- no rest — match exactly that many elements: `Array(x, y)` matches a two-element array only, and `List()` the empty list

```gala
val list = ListOf("a", "b", "c", "d")

// Capture first two, bind rest
val res = list match {
    case List(first, second, rest...) => s"$first, $second, rest size: ${rest.Size()}"
    case _ => "Not enough elements"
}

// Check minimum length without capturing
val hasThree = list match {
    case List(_, _, _, _...) => "Has at least 3 elements"
    case _                   => "Less than 3 elements"
}
```

---

## Custom Extractors (Unapply)

Any struct with an `Unapply` method can be used as a pattern. Extractors come in two forms:

### Option-Returning Extractors (Value Extraction)

Return `Option[T]` — `Some` means the pattern matched, `None` means it did not:

```gala
type Even struct {}
func (e Even) Unapply(i int) Option[int] = if (i % 2 == 0) Some(i) else None()

val number = 42
val description = number match {
    case Even(n) => s"$n is even"
    case _       => s"$number is odd"
}
```

### Boolean-Returning Extractors (Guard Patterns)

Return `bool` for simple yes/no matching without value extraction:

```gala
type Positive struct {}
func (p Positive) Unapply(i int) bool = i > 0
```

### Instance Extractors (Variable-Based)

In addition to type-based extractors (`Even{}.Unapply(x)`), GALA supports **instance extractors** — variables whose type defines `Unapply`. This is how `Regex` enables pattern matching:

```gala
import "martianoff/gala/regex"
import . "martianoff/gala/collection_immutable"

val dateRegex = regex.MustCompile("(\\d{4})-(\\d{2})-(\\d{2})")

val result = "2024-01-15" match {
    case dateRegex(Array(year, month, day)) => s"$year-$month-$day"
    case _ => "not a date"
}
```

Here `dateRegex` is a `val` holding a `Regex` value. The transpiler detects that `Regex` has an `Unapply(string) Option[Array[string]]` method and generates `dateRegex.Unapply(input)`. The nested `Array(year, month, day)` pattern then destructures the capture groups using sequence matching.

Instance extractors work with any type that defines `Unapply` returning `Option[T]` or `bool`:

```gala
val emailRegex = regex.MustCompile("([\\w.]+)@([\\w.]+)")

val parts = "user@example.com" match {
    case emailRegex(Array(user, domain)) => s"User: $user, Domain: $domain"
    case _ => "not an email"
}
```

#### JSON Pattern Matching

The `json` package's `Codec[T]` works the same way — a codec value is an instance extractor that attempts to parse a JSON string into the target type:

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/json"

struct Person(Name string, Age int)

val codec = Codec[Person](AsIs())

val result = jsonStr match {
    case codec(p) => s"Found: ${p.Name}"
    case _ => "invalid JSON"
}
```

---

## Sealed Views

A type that is not sealed itself can still be matched with a sealed type's variants: give it a method `MatchView() S`, `S` sealed. A match whose cases name `S`'s variants reads the subject through `MatchView()`, once, and is checked for exhaustiveness over `S`:

```gala
package main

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

See [Sealed Views](/docs/language-reference/#sealed-views) for the rules.

---

## Boolean Exhaustive Match

Matching on a boolean with both `true` and `false` branches is exhaustive — no `case _` needed:

<!-- doc-check: fragment -->
```gala
val desc = flag match {
    case true  => "enabled"
    case false => "disabled"
}
```

---

## Comparison: GALA match vs Go switch

<table>
<tr><th>GALA</th><th>Go</th></tr>
<tr>
<td>

<pre><code class="language-gala">val msg = shape match {
    case Circle(r)      => f"r=$r%.1f"
    case Rectangle(w,h) => f"$w%.0fx$h%.0f"
    case Point()        => "point"
}</code></pre>

</td>
<td>

<pre><code class="language-go">var msg string
switch s := shape.(type) {
case Circle:
    msg = fmt.Sprintf("r=%.1f", s.Radius)
case Rectangle:
    msg = fmt.Sprintf("%.0fx%.0f", s.Width, s.Height)
case Point:
    msg = "point"
}</code></pre>

</td>
</tr>
</table>

| Feature | GALA match | Go switch |
|---------|-----------|-----------|
| Expression (returns a value) | Yes | No |
| Struct destructuring | Yes | No |
| Exhaustive checking | Yes (sealed types, booleans) | No |
| Guard clauses | Yes (`if` after pattern) | No (separate `if` inside case) |
| Several values per case | Yes (`case 1 \| 2`, nested too) | Yes (`case 1, 2:`, top level only) |
| Nested patterns | Yes | No |
| Custom extractors | Yes (Unapply) | No |
| Instance extractors | Yes (variable Unapply) | No |
| Sequence patterns | Yes (head, tail...) | No |
| Type matching | Yes (`case x: Type`) | Yes (`case Type:`) |

---

## Further Reading

- [Sealed Types](/features/sealed-types/) — defining closed type hierarchies
- [Error Handling](/features/error-handling/) — pattern matching on Option, Either, and Try
- [Immutability](/features/immutability/) — safe data by default
