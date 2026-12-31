package transformer_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"martianoff/gala/galaerr"
	"martianoff/gala/internal/transpiler"
	"martianoff/gala/internal/transpiler/analyzer"
	"martianoff/gala/internal/transpiler/generator"
	"martianoff/gala/internal/transpiler/transformer"

	"github.com/stretchr/testify/require"
)

// TestErrorDocsQuoteRealOutput closes the loop between the compiler's
// diagnostics and the pages under docs/errors/.
//
// Those pages exist so a user can paste a message they just saw into a search
// engine and land on the explanation. That only works if the quoted text is
// byte-identical to what the compiler emits — and nothing previously enforced
// that, so the pages drifted: hints were dropped, caret rows were invented,
// and one page quoted a message no emit site produces.
//
// For each covered code this test compiles a minimal repro, renders the
// resulting diagnostic through the same CLI renderer a user sees
// (galaerr.RenderRich with color off), and asserts the doc page contains that
// exact block. A wording change in the transpiler therefore fails here until
// the page is updated with the new text.
//
// Scope note: the table covers the codes whose real output was captured while
// writing these pages — E0002, E0003, E0006, E0015, E0018, E0027 through E0031,
// E0035, E0036 and E0038 from the in-memory transpiler, plus E0025 and E0032
// from a temp directory (both need real files on disk: E0025 because the whole
// point of that code is that a sibling's imports do not propagate, E0032 because
// a collision needs two packages to collide). Every other code is deliberately
// absent rather than stubbed; a stub would advertise coverage that does not
// exist. See the GALA-E0010 and GALA-E0026 notes in the table for codes that
// cannot be guarded from here at all.
//
// Most rows assert the whole rendered block. A row may instead assert a single
// line when that is all its page quotes — see renderEscapeVariant — but never
// less than the page claims, since a row that cannot fail is worse than no row.
//
// Repros are held to the same standard as the pages. A repro is supposed to
// fail, so a fictional API inside one has nowhere to surface: an E0036 repro
// once called `io.OpenFile`, which does not exist (GALA's `io` is the IO monad),
// and passed anyway because E0036 fires during statement transformation, before
// symbol resolution. Remediation snippets get compile-verified; repros do not.
// So when adding a row, read its repro for whether every symbol and import is
// real, not merely whether it triggers the code.
func TestErrorDocsQuoteRealOutput(t *testing.T) {
	cases := []struct {
		// name distinguishes several rows for the same code. A page often
		// documents more than one shape of the same diagnostic, and those
		// extra shapes are the ones most likely to drift, so each gets its
		// own row rather than the table being keyed by code alone.
		name string
		code galaerr.ErrorCode
		// render produces the exact diagnostic block the doc must quote.
		render func(t *testing.T) string
	}{
		{
			name: "sealed match missing a variant",
			code: galaerr.CodeNonExhaustiveMatch, // GALA-E0002
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Color {
    case Red()
    case Green()
    case Blue()
}

func name(c Color) string = c match {
    case Red()   => "red"
    case Green() => "green"
}

func main() {
    Println(name(Red()))
}
`)
			},
		},
		{
			name: "variant covered only in part",
			code: galaerr.CodeNonExhaustiveMatch, // GALA-E0002
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func describe(o Option[int]) string = o match {
    case Some(0) => "zero"
    case None()  => "none"
}

func main() {
    Println(describe(Some(3)))
}
`)
			},
		},
		{
			name: "non-sealed match with no default",
			code: galaerr.CodeMissingDefault, // GALA-E0003
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func name(n int) string = n match {
    case 1 => "one"
    case 2 => "two"
}

func main() {
    Println(name(1))
}
`)
			},
		},
		{
			name: "two default arms",
			code: galaerr.CodeMultipleDefaults, // GALA-E0006
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func name(n int) string = n match {
    case 1 => "one"
    case _ => "other"
    case _ => "also-other"
}

func main() {
    Println(name(1))
}
`)
			},
		},
		// GALA-E0010 is deliberately absent. It has two emit sites in the
		// analyzer that produce different text ("package file X declares
		// package ..." during sibling discovery, "directory D has files with
		// different package names" during sibling filtering), and only the
		// first is on the path the CLI takes. The site reachable from this
		// in-memory entry point is the second one, and its message embeds an
		// absolute directory path, so there is no stable text for a page to
		// quote. Guarding it here would lock in a message users never see.
		{
			name: "bare return in a value-producing match",
			code: galaerr.CodeBareReturnInValueMatch, // GALA-E0015
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "os"

func run(path string) {
    Println(Try(os.ReadFile(path)) match {
        case Success(b)   => string(b)
        case Failure(err) => {
            Println(s"error: ${err.Error()}")
            return
        }
    })
}

func main() {
    run("missing.txt")
}
`)
			},
		},
		{
			// Local sealed type: nothing to qualify, so the hint prints both
			// names bare.
			name: "unqualified constructor, same package",
			code: galaerr.CodeSealedVariantUninferred, // GALA-E0018
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Box[T any] {
    case Empty()
    case Filled(value T)
}

func main() {
    val x = Empty()
    Println(x)
}
`)
			},
		},
		{
			// The subtle half: the constructor comes from an ordinary import,
			// so a hint that printed bare names would suggest two identifiers
			// that are not in scope at the call site. This row pins that the
			// hint carries the qualifier the user actually wrote.
			name:   "qualified constructor behind a plain import",
			code:   galaerr.CodeSealedVariantUninferred, // GALA-E0018
			render: renderQualifiedVariantRepro,
		},
		{
			// Named package: the "used in ..." context is package-qualified.
			name:   "offender in a named package",
			code:   galaerr.CodeUnresolvedCrossPackageSymbol, // GALA-E0025
			render: renderUnresolvedSymbolRepro,
		},
		// The package-main shape of GALA-E0025 is documented on the page but
		// not pinned here. Its message differs by more than a package name —
		// the "used in ..." context is printed bare (`used in BuildLabels`)
		// rather than qualified — and it was captured from `gala build`. The
		// same source laid out for this in-process entry point compiles
		// without error, so the check is not reached from here and there is
		// nothing for a row to assert. Table rows are keyed by code + name
		// precisely so this row can be added once that gap is understood;
		// leaving a row that silently passes would be worse than its absence.

		// GALA-E0026 is deliberately absent, and cannot be added. Its
		// precondition — two dot-imported packages each declaring a sealed
		// case of the same name — is a strict subset of GALA-E0032's, and the
		// dot-import collision check runs first, so every repro that would
		// reach it reports E0032 instead. A row here could only ever assert
		// E0032's output, which is exactly the "row that cannot fail" this
		// table avoids. The page says the same thing in prose and quotes its
		// message from the emit site rather than from a run.
		{
			// Two declarations in one file. The cross-file shape the page also
			// documents is not pinned: it needs a sibling on disk, and the
			// batch entry point that reports both sites renders the terse
			// single-line form rather than the framed block this test asserts.
			name: "two functions of the same name in one file",
			code: galaerr.CodeFunctionRedeclared, // GALA-E0027
			render: func(t *testing.T) string {
				return renderRepro(t, "a.gala", `package main

func greet(name string) string = "hello " + name

func greet(other string) string = "hi " + other

func main() {
    Println(greet("world"))
}
`)
			},
		},
		{
			name: "two aliases of the same name",
			code: galaerr.CodeTypeAliasRedeclared, // GALA-E0028
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Handler func(string) string
type Handler func(int) int

func main() {
    Println("unused")
}
`)
			},
		},
		{
			name: "two method specs of the same name",
			code: galaerr.CodeInterfaceMethodRedeclared, // GALA-E0029
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Repo interface {
    Find(id int) string
    Find(name string) string
}

func main() {
    Println("unused")
}
`)
			},
		},
		{
			// Shorthand struct syntax.
			name: "duplicate field, shorthand struct",
			code: galaerr.CodeStructFieldRedeclared, // GALA-E0030
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Point(X int, X int)

func main() {
    val p = Point(1, 2)
    Println(p.X)
}
`)
			},
		},
		{
			// Block struct syntax reaches a different emit site in the
			// analyzer, so it gets its own row.
			name: "duplicate field, block struct",
			code: galaerr.CodeStructFieldRedeclared, // GALA-E0030
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Point struct {
    val x int
    val x int
}

func main() {
    val p = Point(x = 1)
    Println(p.x)
}
`)
			},
		},
		{
			name: "two sealed cases of the same name",
			code: galaerr.CodeSealedVariantCaseRedeclared, // GALA-E0031
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Box(W int)
    case Box(H int)
}

