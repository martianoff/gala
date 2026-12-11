package stream

// Benchmarks of Stream, reporting time and allocations per operation. Run with:
//
//	bazel run //stream:stream_bench -- -test.bench=. -test.benchmem -test.run='^$'

import (
	"fmt"
	"testing"

	. "martianoff/gala/std"
)

var sinkInt int

func BenchmarkStreamRangeFold(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInt = Stream_Fold(Range(0, 10000), 0, func(acc int, x int) int { return acc + x })
	}
}

func BenchmarkStreamMapFilterTake(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		s := Stream_Map(From(0), func(x int) int { return x * 3 }).Filter(func(x int) bool { return x%2 == 0 }).Take(500)
		sinkInt = Stream_ToList(s).Size()
	}
}

func BenchmarkStreamForEach(b *testing.B) {
	s := Range(0, 10000)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		s.ForEach(func(x int) { sinkInt += x })
	}
}

// The operations below skip elements when the head is forced. Each runs over
// Range(0, n) at a small, a medium and a large n.
var streamSkipSizes = []int{8, 100, 10000}

func benchStreamSkip(b *testing.B, op func(s Stream[int], n int) int) {
	for _, n := range streamSkipSizes {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				sinkInt = op(Range(0, n), n)
			}
		})
	}
}

// ToList over Range(0, n) at a small, a medium and a large n.
func BenchmarkStreamToList(b *testing.B) {
	for _, n := range streamSkipSizes {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				sinkInt = Stream_ToList(Range(0, n)).Size()
			}
		})
	}
}

func BenchmarkStreamSkipFilter(b *testing.B) {
	benchStreamSkip(b, func(s Stream[int], n int) int {
		return s.Filter(func(x int) bool { return x == n-1 }).HeadOrElse(-1)
	})
}

func BenchmarkStreamSkipCollect(b *testing.B) {
	benchStreamSkip(b, func(s Stream[int], n int) int {
		return Stream_Collect(s, func(x int) Option[int] {
			if x == n-1 {
				return Some[int]{}.Apply(x)
			}
			return None[int]{}.Apply()
		}).HeadOrElse(-1)
	})
}

func BenchmarkStreamSkipDrop(b *testing.B) {
	benchStreamSkip(b, func(s Stream[int], n int) int { return s.Drop(n - 1).HeadOrElse(-1) })
}

func BenchmarkStreamSkipDropWhile(b *testing.B) {
	benchStreamSkip(b, func(s Stream[int], n int) int {
		return s.DropWhile(func(x int) bool { return x < n-1 }).HeadOrElse(-1)
	})
}

func BenchmarkStreamSkipFilterAll(b *testing.B) {
	benchStreamSkip(b, func(s Stream[int], n int) int {
		return s.Filter(func(x int) bool { return x%2 == 0 }).Count()
	})
}

// A stream built by n Append calls, then read to the end.
func BenchmarkStreamAppendBuilt(b *testing.B) {
	for _, n := range []int{8, 100, 1000} {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				s := Empty[int]()
				for j := 0; j < n; j++ {
					s = s.Append(j)
				}
				sinkInt = s.Count()
			}
		})
	}
}

// Reading Range(0, n).Concat(Of(-1)): every element of the first segment passes
// through Concat.
func BenchmarkStreamConcatRead(b *testing.B) {
	for _, n := range streamSkipSizes {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				sinkInt = Range(0, n).Concat(Of(-1)).Count()
			}
		})
	}
}
