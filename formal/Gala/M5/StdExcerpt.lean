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
  Step 4b2 adds what a sealed case's `Unapply` reaches (`std/option.gala`, `std/tuple.gala`):
  `Option[T]` with its tag constants, its cases `Some` and `None` with their `Apply`, and
  the pair `Tuple[A, B]`. Step 4c adds what a `match` arm reaches: `Option`'s `IsDefined`
  and the `isSome` it calls. Their other methods (`Unapply`, `Get`, `String`, ...) are not
  reached and are left out.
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

/-- `Option[T]`, written as a type expression with type argument `t`. -/
def optE (t : Expr) : Expr := .index (.ident "Option") [t]

/-- `Option[T any] struct { Value Immutable[T]; _variant uint8 }` -/
def optSpec : TypeSpec :=
  .mk "Option" immTps false (.structType [.mk ["Value"] (immE (.ident "T")), .mk ["_variant"] (.ident "uint8")])

/-- `const ( _Option_Some uint8 = 1; _Option_None uint8 = 0 )` -/
def stdOptTagsDecl : Decl :=
  .value true [.mk ["_Option_Some"] (some (.ident "uint8")) [.intLit 1], .mk ["_Option_None"] (some (.ident "uint8")) [.intLit 0]]

/-- A case of `Option`: `C[T any] struct {}`. -/
def optCaseSpec (C : String) : TypeSpec := .mk C immTps false (.structType [])

/-- `Some.Apply`'s signature and body: `return Option[T]{Value: NewImmutable(Value), _variant: _Option_Some}`. -/
def someApplySig : Sig := .mk [.mk ["Value"] (.ident "T")] [.mk [] (optE (.ident "T"))] false
def someApplyBody : List Stmt :=
  [.ret [.composite (some (optE (.ident "T")))
    [.keyValue (.ident "Value") (.call (.ident "NewImmutable") [.ident "Value"] false),
     .keyValue (.ident "_variant") (.ident "_Option_Some")]]]

/-- `None.Apply`'s signature and body: `return Option[T]{_variant: _Option_None}`. -/
def noneApplySig : Sig := .mk [] [.mk [] (optE (.ident "T"))] false
def noneApplyBody : List Stmt :=
  [.ret [.composite (some (optE (.ident "T"))) [.keyValue (.ident "_variant") (.ident "_Option_None")]]]

/-- `func (_ C[T]) Apply(..) Option[T] { .. }`, `C` a case of `Option`. -/
def optApplyDecl (C : String) (sig : Sig) (body : List Stmt) : Decl :=
  .func "Apply" (some (.mk ["_"] (.index (.ident C) [.ident "T"]))) [] sig (some body)

/-- `isSome`'s and `IsDefined`'s signature: `() bool`. -/
def boolSig : Sig := .mk [] [.mk [] (.ident "bool")] false

/-- `isSome`'s body: `return s._variant == _Option_Some`. -/
def isSomeBody : List Stmt := [.ret [.binary "==" (.selector (.ident "s") "_variant") (.ident "_Option_Some")]]

/-- `IsDefined`'s body: `return o.isSome()`. -/
def isDefinedBody : List Stmt := [.ret [.call (.selector (.ident "o") "isSome") [] false]]

/-- `func (r Option[T]) m() bool { .. }`, a method of `Option` with receiver `r`. -/
def optMethodDecl (r m : String) (body : List Stmt) : Decl :=
  .func m (some (.mk [r] (optE (.ident "T")))) [] boolSig (some body)

/-- `option.gen.go`'s declarations the excerpt copies. -/
def stdOptionDecls : List Decl :=
  [.type [optSpec], stdOptTagsDecl, .type [optCaseSpec "Some"], optApplyDecl "Some" someApplySig someApplyBody,
   .type [optCaseSpec "None"], optApplyDecl "None" noneApplySig noneApplyBody,
   optMethodDecl "s" "isSome" isSomeBody, optMethodDecl "o" "IsDefined" isDefinedBody]

/-- `Tuple[A any, B any] struct { V1 Immutable[A]; V2 Immutable[B] }` -/
def tupleSpec : TypeSpec :=
  .mk "Tuple" [.mk ["A"] (.ident "any"), .mk ["B"] (.ident "any")] false
    (.structType [.mk ["V1"] (immE (.ident "A")), .mk ["V2"] (immE (.ident "B"))])

/-- `immutable.gen.go`'s declarations the excerpt copies. -/
def stdImmFile : File := ⟨"immutable.gen.go", [], [stdImmutableDecl, stdGetDecl, stdNewImmutableDecl]⟩

/-- `option.gen.go` and `tuple.gen.go`'s declarations the excerpt copies: what `Unapply` reaches. -/
def stdOptFiles : List File := [⟨"option.gen.go", [], stdOptionDecls⟩, ⟨"tuple.gen.go", [], [.type [tupleSpec]]⟩]

/-- The standard library the lowered code of a program with no sealed type reaches. -/
def stdExcerpt : Package := { path := "martianoff/gala/std", name := "std", files := [stdImmFile] }

/-- The standard library the lowered code of a program with a sealed type reaches: also
    `Option`, `Some`, `None` and `Tuple`, which `Unapply` builds. -/
def stdExcerptS : Package := { stdExcerpt with files := stdImmFile :: stdOptFiles }

end Gala.M5
