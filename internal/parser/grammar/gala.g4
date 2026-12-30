grammar gala;

// NL_LPAREN is a '(' that starts a line after a token that can end an
// expression. No lexer rule produces it: the parser driver re-types it (see
// internal/parser/newline.go). A call suffix rejects it, so such a '(' begins a
// new statement. Every other '(' that can follow a name, literal, ')', ']' or
// '}' accepts both (primary, parameters, sealedCase); a '(' after a keyword
// (receiver, tuplePattern, import, if) is never re-typed and needs only '('.
//
// NL_STAR and NL_AMP are a '*' or '&' re-typed the same way when it starts a
// line directly inside a block and is written against its operand (`*p`,
// `&n`). Only unaryOp accepts them — multiplication, bitwise and and a pointer
// type do not — so `*p = 5` or `&n` on its own line begins a new statement,
// while `* b` with a space still continues the line before.
tokens { NL_LPAREN, NL_STAR, NL_AMP }

// Entry point
sourceFile: packageClause importDeclaration* topLevelDeclaration* EOF;

packageClause: PACKAGE identifier;

topLevelDeclaration
    : embedDeclaration
    | valDeclaration
    | varDeclaration
    | functionDeclaration
    | typeDeclaration
    | structShorthandDeclaration
    | sealedTypeDeclaration
    | opaqueTypeDeclaration
    ;

embedDeclaration: EMBED VAL identifier type? '=' embedPatterns;
embedPatterns: STRING (',' STRING)*;

structShorthandDeclaration: 'struct' identifier (typeParameters)? parameters;

sealedTypeDeclaration: SEALED 'type' identifier (typeParameters)? '{' sealedCase+ '}';
// Parentheses are optional for zero-field variants: `case Debug` and `case Debug()` are both valid.
// Variants with fields still require parentheses: `case Add(l Expr, r Expr)`.
sealedCase: DEFAULT? CASE identifier (('(' | NL_LPAREN) sealedCaseFieldList? ')')?;
sealedCaseFieldList: sealedCaseField (',' sealedCaseField)* ','?;
sealedCaseField: identifier type paramDefault?;

// `opaque type UserID int64`, `opaque type Id[T any] int64`: a distinct type
// whose representation is its underlying type. Which underlying types are
// allowed is a semantic check, not a grammatical one.
opaqueTypeDeclaration: OPAQUE 'type' identifier (typeParameters)? type;

declaration
    : valDeclaration
    | varDeclaration
    | bindDeclaration
    | alsoDeclaration
    | useDeclaration
    | functionDeclaration
    | typeDeclaration
    | importDeclaration
    | ifStatement
    | forStatement
    | simpleStatement
    ;

importDeclaration: 'import' ( importSpec | '(' importSpec* ')' );

importSpec: ('.' | identifier)? STRING;

typeDeclaration: 'type' identifier (typeParameters)? (structType | interfaceType | typeAlias);

typeAlias: identifier | type;

structType: 'struct' '{' structField* '}';
// No struct tag: a string after a field's type is GALA-E0085, reported from the
// parser's error listener (structTagError in internal/parser/parser.go).
structField: (VAL | VAR)? identifier type;

interfaceType: 'interface' '{' methodSpec* '}';
// An `inout` method requirement is met by a method with an `inout` receiver
// (docs/OWNERSHIP.MD#interfaces-with-inout-methods).
methodSpec: INOUT? identifier (typeParameters)? signature;

valDeclaration: 'val' (tuplePattern | identifierList) (type)? '=' expressionList;
varDeclaration: 'var' (tuplePattern | identifierList) (type)? ('=' expressionList)?;

// Monadic binding (do-notation). Legal only inside a block whose result type is
// a bindable monad. `also` must follow a `bind`/`also` in the same block; that
// ordering is enforced in the transformer, not the grammar, for better errors.
bindDeclaration: BIND identifier (type)? '=' expression;
alsoDeclaration: ALSO identifier (type)? '=' expression;

// Scoped resource binding (RAII). `use x = acquire` binds x for the rest of the
// enclosing block and guarantees x.Close() runs when the block exits, on every
// path — the GALA-native replacement for Go's `defer x.Close()`. Multiple `use`
// bindings in a block close in reverse (LIFO) order. Desugared in the
// transformer to nested resource.Using scopes; the resource must be Closeable.
useDeclaration: USE identifier (type)? '=' expression;

// Tuple pattern for destructuring: val (a, b) = tuple
tuplePattern: '(' identifierList ')';

functionDeclaration: 'func' (receiver)? identifier (typeParameters)? signature (block | '=' expression);

// An `inout` receiver or parameter lends the caller's place for the call
// (docs/OWNERSHIP.MD#inout-basics). It lowers to a Go `*T`.
receiver: '(' (VAL | VAR | INOUT)? identifier type ')';

// A signature has one result type, or a Go result list of two or more types,
// `(int, error)`, for a function Go calls with several results (an io.Writer's
// Write). Inside GALA such a function's result is one value, as a Go call's
// is: `(T, error)` is a Try[T], `(A, B)` a Tuple[A, B].
signature: parameters (type | goResults)?;
goResults: '(' type (',' type)+ ')';

