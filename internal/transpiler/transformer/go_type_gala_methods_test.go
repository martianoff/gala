package transformer_test

import (
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goTypesWithGalaMethods is a package that declares types in Go and gives them
// methods in GALA, which used to hide everything Go declares of them (#1885,
// #1887).
const goTypesWithGalaMethods = `package lib

import (
	"testing"

	. "martianoff/gala/std"
)

type Plain struct {
	N    int
	Name string
	hid  int
}

type Other struct{ N int }

type Adder struct{ N int }

func (o Other) Close() error { return nil }

func MakePlain() Plain { return Plain{N: 1} }

type Paper struct{ N int }

func MakePaper() Paper { return Paper{N: 1} }

func (p Paper) Copy(n int, label string) string { return label }

type Copier interface{ Copy(n int, label string) string }

func (p Plain) Close() error               { return nil }
func (p Plain) Load() (int, error)         { return p.N, nil }
func (p Plain) Next(f func(int) int) Plain { return p }
func (p Plain) Key(k [4]byte) (int, error) { return 0, nil }
func (p *Plain) Bump()                     { p.N++ }

type Keyed interface{ Key(k [4]byte) (int, error) }

type Holder struct{ Base }

type Box[T any] struct{ V T }

type Level int

type Handler func(int) int

func (h Handler) Apply(n int) int { return h(n) }

type Cfg struct{ OnEvent func(int) int }

type Set[T comparable] struct{ Items []T }

type Names []string

type Bag[T any] []T

type Orer[T any] struct{ V T }

func MakeOrer() Orer[int] { return Orer[int]{} }

type Slot[_ any, F any] struct{ Run F }

func MakeSlot() Slot[int, func() int] { return Slot[int, func() int]{Run: func() int { return 1 }} }

type Phantom[_, _ any] struct{}

func MakePhantom() Phantom[int, string] { return Phantom[int, string]{} }

func MakeBox() Box[int] { return Box[int]{V: 1} }

func (b Box[T]) seal() {}

func (b Box[T]) Probe(t *testing.T) {}

// Seq is named like a std type.
type Seq struct{ A int }

func (p Plain) Take(n int, err error) int { return n }
func (p Plain) Map(f func(int) int) int   { return f(p.N) }

func Peeked(b Box[int]) Option[int] { return b.Peek() }
`

const galaMethodsOnGoTypes = `
import "testing"

struct Base(Id int)

func (b Base) Quack() int = b.Id

func (p Plain) Extra() int = p.N

func (a Adder) Apply(n int) int = a.N + n

func (h Holder) Own() int = 3

func (p Paper) Pages() int = p.N

func CopyOf[T Copier](x T) string = x.Copy(2, "t")

func (b Box[U]) Twice(f func(U) U) U = f(f(b.V))

func (l Level) Down() Level = l - 1

func (n Names) Count() int = n.Size()

func (b Bag[T]) Each(f func(T)) {
    for _, x := range b {
        f(x)
    }
}

type GalaPlain Plain

func (p GalaPlain) Sum() int = p.N

func (s Seq) Len() int = s.A

func (p Phantom[A, B]) First(a A, b B) A = a

func (b Box[T]) Check(f func(*testing.T)) int = 1

func (o Orer[U]) Or[T any](d Option[T] = None[T]()) Option[T] = d

type Sealed interface {
    seal()
}

// F is named like a type parameter of Slot.
struct F(N int)

func (s Slot[A, B]) Id() int = 1

// Map is lowered to a function, beside Plain's Go method of the name.
func (p Plain) Map[U any](f func(int) U) U = f(p.N)

func (h Handler) Twice(n int) int = h(h(n))

func (c Cfg) Run(n int) int = c.OnEvent(n)

func (b Box[T]) Peek() Option[T] = Some(b.V)

func (s Set[T]) First() Option[T] = None[T]()

struct Wrap(P Plain, Name string)
`

const goTypeInterfaces = `
type Closes interface {
    Close() error
}

type Quacks interface {
    Quack() int
}

type Sums interface {
    Sum() int
}

type Bumps interface {
    Bump()
}

type HasExtra[T any] interface {
    Extra() T
}

type Quacker[T any] interface {
    Quack() T
}

func extraOf[T any, C HasExtra[T]](c C, d T) T = c.Extra()

func quackOf[T any, C Quacker[T]](c C, d T) T = c.Quack()

func sum(s Sums) int = s.Sum()

func all(xs ...int) int = xs.Size()

func shut(c Closes) error = c.Close()

func shutAs[C Closes](c C) error = c.Close()

func quack(q Quacks) int = q.Quack()

func bump(b Bumps) = b.Bump()
`

// TestGoTypeWithGalaMethods covers a type declared in Go that its package gives
// methods in GALA, used in that package and from another. Its Go fields can be
// set and its Go methods implement an interface; what it lacks is still an
// error. The other cases are programs that compiled before that and that earlier
// attempts to give the type's metadata its Go side rejected or miscompiled.
func TestGoTypeWithGalaMethods(t *testing.T) {
	// Q stands for the qualifier of the package's names.
	cases := []struct {
		name, body, want string
	}{
		{"fields by name", `func f() int = QPlain(N = 1, Name = "a").N`, ""},
		{"a generic struct", `func f() int = QBox[int](V = 3).Twice((x) => x + 1)`, ""},
		{"a struct with an embedded GALA struct", `func f() int = quack(QHolder(Base = QBase(1)))`, ""},
		{"a defined type over a basic type", `func f() QLevel = QLevel(2).Down()`, ""},
		{"a Go method for an interface", `func f() error = shut(QMakePlain())`, ""},
		{"a Go method with a type GALA cannot spell", `func f() QKeyed = QMakePlain()`, ""},
		{"a method with several results", `func f() Try[int] = QMakePlain().Load().Map((n) => n + QMakePlain().Extra())`, ""},
		{"a Go method for the constraint of a written type argument", `func f() error = shutAs[QPlain](QMakePlain())`, ""},
		{"a field holding a lambda", `func f() QCfg = QCfg(OnEvent = (n) => n + 1)`, ""},
		{"fields by name through a local alias of the name", "func f() int {\n    type Plain QOther\n    return Plain(N = 3).N\n}", ""},
		{"fields by name through a local alias of an alias", "type Al QPlain\n\nfunc f() int {\n    type Plain Al\n    return Plain(N = 3).N\n}", ""},
		{"an interface filled through a local alias of the name", "func f() error {\n    type Plain QOther\n    return shut(Plain(N = 1))\n}", ""},
		{"a GALA method for a constraint", `func f() int = extraOf(QMakePlain(), 0)`, ""},
		{"a promoted GALA method for a constraint", `func f() int = quackOf(QHolder(Base = QBase(1)), 0)`, ""},
		{"a function type with a Go Apply", `func f(g func(int) int) int = QHandler(g).Twice(1)`, ""},
		{"a call of a function field", `func f(c QCfg) int = c.OnEvent(1)`, ""},
		{"a lambda in a brace literal", `func f() int = QCfg{OnEvent: (n) => n + 1}.Run(1)`, ""},
		{"a method naming another generic type", `func f() Option[int] = QBox[int](V = 3).Peek()`, ""},
		{"a method of a constrained generic type", `func f(s QSet[string]) Option[string] = s.First()`, ""},
		{"an empty slice type", `func f() int = QNames().Count()`, ""},
		{"a Go call spread over a Go method's parameters", `func f() int = QMakePlain().Take(strconv.Atoi("1"))`, ""},
		{"range over a generic slice type", "func f(b QBag[int]) {\n    for _, x := range b {\n        Println(x)\n    }\n}", ""},
		{"a slice type spread into a variadic parameter", `func f(b QBag[int]) int = all(b...)`, ""},
		{"an interface method given through a GALA alias", `func f() int = sum(QMakePlain())`, ""},
		{"a type named like a std type", `func f() int = QSeq(A = 1).Len() + QSeq().Len()`, ""},
		{"a type of another package named like the type parameter", `func f() int = QMakeBox().Check((t) => t.Log("x"))`, ""},
		{"a default naming a method's own type parameter", `func f() Option[string] = QMakeOrer().Or[string]()`, ""},
		{"blank type parameters", `func f() int = QMakePhantom().First(1, "x")`, ""},
		{"an unexported Go method for an interface", `func f() QSealed = QMakeBox()`, ""},
		{"a call of a function in a type-parameter field", `func f() int = QMakeSlot().Run()`, ""},
		{"a generic GALA method beside a Go method of its name", `func f() string = QMakePlain().Map((n) => s"n$n")`, ""},
		{"a field of a GALA struct", `func f() int = QWrap(QMakePlain(), "a").P.N`, ""},

		{"a conversion of a lambda", `func f() int = QHandler((n) => n + 1).Twice(1)`, ""},
		{"a match on a conversion", "func f() string = QLevel(2) match {\n    case 2 => \"two\"\n    case _ => \"other\"\n}", ""},
		{"a local alias that hides a Go type", "func f() string {\n    Println(QNames().Count())\n    type Level string\n    val x = Level(\"a\")\n    return string(x + \"b\")\n}", ""},
		{"a method through a local alias that hides a Go type", "func f() int {\n    type Level QNames\n    val x = Level(QNames())\n    return x.Count()\n}", ""},
		{"a conversion to a slice type", `func f(xs []string) int = QNames(xs).Count()`, ""},
		{"a conversion of a struct of the same fields", `func f(o QAdder) int = QOther(o).N`, ""},
		{"a call of the value just constructed", `func f() int = QAdder(N = 3)(4)`, ""},

		{"a Go Copy method with parameters", `func f() string = QMakePaper().Copy(3, "z") + QMakePaper().Copy(label = "z", n = 3)`, ""},
		{"a Go Copy method of a constraint", `func f() string = QCopyOf(QMakePaper())`, ""},

		{"an unknown field", `func f() int = QPlain(Zed = 1).N`, "GALA-E0045"},
		// A local type hides the Go one of its name, and has none of its side.
		{"a field of the Go type a local type hides", "func f() {\n    type Plain struct {}\n    Println(Plain(N = 1))\n}", "GALA-E0045"},
		{"a Go method of the type a local type hides", "func f() {\n    type Plain struct { Q int }\n    Println(shut(Plain(Q = 1)))\n}", "it has no method Close"},
		{"a struct called on what no struct converts from", `func f() QHolder = QHolder(3)`, "GALA-E0082"},
		{"a generic type without its type arguments", `func f() int = QOrer((n int) => n).V`, "GALA-E0082"},
		{"a conversion of two values", `func f() QLevel = QLevel(1, 2)`, "GALA-E0082"},
		{"Copy with a field", `func f() int = QMakePlain().Copy(N = 2).N`, "is declared in Go"},
		{"an unknown method", `func f() int = QMakePlain().Extr()`, "did you mean `Extra`?"},
		// In its own package the value has a Go type, whose missing methods
		// are left to Go.
		{"a missing interface method", `func f() int = quack(QMakePlain())`, "it has no method Quack"},
		{"a pointer method for an interface", `func f() = bump(QMakePlain())`, "it has no method Bump"},
	}
	// The layouts a program is not run in: a local alias of an imported type
	// is still rejected under a qualified import, a bare name std has is std's,
	// the type of a conversion is not inferred under a dot import (#1921),
	// and a conversion in the type's own package is left to Go.
	notIn := map[string][]string{
		"fields by name through a local alias of the name":      {"imported"},
		"fields by name through a local alias of an alias":      {"imported"},
		"an interface filled through a local alias of the name": {"imported"},
		"a match on a conversion":                               {"dot-imported"},
		"a type named like a std type":                          {"dot-imported"},
		"a struct called on what no struct converts from":       {"own package"},
		"a generic type without its type arguments":             {"own package"},
	}
	for _, tc := range cases {
		check := func(t *testing.T, files map[string]string, file string) {
			_, err := transpileInModule(t, files, file)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		}
		for layout, spelled := range map[string]struct{ dot, qualifier string }{
			"imported":     {"", "lib."},
			"dot-imported": {". ", ""},
		} {
			if slices.Contains(notIn[tc.name], layout) {
				continue
			}
			t.Run(tc.name+", "+layout, func(t *testing.T) {
				files, _ := samePackageModule("lib", goTypesWithGalaMethods, "package lib\n"+galaMethodsOnGoTypes)
				files["main.gala"] = "package main\n\nimport " + spelled.dot + "\"example.com/sibs/lib\"\n" + strconvImport(tc.body) + goTypeInterfaces + "\n" + qualify(tc.body, spelled.qualifier) + "\n"
				check(t, files, "main.gala")
			})
		}
		if strings.HasPrefix(tc.want, "it has no method") || slices.Contains(notIn[tc.name], "own package") {
			continue
		}
		t.Run(tc.name+", own package", func(t *testing.T) {
			files, galaFile := samePackageModule("lib", goTypesWithGalaMethods,
				"package lib\n"+strconvImport(tc.body)+galaMethodsOnGoTypes+goTypeInterfaces+"\n"+qualify(tc.body, "")+"\n")
			check(t, files, galaFile)
		})
	}
}

// TestMainPackageGoTypeWithGalaMethods is the same in package main, whose types
// metadata keys without the package.
func TestMainPackageGoTypeWithGalaMethods(t *testing.T) {
	files, galaFile := samePackageModule(".",
		"package main\n\ntype Plain struct{ N int }\n\nfunc (p Plain) Load() int { return p.N }\n\ntype Names []string\n\ntype Level int\n\ntype Adder struct{ N int }\n\ntype Box[T any] struct{ V T }\n\nfunc MakeBox[T any](v T) Box[T] { return Box[T]{V: v} }\n",
		`package main

func (b Box[E]) Or(n int, o Option[E] = None[E]()) E = o.GetOrElse(b.V)

func (b Box[E]) Twice(f func(E) E) E = f(f(b.V))

func (a Adder) Apply(n int) int = a.N + n

func (p Plain) Extra() int = p.N + 1

func (n Names) Count() int = n.Size()

func (l Level) Down() Level = l - 1

func main() {
    val n = Names()
    Println(Plain(N = 1).Extra(), Plain().Load(), n.Count(), Level(2).Down(), Adder(N = 3)(4))
    Println(MakeBox(1).Or(1), MakeBox(2).Twice((x) => x + 1))
}
`)
	out, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err)
	assert.Contains(t, out, "Plain{N: 1}")
	assert.Contains(t, out, "Names{}")
	assert.Contains(t, out, "Adder{N: 3}.Apply(4)")
	assert.Contains(t, out, "std.None[int]{}")
}

