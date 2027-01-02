// Package lib declares types in Go that lib.gala gives methods.
package lib

type Level int

type Bag[T any] []T

type Pred[T any] func(T) bool

func Ints() []int { return []int{1, 2} }
