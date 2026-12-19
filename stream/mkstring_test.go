package stream

// MkString tests: exact output for empty, single-element and multi-element
// streams, and a bound on the bytes a large join allocates, which a join that
// re-copies its prefix per element (quadratic in the output size) exceeds by
// orders of magnitude.

import (
	"runtime"
	"testing"

	"martianoff/gala/collection_immutable"
)

func TestStreamMkString(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"empty", Empty[int]().MkString(","), ""},
		{"single", Of(7).MkString(","), "7"},
		{"several", Of(1, 2, 3).MkString(", "), "1, 2, 3"},
		{"empty separator", Of(1, 2, 3).MkString(""), "123"},
		{"empty strings", Of("", "", "").MkString(","), ",,"},
		{"String", Of(1, 2, 3).String(), "Stream(1, 2, 3)"},
		{"empty String", Empty[int]().String(), "Stream()"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", c.name, c.got, c.want)
		}
	}
}

// TestStreamMkStringAllocatesLinearly joins 5000 parts. A linear join
// allocates a small multiple of the result (plus the stream's own cells);
// re-copying the prefix per element allocates about n/2 times the result.
func TestStreamMkStringAllocatesLinearly(t *testing.T) {
	const n = 5000
	elems := make([]string, n)
	for i := range elems {
		elems[i] = "row of the table"
	}
	s := FromArray(collection_immutable.ArrayFromSlice(elems))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	out := s.MkString("\n")
	runtime.ReadMemStats(&after)
	bytes := after.TotalAlloc - before.TotalAlloc
	if limit := uint64(40*len(out)) + 1<<20; bytes > limit {
		t.Errorf("MkString of %d parts (%d bytes) allocated %d bytes, want at most %d", n, len(out), bytes, limit)
	}
}
