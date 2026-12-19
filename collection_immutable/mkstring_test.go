package collection_immutable

// MkString and String tests: exact output for empty, single-element and
// multi-element collections, unusual separators, and a bound on the bytes a
// large join allocates, which a join that re-copies its prefix per element
// (quadratic in the output size) exceeds by orders of magnitude.

import (
	"fmt"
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

func TestMkStringOrderedCollections(t *testing.T) {
	strs := ArrayOf("a", "", "b,c", "")
	checkMkStringCases(t, []mkStringCase{
		{"empty Array MkString", EmptyArray[int]().MkString(","), ""},
		{"empty Array String", EmptyArray[int]().String(), "Array()"},
		{"single Array MkString", ArrayOf(7).MkString(","), "7"},
		{"single Array String", ArrayOf(7).String(), "Array(7)"},
		{"Array MkString", ArrayOf(1, 2, 3).MkString(", "), "1, 2, 3"},
		{"Array empty separator", ArrayOf(1, 2, 3).MkString(""), "123"},
		{"Array long separator", ArrayOf(1, 2, 3).MkString(" <-> "), "1 <-> 2 <-> 3"},
		{"Array of empty strings", ArrayOf("", "", "").MkString(","), ",,"},
		{"Array separator inside elements", strs.MkString(","), "a,,b,c,"},
		{"Array String", ArrayOf(1, 2, 3).String(), "Array(1, 2, 3)"},
		{"empty List MkString", EmptyList[int]().MkString(","), ""},
		{"empty List String", EmptyList[int]().String(), "List()"},
		{"single List String", ListOf("x").String(), "List(x)"},
		{"List MkString", ListOf(1, 2, 3).MkString("-"), "1-2-3"},
		{"List String", ListOf(1, 2, 3).String(), "List(1, 2, 3)"},
		{"List of empty strings", ListOf("", "").MkString("|"), "|"},
		{"empty TreeMap MkString", EmptyTreeMap[int, string]().MkString(","), ""},
		{"empty TreeMap String", EmptyTreeMap[int, string]().String(), "TreeMap()"},
		{"TreeMap MkString", EmptyTreeMap[int, string]().Put(2, "b").Put(1, "a").MkString("; "), "1 -> a; 2 -> b"},
		{"TreeMap String", EmptyTreeMap[int, string]().Put(2, "b").Put(1, "a").String(), "TreeMap(1 -> a, 2 -> b)"},
		{"empty TreeSet MkString", EmptyTreeSet[int]().MkString(","), ""},
		{"empty TreeSet String", EmptyTreeSet[int]().String(), "TreeSet()"},
		{"TreeSet MkString", TreeSetOf(3, 1, 2).MkString(""), "123"},
		{"TreeSet String", TreeSetOf(3, 1, 2).String(), "TreeSet(1, 2, 3)"},
	})
}

func TestMkStringHashCollections(t *testing.T) {
	checkMkStringCases(t, []mkStringCase{
		{"empty HashMap MkString", EmptyHashMap[int, string]().MkString(","), ""},
		{"empty HashMap String", EmptyHashMap[int, string]().String(), "HashMap()"},
		{"single HashMap String", EmptyHashMap[int, string]().Put(1, "a").String(), "HashMap(1 -> a)"},
		{"empty HashSet MkString", EmptyHashSet[int]().MkString(","), ""},
		{"empty HashSet String", EmptyHashSet[int]().String(), "HashSet()"},
		{"single HashSet String", HashSetOf(5).String(), "HashSet(5)"},
	})
	m := EmptyHashMap[int, string]().Put(1, "a").Put(2, "b").Put(3, "c")
	var order []string
	m.ForEachKV(func(k int, v string) { order = append(order, fmt.Sprintf("%d -> %s", k, v)) })
	if got, want := m.MkString("; "), strings.Join(order, "; "); got != want {
		t.Errorf("HashMap MkString = %q, want %q", got, want)
	}
	if got, want := m.String(), "HashMap("+strings.Join(order, ", ")+")"; got != want {
		t.Errorf("HashMap String = %q, want %q", got, want)
	}
	parts := strings.Split(m.MkString("; "), "; ")
	slices.Sort(parts)
	if !slices.Equal(parts, []string{"1 -> a", "2 -> b", "3 -> c"}) {
		t.Errorf("HashMap MkString parts = %q", parts)
	}
	s := HashSetOf(1, 2, 3)
	setParts := strings.Split(s.MkString(","), ",")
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
	elems := make([]string, n)
	for i := range elems {
		elems[i] = "row of the table"
	}
	arr := ArrayFromSlice(elems)
	list := ListOf(elems...)
	ints := make([]int, n)
	for i := range ints {
		ints[i] = i
	}
	hm := EmptyHashMap[int, int]()
	tm := EmptyTreeMap[int, int]()
	for _, i := range ints {
		hm = hm.Put(i, i)
		tm = tm.Put(i, i)
	}
	hs := HashSetOf(ints...)
	ts := TreeSetOf(ints...)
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
