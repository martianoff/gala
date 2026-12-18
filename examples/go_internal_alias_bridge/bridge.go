// Package go_internal_alias_bridge re-exports types of its internal opts
// package through exported aliases, as Go libraries do.
package go_internal_alias_bridge

import "martianoff/gala/examples/go_internal_alias_bridge/internal/opts"

// Options is the internal opts.Options under an importable name.
type Options = opts.Options

// Level is the internal opts.Level under an importable name.
type Level = opts.Level

// Holder holds values of the aliased types.
type Holder struct {
	Opt    *Options
	Levels []Level
}

// NewOptions returns options with N set.
func NewOptions(n int) *Options { return &opts.Options{N: n} }

// Apply calls f on options with N = 7.
func Apply(f func(*Options) int) int { return f(NewOptions(7)) }

// Hold returns a Holder of options with N = 3 and two levels.
func Hold() Holder { return Holder{Opt: NewOptions(3), Levels: []Level{1, 2}} }

// Top is the highest level.
func Top() Level { return 4 }
