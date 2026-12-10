package regex

// Benchmarks of FindFirst on a hit, an empty hit and a miss, reporting time and
// allocations per operation. Run with:
//
//	bazel run //regex:regex_bench -- -test.bench=. -test.benchmem -test.run='^$'

import (
	"strings"
	"testing"
)

var sinkBool bool

func benchFindFirst(b *testing.B, pattern string, input string) {
	r := MustCompile(pattern)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = r.FindFirst(input).IsDefined()
	}
}

func BenchmarkFindFirstHit(b *testing.B) { benchFindFirst(b, `\d+`, "order 12345 shipped") }

func BenchmarkFindFirstEmptyHit(b *testing.B) { benchFindFirst(b, `a*`, "bbb") }

func BenchmarkFindFirstMiss(b *testing.B) { benchFindFirst(b, `\d+`, "no digits in this line") }

func BenchmarkFindFirstMissLong(b *testing.B) {
	benchFindFirst(b, `\d+`, strings.Repeat("no digits here ", 1000))
}

func BenchmarkFindFirstHitLong(b *testing.B) {
	benchFindFirst(b, `\d+`, strings.Repeat("no digits here ", 1000)+"42")
}