func main() {
    val b = Box(1)
    Println(b)
}
`)
			},
		},
		{
			// Needs two real dot-imported packages on disk for the collision
			// to exist at all.
			name:   "same symbol from two dot-imported packages",
			code:   galaerr.CodeDotImportCollision, // GALA-E0032
			render: renderDotImportCollisionRepro,
		},
		{
			// Needs a real dot-imported package on disk that declares the
			// function std also names as a type.
			name:   "std type and a dot-imported function of one name",
			code:   galaerr.CodeDotImportPreludeAmbiguity, // GALA-E0087
			render: renderDotImportPreludeAmbiguityRepro,
		},
		{
			// The `len` row also pins the terse caret annotation, which is
			// derived by truncating the hint at its first " (" — a detail no
			// other covered code exercises.
			name: "bare len call",
			code: galaerr.CodeForbiddenGoBuiltin, // GALA-E0035
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val s = "héllo"
    val n = len(s)
    Println(n)
}
`)
			},
		},
		{
			// Deliberately import-free. A bare keyword is rejected during
			// statement transformation, before any symbol is resolved, so the
			// repro needs nothing else to trigger it — and an import here
			// would be staged into the Linux sandbox or not, making the row
			// pass on Windows and fail on CI for reasons unrelated to E0036.
			name: "bare defer statement",
			code: galaerr.CodeForbiddenStatementKeyword, // GALA-E0036
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    defer
    Println("done")
}
`)
			},
		},
		{
			// The full framed block: locus, source row, caret row and hint.
			// This is the row that pins the caret annotation, including its
			// truncation to `\UH…` at terseHint's 60-rune cap — the exact
			// detail a page author is most likely to "repair" by hand after
			// assuming their terminal clipped it.
			//
			// Import-free, like the E0036 row above and for the same reason:
			// an escape is rejected while the literal is transformed, so
			// nothing else is needed to trigger it.
			name: "unrecognised escape in a regular expression",
			code: galaerr.CodeInvalidStringEscape, // GALA-E0038
			render: func(t *testing.T) string {
				return renderRepro(t, "esc.gala", `package main

func main() {
    val pattern = "(\d{4})"
    Println(pattern)
}
`)
			},
		},
		// The four malformed-escape variants below. Each is a real diagnostic
		// driven through the same renderer, but the row asserts only the
		// message line — see renderEscapeVariant for why that is the whole of
		// what those blocks claim.
		{
			name:   "hex escape with too few digits",
			code:   galaerr.CodeInvalidStringEscape, // GALA-E0038
			render: renderEscapeVariant(`val s = "\x4"`),
		},
		{
			name:   "octal escape above the maximum byte value",
			code:   galaerr.CodeInvalidStringEscape, // GALA-E0038
			render: renderEscapeVariant(`val s = "\400"`),
		},
		{
			name:   "unicode escape naming a surrogate half",
			code:   galaerr.CodeInvalidStringEscape, // GALA-E0038
			render: renderEscapeVariant(`val s = "\uD800"`),
		},
		{
			name:   "single quote escaped inside a string literal",
			code:   galaerr.CodeInvalidStringEscape, // GALA-E0038
			render: renderEscapeVariant(`val s = "it\'s"`),
		},
		{
			name: "Go slice type as an explicit type argument",
			code: galaerr.CodeGoTypeInExpression, // GALA-E0040
			render: func(t *testing.T) string {
				return renderRepro(t, "typearg.gala", `package main

import "martianoff/gala/collection_immutable"

func main() {
    val m = collection_immutable.EmptyHashMap[string, []byte]()
    Println(m.Size())
}
`)
			},
		},
		{
			name: "Go map type as an explicit type argument",
			code: galaerr.CodeGoTypeInExpression, // GALA-E0040
			render: func(t *testing.T) string {
				return renderRepro(t, "maparg.gala", `package main

import "martianoff/gala/collection_immutable"

func main() {
    val m = collection_immutable.EmptyHashMap[string, map[string]int]()
    Println(m.Size())
}
`)
			},
		},
		{
			// Import-free for the same reason as the E0036/E0038 rows: the
			// collision is decided from the matched type's own metadata while
			// the pattern is transformed, so a locally declared sealed type is
			// the whole repro.
			name: "bare variant name used as a match pattern",
			code: galaerr.CodeBareVariantBinding, // GALA-E0039
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Circle(R float64)
    case Square(S float64)
}

func main() {
    val s = Square(2.0)
    val r = s match {
        case Circle    => "circle"
        case Square(x) => s"square $x"
    }
    Println(r)
}
`)
			},
		},
		{
			name: "named construction omits a required field",
			code: galaerr.CodeMissingStructField, // GALA-E0045
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Cfg(Name string, Tries int)

func main() {
    val c = Cfg(Name = "a")
    Println(c.Tries)
}
`)
			},
		},
		{
			name: "named construction names no field",
			code: galaerr.CodeMissingStructField, // GALA-E0045
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Cfg struct {
    Name string
    Tries int
}

func main() {
    val c = Cfg(Name = "a", Retries = 2)
    Println(c.Tries)
}
`)
			},
		},
		{
			name: "same package imported twice",
			code: galaerr.CodeDuplicateImport, // GALA-E0046
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import (
    "strings"
)

// A second block importing the SAME package.
import (
    "strings"
)

func main() {
    Println(strings.Repeat("-", 3))
}
`)
			},
		},
		{
			name: "if written with a Go initializer statement",
			code: galaerr.CodeIfInitializer, // GALA-E0047
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "strconv"

func isParsable(text string) bool {
    if n, err := strconv.Atoi(text); err != nil {
        Println(n)
        return false
    }
    return true
}

func main() {
    Println(isParsable("42"))
}
`)
			},
		},
		{
			name: "method declared on an alias to a built-in type",
			code: galaerr.CodeMethodOnNonLocalAlias, // GALA-E0048
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type DateTime int64

func (d DateTime) Millis() int64 = int64(d)

func main() {
    Println(DateTime(5).Millis())
}
`)
			},
		},
		{
			name: "a Go call's Try used as its plain value",
			code: galaerr.CodeGoCallResultAsValue, // GALA-E0049
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "os"

func count(data []byte) int = data.Size()

func main() {
    val data = os.ReadFile("notes.txt")
    Println(count(data))
}
`)
			},
		},
		{
			name: "codec requested for a struct with a function field",
			code: galaerr.CodeUnsupportedCodecField, // GALA-E0050
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "martianoff/gala/json"

struct Job(Name string, Run func() int)

func main() {
    val codec = json.Codec[Job](json.AsIs())
    Println(codec.Encode(Job("build", () => 1)))
}
`)
			},
		},
		// GALA-E0051's page quotes message lines only: the offending
		// character cannot be printed in a framed snippet (NUL, a raw
		// invalid byte) or is invisible there (U+FEFF). The locus and caret
		// are covered by the parser's own position tests.
		{
			name:   "NUL inside a string literal",
			code:   galaerr.CodeIllegalSourceCharacter, // GALA-E0051
			render: renderEscapeVariant("val s = \"a\x00b\""),
		},
		{
			name:   "byte order mark inside a string literal",
			code:   galaerr.CodeIllegalSourceCharacter, // GALA-E0051
			render: renderEscapeVariant("val s = \"\xef\xbb\xbf\""),
		},
		{
			name:   "invalid UTF-8 inside a string literal",
			code:   galaerr.CodeIllegalSourceCharacter, // GALA-E0051
			render: renderEscapeVariant("val s = \"caf\xe9\""),
		},
		{
			name: "named function declared inside a function body",
			code: galaerr.CodeNestedFunctionDeclaration, // GALA-E0052
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    func helper(x int) int {
        return x + 1
    }
    Println(helper(2))
}
`)
			},
		},
		{
			name: "pointer method on a val field that holds a Mutex",
			code: galaerr.CodeNoCopyReceiverCopied, // GALA-E0053
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "sync"

struct Counter(mu sync.Mutex, var n int)

func (c *Counter) Inc() {
    c.mu.Lock()
    c.n = c.n + 1
    c.mu.Unlock()
}

func main() {
    var c = Counter(sync.Mutex{}, 0)
    c.Inc()
    Println(c.n)
}
`)
			},
		},
		{
			name: "val of a struct type called as a function",
			code: galaerr.CodeValueCalledAsFunction, // GALA-E0054
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Color(N int)

val Red = Color(1)

func main() {
    Println(Red())
}
`)
			},
		},
		{
			// The page quotes only the message line for the field form.
			name: "field of a non-function type called as a function",
			code: galaerr.CodeValueCalledAsFunction, // GALA-E0054
			render: func(t *testing.T) string {
				full := renderRepro(t, "main.gala", `package main

struct Color(N int)

val Red = Color(1)

func main() {
    Println(Red.N())
}
`)
				line, _, found := strings.Cut(full, "\n")
				require.True(t, found, "rendered diagnostic was a single line: %q", full)
				return line
			},
		},
		{
			name: "val named like a Go keyword",
			code: galaerr.CodeGoKeywordAsName, // GALA-E0055
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val default = 8080
    Println(s"listening on ${default}")
}
`)
			},
		},
		{
			// Reported at the declaration although the call comes first.
			name: "function named like a Go keyword, called above its declaration",
			code: galaerr.CodeGoKeywordAsName, // GALA-E0055
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    go("build")
}

func go(task string) {
    Println(s"running ${task}")
}
`)
			},
		},
		{
			name: "tuple destructuring with a type annotation",
			code: galaerr.CodeMalformedTupleDestructure, // GALA-E0056
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func bounds() Tuple[int, int] = (3, 9)

func main() {
    var (lo, hi) Tuple[int, int] = bounds()
    lo = lo * 2
    Println(s"$lo..$hi")
}
`)
			},
		},
		{
			name: "var tuple destructuring without an initializer",
			code: galaerr.CodeMalformedTupleDestructure, // GALA-E0056
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    var (lo, hi)
    lo = 3
    hi = 9
    Println(s"$lo..$hi")
}
`)
			},
		},
		{
			name: "codec decoding a struct with private fields and no Validate",
			code: galaerr.CodeUnsupportedCodecField, // GALA-E0050
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "martianoff/gala/json"

struct Email(address string)

func main() {
    val codec = json.Codec[Email](json.AsIs())
    Println(codec.Decode("{\"address\":\"not an address\"}"))
}
`)
			},
		},
		{
			name: "Validate with a result other than Try[T]",
			code: galaerr.CodeInvalidValidateSignature, // GALA-E0057
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import (
    "martianoff/gala/json"
    "strings"
)

struct Email(address string)

func (e Email) Validate() bool = strings.Contains(e.address, "@")

func main() {
    val codec = json.Codec[Email](json.AsIs())
    Println(codec.Decode("{\"address\":\"not an address\"}"))
}
`)
			},
		},
		{
			name: "generated StructMeta named in GALA code",
			code: galaerr.CodeGeneratedCodecName, // GALA-E0058
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Email(address string)

func main() {
    Println(_StructMeta_Email{}.NumFields())
}
`)
			},
		},
		{
			name: "break in an arm of a match whose value is used",
			code: galaerr.CodeLoopControlOutsideLoop, // GALA-E0059
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    for i := 0; i < 5; i++ {
        Println(i match {
            case 3 => break
            case n => s"item $n"
        })
    }
}
`)
			},
		},
		{
			name: "continue in a lambda inside a loop",
			code: galaerr.CodeLoopControlOutsideLoop, // GALA-E0059
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    for i := 0; i < 3; i++ {
        ArrayOf(1, 2, 3).ForEach((x) => {
            if x == i {
                continue
            }
            Println(x)
        })
    }
}
`)
			},
		},
		{
			name: "break outside a loop",
			code: galaerr.CodeLoopControlOutsideLoop, // GALA-E0059
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func check(n int) {
    n match {
        case 0 => break
        case _ => Println(n)
    }
}

func main() {
    check(1)
}
`)
			},
		},
		{
			name: "val _ = in a function body",
			code: galaerr.CodeBlankValDeclaration, // GALA-E0060
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func save(name string) bool {
    Println(s"saved $name")
    return true
}

func main() {
    val _ = save("report")
}
`)
			},
		},
		{
			name: "val _ = in a lambda",
			code: galaerr.CodeBlankValDeclaration, // GALA-E0060
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import (
    "os"
    . "martianoff/gala/collection_immutable"
)

func main() {
    ArrayOf("a.tmp", "b.tmp").ForEach((p) => {
        val _ = os.Remove(p)
    })
}
`)
			},
		},
		{
			name: "sealed variant as a parameter type",
			code: galaerr.CodeSealedVariantAsType, // GALA-E0061
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Circle(R float64)
    case Square(S float64)
}

