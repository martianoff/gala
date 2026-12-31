package nativewalk

import (
	"fmt"
	"maps"
	"slices"
	"testing"

	"martianoff/gala/internal/parser"
	"martianoff/gala/internal/parser/native"
	"martianoff/gala/internal/testcorpus"
	"martianoff/gala/internal/transpiler/scopewalk"
)

// recorder writes down everything a walk reports, in order: each reference
// with its site and use, and each call of the EnterFunctionScope hook.
type recorder struct{ events []string }

var (
	_ scopewalk.Visitor = (*recorder)(nil)
	_ scopewalk.Visitor = discard{}
)

func (r *recorder) Reference(name string, at scopewalk.Site, use scopewalk.Use) {
	// Path and Whole, as the golden holds them; TestCalledNames covers Called.
	r.events = append(r.events, fmt.Sprintf("%s at %d:%d %q {Path:%s Whole:%t}", name, at.Line, at.Column, at.Text, use.Path, use.Whole))
}

// optionSet is one set of options the walks run under, and its hook.
type optionSet struct {
	opts  scopewalk.Options
	enter EnterFunctionScope
}

// optionSets are the option sets the walks run under: the capture analysis's,
// the undefined-symbol check's, and the blunt pattern binding. The hook
// records its call to r and binds the receiver's identifiers, as the
// analyzer's does, so a hook handed the wrong declaration changes what
// follows.
func optionSets(r *recorder) []optionSet {
	enter := func(w *scopewalk.Walker, fn native.FunctionDeclarationNode) {
		start := fn.Start()
		r.enter(parser.NativeText(fn.Identifier().GalaNodeRef), int(start.Line), int(start.Column))
		BindIdentifiersIn(w, fn.Receiver().GalaNodeRef)
	}
	return []optionSet{
		{opts: scopewalk.Options{ParseInterpolations: true}},
		{opts: scopewalk.Options{
			ParseInterpolations:            true,
			RequireCleanInterpolationParse: true,
			SkipCompositeLiteralKeys:       true,
			SkipTypedPatternArgument:       true,
		}, enter: enter},
		{opts: scopewalk.Options{BindWholePattern: true}, enter: enter},
	}
}

// enter records a call of the hook, on the function named name at line:col.
func (r *recorder) enter(name string, line, col int) {
	r.events = append(r.events, fmt.Sprintf("enter %s at %d:%d", name, line, col))
}

// walkInputs exercise what positions are counted over (non-ASCII text before
// a name, CRLF line ends) and the walk's less common forms. The CRLF input is
// spelled out: a raw string cannot hold its carriage returns.
var walkInputs = []string{
	`package main

func f(p int) string {
    val s = "héllo ✓ 日本"; val t = s"ü${p + q}ö$r"
    return s + t + u
}
`,
	"package main\r\n\r\nfunc f(p int) int {\r\n    for k = range lookup(\":=\") { Println(k) }\r\n    for i, v := range xs { Println(i + v) }\r\n    return p match {\r\n        case Some(x: int) if x > lim => x\r\n        case Pair(a, b...) => a\r\n        case _ => g(name = p, h...)\r\n    }\r\n}\r\n",
	`package main

func (b *Box[T]) m(x T = dflt) T = T{Field: x, Other: y}.v.w(z)

val h = { case n => n + k }

struct Point(x int = origin, y int = x)
`,
}

// calledNames records, for each name referenced, whether each use calls it.
type calledNames map[string][]bool

var _ scopewalk.Visitor = calledNames(nil)

func (c calledNames) Reference(name string, _ scopewalk.Site, use scopewalk.Use) {
	c[name] = append(c[name], use.Called)
}

// TestCalledNames covers Use.Called: true for the callee of a call alone, not
// for a name passed, read, indexed, given type arguments or called through a
// member.
func TestCalledNames(t *testing.T) {
	p := parser.NewAntlrGalaParser().ParseFile(`package main

func f() {
    a(1)
    b()
    c(d)
    val x = e
    g[0]
    h[int](1)
    i.j(2)
    (k)(3)
    l(4) match { case _ => m }
    n("x")(o)
}
`)
	if err := p.Err(); err != nil {
		t.Fatal(err)
	}
	tree, err := p.Native.Tree()
	if err != nil {
		t.Fatal(err)
	}
	got := calledNames{}
	New(scopewalk.New(got, scopewalk.Options{}), nil).Walk(tree.Root())
	want := calledNames{
		"a": {true}, "b": {true}, "c": {true}, "d": {false}, "e": {false}, "g": {false}, "h": {false},
		"i": {false}, "int": {false}, "k": {false}, "l": {true}, "m": {false}, "n": {true}, "o": {false},
	}
	if !maps.EqualFunc(got, want, slices.Equal[[]bool]) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// discard is a Visitor that drops what it is told.
type discard struct{}

func (discard) Reference(string, scopewalk.Site, scopewalk.Use) {}

// BenchmarkWalk walks every source of the frozen corpus from its root with the
// undefined-symbol check's options, on its native tree. Each iteration parses
// the sources afresh, untimed.
func BenchmarkWalk(b *testing.B) {
	var texts []string
	for _, name := range testcorpus.GalaNames() {
		texts = append(texts, testcorpus.Files()[name])
	}
	opts := scopewalk.Options{ParseInterpolations: true, RequireCleanInterpolationParse: true, SkipCompositeLiteralKeys: true, SkipTypedPatternArgument: true}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		b.StopTimer()
		parses := make([]*parser.Parsed, 0, len(texts))
		for _, text := range texts {
			if p := parser.NewAntlrGalaParser().ParseFile(text); p.Err() == nil {
				parses = append(parses, p)
			}
		}
		b.StartTimer()
		for _, p := range parses {
			w := scopewalk.New(discard{}, opts)
			tree, err := p.Native.Tree()
			if err != nil {
				b.Fatal(err)
			}
			New(w, nil).Walk(tree.Root())
		}
	}
}
