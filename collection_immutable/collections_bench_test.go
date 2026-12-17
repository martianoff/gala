package collection_immutable

// Benchmarks of the immutable collections, reporting time and allocations per
// operation. Run with:
//
//	bazel run //collection_immutable:collections_bench -- -test.bench=. -test.benchmem -test.run='^$'

import (
	"fmt"
	"testing"
)

const benchSize = 10000

func benchKeys() []int {
	keys := make([]int, benchSize)
	for i := range keys {
		keys[i] = (i * 7919) % benchSize
	}
	return keys
}

func buildList() List[int] {
	l := EmptyList[int]()
	for i := 0; i < benchSize; i++ {
		l = l.Prepend(i)
	}
	return l
}

func buildArray() Array[int] {
	a := EmptyArray[int]()
	for i := 0; i < benchSize; i++ {
		a = a.Append(i)
	}
	return a
}

func buildHashMap(keys []int) HashMap[int, int] {
	m := EmptyHashMap[int, int]()
	for _, k := range keys {
		m = m.Put(k, k)
	}
	return m
}

func buildHashSet(keys []int) HashSet[int] {
	s := EmptyHashSet[int]()
	for _, k := range keys {
		s = s.Add(k)
	}
	return s
}

func buildTreeMap(keys []int) TreeMap[int, int] {
	m := EmptyTreeMap[int, int]()
	for _, k := range keys {
		m = m.Put(k, k)
	}
	return m
}

func buildTreeSet(keys []int) TreeSet[int] {
	s := EmptyTreeSet[int]()
	for _, k := range keys {
		s = s.Add(k)
	}
	return s
}

var sinkInt int
var sinkBool bool

func BenchmarkListBuild(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInt = buildList().Size()
	}
}

func BenchmarkListMapFold(b *testing.B) {
	l := buildList()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = List_FoldLeft(List_Map(l, func(x int) int { return x + 1 }), 0, func(acc int, x int) int { return acc + x })
	}
}

func BenchmarkListFilter(b *testing.B) {
	l := buildList()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = l.Filter(func(x int) bool { return x%2 == 0 }).Size()
	}
}

func BenchmarkArrayBuild(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		sinkInt = buildArray().Size()
	}
}

func BenchmarkArrayGet(b *testing.B) {
	a := buildArray()
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sinkInt += a.Get(k)
		}
	}
}

func BenchmarkArrayPrepend(b *testing.B) {
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		a := EmptyArray[int]()
		for j := 0; j < benchSize; j++ {
			a = a.Prepend(j)
		}
		sinkInt = a.Size()
	}
}

// BenchmarkArrayGetPrefixed reads an Array whose prepend buffer is non-empty,
// so lookups go through both the buffer and the trie.
func BenchmarkArrayGetPrefixed(b *testing.B) {
	a := buildArray()
	for j := 0; j < 16; j++ {
		a = a.Prepend(j)
	}
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sinkInt += a.Get(k)
		}
	}
}

func BenchmarkArrayUpdated(b *testing.B) {
	a := buildArray()
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		x := a
		for _, k := range keys[:1000] {
			x = x.Updated(k, k)
		}
		sinkInt = x.Size()
	}
}

func BenchmarkArrayForEach(b *testing.B) {
	a := buildArray()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a.ForEach(func(x int) { sinkInt += x })
	}
}

func BenchmarkArrayPartition(b *testing.B) {
	a := buildArray()
	even := func(x int) bool { return x%2 == 0 }
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = a.Partition(even).V1.Get().Size()
	}
}

// halfDistinct holds benchSize ints, each value twice.
func halfDistinct() []int {
	xs := make([]int, benchSize)
	for i := range xs {
		xs[i] = i % (benchSize / 2)
	}
	return xs
}

func BenchmarkArrayDistinct(b *testing.B) {
	a := ArrayFromSlice(halfDistinct())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = a.Distinct().Size()
	}
}

func BenchmarkListDistinct(b *testing.B) {
	l := ListFromSlice(halfDistinct())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = l.Distinct().Size()
	}
}

func BenchmarkArrayContains(b *testing.B) {
	a := buildArray()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = a.Contains(benchSize - 1)
	}
}

