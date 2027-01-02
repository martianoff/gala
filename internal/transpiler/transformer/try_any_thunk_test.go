package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTryAnyThunkFailsWithItsGoCall: in a Try[any] thunk a Go call's error is
// the Failure, also beside a return of a Try, which is a value like any other.
func TestTryAnyThunkFailsWithItsGoCall(t *testing.T) {
	const program = `package main

import "strconv"

func parse(s string) Try[any] = Try[any](() => {
    if (s == "") {
        return Success(0)
    }
    CALL
})

func main() = Println(parse("x").IsFailure())
`
	for _, call := range []string{"return strconv.Atoi(s)", "return (strconv.Atoi(s))", "(strconv.Atoi(s))"} {
		t.Run(call, func(t *testing.T) {
			out, err := newTranspiler().Transpile(strings.Replace(program, "CALL", call, 1), "")
			require.NoError(t, err)
			assert.Contains(t, out, "panic(")
			assert.NotContains(t, out, "GoTry(")
		})
	}
}

// TestTryThunkKeepsTheTryItsResultTakes: a Go call in parentheses stays a Try
// in a thunk whose result is a Try of the call's value, a type parameter's too.
func TestTryThunkKeepsTheTryItsResultTakes(t *testing.T) {
	const program = `package main

import (
    "errors"
    "os"
    "strconv"
)

func attempt[T any](f func() (T, error)) Try[Try[T]] = Try[Try[T]](() => (f()))

func orElse[T any](c bool, x T, f func() (T, error)) Try[Try[T]] = Try(() => {
    if (c) {
        return Success(x)
    }
    (f())
})

func parse(s string) string {
    val r = Try(() => {
        if (s == "") {
            return Failure(errors.New("empty"))
        }
        (strconv.Atoi(s))
    })
    return s"$r"
}

func early(s string) string {
    val r = Try(() => {
        s match {
            case "" => {
                use f = os.Stdin
                return Success(0)
            }
            case _ => {}
        }
        (strconv.Atoi("7"))
    })
    return s"$r"
}

// No Try beside it: the call's own value is the thunk's
func read(path string) string {
    val r = Try(() => {
        if (path == "") {
            return nil
        }
        (os.ReadFile(path))
    })
    return s"$r"
}

func main() {
    Println(parse("3"), early("x"), read("x"))
    Println(attempt(() => strconv.Atoi("3")).IsSuccess(), orElse(false, 1, () => strconv.Atoi("3")).IsSuccess())
}
`
	out, err := newTranspiler().Transpile(program, "")
	require.NoError(t, err)
	assert.Equal(t, 2, strings.Count(out, "GoTry(f())"), out)
	assert.Contains(t, out, "GoTry(strconv.Atoi(s))")
	assert.Contains(t, out, "GoTry(strconv.Atoi(\"7\"))")
	assert.NotContains(t, out, "GoTry(os.ReadFile")
}

// TestTryBranchesKeepWhatTheirThunkTakes: an if or match of Go calls, or an
// error-only call in parentheses, stays the value of a thunk that is to give
// that, and is run for its own value in any other.
func TestTryBranchesKeepWhatTheirThunkTakes(t *testing.T) {
	const program = `package main

import (
    "errors"
    "io/fs"
    "os"
    "strconv"
)

type Outcome interface {
    IsFailure() bool
}

func fail() error = errors.New("boom")

func outcome(c bool) Try[Outcome] = Try[Outcome](if (c) strconv.Atoi("1") else strconv.Atoi("2"))

func outcomeLambda(c bool) Try[Outcome] = Try[Outcome](() => if (c) strconv.Atoi("1") else strconv.Atoi("2"))

func written(c bool) bool {
    val one = Try(() error => (fail()))
    val two = Try(() error => {
        (fail())
    })
    val three = Try(() error => if (c) (fail()) else (fail()))
    return one.IsSuccess() && two.IsSuccess() && three.IsSuccess()
}

func bound(opt Option[func(string) (int, error)]) bool = Try(() => opt match {
    case Some(f) => f("1")
    case None() => strconv.Atoi("2")
}).IsSuccess()

func info(c bool, files fs.FS) bool = Try(() => if (c) os.Stat("x") else fs.Stat(files, "x")).IsSuccess()

type Fault error

type Coded interface {
    Error() string
}

func coded(c bool, other Coded) bool {
    val one = Try(() Fault => (fail()))
    val two = Try[Coded](() => (fail()))
    val three = Try(() => {
        if (c) {
            return (fail())
        }
        return other
    })
    return one.IsSuccess() && two.IsSuccess() && three.IsSuccess()
}

func outer(f func(string) (string, error), opt Option[func(string) (int, error)]) bool = Try(() => opt match {
    case Some(f) => f("1")
    case None() => strconv.Atoi("2")
}).IsSuccess()

// A lambda written and called in place is no branch
func inPlace() bool = Try(() => (() => strconv.Atoi("x"))()).IsSuccess()

func list(c bool) Try[[]os.DirEntry] = Try(() => if (c) os.ReadDir("a") else os.ReadDir("b"))

func main() = Println(coded(true, errors.New("o")), outer((s) => os.Readlink(s), None[func(string) (int, error)]()), inPlace(), list(true).IsFailure(), outcome(true), outcomeLambda(true), written(true), bound(None[func(string) (int, error)]()), info(true, os.DirFS(".")))
`
	out, err := newTranspiler().Transpile(program, "")
	require.NoError(t, err)
	// Two in each Outcome, one beside each function bound in its branch, whose
	// results are not known once the branch is closed, and the one in place.
	assert.Equal(t, 7, strings.Count(out, "GoTry(strconv.Atoi("), out)
	assert.NotContains(t, out, "GoTry(os.Stat(")
	assert.NotContains(t, out, "GoTry(os.ReadDir(")
}

