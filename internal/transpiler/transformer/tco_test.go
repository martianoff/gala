package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSelfTailCallOptimization verifies that direct self-tail-recursion in an
// expression-bodied function whose body is an if-expression is rewritten into a
// `for {}` loop with a simultaneous parameter reassignment, and that non-tail
// recursion is left as an ordinary self-call.
func TestSelfTailCallOptimization(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	tests := []struct {
		name     string
		input    string
		mustHave []string
		mustMiss []string
	}{
		{
			// #1426: an untyped constant argument is held in a temporary of
			// the parameter's type, not the constant's default type.
			name: "untyped constant arguments to non-int parameters",
			input: `package main

func loop(i int, acc int64, b uint8) int64 = if (i == 0) acc + int64(b) else loop(i - 1, 5, 1 << i)

func main() {
    Println(loop(3, 0, 0))
}
`,
			mustHave: []string{"var _tmp_2 int64 = 5", "var _tmp_3 uint8 = 1 << i"},
			mustMiss: []string{"_tmp_2 := 5"},
		},
		{
			// A parameter hides a type of the same name inside the body, so
			// that temporary is not spelled with its type.
			name: "a parameter named like its type",
			input: `package main

struct state(n int)

func run(state state, k int) int = if (k == 0) state.n else run(state, k - 1)

func main() {
    Println(run(state(7), 2))
}
`,
			mustHave: []string{"_tmp_1 := state", "var _tmp_2 int = k - 1"},
			mustMiss: []string{"var _tmp_1 state"},
		},
		{
			// A parameter hides the package its own type is spelled with:
			// an inert untyped constant argument goes straight into the
			// parameter assignment, where it takes the parameter's type.
			name: "a parameter named like the package of its type",
			input: `package main

import "time"

func wait(time time.Duration, n int) time.Duration = if (n == 0) time else wait(5, n - 1)

func main() {
    Println(wait(time.Second, 2))
}
`,
			mustHave: []string{"var _tmp_1 int = n - 1", "time, n = 5, _tmp_1"},
			mustMiss: []string{"var _tmp_1 time.Duration", "_tmp_1 := 5"},
		},
		{
			// nil for a parameter whose type a parameter hides goes straight
			// into the assignment, where it takes the parameter's type.
			name: "nil for a parameter named like its type",
			input: `package main

struct state(n int)

func p(state *state, n int) int = if (n == 0) 1 else p(nil, n - 1)

func main() {
    Println(p(nil, 2))
}
`,
			mustHave: []string{"state, n = nil, _tmp_1"},
			mustMiss: []string{":= nil"},
		},
		{
			// A parameter named like a predeclared type is renamed
			// (`_gala_byte`), so it hides nothing: the temporary is typed.
			name: "a parameter named like a predeclared type",
			input: `package main

func f(byte byte, n int) byte = if (n == 0) byte else f(1 << n, n - 1)

func main() {
    Println(f(0, 3))
}
`,
			mustHave: []string{"var _tmp_1 byte = 1 << n"},
			mustMiss: []string{"_tmp_1 := 1 << n"},
		},
		{
			// An argument that is no literal keeps an untyped temporary there.
			name: "a non-literal argument for a parameter named like its type's package",
			input: `package main

import "time"

func wait(time time.Duration, n int) time.Duration = if (n == 0) time else wait(time + time, n - 1)

func main() {
    Println(wait(time.Second, 2))
}
`,
			mustHave: []string{"_tmp_1 := time + time", "var _tmp_2 int = n - 1", "time, n = _tmp_1, _tmp_2"},
		},
		{
			// An untyped constant expression for a parameter whose type a
			// parameter hides goes straight into the assignment, where it
			// takes the parameter's type, not int (#1633).
			name: "a constant expression for a parameter whose type a parameter hides",
			input: `package main

import "time"

func loop(time int, d time.Duration) int = if (time == 0) int(d) else loop(time - 1, 1 << 3)

func main() {
    Println(loop(2, 0))
}
`,
			mustHave: []string{"time, d = _tmp_1, 1<<3"},
			mustMiss: []string{":= 1 << 3"},
		},
		{
			// A shift whose count is no constant runs where it is written,
			// in a temporary, before the arguments after it.
			name: "a shift by a parameter for a parameter whose type a parameter hides",
			input: `package main

import "encoding/json"

func f(json int, tok json.Token, k int) int = if (json == 0) k else f(json - 1, 1 << json, k + 1)

func main() {
    Println(f(2, nil, 0))
}
`,
			mustHave: []string{"_tmp_2 := 1 << json"},
		},
		{
			// Positive: the tail self-call becomes a loop; the else branch does
			// NOT contain a self-call to factorial( anymore.
			name: "factorial tail recursion becomes a loop",
			input: `package main

func factorial(n int, acc int) int = if (n <= 0) acc else factorial(n - 1, n * acc)

func main() {
    Println(factorial(10, 1))
}
`,
			mustHave: []string{
				"for {",
				// Simultaneous reassignment of both params from temporaries
				// computed with the OLD values.
				"n, acc = ",
				"return acc",
			},
			mustMiss: []string{
				// The recursive self-call must be gone from the loop body.
				// (`factorial(n-1` only appears in the rewritten self-call; the
				// declaration is `func factorial(n int...` and main calls
				// `factorial(10, 1)`.)
				"factorial(n-1",
				"return factorial(",
			},
		},
		{
			// Negative: non-tail recursion (n * factorial(n-1)) must be left
			// unchanged — no loop, the self-call survives.
			name: "non-tail recursion is left unchanged",
			input: `package main

func factorial(n int) int = if (n <= 0) 1 else n * factorial(n - 1)

func main() {
    Println(factorial(5))
}
`,
			mustHave: []string{
				// The genuine recursive call is preserved.
				"factorial(n-1)",
			},
			mustMiss: []string{
				// No TCO loop was emitted for the recursive function.
				"for {",
			},
		},
		{
			// Negative: a tail-call argument that embeds a closure capturing a
			// parameter must NOT be rewritten. A loop would reassign `n` between
			// iterations and the escaped closure would observe the mutated value,
			// diverging from the per-frame binding of real recursion. It must fall
			// back to normal lowering (self-call preserved, no loop).
			name: "tail call with a closure-capturing argument falls back",
			input: `package main

func ident(f func() int) func() int = f

func loop(n int, acc func() int) func() int =
    if (n <= 0) acc else loop(n - 1, ident(() => n))

func main() {
    Println(loop(3, () => 0)())
}
`,
			mustMiss: []string{
				// The closure in the tail-call arg disqualifies TCO.
				"for {",
			},
		},
		{
			// A closure in the condition of an if that leads to a tail call
			// would capture the parameter the loop reassigns, so the
			// parameter gets a variable per iteration.
			name: "closure in a condition leading to a tail call gets a variable per iteration",
			input: `package main

func check(f func() int) bool = f() < 0

func loop(n int) int = if (n == 0) 0 else if (check(() => n)) 1 else loop(n - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "n := _tmp_"},
		},
		{
			// A closure in a condition only on the way to returns runs in the
			// last iteration, after which nothing is reassigned: still a loop.
			name: "closure in a condition on a return path keeps the loop",
			input: `package main

func check(f func() int) bool = f() < 0

func loop(n int) int = if (n > 0) loop(n - 1) else if (check(() => n)) 1 else 2

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "check(func() int"},
			mustMiss: []string{":= _tmp_"}, // nothing carried
		},
		{
			// A match in the condition lowers to a closure called on the
			// spot, which keeps nothing past the iteration: still a loop.
			name: "match in a condition leading to a tail call keeps the loop",
			input: `package main

func loop(n int) int = if (n match { case 0 => true case _ => false }) 0 else loop(n - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "continue"},
			mustMiss: []string{":= _tmp_"}, // nothing carried
		},
		{
			// The match in the condition is called on the spot; the closure
			// over the parameter in its arm still reaches the iteration's.
			name: "closure over a parameter inside a match in a condition gets a variable per iteration",
			input: `package main

func keep(f func() int) bool = f() < 0

func loop(n int) int = if (n match { case 0 => true case _ => keep(() => n) }) 0 else loop(n - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "n := _tmp_"},
		},
		{
			// A match binding named like the parameter hides it where the
			// closure is made. The parameter is carried anyway (harmless:
			// the scan does not resolve the binding's scope), and still loops.
			name: "closure over a match binding named like a parameter keeps the loop",
			input: `package main

func keep(f func() int) bool = f() < 0

func loop(n int) int = if (n match { case 0 => true case n => keep(() => n) }) 0 else loop(n - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "n := _tmp_"},
		},
		{
			// A parameter named like a predeclared identifier is carried under
			// the name hygiene gives it.
			name: "closure over a parameter named like a builtin gets a variable per iteration",
			input: `package main

func keep(f func() int) bool = f() < 0

func loop(max int) int = if (max == 0 || keep(() => max)) 0 else loop(max - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "_gala_max := _tmp_"},
		},
		{
			// A var parameter is carried like any other: a write to it in the
			// iteration reaches the variable the step reads.
			name: "closure over a var parameter in a condition gets a variable per iteration",
			input: `package main

func keep(f func() int) bool = f() < 0

func loop(var n int) int = if (n == 0 || keep(() => n)) 0 else loop(n - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "n := _tmp_"},
		},
		{
			// A function-typed field of a parameter passed on in the tail
			// call is a value, not a method value binding the parameter:
			// still a loop.
			name: "function field of a parameter in a tail-call argument keeps the loop",
			input: `package main

struct Cfg(next func() int)

func walk(n int, f func() int, c Cfg) int = if (n == 0) f() else walk(n - 1, c.next, c)

func main() {
    Println(walk(3, () => 1, Cfg(() => 2)))
}
`,
			mustHave: []string{"for {", "continue"},
			mustMiss: []string{":= _tmp_"}, // nothing carried
		},
		{
			// A blank parameter is no variable a closure can keep.
			name: "blank parameter is never carried",
			input: `package main

func keep(f func() int) bool = f() < 0

func loop(_ int, n int) int = if (n == 0 || keep(() => n)) 0 else loop(0, n - 1)

func main() {
    Println(loop(0, 3))
}
`,
			mustHave: []string{"for {", "n := _tmp_"},
			mustMiss: []string{"_ := _tmp_"},
		},
		{
			// A closure over no parameter sees nothing the loop reassigns.
			name: "closure over no parameter in a condition keeps the loop",
			input: `package main

func keep(f func() int) bool = f() < 0

func loop(n int) int = if (n == 0 || keep(() => 1)) 0 else loop(n - 1)

func main() {
    Println(loop(3))
}
`,
			mustHave: []string{"for {", "continue"},
			mustMiss: []string{":= _tmp_"}, // nothing carried
		},
		{
			// A bare expression passed to a func() T parameter in the tail
			// call is lifted into a thunk, as in any call, which is a closure
			// over the parameter: the call stays a real call.
			name: "by-name tail-call argument is lifted and keeps the real call",
			input: `package main

func loop(n int, f func() int) int = if (n == 0) f() else loop(n - 1, n * 10)

func main() {
    Println(loop(3, 0))
}
`,
			mustHave: []string{"return loop(n-1, func() int {"},
			mustMiss: []string{"for {"},
		},
		{
			// A void call passed to a func() parameter, and an untyped
			// constant to a func() float64 one, are by-name values too.
			name: "void call and untyped constant tail-call arguments are lifted",
			input: `package main

func act(n int, f func()) int = if (n == 0) { f(); 0 } else act(n - 1, Println(n))

func scale(n int, f func() float64) float64 = if (n == 0) f() else scale(n - 1, 2 * 3)

func main() {
    Println(act(2, Println(0)))
    Println(scale(2, 1.5))
}
`,
			mustHave: []string{"return act(n-1, func() {", "return scale(n-1, func() float64 {"},
			mustMiss: []string{"for {"},
		},
		{
			// A `_` placeholder expression for a function parameter in the
			// tail call becomes its lambda, as in any call: a real call.
			name: "placeholder tail-call argument becomes a lambda and keeps the real call",
			input: `package main

func twice(n int, f func(int) int) int = if (n == 0) f(1) else twice(n - 1, _ * 2)

func main() {
    Println(twice(3, _ + 0))
}
`,
			mustHave: []string{"return twice(n-1, func("},
			mustMiss: []string{"for {"},
		},
		{
			// A value of a named function type passed on to a parameter of
			// the matching function type is the function itself: still a
			// loop.
			name: "named function-type value for a tail-call argument keeps the loop",
			input: `package main

type Getter func() int

func loop(n int, g Getter, f func() int) int = if (n == 0) f() else loop(n - 1, g, g)

func main() {
    Println(loop(3, () => 4, () => 4))
}
`,
			mustHave: []string{"for {", "func() int = g"},
		},
		{
			// A value of a generic function type passed on is the function
			// itself, not a thunk's value: still a loop.
			name: "generic function-type value for a tail-call argument keeps the loop",
			input: `package main

type GThunk[T any] func() T

func loopI[T any](n int, f GThunk[T]) T = if (n == 0) f() else loopI(n - 1, f)

func main() {
    Println(loopI(3, () => "i"))
}
`,
			mustHave: []string{"for {", "GThunk[T] = f"},
		},
		{
			// A function value passed on to a func(A) B parameter is left as
			// it is: still a loop.
			name: "function value for a func(A) B tail-call argument keeps the loop",
			input: `package main

func double(x int) int = x * 2

func apply(n int, f func(int) int) int = if (n == 0) f(1) else apply(n - 1, double)

func main() {
    Println(apply(3, double))
}
`,
			mustHave: []string{"for {", "func(int) int = double"},
		},
		{
			// A function value passed on to a func() T parameter is not
			// lifted: still a loop.
			name: "function value tail-call argument keeps the loop",
			input: `package main

func count(n int, f func() int) int = if (n == 0) f() else count(n - 1, f)

func main() {
    Println(count(3, () => 7))
}
`,
			mustHave: []string{"for {", "func() int = f"},
		},
		{
			// A tail call whose typed argument binds the function's type
			// parameter to another type calls another instantiation: it
			// stays a real call.
			name: "tail call to another instantiation stays a real call",
			input: `package main

func show[T any](n int, v T) string = if (n == 0) s"$v" else show(n - 1, s"<$v>")

func main() {
    Println(show(2, 7))
}
`,
			mustHave: []string{"return show(n-1, "},
			mustMiss: []string{"for {"},
		},
		{
			// A tail call that binds the type parameter to itself is the
			// same function: still a loop.
			name: "tail call to the same instantiation keeps the loop",
			input: `package main

func last[T any](n int, v T) T = if (n == 0) v else last(n - 1, v)

func main() {
    Println(last(3, "x"))
}
`,
			mustHave: []string{"for {", "var _tmp_2 T = v"},
		},
		{
			// A constant no T of any type takes binds T to its default type:
			// another instantiation, a real call.
			name: "constant for an any-constrained type parameter stays a real call",
			input: `package main

func show[T any](n int, v T) string = if (n == 0) s"$v" else show(n - 1, "x")

func main() {
    Println(show(2, 7))
}
`,
			mustHave: []string{"return show(n-1, "},
			mustMiss: []string{"for {"},
		},
		{
			// cmp.Ordered holds strings and numbers: no constant fills its
			// T, so the constant binds T to its default type, as under any.
			name: "constant for a cmp.Ordered type parameter stays a real call",
			input: `package main

import "cmp"

func show[T cmp.Ordered](n int, v T) string = if (n == 0) s"$v" else show(n - 1, "x")

func main() {
    Println(show(2, 7))
}
`,
			mustHave: []string{"return show(n-1, "},
			mustMiss: []string{"for {"},
		},
		{
			// A value of a type parameter whose constraint holds types that
			// are no function, of a Go struct and of a Go interface is no
			// function: for a by-name parameter it is lifted into its thunk.
			name: "type parameter, Go struct and Go interface tail-call arguments are lifted",
			input: `package main

import (
    "io"
    "strings"
    "time"
)

func lg[E any](n int, e E, f func() any) any = if (n == 0) f() else lg(n - 1, e, e)

func lt(n int, f func() any) any = if (n == 0) f() else lt(n - 1, time.Unix(int64(n), 0))

func lr(n int, f func() any) any = if (n == 0) f() else lr(n - 1, readerOf(n))

func readerOf(n int) io.Reader = strings.NewReader(s"r$n")

func main() {
    Println(lg(2, 5, () => 0))
    Println(lt(2, () => 0))
    Println(lr(2, () => 0) != nil)
}
`,
			mustHave: []string{"return lg(n-1, e, func() any {", "return lt(n-1, func() any {", "return lr(n-1, func() any {"},
			mustMiss: []string{"for {"},
		},
		{
			// A nil for a func() R whose R can be nil is the thunk returning
			// nil, as in a call; it captures nothing, so the loop stays.
			name: "nil for a nilable thunk result is lifted and keeps the loop",
			input: `package main

func count(n int, f func() error) int = if (n == 0) 0 else count(n - 1, nil)

func main() {
    Println(count(3, nil))
}
`,
			mustHave: []string{"for {", "func() error = func() error {"},
		},
		{
			// Where a parameter hides the package the thunk's type spells,
			// the thunk cannot be written in the body: the nil is passed as
			// it is, still a loop.
			name: "nil for a thunk whose type a parameter hides stays nil",
			input: `package main

import "fmt"

func count(n int, fmt func() fmt.Stringer) int = if (n == 0) 0 else count(n - 1, nil)

func main() {
    Println(count(3, nil))
}
`,
			mustHave: []string{"for {", "n, fmt = _tmp_1, nil"},
		},
		{
			// The same through an alias: the thunk spells the alias's
			// function type, whose name a parameter hides.
			name: "nil for an aliased thunk whose type a parameter hides stays nil",
			input: `package main

type Clock interface { Year() int }

type F func() Clock

func count(n int, Clock int, f F) int = if (n == 0) Clock else count(n - 1, Clock, nil)

func main() {
    Println(count(3, 7, nil))
}
`,
			mustHave: []string{"for {", "var _tmp_3 F = nil"},
		},
		{
			// A nil for a func() int is the nil function: still a loop.
			name: "nil for a non-nilable thunk result stays the nil function",
			input: `package main

func count(n int, f func() int) int = if (n == 0) 0 else count(n - 1, nil)

func main() {
    Println(count(3, nil))
}
`,
			mustHave: []string{"for {", "func() int = nil"},
		},
		{
			// A struct value for a func() error, an int for a func() any and a
			// value-returning call for a func() are by-name values, as in a
			// call: each becomes a thunk, a real call.
			name: "by-name values for interface and void thunks are lifted",
			input: `package main

struct MyErr(msg string)

func (e MyErr) Error() string = e.msg

func le(n int, f func() error) error = if (n == 0) f() else le(n - 1, MyErr("e"))

func la(n int, f func() any) any = if (n == 0) f() else la(n - 1, n * 10)

func id(n int) int = n

func lv(n int, f func()) int = if (n == 0) { f(); 0 } else lv(n - 1, id(n))

func main() {
    Println(le(2, MyErr("x")))
    Println(la(2, 0))
    Println(lv(2, id(0)))
}
`,
			mustHave: []string{"return le(n-1, func() error {", "return la(n-1, func() any {", "return lv(n-1, func() {"},
		},
		{
			// A func() any value passed on is the function itself: a loop.
			name: "function value for a func() any tail-call argument keeps the loop",
			input: `package main

func relay(n int, f func() any) any = if (n == 0) f() else relay(n - 1, f)

func main() {
    Println(relay(3, 7))
}
`,
			mustHave: []string{"for {", "func() any = f"},
		},
		{
			// A match applied to the self-call's result keeps the call out of
			// tail position: the self-call and its match survive, no loop.
			name: "self-call with a match on its result is not a tail call",
			input: `package main

func loop(n int, acc int) int = if (n <= 0) acc else loop(n - 1, acc + 1) match { case r => r * 2 }

func main() {
    Println(loop(3, 0))
}
`,
			mustHave: []string{
				"loop(n-1, acc+1)",
				"r * 2",
			},
			mustMiss: []string{
				"for {",
			},
		},
		{
			// A match applied to the whole if-expression (its else branch is a
			// block, so the match attaches to the if) puts the if out of tail
			// position: the match survives and nothing is rewritten.
			name: "if-expression with a match on its result is not rewritten",
			input: `package main

func f(n int) int = if (n > 0) f(n - 1) else { 1 } match { case r => r * 2 }

func main() {
    Println(f(3))
}
`,
			mustHave: []string{
				"return f(n - 1)",
				"r * 2",
			},
			mustMiss: []string{
				"for {",
			},
		},
		{
			// Guard: a method called on the self-call's result keeps the call
			// out of tail position too (callPattern already rejects the extra
			// suffixes; field access and a call on the result take the same
			// path).
			name: "self-call with a method on its result is not a tail call",
			input: `package main

func up(n int) Option[int] = if (n <= 0) Some(0) else up(n - 1).Map((x) => x + 1)

func main() {
    Println(up(3))
}
`,
			mustHave: []string{
				"up(n-1)",
			},
			mustMiss: []string{
				"for {",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(tt.input, "")
			assert.NoError(t, err, "transpilation should succeed")
			gen := stripGeneratedHeader(got)
			for _, frag := range tt.mustHave {
				assert.True(t, strings.Contains(gen, frag),
					"expected generated code to contain %q\n--- generated ---\n%s", frag, gen)
			}
			for _, frag := range tt.mustMiss {
				assert.False(t, strings.Contains(gen, frag),
					"expected generated code to NOT contain %q\n--- generated ---\n%s", frag, gen)
			}
		})
	}
}

// TestBlockBodySelfTailCall pins the self-tail-call loop of a block body that
// ends in an if-expression after leading statements: the statements run inside
// the loop, a closure among them over a parameter gets that iteration's
// variable, and a block the rewrite cannot take keeps the plain lowering.
func TestBlockBodySelfTailCall(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	tests := []struct {
		name     string
		input    string
		mustHave []string
		mustMiss []string
	}{
		{
			name: "leading statements run in the loop",
			input: `package main

func g(n int, acc int) int {
    val step = n % 3
    if (n <= 0) acc else g(n - 1, acc + step)
}

func main() {
    Println(g(10, 0))
}
`,
			mustHave: []string{"for {\n\t\tvar step = n % 3", "n, acc = _tmp_1, _tmp_2", "continue"},
			mustMiss: []string{"return g("},
		},
		{
			name: "generic, with a typed local",
			input: `package main

func h[T any](n int, v T) T {
    val w T = v
    if (n == 0) w else h(n - 1, w)
}

func main() {
    Println(h(3, "x"))
}
`,
			mustHave: []string{"for {", "continue"},
			mustMiss: []string{"return h("},
		},
		{
			// A closure among the leading statements reads the parameter: it
			// keeps that iteration's value, not the one a later step assigns.
			name: "a closure over a parameter in a leading statement",
			input: `package main

func run(n int, f func() int) int {
    val g = () => n
    if (n == 0) f() else run(n - 1, g)
}

func main() {
    Println(run(3, () => -1))
}
`,
			mustHave: []string{"for {", "n := _tmp_", "continue"},
		},
		{
			name: "no tail self-call keeps the plain lowering",
			input: `package main

func k(n int) int {
    val m = n + 1
    if (n <= 0) m else k(n - 1) + 1
}

func main() {
    Println(k(3))
}
`,
			mustHave: []string{"k(n-1) + 1"},
			mustMiss: []string{"for {"},
		},
		{
			// The trailing call names the local, not the function: no loop.
			name: "a local named like the function",
			input: `package main

func g(n int, acc int) int {
    val g = (a int, b int) => a + b
    if (n <= 0) g(acc, 0) else g(n - 1, acc)
}

func main() {
    Println(g(3, 0))
}
`,
			mustMiss: []string{"for {"},
		},
		{
			// A loop step writes the parameter's type in its temporaries,
			// where the local would shadow it.
			name: "a local named like a parameter's type",
			input: `package main

struct state(n int)

func run(n int, s state) int {
    val state = s.n + 1
    if (n <= 0) state else run(n - 1, s)
}

func main() {
    Println(run(3, state(1)))
}
`,
			mustMiss: []string{"for {"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := trans.Transpile(tt.input, "")
			require.NoError(t, err)
			for _, s := range tt.mustHave {
				assert.Contains(t, out, s)
			}
			for _, s := range tt.mustMiss {
				assert.NotContains(t, out, s)
			}
		})
	}
}

// TestMatchTailSelfCall covers a body ending in a match whose arms make a
// self tail call: it is a `for {}` loop whose body is the match, lowered as
// statements, each terminal arm a `return` and each tail call a loop step.
func TestMatchTailSelfCall(t *testing.T) {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, getStdSearchPath())
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	trans := newCheckedTranspiler(p, a, tr, g)

	tests := []struct {
		name     string
		input    string
		mustHave []string
		mustMiss []string
	}{
		{
			name: "an expression body",
			input: `package main

func count(n int, acc int) int = n match {
    case 0 => acc
    case _ => count(n - 1, acc + 1)
}

func main() {
    Println(count(10, 0))
}
`,
			mustHave: []string{"for {", "_subj := n", "return acc", "n, acc = _tmp_1, _tmp_2", "continue"},
			mustMiss: []string{"return count(", "func() int"},
		},
		{
			name: "a block body after a leading statement",
			input: `package main

func count(n int, acc int) int {
    val step = 1
    n match {
        case 0 => acc
        case _ => count(n - 1, acc + step)
    }
}

func main() {
    Println(count(10, 0))
}
`,
			mustHave: []string{"for {\n\t\tvar step = 1", "continue"},
			mustMiss: []string{"return count("},
		},
		{
			// The guard reads the parameter in each iteration, and each
			// iteration binds the pattern's names afresh.
			name: "guards and pattern bindings",
			input: `package main

sealed type Chain {
    case Link(value int, next Chain)
    case End()
}

func total(c Chain, acc int) int = c match {
    case Link(v, rest) if v > 0 => total(rest, acc + v)
    case Link(_, rest) => total(rest, acc)
    case End() => acc
}

func main() {
    Println(total(Link(1, End()), 0))
}
`,
			mustHave: []string{"for {", "v := _tmp_v", "c, acc = ", "continue"},
			mustMiss: []string{"return total("},
		},
		{
			name: "an if in an arm, and a match in an if branch",
			input: `package main

func parity(n int, even int, odd int) int = if (n <= 0) even * 100 + odd else (n % 2) match {
    case 0 => parity(n - 1, even + 1, odd)
    case _ => if (n > 1000) -1 else parity(n - 1, even, odd + 1)
}

func main() {
    Println(parity(10, 0, 0))
}
`,
			mustHave: []string{"for {", "n, even, odd = "},
			mustMiss: []string{"return parity("},
		},
		{
			// A closure in an arm keeps the parameter: it gets a variable
			// per iteration.
			name: "a closure over a parameter in an arm",
			input: `package main

func keep(n int, f func() int) int = n match {
    case 0 => f()
    case _ => {
        val g = () => n
        keep(n - 1, g)
    }
}

func main() {
    Println(keep(3, () => -1))
}
`,
			mustHave: []string{"for {", "n := _tmp_", "continue"},
			mustMiss: []string{"return keep("},
		},
		{
			// The step would assign the binding, not the parameter.
			name: "a pattern binding named like a parameter",
			input: `package main

func shadow(n int, acc int) int = Some(n - 1) match {
    case Some(n) if n < 0 => acc
    case Some(n) => shadow(n, acc + 1)
    case _ => acc
}

func main() {
    Println(shadow(3, 0))
}
`,
			mustHave: []string{"return shadow(n, acc+1)"},
			mustMiss: []string{"for {"},
		},
		{
			// The match keeps its recursion, the if's other branch still
			// loops.
			name: "a match in an if branch that keeps the recursion",
			input: `package main

func f(n int, acc int) int = if (n > 0) f(n - 1, acc + 1) else Some(acc) match {
    case Some(n) if n > 100 => f(0, n - 100)
    case _ => acc
}

func main() {
    Println(f(3, 0))
}
`,
			mustHave: []string{"for {", "n, acc = ", "return f(0, n-100)"},
		},
		{
			// The tail call names the binding, not the function.
			name: "a pattern binding named like the function",
			input: `package main

func fn(n int, acc int) int = Some((a int) => a) match {
    case Some(fn) if n > 0 => fn(n - 1)
    case _ => acc
}

func main() {
    Println(fn(5, 0))
}
`,
			mustHave: []string{"return fn(n - 1)"},
			mustMiss: []string{"for {"},
		},
		{
			// A local in a block arm named like a parameter.
			name: "a block arm's local named like a parameter",
			input: `package main

func local(n int, acc int) int = n match {
    case 0 => acc
    case _ => {
        val n = 0
        local(n, acc + 1)
    }
}

func main() {
    Println(local(5, 0))
}
`,
			mustHave: []string{"return local(n, acc+1)"},
			mustMiss: []string{"for {"},
		},
		{
			// A use releases its resource at the arm's end, in a function
			// literal of its own, which no loop step can leave.
			name: "a use in an arm keeps the recursion",
			input: `package main

struct Res(name string)

func (r Res) Close() error = nil

func useArm(n int, acc int) int = n match {
    case 0 => acc
    case _ => {
        use r = Res("x")
        useArm(n - 1, acc + 1)
    }
}

func main() {
    Println(useArm(3, 0))
}
`,
			mustHave: []string{"return useArm(n-1, acc+1)"},
			mustMiss: []string{"for {", "continue"},
		},
		{
			// The steps sit two function literals deep: the if's, for its
			// branch's use, inside the arm's.
			name: "a use in an arm and in an if in it keeps the recursion",
			input: `package main

struct Res(name string)

func (r Res) Close() error = nil

func useArm(n int, acc int) int = n match {
    case 0 => acc
    case _ => {
        use r = Res("a")
        if (n > 5) {
            use q = Res("b")
            useArm(n - 1, acc + 1)
        } else useArm(n - 2, acc + 1)
    }
}

func main() {
    Println(useArm(3, 0))
}
`,
			mustMiss: []string{"for {", "continue"},
		},
		{
			// Each arm's value is checked as one of the Go results.
			name: "a function with Go results keeps the plain lowering",
			input: `package main

import "strconv"

func f(n int) (int, error) = n match {
    case 0 => strconv.Atoi("1")
    case _ => f(n - 1)
}

func main() {
    Println(f(3))
}
`,
			mustMiss: []string{"for {"},
		},
		{
			name: "no tail self-call keeps the plain lowering",
			input: `package main

func k(n int) int = n match {
    case 0 => 0
    case _ => k(n - 1) + 1
}

func main() {
    Println(k(3))
}
`,
			mustHave: []string{"k(n-1) + 1"},
			mustMiss: []string{"for {"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := trans.Transpile(tt.input, "")
			require.NoError(t, err)
			for _, s := range tt.mustHave {
				assert.Contains(t, out, s)
			}
			for _, s := range tt.mustMiss {
				assert.NotContains(t, out, s)
			}
		})
	}
}
