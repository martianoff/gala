/-
  # M5: the standard library the lowered code reaches (`stdExcerpt`)

  docs/FORMAL_SEMANTICS.MD, "M5", "The target". The lowered program is two packages:
  `main`, lowered from the source, and this one, `martianoff/gala/std` cut down to the
  declarations lowered code reaches. They are copied from the generated Go of `std` as the
  gala CLI embeds it (`std/immutable.gala`'s `Immutable`, `Get` and `NewImmutable`), as GoCore
  syntax; a Go test checks each is exactly the declaration of the same name in the exported
  standard library, and fails on any drift. The theorems hold relative to this excerpt: the
  real package has more declarations, and that adding them changes no run is M6's.

  Step 4a needs `Immutable[T]` (a `val` field's type), its `Get` and `NewImmutable`.
  `NewImmutable` is a plain constructor and `Get` a field read: nothing reflective is reached.
-/
import Gala.GoCore.Syntax

namespace Gala.M5
open Gala.GoCore.Full

/-- `Immutable[T]`, written as a type expression with type argument `t`. -/
def immE (t : Expr) : Expr := .index (.ident "Immutable") [t]

/-- `[T any]`, the type parameters of `Immutable` and `NewImmutable`. -/
def immTps : List Field := [.mk ["T"] (.ident "any")]

/-- `Immutable[T any] struct { value T }` -/
def immSpec : TypeSpec := .mk "Immutable" immTps false (.structType [.mk ["value"] (.ident "T")])

/-- `type Immutable[T any] struct { value T }` -/
def stdImmutableDecl : Decl := .type [immSpec]

/-- `Get`'s signature and body. -/
def getSig : Sig := .mk [] [.mk [] (.ident "T")] false
def getBody : List Stmt := [.ret [.selector (.ident "i") "value"]]

/-- `func (i Immutable[T]) Get() T { return i.value }` -/
def stdGetDecl : Decl := .func "Get" (some (.mk ["i"] (immE (.ident "T")))) [] getSig (some getBody)

/-- `NewImmutable`'s signature and body. -/
def newImmSig : Sig := .mk [.mk ["v"] (.ident "T")] [.mk [] (immE (.ident "T"))] false
def newImmBody : List Stmt :=
  [.ret [.composite (some (immE (.ident "T"))) [.keyValue (.ident "value") (.ident "v")]]]

/-- `func NewImmutable[T any](v T) Immutable[T] { return Immutable[T]{value: v} }` -/
def stdNewImmutableDecl : Decl := .func "NewImmutable" none immTps newImmSig (some newImmBody)

/-- The standard library the lowered code reaches. -/
def stdExcerpt : Package :=
  { path := "martianoff/gala/std", name := "std",
    files := [⟨"immutable.gen.go", [], [stdImmutableDecl, stdGetDecl, stdNewImmutableDecl]⟩] }

end Gala.M5