func radius(c Circle) float64 = c.R

func main() {
    Println(radius(Circle(2.0)))
}
`)
			},
		},
		{
			name: "type named like a dot-imported type",
			code: galaerr.CodeDeclarationCollidesWithDotImport, // GALA-E0066
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

struct List(Head int)

func main() {
    Println(List(1).Head)
}
`)
			},
		},
		{
			name: "var _ = at package level",
			code: galaerr.CodeBlankValDeclaration, // GALA-E0060
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func register(name string) bool {
    Println(s"registered $name")
    return true
}

var _ = register("report")

func main() {}
`)
			},
		},
		{
			name: "std variant as a type argument",
			code: galaerr.CodeSealedVariantAsType, // GALA-E0061
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    val found Array[Some[int]] = ArrayOf(Some(1), Some(2))
    Println(found)
}
`)
			},
		},
		{
			name: "generic struct whose fields do not fix its type parameter",
			code: galaerr.CodeUninferredTypeArgument, // GALA-E0067
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Tag[T any](Name string)

func main() {
    val t = Tag("x")
    Println(t.Name)
}
`)
			},
		},
		{
			// The guard's analyzer has no source for golang.org/x/term, which is
			// the situation the page describes: a Go module that was not loaded.
			name: "Try of a call into a Go package that was not loaded",
			code: galaerr.CodeUninferredTypeArgument, // GALA-E0067
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "golang.org/x/term"

func main() {
    Println(Try(term.MakeRaw(0)).IsSuccess())
}
`)
			},
		},
		{
			name: "match whose arms have no value bound to a val",
			code: galaerr.CodeUntypedBranchingValue, // GALA-E0068
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Circle(Radius int)
    case Square(Side int)
}

func report(msg string) {
    Println(msg)
}

func main() {
    val s Shape = Circle(1)
    val done = s match {
        case Circle(_) => report("circle")
        case Square(_) => report("square")
    }
    Println(done)
}
`)
			},
		},
		{
			name: "return in a match passed as an argument",
			code: galaerr.CodeReturnInBranchingValue, // GALA-E0069
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func double(n int) int = n * 2

func pick(o Option[int]) int {
    val y = double(o match {
        case Some(v) => v
        case None() => { return -1 }
    })
    y + 1
}

func main() {
    Println(pick(None[int]()))
}
`)
			},
		},
		{
			name: "if-expression whose branches have no known type",
			code: galaerr.CodeUntypedBranchingValue, // GALA-E0068
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val ok = true
    val p = if (ok) nil else nil
    Println(p)
}
`)
			},
		},
		{
			name: "address of a val",
			code: galaerr.CodeAddressOfImmutable, // GALA-E0076
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var N int)

func bump(c *Counter) {
    c.N = c.N + 1
}

func main() {
    val c = Counter(0)
    bump(&c)
    Println(c.N)
}
`)
			},
		},
		{
			name: "struct holding itself through Option",
			code: galaerr.CodeSelfContainingType, // GALA-E0077
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Node(value int, next Option[Node])

func main() {
    val n = Node(1, None[Node]())
    Println(n.value)
}
`)
			},
		},
		{
			name: "pattern alternative that binds a name",
			code: galaerr.CodeInvalidAlternativePattern, // GALA-E0071
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func describe(o Option[int]) string = o match {
    case Some(n) | None() => "value"
}

func main() {
    Println(describe(Some(1)))
}
`)
			},
		},
		{
			name: "pattern alternative mixed with another operator",
			code: galaerr.CodeInvalidAlternativePattern, // GALA-E0071
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func describe(n int) string = n match {
    case 1 + 1 | 3 => "two or three"
    case _ => "other"
}

func main() {
    Println(describe(2))
}
`)
			},
		},
		{
			name: "sealed variant wider than the widest tuple",
			code: galaerr.CodeSealedVariantTooWide, // GALA-E0072
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Event {
    case Order(Id int, User int, Item int, Qty int, Price int, Tax int, Ship int, Total int, Paid bool, Sent bool, Note string)
    case Cancel(Id int)
}

func main() {
    Println(Cancel(1))
}
`)
			},
		},
		{
			name: "named sub-pattern naming no field",
			code: galaerr.CodeInvalidNamedSubPattern, // GALA-E0073
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Circle(Radius int)
    case Rect(Width int, Height int)
}

func height(s Shape) int = s match {
    case Circle(Radius = r) => 2 * r
    case Rect(Depth = d)    => d
}

func main() {
    Println(height(Rect(1, 2)))
}
`)
			},
		},
		{
			name: "sealed type with two default cases",
			code: galaerr.CodeInvalidDefaultCase, // GALA-E0074
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Light {
    default case Off()
    case Dim(Level int)
    default case Unknown()
}

func main() {
    Println(Off())
}
`)
			},
		},
		{
			name: "struct literal leaving out a field with no default value",
			code: galaerr.CodeNoDefaultValue, // GALA-E0075
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Job(Name string, Result Try[int])

func main() {
    val job = Job{Name: "build"}
    Println(job.Name)
}
`)
			},
		},
		{
			name: "interface literal leaving out a method",
			code: galaerr.CodeInvalidInterfaceLiteral, // GALA-E0078
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Clock interface {
    Now() int
    Zone() string
}

func main() {
    val clock = Clock(Now = () => 12)
    Println(clock.Now())
}
`)
			},
		},
		{
			name: "pointer that may be nil passed for a Ptr",
			code: galaerr.CodePtrNullability, // GALA-E0080
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var N int)

func bump(c Ptr[Counter]) {
    c.N = c.N + 1
}

func lookup(id int) *Counter = nil

