/-
  # M5, step 4b2: a sealed case's `Unapply`, as the transformer declares it

  The syntax of each case's `Unapply` and of the standard library's `Option` methods it and a
  `match` arm reach, and what a context holding them satisfies (`StdOptOK`, `UnapplyOK`).
  The runs are `UnapplyGo.lean`'s; these declarations come before `Call.lean`, whose
  `FunRel` asks for them (step 4c: a `match` arm calls `Unapply` and `IsDefined`).
-/
import Gala.M5.SealedGo

namespace Gala.M5
open Gala.GoCore.Full

/-! ## The syntax the transformer writes -/

/-- `std.N`, a name of the standard library as `main` writes it. -/
def stdSel (N : String) : Expr := .selector (.ident "std") N

/-- A base kind's type, as written: `int`, `bool` or `string`. -/
def bkE (b : BKind) : Expr := .ident (kindName b.kind)

/-- What `Unapply` puts in its `Some`: the field's type for one field, the pair
    `std.Tuple[K1, K2]` for more. -/
def payloadE (fl : List (String × BKind)) : Expr :=
  match fl with
  | [(_, b)] => bkE b
  | _ => .index (stdSel "Tuple") (fl.map fun xb => bkE xb.2)

/-- `v.F.Get()`, the field `F` of `Unapply`'s parameter. -/
def vGet (F : String) : Expr := .call (.selector (.selector (.ident "v") F) "Get") [] false

/-- What `Unapply` puts in its `Some`: `v.F.Get()`, or the pair
    `std.Tuple[K1, K2]{V1: std.NewImmutable(v.F1.Get()), V2: std.NewImmutable(v.F2.Get())}`. -/
def payload (fl : List (String × BKind)) : Expr :=
  match fl with
  | [(F, _)] => vGet F
  | _ => .composite (some (payloadE fl))
      (fl.zipIdx.map fun (xb, i) => .keyValue (.ident ("V" ++ toString (i + 1))) (.call newImmSel [vGet xb.1] false))

/-- `v._variant == _T_C` -/
def isCaseE (T C : String) : Expr := .binary "==" (.selector (.ident "v") "_variant") (.ident (tagName T C))

/-- `std.Some[P]{}.Apply` and `std.None[P]{}.Apply`. -/
def optCallee (N : String) (fl : List (String × BKind)) : Expr :=
  .selector (.composite (some (.index (stdSel N) [payloadE fl])) []) "Apply"

/-- `Unapply`'s result type: `bool`, or `std.Option[P]`. -/
def unapplyResE (fl : List (String × BKind)) : Expr :=
  if fl.isEmpty then .ident "bool" else .index (stdSel "Option") [payloadE fl]

/-- `Unapply`'s body. -/
def unapplyBody (T C : String) (fl : List (String × BKind)) : List Stmt :=
  if fl.isEmpty then [.ret [isCaseE T C]]
  else [.if_ none (isCaseE T C) [.ret [.call (optCallee "Some" fl) [payload fl] false]] none,
        .ret [.call (optCallee "None" fl) [] false]]

/-- `Unapply`'s signature: `(v T) R`. -/
def unapplySig (T : String) (fl : List (String × BKind)) : Sig :=
  .mk [.mk ["v"] (.ident T)] [.mk [] (unapplyResE fl)] false

/-- `Unapply`, as GoCore's method table holds it (declared in file `fi`, receiver `_ C`). -/
def unapplyMethod (fi : Nat) (T C : String) (fl : List (String × BKind)) : Method :=
  { file := fi, recvName := "_", ptr := false, recvTParams := [], sig := unapplySig T fl,
    body := some (unapplyBody T C fl) }

/-- The callee of a case's `Unapply`, `C{}.Unapply`. -/
def unapplyCallee (C : String) : Expr := .selector (.composite (some (.ident C)) []) "Unapply"

/-! ## The standard library's `Option` and `Tuple` -/

/-- `Some.Apply` and `None.Apply`, as GoCore's method table holds them. -/
def someApplyMethod (fi : Nat) : Method :=
  { file := fi, recvName := "_", ptr := false, recvTParams := ["T"], sig := someApplySig, body := some someApplyBody }
def noneApplyMethod (fi : Nat) : Method :=
  { file := fi, recvName := "_", ptr := false, recvTParams := ["T"], sig := noneApplySig, body := some noneApplyBody }
/-- `Option`'s `isSome` and `IsDefined`, as GoCore's method table holds them. -/
def isSomeMethod (fi : Nat) : Method :=
  { file := fi, recvName := "s", ptr := false, recvTParams := ["T"], sig := boolSig, body := some isSomeBody }
