// Package lib declares types in Go that lib.gala gives more methods in GALA.
package lib

type Plain struct {
	N    int
	Name string
	note string
}

func (p Plain) Close() error               { return nil }
func (p Plain) Load() (int, error)         { return p.N, nil }
func (p Plain) Next(f func(int) int) Plain { p.N = f(p.N); return p }
func (p Plain) Note() string               { return p.note }
func (p *Plain) Bump()                     { p.N++ }

type Holder struct {
	Base
	Tag string
}

type Box[T any] struct{ V T }

func (b Box[T]) Get() T { return b.V }

type Level int

func (l Level) Up() Level { return l + 1 }
