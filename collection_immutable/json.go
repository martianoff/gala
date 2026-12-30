package collection_immutable

import (
	"encoding/json"

	"martianoff/gala/std"
)

// The collections keep their elements in unexported state, which Go's
// encoding/json cannot see. These methods make a sequence or a set read and
// write as a JSON array, and a map as a JSON object, the way encoding/json
// treats a Go slice and a Go map: a null decodes as empty, a decoded array
// replaces the elements, and a decoded object adds its entries to the map,
// replacing the value of a key it already has. A failed decode changes
// nothing.
var (
	_ json.Marshaler   = Array[int]{}
	_ json.Unmarshaler = (*Array[int])(nil)
	_ json.Marshaler   = List[int]{}
	_ json.Unmarshaler = (*List[int])(nil)
	_ json.Marshaler   = HashSet[int]{}
	_ json.Unmarshaler = (*HashSet[int])(nil)
	_ json.Marshaler   = TreeSet[int]{}
	_ json.Unmarshaler = (*TreeSet[int])(nil)
	_ json.Marshaler   = HashMap[string, int]{}
	_ json.Unmarshaler = (*HashMap[string, int])(nil)
	_ json.Marshaler   = TreeMap[string, int]{}
	_ json.Unmarshaler = (*TreeMap[string, int])(nil)
)

// MarshalJSON encodes the elements as a JSON array.
func (a Array[T]) MarshalJSON() ([]byte, error) {
	return std.EncodeJSONArray(a.ToGoSlice())
}

// UnmarshalJSON replaces the elements with those of a JSON array.
func (a *Array[T]) UnmarshalJSON(data []byte) error {
	var elems []T
	if err := std.DecodeJSONArray(data, &elems); err != nil {
		return err
	}
	*a = arrayFromOwnedSlice(elems)
	return nil
}

// MarshalJSON encodes the elements as a JSON array.
func (l List[T]) MarshalJSON() ([]byte, error) {
	return std.EncodeJSONArray(l.ToGoSlice())
}

// UnmarshalJSON replaces the elements with those of a JSON array.
func (l *List[T]) UnmarshalJSON(data []byte) error {
	var elems []T
	if err := std.DecodeJSONArray(data, &elems); err != nil {
		return err
	}
	*l = ListFromSlice(elems)
	return nil
}

// MarshalJSON encodes the elements as a JSON array, in iteration order.
func (h HashSet[T]) MarshalJSON() ([]byte, error) {
	return std.EncodeJSONArray(h.ToGoSlice())
}

// UnmarshalJSON replaces the elements with those of a JSON array.
func (h *HashSet[T]) UnmarshalJSON(data []byte) error {
	var elems []T
	if err := std.DecodeJSONArray(data, &elems); err != nil {
		return err
	}
	*h = HashSetFromSlice(elems)
	return nil
}

// MarshalJSON encodes the elements as a JSON array, in the set's order.
func (t TreeSet[T]) MarshalJSON() ([]byte, error) {
	return std.EncodeJSONArray(t.ToGoSlice())
}

// UnmarshalJSON replaces the elements with those of a JSON array.
func (t *TreeSet[T]) UnmarshalJSON(data []byte) error {
	var elems []T
	if err := std.DecodeJSONArray(data, &elems); err != nil {
		return err
	}
	*t = TreeSetFromSlice(elems)
	return nil
}

// MarshalJSON encodes the entries as a JSON object, sorted by key text, as encoding/json sorts a Go map's.
func (m HashMap[K, V]) MarshalJSON() ([]byte, error) {
	keys, values := make([]K, 0, m.Size()), make([]V, 0, m.Size())
	m.ForEachKV(func(k K, v V) {
		keys, values = append(keys, k), append(values, v)
	})
	return std.EncodeJSONObject(keys, values, true)
}

// UnmarshalJSON adds the entries of a JSON object to the map.
func (m *HashMap[K, V]) UnmarshalJSON(data []byte) error {
	var keys []K
	var values []V
	isNull, err := std.DecodeJSONObject(data, &keys, &values)
	if err != nil {
		return err
	}
	if isNull {
		*m = EmptyHashMap[K, V]()
		return nil
	}
	result := *m
	for i, k := range keys {
		result = result.Put(k, values[i])
	}
	*m = result
	return nil
}

// MarshalJSON encodes the entries as a JSON object, in the map's key order.
func (m TreeMap[K, V]) MarshalJSON() ([]byte, error) {
	keys, values := make([]K, 0, m.Size()), make([]V, 0, m.Size())
	m.ForEachKV(func(k K, v V) {
		keys, values = append(keys, k), append(values, v)
	})
	return std.EncodeJSONObject(keys, values, false)
}

// UnmarshalJSON adds the entries of a JSON object to the map.
func (m *TreeMap[K, V]) UnmarshalJSON(data []byte) error {
	var keys []K
	var values []V
	isNull, err := std.DecodeJSONObject(data, &keys, &values)
	if err != nil {
		return err
	}
	if isNull {
		*m = EmptyTreeMap[K, V]()
		return nil
	}
	result := *m
	for i, k := range keys {
		result = result.Put(k, values[i])
	}
	*m = result
	return nil
}
