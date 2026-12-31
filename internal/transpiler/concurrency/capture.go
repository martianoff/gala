package concurrency

// Capture (free-variable) analysis — PR2 of the compile-time data-race-safety
// work.
//
// Given a GALA closure (either an explicit lambda or the desugared thunk of a
// by-name expression such as `Future(counter + 1)`), FreeVariables computes the
// set of identifiers the closure references from its ENCLOSING scope — the names
// it "captures".
//
// The traversal itself — the lexical scope stack, every binding-introducing
// construct, and the value-position reference detection — lives in
// internal/transpiler/scopewalk, shared with the analyzer's undefined-symbol
// check. Both passes need the same notion of "a value-position identifier that
// no enclosing binder introduced"; this file only turns the resulting stream of
// unbound references into captures, classifying each by HOW it is used.
//
// Bindings that exclude a name (all handled by the shared walker):
//   - the closure's own parameters;
//   - `val` / `var` declarations inside the body;
//   - `bind` / `also` do-notation bindings and `use` resource bindings;
//   - `for` loop variables (`:=` range vars and C-style init vars);
//   - `match` / partial-function case-pattern bindings (`case Some(x)` binds x);
//   - a nested lambda's parameters (which shadow only within the nested scope).
//
// This deliberately OVER-approximates (it reports spurious frees, e.g. the
// callee of a bare `foo(...)` call or a bracketed type argument, rather than
// miss a genuine capture — the safe direction). PR3 classifies each reported
// capture (resolving its `val`/`var` kind and type and enforcing shareability);
// a name that resolves to a top-level function or a type harmlessly falls out
// as non-local. The shared walker's over-approximating options are selected
// here for exactly that reason.
//
// String interpolation (`s"…$counter"`, `f"${x + y}"`) is a SINGLE lexer token,
// so its embedded expressions are not child nodes. The shared walker re-parses
// each embedded expression and walks it through the same machinery, so a
// variable referenced only inside an interpolation is captured too.
//
// NOTE: like the Shareable predicate (PR1), this pass is wired into no
// enforcement. It is called only by its tests. PR3 consumes it.

import (
	"fmt"

	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/scopewalk"
)

// Capture is a single free variable a closure references from its enclosing
// scope. Pos is the position of the FIRST value-position reference to the name
// within the body — the caret the diagnostic points at.
//
// Paths and Whole record HOW the closure uses the variable, so the enforcement
// pass can be field-access-sensitive:
//
//   - Whole is true when the variable is ever used AS A VALUE: referenced bare,
//     passed as a function argument, returned/stored, used as a call callee, a
//     method receiver (`x.m(...)` — a method may touch mutable internals), an
//     index/`match` subject, or any form other than a pure field read. A Whole
//     use requires the variable's ENTIRE type be Shareable.
//   - Paths lists the distinct pure field-read access chains applied to the
//     variable (`x.a` → "a", `x.a.b` → "a.b"), i.e. selector chains NOT followed
//     by a call, index, or match. When the variable is never used Whole, only
//     these field paths need be Shareable — reading an immutable field of an
//     otherwise-unshareable value is genuinely race-free.
//
// A variable used both ways carries Whole=true (the conservative direction);
// the enforcement pass then ignores Paths and checks the whole type.
type Capture struct {
	Name  string
	Pos   transpiler.SourcePos
	Paths []string
	Whole bool
	// Keys is the uses of Name as a bare key of a composite literal of a named
	// type (`T{Name: v}`): a field name where T is a struct, and a whole use
	// where it is a map or a slice, which only type information tells apart
	// (see scopewalk.Use.KeyOf). Paths, Whole and Pos leave them out, but for
	// Pos when Name has no other use.
	Keys []LiteralKey
}

// Used reports whether c has a use other than its Keys.
func (c Capture) Used() bool { return c.Whole || len(c.Paths) > 0 }

// LiteralKey is a bare key of a composite literal of the named type Type.
type LiteralKey struct {
	Type native.TypeNode
	In   native.GalaNodeRef // the string literal Type is written in (scopewalk.Use.KeyIn)
	Pos  transpiler.SourcePos
}

// captureOptions is the shared walker's configuration for capture analysis.
// Every choice here is the over-approximating one: a spurious capture is
// harmless (PR3 discards it as non-local), a missed one is a data race.
//
//   - ParseInterpolations: a variable referenced only inside `s"…$x"` is a real
//     capture and must be seen.
//   - SkipCompositeLiteralKeys stays false: a keyed element's key may be a
//     value. It is kept apart (Capture.Keys), since it is a struct's field name
//     otherwise, which the literal's type tells.
//   - BindWholePattern stays false: the precise split reports a constructor
//     name as a reference (harmless) while binding the names the pattern
//     actually introduces (required for correctness).
//   - SkipTypedPatternArgument stays false: `x: T` in argument position is
//     unusual, and treating x as a reference is the safe direction.
var captureOptions = scopewalk.Options{ParseInterpolations: true}

// capturesOf is the captures walk reports to a capture collector's walker.
func capturesOf(walk func(*scopewalk.Walker)) []Capture {
	c := newCaptureCollector()
	walk(c.walker)
	return c.result()
}

// result is the captures c collected.
func (c *captureCollector) result() []Capture {
	if err := c.walker.Err(); err != nil {
		// The captures are incomplete, and a safety check cannot rest on
		// them: a transpiler defect, which the transformer reports as one
		// (it recovers the panic as GALA-E0017).
		panic(fmt.Sprintf("capture analysis: %v", err))
	}
	return c.out
}

// inThunkScope runs walk in a scope of w's of its own, where paramNames are
// bound: the scope of the thunk a bare expression stands for.
func inThunkScope(w *scopewalk.Walker, paramNames []string, walk func()) {
	w.PushScope()
	for _, p := range paramNames {
		w.Bind(p)
	}
	walk()
	w.PopScope()
}

// captureCollector turns the shared walker's unbound-reference stream into the
// capture set, de-duplicating by name and keeping the first-seen position.
type captureCollector struct {
	out    []Capture
	index  map[string]int // capture name -> its position in out
	walker *scopewalk.Walker
}

var _ scopewalk.Visitor = (*captureCollector)(nil)

func newCaptureCollector() *captureCollector {
	c := &captureCollector{index: map[string]int{}}
	c.walker = scopewalk.New(c, captureOptions)
	return c
}

// Reference records one unbound value-position use of name. A whole-value use
// marks the capture Whole (its entire type must be Shareable); a pure field
// read accumulates the distinct access path instead.
func (c *captureCollector) Reference(name string, at scopewalk.Site, use scopewalk.Use) {
	pos := transpiler.SourcePos{Line: at.Line, Column: at.Column}
	idx, ok := c.index[name]
	if !ok {
		c.out = append(c.out, Capture{Name: name, Pos: pos})
		idx = len(c.out) - 1
		c.index[name] = idx
	}
	if use.KeyOf.Ok() {
		c.out[idx].Keys = append(c.out[idx].Keys, LiteralKey{Type: use.KeyOf, In: use.KeyIn, Pos: pos})
		return
	}
	if !c.out[idx].Used() {
		c.out[idx].Pos = pos
	}
	if use.Whole {
		c.out[idx].Whole = true
		return
	}
	for _, p := range c.out[idx].Paths {
		if p == use.Path {
			return
		}
	}
	c.out[idx].Paths = append(c.out[idx].Paths, use.Path)
}