// TestTryOfAnythingRunsItsCall: a thunk that is to give an `any`, under any
// name, or an empty interface, runs its call for the error too.
func TestTryOfAnythingRunsItsCall(t *testing.T) {
	const program = `package main

import (
    "os"
    "strconv"
)

type Value any

type Empty interface {}

func beside(s string) Try[any] = Try[any](() => {
    if (s == "") {
        return 0
    }
    os.Remove(s)
})

type Coded interface {
    Error() string
}

func besideCoded(c bool, other Coded) Try[any] = Try[any](() => {
    if (c) {
        return other
    }
    os.Remove("x")
})

func all(c bool) {
    val one = Try[Value](() => os.Remove("x"))
    val two = Try[Value](os.Remove("x"))
    val three = Try[Empty](() => os.Remove("x"))
    val four = Try[Empty](os.Remove("x"))
    val five = Try[Value](() => if (c) strconv.Atoi("x") else strconv.Atoi("y"))
    val six = Try[Empty](if (c) strconv.Atoi("x") else strconv.Atoi("y"))
    Println(one, two, three, four, five, six)
}

func main() {
    Println(beside("x"), besideCoded(false, os.ErrExist))
    all(true)
}
`
	out, err := newTranspiler().Transpile(program, "")
	require.NoError(t, err)
	assert.NotContains(t, out, "return os.Remove(")
	assert.NotContains(t, out, "GoTry(")
}

