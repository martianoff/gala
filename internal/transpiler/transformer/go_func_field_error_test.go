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