// BenchmarkArrayGrouped: Grouped's cost grows linearly with the length, so
// ns/op at 2,000,000 elements is about 20 times that at 100,000.
func BenchmarkArrayGrouped(b *testing.B) {
	for _, n := range []int{100_000, 2_000_000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			a := ArrayTabulate(n, func(i int) int { return i })
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				sinkInt = Array_Grouped(a, 16).Size()
			}
		})
	}
}

// BenchmarkArraySlice: a short Slice near the start of a long Array costs the
// same as one near its end.
func BenchmarkArraySlice(b *testing.B) {
	a := ArrayTabulate(1_000_000, func(i int) int { return i })
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = a.Slice(1000, 1016).Size()
	}
}

func BenchmarkHashMapBuild(b *testing.B) {
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = buildHashMap(keys).Size()
	}
}

func BenchmarkHashMapGet(b *testing.B) {
	keys := benchKeys()
	m := buildHashMap(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sinkBool = m.Get(k).IsDefined()
		}
	}
}

func BenchmarkHashMapRemove(b *testing.B) {
	keys := benchKeys()
	m := buildHashMap(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		x := m
		for _, k := range keys[:1000] {
			x = x.Remove(k)
		}
		sinkInt = x.Size()
	}
}

func BenchmarkHashSetBuild(b *testing.B) {
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = buildHashSet(keys).Size()
	}
}

func BenchmarkHashSetContains(b *testing.B) {
	keys := benchKeys()
	s := buildHashSet(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sinkBool = s.Contains(k)
		}
	}
}

func BenchmarkTreeMapBuild(b *testing.B) {
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = buildTreeMap(keys).Size()
	}
}

func BenchmarkTreeMapGet(b *testing.B) {
	keys := benchKeys()
	m := buildTreeMap(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sinkBool = m.Get(k).IsDefined()
		}
	}
}

func BenchmarkTreeMapRemove(b *testing.B) {
	keys := benchKeys()
	m := buildTreeMap(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		x := m
		for _, k := range keys[:1000] {
			x = x.Remove(k)
		}
		sinkInt = x.Size()
	}
}

func BenchmarkTreeMapForEach(b *testing.B) {
	m := buildTreeMap(benchKeys())
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.ForEachKV(func(k int, v int) { sinkInt += v })
	}
}

func BenchmarkTreeSetBuild(b *testing.B) {
	keys := benchKeys()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkInt = buildTreeSet(keys).Size()
	}
}

func BenchmarkTreeSetContains(b *testing.B) {
	keys := benchKeys()
	s := buildTreeSet(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, k := range keys {
			sinkBool = s.Contains(k)
		}
	}
}

func BenchmarkTreeSetRemove(b *testing.B) {
	keys := benchKeys()
	s := buildTreeSet(keys)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		x := s
		for _, k := range keys[:1000] {
			x = x.Remove(k)
		}
		sinkInt = x.Size()
	}
}

// The Equal benchmarks compare two collections built separately with the same
// elements, which is what `a == b` on them costs: == lowers to Equal. They
// visit every element.

func BenchmarkListEqual(b *testing.B) {
	x, y := buildList(), buildList()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = x.Equal(y)
	}
}

func BenchmarkArrayEqual(b *testing.B) {
	x, y := buildArray(), buildArray()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = x.Equal(y)
	}
}

func BenchmarkHashSetEqual(b *testing.B) {
	keys := benchKeys()
	x, y := buildHashSet(keys), buildHashSet(keys)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = x.Equal(y)
	}
}

func BenchmarkHashMapEqual(b *testing.B) {
	keys := benchKeys()
	x, y := buildHashMap(keys), buildHashMap(keys)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = x.Equal(y)
	}
}

func BenchmarkTreeSetEqual(b *testing.B) {
	keys := benchKeys()
	x, y := buildTreeSet(keys), buildTreeSet(keys)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = x.Equal(y)
	}
}

func BenchmarkTreeMapEqual(b *testing.B) {
	keys := benchKeys()
	x, y := buildTreeMap(keys), buildTreeMap(keys)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sinkBool = x.Equal(y)
	}
}
