package transformer_test

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPackageNamedLocalIsLikeAnyOther: a call on a local named like an imported
// package gives the Go, or the error, it gives on a local of another name. The
// two names are equally long, so that the positions in the errors agree.
func TestPackageNamedLocalIsLikeAnyOther(t *testing.T) {
	const head = `package main

import (
    "errors"
    "flag"
    "time"
    . "martianoff/gala/collection_immutable"
)

struct Counter(var N int, Name string)

func (c Counter) Each(f func(int) int) int = f(c.N)

func (c Counter) Run(f func(int)) = f(c.N)

func (c Counter) Plus(a int, b int = 2, d int = a + b) int = c.N + a + b + d

func (c Counter) As[U any](f func(int) U) U = f(c.N)

func (c Counter) Lazy(f func() int) int = f()

func (c Counter) All(xs ...int) int = xs.Size()

func (c Counter) Date() int = c.N

func (c Counter) Now(f func(string) string) string = f(c.Name)

func (c *Counter) Inc() {
    c.N = c.N + 1
}

func (c *Counter) Add(n int) int {
    c.N = c.N + n
    c.N
}

func (c Counter) Close() error = errors.New("no")

struct Ops(Call func(int) int, Stop func() error)

struct Pair[A any, B any](First A, Second B)

func (p Pair[A, B]) Swap() Pair[B, A] = Pair(p.Second, p.First)

func (p Pair[A, B]) With[C any](c C, f func(A, C) B) B = f(p.First, c)

sealed type Shape {
    case Circle(R int)
    case Square(S int)
}

func (s Shape) Scale(n int, f func(int) int = (x) => x + 1) int = f(n)

type Doer interface {
    Do(f func(int) int) int
}

opaque type Id string

func (i Id) Show(f func(string) string) string = f("x")

func outside() = Println(time.Now().IsZero(), errors.New("x"), flag.NArg(), ArrayOf(1))

func run(ctr Counter, ptr *Counter, pair Pair[int, string], opt Option[int], arr Array[int], str string, ops Ops, doer Doer, fs *flag.FlagSet, id Id) {
    DECL
    BODY
}

func main() {}
`
	forms := []struct{ name, decl, body string }{
		{"lambda", "val NAME = ctr", "Println(NAME.Each((x) => x + 1))"},
		{"lambda, package has the name", "val NAME = ctr", "Println(NAME.Now((s) => s + \"!\"))"},
		{"placeholder", "val NAME = ctr", "Println(NAME.Each(_ + 1))"},
		{"void lambda", "val NAME = ctr", "NAME.Run((x) => Println(x))"},
		{"void lambda drops an error", "val NAME = ctr", "NAME.Run((x) => ctr.Close())"},
		{"defaults", "val NAME = ctr", "Println(NAME.Plus(1))"},
		{"named arguments", "val NAME = ctr", "Println(NAME.Plus(b = 1, a = 2))"},
		{"generic method", "val NAME = ctr", "Println(NAME.As((x) => s\"$x\"))"},
		{"by name", "val NAME = ctr", "Println(NAME.Lazy(1 + 2))"},
		{"variadic", "val NAME = ctr", "Println(NAME.All(1, 2))"},
		{"variadic spread", "val NAME = ctr", "Println(NAME.All(arr...))"},
		{"no arguments", "val NAME = ctr", "Println(NAME.Date())"},
		{"pointer method on val", "val NAME = ctr", "NAME.Inc()\n    Println(NAME.N)"},
		{"pointer method on var", "var NAME = ctr", "NAME.Inc()\n    Println(NAME.N)"},
		{"pointer method with argument on val", "val NAME = ctr", "Println(NAME.Add(2), NAME.N)"},
		{"pointer method with argument on var", "var NAME = ctr", "Println(NAME.Add(2), NAME.N)"},
		{"through a pointer", "val NAME = ptr", "NAME.Inc()\n    Println(NAME.Add(1))"},
		{"copy", "val NAME = ctr", "Println(NAME.Copy(N = 3))"},
		{"copy, no override", "val NAME = ctr", "Println(NAME.Copy())"},
		{"equality", "val NAME = ctr", "Println(NAME == ctr, NAME.Equal(ctr))"},
		{"var field write", "var NAME = ctr", "NAME.N = 4\n    Println(NAME)"},
		{"generic struct", "val NAME = pair", "Println(NAME.Swap())"},
		{"generic struct, generic method", "val NAME = pair", "Println(NAME.With(1, (a, c) => s\"$a$c\"))"},
		{"option map", "val NAME = opt", "Println(NAME.Map((x) => x + 1))"},
		{"option fold", "val NAME = opt", "Println(NAME.Fold(() => 0, (x) => x + 1))"},
		{"option getOrElse", "val NAME = opt", "Println(NAME.GetOrElse(0))"},
		{"array map", "val NAME = arr", "Println(NAME.Map((x) => s\"$x\").MkString(\",\"))"},
		{"array foldLeft", "val NAME = arr", "Println(NAME.FoldLeft(0, (acc, x) => acc + x))"},
		{"array get", "val NAME = arr", "Println(NAME.Get(0), NAME.Size())"},
		{"string size", "val NAME = str", "Println(NAME.Size(), NAME.ByteSize())"},
		{"sealed", "val NAME Shape = Circle(1)", "Println(NAME.Scale(1), NAME.IsCircle())"},
		{"function field", "val NAME = ops", "Println(NAME.Call(1))"},
		{"interface", "val NAME = doer", "Println(NAME.Do((x) => x + 1))"},
		{"Go method", "val NAME = fs", "NAME.VisitAll((f) => Println(f.Name))"},
		{"Go method, plain", "val NAME = fs", "Println(NAME.NArg(), NAME.Arg(0))"},
		{"opaque", "val NAME = id", "Println(NAME.Show((s) => s + \"!\"))"},
		{"method value", "val NAME = ctr", "val m = NAME.Date\n    Println(m())"},
		{"passed method value", "val NAME = ctr", "Println(arr.Map(NAME.Each))"},
		{"unknown method", "val NAME = ctr", "NAME.Nope(1)"},
		{"wrong argument type", "val NAME = ctr", "Println(NAME.Plus(\"x\"))"},
		{"missing argument", "val NAME = ctr", "Println(NAME.Each())"},
		{"apply", "val NAME = (x int) => x + 1", "Println(NAME(1))"},
		{"statement drops an error", "val NAME = ctr", "NAME.Close()"},
		{"try", "val NAME = ctr", "Println(Try(() => NAME.Close()).IsFailure())"},
		{"typed void lambda drops an error", "val NAME = ctr", "NAME.Run((x int) => ctr.Close())"},
		{"typed lambda", "val NAME = ctr", "Println(NAME.Each((x int) => x + 1))"},
		{"Go predicate", "val NAME Shape = Circle(1)", "Println(NAME.IsCircle())"},
		{"GALA predicate", "val NAME Shape = Circle(1)", "Println(NAME.isCircle())"},
		{"all arguments", "val NAME = ctr", "Println(NAME.Plus(1, 2, 3))"},
		{"function argument", "val NAME = ctr", "Println(NAME.Each(NAME.All))"},
		{"lazy lambda", "val NAME = ctr", "Println(NAME.Lazy(() => 1))"},
		{"constant too large", "val NAME = ctr", "Println(NAME.Plus(1, 2, 3.0))"},
		{"nil argument", "val NAME = ctr", "Println(NAME.Each(nil) == 0)"},
		{"field", "val NAME = ctr", "Println(NAME.N, NAME.Name)"},
		{"Go String", "val NAME = ctr", "Println(s\"$NAME ${NAME.N}\")"},
		{"index", "val NAME = arr", "Println(NAME[0])"},
		{"chained", "val NAME = arr", "Println(NAME.Filter((x int) => x > 0).Map((x) => x + 1).Size())"},
		{"match", "val NAME = opt", "Println(NAME match {\n    case Some(x) => x\n    case None() => 0\n    })"},
	}

	hidden, plain := regexp.MustCompile(`\btime\b`), regexp.MustCompile(`\btick\b`)
	lower := func(decl, body, name string, named *regexp.Regexp) (string, error) {
		src := strings.NewReplacer("DECL", decl, "BODY", body).Replace(head)
		out, err := newTranspiler().Transpile(strings.ReplaceAll(src, "NAME", name), "")
		if err != nil {
			return "", errors.New(named.ReplaceAllString(err.Error(), "LOCAL"))
		}
		_, run, _ := strings.Cut(out, "func run(")
		run, _, _ = strings.Cut(run, "func main(")
		require.NotEmpty(t, run)
		return named.ReplaceAllString(run, "LOCAL"), nil
	}
	for _, f := range forms {
		t.Run(f.name, func(t *testing.T) {
			want, wantErr := lower(f.decl, f.body, "tick", plain)
			got, err := lower(f.decl, f.body, "time", hidden)
			assert.Equal(t, wantErr, err)
			assert.Equal(t, want, got)
		})
	}
}
