package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestByNameFallibleGoCall pins that a Go call that can fail, passed by name
// where a `func() T` is expected, is GALA-E0049 as in a lambda's body, not a
// thunk returning a GoTry Go cannot return as the plain T (#1555). A Try
// thunk, a Go-results thunk, a call taken with Get and a call that cannot
// fail keep building.
func TestByNameFallibleGoCall(t *testing.T) {
	const header = `package main

import (
    "strconv"
    "strings"
)

struct Job(F func() int)

func run(f func() int) int = f()

func pair(f func() (int, error)) int = 0

func count(s string) int = strings.Count(s, "a")

func label(n int) string = strconv.Itoa(n)

type R Try[int]

func runR(f func() R) R = f()

type Num int

func runN(f func() Try[Num]) Try[Num] = f()

func main() {
    `
	tests := []struct {
		name, body string
		wantErr    bool
	}{
		{"a function's parameter", `Println(run(strconv.Atoi("12")))`, true},
		{"a struct field", `Println(Job(strconv.Atoi("12")).F())`, true},
		{"a Try thunk", `Println(Try(strconv.Atoi("12")))`, false},
		{"a Go-results thunk", `Println(pair(strconv.Atoi("12")))`, false},
		{"a call taken with Get", `Println(run(strconv.Atoi("12").Get()))`, false},
		{"a call that cannot fail", `Println(run(strings.Count("aa", "a")))`, false},
		{"a val bound to the call", "val r = strconv.Atoi(\"12\")\n    Println(run(r))", true},
		{"an alias of the call's Try", `Println(runR(strconv.Atoi("12")))`, false},
		{"a Try of an alias", `Println(runN(strconv.Atoi("12")))`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := transpileForVoidPlaceholder(t, header+tt.body+"\n}\n")
			if !tt.wantErr {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0049")
		})
	}
}
