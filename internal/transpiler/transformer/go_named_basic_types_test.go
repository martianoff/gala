package transformer_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const namedBasicGo = `package main

type Name string

type Other = Name

type Sized string

func (s Sized) Size() int { return 1 }

func (s *Sized) ByteSize() int { return 1 }

type Flag bool

type Switch = Flag
`

// TestSizeOfGoNamedString: a value of a Go named string type has the sizes of a
// string, unless its type declares the method (#2006).
func TestSizeOfGoNamedString(t *testing.T) {
	const labelled = "type Label Name\n\nfunc (l Label) Size() int = 7\n\nfunc (l Label) ByteSize() int = 7\n\n"
	for name, tc := range map[string]struct{ gala, want string }{
		"a method of an alias":   {labelled + "func f(n Name) int = n.Size()\n", "return n.Size()"},
		"a method of a Go alias": {"func (n Other) ByteSize() int = 7\n\nfunc f(n Name) int = n.ByteSize()\n", "return n.ByteSize()"},
		"another type's method":  {"struct Box(N int)\n\nfunc (b Box) Size() int = b.N\n\nfunc f(n Name) int = n.Size()\n", "RuneCountInString(string(n))"},
		"characters":             {"func f(n Name) int = n.Size()\n", "RuneCountInString(string(n))"},
		"bytes":                  {"func f(n Name) int = n.ByteSize()\n", "len(n)"},
		"a string":               {"func f(s string) int = s.Size()\n", "RuneCountInString(s)"},
		"a Size method":          {"func f(s Sized) int = s.Size()\n", "return s.Size()"},
		"a pointer's":            {"func f() int {\n    var s = Sized(\"a\")\n    return s.ByteSize()\n}\n", "s.ByteSize()"},
		"a method in GALA":       {"func (n Name) Size() int = 7\n\nfunc f(n Name) int = n.Size()\n", "return n.Size()"},
	} {
		t.Run(name, func(t *testing.T) {
			files, galaFile := samePackageModule(".", namedBasicGo, "package main\n\n"+tc.gala)
			out, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
			assert.Contains(t, out, tc.want)
		})
	}
}

// TestMatchOnGoNamedBool: true and false cover a Go named bool as they cover a
// bool (#2012).
func TestMatchOnGoNamedBool(t *testing.T) {
	for name, tc := range map[string]struct{ typ, cases, missing string }{
		"both":              {"Flag", "case true => 1\n    case false => 2", ""},
		"an alias":          {"Switch", "case true => 1\n    case false => 2", ""},
		"one":               {"Flag", "case true => 1", "missing cases: false"},
		"a guarded one":     {"Flag", "case true if 1 > 2 => 1\n    case false => 2", "missing cases: true"},
		"a default":         {"Flag", "case true => 1\n    case _ => 2", ""},
		"in an Option":      {"Option[Flag]", "case Some(true) => 1\n    case Some(false) => 2\n    case None() => 3", ""},
		"one in an Option":  {"Option[Flag]", "case Some(true) => 1\n    case None() => 3", "missing cases: Some(...)"},
		"a bool, for scale": {"bool", "case true => 1", "missing cases: false"},
	} {
		t.Run(name, func(t *testing.T) {
			files, galaFile := samePackageModule(".", namedBasicGo, "package main\n\nfunc f(x "+tc.typ+") int = x match {\n    "+tc.cases+"\n}\n")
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
