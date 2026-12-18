// Package opts is internal to go_internal_alias_bridge: only the bridge's
// tree may import it.
package opts

// Options is re-exported by the bridge as an alias.
type Options struct{ N int }

// Double is twice the option's N.
func (o *Options) Double() int { return o.N * 2 }

// Level is re-exported by the bridge as an alias of a named scalar.
type Level int
