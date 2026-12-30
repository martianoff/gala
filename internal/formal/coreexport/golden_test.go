package coreexport_test

import (
	"bytes"
	"encoding/json"
	"go/constant"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"martianoff/gala/internal/formal/coreexport"
)

// goldenDirEnv, when set (bazel test --test_env=COREEXPORT_GOLDEN_DIR=<the
// absolute path of testdata>), makes the golden test write its outputs there
// instead of comparing them.
const goldenDirEnv = "COREEXPORT_GOLDEN_DIR"

func TestGolden(t *testing.T) {
	tests := []struct {
		name string
		src  string
	}{
		{"literals_operators", `package main

func main() {
    Println(1 + 2 * 3 - 4)
    Println(0x1F % 7 == 3 && !false || true)
    Println(-5 + +2, ^1)
    Print("a\tb" + ` + "`raw\\n`" + `)
}
`},
		{"val_var_assign", `package main

val top = 10

func main() {
    val a = 1
    val b int = 2
    var c = a + b
    var d int
    c = c + 1
    c += 2
    d++
    val (x, y) = (c, d)
    Println(x, y)
}
`},
		{"if_blocks", `package main

func sign(n int) string {
    if n < 0 {
        return "negative"
    } else if n == 0 {
        return "zero"
    }
    return "positive"
}

func main() {
    val s = if (sign(3) == "positive") "yes" else { "no" }
    Println(s)
}
`},
		{"functions_recursion", `package main

func fact(n int) int = if (n <= 1) 1 else n * fact(n - 1)

func fib(n int) int {
    if n < 2 {
        return n
    }
    return fib(n - 1) + fib(n - 2)
}

func main() {
    Println(fact(5), fib(10))
}
`},
		{"structs_sealed", `package main

type Point struct {
    X int
    var Y int
}

struct Pair(Left int, Right string)

sealed type Shape {
    case Circle(Radius int)
    case Rect(W int, H int)
    case Empty
}

func main() {
    val p = Point(1, 2)
    Println(p.X + p.Y, Pair(1, "a").Right)
    Println(Circle(3))
}
`},
		{"match_patterns", `package main

sealed type Expr {
    case Num(Value int)
    case Add(L Expr, R Expr)
}

func eval(e Expr) int = e match {
    case Num(v) => v
    case Add(Num(0), r) => eval(r)
    case Add(l, r) => eval(l) + eval(r)
}

func describe(n int, s string) string = (n, s) match {
    case (0, _) => "zero"
    case (-1, s) => s
    case (n, "x") if n > 10 => "big x"
    case (_, s) => {
        val t = s + "!"
        t
    }
}

func main() {
    Println(eval(Add(Num(1), Add(Num(0), Num(2)))))
    Println(describe(-1, "neg"), describe(11, "x"))
    true match {
        case true => Println("t")
        case _ => Println("f")
    }
}
`},
		// An unbraced `return` arm is exported as the block of that one
		// statement, which is what it means.
		{"match_return_arm", `package main

func pick(n int) int {
    n match {
        case 1 => return 10
        case 2 => { return 20 }
        case _ => Println(n)
    }
    n
}

func report(n int) {
    n match {
        case 0 => return
        case _ => Println(n)
    }
    Println("reported")
}

func main() {
    Println(pick(1), pick(2), pick(3))
    report(0)
    report(4)
}
`},
		{"interpolation", `package main

struct P(X int)

func main() {
    val n = 7
    Println(s"n=$n, next ${n + 1}, $$5, tab\t${P(n)}")
    Println("é", s"é${s"in$n"}é", s"", s"plain")
    Println(s"${f("a")}")
    Println(s"$n%d", s"${f(\"a\")}", s"\q$n", s"${n +}", s"${s"a\tb"}")
    Println("x" match {
        case s"x" => 1
        case _ => 2
    })
}
`},
		// An escape inside a string literal in ${...} is the literal's own,
		// so the expression is its source text and is exported; an escaped
		// quote outside one is not (#1304).
		{"interpolation_escapes", `package main

func main() {
    Println(s"${"x\"+\""}", s"${"a\\" + "}"}", s"${f(\"a\", "\"")}")
}
`},
		{"lambdas", `package main

func apply(x int, f func(int) int) int = f(x)

func adder(n int) func(x int) func() int = (x int) => () => n + x

func main() {
    val sq = (x int) => x * x
    val add = (a int, b int) int => {
        a + b
    }
    Println(apply(3, (y) => y + 1), sq(2), add(1, 2), adder(1)(2)())
    Println(apply(1, (var z int) => z), apply(1, _ * 2))
}
`},
		{"defaults_named", `package main

func scale(a int, b int = a * 2) int = a + b

struct Cfg(Name string, Tries int = 3)

sealed type Shape {
    case Rect(W int, H int = 2)
}

func main() {
    Println(scale(1), scale(b = 5, a = 1), Cfg(Name = "a"), Rect(3))
    Println(Rect(3) match {
        case Rect(H = h) => h
    })
}
`},
		{"methods", `package main

struct Counter(var N int)

func (c Counter) Get() int = c.N

func (c *Counter) Inc(by int) {
    c.N = c.N + by
}

func (c Ptr[Counter]) Reset() { c.N = 0 }

func (inout c Counter) Dec() { c.N = c.N - 1 }

func bump(inout c Counter, by int) {
    c.N = c.N + by
}

func main() {
    var c = Counter(0)
    c.Inc(2)
    bump(&c, 1)
    c.Dec()
    Println(c.Get())
}
`},
		{"brackets", `package main

func id[T any](x T) T = x

func main() {
    val n = None[Option[int]]()
    Println(id[int](1), id[pkg.T](n), id[x + 1](2))
}
`},
		{"variadic", `package main

func count(xs ...int) int = xs.Size()

func pass(prefix string, xs ...int) int = count(xs...)

func notLast(xs ...int, n int) int = n

func main() {
    Println(count(), count(1, 2), pass(prefix = "p", xs = 3))
    val h = (ys ...int) => 0
    val k func(...int) int = count
}
`},
		{"unsupported", `package main

import "fmt"

func id[T any](x T) T = x

func (p Point) Norm() int = p.X

func types(p *Point, m map[string]int, xs []int, h func(int) int, o Option[int], q fmt.Stringer, n int = 1) int {
    x := *p
    if y := 1; y > 0 {
        Println(&x)
    }
    return 0
}

type Point struct {
    X int
}

func main() {
    val f = (x int) => x + 1
    for i := 0; i < 3; i++ {
        Println(i)
    }
    Println(s"$f", f"%d{1}", 1.5, 'c', nil, ())
    val xs = SliceOf(1, 2)
    Println(xs[0], f(x = 1), fmt.Sprint(Point{X: 1}))
    5 match {
        case n: int => Println(n)
        case Some.Value => Println(0)
        case 1 + 2 => Println(3)
    }
}
`},
	}
	dir := os.Getenv(goldenDirEnv)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := coreexport.Source{Path: tt.name + ".gala", Text: tt.src}
			got, err := exportJSON(src)
			require.NoError(t, err)
			require.NoError(t, checkDocument(got, src))
			file := tt.name + ".json"
			if dir != "" {
				require.NoError(t, os.WriteFile(filepath.Join(dir, file), got, 0o644))
				return
			}
			want, err := os.ReadFile(filepath.Join("testdata", file))
			require.NoError(t, err, "no golden file; rerun with --test_env=%s=<absolute path of testdata>", goldenDirEnv)
			// git may check the golden files out with CRLF line endings.
			want = bytes.ReplaceAll(want, []byte("\r\n"), []byte("\n"))
			require.Equal(t, string(want), string(got))
		})
	}
}

