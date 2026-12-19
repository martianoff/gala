package go_interop

import (
	"strings"
	"testing"
)

func TestJoinStringsMatchesStringsJoin(t *testing.T) {
	cases := []struct {
		parts []string
		sep   string
	}{
		{nil, ","},
		{[]string{}, ","},
		{[]string{"a"}, ","},
		{[]string{"a", "b", "c"}, ", "},
		{[]string{"a", "b", "c"}, ""},
		{[]string{"", "", ""}, ","},
		{[]string{"a,b", "", "c"}, ","},
		{[]string{"héllo", "wörld"}, " ✓ "},
	}
	for _, c := range cases {
		if got, want := JoinStrings(c.parts, c.sep), strings.Join(c.parts, c.sep); got != want {
			t.Errorf("JoinStrings(%q, %q) = %q, want %q", c.parts, c.sep, got, want)
		}
	}
}

func TestJoinStringsAllocatesOnce(t *testing.T) {
	parts := make([]string, 1000)
	for i := range parts {
		parts[i] = "row of the table"
	}
	// One buffer; the string conversion of a non-escaping buffer may add one.
	if allocs := testing.AllocsPerRun(10, func() { JoinStrings(parts, "\n") }); allocs > 2 {
		t.Errorf("JoinStrings of %d parts: %v allocations, want at most 2", len(parts), allocs)
	}
}