func main() {
    bump(lookup(1))
}
`)
			},
		},
		{
			name: "struct field and method of one name",
			code: galaerr.CodeFieldNamedLikeMethod, // GALA-E0081
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct User(Name string)

func (u User) Name() string = "user " + u.Name

func main() {
    Println(User("ada").Name())
}
`)
			},
		},
		{
			name: "function called with too few arguments",
			code: galaerr.CodeArgumentCountMismatch, // GALA-E0082
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func area(width int, height int) int = width * height

func main() {
    Println(area(3))
}
`)
			},
		},
		{
			name: "struct constructed with too many arguments",
			code: galaerr.CodeArgumentCountMismatch, // GALA-E0082
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Decision(Id int, State int, Rule int)

func main() {
    Println(Decision(1, 2, 3, 4))
}
`)
			},
		},
		{
			// The sealed type has to live in another package for its
			// is<Variant> predicate to be out of reach, so the repro needs
			// files on disk.
			name:   "sealed predicate called from another package",
			code:   galaerr.CodeUnexportedMethod, // GALA-E0083
			render: renderUnexportedPredicateRepro,
		},
		{
			name: "type parameter constrained by any compared with ==",
			code: galaerr.CodeIncomparableOperands, // GALA-E0084
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func same[T any](a T, b T) bool = a == b

func main() {
    Println(same(1, 1))
}
`)
			},
		},
		{
			name: "type parameter on an interface method",
			code: galaerr.CodeGenericInterfaceMethod, // GALA-E0086
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Named interface {
    Map[T any](f func(string) T) T
}

func main() = Println("ok")
`)
			},
		},
		{
			name: "parameter with no name",
			code: galaerr.CodeNamelessParam, // GALA-E0088
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func sum(...int) int = 0

func main() = Println(sum(1, 2))
`)
			},
		},
		{
			name: "case guard that is not a bool",
			code: galaerr.CodeNonBoolGuard, // GALA-E0089
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val pf func(int) Option[int] = { case n if n => n }
    Println(pf(1))
}
`)
			},
		},
		{
			// The struct is a Go library's, in a module, so the repro needs
			// the module on disk.
			name: "anonymous Go struct type with an unexported field written in the generated Go",
			code: galaerr.CodeAnonymousStructType, // GALA-E0090
			render: func(t *testing.T) string {
				return renderModuleRepro(t, "example.com/stats", map[string]string{"lib/lib.go": hiddenStructLib}, hiddenStructMain)
			},
		},
		{
			name: "untyped constant operand that does not fit the other operand's type",
			code: galaerr.CodeConstantMisfit, // GALA-E0091
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val x = 3
    Println(x * 1.5)
}
`)
			},
		},
		{
			name: "Copy of a field only some cases of the sealed value have",
			code: galaerr.CodeSealedCopyField, // GALA-E0092
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Circle(r float64, label string)
    case Sq(side float64, label string)
}

func main() {
    val s Shape = Sq(2.0, "s")
    Println(s.Copy(r = 9.0))
}
`)
			},
		},
		{
			name: "sealed type method of another signature than the generated one",
			code: galaerr.CodeGeneratedMethodSignature, // GALA-E0093
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Expr {
    case Num(n int)
    case Neg(e Expr)
}

func (e Expr) String() int = 1

func main() {
    Println(Num(1))
}
`)
			},
		},
		{
			name: "struct String of another signature than the generated one",
			code: galaerr.CodeGeneratedMethodSignature, // GALA-E0093
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Pt(X int, Y int)

func (p Pt) String(sep string) string = s"${p.X}${sep}${p.Y}"

func main() {
    Println(Pt(1, 2).String(","))
}
`)
			},
		},
		{
			name: "default value that reads a later parameter",
			code: galaerr.CodeDefaultReadsLaterParam, // GALA-E0094
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func area(w int = h, h int = 1) int = w * h

func main() {
    Println(area())
}
`)
			},
		},
		{
			name: "identifier with the reserved _gala_ prefix",
			code: galaerr.CodeReservedNamePrefix, // GALA-E0097
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val _gala_total = 3
    Println(_gala_total)
}
`)
			},
		},
		{
			name: "identifier with the reserved GALA_ prefix",
			code: galaerr.CodeReservedNamePrefix, // GALA-E0097
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func GALA_Parser_Advance() int = 1

func main() = Println(GALA_Parser_Advance())
`)
			},
		},
		{
			name: "field default that reads a field",
			code: galaerr.CodeFieldDefaultReadsField, // GALA-E0098
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Rect(W int, H int = W)

func main() {
    Println(Rect(2).H)
}
`)
			},
		},
		{
			name: "field default that reads a package val spelled like a field",
			code: galaerr.CodeFieldDefaultReadsField, // GALA-E0098
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

val W = 7

struct Rect(W int, H int = W)

func main() {
    Println(Rect(2).H)
}
`)
			},
		},
		{
			name: "pointer to a mutable collection where the collection is expected",
			code: galaerr.CodePointerForValue, // GALA-E0099
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "martianoff/gala/collection_mutable"

func total(xs collection_mutable.Array[int]) int = xs.Length()

func main() {
    Println(total(collection_mutable.ArrayOf(1, 2)))
}
`)
			},
		},
		{
			name: "value whose type does not implement the interface of its slot",
			code: galaerr.CodeInterfaceNotImplemented, // GALA-E0100
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Shape interface {
    Area() float64
    Scale(k float64) Shape
}

struct Square(side float64)

func (s Square) Area() float64 = s.side * s.side
func (s Square) Scale(k float64) Square = Square(s.side * k)

func total(s Shape) float64 = s.Area()

func main() {
    Println(total(Square(2.0)))
}
`)
			},
		},
		{
			name: "error return discarded in a void lambda",
			code: galaerr.CodeDiscardedErrorReturn, // GALA-E0101
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "errors"

func save(n int) error = if (n < 0) errors.New(s"negative: $n") else nil

func main() {
    Some(-1).ForEach((n) => save(n))
}
`)
			},
		},
		{
			name: "local val that nothing reads",
			code: galaerr.CodeUnusedBinding, // GALA-E0102
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val total = 2 + 3
    Println("done")
}
`)
			},
		},
		{
			name: "function type written where a value is expected",
			code: galaerr.CodeFuncTypeAsValue, // GALA-E0103
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val f = func(int) string
    Println(f)
}
`)
			},
		},
		{
			name: "type parameter only a constraint mentions, needed by a lambda",
			code: galaerr.CodeConstraintInference, // GALA-E0104
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Labeled[T any] interface {
    Label() string
}

struct Box(n int)

func (b Box) Label() string = s"box ${b.n}"

func describe[T any, C Labeled[T]](c C, show func(T) string) string = c.Label()

func main() {
    Println(describe(Box(1), (x) => s"$x"))
}
`)
			},
		},
		{
			name: "positional argument after a named one",
			code: galaerr.CodePositionalAfterNamed, // GALA-E0105
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func divide(dividend int, divisor int) int = dividend / divisor

func main() {
    Println(divide(dividend = 20, 4))
}
`)
			},
		},
		{
			name: "type named like a Go predeclared type",
			code: galaerr.CodePredeclaredTypeName, // GALA-E0106
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct error(Code int, Msg string)

func lookup(code int) error = error(code, "not found")

func main() {
    Println(lookup(404).Msg)
}
`)
			},
		},
		{
			name: "type named like a Go builtin function",
			code: galaerr.CodePredeclaredTypeName, // GALA-E0106
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct len(Items int)

func main() {
    Println(len(3).Items)
}
`)
			},
		},
		{
			name: "printing a val whose String runs on a copy of a lock",
			code: galaerr.CodeNoCopyReceiverCopied, // GALA-E0053
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "sync"

struct Guarded(var mu sync.Mutex, var n int)

func (g *Guarded) String() string = s"guarded ${g.n}"

func main() {
    val g = Guarded(sync.Mutex{}, 1)
    Println(g)
}
`)
			},
		},
		{
			name: "a type's own Equal passes its type to a comparable type parameter",
			code: galaerr.CodeEqualReentry, // GALA-E0108
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func same[T comparable](a T, b T) bool = a == b

struct Point(x int, label string)

func (p Point) Equal(o Point) bool = same(p.label, o.label) && same(p, o)

func main() {
    Println(Point(1, "a") == Point(2, "a"))
}
`)
			},
		},
		{
			name: "a type pattern for an interface a type has only through free functions",
			code: galaerr.CodeInterfaceViaLoweredMethod, // GALA-E0109
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

type HasKeys interface {
    Keys() HashSet[string]
}

func probe(x any) string = x match {
    case h: HasKeys => "keys"
    case _ => "none"
}

func main() = Println(probe(HashMapOf(("a", 1))))
`)
			},
		},
		{
			name: "a pointer method that changes its receiver, called on a val",
			code: galaerr.CodeMutatingCallOnCopy, // GALA-E0110
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var n int)

func (c Ptr[Counter]) Bump() {
    c.n = c.n + 1
}

func main() {
    val c = Counter(0)
    c.Bump()
    Println(c.n)
}
`)
			},
		},
		{
			name: "an inout argument without its &",
			code: galaerr.CodeInoutArgument, // GALA-E0111
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var n int)

func bump(inout c Counter) {
    c.n = c.n + 1
}

func main() {
    var c = Counter(0)
    bump(c)
    Println(c.n)
}
`)
			},
		},
		{
			name: "one call lends a place twice",
			code: galaerr.CodeInoutOverlap, // GALA-E0112
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var n int)

func both(inout a Counter, inout b Counter) {
    a.n = a.n + b.n
}

func main() {
    var c = Counter(1)
    both(&c, &c)
    Println(c.n)
}
`)
			},
		},
		{
			name: "a lambda captures an inout place",
			code: galaerr.CodeInoutEscape, // GALA-E0113
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var n int)

func later(inout c Counter) func() int = () => c.n

