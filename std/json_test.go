package std

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func some[T any](v T) Option[T] { return Some[T]{}.Apply(v) }

func none[T any]() Option[T] { return None[T]{}.Apply() }

func TestOptionJSON(t *testing.T) {
	type holder struct {
		Note Immutable[Option[string]]
	}
	tests := []struct {
		name string
		in   any
		want string
	}{
		{"some", some("n"), `"n"`},
		{"some empty string", some(""), `""`},
		{"none", none[string](), `null`},
		{"zero value", Option[int]{}, `null`},
		{"pointer", &Option[int]{}, `null`},
		{"struct field some", holder{NewImmutable(some("a"))}, `{"Note":"a"}`},
		{"struct field none", holder{NewImmutable(none[string]())}, `{"Note":null}`},
		{"nested some", some(some(1)), `1`},
		{"nested none", some(none[int]()), `null`},
		{"pointer-receiver marshaler", some(cents(1250)), `"12.50"`},
		{"html escaped by the caller only", some("<b>"), `"\u003cb\u003e"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.in)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
	_, err := json.Marshal(some(func() {}))
	assert.Error(t, err)
}

// A direct call returns the value alone, without json.Encoder's newline.
func TestMarshalJSONHasNoNewline(t *testing.T) {
	for _, m := range []json.Marshaler{some(1), NewImmutable(1), none[int]()} {
		got, err := m.MarshalJSON()
		require.NoError(t, err)
		assert.NotContains(t, string(got), "\n")
	}
}

func TestOptionJSONDecode(t *testing.T) {
	type holder struct {
		Note Immutable[Option[string]]
	}
	var h holder
	require.NoError(t, json.Unmarshal([]byte(`{}`), &h))
	assert.True(t, h.Note.Get().IsEmpty())
	require.NoError(t, json.Unmarshal([]byte(`{"Note":""}`), &h))
	assert.True(t, Equal(h.Note.Get(), some("")))
	require.NoError(t, json.Unmarshal([]byte(`{"Note":null}`), &h))
	assert.True(t, h.Note.Get().IsEmpty())

	o := some(7)
	assert.Error(t, json.Unmarshal([]byte(`"x"`), &o))
	assert.True(t, Equal(o, some(7)), "a failed decode changes nothing")
	require.NoError(t, o.UnmarshalJSON([]byte(" null ")))
	assert.True(t, o.IsEmpty())

	// null is None at the outermost level, so Some(None()) does not round-trip.
	nested := some(none[int]())
	require.NoError(t, json.Unmarshal([]byte(`null`), &nested))
	assert.True(t, nested.IsEmpty())
}

type point struct{ X, Y int }

// textPoint is a struct key with text methods.
type textPoint struct{ X, Y int }

func (p textPoint) MarshalText() ([]byte, error) { return fmt.Appendf(nil, "%d/%d", p.X, p.Y), nil }

func (p *textPoint) UnmarshalText(b []byte) error {
	_, err := fmt.Sscanf(string(b), "%d/%d", &p.X, &p.Y)
	return err
}

// shout is a string key with text methods: encoding/json writes it as its
// string and reads it through UnmarshalText.
type shout string

func (s shout) MarshalText() ([]byte, error) { return []byte(s + "!"), nil }

func (s *shout) UnmarshalText(b []byte) error { *s = shout(b) + "?"; return nil }

// checkGoMap checks that an object of m's entries encodes and decodes as m
// does.
func checkGoMap[K comparable, V any](t *testing.T, m map[K]V) {
	t.Helper()
	keys, values := []K{}, []V{}
	for k, v := range m {
		keys, values = append(keys, k), append(values, v)
	}
	want, err := json.Marshal(m)
	require.NoError(t, err)
	got, err := EncodeJSONObject(keys, values, true)
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))

	var wantBack map[K]V
	require.NoError(t, json.Unmarshal(want, &wantBack))
	var ks []K
	var vs []V
	isNull, err := DecodeJSONObject(want, &ks, &vs)
	require.NoError(t, err)
	assert.False(t, isNull)
	back := map[K]V{}
	for i, k := range ks {
		back[k] = vs[i]
	}
	assert.Equal(t, wantBack, back)
}

func TestJSONObjectMatchesGoMap(t *testing.T) {
	checkGoMap(t, map[string]int{})
	checkGoMap(t, map[string]int{"b": 1, "a": 2, "": 3, "q\"\n\u2028é": 4})
	checkGoMap(t, map[int]string{2: "x", 10: "y", -1: "z"})
	checkGoMap(t, map[int8]bool{-128: true})
	checkGoMap(t, map[rune]int{'a': 1})
	checkGoMap(t, map[uint64]int{1<<64 - 1: 1})
	checkGoMap(t, map[uint8][]byte{7: []byte("seven")})
	checkGoMap(t, map[textPoint]point{{1, 2}: {3, 4}, {0, 9}: {}})
	checkGoMap(t, map[shout]int{"hey": 1})
	checkGoMap(t, map[string]any{"a": nil, "b": []any{1.5, "x"}, "c": map[string]any{"d": true}})
}

func TestJSONObjectKeyErrors(t *testing.T) {
	for _, keys := range []any{[]point{}, []point{{1, 2}}, []float64{1}, []bool{true}, []any{"a"}} {
		_, err := EncodeJSONObject(keys, []int{1}, true)
		assert.ErrorContains(t, err, "unsupported map key type")
	}
	var ps []point
	var vs []int
	_, err := DecodeJSONObject([]byte(`{}`), &ps, &vs)
	assert.ErrorContains(t, err, "json: unsupported map key type std.point: a key must be a string, an integer or an encoding.TextUnmarshaler")
	var ks []int8
	for _, in := range []string{`{"128":1}`, `{"x":1}`, `{"1.0":1}`, `{"1":"s"}`, `[]`, `"s"`, `3`, `true`, `{"1":1`, ``} {
		_, err := DecodeJSONObject([]byte(in), &ks, &vs)
		assert.Error(t, err, in)
	}
	var us []uint8
	_, err = DecodeJSONObject([]byte(`{"-1":1}`), &us, &vs)
	assert.Error(t, err)
}

func TestJSONArrayOfBytes(t *testing.T) {
	got, err := EncodeJSONArray([]byte{1, 2, 255})
	require.NoError(t, err)
	assert.Equal(t, `[1,2,255]`, string(got))
	var back []byte
	require.NoError(t, DecodeJSONArray(got, &back))
	assert.Equal(t, []byte{1, 2, 255}, back)
	assert.Error(t, DecodeJSONArray([]byte(` "AQL/"`), &back), "base64 text is not an array")
}
