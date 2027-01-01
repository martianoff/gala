package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCallsOnPackageNamedLocal: a call on a local named like an imported Go
// package is the local's, whatever function of the name the package has.
func TestCallsOnPackageNamedLocal(t *testing.T) {
	cases := []struct{ name, program, want string }{
		{"function field of a Go struct", `package main

import (
    "net"
    "net/http"
)

func dial(net *http.Transport) bool = net.Dial("tcp", "x:1").IsSuccess()

func own(addr string) Try[net.Conn] = net.Dial("tcp", addr)

func main() = Println(dial(&http.Transport{}), own("x:1"))
`, `std.GoTry(net.Dial("tcp", "x:1"))`},
		{"function field of a GALA struct", `package main

import "os"

struct Disk(ReadFile func(string) ([]byte, error))

func read(os Disk) int = os.ReadFile("x").Map((b) => b.Size()).GetOrElse(0)

func main() = Println(read(Disk((name) => os.ReadFile(name))))
`, "std.GoTry(os.ReadFile"},
		{"function field on another local", `package main

import "os/exec"

func stop(cmds []*exec.Cmd) {
    for _, c := range cmds {
        val end = () => {
            c.Cancel()
        }
        end()
    }
}

func main() = stop(nil)
`, "c.Cancel()"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, err := newTranspiler().Transpile(tc.program, "")
			require.NoError(t, err)
			assert.Contains(t, out, tc.want)
		})
	}
}