parameters: ('(' | NL_LPAREN) parameterList? ')';
parameterList: parameter (',' parameter)* ','?;
// Parameters can be:
// - Named with type: "x int", "val x int", "x ...int"
// - Named without type: "x" (type inferred)
// - Type only (for function types): "int", "Option[T]", "...int"
// - With default value: "x int = 42", "host string = \"localhost\""
parameter: (VAL | VAR | INOUT)? (identifier ELLIPSIS? type? paramDefault? | ELLIPSIS? type);
paramDefault: '=' expression;

ELLIPSIS: '...';

typeParameters: '[' typeParameterList ']';
typeParameterList: typeParameter (',' typeParameter)*;
// A constraint is any type: a bare name (`T any`, `K comparable`), or a
// generic interface with type arguments, which may name type parameters of the
// same list (F-bounded: `[T any, C Iterable[T, C]]`).
typeParameter: identifier type;

// Block bodies accept optional ';' separators between statements, so
// Go-style one-liners like `if v < 0 { neg = true; v = -v }` parse.
// Statements remain primarily newline/whitespace-separated; the semicolon
// is a permissive alternative, not required.
block: '{' ';'* (statement ';'*)* '}';

statement
    : declaration
    | returnStatement
    ;

returnStatement: 'return' expression?;

ifStatement: 'if' (simpleStatement ';')? expression block ('else' (block | ifStatement))?;

forStatement: 'for' (forClause | rangeClause | forCondition)? block;
forClause: simpleStatement? ';' expression? ';' simpleStatement?;
forCondition: expression;
rangeClause: (identifierList (':=' | '=') )? 'range' expression;

simpleStatement
    : incDecStmt
    | assignment
    | shortVarDecl
    | expression
    ;

incDecStmt: expression ('++' | '--');

identifierList: identifier (',' identifier)*;
assignment: expressionList ('=' | '+=' | '-=' | '*=' | '/=') expressionList;
shortVarDecl: identifierList ':=' expressionList;
expressionList: expression (',' expression)*;

// Expression with proper operator precedence
// Uses multiple rules to separate precedence levels clearly
expression
    : orExpr
    ;

orExpr
    : andExpr ('||' andExpr)*
    ;

andExpr
    : equalityExpr ('&&' equalityExpr)*
    ;

equalityExpr
    : relationalExpr (('==' | '!=') relationalExpr)*
    ;

relationalExpr
    : additiveExpr (('<' | '<=' | '>' | '>=') additiveExpr)*
    ;

additiveExpr
    : multiplicativeExpr (('+' | '-' | '|' | '^') multiplicativeExpr)*
    ;

multiplicativeExpr
    : unaryExpr (('*' | '/' | '%' | '<<' | '>>' | '&' | '&^') unaryExpr)*
    ;

unaryExpr
    : unaryOp unaryExpr
    | postfixExpr
    ;

postfixExpr
    : primaryExpr postfixSuffix* ('match' '{' caseClause+ '}')?
    ;

// A call takes a plain '(' only, never NL_LPAREN (see the tokens block).
postfixSuffix
    : '.' identifier
    | '(' argumentList? ')'
    | '[' expressionList ']'
    ;

primaryExpr
    : lambdaExpression     // Must come before 'primary' to handle () => ... vs ()
    | primary
    | ifExpression
    | partialFunctionLiteral
    ;

partialFunctionLiteral: '{' caseClause+ '}';
argumentList: argument (',' argument)* ','?;  // Allow trailing comma for multiline formatting
argument: (identifier '=')? (lambdaExpression | pattern);

// A function type is no value: `'func' signature` is here so that it can be
// written as an explicit type argument (`EmptyArray[func() int]()`), whose
// list parses as expressions. Anywhere else the transformer rejects it.
//
// With a block it is a Go function literal, `func(x int) int { ... }`, which
// GALA writes as a lambda: it is here only so that the parser reports it as
// GALA-E0117, whatever its body holds, instead of failing inside the body.
// It comes before compositeLiteral, which would otherwise take a body that
// happens to parse as an element list (`func() { Println("hi") }`).
primary
    : identifier
    | literal
    | ('(' | NL_LPAREN) tupleExpressionList? ')'
    | 'func' signature block?
    | compositeLiteral
    ;

// Parenthesized tuple/grouping expressions allow an optional trailing comma so
// multi-line tuple literals (Elm-style `(model, cmd,)`) parse cleanly. Kept
// separate from `expressionList`, which is used in statement positions
// (assignments, short var decls, val declarations) where a trailing comma
// would be a syntax error in the surrounding production.
tupleExpressionList: expression (',' expression)* ','?;

compositeLiteral: type ('{' (elementList ','?)? '}');
elementList: keyedElement (',' keyedElement)*;
keyedElement: (expression ':')? expression;

// Lambda expressions may optionally declare their return type before '=>'
// — useful when storing a lambda in a `val` where the return type isn't
// determined by a target context (e.g. a typed method parameter). When
// omitted, the return type is inferred from the body expression.
lambdaExpression: parameters type? '=>' (expression | block);

