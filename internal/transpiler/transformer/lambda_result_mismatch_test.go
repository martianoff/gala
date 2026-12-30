package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLambdaResultOfAnotherType covers GALA-E0156 for a lambda whose result is
// of another GALA type than the parameter it fills declares: Go rejected the
// generated call.
func TestLambdaResultOfAnotherType(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	const head = `package main

import . "martianoff/gala/collection_immutable"

struct Box[T any](V T)

func (b Box[T]) Bind[U any](f func(T) Box[U]) Box[U] = f(b.V)

func each[T any, U any](xs Array[T], f func(T) Array[U]) Array[U] = xs.FlatMap(f)

`
	rejected := []struct {
		name, src, msg string
	}{
		{"a method", "func f(xs Array[int]) = Println(xs.FlatMap((x) => Some(x * 10)))",
			"11:50 this lambda returns an Option[int], but FlatMap takes a function returning an Array[U] here"},
		{"the hint names a method", "func f(xs Array[int]) = Println(xs.FlatMap((x) => Some(x * 10)))",
			"or call Collect, which takes a function returning an Option[U]"},
		{"an if-expression", "func f(xs Array[int]) = Println(xs.FlatMap((x) => if (x > 1) Some(x * 10) else None[int]()))",
			"this lambda returns an Option[int]"},
		{"a block", "func f(xs Array[int]) = Println(xs.FlatMap((x) => {\n    val y = x * 2\n    Some(y)\n}))",
			"this lambda returns an Option[int]"},
		{"a placeholder", "func f(xs Array[int]) = Println(xs.FlatMap(Some(_)))",
			"this lambda returns an Option[int]"},
		{"in a generic function", "func f[T any](xs Array[T]) {\n    val ys = xs.FlatMap((x) => Some(x))\n    Println(ys)\n}",
			"this lambda returns an Option[T]"},
		{"a partial function", "func f(xs Array[int]) = Println(xs.FlatMap({ case x => ArrayOf(x) }))",
			"this partial function returns an Option[Array[int]]"},
		{"another collection", "func f(xs Array[int]) = Println(xs.FlatMap((x) => ListOf(x)))",
			"this lambda returns a List[int]"},
		{"Option's FlatMap", "func f(o Option[int]) = Println(o.FlatMap((x) => ArrayOf(x)))",
			"FlatMap takes a function returning an Option[U] here"},
		{"a method of this package", "func f(b Box[int]) = Println(b.Bind((x) => Some(x)))",
			"Bind takes a function returning a Box[U] here"},
		{"a function", "func f(xs Array[int]) = Println(each(xs, (x) => Some(x)))",
			"each takes a function returning an Array[U] here"},
		{"a named argument", "func f(xs Array[int]) = Println(each(xs, f = (x) => Some(x)))",
			"each takes a function returning an Array[U] here"},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(head+tc.src+"\n", "")
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0156")
			assert.Contains(t, err.Error(), tc.msg)
		})
	}

	// The oracle type-checks each of these as Go.
	accepted := []struct {
		name, src string
	}{
		{"the declared type", "func f(xs Array[int]) = Println(xs.FlatMap((x) => ArrayOf(x, x)))"},
		{"an empty array", "func f(xs Array[int]) Array[string] = xs.FlatMap((x) => if (x > 1) ArrayOf(\"a\") else EmptyArray[string]())"},
		{"an alias of the declared type", "type Ints Array[int]\n\nfunc mk(x int) Ints = ArrayOf(x)\n\nfunc f(xs Array[int]) = Println(xs.FlatMap((x) => mk(x)))"},
		{"a generic alias declared further down", "func mk(x int) Res[int] = ArrayOf(x)\n\nfunc f(xs Array[int]) = Println(xs.FlatMap((x) => mk(x)))\n\ntype Res[T any] Array[T]"},
		{"a type named like the callee's type parameter", "struct U(X int)\n\nfunc f(xs Array[int]) = Println(xs.Map((x) => Some(x)), each(xs, (x) => ArrayOf(U(x))))"},
		{"a result the callee leaves open", "func f(xs Array[int]) = Println(xs.Map((x) => Some(x)))"},
		{"the method the hint names", "func f(xs Array[int]) = Println(xs.Collect((x) => Some(x)))"},
		{"a function value", "func dup(x int) Array[int] = ArrayOf(x, x)\n\nfunc f(xs Array[int]) = Println(xs.FlatMap(dup))"},
		{"a sealed case for its type", "func f(o Option[int]) = Println(o.FlatMap((x) => Some(x)), o.FlatMap((x) => None[int]()))"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			_, err := trans.Transpile(head+tc.src+"\n", "")
			require.NoError(t, err)
		})
	}
}
