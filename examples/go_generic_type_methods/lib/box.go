// Package lib declares generic Go types that its GALA file gives methods.
package lib

import "fmt"

// Box holds a value.
type Box[T any] struct{ V T }

// MakeBox returns a Box of v.
func MakeBox[T any](v T) Box[T] { return Box[T]{V: v} }

// Get returns the value.
func (b Box[T]) Get() T { return b.V }

// Pair holds two values.
type Pair[K any, V any] struct {
	Key K
	Val V
}

// Bag is a slice type.
type Bag[T any] []T

// MakeBag returns a Bag of xs.
func MakeBag[T any](xs ...T) Bag[T] { return xs }

// Kind names the Go type of v.
func Kind(v any) string { return fmt.Sprintf("%T", v) }

// Num is an integer type.
type Num interface{ ~int | ~int64 }
