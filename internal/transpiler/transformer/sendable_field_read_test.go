package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSendableFieldRead pins that a `Sendable[S]` field holds an S: a field
// of the S read through it is unwrapped as on S itself, and a function field
// of it is called (#1807). These used to fail go build, the inner field left
// an Immutable.
func TestSendableFieldRead(t *testing.T) {
	const header = `package main

struct Point(X int, Y int)

struct Pinned(At Sendable[Point])

struct Moving(var At Sendable[Point])

struct Boxed[T any](At Sendable[T])

struct Handler(run func() int)

struct Job(A Sendable[Handler])

sealed type Shape {
    case Dot(At Sendable[Point])
}

func two() int = 2

func main() {
    `
	tests := []struct {
		name, body, want string
	}{
		{"a val field's field", "val p = Pinned(Point(3, 6))\n    Println(p.At.X + 1)", "p.At.Get().X.Get() + 1"},
		{"a var field's field", "val m = Moving(Point(1, 2))\n    Println(m.At.X + 1)", "m.At.X.Get() + 1"},
		{"a generic field's field", "val b = Boxed(Point(4, 5))\n    Println(b.At.Y + 1)", "b.At.Get().Y.Get() + 1"},
		{"a function field", "Println(Job(Handler(two)).A.run())", ".A.Get().run.Get()()"},
		{"a variant's field", "Println(Dot(Point(2, 3)).At.Y + 1)", ".At.Get().Y.Get() + 1"},
		{"a pattern's binding", "val s Shape = Dot(Point(5, 5))\n    s match {\n        case Dot(at) => Println(at.X + 1)\n    }", "at.X.Get() + 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := newAliasExpectedTranspiler().Transpile(header+tt.body+"\n}\n", "")
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}
