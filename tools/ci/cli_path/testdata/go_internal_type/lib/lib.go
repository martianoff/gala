package lib

import "example.com/gointernal/lib/internal/opts"

// New returns options of its internal package from an exported function.
func New(n int) *opts.Options { return &opts.Options{N: n} }