func main() {
    var c = Counter(1)
    Println(later(&c)())
}
`)
			},
		},
		{
			name: "an inout place written inside Try",
			code: galaerr.CodeInoutInTry, // GALA-E0115
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var n int)

func step(inout c Counter) = Println(Try(() => {
    c.n = c.n + 1
    c.n
}))

func main() {
    var c = Counter(1)
    step(&c)
    Println(c.n)
}
`)
			},
		},
		{
			name: "an inout interface method implemented with a Ptr receiver",
			code: galaerr.CodeInoutForeignImpl, // GALA-E0116
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Stepper interface {
    inout Step() int
}

struct Counter(var n int)

func (c Ptr[Counter]) Step() int {
    c.n = c.n + 1
    c.n
}

func run(s Stepper) int = s.Step()

func main() {
    Println(run(&Counter(0)))
}
`)
			},
		},
		{
			name: "an inout method called on a val",
			code: galaerr.CodeInoutReceiver, // GALA-E0114
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var n int)

func (inout c Counter) bump() {
    c.n = c.n + 1
}

func main() {
    val c = Counter(0)
    c.bump()
    Println(c.n)
}
`)
			},
		},
		{
			name: "a field printed through a copy by a String that changes it",
			code: galaerr.CodeMutatingCallOnCopy, // GALA-E0110
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Counter(var shown int)

func (c Ptr[Counter]) String() string {
    c.shown = c.shown + 1
    s"shown ${c.shown}"
}

struct Holder(var c Counter)

func main() {
    var h = Holder(Counter(0))
    Println(h)
    Println(h.c.shown)
}
`)
			},
		},
		{
			name:   "builtin-named function the package's hand-written Go refers to",
			code:   galaerr.CodeBuiltinNameReachedFromGo, // GALA-E0107
			render: renderBuiltinNameFromGoRepro,
		},
		{
			name: "Go struct tag on a block-form struct field",
			code: galaerr.CodeStructTag, // GALA-E0085
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", "package main\n\n"+
					"type Location struct {\n"+
					"    City string\n"+
					"    CountryCode string `json:\"country_code\"`\n"+
					"}\n\n"+
					"func main() {\n"+
					"    Println(Location(City = \"Oslo\", CountryCode = \"NO\").CountryCode)\n"+
					"}\n")
			},
		},
		{
			name: "import nothing in the file refers to",
			code: galaerr.CodeUnusedImport, // GALA-E0120
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "strings"

func main() {
    Println("done")
}
`)
			},
		},
		{
			name: "Go function literal as a struct literal field",
			code: galaerr.CodeGoFuncLiteral, // GALA-E0117
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Command struct {
    Use string
    RunE func(*Command, []string) error
}

func main() {
    val cmd = &Command{
        Use: "checksum",
        RunE: func(*Command, []string) error {
            return nil
        },
    }
    Println(cmd.Use)
}
`)
			},
		},
		{
			name: "use of a fallible Go acquire",
			code: galaerr.CodeUseWithoutClose, // GALA-E0118
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "os"

func main() {
    use f = os.Open("config.json")
    Println(f.Name())
}
`)
			},
		},
		{
			name: "use of a Go struct whose Close is a field",
			code: galaerr.CodeUseWithoutClose, // GALA-E0118
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "net/http"

func status(url string) Try[int] = Try(() => {
    use resp = http.Get(url).Get()
    resp.StatusCode
})

func main() {
    Println(status("http://localhost:1").IsFailure())
}
`)
			},
		},
		{
			name: "go:embed above a var",
			code: galaerr.CodeGoDirective, // GALA-E0119
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

//go:embed hello.txt
var greeting string

func main() {
    Println(greeting)
}
`)
			},
		},
		{
			name: "build constraint",
			code: galaerr.CodeGoDirective, // GALA-E0119
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `//go:build linux

package main

func main() {
    Println("linux only")
}
`)
			},
		},
		{
			name: "binding of the whole subject in a sealed-view match",
			code: galaerr.CodeInvalidSealedViewMatch, // GALA-E0079
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Slot(raw int)

func (s Slot) MatchView() Option[int] = When(s.raw >= 0, s.raw)

func describe(s Slot) string = s match {
    case Some(n) => s"slot $n"
    case other   => "empty"
}

func main() {
    Println(describe(Slot(3)))
}
`)
			},
		},
		{
			name: "opaque type over another opaque type",
			code: galaerr.CodeInvalidOpaqueUnderlying, // GALA-E0062
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

opaque type UserID int64
opaque type AdminID UserID

func main() {
    Println(AdminID(1))
}
`)
			},
		},
		{
			name: "opaque type over a collection",
			code: galaerr.CodeInvalidOpaqueUnderlying, // GALA-E0062
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

opaque type Tags Array[string]

func main() {}
`)
			},
		},
		{
			name: "conversion between two opaque types",
			code: galaerr.CodeOpaqueToOpaqueConversion, // GALA-E0063
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

opaque type UserID int64
opaque type OrderID int64

func orderFor(id UserID) OrderID = OrderID(id)

func main() {
    Println(orderFor(UserID(7)))
}
`)
			},
		},
		{
			name: "underlying value passed for an opaque parameter",
			code: galaerr.CodeOpaqueTypeMismatch, // GALA-E0064
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

opaque type UserID int64

func loadUser(id UserID) string = s"user ${int64(id)}"

func main() {
    val raw int64 = 42
    Println(loadUser(raw))
}
`)
			},
		},
		{
			name: "opaque value returned as its underlying type",
			code: galaerr.CodeOpaqueTypeMismatch, // GALA-E0064
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

opaque type Cents int64

func total(a Cents, b Cents) int64 = a + b

func main() {
    Println(total(Cents(250), Cents(100)))
}
`)
			},
		},
		{
			name: "opaque-type pattern with two sub-patterns",
			code: galaerr.CodeOpaquePatternArity, // GALA-E0065
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

opaque type Point int64

func describe(p Point) string = p match {
    case Point(x, y) => s"$x,$y"
    case _ => "?"
}

func main() {
    Println(describe(Point(3)))
}
`)
			},
		},
		{
			name:   "Go package of a module gala.mod does not require",
			code:   galaerr.CodePackageNotFound, // GALA-E0020
			render: renderGoModuleNotRequiredRepro,
		},
		{
			name: "make of a Go slice type",
			code: galaerr.CodeForbiddenGoBuiltin, // GALA-E0035
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val buf = make([]byte, 64)
    Println(buf)
}
`)
			},
		},
		{
			name: "Go const declaration",
			code: galaerr.CodeGoConst, // GALA-E0121
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

const MaxRetries = 3

func main() {
    Println(MaxRetries)
}
`)
			},
		},
		{
			name: "Go var group",
			code: galaerr.CodeGoDeclGroup, // GALA-E0122
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

var (
    host = "localhost"
    port = 8080
)

func main() {
    Println(host, port)
}
`)
			},
		},
		{
			name: "Go expression switch",
			code: galaerr.CodeGoSwitch, // GALA-E0123
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func describe(n int) string {
    switch n {
    case 1, 2:
        return "small"
    default:
        return "large"
    }
}

func main() {
    Println(describe(2))
}
`)
			},
		},
		{
			name: "Go type assertion",
			code: galaerr.CodeGoTypeAssertion, // GALA-E0124
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func show(v any) string {
    val n = v.(int)
    return s"int $n"
}

func main() {
    Println(show(42))
}
`)
			},
		},
		{
			name: "Go empty interface",
			code: galaerr.CodeGoTypeForm, // GALA-E0125
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func show(v interface{}) {
    Println(v)
}

func main() {
    show(42)
}
`)
			},
		},
		{
			name: "Go embedded struct field",
			code: galaerr.CodeGoEmbedded, // GALA-E0126
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Base struct {
    ID int
}

type User struct {
    Base
    Name string
}

func main() {
    Println("users")
}
`)
			},
		},
		{
			name: "Go type-set constraint",
			code: galaerr.CodeGoTypeSetConstraint, // GALA-E0127
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

type Number interface {
    ~int | ~float64
}

func main() {
    Println("numbers")
}
`)
			},
		},
		{
			name: "Go slice expression",
			code: galaerr.CodeGoSliceExpr, // GALA-E0128
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "martianoff/gala/go_interop"

func main() {
    val xs = go_interop.SliceOf(1, 2, 3, 4)
    Println(xs[:2])
}
`)
			},
		},
		{
			name: "Go label and labeled continue",
			code: galaerr.CodeGoLabel, // GALA-E0129
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
outer:
    for i := 0; i < 3; i++ {
        for j := 0; j < 3; j++ {
            if j == i {
                continue outer
            }
            Println(i, j)
        }
    }
}
`)
			},
		},
		{
			name: "Go named results",
			code: galaerr.CodeGoNamedResults, // GALA-E0130
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func half(n int) (q int) {
    q = n / 2
}

func main() {
    Println(half(8))
}
`)
			},
		},
		{
			name: "Go grouped type parameters",
			code: galaerr.CodeGoGroupedTypeParams, // GALA-E0131
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func pair[K, V any](k K, v V) Tuple[K, V] = (k, v)

func main() {
    Println(pair("a", 1))
}
`)
			},
		},
		{
			name: "Go multiple return",
			code: galaerr.CodeGoMultiReturn, // GALA-E0132
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func split(n int) (int, int) {
    return n / 2, n % 2
}

func main() {
    Println(split(7))
}
`)
			},
		},
		{
			name: "assignment as a lambda body",
			code: galaerr.CodeLambdaAssignment, // GALA-E0155
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    var total = 0
    ListOf(1, 2).ForEach((x) => total += x)
    Println(total)
}
`)
			},
		},
		{
			name: "range over an Array",
			code: galaerr.CodeRangeOverGalaType, // GALA-E0133
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    val xs = ArrayOf(1, 2, 3)
    for i, x := range xs {
        Println(i, x)
    }
}
`)
			},
		},
		{
			name: "a Go-results body giving a plain value",
			code: galaerr.CodeGoResultsBodyValue, // GALA-E0134
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import "strconv"

func parse(s string) (int, error) {
    val n = strconv.Atoi(s).GetOrElse(0)
    n * 2
}

func main() {
    Println(parse("21"))
}
`)
			},
		},
		{
			name: "a default calling its own function without the parameter",
			code: galaerr.CodeDefaultCycle, // GALA-E0135
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func f(a int, b int = f(1)) int = a + b

func main() {
    Println(f(0))
}
`)
			},
		},
		{
			name: "defaults of two functions that call each other",
			code: galaerr.CodeDefaultCycle, // GALA-E0135
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func g(a int = h()) int = a

func h(b int = g()) int = b

func main() {
    Println(g())
}
`)
			},
		},
		{
			name: "a named argument given twice",
			code: galaerr.CodeDuplicateArgument, // GALA-E0136
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func area(width int, height int) int = width * height

func main() {
    Println(area(width = 3, height = 4, width = 5))
}
`)
			},
		},
		{
			name: "a named argument a positional argument already fills",
			code: galaerr.CodeDuplicateArgument, // GALA-E0136
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func area(width int, height int) int = width * height

func main() {
    Println(area(3, width = 5))
}
`)
			},
		},
		{
			name: "a `_` inside an interpolated string",
			code: galaerr.CodePlaceholderInInterpolation, // GALA-E0137
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    val xs = ArrayOf(1, 2)
    Println(xs.Map(s"v${_}"))
}
`)
			},
		},
		{
			name: "spread an Array",
			code: galaerr.CodeSpreadNotSlice, // GALA-E0138
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func count(xs ...int) int = xs.Size()

func main() {
    val xs = ArrayOf(1, 2, 3)
    Println(count(xs...))
}
`)
			},
		},
		{
			name: "spread a slice of strings into ...any",
			code: galaerr.CodeSpreadNotSlice, // GALA-E0138
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import (
    "fmt"

    "martianoff/gala/go_interop"
)

func main() {
    val names = go_interop.SliceOf("a", "b")
    fmt.Println(names...)
}
`)
			},
		},
		{
			name: "a `_` lambda parameter read",
			code: galaerr.CodeUnderscoreBindingRead, // GALA-E0139
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    val xs = ArrayOf(1, 2)
    Println(xs.Map((_) => _ + 1))
}
`)
			},
		},
		{
			name: "a case after `case _`",
			code: galaerr.CodeUnreachableCase, // GALA-E0141
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func name(n int) string = n match {
    case 0 => "zero"
    case _ => "other"
    case 1 => "one"
}

func main() {
    Println(name(1))
}
`)
			},
		},
		{
			// The constraint is Go, so the repro needs a .go file on disk.
			name: "a range over a type parameter with no core type",
			code: galaerr.CodeRangeOverTypeParamNoCore, // GALA-E0142
			render: func(t *testing.T) string {
				return renderReproWithGo(t, rangeNoCoreMain, rangeNoCoreBridge)
			},
		},
		{
			// The internal package is Go, in a module, so the repro needs
			// the module on disk.
			name: "a Go type of an internal package as a type argument",
			code: galaerr.CodeInternalPackageType, // GALA-E0143
			render: renderInternalPackageTypeRepro,
		},
		{
			name: "a sealed case with fields read as a value",
			code: galaerr.CodeBareConstructorValue, // GALA-E0144
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

sealed type Shape {
    case Circle(R int)
    case Empty
}

func main() {
    val f = Circle
    Println(f)
}
`)
			},
		},
		{
			name: "a val declared twice in one block",
			code: galaerr.CodeRedeclaredBinding, // GALA-E0145
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    val x = 1
    val x = x + 1
    Println(x)
}
`)
			},
		},
		{
			name: "a method's type argument other than its receiver's",
			code: galaerr.CodeMethodTypeArgConflict, // GALA-E0146
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Box[T any](V T)

func (b Box[T]) Fold[T any](zero T, f func(T) T) T = f(b.V)

func main() {
    Println(Box(3).Fold[float64](0, (n) => n * 2))
}
`)
			},
		},
		{
			name: "a member read through a wildcard typed pattern on any",
			code: galaerr.CodeWildcardInstanceMember, // GALA-E0147
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func first(v any) string = v match {
    case t: Tuple[_, _] => s"first ${t.V1}"
    case _ => "other"
}

func main() {
    Println(first((1, "a")))
}
`)
			},
		},
		{
			name: "a package type a type parameter hides, written as a lambda's parameter",
			code: galaerr.CodeHiddenPackageType, // GALA-E0148
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct T(V int)

struct Box(R T)

func with[A any](a A, f func(A) int) int = f(a)

func call[T any](b Box, x T) int = with(b.R, (v) => v.V + 1)

func main() {
    Println(call(Box(R = T(V = 5)), "a"))
}
`)
			},
		},
		{
			name: "a value of a concrete type where a type parameter is expected",
			code: galaerr.CodeTypedValueForTypeParam, // GALA-E0149
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func someInt() int = 7

func pick[T any](z T) T = someInt()

func main() {
    Println(pick(1))
}
`)
			},
		},
		{
			name: "a var written Immutable[T]",
			code: galaerr.CodeImmutableVar, // GALA-E0150
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func main() {
    var total Immutable[int] = NewImmutable(0)
    total = NewImmutable(total.Get() + 1)
    Println(total)
}
`)
			},
		},
		{
			// The unexported type is Go, in a module, so the repro needs
			// the module on disk.
			name:   "a lambda for a Go callback over an unexported type",
			code:   galaerr.CodeUnexportedGoType, // GALA-E0151
			render: renderUnexportedGoTypeRepro,
		},
		{
			name: "two arguments giving one type parameter two types",
			code: galaerr.CodeTypeParamArgsDisagree, // GALA-E0152
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

val Limit = 2

func both[T any](a T, b T) T = b

func main() {
    val z = 1.5
    Println(both(Limit, z))
}
`)
			},
		},
		{
			name: "a Copy through a pointer used as the pointer",
			code: galaerr.CodeCopyForPointer, // GALA-E0153
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

struct Cfg(Level int)

func bump(r *Cfg) *Cfg = r.Copy(Level = 2)

func main() {
    var c = Cfg(1)
    Println(bump(&c).Level)
}
`)
			},
		},
		{
			// Needs a second package on disk, as GALA-E0083's repro does.
			name:   "pattern reading another package's unexported field",
			code:   galaerr.CodeUnexportedPatternField, // GALA-E0154
			render: renderUnexportedPatternFieldRepro,
		},
		{
			name: "return with a value in a function with no result",
			code: galaerr.CodeReturnValueNoResult, // GALA-E0158
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func check(n int) {
    if n < 0 { return false }
    Println(s"checking $n")
}

func main() {
    check(1)
}
`)
			},
		},
		{
			name: "return without a value in a function with a result",
			code: galaerr.CodeBareReturn, // GALA-E0157
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

func sign(n int) string {
    n match {
        case 0 => return
        case _ => Println(s"checking $n")
    }
    if (n < 0) "negative" else "positive"
}

func main() {
    Println(sign(1))
}
`)
			},
		},
		{
			name: "a lambda returning another generic type than its parameter declares",
			code: galaerr.CodeTypeMismatch, // GALA-E0156
			render: func(t *testing.T) string {
				return renderRepro(t, "main.gala", `package main

import . "martianoff/gala/collection_immutable"

func main() {
    val xs = ArrayOf(1, 2, 3)
    Println(xs.FlatMap((x) => if (x > 1) Some(x * 10) else None[int]()))
}
`)
			},
		},
		// The GALA-E0038 page also documents the rune-literal shape in prose
		// (`'\d'`), but quotes no output for it, so there is nothing to pin.
		// Its numeric forms (`'\x41'`) are not guardable here at all: GALA's
		// CHAR_LIT admits exactly one character after the backslash, so those
		// fail as ANTLR syntax errors before this check runs, and a row for
		// them would assert a message the escape validator never emits.
	}

	for _, tc := range cases {
		t.Run(string(tc.code)+"/"+tc.name, func(t *testing.T) {
			want := tc.render(t)
			require.NotEmpty(t, want, "renderer produced no diagnostic")
			require.Contains(t, want, string(tc.code),
				"repro did not fail with the code this page documents")

			doc := readErrorDoc(t, tc.code)
			require.Contains(t, doc, want,
				"docs/errors/%s.md does not quote the compiler's real output for %q.\n"+
					"Replace (or add) the page's `Error output` block with exactly:\n\n%s\n",
				tc.code, tc.name, want)
		})
	}
}

