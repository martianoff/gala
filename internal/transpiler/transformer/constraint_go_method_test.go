package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const constraintGoTypes = `package lib

type Plain struct{ N int }

func MakePlain() Plain { return Plain{N: 1} }

func (p Plain) Next(f func(int) int) Plain { return Plain{N: f(p.N)} }
func (p Plain) Val() int                   { return p.N }
func (p *Plain) Ptr() int                  { return p.N }

type Box[T any] struct{ V T }

func MakeBox() Box[string] { return Box[string]{V: "a"} }

func (b Box[T]) Val() T { return b.V }

func MakePtr() *Plain { return &Plain{} }

type Same = Plain

func MakeSame() Same { return Same{N: 1} }
`

const constraintUses = `
type Millis[T any] interface {
    UnixMilli() T
}

func millis[T any, C Millis[T]](c C, f func(T) string) string = f(c.UnixMilli())

type Nexter[T any, C any] interface {
    Next(f func(T) T) C
}

type Val[T any] interface {
    Val() T
}

type Ptrs[T any] interface {
    Ptr() T
}

struct Acc[T any, C Val[T]](From C, F func(T) T)

struct Ops()

func (o Ops) Get[T any, C Val[T]](c C, f func(T) T) T = f(c.Val())

func advance[T any, C Nexter[T, C]](c C, f func(T) T) C = c.Next(f)

func get[T any, C Val[T]](c C) T = c.Val()

func getOr[T any, C Val[T]](c C, d T) T = c.Val()

func both[T any, C Val[T]](c C, f func(T) string) string = f(c.Val())

func two[T any, C Val[T], D Val[T]](c C, d D) Option[T] = Some(c.Val())

func ptr[T any, C Ptrs[T]](c C, f func(T) string) string = f(c.Ptr())
`

// TestInferConstraintFromGoMethod covers a type parameter only the constraint
// of another mentions, whose argument is of a type Go declares: its Go method
// determines it, as a GALA method does (#1920).
func TestInferConstraintFromGoMethod(t *testing.T) {
	for name, tc := range map[string]struct{ use, want, err string }{
		"a function parameter": {use: `Println(advance(lib.MakePlain(), (n) => n + 1).N)`, want: "func(n int) int"},
		"a result":             {use: `Println(both(lib.MakePlain(), (x) => s"v$x"))`, want: "func(x int) string"},
		"a generic type":       {use: `Println(both(lib.MakeBox(), (x) => x + "z"))`, want: "func(x string) string"},
		"a pointer's method":   {use: `Println(ptr(lib.MakePtr(), (x) => s"v$x"))`, want: "func(x int) string"},
		"an alias's method":    {use: `Println(both(lib.MakeSame(), (x) => s"v$x"))`, want: "func(x int) string"},
		"a compiled package's": {use: `Println(millis(time.UnixMilli(7), (x) => s"v$x"), lib.One())`, want: "func(x int64) string"},
		"the result's type":    {use: "val n int = get(lib.MakePlain()) + 1\n    Println(n)"},
		"a result and a slot":  {use: "val o Option[int] = Some(get(lib.MakePlain()))\n    Println(o)"},
		// Not settled so: a struct's type parameters come from its fields.
		"a generic struct":        {use: `Println(Acc(lib.MakePlain(), (x) => x + 1).From.N)`, err: "GALA-E0033"},
		"a generic method":        {use: `Println(Ops().Get(lib.MakePlain(), (x) => x + 1))`, want: "func(x int) int"},
		"two that agree":          {use: `Println(two(lib.MakePlain(), lib.MakeSame()))`, want: "two[int, lib.Plain, lib.Plain]"},
		"two that do not":         {use: `Println(two(lib.MakePlain(), lib.MakeBox()))`, err: "GALA-E0067"},
		"a value lacks a pointer": {use: `Println(ptr(lib.MakePlain(), (x) => s"v$x"))`, err: "GALA-E0104"},
	} {
		for with, gala := range map[string]string{"": "", ", with a GALA method": "\nfunc (p Plain) Extra() int = p.N\n\nfunc (b Box[T]) Size() int = 1\n"} {
			t.Run(name+with, func(t *testing.T) {
				files, _ := samePackageModule("lib", constraintGoTypes, "package lib\n\nfunc One() int = 1\n"+gala)
				files["main.gala"] = "package main\n\nimport (\n    \"example.com/sibs/lib\"\n" + timeImport(tc.use) + ")\n" + constraintUses + "\nfunc main() {\n    " + tc.use + "\n}\n"
				out, err := transpileInModule(t, files, "main.gala")
				if tc.err != "" {
					require.ErrorContains(t, err, tc.err)
					return
				}
				require.NoError(t, err)
				assert.Contains(t, out, tc.want)
			})
		}
	}
}

