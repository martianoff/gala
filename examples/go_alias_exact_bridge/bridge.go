// Package go_alias_exact_bridge provides Go type aliases of a generic struct
// instance and of a fixed-length array, used in signatures.
package go_alias_exact_bridge

import (
	"errors"
	"os"
)

// Box holds a value.
type Box[T any] struct{ V T }

// IntBox is an alias of a generic struct instance.
type IntBox = Box[int]

// Pair is an alias of a fixed-length array.
type Pair = [2]int

// TakeBox calls f with a box of 1.
func TakeBox(f func(*IntBox) int) int { return f(&IntBox{V: 1}) }

// TakePair calls f with the pair 2, 3.
func TakePair(f func(Pair) int) int { return f(Pair{2, 3}) }

// NewBox returns a box of 7.
func NewBox() *IntBox { return &IntBox{V: 7} }

// Modes returns two file modes.
func Modes() [2]os.FileMode { return [2]os.FileMode{0o644, 0o755} }

// RunModes counts the modes f returns: a function type naming a package's
// alias of a named type (os.FileMode = fs.FileMode).
func RunModes(f func() [2]os.FileMode) int { return len(f()) }

// Lr holds a value in a field named like a std constructor.
type Lr[T any] struct{ Left T }

// IntLr is an alias of a generic struct instance.
type IntLr = Lr[int]

// FnBox holds a function.
type FnBox[T any] struct{ F func(T) T }

// IntFnBox is an alias of a generic struct instance with a func field.
type IntFnBox = FnBox[int]

// Apply calls the box's function with n.
func Apply(b IntFnBox, n int) int { return b.F(n) }

// GBox is a generic alias of the generic struct.
type GBox[T any] = Box[T]

// Plain is a struct of one field.
type Plain struct{ N int }

// PlainAlias is an alias of a non-generic struct.
type PlainAlias = Plain

// Handler is an alias of a function type over a generic struct instance.
type Handler = func(*Box[int]) error

// Relay is an alias of the Handler alias.
type Relay = Handler

// Inc is an alias of a plain function type.
type Inc = func(int) int

// Run calls h with a box of 1.
func Run(h Handler) error { return h(&Box[int]{V: 1}) }

// Check accepts a box of a positive value.
func Check(b *Box[int]) error {
	if b.V > 0 {
		return nil
	}
	return errors.New("not positive")
}

// TakeEmpty calls f with a box of the empty struct.
func TakeEmpty(f func(*Box[struct{}]) int) int { return f(&Box[struct{}]{}) }

// Point returns an anonymous struct with a tagged field.
func Point() struct {
	X int `json:"x"`
	Y int
} {
	return struct {
		X int `json:"x"`
		Y int
	}{1, 2}
}
