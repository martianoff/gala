package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestOpaqueConstBranches pins that an if-expression or match whose branches
// are untyped constants takes the opaque slot's type, as Go converts each
// constant: where it lowers to a closure, the closure is typed by the opaque
// type, never by the constants' default type returned where the opaque type
// is expected (#1659).
func TestOpaqueConstBranches(t *testing.T) {
	const header = `package main

opaque type Millis int64

opaque type Tag string

opaque type Flag bool

func apply(f func(int) Millis) Millis = f(2)

`
	tests := []struct{ name, decls, body, want, notWant string }{
		{"a val", "", "val c = true\n    val m Millis = if (c) 1 else 0\n    Println(m)", "var m Millis = func() Millis {", "func() int {"},
		{"a function result", "func pick(c bool) Millis = if (c) 1 else 0\n", "Println(pick(true))", "func pick(c bool) Millis {", "func() int {"},
		{"a lambda's result", "", "Println(apply((x) => if (x > 0) 1 else 0))", "func(x int) Millis {", "func() int {"},
		{"a placeholder lambda's result", "", "Println(apply(if (_ > 0) 1 else 0))", "func(__p0 int) Millis {", "func() int {"},
		{"an opaque over string", "", "val c = true\n    val g Tag = if (c) \"a\" else \"b\"\n    Println(g)", "var g Tag = func() Tag {", "func() string {"},
		{"an opaque over bool", "", "val c = true\n    val f Flag = if (c) true else false\n    Println(f)", "var f Flag = func() Flag {", "func() bool {"},
		{"a match", "", "val n = 2\n    val m Millis = n match {\n        case 1 => 10\n        case _ => 20\n    }\n    Println(m)", "var m Millis = func() Millis {", "func() int {"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := transpileForVoidPlaceholder(t, header+tt.decls+"\nfunc main() {\n    "+tt.body+"\n}\n")
			require.NoError(t, err)
			assert.Contains(t, out, tt.want)
			assert.NotContains(t, out, tt.notWant)
		})
	}
}
