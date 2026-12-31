package galaerr

import (
	"errors"
	"fmt"
	"strings"
)

// ErrorType defines the category of the error.
type ErrorType string

const (
	TypeSyntax   ErrorType = "SyntaxError"
	TypeSemantic ErrorType = "SemanticError"
)

// GalaError is the interface for all GALA-related errors.
type GalaError interface {
	error
	Type() ErrorType
}

// BaseError provides common fields for GALA errors.
type BaseError struct {
	Msg     string
	ErrType ErrorType
}

func (e *BaseError) Error() string {
	return fmt.Sprintf("[%s] %s", e.ErrType, e.Msg)
}

func (e *BaseError) Type() ErrorType {
	return e.ErrType
}

// SyntaxError represents an error during the parsing phase.
type SyntaxError struct {
	BaseError
	Line   int
	Column int
	// FilePath is the file the error was found in, stamped by WithFilePath
	// once the caller that knows the path has it. The parser itself reports a
	// position but not a path, and without this the rich renderer had nothing
	// to re-read for its snippet: `gala build` and `gala run` pass no fallback
	// source, so a syntax error printed with no locus at all — no file, no
	// line — while `gala transpile`, which does pass one, framed it correctly.
	// Error() ignores this field, so the terse form the LSP and tests match
	// against is unchanged.
	FilePath string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("[%s] line %d:%d %s", e.ErrType, e.Line, e.Column, e.Msg)
}

// SemanticError represents an error during the transformation/transpilation phase.
//
// Stable error codes (A8): the optional Code field tags the error with a short
// identifier (e.g., "GALA-E0042") that tools, tests, and documentation can
// link against. Codes live in the ErrorCode constants below; new codes should
// be appended (never renumbered) and documented under docs/errors/<code>.md
// once that directory is added. Errors without a Code still render cleanly.
type SemanticError struct {
	BaseError
	Line     int
	Column   int
	FilePath string
	Code     ErrorCode // optional stable error code; empty = uncoded
	Hint     string    // optional remediation hint shown after the message

	// EndColumn is an OPTIONAL exact end for the error's source span, given as
	// a 0-based rune index that is EXCLUSIVE of the last character (i.e. one
	// past the final rune of the offending token). It is additive: the point
	// (Line, Column) still identifies where the error starts, and the zero
	// value leaves the span unset. A value strictly greater than Column marks
	// a real span whose width is EndColumn-Column; anything else (0, or <=
	// Column) means "no exact span — let the renderer derive one by scanning
	// the token on the source line". Error() ignores this field so existing
	// text output is unchanged; only the rich CLI renderer consumes it.
	EndColumn int
}

// HasSpan reports whether an exact source span was recorded on the error.
func (e *SemanticError) HasSpan() bool {
	return e.EndColumn > e.Column
}

// WithSpan records an exact end column (0-based, exclusive rune index) for the
// error's source span and returns the receiver for fluent construction. It is
// additive — the error's start point (Line, Column) and every other field are
// left untouched — so callers that do not set a span keep the previous
// derive-at-render behavior. Passing an endColumn that is not strictly greater
// than Column leaves the span unset.
func (e *SemanticError) WithSpan(endColumn int) *SemanticError {
	e.EndColumn = endColumn
	return e
}

func (e *SemanticError) Error() string {
	prefix := string(e.ErrType)
	if e.Code != "" {
		prefix = fmt.Sprintf("%s %s", e.ErrType, e.Code)
	}
	msg := e.Msg
	if e.Hint != "" {
		msg = msg + " (hint: " + e.Hint + ")"
	}
	if e.Line > 0 {
		if e.FilePath != "" {
			return fmt.Sprintf("[%s] %s:%d:%d %s", prefix, e.FilePath, e.Line, e.Column, msg)
		}
		return fmt.Sprintf("[%s] line %d:%d %s", prefix, e.Line, e.Column, msg)
	}
	return fmt.Sprintf("[%s] %s", prefix, msg)
}

// ErrorCode is a short stable identifier for a class of semantic errors.
// Codes are opaque tokens rendered verbatim in error output.
type ErrorCode string

