---
layout: default
title: "Time Utilities in GALA - Duration and Instant Types"
description: "GALA's time utilities. Duration type for time spans and Instant for timestamps — with functional operations and Go time.Duration/time.Time interop."
keywords: "gala time utils, go duration type, golang time utilities, gala instant type"
permalink: /docs/time-utils/
last_modified_at: 2026-12-17
---

<p class="breadcrumb"><a href="/">Home</a> / <a href="/docs/">Docs</a> / Time Utilities</p>

# Time Utils

The `time_utils` package provides immutable types for working with time in GALA. It offers `Duration` for representing lengths of time and `Instant` for representing specific moments in time.

## Import

<!-- doc-check: fragment -->
```gala
import . "martianoff/gala/time_utils"
```

## Duration

`Duration` represents a length of time stored as nanoseconds, like Go's `time.Duration` (about ±292 years). All operations return new Duration values (immutable); one whose result does not fit panics rather than wrap.

### Creating Durations

<!-- doc-check: fragment -->
```gala
// From various time units
val ns = Nanoseconds(1000)
val us = Microseconds(500)
val ms = Milliseconds(100)
val sec = Seconds(30)
val min = Minutes(5)
val hr = Hours(2)
val day = Days(1)

// Zero duration
val zero = ZeroDuration()

// From Go time.Duration
val goDur = FromGoDuration(time.Second * 5)

// Between two instants
val elapsed = Between(start, end)
```

### Duration Operations

```gala
val d1 = Seconds(30)
val d2 = Seconds(15)

// Arithmetic
val sum = d1.Plus(d2)       // 45 seconds
val diff = d1.Minus(d2)     // 15 seconds
val doubled = d1.Multiply(2) // 60 seconds
val halved = d1.Divide(2)   // 15 seconds

// Sign operations
val neg = d1.Negate()       // -30 seconds
val abs = neg.Abs()         // 30 seconds

// Predicates
d1.IsZero()                 // false
d1.IsPositive()             // true
d1.IsNegative()             // false

// Comparison
d1.Compare(d2)              // 1 (d1 > d2)
d1.Equals(d2)               // false
```

### Duration Conversions

```gala
val d = Hours(2).Plus(Minutes(30))

d.ToNanos()                 // nanoseconds
d.ToMicros()                // microseconds
d.ToMillis()                // milliseconds
d.ToSeconds()               // 9000
d.ToMinutes()               // 150
d.ToHours()                 // 2
d.ToDays()                  // 0

d.ToGoDuration()            // Go time.Duration
d.String()                  // "2h30m0s"
```

## Instant

`Instant` represents a specific moment in time, stored as seconds and nanoseconds since the Unix epoch like Go's `time.Time`. All operations return new Instant values (immutable).

### Creating Instants

```gala
// Current time
val now = Now()

// From Unix timestamps
val fromSecs = FromUnixSeconds(1704067200)
val fromMillis = FromUnixMillis(1704067200000)
val fromNanos = FromUnixNanos(1704067200000000000)

// Unix epoch (January 1, 1970 UTC)
val epoch = UnixEpoch()

// From Go time.Time
val fromGo = FromGoTime(time.Now())

// Parsing strings
val parsed = ParseISO("2024-01-15T10:30:00Z")           // Option[Instant]
val rfc3339 = ParseRFC3339("2024-01-15T10:30:00Z")     // Option[Instant]
val nano = ParseRFC3339Nano("2024-01-15T10:30:00.123456789Z")
val custom = Parse("2006-01-02 15:04", "2024-01-15 15:04") // Option[Instant]
```