// renderEscapeVariant drives GALA-E0038 for one malformed escape and returns
// only the FIRST LINE of the rendered diagnostic. The GALA-E0051 rows reuse it
// for the same reason: that page, too, quotes message lines only.
//
// The GALA-E0038 page quotes these four variants as bare message lines rather
// than as framed blocks, and that is an editorial choice worth preserving: they
// exist to contrast the `reason` clause after the colon, and four near-identical
// frames would bury that contrast under ~28 lines of repeated scaffolding. So
// the row asserts exactly what those blocks claim — the message text — and
// nothing they do not show. The caret row, locus and hint are pinned by the full
// framed row above, which quotes an entire block.
//
// This still fails on drift: the reason clause is the most detailed text on the
// page and any rewording of it breaks these rows. What it deliberately does not
// do is assert a frame the page never printed.
func renderEscapeVariant(body string) func(t *testing.T) string {
	return func(t *testing.T) string {
		t.Helper()
		src := "package main\n\nfunc main() {\n    " + body + "\n    Println(s)\n}\n"
		full := renderRepro(t, "esc.gala", src)
		line, _, found := strings.Cut(full, "\n")
		require.True(t, found, "rendered diagnostic was a single line: %q", full)
		return line
	}
}

// renderRepro transpiles src and renders the resulting error the way the CLI
// does: no color, with src supplied as the fallback source so the framed
// snippet is built from the in-memory repro rather than a file on disk.
func renderRepro(t *testing.T, path, src string) string {
	t.Helper()
	_, err := newDocGuardTranspiler().Transpile(src, path)
	require.Error(t, err, "repro was expected to fail to compile")
	return galaerr.RenderRich(err, galaerr.Options{
		FallbackPath:   path,
		FallbackSource: src,
		Color:          false,
	})
}