// Stable error codes. New codes append; do not renumber existing codes.
// Keep this list alphabetical by code for easy maintenance.
const (
	// E0001: recursive Immutable[T] wrap (e.g., Immutable[Immutable[int]]).
	CodeRecursiveImmutable ErrorCode = "GALA-E0001"

	// E0002: non-exhaustive match on a sealed type.
	CodeNonExhaustiveMatch ErrorCode = "GALA-E0002"

	// E0003: match expression missing a default case on a non-sealed subject.
	CodeMissingDefault ErrorCode = "GALA-E0003"

	// E0004: sealed variant pattern binds wrong number of fields.
	CodeVariantArityMismatch ErrorCode = "GALA-E0004"

	// E0005: extractor referenced in a pattern has no Unapply method.
	CodeMissingUnapply ErrorCode = "GALA-E0005"

	// E0006: multiple default cases in a single match expression.
	CodeMultipleDefaults ErrorCode = "GALA-E0006"

	// E0007: slice literal in GALA source; slices are not a first-class literal.
	CodeSliceLiteralNotSupported ErrorCode = "GALA-E0007"

	// E0008: map literal in GALA source; maps are not a first-class literal.
	CodeMapLiteralNotSupported ErrorCode = "GALA-E0008"

	// E0009: pattern AST node the transformer does not recognize (defensive).
	CodeUnknownPatternType ErrorCode = "GALA-E0009"

	// E0010: sibling .gala files in the same directory declare different packages.
	CodeDuplicatePackageName ErrorCode = "GALA-E0010"

	// E0011: type with the same name declared more than once in a package.
	CodeTypeRedefinition ErrorCode = "GALA-E0011"

	// E0012: method with the same name declared more than once on a type.
	CodeMethodRedefinition ErrorCode = "GALA-E0012"

	// E0013: non-defaulted parameter follows a parameter with a default value.
	CodeParamMissingDefaultAfterDefault ErrorCode = "GALA-E0013"

	// E0014: default value expression type does not match the parameter type.
	CodeParamDefaultTypeMismatch ErrorCode = "GALA-E0014"

	// E0015: bare `return` inside a match branch that is used as a value.
	// The match is wrapped in an IIFE whose return type is non-void, so a
	// bare `return` would produce invalid Go. Users intending to early-exit
	// the enclosing function must restructure the code (e.g., `.Recover`, or
	// pattern-match on the value first and then return outside the match).
	CodeBareReturnInValueMatch ErrorCode = "GALA-E0015"

	// E0016 is retired and its number is not reused. It rejected a generic
	// struct field named like another generic type of the same package; such
	// fields are now accepted.

	// E0017: an unhandled panic inside the transformer was caught and
	// surfaced as a coded error. Indicates a transpiler bug; the user is
	// asked to file an issue with the offending source snippet.
	CodeInternalTransformerPanic ErrorCode = "GALA-E0017"

	// E0018: a sealed-variant zero-arg constructor (e.g. `NoCmd()` from
	// `sealed type Cmd[T] = case NoCmd() | case RunCmd(arg: T)`) appears in
	// a position where the parent's type parameter cannot be inferred —
	// no enclosing match subject, val annotation, or function return type
	// pins it. Without that signal the transpiler can only emit an
	// untyped `Variant{}` literal that Go cannot instantiate.
	CodeSealedVariantUninferred ErrorCode = "GALA-E0018"

	// E0019: empty parenthesized expression `()` in expression position.
	// The grammar permits the form, but GALA has no unit/void value the
	// transpiler can emit for it. Common offender: a void match arm
	// written as `case _ => ()` — replace with a real statement (e.g.
	// `case _ => Println("…")`) or remove the arm if it cannot occur.
	CodeEmptyParenExpression ErrorCode = "GALA-E0019"

	// E0020: an `import` statement (or directory walk) references a GALA
	// package the analyzer cannot locate on its search paths. Distinct
	// from a malformed import (parser error) — the path is well-formed
	// but no matching directory exists in the workspace.
	CodePackageNotFound ErrorCode = "GALA-E0020"

	// E0021 and E0022 are retired and their numbers are not reused. They
	// reported unification and occurs-check failures of the Hindley-Milner
	// engine the transformer once used as a fallback, and were never surfaced.

	// E0023: an identifier used in value position resolves to nothing —
	// not a binding in an enclosing scope, not a declaration in the
	// current package (its siblings included), not an export of any
	// imported package, not a package qualifier, and not a language
	// builtin. Usually a misspelling, a missing import, or a reference
	// outside the scope where the name is bound. Raised by the analyzer's
	// scope walk (see the undefined-symbol pass). Distinct from E0025,
	// which polices *which file* the import was declared in rather than
	// whether the name exists at all.
	CodeUndefinedVariable ErrorCode = "GALA-E0023"

	// E0024 is retired and its number is not reused. It reported an
	// expression the Hindley-Milner fallback engine could not handle, and was
	// never surfaced.

	// E0025: a type or function name was used unqualified but does not
	// resolve through the file's explicit imports, dot imports, std
	// prelude, or the current package's siblings. GALA mirrors Go's
	// rule: cross-package symbols require an explicit `import "..."`
	// (or `import . "..."`) in the file that uses them. Sibling files'
	// imports do not propagate.
	CodeUnresolvedCrossPackageSymbol ErrorCode = "GALA-E0025"

	// E0026: an unqualified sealed-variant constructor name matches a case
	// in two or more dot-imported sealed types. The transpiler cannot
	// pick one without silently shadowing the others, so it asks the user
	// to qualify the call site (`pkg.Variant(...)`) to disambiguate. Local
	// (same-package) declarations always shadow dot-imports, so this code
	// only fires when the conflict is across two imports.
	CodeAmbiguousSealedVariant ErrorCode = "GALA-E0026"

	// E0027: a top-level function with the same name is declared more than
	// once within a package. Mirrors Go's "redeclared in this block" rule.
	// The analyzer previously silently overwrote the earlier metadata entry
	// with the latter one, causing the second declaration to win and the
	// first to be lost; now both are surfaced as a hard error so the user
	// can rename or remove one.
	CodeFunctionRedeclared ErrorCode = "GALA-E0027"

	// E0028: a type alias (`type Foo = Bar`) with the same name is declared
	// more than once in the same file. Without this guard the second
	// alias silently replaced the first in the transformer's lookup table,
	// leading to surprising type resolution at unrelated call sites.
	CodeTypeAliasRedeclared ErrorCode = "GALA-E0028"

	// E0029: an interface lists two method specs with the same name. The
	// earlier method metadata was silently overwritten by the later one,
	// which could mask a parameter-list or return-type mismatch the user
	// intended to keep distinct (and would have hit at the Go compiler
	// otherwise, with a less useful message).
	CodeInterfaceMethodRedeclared ErrorCode = "GALA-E0029"

	// E0030: a struct declares two fields with the same name. The earlier
	// field type was silently overwritten by the later one, and the
	// `FieldNames` slice would contain the name twice — producing invalid
	// Go output. Rejecting at the analyzer keeps the error close to the
	// source.
	CodeStructFieldRedeclared ErrorCode = "GALA-E0030"

	// E0031: a sealed type lists two `case` variants with the same name.
	// The earlier variant's companion type, Apply/Unapply, and isXxx
	// methods would all be overwritten by the later variant, so only one
	// remained reachable — silent loss of code the user wrote.
	CodeSealedVariantCaseRedeclared ErrorCode = "GALA-E0031"

	// E0032: two dot-imported packages export the same identifier. Go
	// would reject the resulting generated code with "redeclared in this
	// block"; surfacing the collision at the GALA level lets the user
	// resolve it by qualifying or aliasing one import. Previously this
	// case was reported as an uncoded semantic error.
	CodeDotImportCollision ErrorCode = "GALA-E0032"

	// E0033: a lambda parameter has no type annotation and no expected type
	// can be inferred from the surrounding context (e.g. `val f = (x) => x + 1`
	// with no declared type, or a lambda element of an untyped collection
	// literal). Emitting `any` for the parameter would violate the
	// concrete-types invariant and produce Go that either fails to compile or
	// silently erases the type. The author must annotate the parameter
	// (`(x int) => ...`) or place the lambda in a typed context that supplies
	// the parameter types.
	CodeUntypedLambdaParam ErrorCode = "GALA-E0033"

	// E0034: a function/method parameter or struct-shorthand field has no type
	// annotation. Unlike lambda parameters, these declaration sites have no
	// surrounding context to infer from, so every parameter/field must state its
	// own type. This most often surfaces from Go-style grouped syntax such as
	// `func add(a, b int)` or `struct Point(X, Y int)`, which GALA does not
	// support — each parameter or field must be typed individually
	// (`func add(a int, b int)`, `struct Point(X int, Y int)`). Emitting `any`
	// for the untyped parameter would violate the concrete-types invariant.
	CodeUntypedParam ErrorCode = "GALA-E0034"

	// E0035: a bare Go builtin (append, make, new, cap, copy, delete, close,
	// complex, real, imag, panic, recover, len, min, max, clear) was called as
	// a function; the parser reports a `make` whose type argument no GALA
	// expression can spell (`make([]int, n)`) from its tokens. These
	// are the last symbols that resolved with no import and no GALA declaration
	// — an implicit Go leakage the language forbids. Each has a GALA-native or
	// sanctioned interop replacement (`.Size()`/`.ByteSize()`, the go_interop
	// wrappers, go_builtins.Panic, Option/Try/Either). The check is
	// resolver-aware: a user-defined function of the same name (e.g. a local
	// `func delete(...)`) is not a builtin and is left untouched.
	CodeForbiddenGoBuiltin ErrorCode = "GALA-E0035"

	// E0037: a closure (explicit lambda or by-name thunk) passed to a
	// concurrency boundary — a parameter typed `Sendable[F]`, as used by
	// Future / FutureOn / go_interop.Spawn — captures a binding that is not
	// safe to share across a goroutine. Two shapes trigger it: capturing a
	// reassignable `var` (a data race on the variable slot if the enclosing
	// scope reassigns it while the goroutine runs) and capturing a `val` whose
	// type is not deeply immutable (a race on the shared mutable pointee, e.g.
	// a collection_mutable value, a struct with a `var` field, or a Go-interop
	// reference type). The weaker boundary `AsyncCallback[F]`, as used by the
	// callbacks of Future's methods, rejects only the first. The fix is to
	// snapshot the value into an immutable `val`, switch to an immutable collection, or restructure so the closure returns
	// the value instead of capturing it. The advanced escape hatch is raw
	// go_interop / goroutines, which opt out of the check.
	CodeUnshareableCapture ErrorCode = "GALA-E0037"

	// E0036: a Go-only statement keyword (defer, go, goto, fallthrough, select,
	// chan) appeared as a bare identifier statement. These are not part of
	// GALA's grammar; they only "worked" as an accident of the final gofmt pass
	// re-absorbing the following statement (e.g. `defer` + `f.Close()` gluing
	// into a Go DeferStmt). GALA expresses cleanup with the `resource`
	// combinators (Using/Bracket/WithLock, or a `use` binding) and goroutines
	// with go_interop.Spawn, so the bare keywords are a hard error. No binding
	// can share the name: declaring one is GALA-E0055.
	CodeForbiddenStatementKeyword ErrorCode = "GALA-E0036"

	// E0038: a string, rune, interpolated (`s"…"`) or format (`f"…"`) literal
	// contains an escape sequence Go does not recognise (e.g. `"(\d{4})"`, a
	// regular expression whose backslash was not doubled). GALA's lexer accepts
	// a backslash followed by ANY character, and a literal's raw text is copied
	// verbatim into the generated Go, so an unrecognised escape used to travel
	// straight through into Go source where it is also invalid — producing
	// output that does not compile. Validating the literal at its GALA position
	// reports the offending escape in the file the user actually wrote.
	CodeInvalidStringEscape ErrorCode = "GALA-E0038"

	// E0039: a match arm's pattern is a bare identifier that names a
	// field-bearing `case` variant of the type being matched (e.g. `case Some`
	// against an `Option[T]`, or `case Circle` against a `Shape`). A bare
	// identifier in pattern position is a variable binding, and a binding
	// matches every value — so the arm becomes a catch-all that swallows the
	// other variants while reading like a test for this one. The program
	// compiles and produces the wrong answer. Field-bearing variants must be
	// spelled with parentheses (`case Circle(_)`).
	CodeBareVariantBinding ErrorCode = "GALA-E0039"

	// E0040: a Go slice (`[]T`) or map (`map[K]V`) type was written inside an
	// EXPRESSION — most often as an explicit type argument
	// (`EmptyHashMap[string, []byte]()`), but also as a conversion
	// (`[]byte(s)`) or a bare composite-literal type. Go slice and map types
	// are an interop surface, not first-class GALA types: they may be written
	// only where a TYPE is expected (function signature, struct field, `val`/
	// `var` annotation, type alias — including as a type argument of a generic
	// type in one of those positions). Expression position is not one of them,
	// and the grammar reflects that: bracketed arguments after an expression
	// are parsed as an expression list, which `[]T` is not.
	//
	// Without this code the failure surfaced as ANTLR's raw recovery message,
	// `missing '{' at '('` — the parser had fallen back to the composite-literal
	// alternative (`type '{' … '}'`), whose type does admit `[]T`, and then
	// demanded the brace. That message named neither the offending type nor the
	// rule, and pointed at the token after it, which sent readers looking for an
	// unbalanced brace instead of the Go type they had written.
	CodeGoTypeInExpression ErrorCode = "GALA-E0040"

	// E0041: an import names a package under an `internal` directory that the
	// importing package is not allowed to see. GALA uses Go's rule verbatim:
	// `a/b/c/internal/d` is importable only from the tree rooted at `a/b/c`,
	// so a dependency's internal packages are private to that dependency, and
	// a nested `sub/internal/...` is private to `sub/`.
	//
	// The rule was always enforced — but by the Go compiler, against the
	// GENERATED code, long after the transpiler had already resolved and
	// transpiled the forbidden package. That produced errors like
	//
	//	gen\main.gen.go:6:8: use of internal package
	//	gala-build-workspace/gen/sub/internal/deep not allowed
	//
	// naming a file the user never wrote and an import path that exists only
	// inside the build workspace. Checking at import-resolution time reports
	// the violation at the `import` line of the .gala file, in terms of the
	// path the user actually typed.
	//
	// The check fails open when the importing package's own import path cannot
	// be determined (no module root, or a file outside it), leaving the Go
	// compiler as the backstop rather than guessing.
	CodeInternalPackageImport ErrorCode = "GALA-E0041"

	// E0042: a lambda was written with an unparenthesized parameter, as in
	// `xs.Map(x => x * 2)`. GALA's lambdaExpression requires a `parameters`
	// list, so the single-parameter shorthand Scala, Kotlin, JS and C# all
	// accept is a syntax error here — and one the parser reports badly: the bare
	// form produced up to four cascading errors, each dumping the twenty-odd
	// tokens the parser would have accepted, and none of them naming the
	// missing parentheses.
	//
	// The grammar is deliberately NOT relaxed to admit the bare form. `pattern`
	// reaches `expression`, which reaches `primaryExpr`, whose FIRST
	// alternative is `lambdaExpression` — so a bare-identifier lambda would
	// make `case x => body` ambiguous, and the parser would resolve it silently to
	// the lambda reading rather than erroring. A mis-parse that still compiles
	// is a worse outcome than the syntax error this code replaces.
	CodeBareLambdaParam ErrorCode = "GALA-E0042"

	// E0043: a type name was called as if it were a constructor, as in
	// `Array(1, 2, 3)`. GALA builds collections through named constructor
	// functions (`ArrayOf`, `ListOf`, `HashMapOf`, `EmptyArray`), so the type
	// name itself is not callable — but Scala spells the same thing
	// `List(1, 2, 3)`, which makes this a common first attempt.
	//
	// It fires only after every constructive reading has declined: a positional
	// struct constructor, a companion `Apply`, and a sealed-variant constructor
	// are all resolved earlier and are unaffected. Reaching the check means the
	// call was about to be emitted verbatim and left for `go build`, which
	// reported it as "cannot use generic type Array[T any] without
	// instantiation" — Go's vocabulary for a mistake made in GALA.
	CodeTypeUsedAsConstructor ErrorCode = "GALA-E0043"

	// E0044: a method was called on a value whose GALA type declares no such
	// method. The call used to be emitted verbatim and left to `go build`,
	// which reported it against the GENERATED expression rather than the
	// source — including the auto-unwrap `.Get()` calls the transpiler inserts
	// for Immutable[T], which the user never wrote:
	//
	//	xs.Get().Filter(func(x int) bool {…}).Sum undefined
	//	  (type collection_immutable.Array[int] has no field or method Sum)
	//
	// The check is deliberately conservative. It fires only when the receiver's
	// GALA type is known AND fully concrete, and never for the methods the
	// transformer synthesizes (Copy, Equal, Apply, Unapply, String, is<Variant>
	// and the codec pair), which are absent from TypeMetadata.Methods because
	// no one declared them in source.
	CodeUnknownMethod ErrorCode = "GALA-E0044"

	// E0045: a struct constructor call omitted a field that declares no
	// default. Call syntax — `Cfg(Name = "a")` and `Cfg("a")` alike — is a
	// constructor call and follows the rule function calls already follow:
	// an omitted parameter takes its default, and omitting one that has no
	// default is an error.
	//
	// Previously the omitted field silently took Go's zero value, which made
	// a declared default decorative (`Mask rune = '•'` produced NUL) and let
	// a literal that simply forgot a field compile with a zero in it. Both
	// are invisible at the call site, and a zero-valued rune/int/bool is
	// often a legal value, so nothing downstream could tell "omitted" from
	// "meant 0".
	//
	// Go-style literals (`Cfg{Name: "a"}`) are unaffected: they keep Go's
	// semantics, stay partial, and never consult defaults.
	CodeMissingStructField ErrorCode = "GALA-E0045"

	// E0046: a file imports the same package twice under the same local name.
	// A file's import declarations are merged on emit without deduping, so the
	// repeat reached `go build` as two identical import lines and was reported
	// against the generated file ("strings redeclared in this block", plus a
	// misleading "imported and not used" for a package used exactly as often
	// as it was imported). Neither message points at the source. The case
	// arises by adding an import block to a file that already has one further
	// down, past a comment banner. The same path under two different aliases
	// stays legal, as in Go.
	CodeDuplicateImport ErrorCode = "GALA-E0046"

	// E0047: an `if` was written with Go's initializer statement, as in
	// `if n, err := strconv.Atoi(s); err != nil { ... }`. The slot is in the
	// grammar — `ifStatement: 'if' (simpleStatement ';')? expression block` —
	// but is not part of GALA's statement surface, alongside the Go-only
	// keywords E0036 turns away. No documentation, stdlib source, example or
	// test uses it.
	//
	// It never lowered correctly either. The binding was transformed after the
	// condition and body that reference it, so the condition compared the
	// `std.Immutable[T]` wrapper rather than the value:
	//
	//	invalid operation: err != nil (mismatched types std.Immutable[error] and untyped nil)
	//
	// naming a wrapper the author never wrote. A multi-value initializer
	// lowers to a `var (...)` block, which Go rejects in that position
	// outright.
	//
	// Only the initializer is rejected: a plain condition, `else`, `else if`
	// and the if-expression `if (cond) a else b` are unaffected. The hint
	// names `Try`, which auto-wraps the Go `(T, error)` return this slot is
	// typically used to nil-test into Success/Failure.
	CodeIfInitializer ErrorCode = "GALA-E0047"

	// E0048: a method was declared on a type alias whose target is not a type
	// declared in this package — a primitive (`type Millis int64`) or an
	// imported type (`type Dur time.Duration`).
	//
	// `type X Y` lowers to the Go alias `type X = Y`, so the method's receiver
	// base type is Y itself. Go allows that only when Y is local, and the
	// transpiler emitted the declaration unchecked, so the rejection arrived
	// from the Go compiler against generated code:
	//
	//	cannot define new methods on non-local type DateTime
	//
	// naming a Go rule for a type the author declared in GALA.
	//
	// An alias to a struct declared in the same package keeps working, because
	// there the receiver base type is local and Go accepts it.
	CodeMethodOnNonLocalAlias ErrorCode = "GALA-E0048"

	// E0049: the GALA value of a Go call is used as something it is not.
	//
	// A Go call returning several results is one GALA value: `(T, error)` is a
	// Try[T], `(A, B)` a Tuple[A, B], `(A, B, error)` a Try[Tuple[A, B]]. Code
	// that expects the call's plain first result — `val data = os.ReadFile(p)`
	// passed where a []byte is expected, `resp.StatusCode` on the Try of
	// `http.Get(url)`, `val (data, err) = os.ReadFile(p)` — would otherwise
	// fail in Go against generated code. The diagnostic names the call and
	// the value it produces, and the hint lists the ways to reach the plain
	// value (`.Get()`, `.GetOrElse(...)`, `match`, or a multi-name binding
	// `val data, err = ...`).
	//
	// Also reported for a Go call returning more than ten values, which no
	// Tuple holds.
	CodeGoCallResultAsValue ErrorCode = "GALA-E0049"

	// E0050: a codec (`json.Codec[T]`, `yaml.Codec[T]`, `StructMeta[T]()`)
	// was requested for a struct with a field whose type has no encoding — a
	// function, a pointer, a Go slice or map, a sealed type, a generic struct,
	// a struct with no fields, a HashMap with non-string keys, or an Option
	// inside an Option — or for a requested type that is itself one of these.
	//
	// The generated EncodeFields/DecodeFields used to emit `null` for such a
	// field and skip it on decode, so the value was silently lost: encoding
	// succeeded and decoding returned a zero value. A shape the codec cannot
	// represent is now rejected where the codec is requested.
	CodeUnsupportedCodecField ErrorCode = "GALA-E0050"

	// E0051: the source text contains a character Go source may not contain:
	// invalid UTF-8, a NUL character, or a byte order mark anywhere but the
	// very start of the file. GALA copies a literal's raw text verbatim into
	// the generated Go, so inside a literal these used to reach Go source,
	// where they are illegal: NUL and U+FEFF surfaced as an internal
	// transpiler error, and invalid UTF-8 was silently decoded to U+FFFD,
	// compiling a string with a different value than the one written.
	CodeIllegalSourceCharacter ErrorCode = "GALA-E0051"

	// E0052: a named `func` was declared inside a function body, as in
	// `func main() { func helper(x int) int = x + 1 }`. The grammar admits a
	// function declaration wherever a statement goes, but a local named
	// function is not part of GALA: the language reference documents
	// functions only at the top level, and a local function is a lambda bound
	// to a `val`. Go has no nested named functions either, so the declaration
	// was emitted verbatim inside the enclosing body and the generated file
	// did not parse — reported as the internal-error code E0017 with a
	// "please file an issue" hint, for code that was simply not GALA.
	//
	// The hint rewrites the declaration's own signature as the equivalent
	// lambda, `val helper = (x int) int => ...`, since a lambda states its
	// result type in the same position. A generic function, one with a
	// default parameter value, or a method has no lambda form, and its hint
	// points at the top level instead.
	CodeNestedFunctionDeclaration ErrorCode = "GALA-E0052"

	// E0053: a pointer-receiver method is called on a value that must not be
	// copied — one holding a sync.Mutex, WaitGroup, atomic value, a
	// strings.Builder, bytes.Buffer, or a type with pointer Lock/Unlock
	// methods — and Go cannot address the receiver (a val, a val field, a
	// call result, a literal).
	//
	// Such a call runs on a copy (std.AddrOfCopy), which is harmless for
	// `url.URL.String` but wrong for these types: a copied Mutex locks
	// nothing and its Unlock is a fatal runtime error, and writes to a copied
	// Builder or Buffer are lost. The value has to live in a `var` or behind a
	// pointer. Printing such a value by a String declared on its pointer
	// receiver is the same call, and so is printing a value whose generated
	// String prints a field of such a type.
	CodeNoCopyReceiverCopied ErrorCode = "GALA-E0053"

	// E0054: a value was called as a function — a val, var or parameter, or a
	// struct field, whose type is not a function type and has no Apply
	// method, as in `val Red = Color(1)` followed by `Red()`.
	//
	// The call was emitted as written and left to `go build`, which reported
	// it against the generated expression, naming the `.Get()` unwrap the
	// transpiler inserts for a val:
	//
	//	invalid operation: cannot call Red.Get() (value of struct type Color): Color is not a function
	//
	// The check fires only when the value's type is known not to be callable:
	// a predeclared type such as int or string, or a GALA struct or sealed
	// type without an Apply method. A function-typed value, a type with Apply,
	// an interface, a type parameter and any type GALA cannot see into are
	// left alone.
	CodeValueCalledAsFunction ErrorCode = "GALA-E0054"

	// E0055: a name is spelled like a Go keyword the GALA grammar does not
	// reserve itself — break, chan, const, continue, default, defer,
	// fallthrough, go, goto, select, switch — as in `val go = 1`. GALA emits
	// names as written, so the generated Go did not parse and the author got
	// the internal GALA-E0017. The name is rejected wherever it appears (a
	// val, var, parameter, lambda parameter, pattern binding, struct field,
	// function, method, type, opaque type, type parameter, package name or
	// import alias), pointing at the declaration when there is one. A bare
	// `break` / `continue` statement is loop control, and the other bare statement
	// keywords stay with E0036.
	CodeGoKeywordAsName ErrorCode = "GALA-E0055"

	// E0056: a tuple destructuring declaration — `val (a, b) = pair` or
	// `var (a, b) = pair` — is malformed: it has no initializer (`var (a, b)`),
	// a type annotation (`var (a, b) Tuple[int, int] = pair`), or more than one
	// expression on the right. The grammar shares these slots with an ordinary
	// declaration, but a destructuring takes each name's type from the one
	// tuple it splits, so none of them has a meaning here. It also covers a
	// name count that differs from the tuple's arity (`var (a, b, c) = (1, 2)`).
	CodeMalformedTupleDestructure ErrorCode = "GALA-E0056"

	// E0057: a codec (`json.Codec[T]`, `yaml.Codec[T]`, `StructMeta[T]()`,
	// `Value[T]()`) would decode a struct with private fields whose Validate
	// method does not have the one signature decoding calls,
	// `func (x T) Validate() Try[T]` — a pointer receiver, a parameter, or
	// another result such as `error`. A struct with private fields is
	// decodable only through that method: decoding builds the raw value and
	// returns what Validate returns, so a value its constructor would refuse
	// is refused here too. Without any Validate method the codec is
	// GALA-E0050.
	CodeInvalidValidateSignature ErrorCode = "GALA-E0057"

	// E0058: GALA source names a type the transpiler generates for a codec —
	// `StructMeta_X`, `_StructMeta_X` or `_ValueMeta_X`, qualified or not. A
	// package's StructMeta reads and builds its structs' private fields.
	// Codecs reach it through `Codec[T]` and `StructMeta[T]()`, which check at
	// build time that the struct may be decoded; named directly, it skips that
	// check (a struct without Validate fails only at run time), and its
	// EncodeFields hands out fields the package keeps to itself. The names
	// are reserved for declarations too, where one could collide with what
	// the transpiler emits.
	CodeGeneratedCodecName ErrorCode = "GALA-E0058"

	// E0059: a `break` or `continue` cannot reach the loop it is meant to
	// control: it is not inside a `for` loop at all, it sits in a lambda
	// inside the loop (the lambda is a separate function), it sits in an arm
	// of a match or a branch of an if-expression whose value is used (that
	// construct is a value, so it must produce one), or it is used as a
	// value itself (`val x = break`). A `break` or `continue` in an arm of a
	// match used as a statement inside a loop is fine and controls that loop.
	CodeLoopControlOutsideLoop ErrorCode = "GALA-E0059"

	// E0060: a `val`, `var` or `:=` declaration binds its value to `_` alone —
	// `val _ = expr`, `var _ T = expr`, `_ := expr` — which binds nothing.
	// The expression belongs on its own as a statement. A `_` among several
	// names (`val a, _ = f()`, `val (_, b) = pair`) and `var _ T` with no
	// initializer are not affected.
	CodeBlankValDeclaration ErrorCode = "GALA-E0060"

	// E0061: a sealed variant is named where a type is expected, as in
	// `func radius(c Circle)` for `case Circle(R float64)` of `sealed type
	// Shape`. A variant is a constructor and an extractor, not a type: every
	// value it builds is a Shape. In generated Go the variant is an empty
	// companion struct, so a parameter of that type had no fields and a
	// Circle(...) value could not be passed to it, and a typed pattern
	// `case c: Circle` never matched. It is rejected in every type position
	// — parameter, result, field, val/var annotation, type argument, typed
	// pattern, alias target and composite literal — for a variant of a local
	// or an imported sealed type.
	CodeSealedVariantAsType ErrorCode = "GALA-E0061"

	// E0062: an `opaque type` is declared over a type it cannot be distinct
	// from in a useful way. The underlying type must be a scalar: bool,
	// string, an integer or floating-point kind (rune and byte included), an
	// alias that names one, or a Go named scalar such as time.Duration.
	// Another opaque type, a struct or sealed type, a GALA collection, a Go
	// slice, map, pointer or channel, an interface, a function type and a
	// bare type parameter are rejected, each with its own reason.
	CodeInvalidOpaqueUnderlying ErrorCode = "GALA-E0062"

	// E0063: a value of one opaque type is converted directly into another,
	// `OrderID(userID)`. Go allows it when both share an underlying type,
	// but turning one kind of ID into another is the mistake opaque types
	// exist to prevent; a deliberate change of kind goes through the
	// underlying type, `OrderID(int64(userID))`.
	CodeOpaqueToOpaqueConversion ErrorCode = "GALA-E0063"

	// E0064: an opaque type is used where its underlying type (or another
	// opaque type) is expected, or the underlying type where the opaque type
	// is expected — at an argument, a val/var declaration or assignment, a
	// return, or a constructor field. An opaque type never converts
	// implicitly in either direction; untyped constants (`42`, `"a"`) still
	// mix, as in Go.
	CodeOpaqueTypeMismatch ErrorCode = "GALA-E0064"

	// E0065: an opaque-type pattern `case UserID(...)` does not have exactly
	// one sub-pattern. The pattern unwraps the single underlying value, so
	// `case UserID(n)` binds it and `case UserID(0)` matches it; `UserID()`
	// and `UserID(a, b)` name nothing.
	CodeOpaquePatternArity ErrorCode = "GALA-E0065"

	// E0066: the package declares a top-level type, sealed variant or
	// function under a name that a GALA package it dot-imports also exports
	// (`struct List(...)` beside `import . "martianoff/gala/collection_immutable"`).
	// A package's declarations shadow its imports' names, std's included, but
	// a dot import is a Go dot import, and Go allows no package-level name
	// that a dot import in any file of the package also brings in. The import
	// is taken under a name, or the declaration renamed.
	CodeDeclarationCollidesWithDotImport ErrorCode = "GALA-E0066"

	// E0067: a generic type is constructed (companion Apply such as `Try(x)`,
	// its fields, or a partial type-argument list) and nothing at the call
	// determines one of its type parameters, so Go could not instantiate it.
	// A common cause is an argument calling into a Go package whose types
	// were not loaded.
	CodeUninferredTypeArgument ErrorCode = "GALA-E0067"

	// E0068: the value of a match or if-expression is used — bound,
	// passed, returned, interpolated or called a method on — but none of its
	// branches has a typed value and nothing it fills gives it a type, so it
	// has no type to be used as. Without the check it lowered to a function
	// with no result, and Go rejected the use with "(no value) used as value".
	CodeUntypedBranchingValue ErrorCode = "GALA-E0068"

	// E0069: a `return` is written in an arm of a match, or a branch of an
	// if-expression, whose value is used inside a larger expression — an
	// argument, an operand, a receiver, an interpolation. The rest of the
	// expression would still have to be evaluated, so the construct lowers to
	// a function literal there, and the `return` would leave only it while
	// the enclosing function went on with the returned value as the
	// construct's. A construct that initializes a local `val` or `var`, is
	// assigned to a variable, or is the function's result is lowered so that
	// its `return` leaves the function.
	CodeReturnInBranchingValue ErrorCode = "GALA-E0069"

	// E0070 is retired and its number is not reused. It rejected the
	// read-only pointer that `&x` of an immutable binding produced where an
	// interface was expected; taking that address is now GALA-E0076.

	// E0071: an alternative pattern `p1 | p2` is malformed: an alternative
	// binds a name or is the wildcard `_`, `|` shares an operand chain with
	// `+`, `-` or `^` without parentheses, or `|` sits inside a comparison or
	// boolean expression of the pattern.
	CodeInvalidAlternativePattern ErrorCode = "GALA-E0071"

	// E0072: a sealed variant declares more fields than the widest std
	// tuple (Tuple10) holds. A variant's extractor returns its fields as one
	// tuple, so it can have at most that many; related fields are grouped
	// into a struct.
	CodeSealedVariantTooWide ErrorCode = "GALA-E0072"

	// E0073: a named sub-pattern `Field = p` is malformed: what the pattern
	// matches has no fields to name (an extractor with its own Unapply), the
	// field does not exist, a field is matched twice, a positional
	// sub-pattern follows a named one, or there are more positional
	// sub-patterns than fields.
	CodeInvalidNamedSubPattern ErrorCode = "GALA-E0073"

	// E0074: a sealed type's default case is invalid: more than one case is
	// marked `default` (the default case is the type's zero value, so there
	// is at most one), or the default case has a field of the sealed type
	// itself, which a zero value cannot hold.
	CodeInvalidDefaultCase ErrorCode = "GALA-E0074"

	// E0075: GALA code needs a value of a type that has no default value: an
	// uninitialized `var`, or a field a construction leaves out, of a sealed
	// type without a default case (Try, Either, ...), or of a struct holding
	// one. GALA never creates such a value implicitly.
	CodeNoDefaultValue ErrorCode = "GALA-E0075"

	// E0076: `&x` takes the address of something immutable: a val, a
	// parameter not declared `var`, a receiver, an immutable field, or a
	// field reached through a val. A pointer to it would be a way to change
	// it, so it has no address; the value is passed itself, or the binding
	// is declared `var` where a *T is needed.
	CodeAddressOfImmutable ErrorCode = "GALA-E0076"

	// E0077: a struct or sealed type holds itself by value — through a field
	// whose type contains it: an Option, Either, Try, tuple, List or another
	// struct. A Go value cannot contain itself, so Go rejected the generated
	// type as an invalid recursive type. A sealed case field of the sealed
	// type itself, a pointer, a slice and a map hold it by reference.
	CodeSelfContainingType ErrorCode = "GALA-E0077"

	// E0078: an interface literal `Repo(Find = (id) => ...)` is invalid: an
	// argument is positional or names no method of the interface, a method is
	// left out (one given twice is E0136), the interface is generic and its type
	// arguments are neither written nor expected, it has a method a literal
	// cannot implement (a generic method, or an unexported method of another
	// package), or it is a Go interface that is generic or uses a type GALA
	// cannot spell exactly.
	CodeInvalidInterfaceLiteral ErrorCode = "GALA-E0078"

	// E0079: a match reads its subject through the subject's sealed view —
	// a case names a variant of the sealed type its `MatchView()` returns —
	// and another case does not apply to that view: an extractor, literal or
	// typed pattern of another type, or a binding of the whole subject, which
	// would bind the view rather than the subject.
	CodeInvalidSealedViewMatch ErrorCode = "GALA-E0079"

	// E0080: a value that may be nil is used where a non-null `Ptr[T]` is
	// needed — `nil`, or a nullable `*T`, fills a `Ptr[T]` slot (an argument,
	// a val/var declaration or assignment, a return, a constructor field) —
	// or a `Ptr[T]` is compared with nil or tested by a typed pattern, which
	// asks whether it is nil. A Go pointer becomes a Ptr through RequirePtr,
	// or an OptionPtr through OptionPtrOf.
	CodePtrNullability ErrorCode = "GALA-E0080"

	// E0081: a struct has a field and a method of the same name. Go allows
	// no field and method of one name on a type, and a struct field is read
	// by its name, so the pair would reach `go build` as "field and method
	// with the same name". A sealed case field named like a method is not
	// this error: it is stored under a Go name of its case.
	CodeFieldNamedLikeMethod ErrorCode = "GALA-E0081"

	// E0082: a call of a GALA function, method or struct constructor passes
	// more arguments than the callee takes, or leaves out one that declares no
	// default. Left to Go, the call was reported against the generated code
	// ("not enough arguments in call to … have (…) want (…)"), and a struct
	// called with too many arguments as GALA-E0043, as if it could not be
	// constructed at all. A struct field left out is GALA-E0045.
	CodeArgumentCountMismatch ErrorCode = "GALA-E0082"

	// E0083: a method another package's GALA type declares, or synthesizes,
	// but does not export was called — a lower-case method, such as the
	// `is<Variant>` predicate every sealed type gets. Visibility follows Go,
	// so only the declaring package can call it; the call used to reach
	// `go build` and fail there against the generated expression.
	CodeUnexportedMethod ErrorCode = "GALA-E0083"

	// E0084: `==` or `!=`, or a stable-identifier pattern, which compares
	// with `==`, has an operand whose type Go cannot compare: a function, a
	// Go map, a type parameter constrained by `any`, or a struct, sealed
	// type, tuple or collection holding one or a Go slice. Left to Go, the
	// comparison failed against the generated code, naming the internal
	// `std.Immutable` wrapper of a `val` field. Such values are compared with
	// Equal.
	CodeIncomparableOperands ErrorCode = "GALA-E0084"

	// E0085: a struct field, in a block-form struct, a shorthand struct or a
	// sealed case, is followed by a string literal: a Go struct tag. GALA has
	// no struct tags. JSON and YAML wire shapes are configured on Codec[T],
	// and a type a Go reflection library must read through tags is written in
	// a .go file of the package. Reported by the parser's error reporter in
	// place of the parser's "extraneous input" message.
	CodeStructTag ErrorCode = "GALA-E0085"

	// E0086: a method spec of an interface declares its own type
	// parameters. Go interface methods cannot have type parameters, and the
	// call goes through dynamic dispatch, so there is no set of
	// instantiations to generate. The spec used to be copied into the Go
	// interface as written, and the generated Go did not parse (GALA-E0017).
	CodeGenericInterfaceMethod ErrorCode = "GALA-E0086"

	// E0087: a bare name written as a value is provided both by the
	// implicitly imported prelude, as a type, and by an explicitly
	// dot-imported package, as a function or package-level value. Neither
	// import outranks the other, so the use is ambiguous; it used to be read
	// silently as the prelude's type. A type position, a type argument and
	// the extractor of a constructor pattern are not affected: only the
	// prelude's name can stand there.
	CodeDotImportPreludeAmbiguity ErrorCode = "GALA-E0087"

	// E0088: a parameter of a function, method or struct shorthand is
	// written as a type alone, as in `func g(...int)`. The grammar allows it
	// because a function type's parameters are types alone; a declared
	// parameter is bound by its name, so it needs one. It used to stop the
	// build with an internal error (GALA-E0017).
	CodeNamelessParam ErrorCode = "GALA-E0088"

	// E0089: the guard of a case clause, `case p if guard`, in a match or a
	// partial-function literal is not a bool. The guard is joined to the
	// pattern's test with `&&`, so a guard of another type used to reach
	// `go build` and fail there ("mismatched types untyped bool and int")
	// against the generated condition.
	CodeNonBoolGuard ErrorCode = "GALA-E0089"

	// E0090: the generated Go would have to write an anonymous Go struct
	// type, such as the `struct{}` of a signal channel: as a type argument,
	// a var, field or parameter type, or a result type. GALA has no syntax
	// for one, so it cannot be named in GALA either. A value of such a type
	// that passes through without its type being written is accepted.
	CodeAnonymousStructType ErrorCode = "GALA-E0090"

	// E0091: an untyped constant written with literals does not fit the type
	// it takes: the type of the other operand of a binary operator (`x * 1.5`
	// for an `int` x, `b + 300` for a `byte` b) or the type of the slot it
	// fills (`3` for a `string` parameter or field). GALA follows Go's rules
	// for untyped constants and converts nothing implicitly, and rejects,
	// as Go does, a constant its default type (`val big = 1 << 70`) or the
	// type it is converted to (`int8(200)`) cannot hold, and a constant zero
	// divisor (`n / 0`). Such code used to reach `go build`, which reported "1.5 (untyped float constant)
	// truncated to int" against the generated code.
	CodeConstantMisfit ErrorCode = "GALA-E0091"

	// E0092: `Copy(field = ...)` on a sealed value names a field Copy cannot
	// set: one not every case has (on a value whose case is not known), one
	// the case a constructor call builds does not have, one no case has, or
	// one the cases store separately. Copy used to check the name against
	// the struct holding every case's fields, so a field of another case was
	// set on a value that cannot hold it.
	CodeSealedCopyField ErrorCode = "GALA-E0092"

	// E0093: a sealed type or a shorthand struct declares a method the
	// transpiler would otherwise generate for it — String, or a sealed
	// type's case predicate is<Case> — with another signature than the
	// generated one, `String() string` or `is<Case>() bool`. A method of that
	// signature replaces the generated one; one of another signature would
	// leave the type without it: on a sealed type it used to fail in `go
	// build` ("method already declared"), on a struct it silently turned off
	// the generated String, so the struct printed in Go's format.
	CodeGeneratedMethodSignature ErrorCode = "GALA-E0093"

	// E0094: a parameter's default value reads its own parameter or a later
	// one. A default is evaluated in the callee's scope with only the earlier
	// parameters bound, as in Scala and Kotlin.
	CodeDefaultReadsLaterParam ErrorCode = "GALA-E0094"

	// E0097: an identifier starts with `_gala_` or `GALA_`, prefixes reserved
	// for names the transpiler generates (a local named like a Go predeclared
	// identifier is emitted as `_gala_<name>`, fmt may be imported as
	// `_gala_fmt`; `GALA_` is for exported generated names that other
	// packages reach). A user name with either could meet one of them.
	CodeReservedNamePrefix ErrorCode = "GALA-E0097"

	// E0098: the default value of a shorthand struct's field or a sealed
	// case's field reads a field of its own type. A field default is
	// evaluated on its own, as in Scala; a function's default may read the
	// parameters before it (see E0094).
	CodeFieldDefaultReadsField ErrorCode = "GALA-E0098"

	// E0099: a pointer to a type fills a slot of that type itself — an
	// argument, a val/var declaration or assignment, a return or a
	// constructor field — as in a `Ptr[Array[int]]` from
	// `collection_mutable.ArrayOf(1, 2)` passed where an `Array[int]` is
	// expected. GALA, like Go, never dereferences implicitly; the slot is
	// declared as the Ptr, or the value is dereferenced.
	CodePointerForValue ErrorCode = "GALA-E0099"

	// E0100: a value of a concrete type fills a slot typed by an interface
	// the type does not implement under Go's rules — an argument, a declared
	// val, a result, a field, an element or an assignment. A method
	// implements an interface method only with identical parameter and result
	// types (Go has no covariant results), and a method on a pointer receiver
	// is not in a value's method set. Such code used to reach `go build`,
	// which reported "does not implement" against the generated code.
	CodeInterfaceNotImplemented ErrorCode = "GALA-E0100"

	// E0101: a lambda that returns nothing ends a statement with a call
	// returning only an `error`, Go or GALA, so the error would be dropped
	// silently. FromError(call) turns it into a Try[Void] to handle.
	CodeDiscardedErrorReturn ErrorCode = "GALA-E0101"

	// E0102: a local val or var that nothing reads. Go rejects a local it
	// declares and never uses; GALA reports it against the declaration
	// rather than leaving it to `go build`. A component of a destructuring
	// that is not needed is written `_`.
	CodeUnusedBinding ErrorCode = "GALA-E0102"

	// E0103: a function type, `func(int) string`, written where a value is
	// expected. A function type is only a type: it is written where a type
	// is expected, such as an explicit type argument
	// (`EmptyArray[func() int]()`); a function value is a lambda.
	CodeFuncTypeAsValue ErrorCode = "GALA-E0103"

	// E0104: a call of a generic function or method leaves a type parameter that a
	// lambda argument needs unbound, because it appears only in the
	// constraint of another type parameter (`T` in `[T any, C Seq[T, C]]`)
	// and the methods of that parameter's type argument do not determine it.
	// The lambda would be lowered against `any`; the call writes the type
	// arguments instead.
	CodeConstraintInference ErrorCode = "GALA-E0104"

	// E0105: a positional argument written after a named one, in any call:
	// a function or method call, a struct or sealed-case construction, a
	// Copy. Once an argument is named, every later argument is named too.
	CodePositionalAfterNamed ErrorCode = "GALA-E0105"

	// E0106: a type declared with the name of a Go predeclared type (`error`,
	// `string`, `int`, `any`, …): a struct, a sealed type or one of its
	// cases, an opaque type, an interface, an alias or a type parameter. GALA
	// reads such a name as Go's type in every type position, so the declared
	// type could not be written as a type. The same holds for a type named
	// like a Go builtin function (`len`, `make`, …) or `std`, which would hide
	// the builtin or the package in the generated Go.
	CodePredeclaredTypeName ErrorCode = "GALA-E0106"

	// E0107: a top-level function, val or var of a package with hand-written
	// .go files is named like a Go predeclared identifier those files refer
	// to. The transpiler renames the declaration, so the Go reaches Go's
	// builtin, not it.
	CodeBuiltinNameReachedFromGo ErrorCode = "GALA-E0107"

	// E0108: a type's own Equal calls a generic function or method with
	// that type, or a type holding it by value, as the type argument of a
	// type parameter constrained by comparable. == on that type parameter
	// calls the value's Equal, which would call the function again without
	// end.
	CodeEqualReentry ErrorCode = "GALA-E0108"

	// E0109: a type pattern tests for an interface that a type has every
	// method of only because some of those methods are generated as free
	// functions (a generic type's method that names another generic type).
	// Go's type test would never match such a value, so the pattern is
	// rejected rather than silently falling through.
	CodeInterfaceViaLoweredMethod ErrorCode = "GALA-E0109"

	// E0110: a method with a pointer receiver that can mutate its receiver
	// is called on a value Go cannot address — a val, a field reached
	// through one, a call result, a literal. The call would run on a copy
	// (std.AddrOfCopy) and its change would be lost. A method that only
	// reads its receiver is still called on a copy.
	CodeMutatingCallOnCopy ErrorCode = "GALA-E0110"

	// E0111: an `inout` parameter's argument is not `&` of a mutable place
	// (a `var`, an `inout` parameter, a `var` field path of one, or the
	// pointee of a Ptr), or an `inout` parameter is declared variadic or
	// with a default, which would lend no place.
	CodeInoutArgument ErrorCode = "GALA-E0111"

	// E0112: two places one call lends overlap: the same place, or one a
	// field path of the other (`blit(&b, &b)`, `f(&p, &p.lex)`, an inout
	// receiver lent again as an argument), or a lambda argument of the call
	// captures a place the call lends.
	CodeInoutOverlap ErrorCode = "GALA-E0112"

	// E0113: an `inout` place escapes its call: `&x` is stored, returned,
	// passed to a parameter that is not inout, or passed to Go; x is
	// captured by a lambda or by-name argument; or a method value or a
	// pointer-receiver method that may retain its receiver is taken on it.
	CodeInoutEscape ErrorCode = "GALA-E0113"

	// E0114: a method with an `inout` receiver is called on a value that is
	// not a mutable place: a val, a parameter not declared `var`, a field
	// reached through one, a call result or a literal.
	CodeInoutReceiver ErrorCode = "GALA-E0114"

	// E0115: an `inout` place is used inside a Try region (the thunk of
	// Try(...)): a panic Try catches would leave the caller's place half
	// updated.
	CodeInoutInTry ErrorCode = "GALA-E0115"

	// E0116: a value fills an interface that declares an `inout` method, but
	// its type does not implement that method with an `inout` receiver: a
	// GALA method with another receiver, or a Go method not on the no-retain
	// allow-list, which may keep or share its receiver.
	CodeInoutForeignImpl ErrorCode = "GALA-E0116"

	// E0117: a Go function literal, `func(x int) int { return x * 2 }`,
	// written as a value. GALA writes a function value as a lambda,
	// `(x int) int => { ... }`. The parser used to fail inside the body with
	// raw messages such as "no viable alternative at input '{return'", none
	// of them naming the lambda, or, for a body that parsed as a composite
	// literal's element list (`func() { Println("hi") }`), leave it to be
	// rejected for its body. The grammar now parses the literal, as the
	// function type of E0103 followed by a block, only so that the parser
	// reports it with this code.
	CodeGoFuncLiteral ErrorCode = "GALA-E0117"

	// E0118: a `use` binding whose resource has no Close method that can be
	// called with no arguments: most often a fallible acquire such as
	// `use f = os.Open(p)`, whose value is a Try[*os.File], or a value whose
	// Close is a field (*http.Response) or takes parameters. `use` lowers to `defer f.Close()`,
	// which used to reach `go build` and fail there against the generated
	// Go ("std.Try[*os.File] has no field or method Close").
	CodeUseWithoutClose ErrorCode = "GALA-E0118"

	// E0119: a Go compiler directive — `//go:embed`, `//go:build`,
	// `// +build`, `//go:noinline`, ... — in a GALA file. GALA does not
	// carry comments into the generated Go, so the directive used to be
	// dropped silently: an embedded variable stayed empty and a
	// constrained file built on every platform.
	CodeGoDirective ErrorCode = "GALA-E0119"

	// E0120: an import written in the file that nothing in the file refers
	// to: no qualified name through it, or, for a dot import, none of the
	// package's names. Such an import used to be dropped from the generated
	// Go without a word, so the package's initialization did not run. A blank
	// import, `import _ "path"`, imports a package for its initialization
	// only, and is never reported.
	CodeUnusedImport ErrorCode = "GALA-E0120"

	// E0121 to E0132 are Go constructs GALA has no form for, written in a
	// GALA file. Each used to stop the parser with a raw message ("mismatched
	// input 'const'", "no viable alternative at input '[16'") and a cascade
	// of "extraneous input" errors, none naming the GALA form. The parser
	// finds each in the file's tokens (go_habits.go in internal/parser),
	// reports it with its GALA spelling, and drops the syntax errors it
	// caused.

	// E0121: a Go `const` declaration, `const N = 10` or a `const ( ... )`
	// block. GALA declares a constant with `val`.
	CodeGoConst ErrorCode = "GALA-E0121"

	// E0122: a Go declaration group, `var ( ... )`, `val ( ... )` or
	// `type ( ... )`. GALA declares one name per declaration.
	CodeGoDeclGroup ErrorCode = "GALA-E0122"

	// E0123: a Go `switch` statement: an expression switch, a tagless
	// `switch { ... }` or a type switch. GALA branches with `match` or an
	// `if` chain.
	CodeGoSwitch ErrorCode = "GALA-E0123"

	// E0124: a Go type assertion, `x.(T)`. GALA tests a value's type with a
	// type pattern in a `match`.
	CodeGoTypeAssertion ErrorCode = "GALA-E0124"

	// E0125: a Go type that GALA cannot spell: `interface{}` (GALA's is
	// `any`), an interface type written inline, or a fixed-size array type
	// `[N]T`.
	CodeGoTypeForm ErrorCode = "GALA-E0125"

	// E0126: an embedded field in a struct (`Base`, `*Base`) or an embedded
	// interface in an interface (`io.Reader`). GALA fields are named, and an
	// interface lists its methods.
	CodeGoEmbedded ErrorCode = "GALA-E0126"

	// E0127: a Go type-set constraint: a union (`int | float64`) or an
	// approximation (`~int`), in an interface or a type parameter's
	// constraint.
	CodeGoTypeSetConstraint ErrorCode = "GALA-E0127"

	// E0128: a Go slice expression, `s[i:j]`, `s[i:]`, `s[:j]`. GALA has no
	// slice syntax: a collection has Slice, Drop and Take, and a Go slice
	// the go_interop functions of the same names.
	CodeGoSliceExpr ErrorCode = "GALA-E0128"

	// E0129: a Go label, `outer:`, or a labeled `break outer` /
	// `continue outer`. GALA's break and continue take no label.
	CodeGoLabel ErrorCode = "GALA-E0129"

	// E0130: Go named results, `func f() (n int, err error)`. GALA results
	// have no names.
	CodeGoNamedResults ErrorCode = "GALA-E0130"

	// E0131: Go grouped type parameters, `[K, V any]`. Each GALA type
	// parameter has its own constraint: `[K any, V any]`.
	CodeGoGroupedTypeParams ErrorCode = "GALA-E0131"

	// E0132: a Go multiple return, `return a, b`. A GALA function returns
	// one value: a tuple for a Go result list, a Try for `(T, error)`.
	CodeGoMultiReturn ErrorCode = "GALA-E0132"

	// E0133: `for ... := range x` over a GALA type: a struct, which
	// includes every collection (Array, List, HashMap, ...). Go ranges over
	// slices, arrays, maps, strings, integers, channels and functions only, so
	// the loop used to pass every GALA check and fail `go build` with "cannot
	// range over x (variable of struct type ...)". Reported only when the
	// ranged type is known to be a GALA struct.
	CodeRangeOverGalaType ErrorCode = "GALA-E0133"

	// E0134: the body of a function, method, lambda or by-name argument that
	// Go calls with several results gives a value of a type that cannot
	// become those results. For `(T, error)` the body gives a Try[T] (a
	// failure is Go's zero value with the error) or, through go_interop's
	// ResultsOf, a Tuple[T, error] that Go receives as it is; for `(A, B)` it
	// gives their Tuple. A value of another type, or both kinds in one body,
	// used to fail `go build` against the generated return ("cannot use
	// std.Tuple[int, error]{…} as std.Try[int] value").
	CodeGoResultsBodyValue ErrorCode = "GALA-E0134"

	// E0135: a parameter or field default that depends on itself. A
	// default is expanded at every call or construction that omits its
	// argument, so a default holding a call that omits the same parameter —
	// `b int = f(1)` in `func f(a int, b int = f(1))` — directly or through
	// the defaults of other declarations, would be expanded without end. It
	// used to crash the compiler with a Go stack overflow.
	CodeDefaultCycle ErrorCode = "GALA-E0135"

	// E0136: a call gives one argument twice: it names the same parameter,
	// field or method in two named arguments (`f(a = 1, a = 2)`), or names
	// one a positional argument already fills (`f(1, a = 2)`). It applies to
	// every call form: functions and methods, GALA and Go, constructors,
	// interface literals and Copy. A name given twice used to keep the last
	// value silently on most of them.
	CodeDuplicateArgument ErrorCode = "GALA-E0136"

	// E0137: a `_` read as a value inside an interpolated string, `${_}`.
	// A placeholder lambda's `_` are written outside string literals; one
	// inside an interpolation, which no lambda binds, used to reach Go as
	// the blank identifier and fail `go build` with "cannot use _ as value
	// or type".
	CodePlaceholderInInterpolation ErrorCode = "GALA-E0137"

	// E0138: a spread argument `xs...` that is not a Go slice of the
	// variadic parameter's element type: a GALA collection or other struct,
	// a string, a number, a map, a function or a fixed-size array, or a Go
	// slice of another element type (`[]string` spread into `...any`). Go
	// spreads only a slice assignable to the parameter's `[]T`, so the call
	// used to pass every GALA check and fail `go build` with "cannot use xs
	// (variable of struct type collection_immutable.Array[int]) as []int
	// value".
	CodeSpreadNotSlice ErrorCode = "GALA-E0138"

	// E0139: a read of `_`: of a `_` that a lambda parameter, typed pattern
	// or `bind _ = m` clause binds (`(_) => _ + 1`, `case _: int => _`), or
	// of `_` by `_++`, `_--` or a compound assignment `_ += x`, or of a `_`
	// that nothing binds (`inc(_)` where inc takes no function). Such a `_`
	// names no value; it used to reach Go as the blank identifier and fail
	// `go build` with "cannot use _ as value or type".
	CodeUnderscoreBindingRead ErrorCode = "GALA-E0139"

	// E0141: a case written after an unguarded case that matches every value
	// (`case _`, a binding `case x` or a capitalized name that binds rather than tests,
	// a typed pattern of the subject's own non-interface GALA or primitive
	// type, or a tuple pattern whose elements all match everything), in a
	// match or a partial-function literal. Cases are tried in order, so it can
	// never run. A match used to move its catch-all last, so a later case won
	// over it without a diagnostic.
	CodeUnreachableCase ErrorCode = "GALA-E0141"

	// E0142: a range over a value of a type parameter whose constraint has
	// no core type: `any`, `comparable`, a method-only interface, or a Go
	// constraint whose types differ in underlying type (`~int | ~int64`).
	// Go ranges over a type parameter only through a core type; the loop
	// used to pass every GALA check with an int key and fail `go build`
	// with "cannot range over n (variable of type T constrained by ...)".
	CodeRangeOverTypeParamNoCore ErrorCode = "GALA-E0142"

	// E0143: the generated Go would have to write a Go type of a package
	// this package cannot import: an internal package of another tree
	// (`example.com/lib/internal/opts.Options`, reached through an exported
	// signature of `example.com/lib`). A value of it can pass through Go
	// calls, where Go infers its type; writing it, as a type argument
	// (`Some(lib.New())`) or a lambda's parameter, used to pass every GALA
	// check and fail `go build` with "use of internal package ... not
	// allowed".
	CodeInternalPackageType ErrorCode = "GALA-E0143"

	// E0144: a name that constructs a value only when it is called, a sealed
	// case with fields (`Circle`), `Some`, a companion whose Apply takes
	// arguments, is read as a value without the call (`val f = Circle`,
	// `xs.Map(Some)`). It names a type there, which Go rejects ("Circle (type)
	// is not an expression"); such code used to pass every GALA check and fail
	// `go build`. A zero-field case read bare is its value (`Empty` is
	// `Empty()`).
	CodeBareConstructorValue ErrorCode = "GALA-E0144"

	// E0145: a local val or var declared again in the scope that already
	// declares the name: twice in one block, or at the top of a function's
	// or lambda's body over one of its parameters, which Go puts in the same
	// scope. Go rejects it ("x redeclared in this block"); such code used to
	// pass every GALA check and fail `go build`. A declaration in an inner
	// block, a lambda or a match arm shadows the outer one and stays legal.
	CodeRedeclaredBinding ErrorCode = "GALA-E0145"

	// E0146: a call of a generic method writes, for a type parameter the
	// method names like one of its receiver's (`func (b Box[T]) Fold[T any]`),
	// a type argument other than the receiver's (`Box(3).Fold[float64](...)`).
	// The method's `T` is the receiver's, so the call asks for two types at
	// once; such code used to pass every GALA check and fail `go build` ("got
	// 2 type arguments but want 1").
	CodeMethodTypeArgConflict ErrorCode = "GALA-E0146"

	// E0147: a member of the pattern's type read through the name a wildcard
	// typed pattern binds on a subject whose type names no instance
	// (`case t: Tuple[_, _] => t.V1` with `v any`). The pattern holds for an
	// instance of any type arguments, which are not known there, so the
	// binding keeps the subject's type, which has no such member.
	CodeWildcardInstanceMember ErrorCode = "GALA-E0147"

	// E0148: the generated Go would have to write a type of this package
	// (`T`) inside a generic declaration whose type parameter of the same
	// name hides it there (`func call[T any](b Box, x T)` with
	// `struct Box(R *T)`): a lambda's parameter, a type argument, a val's
	// type. Go reads the bare name there as the type parameter, and has no
	// other spelling for the package's type.
	CodeHiddenPackageType ErrorCode = "GALA-E0148"

	// E0149: a value of a type of its own (`someInt()`, an `int`; an
	// `Option[int]`) where the enclosing declaration's type parameter, or a
	// type built from one, is expected (`func f[T any](z T) T = someInt()`).
	// Go assigns a type parameter no value of a named type, and a type built
	// from one is identical to no type that does not name it.
	CodeTypedValueForTypeParam ErrorCode = "GALA-E0149"

	// E0150: a `var` written with the type `Immutable[T]`, or an alias of
	// it: a local or package-level var (`var x Immutable[int]`) or a var
	// field (`struct Cell(var Stored Immutable[int])`). A var can change and
	// an Immutable[T] cannot; immutability is spelled with `val`.
	CodeImmutableVar ErrorCode = "GALA-E0150"

	// E0151: the generated Go would have to write a type another Go package
	// does not export (`lib.state`), most often as a lambda's parameter or
	// result for a Go parameter of a function type naming it
	// (`func RunS0(h func(*state) error)`). Go code outside that package
	// cannot name the type either; such code used to pass every GALA check
	// and fail `go build` with "name state not exported by package lib".
	CodeUnexportedGoType ErrorCode = "GALA-E0151"

	// E0152: two arguments of a generic function call, each of a different
	// predeclared type (`int`, `float64`, `string`, ...), fill parameters
	// typed by the same type parameter (`both(Limit, z)` for
	// `both[T any](a T, b T)`, an int and a float64). Go infers the type
	// parameter from the first and rejects the other; such calls used to
	// pass GALA and fail `go build` with "type float64 of z does not match
	// inferred type int for T".
	CodeTypeParamArgsDisagree ErrorCode = "GALA-E0152"

	// E0153: `p.Copy(...)` on a pointer to a struct (`p *Cfg`) is a copy of
	// the struct, a `Cfg`, as the generated `func (s Cfg) Copy() Cfg` is,
	// used where the pointer's type (`*Cfg`) is expected: returned from a
	// function declared to return it, passed or bound as one. Such code used
	// to pass GALA and fail `go build` with "cannot use ... (value of struct
	// type Cfg) as *Cfg value".
	CodeCopyForPointer ErrorCode = "GALA-E0153"

	// E0154: a struct pattern (`case shapes.Email(a, _)`) reads a field that
	// the struct's package does not export. Visibility follows Go, so only
	// that package can read it; such a pattern used to pass GALA and fail
	// `go build` with "_subj.address undefined (cannot refer to unexported
	// field address)". A sealed case is matched through its Unapply and may
	// bind any of its fields.
	CodeUnexportedPatternField ErrorCode = "GALA-E0154"

	// E0155: an assignment, increment or decrement as the body of an
	// expression lambda, `(x) => total += x`. It is a statement and gives no
	// value, so it is written in a block, `(x) => { total += x }`. The parser
	// used to report raw errors at an earlier `(` of the line and at the
	// operator.
	CodeLambdaAssignment ErrorCode = "GALA-E0155"

	// E0156: a value certainly of one type fills a place a declaration
	// writes with another: an `Option[int]` for an `int` val, result,
	// argument or field, or a lambda returning an `Option[int]` passed to
	// `FlatMap`, which declares `func(T) Array[U]`. Only predeclared types
	// and GALA structs and sealed types are compared. Such code used to pass
	// GALA and fail `go build` with "cannot use std.Some[int]{}.Apply(1)
	// (value of struct type std.Option[int]) as int value".
	CodeTypeMismatch ErrorCode = "GALA-E0156"

	// E0157: a `return` with no value in a function or lambda that has a
	// result. Such code used to pass GALA and fail `go build` with "not enough
	// return values", or, beside a `use`, return the zero value. One in an arm of a match whose value is used is E0015.
	CodeBareReturn ErrorCode = "GALA-E0157"

	// E0158: a `return` with a value in a function or lambda that has no
	// result. Such code used to pass GALA and fail `go build` with "too many
	// return values", or, in the match a lambda ends in, lose the value.
	CodeReturnValueNoResult ErrorCode = "GALA-E0158"
)

