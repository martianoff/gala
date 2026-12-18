// Package go_unexported_alias_bridge names an unexported type in its API
// only through an exported alias of it.
package go_unexported_alias_bridge

type state struct{ n int }

// State is the exported name of state.
type State = state

// Run hands the callback a *State holding 7.
func Run(h func(*State) error) error { return h(&state{n: 7}) }

// N is the number s holds.
func N(s *State) int { return s.n }
