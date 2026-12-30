package std

import (
	"bytes"
	"cmp"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"sync/atomic"
)

// How Option and the collection packages read and write themselves for Go's
// encoding/json, which cannot see their unexported state. The functions below
// take slices as `any` and reach their elements by reflection, as
// encoding/json itself does, so each is compiled once rather than once per
// element type.
var (
	_ json.Marshaler   = Option[int]{}
	_ json.Unmarshaler = (*Option[int])(nil)
)

// MarshalJSON encodes Some(v) as v and None as null. A Some whose value is
// itself encoded as null (Some(None()), a nil pointer) therefore decodes as
// None.
func (o Option[T]) MarshalJSON() ([]byte, error) {
	if !o.isSome() {
		return []byte("null"), nil
	}
	v := o.Value.Get()
	return encodeJSON(&v)
}

// UnmarshalJSON decodes null as None and any other value as Some of it.
func (o *Option[T]) UnmarshalJSON(data []byte) error {
	if string(bytes.TrimSpace(data)) == "null" {
		*o = None[T]{}.Apply()
		return nil
	}
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*o = Some[T]{}.Apply(v)
	return nil
}

// jsonItems writes JSON values one after another to buf.
type jsonItems struct {
	buf bytes.Buffer
	enc *json.Encoder
}

func newJSONItems() *jsonItems {
	w := &jsonItems{}
	w.enc = json.NewEncoder(&w.buf)
	w.enc.SetEscapeHTML(false)
	return w
}

// maxJSONNesting bounds how deeply the calls of jsonItems.write nest. A value
// nested that deep is a cycle: encoding/json reads no document nested more
// than 10,000 deep, and a level of nesting takes a few calls at most.
const maxJSONNesting = 40_000

// activeJSONWrites counts the running calls of jsonItems.write.
var activeJSONWrites atomic.Int64

var errJSONCycle = errors.New("json: value is nested too deep: it contains a cycle")

// checkJSONNesting reports an error when this goroutine's calls of
// jsonItems.write nest too deep. encoding/json finds a cycle of pointers and
// slices itself, but starts afresh in every MarshalJSON, so a mutable
// collection that holds itself would overflow the stack, which nothing can
// recover from. The stack is measured only when enough calls are running
// anywhere; each takes more than four frames of it.
func checkJSONNesting() error {
	if activeJSONWrites.Load() <= maxJSONNesting {
		return nil
	}
	if runtime.Callers(4*maxJSONNesting, make([]uintptr, 1)) == 0 {
		return nil
	}
	return errJSONCycle
}

// write encodes v without the newline json.Encoder ends each value with.
func (w *jsonItems) write(v any) error {
	activeJSONWrites.Add(1)
	defer activeJSONWrites.Add(-1)
	if err := checkJSONNesting(); err != nil {
		return err
	}
	if err := w.enc.Encode(v); err != nil {
		// Every MarshalJSON the error passes on its way out would add its type
		// to the message.
		if errors.Is(err, errJSONCycle) {
			return errJSONCycle
		}
		return err
	}
	w.buf.Truncate(w.buf.Len() - 1)
	return nil
}

// encodeJSON encodes v on its own.
func encodeJSON(v any) ([]byte, error) {
	w := newJSONItems()
	if err := w.write(v); err != nil {
		return nil, err
	}
	return w.buf.Bytes(), nil
}

// EncodeJSONArray encodes the elements of slice, a Go slice, as a JSON array:
// [] when it is nil, and an array of numbers, not base64 text, when its
// elements are bytes. It is the MarshalJSON of the sequence and set
// collections.
func EncodeJSONArray(slice any) ([]byte, error) {
	s := reflect.ValueOf(slice)
	if s.Len() == 0 {
		return []byte("[]"), nil
	}
	if s.Type().Elem().Kind() != reflect.Uint8 {
		return encodeJSON(slice)
	}
	w := newJSONItems()
	w.buf.WriteByte('[')
	for i := range s.Len() {
		if i > 0 {
			w.buf.WriteByte(',')
		}
		if err := w.write(s.Index(i).Addr().Interface()); err != nil {
			return nil, err
		}
	}
	w.buf.WriteByte(']')
	return w.buf.Bytes(), nil
}

// DecodeJSONArray decodes a JSON array into *slicePtr, a Go slice; null leaves
// it nil. It is the UnmarshalJSON of the sequence and set collections.
func DecodeJSONArray(data []byte, slicePtr any) error {
	t := reflect.TypeOf(slicePtr).Elem()
	// encoding/json would read a string into a byte slice as base64, which
	// EncodeJSONArray never writes.
	if t.Elem().Kind() == reflect.Uint8 && bytes.HasPrefix(bytes.TrimSpace(data), []byte{'"'}) {
		return &json.UnmarshalTypeError{Value: "string", Type: t}
	}
	return json.Unmarshal(data, slicePtr)
}