// InternalTransformerPanicHint is the hint attached to every GALA-E0017.
//
// It leads with whose fault the line is NOT, and that ordering is load-bearing:
// E0017 carries the transformer's last known position, the renderer draws a
// caret under it exactly as for a real semantic error, and the caret's inline
// annotation is only the hint's FIRST clause (see terseHint in render.go). A
// panic raised on one of the analyzer's concurrent parse workers can name a
// different, unrelated line on each run of byte-identical input, so the first
// clause has to say so — otherwise the reader studies innocent code. Reordering
// the clauses silently drops the warning from the caret row; the render test
// TestRenderRichInternalPanicHint guards against that.
const InternalTransformerPanicHint = "not this line's fault: an internal transpiler defect; " +
	"the position is the transformer's last known location, not a diagnosis, and a " +
	"panic raised on a parse worker can name a different line on every run, so " +
	"re-running may succeed. Please file an issue at " +
	"https://github.com/martianoff/gala/issues with the source that triggered this panic"

// MultiError collects multiple GALA errors.
type MultiError struct {
	Errors []error
}

func (m *MultiError) Error() string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("%d error(s) occurred:\n", len(m.Errors)))
	for _, err := range m.Errors {
		sb.WriteString(fmt.Sprintf("- %v\n", err))
	}
	return sb.String()
}

