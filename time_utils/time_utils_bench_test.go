package time_utils

// Benchmarks of the Instant and Duration hot paths, reporting time and
// allocations per operation. Run with:
//
//	bazel run //time_utils:time_utils_bench -- -test.bench=. -test.benchmem -test.run='^$'

import (
	"testing"
	"time"
)

var (
	sinkInstant  Instant
	sinkDuration Duration
	sinkInt64    int64
	sinkInt      int
	sinkBool     bool
)

func benchInstants() (Instant, Instant) {
	return FromUnixNanos(1700000000123456789), FromUnixNanos(1700000123987654321)
}

func BenchmarkInstantPlus(b *testing.B) {
	a, _ := benchInstants()
	d := Milliseconds(1500)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInstant = a.Plus(d)
	}
}

func BenchmarkInstantMinus(b *testing.B) {
	a, _ := benchInstants()
	d := Milliseconds(1500)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInstant = a.Minus(d)
	}
}

func BenchmarkInstantCompare(b *testing.B) {
	a, c := benchInstants()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInt = a.Compare(c)
	}
}

func BenchmarkInstantIsBefore(b *testing.B) {
	a, c := benchInstants()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkBool = a.IsBefore(c)
	}
}

func BenchmarkInstantSince(b *testing.B) {
	a, c := benchInstants()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkDuration = c.Since(a)
	}
}

func BenchmarkInstantUnixNanos(b *testing.B) {
	a, _ := benchInstants()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInt64 = a.UnixNanos()
	}
}

func BenchmarkInstantYear(b *testing.B) {
	a, _ := benchInstants()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInt = a.Year()
	}
}

func BenchmarkFromGoTime(b *testing.B) {
	t := time.Date(2024, 1, 15, 10, 30, 0, 123, time.UTC)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInstant = FromGoTime(t)
	}
}

func BenchmarkParseRFC3339(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkBool = ParseRFC3339("2024-01-15T10:30:00Z").IsDefined()
	}
}

func BenchmarkDurationSecondsPlus(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkDuration = Seconds(int64(i)).Plus(Milliseconds(250))
	}
}