def isDefinedMethod (fi : Nat) : Method :=
  { file := fi, recvName := "o", ptr := false, recvTParams := ["T"], sig := boolSig, body := some isDefinedBody }

/-- The file of `p` that declares `Option` (`option.gen.go`). -/
def optFile (p : PkgCtx) : Nat :=
  match p.objs.get? "Option" with
  | some (.type fi _) => fi
  | _ => 0

/-- The file of `p` that declares `Tuple` (`tuple.gen.go`). -/
def tupFile (p : PkgCtx) : Nat :=
  match p.objs.get? "Tuple" with
  | some (.type fi _) => fi
  | _ => 0

/-- **The standard library of `cx` holds `stdExcerptS`'s `Option` and `Tuple`** as declared
    there: `Option`, its tag constants, `Some` and `None` with their `Apply`, `Option`'s
    `isSome` and `IsDefined` (in `optFile p`), and `Tuple` (in `tupFile p`); the
    package declares no `uint8` and no `bool`. -/
structure StdOptOK (cx : Ctx) (p : PkgCtx) : Prop extends StdOK cx p where
  opt : p.objs.get? "Option" = some (.type (optFile p) optSpec)
  some_ : p.objs.get? "Some" = some (.type (optFile p) (optCaseSpec "Some"))
  none_ : p.objs.get? "None" = some (.type (optFile p) (optCaseSpec "None"))
  tup : p.objs.get? "Tuple" = some (.type (tupFile p) tupleSpec)
  kSome : p.objs.get? "_Option_Some" = some (.const (optFile p) (some (.ident "uint8")) (some (.intLit 1)) 0)
  kNone : p.objs.get? "_Option_None" = some (.const (optFile p) (some (.ident "uint8")) (some (.intLit 0)) 1)
  someA : p.methods.get? "Some.Apply" = some (someApplyMethod (optFile p))
  noneA : p.methods.get? "None.Apply" = some (noneApplyMethod (optFile p))
  u8 : p.objs.contains "uint8" = false
  /-- `Option`'s `isSome` and `IsDefined` (step 4c: a `match` arm's test). -/
  isSomeA : p.methods.get? "Option.isSome" = some (isSomeMethod (optFile p))
  isDefA : p.methods.get? "Option.IsDefined" = some (isDefinedMethod (optFile p))
  boolN : p.objs.contains "bool" = false

/-- The payload of one or two fields. -/
def PayloadOK (fl : List (String × BKind)) : Prop := fl.length = 1 ∨ fl.length = 2

theorem PayloadOK.isEmpty {fl : List (String × BKind)} (h : PayloadOK fl) : fl.isEmpty = false := by
  rcases h with h | h <;> cases fl <;> simp_all

/-- The facts about the tag constant `_T_C` `Unapply`'s test reads. -/
structure TagOK (pm : PkgCtx) (T C : String) (tag : Nat) : Prop where
  const : ∃ fiK i, pm.objs.get? (tagName T C) = some (.const fiK (some (.ident "uint8")) (some (.intLit tag)) i)
  tag256 : tag < 256
  tagNm : tagName T C ≠ "_"
  tagV : tagName T C ≠ "v"

/-- **`main` declares case `C`'s `Unapply`** (in file `fiU`), and the case's type. -/
structure UnapplyDeclOK (cx : Ctx) (pm : PkgCtx) (T C : String) (fl : List (String × BKind)) : Prop where
  ty : ∃ fiC, StructOK cx pm fiC C .nil
  method : ∃ fiU, MainOK cx pm fiU ∧ methodOf cx "main" C "Unapply" = some (unapplyMethod fiU T C fl)
  shape : fl = [] ∨ PayloadOK fl

/-- **`main` declares case `C` of sealed type `T` with its `Unapply`, as the transformer
    writes them**: `type C struct {}`, the method `Unapply`, the tag constant, the case's
    fields (at most two) distinct and each at its slot's kind; and no other case of `T`
    has `C`'s tag. -/
structure UnapplyOK (cx : Ctx) (pm : PkgCtx) (T C : String) (cs : Cases) (tag : Nat)
    (fl : List (String × BKind)) : Prop extends UnapplyDeclOK cx pm T C fl, TagOK pm T C tag where
  look : cs.lookup C = some (tag, fl)
  uniq : ∀ C' t' fl', cs.lookup C' = some (t', fl') → t' = tag → C' = C
  pnodup : (fl.map (·.1)).Nodup
  agree : ∀ y b, (y, b) ∈ fl → (slotsOf cs).lookup y = some b

end Gala.M5
