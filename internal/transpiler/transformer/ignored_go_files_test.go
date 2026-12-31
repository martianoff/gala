package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoFilesIgnoredByName covers a .go file whose name starts with `_` or `.`,
// which the go command skips: a declaration in it, read before the real one,
// does not stand for the package's (#1963).
func TestGoFilesIgnoredByName(t *testing.T) {
	const (
		handle  = "package lib\n\ntype Handle struct{ Fd int }\n\nfunc (h Handle) Next() int { return h.Fd + 1 }\n\nfunc Open(fd int) (Handle, error) { return Handle{Fd: fd}, nil }\n\nconst (\n\tA = iota\n\tB\n)\n"
		stale   = "package lib\n\ntype Handle struct{ Fd string }\n\nfunc (h Handle) Next() string { return h.Fd }\n\nfunc Open(fd int) Handle { return Handle{} }\n\nconst (\n\tB = \"b\"\n)\n"
		program = `
func field() int = QHandle(Fd = 3).Fd + 1

func method(h QHandle) int = h.Next() + 1

func constant() int = QB * 2

func opened() int = QOpen(3).Get().Fd + 1
`
	)
	for _, name := range []string{"_old.go", ".#handle.go"} {
		t.Run("own package, "+name, func(t *testing.T) {
			files, galaFile := samePackageModule("lib", handle, "package lib\n"+qualify(program, ""))
			files["lib/"+name] = stale
			_, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
		})
		t.Run("imported, "+name, func(t *testing.T) {
			files, _ := samePackageModule("lib", handle, "package lib\n\nfunc One() int = 1\n")
			files["lib/"+name] = stale
			files["main.gala"] = "package main\n\nimport \"example.com/sibs/lib\"\n" + qualify(program, "lib.")
			_, err := transpileInModule(t, files, "main.gala")
			require.NoError(t, err)
		})
	}
	// What only such a file declares stays known: it can stand in for types
	// behind a build tag of the user's own, and rules_go compiles `_cgo*.go`.
	for _, name := range []string{"_handle_stub.go", "_cgo_types.go"} {
		t.Run("the only declaration, "+name, func(t *testing.T) {
			files, galaFile := samePackageModule("lib", "//go:build mytag\n\n"+handle, "package lib\n"+qualify(program, ""))
			files["lib/"+name] = handle
			out, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
			assert.Contains(t, out, "Handle{Fd: 3}")
		})
	}
}
