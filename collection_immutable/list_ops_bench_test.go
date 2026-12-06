package collection_immutable

// Benchmarks of the List operations that build or scan a list, at a small, a
// medium and a large size, reporting time and allocations per operation. Run
// with:
//
//	bazel run //collection_immutable:collections_bench -- -test.bench=BenchmarkListOps -test.benchmem -test.run='^$'

import (
	"fmt"
	"testing"

	. "martianoff/gala/std"
)

var listBenchSizes = []int{8, 100, 10000}

func listOfSize(n int) List[int] {
	l := EmptyList[int]()
	for i := n - 1; i >= 0; i-- {
		l = l.Prepend(i)
	}
	return l
}

func benchListOp(b *testing.B, op func(l List[int]) int) {
	for _, n := range listBenchSizes {
		l := listOfSize(n)
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				sinkInt = op(l)
			}
		})
	}
}

func BenchmarkListOpsContains(b *testing.B) {
	benchListOp(b, func(l List[int]) int {
		if l.Contains(-1) {
			return 1
		}
		return 0
	})
}

func BenchmarkListOpsMap(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return List_Map(l, func(x int) int { return x + 1 }).Size() })
}

func BenchmarkListOpsFilter(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.Filter(func(x int) bool { return x%2 == 0 }).Size() })
}

func BenchmarkListOpsFlatMap(b *testing.B) {
	benchListOp(b, func(l List[int]) int {
		return List_FlatMap(l, func(x int) List[int] { return ListOf(x, x) }).Size()
	})
}

func BenchmarkListOpsCollect(b *testing.B) {
	benchListOp(b, func(l List[int]) int {
		return List_Collect(l, func(x int) Option[int] {
			if x%2 == 0 {
				return Some[int]{}.Apply(x)
			}
			return None[int]{}.Apply()
		}).Size()
	})
}

func BenchmarkListOpsTake(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.Take(l.Size() - 1).Size() })
}

func BenchmarkListOpsTakeWhile(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.TakeWhile(func(x int) bool { return x < l.Size()-1 }).Size() })
}

func BenchmarkListOpsDrop(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.Drop(l.Size() - 1).Size() })
}

func BenchmarkListOpsDropWhile(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.DropWhile(func(x int) bool { return x < l.Size()-1 }).Size() })
}

func BenchmarkListOpsInit(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.Init().Size() })
}

func BenchmarkListOpsUpdated(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return l.Updated(l.Size()-1, -1).Size() })
}

func BenchmarkListOpsFoldRight(b *testing.B) {
	benchListOp(b, func(l List[int]) int {
		return List_FoldRight(l, 0, func(x int, acc int) int { return acc + x })
	})
}

func BenchmarkListOpsZip(b *testing.B) {
	benchListOp(b, func(l List[int]) int { return List_Zip(l, l).Size() })
}

func BenchmarkListOpsFlatten(b *testing.B) {
	benchListOp(b, func(l List[int]) int {
		return Flatten(List_Map(l, func(x int) List[int] { return ListOf(x) })).Size()
	})
}
