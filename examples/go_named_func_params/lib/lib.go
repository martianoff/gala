// Package lib declares Go functions and methods that take functions.
package lib

import "fmt"

// Fn is a named function type.
type Fn func(int) int

// Less compares two values.
type Less func(a, b int) bool

// Each takes each value.
type Each func(int)

// Mapper is a generic named function type.
type Mapper[T any] func(T) T

// Run calls f.
func Run(f Fn) int { return f(2) }

// RunAll calls each of fs.
func RunAll(n int, fs ...Fn) int {
	sum := 0
	for _, f := range fs {
		sum += f(n)
	}
	return sum
}

// Ordered reports whether 1 comes before 2.
func Ordered(less Less) bool { return less(1, 2) }

// Visit calls f with 1 and 2.
func Visit(f Each) {
	f(1)
	f(2)
}

// Apply calls m.
func Apply(m Mapper[string]) string { return m("a") }

// Picker calls functions.
type Picker interface {
	Pick(n int, f func(int) int) int
	PickFn(f Fn) int
}

type picker struct{}

func (picker) Pick(n int, f func(int) int) int { return f(n) }
func (picker) PickFn(f Fn) int                 { return f(5) }

// NewPicker returns a Picker.
func NewPicker() Picker { return picker{} }

// fn is a function type only this package can name, and FnAlias an alias of it.
type fn func(int) int

// FnAlias is fn.
type FnAlias = fn

// Hidden calls f.
func Hidden(f fn) int { return f(3) }

// Borrow takes a pointer.
type Borrow func(*int) int

// LendTo calls f without a value.
func LendTo(f Borrow) int { return f(nil) }

// Server takes functions.
type Server interface {
	Use(f func(int) int)
	Do(f fn) int
}

type server struct{ sum *int }

func (s server) Use(f func(int) int) { *s.sum += f(1); fmt.Println(*s.sum) }
func (s server) Do(f fn) int         { return f(4) }

// NewServer returns a Server.
func NewServer() Server { return server{new(int)} }
