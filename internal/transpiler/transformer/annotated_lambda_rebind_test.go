package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// annotatedLambdaRebindDecls declares generic methods, a function and a
// struct with function-typed parameters over a type parameter.
const annotatedLambdaRebindDecls = `package main

import . "martianoff/gala/collection_immutable"

struct Runner(n int)

func (r Runner) Each4[B any](x B, g func(B) B) B = g(x)

func each[B any](x B, g func(B) B) B = g(x)

struct TwinF[T any](A T, F func(T) T)

// Uses the import in the rows that call no FoldLeft.
func sizeOf(xs Array[int]) int = xs.Size()
`

// TestAnnotatedLambdaRebind pins that a lambda whose parameter is written
// with a type rebinds a type parameter only an untyped constant bound, as Go
// infers it from the lambda. Each accepted row used to fail go build with
// the lambda's result left at the constant's default type; a constant the
// written type cannot hold is GALA-E0091.
//
// Every output also goes through the package's Go type-check oracle.
func TestAnnotatedLambdaRebind(t *testing.T) {
	trans := newAliasExpectedTranspiler()
	tests := []struct {
		name, input, want, wantErr string
	}{
		{name: "generic method", input: "func f() float64 {\n    val r = Runner(0).Each4(5, (x float64) => x)\n    return r\n}", want: "func(x float64) float64"},
		{name: "generic function", input: "func f() float32 {\n    val r = each(3, (x float32) => x)\n    return r\n}", want: "func(x float32) float32"},
		{name: "struct literal", input: "func f() float64 {\n    val w = TwinF(1, (x float64) => x)\n    return w.F(w.A)\n}", want: "TwinF[float64]{"},
		{name: "one of two parameters written", input: "func f(xs Array[int]) float64 {\n    val r = xs.FoldLeft(0, (acc float64, x) => acc)\n    return r\n}", want: "func(acc float64, x int) float64"},
		{name: "the constant's default type", input: "func f() int {\n    val r = Runner(0).Each4(5, (x int) => x)\n    return r\n}", want: "func(x int) int"},
		{name: "a fraction into int", input: "func f() {\n    Println(Runner(0).Each4(2.5, (x int) => x))\n}", wantErr: "the constant 2.5 cannot be an int"},
		{name: "a number into string", input: "func f() {\n    Println(Runner(0).Each4(5, (x string) => x))\n}", wantErr: "the constant 5 cannot be a string"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := trans.Transpile(annotatedLambdaRebindDecls+"\n"+tt.input+"\n", "")
			if tt.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), "GALA-E0091")
				assert.Contains(t, err.Error(), tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Contains(t, got, tt.want)
		})
	}
}