// renderGoModuleNotRequiredRepro drives GALA-E0020 for a Go import that no
// module the build requires provides. The CLI builder tells the analyzer which
// modules gala.mod requires; here the main module alone is required.
func renderGoModuleNotRequiredRepro(t *testing.T) string {
	t.Helper()
	const path = "main.gala"
	src := `package main

import "github.com/spf13/cobra"

func main() {
    val cmd = &cobra.Command(Use = "app")
    Println(cmd.Use)
}
`
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewBatchAnalyzer(p, getStdSearchPath(), t.TempDir())
	a.SetRequiredModules([]string{"example.com/app"})
	_, err := newCheckedTranspiler(p, a, transformer.NewGalaASTTransformer(), generator.NewGoCodeGenerator()).Transpile(src, path)
	require.Error(t, err, "repro was expected to fail to compile")
	return galaerr.RenderRich(err, galaerr.Options{FallbackPath: path, FallbackSource: src, Color: false})
}

// renderQualifiedVariantRepro drives GALA-E0018 at a call site that names the
// constructor through an ordinary import (`cmdpkg.NoCmd()`). The sealed type
// has to live in a real sibling package for the qualifier to exist at all, so
// this repro needs files on disk.
//
// This is the shape that catches a hint regressing to bare names: neither
// `Cmd` nor `NoCmd` is in scope in main.gala, so a bare suggestion here fails
// to compile with `undefined: NoCmd`.
func renderQualifiedVariantRepro(t *testing.T) string {
	t.Helper()
	// Import paths are resolved by stripping the module prefix and looking the
	// remainder up under a search root, so the sibling package is written as
	// <searchRoot>/cmdpkg and imported under the module's own prefix. The
	// directory name has to match the package name for the analyzer to
	// register it.
	searchRoot := t.TempDir()
	pkgDir := filepath.Join(searchRoot, "cmdpkg")
	require.NoError(t, os.MkdirAll(pkgDir, 0o755))

	cmdSrc := `package cmdpkg

sealed type Cmd[T any] {
    case NoCmd()
    case RunCmd(arg T)
}
`
	require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "cmd.gala"), []byte(cmdSrc), 0o600))

	mainDir := filepath.Join(searchRoot, "main")
	require.NoError(t, os.MkdirAll(mainDir, 0o755))
	mainSrc := `package main

import "martianoff/gala/cmdpkg"

func main() {
    val x = cmdpkg.NoCmd()
    Println(x)
}
`
	mainPath := filepath.Join(mainDir, "main.gala")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainSrc), 0o600))

	_, err := newDocGuardTranspilerWithPaths(searchRoot).Transpile(mainSrc, mainPath)
	require.Error(t, err, "repro was expected to fail to compile")

	rendered := galaerr.RenderRich(err, galaerr.Options{
		FallbackPath:   mainPath,
		FallbackSource: mainSrc,
		Color:          false,
	})
	rendered = strings.ReplaceAll(rendered, mainPath, "main.gala")
	rendered = strings.ReplaceAll(rendered, filepath.ToSlash(mainPath), "main.gala")
	return rendered
}

// builtinNameFromGoMain and builtinNameFromGoBridge are GALA-E0107's repro:
// a package whose hand-written Go calls max, next to a GALA function max.
const (
	builtinNameFromGoMain = `package main

func max(a int, b int) int = if (a > b) a else b

func main() {
    Println(larger(1, 2))
}
`
	builtinNameFromGoBridge = `package main

func larger(a, b int) int { return max(a, b) }
`
)

// renderBuiltinNameFromGoRepro drives GALA-E0107.
func renderBuiltinNameFromGoRepro(t *testing.T) string {
	return renderReproWithGo(t, builtinNameFromGoMain, builtinNameFromGoBridge)
}

// rangeNoCoreMain and rangeNoCoreBridge are GALA-E0142's repro: a range over
// a type parameter whose Go constraint has no core type.
const (
	rangeNoCoreMain = `package main

func steps[T Number](n T) {
    for i := range n {
        Println(i)
    }
}

func main() {
    steps(3)
}
`
	rangeNoCoreBridge = `package main

type Number interface{ ~int | ~int64 }
`
)

// renderInternalPackageTypeRepro drives GALA-E0143: main.gala, at the root of
// module example.com/app, wraps a value of a type of
// example.com/app/lib/internal/opts in Some.
func renderInternalPackageTypeRepro(t *testing.T) string {
	t.Helper()
	return renderModuleRepro(t, "example.com/app", map[string]string{
		"lib/internal/opts/opts.go": internalTypeOpts,
		"lib/lib.go":                internalTypeLib,
	}, internalTypeMain)
}

// renderModuleRepro renders the error of mainSrc as main.gala at the root of
// module module, with the Go files files (module-relative paths) on disk
// beside it. Each repro takes a module of its own: the analysis of one
// module's packages is kept for the next repro of the same module.
func renderModuleRepro(t *testing.T, module string, files map[string]string, mainSrc string) string {
	t.Helper()
	dir := t.TempDir()
	write := func(rel, content string) {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	}
	write("go.mod", "module "+module+"\n\ngo 1.23\n")
	for rel, content := range files {
		write(rel, content)
	}
	originalWd, err := os.Getwd()
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Chdir(originalWd) })
	require.NoError(t, os.Chdir(dir))
	mainPath := filepath.Join(dir, "main.gala")
	write("main.gala", mainSrc)

	rendered := renderRepro(t, mainPath, mainSrc)
	rendered = strings.ReplaceAll(rendered, mainPath, "main.gala")
	return strings.ReplaceAll(rendered, filepath.ToSlash(mainPath), "main.gala")
}

// internalTypeOpts, internalTypeLib and internalTypeMain are GALA-E0143's
// repro, as its page quotes them; hiddenStructLib and hiddenStructMain are
// GALA-E0090's.
const (
	hiddenStructLib = `package lib

func Stats() struct{ hits int } { return struct{ hits int }{3} }
`
	hiddenStructMain = `package main

import "example.com/stats/lib"

func main() {
    val s = Some(lib.Stats())
    Println(s.IsDefined())
}
`
	internalTypeOpts = `package opts

type Options struct{ N int }
`
	internalTypeLib = `package lib

import "example.com/app/lib/internal/opts"

func New(n int) *opts.Options { return &opts.Options{N: n} }
`
	internalTypeMain = `package main

import "example.com/app/lib"

func main() {
    val o = Some(lib.New(5))
    Println(o.IsDefined())
}
`
)

// renderUnexportedGoTypeRepro drives GALA-E0151: main.gala, at the root of
// module example.com/callbacks, passes a lambda for a callback of
// example.com/callbacks/lib over lib's unexported type state.
func renderUnexportedGoTypeRepro(t *testing.T) string {
	t.Helper()
	return renderModuleRepro(t, "example.com/callbacks", map[string]string{
		"lib/lib.go": unexportedTypeLib,
	}, unexportedTypeMain)
}

// unexportedTypeLib and unexportedTypeMain are GALA-E0151's repro, as its
// page quotes them.
const (
	unexportedTypeLib = `package lib

type state struct{ n int }

func Handle(h func(*state) error) error { return h(&state{}) }
`
	unexportedTypeMain = `package main

import "example.com/callbacks/lib"

func main() {
    Println(lib.Handle((s) => nil) == nil)
}
`
)

