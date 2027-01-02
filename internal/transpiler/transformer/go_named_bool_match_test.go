package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const namedBoolGo = `package main

type Flag bool

type Switch = Flag
`

// TestMatchOnGoNamedBool: true and false cover a Go named bool as they cover a
// bool (#2012).
func TestMatchOnGoNamedBool(t *testing.T) {
	for name, tc := range map[string]struct{ typ, cases, missing string }{
		"both":              {"Flag", "case true => 1\n    case false => 2", ""},
		"an alias":          {"Switch", "case true => 1\n    case false => 2", ""},
		"one":               {"Flag", "case true => 1", "missing cases: false"},
		"a guarded one":     {"Flag", "case true if 1 > 2 => 1\n    case false => 2", "missing cases: true"},
		"a default":         {"Flag", "case true => 1\n    case _ => 2", ""},
		"in an Option":      {"Option[Flag]", "case Some(true) => 1\n    case Some(false) => 2\n    case None() => 3", "missing cases: Some(...)"},
		"one in an Option":  {"Option[Flag]", "case Some(true) => 1\n    case None() => 3", "missing cases: Some(...)"},
		"a bool, for scale": {"bool", "case true => 1", "missing cases: false"},
	} {
		t.Run(name, func(t *testing.T) {
			files, galaFile := samePackageModule(".", namedBoolGo, "package main\n\nfunc f(x "+tc.typ+") int = x match {\n    "+tc.cases+"\n}\n")
			_, err := transpileInModule(t, files, galaFile)
			if tc.missing == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "GALA-E0002")
			assert.ErrorContains(t, err, tc.missing)
		})
	}
}

// TestTypeNamedLikeGoBool: a type that only shares the name of a Go named bool is
// matched by its own cases: one a block declares, and one GALA declares in a
// package that imports the Go one.
func TestTypeNamedLikeGoBool(t *testing.T) {
	files, galaFile := samePackageModule(".", namedBoolGo, `package main

func f() int {
    type Flag struct {
        X bool
        Y int
    }
    val n Option[Flag] = None()
    return n match {
        case Some(Flag(true, y)) => y
        case Some(Flag(false, y)) => y + 1
        case None() => 0
    }
}
`)
	_, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err)

	const file = "x/template/t.gala"
	files, _ = samePackageModule("y/template", "package template\n\ntype Flag bool\n\nfunc Yes() Flag { return true }\n", "package template\n\nfunc One() int = 1\n")
	files[file] = `package template

import gt "example.com/sibs/y/template"

sealed type Flag {
    case On(N int)
    case Off()
}

func F() Flag = On(8)

func G() int = F() match {
    case On(n) => n
    case Off() => 0
}

func H() bool = bool(gt.Yes())
`
	_, err = transpileInModule(t, files, file)
	require.NoError(t, err)
}

// TestMatchOnGoBoolWithEqual: a literal is compared with a named bool by its Equal
// method, if it has one, which need not find true or false equal. Such a type
// still needs a default.
func TestMatchOnGoBoolWithEqual(t *testing.T) {
	files, galaFile := samePackageModule(".", "package main\n\ntype Flag bool\n\nfunc (f Flag) Equal(o Flag) bool { return bool(f) && bool(o) }\n",
		"package main\n\nfunc f(x Flag) int = x match {\n    case true => 1\n    case false => 2\n}\n")
	_, err := transpileInModule(t, files, galaFile)
	require.ErrorContains(t, err, "GALA-E0003")
}

// TestMatchOnGoNamedBoolIsChecked: GALA may know the type from the file of another
// platform. The generated Go compiles only where it is a bool, and the line it
// fails on is that of the match.
func TestMatchOnGoNamedBoolIsChecked(t *testing.T) {
	files, galaFile := samePackageModule(".", namedBoolGo, "package main\n\nfunc f(x Flag) int = x match {\n    case true => 1\n    case false => 2\n}\n\nfunc g(x bool) int = x match {\n    case true => 1\n    case false => 2\n}\n")
	out, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err)
	assert.Regexp(t, `//line [^\n]*program\.gala:3\n\s*_ = bool_or_add_a_default_case\(`, out)
	assert.Equal(t, 1, strings.Count(out, "type bool_or_add_a_default_case bool"), "a plain bool needs no check")
}
