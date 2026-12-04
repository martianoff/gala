package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPlaceholderExpectedResult pins that a placeholder lambda passed where a
// function with a known result is expected returns that result, as the
// explicit lambda does, and not the body's own type: Go accepts a function
// literal only of the exact type, so a `func(int) string` is no
// `func(int) any` (#1513). A result that is a type parameter not inferred yet
// still takes the body's type.
func TestPlaceholderExpectedResult(t *testing.T) {
	const header = `package main

type Shape interface {
    Area() int
}

struct Square(Side int)

func (s Square) Area() int = s.Side * s.Side

func apply(f func(int) any) any = f(1)

func applyPair(f func(int, int) any) any = f(3, 4)

func applyTo[T any](x T, f func(T) any) any = f(x)

func applyShape(f func(int) Shape) Shape = f(3)

func applyOpt(f func(int) Option[Shape]) Option[Shape] = f(2)

struct Rect(W int, H int)

func (r Rect) Area() int = r.W * r.H

func combine(f func(Shape, int) Shape) Shape = f(Square(2), 5)

func fold[U any](zero U, f func(int) U) U = f(2)

func foldO[U any](zero U, f func(int) Option[U]) Option[U] = f(2)

func toFloat(n int) float64 = float64(n) * 1.5

func mapTo[T any, U any](x T, f func(T) U) U = f(x)

func describe(n int) string = s"n=$n"

struct Handler(Run func(int) any)

func main() {
    `
	tests := []struct {
		name, body, want string
	}{
		{"a call body", "Println(apply(describe(_)))", "func(__p0 int) any"},
		{"an operator body", "Println(apply(_ * 10))", "func(__p0 int) any"},
		{"two placeholders", "Println(applyPair(_ + _))", "func(__p0 int, __p1 int) any"},
		{"a generic callee's declared any", `Println(applyTo("go", _ + "!"))`, "func(__p0 string) any"},
		{"a struct field", "Println(Handler(_ + 1).Run(41))", "func(__p0 int) any"},
		{"an interface result", "Println(applyShape(Square(_)).Area())", "func(__p0 int) Shape"},
		{"a generic body lowered against the result", "Println(applyOpt(Some(Square(_))).IsDefined())", "func(__p0 int) std.Option[Shape]"},
		{"an if body whose branches differ", "Println(applyShape(if (_ > 2) Square(4) else Rect(1, 1)).Area())", "func(__p0 int) Shape"},
		{"placeholders of different types", "Println(combine(Rect(_.Area(), _)).Area())", "func(__p0 Shape, __p1 int) Shape"},
		{"an explicit lambda, for reference", "Println(apply((x) => describe(x)))", "func(x int) any"},
		{"a type parameter's result is the body's type", "Println(mapTo(3, _ * 2))", "func(__p0 int) int"},
		{"a result only a constant bound is the body's type", "Println(fold(0, toFloat(_)))", "func(__p0 int) float64"},
		{"a generic result only a constant bound is the body's type", "Println(foldO(0, Some(toFloat(_))))", "func(__p0 int) std.Option[float64]"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
		})
	}
}

// TestPlaceholderValuelessBodyForKnownResult pins that a placeholder whose
// body gives no value, passed where a function with a known result is
// expected, is a GALA error at the call, not Go that fails to build because a
// result-less literal is no `func(int) any`.
func TestPlaceholderValuelessBodyForKnownResult(t *testing.T) {
	const header = `package main

type Shape interface {
    Area() int
}

func apply(f func(int) any) any = f(1)

func applyShape(f func(int) Shape) Shape = f(1)

func shout(n int) {
    Println(n)
}

func main() {
    `
	for _, body := range []string{"Println(apply(shout(_)))", "Println(applyShape(shout(_)))", "Println(apply(Println(_)))"} {
		t.Run(body, func(t *testing.T) {
			_, err := transpileForVoidPlaceholder(t, header+body+"\n}\n")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "produces no value, but its value is used")
		})
	}
}
