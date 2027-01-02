package transformer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDefaultReadsPlainPackageNames pins that another package's default reads
// its own package's Go-declared names (#1946) and embed vals (#1967), named or
// dot-imported, whatever the caller declares under them.
func TestDefaultReadsPlainPackageNames(t *testing.T) {
	const lib = `package lib

import . "example.com/def/third"

embed val Text = "t.txt"

val Base = 3

func Run(n int = Max) int = n

func Sum(n int = Min + Lim()) int = n

func Size(n int = Name.Size() + Text.Size()) int = n

func Same(s string = Text) string = s

func Far(s string = Third) string = s

func Plain(n int = Base) int = n

func Nested(n int = Run() + Plain()) int = n

func Own(f func(int) int = (Max) => Max + 1) int = f(1)

struct Box[T any](V T, O Option[T] = None[T]())
`
	const goSide = `package lib

var Max = 5

var Name = "name"

const Min = 2

func Lim() int { return 9 }

type T struct{ N int }
`
	const named = `import "example.com/def/lib"

%DECLS

func main() = Println(lib.Run(), lib.Sum(), lib.Size(), lib.Same(), lib.Far(), lib.Nested(), lib.Own(), lib.Box("v").O)`
	wantNamed := []string{
		"lib.Run(lib.Max)", "lib.Sum(lib.Min + lib.Lim())",
		"lib.Size(utf8.RuneCountInString(lib.Name) + utf8.RuneCountInString(lib.Text))",
		"lib.Same(lib.Text)", "lib.Far(third.Third)", "lib.Run(lib.Max) + lib.Plain(lib.Base.Get())", "return Max + 1", "std.None[string]{}",
	}
	tests := []struct {
		name, main string
		want       []string
	}{
		{"no such name in the caller", named, wantNamed},
		{"vars of the names", "var Max = 100\n\nvar Min = 1\n\nvar Name = \"n\"\n\nvar Text = \"t\"\n\nvar Third = \"x\"", wantNamed},
		{"vals of the names", "val Max = 1.5\n\nval Min = \"m\"\n\nval Lim = 1\n\nval Name = 2\n\nval Text = 7", wantNamed},
		{"functions of the names", "func Max() int = 1\n\nfunc Lim(s string) string = s\n\nfunc Text() int = 2", wantNamed},
		{"a dot import", `import . "example.com/def/lib"

func main() = Println(Run(), Sum(), Same(), Far())`,
			[]string{"Run(Max)", "Sum(Min + Lim())", "Same(Text)", "Far(third.Third)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			main := tt.main
			if main == named {
				main = strings.Replace(named, "%DECLS", "", 1)
			} else if !strings.HasPrefix(main, "import") {
				main = strings.Replace(named, "%DECLS", main, 1)
			}
			got, err := transpileInModule(t, map[string]string{
				"go.mod":           "module example.com/def\n\ngo 1.25\n",
				"gala.mod":         "module example.com/def\n",
				"third/third.gala": "package third\n\nembed val Third = \"f.txt\"\n",
				"third/f.txt":      "far",
				"lib/lib.gala":     lib,
				"lib/names.go":     goSide,
				"lib/t.txt":        "hey",
				"main.gala":        "package main\n\n" + main + "\n",
			}, "main.gala")
			require.NoError(t, err)
			for _, w := range tt.want {
				assert.Contains(t, got, w)
			}
		})
	}
}

