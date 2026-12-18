// Package go_alias_range_bridge gives a value whose type is written through
// a Go alias of another package's named integer type.
package go_alias_range_bridge

import "martianoff/gala/examples/go_alias_range_bridge/lvl"

// Level is an alias of lvl.Level.
type Level = lvl.Level

// Top is a Level written through the alias.
func Top() Level { return 3 }
