// Package go_struct_bridge provides Go types for testing GALA named-arg construction
// and Go interop patterns (method calls, pointer receivers, multi-return).
package go_struct_bridge

import (
	"fmt"
	"strconv"
)

// Cookie represents a simple HTTP cookie for testing.
type Cookie struct {
	Name  string
	Value string
	Path  string
}

// String returns a readable representation of the cookie.
func (c Cookie) String() string {
	return fmt.Sprintf("Cookie(%s=%s, path=%s)", c.Name, c.Value, c.Path)
}

// SessionData mimics a Go session store for testing Go interop in lambda bodies.
type SessionData struct {
	data map[string]string
}

// NewSessionData creates a session with initial data.
func NewSessionData() *SessionData {
	return &SessionData{data: map[string]string{"user": "alice", "role": "admin"}}
}

// Get retrieves a value by key. Returns (value, found).
func (s *SessionData) Get(key string) (string, bool) {
	v, ok := s.data[key]
	return v, ok
}

// MakeCookie constructs a Cookie from Go (for testing).
func MakeCookie(name, value, path string) Cookie {
	return Cookie{Name: name, Value: value, Path: path}
}

// Processor exposes a function-typed field. GALA code calling p.Process(x)
// (where Process is `func(int) (string, error)`) used to infer the call's
// return type as NilType — inferCallSelectorType never consulted the Go
// field type for func-typed fields after method lookups failed.
type Processor struct {
	Process func(int) (string, error)
}

// NewProcessor returns a *Processor whose Process field formats its
// argument and never errors.
func NewProcessor() *Processor {
	return &Processor{Process: func(x int) (string, error) {
		return fmt.Sprintf("processed-%d", x), nil
	}}
}

// CookieBuilder exposes a single-return function-typed field whose result
// type is a struct (Cookie). This shape exercises GALA-level method
// dispatch on the call's result — `b.Build(s).String()` requires the
// transpiler to know the inner call returns Cookie so it can resolve
// String on the receiver.
type CookieBuilder struct {
	Build func(string) Cookie
}

// NewCookieBuilder returns a *CookieBuilder whose Build field constructs
// a Cookie from its argument.
func NewCookieBuilder() *CookieBuilder {
	return &CookieBuilder{Build: func(s string) Cookie {
		return Cookie{Name: s, Value: s, Path: "/"}
	}}
}

// Formatter is a named function type, the type of Pipeline.Format.
type Formatter func(int) string

// Stage is a Go struct with a function-typed field, nested in Pipeline.
type Stage struct {
	Apply func(n int) int
}

// Pipeline has function-typed fields of a plain func type, of a named
// function type and of a nested struct, for lambdas written for them in a
// GALA struct literal.
type Pipeline struct {
	Label  string
	Check  func(n int, label string) error
	Format Formatter
	First  Stage
}

// Run applies p's stage to n, checks the result and formats it.
func (p *Pipeline) Run(n int) string {
	m := p.First.Apply(n)
	if err := p.Check(m, p.Label); err != nil {
		return "error: " + err.Error()
	}
	return p.Format(m)
}

// Table holds functions in a slice, an array and a map.
type Table struct {
	Hs    []func(int) int
	Pair  [2]func(int) int
	Named map[string]func(int) int
}

// NewTable returns a Table of functions adding 1, 2 and so on.
func NewTable() Table {
	add := func(k int) func(int) int { return func(n int) int { return n + k } }
	return Table{
		Hs:    []func(int) int{add(1), add(2)},
		Pair:  [2]func(int) int{add(3), add(4)},
		Named: map[string]func(int) int{"five": add(5)},
	}
}

// Parser holds functions with several results in a slice, an array and a map.
type Parser struct {
	Steps []func(string) (int, error)
	Pair  [1]func(string) (int, error)
	Named map[string]func(string) (int, string)
}

// NewParser returns a Parser of decimal numbers.
func NewParser() Parser {
	return Parser{
		Steps: []func(string) (int, error){strconv.Atoi},
		Pair:  [1]func(string) (int, error){strconv.Atoi},
		Named: map[string]func(string) (int, string){"len": func(s string) (int, string) { return len(s), s }},
	}
}

// Sink holds a function taking a number and its error.
type Sink struct {
	Put func(int, error) string
}

// NewSink returns a Sink of Both.
func NewSink() Sink { return Sink{Put: Both} }

// Titler is what has Sink's Title.
type Titler interface{ Title(n int, err error) string }

// Title is a method named like strings.Title, with other parameters.
func (s Sink) Title(n int, err error) string { return s.Put(n, err) }

// Wide holds a function with more results than a Tuple.
var Wide = []func() (int, int, int, int, int, int, int, int, int, int, int){
	func() (int, int, int, int, int, int, int, int, int, int, int) {
		return 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11
	},
}

// Parse calls f, which gives Go its results.
func Parse(f func(string) (int, error), s string) string {
	n, err := f(s)
	return Both(n, err)
}

// Both takes a number and its error.
func Both(n int, err error) string { return fmt.Sprint(n, err == nil) }

// Sheet declares a Copy method with parameters of its own.
type Sheet struct{ Name string }

// Copy names the copies made of s.
func (s Sheet) Copy(names ...string) string {
	return fmt.Sprintf("%s%v", s.Name, names)
}

// Tags is a named slice with a variadic Copy method.
type Tags []string

// NewTags returns the tags given.
func NewTags(tags ...string) Tags { return tags }

// Copy lists t followed by more.
func (t Tags) Copy(more ...string) string {
	return fmt.Sprint(append(t[:len(t):len(t)], more...))
}

// Copier copies n values by a function of each.
type Copier interface {
	Copy(n int, f func(int) int) int
}

type summer struct{}

func (summer) Copy(n int, f func(int) int) int {
	sum := 0
	for i := range n {
		sum += f(i)
	}
	return sum
}

// NewCopier returns a Copier adding what the function gives.
func NewCopier() Copier { return summer{} }
