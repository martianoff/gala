package transformer_test

import (
	"strings"
	"testing"

	"martianoff/gala/galaerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// varFieldSource is a program whose Runner holds functions with a
// `Sendable[F]` and an `AsyncCallback[F]` parameter, in `var` fields or, with
// mutable unset, in `val` ones, and whose main runs body with a Runner r, a
// reassigned var n and a mutable array buf.
func varFieldSource(mutable bool, body string) string {
	src := `package main

import cm "martianoff/gala/collection_mutable"

struct Runner(
    var Start func(Sendable[func() int], int) int,
    var After func(AsyncCallback[func(int) int]) int,
    var Plain func(func() int) int,
)

struct Pool(var Runner Runner)

func plus(a int, b int) int = a + b

func one() int = 1

func constant(n int) func() int = () => n

func forward(r Runner, work Sendable[func() int]) int = r.Start(work, 0)

func (r *Runner) Go(k int) int = r.Start(() => k, 0)

func main() {
    var r = Runner((b, k) => b() + k, (cb) => cb(1), (b) => b())
    val pool = Pool(r)
    val p = &r
    var n = 1
    n = n + 1
    val k = n
    val buf = cm.ArrayOf(1, 2)
    BODY
    Println(n, k, buf.Size(), pool.Runner.Plain(() => 1), p.Go(2))
}
`
	if !mutable {
		for _, f := range []string{"Start", "After", "Plain"} {
			src = strings.Replace(src, "var "+f, f, 1)
		}
	}
	return strings.Replace(src, "BODY", body, 1)
}

// TestVarFieldCaptures checks that a closure passed to a function held in a
// `var` struct field is checked for unsafe captures as one passed to a
// function in a `val` field is (#1913): every capture for a `Sendable[F]`
// parameter, a reassignable var for an `AsyncCallback[F]` one.
func TestVarFieldCaptures(t *testing.T) {
	trans := newConcurrencyTranspiler()
	cases := []struct {
		name, body string
		capture    string // "" when the program is accepted
	}{
		{"a reassigned var", "Println(r.Start(() => n, 0))", `"n"`},
		{"a var the closure assigns", "Println(r.Start(() int => { n = n + 1; return n }, 0))", `"n"`},
		{"by name", "Println(r.Start(n + 1, 0))", `"n"`},
		{"a mutable value", "Println(r.Start(() => buf.Size(), 0))", `"buf"`},
		{"through a pointer", "Println(p.Start(() => n, 0))", `"n"`},
		{"of a nested struct", "Println(pool.Runner.Start(() => n, 0))", `"n"`},
		{"a callback's reassigned var", "Println(r.After((x) => x + n))", `"n"`},
		{"a callback's placeholder lambda", "Println(r.After(_ + n))", `"n"`},

		{"a function value", "val work = () => 1\n    Println(r.Start(work, 0))", `"work"`},
		{"a function a call makes of a var", "Println(r.Start(constant(n), 0))", `"n"`},

		{"a function marked Sendable", "Println(forward(r, () => 1))", ""},
		{"a declared function", "Println(r.Start(one, 0))", ""},
		{"a snapshot", "Println(r.Start(() => k, 0))", ""},
		{"no capture", "Println(r.Start(() => 1, 0), r.Start(2, 0))", ""},
		{"a parameter that is no boundary", "Println(r.Plain(() => n), r.Start(() => 1, n))", ""},
		{"a callback's mutable value", "Println(r.After((x) => x + buf.Size()))", ""},
		{"a callback's snapshot", "Println(r.After((x) => x + k))", ""},
	}
	for _, tc := range cases {
		for _, field := range []string{"var", "val"} {
			t.Run(field+" field/"+tc.name, func(t *testing.T) {
				_, err := trans.Transpile(varFieldSource(field == "var", tc.body), "")
				if tc.capture == "" {
					require.NoError(t, err)
					return
				}
				var semErr *galaerr.SemanticError
				require.ErrorAs(t, err, &semErr)
				assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
				assert.Contains(t, semErr.Msg, tc.capture)
			})
		}
	}
}

// TestVarFieldCaptureMigration: a program that captures a reassigned var for a
// `var` field's Sendable parameter, which compiled before the check, is
// rejected, and compiles with the value snapshotted into a val.
func TestVarFieldCaptureMigration(t *testing.T) {
	const program = `package main

struct Worker(var Run func(Sendable[func() int]) int)

func main() {
    val w = Worker((body) => body())
    var limit = 10
    limit = limit * 2
    CALL
}
`
	trans := newConcurrencyTranspiler()
	_, err := trans.Transpile(strings.Replace(program, "CALL", "Println(w.Run(() => limit + 1))", 1), "")
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
	_, err = trans.Transpile(strings.Replace(program, "CALL", "val snapshot = limit\n    Println(w.Run(() => snapshot + 1))", 1), "")
	require.NoError(t, err)
}

// TestVarFieldCaptureRace is the racing program of #1913.
func TestVarFieldCaptureRace(t *testing.T) {
	_, err := newConcurrencyTranspiler().Transpile(`package main

import . "martianoff/gala/concurrent"

struct Runner(var Start func(Sendable[func() int], ExecutionContext) Future[int])

func main() {
    val r = Runner(FutureOn[int])
    var total = 0
    val bump = 10000000
    val a = r.Start(() int => {
        for i := 0; i < bump; i++ {
            total = total + 1
        }
        total
    }, GlobalEC())
    for i := 0; i < bump; i++ {
        total = total + 1
    }
    a.Get()
    Println(total)
}
`, "")
	var semErr *galaerr.SemanticError
	require.ErrorAs(t, err, &semErr)
	assert.Equal(t, galaerr.CodeUnshareableCapture, semErr.Code, "%v", err)
	assert.Contains(t, semErr.Msg, `reassignable var "total"`)
}
