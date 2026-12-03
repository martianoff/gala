// Package go_alias_target_bridge declares a Go alias of another package's
// struct type, and a function whose signature names that type, for a GALA
// file that imports this package but not that one.
package go_alias_target_bridge

import "time"

// Stamp is an alias of a struct type of package time.
type Stamp = time.Time

// Epoch is the Unix epoch, in UTC.
func Epoch() Stamp { return time.Unix(0, 0).UTC() }

// Year is n when f is nil, else the year f gives.
func Year(f func() time.Time, n int) int {
	if f == nil {
		return n
	}
	return f().Year()
}
