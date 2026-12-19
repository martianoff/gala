package collection_mutable

// MkString and String tests: exact output for empty, single-element and
// multi-element collections, unusual separators, and a bound on the bytes a
// large join allocates, which a join that re-copies its prefix per element
// (quadratic in the output size) exceeds by orders of magnitude.

import (
	"runtime"
	"slices"
	"strings"
	"testing"
)

type mkStringCase struct {
	name string
	got  string
	want string
}

func checkMkStringCases(t *testing.T, cases []mkStringCase) {
	t.Helper()
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

func treeMapOf(keys ...int) *TreeMap[int, string] {
	m := EmptyTreeMap[int, string]()
	for _, k := range keys {
		m.Put(k, strings.Repeat("v", k))
	}
	return m
}

func TestMkStringOrderedCollections(t *testing.T) {
	checkMkStringCases(t, []mkStringCase{
		{"empty Array MkString", EmptyArray[int]().MkString(","), ""},
		{"empty Array String", EmptyArray[int]().String(), "Array()"},
		{"single Array String", ArrayOf(7).String(), "Array(7)"},
		{"Array MkString", ArrayOf(1, 2, 3).MkString(", "), "1, 2, 3"},
		{"Array empty separator", ArrayOf(1, 2, 3).MkString(""), "123"},
		{"Array of empty strings", ArrayOf("", "", "").MkString(","), ",,"},
		{"Array separator inside elements", ArrayOf("a", "", "b,c", "").MkString(","), "a,,b,c,"},
		{"Array String", ArrayOf(1, 2, 3).String(), "Array(1, 2, 3)"},
		{"empty List MkString", EmptyList[int]().MkString(","), ""},
		{"empty List String", EmptyList[int]().String(), "List()"},
		{"List MkString", ListOf(1, 2, 3).MkString(" <-> "), "1 <-> 2 <-> 3"},
		{"List String", ListOf(1, 2, 3).String(), "List(1, 2, 3)"},
		{"empty TreeMap MkString", EmptyTreeMap[int, string]().MkString(","), ""},
		{"empty TreeMap String", EmptyTreeMap[int, string]().String(), "TreeMap()"},
		{"TreeMap MkString", treeMapOf(2, 1).MkString("; "), "1 -> v; 2 -> vv"},
		{"TreeMap String", treeMapOf(2, 1).String(), "TreeMap(1 -> v, 2 -> vv)"},
		{"empty TreeSet MkString", EmptyTreeSet[int]().MkString(","), ""},
		{"empty TreeSet String", EmptyTreeSet[int]().String(), "TreeSet()"},
		{"TreeSet MkString", TreeSetOf(3, 1, 2).MkString(""), "123"},
		{"TreeSet String", TreeSetOf(3, 1, 2).String(), "TreeSet(1, 2, 3)"},
	})
}

func TestMkStringHashCollections(t *testing.T) {
	single := EmptyHashMap[int, string]()
	single.Put(1, "a")
	checkMkStringCases(t, []mkStringCase{
		{"empty HashMap MkString", EmptyHashMap[int, string]().MkString(","), ""},
		{"empty HashMap String", EmptyHashMap[int, string]().String(), "HashMap()"},
		{"single HashMap String", single.String(), "HashMap(1 -> a)"},
		{"empty HashSet MkString", EmptyHashSet[int]().MkString(","), ""},
		{"empty HashSet String", EmptyHashSet[int]().String(), "HashSet()"},
		{"single HashSet String", HashSetOf(5).String(), "HashSet(5)"},
	})
	m := EmptyHashMap[int, string]()
	m.Put(1, "a")
	m.Put(2, "b")
	m.Put(3, "c")
	parts := strings.Split(m.MkString("; "), "; ")
	slices.Sort(parts)
	if !slices.Equal(parts, []string{"1 -> a", "2 -> b", "3 -> c"}) {
		t.Errorf("HashMap MkString parts = %q", parts)
	}
	if got, want := m.String(), "HashMap("+m.MkString(", ")+")"; got != want {
		t.Errorf("HashMap String = %q, want %q", got, want)
	}
	setParts := strings.Split(HashSetOf(1, 2, 3).MkString(","), ",")
	slices.Sort(setParts)
	if !slices.Equal(setParts, []string{"1", "2", "3"}) {
		t.Errorf("HashSet MkString parts = %q", setParts)
	}
}

// allocatedBytes reports the bytes allocated while f runs.
func allocatedBytes(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// TestMkStringAllocatesLinearly joins 5000 parts. A linear join allocates a
// small multiple of the result; re-copying the prefix per element allocates
// about n/2 times the result (here over 100 MB).
func TestMkStringAllocatesLinearly(t *testing.T) {
	const n = 5000
	arr := EmptyArray[string]()
	list := EmptyList[string]()
	hm := EmptyHashMap[int, int]()
	hs := EmptyHashSet[int]()
	tm := EmptyTreeMap[int, int]()
	ts := EmptyTreeSet[int]()
	for i := 0; i < n; i++ {
		arr.Append("row of the table")
		list.Append("row of the table")
		hm.Put(i, i)
		hs.Add(i)
		tm.Put(i, i)
		ts.Add(i)
	}
	joins := []struct {
		name string
		join func() string
	}{
		{"Array.MkString", func() string { return arr.MkString("\n") }},
		{"Array.String", func() string { return arr.String() }},
		{"List.MkString", func() string { return list.MkString("\n") }},
		{"List.String", func() string { return list.String() }},
		{"HashMap.MkString", func() string { return hm.MkString("\n") }},
		{"HashMap.String", func() string { return hm.String() }},
		{"HashSet.MkString", func() string { return hs.MkString("\n") }},
		{"HashSet.String", func() string { return hs.String() }},
		{"TreeMap.MkString", func() string { return tm.MkString("\n") }},
		{"TreeMap.String", func() string { return tm.String() }},
		{"TreeSet.MkString", func() string { return ts.MkString("\n") }},
		{"TreeSet.String", func() string { return ts.String() }},
	}
	for _, j := range joins {
		var out string
		bytes := allocatedBytes(func() { out = j.join() })
		if limit := uint64(40*len(out)) + 1<<20; bytes > limit {
			t.Errorf("%s of %d parts (%d bytes) allocated %d bytes, want at most %d", j.name, n, len(out), bytes, limit)
		}
	}
}
