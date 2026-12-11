package std

import (
	"github.com/stretchr/testify/assert"
	"testing"
)

type TestStruct struct {
	Name string
}

type GenericStruct[T any] struct {
	Value T
}

type Shaper interface {
	Area() float64
}

type Rect struct {
	Width, Height float64
}

func (r Rect) Area() float64 {
	return r.Width * r.Height
}

func TestAs(t *testing.T) {
	// 1. Structures
	t.Run("Structures", func(t *testing.T) {
		s := TestStruct{Name: "Gala"}
		val, ok := As[TestStruct](s)
		assert.True(t, ok)
		assert.Equal(t, s, val)

		val2, ok := As[string](s)
		assert.False(t, ok)
		assert.Equal(t, "", val2)
	})

	// 2. Immutable structures
	t.Run("Immutable structures", func(t *testing.T) {
		s := TestStruct{Name: "Gala"}
		imm := NewImmutable(s)
		val, ok := As[TestStruct](imm)
		assert.True(t, ok)
		assert.Equal(t, s, val)
	})

	// 3. Generics
	t.Run("Generics", func(t *testing.T) {
		gs := GenericStruct[int]{Value: 42}
		var ok bool
		val, ok := As[GenericStruct[int]](gs)
		assert.True(t, ok)
		assert.Equal(t, gs, val)

		_, ok = As[GenericStruct[string]](gs)
		assert.False(t, ok)
	})

	// 4. Wrapped generics
	t.Run("Wrapped generics", func(t *testing.T) {
		gs := GenericStruct[int]{Value: 42}
		imm := NewImmutable(gs)
		val, ok := As[GenericStruct[int]](imm)
		assert.True(t, ok)
		assert.Equal(t, gs, val)
	})

	// 5. Nil case
	t.Run("Nil", func(t *testing.T) {
		val, ok := As[TestStruct](nil)
		assert.False(t, ok)
		assert.Equal(t, TestStruct{}, val)
	})

	// 6. Interfaces
	t.Run("Interfaces", func(t *testing.T) {
		r := Rect{Width: 10, Height: 5}
		val, ok := As[Shaper](r)
		assert.True(t, ok)
		assert.Equal(t, r, val)
	})
}

// TupleArity is the arity of a std tuple value of any element types, through
// an Immutable, and 0 for anything else: a pointer to a tuple (nil or not)
// and a struct that embeds a tuple, which gets its methods.
func TestTupleArity(t *testing.T) {
	pair := Tuple[int, string]{V1: NewImmutable(1), V2: NewImmutable("a")}
	var nilPair *Tuple[int, int]
	cases := []struct {
		name string
		v    any
		want int
	}{
		{"pair", pair, 2},
		{"triple", Tuple3[int, int, int]{}, 3},
		{"ten", Tuple10[int, int, int, int, int, int, int, int, int, int]{}, 10},
		{"through an Immutable", NewImmutable(pair), 2},
		{"a pointer to a tuple", &pair, 0},
		{"a nil pointer to a tuple", nilPair, 0},
		{"an int", 3, 0},
		{"nil", nil, 0},
		{"a struct embedding a tuple", pairHolder{Tuple: pair}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, TupleArity(tc.v))
		})
	}
}

// pairHolder embeds a tuple, so it has the tuple's methods, and is no tuple.
type pairHolder struct {
	Tuple[int, string]
	Extra int
}

// crateInstance and crate stand for the marker interface and generic type a
// GALA struct is generated with (generateInstanceMarker).
type crateInstance interface{ Iscrate() bool }

type crate[T any] struct{ V T }

func (crate[T]) Iscrate() bool { return true }

// impostor has the marker's method, and is no crate.
type impostor struct{}

func (impostor) Iscrate() bool { return true }

// TestAsInstance pins that AsInstance, the test of a wildcard typed pattern on
// a value of type any, takes an instance of the marker's type, also inside an
// Immutable, and turns away a value of another type with the marker's method
// and a pointer to an instance, which has it too: a nil one would panic its
// call.
func TestAsInstance(t *testing.T) {
	_, ok := AsInstance[crateInstance](crate[int]{V: 1})
	assert.True(t, ok)
	_, ok = AsInstance[crateInstance](crate[string]{V: "a"})
	assert.True(t, ok)
	_, ok = AsInstance[crateInstance](NewImmutable(crate[int]{V: 1}))
	assert.True(t, ok)
	_, ok = AsInstance[crateInstance](impostor{})
	assert.False(t, ok)
	_, ok = AsInstance[crateInstance](&crate[int]{V: 1})
	assert.False(t, ok)
	var nilCrate *crate[int]
	_, ok = AsInstance[crateInstance](nilCrate)
	assert.False(t, ok)
	_, ok = AsInstance[crateInstance](3)
	assert.False(t, ok)
}
