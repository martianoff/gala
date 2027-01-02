package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"martianoff/gala/galaerr"
)

// TestGoFuncFieldErrorIsNotDropped: dropping the error of a call of a Go
// struct's function field is GALA-E0101 where dropping a method's is, and
// nothing else about such a field changes.
func TestGoFuncFieldErrorIsNotDropped(t *testing.T) {
	const program = `package main

import (
    "crypto/tls"
    "fmt"
    "os/exec"
)

func each(f func()) {
    f()
}

func pick(c bool, cfg *tls.Config, other fmt.Stringer) string {
    val s = if (c) cfg.Time() else other
    return s.String()
}

func armed(n int, cfg *tls.Config, other fmt.Stringer) string {
    val s = n match {
        case 0 => cfg.Time()
        case _ => other
    }
    return s.String()
}

type Described interface {
    Error() string
}

func orAny(c bool, cmd *exec.Cmd, other any) any = if (c) cmd.Cancel() else other

func orDescribed(c bool, cmd *exec.Cmd, other Described) string {
    val e = if (c) cmd.Cancel() else other
    return e.Error()
}

func skip(cmd *exec.Cmd) {
    val one = (n int) => n match {
        case 0 => cmd.Cancel()
        case _ => Println("skip")
    }
    one(1)
}

type Fault error

func values(c bool, cmd *exec.Cmd, other Described) bool {
    val one = Try[Described](() => cmd.Cancel())
    val two = Try[Described](cmd.Cancel())
    val three = Try(() error => cmd.Cancel())
    val four = Try(() Fault => cmd.Cancel())
    val five = Try[error](() => cmd.Cancel())
    val six = Try(() => {
        if (c) {
            return cmd.Cancel()
        }
        return other
    })
    val seven = Try[Described](() => if (c) cmd.Cancel() else cmd.Cancel())
    return one.IsSuccess() && two.IsSuccess() && three.IsSuccess() && four.IsSuccess() && five.IsSuccess() && six.IsSuccess() && seven.IsSuccess()
}

func run(cmd *exec.Cmd) {
    BODY
}

func main() = run(exec.Command("x"))
`
	cases := []struct {
		body    string
		dropped bool
	}{
		{"each(() => cmd.Cancel())", true},
		{"each(() => cmd.Wait())", true},
		{"each(() => {\n        val exec = cmd\n        exec.Cancel()\n    })", true},
		{"each(() => {\n        val err = cmd.Cancel()\n        Println(err == nil)\n    })", false},
		{"Println(Try(() => cmd.Cancel()).IsFailure())", false},
	}
	for _, tc := range cases {
		t.Run(tc.body, func(t *testing.T) {
			_, err := newTranspiler().Transpile(strings.Replace(program, "BODY", tc.body, 1), "")
			if !tc.dropped {
				require.NoError(t, err)
				return
			}
			var semErr *galaerr.SemanticError
			require.ErrorAs(t, err, &semErr)
			assert.Equal(t, galaerr.CodeDiscardedErrorReturn, semErr.Code, "%v", err)
		})
	}
}

// TestGoFuncFieldErrorFailsATryOfAny: an `any` takes the call's Void as well as
// its error, so the error is the Failure.
func TestGoFuncFieldErrorFailsATryOfAny(t *testing.T) {
	out, err := newTranspiler().Transpile(`package main

import "os/exec"

func run(cmd *exec.Cmd) bool = Try[any](() => cmd.Cancel()).IsFailure()

func main() = Println(run(exec.Command("x")))
`, "")
	require.NoError(t, err)
	assert.Contains(t, out, "_err := cmd.Cancel(); _err != nil")
}
