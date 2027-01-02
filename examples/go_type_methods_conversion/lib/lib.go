// Package lib declares types in Go that lib.gala gives methods.
package lib

type Level int

type Bag[T any] []T

type Pred[T any] func(T) bool

func Ints() []int { return []int{1, 2} }

type Box[T any] struct{ V T }

type Build[T any] func(T) Box[T]

func MakeBag[T any](xs ...T) Bag[T] { return xs }

type Src func() int

type Thunk[T any] func() T

func One() int { return 1 }

type Ver int

func (v Ver) Equal(o Ver) bool { return v/10 == o/10 }