// EncodeJSONObject encodes the entries (keys[i], values[i]) of two Go slices
// as a JSON object. A key is written as encoding/json writes a Go map's: a
// string or an integer by its value, an encoding.TextMarshaler by its text. No
// other key type can be encoded. The entries are sorted by that text when
// sortKeys is set, as a Go map's are, and keep their order otherwise. It is
// the MarshalJSON of the map collections.
func EncodeJSONObject(keys, values any, sortKeys bool) ([]byte, error) {
	ks, vs := reflect.ValueOf(keys), reflect.ValueOf(values)
	if kt := ks.Type().Elem(); !isJSONKeyKind(kt.Kind()) && !kt.Implements(reflect.TypeFor[encoding.TextMarshaler]()) {
		return nil, unsupportedJSONKey(kt, "encoding.TextMarshaler")
	}
	type entry struct {
		key   string
		index int
	}
	entries := make([]entry, ks.Len())
	for i := range entries {
		key, err := encodeJSONKey(ks.Index(i))
		if err != nil {
			return nil, err
		}
		entries[i] = entry{key, i}
	}
	if sortKeys {
		slices.SortStableFunc(entries, func(a, b entry) int { return cmp.Compare(a.key, b.key) })
	}
	w := newJSONItems()
	w.buf.WriteByte('{')
	for i, e := range entries {
		if i > 0 {
			w.buf.WriteByte(',')
		}
		if err := w.write(e.key); err != nil {
			return nil, err
		}
		w.buf.WriteByte(':')
		if err := w.write(vs.Index(e.index).Addr().Interface()); err != nil {
			return nil, err
		}
	}
	w.buf.WriteByte('}')
	return w.buf.Bytes(), nil
}

// DecodeJSONObject decodes a JSON object into its entries, appending each key
// to *keysPtr and its value to *valuesPtr, two Go slices, in the order they are
// written, a repeated key each time. It reports whether data is null instead,
// which has no entries. It is the UnmarshalJSON of the map collections.
func DecodeJSONObject(data []byte, keysPtr, valuesPtr any) (isNull bool, err error) {
	ks, vs := reflect.ValueOf(keysPtr).Elem(), reflect.ValueOf(valuesPtr).Elem()
	kt, vt := ks.Type().Elem(), vs.Type().Elem()
	dec := json.NewDecoder(bytes.NewReader(data))
	start, err := dec.Token()
	if err != nil {
		return false, err
	}
	if start == nil {
		return true, nil
	}
	if start != json.Delim('{') {
		return false, &json.UnmarshalTypeError{Value: jsonTokenName(start), Type: reflect.MapOf(kt, vt)}
	}
	if !isJSONKeyKind(kt.Kind()) && !reflect.PointerTo(kt).Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) {
		return false, unsupportedJSONKey(kt, "encoding.TextUnmarshaler")
	}
	for i := 0; dec.More(); i++ {
		key, err := dec.Token()
		if err != nil {
			return false, err
		}
		ks.Set(reflect.Append(ks, reflect.Zero(kt)))
		if err := decodeJSONKey(key.(string), ks.Index(i)); err != nil {
			return false, err
		}
		vs.Set(reflect.Append(vs, reflect.Zero(vt)))
		if err := dec.Decode(vs.Index(i).Addr().Interface()); err != nil {
			return false, err
		}
	}
	_, err = dec.Token()
	return false, err
}

// jsonTokenName names the kind of value that starts with token, for an error.
func jsonTokenName(token json.Token) string {
	switch token.(type) {
	case string:
		return "string"
	case bool:
		return "bool"
	case float64:
		return "number"
	}
	return "array"
}

// isJSONKeyKind reports whether a map key of kind k is a JSON object key
// without a text method of its own.
func isJSONKeyKind(k reflect.Kind) bool {
	return k == reflect.String || k >= reflect.Int && k <= reflect.Uintptr
}

func unsupportedJSONKey(t reflect.Type, textInterface string) error {
	return fmt.Errorf("json: unsupported map key type %s: a key must be a string, an integer or an %s", t, textInterface)
}

// encodeJSONKey returns the JSON object key for a map key, as encoding/json
// does for a Go map.
func encodeJSONKey(k reflect.Value) (string, error) {
	if k.Kind() == reflect.String {
		return k.String(), nil
	}
	if tm, ok := k.Interface().(encoding.TextMarshaler); ok {
		if k.Kind() == reflect.Pointer && k.IsNil() {
			return "", nil
		}
		text, err := tm.MarshalText()
		return string(text), err
	}
	if k.CanInt() {
		return strconv.FormatInt(k.Int(), 10), nil
	}
	if k.CanUint() {
		return strconv.FormatUint(k.Uint(), 10), nil
	}
	return "", fmt.Errorf("json: nil map key of type %s", k.Type())
}

// decodeJSONKey sets k to the map key a JSON object key stands for, as
// encoding/json does for a Go map.
func decodeJSONKey(key string, k reflect.Value) error {
	if tu, ok := k.Addr().Interface().(encoding.TextUnmarshaler); ok {
		return tu.UnmarshalText([]byte(key))
	}
	switch {
	case k.Kind() == reflect.String:
		k.SetString(key)
		return nil
	case k.CanInt():
		if n, err := strconv.ParseInt(key, 10, 64); err == nil && !k.OverflowInt(n) {
			k.SetInt(n)
			return nil
		}
	case k.CanUint():
		if n, err := strconv.ParseUint(key, 10, 64); err == nil && !k.OverflowUint(n) {
			k.SetUint(n)
			return nil
		}
	}
	return &json.UnmarshalTypeError{Value: "number " + key, Type: k.Type()}
}