// renderReproWithGo transpiles mainSrc as main.gala with the hand-written Go
// goSrc beside it on disk, where the analyzer reads it, and renders the
// resulting error as renderRepro does.
func renderReproWithGo(t *testing.T, mainSrc, goSrc string) string {
	t.Helper()
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bridge.go"), []byte(goSrc), 0o600))
	mainPath := filepath.Join(dir, "main.gala")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainSrc), 0o600))

	rendered := renderRepro(t, mainPath, mainSrc)
	rendered = strings.ReplaceAll(rendered, mainPath, "main.gala")
	return strings.ReplaceAll(rendered, filepath.ToSlash(mainPath), "main.gala")
}

// renderUnexportedPredicateRepro drives GALA-E0083: main calls the private
// is<Variant> predicate of a sealed type declared in a sibling package.
func renderUnexportedPredicateRepro(t *testing.T) string {
	return renderShapesImportRepro(t, `package shapes

sealed type Shape {
    case Circle(R int)
    case Dot()
}
`, `package main

import "martianoff/gala/shapes"

func round(s shapes.Shape) bool = s.isCircle()

func main() {
    Println(round(shapes.Dot()))
}
`)
}

// renderUnexportedPatternFieldRepro is the GALA-E0154 page's repro.
func renderUnexportedPatternFieldRepro(t *testing.T) string {
	return renderShapesImportRepro(t, `package shapes

struct Email(address string, Verified bool = false)

func ParseEmail(s string) Option[Email] = When(s.Size() > 2, Email(s))

func (e Email) Address() string = e.address
`, `package main

import "martianoff/gala/shapes"

func show(e shapes.Email) string = e match {
    case shapes.Email(a, true) => s"$a, verified"
    case _                     => "not verified"
}

func main() {
    Println(shapes.ParseEmail("a@b").Map((e) => show(e)))
}
`)
}

// renderShapesImportRepro renders the diagnostic mainSrc, which imports the
// package shapes of source shapesSrc, fails with.
func renderShapesImportRepro(t *testing.T, shapesSrc, mainSrc string) string {
	t.Helper()
	searchRoot := t.TempDir()
	pkgDir := filepath.Join(searchRoot, "shapes")
	require.NoError(t, os.MkdirAll(pkgDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(pkgDir, "shapes.gala"), []byte(shapesSrc), 0o600))

	mainDir := filepath.Join(searchRoot, "main")
	require.NoError(t, os.MkdirAll(mainDir, 0o755))
	mainPath := filepath.Join(mainDir, "main.gala")
	require.NoError(t, os.WriteFile(mainPath, []byte(mainSrc), 0o600))

	_, err := newDocGuardTranspilerWithPaths(searchRoot).Transpile(mainSrc, mainPath)
	require.Error(t, err, "repro was expected to fail to compile")

	rendered := galaerr.RenderRich(err, galaerr.Options{
		FallbackPath:   mainPath,
		FallbackSource: mainSrc,
		Color:          false,
	})
	rendered = strings.ReplaceAll(rendered, mainPath, "main.gala")
	rendered = strings.ReplaceAll(rendered, filepath.ToSlash(mainPath), "main.gala")
	return rendered
}

// renderDotImportCollisionRepro drives GALA-E0032. The collision is a property
// of two packages both exporting a name, so both have to exist on disk for the
// analyzer to discover their exports — an in-memory single file cannot express
// it. The reported package names come from the `package` clauses, not the
// import paths, so the module prefix used here does not leak into the message
// the page quotes.
func renderDotImportCollisionRepro(t *testing.T) string {
	t.Helper()
	pkgs := map[string]string{}
	for _, pkg := range []string{"pkg_a", "pkg_b"} {
		pkgs[pkg+"/"+pkg+".gala"] = "package " + pkg + "\n\nfunc Greet() string = \"hello from " + pkg + "\"\n"
	}
	return renderSiblingPackageRepro(t, pkgs, `package main

import (
    . "martianoff/gala/pkg_a"
    . "martianoff/gala/pkg_b"
)

func main() {
    Println("hi")
}
`)
}

// renderDotImportPreludeAmbiguityRepro drives GALA-E0087: main dot-imports a
// package that declares a function named like std's Void type and calls it
// by its bare name.
func renderDotImportPreludeAmbiguityRepro(t *testing.T) string {
	t.Helper()
	return renderSiblingPackageRepro(t, map[string]string{
		"util/util.gala": "package util\n\nfunc Void() = Println(\"cleanup done\")\n",
	}, `package main

import . "martianoff/gala/util"

func main() {
    Void()
}
`)
}

// renderSiblingPackageRepro writes pkgs (source by path relative to a temp search
// root, imported as martianoff/gala/<dir>) beside main/main.gala holding
// mainSrc, transpiles main and renders the error it fails with, its path
// shown as main.gala.
func renderSiblingPackageRepro(t *testing.T, pkgs map[string]string, mainSrc string) string {
	t.Helper()
	searchRoot := writeGalaModule(t, pkgs)
	mainPath := filepath.Join(searchRoot, "main", "main.gala")
	require.NoError(t, os.MkdirAll(filepath.Dir(mainPath), 0o755))
	require.NoError(t, os.WriteFile(mainPath, []byte(mainSrc), 0o600))

	_, err := newDocGuardTranspilerWithPaths(searchRoot).Transpile(mainSrc, mainPath)
	require.Error(t, err, "repro was expected to fail to compile")

	rendered := galaerr.RenderRich(err, galaerr.Options{
		FallbackPath:   mainPath,
		FallbackSource: mainSrc,
		Color:          false,
	})
	rendered = strings.ReplaceAll(rendered, mainPath, "main.gala")
	rendered = strings.ReplaceAll(rendered, filepath.ToSlash(mainPath), "main.gala")
	return rendered
}

// renderUnresolvedSymbolRepro drives GALA-E0025. The offending file has to sit
// next to a sibling that *does* import the package, because the point of the
// code is that a sibling's imports do not propagate — so the repro needs real
// files on disk for the analyzer's sibling discovery to find.
func renderUnresolvedSymbolRepro(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "effects")
	require.NoError(t, os.MkdirAll(dir, 0o755))

	seedSrc := `package effects

import . "martianoff/gala/collection_immutable"

func Seed() Array[string] = ArrayOf("a", "b")
`
	labelsSrc := `package effects

func BuildLabels(n int) Array[string] = ArrayTabulate(n, (i) => s"row=$i")
`
	require.NoError(t, os.WriteFile(filepath.Join(dir, "seed.gala"), []byte(seedSrc), 0o600))
	labelsPath := filepath.Join(dir, "labels.gala")
	require.NoError(t, os.WriteFile(labelsPath, []byte(labelsSrc), 0o600))

	_, err := newDocGuardTranspiler().Transpile(labelsSrc, labelsPath)
	require.Error(t, err, "repro was expected to fail to compile")

	rendered := galaerr.RenderRich(err, galaerr.Options{
		FallbackPath:   labelsPath,
		FallbackSource: labelsSrc,
		Color:          false,
	})
	// The temp directory is per-run, so the absolute path in the locus is not
	// stable text a doc page could quote. Normalize it to the workspace-
	// relative name the page shows.
	rendered = strings.ReplaceAll(rendered, labelsPath, "effects/labels.gala")
	rendered = strings.ReplaceAll(rendered, filepath.ToSlash(labelsPath), "effects/labels.gala")
	return rendered
}

func newDocGuardTranspiler() transpiler.Transpiler {
	return newDocGuardTranspilerWithPaths()
}

// newDocGuardTranspilerWithPaths builds a transpiler whose analyzer searches
// the std sources plus any extra roots, so a repro can import a package it
// wrote into a temp directory.
func newDocGuardTranspilerWithPaths(extraRoots ...string) transpiler.Transpiler {
	p := transpiler.NewAntlrGalaParser()
	a := analyzer.NewGalaAnalyzer(p, append(getStdSearchPath(), extraRoots...))
	tr := transformer.NewGalaASTTransformer()
	g := generator.NewGoCodeGenerator()
	return newCheckedTranspiler(p, a, tr, g)
}

// readErrorDoc returns the text of docs/errors/<code>.md. getStdSearchPath
// already resolves the workspace root for this package's tests — through Bazel
// runfiles when the test runs under Bazel, by walking up to go.mod otherwise —
// and the pages sit under that same root in both layouts, so it doubles as the
// doc root and no second lookup strategy is needed.
//
// Newlines are normalized so the comparison does not depend on how git checked
// the page out: the renderer always emits "\n", and a CRLF working copy on
// Windows would otherwise fail every case for a reason that has nothing to do
// with message drift.
func readErrorDoc(t *testing.T, code galaerr.ErrorCode) string {
	t.Helper()
	roots := getStdSearchPath()
	require.NotEmpty(t, roots, "could not locate the workspace root")

	rel := filepath.Join("docs", "errors", string(code)+".md")
	data, err := os.ReadFile(filepath.Join(roots[0], rel))
	require.NoError(t, err, docPageUnreadableMsg, rel)
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// docPageUnreadableMsg names the usual cause of an unreadable page. Under
// Bazel the likeliest reason is not a missing file but a page that exists in
// the source tree and was never added to the //docs/errors:error_docs
// filegroup, so it was not staged into the sandbox. A bare "no such file"
// sends the reader hunting for something that is sitting right there.
const docPageUnreadableMsg = "could not read %s. If the page exists in the " +
	"source tree, it is probably missing from the //docs/errors:error_docs " +
	"filegroup, so it was not staged into the test sandbox."
