package collection_mutable

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"martianoff/gala/std"
)

func encodeJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal(%v): %v", v, err)
	}
	return string(b)
}

func TestJSONEncode(t *testing.T) {
	type fields struct {
		Lines std.Immutable[*Array[string]]
		Meta  std.Immutable[*HashMap[string, *Array[int]]]
	}
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"array", ArrayFromSlice([]int{1, 2}), `[1,2]`},
		{"list", ListFromSlice([]string{"a", "<b>"}), `["a","\u003cb\u003e"]`},
		{"hash set", HashSetFromSlice([]string{"x"}), `["x"]`},
		{"tree set", TreeSetFromSlice([]int{10, 2, 1}), `[1,2,10]`},
		{"hash map sorts by key text", HashMapFromGoMap(map[int]string{2: "b", 10: "c", 1: "a"}), `{"1":"a","10":"c","2":"b"}`},
		{"tree map keeps its order", TreeMapFromGoMap(map[int]string{2: "b", 10: "c", 1: "a"}), `{"1":"a","2":"b","10":"c"}`},
		{"empty array", EmptyArray[int](), `[]`},
		{"empty list", EmptyList[int](), `[]`},
		{"empty hash set", EmptyHashSet[int](), `[]`},
		{"empty tree set", EmptyTreeSet[int](), `[]`},
		{"empty hash map", EmptyHashMap[string, int](), `{}`},
		{"empty tree map", EmptyTreeMap[string, int](), `{}`},
		{"zero array", Array[int]{}, `[]`},
		{"zero list", List[int]{}, `[]`},
		{"zero hash set", HashSet[int]{}, `[]`},
		{"zero tree set", TreeSet[int]{}, `[]`},
		{"zero hash map", HashMap[string, int]{}, `{}`},
		{"zero tree map", TreeMap[string, int]{}, `{}`},
		{"bytes are numbers", ArrayFromSlice([]byte{1, 255}), `[1,255]`},
		{"nested", ArrayFromSlice([]*List[int]{ListFromSlice([]int{1}), EmptyList[int]()}), `[[1],[]]`},
		{"options", ArrayFromSlice([]std.Option[int]{std.Some[int]{}.Apply(1), {}}), `[1,null]`},
		{"struct fields", fields{
			std.NewImmutable(ArrayFromSlice([]string{"a"})),
			std.NewImmutable(HashMapFromGoMap(map[string]*Array[int]{"k": ArrayFromSlice([]int{1})})),
		}, `{"Lines":["a"],"Meta":{"k":[1]}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := encodeJSON(t, tt.in); got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
	if _, err := json.Marshal(HashMapFromGoMap(map[bool]int{true: 1})); err == nil || !strings.Contains(err.Error(), "unsupported map key type bool") {
		t.Errorf("a bool key: %v", err)
	}
}

// checkJSON decodes in into target and compares what target then encodes as.
func checkJSON(t *testing.T, target any, in, want string) {
	t.Helper()
	if err := json.Unmarshal([]byte(in), target); err != nil {
		t.Errorf("Unmarshal(%s) into %T: %v", in, target, err)
		return
	}
	if got := encodeJSON(t, target); got != want {
		t.Errorf("Unmarshal(%s) into %T gives %s, want %s", in, target, got, want)
	}
}

func TestJSONDecode(t *testing.T) {
	seqs := []any{new(Array[int]), new(List[int]), new(HashSet[int]), new(TreeSet[int])}
	maps := []any{new(HashMap[string, int]), new(TreeMap[string, int])}
	for _, target := range seqs {
		checkJSON(t, target, `[3]`, `[3]`)
		checkJSON(t, target, ` [ 5 ] `, `[5]`) // replaces
		if err := json.Unmarshal([]byte(`[1,"x"]`), target); err == nil {
			t.Errorf("%T decodes a string element", target)
		}
		if err := json.Unmarshal([]byte(`{}`), target); err == nil {
			t.Errorf("%T decodes an object", target)
		}
		checkJSON(t, target, `[7,7]`, map[bool]string{true: `[7]`, false: `[7,7]`}[strings.Contains(fmt.Sprintf("%T", target), "Set")])
		checkJSON(t, target, `null`, `[]`)
		checkJSON(t, target, `[]`, `[]`)
	}
	for _, target := range maps {
		checkJSON(t, target, `{"b":1,"a":2,"b":3}`, `{"a":2,"b":3}`) // the last duplicate wins
		checkJSON(t, target, `{"c":4,"a":5}`, `{"a":5,"b":3,"c":4}`) // adds, as a Go map
		if err := json.Unmarshal([]byte(`{"a":0,"d":"x"}`), target); err == nil {
			t.Errorf("%T decodes a string value", target)
		}
		checkJSON(t, target, `{}`, `{"a":5,"b":3,"c":4}`) // the failed decode changed nothing
		if err := json.Unmarshal([]byte(`[]`), target); err == nil {
			t.Errorf("%T decodes an array", target)
		}
		checkJSON(t, target, `null`, `{}`)
		checkJSON(t, target, `{"z":1}`, `{"z":1}`)
	}
	checkJSON(t, new(HashMap[int, Array[string]]), `{"2":["x"],"10":null}`, `{"10":[],"2":["x"]}`)
	checkJSON(t, new(HashMap[string, int]), `null`, `{}`)
}

// Decoding and encoding take time proportional to the document: a quadratic
// step over these sizes would run for minutes.
func TestJSONLarge(t *testing.T) {
	const n = 200_000
	seq := "[0" + strings.Repeat(",1", n-1) + "]"
	checkJSONLarge(t, new(Array[int]), seq)
	checkJSONLarge(t, new(List[int]), seq)
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `,"%07d":%d`, i, i)
	}
	object := "{" + b.String()[1:] + "}"
	checkJSONLarge(t, new(HashMap[string, int]), object)
	checkJSONLarge(t, new(TreeMap[string, int]), object)
}

func checkJSONLarge(t *testing.T, target any, in string) {
	t.Helper()
	if err := json.Unmarshal([]byte(in), target); err != nil {
		t.Fatal(err)
	}
	if encodeJSON(t, target) != in {
		t.Errorf("%T: a large document does not round-trip", target)
	}
}

// A collection that holds itself is an error, not a stack overflow, and the
// error leaves later encodes alone.
func TestJSONCycle(t *testing.T) {
	array := EmptyArray[any]()
	array.Append(array)
	type node struct {
		Children *HashMap[string, std.Option[*node]]
	}
	parent := &node{EmptyHashMap[string, std.Option[*node]]()}
	parent.Children.Put("self", std.Some[*node]{}.Apply(parent))
	for _, v := range []any{array, parent} {
		if _, err := json.Marshal(v); err == nil || !strings.Contains(err.Error(), "contains a cycle") {
			t.Errorf("a cycle through %T: error %.200v", v, err)
		}
	}
	if got := encodeJSON(t, ArrayFromSlice([]int{1})); got != `[1]` {
		t.Errorf("after a cycle: %s", got)
	}
}
