// Package lib declares Go named types over string and bool.
package lib

// Name is a string.
type Name string

// Title is another name of it.
type Title = Name

// Padded is a string with sizes of its own.
type Padded string

// Size is not the number of characters.
func (p Padded) Size() int { return 100 }

// Flag is a bool.
type Flag bool

// User holds both.
type User struct {
	Name   Name
	Active Flag
}

// NewUser returns a User.
func NewUser() User { return User{Name: "Zoë", Active: true} }

// NewTitle returns a Title.
func NewTitle() Title { return "Dr" }

// NewPadded returns a Padded.
func NewPadded() Padded { return "abc" }

// Off is false.
func Off() Flag { return false }