// TestDefaultKeepsUseSiteNames pins what a library's default must not take for
// its .go file's names: the caller's own types that reach the lowered default
// through its type arguments, and an untyped constant's default type.
func TestDefaultKeepsUseSiteNames(t *testing.T) {
	const lib = `package lib

import "example.com/def/third"
import . "martianoff/gala/concurrent"

embed val hidden = "t.txt"

func Hold[A any](v A, o Option[A] = Some(v)) Option[A] = o

func App[A any](v A, f func(A) A = (x) => x) A = f(v)

func Tell[A any](v A, f func(A) string = (x) => s"User is $x") string = f(v)

func Scaled(x float64 = Two * 1.5) float64 = x

func Later(f Future[int] = Future(() => Two + 1)) Future[int] = f

func Hit(n int = Some(3) match {
    case Some(Two) => 1
    case _ => 0
}) int = n

func HitVar(n int = Some(4) match {
    case Some(Item) => 1
    case _ => 0
}) int = n

func Lift(o Option[int] = Some(Lim()).Map((x) => x + 1)) Option[int] = o

func Secret(s string = hidden) string = s

func Plain[A any](v A, f func(A) string = (x) => "no $User") string = f(v)

func Member[A any](v A, f func(A) string = (x) => s"${Def.User} $$User ${"User"} $x") string = f(v)

func Both[A any, B any](v A, w B, f func(A) Option[A] = (x) => Some(x)) Option[A] = f(v)

func MadeUser() User = MkUser()

func Points() third.P = third.P(1)

func HoldP[A any](v A, o Option[A] = Some(v), f func(A) A = (x) => x) Option[A] = o

struct Token(Text string)

func First(t Option[Token] = Some(Token("eof"))) Option[Token] = t
`
	const goSide = `package lib

type User struct{ N int }

type user struct{ N int }

type lib struct{ pos int }

func (l *lib) next() int { return l.pos }

func MkUser() User { return User{1} }

var Def = struct{ User string }{"u"}

var Item = 3

const Two = 2

func Lim() int { return 9 }
`
	tests := []struct {
		name, main, goMain string
		want               []string
		err                string
	}{
		{name: "the caller's type", main: `import "example.com/def/lib"

struct User(Name string)

struct Item(Name string)

struct user(Name string)

func main() = Println(lib.Hold(User("a")), lib.Hold(Item("b")), lib.Hold(user("c")), lib.App(User("d")), lib.Tell(User("e")))`,
			want: []string{"std.Some[User]{}", "std.Some[Item]{}", "std.Some[user]{}", "func(x User) User", "func(x User) string"}},
		{name: "the caller's type, dot-imported", main: `import . "example.com/def/lib"

struct user(Name string)

func main() = Println(Hold(user("c")), App(user("d")))`, want: []string{"std.Some[user]{}", "func(x user) user"}},
		{name: "the caller's type parameter", main: `import "example.com/def/lib"

func wrap[User any](v User) Option[User] = lib.Hold(v)

func main() = Println(wrap("a"))`, want: []string{"std.Some[User]{}"}},
		{name: "the caller's type and the library's", main: `import "example.com/def/lib"

struct User(Name string)

func main() = Println(lib.Both(User("a"), lib.MadeUser()), lib.Both(lib.MadeUser(), User("b")))`,
			want: []string{"func(x User) std.Option[User]", "func(x lib.User) std.Option[lib.User]"}},
		{name: "a name in a string or of a member", main: `import "example.com/def/lib"

struct User(Name string)

func main() = Println(lib.Plain(User("a")), lib.Member(User("b")))`,
			want: []string{"func(x User) string {", "lib.Def.User"}},
		{name: "a package named like a Go type of the library", main: `import "example.com/def/lib"
import "example.com/def/third"

func main() = Println(lib.First(), lib.HoldP(third.P(2)))`, want: []string{"std.Some[lib.Token]{}", "std.Some[third.P]{}"}},
		{name: "a type of a package the caller does not import", main: `import "example.com/def/other"

func main() = Println(other.Hold(other.Point()))`, want: []string{"std.Some[third.P]{}"}},
		{name: "an untyped constant", main: `import . "example.com/def/lib"

func main() = Println(Scaled())`, want: []string{"Scaled(Two * 1.5)"}},
		{name: "an untyped constant, named import", main: `import "example.com/def/lib"

func main() = Println(lib.Scaled())`, want: []string{"lib.Scaled(lib.Two * 1.5)"}},
		{name: "an untyped constant in a lambda", main: `import . "example.com/def/lib"

func main() = Println(Later().Await())`, want: []string{"return Two + 1"}},
		{name: "a pattern that compares with the library's name", main: `import "example.com/def/lib"

var Two = "mine"

func main() = Println(lib.Hit(), lib.HitVar(), Two)`, want: []string{"== lib.Two", "== lib.Item"}},
		{name: "a variable of the caller's .go file", goMain: "package main\n\nvar Lim = func() string { return \"x\" }\n", main: `import "example.com/def/lib"

func main() = Println(lib.Lift())`, want: []string{"func(x int) int"}},
		{name: "an unexported embed val", main: `import "example.com/def/lib"

var hidden = "mine"

func main() = Println(lib.Secret())`, err: `refers to "hidden", which is unexported in package "lib"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{
				"go.mod":           "module example.com/def\n\ngo 1.25\n",
				"gala.mod":         "module example.com/def\n",
				"lib/lib.gala":     lib,
				"lib/names.go":     goSide,
				"lib/t.txt":        "hey",
				"third/third.gala": "package third\n\nstruct P(N int)\n",
				"other/other.gala": `package other

import . "example.com/def/third"

func Point() P = P(3)

func Hold[A any](v A, o Option[A] = Some(v)) Option[A] = o
`,
				"main.gala": "package main\n\n" + tt.main + "\n",
			}
			if tt.goMain != "" {
				files["own.go"] = tt.goMain
			}
			got, err := transpileInModule(t, files, "main.gala")
			if tt.err != "" {
				require.ErrorContains(t, err, tt.err)
				return
			}
			require.NoError(t, err)
			for _, w := range tt.want {
				assert.Contains(t, got, w)
			}
		})
	}
}

// TestPlainNamesBesideRespelledTypeArgs pins that a library's .go names and
// embed vals are read as the library's in a default whose type arguments reuse
// the declaration's type parameter names (#1979), and in the default of a GALA
// method of a generic Go type (#1956).
func TestPlainNamesBesideRespelledTypeArgs(t *testing.T) {
	files := map[string]string{
		"go.mod":   "module example.com/def\n\ngo 1.25\n",
		"gala.mod": "module example.com/def\n",
		"lib/lib.gala": `package lib

embed val Text = "t.txt"

struct Pair[A any, B any](L A, R B)

func (p Pair[A, B]) Swap() Pair[B, A] = Pair(p.R, p.L)

func (p Pair[A, B]) Or(l Option[A] = Some(p.L), n int = Max + Text.Size()) string = s"$l $n"

func Show[A any, B any](a A, b B, f func(A, B) string = (x, y) => s"$x $y $Max $Text") string = f(a, b)

func (b Box[E]) Get(o Option[E] = Some(b.V), n int = Max) string = s"${o} $n"

func (b Box[E]) Map(f func(E) string = (x) => s"$x $Text") string = f(b.V)
`,
		"lib/names.go": `package lib

var Max = 5

type Box[T any] struct{ V T }

func MakeBox[T any](v T) Box[T] { return Box[T]{V: v} }

type A struct{ N int }

type User struct{ N int }
`,
		"lib/t.txt": "hey",
		"main.gala": `package main

import "example.com/def/lib"

struct User(Name string)

var Max = 100

val Text = "mine"

func flip[A any, B any](a A, b B) string = s"${lib.Pair(b, a).Or()} ${lib.Pair(a, b).Swap().Or()} ${lib.Show(b, a)}"

func boxed[E any](e E) string = s"${lib.MakeBox(Some(e)).Get()} ${lib.MakeBox(e).Map()}"

func main() {
    Println(flip("a", 1), boxed(User("u")))
    Println(lib.MakeBox(User("v")).Get(), lib.MakeBox(User("w")).Map(), lib.Show(User("x"), 2))
}
`,
	}
	got, err := transpileInModule(t, files, "main.gala")
	require.NoError(t, err)
	for _, want := range []string{
		"std.Some[B]{}", "std.Some[User]{}", "std.Some[std.Option[E]]{}",
		"lib.Max + utf8.RuneCountInString(lib.Text)", "func(x B, y A) string", "func(x User, y int) string", "func(x User) string", "func(x E) string",
	} {
		assert.Contains(t, got, want)
	}
	assert.NotContains(t, got, "lib.User")
	assert.NotContains(t, got, "lib.A]")
}

// TestPlainNamesLeaveTheRestAlone pins defaults that reading a library's .go
// names and embed vals as the library's must not break: for a caller that
// dot-imports the library, a lambda that crosses a concurrency boundary and a
// value of an unexported type; and a name that only looks like an unexported
// embed val.
func TestPlainNamesLeaveTheRestAlone(t *testing.T) {
	files := map[string]string{
		"go.mod":   "module example.com/def\n\ngo 1.25\n",
		"gala.mod": "module example.com/def\n",
		"lib/lib.gala": `package lib

import . "martianoff/gala/concurrent"

embed val text = "t.txt"

embed val banner = "t.txt"

func Raw() string = text + banner

func Logged(d Future[int] = Future(() => {
    Log.Println("hi")
    1
})) int = d.Await().Get()

func Ready(ok bool = Try(() => NewClient()).IsSuccess()) bool = ok

func Shown(s string = s"${Try(() => Hidden)}") string = s

func Mapped(s string = s"${Some(1).Map((x) => Hidden)}") string = s

func Generic(s string = s"${Try(() => MakeBox(4).V)}") string = s

func Listed(s string = s"${Try(() => Hiddens)} ${Try(() => Lvl)} ${Try(() => Anon)}") string = s

func Table(d Future[int] = Future(() => Ages["a"] + Nums[1] + Inc(1) + *Ptr)) int = d.Await().Get()

func Failed(d Future[string] = Future(() => Err.Error())) string = d.Await().Get()

func ByName(d Future[int] = Future(Conf.N)) int = d.Await().Get()

func run(f Sendable[func() int]) int = f()

func Run(f Sendable[func() int] = () => Ages["a"]) int = run(f)

struct Job(D Future[int] = Future(() => Nums[0]))

func (j Job) Again(d Future[int] = Future(() => Nums[2])) int = d.Await().Get()

func Opt[text any](v text, o Option[text] = Some[text](v)) string = s"$o"

struct Held[text any](V text, O Option[text] = None[text]())

func Hold[A any](text A) Option[A] = Some(text)

func Label[A any](v A, o Option[A] = Hold(text = v).Map((x) => x)) string = s"$o"

func Keep[A any](v A, f func(A) Option[A] = (x) => {
    // no banner here
    Some(x)
}) string = s"${f(v)}"
`,
		"lib/names.go": `package lib

import (
	"errors"
	"log"
	"os"
)

var Log = log.New(os.Stdout, "", 0)

type client struct{ N int }

func NewClient() *client { return &client{9} }

var Hidden = client{8}

var Hiddens = []client{{1}}

type level int

var Lvl level = 2

var Anon = struct{ n int }{3}

type box[T any] struct{ V T }

func MakeBox[T any](v T) box[T] { return box[T]{V: v} }

var Ages = map[string]int{"a": 1}

var Nums = []int{1, 2, 3}

var Inc = func(n int) int { return n + 1 }

var Ptr = &Nums[0]

var Err = errors.New("no")

type conf struct{ N int }

var Conf = &conf{5}
`,
		"lib/t.txt": "emb",
	}
	for name, main := range map[string]string{
		"a dot import": `import . "example.com/def/lib"

func main() {
    Println(Logged(), Ready(), Shown(), Opt(1), Held("a").O)
    Println(Mapped(), Generic(), Listed(), Table(), Failed(), ByName(), Run(), Job().D.Await(), Job().Again())
}`,
		"a named import": `import "example.com/def/lib"

var Log = "mine"

struct banner(S string)

struct text(S string)

func main() {
    Println(lib.Logged(), lib.Opt(1), lib.Held("a").O, lib.Keep(banner("a")), lib.Label(text("b")), Log)
    Println(lib.Table(), lib.Failed(), lib.ByName(), lib.Run(), lib.Job().D.Await(), lib.Job().Again())
}`,
	} {
		t.Run(name, func(t *testing.T) {
			files["main.gala"] = "package main\n\n" + main + "\n"
			_, err := transpileInModule(t, files, "main.gala")
			require.NoError(t, err)
		})
	}
}

// TestPlainNamesAsMapKeys pins that the keys of a map literal in a library's
// default are the library's names too (#2000).
func TestPlainNamesAsMapKeys(t *testing.T) {
	got, err := transpileInModule(t, map[string]string{
		"go.mod":   "module example.com/def\n\ngo 1.25\n",
		"gala.mod": "module example.com/def\n",
		"lib/lib.gala": `package lib

import "net/url"

embed val Mark = "t.txt"

func Query(k string, m url.Values = url.Values{k: Words, Key: Words, Mark: Words}) string = k + m.Encode()
`,
		"lib/names.go": "package lib\n\nvar Key = \"key\"\n\nvar Words = []string{\"w\"}\n",
		"lib/t.txt":    "mark",
		"main.gala": `package main

import "example.com/def/lib"

var Key = "mine"

var Mark = "my mark"

func main() = Println(lib.Query("id"), Key, Mark)
`,
	}, "main.gala")
	require.NoError(t, err)
	assert.Contains(t, got, "lib.Key: lib.Words")
	assert.Contains(t, got, "lib.Mark: lib.Words")
}

// TestNestedDefaultEmbedVal pins that a default which calls for a default of a
// package its own file dot-imports reads that package's embed val, whatever
// the caller declares under the name.
func TestNestedDefaultEmbedVal(t *testing.T) {
	got, err := transpileInModule(t, map[string]string{
		"go.mod":      "module example.com/def\n\ngo 1.25\n",
		"gala.mod":    "module example.com/def\n",
		"third/t.txt": "right",
		"third/third.gala": `package third

embed val Text = "t.txt"

func Fe(s string = Text) string = s
`,
		"lib/lib.gala": `package lib

import . "example.com/def/third"

func F(s string = Fe()) string = s

func G(s string = Text) string = s

func H(s string = G() + Fe()) string = s
`,
		"main.gala": `package main

import "example.com/def/lib"

var Text = "mine"

func main() = Println(lib.F(), lib.G(), lib.H(), Text)
`,
	}, "main.gala")
	require.NoError(t, err)
	assert.Contains(t, got, "lib.F(third.Fe(third.Text))")
	assert.Contains(t, got, "lib.G(third.Text)")
	assert.Contains(t, got, "lib.H(lib.G(third.Text) + third.Fe(third.Text))")
}

// TestPlainNamesBesidePackageNamedLocal pins a library's default that reads
// the library's .go names through a local named like a Go package.
func TestPlainNamesBesidePackageNamedLocal(t *testing.T) {
	got, err := transpileInModule(t, map[string]string{
		"go.mod":   "module example.com/def\n\ngo 1.25\n",
		"gala.mod": "module example.com/def\n",
		"lib/lib.gala": `package lib

func Use(f func(int) int = (n) => {
    val strings = Pool
    strings.Count() + n + Max
}) int = f(1)
`,
		"lib/names.go": `package lib

type Tool struct{ Count func() int }

var Pool = Tool{Count: func() int { return 4 }}

var Max = 5
`,
		"main.gala": `package main

import (
    "strings"

    "example.com/def/lib"
)

var Max = "mine"

var Pool = "mine too"

func main() = Println(lib.Use(), strings.ToUpper(Max), Pool)
`,
	}, "main.gala")
	require.NoError(t, err)
	assert.Contains(t, got, "= lib.Pool")
	assert.Contains(t, got, "+ lib.Max")
}
