// Package lib declares a Go named bool.
package lib

// Flag is a bool.
type Flag bool

// Switch is another name of it.
type Switch = Flag

// On is true.
func On() Flag { return true }

// Off is false.
func Off() Switch { return false }