An `Instant` holds seconds and nanoseconds, as Go's `time.Time` does. It covers about
years -292277022399 to 292277024627, every time whose calendar Go computes:
conversions, parsing, truncation and `Plus`/`Minus` are exact, and a result outside
that range panics.
`Parse` gives `None` for a layout without a year, such as `time.Kitchen`, which Go would
read as year 0; parse it with `ParseTimeOfDay` (see [Time of Day](#time-of-day)). The `int64` counts — `UnixNanos()` (about 1677-09-21 to 2262-04-11 UTC),
`UnixMillis()`, and a `Duration` (about ±292 years, as from `Between`, `Since`, `Until` or
the `Duration` constructors and arithmetic) — panic when the count does not fit, rather
than wrap.

### Instant Operations

<!-- doc-check: fragment -->
```gala
val i1 = FromUnixSeconds(1000)
val i2 = FromUnixSeconds(2000)

// Add/subtract durations
val later = i1.Plus(Hours(1))
val earlier = i1.Minus(Minutes(30))

// Calculate durations between instants
val until = i1.Until(i2)    // Duration from i1 to i2
val since = i2.Since(i1)    // Duration from i1 to i2

// Comparison
i1.IsBefore(i2)             // true
i1.IsAfter(i2)              // false
i1.Equals(i2)               // false
i1.Compare(i2)              // -1

// Min/Max
i1.Min(i2)                  // i1 (earlier)
i1.Max(i2)                  // i2 (later)

// Relative to now
val elapsed = pastInstant.SinceNow()   // Duration since instant
val remaining = futureInstant.UntilNow() // Duration until instant (negative if past)
```

### Instant Accessors

```gala
val i = ParseISO("2024-06-15T10:30:45Z").Get()

// Unix timestamps
i.UnixSeconds()             // seconds since epoch
i.UnixMillis()              // milliseconds since epoch
i.UnixNanos()               // nanoseconds since epoch

// Date components (UTC)
i.Year()                    // 2024
i.Month()                   // 6
i.Day()                     // 15
i.Hour()                    // 10
i.Minute()                  // 30
i.Second()                  // 45
i.Nanosecond()              // 0
i.Weekday()                 // 6 (Saturday, 0=Sunday)
i.YearDay()                 // 167

// Go interop
i.ToGoTime()                // time.Time in UTC
```

### Formatting

```gala
val i = Now()

i.FormatISO()               // "2024-06-15T10:30:45Z"
i.FormatRFC3339()           // "2024-06-15T10:30:45Z"
i.FormatRFC3339Nano()       // "2024-06-15T10:30:45.123456789Z"
i.Format(time.Kitchen)      // "10:30AM"
i.String()                  // ISO 8601 format
```

### Truncation

```gala
val i = ParseRFC3339Nano("2024-06-15T10:30:45.123456789Z").Get()

i.TruncateToSecond()        // 2024-06-15T10:30:45Z
i.TruncateToMinute()        // 2024-06-15T10:30:00Z
i.TruncateToHour()          // 2024-06-15T10:00:00Z
i.TruncateToDay()           // 2024-06-15T00:00:00Z
```

### Timezone Operations

```gala
val i = Now()

// Get time in specific timezone
val inNY = i.InTimezone("America/New_York")  // Option[time.Time]
val inTokyo = i.InTimezone("Asia/Tokyo")     // Option[time.Time]

inNY match {
    case Some(t) => Println(t.Format(time.RFC3339))
    case _ => Println("Invalid timezone")
}
```

## Time of Day

`TimeOfDay` is a time of day on a 24-hour clock with no date and no time zone: hour,
minute, second and nanosecond. `Parse` gives `None` for a layout without a year;
`ParseTimeOfDay` reads such a layout, such as `time.Kitchen`, `time.TimeOnly`,
`time.Stamp` or `"15:04"`, as a time of day. Times of day compare by their clock
reading, and `On` puts one on a date as an `Instant`.

```gala
// Parsing and constructing
val opening = ParseTimeOfDay(time.Kitchen, "9:30AM")  // Option[TimeOfDay]
val closing = ParseTimeOfDay("15:04", "17:45")        // Option[TimeOfDay]
val noon = TimeOfDayOf(12, 0)                          // Option[TimeOfDay]: None out of range
val precise = TimeOfDayOf(23, 59, 59, 999999999)
val start = Midnight()

// Accessors and formatting
val t = opening.Get()
t.Hour()                   // 9
t.Minute()                 // 30
t.String()                 // "09:30:00" (with a fraction when there is one)
t.Format(time.Kitchen)     // "9:30AM"
t.SinceMidnight()          // Duration of 9h30m

// Comparison
t.IsBefore(closing.Get())  // true
t.Compare(closing.Get())   // -1
t.Max(closing.Get())       // 17:45:00

// On a date, and back
val day = ParseISO("2024-06-15T22:10:00Z").Get()
t.On(day)                  // 2024-06-15T09:30:00Z: the time of day on day's UTC date
day.TimeOfDay()            // 22:10:00, in UTC
```

A layout with date or zone elements parses too: the time of day is the clock reading
written in the value, and the rest is dropped. A layout with no hour (no `15`, `3` or
`03` element), such as `time.DateOnly`, gives `None`, as Go would read every value as
midnight. `TimeOfDay` implements `Ordered`
(`Compare`), so it can key a `TreeMap` or sort.

## Timer Utilities

```gala
// Sleep for a duration
Sleep(Seconds(1))

// Get instant after duration from now
val deadline = After(Minutes(5))
```

## Pattern Matching Extractors

The package provides extractors for pattern matching on Instant values.

### InstantComponents

Extract year, month, day, hour, minute, second:

```gala
val i = Now()

i match {
    case InstantComponents(year, month, day, hour, minute, second) =>
        Println(f"$year%d-$month%02d-$day%02d $hour%02d:$minute%02d:$second%02d")
    case _ => Println("Unknown")
}
```

### DateOnly

Extract just the date components:

```gala
val i = Now()

i match {
    case DateOnly(year, month, day) =>
        Println(f"$year%d-$month%02d-$day%02d")
    case _ => Println("Unknown")
}
```

### TimeOnly

Extract just the time components:

```gala
val i = Now()

i match {
    case TimeOnly(hour, minute, second) =>
        Println(f"$hour%02d:$minute%02d:$second%02d")
    case _ => Println("Unknown")
}
```

## Complete Example

```gala
package main

import . "martianoff/gala/time_utils"

func main() {
    // Measure execution time
    val start = Now()

    // Do some work
    Sleep(Milliseconds(100))

    val elapsed = start.SinceNow().Abs()
    Println(s"Execution took ${elapsed.String()}")

    // Parse and format dates
    val parsed = ParseISO("2024-12-25T00:00:00Z")
    parsed match {
        case Some(christmas) => {
            val daysUntil = Now().Until(christmas).ToDays()
            Println(s"Days until Christmas: $daysUntil")
        }
        case _ =>
            Println("Failed to parse date")
    }

    // Work with durations
    val workday = Hours(8)
    val lunch = Minutes(30)
    val actualWork = workday.Minus(lunch)
    Println(s"Actual work time: ${actualWork.String()}")

    // Extract components
    val now = Now()
    now match {
        case DateOnly(y, m, d) =>
            Println(f"Today is $y%d-$m%02d-$d%02d")
        case _ =>
            Println("Unknown")
    }
}
```

## API Reference

### Duration Methods

| Method | Return Type | Description |
|--------|-------------|-------------|
| `Plus(other)` | `Duration` | Add two durations; panics on overflow |
| `Minus(other)` | `Duration` | Subtract duration; panics on overflow |
| `Multiply(factor)` | `Duration` | Multiply by factor; panics on overflow |
| `Divide(divisor)` | `Duration` | Divide by divisor; panics on overflow (smallest Duration / -1) |
| `Abs()` | `Duration` | Absolute value; the smallest Duration gives the largest, as in Go |
| `Negate()` | `Duration` | Negate duration; panics on overflow |
| `IsZero()` | `bool` | Check if zero |
| `IsPositive()` | `bool` | Check if positive |
| `IsNegative()` | `bool` | Check if negative |
| `Compare(other)` | `int` | Compare (-1, 0, 1) |
| `Equals(other)` | `bool` | Check equality |
| `ToNanos()` | `int64` | Get nanoseconds |
| `ToMicros()` | `int64` | Get microseconds |
| `ToMillis()` | `int64` | Get milliseconds |
| `ToSeconds()` | `int64` | Get seconds |
| `ToMinutes()` | `int64` | Get minutes |
| `ToHours()` | `int64` | Get hours |
| `ToDays()` | `int64` | Get days |
| `ToGoDuration()` | `time.Duration` | Convert to Go duration |
| `String()` | `string` | Human-readable string |

### Instant Methods

| Method | Return Type | Description |
|--------|-------------|-------------|
| `Plus(d)` | `Instant` | Add duration; panics outside the Instant range |
| `Minus(d)` | `Instant` | Subtract duration; panics outside the Instant range |
| `Until(other)` | `Duration` | Duration to other instant; panics past about ±292 years |
| `Since(other)` | `Duration` | Duration from other instant; panics past about ±292 years |
| `IsBefore(other)` | `bool` | Check if before |
| `IsAfter(other)` | `bool` | Check if after |
| `Equals(other)` | `bool` | Check equality |
| `Compare(other)` | `int` | Compare (-1, 0, 1) |
| `Min(other)` | `Instant` | Earlier instant |
| `Max(other)` | `Instant` | Later instant |
| `UnixSeconds()` | `int64` | Unix seconds, rounded down like Go's `Unix()` |
| `UnixMillis()` | `int64` | Unix milliseconds, rounded down like Go's `UnixMilli()` |
| `UnixNanos()` | `int64` | Unix nanoseconds; panics outside about 1677–2262 |
| `ToGoTime()` | `time.Time` | Convert to Go time |
| `Format(layout)` | `string` | Format with layout |
| `FormatISO()` | `string` | ISO 8601 format |
| `FormatRFC3339()` | `string` | RFC 3339 format |
| `FormatRFC3339Nano()` | `string` | RFC 3339 with nanos |
| `String()` | `string` | ISO 8601 format |
| `Year()` | `int` | Get year |
| `Month()` | `int` | Get month (1-12) |
| `Day()` | `int` | Get day (1-31) |
| `Hour()` | `int` | Get hour (0-23) |
| `Minute()` | `int` | Get minute (0-59) |
| `Second()` | `int` | Get second (0-59) |
| `Nanosecond()` | `int` | Get nanosecond |
| `Weekday()` | `int` | Get weekday (0=Sun) |
| `YearDay()` | `int` | Get day of year |
| `InTimezone(tz)` | `Option[time.Time]` | Convert to timezone |
| `TruncateToSecond()` | `Instant` | Truncate to second |
| `TruncateToMinute()` | `Instant` | Truncate to minute |
| `TruncateToHour()` | `Instant` | Truncate to hour |
| `TruncateToDay()` | `Instant` | Truncate to day |
| `SinceNow()` | `Duration` | Duration since the instant (negative if it is in the future) |
| `UntilNow()` | `Duration` | Duration until the instant (negative if it is in the past) |
| `TimeOfDay()` | `TimeOfDay` | Time of day, in UTC |

### TimeOfDay Methods

| Method | Return Type | Description |
|--------|-------------|-------------|
| `Hour()` | `int` | Get hour (0-23) |
| `Minute()` | `int` | Get minute (0-59) |
| `Second()` | `int` | Get second (0-59) |
| `Nanosecond()` | `int` | Get nanosecond (0-999999999) |
| `SinceMidnight()` | `Duration` | Duration from midnight |
| `On(date)` | `Instant` | This time of day on `date`'s UTC date; panics outside the Instant range |
| `Format(layout)` | `string` | Format with layout; date elements read January 1 of year 0 |
| `String()` | `string` | `15:04:05`, with a fraction of a second when there is one |
| `Compare(other)` | `int` | Compare (-1, 0, 1) |
| `Equals(other)` | `bool` | Check equality |
| `IsBefore(other)` | `bool` | Check if earlier in the day |
| `IsAfter(other)` | `bool` | Check if later in the day |
| `Min(other)` | `TimeOfDay` | Earlier time of day |
| `Max(other)` | `TimeOfDay` | Later time of day |

### Constructor Functions

| Function | Return Type | Description |
|----------|-------------|-------------|
| `Nanoseconds(n)` | `Duration` | Create from nanoseconds |
| `Microseconds(n)` | `Duration` | Create from microseconds; panics on overflow |
| `Milliseconds(n)` | `Duration` | Create from milliseconds; panics on overflow |
| `Seconds(n)` | `Duration` | Create from seconds; panics on overflow |
| `Minutes(n)` | `Duration` | Create from minutes; panics on overflow |
| `Hours(n)` | `Duration` | Create from hours; panics on overflow |
| `Days(n)` | `Duration` | Create from days; panics on overflow |
| `ZeroDuration()` | `Duration` | Zero duration |
| `Between(start, end)` | `Duration` | Duration between instants; panics past about ±292 years |
| `FromGoDuration(d)` | `Duration` | From Go duration |
| `Now()` | `Instant` | Current instant |
| `FromUnixSeconds(s)` | `Instant` | From Unix seconds; panics outside the Instant range |
| `FromUnixMillis(ms)` | `Instant` | From Unix milliseconds |
| `FromUnixNanos(ns)` | `Instant` | From Unix nanoseconds |
| `FromGoTime(t)` | `Instant` | From Go time.Time; panics outside the Instant range |
| `UnixEpoch()` | `Instant` | Unix epoch |
| `Parse(layout, value)` | `Option[Instant]` | Parse with layout |
| `ParseISO(value)` | `Option[Instant]` | Parse ISO 8601 |
| `ParseRFC3339(value)` | `Option[Instant]` | Parse RFC 3339 |
| `ParseRFC3339Nano(value)` | `Option[Instant]` | Parse RFC 3339 with nanos |
| `TimeOfDayOf(h, m, s, ns)` | `Option[TimeOfDay]` | Time of day from clock fields (`s`, `ns` default to 0); `None` out of range |
| `Midnight()` | `TimeOfDay` | 00:00 |
| `ParseTimeOfDay(layout, value)` | `Option[TimeOfDay]` | Parse a time of day, also with a date-less layout |
| `Sleep(d)` | - | Sleep for duration |
| `After(d)` | `Instant` | Instant after duration |

---

See also: [Language Reference](/docs/language-reference/) | [Immutable Collections](/docs/immutable-collections/) | [Code Examples](/docs/examples/)