// TestReturnArmIsItsBracedForm checks that `case X => return v` exports the
// same Core as `case X => { return v }`, positions aside. Each program writes
// the arm's return as `<<return v>>`, read once with braces and once without.
func TestReturnArmIsItsBracedForm(t *testing.T) {
	braced := strings.NewReplacer("<<", "{ ", ">>", " }")
	unbraced := strings.NewReplacer("<<", "", ">>", "")
	tests := []struct{ name, src string }{
		{"statement position", `func f(n int) int {
    n match {
        case 1 => <<return 10>>
        case _ => Println(n)
    }
    n
}`},
		{"bare return in a void function", `func f(n int) {
    n match {
        case 0 => <<return>>
        case _ => Println(n)
    }
    Println("end")
}`},
		{"value position", `func f(o Option[int]) int {
    val x = o match {
        case Some(v) => v
        case None() => <<return -1>>
    }
    x + 1
}`},
		{"guarded arm", `func f(n int) int {
    n match {
        case v if v < 0 => <<return v>>
        case _ => Println(n)
    }
    n
}`},
		{"inside a lambda", `func f(o Option[int]) Option[string] = o.Map((n) => {
    n match {
        case 1 => <<return "one">>
        case _ => Println(n)
    }
    "end"
})`},
		{"nested match", `func f(n int, m int) int {
    n match {
        case 1 => m match {
            case 2 => <<return n + m>>
            case _ => Println(m)
        }
        case _ => Println(n)
    }
    0
}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			core := func(marks *strings.Replacer) any {
				data, err := exportJSON(coreexport.Source{Path: "a.gala", Text: "package main\n\n" + marks.Replace(tt.src) + "\n"})
				require.NoError(t, err)
				var doc any
				require.NoError(t, json.Unmarshal(data, &doc))
				require.Contains(t, string(data), `"kind": "return"`)
				require.NotContains(t, string(data), `"unsupported"`)
				return withoutPos(doc)
			}
			require.Equal(t, core(braced), core(unbraced))
		})
	}
}

// withoutPos is v, a decoded Core document, with every node's position
// removed.
func withoutPos(v any) any {
	switch v := v.(type) {
	case map[string]any:
		delete(v, "pos")
		for k, x := range v {
			v[k] = withoutPos(x)
		}
	case []any:
		for i, x := range v {
			v[i] = withoutPos(x)
		}
	}
	return v
}

// TestHintsAreOptional checks that without a LiteralType the export carries
// no hints, and that hints sit only on int literals.
func TestHintsAreOptional(t *testing.T) {
	src := coreexport.Source{Path: "a.gala", Text: "package main\n\nval x = 1\n"}
	p, err := coreexport.Export([]coreexport.Source{src}, coreexport.Options{})
	require.NoError(t, err)
	plain, err := coreexport.Marshal(p)
	require.NoError(t, err)
	require.NotContains(t, string(plain), `"hint"`)

	withHints, err := exportJSON(src)
	require.NoError(t, err)
	require.Contains(t, string(withHints), `"hint": {`)
	require.Contains(t, string(withHints), `"type": "int"`)
}

// TestSourceTextEdges checks the cases where the source text and the
// program's meaning part: a byte order mark, carriage returns in a raw
// string, and a leading-zero integer literal with no octal value.
func TestSourceTextEdges(t *testing.T) {
	src := coreexport.Source{Path: "edges.gala",
		Text: string(rune(0xFEFF)) + "package main\r\n\r\nval s = `a\r\nb`\r\nval o = 0129\r\nval z = 0\r\n"}
	p, err := coreexport.Export([]coreexport.Source{src}, hinted)
	require.NoError(t, err)
	data, err := coreexport.Marshal(p)
	require.NoError(t, err)
	require.NoError(t, checkDocument(data, src))

	decls := p.Files[0].Decls
	require.Equal(t, "a\nb", decls[0].(*coreexport.Val).Values[0].(*coreexport.String).Value)
	require.Equal(t, &coreexport.Unsupported{What: coreexport.UnsupportedLeadingZero,
		Pos: coreexport.Pos{Line: 5, Col: 9, Off: 43, End: 47}}, decls[1].(*coreexport.Val).Values[0])
	require.Equal(t, "0", decls[2].(*coreexport.Val).Values[0].(*coreexport.Int).Text)
}

// TestIntLiteralValues checks that every integer literal the exporter
// accepts keeps its text, and that the text means under go/constant the value
// the transpiled program has. galaspec's reading of the same texts is pinned
// in formal/tests/GalaTests.lean (Json.parseIntLit).
func TestIntLiteralValues(t *testing.T) {
	tests := []struct {
		lit  string
		want int64
	}{
		{"0644", 0o644},
		{"0o644", 0o644},
		{"0O755", 0o755},
		{"00", 0},
		{"0", 0},
		{"0b101", 5},
		{"0x1F", 31},
		{"0x89", 0x89},
		{"420", 420},
	}
	for _, tt := range tests {
		t.Run(tt.lit, func(t *testing.T) {
			src := coreexport.Source{Path: "lit.gala", Text: "package main\n\nval x = " + tt.lit + "\n"}
			p, err := coreexport.Export([]coreexport.Source{src}, hinted)
			require.NoError(t, err)
			v0 := p.Files[0].Decls[0].(*coreexport.Val).Values[0]
			n, ok := v0.(*coreexport.Int)
			require.True(t, ok, "exported as %T", v0)
			require.Equal(t, tt.lit, n.Text)
			v, exact := constant.Int64Val(constant.MakeFromLiteral(n.Text, token.INT, 0))
			require.True(t, exact)
			require.Equal(t, tt.want, v)
		})
	}
}

// TestIntLiteralSeparators checks that GALA's lexer has no `_` separators:
// such a literal is a syntax error, so no exported literal holds one.
func TestIntLiteralSeparators(t *testing.T) {
	for _, lit := range []string{"0x_FF", "1_000"} {
		_, err := coreexport.Export([]coreexport.Source{{Path: "lit.gala", Text: "package main\n\nval x = " + lit + "\n"}}, hinted)
		require.Error(t, err, lit)
	}
}

// TestSyntaxErrorIsAnError checks that a file that does not parse is an
// error, not a document.
func TestSyntaxErrorIsAnError(t *testing.T) {
	_, err := coreexport.Export([]coreexport.Source{{Path: "bad.gala", Text: "package main\n\nfunc (\n"}}, coreexport.Options{})
	require.Error(t, err)
}

// TestMultipleFiles checks that a document holds each file, in order.
func TestMultipleFiles(t *testing.T) {
	a := coreexport.Source{Path: "a.gala", Text: "package main\n\nval a = 1\n"}
	b := coreexport.Source{Path: "b.gala", Text: "package main\n\nfunc main() {\n    Println(a)\n}\n"}
	p, err := coreexport.Export([]coreexport.Source{a, b}, hinted)
	require.NoError(t, err)
	data, err := coreexport.Marshal(p)
	require.NoError(t, err)
	require.NoError(t, checkDocument(data, a, b))
	require.Len(t, p.Files, 2)
	require.Equal(t, "a.gala", p.Files[0].Path)
	require.Equal(t, "b.gala", p.Files[1].Path)
}