// `case X => return v` means `case X => { return v }`.
caseClause: 'case' pattern (IF guard=expression)? '=>' (bodyStmt=simpleStatement | bodyReturn=returnStatement | bodyBlock=block);

pattern
    : expression ELLIPSIS   # restPattern
    | expression            # expressionPattern
    | identifier ':' type   # typedPattern
    ;

ifExpression: 'if' '(' expression ')' ifExprBranch 'else' ifExprBranch;
ifExprBranch: block | expression;

type
    : qualifiedIdentifier (typeArguments)?
    | '[' ']' type // slice
    | '*' type     // pointer
    | 'map' '[' type ']' type
    | 'func' signature
    ;

typeArguments: '[' typeList ']';
typeList: type (',' type)*;

qualifiedIdentifier: identifier ('.' identifier)*;
// `default` is a keyword only before `case` in a sealed type; elsewhere it is
// a name, so naming a binding after the Go keyword reports GALA-E0055.
identifier: IDENTIFIER | DEFAULT;

literal
    : INT_LIT
    | FLOAT_LIT
    | STRING
    | CHAR_LIT
    | RAW_STRING
    | INTERPOLATED_STRING
    | FORMAT_STRING
    | 'true'
    | 'false'
    | 'nil'
    ;

// Lexer
VAL: 'val';
VAR: 'var';
INOUT: 'inout';
BIND: 'bind';
ALSO: 'also';
USE: 'use';
FUNC: 'func';
TYPE: 'type';
STRUCT: 'struct';
INTERFACE: 'interface';
MATCH: 'match';
CASE: 'case';
IF: 'if';
ELSE: 'else';
FOR: 'for';
RANGE: 'range';
RETURN: 'return';
IMPORT: 'import';
PACKAGE: 'package';
SEALED: 'sealed';
DEFAULT: 'default';
OPAQUE: 'opaque';
EMBED: 'embed';
COLON: ':';

binaryOp: '||' | '&&' | '==' | '!=' | '<' | '<=' | '>' | '>=' | '+' | '-' | '|' | '^' | '*' | '/' | '%' | '<<' | '>>' | '&' | '&^';
unaryOp: '+' | '-' | '!' | '^' | '*' | NL_STAR | '&' | NL_AMP | '<-';

INTERPOLATED_STRING: 's"' INTERP_BODY '"';
FORMAT_STRING: 'f"' INTERP_BODY '"';

fragment INTERP_BODY: (INTERP_CHAR | '\\' . | '${' BRACE_CONTENT '}')*;
fragment INTERP_CHAR: ~["\r\n\\$] | '$' ~["{\r\n\\];
fragment BRACE_CONTENT: (BRACE_CHAR | '\\' ~["] | QUOTED | '\\"' (~["\r\n\\] | '\\' ~["] | QUOTED)* '\\"' | RUNE | '`' ~[`\r\n]* '`' | '{' BRACE_CONTENT '}')*;
// An apostrophe and a backquote are no BRACE_CHAR: in an embedded expression
// they start a rune literal, the RUNE a CHAR_LIT is, and a raw string. These,
// a "string" and a \"string\" in the escaped-quote form (which may hold a
// "string" of its own) are opaque, so a brace, quote, apostrophe or backquote
// in one neither closes, nests nor opens.
fragment BRACE_CHAR: ~['`{}"\r\n\\];

IDENTIFIER: [a-zA-Z_] [a-zA-Z0-9_]*;
// Integer literals support:
//   - 0x / 0X  hex       (0x1F, 0xdead)
//   - 0b / 0B  binary    (0b1010)
//   - 0o / 0O  octal     (0o644) — Go 1.13+ form, matches the spec users expect
//   - 0<digits> implicit octal (0644) — Go-classic form, retained for compatibility
//   - plain decimal
INT_LIT
    : '0' [xX] [0-9a-fA-F]+
    | '0' [bB] [01]+
    | '0' [oO] [0-7]+
    | [0-9]+
    ;
FLOAT_LIT: [0-9]+ '.' [0-9]* ([eE] [+-]? [0-9]+)? | '.' [0-9]+ ([eE] [+-]? [0-9]+)? | [0-9]+ [eE] [+-]? [0-9]+;
STRING: QUOTED;
fragment QUOTED: '"' (~["\r\n\\] | '\\' .)* '"';
CHAR_LIT: RUNE;
// A lexer that reads UTF-16 code units (the IntelliJ plugin's) sees a
// character outside the BMP, an emoji, as a surrogate pair.
fragment RUNE: '\'' (~['\r\n\\] | [\uD800-\uDBFF] [\uDC00-\uDFFF] | '\\' .) '\'';
RAW_STRING: '`' ~[`]* '`';
WS: [ \t\r\n]+ -> skip;
COMMENT: '//' ~[\r\n]* -> channel(HIDDEN);
MULTILINE_COMMENT: '/*' .*? '*/' -> channel(HIDDEN);
