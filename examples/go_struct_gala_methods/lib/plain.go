// Package lib declares types in Go that lib.gala gives more methods in GALA.
package lib

type Plain struct {
	N    int
	Name string
	note string
}

func MakePlain(n int) Plain { return Plain{N: n} }

func (p Plain) Close() error            { return nil }
func (p Plain) Load() (int, error)      { return p.N, nil }
func (p Plain) Note() string            { return p.note }
func (p Plain) Take(n int, _ error) int { return p.N + n }
func (p Plain) Map(f func(int) int) int { return f(p.N) }
func (p *Plain) Bump()                  { p.N++ }

type Holder struct {
	Base
	Tag string
}

type Box[T any] struct{ V T }

// Peeked calls a GALA method from Go.
func Peeked(b Box[int]) int { return b.Peek().Get() }

type Slot[_ any, F any] struct{ Run F }

func MakeSlot() Slot[int, func() int] {
	return Slot[int, func() int]{Run: func() int { return 6 }}
}

// Set has a constraint that a method of it lowered to a function repeats.
type Set[T comparable] struct{ Items []T }

func MakeSet() Set[int] { return Set[int]{Items: []int{3, 4}} }

type Names []string

type Level int

type Handler func(int) int

func (h Handler) Apply(n int) int { return h(n) }