// TestNoInferenceFromUnsureGoMethod covers a Go method that the value may not
// have as GALA reads it: one the package declares differently for another
// platform, or a promoted one that another hides. Nothing is inferred from it.
// Every program here is valid for a target whose Val returns an int.
func TestNoInferenceFromUnsureGoMethod(t *testing.T) {
	const plain = "package lib\n\ntype Plain struct{ N int }\n\nfunc MakePlain() Plain { return Plain{N: 1} }\n"
	for name, goFiles := range map[string]map[string]string{
		"the method": {
			"sibling.go":   plain,
			"a_linux.go":   "package lib\n\nfunc (p Plain) Val() string { return \"\" }\n",
			"b_windows.go": "package lib\n\nfunc (p Plain) Val() int { return p.N }\n",
		},
		"its type": {
			"sibling.go": "package lib\n",
			"a_linux.go": "package lib\n\ntype Plain struct{}\n\nfunc MakePlain() Plain { return Plain{} }\n\nfunc (p Plain) Val() string { return \"\" }\n",
			"b_win.go":   "//go:build windows\n\n" + plain + "\nfunc (p Plain) Val() int { return p.N }\n",
		},
		"an embedded type": {
			"sibling.go":   "package lib\n\ntype Plain struct{ Inner }\n\nfunc MakePlain() Plain { return Plain{} }\n",
			"a_linux.go":   "package lib\n\ntype Inner struct{}\n\nfunc (i Inner) Val() string { return \"\" }\n",
			"b_windows.go": "package lib\n\ntype Inner struct{}\n\nfunc (i Inner) Val() int { return 1 }\n",
		},
		"an alias in its signature": {
			"sibling.go":   plain + "\nfunc (p Plain) Val() Off { return 1 }\n",
			"a_linux.go":   "package lib\n\ntype Off = string\n",
			"b_windows.go": "package lib\n\ntype Off = int\n",
		},
		"an embedded type on the way": {
			"sibling.go":   "package lib\n\ntype X struct{}\n\nfunc (X) Val() string { return \"\" }\n\ntype Y struct{}\n\nfunc (Y) Val() int { return 3 }\n\ntype Plain struct{ Mid }\n\nfunc MakePlain() Plain { return Plain{} }\n",
			"a_linux.go":   "package lib\n\ntype Mid struct{ X }\n",
			"b_windows.go": "package lib\n\ntype Mid struct{ Y }\n",
		},
		"an override on another platform only": {
			"sibling.go": "package lib\n\ntype Inner struct{}\n\nfunc (Inner) Val() int { return 3 }\n\ntype Plain struct{ Inner }\n\nfunc MakePlain() Plain { return Plain{} }\n",
			"a_linux.go": "package lib\n\nfunc (Plain) Val() string { return \"\" }\n",
		},
		"a GALA method of a type embedded less deep": {
			"sibling.go": "package lib\n\ntype In struct{}\n\nfunc (In) Val() string { return \"\" }\n\ntype Mid struct{ In }\n\ntype Plain struct{ Mid }\n\nfunc MakePlain() Plain { return Plain{} }\n",
			"lib.gala":   "package lib\n\nfunc (m Mid) Val() int = 3\n",
		},
		"a GALA method of an alias": {
			"sibling.go": "package lib\n\ntype In struct{}\n\nfunc (In) Val() string { return \"\" }\n\ntype Plain struct{ In }\n\nfunc MakePlain() Plain { return Plain{} }\n",
			"lib.gala":   "package lib\n\ntype Al Plain\n\nfunc (a Al) Val() int = 3\n",
		},
		"a stale file": {
			"sibling.go": plain + "\nfunc (p Plain) Val() int { return p.N }\n",
			"_old.go":    "package lib\n\nfunc (p Plain) Val() string { return \"\" }\n",
		},
	} {
		for _, use := range []string{`Println(getOr(lib.MakePlain(), 5))`, `Println(getOr(lib.MakePlain(), 5) + 1)`, `Println(both(lib.MakePlain(), (x int) => s"v$x"))`} {
			t.Run(name+": "+use, func(t *testing.T) {
				files, _ := samePackageModule("lib", "", "package lib\n\nfunc One() int = 1\n")
				for file, src := range goFiles {
					files["lib/"+file] = src
				}
				files["main.gala"] = "package main\n\nimport \"example.com/sibs/lib\"\n" + constraintUses + "\nfunc main() {\n    " + use + "\n}\n"
				_, err := transpileInModule(t, files, "main.gala")
				require.NoError(t, err)
			})
		}
	}
}

// TestGalaMethodHidesPromotedGoMethod is the own package's case of the same: in
// package main a value from Go is typed as Go's, its GALA methods aside.
func TestGalaMethodHidesPromotedGoMethod(t *testing.T) {
	files, galaFile := samePackageModule(".",
		"package main\n\ntype In struct{}\n\nfunc (In) Val() string { return \"\" }\n\nfunc (In) Next(f func(string) string) In { return In{} }\n\ntype Mid struct{ In }\n\nfunc MakeMid() Mid { return Mid{} }\n",
		"package main\n"+constraintUses+"\nfunc (m Mid) Val() int = 3\n\nfunc (m Mid) Next(f func(int) int) Mid = m\n\nfunc main() {\n    Println(getOr(MakeMid(), 5) + 1)\n    val m = advance(MakeMid(), (x int) => x + 1)\n    Println(m.Val())\n}\n")
	_, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err)
}

func timeImport(use string) string {
	if strings.Contains(use, "time.") {
		return "    \"time\"\n"
	}
	return ""
}
