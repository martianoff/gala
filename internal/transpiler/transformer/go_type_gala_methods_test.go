package transformer_test

import (
	"regexp"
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

func MakePlain() Plain { return Plain{N: 1} }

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

type Pred[T any] func(T) bool

type Orer[T any] struct{ V T }

func MakeOrer() Orer[int] { return Orer[int]{} }

type Phantom[_, _ any] struct{}

func MakePhantom() Phantom[int, string] { return Phantom[int, string]{} }

func MakeBox() Box[int] { return Box[int]{V: 1} }

func (b Box[T]) seal() {}

func (b Box[T]) Probe(t *testing.T) {}

type Aliased struct{ N int }

func (a Aliased) Load() int { return a.N }

func MakeAliased() Aliased { return Aliased{N: 1} }

type Q = Aliased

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

func (h Holder) Own() int = 3

func (b Box[U]) Twice(f func(U) U) U = f(f(b.V))

func (l Level) Down() Level = l - 1

func (n Names) Count() int = n.Size()

func (b Bag[T]) Each(f func(T)) {
    for _, x := range b {
        f(x)
    }
}

func (p Pred[T]) Not(x T) bool = !p(x)

func (a Aliased) Own() int = a.N

func (q Q) ViaGoAlias() int = q.N

type GalaPlain Plain

func (p GalaPlain) Sum() int = p.N

func (s Seq) Len() int = s.A

func (p Phantom[A, B]) First(a A, b B) A = a

func (b Box[T]) Check(f func(*testing.T)) int = 1

func (o Orer[U]) Or[T any](d Option[T] = None[T]()) Option[T] = d

type Sealed interface {
    seal()
}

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

type Nexter[T any, C any] interface {
    Next(f func(T) T) C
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

func quack(q Quacks) int = q.Quack()

func bump(b Bumps) = b.Bump()

func advance[T any, C Nexter[T, C]](c C, f func(T) T) C = c.Next(f)
`

// TestGoTypeWithGalaMethods covers a type declared in Go that its package gives
// methods in GALA, used in that package and from another: it has its Go fields
// and methods, is constructed as any Go type is, and what it lacks is still an
// error.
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
		{"a Go method for a constraint", `func f() int = advance(QMakePlain(), (n) => n + 1).N`, ""},
		{"a method with several results", `func f() Try[int] = QMakePlain().Load().Map((n) => n + QMakePlain().Extra())`, ""},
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
		{"a generic function type", `func f() bool = QPred[int]((x) => x > 1).Not(2)`, ""},
		{"a method given through a Go alias", `func f() int = QMakeAliased().ViaGoAlias() + QMakeAliased().Own()`, ""},
		{"an interface method given through a GALA alias", `func f() int = sum(QMakePlain())`, ""},
		{"a type named like a std type", `func f() int = QSeq(A = 1).Len() + QSeq().Len()`, ""},
		{"a type of another package named like the type parameter", `func f() int = QMakeBox().Check((t) => t.Log("x"))`, ""},
		{"a default naming a method's own type parameter", `func f() Option[string] = QMakeOrer().Or[string]()`, ""},
		{"blank type parameters", `func f() int = QMakePhantom().First(1, "x")`, ""},
		{"an unexported Go method for an interface", `func f() QSealed = QMakeBox()`, ""},
		{"a field of a GALA struct", `func f() int = QWrap(QMakePlain(), "a").P.N`, ""},

		{"an unknown field", `func f() int = QPlain(Zed = 1).N`, "GALA-E0045"},
		{"an unknown method", `func f() int = QMakePlain().Extr()`, "did you mean `Extra`?"},
		// In its own package the value has a Go type, whose missing methods
		// are left to Go.
		{"a missing interface method", `func f() int = quack(QMakePlain())`, "it has no method Quack"},
		{"a pointer method for an interface", `func f() = bump(QMakePlain())`, "method Bump has a pointer receiver"},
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
		t.Run(tc.name+", imported", func(t *testing.T) {
			files, _ := samePackageModule("lib", goTypesWithGalaMethods, "package lib\n"+galaMethodsOnGoTypes)
			files["main.gala"] = "package main\n\nimport \"example.com/sibs/lib\"\n" + strconvImport(tc.body) + goTypeInterfaces + "\n" + qualify(tc.body, "lib.") + "\n"
			check(t, files, "main.gala")
		})
		if strings.Contains(tc.want, "method Quack") || strings.Contains(tc.want, "method Bump") {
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
		"package main\n\ntype Plain struct{ N int }\n\nfunc (p Plain) Load() int { return p.N }\n\ntype Names []string\n\ntype Level int\n",
		`package main

func (p Plain) Extra() int = p.N + 1

func (n Names) Count() int = n.Size()

func (l Level) Down() Level = l - 1

func main() {
    val n = Names()
    Println(Plain(N = 1).Extra(), Plain().Load(), n.Count(), Level(2).Down())
}
`)
	out, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err)
	assert.Contains(t, out, "Plain{N: 1}")
	assert.Contains(t, out, "Names{}")
}

// TestUnrelatedProgramsSharingADirectory covers a main package whose directory
// holds a .go file of another program declaring the same method: without the
// package's files given, it is not taken for this program's (no GALA-E0012).
func TestUnrelatedProgramsSharingADirectory(t *testing.T) {
	files, galaFile := samePackageModule(".",
		"package main\n\ntype other struct{}\n\nfunc (t T) Load() int { return 1 }\n",
		"package main\n\nstruct T(N int)\n\nfunc (t T) Load() int = t.N\n\nfunc main() {\n    Println(T(2).Load())\n}\n")
	_, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err)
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

// TestMethodDeclaredInGoAndGala covers a method both languages declare on one
// type, which Go would reject in the generated code: GALA-E0012 at the GALA
// one, wherever the type is declared. A GALA method may shadow a promoted one,
// and one with type parameters, lowered to a function, does not clash.
func TestMethodDeclaredInGoAndGala(t *testing.T) {
	for name, src := range map[string][2]string{
		"a Go struct":        {"type T struct{ N int }\n\nfunc (t T) Load() int { return t.N }\n", ""},
		"a GALA struct":      {"func (t T) Load() int { return 1 }\n", "struct T(N int)\n\n"},
		"a pointer receiver": {"type T struct{ N int }\n\nfunc (t *T) Load() int { return t.N }\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			files, galaFile := samePackageModule("lib", "package lib\n\n"+src[0], "package lib\n\n"+src[1]+"func (t T) Load() int = 2\n")
			_, err := transpileInModule(t, files, galaFile)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "GALA-E0012")
			assert.Contains(t, err.Error(), `method "Load" on type "T" in package "lib" redefined`)
			assert.Contains(t, err.Error(), "sibling.go:")
		})
	}

	files, galaFile := samePackageModule("lib",
		"package lib\n\ntype Inner struct{}\n\nfunc (Inner) Load() int { return 1 }\n\ntype T struct{ Inner }\n",
		"package lib\n\nfunc (t T) Load() int = 2\n\nfunc read(t T) int = t.Load()\n")
	_, err := transpileInModule(t, files, galaFile)
	require.NoError(t, err, "a GALA method shadows one promoted in Go")

	files, galaFile = samePackageModule("lib",
		"package lib\n\ntype T struct{ N int }\n\nfunc (t T) Map(f func(int) int) int { return f(t.N) }\n",
		"package lib\n\nfunc (t T) Map[U any](f func(int) U) U = f(t.N)\n")
	_, err = transpileInModule(t, files, galaFile)
	require.NoError(t, err, "a GALA method lowered to a function")
}
