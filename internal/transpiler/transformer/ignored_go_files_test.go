package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestGoFilesIgnoredByName covers a .go file whose name starts with `_` or `.`,
// which no Go build reads: its declarations, read before the real ones, are not
// the package's (#1963).
func TestGoFilesIgnoredByName(t *testing.T) {
	const program = `
func next() int {
    val h = Handle(Fd = 3)
    return h.Fd + 1
}
`
	const handle = "package lib\n\ntype Handle struct{ Fd int }\n"
	for _, name := range []string{"_old.go", ".#handle.go"} {
		t.Run("own package, "+name, func(t *testing.T) {
			files, galaFile := samePackageModule("lib", handle, "package lib\n"+program)
			files["lib/"+name] = "package lib\n\ntype Handle struct{ Fd string }\n"
			_, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
		})
		// Point is exported by lib only in the ignored file, so the package's
		// own Point does not clash with the dot import.
		t.Run("dot-imported, "+name, func(t *testing.T) {
			files, _ := samePackageModule("lib", handle, "package lib\n\nfunc One() int = 1\n")
			files["lib/"+name] = "package lib\n\ntype Handle struct{ Fd string }\n\ntype Point struct{}\n"
			files["main.gala"] = "package main\n\nimport . \"example.com/sibs/lib\"\n\nstruct Point(X int)\n" + program + "\nfunc both() int = One() + Point(2).X\n"
			_, err := transpileInModule(t, files, "main.gala")
			require.NoError(t, err)
		})
	}
}