// TestGoFileOutsideTheBuild covers a .go file in the package's directory that
// declares a method the GALA file declares too, but that the build leaves out:
// one of another program sharing the directory, one for a later Go release, or
// one the build target does not list. The analyzer cannot tell, so it must not
// report the method as declared twice.
func TestGoFileOutsideTheBuild(t *testing.T) {
	const load = "func (t T) Load() int { return 1 }\n"
	for name, tc := range map[string]struct{ dir, clause, goFile string }{
		"another program's":     {".", "package main\n", "package main\n\n" + load},
		"for a later Go":        {"lib", "package lib\n", "//go:build go1.99\n\npackage lib\n\n" + load},
		"unlisted in the build": {"lib", "package lib\n", "package lib\n\n" + load},
	} {
		t.Run(name, func(t *testing.T) {
			files, galaFile := samePackageModule(tc.dir, tc.goFile, tc.clause+"\nstruct T(N int)\n\nfunc (t T) Load() int = t.N\n")
			_, err := transpileInModule(t, files, galaFile)
			require.NoError(t, err)
		})
	}
}

// strconvImport is the import body needs when it calls strconv.
func strconvImport(body string) string {
	if strings.Contains(body, "strconv.") {
		return "\nimport \"strconv\"\n"
	}
	return ""
}

// qualify writes qualifier for the Q before each of the package's names in body.
func qualify(body, qualifier string) string {
	return regexp.MustCompile(`\bQ([A-Z])`).ReplaceAllString(body, qualifier+"$1")
}