// TestTryKeepsACallItMayNotRun: beside a return that may give a Try, or for a
// type that may hold one, a Go call in parentheses stays one; beside a value no
// Try goes with it is run.
func TestTryKeepsACallItMayNotRun(t *testing.T) {
	const program = `package main

import (
    "errors"
    "fmt"
    "os"
    "strconv"
)

type Outcome interface {
    IsFailure() bool
}

type Named interface {
    Name() string
}

type Value any

func fail() error = errors.New("boom")

func pick(n int) func(string) (int, error) = (s) => strconv.Atoi(s)

func run[T any](c bool, o Outcome, s fmt.Stringer, named Named, v Value, x T, g func() (T, error), f func(string) (string, error)) {
    val r = THUNK
    Println(r)
}

func main() = run(true, Success(0), Success(1), os.Stdin, 1, 2, () => strconv.Atoi("5"), (s) => os.Readlink(s))
`
	tests := []struct {
		name, thunk string
		runs        bool
	}{
		{"alone", "Try(() => {\n        (strconv.Atoi(\"3\"))\n    })", true},
		{"beside an interface a Try fills", "Try(() => {\n        if (c) {\n            return o\n        }\n        (strconv.Atoi(\"3\"))\n    })", false},
		{"beside nil and such an interface", "Try(() => {\n        if (c) {\n            return nil\n        }\n        if (!c) {\n            return o\n        }\n        (strconv.Atoi(\"3\"))\n    })", false},
		{"beside an int", "Try(() => {\n        if (c) {\n            return 1\n        }\n        (strconv.Atoi(\"3\"))\n    })", true},
		{"beside a call on its own", "Try(() => {\n        if (c) {\n            return strconv.Atoi(\"4\")\n        }\n        (strconv.Atoi(\"3\"))\n    })", true},
		{"beside another in parentheses", "Try(() => {\n        if (c) {\n            return (strconv.Atoi(\"4\"))\n        }\n        (strconv.Atoi(\"3\"))\n    })", false},
		{"of a function that hides another", "Try(() => {\n        val f = pick(1)\n        (f(\"7\"))\n    })", false},
		{"for an interface a Try fills", "Try[Outcome](() => (strconv.Atoi(\"3\")))", false},
		{"for a Stringer, by an if", "Try[fmt.Stringer](() => if (c) strconv.Atoi(\"1\") else strconv.Atoi(\"2\"))", false},
		{"for a Stringer, by name", "Try[fmt.Stringer](if (c) strconv.Atoi(\"1\") else strconv.Atoi(\"2\"))", false},
		{"beside a Stringer", "Try(() => {\n        if (c) {\n            return s\n        }\n        (strconv.Atoi(\"3\"))\n    })", false},
		{"beside an interface no Try fills", "Try(() => {\n        if (c) {\n            return named\n        }\n        (os.Open(\"a\"))\n    })", true},
		{"beside a value of its type parameter", "Try(() => {\n        if (c) {\n            return x\n        }\n        (g())\n    })", true},
		{"beside an alias of any", "Try(() => {\n        if (c) {\n            return v\n        }\n        (strconv.Atoi(\"3\"))\n    })", true},
		{"beside an int held for a use", "Try(() => {\n        c match {\n            case true => {\n                use h = os.Stdin\n                return 1\n            }\n            case _ => {}\n        }\n        (strconv.Atoi(\"3\"))\n    })", true},
		{"an error-only beside Void", "Try(() => {\n        if (c) {\n            return Void()\n        }\n        (fail())\n    })", true},
		{"for an any", "Try[any](() => (strconv.Atoi(\"3\")))", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := newTranspiler().Transpile(strings.Replace(program, "THUNK", tt.thunk, 1), "")
			require.NoError(t, err)
			_, thunk, found := strings.Cut(out, "func run[T any](")
			require.True(t, found, out)
			assert.Equal(t, !tt.runs, strings.Contains(thunk, "GoTry(") || strings.Contains(thunk, "return (fail())"), out)
		})
	}
}

// TestTryBranchesThatFitNothing: an if or match of Go calls at the end of a
// block whose Try is of another type is GALA-E0049, not an error of go build.
func TestTryBranchesThatFitNothing(t *testing.T) {
	_, err := newTranspiler().Transpile(`package main

import "strconv"

func f(s string) Try[string] = Try[string](() => {
    val t = s
    t match {
        case "" => strconv.Atoi("0")
        case _ => strconv.Atoi(t)
    }
})

func main() = Println(f("1"))
`, "")
	require.ErrorContains(t, err, "GALA-E0049")
}

// TestTryKnownSilentSuccesses pins what is known to be wrong (#2042): where
// every value of a Try's block is a failing Go call, one of them in parentheses
// or in an if or match, no call in parentheses is run and its failure counts as
// a success. Running it is only right where the thunk cannot give a Try or
// an error itself, which is not worked out for these.
func TestTryKnownSilentSuccesses(t *testing.T) {
	const program = `package main

import (
    "errors"
    "strconv"
)

func fail() error = errors.New("boom")

func plain(n int) error = nil

func run(c bool) {
    val r = Try(() => {
        if (c) {
            return EARLY
        }
        LAST
    })
    Println(r)
}

func main() {
    Println(strconv.Itoa(1), plain(1), fail())
    run(false)
}
`
	const branches = `if (c) strconv.Atoi("4") else strconv.Atoi("x")`
	tests := []struct{ name, early, last, kept string }{
		{"two in parentheses", `(strconv.Atoi("3"))`, `(strconv.Atoi("x"))`, `GoTry(strconv.Atoi("x"))`},
		{"one in parentheses and an if", `(strconv.Atoi("3"))`, branches, `GoTry(strconv.Atoi("x"))`},
		{"two ifs", branches, branches, `GoTry(strconv.Atoi("x"))`},
		{"two error-only in parentheses", "(fail())", "(fail())", "return (fail())"},
		{"error-only, the last in parentheses", "fail()", "(fail())", "return (fail())"},
		{"another error-only and one in parentheses", "plain(1)", "(fail())", "return (fail())"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := newTranspiler().Transpile(strings.NewReplacer("EARLY", tt.early, "LAST", tt.last).Replace(program), "")
			require.NoError(t, err)
			_, thunk, _ := strings.Cut(out, "func run(")
			assert.Contains(t, thunk, tt.kept)
			assert.NotContains(t, thunk, "panic(")
		})
	}
}
