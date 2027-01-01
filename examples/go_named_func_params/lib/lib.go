// Package lib declares Go functions and methods that take functions.
package lib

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