func (m *MultiError) Type() ErrorType {
	if len(m.Errors) > 0 {
		if ge, ok := m.Errors[0].(GalaError); ok {
			return ge.Type()
		}
	}
	return "MultiError"
}

// NewSyntaxError creates a new SyntaxError.
func NewSyntaxError(line, column int, msg string) *SyntaxError {
	return &SyntaxError{
		BaseError: BaseError{
			Msg:     msg,
			ErrType: TypeSyntax,
		},
		Line:   line,
		Column: column,
	}
}

// NewSemanticErrorAt creates a SemanticError with line and column position.
func NewSemanticErrorAt(line, column int, msg string) *SemanticError {
	return &SemanticError{
		BaseError: BaseError{
			Msg:     msg,
			ErrType: TypeSemantic,
		},
		Line:   line,
		Column: column,
	}
}

// NewSemanticErrorInFile creates a SemanticError with file path, line, and column position.
func NewSemanticErrorInFile(filePath string, line, column int, msg string) *SemanticError {
	return &SemanticError{
		BaseError: BaseError{
			Msg:     msg,
			ErrType: TypeSemantic,
		},
		Line:     line,
		Column:   column,
		FilePath: filePath,
	}
}

// WithFilePath stamps a source file path onto any SemanticError reachable from
// err (directly, through the standard unwrap chain, or inside a MultiError)
// that does not already carry one. It is used by the transpiler pipeline to
// attach the file being compiled to errors raised deep in the transformer /
// analyzer, so the CLI's rich renderer can re-read that file for the snippet.
// Errors that already have a FilePath, and non-SemanticError values, are left
// untouched. The original err is returned so callers can `return WithFilePath(...)`.
func WithFilePath(err error, path string) error {
	if err == nil || path == "" {
		return err
	}
	stampFilePath(err, path)
	return err
}

func stampFilePath(err error, path string) {
	if err == nil {
		return
	}
	var multi *MultiError
	if errors.As(err, &multi) {
		for _, sub := range multi.Errors {
			stampFilePath(sub, path)
		}
		return
	}
	var se *SemanticError
	if errors.As(err, &se) && se.FilePath == "" {
		se.FilePath = path
		return
	}
	var sy *SyntaxError
	if errors.As(err, &sy) && sy.FilePath == "" {
		sy.FilePath = path
	}
}

// NewCodedSemanticError creates a SemanticError tagged with a stable error code
// and an optional remediation hint. The code is shown verbatim in the error
// output; the hint is appended in parentheses after the message.
func NewCodedSemanticError(code ErrorCode, line, column int, msg, hint string) *SemanticError {
	return &SemanticError{
		BaseError: BaseError{
			Msg:     msg,
			ErrType: TypeSemantic,
		},
		Line:   line,
		Column: column,
		Code:   code,
		Hint:   hint,
	}
}
